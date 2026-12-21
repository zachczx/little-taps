package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Subprocess ADB stand-in for runner tests. No real device is accessed.
func TestMain(m *testing.M) {
	if mode := os.Getenv("SCRAPER_TEST_CONFIRMATION"); mode != "" {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if mode == "cancel" {
			timer := time.AfterFunc(100*time.Millisecond, cancel)
			defer timer.Stop()
		}
		err := confirmActivityStart(ctx, 3)
		switch mode {
		case "enter":
			if err != nil {
				os.Exit(2)
			}
		case "eof":
			if !errors.Is(err, io.EOF) {
				os.Exit(2)
			}
		case "cancel":
			if !errors.Is(err, context.Canceled) {
				os.Exit(2)
			}
		default:
			os.Exit(2)
		}
		os.Exit(0)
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
		case "shell rm -f '" + uiDumpPath + "'", "shell uiautomator dump '" + uiDumpPath + "'":
		case "exec-out cat " + uiDumpPath:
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
	valid := defaultScrapeOptions("activity")
	valid.Date = "2025-12-19"
	valid.ADBPath = "missing-adb-for-invalid-input"
	for _, test := range []struct {
		name   string
		change func(*scrapeOptions)
		want   string
	}{
		{"mode", func(o *scrapeOptions) { o.Mode = "other" }, "choose Activity"},
		{"serial", func(o *scrapeOptions) { o.Serial = " " }, "ADB device"},
		{"output", func(o *scrapeOptions) { o.Output = " " }, "output folder"},
		{"zero limit", func(o *scrapeOptions) { o.MaxItems = 0 }, "limit"},
		{"high limit", func(o *scrapeOptions) { o.MaxItems = 10001 }, "limit"},
		{"zero attempts", func(o *scrapeOptions) { o.DownloadAttempts = 0 }, "download attempts"},
		{"high attempts", func(o *scrapeOptions) { o.DownloadAttempts = 11 }, "download attempts"},
		{"negative stall", func(o *scrapeOptions) { o.StallAfter = -time.Second }, "stall alert"},
		{"high stall", func(o *scrapeOptions) { o.StallAfter = 24*time.Hour + time.Second }, "stall alert"},
		{"alert", func(o *scrapeOptions) { o.Alert = "other" }, "invalid --alert"},
		{"date", func(o *scrapeOptions) { o.Date = "2025-02-30" }, "date"},
		{"time", func(o *scrapeOptions) { o.StartTime = "25:00:00" }, "time"},
		{"profile", func(o *scrapeOptions) { o.Mode, o.Profile = "attendance", "other" }, "profile"},
		{"until", func(o *scrapeOptions) { o.Mode, o.Until = "attendance", "2025-02-30" }, "end date"},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := valid
			test.change(&options)
			plan, err := prepareScrape(options)
			if err == nil || !strings.Contains(err.Error(), test.want) || plan != (scrapePlan{}) {
				t.Fatalf("invalid input produced a plan: %+v, %v", plan, err)
			}
		})
	}
}

