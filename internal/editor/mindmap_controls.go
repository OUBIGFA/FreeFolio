package editor

import (
	"fmt"
	"math"
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mindmap"
)

type MapLayout struct {
	ID, Name string
	icon     *ui.SVG
}

// MapLayouts keeps the palette and the toolbar in the same order.
func MapLayouts() []MapLayout {
	return []MapLayout{
		{mindmap.LayoutSingle, i18n.T("单侧布局"), iconMapOneSide},
		{mindmap.LayoutBoth, i18n.T("双侧布局"), iconMapBothSides},
		{mindmap.LayoutOrg, i18n.T("组织结构图"), iconMapOrg},
		{mindmap.LayoutTree, i18n.T("树形图"), iconMapTree},
		{mindmap.LayoutTimeline, i18n.T("时间轴"), iconMapTimeline},
	}
}

func mapLayoutSwitch(c *ui.Context, layout string, compact bool, set func(string)) {
	list := MapLayouts()
	selected := max(0, slices.IndexFunc(list, func(opt MapLayout) bool { return opt.ID == layout }))
	if compact {
		b := mapControlButton(c, "map-layout", list[selected].icon, i18n.T("导图布局"))
		chrome.Menu(c, b, func(menu *ui.Menu) {
			for i, opt := range list {
				if menu.Item(opt.Name).Radio(i == selected).Chosen() {
					set(opt.ID)
				}
			}
		})
		return
	}
	t := c.Theme()
	parts := ui.SegmentedBase(c.Key("map-layout"), &selected, len(list))
	parts.Track.Label(i18n.T("导图布局")).AlignItems(ui.Stretch).Padding(3).Radius(8).Shrink(0).Background(t.Surface).Children(func() {
		for i, opt := range list {
			segment := parts.Segment(i).Size(25, 22).Center().Radius(6).Label(opt.Name).Tooltip(opt.Name)
			ink := t.TextMuted
			if i == selected {
				segment.Background(t.Accent.Alpha(.13))
				ink = t.Accent
			} else if segment.Hovered() {
				segment.Background(t.SurfaceHover)
			}
			segment.Children(func() { ui.Icon(c, opt.icon).FontSize(16).TextColor(ink) })
		}
	})
	if list[selected].ID != layout {
		set(list[selected].ID)
	}
}

func (m *MindMap) resetZoom() {
	m.autoFit, m.fitRequested = false, false
	m.zoom = 1
	m.locatePending = true
}

func (m *MindMap) toggleFolds() {
	if m.HasFolded() {
		m.UnfoldAll()
	} else {
		m.CollapseBranches()
	}
}

func (m *MindMap) mapMenu(menu *ui.Menu, room float32) {
	if menu.Item(i18n.T("显示导图缩略图")).Checked(m.overview).Chosen() {
		m.overview = !m.overview
	}
	if m.branch == "" {
		if menu.Item(i18n.T("聚焦当前分支")).Disabled(m.selected == "" || m.selected == m.title.ID).Chosen() {
			m.focusBranch(m.selected)
		}
	} else if menu.Item(i18n.T("返回完整导图")).Chosen() {
		m.focusBranch("")
	}
	if m.tree.HasChildren(m.selected) {
		if menu.Item(i18n.T("展开子分支")).Chosen() {
			m.tree.FoldSubtree(m.items, m.selected, false)
		}
		if menu.Item(i18n.T("折叠子分支")).Disabled(!m.tree.HasFoldableDescendant(m.selected)).Chosen() {
			m.tree.FoldSubtree(m.items, m.selected, true)
		}
	}
	if m.HasFoldable() {
		menu.Separator()
		for depth := 1; depth <= 3; depth++ {
			if menu.Item(fmt.Sprintf(i18n.T("显示到第 %d 层"), depth)).Chosen() {
				m.tree.ShowDepth(m.items, depth)
				m.selected = m.title.ID
				m.CenterAndFit()
			}
		}
		if menu.Item(i18n.T("全部展开")).Chosen() {
			m.UnfoldAll()
		}
		if room < 300 && menu.Item(i18n.T("折叠分支")).Chosen() {
			m.CollapseBranches()
		}
	}
	if room < 416 {
		menu.Separator()
		if room < 360 {
			if menu.Item(i18n.T("缩小")).Chosen() {
				m.zoomAt(m.viewW/2, m.viewH/2, 1/1.2)
			}
			if menu.Item(i18n.T("放大")).Chosen() {
				m.zoomAt(m.viewW/2, m.viewH/2, 1.2)
			}
		}
		if menu.Item(i18n.T("重置缩放 (100%)")).Chosen() {
			m.resetZoom()
		}
		if room < 272 && menu.Item(i18n.T("居中并适应画布")).Chosen() {
			m.CenterAndFit()
		}
	}
}

