package scraper

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// EXIF tags the scraper writes. CreateDate is ExifTool's name for
// DateTimeDigitized.
const (
	tagExifIFD          = 0x8769
	tagDateTimeOriginal = 0x9003
	tagCreateDate       = 0x9004

	tagYCbCrPositioning        = 0x0213
	tagExifVersion             = 0x9000
	tagComponentsConfiguration = 0x9101
	tagColorSpace              = 0xA001

	tiffASCII     = 2
	tiffShort     = 3
	tiffLong      = 4
	tiffUndefined = 7
	tiffIFD       = 13

	exifDateLength = 20 // "YYYY:MM:DD HH:MM:SS" plus NUL
)

var (
	exifHeader = []byte("Exif\x00\x00")
	pngHeader  = []byte("\x89PNG\r\n\x1a\n")
)

// emptyTIFF is EXIF data with an empty IFD0.
var emptyTIFF = []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 0, 0, 0, 0, 0, 0}

var (
	errNotJPEG = errors.New("not a JPEG file")
	// errNeedsExifTool marks a photo the scraper cannot write dates into
	// itself: one that is neither a JPEG nor a PNG, or a PNG with unusual
	// metadata.
	errNeedsExifTool = errors.New("only ExifTool can write dates into this photo")
)

// stampPhoto sets a photo's capture dates and its file times to stamp. A
// photo that needs ExifTool gets only file times; exif reports which happened.
// A video carries the time it was recorded, which is kept: it gets only file
// times too, and exif is true since there is nothing left to write.
func stampPhoto(file string, stamp time.Time) (exif bool, err error) {
	if isVideoExt(filepath.Ext(file)) {
		if err := setAllFileTimes(file, stamp); err != nil {
			return false, fmt.Errorf("set file times on %s: %w", file, err)
		}
		return true, nil
	}
	err = writePhotoDates(file, stamp)
	switch {
	case errors.Is(err, errNeedsExifTool):
	case err != nil:
		return false, err
	default:
		exif = true
	}
	if err := setAllFileTimes(file, stamp); err != nil {
		return exif, fmt.Errorf("set file times on %s: %w", file, err)
	}
	return exif, nil
}

// writePhotoDates rewrites a JPEG or PNG with DateTimeOriginal and CreateDate
// set to stamp, replacing it through a temporary file in the same folder. The
// format is read from the contents, not the name.
func writePhotoDates(file string, stamp time.Time) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var updated []byte
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8}):
		updated, err = setJPEGDates(data, stamp)
	case bytes.HasPrefix(data, pngHeader):
		updated, err = setPNGDates(data, stamp)
	default:
		err = errNeedsExifTool
	}
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	temp, err := os.CreateTemp(filepath.Dir(file), ".exif-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	_, writeErr := temp.Write(updated)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(tempName)
		return err
	}
	if err := replaceFile(tempName, file); err != nil {
		os.Remove(tempName)
		return err
	}
	return nil
}

// How long replaceFile waits for a file another program has open.
const (
	replaceAttempts = 10
	replaceWait     = 100 * time.Millisecond
)

// replaceFile renames temp over file. Windows refuses while anything has file
// open, even to read it, as the app's own previews and virus scanners briefly
// do to a photo just saved, so it tries again for about a second.
func replaceFile(temp, file string) error {
	for attempt := 1; ; attempt++ {
		err := os.Rename(temp, file)
		if err == nil || attempt == replaceAttempts || !mayBeInUse(file, err) {
			return err
		}
		time.Sleep(replaceWait)
	}
}

