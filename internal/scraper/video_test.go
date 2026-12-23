package scraper

import (
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeVideo is the smallest file checkVideo takes for a whole video.
func fakeVideo(seed byte) []byte {
	box := func(name string, content []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(8+len(content)))
		return append(append(out, name...), content...)
	}
	media := make([]byte, 4000)
	for i := range media {
		media[i] = seed
	}
	return slices.Concat(box("ftyp", []byte("mp42")), box("mdat", media), box("moov", []byte("index")))
}

// onVideo says whether the item on show is a video.
func (f *fakeFeed) onVideo() bool {
	return (f.viewer || f.player) && slices.Contains(f.posts[f.post].videos, f.photo)
}

// saveVideo starts a download as the app does: into its own folder first.
func (f *fakeFeed) saveVideo() {
	f.saveTaps++
	if f.videoFault == "nothing" {
		return
	}
	f.downloads++
	name := fmt.Sprintf("17809_%d_%d.mp4", f.post, f.photo)
	if f.viewer {
		name = fmt.Sprintf("%d.mp4", 1000+f.downloads)
	}
	f.arriving, f.arrived = path.Join(appDownloadDir, name), 0
}

// listVideos lists the videos on the device, after more of one has arrived.
func (f *fakeFeed) listVideos() string {
	if f.modified == nil {
		f.modified = map[string]int64{}
	}
	if f.arriving != "" {
		data := fakeVideo(byte(f.post*10 + f.photo))
		f.arrived = min(f.arrived+1000, len(data))
		if f.videoFault == "cut" {
			f.arrived = min(f.arrived, len(data)/2)
		}
		f.pictures[f.arriving] = data[:f.arrived]
		f.modified[f.arriving] = int64(f.downloads)
		if f.arrived == len(data) {
			if f.videoFault != "uncopied" {
				copied := path.Join(moviesDir, path.Base(f.arriving))
				if _, exists := f.pictures[copied]; exists {
					copied = strings.TrimSuffix(copied, ".mp4") + " (1).mp4"
				}
				f.pictures[copied], f.modified[copied] = data, int64(f.downloads)
			}
			f.arriving = ""
		}
	}
	var out strings.Builder
	for _, file := range slices.Sorted(maps.Keys(f.pictures)) {
		if isVideoExt(path.Ext(file)) {
			fmt.Fprintf(&out, "%d %d %s\n", len(f.pictures[file]), f.modified[file], file)
		}
	}
	return out.String()
}

func messages(events []Event, kind string) string {
	var out []string
	for _, event := range events {
		if event.Kind == kind {
			out = append(out, event.Message)
		}
	}
	return strings.Join(out, "\n")
}

func wantFiles(t *testing.T, folder string, want ...string) {
	t.Helper()
	if got := savedNames(t, folder); !slices.Equal(got, want) {
		t.Fatalf("saved %v\nwant  %v", got, want)
	}
}

// The post that ended a run: a single video, which opens in the app's player.
func TestActivityFeedSavesAVideoPost(t *testing.T) {
	t.Parallel()
	posts := []fakePost{
		{date: "2026-06-09", clock: "07:50", photos: 1},
		{date: "2026-06-08", clock: "18:08", title: "Family Day", photos: 1, videos: []int{0}},
		{date: "2026-06-08", clock: "14:14", title: "Readers", photos: 2},
	}
	for _, fault := range []string{"", "uncopied"} {
		t.Run("fault "+fault, func(t *testing.T) {
			t.Parallel()
			feed, output := newFakeFeed(t, posts), t.TempDir()
			feed.videoFault = fault
			// A copy left on the device by an earlier save is not taken for this one.
			old := path.Join(moviesDir, "17809_1_0.mp4")
			feed.pictures[old] = fakeVideo(10)
			events, err := runFakeFeed(t, feed, output, "2026-06", 100)
			if err != nil {
				t.Fatalf("run: %v\n%v", err, events)
			}
			wantFiles(t, output, "2026-06-08_141400_000.jpg", "2026-06-08_141401_001.jpg", "2026-06-08_180800_000.mp4", "2026-06-09_075000_000.jpg")
			video := filepath.Join(output, "2026-06-08_180800_000.mp4")
			data, err := os.ReadFile(video)
			if err != nil || !slices.Equal(data, fakeVideo(10)) {
				t.Fatalf("the saved video differs from the app's: %v", err)
			}
			info, err := os.Stat(video)
			if err != nil {
				t.Fatal(err)
			}
			location, _ := singapore()
			if want := time.Date(2026, 6, 8, 17, 0, 0, 0, location); !info.ModTime().Equal(want) {
				t.Errorf("video dated %v, want %v", info.ModTime(), want)
			}
			if countWarnings(events) != 0 || !strings.Contains(messages(events, "saved"), "Saved video 1 of 1 from 18:08") {
				t.Errorf("events: %v", events)
			}
			if _, kept := feed.pictures[old]; !kept || len(feed.pictures) != 1 {
				t.Errorf("left on the device: %v", slices.Collect(maps.Keys(feed.pictures)))
			}
			// A second run finds it saved.
			again := newFakeFeed(t, posts)
			if _, err := runFakeFeed(t, again, output, "2026-06", 100); err != nil || again.saveTaps != 0 {
				t.Errorf("second run tapped save %d times: %v", again.saveTaps, err)
			}
		})
	}
}

