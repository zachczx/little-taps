package scraper

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"little-taps/internal/alert"
)

// A feed run (beta) walks the Activities feed instead of starting from an
// open photo. For each post dated in the chosen months it opens the post's
// first photo, saves as many photos as the post has, and closes the viewer. It
// also saves a picture of the post itself, for its text (see feed_shot.go).
// A check walks the same posts but opens none: it compares how many photos
// they have with the save folder.
//
// The feed lists posts newest first, with two exceptions seen in the app: it
// loads a batch of about ten posts twice in a row, so the dates jump back up
// and the same posts follow again, and a post can be listed among older ones.
//
// Above the first post of each day the app draws the date onto the screen, so
// the UI dump shows that band only as a gap between posts; the date itself is
// read from a screenshot. Posts of the same day follow each other without a
// gap.

const (
	feedPrefix        = "com.taidii.diibear.busybees:id/"
	feedListID        = feedPrefix + "rv_moment"
	feedHeaderID      = feedPrefix + "text_activity_list_item_date"
	feedTitleID       = feedPrefix + "text_activity_list_item_food"
	feedBodyID        = feedPrefix + "text_activity_list_item_food_option"
	feedTotalID       = feedPrefix + "tv_pic_num"
	feedFirstPhotoID  = feedPrefix + "photo_one"
	feedCommentsID    = feedPrefix + "rl_comments"
	viewerGalleryID   = feedPrefix + "gvp_gallery"
	viewerSaveID      = feedPrefix + "iv_save"
	viewerCloseID     = feedPrefix + "iv_close"
	feedPhotoIDPrefix = feedPrefix + "photo_"
	savedNoticeText   = "saved to phone"
)

const (
	// feedBandHeight is the smallest gap between posts read as a whole date
	// band; the band is 103 pixels high on a 1344x2992 screen. A smaller gap
	// is a band cut off at the top of the list.
	feedBandHeight = 90
	// feedHeaderRoom is how far below the top of the list a scroll leaves the
	// header of the post it brings up, so a scroll that goes a little too far
	// does not cut the header off.
	feedHeaderRoom = 60
	// feedMaxScroll is the longest single scroll, short enough that the post
	// the run follows stays on the screen.
	feedMaxScroll = 1600
	// feedMinScroll is the shortest scroll worth making.
	feedMinScroll = 100
	// feedTailRoom is how much of a tall post stays on screen when its header is
	// scrolled off, enough that a scroll that goes too far leaves some of it.
	feedTailRoom = 1100
	// feedMinTap is the least height of a first photo the run taps.
	feedMinTap = 60
	// feedLookPast is how many days before the chosen months a run reads on,
	// for posts of those months listed among older ones.
	feedLookPast = 14
	// feedMaxRepeats is how many times in a row the feed may go back to newer
	// posts without having listed an older day in between.
	feedMaxRepeats = 3
	// feedRetries is how many times a run waits and tries again when a scroll
	// did not move the feed or a date could not be read.
	feedRetries = 3
)

// feedPost is one post in the feed as the UI dump shows it. Bounds are cut
// to the visible part of the list.
type feedPost struct {
	bounds image.Rectangle
	// band is the gap above the post, where the app draws the date of a new
	// day; bandFull says it is high enough to read.
	band     image.Rectangle
	bandFull bool
	// The header, "14:46 | Teacher Taj", with the title and body under it.
	hasHeader                  bool
	header                     image.Rectangle
	clock, author, title, body string
	// photos is how many photos the post has: the "Total N" label, or the
	// number of thumbnails when there are nine or fewer.
	photos     int
	first      image.Rectangle
	hasFirst   bool
	totalLabel string
	// video says the first item is marked as a video. photos counts it too.
	video bool
	// complete says the whole post is on screen, so photos can be trusted.
	complete bool
}

// key names a post apart from its date: posts are told apart by their time,
// author and text.
func (p feedPost) key() string {
	return strings.Join([]string{p.clock, p.author, p.title, p.body}, "\x1f")
}

// label is a short description of a post for messages.
func (p feedPost) label() string {
	title := strings.TrimSpace(p.title)
	if title == "" {
		title = "untitled post"
	}
	if runes := []rune(title); len(runes) > 40 {
		title = string(runes[:40]) + "…"
	}
	return fmt.Sprintf("%s %q", p.clock, title)
}

// feedScreen is the part of a UI dump a feed run needs: the feed's posts, or
// the photo viewer's buttons.
type feedScreen struct {
	feed  bool
	list  image.Rectangle
	posts []feedPost

	viewer bool
	// player says a video is on show: in the photo viewer, or, if viewer is
	// false, in the app's separate player.
	player bool
	// notice is the app's "saved to phone" box, which swallows a swipe
	// while it shows.
	notice      bool
	save, close coordinate
	hasSave     bool
	hasClose    bool
	anrVisible  bool
	anrWait     coordinate
	hasANRWait  bool
}

// signature changes whenever a scroll moved the feed.
func (s feedScreen) signature() string {
	var b strings.Builder
	for _, post := range s.posts {
		fmt.Fprintf(&b, "%v|%s;", post.bounds, post.key())
	}
	return b.String()
}

func parseBounds(bounds string) (image.Rectangle, bool) {
	var x1, y1, x2, y2 int
	if _, err := fmt.Sscanf(strings.TrimSpace(bounds), "[%d,%d][%d,%d]", &x1, &y1, &x2, &y2); err != nil {
		return image.Rectangle{}, false
	}
	if x2 <= x1 || y2 <= y1 {
		return image.Rectangle{}, false
	}
	return image.Rect(x1, y1, x2, y2), true
}

func center(r image.Rectangle) coordinate {
	return coordinate{x: (r.Min.X + r.Max.X) / 2, y: (r.Min.Y + r.Max.Y) / 2}
}

