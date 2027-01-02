package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
	"slices"
	"time"
	"unicode/utf16"
)

type Font struct {
	Family           string
	Weight           int
	Size, LineHeight float32
	Italic           bool
	Features, Lang   string
}
type Span struct {
	Text, Font, Features, Lang                                                        string
	Size, LineHeight, LetterSpacing, BaselineShift                                    float32
	Weight                                                                            int
	Italic, Underline, WavyUnderline, DottedUnderline, Strikethrough, NoLetterSpacing bool
	DecorationThickness, UnderlineOffset, Radius, PaddingX, PaddingY, PaddingStart    float32
	Color, Background, Highlight, DecorationColor                                     Color
	ObjectWidth, ObjectHeight, ObjectDescent                                          float32
}

func (f Font) style() s.Attr {
	return Span{Font: f.Family, Size: f.Size, Weight: f.Weight, Italic: f.Italic, Features: f.Features, LineHeight: f.LineHeight}.style()
}
func (v Span) style() s.Attr {
	var a []s.Attr
	if v.Font != "" {
		a = append(a, s.Font(v.Font))
	}
	if v.Size != 0 {
		a = append(a, s.FontSize(v.Size))
	}
	if v.Weight != 0 {
		a = append(a, s.FontWeight(s.Weight(v.Weight)))
	}
	if v.Italic {
		a = append(a, s.Italic(true))
	}
	if v.Features != "" {
		a = append(a, s.FontFeatures(v.Features))
	}
	if v.Underline {
		a = append(a, s.Underline(true))
	}
	if v.WavyUnderline {
		a = append(a, s.WavyUnderline(true))
	}
	if v.DottedUnderline {
		a = append(a, s.DottedUnderline(true))
	}
	if v.Strikethrough {
		a = append(a, s.Strikethrough(true))
	}
	if v.LineHeight != 0 {
		a = append(a, s.LineHeight(v.LineHeight))
	}
	if v.LetterSpacing != 0 || v.NoLetterSpacing {
		a = append(a, s.LetterSpacing(v.LetterSpacing))
	}
	if v.DecorationThickness != 0 {
		a = append(a, s.DecorationThickness(v.DecorationThickness))
	}
	if v.UnderlineOffset != 0 {
		a = append(a, s.UnderlineOffset(v.UnderlineOffset))
	}
	if v.BaselineShift != 0 {
		a = append(a, s.BaselineShift(v.BaselineShift))
	}
	if v.Radius != 0 {
		a = append(a, s.Radius(v.Radius))
	}
	if v.PaddingX != 0 || v.PaddingY != 0 {
		a = append(a, s.Padding(v.PaddingY, v.PaddingX))
	}
	if v.PaddingStart != 0 {
		a = append(a, s.PaddingStart(v.PaddingStart))
	}
	if v.Color.IsSet() {
		a = append(a, s.TextColor(v.Color))
	}
	if v.Background.IsSet() {
		a = append(a, s.Background(v.Background))
	}
	if v.DecorationColor.IsSet() {
		a = append(a, s.DecorationColor(v.DecorationColor))
	}
	return s.Of(a...)
}
func runs(in []Span) []n.Span {
	in = ColorKeycaps(in)
	out := make([]n.Span, len(in))
	for i, v := range in {
		out[i] = n.Span{Text: v.Text, Style: v.style(), ObjectWidth: v.ObjectWidth, ObjectHeight: v.ObjectHeight, ObjectDescent: v.ObjectDescent}
	}
	return out
}

// FreeFolio stores editor positions in UTF-16 units. Only native layout
// queries use rune indexes, including the glyph clusters of inline objects.
type TextLayout struct {
	layout     *n.TextLayout
	units      []int
	spans      []n.Span
	highlights []TextHighlight
}
type TextLine struct {
	Rect                      Rect
	Baseline, Ascent, Descent float32
	Start, End                int
	RTL                       bool
}
type TextObject struct {
	Index int
	Rect  Rect
}

