//go:build desktop && !bindings

// Little Taps desktop app. Wails builds this package from the
// repository root with the desktop tag; the CLI lives in cmd/little-taps-cli.
package main

import (
	"embed"
	"io/fs"
	"os"

	"little-taps/internal/alert"
	"little-taps/internal/desktop"
)

//go:embed all:frontend/dist
var embedded embed.FS

func main() {
	if err := desktop.ValidateArgs(os.Args[1:]); err != nil {
		alert.ShowPopup(err.Error())
		os.Exit(1)
	}
	assets, err := fs.Sub(embedded, "frontend/dist")
	if err == nil {
		err = desktop.Run(assets)
	}
	if err != nil {
		alert.ShowPopup(err.Error())
		os.Exit(1)
	}
}
