package mermaid

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type timelinePeriod struct {
	label      string
	events     []string
	sectionIdx int // -1 when outside any explicit section
}

type timelineSection struct {
	label string
}

type timelineDoc struct {
	title    string
	sections []timelineSection
	periods  []timelinePeriod
}

var timelinePalette = [][3]uint8{
	{64, 132, 232}, // Blue
	{36, 168, 136}, // Teal
	{126, 98, 224}, // Indigo
	{228, 136, 48}, // Amber
	{216, 86, 132}, // Rose
	{88, 168, 72},  // Green
}

func layoutTimeline(lines []string, fmTitle string, measure MeasureFunc) (Diagram, error) {
	doc, err := parseTimeline(lines, fmTitle)
	if err != nil {
		return Diagram{}, err
	}

	const (
		padX          = float32(24)
		rightArrowPad = float32(44) // 34pt axis arrow extension + 10pt outer breathing room
		padY          = float32(20)
		minColW       = float32(128)
		maxColW       = float32(220)
		colGap        = float32(20)

		titleFontSize   = float32(16)
		sectionFontSize = float32(13)
		periodFontSize  = float32(13)
		eventFontSize   = float32(12.5)

		secPadX    = float32(14)
		secPadY    = float32(8)
		periodPadX = float32(16)
		periodPadY = float32(10)
		eventPadX  = float32(14)
		eventPadY  = float32(9)
		eventGapY  = float32(10)
	)

	nCols := len(doc.periods)
	colW := make([]float32, nCols)
	wrappedPeriods := make([]string, nCols)
	periodTextH := make([]float32, nCols)
	wrappedEvents := make([][]string, nCols)
	eventTextH := make([][]float32, nCols)

	maxPeriodH := float32(0)
	for i, p := range doc.periods {
		maxTextW := maxColW - 2*periodPadX
		wp, pw, ph := wrapTimelineText(p.label, periodFontSize, true, maxTextW, measure)
		wrappedPeriods[i] = wp
		periodTextH[i] = ph
		w := max(minColW, pw+2*periodPadX)

		evMaxTextW := maxColW - 2*eventPadX
		wrappedEvents[i] = make([]string, len(p.events))
		eventTextH[i] = make([]float32, len(p.events))
		for j, ev := range p.events {
			we, ew, eh := wrapTimelineText(ev, eventFontSize, false, evMaxTextW, measure)
			wrappedEvents[i][j] = we
			eventTextH[i][j] = eh
			w = max(w, ew+2*eventPadX)
		}
		colW[i] = min(maxColW, w)
		maxPeriodH = max(maxPeriodH, ph)
	}

	// Build contiguous column spans for sections that contain at least one period.
	type secSpan struct {
		idx      int
		label    string
		startCol int
		endCol   int
		textH    float32
	}
	var secSpans []secSpan
	for i, p := range doc.periods {
		if p.sectionIdx < 0 {
			continue
		}
		if len(secSpans) > 0 && secSpans[len(secSpans)-1].idx == p.sectionIdx {
			secSpans[len(secSpans)-1].endCol = i
		} else {
			secSpans = append(secSpans, secSpan{
				idx:      p.sectionIdx,
				label:    doc.sections[p.sectionIdx].label,
				startCol: i,
				endCol:   i,
			})
		}
	}

	// Expand columns if an explicit section title is wider than its column span.
	maxSectionH := float32(0)
	for i := range secSpans {
		sp := &secSpans[i]
		spanCount := sp.endCol - sp.startCol + 1
		spanW := float32(spanCount-1) * colGap
		for c := sp.startCol; c <= sp.endCol; c++ {
			spanW += colW[c]
		}
		sw, sh := measure(sp.label, sectionFontSize, true)
		needW := sw + 2*secPadX
		if needW > spanW {
			maxAllowed := float32(spanCount)*maxColW + float32(spanCount-1)*colGap
			if needW <= maxAllowed {
				extra := (needW - spanW) / float32(spanCount)
				for c := sp.startCol; c <= sp.endCol; c++ {
					colW[c] += extra
				}
				spanW = needW
			} else {
				// Cap expansion and wrap the section label to fit.
				extra := (maxAllowed - spanW) / float32(spanCount)
				if extra > 0 {
					for c := sp.startCol; c <= sp.endCol; c++ {
						colW[c] += extra
					}
					spanW = maxAllowed
				}
				var wrapped string
				wrapped, _, sh = wrapTimelineText(sp.label, sectionFontSize, true, max(24, spanW-2*secPadX), measure)
				sp.label = wrapped
			}
		}
		sp.textH = sh
		maxSectionH = max(maxSectionH, sh)
	}

	// Compute column X positions and total width.
	colX := make([]float32, nCols)
	curX := padX
	for i := range nCols {
		colX[i] = curX
		curX += colW[i]
		if i+1 < nCols {
			curX += colGap
		}
	}
	colsRight := curX
	bodyW := colsRight - padX
	totalW := colsRight + rightArrowPad

	var titleText string
	var titleW, titleH float32
	if doc.title != "" {
		maxTitleW := max(float32(560), bodyW)
		titleText, titleW, titleH = wrapTimelineText(doc.title, titleFontSize, true, maxTitleW, measure)
		if titleW+2*padX > totalW {
			shift := (titleW + 2*padX - totalW) / 2
			totalW = titleW + 2*padX
			for i := range colX {
				colX[i] += shift
			}
		}
	}

	periodH := max(float32(38), maxPeriodH+2*periodPadY)
	curY := padY

	var diag Diagram
	diag.Kind = "timeline"

	if titleText != "" {
		diag.Labels = append(diag.Labels, LabelOp{
			Text:  titleText,
			X:     padX,
			Y:     curY,
			W:     totalW - 2*padX,
			H:     titleH,
			Size:  titleFontSize,
			Bold:  true,
			Align: 0,
			Role:  RoleNode,
		})
		curY += titleH + 18
	}

	if len(secSpans) > 0 {
		sectionH := max(float32(32), maxSectionH+2*secPadY)
		for _, sp := range secSpans {
			rgb := timelinePalette[sp.idx%len(timelinePalette)]
			sx := colX[sp.startCol]
			sw := (colX[sp.endCol] + colW[sp.endCol]) - sx
			diag.Shapes = append(diag.Shapes, ShapeOp{
				Kind:   ShapeRound,
				Role:   RoleActor,
				X:      sx,
				Y:      curY,
				W:      sw,
				H:      sectionH,
				Radius: 8,
				Fill:   [4]uint8{rgb[0], rgb[1], rgb[2], 230},
			})
			diag.Labels = append(diag.Labels, LabelOp{
				Text:  sp.label,
				X:     sx + secPadX,
				Y:     curY + secPadY,
				W:     max(8, sw-2*secPadX),
				H:     sectionH - 2*secPadY,
				Size:  sectionFontSize,
				Bold:  true,
				Align: 0,
				Role:  RoleNode,
			})
		}
		curY += sectionH + 12
	}

	periodY := curY
	axisY := periodY + periodH + 20
	eventsStartY := axisY + 22
	maxBottom := axisY + 12

	// Horizontal timeline axis spanning all periods with a trailing arrow.
	axisLeft := colX[0] - 18
	axisRight := colX[nCols-1] + colW[nCols-1] + 34
	diag.Paths = append(diag.Paths, PathOp{
		Points:    [][2]float32{{axisLeft, axisY}, {axisRight, axisY}},
		Style:     EdgeThick,
		EndMarker: MarkerArrow,
		Role:      RoleEdge,
	})

	for i, p := range doc.periods {
		colorIdx := i
		if p.sectionIdx >= 0 {
			colorIdx = p.sectionIdx
		}
		rgb := timelinePalette[colorIdx%len(timelinePalette)]

		cx := colX[i] + colW[i]/2

		// Period card (bottom-aligned above the timeline axis).
		diag.Shapes = append(diag.Shapes, ShapeOp{
			Kind:   ShapeRound,
			Role:   RoleActor,
			X:      colX[i],
			Y:      periodY,
			W:      colW[i],
			H:      periodH,
			Radius: 8,
			Fill:   [4]uint8{rgb[0], rgb[1], rgb[2], 220},
		})
		diag.Labels = append(diag.Labels, LabelOp{
			Text:  wrappedPeriods[i],
			X:     colX[i] + periodPadX,
			Y:     periodY + periodPadY,
			W:     max(8, colW[i]-2*periodPadX),
			H:     periodH - 2*periodPadY,
			Size:  periodFontSize,
			Bold:  true,
			Align: 0,
			Role:  RoleNode,
		})

		// Milestone dot sitting on the main axis.
		diag.Shapes = append(diag.Shapes, ShapeOp{
			Kind: ShapeCircle,
			Role: RoleActor,
			X:    cx - 5,
			Y:    axisY - 5,
			W:    10,
			H:    10,
			Fill: [4]uint8{rgb[0], rgb[1], rgb[2], 240},
		})

		// Vertical dashed guide stem and stacked event cards.
		evY := eventsStartY
		lastStemY := axisY
		for j := range wrappedEvents[i] {
			eh := max(float32(32), eventTextH[i][j]+2*eventPadY)
			diag.Shapes = append(diag.Shapes, ShapeOp{
				Kind:   ShapeRound,
				Role:   RoleNode,
				X:      colX[i],
				Y:      evY,
				W:      colW[i],
				H:      eh,
				Radius: 6,
				Fill:   [4]uint8{rgb[0], rgb[1], rgb[2], 130},
			})
			diag.Labels = append(diag.Labels, LabelOp{
				Text:  wrappedEvents[i][j],
				X:     colX[i] + eventPadX,
				Y:     evY + eventPadY,
				W:     max(8, colW[i]-2*eventPadX),
				H:     eh - 2*eventPadY,
				Size:  eventFontSize,
				Bold:  false,
				Align: 0,
				Role:  RoleNode,
			})
			lastStemY = evY + eh/2
			maxBottom = max(maxBottom, evY+eh)
			evY += eh + eventGapY
		}

		diag.Paths = append(diag.Paths, PathOp{
			Points: [][2]float32{{cx, periodY + periodH}, {cx, lastStemY}},
			Style:  EdgeDashed,
			Role:   RoleFragment,
		})
	}

	diag.W = totalW
	diag.H = maxBottom + padY
	return diag, nil
}

