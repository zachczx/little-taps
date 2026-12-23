package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"little-taps/internal/alert"
)

func TestParseGrid(t *testing.T) {
	xml := `<hierarchy><node resource-id="container"><node resource-id="` + gridDateID + `" text="19 Dec 2025"/><node resource-id="` + dropOffID + `" text="08:45"/><node resource-id="` + pickUpID + `" text="17:30"/></node></hierarchy>`
	details, err := parseGrid([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if !details.visible || details.date != "19 Dec 2025" || details.signIn != "08:45" || details.signOut != "17:30" {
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

func encodeJPEG(t *testing.T, fill color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRetimeTarget(t *testing.T) {
	for name, want := range map[string]string{
		"2025-12-19_110005_005.jpg":                   "2025-12-19 11:00:05 +0800",
		"2025-12-19_0845_sign-in.jpg":                 "2025-12-19 08:45:00 +0800",
		"2025-12-19_1730_sign-out.png":                "2025-12-19 17:30:00 +0800",
		"2025-12-19_0845_left.jpg":                    "2025-12-19 08:45:00 +0800",
		"2025-12-19_1730_right.jpg":                   "2025-12-19 17:30:00 +0800",
		"2025-12-19 left.jpg":                         "2025-12-19 08:30:00 +0800",
		"2025-12-19 right.jpg":                        "2025-12-19 17:00:00 +0800",
		"2025-12-19_224501_001_Items left behind.jpg": "2025-12-19 22:45:01 +0800",
	} {
		stamp, applicable, err := retimeTarget(name)
		if err != nil || !applicable || stamp.Format("2006-01-02 15:04:05 -0700") != want {
			t.Errorf("%s: got %v, %v, %v; want %s", name, stamp, applicable, err, want)
		}
	}
	for _, name := range []string{"unrelated.jpg", "2025-12-19_2561_sign-in.jpg", "2025-12-19_0845_other.jpg"} {
		if _, applicable, err := retimeTarget(name); err != nil || applicable {
			t.Errorf("%s should be skipped: %v, %v", name, applicable, err)
		}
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
	start, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"2025-12-19_110000_000.jpg", "2025-12-19_110001_001.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count, last, err := findActivityResume(saveLayout{root: dir}, start)
	if err != nil || count != 2 || filepath.Base(last) != "2025-12-19_110001_001.jpg" {
		t.Fatalf("unexpected resume: %d, %q, %v", count, last, err)
	}
	if err := os.Remove(filepath.Join(dir, "2025-12-19_110000_000.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findActivityResume(saveLayout{root: dir}, start); err == nil {
		t.Fatal("sequence gap should fail")
	}
}

func TestExifToolWrite(t *testing.T) {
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
	stamp, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	if err := exifToolWrite(context.Background(), file, stamp); err != nil {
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

// Windows reads a PNG's Date taken from XMP, not EXIF, so the date must be there.
func TestExifToolWriteAddsXMPDate(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("ExifTool is not installed")
	}
	stamp, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	photo := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	for name, encode := range map[string]func(io.Writer) error{
		"test.png": func(w io.Writer) error { return png.Encode(w, photo) },
		"test.gif": func(w io.Writer) error { return gif.Encode(w, photo, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			var data bytes.Buffer
			if err := encode(&data); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, data.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := exifToolWrite(context.Background(), file, stamp); err != nil {
				t.Fatal(err)
			}
			actual, err := exec.Command("exiftool", "-s3", "-XMP-exif:DateTimeOriginal", file).Output()
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(actual)) != "2025:12:19 11:00:00" {
				t.Fatalf("XMP DateTimeOriginal = %q", actual)
			}
		})
	}
}

func TestStagePhotoRejectsChangedDeviceFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		// The size settles, the app has no copy of its own, then the size changes.
		sizes := []string{"4\n", "4\n", "missing\n", "5\n"}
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
	})
}

func TestRemoveRemoteRejectsChangedDeviceFile(t *testing.T) {
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "shell" || !strings.HasPrefix(args[1], "s=$(wc -c < ") || !strings.Contains(args[1], `[ "$s" -eq 4 ]`) {
			t.Fatalf("cleanup attempted unexpected command: %v", args)
		}
		return []byte("size:5\n"), nil
	}}
	if err := adb.removeRemote(context.Background(), picturesDir+"/photo.jpg", 4); err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("expected cleanup guard, got %v", err)
	}
}

func TestDownloadPictureRetriesSamePhoto(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists, taps := 0, 0
		adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] != "shell" {
				t.Fatalf("unexpected ADB command: %v", args)
			}
			switch {
			case strings.HasPrefix(args[1], "ls -1 -t -- "):
				lists++
				if lists == 4 {
					return []byte("photo.jpg\n"), nil
				}
				return nil, nil
			case strings.HasPrefix(args[1], "input tap "):
				taps++
				return nil, nil
			default:
				t.Fatalf("unexpected ADB shell command: %v", args)
				return nil, nil
			}
		}}
		name, err := adb.downloadPicture(context.Background(), coordinate{1, 2}, 2, 0)
		if err != nil || name != "photo.jpg" || taps != 2 {
			t.Fatalf("unexpected download retry result: %q, %d taps, %v", name, taps, err)
		}
	})
}

