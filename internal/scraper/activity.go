package scraper

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"little-taps/internal/alert"
)

var activityCoordinates = struct {
	download, close, swipeFrom, swipeTo coordinate
}{
	download:  coordinate{1263, 2810},
	close:     coordinate{112, 253},
	swipeFrom: coordinate{1200, 1600},
	swipeTo:   coordinate{100, 1600},
}

// activityPhoto is the last saved photo, kept in memory so each new download is
// compared without decoding the saved file again.
type activityPhoto struct {
	digest    [sha256.Size]byte
	hasDigest bool // false for a photo saved by an earlier run, whose bytes the date writer changed
	img       image.Image
}

func runActivity(ctx context.Context, adb *adbClient, undated *undatedPhotos, layout saveLayout, start time.Time, maxPhotos, downloadAttempts int, notify *alert.Notifier, stallAfter time.Duration, confirmStart func(context.Context, int) error) (runErr error) {
	output, dest := layout.root, layout.dir(start)
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	saved, lastSaved, err := findActivityResume(layout, start)
	if err != nil {
		return err
	}
	if saved >= maxPhotos {
		adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Already have %d photos, meeting the %d-photo limit", saved, maxPhotos), Saved: saved})
		return nil
	}
	if confirmStart != nil {
		if err := confirmStart(ctx, saved+1); err != nil {
			return err
		}
	}
	if err := runPreflight(ctx, adb, ActivityMode, attendanceCoordinates{}); err != nil {
		return err
	}
	var last *activityPhoto
	if lastSaved != "" && !isVideoExt(filepath.Ext(lastSaved)) {
		img, err := decodeImage(lastSaved)
		if err != nil {
			return err
		}
		last = &activityPhoto{img: img}
	}
	adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Starting at photo %d", saved+1), Current: start.Format("2006-01-02"), Saved: saved})
	monitor := newProgressMonitor(ctx, stallAfter, notify.Alert, notify.Finish)
	defer monitor.Close()
	defer func() { monitor.Ended(ctx, "Activity", runErr) }()

	unsavedVideos := 0
	finish := func(message, stopped string) error {
		if unsavedVideos > 0 {
			note := fmt.Sprintf("; %d video(s) could not be saved, see the log", unsavedVideos)
			message, stopped = message+note, stopped+note
		}
		if err := adb.tap(ctx, activityCoordinates.close); err != nil {
			return err
		}
		adb.emit(Event{Kind: "progress", Message: message, Saved: saved})
		monitor.FinishAlert(stopped)
		return nil
	}
	viewer := &feedRun{adb: adb}
	page, paged, err := viewer.viewerPage(ctx)
	if err != nil {
		return err
	}
	// turned says the photo on show is known not to be the last one saved, even
	// if they look the same: the viewer was seen to turn to it, or it is the
	// photo of the post that comes after those already saved.
	turned := paged && page.index == saved
	// advance goes to the next photo, or reports that there is none. Without
	// page numbers it only swipes, and two repeated photos end the run.
	advance := func() (bool, error) {
		page, paged, err := viewer.viewerPage(ctx)
		if err != nil {
			return false, err
		}
		if paged && page.last {
			// The next page could still be loading, so look again.
			if err := adb.settle(ctx, 2*time.Second); err != nil {
				return false, err
			}
			if page, paged, err = viewer.viewerPage(ctx); err != nil {
				return false, err
			}
			if paged && page.last {
				return true, nil
			}
		}
		if !paged {
			turned = false
			return false, swipeActivity(ctx, adb)
		}
		turned, err = viewer.nextPhoto(ctx, page.index+1)
		return false, err
	}
	// saveOpenVideo saves the video on show. One that cannot be saved is passed
	// over, and the next photo takes its place in the sequence.
	saveOpenVideo := func(screen feedScreen) error {
		stamp := start.Add(time.Duration(saved) * time.Second)
		name := fmt.Sprintf("%s_%s_%03d", start.Format("2006-01-02"), stamp.Format("150405"), saved)
		file, err := saveVideo(ctx, adb, screen, downloadAttempts, output, filepath.Join(dest, name), stamp, monitor.Progress)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			unsavedVideos++
			adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not save the video after saved photo %d: %v; carrying on", saved, err), Current: start.Format("2006-01-02"), Saved: saved})
			return nil
		}
		saved++
		monitor.Progress()
		adb.emit(Event{Kind: "saved", Message: fmt.Sprintf("Saved activity photo %d, a video", saved), Current: start.Format("2006-01-02"), Saved: saved, File: file})
		return nil
	}
	if !paged {
		screen, err := viewer.read(ctx)
		if err != nil {
			return err
		}
		if screen.player && !screen.viewer {
			// The app's player holds one video and nothing to swipe to.
			if err := saveOpenVideo(screen); err != nil {
				return err
			}
			if err := viewer.waitNoticeGone(ctx); err != nil {
				return err
			}
			return finish(fmt.Sprintf("Reached the end of the open video with %d saved", saved), fmt.Sprintf("Activity finished the open video with %d saved.", saved))
		}
	}
	duplicates := 0
	for saved < maxPhotos {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, paged, err := viewer.viewerPage(ctx)
		if err != nil {
			return err
		}
		if paged && page.video {
			screen, err := viewer.read(ctx)
			if err != nil {
				return err
			}
			if err := saveOpenVideo(screen); err != nil {
				return err
			}
			last, duplicates = nil, 0
			if saved < maxPhotos {
				done, err := advance()
				if err != nil {
					return err
				}
				if done {
					return finish(fmt.Sprintf("Reached the post's last photo with %d saved", saved), fmt.Sprintf("Activity reached the last photo with %d saved.", saved))
				}
			}
			continue
		}
		name, err := adb.downloadPicture(ctx, activityCoordinates.download, downloadAttempts, adb.paced(8*time.Second))
		if err != nil {
			return err
		}
		staged, photo, err := stagePhoto(ctx, adb, output, name)
		if err != nil {
			return err
		}
		// Identical bytes are a duplicate without decoding; otherwise compare pixels,
		// since the app may re-encode the same photo.
		digest, err := fileDigest(staged)
		if err != nil {
			os.Remove(staged)
			return err
		}
		same := last != nil && last.hasDigest && last.digest == digest
		var img image.Image
		if same {
			img = last.img
		} else {
			if img, err = decodeImage(staged); err != nil {
				os.Remove(staged)
				return err
			}
			same = last != nil && equalImages(last.img, img)
		}
		if same && !turned {
			os.Remove(staged)
			if err := adb.removeDownload(ctx, photo); err != nil {
				adb.emit(Event{Kind: "warning", Message: "Could not remove duplicate device download: " + err.Error()})
			}
			duplicates++
			adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Not saved: the photo on show is identical to saved photo %d, and may be that photo still open (%d/2)", saved, duplicates), Current: start.Format("2006-01-02"), Saved: saved})
			if duplicates >= 2 {
				return finish(fmt.Sprintf("Stopped after %d saved photos", saved), fmt.Sprintf("Activity reached two duplicate photos and stopped after saving %d.", saved))
			}
			done, err := advance()
			if err != nil {
				return err
			}
			if done {
				return finish(fmt.Sprintf("Reached the post's last photo with %d saved", saved), fmt.Sprintf("Activity reached the last photo with %d saved.", saved))
			}
			continue
		}
		stamp := start.Add(time.Duration(saved) * time.Second)
		filename := fmt.Sprintf("%s_%s_%03d%s", start.Format("2006-01-02"), stamp.Format("150405"), saved, photo.ext)
		final := filepath.Join(dest, filename)
		if err := finalizePhoto(adb, undated, staged, final, stamp); err != nil {
			os.Remove(staged)
			return err
		}
		if err := adb.removeDownload(ctx, photo); err != nil {
			adb.emit(Event{Kind: "warning", Message: "Saved photo, but could not remove device download: " + err.Error(), File: final})
		}
		last = &activityPhoto{digest: digest, hasDigest: true, img: img}
		saved++
		duplicates = 0
		monitor.Progress()
		adb.emit(Event{Kind: "saved", Message: fmt.Sprintf("Saved activity photo %d", saved), Current: start.Format("2006-01-02"), Saved: saved, File: final})
		if same {
			adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Photo %d is identical to photo %d in the app; both are saved", saved, saved-1), Current: start.Format("2006-01-02"), Saved: saved, File: final})
		}
		if saved < maxPhotos {
			done, err := advance()
			if err != nil {
				return err
			}
			if done {
				return finish(fmt.Sprintf("Reached the post's last photo with %d saved", saved), fmt.Sprintf("Activity reached the last photo with %d saved.", saved))
			}
		}
	}
	adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Stopped at the %d-photo limit", maxPhotos), Saved: saved})
	monitor.FinishAlert(fmt.Sprintf("Activity reached its %d-photo limit.", maxPhotos))
	return nil
}

