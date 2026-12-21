package scraper

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
)

// The Activities feed draws each day's date, such as 2026-12-18, onto the
// screen above the day's first post, so the UI dump does not have it. The
// date is read from a screenshot instead: the band is cut into characters at
// the blank columns between them, and each character is scaled to a small
// grid and compared with the templates below, which were taken from the app.

const (
	glyphCols = 10
	glyphRows = 14
	// darkLevel is the brightness, 0-255, below which a pixel is text: the
	// date is black on a light grey band.
	darkLevel = 128
	// glyphMismatch is the largest share of grid cells a character may
	// differ from its template by.
	glyphMismatch = 0.18
)

// glyphTemplate is one character as scaled by glyphCells, with the width to
// height ratio of its ink, which tells a hyphen or a one from other digits.
type glyphTemplate struct {
	char   byte
	aspect float64
	cells  [glyphRows][glyphCols]bool
}

var glyphTemplates = parseGlyphTemplates()

// glyph is one character's ink cut out of the band.
type glyph struct {
	bounds image.Rectangle
	dark   func(x, y int) bool
}

// readBandDate reads the date drawn in band, a YYYY-MM-DD in the feed's date
// band, from a screenshot.
func readBandDate(img image.Image, band image.Rectangle) (time.Time, error) {
	text, err := readBandText(img, band)
	if err != nil {
		return time.Time{}, err
	}
	location, err := singapore()
	if err != nil {
		return time.Time{}, err
	}
	date, err := time.ParseInLocation("2006-01-02", text, location)
	if err != nil || date.Format("2006-01-02") != text {
		return time.Time{}, fmt.Errorf("the feed's date band reads %q, not a YYYY-MM-DD date", text)
	}
	return date, nil
}

// readBandText reads the characters drawn in band.
func readBandText(img image.Image, band image.Rectangle) (string, error) {
	band = band.Intersect(img.Bounds())
	if band.Empty() {
		return "", errors.New("the feed's date band is off the screenshot")
	}
	glyphs := cutGlyphs(img, band)
	if len(glyphs) == 0 {
		return "", errors.New("the feed's date band has no text")
	}
	var text strings.Builder
	for _, g := range glyphs {
		char, err := matchGlyph(g)
		if err != nil {
			return "", fmt.Errorf("character %d of the feed's date band: %w", text.Len()+1, err)
		}
		text.WriteByte(char)
	}
	return text.String(), nil
}

// cutGlyphs splits the dark ink in band into characters at blank columns,
// left to right, each trimmed to its ink.
func cutGlyphs(img image.Image, band image.Rectangle) []glyph {
	dark := func(x, y int) bool {
		r, g, b, _ := img.At(x, y).RGBA()
		// Rec. 601 luma on 16-bit channels, scaled to 0-255.
		return (299*r+587*g+114*b)/1000>>8 < darkLevel
	}
	columnInk := func(x int) bool {
		for y := band.Min.Y; y < band.Max.Y; y++ {
			if dark(x, y) {
				return true
			}
		}
		return false
	}
	var glyphs []glyph
	for x := band.Min.X; x < band.Max.X; {
		if !columnInk(x) {
			x++
			continue
		}
		start := x
		for x < band.Max.X && columnInk(x) {
			x++
		}
		top, bottom := band.Max.Y, band.Min.Y
		for y := band.Min.Y; y < band.Max.Y; y++ {
			for cx := start; cx < x; cx++ {
				if dark(cx, y) {
					top, bottom = min(top, y), max(bottom, y+1)
					break
				}
			}
		}
		glyphs = append(glyphs, glyph{bounds: image.Rect(start, top, x, bottom), dark: dark})
	}
	return glyphs
}

// glyphCells scales a character's ink to the template grid: a cell is set
// when at least a third of the pixels it covers are dark.
func glyphCells(g glyph) [glyphRows][glyphCols]bool {
	var cells [glyphRows][glyphCols]bool
	w, h := g.bounds.Dx(), g.bounds.Dy()
	for row := 0; row < glyphRows; row++ {
		y0, y1 := g.bounds.Min.Y+row*h/glyphRows, g.bounds.Min.Y+(row+1)*h/glyphRows
		if y1 == y0 {
			y1 = y0 + 1
		}
		for col := 0; col < glyphCols; col++ {
			x0, x1 := g.bounds.Min.X+col*w/glyphCols, g.bounds.Min.X+(col+1)*w/glyphCols
			if x1 == x0 {
				x1 = x0 + 1
			}
			inked, total := 0, 0
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					total++
					if g.dark(x, y) {
						inked++
					}
				}
			}
			cells[row][col] = inked*3 >= total
		}
	}
	return cells
}

func glyphAspect(bounds image.Rectangle) float64 {
	return float64(bounds.Dx()) / float64(bounds.Dy())
}

// matchGlyph names a character by the template it differs least from, among
// those of a similar shape.
func matchGlyph(g glyph) (byte, error) {
	if g.bounds.Dx() < 2 || g.bounds.Dy() < 2 {
		return 0, fmt.Errorf("a mark of %dx%d pixels is too small to read", g.bounds.Dx(), g.bounds.Dy())
	}
	cells := glyphCells(g)
	aspect := glyphAspect(g.bounds)
	best, bestScore := byte(0), 2.0
	for _, template := range glyphTemplates {
		if aspect < template.aspect*0.7 || aspect > template.aspect*1.4 {
			continue
		}
		differ := 0
		for row := range cells {
			for col := range cells[row] {
				if cells[row][col] != template.cells[row][col] {
					differ++
				}
			}
		}
		if score := float64(differ) / (glyphRows * glyphCols); score < bestScore {
			best, bestScore = template.char, score
		}
	}
	if best == 0 || bestScore > glyphMismatch {
		return 0, errors.New("it matches no digit")
	}
	return best, nil
}

// parseGlyphTemplates reads glyphArt: for each character, a header line of
// the character and its aspect, then glyphRows rows of # for ink.
func parseGlyphTemplates() []glyphTemplate {
	if strings.TrimSpace(glyphArt) == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(glyphArt), "\n")
	var templates []glyphTemplate
	for i := 0; i < len(lines); {
		var template glyphTemplate
		var char string
		if _, err := fmt.Sscanf(strings.TrimSpace(lines[i]), "%s %g", &char, &template.aspect); err != nil || len(char) != 1 {
			panic(fmt.Sprintf("glyph template header %q", lines[i]))
		}
		template.char = char[0]
		for row := 0; row < glyphRows; row++ {
			line := strings.TrimSpace(lines[i+1+row])
			if len(line) != glyphCols {
				panic(fmt.Sprintf("glyph template %q row %d is %q", char, row, line))
			}
			for col := range line {
				template.cells[row][col] = line[col] == '#'
			}
		}
		templates = append(templates, template)
		i += 1 + glyphRows
	}
	return templates
}
