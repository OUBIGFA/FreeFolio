package mermaid

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type sankeyLink struct {
	src, dst int
	val      float64
}

type sankeyNode struct {
	name    string
	inSum   float64
	outSum  float64
	val     float64
	col     int
	order   int
	tone    uint8
	x, y    float32
	h       float32
	slotTop float32
	slotH   float32
	nameW   float32
	nameH   float32
	valStr  string
	valW    float32
	valH    float32
	labelW  float32
	labelH  float32
}

const (
	sankeyPadX       float32 = 22
	sankeyPadY       float32 = 22
	sankeyBarW       float32 = 12
	sankeyBarRadius  float32 = 3
	sankeyNodeGap    float32 = 16
	sankeyDenseGap   float32 = 12
	sankeyMinNodeH   float32 = 10
	sankeyNameSize   float32 = 12
	sankeyValSize    float32 = 11.5
	sankeyTitleSize  float32 = 15
	sankeyRibbonA    float32 = 0.28
	sankeyLabelPad   float32 = 8
	sankeyLabelGapY  float32 = 2
	sankeyMinSpan    float32 = 150
	sankeyMinTotalW  float32 = 480
	sankeyTargetMinH float32 = 220
	sankeyTargetMaxH float32 = 420
)

func layoutSankey(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("sankey diagram has no flows")
	}
	nodeIdx := make(map[string]int)
	var nodes []*sankeyNode
	var links []sankeyLink
	intern := func(name string) int {
		if id, ok := nodeIdx[name]; ok {
			return id
		}
		id := len(nodes)
		nodeIdx[name] = id
		nodes = append(nodes, &sankeyNode{name: name, order: id})
		return id
	}

	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		fields, err := parseSankeyCSVLine(raw)
		if err != nil {
			return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
		}
		// Blank CSV separator lines (e.g. ",,") are valid visual group breaks in Mermaid Sankey.
		allEmpty := true
		for _, f := range fields {
			if strings.TrimSpace(f) != "" {
				allEmpty = false
				break
			}
		}
		if allEmpty {
			continue
		}
		if len(fields) != 3 {
			return Diagram{}, fmt.Errorf("line %d: expected source,target,value (got %d fields)", lineNo, len(fields))
		}
		srcName := strings.TrimSpace(fields[0])
		dstName := strings.TrimSpace(fields[1])
		valStr := strings.TrimSpace(fields[2])
		if srcName == "" || dstName == "" {
			return Diagram{}, fmt.Errorf("line %d: source and target must not be empty", lineNo)
		}
		if srcName == dstName {
			return Diagram{}, fmt.Errorf("line %d: self-loop on %q is not supported", lineNo, srcName)
		}
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			return Diagram{}, fmt.Errorf("line %d: invalid flow value %q", lineNo, valStr)
		}
		s := intern(srcName)
		d := intern(dstName)
		nodes[s].outSum += val
		nodes[d].inSum += val
		links = append(links, sankeyLink{src: s, dst: d, val: val})
	}
	if len(links) == 0 {
		return Diagram{}, errors.New("sankey diagram has no flows")
	}

	// Compute node totals and measure labels.
	for i, n := range nodes {
		n.val = max(n.inSum, n.outSum)
		n.valStr = formatChartNum(n.val)
		n.tone = chartToneAt(i)
		n.nameW, n.nameH = measure(n.name, sankeyNameSize, true)
		n.valW, n.valH = measure(n.valStr, sankeyValSize, false)
		n.labelW = max(n.nameW, n.valW)
		n.labelH = n.nameH + sankeyLabelGapY + n.valH
	}

	// Assign columns via longest-path layering, rejecting cyclic flows explicitly.
	maxCol, err := assignSankeyColumns(nodes, links)
	if err != nil {
		return Diagram{}, err
	}
	cols := make([][]*sankeyNode, maxCol+1)
	for _, n := range nodes {
		cols[n.col] = append(cols[n.col], n)
	}
	orderSankeyColumns(nodes, links, cols)

	// Place outer-column labels outside the bars on clean paper (eliminating
	// ribbon occlusion), and place intermediate-column labels to the right of
	// their bar with a subtle paper pill.
	colCount := len(cols)
	colMaxLabelW := make([]float32, colCount)
	for ci, col := range cols {
		var maxW float32
		for _, n := range col {
			maxW = max(maxW, n.labelW)
		}
		colMaxLabelW[ci] = maxW
	}

	leftMargin := sankeyPadX + colMaxLabelW[0] + sankeyLabelPad
	rightMargin := sankeyPadX + colMaxLabelW[colCount-1] + sankeyLabelPad

	colX := make([]float32, colCount)
	colX[0] = leftMargin
	for ci := 0; ci < colCount-1; ci++ {
		span := sankeyMinSpan
		if ci == 0 && colCount == 2 {
			span = 220
		}
		if ci > 0 {
			// Room for intermediate column's right-side label plus clear ribbon tail.
			span = max(span, colMaxLabelW[ci]+sankeyLabelPad+48)
		}
		colX[ci+1] = colX[ci] + sankeyBarW + span
	}
	totalW := colX[colCount-1] + sankeyBarW + rightMargin
	if totalW < sankeyMinTotalW && colCount >= 2 {
		extra := sankeyMinTotalW - totalW
		perSpan := extra / float32(colCount-1)
		for ci := 1; ci < colCount; ci++ {
			colX[ci] += perSpan * float32(ci)
		}
		totalW = sankeyMinTotalW
	}

	// Title above diagram if specified via frontmatter.
	topY := sankeyPadY
	var titleW, titleH float32
	title := strings.TrimSpace(fmTitle)
	if title != "" {
		titleW, titleH = measure(title, sankeyTitleSize, true)
		if titleW+2*sankeyPadX > totalW {
			extra := titleW + 2*sankeyPadX - totalW
			if colCount >= 2 {
				perSpan := extra / float32(colCount-1)
				for ci := 1; ci < colCount; ci++ {
					colX[ci] += perSpan * float32(ci)
				}
			}
			totalW = titleW + 2*sankeyPadX
		}
		topY += titleH + 16
	}

	// Vertical scale & label-aware slot heights: every node reserves at least
	// max(barH, labelH+6) so labels always align 1:1 with their own colored bar.
	maxNodesInCol := 0
	for _, col := range cols {
		maxNodesInCol = max(maxNodesInCol, len(col))
	}
	nodeGap := sankeyNodeGap
	if maxNodesInCol > 6 {
		nodeGap = sankeyDenseGap
	}
	plotH := clamp32(float32(maxNodesInCol)*56+40, sankeyTargetMinH, sankeyTargetMaxH)
	scale := math.MaxFloat64
	for _, col := range cols {
		var sumV float64
		for _, n := range col {
			sumV += n.val
		}
		gaps := float32(max(0, len(col)-1)) * nodeGap
		avail := float64(max(40, plotH-gaps))
		if sumV > 0 {
			scale = min(scale, avail/sumV)
		}
	}
	if scale == math.MaxFloat64 || scale <= 0 {
		scale = 1
	}

	actualPlotH := plotH
	for _, col := range cols {
		var hSum float32
		for _, n := range col {
			barH := max(sankeyMinNodeH, float32(n.val*scale))
			slotH := max(barH, n.labelH+6)
			n.h = barH
			n.slotH = slotH
			hSum += slotH
		}
		hSum += float32(max(0, len(col)-1)) * nodeGap
		actualPlotH = max(actualPlotH, hSum)
	}

	for ci, col := range cols {
		var totalColH float32
		for _, n := range col {
			totalColH += n.slotH
		}
		totalColH += float32(max(0, len(col)-1)) * nodeGap
		slotY := topY + (actualPlotH-totalColH)/2
		for _, n := range col {
			n.x = colX[ci]
			n.slotTop = slotY
			n.y = slotY + (n.slotH-n.h)/2
			slotY += n.slotH + nodeGap
		}
	}

	// Gently relax intermediate columns toward the weighted midpoint of their neighbors.
	relaxSankeyIntermediateY(nodes, links, cols, topY, topY+actualPlotH, nodeGap)

	// Sort outgoing and incoming link attachments per node by partner Y to avoid twisting.
	outLinks := make([][]int, len(nodes))
	inLinks := make([][]int, len(nodes))
	for li, l := range links {
		outLinks[l.src] = append(outLinks[l.src], li)
		inLinks[l.dst] = append(inLinks[l.dst], li)
	}
	for u := range nodes {
		slices.SortStableFunc(outLinks[u], func(a, b int) int {
			da, db := nodes[links[a].dst], nodes[links[b].dst]
			if da.y != db.y {
				if da.y < db.y {
					return -1
				}
				return 1
			}
			return da.col - db.col
		})
		slices.SortStableFunc(inLinks[u], func(a, b int) int {
			sa, sb := nodes[links[a].src], nodes[links[b].src]
			if sa.y != sb.y {
				if sa.y < sb.y {
					return -1
				}
				return 1
			}
			return sa.col - sb.col
		})
	}

	linkY0 := make([]float32, len(links))
	linkY1 := make([]float32, len(links))
	linkH0 := make([]float32, len(links))
	linkH1 := make([]float32, len(links))
	for u, n := range nodes {
		outScale := float64(n.h) / max(n.outSum, 1e-9)
		if n.outSum < n.val {
			outScale = scale
		}
		cur := n.y
		for _, li := range outLinks[u] {
			th := max(1.5, float32(links[li].val*outScale))
			linkY0[li] = cur
			linkH0[li] = th
			cur += th
		}
		inScale := float64(n.h) / max(n.inSum, 1e-9)
		if n.inSum < n.val {
			inScale = scale
		}
		cur = n.y
		for _, li := range inLinks[u] {
			th := max(1.5, float32(links[li].val*inScale))
			linkY1[li] = cur
			linkH1[li] = th
			cur += th
		}
	}

	// Build Diagram with Shapes (for hover hit-test), Paths (for hover neighbour lookup), Ops, and Labels.
	d := Diagram{
		Kind:   "sankey",
		W:      totalW,
		H:      topY + actualPlotH + sankeyPadY,
		Shapes: make([]ShapeOp, len(nodes)),
		Paths:  make([]PathOp, len(links)),
	}
	for i, n := range nodes {
		d.Shapes[i] = ShapeOp{
			Kind:   ShapeRound,
			Role:   RoleNode,
			X:      n.x,
			Y:      n.y,
			W:      sankeyBarW,
			H:      n.h,
			Radius: sankeyBarRadius,
		}
	}

	// 1. Flow ribbons (drawn behind node bars).
	for li, l := range links {
		sn, tn := nodes[l.src], nodes[l.dst]
		x0 := sn.x + sankeyBarW
		x1 := tn.x
		y0Top, y0Bot := linkY0[li], linkY0[li]+linkH0[li]
		y1Top, y1Bot := linkY1[li], linkY1[li]+linkH1[li]
		mx := (x0 + x1) / 2
		d.Paths[li] = PathOp{
			Points: [][2]float32{{x0, (y0Top + y0Bot) / 2}, {x1, (y1Top + y1Bot) / 2}},
			Role:   RoleEdge,
			From:   l.src + 1,
			To:     l.dst + 1,
		}
		verbs := []PathVerb{
			{Op: 'M', P: [3][2]float32{{x0, y0Top}}},
			{Op: 'C', P: [3][2]float32{{mx, y0Top}, {mx, y1Top}, {x1, y1Top}}},
			{Op: 'L', P: [3][2]float32{{x1, y1Bot}}},
			{Op: 'C', P: [3][2]float32{{mx, y1Bot}, {mx, y0Bot}, {x0, y0Bot}}},
			{Op: 'Z'},
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs: verbs,
			Fill:  Ink{Kind: InkToneSolid, Tone: sn.tone},
			Alpha: sankeyRibbonA,
			Path:  li + 1,
		})
	}

	// 2. Node bars.
	for i, n := range nodes {
		d.Ops = append(d.Ops, DrawOp{
			X:      n.x,
			Y:      n.y,
			W:      sankeyBarW,
			H:      n.h,
			Radius: sankeyBarRadius,
			Fill:   Ink{Kind: InkToneSolid, Tone: n.tone},
			Stroke: Ink{Kind: InkToneText, Tone: n.tone},
			Width:  0.8,
			Shape:  i + 1,
		})
	}

	// 3. Title & strictly bar-aligned node labels.
	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     sankeyPadX,
			Y:     sankeyPadY,
			W:     totalW - 2*sankeyPadX,
			H:     titleH,
			Size:  sankeyTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	for ci, col := range cols {
		for _, n := range col {
			idx := nodeIdx[n.name]
			ly := n.y + (n.h-n.labelH)/2

			var lx float32
			align := -1
			needsPill := false
			switch {
			case ci == 0:
				// Leftmost column: clean paper to the left of the bar.
				lx = n.x - sankeyLabelPad - n.labelW
				align = 1
			case ci == colCount-1:
				// Rightmost column: clean paper to the right of the bar.
				lx = n.x + sankeyBarW + sankeyLabelPad
				align = -1
			default:
				// Intermediate column: over outgoing ribbons, use a compact paper pill.
				lx = n.x + sankeyBarW + sankeyLabelPad
				align = -1
				needsPill = true
			}
			if needsPill {
				d.Ops = append(d.Ops, DrawOp{
					X:      lx - 5,
					Y:      ly - 3,
					W:      n.labelW + 10,
					H:      n.labelH + 6,
					Radius: 5,
					Fill:   Ink{Kind: InkPaper},
					Alpha:  0.88,
					Shape:  idx + 1,
				})
			}
			d.Labels = append(d.Labels,
				LabelOp{
					Text:  n.name,
					X:     lx,
					Y:     ly,
					W:     n.labelW,
					H:     n.nameH,
					Size:  sankeyNameSize,
					Bold:  true,
					Align: align,
					Ink:   Ink{Kind: InkText},
					Shape: idx + 1,
				},
				LabelOp{
					Text:  n.valStr,
					X:     lx,
					Y:     ly + n.nameH + sankeyLabelGapY,
					W:     n.labelW,
					H:     n.valH,
					Size:  sankeyValSize,
					Bold:  false,
					Align: align,
					Ink:   Ink{Kind: InkMuted},
					Shape: idx + 1,
				},
			)
		}
	}
	return d, nil
}

