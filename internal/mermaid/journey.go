package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type jrnTask struct {
	name    string
	wrapped string
	score   float64
	actors  []int
	lineNo  int
	x, w    float32
	textH   float32
}

type jrnSection struct {
	name  string
	tone  uint8
	tasks []*jrnTask
	x, w  float32
}

const (
	jrnPadX       float32 = 24
	jrnPadY       float32 = 22
	jrnTitleSize  float32 = 15
	jrnSecSize    float32 = 12.5
	jrnTaskSize   float32 = 12
	jrnAxisSize   float32 = 11
	jrnScoreSize  float32 = 11
	jrnLegendSize float32 = 11.5
	jrnAxisW      float32 = 34
	jrnSecH       float32 = 30
	jrnSecGap     float32 = 16
	jrnTaskGap    float32 = 10
	jrnMinTaskW   float32 = 104
	jrnMaxTaskW   float32 = 148
	jrnFaceR      float32 = 13
	jrnPlotH      float32 = 148
)

func layoutJourney(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("journey diagram has no tasks")
	}

	title := strings.TrimSpace(fmTitle)
	var sections []*jrnSection
	var actorNames []string
	actorIdx := make(map[string]int)

	ensureActor := func(name string) int {
		if idx, ok := actorIdx[name]; ok {
			return idx
		}
		idx := len(actorNames)
		actorNames = append(actorNames, name)
		actorIdx[name] = idx
		return idx
	}
	ensureSection := func(name string) *jrnSection {
		s := &jrnSection{name: name}
		sections = append(sections, s)
		return s
	}

	inAccDescr := false
	taskCount := 0

	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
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
		case strings.HasPrefix(low, "section") && (len(t) == 7 || t[7] == ' ' || t[7] == '\t'):
			ensureSection(strings.TrimSpace(t[7:]))
			continue
		}

		tkName, score, actors, err := parseJourneyTask(t)
		if err != nil {
			return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if len(sections) == 0 {
			ensureSection("")
		}
		sec := sections[len(sections)-1]
		var aIDs []int
		for _, a := range actors {
			aIDs = append(aIDs, ensureActor(a))
		}
		sec.tasks = append(sec.tasks, &jrnTask{
			name:   tkName,
			score:  score,
			actors: aIDs,
			lineNo: lineNo,
		})
		taskCount++
	}

	if taskCount == 0 {
		return Diagram{}, errors.New("journey diagram has no tasks")
	}

	// Drop empty sections and assign tones.
	var nonEmpty []*jrnSection
	for _, s := range sections {
		if len(s.tasks) > 0 {
			nonEmpty = append(nonEmpty, s)
		}
	}
	sections = nonEmpty
	for i, s := range sections {
		s.tone = chartToneAt(i)
	}

	// Determine score scale bounds (default [1, 5], expanding cleanly if data falls outside).
	minScore, maxScore := 1.0, 5.0
	for _, s := range sections {
		for _, tk := range s.tasks {
			if tk.score < minScore {
				minScore = math.Floor(tk.score)
			}
			if tk.score > maxScore {
				maxScore = math.Ceil(tk.score)
			}
		}
	}
	if maxScore <= minScore {
		maxScore = minScore + 4
	}

	// Choose uniform task card width and ensure every section header fits cleanly.
	taskW := jrnMinTaskW
	if taskCount <= 4 {
		taskW = 128
	} else if taskCount <= 6 {
		taskW = 114
	}

	var maxCardTextH float32
	maxActorRows := 0
	for _, sec := range sections {
		// Ensure single-task sections are wide enough to fit their section title.
		secMinW := float32(0)
		if sec.name != "" {
			sw, _ := measure(sec.name, jrnSecSize, true)
			secMinW = sw + 22
		}
		n := len(sec.tasks)
		perTaskW := taskW
		if curSecW := float32(n)*perTaskW + float32(n-1)*jrnTaskGap; secMinW > curSecW {
			perTaskW = min(jrnMaxTaskW+40, (secMinW-float32(n-1)*jrnTaskGap)/float32(n))
		}
		for _, tk := range sec.tasks {
			w := perTaskW
			// Widen the task card cleanly (within cap) when a single word/hyphenated segment
			// such as "Internationalization-" barely exceeds the default card width.
			for _, tok := range clsTokenizeWrap(tk.name) {
				if tok == " " {
					continue
				}
				if tw, _ := measure(tok, jrnTaskSize, false); tw+20 > w {
					w = min(jrnMaxTaskW+44, tw+20)
				}
			}
			tk.w = w
			wrapped, _, th := wrapJourneyText(tk.name, jrnTaskSize, w-16, measure)
			tk.wrapped = wrapped
			tk.textH = th
			maxCardTextH = max(maxCardTextH, th)
			if len(tk.actors) > 0 {
				dotsPerRow := max(1, int((w-18)/12))
				rows := (len(tk.actors) + dotsPerRow - 1) / dotsPerRow
				maxActorRows = max(maxActorRows, rows)
			}
		}
	}

	actorBarH := float32(0)
	if maxActorRows > 0 {
		actorBarH = float32(maxActorRows)*12 + 8
	}
	cardH := max(54, actorBarH+maxCardTextH+18)

	// Measure total horizontal content width.
	showSecHeader := len(sections) > 1 || (len(sections) == 1 && sections[0].name != "")
	curX := jrnPadX + jrnAxisW
	for si, sec := range sections {
		if si > 0 {
			curX += jrnSecGap
		}
		sec.x = curX
		for ti, tk := range sec.tasks {
			if ti > 0 {
				curX += jrnTaskGap
			}
			tk.x = curX
			curX += tk.w
		}
		sec.w = curX - sec.x
	}
	contentRight := curX
	contentW := contentRight - jrnPadX

	// Measure actor legend items first so totalW always accommodates the widest actor name.
	type legItem struct {
		name string
		tone uint8
		w    float32
		x, y float32
	}
	var legend []legItem
	var legTotalW, maxLegItemW float32
	for i, an := range actorNames {
		aw, _ := measure(an, jrnLegendSize, false)
		iw := aw + 18
		if i > 0 {
			legTotalW += 12
		}
		legTotalW += iw
		maxLegItemW = max(maxLegItemW, iw)
		legend = append(legend, legItem{name: an, tone: chartToneAt(i), w: iw})
	}
	_, legH := measure("Ag", jrnLegendSize, false)

	// Wrap long titles cleanly at max(contentW, 560) and expand totalW so neither
	// title nor any single actor legend item can ever be clipped in PDF or HTML SVG.
	var titleW, titleH float32
	if title != "" {
		maxTitleW := max(max(contentW, maxLegItemW), float32(560))
		title, titleW, titleH = wrapClassText(title, jrnTitleSize, true, maxTitleW, measure)
	}
	totalW := max(contentRight+jrnPadX, max(titleW+2*jrnPadX, maxLegItemW+2*jrnPadX))

	// If title or actor legend widened the diagram past the task columns, center the
	// task stage columns cleanly within totalW so single-task journeys look balanced.
	axisLeft := jrnPadX
	if extraW := totalW - (contentRight + jrnPadX); extraW > 1 {
		shift := extraW / 2
		axisLeft += shift
		for _, sec := range sections {
			sec.x += shift
			for _, tk := range sec.tasks {
				tk.x += shift
			}
		}
		contentRight += shift
	}

	topY := jrnPadY
	legendOnOwnRow := len(legend) > 0 && titleW > 0 && titleW+24+legTotalW > totalW-2*jrnPadX
	if title != "" {
		if !legendOnOwnRow && len(legend) > 0 {
			// Place legend right-aligned on the title row.
			lx := totalW - jrnPadX - legTotalW
			ly := topY + (titleH-legH)/2
			for i := range legend {
				legend[i].x = lx
				legend[i].y = ly
				lx += legend[i].w + 12
			}
		}
		topY += titleH + 14
	}
	if len(legend) > 0 && (title == "" || legendOnOwnRow) {
		// Wrap legend cleanly onto one or more rows inside [jrnPadX, totalW-jrnPadX].
		lx := jrnPadX
		ly := topY
		maxRowX := totalW - jrnPadX
		for i := range legend {
			if lx > jrnPadX && lx+legend[i].w > maxRowX {
				lx = jrnPadX
				ly += legH + 8
			}
			legend[i].x = lx
			legend[i].y = ly
			lx += legend[i].w + 12
		}
		topY = ly + legH + 14
	}

	secY := topY
	cardY := secY
	if showSecHeader {
		cardY = secY + jrnSecH + 10
	}
	plotTop := cardY + cardH + 34
	plotBot := plotTop + jrnPlotH
	totalH := plotBot + jrnFaceR + 24 + jrnPadY

	yForScore := func(sc float64) float32 {
		f := (sc - minScore) / (maxScore - minScore)
		f = max(0, min(1, f))
		return plotBot - float32(f)*(plotBot-plotTop)
	}

	d := Diagram{
		Kind: "journey",
		W:    totalW,
		H:    totalH,
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     jrnPadX,
			Y:     jrnPadY,
			W:     titleW + 4,
			H:     titleH,
			Size:  jrnTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	// Actor legend items.
	for _, li := range legend {
		d.Ops = append(d.Ops, DrawOp{
			Verbs: circleVerbs(li.x+4.5, li.y+legH/2, 4.2),
			Fill:  Ink{Kind: InkToneSolid, Tone: li.tone},
		})
		d.Labels = append(d.Labels, LabelOp{
			Text:  li.name,
			X:     li.x + 13,
			Y:     li.y,
			W:     li.w - 13,
			H:     legH,
			Size:  jrnLegendSize,
			Align: -1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// 1. Section column backdrops and headers.
	for _, sec := range sections {
		d.Ops = append(d.Ops, DrawOp{
			X:      sec.x - 4,
			Y:      secY - 4,
			W:      sec.w + 8,
			H:      (plotBot + jrnFaceR + 20) - (secY - 4),
			Radius: 12,
			Fill:   Ink{Kind: InkToneFill, Tone: sec.tone},
			Alpha:  0.32,
		})
		if showSecHeader && sec.name != "" {
			d.Ops = append(d.Ops, DrawOp{
				X:      sec.x,
				Y:      secY,
				W:      sec.w,
				H:      jrnSecH,
				Radius: 8,
				Fill:   Ink{Kind: InkToneFill, Tone: sec.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: sec.tone},
				Width:  1.2,
			})
			secText := clsTruncateText(sec.name, jrnSecSize, sec.w-14, measure)
			_, sh := measure(secText, jrnSecSize, true)
			d.Labels = append(d.Labels, LabelOp{
				Text:  secText,
				X:     sec.x + 6,
				Y:     secY + (jrnSecH-sh)/2,
				W:     sec.w - 12,
				H:     sh,
				Size:  jrnSecSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: sec.tone},
			})
		}
	}

	// 2. Horizontal satisfaction score guide lines (high / mid / low).
	midScore := math.Round((minScore + maxScore) / 2)
	guideScores := []float64{maxScore, midScore, minScore}
	for _, gs := range guideScores {
		gy := yForScore(gs)
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  lineVerbs(axisLeft+jrnAxisW-6, gy, contentRight+4, gy),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
			Alpha:  0.65,
			Dash:   true,
		})
		lbl := formatChartNum(gs)
		lw, lh := measure(lbl, jrnAxisSize, false)
		d.Ops = append(d.Ops, DrawOp{
			Verbs: circleVerbs(axisLeft+6, gy, 3.2),
			Fill:  Ink{Kind: InkToneSolid, Tone: journeyScoreTone(gs)},
		})
		d.Labels = append(d.Labels, LabelOp{
			Text:  lbl,
			X:     axisLeft + 12,
			Y:     gy - lh/2,
			W:     lw + 4,
			H:     lh,
			Size:  jrnAxisSize,
			Align: -1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// 3. Task cards and vertical connectors down to the satisfaction curve.
	type jrnPt struct {
		x, y  float32
		score float64
		tone  uint8
	}
	var pts []jrnPt
	for _, sec := range sections {
		for _, tk := range sec.tasks {
			tcx := tk.x + tk.w/2
			sy := yForScore(tk.score)
			pts = append(pts, jrnPt{x: tcx, y: sy, score: tk.score, tone: journeyScoreTone(tk.score)})

			// Vertical guide line from card bottom to score dot.
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(tcx, cardY+cardH, tcx, sy),
				Stroke: Ink{Kind: InkToneLine, Tone: sec.tone},
				Width:  1.2,
				Alpha:  0.85,
				Dash:   true,
			})

			// Task card body.
			d.Ops = append(d.Ops, DrawOp{
				X:      tk.x,
				Y:      cardY,
				W:      tk.w,
				H:      cardH,
				Radius: 8,
				Fill:   Ink{Kind: InkCard},
				Stroke: Ink{Kind: InkCardLine},
				Width:  1.1,
				Shadow: true,
			})

			// Actor color dots at top of card.
			if len(tk.actors) > 0 {
				dotsPerRow := max(1, int((tk.w-18)/12))
				for ai, aID := range tk.actors {
					row := ai / dotsPerRow
					col := ai % dotsPerRow
					dx := tk.x + 12 + float32(col)*12
					dy := cardY + 12 + float32(row)*12
					d.Ops = append(d.Ops, DrawOp{
						Verbs: circleVerbs(dx, dy, 3.8),
						Fill:  Ink{Kind: InkToneSolid, Tone: chartToneAt(aID)},
					})
				}
			}

			// Centered wrapped task label.
			textAreaTop := cardY + actorBarH + 4
			textAreaH := cardH - actorBarH - 8
			d.Labels = append(d.Labels, LabelOp{
				Text:  tk.wrapped,
				X:     tk.x + 7,
				Y:     textAreaTop + (textAreaH-tk.textH)/2,
				W:     tk.w - 14,
				H:     tk.textH,
				Size:  jrnTaskSize,
				Align: 0,
				Ink:   Ink{Kind: InkText},
			})
		}
	}

	// 4. Smooth cubic Bezier satisfaction curve connecting consecutive points.
	if len(pts) >= 2 {
		verbs := make([]PathVerb, 0, len(pts))
		verbs = append(verbs, PathVerb{Op: 'M', P: [3][2]float32{{pts[0].x, pts[0].y}}})
		for i := 0; i < len(pts)-1; i++ {
			p0, p1 := pts[i], pts[i+1]
			cx := (p0.x + p1.x) / 2
			verbs = append(verbs, PathVerb{
				Op: 'C',
				P:  [3][2]float32{{cx, p0.y}, {cx, p1.y}, {p1.x, p1.y}},
			})
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  verbs,
			Stroke: Ink{Kind: InkToneSolid, Tone: toneBlue},
			Width:  2.3,
			Alpha:  0.72,
		})
	}

	// 5. Sentiment vector face badges + numeric score below each point.
	for _, pt := range pts {
		appendJourneyFace(&d, pt.x, pt.y, pt.score, pt.tone)
		scStr := formatChartNum(pt.score)
		sw, sh := measure(scStr, jrnScoreSize, true)
		d.Labels = append(d.Labels, LabelOp{
			Text:  scStr,
			X:     pt.x - (sw+4)/2,
			Y:     pt.y + jrnFaceR + 4,
			W:     sw + 4,
			H:     sh,
			Size:  jrnScoreSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkToneText, Tone: pt.tone},
		})
	}

	return d, nil
}