// ActivityResume is how many photos for date (YYYY-MM-DD) an activity run
// starting at clock (HH:MM:SS) into output would find already saved and
// continue after. An error says why such a run would refuse to start, such
// as a gap in the sequence.
func ActivityResume(output, date, clock string, monthFolders bool) (int, error) {
	start, err := ParseActivityStart(date, clock)
	if err != nil {
		return 0, err
	}
	saved, _, err := findActivityResume(saveLayout{root: output, months: monthFolders}, start)
	return saved, err
}

// findActivityResume counts the photos already saved for start's date and
// returns the last one. With month folders on, photos for the date must all
// be in its month folder, so the sequence continues in one place.
func findActivityResume(layout saveLayout, start time.Time) (int, string, error) {
	date := start.Format("2006-01-02")
	files := make(map[int]string)
	dest := layout.dir(start)
	for _, output := range layout.lookIn(start) {
		count, err := collectActivitySequence(output, date, start, files)
		if err != nil {
			return 0, "", err
		}
		if count > 0 && output != dest {
			return 0, "", fmt.Errorf("activity photos for %s are in %s; move them into %s to continue the sequence", date, output, dest)
		}
	}
	for index := 0; index < len(files); index++ {
		if _, exists := files[index]; !exists {
			return 0, "", fmt.Errorf("activity sequence for %s has a gap at %d; use a separate output directory", date, index)
		}
	}
	if len(files) == 0 {
		return 0, "", nil
	}
	return len(files), files[len(files)-1], nil
}

