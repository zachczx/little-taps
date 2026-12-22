//go:build desktop

package desktop

import (
	"errors"

	"little-taps/internal/alert"
)

// ValidateArgs accepts only the arguments a desktop launch passes, so console
// commands get a clear pointer to the CLI build instead of a window.
func ValidateArgs(args []string) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "gui" || alert.IsOpenLink(args[0]))) {
		return nil
	}
	return errors.New("open little-taps.exe without arguments for the desktop app; use little-taps-cli.exe for command-line commands")
}