func parseTimeline(lines []string, fmTitle string) (timelineDoc, error) {
	doc := timelineDoc{
		title: normalizeTimelineText(fmTitle),
	}
	curSection := -1
	inAccDescr := false

	for _, ln := range lines[1:] {
		if inAccDescr {
			if strings.Contains(ln, "}") {
				inAccDescr = false
			}
			continue
		}
		if isTimelineAccDirective(ln, &inAccDescr) {
			continue
		}
		if titleArg, ok := timelineKeywordArg(ln, "title"); ok {
			doc.title = normalizeTimelineText(titleArg)
			continue
		}
		if secArg, ok := timelineKeywordArg(ln, "section"); ok {
			secLabel := normalizeTimelineText(secArg)
			if secLabel != "" {
				doc.sections = append(doc.sections, timelineSection{label: secLabel})
				curSection = len(doc.sections) - 1
			}
			continue
		}

		if strings.HasPrefix(ln, ":") {
			if len(doc.periods) == 0 {
				return timelineDoc{}, errors.New("timeline event before any time period")
			}
			parts := splitTimelineColons(ln)
			cur := &doc.periods[len(doc.periods)-1]
			for _, rawEv := range parts[1:] {
				if ev := normalizeTimelineText(rawEv); ev != "" {
					cur.events = append(cur.events, ev)
				}
			}
			continue
		}

		parts := splitTimelineColons(ln)
		periodLabel := normalizeTimelineText(parts[0])
		if periodLabel == "" {
			if len(parts) > 1 {
				return timelineDoc{}, errors.New("timeline event with empty time period")
			}
			continue
		}
		p := timelinePeriod{
			label:      periodLabel,
			sectionIdx: curSection,
		}
		for _, rawEv := range parts[1:] {
			if ev := normalizeTimelineText(rawEv); ev != "" {
				p.events = append(p.events, ev)
			}
		}
		doc.periods = append(doc.periods, p)
	}

	if inAccDescr {
		return timelineDoc{}, errors.New("unclosed accDescr block")
	}
	if len(doc.periods) == 0 {
		return timelineDoc{}, errors.New("timeline has no time periods")
	}
	return doc, nil
}

