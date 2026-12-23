package scraper

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A post can hold videos as well as photos. The app shows them in one of two
// ways, decided by the post's first item alone:
//
//   - A video first: a tap on any thumbnail opens a player with that one video.
//     The app has no way from the feed to the post's other items.
//   - A photo first: the photo viewer opens with every item, and the page of a
//     video holds a player. The save button is further up on such a page.
//
// Saving a video writes the server's file to appDownloadDir, growing as it
// downloads, and then copies it to moviesDir. The player keeps the server's
// filename, so saving the same video again rewrites the first file and adds a
// numbered second one; the photo viewer names each download for the time.
const moviesDir = "/storage/emulated/0/Movies"

const (
	// videoPlayerID is the player, on its own screen or on a viewer page.
	videoPlayerID = feedPrefix + "videoController1"
	// videoBadgeID marks a post whose first item is a video. The app leaves it
	// out for some formats, so a player that opens without it is saved too.
	videoBadgeID = feedPrefix + "img_video_play_one"
	// notSavedNoteSuffix ends the note written for a video that could not be
	// saved.
	notSavedNoteSuffix = ".not-saved.txt"
	// videoStall is how long a download may go without growing.
	videoStall = 20 * time.Second
)

// videoExts are the formats the app plays, which share one container format.
var videoExts = []string{".mp4", ".mov", ".3gp"}

func isVideoExt(ext string) bool {
	return slices.Contains(videoExts, strings.ToLower(ext))
}

// deviceFile is a file on the device as one listing shows it.
type deviceFile struct {
	size, modified int64
}

const videoListCommand = "stat -c '%s %Y %n' -- " +
	appDownloadDir + "/*.[mM][pP]4 " + appDownloadDir + "/*.[mM][oO][vV] " + appDownloadDir + "/*.3[gG][pP] " +
	moviesDir + "/*.[mM][pP]4 " + moviesDir + "/*.[mM][oO][vV] " + moviesDir + "/*.3[gG][pP] 2>/dev/null; true"

// listVideos lists the videos in the two folders the app saves them to, by path.
func (a *adbClient) listVideos(ctx context.Context) (map[string]deviceFile, error) {
	return a.listFiles(ctx, videoListCommand)
}

// listFiles runs a stat command that prints a file's size, time and path on
// each line, and returns the files by path.
func (a *adbClient) listFiles(ctx context.Context, command string) (map[string]deviceFile, error) {
	output, err := a.shellRead(ctx, command)
	if err != nil {
		return nil, err
	}
	files := map[string]deviceFile{}
	for line := range strings.Lines(string(output)) {
		fields := strings.SplitN(strings.TrimRight(line, "\r\n"), " ", 3)
		if len(fields) != 3 {
			continue
		}
		size, sizeErr := strconv.ParseInt(fields[0], 10, 64)
		modified, timeErr := strconv.ParseInt(fields[1], 10, 64)
		if sizeErr != nil || timeErr != nil {
			continue
		}
		files[fields[2]] = deviceFile{size: size, modified: modified}
	}
	return files, nil
}

// videoDownload is a video the app has written to the device.
type videoDownload struct {
	// source is the copy to pull, and copies every file the download wrote.
	source string
	copies map[string]deviceFile
}

// newVideo picks the files written since before was listed. finished says that
// the app has made its copy in moviesDir, so the download is complete.
func newVideo(before, now map[string]deviceFile) (video videoDownload, finished bool) {
	video.copies = map[string]deviceFile{}
	copied := ""
	for file, info := range now {
		if old, ok := before[file]; ok && old == info {
			continue
		}
		video.copies[file] = info
		if path.Dir(file) == appDownloadDir {
			video.source = file
		} else {
			copied = file
		}
	}
	if video.source == "" {
		video.source = copied
		return video, false
	}
	size := video.copies[video.source].size
	return video, copied != "" && size > 0 && video.copies[copied].size == size
}

