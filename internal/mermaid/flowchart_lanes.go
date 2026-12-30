package mermaid

import (
	"math"
	"slices"
)

// flowSegment is one straight piece of a routed edge. Its position is the
// coordinate shared by both ends; lo and hi are its extent along the line.
type flowSegment struct {
	edge, index    int
	pos            float32
	gridLo, gridHi float32 // extent as routed
	lo, hi         float32 // current extent
}

// flowTrack is the unit that moves sideways: one segment, or the segments of
// edges that have merged.
type flowTrack struct {
	segs     []flowSegment
	want     float32 // position as routed
	pos      float32
	min, max float32
	half     float32 // half the width of a label sitting on the track
}

// flowCrowd reports lines that do not fit between their neighbours.
type flowCrowd struct {
	alongV bool // the lines run along the flow
	pos    float32
	lo, hi float32
	need   float32
}

// nudge moves edges that were routed over the same grid line into parallel
// lanes. It reports the places without enough room for that.
func (r *flowRouter) nudge() []flowCrowd {
	for i := range r.routes {
		r.routes[i].pts = slices.Clone(r.routes[i].grid)
	}
	crowded := r.nudgeAxis(true)
	return append(crowded, r.nudgeAxis(false)...)
}

func (r *flowRouter) nudgeAxis(alongV bool) []flowCrowd {
	tracks := r.tracks(alongV)
	r.boundTracks(tracks, alongV)
	vertical := alongV != r.horizontal
	r.reserveLabels(tracks, vertical)
	tracks = r.orderTracks(tracks, alongV)

	type rule struct {
		a, b int
		gap  float32
	}
	var rules []rule
	touches := make([][]int, len(tracks))
	for i := range tracks {
		for j := i + 1; j < len(tracks); j++ {
			a, b := &tracks[i], &tracks[j]
			if b.want-a.want > 12*flowLane || a.min == a.max && b.min == b.max || !tracksOverlap(a, b) {
				continue
			}
			touches[i] = append(touches[i], len(rules))
			touches[j] = append(touches[j], len(rules))
			labelGap := max(a.half, b.half)
			if !vertical {
				// Labels on parallel horizontal lines stack vertically.
				labelGap = a.half + b.half
			}
			rules = append(rules, rule{i, j, max(flowLane, labelGap, r.markers)})
		}
	}
	solve := func() {
		for i := range tracks {
			t := &tracks[i]
			t.pos = min(max(t.want, t.min), t.max)
		}
		for range 120 {
			moved := float32(0)
			for _, c := range rules {
				a, b := &tracks[c.a], &tracks[c.b]
				lack := c.gap - (b.pos - a.pos)
				if lack <= 0.05 {
					continue
				}
				left, right := a.pos-a.min, b.max-b.pos
				push := min(max(lack/2, lack-right), left)
				a.pos -= push
				b.pos += min(lack-push, right)
				moved = max(moved, lack)
			}
			if moved < 0.1 {
				return
			}
		}
	}
	solve()
	var crowded []flowCrowd
	shrunk := make([]bool, len(rules))
	for attempt := range 5 {
		tight := false
		clear(shrunk)
		for _, c := range rules {
			a, b := tracks[c.a], tracks[c.b]
			lack := c.gap - (b.pos - a.pos)
			if lack < 1 {
				continue
			}
			tight = true
			if attempt == 0 {
				lo, hi := a.extent()
				blo, bhi := b.extent()
				crowded = append(crowded, flowCrowd{alongV, (a.pos + b.pos) / 2, max(lo, blo), min(hi, bhi), lack})
			}
			// Everything pressed against this pair shares the shortage.
			for _, list := range [2][]int{touches[c.a], touches[c.b]} {
				for _, k := range list {
					if !shrunk[k] {
						shrunk[k] = true
						rules[k].gap = max(3, rules[k].gap*0.8)
					}
				}
			}
		}
		if !tight {
			break
		}
		solve()
	}
	axis := 1
	if alongV {
		axis = 0
	}
	for _, t := range tracks {
		for _, s := range t.segs {
			pts := r.routes[s.edge].pts
			pts[s.index][axis], pts[s.index+1][axis] = t.pos, t.pos
		}
	}
	return crowded
}

