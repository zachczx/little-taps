package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// checkShot fails unless a post's picture shows its avatar, at the post's top,
// and, for a whole post, reaches its comment icon, under the photos.
func checkShot(t *testing.T, file string, mark color.RGBA, whole bool) {
	t.Helper()
	img, err := decodeImage(file)
	if err != nil {
		t.Fatal(err)
	}
	count := func(x0, x1 int) int {
		rows := 0
		for y := range img.Bounds().Dy() {
			r, g, b, _ := img.At((x0+x1)/2, y).RGBA()
			near := func(got uint32, want uint8) bool { return max(int(got>>8), int(want))-min(int(got>>8), int(want)) < 12 }
			if near(r, mark.R) && near(g, mark.G) && near(b, mark.B) {
				rows++
			}
		}
		return rows
	}
	if got := count(30, 150); got < 115 {
		t.Errorf("%s shows %d of the 120 rows of the avatar", filepath.Base(file), got)
	}
	if got := count(1150, 1242); whole && got == 0 {
		t.Errorf("%s ends before the comment icon", filepath.Base(file))
	}
}

func TestActivityFeedPicturesEachPost(t *testing.T) {
	t.Parallel()
	// The post each picture is of, in sampleFeed. One has only text.
	want := map[string]int{
		"2026-11-17_180500_post.jpg": 2, "2026-11-17_145200_post.jpg": 3, "2026-11-17_145200_post-2.jpg": 4,
		"2026-11-16_125900_post.jpg": 5, "2026-11-03_130900_post.jpg": 6,
	}
	for _, overshoot := range []int{0, 20} {
		t.Run(fmt.Sprintf("overshoot %d", overshoot), func(t *testing.T) {
			t.Parallel()
			feed := newFakeFeed(t, sampleFeed())
			feed.overshoot = overshoot
			output := t.TempDir()
			events, err := runFakeFeed(t, feed, output, "2026-11", 100)
			if err != nil {
				t.Fatalf("%v\n%v", err, events)
			}
			names := shotNames(t, output)
			if len(names) != len(want) {
				t.Fatalf("pictures = %v", names)
			}
			for name, post := range want {
				checkShot(t, filepath.Join(output, name), feed.posts[post].mark(post), true)
			}
			checkPhotoTimes(t, output, map[string]string{"2026-11-16_125900_post.jpg": "12:59:00", "2026-11-17_180500_post.jpg": "17:00:00"})
			if last := events[len(events)-1]; last.Saved != 17 || !strings.Contains(last.Message, "Saved 5 post(s) as pictures") {
				t.Errorf("last event = %+v", last)
			}

			// A month saved without pictures gets them, and nothing is
			// downloaded again.
			for _, name := range names {
				if err := os.Remove(filepath.Join(output, name)); err != nil {
					t.Fatal(err)
				}
			}
			feed.offset = 0
			if _, err := runFakeFeed(t, feed, output, "2026-11", 100); err != nil {
				t.Fatal(err)
			}
			if got := shotNames(t, output); !slices.Equal(got, names) || feed.downloads != 17 {
				t.Fatalf("pictures = %v after %d downloads", got, feed.downloads)
			}
		})
	}
}

// A run for the pictures only opens no post, passes over pictures already saved,
// and leaves photos alone, whatever they are named or dated.
func TestActivityFeedSavesOnlyPictures(t *testing.T) {
	t.Parallel()
	output := t.TempDir()
	odd := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	photos := []string{"2026-11-17_110000_000.jpg", "2026-11-17_180500_000.jpg"}
	writePhotos(t, output, photos...)
	before := map[string][]byte{}
	for _, name := range photos {
		file := filepath.Join(output, name)
		if err := os.Chtimes(file, odd, odd); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = data
	}
	// The limit is for photos, so it does not end the run after one picture.
	run := func() ([]Event, *fakeFeed) {
		feed := newFakeFeed(t, sampleFeed())
		events, err := runFakeFeedOf(t, feed, output, "2026-11", "", "", true, 1)
		if err != nil {
			t.Fatalf("%v\n%v", err, events)
		}
		if feed.downloads != 0 {
			t.Errorf("downloaded %d photos", feed.downloads)
		}
		return events, feed
	}
	events, _ := run()
	if last := events[len(events)-1]; last.Saved != 5 || !strings.Contains(last.Message, "saved 5 post(s)") {
		t.Errorf("last event = %+v", last)
	}
	if shots := shotNames(t, output); len(shots) != 5 {
		t.Errorf("pictures = %v", shots)
	}
	if got := savedNames(t, output); !slices.Equal(got, photos) {
		t.Errorf("photos = %v", got)
	}
	for name, data := range before {
		file := filepath.Join(output, name)
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, data) || !info.ModTime().Equal(odd) {
			t.Errorf("%s was changed: %v, dated %v", name, err, info.ModTime())
		}
	}
	events, _ = run()
	if last := events[len(events)-1]; last.Saved != 0 {
		t.Errorf("a second run saved %d pictures", last.Saved)
	}
}

