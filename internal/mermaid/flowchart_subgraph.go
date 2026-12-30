package mermaid

import (
	"cmp"
	"math"
	"slices"
)

// A child box or layout item in its parent's coordinate system. Only the
// cross coordinate x may move: edge routing relies on the global rank channels.
type flowBox struct {
	id         int // item index, or len(items) + subgraph index
	x, y, w, h float32
	shift      float32
}

// packGroups reserves space for complete sibling rectangles before their edges
// are routed. Different ranks can contain different numbers of descendants, so
// a gap between adjacent nodes in one rank cannot separate the enclosing boxes.
func (l *flowLayout) packGroups() {
	// The root has subgraph index -1. Offset indices by one to include it.
	children := make([][]*flowBox, len(l.groups)+1)
	for _, it := range l.items {
		if it.node != nil || !l.compact {
			children[it.subgraph+1] = append(children[it.subgraph+1], &it.flowBox)
		}
	}
	links := l.boxLinks()
	padU0, padU1, padV0, padV1 := l.groupPads()
	hasGroup := make([]bool, len(children))
	for i := len(l.groups) - 1; i >= 0; i-- {
		members := children[i+1]
		if len(members) == 0 {
			continue
		}
		if l.compact {
			l.pullTogether(members, links[i+1], 0)
		} else if hasGroup[i+1] {
			l.separateBoxes(members)
		}
		sg := l.groups[i]
		first := members[0]
		left, top, right, bottom := first.x, first.y, first.x+first.w, first.y+first.h
		for _, b := range members[1:] {
			left, top = min(left, b.x), min(top, b.y)
			right, bottom = max(right, b.x+b.w), max(bottom, b.y+b.h)
		}
		sg.flowBox = flowBox{
			id: len(l.items) + i,
			x:  left - padU0,
			y:  top - padV0,
			w:  max(right-left, sg.minLength(!l.horizontal)) + padU0 + padU1,
			h:  max(bottom-top, sg.minLength(l.horizontal)) + padV0 + padV1,
		}
		parent := sg.parent + 1
		children[parent] = append(children[parent], &sg.flowBox)
		hasGroup[parent] = true
	}
	if l.compact {
		l.pullTogether(children[0], links[0], flowTargetW-2*flowOuterPad-4*flowLane)
	} else if hasGroup[0] {
		l.separateBoxes(children[0])
	}
	// Propagate each frame's total displacement to its descendants once.
	for _, sg := range l.groups {
		if sg.parent >= 0 {
			sg.move(l.groups[sg.parent].shift)
		}
	}
	for _, it := range l.items {
		if it.subgraph >= 0 {
			it.move(l.groups[it.subgraph].shift)
		}
		it.crossPos += it.shift
	}
}

// flowBoxLink is an edge seen from the subgraph around both of its ends: it
// joins two child boxes there, at the nodes a and b inside them.
type flowBoxLink struct {
	boxA, boxB int
	a, b       flowEndpoint
	weight     float32
}

// boxLinks lists the edges by the subgraph that holds both ends, offset by one
// for the root. It is only needed for compact layouts.
func (l *flowLayout) boxLinks() [][]flowBoxLink {
	links := make([][]flowBoxLink, len(l.groups)+1)
	if !l.compact {
		return links
	}
	for _, e := range l.edges {
		if flowEndpointsOverlap(e.from, e.to, l.nodes, l.groups) || !l.endpointReady(e.from) || !l.endpointReady(e.to) {
			continue
		}
		common := l.commonGroup(l.endpointGroup(e.from), l.endpointGroup(e.to))
		lift := func(ep flowEndpoint) int {
			id := ep.index
			if ep.isSubgraph {
				id += len(l.items)
			}
			for si := l.endpointGroup(ep); si != common; si = l.groups[si].parent {
				id = len(l.items) + si
			}
			return id
		}
		loA, hiA := l.endpointRanks(e.from)
		loB, hiB := l.endpointRanks(e.to)
		span := max(loB-hiA, loA-hiB, 1)
		links[common+1] = append(links[common+1], flowBoxLink{lift(e.from), lift(e.to), e.from, e.to, 1 / float32(span)})
	}
	return links
}

