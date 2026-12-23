package scraper

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The app's chat with the school is a list of rows, one message each, oldest at
// the top. Unlike the feed's dates, everything about a message is in the UI
// dump. The sender's name is above the message; a time is drawn above the first
// message of a group only, in the device's time zone, and school staff carry
// their role beside their name.

const (
	chatListID         = feedPrefix + "lv_comm_book"
	chatRowID          = feedPrefix + "rl_msg_rooter"
	chatTimeID         = feedPrefix + "tv_send_time"
	chatSenderID       = feedPrefix + "tv_user_name"
	chatRoleID         = feedPrefix + "tv_relation"
	chatContentID      = feedPrefix + "rl_content"
	chatTextID         = feedPrefix + "tv_msg"
	chatReplyID        = feedPrefix + "tv_reply"
	chatPhotoID        = feedPrefix + "ff_bg"
	chatCaptionID      = feedPrefix + "tv_comments"
	chatVideoID        = feedPrefix + "iv_attachment"
	chatVideoCaptionID = feedPrefix + "tv_video_comments"
	chatFileID         = feedPrefix + "rl_file"
	chatFileNameID     = feedPrefix + "tv_file_name"
	// chatFileStatusID is on a file sent in the chat until it was opened once,
	// and not on an announcement, which looks the same otherwise.
	chatFileStatusID = feedPrefix + "tv_file_status"
)

// chatMessage is one row of the chat as the UI dump shows it. Bounds are cut to
// the visible part of the list.
type chatMessage struct {
	// look stands for the pixels of thumbnails without a caption, if known.
	look   string
	bounds image.Rectangle
	// head is the sender's name. A row whose top is scrolled off has none.
	head         image.Rectangle
	hasHead      bool
	label        string // the time above the message, if it starts a group
	sender, role string
	reply, text  string
	// media holds the thumbnails of the message's photos or its video.
	media []image.Rectangle
	video bool
	// file is a document sent in the chat, or an announcement.
	file         image.Rectangle
	hasFile      bool
	fileName     string
	announcement bool
	// unknown says the row has content of a kind not known here.
	unknown bool
}

// staff reports whether the school sent the message.
func (m chatMessage) staff() bool { return m.role != "" }

// words is what the message says, to tell it from others.
func (m chatMessage) words() string { return m.text + "\x1f" + m.fileName }

// tell is what tells a message from others: its words or, for photos without a
// caption, how they look. It is empty if neither is on screen.
func (m chatMessage) tell() string {
	if m.text == "" && m.fileName == "" {
		return m.look
	}
	return m.words()
}

// chatScreen is the chat as one UI dump shows it.
type chatScreen struct {
	chat     bool
	list     image.Rectangle
	messages []chatMessage
}

// signature changes whenever a scroll moved the chat.
func (s chatScreen) signature() string {
	var b strings.Builder
	for _, m := range s.messages {
		fmt.Fprintf(&b, "%v|%s|%s|%s;", m.bounds, m.label, m.sender, m.tell())
	}
	return b.String()
}

func parseChatScreen(data []byte) (chatScreen, error) {
	var root uiHierarchy
	if err := xml.Unmarshal(data, &root); err != nil {
		return chatScreen{}, fmt.Errorf("parse Android UI XML: %w", err)
	}
	var screen chatScreen
	var visit func([]uiNode) error
	visit = func(nodes []uiNode) error {
		for _, node := range nodes {
			if node.ResourceID != chatListID {
				if err := visit(node.Children); err != nil {
					return err
				}
				continue
			}
			list, ok := parseBounds(node.Bounds)
			if !ok {
				return fmt.Errorf("the chat has no bounds: %q", node.Bounds)
			}
			screen.chat, screen.list = true, list
			for _, child := range node.Children {
				if message, ok := parseChatMessage(child); ok {
					screen.messages = append(screen.messages, message)
				}
			}
		}
		return nil
	}
	return screen, visit(root.Nodes)
}

// fileNamePattern matches the name of a file. An announcement has a title.
var fileNamePattern = regexp.MustCompile(`(?i)\.(pdf|docx?|xlsx?|pptx?|csv|txt|rtf|zip|jpe?g|png|gif|heic|mp4|mov|mp3|m4a)$`)

