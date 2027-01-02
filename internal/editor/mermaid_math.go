package editor

import (
	"fmt"
	"html"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/mermaid"
	"github.com/OUBIGFA/FreeFolio/internal/tex"
)

type mermaidMathObj struct {
	index  int     // UTF-16 offset of '\ufffc' in visibleText
	box    tex.Box // laid-out TeX formula
	rect   ui.Rect // inline object bounds inside layout
	padL   float32 // horizontal inset before box.X
	padTop float32 // vertical inset above box.Ascent when stacked below another line
}

type mermaidLabel struct {
	layout      *ui.TextLayout
	visibleText string
	objects     []mermaidMathObj
}

var (
	sharedMermaidLabelsMu sync.Mutex
	sharedMermaidLabels   = map[string]*mermaidLabel{}
)

func mermaidLabelKey(text string, size float32, bold bool, align int, maxW float32) string {
	return fmt.Sprintf("%s|%g|%d|%d|%g", text, size, mermaid.LabelWeight(size, bold), align, maxW)
}

func shapeMermaidLabel(text string, size float32, bold bool, align int, maxW float32, measurer tex.Measure) *mermaidLabel {
	weight := mermaid.LabelWeight(size, bold)
	var shapeAlign ui.Align
	switch {
	case align < 0:
		shapeAlign = ui.Start
	case align > 0:
		shapeAlign = ui.End
	default:
		shapeAlign = ui.Center
	}
	baseStyle := ui.Font{Family: chrome.DefaultUIFont(), Size: size, Weight: weight}
	shape := ui.TextShape{Width: maxW, Align: shapeAlign}

	spans := mermaid.ScanMathSpans(text)
	if len(spans) == 0 {
		l := ui.ShapeRichTextWith([]ui.Span{{Text: text, Size: size, Weight: weight}}, baseStyle, shape)
		return &mermaidLabel{layout: l, visibleText: text}
	}

	var uiSpans []ui.Span
	var vis strings.Builder
	var objs []mermaidMathObj
	pos := 0
	visIdx := 0

	for _, sp := range spans {
		standalone := mermaidMathStandaloneOnLine(text, sp.Start, sp.End)
		var box tex.Box
		var err error
		if sp.Display {
			mathSz := size * 1.1
			if standalone {
				mathSz = size * 1.15
			}
			box, err = tex.Layout(sp.Source, mathSz, measurer)
		} else {
			box, err = tex.LayoutInline(sp.Source, size*1.1, measurer)
		}
		if err != nil || box.W <= 0 || box.Ascent+box.Descent <= 0 {
			continue
		}
		if sp.Start > pos {
			seg := text[pos:sp.Start]
			uiSpans = append(uiSpans, ui.Span{Text: seg, Size: size, Weight: weight})
			vis.WriteString(seg)
			visIdx += document.Len(seg)
		}
		padL, padR := float32(1), float32(1)
		padTop, padBot := float32(0), float32(0)
		if sp.Display && standalone {
			if strings.LastIndexByte(text[:sp.Start], '\n') >= 0 {
				padTop = 5
			}
			if strings.IndexByte(text[sp.End:], '\n') >= 0 {
				padBot = 4
			}
		} else if !standalone {
			if hasInlineNeighborBefore(text, sp.Start) {
				padL = 2
			}
			if hasInlineNeighborAfter(text, sp.End) {
				padR = 2
			}
		}
		uiSpans = append(uiSpans, ui.Span{
			Text:          "\ufffc",
			ObjectWidth:   box.W + padL + padR,
			ObjectHeight:  box.Ascent + padTop,
			ObjectDescent: box.Descent + padBot,
		})
		vis.WriteString("\ufffc")
		objs = append(objs, mermaidMathObj{
			index:  visIdx,
			box:    box,
			padL:   padL,
			padTop: padTop,
		})
		visIdx++
		pos = sp.End
	}
	if len(objs) == 0 {
		l := ui.ShapeRichTextWith([]ui.Span{{Text: text, Size: size, Weight: weight}}, baseStyle, shape)
		return &mermaidLabel{layout: l, visibleText: text}
	}
	if pos < len(text) {
		seg := text[pos:]
		uiSpans = append(uiSpans, ui.Span{Text: seg, Size: size, Weight: weight})
		vis.WriteString(seg)
	}

	l := ui.ShapeRichTextWith(uiSpans, baseStyle, shape)
	for _, ro := range l.Objects() {
		for i := range objs {
			if ro.Index == objs[i].index {
				objs[i].rect = ro.Rect
				break
			}
		}
	}
	return &mermaidLabel{
		layout:      l,
		visibleText: vis.String(),
		objects:     objs,
	}
}

