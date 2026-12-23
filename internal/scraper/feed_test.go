package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"little-taps/internal/alert"
)

// drawBandText draws text with the glyph templates, as the app draws a date
// band, with its top-left corner at (x, y).
func drawBandText(img draw.Image, text string, x, y int) {
	const height = 39
	for i := 0; i < len(text); i++ {
		var template glyphTemplate
		for _, candidate := range glyphTemplates {
			if candidate.char == text[i] {
				template = candidate
			}
		}
		h, top := height, y
		if text[i] == '-' {
			h, top = 4, y+20
		}
		w := int(math.Round(template.aspect * float64(h)))
		for py := 0; py < h; py++ {
			for px := 0; px < w; px++ {
				if template.cells[py*glyphRows/h][px*glyphCols/w] {
					img.Set(x+px, top+py, color.Black)
				}
			}
		}
		x += w + 4
	}
}

func bandImage(text string) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 700, 103))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.Gray{0xF2}}, image.Point{}, draw.Src)
	drawBandText(img, text, 15, 32)
	return img
}

func TestReadBandDate(t *testing.T) {
	for _, text := range []string{"2026-12-18", "2026-10-29", "2025-03-04", "2027-05-16"} {
		img := bandImage(text)
		date, err := readBandDate(img, img.Bounds())
		if err != nil || date.Format("2006-01-02") != text {
			t.Errorf("read %q as %v, %v", text, date, err)
		}
	}
	blank := bandImage("")
	if _, err := readBandDate(blank, blank.Bounds()); err == nil {
		t.Error("a band without text must not read as a date")
	}
	// A blot is not a digit.
	blot := bandImage("2026-12-1")
	draw.Draw(blot, image.Rect(400, 30, 440, 70), &image.Uniform{color.Black}, image.Point{}, draw.Src)
	if _, err := readBandDate(blot, blot.Bounds()); err == nil {
		t.Error("a blot must not read as a digit")
	}
}

func TestGlyphTemplatesAreDistinct(t *testing.T) {
	for i, a := range glyphTemplates {
		for _, b := range glyphTemplates[i+1:] {
			if b.aspect < a.aspect*0.7 || b.aspect > a.aspect*1.4 {
				continue
			}
			differ := 0
			for row := range a.cells {
				for col := range a.cells[row] {
					if a.cells[row][col] != b.cells[row][col] {
						differ++
					}
				}
			}
			if float64(differ) <= 2*glyphMismatch*glyphRows*glyphCols/3 {
				t.Errorf("%q and %q differ in only %d cells", a.char, b.char, differ)
			}
		}
	}
}

func TestFeedMonth(t *testing.T) {
	first, last, err := feedMonth("2026-02")
	if err != nil || first.Format("2006-01-02") != "2026-02-01" || last.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("2026-02 = %v to %v, %v", first, last, err)
	}
	for _, bad := range []string{"", "2026-13", "2026-2", "2026-02-01"} {
		if _, _, err := feedMonth(bad); err == nil {
			t.Errorf("feed month %q must fail", bad)
		}
	}
	options := DefaultOptions(ActivityMode)
	options.Feed, options.Month = true, "2026-11"
	if _, err := Prepare(options); err != nil {
		t.Fatalf("feed run without a date: %v", err)
	}
	options.Output, options.MonthFolders = filepath.Join(t.TempDir(), "2025"), true
	if _, err := Prepare(options); err == nil {
		t.Fatal("a month outside the year folder must fail")
	}
}

func TestFeedPhotoName(t *testing.T) {
	location, _ := singapore()
	stamp := time.Date(2026, 12, 18, 14, 46, 0, 0, location)
	if got := feedPhotoName(stamp, 0, 0); got != "2026-12-18_144600_000" {
		t.Errorf("first photo = %q", got)
	}
	if got := feedPhotoName(stamp, 0, 61); got != "2026-12-18_144701_061" {
		t.Errorf("photo 62 = %q", got)
	}
	if got := feedPhotoName(stamp, 1, 2); got != "2026-12-18_144602_1002" {
		t.Errorf("second post at the minute = %q", got)
	}
	for _, name := range []string{feedPhotoName(stamp, 0, 3) + ".jpg", feedPhotoName(stamp, 1, 3) + ".jpg"} {
		if date, ok := parseActivityName(name); !ok || date != "2026-12-18" {
			t.Errorf("stocktake does not read %q", name)
		}
		if when, ok, err := retimeTarget(name); !ok || err != nil || when.Format("15:04:05") != "14:46:03" {
			t.Errorf("retime reads %q as %v %v %v", name, when, ok, err)
		}
	}
}

// fakePost is a post in fakeFeed, newest first.
type fakePost struct {
	date, clock, title string
	photos             int
	// repeats lists the photos, from 0, that are the same as the one before.
	repeats []int
	// videos lists the items, from 0, that are videos.
	videos []int
	// text is how much height the post's text takes beyond one line.
	text int
}

// photosTop is how far below the top of the post its photos start.
func (p fakePost) photosTop() int { return 326 + p.text }

// mark is the colour of the post's avatar and comment icon in screenshots.
func (p fakePost) mark(n int) color.RGBA {
	return color.RGBA{R: 200, G: uint8(n * 25), B: 40, A: 255}
}

// colour is what photo i of post n shows.
func (p fakePost) colour(n, i int) color.RGBA {
	for slices.Contains(p.repeats, i) {
		i--
	}
	return color.RGBA{R: uint8(n * 20), G: uint8(i * 5), B: 90, A: 255}
}

// fakeFeed is an ADB stand-in for the Activities feed: it lays the posts out
// as the app does, renders UI dumps and screenshots of the visible part,
// scrolls, and opens a viewer whose save button downloads a photo.
type fakeFeed struct {
	t      *testing.T
	posts  []fakePost
	offset int
	// overshoot is how much further than the finger a scroll down goes, in
	// percent of the swipe, as a fling carries on faster after a longer swipe.
	overshoot int
	// tops are post tops in the list's content, after any date band.
	tops, heights []int
	length        int

	viewer bool
	// notice counts the screen reads the "saved to phone" box still shows
	// for; a swipe while it shows does nothing, as in the app.
	notice int
	// loseEvery drops every nth viewer swipe, as the app sometimes does.
	loseEvery, viewerSwipes int
	// lagEvery makes every nth viewer swipe take effect only after two more
	// screenshots, as when the app is busy; late counts them down.
	lagEvery, late int
	// hidePages leaves the viewer's pages out of Android's activity dump.
	hidePages bool
	// quiet leaves out the "saved to phone" box.
	quiet       bool
	post, photo int
	pictures    map[string][]byte
	order       []string
	downloads   int
	saveTaps    int
	// scrollsBack counts the scrolls back up before the first photo is saved.
	scrollsBack int
	// loseScrolls drops this many feed scrolls once the feed is at or past
	// loseFrom, as when the app is still loading posts.
	loseScrolls, loseFrom int
	// blurShots draws this many feed screenshots without dates.
	blurShots    int
	removed      []string
	photoColours map[string]color.RGBA

	// player is the app's separate screen for a post that starts with a video.
	player bool
	// videoFault is how saving a video goes wrong: "nothing" downloads none,
	// "cut" stops half-way, "uncopied" leaves out the copy in Movies, "no
	// button" hides the save button and "closed" does not open the player.
	videoFault string
	// stuckOnVideo keeps the viewer from leaving a video's page.
	stuckOnVideo bool
	// arriving is a video still downloading, and arrived how much of it has.
	arriving string
	arrived  int
	modified map[string]int64
}

