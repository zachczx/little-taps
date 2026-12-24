package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type screenDimensions struct {
	width  int
	height int
}

var activityScreenSize = screenDimensions{width: 1344, height: 2992}

func parseWMSize(output string) (screenDimensions, error) {
	var physical, override screenDimensions
	var hasPhysical, hasOverride bool
	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(line, "Override size:"):
			size, err := parseDimensionPair(strings.TrimSpace(strings.TrimPrefix(line, "Override size:")))
			if err != nil {
				return screenDimensions{}, fmt.Errorf("parse wm size override %q: %w", line, err)
			}
			override, hasOverride = size, true
		case strings.HasPrefix(line, "Physical size:"):
			size, err := parseDimensionPair(strings.TrimSpace(strings.TrimPrefix(line, "Physical size:")))
			if err != nil {
				return screenDimensions{}, fmt.Errorf("parse wm size physical %q: %w", line, err)
			}
			physical, hasPhysical = size, true
		}
	}
	if hasOverride {
		return override, nil
	}
	if hasPhysical {
		return physical, nil
	}
	return screenDimensions{}, fmt.Errorf("could not determine screen size from wm size output: %q", strings.TrimSpace(output))
}

func parseDimensionPair(raw string) (screenDimensions, error) {
	parts := strings.Split(strings.TrimSpace(raw), "x")
	if len(parts) != 2 {
		return screenDimensions{}, fmt.Errorf("invalid dimensions %q", raw)
	}
	width, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || width <= 0 {
		return screenDimensions{}, fmt.Errorf("invalid width in %q", raw)
	}
	height, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || height <= 0 {
		return screenDimensions{}, fmt.Errorf("invalid height in %q", raw)
	}
	return screenDimensions{width: width, height: height}, nil
}

func parseForegroundApp(output string) (string, bool, error) {
	var currentFocus, focusedApp, resumed string
	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(line, "mCurrentFocus="):
			currentFocus = line
		case strings.HasPrefix(line, "mFocusedApp="):
			focusedApp = line
		case strings.HasPrefix(line, "topResumedActivity="), strings.HasPrefix(line, "mResumedActivity="):
			if resumed == "" {
				resumed = line
			}
		}
	}
	if strings.Contains(currentFocus, "Application Not Responding") {
		return extractPackageFromFocusLine(currentFocus), true, nil
	}
	for _, candidate := range []string{currentFocus, focusedApp, resumed} {
		if pkg := extractPackageFromFocusLine(candidate); pkg != "" {
			return pkg, false, nil
		}
	}
	return "", false, errors.New("could not determine foreground app from dumpsys window")
}

func extractPackageFromFocusLine(line string) string {
	if line == "" {
		return ""
	}
	// Handle "Application Not Responding: com.example.app}".
	if idx := strings.Index(line, "Application Not Responding:"); idx >= 0 {
		rest := strings.TrimSpace(line[idx+len("Application Not Responding:"):])
		rest = strings.TrimRight(rest, "}")
		fields := strings.Fields(rest)
		if len(fields) > 0 {
			return fields[0]
		}
		return ""
	}
	for _, token := range strings.Fields(line) {
		clean := strings.Trim(token, "{}")
		if slash := strings.IndexByte(clean, '/'); slash > 0 && slash < len(clean)-1 {
			pkg := clean[:slash]
			if strings.ContainsRune(pkg, '.') {
				return pkg
			}
		}
	}
	return ""
}

func expectedScreenSize(mode Mode, profile attendanceCoordinates) screenDimensions {
	if mode == AttendanceMode && profile.screen.width > 0 && profile.screen.height > 0 {
		return profile.screen
	}
	return activityScreenSize
}

// ErrPreflight marks a run that stopped at its start-of-run screen check,
// before any photo was read, so an interface can offer an itemised check.
var ErrPreflight = errors.New("preflight check failed")

type preflightError struct{ err error }

func (e preflightError) Error() string   { return e.err.Error() }
func (e preflightError) Unwrap() []error { return []error{e.err, ErrPreflight} }

