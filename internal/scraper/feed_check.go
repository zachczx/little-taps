package scraper

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
)

// feedCheck compares how many photos the feed's posts have with how many the
// save folder holds, day by day from the newest. It compares days rather than
// posts because photos saved from an open photo are not named for their post.
// Only the counts are compared: a photo saved twice can hide one not saved.
type feedCheck struct {
	first, last time.Time
	// next is the newest day not yet reported.
	next  time.Time
	saved map[string]int
	app   map[string]int
	emit  func(Event)
}

// newFeedCheck counts the photos saved in folder, before the feed is read.
func newFeedCheck(folder string, first, last time.Time, emit func(Event)) (*feedCheck, error) {
	stock, err := TakeStock(folder, ActivityMode)
	if err != nil {
		return nil, fmt.Errorf("count the saved photos: %w", err)
	}
	check := &feedCheck{first: first, last: last, next: last, saved: map[string]int{}, app: map[string]int{}, emit: emit}
	for _, day := range stock.Activity {
		// A photo both in its month folder and straight in the folder is one
		// photo.
		names := map[string]bool{}
		for _, file := range day.Files {
			names[path.Base(file)] = true
		}
		check.saved[day.Date] = len(names)
	}
	return check, nil
}

// checkFolder requires the folder to check to exist, so a mistyped one is not
// created and reported as missing every photo.
func checkFolder(folder string) error {
	info, err := os.Stat(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the save folder to check, %s, does not exist", folder)
	}
	if err != nil {
		return fmt.Errorf("the save folder to check cannot be read: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the save folder to check, %s, is not a folder", folder)
	}
	return nil
}

// add counts a post. The feed is read newest first, so every newer day is
// taken as complete; a day is reported again if a post of it is listed later,
// among older ones.
func (c *feedCheck) add(date time.Time, photos int) {
	c.reportAfter(date)
	day := date.Format("2006-01-02")
	c.app[day] += photos
	if date.After(c.next) && photos > 0 {
		c.report(day)
	}
}

// reportAfter reports the days after date that are not yet reported.
func (c *feedCheck) reportAfter(date time.Time) {
	for ; c.next.After(date) && !c.next.Before(c.first); c.next = c.next.AddDate(0, 0, -1) {
		c.report(c.next.Format("2006-01-02"))
	}
}

func (c *feedCheck) report(day string) {
	app, saved := c.app[day], c.saved[day]
	if app == 0 && saved == 0 {
		return
	}
	event := Event{Kind: "warning", Current: day}
	switch {
	case saved < app:
		event.Message = fmt.Sprintf("Missing photos on %s: %d of %d saved", day, saved, app)
	case saved > app:
		event.Message = fmt.Sprintf("More photos on %s than the app shows: %d saved, %d in the app", day, saved, app)
	default:
		event.Kind = "progress"
		event.Message = fmt.Sprintf("Checked %s: %d of %d saved", day, saved, app)
	}
	c.emit(event)
}

// summary says how the days read compare, and which days were not reached.
func (c *feedCheck) summary() string {
	days, photos, missing := 0, 0, 0
	var short, excess []string
	for date := c.last; date.After(c.next); date = date.AddDate(0, 0, -1) {
		day := date.Format("2006-01-02")
		app, saved := c.app[day], c.saved[day]
		if app == 0 && saved == 0 {
			continue
		}
		days++
		photos += app
		if saved < app {
			missing += app - saved
			short = append(short, fmt.Sprintf("%s (%d)", day, app-saved))
		} else if saved > app {
			excess = append(excess, fmt.Sprintf("%s (%d)", day, saved-app))
		}
	}
	text := fmt.Sprintf("Checked %s: %d photos in the app on %d day(s)", feedMonths(c.first, c.last), photos, days)
	if len(short) == 0 {
		text += ", none missing."
	} else {
		text += fmt.Sprintf(", %d missing: %s.", missing, strings.Join(short, ", "))
	}
	if len(excess) > 0 {
		text += fmt.Sprintf(" More saved than the app shows: %s.", strings.Join(excess, ", "))
	}
	if !c.next.Before(c.first) {
		text += fmt.Sprintf(" The feed ended there, so %s to %s was not checked.", c.first.Format("2006-01-02"), c.next.Format("2006-01-02"))
	}
	return text
}