func parseChatMessage(row uiNode) (chatMessage, bool) {
	var m chatMessage
	var ok bool
	if m.bounds, ok = parseBounds(row.Bounds); !ok || row.ResourceID != chatRowID {
		return m, false
	}
	captions, content, status := []string{}, false, false
	var visit func(uiNode)
	visit = func(n uiNode) {
		bounds, visible := parseBounds(n.Bounds)
		switch n.ResourceID {
		case chatTimeID:
			m.label = strings.TrimSpace(n.Text)
		case chatSenderID:
			m.sender, m.head, m.hasHead = strings.TrimSpace(n.Text), bounds, visible
		case chatRoleID:
			m.role = strings.TrimSpace(n.Text)
		case chatReplyID:
			m.reply = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n.Text), "|"))
		case chatTextID:
			m.text = strings.TrimSpace(n.Text)
		case chatCaptionID, chatVideoCaptionID:
			if caption := strings.TrimSpace(n.Text); caption != "" {
				captions = append(captions, caption)
			}
		case chatPhotoID, chatVideoID:
			if visible {
				m.media = append(m.media, bounds)
			}
			m.video = m.video || n.ResourceID == chatVideoID
		case chatFileID:
			m.file, m.hasFile = bounds, visible
		case chatFileNameID:
			m.fileName = strings.TrimSpace(n.Text)
		case chatFileStatusID:
			status = true
		case chatContentID:
			content = len(n.Children) > 0
		}
		for _, child := range n.Children {
			visit(child)
		}
	}
	visit(row)
	if m.text == "" {
		m.text = strings.Join(captions, "\n")
	}
	m.announcement = m.hasFile && !status && !fileNamePattern.MatchString(m.fileName)
	m.unknown = content && m.text == "" && len(m.media) == 0 && !m.hasFile
	return m, true
}

// chatOverlap finds how far the chat moved up between two screens, from the
// rows on both. A row is placed by the top of its sender's name and by its
// bottom edge, where those are not cut off. One cut off before its words has
// nothing to tell it by, and places nothing.
//
// Messages can be the same, so a distance has to fit every row it puts on both
// screens. Of several that do, the one nearest to want is taken, as a slow swipe
// moves the chat as far as the finger, unless the chat has reached its end: it
// then moved less, and the distance most rows agree on is taken.
//
// sure says that the rows leave no doubt about it: one has the same time above
// it on both screens, is a photo that looks the same or is too long to be one of
// two that are the same, or three different ones agree.
func chatOverlap(before, after chatScreen, want int) (distance int, sure, found bool) {
	votes := map[int]int{}
	rows := map[int]map[string]bool{}
	plain := map[int]bool{}
	vote := func(moved int, a, b chatMessage) {
		votes[moved]++
		if rows[moved] == nil {
			rows[moved] = map[string]bool{}
		}
		if a.tell() != "" && a.tell() == b.tell() {
			rows[moved][a.tell()] = true
		}
		if a.label != "" && a.label == b.label || a.look != "" && a.look == b.look || a.tell() == b.tell() && len(a.tell()) > 60 {
			plain[moved] = true
		}
	}
	for _, a := range before.messages {
		for _, b := range after.messages {
			if a.placed(before) && b.placed(after) && sameMessage(a, b, before, after) && (a.tell() != "" && a.tell() == b.tell() ||
				a.label != "" && a.label == b.label || a.bounds.Max.Y < before.list.Max.Y && b.bounds.Max.Y < after.list.Max.Y) {
				vote(a.head.Min.Y-b.head.Min.Y, a, b)
			}
			if a.tell() != "" && a.tell() == b.tell() && a.bounds.Max.Y < before.list.Max.Y && b.bounds.Max.Y < after.list.Max.Y {
				vote(a.bounds.Max.Y-b.bounds.Max.Y, a, b)
			}
		}
	}
	ended := len(after.messages) > 0 && after.messages[len(after.messages)-1].bounds.Max.Y < after.list.Max.Y
	for moved, count := range votes {
		if !fitsBoth(before, after, moved) || !fitsBoth(after, before, -moved) {
			continue
		}
		nearer := absolute(moved-want) < absolute(distance-want)
		if !found || ended && count > votes[distance] || nearer && (!ended || count == votes[distance]) {
			distance, found = moved, true
		}
	}
	return distance, plain[distance] || len(rows[distance]) >= 3, found
}

