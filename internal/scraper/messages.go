package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"little-taps/internal/alert"
)

// A messages run saves the chat with the school from a start date on: the
// photos, videos and documents the staff sent, and a text file for each day with
// everything both sides wrote.
//
// The chat opens at its newest message and loads older ones when it is pulled
// down at the top, jumping past the ones it loaded. So a run first goes back
// until a message from before the start date shows, and then reads every message
// on the way down again. That order also puts the time of a group, which the app
// draws above the group's first message only, before the messages it is for.

const (
	// chatRoom is how far below the top of the list a scroll leaves the next
	// message to read.
	chatRoom = 120
	// chatMaxScroll and chatMinScroll bound a single scroll.
	chatMaxScroll = 1700
	chatMinScroll = 100
	// chatKeep is how much of a message taller than the screen stays on screen.
	chatKeep = 600
	// chatRetries is how many times a run waits and tries again when the chat
	// did not move, or moved too far.
	chatRetries = 3
	// chatMaxSteps bounds the scrolls from one message to the next.
	chatMaxSteps = 100
	// chatMaxPulls bounds the pulls for older messages.
	chatMaxPulls = 1500
	// chatMaxFailures is how many files in a row may fail before a run stops,
	// since the app has then most likely lost its connection.
	chatMaxFailures = 3
	// chatX is where a scroll holds the chat, right of what can be tapped.
	chatX = 1320
)

var (
	errChatLimit = errors.New("file limit reached")
	errChatLost  = errors.New("lost the place in the chat")
	// errAppClosed says that the app is gone from the screen. Small Wonder
	// crashes on some versions of Android when a notification arrives.
	errAppClosed = errors.New("Small Wonder closed during the run, as it can when a notification arrives. Open the chat again and start again; files already saved are skipped")
)

// chatGroup is a run of messages the app shows one time for.
type chatGroup struct {
	label string
	start time.Time
	// files counts the group's messages that have files to save, which number
	// their filenames.
	files int
}

type messagesRun struct {
	adb     *adbClient
	undated *undatedPhotos
	layout  saveLayout
	// first and last are the first and last days to save; last is zero for a
	// run up to the newest message.
	first, last       time.Time
	device, singapore *time.Location
	maxFiles          int
	attempts          int
	// pictures makes the run save each day as pictures of the chat too.
	pictures bool
	monitor  *progressMonitor

	screen chatScreen
	// offset turns a place on screen into one in the chat, which does not change
	// as the chat scrolls. handled is the place of the last message dealt with
	// and handledEnd where it ends.
	offset, handled, handledEnd int
	// reach is the longest scroll to try, which is shorter after one that lost
	// the place, until the next message was dealt with. steps counts the scrolls
	// since the last one that was.
	reach, steps int
	// shot is a screenshot of the screen as it is, if one was taken. drawn is the
	// place in the chat down to which the pictures go, tail what the screen showed
	// above that, and seam the same once the chat lost its place in a message taller
	// than the screen.
	shot       image.Image
	drawn      int
	tail, seam *image.RGBA
	// atEnd says the chat does not scroll further down.
	atEnd bool
	// recorded says that the last message dealt with is from a day to save.
	recorded bool

	group    chatGroup
	day      *chatDay
	read     int
	saved    int
	failures int
	notSaved []string
	// stray holds the folders where a download that did not finish in time may
	// still arrive, and when it was given up.
	stray map[string]time.Time
	// top says that the chat ended before the first day, and yearEnd that last is
	// the end of the year the save folder is for.
	top     string
	yearEnd bool
	// past says that a message from after last showed.
	past bool
}

// messagesRange reads the days of a messages run. until may be empty.
func messagesRange(date, until string) (first, last time.Time, err error) {
	location, err := singapore()
	if err != nil {
		return first, last, err
	}
	parse := func(name, text string) (time.Time, error) {
		day, err := time.ParseInLocation("2006-01-02", text, location)
		if err != nil || !validDate(text) {
			return time.Time{}, fmt.Errorf("the %s date must be YYYY-MM-DD, not %q", name, text)
		}
		return day, nil
	}
	if first, err = parse("start", date); err != nil {
		return first, last, err
	}
	if until == "" {
		return first, last, nil
	}
	if last, err = parse("end", until); err != nil {
		return first, last, err
	}
	if last.Before(first) {
		return first, last, fmt.Errorf("the end date, %s, is before the start date, %s", until, date)
	}
	return first, last, nil
}