const (
	fakeListTop, fakeListBottom = 456, 2746
	fakeBand                    = 103
)

func newFakeFeed(t *testing.T, posts []fakePost) *fakeFeed {
	f := &fakeFeed{t: t, posts: posts, pictures: map[string][]byte{}, photoColours: map[string]color.RGBA{}}
	y := 0
	for i, post := range posts {
		if i == 0 || posts[i-1].date != post.date {
			y += fakeBand
		}
		rows := (min(post.photos, 9) + 2) / 3
		height := post.photosTop() + rows*378 + 120
		f.tops = append(f.tops, y)
		f.heights = append(f.heights, height)
		y += height
	}
	f.length = y
	return f
}

func (f *fakeFeed) maxOffset() int {
	return max(0, f.length-(fakeListBottom-fakeListTop))
}

// screenY places content y on the screen.
func (f *fakeFeed) screenY(y int) int { return fakeListTop + y - f.offset }

func clipRect(r image.Rectangle) (image.Rectangle, bool) {
	r = r.Intersect(image.Rect(0, fakeListTop, 1344, fakeListBottom))
	return r, !r.Empty()
}

func node(id, text string, r image.Rectangle, children string) string {
	return fmt.Sprintf(`<node resource-id="%s" text="%s" bounds="[%d,%d][%d,%d]">%s</node>`,
		feedPrefix+id, text, r.Min.X, r.Min.Y, r.Max.X, r.Max.Y, children)
}

func (f *fakeFeed) dump() string {
	if f.viewer || f.player {
		box := ""
		if f.notice > 0 {
			f.notice--
			box = `<node resource-id="" text="saved to phone" bounds="[529,1636][814,1693]" />`
		}
		shown, save := "", node("iv_save", "", image.Rect(1194, 2740, 1314, 2860), "")
		if f.onVideo() {
			shown, save = node("videoController1", "", image.Rect(0, 0, 1344, 2920), ""), node("iv_save", "", image.Rect(1194, 2590, 1314, 2710), "")
			if f.videoFault == "no button" {
				save = ""
			}
		}
		if f.viewer {
			shown = node("gvp_gallery", "", image.Rect(0, 0, 1344, 2920), shown)
		}
		return `<hierarchy>` + box + shown + node("iv_close", "", image.Rect(45, 45, 165, 165), "") + save + `</hierarchy>`
	}
	names := []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	var posts strings.Builder
	for i, post := range f.posts {
		top := f.screenY(f.tops[i])
		card, ok := clipRect(image.Rect(0, top, 1344, top+f.heights[i]))
		if !ok {
			continue
		}
		var inner strings.Builder
		add := func(id, text string, r image.Rectangle) {
			if r, ok := clipRect(r); ok {
				inner.WriteString(node(id, text, r, ""))
			}
		}
		add("text_activity_list_item_date", post.clock+" | Teacher Taj", image.Rect(180, top+118, 482, top+167))
		add("text_activity_list_item_food", post.title, image.Rect(180, top+167, 796, top+224))
		for p := 0; p < min(post.photos, 9); p++ {
			x, y := 180+(p%3)*378, top+post.photosTop()+(p/3)*378
			add("photo_"+names[p], "", image.Rect(x, y, x+348, y+348))
			if p < 3 && slices.Contains(post.videos, p) {
				add("img_video_play_"+names[p], "", image.Rect(x+122, y+123, x+226, y+225))
			}
		}
		if post.photos > 9 {
			add("tv_pic_num", fmt.Sprintf("Total %d", post.photos), image.Rect(1044, top+post.photosTop()+2*378+150, 1175, top+post.photosTop()+2*378+199))
		}
		rows := (min(post.photos, 9) + 2) / 3
		add("rl_comments", "", image.Rect(1150, top+post.photosTop()+rows*378+15, 1242, top+post.photosTop()+rows*378+93))
		posts.WriteString(fmt.Sprintf(`<node resource-id="" text="" bounds="[%d,%d][%d,%d]">%s</node>`,
			card.Min.X, card.Min.Y, card.Max.X, card.Max.Y, inner.String()))
	}
	return `<hierarchy>` + node("rv_moment", "", image.Rect(0, fakeListTop, 1344, fakeListBottom), posts.String()) + `</hierarchy>`
}

// look lets a late swipe take effect after enough looks at the viewer.
func (f *fakeFeed) look() {
	if f.late > 0 {
		if f.late--; f.late == 0 {
			f.photo = min(f.photo+1, f.posts[f.post].photos-1)
		}
	}
}

// pages is the viewer's part of Android's activity dump: the photo on show and
// its neighbours, the one swiped to last listed first.
func (f *fakeFeed) pages() string {
	if !f.viewer || f.hidePages {
		return "        mRetainInstance=false mUserVisibleHint=true\n"
	}
	f.look()
	var out strings.Builder
	for i := min(f.photo+1, f.posts[f.post].photos-1); i >= max(0, f.photo-1); i-- {
		fmt.Fprintf(&out, "        mRetainInstance=false mUserVisibleHint=%t\n", i == f.photo)
		fmt.Fprintf(&out, "        mContainer=com.taidii.diibear.view.GalleryViewPager{4ff4f0d VFED...L. ........ 0,0-1344,2920 #7f0902a6 app:id/gvp_gallery}\n")
		if slices.Contains(f.posts[f.post].videos, i) {
			fmt.Fprintf(&out, "        mView=android.widget.RelativeLayout{5d1c2aa V.E...... ........ %d,0-%d,2920}\n", i*1344, (i+1)*1344)
			continue
		}
		fmt.Fprintf(&out, "        mView=com.taidii.diibear.view.UrlTouchImageView{f87cd13 V.E....L. ........ %d,0-%d,2920 #7f090c89 app:id/urltouchiv}\n", i*1344, (i+1)*1344)
	}
	return out.String()
}

