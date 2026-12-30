package mermaid

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

type flowDir uint8

const (
	dirTD flowDir = iota
	dirBT
	dirLR
	dirRL
)

type flowNode struct {
	id       string
	label    string
	shape    ShapeKind
	subgraph int // -1 if top-level
	rank     int
	w, h     float32 // drawn size
	flowNodeText
	table *erTable // the contents of an entity, for ShapeEntity
}

type flowEndpoint struct {
	isSubgraph bool
	index      int // index into nodes or subgraphs
}

func sameFlowEndpoint(a, b flowEndpoint) bool {
	return a.isSubgraph == b.isSubgraph && a.index == b.index
}

type flowEdge struct {
	from     flowEndpoint
	to       flowEndpoint
	label    string
	style    EdgeKind
	startM   MarkerKind
	endM     MarkerKind
	reversed bool
	labelW   float32
	labelH   float32
}

type flowSubgraph struct {
	id     string
	title  string
	parent int
	titleW float32
	titleH float32
	// Ranks its nodes occupy; maxRank is -1 for a subgraph without nodes.
	minRank, maxRank int
	flowBox
}

// flowLayoutItem is one entry of a rank: a node, or a lane that keeps a gap
// open for edges passing the rank.
type flowLayoutItem struct {
	node     *flowNode
	subgraph int
	rank     int
	order    int
	flowBox
	leftHalf  float32
	rightHalf float32
	crossPos  float32
}

func layoutFlowchart(lines []string, measure MeasureFunc) (Diagram, error) {
	fields := strings.Fields(lines[0])
	dir := dirTD
	if len(fields) >= 2 {
		switch strings.ToUpper(fields[1]) {
		case "LR":
			dir = dirLR
		case "RL":
			dir = dirRL
		case "BT":
			dir = dirBT
		case "TD", "TB":
			dir = dirTD
		}
	}

	var (
		nodes     []*flowNode
		nodeMap   = map[string]int{}
		edges     []flowEdge
		subgraphs []*flowSubgraph
		sgMap     = map[string]int{}
		sgStack   []int
	)

	// Pre-register subgraph IDs so edges referencing subgraphs resolve
	// consistently regardless of statement order.
	for _, raw := range lines[1:] {
		low := strings.ToLower(raw)
		switch {
		case strings.HasPrefix(low, "subgraph ") || low == "subgraph":
			id, title := parseSubgraphHeader(strings.TrimSpace(raw[len("subgraph"):]), len(subgraphs))
			parent := -1
			if len(sgStack) > 0 {
				parent = sgStack[len(sgStack)-1]
			}
			sgIdx := len(subgraphs)
			subgraphs = append(subgraphs, &flowSubgraph{id: id, title: title, parent: parent})
			if _, exists := sgMap[id]; !exists {
				sgMap[id] = sgIdx
			}
			sgStack = append(sgStack, sgIdx)
		case low == "end":
			if len(sgStack) > 0 {
				sgStack = sgStack[:len(sgStack)-1]
			}
		}
	}
	sgStack = sgStack[:0]
	sgCursor := 0

	ensureNode := func(id, label string, shape ShapeKind, explicit bool) int {
		if idx, ok := nodeMap[id]; ok {
			n := nodes[idx]
			if explicit {
				n.label = label
				n.shape = shape
			}
			if n.subgraph < 0 && len(sgStack) > 0 {
				sg := sgStack[len(sgStack)-1]
				n.subgraph = sg
			}
			return idx
		}
		sg := -1
		if len(sgStack) > 0 {
			sg = sgStack[len(sgStack)-1]
		}
		if label == "" {
			label = id
		}
		idx := len(nodes)
		nodes = append(nodes, &flowNode{
			id:       id,
			label:    label,
			shape:    shape,
			subgraph: sg,
		})
		nodeMap[id] = idx
		return idx
	}

	for _, raw := range lines[1:] {
		low := strings.ToLower(raw)
		switch {
		case strings.HasPrefix(low, "subgraph ") || low == "subgraph":
			sgStack = append(sgStack, sgCursor)
			sgCursor++
			continue
		case low == "end":
			if len(sgStack) > 0 {
				sgStack = sgStack[:len(sgStack)-1]
			}
			continue
		case strings.HasPrefix(low, "direction ") ||
			strings.HasPrefix(low, "classdef ") ||
			strings.HasPrefix(low, "class ") ||
			strings.HasPrefix(low, "style ") ||
			strings.HasPrefix(low, "linkstyle ") ||
			strings.HasPrefix(low, "click "):
			continue
		}

		// Parse chained nodes & edges on this line (e.g. "A[Start] --> B & C").
		segs, ops := splitFlowChain(raw)
		if len(segs) == 0 {
			continue
		}
		var prevGroup []flowEndpoint
		for si, seg := range segs {
			parts := splitAmpersand(seg)
			var curGroup []flowEndpoint
			for _, part := range parts {
				id, label, shape, explicit, ok := parseFlowNodeExpr(part)
				if !ok {
					continue
				}
				if !explicit {
					if sgIdx, isSG := sgMap[id]; isSG {
						curGroup = append(curGroup, flowEndpoint{isSubgraph: true, index: sgIdx})
						continue
					}
				}
				curGroup = append(curGroup, flowEndpoint{index: ensureNode(id, label, shape, explicit)})
			}
			if si > 0 && si-1 < len(ops) {
				op := ops[si-1]
				for _, u := range prevGroup {
					for _, v := range curGroup {
						edges = append(edges, flowEdge{
							from:   u,
							to:     v,
							label:  op.label,
							style:  op.style,
							startM: op.startM,
							endM:   op.endM,
						})
					}
				}
			}
			prevGroup = curGroup
		}
	}

	if len(nodes) == 0 {
		return Diagram{}, fmt.Errorf("flowchart has no nodes")
	}
	return newFlowLayout(dir, nodes, mergeReciprocalFlowEdges(edges), subgraphs, measure).layout(), nil
}

