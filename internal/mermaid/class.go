package mermaid

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

type clsEndKind uint8

const (
	clsEndNone clsEndKind = iota
	clsEndInherit
	clsEndCompose
	clsEndAggregate
	clsEndArrow
	clsEndLollipop
)

type clsMember struct {
	vis  byte   // '+', '-', '#', '~', or 0
	text string // display text without leading visibility marker
}

type clsNode struct {
	id         string
	display    string
	customDisp bool
	stereotype string
	namespace  string
	attrs      []clsMember
	methods    []clsMember
	isNote     bool

	tone    uint8
	order   int
	rank    int
	col     int
	x, y    float32
	w, h    float32
	headH   float32
	attrH   float32
	methH   float32
	shapeID int
}

type clsRel struct {
	fromIdx  int
	toIdx    int
	leftEnd  clsEndKind
	rightEnd clsEndKind
	dashed   bool
	cardFrom string
	cardTo   string
	label    string
	lineNo   int
}

type clsNamespace struct {
	name    string
	tone    uint8
	members []int
	x, y    float32
	w, h    float32
	shapeID int
}

const (
	clsPadX        float32 = 28
	clsPadY        float32 = 24
	clsTitleSize   float32 = 15
	clsStereoSize  float32 = 10.5
	clsNameSize    float32 = 13
	clsMemberSize  float32 = 11.5
	clsEdgeSize    float32 = 11
	clsCardSize    float32 = 10.5
	clsNSTitleSize float32 = 12
	clsRowH        float32 = 20
	clsMinCardW    float32 = 136
	clsMaxCardW    float32 = 300
	clsMinGapX     float32 = 64
	clsMinGapY     float32 = 76
	clsNSPadX      float32 = 18
	clsNSPadTop    float32 = 34
	clsNSPadBot    float32 = 16
)

