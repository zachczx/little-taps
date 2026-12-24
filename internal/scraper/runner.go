// Package scraper drives the Small Wonder app over ADB and saves photos.
// The CLI and desktop app both prepare and execute runs through it.
package scraper

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"little-taps/internal/alert"
)

// Mode names a scrape: activity photos, attendance photos or the chat with
// the school.
type Mode string

const (
	ActivityMode        Mode = "activity"
	AttendanceMode      Mode = "attendance"
	MessagesMode        Mode = "messages"
	MaxItems                 = 10000
	MaxDownloadAttempts      = 10
	MaxStallAfter            = 24 * time.Hour
	MaxStallMinutes          = int(MaxStallAfter / time.Minute)
	MinPace                  = 0.5
	MaxPace                  = 3.0
)

// PhotoSource picks which copy of a downloaded photo is saved.
type PhotoSource string

const (
	// OriginalPhotos saves the file the server sent, which the app keeps in
	// its own folder. With jpegtran installed, sideways photos are rotated
	// upright without re-encoding.
	OriginalPhotos PhotoSource = "original"
	// RecompressedPhotos saves the copy the app re-encodes into Pictures,
	// which is already upright.
	RecompressedPhotos PhotoSource = "recompressed"
)

// Options is the interface-independent input to the Go scraper.
// The CLI parses flags into it; the desktop bridge translates its form into it.
type Options struct {
	Mode    Mode
	Serial  string
	ADBPath string
	Output  string
	// Date is the day of an activity run's photos, or the first day a messages
	// run saves.
	Date      string
	StartTime string
	// Until is the date an attendance run, which goes back in time, ends at, or
	// the last day a messages run saves; empty means up to the newest message.
	Until            string
	Profile          string
	MaxItems         int
	DownloadAttempts int
	StallAfter       time.Duration
	// Pace scales the waits for the app to settle after a tap or swipe and
	// the timeouts for a photo to appear: above 1 is slower, below 1 faster.
	Pace        float64
	PhotoSource PhotoSource
	Alert       string
	// AlertPhoto shows one of the run's new photos in the toast that says it
	// finished. It is off by default, since others may see the screen.
	AlertPhoto bool
	// SkipWeekends moves an attendance run from Monday straight to Friday
	// without reading Saturday and Sunday.
	SkipWeekends bool
	// SkipHolidays moves an attendance run past Singapore public holidays
	// without reading them.
	SkipHolidays bool
	// Continue moves an attendance run back to the earliest date already
	// saved before reading any, instead of reading from the app's date.
	Continue bool
	// MonthFolders saves each photo in a subfolder of Output named for its
	// month, 01 to 12. Output is then usually a year folder.
	MonthFolders bool
	// Feed (beta) makes an activity run walk the Activities feed and save
	// every post dated in Month, YYYY-MM, instead of saving from an open
	// photo. If the feed already shows a day of Month, the run starts from
	// the newest day on screen. Date and StartTime are not used then.
	Feed  bool
	Month string
	// FeedUntil, YYYY-MM, makes a feed run go on past Month to older months,
	// up to and including this one. Empty means only Month.
	FeedUntil string
	// FeedFrom, YYYY-MM-DD in those months, resumes a feed run at that day,
	// wherever the feed is: the run saves it and older days, and does not
	// read newer ones. Empty means all days.
	FeedFrom string
	// FeedCheck makes a feed run save nothing: it reads how many photos the
	// months' posts have and compares each day with the photos in Output.
	FeedCheck bool
	// FeedPosts makes a feed run save only the posts, each as a screenshot: it opens no
	// post, and leaves the photos in Output as they are.
	FeedPosts bool
	// ChatPictures makes a messages run save each day as pictures of the chat too,
	// beside its text file.
	ChatPictures bool
}

// toastPhoto is the photo event saved, if the finished toast may show it.
func (o Options) toastPhoto(event Event) string {
	if !o.AlertPhoto || event.Kind != "saved" || !isPhotoExt(filepath.Ext(event.File)) {
		return ""
	}
	return event.File
}

// Plan is a validated run returned by Prepare.
type Plan struct {
	options Options
	start   time.Time
	until   time.Time
	profile attendanceCoordinates
}

// Interaction is how a run reports events and asks the user to confirm.
type Interaction struct {
	// Report may be called concurrently by the scraper and its stall monitor.
	Report          func(Event)
	ConfirmActivity func(context.Context, int) error
	// ConfirmExifTool asks whether ExifTool may write capture dates into saved
	// photos the scraper could not date. Nil means do not ask.
	ConfirmExifTool func(ctx context.Context, count int) (bool, error)
	// ConfirmMissingPhoto asks whether an attendance photo that did not
	// download is missing in the app too. Nil means do not ask: the photo is
	// noted as missing after the configured download attempts.
	ConfirmMissingPhoto func(ctx context.Context, photo MissingPhoto) (MissingPhotoAnswer, error)
	WaitForAlerts       bool
}