func wrapLayout(l *n.TextLayout, a []n.Span) *TextLayout {
	t := &TextLayout{layout: l, spans: a}
	for i, r := range l.Runes {
		if r > 0xffff {
			t.units = make([]int, len(l.Runes)+1)
			for j := 0; j <= i; j++ {
				t.units[j] = j
			}
			for j := i; j < len(l.Runes); j++ {
				t.units[j+1] = t.units[j] + utf16.RuneLen(l.Runes[j])
			}
			break
		}
	}
	return t
}
func ShapeText(text string, f Font, width float32) *TextLayout {
	return wrapLayout(n.ShapeText(text, f.style(), width), nil)
}
func ShapeSingleLine(text string, f Font, width float32) *TextLayout {
	return wrapLayout(n.ShapeText(text, s.Of(f.style(), s.SingleLine(true)), width), nil)
}
func ShapeRichText(a []Span, f Font, w float32) *TextLayout {
	return ShapeRichTextWith(a, f, TextShape{Width: w})
}
func ShapeRichTextWith(a []Span, f Font, shape TextShape) *TextLayout {
	spans := runs(a)
	l := wrapLayout(n.ShapeRichTextWith(spans, f.style(), shape), spans)
	if slices.ContainsFunc(a, func(sp Span) bool { return sp.Highlight.A != 0 }) {
		l.layoutHighlights(a)
	}
	return l
}
func (t *TextLayout) unit(i int) int {
	if t.units == nil {
		return i
	}
	return t.units[max(0, min(i, len(t.units)-1))]
}
func (t *TextLayout) index(u int, after bool) int {
	if t.units == nil {
		return min(max(0, u), len(t.layout.Runes))
	}
	i, ok := slices.BinarySearch(t.units, max(0, min(u, t.units[len(t.units)-1])))
	if !ok && !after {
		i--
	}
	return i
}
func (t *TextLayout) Size() (float32, float32) { return t.layout.Width, t.layout.Height }
func (t *TextLayout) IndexAt(p Point) int      { return t.unit(t.layout.IndexAt(p.X, p.Y)) }
func (t *TextLayout) Caret(i int) Rect {
	x, y, h := t.layout.Caret(t.index(i, false))
	return Rect{X: x, Y: y, W: 1, H: h}
}
func (t *TextLayout) NextBoundary(i int) int { return t.unit(t.layout.NextBoundary(t.index(i, false))) }
func (t *TextLayout) PreviousBoundary(i int) int {
	return t.unit(t.layout.PreviousBoundary(t.index(i, true)))
}
func (t *TextLayout) SelectionRects(rr ...TextInputRange) []Rect {
	var out []Rect
	for _, r := range rr {
		for _, b := range t.layout.SelectionVisual(t.index(min(r.Start, r.End), false), t.index(max(r.Start, r.End), true), false) {
			out = append(out, Rect{X: b.X, Y: b.Y, W: b.W, H: b.H})
		}
	}
	return out
}
func (t *TextLayout) Lines() []TextLine {
	out := make([]TextLine, len(t.layout.Lines))
	for i, l := range t.layout.Lines {
		out[i] = TextLine{Rect{X: l.X, Y: l.Y, W: l.Width, H: l.Height}, l.Baseline, l.Ascent, l.Descent, t.unit(l.Start), t.unit(l.End), l.RTL}
	}
	return out
}
func (t *TextLayout) Objects() []TextObject {
	var out []TextObject
	for _, l := range t.layout.Lines {
		for _, g := range l.Glyphs {
			if g.Object {
				var h, d float32
				at := g.Cluster
				for _, v := range t.spans {
					count := len([]rune(v.Text))
					if at < count {
						h, d = v.ObjectHeight, v.ObjectDescent
						break
					}
					at -= count
				}
				out = append(out, TextObject{Index: t.unit(g.Cluster), Rect: Rect{X: g.X, Y: l.Baseline - h, W: g.Advance, H: h + d}})
			}
		}
	}
	return out
}
func (c *Context) MeasureText(width float32, spans ...Span) (float32, float32) {
	l := c.Context.ShapeRichText(runs(spans), s.Of(), width)
	return l.Width, l.Height
}