// mergeReciprocalFlowEdges turns a plain A --> B and B --> A into one line with
// an arrowhead at both ends. Labelled or differently styled pairs mean two
// separate things and keep their own lines.
func mergeReciprocalFlowEdges(edges []flowEdge) []flowEdge {
	plain := func(e flowEdge) bool {
		return e.label == "" && e.startM == MarkerNone && e.endM == MarkerArrow && !sameFlowEndpoint(e.from, e.to)
	}
	out := edges[:0:0]
	for _, e := range edges {
		merged := false
		if plain(e) {
			for i := range out {
				o := &out[i]
				if plain(*o) && o.style == e.style && sameFlowEndpoint(o.from, e.to) && sameFlowEndpoint(o.to, e.from) {
					o.startM = MarkerArrow
					merged = true
					break
				}
			}
		}
		if !merged {
			out = append(out, e)
		}
	}
	return out
}

type flowDagStep struct {
	to     int
	weight int
}

func canReachFlowDAG(start, target int, adj [][]flowDagStep, seen []int, gen int) bool {
	if start == target {
		return true
	}
	seen[start] = gen
	stack := []int{start}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, st := range adj[u] {
			if st.to == target {
				return true
			}
			if seen[st.to] != gen {
				seen[st.to] = gen
				stack = append(stack, st.to)
			}
		}
	}
	return false
}

func flowEndpointsOverlap(a, b flowEndpoint, nodes []*flowNode, subgraphs []*flowSubgraph) bool {
	if sameFlowEndpoint(a, b) {
		return true
	}
	if a.isSubgraph {
		if b.isSubgraph {
			return nodeInSubgraph(b.index, a.index, subgraphs) || nodeInSubgraph(a.index, b.index, subgraphs)
		}
		return nodeInSubgraph(nodes[b.index].subgraph, a.index, subgraphs)
	}
	if b.isSubgraph {
		return nodeInSubgraph(nodes[a.index].subgraph, b.index, subgraphs)
	}
	return false
}

func nodeInSubgraph(nodeSG, targetSG int, subgraphs []*flowSubgraph) bool {
	for si := nodeSG; si >= 0; si = subgraphs[si].parent {
		if si == targetSG {
			return true
		}
	}
	return false
}

func sortFlowRankByBarycenter(row []int, neighbors [][]int, items []*flowLayoutItem) {
	if len(row) <= 1 {
		return
	}
	bary := make(map[int]float64, len(row))
	for _, ii := range row {
		ns := neighbors[ii]
		if len(ns) == 0 {
			bary[ii] = float64(items[ii].order)
			continue
		}
		sum := 0.0
		for _, nb := range ns {
			sum += float64(items[nb].order)
		}
		bary[ii] = sum / float64(len(ns))
	}
	slices.SortStableFunc(row, func(a, b int) int {
		if bary[a] < bary[b] {
			return -1
		}
		if bary[a] > bary[b] {
			return 1
		}
		return items[a].order - items[b].order
	})
	for ord, ii := range row {
		items[ii].order = ord
	}
}

