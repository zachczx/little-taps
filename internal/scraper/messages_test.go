package scraper

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"little-taps/internal/alert"
)

// fakeMessage is one message of a fake chat. label is the time above it, if it
// starts a group.
type fakeMessage struct {
	label        string
	sender, role string
	reply, text  string
	photos       int
	video        bool
	// file is a document's or an announcement's name, and kind what it opens:
	// "direct", "attached", "web", "both", "newsletter", "pictures" or "broken".
	file, kind string
	// opened says a document was opened before, so its row has no status.
	opened bool
	// tall is extra height, for a message longer than the screen.
	tall int
}

func (m fakeMessage) height(label string) int {
	height := 27 + 53 + 30 + 33 + m.tall
	if label != "" {
		height += 107
	}
	if m.reply != "" {
		height += 50
	}
	switch {
	case m.photos > 0 || m.video:
		height += 444
	case m.file != "":
		height += 205
	default:
		height += 60
	}
	return height
}

const (
	fakeChatTop, fakeChatBottom = 319, 2775
	fakeBatch                   = 5
)

// fakeChat is the app's chat: it holds the newest messages at first and loads
// older ones, jumping to the oldest of them, when pulled down at its top.
type fakeChat struct {
	t        *testing.T
	messages []fakeMessage
	loaded   int // the oldest message loaded
	offset   int
	screen   string // "chat", "photo", "video", "web", "news", "pdf", "outside" or "home"
	at, item int    // the message and photo that is open
	scrolled int    // how far down an announcement's page is

	files     map[string][]byte
	modified  map[string]int64
	clock     int64
	opened    []string // what was tapped open
	removed   []string
	overshoot int // percent
	// crashAt closes the app when that many things were opened.
	crashAt int
	// loading is how many more dumps show only the app's spinner.
	loading int
	// stuck keeps older messages from loading.
	stuck bool
	// lateFiles is how many dumps of a page come before its attachments do.
	lateFiles int
	// flings makes the scrolls down with these numbers go further by so much.
	flings map[int]int
	downs  int
	// blank is how many dumps of a page come before its text does.
	blank int
	// bareFrom is the number of the first opening from which no attachment comes.
	bareFrom int
	// blankFrom is the number of the first opening from which no text comes.
	blankFrom int
	// gaps is how many more openings of a page lack some of its words.
	gaps int
	// painted gives each message bands of its own all the way down, so a picture
	// shows what is in it.
	painted bool
	// noShots is how many more screenshots fail.
	noShots int
	// offline makes documents not arrive.
	offline bool
	// gone is a document that never arrives. slow is one that arrives only when
	// the files were listed slowBy more times after it was asked for.
	gone, slow string
	slowBy     int
	late       func()
}

// fakePageShots keeps the screenshots of announcements by how far they are
// scrolled, since making one is slow.
var fakePageShots sync.Map

func newFakeChat(t *testing.T, messages []fakeMessage) *fakeChat {
	f := &fakeChat{t: t, messages: messages, screen: "chat", files: map[string][]byte{}, modified: map[string]int64{}}
	f.loaded = max(0, len(messages)-fakeBatch)
	f.offset = f.maxOffset()
	return f
}

// label is the time above message i. The oldest one loaded always has one: its
// own, here a minute after that of the message before.
func (f *fakeChat) label(i int) string {
	if label := f.messages[i].label; label != "" || i > f.loaded {
		return label
	}
	first := i
	for f.messages[first].label == "" {
		first--
	}
	start, err := time.Parse("2006-01-02 15:04", f.messages[first].label)
	if err != nil {
		f.t.Fatal(err)
	}
	return start.Add(time.Duration(i-first) * time.Minute).Format("2006-01-02 15:04")
}

func (f *fakeChat) length() int {
	length := 0
	for i := f.loaded; i < len(f.messages); i++ {
		length += f.messages[i].height(f.label(i))
	}
	return length + 90
}

func (f *fakeChat) maxOffset() int { return max(0, f.length()-(fakeChatBottom-fakeChatTop)) }

// each calls fn with every loaded message and where its row is on screen.
func (f *fakeChat) each(fn func(i, top, content int)) {
	y := fakeChatTop - f.offset
	for i := f.loaded; i < len(f.messages); i++ {
		m, label := f.messages[i], f.label(i)
		content := y + 27 + 53 + 30
		if label != "" {
			content += 107
		}
		if m.reply != "" {
			content += 50
		}
		fn(i, y, content)
		y += m.height(label)
	}
}

func fakePhotoBounds(p, content int) image.Rectangle {
	return image.Rect(219+p*363, content, 558+p*363, content+339)
}

func (f *fakeChat) dump() string {
	if f.loading > 0 {
		f.loading--
		return `<hierarchy>` + node("pb", "", image.Rect(600, 1463, 744, 1607), "") + `</hierarchy>`
	}
	bar := node("title_bar", "", image.Rect(0, 151, 1344, 301), "")
	read := node("text_read", "Read", image.Rect(1134, 2380, 1299, 2545), "")
	m := f.messages[f.at]
	switch f.screen {
	case "photo":
		return `<hierarchy>` + node("gvp_gallery", "", image.Rect(0, 0, 1344, 2920), "") + node("iv_close", "", image.Rect(45, 45, 165, 165), "") + node("iv_save", "", image.Rect(1194, 2740, 1314, 2860), "") + `</hierarchy>`
	case "video":
		return `<hierarchy>` + node("videoController1", "", image.Rect(0, 0, 1344, 2920), "") + node("iv_close", "", image.Rect(45, 45, 165, 165), "") + node("iv_save", "", image.Rect(1194, 2590, 1314, 2710), "") + `</hierarchy>`
	case "web":
		text, attached := "", ""
		if f.blank > 0 {
			f.blank--
		} else if f.blankFrom > 0 && len(f.opened) >= f.blankFrom {
		} else if m.kind == "web" || m.kind == "both" {
			letter := `text="We will "`
			if f.gaps > 0 {
				letter = `text=""`
			}
			text = `<node class="android.view.View" text="Dear Parents,&#10;" bounds="[30,646][282,706]" /><node class="android.view.View" ` + letter + ` bounds="[30,772][300,800]" /><node class="android.view.View" text="" content-desc="close early" bounds="[300,772][600,800]" /><node class="android.widget.TextView" text="." bounds="[600,772][610,800]" />`
		}
		if f.lateFiles > 0 {
			f.lateFiles--
		} else if f.bareFrom > 0 && len(f.opened) >= f.bareFrom {
		} else if m.kind == "attached" || m.kind == "both" {
			attached = node("tv_attachments", "1 attachments", image.Rect(45, 2566, 393, 2650), "") +
				node("rl_item_announcement_img", "", image.Rect(60, 2674, 426, 2920), node("tv_attachment_name", html.EscapeString(m.file)+" 2026.pdf", image.Rect(90, 2710, 396, 2767), ""))
		}
		return `<hierarchy>` + bar + `<node class="android.webkit.WebView" text="" bounds="[0,301][1344,2920]"><node class="android.webkit.WebView" text="Announcement" bounds="[0,301][1344,2920]">` + text + `</node></node>` + read + attached + `</hierarchy>`
	case "news":
		return `<hierarchy>` + node("rl_happening_detail", "", image.Rect(0, 151, 1344, 2920), bar+node("cb_favourite", "", image.Rect(1236, 188, 1329, 281), "")+
			node("tv_content_title", html.EscapeString(m.file), image.Rect(0, 528, 1344, 737), "")+node("rl_item_happening_image", "", image.Rect(30, 767, 1314, 2521), "")) + read + `</hierarchy>`
	case "pdf":
		return `<hierarchy>` + node("pdfView", "", image.Rect(0, 319, 1344, 2920), "") + `</hierarchy>`
	case "outside", "home":
		return `<hierarchy><node resource-id="" text="elsewhere" bounds="[0,0][1344,2992]" /></hierarchy>`
	}
	var rows strings.Builder
	f.each(func(i, top, content int) {
		m, label := f.messages[i], f.label(i)
		clip := func(r image.Rectangle) (image.Rectangle, bool) {
			r = r.Intersect(image.Rect(0, fakeChatTop, 1344, fakeChatBottom))
			return r, !r.Empty()
		}
		row, ok := clip(image.Rect(30, top, 1314, top+m.height(label)))
		if !ok {
			return
		}
		part := func(id, text string, r image.Rectangle, children string) string {
			if r, ok := clip(r); ok {
				return node(id, html.EscapeString(text), r, children)
			}
			return ""
		}
		head := top + 27
		if label != "" {
			head += 107
		}
		inner := ""
		if label != "" {
			inner += part("tv_send_time", label, image.Rect(507, top+27, 836, top+104), "")
		}
		inner += part("tv_user_name", m.sender, image.Rect(180, head, 379, head+53), "")
		if m.role != "" {
			inner += part("tv_relation", m.role, image.Rect(388, head, 508, head+53), "")
		}
		body := ""
		if m.reply != "" {
			body += part("tv_reply", "|  "+m.reply, image.Rect(192, content-50, 1257, content), "")
		}
		switch {
		case m.photos > 0:
			for p := range m.photos {
				body += part("ff_bg", "", fakePhotoBounds(p, content), "")
			}
			body += part("tv_comments", m.text, image.Rect(207, content+339, 570, content+420), "")
		case m.video:
			body += part("iv_attachment", "", fakePhotoBounds(0, content), "") + part("tv_video_comments", m.text, image.Rect(192, content+339, 552, content+420), "")
		case m.file != "":
			status := ""
			if m.kind == "direct" && !m.opened {
				status = part("tv_file_status", "undownload", image.Rect(333, content+156, 597, content+205), "")
			}
			body += part("rl_file", "", image.Rect(192, content, 1272, content+205), part("tv_file_name", m.file, image.Rect(333, content, 1272, content+156), "")+status)
		case m.text != "":
			body += part("tv_msg", m.text, image.Rect(207, content, 1272, content+60+m.tall), "")
		default:
			body += part("tv_voice", "", image.Rect(207, content, 1272, content+60), "")
		}
		rows.WriteString(node("rl_msg_rooter", "", row, inner+part("rl_content", "", image.Rect(162, content-30, 1302, content+500+m.tall), body)))
	})
	return `<hierarchy>` + bar + node("lv_comm_book", "", image.Rect(0, fakeChatTop, 1344, fakeChatBottom), rows.String()) + node("edit_msg", "", image.Rect(129, 2796, 1071, 2899), "") + `</hierarchy>`
}

