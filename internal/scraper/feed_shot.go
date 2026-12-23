package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A feed run also saves a picture of each post as the feed shows it, since the
// teacher's text is nowhere in the photos. It is cut out of a screenshot, saved
// beside the post's photos and dated like the first of them.

const (
	// feedPinnedBand is the height of the date the app keeps drawn over the top
	// of the list, whichever post is under it.
	feedPinnedBand = 103
	// feedShotRoom is how far below the top of the list a scroll leaves the
	// header of a post still to be pictured: the post starts 118 pixels above its
	// header, and has to clear the pinned date even if the scroll goes too far.
	feedShotRoom = 300
	// feedShotQuality keeps the edges of small text clean.
	feedShotQuality = 92
	// feedShotPart ends the filename of a post's picture, where a photo has its
	// number.
	feedShotPart = "post"
)

// feedShotName names a post's picture, YYYY-MM-DD_HHMMSS_post, or _post-2 for
// the second post at the same minute.
func feedShotName(stamp time.Time, ordinal int) string {
	name := stamp.Format("2006-01-02_150405") + "_" + feedShotPart
	if ordinal > 0 {
		name += fmt.Sprintf("-%d", ordinal+1)
	}
	return name
}

// parseShotPart reads the last part of a post picture's name, and returns which
// post at its minute it is of, from 0.
func parseShotPart(part string) (int, bool) {
	if part == feedShotPart {
		return 0, true
	}
	number, found := strings.CutPrefix(part, feedShotPart+"-")
	if !found || !allDigits(number) {
		return 0, false
	}
	n, err := strconv.Atoi(number)
	return n - 1, err == nil && n > 1
}

// parseShotName reads the date of a post's picture from its filename.
func parseShotName(name string) (string, bool) {
	ext := filepath.Ext(name)
	parts := strings.Split(strings.TrimSuffix(name, ext), "_")
	if !strings.EqualFold(ext, ".jpg") || len(parts) != 3 || !validDate(parts[0]) || len(parts[1]) != 6 || !allDigits(parts[1]) {
		return "", false
	}
	_, ok := parseShotPart(parts[2])
	return parts[0], ok
}

// showsTop reports whether the top of a post is clear of the pinned date.
func (s feedScreen) showsTop(post feedPost) bool {
	return post.bounds.Min.Y-s.list.Min.Y >= feedBandHeight
}

// shotBounds is the part of the screen a post's picture shows: the visible part
// of the post, with the date above it if the feed has one there.
func (s feedScreen) shotBounds(post feedPost) image.Rectangle {
	if post.bandFull {
		return post.bounds.Union(post.band)
	}
	bounds := post.bounds
	bounds.Min.Y = max(bounds.Min.Y, s.list.Min.Y+feedPinnedBand)
	return bounds
}

// hasShot reports whether a post's picture is saved.
func (r *feedRun) hasShot(p openPost) bool {
	return r.savedFile(p.stamp, feedShotName(p.stamp, p.ordinal), []string{".jpg"}) != ""
}

// needsLowering reports whether to move the feed back before picturing a post,
// because a scroll left its top under the pinned date. It says so once for each
// post, so a feed that does not move back cannot hold the run up.
func (r *feedRun) needsLowering(screen feedScreen, post feedPost, date time.Time) (bool, error) {
	if r.check != nil || screen.showsTop(post) || r.lowered[donePost(date, post)] {
		return false, nil
	}
	p, err := r.newOpenPost(post, date)
	if err != nil || r.hasShot(p) {
		return false, err
	}
	r.lowered[donePost(date, post)] = true
	return true, nil
}

// pictureOnly pictures a post in a run that saves nothing else.
func (r *feedRun) pictureOnly(ctx context.Context, screen feedScreen, post feedPost, date time.Time) error {
	p, err := r.newOpenPost(post, date)
	if err != nil {
		return err
	}
	if r.hasShot(p) {
		r.monitor.Progress()
		r.adb.emit(Event{Kind: "progress", Message: "Already saved the post " + p.label(), Current: p.day, Saved: r.saved})
		return nil
	}
	return r.saveShot(ctx, screen, p)
}

// saveShot saves a picture of a post on screen, unless one is saved. A picture
// that cannot be saved is only warned about, so that it cannot cost any photos,
// and an error means the run was cancelled.
func (r *feedRun) saveShot(ctx context.Context, screen feedScreen, p openPost) error {
	if r.hasShot(p) {
		return nil
	}
	file := filepath.Join(p.dest, feedShotName(p.stamp, p.ordinal)+".jpg")
	if err := r.writeShot(ctx, screen.shotBounds(p.feedPost), file, p.taken(0)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not save the post %s on %s: %v; carrying on", p.label(), p.day, err), Current: p.day, Saved: r.saved})
		return nil
	}
	r.shots++
	r.monitor.Progress()
	// Before the picture is reported, since the app then opens it for a preview.
	if p.stamp.After(lateCutoff(p.stamp)) {
		r.orderLatePhotos(p.stamp)
	}
	kind := "progress"
	if r.postsOnly {
		kind = "saved"
		r.saved++
	}
	r.adb.emit(Event{Kind: kind, Message: "Saved the post " + p.label(), Current: p.day, Saved: r.saved, File: file})
	return nil
}

// writeShot takes a screenshot and saves the part of it in bounds as file.
func (r *feedRun) writeShot(ctx context.Context, bounds image.Rectangle, file string, stamp time.Time) error {
	screenshot, err := r.adb.screenImage(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	staged, err := stageShot(r.layout.root, screenshot, bounds)
	if err != nil {
		return err
	}
	if err := finalizePhoto(r.adb, r.undated, staged, file, stamp); err != nil {
		os.Remove(staged)
		return err
	}
	return nil
}

// screenImage takes a screenshot.
func (a *adbClient) screenImage(ctx context.Context) (image.Image, error) {
	data, err := a.screencap(ctx)
	if err != nil {
		return nil, err
	}
	screenshot, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the screenshot: %w", err)
	}
	return screenshot, nil
}

// stageShot writes the part of a screenshot in bounds to a temporary JPEG in
// folder, named like a staged download, so a killed run's is cleaned up too.
func stageShot(folder string, screenshot image.Image, bounds image.Rectangle) (string, error) {
	bounds = bounds.Intersect(screenshot.Bounds())
	if bounds.Empty() {
		return "", errors.New("it is not in the screenshot")
	}
	shot := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(shot, shot.Bounds(), screenshot, bounds.Min, draw.Src)
	staged, err := os.CreateTemp(folder, ".download-*.part.jpg")
	if err != nil {
		return "", err
	}
	if err := errors.Join(jpeg.Encode(staged, shot, &jpeg.Options{Quality: feedShotQuality}), staged.Close()); err != nil {
		os.Remove(staged.Name())
		return "", err
	}
	return staged.Name(), nil
}

// savedCount says how many photos, or posts, the run saved.
func (r *feedRun) savedCount() string {
	if r.postsOnly {
		return fmt.Sprintf("%d post(s)", r.saved)
	}
	return fmt.Sprintf("%d photos", r.saved)
}

// shotsSummary counts the pictures of posts, for the run's last message.
func (r *feedRun) shotsSummary() string {
	if r.shots == 0 {
		return ""
	}
	return fmt.Sprintf(". Saved %d post(s) as pictures", r.shots)
}
