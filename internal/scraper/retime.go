package scraper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// retimeTarget reads a photo's Singapore timestamp from its filename:
//   - activity: YYYY-MM-DD_HHMMSS_NNN, or _post for the picture of a post
//   - messages: YYYY-MM-DD_HHMMSS_NNN_name, a document or a picture of an
//     announcement, or YYYY-MM-DD_HHMMSS_messages-NN for a picture of a day
//   - attendance: YYYY-MM-DD_HHMM_sign-in or _sign-out (or legacy _left/_right)
//   - legacy attendance without a time: YYYY-MM-DD...left or right, which gets
//     08:30 or 17:00
func retimeTarget(filename string) (time.Time, bool, error) {
	name := filepath.Base(filename)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if len(stem) < 10 {
		return time.Time{}, false, nil
	}
	date := stem[:10]
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return time.Time{}, false, nil
	}
	clock := ""
	parts := strings.Split(stem, "_")
	_, shot := parseShotPart(parts[len(parts)-1])
	_, isDocument := parseDocumentName(name)
	_, isPicture := parseChatPictureName(name)
	switch {
	case len(parts) == 3 && parts[0] == date && len(parts[1]) == 6 && allDigits(parts[1]) && (allDigits(parts[2]) || shot):
		clock = parts[1][:2] + ":" + parts[1][2:4] + ":" + parts[1][4:]
	case isDocument, isPicture:
		clock = parts[1][:2] + ":" + parts[1][2:4] + ":" + parts[1][4:]
	case len(parts) == 3 && parts[0] == date && len(parts[1]) == 4 && allDigits(parts[1]) && isAttendanceSide(parts[2]):
		clock = parts[1][:2] + ":" + parts[1][2:] + ":00"
	case strings.Contains(strings.ToLower(stem), "left"):
		clock = "08:30:00"
	case strings.Contains(strings.ToLower(stem), "right"):
		clock = "17:00:00"
	default:
		return time.Time{}, false, nil
	}
	location, err := singapore()
	if err != nil {
		return time.Time{}, false, err
	}
	stamp, err := time.ParseInLocation("2006-01-02 15:04:05", date+" "+clock, location)
	if err != nil {
		return time.Time{}, false, nil
	}
	return stamp, true, nil
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isAttendanceSide(text string) bool {
	for _, side := range []attendanceSide{signInSide, signOutSide} {
		if text == side.name || text == side.legacy {
			return true
		}
	}
	return false
}

// RetimeResult counts what a retime did.
type RetimeResult struct {
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// Retime sets the capture dates and file times of a photo, or of each photo
// in a directory and its month folders, 01 to 12, from its filename. JPEGs are written directly; other
// formats need ExifTool on PATH. A video gets only file times. Activity photos posted after 17:00 are dated
// from 17:00 on, as in a feed run. Each step is printed.
func Retime(ctx context.Context, target string) error {
	result, err := RetimeWithReport(ctx, target, func(line string) { fmt.Println(line) })
	fmt.Printf("Updated %d file(s).\n", result.Updated)
	return err
}

// RetimeWithReport is Retime with each step passed to report instead of
// printed.
func RetimeWithReport(ctx context.Context, target string, report func(string)) (RetimeResult, error) {
	var result RetimeResult
	if report == nil {
		report = func(string) {}
	}
	info, err := os.Stat(target)
	if err != nil {
		return result, err
	}
	var files []string
	if info.IsDir() {
		found, _, err := stockFiles(target)
		if err != nil {
			return result, err
		}
		for _, file := range found {
			files = append(files, filepath.Join(target, filepath.FromSlash(file.path)))
		}
	} else {
		files = []string{target}
	}
	// A late photo's time depends on the others from its day, so a single
	// photo is placed among those in its folder.
	dayFiles := files
	if !info.IsDir() {
		if dayFiles, err = filesIn(filepath.Dir(target)); err != nil {
			return result, err
		}
	}
	late, err := lateStamps(dayFiles)
	if err != nil {
		return result, err
	}
	exifTool := exifToolAvailable()
	var failures []error
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
		jpeg, other := imageKind(file)
		video := isVideoExt(filepath.Ext(file))
		if !jpeg && !other && !video {
			result.Skipped++
			report(fmt.Sprintf("Skipping %s: not a supported image extension", file))
			continue
		}
		if other && !exifTool {
			result.Skipped++
			report(fmt.Sprintf("Skipping %s: install ExifTool to write dates into formats other than JPEG", file))
			continue
		}
		stamp, applicable, err := retimeTarget(file)
		if err != nil {
			result.Failed++
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		if !applicable {
			result.Skipped++
			report(fmt.Sprintf("Skipping %s: filename has no recognised date and time", file))
			continue
		}
		if capped, ok := late[filepath.Base(file)]; ok {
			stamp = capped
		}
		switch {
		case jpeg:
			err = writeJPEGDates(file, stamp)
		case other:
			err = exifToolWrite(ctx, file, stamp)
		}
		if err == nil {
			err = setAllFileTimes(file, stamp)
		}
		if err != nil {
			result.Failed++
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		result.Updated++
		report(fmt.Sprintf("Updated %s to %s SGT", file, stamp.Format("2006-01-02 15:04:05")))
	}
	return result, errors.Join(failures...)
}

// imageKind reports whether a file is a JPEG, or another image format
// ExifTool can date.
func imageKind(file string) (jpeg, other bool) {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".jpg", ".jpeg":
		return true, false
	case ".png", ".gif", ".tif", ".tiff", ".heic", ".heif":
		return false, true
	default:
		return false, false
	}
}