// runPreflight checks the screen size and foreground app once at the start
// of a run. Its failures match ErrPreflight and keep their own causes.
func runPreflight(ctx context.Context, adb *adbClient, mode Mode, profile attendanceCoordinates) error {
	if err := checkPreflight(ctx, adb, mode, profile); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return preflightError{err: err}
	}
	return nil
}

func checkPreflight(ctx context.Context, adb *adbClient, mode Mode, profile attendanceCoordinates) error {
	expected := expectedScreenSize(mode, profile)
	actual, err := adb.screenSize(ctx)
	if err != nil {
		return fmt.Errorf("could not read the device's screen size; check the emulator is running (%w)", err)
	}
	if actual != expected {
		return fmt.Errorf("the device screen is %dx%d, but this screen profile needs %dx%d; change the emulator's resolution or pick the matching screen profile",
			actual.width, actual.height, expected.width, expected.height)
	}
	pkg, anr, err := adb.foregroundApp(ctx)
	if err != nil {
		return fmt.Errorf("could not tell which app is open on the device (%w)", err)
	}
	if anr {
		if dismissErr := dismissANRIfPresent(ctx, adb); dismissErr != nil {
			return dismissErr
		}
		pkg, anr, err = adb.foregroundApp(ctx)
		if err != nil {
			return fmt.Errorf("could not tell which app is open after closing the 'isn't responding' dialog (%w)", err)
		}
		if anr {
			return fmt.Errorf("%w is still blocking the screen; tap Wait or restart the app", errANRDialog)
		}
	}
	if pkg != appPackageName {
		return wrongAppError(pkg, mode)
	}
	return nil
}

// WrongAppPrefix starts every message saying another app is on screen, which
// opening Small Wonder fixes, so an interface can offer to do it.
const WrongAppPrefix = "Small Wonder isn't open on the device"

// wrongAppError explains, in words a parent can act on, that Small Wonder is
// not the app on screen.
func wrongAppError(pkg string, mode Mode) error {
	screen := "the activity photo the run should start from"
	if mode == AttendanceMode {
		screen = "the attendance page"
	} else if mode == MessagesMode {
		screen = "the chat with the school, under Message"
	}
	return fmt.Errorf("%s; it is showing %s. Open Small Wonder at %s, then start again", WrongAppPrefix, describeForegroundApp(pkg), screen)
}

// describeForegroundApp names the app on screen without Android package jargon
// where it can.
func describeForegroundApp(pkg string) string {
	switch {
	case pkg == "":
		return "no app"
	case strings.Contains(strings.ToLower(pkg), "launcher"):
		return "the home screen"
	default:
		return fmt.Sprintf("another app (%s)", pkg)
	}
}

func dismissANRIfPresent(ctx context.Context, adb *adbClient) error {
	for attempt := 0; attempt < 2; attempt++ {
		data, err := adb.dumpUI(ctx)
		if err != nil {
			return fmt.Errorf("app 'isn't responding' dialog detected, and UI dump failed: %w", err)
		}
		details, err := parseGrid(data)
		if err != nil {
			return fmt.Errorf("app 'isn't responding' dialog detected, and UI parse failed: %w", err)
		}
		if !details.anrVisible {
			return nil
		}
		if !details.hasANRWait {
			return fmt.Errorf("%w is blocking the screen (no Wait button bounds found); check the emulator", errANRDialog)
		}
		adb.emit(Event{Kind: "warning", Message: "Android showed 'isn't responding' dialog; tapping Wait"})
		if err := adb.tap(ctx, details.anrWait); err != nil {
			return err
		}
		if err := adb.settle(ctx, 1500*time.Millisecond); err != nil {
			return err
		}
	}
	data, err := adb.dumpUI(ctx)
	if err == nil {
		if details, parseErr := parseGrid(data); parseErr == nil && details.anrVisible {
			return fmt.Errorf("%w persisted after tapping Wait; check the emulator", errANRDialog)
		}
	}
	return nil
}

// checkChatOpen reports a screen that a messages run cannot start from.
func checkChatOpen(data []byte) error {
	if bytes.Contains(data, []byte(`resource-id="`+chatSpinnerID+`"`)) {
		return errors.New("the app is still loading; check again in a moment")
	}
	screen, err := parseChatScreen(data)
	if err != nil {
		return err
	}
	if !screen.chat {
		return errors.New("the chat is not on screen; in Small Wonder open Message, then the chat with the school")
	}
	return nil
}

