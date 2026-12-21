package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type scrapeMode string

const (
	activityMode        scrapeMode = "activity"
	attendanceMode      scrapeMode = "attendance"
	maxScrapeItems                 = 10000
	maxDownloadAttempts            = 10
	maxStallAfter                  = 24 * time.Hour
	maxStallMinutes                = int(maxStallAfter / time.Minute)
)

// scrapeOptions is the interface-independent input to the Go scraper.
// The CLI parses flags into it; the desktop bridge translates its form into it.
type scrapeOptions struct {
	Mode             scrapeMode
	Serial           string
	ADBPath          string
	Output           string
	Date             string
	StartTime        string
	Until            string
	Profile          string
	MaxItems         int
	DownloadAttempts int
	StallAfter       time.Duration
	Alert            string
}

type scrapePlan struct {
	options scrapeOptions
	start   time.Time
	until   time.Time
	profile attendanceCoordinates
}

type scrapeInteraction struct {
	// Report may be called concurrently by the scraper and its stall monitor.
	Report          func(runEvent)
	ConfirmActivity func(context.Context, int) error
	WaitForAlerts   bool
}

func defaultScrapeOptions(mode scrapeMode) scrapeOptions {
	options := scrapeOptions{
		Mode: mode, Serial: "emulator-5554", StartTime: "11:00:00", Profile: "emulator",
		DownloadAttempts: 3, StallAfter: time.Minute, Alert: "toast",
	}
	switch mode {
	case activityMode:
		options.Output, options.MaxItems = "downloaded_messages", 500
	case attendanceMode:
		options.Output, options.MaxItems = "downloaded_photos", 100
	}
	return options
}

// prepareScrape owns validation for both interfaces, before any tool or device access.
func prepareScrape(options scrapeOptions) (scrapePlan, error) {
	options.Serial = strings.TrimSpace(options.Serial)
	options.ADBPath = strings.TrimSpace(options.ADBPath)
	options.Output = strings.TrimSpace(options.Output)
	plan := scrapePlan{options: options}
	switch options.Mode {
	case activityMode, attendanceMode:
	default:
		return scrapePlan{}, errors.New("choose Activity or Attendance")
	}
	if options.Serial == "" {
		return scrapePlan{}, errors.New("choose an ADB device")
	}
	if options.Output == "" {
		return scrapePlan{}, errors.New("choose an output folder")
	}
	if options.MaxItems < 1 || options.MaxItems > maxScrapeItems {
		return scrapePlan{}, fmt.Errorf("limit must be between 1 and %d", maxScrapeItems)
	}
	if options.DownloadAttempts < 1 || options.DownloadAttempts > maxDownloadAttempts {
		return scrapePlan{}, fmt.Errorf("download attempts must be between 1 and %d", maxDownloadAttempts)
	}
	if options.StallAfter < 0 || options.StallAfter > maxStallAfter {
		return scrapePlan{}, fmt.Errorf("stall alert must be between 0 and %s", maxStallAfter)
	}
	if err := validateAlertMode(options.Alert); err != nil {
		return scrapePlan{}, err
	}
	switch options.Mode {
	case activityMode:
		start, err := parseActivityStart(options.Date, options.StartTime)
		if err != nil {
			return scrapePlan{}, err
		}
		plan.start = start
	case attendanceMode:
		profile, err := attendanceProfile(options.Profile)
		if err != nil {
			return scrapePlan{}, err
		}
		plan.profile = profile
		if options.Until != "" {
			until, err := parseAttendanceUntil(options.Until)
			if err != nil {
				return scrapePlan{}, err
			}
			plan.until = until
		}
	}
	return plan, nil
}

// executeScrape consumes a plan returned by prepareScrape and owns per-run resources.
func executeScrape(ctx context.Context, plan scrapePlan, interaction scrapeInteraction) (runErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	notify, err := newNotifier(plan.options.Alert)
	if err != nil {
		return err
	}
	if interaction.WaitForAlerts {
		defer notify.Wait()
	}
	recorder, recorderErr := newRunRecorder(plan.options.Mode)
	defer recorder.Close()

	report := func(event runEvent) {
		recorder.Record(event)
		if interaction.Report != nil {
			interaction.Report(event)
		}
	}

	var adb *adbClient
	defer func() {
		if runErr != nil && ctx.Err() == nil {
			recorder.RecordError(runErr)
			if diagDir, diagErr := recorder.SaveDiagnostics(adb, plan.options.Mode, runErr); diagErr == nil && diagDir != "" {
				report(runEvent{
					Kind:           "warning",
					Message:        "Saved failure diagnostics",
					File:           diagDir,
					DiagnosticsDir: diagDir,
				})
			}
		}
	}()

	report(runEvent{Kind: "progress", Message: "Checking ADB and ExifTool", LogFile: recorder.LogPath()})
	if recorderErr != nil {
		report(runEvent{Kind: "warning", Message: "Could not create a run log file: " + recorderErr.Error()})
	}
	notify.report = func(message string) {
		report(runEvent{Kind: "alert", Message: message})
	}
	release, err := acquireRunLocks(plan.options.Output, plan.options.Serial)
	if err != nil {
		return err
	}
	defer release()
	if removed, err := removeStagedDownloads(plan.options.Output); err != nil {
		report(runEvent{Kind: "warning", Message: "Could not remove partial downloads from an earlier run: " + err.Error()})
	} else if removed > 0 {
		report(runEvent{Kind: "warning", Message: fmt.Sprintf("Removed %d partial download(s) from an earlier run", removed)})
	}
	executable, err := resolveADB(plan.options.ADBPath)
	if err != nil {
		return err
	}
	if err := requireTools("exiftool"); err != nil {
		return err
	}
	meta := newExifTool()
	defer meta.Close()
	adb = newADB(plan.options.Serial, executable)
	adb.report = report
	if err := adb.checkDevice(ctx); err != nil {
		return err
	}
	switch plan.options.Mode {
	case activityMode:
		return runActivity(ctx, adb, meta, plan.options.Output, plan.start, plan.options.MaxItems,
			plan.options.DownloadAttempts, notify, plan.options.StallAfter, interaction.ConfirmActivity)
	case attendanceMode:
		return runAttendance(ctx, adb, meta, plan.profile, plan.options.Output, plan.options.MaxItems,
			plan.options.DownloadAttempts, plan.until, notify, plan.options.StallAfter)
	default:
		return fmt.Errorf("unsupported scrape mode %q", plan.options.Mode)
	}
}
