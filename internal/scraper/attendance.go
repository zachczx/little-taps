package scraper

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"little-taps/internal/alert"
)

const (
	appPackageName = "com.taidii.diibear.busybees"
	gridDateID     = "com.taidii.diibear.busybees:id/tv_Date"
	dropOffID      = "com.taidii.diibear.busybees:id/tv_drop_off_time"
	pickUpID       = "com.taidii.diibear.busybees:id/tv_pick_up_time"
	prevDateID     = "com.taidii.diibear.busybees:id/iv_left"
	dropOffPhotoID = "com.taidii.diibear.busybees:id/iv_drop_off_by"
	pickUpPhotoID  = "com.taidii.diibear.busybees:id/iv_pick_up_by"
	anrWaitID      = "android:id/aerr_wait"
	anrCloseID     = "android:id/aerr_close"
)

// errANRDialog marks failures caused by Android's "isn't responding" dialog.
// Callers check it with errors.Is instead of matching message text.
var errANRDialog = errors.New("Small Wonder app 'isn't responding' dialog")

type coordinate struct{ x, y int }

// attendanceCoordinates are fallback taps for a profile. The sign-in photo is
// on the left of the grid and the sign-out photo on the right.
type attendanceCoordinates struct {
	signIn, signOut, download, previous coordinate
	screen                              screenDimensions
}

func attendanceProfile(name string) (attendanceCoordinates, error) {
	switch name {
	case "emulator":
		return attendanceCoordinates{
			signIn: coordinate{353, 1264}, signOut: coordinate{1011, 1234},
			download: coordinate{1257, 2798}, previous: coordinate{103, 526},
			screen: screenDimensions{width: 1344, height: 2992},
		}, nil
	case "pixel8pro", "pixel8":
		return attendanceCoordinates{
			signIn: coordinate{353, 1080}, signOut: coordinate{998, 1122},
			download: coordinate{1224, 2834}, previous: coordinate{128, 465},
			screen: screenDimensions{width: 1344, height: 2992},
		}, nil
	default:
		return attendanceCoordinates{}, fmt.Errorf("unknown attendance profile %q", name)
	}
}

type uiNode struct {
	Class      string   `xml:"class,attr"`
	Desc       string   `xml:"content-desc,attr"`
	ResourceID string   `xml:"resource-id,attr"`
	Text       string   `xml:"text,attr"`
	Bounds     string   `xml:"bounds,attr"`
	Children   []uiNode `xml:"node"`
}

type uiHierarchy struct {
	Nodes []uiNode `xml:"node"`
}

type gridDetails struct {
	// signIn and signOut are the times shown in the grid; the app calls them
	// drop-off and pick-up.
	date, signIn, signOut string
	visible               bool
	hasSignInPhoto        bool
	signInPhoto           coordinate
	hasSignOutPhoto       bool
	signOutPhoto          coordinate
	hasPrevious           bool
	previous              coordinate
	anrVisible            bool
	hasANRWait            bool
	anrWait               coordinate
}

func parseBoundsCenter(bounds string) (coordinate, bool) {
	var x1, y1, x2, y2 int
	if _, err := fmt.Sscanf(strings.TrimSpace(bounds), "[%d,%d][%d,%d]", &x1, &y1, &x2, &y2); err != nil {
		return coordinate{}, false
	}
	if x2 <= x1 || y2 <= y1 {
		return coordinate{}, false
	}
	return coordinate{x: (x1 + x2) / 2, y: (y1 + y2) / 2}, true
}

