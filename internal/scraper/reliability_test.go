package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"little-taps/internal/alert"
)

func TestAttendancePhotoSavedHandlesGlobCharacters(t *testing.T) {
	output := filepath.Join(t.TempDir(), "Photos [2025]")
	if err := os.MkdirAll(output, 0o700); err != nil {
		t.Fatal(err)
	}
	base := "2025-12-19_0845_sign-in"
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
	if saved, _ := attendancePhotoSaved(output, "2025-12-19_0845_sign-out"); saved {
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

func TestRemoveRemoteDeletesInOneCommand(t *testing.T) {
	var commands []string
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		commands = append(commands, strings.Join(args, " "))
		return []byte("removed\n"), nil
	}}
	if err := adb.removeRemote(context.Background(), picturesDir+"/photo.jpg", 42); err != nil {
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
	for _, name := range []string{".download-1.part.jpg", ".download-2.part.png", ".exif-3.tmp", "2025-12-19_0845_sign-in.jpg"} {
		if err := os.WriteFile(filepath.Join(output, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := removeStagedDownloads(output)
	if err != nil || removed != 3 {
		t.Fatalf("expected 3 leftover files removed: %d, %v", removed, err)
	}
	entries, _ := os.ReadDir(output)
	if len(entries) != 1 || entries[0].Name() != "2025-12-19_0845_sign-in.jpg" {
		t.Fatalf("saved photo must be kept: %v", entries)
	}
}

func TestAttendanceReusesGridAfterPrevious(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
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
		if err := runAttendance(context.Background(), adb, nil, profile, saveLayout{root: t.TempDir()}, 2, 1, time.Time{}, notify, 0, attendanceHooks{}); err != nil {
			t.Fatal(err)
		}
		// ensureGrid, page 1, and the read that sees page 2; page 2 reuses that read.
		if dumps != 3 || len(taps) != 1 {
			t.Fatalf("expected 3 UI dumps and 1 Previous tap, got %d dumps and taps %v", dumps, taps)
		}
	})
}

// stuckDateDevice shows the grid stuck on 12 Jan 2026, or no grid when
// gridGone, with focus as dumpsys window's current focus line.
func stuckDateDevice(focus string, gridGone bool) *adbClient {
	return &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
		switch cmd := strings.Join(args, " "); cmd {
		case "shell dumpsys window":
			return []byte("  mCurrentFocus=" + focus + "\n"), nil
		case "shell " + uiDumpCommand():
			if gridGone {
				return []byte(`<hierarchy><node resource-id="com.android.launcher3:id/workspace"/></hierarchy>`), nil
			}
			return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="12 Jan 2026"/></hierarchy>`), nil
		default:
			return nil, fmt.Errorf("unexpected ADB command: %s", cmd)
		}
	}}
}

func TestWaitForNextDateExplainsCrash(t *testing.T) {
	cases := []struct {
		name, focus string
		gridGone    bool
		want        string
	}{
		{"crash dialog", "Window{9 u0 Application Error: " + appPackageName + "}", true, "Small Wonder crashed after Previous from 2026-01-12"},
		{"home screen", "Window{9 u0 com.android.launcher3/com.android.launcher3.uioverrides.QuickstepLauncher}", true, "Small Wonder closed after Previous from 2026-01-12, most likely a crash, and the device is showing the home screen"},
		{"app still open", "Window{9 u0 " + appPackageName + "/.MainActivity}", false, "attendance date did not change after Previous from 2026-01-12"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, err := waitForNextDate(context.Background(), stuckDateDevice(tc.focus, tc.gridGone), "2026-01-12")
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.want)
				}
			})
		})
	}
}

func TestEnsureGridStopsOnANRSentinel(t *testing.T) {
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(`<hierarchy><node resource-id="android:id/aerr_close" bounds="[0,0][10,10]"/></hierarchy>`), nil
	}}
	err := ensureGrid(context.Background(), adb)
	if !errors.Is(err, errANRDialog) {
		t.Fatalf("expected ANR sentinel error, got %v", err)
	}
}

func TestRunLogRecordsMillisecondsAndTiming(t *testing.T) {
	t.Setenv(AppDataDirEnv, t.TempDir())
	recorder, err := newRunRecorder(AttendanceMode)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Record(Event{Kind: "saved", Message: "Saved sign-in attendance photo"})
	recorder.Trace("ui dump: 2100 ms")
	recorder.Close()
	data, err := os.ReadFile(recorder.LogPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 log lines, got %q", lines)
	}
	for _, line := range lines {
		if _, err := time.ParseInLocation(logTimeFormat, line[:len(logTimeFormat)], time.Local); err != nil {
			t.Fatalf("line %q does not start with a millisecond time: %v", line, err)
		}
	}
	if !strings.HasSuffix(lines[2], "[timing] ui dump: 2100 ms") {
		t.Fatalf("timing line = %q", lines[2])
	}
}

func TestTraceCommandShortensLongCommands(t *testing.T) {
	if got := traceCommand([]string{"shell", uiDumpCommand()}); got != "ui dump" {
		t.Fatalf("UI dump = %q", got)
	}
	if got := traceCommand([]string{"shell", "input tap 10 20"}); got != "shell input tap 10 20" {
		t.Fatalf("short command = %q", got)
	}
	long := traceCommand([]string{"pull", strings.Repeat("é", 100)})
	if n := len([]rune(long)); n != 81 || !strings.HasSuffix(long, "…") {
		t.Fatalf("long command has %d runes: %q", n, long)
	}
}

func TestAttendancePhotoClosesViewerWithBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		picture := picturesDir + "/1.jpg"
		files := map[string][]byte{}
		var pulled, removed []string
		device := fakeDeviceFiles(t, files, &pulled, &removed)
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		dumps := 0
		adb := &adbClient{pace: MinPace, runFn: func(ctx context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
				if _, ok := files[picture]; ok {
					return []byte("1.jpg\n"), nil
				}
				return nil, nil
			case strings.HasPrefix(cmd, "shell input tap "):
				steps = append(steps, "tap")
				if download := profile.download; cmd == fmt.Sprintf("shell input tap %d %d", download.x, download.y) {
					files[picture] = encodeJPEG(t, color.RGBA{G: 200, A: 255})
				}
				return nil, nil
			case cmd == "shell input keyevent 4":
				steps = append(steps, "back")
				return nil, nil
			case cmd == "shell "+uiDumpCommand():
				dumps++
				steps = append(steps, "dump")
				return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="19 Dec 2025"/></hierarchy>`), nil
			}
			return device.runFn(ctx, args...)
		}}
		output := t.TempDir()
		stamp := time.Date(2025, 12, 19, 8, 45, 0, 0, time.Local)
		if err := downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2025-12-19"), signInSide, profile.signIn, stamp, 1, attendanceHooks{}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"tap", "tap", "back", "dump"}; dumps != 1 || strings.Join(steps, ",") != strings.Join(want, ",") {
			t.Fatalf("steps = %v, want photo tap, download tap, Back and one grid read", steps)
		}
		if _, err := os.Stat(filepath.Join(output, "2025-12-19_0845_sign-in.jpg")); err != nil {
			t.Fatalf("photo not saved: %v", err)
		}
	})
}

