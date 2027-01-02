package app

import (
	"fmt"
	"math"
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Reuse Lucide's columns-2 glyph for adding a split pane.
var iconSplit = iconColumns2

// Splitting belongs to the workspace, independently of document format or pane width.
func (a *App) addSplitButton(c *ui.Context, add func()) ui.Element {
	b := iconButton(c, "title-split", iconSplit, i18n.T("添加分屏"), a.withKey(i18n.T("添加分屏"), "split-add"), a.split != nil && len(a.split.panes) >= splitLimit).Shrink(0)
	if b.Clicked() {
		// The current toolbar and document still share the active pane.
		// Switch together after this view has finished building.
		c.Post(func() { add(); ui.Refresh() })
	}
	return b
}

func (a *App) splitView(c *ui.Context, border workspaceBorder) {
	a.syncSplit()
	s := a.split
	bar := a.workspaceTitleBar(c)
	height := max(mainBarHeight, bar.Height)
	if a.files != nil || a.sidebarBarVisible(false) {
		// The file browser or full-width top sidebar already owns the title bar
		// above its split panes.
	} else if a.folded() {
		left, right := bar.Left, bar.Right
		if !a.qa.oneBotHorizontal() && a.qa.oneBotPosition() == oneBotLeft {
			left = max(0, left-a.qa.shown)
		} else if !a.qa.oneBotHorizontal() {
			right = max(0, right-a.qa.shown)
		}
		ui.Row(c.Key("split-window-bar")).Height(height).Padding(0, right, 0, left+4).AlignItems(ui.Center).DragWindow().Children(func() {
			if a.sidebarHorizontal() {
				if !a.brandInLeftOneBot() {
					ui.Row(c.Key("brand")).PaddingX(8).Shrink(0).Children(func() { brand(c, "", true) })
				}
				label := i18n.T("展开侧边栏")
				if iconButton(c, "expand-sidebar", a.sidebarIcon(true), label, a.withKey(label, "sidebar"), false).Shrink(0).Clicked() {
					a.toggleSidebar()
				}
				a.sidebarPositionButton(c)
			}
			ui.Spacer(c)
			a.moreMenu(c)
		})
	} else if (!a.prefs.SidebarLeft || a.sidebarHorizontal()) && !a.workspaceToolbarOnTop() && !a.brandInLeftOneBot() {
		ui.Row(c.Key("split-window-bar")).Height(height).Padding(0, 0, 0, bar.Left+4).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Row(c.Key("brand")).PaddingX(8).Shrink(0).Children(func() { brand(c, "", true) })
		})
	} else {
		// The split group and the neighboring OneBot card share the same header.
		ui.Box(c).Height(height).DragWindow()
	}
	area := ui.Column(c.Key("split-area"))
	if !s.vertical {
		area.Row()
	}
	area.Grow(1).MinWidth(0).MinHeight(0).Gap(0).AlignItems(ui.Stretch).Clip().DrawOver(border.paint)
	b := area.LayoutBounds()
	total := b.W
	if s.vertical {
		total = b.H
	}
	panes := slices.Clone(s.panes)
	vertical := s.vertical
	animating := s.stepFactors(c)
	if animating {
		c.After(0)
	}
	lengths := splitVisualLengths(panes, total)
	area.Children(func() {
		// Resolve divider input before laying out either neighboring pane;
		// both cards and their editors use the same frame's geometry.
		for i := 0; i < len(panes)-1; i++ {
			a.splitDivider(c, s, i, b, lengths, border)
		}
		if s.dragPane != nil && !a.splitResizing && !animating {
			s.dragPane = nil
			s.dragSnapped = false
		}
		for i, pane := range panes {
			w, weight := lengths[i], lengths[i]
			if total <= 0 {
				weight = pane.visualFactor()
			}
			// Flex layout receives the current frame's available size. Absolute
			// panes based on last frame's bounds painted at zero size on entry.
			e := ui.Column(c.Key(fmt.Sprintf("pane:%p", pane))).Grow(weight).MinWidth(0).MinHeight(0)
			if s.vertical {
				w = b.W
				e.Height(0)
			} else {
				e.Width(0)
			}
			if !a.splitResizing && !animating && s.dragPane == nil {
				e.Transition(ui.ElementTransition{
					Animation: &ui.MotionLayout,
					Position:  true,
				})
			}
			pane.bounds = e.Bounds()
			inner := border
			inner.top = ui.Color{} // The pane toolbar separates its document from the top.
			if vertical {
				if i+1 < len(panes) {
					inner.bottom = ui.Color{}
				}
			} else {
				if i > 0 {
					inner.left = ui.Color{}
				}
				if i+1 < len(panes) {
					inner.right = ui.Color{}
				}
			}
			e.Children(func() { a.splitPaneView(c, s, pane, i, w, inner) })
			if a.split != s || !slices.Equal(panes, s.panes) || vertical != s.vertical {
				return
			}
			if e.FocusWithin() && a.split == s && s.active != i {
				a.focusPane(i, false)
			}
		}
	})
}