// chatShot is a screenshot of the chat, with each photo in a pattern of its own.
// It works out only the pixels that are asked for, and goes through the run as an
// image format of its own, since a real one of this size is slow to make.
type chatShot map[image.Rectangle]int

func (chatShot) ColorModel() color.Model { return color.GrayModel }
func (chatShot) Bounds() image.Rectangle { return image.Rect(0, 0, 1344, 2992) }
func (s chatShot) At(x, y int) color.Color {
	for thumb, number := range s {
		if image.Pt(x, y).In(thumb) && y >= fakeChatTop && y < fakeChatBottom {
			return color.Gray{Y: uint8(128 * (number >> ((y - thumb.Min.Y) / 30) & 1))}
		}
	}
	return color.White
}

const chatShotFormat = "chatshot"

var (
	chatShots     sync.Map
	chatShotCount atomic.Int64
)

func init() {
	open := func(data io.Reader) (image.Image, error) {
		var id int64
		if _, err := fmt.Fscanf(data, chatShotFormat+" %d", &id); err != nil {
			return nil, err
		}
		shot, _ := chatShots.LoadAndDelete(id)
		return shot.(image.Image), nil
	}
	image.RegisterFormat(chatShotFormat, chatShotFormat, func(data io.Reader) (image.Image, error) { return open(data) },
		func(data io.Reader) (image.Config, error) { return image.Config{}, errors.New("not needed") })
}

func (f *fakeChat) chatShot() []byte {
	id := chatShotCount.Add(1)
	if f.painted {
		chatShots.Store(id, f.paintedShot())
		return fmt.Appendf(nil, "%s %d", chatShotFormat, id)
	}
	shot := chatShot{}
	f.each(func(i, _, content int) {
		for p := range f.messages[i].photos {
			shot[fakePhotoBounds(p, content)] = i*8 + p + 1
		}
	})
	chatShots.Store(id, shot)
	return fmt.Appendf(nil, "%s %d", chatShotFormat, id)
}

func (f *fakeChat) put(file string, data []byte) {
	f.clock++
	f.files[file], f.modified[file] = data, f.clock
}

func fakePDF(name string) []byte { return []byte("%PDF-1.7\n" + name + "\n%%EOF\n") }

func (f *fakeChat) open(screen string, i, item int) {
	f.screen, f.at, f.item, f.scrolled = screen, i, item, 0
	f.opened = append(f.opened, screen)
	if len(f.opened) > 1 && f.gaps > 0 {
		f.gaps--
	}
	if f.crashAt > 0 && len(f.opened) == f.crashAt {
		f.screen = "home"
	}
}

func (f *fakeChat) tap(x, y int) {
	m, point := f.messages[f.at], image.Pt(x, y)
	if (f.screen == "web" || f.screen == "news") && point.In(image.Rect(1134, 2380, 1299, 2545)) {
		f.t.Fatal("tapped the Read button")
	}
	switch f.screen {
	case "photo", "video":
		switch {
		case point.In(image.Rect(45, 45, 165, 165)):
			// Unlike going back, the close button sends the chat to its end.
			f.screen, f.offset = "chat", f.maxOffset()
		case f.screen == "photo" && point.In(image.Rect(1194, 2740, 1314, 2860)):
			f.put(fmt.Sprintf("%s/%d.jpeg", picturesDir, 1000+f.clock), encodeJPEG(f.t, color.RGBA{uint8(f.at * 9), uint8(f.item * 90), 80, 255}))
		case f.screen == "video" && point.In(image.Rect(1194, 2590, 1314, 2710)):
			f.put(appDownloadDir+"/5033.mp4", fakeVideo(byte(f.at)))
			f.put(moviesDir+"/5033.mp4", fakeVideo(byte(f.at)))
		}
		return
	case "web":
		if point.In(image.Rect(60, 2674, 426, 2920)) {
			f.fetch(appFileDir+"/"+m.file+" 2026.pdf", m.file)
			f.screen = "outside"
			return
		}
	case "news":
		if point.In(image.Rect(30, 767, 1314, 2521)) {
			if m.kind == "newsletter" {
				f.fetch(fmt.Sprintf("%s/17978%d.pdf", appPDFDir, f.at), m.file)
			}
			f.screen = "pdf"
			return
		}
	case "chat":
		hit := false
		f.each(func(i, _, content int) {
			m := f.messages[i]
			for p := range max(m.photos, 1) {
				if (m.photos > 0 || m.video) && point.In(fakePhotoBounds(p, content)) {
					hit = true
					f.open(map[bool]string{true: "video", false: "photo"}[m.video], i, p)
				}
			}
			if m.file == "" || !point.In(image.Rect(192, content, 1272, content+205)) {
				return
			}
			hit = true
			switch m.kind {
			case "direct":
				f.fetch(fmt.Sprintf("%s%s/17980%d.pdf", appFileDir, appFileDir, i), m.file)
				f.open("outside", i, 0)
			case "attached", "web", "both", "broken":
				f.open("web", i, 0)
			default:
				f.open("news", i, 0)
			}
		})
		if hit {
			return
		}
	}
	f.t.Fatalf("tap at %d,%d on the %s screen hit nothing", x, y, f.screen)
}

// fetch downloads a document, unless the app has it.
func (f *fakeChat) fetch(file, name string) {
	if _, ok := f.files[file]; ok || f.offline || name == f.gone {
		return
	}
	if name == f.slow {
		f.late = func() { f.put(file, fakePDF(name)) }
		return
	}
	f.put(file, fakePDF(name))
}