// reserveLabels makes room beside lines that will carry their edge's label:
// half the label width beside vertical lines, and half the label height beside
// horizontal lines so parallel horizontal labels do not stack on top of each
// other.
func (r *flowRouter) reserveLabels(tracks []flowTrack, vertical bool) {
	for ti := range tracks {
		t := &tracks[ti]
		for _, s := range t.segs {
			e := r.edges[s.edge]
			if e.label == "" {
				continue
			}
			grid := r.routes[s.edge].grid
			carries := true
			for i := range len(grid) - 1 {
				_, _, n := segDirLen(grid[i], grid[i+1])
				// Whether another piece suits the label better.
				otherAxis := (i-s.index)%2 != 0
				if vertical {
					if otherAxis && n > e.labelW+36 || !otherAxis && i != s.index && n > s.gridHi-s.gridLo {
						carries = false
					}
				} else {
					if !otherAxis && i != s.index && n > s.gridHi-s.gridLo || otherAxis && s.gridHi-s.gridLo < e.labelW+20 && n > e.labelH+36 {
						carries = false
					}
				}
			}
			if carries {
				if vertical {
					t.half = max(t.half, e.labelW/2+4)
				} else {
					t.half = max(t.half, e.labelH/2+2)
				}
			}
		}
	}
}

func (t *flowTrack) extent() (lo, hi float32) {
	lo, hi = t.segs[0].lo, t.segs[0].hi
	for _, s := range t.segs[1:] {
		lo, hi = min(lo, s.lo), max(hi, s.hi)
	}
	return lo, hi
}

// tracksOverlap reports whether two tracks run beside each other. Segments of
// one edge never do: they are its own bends.
func tracksOverlap(a, b *flowTrack) bool {
	_, _, ok := overlappingSegments(a, b)
	return ok
}

func overlappingSegments(a, b *flowTrack) (sa, sb flowSegment, ok bool) {
	const near = 5
	for _, sa := range a.segs {
		for _, sb := range b.segs {
			if sa.edge != sb.edge && sa.lo < sb.hi+near && sb.lo < sa.hi+near {
				return sa, sb, true
			}
		}
	}
	return sa, sb, false
}

// tracks collects the segments of one orientation and joins those of merged
// edges where they coincide.
func (r *flowRouter) tracks(alongV bool) []flowTrack {
	axis, along := 1, 0
	if alongV {
		axis, along = 0, 1
	}
	var tracks []flowTrack
	for ei := range r.routes {
		rt := &r.routes[ei]
		for i := 0; i+1 < len(rt.grid); i++ {
			a, b := rt.grid[i], rt.grid[i+1]
			if (abs32(a[0]-b[0]) < abs32(a[1]-b[1])) != alongV {
				continue
			}
			p, q := rt.pts[i][along], rt.pts[i+1][along]
			seg := flowSegment{
				edge: ei, index: i, pos: a[axis],
				gridLo: min(a[along], b[along]), gridHi: max(a[along], b[along]),
				lo: min(p, q), hi: max(p, q),
			}
			joined := -1
			for ti := 0; ti < len(tracks); ti++ {
				t := &tracks[ti]
				if t.want != seg.pos || r.bundles[t.segs[0].edge] != r.bundles[ei] {
					continue
				}
				if !slices.ContainsFunc(t.segs, func(s flowSegment) bool {
					return s.gridLo <= seg.gridHi+0.5 && seg.gridLo <= s.gridHi+0.5
				}) {
					continue
				}
				if joined < 0 {
					t.segs = append(t.segs, seg)
					joined = ti
					continue
				}
				// The new segment bridges two tracks.
				tracks[joined].segs = append(tracks[joined].segs, t.segs...)
				tracks = slices.Delete(tracks, ti, ti+1)
				ti--
			}
			if joined < 0 {
				tracks = append(tracks, flowTrack{segs: []flowSegment{seg}, want: seg.pos})
			}
		}
	}
	return tracks
}

