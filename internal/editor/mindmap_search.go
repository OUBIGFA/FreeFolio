package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mindmap"
)

// Find opens the map's search field from the toolbar, a focused node or
// the command palette. The document's own selection stays where it was.
func (m *MindMap) Find() {
	m.finding, m.focusSearch = true, true
}

func (m *MindMap) branchRange() (int, int) {
	first, ok := m.itemIndex[m.branch]
	if !ok || first < 0 {
		return 0, len(m.items)
	}
	end := first + 1
	for end < len(m.items) && m.items[end].Depth > m.items[first].Depth {
		end++
	}
	return first, end
}

func (m *MindMap) focusBranch(id string) {
	m.branch = id
	m.refreshFilter()
	m.CenterAndFit()
}

// As in Ramo's kept/open sets, retain the ancestors as bridges and
// temporarily open only those branches needed by the current view.
func (m *MindMap) refreshFilter() {
	m.filter = nil
	filtered := m.onlyMatches && len(m.matches) > 0
	if m.branch == "" && len(m.matches) == 0 {
		return
	}
	f := &mindmap.Filter{Open: make(map[string]bool)}
	if m.branch != "" || filtered {
		f.Keep = make(map[string]bool)
	}
	if m.branch != "" && !filtered {
		first, end := m.branchRange()
		for _, it := range m.items[first:end] {
			f.Keep[it.ID] = true
		}
		f.Open[m.branch] = true
	}
	// The first preceding node at each shallower depth is an ancestor.
	var parents []mindmap.Item
	for _, it := range m.items {
		for len(parents) > 0 && parents[len(parents)-1].Depth >= it.Depth {
			parents = parents[:len(parents)-1]
		}
		if it.ID == m.branch || filtered && m.hits[it.ID] || !filtered && len(m.matches) > 0 && it.ID == m.selected {
			if f.Keep != nil {
				f.Keep[it.ID] = true
			}
			for j := len(parents) - 1; j >= 0; j-- {
				parent := parents[j].ID
				if f.Open[parent] && parent != m.branch {
					break
				}
				f.Open[parent] = true
				if f.Keep != nil {
					f.Keep[parent] = true
				}
			}
		}
		parents = append(parents, it)
	}
	m.filter = f
}

func (m *MindMap) findNodes(e *Editor) {
	m.tree.Release()
	previous := m.selected
	query := strings.ToLower(strings.TrimSpace(m.query))
	changed := m.query != m.lastQuery
	m.lastQuery, m.searchRevision = m.query, m.layoutRevision
	m.matches, m.hits, m.match = nil, nil, 0
	if query != "" {
		m.hits = make(map[string]bool)
		check := func(it mindmap.Item) {
			text := it.Text
			if b := e.Engine.BlockByID(it.ID); b != nil {
				switch {
				case len(b.Children) > 0:
					doc := document.Document{Blocks: []*document.Block{b}}
					text = doc.PlainText()
				case !isWhiteboardBlock(b) && b.Text() != "":
					text = b.Text()
				}
			}
			if strings.Contains(strings.ToLower(text), query) {
				m.matches = append(m.matches, it.ID)
				m.hits[it.ID] = true
			}
		}
		if m.branch == "" {
			check(m.title)
		}
		first, end := m.branchRange()
		for _, it := range m.items[first:end] {
			check(it)
		}
	}
	if len(m.matches) > 0 {
		if !changed && m.hits[previous] {
			m.match = slices.Index(m.matches, previous)
		}
		m.selected = m.matches[m.match]
	} else if m.branch != "" {
		m.selected = m.branch
	} else {
		m.selected = m.caretOwner
	}
	m.refreshFilter()
	m.locatePending = true
}

func (m *MindMap) closeFind() {
	m.finding, m.focusSearch, m.onlyMatches = false, false, false
	m.matches, m.hits, m.lastQuery = nil, nil, ""
	if m.branch != "" {
		m.selected = m.branch
	} else {
		m.selected = m.caretOwner
	}
	m.refreshFilter()
	m.locatePending = true
	m.focusID = m.selected
}

func (m *MindMap) searchControls(c *ui.Context, e *Editor) {
	in := chrome.TextInput(c.Key("node-search"), &m.query).Label(i18n.T("搜索节点")).Placeholder(i18n.T("搜索节点")).Height(26).Grow(1).MinWidth(0)
	if m.focusSearch {
		in.Focus()
		m.focusSearch = false
	}
	if m.query != m.lastQuery || m.searchRevision != m.layoutRevision {
		m.findNodes(e)
	}
	count := len(m.matches)
	if strings.TrimSpace(m.query) != "" {
		current := 0
		if count > 0 {
			current = m.match + 1
		}
		ui.Text(c, fmt.Sprintf("%d/%d", current, count)).FontSize(12).TextColor(c.Theme().TextMuted).NoWrap().Shrink(0)
	}
	prev := mapControlButton(c, "map-prev", iconChevronUp, i18n.T("上一个")).Disabled(count == 0).Clicked() || in.Shortcut(ui.Shift, ui.KeyEnter)
	next := mapControlButton(c, "map-next", iconChevron, i18n.T("下一个")).Disabled(count == 0).Clicked() || in.Submitted()
	if count > 0 && (prev || next) {
		if prev {
			m.match = (m.match + count - 1) % count
		} else {
			m.match = (m.match + 1) % count
		}
		m.selected = m.matches[m.match]
		if !m.onlyMatches {
			m.refreshFilter()
		}
		m.locatePending = true
	}
	filter := mapControlButton(c, "map-filter", iconMapFilter, i18n.T("仅显示匹配路径")).Checked(m.onlyMatches)
	if m.onlyMatches {
		filter.Background(c.Theme().Accent.Alpha(.14))
	}
	if filter.Clicked() {
		m.onlyMatches = !m.onlyMatches
		m.refreshFilter()
		m.CenterAndFit()
	}
	if mapControlButton(c, "map-search-close", iconClose, i18n.T("关闭节点搜索")).Clicked() || in.Shortcut(0, ui.KeyEscape) {
		m.closeFind()
	}
}