func (f *fakeChat) list(folders ...string) string {
	if f.late != nil {
		if f.slowBy--; f.slowBy < 0 {
			f.late()
			f.late = nil
		}
	}
	var out strings.Builder
	for _, file := range slices.Sorted(func(yield func(string) bool) {
		for file := range f.files {
			if !yield(file) {
				return
			}
		}
	}) {
		if slices.Contains(folders, path.Dir(file)) {
			fmt.Fprintf(&out, "%d %d %s\n", len(f.files[file]), f.modified[file], file)
		}
	}
	return out.String()
}

func (f *fakeChat) run(_ context.Context, args ...string) ([]byte, error) {
	cmd := strings.Join(args, " ")
	switch {
	case cmd == "shell wm size":
		return []byte("Physical size: 1344x2992\n"), nil
	case cmd == "shell dumpsys window":
		app := map[string]string{"home": "com.google.android.apps.nexuslauncher", "outside": "com.google.android.apps.docs"}[f.screen]
		if app == "" {
			app = appPackageName
		}
		return []byte("mCurrentFocus=Window{1 u0 " + app + "/.MainActivity}\n"), nil
	case cmd == "shell "+timeZoneCommand:
		return []byte("GMT\n+0000\n"), nil
	case strings.Contains(cmd, "uiautomator dump"):
		return []byte(f.dump()), nil
	case cmd == "shell "+documentListCommand:
		return []byte(f.list(appFileDir, appFileDir+appFileDir, appPDFDir)), nil
	case cmd == "shell "+videoListCommand:
		return []byte(f.list(appDownloadDir, moviesDir)), nil
	case strings.HasPrefix(cmd, "shell tail -c 2048 "):
		return []byte("1\n"), nil
	case cmd == "exec-out screencap -p":
		if f.noShots > 0 {
			f.noShots--
			return nil, errors.New("no screen")
		}
		if f.screen == "chat" {
			return f.chatShot(), nil
		}
		if shot, ok := fakePageShots.Load(f.scrolled); ok {
			return shot.([]byte), nil
		}
		img := image.NewRGBA(image.Rect(0, 0, 1344, 2992))
		draw.Draw(img, image.Rect(0, 400-f.scrolled/4, 1344, 900-f.scrolled/4), &image.Uniform{color.RGBA{200, 30, 30, 255}}, image.Point{}, draw.Src)
		var out bytes.Buffer
		err := png.Encode(&out, img)
		fakePageShots.Store(f.scrolled, out.Bytes())
		return out.Bytes(), err
	case strings.HasPrefix(cmd, "shell input tap "):
		var x, y int
		fmt.Sscanf(cmd, "shell input tap %d %d", &x, &y)
		f.tap(x, y)
		return nil, nil
	case strings.HasPrefix(cmd, "shell input swipe "):
		var x1, y1, x2, y2, ms int
		fmt.Sscanf(cmd, "shell input swipe %d %d %d %d %d", &x1, &y1, &x2, &y2, &ms)
		moved := y1 - y2
		if f.screen != "chat" {
			f.scrolled = min(f.scrolled+moved, 1000)
			return nil, nil
		}
		if moved < 0 && f.offset == 0 && f.loaded > 0 && !f.stuck {
			f.loaded = max(0, f.loaded-fakeBatch)
			return nil, nil
		}
		if moved > 0 {
			f.downs++
			moved += moved*f.overshoot/100 + f.flings[f.downs]
		}
		// Going past the end asks for new messages.
		if f.offset+moved > f.maxOffset() {
			f.loading = 3
		}
		f.offset = min(f.maxOffset(), max(0, f.offset+moved))
		return nil, nil
	case cmd == "shell input keyevent 4":
		switch f.screen {
		case "outside":
			f.screen = "chat"
			if f.messages[f.at].kind != "direct" {
				f.screen = "web"
			}
		case "pdf":
			f.screen = "news"
		case "chat":
			f.t.Fatal("pressed Back in the chat")
		default:
			f.screen = "chat"
		}
		return nil, nil
	case strings.HasPrefix(cmd, "shell ls -1 -t -- "):
		var names []string
		for file := range f.files {
			if path.Dir(file) == picturesDir {
				names = append(names, path.Base(file))
			}
		}
		return []byte(strings.Join(names, "\n") + "\n"), nil
	case args[0] == "pull":
		return nil, os.WriteFile(args[2], f.files[args[1]], 0o600)
	case strings.HasPrefix(cmd, "shell if [ -f "):
		for file, data := range f.files {
			if strings.HasPrefix(args[1], "if [ -f "+shellQuote(file)+" ]") {
				return fmt.Appendf(nil, "%d\n", len(data)), nil
			}
		}
		return []byte("missing\n"), nil
	case strings.HasPrefix(cmd, "shell s=$(wc -c < "):
		for file := range f.files {
			if strings.Contains(args[1], "rm -- "+shellQuote(file)) {
				delete(f.files, file)
				f.removed = append(f.removed, file)
				return []byte("removed\n"), nil
			}
		}
	}
	f.t.Fatalf("unexpected ADB command: %v", args)
	return nil, nil
}

func runFakeChat(t *testing.T, chat *fakeChat, layout saveLayout, date, until string, maxFiles int) ([]Event, error) {
	t.Helper()
	return runFakeChatWith(t, chat, layout, date, until, maxFiles, false)
}

func runFakeChatWith(t *testing.T, chat *fakeChat, layout saveLayout, date, until string, maxFiles int, pictures bool) ([]Event, error) {
	t.Helper()
	var events []Event
	adb := &adbClient{pace: 0.5, runFn: chat.run, photoSource: RecompressedPhotos, report: func(e Event) { events = append(events, e) }}
	notify, err := alert.New("off")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) {
		err = runMessages(context.Background(), adb, &undatedPhotos{}, layout, date, until, maxFiles, 1, pictures, notify, 0)
	})
	return events, err
}

const teacher = "Teacher"

// sampleChat has a message of each kind over a few days. The times are GMT, as
// the emulator's are, so 17:30 is already the next day in Singapore.
func sampleChat() []fakeMessage {
	return []fakeMessage{
		{label: "2026-11-02 01:00", sender: "Teacher Ann", role: teacher, text: "Long ago"},
		{sender: "Mum", text: "ok"},
		{sender: "Teacher Ann", role: teacher, photos: 1},
		{label: "2026-12-14 05:18", sender: "Teacher May", role: teacher, file: "Old notice", kind: "attached"},
		{sender: "Mum", text: "ok"},
		{label: "2026-12-16 02:12", sender: "Teacher Ann", role: teacher, text: "Look at these!", photos: 2},
		{sender: "Mum", text: "ok"},
		{sender: "Teacher Ann", role: teacher, video: true, text: "And this"},
		{sender: "Mum", text: "ok"},
		{sender: "Mum", photos: 1, text: "At home"},
		{sender: "Mum", file: "16 Oct.pdf", kind: "direct"},
		{label: "2026-12-16 17:30", sender: "Principal Lee", role: teacher, file: "October Newsletter", kind: "newsletter"},
		{sender: "Principal Lee", role: teacher, file: "Update: Unit 3A & 2B", kind: "attached"},
		{sender: "Teacher Ann", role: teacher, file: "02. Medicine Form.pdf", kind: "direct"},
		{label: "2026-12-18 05:00", sender: "Principal Lee", role: teacher, file: "Early Dismissal", kind: "web"},
		{sender: "Mum", reply: "Principal Lee: Early Dismissal", text: "Noted & 谢谢 🎄"},
		{sender: "Teacher Ann", role: teacher},
	}
}

var sampleChatFiles = []string{
	"2026-12-16_101200_000.jpg", "2026-12-16_101201_001.jpg", "2026-12-16_101202_002.mp4", "2026-12-16_messages.txt",
	"2026-12-17_013000_000_October Newsletter.pdf", "2026-12-17_013001_001_Update Unit 3A & 2B 2026.pdf", "2026-12-17_013002_002_02. Medicine Form.pdf", "2026-12-17_messages.txt",
	"2026-12-18_130000_000_page-02.jpg", "2026-12-18_130000_000_page-01.jpg", "2026-12-18_messages.txt",
}

