package scraper

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// AppDataDirEnv overrides the per-user data directory, mainly for tests.
const AppDataDirEnv = "SMALL_APP_SCRAPER_DATA_DIR"

// AppDataDir returns the per-user directory for settings, logs and diagnostics.
func AppDataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv(AppDataDirEnv)); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Small Wonder Scraper"), nil
}

type runRecorder struct {
	mu      sync.Mutex
	file    *os.File
	logPath string
	lines   []string
}

// logTimeFormat keeps milliseconds so the gaps between device steps can be measured.
const logTimeFormat = "2006-01-02 15:04:05.000"

func newRunRecorder(mode Mode) (*runRecorder, error) {
	recorder := &runRecorder{}
	root, err := AppDataDir()
	if err != nil {
		return recorder, err
	}
	logsDir := filepath.Join(root, "logs")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		return recorder, err
	}
	stamp := time.Now().Format("20060102-150405")
	file, err := os.CreateTemp(logsDir, fmt.Sprintf("%s-%s-*.log", stamp, mode))
	if err != nil {
		return recorder, err
	}
	recorder.file = file
	recorder.logPath = file.Name()
	recorder.appendLine(fmt.Sprintf("%s [info] Small Wonder Scraper %s run started", time.Now().Format(logTimeFormat), mode))
	return recorder, nil
}

func (r *runRecorder) LogPath() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.logPath
}

func (r *runRecorder) Record(event Event) {
	parts := []string{fmt.Sprintf("%s [%s] %s", time.Now().Format(logTimeFormat), event.Kind, event.Message)}
	if event.Current != "" {
		parts = append(parts, "current="+event.Current)
	}
	if event.Saved > 0 {
		parts = append(parts, fmt.Sprintf("saved=%d", event.Saved))
	}
	if event.File != "" {
		parts = append(parts, "file="+event.File)
	}
	r.mu.Lock()
	r.appendLine(strings.Join(parts, " | "))
	r.mu.Unlock()
}

// Trace writes a line to the log file only, not to the interfaces.
func (r *runRecorder) Trace(message string) {
	r.mu.Lock()
	r.appendLine(fmt.Sprintf("%s [timing] %s", time.Now().Format(logTimeFormat), message))
	r.mu.Unlock()
}

func (r *runRecorder) RecordError(err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	r.appendLine(fmt.Sprintf("%s [error] %s", time.Now().Format(logTimeFormat), err.Error()))
	r.mu.Unlock()
}

func (r *runRecorder) appendLine(line string) {
	r.lines = append(r.lines, line)
	if r.file != nil {
		_, _ = fmt.Fprintln(r.file, line)
	}
}

func (r *runRecorder) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
}

func (r *runRecorder) SaveDiagnostics(adb *adbClient, mode Mode, runErr error) (string, error) {
	root, err := AppDataDir()
	if err != nil {
		return "", err
	}
	diagRoot := filepath.Join(root, "diagnostics")
	if err := os.MkdirAll(diagRoot, 0o700); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405")
	diagDir, err := os.MkdirTemp(diagRoot, fmt.Sprintf("%s-%s-*", stamp, mode))
	if err != nil {
		return "", err
	}

	var notes []string
	if adb != nil {
		diagCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if uiXML, uiErr := adb.dumpUI(diagCtx); uiErr == nil && len(uiXML) > 0 {
			if writeErr := os.WriteFile(filepath.Join(diagDir, "ui.xml"), uiXML, 0o600); writeErr != nil {
				notes = append(notes, fmt.Sprintf("write ui.xml failed: %v", writeErr))
			} else if details, parseErr := parseGrid(uiXML); parseErr == nil && details.anrVisible {
				notes = append(notes, "ANR ('isn't responding') dialog detected in UI dump")
			}
		} else if uiErr != nil {
			notes = append(notes, fmt.Sprintf("UI dump failed: %v", uiErr))
		}
		if pngData, capErr := adb.screencap(diagCtx); capErr == nil && len(pngData) > 0 {
			if writeErr := os.WriteFile(filepath.Join(diagDir, "screen.png"), pngData, 0o600); writeErr != nil {
				notes = append(notes, fmt.Sprintf("write screen.png failed: %v", writeErr))
			}
		} else if capErr != nil {
			notes = append(notes, fmt.Sprintf("screenshot failed: %v", capErr))
		}
	}

	r.mu.Lock()
	lines := make([]string, len(r.lines))
	copy(lines, r.lines)
	r.mu.Unlock()
	if runErr != nil {
		lines = append(lines, fmt.Sprintf("%s [failure] %s", time.Now().Format(logTimeFormat), runErr.Error()))
	}
	for _, note := range notes {
		lines = append(lines, fmt.Sprintf("%s [diagnostics] %s", time.Now().Format(logTimeFormat), note))
	}
	if err := os.WriteFile(filepath.Join(diagDir, "run.log"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return diagDir, err
	}
	return diagDir, nil
}