// place is where a message is in the chat: the bottom of its sender's name, as
// the top of one half off the screen is not where the name starts.
func (m chatMessage) place(offset int) int { return m.head.Max.Y + offset }

// addLooks sets how the photos without a caption look, from a screenshot. One
// that is partly off the screen, or of a single colour as before it has loaded,
// stays unknown.
func (s chatScreen) addLooks(shot image.Image) {
	for i, m := range s.messages {
		if !m.wordless(s) {
			continue
		}
		var look strings.Builder
		for _, thumb := range m.media {
			plain, first := true, color.Color(nil)
			for y := thumb.Min.Y + 8; y < thumb.Max.Y; y += 24 {
				for x := thumb.Min.X + 8; x < thumb.Max.X; x += 24 {
					c := shot.At(x, y)
					r, g, b, _ := c.RGBA()
					fmt.Fprintf(&look, "%02x%02x%02x", r>>8, g>>8, b>>8)
					if first == nil {
						first = c
					}
					plain = plain && c == first
				}
			}
			if plain {
				look.Reset()
				break
			}
		}
		if look.Len() > 0 {
			sum := sha256.Sum256([]byte(look.String()))
			s.messages[i].look = hex.EncodeToString(sum[:8])
		}
	}
}

// wordless reports whether a message is photos without a caption, all of them on
// screen.
func (m chatMessage) wordless(s chatScreen) bool {
	if m.text != "" || len(m.media) == 0 || m.bounds.Max.Y >= s.list.Max.Y {
		return false
	}
	return !slices.ContainsFunc(m.media, func(thumb image.Rectangle) bool { return thumb.Min.Y <= s.list.Min.Y })
}

// placed reports whether a message's sender shows in full, so its place is known.
func (m chatMessage) placed(s chatScreen) bool {
	return m.hasHead && m.head.Min.Y > s.list.Min.Y && m.head.Max.Y < s.list.Max.Y
}

// fitsBoth reports whether every row that a move of moved puts on both screens
// is the same message on each.
func fitsBoth(before, after chatScreen, moved int) bool {
	for _, b := range after.messages {
		if at := b.head.Add(image.Pt(0, moved)); !b.placed(after) || at.Min.Y <= before.list.Min.Y || at.Max.Y >= before.list.Max.Y {
			continue
		}
		found := false
		for _, a := range before.messages {
			found = found || a.placed(before) && a.head.Min.Y == b.head.Min.Y+moved && sameMessage(a, b, before, after)
		}
		if !found {
			return false
		}
	}
	return true
}

// sameMessage compares two rows. What is off the screen is not in the dump, so
// a part that a row cut off at that edge does not have is taken as the same.
func sameMessage(a, b chatMessage, before, after chatScreen) bool {
	topCut := a.bounds.Min.Y <= before.list.Min.Y || b.bounds.Min.Y <= after.list.Min.Y
	bottomCut := a.bounds.Max.Y >= before.list.Max.Y || b.bounds.Max.Y >= after.list.Max.Y
	if a.sender != b.sender || a.label != b.label && !topCut {
		return false
	}
	if bottomCut {
		return sameUnlessEmpty(a.text, b.text) && sameUnlessEmpty(a.fileName, b.fileName)
	}
	return a.words() == b.words() && sameUnlessEmpty(a.look, b.look) && len(a.media) == len(b.media) && a.video == b.video && a.bounds.Max.Y-a.head.Min.Y == b.bounds.Max.Y-b.head.Min.Y
}

func sameUnlessEmpty(a, b string) bool { return a == b || a == "" || b == "" }

func absolute(n int) int { return max(n, -n) }