func runMessages(ctx context.Context, adb *adbClient, undated *undatedPhotos, layout saveLayout, date, until string, maxFiles, attempts int, pictures bool, notify *alert.Notifier, stallAfter time.Duration) (runErr error) {
	first, last, err := messagesRange(date, until)
	if err != nil {
		return err
	}
	if err := runPreflight(ctx, adb, MessagesMode, attendanceCoordinates{}); err != nil {
		return err
	}
	r := &messagesRun{adb: adb, undated: undated, layout: layout, first: first, last: last, singapore: first.Location(), maxFiles: maxFiles, attempts: attempts, pictures: pictures, stray: map[string]time.Time{}}
	if end := layout.yearEnd(r.singapore); last.IsZero() && !end.IsZero() {
		r.last, r.yearEnd = end, true
	}
	if r.device, err = adb.timeZone(ctx); err != nil {
		return err
	}
	r.monitor = newProgressMonitor(ctx, stallAfter, notify.Alert, notify.Finish)
	defer r.monitor.Close()
	defer func() { r.monitor.Ended(ctx, "Messages", runErr) }()
	if r.screen, err = r.readChat(ctx); err != nil {
		return err
	}
	if !r.screen.chat {
		return preflightError{errors.New("the chat is not on screen; in Small Wonder open Message, then the chat with the school, and start again")}
	}
	adb.emit(Event{Kind: "progress", Message: "Going back to " + date + " in the chat"})
	if err := r.goBack(ctx); err != nil {
		return err
	}
	err = r.walk(ctx)
	limited := errors.Is(err, errChatLimit)
	if closed := r.closeDay(err == nil); err != nil && !limited {
		return errors.Join(err, closed)
	} else if closed != nil {
		return closed
	}
	message := fmt.Sprintf("Read %d messages and saved %d file(s)", r.read, r.saved)
	if limited {
		message = fmt.Sprintf("Stopped at the %d-file limit on %s; start again to go on", r.maxFiles, r.group.start.Format("2006-01-02"))
	}
	if r.yearEnd && r.past {
		message += fmt.Sprintf(". Stopped at the end of %d, the year of the save folder; choose the %d folder for later messages", r.last.Year(), r.last.Year()+1)
	}
	message += r.notSavedSummary()
	if r.top != "" {
		message += ". " + r.top
	}
	adb.emit(Event{Kind: "progress", Message: message, Saved: r.saved})
	r.monitor.FinishAlert("Messages finished: " + message)
	return nil
}

// timeZone is the device's time zone, which the app shows times in.
func (a *adbClient) timeZone(ctx context.Context) (*time.Location, error) {
	output, err := a.shellRead(ctx, timeZoneCommand)
	if err != nil {
		return nil, fmt.Errorf("read the device's time zone: %w", err)
	}
	fields := strings.Fields(string(output))
	if len(fields) == 0 {
		return nil, errors.New("the device did not say what time zone it is in")
	}
	if len(fields) > 1 {
		if zone, err := time.LoadLocation(fields[0]); err == nil {
			return zone, nil
		}
	}
	offset, err := time.Parse("-0700", fields[len(fields)-1])
	if err != nil {
		return nil, fmt.Errorf("the device's time zone reads %q", strings.TrimSpace(string(output)))
	}
	return offset.Location(), nil
}

const timeZoneCommand = "getprop persist.sys.timezone; date +%z"

// readChat reads the screen, which need not be the chat.
func (r *messagesRun) readChat(ctx context.Context) (chatScreen, error) {
	data, _, err := r.readScreen(ctx)
	if err != nil {
		return chatScreen{}, err
	}
	return parseChatScreen(data)
}

// requireChat reads the chat, and explains a screen that is not the chat.
func (r *messagesRun) requireChat(ctx context.Context) (chatScreen, error) {
	screen, err := r.readChat(ctx)
	if err != nil || screen.chat {
		return screen, err
	}
	if err := r.checkApp(ctx); err != nil {
		return screen, err
	}
	return screen, errors.New("the chat went off the screen; open it again and start again")
}

