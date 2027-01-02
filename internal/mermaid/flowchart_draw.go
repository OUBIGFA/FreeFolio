package mermaid

import (
	"math"
	"slices"
)

// Self loops hang on the side of a node that faces along its rank.
const (
	flowLoopReach float32 = 22
	flowLoopHalf  float32 = 9
)

func (l *flowLayout) loopRoom(e flowEdge) float32 {
	room := flowLoopReach + l.markers + 6
	if e.label != "" {
		if l.horizontal {
			room += e.labelH
		} else {
			room += e.labelW + 4
		}
	}
	return room
}

// Tones by number, in the order subgraphs take them.
const (
	toneBlue uint8 = iota + 1
	tonePurple
	toneGreen
	toneOrange
	toneTeal
	toneGray
	tonePink
	toneYellow
	toneRed
)

// flowGroupTones is how many of the tones subgraphs and tables take in turn.
// The rest is for flowcharts with many branches.
const flowGroupTones = int(toneGray)

// drawn maps canonical coordinates to the diagram.
func (l *flowLayout) drawn(p [2]float32) [2]float32 {
	if l.mirrored {
		p[1] = -p[1]
	}
	if l.horizontal {
		p[0], p[1] = p[1], p[0]
	}
	return p
}

func (l *flowLayout) drawnRect(r flowRect) (x, y, w, h float32) {
	a, b := l.drawn([2]float32{r.u0, r.v0}), l.drawn([2]float32{r.u1, r.v1})
	x, y = min(a[0], b[0]), min(a[1], b[1])
	return x, y, abs32(a[0] - b[0]), abs32(a[1] - b[1])
}

// flowBlockedLabel records an edge whose label collided with a node, title, or
// earlier label, together with its canonical flow coordinate v.
type flowBlockedLabel struct {
	edge int
	v    float32
}

// draw emits the diagram. It also returns the edges whose label found no free
// place.
func (l *flowLayout) draw(r *flowRouter) (Diagram, []flowBlockedLabel) {
	d := Diagram{Kind: "flowchart"}
	var looks []flowLook
	groupTone := make([]uint8, len(l.groups))
	groupShape := make([]int, len(l.groups))
	roots := 0
	for gi, g := range l.groups {
		if g.parent >= 0 {
			groupTone[gi] = groupTone[g.parent]
		} else {
			groupTone[gi] = uint8(roots%flowGroupTones) + 1
			roots++
		}
		if g.maxRank < 0 {
			continue
		}
		x, y, w, h := l.drawnRect(r.groupBox[gi])
		d.Shapes = append(d.Shapes, ShapeOp{
			Kind: ShapeRound, Role: RoleSubgraph, X: x, Y: y, W: w, H: h, Radius: 16,
		})
		looks = append(looks, flowLook{tone: groupTone[gi], tinted: true, nested: g.parent >= 0})
		groupShape[gi] = len(d.Shapes)
		if g.titleW > 0 {
			tx, ty, tw, th := l.drawnRect(r.titles[gi])
			d.Labels = append(d.Labels, LabelOp{
				Text: g.title, X: tx, Y: ty, W: tw, H: th, Size: flowGroupTitleSize,
				Bold: true, Align: -1, Role: RoleSubgraph, Ink: Ink{InkToneText, groupTone[gi]}, Shape: len(d.Shapes),
			})
		}
	}
	nodeShape, nodeLooks := l.drawNodes(&d, r, groupTone)
	looks = append(looks, nodeLooks...)
	shapeOf := func(ep flowEndpoint) int {
		if ep.isSubgraph {
			return groupShape[ep.index]
		}
		return nodeShape[ep.index]
	}

	var routes [][][2]float32
	paths := make([]int, len(l.edges)) // index into d.Paths, or -1
	var bundles []int32                // of each path
	loops := map[flowEndpoint]float32{}
	for ei, e := range l.edges {
		paths[ei] = -1
		if !l.endpointReady(e.from) || !l.endpointReady(e.to) {
			continue
		}
		var pts [][2]float32
		if sameFlowEndpoint(e.from, e.to) {
			box := r.endpointBox(e.from)
			mid := (box.v0 + box.v1) / 2
			out := box.u1 + loops[e.from] + flowLoopReach + l.markers
			half := flowLoopHalf + l.markers/3
			if l.markers > 0 && loops[e.from] > 0 {
				half += l.markers // around the loop before, clear of its markers
			}
			half = min(half, (box.v1-box.v0)/2-2)
			loops[e.from] += l.loopRoom(e)
			pts = [][2]float32{{box.u1, mid - half}, {out, mid - half}, {out, mid + half}, {box.u1, mid + half}}
		} else {
			pts = compactPolyline(r.routes[ei].pts)
		}
		for i, p := range pts {
			pts[i] = l.drawn(p)
		}
		// Keep public orthogonal routes outside node bounds. Paint the short final segment to each shape outline.
		route := append([][2]float32(nil), pts...)
		routes = append(routes, route)
		if !sameFlowEndpoint(e.from, e.to) {
			l.meetOutline(r, pts, 0, e.from)
			l.meetOutline(r, pts, len(pts)-1, e.to)
		}
		for i, p := range pts {
			route[i][0] -= p[0]
			route[i][1] -= p[1]
		}
		paths[ei] = len(d.Paths)
		bundles = append(bundles, r.bundles[ei])
		d.Paths = append(d.Paths, PathOp{
			Points: pts, Smooth: true, Style: e.style, StartMarker: e.startM, EndMarker: e.endM,
			Role: RoleEdge, From: shapeOf(e.from), To: shapeOf(e.to),
		})
	}
	blocked := l.placeEdgeLabels(&d, r, paths)
	gaps := flowEdgeGaps(&d, bundles)
	normalizeDiagramBounds(&d, flowOuterPad)
	l.drawTitle(&d)
	d.paint(looks, gaps, bundles)
	for i, route := range routes {
		for j, p := range route {
			d.Paths[i].Points[j][0] += p[0]
			d.Paths[i].Points[j][1] += p[1]
		}
	}
	return d, blocked
}

