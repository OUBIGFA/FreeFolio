package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func blockIndexByID(blocks []*document.Block, id string) int {
	for i, b := range blocks {
		if b.ID == id {
			return i
		}
	}
	return -1
}
func (m *MindMap) branchSpan(e *Editor, nodeID string) (start, end int, ok bool) {
	if e == nil || e.Doc == nil || len(e.Doc.Blocks) == 0 || nodeID == "" {
		return 0, 0, false
	}
	if nodeID == m.title.ID {
		if nodeID == "__map_root__" {
			return 0, len(e.Doc.Blocks), true
		}
		idx := blockIndexByID(e.Doc.Blocks, nodeID)
		if idx < 0 {
			return 0, 0, false
		}
		return idx, len(e.Doc.Blocks), true
	}
	itemIdx := -1
	for i, it := range m.items {
		if it.ID == nodeID {
			itemIdx = i
			break
		}
	}
	if itemIdx < 0 {
		return 0, 0, false
	}
	start = blockIndexByID(e.Doc.Blocks, nodeID)
	if start < 0 {
		return 0, 0, false
	}
	baseDepth := m.items[itemIdx].Depth
	end = len(e.Doc.Blocks)
	for j := itemIdx + 1; j < len(m.items); j++ {
		if m.items[j].Depth <= baseDepth {
			if next := blockIndexByID(e.Doc.Blocks, m.items[j].ID); next > start {
				end = next
			}
			break
		}
	}
	return start, end, true
}
func (m *MindMap) siblingNodeID(nodeID string, dir int) string {
	if nodeID == "" || nodeID == m.title.ID {
		return ""
	}
	idx := -1
	for i, it := range m.items {
		if it.ID == nodeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ""
	}
	depth := m.items[idx].Depth
	if dir < 0 {
		for j := idx - 1; j >= 0; j-- {
			if m.items[j].Depth < depth {
				return ""
			}
			if m.items[j].Depth == depth {
				return m.items[j].ID
			}
		}
		return ""
	}
	for j := idx + 1; j < len(m.items); j++ {
		if m.items[j].Depth < depth {
			return ""
		}
		if m.items[j].Depth == depth {
			return m.items[j].ID
		}
	}
	return ""
}
func (m *MindMap) movedBranchOrder(e *Editor, nodeID string, dir int) []*document.Block {
	if e == nil || e.Doc == nil {
		return nil
	}
	sibID := m.siblingNodeID(nodeID, dir)
	if sibID == "" {
		return nil
	}
	a0, a1, okA := m.branchSpan(e, nodeID)
	b0, b1, okB := m.branchSpan(e, sibID)
	if !okA || !okB {
		return nil
	}
	if dir < 0 {
		a0, a1, b0, b1 = b0, b1, a0, a1
	}
	// [a0, a1) comes first, then whatever lies between, then [b0, b1).
	if a1 > b0 {
		return nil
	}
	blocks := e.Doc.Blocks
	next := make([]*document.Block, 0, len(blocks))
	next = append(next, blocks[:a0]...)
	next = append(next, blocks[b0:b1]...)
	next = append(next, blocks[a1:b0]...)
	next = append(next, blocks[a0:a1]...)
	next = append(next, blocks[b1:]...)
	// Exchanging differently nested nodes can adopt adjacent paragraphs.
	a, b := blocks[a0], blocks[b0]
	if a.Level != b.Level || a.Indent != b.Indent || isList(a.Kind) != isList(b.Kind) {
		return nil
	}
	return next
}
func (m *MindMap) moveBranch(e *Editor, nodeID string, dir int) bool {
	if e == nil || e.ReadOnly {
		return false
	}
	next := m.movedBranchOrder(e, nodeID, dir)
	if next == nil {
		return false
	}
	e.Engine.Edit(func() {
		e.Doc.Blocks = next
		e.Engine.FocusBlock(nodeID)
	})
	e.sync()
	m.selected = nodeID
	m.focusID = nodeID
	return true
}
func (m *MindMap) deleteBranch(e *Editor, nodeID string) bool {
	if e == nil || e.ReadOnly || nodeID == "" || nodeID == m.title.ID {
		return false
	}
	start, end, ok := m.branchSpan(e, nodeID)
	if !ok {
		return false
	}
	e.Engine.Edit(func() {
		blocks := e.Doc.Blocks
		next := make([]*document.Block, 0, max(1, len(blocks)-(end-start)))
		next = append(next, blocks[:start]...)
		next = append(next, blocks[end:]...)
		if len(next) == 0 {
			next = []*document.Block{document.NewBlock("paragraph", "")}
		}
		e.Doc.Blocks = next
		focusIdx := min(start, len(next)-1)
		e.Engine.FocusBlock(next[focusIdx].ID)
	})

	e.sync()
	m.focusID = nodeID
	return true
}
func (m *MindMap) nodeEdit(e *Editor, id string, ev ui.InputEvent) bool {
	if e.ReadOnly || id == "" || e.Composing() {
		return false
	}
	root := id == m.title.ID
	if !root && ev.Mods == ui.Alt && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) {
		dir := -1
		if ev.Key == ui.KeyDown {
			dir = 1
		}
		m.tree.Hold(id)
		if !m.moveBranch(e, id, dir) {
			m.tree.Release()
		}
		return true
	}
	if ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyDelete, ui.KeyBackspace:
		if root {
			return false
		}
		if !ev.Repeat && m.deleteBranch(e, id) {
			m.selected = e.Engine.LeafAt(e.Caret).Owner
			m.focusID = m.selected
		}
		return true
	case ui.KeyTab, ui.KeyEnter:
		if ev.Key == ui.KeyTab && m.selected != id {
			return false
		}
		_, at, ok := m.branchSpan(e, id)
		if !ok {
			return false
		}
		b := document.NewBlock("bullet", i18n.T("新主题"))
		child := ev.Key == ui.KeyTab || root
		if parent := e.blockByID(id); parent != nil {
			switch {
			case parent.Kind == "heading":
				b.Kind = "heading"
				b.Level = parent.Level
				if child {
					if b.Level >= 6 {
						b.Kind = "bullet"
						b.Level = 0
					} else {
						b.Level++
					}
				}
			case isList(parent.Kind):
				b.Kind = parent.Kind
				b.Indent = parent.Indent
				if child {
					if b.Indent >= 12 {
						return true
					}
					b.Indent++
				}
			case child:
				return false
			default:
				b.Kind = "paragraph"
				b.Indent = parent.Indent
			}
		}
		m.tree.SetFolded(id, false)
		e.Engine.InsertAt(at, b)
		e.sync()
		if leaf, ok := e.Engine.LeafByID(b.ID); ok {
			e.SetSelection(leaf.Start, leaf.End)
			m.selected = b.ID
			m.focusID = b.ID
		}
		return true
	}
	return false
}
