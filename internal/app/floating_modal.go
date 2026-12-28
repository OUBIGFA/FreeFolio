package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

type appFloatingState struct {
	pinned bool
	dx, dy float32
}

func (s *appFloatingState) reset() {
	*s = appFloatingState{}
}

func modalPinButton(c *ui.Context, key string, pinned bool) ui.Element {
	t := c.Theme()
	label := i18n.T("置顶弹窗")
	if pinned {
		label = i18n.T("取消置顶")
	}
	btn := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(controlRadius).Center().Shrink(0).
		Focusable().Cursor(ui.CursorPointer).Label(label).Tooltip(label).Checked(pinned)
	iconCol := t.TextMuted
	if pinned {
		btn.Background(t.Accent.Alpha(0.10))
		iconCol = t.Accent
	} else if btn.Hovered() || btn.FocusVisible() {
		btn.Background(t.SurfaceHover)
		iconCol = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, iconPin).FontSize(15).TextColor(iconCol)
	})
	return btn
}

func modalDragArea(c *ui.Context, key string, state *appFloatingState, content func()) {
	drag := ui.Row(c.Key(key)).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(12).Cursor(ui.CursorGrab)
	if dx, dy, held := drag.Dragged(); held {
		drag.Cursor(ui.CursorGrabbing)
		if dx != 0 || dy != 0 {
			state.dx += dx
			state.dy += dy
		}
	}
	drag.Children(content)
}

func clampAppFloatingOffset(panel ui.Element, state *appFloatingState, areaW, areaH float32) {
	if state.dx == 0 && state.dy == 0 || areaW <= 0 || areaH <= 0 {
		return
	}
	base := panel.LayoutBounds()
	if base.W <= 0 || base.H <= 0 {
		return
	}
	keepX := min(float32(120), base.W)
	minLeft := keepX - base.W
	maxLeft := areaW - keepX
	if minLeft > maxLeft {
		minLeft, maxLeft = 0, 0
	}
	minTop := float32(8)
	maxTop := max(minTop, areaH-48)
	left := max(minLeft, min(maxLeft, base.X+state.dx))
	top := max(minTop, min(maxTop, base.Y+state.dy))
	state.dx = left - base.X
	state.dy = top - base.Y
}

// floatingModal renders an app dialog that can always be dragged by its header
// and pinned to stay open without blocking the window behind it.
func floatingModal(c *ui.Context, key string, open *bool, state *appFloatingState, fn func(backdrop, panel ui.Element, drag func(string, func()), pin func(string))) (ui.Element, bool) {
	if !*open {
		state.reset()
		return ui.Element{}, false
	}
	winW, winH := c.Size()
	var panel ui.Element
	dismissed := false
	ui.Overlay(c.Key(key), func() {
		back := ui.Box(c.Key(struct {
			Key    string
			Pinned bool
		}{key, state.pinned})).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center()
		if !state.pinned {
			back.Modal().Background(ui.RGBA(0, 0, 0, 0.30))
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
				modalDragArea(c, dragKey, state, content)
			}
			pin := func(pinKey string) {
				if modalPinButton(c, pinKey, state.pinned).Clicked() {
					state.pinned = !state.pinned
				}
			}
			panel.Children(func() {
				fn(back, panel, drag, pin)
			})
			clampAppFloatingOffset(panel, state, winW, winH)
			if state.dx != 0 || state.dy != 0 {
				panel.Translate(state.dx, state.dy)
			}
		})
	})
	if !*open {
		state.reset()
	}
	return panel, dismissed
}

func styledFloatingModal(c *ui.Context, key string, open *bool, state *appFloatingState, fn func(drag func(string, func()), pin func(string))) (ui.Element, bool) {
	return floatingModal(c, key, open, state, func(_, panel ui.Element, drag func(string, func()), pin func(string)) {
		styleModalPanel(c, panel)
		fn(drag, pin)
	})
}