// meetOutline moves the end of a drawn edge from a node's bounding box to the
// outline inside it.
func (l *flowLayout) meetOutline(r *flowRouter, pts [][2]float32, i int, ep flowEndpoint) {
	if ep.isSubgraph {
		return
	}
	next := 1
	if i > 0 {
		next = i - 1
	}
	x, y, w, h := l.drawnRect(r.nodeBox[ep.index])
	ux, uy, _ := segDirLen(pts[i], pts[next])
	kind := l.nodes[ep.index].shape
	if abs32(ux) > abs32(uy) {
		pts[i][0] -= ux * outlineInset(kind, w, h, (pts[i][1]-y-h/2)*ux, true)
	} else {
		pts[i][1] -= uy * outlineInset(kind, w, h, pts[i][0]-x-w/2, false)
	}
}

// outlineInset is the distance from a side of a node's box to its outline, off
// units from the middle of that side. sideways selects the left and right
// sides; for those, off is positive below the middle on the right side and
// above it on the left.
func outlineInset(kind ShapeKind, w, h, off float32, sideways bool) float32 {
	arc := func(across, depth float32) float32 {
		t := min(abs32(off)/across, 1)
		return depth * (1 - float32(math.Sqrt(float64(1-t*t))))
	}
	switch kind {
	case ShapeDiamond:
		if sideways {
			return abs32(off) * w / h
		}
		return abs32(off) * h / w
	case ShapeCircle:
		return arc(min(w, h)/2, min(w, h)/2)
	case ShapeStadium:
		if sideways {
			return arc(min(w, h)/2, min(w, h)/2)
		}
	case ShapeHexagon:
		if sideways {
			return flowSkew(w) * abs32(off) * 2 / h
		}
	case ShapeCylinder:
		if !sideways {
			return arc(w/2, flowLid(h))
		}
	case ShapeParallelogram:
		if sideways {
			return flowSkew(w) * (0.5 + off/h)
		}
	}
	return 0
}

// flowCardTones are the tones that cards outside subgraphs take in turn. Gray is
// left out, because it would look like no color at all.
var flowCardTones = [...]uint8{toneBlue, tonePurple, toneGreen, toneOrange, toneTeal, tonePink, toneYellow, toneRed}