func layoutClassDiagram(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("class diagram has no classes or relationships")
	}

	title := strings.TrimSpace(fmTitle)
	dir := dirTD

	var nodes []*clsNode
	nodeByID := make(map[string]int)
	var nsList []*clsNamespace
	nsByName := make(map[string]int)
	var rels []clsRel

	ensureNS := func(name string) int {
		if idx, ok := nsByName[name]; ok {
			return idx
		}
		idx := len(nsList)
		// Pick fresh tones starting from green/orange/teal so namespaces contrast cleanly with default blue classes.
		nsList = append(nsList, &clsNamespace{
			name: name,
			tone: chartToneAt(idx + 2),
		})
		nsByName[name] = idx
		return idx
	}

	ensureClass := func(rawID, display, curNS string) int {
		rawNorm := normalizeClassID(rawID)
		id := baseClassID(rawNorm)
		genDisp := formatClassGenerics(rawNorm)
		if idx, ok := nodeByID[id]; ok {
			nd := nodes[idx]
			if display != "" {
				nd.display = display
				nd.customDisp = true
			} else if !nd.customDisp && strings.ContainsRune(rawNorm, '~') && !strings.ContainsRune(nd.display, '<') {
				nd.display = genDisp
			}
			if curNS != "" && nd.namespace == "" {
				nd.namespace = curNS
				nsIdx := ensureNS(curNS)
				nsList[nsIdx].members = append(nsList[nsIdx].members, idx)
			}
			return idx
		}
		disp := display
		if disp == "" {
			disp = genDisp
		}
		idx := len(nodes)
		nd := &clsNode{
			id:         id,
			display:    disp,
			customDisp: display != "",
			namespace:  curNS,
			order:      idx,
		}
		nodes = append(nodes, nd)
		nodeByID[id] = idx
		if curNS != "" {
			nsIdx := ensureNS(curNS)
			nsList[nsIdx].members = append(nsList[nsIdx].members, idx)
		}
		return idx
	}

	addMember := func(idx int, raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		// Stereotype inside class body: <<interface>>
		if strings.HasPrefix(raw, "<<") && strings.HasSuffix(raw, ">>") {
			st := strings.TrimSpace(raw[2 : len(raw)-2])
			if st != "" {
				nodes[idx].stereotype = st
			}
			return
		}
		m, isMethod := parseClassMember(raw)
		if m.text == "" {
			return
		}
		if isMethod {
			nodes[idx].methods = append(nodes[idx].methods, m)
		} else {
			nodes[idx].attrs = append(nodes[idx].attrs, m)
		}
	}

	inClass := -1
	inClassLine := 0
	lastClassIdx := -1
	lastClassLine := 0
	curNS := ""
	curNSLine := 0
	pendingNSBrace := false
	inAccDescr := false
	noteSeq := 0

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

		// Inside a class { ... } body.
		if inClass >= 0 {
			if t == "}" {
				inClass = -1
				continue
			}
			bodyPart, closeHere := clsStripClosingBrace(t)
			if closeHere {
				t = bodyPart
			}
			if t != "" {
				for _, part := range splitSemicolons(t) {
					addMember(inClass, part)
				}
			}
			if closeHere {
				inClass = -1
			}
			continue
		}

		// Standalone opening brace on the next line after `class Foo` or `namespace Foo`.
		if t == "{" {
			if lastClassIdx >= 0 {
				inClass = lastClassIdx
				inClassLine = lastClassLine
				lastClassIdx = -1
				continue
			}
			if pendingNSBrace {
				pendingNSBrace = false
				continue
			}
		}
		lastClassIdx = -1
		pendingNSBrace = false

		// Closing a namespace { ... } block.
		if t == "}" && curNS != "" {
			curNS = ""
			continue
		}

		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(low, "acctitle") || strings.HasPrefix(low, "classdef ") ||
			strings.HasPrefix(low, "style ") || strings.HasPrefix(low, "cssclass ") ||
			strings.HasPrefix(low, "click ") || strings.HasPrefix(low, "link ") ||
			strings.HasPrefix(low, "callback "):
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
		case strings.HasPrefix(low, "direction") && (len(t) == 9 || t[9] == ' ' || t[9] == '\t'):
			if d, ok := parseClassDirection(strings.TrimSpace(t[9:])); ok {
				dir = d
			}
			continue
		case strings.HasPrefix(low, "namespace") && (len(t) == 9 || t[9] == ' ' || t[9] == '\t'):
			rest := strings.TrimSpace(t[9:])
			hasBrace := strings.HasSuffix(rest, "{")
			rest = strings.TrimSuffix(rest, "{")
			nsName := unquoteMermaidText(strings.TrimSpace(rest))
			if nsName == "" {
				return Diagram{}, fmt.Errorf("line %d: namespace requires a name", lineNo)
			}
			ensureNS(nsName)
			curNS = nsName
			curNSLine = lineNo
			pendingNSBrace = !hasBrace
			continue
		case strings.HasPrefix(low, "note "):
			noteSeq++
			targetID, noteText := parseClassNote(t[5:])
			if noteText != "" {
				nID := fmt.Sprintf("__note_%d", noteSeq)
				nIdx := len(nodes)
				nodes = append(nodes, &clsNode{
					id:      nID,
					display: noteText,
					isNote:  true,
					tone:    toneYellow,
					order:   nIdx,
				})
				nodeByID[nID] = nIdx
				if targetID != "" {
					tIdx := ensureClass(targetID, "", curNS)
					rels = append(rels, clsRel{
						fromIdx: tIdx,
						toIdx:   nIdx,
						dashed:  true,
						lineNo:  lineNo,
					})
				}
			}
			continue
		}

		// Standalone stereotype line: <<interface>> Shape
		if strings.HasPrefix(t, "<<") {
			if closeIdx := strings.Index(t, ">>"); closeIdx > 2 {
				st := strings.TrimSpace(t[2:closeIdx])
				rest := strings.TrimSpace(t[closeIdx+2:])
				if rest != "" {
					idx := ensureClass(rest, "", curNS)
					nodes[idx].stereotype = st
					continue
				}
			}
		}

		// Class declaration: class Name["Label"] { ... } or class Name
		if strings.HasPrefix(low, "class ") {
			id, disp, inlineBody, hasBrace, opensBlock, err := parseClassDecl(t[6:])
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			idx := ensureClass(id, disp, curNS)
			for _, part := range splitSemicolons(inlineBody) {
				addMember(idx, part)
			}
			if opensBlock {
				inClass = idx
				inClassLine = lineNo
			} else if !hasBrace {
				lastClassIdx = idx
				lastClassLine = lineNo
			}
			continue
		}

		// Relationship line: A ["1"] <|-- ["*"] B [: label]
		if rel, fromID, toID, ok := parseClassRelation(t); ok {
			rel.fromIdx = ensureClass(fromID, "", curNS)
			rel.toIdx = ensureClass(toID, "", curNS)
			rel.lineNo = lineNo
			rels = append(rels, rel)
			continue
		}

		// Single-line member attachment: ClassName : +method()
		if colon := clsFindMemberColon(t); colon > 0 {
			classRef := strings.TrimSpace(t[:colon])
			memberStr := strings.TrimSpace(t[colon+1:])
			if classRef != "" && !strings.ContainsAny(classRef, " \t") {
				idx := ensureClass(classRef, "", curNS)
				addMember(idx, memberStr)
				continue
			}
		}

		return Diagram{}, fmt.Errorf("line %d: unrecognized class diagram statement %q", lineNo, t)
	}

	if inClass >= 0 {
		return Diagram{}, fmt.Errorf("line %d: unclosed class block", inClassLine)
	}
	if curNS != "" {
		return Diagram{}, fmt.Errorf("line %d: unclosed namespace block", curNSLine)
	}
	if len(nodes) == 0 {
		return Diagram{}, errors.New("class diagram has no classes")
	}

	// Assign semantic tones to each class.
	for _, nd := range nodes {
		if nd.isNote {
			nd.tone = toneYellow
			continue
		}
		stLow := strings.ToLower(nd.stereotype)
		switch {
		case strings.Contains(stLow, "interface"):
			nd.tone = tonePurple
		case strings.Contains(stLow, "abstract"):
			nd.tone = toneTeal
		case strings.Contains(stLow, "enum"):
			nd.tone = toneOrange
		case nd.namespace != "":
			nd.tone = nsList[nsByName[nd.namespace]].tone
		default:
			nd.tone = toneBlue
		}
	}

	// Measure every class card & note card.
	for _, nd := range nodes {
		measureClassCard(nd, measure)
	}

	// Compute topological ranks (inheritance/realization points upward to parent;
	// composition/aggregation/association flows owner -> target).
	horizontal := dir == dirLR || dir == dirRL
	mirrored := dir == dirBT || dir == dirRL
	assignClassRanks(nodes, rels, nsList)

	// Group nodes by rank, keeping members of each namespace contiguous within a rank.
	maxRank := 0
	for _, nd := range nodes {
		if nd.rank > maxRank {
			maxRank = nd.rank
		}
	}
	ranks := make([][]*clsNode, maxRank+1)
	for _, nd := range nodes {
		ranks[nd.rank] = append(ranks[nd.rank], nd)
	}
	orderClassRanks(ranks, rels, nsByName)

	// Measure edge labels so inter-card gaps accommodate adjacent labels cleanly.
	type edgeLabelMetrics struct {
		w, h float32
	}
	edgeMetrics := make([]edgeLabelMetrics, len(rels))
	for i, r := range rels {
		if r.label != "" {
			lw, lh := measure(r.label, clsEdgeSize, false)
			edgeMetrics[i] = edgeLabelMetrics{w: lw + 12, h: lh + 4}
		}
	}

	// Precompute exact per-node self-loop extents (left, right, top, bottom beyond card edges)
	// so adjacent sibling cards and cross-rank neighbors never collide with multi-ring self-loops.
	selfLeft := make([]float32, len(nodes))
	selfRight := make([]float32, len(nodes))
	selfTop := make([]float32, len(nodes))
	selfBot := make([]float32, len(nodes))
	{
		simCnt := make([]int, len(nodes))
		simTopHalfW := make([]float32, len(nodes))
		simBotHalfW := make([]float32, len(nodes))
		for _, rel := range rels {
			if rel.fromIdx != rel.toIdx {
				continue
			}
			idx := rel.fromIdx
			a := nodes[idx]
			cnt := simCnt[idx]
			simCnt[idx] = cnt + 1
			ring := cnt / 2
			var cardW, cardH float32
			if rel.cardFrom != "" {
				cw, ch := measure(rel.cardFrom, clsCardSize, false)
				cardW, cardH = max(cardW, cw+12), max(cardH, ch+8)
			}
			if rel.cardTo != "" {
				cw, ch := measure(rel.cardTo, clsCardSize, false)
				cardW, cardH = max(cardW, cw+12), max(cardH, ch+8)
			}
			if horizontal {
				xFrac := max(float32(0.18), float32(0.32)-float32(ring)*0.07)
				a0 := a.w * (0.5 - xFrac)
				if cnt%2 == 0 {
					prevExt := selfTop[idx]
					apex := max(float32(21), prevExt+14)
					reach := apex / 0.75
					cSpan := a0
					if ring > 0 && simTopHalfW[idx] > 0 {
						cSpan = max(cSpan, cubicClearControlSpan(a0, reach, simTopHalfW[idx]+10, prevExt))
					}
					halfX := max(cubicMaxHalfSpan(a0, cSpan), a0+cardW)
					if rel.label != "" {
						lw, lh := measure(rel.label, clsEdgeSize, false)
						halfX = max(halfX, lw/2+8)
						selfTop[idx] = apex + 4 + lh + 8
						simTopHalfW[idx] = max(simTopHalfW[idx], lw/2+6)
					} else {
						selfTop[idx] = max(apex+8, cardH+12)
					}
					if over := halfX - a.w/2; over > 0 {
						selfLeft[idx] = max(selfLeft[idx], over)
						selfRight[idx] = max(selfRight[idx], over)
					}
				} else {
					prevExt := selfBot[idx]
					apex := max(float32(21), prevExt+14)
					reach := apex / 0.75
					cSpan := a0
					if ring > 0 && simBotHalfW[idx] > 0 {
						cSpan = max(cSpan, cubicClearControlSpan(a0, reach, simBotHalfW[idx]+10, prevExt))
					}
					halfX := max(cubicMaxHalfSpan(a0, cSpan), a0+cardW)
					if rel.label != "" {
						lw, lh := measure(rel.label, clsEdgeSize, false)
						halfX = max(halfX, lw/2+8)
						selfBot[idx] = apex + 4 + lh + 8
						simBotHalfW[idx] = max(simBotHalfW[idx], lw/2+6)
					} else {
						selfBot[idx] = max(apex+8, cardH+12)
					}
					if over := halfX - a.w/2; over > 0 {
						selfLeft[idx] = max(selfLeft[idx], over)
						selfRight[idx] = max(selfRight[idx], over)
					}
				}
			} else {
				if cnt%2 == 0 {
					apex := max(float32(21), selfRight[idx]+14)
					next := max(apex+8, cardW+18)
					if rel.label != "" {
						lw, _ := measure(rel.label, clsEdgeSize, false)
						next = max(next, apex+6+lw+8)
					}
					selfRight[idx] = next
				} else {
					apex := max(float32(21), selfLeft[idx]+14)
					next := max(apex+8, cardW+18)
					if rel.label != "" {
						lw, _ := measure(rel.label, clsEdgeSize, false)
						next = max(next, apex+6+lw+8)
					}
					selfLeft[idx] = next
				}
			}
		}
	}

	// Compute required gap between adjacent ranks & adjacent columns.
	rankGap := make([]float32, maxRank)
	for r := 0; r < maxRank; r++ {
		g := clsMinGapY
		if horizontal {
			g = clsMinGapX + 20
		}
		for ei, rel := range rels {
			rA, rB := nodes[rel.fromIdx].rank, nodes[rel.toIdx].rank
			if (rA == r && rB == r+1) || (rB == r && rA == r+1) {
				if horizontal {
					g = max(g, edgeMetrics[ei].w+40)
				} else {
					g = max(g, edgeMetrics[ei].h+48)
				}
			}
		}
		if horizontal {
			var maxRightPrev, maxLeftNext float32
			for _, nd := range ranks[r] {
				maxRightPrev = max(maxRightPrev, selfRight[nd.order])
			}
			for _, nd := range ranks[r+1] {
				maxLeftNext = max(maxLeftNext, selfLeft[nd.order])
			}
			g = max(g, maxRightPrev+maxLeftNext+28)
		}
		rankGap[r] = g
	}

	// Assign primary/secondary coordinates per rank.
	// In vertical mode (TB/BT): primary = Y (ranks), secondary = X (columns within rank).
	// In horizontal mode (LR/RL): primary = X (ranks), secondary = Y (rows within rank).
	rankPrimaryStart := make([]float32, maxRank+1)
	rankPrimaryDepth := make([]float32, maxRank+1)
	rankSpan := make([]float32, maxRank+1)

	// Precompute extra cross-rank gap if namespaces start or end across rank boundaries.
	nsMinRank := make(map[string]int, len(nsList))
	nsMaxRank := make(map[string]int, len(nsList))
	for _, ns := range nsList {
		lo, hi := maxRank, 0
		for _, idx := range ns.members {
			lo = min(lo, nodes[idx].rank)
			hi = max(hi, nodes[idx].rank)
		}
		nsMinRank[ns.name] = lo
		nsMaxRank[ns.name] = hi
	}
	for r := 0; r < maxRank; r++ {
		for _, ns := range nsList {
			if len(ns.members) == 0 {
				continue
			}
			if nsMaxRank[ns.name] == r || nsMinRank[ns.name] == r+1 {
				extra := clsNSPadBot + clsNSPadTop + 18
				if horizontal {
					extra = clsNSPadX*2 + 22
				}
				rankGap[r] = max(rankGap[r], extra)
			}
		}
	}

	// Measure each rank's thickness and total breadth.
	sameRankGap := func(a, b *clsNode) float32 {
		g := clsMinGapX
		if horizontal {
			g = 46
			g = max(g, selfBot[a.order]+selfTop[b.order]+24)
		} else {
			g = max(g, selfRight[a.order]+selfLeft[b.order]+24)
		}
		if a.namespace != b.namespace {
			if horizontal {
				g = max(g, selfBot[a.order]+selfTop[b.order]+clsNSPadTop+clsNSPadBot+20)
			} else {
				g = max(g, selfRight[a.order]+selfLeft[b.order]+clsNSPadX*2+26)
			}
		}
		for ei, rel := range rels {
			if (rel.fromIdx == a.order && rel.toIdx == b.order) || (rel.fromIdx == b.order && rel.toIdx == a.order) {
				if horizontal {
					g = max(g, edgeMetrics[ei].h+34)
				} else {
					g = max(g, edgeMetrics[ei].w+42)
				}
			}
		}
		return g
	}

	var maxBreadth float32
	for r := 0; r <= maxRank; r++ {
		row := ranks[r]
		var depth, breadth float32
		for ci, nd := range row {
			nd.col = ci
			if horizontal {
				depth = max(depth, nd.w)
				breadth += nd.h
			} else {
				depth = max(depth, nd.h)
				breadth += nd.w
			}
			if ci > 0 {
				breadth += sameRankGap(row[ci-1], nd)
			}
		}
		rankPrimaryDepth[r] = depth
		rankSpan[r] = breadth
		maxBreadth = max(maxBreadth, breadth)
	}

	// Lay out ranks in order (respecting mirrored BT / RL).
	order := make([]int, maxRank+1)
	for r := 0; r <= maxRank; r++ {
		if mirrored {
			order[r] = maxRank - r
		} else {
			order[r] = r
		}
	}
	var curPrimary float32
	for oi, r := range order {
		rankPrimaryStart[r] = curPrimary
		curPrimary += rankPrimaryDepth[r]
		if oi < len(order)-1 {
			gIdx := min(r, order[oi+1])
			curPrimary += rankGap[gIdx]
		}
	}

	for r := 0; r <= maxRank; r++ {
		row := ranks[r]
		curSec := (maxBreadth - rankSpan[r]) / 2
		for ci, nd := range row {
			if ci > 0 {
				curSec += sameRankGap(row[ci-1], nd)
			}
			if horizontal {
				nd.x = rankPrimaryStart[r] + (rankPrimaryDepth[r]-nd.w)/2
				nd.y = curSec
				curSec += nd.h
			} else {
				nd.x = curSec
				nd.y = rankPrimaryStart[r] + (rankPrimaryDepth[r]-nd.h)/2
				curSec += nd.w
			}
		}
	}

	// Compute namespace bounding boxes around their member classes.
	for _, ns := range nsList {
		if len(ns.members) == 0 {
			continue
		}
		minX, minY := float32(1e9), float32(1e9)
		maxX, maxY := float32(-1e9), float32(-1e9)
		for _, idx := range ns.members {
			nd := nodes[idx]
			minX = min(minX, nd.x)
			minY = min(minY, nd.y)
			maxX = max(maxX, nd.x+nd.w)
			maxY = max(maxY, nd.y+nd.h)
		}
		tw, _ := measure("namespace "+ns.name, clsNSTitleSize, true)
		ns.x = minX - clsNSPadX
		ns.y = minY - clsNSPadTop
		ns.w = max(maxX-minX+2*clsNSPadX, tw+28)
		ns.h = (maxY - minY) + clsNSPadTop + clsNSPadBot
	}

	// Compute tight diagram bounds and normalize into positive coordinates.
	minX, minY := float32(1e9), float32(1e9)
	maxX, maxY := float32(-1e9), float32(-1e9)
	for _, nd := range nodes {
		minX = min(minX, nd.x)
		minY = min(minY, nd.y)
		maxX = max(maxX, nd.x+nd.w)
		maxY = max(maxY, nd.y+nd.h)
	}
	for _, ns := range nsList {
		if len(ns.members) == 0 {
			continue
		}
		minX = min(minX, ns.x)
		minY = min(minY, ns.y)
		maxX = max(maxX, ns.x+ns.w)
		maxY = max(maxY, ns.y+ns.h)
	}
	// Reserve room for all self-loops on every side of their nodes.
	for i, nd := range nodes {
		minX = min(minX, nd.x-selfLeft[i]-8)
		maxX = max(maxX, nd.x+nd.w+selfRight[i]+8)
		minY = min(minY, nd.y-selfTop[i]-8)
		maxY = max(maxY, nd.y+nd.h+selfBot[i]+8)
	}

	var titleW, titleH float32
	topOffset := clsPadY
	if title != "" {
		titleW, titleH = measure(title, clsTitleSize, true)
		topOffset += titleH + 18
	}

	contentW := maxX - minX
	totalW := max(contentW+2*clsPadX, titleW+2*clsPadX)
	totalH := (maxY - minY) + topOffset + clsPadY
	shiftX := (totalW-contentW)/2 - minX
	shiftY := topOffset - minY

	for _, nd := range nodes {
		nd.x += shiftX
		nd.y += shiftY
	}
	for _, ns := range nsList {
		if len(ns.members) == 0 {
			continue
		}
		ns.x += shiftX
		ns.y += shiftY
	}

	d := Diagram{
		Kind: "class",
		W:    totalW,
		H:    totalH,
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     clsPadX,
			Y:     clsPadY,
			W:     totalW - 2*clsPadX,
			H:     titleH,
			Size:  clsTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Register namespace subgraphs in d.Shapes and emit background ops.
	var blockedBoxes [][4]float32 // obstacles for edge label collision avoidance
	for _, ns := range nsList {
		if len(ns.members) == 0 {
			continue
		}
		d.Shapes = append(d.Shapes, ShapeOp{
			Kind: ShapeRound, Role: RoleSubgraph,
			X: ns.x, Y: ns.y, W: ns.w, H: ns.h, Radius: 12, Dashed: true,
		})
		ns.shapeID = len(d.Shapes)
		d.Ops = append(d.Ops, DrawOp{
			X:      ns.x,
			Y:      ns.y,
			W:      ns.w,
			H:      ns.h,
			Radius: 12,
			Fill:   Ink{Kind: InkToneFill, Tone: ns.tone},
			Stroke: Ink{Kind: InkToneLine, Tone: ns.tone},
			Width:  1.2,
			Alpha:  0.48,
			Dash:   true,
			Shape:  ns.shapeID,
		})
		nsText := "namespace " + ns.name
		tw, th := measure(nsText, clsNSTitleSize, true)
		lx, ly := ns.x+14, ns.y+9
		d.Labels = append(d.Labels, LabelOp{
			Text:  nsText,
			X:     lx,
			Y:     ly,
			W:     tw + 2,
			H:     th,
			Size:  clsNSTitleSize,
			Bold:  true,
			Align: -1,
			Role:  RoleSubgraph,
			Ink:   Ink{Kind: InkToneText, Tone: ns.tone},
			Shape: ns.shapeID,
		})
		blockedBoxes = append(blockedBoxes, [4]float32{lx - 4, ly - 4, lx + tw + 6, ly + th + 4})
	}

	// 2. Register all class/note nodes in d.Shapes first so edge From/To indices are known.
	for _, nd := range nodes {
		d.Shapes = append(d.Shapes, ShapeOp{
			Kind: ShapeRound, Role: RoleNode,
			X: nd.x, Y: nd.y, W: nd.w, H: nd.h, Radius: 9,
		})
		nd.shapeID = len(d.Shapes)
		blockedBoxes = append(blockedBoxes, [4]float32{nd.x - 4, nd.y - 4, nd.x + nd.w + 4, nd.y + nd.h + 4})
	}

	// 3. Register all edge paths, emit self-loops first so detour routing avoids them,
	//    then separate direct edges from blocked edges before planning side ports.
	pathIDs := make([]int, len(rels))
	for ei, rel := range rels {
		a, b := nodes[rel.fromIdx], nodes[rel.toIdx]
		d.Paths = append(d.Paths, PathOp{
			Role: RoleEdge,
			From: a.shapeID,
			To:   b.shapeID,
		})
		pathIDs[ei] = len(d.Paths)
	}

	var hardBaseObs []detourRect
	for _, b := range blockedBoxes {
		// Include namespace title boxes (registered before node cards) as hard obstacles.
		if len(hardBaseObs) < len(nsList) {
			hardBaseObs = append(hardBaseObs, detourRect{b[0], b[1], b[2], b[3]})
		}
	}

	edgeSegs := make([][][2][2]float32, len(rels))
	var usedPorts [][2]float32

	type selfCardInfo struct {
		ei             int
		pathID         int
		p0, p3         [2]float32
		uStart, uEnd   [2]float32
		outFrom, outTo float32 // preferred perpendicular sign (+1 or -1) pointing outside the loop
	}
	var selfCardEdges []selfCardInfo

	loopCounts := make(map[int]int)
	loopTopExt := make(map[int]float32)
	loopBotExt := make(map[int]float32)
	loopTopHalfW := make(map[int]float32)
	loopBotHalfW := make(map[int]float32)
	loopRightExt := make(map[int]float32)
	loopLeftExt := make(map[int]float32)
	loopRightHalfH := make(map[int]float32)
	loopLeftHalfH := make(map[int]float32)
	for ei, rel := range rels {
		if rel.fromIdx != rel.toIdx {
			continue
		}
		a := nodes[rel.fromIdx]
		pathID := pathIDs[ei]
		cnt := loopCounts[rel.fromIdx]
		loopCounts[rel.fromIdx] = cnt + 1
		if horizontal {
			// Horizontal mode: alternate top (0, 2, ...) and bottom (1, 3, ...), using
			// exact cubic apex (0.75 * reach) so labels hug their own arcs cleanly.
			topSide := cnt%2 == 0
			ring := cnt / 2
			xFrac := max(float32(0.18), float32(0.32)-float32(ring)*0.07)
			x0 := a.x + a.w*xFrac
			x1 := a.x + a.w*(1-xFrac)
			midX := (x0 + x1) / 2
			a0 := (x1 - x0) / 2
			var verbs []PathVerb
			if topSide {
				prevExt := loopTopExt[rel.fromIdx]
				apex := max(float32(21), prevExt+14)
				reach := apex / 0.75
				y0 := a.y
				cx0, cx1 := x0, x1
				if ring > 0 && loopTopHalfW[rel.fromIdx] > 0 {
					pad := cubicClearControlSpan(a0, reach, loopTopHalfW[rel.fromIdx]+10, prevExt)
					cx0 = min(cx0, midX-pad)
					cx1 = max(cx1, midX+pad)
				}
				verbs = []PathVerb{
					{Op: 'M', P: [3][2]float32{{x0, y0}}},
					{Op: 'C', P: [3][2]float32{{cx0, y0 - reach}, {cx1, y0 - reach}, {x1, y0}}},
				}
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  verbs,
					Stroke: Ink{Kind: InkEdge},
					Width:  1.45,
					Dash:   rel.dashed,
					Path:   pathID,
				})
				usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x1, y0})
				appendClassMarker(&d, rel.leftEnd, x0, y0, 0, 1, pathID)
				appendClassMarker(&d, rel.rightEnd, x1, y0, 0, 1, pathID)
				halfX := cubicMaxHalfSpan(a0, max(a0, (cx1-cx0)/2))
				hardBaseObs = append(hardBaseObs, detourRect{midX - halfX - 6, y0 - apex - 6, midX + halfX + 6, y0})
				nextExt := apex + 8
				if rel.label != "" {
					lw, lh := measure(rel.label, clsEdgeSize, false)
					lx, ly := midX-lw/2, y0-apex-lh-4
					d.Labels = append(d.Labels, LabelOp{
						Text:  rel.label,
						X:     lx,
						Y:     ly,
						W:     lw + 2,
						H:     lh,
						Size:  clsEdgeSize,
						Align: 0,
						Pill:  true,
						Ink:   Ink{Kind: InkMuted},
						Path:  pathID,
					})
					blockedBoxes = append(blockedBoxes, [4]float32{lx - 4, ly - 2, lx + lw + 6, ly + lh + 2})
					hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 8, ly + lh + 4})
					nextExt = apex + 4 + lh + 8
					loopTopHalfW[rel.fromIdx] = max(loopTopHalfW[rel.fromIdx], lw/2+6)
				}
				loopTopExt[rel.fromIdx] = nextExt
				if rel.cardFrom != "" || rel.cardTo != "" {
					// uInto = (0, 1) -> perp p = (-1, 0) (left). Left of x0 is +1, right of x1 is -1.
					selfCardEdges = append(selfCardEdges, selfCardInfo{
						ei: ei, pathID: pathID,
						p0: [2]float32{x0, y0}, p3: [2]float32{x1, y0},
						uStart: [2]float32{0, 1}, uEnd: [2]float32{0, 1},
						outFrom: 1, outTo: -1,
					})
				}
			} else {
				prevExt := loopBotExt[rel.fromIdx]
				apex := max(float32(21), prevExt+14)
				reach := apex / 0.75
				y0 := a.y + a.h
				cx0, cx1 := x0, x1
				if ring > 0 && loopBotHalfW[rel.fromIdx] > 0 {
					pad := cubicClearControlSpan(a0, reach, loopBotHalfW[rel.fromIdx]+10, prevExt)
					cx0 = min(cx0, midX-pad)
					cx1 = max(cx1, midX+pad)
				}
				verbs = []PathVerb{
					{Op: 'M', P: [3][2]float32{{x0, y0}}},
					{Op: 'C', P: [3][2]float32{{cx0, y0 + reach}, {cx1, y0 + reach}, {x1, y0}}},
				}
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  verbs,
					Stroke: Ink{Kind: InkEdge},
					Width:  1.45,
					Dash:   rel.dashed,
					Path:   pathID,
				})
				usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x1, y0})
				appendClassMarker(&d, rel.leftEnd, x0, y0, 0, -1, pathID)
				appendClassMarker(&d, rel.rightEnd, x1, y0, 0, -1, pathID)
				halfX := cubicMaxHalfSpan(a0, max(a0, (cx1-cx0)/2))
				hardBaseObs = append(hardBaseObs, detourRect{midX - halfX - 6, y0, midX + halfX + 6, y0 + apex + 6})
				nextExt := apex + 8
				if rel.label != "" {
					lw, lh := measure(rel.label, clsEdgeSize, false)
					lx, ly := midX-lw/2, y0+apex+4
					d.Labels = append(d.Labels, LabelOp{
						Text:  rel.label,
						X:     lx,
						Y:     ly,
						W:     lw + 2,
						H:     lh,
						Size:  clsEdgeSize,
						Align: 0,
						Pill:  true,
						Ink:   Ink{Kind: InkMuted},
						Path:  pathID,
					})
					blockedBoxes = append(blockedBoxes, [4]float32{lx - 4, ly - 2, lx + lw + 6, ly + lh + 2})
					hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 8, ly + lh + 4})
					nextExt = apex + 4 + lh + 8
					loopBotHalfW[rel.fromIdx] = max(loopBotHalfW[rel.fromIdx], lw/2+6)
				}
				loopBotExt[rel.fromIdx] = nextExt
				if rel.cardFrom != "" || rel.cardTo != "" {
					// uInto = (0, -1) -> perp p = (1, 0) (right). Left of x0 is -1, right of x1 is +1.
					selfCardEdges = append(selfCardEdges, selfCardInfo{
						ei: ei, pathID: pathID,
						p0: [2]float32{x0, y0}, p3: [2]float32{x1, y0},
						uStart: [2]float32{0, -1}, uEnd: [2]float32{0, -1},
						outFrom: -1, outTo: 1,
					})
				}
			}
			edgeSegs[ei] = sampleEdgeSegments(verbs)
			continue
		}

		// Vertical mode: alternate right (0, 2, ...) and left (1, 3, ...) so dual
		// self-loops stay symmetric and outer loops dome cleanly over inner label pills.
		rightSide := cnt%2 == 0
		ring := cnt / 2
		yFrac := max(float32(0.14), float32(0.30)-float32(ring)*0.08)
		y0 := a.y + a.h*yFrac
		y1 := a.y + a.h*(1-yFrac)
		midY := (y0 + y1) / 2
		a0 := (y1 - y0) / 2
		var verbs []PathVerb
		if rightSide {
			prevExt := loopRightExt[rel.fromIdx]
			apex := max(float32(21), prevExt+14)
			reach := apex / 0.75
			x0 := a.x + a.w
			cy0, cy1 := y0, y1
			if ring > 0 && loopRightHalfH[rel.fromIdx] > 0 {
				pad := cubicClearControlSpan(a0, reach, loopRightHalfH[rel.fromIdx]+8, prevExt)
				cy0 = min(cy0, midY-pad)
				cy1 = max(cy1, midY+pad)
			}
			verbs = []PathVerb{
				{Op: 'M', P: [3][2]float32{{x0, y0}}},
				{Op: 'C', P: [3][2]float32{{x0 + reach, cy0}, {x0 + reach, cy1}, {x0, y1}}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkEdge},
				Width:  1.45,
				Dash:   rel.dashed,
				Path:   pathID,
			})
			usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x0, y1})
			appendClassMarker(&d, rel.leftEnd, x0, y0, -1, 0, pathID)
			appendClassMarker(&d, rel.rightEnd, x0, y1, -1, 0, pathID)
			halfY := cubicMaxHalfSpan(a0, max(a0, (cy1-cy0)/2))
			hardBaseObs = append(hardBaseObs, detourRect{x0, midY - halfY - 6, x0 + apex + 6, midY + halfY + 6})
			nextExt := apex + 8
			if rel.label != "" {
				lw, lh := measure(rel.label, clsEdgeSize, false)
				lx, ly := x0+apex+6, midY-lh/2
				d.Labels = append(d.Labels, LabelOp{
					Text:  rel.label,
					X:     lx,
					Y:     ly,
					W:     lw + 2,
					H:     lh,
					Size:  clsEdgeSize,
					Align: -1,
					Pill:  true,
					Ink:   Ink{Kind: InkMuted},
					Path:  pathID,
				})
				blockedBoxes = append(blockedBoxes, [4]float32{lx - 4, ly - 2, lx + lw + 6, ly + lh + 2})
				hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 8, ly + lh + 4})
				nextExt = apex + 6 + lw + 8
				loopRightHalfH[rel.fromIdx] = max(loopRightHalfH[rel.fromIdx], lh/2+4)
			}
			loopRightExt[rel.fromIdx] = nextExt
			if rel.cardFrom != "" || rel.cardTo != "" {
				// uInto = (-1, 0) -> perp p = (0, -1) (up). Above y0 is +1, below y1 is -1.
				selfCardEdges = append(selfCardEdges, selfCardInfo{
					ei: ei, pathID: pathID,
					p0: [2]float32{x0, y0}, p3: [2]float32{x0, y1},
					uStart: [2]float32{-1, 0}, uEnd: [2]float32{-1, 0},
					outFrom: 1, outTo: -1,
				})
			}
		} else {
			prevExt := loopLeftExt[rel.fromIdx]
			apex := max(float32(21), prevExt+14)
			reach := apex / 0.75
			x0 := a.x
			cy0, cy1 := y0, y1
			if ring > 0 && loopLeftHalfH[rel.fromIdx] > 0 {
				pad := cubicClearControlSpan(a0, reach, loopLeftHalfH[rel.fromIdx]+8, prevExt)
				cy0 = min(cy0, midY-pad)
				cy1 = max(cy1, midY+pad)
			}
			verbs = []PathVerb{
				{Op: 'M', P: [3][2]float32{{x0, y0}}},
				{Op: 'C', P: [3][2]float32{{x0 - reach, cy0}, {x0 - reach, cy1}, {x0, y1}}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkEdge},
				Width:  1.45,
				Dash:   rel.dashed,
				Path:   pathID,
			})
			usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x0, y1})
			appendClassMarker(&d, rel.leftEnd, x0, y0, 1, 0, pathID)
			appendClassMarker(&d, rel.rightEnd, x0, y1, 1, 0, pathID)
			halfY := cubicMaxHalfSpan(a0, max(a0, (cy1-cy0)/2))
			hardBaseObs = append(hardBaseObs, detourRect{x0 - apex - 6, midY - halfY - 6, x0, midY + halfY + 6})
			nextExt := apex + 8
			if rel.label != "" {
				lw, lh := measure(rel.label, clsEdgeSize, false)
				lx, ly := x0-apex-6-lw, midY-lh/2
				d.Labels = append(d.Labels, LabelOp{
					Text:  rel.label,
					X:     lx,
					Y:     ly,
					W:     lw + 2,
					H:     lh,
					Size:  clsEdgeSize,
					Align: 1,
					Pill:  true,
					Ink:   Ink{Kind: InkMuted},
					Path:  pathID,
				})
				blockedBoxes = append(blockedBoxes, [4]float32{lx - 4, ly - 2, lx + lw + 6, ly + lh + 2})
				hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 8, ly + lh + 4})
				nextExt = apex + 6 + lw + 8
				loopLeftHalfH[rel.fromIdx] = max(loopLeftHalfH[rel.fromIdx], lh/2+4)
			}
			loopLeftExt[rel.fromIdx] = nextExt
			if rel.cardFrom != "" || rel.cardTo != "" {
				// uInto = (1, 0) -> perp p = (0, 1) (down). Above y0 is -1, below y1 is +1.
				selfCardEdges = append(selfCardEdges, selfCardInfo{
					ei: ei, pathID: pathID,
					p0: [2]float32{x0, y0}, p3: [2]float32{x0, y1},
					uStart: [2]float32{1, 0}, uEnd: [2]float32{1, 0},
					outFrom: -1, outTo: 1,
				})
			}
		}
		edgeSegs[ei] = sampleEdgeSegments(verbs)
	}

	type portSide uint8
	const (
		sideTop portSide = iota
		sideBottom
		sideLeft
		sideRight
	)
	type edgePort struct {
		fromSide, toSide portSide
		fromSlot, toSlot float32
	}
	ports := make([]edgePort, len(rels))
	type sideSlotReq struct {
		edgeIdx  int
		isFrom   bool
		otherPos float32
	}
	sideReqs := make(map[[2]int][]sideSlotReq)

	anchorOf := func(nd *clsNode, side portSide, slot float32) [2]float32 {
		switch side {
		case sideTop:
			return [2]float32{nd.x + nd.w*slot, nd.y}
		case sideBottom:
			return [2]float32{nd.x + nd.w*slot, nd.y + nd.h}
		case sideLeft:
			return [2]float32{nd.x, nd.y + nd.h*slot}
		default:
			return [2]float32{nd.x + nd.w, nd.y + nd.h*slot}
		}
	}

	edgeHardObstacles := func(fromIdx, toIdx int) []detourRect {
		obs := make([]detourRect, 0, len(nodes)+len(hardBaseObs))
		for ni, nd := range nodes {
			if ni == fromIdx || ni == toIdx {
				continue
			}
			obs = append(obs, detourRect{nd.x - 5, nd.y - 5, nd.x + nd.w + 5, nd.y + nd.h + 5})
		}
		obs = append(obs, hardBaseObs...)
		return obs
	}

	directCurve := func(a, b *clsNode, ep edgePort) (p0, p1, p2, p3, uStart, uEnd [2]float32) {
		p0 = anchorOf(a, ep.fromSide, ep.fromSlot)
		p3 = anchorOf(b, ep.toSide, ep.toSlot)
		if ep.fromSide == sideLeft || ep.fromSide == sideRight {
			cx := (p0[0] + p3[0]) / 2
			p1 = [2]float32{cx, p0[1]}
			p2 = [2]float32{cx, p3[1]}
			if ep.fromSide == sideRight {
				uStart = [2]float32{-1, 0}
			} else {
				uStart = [2]float32{1, 0}
			}
			if ep.toSide == sideLeft {
				uEnd = [2]float32{1, 0}
			} else {
				uEnd = [2]float32{-1, 0}
			}
		} else {
			cy := (p0[1] + p3[1]) / 2
			p1 = [2]float32{p0[0], cy}
			p2 = [2]float32{p3[0], cy}
			if ep.fromSide == sideBottom {
				uStart = [2]float32{0, -1}
			} else {
				uStart = [2]float32{0, 1}
			}
			if ep.toSide == sideTop {
				uEnd = [2]float32{0, 1}
			} else {
				uEnd = [2]float32{0, -1}
			}
		}
		return p0, p1, p2, p3, uStart, uEnd
	}

	// Pre-detect blocked edges so they don't push clear direct edges off-center.
	needsDetour := make([]bool, len(rels))
	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx {
			continue
		}
		a, b := nodes[rel.fromIdx], nodes[rel.toIdx]
		acx, acy := a.x+a.w/2, a.y+a.h/2
		bcx, bcy := b.x+b.w/2, b.y+b.h/2
		dx, dy := bcx-acx, bcy-acy
		var fs, ts portSide
		var aOther, bOther float32
		if abs32(dx) > abs32(dy)*1.15 {
			if dx >= 0 {
				fs, ts = sideRight, sideLeft
			} else {
				fs, ts = sideLeft, sideRight
			}
			aOther, bOther = bcy, acy
		} else {
			if dy >= 0 {
				fs, ts = sideBottom, sideTop
			} else {
				fs, ts = sideTop, sideBottom
			}
			aOther, bOther = bcx, acx
		}
		ports[ei] = edgePort{fromSide: fs, toSide: ts, fromSlot: 0.5, toSlot: 0.5}
		p0, p1, p2, p3, _, _ := directCurve(a, b, ports[ei])
		if cubicHitsRects(p0, p1, p2, p3, edgeHardObstacles(rel.fromIdx, rel.toIdx)) {
			needsDetour[ei] = true
			continue
		}
		sideReqs[[2]int{rel.fromIdx, int(fs)}] = append(sideReqs[[2]int{rel.fromIdx, int(fs)}], sideSlotReq{edgeIdx: ei, isFrom: true, otherPos: aOther})
		sideReqs[[2]int{rel.toIdx, int(ts)}] = append(sideReqs[[2]int{rel.toIdx, int(ts)}], sideSlotReq{edgeIdx: ei, isFrom: false, otherPos: bOther})
	}
	for _, list := range sideReqs {
		if len(list) <= 1 {
			continue
		}
		slices.SortStableFunc(list, func(a, b sideSlotReq) int {
			if a.otherPos < b.otherPos {
				return -1
			}
			if a.otherPos > b.otherPos {
				return 1
			}
			return a.edgeIdx - b.edgeIdx
		})
		n := len(list)
		for k, req := range list {
			slot := float32(0.24) + float32(0.52)*float32(k)/float32(n-1)
			if req.isFrom {
				ports[req.edgeIdx].fromSlot = slot
			} else {
				ports[req.edgeIdx].toSlot = slot
			}
		}
	}

	type routedEdgeInfo struct {
		ei             int
		pathID         int
		usedDetour     bool
		det            routedDetour
		p0, p1, p2, p3 [2]float32
		uStart, uEnd   [2]float32
	}
	var routedEdges []routedEdgeInfo

	// Pass 3b-1: Emit direct unobstructed curves first so their ports are registered.
	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx || needsDetour[ei] {
			continue
		}
		a, b := nodes[rel.fromIdx], nodes[rel.toIdx]
		pathID := pathIDs[ei]
		p0, p1, p2, p3, uStart, uEnd := directCurve(a, b, ports[ei])
		if cubicHitsRects(p0, p1, p2, p3, edgeHardObstacles(rel.fromIdx, rel.toIdx)) {
			needsDetour[ei] = true
			continue
		}
		s0, s3 := p0, p3
		if mLen := clsMarkerInset(rel.leftEnd); mLen > 0 {
			s0[0] -= uStart[0] * mLen
			s0[1] -= uStart[1] * mLen
		}
		if mLen := clsMarkerInset(rel.rightEnd); mLen > 0 {
			s3[0] -= uEnd[0] * mLen
			s3[1] -= uEnd[1] * mLen
		}
		verbs := []PathVerb{
			{Op: 'M', P: [3][2]float32{s0}},
			{Op: 'C', P: [3][2]float32{p1, p2, s3}},
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  verbs,
			Stroke: Ink{Kind: InkEdge},
			Width:  1.45,
			Dash:   rel.dashed,
			Path:   pathID,
		})
		appendClassMarker(&d, rel.leftEnd, p0[0], p0[1], uStart[0], uStart[1], pathID)
		appendClassMarker(&d, rel.rightEnd, p3[0], p3[1], uEnd[0], uEnd[1], pathID)
		usedPorts = append(usedPorts, p0, p3)
		edgeSegs[ei] = sampleEdgeSegments(verbs)
		routedEdges = append(routedEdges, routedEdgeInfo{
			ei: ei, pathID: pathID,
			p0: p0, p1: p1, p2: p2, p3: p3, uStart: uStart, uEnd: uEnd,
		})
	}

	// Pass 3b-2: Route blocked edges via obstacle-free detours with port spreading.
	var laneObs []detourRect
	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx || !needsDetour[ei] {
			continue
		}
		a, b := nodes[rel.fromIdx], nodes[rel.toIdx]
		pathID := pathIDs[ei]
		aRect := detourRect{a.x, a.y, a.x + a.w, a.y + a.h}
		bRect := detourRect{b.x, b.y, b.x + b.w, b.y + b.h}
		det := findObstacleFreeDetour(aRect, bRect, edgeHardObstacles(rel.fromIdx, rel.toIdx), laneObs, usedPorts, 26)
		p0, p3 := det.p0, det.p3
		uStart, uEnd := det.uStart, det.uEnd
		verbs := roundedPolylineVerbs(det.pts, clsMarkerInset(rel.leftEnd), clsMarkerInset(rel.rightEnd), uStart, uEnd)
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  verbs,
			Stroke: Ink{Kind: InkEdge},
			Width:  1.45,
			Dash:   rel.dashed,
			Path:   pathID,
		})
		appendClassMarker(&d, rel.leftEnd, p0[0], p0[1], uStart[0], uStart[1], pathID)
		appendClassMarker(&d, rel.rightEnd, p3[0], p3[1], uEnd[0], uEnd[1], pathID)
		usedPorts = append(usedPorts, p0, p3)
		edgeSegs[ei] = sampleEdgeSegments(verbs)
		laneObs = append(laneObs, detourRect{
			min(det.trunkA[0], det.trunkB[0]) - 10,
			min(det.trunkA[1], det.trunkB[1]) - 10,
			max(det.trunkA[0], det.trunkB[0]) + 10,
			max(det.trunkA[1], det.trunkB[1]) + 10,
		})
		routedEdges = append(routedEdges, routedEdgeInfo{
			ei: ei, pathID: pathID, usedDetour: true, det: det,
			p0: p0, p3: p3, uStart: uStart, uEnd: uEnd,
		})
	}

	// Pass 3b-3: Place cardinality and relationship labels avoiding cards, labels, and other edges.
	otherEdgeSegs := func(skipEI int) [][2][2]float32 {
		var out [][2][2]float32
		for ej, segs := range edgeSegs {
			if ej != skipEI {
				out = append(out, segs...)
			}
		}
		return out
	}
	for _, sc := range selfCardEdges {
		rel := rels[sc.ei]
		allOther := otherEdgeSegs(-1) // avoid all edge curves including the self-loop's own arc
		if rel.cardFrom != "" {
			cw, ch := measure(rel.cardFrom, clsCardSize, false)
			cx, cy := placeClassCardLabelClearDir(sc.p0, sc.uStart, sc.outFrom, cw, ch, blockedBoxes, allOther)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardFrom,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  sc.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
		if rel.cardTo != "" {
			cw, ch := measure(rel.cardTo, clsCardSize, false)
			cx, cy := placeClassCardLabelClearDir(sc.p3, sc.uEnd, sc.outTo, cw, ch, blockedBoxes, allOther)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardTo,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  sc.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
	}
	for _, info := range routedEdges {
		rel := rels[info.ei]
		if rel.cardFrom == "" && rel.cardTo == "" {
			continue
		}
		otherSegs := otherEdgeSegs(info.ei)
		if rel.cardFrom != "" {
			cw, ch := measure(rel.cardFrom, clsCardSize, false)
			cx, cy := placeClassCardLabelClear(info.p0, info.uStart, cw, ch, blockedBoxes, otherSegs)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardFrom,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  info.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
		if rel.cardTo != "" {
			cw, ch := measure(rel.cardTo, clsCardSize, false)
			cx, cy := placeClassCardLabelClear(info.p3, info.uEnd, cw, ch, blockedBoxes, otherSegs)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardTo,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  info.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
	}
	for _, sc := range selfCardEdges {
		rel := rels[sc.ei]
		allOther := otherEdgeSegs(-1) // avoid all edge curves including the self-loop's own arc
		if rel.cardFrom != "" {
			cw, ch := measure(rel.cardFrom, clsCardSize, false)
			cx, cy := placeClassCardLabelClearDir(sc.p0, sc.uStart, sc.outFrom, cw, ch, blockedBoxes, allOther)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardFrom,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  sc.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
		if rel.cardTo != "" {
			cw, ch := measure(rel.cardTo, clsCardSize, false)
			cx, cy := placeClassCardLabelClearDir(sc.p3, sc.uEnd, sc.outTo, cw, ch, blockedBoxes, allOther)
			d.Labels = append(d.Labels, LabelOp{
				Text:  rel.cardTo,
				X:     cx,
				Y:     cy,
				W:     cw + 2,
				H:     ch,
				Size:  clsCardSize,
				Align: 0,
				Pill:  true,
				Ink:   Ink{Kind: InkMuted},
				Path:  sc.pathID,
			})
			blockedBoxes = append(blockedBoxes, [4]float32{cx - 4, cy - 2, cx + cw + 6, cy + ch + 2})
		}
	}
	for _, info := range routedEdges {
		rel := rels[info.ei]
		if rel.label == "" {
			continue
		}
		lw, lh := measure(rel.label, clsEdgeSize, false)
		var lx, ly float32
		if info.usedDetour {
			lx, ly = placeSegmentLabelClear(info.det.trunkA, info.det.trunkB, lw, lh, blockedBoxes, otherEdgeSegs(info.ei))
		} else {
			lx, ly = placeCubicLabelClear(info.p0, info.p1, info.p2, info.p3, lw, lh, blockedBoxes, totalW, totalH)
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  rel.label,
			X:     lx,
			Y:     ly,
			W:     lw + 2,
			H:     lh,
			Size:  clsEdgeSize,
			Align: 0,
			Pill:  true,
			Ink:   Ink{Kind: InkMuted},
			Path:  info.pathID,
		})
		blockedBoxes = append(blockedBoxes, [4]float32{lx - 5, ly - 3, lx + lw + 7, ly + lh + 3})
	}

	// 4. Emit foreground class cards and note cards.
	for _, nd := range nodes {
		if nd.isNote {
			d.Ops = append(d.Ops, DrawOp{
				X:      nd.x,
				Y:      nd.y,
				W:      nd.w,
				H:      nd.h,
				Radius: 8,
				Fill:   Ink{Kind: InkToneFill, Tone: toneYellow},
				Stroke: Ink{Kind: InkToneLine, Tone: toneYellow},
				Width:  1.2,
				Shape:  nd.shapeID,
			})
			_, th := measure(nd.display, clsMemberSize, false)
			d.Labels = append(d.Labels, LabelOp{
				Text:  nd.display,
				X:     nd.x + 10,
				Y:     nd.y + (nd.h-th)/2,
				W:     nd.w - 20,
				H:     th,
				Size:  clsMemberSize,
				Align: -1,
				Ink:   Ink{Kind: InkToneText, Tone: toneYellow},
				Shape: nd.shapeID,
			})
			continue
		}

		// Card body with subtle drop shadow.
		d.Ops = append(d.Ops, DrawOp{
			X:      nd.x,
			Y:      nd.y,
			W:      nd.w,
			H:      nd.h,
			Radius: 9,
			Fill:   Ink{Kind: InkCard},
			Stroke: Ink{Kind: InkToneLine, Tone: nd.tone},
			Width:  1.3,
			Shadow: true,
			Shape:  nd.shapeID,
		})
		// Top tinted header band (rounded top corners, square bottom unless empty body).
		botR := float32(0)
		if nd.attrH == 0 && nd.methH == 0 {
			botR = 8.4
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs: roundCornersRectVerbs(nd.x+0.7, nd.y+0.7, nd.w-1.4, nd.headH-0.7, [4]float32{8.4, 8.4, botR, botR}),
			Fill:  Ink{Kind: InkToneFill, Tone: nd.tone},
			Shape: nd.shapeID,
		})

		// Stereotype + Class name labels.
		if nd.stereotype != "" {
			stTxt := "«" + nd.stereotype + "»"
			_, sth := measure(stTxt, clsStereoSize, false)
			d.Labels = append(d.Labels, LabelOp{
				Text:  stTxt,
				X:     nd.x + 8,
				Y:     nd.y + 6,
				W:     nd.w - 16,
				H:     sth,
				Size:  clsStereoSize,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: nd.tone},
				Shape: nd.shapeID,
			})
			_, nh := measure(nd.display, clsNameSize, true)
			d.Labels = append(d.Labels, LabelOp{
				Text:  nd.display,
				X:     nd.x + 8,
				Y:     nd.y + 6 + sth + 2,
				W:     nd.w - 16,
				H:     nh,
				Size:  clsNameSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: nd.tone},
				Shape: nd.shapeID,
			})
		} else {
			_, nh := measure(nd.display, clsNameSize, true)
			d.Labels = append(d.Labels, LabelOp{
				Text:  nd.display,
				X:     nd.x + 8,
				Y:     nd.y + (nd.headH-nh)/2,
				W:     nd.w - 16,
				H:     nh,
				Size:  clsNameSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: nd.tone},
				Shape: nd.shapeID,
			})
		}

		// Attributes compartment.
		curY := nd.y + nd.headH
		if len(nd.attrs) > 0 {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(nd.x+0.8, curY, nd.x+nd.w-0.8, curY),
				Stroke: Ink{Kind: InkToneLine, Tone: nd.tone},
				Width:  1.0,
				Shape:  nd.shapeID,
			})
			appendClassMembers(&d, nd, nd.attrs, curY+7, measure)
			curY += nd.attrH
		}

		// Methods compartment.
		if len(nd.methods) > 0 {
			divInk := Ink{Kind: InkCardLine}
			if len(nd.attrs) == 0 {
				divInk = Ink{Kind: InkToneLine, Tone: nd.tone}
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(nd.x+0.8, curY, nd.x+nd.w-0.8, curY),
				Stroke: divInk,
				Width:  0.95,
				Shape:  nd.shapeID,
			})
			appendClassMembers(&d, nd, nd.methods, curY+7, measure)
		}
	}

	expandDiagramToFitOpsAndLabels(&d, clsPadX, clsPadY, topOffset)
	return d, nil
}

