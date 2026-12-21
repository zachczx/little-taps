//go:build !windows

package scraper

import (
	"fmt"
	"time"
)

func setAllFileTimes(file string, stamp time.Time) error {
	return fmt.Errorf("retime requires Windows to set creation, access and modification times")
}