func checkNames(t *testing.T, dir string, want []string) {
	t.Helper()
	got := visibleNames(t, dir)
	slices.Sort(got)
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Fatalf("saved\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func readText(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestMessagesSavesTheChat(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	events, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, sampleChatFiles)
	if len(chat.files) != 0 {
		t.Errorf("left on the device: %v", chat.files)
	}
	want := `Messages of Wednesday, 16 December 2026, in Singapore time. The app gives one time for messages sent close together.

10:12

Teacher Ann (Teacher):
Look at these!
  Saved: 2026-12-16_101200_000.jpg
  Saved: 2026-12-16_101201_001.jpg

Mum:
ok

Teacher Ann (Teacher):
And this
  Saved: 2026-12-16_101202_002.mp4

Mum:
ok

Mum:
At home
[Photo]

Mum:
[File] 16 Oct.pdf
`
	if got := readText(t, filepath.Join(dir, "2026-12-16_messages.txt")); got != want {
		t.Errorf("text of 16 December:\n%s\nwant:\n%s", got, want)
	}
	last := readText(t, filepath.Join(dir, "2026-12-18_messages.txt"))
	for _, part := range []string{"[Announcement] Early Dismissal\nDear Parents,\nWe will close early.\n", "Mum:\n> Principal Lee: Early Dismissal\nNoted & 谢谢 🎄\n", "[A message of a kind Little Taps cannot read]"} {
		if !strings.Contains(last, part) {
			t.Errorf("text of 18 December lacks %q:\n%s", part, last)
		}
	}
	if got := readText(t, filepath.Join(dir, "2026-12-17_013000_000_October Newsletter.pdf")); got != string(fakePDF("October Newsletter")) {
		t.Errorf("newsletter holds %q", got)
	}
	info, err := os.Stat(filepath.Join(dir, "2026-12-17_013001_001_Update Unit 3A & 2B 2026.pdf"))
	if err != nil || info.ModTime().UTC().Format("2006-01-02 15:04:05") != "2026-12-16 17:30:01" {
		t.Errorf("document dated %v, %v", info.ModTime(), err)
	}
	if done := events[len(events)-1]; done.Saved != 8 || !strings.Contains(done.Message, "Read 12 messages and saved 8 file(s)") {
		t.Errorf("last event: %+v", done)
	}

	// A second run opens nothing and changes nothing.
	again := newFakeChat(t, sampleChat())
	before := map[string]string{}
	for _, name := range sampleChatFiles {
		before[name] = readText(t, filepath.Join(dir, name))
	}
	if _, err := runFakeChat(t, again, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, sampleChatFiles)
	if len(again.opened) != 0 {
		t.Errorf("opened %v again", again.opened)
	}
	// The page's text is only read when the page is opened.
	for _, name := range sampleChatFiles {
		if after := readText(t, filepath.Join(dir, name)); after != before[name] {
			t.Errorf("a second run changed %s:\n%.2000s\nfrom:\n%.2000s", name, after, before[name])
		}
	}
}

func TestMessagesStopsAfterTheEndDate(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), filepath.Join(t.TempDir(), "2026")
	if _, err := runFakeChat(t, chat, saveLayout{root: dir, months: true}, "2026-12-14", "2026-12-16", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, filepath.Join(dir, "12"), append([]string{"2026-12-14_131800_000_Old notice 2026.pdf", "2026-12-14_messages.txt"}, sampleChatFiles[:4]...))
}

func TestMessagesFromTheStartOfTheChat(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2020-01-01", "2026-11-30", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, []string{"2026-11-02_090000_000.jpg", "2026-11-02_messages.txt"})
}

const longMessage = "A very long message about the end of the term, which goes on for more than two screens"

func TestMessagesFollowsScrollsThatGoTooFar(t *testing.T) {
	for _, overshoot := range []int{4, 12, -20} {
		messages := sampleChat()
		// Longer than two screens, between messages that look the same.
		messages[8].tall, messages[8].text = 5600, longMessage
		chat, dir := newFakeChat(t, messages), t.TempDir()
		chat.overshoot = overshoot
		if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
			t.Fatalf("overshoot %d%%: %v", overshoot, err)
		}
		checkNames(t, dir, sampleChatFiles)
		text := readText(t, filepath.Join(dir, "2026-12-16_messages.txt"))
		if strings.Count(text, longMessage) != 1 || strings.Count(text, "\nok\n") != 1 || !strings.Contains(text, "[File] 16 Oct.pdf") {
			t.Errorf("overshoot %d%%:\n%s", overshoot, text)
		}
	}
}

func TestMessagesFindsItsPlaceAfterAFling(t *testing.T) {
	// run saves the chat with one scroll going far too far, and returns the text.
	run := func(t *testing.T, scroll, far int) string {
		messages := sampleChat()
		// Without a caption, a photo cut off at the top has nothing to go by.
		messages[5].text = ""
		chat, dir := newFakeChat(t, messages), t.TempDir()
		chat.flings = map[int]int{scroll: far}
		if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
			t.Fatal(err)
		}
		checkNames(t, dir, sampleChatFiles)
		text := ""
		for _, name := range sampleChatFiles {
			if strings.HasSuffix(name, chatTextSuffix) {
				text += readText(t, filepath.Join(dir, name))
			}
		}
		return text
	}
	want := run(t, 0, 0)
	for _, far := range []int{700, 1500, 2300} {
		for scroll := 1; scroll <= 6; scroll++ {
			t.Run(fmt.Sprintf("%d on scroll %d", far, scroll), func(t *testing.T) {
				t.Parallel()
				if text := run(t, scroll, far); text != want {
					t.Errorf("text:\n%s\nwant\n%s", text, want)
				}
			})
		}
	}
}

// Random chats are read whole, in order and once, or the run says that it lost
// its place. The app moves a little less than the finger, as on the device.
func TestMessagesReadsAnyChatOnce(t *testing.T) {
	// These two have screens of photos without captions, told only by their looks.
	seeds := []int{806, 1363}
	for seed := range 120 {
		seeds = append(seeds, seed)
	}
	stopped := make([]bool, len(seeds))
	t.Run("seeds", func(t *testing.T) {
		for i, seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				stopped[i] = readsRandomChat(t, int64(seed))
			})
		}
	})
	count := 0
	for i, s := range stopped {
		if s {
			count++
			if seeds[i]%2 == 0 {
				t.Errorf("seed %d stopped without a fling", seeds[i])
			}
		}
	}
	if count > len(stopped)/10 {
		t.Errorf("%d of %d runs lost their place", count, len(stopped))
	}
}

