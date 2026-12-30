package mermaid

import (
	"container/heap"
	"math"
	"slices"
)

type detourRect struct {
	x0, y0, x1, y1 float32
}

func (r detourRect) hitPt(x, y float32) bool {
	return x > r.x0 && x < r.x1 && y > r.y0 && y < r.y1
}

// segHits reports whether the open interior of segment a->b intersects the
// open interior of rectangle r, using exact Liang-Barsky clipping.
func (r detourRect) segHits(a, b [2]float32) bool {
	dx, dy := b[0]-a[0], b[1]-a[1]
	t0, t1 := float32(1e-4), float32(1-1e-4)
	clip := func(p, q float32) bool {
		if p == 0 {
			return q > 0
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return false
			}
			if t > t0 {
				t0 = t
			}
		} else {
			if t < t0 {
				return false
			}
			if t < t1 {
				t1 = t
			}
		}
		return true
	}
	return clip(-dx, a[0]-r.x0) &&
		clip(dx, r.x1-a[0]) &&
		clip(-dy, a[1]-r.y0) &&
		clip(dy, r.y1-a[1]) &&
		t0 < t1
}

func cubicHitsRects(p0, p1, p2, p3 [2]float32, rects []detourRect) bool {
	const steps = 18
	prev := p0
	for i := 1; i <= steps; i++ {
		pt := evalCubicPt(p0, p1, p2, p3, float32(i)/steps)
		for _, r := range rects {
			if r.segHits(prev, pt) {
				return true
			}
		}
		prev = pt
	}
	return false
}

func polyHitsCount(pts [][2]float32, rects []detourRect) int {
	hits := 0
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		for _, r := range rects {
			if r.segHits(a, b) {
				hits++
			}
		}
	}
	return hits
}

func polyLength(pts [][2]float32) float32 {
	var total float32
	for i := 0; i < len(pts)-1; i++ {
		dx := pts[i+1][0] - pts[i][0]
		dy := pts[i+1][1] - pts[i][1]
		total += float32(math.Hypot(float64(dx), float64(dy)))
	}
	return total
}

func sampleEdgeSegments(verbs []PathVerb) [][2][2]float32 {
	var segs [][2][2]float32
	var cur [2]float32
	for _, v := range verbs {
		switch v.Op {
		case 'M':
			cur = v.P[0]
		case 'L':
			segs = append(segs, [2][2]float32{cur, v.P[0]})
			cur = v.P[0]
		case 'C':
			p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
			prev := p0
			for s := 1; s <= 10; s++ {
				pt := evalCubicPt(p0, p1, p2, p3, float32(s)/10)
				segs = append(segs, [2][2]float32{prev, pt})
				prev = pt
			}
			cur = p3
		}
	}
	return segs
}

// pickClearPort picks an attachment point on one side of r (0=right, 1=left, 2=top, 3=bottom)
// that stays clear of already-used ports on that same side.
func pickClearPort(r detourRect, side int, used [][2]float32) [2]float32 {
	var isVert bool
	var fixed, lo, hi float32
	switch side {
	case 0: // right
		isVert, fixed, lo, hi = true, r.x1, r.y0, r.y1
	case 1: // left
		isVert, fixed, lo, hi = true, r.x0, r.y0, r.y1
	case 2: // top
		isVert, fixed, lo, hi = false, r.y0, r.x0, r.x1
	default: // bottom
		isVert, fixed, lo, hi = false, r.y1, r.x0, r.x1
	}
	span := hi - lo
	mid := (lo + hi) / 2
	margin := min(float32(14), span*0.20)
	cLo, cHi := lo+margin, hi-margin
	if cLo > cHi {
		cLo, cHi = mid, mid
	}
	var taken []float32
	for _, p := range used {
		if isVert {
			if abs32(p[0]-fixed) < 4 && p[1] >= lo-2 && p[1] <= hi+2 {
				taken = append(taken, p[1])
			}
		} else {
			if abs32(p[1]-fixed) < 4 && p[0] >= lo-2 && p[0] <= hi+2 {
				taken = append(taken, p[0])
			}
		}
	}
	toPt := func(pos float32) [2]float32 {
		if isVert {
			return [2]float32{fixed, pos}
		}
		return [2]float32{pos, fixed}
	}
	if len(taken) == 0 || cHi-cLo < 4 {
		return toPt(mid)
	}
	step := min(float32(16), max(float32(9), (cHi-cLo)/2))
	minSep := min(float32(11), step-1)
	isFree := func(pos float32) bool {
		for _, t := range taken {
			if abs32(pos-t) < minSep {
				return false
			}
		}
		return true
	}
	if isFree(mid) {
		return toPt(mid)
	}
	for k := 1; k <= 8; k++ {
		off := float32(k) * step
		for _, cand := range []float32{mid - off, mid + off} {
			if cand < cLo {
				cand = cLo
			} else if cand > cHi {
				cand = cHi
			}
			if isFree(cand) {
				return toPt(cand)
			}
		}
	}
	// Fallback: maximize minimum distance to taken ports inside [cLo, cHi].
	bestPos := mid
	bestMinDist := float32(-1)
	for i := 0; i <= 12; i++ {
		pos := cLo + (cHi-cLo)*float32(i)/12
		md := float32(1e9)
		for _, t := range taken {
			md = min(md, abs32(pos-t))
		}
		if md > bestMinDist {
			bestMinDist = md
			bestPos = pos
		}
	}
	return toPt(bestPos)
}