func parseFeedScreen(data []byte) (feedScreen, error) {
	var root uiHierarchy
	if err := xml.Unmarshal(data, &root); err != nil {
		return feedScreen{}, fmt.Errorf("parse Android UI XML: %w", err)
	}
	var screen feedScreen
	var visit func(uiNode) error
	visit = func(node uiNode) error {
		if node.Text == savedNoticeText {
			screen.notice = true
		}
		switch node.ResourceID {
		case feedListID:
			list, ok := parseBounds(node.Bounds)
			if !ok {
				return fmt.Errorf("the feed list has no bounds: %q", node.Bounds)
			}
			screen.feed, screen.list = true, list
			above := list.Min.Y
			for _, child := range node.Children {
				post, err := parseFeedPost(child, list, above)
				if err != nil {
					return err
				}
				if post.bounds.Empty() {
					continue
				}
				screen.posts = append(screen.posts, post)
				above = post.bounds.Max.Y
			}
			return nil
		case viewerGalleryID:
			screen.viewer = true
		case videoPlayerID:
			screen.player = true
		case viewerSaveID:
			if r, ok := parseBounds(node.Bounds); ok {
				screen.save, screen.hasSave = center(r), true
			}
		case viewerCloseID:
			if r, ok := parseBounds(node.Bounds); ok {
				screen.close, screen.hasClose = center(r), true
			}
		case anrWaitID:
			screen.anrVisible = true
			if r, ok := parseBounds(node.Bounds); ok {
				screen.anrWait, screen.hasANRWait = center(r), true
			}
		case anrCloseID:
			screen.anrVisible = true
		}
		for _, child := range node.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, node := range root.Nodes {
		if err := visit(node); err != nil {
			return feedScreen{}, err
		}
	}
	return screen, nil
}

// parseFeedPost reads one child of the feed list; above is where the
// previous post, or the list, ends.
func parseFeedPost(node uiNode, list image.Rectangle, above int) (feedPost, error) {
	var post feedPost
	bounds, ok := parseBounds(node.Bounds)
	if !ok {
		return post, nil
	}
	post.bounds = bounds
	if gap := bounds.Min.Y - above; gap > 0 {
		post.band = image.Rect(list.Min.X, above, list.Max.X, bounds.Min.Y)
		post.bandFull = gap >= feedBandHeight
	}
	thumbnails := 0
	var visit func(uiNode) error
	visit = func(n uiNode) error {
		switch {
		case n.ResourceID == feedHeaderID:
			clock, author, found := strings.Cut(n.Text, "|")
			clock = strings.TrimSpace(clock)
			if _, err := time.Parse("15:04", clock); err != nil || len(clock) != 5 {
				return fmt.Errorf("a feed post's header reads %q, not a time and author", n.Text)
			}
			post.hasHeader, post.clock = true, clock
			post.header, _ = parseBounds(n.Bounds)
			if found {
				post.author = strings.TrimSpace(author)
			}
		case n.ResourceID == feedTitleID:
			post.title = n.Text
		case n.ResourceID == feedBodyID:
			post.body = n.Text
		case n.ResourceID == feedTotalID:
			post.totalLabel = strings.TrimSpace(n.Text)
		case n.ResourceID == feedCommentsID:
			post.complete = true
		case n.ResourceID == videoBadgeID:
			post.video = true
		case strings.HasPrefix(n.ResourceID, feedPhotoIDPrefix):
			thumbnails++
			if n.ResourceID == feedFirstPhotoID {
				if r, ok := parseBounds(n.Bounds); ok && r.Dy() >= feedMinTap {
					post.first, post.hasFirst = r, true
				}
			}
		}
		for _, child := range n.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Children {
		if err := visit(child); err != nil {
			return feedPost{}, err
		}
	}
	// The title of a header cut off at the bottom of the list is not in the dump,
	// so the post cannot be told from another one yet.
	post.hasHeader = post.hasHeader && post.header.Max.Y < list.Max.Y
	// Bounds are cut to the screen, so a post that ends above the bottom of
	// the list is all there even without the comment row.
	if bounds.Max.Y < list.Max.Y {
		post.complete = true
	}
	if !post.complete {
		return post, nil
	}
	if post.totalLabel != "" {
		total, found := strings.CutPrefix(post.totalLabel, "Total")
		count, err := strconv.Atoi(strings.TrimSpace(total))
		if !found || err != nil || count < 1 {
			return feedPost{}, fmt.Errorf("a feed post's photo count reads %q, not Total N", post.totalLabel)
		}
		post.photos = count
	} else {
		post.photos = thumbnails
	}
	return post, nil
}

// feedMonth parses a month, YYYY-MM, into its first and last days in
// Singapore time.
func feedMonth(month string) (time.Time, time.Time, error) {
	location, err := singapore()
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	first, err := time.ParseInLocation("2006-01", month, location)
	if err != nil || first.Format("2006-01") != month {
		return time.Time{}, time.Time{}, fmt.Errorf("feed month must be YYYY-MM: %q", month)
	}
	return first, first.AddDate(0, 1, -1), nil
}

// feedRange is the first and last days a feed run saves: month and the months
// before it back to until, or only month when until is empty. The last day is
// from, YYYY-MM-DD, when an earlier run already saved the newer days.
func feedRange(month, until, from string) (time.Time, time.Time, error) {
	first, last, err := feedMonth(month)
	if err != nil {
		return first, last, err
	}
	if until != "" {
		oldest, _, err := feedMonth(until)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		if oldest.After(first) {
			return time.Time{}, time.Time{}, fmt.Errorf("the feed is read from new to old, so the month to go back to, %s, must not be after %s", until, month)
		}
		first = oldest
	}
	if from == "" {
		return first, last, nil
	}
	day, err := time.ParseInLocation("2006-01-02", from, first.Location())
	if err != nil || day.Format("2006-01-02") != from {
		return time.Time{}, time.Time{}, fmt.Errorf("the date to resume from must be YYYY-MM-DD: %q", from)
	}
	if day.Before(first) || day.After(last) {
		return time.Time{}, time.Time{}, fmt.Errorf("the date to resume from, %s, is not in %s", from, feedMonths(first, last))
	}
	return first, day, nil
}

// feedMonths names the months from first to last for messages.
func feedMonths(first, last time.Time) string {
	oldest, newest := first.Format("January 2006"), last.Format("January 2006")
	if oldest == newest {
		return oldest
	}
	return oldest + " to " + newest
}

// errFeedRepeated means the feed kept going back to newer posts without
// listing any older ones.
var errFeedRepeated = errors.New("the feed repeated newer posts")

type feedRun struct {
	adb     *adbClient
	undated *undatedPhotos
	layout  saveLayout
	first   time.Time
	last    time.Time
	// resumed says the user chose the last day, so the run looks for it
	// wherever the feed is.
	resumed bool
	// startNote says that the run started from the day on screen, or is empty.
	startNote  string
	maxPhotos  int
	attempts   int
	monitor    *progressMonitor
	saved      int
	posts      int
	screenshot image.Image
	// minuteUse counts the posts seen at each date and minute, so a second
	// post at the same minute gets its own file names; ordinals remembers
	// which ordinal each post got.
	minuteUse map[string]int
	ordinals  map[string]int
	// done holds the posts already saved or checked, which the feed may list
	// again.
	done map[string]bool
	// counts is how many photos each post in done has.
	counts map[string]int
	// lowered holds the posts the run moved the feed back for once, and shots
	// counts the pictures of posts saved.
	lowered map[string]bool
	shots   int
	// notSaved names the videos passed over because they could not be saved.
	notSaved []string
	// repeatedAt is the oldest day the feed had reached when it last went back
	// to newer posts, and repeats counts how often it did so from there.
	repeatedAt time.Time
	repeats    int
	// unread counts the dates in a row that could not be read.
	unread int
	// check is set for a run that counts photos instead of saving them.
	check *feedCheck
	// postsOnly is set for a run that saves only the pictures of posts, which
	// saved then counts.
	postsOnly bool
}

// feedAnchor is the post the run follows across scrolls: the last post it
// dealt with, or the next one it will open.
type feedAnchor struct {
	key     string
	date    time.Time
	handled bool
	// tail says the run scrolled past the header of a handled post, which is too
	// tall for the next post to show under it otherwise.
	tail bool
}

func runActivityFeed(ctx context.Context, adb *adbClient, undated *undatedPhotos, layout saveLayout, month, until, from string, check, postsOnly bool, maxPhotos, attempts int, notify *alert.Notifier, stallAfter time.Duration) (runErr error) {
	first, last, err := feedRange(month, until, from)
	if err != nil {
		return err
	}
	if err := runPreflight(ctx, adb, ActivityMode, attendanceCoordinates{}); err != nil {
		return err
	}
	run := &feedRun{
		adb: adb, undated: undated, layout: layout, first: first, last: last, resumed: from != "",
		maxPhotos: maxPhotos, attempts: attempts, postsOnly: postsOnly,
		minuteUse: map[string]int{}, ordinals: map[string]int{}, done: map[string]bool{}, counts: map[string]int{}, lowered: map[string]bool{},
	}
	if check {
		if run.check, err = newFeedCheck(layout.root, first, last, adb.emit); err != nil {
			return err
		}
	}
	run.monitor = newProgressMonitor(ctx, stallAfter, notify.Alert, notify.Finish)
	defer run.monitor.Close()
	defer func() { run.monitor.Ended(ctx, "Activity feed", runErr) }()
	if err := run.leaveOpenViewer(ctx); err != nil {
		return err
	}
	finding := "Finding " + last.Format("January 2006") + " in the feed"
	if from != "" {
		finding = "Finding " + from + " in the feed to resume from; newer posts are not read"
	}
	adb.emit(Event{Kind: "progress", Message: finding})
	anchor, err := run.seek(ctx)
	if err != nil {
		return err
	}
	message, err := run.walk(ctx, anchor)
	if err != nil {
		return err
	}
	if run.check != nil {
		message = run.check.summary() + run.startNote
		adb.emit(Event{Kind: "progress", Message: message})
		run.monitor.FinishAlert(message)
		return nil
	}
	if !postsOnly {
		message += run.shotsSummary() + run.notSavedSummary()
	}
	if run.startNote != "" {
		message += "." + run.startNote
	}
	adb.emit(Event{Kind: "progress", Message: message, Saved: run.saved})
	run.monitor.FinishAlert(fmt.Sprintf("Activity feed finished %s: %s saved. %s", feedMonths(first, last), run.savedCount(), message))
	return nil
}

// read reads the screen, and drops the screenshot of the one before.
func (r *feedRun) read(ctx context.Context) (feedScreen, error) {
	_, screen, err := r.adb.readScreen(ctx, "the Activities feed")
	if err == nil {
		r.screenshot = nil
	}
	return screen, err
}

// readScreen dumps the screen, tapping Wait on an "isn't responding" dialog. It
// returns the dump too, for what a feedScreen does not hold. where names the
// screen to reopen if the app has crashed.
func (a *adbClient) readScreen(ctx context.Context, where string) ([]byte, feedScreen, error) {
	for attempt := 0; attempt < 3; attempt++ {
		data, err := a.dumpUI(ctx)
		if err != nil {
			return nil, feedScreen{}, err
		}
		screen, err := parseFeedScreen(data)
		if err != nil {
			return nil, feedScreen{}, err
		}
		if !screen.anrVisible {
			return data, screen, nil
		}
		if !screen.hasANRWait {
			return nil, feedScreen{}, fmt.Errorf("%w is blocking the screen without a Wait button, so Small Wonder may have crashed; reopen %s and start again", errANRDialog, where)
		}
		a.emit(Event{Kind: "warning", Message: "Android showed 'isn't responding' dialog; tapping Wait"})
		if err := a.tap(ctx, screen.anrWait); err != nil {
			return nil, feedScreen{}, err
		}
		if err := a.settle(ctx, 1500*time.Millisecond); err != nil {
			return nil, feedScreen{}, err
		}
	}
	return nil, feedScreen{}, fmt.Errorf("%w persisted after tapping Wait; check the emulator", errANRDialog)
}

// readFeed reads the screen and requires the feed on it.
func (r *feedRun) readFeed(ctx context.Context) (feedScreen, error) {
	screen, err := r.read(ctx)
	if err != nil {
		return feedScreen{}, err
	}
	if !screen.feed {
		return feedScreen{}, errors.New("the Activities feed is not on screen; open Activities in Small Wonder and start again")
	}
	return screen, nil
}

// leaveOpenViewer closes a photo viewer left open when the run starts, as
// one is for a classic activity run, so the run starts from the feed under it.
func (r *feedRun) leaveOpenViewer(ctx context.Context) error {
	screen, err := r.read(ctx)
	if err != nil {
		return err
	}
	if screen.feed || !(screen.viewer || screen.player) || !screen.hasClose {
		return nil
	}
	r.adb.emit(Event{Kind: "progress", Message: "Closing the open photo or video to start from the Activities feed"})
	return r.closeViewer(ctx, screen)
}

// bandDate reads the date drawn in a post's band, taking one screenshot per
// screen read.
func (r *feedRun) bandDate(ctx context.Context, post feedPost) (time.Time, error) {
	date, err := r.readDate(ctx, post.band, post)
	if err == nil {
		r.unread = 0
	}
	return date, err
}

// readDate reads the date drawn in band, which is that of post.
func (r *feedRun) readDate(ctx context.Context, band image.Rectangle, post feedPost) (time.Time, error) {
	if r.screenshot == nil {
		data, err := r.adb.screencap(ctx)
		if err != nil {
			return time.Time{}, fmt.Errorf("take a screenshot to read the feed's dates: %w", err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return time.Time{}, fmt.Errorf("read the feed screenshot: %w", err)
		}
		r.screenshot = img
	}
	date, err := readBandDate(r.screenshot, band)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the date above %s: %w", post.label(), err)
	}
	return date, nil
}

// scroll moves the feed up by distance pixels, so later posts come into view;
// a negative distance moves it back. The swipe is slow, so the list stops
// close to where the finger lifts.
func (r *feedRun) scroll(ctx context.Context, screen feedScreen, distance int) error {
	x := screen.list.Min.X + 90
	from := screen.list.Max.Y - 100
	if distance < 0 {
		from = screen.list.Min.Y + 100
	}
	if err := r.adb.swipe(ctx, coordinate{x, from}, coordinate{x, from - distance}, r.adb.paced(1500*time.Millisecond)); err != nil {
		return err
	}
	r.monitor.Progress()
	return r.adb.settle(ctx, 1200*time.Millisecond)
}

// scrollAgain waits for a feed that a scroll did not move, which may still be
// loading posts or have missed the swipe, and scrolls again. It returns the
// screen and whether the feed moved; one that never does is at its end.
func (r *feedRun) scrollAgain(ctx context.Context, screen feedScreen, distance int) (feedScreen, bool, error) {
	before := screen.signature()
	for attempt := 1; attempt <= feedRetries; attempt++ {
		if err := r.adb.settle(ctx, time.Duration(attempt)*2*time.Second); err != nil {
			return feedScreen{}, false, err
		}
		for _, scroll := range []bool{false, true} {
			if scroll {
				if err := r.scroll(ctx, screen, distance); err != nil {
					return feedScreen{}, false, err
				}
			}
			after, err := r.readFeed(ctx)
			if err != nil {
				return feedScreen{}, false, err
			}
			if after.signature() != before {
				return after, true, nil
			}
		}
	}
	return screen, false, nil
}

// waitUnread waits before the screen is read again after a date on it could
// not be read, as when the feed was still moving. It returns err once that has
// happened too often in a row.
func (r *feedRun) waitUnread(ctx context.Context, err error) error {
	if r.unread++; r.unread > feedRetries || ctx.Err() != nil {
		return err
	}
	r.adb.emit(Event{Kind: "retry", Message: fmt.Sprintf("Could not read a date in the feed (%d/%d); reading the screen again: %v", r.unread, feedRetries, err)})
	return r.adb.settle(ctx, 2*time.Second)
}

// seek finds a dated post to start from. Posts above the first date band on
// screen are of later days, so they can be passed over only when that band's
// date is the last day to save or later, or at the top of the feed, where
// nothing is above the first band. Otherwise the feed is scrolled back until one
// holds. For a day to resume from, the band must be of a later day: a batch the
// feed repeats can start part-way through a day, under a band of its own.
//
// A feed the user left on a day of the newest month is taken as the place to
// start, without scrolling back for newer days. The first date found decides
// that: one from an older month means the user did not go to the month.
func (r *feedRun) seek(ctx context.Context) (feedAnchor, error) {
	screen, err := r.readFeed(ctx)
	if err != nil {
		return feedAnchor{}, err
	}
	dated := false
seeking:
	for attempt := 0; attempt < 60; attempt++ {
		var start *feedAnchor
		for _, post := range screen.posts {
			if !post.bandFull || !post.hasHeader {
				continue
			}
			date, err := r.bandDate(ctx, post)
			if err != nil {
				if err := r.waitUnread(ctx, err); err != nil {
					return feedAnchor{}, err
				}
				if screen, err = r.readFeed(ctx); err != nil {
					return feedAnchor{}, err
				}
				continue seeking
			}
			start = &feedAnchor{key: post.key(), date: date}
			if date.After(r.last) || (!r.resumed && date.Equal(r.last)) {
				return *start, nil
			}
			if !dated && !r.resumed && date.Format("2006-01") == r.last.Format("2006-01") {
				r.startOnScreen(date)
				return *start, nil
			}
			dated = true
			break
		}
		if err := r.scroll(ctx, screen, -feedMaxScroll); err != nil {
			return feedAnchor{}, err
		}
		after, err := r.readFeed(ctx)
		if err != nil {
			return feedAnchor{}, err
		}
		if after.signature() == screen.signature() {
			moved := false
			if after, moved, err = r.scrollAgain(ctx, screen, -feedMaxScroll); err != nil {
				return feedAnchor{}, err
			}
			if !moved {
				// The feed did not move back, so it is at its top.
				if start == nil {
					return feedAnchor{}, errors.New("could not read a date at the top of the feed; check the Activities feed is open")
				}
				return *start, nil
			}
		}
		screen = after
	}
	return feedAnchor{}, errors.New("could not find where to start in the feed; scroll the Activities feed near the month, or near the date to resume from, and start again")
}

// startOnScreen starts the run from date, the newest day on screen, and notes
// that newer days of the month were left out.
func (r *feedRun) startOnScreen(date time.Time) {
	day, month := date.Format("2006-01-02"), date.Format("January 2006")
	r.adb.emit(Event{Kind: "progress", Message: "Starting from " + day + ", the newest date on screen", Current: day})
	r.startNote = fmt.Sprintf(" The run started from %s, the newest date on screen, so any newer posts of %s were not read.", day, month)
	// The feed can list the newer days again further down.
	r.last = date
	if r.check != nil {
		r.check.last, r.check.next = date, date
	}
}

// goBack notes that the feed went from date back to the newer day, and fails
// when it keeps doing so without listing older posts.
func (r *feedRun) goBack(date, day time.Time) error {
	if r.repeatedAt.IsZero() || date.Before(r.repeatedAt) {
		r.repeatedAt, r.repeats = date, 0
	}
	from, to := date.Format("2006-01-02"), day.Format("2006-01-02")
	if r.repeats++; r.repeats >= feedMaxRepeats {
		return fmt.Errorf("%w: it went back from %s to %s %d times without listing older posts, so the app may not load any", errFeedRepeated, from, to, r.repeats)
	}
	r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("The app lists posts from %s below %s; skipping any already read", to, from), Current: to, Saved: r.saved})
	return nil
}