// gridScreen is a UI dump that shows the attendance grid.
const gridScreen = `<hierarchy><node resource-id="` + gridDateID + `" text="19 Dec 2025"/></hierarchy>`

func TestFailedDownloadOnGridDoesNotPressBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
				return nil, errors.New("listing failed")
			case strings.HasPrefix(cmd, "shell input tap "):
				steps = append(steps, "tap")
			case cmd == "shell input keyevent 4":
				steps = append(steps, "back")
			case cmd == "shell "+uiDumpCommand():
				steps = append(steps, "dump")
				return []byte(gridScreen), nil
			default:
				t.Fatalf("unexpected ADB command: %s", cmd)
			}
			return nil, nil
		}}
		stamp := time.Date(2025, 12, 19, 8, 45, 0, 0, time.Local)
		err = downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: t.TempDir()}, mustDate("2025-12-19"), signInSide, profile.signIn, stamp, 1, attendanceHooks{})
		if err == nil || !strings.Contains(err.Error(), "listing failed") {
			t.Fatalf("expected the download error, got %v", err)
		}
		if want := "tap,dump"; strings.Join(steps, ",") != want {
			t.Fatalf("steps = %v, want the photo tap and one grid read without Back", steps)
		}
	})
}

func TestEnsureGridPressesBackOnlyAfterSeeingAnotherScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var steps []string
		onGrid := false
		adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch cmd {
			case "shell input keyevent 4":
				steps = append(steps, "back")
				onGrid = true
				return nil, nil
			case "shell " + uiDumpCommand():
				steps = append(steps, "dump")
				if onGrid {
					return []byte(gridScreen), nil
				}
				return []byte(`<hierarchy><node resource-id="viewer"/></hierarchy>`), nil
			}
			t.Fatalf("unexpected ADB command: %s", cmd)
			return nil, nil
		}}
		if err := ensureGrid(context.Background(), adb); err != nil {
			t.Fatal(err)
		}
		if want := "dump,dump,dump,back,dump"; strings.Join(steps, ",") != want {
			t.Fatalf("steps = %v, want %s", steps, want)
		}
	})
}