func isTimelineAccDirective(ln string, inAccDescr *bool) bool {
	low := strings.ToLower(ln)
	if strings.HasPrefix(low, "acctitle") {
		rest := strings.TrimSpace(ln[len("acctitle"):])
		return strings.HasPrefix(rest, ":")
	}
	if strings.HasPrefix(low, "accdescr") {
		rest := strings.TrimSpace(ln[len("accdescr"):])
		if strings.HasPrefix(rest, "{") {
			if !strings.Contains(rest, "}") {
				*inAccDescr = true
			}
			return true
		}
		return strings.HasPrefix(rest, ":")
	}
	return false
}

// timelineKeywordArg recognizes `title <text>` and `section <text>` while
// keeping `<kw> : <event>` free to parse as a time period named `<kw>`.
func timelineKeywordArg(ln, kw string) (string, bool) {
	if len(ln) <= len(kw) || !strings.EqualFold(ln[:len(kw)], kw) {
		return "", false
	}
	if ln[len(kw)] != ' ' && ln[len(kw)] != '\t' {
		return "", false
	}
	rest := strings.TrimSpace(ln[len(kw):])
	if rest == "" || strings.HasPrefix(rest, ":") {
		return "", false
	}
	return rest, true
}

// splitTimelineColons splits on unquoted ASCII ':' event separators while
// preserving URLs (`://`), numeric times (`10:30`), and fullwidth Chinese `：`.
func splitTimelineColons(s string) []string {
	var parts []string
	inQuote := false
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			continue
		}
		if c == '$' {
			if end := mathSpanEndAt(s, i); end > i {
				i = end - 1
				continue
			}
		}
		if c == ':' {
			if i+2 < len(s) && s[i+1] == '/' && s[i+2] == '/' {
				continue
			}
			if i > 0 && i+1 < len(s) && isASCIIDigit(s[i-1]) && isASCIIDigit(s[i+1]) {
				continue
			}
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func normalizeTimelineText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 4 && strings.HasPrefix(s, "\"`") && strings.HasSuffix(s, "`\"") {
		s = s[2 : len(s)-2]
	}
	return strings.TrimSpace(normalizeLabel(s))
}