// DefaultOptions returns the defaults shared by the CLI and desktop app.
func DefaultOptions(mode Mode) Options {
	options := Options{
		Mode: mode, Serial: "emulator-5554", StartTime: "11:00:00", Profile: "emulator",
		DownloadAttempts: 3, StallAfter: time.Minute, Pace: 1, PhotoSource: OriginalPhotos, Alert: "toast",
	}
	switch mode {
	case ActivityMode:
		options.Output, options.MaxItems = "downloaded_messages", 500
	case AttendanceMode:
		options.Output, options.MaxItems = "downloaded_photos", 100
		options.SkipWeekends = true
		options.SkipHolidays = true
	case MessagesMode:
		options.Output, options.MaxItems = "downloaded_chat", 500
		options.ChatPictures = true
	}
	return options
}

// Prepare owns validation for both interfaces, before any tool or device access.
func Prepare(options Options) (Plan, error) {
	options.Serial = strings.TrimSpace(options.Serial)
	options.ADBPath = strings.TrimSpace(options.ADBPath)
	options.Output = strings.TrimSpace(options.Output)
	plan := Plan{options: options}
	switch options.Mode {
	case ActivityMode, AttendanceMode, MessagesMode:
	default:
		return Plan{}, errors.New("choose Activity, Attendance or Messages")
	}
	if options.Serial == "" {
		return Plan{}, errors.New("choose an ADB device")
	}
	if options.Output == "" {
		return Plan{}, errors.New("choose an output folder")
	}
	if options.MaxItems < 1 || options.MaxItems > MaxItems {
		return Plan{}, fmt.Errorf("limit must be between 1 and %d", MaxItems)
	}
	if options.DownloadAttempts < 1 || options.DownloadAttempts > MaxDownloadAttempts {
		return Plan{}, fmt.Errorf("download attempts must be between 1 and %d", MaxDownloadAttempts)
	}
	if options.StallAfter < 0 || options.StallAfter > MaxStallAfter {
		return Plan{}, fmt.Errorf("stall alert must be between 0 and %s", MaxStallAfter)
	}
	if !(options.Pace >= MinPace && options.Pace <= MaxPace) {
		return Plan{}, fmt.Errorf("pace must be between %g and %g", MinPace, MaxPace)
	}
	switch options.PhotoSource {
	case OriginalPhotos, RecompressedPhotos:
	default:
		return Plan{}, fmt.Errorf("photo source must be %s or %s", OriginalPhotos, RecompressedPhotos)
	}
	if err := alert.ValidateMode(options.Alert); err != nil {
		return Plan{}, err
	}
	switch options.Mode {
	case ActivityMode:
		if options.FeedCheck && !options.Feed {
			return Plan{}, errors.New("checking saved photos needs a feed run")
		}
		if options.FeedPosts && !options.Feed {
			return Plan{}, errors.New("saving only posts needs a feed run")
		}
		if options.FeedPosts && options.FeedCheck {
			return Plan{}, errors.New("a feed run either checks saved photos or saves only posts, not both")
		}
		if options.Feed {
			first, last, err := feedRange(options.Month, options.FeedUntil, options.FeedFrom)
			if err != nil {
				return Plan{}, err
			}
			for _, day := range []time.Time{last, first} {
				if err := plan.layout().outsideYear(day); err != nil {
					return Plan{}, err
				}
			}
			break
		}
		start, err := ParseActivityStart(options.Date, options.StartTime)
		if err != nil {
			return Plan{}, err
		}
		plan.start = start
		if err := plan.layout().outsideYear(start); err != nil {
			return Plan{}, err
		}
	case AttendanceMode:
		profile, err := attendanceProfile(options.Profile)
		if err != nil {
			return Plan{}, err
		}
		plan.profile = profile
		if options.Until != "" {
			until, err := parseAttendanceUntil(options.Until)
			if err != nil {
				return Plan{}, err
			}
			plan.until = until
		}
	case MessagesMode:
		first, last, err := messagesRange(options.Date, options.Until)
		if err != nil {
			return Plan{}, err
		}
		for _, day := range []time.Time{first, last} {
			if day.IsZero() {
				continue
			}
			if err := plan.layout().outsideYear(day); err != nil {
				return Plan{}, err
			}
		}
	}
	return plan, nil
}

func (p Plan) layout() saveLayout {
	return saveLayout{root: p.options.Output, months: p.options.MonthFolders}
}