func TestEnsureGridDoesNotPressBackWhenReadsFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			if cmd == "shell "+uiDumpCommand() {
				return nil, errors.New("null root node")
			}
			t.Fatalf("unexpected ADB command: %s", cmd)
			return nil, nil
		}}
		err := ensureGrid(context.Background(), adb)
		if err == nil || !strings.Contains(err.Error(), "null root node") {
			t.Fatalf("expected the read error, got %v", err)
		}
	})
}

// noPhotoDevice fakes a time whose photo was never uploaded: the viewer
// opens but no picture arrives. Back returns to the grid when backWorks.
func noPhotoDevice(t *testing.T, backWorks bool, steps *[]string) *adbClient {
	t.Helper()
	onGrid := true
	return &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
			return nil, nil
		case strings.HasPrefix(cmd, "shell input tap "):
			*steps = append(*steps, "tap")
			onGrid = false
		case cmd == "shell input keyevent 4":
			*steps = append(*steps, "back")
			onGrid = backWorks
		case cmd == "shell "+uiDumpCommand():
			*steps = append(*steps, "dump")
			if onGrid {
				return []byte(gridScreen), nil
			}
			return []byte(`<hierarchy><node resource-id="viewer"/></hierarchy>`), nil
		default:
			t.Fatalf("unexpected ADB command: %s", cmd)
		}
		return nil, nil
	}}
}

