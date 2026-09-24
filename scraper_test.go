package main

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseGrid(t *testing.T) {
	xml := `<hierarchy><node resource-id="container"><node resource-id="` + gridDateID + `" text="19 Dec 2025"/><node resource-id="` + dropOffID + `" text="08:45"/><node resource-id="` + pickUpID + `" text="17:30"/></node></hierarchy>`
	details, err := parseGrid([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if !details.visible || details.date != "19 Dec 2025" || details.dropOff != "08:45" || details.pickUp != "17:30" {
		t.Fatalf("unexpected grid: %+v", details)
	}
	if _, err := parseGrid([]byte("<hierarchy>")); err == nil {
		t.Fatal("malformed XML must fail")
	}
}

func TestAttendanceTimestamp(t *testing.T) {
	date, err := parseAttendanceDate("19 Dec 2025")
	if err != nil {
		t.Fatal(err)
	}
	stamp, present, err := attendanceTimestamp(date, "08:45")
	if err != nil || !present || stamp.Format("2006-01-02 15:04:05 -0700") != "2025-12-19 08:45:00 +0800" {
		t.Fatalf("unexpected timestamp: %v, %v, %v", stamp, present, err)
	}
	if _, present, err := attendanceTimestamp(date, "00:00"); err != nil || present {
		t.Fatal("placeholder time should be absent")
	}
	if _, _, err := attendanceTimestamp(date, "25:99"); err == nil {
		t.Fatal("invalid time should fail")
	}
}

func TestSamePixels(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	writePNG(t, a, color.RGBA{R: 255, A: 255})
	writePNG(t, b, color.RGBA{R: 255, A: 255})
	identical, err := samePixels(a, b)
	if err != nil || !identical {
		t.Fatalf("expected identical pixels: %v, %v", identical, err)
	}
	writePNG(t, b, color.RGBA{B: 255, A: 255})
	identical, err = samePixels(a, b)
	if err != nil || identical {
		t.Fatalf("expected different pixels: %v, %v", identical, err)
	}
}

func writePNG(t *testing.T, file string, fill color.Color) {
	t.Helper()
	imageData := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			imageData.Set(x, y, fill)
		}
	}
	output, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(output, imageData); err != nil {
		output.Close()
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRetimeTarget(t *testing.T) {
	stamp, applicable, err := retimeTarget("2025-12-19_0845_left.jpg")
	if err != nil || !applicable || stamp.Format("2006-01-02 15:04:05 -0700") != "2025-12-19 08:30:00 +0800" {
		t.Fatalf("unexpected retime target: %v, %v, %v", stamp, applicable, err)
	}
	if _, applicable, err := retimeTarget("unrelated.jpg"); err != nil || applicable {
		t.Fatal("unrelated file should be skipped")
	}
}

func TestShellQuote(t *testing.T) {
	quoted := shellQuote("a'b; rm -rf x")
	if quoted != `'a'"'"'b; rm -rf x'` {
		t.Fatalf("unsafe shell quoting: %s", quoted)
	}
}

func TestFindActivityResume(t *testing.T) {
	dir := t.TempDir()
	start, err := parseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"2025-12-19_110000_000.jpg", "2025-12-19_110001_001.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count, last, err := findActivityResume(dir, start)
	if err != nil || count != 2 || filepath.Base(last) != "2025-12-19_110001_001.jpg" {
		t.Fatalf("unexpected resume: %d, %q, %v", count, last, err)
	}
	if err := os.Remove(filepath.Join(dir, "2025-12-19_110000_000.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findActivityResume(dir, start); err == nil {
		t.Fatal("sequence gap should fail")
	}
}

func TestWriteMetadataWithExifTool(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("ExifTool is not installed")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "test.jpg")
	output, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	photo := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := jpeg.Encode(output, photo, nil); err != nil {
		output.Close()
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	stamp, err := parseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(context.Background(), file, stamp); err != nil {
		t.Fatal(err)
	}
	actual, err := exec.Command("exiftool", "-s3", "-DateTimeOriginal", file).Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(actual)) != "2025:12:19 11:00:00" {
		t.Fatalf("DateTimeOriginal = %q", actual)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if delta := info.ModTime().Sub(stamp); delta < -time.Second || delta > time.Second {
		t.Fatalf("file modified at %v, expected %v", info.ModTime(), stamp)
	}
}

func TestStagePhotoRejectsChangedDeviceFile(t *testing.T) {
	dir := t.TempDir()
	sizes := []string{"4\n", "4\n", "5\n"}
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		switch args[0] {
		case "shell":
			if len(sizes) == 0 {
				t.Fatal("unexpected extra size check")
			}
			result := sizes[0]
			sizes = sizes[1:]
			return []byte(result), nil
		case "pull":
			if err := os.WriteFile(args[2], []byte("data"), 0o600); err != nil {
				t.Fatal(err)
			}
			return nil, nil
		default:
			t.Fatalf("unexpected ADB command: %v", args)
			return nil, nil
		}
	}}
	if _, _, err := stagePhoto(context.Background(), adb, dir, "photo.jpg"); err == nil || !strings.Contains(err.Error(), "changed during pull") {
		t.Fatalf("expected changed-device-file error, got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("partial local file was left behind: %v", entries)
	}
}

func TestRemovePictureRejectsChangedDeviceFile(t *testing.T) {
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "shell" || !strings.HasPrefix(args[1], "wc -c < ") {
			t.Fatalf("cleanup attempted unexpected command: %v", args)
		}
		return []byte("5\n"), nil
	}}
	if err := adb.removePicture(context.Background(), "photo.jpg", 4); err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("expected cleanup guard, got %v", err)
	}
}