// errFeedLimit stops a feed run at its photo limit.
var errFeedLimit = errors.New("photo limit reached")

// walk goes down the feed from anchor, saving or checking each post of the
// chosen months, and returns why it stopped.
func (r *feedRun) walk(ctx context.Context, anchor feedAnchor) (string, error) {
	// lost counts the times the run lost the anchor; reach shortens scrolls
	// after that, for a device whose scrolls carry on past the finger.
	lost, lostAt, reach := 0, "", 1.0
	previous, scrolled := "", 0
	passing := time.Time{}
	// older is the first day before the chosen months, once the run is past
	// them and only looks for posts listed out of order.
	older := time.Time{}
	// end is the post listed just before the older ones, and past counts the
	// scrolls made since.
	end, past := feedAnchor{}, 0
	reached := func() (string, error) {
		if err := r.returnTo(ctx, end, past); err != nil {
			return "", err
		}
		read := fmt.Sprintf("from %d posts", r.posts)
		if r.postsOnly {
			read = fmt.Sprintf("of the %d read", r.posts)
		}
		return fmt.Sprintf("Reached posts from %s, before %s; saved %s %s", older.Format("2006-01-02"), r.first.Format("January 2006"), r.savedCount(), read), nil
	}
walking:
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		screen, err := r.readFeed(ctx)
		if err != nil {
			return "", err
		}
		ended := false
		if previous != "" && screen.signature() == previous {
			moved := false
			if screen, moved, err = r.scrollAgain(ctx, screen, scrolled); err != nil {
				return "", err
			}
			ended = !moved
		}
		if ended {
			if !anchor.handled {
				r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("The feed ended before the last post on %s was all on screen, so its photos were not read", anchor.date.Format("2006-01-02"))})
			}
			if r.check != nil {
				// The last day read is complete unless a post of it was not.
				oldest := anchor.date
				if anchor.handled {
					oldest = oldest.AddDate(0, 0, -1)
				}
				r.check.reportAfter(oldest)
			}
			if !older.IsZero() {
				return reached()
			}
			return "Reached the end of the feed", nil
		}
		previous = ""
		at, err := r.place(ctx, screen, anchor)
		if err != nil {
			if err := r.waitUnread(ctx, err); err != nil {
				return "", err
			}
			continue
		}
		if at < 0 {
			// A scroll went further than asked: move back a little, and
			// scroll less from now on.
			if lostAt != anchor.key {
				lost, lostAt = 0, anchor.key
			}
			reach = max(0.25, reach/2)
			if lost++; lost > 3 {
				return "", fmt.Errorf("lost the place in the feed after a post on %s; scroll the feed back to it and start again", anchor.date.Format("2006-01-02"))
			}
			if err := r.scroll(ctx, screen, -600); err != nil {
				return "", err
			}
			continue
		}
		date := anchor.date
		// on is where the anchor is on screen. The app can list the same post twice
		// in a row, and looking for the second one again would find the first.
		on := at
		for i := at; i < len(screen.posts); i++ {
			post := screen.posts[i]
			if i > at {
				if !post.hasHeader || (!post.band.Empty() && !post.bandFull) {
					break
				}
				if post.bandFull {
					day, err := r.bandDate(ctx, post)
					if err != nil {
						if err := r.waitUnread(ctx, err); err != nil {
							return "", err
						}
						continue walking
					}
					if day.After(date) {
						if err := r.goBack(date, day); err != nil {
							if !older.IsZero() {
								// The chosen months were already read.
								return reached()
							}
							return "", err
						}
					}
					date = day
				}
			} else if anchor.handled {
				continue
			}
			on = i
			inRange := !date.After(r.last) && !date.Before(r.first)
			if inRange && !r.done[donePost(date, post)] {
				lower, err := r.needsLowering(screen, post, date)
				if err != nil {
					return "", err
				}
				if lower {
					anchor = feedAnchor{key: post.key(), date: date}
					if err := r.scroll(ctx, screen, post.header.Min.Y-screen.list.Min.Y-feedShotRoom); err != nil {
						return "", err
					}
					continue walking
				}
			}
			switch {
			case date.After(r.last):
				if !date.Equal(passing) {
					passing = date
					r.adb.emit(Event{Kind: "progress", Message: "Passing posts from " + date.Format("2006-01-02"), Current: date.Format("2006-01-02"), Saved: r.saved})
				}
				anchor = feedAnchor{key: post.key(), date: date, handled: true}
				continue
			case date.Before(r.first):
				if older.IsZero() {
					older = date
					if i > at {
						// All of its header is on screen by now, so its key
						// has the title and body.
						end = feedAnchor{key: screen.posts[i-1].key(), date: anchor.date}
					}
					if r.check != nil {
						r.check.reportAfter(date)
					}
					r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Reached %s; reading on for posts of %s listed among older ones", date.Format("2006-01-02"), feedMonths(r.first, r.last)), Current: date.Format("2006-01-02"), Saved: r.saved})
				}
				if date.Before(r.first.AddDate(0, 0, -feedLookPast)) {
					return reached()
				}
				anchor = feedAnchor{key: post.key(), date: date, handled: true}
				continue
			case !post.complete || (post.photos > 0 && !post.hasFirst):
				// Bring the post up the screen to see all of it.
				anchor = feedAnchor{key: post.key(), date: date}
			case r.done[donePost(date, post)]:
				r.noteRepeat(date, post)
				anchor = feedAnchor{key: post.key(), date: date, handled: true}
				continue
			case r.check != nil:
				r.check.add(date, post.photos)
				r.setDone(date, post)
				r.posts++
				r.monitor.Progress()
				anchor = feedAnchor{key: post.key(), date: date, handled: true}
				continue
			default:
				if err := r.savePost(ctx, screen, post, date); errors.Is(err, errFeedLimit) {
					return fmt.Sprintf("Stopped at the %d-photo limit on %s", r.maxPhotos, date.Format("2006-01-02")), nil
				} else if err != nil {
					return "", err
				}
				r.setDone(date, post)
				anchor = feedAnchor{key: post.key(), date: date, handled: true}
				continue walking
			}
			break
		}
		post := screen.posts[on]
		header := post.header.Min.Y - screen.list.Min.Y
		distance := header - feedHeaderRoom
		tail := anchor.handled && post.complete && (on == 0 && anchor.tail || distance < feedMinScroll)
		if tail {
			// Leave the end of the post on screen, to be followed by the next one.
			anchor.tail = true
			distance = max(feedMinScroll, post.bounds.Max.Y-screen.list.Min.Y-feedTailRoom)
		}
		if !anchor.handled && r.check == nil {
			if room := header - feedShotRoom; room >= feedMinScroll {
				distance = room
			} else {
				// The post is as low as its picture allows and still not all on
				// screen, so picture what shows, which starts with its text.
				p, err := r.newOpenPost(post, anchor.date)
				if err != nil {
					return "", err
				}
				if err := r.saveShot(ctx, screen, p); err != nil {
					return "", err
				}
			}
		}
		if distance < feedMinScroll {
			return "", fmt.Errorf("the post %s on %s is too tall to read on one screen", post.label(), anchor.date.Format("2006-01-02"))
		}
		r.unread = 0
		previous = screen.signature()
		scrolled = int(float64(min(distance, feedMaxScroll)) * reach)
		if !older.IsZero() {
			past++
		}
		if err := r.scroll(ctx, screen, scrolled); err != nil {
			return "", err
		}
	}
}