func TestDownloadPictureUsesLateFileWithoutSecondTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists, taps := 0, 0
		adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] != "shell" {
				t.Fatalf("unexpected ADB command: %v", args)
			}
			if strings.HasPrefix(args[1], "ls -1 -t -- ") {
				lists++
				if lists == 3 {
					return []byte("late.jpg\n"), nil
				}
				return nil, nil
			}
			if strings.HasPrefix(args[1], "input tap ") {
				taps++
				return nil, nil
			}
			t.Fatalf("unexpected ADB shell command: %v", args)
			return nil, nil
		}}
		name, err := adb.downloadPicture(context.Background(), coordinate{1, 2}, 2, 0)
		if err != nil || name != "late.jpg" || taps != 1 {
			t.Fatalf("unexpected late-file result: %q, %d taps, %v", name, taps, err)
		}
	})
}

func TestDownloadPictureStopsAfterAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		taps := 0
		adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] != "shell" {
				t.Fatalf("unexpected ADB command: %v", args)
			}
			if strings.HasPrefix(args[1], "input tap ") {
				taps++
			}
			return nil, nil
		}}
		_, err := adb.downloadPicture(context.Background(), coordinate{1, 2}, 2, 0)
		if err == nil || !strings.Contains(err.Error(), "after 2 download attempts") || taps != 2 {
			t.Fatalf("expected bounded retry error after two taps, got %d taps and %v", taps, err)
		}
	})
}

func TestProgressMonitorAlertsOncePerStall(t *testing.T) {
	var alerts []string
	monitor := &progressMonitor{
		lastProgress: time.Unix(0, 0),
		after:        time.Minute,
		notify:       func(message string) { alerts = append(alerts, message) },
	}
	monitor.check(time.Unix(61, 0))
	monitor.check(time.Unix(120, 0))
	if len(alerts) != 1 {
		t.Fatalf("expected one stall alert, got %d", len(alerts))
	}
	monitor.Progress()
	monitor.check(time.Now().Add(2 * time.Minute))
	if len(alerts) != 2 {
		t.Fatalf("expected another alert after progress and a new stall, got %d", len(alerts))
	}
	monitor.StopAlert("stopped")
	if len(alerts) != 3 {
		t.Fatalf("stop alert should still fire after an earlier stall alert, got %d alerts", len(alerts))
	}
	monitor.StopAlert("stopped again")
	if len(alerts) != 3 {
		t.Fatalf("stop alert must not fire twice, got %d alerts", len(alerts))
	}
	monitor.finish = func(message string) { alerts = append(alerts, "finish "+message) }
	monitor.FinishAlert("done")
	if len(alerts) != 3 {
		t.Fatalf("a run that stopped must not also finish, got %d alerts", len(alerts))
	}
}

