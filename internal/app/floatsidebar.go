package app

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/egoist/mygo/ui"
)

// floatingMinHeight is the shortest the pinned floating sidebar sizes to.
const floatingMinHeight = 420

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

// pinFloatingSidebarFrom pins the floating sidebar open, seeding its initial
// frame from r when non-empty so pinning from a dropdown keeps it in place
// instead of jumping to an edge.
func (a *App) pinFloatingSidebarFrom(r ui.Rect) {
	if r.W > 0 && r.H > 0 {
		a.prefs.FloatingSidebar = &prefs.FloatingSidebar{
			X:      r.X,
			Y:      r.Y,
			Height: max(floatingMinHeight, r.H),
		}
	} else {
		a.prefs.FloatingSidebar = &prefs.FloatingSidebar{}
	}
	a.peekLeave = time.Time{}
	a.savePrefs()
}

// togglePeekPin pins the floating sidebar open where it peeks out or,
// unpinned, returns it to the edge, to come and go with the pointer again.
func (a *App) togglePeekPin() {
	if a.sidebarPinned() {
		a.prefs.FloatingSidebar = nil
	} else {
		a.prefs.FloatingSidebar = &prefs.FloatingSidebar{}
	}
	a.peekLeave = time.Time{}
	a.savePrefs()
}

// floatingLead is how much of the note list, shown beside the floating
// sidebar, lies left of it: all of it with the sidebar on the right.
func (a *App) floatingLead(list float32) float32 {
	if a.sidebarOnLeft() {
		return 0
	}
	return list
}

// placeFloating keeps the floating sidebar f, as wide as the docked one,
// and the note list of width list beside it inside a window of w by h, at
// least as tall as it sizes.
func (a *App) placeFloating(f prefs.FloatingSidebar, w, h, list float32) prefs.FloatingSidebar {
	f.Height = min(max(f.Height, floatingMinHeight), max(floatingMinHeight, h-12))
	lead := a.floatingLead(list)
	f.X = max(6+lead, min(f.X, w-6-a.sidebarW()-(list-lead)))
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
	*f = a.placeFloating(*f, a.floatWin[0], a.floatWin[1], a.floatWin[2])
}

// floatingSidebar is the folded sidebar pinned open: the docked sidebar and
// its note list in a panel the user moves by its top bar and sizes as
// docked, by the same edges, and in height by its top and bottom.
func (a *App) floatingSidebar(c *ui.Context, w, h float32) {
	t := c.Theme()
	f := a.prefs.FloatingSidebar
	sw := a.sidebarW()
	if f.Height == 0 {
		// Pinned, it stays where it peeked out.
		*f = prefs.FloatingSidebar{X: 6, Y: 6, Height: h - 12}
		if !a.sidebarOnLeft() {
			f.X = w - 6 - sw
		}
	}
	list := float32(0)
	if a.navigation.three {
		list = a.navigation.width
	}
	a.floatWin = [3]float32{w, h, list}
	a.floatShown = a.placeFloating(*f, w, h, list)
	a.floatHeld = false
	shown := a.floatShown
	left := shown.X - a.floatingLead(list)
	panel := ui.Row(c.Key("peek")).Absolute().Left(left).Top(shown.Y).Width(sw+list).Height(shown.Height).
		AlignItems(ui.Stretch).Radius(12).Background(a.look.opaqueTop()).Border(1, t.Border.Alpha(0.5)).
		Shadow(0, 8, 24, 0, floatShadow(t)).Clip()
	if !a.sidebarOnLeft() {
		panel.Reverse()
	}
	panel.Children(func() {
		ui.Column(c.Key("floating-side")).Width(sw).Shrink(0).MinHeight(0).Children(func() {
			a.sidebar(c, true)
			a.sidebarResizer(c, sw)
		})
		if list > 0 {
			ui.Column(c.Key("note-list-column")).Width(list).Shrink(0).MinHeight(0).Children(func() { a.navigation.view(c); a.navigation.resizer(c) })
		}
	})
	a.floatingGrips(c, left, shown.Y, sw+list, shown.Height)
	if !a.floatHeld && a.floatEditing {
		a.floatEditing = false
		a.savePrefs()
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
		_, dy, held := grip.Dragged()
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
		*f = a.placeFloating(*f, a.floatWin[0], a.floatWin[1], a.floatWin[2])
	}
}
