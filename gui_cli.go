//go:build !desktop

package main

import (
	"errors"
	"os"
)

func runGUI() error {
	if len(os.Args) > 1 && os.Args[1] == "gui" {
		return errors.New("desktop window is not included in this CLI build; run wails build")
	}
	usage()
	return nil
}