func readsRandomChat(t *testing.T, seed int64) (stopped bool) {
	rnd := rand.New(rand.NewSource(seed))
	messages := []fakeMessage{{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"}}
	photos, texts := 0, []string{}
	for i := range 12 + rnd.Intn(25) {
		m := fakeMessage{sender: "Mum"}
		if rnd.Intn(2) == 0 {
			m.sender, m.role = "Teacher Ann", teacher
		}
		captioned := true
		switch rnd.Intn(8) {
		case 0:
			m.tall = 600 + rnd.Intn(3000)
		case 1, 2:
			m.photos, captioned = 1+rnd.Intn(2), rnd.Intn(2) == 0
			if m.role != "" {
				photos += m.photos
			}
		case 3:
			m.tall = rnd.Intn(500)
		}
		if captioned {
			m.text = fmt.Sprintf("message %d.", i)
			texts = append(texts, m.text)
		}
		if i == 0 || rnd.Intn(4) == 0 {
			m.label = fmt.Sprintf("2026-12-16 %02d:%02d", i/6, 10*(i%6))
		}
		messages = append(messages, m)
	}
	chat, dir := newFakeChat(t, messages), t.TempDir()
	chat.flings, chat.painted = map[int]int{}, true
	for i := range 200 {
		chat.flings[i] = -35 - rnd.Intn(6)
	}
	if seed%2 == 1 {
		chat.flings[1+rnd.Intn(8)] = 200 + rnd.Intn(2300)
	}
	events, err := runFakeChatWith(t, chat, saveLayout{root: dir}, "2026-12-16", "", 200, true)
	if errors.Is(err, errChatLost) {
		if pages := chatPagesIn(t, dir); len(pages) > 0 {
			t.Errorf("a day not read to its end has pictures: %v", pages)
		}
		return true
	} else if err != nil {
		t.Fatal(err)
	}
	text, at := readText(t, filepath.Join(dir, "2026-12-16_messages.txt")), -1
	for _, words := range texts {
		place := strings.Index(text, "\n"+words+"\n")
		if strings.Count(text, "\n"+words+"\n") != 1 || place < at {
			t.Errorf("%q is there %d times, at %d after %d", words, strings.Count(text, "\n"+words+"\n"), place, at)
		}
		at = place
	}
	if got := strings.Count(text, savedMark); got != photos {
		t.Errorf("saved %d of %d photos", got, photos)
	}
	if got, want := strings.Count(text, "\nMum:\n")+strings.Count(text, "\nTeacher Ann (Teacher):\n"), len(messages)-1; got != want {
		t.Errorf("wrote %d of %d messages", got, want)
	}
	// A fling may pass a part of a message taller than the screen, which costs the
	// day its pictures and is said.
	lost := slices.ContainsFunc(events, func(e Event) bool { return strings.Contains(e.Message, "lost the place in a message") })
	if !lost {
		checkPictures(t, dir, chat, 1, len(messages))
	} else if pages := chatPagesIn(t, dir); seed%2 == 0 || len(pages) > 0 {
		t.Errorf("lost the place in a message, with the pictures %v", pages)
	}
	return false
}

// A whole day's text stays whatever a later run that stops does.
func TestMessagesKeepsAWholeDay(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"},
		{label: "2026-12-16 01:00", sender: "Mum", text: "first"},
		{sender: "Teacher Ann", role: teacher, photos: 1},
		{sender: "Mum", text: "LAST"},
	}
	dir := t.TempDir()
	day, partial := filepath.Join(dir, "2026-12-16_messages.txt"), filepath.Join(dir, "2026-12-16_messages-partial.txt")
	if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	want := readText(t, day)
	if err := os.Remove(filepath.Join(dir, "2026-12-16_090000_000.jpg")); err != nil {
		t.Fatal(err)
	}
	chat := newFakeChat(t, messages)
	chat.crashAt = 1
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); !errors.Is(err, errAppClosed) {
		t.Fatal(err)
	}
	if got := readText(t, day); got != want {
		t.Errorf("a run that stopped changed the day:\n%s", got)
	}
	readText(t, partial)
	if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the partial text is still there: %v", err)
	}
}

// The text of an announcement is read once, so a run that stops must keep it.
func TestMessagesKeepsAnnouncementTextOfAStoppedRun(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"},
		{label: "2026-12-16 01:00", sender: "Principal Lee", role: teacher, file: "Early Dismissal", kind: "broken"},
		{sender: "Teacher Ann", role: teacher, photos: 1},
		{sender: "Principal Lee", role: teacher, file: "Another", kind: "web"},
		{sender: "Mum", text: strings.Repeat("a long answer ", 40)},
	}
	dir := t.TempDir()
	if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	messages[1].kind = "web"
	if err := os.Remove(filepath.Join(dir, "2026-12-16_090001_001.jpg")); err != nil {
		t.Fatal(err)
	}
	for _, crashAt := range []int{2, 1} {
		chat := newFakeChat(t, messages)
		chat.crashAt = crashAt
		if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); !errors.Is(err, errAppClosed) {
			t.Fatal(err)
		}
	}
	if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	if text := readText(t, filepath.Join(dir, "2026-12-16_messages.txt")); strings.Count(text, "We will close early.") != 2 {
		t.Errorf("text after the last run:\n%s", text)
	}
}

func TestMessagesNoticesThatOlderOnesDoNotLoad(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"},
		{label: "2026-12-16 01:00", sender: "Mum", text: "MORNING"},
	}
	for i := range 6 {
		messages = append(messages, fakeMessage{sender: "Mum", text: fmt.Sprint("m", i)})
	}
	messages = append(messages, fakeMessage{sender: "Teacher Ann", role: teacher, photos: 1})
	dir := t.TempDir()
	stuck := func() *fakeChat {
		chat := newFakeChat(t, messages)
		chat.stuck = true
		return chat
	}
	events, err := runFakeChat(t, stuck(), saveLayout{root: t.TempDir()}, "2026-12-16", "", 100)
	if last := events[len(events)-1].Message; err != nil || !strings.Contains(last, "The chat showed nothing before 2026-12-16") {
		t.Errorf("without an earlier run: %v, %s", err, last)
	}
	if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	names := visibleNames(t, dir)
	if _, err := runFakeChat(t, stuck(), saveLayout{root: dir}, "2026-12-16", "", 100); err == nil || !strings.Contains(err.Error(), "did not load") {
		t.Errorf("after an earlier run: %v", err)
	}
	checkNames(t, dir, names)
}

func TestMessagesStopsAtTheEndOfTheYear(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"},
		{label: "2026-12-30 01:00", sender: "Teacher Ann", role: teacher, photos: 1},
		{label: "2027-01-02 01:00", sender: "Teacher Ann", role: teacher, photos: 1},
	}
	dir := filepath.Join(t.TempDir(), "2026")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	events, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir, months: true}, "2026-12-16", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, nil)
	checkNames(t, filepath.Join(dir, "12"), []string{"2026-12-30_090000_000.jpg", "2026-12-30_messages.txt"})
	if last := events[len(events)-1].Message; !strings.Contains(last, "choose the 2027 folder") {
		t.Errorf("last message: %s", last)
	}
}

func TestMessagesTriesAScreenshotAgain(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	chat.noShots = 2
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil || chat.noShots != 0 {
		t.Fatalf("%v, %d left", err, chat.noShots)
	}
	checkNames(t, dir, sampleChatFiles)
}

func TestMessagesWaitsForAttachments(t *testing.T) {
	messages := sampleChat()
	messages[12].kind = "both"
	chat, dir := newFakeChat(t, messages), t.TempDir()
	chat.lateFiles = 3
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
		t.Fatal(err)
	}
	readText(t, filepath.Join(dir, sampleChatFiles[5]))
}

func TestMessagesNumbersAttachmentsOfTheSameName(t *testing.T) {
	dir := t.TempDir()
	r := &messagesRun{layout: saveLayout{root: dir}}
	item := chatItem{base: filepath.Join(dir, "2026-12-16_090000_000")}
	files := []stagedFile{{final: item.base + "_Form.pdf"}}
	for _, want := range []string{"form (2).pdf", "Form (3).pdf"} {
		name := r.freeName(files, item.base+"_"+strings.Fields(want)[0]+".pdf")
		if filepath.Base(name) != "2026-12-16_090000_000_"+want {
			t.Errorf("got %s, want %s", filepath.Base(name), want)
		}
		files = append(files, stagedFile{final: name})
	}
}

// waitFor runs waitDocument on a device whose files change with time.
func waitFor(t *testing.T, place documentPlace, before map[string]deviceFile, listing func(at time.Duration) string, ends func(at time.Duration) bool) (source string, size int64, took time.Duration, err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		adb := &adbClient{pace: 1, runFn: func(ctx context.Context, args ...string) ([]byte, error) {
			if strings.Contains(args[1], "tail -c") {
				return fmt.Appendf(nil, "%d\n", map[bool]int{true: 1}[ends(time.Since(start))]), nil
			}
			return []byte(listing(time.Since(start))), nil
		}}
		r := &messagesRun{adb: adb, monitor: newProgressMonitor(t.Context(), 0, func(string) {}, func(string) {})}
		defer r.monitor.Close()
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		source, size, _, err = r.waitDocument(ctx, before, place)
		took = time.Since(start)
	})
	return source, size, took, err
}

