package scraper

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"little-taps/internal/alert"
)

func TestLateStamps(t *testing.T) {
	stamps, err := lateStamps([]string{
		"2026-12-15_190000_000.jpg", "2026-12-15_190001_001.jpg", // the later post
		"2026-12-15_180500_000.jpg", "2026-12-15_180501_001.jpg",
		"2026-12-15_180500_1000.jpg", // a second post at 18:05
		"2026-12-15_144600_000.jpg",
		"12/2026-12-15_180500_000.jpg",                           // also in its month folder
		"2026-12-16_170000_000.jpg", "2026-12-16_170001_001.jpg", // posted at the cutoff
		"2026-12-16_170100_000.jpg",
		"2026-12-17_165959_000.jpg", "2026-12-17_170000_001.jpg", "2026-12-17_170001_002.jpg", // runs past it
		"2026-12-17_180000_000.jpg",
		"2026-12-15_1830_sign-out.jpg", "notes.txt",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"2026-12-15_180500_000.jpg":  "2026-12-15 17:00:00",
		"2026-12-15_180501_001.jpg":  "2026-12-15 17:00:01",
		"2026-12-15_180500_1000.jpg": "2026-12-15 17:00:02",
		"2026-12-15_190000_000.jpg":  "2026-12-15 17:00:03",
		"2026-12-15_190001_001.jpg":  "2026-12-15 17:00:04",
		"2026-12-16_170100_000.jpg":  "2026-12-16 17:00:02",
		"2026-12-17_180000_000.jpg":  "2026-12-17 17:00:02",
	}
	for name, stamp := range stamps {
		if got := stamp.Format("2006-01-02 15:04:05"); got != want[name] {
			t.Errorf("%s = %s, want %q", name, got, want[name])
		}
	}
	if len(stamps) != len(want) {
		t.Errorf("%d late photos, want %d", len(stamps), len(want))
	}
}

// checkPhotoTimes checks both the capture date and the file time of photos.
func checkPhotoTimes(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	for name, clock := range want {
		file := filepath.Join(dir, name)
		captured, ok, err := ReadCaptureTime(file)
		if err != nil || !ok || captured.Format("15:04:05") != clock {
			t.Errorf("%s was captured at %v, %v, %v; want %s", name, captured, ok, err, clock)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.ModTime().In(captured.Location()).Format("15:04:05"); got != clock {
			t.Errorf("%s has file time %s, want %s", name, got, clock)
		}
	}
}

func TestActivityFeedDatesLatePostsInOrder(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{
		{date: "2026-12-02", clock: "13:23", title: "Friends", photos: 1},
		{date: "2026-11-17", clock: "19:10", title: "Evening", photos: 2},
		{date: "2026-11-17", clock: "18:05", title: "Origami", photos: 3},
		{date: "2026-11-17", clock: "14:52", title: "Words", photos: 1},
		{date: "2026-10-30", clock: "13:28", title: "Older", photos: 1},
	})
	output := t.TempDir()
	// The first run stops inside the 18:05 post; the second finishes it.
	if _, err := runFakeFeed(t, feed, output, "2026-11", 3); err != nil {
		t.Fatal(err)
	}
	checkPhotoTimes(t, output, map[string]string{
		"2026-11-17_180500_000.jpg": "17:00:00",
		"2026-11-17_191000_000.jpg": "17:00:01", "2026-11-17_191001_001.jpg": "17:00:02",
	})
	again := newFakeFeed(t, feed.posts)
	events, err := runFakeFeed(t, again, output, "2026-11", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "warning" {
			t.Errorf("warning: %s", event.Message)
		}
	}
	if again.downloads != 3 {
		t.Errorf("the second run downloaded %d photos, want 3", again.downloads)
	}
	want := map[string]string{
		"2026-11-17_145200_000.jpg": "14:52:00", "2026-11-17_145200_post.jpg": "14:52:00",
		// A post's picture has the time of its first photo.
		"2026-11-17_180500_post.jpg": "17:00:00", "2026-11-17_191000_post.jpg": "17:00:03",
		"2026-11-17_180500_000.jpg": "17:00:00", "2026-11-17_180501_001.jpg": "17:00:01", "2026-11-17_180502_002.jpg": "17:00:02",
		"2026-11-17_191000_000.jpg": "17:00:03", "2026-11-17_191001_001.jpg": "17:00:04",
	}
	checkPhotoTimes(t, output, want)
	// Repairing the dates from the filenames keeps them.
	if result, err := RetimeWithReport(context.Background(), output, nil); err != nil || result.Updated != 9 {
		t.Fatalf("retime = %+v, %v", result, err)
	}
	checkPhotoTimes(t, output, want)
}

// The app opens a picture for its preview once it is reported, and Windows does
// not replace an open file, so the day's dates are settled by then.
func TestALatePostIsReportedAfterTheDayIsInOrder(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{
		{date: "2026-12-02", clock: "13:23", title: "Friends", photos: 1},
		{date: "2026-11-17", clock: "19:10", title: "Evening", photos: 2},
		{date: "2026-11-17", clock: "18:05", title: "Origami", photos: 3},
		{date: "2026-10-30", clock: "13:28", title: "Older", photos: 1},
	})
	output := t.TempDir()
	if _, err := runFakeFeed(t, feed, output, "2026-11", 100); err != nil {
		t.Fatal(err)
	}
	// The pictures are saved again beside the photos, where the later post's
	// belongs after the earlier post's photos.
	for _, name := range shotNames(t, output) {
		if err := os.Remove(filepath.Join(output, name)); err != nil {
			t.Fatal(err)
		}
	}
	again := newFakeFeed(t, feed.posts)
	reported := 0
	report := func(event Event) {
		if !strings.HasPrefix(event.Message, "Saved the post ") {
			return
		}
		reported++
		files, err := filesIn(output)
		if err != nil {
			t.Error(err)
			return
		}
		stamps, err := lateStamps(files)
		if err != nil {
			t.Error(err)
			return
		}
		for name, want := range stamps {
			if info, err := os.Stat(filepath.Join(output, name)); err != nil || !info.ModTime().Equal(want) {
				t.Errorf("%s is not yet dated %s when %q is reported", name, want.Format("15:04:05"), event.Message)
			}
		}
	}
	adb := &adbClient{pace: 0.01, runFn: again.run, photoSource: RecompressedPhotos, report: report}
	notify, err := alert.New("off")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) {
		err = runActivityFeed(context.Background(), adb, &undatedPhotos{}, saveLayout{root: output}, "2026-11", "", "", false, true, 100, 1, notify, 0)
	})
	if err != nil || reported != 2 {
		t.Fatalf("%d posts reported, %v; want 2", reported, err)
	}
}

func TestRetimeOnePhotoPlacesItInItsDay(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"2026-12-15_180500_000.jpg", "2026-12-15_180501_001.jpg", "2026-12-15_190000_000.jpg"} {
		if err := os.WriteFile(filepath.Join(folder, name), encodeJPEG(t, color.RGBA{B: 200, A: 255}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string
	result, err := RetimeWithReport(context.Background(), filepath.Join(folder, "2026-12-15_190000_000.jpg"), func(line string) { lines = append(lines, line) })
	if err != nil || result.Updated != 1 || !strings.Contains(strings.Join(lines, "\n"), "17:00:02") {
		t.Fatalf("retime = %+v, %v, %v", result, err, lines)
	}
	checkPhotoTimes(t, folder, map[string]string{"2026-12-15_190000_000.jpg": "17:00:02"})
}

func TestUndatedPhotosSet(t *testing.T) {
	undated := &undatedPhotos{}
	first := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	undated.add("a.png", first)
	undated.set("a.png", first.Add(time.Second))
	undated.set("b.png", first)
	if len(undated.photos) != 2 || !undated.photos[0].stamp.Equal(first.Add(time.Second)) {
		t.Fatalf("undated photos = %+v", undated.photos)
	}
}