func (a *App) splitPaneView(c *ui.Context, s *splitGroup, pane *splitPane, index int, width float32, border workspaceBorder) {
	t := c.Theme()
	d := pane.doc
	card := ui.Themed(c.Key("card"), documentTheme(a.paperDark)).Grow(1).MinWidth(0).MinHeight(0).Radius(workspaceCardRadius).Clip().
		Label(fmt.Sprintf(i18n.T("分屏 %d"), index+1))
	if d == nil {
		card.Background(splitEmpty(t))
	}
	a.splitDropTargetFor(c, card, index)
	card.Children(func() {
		a.paneToolbar(c, s, pane, index, width)
		if d == nil {
			activate := func() { a.focusPane(index, false) }
			if a.files != nil {
				a.fileEmptyFor(c, activate)
			} else {
				a.emptyStateFor(c, activate)
			}
		} else {
			a.documentContent(c, d, width-2, border)
		}
	})
}

func (a *App) paneToolbar(c *ui.Context, s *splitGroup, pane *splitPane, index int, width float32) {
	d := pane.doc
	run := func(fn func()) {
		if a.split == s {
			a.focusPane(index, false)
			fn()
		}
	}
	t := c.Theme()
	bar := ui.Row(c.Key("pane-toolbar")).Height(36).PaddingX(8).Gap(4).MinWidth(0).AlignItems(ui.Center)
	full := s.active == index || bar.Hovered()
	// Mark the active pane without outlining both sides of a shared divider.
	if s.active == index {
		bar.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, splitFocus(t), 0)
		})
	}
	bar.Children(func() {
		if a.files == nil && d != nil && width >= 260 {
			if iconButton(c, "back", iconBack, fmt.Sprintf(i18n.T("分屏 %d 后退"), index+1), i18n.T("后退"), pane.at <= 0).Size(26, 26).Clicked() {
				run(func() { a.goHistory(-1) })
			}
			if iconButton(c, "forward", iconForward, fmt.Sprintf(i18n.T("分屏 %d 前进"), index+1), i18n.T("前进"), pane.at+1 >= len(pane.history)).Size(26, 26).Clicked() {
				run(func() { a.goHistory(1) })
			}
		}
		// Keep split creation with the navigation controls, leaving the
		// center free when the active pane also shows its editing tools.
		if a.files == nil && s.active == index {
			a.addSplitButton(c, func() { run(a.addSplitPane) }).Size(26, 26)
		}
		address := ui.Row(c.Key("pane-address")).Grow(1).MinWidth(0).Height(28).PaddingX(8).Gap(8).Radius(8).AlignItems(ui.Center).
			Focusable().Role(ui.RoleButton).Label(fmt.Sprintf(i18n.T("分屏 %d 文档路径"), index+1)).Cursor(ui.CursorPointer)
		if address.Hovered() {
			address.Background(t.Text.Alpha(0.05))
		}
		address.Children(func() {
			name := i18n.T("首页")
			if d != nil {
				name = d.title()
				if width >= 325 {
					docIcon(c, a.links.iconTitle(d.space.ID, d.rel), 14)
				}
			}
			centeredTitle(c, titleSlot(c), bar, func() {
				ui.Text(c, name).FontSize(12).SingleLine().Shrink(1).MinWidth(0).TextColor(t.TextMuted)
			})
			if d != nil {
				label, color := "", t.Danger
				switch {
				case d.conflict || d.missing:
					label = i18n.T("文件冲突")
				case d.saveErr != nil:
					label = i18n.T("保存失败")
				case !a.autosaveEnabled() && d.dirty():
					label, color = i18n.T("已修改"), t.TextMuted
				}
				if label != "" {
					ui.Text(c, label).FontSize(11).TextColor(color).NoWrap()
				}
			}
		})
		if address.Clicked() {
			run(func() { a.openPalette(); a.palette.pane = pane })
		}
		if d != nil && full && width >= 480 && d.loadErr == nil {
			ui.Row(c.Key("pane-tools")).Gap(chrome.ChoiceGap).AlignItems(ui.Center).Children(func() { a.documentCorner(c, d, width) })
		} else if full {
			a.writing.compact(c, d)
		}
		if full {
			options := iconButton(c, "options", iconEllipsis, fmt.Sprintf(i18n.T("分屏 %d 选项"), index+1), i18n.T("分屏选项"), false).Size(26, 26)
			chrome.Menu(c, options, func(m *ui.Menu) { a.splitMenu(m, index) })
		}
		// The split's panes replace the toolbar, so the active one keeps the
		// way back to the file browser's tabs.
		if a.files == nil && a.filesAway != nil && s.active == index {
			if iconButton(c, "return-files", iconBack, i18n.T("返回文件浏览"), a.withKey(i18n.T("返回文件浏览"), "file-mode"), false).Size(26, 26).Clicked() {
				run(func() { a.returnToFileMode() })
			}
		}
		if iconButton(c, "close", iconX, fmt.Sprintf(i18n.T("关闭分屏 %d"), index+1), a.withKey(i18n.T("关闭此分屏"), "split-close"), false).Size(26, 26).Clicked() {
			a.closePane(index)
		}
	})
}

