package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
)

const (
	barHoverLeaveDelay    = 220 * time.Millisecond
	barPanelMinHeight     = 240
	barFilePadH           = float32(8)
	barFileIconSize       = float32(13)
	barFileIconGap        = float32(5)
	barFileItemExtra      = barFilePadH*2 + barFileIconSize + barFileIconGap + 1
	barFileItemGap        = float32(4)
	barFileMinItemW       = float32(76)
	barFileContainerExtra = float32(12) // padL(5) + padR(5) + border(2)
)

type barFileItem struct {
	space    *space.Space
	rel      string
	title    string
	favorite bool
	active   bool
}

type barFileLayout struct {
	widths    []float32
	truncated []bool
	overflow  bool
	boxW      float32
}

// sidebarHorizontal reports whether the sidebar lies across the window,
// under the title bar or at its foot (prefs.SidebarEdge), as a bar whose
// lists drop down from it.
func (a *App) sidebarHorizontal() bool { return a.prefs.SidebarEdge != "" }

// sidebarBar is the sidebar laid across the full window, built where it goes:
// under the title bar with foot unset, at the window foot with foot set.
// At the far left sits an adaptive file area for favorite files and the active
// space's pinned files; the horizontal space bar centers on the full window
// (clamping cleanly when room runs tight), with folding, history, tags and
// common entries directly to its left; at the trailing end sit the sidebar +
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
	barFiles := a.barFileItems(sp, drafting)
	// Leave space for the centre strip and pinned files before adding labels.
	compactRecent := width < 960 || width < 1500 && (len(barFiles) > 1 || len(a.state.Spaces) > 8)
	searchW := float32(200)
	switch {
	case compactRecent && width >= 1120:
		searchW = 156
	case width > 0 && width < 800:
		searchW = 36
	case width > 0 && width < 880:
		searchW = 112
	case width > 0 && width < 1120:
		searchW = 152
	}
	hasSideDrop := sp != nil && !drafting
	groupGap := float32(4)
	if width < 800 {
		groupGap = 0
	}
	leftW := a.barLeftW
	if leftW <= 0 {
		leftW = 30 + groupGap + 30
		if hasSideDrop {
			leftW += groupGap + 90
			leftW += groupGap + 54 + groupGap + 30
			if !compactRecent {
				leftW += 56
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
	var fileNatW []float32
	var fileFullBoxW, filePickerW, fileCompactPickerW, fileMinSlot float32
	if len(barFiles) > 0 {
		fileNatW = make([]float32, len(barFiles))
		var sumW float32
		for i, item := range barFiles {
			tw, _ := c.MeasureText(0, ui.Span{Text: item.title, Size: 12.5, Weight: 500})
			fileNatW[i] = float32(math.Ceil(float64(tw))) + barFileItemExtra
			sumW += fileNatW[i]
		}
		fileFullBoxW = barFileContainerExtra + sumW + float32(len(barFiles)-1)*barFileItemGap
		countLabel := fmt.Sprint(len(barFiles))
		cw, _ := c.MeasureText(0, ui.Span{Text: countLabel, Size: 11, Weight: 600})
		countW := float32(math.Ceil(float64(cw)))
		filePickerW = 12 + countW + 4 + 13 + 2
		fileCompactPickerW = 12 + 13 + 4 + countW + 4 + 13 + 2
		fileMinSlot = min(fileFullBoxW, barFileContainerExtra+fileCompactPickerW) + 8
	}
	spaceMaxW := float32(0)
	if width > 0 {
		spaceMaxW = max(84, width-fileMinSlot-leftW-rightW-barOverhead)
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
	leftSlot := float32(0)
	fileMaxW := float32(0)
	if width > 0 {
		leadIdeal := width/2 - spacesW/2 - leftW - 4
		leadMax := width - (16 + rightW) - leftW - 4 - spacesW
		if len(barFiles) > 0 {
			leftSlot = max(0, min(leadMax, max(leadIdeal, fileMinSlot)))
			fileMaxW = max(0, leftSlot-8)
		} else {
			leftSlot = max(0, min(leadMax, leadIdeal))
		}
	}

	hoveredDrop := ""
	var leftGroup, spaces, rightGroup ui.Element
	bar.Children(func() {
		fileActualW := float32(0)
		hasFileArea := len(barFiles) > 0 && fileMaxW >= 40
		if hasFileArea {
			fileActualW = a.barFileArea(c, sp, barFiles, fileNatW, filePickerW, fileCompactPickerW, fileMaxW, bottom)
		}
		leftGroup = ui.Row(c.Key("bar-left-group")).Gap(groupGap).AlignItems(ui.Center).Shrink(0)
		if hasFileArea {
			// bar.Gap(4) already separates fileArea and leftGroup.
			if gap := max(4, leftSlot-fileActualW-4); gap > 0 {
				leftGroup.Margin(0, 0, 0, gap)
			}
		} else if leftSlot > 0 {
			leftGroup.Margin(0, 0, 0, leftSlot)
		}
		leftGroup.Children(func() {
			label := i18n.T("收起侧边栏")
			if iconButton(c, "toggle-sidebar", a.sidebarIcon(false), label, a.withKey(label, "sidebar"), false).Shrink(0).Clicked() {
				a.toggleSidebar()
			}
			a.sidebarPositionButton(c)
			if hasSideDrop {
				ui.Row(c.Key("history-bar")).Gap(0).Shrink(0).Children(func() { a.historyButtons(c) })
				a.barDrop(c, "tags", i18n.T("标签"), bottom, &hoveredDrop)
				label := i18n.T("最近打开")
				if compactRecent {
					b := iconButton(c, "bar-recent", iconHistory, label, label, a.barMenu == "recent").Role(ui.RoleMenuButton).Shrink(0)
					a.trackBarDrop(b, "recent", &hoveredDrop)
				} else {
					a.barDrop(c, "recent", label, bottom, &hoveredDrop)
				}
				if roomy || width >= 960 {
					a.navigation.workflowsMenu(c).Shrink(0)
				}
			}
		})
		spaces = a.barSpaceBar(c, spaceMaxW, bottom)
		ui.Spacer(c).MinWidth(8)
		rightGroup = ui.Row(c.Key("bar-right-group")).Gap(groupGap).AlignItems(ui.Center).Shrink(0)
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
	case drafting && !a.floatingSidebarVisible():
		// A new space takes its name and folder in a panel over the spaces.
		a.barPanel(c, "space-draft", i18n.T("新建空间"), spaces, a.sidebarW(), 0, bottom, false, "", func(ui.Rect) {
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
	pinnedFloat := id == "sidebar" && a.sidebarPinned()
	b := dropButton(c, "bar-"+id, label, a.barMenu == id || pinnedFloat, up).Shrink(0)
	return a.trackBarDrop(b, id, hoveredDrop)
}

func (a *App) trackBarDrop(b ui.Element, id string, hoveredDrop *string) ui.Element {
	if id == "sidebar" && a.sidebarPinned() {
		if a.barMenu == "sidebar" {
			a.closeBarMenu("")
		}
		if b.Clicked() {
			a.togglePeekPin()
			a.barSuppressHover = id
		}
		return b
	}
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
// expandable note list, or the tags list.
func (a *App) barList(c *ui.Context, up bool, hoveredDrop string) {
	if a.barAnchor == (ui.Element{}) {
		return
	}
	winW, _ := c.Size()
	labels := map[string]string{"sidebar": i18n.T("侧边栏"), "tags": i18n.T("标签"), "recent": i18n.T("最近打开")}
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
		a.barPanel(c, "bar-list", labels[a.barMenu], a.barAnchor, panelW, -1, up, true, hoveredDrop, func(panelBounds ui.Rect) {
			pinnedNow := false
			ui.Row(c.Key("bar-sidebar-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("bar-side")).Width(sw).Shrink(0).MinHeight(0).Padding(8, 0, 12, 0).Gap(8).Children(func() {
					if a.barSidebarBody(c, sw, panelBounds) {
						pinnedNow = true
						return
					}
					a.sidebarResizer(c, sw)
				})
				if listW > 0 && !pinnedNow {
					t := c.Theme()
					ui.Box(c.Key("bar-note-sep")).Width(1).Shrink(0).Background(t.Border.Alpha(0.6))
					ui.Column(c.Key("note-list-column")).Width(listW).Shrink(0).MinHeight(0).Children(func() {
						a.navigation.view(c)
						a.navigation.resizer(c)
					})
				}
			})
		})
	case "recent":
		sp := a.state.ActiveSpace()
		if sp == nil {
			a.closeBarMenu("")
			return
		}
		recent := a.recentPlaces(len(a.state.Recent), sp.ID)
		h := float32(16 + 36*max(1, len(recent)))
		a.barPanel(c, "bar-recent-list", labels[a.barMenu], a.barAnchor, min(maxPanelW, 336), min(376, h), up, false, hoveredDrop, func(ui.Rect) {
			ui.Scroll(c.Key("recent-documents")).Grow(1).MinHeight(0).Padding(8, 8).PaddingEnd(scrollbarGutter).Gap(4).Children(func() {
				if len(recent) == 0 {
					ui.Text(c, i18n.T("暂无最近打开的文件")).FontSize(13).TextColor(c.Theme().TextMuted).Padding(8, 12)
				}
				for _, item := range recent {
					title := vault.Title(item.rel)
					row := ui.ButtonBase(c.Key(item.rel)).Height(32).PaddingX(12).Radius(8).Label(title).Tooltip(item.rel).Cursor(ui.CursorPointer)
					if row.Hovered() {
						row.Background(hoverFill(c.Theme()))
					}
					row.Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconFile).FontSize(14).TextColor(c.Theme().TextMuted)
							ui.Text(c, title).FontSize(13).SingleLine().MinWidth(0).Grow(1)
						})
					})
					if row.Clicked() {
						a.closeBarMenu("recent")
						a.openAnywhere(item.space, item.rel)
					}
				}
			})
		})
	case "tags":
		w := min(max(a.navigation.width, noteListWidth), maxPanelW)
		a.barPanel(c, "bar-list", labels[a.barMenu], a.barAnchor, w, -1, up, true, hoveredDrop, func(ui.Rect) {
			a.navigation.view(c)
		})
	}
}