// returnTo scrolls the feed back to end, the last post before the older ones a
// run reads on through, and leaves it at the top of the list. The first whole
// date band on screen is then of the older days, so a run of the month before
// starts from its newest day, and another run of the same month goes back up
// for its own. past is how many scrolls the run made below end.
//
// Everything is saved by now, so a post that is not found again is only a
// warning.
func (r *feedRun) returnTo(ctx context.Context, end feedAnchor, past int) error {
	if end.key == "" {
		return nil
	}
	day := end.date.Format("2006-01-02")
	r.adb.emit(Event{Kind: "progress", Message: "Scrolling back to the last post of " + end.date.Format("January 2006"), Current: day, Saved: r.saved})
	err := r.scrollBackTo(ctx, end.key, 2*past+10)
	if err == nil || ctx.Err() != nil {
		return err
	}
	r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not scroll the feed back to the last post on %s: %v", day, err), Current: day, Saved: r.saved})
	return nil
}

// scrollBackTo scrolls the feed back until the post with key is at the top of
// the list, or as near to it as a feed that ends soon after lets it go, in at
// most limit scrolls.
func (r *feedRun) scrollBackTo(ctx context.Context, key string, limit int) error {
	found, reach := false, 1.0
	// raised is the screen before the last scroll that brought the post up.
	raised := ""
	for range limit {
		screen, err := r.readFeed(ctx)
		if err != nil {
			return err
		}
		// The whole key has to match. A post at the bottom of the screen
		// without its title yet could be another one by the same teacher. A
		// header at the very top may be cut off, so it counts as gone past.
		below, whole := 0, false
		for _, post := range screen.posts {
			if post.hasHeader && post.key() == key {
				found = true
				below = post.header.Min.Y - screen.list.Min.Y
				whole = below > 0
			}
		}
		distance := -feedMaxScroll
		switch {
		case whole:
			below -= feedHeaderRoom
			if below < 100 || screen.signature() == raised {
				return nil
			}
			raised = screen.signature()
			distance = int(float64(min(below, feedMaxScroll)) * reach)
		case found:
			// The last scroll went past it: move back a little, and scroll
			// less from now on.
			reach = max(0.25, reach/2)
			distance = -600
		}
		if err := r.scroll(ctx, screen, distance); err != nil {
			return err
		}
	}
	return fmt.Errorf("it was not at the top of the list after %d scrolls", limit)
}

