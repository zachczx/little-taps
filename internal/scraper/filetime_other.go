//go:build !windows

package scraper

import (
	"os"
	"time"
)

// setAllFileTimes sets access and modification times; other systems do not
// let a program set the creation time.
func setAllFileTimes(file string, stamp time.Time) error {
	return os.Chtimes(file, stamp, stamp)
}
