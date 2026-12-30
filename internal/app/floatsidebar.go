package app

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

// floatingMinHeight is the shortest the pinned floating sidebar sizes to.
const floatingMinHeight = barPanelMinHeight

// sidebarPinned reports whether the floating sidebar is pinned open,
// which the preferences keep across windows and launches.
func (a *App) sidebarPinned() bool { return a.prefs.FloatingSidebar != nil }

// floatingSidebarVisible reports whether the pinned floating sidebar overlay
// is shown this frame: while folded on left/right edges, or whenever pinned
// in top/bottom horizontal mode.
func (a *App) floatingSidebarVisible() bool {
	if !a.sidebarPinned() || a.trashView.open || a.focus {
		return false
	}
	return a.sidebarHorizontal() || a.folded()
}

// floatingSidebarActive reports whether any floating or horizontal-dropdown
// sidebar panel is currently active on screen.
func (a *App) floatingSidebarActive() bool {
	if a.trashView.open || a.focus {
		return false
	}
	if a.floatingSidebarVisible() {
		return true
	}
	if a.sidebarHorizontal() {
		return !a.folded() && a.barMenu == "sidebar"
	}
	return a.folded() && a.peek
}

// floatingTopMargin is the top offset for edge-docked floating sidebars so
// their unified top bar stays clear of native window caption buttons.
func (a *App) floatingTopMargin(c *ui.Context) float32 {
	return max(float32(6), a.titleBar(c).Height)
}

// floatingDockOnLeft reports the preferred side of the sidebar before dynamic
// note-list placement.
func (a *App) floatingDockOnLeft() bool { return a.prefs.SidebarLeft || a.sidebarHorizontal() }

// floatingNoteListProbeWidth returns the width used to decide which side of an
// anchored floating sidebar has room for the note list, even before expansion.
func (a *App) floatingNoteListProbeWidth() float32 {
	if a.navigation.width > 0 {
		return a.navigation.width
	}
	return noteListWidth
}

// floatingNoteListSide picks which side of the anchored floating sidebar at
// sideX holds the note list without shifting sideX. It prefers preferLeft,
// falls back to the opposite side when space runs short, and only narrows the
// list when neither side fits wantList completely.
func floatingNoteListSide(sideX, sw, winW, wantList float32, preferLeft bool) (onLeft bool, listW float32) {
	if wantList <= 0 {
		return preferLeft, 0
	}
	const edgeMargin = float32(6)
	roomLeft := max(0, sideX-edgeMargin)
	roomRight := max(0, (winW-edgeMargin)-(sideX+sw))
	if preferLeft {
		if roomLeft >= wantList {
			return true, wantList
		}
		if roomRight >= wantList {
			return false, wantList
		}
		if roomLeft >= roomRight {
			return true, min(wantList, roomLeft)
		}
		return false, min(wantList, roomRight)
	}
	if roomRight >= wantList {
		return false, wantList
	}
	if roomLeft >= wantList {
		return true, wantList
	}
	if roomLeft > roomRight {
		return true, min(wantList, roomLeft)
	}
	return false, min(wantList, roomRight)
}

// togglePeekPin pins the floating sidebar open where it peeks out or,
// unpinned, returns it to the edge, to come and go with the pointer again.
func (a *App) togglePeekPin() {
	if a.sidebarPinned() {
		a.prefs.FloatingSidebar = nil
		if a.sidebarHorizontal() {
			a.closeBarMenu("sidebar")
		}
	} else {
		if a.floatShown.Height > 0 {
			placed := a.floatShown
			a.prefs.FloatingSidebar = &placed
		} else {
			a.prefs.FloatingSidebar = &prefs.FloatingSidebar{}
		}
		if a.sidebarHorizontal() {
			a.closeBarMenu("sidebar")
		}
	}
	a.peekLeave = time.Time{}
	a.savePrefs()
}

// placeFloating keeps the anchored floating sidebar f inside a window of w by h
// without shifting it when the note list expands or collapses beside it.
func (a *App) placeFloating(f prefs.FloatingSidebar, w, h float32) prefs.FloatingSidebar {
	f.Height = min(max(f.Height, floatingMinHeight), max(floatingMinHeight, h-12))
	f.X = max(6, min(f.X, max(6, w-6-a.sidebarW())))
	f.Y = max(6, min(f.Y, h-6-f.Height))
	return f
}

