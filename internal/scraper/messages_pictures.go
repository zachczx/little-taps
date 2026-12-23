package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A messages run also saves each day as pictures of the chat as the app shows it,
// which a photo library can hold where it cannot hold the text file. Each message
// is cut out of a screenshot once it was dealt with, and the pieces are put under
// each other into pages of about a screen, cut between messages. Like the text
// file, the pictures of a day are written once all of it was read.

const (
	// chatPictureHeight is how high a page may get before the next message goes
	// on a new one.
	chatPictureHeight = 2400
	// chatPicturePart is the last part of a page's filename, before its number.
	chatPicturePart = "messages-"
	// chatThumbLooks is how often a thumbnail that has not loaded is looked at.
	chatThumbLooks = 4
	// chatSeam is how many rows of pixels place the rest of a message that is
	// taller than the screen.
	chatSeam = 160
)

// chatPictureName names page number of a day, from 1, whose first message was
// sent at start: YYYY-MM-DD_HHMMSS_messages-NN.jpg. The pages of one minute are a
// second apart, so a photo library keeps them in order. The name has that time.
func chatPictureName(start time.Time, number int) (string, time.Time) {
	stamp := start.Add(time.Duration(min(number-1, 59)) * time.Second)
	return fmt.Sprintf("%s_%s%02d.jpg", stamp.Format("2006-01-02_150405"), chatPicturePart, number), stamp
}

// parseChatPictureName reads the date of a picture of a day's messages.
func parseChatPictureName(name string) (string, bool) {
	ext := filepath.Ext(name)
	parts := strings.Split(strings.TrimSuffix(name, ext), "_")
	if !strings.EqualFold(ext, ".jpg") || len(parts) != 3 || !validDate(parts[0]) || len(parts[1]) != 6 || !allDigits(parts[1]) {
		return "", false
	}
	number, found := strings.CutPrefix(parts[2], chatPicturePart)
	return parts[0], found && allDigits(number)
}

// chatPiece is a part of the chat cut out of a screenshot.
type chatPiece struct {
	image  *image.RGBA
	height int
}

// chatPage is a finished page of a day, not yet in its place.
type chatPage struct {
	file  string
	start time.Time
}

// chatPictures puts the pages of one day together.
type chatPictures struct {
	folder string
	pages  []chatPage
	// page and message are the pieces of the page and of the message being put
	// together. A message goes on the page once all of it is here.
	page, message           []chatPiece
	pageStart, messageStart time.Time
	// failed is why the day's pictures could not be made.
	failed error
}

func pieceHeight(pieces []chatPiece) int {
	height := 0
	for _, piece := range pieces {
		height += piece.height
	}
	return height
}

// add adds a piece of the chat. start is when its message was sent, or zero for
// more of the message before.
func (p *chatPictures) add(piece chatPiece, start time.Time) error {
	if !start.IsZero() {
		if err := p.settle(); err != nil {
			return err
		}
		p.messageStart = start
	}
	p.message = append(p.message, piece)
	return nil
}

// settle moves the message onto the page, or onto a new one if there is no room.
func (p *chatPictures) settle() error {
	if len(p.message) == 0 {
		return nil
	}
	if len(p.page) > 0 && pieceHeight(p.page)+pieceHeight(p.message) > chatPictureHeight {
		if err := p.turn(); err != nil {
			return err
		}
	}
	if len(p.page) == 0 {
		p.pageStart = p.messageStart
	}
	p.page = append(p.page, p.message...)
	p.message = nil
	return nil
}

// turn writes the page out, as several if one message made it higher than a page.
func (p *chatPictures) turn() error {
	if len(p.page) == 0 {
		return nil
	}
	height := pieceHeight(p.page)
	whole := image.NewRGBA(image.Rect(0, 0, p.page[0].image.Bounds().Dx(), height))
	y := 0
	for _, piece := range p.page {
		draw.Draw(whole, image.Rect(0, y, whole.Bounds().Dx(), y+piece.height), piece.image, piece.image.Bounds().Min, draw.Src)
		y += piece.height
	}
	p.page = nil
	if err := os.MkdirAll(p.folder, 0o700); err != nil {
		return err
	}
	// Even parts, so the last one is not a line or two.
	parts := (height + chatPictureHeight - 1) / chatPictureHeight
	for i := range parts {
		file, err := stageShot(p.folder, whole, image.Rect(0, height*i/parts, whole.Bounds().Dx(), height*(i+1)/parts))
		if err != nil {
			return err
		}
		p.pages = append(p.pages, chatPage{file: file, start: p.pageStart})
	}
	return nil
}

