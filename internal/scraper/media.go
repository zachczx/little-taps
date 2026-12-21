package scraper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata"
)

func singapore() (*time.Location, error) {
	return time.LoadLocation("Asia/Singapore")
}

// ParseActivityStart parses an activity date and first-photo time in Singapore time.
func ParseActivityStart(date, clock string) (time.Time, error) {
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
	expectedSize, err := adb.waitStablePictureSize(ctx, remoteName, adb.paced(8*time.Second))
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

// undatedPhoto is a saved photo that is not a JPEG, so only its file times
// carry its timestamp.
type undatedPhoto struct {
	file  string
	stamp time.Time
}

// undatedPhotos collects such photos during a run, to offer ExifTool for them
// at the end.
type undatedPhotos struct {
	photos []undatedPhoto
}

func (u *undatedPhotos) add(file string, stamp time.Time) {
	if u != nil {
		u.photos = append(u.photos, undatedPhoto{file: file, stamp: stamp})
	}
}

// finalizePhoto writes the timestamp into a staged photo and moves it to its
// final name. A photo that is not a JPEG gets only file times; it is added to
// undated and a warning is reported.
func finalizePhoto(adb *adbClient, undated *undatedPhotos, staged, final string, timestamp time.Time) error {
	if _, err := os.Stat(final); err == nil {
		return fmt.Errorf("output already exists: %s", final)
	} else if !os.IsNotExist(err) {
		return err
	}
	exif, err := stampPhoto(staged, timestamp)
	if err != nil {
		return err
	}
	if err := os.Rename(staged, final); err != nil {
		return fmt.Errorf("save %s: %w", final, err)
	}
	if !exif {
		undated.add(final, timestamp)
		adb.emit(Event{Kind: "warning", Message: "Saved a photo that is not a JPEG; only its file times were set", File: final})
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
	return equalImages(first, second), nil
}

// equalImages reports whether two images show the same pixels. Common decoder
// outputs are compared row by row on their raw buffers; other combinations use
// the slower per-pixel colour comparison.
func equalImages(first, second image.Image) bool {
	left, right := first.Bounds(), second.Bounds()
	if left.Dx() != right.Dx() || left.Dy() != right.Dy() {
		return false
	}
	switch a := first.(type) {
	case *image.YCbCr:
		if b, ok := second.(*image.YCbCr); ok && a.SubsampleRatio == b.SubsampleRatio && left == right {
			return equalYCbCr(a, b)
		}
	case *image.Gray:
		if b, ok := second.(*image.Gray); ok && left == right {
			return equalRows(a.Pix, b.Pix, a.Stride, b.Stride, a.PixOffset, b.PixOffset, left, 1)
		}
	case *image.RGBA:
		if b, ok := second.(*image.RGBA); ok && left == right {
			return equalRows(a.Pix, b.Pix, a.Stride, b.Stride, a.PixOffset, b.PixOffset, left, 4)
		}
	case *image.NRGBA:
		if b, ok := second.(*image.NRGBA); ok && left == right {
			return equalRows(a.Pix, b.Pix, a.Stride, b.Stride, a.PixOffset, b.PixOffset, left, 4)
		}
	}
	for y := 0; y < left.Dy(); y++ {
		for x := 0; x < left.Dx(); x++ {
			r1, g1, b1, a1 := first.At(left.Min.X+x, left.Min.Y+y).RGBA()
			r2, g2, b2, a2 := second.At(right.Min.X+x, right.Min.Y+y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}

func equalRows(a, b []byte, strideA, strideB int, offsetA, offsetB func(x, y int) int, bounds image.Rectangle, bytesPerPixel int) bool {
	width := bounds.Dx() * bytesPerPixel
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		i, j := offsetA(bounds.Min.X, y), offsetB(bounds.Min.X, y)
		if !bytes.Equal(a[i:i+width], b[j:j+width]) {
			return false
		}
	}
	return true
}

func equalYCbCr(a, b *image.YCbCr) bool {
	bounds := a.Rect
	width := bounds.Dx()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		i, j := a.YOffset(bounds.Min.X, y), b.YOffset(bounds.Min.X, y)
		if !bytes.Equal(a.Y[i:i+width], b.Y[j:j+width]) {
			return false
		}
		// Chroma rows may be shared by several luma rows; comparing them again
		// is redundant but keeps the indexing simple and correct.
		ci, cj := a.COffset(bounds.Min.X, y), b.COffset(bounds.Min.X, y)
		chromaWidth := a.COffset(bounds.Max.X-1, y) - ci + 1
		if !bytes.Equal(a.Cb[ci:ci+chromaWidth], b.Cb[cj:cj+chromaWidth]) ||
			!bytes.Equal(a.Cr[ci:ci+chromaWidth], b.Cr[cj:cj+chromaWidth]) {
			return false
		}
	}
	return true
}

// validatePhoto decodes formats the scraper can read, so a cut-short download
// that still matched the device size is not saved. Other formats are accepted.
func validatePhoto(file string) error {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".jpg", ".jpeg", ".png", ".gif":
		_, err := decodeImage(file)
		return err
	default:
		return nil
	}
}

// fileDigest returns the SHA-256 of a file's bytes.
func fileDigest(file string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	reader, err := os.Open(file)
	if err != nil {
		return digest, err
	}
	defer reader.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, reader); err != nil {
		return digest, err
	}
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

func decodeImage(file string) (image.Image, error) {
	reader, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	img, _, err := image.Decode(reader)
	if err != nil {
		return nil, fmt.Errorf("decode %s (supported formats: JPEG, PNG and GIF): %w", file, err)
	}
	return img, nil
}
