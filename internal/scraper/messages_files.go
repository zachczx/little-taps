package scraper

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Opening a document makes the app download it to one of two folders of its
// own: files under their own names, and the PDF of a newsletter under a number.
// It does not download one again that is still there. A file sent in the chat
// itself goes to a folder deep inside the first one, since the app adds the
// folder's path to itself, and gets the time for a name.
const (
	appFileDir = "/storage/emulated/0/Android/data/" + appPackageName + "/files/busybees/file"
	appPDFDir  = "/storage/emulated/0/Android/data/" + appPackageName + "/files/busybees/pdf"

	documentListCommand = "find " + appFileDir + " " + appPDFDir + " -type f -exec stat -c '%s %Y %n' {} + 2>/dev/null; true"
	// documentStall is how long a download may go without growing.
	documentStall = 20 * time.Second
	// documentStart is how long one may take to start, and documentLimit how long
	// to take in all.
	documentStart = 30 * time.Second
	documentLimit = 10 * time.Minute
	// documentQuiet is how long nothing may arrive after a download that did not
	// finish before the next one of its kind is tried.
	documentQuiet = 2 * time.Minute

	// chatTextSuffix ends the name of a day's text file.
	chatTextSuffix = "_messages.txt"
	// chatPartialSuffix ends the name of the text of a day not read to its end.
	chatPartialSuffix = "_messages-partial.txt"
	// chatPagePart ends the filename of a picture of an announcement.
	chatPagePart = "page"
	// announcementMark comes before an announcement's title in a text file.
	announcementMark = "[Announcement] "
	// savedMark comes before the name of a file a message had.
	savedMark = "  Saved: "
	// notSavedMark comes before the reason a message's file was not saved.
	notSavedMark = "  Not saved: "
	// chatMaxPages bounds the pictures of one announcement.
	chatMaxPages = 40
)

// chatEntry is one message as the day's text file shows it.
type chatEntry struct {
	sender, role, reply, text string
	lines                     []string
}

func (e *chatEntry) add(line string) { e.lines = append(e.lines, line) }

func (e *chatEntry) addFiles(names []string) {
	for _, name := range names {
		e.add(savedMark + name)
	}
}

// chatDay is the text file of one day, written once all of the day was read.
// Until then, what was read is in a partial file beside it.
type chatDay struct {
	date  string
	stamp time.Time
	label string
	text  strings.Builder
	// file and partial are where the text goes, and old and oldPartial what
	// earlier runs wrote there.
	file, partial   string
	old, oldPartial string
	pictures        chatPictures
}

// pageText is what an earlier run wrote down of the announcement whose first file
// is name, since an announcement already saved is not opened again.
func (d *chatDay) pageText(name string) string {
	for _, old := range []string{d.oldPartial, d.old} {
		if block := pageBlocks(old)[name]; block != "" {
			_, text, _ := strings.Cut(block, "\n")
			return text
		}
	}
	return ""
}

// pageBlocks finds the announcements with text in a day's text file, by the name
// of their first file. Each is the line with the title and the text under it.
func pageBlocks(text string) map[string]string {
	blocks := map[string]string{}
	parts := strings.Split(text, "\n"+announcementMark)
	for _, part := range parts[1:] {
		block, rest, found := strings.Cut(part, "\n"+savedMark)
		if !found || !strings.Contains(block, "\n") || strings.Contains(block, "\n"+notSavedMark) {
			continue
		}
		name, _, _ := strings.Cut(rest, "\n")
		if _, ok := parseDocumentName(name); ok {
			blocks[name] = block
		}
	}
	return blocks
}

func (d *chatDay) write(group chatGroup, entry chatEntry) {
	if group.label != d.label {
		d.label = group.label
		fmt.Fprintf(&d.text, "\n%s\n", group.start.Format("15:04"))
	}
	who := entry.sender
	if entry.role != "" {
		who += " (" + entry.role + ")"
	}
	fmt.Fprintf(&d.text, "\n%s:\n", who)
	if entry.reply != "" {
		fmt.Fprintf(&d.text, "> %s\n", strings.ReplaceAll(entry.reply, "\n", "\n> "))
	}
	if entry.text != "" {
		d.text.WriteString(entry.text + "\n")
	}
	for _, line := range entry.lines {
		d.text.WriteString(line + "\n")
	}
}