func TestMissingAttendancePhotoWritesNoteAndContinues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps, warnings []string
		adb := noPhotoDevice(t, true, &steps)
		adb.report = func(event Event) {
			if event.Kind == "warning" {
				warnings = append(warnings, event.Message)
			}
		}
		output := t.TempDir()
		stamp := time.Date(2026, 12, 1, 8, 31, 0, 0, time.Local)
		if err := downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2026-12-01"), signInSide, profile.signIn, stamp, 1, attendanceHooks{}); err != nil {
			t.Fatalf("a missing photo must not stop the run: %v", err)
		}
		if want := "tap,tap,dump,back,dump"; strings.Join(steps, ",") != want {
			t.Fatalf("steps = %v, want %s", steps, want)
		}
		note := filepath.Join(output, "2026-12-01_0831_sign-in.no-photo.txt")
		data, err := os.ReadFile(note)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(data); !strings.Contains(text, "No sign-in photo was downloaded for 2026-12-01.") || !strings.Contains(text, "Sign-in time: 08:31") {
			t.Fatalf("note text = %q", text)
		}
		if info, err := os.Stat(note); err != nil || !info.ModTime().Equal(stamp) {
			t.Fatalf("note time = %v, want %v (%v)", info.ModTime(), stamp, err)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "No sign-in photo for 2026-12-01") {
			t.Fatalf("warnings = %v", warnings)
		}

		// A later run treats the note like a saved photo and touches nothing.
		adb.runFn = func(_ context.Context, args ...string) ([]byte, error) {
			t.Fatalf("a noted photo must be skipped, got ADB command %v", args)
			return nil, nil
		}
		if err := downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2026-12-01"), signInSide, profile.signIn, stamp, 1, attendanceHooks{}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMissingAttendancePhotoStopsWhenGridDoesNotReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		adb := noPhotoDevice(t, false, &steps)
		output := t.TempDir()
		stamp := time.Date(2026, 12, 1, 8, 31, 0, 0, time.Local)
		err = downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2026-12-01"), signInSide, profile.signIn, stamp, 1, attendanceHooks{})
		if !errors.Is(err, errNoDevicePhoto) || !strings.Contains(err.Error(), "could not return to attendance grid") {
			t.Fatalf("expected the run to stop off the grid, got %v", err)
		}
		if entries, _ := os.ReadDir(output); len(entries) != 0 {
			t.Fatalf("no note should be written off the grid: %v", entries)
		}
	})
}

func TestMissingPhotoPromptRetriesThenNotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		adb := noPhotoDevice(t, true, &steps)
		var asked []MissingPhoto
		answers := []MissingPhotoAnswer{RetryMissingPhoto, PhotoMissingInApp}
		hooks := attendanceHooks{confirmMissing: func(_ context.Context, photo MissingPhoto) (MissingPhotoAnswer, error) {
			asked = append(asked, photo)
			steps = append(steps, "ask")
			answer := answers[0]
			answers = answers[1:]
			return answer, nil
		}}
		output := t.TempDir()
		stamp := time.Date(2026, 12, 1, 8, 31, 0, 0, time.Local)
		// Three attempts are configured, but the prompt replaces the automatic retries.
		if err := downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2026-12-01"), signInSide, profile.signIn, stamp, 3, hooks); err != nil {
			t.Fatal(err)
		}
		if want := "tap,tap,ask,tap,ask,dump,back,dump"; strings.Join(steps, ",") != want {
			t.Fatalf("steps = %v, want %s", steps, want)
		}
		if want := (MissingPhoto{Date: "2026-12-01", Side: "sign-in", Time: "08:31"}); len(asked) != 2 || asked[0] != want {
			t.Fatalf("asked = %+v, want twice %+v", asked, want)
		}
		data, err := os.ReadFile(filepath.Join(output, "2026-12-01_0831_sign-in.no-photo.txt"))
		if err != nil || !strings.Contains(string(data), "you confirmed the photo is missing in the app") {
			t.Fatalf("note = %q, %v", data, err)
		}
	})
}

func TestMissingPhotoPromptStopEndsRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		adb := noPhotoDevice(t, true, &steps)
		hooks := attendanceHooks{confirmMissing: func(context.Context, MissingPhoto) (MissingPhotoAnswer, error) {
			return StopOnMissingPhoto, nil
		}}
		output := t.TempDir()
		stamp := time.Date(2026, 12, 1, 8, 31, 0, 0, time.Local)
		err = downloadAttendancePhoto(context.Background(), adb, nil, profile, saveLayout{root: output}, mustDate("2026-12-01"), signInSide, profile.signIn, stamp, 3, hooks)
		if err == nil || errors.Is(err, errNoDevicePhoto) || !strings.Contains(err.Error(), "stopped at the sign-in photo for 2026-12-01") {
			t.Fatalf("expected the run to stop, got %v", err)
		}
		if want := "tap,tap,dump,back,dump"; strings.Join(steps, ",") != want {
			t.Fatalf("steps = %v, want the viewer left before stopping (%s)", steps, want)
		}
		if entries, _ := os.ReadDir(output); len(entries) != 0 {
			t.Fatalf("stopping must not write a note: %v", entries)
		}
	})
}