// nodeLooks colors the nodes. A node in a subgraph takes its tone, and some
// shapes outside have one of their own. The other cards take the tones that are
// left, one for each branch. Without any branches, each rank has its own.
func (l *flowLayout) nodeLooks(groupTone []uint8) []flowLook {
	in, out := make([]bool, len(l.nodes)), make([]bool, len(l.nodes))
	for _, e := range l.edges {
		if !e.from.isSubgraph {
			out[e.from.index] = true
		}
		if !e.to.isSubgraph {
			in[e.to.index] = true
		}
	}
	looks := make([]flowLook, len(l.nodes))
	taken := slices.Clone(groupTone)
	for i, n := range l.nodes {
		switch {
		case n.table != nil:
			looks[i].tone = n.table.tone
		case n.subgraph >= 0:
			looks[i].tone = groupTone[n.subgraph]
		case n.shape == ShapeDiamond:
			looks[i] = flowLook{tone: toneOrange, tinted: true}
		case n.shape == ShapeCylinder:
			looks[i] = flowLook{tone: toneGray, tinted: true}
		case n.shape == ShapeStadium && !in[i]:
			looks[i] = flowLook{tone: toneBlue, tinted: true}
		case n.shape == ShapeStadium && !out[i]:
			looks[i] = flowLook{tone: toneGreen, tinted: true}
		default:
			continue
		}
		taken = append(taken, looks[i].tone)
	}
	// Subgraphs and shapes never take all of them.
	var free []uint8
	for _, tone := range flowCardTones {
		if !slices.Contains(taken, tone) {
			free = append(free, tone)
		}
	}
	branch, branches := l.branches()
	hasTrunk := false
	if branches > 0 {
		for i := range l.nodes {
			if looks[i].tone == 0 && branch[i] == 0 {
				hasTrunk = true
				break
			}
		}
	}
	tones := map[int]uint8{} // of each branch or rank
	branchPool := free
	if hasTrunk {
		tones[0] = free[0]
		branchPool = free[1:]
	}
	usedBranches := 0
	for rank, row := range l.ranks {
		for _, i := range row {
			if i >= len(l.nodes) || looks[i].tone > 0 {
				continue
			}
			key := rank
			if branches > 0 {
				key = branch[i]
			}
			if tones[key] == 0 {
				if branches > 0 {
					tones[key] = branchPool[usedBranches%len(branchPool)]
					usedBranches++
				} else {
					tones[key] = free[len(tones)%len(free)]
				}
			}
			looks[i] = flowLook{tone: tones[key], tinted: true}
		}
	}
	return looks
}

// branches finds the branch of every node outside subgraphs, and how many there
// are. A branch starts where the flow divides, and everything that only it leads
// to belongs to it. Branch 0 is the trunk: what comes before the flow divides,
// and where it joins again.
func (l *flowLayout) branches() ([]int, int) {
	// A top-level subgraph counts as one node of the trunk.
	vertex := func(ep flowEndpoint) int {
		gi := ep.index
		if !ep.isSubgraph {
			if gi = l.nodes[ep.index].subgraph; gi < 0 {
				return ep.index
			}
		}
		for l.groups[gi].parent >= 0 {
			gi = l.groups[gi].parent
		}
		return len(l.nodes) + gi
	}
	sources, targets := make([][]int, len(l.nodes)+len(l.groups)), make([][]int, len(l.nodes)+len(l.groups))
	for _, e := range l.edges {
		from, to := vertex(e.from), vertex(e.to)
		if e.reversed || from == to || slices.Contains(targets[from], to) {
			continue
		}
		targets[from] = append(targets[from], to)
		sources[to] = append(sources[to], from)
	}
	branch, count := make([]int, len(l.nodes)+len(l.groups)), 0
	for _, row := range l.ranks {
		for _, i := range row {
			if i >= len(l.nodes) || l.nodes[i].subgraph >= 0 || len(sources[i]) == 0 {
				continue
			}
			first := sources[i][0]
			switch {
			case slices.ContainsFunc(sources[i], func(s int) bool { return branch[s] != branch[first] }):
			case branch[first] > 0:
				branch[i] = branch[first]
			case len(sources[i]) == 1 && len(targets[first]) > 1:
				count++
				branch[i] = count
			}
		}
	}
	return branch, count
}

