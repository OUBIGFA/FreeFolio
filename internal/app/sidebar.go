package app

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// dragged is a file or folder of the sidebar being dragged: the ID of its
// space, which it may leave for another (crossspace.go), and its path.
type dragged struct{ space, rel string }

// The tree and its drag cards use the same icon and label columns.
const (
	rowHeight      = 40
	rowIndent      = 16
	rowGap         = 1
	rowInset       = 8 // the rows' margin from the sidebar's edges
	rowLeading     = 10
	rowChevronSize = 14
	rowIconSize    = 16
	rowGlyphGap    = 6
	rowIconStart   = rowLeading + rowChevronSize + rowGlyphGap
)

func (a *App) sidebarDensity() string {
	if a.prefs == nil {
		return ""
	}
	return a.prefs.SidebarDensity
}

func (a *App) sidebarRowHeight() float32 {
	if a.prefs == nil {
		return 32
	}
	return a.prefs.SidebarRowHeight()
}

func (a *App) sidebarRowFontSize() float32 {
	switch a.sidebarDensity() {
	case "compact":
		return 13
	case "comfortable":
		return 14
	default:
		return 13.5
	}
}

func (a *App) sidebarRowRadius() float32 {
	switch a.sidebarDensity() {
	case "compact":
		return 7
	case "comfortable":
		return 10
	default:
		return 8
	}
}

func (a *App) sidebarRowInsetY() float32 {
	if a.sidebarDensity() == "compact" {
		return 1.5
	}
	return 2
}

func (a *App) sidebarRowIconSize() float32 {
	if a.sidebarDensity() == "compact" {
		return 15
	}
	return 16
}

const (
	sidebarLeft = iota
	sidebarRight
	sidebarTop
	sidebarBottom
)

func sidebarPositionLabels() []string {
	return []string{i18n.T("左侧"), i18n.T("右侧"), i18n.T("顶部"), i18n.T("底部")}
}

func (a *App) sidebarPosition() int {
	switch a.prefs.SidebarEdge {
	case "top":
		return sidebarTop
	case "bottom":
		return sidebarBottom
	}
	if a.prefs.SidebarLeft {
		return sidebarLeft
	}
	return sidebarRight
}

// The horizontal bar remembers which side the column was on.
func (a *App) setSidebarPosition(side int) {
	if side == a.sidebarPosition() {
		return
	}
	switch side {
	case sidebarLeft, sidebarRight:
		a.prefs.SidebarLeft = side == sidebarLeft
		a.prefs.SidebarEdge = ""
	case sidebarTop:
		a.prefs.SidebarEdge = "top"
	case sidebarBottom:
		a.prefs.SidebarEdge = "bottom"
	}
	a.closeBarMenu("")
	a.barSuppressHover = ""
	a.savePrefs()
}

func (a *App) sidebarPositionButton(c *ui.Context) {
	label := i18n.T("侧边栏位置")
	icon := iconChevronDown
	options := ui.PopoverMenuButtonOptions{Panel: func(panel ui.Element) { panel.MinWidth(0) }}
	if a.prefs.SidebarEdge == "bottom" && !a.folded() {
		icon = iconChevronUp
		options.At, options.Self = ui.AnchorTopStart, ui.AnchorBottomStart
	}
	b := iconButton(c, "sidebar-position", icon, label, label, false).Shrink(0)
	chrome.Menu(c, b, func(m *ui.Menu) {
		current := a.sidebarPosition()
		for side, name := range sidebarPositionLabels() {
			if m.Item(name).Radio(side == current).Chosen() && side != current {
				a.pendingSidebarPosition = &side
			}
		}
	}, options)
}

// The panel marks its edge; the arrow shows the next open or close action.
func (a *App) sidebarIcon(folded bool) *ui.SVG {
	switch a.sidebarPosition() {
	case sidebarTop:
		if folded {
			return iconPanelTopOpen
		}
		return iconPanelTopClose
	case sidebarBottom:
		if folded {
			return iconPanelBottomOpen
		}
		return iconPanelBottomClose
	case sidebarLeft:
		if folded {
			return iconPanelLeftOpen
		}
		return iconPanelLeftClose
	}
	if folded {
		return iconPanelRightOpen
	}
	return iconPanelRightClose
}

func (a *App) sidebar(c *ui.Context, floating bool, sideW float32) {
	sp := a.state.ActiveSpace()
	bar := a.titleBar(c)
	if sideW <= 0 {
		sideW = a.sidebarW()
	}
	// The strip of spaces runs edge to edge, so the sidebar's margins are
	// its parts' own.
	bottomPad := float32(16)
	if floating {
		bottomPad = 12
	}
	col := ui.Column(c.Key("sidebar")).Grow(1).MinHeight(0).Padding(0, 0, bottomPad, 0).Gap(8)
	// A sideways swipe over the sidebar pages through the spaces.
	col.HandleInput(a.pagerScroll)
	col.Children(func() {
		left, right := float32(12), float32(12)
		height := max(bar.Height, mainBarHeight)
		if floating {
			height = 40
		}
		onLeft := a.prefs.SidebarLeft
		showBrand := !floating && onLeft
		wordmarkOnly := false
		if !floating {
			if onLeft {
				left += bar.Left
			} else {
				right += bar.Right
			}
		}
		// Keep both buttons clear of left-hand window controls, even in
		// the narrowest column. Give the wordmark the remaining space.
		if showBrand {
			wordW, _ := c.MeasureText(0, ui.Span{Text: "FreeFolio", Size: 13, Weight: 600})
			wordmarkOnly = sideW-left-right < 2*28+20+8+wordW
		}
		if wordmarkOnly {
			left, right = bar.Left+6, 6
		} else if !floating && !onLeft && sideW-left-right < 2*28 {
			// Keep both toggle buttons clear of right-hand window controls at
			// the narrowest right-sidebar width.
			left, right = 8, bar.Right+8
		}
		top := ui.Row(c.Key("windowbar")).Height(height).Padding(0, right, 0, left).AlignItems(ui.Center).Gap(0)
		switch {
		case !floating:
			top.DragWindow()
		case a.sidebarPinned():
			// Pinned, the floating sidebar moves by its top bar.
			top.Cursor(ui.CursorGrab)
			if dx, dy, held := top.Dragged(); held {
				top.Cursor(ui.CursorGrabbing)
				a.moveFloating(dx, dy)
			}
		}
		top.Children(func() {
			if floating {
				// Keep the unified floating sidebar header identical across
				// left, right, top and bottom modes: dock controls on the left
				// (when folded vertically) and the pin icon always at top-right.
				if !a.sidebarHorizontal() {
					label := i18n.T("停靠侧边栏")
					if iconButton(c, "toggle-sidebar", a.sidebarIcon(a.folded()), label, a.withKey(label, "sidebar"), false).Clicked() {
						a.toggleSidebar()
					}
					a.sidebarPositionButton(c)
				}
				ui.Spacer(c)
				label := i18n.T("固定悬浮侧边栏")
				if a.sidebarPinned() {
					label = i18n.T("取消固定")
				}
				pin := iconButton(c, "pin-sidebar", iconPin, label, label, false).Checked(a.sidebarPinned())
				if a.sidebarPinned() {
					pin.Background(navigationFill(c.Theme())).TextColor(c.Theme().Accent)
				}
				if pin.Clicked() {
					a.togglePeekPin()
				}
				return
			}
			renderBrand := func() {
				if wordmarkOnly {
					ui.Text(c, "FreeFolio").FontSize(13).FontWeight(600).SingleLine().MinWidth(0)
				} else if showBrand {
					brand(c, "", true)
				}
			}
			renderControls := func() {
				label := i18n.T("收起侧边栏")
				if iconButton(c, "toggle-sidebar", a.sidebarIcon(a.folded()), label, a.withKey(label, "sidebar"), false).Clicked() {
					a.toggleSidebar()
				}
				a.sidebarPositionButton(c)
			}
			if onLeft {
				renderBrand()
				ui.Spacer(c)
				renderControls()
			} else {
				renderControls()
				ui.Spacer(c)
			}
		})
		// Keep navigation, search and document actions on one row. Compact
		// labels give the search room without moving either edge's controls.
		// Docked left and right sidebars move this row into the shared bottom
		// bar (sidebarUtilityBar); floating sidebars keep it here.
		if floating {
			newDocHere := sp != nil && !(a.spaceForm.open && a.spaceForm.id == "")
			actions := ui.Row(c.Key("workspace-actions")).PaddingX(12).Gap(4).AlignItems(ui.Center)
			tight := newDocHere && !sp.IsExternal() && sideW < 248
			if tight {
				// At 220 DIP the seven controls fit with 8 DIP on either side.
				actions.PaddingX(8).Gap(0)
			}
			actions.Children(func() {
				if newDocHere {
					ui.Row(c.Key("history-bar")).Gap(0).Shrink(0).Children(func() { a.historyButtons(c) })
				}
				searchWidth, _, showNames := sidebarActionWidths(c, sideW, sp.IsExternal(), newDocHere)
				a.searchButton(c, searchWidth).Grow(1)
				if newDocHere {
					a.navigation.newStickyButton(c, sp, 28)
					a.newDocRow(c, sp, sideW, showNames)
					a.sortButton(c, sp)
				}
			})
		}
		if sp == nil {
			return
		}
		padded := func(key string, fn func()) { ui.Column(c.Key(key)).PaddingX(20).Children(fn) }
		if f := &a.spaceForm; f.open && f.id == "" {
			ui.Column(c.Key("space-form-pad")).Grow(1).MinHeight(0).PaddingX(20).Children(func() { a.spaceDraft(c, f) })
			if floating {
				padded("foot", func() {
					if a.sidebarHorizontal() {
						a.barDropdownSpaceBar(c, sideW)
					} else {
						a.spaceBar(c)
					}
				})
			}
			return
		}
		if len(a.state.Favorites) > 0 {
			ui.Text(c, i18n.T("收藏文档")).PaddingStart(20).FontSize(12).FontWeight(500).TextColor(c.Theme().TextMuted)
		}
		a.favorites(c)
		a.navigation.tools(c)
		if !a.navigation.three && a.navigation.listMode {
			a.navigation.view(c)
		} else {
			a.pagerView(c)
		}
		a.updates.updateBanner(c)
		// Docked left and right sidebars move their space bar and utility
		// icons into the shared window-foot bar (sidebarUtilityBar).
		if !floating && !a.sidebarHorizontal() {
			return
		}
		// Keep the space bar and its utility actions in one trailing row. This
		// matches the top/bottom sidebar bar: spaces stay on the left and the
		// settings group stays at the far right. The horizontal dropdown keeps
		// its existing stacked footer because its panel has an independent
		// height handle and scroll area.
		settingsPadTop := float32(4)
		if floating {
			settingsPadTop = 0
		}
		renderFootActions := func() {
			compactFooter := sideW < 300
			denseSpaceFooter := sideW >= 400 && sideW < 500 && len(a.state.Spaces) >= 8
			showWord := hasWordCount(a.doc) && (!compactFooter || len(a.state.Spaces) <= 1) && !denseSpaceFooter
			// Keep "设置" labeled when the sidebar has enough room; otherwise
			// collapse it to an icon button so the word count and utility icons fit.
			showSettingsLabel := sideW >= 320 && !denseSpaceFooter
			if showWord {
				showSettingsLabel = sideW >= 350
			}
			settingsW := float32(28)
			if showSettingsLabel {
				// The labeled action is created after the other trailing actions so
				// it stays at the far edge, like the bottom sidebar bar. Reserve its
				// stable slot before sizing the word-count control.
				settingsW = 96
			}
			if showWord {
				// Reserve horizontal padding, settings, 4 right icons + gaps (118), and row gaps (8).
				wordMaxW := max(28, sideW-2*sidebarPadX-settingsW-118-8)
				a.doc.ed.WordButtonFit(c, wordMaxW, 28)
			}
			if !denseSpaceFooter {
				a.cloud.sidebarCloudActions(c)
				if !compactFooter {
					if iconButton(c, "open-file", iconFolderOpen, i18n.T("打开文件"), i18n.T("打开文件")+" ("+combo(ui.Cmd, ui.KeyO).Label()+")", false).Size(28, 28).Clicked() {
						a.chooseExternalFiles()
					}
				}
			}
			if a.trashView.footButton(c).Size(28, 28).Clicked() {
				a.trashView.toggle()
			}
			var settingsEl ui.Element
			if showSettingsLabel {
				settingsEl = shellAction(c, "settings", settingsIcons["settings"], i18n.T("设置")).
					Tooltip(a.withKey(i18n.T("设置"), "settings"))
			} else {
				settingsEl = iconButton(c, "settings", settingsIcons["settings"], i18n.T("设置"), a.withKey(i18n.T("设置"), "settings"), false).Size(28, 28)
			}
			if settingsEl.Clicked() {
				a.openSettings(tabGeneral)
			}
		}
		if floating && a.sidebarHorizontal() {
			ui.Column(c.Key("space-switcher")).PaddingX(20).Children(func() {
				a.barDropdownSpaceBar(c, sideW)
			})
			ui.Row(c.Key("sidebar-settings")).Padding(settingsPadTop, 20, 0, 20).Gap(4).AlignItems(ui.Center).Children(renderFootActions)
		} else {
			footPadX, footGap := float32(20), float32(4)
			if sideW < 300 {
				// Keep every compact action reachable at the minimum sidebar width.
				footPadX, footGap = 0, 0
			}
			ui.Row(c.Key("sidebar-foot")).Padding(settingsPadTop, footPadX, 0, footPadX).Gap(footGap).AlignItems(ui.Center).Shrink(0).Children(func() {
				spaceBar := a.spaceBar(c)
				spaceBar.Grow(1).MinWidth(30)
				rightGap := float32(4)
				if sideW < 300 {
					rightGap = 0
				}
				rightGroup := ui.Row(c.Key("sidebar-foot-actions")).Gap(rightGap).AlignItems(ui.Center).Shrink(0)
				rightGroup.Children(renderFootActions)
			})
		}
	})
}