// place is the index on screen of the post the run follows, or -1. Posts of
// different days can have the same time, author and text, so the date the app
// draws has to be the anchor's too: a photo must never get another day's date.
func (r *feedRun) place(ctx context.Context, screen feedScreen, anchor feedAnchor) (int, error) {
	if anchor.tail && len(screen.posts) > 0 && !screen.posts[0].hasHeader {
		return 0, nil
	}
	for i, post := range screen.posts {
		if !post.hasHeader || !sameFeedPost(post.key(), anchor.key) {
			continue
		}
		date, err := r.dateOf(ctx, screen, i)
		if err != nil {
			return -1, err
		}
		if date.Equal(anchor.date) {
			return i, nil
		}
	}
	return -1, nil
}

// dateOf reads the date of post i on screen: from the nearest band above it, or
// from the date the app keeps drawn over the top of the list.
func (r *feedRun) dateOf(ctx context.Context, screen feedScreen, i int) (time.Time, error) {
	for j := i; j >= 0; j-- {
		if screen.posts[j].bandFull {
			return r.readDate(ctx, screen.posts[j].band, screen.posts[i])
		}
	}
	top := screen.list
	top.Max.Y = top.Min.Y + feedPinnedBand
	return r.readDate(ctx, top, screen.posts[i])
}

// sameFeedPost compares two post keys. The UI dump leaves out views below the
// list, so an empty title or body is taken as one not yet on screen.
func sameFeedPost(a, b string) bool {
	x, y := strings.Split(a, "\x1f"), strings.Split(b, "\x1f")
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		// Fields 0 and 1 are the clock and author, always in the header.
		if x[i] != y[i] && (i < 2 || (x[i] != "" && y[i] != "")) {
			return false
		}
	}
	return true
}

