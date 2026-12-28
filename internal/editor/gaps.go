package editor

import (
	"sort"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Before any non-blank leading block, between any two adjacent non-blank
// top-level blocks, or after a closed block that ends the document, hovering
// the seam shows a subtle insertion line and clicking inserts an empty
// paragraph right there.

// gap is a place for a new paragraph before the top-level block at index
// (len for the end of the document); end tells the two looks apart.
type gap struct {
	index int
	rect  ui.Rect
	end   bool
}

// closed reports a block that typing does not continue past.
func closed(b *document.Block) bool {
	switch b.Kind {
	case "code", "raw", "math", "table", "columns", "image", "rule", "callout":
		return true
	case "paragraph":
		return isNoteSectionEmbed(b)
	}
	return false
}

// isBlankParagraph reports a plain empty paragraph that already serves as a
// blank line between neighboring blocks.
func isBlankParagraph(b *document.Block) bool {
	return b != nil && b.Kind == "paragraph" && len(b.Children) == 0 && !isNoteSectionEmbed(b) && b.Text() == ""
}

// prevGapSpace is the visual vertical whitespace below block b before the
// next top-level block's layout top.
func (e *Editor) prevGapSpace(b *document.Block) float32 {
	z := e.zoomFactor()
	switch b.Kind {
	case "paragraph":
		if isNoteSectionEmbed(b) {
			return 8 * z
		}
		baseSize := float32(16)
		if e.readingSize >= 12 && e.readingSize <= 28 {
			baseSize = e.readingSize
		}
		return baseSize * z
	case "heading":
		if b.Level == 1 && len(e.Doc.Blocks) > 0 && e.Doc.Blocks[0].ID == b.ID {
			return 22 * z
		}
		if b.Level == 1 {
			return 10 * z
		}
		return 8 * z
	case "table":
		return 22
	case "image":
		return 18
	case "columns":
		return 12
	case "rule":
		return 8*z + 8
	case "math":
		return mathMargin
	case "raw":
		if isDatabaseBlock(b) {
			return dbMargin + 8*z
		}
		return 8 * z
	case "code":
		if isMermaidBlock(b) {
			return mermaidMargin + 8*z
		}
		if isWhiteboardBlock(b) {
			return 16
		}
		return 8 * z
	default:
		return 8 * z
	}
}

// nextGapSpace is the visual vertical whitespace above block b's ink or
// interactive controls after its layout top. Tables return 0 so gaps stay
// clear of their column bars and boundary "+" pins above the grid.
func (e *Editor) nextGapSpace(b *document.Block) float32 {
	z := e.zoomFactor()
	switch b.Kind {
	case "heading":
		if b.Level == 1 && len(e.Doc.Blocks) > 0 && e.Doc.Blocks[0].ID == b.ID {
			return 0
		}
		level := min(6, max(1, b.Level))
		return []float32{26, 22, 20, 18, 18, 16}[level-1] * z
	case "footnote":
		return 12 * z
	case "image":
		return 16
	case "rule":
		return 8
	case "math":
		return mathMargin
	case "raw":
		if isDatabaseBlock(b) {
			return dbMargin
		}
		return 0
	case "code":
		if isMermaidBlock(b) {
			return mermaidMargin
		}
		if isWhiteboardBlock(b) {
			return 8
		}
		return 0
	default:
		return 0
	}
}

// canGapBetween reports whether two adjacent visible top-level blocks should
// offer a quick-insert gap between them. Folded headings are excluded so a
// click never inserts a paragraph that immediately disappears into the fold.
func canGapBetween(prev, next *document.Block, prevIndex, nextIndex int) bool {
	if prev == nil || next == nil || nextIndex != prevIndex+1 {
		return false
	}
	if prev.Folded && prev.Kind == "heading" {
		return false
	}
	if isBlankParagraph(prev) || isBlankParagraph(next) {
		return false
	}
	return true
}

// gapRectBetween places the hover/click strip inside the open whitespace band
// between prev and next with breathing room so clicks on text lines never
// accidentally trigger an insertion.
func (e *Editor) gapRectBetween(prev, next *document.Block, seam, x, w float32) ui.Rect {
	above := e.prevGapSpace(prev)
	below := e.nextGapSpace(next)
	if prev.Kind != "footnote" && next.Kind == "footnote" && e.footnoteSectionTop > 0 {
		seam = e.footnoteSectionTop - 40
		below = 12
	}
	space := above + below
	center := seam + (below-above)/2
	pad := min(float32(3), max(float32(1), (space-6)/2))
	h := min(float32(22), max(float32(6), space-2*pad))
	return ui.Rect{X: x, Y: center - h/2, W: w, H: h}
}

func (e *Editor) topGap(x, w float32) (gap, bool) {
	if len(e.handles) == 0 || len(e.Doc.Blocks) == 0 {
		return gap{}, false
	}
	first := *e.indexedHandle(0)
	if first.index != 0 || first.top < 10 {
		return gap{}, false
	}
	b := e.Doc.Blocks[0]
	if b == nil || b.ID != first.id || isBlankParagraph(b) {
		return gap{}, false
	}
	// Keep the top strip below header hover buttons (y=12..40 when pageTop=48)
	// while sharing any top whitespace above the first block's ink.
	above := min(float32(8), first.top-2)
	below := e.nextGapSpace(b)
	space := above + below
	center := first.top + (below-above)/2
	pad := min(float32(3), max(float32(1), (space-6)/2))
	h := min(float32(22), max(float32(6), space-2*pad))
	return gap{index: 0, rect: ui.Rect{X: x, Y: center - h/2, W: w, H: h}}, true
}

func (e *Editor) endGap(x, w float32) (gap, bool) {
	if len(e.handles) == 0 || len(e.Doc.Blocks) == 0 {
		return gap{}, false
	}
	last := *e.indexedHandle(len(e.handles) - 1)
	if last.index != len(e.Doc.Blocks)-1 {
		return gap{}, false
	}
	b := e.Doc.Blocks[last.index]
	if b == nil || b.ID != last.id || !closed(b) || b.Kind == "footnote" {
		return gap{}, false
	}
	return gap{index: len(e.Doc.Blocks), rect: ui.Rect{X: x, Y: e.contentEnd + 6, W: w, H: 30}, end: true}, true
}

// gaps are the places a click adds a paragraph: before a non-blank leading
// block, between any two adjacent non-blank blocks, and below a closing closed
// block.
func (e *Editor) gaps() []gap {
	if e.ReadOnly || e.printing {
		return nil
	}
	blocks := e.Doc.Blocks
	at := func(h blockHandle) *document.Block {
		if h.index < 0 || h.index >= len(blocks) || blocks[h.index].ID != h.id {
			return nil
		}
		return blocks[h.index]
	}
	x, w := e.padding, e.bodyWidth()
	var out []gap
	if g, ok := e.topGap(x, w); ok {
		out = append(out, g)
	}
	for j := 0; j < len(e.handles); j++ {
		h := *e.indexedHandle(j)
		b := at(h)
		if b == nil {
			continue
		}
		if j+1 < len(e.handles) {
			next := *e.indexedHandle(j + 1)
			if nb := at(next); canGapBetween(b, nb, h.index, next.index) {
				out = append(out, gap{index: next.index, rect: e.gapRectBetween(b, nb, next.top, x, w)})
			}
		}
	}
	if g, ok := e.endGap(x, w); ok {
		out = append(out, g)
	}
	return out
}

// gapAt is the gap at a point of the page.
func (e *Editor) gapAt(px, py float32) (gap, bool) {
	if e.ReadOnly || e.printing || len(e.handles) == 0 {
		return gap{}, false
	}
	x, w := e.padding, e.bodyWidth()
	if px < x || px > x+w {
		return gap{}, false
	}
	if e.inInlineMathPopover(px, py) || e.controlAt(px, py) != nil {
		return gap{}, false
	}
	blocks := e.Doc.Blocks
	at := func(h blockHandle) *document.Block {
		if h.index < 0 || h.index >= len(blocks) || blocks[h.index].ID != h.id {
			return nil
		}
		return blocks[h.index]
	}
	if g, ok := e.topGap(x, w); ok && py >= g.rect.Y && py <= g.rect.Y+g.rect.H {
		return g, true
	}
	if g, ok := e.endGap(x, w); ok && py >= g.rect.Y && py <= g.rect.Y+g.rect.H {
		return g, true
	}
	idx := sort.Search(len(e.handles), func(i int) bool { return e.indexedHandle(i).top > py })
	for _, k := range []int{idx - 1, idx} {
		if k <= 0 || k >= len(e.handles) {
			continue
		}
		h := *e.indexedHandle(k - 1)
		next := *e.indexedHandle(k)
		b, nb := at(h), at(next)
		if !canGapBetween(b, nb, h.index, next.index) {
			continue
		}
		rect := e.gapRectBetween(b, nb, next.top, x, w)
		if py >= rect.Y && py <= rect.Y+rect.H {
			return gap{index: next.index, rect: rect}, true
		}
	}
	return gap{}, false
}

// hoveredGap is the gap under the pointer.
func (e *Editor) hoveredGap() (gap, bool) {
	if !e.pointerInside || e.selecting() || e.dragID != "" || e.resizing != nil ||
		e.blocks.marquee || e.codeBarDrag != "" || e.tableDrag.active || e.tableColDrag.active || e.tableWidthDrag.id != "" {
		return gap{}, false
	}
	return e.gapAt(e.pointer.X, e.pointer.Y)
}

// fillGap adds an empty paragraph in a gap and puts the caret in it, as
// one step of the history.
func (e *Editor) fillGap(g gap) {
	e.UnmarkText()
	e.Engine.InsertAt(g.index, document.NewBlock("paragraph", ""))
	e.sync()
	e.RequestFocus, e.reveal, e.vertical = true, true, false
}

// paintGap shows the gap under the pointer: a line where the paragraph
// would go between two blocks, a row saying so at the end of the document.
func (e *Editor) paintGap(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	g, ok := e.hoveredGap()
	if !ok {
		return
	}
	r := g.rect
	r.X += bounds.X
	r.Y += bounds.Y
	if !g.end {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 1, W: r.W, H: 2}, t.Accent.Alpha(.6), 1)
		return
	}
	p.Fill(r, e.page.Hover, 6)
	p.Icon(iconPlus, ui.Rect{X: r.X + 10, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, e.page.Caption)
	span := ui.Span{Text: i18n.T("点击添加段落"), Size: 14, Color: e.page.Caption}
	_, h := p.MeasureText(0, span)
	p.RichText(r.X+32, r.Y+(r.H-h)/2, 0, span)
}
