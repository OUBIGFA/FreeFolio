package editor

import "github.com/OUBIGFA/FreeFolio/internal/chrome/ui"

// Keep the same geometry for the header, column controls, links and pointer.
func (e *Editor) stickyTableTop(d decoration) (float32, float32) {
	top := d.rect.Y
	if e.noStickyTableHeaders || e.printing || e.viewport <= 0 || len(d.rows) < 3 || e.dragID != "" {
		return top, 0
	}
	h := float32(0)
	if d.hasHeaderRow {
		h = d.rows[1] - d.rows[0]
		// A tall header must not prevent access to the body.
		if h > e.viewport/2 {
			h = 0
		}
	}
	inset := float32(0)
	if !e.ReadOnly && (h > 0 || e.barsShown(d)) {
		inset = tableBar + tableBarGap + 6
	}
	if h == 0 && inset == 0 {
		return top, 0
	}
	y := min(e.Scroll.Y+inset, top+d.rect.H-h)
	if y <= top || y+h <= e.Scroll.Y {
		return top, 0
	}
	return y, h
}
func (e *Editor) headerSourceY(x, y float32) float32 {
	if e.Scroll.Y <= 0 || y > e.Scroll.Y+e.viewport/2+24 {
		return y
	}
	for i := range e.decorationSpace.between(y, y) {
		d := *e.indexedDecoration(i)
		if d.kind != "table" || x < d.rect.X || x >= d.rect.X+d.rect.W {
			continue
		}
		top, h := e.stickyTableTop(d)
		if y >= top && y < top+h {
			return d.rect.Y + y - top
		}
	}
	return y
}
func (e *Editor) tableCaretMargin() float32 {
	if r := e.rowAt(e.Caret); r != nil && r.leaf.Block.Kind == "cell" {
		if d, ok := e.tableDecoration(r.leaf.Owner); ok && len(d.rows) > 1 && r.rect.Y >= d.rows[1] {
			if top, h := e.stickyTableTop(d); top > d.rect.Y {
				return max(20, top-e.Scroll.Y+h+6)
			}
		}
	}
	return 20
}
func (e *Editor) paintTableHeaders(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if e.printing || e.viewport <= 0 {
		return
	}
	for i := range e.visibleDecorations(24) {
		d := *e.indexedDecoration(i)
		if d.kind != "table" || len(d.cols) < 2 {
			continue
		}
		top, h := e.stickyTableTop(d)
		if top > d.rect.Y && h > 0 {
			dy := top - d.rect.Y
			r := ui.Rect{X: bounds.X + d.rect.X, Y: bounds.Y + top, W: d.rect.W, H: h}
			// Clear the cells scrolling behind the column controls as well.
			coverTop := min(top, max(d.rect.Y, e.Scroll.Y))
			p.Fill(ui.Rect{X: r.X, Y: bounds.Y + coverTop, W: r.W, H: top - coverTop + h}, t.Background, 0)
			p.Fill(r, e.page.TableHeader, 0)
			p.Clip(r, 0, func() {
				for j := range e.rowSpace.between(d.rect.Y, d.rows[1]-.1) {
					row := *e.indexedRow(j)
					if row.leaf.Owner != d.id || row.rect.Y >= d.rows[1] {
						continue
					}
					if row.layout == nil {
						row = *e.ensureRow(j)
					}
					if row.layout == nil {
						continue
					}
					shifted := bounds
					shifted.Y += dy
					if color, ok := e.page.CellFills[row.leaf.Block.Background]; ok {
						cell := row.rect
						cell.X += bounds.X
						cell.Y += shifted.Y
						p.Fill(cell, color, 0)
					}
					row.layout.paintText(p, shifted, shifted.X+row.x, shifted.Y+row.y, t.Text)
					e.paintInline(p, shifted, row, t)
				}
			})
			p.Line(r.X, r.Y+h, r.X+r.W, r.Y+h, 1, e.page.TableLine)
		}
		if !e.ReadOnly && e.barsShown(d) {
			d.rect.Y = top
			for col := 0; col < len(d.cols)-1; col++ {
				bar := columnBar(d, col)
				ink := e.page.TableLine
				if e.tableSel.matches(d.id, false, col) || e.hovered(bar, 0) {
					ink = t.Accent
				}
				bar.X += bounds.X + 2
				bar.Y += bounds.Y + 3
				bar.W -= 4
				bar.H -= 6
				p.Fill(bar, ink, 2)
			}
		}
	}
}