// setJPEGDates returns a copy of a JPEG with its EXIF dates set to stamp. Other
// EXIF data is kept where it is, so offsets inside it, such as maker notes,
// stay valid.
func setJPEGDates(data []byte, stamp time.Time) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, errNotJPEG
	}
	insertAt := 2 // a new EXIF segment goes after SOI, or after a leading JFIF APP0
	for pos := 2; ; {
		if pos+4 > len(data) || data[pos] != 0xFF {
			return nil, errors.New("malformed JPEG segment")
		}
		marker := data[pos+1]
		if marker == 0xFF { // fill byte
			pos++
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // start of scan or end of image
			break
		}
		end := pos + 2 + int(binary.BigEndian.Uint16(data[pos+2:]))
		if end > len(data) || end < pos+4 {
			return nil, errors.New("malformed JPEG segment length")
		}
		content := data[pos+4 : end]
		if marker == 0xE1 && bytes.HasPrefix(content, exifHeader) {
			tiff, err := setTIFFDates(content[len(exifHeader):], stamp)
			if err != nil {
				return nil, err
			}
			return replaceSegment(data, pos, end, tiff)
		}
		if marker == 0xE0 && pos == 2 {
			insertAt = end
		}
		pos = end
	}
	tiff, err := setTIFFDates(emptyTIFF, stamp)
	if err != nil {
		return nil, err
	}
	return replaceSegment(data, insertAt, insertAt, tiff)
}

func replaceSegment(data []byte, start, end int, tiff []byte) ([]byte, error) {
	length := 2 + len(exifHeader) + len(tiff)
	if length > 0xFFFF {
		return nil, errors.New("EXIF data is too large for a JPEG segment")
	}
	out := make([]byte, 0, len(data)-(end-start)+2+length)
	out = append(out, data[:start]...)
	out = append(out, 0xFF, 0xE1, byte(length>>8), byte(length))
	out = append(out, exifHeader...)
	out = append(out, tiff...)
	return append(out, data[end:]...), nil
}

type ifdEntry struct {
	tag, kind uint16
	count     uint32
	value     [4]byte // the value itself, or its offset in the TIFF data
}

// byteOrder reads and appends in the TIFF data's byte order.
type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

type tiffData struct {
	data  []byte
	order byteOrder
}

func (t *tiffData) readIFD(offset uint32) ([]ifdEntry, uint32, error) {
	start := int(offset)
	if offset > uint32(len(t.data)) || start+2 > len(t.data) {
		return nil, 0, errors.New("EXIF directory is out of range")
	}
	count := int(t.order.Uint16(t.data[start:]))
	end := start + 2 + 12*count + 4
	if end > len(t.data) {
		return nil, 0, errors.New("EXIF directory is out of range")
	}
	entries := make([]ifdEntry, count)
	for i := range entries {
		raw := t.data[start+2+12*i:]
		entries[i] = ifdEntry{tag: t.order.Uint16(raw), kind: t.order.Uint16(raw[2:]), count: t.order.Uint32(raw[4:])}
		copy(entries[i].value[:], raw[8:12])
	}
	return entries, t.order.Uint32(t.data[end-4:]), nil
}

// appendIFD writes a directory at the end of the data and returns its offset.
func (t *tiffData) appendIFD(entries []ifdEntry, next uint32) uint32 {
	t.align()
	offset := uint32(len(t.data))
	sort.Slice(entries, func(i, j int) bool { return entries[i].tag < entries[j].tag })
	t.data = t.order.AppendUint16(t.data, uint16(len(entries)))
	for _, entry := range entries {
		t.data = t.order.AppendUint16(t.data, entry.tag)
		t.data = t.order.AppendUint16(t.data, entry.kind)
		t.data = t.order.AppendUint32(t.data, entry.count)
		t.data = append(t.data, entry.value[:]...)
	}
	t.data = t.order.AppendUint32(t.data, next)
	return offset
}

// appendValue writes value at the end of the data and returns its offset.
func (t *tiffData) appendValue(value []byte) uint32 {
	t.align()
	offset := uint32(len(t.data))
	t.data = append(t.data, value...)
	return offset
}

func (t *tiffData) align() {
	if len(t.data)%2 != 0 {
		t.data = append(t.data, 0)
	}
}

func (t *tiffData) offsetEntry(tag, kind uint16, count, offset uint32) ifdEntry {
	entry := ifdEntry{tag: tag, kind: kind, count: count}
	t.order.PutUint32(entry.value[:], offset)
	return entry
}