func (a *App) splitMenu(m *ui.Menu, index int) {
	s := a.split
	if s == nil {
		return
	}
	if a.menuKey(m.Item(i18n.T("添加分屏")), "split-add").Disabled(len(s.panes) >= splitLimit).Chosen() {
		a.focusPane(index, false)
		a.addSplitPane()
	}
	if m.Item(i18n.T("从分屏中分离")).Chosen() {
		a.focusPane(index, false)
		a.separateSplit()
	}
	label := i18n.T("切换为上下分屏")
	if s.vertical {
		label = i18n.T("切换为左右分屏")
	}
	if m.Item(label).Chosen() {
		s.vertical = !s.vertical
	}
	if m.Item(i18n.T("均分所有分屏")).Chosen() {
		a.equalSplit()
	}
	if m.Item(i18n.T("向前移动此分屏")).Disabled(index == 0).Chosen() {
		a.movePane(index, index-1)
	}
	if m.Item(i18n.T("向后移动此分屏")).Disabled(index == len(s.panes)-1).Chosen() {
		a.movePane(index, index+1)
	}
	m.Separator()
	if a.menuKey(m.Item(i18n.T("关闭此分屏")), "split-close").Chosen() {
		a.closePane(index)
	}
}

func (a *App) movePane(from, to int) {
	s := a.split
	if s == nil || from < 0 || to < 0 || from >= len(s.panes) || to >= len(s.panes) {
		return
	}
	a.syncSplit()
	active := s.panes[s.active]
	s.panes[from], s.panes[to] = s.panes[to], s.panes[from]
	for i, p := range s.panes {
		if p == active {
			s.active = i
		}
	}
}