func parseGrid(data []byte) (gridDetails, error) {
	var root uiHierarchy
	if err := xml.Unmarshal(data, &root); err != nil {
		return gridDetails{}, fmt.Errorf("parse Android UI XML: %w", err)
	}
	var details gridDetails
	var visit func(uiNode)
	visit = func(node uiNode) {
		switch node.ResourceID {
		case gridDateID:
			details.visible = true
			details.date = node.Text
		case dropOffID:
			details.signIn = node.Text
		case pickUpID:
			details.signOut = node.Text
		case dropOffPhotoID:
			if center, ok := parseBoundsCenter(node.Bounds); ok {
				details.signInPhoto, details.hasSignInPhoto = center, true
			}
		case pickUpPhotoID:
			if center, ok := parseBoundsCenter(node.Bounds); ok {
				details.signOutPhoto, details.hasSignOutPhoto = center, true
			}
		case prevDateID:
			if center, ok := parseBoundsCenter(node.Bounds); ok {
				details.previous, details.hasPrevious = center, true
			}
		case anrWaitID:
			details.anrVisible = true
			if center, ok := parseBoundsCenter(node.Bounds); ok {
				details.anrWait, details.hasANRWait = center, true
			}
		case anrCloseID:
			details.anrVisible = true
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, node := range root.Nodes {
		visit(node)
	}
	return details, nil
}

func readGrid(ctx context.Context, adb *adbClient) (gridDetails, error) {
	for attempt := 0; attempt < 3; attempt++ {
		data, err := adb.dumpUI(ctx)
		if err != nil {
			return gridDetails{}, err
		}
		details, err := parseGrid(data)
		if err != nil {
			return gridDetails{}, err
		}
		if !details.anrVisible {
			return details, nil
		}
		if !details.hasANRWait {
			// A dialog with Close but no Wait is usually Android's "keeps
			// stopping" message after a crash.
			return gridDetails{}, fmt.Errorf("%w is blocking the screen without a Wait button, so Small Wonder may have crashed; close the dialog, reopen the app at the attendance page and start again", errANRDialog)
		}
		if attempt == 2 {
			return gridDetails{}, fmt.Errorf("%w persisted after tapping Wait; check the emulator", errANRDialog)
		}
		adb.emit(Event{Kind: "warning", Message: "Android showed 'isn't responding' dialog; tapping Wait"})
		if err := adb.tap(ctx, details.anrWait); err != nil {
			return gridDetails{}, err
		}
		if err := adb.settle(ctx, 1500*time.Millisecond); err != nil {
			return gridDetails{}, err
		}
	}
	return gridDetails{}, fmt.Errorf("%w persisted; check the emulator", errANRDialog)
}

// ensureGrid waits for the attendance grid. It presses Back only after a
// successful screen read shows another screen, so a failed read on the grid
// never navigates away from it. It does not tap a close button: the recorded
// close points did not return to the grid, while Back is independent of the
// app's layout.
func ensureGrid(ctx context.Context, adb *adbClient) error {
	var readErr error
	otherScreen := false
	for attempt := 0; attempt < 3; attempt++ {
		details, err := readGrid(ctx, adb)
		switch {
		case errors.Is(err, errANRDialog):
			return err
		case err != nil:
			readErr = err
		case details.visible:
			return nil
		default:
			otherScreen = true
		}
		if err := adb.settle(ctx, time.Second); err != nil {
			return err
		}
	}
	if !otherScreen {
		return fmt.Errorf("could not read the screen to find the attendance grid: %w", readErr)
	}
	if err := adb.back(ctx); err != nil {
		return err
	}
	if err := adb.settle(ctx, 1500*time.Millisecond); err != nil {
		return err
	}
	if details, err := readGrid(ctx, adb); err == nil && details.visible {
		return nil
	} else if errors.Is(err, errANRDialog) {
		return err
	}
	return errors.New("could not return to attendance grid; check the app screen")
}

// MissingPhoto is an attendance photo whose time the app shows but which did
// not download.
type MissingPhoto struct {
	Date       string `json:"date"` // YYYY-MM-DD
	Side       string `json:"side"` // sign-in or sign-out
	Time       string `json:"time"` // HH:MM, as the app shows it
	Screenshot string `json:"screenshot,omitempty"`
}

// MissingPhotoAnswer is the user's reply about a MissingPhoto.
type MissingPhotoAnswer string

const (
	// PhotoMissingInApp means the app has no photo either: note it and continue.
	PhotoMissingInApp MissingPhotoAnswer = "missing"
	// RetryMissingPhoto tries the download once more.
	RetryMissingPhoto MissingPhotoAnswer = "retry"
	// StopOnMissingPhoto ends the run, for a photo the app shows that would not download.
	StopOnMissingPhoto MissingPhotoAnswer = "stop"
)

// attendanceHooks carries the optional parts of an attendance run.
type attendanceHooks struct {
	// skipWeekends taps Previous from Monday straight to Friday.
	skipWeekends bool
	// skipHolidays taps Previous past Singapore public holidays.
	skipHolidays bool
	// confirmMissing asks the user about a photo that did not download; nil
	// notes it after the configured attempts without asking.
	confirmMissing func(context.Context, MissingPhoto) (MissingPhotoAnswer, error)
	// notify gets the user's attention before confirmMissing waits.
	notify *alert.Notifier
	// continueFrom, when set, moves the app back to this date before
	// reading any, so a run carries on from the earliest date saved.
	continueFrom time.Time
}

func runAttendance(ctx context.Context, adb *adbClient, undated *undatedPhotos, coords attendanceCoordinates, layout saveLayout, maxPages, downloadAttempts int, until time.Time, notify *alert.Notifier, stallAfter time.Duration, hooks attendanceHooks) (runErr error) {
	monitor := newProgressMonitor(ctx, stallAfter, notify.Alert, notify.Finish)
	defer monitor.Close()
	defer func() { monitor.Ended(ctx, "Attendance", runErr) }()
	if err := os.MkdirAll(layout.root, 0o700); err != nil {
		return err
	}
	if err := runPreflight(ctx, adb, AttendanceMode, coords); err != nil {
		return err
	}
	if err := ensureGrid(ctx, adb); err != nil {
		return err
	}
	var previousDate string
	var next *gridDetails
	if !hooks.continueFrom.IsZero() {
		var err error
		if next, err = jumpBackTo(ctx, adb, coords, hooks.continueFrom, monitor.Progress); err != nil {
			return err
		}
	}
	warnedYears := map[int]bool{}
	var first time.Time
	for page := 0; page < maxPages; page++ {
		var details gridDetails
		if next != nil {
			// waitForNextDate has just read this page; reuse it instead of dumping again.
			details, next = *next, nil
		} else {
			var err error
			if details, err = readGrid(ctx, adb); err != nil {
				return err
			}
		}
		if !details.visible {
			return errors.New("attendance grid disappeared")
		}
		date, err := parseAttendanceDate(details.date)
		if err != nil {
			return err
		}
		dateKey := date.Format("2006-01-02")
		if dateKey == previousDate {
			return fmt.Errorf("attendance date stayed at %s after Previous; stopped to avoid repeating it", dateKey)
		}
		// A run that starts outside what it was asked for would save nothing and
		// still end as finished. The app is left on an old date after every run
		// that walks back, so say so instead.
		if page == 0 && hooks.continueFrom.IsZero() {
			if !until.IsZero() && date.Before(until) {
				return fmt.Errorf("the app is open on %s, before the requested end date %s; go to the newest day in the app, then run again", dateKey, until.Format("2006-01-02"))
			}
			if yearErr := layout.outsideYear(date); yearErr != nil {
				return yearErr
			}
		}
		if !until.IsZero() && date.Before(until) {
			adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Reached %s, before requested end date %s", dateKey, until.Format("2006-01-02")), Current: dateKey})
			monitor.FinishAlert("Attendance reached the requested end date.")
			return nil
		}
		// A run walks back in time, so a date outside a year folder ends it.
		if yearErr := layout.outsideYear(date); yearErr != nil {
			adb.emit(Event{Kind: "progress", Message: "Reached " + yearErr.Error(), Current: dateKey})
			monitor.FinishAlert("Attendance reached the start of the year folder.")
			return nil
		}
		signInPoint := coords.signIn
		if details.hasSignInPhoto {
			signInPoint = details.signInPhoto
		}
		signOutPoint := coords.signOut
		if details.hasSignOutPhoto {
			signOutPoint = details.signOutPhoto
		}
		previousPoint := coords.previous
		if details.hasPrevious {
			previousPoint = details.previous
		}
		if first.IsZero() {
			first = date
		}
		pageEvent := Event{Kind: "progress", Message: fmt.Sprintf("Attendance %s: sign-in %q, sign-out %q", dateKey, details.signIn, details.signOut), Current: dateKey, Page: page + 1}
		pageEvent.DaysDone, pageEvent.DaysTotal = attendanceProgress(first, date, attendanceEnd(until, layout, date.Location()))
		adb.emit(pageEvent)
		for _, photo := range []struct {
			side  attendanceSide
			clock string
			point coordinate
		}{{signInSide, details.signIn, signInPoint}, {signOutSide, details.signOut, signOutPoint}} {
			stamp, present, err := attendanceTimestamp(date, photo.clock)
			if err != nil {
				return err
			}
			if !present {
				continue
			}
			if err := downloadAttendancePhoto(ctx, adb, undated, coords, layout, date, photo.side, photo.point, stamp, downloadAttempts, hooks); err != nil {
				return err
			}
			monitor.Progress()
		}
		monitor.Progress()
		if !until.IsZero() && (date.Equal(until) || date.Before(until)) {
			monitor.FinishAlert("Attendance reached the requested end date.")
			return nil
		}
		if page+1 == maxPages {
			adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Stopped at the %d-page limit", maxPages), Current: dateKey})
			monitor.FinishAlert(fmt.Sprintf("Attendance stopped at the %d-page limit.", maxPages))
			return nil
		}
		previousDate = dateKey
		// The grid was confirmed by this page's read, and again after each
		// downloaded photo, so Previous can be tapped without another dump.
		// Weekends and public holidays are skipped by tapping Previous once
		// for each, without reading them. The date read afterwards is
		// processed whatever it is, so a tap the app missed loses no day.
		skipped := skippedDays(date, hooks.skipWeekends, hooks.skipHolidays)
		taps := 1 + len(skipped)
		if hooks.skipHolidays && len(skipped) > 0 {
			if year := skipped[len(skipped)-1].Year(); !holidaysKnown(year) && !warnedYears[year] {
				warnedYears[year] = true
				adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("No Singapore public holiday list for %d; its holidays are read like other days", year), Current: dateKey})
			}
		}
		for tap := 0; tap < taps; tap++ {
			if tap > 0 {
				if err := adb.settle(ctx, time.Second); err != nil {
					return err
				}
			}
			if err := adb.tap(ctx, previousPoint); err != nil {
				return err
			}
		}
		nextDetails, err := waitForNextDate(ctx, adb, previousDate)
		if err != nil {
			return err
		}
		if len(skipped) > 0 {
			if landed, err := parseAttendanceDate(nextDetails.date); err == nil && landed.Equal(date.AddDate(0, 0, -taps)) {
				adb.emit(Event{Kind: "progress", Message: "Skipped " + describeSkipped(skipped), Current: dateKey})
			}
		}
		next = &nextDetails
	}
	return nil
}

