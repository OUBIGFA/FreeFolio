package app

import (
	"math"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	barHoverLeaveDelay = 220 * time.Millisecond
	barPanelMinHeight  = 240
)

// sidebarHorizontal reports whether the sidebar lies across the window,
// under the title bar or at its foot (prefs.SidebarEdge), as a bar whose
// lists drop down from it.
func (a *App) sidebarHorizontal() bool { return a.prefs.SidebarEdge != "" }

// sidebarBar is the sidebar laid across the full window, built where it goes:
// under the title bar with foot unset, at the window foot with foot set.
// The horizontal space bar centers on the full window (clamping cleanly when
// room runs tight), with folding, history and quick lists (tags, favorites,
// common entries) directly to its left; at the trailing end sit the sidebar +
// note list dropdown (left of search), search, new document, sorting and foot
// buttons. The space bar widens with the number of spaces up to all remaining
// bar width and only shows an overflow menu when spaces do not fit.
// A narrow window drops the least used controls first.
func (a *App) sidebarBar(c *ui.Context, foot bool) {
	bottom := a.prefs.SidebarEdge == "bottom"
	if !a.sidebarHorizontal() || foot != bottom {
		return
	}
	if a.folded() || a.trashView.open || a.focus {
		a.closeBarMenu("")
		return
	}
	if a.barMenu != "" && a.doc != a.barDoc {
		// Opening a document from a list closes it.
		a.closeBarMenu(a.barMenu)
	}
	if a.palette.open || a.settingsOpen {
		a.closeBarMenu("")
	}
	sp := a.state.ActiveSpace()
	drafting := a.spaceForm.open && a.spaceForm.id == ""
	if drafting {
		a.closeBarMenu("")
	}
	bar := ui.Row(c.Key("sidebar-bar")).Height(44).Gap(4).AlignItems(ui.Center).Shrink(0).
		Role(ui.RoleToolbar).Label(i18n.T("侧边栏工具栏"))
	if bottom {
		bar.Margin(8, 8, 8, 8)
	} else {
		bar.Margin(0, 8, 8, 8)
	}
	width := bar.Bounds().W
	if width <= 0 {
		winW, _ := c.Size()
		width = max(0, winW-16)
	}
	roomy := width == 0 || width >= 960
	searchW := float32(200)
	switch {
	case width > 0 && width < 720:
		searchW = 36
	case width > 0 && width < 880:
		searchW = 112
	case width > 0 && width < 1120:
		searchW = 152
	}
	hasSideDrop := sp != nil && !drafting
	leftW := a.barLeftW
	if leftW <= 0 {
		leftW = 30
		if hasSideDrop {
			leftW += 4 + 90
			if roomy || width >= 780 {
				leftW += 4 + 54
			}
			if len(a.state.Favorites) > 0 && (roomy || width >= 900) {
				leftW += 4 + 54
			}
			if roomy || width >= 960 {
				leftW += 4 + 86
			}
		}
	}
	rightW := a.barRightW
	if rightW <= 0 {
		rightW = searchW + 100
		if hasSideDrop {
			rightW += 70
		}
		if hasSideDrop && (width == 0 || width >= 660) {
			rightW += 70
		}
	}
	const barOverhead = float32(20)
	spaceMaxW := float32(0)
	if width > 0 {
		spaceMaxW = max(84, width-leftW-rightW-barOverhead)
	}
	spaceCount := len(a.state.Spaces)
	if drafting {
		spaceCount++
	}
	// Matches spaceBarView(inBar=true): padL(5)+padR(5)+border(2)+gap(6)+add(30)=48.
	const barSpaceBaseW = float32(48)
	spacesW := max(30, float32(spaceCount)*30+float32(max(0, spaceCount-1))*6) + barSpaceBaseW
	if spaceMaxW > 0 && spacesW > spaceMaxW {
		spacesW = spaceMaxW
	}
	leadW := float32(0)
	if width > 0 {
		leadIdeal := width/2 - spacesW/2 - leftW - 4
		leadMax := width - (16 + rightW) - leftW - 4 - spacesW
		leadW = max(0, min(leadMax, leadIdeal))
	}

	hoveredDrop := ""
	var leftGroup, spaces, rightGroup ui.Element
	bar.Children(func() {
		leftGroup = ui.Row(c.Key("bar-left-group")).Gap(4).AlignItems(ui.Center).Shrink(0)
		if leadW > 0 {
			leftGroup.Margin(0, 0, 0, leadW)
		}
		leftGroup.Children(func() {
			label := i18n.T("收起侧边栏")
			if iconButton(c, "toggle-sidebar", a.sidebarIcon(false), label, a.withKey(label, "sidebar"), false).Shrink(0).Clicked() {
				a.toggleSidebar()
			}
			if hasSideDrop {
				ui.Row(c.Key("history-bar")).Gap(0).Shrink(0).Children(func() { a.historyButtons(c) })
				if roomy || width >= 780 {
					a.barDrop(c, "tags", i18n.T("标签"), bottom, &hoveredDrop)
				}
				if len(a.state.Favorites) > 0 && (roomy || width >= 900) {
					a.barDrop(c, "favorites", i18n.T("收藏"), bottom, &hoveredDrop)
				}
				if roomy || width >= 960 {
					a.navigation.workflowsMenu(c).Shrink(0)
				}
			}
		})
		spaces = a.barSpaceBar(c, spaceMaxW, bottom)
		ui.Spacer(c).MinWidth(8)
		rightGroup = ui.Row(c.Key("bar-right-group")).Gap(4).AlignItems(ui.Center).Shrink(0)
		rightGroup.Children(func() {
			if hasSideDrop {
				a.barDrop(c, "sidebar", i18n.T("侧边栏"), bottom, &hoveredDrop)
			}
			a.searchButton(c).Width(searchW).Shrink(0)
			if hasSideDrop && (width == 0 || width >= 660) {
				a.newDocRow(c)
				a.sortButton(c, sp)
			}
			a.cloud.sidebarCloudActions(c)
			if iconButton(c, "open-file", iconFolderOpen, i18n.T("打开文件"), i18n.T("打开文件")+" ("+combo(ui.Cmd, ui.KeyO).Label()+")", false).Size(28, 28).Shrink(0).Clicked() {
				a.chooseExternalFiles()
			}
			if a.trashView.footButton(c).Size(28, 28).Shrink(0).Clicked() {
				a.trashView.toggle()
			}
			if iconButton(c, "settings", settingsIcons["settings"], i18n.T("设置"), a.withKey(i18n.T("设置"), "settings"), false).Size(28, 28).Shrink(0).Clicked() {
				a.openSettings(tabGeneral)
			}
		})
	})
	trackWidth := func(el ui.Element, dst *float32) {
		el.Draw(func(_ *ui.Painter, now ui.Rect) {
			if now.W > 0 && math.Abs(float64(now.W-*dst)) > 0.5 {
				*dst = now.W
				c.AnimationFrame()
			}
		})
	}
	trackWidth(leftGroup, &a.barLeftW)
	trackWidth(rightGroup, &a.barRightW)
	beforeBarW := bar.Bounds().W
	bar.Draw(func(_ *ui.Painter, now ui.Rect) {
		if now.W > 0 && math.Abs(float64(now.W-beforeBarW)) > 0.5 {
			c.AnimationFrame()
		}
	})
	switch {
	case drafting:
		// A new space takes its name and folder in a panel over the spaces.
		a.barPanel(c, "space-draft", i18n.T("新建空间"), spaces, a.sidebarW(), 0, bottom, false, "", func() {
			ui.Column(c.Key("space-form-pad")).Grow(1).MinHeight(0).Padding(16, 20).Children(func() { a.spaceDraft(c, &a.spaceForm) })
		})
	case a.barMenu != "" && sp != nil:
		a.barList(c, bottom, hoveredDrop)
	}
}

