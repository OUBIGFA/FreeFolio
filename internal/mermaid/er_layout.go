package mermaid

import (
	"math"
	"slices"
	"strings"
)

// An ER diagram is a flowchart whose nodes are tables. It shares the placement,
// routing and painting of flowcharts, and adds the contents of the tables, the
// cardinality markers, and rows: relationships have no direction that a reader
// must follow, so tables that do not fit beside each other move to another row.

const (
	erNameSize   float32 = 12
	erTypeSize   float32 = 11
	erKeySize    float32 = 9
	erTitleSize  float32 = 15
	erHeader     float32 = 34
	erRowH       float32 = 24
	erPadX       float32 = 14
	erPadY       float32 = 6
	erColumnGap  float32 = 16
	erBadgePad   float32 = 5
	erBadgeH     float32 = 15
	erBadgeGap   float32 = 4
	erLabelWrap  float32 = 160
	erMarkerLen  float32 = 17
	erMarkerRoom float32 = 20
)

// erWrapWidths are the widths of the comment column tried in turn.
var erWrapWidths = []float32{240, 180, 130}

// erTable is an entity's attributes, measured in columns.
type erTable struct {
	attrs   []erAttr
	rows    []erTableRow
	headerH float32 // 0 without attributes
	tone    uint8
	// Offsets of the columns from the left side of the table.
	typeX, commentX float32
}

type erTableRow struct {
	name, typ, comment flowTextLine
	keys               []flowTextLine
	h                  float32
}

// fitTable wraps long texts, a comment to maxW, and sizes the table.
func (m *flowTextMeasurer) fitTable(n *flowNode, maxW float32) {
	line := func(text string, size float32, bold bool, limit float32) flowTextLine {
		if text == "" {
			return flowTextLine{}
		}
		text = m.wrap(text, size, bold, limit)
		w, h := m.size(text, size, bold)
		return flowTextLine{text, w, h}
	}
	t := n.table
	title := line(n.label, flowTitleSize, true, 260)
	n.flowNodeText = flowNodeText{title: title.text, titleW: title.w, titleH: title.h}
	if len(t.attrs) == 0 {
		n.w, n.h = max(96, title.w+36), max(40, title.h+22)
		return
	}
	var nameW, typeW, commentW, keysW float32
	t.rows = t.rows[:0]
	for _, a := range t.attrs {
		r := erTableRow{
			name:    line(a.name, erNameSize, a.primary(), 240),
			typ:     line(a.typ, erTypeSize, false, 180),
			comment: line(a.comment, erTypeSize, false, maxW),
		}
		keys := -erBadgeGap
		for _, k := range a.keys {
			key := line(k, erKeySize, true, maxW)
			r.keys = append(r.keys, key)
			keys += erBadgeGap + key.w + 2*erBadgePad
		}
		r.h = max(erRowH, max(r.name.h, r.typ.h, r.comment.h)+8)
		nameW, typeW, commentW = max(nameW, r.name.w), max(typeW, r.typ.w), max(commentW, r.comment.w)
		keysW = max(keysW, keys)
		t.rows = append(t.rows, r)
	}
	x := erPadX
	column := func(w float32) float32 {
		at := x
		if w > 0 {
			x += w + erColumnGap
		}
		return at
	}
	column(nameW)
	t.typeX = column(typeW)
	t.commentX = column(commentW)
	column(keysW)
	t.headerH = max(erHeader, title.h+16)
	n.w = max(120, x-erColumnGap+erPadX, title.w+2*erPadX)
	n.h = t.headerH + 2*erPadY
	for _, r := range t.rows {
		n.h += r.h
	}
}

