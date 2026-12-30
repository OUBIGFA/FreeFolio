package mermaid

import (
	"cmp"
	"math"
	"slices"
)

// Edges are routed as horizontal and vertical lines on a sparse grid derived
// from the placed boxes. A shortest-path search weighs length, bends and
// crossings; lines that end up on the same grid line are then nudged apart
// into lanes, except for edges that merge on the way to a common target.

type flowSide int

// Sides double as travel directions: leaving through a side means travelling
// that way.
const (
	sideUp flowSide = iota
	sideRight
	sideDown
	sideLeft
)

func (s flowSide) opposite() flowSide { return (s + 2) % 4 }
func (s flowSide) alongV() bool       { return s == sideUp || s == sideDown }

const (
	flowBendCost      float32 = 50
	flowCrossCost     float32 = 45
	flowForeignCost   float32 = 90 // entering a subgraph unrelated to the edge
	flowTitleCost     float32 = 320
	flowBorderCost    float32 = 1.5 // per unit along a subgraph border
	flowPortCost      float32 = 130 // attaching to a side that is full
	flowMergeDiscount float32 = 0.4
	flowClearance     float32 = 10 // from a line to a box beside it
	flowFrameGap      float32 = 6  // from a line to a subgraph border beside it
)

type flowRect struct{ u0, v0, u1, v1 float32 }

func (r flowRect) contains(u, v, pad float32) bool {
	return u > r.u0-pad && u < r.u1+pad && v > r.v0-pad && v < r.v1+pad
}

type flowRouter struct {
	*flowLayout
	nodeBox  []flowRect
	groupBox []flowRect
	solid    []flowRect // node boxes and self loops, which no line may cross
	titles   []flowRect

	us, vs  []float32
	blocked []bool
	group   []int32 // innermost subgraph at each grid point
	// Surcharge for the grid edge towards larger u (or v), for crossing a
	// title or running along a border.
	extraU, extraV []float32
	// Edges running along the grid edge towards larger u (or v), and edges
	// passing straight through each point.
	alongU, alongV     [][]int32
	throughU, throughV [][]int32

	bundles []int32 // bundle number per edge
	// Edges attached to each side of a box.
	attached map[flowAttachment][]int32
	routes   []flowRoute

	// Search state, reused between edges.
	dist  []float32
	from  []int32
	stamp []int32
	epoch int32
	queue flowQueue
}

// flowRoute is one edge's polyline in canonical coordinates. grid keeps the
// points as routed, before parallel lines are nudged apart.
type flowRoute struct {
	cells []int32 // grid points from source to target
	grid  [][2]float32
	pts   [][2]float32
}

func newFlowRouter(l *flowLayout) *flowRouter {
	r := &flowRouter{flowLayout: l, routes: make([]flowRoute, len(l.edges)), attached: map[flowAttachment][]int32{}}
	for i, n := range l.nodes {
		it := l.items[i]
		across, along := l.nodeSize(n)
		mid := it.y + it.h/2
		box := flowRect{it.crossPos - across/2, mid - along/2, it.crossPos + across/2, mid + along/2}
		r.nodeBox = append(r.nodeBox, box)
		box.u1 += l.loopW[i]
		r.solid = append(r.solid, box)
	}
	for _, g := range l.groups {
		box := flowRect{g.x, g.y, g.x + g.w, g.y + g.h}
		if g.maxRank < 0 {
			box = flowRect{}
		}
		r.groupBox = append(r.groupBox, box)
		title := flowRect{}
		if g.maxRank >= 0 && g.titleW > 0 {
			switch {
			case l.horizontal && l.mirrored:
				title = flowRect{box.u0 + 8, box.v1 - flowTitleInset - g.titleW, box.u0 + 8 + g.titleH, box.v1 - flowTitleInset}
			case l.horizontal:
				title = flowRect{box.u0 + 8, box.v0 + flowTitleInset, box.u0 + 8 + g.titleH, box.v0 + flowTitleInset + g.titleW}
			case l.mirrored:
				title = flowRect{box.u0 + flowTitleInset, box.v1 - 8 - g.titleH, box.u0 + flowTitleInset + g.titleW, box.v1 - 8}
			default:
				title = flowRect{box.u0 + flowTitleInset, box.v0 + 8, box.u0 + flowTitleInset + g.titleW, box.v0 + 8 + g.titleH}
			}
		}
		r.titles = append(r.titles, title)
	}
	numbers := map[flowBundle]int32{}
	for ei := range l.edges {
		b := l.bundleOf(ei)
		if _, ok := numbers[b]; !ok {
			numbers[b] = int32(len(numbers))
		}
		r.bundles = append(r.bundles, numbers[b])
	}
	r.buildGrid()
	return r
}

