//go:build desktop || bindings

// Package desktop binds the scraper to the Wails desktop window.
package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"little-taps/internal/alert"
	"little-taps/internal/cli"
	"little-taps/internal/proc"
	"little-taps/internal/scraper"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type scrapeRequest struct {
	Mode             string  `json:"mode"`
	Serial           string  `json:"serial"`
	ADBPath          string  `json:"adbPath"`
	Output           string  `json:"output"`
	Date             string  `json:"date"`
	StartTime        string  `json:"startTime"`
	Until            string  `json:"until"`
	Profile          string  `json:"profile"`
	MaxItems         int     `json:"maxItems"`
	DownloadAttempts int     `json:"downloadAttempts"`
	StallMinutes     int     `json:"stallMinutes"`
	Pace             float64 `json:"pace"`
	PhotoSource      string  `json:"photoSource"`
	Alert            string  `json:"alert"`
	AlertPhoto       bool    `json:"alertPhoto"`
	// IncludeWeekends is the negative of SkipWeekends, so a request or saved
	// setting without it keeps the default of skipping weekends.
	IncludeWeekends bool `json:"includeWeekends"`
	IncludeHolidays bool `json:"includeHolidays"`
	MonthFolders    bool `json:"monthFolders"`
	Continue        bool `json:"continue"`
	// MessagesTextOnly is the negative of ChatPictures, for the same reason.
	MessagesTextOnly bool `json:"messagesTextOnly"`
	// Feed and Month ask for an activity run (beta) that walks the
	// Activities feed and saves every post of Month, YYYY-MM.
	Feed  bool   `json:"feed"`
	Month string `json:"month"`
	// FeedUntil is the oldest month a feed run goes back to, or empty for only
	// Month.
	FeedUntil string `json:"feedUntil"`
	// FeedFrom is the day a feed run resumes at, or empty for all days.
	FeedFrom string `json:"feedFrom"`
	// FeedCheck makes a feed run compare photo counts instead of saving.
	FeedCheck bool `json:"feedCheck"`
	// FeedPosts makes a feed run save only the pictures of posts.
	FeedPosts bool `json:"feedPosts"`
}

// prepare converts UI units and delegates all scraper validation to the shared runner.
func (r scrapeRequest) prepare() (scraper.Plan, error) {
	options, err := r.options()
	if err != nil {
		return scraper.Plan{}, err
	}
	return scraper.Prepare(options)
}

// options converts the window's form into scraper options.
func (r scrapeRequest) options() (scraper.Options, error) {
	if r.StallMinutes < 0 || r.StallMinutes > scraper.MaxStallMinutes {
		return scraper.Options{}, fmt.Errorf("stall alert must be between 0 and %d minutes", scraper.MaxStallMinutes)
	}
	pace := r.Pace
	if pace == 0 {
		// A request without a pace, as from an older window, runs at the default.
		pace = 1
	}
	source := scraper.PhotoSource(r.PhotoSource)
	if source == "" {
		// A request without a photo source, as from an older window, saves originals.
		source = scraper.OriginalPhotos
	}
	return scraper.Options{
		Mode: scraper.Mode(r.Mode), Serial: r.Serial, ADBPath: r.ADBPath, Output: r.Output,
		Date: r.Date, StartTime: r.StartTime, Until: r.Until, Profile: r.Profile,
		MaxItems: r.MaxItems, DownloadAttempts: r.DownloadAttempts,
		StallAfter: time.Duration(r.StallMinutes) * time.Minute, Pace: pace, PhotoSource: source, Alert: r.Alert, AlertPhoto: r.AlertPhoto,
		SkipWeekends: scraper.Mode(r.Mode) == scraper.AttendanceMode && !r.IncludeWeekends,
		SkipHolidays: scraper.Mode(r.Mode) == scraper.AttendanceMode && !r.IncludeHolidays,
		MonthFolders: r.MonthFolders,
		ChatPictures: scraper.Mode(r.Mode) == scraper.MessagesMode && !r.MessagesTextOnly,
		Continue:     scraper.Mode(r.Mode) == scraper.AttendanceMode && r.Continue,
		Feed:         scraper.Mode(r.Mode) == scraper.ActivityMode && r.Feed,
		Month:        r.Month,
		FeedUntil:    r.FeedUntil,
		FeedFrom:     r.FeedFrom,
		FeedCheck:    scraper.Mode(r.Mode) == scraper.ActivityMode && r.Feed && r.FeedCheck,
		FeedPosts:    scraper.Mode(r.Mode) == scraper.ActivityMode && r.Feed && r.FeedPosts,
	}, nil
}

type uiDefaults struct {
	ActivityOutput   string `json:"activityOutput"`
	AttendanceOutput string `json:"attendanceOutput"`
	MessagesOutput   string `json:"messagesOutput"`
}

