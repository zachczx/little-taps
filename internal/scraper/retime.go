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

func retimeTarget(filename string) (time.Time, bool, error) {
	name := filepath.Base(filename)
	if len(name) < 10 {
		return time.Time{}, false, nil
	}
	date, err := time.Parse("2006-01-02", name[:10])
	if err != nil {
		return time.Time{}, false, nil
	}
	clock := ""
	switch {
	case strings.Contains(strings.ToLower(name), "left"):
		clock = "08:30:00"
	case strings.Contains(strings.ToLower(name), "right"):
		clock = "17:00:00"
	default:
		return time.Time{}, false, nil
	}
	location, err := singapore()
	if err != nil {
		return time.Time{}, false, err
	}
	stamp, err := time.ParseInLocation("2006-01-02 15:04:05", date.Format("2006-01-02")+" "+clock, location)
	return stamp, err == nil, err
}

// Retime sets the photo metadata and file times of a file, or of each image
// in a directory, from the date and left/right marker in its name.
func Retime(ctx context.Context, target string) error {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	var files []string
	if info.IsDir() {
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				files = append(files, filepath.Join(target, entry.Name()))
			}
		}
	} else {
		files = []string{target}
	}
	var failures []error
	updated := 0
	for _, file := range files {
		if !isImageFile(file) {
			fmt.Printf("Skipping %s: not a supported image extension\n", file)
			continue
		}
		stamp, applicable, err := retimeTarget(file)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		if !applicable {
			fmt.Printf("Skipping %s: expected YYYY-MM-DD and left or right in filename\n", file)
			continue
		}
		if err := writeMetadata(ctx, file, stamp); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := setAllFileTimes(file, stamp); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		updated++
		fmt.Printf("Updated %s to %s SGT\n", file, stamp.Format("2006-01-02 15:04:05"))
	}
	fmt.Printf("Updated %d file(s).\n", updated)
	return errors.Join(failures...)
}

func isImageFile(file string) bool {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".jpg", ".jpeg", ".png", ".tif", ".tiff", ".heic", ".heif":
		return true
	default:
		return false
	}
}
