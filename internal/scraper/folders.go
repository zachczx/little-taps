package scraper

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"
)

// saveLayout decides which folder a photo for a date is saved in. With month
// folders on, a photo goes into a subfolder named for its month, 01 to 12,
// so the chosen folder is usually a year such as Photos/2026.
type saveLayout struct {
	root   string
	months bool
}

// dir is the folder a photo or note for date is saved in.
func (l saveLayout) dir(date time.Time) string {
	if !l.months {
		return l.root
	}
	return filepath.Join(l.root, date.Format("01"))
}

// lookIn lists the folders where a photo for date may already be saved:
// its month folder and the chosen folder itself, so photos saved before
// month folders were turned on are still found.
func (l saveLayout) lookIn(date time.Time) []string {
	if !l.months {
		return []string{l.root}
	}
	return []string{l.dir(date), l.root}
}

// outsideYear reports, with month folders on, a date that does not belong
// in a chosen folder named for a different year.
func (l saveLayout) outsideYear(date time.Time) error {
	if !l.months {
		return nil
	}
	if year := folderYear(l.root); year != 0 && date.Year() != year {
		return fmt.Errorf("%s is outside the %d folder; choose the %d folder for it", date.Format("2006-01-02"), year, date.Year())
	}
	return nil
}

// yearStart is 1 January of the year a chosen folder is named for, with
// month folders on, where outsideYear ends a run walking back in time. It
// is zero otherwise.
func (l saveLayout) yearStart(location *time.Location) time.Time {
	if !l.months {
		return time.Time{}
	}
	year := folderYear(l.root)
	if year == 0 {
		return time.Time{}
	}
	return time.Date(year, time.January, 1, 0, 0, 0, 0, location)
}

// yearEnd is 31 December of the year a chosen folder is named for, with month
// folders on, or zero.
func (l saveLayout) yearEnd(location *time.Location) time.Time {
	start := l.yearStart(location)
	if start.IsZero() {
		return start
	}
	return start.AddDate(1, 0, -1)
}

// folderYear is the year a folder is named for, such as 2026, or 0.
func folderYear(folder string) int {
	name := filepath.Base(filepath.Clean(folder))
	if len(name) != 4 || !allDigits(name) {
		return 0
	}
	year, err := strconv.Atoi(name)
	if err != nil || year < 1900 {
		return 0
	}
	return year
}

// monthFolderNumber is the month a folder named 01 to 12 is for, or 0.
func monthFolderNumber(name string) int {
	if len(name) != 2 || !allDigits(name) {
		return 0
	}
	month, _ := strconv.Atoi(name)
	if month < 1 || month > 12 {
		return 0
	}
	return month
}
