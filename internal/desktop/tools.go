//go:build desktop || bindings

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"small-app-scraper/internal/scraper"
)

// photoInfo describes a saved photo for the photo viewer. Captured is the
// EXIF capture time as Singapore wall-clock text, or "" when the photo has
// none.
type photoInfo struct {
	Bytes    int64  `json:"bytes"`
	Modified string `json:"modified"`
	Captured string `json:"captured"`
}

// PhotoInfo returns the size, file time and EXIF capture time of a photo
// inside a save folder.
func (a *App) PhotoInfo(folder, path string) (photoInfo, error) {
	full, err := resolveInFolder(folder, path)
	if err != nil {
		return photoInfo{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return photoInfo{}, err
	}
	if !info.Mode().IsRegular() {
		return photoInfo{}, errors.New("not a regular file")
	}
	result := photoInfo{Bytes: info.Size(), Modified: info.ModTime().Format("2006-01-02 15:04:05")}
	if stamp, ok, err := scraper.ReadCaptureTime(full); err == nil && ok {
		result.Captured = stamp.Format("2006-01-02 15:04:05")
	}
	return result, nil
}

// tapOverlay is what the preflight card draws over a device screenshot.
type tapOverlay struct {
	Targets []scraper.TapTarget `json:"targets"`
	Width   int                 `json:"width"`
	Height  int                 `json:"height"`
}

// TapTargets lists the points a run in mode would tap with profile.
func (a *App) TapTargets(mode, profile string) (tapOverlay, error) {
	targets, width, height, err := scraper.TapTargets(scraper.Mode(strings.TrimSpace(mode)), strings.TrimSpace(profile))
	if err != nil {
		return tapOverlay{}, err
	}
	return tapOverlay{Targets: targets, Width: width, Height: height}, nil
}

// RetimeFolder sets the capture dates and file times of every photo in a
// save folder from its filename. It refuses while a run is active, and a run
// cannot start while it works.
func (a *App) RetimeFolder(folder string) (scraper.RetimeResult, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return scraper.RetimeResult{}, errors.New("choose a save folder first")
	}
	info, err := os.Stat(folder)
	if err != nil {
		return scraper.RetimeResult{}, err
	}
	if !info.IsDir() {
		return scraper.RetimeResult{}, errors.New("the save folder is not a folder")
	}
	a.mu.Lock()
	if a.active != nil {
		a.mu.Unlock()
		return scraper.RetimeResult{}, errors.New("stop the run before repairing photo dates")
	}
	if a.retiming {
		a.mu.Unlock()
		return scraper.RetimeResult{}, errors.New("photo dates are already being repaired")
	}
	a.retiming = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.retiming = false
		a.mu.Unlock()
	}()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return scraper.RetimeWithReport(ctx, folder, nil)
}

// runRecord is one finished run, kept so a fresh window can show the last
// runs instead of an empty monitor.
type runRecord struct {
	Mode           string `json:"mode"`
	Output         string `json:"output"`
	Started        string `json:"started"`
	Seconds        int    `json:"seconds"`
	Status         string `json:"status"`
	Message        string `json:"message"`
	Saved          int    `json:"saved"`
	Retries        int    `json:"retries"`
	Warnings       int    `json:"warnings"`
	LogFile        string `json:"logFile,omitempty"`
	DiagnosticsDir string `json:"diagnosticsDir,omitempty"`
}

const maxRecentRuns = 10

func recentRunsPath() (string, error) {
	dir, err := scraper.AppDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "recent-runs.json"), nil
}

// RecentRuns returns up to the last ten finished runs, newest first.
func (a *App) RecentRuns() []runRecord {
	path, err := recentRunsPath()
	if err != nil {
		return []runRecord{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return []runRecord{}
	}
	var runs []runRecord
	if err := json.Unmarshal(data, &runs); err != nil || runs == nil {
		return []runRecord{}
	}
	if len(runs) > maxRecentRuns {
		runs = runs[:maxRecentRuns]
	}
	return runs
}

// maxRunLogBytes bounds how much of a run log the window shows.
const maxRunLogBytes = 512 << 10

// ReadRunLog returns the text of a past run's log, or its end when the log is
// long. Only logs named in the run history can be read.
func (a *App) ReadRunLog(file string) (string, error) {
	if file == "" || !slices.ContainsFunc(a.RecentRuns(), func(run runRecord) bool { return run.LogFile == file }) {
		return "", errors.New("that log is not in the run history")
	}
	log, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("the log file no longer exists")
	}
	if err != nil {
		return "", err
	}
	defer log.Close()
	info, err := log.Stat()
	if err != nil {
		return "", err
	}
	start := max(0, info.Size()-maxRunLogBytes)
	data, err := io.ReadAll(io.NewSectionReader(log, start, maxRunLogBytes))
	if err != nil {
		return "", err
	}
	if start > 0 {
		// The cut can land inside a line; start at the next whole one.
		if _, rest, found := bytes.Cut(data, []byte("\n")); found {
			data = rest
		}
		return "… earlier lines are in the log file\n" + string(data), nil
	}
	return string(data), nil
}

// recordRun puts a finished run at the front of the history file.
func (a *App) recordRun(record runRecord) error {
	path, err := recentRunsPath()
	if err != nil {
		return err
	}
	a.historyMu.Lock()
	defer a.historyMu.Unlock()
	runs := append([]runRecord{record}, a.RecentRuns()...)
	if len(runs) > maxRecentRuns {
		runs = runs[:maxRecentRuns]
	}
	data, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

// noteRunEvent counts what a run did, for its history record.
func (run *activeRun) noteEvent(event scraper.Event) {
	switch event.Kind {
	case "saved":
		run.saved++
	case "retry":
		run.retries++
	case "warning", "alert":
		run.warnings++
	}
	if event.LogFile != "" {
		run.logFile = event.LogFile
	}
	if event.DiagnosticsDir != "" {
		run.diagnosticsDir = event.DiagnosticsDir
	}
}

func (run *activeRun) record(final scraper.Event, now time.Time) runRecord {
	return runRecord{
		Mode:           run.mode,
		Output:         run.output,
		Started:        run.started.Format(time.RFC3339),
		Seconds:        int(now.Sub(run.started).Round(time.Second) / time.Second),
		Status:         final.Kind,
		Message:        final.Message,
		Saved:          run.saved,
		Retries:        run.retries,
		Warnings:       run.warnings,
		LogFile:        run.logFile,
		DiagnosticsDir: run.diagnosticsDir,
	}
}