// pullTogether packs boxes as closely as those beside each other allow, and
// then lines them up with the boxes they are linked to. Boxes at different
// heights may share a column. It uses up to width when there is that much.
func (l *flowLayout) pullTogether(boxes []*flowBox, links []flowBoxLink, width float32) {
	slices.SortStableFunc(boxes, func(a, b *flowBox) int {
		return cmp.Compare(a.x+a.w/2, b.x+b.w/2)
	})
	beside := func(a, b *flowBox) bool { return a.y < b.y+b.h && b.y < a.y+a.h }
	to := make(map[int]float32, len(boxes)) // new position by id
	at := make(map[int]*flowBox, len(boxes))
	for i, box := range boxes {
		x := float32(0)
		for _, prev := range boxes[:i] {
			if beside(prev, box) {
				x = max(x, to[prev.id]+prev.w+l.siblingGap(prev.id, box.id))
			}
		}
		to[box.id], at[box.id] = x, box
		width = max(width, x+box.w)
	}
	// Where the end of a link sits inside its box does not change.
	offset := func(ep flowEndpoint, box int) float32 {
		inner := &l.items[ep.index].flowBox
		if ep.isSubgraph {
			inner = &l.groups[ep.index].flowBox
		}
		x := inner.x + inner.w/2
		for si := l.endpointGroup(ep); si >= 0 && inner.id != box; si = l.groups[si].parent {
			if inner = &l.groups[si].flowBox; inner.id != box {
				x += inner.shift
			}
		}
		return x - at[box].x
	}
	type pull struct {
		other              int
		mine, their, force float32
	}
	pulls := map[int][]pull{}
	for _, k := range links {
		a, b := offset(k.a, k.boxA), offset(k.b, k.boxB)
		pulls[k.boxA] = append(pulls[k.boxA], pull{k.boxB, a, b, k.weight})
		pulls[k.boxB] = append(pulls[k.boxB], pull{k.boxA, b, a, k.weight})
	}
	for range 12 {
		for i, box := range boxes {
			var sum, force float32
			for _, p := range pulls[box.id] {
				sum += (to[p.other] + p.their - p.mine) * p.force
				force += p.force
			}
			if force == 0 {
				continue
			}
			lo, hi := float32(0), width-box.w
			for _, prev := range boxes[:i] {
				if beside(prev, box) {
					lo = max(lo, to[prev.id]+prev.w+l.siblingGap(prev.id, box.id))
				}
			}
			for _, next := range boxes[i+1:] {
				if beside(next, box) {
					hi = min(hi, to[next.id]-box.w-l.siblingGap(box.id, next.id))
				}
			}
			to[box.id] = max(lo, min(sum/force, hi))
		}
	}
	for _, box := range boxes {
		box.move(to[box.id] - box.x)
	}
}

func (b *flowBox) move(delta float32) {
	b.shift += delta
	b.x += delta
}

func (l *flowLayout) separateBoxes(boxes []*flowBox) {
	if len(boxes) < 2 {
		return
	}
	slices.SortStableFunc(boxes, func(a, b *flowBox) int {
		return cmp.Compare(a.x+a.w/2, b.x+b.w/2)
	})
	// Partition the primary axis at box boundaries. In each interval only
	// the last box placed constrains the next one in cross order.
	var stops []float32
	for _, box := range boxes {
		stops = append(stops, box.y, box.y+box.h)
	}
	slices.Sort(stops)
	stops = slices.Compact(stops)
	type span struct{ begin, end int }
	spans := make([]span, len(boxes))
	for i, box := range boxes {
		begin, _ := slices.BinarySearch(stops, box.y)
		end, _ := slices.BinarySearch(stops, box.y+box.h)
		spans[i] = span{begin, max(end, begin+1)}
	}

	// Averaging the two feasible placements shares the displacement
	// between neighbours and preserves every separation constraint.
	shift := make([]float32, len(boxes))
	pack := func(reverse bool) {
		type limit struct {
			pos float32
			box int
		}
		limits := make([]limit, len(stops))
		for i := range limits {
			limits[i] = limit{-math.MaxFloat32, -1}
		}
		for j := range boxes {
			i := j
			if reverse {
				i = len(boxes) - 1 - j
			}
			box := boxes[i]
			start := box.x
			if reverse {
				start = -start - box.w
			}
			pos := start
			occupied := limits[spans[i].begin:spans[i].end]
			for _, lim := range occupied {
				if lim.box >= 0 {
					pos = max(pos, lim.pos+l.siblingGap(lim.box, box.id))
				}
			}
			for k := range occupied {
				occupied[k] = limit{pos + box.w, box.id}
			}
			delta := (pos - start) / 2
			if reverse {
				delta = -delta
			}
			shift[i] += delta
		}
	}
	pack(false)
	pack(true)
	for i, box := range boxes {
		box.move(shift[i])
	}
}
