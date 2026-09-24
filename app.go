//go:build desktop

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type scrapeRequest struct {
	Mode             string `json:"mode"`
	Serial           string `json:"serial"`
	ADBPath          string `json:"adbPath"`
	Output           string `json:"output"`
	Date             string `json:"date"`
	StartTime        string `json:"startTime"`
	Until            string `json:"until"`
	Profile          string `json:"profile"`
	MaxItems         int    `json:"maxItems"`
	DownloadAttempts int    `json:"downloadAttempts"`
	StallMinutes     int    `json:"stallMinutes"`
	Alert            string `json:"alert"`
}

type uiDefaults struct {
	ActivityOutput   string `json:"activityOutput"`
	AttendanceOutput string `json:"attendanceOutput"`
}

type deviceInfo struct {
	Serial string `json:"serial"`
	State  string `json:"state"`
}

type App struct {
	ctx     context.Context
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
	runID   int
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	cancel, done := a.cancel, a.done
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (a *App) GetDefaults() uiDefaults {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	base := filepath.Join(home, "Pictures", "Small Wonder Scraper")
	return uiDefaults{
		ActivityOutput:   filepath.Join(base, "Activity"),
		AttendanceOutput: filepath.Join(base, "Attendance"),
	}
}

func (a *App) ListDevices(adbPath string) ([]deviceInfo, error) {
	executable, err := resolveADB(strings.TrimSpace(adbPath))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, executable, "devices").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("adb devices: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return parseDevices(string(output)), nil
}

func parseDevices(output string) []deviceInfo {
	devices := []deviceInfo{}
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] != "List" && fields[0] != "*" {
			devices = append(devices, deviceInfo{Serial: fields[0], State: fields[1]})
		}
	}
	return devices
}

func (a *App) Start(request scrapeRequest) (int, error) {
	if err := validateScrapeRequest(request); err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return 0, errors.New("a scrape is already running")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.runID++
	id := a.runID
	a.cancel = cancel
	a.done = make(chan struct{})
	a.running = true
	go a.run(ctx, id, request, a.done)
	return id, nil
}

func validateScrapeRequest(r scrapeRequest) error {
	if r.Mode != "activity" && r.Mode != "attendance" {
		return errors.New("choose Activity or Attendance")
	}
	if strings.TrimSpace(r.Serial) == "" {
		return errors.New("choose an ADB device")
	}
	if strings.TrimSpace(r.Output) == "" {
		return errors.New("choose an output folder")
	}
	if r.MaxItems < 1 || r.MaxItems > 10000 {
		return errors.New("limit must be between 1 and 10000")
	}
	if r.DownloadAttempts < 1 || r.DownloadAttempts > 10 {
		return errors.New("download attempts must be between 1 and 10")
	}
	if r.StallMinutes < 0 || r.StallMinutes > 1440 {
		return errors.New("stall alert must be between 0 and 1440 minutes")
	}
	if _, err := newNotifier(r.Alert); err != nil {
		return err
	}
	if r.Mode == "activity" {
		if _, err := parseActivityStart(r.Date, r.StartTime); err != nil {
			return err
		}
	} else {
		if _, err := attendanceProfile(r.Profile); err != nil {
			return err
		}
		if r.Until != "" {
			if _, err := time.Parse("2006-01-02", r.Until); err != nil {
				return fmt.Errorf("end date must be YYYY-MM-DD: %w", err)
			}
		}
	}
	return nil
}

func (a *App) Stop() bool {
	a.mu.Lock()
	cancel := a.cancel
	running := a.running
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return running
}

func (a *App) TestAlert(mode string) error {
	notify, err := newNotifier(mode)
	if err != nil {
		return err
	}
	notify.report = func(message string) { a.emit(runEvent{Kind: "alert", Message: message}) }
	notify.Alert("This is a test alert from Small Wonder Scraper.")
	return nil
}

func (a *App) ChooseOutputFolder(current string) (string, error) {
	directory := strings.TrimSpace(current)
	for directory != "" {
		if info, err := os.Stat(directory); err == nil && info.IsDir() {
			break
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			directory = ""
			break
		}
		directory = parent
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		DefaultDirectory: directory,
		Title:            "Choose a photo folder",
	})
}

func (a *App) emit(event runEvent) {
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "scrape:event", event)
	}
}

func (a *App) run(ctx context.Context, id int, request scrapeRequest, done chan struct{}) {
	defer close(done)
	defer func() {
		a.mu.Lock()
		a.running = false
		a.cancel = nil
		a.done = nil
		a.mu.Unlock()
	}()
	report := func(event runEvent) {
		event.RunID = id
		a.emit(event)
	}
	report(runEvent{Kind: "progress", Message: "Checking ADB and ExifTool"})
	err := executeScrape(ctx, request, report)
	switch {
	case ctx.Err() != nil:
		report(runEvent{Kind: "stopped", Message: "Stopped by you"})
	case err != nil:
		report(runEvent{Kind: "error", Message: err.Error()})
	default:
		report(runEvent{Kind: "finished", Message: "Run completed"})
	}
}

func executeScrape(ctx context.Context, request scrapeRequest, report func(runEvent)) error {
	executable, err := resolveADB(strings.TrimSpace(request.ADBPath))
	if err != nil {
		return err
	}
	if err := requireTools("exiftool"); err != nil {
		return err
	}
	adb := newADB(strings.TrimSpace(request.Serial), executable)
	adb.report = report
	if err := adb.checkDevice(ctx); err != nil {
		return err
	}
	notify, _ := newNotifier(request.Alert) // Already checked before the run starts.
	notify.report = func(message string) { report(runEvent{Kind: "alert", Message: message}) }
	stall := time.Duration(request.StallMinutes) * time.Minute
	if request.Mode == "activity" {
		start, err := parseActivityStart(request.Date, request.StartTime)
		if err != nil {
			return err
		}
		return runActivity(ctx, adb, request.Output, start, request.MaxItems, request.DownloadAttempts, notify, stall, false)
	}
	profile, err := attendanceProfile(request.Profile)
	if err != nil {
		return err
	}
	var until time.Time
	if request.Until != "" {
		until, err = time.Parse("2006-01-02", request.Until)
		if err != nil {
			return err
		}
	}
	return runAttendance(ctx, adb, profile, request.Output, request.MaxItems, request.DownloadAttempts, until, notify, stall)
}