func appendClassMembers(d *Diagram, nd *clsNode, members []clsMember, startY float32, measure MeasureFunc) {
	for i, m := range members {
		y := startY + float32(i)*clsRowH
		_, mh := measure("Ag", clsMemberSize, false)
		ly := y + (clsRowH-mh)/2
		if m.vis != 0 {
			visTone := toneBlue
			switch m.vis {
			case '+':
				visTone = toneGreen
			case '-':
				visTone = toneRed
			case '#':
				visTone = toneOrange
			}
			d.Labels = append(d.Labels, LabelOp{
				Text:  string(m.vis),
				X:     nd.x + 11,
				Y:     ly,
				W:     12,
				H:     mh,
				Size:  clsMemberSize,
				Bold:  true,
				Align: -1,
				Ink:   Ink{Kind: InkToneText, Tone: visTone},
				Shape: nd.shapeID,
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  m.text,
				X:     nd.x + 23,
				Y:     ly,
				W:     nd.w - 33,
				H:     mh,
				Size:  clsMemberSize,
				Align: -1,
				Ink:   Ink{Kind: InkText},
				Shape: nd.shapeID,
			})
		} else {
			d.Labels = append(d.Labels, LabelOp{
				Text:  m.text,
				X:     nd.x + 12,
				Y:     ly,
				W:     nd.w - 24,
				H:     mh,
				Size:  clsMemberSize,
				Align: -1,
				Ink:   Ink{Kind: InkText},
				Shape: nd.shapeID,
			})
		}
	}
}