func (f *fakeFeed) screenshot() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1344, 2992))
	if f.viewer {
		f.look()
		draw.Draw(img, img.Bounds(), &image.Uniform{f.posts[f.post].colour(f.post, f.photo)}, image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			f.t.Fatal(err)
		}
		return buf.Bytes()
	}
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	blur := f.blurShots > 0
	if blur {
		f.blurShots--
	}
	// The date of the topmost post stays drawn over the top of the list until
	// the band of the next day pushes it up.
	pinned, pinnedAt := "", fakeListTop
	for i, post := range f.posts {
		top, bottom := f.screenY(f.tops[i]), f.screenY(f.tops[i]+f.heights[i])
		draw.Draw(img, image.Rect(30, top+30, 150, top+150), &image.Uniform{post.mark(i)}, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(1150, bottom-105, 1242, bottom-27), &image.Uniform{post.mark(i)}, image.Point{}, draw.Src)
		if pinned == "" && bottom > fakeListTop {
			pinned = post.date
		} else if band := top - fakeBand; pinned != "" && post.date != f.posts[i-1].date && band > fakeListTop && band < fakeListTop+fakeBand {
			pinnedAt = band - fakeBand
		}
	}
	for i, post := range f.posts {
		if blur {
			break
		}
		if i > 0 && f.posts[i-1].date == post.date {
			continue
		}
		band := f.screenY(f.tops[i] - fakeBand)
		draw.Draw(img, image.Rect(0, band, 1344, band+fakeBand), &image.Uniform{color.Gray{0xF2}}, image.Point{}, draw.Src)
		drawBandText(img, post.date, 15, band+32)
	}
	if !blur {
		draw.Draw(img, image.Rect(0, pinnedAt, 1344, pinnedAt+fakeBand), &image.Uniform{color.Gray{0xF2}}, image.Point{}, draw.Src)
		drawBandText(img, pinned, 15, pinnedAt+32)
	}
	// The app bar and tab bar cover what scrolls out of the list.
	draw.Draw(img, image.Rect(0, 0, 1344, fakeListTop), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, fakeListBottom, 1344, 2992), &image.Uniform{color.White}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		f.t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *fakeFeed) tap(x, y int) {
	if f.viewer || f.player {
		switch {
		case f.onVideo() && x >= 1194 && x <= 1314 && y >= 2590 && y <= 2710:
			f.saveVideo()
		case f.onVideo() && y > 165: // nothing there for a video
		case x >= 1194 && x <= 1314 && y >= 2740 && y <= 2860:
			f.saveTaps++
			if !f.quiet {
				f.notice = 2
			}
			f.downloads++
			name := fmt.Sprintf("%d.jpg", 1000+f.downloads)
			fill := f.posts[f.post].colour(f.post, f.photo)
			f.pictures[path.Join(picturesDir, name)] = encodeJPEG(f.t, fill)
			f.photoColours[name] = fill
			f.order = append([]string{name}, f.order...)
		case x >= 45 && x <= 165 && y >= 45 && y <= 165:
			f.viewer, f.player = false, false
		}
		return
	}
	for i := range f.posts {
		top := f.screenY(f.tops[i]) + f.posts[i].photosTop()
		if image.Pt(x, y).In(image.Rect(180, top, 528, top+348)) {
			f.post, f.photo = i, 0
			f.player = slices.Contains(f.posts[i].videos, 0) && f.videoFault != "closed"
			f.viewer = !slices.Contains(f.posts[i].videos, 0)
			return
		}
	}
	f.t.Fatalf("tap at %d,%d hit nothing", x, y)
}

func (f *fakeFeed) run(_ context.Context, args ...string) ([]byte, error) {
	cmd := strings.Join(args, " ")
	switch {
	case cmd == "shell wm size":
		return []byte("Physical size: 1344x2992\n"), nil
	case cmd == "shell dumpsys window":
		return []byte("mCurrentFocus=Window{1 u0 " + appPackageName + "/.MainActivity}\n"), nil
	case strings.Contains(cmd, "uiautomator dump"):
		return []byte(f.dump()), nil
	case cmd == "shell "+videoListCommand:
		return []byte(f.listVideos()), nil
	case cmd == "shell "+viewerPageCommand:
		return []byte(f.pages()), nil
	case cmd == "exec-out screencap -p":
		return f.screenshot(), nil
	case strings.HasPrefix(cmd, "shell input tap "):
		var x, y int
		fmt.Sscanf(cmd, "shell input tap %d %d", &x, &y)
		f.tap(x, y)
		return nil, nil
	case strings.HasPrefix(cmd, "shell input swipe "):
		var x1, y1, x2, y2, ms int
		fmt.Sscanf(cmd, "shell input swipe %d %d %d %d %d", &x1, &y1, &x2, &y2, &ms)
		if f.viewer {
			f.viewerSwipes++
		}
		if f.viewer && f.stuckOnVideo && f.onVideo() {
		} else if f.viewer && f.notice == 0 && f.lagEvery > 0 && f.viewerSwipes%f.lagEvery == 0 {
			f.late = 3
		} else if f.viewer && f.notice == 0 && (f.loseEvery == 0 || f.viewerSwipes%f.loseEvery != 0) {
			f.photo = min(f.photo+1, f.posts[f.post].photos-1)
		} else if f.viewer {
		} else if f.loseScrolls > 0 && f.offset >= f.loseFrom {
			f.loseScrolls--
		} else {
			moved := y1 - y2
			if moved > 0 {
				moved += moved * f.overshoot / 100
			}
			if moved < 0 && f.saveTaps == 0 {
				f.scrollsBack++
			}
			f.offset = min(f.maxOffset(), max(0, f.offset+moved))
		}
		return nil, nil
	case cmd == "shell input keyevent 4":
		f.viewer, f.player = false, false
		return nil, nil
	case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
		return []byte(strings.Join(f.order, "\n") + "\n"), nil
	case args[0] == "pull":
		data, ok := f.pictures[args[1]]
		if !ok {
			return nil, fmt.Errorf("no such device file %s", args[1])
		}
		return nil, os.WriteFile(args[2], data, 0o600)
	case strings.HasPrefix(cmd, "shell if [ -f "):
		for remote, data := range f.pictures {
			if strings.HasPrefix(args[1], "if [ -f "+shellQuote(remote)+" ]") {
				return fmt.Appendf(nil, "%d\n", len(data)), nil
			}
		}
		return []byte("missing\n"), nil
	case strings.HasPrefix(cmd, "shell s=$(wc -c < "):
		for remote := range f.pictures {
			if strings.Contains(args[1], "rm -- "+shellQuote(remote)) {
				delete(f.pictures, remote)
				f.order = slices.DeleteFunc(f.order, func(name string) bool { return path.Join(picturesDir, name) == remote })
				f.removed = append(f.removed, remote)
				return []byte("removed\n"), nil
			}
		}
	}
	f.t.Fatalf("unexpected ADB command: %v", args)
	return nil, nil
}

