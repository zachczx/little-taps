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
//   - activity: YYYY-MM-DD_HHMMSS_NNN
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
	switch {
	case len(parts) == 3 && parts[0] == date && len(parts[1]) == 6 && allDigits(parts[1]) && allDigits(parts[2]):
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

// Retime sets the capture dates and file times of a photo, or of each photo
// in a directory and its month folders, 01 to 12, from its filename. JPEGs are written directly; other
// formats need ExifTool on PATH.
func Retime(ctx context.Context, target string) error {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	var files []string
	if info.IsDir() {
		found, _, err := stockFiles(target)
		if err != nil {
			return err
		}
		for _, file := range found {
			files = append(files, filepath.Join(target, filepath.FromSlash(file.path)))
		}
	} else {
		files = []string{target}
	}
	exifTool := exifToolAvailable()
	var failures []error
	updated := 0
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		jpeg, other := imageKind(file)
		if !jpeg && !other {
			fmt.Printf("Skipping %s: not a supported image extension\n", file)
			continue
		}
		if other && !exifTool {
			fmt.Printf("Skipping %s: install ExifTool to write dates into formats other than JPEG\n", file)
			continue
		}
		stamp, applicable, err := retimeTarget(file)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		if !applicable {
			fmt.Printf("Skipping %s: filename has no recognised date and time\n", file)
			continue
		}
		if jpeg {
			err = writeJPEGDates(file, stamp)
		} else {
			err = exifToolWrite(ctx, file, stamp)
		}
		if err == nil {
			err = setAllFileTimes(file, stamp)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		updated++
		fmt.Printf("Updated %s to %s SGT\n", file, stamp.Format("2006-01-02 15:04:05"))
	}
	fmt.Printf("Updated %d file(s).\n", updated)
	return errors.Join(failures...)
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
