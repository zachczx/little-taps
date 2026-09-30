//go:build desktop && !bindings

package main

import (
	"errors"
	"os"
)

func main() {
	if err := validateDesktopArgs(os.Args[1:]); err != nil {
		showAlertPopup(err.Error())
		os.Exit(1)
	}
	if err := runGUI(); err != nil {
		showAlertPopup(err.Error())
		os.Exit(1)
	}
}

func validateDesktopArgs(args []string) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "gui") {
		return nil
	}
	return errors.New("open small-wonder-scraper.exe without arguments for the desktop app; use small-app-scraper.exe for command-line commands")
}
