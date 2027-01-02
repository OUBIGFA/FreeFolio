package mermaid

import (
	"math"
	"slices"
	"strings"
)

// Flowcharts are laid out in canonical coordinates: u runs across a rank and v
// runs along the flow. TD maps (u, v) straight to (x, y); LR swaps the axes,
// and BT and RL also mirror v. Only sizes, subgraph padding and the final
// drawing depend on the direction.
const (
	// flowTargetW is the page column a diagram should fit without shrinking,
	// because a scaled-down diagram is unreadable long before it is ugly.
	flowTargetW     float32 = 820
	flowOuterPad    float32 = 16
	flowGroupPad    float32 = 12
	flowGroupHeader float32 = 32
	flowTitleInset  float32 = 14
	// flowLane separates parallel edges.
	flowLane float32 = 14
)

// flowWrapWidths are the label widths tried in turn until the diagram fits.
var flowWrapWidths = []float32{340, 300, 264, 232, 208, 188, 168}

type flowLayout struct {
	horizontal bool // ranks advance along x
	mirrored   bool // ranks advance towards smaller coordinates
	nodes      []*flowNode
	edges      []flowEdge
	groups     []*flowSubgraph
	text       *flowTextMeasurer
	title      string // above the whole diagram
	// markers is how much further than an arrowhead the ends of the edges
	// reach. Edges run straight for that long before their first bend.
	markers float32

	items        []*flowLayoutItem // nodes first, then lanes
	ranks        [][]int
	preds, succs [][]int
	roomy        []bool // nodes with a whole rank to themselves

	rowTop, rowBot []float32
	before, after  []float32 // subgraph padding above and below each rank
	loopW          []float32 // room for self loops beside each node
	compact        bool      // stack the nodes of a subgraph, and pull boxes together
	tightRanks     bool      // reduce horizontal padding when no wrap fits the column

	// Extra room requested after routing: per rank channel, and between
	// neighbouring boxes.
	extraRank []float32
	extraPair map[[2]int]float32
}

func newFlowLayout(dir flowDir, nodes []*flowNode, edges []flowEdge, groups []*flowSubgraph, measure MeasureFunc) *flowLayout {
	return &flowLayout{
		horizontal: dir == dirLR || dir == dirRL,
		mirrored:   dir == dirBT || dir == dirRL,
		nodes:      nodes,
		edges:      edges,
		groups:     groups,
		text:       &flowTextMeasurer{measure: measure, sizes: map[flowTextKey][2]float32{}},
	}
}

func (l *flowLayout) layout() Diagram {
	for i := range l.edges {
		if e := &l.edges[i]; e.label != "" {
			w, h := l.text.size(e.label, flowEdgeLabelSize, false)
			e.labelW, e.labelH = w+4, h+2
		}
	}
	for _, g := range l.groups {
		g.titleW, g.titleH = l.text.size(g.title, flowGroupTitleSize, true)
	}
	l.assignRanks()
	l.orderRanks()

	bestWrap, bestW, bestCompact := flowWrapWidths[0], float32(math.MaxFloat32), false
	for _, wrap := range flowWrapWidths {
		for _, compact := range []bool{false, true} {
			// Without subgraphs the ranks are as narrow as they can be, and
			// along x it is their number that counts.
			if compact && (len(l.groups) == 0 || l.horizontal) {
				continue
			}
			l.compact = compact
			l.fit(wrap)
			w := l.width()
			if w <= flowTargetW {
				d := l.solve()
				if d.W <= flowTargetW {
					return d
				}
				w = d.W
			}
			// Narrow labels only pay off when they make the diagram narrower.
			if w < bestW*0.97 {
				bestWrap, bestW, bestCompact = wrap, w, compact
			}
		}
	}
	l.compact = bestCompact
	l.tightRanks = l.horizontal
	l.fit(bestWrap)
	return l.solve()
}