const (
	defaultWindowWidth  = 1360
	defaultWindowHeight = 840
	minWindowWidth      = 780
	minWindowHeight     = 560
	maxWindowWidth      = 3840
	maxWindowHeight     = 2160
	defaultSetupWidth   = 368
	minSetupWidth       = 280
	maxSetupWidth       = 560
	defaultSideWidth    = 400
	minSideWidth        = 300
	maxSideWidth        = 680
	maxPreviewBytes     = 20 << 20
	maxMessagesBytes    = 2 << 20
)

type appSettings struct {
	Mode             string  `json:"mode"`
	Serial           string  `json:"serial"`
	ADBPath          string  `json:"adbPath"`
	ActivityOutput   string  `json:"activityOutput"`
	AttendanceOutput string  `json:"attendanceOutput"`
	MessagesOutput   string  `json:"messagesOutput"`
	StartTime        string  `json:"startTime"`
	ActivityFeed     bool    `json:"activityFeed"`
	Profile          string  `json:"profile"`
	ActivityMax      int     `json:"activityMax"`
	AttendanceMax    int     `json:"attendanceMax"`
	MessagesMax      int     `json:"messagesMax"`
	DownloadAttempts int     `json:"downloadAttempts"`
	StallMinutes     int     `json:"stallMinutes"`
	Pace             float64 `json:"pace"`
	PhotoSource      string  `json:"photoSource"`
	Alert            string  `json:"alert"`
	AlertPhoto       bool    `json:"alertPhoto"`
	IncludeWeekends  bool    `json:"includeWeekends"`
	IncludeHolidays  bool    `json:"includeHolidays"`
	MonthFolders     bool    `json:"monthFolders"`
	Continue         bool    `json:"continue"`
	// MessagesTextOnly saves the chat without the pictures of each day.
	MessagesTextOnly bool `json:"messagesTextOnly"`
	// Theme is system, light or dark.
	Theme string `json:"theme"`
	// StocktakePhotos shows the saved photos in the stocktake.
	StocktakePhotos bool `json:"stocktakePhotos"`
	// PostCounts counts the saved posts beside the photos in the stocktake.
	PostCounts bool `json:"postCounts"`
	// ActivityDetails lists the activity days in place of the calendar.
	ActivityDetails bool `json:"activityDetails"`
	// LogMode is readable or verbose.
	LogMode string `json:"logMode"`
	// NotificationTipDismissed hides the Windows notifications tip for good.
	NotificationTipDismissed bool `json:"notificationTipDismissed"`

	// SetupOpen is whether the owner left Run options open.
	SetupOpen       bool `json:"setupOpen"`
	SetupWidth      int  `json:"setupWidth,omitempty"`
	SideWidth       int  `json:"sideWidth,omitempty"`
	WindowWidth     int  `json:"windowWidth,omitempty"`
	WindowHeight    int  `json:"windowHeight,omitempty"`
	WindowX         int  `json:"windowX,omitempty"`
	WindowY         int  `json:"windowY,omitempty"`
	WindowHasPos    bool `json:"windowHasPos,omitempty"`
	WindowMaximized bool `json:"windowMaximized,omitempty"`
}

type deviceInfo struct {
	Serial string `json:"serial"`
	State  string `json:"state"`
}

type doctorItem struct {
	Status string `json:"status"` // "ok", "warn", "fail"
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"` // "launch" when opening the app fixes it
}

type doctorReport struct {
	OK    bool         `json:"ok"`
	Error string       `json:"error,omitempty"`
	Items []doctorItem `json:"items"`
}

type activeRun struct {
	id      int
	serial  string
	adbPath string
	// daysDone and daysTotal are the run's last known progress, for the
	// taskbar. daysTotal is 0 while the amount of work is not known.
	daysDone  int
	daysTotal int
	// What the run did, kept for its history record. Only the run's own
	// goroutine touches these.
	mode           string
	output         string
	started        time.Time
	saved          int
	retries        int
	warnings       int
	logFile        string
	diagnosticsDir string
	cancel         context.CancelFunc
	done           chan struct{}
}

// pendingQuestion is a missing-photo question the run is waiting on.
type pendingQuestion struct {
	runID  int
	answer chan scraper.MissingPhotoAnswer
}

type App struct {
	ctx      context.Context
	mu       sync.Mutex
	active   *activeRun
	question *pendingQuestion
	runID    int
	// runOutput is the save folder of the latest run, whose saved photos
	// the window may read back.
	runOutput string
	// mica is whether the window opened on Windows' Mica backdrop.
	mica          bool
	thumbs        *thumbCache
	stored        *thumbStore
	shuttingDown  bool
	retiming      bool
	historyMu     sync.Mutex
	settingsMu    sync.Mutex
	unseenMu      sync.Mutex
	emitEvent     func(scraper.Event)
	emitDrop      func(string)
	captureScreen func(context.Context, string, string) ([]byte, error)
	taskbarUpdate func(taskbarState, uint64, uint64)
	flashWindow   func()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.emitEvent = func(event scraper.Event) { wailsruntime.EventsEmit(ctx, "scrape:event", event) }
	a.emitDrop = func(folder string) { wailsruntime.EventsEmit(ctx, "desktop:folder-dropped", folder) }
	a.captureScreen = scraper.CaptureScreen
	a.taskbarUpdate = setTaskbarProgress
	a.flashWindow = flashTaskbarAttention
	wailsruntime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		a.handleFileDrop(paths)
	})
}