// Videos among photos open in the photo viewer, with the save button moved.
func TestActivityFeedSavesVideosAmongPhotos(t *testing.T) {
	t.Parallel()
	feed, output := newFakeFeed(t, []fakePost{{date: "2026-06-08", clock: "09:00", photos: 5, videos: []int{1, 4}}}), t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-06", 100)
	if err != nil || countWarnings(events) != 0 {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-06-08_090000_000.jpg", "2026-06-08_090001_001.mp4", "2026-06-08_090002_002.jpg", "2026-06-08_090003_003.jpg", "2026-06-08_090004_004.mp4")
	if stock, err := TakeStock(output, ActivityMode); err != nil || stock.Other != 0 || stock.Activity[0].Photos != 5 {
		t.Errorf("stocktake: %+v, %v", stock, err)
	}
}

// Whatever goes wrong with a video, it is noted and the run carries on.
func TestActivityFeedPassesOverAVideoItCannotSave(t *testing.T) {
	t.Parallel()
	posts := []fakePost{
		{date: "2026-06-08", clock: "18:08", title: "Family Day", photos: 1, videos: []int{0}},
		{date: "2026-06-08", clock: "09:00", photos: 1},
	}
	for fault, reason := range map[string]string{
		"nothing": "no video reached the device", "cut": "the video is incomplete",
		"no button": "no save button", "closed": "did not open",
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			feed, output := newFakeFeed(t, posts), t.TempDir()
			feed.videoFault = fault
			events, err := runFakeFeed(t, feed, output, "2026-06", 100)
			if err != nil {
				t.Fatalf("run: %v\n%v", err, events)
			}
			note := "2026-06-08_180800_000.not-saved.txt"
			wantFiles(t, output, "2026-06-08_090000_000.jpg", note)
			text, err := os.ReadFile(filepath.Join(output, note))
			if err != nil || !strings.Contains(string(text), reason) || !strings.Contains(string(text), "Family Day") {
				t.Errorf("note: %q, %v", text, err)
			}
			if got := messages(events, "warning"); !strings.Contains(got, reason) {
				t.Errorf("warnings: %s", got)
			}
			if last := events[len(events)-1].Message; !strings.Contains(last, `Not saved: the video of 18:08 "Family Day" on 2026-06-08`) {
				t.Errorf("last message: %s", last)
			}
			stock, err := TakeStock(output, ActivityMode)
			if err != nil || stock.Other != 0 || len(stock.Activity) != 1 || !slices.Equal(stock.Activity[0].NotSaved, []string{note}) {
				t.Errorf("stocktake: %+v, %v", stock, err)
			}
			// The next run tries again, and removes the note once it has the video.
			if _, err := runFakeFeed(t, newFakeFeed(t, posts), output, "2026-06", 100); err != nil {
				t.Fatal(err)
			}
			wantFiles(t, output, "2026-06-08_090000_000.jpg", "2026-06-08_180800_000.mp4")
		})
	}
}