func (a *App) openBarMenu(id string, anchor ui.Element, pinned bool) {
	a.barMenu = id
	a.barMenuPinned = pinned
	a.barDoc = a.doc
	a.barAnchor = anchor
	a.barLeave = time.Time{}
	switch id {
	case "sidebar":
		a.navigation.tagsMode = false
		if a.navigation.roomForThree {
			a.navigation.listMode = false
		}
	case "tags":
		a.navigation.listMode, a.navigation.tagsMode = true, true
	}
}

func (a *App) closeBarMenu(suppressHover string) {
	a.barMenu = ""
	a.barMenuPinned = false
	a.barLeave = time.Time{}
	a.barResizing = false
	a.barSpacePickerOpen = false
	if suppressHover != "" {
		a.barSuppressHover = suppressHover
	}
}

// barDrop is one of the bar's dropdown triggers: hovering automatically
// expands its panel, and clicking pins or closes it.
func (a *App) barDrop(c *ui.Context, id, label string, up bool, hoveredDrop *string) ui.Element {
	b := dropButton(c, "bar-"+id, label, a.barMenu == id, up).Shrink(0)
	if b.Hovered() {
		*hoveredDrop = id
		if a.barSuppressHover != id && !a.palette.open && !a.settingsOpen && !a.spaceForm.open {
			if a.barMenu != id {
				a.openBarMenu(id, b, false)
			} else {
				a.barAnchor = b
				a.barLeave = time.Time{}
			}
		}
	} else if a.barSuppressHover == id {
		a.barSuppressHover = ""
	}
	if a.barMenu == id {
		a.barAnchor = b
	}
	if !b.Clicked() {
		return b
	}
	if a.barMenu == id && a.barMenuPinned {
		a.closeBarMenu(id)
		return b
	}
	a.openBarMenu(id, b, true)
	return b
}