// readScreen reads the screen once the app is done loading. Its spinner is a
// window of its own and hides what is behind it from the dump. It shows after a
// scroll past the end of the chat too, when the app asks for new messages.
func (r *messagesRun) readScreen(ctx context.Context) ([]byte, feedScreen, error) {
	const looks = 15
	for look := 1; ; look++ {
		data, screen, err := r.adb.readScreen(ctx, "the chat")
		if err != nil || look == looks || !bytes.Contains(data, []byte(`resource-id="`+chatSpinnerID+`"`)) {
			return data, screen, err
		}
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return nil, screen, err
		}
	}
}

// requireLook is requireChat for a screen to be compared with another: photos
// without a caption are told by how they look.
func (r *messagesRun) requireLook(ctx context.Context) (chatScreen, error) {
	screen, err := r.requireChat(ctx)
	if err == nil {
		err = r.look(ctx, screen)
	}
	return screen, err
}

// screenshot takes one, trying again like the other reads of the device, since a
// run cannot go on without it.
func (r *messagesRun) screenshot(ctx context.Context) (image.Image, error) {
	for attempt := 1; ; attempt++ {
		shot, err := r.adb.screenImage(ctx)
		if err == nil || ctx.Err() != nil || attempt == readAttempts {
			return shot, err
		}
		r.adb.emit(Event{Kind: "retry", Message: fmt.Sprintf("Screenshot failed (attempt %d/%d); retrying: %v", attempt, readAttempts, err)})
		if err := sleep(ctx, time.Duration(attempt)*r.adb.retryDelay); err != nil {
			return nil, err
		}
	}
}

// look finds how the photos without a caption look, on a screen just read.
func (r *messagesRun) look(ctx context.Context, screen chatScreen) error {
	r.shot = nil
	if !slices.ContainsFunc(screen.messages, func(m chatMessage) bool { return m.wordless(screen) }) {
		return nil
	}
	shot, err := r.screenshot(ctx)
	if err != nil {
		return err
	}
	screen.addLooks(shot)
	r.shot = shot
	return nil
}

// checkApp fails if the home screen is showing, so the app has closed.
func (r *messagesRun) checkApp(ctx context.Context) error {
	pkg, _, err := r.adb.foregroundApp(ctx)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(pkg), "launcher") {
		return errAppClosed
	}
	return nil
}

// swipe moves the chat up by distance, or back down if it is negative.
func (r *messagesRun) swipe(ctx context.Context, distance int, duration time.Duration) error {
	from := r.screen.list.Max.Y - 100
	if distance < 0 {
		from = r.screen.list.Min.Y + 100
	}
	if err := r.adb.swipe(ctx, coordinate{chatX, from}, coordinate{chatX, from - distance}, duration); err != nil {
		return err
	}
	return r.adb.settle(ctx, time.Second)
}

// goBack pulls older messages in until one from before the first day shows, or
// the chat has no more. A pull is quick, since it does not matter where the chat
// stops.
//
// The app gives the oldest message it has loaded a time of its own, which goes
// when older ones are loaded. Such a time is never one of a day to save here:
// the run goes on until it is from an earlier day.
func (r *messagesRun) goBack(ctx context.Context) error {
	shown, still := "", 0
	for range chatMaxPulls {
		for _, m := range r.screen.messages {
			if m.label == "" {
				continue
			}
			sent, err := parseChatTime(m.label, r.device, r.singapore)
			if err != nil {
				return err
			}
			if sent.Before(r.first) {
				return nil
			}
			if day := sent.Format("2006-01-02"); day != shown {
				shown = day
				r.adb.emit(Event{Kind: "progress", Message: "Going back: the chat shows " + day})
			}
			break
		}
		if err := r.swipe(ctx, -2000, r.adb.paced(250*time.Millisecond)); err != nil {
			return err
		}
		screen, err := r.requireChat(ctx)
		if err != nil {
			return err
		}
		if screen.signature() != r.screen.signature() {
			r.screen, still = screen, 0
			r.monitor.Progress()
			continue
		}
		if still++; still > chatRetries {
			return r.checkTop()
		}
		if err := r.adb.settle(ctx, time.Duration(still)*1500*time.Millisecond); err != nil {
			return err
		}
	}
	return errors.New("the start date is too far back in the chat; choose a later one")
}

