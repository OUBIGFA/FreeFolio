package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/solar"
)

var (
	iconPopupPin   = solar.Must("pin")
	iconPopupClose = solar.Must("close")
)

type floatingPopupState struct {
	pinned      bool
	dx, dy      float32
	placed      bool
	x, y        float32
	lockedRight bool
	sideLocked  bool
}

func (s *floatingPopupState) reset() {
	*s = floatingPopupState{}
}

func floatingPinButton(c *ui.Context, key string, pinned bool) ui.Element {
	t := c.Theme()
	label := i18n.T("置顶弹窗")
	if pinned {
		label = i18n.T("取消置顶")
	}
	btn := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(8).Center().Shrink(0).
		Focusable().Cursor(ui.CursorPointer).Label(label).Tooltip(label).Checked(pinned)
	iconCol := t.TextMuted
	if pinned {
		btn.Background(t.Accent.Alpha(0.10))
		iconCol = t.Accent
	} else if btn.Hovered() {
		btn.Background(t.SurfaceHover)
		iconCol = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, iconPopupPin).FontSize(15).TextColor(iconCol)
	})
	return btn
}

func floatingCloseButton(c *ui.Context, key string) ui.Element {
	t := c.Theme()
	label := i18n.T("关闭")
	btn := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(8).Center().Shrink(0).
		Focusable().Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	iconCol := t.TextMuted
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
		iconCol = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, iconPopupClose).FontSize(15).TextColor(iconCol)
	})
	return btn
}

func floatingDragArea(c *ui.Context, key string, state *floatingPopupState, anchorBounds *ui.Rect, content func()) {
	drag := ui.Row(c.Key(key)).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(12).Cursor(ui.CursorGrab)
	if dx, dy, held := drag.Dragged(); held {
		drag.Cursor(ui.CursorGrabbing)
		if dx != 0 || dy != 0 {
			if anchorBounds != nil && !state.placed && anchorBounds.W > 0 {
				state.placed = true
				state.x = anchorBounds.X
				state.y = anchorBounds.Y
			}
			if state.placed {
				state.x += dx
				state.y += dy
			} else {
				state.dx += dx
				state.dy += dy
			}
		}
	}
	drag.Children(content)
}

// floatingBoardPanel lets whiteboard side panels (AI node bar and tool/help
// panels) drag freely by their header and stay open when pinned.
func floatingBoardPanel(c *ui.Context, panel ui.Element, area ui.Rect, state *floatingPopupState, fn func(drag func(key string, content func()), togglePin func())) ui.Element {
	drag := func(dragKey string, content func()) {
		floatingDragArea(c, dragKey, state, nil, content)
	}
	togglePin := func() {
		state.pinned = !state.pinned
	}
	panel.Children(func() {
		fn(drag, togglePin)
	})
	if area.W <= 0 || area.H <= 0 {
		winW, winH := c.Size()
		area = ui.Rect{W: winW, H: winH}
	}
	chrome.PositionFloatingPanel(panel, area, &state.dx, &state.dy)
	return panel
}

func floatingDialog(c *ui.Context, key string, open *bool, state *floatingPopupState, scrim ui.Color, fn func(backdrop, panel ui.Element, drag func(key string, content func()))) (ui.Element, bool) {
	if !*open {
		state.reset()
		return ui.Element{}, false
	}
	winW, winH := c.Size()
	winArea := ui.Rect{W: winW, H: winH}
	var panel ui.Element
	dismissed := false
	ui.Overlay(c.Key(key), func() {
		back := ui.Box(c.Key(struct {
			Key    string
			Pinned bool
		}{key, state.pinned})).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center()
		if !state.pinned {
			back.Modal()
			if scrim != ui.Transparent {
				back.Background(scrim)
			}
			if back.Clicked() || back.OverlayShortcut(0, ui.KeyEscape) {
				*open = false
				dismissed = true
			}
		} else {
			back.PassThrough()
		}
		back.Children(func() {
			panel = ui.Box(c.Key(key + ":panel")).Role(ui.RoleDialog)
			panel.Clicked()
			drag := func(dragKey string, content func()) {
				floatingDragArea(c, dragKey, state, nil, content)
			}
			panel.Children(func() {
				fn(back, panel, drag)
			})
			chrome.PositionFloatingPanel(panel, winArea, &state.dx, &state.dy)
		})
	})
	if !*open {
		state.reset()
	}
	return panel, dismissed
}

func floatingAnchoredPopup(c *ui.Context, key string, anchor ui.Element, dockArea ui.Rect, open *bool, state *floatingPopupState, fn func(panel ui.Element, drag func(key string, content func()), togglePin func())) ui.Element {
	if !*open {
		state.reset()
		return ui.Element{}
	}
	winW, winH := c.Size()
	var panel ui.Element
	ui.Overlay(c.Key(key), func() {
		panel = ui.Box(c.Key(key + ":panel")).Role(ui.RolePopup)
		panel.Clicked()
		// Keep wheel events not handled by the fields from panning or zooming the canvas.
		panel.HandleInput(func(ev ui.InputEvent) bool { return ev.Kind == ui.InputScroll })
		prevBounds := panel.Bounds()
		wasPlaced := state.placed
		if wasPlaced {
			panel.Absolute().Left(state.x).Top(state.y)
		} else if state.lockedRight {
			// Dock cleanly inside the whiteboard canvas's right edge (Figma Weave
			// inspector pattern), never overlapping the app's right file sidebar.
			rightEdge := winW
			topEdge := float32(0)
			areaH := winH
			if dockArea.W > 0 && dockArea.H > 0 {
				rightEdge = min(winW, dockArea.X+dockArea.W)
				topEdge = dockArea.Y
				areaH = dockArea.H
			}
			x := max(12, rightEdge-prevBounds.W-12)
			y := min(max(topEdge+12, topEdge+(areaH-prevBounds.H)/2), max(12, winH-prevBounds.H-12))
			panel.Absolute().Left(x).Top(y)
			if prevBounds.W <= 0 {
				c.AnimationFrame()
			}
		} else if anchor.Valid() {
			r := anchor.Bounds()
			x := min(r.X, max(12, winW-prevBounds.W-12))
			y := min(max(12, r.Y+r.H/2-prevBounds.H/2), max(12, winH-prevBounds.H-12))
			panel.Absolute().Left(x).Top(y)
			if prevBounds.W <= 0 {
				c.AnimationFrame()
			}
		} else {
			panel.Absolute().Left(max(12, (winW-prevBounds.W)/2)).Top(max(12, (winH-prevBounds.H)/2))
		}
		drag := func(dragKey string, content func()) {
			floatingDragArea(c, dragKey, state, &prevBounds, content)
		}
		togglePin := func() {
			if !state.placed && prevBounds.W > 0 {
				state.placed = true
				state.x = prevBounds.X
				state.y = prevBounds.Y
			}
			state.pinned = !state.pinned
		}
		panel.Children(func() {
			fn(panel, drag, togglePin)
		})
		if state.placed {
			panelW, panelH := prevBounds.W, prevBounds.H
			if panelW <= 0 {
				panelW = 360
			}
			if panelH <= 0 {
				panelH = 200
			}
			state.x = min(max(12, state.x), max(12, winW-panelW-12))
			state.y = min(max(12, state.y), max(12, winH-panelH-12))
			panel.Absolute().Left(state.x).Top(state.y)
		}
		if !state.pinned && (panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside()) {
			*open = false
		}
	})
	if !*open {
		state.reset()
	}
	return panel
}
