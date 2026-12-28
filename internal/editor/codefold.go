package editor

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// A code block taller than codeFoldLines lines shows only its first
// codeFoldLines lines of height until the reader opens it; the fold never
// changes the Markdown, and the host keeps the blocks opened by hand
// (CodeFolds). Lines count as they
// show: a prompt of a few long lines that wrap stands as tall as many
// short ones, so the height the block lays out to decides, not its
// newlines. Its toggle sits in a lane of its own at the foot of the block,
// open or folded, so it never covers the code; folding goes back to the
// block's top.
const codeFoldLines = 15

// A foldable code block keeps a lane of its own below its text for the
// toggle, so the toggle never covers code, even a last line that runs the
// block's full width: the toggle stands codeFoldMargin above the block's
// foot and as far below its last line.
const (
	codeFoldButtonH  = 24
	codeFoldMargin   = 12
	codeFoldIconSize = 14
	// Solar's alt-arrow-down/up paths span x=5..19 in a 24x24 viewBox,
	// leaving ~4.25/24 of horizontal padding on each side of the icon box.
	codeFoldIconInset = float32(2.5)
	codeFoldIconGap   = float32(4)
	codeFoldPadX      = float32(12)
	codeFoldMinW      = float32(72)
	// codeFoldLane is the height a foldable block adds to the code box's
	// bottom padding (26, blockMetrics) to hold the toggle and its margins.
	codeFoldLane = codeFoldButtonH + 2*codeFoldMargin - 26
)

var codeFoldFont = ui.Font{Family: "system-ui", Size: 12}

// codeFoldContent returns the icon and label for a foldable code block's toggle.
func codeFoldContent(d decoration) (*ui.SVG, string) {
	if !d.folded {
		return iconChevronUp, i18n.T("收起")
	}
	return iconChevron, fmt.Sprintf(i18n.T("展开 %d 行"), d.lines)
}

// compositeOver blends fg over bg using Porter-Duff source-over compositing.
func compositeOver(bg, fg ui.Color) ui.Color {
	if fg.A == 0 {
		return bg
	}
	if fg.A == 255 || bg.A == 0 {
		return fg
	}
	fa := float32(fg.A) / 255
	ba := float32(bg.A) / 255
	outA := fa + ba*(1-fa)
	if outA <= 0 {
		return ui.Transparent
	}
	blend := func(bc, fc uint8) uint8 {
		v := (float32(fc)*fa + float32(bc)*ba*(1-fa)) / outA
		return uint8(math.Round(float64(min(max(v, 0), 255))))
	}
	return ui.Color{
		R: blend(bg.R, fg.R),
		G: blend(bg.G, fg.G),
		B: blend(bg.B, fg.B),
		A: uint8(math.Round(float64(min(max(outA*255, 0), 255)))),
	}
}

// codeLines is how many lines the code block b holds, counting no further
// than limit.
func codeLines(b *document.Block, limit int) int {
	n := 1
	for _, r := range b.Runs {
		n += strings.Count(r.Text, "\n")
		if n > limit {
			return n
		}
	}
	return n
}

// codeFoldable reports whether code block b is tall enough to fold, as
// its last layout measured it. Printing and Mermaid diagrams show whole.
func (e *Editor) codeFoldable(b *document.Block) bool {
	return b != nil && b.Kind == "code" && !e.printing && !isMermaidBlock(b) && e.codeTall[b.ID]
}

// measureCodeFold records whether code block b, whose text is textH tall
// as laid out or estimated at the current width, stands taller than the
// fold. More newlines than the fold shows always count, so an estimate
// that comes short of a long block still folds it.
func (e *Editor) measureCodeFold(b *document.Block, textH float32, font ui.Font) {
	tall := textH > foldedCodeHeight(font)+0.5 || codeLines(b, codeFoldLines) > codeFoldLines
	if tall == e.codeTall[b.ID] {
		return
	}
	if e.codeTall == nil {
		e.codeTall = map[string]bool{}
	}
	if tall {
		e.codeTall[b.ID] = true
	} else {
		delete(e.codeTall, b.ID)
	}
}

// codeFolded reports whether code block b shows only its first lines.
func (e *Editor) codeFolded(b *document.Block) bool {
	return e.codeFoldable(b) && !e.codeOpen[b.ID]
}

// codeFit is how block b stands under its fold, decided once by fitCode
// for every path that sets a block's height (the full layout, an estimate
// offscreen, a block shaped as it scrolls in) so the row's height, its
// clip and its toggle's label never disagree.
type codeFit struct {
	foldable bool
	folded   bool
	textH    float32 // the text's height shown
	foldH    float32 // the height the folded text keeps; 0 open
	lane     float32 // the room added below the text for the toggle
	lines    int
}