// runSkipping runs two attendance pages from start and returns the Previous
// taps between them and the run's messages.
func runSkipping(t *testing.T, start time.Time, hooks attendanceHooks) (int, string) {
	t.Helper()
	previousTaps := 0
	var events []string
	adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		switch {
		case cmd == "shell wm size":
			return []byte("Physical size: 1344x2992\n"), nil
		case cmd == "shell dumpsys window":
			return []byte("  mCurrentFocus=Window{123 u0 " + appPackageName + "/.MainActivity}\n"), nil
		case cmd == "shell "+uiDumpCommand():
			date := start.AddDate(0, 0, -previousTaps).Format("2 Jan 2006")
			return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="` + date + `"/>` +
				`<node resource-id="` + dropOffID + `" text="00:00"/><node resource-id="` + pickUpID + `" text="00:00"/></hierarchy>`), nil
		case strings.HasPrefix(cmd, "shell input tap "):
			previousTaps++
			return nil, nil
		}
		t.Fatalf("unexpected ADB command: %s", cmd)
		return nil, nil
	}}
	adb.report = func(event Event) { events = append(events, event.Message) }
	profile, err := attendanceProfile("emulator")
	if err != nil {
		t.Fatal(err)
	}
	notify, _ := alert.New("off")
	synctest.Test(t, func(t *testing.T) {
		if err := runAttendance(context.Background(), adb, nil, profile, saveLayout{root: t.TempDir()}, 2, 1, time.Time{}, notify, 0, hooks); err != nil {
			t.Fatal(err)
		}
	})
	return previousTaps, strings.Join(events, "\n")
}

func TestAttendanceSkipsWeekendFromMonday(t *testing.T) {
	taps, events := runSkipping(t, time.Date(2025, 12, 15, 0, 0, 0, 0, time.Local), attendanceHooks{skipWeekends: true})
	if taps != 3 {
		t.Fatalf("expected three Previous taps from Monday, got %d", taps)
	}
	if !strings.Contains(events, "Skipped Sat 13 Dec, Sun 14 Dec") || !strings.Contains(events, "Attendance 2025-12-12") {
		t.Fatalf("events = %s", events)
	}
}

func TestAttendanceSkipsPublicHolidays(t *testing.T) {
	// Tuesday 9 Feb 2027 follows Chinese New Year on Saturday and Sunday and
	// its observed Monday holiday.
	tuesday := time.Date(2027, 2, 9, 0, 0, 0, 0, time.Local)
	taps, events := runSkipping(t, tuesday, attendanceHooks{skipWeekends: true, skipHolidays: true})
	if taps != 4 {
		t.Fatalf("expected four Previous taps, got %d", taps)
	}
	if !strings.Contains(events, "Skipped Sat 6 Feb (Chinese New Year), Sun 7 Feb (Chinese New Year), Mon 8 Feb (Chinese New Year (observed))") ||
		!strings.Contains(events, "Attendance 2027-02-05") {
		t.Fatalf("events = %s", events)
	}
	// With holidays read, only the weekday holiday is opened.
	if taps, _ := runSkipping(t, tuesday, attendanceHooks{skipWeekends: true}); taps != 1 {
		t.Fatalf("Monday holiday should be read when holidays are not skipped; taps = %d", taps)
	}
}

func TestSkippedDays(t *testing.T) {
	// Good Friday 2026 is 3 Apr: from Monday 6 Apr, skip Sun, Sat and Fri.
	got := skippedDays(time.Date(2026, 4, 6, 0, 0, 0, 0, time.Local), true, true)
	if len(got) != 3 || got[2].Format("2006-01-02") != "2026-04-03" {
		t.Fatalf("skipped = %v", got)
	}
	// A holiday on a weekday is skipped without weekends.
	if got := skippedDays(time.Date(2026, 4, 4, 0, 0, 0, 0, time.Local), false, true); len(got) != 1 {
		t.Fatalf("skipped = %v", got)
	}
	if got := skippedDays(time.Date(2026, 4, 7, 0, 0, 0, 0, time.Local), true, true); len(got) != 0 {
		t.Fatalf("a working day before should skip nothing: %v", got)
	}
	if !holidaysKnown(2027) || holidaysKnown(2030) {
		t.Fatal("holidaysKnown is wrong")
	}
}

func TestAttendanceStartingOutsideTheRequestFails(t *testing.T) {
	// The app is still open on 18 Nov 2026, where an earlier run left it.
	for _, test := range []struct {
		name, folder, until, want string
		months                    bool
	}{
		{name: "before the end date", folder: "photos", until: "2026-12-22", want: "open on 2026-11-18, before the requested end date 2026-12-22"},
		{name: "another year's folder", folder: "2025", months: true, want: "2026-11-18 is outside the 2025 folder"},
	} {
		t.Run(test.name, func(t *testing.T) {
			adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
				switch cmd := strings.Join(args, " "); cmd {
				case "shell wm size":
					return []byte("Physical size: 1344x2992\n"), nil
				case "shell dumpsys window":
					return []byte("  mCurrentFocus=Window{123 u0 " + appPackageName + "/.MainActivity}\n"), nil
				case "shell " + uiDumpCommand():
					return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="18 Nov 2026"/>` +
						`<node resource-id="` + dropOffID + `" text="08:52"/><node resource-id="` + pickUpID + `" text="17:31"/></hierarchy>`), nil
				default:
					t.Errorf("the app must be left where it is; got %s", cmd)
					return nil, errors.New("unexpected ADB command")
				}
			}}
			profile, err := attendanceProfile("emulator")
			if err != nil {
				t.Fatal(err)
			}
			var until time.Time
			if test.until != "" {
				until = mustDate(test.until)
			}
			notify, _ := alert.New("off")
			synctest.Test(t, func(t *testing.T) {
				layout := saveLayout{root: filepath.Join(t.TempDir(), test.folder), months: test.months}
				err := runAttendance(context.Background(), adb, nil, profile, layout, 5, 1, until, notify, 0, attendanceHooks{})
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("err = %v, want %q", err, test.want)
				}
			})
		})
	}
}

