package scraper

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pngWith inserts chunks into a plain PNG, before or after its image data.
func pngWith(t *testing.T, before, after []byte) []byte {
	t.Helper()
	plain := encodePNG(t, color.RGBA{R: 90, A: 255})
	chunks, err := pngChunks(plain)
	if err != nil {
		t.Fatal(err)
	}
	head, tail := chunks[0].end, chunks[len(chunks)-1].start
	return slices.Concat(plain[:head], before, plain[head:tail], after, plain[tail:])
}

func xmpChunk(packet string) []byte {
	return appendPNGChunk(nil, "iTXt", xmpHeader, []byte(packet))
}

// xmpWith wraps descriptions in a packet such as other programs write.
func xmpWith(descriptions string) string {
	return `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		descriptions + `</rdf:RDF></x:xmpmeta>`
}

// pngMetadata returns a PNG's EXIF date and XMP packet, checking that there
// is one of each, that the XMP is well formed and that the image decodes to
// the same pixels as before.
func pngMetadata(t *testing.T, before, after []byte) (exifDate, xmp string) {
	t.Helper()
	chunks, err := pngChunks(after)
	if err != nil {
		t.Fatal(err)
	}
	var exifs, xmps int
	for _, chunk := range chunks {
		switch {
		case chunk.kind == "eXIf":
			exifs++
			exifDate, _ = tiffCaptureDate(chunk.content)
		case bytes.HasPrefix(chunk.content, []byte(xmpKeyword)):
			xmps++
			_, packet, err := splitXMP(chunk.content)
			if err != nil {
				t.Fatal(err)
			}
			xmp = string(packet)
		}
	}
	if exifs != 1 || xmps != 1 {
		t.Fatalf("%d eXIf and %d XMP chunks, want one of each", exifs, xmps)
	}
	for decoder := xml.NewDecoder(strings.NewReader(xmp)); ; {
		if _, err := decoder.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("XMP is not well formed: %v\n%s", err, xmp)
		}
	}
	// Decoding also checks the CRC of every chunk.
	want, err := png.Decode(bytes.NewReader(before))
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(after))
	if err != nil {
		t.Fatalf("rewritten PNG does not decode: %v", err)
	}
	if !equalImages(want, got) {
		t.Fatal("the pixels changed")
	}
	return exifDate, xmp
}

func TestSetPNGDates(t *testing.T) {
	stamp := time.Date(2025, 12, 19, 11, 0, 5, 0, time.UTC)
	const exifWant, xmpWant = "2025:12:19 11:00:05", "2025-12-19T11:00:05"
	camera := appendPNGChunk(nil, "eXIf", cameraTIFF(binary.BigEndian, "2001:01:01 00:00:00"))
	note := appendPNGChunk(nil, "tEXt", []byte("Comment\x00kept"))
	for name, test := range map[string]struct {
		data []byte
		want []string // text the new file must hold
	}{
		"plain":             {data: pngWith(t, nil, nil)},
		"other text":        {data: pngWith(t, note, note), want: []string{string(note)}},
		"EXIF":              {data: pngWith(t, camera, nil)},
		"EXIF after pixels": {data: pngWith(t, nil, camera)},
		"XMP without a date": {
			data: pngWith(t, xmpChunk(xmpWith(`<rdf:Description rdf:about='uuid:1' xmlns:dc="http://purl.org/dc/elements/1.1/" dc:format="image/png"/>`)), nil),
			want: []string{`dc:format="image/png"`, `rdf:about='uuid:1' xmlns:exif=`},
		},
		"XMP date attribute": {
			data: pngWith(t, nil, xmpChunk(xmpWith(`<rdf:Description rdf:about="" xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:DateTimeOriginal="2001-01-01T00:00:00" exif:PixelXDimension="2"/>`))),
			want: []string{`exif:PixelXDimension="2"`},
		},
		"XMP date element": {
			data: pngWith(t, xmpChunk(xmpWith(`<rdf:Description rdf:about="" xmlns:exif="http://ns.adobe.com/exif/1.0/"><exif:DateTimeOriginal>2001-01-01T00:00:00+08:00</exif:DateTimeOriginal></rdf:Description>`)), nil),
		},
	} {
		t.Run(name, func(t *testing.T) {
			original := bytes.Clone(test.data)
			out, err := setPNGDates(test.data, stamp)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(original, test.data) {
				t.Fatal("the input was changed")
			}
			exifDate, xmp := pngMetadata(t, test.data, out)
			if exifDate != exifWant || !strings.Contains(xmp, xmpWant) || strings.Contains(xmp, "2001") {
				t.Fatalf("EXIF date %q, XMP:\n%s", exifDate, xmp)
			}
			for _, part := range test.want {
				if !strings.Contains(string(out), part) {
					t.Errorf("%q is missing", part)
				}
			}
			// Dating it again changes the dates in place.
			again, err := setPNGDates(out, stamp.Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			exifDate, xmp = pngMetadata(t, test.data, again)
			if len(again) != len(out) || exifDate != "2025:12:19 12:00:05" || !strings.Contains(xmp, "2025-12-19T12:00:05") || strings.Contains(xmp, xmpWant) {
				t.Fatalf("second write: %d bytes, was %d; EXIF date %q, XMP:\n%s", len(again), len(out), exifDate, xmp)
			}
		})
	}
}

func TestSetPNGDatesLeavesUnusualMetadata(t *testing.T) {
	exif := appendPNGChunk(nil, "eXIf", cameraTIFF(binary.BigEndian, "2001:01:01 00:00:00"))
	plainXMP := xmpChunk(newXMP(time.Now()))
	for name, before := range map[string][]byte{
		"broken EXIF":    appendPNGChunk(nil, "eXIf", []byte("not TIFF data")),
		"repeated EXIF":  slices.Concat(exif, exif),
		"repeated XMP":   slices.Concat(plainXMP, plainXMP),
		"compressed XMP": appendPNGChunk(nil, "iTXt", []byte(xmpKeyword+"\x00\x01\x00\x00\x00"), []byte("x")),
		"cut-short XMP":  appendPNGChunk(nil, "iTXt", []byte(xmpKeyword+"\x00")),
		"no RDF":         xmpChunk("<x:xmpmeta/>"),
		"other prefix":   xmpChunk(xmpWith(`<rdf:Description xmlns:e="http://ns.adobe.com/exif/1.0/" e:DateTimeOriginal="2001-01-01"/>`)),
	} {
		if _, err := setPNGDates(pngWith(t, before, nil), time.Now()); !errors.Is(err, errNeedsExifTool) {
			t.Errorf("%s: got %v, want it left to ExifTool", name, err)
		}
	}
	whole := pngWith(t, nil, nil)
	for name, data := range map[string][]byte{
		"cut short":   whole[:len(whole)-5],
		"huge length": slices.Concat(pngHeader, []byte("\xff\xff\xff\xffIHDR12345678")),
	} {
		if _, err := setPNGDates(data, time.Now()); err == nil || errors.Is(err, errNeedsExifTool) {
			t.Errorf("%s: got %v, want a damaged file error", name, err)
		}
	}
}

func TestExifToolReadsPNGDates(t *testing.T) {
	if !exifToolAvailable() {
		t.Skip("ExifTool is not installed")
	}
	file := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(file, pngWith(t, nil, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp, err := ParseActivityStart("2025-12-19", "11:00:05")
	if err != nil {
		t.Fatal(err)
	}
	read := func(want string) {
		t.Helper()
		got, err := exec.Command("exiftool", "-s3", "-EXIF:DateTimeOriginal", "-EXIF:CreateDate", "-XMP-exif:DateTimeOriginal", file).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, got)
		}
		if lines := strings.Fields(strings.ReplaceAll(string(got), want, "ok")); !slices.Equal(lines, []string{"ok", "ok", "ok"}) {
			t.Fatalf("ExifTool reads %q, want %q three times", got, want)
		}
		if warnings, err := exec.Command("exiftool", "-validate", "-warning", "-error", "-s3", file).CombinedOutput(); err != nil || strings.TrimSpace(string(warnings)) != "OK" {
			t.Fatalf("ExifTool validation: %v: %s", err, warnings)
		}
	}
	if err := writePhotoDates(file, stamp); err != nil {
		t.Fatal(err)
	}
	read("2025:12:19 11:00:05")
	// A photo that ExifTool dated in an earlier version can be dated again.
	if err := os.WriteFile(file, pngWith(t, nil, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := exifToolWrite(context.Background(), file, stamp); err != nil {
		t.Fatal(err)
	}
	if err := writePhotoDates(file, stamp.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	read("2025:12:19 11:01:05")
}

func TestRetimeWithoutExifTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	folder := t.TempDir()
	pngFile, gifFile := filepath.Join(folder, "2025-12-19_110005_000.png"), filepath.Join(folder, "2025-12-19_110006_001.gif")
	if err := os.WriteFile(pngFile, pngWith(t, nil, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	photo, err := png.Decode(bytes.NewReader(pngWith(t, nil, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := gif.Encode(&data, photo, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifFile, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []string
	result, err := RetimeWithReport(context.Background(), folder, func(line string) { lines = append(lines, line) })
	if err != nil || result != (RetimeResult{Updated: 1, Skipped: 1}) || !strings.Contains(strings.Join(lines, "\n"), "install ExifTool") {
		t.Fatalf("retime = %+v, %v, %q", result, err, lines)
	}
	want, err := ParseActivityStart("2025-12-19", "11:00:05")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := ReadCaptureTime(pngFile); err != nil || !ok || !got.Equal(want) {
		t.Fatalf("ReadCaptureTime = %v, %v, %v; want %v", got, ok, err, want)
	}
	if after, err := os.ReadFile(gifFile); err != nil || !bytes.Equal(after, data.Bytes()) {
		t.Fatalf("the skipped GIF was changed: %v", err)
	}
}