// A video missing in the middle of a post is saved later without its neighbours.
func TestActivityFeedRetriesOnlyTheMissingVideo(t *testing.T) {
	t.Parallel()
	posts := []fakePost{{date: "2026-06-08", clock: "09:00", photos: 4, videos: []int{1}}}
	feed, output := newFakeFeed(t, posts), t.TempDir()
	feed.videoFault = "nothing"
	if events, err := runFakeFeed(t, feed, output, "2026-06", 100); err != nil {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-06-08_090000_000.jpg", "2026-06-08_090001_001.not-saved.txt", "2026-06-08_090002_002.jpg", "2026-06-08_090003_003.jpg")
	again := newFakeFeed(t, posts)
	if events, err := runFakeFeed(t, again, output, "2026-06", 100); err != nil || again.saveTaps != 1 {
		t.Fatalf("second run tapped save %d times: %v\n%v", again.saveTaps, err, events)
	}
	wantFiles(t, output, "2026-06-08_090000_000.jpg", "2026-06-08_090001_001.mp4", "2026-06-08_090002_002.jpg", "2026-06-08_090003_003.jpg")
}

// The app opens only the first item of a post that starts with a video.
func TestActivityFeedNotesWhatFollowsAFirstVideo(t *testing.T) {
	t.Parallel()
	posts := []fakePost{
		{date: "2026-06-08", clock: "18:08", photos: 3, videos: []int{0}},
		{date: "2026-06-08", clock: "09:00", photos: 1},
	}
	feed, output := newFakeFeed(t, posts), t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-06", 100)
	if err != nil {
		t.Fatalf("run: %v\n%v", err, events)
	}
	want := []string{"2026-06-08_090000_000.jpg", "2026-06-08_180800_000.mp4", "2026-06-08_180801_001.not-saved.txt"}
	wantFiles(t, output, want...)
	if got := messages(events, "warning"); !strings.Contains(got, "items 2 to 3") {
		t.Errorf("warnings: %s", got)
	}
	again := newFakeFeed(t, posts)
	if _, err := runFakeFeed(t, again, output, "2026-06", 100); err != nil || again.saveTaps != 0 {
		t.Errorf("second run tapped save %d times: %v", again.saveTaps, err)
	}
	wantFiles(t, output, want...)
}

// A player that keeps the swipe costs the rest of the post, not the run.
func TestActivityFeedLeavesAPostStuckOnAVideo(t *testing.T) {
	t.Parallel()
	feed, output := newFakeFeed(t, []fakePost{
		{date: "2026-06-08", clock: "18:08", photos: 4, videos: []int{1}},
		{date: "2026-06-08", clock: "09:00", photos: 1},
	}), t.TempDir()
	feed.stuckOnVideo = true
	if events, err := runFakeFeed(t, feed, output, "2026-06", 100); err != nil || countWarnings(events) != 1 {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-06-08_090000_000.jpg", "2026-06-08_180800_000.jpg", "2026-06-08_180801_001.mp4", "2026-06-08_180802_002.not-saved.txt")
}

// A run left on the player, as a failed one was, starts from the feed under it.
func TestActivityFeedClosesAVideoLeftOpen(t *testing.T) {
	t.Parallel()
	feed, output := newFakeFeed(t, []fakePost{{date: "2026-06-08", clock: "18:08", photos: 1, videos: []int{0}}}), t.TempDir()
	feed.player = true
	if events, err := runFakeFeed(t, feed, output, "2026-06", 100); err != nil {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-06-08_180800_000.mp4")
}

// A run from an open photo saves videos too, and does not take a photo before a
// last video for the last item.
func TestActivitySavesVideos(t *testing.T) {
	t.Parallel()
	feed, output := newFakeFeed(t, []fakePost{{date: "2026-11-17", clock: "18:05", photos: 4, videos: []int{1, 3}}}), t.TempDir()
	feed.viewer = true
	if events, err := runFakeActivity(t, feed, output); err != nil || countWarnings(events) != 0 {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-11-17_110000_000.jpg", "2026-11-17_110001_001.mp4", "2026-11-17_110002_002.jpg", "2026-11-17_110003_003.mp4")

	// One that cannot be saved leaves no gap in the numbers.
	feed, output = newFakeFeed(t, []fakePost{{date: "2026-11-17", clock: "18:05", photos: 3, videos: []int{1}}}), t.TempDir()
	feed.viewer, feed.videoFault = true, "nothing"
	if events, err := runFakeActivity(t, feed, output); err != nil || countWarnings(events) != 1 {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-11-17_110000_000.jpg", "2026-11-17_110001_001.jpg")

	// The app's player holds one video.
	feed, output = newFakeFeed(t, []fakePost{{date: "2026-11-17", clock: "18:05", photos: 1, videos: []int{0}}}), t.TempDir()
	feed.player = true
	if events, err := runFakeActivity(t, feed, output); err != nil || countWarnings(events) != 0 {
		t.Fatalf("run: %v\n%v", err, events)
	}
	wantFiles(t, output, "2026-11-17_110000_000.mp4")
}

func TestCheckVideo(t *testing.T) {
	t.Parallel()
	whole := fakeVideo(1)
	long := slices.Concat([]byte{0, 0, 0, 1}, []byte("mdat"), binary.BigEndian.AppendUint64(nil, 20), []byte("data"), []byte{0, 0, 0, 0}, []byte("moovindex"))
	for name, test := range map[string]struct {
		data []byte
		ok   bool
	}{
		"whole": {whole, true}, "64-bit and open-ended lengths": {long, true}, "padding at the end": {append(slices.Clone(whole), 0, 0, 0), true},
		"empty": {nil, false}, "cut in the media": {whole[:2000], false}, "without its index": {whole[:len(whole)-13], false},
		"cut in the index": {whole[:len(whole)-2], false}, "an error page": {[]byte("<html><body>Not found</body></html>"), false},
	} {
		file := filepath.Join(t.TempDir(), "video.mp4")
		if err := os.WriteFile(file, test.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkVideo(file); (err == nil) != test.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Lines as Android lists them; the launcher's and the image loader's parts are
// not pages.
func TestParseViewerPageOfAVideo(t *testing.T) {
	const container = "        mContainer=com.taidii.diibear.view.GalleryViewPager{4ff4f0d VFED...L. ........ 0,0-1344,2920 #7f0902a6 app:id/gvp_gallery}\n"
	dump := "          mRetainInstance=false mRetaining=false mUserVisibleHint=true\n" +
		"        mRetainInstance=false mUserVisibleHint=true\n" + container +
		"        mView=com.taidii.diibear.view.UrlTouchImageView{bd8cec2 V.E....L. ........ 0,0-1344,2920 #7f090c89 app:id/urltouchiv}\n" +
		"        mRetainInstance=false mUserVisibleHint=true\n" +
		"        mRetainInstance=false mUserVisibleHint=false\n" + container +
		"        mView=android.widget.RelativeLayout{12150d2 V.E...... ........ 1344,0-2688,2920}\n" +
		"        mRetainInstance=false mUserVisibleHint=true\n" +
		"        mView=android.widget.FrameLayout{3a879da V.E...... ........ 0,0-1344,2920}\n"
	if page, ok := parseViewerPage(dump); !ok || page != (viewerPage{index: 0}) {
		t.Errorf("photo before a video = %+v, %v", page, ok)
	}
	dump = "mUserVisibleHint=true\n" + container + "mView=android.widget.RelativeLayout{12150d2 V.E...... ........ 1344,0-2688,2920}\n"
	if page, ok := parseViewerPage(dump); !ok || page != (viewerPage{index: 1, last: true, video: true}) {
		t.Errorf("video = %+v, %v", page, ok)
	}
}

func TestRetimeSetsOnlyAVideosFileTimes(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "2026-06-08_090001_001.mp4")
	if err := os.WriteFile(file, fakeVideo(1), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := RetimeWithReport(t.Context(), file, nil)
	if err != nil || result.Updated != 1 {
		t.Fatalf("retime: %+v, %v", result, err)
	}
	data, _ := os.ReadFile(file)
	info, _ := os.Stat(file)
	location, _ := singapore()
	if !slices.Equal(data, fakeVideo(1)) || !info.ModTime().Equal(time.Date(2026, 6, 8, 9, 0, 1, 0, location)) {
		t.Errorf("dated %v, contents kept: %v", info.ModTime(), slices.Equal(data, fakeVideo(1)))
	}
}
