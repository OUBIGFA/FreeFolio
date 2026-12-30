package mermaid

import "slices"

// A flowchart is painted by the editor, the PDF writer and the SVG export. All
// three draw the same Diagram.Ops, so a shape is only described once, here.
// Colors are named rather than given, because only the page knows its theme.

// InkKind names a color of the page's flowchart palette.
type InkKind uint8

const (
	InkNone InkKind = iota
	InkPaper
	InkText
	InkMuted
	InkEdge
	InkCard
	InkCardLine
	// The colors of one tone: a light fill, a line, text ink, and a balanced solid fill.
	InkToneFill
	InkToneLine
	InkToneText
	InkToneSolid
	// InkOnSolid is crisp high-contrast ink drawn over InkToneSolid surfaces.
	InkOnSolid
)

// Ink is one color. Tone numbers the palette's tones from 1.
type Ink struct {
	Kind InkKind
	Tone uint8
}

// FlowTones is how many tones a palette has to offer.
const FlowTones = 9

// chartToneOrder puts the 8 chromatic tones ahead of neutral gray so data
// charts stay colorful and well-separated before cycling.
var chartToneOrder = [FlowTones]uint8{
	toneBlue, tonePurple, toneGreen, toneOrange, toneTeal,
	tonePink, toneYellow, toneRed, toneGray,
}

func chartToneAt(i int) uint8 {
	return chartToneOrder[i%len(chartToneOrder)]
}

// PathVerb is a step of an outline: M and L take one point, C three.
type PathVerb struct {
	Op byte // 'M', 'L', 'C' or 'Z'
	P  [3][2]float32
}

// DrawOp is one filled or stroked figure: a rounded rectangle, or the outline
// in Verbs if there is one.
type DrawOp struct {
	X, Y, W, H, Radius float32
	Verbs              []PathVerb
	Fill, Stroke       Ink
	Width              float32
	Alpha              float32 // Optional opacity in (0, 1); zero means opaque (1).
	Dash               bool    // Optional dashed stroke pattern.
	Shadow             bool
	// Shape or Path is the 1-based index of what the figure belongs to.
	Shape, Path int
	// Repeat marks a stretch that an earlier edge already covers, where edges
	// run on together. It is only drawn to emphasize this edge by itself.
	Repeat bool
}

const (
	flowEdgeWidth  float32 = 1.4
	flowThickWidth float32 = 2.4
	flowCorner     float32 = 10
	flowDash       float32 = 4
	flowArrowLen   float32 = 7
	flowArrowHalf  float32 = 3.6
	flowArrowNotch float32 = 5.2
)

// flowLook is how a shape is colored.
type flowLook struct {
	tone   uint8
	tinted bool
	nested bool
}

// paint turns the placed diagram into drawing operations. gaps holds the parts
// of each path left open, as distances along its points.
func (d *Diagram) paint(looks []flowLook, gaps [][][2]float32, bundles []int32) {
	for i, s := range d.Shapes {
		if s.Role == RoleSubgraph {
			d.paintGroup(s, looks[i], i+1)
		}
	}
	for i, p := range d.Paths {
		// The longest stretch this edge shares with an earlier one.
		shared := float32(0)
		for j := range i {
			if bundles[j] == bundles[i] {
				shared = max(shared, sharedTail(p.Points, d.Paths[j].Points)-flowCorner)
			}
		}
		d.paintEdge(p, gaps[i], shared, i+1)
	}
	for i, s := range d.Shapes {
		if s.Role != RoleSubgraph {
			d.paintNode(s, looks[i], i+1)
		}
	}
}

func (d *Diagram) paintGroup(s ShapeOp, look flowLook, index int) {
	op := DrawOp{X: s.X, Y: s.Y, W: s.W, H: s.H, Radius: s.Radius, Fill: Ink{InkToneFill, look.tone}, Shape: index}
	if look.nested {
		op.Stroke, op.Width = Ink{InkToneLine, look.tone}, 1
	}
	d.Ops = append(d.Ops, op)
}

