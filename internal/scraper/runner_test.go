package scraper

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"little-taps/internal/alert"
)

// Subprocess ADB and jpegtran stand-ins for tests. No real device is accessed.
func TestMain(m *testing.M) {
	if mode := os.Getenv("SCRAPER_TEST_JPEGTRAN"); mode != "" {
		fakeJpegtran(mode, os.Args[1:])
	}
	if os.Getenv("SCRAPER_TEST_ADB") == "1" {
		args := os.Args[1:]
		if len(args) < 3 || args[0] != "-s" || args[1] != "test-device" {
			os.Exit(2)
		}
		switch strings.Join(args[2:], " ") {
		case "get-state":
			fmt.Println("device")
		case "shell wm size":
			if override := os.Getenv("SCRAPER_TEST_WM_SIZE"); override != "" {
				fmt.Println(override)
			} else {
				fmt.Println("Physical size: 1344x2992")
			}
		case "shell dumpsys window":
			if override := os.Getenv("SCRAPER_TEST_FOCUS"); override != "" {
				fmt.Println(override)
			} else {
				fmt.Printf("  mCurrentFocus=Window{1234567 u0 %s/%s.MainActivity}\n", appPackageName, appPackageName)
			}
		case "shell " + uiDumpCommand():
			fmt.Printf(`<hierarchy><node resource-id="%s" text="19 Dec 2025"/><node resource-id="%s" text="00:00"/><node resource-id="%s" text="00:00"/></hierarchy>`, gridDateID, dropOffID, pickUpID)
		case "exec-out screencap -p":
			_, _ = os.Stdout.Write([]byte("\x89PNG\r\n\x1a\nfake-screenshot"))
		default:
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestPrepareScrapeRejectsInvalidOptionsBeforeToolAccess(t *testing.T) {
	valid := DefaultOptions("activity")
	valid.Date = "2025-12-19"
	valid.ADBPath = "missing-adb-for-invalid-input"
	for _, test := range []struct {
		name   string
		change func(*Options)
		want   string
	}{
		{"mode", func(o *Options) { o.Mode = "other" }, "choose Activity"},
		{"serial", func(o *Options) { o.Serial = " " }, "ADB device"},
		{"output", func(o *Options) { o.Output = " " }, "output folder"},
		{"zero limit", func(o *Options) { o.MaxItems = 0 }, "limit"},
		{"high limit", func(o *Options) { o.MaxItems = 10001 }, "limit"},
		{"zero attempts", func(o *Options) { o.DownloadAttempts = 0 }, "download attempts"},
		{"high attempts", func(o *Options) { o.DownloadAttempts = 11 }, "download attempts"},
		{"negative stall", func(o *Options) { o.StallAfter = -time.Second }, "stall alert"},
		{"high stall", func(o *Options) { o.StallAfter = 24*time.Hour + time.Second }, "stall alert"},
		{"zero pace", func(o *Options) { o.Pace = 0 }, "pace"},
		{"low pace", func(o *Options) { o.Pace = 0.4 }, "pace"},
		{"high pace", func(o *Options) { o.Pace = 3.1 }, "pace"},
		{"NaN pace", func(o *Options) { o.Pace = math.NaN() }, "pace"},
		{"alert", func(o *Options) { o.Alert = "other" }, "invalid --alert"},
		{"date", func(o *Options) { o.Date = "2025-02-30" }, "date"},
		{"time", func(o *Options) { o.StartTime = "25:00:00" }, "time"},
		{"profile", func(o *Options) { o.Mode, o.Profile = "attendance", "other" }, "profile"},
		{"until", func(o *Options) { o.Mode, o.Until = "attendance", "2025-02-30" }, "end date"},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := valid
			test.change(&options)
			plan, err := Prepare(options)
			if err == nil || !strings.Contains(err.Error(), test.want) || plan != (Plan{}) {
				t.Fatalf("invalid input produced a plan: %+v, %v", plan, err)
			}
		})
	}
}

func TestExecuteScrapeCancelledBeforeToolAccess(t *testing.T) {
	options := DefaultOptions("activity")
	options.Date, options.ADBPath = "2025-12-19", "missing-adb"
	plan, err := Prepare(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Execute(ctx, plan, Interaction{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation before ADB lookup, got %v", err)
	}
}

func TestExecuteScrapeWithFakeADB(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	toolName := "exiftool"
	if runtime.GOOS == "windows" {
		toolName += ".exe"
	}
	// These runs need tool discovery but perform no metadata writes.
	if err := os.WriteFile(filepath.Join(dir, toolName), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SCRAPER_TEST_ADB", "1")
	t.Setenv(AppDataDirEnv, t.TempDir())
	for _, mode := range []Mode{ActivityMode, AttendanceMode} {
		t.Run(string(mode), func(t *testing.T) {
			output := t.TempDir()
			options := DefaultOptions(mode)
			options.Serial, options.ADBPath, options.Output = "test-device", executable, output
			options.Date, options.Until, options.MaxItems = "2025-12-19", "2025-12-19", 1
			// With alerts on, since each is also reported as an event of the run.
			options.StallAfter, options.Alert, options.AlertPhoto = 0, "terminal", true
			if mode == ActivityMode {
				if err := os.WriteFile(filepath.Join(output, "2025-12-19_110000_000.png"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := Prepare(options)
			if err != nil {
				t.Fatal(err)
			}
			original := plan
			var events []Event
			interaction := Interaction{
				Report: func(event Event) { events = append(events, event) },
				ConfirmActivity: func(context.Context, int) error {
					t.Fatal("completed activity must not prompt")
					return nil
				},
			}
			for range 2 {
				if err := Execute(context.Background(), plan, interaction); err != nil {
					t.Fatal(err)
				}
			}
			if plan != original {
				t.Fatal("execution mutated its prepared plan")
			}
			if len(events) < 4 {
				t.Fatalf("fake %s runs lost progress events: %+v", mode, events)
			}
			if events[0].LogFile == "" {
				t.Fatalf("expected persistent run log path on first event: %+v", events[0])
			}
			if _, err := os.Stat(events[0].LogFile); err != nil {
				t.Fatalf("expected run log file on disk: %v", err)
			}
			if mode == AttendanceMode && events[1].Current != "2025-12-19" {
				t.Fatalf("missing attendance progress: %+v", events)
			}
		})
	}
}

func TestExecuteScrapeSavesDiagnosticsOnFailure(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	toolDir := t.TempDir()
	toolName := "exiftool"
	if runtime.GOOS == "windows" {
		toolName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(toolDir, toolName), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	t.Setenv("PATH", toolDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SCRAPER_TEST_ADB", "1")
	t.Setenv("SCRAPER_TEST_FOCUS", "  mCurrentFocus=Window{1234 u0 com.google.android.apps.nexuslauncher/.NexusLauncherActivity}")
	t.Setenv(AppDataDirEnv, dataDir)

	options := DefaultOptions(AttendanceMode)
	options.Serial, options.ADBPath, options.Output = "test-device", executable, t.TempDir()
	options.StallAfter, options.Alert = 0, "off"
	plan, err := Prepare(options)
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	err = Execute(context.Background(), plan, Interaction{
		Report: func(event Event) { events = append(events, event) },
	})
	if err == nil || !strings.Contains(err.Error(), "Small Wonder isn't open on the device; it is showing the home screen") {
		t.Fatalf("expected foreground app preflight error, got %v", err)
	}
	var diagDir string
	for _, event := range events {
		if event.DiagnosticsDir != "" {
			diagDir = event.DiagnosticsDir
		}
	}
	if diagDir == "" {
		t.Fatalf("expected diagnostics event on failure, got %+v", events)
	}
	for _, name := range []string{"run.log", "ui.xml", "screen.png"} {
		info, statErr := os.Stat(filepath.Join(diagDir, name))
		if statErr != nil || info.Size() == 0 {
			t.Fatalf("expected non-empty diagnostics file %s in %s: %v", name, diagDir, statErr)
		}
	}
}

func TestRunDoctorWithFakeADB(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	toolDir := t.TempDir()
	toolName := "exiftool"
	if runtime.GOOS == "windows" {
		toolName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(toolDir, toolName), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", toolDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SCRAPER_TEST_ADB", "1")

	var events []Event
	err = Doctor(context.Background(), DoctorOptions{
		Serial:  "test-device",
		ADBPath: executable,
		Mode:    AttendanceMode,
		Profile: "emulator",
	}, func(event Event) { events = append(events, event) })
	if err != nil {
		t.Fatalf("expected healthy doctor run, got %v (%+v)", err, events)
	}

	// The fake device shows the attendance grid, which a messages run cannot start from.
	err = Doctor(context.Background(), DoctorOptions{Serial: "test-device", ADBPath: executable, Mode: MessagesMode}, nil)
	if err == nil || !strings.HasSuffix(err.Error(), ": Chat") {
		t.Fatalf("expected only the chat to be missing, got %v", err)
	}

	t.Setenv("SCRAPER_TEST_WM_SIZE", "Physical size: 1080x2400")
	err = Doctor(context.Background(), DoctorOptions{
		Serial:  "test-device",
		ADBPath: executable,
		Mode:    AttendanceMode,
		Profile: "emulator",
	}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "Screen size") {
		t.Fatalf("expected screen size failure from doctor, got %v", err)
	}
}

func TestActivityConfirmationUsesResumeAndStopsBeforeDownload(t *testing.T) {
	output := t.TempDir()
	if err := os.WriteFile(filepath.Join(output, "2025-12-19_110000_000.png"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	adb := &adbClient{runFn: func(context.Context, ...string) ([]byte, error) {
		t.Fatal("download started before confirmation")
		return nil, nil
	}}
	notify, _ := alert.New("off")
	confirmed := false
	err = runActivity(context.Background(), adb, nil, saveLayout{root: output}, start, 10, 3, notify, 0, func(_ context.Context, photo int) error {
		confirmed = true
		if photo != 2 {
			t.Fatalf("expected first unsaved photo 2, got %d", photo)
		}
		return context.Canceled
	})
	if !confirmed || !errors.Is(err, context.Canceled) {
		t.Fatalf("confirmation did not stop the run: %v", err)
	}
}

func TestAdbPacedScalesSettleWaits(t *testing.T) {
	for _, test := range []struct {
		pace float64
		want time.Duration
	}{
		{0, 3 * time.Second},
		{1, 3 * time.Second},
		{0.5, 1500 * time.Millisecond},
		{2, 6 * time.Second},
	} {
		adb := &adbClient{pace: test.pace}
		if got := adb.paced(3 * time.Second); got != test.want {
			t.Fatalf("pace %v: got %s, want %s", test.pace, got, test.want)
		}
	}
}