func TestFailedRunDoesNotFinish(t *testing.T) {
	var stopped, finished []string
	newMonitor := func() *progressMonitor {
		return newProgressMonitor(context.Background(), 0,
			func(message string) { stopped = append(stopped, message) },
			func(message string) { finished = append(finished, message) })
	}
	failed := newMonitor()
	failed.Ended(context.Background(), "Attendance", errors.New("no grid"))
	if len(stopped) != 1 || stopped[0] != "Attendance stopped: no grid" || len(finished) != 0 {
		t.Fatalf("a failed run alerted stopped %q, finished %q", stopped, finished)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	newMonitor().Ended(cancelled, "Attendance", context.Canceled)
	done := newMonitor()
	done.FinishAlert("all saved")
	done.Ended(context.Background(), "Attendance", nil)
	if len(stopped) != 1 || len(finished) != 1 {
		t.Fatalf("after a cancelled and a finished run: stopped %q, finished %q", stopped, finished)
	}
}

func TestToastPhotoNeedsTheSetting(t *testing.T) {
	saved := Event{Kind: "saved", File: "a.jpg"}
	options := DefaultOptions(AttendanceMode)
	if got := options.toastPhoto(saved); got != "" {
		t.Fatalf("the toast would show %q with the setting off", got)
	}
	options.AlertPhoto = true
	if got := options.toastPhoto(saved); got != "a.jpg" {
		t.Fatalf("the toast would show %q, want the saved photo", got)
	}
	if got := options.toastPhoto(Event{Kind: "warning", File: "note.txt"}); got != "" {
		t.Fatalf("the toast would show %q, which is not a saved photo", got)
	}
}

func TestParseWMSize(t *testing.T) {
	size, err := parseWMSize("Physical size: 1344x2992\n")
	if err != nil || size != (screenDimensions{1344, 2992}) {
		t.Fatalf("unexpected physical size: %+v, %v", size, err)
	}
	size, err = parseWMSize("Physical size: 1080x2400\nOverride size: 1344x2992\n")
	if err != nil || size != (screenDimensions{1344, 2992}) {
		t.Fatalf("override size should win: %+v, %v", size, err)
	}
	if _, err := parseWMSize("unexpected output"); err == nil {
		t.Fatal("invalid wm size output must fail")
	}
}

func TestParseForegroundApp(t *testing.T) {
	pkg, anr, err := parseForegroundApp("  mCurrentFocus=Window{123 u0 com.taidii.diibear.busybees/com.taidii.diibear.busybees.MainActivity}\n")
	if err != nil || anr || pkg != appPackageName {
		t.Fatalf("unexpected focus parse: %q, %v, %v", pkg, anr, err)
	}
	pkg, anr, err = parseForegroundApp("  mCurrentFocus=null\n  mFocusedApp=ActivityRecord{abc u0 com.taidii.diibear.busybees/.PhotoActivity t10}\n")
	if err != nil || anr || pkg != appPackageName {
		t.Fatalf("expected fallback to mFocusedApp: %q, %v, %v", pkg, anr, err)
	}
	pkg, anr, err = parseForegroundApp("  mCurrentFocus=Window{999 u0 Application Not Responding: com.taidii.diibear.busybees}\n")
	if err != nil || !anr || pkg != appPackageName {
		t.Fatalf("expected ANR detection: %q, %v, %v", pkg, anr, err)
	}
}

func TestWrongAppErrorNamesTheScreenPlainly(t *testing.T) {
	cases := []struct {
		pkg  string
		mode Mode
		want string
	}{
		{"com.google.android.apps.nexuslauncher", AttendanceMode, "it is showing the home screen. Open Small Wonder at the attendance page"},
		{"", ActivityMode, "it is showing no app. Open Small Wonder at the activity photo"},
		{"com.android.chrome", AttendanceMode, "it is showing another app (com.android.chrome)"},
	}
	for _, c := range cases {
		got := wrongAppError(c.pkg, c.mode).Error()
		if !strings.Contains(got, c.want) || strings.Contains(got, appPackageName) {
			t.Errorf("wrongAppError(%q, %s) = %q, want it to contain %q", c.pkg, c.mode, got, c.want)
		}
	}
}

func TestParseGridBoundsAndANR(t *testing.T) {
	xml := `<hierarchy>` +
		`<node resource-id="` + gridDateID + `" text="19 Dec 2025"/>` +
		`<node resource-id="` + dropOffID + `" text="08:45"/>` +
		`<node resource-id="` + dropOffPhotoID + `" bounds="[150,913][537,1300]"/>` +
		`<node resource-id="` + pickUpPhotoID + `" bounds="[807,913][1194,1300]"/>` +
		`<node resource-id="` + prevDateID + `" bounds="[45,392][135,482]"/>` +
		`</hierarchy>`
	details, err := parseGrid([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if !details.hasSignInPhoto || details.signInPhoto != (coordinate{343, 1106}) {
		t.Fatalf("unexpected sign-in photo center: %+v", details)
	}
	if !details.hasSignOutPhoto || details.signOutPhoto != (coordinate{1000, 1106}) {
		t.Fatalf("unexpected sign-out photo center: %+v", details)
	}
	if !details.hasPrevious || details.previous != (coordinate{90, 437}) {
		t.Fatalf("unexpected previous center: %+v", details)
	}
}

func TestReadGridDismissesANRDialog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dumps := 0
		var tapped []string
		adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch {
			case cmd == "shell "+uiDumpCommand():
				dumps++
				if dumps == 1 {
					return []byte(`<hierarchy><node resource-id="android:id/aerr_close" bounds="[82,1469][1262,1613]"/><node resource-id="android:id/aerr_wait" bounds="[82,1613][1262,1757]"/></hierarchy>`), nil
				}
				return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="19 Dec 2025"/></hierarchy>`), nil
			case strings.HasPrefix(cmd, "shell input tap "):
				tapped = append(tapped, cmd)
				return nil, nil
			default:
				t.Fatalf("unexpected command: %s", cmd)
				return nil, nil
			}
		}}
		details, err := readGrid(context.Background(), adb)
		if err != nil {
			t.Fatal(err)
		}
		if !details.visible || details.date != "19 Dec 2025" {
			t.Fatalf("expected grid after ANR dismissal: %+v", details)
		}
		if len(tapped) != 1 || tapped[0] != "shell input tap 672 1685" {
			t.Fatalf("expected tap on Wait button center, got %v", tapped)
		}
	})
}

func TestAttendanceProfilePixel8ProAlias(t *testing.T) {
	pro, err := attendanceProfile("pixel8pro")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := attendanceProfile("pixel8")
	if err != nil {
		t.Fatal(err)
	}
	if pro != legacy || pro.screen != (screenDimensions{1344, 2992}) {
		t.Fatalf("unexpected pixel8pro profile: pro=%+v, legacy=%+v", pro, legacy)
	}
}

func TestAttendanceUntilIsInclusiveAndSavesPhoto(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		toolDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(toolDir, "exiftool.cmd"), []byte("@exit /b 0\r\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(toolDir, "exiftool"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", toolDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		options := DefaultOptions(AttendanceMode)
		options.Until = "2025-12-19"
		options.MaxItems = 5
		options.Alert = "off"
		options.StallAfter = 0
		plan, err := Prepare(options)
		if err != nil {
			t.Fatal(err)
		}

		output := t.TempDir()
		gridXML := `<hierarchy>` +
			`<node resource-id="` + gridDateID + `" text="19 Dec 2025"/>` +
			`<node resource-id="` + dropOffID + `" text="08:45"/>` +
			`<node resource-id="` + pickUpID + `" text="00:00"/>` +
			`<node resource-id="` + dropOffPhotoID + `" bounds="[150,913][537,1300]"/>` +
			`<node resource-id="` + prevDateID + `" bounds="[45,392][135,482]"/>` +
			`</hierarchy>`

		photoBytes := encodeJPEG(t, color.RGBA{G: 200, A: 255})
		listed, backs := 0, 0
		var taps []string
		adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch {
			case cmd == "shell wm size":
				return []byte("Physical size: 1344x2992\n"), nil
			case cmd == "shell dumpsys window":
				return []byte("  mCurrentFocus=Window{123 u0 " + appPackageName + "/.MainActivity}\n"), nil
			case cmd == "shell "+uiDumpCommand():
				return []byte(gridXML), nil
			case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
				listed++
				if listed >= 2 {
					return []byte("attendance_photo.jpg\n"), nil
				}
				return nil, nil
			case strings.HasPrefix(cmd, "shell if [ -f "):
				return []byte(fmt.Sprintf("%d\n", len(photoBytes))), nil
			case args[0] == "pull":
				if err := os.WriteFile(args[2], photoBytes, 0o600); err != nil {
					return nil, err
				}
				return nil, nil
			case strings.HasPrefix(cmd, "shell input tap "):
				taps = append(taps, cmd)
				return nil, nil
			case cmd == "shell input keyevent 4":
				backs++
				return nil, nil
			default:
				t.Fatalf("unexpected ADB command: %s", cmd)
				return nil, nil
			}
		}}
		notify, _ := alert.New("off")
		if err := runAttendance(context.Background(), adb, nil, plan.profile, saveLayout{root: output}, plan.options.MaxItems, 2, plan.until, notify, 0, attendanceHooks{}); err != nil {
			t.Fatalf("attendance run failed: %v", err)
		}
		savedFile := filepath.Join(output, "2025-12-19_0845_sign-in.jpg")
		if _, err := os.Stat(savedFile); err != nil {
			t.Fatalf("expected photo saved on inclusive --until date (%s): %v", savedFile, err)
		}
		if backs != 1 {
			t.Fatalf("expected one Back to leave the photo viewer, got %d", backs)
		}
		// Verify the sign-in photo tap used node bounds center (343, 1106), and Previous (90, 437) was NOT tapped.
		if len(taps) == 0 || taps[0] != "shell input tap 343 1106" {
			t.Fatalf("expected first tap on sign-in photo node bounds center, got %v", taps)
		}
		for _, tapCmd := range taps {
			if tapCmd == "shell input tap 90 437" || tapCmd == "shell input tap 103 526" {
				t.Fatalf("should stop after inclusive --until date without tapping Previous: %v", taps)
			}
		}
	})
}