// attendanceEnd is the earliest date a run will read: the later of the stop
// date and the start of a year folder. It is zero when neither applies, and
// the run then ends only at its page limit.
func attendanceEnd(until time.Time, layout saveLayout, location *time.Location) time.Time {
	end := until
	if floor := layout.yearStart(location); !floor.IsZero() && (end.IsZero() || floor.After(end)) {
		end = floor
	}
	return end
}

// attendanceProgress is how many calendar days a run walking back from first
// has behind it at date, out of the days from first to end. Both are 0 when
// end is not known or not before first.
func attendanceProgress(first, date, end time.Time) (done, total int) {
	if end.IsZero() || end.After(first) {
		return 0, 0
	}
	total = calendarDays(end, first) + 1
	done = min(max(calendarDays(date, first), 0), total)
	return done, total
}

// calendarDays is the number of whole days from a to b.
func calendarDays(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

// jumpBatch is how many Previous taps are made between screen reads when
// moving back to a date, so a missed tap costs one read to notice.
const jumpBatch = 15

// jumpBackTo taps Previous until the grid shows target, reading the screen
// only after each batch of taps instead of at every date. It returns the
// screen it ends on. Landing before target means taps were doubled: the
// dates in between are reported, since the run goes on from where it is.
func jumpBackTo(ctx context.Context, adb *adbClient, coords attendanceCoordinates, target time.Time, progress func()) (*gridDetails, error) {
	details, err := readGrid(ctx, adb)
	if err != nil {
		return nil, err
	}
	if !details.visible {
		return nil, errors.New("attendance grid disappeared")
	}
	date, err := parseAttendanceDate(details.date)
	if err != nil {
		return nil, err
	}
	// Compare calendar dates: the target is put in the same zone as the
	// dates read from the app, whatever zone it was made in.
	targetKey := target.Format("2006-01-02")
	if target, err = parseAttendanceDate(targetKey); err != nil {
		return nil, err
	}
	if !date.After(target) {
		adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Starting from %s; the earliest date saved is %s", date.Format("2006-01-02"), targetKey), Current: date.Format("2006-01-02")})
		return &details, nil
	}
	adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Continuing from %s, the earliest date saved: moving back from %s", targetKey, date.Format("2006-01-02")), Current: date.Format("2006-01-02")})
	taps := 0
	for date.After(target) {
		remaining := int(date.Sub(target).Round(24*time.Hour) / (24 * time.Hour))
		batch := min(remaining, jumpBatch)
		previous := coords.previous
		if details.hasPrevious {
			previous = details.previous
		}
		for tap := 0; tap < batch; tap++ {
			if tap > 0 {
				if err := adb.settle(ctx, time.Second); err != nil {
					return nil, err
				}
			}
			if err := adb.tap(ctx, previous); err != nil {
				return nil, err
			}
		}
		taps += batch
		if details, err = waitForNextDate(ctx, adb, date.Format("2006-01-02")); err != nil {
			return nil, err
		}
		if date, err = parseAttendanceDate(details.date); err != nil {
			return nil, err
		}
		progress()
	}
	dateKey := date.Format("2006-01-02")
	if date.Before(target) {
		adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Went past %s to %s; the dates between were not read and are missing from the save folder", targetKey, dateKey), Current: dateKey})
	} else {
		adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Reached %s after %d Previous taps", dateKey, taps), Current: dateKey})
	}
	return &details, nil
}

// waitForNextDate polls until the grid shows a date other than previous and
// returns that screen, so the caller does not need to read it again.
func waitForNextDate(ctx context.Context, adb *adbClient, previous string) (gridDetails, error) {
	for attempt := 0; attempt < 8; attempt++ {
		if err := adb.settle(ctx, 500*time.Millisecond); err != nil {
			return gridDetails{}, err
		}
		details, err := readGrid(ctx, adb)
		if errors.Is(err, errANRDialog) {
			return gridDetails{}, err
		}
		if err == nil && details.visible {
			if date, dateErr := parseAttendanceDate(details.date); dateErr == nil && date.Format("2006-01-02") != previous {
				return details, nil
			}
		}
	}
	if err := appClosedError(ctx, adb, previous); err != nil {
		return gridDetails{}, err
	}
	return gridDetails{}, fmt.Errorf("attendance date did not change after Previous from %s; check the app screen", previous)
}

// crashWindowTitle is how dumpsys window names the focused window of
// Android's "keeps stopping" dialog.
const crashWindowTitle = "Application Error"

// appClosedError explains a date that did not change when the cause is that
// Small Wonder crashed or closed. It returns nil when the app still looks open,
// or when the device cannot say, so the caller keeps its own message.
func appClosedError(ctx context.Context, adb *adbClient, previous string) error {
	output, err := adb.shellRead(ctx, "dumpsys window")
	if err != nil {
		return nil
	}
	const retry = "reopen Small Wonder at the attendance page and start again; photos already saved are skipped"
	if crashDialogShown(string(output)) {
		return fmt.Errorf("Small Wonder crashed after Previous from %s; close Android's crash message, then %s", previous, retry)
	}
	pkg, anr, err := parseForegroundApp(string(output))
	if err != nil || anr || pkg == appPackageName {
		return nil
	}
	return fmt.Errorf("Small Wonder closed after Previous from %s, most likely a crash, and the device is showing %s; %s", previous, describeForegroundApp(pkg), retry)
}

// crashDialogShown reports whether dumpsys window output has Android's crash
// dialog in focus.
func crashDialogShown(output string) bool {
	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "mCurrentFocus=") && strings.Contains(line, crashWindowTitle+":") {
			return true
		}
	}
	return false
}