// barSidebarBody renders the sidebar contents inside the horizontal bar's
// dropdown panel, reusing favorites, navigation tools (including expanding
// the note list), the space file pager, and the bottom space bar. It reports
// whether pinning promoted the panel to the floating sidebar this frame.
func (a *App) barSidebarBody(c *ui.Context, sideW float32, panelBounds ui.Rect) bool {
	pinnedNow := false
	ui.Row(c.Key("bar-side-header")).Height(30).Padding(0, 12, 0, 20).AlignItems(ui.Center).Gap(4).Children(func() {
		if len(a.state.Favorites) > 0 {
			ui.Text(c, i18n.T("收藏文档")).FontSize(12).FontWeight(500).TextColor(c.Theme().TextMuted)
		}
		ui.Spacer(c)
		label := i18n.T("固定悬浮侧边栏")
		if iconButton(c, "pin-sidebar", iconPin, label, label, false).Clicked() {
			a.pinFloatingSidebarFrom(panelBounds)
			a.closeBarMenu("sidebar")
			pinnedNow = true
		}
	})
	if pinnedNow {
		return true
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
	return false
}

// barPanel is a panel dropped from anchor, below it or above it with up
// set, of width w and height h (0 fits content, <0 auto-sizes to available
// window height or the user's dragged height). Closed by Escape, a press
// outside, or pointer leave when opened by hover.
func (a *App) barPanel(c *ui.Context, key, label string, anchor ui.Element, w, h float32, up, resizableH bool, hoveredDrop string, content func(ui.Rect)) {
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
			a.closeBarMenu(a.barMenu)
			return
		}
		panel.Children(func() {
			prevHidden := a.prefs.NoteListHidden
			content(panel.Bounds())
			if key == "bar-list" && a.barMenu == "" {
				panel.Hidden(true)
				return
			}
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

// barFileItems returns favorite files across spaces followed by pinned files
// of the active space (excluding pinned folders), using only in-memory state.
func (a *App) barFileItems(sp *space.Space, drafting bool) []barFileItem {
	var items []barFileItem
	seen := make(map[place]bool, len(a.state.Favorites))
	for _, f := range a.state.Favorites {
		fsp := a.state.Get(f.Space)
		if fsp == nil {
			continue
		}
		key := place{fsp.ID, f.Path}
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, barFileItem{
			space:    fsp,
			rel:      f.Path,
			title:    vault.Title(f.Path),
			favorite: true,
			active:   a.doc != nil && a.doc.space == fsp && a.doc.rel == f.Path,
		})
	}
	if sp == nil || drafting {
		return items
	}
	if len(a.tree) > 0 || !a.treeLoading {
		for _, n := range pinnedNodes(sp, a.tree) {
			if n.Dir {
				continue
			}
			key := place{sp.ID, n.Path}
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, barFileItem{
				space:  sp,
				rel:    n.Path,
				title:  n.Title(),
				active: a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path,
			})
		}
		return items
	}
	for _, rel := range sp.Pins {
		if !vault.IsDocument(rel) {
			continue
		}
		key := place{sp.ID, rel}
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, barFileItem{
			space:  sp,
			rel:    rel,
			title:  vault.Title(rel),
			active: a.doc != nil && a.doc.space == sp && a.doc.rel == rel,
		})
	}
	return items
}