// fit wraps the labels and places the nodes without any extra room.
func (l *flowLayout) fit(wrap float32) {
	for i, n := range l.nodes {
		w := wrap
		if l.roomy[i] {
			w = flowWrapWidths[0]
		}
		l.text.fitNode(n, w)
		if l.tightRanks && n.shape != ShapeCircle {
			// Spend spare padding before shrinking the whole diagram. Keep at
			// least ten units on each side of the widest line.
			textW, _ := n.flowNodeText.size()
			n.w = max(56, textW+20, n.w-14)
		}
	}
	l.alignCards()
	l.extraRank = make([]float32, len(l.ranks))
	l.extraPair = map[[2]int]float32{}
	l.place()
}

// solve routes the edges, and widens the places where they do not fit. The
// first round finds most of those, so once they have room, fitting the page
// matters more than the lanes that are still narrow.
func (l *flowLayout) solve() Diagram {
	// A large diagram is laid out on every edit of its source too, so it gets
	// fewer rounds.
	rounds := 3
	if len(l.edges) > 60 {
		rounds = 1
	}
	var last Diagram
	lastBlocked := math.MaxInt
	for round := 0; ; round++ {
		r := newFlowRouter(l)
		r.routeAll()
		crowded := r.nudge()
		d, blocked := l.draw(r)
		if round > 1 && d.W > flowTargetW && last.W <= flowTargetW && len(blocked) >= lastBlocked {
			return last
		}
		if round == rounds || !l.widen(crowded, blocked) {
			return d
		}
		last, lastBlocked = d, len(blocked)
		l.place()
	}
}

// assignRanks removes cycles and assigns longest-path ranks over nodes and
// subgraph entry/exit barrier vertices (weight 0 inside subgraphs, weight 1 for
// edges).
func (l *flowLayout) assignRanks() {
	nodes, subgraphs := l.nodes, l.groups
	nCount, sgCount := len(nodes), len(subgraphs)
	vCount := nCount + 2*sgCount
	sgInVertex := func(si int) int { return nCount + si }
	sgOutVertex := func(si int) int { return nCount + sgCount + si }

	dagAdj := make([][]flowDagStep, vCount)
	sgHasChild := make([]bool, sgCount)
	for i, n := range nodes {
		if n.subgraph >= 0 {
			dagAdj[sgInVertex(n.subgraph)] = append(dagAdj[sgInVertex(n.subgraph)], flowDagStep{to: i})
			dagAdj[i] = append(dagAdj[i], flowDagStep{to: sgOutVertex(n.subgraph)})
			sgHasChild[n.subgraph] = true
		}
	}
	for si, sg := range subgraphs {
		if sg.parent >= 0 {
			dagAdj[sgInVertex(sg.parent)] = append(dagAdj[sgInVertex(sg.parent)], flowDagStep{to: sgInVertex(si)})
			dagAdj[sgOutVertex(si)] = append(dagAdj[sgOutVertex(si)], flowDagStep{to: sgOutVertex(sg.parent)})
			sgHasChild[sg.parent] = true
		}
	}
	for si := range subgraphs {
		if !sgHasChild[si] {
			dagAdj[sgInVertex(si)] = append(dagAdj[sgInVertex(si)], flowDagStep{to: sgOutVertex(si)})
		}
	}

	realOut := make([][]int, nCount)
	realInDeg := make([]int, nCount)
	reachSeen := make([]int, vCount)
	reachGen := 0
	for ei := range l.edges {
		e := &l.edges[ei]
		if flowEndpointsOverlap(e.from, e.to, nodes, subgraphs) {
			continue
		}
		uV := e.from.index
		if e.from.isSubgraph {
			uV = sgOutVertex(e.from.index)
		}
		vV := e.to.index
		if e.to.isSubgraph {
			vV = sgInVertex(e.to.index)
		}
		reachGen++
		if canReachFlowDAG(vV, uV, dagAdj, reachSeen, reachGen) {
			e.reversed = true
			continue
		}
		dagAdj[uV] = append(dagAdj[uV], flowDagStep{to: vV, weight: 1})
		if !e.from.isSubgraph {
			realOut[e.from.index] = append(realOut[e.from.index], vV)
		}
		if !e.to.isSubgraph {
			realInDeg[e.to.index]++
		}
	}

	vRank := make([]int, vCount)
	inDeg := make([]int, vCount)
	for u := range dagAdj {
		for _, st := range dagAdj[u] {
			inDeg[st.to]++
		}
	}
	var topo []int
	for v := 0; v < vCount; v++ {
		if inDeg[v] == 0 {
			topo = append(topo, v)
		}
	}
	for i := 0; i < len(topo); i++ {
		u := topo[i]
		for _, st := range dagAdj[u] {
			vRank[st.to] = max(vRank[st.to], vRank[u]+st.weight)
			inDeg[st.to]--
			if inDeg[st.to] == 0 {
				topo = append(topo, st.to)
			}
		}
	}
	// Pull nodes with more ways out than in down towards their successors.
	for ti := len(topo) - 1; ti >= 0; ti-- {
		u := topo[ti]
		if u >= nCount || len(realOut[u]) == 0 || len(realOut[u]) < realInDeg[u] {
			continue
		}
		minSucc := vRank[dagAdj[u][0].to] - dagAdj[u][0].weight
		for _, st := range dagAdj[u][1:] {
			minSucc = min(minSucc, vRank[st.to]-st.weight)
		}
		vRank[u] = max(vRank[u], minSucc)
	}

	maxRank := 0
	for i, n := range nodes {
		n.rank = vRank[i]
		maxRank = max(maxRank, n.rank)
	}
	l.ranks = make([][]int, maxRank+1)
	for _, g := range subgraphs {
		g.minRank, g.maxRank = maxRank+1, -1
	}
	for _, n := range nodes {
		for si := n.subgraph; si >= 0; si = subgraphs[si].parent {
			g := subgraphs[si]
			g.minRank = min(g.minRank, n.rank)
			g.maxRank = max(g.maxRank, n.rank)
		}
	}
}