// buildGrid collects the lines edges may follow: through box centres, beside
// boxes and borders, along reserved lanes, and between the ranks.
func (r *flowRouter) buildGrid() {
	var us, vs []float32
	add := func(lines *[]float32, v float32, apart float32) {
		i, found := slices.BinarySearch(*lines, v)
		if found || i > 0 && v-(*lines)[i-1] < apart || i < len(*lines) && (*lines)[i]-v < apart {
			return
		}
		*lines = slices.Insert(*lines, i, v)
	}
	lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for i := range r.nodes {
		add(&us, r.items[i].crossPos, 0.5)
		lo, hi = min(lo, r.solid[i].u0), max(hi, r.solid[i].u1)
	}
	for gi, g := range r.groups {
		if g.maxRank >= 0 {
			lo, hi = min(lo, r.groupBox[gi].u0), max(hi, r.groupBox[gi].u1)
		}
	}
	if !r.compact { // which places no lanes
		for _, it := range r.items[len(r.nodes):] {
			add(&us, it.crossPos, 4)
		}
	}
	for gi, g := range r.groups {
		if g.maxRank < 0 {
			continue
		}
		box := r.groupBox[gi]
		add(&us, box.u0-flowClearance, 4)
		add(&us, box.u1+flowClearance, 4)
		add(&us, (box.u0+box.u1)/2, 4)
		// The first line clear of the title, for edges entering from above.
		if !r.horizontal {
			add(&us, r.titles[gi].u1+flowClearance, 4)
		}
	}
	for _, box := range r.solid {
		add(&us, box.u0-flowClearance-2, 4)
		add(&us, box.u1+flowClearance+2, 4)
		if r.markers > 0 {
			add(&us, box.u0-flowClearance-2-r.markers, 4)
			add(&us, box.u1+flowClearance+2+r.markers, 4)
		}
	}
	add(&us, lo-2*flowLane-r.markers, 4)
	add(&us, hi+2*flowLane+r.markers, 4)

	n := len(r.ranks)
	for k := range n {
		add(&vs, (r.rowTop[k]+r.rowBot[k])/2, 0.5)
	}
	// Tables are not centered in their rank. Each needs a line through it, or
	// the search would step over it.
	for i, n := range r.nodes {
		if n.table != nil {
			add(&vs, (r.nodeBox[i].v0+r.nodeBox[i].v1)/2, 4)
		}
	}
	for k := range n - 1 {
		add(&vs, (r.rowBot[k]+r.after[k]+r.rowTop[k+1]-r.before[k+1])/2, 4)
		// Edges between tables fan out right below the upper one's markers,
		// which leaves the longer piece above the lower one for a label.
		if r.markers > 0 && !r.horizontal {
			add(&vs, r.rowBot[k]+flowClearance+r.markers, 4)
		}
	}
	for k := range n {
		if r.after[k] > 0 && r.after[k] <= flowGroupPad {
			add(&vs, r.rowBot[k]+r.after[k]+flowClearance, 4)
		}
		if r.before[k] > 0 {
			add(&vs, r.rowTop[k]-r.before[k]-flowClearance, 4)
		}
	}
	add(&vs, r.rowTop[0]-r.before[0]-flowLane-r.markers, 4)
	add(&vs, r.rowBot[n-1]+r.after[n-1]+flowLane+r.markers, 4)
	r.us, r.vs = us, vs

	nu, nv := len(us), len(vs)
	size := nu * nv
	r.blocked = make([]bool, size)
	r.group = make([]int32, size)
	r.extraU, r.extraV = make([]float32, size), make([]float32, size)
	r.alongU, r.alongV = make([][]int32, size), make([][]int32, size)
	r.throughU, r.throughV = make([][]int32, size), make([][]int32, size)
	r.dist, r.from, r.stamp = make([]float32, 4*size), make([]int32, 4*size), make([]int32, 4*size)
	for i := range r.group {
		r.group[i] = -1
	}
	each := func(box flowRect, pad float32, fn func(p, i, j int)) {
		i0, _ := slices.BinarySearch(us, box.u0-pad)
		j0, _ := slices.BinarySearch(vs, box.v0-pad)
		for j := j0; j < nv && vs[j] < box.v1+pad; j++ {
			for i := i0; i < nu && us[i] < box.u1+pad; i++ {
				if box.contains(us[i], vs[j], pad) {
					fn(j*nu+i, i, j)
				}
			}
		}
	}
	for _, box := range r.solid {
		each(box, flowClearance-3, func(p, _, _ int) { r.blocked[p] = true })
	}
	// An enclosing subgraph is declared before any of its children.
	for gi, g := range r.groups {
		if g.maxRank < 0 {
			continue
		}
		each(r.groupBox[gi], 0, func(p, _, _ int) { r.group[p] = int32(gi) })
	}
	for gi, g := range r.groups {
		if g.maxRank < 0 {
			continue
		}
		const near = flowFrameGap - 0.5
		title, box := r.titles[gi], r.groupBox[gi]
		for j := range nv {
			for i := range nu {
				p := j*nu + i
				if i+1 < nu {
					if vs[j] > title.v0-near && vs[j] < title.v1+near && us[i] < title.u1+near && us[i+1] > title.u0-near && title.u1 > title.u0 {
						r.extraU[p] += flowTitleCost
					}
					if (abs32(vs[j]-box.v0) < near || abs32(vs[j]-box.v1) < near) && us[i] < box.u1 && us[i+1] > box.u0 {
						r.extraU[p] += flowBorderCost * (us[i+1] - us[i])
					}
				}
				if j+1 < nv {
					if us[i] > title.u0-near && us[i] < title.u1+near && vs[j] < title.v1+near && vs[j+1] > title.v0-near && title.u1 > title.u0 {
						r.extraV[p] += flowTitleCost
					}
					if (abs32(us[i]-box.u0) < near || abs32(us[i]-box.u1) < near) && vs[j] < box.v1 && vs[j+1] > box.v0 {
						r.extraV[p] += flowBorderCost * (vs[j+1] - vs[j])
					}
				}
			}
		}
	}
}