func TestAttendanceWarnsWithoutHolidayList(t *testing.T) {
	_, events := runSkipping(t, time.Date(2030, 1, 7, 0, 0, 0, 0, time.Local), attendanceHooks{skipWeekends: true, skipHolidays: true})
	if !strings.Contains(events, "No Singapore public holiday list for 2030") {
		t.Fatalf("events = %s", events)
	}
}

func TestAttendanceContinuesFromEarliestSaved(t *testing.T) {
	// Today is Mon 21 Dec 2026 and the earliest saved date is Mon 30 Nov:
	// 21 taps in batches of 15 and 6, then the run reads from 30 Nov.
	target := mustDate("2026-11-30")
	taps, events := runSkipping(t, time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local), attendanceHooks{continueFrom: target})
	if taps != 22 {
		t.Fatalf("taps = %d, want 21 to reach 30 Nov and one more for the next page", taps)
	}
	for _, want := range []string{"moving back from 2026-12-21", "Reached 2026-11-30 after 21 Previous taps", "Attendance 2026-11-30", "Attendance 2026-11-29"} {
		if !strings.Contains(events, want) {
			t.Fatalf("events lack %q:\n%s", want, events)
		}
	}
	if strings.Contains(events, "Attendance 2026-12-") {
		t.Fatalf("dates after the earliest saved were read:\n%s", events)
	}
}

func TestJumpBackToRecoversMissedTaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
		taps, moved, dumps := 0, 0, 0
		adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args, " ")
			switch {
			case cmd == "shell "+uiDumpCommand():
				dumps++
				date := start.AddDate(0, 0, -moved).Format("2 Jan 2006")
				return []byte(`<hierarchy><node resource-id="` + gridDateID + `" text="` + date + `"/></hierarchy>`), nil
			case strings.HasPrefix(cmd, "shell input tap "):
				// The app misses every fourth tap.
				if taps++; taps%4 != 0 {
					moved++
				}
				return nil, nil
			}
			t.Fatalf("unexpected ADB command: %s", cmd)
			return nil, nil
		}}
		var events []string
		adb.report = func(event Event) { events = append(events, event.Message) }
		profile, err := attendanceProfile("emulator")
		if err != nil {
			t.Fatal(err)
		}
		// A UTC midnight target, as on a machine in UTC, must still match the
		// app's dates, which are read in Singapore time.
		details, err := jumpBackTo(context.Background(), adb, profile, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), func() {})
		if err != nil {
			t.Fatal(err)
		}
		if details.date != "30 Nov 2026" || moved != 21 {
			t.Fatalf("landed on %q after moving %d days", details.date, moved)
		}
		if dumps > 6 {
			t.Fatalf("read the screen %d times; batches should keep reads few", dumps)
		}
		if !strings.Contains(strings.Join(events, "\n"), "Reached 2026-11-30") {
			t.Fatalf("events = %v", events)
		}
	})
}

func TestEarliestSaved(t *testing.T) {
	if _, found, err := earliestSaved(filepath.Join(t.TempDir(), "missing")); err != nil || found {
		t.Fatalf("missing folder: %v, %v", found, err)
	}
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		"12/2026-12-01_0830_sign-in.jpg":          "",
		"11/2026-11-27_0831_sign-in.no-photo.txt": "",
		"2026-11-30_0830_sign-in.jpg":             "",
		"notes.txt":                               "",
	})
	date, found, err := earliestSaved(folder)
	if err != nil || !found || date.Format("2006-01-02") != "2026-11-27" {
		t.Fatalf("earliest = %v, %v, %v", date, found, err)
	}
}

func TestRunPreflightFailuresMatchErrPreflight(t *testing.T) {
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		switch {
		case strings.Contains(cmd, "wm size"):
			return []byte("Physical size: 1080x1920\n"), nil
		default:
			return nil, fmt.Errorf("unexpected ADB command: %s", cmd)
		}
	}}
	err := runPreflight(context.Background(), adb, ActivityMode, attendanceCoordinates{})
	if !errors.Is(err, ErrPreflight) {
		t.Fatalf("expected a preflight error, got %v", err)
	}
	if !strings.Contains(err.Error(), "1080x1920") || strings.Contains(err.Error(), ErrPreflight.Error()) {
		t.Fatalf("preflight error should keep its own message, got %q", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := &adbClient{runFn: func(ctx context.Context, _ ...string) ([]byte, error) { return nil, ctx.Err() }}
	if err := runPreflight(ctx, cancelled, ActivityMode, attendanceCoordinates{}); errors.Is(err, ErrPreflight) {
		t.Fatalf("a cancelled run is not a preflight failure, got %v", err)
	}
}

func TestLaunchAppOpensTheLauncherActivity(t *testing.T) {
	var command string
	var failure error
	adb := &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		command = strings.Join(args, " ")
		return nil, failure
	}}
	if err := adb.launchApp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := "shell monkey -p " + appPackageName + " -c android.intent.category.LAUNCHER 1"; command != want {
		t.Fatalf("command = %q, want %q", command, want)
	}
	failure = errors.New("exit status 252: ** No activities found to run, monkey aborted.")
	if err := adb.launchApp(context.Background()); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("missing app: %v", err)
	}
	failure = errors.New("device offline")
	if err := adb.launchApp(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("other failures should keep their cause: %v", err)
	}
}