// openDay starts the text file of the group's day, and ends the one before.
func (r *messagesRun) openDay() error {
	date := r.group.start.Format("2006-01-02")
	if r.day != nil && r.day.date == date {
		return nil
	}
	if err := r.closeDay(true); err != nil {
		return err
	}
	r.day = &chatDay{date: date, stamp: r.group.start, pictures: chatPictures{folder: r.layout.root}}
	var err error
	if r.day.file, r.day.old, err = r.dayFile(date + chatTextSuffix); err != nil {
		return err
	}
	if r.day.partial, r.day.oldPartial, err = r.dayFile(date + chatPartialSuffix); err != nil {
		return err
	}
	fmt.Fprintf(&r.day.text, "Messages of %s, in Singapore time. The app gives one time for messages sent close together.\n", r.group.start.Format("Monday, 2 January 2006"))
	r.adb.emit(Event{Kind: "progress", Message: "Reading the messages of " + date, Current: date, Saved: r.saved})
	return nil
}

// closeDay writes the text file of the day read, replacing the one of an earlier
// run, since the day may have had more messages since. A day the run stopped in
// goes to its partial file, so the whole one stays as it is.
func (r *messagesRun) closeDay(whole bool) error {
	day := r.day
	if day == nil {
		return nil
	}
	if !whole {
		err := r.writePartial()
		day.pictures.discard()
		r.day = nil
		return err
	}
	r.day = nil
	defer day.pictures.discard()
	text := day.text.String()
	if text != day.old {
		if err := r.writeText(day, day.file, text); err != nil {
			return err
		}
		r.adb.emit(Event{Kind: "progress", Message: "Saved the messages of " + day.date, Current: day.date, Saved: r.saved, File: day.file})
	}
	r.savePictures(day, text != day.old)
	if err := os.Remove(day.partial); err != nil && !errors.Is(err, os.ErrNotExist) {
		r.adb.emit(Event{Kind: "warning", Message: "Could not remove the text of an unfinished day: " + err.Error(), File: day.partial})
	}
	return nil
}

