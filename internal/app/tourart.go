package app

import (
	"math"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// The tour's pictures: each step's card shows a small mock of the part
// of the window it is about, doing what the step says, drawn over the
// space's own tint. A picture runs in a loop that ends where it began,
// so it never jumps; with less motion wished for it shows one moment of
// the loop, the one that says most.

// tourArt is a picture: how long its loop takes, in seconds (0 plays it
// once and holds), and the moment shown without motion.
type tourArt struct {
	period, still float32
	paint         func(d *tourDraw)
}

var tourArts = map[string]tourArt{
	"welcome":   {4.8, 0.6, (*tourDraw).welcome},
	"spaces":    {4.6, 2.4, (*tourDraw).spaces},
	"theme":     {7, 1.2, (*tourDraw).theme},
	"swipe":     {4.4, 0.55, (*tourDraw).swipe},
	"bookmarks": {5.2, 3.2, (*tourDraw).bookmarks},
	"pins":      {5, 2.4, (*tourDraw).pins},
	"favorites": {5, 2.4, (*tourDraw).favorites},
	"done":      {0, 2, (*tourDraw).done},
}

type tourLayout struct {
	sidebarLeft bool
	sidebarEdge string
	threeCol    bool
}

// tourDraw draws a picture in r at t seconds into its loop.
type tourDraw struct {
	p      *ui.Painter
	r      ui.Rect
	t      float32
	tl     tourLook
	layout tourLayout
}

// paintTourArt draws the picture called id, its loop running from since.
func paintTourArt(p *ui.Painter, r ui.Rect, id string, tl tourLook, since time.Time, still bool, layout tourLayout) {
	art, ok := tourArts[id]
	if !ok {
		return
	}
	t := art.still
	if !still {
		t = float32(p.Now().Sub(since).Seconds())
		if art.period > 0 {
			t = float32(math.Mod(float64(t), float64(art.period)))
		}
		p.AnimationFrame()
	}
	art.paint(&tourDraw{p: p, r: r, t: t, tl: tl, layout: layout})
}

// seg is how far t is from a to b, from 0 to 1.
func seg(t, a, b float32) float32 { return min(max((t-a)/(b-a), 0), 1) }

// smooth eases x in and out.
func smooth(x float32) float32 { return x * x * (3 - 2*x) }

// pop eases x out past 1 and back, as something springing into place.
func pop(x float32) float32 {
	const c = 1.70158
	y := x - 1
	return 1 + (c+1)*y*y*y + c*y*y
}

// thereAndBack goes from 0 to 1 between a and b and back between c and d.
func thereAndBack(t, a, b, c, d float32) float32 {
	return smooth(seg(t, a, b)) * (1 - smooth(seg(t, c, d)))
}

func lerp(a, b, f float32) float32 { return a + (b-a)*f }

func lerpRect(a, b ui.Rect, f float32) ui.Rect {
	return ui.Rect{X: lerp(a.X, b.X, f), Y: lerp(a.Y, b.Y, f), W: lerp(a.W, b.W, f), H: lerp(a.H, b.H, f)}
}

// faded is c with k of its opacity.
func faded(c ui.Color, k float32) ui.Color { return c.Alpha(float32(c.A) / 255 * min(max(k, 0), 1)) }

// centered is a box w by h in the middle of the picture, dy lower.
func (d *tourDraw) centered(w, h, dy float32) ui.Rect {
	return ui.Rect{X: d.r.X + (d.r.W-w)/2, Y: d.r.Y + (d.r.H-h)/2 + dy, W: w, H: h}
}

func (d *tourDraw) dot(cx, cy, radius float32, c ui.Color) {
	d.p.Fill(ui.Rect{X: cx - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}, c, radius)
}

// panel is a flat surface of the mock.
func (d *tourDraw) panel(r ui.Rect, radius float32) {
	d.p.Fill(r, d.tl.panel, radius)
	d.p.Stroke(r, d.tl.border, radius, 1)
}

// row is a row of the mock's list: a document's icon in color c and a
// bar for its name, alpha of the way opaque.
func (d *tourDraw) row(r ui.Rect, c ui.Color, alpha float32) {
	s := min(r.H-10, 12)
	d.p.Fill(ui.Rect{X: r.X + 7, Y: r.Y + (r.H-s)/2, W: s, H: s}, faded(c, alpha), 3.5)
	d.p.Fill(ui.Rect{X: r.X + 7 + s + 7, Y: r.Y + r.H/2 - 2.5, W: (r.W - s - 28) * 0.72, H: 5}, d.tl.ink.Alpha(0.24*alpha), 2.5)
}

// sheet is a sheet of writing: a title and lines.
func (d *tourDraw) sheet(r ui.Rect, lines int) {
	d.p.Fill(r, d.tl.paper, workspaceCardRadius)
	edges := workspaceSides(d.layout.sidebarEdge == "", d.layout.sidebarLeft)
	edges.bottom = d.layout.sidebarEdge != "top"
	edges.border(d.tl.cardBorder).paint(d.p, r)
	pad := min(r.W*0.12, 16)
	d.p.Fill(ui.Rect{X: r.X + pad, Y: r.Y + pad, W: (r.W - 2*pad) * 0.5, H: 6}, d.tl.paperInk.Alpha(0.7), 3)
	for i := range lines {
		w := (r.W - 2*pad) * []float32{1, 0.86, 0.94, 0.6}[i%4]
		d.p.Fill(ui.Rect{X: r.X + pad, Y: r.Y + pad + 16 + float32(i)*10, W: w, H: 4}, d.tl.paperInk.Alpha(0.14), 2)
	}
}

// pointer is the mouse's arrow with its tip at x, y.
func (d *tourDraw) pointer(x, y, alpha float32) {
	path := &ui.Path{}
	for i, pt := range [][2]float32{{0, 0}, {0, 15}, {4.2, 11.2}, {6.8, 17}, {9.2, 16}, {6.6, 10.3}, {11.6, 10.3}} {
		if i == 0 {
			path.MoveTo(x+pt[0], y+pt[1])
		} else {
			path.LineTo(x+pt[0], y+pt[1])
		}
	}
	path.Close()
	d.p.FillPath(path, black.Alpha(0.86*alpha))
	d.p.StrokePath(path, 1.2, white.Alpha(0.95*alpha))
}

// miniWindow paints a miniature FreeFolio workspace using the real neutral
// stepped surfaces and shared dividers. It returns the sidebar and page rects.
func (d *tourDraw) miniWindow(win ui.Rect, sideW float32, showNoteList bool) (side, page, bar ui.Rect) {
	tl := d.tl
	w := dividerWidth(d.p)
	d.p.Fill(win, tl.chrome, 10)
	d.p.Clip(win, 10, func() {
		if d.layout.sidebarEdge != "" {
			barH := float32(18)
			if d.layout.sidebarEdge == "bottom" {
				bar = ui.Rect{X: win.X, Y: win.Y + win.H - barH, W: win.W, H: barH}
				page = ui.Rect{X: win.X + 6, Y: win.Y + 14, W: win.W - 12, H: win.H - barH - 14}
				side = ui.Rect{X: win.X + 6, Y: bar.Y + 2, W: win.W - 12, H: barH - 4}
				d.p.Fill(ui.Rect{X: win.X, Y: bar.Y, W: win.W, H: w}, tl.divider, 0)
				return
			} else {
				side = ui.Rect{X: win.X + 6, Y: win.Y + 14, W: win.W - 12, H: barH}
				page = ui.Rect{X: win.X + 6, Y: side.Y + side.H + 5, W: win.W - 12, H: win.H - (side.Y + side.H - win.Y) - 11}
				bar = side
			}
			d.p.Fill(side, tl.surface, 5)
			d.p.Stroke(side, tl.border, 5, 1)
			return
		}
		barH := float32(16)
		if win.H < 100 {
			barH = 14
		}
		bodyH := win.H - barH
		noteW := float32(0)
		if showNoteList {
			noteW = 36
		}
		const outer = float32(6)
		if d.layout.sidebarLeft {
			side = ui.Rect{X: win.X, Y: win.Y, W: sideW, H: bodyH}
			d.p.Fill(side, tl.sidebar, 0)
			d.p.Fill(ui.Rect{X: side.X + side.W - w, Y: win.Y, W: w, H: bodyH}, tl.divider, 0)
			if noteW > 0 {
				note := ui.Rect{X: side.X + side.W, Y: win.Y, W: noteW, H: bodyH}
				d.p.Fill(note, tl.noteList, 0)
				d.p.Fill(ui.Rect{X: note.X + note.W - w, Y: win.Y, W: w, H: bodyH}, tl.divider, 0)
			}
			px := win.X + sideW + noteW
			page = ui.Rect{X: px, Y: win.Y + 14, W: win.X + win.W - px - outer, H: bodyH - 14}
		} else {
			side = ui.Rect{X: win.X + win.W - sideW, Y: win.Y, W: sideW, H: bodyH}
			d.p.Fill(side, tl.sidebar, 0)
			d.p.Fill(ui.Rect{X: side.X, Y: win.Y, W: w, H: bodyH}, tl.divider, 0)
			if noteW > 0 {
				note := ui.Rect{X: side.X - noteW, Y: win.Y, W: noteW, H: bodyH}
				d.p.Fill(note, tl.noteList, 0)
				d.p.Fill(ui.Rect{X: note.X, Y: win.Y, W: w, H: bodyH}, tl.divider, 0)
			}
			page = ui.Rect{X: win.X + outer, Y: win.Y + 14, W: win.W - sideW - noteW - outer, H: bodyH - 14}
		}
		bar = ui.Rect{X: win.X, Y: win.Y + bodyH, W: win.W, H: barH}
		d.p.Fill(ui.Rect{X: win.X, Y: bar.Y, W: win.W, H: w}, tl.divider, 0)
	})
	d.p.Stroke(win, tl.border, 10, 1)
	return side, page, bar
}

// welcome is the whole window, its parts lighting up in the order the
// tour visits them: the spaces, the favorites, the pinned, the page.
func (d *tourDraw) welcome() {
	tl := d.tl
	win := d.centered(240, 132, 0)
	glow := func(i int) float32 {
		at := float32(i) * 1.2
		return thereAndBack(d.t, at, at+0.35, at+0.9, at+1.2)
	}
	lit := func(k float32, base float32) ui.Color { return tl.ink.Alpha(base).Mix(tl.accent, k) }
	side, page, bar := d.miniWindow(win, 76, d.layout.threeCol)
	if d.layout.sidebarEdge != "" {
		k := glow(0)
		for i := range 3 {
			c := tl.ink.Alpha(0.25)
			if i == 0 {
				c = tl.accent
			}
			d.dot(side.X+side.W/2+float32(i-1)*14, side.Y+side.H/2, 3+0.8*k, c.Mix(tl.accent, k))
		}
		d.p.Fill(ui.Rect{X: side.X + 6, Y: side.Y + (side.H-8)/2, W: 44, H: 8}, lit(glow(1), 0.14), 4)
		d.p.Fill(ui.Rect{X: side.X + side.W - 46, Y: side.Y + (side.H-8)/2, W: 26, H: 8}, tl.ink.Alpha(0.1), 4)
		d.p.Icon(iconStickyPlus, ui.Rect{X: side.X + side.W - 16, Y: side.Y + (side.H-10)/2, W: 10, H: 10}, tl.ink)
	} else {
		inX, inW := side.X+8, side.W-16
		// The favorites' tiles.
		k := glow(1)
		tileW := (inW - 4) / 2
		for i := range 2 {
			d.p.Fill(ui.Rect{X: inX + float32(i)*(tileW+4), Y: side.Y + 14, W: tileW, H: 16}, lit(k, 0.12), 4)
		}
		// The pinned rows, the line, the rest.
		k = glow(2)
		for i := range 2 {
			d.p.Fill(ui.Rect{X: inX, Y: side.Y + 37 + float32(i)*11, W: inW, H: 7}, lit(k, 0.14), 3)
		}
		d.p.Fill(ui.Rect{X: inX + 2, Y: side.Y + 62, W: inW - 4, H: 1}, tl.divider, 0)
		for i := range 2 {
			d.p.Fill(ui.Rect{X: inX, Y: side.Y + 69 + float32(i)*11, W: inW * 0.78, H: 7}, tl.ink.Alpha(0.1), 3)
		}
		// Shared bottom utility bar: left history dots, centered space capsule,
		// right search field + sticky note icon.
		for i := range 3 {
			d.dot(bar.X+10+float32(i)*7, bar.Y+bar.H/2, 1.5, tl.ink.Alpha(0.28))
		}
		k = glow(0)
		capsuleW := float32(52)
		capsule := ui.Rect{X: bar.X + (bar.W-capsuleW)/2, Y: bar.Y + 2.5, W: capsuleW, H: bar.H - 4.5}
		d.p.Fill(capsule, tl.surface, 4)
		d.p.Stroke(capsule, tl.border, 4, 1)
		for i := range 3 {
			c := tl.ink.Alpha(0.24)
			if i == 0 {
				c = tl.accent
			}
			d.dot(capsule.X+14+float32(i)*12, capsule.Y+capsule.H/2, 2.5+0.6*k, c.Mix(tl.accent, k))
		}
		search := ui.Rect{X: bar.X + bar.W - 56, Y: bar.Y + 3, W: 30, H: bar.H - 6}
		d.p.Fill(search, tl.surface, 3.5)
		d.p.Stroke(search, tl.border, 3.5, 1)
		d.p.Icon(iconStickyPlus, ui.Rect{X: bar.X + bar.W - 22, Y: bar.Y + (bar.H-9)/2, W: 9, H: 9}, tl.ink)
	}
	d.sheet(page, 5)
	// A bookmark/highlight accent in the page's writing.
	k := glow(3)
	d.p.Fill(ui.Rect{X: page.X + 14, Y: page.Y + page.H - 22, W: 34, H: 9}, tl.accent.Alpha(0.16+0.5*k), 3)
}

// spaces is the foot of the sidebar: the pointer presses +, a new space
// takes its place among the others and the space's accent updates.
func (d *tourDraw) spaces() {
	tl, t := d.tl, d.t
	k := thereAndBack(t, 1.25, 1.75, 3.7, 4.2)
	tint := tl.accent.Mix(tl.alt, k)
	win := d.centered(164, 82, -24)
	side, page, barRect := d.miniWindow(win, 50, false)
	if d.layout.sidebarEdge == "" {
		d.dot(side.X+13, side.Y+14, 4, tint)
		d.p.Fill(ui.Rect{X: side.X + 21, Y: side.Y + 12, W: 18, H: 4}, tl.ink.Alpha(0.32), 2)
		for i := range 3 {
			row := ui.Rect{X: side.X + 6, Y: side.Y + 24 + float32(i)*12, W: side.W - 12, H: 8}
			if i == 0 {
				d.p.Fill(row, tint.Alpha(0.16), 3)
				d.p.Fill(ui.Rect{X: row.X + 4, Y: row.Y + 2.5, W: row.W * 0.65, H: 4}, tint, 2)
			} else {
				d.p.Fill(ui.Rect{X: row.X + 4, Y: row.Y + 2.5, W: row.W * 0.58, H: 4}, tl.ink.Alpha(0.22), 2)
			}
		}
		d.dot(barRect.X+barRect.W/2, barRect.Y+barRect.H/2, 3.2, tint)
		d.p.Icon(iconStickyPlus, ui.Rect{X: barRect.X + barRect.W - 16, Y: barRect.Y + (barRect.H-9)/2, W: 9, H: 9}, tl.ink)
	} else {
		d.dot(side.X+side.W/2, side.Y+side.H/2, 4, tint)
		d.p.Icon(iconStickyPlus, ui.Rect{X: side.X + side.W - 16, Y: side.Y + (side.H-10)/2, W: 10, H: 10}, tl.ink)
	}
	d.sheet(page, 3)

	bar := d.centered(228, 38, 50)
	d.panel(bar, 10)
	cy := bar.Y + bar.H/2
	slot := func(i int) float32 { return bar.X + 34 + float32(i)*38 }
	d.dot(slot(0), cy, lerp(7.5, 6, k), tl.accent.Mix(tl.ink.Alpha(0.3), k))
	d.dot(slot(1), cy, 6, tl.ink.Alpha(0.3))
	d.dot(slot(2), cy, 6, tl.ink.Alpha(0.3))
	if k > 0 {
		d.dot(slot(3), cy, 7.5*pop(min(k, 1)), tl.alt)
	}
	// The + and the pointer pressing it.
	px := bar.X + bar.W - 24
	over := thereAndBack(t, 0.8, 1.0, 3.3, 3.6)
	d.dot(px, cy, 12, tl.ink.Alpha(0.1*over))
	d.p.Line(px-5, cy, px+5, cy, 1.8, tl.ink.Alpha(0.65))
	d.p.Line(px, cy-5, px, cy+5, 1.8, tl.ink.Alpha(0.65))
	if press := seg(t, 1.15, 1.6); press > 0 && press < 1 {
		g := 12 + 10*press
		d.p.Stroke(ui.Rect{X: px - g, Y: cy - g, W: 2 * g, H: 2 * g}, tl.ink.Alpha(0.4*(1-press)), g, 1.5)
	}
	move := thereAndBack(t, 0.25, 1.0, 3.4, 4.3)
	d.pointer(lerp(bar.X+bar.W/2-20, px-2, move), lerp(bar.Y-26, cy-1, move), 1)
}

// theme mirrors the real space color card (2D color canvas, hue bar, and preset
// swatches) beside a miniature FreeFolio window whose space icon and active
// sidebar item follow the chosen color.
func (d *tourDraw) theme() {
	tl := d.tl
	pad := ui.Rect{X: d.r.X + 42, Y: d.r.Y + (d.r.H-112)/2, W: 112, H: 112}
	d.panel(pad, 10)
	swatches := []ui.Color{
		ui.Hex("#EF4444"), ui.Hex("#F97316"), ui.Hex("#EAB308"), ui.Hex("#22C55E"), ui.Hex("#14B8A6"), ui.Hex("#3B82F6"),
		ui.Hex("#6366F1"), ui.Hex("#A855F7"), ui.Hex("#EC4899"), ui.Hex("#92400E"), ui.Hex("#64748B"), ui.Hex("#18181B"),
	}
	cycle := d.t / 7 * 4
	activeIdx := int(cycle) % 4
	nextIdx := (activeIdx + 1) % 4
	pickOrder := []int{5, 3, 1, 7}
	fromCol := swatches[pickOrder[activeIdx]]
	toCol := swatches[pickOrder[nextIdx]]
	blend := smooth(seg(cycle-float32(int(cycle)), 0.72, 1.0))
	col := fromCol.Mix(toCol, blend)

	// Miniature color field + hue strip.
	field := ui.Rect{X: pad.X + 9, Y: pad.Y + 9, W: pad.W - 18, H: 44}
	d.p.Fill(field, col.Alpha(0.22), 6)
	d.p.Fill(ui.Rect{X: field.X + field.W*0.35, Y: field.Y, W: field.W * 0.65, H: field.H}, col.Alpha(0.42), 6)
	d.p.Stroke(field, tl.border, 6, 1)
	knobX := field.X + 14 + (field.W-28)*(0.25+0.55*smooth(seg(cycle-float32(int(cycle)), 0, 0.72)))
	knobY := field.Y + 14 + (field.H-28)*0.35
	d.dot(knobX, knobY, 5.5, white)
	d.p.Stroke(ui.Rect{X: knobX - 5.5, Y: knobY - 5.5, W: 11, H: 11}, black.Alpha(0.22), 5.5, 1)
	d.dot(knobX, knobY, 3.8, col)

	// Hue strip.
	hueBar := ui.Rect{X: pad.X + 9, Y: field.Y + field.H + 7, W: pad.W - 18, H: 6}
	segW := hueBar.W / 6
	for i := range 6 {
		d.p.Fill(ui.Rect{X: hueBar.X + float32(i)*segW, Y: hueBar.Y, W: segW + 0.5, H: hueBar.H}, swatches[i], 3)
	}

	// 2x6 preset color pills matching spaceeditor.go.
	const cols = 6
	pillGap := float32(3)
	pillW := (pad.W - 18 - float32(cols-1)*pillGap) / cols
	for i, sw := range swatches {
		row, colIdx := i/cols, i%cols
		pr := ui.Rect{
			X: pad.X + 9 + float32(colIdx)*(pillW+pillGap),
			Y: hueBar.Y + hueBar.H + 8 + float32(row)*14,
			W: pillW,
			H: 10,
		}
		d.p.Fill(pr, sw, 3)
		if i == pickOrder[activeIdx] {
			d.p.Stroke(ui.Rect{X: pr.X - 1.5, Y: pr.Y - 1.5, W: pr.W + 3, H: pr.H + 3}, tl.ink.Alpha(0.55), 4, 1)
		}
	}

	win := ui.Rect{X: pad.X + pad.W + 20, Y: pad.Y, W: 142, H: 112}
	side, page, barRect := d.miniWindow(win, 46, false)
	if d.layout.sidebarEdge == "" {
		d.dot(side.X+12, side.Y+14, 4.5, col)
		d.p.Fill(ui.Rect{X: side.X + 20, Y: side.Y + 12, W: 18, H: 4}, tl.ink.Alpha(0.35), 2)
		for i := range 4 {
			row := ui.Rect{X: side.X + 6, Y: side.Y + 24 + float32(i)*14, W: side.W - 12, H: 10}
			if i == 0 {
				d.p.Fill(row, col.Alpha(0.16), 3.5)
				d.p.Fill(ui.Rect{X: row.X + 4, Y: row.Y + 3, W: row.W - 10, H: 4}, col, 2)
			} else {
				d.p.Fill(ui.Rect{X: row.X + 4, Y: row.Y + 3, W: (row.W - 10) * (0.85 - float32(i%2)*0.2), H: 4}, tl.ink.Alpha(0.22), 2)
			}
		}
		d.dot(barRect.X+barRect.W/2, barRect.Y+barRect.H/2, 3.5, col)
	} else {
		d.dot(side.X+side.W/2, side.Y+side.H/2, 4, col)
	}
	d.sheet(page, 4)
}

// swipe is the sidebar's list paging to the next space under two
// fingers, and back.
func (d *tourDraw) swipe() {
	tl, t := d.tl, d.t
	k := thereAndBack(t, 0.7, 1.5, 2.9, 3.7)
	box := d.centered(172, 116, -10)
	d.p.Fill(box, tl.sidebar, 10)
	d.p.Stroke(box, tl.border, 10, 1)
	d.p.Clip(box, 10, func() {
		for i, c := range []ui.Color{tl.accent, tl.alt} {
			x := box.X + (float32(i)-k)*box.W
			d.dot(x+19, box.Y+18, 5.5, c)
			d.p.Fill(ui.Rect{X: x + 31, Y: box.Y + 15, W: 52, H: 6}, tl.ink.Alpha(0.42), 3)
			for j := range 3 {
				row := ui.Rect{X: x + 8, Y: box.Y + 32 + float32(j)*25, W: box.W - 16, H: 22}
				if j == 0 {
					d.p.Fill(row, c.Alpha(0.14), 6)
				}
				d.row(row, c, 0.85)
			}
		}
	})
	for i, c := range []ui.Color{tl.accent, tl.alt} {
		on := k
		if i == 0 {
			on = 1 - k
		}
		d.dot(box.X+box.W/2+float32(i*2-1)*8, box.Y+box.H+13, lerp(3, 4.2, on), tl.ink.Alpha(0.25).Mix(c, on))
	}
	// Two fingers, going left to page on and right to page back.
	fingers := func(alpha, x float32) {
		if alpha <= 0 {
			return
		}
		for i := range 2 {
			cx, cy := box.X+box.W/2+x+float32(i)*17, box.Y+84-float32(i)*9
			d.dot(cx, cy, 9, white.Alpha(0.55*alpha))
			d.p.Stroke(ui.Rect{X: cx - 9, Y: cy - 9, W: 18, H: 18}, white.Alpha(0.9*alpha), 9, 1.2)
		}
	}
	fingers(seg(t, 0.4, 0.6)*(1-seg(t, 1.5, 1.7)), lerp(30, -44, smooth(seg(t, 0.65, 1.45))))
	fingers(seg(t, 2.6, 2.8)*(1-seg(t, 3.7, 3.9)), lerp(-44, 30, smooth(seg(t, 2.85, 3.65))))
}

// ribbon is a bookmark's mark, w by h with its top left at x, y: filled,
// or its outline.
func (d *tourDraw) ribbon(x, y, w, h float32, c ui.Color, filled bool) {
	path := &ui.Path{}
	path.MoveTo(x, y).LineTo(x+w, y).LineTo(x+w, y+h).LineTo(x+w/2, y+h*0.72).LineTo(x, y+h).Close()
	if filled {
		d.p.FillPath(path, c)
	} else {
		d.p.StrokePath(path, 1.3, c)
	}
}

// bookmarks is a sheet: the pointer goes to the margin beside a
// paragraph, where the hollow mark shows, and presses it; the mark fills
// and the outline's list of bookmarks comes with the paragraph in it.
func (d *tourDraw) bookmarks() {
	tl, t := d.tl, d.t
	page := d.centered(236, 124, -6)
	d.p.Fill(page, tl.paper, 10)
	ink := tl.paperInk
	x, y := page.X+18, page.Y+18
	marked := thereAndBack(t, 1.3, 1.55, 4.5, 4.9)
	// The paragraph bookmarked, lit for a moment as the mark lands.
	para := ui.Rect{X: x - 6, Y: y + 31, W: 176, H: 26}
	d.p.Fill(para, tl.accent.Alpha(0.12*marked), 5)
	d.p.Fill(ui.Rect{X: x, Y: y, W: 96, H: 7}, ink.Alpha(0.7), 3.5)
	for i, w := range []float32{164, 150, 164, 112, 158, 90} {
		d.p.Fill(ui.Rect{X: x, Y: y + 20 + float32(i)*8 + float32(i/2)*8, W: w, H: 4}, ink.Alpha(0.14), 2)
	}
	mx, my := page.X+page.W-30, para.Y+5
	hover := thereAndBack(t, 0.75, 1.0, 4.5, 4.9)
	d.ribbon(mx, my, 11, 15, ink.Alpha(0.32*hover*(1-marked)), false)
	if marked > 0 {
		k := pop(min(marked, 1))
		d.ribbon(mx+5.5*(1-k), my+7.5*(1-k), 11*k, 15*k, tl.accent, true)
	}
	if press := seg(t, 1.2, 1.65); press > 0 && press < 1 {
		g := 8 + 10*press
		d.p.Stroke(ui.Rect{X: mx + 5.5 - g, Y: my + 7.5 - g, W: 2 * g, H: 2 * g}, tl.accent.Alpha(0.5*(1-press)), g, 1.5)
	}
	// The outline's bookmarks, with the paragraph listed.
	if k := thereAndBack(t, 2.1, 2.5, 4.4, 4.8); k > 0 {
		list := ui.Rect{X: page.X - 22, Y: page.Y + page.H - 50 + (1-k)*8, W: 150, H: 64}
		d.p.Fill(list, faded(tl.paper, k), 10)
		d.p.Stroke(list, ink.Alpha(0.12*k), 10, 1)
		d.p.Text(list.X+12, list.Y+9, i18n.T("书签 · 1"), 11, ink.Alpha(0.55*k))
		row := ui.Rect{X: list.X + 6, Y: list.Y + 31, W: list.W - 12, H: 24}
		d.p.Fill(row, tl.accent.Alpha(0.1*k), 6)
		d.ribbon(row.X+8, row.Y+6, 8.5, 12, faded(tl.accent, k), true)
		d.p.Fill(ui.Rect{X: row.X + 25, Y: row.Y + 9.5, W: 88, H: 5}, ink.Alpha(0.34*k), 2.5)
	}
	move := thereAndBack(t, 0.3, 1.0, 3.5, 4.3)
	d.pointer(lerp(page.X+96, mx+4, move), lerp(page.Y+page.H-22, my+6, move), 1)
}

// listBox is the mock list the pins and the favorites happen in.
func (d *tourDraw) listBox() ui.Rect {
	box := d.centered(200, 140, 0)
	d.panel(box, 12)
	return box
}

// lifted draws what the pointer carries, on the mock's paper with a subtle
// outline, lift of the way up.
func (d *tourDraw) lifted(r ui.Rect, radius, lift float32) {
	d.p.Fill(r, d.tl.paper, radius)
	d.p.Stroke(r, d.tl.ink.Alpha(0.14+0.10*lift), radius, 1)
}

// pins is the list: a row is dragged over the line into the pinned,
// where it gets its pin, and later back.
func (d *tourDraw) pins() {
	tl, t := d.tl, d.t
	k := thereAndBack(t, 0.9, 1.7, 3.3, 4.1)
	lift := max(seg(t, 0.6, 0.9)*(1-seg(t, 1.7, 2.0)), seg(t, 3.0, 3.3)*(1-seg(t, 4.1, 4.4)))
	box := d.listBox()
	const rowH, pitch = 24, 27
	x, w := box.X+8, box.W-16
	top := box.Y + 9
	low := top + pitch + 13
	pin := func(r ui.Rect, alpha float32) {
		d.p.Icon(iconPin, ui.Rect{X: r.X + r.W - 19, Y: r.Y + (r.H-11)/2, W: 11, H: 11}, faded(tl.accent, alpha))
	}
	first := ui.Rect{X: x, Y: top, W: w, H: rowH}
	d.row(first, tl.accent, 0.9)
	pin(first, 1)
	lineY := top + pitch + 4 + pitch*k
	d.p.Fill(ui.Rect{X: x + 8, Y: lineY, W: w - 16, H: 1}, tl.ink.Alpha(0.16), 0)
	d.row(ui.Rect{X: x, Y: low + pitch*k, W: w, H: rowH}, tl.alt2, 0.8)
	d.row(ui.Rect{X: x, Y: low + 2*pitch, W: w, H: rowH}, tl.ink.Alpha(0.5), 0.8)
	moving := ui.Rect{X: x + 3*lift, Y: lerp(low+pitch, top+pitch, k), W: w, H: rowH}
	d.lifted(moving, 7, lift)
	d.row(moving, tl.alt, 1)
	pin(moving, k)
	if lift > 0 {
		d.pointer(moving.X+w*0.56, moving.Y+rowH*0.55, lift)
	}
}

// favorites is the list under the favorites' tiles: a row is dragged up
// among them and becomes a tile, the others making room, and later back.
func (d *tourDraw) favorites() {
	tl, t := d.tl, d.t
	k := thereAndBack(t, 0.9, 1.7, 3.3, 4.1)
	lift := max(seg(t, 0.6, 0.9)*(1-seg(t, 1.7, 2.0)), seg(t, 3.0, 3.3)*(1-seg(t, 4.1, 4.4)))
	box := d.listBox()
	const rowH, pitch, tileH, gap = 24, 27, 32, 6
	x, w := box.X+8, box.W-16
	top := box.Y + 9
	low := top + tileH + 14
	tileW := lerp((w-gap)/2, (w-2*gap)/3, k)
	tile := func(i int) ui.Rect { return ui.Rect{X: x + float32(i)*(tileW+gap), Y: top, W: tileW, H: tileH} }
	for i, c := range []ui.Color{tl.accent, tl.alt2} {
		r := tile(i)
		d.p.Fill(r, tl.ink.Alpha(0.08), 9)
		d.p.Fill(ui.Rect{X: r.X + r.W/2 - 6.5, Y: r.Y + r.H/2 - 6.5, W: 13, H: 13}, faded(c, 0.9), 4)
	}
	d.row(ui.Rect{X: x, Y: low + pitch - pitch*k, W: w, H: rowH}, tl.ink.Alpha(0.5), 0.8)
	d.row(ui.Rect{X: x, Y: low + 2*pitch - pitch*k, W: w, H: rowH}, tl.ink.Alpha(0.5), 0.8)
	// The row on its way to the third tile: its icon goes to the middle
	// as its name fades.
	from := ui.Rect{X: x + 3*lift, Y: low, W: w, H: rowH}
	r := lerpRect(from, tile(2), k)
	d.lifted(r, lerp(7, 9, k), lift)
	s := lerp(12, 13, k)
	d.p.Fill(ui.Rect{X: lerp(r.X+7, r.X+r.W/2-s/2, k), Y: r.Y + (r.H-s)/2, W: s, H: s}, tl.alt, 3.5)
	d.p.Fill(ui.Rect{X: r.X + 26, Y: r.Y + r.H/2 - 2.5, W: (w - 40) * 0.72 * (1 - k), H: 5}, tl.ink.Alpha(0.24*(1-k)), 2.5)
	if star := seg(t, 1.7, 2.1) * (1 - seg(t, 3.0, 3.25)); star > 0 {
		size := 12 * pop(star)
		d.p.Icon(iconStar, ui.Rect{X: r.X + r.W - 5 - size/2, Y: r.Y - 5 - size/2 + 6, W: size, H: size}, tl.accent)
	}
	if lift > 0 {
		d.pointer(r.X+r.W*0.56, r.Y+r.H*0.55, lift)
	}
}

// done is a check drawn in a disc of the accent, with stars twinkling
// round it.
func (d *tourDraw) done() {
	tl, t := d.tl, d.t
	cx, cy := d.r.X+d.r.W/2, d.r.Y+d.r.H/2
	radius := 34 * pop(seg(t, 0, 0.5))
	d.dot(cx, cy, radius+7, tl.accent.Alpha(0.18))
	d.dot(cx, cy, radius, tl.accent)
	if f := smooth(seg(t, 0.35, 0.85)); f > 0 {
		check := &ui.Path{}
		check.MoveTo(cx-14, cy+1).LineTo(cx-4, cy+11).LineTo(cx+15, cy-10)
		check.Trim(0, f)
		d.p.StrokePath(check, 5, white)
	}
	for i, s := range [][3]float32{{-78, -30, 22}, {72, -44, 16}, {90, 22, 26}, {-62, 40, 15}, {-112, 8, 12}, {46, 54, 12}} {
		k := smooth(seg(t, 0.5+float32(i)*0.08, 0.9+float32(i)*0.08))
		pulse := float32(0.75 + 0.25*math.Sin(float64(t)*2.4+float64(i)*1.3))
		star(d.p, cx+s[0], cy+s[1], s[2]*k*pulse, faded(tl.ink.Mix(tl.accent, 0.5), 0.75*k))
	}
}

// star fills a four-point star with concave sides, size across.
func star(p *ui.Painter, cx, cy, size float32, c ui.Color) {
	r := size / 2
	k := r * 0.1
	path := &ui.Path{}
	path.MoveTo(cx, cy-r)
	path.QuadTo(cx+k, cy-k, cx+r, cy)
	path.QuadTo(cx+k, cy+k, cx, cy+r)
	path.QuadTo(cx-k, cy+k, cx-r, cy)
	path.QuadTo(cx-k, cy-k, cx, cy-r)
	path.Close()
	p.FillPath(path, c)
}
