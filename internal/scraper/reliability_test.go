package scraper

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"small-app-scraper/internal/alert"
)

func TestAttendancePhotoSavedHandlesGlobCharacters(t *testing.T) {
	output := filepath.Join(t.TempDir(), "Photos [2025]")
	if err := os.MkdirAll(output, 0o700); err != nil {
		t.Fatal(err)
	}
	base := "2025-12-19_0845_left"
	if saved, err := attendancePhotoSaved(output, base); err != nil || saved {
		t.Fatalf("empty folder: saved=%v err=%v", saved, err)
	}
	if err := os.WriteFile(filepath.Join(output, ".download-123.part.jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if saved, _ := attendancePhotoSaved(output, base); saved {
		t.Fatal("a staged download must not count as saved")
	}
	if err := os.WriteFile(filepath.Join(output, base+".jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if saved, err := attendancePhotoSaved(output, base); err != nil || !saved {
		t.Fatalf("saved photo in a folder with [ ] was not found: saved=%v err=%v", saved, err)
	}
	if saved, _ := attendancePhotoSaved(output, "2025-12-19_0845_right"); saved {
		t.Fatal("other side must not match")
	}
}

func TestRunReadRetriesOnlyReads(t *testing.T) {
	calls := 0
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		if calls < 3 {
			return nil, errors.New("error: closed")
		}
		return []byte("Physical size: 1344x2992\n"), nil
	}}
	size, err := adb.screenSize(context.Background())
	if err != nil || size != (screenDimensions{1344, 2992}) || calls != 3 {
		t.Fatalf("expected success on third read: %+v, %v, %d calls", size, err, calls)
	}

	calls = 0
	adb.runFn = func(context.Context, ...string) ([]byte, error) {
		calls++
		return nil, errors.New("error: closed")
	}
	if _, err := adb.screenSize(context.Background()); err == nil || calls != readAttempts {
		t.Fatalf("expected failure after %d reads, got %d calls and %v", readAttempts, calls, err)
	}

	calls = 0
	if err := adb.tap(context.Background(), coordinate{1, 2}); err == nil || calls != 1 {
		t.Fatalf("taps must not be retried: %d calls, %v", calls, err)
	}
}

func TestRemovePictureDeletesInOneCommand(t *testing.T) {
	var commands []string
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		commands = append(commands, strings.Join(args, " "))
		return []byte("removed\n"), nil
	}}
	if err := adb.removePicture(context.Background(), "photo.jpg", 42); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 || !strings.Contains(commands[0], `[ "$s" -eq 42 ]`) || !strings.Contains(commands[0], "rm -- '"+picturesDir+"/photo.jpg'") {
		t.Fatalf("unexpected cleanup commands: %v", commands)
	}
}