func TestExecuteScrapeCancelledBeforeToolAccess(t *testing.T) {
	options := defaultScrapeOptions("activity")
	options.Date, options.ADBPath = "2025-12-19", "missing-adb"
	plan, err := prepareScrape(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := executeScrape(ctx, plan, scrapeInteraction{}); !errors.Is(err, context.Canceled) {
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
	t.Setenv(appDataDirEnv, t.TempDir())
	for _, mode := range []scrapeMode{activityMode, attendanceMode} {
		t.Run(string(mode), func(t *testing.T) {
			output := t.TempDir()
			options := defaultScrapeOptions(mode)
			options.Serial, options.ADBPath, options.Output = "test-device", executable, output
			options.Date, options.Until, options.MaxItems = "2025-12-19", "2025-12-19", 1
			options.StallAfter, options.Alert = 0, "off"
			if mode == activityMode {
				if err := os.WriteFile(filepath.Join(output, "2025-12-19_110000_000.png"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := prepareScrape(options)
			if err != nil {
				t.Fatal(err)
			}
			original := plan
			var events []runEvent
			interaction := scrapeInteraction{
				Report: func(event runEvent) { events = append(events, event) },
				ConfirmActivity: func(context.Context, int) error {
					t.Fatal("completed activity must not prompt")
					return nil
				},
			}
			for range 2 {
				if err := executeScrape(context.Background(), plan, interaction); err != nil {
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
			if mode == attendanceMode && events[1].Current != "2025-12-19" {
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
	t.Setenv(appDataDirEnv, dataDir)

	options := defaultScrapeOptions(attendanceMode)
	options.Serial, options.ADBPath, options.Output = "test-device", executable, t.TempDir()
	options.StallAfter, options.Alert = 0, "off"
	plan, err := prepareScrape(options)
	if err != nil {
		t.Fatal(err)
	}
	var events []runEvent
	err = executeScrape(context.Background(), plan, scrapeInteraction{
		Report: func(event runEvent) { events = append(events, event) },
	})
	if err == nil || !strings.Contains(err.Error(), appPackageName) {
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

	var events []runEvent
	err = runDoctor(context.Background(), doctorOptions{
		Serial:  "test-device",
		ADBPath: executable,
		Mode:    attendanceMode,
		Profile: "emulator",
	}, func(event runEvent) { events = append(events, event) })
	if err != nil {
		t.Fatalf("expected healthy doctor run, got %v (%+v)", err, events)
	}

	t.Setenv("SCRAPER_TEST_WM_SIZE", "Physical size: 1080x2400")
	err = runDoctor(context.Background(), doctorOptions{
		Serial:  "test-device",
		ADBPath: executable,
		Mode:    attendanceMode,
		Profile: "emulator",
	}, func(runEvent) {})
	if err == nil || !strings.Contains(err.Error(), "Screen size") {
		t.Fatalf("expected screen size failure from doctor, got %v", err)
	}
}

func TestActivityConfirmationUsesResumeAndStopsBeforeDownload(t *testing.T) {
	output := t.TempDir()
	if err := os.WriteFile(filepath.Join(output, "2025-12-19_110000_000.png"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start, err := parseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	adb := &adbClient{runFn: func(context.Context, ...string) ([]byte, error) {
		t.Fatal("download started before confirmation")
		return nil, nil
	}}
	notify, _ := newNotifier("off")
	confirmed := false
	err = runActivity(context.Background(), adb, output, start, 10, 3, notify, 0, func(_ context.Context, photo int) error {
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

func TestCLIConfirmationProcessExits(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"enter", "eof", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable)
			command.Env = append(os.Environ(), "SCRAPER_TEST_ADB=", "SCRAPER_TEST_CONFIRMATION="+mode)
			switch mode {
			case "enter":
				command.Stdin = strings.NewReader("\n")
			case "eof":
				command.Stdin = strings.NewReader("")
			case "cancel":
				// Keep stdin open and empty: only cancellation/process exit can finish.
				input, err := command.StdinPipe()
				if err != nil {
					t.Fatal(err)
				}
				defer input.Close()
			}
			output, err := command.CombinedOutput()
			if err != nil || ctx.Err() != nil || !strings.Contains(string(output), "photo #3") {
				t.Fatalf("confirmation process did not exit cleanly: %v, %s", err, output)
			}
		})
	}
}

func TestParseScrapeArgs(t *testing.T) {
	options, yes, err := parseScrapeArgs([]string{"activity", "--yes", "--stall-after", "1500ms", "2025-12-19"})
	if err != nil || !yes || options.Date != "2025-12-19" || options.StallAfter != 1500*time.Millisecond {
		t.Fatalf("lost CLI options: %+v, %v, %v", options, yes, err)
	}
	for _, args := range [][]string{{}, {"other"}, {"activity"}, {"activity", "2025-12-19", "extra"}, {"attendance", "extra"}} {
		if _, _, err := parseScrapeArgs(args); err == nil {
			t.Fatalf("accepted invalid command: %v", args)
		}
	}
}

func TestCLIEventStreams(t *testing.T) {
	var stdout, stderr bytes.Buffer
	printCLIEventTo(&stdout, &stderr, runEvent{Kind: "saved", Message: "Saved photo", File: "photos/a.png"})
	printCLIEventTo(&stdout, &stderr, runEvent{Kind: "warning", Message: "Cleanup failed"})
	printCLIEventTo(&stdout, &stderr, runEvent{Kind: "alert", Message: "Stopped"})
	if stdout.String() != "Saved photo: photos/a.png\n" || stderr.String() != "Warning: Cleanup failed\nALERT: Stopped\n" {
		t.Fatalf("events went to wrong streams: stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}
