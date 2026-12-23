package scraper

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// paintedBand is how high a band of a painted message is.
const paintedBand = 16

// paintedRow is how light row y of message i is: one of four levels, far enough
// apart to tell in a JPEG. No run of bands comes twice, as the seams go by them.
func paintedRow(i, y int) uint8 {
	n := uint32(i*7919+y/paintedBand+1) * 2654435761
	n = (n ^ n>>15) * 2246822519
	n = (n ^ n>>13) * 3266489917
	return uint8(85 * ((n ^ n>>16) & 3))
}

func (f *fakeChat) paintedShot() image.Image {
	shot := image.NewGray(image.Rect(0, 0, 1344, 2992))
	f.each(func(i, top, _ int) {
		for y := max(top, fakeChatTop); y < min(top+f.messages[i].height(f.label(i)), fakeChatBottom); y++ {
			row := shot.Pix[shot.PixOffset(0, y):shot.PixOffset(0, y+1)]
			for x := range row {
				row[x] = paintedRow(i, y-top)
			}
		}
	})
	return shot
}

// chatPagesIn lists the pictures of days in a folder, in the order of the pages.
func chatPagesIn(t *testing.T, dir string) []string {
	t.Helper()
	var pages []string
	for _, name := range visibleNames(t, dir) {
		if _, ok := parseChatPictureName(name); ok {
			pages = append(pages, name)
		}
	}
	slices.Sort(pages)
	return pages
}

// checkPictures checks that the pages in dir show every row of the messages from
// first up to end once, in order.
func checkPictures(t *testing.T, dir string, chat *fakeChat, first, end int) {
	t.Helper()
	var got []uint8
	for _, name := range chatPagesIn(t, dir) {
		page, err := decodeImage(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if height := page.Bounds().Dy(); height > chatPictureHeight {
			t.Errorf("%s is %d high", name, height)
		}
		for y := page.Bounds().Min.Y; y < page.Bounds().Max.Y; y++ {
			got = append(got, color.GrayModel.Convert(page.At(700, y)).(color.Gray).Y)
		}
	}
	at := 0
	for i := first; i < end; i++ {
		height := chat.messages[i].height(chat.messages[i].label)
		for y := paintedBand / 2; y < height; y += paintedBand {
			if at+y >= len(got) {
				t.Errorf("the pictures end in message %d: %d rows", i, len(got))
				return
			}
			if want := int(paintedRow(i, y)); absolute(int(got[at+y])-want) > 30 {
				t.Errorf("row %d of message %d, at %d, is %d, not %d", y, i, at+y, got[at+y], want)
				return
			}
		}
		at += height
	}
	if at != len(got) {
		t.Errorf("the pictures have %d rows for %d", len(got), at)
	}
}

func TestMessagesSavesPicturesOfDays(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-14 01:00", sender: "Teacher Ann", role: teacher, text: "Before"},
		{label: "2026-12-16 01:00", sender: "Teacher Ann", role: teacher, text: "Good morning"},
		{sender: "Mum", text: "A long story", tall: 6000},
		{label: "2026-12-16 10:59", sender: "Teacher Ann", role: teacher, text: "Look", photos: 2},
		{sender: "Mum", text: "Lovely", tall: 700},
		// The next day in Singapore.
		{label: "2026-12-16 17:30", sender: "Teacher Ann", role: teacher, text: "Good night"},
	}
	chat, dir := newFakeChat(t, messages), t.TempDir()
	chat.painted = true
	events, err := runFakeChatWith(t, chat, saveLayout{root: dir, months: true}, "2026-12-15", "", 100, true)
	if err != nil {
		t.Fatal(err)
	}
	checkPictures(t, filepath.Join(dir, "12"), chat, 1, len(messages))
	pages := chatPagesIn(t, filepath.Join(dir, "12"))
	if first, last := pages[0], pages[len(pages)-1]; first != "2026-12-16_090000_messages-01.jpg" || last != "2026-12-17_013000_messages-01.jpg" {
		t.Errorf("pages are %v", pages)
	}
	// The dates are in the names, so they can be written again.
	for _, name := range pages {
		file := filepath.Join(dir, "12", name)
		stamp, ok, err := retimeTarget(name)
		if err != nil || !ok {
			t.Fatalf("%s cannot be dated: %v", name, err)
		}
		if info, err := os.Stat(file); err != nil || !info.ModTime().Equal(stamp) {
			t.Errorf("%s is dated %v, not %v: %v", name, info.ModTime(), stamp, err)
		}
		if date, ok := scraperFileDate(name); !ok || date != name[:10] {
			t.Errorf("%s is not known by its date", name)
		}
	}
	if !slices.ContainsFunc(events, func(e Event) bool {
		return e.Message == "Saved 1 picture(s) of the messages of 2026-12-17" && e.Current == "2026-12-17"
	}) {
		t.Error("the run does not say that it saved pictures")
	}
	if done := events[len(events)-1]; done.Saved != 2 {
		t.Errorf("pictures count as files: %+v", done)
	}
	stock, err := TakeStock(dir, MessagesMode)
	if err != nil {
		t.Fatal(err)
	}
	if len(stock.Activity) != 2 || len(stock.Activity[0].Posts) != len(pages)-1 || len(stock.Activity[1].Posts) != 1 || stock.Activity[0].Photos != 2 || stock.Other != 0 {
		t.Errorf("stock = %+v, other %d", stock.Activity, stock.Other)
	}
}

