// Layout and height balancing adapt Ramo's layout engine (MIT).
// See third_party/ramo for the upstream version and scope.
package mindmap

import "github.com/OUBIGFA/FreeFolio/internal/chrome/ui"

const (
	LayoutSingle   = ""
	LayoutBoth     = "both"
	LayoutOrg      = "org"
	LayoutTree     = "tree"
	LayoutTimeline = "timeline"
)

// Filter keeps matching items and their ancestors. Open is a temporary
// override so leaving a search restores the user's folded branches.
type Filter struct {
	Keep map[string]bool
	Open map[string]bool
}

// balance splits the ordered branches between two columns. Consume from
// the lighter end, measuring visible subtrees rather than counting leaves.
func balance(nodes []node, kids []int, gap float32) int {
	first, last := 0, len(kids)
	var right, left float32
	for first < last {
		if right <= left {
			right += nodes[kids[first]].span + gap
			first++
		} else {
			last--
			left += nodes[kids[last]].span + gap
		}
	}
	return first
}

func stackSpan(nodes []node, kids []int, gap float32) float32 {
	total := float32(max(0, len(kids)-1)) * gap
	for _, i := range kids {
		total += nodes[i].span
	}
	return total
}

// The root follows the items. Each parent precedes its descendants in the
// outline, so two linear passes suffice even for a deeply nested list.
func arrange(nodes []node, items []Item, layout string, t *ui.Theme) {
	n := len(items)
	root := &nodes[n]
	gap, step := t.Space(.75), t.Space(5.5)
	if layout == LayoutOrg {
		gap, step = t.Space(3), t.Space(8)
	}
	if layout == LayoutTree {
		gap, step = t.Space(1.5), t.Space(7)
	}
	for i := n - 1; i >= 0; i-- {
		nd := &nodes[i]
		if nd.parent < 0 {
			continue
		}
		nodes[nd.parent].descendants += 1 + nd.descendants
		nd.span = nd.h
		if items[i].CodeBlock {
			nd.span += 2 * t.Space(2)
		}
		if layout == LayoutOrg {
			nd.span = max(nd.w, 32)
		}
		if nd.folded && layout == LayoutTree {
			nd.span += 20
		}
		if nd.folded || len(nd.kids) == 0 {
			continue
		}
		children := stackSpan(nodes, nd.kids, gap)
		if layout == LayoutTree {
			nd.span += 20 + children
		} else {
			nd.span = max(nd.span, children)
		}
	}
	root.shown = true
	root.x, root.y = -root.w/2, -root.h/2
	for k, child := range root.kids {
		nodes[child].branch = k
	}
	for pass := -1; pass < n; pass++ {
		i := pass
		if i < 0 {
			i = n
		}
		nd := &nodes[i]
		if !nd.shown || nd.folded || len(nd.kids) == 0 {
			continue
		}
		if layout == LayoutTimeline && i == n {
			arrangeTimeline(nodes, nd, t.Space(8), t.Space(3))
			continue
		}
		major, minor := step, gap
		if i == n {
			major, minor = max(major, t.Space(8)), max(minor, t.Space(1.5))
		}
		place := func(kids []int, left bool) {
			cursor := nd.y + nd.h/2 - stackSpan(nodes, kids, minor)/2
			if layout == LayoutOrg {
				cursor = nd.x + nd.w/2 - stackSpan(nodes, kids, minor)/2
			} else if layout == LayoutTree {
				cursor = nd.y + nd.h + 20
			}
			for _, j := range kids {
				child := &nodes[j]
				child.shown, child.left = true, left
				if i != n {
					child.branch = nd.branch
				}
				switch layout {
				case LayoutOrg:
					child.x = cursor + (child.span-child.w)/2
					child.y = nd.y + nd.h + major
				case LayoutTree:
					child.x, child.y = nd.x+major, cursor
				default:
					child.x = nd.x + nd.w + major
					if left {
						child.x = nd.x - major - child.w
					}
					child.y = cursor + (child.span-child.h)/2
				}
				cursor += child.span + minor
			}
		}
		if layout == LayoutBoth && i == n {
			split := balance(nodes, nd.kids, minor)
			place(nd.kids[:split], false)
			place(nd.kids[split:], true)
		} else {
			place(nd.kids, nd.left)
		}
	}
	// Include folded-count pills and all visible descendants in culling
	// and zoom-to-fit bounds.
	for i := range nodes {
		nd := &nodes[i]
		if !nd.shown {
			continue
		}
		nd.subX0, nd.subY0 = nd.x-4, nd.y-4
		nd.subX1, nd.subY1 = nd.x+nd.w+4, nd.y+nd.h+4
		if i != n && len(nd.kids) > 0 && !nd.forcedOpen {
			switch {
			case layout == LayoutOrg || layout == LayoutTree:
				nd.subY1 += 20
				nd.subX0 = min(nd.subX0, nd.x+nd.w/2-16)
				nd.subX1 = max(nd.subX1, nd.x+nd.w/2+16)
			case nd.left:
				nd.subX0 -= 28
			default:
				nd.subX1 += 28
			}
		}
	}
	for i := n - 1; i >= 0; i-- {
		kid := &nodes[i]
		if !kid.shown {
			continue
		}
		nd := &nodes[kid.parent]
		nd.subX0, nd.subY0 = min(nd.subX0, kid.subX0), min(nd.subY0, kid.subY0)
		nd.subX1, nd.subY1 = max(nd.subX1, kid.subX1), max(nd.subY1, kid.subY1)
	}
}

