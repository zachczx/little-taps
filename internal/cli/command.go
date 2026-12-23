package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"little-taps/internal/scraper"
)

// ScrapeArgs is the command line that runs options from the CLI: the mode,
// each flag whose value differs from the default, and for activity and
// messages the date, or the month of a feed run. ParseScrapeArgs reads it back into the same options.
func ScrapeArgs(options scraper.Options) []string {
	defaults := scraper.DefaultOptions(options.Mode)
	args := []string{string(options.Mode)}
	text := func(name, value, fallback string) {
		if value != fallback {
			args = append(args, "--"+name+"="+value)
		}
	}
	number := func(name string, value, fallback int) {
		if value != fallback {
			args = append(args, "--"+name+"="+strconv.Itoa(value))
		}
	}
	flag := func(name string, value, fallback bool) {
		if value != fallback {
			args = append(args, "--"+name+"="+strconv.FormatBool(value))
		}
	}
	text("serial", options.Serial, defaults.Serial)
	text("adb", options.ADBPath, defaults.ADBPath)
	text("output", options.Output, defaults.Output)
	number("download-attempts", options.DownloadAttempts, defaults.DownloadAttempts)
	if options.Pace != defaults.Pace {
		args = append(args, "--pace="+strconv.FormatFloat(options.Pace, 'f', -1, 64))
	}
	text("photo-source", string(options.PhotoSource), string(defaults.PhotoSource))
	text("alert", options.Alert, defaults.Alert)
	flag("alert-photo", options.AlertPhoto, defaults.AlertPhoto)
	if options.StallAfter != defaults.StallAfter {
		args = append(args, "--stall-after="+formatDuration(options.StallAfter))
	}
	flag("month-folders", options.MonthFolders, defaults.MonthFolders)
	switch options.Mode {
	case scraper.ActivityMode:
		number("max-photos", options.MaxItems, defaults.MaxItems)
		if options.Feed {
			text("until", options.FeedUntil, defaults.FeedUntil)
			text("from", options.FeedFrom, defaults.FeedFrom)
			flag("check", options.FeedCheck, defaults.FeedCheck)
			flag("posts-only", options.FeedPosts, defaults.FeedPosts)
			args = append(args, "--feed", options.Month)
			break
		}
		text("start", options.StartTime, defaults.StartTime)
		args = append(args, options.Date)
	case scraper.AttendanceMode:
		text("profile", options.Profile, defaults.Profile)
		number("max-pages", options.MaxItems, defaults.MaxItems)
		text("until", options.Until, defaults.Until)
		flag("skip-weekends", options.SkipWeekends, defaults.SkipWeekends)
		flag("continue", options.Continue, defaults.Continue)
		flag("skip-holidays", options.SkipHolidays, defaults.SkipHolidays)
	case scraper.MessagesMode:
		number("max-files", options.MaxItems, defaults.MaxItems)
		flag("pictures", options.ChatPictures, defaults.ChatPictures)
		text("until", options.Until, defaults.Until)
		args = append(args, options.Date)
	}
	return args
}

// formatDuration writes whole minutes as 5m rather than 5m0s.
func formatDuration(d time.Duration) string {
	if d > 0 && d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

// PowerShellCommand joins a program and its arguments into one line for
// PowerShell, quoting each word that needs it.
func PowerShellCommand(program string, args []string) string {
	words := make([]string, 0, len(args)+1)
	quoted := quotePowerShell(program)
	if quoted != program {
		// A quoted program path is a string to PowerShell until it is invoked.
		quoted = "& " + quoted
	}
	words = append(words, quoted)
	for _, arg := range args {
		words = append(words, quotePowerShell(arg))
	}
	return strings.Join(words, " ")
}

// quotePowerShell single-quotes a word with spaces or characters PowerShell
// would read, doubling any single quote inside.
func quotePowerShell(word string) string {
	if word != "" && !strings.ContainsAny(word, " \t'\"`$&|;,(){}[]@#<>") {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", "''") + "'"
}