// checkTop decides whether the chat's first message is the first there is. The
// app says nothing if it could not load older ones, but an earlier run may have
// saved some. If not, the run goes on, and says so.
func (r *messagesRun) checkTop() error {
	var top time.Time
	for _, m := range r.screen.messages {
		if m.label != "" {
			var err error
			if top, err = parseChatTime(m.label, r.device, r.singapore); err != nil {
				return err
			}
			break
		}
	}
	if top.IsZero() {
		return nil
	}
	files, _, err := stockFiles(r.layout.root)
	if err != nil {
		return err
	}
	for _, file := range files {
		date, _, ok := parseChatTextName(filepath.Base(file.path))
		if !ok || date < r.first.Format("2006-01-02") || date > top.Format("2006-01-02") {
			continue
		}
		if date == top.Format("2006-01-02") {
			text, err := os.ReadFile(filepath.Join(r.layout.root, filepath.FromSlash(file.path)))
			if err != nil {
				return err
			}
			if clock := firstChatTime(string(text)); clock == "" || clock >= top.Format("15:04") {
				continue
			}
		}
		return fmt.Errorf("the app did not load the messages before %s, though an earlier run saved some; check the device's connection and start again, or choose a later first day", top.Format("2006-01-02 15:04"))
	}
	r.top = "The chat showed nothing before " + top.Format("2006-01-02 15:04") + ". If it goes back further, check the device's connection and start again"
	r.adb.emit(Event{Kind: "warning", Message: r.top})
	return nil
}

// walk reads the chat down from the screen it is on.
func (r *messagesRun) walk(ctx context.Context) error {
	r.handled, r.reach = math.MinInt/2, chatMaxScroll
	if err := r.look(ctx, r.screen); err != nil {
		return err
	}
	if len(r.screen.messages) > 0 {
		// A message cut off at the top is from before the one with a time.
		if top := r.screen.messages[0]; top.hasHead {
			r.handledEnd = top.bounds.Min.Y
		} else {
			r.handledEnd = top.bounds.Max.Y
		}
	}
	cut := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.steps++; r.steps > chatMaxSteps {
			return fmt.Errorf("%w; scroll the chat to its end and start again", errChatLost)
		}
		next, missed, found := r.next()
		if missed > 0 {
			// A scroll went too far: go back for what it passed.
			if cut++; cut > chatRetries {
				return fmt.Errorf("%w; scroll the chat to its end and start again", errChatLost)
			}
			if _, err := r.scroll(ctx, -min(missed+2*chatRoom, chatMaxScroll)); err != nil {
				return err
			}
			continue
		}
		cut = 0
		if found && r.whole(next) {
			done, err := r.handle(ctx, next)
			if done || err != nil {
				return err
			}
			continue
		}
		if r.atEnd {
			return nil
		}
		moved, err := r.scroll(ctx, r.distance(next, found))
		if err != nil {
			return err
		}
		r.atEnd = !moved
	}
}

// next is the first message on screen not dealt with yet. missed is how much of
// the chat between it and the last one dealt with is not on screen.
func (r *messagesRun) next() (message chatMessage, missed int, found bool) {
	for _, m := range r.screen.messages {
		if !m.hasHead || m.place(r.offset) <= r.handled {
			continue
		}
		return m, max(0, m.bounds.Min.Y+r.offset-r.handledEnd), true
	}
	return chatMessage{}, 0, false
}

// whole reports whether all of a message is on screen, or as much as can be.
func (r *messagesRun) whole(m chatMessage) bool {
	return m.bounds.Max.Y < r.screen.list.Max.Y || r.atEnd || m.bounds.Min.Y-r.screen.list.Min.Y < chatRoom+chatMinScroll
}

