//go:build bindings

package main

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
)

// Wails invokes this build to generate bindings, without a frontend or window.
func main() {
	if err := wails.Run(&options.App{Bind: []interface{}{&App{}}}); err != nil {
		fmt.Fprintln(os.Stderr, "Error generating desktop bindings:", err)
		os.Exit(1)
	}
}