// donePost names a post in feedRun.done.
func donePost(date time.Time, post feedPost) string {
	return date.Format("2006-01-02") + "\x1f" + post.key()
}

// setDone notes that a post was saved or checked.
func (r *feedRun) setDone(date time.Time, post feedPost) {
	r.done[donePost(date, post)] = true
	r.counts[donePost(date, post)] = post.photos
}

// noteRepeat warns once when a post the run passes over, as one it already read,
// has another number of photos, so it may be a post of its own.
func (r *feedRun) noteRepeat(date time.Time, post feedPost) {
	key := donePost(date, post)
	had, ok := r.counts[key]
	if !ok || had == post.photos {
		return
	}
	delete(r.counts, key)
	day := date.Format("2006-01-02")
	r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("The app lists %s on %s with %d photos and again with %d; only the first was read, so check the other in the app", post.label(), day, had, post.photos), Current: day, Saved: r.saved})
}

// ordinal numbers the posts at one date and minute in feed order, from 0, so
// each gets its own file names.
func (r *feedRun) ordinal(date time.Time, post feedPost) int {
	day := date.Format("2006-01-02")
	full := donePost(date, post)
	if n, ok := r.ordinals[full]; ok {
		return n
	}
	minute := day + " " + post.clock
	n := r.minuteUse[minute]
	r.minuteUse[minute] = n + 1
	r.ordinals[full] = n
	return n
}

// feedPhotoName names a post's photo index i the way activity photos are
// named, YYYY-MM-DD_HHMMSS_NNN: the time is the post's plus i seconds, so
// photos sort in order, and a second post at the same minute numbers its
// photos from 1000.
func feedPhotoName(stamp time.Time, ordinal, i int) string {
	return fmt.Sprintf("%s_%s_%03d", stamp.Format("2006-01-02"), stamp.Add(time.Duration(i)*time.Second).Format("150405"), ordinal*1000+i)
}

// savedItems finds the photos and videos of a post already saved, in any folder
// the layout keeps the date's photos in. An item not saved has an empty name.
func (r *feedRun) savedItems(stamp time.Time, ordinal, items int) []string {
	files := make([]string, items)
	for i := range files {
		files[i] = r.savedFile(stamp, feedPhotoName(stamp, ordinal, i), append([]string{".jpg", ".png", ".gif", ".jpeg"}, videoExts...))
	}
	return files
}

// savedFile finds the file name with one of exts, or returns an empty name.
func (r *feedRun) savedFile(stamp time.Time, name string, exts []string) string {
	for _, dir := range r.layout.lookIn(stamp) {
		for _, ext := range exts {
			file := filepath.Join(dir, name+ext)
			if _, err := os.Stat(file); err == nil {
				return file
			}
		}
	}
	return ""
}

// postTime is the date and time a post was made.
func postTime(date time.Time, clock string) (time.Time, error) {
	parsed, err := time.Parse("15:04", clock)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(date.Year(), date.Month(), date.Day(), parsed.Hour(), parsed.Minute(), 0, 0, date.Location()), nil
}

// openPost is a post whose photos and videos are being saved.
type openPost struct {
	feedPost
	day     string
	stamp   time.Time
	ordinal int
	dest    string
}

// base is where the post's item i is saved, without its extension.
func (p openPost) base(i int) string {
	return filepath.Join(p.dest, feedPhotoName(p.stamp, p.ordinal, i))
}

// taken is the time the post's item i is dated. The filename keeps the post's
// own time, which finds the item again.
func (p openPost) taken(i int) time.Time {
	taken := p.stamp
	if cutoff := lateCutoff(taken); taken.After(cutoff) {
		taken = cutoff
	}
	return taken.Add(time.Duration(i) * time.Second)
}

// contents says what the post holds, as far as the feed shows it.
func (p openPost) contents() string {
	switch {
	case p.video && p.photos == 1:
		return "1 video"
	case p.video:
		return fmt.Sprintf("%d items, the first a video", p.photos)
	}
	return fmt.Sprintf("%d photos", p.photos)
}

// newOpenPost works out where the photos of a post on date are saved.
func (r *feedRun) newOpenPost(post feedPost, date time.Time) (openPost, error) {
	stamp, err := postTime(date, post.clock)
	if err != nil {
		return openPost{}, err
	}
	return openPost{feedPost: post, day: date.Format("2006-01-02"), stamp: stamp, ordinal: r.ordinal(date, post), dest: r.layout.dir(date)}, nil
}

// savePost pictures a post, opens its first photo or video, saves the items not
// yet saved, and closes the viewer. A video that cannot be saved is noted and passed over.
func (r *feedRun) savePost(ctx context.Context, screen feedScreen, post feedPost, date time.Time) error {
	r.posts++
	if r.postsOnly {
		return r.pictureOnly(ctx, screen, post, date)
	}
	before := r.saved
	defer func() {
		if r.saved > before {
			r.orderLatePhotos(date)
		}
	}()
	p, err := r.newOpenPost(post, date)
	if err != nil {
		return err
	}
	day, stamp := p.day, p.stamp
	if err := r.saveShot(ctx, screen, p); err != nil {
		return err
	}
	if post.photos == 0 {
		r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("%s on %s has no photos", post.label(), day), Current: day, Saved: r.saved})
		return nil
	}
	files := r.savedItems(stamp, p.ordinal, post.photos)
	missing, final := 0, 0
	for i, file := range files {
		if file == "" {
			missing, final = missing+1, i
		}
	}
	if missing == 0 {
		r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Already saved %s on %s (%s)", post.label(), day, p.contents()), Current: day, Saved: r.saved})
		return nil
	}
	if isVideoExt(filepath.Ext(files[0])) && r.savedFile(stamp, feedPhotoName(stamp, p.ordinal, 1), []string{notSavedNoteSuffix}) != "" {
		r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Already saved the video of %s on %s; the app does not open the post's other items", post.label(), day), Current: day, Saved: r.saved})
		return nil
	}
	if r.saved >= r.maxPhotos {
		return errFeedLimit
	}
	if err := os.MkdirAll(p.dest, 0o700); err != nil {
		return err
	}
	message := fmt.Sprintf("Opening %s on %s: %s", post.label(), day, p.contents())
	if have := post.photos - missing; have > 0 {
		message += fmt.Sprintf(", %d already saved", have)
	}
	r.adb.emit(Event{Kind: "progress", Message: message, Current: day, Saved: r.saved})
	if err := r.adb.tap(ctx, center(post.first)); err != nil {
		return err
	}
	viewer, err := r.waitViewer(ctx, post, day)
	if err != nil {
		if !post.video || ctx.Err() != nil {
			return err
		}
		return r.passUnopened(ctx, p, err)
	}
	if viewer.player && !viewer.viewer {
		return r.savePlayer(ctx, p, viewer, files[0] != "")
	}
	// last is the photo before the one on show, and lastFile where an earlier
	// run saved it. turned says the viewer was seen to turn to the photo it
	// shows, so that photo is not the one before it even if they look the same.
	var last *activityPhoto
	lastFile, turned, onVideo := "", false, false
	for i := 0; i <= final; i++ {
		if files[i] == "" && r.saved >= r.maxPhotos {
			if err := r.closeViewer(ctx, viewer); err != nil {
				return err
			}
			return errFeedLimit
		}
		if i > 0 {
			if turned, err = r.nextPhoto(ctx, i); err != nil {
				if !onVideo || ctx.Err() != nil {
					return err
				}
				// The player on a video's page can take the swipe.
				r.noteNotSaved(p, i, post.photos-1, fmt.Errorf("the app did not go on from the video before: %w", err))
				return r.closeViewer(ctx, viewer)
			}
		}
		if files[i] != "" {
			last, lastFile, onVideo = nil, files[i], isVideoExt(filepath.Ext(files[i]))
			continue
		}
		page, paged, err := r.viewerPage(ctx)
		if err != nil {
			return err
		}
		if onVideo = paged && page.video; onVideo {
			last, lastFile = nil, ""
			// The save button is not where it is for a photo.
			screen, err := r.read(ctx)
			if err != nil {
				return err
			}
			if err := r.saveVideo(ctx, p, screen, i); err != nil {
				return err
			}
			continue
		}
		if last == nil && lastFile != "" && !isVideoExt(filepath.Ext(lastFile)) {
			img, err := decodeImage(lastFile)
			if err != nil {
				return err
			}
			last = &activityPhoto{img: img}
		}
		file, next, err := r.savePhoto(ctx, viewer, p, i, last)
		if err != nil {
			return err
		}
		if last != nil && next.duplicate && turned {
			r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Photo %d of %s on %s is identical to photo %d in the app; both are saved", i+1, post.label(), day, i), Current: day, Saved: r.saved, File: file})
		} else if last != nil && next.duplicate {
			r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Photo %d of %s on %s looks the same as the one before it; the swipe may not have moved", i+1, post.label(), day), File: file})
		}
		last = &next.photo
		r.saved++
		r.monitor.Progress()
		r.adb.emit(Event{Kind: "saved", Message: fmt.Sprintf("Saved photo %d of %d from %s", i+1, post.photos, post.label()), Current: day, Saved: r.saved, File: file})
	}
	return r.closeViewer(ctx, viewer)
}

