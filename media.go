package main

import (
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	_ "time/tzdata"
)

func singapore() (*time.Location, error) {
	return time.LoadLocation("Asia/Singapore")
}

func parseActivityStart(date, clock string) (time.Time, error) {
	location, err := singapore()
	if err != nil {
		return time.Time{}, err
	}
	start, err := time.ParseInLocation("2006-01-02 15:04:05", date+" "+clock, location)
	if err != nil || start.Format("2006-01-02 15:04:05") != date+" "+clock {
		return time.Time{}, fmt.Errorf("activity date/time must be YYYY-MM-DD and HH:MM:SS")
	}
	return start, nil
}

func parseAttendanceDate(raw string) (time.Time, error) {
	location, err := singapore()
	if err != nil {
		return time.Time{}, err
	}
	clean := strings.TrimSpace(strings.ReplaceAll(raw, "--", "-"))
	for _, layout := range []string{"2 Jan 2006", "2006-01-02", "2006/01/02", "02-01-2006"} {
		if date, err := time.ParseInLocation(layout, clean, location); err == nil {
			return date, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized attendance date %q", raw)
}

func parseAttendanceUntil(raw string) (time.Time, error) {
	location, err := singapore()
	if err != nil {
		return time.Time{}, err
	}
	until, err := time.ParseInLocation("2006-01-02", raw, location)
	if err != nil {
		return time.Time{}, fmt.Errorf("end date must be YYYY-MM-DD: %w", err)
	}
	if until.Format("2006-01-02") != raw {
		return time.Time{}, fmt.Errorf("end date must be YYYY-MM-DD: %q", raw)
	}
	return until, nil
}

func attendanceTimestamp(date time.Time, rawClock string) (time.Time, bool, error) {
	clock := strings.TrimSpace(rawClock)
	if clock == "" || clock == "00:00" || clock == "--:--" || strings.EqualFold(clock, "null") || strings.EqualFold(clock, "none") {
		return time.Time{}, false, nil
	}
	hours, minutes := 0, 0
	if _, err := fmt.Sscanf(clock, "%d:%d", &hours, &minutes); err != nil || hours < 0 || hours > 23 || minutes < 0 || minutes > 59 || fmt.Sprintf("%02d:%02d", hours, minutes) != clock {
		return time.Time{}, false, fmt.Errorf("invalid attendance time %q", rawClock)
	}
	return time.Date(date.Year(), date.Month(), date.Day(), hours, minutes, 0, 0, date.Location()), true, nil
}

func stagePhoto(ctx context.Context, adb *adbClient, output, remoteName string) (string, int64, error) {
	ext := filepath.Ext(remoteName)
	if ext == "" || strings.ContainsAny(ext, `/\`) {
		return "", 0, fmt.Errorf("download has no safe extension: %q", remoteName)
	}
	if err := os.MkdirAll(output, 0o700); err != nil {
		return "", 0, err
	}
	expectedSize, err := adb.waitStablePictureSize(ctx, remoteName, 8*time.Second)
	if err != nil {
		return "", 0, err
	}
	file, err := os.CreateTemp(output, ".download-*.part"+ext)
	if err != nil {
		return "", 0, err
	}
	staged := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(staged)
		return "", 0, err
	}
	if err := adb.pull(ctx, remoteName, staged, expectedSize); err != nil {
		os.Remove(staged)
		return "", 0, err
	}
	return staged, expectedSize, nil
}

func finalizePhoto(ctx context.Context, staged, final string, timestamp time.Time) error {
	if _, err := os.Stat(final); err == nil {
		return fmt.Errorf("output already exists: %s", final)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := writeMetadata(ctx, staged, timestamp); err != nil {
		return err
	}
	if err := os.Rename(staged, final); err != nil {
		return fmt.Errorf("save %s: %w", final, err)
	}
	return nil
}

func writeMetadata(ctx context.Context, file string, timestamp time.Time) error {
	stamp := timestamp.Format("2006:01:02 15:04:05")
	fileStamp := timestamp.Format("2006:01:02 15:04:05-07:00")
	args := []string{
		"-overwrite_original",
		"-DateTimeOriginal=" + stamp,
		"-CreateDate=" + stamp,
		"-FileModifyDate=" + fileStamp,
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-FileCreateDate="+fileStamp)
	}
	args = append(args, file)
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(callCtx, "exiftool", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ExifTool failed for %s: %w: %s", file, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// samePixels compares the decoded pixels, since downloaded copies may have
// different metadata or compression while showing the same photo.
func samePixels(a, b string) (bool, error) {
	first, err := decodeImage(a)
	if err != nil {
		return false, err
	}
	second, err := decodeImage(b)
	if err != nil {
		return false, err
	}
	left, right := first.Bounds(), second.Bounds()
	if left.Dx() != right.Dx() || left.Dy() != right.Dy() {
		return false, nil
	}
	for y := 0; y < left.Dy(); y++ {
		for x := 0; x < left.Dx(); x++ {
			r1, g1, b1, a1 := first.At(left.Min.X+x, left.Min.Y+y).RGBA()
			r2, g2, b2, a2 := second.At(right.Min.X+x, right.Min.Y+y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false, nil
			}
		}
	}
	return true, nil
}

func decodeImage(file string) (image.Image, error) {
	reader, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	img, _, err := image.Decode(reader)
	if err != nil {
		return nil, fmt.Errorf("decode %s (activity supports JPEG, PNG and GIF): %w", file, err)
	}
	return img, nil
}