// distance is how far to scroll to see next whole, or, if none is found, what
// comes after the last message, of which some stays on screen.
func (r *messagesRun) distance(next chatMessage, found bool) int {
	list := r.screen.list
	distance := list.Dy() - chatKeep
	if found {
		distance = next.bounds.Min.Y - list.Min.Y - chatRoom
	} else {
		for i := len(r.screen.messages) - 1; i >= 0; i-- {
			m := r.screen.messages[i]
			if m.bounds.Max.Y >= list.Max.Y && !m.hasHead && i > 0 {
				continue // only the edge of the next message
			}
			if room := m.bounds.Min.Y - list.Min.Y - chatRoom; m.hasHead && room >= chatMinScroll {
				distance = room
			} else if m.bounds.Max.Y < list.Max.Y {
				distance = m.bounds.Max.Y - list.Min.Y - 2*chatRoom
			}
			break
		}
	}
	return min(max(distance, chatMinScroll), r.reach)
}

// scroll moves the chat by distance and works out where it is now. It reports
// whether the chat moved; one that does not, after waiting, is at its end.
func (r *messagesRun) scroll(ctx context.Context, distance int) (bool, error) {
	before := r.screen
	for attempt := range chatRetries {
		if err := r.swipe(ctx, distance, r.adb.paced(1500*time.Millisecond)); err != nil {
			return false, err
		}
		for range 2 {
			after, err := r.requireLook(ctx)
			if err != nil {
				return false, err
			}
			if after.signature() != before.signature() {
				r.monitor.Progress()
				err := r.follow(after, distance, false)
				if errors.Is(err, errChatLost) {
					err = r.recover(ctx, distance)
					r.reach = max(r.reach/2, 3*chatMinScroll)
				}
				if err == nil && r.recorded && (r.seam != nil || r.handledEnd > r.drawn) {
					err = r.picture(ctx, time.Time{})
				}
				return true, err
			}
			// In the middle of a message taller than the screen, nothing but the
			// picture says that the chat moved.
			if r.recorded && r.inside() {
				r.seam = r.tail
				if err := r.picture(ctx, time.Time{}); err != nil {
					return false, err
				}
			}
			if err := r.adb.settle(ctx, time.Duration(attempt+1)*time.Second); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

// recover finds the place again after a scroll that went much too far, as one can
// when the device is slow and takes a drag for a fling. It goes back in steps
// until the chat shows something of the screen before.
func (r *messagesRun) recover(ctx context.Context, distance int) error {
	step := 700
	if distance < 0 {
		step = -step
	}
	var lost error
	for range 2 * chatRetries {
		if err := r.swipe(ctx, -step, r.adb.paced(1500*time.Millisecond)); err != nil {
			return err
		}
		after, err := r.requireLook(ctx)
		if err != nil {
			return err
		}
		distance -= step
		if lost = r.follow(after, distance, true); !errors.Is(lost, errChatLost) {
			return lost
		}
	}
	return lost
}

// follow takes a new screen of the chat and places it from the one before.
// strayed says that an earlier scroll went elsewhere, so want is no guide.
func (r *messagesRun) follow(after chatScreen, want int, strayed bool) error {
	before := r.screen
	moved, sure, found := chatOverlap(before, after, want)
	// A chat that went further than asked, or the other way, is one that may have
	// passed messages, so the place needs to be sure.
	further := moved > want+chatRoom || want > 0 && moved < 0
	if want < 0 {
		further = moved < want-chatRoom || moved > 0
	}
	if found && (sure || !further && !strayed) {
		r.screen = after
		r.offset += moved
		if after.messages[0].bounds.Min.Y+r.offset <= r.handledEnd {
			r.extend()
		}
		return nil
	}
	// A message taller than the screen has neither edge on it, or half of its
	// sender's name, and is told by its text, if it was dealt with when its top showed.
	if len(after.messages) > 0 && len(before.messages) > 0 && !after.messages[0].placed(after) {
		rest, tall := after.messages[0], before.messages[len(before.messages)-1]
		if rest.text != "" && rest.text == tall.text && (!tall.hasHead || tall.place(r.offset) <= r.handled) && tall.bounds.Max.Y >= before.list.Max.Y && tall.bounds.Dy() > before.list.Dy()/2 {
			r.screen, r.offset, r.seam = after, 0, r.tail
			r.handled, r.handledEnd = rest.bounds.Min.Y, rest.bounds.Max.Y
			if rest.hasHead {
				r.handled = rest.place(0)
			}
			return nil
		}
	}
	return fmt.Errorf("%w after a message of %s; scroll the chat to its end and start again", errChatLost, r.group.start.Format("2006-01-02"))
}

// extend moves the end of the last message dealt with down to where it shows
// now, if it was cut off at the bottom of the screen before.
func (r *messagesRun) extend() {
	for i, m := range r.screen.messages {
		if m.hasHead && m.place(r.offset) > r.handled || !m.hasHead && i > 0 {
			return
		}
		r.handledEnd = max(r.handledEnd, m.bounds.Max.Y+r.offset)
	}
}

// find gives a message where it is on screen now.
func (r *messagesRun) find(place int) (chatMessage, error) {
	for _, m := range r.screen.messages {
		if m.hasHead && m.place(r.offset) == place {
			return m, nil
		}
	}
	return chatMessage{}, fmt.Errorf("%w; start again", errChatLost)
}

// handle deals with one message, and reports whether it is past the last day.
func (r *messagesRun) handle(ctx context.Context, m chatMessage) (bool, error) {
	place := m.place(r.offset)
	if m.label != "" && m.label != r.group.label {
		start, err := parseChatTime(m.label, r.device, r.singapore)
		if err != nil {
			return false, err
		}
		r.group = chatGroup{label: m.label, start: start}
	}
	r.recorded = false
	// Without a time, the message is from before the first one that has it.
	if start := r.group.start; !start.IsZero() && !start.Before(r.first) {
		if !r.last.IsZero() && !start.Before(r.last.AddDate(0, 0, 1)) {
			r.past = true
			return true, nil
		}
		if err := r.record(ctx, m, place); err != nil {
			return false, err
		}
		r.recorded = true
	}
	// Opening what a message holds can leave the chat elsewhere.
	m, err := r.find(place)
	if err != nil {
		return false, err
	}
	r.handled, r.handledEnd = place, m.bounds.Max.Y+r.offset
	r.reach, r.steps = chatMaxScroll, 0
	if r.recorded {
		r.drawn, r.seam = m.bounds.Min.Y+r.offset, nil
		return false, r.picture(ctx, r.group.start)
	}
	return false, nil
}

// record writes a message down and saves its files, if the school sent it.
func (r *messagesRun) record(ctx context.Context, m chatMessage, place int) error {
	if err := r.openDay(); err != nil {
		return err
	}
	r.read++
	saved := r.saved
	r.monitor.Progress()
	entry := chatEntry{sender: m.sender, role: m.role, reply: m.reply, text: m.text}
	switch {
	case m.hasFile && !m.staff():
		entry.add("[File] " + m.fileName)
	case m.hasFile:
		if err := r.saveFile(ctx, m, place, &entry); err != nil {
			return err
		}
	case len(m.media) > 0 && !m.staff():
		what := "[Photo]"
		if m.video {
			what = "[Video]"
		} else if len(m.media) > 1 {
			what = fmt.Sprintf("[%d photos]", len(m.media))
		}
		entry.add(what)
	case len(m.media) > 0:
		for i := range m.media {
			if err := r.saveMedia(ctx, m, place, i, &entry); err != nil {
				return err
			}
		}
	case m.unknown:
		entry.add("[A message of a kind Little Taps cannot read]")
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("%s sent a message on %s of a kind that cannot be read; look at it in the app", m.sender, r.day.date), Current: r.day.date, Saved: r.saved})
	}
	r.day.write(r.group, entry)
	// An announcement's text is read only once, so it is not left to the end of
	// the day.
	if m.announcement && r.saved > saved {
		return r.writePartial()
	}
	return nil
}

// chatItem is a photo, video, document or announcement being saved.
type chatItem struct {
	what  string // such as `a photo from Teacher Ann`
	base  string // the file without its extension
	stamp time.Time
	name  string // the filename without its extension
	page  bool   // whether it is an announcement, which has a page
}

// newItem numbers the next file of the group. Files are named like activity
// photos, by the group's time plus a second for each file before it.
func (r *messagesRun) newItem(what string) chatItem {
	i := r.group.files
	r.group.files++
	name := feedPhotoName(r.group.start, 0, i)
	return chatItem{what: what, name: name, base: filepath.Join(r.layout.dir(r.group.start), name), stamp: r.group.start.Add(time.Duration(i) * time.Second)}
}

// mediaStamp dates a photo or video. As in a feed run, one sent after 17:00 is
// dated from 17:00 on, so it does not make the school day look like an evening.
func (r *messagesRun) mediaStamp(item chatItem) (time.Time, error) {
	files, err := filesIn(r.layout.lookIn(item.stamp)...)
	if err != nil {
		return time.Time{}, err
	}
	file := item.name + ".jpg"
	late, err := lateStamps(append(files, file))
	if err != nil {
		return time.Time{}, err
	}
	if stamp, ok := late[file]; ok {
		return stamp, nil
	}
	return item.stamp, nil
}

// savedAs lists the files an earlier run saved for an item: its photo or video,
// or its documents, whose names go on after the number.
func (r *messagesRun) savedAs(item chatItem) ([]string, error) {
	var names []string
	for _, dir := range r.layout.lookIn(item.stamp) {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			rest, found := strings.CutPrefix(entry.Name(), item.name)
			if found && rest != notSavedNoteSuffix && (strings.HasPrefix(rest, "_") || strings.HasPrefix(rest, ".")) {
				names = append(names, entry.Name())
			}
		}
		if len(names) > 0 {
			break
		}
	}
	return names, nil
}