// attendancePhotoSaved reports whether a photo named base plus any extension
// exists. It matches names directly because the output folder may contain
// characters such as '[' that a glob pattern would misread.
func attendancePhotoSaved(output, base string) (bool, error) {
	entries, err := os.ReadDir(output)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, base+".") && !strings.HasPrefix(name, ".download-") {
			return true, nil
		}
	}
	return false, nil
}

// attendancePhotoSavedIn reports whether a photo named base is in any of
// folders.
func attendancePhotoSavedIn(folders []string, base string) (bool, error) {
	for _, folder := range folders {
		if saved, err := attendancePhotoSaved(folder, base); err != nil || saved {
			return saved, err
		}
	}
	return false, nil
}

// attendanceSide names a photo in its filename.
type attendanceSide struct {
	name   string // used in new filenames
	legacy string // used by earlier versions, still recognised when resuming
}

var (
	signInSide  = attendanceSide{name: "sign-in", legacy: "left"}
	signOutSide = attendanceSide{name: "sign-out", legacy: "right"}
)

func downloadAttendancePhoto(ctx context.Context, adb *adbClient, undated *undatedPhotos, coords attendanceCoordinates, layout saveLayout, date time.Time, side attendanceSide, point coordinate, stamp time.Time, downloadAttempts int, hooks attendanceHooks) error {
	dateKey := date.Format("2006-01-02")
	output, dest := layout.root, layout.dir(date)
	prefix := dateKey + "_" + stamp.Format("1504") + "_"
	base := prefix + side.name
	for _, existing := range []string{base, prefix + side.legacy} {
		saved, err := attendancePhotoSavedIn(layout.lookIn(date), existing)
		if err != nil {
			return err
		}
		if saved {
			adb.emit(Event{Kind: "progress", Message: side.name + " photo already saved or noted as missing; skipping", Current: dateKey})
			return nil
		}
	}
	if err := adb.tap(ctx, point); err != nil {
		return err
	}
	if err := adb.settle(ctx, 1500*time.Millisecond); err != nil {
		return err
	}
	confirmed := false
	workErr := func() error {
		attempts := downloadAttempts
		if hooks.confirmMissing != nil {
			// A time with no uploaded photo never downloads, so ask after one
			// round instead of retrying blind; the user can choose to retry.
			attempts = 1
		}
		var name string
		for {
			var err error
			name, err = adb.downloadPicture(ctx, coords.download, attempts, adb.paced(8*time.Second))
			if err == nil {
				break
			}
			if !errors.Is(err, errNoDevicePhoto) || hooks.confirmMissing == nil {
				return err
			}
			answer, askErr := askMissingPhoto(ctx, hooks, MissingPhoto{Date: dateKey, Side: side.name, Time: stamp.Format("15:04")})
			if askErr != nil {
				return askErr
			}
			switch answer {
			case RetryMissingPhoto:
				continue
			case PhotoMissingInApp:
				confirmed = true
				return err
			default:
				return fmt.Errorf("stopped at the %s photo for %s: the app shows it, but it did not download", side.name, dateKey)
			}
		}
		staged, photo, err := stagePhoto(ctx, adb, output, name)
		if err != nil {
			return err
		}
		defer os.Remove(staged)
		if err := validatePhoto(staged); err != nil {
			return err
		}
		if err := os.MkdirAll(dest, 0o700); err != nil {
			return err
		}
		final := filepath.Join(dest, base+photo.ext)
		if err := finalizePhoto(adb, undated, staged, final, stamp); err != nil {
			return err
		}
		adb.emit(Event{Kind: "saved", Message: "Saved " + side.name + " attendance photo", Current: dateKey, File: final})
		return nil
	}()
	leaveErr := leaveViewer(ctx, adb, workErr != nil)
	// A time with no photo uploaded opens the viewer but never downloads.
	// Once back on the grid, record the time in a note and carry on.
	if errors.Is(workErr, errNoDevicePhoto) && leaveErr == nil {
		return writeNoPhotoNote(adb, dest, base, dateKey, side, stamp, confirmed)
	}
	return errors.Join(workErr, leaveErr)
}