func (r *flowRouter) endpointBox(ep flowEndpoint) flowRect {
	if ep.isSubgraph {
		return r.groupBox[ep.index]
	}
	return r.nodeBox[ep.index]
}

func (r *flowRouter) endpointShape(ep flowEndpoint) ShapeKind {
	if ep.isSubgraph {
		return ShapeRect
	}
	return r.nodes[ep.index].shape
}

// portRange is the part of a side where edges may attach. Shapes with a point
// or a curve there only offer the middle.
func (r *flowRouter) portRange(ep flowEndpoint, side flowSide) (lo, hi float32) {
	box := r.endpointBox(ep)
	lo, hi = box.u0, box.u1
	if !side.alongV() {
		lo, hi = box.v0, box.v1
	}
	mid := (lo + hi) / 2
	// Whether this side is the left or right one as drawn.
	drawnSide := side.alongV() == r.horizontal
	inset := float32(10)
	switch r.endpointShape(ep) {
	case ShapeDiamond, ShapeCircle:
		return mid, mid
	case ShapeHexagon, ShapeStadium, ShapeParallelogram:
		if drawnSide {
			return mid, mid
		}
		inset = 22
	case ShapeCylinder:
		if !drawnSide {
			return mid, mid
		}
		inset = 12
	default:
		if hi-lo < 48 {
			inset = 7
		}
	}
	if hi-lo <= 2*inset {
		return mid, mid
	}
	return lo + inset, hi - inset
}