func runFakeFeed(t *testing.T, feed *fakeFeed, output, month string, maxPhotos int) ([]Event, error) {
	t.Helper()
	return runFakeFeedFrom(t, feed, output, month, "", "", maxPhotos)
}

func runFakeFeedFrom(t *testing.T, feed *fakeFeed, output, month, until, from string, maxPhotos int) ([]Event, error) {
	t.Helper()
	return runFakeFeedOf(t, feed, output, month, until, from, false, maxPhotos)
}

func runFakeFeedOf(t *testing.T, feed *fakeFeed, output, month, until, from string, postsOnly bool, maxPhotos int) ([]Event, error) {
	t.Helper()
	var events []Event
	adb := &adbClient{pace: 0.01, runFn: feed.run, photoSource: RecompressedPhotos, report: func(e Event) { events = append(events, e) }}
	notify, err := alert.New("off")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) {
		err = runActivityFeed(context.Background(), adb, &undatedPhotos{}, saveLayout{root: output}, month, until, from, false, postsOnly, maxPhotos, 1, notify, 0)
	})
	return events, err
}

// savedNames lists the files in dir, without the pictures of posts, which
// shotNames lists.
func savedNames(t *testing.T, dir string) []string {
	t.Helper()
	return slices.DeleteFunc(visibleNames(t, dir), isShot)
}

func shotNames(t *testing.T, dir string) []string {
	t.Helper()
	return slices.DeleteFunc(visibleNames(t, dir), func(name string) bool { return !isShot(name) })
}

func isShot(name string) bool {
	_, ok := parseShotName(name)
	return ok
}

func visibleNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	return names
}

func sampleFeed() []fakePost {
	return []fakePost{
		{date: "2026-12-18", clock: "14:46", title: "Christmas", photos: 2},
		{date: "2026-12-02", clock: "13:23", title: "Friends", photos: 1},
		{date: "2026-11-17", clock: "18:05", title: "Origami", photos: 10},
		{date: "2026-11-17", clock: "14:52", title: "Words", photos: 1},
		{date: "2026-11-17", clock: "14:52", title: "Same minute", photos: 2},
		{date: "2026-11-16", clock: "12:59", title: "Fun facts", photos: 0},
		{date: "2026-11-03", clock: "13:09", title: "Project", photos: 4},
		{date: "2026-10-30", clock: "13:28", title: "Older", photos: 3},
	}
}

func TestActivityFeedSavesTheMonth(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	feed.loseEvery = 4
	output := t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	want := []string{
		"2026-11-03_130900_000.jpg", "2026-11-03_130901_001.jpg", "2026-11-03_130902_002.jpg", "2026-11-03_130903_003.jpg",
		"2026-11-17_145200_000.jpg",
		"2026-11-17_145200_1000.jpg", "2026-11-17_145201_1001.jpg",
	}
	for i := 0; i < 10; i++ {
		want = append(want, fmt.Sprintf("2026-11-17_1805%02d_%03d.jpg", i, i))
	}
	slices.Sort(want)
	if got := savedNames(t, output); !slices.Equal(got, want) {
		t.Fatalf("saved\n%v\nwant\n%v", got, want)
	}
	for _, event := range events {
		if event.Kind == "warning" {
			t.Errorf("warning: %s", event.Message)
		}
	}
	if feed.downloads != 17 || len(feed.pictures) != 0 {
		t.Fatalf("%d downloads, %d left on the device", feed.downloads, len(feed.pictures))
	}
	if last := events[len(events)-1]; !strings.Contains(last.Message, "Reached posts from 2026-10-30") || last.Saved != 17 {
		t.Fatalf("last event = %+v", last)
	}
	if feed.viewer {
		t.Fatal("the viewer was left open")
	}

	// A second run saves nothing again and opens no post.
	feed.offset = 0
	taps := feed.saveTaps
	events, err = runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil || feed.saveTaps != taps {
		t.Fatalf("rerun: %v, %d more downloads\n%v", err, feed.saveTaps-taps, events)
	}
}

// A post can hold the same photo twice in a row. The swipe between the two
// changes nothing on the screen, and must not be made again.
func TestActivityFeedSavesPhotosRepeatedInAPost(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, []fakePost{
		{date: "2026-11-17", clock: "18:05", title: "Twins", photos: 12, repeats: []int{2, 7, 11}},
		{date: "2026-10-30", clock: "09:00", title: "Older", photos: 1},
	})
	feed.loseEvery, feed.lagEvery = 5, 4
	output := t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	if got := savedNames(t, output); len(got) != 12 || feed.downloads != 12 {
		t.Fatalf("saved %d photos in %d downloads, want 12: %v", len(got), feed.downloads, got)
	}
	for i := range 12 {
		img, err := decodeImage(filepath.Join(output, fmt.Sprintf("2026-11-17_1805%02d_%03d.jpg", i, i)))
		if err != nil {
			t.Fatal(err)
		}
		want := int(feed.posts[0].colour(0, i).G)
		if _, g, _, _ := img.At(0, 0).RGBA(); int(g>>8) < want-2 || int(g>>8) > want+2 {
			t.Errorf("photo %d has green %d, want %d", i+1, g>>8, want)
		}
	}
	for _, event := range events {
		if event.Kind == "warning" {
			t.Errorf("warning: %s", event.Message)
		}
	}
}

// Without the page numbers a run still tells photos that differ apart.
func TestActivityFeedComparesScreenshotsWithoutPages(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	feed.hidePages, feed.loseEvery, feed.lagEvery = true, 3, 4
	output := t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	if got := savedNames(t, output); len(got) != 17 || feed.downloads != 17 {
		t.Fatalf("saved %d photos in %d downloads, want 17", len(got), feed.downloads)
	}
}

