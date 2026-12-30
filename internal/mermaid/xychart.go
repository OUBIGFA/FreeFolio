package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type xySeriesKind uint8

const (
	xySeriesBar xySeriesKind = iota
	xySeriesLine
)

type xySeries struct {
	kind   xySeriesKind
	name   string
	values []float64
	tone   uint8
}

const (
	xyPadX      float32 = 24
	xyPadY      float32 = 22
	xyTitleSize float32 = 15
	xyAxisSize  float32 = 12
	xyLegSize   float32 = 12
	xyPlotMinW  float32 = 440
	xyPlotMaxW  float32 = 620
	xyPlotH     float32 = 216
	xyDotR      float32 = 4.5
)

func layoutXYChart(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) == 0 {
		return Diagram{}, errors.New("empty xychart diagram")
	}
	headFields := strings.Fields(strings.ToLower(cleanLines[0]))
	horizontal := len(headFields) >= 2 && headFields[1] == "horizontal"

	title := strings.TrimSpace(fmTitle)
	var xTitle string
	var categories []string
	var xHasRange bool
	var xMin, xMax float64

	var yTitle string
	var yHasRange bool
	var yMin, yMax float64

	var series []xySeries
	inAccBlock := false
	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if inAccBlock {
			if strings.Contains(t, "}") {
				inAccBlock = false
			}
			continue
		}
		lower := strings.ToLower(t)
		switch {
		case strings.HasPrefix(lower, "acctitle"):
			continue
		case strings.HasPrefix(lower, "accdescr"):
			if strings.Contains(t, "{") && !strings.Contains(t, "}") {
				inAccBlock = true
			}
			continue
		case strings.HasPrefix(lower, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t'):
			if cand := unquoteMermaidText(t[5:]); cand != "" {
				title = cand
			}
		case strings.HasPrefix(lower, "x-axis") && (len(t) == 6 || t[6] == ' ' || t[6] == '\t'):
			xt, cats, hr, lo, hi, err := parseXYAxis(t[6:])
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			xTitle, categories, xHasRange, xMin, xMax = xt, cats, hr, lo, hi
		case strings.HasPrefix(lower, "y-axis") && (len(t) == 6 || t[6] == ' ' || t[6] == '\t'):
			yt, _, hr, lo, hi, err := parseXYAxis(t[6:])
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			yTitle, yHasRange, yMin, yMax = yt, hr, lo, hi
		case strings.HasPrefix(lower, "bar") && (len(t) == 3 || t[3] == ' ' || t[3] == '\t' || t[3] == '['):
			name, vals, err := parseXYSeries(t[3:])
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			series = append(series, xySeries{
				kind:   xySeriesBar,
				name:   name,
				values: vals,
				tone:   chartToneAt(len(series)),
			})
		case strings.HasPrefix(lower, "line") && (len(t) == 4 || t[4] == ' ' || t[4] == '\t' || t[4] == '['):
			name, vals, err := parseXYSeries(t[4:])
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			series = append(series, xySeries{
				kind:   xySeriesLine,
				name:   name,
				values: vals,
				tone:   chartToneAt(len(series)),
			})
		default:
			return Diagram{}, fmt.Errorf("line %d: unsupported xychart statement %q", lineNo, t)
		}
	}

	if len(series) == 0 {
		return Diagram{}, errors.New("xychart diagram has no bar or line series")
	}

	maxCount := len(categories)
	hasBar := false
	dataMin := math.Inf(1)
	dataMax := math.Inf(-1)
	for _, s := range series {
		if s.kind == xySeriesBar {
			hasBar = true
		}
		maxCount = max(maxCount, len(s.values))
		for _, v := range s.values {
			dataMin = min(dataMin, v)
			dataMax = max(dataMax, v)
		}
	}
	if maxCount == 0 {
		return Diagram{}, errors.New("xychart series has no data points")
	}
	if len(categories) == 0 {
		categories = make([]string, maxCount)
		for i := range maxCount {
			if xHasRange && maxCount > 1 {
				v := xMin + (xMax-xMin)*float64(i)/float64(maxCount-1)
				categories[i] = formatChartNum(v)
			} else if xHasRange {
				categories[i] = formatChartNum(xMin)
			} else {
				categories[i] = strconv.Itoa(i + 1)
			}
		}
	} else if len(categories) < maxCount {
		// Extend missing category labels so extra data points are plotted instead of silently dropped.
		for i := len(categories); i < maxCount; i++ {
			categories = append(categories, strconv.Itoa(i+1))
		}
	}

	var lo, hi float64
	var ticks []float64
	if yHasRange && yMax > yMin {
		// Auto-expand bounds if any data point exceeds the explicit y-axis range
		// so bars and lines never overflow outside the plot onto document prose.
		effLo := min(yMin, dataMin)
		effHi := max(yMax, dataMax)
		if effLo == yMin && effHi == yMax {
			lo, hi = yMin, yMax
			ticks = explicitAxisTicks(lo, hi)
		} else {
			if hasBar && effLo > 0 {
				effLo = 0
			}
			if hasBar && effHi < 0 {
				effHi = 0
			}
			lo, hi, ticks = niceAxisTicks(effLo, effHi, 4)
		}
	} else {
		minBound := dataMin
		maxBound := dataMax
		if hasBar && minBound > 0 {
			minBound = 0
		}
		if hasBar && maxBound < 0 {
			maxBound = 0
		}
		lo, hi, ticks = niceAxisTicks(minBound, maxBound, 4)
	}

	var hasNamedSeries bool
	for _, s := range series {
		if s.name != "" {
			hasNamedSeries = true
			break
		}
	}
	if horizontal {
		return buildXYChartHorizontal(title, xTitle, yTitle, categories, series, lo, hi, ticks, hasNamedSeries, measure), nil
	}
	return buildXYChartVertical(title, xTitle, yTitle, categories, series, lo, hi, ticks, hasNamedSeries, measure), nil
}