// savePlayer saves the one video the app's player shows and closes it. The app
// does not open the rest of a post that starts with a video, so they are noted.
func (r *feedRun) savePlayer(ctx context.Context, p openPost, player feedScreen, saved bool) error {
	if !saved {
		if err := r.saveVideo(ctx, p, player, 0); err != nil {
			return err
		}
	}
	if p.photos > 1 {
		r.noteNotSaved(p, 1, p.photos-1, errors.New("the app opens only the first video of a post that starts with one"))
	}
	if err := r.waitNoticeGone(ctx); err != nil {
		return err
	}
	return r.closeViewer(ctx, player)
}

// saveVideo saves the video on screen as the post's item i. A video that cannot
// be saved is noted instead, so an error means the run was cancelled.
func (r *feedRun) saveVideo(ctx context.Context, p openPost, screen feedScreen, i int) error {
	file, err := saveVideo(ctx, r.adb, screen, r.attempts, r.layout.root, p.base(i), p.taken(i), r.monitor.Progress)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		r.noteNotSaved(p, i, i, err)
		return nil
	}
	if note := r.savedFile(p.stamp, feedPhotoName(p.stamp, p.ordinal, i), []string{notSavedNoteSuffix}); note != "" {
		if err := os.Remove(note); err != nil {
			r.adb.emit(Event{Kind: "warning", Message: "Saved a video, but could not remove the note that it was not saved: " + err.Error(), File: note})
		}
	}
	r.saved++
	r.monitor.Progress()
	r.adb.emit(Event{Kind: "saved", Message: fmt.Sprintf("Saved video %d of %d from %s", i+1, p.photos, p.label()), Current: p.day, Saved: r.saved, File: file})
	return nil
}

// noteNotSaved warns that the post's items from first to last were not saved,
// and leaves a note in the save folder that says so.
func (r *feedRun) noteNotSaved(p openPost, first, last int, reason error) {
	what := "the video"
	switch {
	case last > first:
		what = fmt.Sprintf("items %d to %d", first+1, last+1)
	case p.photos > 1:
		what = fmt.Sprintf("item %d", first+1)
	}
	what += fmt.Sprintf(" of %s on %s", p.label(), p.day)
	r.notSaved = append(r.notSaved, what)
	note, err := writeNotSavedNote(p.base(first), what, reason.Error(), "The post is in the Activities feed of Small Wonder.")
	if err != nil {
		note = ""
		r.adb.emit(Event{Kind: "warning", Message: "Could not write a note about a video that was not saved: " + err.Error()})
	}
	r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not save %s: %v; carrying on", what, reason), Current: p.day, Saved: r.saved, File: note})
}

// passUnopened notes a video that did not open, and goes back to the feed if
// the app left it. It returns reason if the feed does not come back.
func (r *feedRun) passUnopened(ctx context.Context, p openPost, reason error) error {
	for attempt := 0; attempt < 2; attempt++ {
		screen, err := r.read(ctx)
		if err != nil {
			return err
		}
		if screen.feed {
			r.noteNotSaved(p, 0, p.photos-1, reason)
			return nil
		}
		if attempt == 0 {
			if err := r.adb.back(ctx); err != nil {
				return err
			}
			if err := r.adb.settle(ctx, 2*time.Second); err != nil {
				return err
			}
		}
	}
	return reason
}

// notSavedSummary lists what was not saved, for the run's last message.
func (r *feedRun) notSavedSummary() string {
	if len(r.notSaved) == 0 {
		return ""
	}
	const most = 5
	shown, more := r.notSaved, ""
	if len(shown) > most {
		more = fmt.Sprintf(" and %d more", len(shown)-most)
		shown = shown[:most]
	}
	return ". Not saved: " + strings.Join(shown, "; ") + more + ". A note in the save folder says why"
}

type feedSaved struct {
	photo     activityPhoto
	duplicate bool
}

// savePhoto downloads the photo on screen in the viewer and saves it as the
// post's photo index i.
func (r *feedRun) savePhoto(ctx context.Context, viewer feedScreen, p openPost, i int, last *activityPhoto) (string, feedSaved, error) {
	name, err := r.adb.downloadPicture(ctx, viewer.save, r.attempts, r.adb.paced(8*time.Second))
	if err != nil {
		return "", feedSaved{}, err
	}
	staged, photo, err := stagePhoto(ctx, r.adb, r.layout.root, name)
	if err != nil {
		return "", feedSaved{}, err
	}
	digest, err := fileDigest(staged)
	if err != nil {
		os.Remove(staged)
		return "", feedSaved{}, err
	}
	img, err := decodeImage(staged)
	if err != nil {
		os.Remove(staged)
		return "", feedSaved{}, err
	}
	duplicate := last != nil && ((last.hasDigest && last.digest == digest) || equalImages(last.img, img))
	final := p.base(i) + photo.ext
	if err := finalizePhoto(r.adb, r.undated, staged, final, p.taken(i)); err != nil {
		os.Remove(staged)
		return "", feedSaved{}, err
	}
	if err := r.adb.removeDownload(ctx, photo); err != nil {
		r.adb.emit(Event{Kind: "warning", Message: "Saved photo, but could not remove device download: " + err.Error(), File: final})
	}
	return final, feedSaved{photo: activityPhoto{digest: digest, hasDigest: true, img: img}, duplicate: duplicate}, nil
}