func (d *Diagram) paintNode(s ShapeOp, look flowLook, index int) {
	x, y, w, h := s.X, s.Y, s.W, s.H
	op := DrawOp{X: x, Y: y, W: w, H: h, Radius: s.Radius, Fill: Ink{Kind: InkCard}, Stroke: Ink{Kind: InkCardLine}, Width: 1, Shape: index}
	if look.tone > 0 {
		op.Stroke = Ink{InkToneLine, look.tone}
	}
	if look.tinted {
		op.Fill = Ink{InkToneFill, look.tone}
	}
	polygon := func(pts ...[2]float32) {
		op.Verbs = append(polyVerbs(nil, pts), PathVerb{Op: 'Z'})
	}
	curve := func(v []PathVerb, a, b, c [2]float32) []PathVerb {
		return append(v, PathVerb{Op: 'C', P: [3][2]float32{a, b, c}})
	}
	// Lines drawn over the filled figure.
	var over []PathVerb
	switch s.Kind {
	case ShapeEntity:
		d.paintTable(s, op)
		return
	case ShapeStadium:
		op.Radius = min(w, h) / 2
	case ShapeCircle:
		r := min(w, h) / 2
		op.X, op.Y, op.W, op.H, op.Radius = x+w/2-r, y+h/2-r, 2*r, 2*r, r
	case ShapeSubroutine:
		inset := min(8, w*0.14)
		over = polyVerbs(over, [][2]float32{{x + inset, y}, {x + inset, y + h}})
		over = polyVerbs(over, [][2]float32{{x + w - inset, y}, {x + w - inset, y + h}})
	case ShapeCylinder:
		ry, kx := flowLid(h), w*0.28
		body := polyVerbs(nil, [][2]float32{{x, y + ry}, {x, y + h - ry}})
		body = curve(body, [2]float32{x, y + h - ry*0.1}, [2]float32{x + kx, y + h}, [2]float32{x + w/2, y + h})
		body = curve(body, [2]float32{x + w - kx, y + h}, [2]float32{x + w, y + h - ry*0.1}, [2]float32{x + w, y + h - ry})
		body = append(body, PathVerb{Op: 'L', P: [3][2]float32{{x + w, y + ry}}})
		body = curve(body, [2]float32{x + w, y + ry*0.1}, [2]float32{x + w - kx, y}, [2]float32{x + w/2, y})
		body = curve(body, [2]float32{x + kx, y}, [2]float32{x, y + ry*0.1}, [2]float32{x, y + ry})
		op.Verbs = append(body, PathVerb{Op: 'Z'})
		over = append(over, PathVerb{Op: 'M', P: [3][2]float32{{x, y + ry}}})
		over = curve(over, [2]float32{x, y + ry*1.9}, [2]float32{x + kx, y + 2*ry}, [2]float32{x + w/2, y + 2*ry})
		over = curve(over, [2]float32{x + w - kx, y + 2*ry}, [2]float32{x + w, y + ry*1.9}, [2]float32{x + w, y + ry})
	case ShapeDiamond:
		polygon([2]float32{x + w/2, y}, [2]float32{x + w, y + h/2}, [2]float32{x + w/2, y + h}, [2]float32{x, y + h/2})
	case ShapeHexagon:
		in := flowSkew(w)
		polygon([2]float32{x + in, y}, [2]float32{x + w - in, y}, [2]float32{x + w, y + h/2},
			[2]float32{x + w - in, y + h}, [2]float32{x + in, y + h}, [2]float32{x, y + h/2})
	case ShapeParallelogram:
		skew := flowSkew(w)
		polygon([2]float32{x + skew, y}, [2]float32{x + w, y}, [2]float32{x + w - skew, y + h}, [2]float32{x, y + h})
	}
	op.Shadow = isFlowCard(s.Kind) && !look.tinted
	d.Ops = append(d.Ops, op)
	if over != nil {
		d.Ops = append(d.Ops, DrawOp{Verbs: over, Stroke: op.Stroke, Width: op.Width, Shape: index})
	}
}

// flowSkew is how far the slanted sides of a hexagon or parallelogram lean in.
func flowSkew(w float32) float32 { return min(14, w*0.18) }

// flowLid is half the height of a cylinder's lid.
func flowLid(h float32) float32 { return min(7, h*0.18) }