// Execute consumes a plan returned by Prepare and owns per-run resources.
func Execute(ctx context.Context, plan Plan, interaction Interaction) (runErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	notify, err := alert.New(plan.options.Alert)
	if err != nil {
		return err
	}
	if interaction.WaitForAlerts {
		defer notify.Wait()
	}
	recorder, recorderErr := newRunRecorder(plan.options.Mode)
	defer recorder.Close()

	report := func(event Event) {
		recorder.Record(event)
		// The notifier reports its own alerts through here while it is locked.
		if photo := plan.options.toastPhoto(event); photo != "" {
			notify.SetPhoto(photo)
		}
		if interaction.Report != nil {
			interaction.Report(event)
		}
	}

	var adb *adbClient
	defer func() {
		if runErr != nil && ctx.Err() == nil {
			recorder.RecordError(runErr)
			if diagDir, diagErr := recorder.SaveDiagnostics(adb, plan.options.Mode, runErr); diagErr == nil && diagDir != "" {
				report(Event{
					Kind:           "warning",
					Message:        "Saved failure diagnostics",
					File:           diagDir,
					DiagnosticsDir: diagDir,
				})
			}
		}
	}()

	report(Event{Kind: "progress", Message: "Checking ADB", LogFile: recorder.LogPath()})
	if recorderErr != nil {
		report(Event{Kind: "warning", Message: "Could not create a run log file: " + recorderErr.Error()})
	}
	notify.SetReport(func(message string) {
		report(Event{Kind: "alert", Message: message})
	})
	if plan.options.Feed && plan.options.FeedCheck {
		if err := checkFolder(plan.options.Output); err != nil {
			return err
		}
	}
	release, err := acquireRunLocks(plan.options.Output, plan.options.Serial)
	if err != nil {
		return err
	}
	defer release()
	if removed, err := removeStagedDownloads(plan.options.Output); err != nil {
		report(Event{Kind: "warning", Message: "Could not remove partial downloads from an earlier run: " + err.Error()})
	} else if removed > 0 {
		report(Event{Kind: "warning", Message: fmt.Sprintf("Removed %d partial download(s) from an earlier run", removed)})
	}
	executable, err := ResolveADB(plan.options.ADBPath)
	if err != nil {
		return err
	}
	undated := &undatedPhotos{}
	defer func() {
		runErr = errors.Join(runErr, offerExifTool(ctx, undated, plan.options.Output, notify, interaction, report))
	}()
	adb = newADB(plan.options.Serial, executable)
	adb.report = report
	adb.trace = recorder.Trace
	adb.pace = plan.options.Pace
	adb.photoSource = plan.options.PhotoSource
	if err := adb.checkDevice(ctx); err != nil {
		return err
	}
	switch plan.options.Mode {
	case ActivityMode:
		if plan.options.Feed {
			return runActivityFeed(ctx, adb, undated, plan.layout(), plan.options.Month, plan.options.FeedUntil, plan.options.FeedFrom, plan.options.FeedCheck, plan.options.FeedPosts, plan.options.MaxItems,
				plan.options.DownloadAttempts, notify, plan.options.StallAfter)
		}
		return runActivity(ctx, adb, undated, plan.layout(), plan.start, plan.options.MaxItems,
			plan.options.DownloadAttempts, notify, plan.options.StallAfter, interaction.ConfirmActivity)
	case AttendanceMode:
		hooks := attendanceHooks{skipWeekends: plan.options.SkipWeekends, skipHolidays: plan.options.SkipHolidays, confirmMissing: interaction.ConfirmMissingPhoto, notify: notify}
		if plan.options.Continue {
			earliest, found, err := earliestSaved(plan.options.Output)
			if err != nil {
				return err
			}
			if found {
				hooks.continueFrom = earliest
			} else {
				report(Event{Kind: "progress", Message: "Nothing saved yet, so starting from the app's date"})
			}
		}
		return runAttendance(ctx, adb, undated, plan.profile, plan.layout(), plan.options.MaxItems,
			plan.options.DownloadAttempts, plan.until, notify, plan.options.StallAfter, hooks)
	case MessagesMode:
		return runMessages(ctx, adb, undated, plan.layout(), plan.options.Date, plan.options.Until, plan.options.MaxItems,
			plan.options.DownloadAttempts, plan.options.ChatPictures, notify, plan.options.StallAfter)
	default:
		return fmt.Errorf("unsupported scrape mode %q", plan.options.Mode)
	}
}

// offerExifTool alerts about saved photos the scraper could not date, whose capture
// dates are only in their file times, and, with the user's permission, writes
// the dates with ExifTool.
func offerExifTool(ctx context.Context, undated *undatedPhotos, output string, notify *alert.Notifier, interaction Interaction, report func(Event)) error {
	count := len(undated.photos)
	if count == 0 {
		return nil
	}
	notify.Alert(fmt.Sprintf("Could not write capture dates into %d saved photo(s), such as GIFs. Only their file times were set.", count))
	later := "ExifTool can write their capture dates later: run retime on " + output
	switch {
	case !exifToolAvailable():
		report(Event{Kind: "warning", Message: "Install ExifTool and run retime on the folder to write capture dates into the photos without one", File: output})
		return nil
	case interaction.ConfirmExifTool == nil || ctx.Err() != nil:
		report(Event{Kind: "warning", Message: later})
		return nil
	}
	allowed, err := interaction.ConfirmExifTool(ctx, count)
	if err != nil || !allowed {
		report(Event{Kind: "warning", Message: later})
		return nil
	}
	var failures []error
	for _, photo := range undated.photos {
		if err := exifToolWrite(ctx, photo.file, photo.stamp); err != nil {
			failures = append(failures, err)
			continue
		}
		report(Event{Kind: "progress", Message: "Wrote capture date with ExifTool", File: photo.file})
	}
	return errors.Join(failures...)
}