func measureClassCard(nd *clsNode, measure MeasureFunc) {
	if nd.isNote {
		wrapped, tw, th := wrapClassText(nd.display, clsMemberSize, false, 200, measure)
		nd.display = wrapped
		nd.w = clamp32(tw+24, 110, 230)
		nd.h = max(36, th+16)
		return
	}
	// Wrap long class names so Window, PDF, and HTML SVG stay aligned inside card width.
	wrappedName, nameW, nameH := wrapClassText(nd.display, clsNameSize, true, clsMaxCardW-28, measure)
	nd.display = wrappedName
	maxW := nameW + 28
	if nd.stereotype != "" {
		stW, stH := measure("«"+nd.stereotype+"»", clsStereoSize, false)
		maxW = max(maxW, stW+24)
		nd.headH = max(44, stH+nameH+16)
	} else {
		nd.headH = max(32, nameH+14)
	}
	checkList := func(list []clsMember) {
		for i := range list {
			lead := float32(24)
			if list[i].vis != 0 {
				lead = 35
			}
			mw, _ := measure(list[i].text, clsMemberSize, false)
			if mw+lead > clsMaxCardW {
				list[i].text = clsTruncateText(list[i].text, clsMemberSize, clsMaxCardW-lead, measure)
				mw, _ = measure(list[i].text, clsMemberSize, false)
			}
			maxW = max(maxW, mw+lead)
		}
	}
	checkList(nd.attrs)
	checkList(nd.methods)
	if len(nd.attrs) > 0 {
		nd.attrH = float32(len(nd.attrs))*clsRowH + 14
	}
	if len(nd.methods) > 0 {
		nd.methH = float32(len(nd.methods))*clsRowH + 14
	}
	nd.w = clamp32(maxW, clsMinCardW, clsMaxCardW)
	if nd.attrH == 0 && nd.methH == 0 {
		// Fill the full card height with the tinted header so empty classes have no bottom strip.
		nd.headH = max(nd.headH, 38)
	}
	nd.h = nd.headH + nd.attrH + nd.methH
}

