//go:build desktop

package desktop

import "errors"

// ValidateArgs accepts only the arguments a desktop launch passes, so console
// commands get a clear pointer to the CLI build instead of a window.
func ValidateArgs(args []string) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "gui") {
		return nil
	}
	return errors.New("open small-wonder-scraper.exe without arguments for the desktop app; use small-app-scraper.exe for command-line commands")
}