// pagerView is the strip of spaces, each a page as wide as the sidebar, at
// the place the pager shows; only the pages in view are built.
func (a *App) pagerView(c *ui.Context) {
	box := ui.Column(c.Key("pager")).Grow(1).MinHeight(0).Clip()
	a.tourMark("swipe", box)
	b := box.LayoutBounds()
	if b.W > 0 {
		a.pager.width = b.W
	}
	offset := float32(a.pagerOffset())
	moving := a.pager.moving()
	active := a.activeIndex()
	box.Children(func() {
		for i, s := range a.state.Spaces {
			left := float32(i-active)*b.W + offset
			// The page of a row dragged off to another space stays built,
			// out of sight: the drag lives only while its row does.
			carrying := a.carried != nil && a.carried.space == s.ID
			if i != active && !carrying && (b.W <= 0 || left >= b.W || left+b.W <= 0) {
				continue
			}
			page := ui.Column(c.Key("page-" + s.ID)).AccessHidden(i != active)
			if b.W > 0 {
				page.Absolute().Left(left).Top(0).Size(b.W, b.H).Clip()
			} else {
				page.Grow(1).MinHeight(0) // the first frame, before the strip's size is known
			}
			live := i == active && !moving
			page.Children(func() { a.spaceColumn(c, s, live, true) })
		}
	})
}

// spaceColumn is a space's page: its header, its pinned documents and
// folders, Cra's line, and the rest of its folders, in its own look. live
// is the active space at rest, whose rows act; the others show only.
func (a *App) spaceColumn(c *ui.Context, sp *space.Space, live, header bool) {
	build := func() {
		t := c.Theme()
		// Cra's column: the header 8 DIPs under the favorites, the list
		// from just under it.
		ui.Column(c.Key("column")).Grow(1).MinHeight(0).Children(func() {
			nodes, err := a.treeOf(sp)
			if sp.IsExternal() {
				if missing := countMissingNodes(nodes); missing > 0 {
					ui.Column(c.Key("external-missing-pad")).PaddingX(rowInset).Children(func() {
						a.externalMissingBar(c, sp, missing, live)
					})
				}
			}
			pins := pinnedNodes(sp, nodes)
			if header {
				ui.Column(c.Key("header-pad")).Padding(12, rowInset, 0, rowInset).Children(func() { a.spaceHeader(c, sp, live, len(pins) > 0) })
			}
			scroll := &a.session(sp.ID).tree
			tree := ui.Scroll(c.Key("tree")).Grow(1).MinHeight(0).PaddingStart(rowInset).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).TrackScroll(scroll)
			if live {
				a.session(sp.ID).treeTop = tree.Bounds().Y
			}
			var prev []rowFrame
			restingPins := len(pins)
			highlight := 0
			if live {
				// The frame before's rows change places with this frame's,
				// where a copy of them all was made for every frame.
				prev, a.rows = a.rows, a.rowsBefore[:0]
				a.rowsBefore = prev
				over := a.listDrag(c, tree, prev)
				a.slot, restingPins = a.computeSlot(sp, pins, over)
				highlight = a.dropSection(a.listDrop)
				chrome.ContextMenu(c, tree, func(m *ui.Menu) {
					a.sidebarMenuOpen = true
					a.listMenu(m, sp)
				})
				if !sp.IsExternal() {
					if tree.FileDragOver() {
						a.setFileDropOver(fileDropSidebar, sp.Name)
					}
					if files := tree.DroppedFiles(); len(files) > 0 {
						a.importDroppedFiles(sp, "", files)
					}
				}
				if tree.FocusWithin() && a.renaming == "" && !c.FocusTakesText() {
					if tree.Shortcut(ui.Cmd, ui.KeyBackspace) {
						if group := a.activePickedGroup(); len(group) > 0 {
							a.trashGroup(group)
						}
					}
					if tree.Shortcut(ui.Cmd, ui.KeyC) {
						if group := a.activePickedGroup(); len(group) > 0 {
							a.clipboard.copyEntries(sp, group)
						}
					}
					if tree.Shortcut(ui.Cmd, ui.KeyV) && a.clipboard.canPasteInto(sp, "") {
						a.clipboard.pasteInto(sp, "", "")
					}
				}
			}
			tree.Children(func() {
				if err != nil {
					ui.Text(c, i18n.T("读取文件夹失败")+" "+err.Error()).TextColor(t.Danger).FontSize(12).Padding(8, 16)
				} else if len(nodes) == 0 && (a.treeLoading && sp == a.state.ActiveSpace() || a.pageTrees[sp.ID].pending != nil) {
					ui.Text(c, i18n.T("正在读取空间文件夹")).TextColor(t.TextMuted).FontSize(12).Padding(8, 16)
				}
				// Cra's sections: 3 DIPs on top, the pinned rows (with the
				// placeholder taking a drag while there are none), the line,
				// then the rest. The section a drop pins or unpins into lights up.
				ui.Box(c).Height(chrome.ChoiceGap)
				// The sections, the line and the rows all move as Cra's list
				// moves its views: rows coming fade in, rows going fade out
				// where they were, the rest slide, over 0.22 s.
				pinned := ui.Column(c.Key("pinned")).Gap(rowGap).Radius(8).Transition(sectionMove)
				if highlight == sectionPinned && restingPins > 0 {
					pinned.Background(hoverFill(t))
				}
				if live {
					a.tourMark("pinned", pinned)
				}
				pinned.Children(func() {
					outer := a.rowWin
					a.rowWin = a.beginRows(c, sp.ID, "pinned", pinned, tree, scroll)
					slotHere := live && a.slot.active && a.slot.parent == pinRoot
					for i, n := range pins {
						// Folded, the section keeps only the pin holding the
						// open document in sight.
						if sp.PinsCollapsed && !a.holdsOpen(sp, n.Path) {
							continue
						}
						if slotHere && !a.slot.emitted && a.slot.index <= i {
							a.dragSlot(c, 0, pinRoot, a.slot.index, a.slot.self)
							a.slot.emitted = true
						}
						if !a.rowWin.skip(n.Path, a.sidebarRowHeight()) {
							a.nodeRow(c, sp, n, 0, pinRoot, i, live, prev)
						}
						switch {
						case !n.Dir:
						case sp.PinsCollapsed:
							// Folded, a pinned folder shows only the open
							// document it holds, not the rest of its body.
							if doc, parent, index := a.openPeek(sp, n); doc != nil && !a.rowWin.skip(doc.Path, a.sidebarRowHeight()) {
								a.nodeRow(c, sp, doc, 1, parent, index, live, prev)
							}
						default:
							a.folderContent(c, sp, n, 1, live, prev)
						}
						if vault.IsDatabase(n.Path) {
							a.databases.databaseViewTree(c, sp, n, 1, live)
							if mdir := a.databases.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
								a.databaseManagedFolderContent(c, sp, mdir, 1, live, prev)
							}
						}
					}
					if slotHere && !a.slot.emitted {
						a.dragSlot(c, 0, pinRoot, a.slot.index, a.slot.self)
						a.slot.emitted = true
					}
					a.rowWin.flush()
					a.rowWin = outer
					if live && a.listDragging && restingPins == 0 && !(a.slot.active && a.slot.parent == pinRoot) {
						a.pinPlaceholder(c, highlight == sectionPinned)
					}
				})
				today := a.showsAny(sp, nodes) || live && a.slot.active && a.slot.parent != pinRoot
				a.divider(c, live, today, len(pins) > 0 || live && a.listDragging)
				rest := ui.Column(c.Key("today")).Gap(rowGap).Radius(8).Transition(sectionMove)
				if highlight == sectionToday {
					rest.Background(hoverFill(t))
				}
				rest.Children(func() {
					// The rows in a column of their own, whose place the
					// rows' window measures from.
					rows := ui.Column(c.Key("today-rows")).Gap(rowGap)
					rows.Children(func() {
						outer := a.rowWin
						a.rowWin = a.beginRows(c, sp.ID, "today", rows, tree, scroll)
						a.nodes(c, sp, nodes, 0, "", live, prev)
						a.rowWin.flush()
						a.rowWin = outer
					})
				})
				ui.Box(c).Height(40)
			})
		})
	}
	// Every page sits in a Themed, the active one at rest in the window's
	// theme, so a row keeps its identity as its page stops being active:
	// a drag carried to another space goes on from it.
	th := c.Theme()
	if sp != a.state.ActiveSpace() || a.pager.moving() {
		th = spaceTheme(a.docTheme, lookOf(space.ThemeOf(sp), a.docTheme.Dark))
		// Pages have their own colors, but use the window's interface font
		// throughout the slide, including the frame the page lands.
		th.Font = c.Theme().Font
	}
	ui.Themed(c.Key("theme"), th).Grow(1).MinHeight(0).Background(ui.Transparent).Children(build)
}

// sectionMove slides the list's sections and line to new places with
// their rows.
var sectionMove = ui.ElementTransition{Animation: &ui.MotionLayout, Position: true, Colors: true}

// externalMissingBar appears directly under the External Space header only
// when one or more registered external files no longer exist on disk.
func (a *App) externalMissingBar(c *ui.Context, sp *space.Space, missing int, live bool) {
	t := c.Theme()
	bar := ui.Row(c.Key("external-missing-bar")).Height(30).Margin(8, 0, 4, 0).Padding(0, 8, 0, 16).Gap(8).
		Radius(8).AlignItems(ui.Center).Background(hoverFill(t))
	bar.Children(func() {
		ui.Icon(c, iconAlert).FontSize(13).TextColor(t.TextMuted).Shrink(0)
		label := fmt.Sprintf(i18n.T("%d 个文件已不存在"), missing)
		if missing == 1 {
			label = i18n.T("1 个文件已不存在")
		}
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		btn := ui.Box(c.Key("external-clean-btn")).Height(22).PaddingX(12).Radius(8).Shrink(0).Center()
		if live {
			btn.Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
				Label(i18n.T("清理不存在的文件")).Tooltip(i18n.T("仅从外部空间移除，不删除磁盘文件"))
		}
		fill := glass(t)
		if live && btn.Hovered() {
			fill = glassHover(t)
		}
		btn.Background(fill)
		btn.Children(func() {
			ui.Text(c, i18n.T("清理")).FontSize(11.5).FontWeight(500).TextColor(t.Text).SingleLine()
		})
		if live && btn.Clicked() {
			a.cleanMissingExternal(sp)
		}
	})
}

