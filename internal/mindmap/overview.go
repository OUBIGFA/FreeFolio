// Adapted from Ramo's canvas overview (MIT), see third_party/ramo.
package mindmap

import "github.com/OUBIGFA/FreeFolio/internal/chrome/ui"

type overviewDrag struct {
	origin ui.Point
	scale  float32
}

func overviewOrigin(view, target ui.Rect, zoom, w, h float32) ui.Point {
	right, bottom := view.W*zoom-w-10, view.H*zoom-h-10
	corners := [...]ui.Point{{X: right, Y: bottom}, {X: right, Y: 10}, {X: 10, Y: bottom}, {X: 10, Y: 10}}
	for _, point := range corners {
		area := ui.Rect{X: view.X + (point.X-4)/zoom, Y: view.Y + (point.Y-4)/zoom, W: (w + 8) / zoom, H: (h + 8) / zoom}
		if hit := area.Intersect(target); hit.W <= 0 || hit.H <= 0 {
			return point
		}
	}
	return corners[0]
}

// Overview projects the laid-out nodes and the current viewport into the
// same rectangle. It returns a pan delta in unscaled map coordinates.
func (s *State) Overview(c *ui.Context, view ui.Rect, zoom float32, label string) ui.Point {
	w, h := min(200, view.W*zoom*.4), min(132, view.H*zoom*.4)
	if w < 48 || h < 40 || s.Width == 0 || s.Height == 0 {
		return ui.Point{}
	}
	x0, y0 := min(0, view.X), min(0, view.Y)
	x1, y1 := max(s.Width, view.X+view.W), max(s.Height, view.Y+view.H)
	scale := min((w-12)/(x1-x0), (h-12)/(y1-y0))
	w, h = max(48, (x1-x0)*scale+12), max(40, (y1-y0)*scale+12)
	t := c.Theme()
	box := ui.ButtonBase(c).Absolute().Size(w, h).Radius(8).
		Background(t.Surface).Border(1, t.Border).Clip().Label(label).Cursor(ui.CursorGrab).KeepFocus()
	drag := ui.Local(box, "overview-drag", func() overviewDrag { return overviewDrag{} })
	if drag.scale == 0 {
		drag.origin = overviewOrigin(view, s.Target, zoom, w, h)
	}
	box.Left(drag.origin.X).Top(drag.origin.Y)
	ox, oy := (w-(x1+x0)*scale)/2, (h-(y1+y0)*scale)/2
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+ox, r.Y+oy
		for _, nd := range s.nodes {
			if !nd.shown {
				continue
			}
			nx, ny := x+(s.ox+nd.x)*scale, y+(s.oy+nd.y)*scale
			nw, nh := max(1, nd.w*scale), max(1, nd.h*scale)
			if nd.parent >= 0 {
				parent := &s.nodes[nd.parent]
				px := x + (s.ox+parent.x+parent.w/2)*scale
				py := y + (s.oy+parent.y+parent.h/2)*scale
				p.Line(px, py, nx+nw/2, ny+nh/2, 1, t.Text.Alpha(.22))
			}
			p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, t.TextMuted, 1)
		}
		frame := ui.Rect{X: x + view.X*scale, Y: y + view.Y*scale, W: view.W * scale, H: view.H * scale}
		p.Fill(frame, t.Accent.Alpha(.10), 2)
		p.Stroke(frame, t.Accent, 2, 1.5)
	})
	// Keep a stable ratio when the viewport moves past the diagram edge.
	if dx, dy, down := box.Dragged(); down {
		if drag.scale == 0 {
			drag.scale = scale
		}
		box.Cursor(ui.CursorGrabbing)
		if dx != 0 || dy != 0 {
			return ui.Point{X: -dx / drag.scale, Y: -dy / drag.scale}
		}
	} else {
		drag.scale = 0
	}
	if box.Clicked() {
		if x, y, ok := box.PointerPosition(); ok {
			return ui.Point{X: view.X + view.W/2 - (x-ox)/scale, Y: view.Y + view.H/2 - (y-oy)/scale}
		}
	}
	return ui.Point{}
}