func (l *flowLayout) endpointReady(ep flowEndpoint) bool {
	return !ep.isSubgraph || l.groups[ep.index].maxRank >= 0
}

// endpointGroup is the innermost subgraph containing the endpoint; a subgraph
// endpoint is contained in its parent.
func (l *flowLayout) endpointGroup(ep flowEndpoint) int {
	if ep.isSubgraph {
		return l.groups[ep.index].parent
	}
	return l.nodes[ep.index].subgraph
}

func (l *flowLayout) commonGroup(a, b int) int {
	for ; a >= 0; a = l.groups[a].parent {
		if nodeInSubgraph(b, a, l.groups) {
			return a
		}
	}
	return -1
}

func (l *flowLayout) endpointRanks(ep flowEndpoint) (lo, hi int) {
	if ep.isSubgraph {
		return l.groups[ep.index].minRank, l.groups[ep.index].maxRank
	}
	r := l.nodes[ep.index].rank
	return r, r
}

// flowBundle identifies edges that may merge into one line on the way to their
// common target. A labelled edge always keeps its own line, so its label
// cannot be mistaken for a neighbour's.
type flowBundle struct {
	to    flowEndpoint
	style EdgeKind
	endM  MarkerKind
	alone int // edge index + 1 for an edge that never merges
}

func (l *flowLayout) bundleOf(ei int) flowBundle {
	e := l.edges[ei]
	b := flowBundle{to: e.to, style: e.style, endM: e.endM}
	if e.label != "" || e.startM != MarkerNone {
		b.alone = ei + 1
	}
	return b
}