// start looks for an item's files and, if there are none, checks that the run
// may save more. It reports whether to go on and save it.
func (r *messagesRun) start(item chatItem, entry *chatEntry) (bool, error) {
	names, err := r.savedAs(item)
	if err != nil {
		return false, err
	}
	if len(names) > 0 {
		if item.page {
			if text := r.day.pageText(names[0]); text != "" {
				entry.add(text)
			}
		}
		entry.addFiles(names)
		r.adb.emit(Event{Kind: "progress", Message: "Already saved " + item.what, Current: r.day.date, Saved: r.saved})
		return false, nil
	}
	if r.saved >= r.maxFiles {
		return false, errChatLimit
	}
	return true, os.MkdirAll(filepath.Dir(item.base), 0o700)
}

// finish notes how saving an item went. An item that cannot be saved is noted
// and passed over, unless several in a row failed or the app has closed.
func (r *messagesRun) finish(ctx context.Context, item chatItem, files []string, failure error, entry *chatEntry) error {
	if failure != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(failure, errAppClosed) || errors.Is(failure, errChatLost) {
			return failure
		}
		r.notSaved = append(r.notSaved, item.what)
		noted := false
		for _, dir := range r.layout.lookIn(item.stamp) {
			if _, err := os.Stat(filepath.Join(dir, item.name+notSavedNoteSuffix)); err == nil {
				noted = true
			}
		}
		note, err := writeNotSavedNote(item.base, item.what, failure.Error(), fmt.Sprintf("The message is in the chat in Small Wonder, near %s.", r.group.start.Format("15:04 on 2 January 2006")))
		if err != nil {
			note = ""
			r.adb.emit(Event{Kind: "warning", Message: "Could not write a note about a file that was not saved: " + err.Error()})
		}
		entry.add(notSavedMark + failure.Error())
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not save %s: %v", item.what, failure), Current: r.day.date, Saved: r.saved, File: note})
		// One that failed in an earlier run too says nothing about the connection,
		// and must not stop every run at the same place.
		if noted {
			return nil
		}
		if r.failures++; r.failures >= chatMaxFailures {
			return fmt.Errorf("%d files in a row could not be saved, the last because: %w", r.failures, failure)
		}
		return nil
	}
	r.failures = 0
	names := []string{}
	for _, file := range files {
		names = append(names, filepath.Base(file))
		r.saved++
		r.adb.emit(Event{Kind: "saved", Message: "Saved " + item.what, Current: r.day.date, Saved: r.saved, File: file})
	}
	// In the order a later run finds them.
	slices.Sort(names)
	entry.addFiles(names)
	r.monitor.Progress()
	for _, dir := range r.layout.lookIn(item.stamp) {
		note := filepath.Join(dir, item.name+notSavedNoteSuffix)
		if err := os.Remove(note); err != nil && !errors.Is(err, os.ErrNotExist) {
			r.adb.emit(Event{Kind: "warning", Message: "Saved a file, but could not remove the note that it was not saved: " + err.Error(), File: note})
		}
	}
	return nil
}