// laneRange is the part of a side where attached edges may be nudged to. An
// edge aims for the tip of a pointed side, but several of them spread beside it.
func (r *flowRouter) laneRange(a flowAttachment) (lo, hi float32) {
	lo, hi = r.portRange(a.ep, a.side)
	if lo < hi {
		return lo, hi
	}
	box := r.endpointBox(a.ep)
	length := box.u1 - box.u0
	if !a.side.alongV() {
		length = box.v1 - box.v0
	}
	return lo - 0.2*length, hi + 0.2*length
}

type flowPort struct {
	cell int32
	dir  flowSide // travel direction at the port
	cost float32
}

// ports lists the grid points where an edge can leave (out) or reach ep, each
// just outside its box. down tells whether the edge runs along the flow, and
// own is its bundle.
func (r *flowRouter) ports(ep flowEndpoint, out, down bool, own int32) []flowPort {
	box := r.endpointBox(ep)
	pointed := r.endpointShape(ep) == ShapeDiamond
	nu := len(r.us)
	var ports []flowPort
	for side := sideUp; side <= sideLeft; side++ {
		cost := float32(75)
		if pointed && out {
			cost = 15
		}
		front := side == sideDown
		if !out {
			front = side == sideUp
		}
		switch {
		case down && front:
			cost = 0
		case down && side.alongV():
			cost = 260
		case !down && !side.alongV():
			cost = 10
		case !down && front:
			cost = 220
		case !down:
			cost = 45
		}
		// Lines between tables read best from the bottom of one to the top of
		// the next, even with a bend more.
		if down && !side.alongV() {
			cost += 3 * r.markers
		}
		dir := side
		if !out {
			dir = side.opposite()
		}
		lo, hi := r.portRange(ep, side)
		mid := (lo + hi) / 2
		if used, _ := r.foreign(r.attached[flowAttachment{ep, side}], own); used*flowLane > hi-lo {
			cost += flowPortCost
		}
		lines, across := r.us, r.vs
		if !side.alongV() {
			lines, across = r.vs, r.us
		}
		edge := box.v0
		switch side {
		case sideRight:
			edge = box.u1
		case sideDown:
			edge = box.v1
		case sideLeft:
			edge = box.u0
		}
		grow := side == sideDown || side == sideRight
		i, _ := slices.BinarySearch(lines, lo-0.6)
		for ; i < len(lines) && lines[i] <= hi+0.6; i++ {
			// The first free grid point outside the box on this line.
			k, _ := slices.BinarySearch(across, edge)
			step := 1
			if !grow {
				k, step = k-1, -1
			}
			for ; k >= 0 && k < len(across); k += step {
				cell := k*nu + i
				if !side.alongV() {
					cell = i*nu + k
				}
				gap := (across[k] - edge) * float32(step)
				if gap < flowClearance-2 {
					continue
				}
				// Only the box's own clearance and the marker may lie between.
				if r.blocked[cell] {
					break
				}
				if gap < flowClearance-2+r.markers {
					continue
				}
				ports = append(ports, flowPort{int32(cell), dir, cost + gap + 0.3*abs32(lines[i]-mid) + r.titleCost(side, lines[i], edge, across[k])})
				break
			}
		}
	}
	return ports
}

// titleCost is the surcharge for a stub from a box to its first grid point.
func (r *flowRouter) titleCost(side flowSide, line, from, to float32) float32 {
	const near = flowFrameGap - 0.5
	for _, t := range r.titles {
		lo, hi, a, b := t.u0, t.u1, t.v0, t.v1
		if !side.alongV() {
			lo, hi, a, b = a, b, lo, hi
		}
		if hi > lo && line > lo-near && line < hi+near && min(from, to) < b && max(from, to) > a {
			return flowTitleCost
		}
	}
	return 0
}