// writePartial writes what was read of the day so far. Announcements an earlier
// run got further to are kept, since their text is not read again.
func (r *messagesRun) writePartial() error {
	day := r.day
	text := day.text.String() + "\n(The run stopped here. Run it again for the rest of the day.)\n"
	var names []string
	kept := pageBlocks(text)
	blocks := pageBlocks(day.oldPartial)
	for name := range blocks {
		if _, ok := kept[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		text += "\n" + announcementMark + blocks[name] + "\n" + savedMark + name + "\n"
	}
	return r.writeText(day, day.partial, text)
}

// writeText replaces a text file of a day in one step.
func (r *messagesRun) writeText(day *chatDay, file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	staged, err := os.CreateTemp(r.layout.root, ".download-*.part.txt")
	if err != nil {
		return err
	}
	_, err = staged.WriteString(text)
	err = errors.Join(err, staged.Close())
	if err == nil {
		err = setAllFileTimes(staged.Name(), day.stamp)
	}
	if err == nil {
		err = replaceFile(staged.Name(), file)
	}
	if err != nil {
		os.Remove(staged.Name())
		return fmt.Errorf("save the messages of %s: %w", day.date, err)
	}
	return nil
}

// dayFile finds a text file of the group's day by name, and reads it. One that
// does not exist yet is given where to go.
func (r *messagesRun) dayFile(name string) (file, text string, err error) {
	for _, dir := range r.layout.lookIn(r.group.start) {
		file := filepath.Join(dir, name)
		data, err := os.ReadFile(file)
		if err == nil {
			return file, string(data), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
	}
	return filepath.Join(r.layout.dir(r.group.start), name), "", nil
}

// stagedFile is a file on its way into the save folder.
type stagedFile struct {
	file, final string
}

// saveFile saves the document or announcement a message holds.
func (r *messagesRun) saveFile(ctx context.Context, m chatMessage, place int, entry *chatEntry) error {
	kind, what := "[File] ", "the file"
	if m.announcement {
		kind, what = announcementMark, "the announcement"
	}
	entry.add(kind + m.fileName)
	item := r.newItem(fmt.Sprintf("%s %q from %s", what, m.fileName, m.sender))
	item.page = m.announcement
	if wanted, err := r.start(item, entry); !wanted || err != nil {
		return err
	}
	m, err := r.find(place)
	if err != nil {
		return err
	}
	// Nothing gets its name before all of it is here, since one saved file is
	// what tells a later run that the message is done.
	var staged []stagedFile
	defer func() {
		for _, file := range staged {
			os.Remove(file.file)
		}
	}()
	var failure error
	if m.announcement {
		var text string
		staged, text, failure = r.stageAnnouncement(ctx, m, item)
		if text != "" {
			entry.add(text)
		}
	} else {
		var file stagedFile
		if file, failure = r.stageDocument(ctx, center(m.file), sentFile(m.fileName), m.fileName, item); failure == nil {
			staged = append(staged, file)
		}
	}
	if err := r.returnToChat(ctx); err != nil {
		return err
	}
	var files []string
	if failure == nil {
		if err := os.MkdirAll(filepath.Dir(item.base), 0o700); err != nil {
			return err
		}
		for _, file := range staged {
			if isPhotoExt(filepath.Ext(file.final)) {
				failure = finalizePhoto(r.adb, r.undated, file.file, file.final, item.stamp)
			} else {
				failure = finalizeDocument(file.file, file.final, item.stamp)
			}
			if failure != nil {
				// One file left would pass for all of them.
				for _, done := range files {
					failure = errors.Join(failure, os.Remove(done))
				}
				files = nil
				break
			}
			files = append(files, file.final)
		}
	}
	return r.finish(ctx, item, files, failure, entry)
}

func finalizeDocument(staged, final string, stamp time.Time) error {
	if _, err := os.Stat(final); err == nil {
		return fmt.Errorf("output already exists: %s", final)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := setAllFileTimes(staged, stamp); err != nil {
		return err
	}
	return os.Rename(staged, final)
}

// stageAnnouncement opens an announcement and fetches its documents, and a
// picture of its page if that says anything. It returns the page's text too.
func (r *messagesRun) stageAnnouncement(ctx context.Context, m chatMessage, item chatItem) (files []stagedFile, text string, err error) {
	fail := func(err error) ([]stagedFile, string, error) { return files, text, err }
	page, err := r.openPage(ctx, m)
	if err != nil {
		return fail(err)
	}
	if page.web {
		text = page.text
		if page.gap {
			text += "\n(Some of this page's text could not be read; the picture of it has all of it.)"
		}
		for i, attachment := range page.attachments {
			if attachment.name == "" {
				return fail(fmt.Errorf("its attachment %d has no name", i+1))
			}
			file, err := r.stageDocument(ctx, center(attachment.bounds), attachedFile(attachment.name), attachment.name, item)
			if err != nil {
				return fail(fmt.Errorf("attachment %q: %w", attachment.name, err))
			}
			file.final = r.freeName(files, file.final)
			files = append(files, file)
			if err := r.returnToPage(ctx); err != nil {
				return fail(err)
			}
		}
		if page.attached > len(page.attachments) {
			return fail(fmt.Errorf("it has %d attachments and only %d are on screen", page.attached, len(page.attachments)))
		}
		if text == "" {
			if len(files) == 0 {
				return fail(errors.New("its page is empty"))
			}
			return files, text, nil
		}
	} else if len(page.images) > 0 {
		file, err := r.stageDocument(ctx, center(page.images[0]), newsletterFile, m.fileName+".pdf", item)
		if err == nil {
			return append(files, file), text, nil
		}
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		if err := r.returnToPage(ctx); err != nil {
			return fail(err)
		}
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not get the PDF of %s: %v; saving pictures of it instead", item.what, err), Current: r.day.date, Saved: r.saved})
	}
	pictures, err := r.stagePictures(ctx, page.body, item)
	files = append(files, pictures...)
	return files, text, err
}

// freeName numbers a name that one of files has already. Windows takes names that
// differ only in case for the same.
func (r *messagesRun) freeName(files []stagedFile, name string) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; slices.ContainsFunc(files, func(other stagedFile) bool { return strings.EqualFold(other.final, name) }); n++ {
		name = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	return name
}

// openPage opens an announcement. Sometimes the page gives a part of its text
// without the words, and goes on so until it is opened again. Another part can be
// missing then, so what each opening gives is put together.
func (r *messagesRun) openPage(ctx context.Context, m chatMessage) (announcementPage, error) {
	place := m.place(r.offset)
	var before announcementPage
	most := 0 // attachments that an opening had
	for attempt := 1; ; attempt++ {
		if err := r.adb.tap(ctx, center(m.file)); err != nil {
			return announcementPage{}, err
		}
		page, err := r.waitPage(ctx)
		if err != nil {
			return page, err
		}
		// The text or a file may not have come at all.
		less := page.text == "" && (before.text != "" || len(page.attachments)+len(page.images) == 0) || len(page.attachments) < most
		page.fill(before)
		if !page.gap && !less {
			return page, nil
		}
		if attempt == chatRetries {
			if len(page.attachments) < most {
				return page, errors.New("its attachments did not load again")
			}
			return page, nil
		}
		before, most = page, max(most, len(page.attachments))
		if err := r.returnToChat(ctx); err != nil {
			return page, err
		}
		if m, err = r.find(place); err != nil {
			return page, err
		}
	}
}

// waitPage waits for an announcement to open and fill in. Its text and its
// files arrive apart from each other, so it waits until a page with both stops
// changing, and longer for one that has only one of them. One that stays empty is
// returned as it is.
func (r *messagesRun) waitPage(ctx context.Context) (announcementPage, error) {
	const looks, partLooks = 10, 6
	var page announcementPage
	before := ""
	for look := 1; look <= looks; look++ {
		if err := r.adb.settle(ctx, time.Second); err != nil {
			return page, err
		}
		data, _, err := r.readScreen(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return page, err
			}
			continue // a page still loading cannot always be read
		}
		if page, err = parseAnnouncementPage(data); err != nil {
			return page, err
		}
		now := fmt.Sprintf("%+v", page)
		files := len(page.attachments) + len(page.images)
		complete := page.text != "" && files > 0 && len(page.attachments) >= page.attached
		if page.open() && now == before && (complete || look >= partLooks && (page.text != "" || files > 0)) {
			return page, nil
		}
		before = now
	}
	if !page.open() {
		return page, errors.New("its page did not open")
	}
	return page, nil
}

// returnToPage goes back from a document to the announcement it is part of.
func (r *messagesRun) returnToPage(ctx context.Context) error {
	for range 5 {
		data, _, err := r.readScreen(ctx)
		if err == nil {
			page, err := parseAnnouncementPage(data)
			if err != nil {
				return err
			}
			if page.open() {
				return nil
			}
			if chat, err := parseChatScreen(data); err != nil || chat.chat {
				return errors.Join(errors.New("the announcement closed"), err)
			}
		} else if ctx.Err() != nil {
			return err
		}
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
	return errors.New("the announcement did not come back")
}

// stagePictures takes pictures of an announcement's page from top to bottom.
// Each shows some of the one before, so what the app's round button covers in one
// is clear in the next.
func (r *messagesRun) stagePictures(ctx context.Context, body image.Rectangle, item chatItem) ([]stagedFile, error) {
	var files []stagedFile
	var last image.Image
	// The bar at the right edge shows while a page scrolls.
	area := body
	area.Max.X -= 40
	for page := 1; ; page++ {
		shot, err := r.screenshot(ctx)
		if err != nil {
			return files, err
		}
		if last != nil && sameArea(last, shot, area.Intersect(shot.Bounds())) {
			return files, nil
		}
		if page > chatMaxPages {
			return files, fmt.Errorf("its page is longer than %d pictures", chatMaxPages)
		}
		last = shot
		staged, err := stageShot(r.layout.root, shot, body)
		if err != nil {
			return files, err
		}
		files = append(files, stagedFile{file: staged, final: fmt.Sprintf("%s_%s-%02d.jpg", item.base, chatPagePart, page)})
		r.monitor.Progress()
		x := body.Min.X + body.Dx()/3
		if err := r.adb.swipe(ctx, coordinate{x, body.Min.Y + body.Dy()*3/4}, coordinate{x, body.Min.Y + body.Dy()/5}, r.adb.paced(time.Second)); err != nil {
			return files, err
		}
		if err := r.adb.settle(ctx, 2*time.Second); err != nil {
			return files, err
		}
	}
}

// documentPlace says which new file on the device a document can be, so that a
// late download of another is not taken for it. folder names where it goes.
type documentPlace struct {
	folder string
	is     func(file string) bool
	// had is the file to take if the app has it already and downloads nothing.
	had string
}

// attachedFile is where an announcement's attachment goes: under its own name.
func attachedFile(name string) documentPlace {
	file := appFileDir + "/" + name
	return documentPlace{folder: file, is: func(other string) bool { return other == file }, had: file}
}

// sentFile is where a file sent in the chat goes: to a folder inside the one of
// attachments, or under its own name if the app ever gets that right.
func sentFile(name string) documentPlace {
	return documentPlace{folder: "sent", is: func(file string) bool {
		return strings.HasPrefix(file, appFileDir+"/") && path.Dir(file) != appFileDir || file == appFileDir+"/"+name
	}}
}

// newsletterFile is where the PDF of a newsletter goes, under a number. If the
// app has it already, nothing says which it is.
var newsletterFile = documentPlace{folder: appPDFDir, is: func(file string) bool { return path.Dir(file) == appPDFDir }}

// stageDocument taps something that opens a document and fetches the file the
// app downloads. name is what to call it here.
func (r *messagesRun) stageDocument(ctx context.Context, tap coordinate, place documentPlace, name string, item chatItem) (stagedFile, error) {
	if err := r.waitStray(ctx, place); err != nil {
		return stagedFile{}, err
	}
	before, err := r.adb.listFiles(ctx, documentListCommand)
	if err != nil {
		return stagedFile{}, err
	}
	if err := r.adb.tap(ctx, tap); err != nil {
		return stagedFile{}, err
	}
	source, size, fresh, err := r.waitDocument(ctx, before, place)
	if err != nil {
		r.stray[place.folder] = time.Now()
		return stagedFile{}, err
	}
	ext := strings.ToLower(path.Ext(source))
	file, err := os.CreateTemp(r.layout.root, ".download-*.part"+ext)
	if err != nil {
		return stagedFile{}, err
	}
	staged := file.Name()
	err = file.Close()
	if err == nil {
		err = r.adb.pull(ctx, source, staged, size)
	}
	if err == nil {
		err = checkDocument(staged)
	}
	if err != nil {
		os.Remove(staged)
		return stagedFile{}, err
	}
	// A file that was there before is not this run's to remove.
	if fresh {
		if err := r.adb.removeRemote(ctx, source, size); err != nil {
			r.adb.emit(Event{Kind: "warning", Message: "Fetched a document, but could not remove device download: " + err.Error()})
		}
	}
	return stagedFile{file: staged, final: item.base + "_" + cleanFileName(name, ext) + ext}, nil
}

// waitStray waits until a document that an earlier download gave up on can no
// longer be taken for the next one in its place: until nothing has arrived there
// for a while. One that came late is then among the files that were there before.
func (r *messagesRun) waitStray(ctx context.Context, place documentPlace) error {
	quiet, waiting := r.stray[place.folder]
	if !waiting {
		return nil
	}
	r.adb.emit(Event{Kind: "progress", Current: r.day.date, Saved: r.saved, Message: "Waiting in case the document before still arrives"})
	var last map[string]deviceFile
	for start := time.Now(); ; {
		now, err := r.adb.listFiles(ctx, documentListCommand)
		if err != nil {
			return err
		}
		maps.DeleteFunc(now, func(file string, _ deviceFile) bool { return !place.is(file) })
		if last != nil && !maps.Equal(now, last) {
			quiet = time.Now()
		}
		last = now
		switch {
		case time.Since(quiet) >= r.adb.paced(documentQuiet):
			delete(r.stray, place.folder)
			return nil
		case time.Since(start) >= r.adb.paced(documentLimit):
			return errors.New("an earlier download is still going on, and could be taken for this one; start again later")
		}
		r.monitor.Progress()
		if err := sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

// waitDocument waits until a document is on the device. fresh says that the app
// downloaded it now, and not that it had it already.
func (r *messagesRun) waitDocument(ctx context.Context, before map[string]deviceFile, place documentPlace) (source string, size int64, fresh bool, err error) {
	fail := func(reason string) (string, int64, bool, error) { return "", 0, false, errors.New(reason) }
	var last deviceFile
	start := time.Now()
	changed, steady := start, 0
	for {
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return "", 0, false, err
		}
		now, err := r.adb.listFiles(ctx, documentListCommand)
		if err != nil {
			return "", 0, false, err
		}
		if source == "" {
			for file, info := range now {
				if old, had := before[file]; place.is(file) && (!had || old != info) && (source == "" || file < source) {
					source = file
				}
			}
		}
		if info, ok := now[source]; ok {
			if info != last {
				last, changed, steady = info, time.Now(), 0
				r.monitor.Progress()
			} else {
				steady++
			}
		}
		waited := time.Since(changed)
		stalled := waited >= r.adb.paced(documentStall)
		switch {
		case source != "" && last.size > 0 && steady >= 6 && (stalled || strings.EqualFold(path.Ext(source), ".pdf")) && r.adb.documentEnds(ctx, source):
			return source, last.size, true, nil
		case source != "" && stalled || time.Since(start) >= r.adb.paced(documentLimit):
			return fail("the download did not finish")
		case source == "" && place.had != "" && before[place.had].size > 0 && waited >= r.adb.paced(10*time.Second):
			return place.had, before[place.had].size, false, nil
		case source == "" && waited >= r.adb.paced(documentStart):
			return fail("the app did not download it, or had it already")
		}
	}
}

// documentEnds reports whether a PDF on the device has its last line, so a
// download that only paused is waited for. Other files cannot be told, and are
// waited for longer.
func (a *adbClient) documentEnds(ctx context.Context, file string) bool {
	if !strings.EqualFold(path.Ext(file), ".pdf") {
		return true
	}
	output, err := a.shellRead(ctx, "tail -c 2048 "+shellQuote(file)+" | grep -a -c '%%EOF'; true")
	return err == nil && strings.TrimSpace(string(output)) != "0"
}

// checkDocument reports a PDF or Office file that is not one, or was cut short.
func checkDocument(file string) error {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".docx", ".xlsx", ".pptx", ".zip":
		archive, err := zip.OpenReader(file)
		if err != nil {
			return fmt.Errorf("the download is not complete: %w", err)
		}
		return archive.Close()
	case ".pdf":
	default:
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return errors.New("the download is not a PDF")
	}
	if !bytes.Contains(data[max(0, len(data)-2048):], []byte("%%EOF")) {
		return errors.New("the PDF is incomplete")
	}
	return nil
}

// cleanFileName makes a document's name safe for a filename, without ext.
func cleanFileName(name, ext string) string {
	if len(name) > len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
		name = name[:len(name)-len(ext)]
	}
	name = strings.Map(func(c rune) rune {
		if c < ' ' || strings.ContainsRune(`<>:"/\|?*`, c) {
			return ' '
		}
		return c
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if letters := []rune(name); len(letters) > 80 {
		name = string(letters[:80])
	}
	if name = strings.Trim(name, " ."); name == "" {
		return "document"
	}
	return name
}

// parseDocumentName reads the date of a document or a picture of an
// announcement: YYYY-MM-DD_HHMMSS_NNN_name.ext.
func parseDocumentName(name string) (string, bool) {
	parts := strings.SplitN(name, "_", 4)
	if len(parts) != 4 || !validDate(parts[0]) || len(parts[1]) != 6 || !allDigits(parts[1]) || !allDigits(parts[2]) || filepath.Ext(parts[3]) == "" {
		return "", false
	}
	return parts[0], true
}

// parseChatTextName reads the date of a day's text file, and whether it has the
// whole day.
func parseChatTextName(name string) (date string, whole, ok bool) {
	if date, ok = strings.CutSuffix(name, chatTextSuffix); ok {
		return date, true, validDate(date)
	}
	date, ok = strings.CutSuffix(name, chatPartialSuffix)
	return date, false, ok && validDate(date)
}

// IsMessagesText reports whether a messages run gave a text file this name.
func IsMessagesText(name string) bool {
	_, _, ok := parseChatTextName(name)
	return ok
}

// firstChatTime is the first time in a day's text file, such as 09:16.
func firstChatTime(text string) string {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if _, err := time.Parse("15:04", line); err == nil {
			return line
		}
	}
	return ""
}
