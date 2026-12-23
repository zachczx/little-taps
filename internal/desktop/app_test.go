//go:build desktop

package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"little-taps/internal/cli"
	"little-taps/internal/scraper"
)

func TestParseDevices(t *testing.T) {
	devices := parseDevices("List of devices attached\n" +
		"emulator-5554\tdevice\n" +
		"phone-123\tunauthorized\n" +
		"* daemon started successfully\n")
	if len(devices) != 2 || devices[0].Serial != "emulator-5554" || devices[0].State != "device" || devices[1].State != "unauthorized" {
		t.Fatalf("unexpected devices: %+v", devices)
	}
}

func TestValidateScrapeRequest(t *testing.T) {
	valid := scrapeRequest{
		Mode: "activity", Serial: "emulator-5554", Output: "photos",
		Date: "2025-12-19", StartTime: "11:00:00", MaxItems: 10,
		DownloadAttempts: 3, StallMinutes: 1, Alert: "sound",
	}
	if _, err := valid.prepare(); err != nil {
		t.Fatalf("valid activity request: %v", err)
	}
	invalid := valid
	invalid.DownloadAttempts = 11
	if _, err := invalid.prepare(); err == nil {
		t.Fatal("unbounded download attempts must fail")
	}
	invalid = valid
	invalid.Pace = 5
	if _, err := invalid.prepare(); err == nil {
		t.Fatal("pace above the maximum must fail")
	}
	invalid = valid
	invalid.PhotoSource = "thumbnail"
	if _, err := invalid.prepare(); err == nil {
		t.Fatal("unknown photo source must fail")
	}
	invalid = valid
	invalid.Date = ""
	if _, err := invalid.prepare(); err == nil {
		t.Fatal("activity without a date must fail")
	}
	feed := valid
	feed.Date, feed.StartTime, feed.Feed, feed.Month = "", "", true, "2026-11"
	if options, err := feed.options(); err != nil || !options.Feed || options.Month != "2026-11" {
		t.Fatalf("feed request = %+v, %v", options, err)
	}
	if _, err := feed.prepare(); err != nil {
		t.Fatalf("valid feed request: %v", err)
	}
	feed.FeedFrom = "2026-11-17"
	if options, err := feed.options(); err != nil || options.FeedFrom != "2026-11-17" {
		t.Fatalf("resumed feed request = %+v, %v", options, err)
	}
	feed.FeedUntil = "2026-09"
	if options, err := feed.options(); err != nil || options.FeedUntil != "2026-09" {
		t.Fatalf("feed request for several months = %+v, %v", options, err)
	}
	feed.FeedUntil = ""
	feed.FeedCheck = true
	if options, err := feed.options(); err != nil || !options.FeedCheck {
		t.Fatalf("feed check request = %+v, %v", options, err)
	}
	feed.FeedPosts = true
	if _, err := feed.prepare(); err == nil {
		t.Fatal("a feed run that checks and saves post pictures must fail")
	}
	feed.FeedCheck = false
	if options, err := feed.options(); err != nil || !options.FeedPosts {
		t.Fatalf("post pictures request = %+v, %v", options, err)
	}
	feed.FeedPosts = false
	feed.FeedFrom = "2026-12-01"
	if _, err := feed.prepare(); err == nil {
		t.Fatal("a date to resume from outside the month must fail")
	}
	feed.FeedFrom = ""
	feed.Month = "November"
	if _, err := feed.prepare(); err == nil {
		t.Fatal("a feed request without a YYYY-MM month must fail")
	}
	attendance := valid
	attendance.Mode = "attendance"
	attendance.Profile = "emulator"
	attendance.Until = "2025-12-01"
	if _, err := attendance.prepare(); err != nil {
		t.Fatalf("valid attendance request: %v", err)
	}
	attendance.Profile = "unknown"
	if _, err := attendance.prepare(); err == nil {
		t.Fatal("unknown coordinate profile must fail")
	}
}