func TestParseViewerPage(t *testing.T) {
	t.Parallel()
	page := func(visible bool, left, right int) string {
		return fmt.Sprintf("  mRetainInstance=false mUserVisibleHint=%t\n  mView=com.taidii.diibear.view.UrlTouchImageView{ed0fd20 V.E....L. ........ %d,0-%d,2920 #7f090c89 app:id/urltouchiv}\n", visible, left, right)
	}
	other := "  mRetainInstance=false mUserVisibleHint=true\n"
	for name, test := range map[string]struct {
		dump string
		page viewerPage
		ok   bool
	}{
		"first":          {other + page(true, 0, 1344) + page(false, 1344, 2688), viewerPage{index: 0, last: false}, true},
		"out of order":   {page(false, 1344, 2688) + other + page(false, 4032, 5376) + page(true, 2688, 4032), viewerPage{index: 2, last: false}, true},
		"last of two":    {page(false, 0, 1344) + page(true, 1344, 2688), viewerPage{index: 1, last: true}, true},
		"none on show":   {other + page(false, 0, 1344), viewerPage{}, false},
		"two on show":    {page(true, 0, 1344) + page(true, 1344, 2688), viewerPage{}, false},
		"not laid out":   {page(true, 0, 0), viewerPage{}, false},
		"not in a row":   {page(true, 700, 2044), viewerPage{}, false},
		"no viewer":      {other, viewerPage{}, false},
		"nothing at all": {"", viewerPage{}, false},
	} {
		if got, ok := parseViewerPage(test.dump); got != test.page || ok != test.ok {
			t.Errorf("%s: page %+v, %t; want %+v, %t", name, got, ok, test.page, test.ok)
		}
	}
}

func TestActivityFeedResumesInsideAPost(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	output := t.TempDir()
	// The first three photos of the 10-photo post were saved by an earlier run.
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("2026-11-17_1805%02d_%03d.jpg", i, i)
		if err := os.WriteFile(filepath.Join(output, name), encodeJPEG(t, color.RGBA{R: 40, G: uint8(i * 5), B: 90, A: 255}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	events, err := runFakeFeed(t, feed, output, "2026-11", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	if feed.downloads != 14 {
		t.Fatalf("%d downloads, want 14", feed.downloads)
	}
	for _, event := range events {
		if event.Kind == "warning" {
			t.Errorf("warning: %s", event.Message)
		}
	}
	name := filepath.Join(output, "2026-11-17_180503_003.jpg")
	saved, err := decodeImage(name)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, _, _ := saved.At(0, 0).RGBA(); r>>8 < 35 || r>>8 > 45 || g>>8 < 10 || g>>8 > 20 {
		t.Fatalf("photo 4 of the post has colour %d,%d; the swipes past saved photos went wrong", r>>8, g>>8)
	}
}

func TestActivityFeedStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	output := t.TempDir()
	events, err := runFakeFeed(t, feed, output, "2026-11", 5)
	if err != nil {
		t.Fatalf("feed run: %v", err)
	}
	if feed.downloads != 5 || feed.viewer {
		t.Fatalf("%d downloads, viewer open %v", feed.downloads, feed.viewer)
	}
	if last := events[len(events)-1]; !strings.Contains(last.Message, "5-photo limit on 2026-11-17") {
		t.Fatalf("last event = %+v", last)
	}
}

func TestActivityFeedStopsWhenTheFeedRepeats(t *testing.T) {
	t.Parallel()
	// The app lists the same posts over and over and never an older one.
	posts := sampleFeed()
	for range 6 {
		posts = append(posts, sampleFeed()[2:]...)
	}
	feed := newFakeFeed(t, posts)
	_, err := runFakeFeed(t, feed, t.TempDir(), "2026-10", 100)
	if !errors.Is(err, errFeedRepeated) {
		t.Fatalf("err = %v, want the feed repeating", err)
	}
	if feed.downloads != 3 {
		t.Fatalf("%d downloads, want the 3 of October once", feed.downloads)
	}
}

// repeatingFeed is laid out as the app's feed was on 22 December 2026: it
// lists each batch of posts twice, the second one starting part-way through a
// day, and one October post among those of September.
func repeatingFeed() []fakePost {
	second := []fakePost{
		{date: "2026-12-02", clock: "13:23", title: "New friends", photos: 2},
		{date: "2026-11-17", clock: "14:53", title: "Numeracy", photos: 3},
		{date: "2026-10-30", clock: "13:30", title: "Numeracy", photos: 1},
		{date: "2026-10-19", clock: "14:11", title: "Week 5", photos: 3},
		{date: "2026-10-19", clock: "13:32", title: "Reader", photos: 1},
	}
	third := []fakePost{
		{date: "2026-10-16", clock: "13:43", title: "", photos: 1},
		{date: "2026-10-01", clock: "13:00", title: "Party", photos: 2},
		{date: "2026-09-30", clock: "13:19", title: "Week 3", photos: 3},
		{date: "2026-09-30", clock: "12:54", title: "Readers", photos: 1},
	}
	posts := []fakePost{
		{date: "2026-12-04", clock: "13:09", title: "Project", photos: 4},
		{date: "2026-12-02", clock: "13:28", title: "Friends", photos: 1},
	}
	posts = slices.Concat(posts, second, second, third, third)
	return append(posts,
		fakePost{date: "2026-09-29", clock: "13:13", title: "Corners", photos: 1},
		fakePost{date: "2026-10-27", clock: "13:56", title: "Portfolio", photos: 1},
		fakePost{date: "2026-09-18", clock: "13:42", title: "Week 1", photos: 3},
		fakePost{date: "2026-09-10", clock: "15:57", title: "Weekly", photos: 9},
		fakePost{date: "2026-08-27", clock: "13:45", title: "Supermons", photos: 9},
		fakePost{date: "2026-08-26", clock: "13:45", title: "Ecoponics", photos: 9},
	)
}

func TestActivityFeedGoesPastRepeatedPosts(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		month, until, from string
		// at is the post at the top of the list when the run starts.
		at   int
		want map[string]int
	}{
		"October from the top":           {month: "2026-10", want: map[string]int{"2026-10-30": 1, "2026-10-27": 1, "2026-10-19": 4, "2026-10-16": 1, "2026-10-01": 2}},
		"October from its first post":    {month: "2026-10", at: 4, want: map[string]int{"2026-10-30": 1, "2026-10-27": 1, "2026-10-19": 4, "2026-10-16": 1, "2026-10-01": 2}},
		"resumed at the last day listed": {month: "2026-10", from: "2026-10-19", at: 5, want: map[string]int{"2026-10-19": 4, "2026-10-16": 1, "2026-10-01": 2}},
		"resumed inside the repeat":      {month: "2026-12", from: "2026-12-02", at: 7, want: map[string]int{"2026-12-02": 3}},
		"two months":                     {month: "2026-10", until: "2026-09", at: 4, want: map[string]int{"2026-10-30": 1, "2026-10-27": 1, "2026-10-19": 4, "2026-10-16": 1, "2026-10-01": 2, "2026-09-30": 4, "2026-09-29": 1, "2026-09-18": 3, "2026-09-10": 9}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			feed := newFakeFeed(t, repeatingFeed())
			feed.offset = max(0, feed.tops[test.at]-fakeBand)
			output := t.TempDir()
			events, err := runFakeFeedFrom(t, feed, output, test.month, test.until, test.from, 100)
			if err != nil {
				t.Fatalf("feed run: %v\n%v", err, events)
			}
			got, total := map[string]int{}, 0
			for _, name := range savedNames(t, output) {
				got[name[:10]]++
				total++
			}
			if !maps.Equal(got, test.want) {
				t.Errorf("saved %v, want %v", got, test.want)
			}
			if feed.downloads != total {
				t.Errorf("%d downloads for %d photos", feed.downloads, total)
			}
		})
	}
}