// waterFillCap distributes avail width across items with natural widths natW:
// short items keep their full width while longer items share the remainder.
func waterFillCap(natW []float32, avail float32) float32 {
	if len(natW) == 0 || avail <= 0 {
		return 0
	}
	sorted := slices.Clone(natW)
	slices.Sort(sorted)
	rem := avail
	for i, w := range sorted {
		share := rem / float32(len(sorted)-i)
		if w > share {
			return share
		}
		rem -= w
	}
	return sorted[len(sorted)-1]
}

// planBarFileArea chooses how many items the far-left file area displays and
// at what widths: full titles when room suffices, ellipsis-truncated long
// titles when room tightens, and a dropdown menu when room tightens further.
func planBarFileArea(natW []float32, maxW, pickerW, compactPickerW float32) barFileLayout {
	n := len(natW)
	if n == 0 || maxW <= 0 {
		return barFileLayout{}
	}
	var sumNat float32
	for _, w := range natW {
		sumNat += w
	}
	fullBox := barFileContainerExtra + sumNat + float32(n-1)*barFileItemGap
	if fullBox <= maxW+0.5 {
		return barFileLayout{
			widths:    slices.Clone(natW),
			truncated: make([]bool, n),
			boxW:      fullBox,
		}
	}
	// Tier 2: keep all items visible by capping only long filenames.
	avail := maxW - barFileContainerExtra - float32(n-1)*barFileItemGap
	if avail > 0 {
		capW := waterFillCap(natW, avail)
		if capW >= barFileMinItemW {
			widths := make([]float32, n)
			truncated := make([]bool, n)
			var sum float32
			for i, w := range natW {
				if w > capW+0.5 {
					widths[i] = capW
					truncated[i] = true
				} else {
					widths[i] = w
				}
				sum += widths[i]
			}
			return barFileLayout{
				widths:    widths,
				truncated: truncated,
				boxW:      min(maxW, barFileContainerExtra+sum+float32(n-1)*barFileItemGap),
			}
		}
	}
	// Tier 3A: show as many readable items as fit beside the overflow menu.
	availWithPicker := maxW - barFileContainerExtra - pickerW - barFileItemGap
	k := 0
	minNeed := float32(0)
	for i := 0; i < n-1; i++ {
		itemMin := min(natW[i], barFileMinItemW)
		next := minNeed + itemMin
		if i > 0 {
			next += barFileItemGap
		}
		if next <= availWithPicker+0.5 {
			minNeed = next
			k = i + 1
		} else {
			break
		}
	}
	if k > 0 {
		availK := availWithPicker - float32(k-1)*barFileItemGap
		capW := waterFillCap(natW[:k], availK)
		widths := make([]float32, k)
		truncated := make([]bool, k)
		var sum float32
		for i := 0; i < k; i++ {
			if natW[i] > capW+0.5 {
				widths[i] = capW
				truncated[i] = true
			} else {
				widths[i] = natW[i]
			}
			sum += widths[i]
		}
		return barFileLayout{
			widths:    widths,
			truncated: truncated,
			overflow:  true,
			boxW:      min(maxW, barFileContainerExtra+sum+float32(k)*barFileItemGap+pickerW),
		}
	}
	// Tier 3B: very narrow window falls back to a compact dropdown trigger.
	return barFileLayout{
		overflow: true,
		boxW:     min(maxW, barFileContainerExtra+compactPickerW),
	}
}