func mermaidMathStandaloneOnLine(text string, start, end int) bool {
	lineStart := strings.LastIndexByte(text[:start], '\n') + 1
	if strings.TrimSpace(text[lineStart:start]) != "" {
		return false
	}
	lineEnd := len(text)
	if nl := strings.IndexByte(text[end:], '\n'); nl >= 0 {
		lineEnd = end + nl
	}
	return strings.TrimSpace(text[end:lineEnd]) == ""
}

func hasInlineNeighborBefore(text string, pos int) bool {
	if pos <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:pos])
	return r != utf8.RuneError && !unicode.IsSpace(r)
}

func hasInlineNeighborAfter(text string, pos int) bool {
	if pos >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[pos:])
	return r != utf8.RuneError && !unicode.IsSpace(r)
}

func paintMermaidLabelLayout(
	p *ui.Painter, ml *mermaidLabel, lx, ly, lh float32,
	fg, errColor ui.Color,

) {
	_, th := ml.layout.Size()
	drawY := ly + (lh-th)/2
	if len(ml.objects) == 0 || ml.visibleText != "\ufffc" {
		p.TextLayout(ml.layout, lx, drawY, fg)
	}
	for _, o := range ml.objects {
		(&Editor{}).paintFormulaScaled(p, o.box, lx+o.rect.X+o.padL, drawY+o.rect.Y+o.padTop+o.box.Ascent, 1, &ui.Theme{Text: fg, Danger: errColor})
	}
}

func sharedMermaidLabelLayout(text string, size float32, bold bool, align int, maxW float32) *mermaidLabel {
	key := mermaidLabelKey(text, size, bold, align, maxW)
	sharedMermaidLabelsMu.Lock()
	if l, ok := sharedMermaidLabels[key]; ok {
		sharedMermaidLabelsMu.Unlock()
		return l
	}
	sharedMermaidLabelsMu.Unlock()

	l := shapeMermaidLabel(text, size, bold, align, maxW, (&Editor{}).mathMeasurer())

	sharedMermaidLabelsMu.Lock()
	if len(sharedMermaidLabels) >= 2048 {
		clear(sharedMermaidLabels)
	}
	sharedMermaidLabels[key] = l
	sharedMermaidLabelsMu.Unlock()
	return l
}

// MeasureMermaidLabel measures a Mermaid diagram label including any embedded
// TeX inline ($...$) or display ($$...$$) formulas using FreeFolio's shared font
// metrics, so non-editor views (such as the AI assistant sidebar) size boxes
// identically to the main editor.
func MeasureMermaidLabel(text string, size float32, bold bool) (w, h float32) {
	if text == "" {
		return 0, size * 1.3
	}
	return sharedMermaidLabelLayout(text, size, bold, 0, 0).layout.Size()
}

func scaledMermaidLabel(lb mermaid.LabelOp, scale float32) mermaid.LabelOp {
	if scale == 1 {
		return lb
	}
	lb.X, lb.Y = lb.X*scale, lb.Y*scale
	lb.W, lb.H = lb.W*scale, lb.H*scale
	lb.Bold = mermaid.LabelWeight(lb.Size, lb.Bold) == 600
	lb.Size *= scale

	// Inline formulas include fixed padding. Re-measure it at the target size
	// so rounding a fraction of a pixel cannot wrap the text after a formula.
	if strings.Contains(lb.Text, "$") {
		w, _ := MeasureMermaidLabel(lb.Text, lb.Size, lb.Bold)
		if w > lb.W {
			switch lb.Align {
			case 0:
				lb.X -= (w - lb.W) / 2
			case 1:
				lb.X -= w - lb.W
			}
			lb.W = w
		}
	}
	return lb
}

// PaintMermaidLabel draws a positioned Mermaid label (text and any embedded TeX
// formulas) using FreeFolio's shared KaTeX glyph cache.
func PaintMermaidLabel(p *ui.Painter, lb mermaid.LabelOp, ox, oy float32, fg, errColor ui.Color) {
	ml := sharedMermaidLabelLayout(lb.Text, lb.Size, lb.Bold, lb.Align, max(8, lb.W))
	paintMermaidLabelLayout(p, ml, ox+lb.X, oy+lb.Y, lb.H, fg, errColor)
}