// divider is the seam between the pinned section and the rest: it keeps a
// hairline when pinned items or a drag are present, and stays a quiet 6-DIP
// gap otherwise so a space without pins is not split arbitrarily.
func (a *App) divider(c *ui.Context, live, shown, stroked bool) {
	t := c.Theme()
	h := float32(0)
	if shown {
		if stroked {
			h = 16
		} else {
			h = 6
		}
	}
	line := ui.Box(c.Key("divider")).Height(h).Transition(sectionMove)
	if live {
		b := line.Bounds()
		a.dividerY = b.Y + b.H/2
	}
	if shown && stroked {
		line.Draw(func(p *ui.Painter, r ui.Rect) {
			inset := float32(12 - rowInset)
			p.Fill(ui.Rect{X: r.X + inset, Y: r.Y + (r.H-1)/2, W: r.W - 2*inset, H: 1}, separator(t), 0)
		})
	}
}

// pinPlaceholder is the empty pinned section while something is dragged:
// a dashed row saying "拖到此处置顶", lit while the drop would land there.
func (a *App) pinPlaceholder(c *ui.Context, active bool) {
	t := c.Theme()
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	_ = rad
	row := ui.Row(c.Key("pin-placeholder")).Height(rh).Radius(rad).Gap(8).Center().
		Transition(ui.ElementTransition{Animation: &ui.MotionLayout, Position: true, Enter: &ui.Motion{Opacity: 0}})
	a.rows = append(a.rows, rowFrame{placeholder: true, parent: pinRoot, r: row.Bounds()})
	border := t.TextMuted.Alpha(0.3)
	if active {
		border = t.TextMuted.Alpha(0.6)
		row.Background(hoverFill(t))
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		p.StrokeDashed(ui.Rect{X: r.X, Y: r.Y + insetY, W: r.W, H: max(0, r.H-2*insetY)}, border, rad, 1)
	})
	row.Children(func() {
		ui.Icon(c, iconPin).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, i18n.T("拖到此处置顶")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).NoWrap()
	})
}

// dragSlot is the dashed placeholder holding the target insertion spot in
// the list while a row is lifted onto the floating drag card.
func (a *App) dragSlot(c *ui.Context, depth int, parent string, index int, self bool) {
	t := c.Theme()
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	_ = rad
	row := ui.Box(c.Key("drag-slot")).Height(rh).Background(ui.Transparent)
	var enter *ui.Motion
	if !a.slot.fromList {
		enter = &ui.Motion{Opacity: 0}
	}
	row.Transition(ui.ElementTransition{
		Animation: &ui.MotionLayout,
		Position:  true,
		Match:     "sidebar-drag-slot",
		Enter:     enter,
	})
	a.rows = append(a.rows, rowFrame{
		slot:     true,
		slotSelf: self,
		parent:   parent,
		index:    index,
		depth:    depth,
		r:        row.Bounds(),
		target:   row.LayoutBounds(),
	})
	inset := float32(depth * rowIndent)
	fill, border := dashedSlotColors(t, 1)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		fr := ui.Rect{X: r.X + inset, Y: r.Y + insetY, W: max(0, r.W-inset), H: max(0, r.H-2*insetY)}
		if fill.A > 0 {
			p.Fill(fr, fill, controlRadius)
		}
		p.StrokeDashed(fr, border, controlRadius, 1)
	})
}

// monogram is a document's mark on its tile: the first letter or emoji of
// its title.
func monogram(title string) string {
	for _, r := range title {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		return string(unicode.ToUpper(r))
	}
	if r, _ := utf8.DecodeRuneInString(title); r != utf8.RuneError {
		return string(r)
	}
	return "·"
}

// spaceHeader is the space's header as Cra measures Arc's: 36 DIPs with
// 12 DIP corners, the icon in a 26 DIP box 5 in, the name 36 in at 13
// semibold in the secondary ink. Under the pointer it fills, a chevron
// takes the icon's place (down, or right while the pinned section is
// folded, turning a quarter over 0.12 s) and ••• opens the space's menu. A
// click on the icon folds the pins; renaming is an explicit menu action.
// Files dropped on the header move to the root.
func (a *App) spaceHeader(c *ui.Context, sp *space.Space, live, hasPins bool) {
	t := c.Theme()
	h := ui.Row(c.Key("space-header")).Height(36).PaddingEnd(8).Radius(12).AlignItems(ui.Center).
		Label(i18n.T("空间标题")).IgnoreInput(!live)
	if live {
		a.tourMark("theme", h)
	}
	over := live && a.dropZone(h, "")
	lit := live && h.Hovered()
	// Only a header with pins offers a disclosure action; its menu remains
	// available on hover even when there is nothing to fold.
	switch {
	case over:
		h.Background(t.Accent.Alpha(0.16))
	case lit && hasPins && t.Dark:
		h.Background(white.Alpha(0.1))
	case lit && hasPins:
		h.Background(hoverFill(t))
	}
	ink := t.Text
	collapsed := sp.PinsCollapsed
	titled := false
	h.Children(func() {
		icon := ui.Box(c.Key("header-icon")).Size(26, 26).Margin(0, 0, 0, 8).Center()
		if live && hasPins {
			icon.Focusable().Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(i18n.T("折叠或展开置顶")).Expanded(!collapsed).Tooltip(i18n.T("折叠或展开置顶"))
		}
		icon.Children(func() {
			hasIcon := sp.Icon != "" || sp.Symbol != "" || sp.Image != ""
			chevron := hasPins && (lit || collapsed && !hasIcon)
			if chevron {
				turn := float32(0)
				if collapsed {
					turn = -90
				}
				ui.Icon(c.Key("chevron"), iconChevronDown).FontSize(13).TextColor(t.TextMuted).
					AnimatePose(ui.Pose{Rotate: turn}, ui.MotionControl)
			} else {
				a.spaceGlyph(c, sp.Icon, sp.Symbol, sp.Image, sp.Name, 14.5, t.Accent)
			}
		})
		if live && hasPins && icon.Clicked() {
			sp.PinsCollapsed = !sp.PinsCollapsed
			a.saveState()
		}
		f := &a.spaceForm
		if live && f.open && f.id == sp.ID && f.edit == "name" {
			a.spaceNameField(c, f)
		} else if parent := a.visibleTreeParent(sp, live); parent != "" {
			t := c.Theme()
			pb := ui.ButtonBase(c.Key("tree-parent")).Grow(1).MinWidth(0).Height(28).Padding(0, 8).Radius(controlRadius).
				Gap(6).AlignItems(ui.Center).Justify(ui.Start).Focusable().Cursor(ui.CursorPointer).Label(parent)
			tooltipIfTruncated(pb, parent)
			pInk := t.TextMuted
			if pb.Hovered() || pb.FocusVisible() {
				pb.Background(hoverFill(t))
				pInk = t.Text
			}
			pb.Children(func() {
				ui.Icon(c, iconFolder).FontSize(13).TextColor(pInk).Shrink(0)
				ui.Text(c, parent).FontSize(13).FontWeight(500).TextColor(pInk).SingleLine().MinWidth(0).Grow(1)
			})
			if pb.Clicked() {
				a.jumpFolder(sp, parent, false)
			}
		} else {
			name := ui.Box(c.Key("space-title")).Grow(1).MinWidth(0).Height(30).Justify(ui.Center).Margin(0, 0, 0, 8)
			if live {
				name.Label(sp.Name)
			}
			name.Children(func() {
				ui.Text(c, sp.Name).FontSize(15).FontWeight(600).TextColor(ink).SingleLine().MinWidth(0)
			})
			titled = true
		}
		if !sp.IsExternal() {
			jump := iconButton(c, "jump-folder", iconFolderOpen, i18n.T("目录速跳"), i18n.T("目录速跳"), false).Size(24, 24)
			if sp != a.state.ActiveSpace() {
				jump.Label("")
			}
			if live && jump.Clicked() {
				a.openFolderJump()
			}
		}
		more := iconButton(c, "space-more", iconEllipsis, i18n.T("空间菜单"), i18n.T("空间菜单"), false).Size(24, 24).Shrink(0)
		if !live {
			more.Opacity(0)
		} else {
			revealOnIntent(h, more)
		}
		if live {
			chrome.Menu(c, more, func(m *ui.Menu) { a.listMenu(m, sp) })
		}
		addLabel, addTip := i18n.T("快速新建"), i18n.T("新建文档、数据库或白板")
		if sp.IsExternal() {
			addLabel, addTip = i18n.T("在外部空间打开文件"), i18n.T("只添加选中的文件，保留原位置")
		}
		add := iconButton(c, "space-new", iconPlus, addLabel, addTip, false).Size(24, 24).Shrink(0).Margin(0, 0, 0, 4)
		if !live || !lit && !h.FocusWithin() && !add.Hovered() && !add.FocusVisible() && !a.newModal.open {
			add.Opacity(0.55)
		}
		if live && add.Clicked() {
			if sp.IsExternal() {
				a.chooseExternalFiles()
			} else {
				a.openNewModal(a.creationDir())
			}
		}
	})
	if !live {
		return
	}
	// A click on the space's name, outside the header's buttons, lists the
	// root folder in the note list; the header keeps its menu and drops.
	if titled {
		h.Cursor(ui.CursorPointer)
	}
	if titled && h.Clicked() {
		a.navigation.selectFolder(".")
		a.navigation.tagsMode = false
	}
	chrome.ContextMenu(c, h, func(m *ui.Menu) {
		a.sidebarMenuOpen = true
		a.listMenu(m, sp)
	})
	if f := &a.spaceForm; f.open && f.id == sp.ID && f.edit == "theme" {
		a.themeCard(c, f, h)
	}
}

// dropZone makes e take files and folders dragged onto it, moving them into
// the folder dir, and reports whether one is over it.
func (a *App) dropZone(e ui.Element, dir string) bool {
	if d, ok := ui.Drop[dragged](e); ok {
		if a.foreign(d) {
			a.moveGroupAcross(d.space, a.dragGroup(d.space, d.rel), a.state.ActiveSpace().ID, dir)
		} else {
			a.moveIntoGroup(d.rel, dir)
		}
	}
	d, over := ui.DragOver[dragged](e)
	if !over {
		return false
	}
	if a.foreign(d) {
		return true
	}
	group := a.dragGroup(d.space, d.rel)
	for _, m := range group {
		if under(dir, m) {
			return false
		}
	}
	for _, m := range group {
		if m != dir && parentDir(m) != dir {
			return true
		}
	}
	return false
}

// nodes builds the rows of folders and documents of the folder parent, the
// open folders' children under them. What is pinned or a favorite shows
// there alone: it has no row here.
func (a *App) nodes(c *ui.Context, sp *space.Space, nodes []*vault.Node, depth int, parent string, live bool, prev []rowFrame) {
	slotHere := live && a.slot.active && a.slot.parent == parent
	for i, n := range nodes {
		if a.navigation.three && !n.Dir && !vault.IsDatabase(n.Path) {
			continue
		}
		if a.hidden(sp, n) {
			continue
		}
		if slotHere && !a.slot.emitted && a.slot.index <= i {
			a.dragSlot(c, depth, parent, a.slot.index, a.slot.self)
			a.slot.emitted = true
		}
		if !a.rowWin.skip(n.Path, a.sidebarRowHeight()) {
			a.nodeRow(c, sp, n, depth, parent, i, live, prev)
		}
		if n.Dir {
			a.folderContent(c, sp, n, depth+1, live, prev)
		} else if vault.IsDatabase(n.Path) {
			a.databases.databaseViewTree(c, sp, n, depth+1, live)
			if mdir := a.databases.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
				a.databaseManagedFolderContent(c, sp, mdir, depth+1, live, prev)
			}
		}
	}
	if slotHere && !a.slot.emitted {
		a.dragSlot(c, depth, parent, a.slot.index, a.slot.self)
		a.slot.emitted = true
	}
}