func TestActivityFeedWaitsForASlowFeed(t *testing.T) {
	t.Parallel()
	// The feed ignores scrolls for a while, and a date cannot be read at first.
	feed := newFakeFeed(t, sampleFeed())
	feed.loseScrolls, feed.loseFrom, feed.blurShots = 3, 2000, 2
	events, err := runFakeFeed(t, feed, t.TempDir(), "2026-11", 100)
	if err != nil || feed.downloads != 17 {
		t.Fatalf("%v after %d downloads\n%v", err, feed.downloads, events)
	}
	if feed.loseScrolls != 0 || feed.blurShots != 0 {
		t.Fatalf("setup: %d scrolls and %d screenshots left to lose", feed.loseScrolls, feed.blurShots)
	}

	// Dates that stay unreadable stop the run.
	feed = newFakeFeed(t, sampleFeed())
	feed.blurShots = 1000
	if _, err := runFakeFeed(t, feed, t.TempDir(), "2026-11", 100); err == nil {
		t.Fatal("a feed without readable dates must fail")
	}
}

func TestActivityFeedEndsAtTheBottom(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	events, err := runFakeFeed(t, feed, t.TempDir(), "2026-10", 100)
	if err != nil {
		t.Fatalf("feed run: %v", err)
	}
	if last := events[len(events)-1]; !strings.Contains(last.Message, "end of the feed") || feed.downloads != 3 {
		t.Fatalf("last event = %+v after %d downloads", last, feed.downloads)
	}
}

// longFeed is sampleFeed with more posts below, so the list can scroll until
// any of its days is at the top.
func longFeed() []fakePost {
	posts := sampleFeed()
	for i := range 3 {
		posts = append(posts, fakePost{date: "2026-10-29", clock: fmt.Sprintf("10:0%d", i), title: "Old", photos: 9})
	}
	return posts
}

func TestActivityFeedStartsFromTheDayOnScreen(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		month, until string
		post, above  int
		scrollsBack  bool
		downloads    int
		note         string
	}{
		"newest day of the month":    {month: "2026-11", post: 2, above: fakeBand + 400, downloads: 17, note: "started from 2026-11-17"},
		"later day of the month":     {month: "2026-11", post: 6, above: fakeBand, downloads: 4, note: "started from 2026-11-03"},
		"no date on screen at first": {month: "2026-11", post: 2, above: -300, scrollsBack: true, downloads: 17},
		"an older month":             {month: "2026-11", post: 7, above: fakeBand, scrollsBack: true, downloads: 17},
		"an older month of a range":  {month: "2026-12", until: "2026-11", post: 2, above: fakeBand, scrollsBack: true, downloads: 20},
		"newest month of a range":    {month: "2026-11", until: "2026-10", post: 6, above: fakeBand, downloads: 34, note: "started from 2026-11-03"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			feed := newFakeFeed(t, longFeed())
			feed.offset = feed.tops[test.post] - test.above
			events, err := runFakeFeedFrom(t, feed, t.TempDir(), test.month, test.until, "", 100)
			if err != nil {
				t.Fatalf("%v\n%v", err, events)
			}
			if feed.downloads != test.downloads {
				t.Errorf("%d downloads, want %d", feed.downloads, test.downloads)
			}
			if (feed.scrollsBack > 0) != test.scrollsBack {
				t.Errorf("scrolled back %d times", feed.scrollsBack)
			}
			last := events[len(events)-1].Message
			if strings.Contains(last, "started from") != (test.note != "") || !strings.Contains(last, test.note) {
				t.Errorf("last message = %q", last)
			}
		})
	}
}

// topPost is the first post whose header is on screen.
func (f *fakeFeed) topPost() fakePost {
	for i := range f.posts {
		if f.screenY(f.tops[i])+118 >= fakeListTop {
			return f.posts[i]
		}
	}
	return fakePost{}
}

func TestActivityFeedReturnsToTheLastPostOfTheMonth(t *testing.T) {
	t.Parallel()
	// More older posts than a run reads on through, one by the same teacher at
	// the same minute as the last one of November.
	long := sampleFeed()
	for day := 29; day > 11; day-- {
		long = append(long, fakePost{date: fmt.Sprintf("2026-10-%02d", day), clock: fmt.Sprintf("13:%02d", day-11), title: "Old", photos: 9})
	}
	for name, test := range map[string]struct {
		posts        []fakePost
		month, until string
		overshoot    int
		want         string
	}{
		"one month":               {posts: long, month: "2026-11", want: "Project"},
		"several months":          {posts: long, month: "2026-12", until: "2026-11", want: "Project"},
		"scrolls that go too far": {posts: long, month: "2026-11", overshoot: 20, want: "Project"},
		"the feed ends first":     {posts: longFeed(), month: "2026-11", want: "Project"},
		// Not the post of October listed among those of September.
		"repeated and late posts": {posts: repeatingFeed(), month: "2026-10", want: "Party"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			feed := newFakeFeed(t, test.posts)
			feed.overshoot = test.overshoot
			events, err := runFakeFeedFrom(t, feed, t.TempDir(), test.month, test.until, "", 100)
			if err != nil {
				t.Fatalf("%v\n%v", err, events)
			}
			if got := feed.topPost(); got.title != test.want {
				t.Errorf("the feed was left at %s %q, want %q", got.date, got.title, test.want)
			}
			for _, event := range events {
				if event.Kind == "warning" {
					t.Errorf("warning: %s", event.Message)
				}
			}
		})
	}
}

