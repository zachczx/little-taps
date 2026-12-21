//go:build (desktop || bindings) && !windows

package desktop

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

func openPathInOS(target string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", target).Start()
	}
	return exec.Command("xdg-open", target).Start()
}

func revealPathInOS(target string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", target).Start()
	}
	return exec.Command("xdg-open", filepath.Dir(target)).Start()
}