// orderRanks orders every rank to reduce crossings. Edges spanning several
// ranks get a lane in each rank between, shared by edges that will merge.
func (l *flowLayout) orderRanks() {
	l.items = make([]*flowLayoutItem, len(l.nodes))
	for i, n := range l.nodes {
		l.items[i] = &flowLayoutItem{node: n, subgraph: n.subgraph, rank: n.rank, flowBox: flowBox{id: i}}
	}
	rankItems := func(ep flowEndpoint, rank int) []int {
		if !ep.isSubgraph {
			return []int{ep.index}
		}
		var out []int
		for i, n := range l.nodes {
			if n.rank == rank && nodeInSubgraph(n.subgraph, ep.index, l.groups) {
				out = append(out, i)
			}
		}
		return out
	}
	type laneKey struct {
		flowBundle
		group, rank int
	}
	lanes := map[laneKey]int{}
	var links [][2]int
	for ei, e := range l.edges {
		if e.reversed || flowEndpointsOverlap(e.from, e.to, l.nodes, l.groups) || !l.endpointReady(e.from) || !l.endpointReady(e.to) {
			continue
		}
		_, rU := l.endpointRanks(e.from)
		rV, _ := l.endpointRanks(e.to)
		if rV <= rU {
			continue
		}
		group := l.commonGroup(l.endpointGroup(e.from), l.endpointGroup(e.to))
		prev := rankItems(e.from, rU)
		for r := rU + 1; r < rV; r++ {
			key := laneKey{l.bundleOf(ei), group, r}
			lane, ok := lanes[key]
			if !ok {
				lane = len(l.items)
				lanes[key] = lane
				l.items = append(l.items, &flowLayoutItem{subgraph: group, rank: r, flowBox: flowBox{id: lane}})
			}
			for _, p := range prev {
				links = append(links, [2]int{p, lane})
			}
			prev = []int{lane}
		}
		for _, p := range prev {
			for _, v := range rankItems(e.to, rV) {
				links = append(links, [2]int{p, v})
			}
		}
	}
	for i, it := range l.items {
		it.order = len(l.ranks[it.rank])
		l.ranks[it.rank] = append(l.ranks[it.rank], i)
	}
	l.preds = make([][]int, len(l.items))
	l.succs = make([][]int, len(l.items))
	for _, link := range links {
		u, v := link[0], link[1]
		l.succs[u] = append(l.succs[u], v)
		l.preds[v] = append(l.preds[v], u)
	}

	// In a clustered graph, finish in edge direction so fan-out targets are
	// ordered with their siblings before the frames are packed.
	sweeps := 6
	if len(l.groups) != 0 {
		sweeps++
	}
	for sweep := range sweeps {
		if sweep%2 == 0 {
			for r := 1; r < len(l.ranks); r++ {
				sortFlowRankByBarycenter(l.ranks[r], l.preds, l.items)
			}
		} else {
			for r := len(l.ranks) - 2; r >= 0; r-- {
				sortFlowRankByBarycenter(l.ranks[r], l.succs, l.items)
			}
		}
	}
	l.findRoomyNodes()
}

// findRoomyNodes marks nodes that share no rank with another node, not even
// through their subgraph: those keep wide labels when the others must wrap.
func (l *flowLayout) findRoomyNodes() {
	l.roomy = make([]bool, len(l.nodes))
	if l.horizontal {
		return
	}
	perRank := make([]int, len(l.ranks))
	for _, n := range l.nodes {
		perRank[n.rank]++
	}
	for i, n := range l.nodes {
		lo, hi := n.rank, n.rank
		for si := n.subgraph; si >= 0; si = l.groups[si].parent {
			lo, hi = l.groups[si].minRank, l.groups[si].maxRank
		}
		l.roomy[i] = !slices.ContainsFunc(perRank[lo:hi+1], func(c int) bool { return c > 1 })
	}
}

