//go:build desktop

package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"little-taps/internal/scraper"
)

func writeSettingsFixture(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(scraper.AppDataDirEnv, dir)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, settingsFile)
}

func TestSaveKeepsSettingsOfANewerBuild(t *testing.T) {
	path := writeSettingsFixture(t, settingsFile, `{"theme":"dark","windowMaximized":true,"fromTheFuture":{"a":[1,2]}}`)
	app := &App{}
	settings := app.LoadSettings()
	settings.Theme = themeLight
	settings.WindowMaximized = false
	settings.WindowWidth, settings.WindowHeight = 1400, 900
	if err := app.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["theme"] != "light" {
		t.Errorf("theme = %v, want light", saved["theme"])
	}
	if _, ok := saved["fromTheFuture"].(map[string]any); !ok {
		t.Errorf("an unknown setting was dropped: %s", data)
	}
	// A known setting left out because it is off must not come back.
	if _, ok := saved["windowMaximized"]; ok {
		t.Errorf("an old value of a known setting was kept: %s", data)
	}
}

func TestDamagedSettingsAreReportedAndKept(t *testing.T) {
	const damaged = `{"theme":"dark",`
	path := writeSettingsFixture(t, settingsFile, damaged)
	app := &App{}
	if err := app.CheckSettings(); err == nil {
		t.Fatal("a damaged file must be reported")
	}
	if err := app.SaveSettings(app.LoadSettings()); err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(path + ".bad"); err != nil || string(kept) != damaged {
		t.Fatalf("damaged file was not kept: %q, %v", kept, err)
	}
	if err := app.CheckSettings(); err != nil {
		t.Fatalf("settings are usable after a save: %v", err)
	}
}

func TestMissingSettingsAreNotAnError(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	if err := (&App{}).CheckSettings(); err != nil {
		t.Fatal(err)
	}
}

func TestUnreadableSettingsAreNotReplaced(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(scraper.AppDataDirEnv, dir)
	// A folder in the file's place cannot be read as a file.
	if err := os.Mkdir(filepath.Join(dir, settingsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	if app.CheckSettings() == nil {
		t.Error("an unreadable file must be reported")
	}
	if app.SaveSettings(app.defaultSettings()) == nil {
		t.Error("a save must fail rather than replace an unreadable file")
	}
}

func TestLogModeAndTipAreSaved(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	app := &App{}
	settings := app.LoadSettings()
	if settings.LogMode != logReadable || settings.NotificationTipDismissed {
		t.Fatalf("unexpected defaults: %+v", settings)
	}
	settings.LogMode = logVerbose
	settings.NotificationTipDismissed = true
	if err := app.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if loaded := app.LoadSettings(); loaded.LogMode != logVerbose || !loaded.NotificationTipDismissed {
		t.Fatalf("log view or tip was not saved: %+v", loaded)
	}
}