// barFileArea renders the adaptive favorite + pinned files strip at the far
// left of the horizontal sidebar bar, matching barSpaceBar's pill styling.
func (a *App) barFileArea(c *ui.Context, activeSpace *space.Space, items []barFileItem, natW []float32, pickerW, compactPickerW, maxW float32, up bool) float32 {
	layout := planBarFileArea(natW, maxW, pickerW, compactPickerW)
	if layout.boxW <= 0 {
		return 0
	}
	t := c.Theme()
	box := ui.Row(c.Key("bar-files")).Height(38).Width(layout.boxW).Padding(3, 5, 3, 5).Gap(barFileItemGap).
		AlignItems(ui.Center).Shrink(0).Radius(panelRadius).Background(t.Surface).Border(1, t.Border).
		Role(ui.RoleGroup).Label(i18n.T("文件区域"))
	openItem := func(item barFileItem) {
		if item.favorite {
			a.openFavorite(space.Favorite{Space: item.space.ID, Path: item.rel})
		} else {
			a.open(item.rel)
		}
	}
	box.Children(func() {
		for i, w := range layout.widths {
			item := items[i]
			key := "bar-file:" + item.space.ID + "/" + item.rel
			btn := ui.ButtonBase(c.Key(key)).Height(30).Width(w).Padding(0, barFilePadH).Gap(barFileIconGap).
				Radius(8).Shrink(0).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).
				Focusable().Role(ui.RoleButton).Label(item.title).Selected(item.active)
			crossSpace := item.space != nil && item.space != activeSpace
			tip := item.title
			if crossSpace {
				tip = item.title + " · " + item.space.Name
			}
			if layout.truncated[i] || crossSpace || btn.Truncated() {
				btn.Tooltip(tip)
			}
			ink := t.Text
			iconInk := t.TextMuted
			weight := 400
			switch {
			case item.active:
				btn.Background(t.Accent.Alpha(0.12))
				ink, iconInk, weight = t.Accent, t.Accent, 500
			case btn.Pressed():
				btn.Background(t.SurfacePressed)
			case btn.Hovered() || btn.FocusVisible():
				btn.Background(hoverFill(t))
			}
			glyph := iconPin
			if item.favorite {
				glyph = iconStar
			}
			btn.Children(func() {
				ui.Icon(c, glyph).FontSize(barFileIconSize).TextColor(iconInk).Shrink(0)
				ui.Text(c, item.title).FontSize(12.5).FontWeight(weight).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
			})
			btn.ContextMenu(func(m *ui.Menu) {
				if m.Item(i18n.T("在分屏中打开")).Disabled(item.space == nil || a.doc == nil && a.split == nil).Chosen() {
					a.openSplit(item.space, item.rel, false, false)
				}
				if item.favorite {
					if m.Item(i18n.T("从收藏中移除")).Chosen() {
						a.toggleFavorite(item.space, item.rel)
					}
				} else {
					if m.Item(i18n.T("取消置顶")).Chosen() {
						a.togglePin(item.space, item.rel)
					}
				}
				if m.Item(i18n.T("在文件管理器中显示")).Disabled(item.space == nil).Chosen() {
					a.revealIn(item.space, item.rel)
				}
			})
			if btn.Clicked() {
				openItem(item)
			}
		}
		if layout.overflow {
			compact := len(layout.widths) == 0
			btnW := pickerW
			if compact {
				btnW = compactPickerW
			}
			picker := ui.ButtonBase(c.Key("all-bar-files")).Height(28).Width(min(btnW, max(28, layout.boxW-barFileContainerExtra))).
				Padding(0, 6).Gap(4).Radius(8).Center().Shrink(0).Cursor(ui.CursorPointer).
				Focusable().Role(ui.RoleMenuButton).Label(i18n.T("全部文件")).
				Tooltip(fmt.Sprintf(i18n.T("全部文件（共 %d 个）"), len(items)))
			if picker.Hovered() || picker.FocusVisible() {
				picker.Background(hoverFill(t))
			}
			picker.Children(func() {
				if compact {
					ui.Icon(c, iconFileSimple).FontSize(barFileIconSize).TextColor(t.TextMuted).Shrink(0)
				}
				ui.Text(c, fmt.Sprint(len(items))).FontSize(11).FontWeight(600).TextColor(t.TextMuted).NoWrap()
				chev := iconChevronDown
				if up {
					chev = iconChevronUp
				}
				ui.Icon(c, chev).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			})
			picker.PopoverMenuButton(func(m *ui.Menu) {
				hasFav, hasPin := false, false
				for _, item := range items {
					if item.favorite {
						hasFav = true
					} else {
						hasPin = true
					}
				}
				if hasFav {
					if hasPin {
						m.Item(i18n.T("收藏文件")).Disabled(true)
					}
					for _, item := range items {
						if !item.favorite {
							continue
						}
						label := item.title
						if item.space != nil && item.space != activeSpace {
							label += " · " + item.space.Name
						}
						if m.Item(label).Checked(item.active).Chosen() {
							openItem(item)
						}
					}
				}
				if hasFav && hasPin {
					m.Separator()
				}
				if hasPin {
					if hasFav {
						m.Item(i18n.T("固定文件")).Disabled(true)
					}
					for _, item := range items {
						if item.favorite {
							continue
						}
						if m.Item(item.title).Checked(item.active).Chosen() {
							openItem(item)
						}
					}
				}
			})
		}
	})
	return layout.boxW
}