func TestCLIAndAppPrepareSameScrape(t *testing.T) {
	for _, test := range []struct {
		name    string
		args    []string
		request scrapeRequest
	}{
		{
			name: "activity",
			args: []string{"activity", "--serial", " phone ", "--adb", " adb.exe ", "--output", " photos ", "--start", "12:34:56", "--max-photos", "42", "--download-attempts", "4", "--stall-after", "2m", "--alert", "terminal", "2025-12-19"},
			request: scrapeRequest{
				Mode: "activity", Serial: " phone ", ADBPath: " adb.exe ", Output: " photos ",
				Date: "2025-12-19", StartTime: "12:34:56", Profile: "emulator", MaxItems: 42,
				DownloadAttempts: 4, StallMinutes: 2, Alert: "terminal",
			},
		},
		{
			name: "attendance",
			args: []string{"attendance", "--serial", "phone", "--output", "photos", "--profile", "pixel8", "--until", "2025-12-01", "--max-pages", "30", "--stall-after", "0", "--alert", "off"},
			request: scrapeRequest{
				Mode: "attendance", Serial: "phone", Output: "photos", StartTime: "11:00:00",
				Profile: "pixel8", Until: "2025-12-01", MaxItems: 30,
				DownloadAttempts: 3, StallMinutes: 0, Alert: "off",
			},
		},
		{
			name: "attendance with weekends",
			args: []string{"attendance", "--output", "photos", "--skip-weekends=false", "--skip-holidays=false"},
			request: scrapeRequest{
				Mode: "attendance", Serial: "emulator-5554", Output: "photos", StartTime: "11:00:00",
				Profile: "emulator", MaxItems: 100, DownloadAttempts: 3, StallMinutes: 1, Alert: "toast",
				IncludeWeekends: true, IncludeHolidays: true,
			},
		},
		{
			name: "attendance in month folders",
			args: []string{"attendance", "--output", "2026", "--month-folders", "--continue", "--alert-photo"},
			request: scrapeRequest{
				Mode: "attendance", Serial: "emulator-5554", Output: "2026", StartTime: "11:00:00",
				Profile: "emulator", MaxItems: 100, DownloadAttempts: 3, StallMinutes: 1, Alert: "toast",
				MonthFolders: true, Continue: true, AlertPhoto: true,
			},
		},
		{
			name: "messages",
			args: []string{"messages", "--output", "chat", "--until", "2026-12-20", "--max-files", "50", "2026-12-01"},
			request: scrapeRequest{
				Mode: "messages", Serial: "emulator-5554", Output: "chat", StartTime: "11:00:00",
				Date: "2026-12-01", Until: "2026-12-20", Profile: "emulator", MaxItems: 50,
				DownloadAttempts: 3, StallMinutes: 1, Alert: "toast",
			},
		},
		{
			name: "messages as text only",
			args: []string{"messages", "--output", "chat", "--pictures=false", "2026-12-01"},
			request: scrapeRequest{
				Mode: "messages", Serial: "emulator-5554", Output: "chat", StartTime: "11:00:00",
				Date: "2026-12-01", Profile: "emulator", MaxItems: 500,
				DownloadAttempts: 3, StallMinutes: 1, Alert: "toast", MessagesTextOnly: true,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			options, _, err := cli.ParseScrapeArgs(test.args)
			if err != nil {
				t.Fatal(err)
			}
			fromCLI, err := scraper.Prepare(options)
			if err != nil {
				t.Fatal(err)
			}
			fromApp, err := test.request.prepare()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(fromCLI, fromApp) {
				t.Fatalf("interfaces prepared different runs: CLI %+v, app %+v", fromCLI, fromApp)
			}
		})
	}
}

func TestAppRejectsInvalidRunBeforeStarting(t *testing.T) {
	app := &App{ctx: context.Background()}
	request := scrapeRequest{
		Mode: "activity", Serial: "device", Output: "photos", Date: "2025-12-19",
		StartTime: "11:00:00", MaxItems: 10001, DownloadAttempts: 3, StallMinutes: 1, Alert: "off",
	}
	if _, err := app.Start(request); err == nil || app.active != nil || app.runID != 0 {
		t.Fatalf("invalid request started a run: %+v, %v", app, err)
	}
	request.MaxItems = 10
	request.StallMinutes = int(^uint(0) >> 1)
	if _, err := app.Start(request); err == nil || app.active != nil {
		t.Fatalf("overflowing UI duration started a run: %v", err)
	}
}

func TestAppCompletionObserverCanRestart(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{ctx: context.Background(), runID: 1}
	oldCtx, cancel := context.WithCancel(context.Background())
	oldRun := &activeRun{id: 1, cancel: cancel, done: make(chan struct{})}
	app.active = oldRun
	request := scrapeRequest{
		Mode: "activity", Serial: "device", ADBPath: "missing-adb-for-lifecycle-test", Output: t.TempDir(),
		Date: "2025-12-19", StartTime: "11:00:00", MaxItems: 10, DownloadAttempts: 3, Alert: "off",
	}
	restart := make(chan error, 1)
	newStarted := make(chan struct{})
	releaseNew := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseNew) }) }
	t.Cleanup(release)
	app.emitEvent = func(event scraper.Event) {
		if event.RunID == 1 && event.Kind == "finished" {
			_, err := app.Start(request)
			restart <- err
		}
		if event.RunID == 2 && event.Kind == "progress" {
			close(newStarted)
			<-releaseNew
		}
	}
	app.finishRun(oldRun, scraper.Event{RunID: 1, Kind: "finished"})
	if err := <-restart; err != nil {
		t.Fatalf("completion observer could not restart: %v", err)
	}
	select {
	case <-newStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("new run did not start")
	}
	if oldCtx.Err() != context.Canceled {
		t.Fatal("completed run did not release its context")
	}
	select {
	case <-oldRun.done:
	default:
		t.Fatal("completed run did not close its own done channel")
	}
	app.mu.Lock()
	newRun := app.active
	app.mu.Unlock()
	if newRun == nil || newRun.id != 2 {
		t.Fatal("old run cleanup overwrote the restarted run")
	}
	if !app.Stop() {
		t.Fatal("restarted run could not be stopped")
	}
	release()
	select {
	case <-newRun.done:
	case <-time.After(5 * time.Second):
		t.Fatal("restarted run did not finish")
	}
	if app.Stop() {
		t.Fatal("finished run is still active")
	}
}

func TestAppShutdownRejectsNewRuns(t *testing.T) {
	app := &App{ctx: context.Background()}
	app.shutdown(context.Background())
	request := scrapeRequest{
		Mode: "activity", Serial: "device", Output: "photos", Date: "2025-12-19",
		StartTime: "11:00:00", MaxItems: 10, DownloadAttempts: 3, Alert: "off",
	}
	if _, err := app.Start(request); err == nil || app.active != nil {
		t.Fatalf("shutdown app accepted a run: %v", err)
	}
}

func TestDesktopRejectsConsoleCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"gui"}, {"little-taps:open"}} {
		if err := ValidateArgs(args); err != nil {
			t.Fatalf("desktop rejected valid arguments %v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"activity", "--yes", "2025-12-19"}, {"attendance"}, {"retime", "photos"}, {"gui", "extra"}} {
		if err := ValidateArgs(args); err == nil {
			t.Fatalf("desktop accepted console arguments %v", args)
		}
	}
}

func TestAppLoadAndSaveSettings(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{}
	defaults := app.LoadSettings()
	if defaults.Alert != "toast" || defaults.Profile != "emulator" || defaults.Mode != "activity" {
		t.Fatalf("unexpected default settings: %+v", defaults)
	}
	custom := defaults
	custom.Mode = "attendance"
	custom.Serial = "device-42"
	custom.ADBPath = "C:\\tools\\adb.exe"
	custom.ActivityOutput = "C:\\photos\\activity"
	custom.AttendanceOutput = "C:\\photos\\attendance"
	custom.MessagesOutput = "C:\\photos\\messages"
	custom.MessagesMax = 800
	custom.Profile = "pixel8" // legacy alias should normalize to pixel8pro
	custom.Alert = "sound"
	custom.StallMinutes = 5
	custom.Pace = 1.5
	custom.PhotoSource = "recompressed"
	custom.IncludeWeekends = true
	custom.MonthFolders = true
	custom.MessagesTextOnly = true
	custom.IncludeHolidays = true
	custom.Continue = true
	custom.ActivityFeed = true
	custom.StocktakePhotos = true
	custom.PostCounts = true
	custom.ActivityDetails = true
	custom.AlertPhoto = true
	custom.SetupOpen = true
	if err := app.SaveSettings(custom); err != nil {
		t.Fatal(err)
	}
	loaded := app.LoadSettings()
	if loaded.Mode != "attendance" || loaded.Serial != "device-42" || loaded.ADBPath != "C:\\tools\\adb.exe" ||
		loaded.ActivityOutput != "C:\\photos\\activity" || loaded.AttendanceOutput != "C:\\photos\\attendance" ||
		loaded.MessagesOutput != "C:\\photos\\messages" || loaded.MessagesMax != 800 ||
		loaded.Profile != "pixel8pro" || loaded.Alert != "sound" || loaded.StallMinutes != 5 || loaded.Pace != 1.5 ||
		loaded.PhotoSource != "recompressed" || !loaded.IncludeWeekends || !loaded.MonthFolders || !loaded.MessagesTextOnly || !loaded.IncludeHolidays || !loaded.Continue || !loaded.ActivityFeed || !loaded.StocktakePhotos || !loaded.PostCounts || !loaded.ActivityDetails || !loaded.AlertPhoto || !loaded.SetupOpen {
		t.Fatalf("saved settings did not round-trip cleanly: %+v", loaded)
	}
}

func TestMessagesSettingsHaveDefaultsForAnOlderFile(t *testing.T) {
	defaults := (&App{}).defaultSettings()
	if filepath.Base(defaults.MessagesOutput) != "Messages" || defaults.MessagesOutput == defaults.ActivityOutput {
		t.Fatalf("messages need a folder of their own, got %q", defaults.MessagesOutput)
	}
	older := sanitizeSettings(appSettings{Mode: "attendance"}, defaults)
	if older.MessagesOutput != defaults.MessagesOutput || older.MessagesMax != 500 || older.MessagesTextOnly {
		t.Fatalf("settings without messages fields = %q, %d", older.MessagesOutput, older.MessagesMax)
	}
	if got := sanitizeSettings(appSettings{Mode: "messages"}, defaults).Mode; got != "messages" {
		t.Fatalf("mode = %q, want messages", got)
	}
}

func TestAppReadMessagesReadsOnlyTheTextOfAChat(t *testing.T) {
	folder := t.TempDir()
	for name, text := range map[string]string{
		"2026-12-16_messages.txt":            "whole",
		"12/2026-12-17_messages-partial.txt": "partial",
		"notes.txt":                          "private",
	} {
		file := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{}
	if text, err := app.ReadMessages(folder, "2026-12-16_messages.txt"); err != nil || text != "whole" {
		t.Fatalf("whole day = %q, %v", text, err)
	}
	if text, err := app.ReadMessages(folder, "12/2026-12-17_messages-partial.txt"); err != nil || text != "partial" {
		t.Fatalf("partial day = %q, %v", text, err)
	}
	for _, path := range []string{"notes.txt", "../2026-12-16_messages.txt", "2026-12-18_messages.txt"} {
		if text, err := app.ReadMessages(folder, path); err == nil {
			t.Fatalf("%s was read: %q", path, text)
		}
	}
}

func TestAppOpenPathRejectsMissingPath(t *testing.T) {
	app := &App{}
	if err := app.OpenPath(""); err == nil {
		t.Fatal("empty path must fail")
	}
	if err := app.OpenPath(t.TempDir() + "\\does-not-exist"); err == nil {
		t.Fatal("missing path must fail")
	}
}

func TestAppAnswersMissingPhotoQuestion(t *testing.T) {
	app := &App{}
	var events []scraper.Event
	var mu sync.Mutex
	report := func(event scraper.Event) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	}
	photo := scraper.MissingPhoto{Date: "2026-12-01", Side: "sign-in", Time: "08:31"}
	if err := app.AnswerMissingPhoto(7, "missing"); err == nil {
		t.Fatal("an answer with no question waiting must be rejected")
	}
	result := make(chan scraper.MissingPhotoAnswer, 1)
	go func() {
		answer, err := app.askMissingPhoto(context.Background(), 7, photo, report)
		if err != nil {
			t.Error(err)
		}
		result <- answer
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		asked := len(events) == 1
		mu.Unlock()
		if asked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the question was not reported")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if event := events[0]; event.Kind != "question" || event.Photo == nil || *event.Photo != photo {
		t.Fatalf("question event = %+v", event)
	}
	if err := app.AnswerMissingPhoto(8, "missing"); err == nil {
		t.Fatal("an answer for another run must be rejected")
	}
	if err := app.AnswerMissingPhoto(7, "maybe"); err == nil {
		t.Fatal("an unknown answer must be rejected")
	}
	if err := app.AnswerMissingPhoto(7, "retry"); err != nil {
		t.Fatal(err)
	}
	if answer := <-result; answer != scraper.RetryMissingPhoto {
		t.Fatalf("answer = %q", answer)
	}
	if err := app.AnswerMissingPhoto(7, "retry"); err == nil {
		t.Fatal("a question can be answered only once")
	}
}

func TestAppMissingPhotoQuestionEndsWithRun(t *testing.T) {
	app := &App{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := app.askMissingPhoto(ctx, 1, scraper.MissingPhoto{}, func(scraper.Event) {})
	if err == nil {
		t.Fatal("a stopped run must not wait for an answer")
	}
	if err := app.AnswerMissingPhoto(1, "missing"); err == nil {
		t.Fatal("the question must be cleared when the run stops")
	}
}

func TestAppStocktake(t *testing.T) {
	app := &App{}
	if _, err := app.Stocktake("attendance", "  "); err == nil {
		t.Fatal("an empty folder must be rejected")
	}
	stock, err := app.Stocktake("activity", " "+t.TempDir()+" ")
	if err != nil || stock.Mode != scraper.ActivityMode || len(stock.Activity) != 0 {
		t.Fatalf("stock = %+v, %v", stock, err)
	}
}

func TestAppMoveIntoMonthFolders(t *testing.T) {
	app := &App{}
	if _, err := app.MoveIntoMonthFolders(" "); err == nil {
		t.Fatal("an empty folder must be rejected")
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "2026-01-05_0830_sign-in.jpg"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := app.MoveIntoMonthFolders(" " + folder + " ")
	if err != nil || result.Moved != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "01", "2026-01-05_0830_sign-in.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestAppSaveSettingsPreservesWindowBounds(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{}
	saved := app.LoadSettings()
	saved.WindowWidth = 1480
	saved.WindowHeight = 900
	saved.WindowX = 120
	saved.WindowY = 80
	saved.WindowHasPos = true
	if err := app.SaveSettings(saved); err != nil {
		t.Fatal(err)
	}
	// A form save without window fields must keep the saved window geometry.
	formOnly := app.defaultSettings()
	formOnly.Pace = 1.5
	if err := app.SaveSettings(formOnly); err != nil {
		t.Fatal(err)
	}
	loaded := app.LoadSettings()
	if loaded.Pace != 1.5 || loaded.WindowWidth != 1480 || loaded.WindowHeight != 900 || !loaded.WindowHasPos || loaded.WindowX != 120 || loaded.WindowY != 80 {
		t.Fatalf("window bounds were not preserved: %+v", loaded)
	}
}

func TestAppDeleteNote(t *testing.T) {
	folder := t.TempDir()
	monthDir := filepath.Join(folder, "03")
	if err := os.MkdirAll(monthDir, 0o700); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(monthDir, "2026-03-14_0830_sign-in.jpg")
	if err := os.WriteFile(photo, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(monthDir, "2026-03-14_1730_sign-out.no-photo.txt")
	if err := os.WriteFile(note, []byte("missing"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := &App{}

	if err := app.DeleteNoPhotoNote(folder, "03/2026-03-14_0830_sign-in.jpg"); err == nil {
		t.Fatal("deleting a photo via DeleteNoPhotoNote must be rejected")
	}
	app.active = &activeRun{id: 1}
	if err := app.DeleteNoPhotoNote(folder, "03/2026-03-14_1730_sign-out.no-photo.txt"); err == nil {
		t.Fatal("deleting a note during an active run must be rejected")
	}
	app.active = nil
	if err := app.DeleteNoPhotoNote(folder, "03/2026-03-14_1730_sign-out.no-photo.txt"); err != nil {
		t.Fatalf("delete note failed: %v", err)
	}
	if _, err := os.Stat(note); !os.IsNotExist(err) {
		t.Fatalf("note should have been deleted: %v", err)
	}
}

func TestAppMissingPhotoCapturesScreenshot(t *testing.T) {
	var taskbar []string
	app := &App{
		active: &activeRun{id: 3, serial: "emulator-5554", daysDone: 2, daysTotal: 10},
		taskbarUpdate: func(state taskbarState, completed, total uint64) {
			name := map[taskbarState]string{taskbarNormal: "normal", taskbarPaused: "paused", taskbarIndeterminate: "indeterminate"}[state]
			taskbar = append(taskbar, fmt.Sprintf("%s %d/%d", name, completed, total))
		},
		captureScreen: func(_ context.Context, serial, _ string) ([]byte, error) {
			if serial != "emulator-5554" {
				t.Fatalf("unexpected serial %q", serial)
			}
			return []byte("pngdata"), nil
		},
	}
	var got scraper.Event
	asked := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = app.askMissingPhoto(context.Background(), 3, scraper.MissingPhoto{Date: "2026-03-14", Side: "sign-in", Time: "08:30"}, func(ev scraper.Event) {
			got = ev
			close(asked)
		})
	}()
	<-asked
	if got.Photo == nil || got.Photo.Screenshot != "data:image/png;base64,cG5nZGF0YQ==" {
		t.Fatalf("screenshot was not attached: %+v", got.Photo)
	}
	if err := app.AnswerMissingPhoto(3, "missing"); err != nil {
		t.Fatal(err)
	}
	<-done
	if last := taskbar[len(taskbar)-1]; last != "normal 2/10" {
		t.Fatalf("after the answer the taskbar should show the run's progress again, got %v", taskbar)
	}
}

func TestAppTaskbarFollowsDayProgressNotTheItemLimit(t *testing.T) {
	var taskbar []string
	app := &App{taskbarUpdate: func(state taskbarState, completed, total uint64) {
		taskbar = append(taskbar, fmt.Sprintf("%d %d/%d", state, completed, total))
	}}
	run := &activeRun{id: 1}
	app.trackProgress(run, scraper.Event{Kind: "saved", Message: "Saved sign-in attendance photo"})
	app.trackProgress(run, scraper.Event{Kind: "progress", Page: 1})
	if len(taskbar) != 0 {
		t.Fatalf("events without a known total must leave the taskbar alone, got %v", taskbar)
	}
	app.trackProgress(run, scraper.Event{Kind: "progress", Page: 3, DaysDone: 4, DaysTotal: 10})
	want := fmt.Sprintf("%d 4/10", taskbarNormal)
	if len(taskbar) != 1 || taskbar[0] != want {
		t.Fatalf("got %v, want [%s]", taskbar, want)
	}
	if run.daysDone != 4 || run.daysTotal != 10 {
		t.Fatalf("run progress not kept: %d of %d", run.daysDone, run.daysTotal)
	}
}

func TestParseDoctorLine(t *testing.T) {
	item, ok := parseDoctorLine("progress", "OK   Device: emulator-5554 ready")
	if !ok || item.Status != "ok" || item.Label != "Device" || item.Detail != "emulator-5554 ready" {
		t.Fatalf("unexpected ok item: %+v, %v", item, ok)
	}
	item, ok = parseDoctorLine("warning", "FAIL Screen size: 1080x2400")
	if !ok || item.Status != "fail" || item.Label != "Screen size" || item.Detail != "1080x2400" {
		t.Fatalf("unexpected fail item: %+v, %v", item, ok)
	}
	if item.Action != "" {
		t.Fatalf("opening the app does not fix a screen size: %+v", item)
	}
	item, _ = parseDoctorLine("warning", "FAIL Foreground app: "+scraper.WrongAppPrefix+"; it is showing the home screen")
	if item.Action != "launch" {
		t.Fatalf("a wrong app should offer to open Small Wonder: %+v", item)
	}
	item, ok = parseDoctorLine("warning", "WARN Notifications: on")
	if !ok || item.Status != "warn" || item.Label != "Notifications" {
		t.Fatalf("unexpected warn item: %+v, %v", item, ok)
	}
}

func TestAppActivityResumeForecast(t *testing.T) {
	folder := t.TempDir()
	app := &App{}
	if got := app.ActivityResume(folder, "2025-12-19", "11:00:00", false); got.Saved != 0 || got.Problem != "" {
		t.Fatalf("empty folder: %+v", got)
	}
	for _, name := range []string{"2025-12-19_110000_000.jpg", "2025-12-19_110001_001.jpg"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := app.ActivityResume(folder, "2025-12-19", "11:00:00", false); got.Saved != 2 || got.Problem != "" {
		t.Fatalf("two saved photos: %+v", got)
	}
	// A gap in the sequence makes a run refuse to start, so say why.
	if err := os.WriteFile(filepath.Join(folder, "2025-12-19_110003_003.jpg"), []byte("photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := app.ActivityResume(folder, "2025-12-19", "11:00:00", false); got.Problem == "" {
		t.Fatalf("a gap should be reported: %+v", got)
	}
}

func TestAppReadRunPhotoStaysInTheRunFolder(t *testing.T) {
	folder := t.TempDir()
	photo := filepath.Join(folder, "03", "2026-03-14_0830_sign-in.jpg")
	if err := os.MkdirAll(filepath.Dir(photo), 0o700); err != nil {
		t.Fatal(err)
	}
	writeJPEG(t, photo, 1200, 900)
	outside := filepath.Join(t.TempDir(), "other.jpg")
	writeJPEG(t, outside, 10, 10)
	app := &App{}
	if _, err := app.ReadRunPhoto(photo); err == nil {
		t.Fatal("reading before any run must be rejected")
	}
	app.runOutput = folder
	got, err := app.ReadRunPhoto(photo)
	if err != nil || !strings.HasPrefix(got, "data:image/jpeg;base64,") {
		t.Fatalf("got %.40q, %v", got, err)
	}
	thumb, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimPrefix(got, "data:image/jpeg;base64,"))))
	if err != nil || thumb.Width != 480 || thumb.Height != 360 {
		t.Fatalf("thumbnail should be 480x360, got %dx%d, %v", thumb.Width, thumb.Height, err)
	}
	if _, err := app.ReadRunPhoto(outside); err == nil {
		t.Fatal("a photo outside the run's folder must be rejected")
	}
}

func TestAppReadDiagnosticsScreenshot(t *testing.T) {
	root := t.TempDir()
	t.Setenv(scraper.AppDataDirEnv, root)
	dir := filepath.Join(root, "diagnostics", "20260314-101500-attendance-1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "screen.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	got, err := app.ReadDiagnosticsScreenshot(dir)
	if err != nil || got != "data:image/png;base64,cG5n" {
		t.Fatalf("got %q, %v", got, err)
	}
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "screen.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{elsewhere, filepath.Join(root, "diagnostics"), filepath.Join(dir, "..", "..")} {
		if _, err := app.ReadDiagnosticsScreenshot(bad); err == nil {
			t.Fatalf("%s must be rejected", bad)
		}
	}
}

func TestRestorablePositionNeedsTheTitleBarOnAMonitor(t *testing.T) {
	// A primary monitor at 0,0 and a second one to its left.
	monitors := [][4]int{{0, 0, 1920, 1080}, {-2560, 0, 0, 1440}}
	onMonitor := func(x, y int) bool {
		for _, m := range monitors {
			if x >= m[0] && x < m[2] && y >= m[1] && y < m[3] {
				return true
			}
		}
		return false
	}
	at := func(x, y int) appSettings {
		return appSettings{WindowX: x, WindowY: y, WindowWidth: 1360, WindowHeight: 840, WindowHasPos: true}
	}
	for _, test := range []struct {
		name string
		at   appSettings
		ok   bool
	}{
		{"primary monitor", at(200, 100), true},
		{"monitor left of the primary", at(-2400, 50), true},
		{"hanging off the left edge with the title bar's right end on screen", at(-1100, 100), true},
		{"a right-hand monitor since disconnected", at(2200, 100), false},
		{"above every monitor", at(200, -400), false},
	} {
		x, y, ok := restorablePosition(test.at, onMonitor)
		if ok != test.ok || (ok && (x != test.at.WindowX || y != test.at.WindowY)) {
			t.Errorf("%s: got %d,%d %v, want ok=%v", test.name, x, y, ok, test.ok)
		}
	}
	maximised := at(200, 100)
	maximised.WindowMaximized = true
	if _, _, ok := restorablePosition(maximised, onMonitor); ok {
		t.Error("a maximised window keeps Windows' placement")
	}
	if _, _, ok := restorablePosition(appSettings{}, onMonitor); ok {
		t.Error("no saved position, nothing to restore")
	}
}

func writeJPEG(t *testing.T, path string, width, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := jpeg.Encode(file, img, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPhotoHandlerServesThumbnailsAndOriginalsInsideTheFolder(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "03"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeJPEG(t, filepath.Join(folder, "03", "2026-03-14_0830_sign-in.jpg"), 1000, 500)
	if err := os.WriteFile(filepath.Join(folder, "03", "2026-03-14_1730_sign-out.no-photo.txt"), []byte("note"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	handler := app.photoHandler()
	get := func(route, path, width string) *httptest.ResponseRecorder {
		query := url.Values{"folder": {folder}, "path": {path}}
		if width != "" {
			query.Set("w", width)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, route+"?"+query.Encode(), nil))
		return recorder
	}

	thumb := get("/thumb", "03/2026-03-14_0830_sign-in.jpg", "200")
	if thumb.Code != http.StatusOK || thumb.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumb: %d %s", thumb.Code, thumb.Body.String())
	}
	config, err := jpeg.DecodeConfig(thumb.Body)
	if err != nil || config.Width != 200 || config.Height != 100 {
		t.Fatalf("thumb should be 200x100, got %dx%d, %v", config.Width, config.Height, err)
	}
	if len(app.thumbs.entries) != 1 {
		t.Fatalf("thumbnail should be cached, cache has %d", len(app.thumbs.entries))
	}
	if again := get("/thumb", "03/2026-03-14_0830_sign-in.jpg", "200"); again.Code != http.StatusOK || len(app.thumbs.entries) != 1 {
		t.Fatalf("second request should reuse the cache: %d, %d entries", again.Code, len(app.thumbs.entries))
	}

	original := get("/photo", "03/2026-03-14_0830_sign-in.jpg", "")
	if original.Code != http.StatusOK {
		t.Fatalf("photo: %d %s", original.Code, original.Body.String())
	}
	if config, err := jpeg.DecodeConfig(original.Body); err != nil || config.Width != 1000 {
		t.Fatalf("photo should be the original, got %dx%d, %v", config.Width, config.Height, err)
	}

	for _, bad := range []struct{ route, path string }{
		{"/thumb", "../outside.jpg"},
		{"/photo", "../../etc/passwd"},
		{"/photo", "03/2026-03-14_1730_sign-out.no-photo.txt"},
		{"/thumb", filepath.Join(folder, "03", "2026-03-14_0830_sign-in.jpg")},
	} {
		if response := get(bad.route, bad.path, ""); response.Code == http.StatusOK {
			t.Errorf("%s %s should be refused", bad.route, bad.path)
		}
	}
}

func TestShrinkAveragesYCbCrLikeAnyOtherImage(t *testing.T) {
	src := image.NewYCbCr(image.Rect(0, 0, 64, 48), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = uint8(60 + i%120)
	}
	for i := range src.Cb {
		src.Cb[i], src.Cr[i] = uint8(110+i%30), uint8(140-i%30)
	}
	plain := image.NewRGBA(src.Bounds())
	draw.Draw(plain, plain.Bounds(), src, image.Point{}, draw.Src)
	fast, slow := shrink(src, 16), shrink(plain, 16)
	if fast.Bounds() != slow.Bounds() || fast.Bounds().Dx() != 16 || fast.Bounds().Dy() != 12 {
		t.Fatalf("sizes differ: %v and %v", fast.Bounds(), slow.Bounds())
	}
	for y := range 12 {
		for x := range 16 {
			a, b := fast.At(x, y).(color.RGBA), slow.At(x, y).(color.RGBA)
			for _, pair := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
				if diff := int(pair[0]) - int(pair[1]); diff < -4 || diff > 4 {
					t.Fatalf("pixel %d,%d: %v and %v", x, y, a, b)
				}
			}
		}
	}
}

func TestThumbnailLeavesTheQueueWhenTheRequestEnds(t *testing.T) {
	file := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, file, 40, 30)
	cache := newThumbCache(4)
	for range thumbDecoders {
		cache.decode <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cache.thumbnail(ctx, file, 20, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("a request that ended should leave the queue, got %v", err)
	}
	<-cache.decode
	if _, err := cache.thumbnail(t.Context(), file, 20, nil); err != nil {
		t.Fatal(err)
	}
}

func TestThumbCacheDropsTheLeastRecentlyUsed(t *testing.T) {
	cache := newThumbCache(2)
	a, b, c := thumbKey{path: "a"}, thumbKey{path: "b"}, thumbKey{path: "c"}
	cache.put(a, []byte("a"))
	cache.put(b, []byte("b"))
	cache.get(a)
	cache.put(c, []byte("c"))
	if _, ok := cache.get(b); ok {
		t.Fatal("b was least recently used and should be gone")
	}
	if _, ok := cache.get(a); !ok {
		t.Fatal("a was used recently and should stay")
	}
}

func TestAppCLICommandMatchesTheForm(t *testing.T) {
	app := &App{}
	got, err := app.CLICommand(scrapeRequest{
		Mode: "attendance", Serial: "emulator-5554", Output: `C:\Photos\Kid 2026`, Until: "2026-01-05",
		Profile: "emulator", MaxItems: 100, DownloadAttempts: 3, StallMinutes: 1, Pace: 1, Alert: "toast",
		Continue: true, MonthFolders: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{" attendance ", `'--output=C:\Photos\Kid 2026'`, "--until=2026-01-05", "--continue=true", "--month-folders=true"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing %q", got, want)
		}
	}
	// Weekends and holidays are skipped by default, so no flag is needed.
	if strings.Contains(got, "skip-") {
		t.Errorf("default skips should not be spelled out: %q", got)
	}
}

func TestThemeSettingIsKeptOrFallsBackToSystem(t *testing.T) {
	app := &App{}
	fallback := app.defaultSettings()
	if fallback.Theme != "system" {
		t.Fatalf("default theme = %q, want system", fallback.Theme)
	}
	for _, test := range []struct{ saved, want string }{
		{"light", "light"}, {"dark", "dark"}, {"system", "system"}, {"", "system"}, {"purple", "system"},
	} {
		if got := sanitizeSettings(appSettings{Theme: test.saved}, fallback).Theme; got != test.want {
			t.Errorf("saved %q: got %q, want %q", test.saved, got, test.want)
		}
	}
	if err := app.SetTheme("purple"); err == nil {
		t.Error("an unknown theme must be refused")
	}
	if usesDark("light") {
		t.Error("the light theme is never dark")
	}
	if !usesDark("dark") {
		t.Error("the dark theme is always dark")
	}
}

func TestPaneWidthsClampAndPreserveOnSave(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{}
	defaults := app.LoadSettings()
	if defaults.SetupWidth != defaultSetupWidth || defaults.SideWidth != defaultSideWidth {
		t.Fatalf("unexpected default pane widths: %+v", defaults)
	}

	clamped := sanitizeSettings(appSettings{SetupWidth: 120, SideWidth: 999}, defaults)
	if clamped.SetupWidth != minSetupWidth || clamped.SideWidth != maxSideWidth {
		t.Fatalf("pane widths did not clamp: %+v", clamped)
	}

	saved := defaults
	saved.SetupWidth = 420
	saved.SideWidth = 480
	if err := app.SaveSettings(saved); err != nil {
		t.Fatal(err)
	}
	partial := app.defaultSettings()
	partial.SetupWidth = 0
	partial.SideWidth = 0
	if err := app.SaveSettings(partial); err != nil {
		t.Fatal(err)
	}
	reloaded := app.LoadSettings()
	if reloaded.SetupWidth != 420 || reloaded.SideWidth != 480 {
		t.Fatalf("pane widths were not preserved: %+v", reloaded)
	}
}

func TestResolveDroppedFolderAndIgnoreWhileBusy(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "2026-03-14_0830_sign-in.jpg")
	if err := os.WriteFile(file, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveDroppedFolder([]string{"  ", dir}); err != nil || got != filepath.Clean(dir) {
		t.Fatalf("directory drop = %q, %v", got, err)
	}
	if got, err := ResolveDroppedFolder([]string{file}); err != nil || got != filepath.Clean(dir) {
		t.Fatalf("file drop should resolve to parent folder, got %q, %v", got, err)
	}
	if _, err := ResolveDroppedFolder([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("missing dropped path must fail")
	}
	if _, err := ResolveDroppedFolder(nil); err == nil {
		t.Fatal("empty drop list must fail")
	}

	var dropped string
	app := &App{emitDrop: func(folder string) { dropped = folder }}
	app.active = &activeRun{id: 1}
	app.handleFileDrop([]string{dir})
	if dropped != "" {
		t.Fatalf("drop during an active run must be ignored, got %q", dropped)
	}
	app.active = nil
	app.handleFileDrop([]string{file})
	if dropped != filepath.Clean(dir) {
		t.Fatalf("expected dropped folder %q, got %q", filepath.Clean(dir), dropped)
	}
}

func TestRecentRunsKeepTheLastTenNewestFirst(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{}
	if runs := app.RecentRuns(); len(runs) != 0 {
		t.Fatalf("no history yet, got %v", runs)
	}
	start := time.Date(2026, 3, 14, 8, 0, 0, 0, time.UTC)
	for i := range 12 {
		run := &activeRun{mode: "activity", output: `C:\Photos\2026`, started: start}
		run.noteEvent(scraper.Event{Kind: "saved"})
		run.noteEvent(scraper.Event{Kind: "retry"})
		run.noteEvent(scraper.Event{Kind: "warning", LogFile: "run.log"})
		record := run.record(scraper.Event{Kind: "finished", Message: fmt.Sprint(i)}, start.Add(95*time.Second))
		if err := app.recordRun(record); err != nil {
			t.Fatal(err)
		}
	}
	runs := app.RecentRuns()
	if len(runs) != maxRecentRuns {
		t.Fatalf("history holds %d runs, want %d", len(runs), maxRecentRuns)
	}
	first := runs[0]
	if first.Message != "11" || first.Saved != 1 || first.Retries != 1 || first.Warnings != 1 || first.Seconds != 95 || first.LogFile != "run.log" {
		t.Fatalf("newest run = %+v", first)
	}
	if runs[len(runs)-1].Message != "2" {
		t.Fatalf("oldest kept run = %+v", runs[len(runs)-1])
	}
}

func TestReadRunLogReadsOnlyLogsInTheHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(scraper.AppDataDirEnv, dir)
	app := &App{}
	short, long, other := filepath.Join(dir, "short.log"), filepath.Join(dir, "long.log"), filepath.Join(dir, "other.log")
	gone := filepath.Join(dir, "gone.log")
	for file, text := range map[string]string{
		short: "one\ntwo\n",
		long:  strings.Repeat("a line of the log\n", maxRunLogBytes/10) + "the end\n",
		other: "private",
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{short, long, gone} {
		if err := app.recordRun(runRecord{LogFile: file}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := app.ReadRunLog(short); err != nil || got != "one\ntwo\n" {
		t.Fatalf("short log = %q, %v", got, err)
	}
	got, err := app.ReadRunLog(long)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	if len(got) > maxRunLogBytes+100 || lines[1] != "a line of the log" || !strings.HasSuffix(got, "the end\n") {
		t.Fatalf("long log: %d bytes, second line %q", len(got), lines[1])
	}
	for _, file := range []string{other, gone, ""} {
		if _, err := app.ReadRunLog(file); err == nil {
			t.Fatalf("ReadRunLog(%q) should fail", file)
		}
	}
}

func TestLaunchAppWaitsForTheRun(t *testing.T) {
	app := &App{active: &activeRun{id: 1}}
	if err := app.LaunchApp("emulator-5554", ""); err == nil {
		t.Fatal("launch must refuse while a run is active")
	}
}

func TestRetimeFolderWaitsForTheRun(t *testing.T) {
	app := &App{active: &activeRun{id: 1}}
	if _, err := app.RetimeFolder(t.TempDir()); err == nil {
		t.Fatal("retime must refuse while a run is active")
	}
	app.active = nil
	if _, err := app.RetimeFolder(""); err == nil {
		t.Fatal("retime needs a folder")
	}
	dir := t.TempDir()
	result, err := app.RetimeFolder(dir)
	if err != nil || result.Updated != 0 {
		t.Fatalf("empty folder retime = %+v, %v", result, err)
	}
	if app.retiming {
		t.Fatal("retime must clear its busy flag")
	}
}

func TestPhotoInfoStaysInsideTheFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jpg"), []byte("not really a jpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	info, err := app.PhotoInfo(dir, "a.jpg")
	if err != nil || info.Bytes != 17 || info.Captured != "" || info.Modified == "" {
		t.Fatalf("PhotoInfo = %+v, %v", info, err)
	}
	if _, err := app.PhotoInfo(dir, "../outside.jpg"); err == nil {
		t.Fatal("PhotoInfo must not read outside the save folder")
	}
}

func TestWindowOptionsKeepASolidWindowWithoutMica(t *testing.T) {
	solid := windowOptions(windows.Dark, false)
	if solid.WindowIsTranslucent || solid.WebviewIsTransparent || solid.CustomTheme.DarkModeTitleBar != 0x000E0F0D {
		t.Fatalf("without Mica the window should be solid with a coloured title bar: %+v", solid)
	}
	mica := windowOptions(windows.Dark, true)
	if !mica.WindowIsTranslucent || !mica.WebviewIsTransparent || mica.BackdropType != windows.Mica || mica.CustomTheme.DarkModeTitleBar != -2 || mica.CustomTheme.LightModeTitleBar != -2 {
		t.Fatalf("with Mica the title bar and the page should show the backdrop: %+v", mica)
	}
}
