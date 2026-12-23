package scraper

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"little-taps/internal/alert"
)

// checkFakeFeed runs a check and returns its messages from the first day
// reported, warnings marked with "! ". It fails if the check saved, opened
// or removed anything.
func checkFakeFeed(t *testing.T, feed *fakeFeed, folder, month, until, from string) []string {
	t.Helper()
	before := treeFiles(t, folder)
	var messages []string
	adb := &adbClient{pace: 0.01, runFn: func(ctx context.Context, args ...string) ([]byte, error) {
		if cmd := strings.Join(args, " "); strings.HasPrefix(cmd, "shell input tap ") || args[0] == "pull" {
			t.Errorf("a check ran %q", cmd)
		}
		return feed.run(ctx, args...)
	}, report: func(e Event) {
		if e.Kind == "warning" {
			messages = append(messages, "! "+e.Message)
		} else if strings.HasPrefix(e.Message, "Checked ") {
			messages = append(messages, e.Message)
		}
	}}
	notify, err := alert.New("off")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) {
		err = runActivityFeed(context.Background(), adb, &undatedPhotos{}, saveLayout{root: folder}, month, until, from, true, false, 1, 1, notify, 0)
	})
	if err != nil {
		t.Fatalf("check: %v\n%v", err, messages)
	}
	if after := treeFiles(t, folder); !slices.Equal(after, before) {
		t.Fatalf("the check changed the folder from %v to %v", before, after)
	}
	return messages
}