func assignClassRanks(nodes []*clsNode, rels []clsRel, nsList []*clsNamespace) {
	n := len(nodes)
	adj := make([][]int, n)
	inDeg := make([]int, n)

	for _, rel := range rels {
		if rel.fromIdx == rel.toIdx {
			continue
		}
		u, v := rel.fromIdx, rel.toIdx
		// Keep UML inheritance/realization parent on a higher rank than child.
		switch {
		case rel.rightEnd == clsEndInherit && rel.leftEnd != clsEndInherit:
			u, v = rel.toIdx, rel.fromIdx
		case rel.leftEnd == clsEndArrow && rel.rightEnd == clsEndNone:
			u, v = rel.toIdx, rel.fromIdx
		case rel.rightEnd == clsEndCompose || rel.rightEnd == clsEndAggregate:
			if rel.leftEnd == clsEndNone {
				u, v = rel.toIdx, rel.fromIdx
			}
		}
		adj[u] = append(adj[u], v)
		inDeg[v]++
	}

	// Cycle-safe Kahn + longest-path rank propagation.
	rank := make([]int, n)
	visited := make([]bool, n)
	var queue []int
	for i := 0; i < n; i++ {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 || slices.Contains(visited, false) {
		if len(queue) == 0 {
			// Break any cycle deterministically by picking lowest unvisited index.
			for i := 0; i < n; i++ {
				if !visited[i] {
					queue = append(queue, i)
					break
				}
			}
		}
		u := queue[0]
		queue = queue[1:]
		if visited[u] {
			continue
		}
		visited[u] = true
		for _, v := range adj[u] {
			if !visited[v] && rank[v] < rank[u]+1 {
				rank[v] = rank[u] + 1
			}
			inDeg[v]--
			if inDeg[v] <= 0 && !visited[v] {
				queue = append(queue, v)
			}
		}
	}

	// Avoid placing an entire namespace across disjoint rank holes where a non-member
	// would be trapped inside its bounding box: keep small namespaces on a single rank
	// when they have no internal edges between members.
	for _, ns := range nsList {
		if len(ns.members) <= 1 {
			continue
		}
		inSet := make(map[int]bool, len(ns.members))
		for _, idx := range ns.members {
			inSet[idx] = true
		}
		hasInternalEdge := false
		for _, rel := range rels {
			if rel.fromIdx != rel.toIdx && inSet[rel.fromIdx] && inSet[rel.toIdx] {
				hasInternalEdge = true
				break
			}
		}
		if !hasInternalEdge {
			minR := rank[ns.members[0]]
			for _, idx := range ns.members[1:] {
				minR = min(minR, rank[idx])
			}
			for _, idx := range ns.members {
				rank[idx] = minR
			}
		}
	}

	// Compact unused empty rank gaps.
	used := make(map[int]bool, n)
	for _, r := range rank {
		used[r] = true
	}
	var sortedRanks []int
	for r := range used {
		sortedRanks = append(sortedRanks, r)
	}
	slices.Sort(sortedRanks)
	remap := make(map[int]int, len(sortedRanks))
	for i, r := range sortedRanks {
		remap[r] = i
	}
	for i, nd := range nodes {
		nd.rank = remap[rank[i]]
	}
}

func orderClassRanks(ranks [][]*clsNode, rels []clsRel, nsByName map[string]int) {
	// Keep nodes of the same namespace contiguous within each rank, then run a light
	// barycenter pass against the preceding rank to minimize edge crossings.
	for r := range ranks {
		slices.SortStableFunc(ranks[r], func(a, b *clsNode) int {
			na, nb := -1, -1
			if a.namespace != "" {
				na = nsByName[a.namespace]
			}
			if b.namespace != "" {
				nb = nsByName[b.namespace]
			}
			if na != nb {
				return na - nb
			}
			return a.order - b.order
		})
	}
	for r := 1; r < len(ranks); r++ {
		prevPos := make(map[int]float32, len(ranks[r-1]))
		for i, nd := range ranks[r-1] {
			prevPos[nd.order] = float32(i)
		}
		bary := make(map[int]float32, len(ranks[r]))
		for i, nd := range ranks[r] {
			var sum float32
			var cnt int
			for _, rel := range rels {
				if rel.fromIdx == nd.order {
					if p, ok := prevPos[rel.toIdx]; ok {
						sum += p
						cnt++
					}
				} else if rel.toIdx == nd.order {
					if p, ok := prevPos[rel.fromIdx]; ok {
						sum += p
						cnt++
					}
				}
			}
			if cnt > 0 {
				bary[nd.order] = sum / float32(cnt)
			} else {
				bary[nd.order] = float32(i) + 0.5
			}
		}
		slices.SortStableFunc(ranks[r], func(a, b *clsNode) int {
			na, nb := -1, -1
			if a.namespace != "" {
				na = nsByName[a.namespace]
			}
			if b.namespace != "" {
				nb = nsByName[b.namespace]
			}
			if na != nb {
				return na - nb
			}
			if bary[a.order] < bary[b.order] {
				return -1
			}
			if bary[a.order] > bary[b.order] {
				return 1
			}
			return a.order - b.order
		})
	}
}

func clsMarkerInset(kind clsEndKind) float32 {
	switch kind {
	case clsEndInherit:
		return 10.5
	case clsEndCompose, clsEndAggregate:
		return 13.5
	case clsEndLollipop:
		return 8.5
	default:
		return 0
	}
}

func appendClassMarker(d *Diagram, kind clsEndKind, tipX, tipY, ux, uy float32, pathID int) {
	if kind == clsEndNone {
		return
	}
	px, py := -uy, ux
	pt := func(back, side float32) [2]float32 {
		return [2]float32{tipX - ux*back + px*side, tipY - uy*back + py*side}
	}
	switch kind {
	case clsEndInherit:
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{{tipX, tipY}}},
				{Op: 'L', P: [3][2]float32{pt(11, -6)}},
				{Op: 'L', P: [3][2]float32{pt(11, 6)}},
				{Op: 'Z'},
			},
			Fill:   Ink{Kind: InkPaper},
			Stroke: Ink{Kind: InkEdge},
			Width:  1.45,
			Path:   pathID,
		})
	case clsEndCompose:
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{{tipX, tipY}}},
				{Op: 'L', P: [3][2]float32{pt(7, -4.6)}},
				{Op: 'L', P: [3][2]float32{pt(14, 0)}},
				{Op: 'L', P: [3][2]float32{pt(7, 4.6)}},
				{Op: 'Z'},
			},
			Fill:   Ink{Kind: InkEdge},
			Stroke: Ink{Kind: InkEdge},
			Width:  1.2,
			Path:   pathID,
		})
	case clsEndAggregate:
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{{tipX, tipY}}},
				{Op: 'L', P: [3][2]float32{pt(7, -4.6)}},
				{Op: 'L', P: [3][2]float32{pt(14, 0)}},
				{Op: 'L', P: [3][2]float32{pt(7, 4.6)}},
				{Op: 'Z'},
			},
			Fill:   Ink{Kind: InkPaper},
			Stroke: Ink{Kind: InkEdge},
			Width:  1.4,
			Path:   pathID,
		})
	case clsEndArrow:
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{pt(9, -4.8)}},
				{Op: 'L', P: [3][2]float32{{tipX, tipY}}},
				{Op: 'L', P: [3][2]float32{pt(9, 4.8)}},
			},
			Stroke: Ink{Kind: InkEdge},
			Width:  1.55,
			Path:   pathID,
		})
	case clsEndLollipop:
		r := float32(4.2)
		cx, cy := tipX-ux*r, tipY-uy*r
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  circleVerbs(cx, cy, r),
			Fill:   Ink{Kind: InkPaper},
			Stroke: Ink{Kind: InkEdge},
			Width:  1.4,
			Path:   pathID,
		})
	}
}