// askMissingPhoto alerts the user, then waits for their answer about a photo
// that did not download.
func askMissingPhoto(ctx context.Context, hooks attendanceHooks, photo MissingPhoto) (MissingPhotoAnswer, error) {
	if hooks.notify != nil {
		hooks.notify.Alert(fmt.Sprintf("The %s photo for %s (%s) did not download. Is it missing in the app?", photo.Side, photo.Date, photo.Time))
	}
	answer, err := hooks.confirmMissing(ctx, photo)
	if err != nil {
		return "", err
	}
	switch answer {
	case PhotoMissingInApp, RetryMissingPhoto, StopOnMissingPhoto:
		return answer, nil
	}
	return "", fmt.Errorf("unknown answer %q about the missing photo", answer)
}

// writeNoPhotoNote records a check-in or check-out time whose photo could not
// be downloaded. Its name starts like the photo's, so a later run skips it;
// deleting the note makes the next run try the photo again.
func writeNoPhotoNote(adb *adbClient, output, base, dateKey string, side attendanceSide, stamp time.Time, confirmed bool) error {
	note := filepath.Join(output, base+noPhotoNoteSuffix)
	reason := "The app showed the time, but no photo downloaded, so the photo was probably never uploaded."
	if confirmed {
		reason = "The app showed the time, but no photo downloaded, and you confirmed the photo is missing in the app."
	}
	text := fmt.Sprintf("No %s photo was downloaded for %s.\r\n%s time: %s\r\n\r\n%s\r\n"+
		"Delete this file to try the photo again on the next run.\r\n",
		side.name, dateKey, strings.ToUpper(side.name[:1])+side.name[1:], stamp.Format("15:04"), reason)
	file, err := os.OpenFile(note, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write no-photo note: %w", err)
	}
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		return fmt.Errorf("write no-photo note: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write no-photo note: %w", err)
	}
	// The note's file time is the recorded time, so it sorts with the photos.
	if err := os.Chtimes(note, stamp, stamp); err != nil {
		return fmt.Errorf("set no-photo note time: %w", err)
	}
	adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("No %s photo for %s; wrote a note with the time %s", side.name, dateKey, stamp.Format("15:04")), Current: dateKey, File: note})
	return nil
}

// leaveViewer returns from the photo viewer to the grid with Back. Run logs
// showed the recorded close button never left the viewer, so each photo paid
// for several failed grid reads before Back was tried. After a failed
// download the viewer may never have opened, and Back from the grid would
// leave it, so the screen is read first in that case. A saved photo proves
// the viewer was open, so the success path needs no extra read.
func leaveViewer(ctx context.Context, adb *adbClient, failed bool) error {
	if failed {
		details, err := readGrid(ctx, adb)
		if errors.Is(err, errANRDialog) {
			return err
		}
		if err == nil && details.visible {
			return nil
		}
	}
	if err := adb.back(ctx); err != nil {
		return err
	}
	return ensureGrid(ctx, adb)
}