// ResolveDroppedFolder resolves the first dropped Explorer path to a directory
// (or a dropped file's parent directory).
func ResolveDroppedFolder(paths []string) (string, error) {
	for _, raw := range paths {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		clean = filepath.Clean(clean)
		info, err := os.Stat(clean)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return clean, nil
		}
		if info.Mode().IsRegular() {
			return filepath.Dir(clean), nil
		}
	}
	return "", errors.New("no folder found in dropped items")
}

func (a *App) handleFileDrop(paths []string) {
	if a.hasActiveRun() {
		return
	}
	folder, err := ResolveDroppedFolder(paths)
	if err != nil || folder == "" {
		return
	}
	if a.emitDrop != nil {
		a.emitDrop(folder)
	}
}

// domReady moves the window to where it was last closed, then shows it. The
// window starts hidden when there is a position to restore, so it does not
// open in one place and jump to another.
func (a *App) domReady(ctx context.Context) {
	defer wailsruntime.WindowShow(ctx)
	x, y, ok := restorablePosition(a.LoadSettings(), pointOnMonitor)
	if !ok {
		return
	}
	if !moveWindow(x, y) {
		wailsruntime.WindowSetPosition(ctx, x, y)
	}
}

// restorablePosition is the saved window position, when the window was not
// maximised and its title bar would land on a connected monitor, so it can
// still be dragged. Monitors left of or above the primary have negative
// coordinates.
func restorablePosition(saved appSettings, onMonitor func(x, y int) bool) (int, int, bool) {
	if !saved.WindowHasPos || saved.WindowMaximized {
		return 0, 0, false
	}
	width := saved.WindowWidth
	if width < minWindowWidth {
		width = defaultWindowWidth
	}
	titleY := saved.WindowY + 16
	for _, x := range []int{saved.WindowX + 120, saved.WindowX + width - 160} {
		if onMonitor(x, titleY) {
			return saved.WindowX, saved.WindowY, true
		}
	}
	return 0, 0, false
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.saveWindowBounds(ctx)
	if !a.hasActiveRun() {
		return false
	}
	answer, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type:          wailsruntime.QuestionDialog,
		Title:         "Stop scrape and close?",
		Message:       "A scrape is still running. Stopping it now will cancel the current run.",
		Buttons:       []string{"Stop and close", "Keep running"},
		DefaultButton: "Keep running",
		CancelButton:  "Keep running",
	})
	if err != nil {
		return false
	}
	return answer != "Stop and close"
}

func (a *App) saveWindowBounds(ctx context.Context) {
	if ctx == nil {
		return
	}
	// Ask the window before taking the settings lock, which a save from the
	// page may hold.
	maximized := wailsruntime.WindowIsMaximised(ctx)
	normal := !maximized && !wailsruntime.WindowIsMinimised(ctx)
	var w, h, x, y int
	if normal {
		w, h = wailsruntime.WindowGetSize(ctx)
		x, y = wailsruntime.WindowGetPosition(ctx)
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	settings, _, _ := a.readSettings()
	settings.WindowMaximized = maximized
	if normal {
		if w >= minWindowWidth && h >= minWindowHeight {
			settings.WindowWidth = w
			settings.WindowHeight = h
		}
		settings.WindowX = x
		settings.WindowY = y
		settings.WindowHasPos = true
	}
	_ = a.writeSettings(settings)
}

func (a *App) hasActiveRun() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active != nil
}

func (a *App) setTaskbar(state taskbarState, completed, total uint64) {
	if a.taskbarUpdate != nil {
		a.taskbarUpdate(state, completed, total)
	}
}