func (t *tiffData) shortEntry(tag, value uint16) ifdEntry {
	entry := ifdEntry{tag: tag, kind: tiffShort, count: 1}
	t.order.PutUint16(entry.value[:], value)
	return entry
}

func hasTag(entries []ifdEntry, tag uint16) bool {
	for _, entry := range entries {
		if entry.tag == tag {
			return true
		}
	}
	return false
}

// setTIFFDates returns a copy of EXIF TIFF data with both date tags set. Tags
// that already hold a date are overwritten in place. Otherwise a new Exif
// directory, and if needed a new IFD0, is appended and pointed to, leaving the
// old bytes in place.
func setTIFFDates(original []byte, stamp time.Time) ([]byte, error) {
	if len(original) < 8 {
		return nil, errors.New("EXIF data is too short")
	}
	t := &tiffData{data: bytes.Clone(original)}
	switch string(original[:2]) {
	case "II":
		t.order = binary.LittleEndian
	case "MM":
		t.order = binary.BigEndian
	default:
		return nil, errors.New("EXIF data has an unknown byte order")
	}
	if t.order.Uint16(original[2:]) != 42 {
		return nil, errors.New("EXIF data is not TIFF")
	}
	value := []byte(stamp.Format("2006:01:02 15:04:05") + "\x00")
	if len(value) != exifDateLength {
		return nil, fmt.Errorf("cannot write EXIF date for year %d", stamp.Year())
	}

	ifd0Offset := t.order.Uint32(t.data[4:])
	ifd0, ifd0Next, err := t.readIFD(ifd0Offset)
	if err != nil {
		return nil, err
	}
	pointer := -1
	for i, entry := range ifd0 {
		if entry.tag == tagExifIFD && (entry.kind == tiffLong || entry.kind == tiffIFD) && entry.count == 1 {
			pointer = i
		}
	}

	var exifEntries []ifdEntry
	var exifNext uint32
	if pointer >= 0 {
		if exifEntries, exifNext, err = t.readIFD(t.order.Uint32(ifd0[pointer].value[:])); err != nil {
			return nil, err
		}
	}
	missing := map[uint16]bool{tagDateTimeOriginal: true, tagCreateDate: true}
	kept := exifEntries[:0:0]
	for _, entry := range exifEntries {
		if !missing[entry.tag] {
			kept = append(kept, entry)
			continue
		}
		offset := t.order.Uint32(entry.value[:])
		if entry.kind == tiffASCII && entry.count == exifDateLength && uint64(offset)+exifDateLength <= uint64(len(t.data)) {
			copy(t.data[offset:], value)
			missing[entry.tag] = false
			kept = append(kept, entry)
		}
		// A date tag of any other shape is dropped and written again below.
	}
	if !missing[tagDateTimeOriginal] && !missing[tagCreateDate] && len(kept) == len(exifEntries) {
		return t.data, nil
	}

	for _, tag := range []uint16{tagDateTimeOriginal, tagCreateDate} {
		if missing[tag] {
			kept = append(kept, t.offsetEntry(tag, tiffASCII, exifDateLength, t.appendValue(value)))
		}
	}
	if pointer < 0 {
		// A new Exif directory gets the small tags the EXIF standard requires,
		// as ExifTool adds them. Image width and height are left out.
		kept = append(kept,
			ifdEntry{tag: tagExifVersion, kind: tiffUndefined, count: 4, value: [4]byte{'0', '2', '3', '2'}},
			ifdEntry{tag: tagComponentsConfiguration, kind: tiffUndefined, count: 4, value: [4]byte{1, 2, 3, 0}},
			t.shortEntry(tagColorSpace, 1), // sRGB
		)
	}
	exifOffset := t.appendIFD(kept, exifNext)
	if pointer >= 0 {
		// The pointer's value sits in IFD0 itself; repoint it in place.
		t.order.PutUint32(t.data[int(ifd0Offset)+2+12*pointer+8:], exifOffset)
		return t.data, nil
	}
	ifd0 = append(ifd0, t.offsetEntry(tagExifIFD, tiffLong, 1, exifOffset))
	if !hasTag(ifd0, tagYCbCrPositioning) {
		ifd0 = append(ifd0, t.shortEntry(tagYCbCrPositioning, 1)) // centered
	}
	// Append first: appending may move t.data, so slice it afterwards.
	newIFD0 := t.appendIFD(ifd0, ifd0Next)
	t.order.PutUint32(t.data[4:], newIFD0)
	return t.data, nil
}