// discard removes the pages that were not put in their place.
func (p *chatPictures) discard() {
	for _, page := range p.pages {
		os.Remove(page.file)
	}
	p.pages, p.page, p.message = nil, nil, nil
}

// picture cuts what there is to see of the last message dealt with out of the
// screen, below what was cut out of it before. start is when the message was sent,
// and zero for more of one that did not fit on the screen. Pictures that fail cost
// the day its pictures only, so an error means that the run was cancelled.
func (r *messagesRun) picture(ctx context.Context, start time.Time) error {
	if !r.pictures || r.day == nil || r.day.pictures.failed != nil {
		return nil
	}
	err := r.cutPiece(ctx, start)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		r.day.pictures.failed = err
	}
	return nil
}

func (r *messagesRun) cutPiece(ctx context.Context, start time.Time) error {
	list := r.screen.list
	from, to := max(r.drawn-r.offset, list.Min.Y), min(r.handledEnd-r.offset, list.Max.Y)
	if r.seam == nil && from >= to {
		return nil
	}
	if err := r.loadedShot(ctx, from, to); err != nil {
		return err
	}
	if r.seam != nil {
		// The rest of a message taller than the screen: its place is not known, so
		// it goes on from where the piece before shows.
		end, found := seamEnd(r.seam, r.shot, list)
		if !found {
			return errors.New("lost the place in a message taller than the screen")
		}
		from, r.seam = end, nil
		if from >= to {
			r.drawn = max(r.drawn, to+r.offset)
			return nil
		}
	}
	area := image.Rect(list.Min.X, from, list.Max.X, to).Intersect(r.shot.Bounds())
	if area.Empty() {
		return errors.New("the chat is not in the screenshot")
	}
	r.drawn, r.tail = to+r.offset, cutOut(r.shot, image.Rect(area.Min.X, list.Min.Y, area.Max.X, area.Max.Y))
	return r.day.pictures.add(chatPiece{image: cutOut(r.shot, area), height: area.Dy()}, start)
}

// inside reports whether the screen shows the middle of a message only.
func (r *messagesRun) inside() bool {
	return len(r.screen.messages) == 1 && !r.screen.messages[0].hasHead && r.screen.messages[0].bounds.Max.Y >= r.screen.list.Max.Y
}

func cutOut(shot image.Image, area image.Rectangle) *image.RGBA {
	piece := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(piece, piece.Bounds(), shot, area.Min, draw.Src)
	return piece
}

// loadedShot takes a screenshot of the chat, unless there is one of the screen as
// it is. A thumbnail between two heights that has not loaded yet is waited for.
func (r *messagesRun) loadedShot(ctx context.Context, from, to int) error {
	for look := 1; ; look++ {
		if r.shot == nil {
			shot, err := r.screenshot(ctx)
			if err != nil {
				return err
			}
			r.shot = shot
		}
		blank := false
		for _, m := range r.screen.messages {
			for _, thumb := range m.media {
				blank = blank || thumb.Min.Y < to && thumb.Max.Y > from && plainArea(r.shot, thumb)
			}
		}
		if !blank || look == chatThumbLooks {
			return nil
		}
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return err
		}
		r.shot = nil
	}
}

// plainArea reports whether an area is of one colour.
func plainArea(shot image.Image, area image.Rectangle) bool {
	var first color.Color
	for y := area.Min.Y + 8; y < area.Max.Y; y += 24 {
		for x := area.Min.X + 8; x < area.Max.X; x += 24 {
			c := shot.At(x, y)
			if first == nil {
				first = c
			}
			if c != first {
				return false
			}
		}
	}
	return true
}