// saveMedia opens the message's photo or video i and saves it.
func (r *messagesRun) saveMedia(ctx context.Context, m chatMessage, place, i int, entry *chatEntry) error {
	what := "a photo"
	if m.video {
		what = "a video"
	}
	item := r.newItem(fmt.Sprintf("%s from %s", what, m.sender))
	if len(m.media) > 1 {
		item.what += fmt.Sprintf(" (%d of %d)", i+1, len(m.media))
	}
	if wanted, err := r.start(item, entry); !wanted || err != nil {
		return err
	}
	m, err := r.find(place)
	if err != nil {
		return err
	}
	if i >= len(m.media) {
		return r.finish(ctx, item, nil, errors.New("its thumbnail is not on screen"), entry)
	}
	if err := r.adb.tap(ctx, center(m.media[i])); err != nil {
		return err
	}
	file, failure := r.saveOpenMedia(ctx, item)
	if err := r.returnToChat(ctx); err != nil {
		return err
	}
	if failure == nil && item.stamp.After(lateCutoff(item.stamp)) {
		if err := spaceLatePhotos(r.layout, r.undated, item.stamp, false); err != nil {
			r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not put the photos sent after %d:00 on %s in order: %v", latestPostHour, r.day.date, err)})
		}
	}
	return r.finish(ctx, item, []string{file}, failure, entry)
}