// parseChatTime reads the time above a group of messages, which the app gives
// in the device's time zone, and returns it in Singapore time.
func parseChatTime(label string, device, singapore *time.Location) (time.Time, error) {
	sent, err := time.ParseInLocation("2006-01-02 15:04", label, device)
	if err != nil {
		return time.Time{}, fmt.Errorf("a time in the chat reads %q, not a date and time", label)
	}
	return sent.In(singapore), nil
}

const (
	pageWebClass     = "android.webkit.WebView"
	pageBlockClass   = "android.view.View"
	pageBarID        = feedPrefix + "title_bar"
	chatSpinnerID    = feedPrefix + "pb"
	pageAttachID     = feedPrefix + "rl_item_announcement_img"
	pageAttachNameID = feedPrefix + "tv_attachment_name"
	pageAttachCount  = feedPrefix + "tv_attachments"
	pageHappeningID  = feedPrefix + "rl_happening_detail"
	pageTitleID      = feedPrefix + "tv_content_title"
	pageImageID      = feedPrefix + "rl_item_happening_image"
	pagePDFID        = feedPrefix + "pdfView"
)

// announcementPage is what an announcement opens. The app has two: a web page
// with files attached under it, and a page of pictures, such as a newsletter,
// whose pictures open the PDF they were made from. Both have a Read button that
// tells the school the parent has read it, which a run must never tap.
type announcementPage struct {
	// gap says that a part of the text is there without its words.
	gap            bool
	web, happening bool
	body           image.Rectangle
	parts          []pagePart
	text           string
	attachments    []pageAttachment
	// attached is how many files the page says it has.
	attached int
	images   []image.Rectangle
}

type pageAttachment struct {
	name   string
	bounds image.Rectangle
}

func (p announcementPage) open() bool { return p.web || p.happening }

func parseAnnouncementPage(data []byte) (announcementPage, error) {
	var root uiHierarchy
	if err := xml.Unmarshal(data, &root); err != nil {
		return announcementPage{}, fmt.Errorf("parse Android UI XML: %w", err)
	}
	var page announcementPage
	say := func(words string, bounds image.Rectangle) {
		// The page can list the same words twice, in a block and beside it.
		part := pagePart{words, bounds}
		if words == "" || slices.ContainsFunc(page.parts, func(p pagePart) bool {
			return p == part || p.says(part) && p.bounds.Overlaps(bounds)
		}) {
			return
		}
		page.parts = append(page.parts, part)
	}
	bar := 0
	var visit func(n uiNode, inWeb bool)
	visit = func(n uiNode, inWeb bool) {
		bounds, visible := parseBounds(n.Bounds)
		switch n.ResourceID {
		case pageBarID:
			bar = bounds.Max.Y
		case pageHappeningID:
			page.happening, page.body = true, bounds
		case pageTitleID:
			say(n.Text, bounds)
		case pageAttachCount:
			fmt.Sscanf(n.Text, "%d", &page.attached)
		case pageAttachID:
			if visible {
				page.attachments = append(page.attachments, pageAttachment{name: attachmentName(n), bounds: bounds})
			}
		case pageImageID:
			if visible {
				page.images = append(page.images, bounds)
			}
		default:
			// The view has an id only while it is empty.
			if n.Class == pageWebClass {
				if !page.web {
					page.web, page.body = true, bounds
				}
				inWeb = true
			} else if inWeb {
				// A line break has no width, which parseBounds takes for no bounds.
				fmt.Sscanf(n.Bounds, "[%d,%d][%d,%d]", &bounds.Min.X, &bounds.Min.Y, &bounds.Max.X, &bounds.Max.Y)
				words := n.Text
				if words == "" && len(n.Children) == 0 {
					words = n.Desc
				}
				say(words, bounds)
				if words == "" && len(n.Children) == 0 && n.Class == pageBlockClass && bounds.Dx() > 20 && bounds.Dy() > 20 {
					page.parts = append(page.parts, pagePart{bounds: bounds})
				}
			}
		}
		for _, child := range n.Children {
			visit(child, inWeb)
		}
	}
	for _, node := range root.Nodes {
		visit(node, false)
	}
	page.body.Min.Y = max(page.body.Min.Y, bar)
	page.read()
	return page, nil
}