// Two independent lanes allow the next topic on the opposite side to
// start before a tall subtree finishes. Topic centers stay in document order.
func arrangeTimeline(nodes []node, root *node, step, gap float32) {
	y := root.y + root.h + gap
	floor := [2]float32{y, y}
	for k, i := range root.kids {
		nd := &nodes[i]
		lane := k % 2
		nd.shown, nd.left = true, lane == 1
		nd.x = step
		if nd.left {
			nd.x = -step - nd.w
		}
		center := max(y+nd.h/2, floor[lane]+nd.span/2)
		nd.y = center - nd.h/2
		floor[lane] = center + nd.span/2 + gap
		y = center + nd.h/2 + gap
	}
}

// Use the same endpoints for painting, viewport culling and panning.
func (s *State) endpoints(parent, child node) (x0, y0, x1, y1 float32) {
	if s.layoutKind == LayoutOrg {
		return parent.x + parent.w/2, parent.y + parent.h, child.x + child.w/2, child.y
	}
	x0, x1 = parent.x+parent.w, child.x
	if child.left {
		x0, x1 = parent.x, child.x+child.w
	}
	y0, y1 = parent.y+parent.h/2, child.y+child.h/2
	if parent.underlined {
		y0 = parent.y + parent.h
	}
	if child.underlined {
		y1 = child.y + child.h
	}
	if s.layoutKind == LayoutTree {
		x0, y0 = parent.x+min(parent.w/2, 12), parent.y+parent.h
	} else if s.layoutKind == LayoutTimeline && parent.parent < 0 {
		x0, y0 = parent.x+parent.w/2, parent.y+parent.h
	}
	return
}

// Orthogonal layouts share a spine. Paint it once so a distant sibling
// cannot overpaint the path to the selected node.
func (s *State) strokeSpine(p *ui.Painter, x, y float32, parent node, width float32, ink ui.Color) {
	last := s.nodes[parent.kids[len(parent.kids)-1]]
	x0, y0, x1, y1 := s.endpoints(parent, last)
	if s.layoutKind == LayoutOrg {
		_, _, left, _ := s.endpoints(parent, s.nodes[parent.kids[0]])
		middle := y + (y0+y1)/2
		p.Line(x+x0, y+y0, x+x0, middle, width, ink)
		if left != x1 {
			p.Line(x+left, middle, x+x1, middle, width, ink)
		}
	} else {
		p.Line(x+x0, y+y0, x+x0, y+y1, width, ink)
	}
}

func strokeCurve(p *ui.Painter, x0, y0, x1, y1, zoom, width float32, ink ui.Color) {
	from, to := [2]float32{x0, y0}, [2]float32{x1, y1}
	dx := (x1 - x0) * .58
	var rise float32
	if y0-y1 < 2 && y1-y0 < 2 {
		rise = 3.2
	}
	var buf [32][2]float32
	curve := appendCurve(append(buf[:0], from), from, [2]float32{x0 + dx, y0 - rise}, [2]float32{x1 - dx, y1 - rise}, to, .05/max(.1, zoom), 8)
	p.StrokePolyline(curve, width, ink)
}