func (r *flowRouter) routeAll() {
	order := make([]int, 0, len(r.edges))
	span := make([]int, len(r.edges))
	for ei, e := range r.edges {
		if sameFlowEndpoint(e.from, e.to) || !r.endpointReady(e.from) || !r.endpointReady(e.to) {
			continue
		}
		loA, hiA := r.endpointRanks(e.from)
		loB, hiB := r.endpointRanks(e.to)
		span[ei] = max(loB-hiA, loA-hiB, 0)
		order = append(order, ei)
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(span[a], span[b]) })
	for _, ei := range order {
		r.route(ei)
	}
	// Early edges could not avoid the ones after them, so route each again.
	for _, ei := range order {
		r.occupy(ei, false)
		r.route(ei)
	}
}

func (r *flowRouter) route(ei int) {
	e := r.edges[ei]
	cells := r.search(ei)
	rt := &r.routes[ei]
	rt.cells = cells
	if cells == nil {
		// Boxed in on every side: draw a plain elbow rather than nothing.
		a, b := r.endpointBox(e.from), r.endpointBox(e.to)
		ua, ub := (a.u0+a.u1)/2, (b.u0+b.u1)/2
		va, vb := a.v1, b.v0
		rt.grid = [][2]float32{{ua, va}, {ua, (va + vb) / 2}, {ub, (va + vb) / 2}, {ub, vb}}
	} else {
		rt.grid = r.polyline(e, cells)
	}
	r.occupy(ei, true)
}

// polyline turns grid points into corners and attaches both ends to the boxes.
func (r *flowRouter) polyline(e flowEdge, cells []int32) [][2]float32 {
	nu := int32(len(r.us))
	first, last := flowSide(cells[0]), flowSide(cells[len(cells)-1])
	at := func(c int32) [2]float32 { return [2]float32{r.us[c%nu], r.vs[c/nu]} }
	attach := func(p [2]float32, box flowRect, side flowSide) [2]float32 {
		switch side {
		case sideUp:
			p[1] = box.v0
		case sideDown:
			p[1] = box.v1
		case sideLeft:
			p[0] = box.u0
		case sideRight:
			p[0] = box.u1
		}
		return p
	}
	inner := cells[1 : len(cells)-1]
	pts := [][2]float32{attach(at(inner[0]), r.endpointBox(e.from), first)}
	for _, c := range inner {
		pts = append(pts, at(c))
	}
	pts = append(pts, attach(at(inner[len(inner)-1]), r.endpointBox(e.to), last.opposite()))
	return compactPolyline(pts)
}

// occupy records or removes an edge's use of the grid.
func (r *flowRouter) occupy(ei int, add bool) {
	cells := r.routes[ei].cells
	if cells == nil {
		return
	}
	mark := func(list *[]int32) {
		if add {
			*list = append(*list, int32(ei))
		} else if i := slices.Index(*list, int32(ei)); i >= 0 {
			*list = slices.Delete(*list, i, i+1)
		}
	}
	inner := cells[1 : len(cells)-1]
	prev := flowSide(cells[0])
	for _, a := range [2]flowAttachment{
		{r.edges[ei].from, prev},
		{r.edges[ei].to, flowSide(cells[len(cells)-1]).opposite()},
	} {
		list := r.attached[a]
		mark(&list)
		r.attached[a] = list
	}
	nu := int32(len(r.us))
	for i, c := range inner {
		dir := flowSide(cells[len(cells)-1])
		if i+1 < len(inner) {
			d := inner[i+1]
			switch {
			case d == c+1:
				dir = sideRight
			case d == c-1:
				dir = sideLeft
			case d > c:
				dir = sideDown
			default:
				dir = sideUp
			}
			switch dir {
			case sideRight:
				mark(&r.alongU[c])
			case sideLeft:
				mark(&r.alongU[c-1])
			case sideDown:
				mark(&r.alongV[c])
			case sideUp:
				mark(&r.alongV[c-nu])
			}
		}
		if dir == prev {
			if dir.alongV() {
				mark(&r.throughV[c])
			} else {
				mark(&r.throughU[c])
			}
		}
		prev = dir
	}
}