type flowAttachment struct {
	ep   flowEndpoint
	side flowSide
}

// attachments returns the boxes a segment ends at.
func (r *flowRouter) attachments(s flowSegment) []flowAttachment {
	var out []flowAttachment
	grid := r.routes[s.edge].grid
	e := r.edges[s.edge]
	side := func(from, to [2]float32) flowSide {
		switch {
		case abs32(to[0]-from[0]) > abs32(to[1]-from[1]) && to[0] > from[0]:
			return sideRight
		case abs32(to[0]-from[0]) > abs32(to[1]-from[1]):
			return sideLeft
		case to[1] > from[1]:
			return sideDown
		}
		return sideUp
	}
	if s.index == 0 {
		out = append(out, flowAttachment{e.from, side(grid[0], grid[1])})
	}
	if n := len(grid); s.index == n-2 {
		out = append(out, flowAttachment{e.to, side(grid[n-1], grid[n-2])})
	}
	return out
}

// boundTracks limits every track to the free space around it, and to the part
// of a box's side it is attached to.
func (r *flowRouter) boundTracks(tracks []flowTrack, alongV bool) {
	across := func(b flowRect) (lo, hi, from, to float32) {
		if alongV {
			return b.u0, b.u1, b.v0, b.v1
		}
		return b.v0, b.v1, b.u0, b.u1
	}
	ports := map[flowAttachment][]int{}
	for ti := range tracks {
		t := &tracks[ti]
		t.min, t.max = -math.MaxFloat32, math.MaxFloat32
		avoid := func(lo, hi, clear float32) {
			switch {
			case t.want <= lo:
				t.max = min(t.max, max(lo-clear, t.want))
			case t.want >= hi:
				t.min = max(t.min, min(hi+clear, t.want))
			}
		}
		for _, s := range t.segs {
			attached := r.attachments(s)
			isAttached := func(ep flowEndpoint) bool {
				return slices.ContainsFunc(attached, func(a flowAttachment) bool { return sameFlowEndpoint(a.ep, ep) })
			}
			for ni, box := range r.solid {
				lo, hi, from, to := across(box)
				if s.lo < to+flowFrameGap && from < s.hi+flowFrameGap && !isAttached(flowEndpoint{index: ni}) {
					clear := flowClearance
					// The bend next to an end leaves room for the marker there.
					if e := r.edges[s.edge]; s.index == 1 && e.from.index == ni && !e.from.isSubgraph ||
						s.index == len(r.routes[s.edge].grid)-3 && e.to.index == ni && !e.to.isSubgraph {
						clear += r.markers
					}
					avoid(lo, hi, clear)
				}
			}
			for gi, g := range r.groups {
				if g.maxRank < 0 {
					continue
				}
				lo, hi, from, to := across(r.titles[gi])
				if hi > lo && s.lo < to && from < s.hi {
					avoid(lo, hi, flowFrameGap)
				}
				lo, hi, from, to = across(r.groupBox[gi])
				if s.lo < to && from < s.hi && !isAttached(flowEndpoint{isSubgraph: true, index: gi}) {
					avoid(lo, lo, flowFrameGap)
					avoid(hi, hi, flowFrameGap)
				}
			}
			for _, a := range attached {
				lo, hi := r.laneRange(a)
				t.min, t.max = max(t.min, lo), min(t.max, hi)
				if list := ports[a]; len(list) == 0 || list[len(list)-1] != ti {
					ports[a] = append(ports[a], ti)
				}
			}
		}
		if t.min > t.max {
			mid := (t.min + t.max) / 2
			t.min, t.max = mid, mid
		}
	}
	// A side too short for separate ports sends its edges through the middle.
	for a, list := range ports {
		lo, hi := r.laneRange(a)
		if len(list) < 2 || (hi-lo)/float32(len(list)-1) >= flowMinPort {
			continue
		}
		mid := (lo + hi) / 2
		for _, ti := range list {
			if t := &tracks[ti]; t.min <= mid && mid <= t.max {
				t.min, t.max = mid, mid
			}
		}
	}
}