func journeyScoreTone(score float64) uint8 {
	switch {
	case score >= 4.5:
		return toneGreen
	case score >= 3.5:
		return toneTeal
	case score >= 2.5:
		return toneYellow
	case score >= 1.5:
		return toneOrange
	default:
		return toneRed
	}
}

func appendJourneyFace(d *Diagram, cx, cy float32, score float64, tone uint8) {
	// Paper halo ring so the connecting curve breaks cleanly around the badge.
	d.Ops = append(d.Ops, DrawOp{
		Verbs: circleVerbs(cx, cy, jrnFaceR+2.2),
		Fill:  Ink{Kind: InkPaper},
	})
	// Tinted face circle with sentiment stroke.
	d.Ops = append(d.Ops, DrawOp{
		Verbs:  circleVerbs(cx, cy, jrnFaceR),
		Fill:   Ink{Kind: InkToneFill, Tone: tone},
		Stroke: Ink{Kind: InkToneSolid, Tone: tone},
		Width:  1.9,
	})
	// Eyes.
	d.Ops = append(d.Ops,
		DrawOp{Verbs: circleVerbs(cx-4.2, cy-2.4, 1.45), Fill: Ink{Kind: InkToneText, Tone: tone}},
		DrawOp{Verbs: circleVerbs(cx+4.2, cy-2.4, 1.45), Fill: Ink{Kind: InkToneText, Tone: tone}},
	)
	// Mouth curve matching sentiment score.
	var mouth []PathVerb
	switch {
	case score >= 3.5:
		depth := float32(4.2)
		if score >= 4.5 {
			depth = 6.2
		}
		mouth = []PathVerb{
			{Op: 'M', P: [3][2]float32{{cx - 4.8, cy + 2.0}}},
			{Op: 'C', P: [3][2]float32{{cx - 2.2, cy + 2.0 + depth}, {cx + 2.2, cy + 2.0 + depth}, {cx + 4.8, cy + 2.0}}},
		}
	case score >= 2.5:
		mouth = lineVerbs(cx-4.4, cy+4.0, cx+4.4, cy+4.0)
	default:
		arch := float32(3.2)
		if score < 1.5 {
			arch = 5.0
		}
		mouth = []PathVerb{
			{Op: 'M', P: [3][2]float32{{cx - 4.6, cy + 5.6}}},
			{Op: 'C', P: [3][2]float32{{cx - 2.0, cy + 5.6 - arch}, {cx + 2.0, cy + 5.6 - arch}, {cx + 4.6, cy + 5.6}}},
		}
	}
	d.Ops = append(d.Ops, DrawOp{
		Verbs:  mouth,
		Stroke: Ink{Kind: InkToneText, Tone: tone},
		Width:  1.75,
	})
}

