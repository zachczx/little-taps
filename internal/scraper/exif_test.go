package scraper

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"little-taps/internal/alert"
)

// readJPEGExif returns the tags of a JPEG's IFD0 and Exif directory, with
// ASCII values as text and SHORT values as decimal digits.
func readJPEGExif(t *testing.T, data []byte) (ifd0, exif map[uint16]string) {
	t.Helper()
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xFF && data[pos+1] != 0xDA; {
		marker, end := data[pos+1], pos+2+int(binary.BigEndian.Uint16(data[pos+2:]))
		content := data[pos+4 : end]
		pos = end
		if marker != 0xE1 || !bytes.HasPrefix(content, exifHeader) {
			continue
		}
		raw := content[len(exifHeader):]
		td := &tiffData{data: raw, order: binary.LittleEndian}
		if string(raw[:2]) == "MM" {
			td.order = binary.BigEndian
		}
		read := func(offset uint32) (map[uint16]string, uint32) {
			entries, _, err := td.readIFD(offset)
			if err != nil {
				t.Fatal(err)
			}
			tags := map[uint16]string{}
			var exifOffset uint32
			for _, entry := range entries {
				switch {
				case entry.tag == tagExifIFD:
					exifOffset = td.order.Uint32(entry.value[:])
				case entry.kind == tiffASCII:
					at := td.order.Uint32(entry.value[:])
					tags[entry.tag] = strings.TrimRight(string(raw[at:at+entry.count]), "\x00")
				case entry.kind == tiffShort:
					tags[entry.tag] = fmt.Sprint(td.order.Uint16(entry.value[:]))
				}
			}
			return tags, exifOffset
		}
		ifd0, exifOffset := read(td.order.Uint32(raw[4:]))
		if exifOffset != 0 {
			exif, _ = read(exifOffset)
		}
		return ifd0, exif
	}
	t.Fatal("no EXIF segment")
	return nil, nil
}