func TestWaitDocument(t *testing.T) {
	always := func(time.Duration) bool { return true }
	sent := appFileDir + "/storage/emulated/0/1798.docx"
	grows := func(file string) func(at time.Duration) string {
		return func(at time.Duration) string {
			if at > 8*time.Second {
				return "9000 2 " + file + "\n"
			}
			return "1000 1 " + file + "\n"
		}
	}
	for name, test := range map[string]struct {
		place   documentPlace
		before  map[string]deviceFile
		listing func(time.Duration) string
		ends    func(time.Duration) bool
		source  string
		size    int64
	}{
		"two new files":                            {attachedFile("B.pdf"), nil, func(time.Duration) string { return "10 1 " + appFileDir + "/A.pdf\n12 1 " + appFileDir + "/B.pdf\n" }, always, appFileDir + "/B.pdf", 12},
		"two newsletters":                          {newsletterFile, nil, func(time.Duration) string { return "10 1 " + appPDFDir + "/1.pdf\n12 1 " + appPDFDir + "/2.pdf\n" }, always, appPDFDir + "/1.pdf", 10},
		"another file":                             {attachedFile("B.pdf"), nil, func(time.Duration) string { return "10 1 " + appFileDir + "/A.pdf\n" }, always, "", 0},
		"an attachment for a sent file":            {sentFile("B.pdf"), nil, func(time.Duration) string { return "10 1 " + appFileDir + "/A.pdf\n" }, always, "", 0},
		"a pause in a file that cannot be checked": {sentFile("B.docx"), nil, grows(sent), always, sent, 9000},
		"a pause in a PDF":                         {attachedFile("B.pdf"), nil, grows(appFileDir + "/B.pdf"), func(at time.Duration) bool { return at > 8*time.Second }, appFileDir + "/B.pdf", 9000},
		"a PDF without its end":                    {attachedFile("B.pdf"), nil, func(time.Duration) string { return "10 1 " + appFileDir + "/B.pdf\n" }, func(time.Duration) bool { return false }, "", 0},
		"one the app has":                          {attachedFile("B.pdf"), map[string]deviceFile{appFileDir + "/B.pdf": {10, 1}}, func(time.Duration) string { return "10 1 " + appFileDir + "/B.pdf\n" }, always, appFileDir + "/B.pdf", 10},
		"one that never stops":                     {attachedFile("B.pdf"), nil, func(at time.Duration) string { return fmt.Sprintf("%d 1 %s/B.pdf\n", at.Milliseconds(), appFileDir) }, always, "", 0},
	} {
		source, size, took, err := waitFor(t, test.place, test.before, test.listing, test.ends)
		if source != test.source || size != test.size || (err == nil) != (test.source != "") || took > 11*time.Minute {
			t.Errorf("%s: got %q of %d after %v, %v; want %q of %d", name, source, size, took, err, test.source, test.size)
		}
	}
}

func TestCheckDocument(t *testing.T) {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	if _, err := w.Create("word/document.xml"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		data []byte
		ok   bool
	}{
		"a.pdf": {fakePDF("a"), true}, "b.pdf": {fakePDF("b")[:12], false}, "c.pdf": {[]byte("<html>"), false},
		"a.docx": {archive.Bytes(), true}, "b.docx": {archive.Bytes()[:40], false}, "a.txt": {[]byte("x"), true},
	} {
		file := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(file, test.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkDocument(file); (err == nil) != test.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMessagesPutsALatePhotoSavedLaterInOrder(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-15 01:00", sender: "Mum", text: "Earlier"},
		{label: "2026-12-16 11:30", sender: "Teacher Ann", role: teacher, photos: 1},
		{label: "2026-12-16 12:30", sender: "Teacher Ann", role: teacher, video: true},
	}
	dir := t.TempDir()
	photo, video := filepath.Join(dir, "2026-12-16_193000_000.jpg"), filepath.Join(dir, "2026-12-16_203000_000.mp4")
	for range 2 {
		if _, err := runFakeChat(t, newFakeChat(t, messages), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
			t.Fatal(err)
		}
		for file, want := range map[string]string{photo: "09:00:00", video: "09:00:01"} {
			if info, err := os.Stat(file); err != nil || info.ModTime().UTC().Format("15:04:05") != want {
				t.Errorf("%s: %v, %v; want %s", filepath.Base(file), info.ModTime().UTC(), err, want)
			}
		}
		if err := os.Remove(photo); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMessagesWaitsForThePageToLoad(t *testing.T) {
	messages := sampleChat()
	messages[12].kind = "both"
	messages[13].opened = true
	chat, dir := newFakeChat(t, messages), t.TempDir()
	chat.blank = 3
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, append([]string{"2026-12-17_013001_001_page-01.jpg", "2026-12-17_013001_001_page-02.jpg"}, sampleChatFiles[4:8]...))
	if text := readText(t, filepath.Join(dir, "2026-12-17_messages.txt")); !strings.Contains(text, "We will close early.") || !strings.Contains(text, "[File] 02. Medicine Form.pdf\n  Saved") {
		t.Errorf("text:\n%s", text)
	}
}

func TestMessagesKeepsRepeatedMessages(t *testing.T) {
	messages := []fakeMessage{{label: "2026-12-01 01:00", sender: "Teacher Ann", role: teacher, text: "Earlier"}}
	for i := range 40 {
		m := fakeMessage{sender: "Mum", text: "ok"}
		if i == 0 {
			m.label = "2026-12-16 01:00"
		}
		messages = append(messages, m)
	}
	for i := range 15 {
		messages = append(messages, fakeMessage{sender: "Mum", text: fmt.Sprint("Something else ", i)})
	}
	chat, dir := newFakeChat(t, messages), t.TempDir()
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(readText(t, filepath.Join(dir, "2026-12-16_messages.txt")), "\nok\n"); got != 40 {
		t.Errorf("wrote %d of 40 messages that are the same", got)
	}
}

func TestMessagesDatesLatePhotosLikeActivities(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-15 01:00", sender: "Mum", text: "Earlier"},
		{label: "2026-12-16 11:30", sender: "Teacher Ann", role: teacher, photos: 2},
		{label: "2026-12-16 12:30", sender: "Teacher Ann", role: teacher, video: true},
	}
	chat, dir := newFakeChat(t, messages), t.TempDir()
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"2026-12-16_193000_000.jpg": "09:00:00", "2026-12-16_193001_001.jpg": "09:00:01", "2026-12-16_203000_000.mp4": "09:00:02"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.ModTime().UTC().Format("15:04:05"); got != want {
			t.Errorf("%s is dated %s UTC, want %s", name, got, want)
		}
	}
}

func TestMessagesReopensAPageWithoutItsWords(t *testing.T) {
	for gaps, opened := range map[int]int{1: 2, 100: 3} {
		chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
		chat.gaps = gaps
		if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-18", "", 100); err != nil {
			t.Fatal(err)
		}
		if len(chat.opened) != opened {
			t.Errorf("%d gaps: opened the page %d times, want %d", gaps, len(chat.opened), opened)
		}
		text := readText(t, filepath.Join(dir, "2026-12-18_messages.txt"))
		if strings.Contains(text, "We will close early.") != (gaps == 1) || strings.Contains(text, "could not be read") != (gaps == 100) {
			t.Errorf("%d gaps:\n%s", gaps, text)
		}
	}
}

func TestMessagesSavesPicturesOfANewsletterTheAppHas(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	cached := appPDFDir + "/1797811.pdf"
	chat.put(cached, fakePDF("cached"))
	events, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing says that the PDF there is this newsletter's.
	checkNames(t, dir, append([]string{"2026-12-17_013000_000_page-01.jpg", "2026-12-17_013000_000_page-02.jpg"}, sampleChatFiles[5:8]...))
	if countWarnings(events) != 1 {
		t.Errorf("events: %+v", events)
	}
	if slices.Contains(chat.removed, cached) {
		t.Error("removed a file that was on the device before the run")
	}
}

// documentChat has three documents of one kind, a day apart.
func documentChat(kind string) []fakeMessage {
	messages := []fakeMessage{{label: "2026-12-10 01:00", sender: "Mum", text: "Long ago"}}
	for i, name := range []string{"First", "Second", "Third"} {
		if kind == "direct" {
			name += ".pdf"
		}
		messages = append(messages, fakeMessage{label: fmt.Sprintf("2026-12-%d 02:00", 14+i), sender: "Teacher Ann", role: teacher, file: name, kind: kind})
	}
	return messages
}