// foreign counts the bundles other than own among edges.
func (r *flowRouter) foreign(edges []int32, own int32) (others float32, mine bool) {
	last := int32(-1)
	for _, ei := range edges {
		b := r.bundles[ei]
		if b == own {
			mine = true
		} else if b != last {
			others++
			last = b
		}
	}
	return others, mine
}

// search finds the cheapest route for an edge. The result starts and ends with
// the travel directions at the two ports, with the grid points in between.
func (r *flowRouter) search(ei int) []int32 {
	e := r.edges[ei]
	nu, nv := int32(len(r.us)), int32(len(r.vs))
	own := r.bundles[ei]
	_, fromHi := r.endpointRanks(e.from)
	toLo, _ := r.endpointRanks(e.to)
	down := fromHi < toLo

	// Subgraphs around either endpoint are open to the edge. One that is an
	// endpoint itself is solid, unless the other endpoint is inside it.
	allowed := make([]bool, len(r.groups))
	for _, g := range [2]int{r.endpointGroup(e.from), r.endpointGroup(e.to)} {
		for ; g >= 0; g = r.groups[g].parent {
			allowed[g] = true
		}
	}
	solid := [2]int{-1, -1}
	for i, ep := range [2]flowEndpoint{e.from, e.to} {
		if ep.isSubgraph && !allowed[ep.index] {
			solid[i] = ep.index
		}
	}
	closed := func(cell int32) bool {
		if r.blocked[cell] {
			return true
		}
		g := int(r.group[cell])
		if g < 0 {
			return false
		}
		return solid[0] >= 0 && nodeInSubgraph(g, solid[0], r.groups) || solid[1] >= 0 && nodeInSubgraph(g, solid[1], r.groups)
	}
	isForeign := func(cell int32) bool { g := r.group[cell]; return g >= 0 && !allowed[g] }

	goals := map[int32]float32{}
	for _, p := range r.ports(e.to, false, down, own) {
		if closed(p.cell) {
			continue
		}
		key := p.cell*4 + int32(p.dir)
		if c, ok := goals[key]; !ok || p.cost < c {
			goals[key] = p.cost
		}
	}
	if len(goals) == 0 {
		return nil
	}
	target := r.endpointBox(e.to)
	scale, bend := float32(1), flowBendCost
	for other, b := range r.bundles {
		if b == own && other != ei && r.routes[other].cells != nil {
			scale, bend = flowMergeDiscount, flowBendCost/2
			break
		}
	}
	// The least that any route from here still costs: the distance, and a bend
	// unless the target is straight ahead.
	estimate := func(state int32) float32 {
		cell, dir := state/4, flowSide(state%4)
		u, v := r.us[cell%nu], r.vs[cell/nu]
		du := max(target.u0-u, u-target.u1, 0)
		dv := max(target.v0-v, v-target.v1, 0)
		cost := (du + dv) * scale
		if du > 0 && (dv > 0 || dir.alongV()) || dv > 0 && !dir.alongV() {
			cost += bend
		}
		return cost
	}

	r.epoch++
	r.queue = r.queue[:0]
	reach := func(state int32, d float32, from int32) {
		if r.stamp[state] == r.epoch && r.dist[state] <= d {
			return
		}
		r.stamp[state], r.dist[state], r.from[state] = r.epoch, d, from
		r.queue.push(flowQueued{d + estimate(state), d, state})
	}
	for _, p := range r.ports(e.from, true, down, own) {
		if !closed(p.cell) {
			reach(p.cell*4+int32(p.dir), p.cost, -1)
		}
	}
	best, bestDir, bestCost := int32(-1), int32(0), float32(math.MaxFloat32)
	for len(r.queue) > 0 {
		q := r.queue.pop()
		if q.total >= bestCost {
			break
		}
		if q.dist > r.dist[q.state] {
			continue
		}
		if c, ok := goals[q.state]; ok && q.dist+c < bestCost {
			best, bestDir, bestCost = q.state, q.state%4, q.dist+c
		}
		cell, dir := q.state/4, flowSide(q.state%4)
		// The room for a marker also takes a bend right before it. A bend
		// further away is a little better.
		for last := sideUp; r.markers > 0 && last <= sideLeft; last++ {
			c, ok := goals[cell*4+int32(last)]
			if c += q.dist + bend + 10; ok && last != dir && last != dir.opposite() && c < bestCost {
				best, bestDir, bestCost = q.state, int32(last), c
			}
		}
		i, j := cell%nu, cell/nu
		for next := sideUp; next <= sideLeft; next++ {
			if next == dir.opposite() {
				continue
			}
			to, edge := cell, cell
			along := &r.alongU
			extra := r.extraU
			var length float32
			switch next {
			case sideUp:
				if j == 0 {
					continue
				}
				to, edge = cell-nu, cell-nu
				along, extra = &r.alongV, r.extraV
				length = r.vs[j] - r.vs[j-1]
			case sideDown:
				if j == nv-1 {
					continue
				}
				to = cell + nu
				along, extra = &r.alongV, r.extraV
				length = r.vs[j+1] - r.vs[j]
			case sideLeft:
				if i == 0 {
					continue
				}
				to, edge = cell-1, cell-1
				length = r.us[i] - r.us[i-1]
			case sideRight:
				if i == nu-1 {
					continue
				}
				to = cell + 1
				length = r.us[i+1] - r.us[i]
			}
			if closed(to) {
				continue
			}
			others, mine := r.foreign((*along)[edge], own)
			cost := length + others*4
			if mine {
				cost = length * flowMergeDiscount
			}
			if next != dir {
				if mine {
					cost += flowBendCost / 2
				} else {
					cost += flowBendCost
				}
			} else {
				crossing := r.throughU[cell]
				if !next.alongV() {
					crossing = r.throughV[cell]
				}
				n, _ := r.foreign(crossing, own)
				cost += n * flowCrossCost
			}
			if isForeign(to) {
				cost += length
				if r.group[to] != r.group[cell] {
					cost += flowForeignCost
				}
			}
			cost += extra[edge]
			reach(to*4+int32(next), q.dist+cost, q.state)
		}
	}
	if best < 0 {
		return nil
	}
	cells := []int32{bestDir}
	state := best
	for {
		cells = append(cells, state/4)
		if r.from[state] < 0 {
			break
		}
		state = r.from[state]
	}
	cells = append(cells, state%4)
	slices.Reverse(cells)
	return cells
}

type flowQueued struct {
	total, dist float32
	state       int32
}

// flowQueue is a binary heap ordered by total cost, then by state, so equal
// routes always resolve the same way.
type flowQueue []flowQueued

func (a flowQueued) before(b flowQueued) bool {
	return a.total < b.total || a.total == b.total && a.state < b.state
}

func (q *flowQueue) push(x flowQueued) {
	h := append(*q, x)
	i := len(h) - 1
	for i > 0 {
		p := (i - 1) / 2
		if !x.before(h[p]) {
			break
		}
		h[i] = h[p]
		i = p
	}
	h[i] = x
	*q = h
}

func (q *flowQueue) pop() flowQueued {
	h := *q
	top, x := h[0], h[len(h)-1]
	h = h[:len(h)-1]
	i := 0
	for {
		c := 2*i + 1
		if c >= len(h) {
			break
		}
		if c+1 < len(h) && h[c+1].before(h[c]) {
			c++
		}
		if !h[c].before(x) {
			break
		}
		h[i] = h[c]
		i = c
	}
	if len(h) > 0 {
		h[i] = x
	}
	*q = h
	return top
}