func xyLegendLabel(s xySeries, idx int) string {
	if s.name != "" {
		return s.name
	}
	if s.kind == xySeriesBar {
		return fmt.Sprintf("Bar %d", idx+1)
	}
	return fmt.Sprintf("Line %d", idx+1)
}

func measureXYLegend(series []xySeries, measure MeasureFunc) (totalW float32, itemW []float32) {
	itemW = make([]float32, len(series))
	for i, s := range series {
		w, _ := measure(xyLegendLabel(s, i), xyLegSize, false)
		itemW[i] = 18 + w
		if i > 0 {
			totalW += 14
		}
		totalW += itemW[i]
	}
	return totalW, itemW
}

func appendXYHeaderAndLegend(d *Diagram, title string, titleH float32, showLegend bool, series []xySeries, legW float32, legItemW []float32, px, plotW float32, measure MeasureFunc) {
	if title != "" {
		align := -1
		if !showLegend {
			align = 0
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     px,
			Y:     xyPadY,
			W:     plotW,
			H:     titleH,
			Size:  xyTitleSize,
			Bold:  true,
			Align: align,
			Ink:   Ink{Kind: InkText},
		})
	}
	if !showLegend {
		return
	}
	lx := px + plotW - legW
	ly := xyPadY + max(0, (titleH-16)/2)
	for i, s := range series {
		lbl := xyLegendLabel(s, i)
		lw, lh := measure(lbl, xyLegSize, false)
		if s.kind == xySeriesBar {
			d.Ops = append(d.Ops, DrawOp{
				X:      lx,
				Y:      ly + 2,
				W:      11,
				H:      11,
				Radius: 3,
				Fill:   Ink{Kind: InkToneSolid, Tone: s.tone},
				Stroke: Ink{Kind: InkToneText, Tone: s.tone},
				Width:  0.6,
			})
		} else {
			cy := ly + 7.5
			d.Ops = append(d.Ops,
				DrawOp{
					Verbs:  lineVerbs(lx, cy, lx+14, cy),
					Stroke: Ink{Kind: InkToneText, Tone: s.tone},
					Width:  2.2,
				},
				DrawOp{
					Verbs:  circleVerbs(lx+7, cy, 3.2),
					Fill:   Ink{Kind: InkPaper},
					Stroke: Ink{Kind: InkToneText, Tone: s.tone},
					Width:  1.8,
				},
			)
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  lbl,
			X:     lx + 18,
			Y:     ly + (15-lh)/2,
			W:     lw,
			H:     lh,
			Size:  xyLegSize,
			Align: -1,
			Ink:   Ink{Kind: InkMuted},
		})
		lx += legItemW[i] + 14
	}
}

