package scraper

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"small-app-scraper/internal/proc"
)

// The app's own copy of a photo keeps the camera's EXIF orientation tag
// instead of rotating its pixels. Viewers that read the tag show it upright,
// but anything that drops metadata shows it sideways. jpegtran, which is
// optional, rotates the compressed data without re-encoding it, so the
// scraper can save upright pixels at the server's quality.

const (
	tagOrientation     = 0x0112
	tagPixelXDimension = 0xA002 // ExifImageWidth
	tagPixelYDimension = 0xA003 // ExifImageHeight
	jpegtranTimeout    = 30 * time.Second
)

// jpegtranOps maps each EXIF orientation to the jpegtran transform that
// shows the photo upright.
var jpegtranOps = map[uint16][]string{
	2: {"-flip", "horizontal"},
	3: {"-rotate", "180"},
	4: {"-flip", "vertical"},
	5: {"-transpose"},
	6: {"-rotate", "90"},
	7: {"-transverse"},
	8: {"-rotate", "270"},
}

// resolveJpegtran finds jpegtran on PATH, or where the libjpeg-turbo
// installer puts it on Windows, which does not add it to PATH.
func resolveJpegtran() (string, bool) {
	if found, err := exec.LookPath("jpegtran"); err == nil {
		return found, true
	}
	if runtime.GOOS != "windows" {
		return "", false
	}
	for _, dir := range []string{`C:\libjpeg-turbo64\bin`, `C:\libjpeg-turbo-gcc64\bin`} {
		if found, err := exec.LookPath(filepath.Join(dir, "jpegtran.exe")); err == nil {
			return found, true
		}
	}
	return "", false
}

// exifOrientation is a JPEG's EXIF orientation and where its value is
// stored, so it can be overwritten in place, with the Exif directory's
// recorded width and height.
type exifOrientation struct {
	value uint16
	at    int // position of the value's two bytes in the file, or -1
	order binary.ByteOrder
	// width and height are the positions of the Exif directory's 4-byte
	// PixelXDimension and PixelYDimension value fields, or -1.
	width, height int
}

// orientationTag finds the EXIF orientation in a JPEG. A photo without the
// tag gives value 0 and at -1.
func orientationTag(data []byte) (exifOrientation, error) {
	none := exifOrientation{at: -1, width: -1, height: -1}
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return none, errNotJPEG
	}
	for pos := 2; ; {
		if pos+4 > len(data) || data[pos] != 0xFF {
			return none, errors.New("malformed JPEG segment")
		}
		marker := data[pos+1]
		if marker == 0xFF {
			pos++
			continue
		}
		if marker == 0xDA || marker == 0xD9 {
			return none, nil
		}
		end := pos + 2 + int(binary.BigEndian.Uint16(data[pos+2:]))
		if end > len(data) || end < pos+4 {
			return none, errors.New("malformed JPEG segment length")
		}
		content := data[pos+4 : end]
		if marker == 0xE1 && bytes.HasPrefix(content, exifHeader) {
			base := pos + 4 + len(exifHeader)
			found, err := tiffOrientation(data[base:end])
			if err != nil || found.at < 0 {
				return none, err
			}
			found.at += base
			if found.width >= 0 && found.height >= 0 {
				found.width += base
				found.height += base
			}
			return found, nil
		}
		pos = end
	}
}

// tiffOrientation reads the orientation tag from IFD0 of EXIF TIFF data.
func tiffOrientation(tiff []byte) (exifOrientation, error) {
	none := exifOrientation{at: -1, width: -1, height: -1}
	if len(tiff) < 8 {
		return none, errors.New("EXIF data is too short")
	}
	t := &tiffData{data: tiff}
	switch string(tiff[:2]) {
	case "II":
		t.order = binary.LittleEndian
	case "MM":
		t.order = binary.BigEndian
	default:
		return none, errors.New("EXIF data has an unknown byte order")
	}
	offset := t.order.Uint32(tiff[4:])
	entries, _, err := t.readIFD(offset)
	if err != nil {
		return none, err
	}
	found := none
	for i, entry := range entries {
		if entry.tag == tagOrientation && entry.kind == tiffShort && entry.count == 1 {
			found.at = int(offset) + 2 + 12*i + 8
			found.value, found.order = t.order.Uint16(tiff[found.at:]), t.order
		}
		if entry.tag == tagExifIFD && entry.count == 1 {
			exifOffset := t.order.Uint32(entry.value[:])
			if exif, _, err := t.readIFD(exifOffset); err == nil {
				found.width, found.height = dimensionFields(exif, int(exifOffset))
			}
		}
	}
	if found.at < 0 {
		return none, nil
	}
	return found, nil
}