func polylineMidpoint(pts [][2]float32) (float32, float32) {
	if len(pts) == 0 {
		return 0, 0
	}
	if len(pts) == 1 {
		return pts[0][0], pts[0][1]
	}
	total := 0.0
	segs := make([]float64, len(pts)-1)
	for i := 0; i < len(pts)-1; i++ {
		dx := float64(pts[i+1][0] - pts[i][0])
		dy := float64(pts[i+1][1] - pts[i][1])
		d := math.Hypot(dx, dy)
		segs[i] = d
		total += d
	}
	target := total * 0.5
	acc := 0.0
	for i, d := range segs {
		if acc+d >= target && d > 0 {
			t := float32((target - acc) / d)
			return pts[i][0] + (pts[i+1][0]-pts[i][0])*t, pts[i][1] + (pts[i+1][1]-pts[i][1])*t
		}
		acc += d
	}
	last := pts[len(pts)-1]
	return last[0], last[1]
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func parseSubgraphHeader(rest string, idx int) (id, title string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return fmt.Sprintf("sg_%d", idx), fmt.Sprintf("Group %d", idx+1)
	}
	if br := strings.IndexByte(rest, '['); br >= 0 && strings.HasSuffix(rest, "]") {
		id = strings.TrimSpace(rest[:br])
		title = normalizeLabel(rest[br+1 : len(rest)-1])
		if id == "" {
			id = fmt.Sprintf("sg_%d", idx)
		}
		return id, title
	}
	if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
		first := rest[:sp]
		second := strings.TrimSpace(rest[sp+1:])
		if strings.HasPrefix(second, "\"") || strings.Contains(rest, "[") {
			return first, normalizeLabel(second)
		}
	}
	return rest, normalizeLabel(rest)
}

type flowLinkOp struct {
	style  EdgeKind
	startM MarkerKind
	endM   MarkerKind
	label  string
}