func (a *App) flashAttention() {
	if a.flashWindow != nil {
		a.flashWindow()
	}
}

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	a.shuttingDown = true
	run := a.active
	if run != nil {
		run.cancel()
	}
	a.mu.Unlock()
	if run != nil {
		select {
		case <-run.done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (a *App) GetDefaults() uiDefaults {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	base := filepath.Join(home, "Pictures", "Little Taps")
	return uiDefaults{
		ActivityOutput:   filepath.Join(base, "Activity"),
		AttendanceOutput: filepath.Join(base, "Attendance"),
		MessagesOutput:   filepath.Join(base, "Messages"),
	}
}

func (a *App) defaultSettings() appSettings {
	defaults := a.GetDefaults()
	return appSettings{
		Mode:             string(scraper.ActivityMode),
		Serial:           "emulator-5554",
		ADBPath:          "",
		ActivityOutput:   defaults.ActivityOutput,
		AttendanceOutput: defaults.AttendanceOutput,
		MessagesOutput:   defaults.MessagesOutput,
		StartTime:        "11:00:00",
		Profile:          "emulator",
		ActivityMax:      500,
		AttendanceMax:    100,
		MessagesMax:      500,
		DownloadAttempts: 3,
		StallMinutes:     1,
		Pace:             1,
		PhotoSource:      string(scraper.OriginalPhotos),
		Alert:            "toast",
		Theme:            themeSystem,
		LogMode:          logReadable,
		SetupWidth:       defaultSetupWidth,
		SideWidth:        defaultSideWidth,
	}
}

const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

const (
	logReadable = "readable"
	logVerbose  = "verbose"
)

// usesDark reports whether the window is dark for a theme setting.
func usesDark(theme string) bool {
	return theme == themeDark || (theme != themeLight && systemPrefersDark())
}

// windowBackground is the colour the window shows before the page paints,
// matching the canvas behind the panes in light or dark.
func windowBackground(dark bool) (r, g, b uint8) {
	if dark {
		return 13, 15, 14
	}
	return 235, 237, 235
}

// UsesMica tells the page whether the window sits on Mica, so it leaves its
// canvas clear. It is settled when the window opens.
func (a *App) UsesMica() bool {
	return a.mica
}

// SetTheme applies a theme setting, system, light or dark, to the title bar
// and window background. The page applies it to itself.
func (a *App) SetTheme(theme string) error {
	switch theme {
	case themeSystem, themeLight, themeDark:
	default:
		return fmt.Errorf("unknown theme %q", theme)
	}
	if a.ctx == nil {
		return errors.New("the app has not started")
	}
	switch theme {
	case themeLight:
		wailsruntime.WindowSetLightTheme(a.ctx)
	case themeDark:
		wailsruntime.WindowSetDarkTheme(a.ctx)
	default:
		wailsruntime.WindowSetSystemDefaultTheme(a.ctx)
	}
	r, g, b := windowBackground(usesDark(theme))
	wailsruntime.WindowSetBackgroundColour(a.ctx, r, g, b, 255)
	return nil
}

func sanitizeSettings(loaded, fallback appSettings) appSettings {
	result := fallback
	switch scraper.Mode(loaded.Mode) {
	case scraper.ActivityMode, scraper.AttendanceMode, scraper.MessagesMode:
		result.Mode = loaded.Mode
	}
	if s := strings.TrimSpace(loaded.Serial); s != "" {
		result.Serial = s
	}
	result.ADBPath = strings.TrimSpace(loaded.ADBPath)
	if s := strings.TrimSpace(loaded.ActivityOutput); s != "" {
		result.ActivityOutput = s
	}
	if s := strings.TrimSpace(loaded.AttendanceOutput); s != "" {
		result.AttendanceOutput = s
	}
	if s := strings.TrimSpace(loaded.MessagesOutput); s != "" {
		result.MessagesOutput = s
	}
	if s := strings.TrimSpace(loaded.StartTime); s != "" {
		if _, err := scraper.ParseActivityStart("2025-01-01", s); err == nil {
			result.StartTime = s
		}
	}
	switch loaded.Profile {
	case "emulator", "pixel8pro":
		result.Profile = loaded.Profile
	case "pixel8":
		result.Profile = "pixel8pro"
	}
	if loaded.ActivityMax >= 1 && loaded.ActivityMax <= scraper.MaxItems {
		result.ActivityMax = loaded.ActivityMax
	}
	if loaded.AttendanceMax >= 1 && loaded.AttendanceMax <= scraper.MaxItems {
		result.AttendanceMax = loaded.AttendanceMax
	}
	if loaded.MessagesMax >= 1 && loaded.MessagesMax <= scraper.MaxItems {
		result.MessagesMax = loaded.MessagesMax
	}
	if loaded.DownloadAttempts >= 1 && loaded.DownloadAttempts <= scraper.MaxDownloadAttempts {
		result.DownloadAttempts = loaded.DownloadAttempts
	}
	if loaded.StallMinutes >= 0 && loaded.StallMinutes <= scraper.MaxStallMinutes {
		result.StallMinutes = loaded.StallMinutes
	}
	if loaded.Pace >= scraper.MinPace && loaded.Pace <= scraper.MaxPace {
		result.Pace = loaded.Pace
	}
	switch scraper.PhotoSource(loaded.PhotoSource) {
	case scraper.OriginalPhotos, scraper.RecompressedPhotos:
		result.PhotoSource = loaded.PhotoSource
	}
	if err := alert.ValidateMode(loaded.Alert); err == nil {
		result.Alert = loaded.Alert
	}
	result.AlertPhoto = loaded.AlertPhoto
	result.SetupOpen = loaded.SetupOpen
	result.IncludeWeekends = loaded.IncludeWeekends
	result.IncludeHolidays = loaded.IncludeHolidays
	result.MonthFolders = loaded.MonthFolders
	result.MessagesTextOnly = loaded.MessagesTextOnly
	result.ActivityFeed = loaded.ActivityFeed
	result.Continue = loaded.Continue
	result.StocktakePhotos = loaded.StocktakePhotos
	result.PostCounts = loaded.PostCounts
	result.ActivityDetails = loaded.ActivityDetails
	switch loaded.Theme {
	case themeLight, themeDark:
		result.Theme = loaded.Theme
	}
	if loaded.LogMode == logVerbose {
		result.LogMode = logVerbose
	}
	result.NotificationTipDismissed = loaded.NotificationTipDismissed
	if loaded.SetupWidth > 0 {
		result.SetupWidth = min(maxSetupWidth, max(minSetupWidth, loaded.SetupWidth))
	}
	if loaded.SideWidth > 0 {
		result.SideWidth = min(maxSideWidth, max(minSideWidth, loaded.SideWidth))
	}
	if loaded.WindowWidth >= minWindowWidth && loaded.WindowWidth <= maxWindowWidth {
		result.WindowWidth = loaded.WindowWidth
	}
	if loaded.WindowHeight >= minWindowHeight && loaded.WindowHeight <= maxWindowHeight {
		result.WindowHeight = loaded.WindowHeight
	}
	if loaded.WindowHasPos {
		result.WindowX = loaded.WindowX
		result.WindowY = loaded.WindowY
		result.WindowHasPos = true
	}
	result.WindowMaximized = loaded.WindowMaximized
	return result
}

func (a *App) OpenPath(target string) error {
	clean := strings.TrimSpace(target)
	if clean == "" {
		return errors.New("no folder or file path is set")
	}
	if _, err := os.Stat(clean); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("folder or file does not exist yet: %s", clean)
		}
		return err
	}
	return openPathInOS(clean)
}