func renderMermaidSVGLabel(l mermaid.LabelOp, pal mermaid.Style) (string, bool) {
	if strings.TrimSpace(l.Text) == "" || l.Size <= 0 {
		return "", false
	}
	ml := sharedMermaidLabelLayout(l.Text, l.Size, l.Bold, l.Align, max(8, l.W))
	if len(ml.objects) == 0 {
		return "", false
	}
	fg := pal.Label(l)
	const errCol = "#dc2626"

	var b strings.Builder
	if l.Pill {
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="4" fill="%s" fill-opacity="0.92"/>`,
			l.X-4, l.Y-1, l.W+8, l.H+2, pal.Paper)
	}
	_, th := ml.layout.Size()
	drawY := l.Y + (l.H-th)/2
	weight := mermaid.LabelWeight(l.Size, l.Bold)

	objRanges := make([][2]int, 0, len(ml.objects))
	for _, o := range ml.objects {
		objRanges = append(objRanges, [2]int{o.index, o.index + 1})
	}
	for _, ln := range ml.layout.Lines() {
		for _, sub := range subtractRanges(ln.Start, ln.End, objRanges) {
			txt := ml.visibleText[ui.UTF16ByteOffset(ml.visibleText, sub[0]):ui.UTF16ByteOffset(ml.visibleText, sub[1])]
			if strings.TrimSpace(txt) == "" {
				continue
			}
			rects := ml.layout.SelectionRects(ui.TextInputRange{Start: sub[0], End: sub[1]})
			if len(rects) == 0 {
				continue
			}
			minX := rects[0].X
			for _, rc := range rects[1:] {
				minX = min(minX, rc.X)
			}
			fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="%.1f" font-weight="%d" fill="%s">%s</text>`,
				l.X+minX, drawY+ln.Baseline, l.Size, weight, fg, html.EscapeString(txt))
		}
	}
	for _, o := range ml.objects {
		writeSVGFormula(&b, o.box, l.X+o.rect.X+o.padL, drawY+o.rect.Y+o.padTop+o.box.Ascent, fg, errCol)
	}
	return b.String(), true
}

func writeSVGFormula(b *strings.Builder, box tex.Box, x, y float32, fg, errCol string) {
	for _, op := range box.Ops {
		switch op.Kind {
		case "text":
			col := fg
			if op.Error {
				col = errCol
			}
			family := mathFont
			if op.Face == tex.FaceAMS {
				family = mathAMSFamily + ", " + family
			} else if op.Italic {
				family = "KaTeX_Math, " + family
			}
			styleAttr := ""
			if op.Italic {
				styleAttr = ` font-style="italic"`
			}
			weightAttr := ""
			if op.Bold {
				weightAttr = ` font-weight="700"`
			}
			fmt.Fprintf(b, `<text x="%.2f" y="%.2f" font-family="%s" font-size="%.2f"%s%s fill="%s">%s</text>`,
				x+op.X, y+op.Y, html.EscapeString(family), op.Size, styleAttr, weightAttr, col, html.EscapeString(op.Text))
		case "rule":
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`,
				x+op.X, y+op.Y, op.W, op.H, fg)
		case "dash-h", "dash-v":
			op.DashRects(func(rx, ry, w, h float32) {
				fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`,
					x+rx, y+ry, w, h, fg)
			})
		case "frame":
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="none" stroke="%s" stroke-width="%.2f"/>`,
				x+op.X, y+op.Y, op.W, op.H, fg, op.Width)
		case "outline":
			var d strings.Builder
			for _, step := range op.Outline {
				switch step.Verb {
				case tex.PathMove:
					fmt.Fprintf(&d, "M%.2f %.2f", x+op.X+step.P[0], y+op.Y+step.P[1])
				case tex.PathLine:
					fmt.Fprintf(&d, " L%.2f %.2f", x+op.X+step.P[0], y+op.Y+step.P[1])
				case tex.PathCurve:
					fmt.Fprintf(&d, " C%.2f %.2f %.2f %.2f %.2f %.2f",
						x+op.X+step.C1[0], y+op.Y+step.C1[1],
						x+op.X+step.C2[0], y+op.Y+step.C2[1],
						x+op.X+step.P[0], y+op.Y+step.P[1])
				case tex.PathClose:
					d.WriteString(" Z")
				}
			}
			if d.Len() > 0 {
				fmt.Fprintf(b, `<path d="%s" fill="%s"/>`, d.String(), fg)
			}
		case "path":
			if len(op.Points) < 2 {
				continue
			}
			var pts strings.Builder
			for i, pt := range op.Points {
				if i > 0 {
					pts.WriteByte(' ')
				}
				fmt.Fprintf(&pts, "%.2f,%.2f", x+pt[0], y+pt[1])
			}
			fmt.Fprintf(b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"/>`,
				pts.String(), fg, op.Width)
		}
	}
}