func splitFlowChain(line string) ([]string, []flowLinkOp) {
	var segs []string
	var ops []flowLinkOp
	start := 0
	inQuote := byte(0)
	depth := 0
	n := len(line)
	for i := 0; i < n; {
		c := line[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < n {
				i += 2
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			i++
			continue
		}
		if c == '$' {
			if end := mathSpanEndAt(line, i); end > i {
				i = end
				continue
			}
		}
		if c == '[' || c == '(' || c == '{' {
			depth++
			i++
			continue
		}
		if (c == ']' || c == ')' || c == '}') && depth > 0 {
			depth--
			i++
			continue
		}
		if depth == 0 {
			if op, opLen, ok := matchFlowEdge(line[i:]); ok {
				segs = append(segs, strings.TrimSpace(line[start:i]))
				ops = append(ops, op)
				i += opLen
				start = i
				continue
			}
		}
		i++
	}
	tail := strings.TrimSpace(line[start:])
	if tail != "" || len(segs) > 0 {
		segs = append(segs, tail)
	}
	return segs, ops
}

var flowEdgePrefixes = []struct {
	tok    string
	style  EdgeKind
	startM MarkerKind
	endM   MarkerKind
}{
	{"<-.->", EdgeDashed, MarkerArrow, MarkerArrow},
	{"<-->", EdgeSolid, MarkerArrow, MarkerArrow},
	{"<==>", EdgeThick, MarkerArrow, MarkerArrow},
	{"-.->", EdgeDashed, MarkerNone, MarkerArrow},
	{"-.-", EdgeDashed, MarkerNone, MarkerNone},
	{"o--o", EdgeSolid, MarkerCircle, MarkerCircle},
	{"x--x", EdgeSolid, MarkerCross, MarkerCross},
	{"==>", EdgeThick, MarkerNone, MarkerArrow},
	{"===", EdgeThick, MarkerNone, MarkerNone},
	{"-->", EdgeSolid, MarkerNone, MarkerArrow},
	{"---", EdgeSolid, MarkerNone, MarkerNone},
	{"--o", EdgeSolid, MarkerNone, MarkerCircle},
	{"--x", EdgeSolid, MarkerNone, MarkerCross},
}

func matchFlowEdge(s string) (flowLinkOp, int, bool) {
	// 1. Check standard arrow operators first (optionally followed by |label|)
	// so tokens like "--x", "---", "-->", "-.-" aren't misread as inline labels.
	for _, p := range flowEdgePrefixes {
		if strings.HasPrefix(s, p.tok) {
			op := flowLinkOp{style: p.style, startM: p.startM, endM: p.endM}
			consumed := len(p.tok)
			rest := strings.TrimLeft(s[consumed:], " \t")
			if strings.HasPrefix(rest, "|") {
				if end := findClosingPipe(rest[1:]); end >= 0 {
					op.label = normalizeLabel(rest[1 : 1+end])
					ws := len(s[consumed:]) - len(rest)
					consumed += ws + 1 + end + 1
				}
			}
			return op, consumed, true
		}
	}

	// 2. Check inline text links, both spaced ("-- label -->") and compact ("--label-->").
	for _, inline := range []struct {
		open   string
		style  EdgeKind
		closes []struct {
			tok  string
			endM MarkerKind
		}
	}{
		{
			open:  "-.",
			style: EdgeDashed,
			closes: []struct {
				tok  string
				endM MarkerKind
			}{
				{".->", MarkerArrow},
				{".-", MarkerNone},
			},
		},
		{
			open:  "==",
			style: EdgeThick,
			closes: []struct {
				tok  string
				endM MarkerKind
			}{
				{"==>", MarkerArrow},
				{"===", MarkerNone},
			},
		},
		{
			open:  "--",
			style: EdgeSolid,
			closes: []struct {
				tok  string
				endM MarkerKind
			}{
				{"-->", MarkerArrow},
				{"---", MarkerNone},
			},
		},
	} {
		if !strings.HasPrefix(s, inline.open) {
			continue
		}
		afterOpen := s[len(inline.open):]
		bestEnd := -1
		bestLen := 0
		bestEndM := MarkerNone
		for _, cl := range inline.closes {
			idx := strings.Index(afterOpen, cl.tok)
			if idx < 0 {
				continue
			}
			if bestEnd < 0 || idx < bestEnd || (idx == bestEnd && len(cl.tok) > bestLen) {
				bestEnd = idx
				bestLen = len(cl.tok)
				bestEndM = cl.endM
			}
		}
		if bestEnd >= 0 {
			label := normalizeLabel(afterOpen[:bestEnd])
			return flowLinkOp{
				style: inline.style,
				endM:  bestEndM,
				label: label,
			}, len(inline.open) + bestEnd + bestLen, true
		}
	}

	return flowLinkOp{}, 0, false
}

func findClosingPipe(s string) int {
	inQuote := byte(0)
	for i := 0; i < len(s); {
		c := s[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			i++
			continue
		}
		if c == '$' {
			if end := mathSpanEndAt(s, i); end > i {
				i = end
				continue
			}
		}
		if c == '|' {
			return i
		}
		i++
	}
	return -1
}

func splitAmpersand(seg string) []string {
	var out []string
	inQuote := byte(0)
	depth := 0
	start := 0
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(seg) {
				i++
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == '$' {
			if end := mathSpanEndAt(seg, i); end > i {
				i = end - 1
				continue
			}
		}
		switch c {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			if depth > 0 {
				depth--
			}
		case '&':
			if depth == 0 {
				if p := strings.TrimSpace(seg[start:i]); p != "" {
					out = append(out, p)
				}
				start = i + 1
			}
		}
	}
	if p := strings.TrimSpace(seg[start:]); p != "" {
		out = append(out, p)
	}
	return out
}

func parseFlowNodeExpr(expr string) (id, label string, shape ShapeKind, explicit, ok bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", "", ShapeRect, false, false
	}
	// Strip optional :::class annotation.
	if idx := strings.Index(expr, ":::"); idx >= 0 {
		expr = strings.TrimSpace(expr[:idx])
	}
	delims := strings.IndexAny(expr, "[({")
	if delims < 0 {
		return expr, expr, ShapeRound, false, isValidNodeID(expr)
	}
	id = strings.TrimSpace(expr[:delims])
	if !isValidNodeID(id) {
		return "", "", ShapeRect, false, false
	}
	rest := strings.TrimSpace(expr[delims:])
	for _, pat := range []struct {
		open, close string
		shape       ShapeKind
	}{
		{"(((", ")))", ShapeCircle},
		{"((", "))", ShapeCircle},
		{"([", "])", ShapeStadium},
		{"[[", "]]", ShapeSubroutine},
		{"[(", ")]", ShapeCylinder},
		{"{{", "}}", ShapeHexagon},
		{"[/", "/]", ShapeParallelogram},
		{"[\\", "\\]", ShapeParallelogram},
		{"[", "]", ShapeRect},
		{"(", ")", ShapeRound},
		{"{", "}", ShapeDiamond},
	} {
		if strings.HasPrefix(rest, pat.open) && strings.HasSuffix(rest, pat.close) && len(rest) >= len(pat.open)+len(pat.close) {
			inner := rest[len(pat.open) : len(rest)-len(pat.close)]
			return id, normalizeLabel(inner), pat.shape, true, true
		}
	}
	return id, id, ShapeRound, false, true
}

func isValidNodeID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r == ' ' || r == '\t' || r == '[' || r == ']' || r == '(' || r == ')' || r == '{' || r == '}' {
			return false
		}
	}
	return true
}