func polyVerbs(v []PathVerb, pts [][2]float32) []PathVerb {
	for i, p := range pts {
		op := byte('L')
		if i == 0 {
			op = 'M'
		}
		v = append(v, PathVerb{Op: op, P: [3][2]float32{p}})
	}
	return v
}

// paintEdge draws an edge's line and markers. The last shared units of it
// follow an earlier edge.
func (d *Diagram) paintEdge(p PathOp, gaps [][2]float32, shared float32, index int) {
	width := flowEdgeWidth
	if p.Style == EdgeThick {
		width = flowThickWidth
	}
	line := roundedLine(p.Points, flowCorner)
	total := line[len(line)-1].drawn

	type span struct{ from, to float32 }
	first := span{0, total}
	if p.StartMarker == MarkerArrow {
		first.from = min(flowArrowNotch, total/2)
	}
	if p.EndMarker == MarkerArrow {
		first.to = max(total-flowArrowNotch, total/2)
	}
	spans := []span{first}
	cut := func(from, to float32) {
		var out []span
		for _, s := range spans {
			if to <= s.from || from >= s.to {
				out = append(out, s)
				continue
			}
			if from > s.from {
				out = append(out, span{s.from, from})
			}
			if to < s.to {
				out = append(out, span{to, s.to})
			}
		}
		spans = out
	}
	for _, g := range gaps {
		cut(drawnAt(line, g[0]), drawnAt(line, g[1]))
	}
	if p.Style == EdgeDashed {
		// Count from the target, so that edges arriving there together have
		// their dashes in the same places.
		for at := total - flowDash; at > 0; at -= 2 * flowDash {
			cut(at-flowDash, at)
		}
	}
	split := total
	if shared > 0 {
		split = drawnAt(line, line[len(line)-1].at-shared)
	}
	var own, repeated []PathVerb
	for _, s := range spans {
		if s.from < split {
			own = polyVerbs(own, lineBetween(line, s.from, min(s.to, split)))
		}
		if s.to > split {
			repeated = polyVerbs(repeated, lineBetween(line, max(s.from, split), s.to))
		}
	}
	ink := Ink{Kind: InkEdge}
	if own != nil {
		d.Ops = append(d.Ops, DrawOp{Verbs: own, Stroke: ink, Width: width, Path: index})
	}
	if repeated != nil {
		d.Ops = append(d.Ops, DrawOp{Verbs: repeated, Stroke: ink, Width: width, Path: index, Repeat: true})
	}
	pts, n := p.Points, len(p.Points)
	if ux, uy, ok := segUnit(pts[1], pts[0]); ok {
		d.paintMarker(p.StartMarker, pts[0], ux, uy, width, DrawOp{Path: index})
	}
	if ux, uy, ok := segUnit(pts[n-2], pts[n-1]); ok {
		d.paintMarker(p.EndMarker, pts[n-1], ux, uy, width, DrawOp{Path: index, Repeat: shared > 0})
	}
}

func (d *Diagram) paintMarker(m MarkerKind, tip [2]float32, ux, uy, width float32, op DrawOp) {
	// at is a point relative to the tip: back along the line, and beside it.
	at := func(back, side float32) [2]float32 {
		return [2]float32{tip[0] - ux*back - uy*side, tip[1] - uy*back + ux*side}
	}
	ink := Ink{Kind: InkEdge}
	switch m {
	case MarkerArrow:
		grow := (width - flowEdgeWidth) * 2
		op.Verbs = append(polyVerbs(nil, [][2]float32{
			tip, at(flowArrowLen+grow, flowArrowHalf+grow/2), at(flowArrowNotch+grow/2, 0), at(flowArrowLen+grow, -flowArrowHalf-grow/2),
		}), PathVerb{Op: 'Z'})
		op.Fill = ink
	case MarkerOpenArrow:
		op.Verbs = polyVerbs(nil, [][2]float32{at(flowArrowLen, flowArrowHalf), tip, at(flowArrowLen, -flowArrowHalf)})
		op.Stroke, op.Width = ink, width
	case MarkerCircle:
		const r = 3.5
		c := at(r, 0)
		op.X, op.Y, op.W, op.H, op.Radius = c[0]-r, c[1]-r, 2*r, 2*r, r
		op.Fill, op.Stroke, op.Width = Ink{Kind: InkPaper}, ink, width
	case MarkerCross:
		const r = 3
		op.Verbs = polyVerbs(nil, [][2]float32{at(5-r, -r), at(5+r, r)})
		op.Verbs = polyVerbs(op.Verbs, [][2]float32{at(5-r, r), at(5+r, -r)})
		op.Stroke, op.Width = ink, width
	case MarkerEROne, MarkerERZeroOne, MarkerEROneMany, MarkerERZeroMany:
		d.paintCardinality(m, at, width, op)
		return
	default:
		return
	}
	d.Ops = append(d.Ops, op)
}