// floatEdit starts or continues moving or sizing the floating sidebar. Its
// first frame takes the place shown as the place it is, so the pointer
// moves what it sees in a window that has moved it inside.
func (a *App) floatEdit() *prefs.FloatingSidebar {
	f := a.prefs.FloatingSidebar
	if !a.floatEditing {
		a.floatEditing = true
		*f = a.floatShown
	}
	a.floatHeld = true
	return f
}

// moveFloating moves the floating sidebar as its top bar is dragged.
func (a *App) moveFloating(dx, dy float32) {
	f := a.floatEdit()
	f.X += dx
	f.Y += dy
	*f = a.placeFloating(*f, a.floatWin[0], a.floatWin[1])
}

// floatingSidebar is the folded sidebar pinned open: the docked sidebar and
// its note list in a panel the user moves by its top bar and sizes as
// docked, by the same edges, and in height by its top and bottom.
func (a *App) floatingSidebar(c *ui.Context, w, h float32) {
	f := a.prefs.FloatingSidebar
	sw := a.sidebarW()
	dockLeft := a.floatingDockOnLeft()
	topY := a.floatingTopMargin(c)
	if f.Height == 0 {
		// Pinned, it stays where it peeked out.
		*f = prefs.FloatingSidebar{X: 6, Y: topY, Height: max(floatingMinHeight, h-topY-6)}
		if !dockLeft {
			f.X = w - 6 - sw
		}
	}
	shown := a.placeFloating(*f, w, h)
	noteOnLeft, fitList := floatingNoteListSide(shown.X, sw, w, a.floatingNoteListProbeWidth(), !dockLeft)
	list := float32(0)
	if a.navigation.three {
		list = fitList
	}
	a.floatWin = [3]float32{w, h, list}
	a.floatShown = shown
	a.floatNoteLeft = noteOnLeft
	a.floatHeld = false
	left := shown.X
	if noteOnLeft {
		left -= list
	}
	a.floatingSidebarPanel(c, floatingPanelOpts{
		left:       left,
		top:        shown.Y,
		sideW:      sw,
		listW:      list,
		height:     shown.Height,
		pinned:     true,
		noteOnLeft: noteOnLeft,
	})
	a.floatingGrips(c, left, shown.Y, sw+list, shown.Height)
	if !a.floatHeld && a.floatEditing {
		a.floatEditing = false
		a.savePrefs()
	}
}

// peekFloatingSidebar renders the unpinned left/right edge-peek sidebar using
// the exact same panel structure as the pinned floating sidebar.
func (a *App) peekFloatingSidebar(c *ui.Context, w, h float32) {
	sw := a.sidebarW()
	dockLeft := a.floatingDockOnLeft()
	shownX := float32(6)
	if !dockLeft {
		shownX = w - 6 - sw
	}
	topY := a.floatingTopMargin(c)
	shown := prefs.FloatingSidebar{X: shownX, Y: topY, Height: max(floatingMinHeight, h-topY-6)}
	noteOnLeft, fitList := floatingNoteListSide(shown.X, sw, w, a.floatingNoteListProbeWidth(), !dockLeft)
	list := float32(0)
	if a.navigation.three {
		list = fitList
	}
	a.floatWin = [3]float32{w, h, list}
	a.floatShown = shown
	a.floatNoteLeft = noteOnLeft
	left := shown.X
	if noteOnLeft {
		left -= list
	}
	a.floatingSidebarPanel(c, floatingPanelOpts{
		left:         left,
		top:          shown.Y,
		sideW:        sw,
		listW:        list,
		height:       shown.Height,
		animateSlide: true,
		slideOpen:    a.peek,
		noteOnLeft:   noteOnLeft,
	})
}

type floatingPanelOpts struct {
	left, top, sideW, listW, height float32
	pinned                          bool
	animateSlide                    bool
	slideOpen                       bool
	noteOnLeft                      bool
	beforeChildren                  func(panel ui.Element) bool
	afterChildren                   func(panel ui.Element)
}