func placeClassCardLabelClear(anchor, uInto [2]float32, w, h float32, blocked [][4]float32, otherSegs [][2][2]float32) (float32, float32) {
	return placeClassCardLabelClearDir(anchor, uInto, 1, w, h, blocked, otherSegs)
}

func placeClassCardLabelClearDir(anchor, uInto [2]float32, prefSign, w, h float32, blocked [][4]float32, otherSegs [][2][2]float32) (float32, float32) {
	// Step away from the card border along -uInto, offset perpendicularly to clear our
	// own shaft, and search nearby positions that avoid cards, other labels, and other edges.
	if prefSign == 0 {
		prefSign = 1
	}
	px, py := -uInto[1]*prefSign, uInto[0]*prefSign
	hitsBlocked := func(x, y float32) bool {
		x0, y0, x1, y1 := x-3, y-2, x+w+3, y+h+2
		for _, r := range blocked {
			if x0 < r[2] && x1 > r[0] && y0 < r[3] && y1 > r[1] {
				return true
			}
		}
		return false
	}
	segHits := func(x, y float32) int {
		r := detourRect{x - 2, y - 2, x + w + 2, y + h + 2}
		n := 0
		for _, seg := range otherSegs {
			if r.segHits(seg[0], seg[1]) {
				n++
			}
		}
		return n
	}

	perpBase := float32(12)
	if abs32(px) > 0.5 {
		perpBase = max(perpBase, w/2+6)
	} else {
		perpBase = max(perpBase, h/2+6)
	}
	type candOff struct{ along, perp float32 }
	offs := []candOff{
		{18, perpBase},
		{18, -perpBase},
		{14, perpBase},
		{14, -perpBase},
		{26, perpBase},
		{26, -perpBase},
		{18, perpBase + 10},
		{18, -(perpBase + 10)},
		{34, perpBase},
		{34, -perpBase},
	}
	bestX := anchor[0] - uInto[0]*18 + px*perpBase - w/2
	bestY := anchor[1] - uInto[1]*18 + py*perpBase - h/2
	bestBlk := true
	bestSeg := int(1e9)
	for _, o := range offs {
		cx := anchor[0] - uInto[0]*o.along + px*o.perp
		cy := anchor[1] - uInto[1]*o.along + py*o.perp
		x, y := cx-w/2, cy-h/2
		blk := hitsBlocked(x, y)
		sh := segHits(x, y)
		if !blk && sh == 0 {
			return x, y
		}
		if (bestBlk && !blk) || (blk == bestBlk && sh < bestSeg) {
			bestBlk = blk
			bestSeg = sh
			bestX, bestY = x, y
		}
	}
	return bestX, bestY
}