func (a *App) splitDivider(c *ui.Context, s *splitGroup, index int, b ui.Rect, lengths []float32, border workspaceBorder) {
	t := c.Theme()
	handle := ui.Box(c.Key(fmt.Sprintf("divider-%d", index))).Absolute().Focusable().Role(ui.RoleSplitter).
		Label(fmt.Sprintf(i18n.T("调整分屏 %d 大小"), index+1)).Tooltip(i18n.T("拖动调整大小；双击均分；方向键微调"))
	if s.vertical {
		handle.Left(0).Size(b.W, 8).Cursor(ui.CursorResizeNS)
	} else {
		handle.Top(0).Size(8, b.H).Cursor(ui.CursorResizeEW)
	}
	move := func(position float32, immediate bool) (snapped bool) {
		sum := lengths[index] + lengths[index+1]
		minLen := min(splitMinimum, sum/2)
		left := max(minLen, min(sum-minLen, position))
		if math.Abs(float64(left-sum/2)) < float64(splitSnap) {
			left = sum / 2
			snapped = true
		}
		lengths[index], lengths[index+1] = left, sum-left
		total := float32(0)
		for _, n := range lengths {
			total += n
		}
		if total > 0 {
			for i, n := range lengths {
				s.panes[i].factor = n / total
				if immediate {
					s.panes[i].shownFactor = s.panes[i].factor
					s.panes[i].shownReady = true
				}
			}
		}
		return snapped
	}
	delta, held := handle.DividerDrag(s.vertical)
	a.splitResizing = a.splitResizing || held
	if held {
		if s.dragPane != s.panes[index] {
			s.dragPane = s.panes[index]
			s.dragOrigin, s.dragDistance = lengths[index], 0
		}
		s.dragDistance += delta
		s.dragSnapped = move(s.dragOrigin+s.dragDistance, true)
	} else if s.dragPane == s.panes[index] {
		s.dragPane = nil
		s.dragSnapped = false
	}
	if (handle.DoubleClicked() || handle.Shortcut(0, ui.KeyEnter)) && lengths[index] != lengths[index+1] {
		move((lengths[index+1]+lengths[index])/2, true)
		c.After(0)
	}
	if handle.Shortcut(0, ui.KeyLeft) || handle.Shortcut(0, ui.KeyUp) {
		move(lengths[index]-10, false)
		c.After(0)
	}
	if handle.Shortcut(0, ui.KeyRight) || handle.Shortcut(0, ui.KeyDown) {
		move(lengths[index]+10, false)
		c.After(0)
	}
	offset := float32(0)
	for _, n := range lengths[:index+1] {
		offset += n
	}
	if s.vertical {
		handle.Top(offset - 4)
	} else {
		handle.Left(offset - 4)
	}
	border.dividerGrip(c, handle, s.vertical, held && s.dragSnapped)
	if held {
		pairSum := max(1, lengths[index]+lengths[index+1])
		pct0 := int(math.Round(float64(lengths[index] * 100 / pairSum)))
		pct1 := 100 - pct0
		pillText := fmt.Sprintf("%d%% · %d%%", pct0, pct1)
		hb := handle.Bounds()
		ui.Overlay(c, func() {
			scrim := pageStyle(a.paperDark)
			pill := ui.Box(c.Key(fmt.Sprintf("split-pill-%d", index))).Absolute().
				Left(hb.X + hb.W/2 - 38).Top(hb.Y + hb.H/2 - 12).Height(24).MinWidth(76).PaddingX(12).
				Radius(8).Center().Background(scrim.Scrim)
			if s.dragSnapped {
				pill.Border(1, t.Accent.Alpha(0.9))
			}
			pill.Children(func() {
				ui.Text(c, pillText).FontSize(11.5).FontWeight(600).TextColor(scrim.OnScrim).NoWrap()
			})
		})
	}
}

// A document dragged from the sidebar opens at the nearest page edge.
// This is a view operation; the document's file and sidebar position stay put.
func (a *App) splitDropTarget(c *ui.Context, target ui.Element) { a.splitDropTargetFor(c, target, -1) }
func (a *App) splitDropTargetFor(c *ui.Context, target ui.Element, index int) {
	d, over := ui.DragOver[dragged](target)
	dropped, ok := ui.Drop[dragged](target)
	if ok {
		d = dropped
	}
	if !over && !ok {
		return
	}
	var docRels []string
	for _, rel := range a.rawGroupFor(d.space, d.rel) {
		if vault.IsDocument(rel) {
			docRels = append(docRels, rel)
		}
	}
	if len(docRels) == 0 {
		return
	}
	r := target.Bounds()
	x, y, _ := target.PointerPosition()
	vertical := min(y, r.H-y) < min(x, r.W-x)
	if a.split != nil {
		vertical = a.split.vertical
	}
	leading := x < r.W/2
	if vertical {
		leading = y < r.H/2
	}
	if ok {
		a.dragGrab.consumed = true
		if index >= 0 {
			a.focusPane(index, false)
		}
		sp := a.state.Get(d.space)
		for _, rel := range docRels {
			if a.split != nil && len(a.split.panes) >= splitLimit {
				break
			}
			a.openSplit(sp, rel, leading, vertical)
		}
		if len(docRels) > 1 {
			a.clearPicks("")
		}
		return
	}
	fill, rim := splitDropColors(c.Theme())
	target.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vertical {
			r.H /= 2
			if !leading {
				r.Y += r.H
			}
		} else {
			r.W /= 2
			if !leading {
				r.X += r.W
			}
		}
		r.X += 8
		r.Y += 8
		r.W -= 16
		r.H -= 16
		p.Fill(r, fill, 10)
		p.Stroke(r, rim, 10, 1.5)
	})
}