// layoutTables places the tables in as many rows as it takes to fit the page.
func (l *flowLayout) layoutTables() Diagram {
	for i := range l.edges {
		if e := &l.edges[i]; e.label != "" {
			e.label = l.text.wrap(e.label, flowEdgeLabelSize, false, erLabelWrap)
			w, h := l.text.size(e.label, flowEdgeLabelSize, false)
			e.labelW, e.labelH = w+4, h+2
		}
	}
	l.toneTables()
	edges := slices.Clone(l.edges)
	l.assignRanks()
	base := make([]int, len(l.nodes))
	for i, n := range l.nodes {
		base[i] = n.rank
	}

	var best Diagram
	try := func(wrap, rowW float32) bool {
		copy(l.edges, edges)
		l.ranks = make([][]int, slices.Max(base)+1)
		for i, n := range l.nodes {
			n.rank = base[i]
			l.text.fitNode(n, wrap)
		}
		l.foldRanks(rowW)
		l.pointEdgesDown()
		l.orderRanks()
		l.fit(wrap)
		if w := l.width(); best.W > 0 && w >= best.W {
			return false
		}
		if d := l.solve(); best.W == 0 || d.W < best.W {
			best = d
		}
		return best.W <= flowTargetW
	}
	// One row for all tables of a rank reads best, if their comments allow it.
	for _, wrap := range erWrapWidths {
		if try(wrap, math.MaxFloat32) {
			return best
		}
	}
	if l.horizontal {
		return best
	}
	// The lines that pass a row take room there too, which is only known once
	// the rows are.
	for _, share := range []float32{1, 0.85, 0.7, 0.5} {
		for _, wrap := range erWrapWidths {
			if try(wrap, (flowTargetW-2*flowOuterPad)*share) {
				return best
			}
		}
	}
	return best
}

// toneTables gives the tables that hang off one main table the same tone.
func (l *flowLayout) toneTables() {
	parent := make([]int, len(l.nodes))
	for i := range parent {
		parent[i] = -1
	}
	many := func(m MarkerKind) bool { return m == MarkerEROneMany || m == MarkerERZeroMany }
	for _, e := range l.edges {
		one, other := e.from.index, e.to.index
		if many(e.startM) && !many(e.endM) {
			one, other = other, one
		}
		if one != other && parent[other] < 0 {
			parent[other] = one
		}
	}
	tones := map[int]uint8{}
	for i, n := range l.nodes {
		root := i
		for range l.nodes { // relationships may form a circle
			if parent[root] < 0 {
				break
			}
			root = parent[root]
		}
		if tones[root] == 0 {
			tones[root] = uint8(len(tones)%flowGroupTones) + 1
		}
		n.table.tone = tones[root]
	}
}

// foldRanks splits the ranks wider than rowW into rows. Tables without any
// relationship go below the others.
func (l *flowLayout) foldRanks(rowW float32) {
	if l.horizontal {
		return
	}
	near := make([]map[int]bool, len(l.nodes))
	for i := range near {
		near[i] = map[int]bool{}
	}
	for _, e := range l.edges {
		if e.from.index != e.to.index {
			near[e.from.index][e.to.index] = true
			near[e.to.index][e.from.index] = true
		}
	}
	rows := make([][]int, len(l.ranks))
	var alone []int
	for i, n := range l.nodes {
		if len(near[i]) == 0 {
			alone = append(alone, i)
		} else {
			rows[n.rank] = append(rows[n.rank], i)
		}
	}
	// goesOn reports whether a table leads on to a later rank.
	goesOn := func(i int) bool {
		for j := range near[i] {
			if l.nodes[j].rank > l.nodes[i].rank {
				return true
			}
		}
		return false
	}
	var above, below [][]int
	for r, row := range rows {
		if len(row) == 0 {
			continue
		}
		// Tables that lead on stand closer to the next rank.
		slices.SortStableFunc(row, func(a, b int) int {
			switch ga, gb := goesOn(a), goesOn(b); {
			case ga == gb:
				return 0
			case gb:
				return -1
			}
			return 1
		})
		parts := l.splitRow(row, rowW)
		// Around the main table of the first rank there is room on both sides.
		for r == 1 && len(parts) > len(above)+1 && !slices.ContainsFunc(parts[0], goesOn) {
			above = append(above, parts[0])
			parts = parts[1:]
		}
		below = append(below, parts...)
	}
	rows = append(above, below...)
	if len(alone) > 0 {
		rows = append(rows, l.splitRow(alone, min(rowW, flowTargetW-2*flowOuterPad))...)
	}
	for r, row := range rows {
		for _, i := range row {
			l.nodes[i].rank = r
		}
	}
	l.ranks = make([][]int, len(rows))
}

