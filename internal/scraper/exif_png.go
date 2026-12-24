package scraper

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A PNG carries its capture dates twice: EXIF in an eXIf chunk, which most
// tools and this app's photo viewer read, and XMP in an iTXt chunk, which is
// where Windows looks for Date taken.

const (
	xmpKeyword   = "XML:com.adobe.xmp"
	exifXMLSpace = "http://ns.adobe.com/exif/1.0/"
)

var (
	// The start of an iTXt chunk with uncompressed XMP: the keyword, no
	// compression, and an empty language and translated keyword.
	xmpHeader = []byte(xmpKeyword + "\x00\x00\x00\x00\x00")

	// DateTimeOriginal as an XMP attribute or element. Group 2 is the date.
	xmpDateAttr    = regexp.MustCompile(`(\sexif:DateTimeOriginal\s*=\s*["'])([^"'<]*)(["'])`)
	xmpDateElement = regexp.MustCompile(`(<exif:DateTimeOriginal>)([^<]*)(</exif:DateTimeOriginal>)`)
	xmpAbout       = regexp.MustCompile(`\srdf:about\s*=\s*("[^"<]*"|'[^'<]*')`)
)

type pngChunk struct {
	kind       string
	start, end int    // the whole chunk's position in the file
	content    []byte // without the length, type and CRC
}

// pngChunks lists a PNG's chunks up to and including IEND.
func pngChunks(data []byte) ([]pngChunk, error) {
	if !bytes.HasPrefix(data, pngHeader) {
		return nil, errors.New("not a PNG file")
	}
	var chunks []pngChunk
	for pos := len(pngHeader); ; {
		if len(data)-pos < 12 {
			return nil, errors.New("PNG is cut short")
		}
		length := uint64(binary.BigEndian.Uint32(data[pos:]))
		if length > uint64(len(data)-pos-12) {
			return nil, errors.New("malformed PNG chunk length")
		}
		end := pos + 12 + int(length)
		chunk := pngChunk{kind: string(data[pos+4 : pos+8]), start: pos, end: end, content: data[pos+8 : end-4]}
		chunks = append(chunks, chunk)
		if chunk.kind == "IEND" {
			return chunks, nil
		}
		pos = end
	}
}

func appendPNGChunk(out []byte, kind string, content ...[]byte) []byte {
	start := len(out)
	out = binary.BigEndian.AppendUint32(out, 0)
	out = append(out, kind...)
	for _, part := range content {
		out = append(out, part...)
	}
	binary.BigEndian.PutUint32(out[start:], uint32(len(out)-start-8))
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start+4:]))
}

// setPNGDates returns a copy of a PNG with its EXIF and XMP dates set to
// stamp. Other metadata and the image data are kept as they are. Metadata it
// cannot change without losing some gives errNeedsExifTool.
func setPNGDates(data []byte, stamp time.Time) ([]byte, error) {
	chunks, err := pngChunks(data)
	if err != nil {
		return nil, err
	}
	if chunks[0].kind != "IHDR" {
		return nil, fmt.Errorf("PNG does not start with its header: %w", errNeedsExifTool)
	}
	var exif, xmp []pngChunk
	for _, chunk := range chunks {
		switch {
		case chunk.kind == "eXIf":
			exif = append(exif, chunk)
		case chunk.kind == "iTXt" && bytes.HasPrefix(chunk.content, []byte(xmpKeyword+"\x00")):
			xmp = append(xmp, chunk)
		}
	}
	if len(exif) > 1 || len(xmp) > 1 {
		return nil, fmt.Errorf("PNG has repeated metadata: %w", errNeedsExifTool)
	}

	oldTIFF := emptyTIFF
	if len(exif) == 1 {
		oldTIFF = exif[0].content
	}
	tiff, err := setTIFFDates(oldTIFF, stamp)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNeedsExifTool, err)
	}
	header, packet := xmpHeader, newXMP(stamp)
	if len(xmp) == 1 {
		var old []byte
		if header, old, err = splitXMP(xmp[0].content); err != nil {
			return nil, err
		}
		if packet, err = setXMPDate(string(old), stamp); err != nil {
			return nil, err
		}
	}

	// Both go straight after the header, where a reader finds them without
	// going through the image data. Neither has to be anywhere in particular.
	out := make([]byte, 0, len(data)+len(tiff)+len(packet)+64)
	out = append(out, data[:chunks[0].end]...)
	out = appendPNGChunk(out, "eXIf", tiff)
	out = appendPNGChunk(out, "iTXt", header, []byte(packet))
	replaced := slices.Concat(exif, xmp)
	for _, chunk := range chunks[1:] {
		if !slices.ContainsFunc(replaced, func(old pngChunk) bool { return old.start == chunk.start }) {
			out = append(out, data[chunk.start:chunk.end]...)
		}
	}
	return append(out, data[chunks[len(chunks)-1].end:]...), nil
}

// splitXMP separates an iTXt chunk's XMP from the fields before it.
func splitXMP(content []byte) (header, packet []byte, err error) {
	at := len(xmpKeyword) + 1
	if len(content) < at+2 {
		return nil, nil, fmt.Errorf("malformed XMP: %w", errNeedsExifTool)
	}
	if content[at] != 0 {
		return nil, nil, fmt.Errorf("compressed XMP: %w", errNeedsExifTool)
	}
	at += 2
	for range 2 { // the language and the translated keyword
		end := bytes.IndexByte(content[at:], 0)
		if end < 0 {
			return nil, nil, fmt.Errorf("malformed XMP: %w", errNeedsExifTool)
		}
		at += end + 1
	}
	return content[:at], content[at:], nil
}

// xmpDate is a capture date as XMP writes it. Like the EXIF date, it is the
// wall-clock time, with no zone.
func xmpDate(stamp time.Time) string {
	return stamp.Format("2006-01-02T15:04:05")
}

func xmpDescription(about string, stamp time.Time) string {
	return `<rdf:Description rdf:about=` + about + ` xmlns:exif="` + exifXMLSpace + `">` +
		`<exif:DateTimeOriginal>` + xmpDate(stamp) + `</exif:DateTimeOriginal></rdf:Description>`
}

func newXMP(stamp time.Time) string {
	return "<?xpacket begin=\"\ufeff\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n" +
		`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		xmpDescription(`""`, stamp) + "</rdf:RDF></x:xmpmeta>\n" + `<?xpacket end="w"?>`
}

// setXMPDate sets DateTimeOriginal in existing XMP, adding it if it is not
// there, and leaves the rest as it is.
func setXMPDate(packet string, stamp time.Time) (string, error) {
	const property, end = "DateTimeOriginal", "</rdf:RDF>"
	found := len(xmpDateAttr.FindAllString(packet, -1)) + len(xmpDateElement.FindAllString(packet, -1))
	switch {
	case found == 1:
		value := "${1}" + xmpDate(stamp) + "${3}"
		return xmpDateElement.ReplaceAllString(xmpDateAttr.ReplaceAllString(packet, value), value), nil
	case found > 1 || strings.Contains(packet, property) || strings.Count(packet, end) != 1:
		return "", fmt.Errorf("XMP in an unexpected form: %w", errNeedsExifTool)
	}
	// Every description in a packet is about the same thing, usually "".
	about := `""`
	if match := xmpAbout.FindStringSubmatch(packet); match != nil {
		about = match[1]
	}
	return strings.Replace(packet, end, xmpDescription(about, stamp)+end, 1), nil
}