// alignCards gives detailed cards that stand in one column of a subgraph the
// same width, so their edges line up.
func (l *flowLayout) alignCards() {
	type column struct{ group, rank int }
	widest := map[column]float32{}
	key := func(n *flowNode) column {
		if l.horizontal {
			return column{n.subgraph, n.rank}
		}
		return column{n.subgraph, 0}
	}
	for _, n := range l.nodes {
		if len(n.details) > 0 && n.subgraph >= 0 {
			widest[key(n)] = max(widest[key(n)], n.w)
		}
	}
	for _, n := range l.nodes {
		if len(n.details) > 0 && n.subgraph >= 0 {
			n.w = widest[key(n)]
		}
	}
}

// nodeSize returns a node's size across and along the flow.
func (l *flowLayout) nodeSize(n *flowNode) (across, along float32) {
	if l.horizontal {
		return n.h, n.w
	}
	return n.w, n.h
}

// groupPads returns the padding inside a subgraph's border on each canonical
// side. The side drawn at the top also holds the title.
func (l *flowLayout) groupPads() (u0, u1, v0, v1 float32) {
	u0, u1, v0, v1 = flowGroupPad, flowGroupPad, flowGroupPad, flowGroupPad
	switch {
	case l.horizontal:
		u0 = flowGroupHeader
	case l.mirrored:
		v1 = flowGroupHeader
	default:
		v0 = flowGroupHeader
	}
	return u0, u1, v0, v1
}

// place computes the position of every node, lane and subgraph.
func (l *flowLayout) place() {
	l.loopW = make([]float32, len(l.nodes))
	for _, e := range l.edges {
		if sameFlowEndpoint(e.from, e.to) && !e.from.isSubgraph {
			l.loopW[e.from.index] += l.loopRoom(e)
		}
	}
	l.placeRanks()

	for i, it := range l.items {
		it.shift = 0
		if it.node == nil {
			it.leftHalf, it.rightHalf = 1, 1
			continue
		}
		across, _ := l.nodeSize(it.node)
		it.leftHalf, it.rightHalf = across/2, across/2+l.loopW[i]
	}
	for _, row := range l.ranks {
		slices.SortStableFunc(row, func(a, b int) int { return l.items[a].order - l.items[b].order })
		cur := float32(0)
		for i, ii := range row {
			it := l.items[ii]
			if i > 0 {
				cur += l.itemGap(l.items[row[i-1]], it)
			}
			it.crossPos = cur + it.leftHalf
			cur += it.leftHalf + it.rightHalf
		}
		for _, ii := range row {
			l.items[ii].crossPos -= cur / 2
		}
	}
	// Finish clustered layouts from the leaves toward the roots. An entry
	// node then aligns with its branches inside the frame.
	passes := 5
	if len(l.groups) != 0 {
		passes++
	}
	for pass := range passes {
		if pass%2 == 0 {
			for r := 1; r < len(l.ranks); r++ {
				relaxFlowRankCross(l.ranks[r], l.preds, l.items, l.itemGap)
			}
		} else {
			for r := len(l.ranks) - 2; r >= 0; r-- {
				relaxFlowRankCross(l.ranks[r], l.succs, l.items, l.itemGap)
			}
		}
	}
	for _, it := range l.items {
		it.x, it.w = it.crossPos-it.leftHalf, it.leftHalf+it.rightHalf
		mid := (l.rowTop[it.rank] + l.rowBot[it.rank]) / 2
		it.h = l.rowBot[it.rank] - l.rowTop[it.rank]
		if it.node != nil {
			_, it.h = l.nodeSize(it.node)
		}
		it.y = mid - it.h/2
		// Tables beside each other share their upper edge.
		if it.node != nil && it.node.table != nil && !l.horizontal {
			it.y = l.rowTop[it.rank]
			if l.mirrored {
				it.y = l.rowBot[it.rank] - it.h
			}
		}
	}
	if len(l.groups) > 0 {
		l.packGroups()
	}
}

