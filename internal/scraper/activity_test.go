package scraper

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"little-taps/internal/alert"
)

// runFakeActivity saves photos from the one open in feed's viewer.
func runFakeActivity(t *testing.T, feed *fakeFeed, output string) ([]Event, error) {
	t.Helper()
	var events []Event
	adb := &adbClient{pace: 0.01, runFn: feed.run, photoSource: RecompressedPhotos, report: func(e Event) { events = append(events, e) }}
	notify, err := alert.New("off")
	if err != nil {
		t.Fatal(err)
	}
	start, err := ParseActivityStart("2026-11-17", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) {
		err = runActivity(context.Background(), adb, &undatedPhotos{}, saveLayout{root: output}, start, 100, 1, notify, 0, nil)
	})
	return events, err
}

func countWarnings(events []Event) int {
	n := 0
	for _, event := range events {
		if event.Kind == "warning" {
			n++
		}
	}
	return n
}

// Every photo of the post is saved, also those identical to the one before,
// and the run ends at the last one.
func TestActivitySavesPhotosRepeatedInAPost(t *testing.T) {
	t.Parallel()
	// Three in a row would have ended the run before.
	post := fakePost{date: "2026-11-17", clock: "18:05", photos: 9, repeats: []int{2, 5, 6, 8}}
	for _, saved := range []int{0, 2} {
		t.Run(fmt.Sprintf("%d saved before", saved), func(t *testing.T) {
			t.Parallel()
			feed := newFakeFeed(t, []fakePost{post})
			feed.viewer, feed.photo, feed.loseEvery = true, saved, 4
			output := t.TempDir()
			for i := range saved {
				name := filepath.Join(output, fmt.Sprintf("2026-11-17_1100%02d_%03d.jpg", i, i))
				if err := os.WriteFile(name, encodeJPEG(t, post.colour(0, i)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			events, err := runFakeActivity(t, feed, output)
			if err != nil {
				t.Fatalf("run: %v\n%v", err, events)
			}
			if got := savedNames(t, output); len(got) != 9 || feed.downloads != 9-saved {
				t.Fatalf("%d photos after %d downloads, want 9: %v", len(got), feed.downloads, got)
			}
			identical := 0
			for _, event := range events {
				if strings.Contains(event.Message, "is identical to photo") {
					identical++
				}
			}
			if identical != 4 || countWarnings(events) != 0 {
				t.Fatalf("%d identical photos reported and %d warnings, want 4 and 0\n%v", identical, countWarnings(events), events)
			}
			for i := range 9 {
				img, err := decodeImage(filepath.Join(output, fmt.Sprintf("2026-11-17_1100%02d_%03d.jpg", i, i)))
				if err != nil {
					t.Fatal(err)
				}
				want := int(post.colour(0, i).G)
				if got := int(color.RGBAModel.Convert(img.At(0, 0)).(color.RGBA).G); got < want-2 || got > want+2 {
					t.Errorf("photo %d has green %d, want %d", i+1, got, want)
				}
			}
		})
	}
}

// A run started on the last saved photo does not save it again.
func TestActivityStartedOnTheLastSavedPhoto(t *testing.T) {
	t.Parallel()
	post := fakePost{date: "2026-11-17", clock: "18:05", photos: 3}
	feed := newFakeFeed(t, []fakePost{post})
	feed.viewer = true
	output := t.TempDir()
	if err := os.WriteFile(filepath.Join(output, "2026-11-17_110000_000.jpg"), encodeJPEG(t, post.colour(0, 0)), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := runFakeActivity(t, feed, output)
	if err != nil {
		t.Fatalf("run: %v\n%v", err, events)
	}
	if got := savedNames(t, output); len(got) != 3 || countWarnings(events) != 1 {
		t.Fatalf("%d photos and %d warnings, want 3 and 1\n%v", len(got), countWarnings(events), events)
	}
}

// Without page numbers a repeated photo is still left out, but not silently.
func TestActivityWarnsAboutPhotosLeftOut(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{{date: "2026-11-17", clock: "18:05", photos: 4, repeats: []int{2}}})
	feed.viewer, feed.hidePages, feed.quiet = true, true, true
	output := t.TempDir()
	events, err := runFakeActivity(t, feed, output)
	if err != nil {
		t.Fatalf("run: %v\n%v", err, events)
	}
	// One warning for the repeated photo and two at the end of the post.
	if got := savedNames(t, output); len(got) != 3 || countWarnings(events) != 3 {
		t.Fatalf("%d photos and %d warnings, want 3 and 3\n%v", len(got), countWarnings(events), events)
	}
}

// A viewer that stops moving ends the run instead of saving the photo on show
// again and again.
func TestActivityStopsWhenTheViewerIsStuck(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{{date: "2026-11-17", clock: "18:05", photos: 4}})
	feed.viewer, feed.loseEvery = true, 1
	output := t.TempDir()
	events, err := runFakeActivity(t, feed, output)
	if err == nil || !strings.Contains(err.Error(), "did not move to the next photo") {
		t.Fatalf("run: %v\n%v", err, events)
	}
	if feed.downloads != 1 {
		t.Fatalf("%d downloads, want 1", feed.downloads)
	}
}
