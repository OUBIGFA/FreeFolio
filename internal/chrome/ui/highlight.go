package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TextHighlight is one continuous background on a visual line. Both the
// screen painter and the PDF writer use these unscaled layout coordinates.
type TextHighlight struct {
	Rect   Rect
	Color  Color
	Radius float32
}

func (l *TextLayout) Highlights() []TextHighlight { return l.highlights }

// A line can contain a tall image or several typefaces. Center each highlight
// on the glyphs it covers, independent of line leading and neighboring runs.
func (l *TextLayout) layoutHighlights(spans []Span) {
	colors := make([]Color, len(l.layout.Runes))
	at := 0
	for _, sp := range spans {
		end := at + utf8.RuneCountInString(sp.Text)
		if sp.Highlight.A != 0 {
			for i := at; i < end; i++ {
				colors[i] = sp.Highlight
			}
		}
		at = end
	}
	for lineIndex, line := range l.layout.Lines {
		var color Color
		var left, right, top, bottom, size float32
		var hasInk bool
		flush := func() {
			if color.A == 0 || right <= left {
				return
			}
			const radius = 2
			center := (top + bottom) / 2
			half := max((bottom-top)/2+size*.12, size*.57)
			// Keep the padding between wrapped lines out of the next line.
			if lineIndex > 0 {
				half = min(half, center-line.Y)
			}
			if lineIndex+1 < len(l.layout.Lines) {
				half = min(half, line.Y+line.Height-center)
			}
			half = max(half, (bottom-top)/2)
			l.highlights = append(l.highlights, TextHighlight{
				Rect:  Rect{X: left - radius, Y: center - half, W: right - left + 2*radius, H: 2 * half},
				Color: color, Radius: radius,
			})
		}
		for _, g := range line.Glyphs {
			var next Color
			if !g.Object && g.Cluster >= 0 && g.Cluster < len(colors) {
				next = colors[g.Cluster]
			}
			if next != color {
				flush()
				color, left, right, hasInk = next, g.X, g.X, false
			}
			if color.A == 0 {
				continue
			}
			left, right = min(left, g.X), max(right, g.X+g.Advance)
			// Whitespace extends the fill, but only sets its height if
			// the entire highlighted run consists of spaces.
			r := l.layout.Runes[g.Cluster]
			blank := unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
			if blank && hasInk {
				continue
			}
			var capH, xH, depth float32
			if g.Font != nil {
				capH, xH, depth = g.Font.CapHeight, g.Font.XHeight, g.Font.Descent
			}
			a, b := glyphVerticalBounds(r, g.Size, capH, xH, depth)
			if !hasInk {
				top, bottom, size = g.Y-a, g.Y+b, g.Size
				hasInk = !blank
				continue
			}
			top, bottom = min(top, g.Y-a), max(bottom, g.Y+b)
			size = max(size, g.Size)
		}
		flush()
	}
}

// Font ascent includes the room for accents. Use the actual cap and x
// heights for Latin text and the full em for ideographs.
func glyphVerticalBounds(r rune, size, capH, xH, descent float32) (above, below float32) {
	if capH <= 0 {
		capH = .7 * size
	}
	if unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) {
		above = capH
		if r >= 'a' && r <= 'z' {
			if strings.ContainsRune("bdfhijklt", r) && descent > 0 {
				above = max(above, size-descent)
			} else if xH > 0 {
				above = xH
			}
			if strings.ContainsRune("gjpqy", r) {
				below = min(descent, max(0, size-capH))
			}
		}
		return above, below
	}
	// A CJK font can report Latin capitals much taller than the optical
	// center of its square characters.
	axis := min(capH/2, size*.35)
	return size/2 + axis, size/2 - axis
}