// holdsOpen reports whether the open document is rel of the space sp or
// inside it (including a database's folded managed folder).
func (a *App) holdsOpen(sp *space.Space, rel string) bool {
	if a.doc == nil || a.doc.space != sp {
		return false
	}
	if under(a.doc.rel, rel) {
		return true
	}
	if vault.IsDatabase(rel) {
		mdir := strings.TrimSuffix(rel, vault.ExtDatabase)
		return mdir != "" && !sp.IsPinned(mdir) && under(a.doc.rel, mdir)
	}
	return false
}

// databaseManagedFolderContent renders a database's folded backing folder:
// when collapsed it peeks only the active open record (Arc FolderPeek); when
// expanded it shows a collapsible header row so the user can fold the raw data
// files away in one click without collapsing the database's views.
func (a *App) databaseManagedFolderContent(c *ui.Context, sp *space.Space, mdir *vault.Node, depth int, live bool, prev []rowFrame) {
	if mdir == nil || sp.IsPinned(mdir.Path) {
		return
	}
	if !sp.IsExpanded(mdir.Path) {
		if doc, parent, index := a.openPeek(sp, mdir); doc != nil && !a.rowWin.skip(doc.Path, a.sidebarRowHeight()) {
			a.nodeRow(c, sp, doc, depth, parent, index, live, prev)
		}
		return
	}
	t := c.Theme()
	indent := float32(depth * rowIndent)
	count := docCount(mdir)
	hdr := ui.Row(c.Key("db-files-hdr:"+sp.ID+"/"+mdir.Path)).Height(28).
		Margin(4, 0, 0, indent).Padding(0, 12, 0, 16).Radius(8).Gap(8).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().
		Role(ui.RoleButton).Label(i18n.T("收起数据文件")).Tooltip(i18n.T("收起数据文件")).
		Transition(ui.ElementTransition{Animation: &ui.MotionLayout, Position: true, Enter: &ui.Motion{Y: -6}, Exit: &ui.Motion{}})
	if live && hdr.Hovered() {
		hdr.Background(hoverFill(t))
	}
	hdr.Children(func() {
		ui.Icon(c, iconChevronDown).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, i18n.T("数据文件")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		if count > 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(11).FontWeight(500).TextColor(t.TextMuted).NoWrap()
		}
	})
	if live && hdr.Clicked() {
		sp.SetExpanded(mdir.Path, false)
		a.saveState()
	}
	a.folderBody(c, sp, mdir, depth+1, live, prev)
}

// openPeek is the open document inside the folder n with the folder it sits
// in and its index there, for the single row a folded pinned folder keeps in
// sight; nil when n does not hold the open document.
func (a *App) openPeek(sp *space.Space, n *vault.Node) (*vault.Node, string, int) {
	if !n.Dir || !a.holdsOpen(sp, n.Path) || a.doc.rel == n.Path {
		return nil, "", 0
	}
	doc := vault.Find(n.Children, a.doc.rel)
	if doc == nil || a.hidden(sp, doc) {
		return nil, "", 0
	}
	parent, kids := parentDir(doc.Path), n.Children
	if pn := vault.Find(n.Children, parent); pn != nil {
		kids = pn.Children
	}
	return doc, parent, max(0, slices.IndexFunc(kids, func(k *vault.Node) bool { return k.Path == doc.Path }))
}

// folderContent is what a folder shows under its row: open, its rows; closed,
// the open document when it holds it, one level in, as Arc keeps the open
// tab of a closed folder in sight.
func (a *App) folderContent(c *ui.Context, sp *space.Space, n *vault.Node, depth int, live bool, prev []rowFrame) {
	if sp.IsExpanded(n.Path) {
		a.folderBody(c, sp, n, depth, live, prev)
		return
	}

}

// folderBody is an open folder's rows, or a line saying it is empty.
func (a *App) folderBody(c *ui.Context, sp *space.Space, n *vault.Node, depth int, live bool, prev []rowFrame) {
	if !a.showsAny(sp, n.Children) {
		if live && a.slot.active && a.slot.parent == n.Path && !a.slot.emitted {
			a.dragSlot(c, depth, n.Path, a.slot.index, a.slot.self)
			a.slot.emitted = true
			return
		}
		key := "empty:" + n.Path
		if a.rowWin.skip(key, rowEmptyHeight) {
			return
		}
		enter := &ui.Motion{Y: -6}
		if a.scrolledIn(sp.ID, key, c.Now()) {
			enter = nil
		}
		ui.Text(c.Key(key), i18n.T("空文件夹")).FontSize(12).TextColor(c.Theme().TextMuted).
			PaddingStart(float32(depth*rowIndent + rowIconStart + rowIconSize + rowGlyphGap)).Height(rowEmptyHeight).
			Transition(ui.ElementTransition{Animation: &ui.MotionLayout, Position: true, Enter: enter, Exit: &ui.Motion{}})
		return
	}
	a.nodes(c, sp, n.Children, depth, n.Path, live, prev)
}

// docCount is how many documents a folder holds, at any depth, as a closed
// folder tells on hover.
func docCount(n *vault.Node) int {
	k := 0
	for _, ch := range n.Children {
		if ch.Dir {
			k += docCount(ch)
		} else {
			k++
		}
	}
	return k
}

func (a *App) folderDocCount(n *vault.Node) int {
	if a.docCounts != nil && a.treeNodes[n.Path] == n {
		return a.docCounts[n.Path]
	}
	return docCount(n)
}

// sidebarFileTitle returns the display label for a sidebar file or folder:
// folders keep their name, while files include their format extension so
// Markdown, whiteboard, database and other formats are immediately distinct.
func sidebarFileTitle(rel, title string, dir bool) string {
	if dir {
		return title
	}
	ext := vault.FileExt(rel)
	if ext == "" {
		return title
	}
	if strings.HasSuffix(strings.ToLower(title), strings.ToLower(ext)) {
		return title
	}
	return title + ext
}