// DoctorOptions selects the device and mode that Doctor checks.
type DoctorOptions struct {
	Serial  string
	ADBPath string
	Mode    Mode
	Profile string
}

// Doctor checks tools, the device and the app screen without scraping.
func Doctor(ctx context.Context, options DoctorOptions, report func(Event)) error {
	emit := func(kind, msg string) {
		if report != nil {
			report(Event{Kind: kind, Message: msg})
		}
	}
	if options.Mode == "" {
		options.Mode = AttendanceMode
	}
	if options.Serial == "" {
		options.Serial = "emulator-5554"
	}
	if options.Profile == "" {
		options.Profile = "emulator"
	}
	var profile attendanceCoordinates
	if options.Mode == AttendanceMode {
		var err error
		profile, err = attendanceProfile(options.Profile)
		if err != nil {
			return err
		}
	}

	var failures []string
	recordFail := func(label string, err error) {
		msg := fmt.Sprintf("FAIL %s: %v", label, err)
		emit("warning", msg)
		failures = append(failures, label)
	}
	recordOK := func(label, detail string) {
		emit("progress", fmt.Sprintf("OK   %s: %s", label, detail))
	}

	adbExec, err := ResolveADB(strings.TrimSpace(options.ADBPath))
	if err != nil {
		recordFail("ADB", err)
	} else {
		recordOK("ADB", adbExec)
	}

	if exifToolAvailable() {
		recordOK("ExifTool", "found on PATH (optional, for GIFs and other photos that are not JPEG or PNG)")
	} else {
		recordOK("ExifTool", "not found; optional, needed only for GIFs and other photos that are not JPEG or PNG")
	}

	if found, ok := resolveJpegtran(); ok {
		recordOK("jpegtran", found+" (optional, rotates sideways photos losslessly)")
	} else {
		recordOK("jpegtran", "not found; optional, rotates sideways photos losslessly")
	}

	if adbExec != "" {
		adb := newADB(strings.TrimSpace(options.Serial), adbExec)
		adb.report = report
		if err := adb.checkDevice(ctx); err != nil {
			recordFail("Device", err)
		} else {
			recordOK("Device", options.Serial+" ready")

			expected := expectedScreenSize(options.Mode, profile)
			actual, err := adb.screenSize(ctx)
			if err != nil {
				recordFail("Screen size", err)
			} else if actual != expected {
				recordFail("Screen size", fmt.Errorf("%dx%d does not match expected %dx%d", actual.width, actual.height, expected.width, expected.height))
			} else {
				recordOK("Screen size", fmt.Sprintf("%dx%d matches %s", actual.width, actual.height, options.Profile))
			}

			pkg, anr, err := adb.foregroundApp(ctx)
			if err != nil {
				recordFail("Foreground app", err)
			} else if anr {
				recordFail("Foreground app", errors.New("Android 'isn't responding' dialog is blocking the screen"))
			} else if pkg != appPackageName {
				recordFail("Foreground app", wrongAppError(pkg, options.Mode))
			} else {
				recordOK("Foreground app", pkg)
				if options.Mode == MessagesMode {
					data, err := adb.dumpUI(ctx)
					if err == nil {
						err = checkChatOpen(data)
					}
					if err != nil {
						recordFail("Chat", err)
					} else {
						recordOK("Chat", "open")
					}
				}
			}

			if options.Mode == AttendanceMode {
				data, err := adb.dumpUI(ctx)
				if err != nil {
					recordFail("Attendance grid", err)
				} else if details, err := parseGrid(data); err != nil {
					recordFail("Attendance grid", err)
				} else if details.anrVisible {
					recordFail("Attendance grid", errors.New("Android 'isn't responding' dialog is visible"))
				} else if !details.visible {
					recordFail("Attendance grid", errors.New("grid date element not visible on current screen"))
				} else {
					recordOK("Attendance grid", fmt.Sprintf("visible (date=%q, sign-in=%q, sign-out=%q)", details.date, details.signIn, details.signOut))
				}
			}
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf("doctor found %d problem(s): %s", len(failures), strings.Join(failures, ", "))
	}
	return nil
}