func (a *App) ListDevices(adbPath string) ([]deviceInfo, error) {
	executable, err := scraper.ResolveADB(strings.TrimSpace(adbPath))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "devices")
	proc.HideWindow(cmd)
	output, err := cmd.CombinedOutput()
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
	plan, err := request.prepare()
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.shuttingDown {
		return 0, errors.New("the app is shutting down")
	}
	if a.active != nil {
		return 0, errors.New("a scrape is already running")
	}
	if a.retiming {
		return 0, errors.New("photo dates are being repaired; start again when that finishes")
	}
	if a.ctx == nil {
		return 0, errors.New("the app has not started")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.runID++
	run := &activeRun{
		id:      a.runID,
		serial:  strings.TrimSpace(request.Serial),
		adbPath: strings.TrimSpace(request.ADBPath),
		mode:    strings.TrimSpace(request.Mode),
		output:  strings.TrimSpace(request.Output),
		started: time.Now(),
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	a.active = run
	a.runOutput = strings.TrimSpace(request.Output)
	a.setTaskbar(taskbarIndeterminate, 0, 0)
	go a.run(ctx, plan, run)
	return run.id, nil
}

func (a *App) Stop() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return false
	}
	a.active.cancel()
	return true
}

func (a *App) TestAlert(mode string) error {
	notify, err := alert.New(mode)
	if err != nil {
		return err
	}
	notify.SetReport(func(message string) { a.emit(scraper.Event{Kind: "alert", Message: message}) })
	notify.Alert("This is a test alert from Little Taps.")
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

func (a *App) emit(event scraper.Event) {
	if a.emitEvent != nil {
		a.emitEvent(event)
	}
}

func (a *App) run(ctx context.Context, plan scraper.Plan, run *activeRun) {
	report := func(event scraper.Event) {
		event.RunID = run.id
		run.noteEvent(event)
		a.trackProgress(run, event)
		a.emit(event)
	}
	err := scraper.Execute(ctx, plan, scraper.Interaction{
		Report:          report,
		ConfirmExifTool: a.confirmExifTool,
		ConfirmMissingPhoto: func(ctx context.Context, photo scraper.MissingPhoto) (scraper.MissingPhotoAnswer, error) {
			return a.askMissingPhoto(ctx, run.id, photo, report)
		},
	})
	event := scraper.Event{RunID: run.id, Kind: "finished", Message: "Run completed"}
	switch {
	case ctx.Err() != nil:
		event.Kind, event.Message = "stopped", "Stopped by you"
		a.setTaskbar(taskbarNone, 0, 0)
	case err != nil:
		event.Kind, event.Message = "error", err.Error()
		event.Preflight = errors.Is(err, scraper.ErrPreflight)
		a.setTaskbar(taskbarError, 1, 1)
		a.flashAttention()
	default:
		a.setTaskbar(taskbarNone, 0, 0)
	}
	a.finishRun(run, event)
}

// trackProgress fills the taskbar button when an event says how far the run
// has to go. The item limit is a safety cap, not the amount of work, so
// without that the taskbar stays indeterminate.
func (a *App) trackProgress(run *activeRun, event scraper.Event) {
	if event.DaysTotal <= 0 {
		return
	}
	a.mu.Lock()
	run.daysDone, run.daysTotal = event.DaysDone, event.DaysTotal
	a.mu.Unlock()
	a.setTaskbar(taskbarNormal, uint64(event.DaysDone), uint64(event.DaysTotal))
}

// confirmExifTool asks in a native dialog whether ExifTool may write capture
// dates into saved photos the scraper could not date.
func (a *App) confirmExifTool(ctx context.Context, count int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	answer, err := wailsruntime.MessageDialog(a.ctx, wailsruntime.MessageDialogOptions{
		Type:  wailsruntime.QuestionDialog,
		Title: "Write photo dates with ExifTool?",
		Message: fmt.Sprintf("Little Taps could not write capture dates into %d saved photo(s), such as GIFs, so only their file times were set.\n\n"+
			"ExifTool is installed. Use it to write their capture dates?", count),
		Buttons:       []string{"Yes", "No"},
		DefaultButton: "Yes",
		CancelButton:  "No",
	})
	if err != nil {
		return false, err
	}
	return answer == "Yes", nil
}

// Stocktake lists what a save folder already holds, read from filenames.
func (a *App) Stocktake(mode, folder string) (scraper.Stocktake, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return scraper.Stocktake{}, errors.New("choose a save folder first")
	}
	return scraper.TakeStock(folder, scraper.Mode(mode))
}