// floatingSidebarPanel is the single floating sidebar template shared by
// left/right edge peek, pinned floating sidebar, and the horizontal bar's
// sidebar dropdown. Keeping one element tree preserves layout budgets and
// prevents flicker when pinning or unpinning.
func (a *App) floatingSidebarPanel(c *ui.Context, opt floatingPanelOpts) ui.Element {
	t := c.Theme()
	panel := ui.Row(c.Key("peek")).Absolute().Left(opt.left).Top(opt.top).Width(opt.sideW+opt.listW).Height(opt.height).
		AlignItems(ui.Stretch).Radius(12).Background(a.look.opaqueTop()).Border(1, t.Border).Clip().
		Role(ui.RoleDialog).Label(i18n.T("侧边栏"))
	if opt.noteOnLeft {
		panel.Reverse()
	}
	if opt.animateSlide {
		target := float32(0)
		if opt.slideOpen {
			target = 1
		}
		v := panel.Animate("in", target, 150*time.Millisecond)
		offset := (opt.sideW + opt.listW + 24) * (1 - v)
		if a.floatingDockOnLeft() {
			offset = -offset
		}
		panel.Translate(offset, 0).Hidden(v < 0.01 && !opt.slideOpen)
	} else {
		// Keep the slide animation settled at open so unpinning in place never replays a slide-in.
		panel.Jump("in", 1)
	}
	if opt.beforeChildren != nil && !opt.beforeChildren(panel) {
		return panel
	}
	panel.Children(func() {
		var outerGrip ui.Element
		ui.Column(c.Key("floating-side")).Width(opt.sideW).Shrink(0).MinHeight(0).Background(sidebarSurface(t)).Children(func() {
			a.sidebar(c, true, opt.sideW)
			outerGrip = a.sidebarResizer(c, opt.sideW)
		})
		if opt.listW > 0 {
			noteCol := ui.Column(c.Key("note-list-column")).Width(opt.listW).Shrink(0).MinHeight(0).
				Background(noteListSurface(t)).BorderColor(paneGripInk(t, outerGrip, false, false))
			if !opt.noteOnLeft {
				noteCol.BorderWidth(0, 0, 0, 1)
			} else {
				noteCol.BorderWidth(0, 1, 0, 0)
			}
			noteCol.Children(func() {
				a.navigation.view(c)
				outerGrip = a.navigation.resizer(c)
			})
		}
		if outerGrip.Valid() {
			align := ui.End
			if opt.noteOnLeft {
				align = ui.Start
			}
			resizeGrip(c, outerGrip, false, align, false)
		}
		if opt.afterChildren != nil {
			opt.afterChildren(panel)
		}
	})
	return panel
}