// pagePart is a piece of a page's text and where it is. One without words is a
// block that the page gave empty.
type pagePart struct {
	words  string
	bounds image.Rectangle
}

// says reports whether a part has the words of another. One of them can have the
// line breaks after them too.
func (p pagePart) says(other pagePart) bool {
	words := strings.TrimSpace(p.words)
	return words != "" && words == strings.TrimSpace(other.words)
}

// in reports whether a part lies in a block.
func (p pagePart) in(block image.Rectangle) bool {
	middle := (p.bounds.Min.Y + p.bounds.Max.Y) / 2
	return middle >= block.Min.Y && middle < block.Max.Y && p.bounds.Min.X >= block.Min.X && p.bounds.Min.X < block.Max.X
}

// empty reports whether a part is a block without its words. One can also lie
// over words that are listed beside it, but a line break or a link in it does not
// make up for a paragraph.
func (p *announcementPage) empty(block pagePart) bool {
	if block.words != "" {
		return false
	}
	// Words on the same line as a link, before it, can be missing too.
	if !slices.ContainsFunc(p.parts, func(part pagePart) bool {
		return part.words != "" && part.in(block.bounds) && part.bounds.Min.X <= block.bounds.Min.X+20
	}) {
		return true
	}
	covered, height := 0, block.bounds.Dy()
	for y := block.bounds.Min.Y; y < block.bounds.Max.Y; y++ {
		if slices.ContainsFunc(p.parts, func(part pagePart) bool {
			return part.words != "" && part.in(block.bounds) && y >= part.bounds.Min.Y && y < part.bounds.Max.Y
		}) {
			covered++
		}
	}
	return covered*2 <= height
}

// read puts the parts of the page together as its text, and sees whether any of
// it is missing.
func (p *announcementPage) read() {
	var text strings.Builder
	var last image.Rectangle
	p.gap = false
	for _, part := range p.parts {
		if part.words == "" {
			p.gap = p.gap || p.empty(part)
			continue
		}
		// A link comes apart from the line it is on, so words that start on the
		// line the last ones ended on go on from there.
		written := text.String()
		switch {
		case written == "" || strings.HasSuffix(written, "\n") || strings.HasPrefix(part.words, "\n"):
		case part.bounds.Min.Y >= last.Max.Y-10:
			text.WriteString("\n")
		case part.bounds.Min.X > last.Max.X+20:
			text.WriteString("  ")
		}
		text.WriteString(part.words)
		last = part.bounds
	}
	p.text = strings.TrimSpace(strings.ReplaceAll(text.String(), "\u00a0", " "))
}

// fill adds what an earlier opening of the page did give and this one did not.
// It adds nothing if the page has moved since, as when a picture loads late: what
// is missing could then not be told from what is there.
func (p *announcementPage) fill(before announcementPage) {
	for _, part := range before.parts {
		here, elsewhere := false, false
		for _, q := range p.parts {
			if q.says(part) {
				near := max(q.bounds.Min.Y-part.bounds.Min.Y, part.bounds.Min.Y-q.bounds.Min.Y) <= 10
				here, elsewhere = here || near, elsewhere || !near
			}
		}
		if elsewhere && !here {
			return
		}
	}
	given := slices.Clone(p.parts)
	for _, part := range before.parts {
		if slices.Contains(p.parts, part) || slices.ContainsFunc(given, func(q pagePart) bool {
			return q.words != "" && (q.bounds == part.bounds || q.bounds.Overlaps(part.bounds))
		}) {
			continue
		}
		next := slices.IndexFunc(p.parts, func(q pagePart) bool {
			return q.bounds.Min.Y >= part.bounds.Max.Y-10 || q.bounds.Min.Y >= part.bounds.Min.Y-10 && q.bounds.Min.X > part.bounds.Min.X
		})
		if next < 0 {
			next = len(p.parts)
		}
		p.parts = slices.Insert(p.parts, next, part)
	}
	p.read()
}

func attachmentName(node uiNode) string {
	if node.ResourceID == pageAttachNameID {
		return strings.TrimSpace(node.Text)
	}
	for _, child := range node.Children {
		if name := attachmentName(child); name != "" {
			return name
		}
	}
	return ""
}