func treeFiles(t *testing.T, folder string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(folder, func(file string, entry os.DirEntry, err error) error {
		files = append(files, file)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func writePhotos(t *testing.T, folder string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// classicNames are the names an activity run from an open photo gives.
func classicNames(date string, count int) []string {
	var names []string
	for i := range count {
		names = append(names, fmt.Sprintf("%s_1100%02d_%03d.jpg", date, i, i))
	}
	return names
}

func TestFeedCheckMatchesWhatAFeedRunSaved(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	folder := t.TempDir()
	if _, err := runFakeFeed(t, feed, folder, "2026-11", 100); err != nil {
		t.Fatal(err)
	}
	feed.offset = 0
	want := []string{
		"Checked 2026-11-17: 13 of 13 saved",
		"Checked 2026-11-03: 4 of 4 saved",
		"Checked November 2026: 17 photos in the app on 2 day(s), none missing.",
	}
	if got := checkFakeFeed(t, feed, folder, "2026-11", "", ""); !slices.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFeedCheckReportsDifferences(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	// Two of the 13 photos of 17 November are missing, one of the 11 is in
	// both folders, and one day has a photo but no post.
	names := classicNames("2026-11-17", 11)
	writePhotos(t, folder, names[:6]...)
	writePhotos(t, filepath.Join(folder, "11"), names[5:]...)
	writePhotos(t, folder, classicNames("2026-11-10", 1)...)
	writePhotos(t, folder, classicNames("2026-11-03", 5)...)
	// Days outside the month are left out.
	writePhotos(t, folder, classicNames("2026-12-02", 7)...)
	writePhotos(t, folder, classicNames("2026-10-30", 7)...)
	for _, overshoot := range []int{0, 20} {
		feed := newFakeFeed(t, sampleFeed())
		feed.overshoot = overshoot
		want := []string{
			"! Missing photos on 2026-11-17: 11 of 13 saved",
			"! More photos on 2026-11-10 than the app shows: 1 saved, 0 in the app",
			"! More photos on 2026-11-03 than the app shows: 5 saved, 4 in the app",
			"Checked November 2026: 17 photos in the app on 3 day(s), 2 missing: 2026-11-17 (2). More saved than the app shows: 2026-11-10 (1), 2026-11-03 (1).",
		}
		if got := checkFakeFeed(t, feed, folder, "2026-11", "", ""); !slices.Equal(got, want) {
			t.Fatalf("overshoot %d: got\n%s\nwant\n%s", overshoot, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

func TestFeedCheckCountsRepeatedPostsOnce(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	writePhotos(t, folder, classicNames("2026-10-19", 4)...)
	writePhotos(t, folder, classicNames("2026-10-27", 1)...)
	want := []string{
		"! Missing photos on 2026-10-30: 0 of 1 saved",
		// The post of 27 October is listed below those of September.
		"! More photos on 2026-10-27 than the app shows: 1 saved, 0 in the app",
		"Checked 2026-10-19: 4 of 4 saved",
		"! Missing photos on 2026-10-16: 0 of 1 saved",
		"! Missing photos on 2026-10-01: 0 of 2 saved",
		"Checked 2026-10-27: 1 of 1 saved",
		"Checked October 2026: 9 photos in the app on 5 day(s), 4 missing: 2026-10-30 (1), 2026-10-16 (1), 2026-10-01 (2).",
	}
	if got := checkFakeFeed(t, newFakeFeed(t, repeatingFeed()), folder, "2026-10", "", ""); !slices.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFeedCheckFromADate(t *testing.T) {
	t.Parallel()
	want := []string{
		"! Missing photos on 2026-11-03: 0 of 4 saved",
		"Checked November 2026: 4 photos in the app on 1 day(s), 4 missing: 2026-11-03 (4).",
	}
	if got := checkFakeFeed(t, newFakeFeed(t, sampleFeed()), t.TempDir(), "2026-11", "", "2026-11-16"); !slices.Equal(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestFeedCheckFromTheDayOnScreen(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	// The run does not read 17 November, so it must not report its photo.
	writePhotos(t, folder, classicNames("2026-11-17", 1)...)
	feed := newFakeFeed(t, longFeed())
	feed.offset = feed.tops[6] - fakeBand
	want := []string{
		"! Missing photos on 2026-11-03: 0 of 4 saved",
		"Checked November 2026: 4 photos in the app on 1 day(s), 4 missing: 2026-11-03 (4). The run started from 2026-11-03, the newest date on screen, so any newer posts of November 2026 were not read.",
	}
	if got := checkFakeFeed(t, feed, folder, "2026-11", "", ""); !slices.Equal(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestFeedCheckOfSeveralMonths(t *testing.T) {
	t.Parallel()
	want := []string{
		"! Missing photos on 2026-12-18: 0 of 2 saved",
		"! Missing photos on 2026-12-02: 0 of 1 saved",
		"! Missing photos on 2026-11-17: 0 of 13 saved",
		"! Missing photos on 2026-11-03: 0 of 4 saved",
		"Checked November 2026 to December 2026: 20 photos in the app on 4 day(s), 20 missing: 2026-12-18 (2), 2026-12-02 (1), 2026-11-17 (13), 2026-11-03 (4).",
	}
	feed := newFakeFeed(t, longFeed())
	feed.offset = feed.tops[7]
	if got := checkFakeFeed(t, feed, t.TempDir(), "2026-12", "2026-11", ""); !slices.Equal(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestFeedCheckSaysWhichDaysTheFeedDidNotReach(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	writePhotos(t, folder, classicNames("2026-10-30", 3)...)
	// The feed does not go back to this day, so it cannot be compared.
	writePhotos(t, folder, classicNames("2026-10-05", 2)...)
	want := []string{
		"Checked 2026-10-30: 3 of 3 saved",
		"Checked October 2026: 3 photos in the app on 1 day(s), none missing. The feed ended there, so 2026-10-01 to 2026-10-29 was not checked.",
	}
	if got := checkFakeFeed(t, newFakeFeed(t, sampleFeed()), folder, "2026-10", "", ""); !slices.Equal(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestFeedCheckNeedsAnExistingFolderAndAFeedRun(t *testing.T) {
	t.Setenv(AppDataDirEnv, t.TempDir())
	options := DefaultOptions(ActivityMode)
	options.Feed, options.FeedCheck, options.Month, options.Alert = true, true, "2026-11", "off"
	options.Output = filepath.Join(t.TempDir(), "mistyped")
	plan, err := Prepare(options)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(context.Background(), plan, Interaction{}); err == nil || !strings.Contains(err.Error(), "save folder to check") {
		t.Fatalf("err = %v, want the missing folder", err)
	}
	if _, err := os.Stat(options.Output); !os.IsNotExist(err) {
		t.Fatalf("the check created the folder: %v", err)
	}
	options.Feed, options.Date = false, "2026-11-17"
	if _, err := Prepare(options); err == nil {
		t.Fatal("a check without a feed run must fail")
	}
}