// horizontalFloatingSidebar renders both the unpinned horizontal dropdown
// sidebar and the pinned floating sidebar through the same overlay and panel.
func (a *App) horizontalFloatingSidebar(c *ui.Context, w, h float32) {
	if a.sidebarPinned() {
		a.floatingSidebar(c, w, h)
		return
	}
	if a.barMenu != "sidebar" || a.barAnchor == (ui.Element{}) || a.state.ActiveSpace() == nil {
		return
	}
	up := a.prefs.SidebarEdge == "bottom"
	ab := a.barAnchor.Bounds()
	maxPanelW := max(sidebarMin, w-12)
	sw := min(a.sidebarW(), maxPanelW)
	availH := max(barPanelMinHeight, h-120)
	if up && ab.Y > 0 {
		availH = max(barPanelMinHeight, ab.Y-18)
	} else if !up && ab.H > 0 {
		availH = max(barPanelMinHeight, h-(ab.Y+ab.H)-18)
	}
	var panelH float32
	if a.prefs.SidebarBarHeight > 0 {
		panelH = min(availH, max(barPanelMinHeight, a.prefs.SidebarBarHeight))
	} else {
		panelH = min(availH, max(360, availH*0.80))
	}
	// Keep the sidebar itself anchored to its trigger; expanding or collapsing
	// the note list attaches to whichever side has room without moving sideX.
	sideX := max(6, min(ab.X, max(6, w-6-sw)))
	if ab.W <= 0 {
		sideX = max(6, w-6-sw)
	}
	noteOnLeft, fitList := floatingNoteListSide(sideX, sw, w, a.floatingNoteListProbeWidth(), false)
	listW := float32(0)
	if a.navigation.three {
		listW = fitList
	}
	left := sideX
	if noteOnLeft {
		left -= listW
	}
	var y float32
	if up {
		if ab.Y > 0 {
			y = max(6, ab.Y-6-panelH)
		} else {
			y = max(6, h-60-panelH)
		}
	} else {
		if ab.H > 0 {
			y = min(h-6-panelH, ab.Y+ab.H+6)
		} else {
			y = 60
		}
	}
	a.floatWin = [3]float32{w, h, listW}
	a.floatShown = prefs.FloatingSidebar{X: sideX, Y: y, Height: panelH}
	a.floatNoteLeft = noteOnLeft
	prevHidden := a.prefs.NoteListHidden
	dismissed := false
	panel := a.floatingSidebarPanel(c, floatingPanelOpts{
		left:       left,
		top:        y,
		sideW:      sw,
		listW:      listW,
		height:     panelH,
		noteOnLeft: noteOnLeft,
		beforeChildren: func(panel ui.Element) bool {
			if panel.OverlayShortcut(0, ui.KeyEscape) || (!a.sidebarMenuOpenPrev && panel.PressedOutside()) {
				panel.Hidden(true)
				a.closeBarMenu("sidebar")
				dismissed = true
				return false
			}
			return true
		},
		afterChildren: func(panel ui.Element) {
			if a.sidebarPinned() {
				return
			}
			if a.barMenu == "" {
				panel.Hidden(true)
				dismissed = true
				return
			}
			if a.prefs.NoteListHidden != prevHidden {
				a.barMenuPinned = true
				a.barLeave = time.Time{}
			}
			grip := ui.Box(c.Key("bar-height-resizer")).Absolute().Left(12).Right(12).Height(8).
				Cursor(ui.CursorResizeNS).Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整下拉面板高度"))
			if up {
				resizeGrip(c, grip.Top(0), true, ui.Start, false)
			} else {
				resizeGrip(c, grip.Bottom(0), true, ui.End, false)
			}
			dy, held := grip.DividerDrag(true)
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
				if up {
					top := max(6, y+panelH-clamped)
					panel.Top(top)
					a.floatShown.Y = top
				}
				panel.Height(clamped)
				a.floatShown.Height = clamped
			} else if a.barResizing {
				a.barResizing = false
				a.savePrefs()
			}
			if grip.DoubleClicked() && a.prefs.SidebarBarHeight != 0 {
				a.prefs.SidebarBarHeight = 0
				a.savePrefs()
				c.After(0)
			}
		},
	})
	if dismissed || a.sidebarPinned() || a.barMenuPinned {
		return
	}
	keep := c.PopoverMenuOpen() || a.barHoveredDrop == "sidebar" || panel.Hovered() || a.sidebarMenuOpen || a.sidebarMenuOpenPrev || a.sidebarResizing || a.navigation.dragging || a.barResizing || a.renaming != "" || a.carrying != nil || a.listDragging || a.barSpacePickerOpen || a.spaceForm.open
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

// floatingGrips size the floating sidebar's height by its top and bottom
// edges, each keeping the other in place.
func (a *App) floatingGrips(c *ui.Context, x, y, w, h float32) {
	const edge = float32(6)
	label := i18n.T("调整悬浮侧边栏高度")
	for _, top := range []bool{true, false} {
		gy := y + h - edge/2
		key := "floating-grip-bottom"
		if top {
			gy, key = y-edge/2, "floating-grip-top"
		}
		grip := ui.Box(c.Key(key)).Absolute().Left(x+12).Top(gy).Size(w-24, edge).
			Cursor(ui.CursorResizeNS).Role(ui.RoleSplitter).Label(label)
		resizeGrip(c, grip, true, ui.Center, false)
		dy, held := grip.DividerDrag(true)
		if !held {
			continue
		}
		f := a.floatEdit()
		if top {
			bottom := f.Y + f.Height
			f.Height = max(f.Height-dy, floatingMinHeight)
			f.Y = bottom - f.Height
		} else {
			f.Height = max(f.Height+dy, floatingMinHeight)
		}
		*f = a.placeFloating(*f, a.floatWin[0], a.floatWin[1])
	}
}