// A post with a lot of text does not fit under the pinned date. Its picture
// starts at its top, and its photos are saved as before.
func TestActivityFeedPicturesATallPost(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{
		{date: "2026-11-17", clock: "10:05", title: "Newsletter", photos: 9, text: 570},
		{date: "2026-11-17", clock: "10:00", title: "Words", photos: 2},
		{date: "2026-10-30", clock: "09:00", title: "Older", photos: 9},
	})
	output := t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil || feed.downloads != 11 {
		t.Fatalf("%v after %d downloads\n%v", err, feed.downloads, events)
	}
	checkShot(t, filepath.Join(output, "2026-11-17_100500_post.jpg"), feed.posts[0].mark(0), false)
	checkShot(t, filepath.Join(output, "2026-11-17_100000_post.jpg"), feed.posts[1].mark(1), true)
}

func TestAPictureThatFailsDoesNotStopTheRun(t *testing.T) {
	location, _ := singapore()
	var events []Event
	adb := &adbClient{runFn: func(context.Context, ...string) ([]byte, error) { return nil, errors.New("no screen") }, report: func(e Event) { events = append(events, e) }}
	run := &feedRun{adb: adb, layout: saveLayout{root: t.TempDir()}, minuteUse: map[string]int{}, ordinals: map[string]int{}}
	p, err := run.newOpenPost(feedPost{clock: "14:46", title: "Christmas"}, time.Date(2026, 12, 18, 0, 0, 0, 0, location))
	if err != nil {
		t.Fatal(err)
	}
	if err := run.saveShot(context.Background(), feedScreen{}, p); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != "warning" || !strings.Contains(events[0].Message, "no screen") {
		t.Fatalf("events = %+v", events)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run.saveShot(ctx, feedScreen{}, p); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled run went on: %v", err)
	}
}

func TestPicturesOfPostsAreFiledWithTheirPhotos(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "2026")
	writePhotos(t, folder, "2026-12-18_110000_000.jpg", "2026-12-18_110000_post.jpg", "2026-12-18_110000_post-2.jpg", "2026-12-19_090000_post.jpg", "2026-12-18_110000_poster.jpg", "2026-12-18_110000_post-1.jpg")
	stock, err := TakeStock(folder, ActivityMode)
	if err != nil {
		t.Fatal(err)
	}
	if len(stock.Activity) != 2 || stock.Activity[0].Photos != 1 || len(stock.Activity[0].Posts) != 2 || stock.Activity[1].Photos != 0 || len(stock.Activity[1].Posts) != 1 || stock.Other != 2 {
		t.Fatalf("stock = %+v", stock)
	}
	if first := filepath.Base(stock.Activity[0].Posts[0]); first != "2026-12-18_110000_post.jpg" {
		t.Errorf("the first post of the minute comes after %s", first)
	}
	moved, err := MoveIntoMonthFolders(folder)
	if err != nil || moved.Moved != 4 {
		t.Fatalf("moved = %+v, %v", moved, err)
	}
	// A run from an open photo counts the photos and passes over the pictures.
	if err := os.Remove(filepath.Join(folder, "2026-12-18_110000_poster.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(folder, "2026-12-18_110000_post-1.jpg")); err != nil {
		t.Fatal(err)
	}
	if saved, err := ActivityResume(folder, "2026-12-18", "11:00:00", true); err != nil || saved != 1 {
		t.Fatalf("resume after %d, %v", saved, err)
	}
}