// placeRanks spaces the ranks along the flow. A channel between two ranks has
// to hold the subgraph borders that end or begin there, the bends of the edges
// crossing it, and their labels.
func (l *flowLayout) placeRanks() {
	n := len(l.ranks)
	thick := make([]float32, n)
	for _, nd := range l.nodes {
		_, along := l.nodeSize(nd)
		thick[nd.rank] = max(thick[nd.rank], along)
	}
	_, _, padBefore, padAfter := l.groupPads()
	l.before, l.after = make([]float32, n), make([]float32, n)
	for _, g := range l.groups {
		if g.maxRank < 0 {
			continue
		}
		before, after := float32(0), float32(0)
		for a := g; ; a = l.groups[a.parent] {
			if a.minRank == g.minRank {
				before += padBefore
			}
			if a.maxRank == g.maxRank {
				after += padAfter
			}
			if a.parent < 0 {
				break
			}
		}
		l.before[g.minRank] = max(l.before[g.minRank], before)
		l.after[g.maxRank] = max(l.after[g.maxRank], after)
	}
	labelRoom := make([]float32, n)
	for _, e := range l.edges {
		if e.label == "" || sameFlowEndpoint(e.from, e.to) || !l.endpointReady(e.from) || !l.endpointReady(e.to) {
			continue
		}
		loA, hiA := l.endpointRanks(e.from)
		loB, hiB := l.endpointRanks(e.to)
		if hiA > loB {
			loA, hiA, loB, hiB = loB, hiB, loA, hiA
		}
		if hiA >= n-1 || hiA >= loB {
			continue
		}
		if !l.horizontal {
			labelRoom[hiA] = max(labelRoom[hiA], e.labelH+20)
		} else if hiA+1 == loB {
			labelRoom[hiA] = max(labelRoom[hiA], e.labelW+12)
		}
	}

	base, channel, bendRoom := float32(44), float32(34), float32(28)
	if l.tightRanks {
		base, channel, bendRoom = 32, 26, 16
	} else if l.horizontal {
		base, channel = 48, 36
	}
	base, channel = base+2*l.markers, channel+2*l.markers
	l.rowTop, l.rowBot = make([]float32, n), make([]float32, n)
	pos := float32(0)
	for r := range n {
		if r > 0 {
			open := channel
			if l.after[r-1]+l.before[r] == 0 {
				open = base
			}
			// The bends of a labelled edge need room beside its label.
			if labelRoom[r-1] > 0 {
				open = max(open, labelRoom[r-1]+bendRoom+2*l.markers)
			}
			pos += l.after[r-1] + open + l.before[r] + l.extraRank[r-1]
		}
		l.rowTop[r], l.rowBot[r] = pos, pos+thick[r]
		pos += thick[r]
		if !l.horizontal {
			continue
		}
		// A title longer than its nodes pushes the end of the frame out.
		for gi, g := range l.groups {
			if g.maxRank != r {
				continue
			}
			top := l.rowBot[r]
			for _, nd := range l.nodes {
				if nd.rank == g.minRank && nodeInSubgraph(nd.subgraph, gi, l.groups) {
					top = min(top, (l.rowTop[g.minRank]+l.rowBot[g.minRank]-nd.w)/2)
				}
			}
			if over := top + g.minLength(true) - l.rowBot[r]; over > 0 {
				l.after[r] = max(l.after[r], over+padAfter)
			}
		}
	}
}

// minLength is the space a title needs between the paddings along x.
func (g *flowSubgraph) minLength(alongX bool) float32 {
	if !alongX || strings.TrimSpace(g.title) == "" {
		return 0
	}
	return g.titleW + 2*(flowTitleInset-flowGroupPad)
}

