package mermaid

import (
	"strings"
	"unicode/utf8"
)

const (
	flowTitleSize      float32 = 13
	flowDetailSize     float32 = 12
	flowEdgeLabelSize  float32 = 11
	flowGroupTitleSize float32 = 12
	flowDetailLine     float32 = 18
	flowDetailGap      float32 = 4
)

type flowTextLine struct {
	text string
	w, h float32
}

// flowNodeText is a node label split into a title and its detail lines. Only
// rectangular nodes with several lines have details.
type flowNodeText struct {
	title          string
	titleW, titleH float32
	details        []flowTextLine
}

func (t flowNodeText) size() (w, h float32) {
	w, h = t.titleW, t.titleH
	for i, d := range t.details {
		w = max(w, d.w)
		h += flowDetailPitch(d)
		if i == 0 {
			h += flowDetailGap
		}
	}
	return w, h
}

func (t flowNodeText) lineCount() int {
	return strings.Count(t.title, "\n") + 1 + len(t.details)
}

// flowDetailPitch leaves a formula that is taller than text its full height.
func flowDetailPitch(d flowTextLine) float32 { return max(flowDetailLine, d.h+2) }

func isFlowCard(shape ShapeKind) bool {
	return shape == ShapeRect || shape == ShapeRound || shape == ShapeSubroutine
}

type flowTextKey struct {
	text string
	size float32
	bold bool
}

// flowTextMeasurer remembers sizes: fitting tries several widths, and shaping
// text costs far more than the rest of the layout.
type flowTextMeasurer struct {
	measure MeasureFunc
	sizes   map[flowTextKey][2]float32
}

func (m *flowTextMeasurer) size(text string, size float32, bold bool) (w, h float32) {
	key := flowTextKey{text, size, bold}
	if s, ok := m.sizes[key]; ok {
		return s[0], s[1]
	}
	w, h = m.measure(text, size, bold)
	m.sizes[key] = [2]float32{w, h}
	return w, h
}

// fitNode wraps n's label to maxW and sizes its shape around it.
func (m *flowTextMeasurer) fitNode(n *flowNode, maxW float32) {
	if n.table != nil {
		m.fitTable(n, maxW)
		return
	}
	n.flowNodeText = flowNodeText{}
	lines := splitLinesOutsideMath(n.label)
	title := n.label
	if isFlowCard(n.shape) && len(lines) > 1 && strings.TrimSpace(lines[0]) != "" {
		title = strings.TrimSpace(lines[0])
		for _, line := range lines[1:] {
			for _, part := range splitLinesOutsideMath(m.wrap(strings.TrimSpace(line), flowDetailSize, false, maxW)) {
				if part == "" {
					continue
				}
				w, h := m.size(part, flowDetailSize, false)
				n.details = append(n.details, flowTextLine{text: part, w: w, h: h})
			}
		}
	}
	n.title = m.wrap(title, flowTitleSize, true, maxW)
	n.titleW, n.titleH = m.size(n.title, flowTitleSize, true)

	tw, th := n.size()
	padX, padY := float32(36), float32(22)
	switch n.shape {
	case ShapeDiamond:
		padX, padY = tw*0.5+32, th*0.6+26
	case ShapeHexagon:
		padX, padY = 48, 24
	case ShapeCircle:
		side := max(48, max(tw, th)+26)
		n.w, n.h = side, side
		return
	case ShapeCylinder:
		padX, padY = 36, 32
	case ShapeParallelogram:
		padX, padY = 44, 22
	case ShapeSubroutine:
		padX = 44
	default:
		if n.lineCount() > 1 {
			padX = 24
		}
	}
	n.w = max(64, tw+padX)
	n.h = max(38, th+padY)
}

// wrap breaks every line of text wider than maxW. It prefers to break after a
// space or a separator, so a phrase or a "name(port)" item stays in one piece,
// and falls back to breaking between CJK characters.
func (m *flowTextMeasurer) wrap(text string, size float32, bold bool, maxW float32) string {
	if w, _ := m.size(text, size, bold); w <= maxW {
		return text
	}
	var out []string
	for _, para := range splitLinesOutsideMath(text) {
		if w, _ := m.size(para, size, bold); w <= maxW {
			out = append(out, para)
			continue
		}
		out = append(out, m.wrapLine(para, size, bold, maxW)...)
	}
	return strings.Join(out, "\n")
}

func (m *flowTextMeasurer) wrapLine(line string, size float32, bold bool, maxW float32) []string {
	width := func(s string) float32 {
		w, _ := m.size(s, size, bold)
		return w
	}
	// Summing the pieces is accurate enough to choose breaks, and measures
	// each distinct piece once instead of every prefix of every line.
	space := width("n n") - width("nn")
	var units []string
	for _, tok := range tokenizeWrapUnits(line) {
		units = append(units, splitFlowWord(tok, tok != " " && width(tok) > maxW)...)
	}
	widths := make([]float32, len(units))
	for i, u := range units {
		if u == " " {
			widths[i] = space
		} else {
			widths[i] = width(u)
		}
	}

	var out []string
	for start := 0; start < len(units); {
		for start < len(units) && units[start] == " " {
			start++
		}
		end, total := start, float32(0)
		for end < len(units) && (end == start || total+widths[end] <= maxW || units[end] == " ") {
			total += widths[end]
			end++
		}
		if end < len(units) {
			end = flowBreakPoint(units, widths, start, end, maxW)
		}
		if text := strings.TrimSpace(strings.Join(units[start:end], "")); text != "" {
			out = append(out, text)
		}
		start = end
	}
	return out
}

// flowBreakPoint moves a break before units[end] back to the last separator,
// unless that would leave the line less than half full.
func flowBreakPoint(units []string, widths []float32, start, end int, maxW float32) int {
	used := float32(0)
	good, legal := -1, -1
	for i := start; i < end; i++ {
		used += widths[i]
		if i+1 >= len(units) || !canBreakFlowText(units[i], units[i+1]) {
			continue
		}
		legal = i + 1
		if used >= maxW*0.5 && endsFlowPhrase(units[i]) {
			good = i + 1
		}
	}
	switch {
	case good > 0:
		return good
	case legal > start:
		return legal
	}
	return end
}

func canBreakFlowText(before, after string) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	first, _ := utf8.DecodeRuneInString(after)
	if after != " " && strings.ContainsRune("，。、；：！？）】》」』”’,.;:!?)]}%/+·", first) {
		return false
	}
	return !strings.ContainsRune("（【《「『“‘([{", last)
}

// A phrase ends at a separator, or at a space that does not precede another
// separator: "a / b" breaks after the slash, not before it.
func endsFlowPhrase(unit string) bool {
	last, _ := utf8.DecodeLastRuneInString(unit)
	return strings.ContainsRune(" /+·&|，。、；：！？,;:", last)
}

// splitFlowWord allows breaks after the dots of a "MySQL·PG·DM" list and, in a
// word too long for a whole line, after the separators of a path or name.
func splitFlowWord(word string, tooLong bool) []string {
	seps := "·"
	if tooLong {
		seps = "·/-_.,:?&="
	}
	if mathSpanEndAt(word, 0) == len(word) || !strings.ContainsAny(word, seps) {
		return []string{word}
	}
	var out []string
	start := 0
	for i, r := range word {
		if end := i + utf8.RuneLen(r); strings.ContainsRune(seps, r) && end < len(word) {
			out = append(out, word[start:end])
			start = end
		}
	}
	return append(out, word[start:])
}
