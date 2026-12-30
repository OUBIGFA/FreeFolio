package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type quadrantPoint struct {
	name string
	x, y float64
	w, h float32
}

const (
	quadPadX       float32 = 24
	quadPadY       float32 = 22
	quadPlotW      float32 = 496
	quadPlotH      float32 = 256
	quadRadius     float32 = 10
	quadTitleSize  float32 = 15
	quadCornerSize float32 = 12
	quadAxisSize   float32 = 12
	quadPointSize  float32 = 12
	quadDotR       float32 = 5.5
)

func layoutQuadrant(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) == 0 {
		return Diagram{}, errors.New("empty quadrantChart diagram")
	}
	title := strings.TrimSpace(fmTitle)
	var xLeft, xRight, yBottom, yTop string
	var qTitles [4]string // index 0..3 -> quadrant-1..quadrant-4
	var points []quadrantPoint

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
		case strings.HasPrefix(lower, "classdef ") || strings.HasPrefix(lower, "classdef\t"):
			continue
		case strings.HasPrefix(lower, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t'):
			if cand := unquoteMermaidText(t[5:]); cand != "" {
				title = cand
			}
		case strings.HasPrefix(lower, "x-axis") && (len(t) == 6 || t[6] == ' ' || t[6] == '\t'):
			xLeft, xRight = parseQuadrantAxis(t[6:])
		case strings.HasPrefix(lower, "y-axis") && (len(t) == 6 || t[6] == ' ' || t[6] == '\t'):
			yBottom, yTop = parseQuadrantAxis(t[6:])
		case strings.HasPrefix(lower, "quadrant-1") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			qTitles[0] = unquoteMermaidText(t[10:])
		case strings.HasPrefix(lower, "quadrant-2") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			qTitles[1] = unquoteMermaidText(t[10:])
		case strings.HasPrefix(lower, "quadrant-3") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			qTitles[2] = unquoteMermaidText(t[10:])
		case strings.HasPrefix(lower, "quadrant-4") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			qTitles[3] = unquoteMermaidText(t[10:])
		default:
			pt, err := parseQuadrantPoint(t)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			pt.w, pt.h = measure(pt.name, quadPointSize, false)
			points = append(points, pt)
		}
	}

	// Measure axis labels to reserve comfortable left & bottom gutters.
	var yTopW, yTopH, yBotW, yBotH float32
	if yTop != "" {
		yTopW, yTopH = measure(yTop, quadAxisSize, false)
	}
	if yBottom != "" {
		yBotW, yBotH = measure(yBottom, quadAxisSize, false)
	}
	leftGutter := quadPadX
	if maxYW := max(yTopW, yBotW); maxYW > 0 {
		leftGutter = max(quadPadX, quadPadX+maxYW+10)
	}

	var xLeftW, xLeftH, xRightW, xRightH float32
	if xLeft != "" {
		xLeftW, xLeftH = measure(xLeft, quadAxisSize, false)
	}
	if xRight != "" {
		xRightW, xRightH = measure(xRight, quadAxisSize, false)
	}
	bottomGutter := quadPadY
	if maxXH := max(xLeftH, xRightH); maxXH > 0 {
		bottomGutter = max(quadPadY, maxXH+24)
	}

	topY := quadPadY
	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, quadTitleSize, true)
		topY += titleH + 16
	}

	plotW := max(quadPlotW, max(xLeftW, xRightW)*2+40)
	plotH := quadPlotH
	px := leftGutter
	py := topY
	totalW := max(px+plotW+quadPadX, titleW+2*quadPadX)
	if totalW > px+plotW+quadPadX {
		plotW = totalW - px - quadPadX
	}
	totalH := py + plotH + bottomGutter

	mx := px + plotW/2
	my := py + plotH/2
	hw := plotW / 2
	hh := plotH / 2

	d := Diagram{
		Kind: "quadrant",
		W:    totalW,
		H:    totalH,
	}

	// 1. Four quadrant soft-tinted rectangles with rounded outer corners.
	// Mermaid numbering: Q1 top-right (blue), Q2 top-left (green), Q3 bottom-left (gray), Q4 bottom-right (orange).
	quadDefs := [4]struct {
		x, y float32
		rad  [4]float32
		tone uint8
	}{
		{mx, py, [4]float32{0, quadRadius, 0, 0}, toneBlue},   // Q1
		{px, py, [4]float32{quadRadius, 0, 0, 0}, toneGreen},  // Q2
		{px, my, [4]float32{0, 0, 0, quadRadius}, toneGray},   // Q3
		{mx, my, [4]float32{0, 0, quadRadius, 0}, toneOrange}, // Q4
	}
	for _, q := range quadDefs {
		d.Ops = append(d.Ops, DrawOp{
			Verbs: roundCornersRectVerbs(q.x, q.y, hw, hh, q.rad),
			Fill:  Ink{Kind: InkToneFill, Tone: q.tone},
		})
	}

	// 2. Center dashed crosshairs & rounded outer frame.
	d.Ops = append(d.Ops,
		DrawOp{
			Verbs:  lineVerbs(mx, py, mx, py+plotH),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.2,
			Dash:   true,
		},
		DrawOp{
			Verbs:  lineVerbs(px, my, px+plotW, my),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.2,
			Dash:   true,
		},
		DrawOp{
			X:      px,
			Y:      py,
			W:      plotW,
			H:      plotH,
			Radius: quadRadius,
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.2,
		},
	)

	// 3. Title, quadrant corner titles, and axis labels.
	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     px,
			Y:     quadPadY,
			W:     plotW,
			H:     titleH,
			Size:  quadTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	type rectBox struct{ x, y, w, h float32 }
	var occupied []rectBox

	for qi := range 4 {
		qt := qTitles[qi]
		if qt == "" {
			continue
		}
		tw, th := measure(qt, quadCornerSize, true)
		var tx, ty float32
		align := -1
		switch qi {
		case 0: // Q1 top-right
			tx, ty, align = px+plotW-12-tw, py+8, 1
		case 1: // Q2 top-left
			tx, ty, align = px+12, py+8, -1
		case 2: // Q3 bottom-left
			tx, ty, align = px+12, py+plotH-8-th, -1
		case 3: // Q4 bottom-right
			tx, ty, align = px+plotW-12-tw, py+plotH-8-th, 1
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  qt,
			X:     tx,
			Y:     ty,
			W:     tw,
			H:     th,
			Size:  quadCornerSize,
			Bold:  true,
			Align: align,
			Ink:   Ink{Kind: InkToneText, Tone: quadDefs[qi].tone},
		})
		occupied = append(occupied, rectBox{tx - 2, ty - 2, tw + 4, th + 4})
	}

	if xLeft != "" {
		lx := px + (hw-xLeftW)/2
		if xRight == "" {
			lx = px + (plotW-xLeftW)/2
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  xLeft,
			X:     lx,
			Y:     py + plotH + 10,
			W:     xLeftW,
			H:     xLeftH,
			Size:  quadAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	if xRight != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  xRight,
			X:     mx + (hw-xRightW)/2,
			Y:     py + plotH + 10,
			W:     xRightW,
			H:     xRightH,
			Size:  quadAxisSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	if yTop != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  yTop,
			X:     px - 10 - yTopW,
			Y:     py + (hh-yTopH)/2,
			W:     yTopW,
			H:     yTopH,
			Size:  quadAxisSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}
	if yBottom != "" {
		by := my + (hh-yBotH)/2
		if yTop == "" {
			by = py + (plotH-yBotH)/2
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  yBottom,
			X:     px - 10 - yBotW,
			Y:     by,
			W:     yBotW,
			H:     yBotH,
			Size:  quadAxisSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// 4. Data points & collision-avoided labels.
	overlaps := func(a, b rectBox) bool {
		return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
	}
	for _, pt := range points {
		cx := px + float32(pt.x)*plotW
		cy := py + float32(1-pt.y)*plotH
		tone := toneBlue
		switch {
		case pt.y >= 0.5 && pt.x < 0.5:
			tone = toneGreen
		case pt.y >= 0.5 && pt.x >= 0.5:
			tone = toneBlue
		case pt.y < 0.5 && pt.x < 0.5:
			tone = toneGray
		default:
			tone = toneOrange
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  circleVerbs(cx, cy, quadDotR),
			Fill:   Ink{Kind: InkToneSolid, Tone: tone},
			Stroke: Ink{Kind: InkPaper},
			Width:  2.0,
		})
		occupied = append(occupied, rectBox{cx - quadDotR - 1, cy - quadDotR - 1, 2*quadDotR + 2, 2*quadDotR + 2})
	}

	for _, pt := range points {
		cx := px + float32(pt.x)*plotW
		cy := py + float32(1-pt.y)*plotH
		diagX := quadDotR + 5
		diagY := quadDotR + 4
		cands := [8]rectBox{
			{clamp32(cx-pt.w/2, px+8, px+plotW-8-pt.w), cy + quadDotR + 4, pt.w, pt.h},        // below
			{clamp32(cx-pt.w/2, px+8, px+plotW-8-pt.w), cy - quadDotR - 4 - pt.h, pt.w, pt.h}, // above
			{cx + quadDotR + 6, clamp32(cy-pt.h/2, py+8, py+plotH-8-pt.h), pt.w, pt.h},        // right
			{cx - quadDotR - 6 - pt.w, clamp32(cy-pt.h/2, py+8, py+plotH-8-pt.h), pt.w, pt.h}, // left
			{cx + diagX, cy - diagY - pt.h, pt.w, pt.h},                                       // top-right
			{cx + diagX, cy + diagY, pt.w, pt.h},                                              // bottom-right
			{cx - diagX - pt.w, cy - diagY - pt.h, pt.w, pt.h},                                // top-left
			{cx - diagX - pt.w, cy + diagY, pt.w, pt.h},                                       // bottom-left
		}
		scoreCand := func(c rectBox, base int) int {
			score := base
			if c.x < px+4 || c.x+c.w > px+plotW-4 || c.y < py+4 || c.y+c.h > py+plotH-4 {
				score += 140
			} else if c.x < px+10 || c.x+c.w > px+plotW-10 || c.y < py+10 || c.y+c.h > py+plotH-10 {
				// Keep labels comfortably inside outer borders rather than hugging the frame.
				score += 22
			}
			// Strongly avoid crossing either center dashed crosshair (e.g. points near (0.5, 0.5)).
			if c.y < my+3 && c.y+c.h > my-3 {
				score += 45
			}
			if c.x < mx+3 && c.x+c.w > mx-3 {
				score += 45
			}
			for _, occ := range occupied {
				if overlaps(c, occ) {
					score += 60
				}
			}
			return score
		}
		best := cands[0]
		bestScore := math.MaxInt
		for idx, c := range cands {
			if sc := scoreCand(c, idx); sc < bestScore {
				bestScore = sc
				best = c
			}
		}
		// If every tight candidate around the dot still collides with a corner
		// quadrant title, dot, or neighbor label (e.g. points at [0, 0] / [1, 1]),
		// nudge cleanly past the colliding box while staying inside the plot frame.
		if bestScore >= 60 {
			minX, maxX := px+12, max(px+12, px+plotW-12-pt.w)
			minY, maxY := py+10, max(py+10, py+plotH-10-pt.h)
			for _, base := range cands {
				for _, occ := range occupied {
					if !overlaps(base, occ) {
						continue
					}
					nudged := [4]rectBox{
						{clamp32(base.x, minX, maxX), clamp32(occ.y+occ.h+2, minY, maxY), pt.w, pt.h},
						{clamp32(base.x, minX, maxX), clamp32(occ.y-2-pt.h, minY, maxY), pt.w, pt.h},
						{clamp32(occ.x+occ.w+4, minX, maxX), clamp32(base.y, minY, maxY), pt.w, pt.h},
						{clamp32(occ.x-4-pt.w, minX, maxX), clamp32(base.y, minY, maxY), pt.w, pt.h},
					}
					for _, nc := range nudged {
						dx := clamp32(cx, nc.x, nc.x+nc.w) - cx
						dy := clamp32(cy, nc.y, nc.y+nc.h) - cy
						distPenalty := 12 + int(math.Hypot(float64(dx), float64(dy))*0.35)
						if sc := scoreCand(nc, distPenalty); sc < bestScore {
							bestScore = sc
							best = nc
						}
					}
				}
			}
		}
		occupied = append(occupied, rectBox{best.x - 2, best.y - 1, best.w + 4, best.h + 2})
		d.Labels = append(d.Labels, LabelOp{
			Text:  pt.name,
			X:     best.x,
			Y:     best.y,
			W:     best.w,
			H:     best.h,
			Size:  quadPointSize,
			Bold:  false,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	return d, nil
}

func parseQuadrantAxis(rest string) (first, second string) {
	rest = strings.TrimSpace(rest)
	if idx := strings.Index(rest, "-->"); idx >= 0 {
		return unquoteMermaidText(rest[:idx]), unquoteMermaidText(rest[idx+3:])
	}
	return unquoteMermaidText(rest), ""
}

func parseQuadrantPoint(line string) (quadrantPoint, error) {
	open := strings.LastIndexByte(line, '[')
	close := strings.LastIndexByte(line, ']')
	if open < 0 || close <= open {
		return quadrantPoint{}, fmt.Errorf("expected point \"Name: [x, y]\", got %q", line)
	}
	prefix := strings.TrimSpace(line[:open])
	if !strings.HasSuffix(prefix, ":") {
		return quadrantPoint{}, fmt.Errorf("expected ':' before coordinates in %q", line)
	}
	name := strings.TrimSpace(prefix[:len(prefix)-1])
	// Strip optional :::className suffix.
	if cls := strings.Index(name, ":::"); cls >= 0 {
		name = strings.TrimSpace(name[:cls])
	}
	name = unquoteMermaidText(name)
	if name == "" {
		return quadrantPoint{}, errors.New("quadrant point name must not be empty")
	}
	coords := strings.Split(line[open+1:close], ",")
	if len(coords) != 2 {
		return quadrantPoint{}, fmt.Errorf("expected [x, y] coordinates in %q", line)
	}
	x, err1 := strconv.ParseFloat(strings.TrimSpace(coords[0]), 64)
	y, err2 := strconv.ParseFloat(strings.TrimSpace(coords[1]), 64)
	if err1 != nil || err2 != nil || math.IsNaN(x) || math.IsNaN(y) || x < 0 || x > 1 || y < 0 || y > 1 {
		return quadrantPoint{}, fmt.Errorf("coordinates must be in [0, 1], got %q", line[open:close+1])
	}
	return quadrantPoint{name: name, x: x, y: y}, nil
}