func (l *flowLayout) drawNodes(d *Diagram, r *flowRouter, groupTone []uint8) ([]int, []flowLook) {
	// Short labels read best centred. Once one card holds a real paragraph,
	// every card with details starts at the left.
	left := slices.ContainsFunc(l.nodes, func(n *flowNode) bool { return len(n.details) > 0 && n.lineCount() > 2 })
	shapes, looks := make([]int, len(l.nodes)), l.nodeLooks(groupTone)
	for i, n := range l.nodes {
		x, y, w, h := l.drawnRect(r.nodeBox[i])
		s := ShapeOp{Kind: n.shape, Role: RoleNode, X: x, Y: y, W: w, H: h, Radius: 10}
		if n.table != nil {
			s.DividerY = n.table.headerH
		}
		d.Shapes = append(d.Shapes, s)
		shapes[i] = len(d.Shapes)
		if n.table != nil {
			n.drawTable(d, x, y)
			continue
		}

		tw, th := n.size()
		ty := y + (h-th)/2
		if n.shape == ShapeCylinder {
			ty += flowLid(h) / 2
		}
		align, tx := 0, x+(w-tw)/2
		if left && len(n.details) > 0 {
			align, tx = -1, x+min(12, (w-tw)/2)
			if n.shape == ShapeSubroutine {
				tx = x + (w-tw)/2
			}
		}
		line := func(text string, lw, lh, size float32, bold bool, ink InkKind) {
			lx := tx
			if align == 0 {
				lx = x + (w-lw)/2
			}
			d.Labels = append(d.Labels, LabelOp{
				Text: text, X: lx, Y: ty, W: lw, H: lh, Size: size, Bold: bold, Align: align,
				Role: RoleNode, Ink: Ink{Kind: ink}, Shape: len(d.Shapes),
			})
		}
		line(n.title, n.titleW, n.titleH, flowTitleSize, true, InkText)
		ty += n.titleH + flowDetailGap
		for _, dl := range n.details {
			pitch := flowDetailPitch(dl)
			ty += (pitch - dl.h) / 2
			line(dl.text, dl.w, dl.h, flowDetailSize, false, InkMuted)
			ty += (pitch + dl.h) / 2
		}
	}
	return shapes, looks
}

type flowLabelBox struct{ x0, y0, x1, y1 float32 }

func (b flowLabelBox) hits(o flowLabelBox, pad float32) bool {
	return b.x0 < o.x1+pad && o.x0 < b.x1+pad && b.y0 < o.y1+pad && o.y0 < b.y1+pad
}

// crossedBy reports whether an axis-aligned line passes through the box.
func (b flowLabelBox) crossedBy(p, q [2]float32) bool {
	return min(p[0], q[0]) < b.x1 && max(p[0], q[0]) > b.x0 && min(p[1], q[1]) < b.y1 && max(p[1], q[1]) > b.y0
}

// placeEdgeLabels puts every edge label on the straight piece of its own line
// where it covers the least.
func (l *flowLayout) placeEdgeLabels(d *Diagram, r *flowRouter, paths []int) []flowBlockedLabel {
	box := func(rect flowRect) flowLabelBox {
		x, y, w, h := l.drawnRect(rect)
		return flowLabelBox{x, y, x + w, y + h}
	}
	var solid, frames, titles, placed []flowLabelBox
	for _, rect := range r.nodeBox {
		solid = append(solid, box(rect))
	}
	for gi := range l.groups {
		frames = append(frames, box(r.groupBox[gi]))
		titles = append(titles, box(r.titles[gi]))
	}
	var blocked []flowBlockedLabel
	for ei, e := range l.edges {
		if e.label == "" || paths[ei] < 0 {
			continue
		}
		pts := d.Paths[paths[ei]].Points
		inside := func(gi int) bool {
			return nodeInSubgraph(l.endpointGroup(e.from), gi, l.groups) || nodeInSubgraph(l.endpointGroup(e.to), gi, l.groups)
		}
		cost := func(b flowLabelBox, own int) float32 {
			c := float32(0)
			for _, s := range solid {
				if b.hits(s, 5) {
					c += 1000
				}
			}
			for _, p := range placed {
				if b.hits(p, 4) {
					c += 1000
				}
			}
			for gi := range frames {
				if titles[gi].x1 > titles[gi].x0 && b.hits(titles[gi], 4) {
					c += 400
				}
				f := frames[gi]
				if l.groups[gi].maxRank < 0 || !b.hits(f, 2) {
					continue
				}
				within := b.x0 >= f.x0+2 && b.x1 <= f.x1-2 && b.y0 >= f.y0+2 && b.y1 <= f.y1-2
				if !within {
					c += 90
				} else if !inside(gi) {
					c += 60
				}
			}
			for pi, p := range d.Paths {
				for i := 0; i+1 < len(p.Points); i++ {
					if (pi != paths[ei] || i != own) && b.crossedBy(p.Points[i], p.Points[i+1]) {
						c += 70
						break
					}
				}
			}
			return c
		}
		if sameFlowEndpoint(e.from, e.to) {
			a, b := pts[1], pts[2]
			x, y := (a[0]+b[0])/2, (a[1]+b[1])/2
			if l.horizontal {
				y += e.labelH/2 + 4
			} else {
				x += e.labelW/2 + 6
			}
			placed = append(placed, flowLabelBox{x - e.labelW/2, y - e.labelH/2, x + e.labelW/2, y + e.labelH/2})
			l.addEdgeLabel(d, e, x, y, paths[ei])
			continue
		}
		total := float32(0)
		for i := 0; i+1 < len(pts); i++ {
			_, _, n := segDirLen(pts[i], pts[i+1])
			total += n
		}
		best, bestCost, start := [2]float32{}, float32(math.MaxFloat32), float32(0)
		for i := 0; i+1 < len(pts); i++ {
			ux, uy, n := segDirLen(pts[i], pts[i+1])
			size, base := e.labelW, float32(0)
			if abs32(uy) > abs32(ux) {
				size, base = e.labelH, 12
			}
			// Leave the corners and the arrowhead visible.
			from, to := size/2+10, n-size/2-10
			if i == 0 {
				from += l.markers
			}
			if i+2 == len(pts) {
				to -= 6 + l.markers
			}
			if from > to {
				base += 150 + (from-to)*2
				from, to = (from+to)/2, (from+to)/2
			}
			mid := (from + to) / 2
			half := (to - from) / 2
			tryAt := func(at float32) {
				x, y := pts[i][0]+ux*at, pts[i][1]+uy*at
				b := flowLabelBox{x - e.labelW/2, y - e.labelH/2, x + e.labelW/2, y + e.labelH/2}
				if c := base + 0.1*abs32(start+at-total/2) + cost(b, i); c < bestCost {
					best, bestCost = [2]float32{x, y}, c
				}
			}
			for off := float32(0); off < half; off += 8 {
				tryAt(mid - off)
				if off > 0 {
					tryAt(mid + off)
				}
			}
			tryAt(from)
			if half > 0 {
				tryAt(to)
			}
			start += n
		}
		if bestCost >= 400 {
			v := best[1]
			if l.horizontal {
				v = best[0]
			}
			if l.mirrored {
				v = -v
			}
			blocked = append(blocked, flowBlockedLabel{edge: ei, v: v})
		}
		x, y := best[0], best[1]
		placed = append(placed, flowLabelBox{x - e.labelW/2, y - e.labelH/2, x + e.labelW/2, y + e.labelH/2})
		l.addEdgeLabel(d, e, x, y, paths[ei])
	}
	return blocked
}