func parseJourneyTask(line string) (name string, score float64, actors []string, err error) {
	parts := strings.Split(line, ":")
	if len(parts) < 2 {
		return "", 0, nil, fmt.Errorf("expected \"task: score[: actors]\", got %q", line)
	}
	// Try "task : score : actor1, actor2" first, then "task : score".
	if len(parts) >= 3 {
		if sc, ok := parseJourneyScore(parts[len(parts)-2]); ok {
			name = strings.TrimSpace(strings.Join(parts[:len(parts)-2], ":"))
			if name == "" {
				return "", 0, nil, errors.New("journey task name must not be empty")
			}
			for _, a := range strings.Split(parts[len(parts)-1], ",") {
				if trimmed := strings.TrimSpace(a); trimmed != "" {
					actors = append(actors, trimmed)
				}
			}
			return name, sc, actors, nil
		}
	}
	if sc, ok := parseJourneyScore(parts[len(parts)-1]); ok {
		name = strings.TrimSpace(strings.Join(parts[:len(parts)-1], ":"))
		if name == "" {
			return "", 0, nil, errors.New("journey task name must not be empty")
		}
		return name, sc, nil, nil
	}
	return "", 0, nil, fmt.Errorf("invalid journey score in %q", line)
}

func parseJourneyScore(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func wrapJourneyText(text string, size, maxW float32, measure MeasureFunc) (string, float32, float32) {
	return wrapClassText(text, size, false, maxW, measure)
}
