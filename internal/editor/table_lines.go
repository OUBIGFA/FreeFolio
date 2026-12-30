package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// A line set stores disjoint indices in ascending order. Treat the slice
// as immutable so toolbar snapshots can safely share the selection.
type tableLineSet struct {
	anchor  int
	indices []int
}

func (sel tableSelection) indices() []int {
	if sel.multi != nil {
		return sel.multi.indices
	}
	return []int{sel.index}
}

func (sel tableSelection) intersects(start, span int) bool {
	if sel.multi == nil {
		return sel.index >= start && sel.index < start+span
	}
	lines := sel.multi.indices
	i, _ := slices.BinarySearch(lines, start)
	return i < len(lines) && lines[i] < start+span
}

func (sel tableSelection) matches(id string, rows bool, index int) bool {
	return sel.ok && sel.id == id && sel.rows == rows && sel.intersects(index, 1)
}

func (e *Editor) captureTableLine() *document.TableLineFocus {
	s := e.tableSel
	if !s.ok {
		return nil
	}
	line := &document.TableLineFocus{TableID: s.id, Rows: s.rows, Index: s.index, WithoutCaret: s.withoutCaret}
	if s.multi != nil {
		line.Indices = slices.Clone(s.multi.indices)
	}
	return line
}

func (e *Editor) restoreTableLine(line *document.TableLineFocus) {
	table := e.Engine.BlockByID(line.TableID)
	if table == nil || len(table.Children) == 0 {
		return
	}
	e.reveal = false
	e.tableSel = tableSelection{}
	// The redo snapshot may contain a text range selected after the edit.
	if e.Anchor != e.Caret {
		e.SetSelection(e.Caret, e.Caret)
	}
	s := tableSelection{id: line.TableID, rows: line.Rows, index: line.Index, ok: true}
	if len(line.Indices) > 1 {
		s.multi = &tableLineSet{indices: line.Indices}
	}
	// Restored handles are passive. Repeating Backspace must not delete
	// restored lines or edit the unrelated text behind the marker.
	e.tableHint = s
}

func (e *Editor) extendTableSelection(ev ui.InputEvent) bool {
	sel := e.tableSel
	d, ok := e.selectedLine()
	if !ok {
		return false
	}
	n := len(d.cols) - 1
	if sel.rows {
		n = len(d.rows) - 1
	}
	for i := range n {
		var bar ui.Rect
		if sel.rows {
			bar = rowBar(d, i)
		} else {
			barD := d
			barD.rect.Y, _ = e.stickyTableTop(d)
			bar = columnBar(barD, i)
		}
		if ev.X < bar.X || ev.X > bar.X+bar.W || ev.Y < bar.Y || ev.Y > bar.Y+bar.H {
			continue
		}
		anchor := sel.index
		if sel.multi != nil {
			anchor = sel.multi.anchor
		}
		indices := slices.Clone(sel.indices())
		if ev.Mods&ui.Shift != 0 {
			indices = indices[:0]
			for k := min(anchor, i); k <= max(anchor, i); k++ {
				indices = append(indices, k)
			}
		} else if j, exists := slices.BinarySearch(indices, i); exists {
			indices = slices.Delete(indices, j, j+1)
			if len(indices) == 0 {
				e.tableSel = tableSelection{}
				return true
			}
			i = indices[0]
		} else {
			indices = slices.Insert(indices, j, i)
			anchor = i
		}
		sel.index = i
		sel.multi = &tableLineSet{anchor: anchor, indices: indices}
		e.tableSel = sel
		return true
	}
	return false
}