func (m *MindMap) controls(c *ui.Context, e *Editor, width float32, setLayout func(string), closeTip string, onClose func()) {
	if m.finding {
		m.searchControls(c, e)
		return
	}
	t := c.Theme()
	room := width
	if m.branch != "" {
		room -= 28
		if mapControlButton(c, "map-return", iconMapBack, i18n.T("返回完整导图")).Clicked() {
			m.focusBranch("")
		}
	}
	if room >= 516 {
		ui.Text(c, i18n.T("思维导图")).Grow(1).MinWidth(0).SingleLine().FontSize(12).FontWeight(500).TextColor(t.TextMuted)
	}
	mapLayoutSwitch(c, m.layout, room < 248, func(layout string) {
		setLayout(layout)
		c.After(0)
	})
	if room < 516 {
		ui.Spacer(c)
	}
	if mapControlButton(c, "map-find", iconMapSearch, i18n.T("搜索节点")).Clicked() {
		m.Find()
		c.After(0)
	}
	if room >= 300 && m.HasFoldable() {
		icon, tip := iconMapCollapse, i18n.T("折叠分支")
		if m.HasFolded() {
			icon, tip = iconMapExpand, i18n.T("全部展开")
		}
		if mapControlButton(c, "map-fold", icon, tip).Clicked() {
			m.toggleFolds()
		}
	}
	if room >= 360 {
		if mapControlButton(c, "map-minus", iconMinusLine, i18n.T("缩小")).Clicked() {
			m.zoomAt(m.viewW/2, m.viewH/2, 1/1.2)
		}
		if room >= 416 {
			pct := fmt.Sprintf("%d%%", int(math.Round(float64(m.zoom*100))))
			zb := ui.ButtonBase(c.Key("map-zoom-reset")).Size(46, 26).Radius(8).Center().
				Label(i18n.T("重置缩放")).Tooltip(i18n.T("重置缩放 (100%)")).KeepFocus().Cursor(ui.CursorPointer)
			if zb.Hovered() {
				zb.Background(t.Text.Alpha(.06))
			}
			zb.Children(func() { ui.Text(c, pct).FontSize(11).FontWeight(500).TextColor(t.TextMuted).NoWrap() })
			if zb.Clicked() {
				m.resetZoom()
			}
		}
		if mapControlButton(c, "map-plus", iconPlus, i18n.T("放大")).Clicked() {
			m.zoomAt(m.viewW/2, m.viewH/2, 1.2)
		}
	}
	if room >= 272 && mapControlButton(c, "map-fit", iconMapCenter, i18n.T("居中并适应画布")).Clicked() {
		m.CenterAndFit()
	}
	more := mapControlButton(c, "map-more", iconMore, i18n.T("导图选项"))
	chrome.Menu(c, more, func(menu *ui.Menu) { m.mapMenu(menu, room) })
	if onClose != nil {
		if closeTip == "" {
			closeTip = i18n.T("关闭思维导图")
		}
		if mapControlButton(c, "map-close", iconClose, closeTip).Label(i18n.T("关闭思维导图")).Clicked() {
			onClose()
		}
	}
}