// routedDetour describes a smooth rounded-corner detour route around blocking cards.
type routedDetour struct {
	pts    [][2]float32
	p0, p3 [2]float32
	uStart [2]float32 // unit direction pointing INTO source card
	uEnd   [2]float32 // unit direction pointing INTO target card
	trunkA [2]float32 // main clear corridor segment start
	trunkB [2]float32 // main clear corridor segment end
}

// findObstacleFreeDetour computes an orthogonal rounded-corner detour around
// hardObs (cards, boundary/namespace titles, self-loops) while avoiding laneObs
// (earlier detour trunks) and already-used card ports.
// Hard card crossings strictly dominate wire crossings: a route never crosses a
// card just to avoid crossing another detour lane.
func findObstacleFreeDetour(a, b detourRect, hardObs, laneObs []detourRect, usedPorts [][2]float32, lanePad float32) routedDetour {
	aR := pickClearPort(a, 0, usedPorts)
	aL := pickClearPort(a, 1, usedPorts)
	aT := pickClearPort(a, 2, usedPorts)
	aB := pickClearPort(a, 3, usedPorts)

	bR := pickClearPort(b, 0, usedPorts)
	bL := pickClearPort(b, 1, usedPorts)
	bT := pickClearPort(b, 2, usedPorts)
	bB := pickClearPort(b, 3, usedPorts)

	allObs := make([]detourRect, 0, len(hardObs)+len(laneObs))
	allObs = append(allObs, hardObs...)
	allObs = append(allObs, laneObs...)

	// Include shrunk interiors of source and target cards in hard-obstacle checks
	// so candidates that shoot straight back through a or b are always rejected.
	hardWithSelf := make([]detourRect, 0, len(hardObs)+2)
	hardWithSelf = append(hardWithSelf, hardObs...)
	if a.x1-a.x0 > 4 && a.y1-a.y0 > 4 {
		hardWithSelf = append(hardWithSelf, detourRect{a.x0 + 2, a.y0 + 2, a.x1 - 2, a.y1 - 2})
	}
	if b.x1-b.x0 > 4 && b.y1-b.y0 > 4 {
		hardWithSelf = append(hardWithSelf, detourRect{b.x0 + 2, b.y0 + 2, b.x1 - 2, b.y1 - 2})
	}

	// 1. Right vertical corridor: expand past all obstacles in vertical span.
	rx := max(a.x1, b.x1) + lanePad
	yLo, yHi := min(min(aR[1], bR[1]), min(aL[1], bL[1]))-14, max(max(aR[1], bR[1]), max(aL[1], bL[1]))+14
	for range 24 {
		moved := false
		for _, ob := range allObs {
			if ob.y1 > yLo && ob.y0 < yHi && ob.x0 < rx+10 && ob.x1 > min(a.x1, b.x1)-4 {
				if ob.x1+lanePad > rx {
					rx = ob.x1 + lanePad
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}

	// 2. Left vertical corridor.
	lx := min(a.x0, b.x0) - lanePad
	for range 24 {
		moved := false
		for _, ob := range allObs {
			if ob.y1 > yLo && ob.y0 < yHi && ob.x1 > lx-10 && ob.x0 < max(a.x0, b.x0)+4 {
				if ob.x0-lanePad < lx {
					lx = ob.x0 - lanePad
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}

	// 3. Top horizontal corridor.
	ty := min(a.y0, b.y0) - lanePad
	xLo, xHi := min(min(aT[0], bT[0]), min(aB[0], bB[0]))-14, max(max(aT[0], bT[0]), max(aB[0], bB[0]))+14
	for range 24 {
		moved := false
		for _, ob := range allObs {
			if ob.x1 > xLo && ob.x0 < xHi && ob.y1 > ty-10 && ob.y0 < max(a.y0, b.y0)+4 {
				if ob.y0-lanePad < ty {
					ty = ob.y0 - lanePad
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}

	// 4. Bottom horizontal corridor.
	by := max(a.y1, b.y1) + lanePad
	for range 24 {
		moved := false
		for _, ob := range allObs {
			if ob.x1 > xLo && ob.x0 < xHi && ob.y0 < by+10 && ob.y1 > min(a.y1, b.y1)-4 {
				if ob.y1+lanePad > by {
					by = ob.y1 + lanePad
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}

	// Global perimeter corridors clearing every obstacle in the diagram.
	outerR := max(a.x1, b.x1)
	outerL := min(a.x0, b.x0)
	outerT := min(a.y0, b.y0)
	outerB := max(a.y1, b.y1)
	for _, ob := range allObs {
		outerR = max(outerR, ob.x1)
		outerL = min(outerL, ob.x0)
		outerT = min(outerT, ob.y0)
		outerB = max(outerB, ob.y1)
	}
	outerR += lanePad
	outerL -= lanePad
	outerT -= lanePad
	outerB += lanePad

	cands := []routedDetour{
		{
			pts:    [][2]float32{aR, {rx, aR[1]}, {rx, bR[1]}, bR},
			p0:     aR,
			p3:     bR,
			uStart: [2]float32{-1, 0},
			uEnd:   [2]float32{-1, 0},
			trunkA: [2]float32{rx, aR[1]},
			trunkB: [2]float32{rx, bR[1]},
		},
		{
			pts:    [][2]float32{aL, {lx, aL[1]}, {lx, bL[1]}, bL},
			p0:     aL,
			p3:     bL,
			uStart: [2]float32{1, 0},
			uEnd:   [2]float32{1, 0},
			trunkA: [2]float32{lx, aL[1]},
			trunkB: [2]float32{lx, bL[1]},
		},
		{
			pts:    [][2]float32{aT, {aT[0], ty}, {bT[0], ty}, bT},
			p0:     aT,
			p3:     bT,
			uStart: [2]float32{0, 1},
			uEnd:   [2]float32{0, 1},
			trunkA: [2]float32{aT[0], ty},
			trunkB: [2]float32{bT[0], ty},
		},
		{
			pts:    [][2]float32{aB, {aB[0], by}, {bB[0], by}, bB},
			p0:     aB,
			p3:     bB,
			uStart: [2]float32{0, -1},
			uEnd:   [2]float32{0, -1},
			trunkA: [2]float32{aB[0], by},
			trunkB: [2]float32{bB[0], by},
		},
	}

	// Clean 3-point L-routes for diagonally offset cards (e.g., E-mail -> Customer A).
	addL := func(p0, corner, p3, uS, uE [2]float32) {
		tA, tB := p0, corner
		if math.Hypot(float64(p3[0]-corner[0]), float64(p3[1]-corner[1])) >
			math.Hypot(float64(corner[0]-p0[0]), float64(corner[1]-p0[1])) {
			tA, tB = corner, p3
		}
		cands = append(cands, routedDetour{
			pts:    [][2]float32{p0, corner, p3},
			p0:     p0,
			p3:     p3,
			uStart: uS,
			uEnd:   uE,
			trunkA: tA,
			trunkB: tB,
		})
	}
	if bL[0] > aB[0]+14 && bL[1] > aB[1]+14 {
		addL(aB, [2]float32{aB[0], bL[1]}, bL, [2]float32{0, -1}, [2]float32{1, 0})
	}
	if bR[0] < aB[0]-14 && bR[1] > aB[1]+14 {
		addL(aB, [2]float32{aB[0], bR[1]}, bR, [2]float32{0, -1}, [2]float32{-1, 0})
	}
	if bL[0] > aT[0]+14 && bL[1] < aT[1]-14 {
		addL(aT, [2]float32{aT[0], bL[1]}, bL, [2]float32{0, 1}, [2]float32{1, 0})
	}
	if bR[0] < aT[0]-14 && bR[1] < aT[1]-14 {
		addL(aT, [2]float32{aT[0], bR[1]}, bR, [2]float32{0, 1}, [2]float32{-1, 0})
	}
	if bT[0] > aR[0]+14 && bT[1] > aR[1]+14 {
		addL(aR, [2]float32{bT[0], aR[1]}, bT, [2]float32{-1, 0}, [2]float32{0, 1})
	}
	if bT[0] < aL[0]-14 && bT[1] > aL[1]+14 {
		addL(aL, [2]float32{bT[0], aL[1]}, bT, [2]float32{1, 0}, [2]float32{0, 1})
	}
	if bB[0] > aR[0]+14 && bB[1] < aR[1]-14 {
		addL(aR, [2]float32{bB[0], aR[1]}, bB, [2]float32{-1, 0}, [2]float32{0, -1})
	}
	if bB[0] < aL[0]-14 && bB[1] < aL[1]-14 {
		addL(aL, [2]float32{bB[0], aL[1]}, bB, [2]float32{1, 0}, [2]float32{0, -1})
	}

	// 6-point vertical-entry fallbacks when cards are flanked on their own rows.
	if b.y0 > a.y1+8 {
		yA, yB := a.y1+16, b.y0-16
		for _, cx := range []float32{rx, lx, outerR, outerL} {
			cands = append(cands, routedDetour{
				pts:    [][2]float32{aB, {aB[0], yA}, {cx, yA}, {cx, yB}, {bT[0], yB}, bT},
				p0:     aB,
				p3:     bT,
				uStart: [2]float32{0, -1},
				uEnd:   [2]float32{0, 1},
				trunkA: [2]float32{cx, yA},
				trunkB: [2]float32{cx, yB},
			})
		}
	} else if a.y0 > b.y1+8 {
		yA, yB := a.y0-16, b.y1+16
		for _, cx := range []float32{rx, lx, outerR, outerL} {
			cands = append(cands, routedDetour{
				pts:    [][2]float32{aT, {aT[0], yA}, {cx, yA}, {cx, yB}, {bB[0], yB}, bB},
				p0:     aT,
				p3:     bB,
				uStart: [2]float32{0, 1},
				uEnd:   [2]float32{0, -1},
				trunkA: [2]float32{cx, yA},
				trunkB: [2]float32{cx, yB},
			})
		}
	}

	// 6-point horizontal-entry fallbacks when cards are flanked in columns (LR/RL).
	if b.x0 > a.x1+8 {
		xA, xB := a.x1+16, b.x0-16
		for _, cy := range []float32{ty, by, outerT, outerB} {
			cands = append(cands, routedDetour{
				pts:    [][2]float32{aR, {xA, aR[1]}, {xA, cy}, {xB, cy}, {xB, bL[1]}, bL},
				p0:     aR,
				p3:     bL,
				uStart: [2]float32{-1, 0},
				uEnd:   [2]float32{1, 0},
				trunkA: [2]float32{xA, cy},
				trunkB: [2]float32{xB, cy},
			})
		}
	} else if a.x0 > b.x1+8 {
		xA, xB := a.x0-16, b.x1+16
		for _, cy := range []float32{ty, by, outerT, outerB} {
			cands = append(cands, routedDetour{
				pts:    [][2]float32{aL, {xA, aL[1]}, {xA, cy}, {xB, cy}, {xB, bR[1]}, bR},
				p0:     aL,
				p3:     bR,
				uStart: [2]float32{1, 0},
				uEnd:   [2]float32{-1, 0},
				trunkA: [2]float32{xA, cy},
				trunkB: [2]float32{xB, cy},
			})
		}
	}

	bestIdx := 0
	bestHard := math.MaxInt
	bestSix := true
	bestLane := math.MaxInt
	bestScore := float32(1e9)
	for i, c := range cands {
		hard := polyHitsCount(c.pts, hardWithSelf)
		isSix := len(c.pts) > 4
		lane := polyHitsCount(c.pts, laneObs)
		score := polyLength(c.pts)
		if i == 1 || i == 3 {
			score += 8
		}
		// Strictly prefer: 0 card crossings -> clean 3/4-pt brackets over 6-pt jogs ->
		// fewest lane crossings -> shortest route. 6-pt jogs only win when all 3/4-pt
		// brackets are blocked by flanking cards or self-loops.
		better := false
		if hard != bestHard {
			better = hard < bestHard
		} else if isSix != bestSix {
			better = !isSix
		} else if lane != bestLane {
			better = lane < bestLane
		} else {
			better = score < bestScore
		}
		if better {
			bestHard = hard
			bestSix = isSix
			bestLane = lane
			bestScore = score
			bestIdx = i
		}
	}
	if bestHard == 0 {
		return cands[bestIdx]
	}

	// Dense boxed-in fallback: orthogonal channel-grid Dijkstra guaranteed to avoid cards.
	if gridRoute, ok := routeOrthoGridFallback(
		a, b,
		[4][2]float32{aR, aL, aT, aB},
		[4][2]float32{bR, bL, bT, bB},
		hardWithSelf, laneObs,
		outerL, outerR, outerT, outerB,
	); ok {
		gHard := polyHitsCount(gridRoute.pts, hardWithSelf)
		if gHard < bestHard {
			return gridRoute
		}
	}
	return cands[bestIdx]
}

type orthoNode struct {
	ix, iy, dir int
	cost        float32
}

type orthoHeap []orthoNode

func (h orthoHeap) Len() int           { return len(h) }
func (h orthoHeap) Less(i, j int) bool { return h[i].cost < h[j].cost }
func (h orthoHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *orthoHeap) Push(x any)        { *h = append(*h, x.(orthoNode)) }
func (h *orthoHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func dedupeSortedCoords(vals []float32, eps float32) []float32 {
	slices.Sort(vals)
	out := vals[:0]
	for _, v := range vals {
		if len(out) == 0 || v-out[len(out)-1] > eps {
			out = append(out, v)
		}
	}
	return out
}

// routeOrthoGridFallback builds an orthogonal visibility channel grid around
// obstacles and finds a minimum-cost 0-card-crossing path via Dijkstra.
func routeOrthoGridFallback(
	a, b detourRect,
	aPorts, bPorts [4][2]float32,
	hardObs, laneObs []detourRect,
	outerL, outerR, outerT, outerB float32,
) (routedDetour, bool) {
	xs := make([]float32, 0, len(hardObs)*2+16)
	ys := make([]float32, 0, len(hardObs)*2+16)
	xs = append(xs, outerL, outerR)
	ys = append(ys, outerT, outerB)
	for _, p := range aPorts {
		xs = append(xs, p[0])
		ys = append(ys, p[1])
	}
	for _, p := range bPorts {
		xs = append(xs, p[0])
		ys = append(ys, p[1])
	}
	const stub = float32(14)
	xs = append(xs, a.x0-stub, a.x1+stub, b.x0-stub, b.x1+stub)
	ys = append(ys, a.y0-stub, a.y1+stub, b.y0-stub, b.y1+stub)
	for _, ob := range hardObs {
		xs = append(xs, ob.x0-10, ob.x1+10)
		ys = append(ys, ob.y0-10, ob.y1+10)
	}
	xs = dedupeSortedCoords(xs, 3)
	ys = dedupeSortedCoords(ys, 3)

	// Add channel midpoints between consecutive grid lines so tight gaps have a clean center.
	addMids := func(arr []float32) []float32 {
		mids := make([]float32, 0, len(arr)*2)
		mids = append(mids, arr...)
		for i := 0; i < len(arr)-1; i++ {
			if arr[i+1]-arr[i] > 18 {
				mids = append(mids, (arr[i]+arr[i+1])/2)
			}
		}
		return dedupeSortedCoords(mids, 3)
	}
	xs = addMids(xs)
	ys = addMids(ys)

	nx, ny := len(xs), len(ys)
	if nx == 0 || ny == 0 || nx*ny > 4000 {
		return routedDetour{}, false
	}
	nearestIdx := func(arr []float32, v float32) int {
		best, bd := 0, float32(1e9)
		for i, x := range arr {
			if d := abs32(x - v); d < bd {
				bd, best = d, i
			}
		}
		return best
	}

	// dirs: 0=right (+x), 1=left (-x), 2=up (-y), 3=down (+y)
	dxDir := [4]int{1, -1, 0, 0}
	dyDir := [4]int{0, 0, -1, 1}
	sideOutDir := [4]int{0, 1, 2, 3}
	sideIntoVec := [4][2]float32{{-1, 0}, {1, 0}, {0, 1}, {0, -1}}

	totalStates := nx * ny * 4
	dist := make([]float32, totalStates)
	prev := make([]int, totalStates)
	for i := range dist {
		dist[i] = 1e9
		prev[i] = -1
	}
	stateID := func(ix, iy, dir int) int { return ((iy*nx)+ix)*4 + dir }

	h := &orthoHeap{}
	heap.Init(h)

	// Seed from the 4 ports of a (stepping outward in each port's normal direction).
	startSideOf := make(map[int]int)
	for side := 0; side < 4; side++ {
		p := aPorts[side]
		ix := nearestIdx(xs, p[0])
		iy := nearestIdx(ys, p[1])
		dir := sideOutDir[side]
		sid := stateID(ix, iy, dir)
		dist[sid] = 0
		startSideOf[sid] = side
		heap.Push(h, orthoNode{ix: ix, iy: iy, dir: dir, cost: 0})
	}

	// Target states: arriving at one of b's 4 ports from outside (opposite of sideOutDir).
	targetSideOf := make(map[int]int)
	oppDir := [4]int{1, 0, 3, 2}
	for side := 0; side < 4; side++ {
		p := bPorts[side]
		ix := nearestIdx(xs, p[0])
		iy := nearestIdx(ys, p[1])
		arriveDir := oppDir[sideOutDir[side]]
		targetSideOf[stateID(ix, iy, arriveDir)] = side
	}

	goalState := -1
	for h.Len() > 0 {
		cur := heap.Pop(h).(orthoNode)
		curID := stateID(cur.ix, cur.iy, cur.dir)
		if cur.cost > dist[curID]+1e-3 {
			continue
		}
		if _, isGoal := targetSideOf[curID]; isGoal && prev[curID] != -1 {
			goalState = curID
			break
		}
		ptA := [2]float32{xs[cur.ix], ys[cur.iy]}
		for ndir := 0; ndir < 4; ndir++ {
			if ndir == oppDir[cur.dir] {
				continue // no 180-degree immediate reversal
			}
			// First step out of a port must leave outward along the port normal.
			if prev[curID] == -1 && ndir != cur.dir {
				continue
			}
			nix, niy := cur.ix+dxDir[ndir], cur.iy+dyDir[ndir]
			if nix < 0 || nix >= nx || niy < 0 || niy >= ny {
				continue
			}
			ptB := [2]float32{xs[nix], ys[niy]}
			if hitsHard(ptA, ptB, hardObs) {
				continue
			}
			stepLen := abs32(ptB[0]-ptA[0]) + abs32(ptB[1]-ptA[1])
			bendCost := float32(0)
			if ndir != cur.dir {
				bendCost = 36
			}
			laneCost := float32(0)
			for _, lb := range laneObs {
				if lb.segHits(ptA, ptB) {
					laneCost += 260
				}
			}
			nc := cur.cost + stepLen + bendCost + laneCost
			nid := stateID(nix, niy, ndir)
			if nc < dist[nid] {
				dist[nid] = nc
				prev[nid] = curID
				heap.Push(h, orthoNode{ix: nix, iy: niy, dir: ndir, cost: nc})
			}
		}
	}
	if goalState == -1 {
		return routedDetour{}, false
	}

	// Reconstruct polyline and collapse collinear intermediate vertices.
	var raw [][2]float32
	s := goalState
	firstState := s
	for s != -1 {
		firstState = s
		cell := s / 4
		iy, ix := cell/nx, cell%nx
		raw = append(raw, [2]float32{xs[ix], ys[iy]})
		s = prev[s]
	}
	slices.Reverse(raw)
	if len(raw) < 2 {
		return routedDetour{}, false
	}
	startSide := startSideOf[firstState]
	endSide := targetSideOf[goalState]
	raw[0] = aPorts[startSide]
	raw[len(raw)-1] = bPorts[endSide]

	pts := simplifyOrthoPolyline(raw)
	if len(pts) < 2 {
		return routedDetour{}, false
	}
	// Choose longest interior segment (or longest overall) for label placement.
	tA, tB := pts[0], pts[1]
	bestLen := float32(-1)
	lo, hi := 1, len(pts)-2
	if lo >= hi {
		lo, hi = 0, len(pts)-1
	}
	for i := lo; i < hi; i++ {
		l := abs32(pts[i+1][0]-pts[i][0]) + abs32(pts[i+1][1]-pts[i][1])
		if l > bestLen {
			bestLen = l
			tA, tB = pts[i], pts[i+1]
		}
	}
	return routedDetour{
		pts:    pts,
		p0:     pts[0],
		p3:     pts[len(pts)-1],
		uStart: sideIntoVec[startSide],
		uEnd:   sideIntoVec[endSide],
		trunkA: tA,
		trunkB: tB,
	}, true
}

func hitsHard(a, b [2]float32, hardObs []detourRect) bool {
	for _, r := range hardObs {
		if r.segHits(a, b) {
			return true
		}
	}
	return false
}

func simplifyOrthoPolyline(pts [][2]float32) [][2]float32 {
	if len(pts) <= 2 {
		return pts
	}
	out := make([][2]float32, 0, len(pts))
	for _, p := range pts {
		if len(out) > 0 && abs32(out[len(out)-1][0]-p[0]) < 0.5 && abs32(out[len(out)-1][1]-p[1]) < 0.5 {
			continue
		}
		for len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			sameX := abs32(a[0]-b[0]) < 0.5 && abs32(b[0]-p[0]) < 0.5
			sameY := abs32(a[1]-b[1]) < 0.5 && abs32(b[1]-p[1]) < 0.5
			if sameX || sameY {
				out = out[:len(out)-1]
			} else {
				break
			}
		}
		out = append(out, p)
	}
	return out
}

// roundedPolylineVerbs converts a polyline into smooth rounded-corner cubic Bezier verbs,
// applying optional endpoint insets so line shafts don't poke into markers.
func roundedPolylineVerbs(pts [][2]float32, startInset, endInset float32, uStart, uEnd [2]float32) []PathVerb {
	if len(pts) < 2 {
		return nil
	}
	draw := make([][2]float32, len(pts))
	copy(draw, pts)
	if startInset > 0 {
		draw[0][0] -= uStart[0] * startInset
		draw[0][1] -= uStart[1] * startInset
	}
	if endInset > 0 {
		last := len(draw) - 1
		draw[last][0] -= uEnd[0] * endInset
		draw[last][1] -= uEnd[1] * endInset
	}
	const kappa float32 = 0.55228475
	verbs := make([]PathVerb, 0, len(draw)*2)
	verbs = append(verbs, PathVerb{Op: 'M', P: [3][2]float32{draw[0]}})
	for i := 1; i < len(draw)-1; i++ {
		prev, cur, next := draw[i-1], draw[i], draw[i+1]
		ux1, uy1, d1 := segDirLen(prev, cur)
		ux2, uy2, d2 := segDirLen(cur, next)
		if d1 < 2 || d2 < 2 {
			verbs = append(verbs, PathVerb{Op: 'L', P: [3][2]float32{cur}})
			continue
		}
		rad := min(float32(14), min(d1, d2)*0.42)
		inPt := [2]float32{cur[0] - ux1*rad, cur[1] - uy1*rad}
		outPt := [2]float32{cur[0] + ux2*rad, cur[1] + uy2*rad}
		c1 := [2]float32{inPt[0] + ux1*rad*kappa, inPt[1] + uy1*rad*kappa}
		c2 := [2]float32{outPt[0] - ux2*rad*kappa, outPt[1] - uy2*rad*kappa}
		verbs = append(verbs,
			PathVerb{Op: 'L', P: [3][2]float32{inPt}},
			PathVerb{Op: 'C', P: [3][2]float32{c1, c2, outPt}},
		)
	}
	verbs = append(verbs, PathVerb{Op: 'L', P: [3][2]float32{draw[len(draw)-1]}})
	return verbs
}

// placeSegmentLabelClear places a label pill centered on segment a..b,
// avoiding cards/labels (blocked) and other edges' line segments (otherSegs).
func placeSegmentLabelClear(a, b [2]float32, w, h float32, blocked [][4]float32, otherSegs [][2][2]float32) (float32, float32) {
	hitsBlocked := func(x, y float32) bool {
		x0, y0, x1, y1 := x-5, y-3, x+w+5, y+h+3
		for _, r := range blocked {
			if x0 < r[2] && x1 > r[0] && y0 < r[3] && y1 > r[1] {
				return true
			}
		}
		return false
	}
	segHitsCount := func(x, y float32) int {
		r := detourRect{x - 4, y - 2, x + w + 4, y + h + 2}
		n := 0
		for _, seg := range otherSegs {
			if r.segHits(seg[0], seg[1]) {
				n++
			}
		}
		return n
	}

	ts := []float32{0.50, 0.35, 0.65, 0.25, 0.75, 0.16, 0.84}
	bestX, bestY := (a[0]+b[0])/2-w/2, (a[1]+b[1])/2-h/2
	bestBlk := true
	bestSeg := math.MaxInt

	consider := func(x, y float32) bool {
		blk := hitsBlocked(x, y)
		sh := segHitsCount(x, y)
		if !blk && sh == 0 {
			bestX, bestY = x, y
			bestBlk, bestSeg = false, 0
			return true
		}
		if (bestBlk && !blk) || (blk == bestBlk && sh < bestSeg) {
			bestX, bestY = x, y
			bestBlk, bestSeg = blk, sh
		}
		return false
	}

	// 1. Prefer centered right on the trunk segment.
	for _, t := range ts {
		px := a[0] + (b[0]-a[0])*t
		py := a[1] + (b[1]-a[1])*t
		if consider(px-w/2, py-h/2) {
			return bestX, bestY
		}
	}

	// 2. Try perpendicular offsets alongside the trunk (useful when an inner parallel lane sits next to it).
	isVert := abs32(b[1]-a[1]) >= abs32(b[0]-a[0])
	var offsets [][2]float32
	if isVert {
		offsets = [][2]float32{
			{w/2 + 8, 0}, {-(w/2 + 8), 0},
			{w/2 + 16, 0}, {-(w/2 + 16), 0},
		}
	} else {
		offsets = [][2]float32{
			{0, -(h/2 + 8)}, {0, h/2 + 8},
			{0, -(h/2 + 16)}, {0, h/2 + 16},
		}
	}
	for _, t := range []float32{0.50, 0.35, 0.65, 0.25, 0.75} {
		px := a[0] + (b[0]-a[0])*t
		py := a[1] + (b[1]-a[1])*t
		for _, off := range offsets {
			if consider(px-w/2+off[0], py-h/2+off[1]) {
				return bestX, bestY
			}
		}
	}
	return bestX, bestY
}

// expandDiagramToFitOpsAndLabels shifts and grows d so that every DrawOp, ShapeOp,
// and LabelOp (including detour lanes and outside pills) stays inside bounds,
// keeping any diagram title (Shape==0 && Path==0) pinned cleanly at the top.
func expandDiagramToFitOpsAndLabels(d *Diagram, padX, padY, minContentY float32) {
	if minContentY < padY {
		minContentY = padY
	}
	minX, minY := float32(1e9), float32(1e9)
	maxX, maxY := d.W-padX, d.H-padY
	include := func(x0, y0, x1, y1 float32) {
		minX = min(minX, x0)
		minY = min(minY, y0)
		maxX = max(maxX, x1)
		maxY = max(maxY, y1)
	}
	for _, op := range d.Ops {
		if op.Verbs == nil {
			include(op.X, op.Y, op.X+op.W, op.Y+op.H)
			continue
		}
		for _, v := range op.Verbs {
			nPts := 1
			if v.Op == 'C' {
				nPts = 3
			} else if v.Op == 'Z' {
				nPts = 0
			}
			for _, pt := range v.P[:nPts] {
				include(pt[0]-2, pt[1]-2, pt[0]+2, pt[1]+2)
			}
		}
	}
	for _, lb := range d.Labels {
		if lb.Shape == 0 && lb.Path == 0 {
			continue // diagram title stays pinned at top
		}
		ex, ey := float32(0), float32(0)
		if lb.Pill {
			ex, ey = 5, 2
		}
		include(lb.X-ex, lb.Y-ey, lb.X+lb.W+ex, lb.Y+lb.H+ey)
	}
	if minX > 1e8 {
		return
	}

	dx := float32(0)
	if minX < padX {
		dx = padX - minX
	}
	dy := float32(0)
	if minY < minContentY {
		dy = minContentY - minY
	}
	if dx > 0 || dy > 0 {
		for i := range d.Shapes {
			d.Shapes[i].X += dx
			d.Shapes[i].Y += dy
		}
		for i := range d.Ops {
			op := &d.Ops[i]
			if op.Verbs == nil {
				op.X += dx
				op.Y += dy
				continue
			}
			for vi := range op.Verbs {
				nPts := 1
				if op.Verbs[vi].Op == 'C' {
					nPts = 3
				} else if op.Verbs[vi].Op == 'Z' {
					nPts = 0
				}
				for pi := 0; pi < nPts; pi++ {
					op.Verbs[vi].P[pi][0] += dx
					op.Verbs[vi].P[pi][1] += dy
				}
			}
		}
		for i := range d.Labels {
			if d.Labels[i].Shape == 0 && d.Labels[i].Path == 0 {
				continue
			}
			d.Labels[i].X += dx
			d.Labels[i].Y += dy
		}
		maxX += dx
		maxY += dy
	}
	d.W = max(d.W+dx, maxX+padX)
	d.H = max(d.H+dy, maxY+padY)
	for i := range d.Labels {
		if d.Labels[i].Shape == 0 && d.Labels[i].Path == 0 {
			d.Labels[i].W = max(d.Labels[i].W, d.W-2*padX)
		}
	}
}