// saveOpenMedia saves the photo or video that opens.
func (r *messagesRun) saveOpenMedia(ctx context.Context, item chatItem) (string, error) {
	var screen feedScreen
	const looks = 8
	for look := 1; ; look++ {
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return "", err
		}
		var err error
		// The screen cannot be read while a player is busy starting.
		if _, screen, err = r.readScreen(ctx); err == nil && (screen.viewer || screen.player) && screen.hasSave {
			break
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if look == looks {
			if err != nil {
				return "", fmt.Errorf("the app did not open it: %w", err)
			}
			return "", errors.New("the app did not open it")
		}
	}
	stamp, err := r.mediaStamp(item)
	if err != nil {
		return "", err
	}
	if screen.player {
		return saveVideo(ctx, r.adb, screen, r.attempts, r.layout.root, item.base, stamp, r.monitor.Progress)
	}
	name, err := r.adb.downloadPicture(ctx, screen.save, r.attempts, r.adb.paced(8*time.Second))
	if err != nil {
		return "", err
	}
	staged, photo, err := stagePhoto(ctx, r.adb, r.layout.root, name)
	if err != nil {
		return "", err
	}
	final := item.base + photo.ext
	if err := finalizePhoto(r.adb, r.undated, staged, final, stamp); err != nil {
		os.Remove(staged)
		return "", err
	}
	if err := r.adb.removeDownload(ctx, photo); err != nil {
		r.adb.emit(Event{Kind: "warning", Message: "Saved photo, but could not remove device download: " + err.Error(), File: final})
	}
	return final, nil
}

// returnToChat goes back until the chat shows. It leaves the close button of a
// photo or video alone, since that sends the chat to its newest message.
func (r *messagesRun) returnToChat(ctx context.Context) error {
	var last error
	for range 10 {
		data, _, err := r.readScreen(ctx)
		if err == nil {
			chat, err := parseChatScreen(data)
			if err != nil {
				return err
			}
			if chat.chat {
				if err := r.look(ctx, chat); err != nil {
					return err
				}
				return r.follow(chat, 0, false)
			}
		} else if ctx.Err() != nil {
			return err
		}
		last = err
		if err := r.checkApp(ctx); err != nil {
			return err
		}
		if err := r.adb.back(ctx); err != nil {
			return err
		}
		if err := r.adb.settle(ctx, 1500*time.Millisecond); err != nil {
			return err
		}
	}
	return errors.Join(errors.New("the chat did not come back; open it again and start again"), last)
}

// notSavedSummary lists what was not saved, for the run's last message.
func (r *messagesRun) notSavedSummary() string {
	if len(r.notSaved) == 0 {
		return ""
	}
	return fmt.Sprintf(". %d file(s) could not be saved; a note in the save folder says why for each", len(r.notSaved))
}
