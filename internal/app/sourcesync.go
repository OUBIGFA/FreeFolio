package app

import (
	"sort"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

// sourceScrollSync keeps the two panes of the source split at one place:
// the pane the reader scrolls leads, the other follows. Places are matched
// block by block: the top-level block at the top of each pane and how far
// into it the top is, so long blocks and tall images stay aligned.
type sourceScrollSync struct {
	// lines holds the source line each preview block starts on, in block
	// order, with the first at 0 so both pane tops meet; total is the
	// source's line count. nil until mapped for the preview's text.
	lines []float32
	total float32
	// srcY and prevY are the scroll offsets the panes had after the last
	// sync; a pane whose offset differs has been scrolled since and leads.
	srcY, prevY float32
	// lead makes the source lead on the next sync, as after the preview is
	// rebuilt.
	lead bool
}

// syncTolerance is how far a pane may drift, in DIPs, before it counts as
// scrolled. It absorbs rounding by the scroll containers.
const syncTolerance = 0.5

// syncSourceScroll moves the follower pane of the source split to the
// leader's place. It runs before the panes are built, so both draw at the
// matched offsets in the same frame.
func (d *document) syncSourceScroll() {
	ed, s := d.sourcePreviewEd, &d.sourceSync
	// While typed edits wait for the debounce the preview shows older text
	// than the source: matching them would jump. The rebuild syncs again.
	if ed == nil || d.sourcePreviewDirty || d.sourceLines.Count() == 0 {
		return
	}
	if s.lines == nil {
		s.lines = sourceBlockLines(d.sourcePreviewText, editor.MarkdownBlockSourceOffsets(ed.Doc, d.sourcePreviewText))
		s.total = float32(1 + strings.Count(d.sourcePreviewText, "\n"))
	}
	src, prev := &d.previewScroll, &ed.Scroll
	switch {
	case s.lead || abs32Doc(src.Y-s.srcY) > syncTolerance:
		y, ok := s.previewY(ed, &d.sourceLines, src)
		if !ok {
			// The preview is not laid out yet: lead again next frame.
			s.lead = true
			return
		}
		prev.Y = y
	case abs32Doc(prev.Y-s.prevY) > syncTolerance:
		src.Y = s.sourceY(ed, &d.sourceLines, src)
	default:
		return
	}
	s.lead = false
	s.srcY, s.prevY = src.Y, prev.Y
}

// previewY is the preview offset matching the source scrolled to src.
func (s *sourceScrollSync) previewY(ed *editor.Editor, lines *ui.TextLines, src *ui.ScrollState) (float32, bool) {
	if src.MaxY > 0 && src.Y >= src.MaxY-syncTolerance {
		// Both ends meet, though the panes differ in height.
		_, _, ok := ed.BlockAtY(0)
		return ed.Scroll.MaxY, ok
	}
	if len(s.lines) == 0 {
		return 0, true
	}
	line := sourceLineAt(lines, src.Y)
	k := max(0, sort.Search(len(s.lines), func(i int) bool { return s.lines[i] > line })-1)
	start, end := s.blockLines(k)
	frac := float32(0)
	if end > start {
		frac = (line - start) / (end - start)
	}
	y, ok := ed.BlockY(k, frac)
	return min(max(y, 0), max(ed.Scroll.MaxY, 0)), ok
}

// sourceY is the source offset matching the preview's current offset.
func (s *sourceScrollSync) sourceY(ed *editor.Editor, lines *ui.TextLines, src *ui.ScrollState) float32 {
	if ed.Scroll.MaxY > 0 && ed.Scroll.Y >= ed.Scroll.MaxY-syncTolerance {
		return src.MaxY
	}
	k, frac, ok := ed.BlockAtY(ed.Scroll.Y)
	if !ok || k >= len(s.lines) {
		return src.Y
	}
	start, end := s.blockLines(k)
	return min(max(sourceLineY(lines, start+frac*(end-start)), 0), max(src.MaxY, 0))
}

// blockLines is the source line span of preview block k.
func (s *sourceScrollSync) blockLines(k int) (start, end float32) {
	start, end = s.lines[k], s.total
	if k+1 < len(s.lines) {
		end = s.lines[k+1]
	}
	return start, end
}

// sourceBlockLines turns the rune offsets where blocks start into the lines
// they start on. The first block starts at line 0 so that frontmatter or
// blank lines above it scroll with it, as the preview's top margin does.
func sourceBlockLines(text string, offsets []int) []float32 {
	lines := make([]float32, len(offsets))
	line, r, k := 0, 0, 0
	for _, ch := range text {
		for k < len(offsets) && offsets[k] <= r {
			lines[k] = float32(line)
			k++
		}
		if ch == '\n' {
			line++
		}
		r++
	}
	for ; k < len(offsets); k++ {
		lines[k] = float32(line)
	}
	if len(lines) > 0 {
		lines[0] = 0
	}
	return lines
}

// sourceLineAt is the line at content y of the source, with the share of
// that line above y as its fraction: wrapped lines scroll smoothly.
func sourceLineAt(lines *ui.TextLines, y float32) float32 {
	i := lines.At(y)
	top := lines.Top(i)
	h := lines.Top(i+1) - top
	if h <= 0 {
		return float32(i)
	}
	return float32(i) + min(max((y-top)/h, 0), 1)
}

// sourceLineY is the content y of a fractional line, as sourceLineAt gives.
func sourceLineY(lines *ui.TextLines, line float32) float32 {
	i := int(line)
	top := lines.Top(i)
	return top + (line-float32(i))*(lines.Top(i+1)-top)
}