// nodeRow is a folder's or a document's row: a click opens it, its context
// menu offers renaming, and dragging lifts it onto a floating card while a
// dashed slot holds where it will land in the list, into a folder, across
// the divider to pin or unpin, or onto the favorites.
func (a *App) nodeRow(c *ui.Context, sp *space.Space, n *vault.Node, depth int, parent string, index int, live bool, prev []rowFrame) {
	t := c.Theme()
	rowTitle := n.Title()
	if !n.Dir && vault.IsDatabase(n.Path) {
		if live := a.residentDocument(sp.ID, n.Path); live != nil && live.dbView != nil && live.dbView.Store != nil {
			if db := live.dbView.Store.Database(); db != nil && db.Title != "" {
				rowTitle = db.Title
			}
		}
	}
	rowTitle = sidebarFileTitle(n.Path, rowTitle, n.Dir)
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	_ = rad
	fontSize, iconSize := a.sidebarRowFontSize(), a.sidebarRowIconSize()
	_ = fontSize
	_ = iconSize
	chosen := !n.Dir && a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path
	highlighted := a.rowHighlighted(sp, n.Path, chosen)
	if (a.navigation.three || a.navigation.listMode) && n.Dir && a.navigation.folder == n.Path {
		highlighted = true
	}
	open := n.Dir && sp.IsExpanded(n.Path)
	renaming := live && !a.renameInList && a.renameSpace == sp.ID && a.renaming == n.Path
	pinned := !n.Dir && inPins(sp, n.Path)
	opened := pinned && a.isOpen(sp, n.Path)
	missing := !n.Dir && sp.IsExternal() && n.Missing
	dim := pinned && !opened || missing
	inset := float32(depth * rowIndent)

	row := ui.Row(c.Key("node:" + n.Path))
	locating := live && a.search.reveal == (place{sp.ID, n.Path})
	if locating {
		row.ScrollIntoView()
		if w := a.rowWin; w != nil {
			r := row.Bounds()
			if r.H > 0 && r.Y >= w.view.Y && r.Y+r.H <= w.view.Y+w.view.H {
				a.search.reveal = place{}
			}
		}
	}
	// The row dragged to another space keeps dragging from its page,
	// which no longer acts.
	carried := a.carried != nil && *a.carried == dragged{sp.ID, n.Path}
	if live && !renaming || carried {
		row.Drag(dragged{sp.ID, n.Path})
	}
	dragging := (live || carried) && row.Dragging()
	if dragging {
		a.sees(dragged{sp.ID, n.Path})
		px, py, _ := c.Root().PointerPosition()
		if !a.dragGrab.active || a.dragGrab.space != sp.ID || a.dragGrab.rel != n.Path {
			if a.picksSpace == sp.ID && len(a.picks) > 0 && !a.picks[n.Path] {
				a.clearPicks("")
			}
			var rb ui.Rect
			for _, pf := range prev {
				if pf.rel == n.Path {
					rb = pf.r
					break
				}
			}
			if rb.W <= 0 {
				rb = row.Bounds()
			}
			cardX, cardY, cardW := rb.X+inset, rb.Y, rb.W-inset
			if cardW <= 0 {
				cardW = a.sidebarW() - 2*rowInset - inset
			}
			gx := min(max(px-cardX, 8), max(8, cardW-8))
			gy := min(max(py-cardY, 4), rh-4)
			a.dragGrab = dragGrab{
				active:     true,
				space:      sp.ID,
				rel:        n.Path,
				count:      len(a.dragGroup(sp.ID, n.Path)),
				dir:        n.Dir,
				openFolder: open,
				holdsOpen:  a.holdsOpen(sp, n.Path),
				dim:        dim,
				title:      rowTitle,
				grabX:      gx,
				grabY:      gy,
				cardW:      cardW,
				x:          px - gx,
				y:          py - gy,
				started:    c.Now(),
			}
		} else {
			a.dragGrab.x = px - a.dragGrab.grabX
			a.dragGrab.y = py - a.dragGrab.grabY
			a.dragGrab.count = len(a.dragGroup(sp.ID, n.Path))
			a.dragGrab.openFolder = open
			a.dragGrab.holdsOpen = a.holdsOpen(sp, n.Path)
			a.dragGrab.dim = dim
		}
		// Keep the source node alive with zero layout footprint so MyGo's
		// drag stays active while the floating card owns all visuals.
		row.Absolute().Size(0, 0).Background(ui.Transparent).Transition(ui.ElementTransition{Colors: true})
		return
	}

	leading := inset + rowIconStart
	if n.Dir {
		leading = inset + rowLeading
	}
	row.Height(rh).PaddingStart(leading).PaddingEnd(12).Gap(rowGlyphGap).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Focusable().Role(ui.RoleTreeItem).Level(depth + 1).Selected(highlighted).Label(rowTitle)
	if n.Dir {
		row.Expanded(open)
		if live && !renaming {
			// The context sees arrow keys claimed by a parent focus group before
			// raw input. Register them on the active folder row.
			if row.Shortcut(0, ui.KeyRight) && !open || row.Shortcut(0, ui.KeyLeft) && open {
				a.toggleFolder(n.Path)
			}

		}
	}
	if sp.IsExternal() {
		tip := sp.ExternalFiles[n.Path]
		if n.Missing {
			tip = i18n.T("文件已不存在") + " · " + tip
		}
		row.Tooltip(tip)
	}

	justLanded := live && a.dragGrab.active && !a.dragGrab.consumed && a.dragGrab.space == sp.ID && a.dragGrab.rel == n.Path
	if justLanded {
		if !a.reduceMotion && !renaming {
			a.dragSettle = dragSettle{
				active:     true,
				space:      sp.ID,
				rel:        n.Path,
				count:      max(1, a.dragGrab.count),
				dir:        n.Dir,
				openFolder: open,
				holdsOpen:  a.holdsOpen(sp, n.Path),
				dim:        dim,
				title:      rowTitle,
				fromX:      a.dragGrab.x,
				fromY:      a.dragGrab.y,
				fromW:      a.dragGrab.cardW,
				started:    c.Now(),
			}
		}
		a.dragGrab = dragGrab{}
	}
	settling := live && !renaming && a.dragSettle.active && a.dragSettle.space == sp.ID && a.dragSettle.rel == n.Path
	var settleK float32
	if settling {
		elapsed := c.Now().Sub(a.dragSettle.started)
		if a.reduceMotion || elapsed >= dragSettleDur {
			a.dragSettle = dragSettle{}
			settling = false
		} else {
			settleK = ui.MotionLayout.Ease(min(max(float32(elapsed)/float32(dragSettleDur), 0), 1))
		}
	}

	if locating {
		// A result must reach its final row position before scrolling to it.
	} else if justLanded {
		row.Transition(ui.ElementTransition{Colors: true})
	} else {
		enter := &ui.Motion{}
		if depth > 0 {
			enter.Y = -6
		} else if chosen && !a.newDocPulse.IsZero() {
			enter = nil
		}
		if a.scrolledIn(sp.ID, n.Path, c.Now()) {
			enter = nil
		}
		row.Transition(ui.ElementTransition{
			Animation: &ui.MotionLayout,
			Position:  true,
			Enter:     enter,
			Exit:      &ui.Motion{},
		})
	}
	if row.Focused() {
		a.rowWin.focused()
	}

	if live {
		rb := row.Bounds()
		a.rows = append(a.rows, rowFrame{rel: n.Path, parent: parent, index: index, depth: depth, dir: n.Dir, open: open, r: rb})
		if settling {
			tr := row.LayoutBounds()
			if tr.W <= 0 {
				tr = rb
			}
			if tr.W <= 0 {
				for _, pf := range prev {
					if pf.slot && pf.parent == parent {
						tr = pf.target
						if tr.W <= 0 {
							tr = pf.r
						}
						break
					}
					if pf.rel == n.Path {
						tr = pf.r
					}
				}
			}
			if tr.W <= 0 && len(a.rows) >= 2 {
				above := a.rows[len(a.rows)-2].r
				if above.W > 0 {
					tr = ui.Rect{X: above.X, Y: above.Y + above.H + rowGap, W: above.W, H: rh}
				}
			}
			if tr.W <= 0 {
				tr = ui.Rect{X: row.Bounds().X, Y: a.dragSettle.fromY, W: a.sidebarW() - 2*rowInset, H: rh}
			}
			a.dragSettle.toRect = ui.Rect{X: tr.X + inset, Y: tr.Y, W: tr.W - inset, H: tr.H}
			a.dragSettle.hasTarget = true
			a.dragSettle.openFolder = open
			a.dragSettle.holdsOpen = a.holdsOpen(sp, n.Path)
			a.dragSettle.dim = dim
		}
	}

	fileOver := false
	if live && n.Dir && !sp.IsExternal() {
		if fileOver = row.FileDragOver(); fileOver {
			a.setFileDropOver(fileDropFolder, n.Name)
		}
		if files := row.DroppedFiles(); len(files) > 0 {
			a.importDroppedFiles(sp, n.Path, files)
		}
	}
	d := a.listDrop
	into := live && (d != nil && d.kind == dropInto && d.parent == n.Path || fileOver)
	hovered := live && !settling && row.Hovered() && a.listDrop == nil && !a.listDragging
	minus := opened && hovered && !renaming
	if minus {
		row.PaddingEnd(8)
	}
	if hovered && !renaming {
		a.preview.pointer = place{sp.ID, n.Path}
		// Resting here previews a closed folder's documents, or the
		// document.
		switch {
		case n.Dir && !open:
			a.hoverRow(previewFolder, sp, n.Path, row.Bounds())
		case !n.Dir && !n.Missing && a.overClosed != (place{sp.ID, n.Path}):
			// Not while the pointer is on the row's minus, about to click it.
			a.hoverRow(previewDoc, sp, n.Path, row.Bounds())
		}
	}
	if a.dragGrab.active && a.dragGrab.space == sp.ID && n.Path != a.dragGrab.rel && under(n.Path, a.dragGrab.rel) {
		row.Opacity(0.45)
	}
	var fill ui.Color
	switch {
	case settling:
	case highlighted:
		fill = t.Accent.Alpha(0.10)
	case hovered:
		fill = hoverFill(t)
	}
	// The fill starts after the indent, so the gutter by a folder's rows
	// stays empty, as Arc's does; the row's own background, which a chosen
	// tree item would take, is none.
	row.Background(ui.Transparent)
	slotFade := 1 - settleK
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if settling {
			sfill, sborder := dashedSlotColors(t, slotFade)
			sfr := ui.Rect{X: r.X + inset, Y: r.Y + insetY, W: max(0, r.W-inset), H: max(0, r.H-2*insetY)}
			if sfill.A > 0 {
				p.Fill(sfr, scaleAlpha(sfill, slotFade), rad)
			}
			p.StrokeDashed(sfr, scaleAlpha(sborder, slotFade), rad, 1)
			return
		}
		fr := ui.Rect{X: r.X + inset, Y: r.Y + insetY, W: r.W - inset, H: max(0, r.H-2*insetY)}
		if fill.A > 0 {
			p.Fill(fr, fill, controlRadius)
		}
		if into {
			p.Stroke(fr, t.Text.Alpha(0.3), rad, 1.5)
		}
	})
	closed := false
	if !settling {
		row.Children(func() {
			// With the note list beside it the tree shows folders and databases
			// only; a folder without such children has nothing to unfold.
			nested := len(n.Children)
			if n.Dir && a.navigation.three {
				nested = 0
				for _, child := range n.Children {
					if child.Dir || vault.IsDatabase(child.Path) {
						nested++
					}
				}
			}
			if n.Dir {
				chevron, folder := iconChevronRight, iconFolder
				if open && nested > 0 {
					chevron, folder = iconChevronDown, iconFolderOpen
				}
				if nested > 0 {
					ui.Icon(c, chevron).FontSize(rowChevronSize).Shrink(0).TextColor(t.Text)
				} else {
					ui.Box(c).Size(rowChevronSize, rowChevronSize).Shrink(0)
				}
				ui.Icon(c, folder).FontSize(rowIconSize).Shrink(0).TextColor(a.sidebarFolderIconColor(t))
			} else if icon := ui.Icon(c, iconFileSimple).FontSize(rowIconSize).Shrink(0).TextColor(t.TextMuted); dim {
				icon.Opacity(closedIconAlpha)
			}
			if renaming {
				a.renameField(c)
				return
			}
			ink := t.Text
			if dim {
				ink = closedInk(t)
			}
			if n.Dir && open && nested > 0 {
				ink = t.Text.Alpha(0.7)
			}
			ui.Text(c, docName(rowTitle)).FontSize(14).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
			if n.Dir && !open && hovered {
				// A closed folder tells how many documents it holds.
				ui.Text(c, fmt.Sprint(a.folderDocCount(n))).FontSize(11).FontWeight(500).TextColor(t.TextMuted)
			}
			if n.Dir && !sp.IsExternal() && (hovered || sp.IsTopFolder(n.Path)) && a.topFolderPin(c, sp, n.Path, hovered, live) {
				closed = true
			}
			if !n.Dir && vault.IsDatabase(n.Path) {
				viewsOpen := sp.IsExpanded(n.Path)
				mdir := a.databases.managedFolderFor(sp, n)
				if mdir != nil && sp.IsPinned(mdir.Path) {
					mdir = nil
				}
				mdirOpen := mdir != nil && sp.IsExpanded(mdir.Path)
				dbOpen := viewsOpen || mdirOpen
				if hovered || dbOpen || chosen || a.holdsOpen(sp, n.Path) {
					glyph := iconChevronRight
					tip := i18n.T("展开视图")
					if dbOpen {
						glyph = iconChevronDown
						if viewsOpen {
							tip = i18n.T("收起视图")
						} else {
							tip = i18n.T("收起数据文件")
						}
					}
					fb := ui.Box(c.Key("db-views-fold")).Size(20, 20).Radius(8).Shrink(0).Center().Cursor(ui.CursorPointer).
						Focusable().Role(ui.RoleButton).Label(tip).Tooltip(tip)
					if fb.Hovered() {
						fb.Background(hoverFill(t))
					}
					fb.Children(func() { ui.Icon(c, glyph).FontSize(12).TextColor(t.TextMuted) })
					if fb.Clicked() {
						if dbOpen {
							sp.SetExpanded(n.Path, false)
							if mdir != nil {
								sp.SetExpanded(mdir.Path, false)
							}
						} else {
							sp.SetExpanded(n.Path, true)
						}
						a.saveState()
						closed = true
					}
				}
			}
			switch {
			case minus:
				// The button takes the dot's place while hovered, as Arc's.
				closeSize := min(float32(24), rh-6)
				b := ui.Box(c.Key("close-open")).Size(closeSize, closeSize).Radius(8).Shrink(0).Cursor(ui.CursorPointer).
					Focusable().Role(ui.RoleButton).Label(i18n.T("关闭并保持置顶")).Tooltip(i18n.T("关闭并保持置顶"))
				if b.Hovered() {
					b.Background(hoverFill(t))
					a.overClose = place{sp.ID, n.Path}
				}
				ink := closeMarkInk(t)
				b.Draw(func(p *ui.Painter, r ui.Rect) { minusMark(p, r, ink) })
				if b.Clicked() {
					a.closeOpen(sp, n.Path)
					delete(a.picks, n.Path)
					if len(a.picks) == 0 {
						a.picksSpace = ""
					}
					closed = true
				}
			case chosen && (a.doc.saveErr != nil || !a.autosaveEnabled() && a.doc.dirty()):
				dotColor, dotTip := t.Accent, i18n.T("已修改")
				if a.doc.saveErr != nil {
					dotColor, dotTip = t.Danger, i18n.T("保存失败")
				}
				ui.Box(c).Size(6, 6).Radius(8).Background(dotColor).Tooltip(dotTip)
			case missing:
				ui.Icon(c, iconAlert).FontSize(12).TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
			}
			if into {
				intoBadge(c)
			}
		})
	}
	if !live {
		return
	}
	chrome.ContextMenu(c, row, func(m *ui.Menu) {
		a.sidebarMenuOpen = true
		if raw := a.rawGroupFor(sp.ID, n.Path); len(raw) > 1 {
			a.pickedMenu(m, sp, raw)
			return
		}
		a.nodeMenu(m, sp, n)
	})
	if !renaming && a.renaming == "" && !c.FocusTakesText() {
		if row.Shortcut(ui.Cmd, ui.KeyC) {
			a.clipboard.copyEntries(sp, a.dragGroup(sp.ID, n.Path))
		}
		// Pasting on a folder fills it; on a document, or a folder that
		// cannot take the copies, the copies land right after the row.
		if row.Shortcut(ui.Cmd, ui.KeyV) {
			if n.Dir && a.clipboard.canPasteInto(sp, n.Path) {
				a.clipboard.pasteInto(sp, n.Path, "")
			} else if a.clipboard.canPasteInto(sp, parentDir(n.Path)) {
				a.clipboard.pasteInto(sp, parentDir(n.Path), n.Path)
			}
		}
	}
	switch {
	case renaming, closed:
	case row.Clicked():
		// The row clicked is in use: no preview pops over it, or takes its
		// keys, until the pointer leaves it.
		a.dismissPreview()
		a.preview.suppress = place{sp.ID, n.Path}
		mods := row.ClickModifiers()
		if mods&(ui.Cmd|ui.Shift) != 0 {
			a.pickRow(sp, n.Path, mods&ui.Shift != 0)
		} else {
			a.clearPicks(n.Path)
			if n.Dir {
				a.navigation.selectFolder(n.Path)
				a.navigation.tagsMode = false
				a.toggleFolder(n.Path)
			} else {
				if dir := parentDir(n.Path); dir != "" {
					a.navigation.selectFolder(dir)
				} else {
					a.navigation.selectFolder(".")
				}
				a.navigation.tagsMode = false
				rel := n.Path
				a.prepareNavigation(sp, rel, func() { a.open(rel) })
			}
		}
	}
}

// renameField edits the name of the row being renamed: Enter or leaving
// it keeps the name, Escape gives up.
func (a *App) renameField(c *ui.Context) {
	// The row being renamed is usually the chosen one, whose Selected state
	// hands its children the accent text color (white); the row itself is
	// drawn transparent, so the field must keep the theme's text color.
	in := chrome.TextInput(c.Key("rename"), &a.newName).Grow(1).MinWidth(0).Height(26).Padding(4, 8).
		TextColor(c.Theme().Text).AutoFocus().Label(i18n.T("名称"))
	switch {
	case c.Shortcut(0, ui.KeyEscape):
		a.renaming, a.renameInList, a.openAfterRename = "", false, ""
		a.clipboard.flushPendingDupUndo("", "")
	case in.Submitted():
		a.commitRename()
	case a.renameFocused && !in.Focused():
		a.finishRename(false)
	}
	a.renameFocused = in.Focused()
}