// flowMinPort is the least space between two edges on the side of a box.
const flowMinPort float32 = 6

// orderTracks sorts the tracks across their direction. Tracks routed over the
// same line are ordered so that they do not cross where they part.
func (r *flowRouter) orderTracks(tracks []flowTrack, alongV bool) []flowTrack {
	slices.SortStableFunc(tracks, func(a, b flowTrack) int {
		switch {
		case a.want < b.want:
			return -1
		case a.want > b.want:
			return 1
		}
		return 0
	})
	out := make([]flowTrack, 0, len(tracks))
	for start := 0; start < len(tracks); {
		end := start + 1
		for end < len(tracks) && tracks[end].want == tracks[start].want {
			end++
		}
		same := tracks[start:end]
		start = end
		// Take the first track that no remaining one has to precede.
		after := make([][]bool, len(same)) // after[i][j]: i comes after j
		for i := range same {
			after[i] = make([]bool, len(same))
		}
		for i := range same {
			for j := i + 1; j < len(same); j++ {
				sa, sb, ok := overlappingSegments(&same[i], &same[j])
				if !ok {
					continue
				}
				switch s := r.compareSegments(sa, sb, alongV); {
				case s < 0:
					after[j][i] = true
				case s > 0:
					after[i][j] = true
				}
			}
		}
		used := make([]bool, len(same))
		for range same {
			pick := -1
			for i := range same {
				if used[i] {
					continue
				}
				if pick < 0 {
					pick = i // breaks a cycle of preferences
				}
				free := true
				for j := range same {
					free = free && (used[j] || !after[i][j])
				}
				if free {
					pick = i
					break
				}
			}
			used[pick] = true
			out = append(out, same[pick])
		}
	}
	return out
}

// compareSegments decides the order of two segments on one grid line by
// following both edges to where they part: the edge that turns left there has
// to run on the left. It returns -1 when a belongs at the smaller coordinate.
func (r *flowRouter) compareSegments(a, b flowSegment, alongV bool) int {
	toLower := r.partingSide(a, b, true)
	if toLower != 0 {
		// Seen while travelling up, left is towards smaller u; while
		// travelling left, it is towards larger v.
		if alongV {
			return toLower
		}
		return -toLower
	}
	toUpper := r.partingSide(a, b, false)
	if alongV {
		return -toUpper
	}
	return toUpper
}

// partingSide walks away from both segments towards the lower or upper end of
// their line. It returns -1 if a leaves to the left of b, and 1 for the right.
func (r *flowRouter) partingSide(a, b flowSegment, lower bool) int {
	pa, ia, da := r.walk(a, lower)
	pb, ib, db := r.walk(b, lower)
	for {
		// Both walkers head the same way along the same line.
		ca, cb := pa[ia], pb[ib]
		heading := [2]float32{ca[0] - pa[ia-da][0], ca[1] - pa[ia-da][1]}
		turn := func(p [][2]float32, i, d int) (side int, ends bool) {
			if i+d < 0 || i+d >= len(p) {
				return 0, true
			}
			cross := heading[0]*(p[i+d][1]-p[i][1]) - heading[1]*(p[i+d][0]-p[i][0])
			if cross < 0 {
				return -1, false
			}
			return 1, false
		}
		ta, enda := turn(pa, ia, da)
		tb, endb := turn(pb, ib, db)
		ahead := (cb[0]-ca[0])*heading[0] + (cb[1]-ca[1])*heading[1]
		switch {
		case ahead > 0.5: // a stops or turns first, b goes on
			return ta
		case ahead < -0.5:
			return -tb
		case ta != tb:
			if ta < tb {
				return -1
			}
			return 1
		case enda || endb:
			return 0
		}
		ia += da
		ib += db
	}
}