// Going on to the month before, from where the last run left the feed, reads
// that month from its newest day.
func TestActivityFeedGoesOnToTheMonthBefore(t *testing.T) {
	t.Parallel()
	posts := sampleFeed()
	for day := 29; day > 11; day-- {
		posts = append(posts, fakePost{date: fmt.Sprintf("2026-10-%02d", day), clock: fmt.Sprintf("10:%02d", day), title: "Old", photos: 1})
	}
	feed := newFakeFeed(t, posts)
	output := t.TempDir()
	for _, month := range []string{"2026-11", "2026-10"} {
		if events, err := runFakeFeed(t, feed, output, month, 100); err != nil {
			t.Fatalf("%s: %v\n%v", month, err, events)
		}
	}
	// 17 photos of November, 3 of 30 October and one of each day before it.
	if got := len(savedNames(t, output)); got != 17+3+18 {
		t.Errorf("saved %d photos, want %d", got, 17+3+18)
	}
}

func TestActivityFeedSavesSeveralMonths(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, longFeed())
	output := t.TempDir()
	events, err := runFakeFeedFrom(t, feed, output, "2026-12", "2026-11", "", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	months := map[string]int{}
	for _, name := range savedNames(t, output) {
		months[name[:7]]++
	}
	if len(months) != 2 || months["2026-12"] != 3 || months["2026-11"] != 17 {
		t.Fatalf("saved %v", months)
	}
	if last := events[len(events)-1]; !strings.Contains(last.Message, "Reached posts from 2026-10-30, before November 2026") {
		t.Fatalf("last event = %+v", last)
	}
}

func TestActivityFeedResumesFromADate(t *testing.T) {
	t.Parallel()
	want := []string{"2026-11-03_130900_000.jpg", "2026-11-03_130901_001.jpg", "2026-11-03_130902_002.jpg", "2026-11-03_130903_003.jpg"}
	for name, test := range map[string]struct {
		// above is how far above the post of 3 November the list starts.
		above       int
		scrollsBack bool
	}{
		// The date's band may be a repeat that starts part-way through the day.
		"at the date":     {above: fakeBand, scrollsBack: true},
		"above the date":  {above: 2500},
		"below its start": {above: -200, scrollsBack: true},
	} {
		feed := newFakeFeed(t, longFeed())
		feed.offset = feed.tops[6] - test.above
		output := t.TempDir()
		events, err := runFakeFeedFrom(t, feed, output, "2026-11", "", "2026-11-03", 100)
		if err != nil {
			t.Fatalf("%s: %v\n%v", name, err, events)
		}
		if got := savedNames(t, output); !slices.Equal(got, want) {
			t.Errorf("%s: saved %v, want %v", name, got, want)
		}
		if (feed.scrollsBack > 0) != test.scrollsBack {
			t.Errorf("%s: scrolled back %d times", name, feed.scrollsBack)
		}
	}
}

func TestFeedRange(t *testing.T) {
	first, last, err := feedRange("2026-12", "", "2026-12-10")
	if err != nil || first.Format("2006-01-02") != "2026-12-01" || last.Format("2006-01-02") != "2026-12-10" {
		t.Fatalf("range = %v to %v, %v", first, last, err)
	}
	if _, last, err := feedRange("2026-12", "", ""); err != nil || last.Format("2006-01-02") != "2026-12-31" {
		t.Fatalf("whole month ends %v, %v", last, err)
	}
	for _, bad := range []string{"2026-11-30", "2027-01-01", "2026-12-32", "10 December"} {
		if _, _, err := feedRange("2026-12", "", bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	first, last, err = feedRange("2027-01", "2026-11", "")
	if err != nil || first.Format("2006-01-02") != "2026-11-01" || last.Format("2006-01-02") != "2027-01-31" {
		t.Fatalf("several months = %v to %v, %v", first, last, err)
	}
	// A run over several months can resume in any of them.
	first, last, err = feedRange("2027-01", "2026-11", "2026-12-10")
	if err != nil || first.Format("2006-01-02") != "2026-11-01" || last.Format("2006-01-02") != "2026-12-10" {
		t.Fatalf("resumed months = %v to %v, %v", first, last, err)
	}
	for _, bad := range []string{"2027-02", "2026", "November"} {
		if _, _, err := feedRange("2027-01", bad, ""); err == nil {
			t.Errorf("the month to go back to %q was accepted", bad)
		}
	}
}

func TestFeedRunMustStayInItsYearFolder(t *testing.T) {
	options := DefaultOptions(ActivityMode)
	options.Feed, options.Month, options.FeedUntil = true, "2027-01", "2026-12"
	options.Output = filepath.Join(t.TempDir(), "2026")
	if _, err := Prepare(options); err != nil {
		t.Fatalf("without month folders: %v", err)
	}
	options.MonthFolders = true
	for _, year := range []string{"2026", "2027"} {
		options.Output = filepath.Join(t.TempDir(), year)
		if _, err := Prepare(options); err == nil {
			t.Errorf("a run over two years was accepted in the %s folder", year)
		}
	}
	options.Output, options.FeedFrom = filepath.Join(t.TempDir(), "2026"), "2026-12-20"
	if _, err := Prepare(options); err != nil {
		t.Fatalf("resumed inside 2026: %v", err)
	}
}

func TestActivityFeedClosesAPhotoLeftOpen(t *testing.T) {
	t.Parallel()
	// A classic activity run starts from an open photo, so the viewer may
	// still be open when a feed run starts.
	feed := newFakeFeed(t, sampleFeed())
	feed.viewer, feed.post = true, 0
	events, err := runFakeFeed(t, feed, t.TempDir(), "2026-11", 100)
	if err != nil {
		t.Fatalf("feed run: %v\n%v", err, events)
	}
	if feed.downloads != 17 || feed.viewer {
		t.Fatalf("%d downloads, viewer open %v", feed.downloads, feed.viewer)
	}
}

func TestActivityFeedToleratesScrollsThatGoTooFar(t *testing.T) {
	t.Parallel()
	for _, overshoot := range []int{5, 20} {
		feed := newFakeFeed(t, sampleFeed())
		feed.overshoot = overshoot
		events, err := runFakeFeed(t, feed, t.TempDir(), "2026-11", 100)
		if err != nil || feed.downloads != 17 {
			t.Fatalf("overshoot %d: %v after %d downloads\n%v", overshoot, err, feed.downloads, events)
		}
	}
}

func TestFeedWaitsForAHeaderToBeWhole(t *testing.T) {
	t.Parallel()
	// The post's header is the last thing on screen and its title is cut
	// off, as on the emulator, so it could be any post at that minute.
	feed := newFakeFeed(t, sampleFeed())
	target := 6
	header := fakeListTop + feed.tops[target] + 167 - fakeListBottom
	for past, want := range map[int]bool{-10: false, 0: false, 1: true} {
		feed.offset = header + past
		screen, err := parseFeedScreen([]byte(feed.dump()))
		if err != nil {
			t.Fatal(err)
		}
		if post := screen.posts[len(screen.posts)-1]; post.hasHeader != want || (want && post.title != "Project") {
			t.Errorf("%dpx past the header: %+v", past, post)
		}
	}
	// The body can still be missing.
	if !sameFeedPost("13:09\x1fTeacher Taj\x1fProject\x1f", "13:09\x1fTeacher Taj\x1fProject\x1fText") {
		t.Error("a post without its body yet did not match")
	}
	if sameFeedPost("13:09\x1fTeacher Taj\x1fProject\x1f", "13:09\x1fTeacher Taj\x1fOther\x1f") {
		t.Error("a different title matched")
	}
}

// Two posts by one teacher at the same minute of neighbouring days are both on
// screen at some point. Each file has to be of the day it is named for.
func TestActivityFeedKeepsPostsOfTheSameMinuteApart(t *testing.T) {
	t.Parallel()
	for _, layout := range []struct {
		titles                  [2]string
		photos, text, overshoot int
	}{
		{[2]string{"Words", "Numbers"}, 3, 175, 0}, // The second title is just below the screen.
		{[2]string{"Words", "Numbers"}, 0, 550, 0},
		{[2]string{"Words", "Words"}, 3, 250, 20},
		{[2]string{" ", " "}, 6, 100, 20},
		{[2]string{"Words", "Numbers"}, 9, 600, 0}, // Nearly as tall as the screen.
	} {
		for _, postsOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q, %d photos, %d text, posts only %v", layout.titles, layout.photos, layout.text, postsOnly), func(t *testing.T) {
				t.Parallel()
				posts := []fakePost{
					{date: "2026-11-18", clock: "10:00", title: "New", photos: 1},
					{date: "2026-11-17", clock: "14:52", title: layout.titles[0], photos: layout.photos, text: layout.text},
					{date: "2026-11-16", clock: "14:52", title: layout.titles[1], photos: 4},
					{date: "2026-11-13", clock: "09:00", title: "Tail", photos: 1},
					{date: "2026-10-30", clock: "09:00", title: "Older", photos: 1},
					{date: "2026-10-10", clock: "09:00", title: "Oldest", photos: 9},
				}
				feed := newFakeFeed(t, posts)
				feed.overshoot = layout.overshoot
				output := t.TempDir()
				if events, err := runFakeFeedOf(t, feed, output, "2026-11", "", "", postsOnly, 100); err != nil {
					t.Fatalf("%v\n%v", err, events)
				}
				if got := shotNames(t, output); len(got) != 4 {
					t.Errorf("posts saved: %v", got)
				}
				want := layout.photos + 6
				if postsOnly {
					want = 0
				}
				if got := savedNames(t, output); len(got) != want {
					t.Errorf("want %d photos, saved %v", want, got)
				}
				for _, name := range visibleNames(t, output) {
					n := slices.IndexFunc(posts, func(p fakePost) bool { return strings.HasPrefix(name, p.date) })
					if isShot(name) {
						checkShot(t, filepath.Join(output, name), posts[n].mark(n), false)
						continue
					}
					img, err := decodeImage(filepath.Join(output, name))
					if err != nil {
						t.Fatal(err)
					}
					if r, _, _, _ := img.At(8, 8).RGBA(); (int(r>>8)+10)/20 != n {
						t.Errorf("%s is a photo of post %d, not %d", name, (int(r>>8)+10)/20, n)
					}
				}
			})
		}
	}
}