// flowPoint is a point of a line with rounded corners. at is its distance along
// the original corners, and drawn the one along the rounded line.
type flowPoint struct {
	p         [2]float32
	at, drawn float32
}

func roundedLine(pts [][2]float32, radius float32) []flowPoint {
	line := []flowPoint{{p: pts[0]}}
	add := func(p [2]float32, at float32) {
		last := line[len(line)-1]
		_, _, n := segDirLen(last.p, p)
		line = append(line, flowPoint{p, at, last.drawn + n})
	}
	at := float32(0)
	for i := 1; i < len(pts); i++ {
		ux, uy, n := segDirLen(pts[i-1], pts[i])
		at += n
		if i == len(pts)-1 {
			add(pts[i], at)
			break
		}
		vx, vy, m := segDirLen(pts[i], pts[i+1])
		if i > 1 {
			n /= 2 // the other half belongs to the corner before
		}
		if i < len(pts)-2 {
			m /= 2
		}
		r, c := min(radius, n, m), pts[i]
		const steps = 8
		for k := range steps + 1 {
			t := float32(k) / steps
			in, out := (1-t)*(1-t)*r, t*t*r
			add([2]float32{c[0] - ux*in + vx*out, c[1] - uy*in + vy*out}, at-r+2*r*t)
		}
	}
	return line
}

func drawnAt(line []flowPoint, at float32) float32 {
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		if at <= b.at {
			if b.at-a.at < 0.001 {
				return b.drawn
			}
			return a.drawn + (b.drawn-a.drawn)*max(0, at-a.at)/(b.at-a.at)
		}
	}
	return line[len(line)-1].drawn
}

func lineBetween(line []flowPoint, from, to float32) [][2]float32 {
	at := func(i int, drawn float32) [2]float32 {
		a, b := line[i-1], line[i]
		if b.drawn-a.drawn < 0.001 {
			return b.p
		}
		t := (drawn - a.drawn) / (b.drawn - a.drawn)
		return [2]float32{a.p[0] + (b.p[0]-a.p[0])*t, a.p[1] + (b.p[1]-a.p[1])*t}
	}
	var out [][2]float32
	for i := 1; i < len(line); i++ {
		if line[i].drawn <= from {
			continue
		}
		if out == nil {
			out = append(out, at(i, from))
		}
		if line[i].drawn >= to {
			return append(out, at(i, to))
		}
		out = append(out, line[i].p)
	}
	return append(out, line[len(line)-1].p)
}

// sharedTail measures how far back from their common end two lines coincide.
func sharedTail(a, b [][2]float32) float32 {
	same := func(p, q [2]float32) bool { return abs32(p[0]-q[0]) < 0.3 && abs32(p[1]-q[1]) < 0.3 }
	i, j := len(a)-1, len(b)-1
	if !same(a[i], b[j]) {
		return 0
	}
	length := float32(0)
	for i > 0 && j > 0 {
		ux, uy, n := segDirLen(a[i], a[i-1])
		vx, vy, m := segDirLen(b[j], b[j-1])
		if ux*vx+uy*vy < 0.99 {
			break
		}
		length += min(n, m)
		if !same(a[i-1], b[j-1]) {
			break
		}
		i, j = i-1, j-1
	}
	return length
}

// FlowNodeAt returns the 1-based index of the node at a point of a flowchart,
// or 0.
func (d *Diagram) FlowNodeAt(x, y float32) int {
	return 1 + slices.IndexFunc(d.Shapes, func(s ShapeOp) bool {
		return s.Role == RoleNode && x >= s.X && x < s.X+s.W && y >= s.Y && y < s.Y+s.H
	})
}