func encodePNG(t *testing.T, fill color.Color) []byte {
	t.Helper()
	photo := image.NewRGBA(image.Rect(0, 0, 2, 2))
	photo.Set(0, 0, fill)
	var buf bytes.Buffer
	if err := png.Encode(&buf, photo); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// jpegWithExif inserts tiff as an Exif APP1 segment after SOI.
func jpegWithExif(t *testing.T, tiff []byte) []byte {
	t.Helper()
	plain := encodeJPEG(t, color.RGBA{B: 120, A: 255})
	out, err := replaceSegment(plain, 2, 2, tiff)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// cameraTIFF builds EXIF data such as a camera writes: IFD0 with Orientation
// and an Exif directory holding only DateTimeOriginal.
func cameraTIFF(order byteOrder, original string) []byte {
	td := &tiffData{order: order}
	if order == binary.BigEndian {
		td.data = []byte{'M', 'M', 0, 42, 0, 0, 0, 8}
	} else {
		td.data = []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	}
	// IFD0 at 8 with two entries, then the Exif directory, then its value.
	ifd0 := 8
	exifAt := uint32(ifd0 + 2 + 2*12 + 4)
	valueAt := exifAt + 2 + 12 + 4
	orientation := td.shortEntry(tagOrientation, 6)
	td.appendIFD([]ifdEntry{orientation, td.offsetEntry(tagExifIFD, tiffLong, 1, exifAt)}, 0)
	td.appendIFD([]ifdEntry{td.offsetEntry(tagDateTimeOriginal, tiffASCII, exifDateLength, valueAt)}, 0)
	td.appendValue([]byte(original + "\x00"))
	return td.data
}

func TestSetJPEGDatesAddsExifToPlainJPEG(t *testing.T) {
	stamp, err := ParseActivityStart("2025-12-19", "11:00:05")
	if err != nil {
		t.Fatal(err)
	}
	plain := encodeJPEG(t, color.RGBA{R: 200, A: 255})
	out, err := setJPEGDates(plain, stamp)
	if err != nil {
		t.Fatal(err)
	}
	_, exif := readJPEGExif(t, out)
	if exif[tagDateTimeOriginal] != "2025:12:19 11:00:05" || exif[tagCreateDate] != "2025:12:19 11:00:05" {
		t.Fatalf("dates = %v", exif)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("rewritten JPEG does not decode: %v", err)
	}
}

func TestSetJPEGDatesKeepsExistingExif(t *testing.T) {
	stamp, err := ParseActivityStart("2025-12-19", "08:45:00")
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range []byteOrder{binary.LittleEndian, binary.BigEndian} {
		original := jpegWithExif(t, cameraTIFF(order, "2001:01:01 00:00:00"))
		out, err := setJPEGDates(original, stamp)
		if err != nil {
			t.Fatal(err)
		}
		ifd0, exif := readJPEGExif(t, out)
		if ifd0[tagOrientation] != "6" {
			t.Fatalf("%v: orientation lost: %v", order, ifd0)
		}
		if exif[tagDateTimeOriginal] != "2025:12:19 08:45:00" || exif[tagCreateDate] != "2025:12:19 08:45:00" {
			t.Fatalf("%v: dates = %v", order, exif)
		}
		// Both tags now exist, so writing again changes them in place.
		again, err := setJPEGDates(out, stamp.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if len(again) != len(out) {
			t.Fatalf("%v: second write grew the file from %d to %d bytes", order, len(out), len(again))
		}
		if _, exif := readJPEGExif(t, again); exif[tagCreateDate] != "2025:12:19 09:45:00" {
			t.Fatalf("%v: second write dates = %v", order, exif)
		}
	}
}

func TestSetJPEGDatesRejectsOtherFormats(t *testing.T) {
	if _, err := setJPEGDates([]byte("\x89PNG\r\n\x1a\n"), time.Now()); !errors.Is(err, errNotJPEG) {
		t.Fatalf("PNG must be reported as not a JPEG, got %v", err)
	}
	if _, err := setJPEGDates([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xFF}, time.Now()); err == nil || errors.Is(err, errNotJPEG) {
		t.Fatalf("a cut-short JPEG must fail, got %v", err)
	}
}

func TestStampPhotoSetsFileTimes(t *testing.T) {
	stamp, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	photo := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(photo, encodeJPEG(t, color.RGBA{G: 10, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	pngPhoto := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(pngPhoto, encodePNG(t, color.RGBA{G: 10, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "photo.gif")
	if err := os.WriteFile(other, []byte("GIF89a"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, wantExif := range map[string]bool{photo: true, pngPhoto: true, other: false} {
		exif, err := stampPhoto(file, stamp)
		if err != nil || exif != wantExif {
			t.Fatalf("%s: exif=%v err=%v", file, exif, err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(stamp) {
			t.Fatalf("%s modified at %v, want %v", file, info.ModTime(), stamp)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("temporary files were left behind: %v", entries)
	}
	if _, err := exec.LookPath("exiftool"); err == nil {
		got, err := exec.Command("exiftool", "-s3", "-DateTimeOriginal", "-CreateDate", photo).Output()
		if err != nil {
			t.Fatal(err)
		}
		if want := "2025:12:19 11:00:00\n2025:12:19 11:00:00"; strings.TrimSpace(strings.ReplaceAll(string(got), "\r", "")) != want {
			t.Fatalf("ExifTool reads %q, want %q", got, want)
		}
	}
}

func TestOfferExifTool(t *testing.T) {
	notify, _ := alert.New("off")
	stamp := time.Now()
	undated := &undatedPhotos{}
	undated.add(filepath.Join(t.TempDir(), "photo.gif"), stamp)

	run := func(confirm func(context.Context, int) (bool, error)) (asked int, events []Event, err error) {
		interaction := Interaction{ConfirmExifTool: func(ctx context.Context, count int) (bool, error) {
			asked = count
			return confirm(ctx, count)
		}}
		if confirm == nil {
			interaction.ConfirmExifTool = nil
		}
		err = offerExifTool(context.Background(), undated, "photos", notify, interaction, func(event Event) { events = append(events, event) })
		return asked, events, err
	}

	if err := offerExifTool(context.Background(), &undatedPhotos{}, "photos", notify, Interaction{
		ConfirmExifTool: func(context.Context, int) (bool, error) { t.Fatal("asked with no undated photos"); return false, nil },
	}, func(Event) {}); err != nil {
		t.Fatal(err)
	}

	t.Run("without ExifTool", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		asked, events, err := run(func(context.Context, int) (bool, error) { return true, nil })
		if err != nil || asked != 0 || len(events) != 1 || !strings.Contains(events[0].Message, "Install ExifTool") {
			t.Fatalf("asked=%d events=%v err=%v", asked, events, err)
		}
	})

	t.Run("declined", func(t *testing.T) {
		if !exifToolAvailable() {
			t.Skip("ExifTool is not installed")
		}
		asked, events, err := run(func(context.Context, int) (bool, error) { return false, nil })
		if err != nil || asked != 1 || len(events) != 1 || !strings.Contains(events[0].Message, "retime") {
			t.Fatalf("asked=%d events=%v err=%v", asked, events, err)
		}
	})

	t.Run("no prompt available", func(t *testing.T) {
		if !exifToolAvailable() {
			t.Skip("ExifTool is not installed")
		}
		_, events, err := run(nil)
		if err != nil || len(events) != 1 || !strings.Contains(events[0].Message, "retime") {
			t.Fatalf("events=%v err=%v", events, err)
		}
	})
}

func TestReadCaptureTimeFromPNG(t *testing.T) {
	stamp, err := ParseActivityStart("2025-12-19", "11:00:05")
	if err != nil {
		t.Fatal(err)
	}
	tiff, err := setTIFFDates([]byte{'I', 'I', 42, 0, 8, 0, 0, 0, 0, 0, 0, 0, 0, 0}, stamp)
	if err != nil {
		t.Fatal(err)
	}
	chunk := func(kind string, content []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(content)))
		out = append(append(out, kind...), content...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
	}
	header, exif, pixels := chunk("IHDR", make([]byte, 13)), chunk("eXIf", tiff), chunk("IDAT", []byte{1, 2, 3})
	for name, test := range map[string]struct {
		data []byte
		ok   bool
	}{
		"dated":     {slices.Concat(pngHeader, header, exif, pixels), true},
		"undated":   {slices.Concat(pngHeader, header, pixels), false},
		"cut short": {slices.Concat(pngHeader, header, exif[:len(exif)-20]), false},
		"huge size": {slices.Concat(pngHeader, []byte("\xff\xff\xff\xffeXIf")), false},
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "photo.png")
			if err := os.WriteFile(file, test.data, 0o600); err != nil {
				t.Fatal(err)
			}
			got, ok, err := ReadCaptureTime(file)
			if err != nil || ok != test.ok || (ok && !got.Equal(stamp)) {
				t.Fatalf("ReadCaptureTime = %v, %v, %v; want ok=%v", got, ok, err, test.ok)
			}
		})
	}
}

func TestReadCaptureTimeRoundTrips(t *testing.T) {
	stamp, err := ParseActivityStart("2025-12-19", "11:00:05")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dated := filepath.Join(dir, "dated.jpg")
	out, err := setJPEGDates(encodeJPEG(t, color.RGBA{G: 200, A: 255}), stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dated, out, 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadCaptureTime(dated)
	if err != nil || !ok || !got.Equal(stamp) {
		t.Fatalf("ReadCaptureTime = %v, %v, %v; want %v", got, ok, err, stamp)
	}

	plain := filepath.Join(dir, "plain.jpg")
	if err := os.WriteFile(plain, encodeJPEG(t, color.RGBA{B: 200, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCaptureTime(plain); ok || err != nil {
		t.Fatalf("a JPEG without EXIF has no capture time, got ok=%v err=%v", ok, err)
	}
	notJPEG := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(notJPEG, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCaptureTime(notJPEG); ok || err != nil {
		t.Fatalf("a non-JPEG has no capture time, got ok=%v err=%v", ok, err)
	}
}