// fitCode measures block b, whose text lays out textH tall, against the
// fold. Other blocks keep textH.
func (e *Editor) fitCode(b *document.Block, textH float32, font ui.Font) codeFit {
	f := codeFit{textH: textH}
	if b.Kind != "code" {
		return f
	}
	e.measureCodeFold(b, textH, font)
	if !e.codeFoldable(b) {
		return f
	}
	f.foldable, f.lane, f.lines = true, codeFoldLane, codeLines(b, 1<<30)
	if e.codeFolded(b) {
		f.folded, f.foldH = true, foldedCodeHeight(font)
		f.textH = min(textH, f.foldH)
	}
	return f
}

// mark gives code block b's decoration the fit's fold.
func (f codeFit) mark(d *decoration, b *document.Block) {
	if b.Kind == "code" {
		d.foldable, d.folded, d.lines = f.foldable, f.folded, f.lines
	}
}

// foldedCodeHeight is the height a folded code block's text keeps.
func foldedCodeHeight(font ui.Font) float32 {
	return codeFoldLines * font.Size * font.LineHeight
}

// ToggleCodeFold opens a folded code block or folds an open one. Folding
// with the caret in the part going out of sight brings the caret to the
// block's start, which would otherwise open it again at once.
func (e *Editor) ToggleCodeFold(id string) {
	b := e.blockByID(id)
	if !e.codeFoldable(b) {
		return
	}
	if e.codeOpen[id] {
		delete(e.codeOpen, id)
		delete(e.codeKept, id)
		if leaf := e.Engine.LeafAt(e.Caret); leaf.Block.ID == id {
			e.SetSelection(leaf.Start, leaf.Start)
		}
		// Folded from below its top, as from the toggle at its foot, the
		// block would shrink out of sight above: go back to its top.
		if idx, ok := e.rowIDs[id]; ok {
			if top := e.indexedRow(idx).rect.Y; top < e.Scroll.Y {
				e.scrollGlide = scrollGlideState{}
				e.Scroll.Y = max(0, top-48)
			}
		}
	} else {
		if e.codeOpen == nil {
			e.codeOpen = map[string]bool{}
		}
		e.codeOpen[id] = true
		if e.codeKept == nil {
			e.codeKept = map[string]bool{}
		}
		e.codeKept[id] = true
	}
	e.ready = false
	if keys, ok := e.CodeFoldKeys(); ok && e.setCodeFolds != nil {
		e.setCodeFolds(keys)
	}
}