// evalCubicPt evaluates a cubic Bezier curve at parameter t in [0, 1].
func evalCubicPt(p0, p1, p2, p3 [2]float32, t float32) [2]float32 {
	u := 1 - t
	return [2]float32{
		u*u*u*p0[0] + 3*u*u*t*p1[0] + 3*u*t*t*p2[0] + t*t*t*p3[0],
		u*u*u*p0[1] + 3*u*u*t*p1[1] + 3*u*t*t*p2[1] + t*t*t*p3[1],
	}
}

// placeCubicLabelClear finds a non-overlapping position along a cubic Bezier curve
// (testing midpoint first, then staggered points and slight perpendicular offsets)
// so crossing or parallel edge labels never overlap cards or each other.
func placeCubicLabelClear(p0, p1, p2, p3 [2]float32, w, h float32, blocked [][4]float32, maxW, maxH float32) (float32, float32) {
	overlapsAny := func(x, y float32) bool {
		x0, y0, x1, y1 := x-4, y-2, x+w+4, y+h+2
		for _, b := range blocked {
			if x0 < b[2] && x1 > b[0] && y0 < b[3] && y1 > b[1] {
				return true
			}
		}
		return false
	}
	inBounds := func(x, y float32) bool {
		return x >= 4 && y >= 4 && x+w <= maxW-4 && y+h <= maxH-4
	}
	tCands := []float32{0.50, 0.34, 0.66, 0.25, 0.75, 0.42, 0.58}
	for _, t := range tCands {
		pt := evalCubicPt(p0, p1, p2, p3, t)
		x, y := pt[0]-w/2, pt[1]-h/2
		if inBounds(x, y) && !overlapsAny(x, y) {
			return x, y
		}
	}
	// Try small vertical/horizontal nudges around midpoint and staggered t values.
	nudges := [][2]float32{
		{0, -(h + 8)}, {0, h + 8}, {-(w/2 + 12), 0}, {w/2 + 12, 0},
		{0, -(h + 22)}, {0, h + 22},
	}
	for _, t := range []float32{0.50, 0.32, 0.68} {
		pt := evalCubicPt(p0, p1, p2, p3, t)
		for _, d := range nudges {
			x := clamp32(pt[0]-w/2+d[0], 4, max(4, maxW-w-4))
			y := clamp32(pt[1]-h/2+d[1], 4, max(4, maxH-h-4))
			if !overlapsAny(x, y) {
				return x, y
			}
		}
	}
	mid := evalCubicPt(p0, p1, p2, p3, 0.5)
	return clamp32(mid[0]-w/2, 4, max(4, maxW-w-4)), clamp32(mid[1]-h/2, 4, max(4, maxH-h-4))
}

func parseClassDirection(s string) (flowDir, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TB", "TD":
		return dirTD, true
	case "BT":
		return dirBT, true
	case "LR":
		return dirLR, true
	case "RL":
		return dirRL, true
	}
	return dirTD, false
}

func normalizeClassID(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, ":::"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.Trim(s, "`\"")
	return strings.TrimSpace(s)
}

func baseClassID(normID string) string {
	if idx := strings.IndexByte(normID, '~'); idx > 0 {
		return strings.TrimSpace(normID[:idx])
	}
	return normID
}

func formatClassGenerics(s string) string {
	// Convert Mermaid generic syntax including Unicode, Go type symbols ([]byte, *Block),
	// and nested generics:
	// `List~文档~` -> `List<文档>`, `Channel~[]byte~` -> `Channel<[]byte>`,
	// `List~List~int~~` -> `List<List<int>>`, `List~string~[]` -> `List<string>[]`.
	if !strings.ContainsRune(s, '~') {
		return s
	}
	runes := []rune(s)
	totalTildes := 0
	for _, r := range runes {
		if r == '~' {
			totalTildes++
		}
	}
	isOwnerChar := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
	}
	isArgStart := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) ||
			r == '_' || r == '?' || r == '[' || r == '*' || r == '&' || r == '('
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	seen := 0
	for i, r := range runes {
		if r != '~' {
			b.WriteRune(r)
			continue
		}
		seen++
		rem := totalTildes - seen
		hasPrevOwner := i > 0 && isOwnerChar(runes[i-1])
		hasNextArg := i+1 < len(runes) && isArgStart(runes[i+1])
		if hasPrevOwner && hasNextArg && rem >= depth+1 {
			b.WriteByte('<')
			depth++
		} else if depth > 0 {
			b.WriteByte('>')
			depth--
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseClassDecl(rest string) (id, display, inlineBody string, hasBrace, opensBlock bool, err error) {
	s := strings.TrimSpace(rest)
	if s == "" {
		return "", "", "", false, false, errors.New("class declaration requires a name")
	}
	if brace := strings.IndexByte(s, '{'); brace >= 0 {
		hasBrace = true
		head := strings.TrimSpace(s[:brace])
		after := strings.TrimSpace(s[brace+1:])
		if body, closed := clsStripClosingBrace(after); closed {
			inlineBody = body
		} else {
			inlineBody = after
			opensBlock = true
		}
		s = head
	}
	// Strip optional :::cssClass
	if idx := strings.Index(s, ":::"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	// Optional display label: `Name["Display Label"]`
	if lb := strings.IndexByte(s, '['); lb > 0 && strings.HasSuffix(s, "]") {
		id = normalizeClassID(s[:lb])
		display = unquoteMermaidText(strings.TrimSpace(s[lb+1 : len(s)-1]))
	} else {
		id = normalizeClassID(s)
	}
	if id == "" {
		return "", "", "", false, false, errors.New("class declaration has empty name")
	}
	return id, display, inlineBody, hasBrace, opensBlock, nil
}

// clsStripClosingBrace strips an unmatched trailing '}' outside double quotes so
// inline Go type literals such as `interface{}` or `struct{}` do not prematurely
// terminate an enclosing `class { ... }` block.
func clsStripClosingBrace(s string) (string, bool) {
	inQ := false
	depth := 0
	lastUnmatched := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' && (i == 0 || s[i-1] != '\\') {
			inQ = !inQ
			continue
		}
		if inQ {
			continue
		}
		switch c {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			} else {
				lastUnmatched = i
			}
		}
	}
	if lastUnmatched >= 0 && strings.TrimSpace(s[lastUnmatched+1:]) == "" {
		return strings.TrimSpace(s[:lastUnmatched]), true
	}
	return s, false
}

// cubicClearControlSpan computes the symmetric cubic Bezier control-point half-span c
// needed so a self-loop starting/ending at ±a0 with normal control height reach stays
// at least clearSpan away from the centerline throughout the inner loop depth clearDepth.
func cubicClearControlSpan(a0, reach, clearSpan, clearDepth float32) float32 {
	if clearSpan <= 0 || reach <= 1 {
		return a0
	}
	need := clearSpan + 14
	eval := func(depth float32) float32 {
		u := clamp32(depth/(3*reach), 0.04, 0.235)
		s := 1 - 4*u
		root := float32(math.Sqrt(float64(s)))
		return (clearSpan/root - s*a0) / (3 * u)
	}
	hi := min(clearDepth, reach*0.70)
	lo := max(float32(14), hi-24)
	return max(need, max(eval(hi), eval(lo)))
}

// cubicMaxHalfSpan returns the maximum lateral half-extent of a symmetric cubic
// Bezier loop with endpoint half-span a0 and control-point half-span c.
func cubicMaxHalfSpan(a0, c float32) float32 {
	if c <= a0 {
		return a0
	}
	// Peak lateral excursion occurs inside t in (0.12, 0.30); sample finely for exactness.
	best := a0
	for k := 1; k <= 12; k++ {
		t := float32(k) * 0.035
		u := 1 - t
		x := u*u*u*(-a0) + 3*u*u*t*(-c) + 3*u*t*t*c + t*t*t*a0
		if ax := abs32(x); ax > best {
			best = ax
		}
	}
	return best
}

func parseClassMember(raw string) (clsMember, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return clsMember{}, false
	}
	var vis byte
	switch s[0] {
	case '+', '-', '#', '~':
		if len(s) > 1 {
			vis = s[0]
			s = strings.TrimSpace(s[1:])
		}
	}
	s = formatClassGenerics(s)
	isMethod := strings.ContainsRune(s, '(') && strings.ContainsRune(s, ')')
	return clsMember{vis: vis, text: s}, isMethod
}

func parseClassNote(rest string) (targetID, text string) {
	s := strings.TrimSpace(rest)
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "for ") {
		after := strings.TrimSpace(s[4:])
		if sp := strings.IndexAny(after, " \t"); sp > 0 {
			targetID = normalizeClassID(after[:sp])
			text = unquoteMermaidText(strings.TrimSpace(after[sp+1:]))
			return targetID, replaceLabelBreaks(text)
		}
	}
	return "", replaceLabelBreaks(unquoteMermaidText(s))
}

func clsHasUnclosedQuote(s string) bool {
	inQ := false
	for i := 0; i < len(s); i++ {
		if s[i] == '"' && (i == 0 || s[i-1] != '\\') {
			inQ = !inQ
		}
	}
	return inQ
}

func clsFindMemberColon(s string) int {
	inQ := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' && (i == 0 || s[i-1] != '\\') {
			inQ = !inQ
			continue
		}
		if !inQ && c == ':' {
			// Skip :::cssClass syntax.
			if i+2 < len(s) && s[i+1] == ':' && s[i+2] == ':' {
				i += 2
				continue
			}
			return i
		}
	}
	return -1
}

