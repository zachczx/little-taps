package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"little-taps/internal/scraper"
)

func TestScrapeArgsRoundTrip(t *testing.T) {
	attendance := scraper.DefaultOptions(scraper.AttendanceMode)
	attendance.Serial = "emulator-5556"
	attendance.Output = `C:\Users\me\Pictures\Little Taps\Attendance\2026`
	attendance.Until = "2026-01-05"
	attendance.SkipWeekends = false
	attendance.Continue = true
	attendance.AlertPhoto = true
	attendance.MonthFolders = true
	attendance.Pace = 1.5
	attendance.StallAfter = 5 * time.Minute
	attendance.Profile = "pixel8pro"
	attendance.MaxItems = 250

	activity := scraper.DefaultOptions(scraper.ActivityMode)
	activity.Date = "2026-12-18"
	activity.StartTime = "09:30:00"
	activity.PhotoSource = scraper.RecompressedPhotos
	activity.StallAfter = 0
	activity.Alert = "off"

	feed := scraper.DefaultOptions(scraper.ActivityMode)
	feed.Feed, feed.Month, feed.MaxItems, feed.MonthFolders = true, "2026-11", 2000, true
	resumed := feed
	resumed.FeedFrom = "2026-11-17"
	several := feed
	several.FeedUntil = "2026-09"
	check := feed
	check.FeedCheck = true
	posts := feed
	posts.FeedPosts = true

	messages := scraper.DefaultOptions(scraper.MessagesMode)
	messages.Date, messages.Until, messages.MaxItems, messages.MonthFolders = "2026-12-01", "2026-12-20", 30, true

	for _, options := range []scraper.Options{messages, attendance, activity, feed, resumed, several, check, posts, scraper.DefaultOptions(scraper.AttendanceMode)} {
		args := ScrapeArgs(options)
		parsed, _, err := ParseScrapeArgs(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !reflect.DeepEqual(parsed, options) {
			t.Fatalf("round trip changed options:\nargs   %v\nbefore %+v\nafter  %+v", args, options, parsed)
		}
	}
	if args := ScrapeArgs(scraper.DefaultOptions(scraper.AttendanceMode)); len(args) != 1 {
		t.Fatalf("default options should need no flags, got %v", args)
	}
}

func TestPowerShellCommandQuotesWordsThatNeedIt(t *testing.T) {
	got := PowerShellCommand(`C:\Program Files\Scraper\little-taps-cli.exe`, []string{
		"attendance", `--output=C:\Users\me\Pictures\Kid's photos`, "--until=2026-01-05",
	})
	want := `& 'C:\Program Files\Scraper\little-taps-cli.exe' attendance '--output=C:\Users\me\Pictures\Kid''s photos' --until=2026-01-05`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := PowerShellCommand("little-taps-cli.exe", []string{"activity", "2026-12-18"}); strings.Contains(got, "'") {
		t.Fatalf("plain words need no quotes: %s", got)
	}
}