func TestSavedFeedPhotosAreInOrder(t *testing.T) {
	t.Parallel()
	feed := newFakeFeed(t, sampleFeed())
	feed.loseEvery, feed.lagEvery = 3, 4
	output := t.TempDir()
	if _, err := runFakeFeed(t, feed, output, "2026-11", 100); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		img, err := decodeImage(filepath.Join(output, fmt.Sprintf("2026-11-17_1805%02d_%03d.jpg", i, i)))
		if err != nil {
			t.Fatal(err)
		}
		if _, g, _, _ := img.At(8, 8).RGBA(); int(g>>8) < i*5-3 || int(g>>8) > i*5+3 {
			t.Fatalf("photo %d holds photo %d", i+1, int(g>>8)/5+1)
		}
	}
}

// The photo viewer turns the page at any swipe speed only when the drag passes
// 60% of the screen width; a shorter one snaps back when the emulator is slow.
func TestViewerSwipeTurnsThePageAtAnySpeed(t *testing.T) {
	t.Parallel()
	drag := activityCoordinates.swipeFrom.x - activityCoordinates.swipeTo.x
	if least := activityScreenSize.width * 70 / 100; drag < least {
		t.Fatalf("the viewer swipe drags %d px, want at least %d", drag, least)
	}
}

// The app can list the same post twice in a row. The run has to follow the second
// one down the feed, not find the first again.
func TestActivityFeedPassesAPostListedTwice(t *testing.T) {
	t.Parallel()
	twice := func(again int) []fakePost {
		return []fakePost{
			{date: "2026-12-02", clock: "13:23", title: "Friends", photos: 2},
			{date: "2026-11-17", clock: "14:53", title: "Numeracy", photos: 9},
			{date: "2026-11-17", clock: "14:53", title: "Numeracy", photos: again},
			{date: "2026-11-16", clock: "12:59", title: "Facts", photos: 1},
			{date: "2026-10-30", clock: "09:00", title: "Older", photos: 9},
			{date: "2026-10-01", clock: "09:00", title: "Oldest", photos: 9},
		}
	}
	for _, test := range []struct {
		name, month      string
		again, downloads int
		warned           bool
	}{
		{"in the month", "2026-11", 9, 10, false},
		{"past the month", "2026-12", 9, 2, false},
		{"with other photos", "2026-11", 6, 10, true},
	} {
		for _, overshoot := range []int{0, 20} {
			t.Run(fmt.Sprintf("%s, overshoot %d", test.name, overshoot), func(t *testing.T) {
				t.Parallel()
				feed := newFakeFeed(t, twice(test.again))
				feed.overshoot = overshoot
				events, err := runFakeFeed(t, feed, t.TempDir(), test.month, 100)
				if err != nil {
					t.Fatalf("%v\n%v", err, events)
				}
				if feed.downloads != test.downloads {
					t.Errorf("downloaded %d photos, want %d", feed.downloads, test.downloads)
				}
				warned := slices.ContainsFunc(events, func(e Event) bool {
					return e.Kind == "warning" && strings.Contains(e.Message, "with 9 photos and again with 6")
				})
				if warned != test.warned {
					t.Errorf("warned = %v\n%v", warned, events)
				}
			})
		}
	}
}