// Pictures a photo library may have already are not written again.
func TestMessagesLeavesPicturesOfADayThatIsTheSame(t *testing.T) {
	messages := []fakeMessage{
		{label: "2026-12-14 01:00", sender: "Teacher Ann", role: teacher, text: "Before"},
		{label: "2026-12-16 01:00", sender: "Teacher Ann", role: teacher, text: "First", tall: 1500},
		{sender: "Mum", text: "Second", tall: 1500},
	}
	dir := t.TempDir()
	run := func(messages []fakeMessage) []Event {
		chat := newFakeChat(t, messages)
		chat.painted = true
		events, err := runFakeChatWith(t, chat, saveLayout{root: dir}, "2026-12-15", "", 100, true)
		if err != nil {
			t.Fatal(err)
		}
		checkPictures(t, dir, chat, 1, len(messages))
		return events
	}
	said := func(events []Event, message string) bool {
		return slices.ContainsFunc(events, func(e Event) bool { return strings.Contains(e.Message, message) })
	}
	run(messages)
	first := chatPagesIn(t, dir)
	if len(first) != 2 {
		t.Fatalf("pages are %v", first)
	}
	// Marks a file without changing the date it was written with.
	mark := func(name string) {
		if err := os.Chtimes(filepath.Join(dir, name), time.Now(), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	marked := func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && info.ModTime().Unix() == 1
	}
	mark(first[0])
	mark(first[1])
	if events := run(messages); said(events, "picture(s)") || !marked(first[0]) || !marked(first[1]) {
		t.Error("a day that is the same got new pictures")
	}
	if events := run(append(messages, fakeMessage{sender: "Mum", text: "Third"})); !said(events, "Saved 1 picture(s)") || !marked(first[0]) || marked(first[1]) {
		t.Error("a message more should change the last page only")
	}
	// A page that is no longer needed goes.
	stale, _ := chatPictureName(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC), 9)
	if err := os.WriteFile(filepath.Join(dir, stale), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(append(messages, fakeMessage{sender: "Mum", text: "Fourth"}))
	if slices.Contains(chatPagesIn(t, dir), stale) {
		t.Error("an old page is still there")
	}
}

// Screenshots that fail cost a day its pictures and nothing else.
func TestMessagesGoesOnWithoutPictures(t *testing.T) {
	chat, dir := newFakeChat(t, []fakeMessage{
		{label: "2026-12-14 01:00", sender: "Teacher Ann", role: teacher, text: "Before"},
		{label: "2026-12-16 01:00", sender: "Teacher Ann", role: teacher, text: "First"},
		{sender: "Mum", text: "Second"},
	}), t.TempDir()
	chat.noShots = 1000
	events, err := runFakeChatWith(t, chat, saveLayout{root: dir}, "2026-12-15", "", 100, true)
	if err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir, []string{"2026-12-16_messages.txt"})
	if !slices.ContainsFunc(events, func(e Event) bool {
		return e.Kind == "warning" && strings.HasPrefix(e.Message, "Could not save the pictures of the messages of 2026-12-16: ")
	}) {
		t.Errorf("the run does not say so: %+v", events)
	}
}

func TestChatPictureNames(t *testing.T) {
	start := time.Date(2026, 12, 16, 9, 5, 0, 0, time.UTC)
	for number, want := range map[int]string{1: "2026-12-16_090500_messages-01.jpg", 12: "2026-12-16_090511_messages-12.jpg", 75: "2026-12-16_090559_messages-75.jpg"} {
		if got, _ := chatPictureName(start, number); got != want {
			t.Errorf("page %d is %s, not %s", number, got, want)
		}
	}
	for _, name := range []string{"2026-12-16_messages.txt", "2026-12-16_090500_001.jpg", "2026-12-16_090500_post.jpg", "2026-12-16_090500_messages-.jpg", "2026-12-16_090500_000_messages-01.jpg", "2026-13-16_090500_messages-01.jpg"} {
		if date, ok := parseChatPictureName(name); ok {
			t.Errorf("%s was taken for a picture of %s", name, date)
		}
	}
}

func TestSeamEnd(t *testing.T) {
	list := image.Rect(0, 100, 300, 1100)
	shot := image.NewRGBA(image.Rect(0, 0, 300, 1200))
	for y := range 1200 {
		shade := paintedRow(3, y)
		draw.Draw(shot, image.Rect(0, y, 300, y+1), image.NewUniform(color.Gray{Y: shade}), image.Point{}, draw.Src)
	}
	piece := image.NewRGBA(image.Rect(0, 0, 300, 400))
	draw.Draw(piece, piece.Bounds(), shot, image.Pt(0, 200), draw.Src)
	if got, ok := seamEnd(piece, shot, list); !ok || got != 600 {
		t.Errorf("the piece ends at %d, not 600", got)
	}
	for name, other := range map[string]color.Color{"plain": color.White, "elsewhere": color.RGBA{R: 200, A: 255}} {
		draw.Draw(piece, image.Rect(0, 0, 300, 400), image.NewUniform(other), image.Point{}, draw.Src)
		if name == "elsewhere" {
			draw.Draw(piece, image.Rect(0, 390, 300, 400), image.NewUniform(color.Black), image.Point{}, draw.Src)
		}
		if got, ok := seamEnd(piece, shot, list); ok {
			t.Errorf("%s: ends at %d", name, got)
		}
	}
}