// wrapChartCategory wraps a long category label to fit within maxW so many
// long category names do not force the whole chart to shrink unreadable text.
func wrapChartCategory(text string, size, maxW float32, measure MeasureFunc) (string, float32, float32) {
	w, h := measure(text, size, false)
	if w <= maxW || maxW <= 0 {
		return text, w, h
	}
	runes := []rune(text)
	var lines []string
	var cur []rune
	for _, r := range runes {
		cand := string(append(cur, r))
		if cw, _ := measure(cand, size, false); cw > maxW && len(cur) > 0 {
			lines = append(lines, string(cur))
			cur = []rune{r}
			if len(lines) == 2 {
				break
			}
		} else {
			cur = append(cur, r)
		}
	}
	if len(cur) > 0 {
		// Append remaining runes on the last allowed line (3rd line max).
		if len(lines) == 2 {
			// Consume rest of text from original runes.
			consumed := len([]rune(lines[0])) + len([]rune(lines[1]))
			tail := string(runes[consumed:])
			if tw, _ := measure(tail, size, false); tw > maxW {
				// Truncate gracefully with ellipsis on line 3.
				tr := []rune(tail)
				for len(tr) > 1 {
					cand := string(tr[:len(tr)-1]) + "…"
					if cw, _ := measure(cand, size, false); cw <= maxW {
						tail = cand
						break
					}
					tr = tr[:len(tr)-1]
				}
			}
			lines = append(lines, tail)
		} else {
			lines = append(lines, string(cur))
		}
	}
	wrapped := strings.Join(lines, "\n")
	ww, wh := measure(wrapped, size, false)
	return wrapped, ww, wh
}

