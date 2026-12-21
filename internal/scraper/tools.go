package scraper

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// RequireTools reports an error for the first named tool missing from PATH.
func RequireTools(names ...string) error {
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("%s is required on PATH: %w", name, err)
		}
	}
	return nil
}

// ResolveADB finds adb from an explicit path, PATH or the Android SDK.
func ResolveADB(explicit string) (string, error) {
	if explicit != "" {
		resolved, err := exec.LookPath(explicit)
		if err != nil {
			return "", fmt.Errorf("--adb %q: %w", explicit, err)
		}
		return resolved, nil
	}
	if resolved, err := exec.LookPath("adb"); err == nil {
		return resolved, nil
	}
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")} {
		if root != "" {
			candidates = append(candidates, filepath.Join(root, "platform-tools", name))
		}
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidates = append(candidates, filepath.Join(localAppData, "Android", "Sdk", "platform-tools", name))
	}
	for _, candidate := range candidates {
		if resolved, err := exec.LookPath(candidate); err == nil {
			return resolved, nil
		}
	}
	return "", errors.New("adb not found on PATH or in the Android SDK; use --adb PATH")
}