// MoveIntoMonthFolders moves the scraper's files in folder into its month
// folders, 01 to 12. A run using the folder makes it fail.
func (a *App) MoveIntoMonthFolders(folder string) (scraper.Organized, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return scraper.Organized{}, errors.New("choose a save folder first")
	}
	return scraper.MoveIntoMonthFolders(folder)
}

// askMissingPhoto shows a question in the window and waits for
// AnswerMissingPhoto, or for the run to be stopped.
func (a *App) askMissingPhoto(ctx context.Context, runID int, photo scraper.MissingPhoto, report func(scraper.Event)) (scraper.MissingPhotoAnswer, error) {
	var serial, adbPath string
	question := &pendingQuestion{runID: runID, answer: make(chan scraper.MissingPhotoAnswer, 1)}
	a.mu.Lock()
	a.question = question
	if a.active != nil && a.active.id == runID {
		serial, adbPath = a.active.serial, a.active.adbPath
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.question == question {
			a.question = nil
		}
		a.mu.Unlock()
	}()
	if photo.Screenshot == "" && serial != "" && a.captureScreen != nil {
		capCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		data, err := a.captureScreen(capCtx, serial, adbPath)
		cancel()
		if err == nil && len(data) > 0 {
			photo.Screenshot = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	a.setTaskbar(taskbarPaused, 1, 1)
	a.flashAttention()
	report(scraper.Event{
		Kind:    "question",
		Message: fmt.Sprintf("The %s photo for %s (%s) did not download. Is it missing in the app?", photo.Side, photo.Date, photo.Time),
		Current: photo.Date,
		Photo:   &photo,
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case answer := <-question.answer:
		a.mu.Lock()
		var completed, total uint64
		if a.active != nil && a.active.id == runID {
			completed, total = uint64(a.active.daysDone), uint64(a.active.daysTotal)
		}
		a.mu.Unlock()
		if total > 0 {
			a.setTaskbar(taskbarNormal, completed, total)
		} else {
			a.setTaskbar(taskbarIndeterminate, 0, 0)
		}
		return answer, nil
	}
}

// RunDoctor checks tools, the device, and the app screen without starting a scrape.
func (a *App) RunDoctor(mode, serial, adbPath, profile string) doctorReport {
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
	defer cancel()
	report := doctorReport{Items: []doctorItem{}}
	err := scraper.Doctor(ctx, scraper.DoctorOptions{
		Mode:    scraper.Mode(strings.TrimSpace(mode)),
		Serial:  strings.TrimSpace(serial),
		ADBPath: strings.TrimSpace(adbPath),
		Profile: strings.TrimSpace(profile),
	}, func(event scraper.Event) {
		if item, ok := parseDoctorLine(event.Kind, event.Message); ok {
			report.Items = append(report.Items, item)
		}
	})
	if err != nil {
		report.OK = false
		report.Error = err.Error()
		return report
	}
	report.OK = true
	return report
}

func parseDoctorLine(kind, message string) (doctorItem, bool) {
	status := "ok"
	rest := message
	switch {
	case strings.HasPrefix(message, "OK"):
		status = "ok"
		rest = strings.TrimSpace(strings.TrimPrefix(message, "OK"))
	case strings.HasPrefix(message, "FAIL"):
		status = "fail"
		rest = strings.TrimSpace(strings.TrimPrefix(message, "FAIL"))
	case strings.HasPrefix(message, "WARN"):
		status = "warn"
		rest = strings.TrimSpace(strings.TrimPrefix(message, "WARN"))
	case kind == "warning":
		status = "warn"
	default:
		return doctorItem{}, false
	}
	label, detail, found := strings.Cut(rest, ":")
	if !found {
		return doctorItem{Status: status, Label: "Check", Detail: strings.TrimSpace(rest)}, true
	}
	item := doctorItem{Status: status, Label: strings.TrimSpace(label), Detail: strings.TrimSpace(detail)}
	if status == "fail" && strings.HasPrefix(item.Detail, scraper.WrongAppPrefix) {
		item.Action = "launch"
	}
	return item, true
}

// LaunchApp opens Small Wonder on the device. A run drives the screen itself,
// so it is refused while one is active.
func (a *App) LaunchApp(serial, adbPath string) error {
	if a.hasActiveRun() {
		return errors.New("a run is using the device")
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
	defer cancel()
	return scraper.LaunchApp(ctx, serial, adbPath)
}

// CaptureScreen captures a fresh PNG screenshot from the device as a data URL.
func (a *App) CaptureScreen(serial, adbPath string) (string, error) {
	capture := a.captureScreen
	if capture == nil {
		capture = scraper.CaptureScreen
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
	defer cancel()
	data, err := capture(ctx, serial, adbPath)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("device returned an empty screenshot")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}

// ReadRunPhoto returns a thumbnail of a photo the latest run saved, given its
// full path as the run reported it, as a data URL. Only files inside that
// run's save folder can be read.
func (a *App) ReadRunPhoto(file string) (string, error) {
	full, err := a.runFile(file)
	if err != nil {
		return "", err
	}
	if _, ok := previewMimeType(filepath.Ext(full)); !ok {
		return "", fmt.Errorf("unsupported preview file type: %s", filepath.Base(full))
	}
	data, err := a.thumbnails().thumbnail(context.Background(), full, 480, nil)
	if err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data), nil
}

// runFile checks that file, a full path a run reported, is inside the latest
// run's save folder.
func (a *App) runFile(file string) (string, error) {
	a.mu.Lock()
	folder := a.runOutput
	a.mu.Unlock()
	if folder == "" {
		return "", errors.New("no run has saved files yet")
	}
	full := filepath.Clean(strings.TrimSpace(file))
	if !filepath.IsAbs(full) {
		return "", errors.New("file path must be absolute")
	}
	rel, err := filepath.Rel(filepath.Clean(folder), full)
	if err != nil {
		return "", errors.New("file is not in the run's save folder")
	}
	return resolveInFolder(folder, rel)
}

func (a *App) thumbnails() *thumbCache {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.thumbs == nil {
		a.thumbs = newThumbCache(thumbCacheEntries)
	}
	return a.thumbs
}

// RevealRunFile selects a file the latest run reported, such as a saved
// photo or a no-photo note, in Explorer.
func (a *App) RevealRunFile(file string) error {
	full, err := a.runFile(file)
	if err != nil {
		return err
	}
	if _, err := os.Stat(full); err != nil {
		return err
	}
	return revealPathInOS(full)
}

// CopyText puts text on the clipboard.
func (a *App) CopyText(text string) error {
	if a.ctx == nil {
		return errors.New("the app has not started")
	}
	return wailsruntime.ClipboardSetText(a.ctx, text)
}

// CLICommand is the command line that runs the window's current form from
// the command-line scraper, for PowerShell.
func (a *App) CLICommand(request scrapeRequest) (string, error) {
	options, err := request.options()
	if err != nil {
		return "", err
	}
	program := "little-taps-cli.exe"
	if exe, err := os.Executable(); err == nil {
		// The CLI is built beside the desktop app, in build/bin.
		if sibling := filepath.Join(filepath.Dir(exe), program); fileExists(sibling) {
			program = sibling
		}
	}
	return cli.PowerShellCommand(program, cli.ScrapeArgs(options)), nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// ReadDiagnosticsScreenshot returns the device screenshot saved with a failed
// run's diagnostics as a data URL. dir must be one of the app's diagnostics
// folders.
func (a *App) ReadDiagnosticsScreenshot(dir string) (string, error) {
	root, err := scraper.AppDataDir()
	if err != nil {
		return "", err
	}
	diagRoot := filepath.Clean(filepath.Join(root, "diagnostics"))
	clean := filepath.Clean(strings.TrimSpace(dir))
	if rel, err := filepath.Rel(diagRoot, clean); err != nil || rel == "." || strings.Contains(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return "", errors.New("not a diagnostics folder")
	}
	full := filepath.Join(clean, "screen.png")
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxPreviewBytes {
		return "", errors.New("diagnostics screenshot cannot be shown")
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}

type activityResume struct {
	// Saved is how many photos for the date are already saved; a run
	// continues at the next one.
	Saved int `json:"saved"`
	// Problem says why a run for the date would refuse to start.
	Problem string `json:"problem,omitempty"`
}

// ActivityResume forecasts where an activity run for date would continue.
func (a *App) ActivityResume(folder, date, startTime string, monthFolders bool) activityResume {
	folder = strings.TrimSpace(folder)
	if folder == "" || strings.TrimSpace(date) == "" || strings.TrimSpace(startTime) == "" {
		return activityResume{}
	}
	saved, err := scraper.ActivityResume(folder, strings.TrimSpace(date), strings.TrimSpace(startTime), monthFolders)
	if err != nil {
		return activityResume{Problem: err.Error()}
	}
	return activityResume{Saved: saved}
}

// DeleteNoPhotoNote deletes a .no-photo.txt marker inside folder so a later run retries that photo.
func (a *App) DeleteNoPhotoNote(folder, relPath string) error {
	if a.hasActiveRun() {
		return errors.New("wait until the run ends before deleting a no-photo note")
	}
	full, err := resolveInFolder(folder, relPath)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(full), ".no-photo.txt") {
		return errors.New("only .no-photo.txt notes can be deleted here")
	}
	info, err := os.Stat(full)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("target is not a regular file")
	}
	return os.Remove(full)
}

// ReadMessages returns the text file of a day of the chat inside folder, whole or
// as far as a run got, for the Day tab.
func (a *App) ReadMessages(folder, relPath string) (string, error) {
	full, err := resolveInFolder(folder, relPath)
	if err != nil {
		return "", err
	}
	if !scraper.IsMessagesText(filepath.Base(full)) {
		return "", errors.New("only the text files of a messages run can be read here")
	}
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxMessagesBytes {
		return "", errors.New("the messages cannot be shown here; open the file instead")
	}
	data, err := os.ReadFile(full)
	return string(data), err
}

// RevealInExplorer opens the folder and selects the given saved file in Explorer.
func (a *App) RevealInExplorer(folder, relPath string) error {
	full, err := resolveInFolder(folder, relPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(full); err != nil {
		return err
	}
	return revealPathInOS(full)
}

// ClearTaskbarAlert clears a completed error highlight on the Windows taskbar when idle.
func (a *App) ClearTaskbarAlert() {
	if !a.hasActiveRun() {
		a.setTaskbar(taskbarNone, 0, 0)
	}
}

func resolveInFolder(folder, relPath string) (string, error) {
	base := strings.TrimSpace(folder)
	rel := strings.TrimSpace(relPath)
	if base == "" || rel == "" {
		return "", errors.New("folder and file path are required")
	}
	rel = filepath.FromSlash(rel)
	if filepath.IsAbs(rel) {
		return "", errors.New("file path must stay inside the save folder")
	}
	cleanBase := filepath.Clean(base)
	full := filepath.Clean(filepath.Join(cleanBase, rel))
	checked, err := filepath.Rel(cleanBase, full)
	if err != nil || checked == "." || checked == ".." || strings.HasPrefix(checked, ".."+string(filepath.Separator)) {
		return "", errors.New("file path escapes the save folder")
	}
	return full, nil
}

func previewMimeType(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".png":
		return "image/png", true
	case ".gif":
		return "image/gif", true
	default:
		return "", false
	}
}

// AnswerMissingPhoto answers the question the given run is waiting on.
func (a *App) AnswerMissingPhoto(runID int, answer string) error {
	reply := scraper.MissingPhotoAnswer(answer)
	switch reply {
	case scraper.PhotoMissingInApp, scraper.RetryMissingPhoto, scraper.StopOnMissingPhoto:
	default:
		return fmt.Errorf("unknown answer %q", answer)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.question == nil || a.question.runID != runID {
		return errors.New("no question is waiting for an answer")
	}
	a.question.answer <- reply
	a.question = nil
	return nil
}

// finishRun releases ownership before observers can request another run.
func (a *App) finishRun(run *activeRun, event scraper.Event) {
	defer close(run.done)
	run.cancel()
	run.noteEvent(event)
	if err := a.recordRun(run.record(event, time.Now())); err != nil {
		a.emit(scraper.Event{RunID: run.id, Kind: "warning", Message: "Could not save the run history: " + err.Error()})
	}
	a.mu.Lock()
	if a.active == run {
		a.active = nil
	}
	a.mu.Unlock()
	a.emit(event)
}
