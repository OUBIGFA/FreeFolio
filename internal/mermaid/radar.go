package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type radarAxis struct {
	id      string
	label   string
	wrapped string
	w, h    float32
}

type radarCurve struct {
	id        string
	label     string
	tone      uint8
	vals      []float64
	named     map[string]float64
	namedLine map[string]int
	isNamed   bool
	lineNo    int
	legW      float32
	legH      float32
	legX      float32
	legY      float32
}

const (
	radarPadX       float32 = 28
	radarPadY       float32 = 22
	radarTitleSize  float32 = 15
	radarLegendSize float32 = 12
	radarAxisSize   float32 = 12.5
	radarTickSize   float32 = 10.5
	radarBaseR      float32 = 148
	radarMaxAxisW   float32 = 132
)

func layoutRadar(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	headerLine := 1
	if len(lineNos) > 0 {
		headerLine = lineNos[0]
	}
	if len(cleanLines) < 2 {
		return Diagram{}, fmt.Errorf("line %d: radar diagram has no axes or curves", headerLine)
	}

	title := strings.TrimSpace(fmTitle)
	var axes []*radarAxis
	axisByID := make(map[string]int)
	var curves []*radarCurve

	graticule := "circle"
	ticks := 5
	showLegend := true
	hasMin, hasMax := false, false
	minVal, maxVal := 0.0, 0.0
	lastAxisLine := headerLine
	minLine, maxLine := headerLine, headerLine

	ensureAxis := func(id, label string) {
		if idx, ok := axisByID[id]; ok {
			if label != "" {
				axes[idx].label = label
			}
			return
		}
		if label == "" {
			label = id
		}
		axisByID[id] = len(axes)
		axes = append(axes, &radarAxis{id: id, label: label})
	}

	inAccDescr := false
	for idx := 1; idx < len(cleanLines); idx++ {
		lineNo := idx + 1
		if idx < len(lineNos) {
			lineNo = lineNos[idx]
		}
		t := strings.TrimSpace(cleanLines[idx])
		if t == "" {
			continue
		}
		if inAccDescr {
			if strings.Contains(t, "}") {
				inAccDescr = false
			}
			continue
		}
		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(low, "acctitle"):
			continue
		case low == "accdescr" || strings.HasPrefix(low, "accdescr ") || strings.HasPrefix(low, "accdescr:") || strings.HasPrefix(low, "accdescr{"):
			if strings.Contains(t, "{") && !strings.Contains(t, "}") {
				inAccDescr = true
			}
			continue
		case strings.HasPrefix(low, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t' || t[5] == ':'):
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[5:]), ":"))
			if cand := unquoteMermaidText(rest); cand != "" {
				title = cand
			}
			continue
		case strings.HasPrefix(low, "axis") && (len(t) == 4 || t[4] == ' ' || t[4] == '\t'):
			rest := strings.TrimSpace(t[4:])
			parsed, err := parseRadarAxes(rest)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			lastAxisLine = lineNo
			for _, ax := range parsed {
				ensureAxis(ax[0], ax[1])
			}
			continue
		case strings.HasPrefix(low, "curve") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t'):
			rest := strings.TrimSpace(t[5:])
			// Join multi-line curve blocks while preserving exact newline offsets for error reporting.
			if depth := radarBraceDelta(rest); depth > 0 {
				prevLine := lineNo
				for j := idx + 1; j < len(cleanLines); j++ {
					part := strings.TrimSpace(cleanLines[j])
					if part == "" {
						continue
					}
					if isRadarTopKeyword(part) {
						return Diagram{}, fmt.Errorf("line %d: unclosed curve block", lineNo)
					}
					partLine := j + 1
					if j < len(lineNos) {
						partLine = lineNos[j]
					}
					gap := max(1, partLine-prevLine)
					rest += strings.Repeat("\n", gap) + part
					prevLine = partLine
					depth += radarBraceDelta(part)
					if depth <= 0 {
						idx = j
						break
					}
				}
				if depth > 0 {
					return Diagram{}, fmt.Errorf("line %d: unclosed curve block", lineNo)
				}
			}
			parsed, err := parseRadarCurves(rest, lineNo)
			if err != nil {
				return Diagram{}, err
			}
			curves = append(curves, parsed...)
			continue
		case strings.HasPrefix(low, "graticule") && (len(t) == 9 || t[9] == ' ' || t[9] == '\t' || t[9] == ':'):
			val := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[9:]), ":")))
			if val != "circle" && val != "polygon" {
				return Diagram{}, fmt.Errorf("line %d: invalid graticule %q (expected circle or polygon)", lineNo, val)
			}
			graticule = val
			continue
		case strings.HasPrefix(low, "showlegend") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t' || t[10] == ':'):
			val := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[10:]), ":")))
			switch val {
			case "true":
				showLegend = true
			case "false":
				showLegend = false
			default:
				return Diagram{}, fmt.Errorf("line %d: invalid showLegend %q (expected true or false)", lineNo, val)
			}
			continue
		case strings.HasPrefix(low, "ticks") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t' || t[5] == ':'):
			val := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[5:]), ":"))
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return Diagram{}, fmt.Errorf("line %d: invalid ticks %q", lineNo, val)
			}
			ticks = min(n, 10)
			continue
		case strings.HasPrefix(low, "max") && (len(t) == 3 || t[3] == ' ' || t[3] == '\t' || t[3] == ':'):
			val := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[3:]), ":"))
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return Diagram{}, fmt.Errorf("line %d: invalid max %q", lineNo, val)
			}
			maxVal = v
			hasMax = true
			maxLine = lineNo
			continue
		case strings.HasPrefix(low, "min") && (len(t) == 3 || t[3] == ' ' || t[3] == '\t' || t[3] == ':'):
			val := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[3:]), ":"))
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return Diagram{}, fmt.Errorf("line %d: invalid min %q", lineNo, val)
			}
			minVal = v
			hasMin = true
			minLine = lineNo
			continue
		default:
			return Diagram{}, fmt.Errorf("line %d: unexpected radar statement %q", lineNo, t)
		}
	}

	if hasMin && hasMax && minVal >= maxVal {
		return Diagram{}, fmt.Errorf("line %d: radar min (%g) must be less than max (%g)", max(minLine, maxLine), minVal, maxVal)
	}
	if len(axes) < 3 {
		if len(axes) == 0 {
			return Diagram{}, fmt.Errorf("line %d: radar diagram has no axes", headerLine)
		}
		return Diagram{}, fmt.Errorf("line %d: radar diagram requires at least 3 axes, got %d", lastAxisLine, len(axes))
	}
	if len(curves) == 0 {
		return Diagram{}, fmt.Errorf("line %d: radar diagram has no curves", headerLine)
	}

	// Resolve curve values against defined axes and compute data min/max.
	dataMin := math.Inf(1)
	dataMax := math.Inf(-1)
	for ci, c := range curves {
		c.tone = chartToneAt(ci)
		if c.isNamed {
			c.vals = make([]float64, len(axes))
			for k := range c.named {
				if _, ok := axisByID[k]; !ok {
					errLine := c.lineNo
					if ln, has := c.namedLine[k]; has {
						errLine = ln
					}
					return Diagram{}, fmt.Errorf("line %d: curve %q references unknown axis %q", errLine, c.id, k)
				}
			}
			for ai, ax := range axes {
				v, ok := c.named[ax.id]
				if !ok {
					return Diagram{}, fmt.Errorf("line %d: curve %q missing value for axis %q", c.lineNo, c.id, ax.id)
				}
				c.vals[ai] = v
			}
		} else if len(c.vals) != len(axes) {
			return Diagram{}, fmt.Errorf("line %d: curve %q has %d values, expected %d", c.lineNo, c.id, len(c.vals), len(axes))
		}
		for _, v := range c.vals {
			dataMin = min(dataMin, v)
			dataMax = max(dataMax, v)
		}
	}

	scaleMin := 0.0
	if hasMin {
		scaleMin = minVal
	} else if dataMin < 0 {
		scaleMin = dataMin
	}
	scaleMax := dataMax
	if hasMax {
		scaleMax = maxVal
	}
	// Never let data values escape the radar boundary and overwrite titles or surrounding text.
	if dataMax > scaleMax {
		scaleMax = dataMax
	}
	if dataMin < scaleMin {
		scaleMin = dataMin
	}
	if scaleMax <= scaleMin || math.IsInf(scaleMax-scaleMin, 0) {
		scaleMax = scaleMin + 1
	}

	// Slightly grow radius when many axes are present so adjacent labels stay clear.
	R := radarBaseR
	if len(axes) >= 8 {
		R = 164
	}

	// Measure wrapped axis labels and compute exact radial bounding box around (0, 0).
	n := len(axes)
	minRelX, maxRelX := -R, R
	minRelY, maxRelY := -R, R
	for i, ax := range axes {
		wrapped, aw, ah := wrapClassText(ax.label, radarAxisSize, true, radarMaxAxisW, measure)
		ax.wrapped, ax.w, ax.h = wrapped, aw, ah
		lx, ly, _ := radarAxisLabelBox(i, n, R, aw, ah)
		minRelX = min(minRelX, lx)
		maxRelX = max(maxRelX, lx+aw)
		minRelY = min(minRelY, ly)
		maxRelY = max(maxRelY, ly+ah)
	}

	plotW := maxRelX - minRelX
	plotH := maxRelY - minRelY
	contentW := max(plotW, float32(420))

	// Measure title (wrapped cleanly inside content width).
	var titleWrapped string
	var titleW, titleH float32
	if title != "" {
		titleWrapped, titleW, titleH = wrapClassText(title, radarTitleSize, true, max(contentW, 560), measure)
		contentW = max(contentW, titleW)
	}

	// Layout legend rows if enabled.
	var legendH float32
	if showLegend {
		curX := float32(0)
		curY := float32(0)
		rowH := float32(0)
		maxRowW := max(contentW, 560)
		for _, c := range curves {
			lw, lh := measure(c.label, radarLegendSize, false)
			c.legW, c.legH = lw, lh
			itemW := float32(16) + lw + 18
			if curX > 0 && curX+itemW > maxRowW {
				curX = 0
				curY += rowH + 6
				rowH = 0
			}
			c.legX = curX
			c.legY = curY
			curX += itemW
			rowH = max(rowH, lh)
			contentW = max(contentW, curX-18)
		}
		legendH = curY + rowH
	}

	totalW := contentW + 2*radarPadX
	topY := radarPadY
	if titleH > 0 {
		topY += titleH + 10
	}
	legendTopY := topY
	if showLegend && legendH > 0 {
		topY += legendH + 18
	}
	cx := totalW/2 - (minRelX+maxRelX)/2
	cy := topY - minRelY
	totalH := topY + plotH + radarPadY

	d := Diagram{
		Kind: "radar",
		W:    totalW,
		H:    totalH,
	}

	if titleWrapped != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  titleWrapped,
			X:     radarPadX,
			Y:     radarPadY,
			W:     max(titleW+2, totalW-2*radarPadX),
			H:     titleH,
			Size:  radarTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	if showLegend {
		for _, c := range curves {
			dotX := radarPadX + c.legX + 5
			dotY := legendTopY + c.legY + c.legH/2
			d.Ops = append(d.Ops, DrawOp{
				Verbs: circleVerbs(dotX, dotY, 4.5),
				Fill:  Ink{Kind: InkToneSolid, Tone: c.tone},
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  c.label,
				X:     radarPadX + c.legX + 14,
				Y:     legendTopY + c.legY,
				W:     c.legW + 4,
				H:     c.legH,
				Size:  radarLegendSize,
				Align: -1,
				Ink:   Ink{Kind: InkText},
			})
		}
	}

	ptAt := func(idx int, frac float32) [2]float32 {
		ang := -math.Pi/2 + float64(idx)*2*math.Pi/float64(n)
		return [2]float32{
			cx + float32(math.Cos(ang))*R*frac,
			cy + float32(math.Sin(ang))*R*frac,
		}
	}

	// 1. Graticule rings (outermost filled softly, inner rings dashed).
	for k := ticks; k >= 1; k-- {
		frac := float32(k) / float32(ticks)
		var verbs []PathVerb
		if graticule == "circle" {
			verbs = circleVerbs(cx, cy, R*frac)
		} else {
			verbs = make([]PathVerb, 0, n+1)
			for i := 0; i < n; i++ {
				op := byte('L')
				if i == 0 {
					op = 'M'
				}
				verbs = append(verbs, PathVerb{Op: op, P: [3][2]float32{ptAt(i, frac)}})
			}
			verbs = append(verbs, PathVerb{Op: 'Z'})
		}
		if k == ticks {
			d.Ops = append(d.Ops,
				DrawOp{
					Verbs: verbs,
					Fill:  Ink{Kind: InkToneFill, Tone: toneGray},
					Alpha: 0.48,
				},
				DrawOp{
					Verbs:  verbs,
					Stroke: Ink{Kind: InkCardLine},
					Width:  1.2,
				},
			)
		} else {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkCardLine},
				Width:  1.0,
				Dash:   true,
				Alpha:  0.75,
			})
		}
	}

	// 2. Radial spokes from center to each axis tip.
	for i := 0; i < n; i++ {
		tip := ptAt(i, 1)
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{{cx, cy}}},
				{Op: 'L', P: [3][2]float32{tip}},
			},
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
			Alpha:  0.75,
		})
	}

	// 3. Data curves: translucent polygon fill, crisp solid outline, and paper-halo vertex dots.
	span := scaleMax - scaleMin
	for _, c := range curves {
		pts := make([][2]float32, n)
		verbs := make([]PathVerb, 0, n+1)
		for i, v := range c.vals {
			frac := float32((v - scaleMin) / span)
			if frac < 0 {
				frac = 0
			} else if frac > 1 {
				frac = 1
			}
			pts[i] = ptAt(i, frac)
			op := byte('L')
			if i == 0 {
				op = 'M'
			}
			verbs = append(verbs, PathVerb{Op: op, P: [3][2]float32{pts[i]}})
		}
		verbs = append(verbs, PathVerb{Op: 'Z'})
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs: verbs,
				Fill:  Ink{Kind: InkToneSolid, Tone: c.tone},
				Alpha: 0.18,
			},
			DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkToneSolid, Tone: c.tone},
				Width:  2.0,
			},
		)
		for _, p := range pts {
			d.Ops = append(d.Ops,
				DrawOp{
					Verbs: circleVerbs(p[0], p[1], 4.2),
					Fill:  Ink{Kind: InkPaper},
				},
				DrawOp{
					Verbs: circleVerbs(p[0], p[1], 2.8),
					Fill:  Ink{Kind: InkToneSolid, Tone: c.tone},
				},
			)
		}
	}

	// 4. Numeric tick labels along top spoke with a compact translucent paper halo so
	// crossed data curves stay softly continuous while tick digits remain crisp and clear.
	for k := 1; k <= ticks; k++ {
		val := scaleMin + span*float64(k)/float64(ticks)
		txt := formatRadarNum(val)
		tw, th := measure(txt, radarTickSize, false)
		padX := float32(2.5)
		padY := float32(0.5)
		pillX := cx + 5.5
		pillY := cy - R*float32(k)/float32(ticks) - th/2 - padY
		pillW := tw + 2*padX
		pillH := th + 2*padY
		d.Ops = append(d.Ops, DrawOp{
			X:      pillX,
			Y:      pillY,
			W:      pillW,
			H:      pillH,
			Radius: 3,
			Fill:   Ink{Kind: InkPaper},
			Alpha:  0.52,
		})
		d.Labels = append(d.Labels, LabelOp{
			Text:  txt,
			X:     pillX,
			Y:     pillY + padY,
			W:     pillW,
			H:     th,
			Size:  radarTickSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// 5. Axis labels positioned radially outside the outer ring.
	for i, ax := range axes {
		lx, ly, align := radarAxisLabelBox(i, n, R, ax.w, ax.h)
		d.Labels = append(d.Labels, LabelOp{
			Text:  ax.wrapped,
			X:     cx + lx,
			Y:     cy + ly,
			W:     ax.w + 2,
			H:     ax.h,
			Size:  radarAxisSize,
			Bold:  true,
			Align: align,
			Ink:   Ink{Kind: InkText},
		})
	}

	return d, nil
}

func radarAxisLabelBox(idx, n int, R, w, h float32) (x, y float32, align int) {
	ang := -math.Pi/2 + float64(idx)*2*math.Pi/float64(n)
	cos := float32(math.Cos(ang))
	sin := float32(math.Sin(ang))
	px := cos * (R + 18)
	py := sin * (R + 16)
	switch {
	case cos > 0.22:
		align = -1
		x = px
	case cos < -0.22:
		align = 1
		x = px - w
	default:
		align = 0
		x = px - w/2
	}
	switch {
	case sin < -0.75:
		y = py - h
	case sin > 0.75:
		y = py
	default:
		y = py - h/2
	}
	return x, y, align
}

func formatRadarNum(v float64) string {
	if math.Abs(v) < 1e-9 {
		return "0"
	}
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

func isQuoteBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', ',', ':', '[', '{', '(', '=', ';':
		return true
	}
	return false
}

func radarBraceDelta(s string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if (c == '"' || c == '\'') && (i == 0 || isQuoteBoundary(s[i-1])) {
			quote = c
			continue
		}
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	return depth
}

func isRadarTopKeyword(t string) bool {
	low := strings.ToLower(t)
	for _, kw := range []string{"axis", "curve", "graticule", "showlegend", "ticks", "max", "min", "title", "acctitle", "accdescr"} {
		if strings.HasPrefix(low, kw) && (len(t) == len(kw) || t[len(kw)] == ' ' || t[len(kw)] == '\t' || t[len(kw)] == ':' || t[len(kw)] == '{') {
			return true
		}
	}
	return false
}

func splitTopLevelComma(s string) []string {
	return splitTopLevelDelim(s, false)
}

type delimPart struct {
	text  string
	start int
}

func splitTopLevelDelim(s string, splitNewline bool) []string {
	raw := splitTopLevelDelimParts(s, splitNewline)
	out := make([]string, len(raw))
	for i, p := range raw {
		out[i] = p.text
	}
	return out
}

func splitTopLevelDelimParts(s string, splitNewline bool) []delimPart {
	var parts []delimPart
	start := 0
	var quote byte
	depthBrack, depthBrace := 0, 0
	addPart := func(from, to int) {
		seg := s[from:to]
		lead := len(seg) - len(strings.TrimLeft(seg, " \t\r\n"))
		trimmed := strings.TrimSpace(seg)
		parts = append(parts, delimPart{text: trimmed, start: from + lead})
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			if i == 0 || isQuoteBoundary(s[i-1]) {
				quote = c
			}
		case '[':
			depthBrack++
		case ']':
			if depthBrack > 0 {
				depthBrack--
			}
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		case ',':
			if depthBrack == 0 && depthBrace == 0 {
				addPart(start, i)
				start = i + 1
			}
		case '\n':
			if splitNewline && depthBrack == 0 && depthBrace == 0 {
				addPart(start, i)
				start = i + 1
			}
		}
	}
	addPart(start, len(s))
	return parts
}

func parseRadarIDLabel(raw string) (id, label string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("empty identifier")
	}
	if lb := strings.IndexByte(s, '['); lb >= 0 {
		if !strings.HasSuffix(s, "]") {
			return "", "", fmt.Errorf("unclosed bracket in %q", s)
		}
		id = strings.TrimSpace(s[:lb])
		label = unquoteMermaidText(strings.TrimSpace(s[lb+1 : len(s)-1]))
		if id == "" {
			id = label
		}
		if id == "" {
			return "", "", fmt.Errorf("empty identifier in %q", s)
		}
		return id, label, nil
	}
	id = unquoteMermaidText(s)
	return id, id, nil
}

func parseRadarAxes(rest string) ([][2]string, error) {
	if strings.TrimSpace(rest) == "" {
		return nil, errors.New("axis statement requires at least one axis")
	}
	items := splitTopLevelComma(rest)
	var out [][2]string
	for _, it := range items {
		if it == "" {
			continue
		}
		id, label, err := parseRadarIDLabel(it)
		if err != nil {
			return nil, err
		}
		out = append(out, [2]string{id, label})
	}
	if len(out) == 0 {
		return nil, errors.New("axis statement requires at least one axis")
	}
	return out, nil
}

func parseRadarCurves(rest string, lineNo int) ([]*radarCurve, error) {
	if strings.TrimSpace(rest) == "" {
		return nil, fmt.Errorf("line %d: curve statement requires a curve definition", lineNo)
	}
	items := splitTopLevelDelimParts(rest, false)
	var out []*radarCurve
	for _, item := range items {
		it := item.text
		if it == "" {
			continue
		}
		itemLine := lineNo + strings.Count(rest[:item.start], "\n")
		lb := strings.IndexByte(it, '{')
		rb := strings.LastIndexByte(it, '}')
		if lb < 0 || rb < lb {
			return nil, fmt.Errorf("line %d: curve %q missing {values}", itemLine, it)
		}
		if strings.TrimSpace(it[rb+1:]) != "" {
			return nil, fmt.Errorf("line %d: unexpected trailing text in curve %q", itemLine, it)
		}
		id, label, err := parseRadarIDLabel(strings.TrimSpace(it[:lb]))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", itemLine, err)
		}
		if label == "" {
			label = id
		}
		bodyOffset := item.start + lb + 1
		body := it[lb+1 : rb]
		if strings.TrimSpace(body) == "" {
			return nil, fmt.Errorf("line %d: curve %q has no values", itemLine, id)
		}
		entries := splitTopLevelDelimParts(body, true)
		c := &radarCurve{id: id, label: label, lineNo: itemLine}
		sawNamed, sawPos := false, false
		for _, ep := range entries {
			e := ep.text
			if e == "" {
				continue
			}
			entryLine := lineNo + strings.Count(rest[:bodyOffset+ep.start], "\n")
			if colon := strings.IndexByte(e, ':'); colon >= 0 {
				sawNamed = true
				k := unquoteMermaidText(strings.TrimSpace(e[:colon]))
				vs := strings.TrimSpace(e[colon+1:])
				v, err := strconv.ParseFloat(vs, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("line %d: invalid curve value %q", entryLine, vs)
				}
				if c.named == nil {
					c.named = make(map[string]float64)
					c.namedLine = make(map[string]int)
				}
				c.named[k] = v
				c.namedLine[k] = entryLine
			} else {
				sawPos = true
				v, err := strconv.ParseFloat(strings.TrimSpace(e), 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("line %d: invalid curve value %q", entryLine, e)
				}
				c.vals = append(c.vals, v)
			}
		}
		if sawNamed && sawPos {
			return nil, fmt.Errorf("line %d: curve %q mixes positional and named values", itemLine, id)
		}
		c.isNamed = sawNamed
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("line %d: curve statement requires a curve definition", lineNo)
	}
	return out, nil
}
