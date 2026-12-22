// Command little-taps-cli is the command-line scraper. It builds with Go
// alone; the desktop app is built from the repository root with Wails.
package main

import (
	"os"

	"little-taps/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		cli.PrintError(err)
		os.Exit(1)
	}
}