func TestMessagesGoesOnAfterADocumentThatDoesNotArrive(t *testing.T) {
	saved := func(dir, name string) bool {
		found, err := filepath.Glob(filepath.Join(dir, "*_"+name+".pdf"))
		if err != nil {
			t.Fatal(err)
		}
		if len(found) == 1 && !strings.Contains(readText(t, found[0]), name) {
			t.Errorf("%s holds another document", found[0])
		}
		return len(found) == 1
	}
	type goesOn struct {
		name, kind string
		prepare    func(*fakeChat)
	}
	tests := []goesOn{
		{"a newsletter the app has", "newsletter", func(f *fakeChat) { f.put(appPDFDir+"/179781.pdf", fakePDF("First")) }},
		{"a file that is gone", "direct", func(f *fakeChat) { f.gone = "First.pdf" }},
	}
	// From about when the first one is given up on, to well into the wait.
	for by := 31; by <= 38; by++ {
		for kind, name := range map[string]string{"newsletter": "First", "direct": "First.pdf"} {
			tests = append(tests, goesOn{fmt.Sprintf("a %s that comes after %d looks", kind, by), kind, func(f *fakeChat) { f.slow, f.slowBy = name, by }})
		}
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			chat, dir := newFakeChat(t, documentChat(test.kind)), t.TempDir()
			test.prepare(chat)
			if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-14", "2026-12-16", 100); err != nil {
				t.Fatal(err)
			}
			if saved(dir, "First") || !saved(dir, "Second") || !saved(dir, "Third") {
				t.Errorf("saved %v", visibleNames(t, dir))
			}
		})
	}
}

func TestMessagesNotesWhatCannotBeSaved(t *testing.T) {
	messages := sampleChat()
	messages[12].kind = "broken"
	chat, dir := newFakeChat(t, messages), t.TempDir()
	events, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100)
	if err != nil {
		t.Fatal(err)
	}
	note := "2026-12-17_013001_001.not-saved.txt"
	checkNames(t, dir, []string{sampleChatFiles[4], note, sampleChatFiles[6], sampleChatFiles[7]})
	if text := readText(t, filepath.Join(dir, note)); !strings.Contains(text, "its page is empty") || !strings.Contains(text, "in the chat") {
		t.Errorf("note: %s", text)
	}
	if last := events[len(events)-1].Message; !strings.Contains(last, "1 file(s) could not be saved") {
		t.Errorf("last message: %s", last)
	}
	// The next run tries again, and removes the note when it saves the file.
	if _, err := runFakeChat(t, newFakeChat(t, sampleChat()), saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, sampleChatFiles[4:8])
}

func TestMessagesStopsWhenNothingDownloads(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	chat.messages[11].kind = "attached"
	chat.offline = true
	// Each of its own kind, since a kind is not tried again in a run.
	chat.messages[14].kind, chat.messages[14].file = "attached", "Another notice"
	_, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "", 100)
	if err == nil || !strings.Contains(err.Error(), "3 files in a row") {
		t.Fatalf("err = %v", err)
	}
	// Files that failed before do not stop the next run.
	again := newFakeChat(t, chat.messages)
	again.offline = true
	events, err := runFakeChat(t, again, saveLayout{root: dir}, "2026-12-17", "", 100)
	if err != nil || !strings.Contains(events[len(events)-1].Message, "4 file(s) could not be saved") {
		t.Fatalf("second run: %v, %+v", err, events[len(events)-1])
	}
}

func TestMessagesSaysWhenTheAppCloses(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	chat.crashAt = 2
	_, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 100)
	if !errors.Is(err, errAppClosed) {
		t.Fatalf("err = %v", err)
	}
	partial := "2026-12-16_messages-partial.txt"
	checkNames(t, dir, []string{sampleChatFiles[0], partial})
	if text := readText(t, filepath.Join(dir, partial)); !strings.HasSuffix(text, "for the rest of the day.)\n") {
		t.Errorf("text of a day the run stopped in:\n%s", text)
	}
	if _, err := runFakeChat(t, newFakeChat(t, sampleChat()), saveLayout{root: dir}, "2026-12-16", "", 100); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, sampleChatFiles)
	if text := readText(t, filepath.Join(dir, sampleChatFiles[3])); strings.Contains(text, "stopped here") || !strings.Contains(text, "[File] 16 Oct.pdf") {
		t.Errorf("text after a second run:\n%s", text)
	}
}

func TestMessagesStopsAtTheLimit(t *testing.T) {
	chat, dir := newFakeChat(t, sampleChat()), t.TempDir()
	events, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-16", "", 4)
	if err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, append([]string{"2026-12-17_messages-partial.txt"}, sampleChatFiles[:5]...))
	if last := events[len(events)-1].Message; !strings.Contains(last, "4-file limit on 2026-12-17") {
		t.Errorf("last message: %s", last)
	}
}