// walk returns an edge's points and the index of the segment's lower or upper
// end, with the step that continues past it.
func (r *flowRouter) walk(s flowSegment, lower bool) (pts [][2]float32, i, step int) {
	pts = r.routes[s.edge].grid
	a, b := pts[s.index], pts[s.index+1]
	if (a[0]+a[1] < b[0]+b[1]) == lower {
		return pts, s.index, -1
	}
	return pts, s.index + 1, 1
}

// widen asks for more room where lanes or labels did not fit, and reports
// whether another round is worthwhile.
func (l *flowLayout) widen(crowded []flowCrowd, labels []flowBlockedLabel) bool {
	changed := false
	rank := make([]float32, len(l.ranks))
	pair := map[[2]int]float32{}
	for _, c := range crowded {
		if !c.alongV {
			for k := range len(l.ranks) - 1 {
				if c.pos > l.rowBot[k] && c.pos < l.rowTop[k+1] {
					rank[k] += c.need
				}
			}
			continue
		}
		// Of the ranks these lines pass, the narrowest gutter is the one
		// that holds them back.
		var keys [][2]int
		narrow := float32(math.MaxFloat32)
		for k, row := range l.ranks {
			if l.rowBot[k] < c.lo || l.rowTop[k] > c.hi {
				continue
			}
			var prev, next *flowLayoutItem
			prevIdx, nextIdx := -1, -1
			for ri, ii := range row {
				it := l.items[ii]
				switch {
				case it.node == nil && l.markers == 0:
					// The markers of lines side by side need room of their own,
					// so there the lanes count as well.
				case it.crossPos < c.pos && (prev == nil || it.crossPos > prev.crossPos):
					prev, prevIdx = it, ri
				case it.crossPos >= c.pos && (next == nil || it.crossPos < next.crossPos):
					next, nextIdx = it, ri
				}
			}
			if prev == nil || next == nil {
				continue
			}
			if w := next.x - prev.x - prev.w; w < narrow {
				narrow = w
				keys = keys[:0]
				if !l.compact && prevIdx >= 0 && nextIdx > prevIdx {
					// When dummy lane items sit between prev and next, place()
					// queries the consecutive sibling gaps across those lanes
					// rather than the direct (prev, next) pair.
					for m := prevIdx; m < nextIdx; m++ {
						a, b := l.siblings(l.items[row[m]], l.items[row[m+1]])
						keys = append(keys, [2]int{min(a, b), max(a, b)})
					}
				} else {
					a, b := l.siblings(prev, next)
					keys = append(keys, [2]int{min(a, b), max(a, b)})
				}
			}
		}
		if narrow < math.MaxFloat32 && len(keys) > 0 {
			share := c.need / float32(len(keys))
			for _, key := range keys {
				pair[key] += share
			}
		}
	}
	for _, bl := range labels {
		e := l.edges[bl.edge]
		k := -1
		for r := range len(l.ranks) - 1 {
			if bl.v >= l.rowBot[r]-12 && bl.v <= l.rowTop[r+1]+12 {
				k = r
				break
			}
		}
		if k < 0 {
			_, hi := l.endpointRanks(e.from)
			lo, _ := l.endpointRanks(e.to)
			first, last := min(hi, lo), max(hi, lo)-1
			if last >= len(l.ranks)-1 {
				last = len(l.ranks) - 2
			}
			if first <= last && first >= 0 {
				bestDist := float32(math.MaxFloat32)
				for r := first; r <= last; r++ {
					mid := (l.rowBot[r] + l.rowTop[r+1]) / 2
					if dist := abs32(bl.v - mid); dist < bestDist {
						bestDist, k = dist, r
					}
				}
			} else if first >= 0 && first < len(l.ranks)-1 {
				k = first
			}
		}
		if k >= 0 && k < len(l.ranks)-1 {
			need := e.labelH + 14
			if l.horizontal {
				need = e.labelW + 16
			}
			rank[k] = max(rank[k], need)
		}
	}
	for k, need := range rank {
		if need > 1 {
			l.extraRank[k] += min(need, 8*flowLane)
			changed = true
		}
	}
	for key, need := range pair {
		if need > 1 {
			l.extraPair[key] += min(need, 6*flowLane)
			changed = true
		}
	}
	return changed
}