// downloadVideo taps the save button and waits until the video is on the
// device. A long video takes a while, so the wait lasts as long as the file
// keeps growing; progress is called when it does. A file that stops growing
// without being copied to moviesDir is returned as it is, since the app does
// not copy every format: checkVideo tells whether it is whole.
func (a *adbClient) downloadVideo(ctx context.Context, button coordinate, attempts int, progress func()) (videoDownload, error) {
	before, err := a.listVideos(ctx)
	if err != nil {
		return videoDownload{}, err
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := a.tap(ctx, button); err != nil {
			return videoDownload{}, err
		}
		var last videoDownload
		changed := time.Now()
		for {
			now, err := a.listVideos(ctx)
			if err != nil {
				return videoDownload{}, err
			}
			video, finished := newVideo(before, now)
			if finished {
				return video, nil
			}
			if !maps.Equal(video.copies, last.copies) {
				last, changed = video, time.Now()
				progress()
			}
			wait := videoStall
			if last.source == "" {
				wait = 8 * time.Second
			}
			if time.Since(changed) >= a.paced(wait) {
				break
			}
			if err := sleep(ctx, 500*time.Millisecond); err != nil {
				return videoDownload{}, err
			}
		}
		if last.source != "" {
			return last, nil
		}
		if attempt < attempts {
			a.emit(Event{Kind: "retry", Message: fmt.Sprintf("No video after tap %d/%d; retrying", attempt, attempts)})
		}
	}
	return videoDownload{}, fmt.Errorf("no video reached the device after %d download attempts", attempts)
}

// stageVideo pulls a downloaded video into output and checks it is whole.
func stageVideo(ctx context.Context, adb *adbClient, output string, video videoDownload) (string, error) {
	if err := os.MkdirAll(output, 0o700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(output, ".download-*.part"+strings.ToLower(path.Ext(video.source)))
	if err != nil {
		return "", err
	}
	staged := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(staged)
		return "", err
	}
	if err := adb.pull(ctx, video.source, staged, video.copies[video.source].size); err != nil {
		os.Remove(staged)
		return "", err
	}
	if err := checkVideo(staged); err != nil {
		os.Remove(staged)
		return "", err
	}
	return staged, nil
}

// checkVideo reports a video that was cut short. An MP4, MOV or 3GP file is a
// row of boxes that each start with their length: the media data and the index
// needed to play it must both be there in full.
func checkVideo(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	index, media := false, false
	for offset := int64(0); offset < info.Size() && !(index && media); {
		head := make([]byte, 16)
		n, err := f.ReadAt(head, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n < 8 {
			break
		}
		size, start := int64(binary.BigEndian.Uint32(head)), int64(8)
		switch size {
		case 0: // the box runs to the end of the file
			size = info.Size() - offset
		case 1: // a 64-bit length follows the name
			if n < 16 {
				return errors.New("the video is incomplete")
			}
			size, start = int64(binary.BigEndian.Uint64(head[8:])), 16
		}
		if size < start {
			return errors.New("the download is not a video the scraper can check")
		}
		if size > info.Size()-offset {
			return errors.New("the video is incomplete")
		}
		switch string(head[4:8]) {
		case "moov":
			index = true
		case "mdat":
			media = true
		}
		offset += size
	}
	if !index || !media {
		return errors.New("the video is incomplete")
	}
	return nil
}

// removeVideo deletes the device copies of a saved video.
func (a *adbClient) removeVideo(ctx context.Context, video videoDownload) error {
	var errs []error
	for file, info := range video.copies {
		errs = append(errs, a.removeRemote(ctx, file, info.size))
	}
	return errors.Join(errs...)
}

// saveVideo saves the video on screen as final, without its extension, dated
// stamp, and returns the file. screen gives its save button.
func saveVideo(ctx context.Context, adb *adbClient, screen feedScreen, attempts int, output, final string, stamp time.Time, progress func()) (string, error) {
	if !screen.hasSave {
		return "", errors.New("the app shows no save button for it")
	}
	video, err := adb.downloadVideo(ctx, screen.save, attempts, progress)
	if err != nil {
		return "", err
	}
	staged, err := stageVideo(ctx, adb, output, video)
	if err != nil {
		return "", err
	}
	final += filepath.Ext(staged)
	if err := finalizePhoto(adb, nil, staged, final, stamp); err != nil {
		os.Remove(staged)
		return "", err
	}
	if err := adb.removeVideo(ctx, video); err != nil {
		adb.emit(Event{Kind: "warning", Message: "Saved video, but could not remove device download: " + err.Error(), File: final})
	}
	return final, nil
}

// writeNotSavedNote leaves a note beside the photos, named as the item would
// have been, so one that is missing can be found and saved by hand. where says
// where the app has it.
func writeNotSavedNote(name, what, reason, where string) (string, error) {
	file := name + notSavedNoteSuffix
	text := fmt.Sprintf("Little Taps could not save %s.\nReason: %s.\n%s\n", what, reason, where)
	return file, os.WriteFile(file, []byte(text), 0o600)
}

// parseNotSavedNote reads the date of a note for a video that was not saved.
func parseNotSavedNote(name string) (string, bool) {
	stem, found := strings.CutSuffix(name, notSavedNoteSuffix)
	if !found {
		return "", false
	}
	return parseActivityName(stem + videoExts[0])
}