type Painter struct {
	*n.Painter
	c *Context
}

func (p *Painter) Stroke(r Rect, c Color, radius, width float32) { p.Border(r, c, width, radius) }
func (p *Painter) FocusRing(r Rect, radius [4]float32)           { p.Painter.FocusRing(r, radius[0]) }
func (p *Painter) Now() time.Time {
	if p.c != nil && p.c.clock != nil {
		return p.c.Now()
	}
	return p.Painter.Now()
}
func (p *Painter) After(d time.Duration) {
	if d <= 0 {
		p.AnimationFrame()
	} else {
		p.RepaintAfter(d)
	}
}
func (p *Painter) Transform(t Transform, x, y float32, fn func()) {
	p.Painter.Transform(t.Around(x, y), fn)
}
func (p *Painter) Text(x, y float32, text string, size float32, color Color) {
	l := p.ShapeText(text, s.FontSize(size), 0)
	p.Painter.Text(l, x, y, color)
}
func (p *Painter) RichText(x, y, w float32, spans ...Span) (float32, float32) {
	return p.Painter.RichText(x, y, w, runs(spans)...)
}
func (p *Painter) MeasureText(width float32, spans ...Span) (float32, float32) {
	l := p.ShapeRichText(runs(spans), s.Of(), width)
	return l.Width, l.Height
}
func (p *Painter) TextLayout(l *TextLayout, x, y float32, color Color) {
	for _, h := range l.highlights {
		r := h.Rect
		r.X += x
		r.Y += y
		p.Fill(r, h.Color, h.Radius)
	}
	if len(l.spans) > 0 {
		p.Painter.TextSpans(l.layout, l.spans, x, y, color)
	} else {
		p.Painter.Text(l.layout, x, y, color)
	}
}

type Canvas struct{ *n.Canvas }

func NewCanvas(w, h int) *Canvas { return &Canvas{n.NewCanvas(w, h)} }
func (cv *Canvas) Draw(p *Painter, fn func(*Painter)) {
	cv.Canvas.Draw(p.Painter, func(cp *n.Painter) { fn(&Painter{cp, p.c}) })
}
func (e Element) Draw(f func(*Painter, Rect)) Element {
	e.frameFlags |= 128
	e.draw = f
	if e.el.Valid() && e.prevFlags&128 != 0 {
		e.el.Repaint()
		return e
	}
	return e.apply(func(x n.Element) {
		x.Draw(func(p *n.Painter, r Rect) {
			if e.draw != nil {
				e.draw(&Painter{p, e.c}, r)
			}
		})
	})
}
func (e Element) DrawOver(f func(*Painter, Rect)) Element {
	e.frameFlags |= 256
	e.over = f
	if e.el.Valid() && e.prevFlags&256 != 0 {
		e.el.Repaint()
		return e
	}
	return e.apply(func(x n.Element) {
		x.DrawOver(func(p *n.Painter, r Rect) {
			if e.over != nil {
				e.over(&Painter{p, e.c}, r)
			}
		})
	})
}
func (e Element) DrawObjects(f func(*Painter, int, Rect)) Element {
	return e.DrawOver(func(p *Painter, r Rect) {
		l := wrapLayout(p.ShapeRichText(e.rich.Peek(), s.Of(e.attrs...), r.W), e.rich.Peek())
		for _, obj := range l.Objects() {
			b := obj.Rect
			b.X += r.X
			b.Y += r.Y
			f(p, obj.Index, b)
		}
	})
}

func (e Element) AccessText(value func() string) Element {
	return e.apply(func(x n.Element) { x.AccessText(func(a *n.AccessText) { a.Value = value() }) })
}
