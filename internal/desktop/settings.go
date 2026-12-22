//go:build desktop || bindings

package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"little-taps/internal/scraper"
)

const releaseSettingsFile = "settings.json"

var errSettingsDamaged = errors.New("the settings file is damaged")

func settingsFilePath() (string, error) {
	root, err := scraper.AppDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, settingsFile), nil
}

// readSettingsFile returns the saved settings, or fs.ErrNotExist when nothing
// has been saved. A development build starts from the release app's settings
// until it has saved its own.
func readSettingsFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && settingsFile != releaseSettingsFile {
		return os.ReadFile(filepath.Join(filepath.Dir(path), releaseSettingsFile))
	}
	return data, err
}

// readSettings returns the saved settings and every key in the file. The
// settings are the defaults when nothing is saved or the file cannot be used;
// only the second is an error.
func (a *App) readSettings() (appSettings, map[string]json.RawMessage, error) {
	fallback := a.defaultSettings()
	path, err := settingsFilePath()
	if err != nil {
		return fallback, nil, err
	}
	data, err := readSettingsFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fallback, nil, nil
	}
	if err != nil {
		return fallback, nil, err
	}
	var loaded appSettings
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fallback, nil, fmt.Errorf("%w: %v", errSettingsDamaged, err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return fallback, nil, fmt.Errorf("%w: %v", errSettingsDamaged, err)
	}
	return sanitizeSettings(loaded, fallback), keys, nil
}

func (a *App) LoadSettings() appSettings {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	settings, _, _ := a.readSettings()
	return settings
}

// CheckSettings reports why LoadSettings fell back to the defaults, if a saved
// file is there but could not be used.
func (a *App) CheckSettings() error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	_, _, err := a.readSettings()
	if errors.Is(err, errSettingsDamaged) {
		return fmt.Errorf("%w. The next save keeps it as %s.bad", err, settingsFile)
	}
	return err
}

// SaveSettings saves the window's form.
func (a *App) SaveSettings(settings appSettings) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.writeSettings(settings)
}

// writeSettings replaces the settings file. It keeps the window geometry and
// pane widths a form save leaves out, and any key this build does not know,
// so an older build does not drop a newer one's settings. The caller holds
// settingsMu.
func (a *App) writeSettings(settings appSettings) error {
	path, err := settingsFilePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	previous, keys, err := a.readSettings()
	if errors.Is(err, errSettingsDamaged) {
		if err := os.Rename(path, path+".bad"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if err != nil {
		// The file may be fine but unreadable for now, so do not replace it.
		return err
	}
	if settings.WindowWidth == 0 && settings.WindowHeight == 0 && !settings.WindowHasPos && !settings.WindowMaximized {
		settings.WindowWidth = previous.WindowWidth
		settings.WindowHeight = previous.WindowHeight
		settings.WindowX = previous.WindowX
		settings.WindowY = previous.WindowY
		settings.WindowHasPos = previous.WindowHasPos
		settings.WindowMaximized = previous.WindowMaximized
	}
	if settings.SetupWidth == 0 {
		settings.SetupWidth = previous.SetupWidth
	}
	if settings.SideWidth == 0 {
		settings.SideWidth = previous.SideWidth
	}
	data, err := encodeSettings(sanitizeSettings(settings, a.defaultSettings()), keys)
	if err != nil {
		return err
	}
	return replaceFile(path, data)
}

// encodeSettings writes settings as JSON along with the keys of previous that
// are not settings of this build.
func encodeSettings(settings appSettings, previous map[string]json.RawMessage) ([]byte, error) {
	known, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	merged := map[string]json.RawMessage{}
	for key, value := range previous {
		if !isSettingKey(key) {
			merged[key] = value
		}
	}
	if err := json.Unmarshal(known, &merged); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(merged, "", "  ")
	return append(data, '\n'), err
}

// isSettingKey matches keys as encoding/json does, ignoring case.
func isSettingKey(key string) bool {
	for _, field := range reflect.VisibleFields(reflect.TypeFor[appSettings]()) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if strings.EqualFold(name, key) {
			return true
		}
	}
	return false
}

// replaceFile writes data beside path and renames it into place, so a crash
// never leaves half a file.
func replaceFile(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}