// collectActivitySequence adds the photos for date in output to files, by
// sequence number, and returns how many it found.
func collectActivitySequence(output, date string, start time.Time, files map[int]string) (int, error) {
	entries, err := os.ReadDir(output)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	found := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, date+"_") || strings.HasSuffix(name, notSavedNoteSuffix) {
			continue
		}
		if _, ok := parseShotName(name); ok {
			continue
		}
		ext := filepath.Ext(name)
		parts := strings.Split(strings.TrimSuffix(name, ext), "_")
		if len(parts) != 3 {
			return 0, fmt.Errorf("unexpected activity filename %q; use a separate output directory", name)
		}
		index, err := strconv.Atoi(parts[2])
		if err != nil || index < 0 {
			return 0, fmt.Errorf("invalid activity sequence in %q", name)
		}
		if parts[1] != start.Add(time.Duration(index)*time.Second).Format("150405") {
			return 0, fmt.Errorf("activity filename %q does not match the requested start time", name)
		}
		if _, exists := files[index]; exists {
			return 0, fmt.Errorf("duplicate activity sequence %d for %s", index, date)
		}
		files[index] = filepath.Join(output, name)
		found++
	}
	return found, nil
}

// activitySwipe is how long the swipe to the next photo takes. The viewer
// turns the page on a fast flick, or on a drag past 60% of the screen width at
// any speed. A busy emulator can make a flick look slow, so the swipe goes far
// enough not to need the speed: on the emulator a drag over 82% of the width
// turned the page every time at 300 ms and at 1 s, while one over 52% never did
// at 1 s.
const activitySwipe = 300 * time.Millisecond

func swipeActivity(ctx context.Context, adb *adbClient) error {
	if err := adb.swipe(ctx, activityCoordinates.swipeFrom, activityCoordinates.swipeTo, activitySwipe); err != nil {
		return err
	}
	return adb.settle(ctx, 3*time.Second)
}