// ReadCaptureTime returns the EXIF DateTimeOriginal of a JPEG or PNG as a
// Singapore wall-clock time, as the scraper and ExifTool write it. ok is false
// when the file is another format or has no such tag. Only the start of the file is read.
func ReadCaptureTime(file string) (stamp time.Time, ok bool, err error) {
	f, err := os.Open(file)
	if err != nil {
		return time.Time{}, false, err
	}
	defer f.Close()
	head := make([]byte, 256<<10)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return time.Time{}, false, err
	}
	raw, found := jpegCaptureDate(head[:n])
	if !found {
		raw, found = pngCaptureDate(head[:n])
	}
	if !found {
		return time.Time{}, false, nil
	}
	location, err := singapore()
	if err != nil {
		return time.Time{}, false, err
	}
	stamp, err = time.ParseInLocation("2006:01:02 15:04:05", raw, location)
	if err != nil {
		return time.Time{}, false, nil
	}
	return stamp, true, nil
}

// jpegCaptureDate finds DateTimeOriginal in the EXIF segment of the start of
// a JPEG.
func jpegCaptureDate(data []byte) (string, bool) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return "", false
	}
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xFF; {
		marker := data[pos+1]
		if marker == 0xFF {
			pos++
			continue
		}
		if marker == 0xDA || marker == 0xD9 {
			return "", false
		}
		end := pos + 2 + int(binary.BigEndian.Uint16(data[pos+2:]))
		if end > len(data) || end < pos+4 {
			return "", false
		}
		content := data[pos+4 : end]
		if marker == 0xE1 && bytes.HasPrefix(content, exifHeader) {
			return tiffCaptureDate(content[len(exifHeader):])
		}
		pos = end
	}
	return "", false
}

// pngCaptureDate finds DateTimeOriginal in the eXIf chunk of the start of a
// PNG. The scraper and ExifTool write that chunk before the image data.
func pngCaptureDate(data []byte) (string, bool) {
	if !bytes.HasPrefix(data, pngHeader) {
		return "", false
	}
	// A chunk is a four-byte length, a four-byte type, the content and a CRC.
	for rest := data[len(pngHeader):]; len(rest) >= 8; {
		length, kind := uint64(binary.BigEndian.Uint32(rest)), string(rest[4:8])
		if kind == "IDAT" || length+12 > uint64(len(rest)) {
			return "", false
		}
		if kind == "eXIf" {
			return tiffCaptureDate(rest[8 : 8+length])
		}
		rest = rest[length+12:]
	}
	return "", false
}

func tiffCaptureDate(data []byte) (string, bool) {
	if len(data) < 8 {
		return "", false
	}
	t := &tiffData{data: data}
	switch string(data[:2]) {
	case "II":
		t.order = binary.LittleEndian
	case "MM":
		t.order = binary.BigEndian
	default:
		return "", false
	}
	ifd0, _, err := t.readIFD(t.order.Uint32(data[4:]))
	if err != nil {
		return "", false
	}
	for _, entry := range ifd0 {
		if entry.tag != tagExifIFD || entry.count != 1 {
			continue
		}
		exifEntries, _, err := t.readIFD(t.order.Uint32(entry.value[:]))
		if err != nil {
			return "", false
		}
		for _, date := range exifEntries {
			if date.tag != tagDateTimeOriginal || date.kind != tiffASCII || date.count != exifDateLength {
				continue
			}
			offset := uint64(t.order.Uint32(date.value[:]))
			if offset+exifDateLength > uint64(len(data)) {
				return "", false
			}
			return string(data[offset : offset+exifDateLength-1]), true
		}
	}
	return "", false
}
