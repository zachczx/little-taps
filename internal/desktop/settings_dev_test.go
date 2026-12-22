//go:build desktop && dev

package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDevBuildLeavesReleaseSettingsAlone(t *testing.T) {
	const release = `{"theme":"dark"}`
	path := writeSettingsFixture(t, releaseSettingsFile, release)
	app := &App{}
	settings := app.LoadSettings()
	if settings.Theme != themeDark {
		t.Fatalf("a dev build should start from the release settings, got %q", settings.Theme)
	}
	settings.Theme = themeLight
	if err := app.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(filepath.Dir(path), releaseSettingsFile))
	if err != nil || string(kept) != release {
		t.Fatalf("release settings changed: %q, %v", kept, err)
	}
	if got := app.LoadSettings().Theme; got != themeLight {
		t.Fatalf("dev theme = %q, want light", got)
	}
}