func buildXYChartVertical(
	title, xTitle, yTitle string,
	categories []string,
	series []xySeries,
	lo, hi float64,
	ticks []float64,
	showLegend bool,
	measure MeasureFunc,
) Diagram {
	tickStrs := make([]string, len(ticks))
	var maxTickW float32
	for i, tv := range ticks {
		tickStrs[i] = formatChartNum(tv)
		w, _ := measure(tickStrs[i], xyAxisSize, false)
		maxTickW = max(maxTickW, w)
	}
	var yTitleW, yTitleH float32
	if yTitle != "" {
		yTitleW, yTitleH = measure(yTitle, xyAxisSize, false)
	}
	var maxCatW float32
	for _, cat := range categories {
		w, _ := measure(cat, xyAxisSize, false)
		maxCatW = max(maxCatW, w)
	}
	var xTitleW, xTitleH float32
	if xTitle != "" {
		xTitleW, xTitleH = measure(xTitle, xyAxisSize, false)
	}

	leftGutter := max(xyPadX+maxTickW+10, xyPadX+36)
	slotMinW := max(float32(52), maxCatW+12)
	naturalPlotW := max(xyPlotMinW, slotMinW*float32(len(categories)))
	plotW := naturalPlotW
	if len(categories) >= 4 && plotW > xyPlotMaxW {
		plotW = max(xyPlotMaxW, float32(len(categories))*52)
		if plotW > 680 {
			plotW = 680
		}
	}

	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, xyTitleSize, true)
	}
	var legW float32
	var legItemW []float32
	if showLegend {
		legW, legItemW = measureXYLegend(series, measure)
	}

	headerNeedW := titleW
	if showLegend {
		if headerNeedW > 0 {
			headerNeedW += 24
		}
		headerNeedW += legW
	}
	if headerNeedW > plotW {
		plotW = headerNeedW
	}

	// Wrap category labels to fit each slot cleanly when needed.
	slotW := plotW / float32(len(categories))
	maxSlotLabelW := max(float32(36), slotW-8)
	wrappedCats := make([]string, len(categories))
	catWs := make([]float32, len(categories))
	catHs := make([]float32, len(categories))
	var maxCatH float32
	for i, cat := range categories {
		wrappedCats[i], catWs[i], catHs[i] = wrapChartCategory(cat, xyAxisSize, maxSlotLabelW, measure)
		maxCatH = max(maxCatH, catHs[i])
	}

	topY := xyPadY
	if title != "" || showLegend {
		topY += max(titleH, 20) + 18
	}
	if yTitle != "" {
		topY += yTitleH + 16
	}
	px := leftGutter
	py := topY
	plotH := xyPlotH
	bottomGutter := maxCatH + 18
	if xTitle != "" {
		bottomGutter += xTitleH + 10
	}

	totalW := px + plotW + xyPadX
	totalH := py + plotH + bottomGutter

	d := Diagram{
		Kind: "xychart",
		W:    totalW,
		H:    totalH,
	}

	appendXYHeaderAndLegend(&d, title, titleH, showLegend, series, legW, legItemW, px, plotW, measure)

	if yTitle != "" {
		ytX := max(xyPadX, px-yTitleW)
		if ytX+yTitleW > px+plotW {
			ytX = px
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  yTitle,
			X:     ytX,
			Y:     py - yTitleH - 14,
			W:     yTitleW,
			H:     yTitleH,
			Size:  xyAxisSize,
			Align: -1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	yOf := func(v float64) float32 {
		t := (v - lo) / max(hi-lo, 1e-9)
		t = max(0, min(1, t))
		return py + plotH - float32(t)*plotH
	}
	baseVal := lo
	if lo <= 0 && hi >= 0 {
		baseVal = 0
	}
	baseY := yOf(baseVal)

	// Gridlines & Y ticks.
	for i, tv := range ticks {
		y := yOf(tv)
		isBase := math.Abs(tv-baseVal) < (hi-lo)*1e-6
		stroke := Ink{Kind: InkCardLine}
		width := float32(1)
		dash := true
		if isBase {
			stroke = Ink{Kind: InkEdge}
			width = 1.2
			dash = false
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  lineVerbs(px, y, px+plotW, y),
			Stroke: stroke,
			Width:  width,
			Dash:   dash,
		})
		tw, th := measure(tickStrs[i], xyAxisSize, false)
		d.Labels = append(d.Labels, LabelOp{
			Text:  tickStrs[i],
			X:     px - 10 - tw,
			Y:     y - th/2,
			W:     tw,
			H:     th,
			Size:  xyAxisSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// Count bar series for grouped placement.
	var barIndices []int
	for i, s := range series {
		if s.kind == xySeriesBar {
			barIndices = append(barIndices, i)
		}
	}
	barGroupW := min(float32(44)*float32(max(1, len(barIndices))), slotW*0.64)
	if len(barIndices) == 1 {
		barGroupW = min(38, slotW*0.50)
	}
	barGap := float32(4)
	barW := float32(0)
	if len(barIndices) > 0 {
		barW = max(5, (barGroupW-barGap*float32(len(barIndices)-1))/float32(len(barIndices)))
	}

	// Bars.
	for bi, si := range barIndices {
		s := series[si]
		for ci := range len(categories) {
			if ci >= len(s.values) {
				continue
			}
			v := s.values[ci]
			cx := px + (float32(ci)+0.5)*slotW
			bx := cx - barGroupW/2 + float32(bi)*(barW+barGap)
			vy := yOf(v)
			yTop := min(vy, baseY)
			h := abs32(baseY - vy)
			if h < 1 {
				continue
			}
			rad := [4]float32{5, 5, 0, 0}
			if v < baseVal {
				rad = [4]float32{0, 0, 5, 5}
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs: roundCornersRectVerbs(bx, yTop, barW, h, rad),
				Fill:  Ink{Kind: InkToneSolid, Tone: s.tone},
				Alpha: 0.88,
			})
		}
	}

	// Lines & markers.
	for _, s := range series {
		if s.kind != xySeriesLine || len(s.values) == 0 {
			continue
		}
		var pts [][2]float32
		for ci := range len(categories) {
			if ci >= len(s.values) {
				continue
			}
			cx := px + (float32(ci)+0.5)*slotW
			cy := yOf(s.values[ci])
			pts = append(pts, [2]float32{cx, cy})
		}
		if len(pts) >= 2 {
			verbs := make([]PathVerb, 0, len(pts))
			for i, pt := range pts {
				op := byte('L')
				if i == 0 {
					op = 'M'
				}
				verbs = append(verbs, PathVerb{Op: op, P: [3][2]float32{pt}})
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkToneText, Tone: s.tone},
				Width:  2.4,
			})
		}
		for _, pt := range pts {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  circleVerbs(pt[0], pt[1], xyDotR),
				Fill:   Ink{Kind: InkPaper},
				Stroke: Ink{Kind: InkToneText, Tone: s.tone},
				Width:  2.2,
			})
		}
	}

	// X-axis category labels & optional X-axis title.
	for ci := range categories {
		cx := px + (float32(ci)+0.5)*slotW
		d.Labels = append(d.Labels, LabelOp{
			Text:  wrappedCats[ci],
			X:     cx - catWs[ci]/2,
			Y:     py + plotH + 8,
			W:     catWs[ci],
			H:     catHs[ci],
			Size:  xyAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	if xTitle != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  xTitle,
			X:     px + (plotW-xTitleW)/2,
			Y:     py + plotH + maxCatH + 14,
			W:     xTitleW,
			H:     xTitleH,
			Size:  xyAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	return d
}

func buildXYChartHorizontal(
	title, xTitle, yTitle string,
	categories []string,
	series []xySeries,
	lo, hi float64,
	ticks []float64,
	showLegend bool,
	measure MeasureFunc,
) Diagram {
	var maxCatW, catH float32
	for _, cat := range categories {
		w, h := measure(cat, xyAxisSize, false)
		maxCatW = max(maxCatW, w)
		catH = max(catH, h)
	}
	var xTitleW, xTitleH float32
	if xTitle != "" {
		xTitleW, xTitleH = measure(xTitle, xyAxisSize, false)
	}
	tickStrs := make([]string, len(ticks))
	var tickH float32
	for i, tv := range ticks {
		tickStrs[i] = formatChartNum(tv)
		_, h := measure(tickStrs[i], xyAxisSize, false)
		tickH = max(tickH, h)
	}
	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, xyTitleSize, true)
	}
	var legW float32
	var legItemW []float32
	if showLegend {
		legW, legItemW = measureXYLegend(series, measure)
	}

	leftGutter := max(xyPadX+max(maxCatW, xTitleW)+12, xyPadX+56)
	headerNeedW := titleW
	if showLegend {
		if headerNeedW > 0 {
			headerNeedW += 24
		}
		headerNeedW += legW
	}
	plotW := max(xyPlotMinW, headerNeedW)
	slotH := max(float32(34), catH+14)
	plotH := max(float32(180), slotH*float32(len(categories)))

	topY := xyPadY
	if title != "" || showLegend {
		topY += max(titleH, 20) + 18
	}
	if xTitle != "" {
		topY += xTitleH + 12
	}
	px := leftGutter
	py := topY
	bottomGutter := tickH + 22
	if yTitle != "" {
		_, yh := measure(yTitle, xyAxisSize, false)
		bottomGutter += yh + 8
	}

	totalW := px + plotW + xyPadX + 12
	totalH := py + plotH + bottomGutter
	d := Diagram{Kind: "xychart", W: totalW, H: totalH}

	appendXYHeaderAndLegend(&d, title, titleH, showLegend, series, legW, legItemW, px, plotW, measure)

	if xTitle != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  xTitle,
			X:     px - 10 - xTitleW,
			Y:     py - xTitleH - 10,
			W:     xTitleW,
			H:     xTitleH,
			Size:  xyAxisSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	xOf := func(v float64) float32 {
		t := (v - lo) / max(hi-lo, 1e-9)
		t = max(0, min(1, t))
		return px + float32(t)*plotW
	}
	baseVal := lo
	if lo <= 0 && hi >= 0 {
		baseVal = 0
	}
	baseX := xOf(baseVal)

	for i, tv := range ticks {
		x := xOf(tv)
		isBase := math.Abs(tv-baseVal) < (hi-lo)*1e-6
		stroke := Ink{Kind: InkCardLine}
		width := float32(1)
		dash := true
		if isBase {
			stroke = Ink{Kind: InkEdge}
			width = 1.2
			dash = false
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  lineVerbs(x, py, x, py+plotH),
			Stroke: stroke,
			Width:  width,
			Dash:   dash,
		})
		tw, th := measure(tickStrs[i], xyAxisSize, false)
		d.Labels = append(d.Labels, LabelOp{
			Text:  tickStrs[i],
			X:     x - tw/2,
			Y:     py + plotH + 8,
			W:     tw,
			H:     th,
			Size:  xyAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	var barIndices []int
	for i, s := range series {
		if s.kind == xySeriesBar {
			barIndices = append(barIndices, i)
		}
	}
	rowH := plotH / float32(len(categories))
	barGroupH := min(float32(22)*float32(max(1, len(barIndices))), rowH*0.64)
	barGap := float32(3)
	barH := float32(0)
	if len(barIndices) > 0 {
		barH = max(6, (barGroupH-barGap*float32(len(barIndices)-1))/float32(len(barIndices)))
	}

	for bi, si := range barIndices {
		s := series[si]
		for ci := range len(categories) {
			if ci >= len(s.values) {
				continue
			}
			v := s.values[ci]
			cy := py + (float32(ci)+0.5)*rowH
			by := cy - barGroupH/2 + float32(bi)*(barH+barGap)
			vx := xOf(v)
			xLeft := min(vx, baseX)
			w := abs32(vx - baseX)
			if w < 1 {
				continue
			}
			rad := [4]float32{0, 5, 5, 0}
			if v < baseVal {
				rad = [4]float32{5, 0, 0, 5}
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs: roundCornersRectVerbs(xLeft, by, w, barH, rad),
				Fill:  Ink{Kind: InkToneSolid, Tone: s.tone},
				Alpha: 0.88,
			})
		}
	}

	for _, s := range series {
		if s.kind != xySeriesLine || len(s.values) == 0 {
			continue
		}
		var pts [][2]float32
		for ci := range len(categories) {
			if ci >= len(s.values) {
				continue
			}
			cy := py + (float32(ci)+0.5)*rowH
			cx := xOf(s.values[ci])
			pts = append(pts, [2]float32{cx, cy})
		}
		if len(pts) >= 2 {
			verbs := make([]PathVerb, 0, len(pts))
			for i, pt := range pts {
				op := byte('L')
				if i == 0 {
					op = 'M'
				}
				verbs = append(verbs, PathVerb{Op: op, P: [3][2]float32{pt}})
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkToneText, Tone: s.tone},
				Width:  2.4,
			})
		}
		for _, pt := range pts {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  circleVerbs(pt[0], pt[1], xyDotR),
				Fill:   Ink{Kind: InkPaper},
				Stroke: Ink{Kind: InkToneText, Tone: s.tone},
				Width:  2.2,
			})
		}
	}

	for ci, cat := range categories {
		cy := py + (float32(ci)+0.5)*rowH
		cw, ch := measure(cat, xyAxisSize, false)
		d.Labels = append(d.Labels, LabelOp{
			Text:  cat,
			X:     px - 10 - cw,
			Y:     cy - ch/2,
			W:     cw,
			H:     ch,
			Size:  xyAxisSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	if yTitle != "" {
		yw, yh := measure(yTitle, xyAxisSize, false)
		d.Labels = append(d.Labels, LabelOp{
			Text:  yTitle,
			X:     px + (plotW-yw)/2,
			Y:     py + plotH + tickH + 12,
			W:     yw,
			H:     yh,
			Size:  xyAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	return d
}

func parseXYAxis(rest string) (title string, cats []string, hasRange bool, lo, hi float64, err error) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", nil, false, 0, 0, nil
	}
	// Case 1: categorical list [...] with optional title before '['.
	if open := strings.IndexByte(rest, '['); open >= 0 {
		close := strings.LastIndexByte(rest, ']')
		if close <= open {
			return "", nil, false, 0, 0, fmt.Errorf("unterminated category list in %q", rest)
		}
		title = unquoteMermaidText(rest[:open])
		rawCats, parseErr := parseSankeyCSVLine(rest[open+1 : close])
		if parseErr != nil {
			return "", nil, false, 0, 0, parseErr
		}
		for _, c := range rawCats {
			item := unquoteMermaidText(c)
			if item != "" {
				cats = append(cats, item)
			}
		}
		if len(cats) == 0 {
			return "", nil, false, 0, 0, errors.New("axis category list is empty")
		}
		return title, cats, false, 0, 0, nil
	}
	// Case 2: numeric range min --> max with optional title before min.
	if arrow := strings.Index(rest, "-->"); arrow >= 0 {
		left := strings.TrimSpace(rest[:arrow])
		right := strings.TrimSpace(rest[arrow+3:])
		hiVal, err2 := strconv.ParseFloat(right, 64)
		if err2 != nil || math.IsNaN(hiVal) || math.IsInf(hiVal, 0) {
			return "", nil, false, 0, 0, fmt.Errorf("invalid axis upper bound %q", right)
		}
		fields := strings.Fields(left)
		if len(fields) == 0 {
			return "", nil, false, 0, 0, errors.New("missing axis lower bound")
		}
		lastTok := fields[len(fields)-1]
		loVal, err1 := strconv.ParseFloat(lastTok, 64)
		if err1 != nil || math.IsNaN(loVal) || math.IsInf(loVal, 0) {
			return "", nil, false, 0, 0, fmt.Errorf("invalid axis lower bound %q", lastTok)
		}
		idx := strings.LastIndex(left, lastTok)
		title = unquoteMermaidText(left[:idx])
		return title, nil, true, loVal, hiVal, nil
	}
	// Case 3: title only.
	return unquoteMermaidText(rest), nil, false, 0, 0, nil
}

func parseXYSeries(rest string) (name string, values []float64, err error) {
	rest = strings.TrimSpace(rest)
	open := strings.IndexByte(rest, '[')
	close := strings.LastIndexByte(rest, ']')
	if open < 0 || close <= open {
		return "", nil, fmt.Errorf("expected numeric array [...], got %q", rest)
	}
	name = unquoteMermaidText(rest[:open])
	parts := strings.Split(rest[open+1:close], ",")
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" {
			continue
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return "", nil, fmt.Errorf("invalid numeric value %q", s)
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return "", nil, errors.New("series array is empty")
	}
	return name, values, nil
}
