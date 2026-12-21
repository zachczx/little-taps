//go:build (desktop || bindings) && windows

package desktop

import (
	"os/exec"
	"path/filepath"
)

func openPathInOS(target string) error {
	return exec.Command("explorer.exe", filepath.Clean(target)).Start()
}