// barList drops the open list from its button: the full sidebar with its
// expandable note list, the tags list, or favorites.
func (a *App) barList(c *ui.Context, up bool, hoveredDrop string) {
	if a.barAnchor == (ui.Element{}) {
		return
	}
	winW, _ := c.Size()
	labels := map[string]string{"sidebar": i18n.T("侧边栏"), "tags": i18n.T("标签"), "favorites": i18n.T("收藏")}
	maxPanelW := max(sidebarMin, winW-24)
	switch a.barMenu {
	case "sidebar":
		sw := min(a.sidebarW(), maxPanelW)
		listW := float32(0)
		if a.navigation.three && maxPanelW >= sidebarMin+noteListMinWidth {
			sw = min(sw, max(sidebarMin, maxPanelW-noteListMinWidth))
			listW = min(a.navigation.width, max(noteListMinWidth, maxPanelW-sw))
		}
		panelW := sw
		if listW > 0 {
			panelW += 1 + listW
		}
		a.barPanel(c, "bar-list", labels[a.barMenu], a.barAnchor, panelW, -1, up, true, hoveredDrop, func() {
			ui.Row(c.Key("bar-sidebar-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("bar-side")).Width(sw).Shrink(0).MinHeight(0).Padding(10, 0, 12, 0).Gap(8).Children(func() {
					a.barSidebarBody(c, sw)
					a.sidebarResizer(c, sw)
				})
				if listW > 0 {
					t := c.Theme()
					ui.Box(c.Key("bar-note-sep")).Width(1).Shrink(0).Background(t.Border.Alpha(0.6))
					ui.Column(c.Key("note-list-column")).Width(listW).Shrink(0).MinHeight(0).Children(func() {
						a.navigation.view(c)
						a.navigation.resizer(c)
					})
				}
			})
		})
	case "tags":
		w := min(max(a.navigation.width, noteListWidth), maxPanelW)
		a.barPanel(c, "bar-list", labels[a.barMenu], a.barAnchor, w, -1, up, true, hoveredDrop, func() {
			a.navigation.view(c)
		})
	case "favorites":
		w := min(a.sidebarW(), maxPanelW)
		h := max(120, float32(len(a.state.Favorites))*36+32)
		a.barPanel(c, "bar-list", labels[a.barMenu], a.barAnchor, w, h, up, false, hoveredDrop, func() {
			ui.Column(c.Key("bar-favorites")).Padding(12, 0).Gap(8).Children(func() { a.favorites(c) })
		})
	}
}

// barSidebarBody renders the sidebar contents inside the horizontal bar's
// dropdown panel, reusing favorites, navigation tools (including expanding
// the note list), the space file pager, and the bottom space bar.
func (a *App) barSidebarBody(c *ui.Context, sideW float32) {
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
	ui.Column(c.Key("bar-space-switcher")).PaddingX(20).Shrink(0).Children(func() { a.barDropdownSpaceBar(c, sideW) })
}