// dimensionFields finds the value fields of the Exif directory's width and
// height, when both are there with the same type.
func dimensionFields(entries []ifdEntry, offset int) (int, int) {
	width, height := -1, -1
	var widthKind, heightKind uint16
	for i, entry := range entries {
		field := offset + 2 + 12*i + 8
		switch {
		case entry.tag == tagPixelXDimension && entry.count == 1:
			width, widthKind = field, entry.kind
		case entry.tag == tagPixelYDimension && entry.count == 1:
			height, heightKind = field, entry.kind
		}
	}
	if width < 0 || height < 0 || widthKind != heightKind || (widthKind != tiffShort && widthKind != tiffLong) {
		return -1, -1
	}
	return width, height
}

// swapsAxes reports whether an orientation's transform turns the photo a
// quarter turn, swapping its width and height.
func swapsAxes(orientation uint16) bool {
	return orientation >= 5 && orientation <= 8
}

// errNoJpegtran marks a sideways photo that could not be rotated because
// jpegtran is not installed.
var errNoJpegtran = errors.New("jpegtran is not installed")

// uprightJPEG rotates a JPEG's pixels to match its orientation tag with
// jpegtran, losslessly, then sets the tag to normal. It reports whether the
// file changed. A photo that is already upright is left alone; one whose size
// does not allow a lossless transform is left as it is, with an error.
func uprightJPEG(ctx context.Context, jpegtran, file string) (bool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}
	original, err := orientationTag(data)
	if err != nil {
		return false, fmt.Errorf("read orientation of %s: %w", file, err)
	}
	op, ok := jpegtranOps[original.value]
	if !ok {
		return false, nil
	}
	if jpegtran == "" {
		return false, errNoJpegtran
	}

	temp, err := os.CreateTemp(filepath.Dir(file), ".rotate-*.tmp")
	if err != nil {
		return false, err
	}
	tempName := temp.Name()
	temp.Close()
	defer os.Remove(tempName)

	callCtx, cancel := context.WithTimeout(ctx, jpegtranTimeout)
	defer cancel()
	// -perfect fails instead of trimming edge pixels that cannot move losslessly.
	args := append([]string{"-copy", "all", "-perfect"}, op...)
	args = append(args, "-outfile", tempName, file)
	cmd := exec.CommandContext(callCtx, jpegtran, args...)
	proc.HideWindow(cmd)
	cmd.WaitDelay = 2 * time.Second
	if output, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("jpegtran could not rotate %s: %w: %s", file, err, strings.TrimSpace(string(output)))
	}

	rotated, err := os.ReadFile(tempName)
	if err != nil {
		return false, err
	}
	tag, err := orientationTag(rotated)
	if err != nil {
		return false, fmt.Errorf("read rotated %s: %w", file, err)
	}
	if tag.at < 0 || tag.value != original.value {
		return false, fmt.Errorf("jpegtran did not keep the orientation tag of %s", file)
	}
	tag.order.PutUint16(rotated[tag.at:], 1)
	// jpegtran keeps the Exif width and height as they were.
	if swapsAxes(original.value) && tag.width >= 0 {
		w, h := [4]byte(rotated[tag.width:]), [4]byte(rotated[tag.height:])
		copy(rotated[tag.width:], h[:])
		copy(rotated[tag.height:], w[:])
	}
	if err := os.WriteFile(tempName, rotated, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(tempName, file); err != nil {
		return false, err
	}
	return true, nil
}

// uprightPhoto rotates a staged JPEG when jpegtran is available. Without it,
// or if the rotation fails, the photo keeps its orientation tag and a warning
// is reported once per run.
func uprightPhoto(ctx context.Context, adb *adbClient, file string) error {
	if !adb.jpegtranChecked {
		adb.jpegtran, _ = resolveJpegtran()
		adb.jpegtranChecked = true
	}
	_, err := uprightJPEG(ctx, adb.jpegtran, file)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errNoJpegtran):
		adb.warnRotation("A photo is stored sideways with a rotation tag. Install jpegtran (libjpeg-turbo) to save upright photos without quality loss")
	default:
		adb.warnRotation("Kept a photo's rotation tag: " + err.Error())
	}
	return nil
}

func (a *adbClient) warnRotation(message string) {
	if !a.warnedRotation {
		a.warnedRotation = true
		a.emit(Event{Kind: "warning", Message: message})
	}
}