// splitRow deals tables out to the fewest rows of about equal length that are
// no wider than rowW.
func (l *flowLayout) splitRow(row []int, rowW float32) [][]int {
	for k := 1; ; k++ {
		var parts [][]int
		fits := true
		for p := range k {
			part := row[p*len(row)/k : (p+1)*len(row)/k]
			w := -(28 + l.markers)
			for _, i := range part {
				w += l.nodes[i].w + 28 + l.markers
			}
			fits = fits && w <= rowW
			parts = append(parts, slices.Clone(part))
		}
		if fits || k == len(row) {
			return parts
		}
	}
}

// pointEdgesDown turns the edges that lead to an earlier rank around, together
// with their markers. The order of the ends only matters for the layout.
func (l *flowLayout) pointEdgesDown() {
	for i := range l.edges {
		e := &l.edges[i]
		e.reversed = false
		if l.nodes[e.from.index].rank > l.nodes[e.to.index].rank {
			e.from, e.to = e.to, e.from
			e.startM, e.endM = e.endM, e.startM
		}
	}
}

func (l *flowLayout) drawTitle(d *Diagram) {
	if strings.TrimSpace(l.title) == "" {
		return
	}
	w, h := l.text.size(l.title, erTitleSize, true)
	grow := max(0, w+2*flowOuterPad-d.W)
	shiftPrimitives(d.Shapes, d.Paths, d.Labels, grow/2, h+20)
	d.W, d.H = d.W+grow, d.H+h+20
	d.Labels = append(d.Labels, LabelOp{
		Text: l.title, X: (d.W - w) / 2, Y: flowOuterPad, W: w, H: h, Size: erTitleSize, Bold: true,
		Role: RoleNode, Ink: Ink{Kind: InkText},
	})
}

// drawTable emits the texts of the table whose shape was added last.
func (n *flowNode) drawTable(d *Diagram, x, y float32) {
	t := n.table
	add := func(line flowTextLine, lx, ly, size float32, bold bool, ink Ink) *LabelOp {
		d.Labels = append(d.Labels, LabelOp{
			Text: line.text, X: lx, Y: ly - line.h/2, W: line.w, H: line.h, Size: size, Bold: bold, Align: -1,
			Role: RoleNode, Ink: ink, Shape: len(d.Shapes),
		})
		return &d.Labels[len(d.Labels)-1]
	}
	title := flowTextLine{n.title, n.titleW, n.titleH}
	ink := Ink{InkToneText, t.tone}
	if t.headerH == 0 {
		add(title, x+(n.w-n.titleW)/2, y+n.h/2, flowTitleSize, true, ink).Align = 0
		return
	}
	add(title, x+erPadX, y+t.headerH/2, flowTitleSize, true, ink)
	y += t.headerH + erPadY
	for i, r := range t.rows {
		mid := y + r.h/2
		if r.name.text != "" {
			add(r.name, x+erPadX, mid, erNameSize, t.attrs[i].primary(), Ink{Kind: InkText})
		}
		if r.typ.text != "" {
			add(r.typ, x+t.typeX, mid, erTypeSize, false, Ink{Kind: InkMuted})
		}
		if r.comment.text != "" {
			add(r.comment, x+t.commentX, mid, erTypeSize, false, Ink{Kind: InkMuted})
		}
		right := x + n.w - erPadX
		for k := len(r.keys) - 1; k >= 0; k-- {
			tone := toneGray
			if t.attrs[i].keys[k] == "PK" {
				tone = t.tone
			}
			key := r.keys[k]
			lb := add(key, right-erBadgePad-key.w, mid, erKeySize, true, Ink{InkToneText, tone})
			lb.Align, lb.Badge = 0, true
			right -= key.w + 2*erBadgePad + erBadgeGap
		}
		y += r.h
	}
}