// seamEnd finds the last rows of what was on the screen in a screenshot, and
// returns where they end.
func seamEnd(tail *image.RGBA, shot image.Image, list image.Rectangle) (end int, found bool) {
	seam := tail.Bounds()
	seam.Min.Y = max(seam.Min.Y, seam.Max.Y-chatSeam)
	// The space between two paragraphs could be any other.
	for plainRows(tail, seam) {
		if seam.Min.Y == tail.Bounds().Min.Y {
			return 0, false
		}
		seam.Min.Y = max(tail.Bounds().Min.Y, seam.Min.Y-chatSeam)
	}
	same := func(top int) bool {
		for y := range seam.Dy() {
			for x := 0; x < seam.Dx(); x += 3 {
				r, g, b, _ := shot.At(list.Min.X+x, top+y).RGBA()
				c := tail.RGBAAt(seam.Min.X+x, seam.Min.Y+y)
				if uint8(r>>8) != c.R || uint8(g>>8) != c.G || uint8(b>>8) != c.B {
					return false
				}
			}
		}
		return true
	}
	for top := list.Min.Y; top+seam.Dy() <= list.Max.Y; top++ {
		if same(top) {
			return top + seam.Dy(), true
		}
	}
	return 0, false
}

// plainRows reports whether every row of an area looks like its first, as between
// two lines of text.
func plainRows(piece *image.RGBA, area image.Rectangle) bool {
	row := func(y int) []byte {
		return piece.Pix[piece.PixOffset(area.Min.X, y):piece.PixOffset(area.Max.X, y)]
	}
	for y := area.Min.Y + 1; y < area.Max.Y; y++ {
		if !bytes.Equal(row(y), row(area.Min.Y)) {
			return false
		}
	}
	return true
}

// savePictures puts the pages of a day read to its end in their place, instead of
// those an earlier run saved. Pages that are the same stay as they are, and so do
// all of them if the day's text is, so a photo library does not get them again.
func (r *messagesRun) savePictures(day *chatDay, changed bool) {
	defer day.pictures.discard()
	if !r.pictures {
		return
	}
	saved, err := r.placePictures(day, changed)
	if err != nil {
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not save the pictures of the messages of %s: %v; the text file has them", day.date, err), Current: day.date, Saved: r.saved})
		return
	}
	if saved > 0 {
		r.monitor.Progress()
		r.adb.emit(Event{Kind: "progress", Message: fmt.Sprintf("Saved %d picture(s) of the messages of %s", saved, day.date), Current: day.date, Saved: r.saved})
	}
}

func (r *messagesRun) placePictures(day *chatDay, changed bool) (saved int, err error) {
	p := &day.pictures
	if p.failed != nil {
		return 0, p.failed
	}
	var old []string
	for _, dir := range r.layout.lookIn(day.stamp) {
		files, err := filesIn(dir)
		if err != nil {
			return 0, err
		}
		for _, file := range files {
			if date, ok := parseChatPictureName(filepath.Base(file)); ok && date == day.date {
				old = append(old, file)
			}
		}
	}
	if len(old) > 0 && !changed {
		return 0, nil
	}
	if err := errors.Join(p.settle(), p.turn()); err != nil {
		return 0, err
	}
	dir := r.layout.dir(day.stamp)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	placed := map[string]bool{}
	for i, page := range p.pages {
		name, stamp := chatPictureName(page.start, i+1)
		file := filepath.Join(dir, name)
		if _, err := stampPhoto(page.file, stamp); err != nil {
			return saved, err
		}
		placed[file] = true
		if same, err := sameFile(page.file, file); err != nil {
			return saved, err
		} else if same {
			continue
		}
		if err := replaceFile(page.file, file); err != nil {
			return saved, err
		}
		saved++
	}
	for _, file := range old {
		if placed[file] {
			continue
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return saved, err
		}
	}
	return saved, nil
}

// sameFile reports whether two files hold the same. The second may not exist.
func sameFile(a, b string) (bool, error) {
	second, err := os.ReadFile(b)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	first, err := os.ReadFile(a)
	return bytes.Equal(first, second), err
}