// nodeMenu is the context menu of a folder's or document's row, as Cra's
// tab and folder menus.
func (a *App) nodeMenu(m *ui.Menu, sp *space.Space, n *vault.Node) {
	pin := i18n.T("置顶")
	if sp.IsPinned(n.Path) {
		pin = i18n.T("取消置顶")
	}
	if n.Dir {
		if m.Item(i18n.T("重命名")).Chosen() {
			a.renameIn(sp, n.Path)
		}
		a.clipboard.copyMenu(m, sp, n.Path, n.Path, "")
		m.Separator()
		if m.Item(i18n.T("新建文档")).Chosen() {
			a.newDoc(n.Path)
		}
		if m.Item(i18n.T("新建白板")).Chosen() {
			a.newWhiteboard(n.Path)
		}
		if a.menuKey(m.Item(i18n.T("新建数据库")), "new-database").Chosen() {
			a.databases.newDatabase(n.Path)
		}
		a.templateMenu(m, n.Path)
		if m.Item(i18n.T("在其中新建文件夹")).Chosen() {
			a.newFolder(n.Path)
		}
		if m.Item(pin).Chosen() {
			a.togglePin(sp, n.Path)
		}
		folders := collectFolders(a.tree)
		hasTarget := parentDir(n.Path) != ""
		for _, f := range folders {
			if !under(f.Path, n.Path) {
				hasTarget = true
				break
			}
		}
		if hasTarget && !sp.IsExternal() {
			m.Separator()
			m.Submenu(i18n.T("移到文件夹"), func(sub *ui.Menu) {
				if parentDir(n.Path) != "" {
					if sub.Item(i18n.T("根目录")).Chosen() {
						a.placeEntry(n.Path, "", len(a.childrenOf("")))
					}
					if len(folders) > 0 {
						sub.Separator()
					}
				}
				for _, f := range folders {
					if sub.Item(folderMenuLabel(f.Path)).Disabled(under(f.Path, n.Path) || parentDir(n.Path) == f.Path && !sp.IsPinned(n.Path)).Chosen() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, f.Path, len(a.childrenOf(f.Path)))
					}
				}
			})
		}
	} else {
		if m.Item(i18n.T("在分屏中打开")).Disabled(a.doc == nil && a.split == nil).Chosen() {
			a.openSplit(sp, n.Path, false, false)
		}
		if m.Item(i18n.T("在新窗口中打开")).Chosen() {
			a.openInWindow(sp, n.Path)
		}
		if vault.IsDatabase(n.Path) {
			a.databases.databaseNodeMenu(m, sp, n)
		}
		if inPins(sp, n.Path) && a.isOpen(sp, n.Path) {
			if m.Item(i18n.T("关闭并保持置顶")).Chosen() {
				a.closeOpen(sp, n.Path)
			}
			m.Separator()
		}
		if m.Item(pin).Chosen() {
			a.togglePin(sp, n.Path)
		}
		fav := i18n.T("添加到收藏")
		if a.state.IsFavorite(sp.ID, n.Path) {
			fav = i18n.T("从收藏中移除")
		}
		if m.Item(fav).Chosen() {
			a.toggleFavorite(sp, n.Path)
		}
		m.Separator()
		if m.Item(i18n.T("重命名")).Chosen() {
			a.renameIn(sp, n.Path)
		}
		a.clipboard.copyMenu(m, sp, n.Path, parentDir(n.Path), n.Path)
		m.Separator()
		if sp.IsExternal() {
			a.spacesMenu(m, sp, n.Path)
			m.Separator()
			if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
				a.revealIn(sp, n.Path)
			}
			if m.Item(i18n.T("从外部空间移除")).Chosen() {
				a.forgetExternal(sp, n.Path)
			}
			return
		}
		folders := collectFolders(a.tree)
		if len(folders) > 0 || parentDir(n.Path) != "" {
			m.Submenu(i18n.T("移到文件夹"), func(sub *ui.Menu) {
				if parentDir(n.Path) != "" {
					if sub.Item(i18n.T("根目录")).Chosen() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, "", len(a.childrenOf("")))
					}
					if len(folders) > 0 {
						sub.Separator()
					}
				}
				for _, f := range folders {
					if sub.Item(folderMenuLabel(f.Path)).Disabled(parentDir(n.Path) == f.Path && !sp.IsPinned(n.Path)).Chosen() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, f.Path, len(a.childrenOf(f.Path)))
					}
				}
			})
		}
		if m.Item(i18n.T("新建包含此文档的文件夹")).Chosen() {
			a.newFolderWith(n.Path)
		}
	}
	a.spacesMenu(m, sp, n.Path)
	m.Separator()
	if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
		a.revealInFinder(n.Path)
	}
	if m.Item(i18n.T("移到废纸篓")).Chosen() {
		a.trash(n.Path)
	}
}

// listMenu is the menu of the list's empty space, as Cra's: the space's
// look first, then what the list can make.
func (a *App) listMenu(m *ui.Menu, sp *space.Space) {
	a.spaceEditMenu(m, sp)
	m.Separator()
	if sp.IsExternal() {
		if m.Item(i18n.T("打开文件")).Chosen() {
			a.chooseExternalFiles()
		}
		a.sortMenu(m, sp)
		if m.Item(a.externalCleanMenuLabel(sp)).Disabled(len(sp.ExternalFiles) == 0).Chosen() {
			a.cleanMissingExternal(sp)
		}
		return
	}
	dir := a.creationDir()
	if m.Item(i18n.T("新建文档")).Shortcut(ui.Cmd, ui.KeyN).Chosen() {
		a.newDoc(dir)
	}
	if m.Item(i18n.T("新建白板")).Shortcut(ui.Cmd|ui.Alt, ui.KeyB).Chosen() {
		a.newWhiteboard(dir)
	}
	if a.menuKey(m.Item(i18n.T("新建数据库")), "new-database").Chosen() {
		a.databases.newDatabase(dir)
	}
	if a.menuKey(m.Item(i18n.T("新建便签")), "new-sticky").Chosen() {
		a.stickies.add()
	}
	if a.menuKey(m.Item(i18n.T("空间便签")), "sticky-shelf").Chosen() {
		a.stickies.show()
	}
	a.templateMenu(m, dir)
	a.sortMenu(m, sp)
	if m.Item(i18n.T("折叠全部文件夹")).Disabled(len(sp.Expanded) == 0).Chosen() {
		sp.Expanded = nil
		a.saveState()
	}
	if m.Item(i18n.T("今日笔记")).Shortcut(ui.Cmd|ui.Alt, ui.KeyT).Chosen() {
		a.openDaily()
	}
	if m.Item(i18n.T("新建文件夹")).Shortcut(ui.Cmd|ui.Shift, ui.KeyN).Chosen() {
		a.newFolder(dir)
	}
	if m.Item(a.clipboard.pasteMenuLabel()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!a.clipboard.canPasteInto(sp, "")).Chosen() {
		a.clipboard.pasteInto(sp, "", "")
	}
	m.Separator()
	if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
		revealDir(sp.Root)
	}
	if m.Item(i18n.T("最近删除")).Chosen() {
		a.trashView.openTrash()
	}
}

// spaceEditMenu keeps the three independent editors available from both
// the header and the space switcher's context menus, and the folder new
// attachments go in.
func (a *App) spaceEditMenu(m *ui.Menu, sp *space.Space) {
	if m.Item(i18n.T("更改空间图标")).Chosen() {
		a.editSpaceProperty(sp, "icon")
	}
	if m.Item(i18n.T("重命名空间")).Disabled(sp.IsExternal()).Chosen() {
		a.editSpaceProperty(sp, "name")
	}
	if m.Item(i18n.T("编辑主题颜色")).Chosen() {
		a.editSpace(sp)
	}
	if m.Item(i18n.T("目录速跳")).Disabled(sp.IsExternal()).Chosen() {
		a.openFolderJump()
	}
	folder := attachmentFolder(sp)
	label := folder
	if sp.SharedAttachments != "" {
		label = sp.SharedAttachments
	} else if sp.BesideNote {
		label = i18n.T("与笔记放在同一目录")
	}
	if label == "" {
		label = i18n.T("文档旁的 assets")
	}
	attachments := m.Submenu(i18n.T("附件目录"), func(sub *ui.Menu) {
		if sub.Item(i18n.T("文档旁的 assets（默认）")).Radio(folder == "" && sp.SharedAttachments == "" && !sp.BesideNote).Chosen() {
			a.setAttachmentsFolder(sp, "")
		}
		a.attachments.attachmentLocationsMenu(sub, sp)
		sub.Separator()
		if sub.Item(i18n.T("选择文件夹")).Chosen() {
			a.chooseAttachmentsFolder(sp)
		}
	})
	attachments.Subtitle(label)
	attachments.Disabled(sp.IsExternal())
}

// Only a held space icon starts a reorder. File and folder drops on the
// same buttons use dragged and keep their own spring-loading behavior.
type spaceIconMove struct{ id string }

const spaceHoldDelay = 400 * time.Millisecond

func (a *App) spaceIconClicked(c *ui.Context, b ui.Element, id string, vertical bool) bool {
	deadline := ui.Local(b, "reorder", func() time.Time { return time.Time{} })
	down := b.Pressed()
	if down && deadline.IsZero() {
		*deadline = c.Now().Add(spaceHoldDelay)
	}
	held := !deadline.IsZero() && !c.Now().Before(*deadline)
	// MyGo captures the source on press and reads its value on movement.
	b.Drag(nil)
	if !down {
		*deadline = time.Time{}
	} else if held {
		b.Drag(spaceIconMove{id}).Cursor(ui.CursorGrabbing)
	} else {
		c.After(deadline.Sub(c.Now()))
	}
	t := c.Theme()
	if held && down || b.Dragging() {
		b.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Stroke(r, t.Accent, 8, 1) })
	}
	if from, over := ui.DragOver[spaceIconMove](b); over && from.id != id {
		after := a.spaceIndex(from.id) < a.spaceIndex(id)
		b.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if vertical {
				if after {
					r.Y += r.H - 2
				}
				r.H = 2
			} else {
				if after {
					r.X += r.W - 2
				}
				r.W = 2
			}
			p.Fill(r, t.Accent, 1)
		})
	}
	if from, dropped := ui.Drop[spaceIconMove](b); dropped && from.id != id {
		// Finish enumerating the old order before changing the slice.
		c.Post(func() {
			if to := a.spaceIndex(id); to >= 0 && a.state.Move(from.id, to) == nil {
				a.saveNavigationState()
				ui.Refresh()
			}
		})
	}
	return b.Clicked() && !held
}

type spaceBarMode uint8

const (
	spaceBarSidebar spaceBarMode = iota
	spaceBarHorizontal
	spaceBarDropdown
)

// spaceBar is the foot of the sidebar, as Arc's: the library at the left,
// the spaces spread evenly across the middle (scrolling when they do not
// fit), the chosen one bright and the others faint, and + at the right.
func (a *App) spaceBar(c *ui.Context) ui.Element {
	return a.spaceBarView(c, spaceBarSidebar, 0, true).Grow(1).MinWidth(0)
}

// barSpaceBar uses the exact slot the toolbar allocated for this frame.
func (a *App) barSpaceBar(c *ui.Context, width float32, up bool) ui.Element {
	return a.spaceBarView(c, spaceBarHorizontal, width, up)
}

// barDropdownSpaceBar renders the space bar at the foot of the horizontal
// sidebar's dropdown panel, matching the normal sidebar layout while keeping
// its own scroll and overflow menu state independent from the toolbar bar.
func (a *App) barDropdownSpaceBar(c *ui.Context, sideW float32) ui.Element {
	return a.spaceBarView(c, spaceBarDropdown, sideW, true).Grow(1).MinWidth(0)
}