func (l *flowLayout) addEdgeLabel(d *Diagram, e flowEdge, x, y float32, path int) {
	d.Labels = append(d.Labels, LabelOp{
		Text: e.label, X: x - e.labelW/2, Y: y - e.labelH/2, W: e.labelW, H: e.labelH,
		Size: flowEdgeLabelSize, Role: RoleEdgeLabel, Pill: true, Ink: Ink{Kind: InkMuted}, Path: path + 1,
	})
}

// flowEdgeGaps opens the lines under labels, and the horizontal one of two
// lines that cross, so a crossing is not mistaken for a junction. It returns
// the open parts of each path as distances along its points.
func flowEdgeGaps(d *Diagram, bundles []int32) [][][2]float32 {
	const gap, corner = 5, 4
	gaps := make([][][2]float32, len(d.Paths))
	for pi, p := range d.Paths {
		start := float32(0)
		for i := 0; i+1 < len(p.Points); i++ {
			a, b := p.Points[i], p.Points[i+1]
			ux, uy, n := segDirLen(a, b)
			for _, lb := range d.Labels {
				if lb.Role != RoleEdgeLabel {
					continue
				}
				box := flowLabelBox{lb.X - 2, lb.Y, lb.X + lb.W + 2, lb.Y + lb.H}
				if !box.crossedBy(a, b) {
					continue
				}
				lo, hi := (box.x0-a[0])*ux, (box.x1-a[0])*ux
				if abs32(uy) > abs32(ux) {
					lo, hi = (box.y0-a[1])*uy, (box.y1-a[1])*uy
				}
				gaps[pi] = append(gaps[pi], [2]float32{start + min(lo, hi), start + max(lo, hi)})
			}
			if abs32(ux) > abs32(uy) {
				lo, hi := min(a[0], b[0])+corner, max(a[0], b[0])-corner
				for qi, q := range d.Paths {
					if bundles[qi] == bundles[pi] {
						continue
					}
					for k := 0; k+1 < len(q.Points); k++ {
						c, e := q.Points[k], q.Points[k+1]
						if abs32(c[0]-e[0]) > 0.5 || c[0] < lo || c[0] > hi {
							continue
						}
						if a[1] > min(c[1], e[1])+corner && a[1] < max(c[1], e[1])-corner {
							at := start + (c[0]-a[0])*ux
							gaps[pi] = append(gaps[pi], [2]float32{at - gap, at + gap})
						}
					}
				}
			}
			start += n
		}
	}
	return gaps
}