// barPanel is a panel dropped from anchor, below it or above it with up
// set, of width w and height h (0 fits content, <0 auto-sizes to available
// window height or the user's dragged height). Closed by Escape, a press
// outside, or pointer leave when opened by hover.
func (a *App) barPanel(c *ui.Context, key, label string, anchor ui.Element, w, h float32, up, resizableH bool, hoveredDrop string, content func()) {
	t := c.Theme()
	_, winH := c.Size()
	ab := anchor.Bounds()
	availH := max(barPanelMinHeight, winH-120)
	if up && ab.Y > 0 {
		availH = max(barPanelMinHeight, ab.Y-18)
	} else if !up && ab.H > 0 {
		availH = max(barPanelMinHeight, winH-(ab.Y+ab.H)-18)
	}
	panelH := h
	if h < 0 {
		if a.prefs.SidebarBarHeight > 0 {
			panelH = min(availH, max(barPanelMinHeight, a.prefs.SidebarBarHeight))
		} else {
			panelH = min(availH, max(360, availH*0.80))
		}
	} else if h > 0 {
		panelH = min(h, availH)
	}
	ui.Overlay(c.Key(key+"-overlay"), func() {
		at, self := ui.AnchorBottomLeft, ui.AnchorTopLeft
		if up {
			at, self = ui.AnchorTopLeft, ui.AnchorBottomLeft
		}
		panel := ui.Column(c.Key(key)).AttachTo(anchor, at, self).Margin(6, 0, 6, 0).Width(w).
			Radius(12).Background(a.look.opaqueTop()).Border(1, t.Border.Alpha(0.5)).
			Shadow(0, 8, 24, 0, floatShadow(t)).Clip().Role(ui.RoleDialog).Label(label)
		if panelH > 0 {
			panel.Height(panelH)
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside() {
			if key == "space-draft" {
				a.cancelSpaceForm()
			}
			panel.Hidden(true)
			a.closeBarMenu("")
			return
		}
		panel.Children(func() {
			prevHidden := a.prefs.NoteListHidden
			content()
			if key == "bar-list" && a.prefs.NoteListHidden != prevHidden {
				a.barMenuPinned = true
				a.barLeave = time.Time{}
			}
			if resizableH {
				grip := ui.Box(c.Key("bar-height-resizer")).Absolute().Left(12).Right(12).Height(8).
					Cursor(ui.CursorResizeNS).Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整下拉面板高度"))
				if up {
					grip.Top(0)
				} else {
					grip.Bottom(0)
				}
				_, dy, held := grip.Dragged()
				if held {
					if !a.barResizing {
						a.barResizing = true
						a.barDragH = panelH
					}
					if up {
						a.barDragH -= dy
					} else {
						a.barDragH += dy
					}
					clamped := min(availH, max(barPanelMinHeight, a.barDragH))
					a.prefs.SidebarBarHeight = clamped
					panel.Height(clamped)
				} else if a.barResizing {
					a.barResizing = false
					a.savePrefs()
				}
				if grip.DoubleClicked() {
					a.prefs.SidebarBarHeight = 0
					a.savePrefs()
				}
			}
		})
		if key != "space-draft" && !a.barMenuPinned {
			keep := hoveredDrop == a.barMenu || panel.Hovered() || a.sidebarResizing || a.navigation.dragging || a.barResizing || a.renaming != "" || a.carrying != nil || a.listDragging || a.barSpacePickerOpen || a.spaceForm.open
			if !keep {
				if px, py, inside := c.Root().PointerPosition(); inside {
					pb := panel.Bounds()
					if pb.W > 0 && px >= pb.X && px <= pb.X+pb.W && py >= pb.Y && py <= pb.Y+pb.H {
						keep = true
					} else if ab.W > 0 && pb.W > 0 && px >= ab.X-4 && px <= ab.X+ab.W+4 && py >= min(ab.Y, pb.Y) && py <= max(ab.Y+ab.H, pb.Y+pb.H) {
						keep = true
					}
				}
			}
			if keep {
				a.barLeave = time.Time{}
			} else {
				if a.barLeave.IsZero() {
					a.barLeave = c.Now().Add(barHoverLeaveDelay)
				}
				if wait := a.barLeave.Sub(c.Now()); wait > 0 {
					c.After(wait)
				} else {
					a.closeBarMenu("")
				}
			}
		}
	})
}