func (a *App) spaceBarView(c *ui.Context, mode spaceBarMode, widthHint float32, up bool) ui.Element {
	inBar := mode == spaceBarHorizontal
	inDropdown := mode == spaceBarDropdown
	t := c.Theme()
	active := a.state.ActiveSpace()
	scroll := &a.spaceScroll
	lastFor := &a.spaceBarFor
	springSource := "sidebar"
	if inBar {
		springSource = "bar"
	} else if inDropdown {
		scroll = &a.barSpaceScroll
		lastFor = &a.barSpaceBarFor
		springSource = "dropdown"
	}
	changed := active != nil && *lastFor != active.ID
	if active != nil {
		*lastFor = active.ID
	}
	switchTo := func(id string) {
		a.switchSpace(id)
		if inDropdown && a.barMenu == "sidebar" {
			a.barDoc = a.doc
			a.barLeave = time.Time{}
		}
	}
	draft := a.spaceForm.open && a.spaceForm.id == ""
	// The bar stands on a surface of its own, a hairline round it, so it
	// reads apart from the sidebar's gray above it; the chosen space is a
	// tint on that surface (docs/ui-design.md, "Space bar").
	barH := float32(44)
	padV, padL, padR, footGap := float32(4), float32(8), float32(4), float32(4)
	itemGap := float32(8)
	if inBar {
		barH, padV, padL, padR, footGap, itemGap = 38, 3, 5, 5, 6, 6
	} else if mode == spaceBarSidebar && a.sidebarW() < 300 {
		itemGap = 4
	} else if mode == spaceBarSidebar && a.sidebarW() >= 400 && a.sidebarW() < 500 && len(a.state.Spaces) >= 8 {
		// A dense footer reserves the full width for the space icons before
		// the trailing settings and trash actions take their fixed slots.
		itemGap = 4
	}
	foot := ui.Row(c.Key("spaces")).Height(barH).Padding(padV, padR, padV, padL).Gap(footGap).AlignItems(ui.Center).
		Radius(panelRadius).Background(t.Surface).Border(1, t.Border)
	if inBar {
		foot.Width(widthHint).Shrink(0).Role(ui.RoleGroup).Label(i18n.T("空间栏"))
	}
	if !inDropdown {
		a.tourMark("spaces", foot)
	}
	foot.Children(func() {
		count := len(a.state.Spaces)
		if draft {
			count++
		}
		contentW := float32(count)*30 + float32(max(0, count-1))*itemGap
		list := ui.ScrollHorizontal(c.Key("space-list")).Height(34).
			FocusGroup(ui.Horizontal).Scrollbars(false)
		baseReserve := padL + padR + 2 + footGap + iconButtonSize
		availW := widthHint
		sideW := a.sidebarW()
		if inDropdown && widthHint > 0 {
			sideW = widthHint
		}
		if !inBar {
			availW = foot.Bounds().W
			if availW <= 0 {
				availW = max(0, sideW-2*sidebarPadX)
			}
		}
		fits := availW <= 0 || contentW+baseReserve <= availW+0.5
		width := contentW
		showCount := sideW >= 260
		if inBar {
			if !fits {
				pickerW := barSpacePickerWidth(c, len(a.state.Spaces))
				showCount = availW >= baseReserve+30+pickerW
				if !showCount {
					pickerW = footGap + 2*6 + 13 // keep the count in the tooltip
				}
				width = max(30, availW-baseReserve-pickerW)
			}
			// Changing sides can remount the list with a narrower viewport.
			// Restore only an offset that still shows the active button. Leave
			// manual scrolling alone between changes.
			lastWidth := ui.Local(list, "viewport", func() float32 { return 0 })
			if !fits && *lastWidth != width && active != nil {
				x := float32(a.spaceIndex(active.ID)) * (30 + itemGap)
				if draft {
					x = contentW - 30
				}
				scroll.X = min(x, max(scroll.X, x+30-width))
				scroll.X = max(0, min(scroll.X, contentW-width))
			}
			*lastWidth = width
			list.Grow(1).Basis(0).MinWidth(30)
		} else {
			// Keep the active space button reachable when the footer is sharing
			// its row with the utility actions at the narrowest width.
			list.Grow(1).MinWidth(30)
			width = list.Bounds().W
			if width <= 0 && !fits && availW > 0 {
				barPickerReserve := float32(46)
				switch {
				case len(a.state.Spaces) >= 100:
					barPickerReserve = 62
				case len(a.state.Spaces) >= 10:
					barPickerReserve = 54
				}
				width = max(30, availW-baseReserve-barPickerReserve-12)
			}
		}
		if fits {
			scroll.X = 0
		}
		list.TrackScroll(scroll)
		overflow := !fits || (width > 0 && contentW > width+1)
		if overflow {
			scrollW := width
			list.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputScroll && ev.DX == 0 && ev.DY != 0 {
					scroll.X = max(0, min(max(0, contentW-scrollW), scroll.X+ev.DY))
					return true
				}
				return false
			})
			list.Draw(func(p *ui.Painter, r ui.Rect) {
				visibleW := r.W
				if visibleW <= 0 {
					visibleW = scrollW
				}
				fadeW := min(float32(14), r.W/4)
				if scroll.X > 1 {
					p.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: fadeW, H: r.H}, ui.LinearGradient{Angle: 90, From: t.Surface, To: t.Surface.Alpha(0)}, 0)
				}
				if scroll.X < contentW-visibleW-1 {
					p.FillGradient(ui.Rect{X: r.X + r.W - fadeW, Y: r.Y, W: fadeW, H: r.H}, ui.LinearGradient{Angle: 270, From: t.Surface, To: t.Surface.Alpha(0)}, 0)
				}
			})
		}
		list.Children(func() {
			// As wide as the bar at least, so a few spaces spread across it.
			row := ui.Row(c.Key("space-row")).Height(34).Gap(itemGap).Justify(ui.Start).AlignItems(ui.Center)
			if !inBar {
				row.MinWidth(width)
			}
			row.Children(func() {
				for i, s := range a.state.Spaces {
					tip := s.Name
					if i < 9 {
						tip = fmt.Sprintf("%s (%s)", s.Name, combo(ui.Cmd, spaceKeys[i]).Label())
					}
					b := ui.Box(c.Key("space-"+s.ID)).Size(30, 30).Shrink(0).Radius(8).Center().Cursor(ui.CursorPointer).
						Focusable().Role(ui.RoleButton).Label(i18n.T("切换到 ") + s.Name).Tooltip(tip)
					on := active != nil && s.ID == active.ID && !draft
					b.Checked(on)
					if on {
						b.Tooltip(i18n.T("更改空间图标")).Expanded(a.spaceForm.open && a.spaceForm.id == s.ID && a.spaceForm.edit == "icon")
					}
					if on && changed && list.FocusWithin() {
						b.Focus()
					}
					if on && changed || b.FocusVisible() {
						b.ScrollIntoView()
					}
					targeted := a.spaceIconDrag(c, b, s, on, springSource)
					if b.Hovered() && !on || targeted {
						b.Background(hoverFill(t))
					}
					if on {
						b.Background(t.Accent.Alpha(0.12))
					}
					b.Children(func() { a.spaceBarGlyph(c, s.Icon, s.Symbol, s.Image, s.Name, on, b.Hovered()) })

					chrome.ContextMenu(c, b, func(m *ui.Menu) {
						a.sidebarMenuOpen = true
						a.spaceEditMenu(m, s)
						m.Separator()
						if s.IsExternal() {
							if m.Item(a.externalCleanMenuLabel(s)).Disabled(len(s.ExternalFiles) == 0).Chosen() {
								a.cleanMissingExternal(s)
							}
						} else if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
							revealDir(s.Root)
						}
						m.Separator()
						if m.Item(i18n.T("从 FreeFolio 移除")).Disabled(s.IsExternal() || len(a.state.Spaces) < 2).Chosen() {
							a.removeSpace(s.ID)
						}
					})
					if a.spaceIconClicked(c, b, s.ID, false) {
						if on {
							if a.spaceForm.open && a.spaceForm.id == s.ID && a.spaceForm.edit == "icon" {
								a.cancelSpaceForm()
							} else {
								a.editSpaceProperty(s, "icon")
							}
						} else {
							switchTo(s.ID)
						}
					}
					showIconPicker := !inBar || (a.barMenu != "sidebar" && !a.floatingSidebarVisible())
					if f := &a.spaceForm; showIconPicker && f.open && f.id == s.ID && f.edit == "icon" {
						a.iconPicker(c, f, b)
					}
				}
				if f := &a.spaceForm; draft {
					// The draft takes its place at the end, chosen.
					d := ui.Box(c.Key("space-draft")).Size(30, 30).Shrink(0).Center().Label(i18n.T("新空间"))
					if changed || *lastFor != "draft" {
						d.ScrollIntoView()
					}
					d.Children(func() { a.spaceBarGlyph(c, f.icon, f.symbol, f.image, f.name, true, false) })
				}
			})
		})
		if draft {
			*lastFor = "draft"
		}
		if fits {
			if inDropdown {
				a.barSpacePickerOpen = false
			}
		} else {
			pickerPad := float32(8)
			if inBar {
				pickerPad = 6
			} else {
				ui.Box(c).Width(8).Shrink(0)
			}
			picker := ui.ButtonBase(c.Key("all-spaces")).Height(barH + 4).Center().Shrink(0).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).
				Label(i18n.T("全部空间")).Tooltip(fmt.Sprintf(i18n.T("全部空间（共 %d 个）"), len(a.state.Spaces)))
			lit := picker.Hovered() || picker.FocusVisible()
			picker.Children(func() {
				pill := ui.Row(c.Key("all-spaces-pill")).Height(28).PaddingX(pickerPad).Gap(4).Radius(controlRadius).Center()
				if lit {
					pill.Background(hoverFill(t))
				}
				pill.Children(func() {
					if showCount {
						ui.Text(c, fmt.Sprint(len(a.state.Spaces))).FontSize(11).FontWeight(600).TextColor(t.TextMuted).NoWrap()
					}
					chev := iconChevronUp
					if inBar && !up {
						chev = iconChevronDown
					}
					ui.Icon(c, chev).FontSize(13).TextColor(t.TextMuted)
				})
			})
			buildPicker := func(m *ui.Menu) {
				for i, s := range a.state.Spaces {
					item := m.Item(s.Name).Checked(active != nil && s.ID == active.ID)
					if i < 9 {
						item.Shortcut(ui.Cmd, spaceKeys[i])
					}
					if item.Chosen() {
						switchTo(s.ID)
					}
				}
				m.Separator()
				if m.Item(i18n.T("新建空间")).Chosen() {
					a.newSpaceForm()
				}
			}
			if inDropdown {
				chrome.Menu(c, picker, buildPicker, ui.PopoverMenuButtonOptions{Open: &a.barSpacePickerOpen})
			} else {
				chrome.Menu(c, picker, buildPicker)
			}
		}
		add := iconButton(c, "add-space", iconPlus, i18n.T("新建空间"), i18n.T("新建空间；也可把文件夹拖到这里"), false).Shrink(0)
		// A folder dragged from the file manager onto + becomes a space of
		// its own; the button lights up instead of the import overlay,
		// which would cover it.
		if add.FileDragOver() {
			add.Background(t.Accent.Alpha(0.16)).TextColor(t.Accent)
		}
		if dirs := add.DroppedFiles(); len(dirs) > 0 {
			a.spacesFromFolders(dirs)
		} else if add.Clicked() {
			a.newSpaceForm()
		}
	})
	return foot
}