// viewerShot takes a screenshot of the photo viewer.
func (r *feedRun) viewerShot(ctx context.Context) (image.Image, error) {
	data, err := r.adb.screencap(ctx)
	if err != nil {
		return nil, fmt.Errorf("take a screenshot of the photo viewer: %w", err)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the photo viewer screenshot: %w", err)
	}
	return img, nil
}

// sameView reports whether two viewer screenshots show the same photo,
// comparing a grid of pixels below the status bar and above the buttons.
func sameView(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	area := a.Bounds()
	area.Min.Y, area.Max.Y = area.Min.Y+area.Dy()/10, area.Max.Y-area.Dy()/5
	return sameArea(a, b, area)
}

// sameArea compares a grid of pixels of one part of two screenshots.
func sameArea(a, b image.Image, area image.Rectangle) bool {
	for y := area.Min.Y; y < area.Max.Y; y += 8 {
		for x := area.Min.X; x < area.Max.X; x += 8 {
			r1, g1, b1, _ := a.At(x, y).RGBA()
			r2, g2, b2, _ := b.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 {
				return false
			}
		}
	}
	return true
}

// viewerPage is the photo or video the viewer shows: its index in the post, from
// 0, whether it is the post's last, and whether it is a video.
type viewerPage struct {
	index int
	last  bool
	video bool
}

// viewerPage reads which of the post's photos the viewer shows, and whether
// that could be read. The app keeps the photos in a row of pages one
// screen wide and marks the page on show, which Android lists with its place in
// the row. A post can hold the same photo twice in a row, so the picture alone
// does not tell whether a swipe turned the page.
func (r *feedRun) viewerPage(ctx context.Context) (viewerPage, bool, error) {
	data, err := r.adb.shellRead(ctx, viewerPageCommand)
	if err != nil {
		return viewerPage{}, false, fmt.Errorf("read which photo the viewer shows: %w", err)
	}
	page, ok := parseViewerPage(string(data))
	return page, ok, nil
}

const viewerPageCommand = "dumpsys activity top | grep -E 'mUserVisibleHint=|mContainer=|mView='; true"

var viewerPageBounds = regexp.MustCompile(`mView=\S+\{.* (\d+),\d+-(\d+),\d+\b.*\}`)

// parseViewerPage finds the one page marked as on show. Each page's mark comes
// before its view. The app also keeps the pages next to it, so the page on show
// is the last if none is further on. A photo's page is a view of its own kind;
// any other page in the gallery is a video's. Other parts of the app and of
// Android are listed too, and are not in the gallery.
func parseViewerPage(dump string) (viewerPage, bool) {
	page, furthest, found, visible, gallery, video := 0, 0, false, false, false, false
	for line := range strings.Lines(dump) {
		if _, hint, ok := strings.Cut(line, "mUserVisibleHint="); ok {
			visible, gallery = strings.HasPrefix(hint, "true"), false
			continue
		}
		if strings.Contains(line, "mContainer=") {
			gallery = strings.Contains(line, "id/gvp_gallery")
			continue
		}
		photo := strings.Contains(line, "id/urltouchiv")
		if !photo && !gallery {
			continue
		}
		match := viewerPageBounds.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		left, _ := strconv.Atoi(match[1])
		right, _ := strconv.Atoi(match[2])
		if right <= left || left%(right-left) != 0 || (visible && found) {
			return viewerPage{}, false
		}
		index := left / (right - left)
		furthest = max(furthest, index)
		if visible {
			page, found, visible, video = index, true, false, !photo
		}
	}
	if !found {
		return viewerPage{}, false
	}
	return viewerPage{index: page, last: page == furthest, video: video}, true
}

// nextPhoto swipes the viewer to the post's photo index to, the one after the
// photo on show. A swipe can be lost, as while the app's "saved to phone" box
// shows, so the run checks that the page turned and swipes again if it did not.
// It reports whether it read that from the page; if the page cannot be read it
// compares screenshots, which cannot tell a photo from an identical next one.
func (r *feedRun) nextPhoto(ctx context.Context, to int) (bool, error) {
	if err := r.waitNoticeGone(ctx); err != nil {
		return false, err
	}
	page, paged, err := r.viewerPage(ctx)
	if err != nil {
		return false, err
	}
	var before image.Image
	if !paged {
		if before, err = r.viewerShot(ctx); err != nil {
			return false, err
		}
	} else if page.index != to-1 {
		return false, fmt.Errorf("the photo viewer shows photo %d of the post, not photo %d", page.index+1, to)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if err := swipeActivity(ctx, r.adb); err != nil {
			return false, err
		}
		// The app can be busy for a while and act on a swipe late, so it is
		// watched before swiping again: a second swipe would then skip a
		// photo.
		for look := 0; look < 8; look++ {
			if paged {
				page, ok, err := r.viewerPage(ctx)
				if err != nil {
					return false, err
				}
				if ok && page.index == to {
					return true, nil
				}
				if ok && page.index != to-1 {
					return false, fmt.Errorf("the photo viewer went to photo %d of the post instead of photo %d", page.index+1, to+1)
				}
			} else {
				after, err := r.viewerShot(ctx)
				if err != nil {
					return false, err
				}
				if !sameView(before, after) {
					return false, nil
				}
			}
			if err := r.adb.settle(ctx, 2*time.Second); err != nil {
				return false, err
			}
		}
		r.adb.emit(Event{Kind: "retry", Message: fmt.Sprintf("The photo viewer did not move (swipe %d/3); swiping again", attempt)})
		if err := r.waitNoticeGone(ctx); err != nil {
			return false, err
		}
	}
	return false, errors.New("the photo viewer did not move to the next photo after 3 swipes")
}

// waitNoticeGone waits for the app's "saved to phone" box to go, since a
// swipe made while it shows does not move the viewer.
func (r *feedRun) waitNoticeGone(ctx context.Context) error {
	for attempt := 0; attempt < 10; attempt++ {
		screen, err := r.read(ctx)
		if err != nil {
			return err
		}
		if !screen.notice {
			return nil
		}
		if err := r.adb.settle(ctx, 500*time.Millisecond); err != nil {
			return err
		}
	}
	return errors.New("the app's 'saved to phone' box did not go away")
}

// waitViewer waits for the photo viewer, or the player of a post that starts
// with a video, after tapping a post's first photo. A player without a save
// button is returned too, once it has had time to show one.
func (r *feedRun) waitViewer(ctx context.Context, post feedPost, day string) (feedScreen, error) {
	const attempts = 6
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return feedScreen{}, err
		}
		screen, err := r.read(ctx)
		if err != nil {
			return feedScreen{}, err
		}
		if (screen.viewer || screen.player) && screen.hasSave && screen.hasClose {
			return screen, nil
		}
		if attempt == attempts && screen.player && screen.hasClose {
			return screen, nil
		}
	}
	return feedScreen{}, fmt.Errorf("the photos or videos of %s on %s did not open", post.label(), day)
}

// closeViewer closes the photo viewer and waits for the feed, pressing Back
// if the close button did not work.
func (r *feedRun) closeViewer(ctx context.Context, viewer feedScreen) error {
	if err := r.adb.tap(ctx, viewer.close); err != nil {
		return err
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return err
		}
		screen, err := r.read(ctx)
		if err != nil {
			return err
		}
		if screen.feed && !screen.viewer && !screen.player {
			return nil
		}
		if attempt == 1 {
			if err := r.adb.back(ctx); err != nil {
				return err
			}
		}
	}
	return errors.New("the photo viewer did not close back to the feed")
}
