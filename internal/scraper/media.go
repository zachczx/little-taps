package scraper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path"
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

// devicePhoto is one photo the app downloaded. The app writes the file the
// server sent to appDownloadDir, then saves a re-encoded copy, rotated
// upright, to Pictures. The run's PhotoSource picks which copy is saved;
// both are removed after saving.
type devicePhoto struct {
	pictures     string // copy in Pictures, whose arrival signals the download
	picturesSize int64
	appCopy      string // the server's copy in appDownloadDir; empty if absent
	appCopySize  int64
	source       string // copy that was pulled: appCopy or pictures
	sourceSize   int64
	ext          string // extension for the saved file, from its contents
}

// appCopyName gives the app-folder name for a Pictures download. From a
// message photo the app keeps the server's <id>.png (a JPEG, despite the
// name) and saves <id>.png.jpg to Pictures; from the Activities feed's photo
// viewer it keeps <id>.jpg and saves a copy of the same name to Pictures.
func appCopyName(picturesName string) string {
	stem := strings.TrimSuffix(picturesName, filepath.Ext(picturesName))
	if filepath.Ext(stem) == "" {
		return picturesName
	}
	return stem
}

func stagePhoto(ctx context.Context, adb *adbClient, output, remoteName string) (string, devicePhoto, error) {
	if err := checkPictureName(remoteName); err != nil {
		return "", devicePhoto{}, err
	}
	ext := strings.ToLower(filepath.Ext(remoteName))
	if ext == "" || strings.ContainsAny(ext, `/\`) {
		return "", devicePhoto{}, fmt.Errorf("download has no safe extension: %q", remoteName)
	}
	if err := os.MkdirAll(output, 0o700); err != nil {
		return "", devicePhoto{}, err
	}
	photo := devicePhoto{pictures: path.Join(picturesDir, remoteName), ext: ext}
	size, err := adb.waitStableSize(ctx, photo.pictures, adb.paced(8*time.Second))
	if err != nil {
		return "", devicePhoto{}, err
	}
	photo.picturesSize, photo.source, photo.sourceSize = size, photo.pictures, size
	remote := path.Join(appDownloadDir, appCopyName(remoteName))
	_, exists, err := adb.remoteSize(ctx, remote)
	if err != nil {
		return "", devicePhoto{}, err
	}
	if exists {
		size, err := adb.waitStableSize(ctx, remote, adb.paced(8*time.Second))
		if err != nil {
			return "", devicePhoto{}, err
		}
		photo.appCopy, photo.appCopySize = remote, size
		if adb.photoSource != RecompressedPhotos {
			photo.source, photo.sourceSize = remote, size
		}
	}
	if adb.photoSource != RecompressedPhotos && photo.source == photo.pictures && !adb.warnedNoAppCopy {
		adb.warnedNoAppCopy = true
		adb.emit(Event{Kind: "warning", Message: "The app's own copy of the photo was not found; saving the smaller re-encoded copy from Pictures"})
	}

	file, err := os.CreateTemp(output, ".download-*.part")
	if err != nil {
		return "", devicePhoto{}, err
	}
	pulled := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(pulled)
		return "", devicePhoto{}, err
	}
	if err := adb.pull(ctx, photo.source, pulled, photo.sourceSize); err != nil {
		os.Remove(pulled)
		return "", devicePhoto{}, err
	}
	if photo.ext, err = imageExt(pulled, ext); err != nil {
		os.Remove(pulled)
		return "", devicePhoto{}, err
	}
	// The staged name carries the real extension, which validatePhoto reads.
	staged := pulled + photo.ext
	if err := os.Rename(pulled, staged); err != nil {
		os.Remove(pulled)
		return "", devicePhoto{}, err
	}
	// Rotating before the duplicate check keeps it comparing upright pixels.
	// The Pictures copy is already upright.
	if photo.ext == ".jpg" && photo.source != photo.pictures {
		if err := uprightPhoto(ctx, adb, staged); err != nil {
			os.Remove(staged)
			return "", devicePhoto{}, err
		}
	}
	return staged, photo, nil
}

// imageExt names a file's format from its first bytes, since the app's own
// copies end in .png but hold JPEG data. Unknown formats keep fallback.
func imageExt(file, fallback string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 8)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}):
		return ".jpg", nil
	case bytes.HasPrefix(head, pngHeader):
		return ".png", nil
	case bytes.HasPrefix(head, []byte("GIF8")):
		return ".gif", nil
	}
	return fallback, nil
}

// removeDownload deletes a staged photo's device copies, each only if it
// still has the size recorded when it was staged.
func (a *adbClient) removeDownload(ctx context.Context, photo devicePhoto) error {
	var errs []error
	if photo.appCopy != "" {
		errs = append(errs, a.removeRemote(ctx, photo.appCopy, photo.appCopySize))
	}
	errs = append(errs, a.removeRemote(ctx, photo.pictures, photo.picturesSize))
	return errors.Join(errs...)
}

// undatedPhoto is a saved photo the scraper could not write capture dates
// into, such as a GIF, so only its file times carry its timestamp.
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

// set changes the timestamp of a photo already collected, or adds it.
func (u *undatedPhotos) set(file string, stamp time.Time) {
	if u == nil {
		return
	}
	for i := range u.photos {
		if u.photos[i].file == file {
			u.photos[i].stamp = stamp
			return
		}
	}
	u.add(file, stamp)
}

// finalizePhoto writes the timestamp into a staged photo and moves it to its
// final name. A photo that needs ExifTool gets only file times; it is added to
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
		adb.emit(Event{Kind: "warning", Message: "Saved a photo that Little Taps cannot write a capture date into; only its file times were set", File: final})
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