// spaceRailBar is the vertical twin of spaceBar for the collapsed icon rail,
// allowing direct space switching and space creation without unfolding the sidebar.
func (a *App) spaceRailBar(c *ui.Context) {
	t := c.Theme()
	active := a.state.ActiveSpace()
	draft := a.spaceForm.open && a.spaceForm.id == ""
	pill := ui.Column(c.Key("rail-spaces")).Width(36).Padding(4, 0).Gap(4).AlignItems(ui.Center).
		Radius(12).Background(t.Surface).Border(1, t.Border).Shrink(1).MinHeight(0)
	pill.Children(func() {
		list := ui.Scroll(c.Key("rail-space-list")).Width(32).Shrink(1).MinHeight(0).Scrollbars(false)
		list.Children(func() {
			ui.Column(c.Key("rail-space-col")).Gap(4).AlignItems(ui.Center).Children(func() {
				for i, s := range a.state.Spaces {
					tip := s.Name
					if i < 9 {
						tip = fmt.Sprintf("%s (%s)", s.Name, combo(ui.Cmd, spaceKeys[i]).Label())
					}
					b := ui.Box(c.Key("rail-space-"+s.ID)).Size(30, 30).Shrink(0).Radius(8).Center().Cursor(ui.CursorPointer).
						Focusable().Role(ui.RoleButton).Label(i18n.T("切换到 ") + s.Name).Tooltip(tip)
					on := active != nil && s.ID == active.ID && !draft
					b.Checked(on)
					if b.Hovered() && !on {
						b.Background(hoverFill(t))
					}
					if on {
						b.Background(t.Accent.Alpha(0.12))
					}
					b.Children(func() { a.spaceBarGlyph(c, s.Icon, s.Symbol, s.Image, s.Name, on, b.Hovered()) })
					chrome.ContextMenu(c, b, func(m *ui.Menu) {
						a.sidebarMenuOpen = true
						a.spaceEditMenu(m, s)
						m.Separator()
						if s.IsExternal() {
							if m.Item(a.externalCleanMenuLabel(s)).Disabled(len(s.ExternalFiles) == 0).Chosen() {
								a.cleanMissingExternal(s)
							}
						} else if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
							revealDir(s.Root)
						}
						m.Separator()
						if m.Item(i18n.T("从 FreeFolio 移除")).Disabled(s.IsExternal() || len(a.state.Spaces) < 2).Chosen() {
							a.removeSpace(s.ID)
						}
					})
					if a.spaceIconClicked(c, b, s.ID, true) && !on {
						a.switchSpace(s.ID)
					}
				}
				if f := &a.spaceForm; draft {
					d := ui.Box(c.Key("rail-space-draft")).Size(30, 30).Shrink(0).Center().Label(i18n.T("新空间"))
					d.Children(func() { a.spaceBarGlyph(c, f.icon, f.symbol, f.image, f.name, true, false) })
				}
			})
		})
		add := iconButton(c, "rail-add-space", iconPlus, i18n.T("新建空间"), i18n.T("新建空间；也可把文件夹拖到这里"), false).Size(30, 30).Shrink(0)
		if add.FileDragOver() {
			add.Background(t.Accent.Alpha(0.16)).TextColor(t.Accent)
		}
		if dirs := add.DroppedFiles(); len(dirs) > 0 {
			a.spacesFromFolders(dirs)
		} else if add.Clicked() {
			a.newSpaceForm()
		}
	})
}

// Selection changes the color and background, never the icon's size.
func (a *App) spaceBarGlyph(c *ui.Context, emoji, symbol, image, name string, on, hovered bool) {
	t := c.Theme()
	color := t.Text
	if on {
		color = t.Accent
	}
	g := a.spaceGlyph(c, emoji, symbol, image, name, 16, color)
	switch {
	case on:
	case hovered:
		g.Opacity(0.90)
	default:
		g.Opacity(0.58)
	}
}

// newDocRow starts a page in the selected folder from the dashed slot
// beside search. A wide sidebar shows two buttons in it, a document and a
// whiteboard, each icon carrying a plus; a narrow one has room for a single
// "+" whose menu offers both. Spaces of outside files only open files.
func (a *App) newDocRow(c *ui.Context, sp *space.Space, sideW float32, showNames bool) {
	t := c.Theme()
	if !a.newDocPulse.IsZero() {
		const pulseDur = 260 * time.Millisecond
		if rem := pulseDur - c.Now().Sub(a.newDocPulse); rem > 0 {
			c.After(rem)
		} else {
			a.newDocPulse = time.Time{}
		}
	}
	newDoc := func() {
		a.newDocPulse = c.Now()
		a.newDoc(a.creationDir())
	}
	// Match the exact 28-DIP height of the search field beside it.
	slot := func(row ui.Element) float32 {
		lit := row.AnimateTo("lit", b2f(row.Hovered()), ui.MotionFeedback)
		fill, border := dashedSlotColors(t, lit)
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			if fill.A > 0 {
				p.Fill(r, fill, controlRadius)
			}
			p.StrokeDashed(r, border, controlRadius, 1)
		})
		return 0.75 + 0.20*lit
	}
	if sp.IsExternal() {
		label := i18n.T("打开文件")
		row := ui.Row(c.Key("new-doc-row")).Height(28).Shrink(0).PaddingX(10).Gap(6).Radius(controlRadius).Center().
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label).Tooltip(i18n.T("只添加选中的文件，保留原位置"))
		alpha := slot(row)
		row.Children(func() {
			ui.Icon(c, iconPlus).FontSize(14).TextColor(t.Text.Alpha(alpha))
			if showNames {
				ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.Text.Alpha(alpha)).NoWrap()
			}
		})
		if row.Clicked() {
			a.chooseExternalFiles()
		}
		return
	}
	if sideW < 300 {
		label := i18n.T("新建")
		row := ui.Row(c.Key("new-menu")).Size(28, 28).Shrink(0).Radius(controlRadius).Center().
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).Label(label).Tooltip(i18n.T("新建文档或白板"))
		alpha := slot(row)
		row.Children(func() { ui.Icon(c, iconPlus).FontSize(14).TextColor(t.Text.Alpha(alpha)) })
		chrome.Menu(c, row, func(m *ui.Menu) {
			if m.Item(i18n.T("新建文档")).Shortcut(ui.Cmd, ui.KeyN).Chosen() {
				newDoc()
			}
			if m.Item(i18n.T("新建白板")).Shortcut(ui.Cmd|ui.Alt, ui.KeyB).Chosen() {
				a.newWhiteboard(a.creationDir())
			}
		})
		return
	}
	row := ui.Row(c.Key("new-row")).Height(28).Shrink(0).Radius(controlRadius).AlignItems(ui.Center)
	alpha := slot(row)
	part := func(key string, icon *ui.SVG, label, tip, short string) ui.Element {
		b := ui.Row(c.Key(key)).Height(28).MinWidth(28).PaddingX(10).Gap(6).Radius(controlRadius).Center().
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label).Tooltip(tip)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.06))
		}
		b.Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(t.Text.Alpha(alpha))
			if showNames {
				ui.Text(c, short).FontSize(13).FontWeight(500).TextColor(t.Text.Alpha(alpha)).NoWrap()
			}
		})
		return b
	}
	row.Children(func() {
		if part("new-doc-row", iconFilePlus, i18n.T("新建文档"), a.withKey(i18n.T("新建文档"), "new-doc"), i18n.T("文档")).Clicked() {
			newDoc()
		}
		ui.Box(c).Width(8).Shrink(0)
		if part("new-board-row", iconBoardPlus, i18n.T("新建白板"), a.withKey(i18n.T("新建白板"), "new-board"), i18n.T("白板")).Clicked() {
			a.newWhiteboard(a.creationDir())
		}
	})
}

// sortNames name the ways a folder sorts, as its menu offers them.
var sortNames = map[string]string{"": "手动排序", "name": "按名称", "modified": "按修改时间（新→旧）"}

// sortMenu adds 排序方式 ▸ to the list's menu: the space's one sort.
func (a *App) sortMenu(m *ui.Menu, sp *space.Space) {
	m.Submenu(i18n.T("排序方式"), func(sub *ui.Menu) { a.sortItems(sub, sp) })
}

// sortItems are the ways the space sorts, the current checked.
func (a *App) sortItems(m *ui.Menu, sp *space.Space) {
	for _, mode := range space.Sorts {
		if m.Item(i18n.T(sortNames[mode])).Checked(sp.SortBy == mode).Chosen() {
			a.setSort(sp, mode)
		}
	}
}

// sortButton opens the space's sorts from beside New Document.
func (a *App) sortButton(c *ui.Context, sp *space.Space) {
	label := i18n.T("排序方式")
	chrome.Menu(c, iconButton(c, "sort-root", iconSort, label, label, false).Shrink(0).Role(ui.RoleMenuButton), func(m *ui.Menu) { a.sortItems(m, sp) })
}

// setSort sorts every folder of sp so and keeps it.
func (a *App) setSort(sp *space.Space, mode string) {
	sp.SetSort(mode)
	a.saveState()
	if sp == a.state.ActiveSpace() {
		a.navigation.sort = ""
	}
	delete(a.pageTrees, sp.ID)
	a.refreshTree()
}

// topFolderPin is the pin at the end of a folder row: faint while hovered,
// it fixes the folder at the top of its folder's list; full once fixed, it
// lets the folder go back. The space's pinned section (置顶) is another
// thing, reached from the row's menu. It reports a click.
func (a *App) topFolderPin(c *ui.Context, sp *space.Space, rel string, hovered, live bool) bool {
	t := c.Theme()
	on := sp.IsTopFolder(rel)
	tip := i18n.T("固定到列表顶部")
	if on {
		tip = i18n.T("取消固定到列表顶部")
	}
	b := ui.Box(c.Key("top-pin")).Size(20, 20).Radius(8).Shrink(0).Center().Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleButton).Label(tip).Tooltip(tip).Checked(on).IgnoreInput(!live)
	ink := t.TextMuted.Alpha(0.35)
	switch {
	case on:
		ink = t.Text
	case b.Hovered():
		ink = t.TextMuted
	}
	if b.Hovered() && hovered {
		b.Background(hoverFill(t))
	}
	b.Children(func() { ui.Icon(c, iconPin).FontSize(13).TextColor(ink) })
	if !live || !b.Clicked() {
		return false
	}
	sp.SetTopFolder(rel, !on)
	a.saveState()
	if sp == a.state.ActiveSpace() && a.treeFor == sp.ID {
		arrangeNodes(sp, "", a.tree)
		a.collectDocs()
		a.treeVersion++
	}
	delete(a.pageTrees, sp.ID)
	return true
}

func sidebarActionWidths(c *ui.Context, sideW float32, external, newDocHere bool) (search, creation float32, showNames bool) {
	avail := sideW - 24
	if !newDocHere {
		return max(32, avail), 0, false
	}
	// Three history buttons, sort and the gaps around search and creation.
	avail -= 4*iconButtonSize + 3*4
	labelWidth := func(text string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: text, Font: c.Theme().Font, Size: 13, Weight: 500})
		return w
	}
	if external {
		creation = 34
		if sideW >= 400 {
			creation += 6 + labelWidth(i18n.T("打开文件"))
			return avail - creation, creation, true
		}
		return max(32, avail-creation), creation, false
	}
	if sideW < 248 {
		return sideW - 16 - 4*iconButtonSize - 2*28, 28, false
	}
	avail -= 28 + 4 // sticky note
	if sideW < 300 {
		return avail - 28, 28, false
	}
	creation = 2*34 + 8 // document and whiteboard
	if sideW >= 400 {
		names := 2*6 + labelWidth(i18n.T("文档")) + labelWidth(i18n.T("白板"))
		if avail-creation-names >= 40 {
			creation += names
			return avail - creation, creation, true
		}
	}
	return avail - creation, creation, false
}

// searchButton opens the command bar, as a field: its label and shortcut
// shown as its width allows.
func (a *App) searchButton(c *ui.Context, width float32) ui.Element {
	t := c.Theme()
	label := i18n.T("搜索或打开文档")
	search := chrome.Button(c.Key("search"), "").Label(label).Tooltip(a.withKey(label, "palette")).Justify(ui.Start).Height(28).PaddingX(12).MinWidth(32).Background(field(t))
	if width < 40 {
		search.MinWidth(28).PaddingX(7)
	}
	search.Children(func() {
		ui.Icon(c, iconSearch).FontSize(14).TextColor(t.TextMuted)
		if width >= 88 {
			text := label
			if width < 150 {
				text = i18n.T("搜索")
			}
			ui.Text(c, text).FontSize(13).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
		}
		ui.Spacer(c)
		if width >= 190 {
			ui.Text(c, a.bookmarks.firstKey("palette")).FontSize(11).TextColor(t.TextMuted).NoWrap()
		}
	})
	if search.Clicked() {
		a.openPalette()
	}
	return search
}