// siblings lifts two items to the boxes that separate them: the children of
// their innermost common subgraph.
func (l *flowLayout) siblings(a, b *flowLayoutItem) (ida, idb int) {
	common := l.commonGroup(a.subgraph, b.subgraph)
	lift := func(it *flowLayoutItem) int {
		id := it.id
		for si := it.subgraph; si != common; si = l.groups[si].parent {
			id = len(l.items) + si
		}
		return id
	}
	return lift(a), lift(b)
}

// siblingGap is the space between two boxes with the same parent.
func (l *flowLayout) siblingGap(a, b int) float32 {
	isLane := func(id int) bool { return id < len(l.items) && l.items[id].node == nil }
	gap := 28 + l.markers
	switch {
	case isLane(a) || isLane(b):
		gap = flowLane - 2 + l.markers/4
	case a >= len(l.items) || b >= len(l.items):
		gap = 22
	}
	return gap + l.extraPair[[2]int{min(a, b), max(a, b)}]
}

func (l *flowLayout) itemGap(prev, cur *flowLayoutItem) float32 {
	common := l.commonGroup(prev.subgraph, cur.subgraph)
	padStart, padEnd, _, _ := l.groupPads()
	gap := l.siblingGap(l.siblings(prev, cur))
	for si := prev.subgraph; si != common; si = l.groups[si].parent {
		gap += padEnd
	}
	for si := cur.subgraph; si != common; si = l.groups[si].parent {
		gap += padStart
	}
	return gap
}

// width estimates the drawn width before edges are routed.
func (l *flowLayout) width() float32 {
	if l.horizontal {
		n := len(l.ranks)
		return l.before[0] + l.rowBot[n-1] + l.after[n-1] + 2*flowOuterPad
	}
	lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for _, it := range l.items {
		if it.node != nil || !l.compact {
			lo, hi = min(lo, it.x), max(hi, it.x+it.w)
		}
	}
	for _, g := range l.groups {
		if g.maxRank >= 0 {
			lo, hi = min(lo, g.x), max(hi, g.x+g.w)
		}
	}
	return hi - lo + 2*flowOuterPad
}

func relaxFlowRankCross(row []int, neighbors [][]int, items []*flowLayoutItem, gapFn func(prev, cur *flowLayoutItem) float32) {
	k := len(row)
	if k == 0 {
		return
	}
	target := make([]float32, k)
	for i, ii := range row {
		ns := neighbors[ii]
		if len(ns) == 0 {
			target[i] = items[ii].crossPos
			continue
		}
		var sum, weights float32
		for _, nb := range ns {
			// Steps within a subgraph should line up first.
			weight := float32(1)
			if a, b := items[ii], items[nb]; a.node != nil && b.node != nil && a.subgraph >= 0 && a.subgraph == b.subgraph {
				weight = 4
			}
			sum += items[nb].crossPos * weight
			weights += weight
		}
		target[i] = sum / weights
	}
	if k == 1 {
		items[row[0]].crossPos = target[0]
		return
	}

	offset := make([]float32, k)
	for i := 1; i < k; i++ {
		prev, cur := items[row[i-1]], items[row[i]]
		offset[i] = offset[i-1] + prev.rightHalf + gapFn(prev, cur) + cur.leftHalf
	}

	type pavBlock struct {
		sum   float32
		count int
	}
	blocks := make([]pavBlock, 0, k)
	for i := 0; i < k; i++ {
		blocks = append(blocks, pavBlock{sum: target[i] - offset[i], count: 1})
		for len(blocks) >= 2 {
			a := &blocks[len(blocks)-2]
			b := &blocks[len(blocks)-1]
			if a.sum/float32(a.count) <= b.sum/float32(b.count) {
				break
			}
			a.sum += b.sum
			a.count += b.count
			blocks = blocks[:len(blocks)-1]
		}
	}

	idx := 0
	for _, blk := range blocks {
		val := blk.sum / float32(blk.count)
		for j := 0; j < blk.count; j++ {
			items[row[idx]].crossPos = val + offset[idx]
			idx++
		}
	}
}