// parseSankeyCSVLine parses a single RFC-4180 CSV line (supporting quoted
// fields with embedded commas and "" escaped quotes).
func parseSankeyCSVLine(line string) ([]string, error) {
	var fields []string
	var cur strings.Builder
	inQuote := false
	fieldStart := true
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '"' {
				if i+1 < len(line) && line[i+1] == '"' {
					cur.WriteByte('"')
					i++
				} else {
					inQuote = false
				}
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if c == '"' && fieldStart && strings.TrimSpace(cur.String()) == "" {
			cur.Reset()
			inQuote = true
			fieldStart = false
			continue
		}
		if c == ',' {
			fields = append(fields, cur.String())
			cur.Reset()
			fieldStart = true
			continue
		}
		cur.WriteByte(c)
		if c != ' ' && c != '\t' {
			fieldStart = false
		}
	}
	if inQuote {
		return nil, errors.New("unterminated quoted field")
	}
	fields = append(fields, cur.String())
	return fields, nil
}

func assignSankeyColumns(nodes []*sankeyNode, links []sankeyLink) (int, error) {
	n := len(nodes)
	adj := make([][]int, n)
	inDeg := make([]int, n)
	outDeg := make([]int, n)
	for _, l := range links {
		adj[l.src] = append(adj[l.src], l.dst)
		inDeg[l.dst]++
		outDeg[l.src]++
	}
	remIn := slices.Clone(inDeg)
	var queue []int
	for i := range n {
		if remIn[i] == 0 {
			queue = append(queue, i)
		}
	}
	visitedCount := 0
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		visitedCount++
		for _, v := range adj[u] {
			if nodes[v].col < nodes[u].col+1 {
				nodes[v].col = nodes[u].col + 1
			}
			remIn[v]--
			if remIn[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if visitedCount < n {
		return 0, errors.New("cyclic flow is not supported in sankey diagram")
	}

	maxCol := 0
	for _, nd := range nodes {
		maxCol = max(maxCol, nd.col)
	}
	// Right-align leaf sinks (justify alignment, matching d3-sankey default).
	for i, nd := range nodes {
		if outDeg[i] == 0 && inDeg[i] > 0 {
			nd.col = maxCol
		}
	}
	return maxCol, nil
}

func orderSankeyColumns(nodes []*sankeyNode, links []sankeyLink, cols [][]*sankeyNode) {
	if len(cols) <= 1 {
		return
	}
	rank := make([]float64, len(nodes))
	refreshRanks := func() {
		for _, col := range cols {
			for i, n := range col {
				rank[n.order] = float64(i)
			}
		}
	}
	refreshRanks()

	inByNode := make([][]sankeyLink, len(nodes))
	outByNode := make([][]sankeyLink, len(nodes))
	for _, l := range links {
		outByNode[l.src] = append(outByNode[l.src], l)
		inByNode[l.dst] = append(inByNode[l.dst], l)
	}

	sortColBy := func(col []*sankeyNode, score func(*sankeyNode) (float64, bool)) {
		scores := make(map[*sankeyNode]float64, len(col))
		for i, n := range col {
			if sc, ok := score(n); ok {
				scores[n] = sc
			} else {
				scores[n] = float64(i)
			}
		}
		slices.SortStableFunc(col, func(a, b *sankeyNode) int {
			sa, sb := scores[a], scores[b]
			if math.Abs(sa-sb) < 1e-6 {
				return a.order - b.order
			}
			if sa < sb {
				return -1
			}
			return 1
		})
	}

	for range 4 {
		// Forward sweep: order column c by weighted average incoming rank.
		for c := 1; c < len(cols); c++ {
			sortColBy(cols[c], func(n *sankeyNode) (float64, bool) {
				var sumW, sumV float64
				for _, l := range inByNode[n.order] {
					sumW += rank[l.src] * l.val
					sumV += l.val
				}
				if sumV == 0 {
					return 0, false
				}
				return sumW / sumV, true
			})
			refreshRanks()
		}
		// Backward sweep: order column c by weighted average outgoing rank.
		for c := len(cols) - 2; c >= 0; c-- {
			sortColBy(cols[c], func(n *sankeyNode) (float64, bool) {
				var sumW, sumV float64
				for _, l := range outByNode[n.order] {
					sumW += rank[l.dst] * l.val
					sumV += l.val
				}
				if sumV == 0 {
					return 0, false
				}
				return sumW / sumV, true
			})
			refreshRanks()
		}
	}
}

func relaxSankeyIntermediateY(nodes []*sankeyNode, links []sankeyLink, cols [][]*sankeyNode, minY, maxY, nodeGap float32) {
	if len(cols) <= 2 {
		return
	}
	inByNode := make([][]sankeyLink, len(nodes))
	outByNode := make([][]sankeyLink, len(nodes))
	for _, l := range links {
		outByNode[l.src] = append(outByNode[l.src], l)
		inByNode[l.dst] = append(inByNode[l.dst], l)
	}
	for c := 1; c < len(cols)-1; c++ {
		col := cols[c]
		for _, n := range col {
			var sumY, sumW float64
			for _, l := range inByNode[n.order] {
				src := nodes[l.src]
				sumY += float64(src.y+src.h/2) * l.val
				sumW += l.val
			}
			for _, l := range outByNode[n.order] {
				dst := nodes[l.dst]
				sumY += float64(dst.y+dst.h/2) * l.val
				sumW += l.val
			}
			if sumW > 0 {
				targetCenter := float32(sumY / sumW)
				n.slotTop = clamp32(targetCenter-n.slotH/2, minY, max(minY, maxY-n.slotH))
			}
		}
		// Resolve any slot overlaps top-to-bottom, then bottom-to-top within [minY, maxY].
		for i := 1; i < len(col); i++ {
			if minTop := col[i-1].slotTop + col[i-1].slotH + nodeGap; col[i].slotTop < minTop {
				col[i].slotTop = minTop
			}
		}
		if last := col[len(col)-1]; last.slotTop+last.slotH > maxY {
			last.slotTop = max(minY, maxY-last.slotH)
			for i := len(col) - 2; i >= 0; i-- {
				if maxTop := col[i+1].slotTop - nodeGap - col[i].slotH; col[i].slotTop > maxTop {
					col[i].slotTop = max(minY, maxTop)
				}
			}
		}
		for _, n := range col {
			n.y = n.slotTop + (n.slotH-n.h)/2
		}
	}
}

func clamp32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