func TestMessagesNeedsTheChatOpen(t *testing.T) {
	chat := newFakeChat(t, sampleChat())
	chat.screen = "pdf"
	if _, err := runFakeChat(t, chat, saveLayout{root: t.TempDir()}, "2026-12-16", "", 4); !errors.Is(err, ErrPreflight) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckChatOpen(t *testing.T) {
	if err := checkChatOpen([]byte(newFakeChat(t, sampleChat()).dump())); err != nil {
		t.Fatalf("an open chat: %v", err)
	}
	if err := checkChatOpen([]byte(`<hierarchy><node resource-id="` + chatSpinnerID + `"/></hierarchy>`)); err == nil || !strings.Contains(err.Error(), "loading") {
		t.Fatalf("a chat behind the spinner: %v", err)
	}
	if err := checkChatOpen([]byte(`<hierarchy/>`)); err == nil || !strings.Contains(err.Error(), "not on screen") {
		t.Fatalf("another screen: %v", err)
	}
}

func TestTimeZoneOfTheDevice(t *testing.T) {
	for output, want := range map[string]string{"GMT\n+0000\n": "2026-12-23 13:00", "Asia/Singapore\n+0800\n": "2026-12-23 05:00", "\n+0800\n": "2026-12-23 05:00", "Odd/Zone\n+0530\n": "2026-12-23 07:30"} {
		adb := &adbClient{runFn: func(context.Context, ...string) ([]byte, error) { return []byte(output), nil }}
		zone, err := adb.timeZone(context.Background())
		if err != nil {
			t.Fatalf("%q: %v", output, err)
		}
		location, err := singapore()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := parseChatTime("2026-12-23 05:00", zone, location); err != nil || got.Format("2006-01-02 15:04") != want {
			t.Errorf("%q: 05:00 became %v, %v; want %s", output, got, err, want)
		}
	}
	if _, err := parseChatTime("Yesterday", nil, nil); err == nil {
		t.Error("read a time out of a word")
	}
}

func TestMessagesRange(t *testing.T) {
	for _, bad := range [][2]string{{"", ""}, {"2026-02-30", ""}, {"2026-12", ""}, {"2026-12-16", "2026-12-15"}, {"2026-12-16", "soon"}} {
		if _, _, err := messagesRange(bad[0], bad[1]); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	options := DefaultOptions(MessagesMode)
	options.Date = "2026-12-16"
	if _, err := Prepare(options); err != nil {
		t.Fatal(err)
	}
	options.MonthFolders, options.Output = true, filepath.Join(t.TempDir(), "2025")
	if _, err := Prepare(options); err == nil {
		t.Error("accepted messages of 2026 in the 2025 folder")
	}
}

func TestParseAnnouncementPageText(t *testing.T) {
	view := func(text, bounds, children string) string {
		return fmt.Sprintf(`<node class="android.view.View" text="%s" bounds="%s">%s</node>`, text, bounds, children)
	}
	for name, test := range map[string]struct {
		nodes, want string
		gap         bool
	}{
		"words listed twice": {view("", "[30,500][1314,700]", view("Thank you!", "[30,500][300,550]", "")) + view("Thank you!", "[30,500][300,550]", "") + view("Bye", "[30,600][300,650]", ""), "Thank you!\nBye", false},
		"with line breaks":   {view("", "[30,500][1314,815]", view("Thank you!&#160;&#10;&#10;", "[30,500][1290,749]", view("Thank you!", "[30,506][1290,746]", "")+view("&#10;", "[30,758][30,809]", ""))) + view("Bye", "[30,815][300,865]", ""), "Thank you! \n\n\nBye", false},
		"words said twice":   {view("Bye", "[30,500][300,550]", "") + view("Bye", "[30,600][300,650]", ""), "Bye\nBye", false},
		"empty over words":   {view("Hello", "[30,400][300,450]", "") + view("", "[30,500][1314,560]", "") + view("&#10;", "[30,505][30,555]", ""), "Hello", false},
		"words missing":      {view("Hello", "[30,400][300,450]", "") + view("", "[30,500][1314,900]", "") + view("Bye", "[30,900][300,950]", ""), "Hello\nBye", true},
		"a break in a block": {view("Hello", "[30,400][300,450]", "") + view("", "[30,500][1314,740]", "") + view("&#10;", "[30,505][30,555]", "") + view("Bye", "[30,800][300,850]", ""), "Hello\nBye", true},
		"a link in a block":  {view("Hello", "[30,400][300,450]", "") + view("", "[30,500][1314,740]", "") + view("a@b.c", "[300,505][700,555]", ""), "Hello\na@b.c", true},
		"a link in a line":   {view("Hello", "[30,400][300,450]", "") + view("", "[30,500][1314,560]", "") + view("a@b.c", "[300,505][700,555]", ""), "Hello\na@b.c", true},
		"a line in parts":    {view("Write to ", "[30,400][1314,600]", "") + view("a@b.c", "[300,560][500,600]", "") + view(".", "[498,560][510,600]", ""), "Write to a@b.c.", false},
	} {
		page, err := parseAnnouncementPage([]byte(`<hierarchy><node class="android.webkit.WebView" text="Announcement" bounds="[0,301][1344,2920]">` + test.nodes + `</node></hierarchy>`))
		if err != nil {
			t.Fatal(err)
		}
		if page.text != test.want || page.gap != test.gap {
			t.Errorf("%s: %q, gap %v; want %q, gap %v", name, page.text, page.gap, test.want, test.gap)
		}
	}
}

func TestFillAnnouncementPage(t *testing.T) {
	block := func(n int) image.Rectangle { return image.Rect(30, n*100, 1314, n*100+90) }
	page := func(words ...string) announcementPage {
		var p announcementPage
		for i, w := range words {
			p.parts = append(p.parts, pagePart{w, block(i + 4)})
		}
		p.read()
		return p
	}
	first, second, third := page("one", "", "three", ""), page("", "two", "three", ""), page("one", "", "", "four")
	second.fill(first)
	if second.text != "one\ntwo\nthree" || !second.gap {
		t.Errorf("two openings: %q, gap %v", second.text, second.gap)
	}
	third.fill(second)
	if third.text != "one\ntwo\nthree\nfour" || third.gap {
		t.Errorf("three openings: %q, gap %v", third.text, third.gap)
	}
	full := page("one", "two", "three", "four")
	none, omitted, twice := announcementPage{}, page("one", "", "three", "four"), page("one", "", "three", "four")
	omitted.parts = slices.Delete(omitted.parts, 1, 2)
	twice.parts = slices.Insert(twice.parts, 1, twice.parts[1])
	for name, p := range map[string]announcementPage{"no text": none, "a part left out": omitted, "a block listed twice": twice} {
		p.fill(full)
		if p.text != full.text || p.gap {
			t.Errorf("%s: %q, gap %v", name, p.text, p.gap)
		}
	}
	// The other opening lists a part a little differently.
	other := page("one", "", "three", "four")
	other.parts[2] = pagePart{"three\n\n", other.parts[2].bounds.Inset(3)}
	other.fill(full)
	if other.text != "one\ntwo\nthree\n\nfour" || other.gap {
		t.Errorf("a part listed differently: %q, gap %v", other.text, other.gap)
	}
	// A picture that loads late moves the rest down.
	moved, earlier := page("", "one", "", "three", "four"), page("one", "two", "three", "")
	moved.parts = moved.parts[1:]
	moved.fill(earlier)
	if moved.text != "one\nthree\nfour" || !moved.gap {
		t.Errorf("a page that moved: %q, gap %v", moved.text, moved.gap)
	}
}

func TestMessagesNotesAnAttachmentThatDoesNotLoadAgain(t *testing.T) {
	messages := sampleChat()
	messages[12].kind = "both"
	chat, dir := newFakeChat(t, messages), t.TempDir()
	// The first opening of that page has a gap, and later ones no attachment.
	chat.gaps, chat.bareFrom = 100, 3
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
		t.Fatal(err)
	}
	if note := readText(t, filepath.Join(dir, "2026-12-17_013001_001.not-saved.txt")); !strings.Contains(note, "did not load again") {
		t.Errorf("note: %s", note)
	}
}

func TestMessagesReopensAnEmptyPage(t *testing.T) {
	messages := sampleChat()
	messages[12].kind = "web"
	chat, dir := newFakeChat(t, messages), t.TempDir()
	// The newsletter's page has no text, so this is all for the page after it.
	chat.blank = 12
	if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
		t.Fatal(err)
	}
	if text := readText(t, filepath.Join(dir, "2026-12-17_messages.txt")); !strings.Contains(text, "Dear Parents") {
		t.Errorf("the text is missing:\n%s", text)
	}
}

func TestMessagesKeepsTheTextOfAnEarlierOpening(t *testing.T) {
	for _, kind := range []string{"both", "web"} {
		messages := sampleChat()
		messages[12].kind = kind
		chat, dir := newFakeChat(t, messages), t.TempDir()
		// The first opening of that page has a gap, and later ones no text at all.
		chat.gaps, chat.blankFrom = 100, 3
		if _, err := runFakeChat(t, chat, saveLayout{root: dir}, "2026-12-17", "2026-12-17", 100); err != nil {
			t.Fatal(err)
		}
		text := readText(t, filepath.Join(dir, "2026-12-17_messages.txt"))
		if !strings.Contains(text, "Dear Parents") || !strings.Contains(text, "could not be read") {
			t.Errorf("%s:\n%s", kind, text)
		}
	}
}

func TestCleanFileName(t *testing.T) {
	for name, want := range map[string]string{
		`Unit 2A Update of Contagious Disease- 20112026.pdf`: "Unit 2A Update of Contagious Disease- 20112026",
		`a/b\c: "d"?.PDF`: "a b c d", "...": "document", ".pdf": "pdf", strings.Repeat("字", 100): strings.Repeat("字", 80),
	} {
		if got := cleanFileName(name, ".pdf"); got != want {
			t.Errorf("%q became %q, want %q", name, got, want)
		}
	}
}

func TestMessageFilesAreListedAndFiled(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "2026")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeEmptyFiles(t, dir, sampleChatFiles...)
	writeEmptyFiles(t, dir, "2026-12-18_130001_001.not-saved.txt", "2026-12-18_messages-partial.txt", "notes.txt")
	for range 2 {
		stock, err := TakeStock(dir, MessagesMode)
		if err != nil {
			t.Fatal(err)
		}
		if len(stock.Activity) != 3 || stock.Other != 1 || len(stock.Misplaced) != 0 {
			t.Fatalf("stock = %+v", stock)
		}
		for i, want := range []struct{ photos, documents, noted int }{{3, 0, 0}, {0, 3, 0}, {0, 2, 1}} {
			day := stock.Activity[i]
			if day.Photos != want.photos || len(day.Documents) != want.documents || len(day.NotSaved) != want.noted || day.Text == "" || (day.Partial != "") != (i == 2) {
				t.Errorf("day %+v, want %+v", day, want)
			}
		}
		if _, err := MoveIntoMonthFolders(dir); err != nil {
			t.Fatal(err)
		}
	}
	checkNames(t, filepath.Join(dir, "12"), append([]string{"2026-12-18_130001_001.not-saved.txt", "2026-12-18_messages-partial.txt"}, sampleChatFiles...))
}