func TestEqualImagesFastPaths(t *testing.T) {
	decode := func(data []byte) image.Image {
		t.Helper()
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	red := decode(encodeJPEG(t, color.RGBA{R: 200, A: 255}))
	redAgain := decode(encodeJPEG(t, color.RGBA{R: 200, A: 255}))
	blue := decode(encodeJPEG(t, color.RGBA{B: 200, A: 255}))
	if _, ok := red.(*image.YCbCr); !ok {
		t.Fatalf("expected the JPEG decoder to return *image.YCbCr, got %T", red)
	}
	if !equalImages(red, redAgain) {
		t.Fatal("identical JPEGs should match")
	}
	if equalImages(red, blue) {
		t.Fatal("different JPEGs should not match")
	}

	// One changed pixel in an otherwise identical RGBA image.
	a := image.NewRGBA(image.Rect(0, 0, 4, 4))
	b := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if !equalImages(a, b) {
		t.Fatal("blank RGBA images should match")
	}
	b.Set(3, 3, color.RGBA{R: 1, A: 255})
	if equalImages(a, b) {
		t.Fatal("RGBA images differing in one pixel should not match")
	}

	// Different types showing the same pixels use the general comparison.
	n := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if !equalImages(a, n) {
		t.Fatal("blank RGBA and NRGBA images should match")
	}
}

func TestValidatePhotoRejectsCutShortJPEG(t *testing.T) {
	dir := t.TempDir()
	data := encodeJPEG(t, color.RGBA{G: 100, A: 255})
	good := filepath.Join(dir, "good.jpg")
	short := filepath.Join(dir, "short.jpg")
	other := filepath.Join(dir, "photo.heic")
	if err := os.WriteFile(good, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(short, data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("not decoded"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validatePhoto(good); err != nil {
		t.Fatalf("valid JPEG rejected: %v", err)
	}
	if err := validatePhoto(short); err == nil {
		t.Fatal("cut-short JPEG must be rejected")
	}
	if err := validatePhoto(other); err != nil {
		t.Fatalf("formats the scraper cannot decode must be accepted: %v", err)
	}
}

func TestRunLocksRejectSecondRun(t *testing.T) {
	t.Setenv(AppDataDirEnv, t.TempDir())
	output := filepath.Join(t.TempDir(), "out")
	release, err := acquireRunLocks(output, "emulator-5554")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireRunLocks(output, "other-device"); err == nil || !strings.Contains(err.Error(), "output folder") {
		t.Fatalf("second run on the same output folder must fail, got %v", err)
	}
	if _, err := acquireRunLocks(t.TempDir(), "emulator-5554"); err == nil || !strings.Contains(err.Error(), "device emulator-5554") {
		t.Fatalf("second run on the same device must fail, got %v", err)
	}
	release()
	release, err = acquireRunLocks(output, "emulator-5554")
	if err != nil {
		t.Fatalf("locks were not released: %v", err)
	}
	release()
	if _, err := os.Stat(filepath.Join(output, outputLockName)); !os.IsNotExist(err) {
		t.Fatalf("lock file should be removed after release: %v", err)
	}
}

func TestRemoveStagedDownloads(t *testing.T) {
	output := t.TempDir()
	for _, name := range []string{".download-1.part.jpg", ".download-2.part.png", "2025-12-19_0845_left.jpg"} {
		if err := os.WriteFile(filepath.Join(output, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := removeStagedDownloads(output)
	if err != nil || removed != 2 {
		t.Fatalf("expected 2 partial downloads removed: %d, %v", removed, err)
	}
	entries, _ := os.ReadDir(output)
	if len(entries) != 1 || entries[0].Name() != "2025-12-19_0845_left.jpg" {
		t.Fatalf("saved photo must be kept: %v", entries)
	}
}

func TestAttendanceReusesGridAfterPrevious(t *testing.T) {
	dates := []string{"19 Dec 2025", "18 Dec 2025"}
	page, dumps := 0, 0
	var taps []string
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		switch {
		case cmd == "shell wm size":
			return []byte("Physical size: 1344x2992\n"), nil
		case cmd == "shell dumpsys window":
			return []byte("  mCurrentFocus=Window{123 u0 " + appPackageName + "/.MainActivity}\n"), nil
		case cmd == "shell "+uiDumpCommand():
			dumps++
			return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="` + dates[page] + `"/>` +
				`<node resource-id="` + dropOffID + `" text="00:00"/><node resource-id="` + pickUpID + `" text="00:00"/></hierarchy>`), nil
		case strings.HasPrefix(cmd, "shell input tap "):
			taps = append(taps, cmd)
			page = 1
			return nil, nil
		default:
			t.Fatalf("unexpected ADB command: %s", cmd)
			return nil, nil
		}
	}}
	profile, err := attendanceProfile("emulator")
	if err != nil {
		t.Fatal(err)
	}
	notify, _ := alert.New("off")
	if err := runAttendance(context.Background(), adb, nil, profile, t.TempDir(), 2, 1, time.Time{}, notify, 0); err != nil {
		t.Fatal(err)
	}
	// ensureGrid, page 1, and the read that sees page 2; page 2 reuses that read.
	if dumps != 3 || len(taps) != 1 {
		t.Fatalf("expected 3 UI dumps and 1 Previous tap, got %d dumps and taps %v", dumps, taps)
	}
}

func TestEnsureGridStopsOnANRSentinel(t *testing.T) {
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(`<hierarchy><node resource-id="android:id/aerr_close" bounds="[0,0][10,10]"/></hierarchy>`), nil
	}}
	err := ensureGrid(context.Background(), adb, attendanceCoordinates{})
	if !errors.Is(err, errANRDialog) {
		t.Fatalf("expected ANR sentinel error, got %v", err)
	}
}

func TestExifToolStayOpenWritesSeveralFiles(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("ExifTool is not installed")
	}
	dir := filepath.Join(t.TempDir(), "Fotos ü [1]")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stamp, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	meta := newExifTool()
	defer meta.Close()
	for i, name := range []string{"a.jpg", "b.jpg"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, encodeJPEG(t, color.RGBA{R: 10, A: 255}), 0o600); err != nil {
			t.Fatal(err)
		}
		want := stamp.Add(time.Duration(i) * time.Second)
		if err := meta.Write(context.Background(), file, want); err != nil {
			t.Fatal(err)
		}
		got, err := exec.Command("exiftool", "-s3", "-DateTimeOriginal", file).Output()
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(got)) != want.Format("2006:01:02 15:04:05") {
			t.Fatalf("%s DateTimeOriginal = %q", name, got)
		}
	}
	if meta.oneShot || meta.cmd == nil {
		t.Fatal("expected the persistent ExifTool process to be used")
	}

	bad := filepath.Join(dir, "bad.jpg")
	if err := os.WriteFile(bad, []byte("not a jpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := meta.Write(context.Background(), bad, stamp); err == nil {
		t.Fatal("ExifTool error must be reported")
	}
	good := filepath.Join(dir, "c.jpg")
	if err := os.WriteFile(good, encodeJPEG(t, color.RGBA{R: 10, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := meta.Write(context.Background(), good, stamp); err != nil {
		t.Fatalf("persistent process should keep working after a bad file: %v", err)
	}
}

func TestExifToolFallsBackToOneProcessPerFile(t *testing.T) {
	toolDir := t.TempDir()
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(toolDir, "exiftool.cmd"), []byte("@exit /b 0\r\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(filepath.Join(toolDir, "exiftool"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", toolDir)
	meta := newExifTool()
	defer meta.Close()
	if err := meta.Write(context.Background(), filepath.Join(toolDir, "x.jpg"), time.Now()); err != nil {
		t.Fatalf("fallback write failed: %v", err)
	}
	if !meta.oneShot {
		t.Fatal("a tool that does not speak -stay_open should switch to one process per file")
	}
}