type clsOpSpec struct {
	tok      string
	leftEnd  clsEndKind
	rightEnd clsEndKind
	dashed   bool
}

// Ordered longest-first so compound operators match before shorter substrings.
var clsRelOps = []clsOpSpec{
	{"<|--|>", clsEndInherit, clsEndInherit, false},
	{"<|..|>", clsEndInherit, clsEndInherit, true},
	{"<|--", clsEndInherit, clsEndNone, false},
	{"--|>", clsEndNone, clsEndInherit, false},
	{"<|..", clsEndInherit, clsEndNone, true},
	{"..|>", clsEndNone, clsEndInherit, true},
	{"<-->", clsEndArrow, clsEndArrow, false},
	{"<..>", clsEndArrow, clsEndArrow, true},
	{"*--*", clsEndCompose, clsEndCompose, false},
	{"o--o", clsEndAggregate, clsEndAggregate, false},
	{"()--", clsEndLollipop, clsEndNone, false},
	{"--()", clsEndNone, clsEndLollipop, false},
	{"*--", clsEndCompose, clsEndNone, false},
	{"--*", clsEndNone, clsEndCompose, false},
	{"*..", clsEndCompose, clsEndNone, true},
	{"..*", clsEndNone, clsEndCompose, true},
	{"o--", clsEndAggregate, clsEndNone, false},
	{"--o", clsEndNone, clsEndAggregate, false},
	{"o..", clsEndAggregate, clsEndNone, true},
	{"..o", clsEndNone, clsEndAggregate, true},
	{"-->", clsEndNone, clsEndArrow, false},
	{"<--", clsEndArrow, clsEndNone, false},
	{"..>", clsEndNone, clsEndArrow, true},
	{"<..", clsEndArrow, clsEndNone, true},
	{"--", clsEndNone, clsEndNone, false},
	{"..", clsEndNone, clsEndNone, true},
}

func parseClassRelation(line string) (rel clsRel, fromID, toID string, ok bool) {
	// Peel optional trailing ": label" outside quotes.
	mainPart := line
	var label string
	if colon := clsFindMemberColon(line); colon >= 0 {
		// Check whether a relation operator exists BEFORE the colon.
		before := strings.TrimSpace(line[:colon])
		if _, _, found := findClassRelOp(before); found {
			mainPart = before
			label = normalizeLabel(strings.TrimSpace(line[colon+1:]))
		}
	}

	op, pos, found := findClassRelOp(mainPart)
	if !found {
		return clsRel{}, "", "", false
	}
	leftRaw := strings.TrimSpace(mainPart[:pos])
	rightRaw := strings.TrimSpace(mainPart[pos+len(op.tok):])
	if leftRaw == "" || rightRaw == "" {
		return clsRel{}, "", "", false
	}

	// Extract optional quoted cardinality from end of leftRaw and start of rightRaw.
	var cardFrom, cardTo string
	if strings.HasSuffix(leftRaw, "\"") {
		if q := strings.LastIndexByte(leftRaw[:len(leftRaw)-1], '"'); q > 0 {
			cardFrom = leftRaw[q+1 : len(leftRaw)-1]
			leftRaw = strings.TrimSpace(leftRaw[:q])
		}
	}
	if strings.HasPrefix(rightRaw, "\"") {
		if q := strings.IndexByte(rightRaw[1:], '"'); q >= 0 {
			cardTo = rightRaw[1 : q+1]
			rightRaw = strings.TrimSpace(rightRaw[q+2:])
		}
	}

	fromID = normalizeClassID(leftRaw)
	toID = normalizeClassID(rightRaw)
	if fromID == "" || toID == "" || strings.ContainsAny(fromID, " \t") || strings.ContainsAny(toID, " \t") {
		return clsRel{}, "", "", false
	}
	return clsRel{
		leftEnd:  op.leftEnd,
		rightEnd: op.rightEnd,
		dashed:   op.dashed,
		cardFrom: cardFrom,
		cardTo:   cardTo,
		label:    label,
	}, fromID, toID, true
}

func findClassRelOp(s string) (clsOpSpec, int, bool) {
	for _, op := range clsRelOps {
		inQ := false
		for i := 0; i+len(op.tok) <= len(s); i++ {
			if s[i] == '"' && (i == 0 || s[i-1] != '\\') {
				inQ = !inQ
				continue
			}
			if inQ {
				continue
			}
			if s[i:i+len(op.tok)] == op.tok {
				// Avoid matching ".." inside cardinalities or identifiers without spaces/boundaries;
				// for short "--"/".." require whitespace around operator or non-identifier neighbor.
				if op.tok == "--" || op.tok == ".." {
					if i == 0 || i+len(op.tok) >= len(s) {
						continue
					}
					// Skip if part of a longer marker like <|-- or ..>.
					prev, next := s[i-1], s[i+len(op.tok)]
					if prev == '-' || prev == '.' || next == '-' || next == '.' {
						continue
					}
					if op.tok == "--" && isClassWordChar(prev) && isClassWordChar(next) {
						continue
					}
					if op.tok == ".." && isClassWordChar(prev) && isClassWordChar(next) {
						continue
					}
				}
				return op, i, true
			}
		}
	}
	return clsOpSpec{}, -1, false
}

func isClassWordChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func clsTruncateText(s string, size, maxW float32, measure MeasureFunc) string {
	if w, _ := measure(s, size, false); w <= maxW {
		return s
	}
	runes := []rune(s)
	const ell = "…"
	for n := len(runes) - 1; n > 1; n-- {
		cand := string(runes[:n]) + ell
		if w, _ := measure(cand, size, false); w <= maxW {
			return cand
		}
	}
	return ell
}

func clsIsNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '！', '？',
		'）', '》', '〉', '】', '」', '』', '〕', '］', '｝',
		'”', '’', '…', '—', '·', '・', '％', '℃', '～':
		return true
	}
	return false
}

func clsIsNoLineEnd(r rune) bool {
	switch r {
	case '（', '《', '〈', '【', '「', '『', '〔', '［', '｛',
		'“', '‘', '￥':
		return true
	}
	return false
}

func clsTokenizeWrap(s string) []string {
	var out []string
	var word []rune
	var prefix []rune
	emit := func(tok string) {
		if len(prefix) > 0 {
			tok = string(prefix) + tok
			prefix = nil
		}
		out = append(out, tok)
	}
	flushWord := func() {
		if len(word) > 0 {
			emit(string(word))
			word = nil
		}
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			flushWord()
			if len(prefix) > 0 {
				out = append(out, string(prefix))
				prefix = nil
			}
			if len(out) == 0 || out[len(out)-1] != " " {
				out = append(out, " ")
			}
		case clsIsNoLineStart(r):
			flushWord()
			if len(prefix) > 0 {
				emit(string(r))
			} else if len(out) > 0 && out[len(out)-1] != " " {
				out[len(out)-1] += string(r)
			} else {
				out = append(out, string(r))
			}
		case clsIsNoLineEnd(r):
			flushWord()
			prefix = append(prefix, r)
		case r >= 0x2E80:
			flushWord()
			emit(string(r))
		case r == '-' || r == '/':
			// Allow clean breaks right after hyphens/slashes inside long compound words.
			word = append(word, r)
			flushWord()
		default:
			word = append(word, r)
		}
	}
	flushWord()
	if len(prefix) > 0 {
		out = append(out, string(prefix))
	}
	return out
}

// clsSplitCamelToken breaks an overlong CamelCase or snake_case identifier at
// word boundaries (lower->Upper, ACRONYM->Word, or after '_') before resorting to rune chopping.
func clsSplitCamelToken(tok string) []string {
	runes := []rune(tok)
	if len(runes) <= 2 {
		return []string{tok}
	}
	var parts []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		splitHere := false
		if prev == '_' && cur != '_' {
			splitHere = true
		} else if unicode.IsLower(prev) && unicode.IsUpper(cur) {
			splitHere = true
		} else if unicode.IsUpper(prev) && unicode.IsUpper(cur) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
			splitHere = true
		}
		if splitHere && i > start {
			parts = append(parts, string(runes[start:i]))
			start = i
		}
	}
	parts = append(parts, string(runes[start:]))
	return parts
}

func clsWrapTokens(tokens []string, size float32, bold bool, maxW float32, measure MeasureFunc) []string {
	var out []string
	var cur string
	flush := func() {
		if t := strings.TrimSpace(cur); t != "" {
			out = append(out, t)
		}
		cur = ""
	}
	appendOversized := func(tok string) {
		var piece []rune
		for _, r := range []rune(tok) {
			pCand := string(append(piece, r))
			if pw, _ := measure(pCand, size, bold); pw > maxW && len(piece) > 0 {
				out = append(out, string(piece))
				piece = []rune{r}
			} else {
				piece = append(piece, r)
			}
		}
		cur = string(piece)
	}
	for _, tok := range tokens {
		if tok == " " {
			if cur != "" {
				cur += " "
			}
			continue
		}
		cand := cur + tok
		if cw, _ := measure(strings.TrimSpace(cand), size, bold); cw <= maxW {
			cur = cand
			continue
		}
		if strings.TrimSpace(cur) != "" {
			flush()
		}
		if tw, _ := measure(tok, size, bold); tw <= maxW {
			cur = tok
			continue
		}
		// Prefer splitting long CamelCase / snake_case identifiers at word boundaries.
		if camelParts := clsSplitCamelToken(tok); len(camelParts) > 1 {
			for _, part := range camelParts {
				if cur != "" {
					if cw, _ := measure(cur+part, size, bold); cw <= maxW {
						cur += part
						continue
					}
					flush()
				}
				if pw, _ := measure(part, size, bold); pw <= maxW {
					cur = part
				} else {
					appendOversized(part)
				}
			}
			continue
		}
		// Only break inside a single word when that word alone exceeds maxW.
		appendOversized(tok)
	}
	flush()
	return out
}

// wrapClassText performs word-aware, CJK-kinsoku line wrapping with mild line
// balancing so centered diagram labels avoid mid-word breaks and 1-char orphans.
func wrapClassText(text string, size float32, bold bool, maxW float32, measure MeasureFunc) (string, float32, float32) {
	if w, h := measure(text, size, bold); w <= maxW || maxW <= 0 {
		return text, w, h
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if pw, _ := measure(para, size, bold); pw <= maxW {
			out = append(out, para)
			continue
		}
		tokens := clsTokenizeWrap(para)
		best := clsWrapTokens(tokens, size, bold, maxW, measure)
		if len(best) >= 2 {
			targetLines := len(best)
			bestW, _ := measure(strings.Join(best, "\n"), size, bold)
			// Never let line-balancing shrink below any indivisible token that already
			// fits within maxW, or it would chop an intact word in half to save a few px.
			minTokW := float32(0)
			for _, tok := range tokens {
				if tok == " " {
					continue
				}
				if tw, _ := measure(tok, size, bold); tw <= maxW && tw > minTokW {
					minTokW = tw
				}
			}
			lo, hi := max(maxW/float32(targetLines), minTokW), min(maxW, bestW)
			for range 5 {
				if lo >= hi {
					break
				}
				mid := (lo + hi) / 2
				cand := clsWrapTokens(tokens, size, bold, mid, measure)
				if len(cand) <= targetLines {
					cw, _ := measure(strings.Join(cand, "\n"), size, bold)
					if cw < bestW {
						best = cand
						bestW = cw
					}
					hi = mid
				} else {
					lo = mid
				}
			}
		}
		out = append(out, best...)
	}
	joined := strings.Join(out, "\n")
	w, h := measure(joined, size, bold)
	return joined, w, h
}