func wrapTimelineText(text string, size float32, bold bool, maxW float32, measure MeasureFunc) (string, float32, float32) {
	w, h := measure(text, size, bold)
	if maxW <= 0 || w <= maxW {
		return text, w, h
	}
	paras := splitLinesOutsideMath(text)
	var outLines []string
	for _, para := range paras {
		pw, _ := measure(para, size, bold)
		if pw <= maxW || para == "" {
			outLines = append(outLines, para)
			continue
		}
		tokens := tokenizeWrapUnits(para)
		cur := ""
		for _, tok := range tokens {
			if tok == " " && cur == "" {
				continue
			}
			cand := cur + tok
			if cw, _ := measure(cand, size, bold); cw <= maxW {
				cur = cand
				continue
			}
			if cur != "" {
				outLines = append(outLines, strings.TrimRight(cur, " \t"))
				cur = ""
				if tok == " " {
					continue
				}
			}
			if mathSpanEndAt(tok, 0) == len(tok) {
				cur = tok
				continue
			}
			if tw, _ := measure(tok, size, bold); tw <= maxW {
				cur = tok
				continue
			}
			// Token itself exceeds maxW (e.g. a long unbroken identifier): break by runes.
			for _, r := range tok {
				rs := string(r)
				if cur == "" {
					cur = rs
					continue
				}
				if rw, _ := measure(cur+rs, size, bold); rw <= maxW {
					cur += rs
				} else {
					outLines = append(outLines, cur)
					cur = rs
				}
			}
		}
		if cur != "" {
			outLines = append(outLines, strings.TrimRight(cur, " \t"))
		}
	}
	joined := strings.Join(outLines, "\n")
	jw, jh := measure(joined, size, bold)
	return joined, jw, jh
}

func tokenizeWrapUnits(s string) []string {
	var tokens []string
	var buf strings.Builder
	flushASCII := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}
	prevSpace := false
	for i := 0; i < len(s); {
		if s[i] == '$' {
			if end := mathSpanEndAt(s, i); end > i {
				flushASCII()
				prevSpace = false
				tokens = append(tokens, s[i:end])
				i = end
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			flushASCII()
			if !prevSpace {
				tokens = append(tokens, " ")
				prevSpace = true
			}
			i += n
			continue
		}
		prevSpace = false
		if r >= 0x1100 {
			flushASCII()
			tokens = append(tokens, s[i:i+n])
		} else {
			buf.WriteRune(r)
		}
		i += n
	}
	flushASCII()
	return tokens
}