// CodeKey identifies a code block by its language and text, which outlast
// the block IDs a Markdown file gets anew each time it is read.
func CodeKey(b *document.Block) string {
	h := fnv.New64a()
	h.Write([]byte(b.Language))
	h.Write([]byte{0})
	for _, r := range b.Runs {
		h.Write([]byte(r.Text))
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// CodeFoldKeys are the keys of the code blocks the reader opened by hand,
// as their text stands now, sorted. They are known once the blocks kept
// open last time were restored (CodeFolds).
func (e *Editor) CodeFoldKeys() ([]string, bool) {
	if !e.codeRestored {
		return nil, false
	}
	var keys []string
	for id := range e.codeKept {
		if b := e.blockByID(id); b != nil && b.Kind == "code" {
			keys = append(keys, CodeKey(b))
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys), true
}

// restoreCodeFolds opens, once, the code blocks the host kept as opened
// by hand.
func (e *Editor) restoreCodeFolds() {
	if e.codeRestored || e.codeFolds == nil {
		return
	}
	e.codeRestored = true
	keys := e.codeFolds()
	if len(keys) == 0 {
		return
	}
	var walk func([]*document.Block)
	walk = func(blocks []*document.Block) {
		for _, b := range blocks {
			if b.Kind == "code" && slices.Contains(keys, CodeKey(b)) {
				if e.codeOpen == nil {
					e.codeOpen = map[string]bool{}
				}
				if e.codeKept == nil {
					e.codeKept = map[string]bool{}
				}
				e.codeOpen[b.ID], e.codeKept[b.ID] = true, true
				e.ready = false
			}
			walk(b.Children)
		}
	}
	walk(e.Doc.Blocks)
}

// openCodeAtCaret opens the folded code block b when the caret, at local
// in its layout, is in the part out of sight, as while typing past the
// last line shown or stepping down into it.
func (e *Editor) openCodeAtCaret(b *document.Block, laid *textLayout, local int, font ui.Font) {
	if laid == nil || !e.codeFolded(b) {
		return
	}
	if c := laid.Caret(local); c.Y+c.H > foldedCodeHeight(font)+0.5 {
		if e.codeOpen == nil {
			e.codeOpen = map[string]bool{}
		}
		e.codeOpen[b.ID] = true
	}
}

// openFoldAtCaret opens the folded code block holding the caret when the
// caret moved, without an edit, into its part out of sight, as by the
// arrow keys or find; the layout then runs again.
func (e *Editor) openFoldAtCaret() {
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block == nil || leaf.Block.Kind != "code" {
		return
	}
	idx, ok := e.rowIDs[leaf.Block.ID]
	if !ok {
		return
	}
	r := e.indexedRow(idx)
	if r.layout == nil || r.foldH == 0 {
		return
	}
	if c := r.layout.Caret(e.Caret - leaf.Start); c.Y+c.H > r.foldH+0.5 {
		if e.codeOpen == nil {
			e.codeOpen = map[string]bool{}
		}
		e.codeOpen[leaf.Block.ID] = true
		e.ready = false
	}
}

// codeFoldMetrics computes the toggle's shaped label layout, visual content
// width (trimmed for the chevron SVG's horizontal inset), and pill width.
func codeFoldMetrics(d decoration) (*ui.SVG, *ui.TextLayout, float32, float32) {
	icon, label := codeFoldContent(d)
	layout := ui.ShapeText(label, codeFoldFont, 0)
	tw, _ := layout.Size()
	visIconW := codeFoldIconSize - 2*codeFoldIconInset
	contentW := visIconW + codeFoldIconGap + tw
	w := float32(math.Ceil(float64(max(codeFoldMinW, contentW+2*codeFoldPadX))))
	if d.rect.W > 24 {
		w = min(w, d.rect.W-24)
	}
	return icon, layout, contentW, w
}

// codeFoldButton is where a long code block shows its toggle: in the lane
// at the block's foot, below its last line. An open block whose foot is
// below the view keeps its toggle at the view's foot instead, within the
// block, so the reader can fold it again wherever they read.
func (e *Editor) codeFoldButton(d decoration) ui.Rect {
	_, _, _, w := codeFoldMetrics(d)
	h := float32(codeFoldButtonH)
	bottom := d.rect.Y + e.codeBlockMotionHeight(d) - codeFoldMargin
	if !d.folded && e.viewport > 0 && !e.printing {
		bottom = min(bottom, e.Scroll.Y+e.viewport-codeFoldMargin)
	}
	bottom = max(bottom, d.rect.Y+48+h)
	return ui.Rect{X: d.rect.X + (d.rect.W-w)/2, Y: bottom - h, W: w, H: h}
}

// foldClip is the box a folded code row's text and marks paint within.
func foldClip(r row) ui.Rect {
	return ui.Rect{X: r.rect.X, Y: r.rect.Y, W: r.rect.W, H: max(0, r.y-r.rect.Y+r.foldH)}
}

// paintCodeFolds draws, over the text, the fade at the foot of each folded
// code block in view and the toggle of every foldable one.
func (e *Editor) paintCodeFolds(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	for i := range e.visibleDecorations(1) {
		d := *e.indexedDecoration(i)
		if d.kind != "code" || !d.foldable {
			continue
		}
		ddx, ddy := e.decorationOffset(d)
		off := func(r ui.Rect) ui.Rect { r.X += bounds.X + ddx; r.Y += bounds.Y + ddy; return r }
		pg := e.page
		if d.folded {
			if idx, ok := e.rowIDs[d.id]; ok {
				r := *e.indexedRow(idx)
				fade := ui.Rect{X: d.rect.X + 1, Y: r.y + r.foldH - 44, W: d.rect.W - 2, H: 44}
				p.FillGradient(off(fade), ui.LinearGradient{From: pg.CodeFill.Alpha(0), To: pg.CodeFill, Angle: 180}, 0)
			}
		}
		b := e.codeFoldButton(d)
		hover := e.hovered(b, 0)
		r := off(b)
		fill := pg.Popover
		if hover {
			fill = compositeOver(pg.Popover, pg.Hover)
		}
		p.Fill(r, fill, r.H/2)
		p.Stroke(r, pg.CodeBorder, r.H/2, 1)
		icon, layout, contentW, _ := codeFoldMetrics(d)
		fg := pg.Caption
		if hover {
			fg = t.Text
		}
		_, th := layout.Size()
		visStart := r.X + (r.W-contentW)/2
		iconX := visStart - codeFoldIconInset
		iconY := r.Y + (r.H-codeFoldIconSize)/2
		textX := visStart + (codeFoldIconSize - 2*codeFoldIconInset) + codeFoldIconGap
		textY := r.Y + (r.H-th)/2
		if lines := layout.Lines(); len(lines) > 0 {
			// Align the visual cap/CJK center (~0.375*em above baseline) to the
			// pill's vertical center so descenders and font line-gap don't shift it low.
			textY = r.Y + r.H/2 + codeFoldFont.Size*0.375 - lines[0].Baseline
		}
		p.Icon(icon, ui.Rect{X: iconX, Y: iconY, W: codeFoldIconSize, H: codeFoldIconSize}, fg)
		p.TextLayout(layout, textX, textY, fg)
	}
}
