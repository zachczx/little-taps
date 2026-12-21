//go:build bindings

package main

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"

	"small-app-scraper/internal/desktop"
)

// Wails runs this build to generate frontend bindings for desktop.App,
// without a frontend or window.
func main() {
	if err := wails.Run(&options.App{Bind: []interface{}{&desktop.App{}}}); err != nil {
		fmt.Fprintln(os.Stderr, "Error generating desktop bindings:", err)
		os.Exit(1)
	}
}