// paintTable draws a table's card, its header and the boxes behind its keys.
func (d *Diagram) paintTable(s ShapeOp, card DrawOp) {
	tone := card.Stroke.Tone
	if s.DividerY == 0 {
		card.Fill = Ink{InkToneFill, tone}
		d.Ops = append(d.Ops, card)
		return
	}
	outline := card
	outline.Fill = Ink{}
	card.Stroke, card.Width, card.Shadow = Ink{}, 0, true

	x0, y0, x1, y1, r := s.X, s.Y, s.X+s.W, s.Y+s.DividerY, s.Radius
	c := r * 0.4477 // from a corner to the control points of its arc
	header := []PathVerb{
		{Op: 'M', P: [3][2]float32{{x0, y1}}},
		{Op: 'L', P: [3][2]float32{{x0, y0 + r}}},
		{Op: 'C', P: [3][2]float32{{x0, y0 + c}, {x0 + c, y0}, {x0 + r, y0}}},
		{Op: 'L', P: [3][2]float32{{x1 - r, y0}}},
		{Op: 'C', P: [3][2]float32{{x1 - c, y0}, {x1, y0 + c}, {x1, y0 + r}}},
		{Op: 'L', P: [3][2]float32{{x1, y1}}},
		{Op: 'Z'},
	}
	// The rule is filled, not stroked: a stroke's caps would reach past the card.
	d.Ops = append(d.Ops, card,
		DrawOp{Verbs: header, Fill: Ink{InkToneFill, tone}, Shape: card.Shape},
		DrawOp{X: x0, Y: y1 - 0.5, W: s.W, H: 1, Fill: outline.Stroke, Shape: card.Shape},
		outline)
	for _, lb := range d.Labels {
		if lb.Badge && lb.Shape == card.Shape {
			d.Ops = append(d.Ops, DrawOp{
				X: lb.X - erBadgePad, Y: lb.Y + (lb.H-erBadgeH)/2, W: lb.W + 2*erBadgePad, H: erBadgeH, Radius: 4,
				Fill: Ink{InkToneFill, lb.Ink.Tone}, Shape: card.Shape,
			})
		}
	}
}

// paintCardinality draws the crow's foot notation at one end of an edge: the
// mark at the table is the most rows that can take part, the one behind it the
// fewest. at maps a distance back along the line, and one beside it.
func (d *Diagram) paintCardinality(m MarkerKind, at func(back, side float32) [2]float32, width float32, op DrawOp) {
	const half, ring = 5.5, 3.5
	// A solid stem keeps the marker whole on a dashed line.
	op.Verbs = polyVerbs(nil, [][2]float32{at(0, 0), at(erMarkerLen, 0)})
	op.Stroke, op.Width = Ink{Kind: InkEdge}, width
	bar := func(back float32) {
		op.Verbs = polyVerbs(op.Verbs, [][2]float32{at(back, half), at(back, -half)})
	}
	if m == MarkerEROneMany || m == MarkerERZeroMany {
		op.Verbs = polyVerbs(op.Verbs, [][2]float32{at(0, half), at(10, 0), at(0, -half)})
	} else {
		bar(6)
	}
	switch m {
	case MarkerEROne:
		bar(10)
	case MarkerEROneMany:
		bar(13)
	}
	d.Ops = append(d.Ops, op)
	if m == MarkerERZeroOne || m == MarkerERZeroMany {
		c := at(10+ring, 0)
		op.Verbs, op.Fill = nil, Ink{Kind: InkPaper}
		op.X, op.Y, op.W, op.H, op.Radius = c[0]-ring, c[1]-ring, 2*ring, 2*ring, ring
		d.Ops = append(d.Ops, op)
	}
}
