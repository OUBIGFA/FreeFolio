package app

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	oneBotCornerSize   = 20
	modelListRowHeight = 36
	modelListInset     = 8
	modelListMinWidth  = 240
)

func oneBotResizeCorner(c *ui.Context, handle ui.Element, label string) (dx, dy float32, held, reset bool) {
	hint := i18n.T("拖动调整大小，双击恢复默认，方向键微调")
	handle.Size(oneBotCornerSize, oneBotCornerSize).Shrink(0).Focusable().Role(ui.RoleSplitter).
		Label(label).Description(hint).Tooltip(hint).Cursor(ui.CursorResizeNWSE)
	dx, dy, held = handle.Dragged()
	switch {
	case handle.DoubleClicked() || handle.Shortcut(0, ui.KeyEnter):
		reset = true
	case handle.Shortcut(0, ui.KeyLeft):
		dx = -12
	case handle.Shortcut(0, ui.KeyRight):
		dx = 12
	case handle.Shortcut(0, ui.KeyUp):
		dy = -12
	case handle.Shortcut(0, ui.KeyDown):
		dy = 12
	}
	ink := c.Theme().TextMuted
	if held || handle.FocusVisible() || handle.Hovered() {
		ink = c.Theme().Accent
	}
	handle.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W-4, r.Y+r.H-4
		p.Line(x-9, y, x, y-9, 1.5, ink)
		p.Line(x-4, y, x, y-4, 1.5, ink)
	})
	return
}

// Keep the resize targets below the scroll track and the last model's controls.
// Each axis follows the available space until the user changes that axis.
func (ob *qaState) sizeModelList(c *ui.Context, list ui.Element, count int) {
	p := ob.host.preferences()
	_, windowH := c.Size()
	const minH = modelListRowHeight + 2*modelListInset
	maxH := max(minH, windowH-64)
	bar := ui.Row(c.Key("model-list-resizer")).Height(oneBotCornerSize).Shrink(0)
	bar.Children(func() {
		edge := ui.Box(c.Key("bottom")).Grow(1).MinWidth(0).FillHeight().Cursor(ui.CursorResizeNS)
		_, delta, dragging := edge.Dragged()
		resizeGrip(c, edge, true, ui.Center, false)
		corner := ui.Box(c.Key("corner"))
		dx, dy, held, reset := oneBotResizeCorner(c, corner, i18n.T("调整模型列表大小"))
		_, _, edgeDone := edge.DragEnded()
		_, _, cornerDone := corner.DragEnded()
		reset = reset || edge.DoubleClicked()
		dy += delta
		if reset {
			p.OneBotModelListWidth, p.OneBotModelListHeight = 0, 0
		} else {
			if dx != 0 {
				p.OneBotModelListWidth = max(modelListMinWidth, list.LayoutBounds().W+dx)
				if p.OneBotModelListWidth >= bar.LayoutBounds().W {
					p.OneBotModelListWidth = 0
				}
			}
			if dy != 0 {
				p.OneBotModelListHeight = min(maxH, max(minH, list.LayoutBounds().H+dy))
			}
		}
		if reset || edgeDone || cornerDone || (!held && !dragging && (dx != 0 || dy != 0)) {
			ob.host.savePrefs()
		}
		if w := p.OneBotModelListWidth; w > 0 {
			w = max(modelListMinWidth, w)
			list.WidthPercent(100).MaxWidth(w).AlignSelf(ui.Start)
			edge.MaxWidth(w - oneBotCornerSize)
		}
	})
	h := p.OneBotModelListHeight
	if h <= 0 {
		rows := min(count, max(9, int(windowH*0.6)/modelListRowHeight))
		h = float32(rows*modelListRowHeight + 2*modelListInset)
	}
	list.Height(min(maxH, max(minH, h))).Shrink(0)
}

// Repeatedly squeezing a media-heavy canvas forces expensive GPU presentation
// during every sidebar animation frame. Keep its viewport and switch once.
func (ob *qaState) oneBotMotion() time.Duration {
	if ob.dragging || ob.resizing || ob.host.layoutResizing() {
		return 0
	}
	if ob.host.boardOnScreen() {
		return 0
	}
	return slide
}

func (ob *qaState) oneBotWidth(docked float32) float32 {
	w := ob.host.preferences().OneBotWidth
	if w <= 0 {
		w = qaWidth
	}
	available := max(0, ob.host.windowWidth()-docked)
	if available == 0 {
		return w
	}
	minimum := min(float32(280), available/2)
	maximum := max(minimum, available-min(float32(240), available/2))
	return max(minimum, min(maximum, w))
}

// oneBotHeight uses the existing size preference for the top or bottom panel.
// The window bounds are temporary constraints and do not change the saved
// preference while the window is being resized.
func (ob *qaState) oneBotHeight(c *ui.Context) float32 {
	_, windowH := c.Size()
	if windowH <= 0 {
		windowH = 850
	}
	w := ob.host.preferences().OneBotWidth
	if w <= 0 {
		w = qaWidth
	}
	minimum := min(float32(220), max(float32(1), windowH/2))
	maximum := max(minimum, windowH-240)
	return max(minimum, min(maximum, w))
}

func (ob *qaState) oneBotExtent(c *ui.Context, docked float32) float32 {
	if ob.oneBotHorizontal() {
		return ob.oneBotHeight(c)
	}
	return ob.oneBotWidth(docked)
}

// oneBotResizerTop is where the divider starts: under the header in the
// spaces, the panel's full height under the file bar.
func (ob *qaState) oneBotResizerTop(c *ui.Context) float32 {
	if ob.host.fileLocations() != nil || ob.host.sidebarBarVisible(false) {
		return 0
	}
	return ob.oneBotHeadHeight(c)
}

// The divider uses the existing native splitter interaction. Handle input is
// resolved before both panels are built, so dragging has no animated lag.
func (ob *qaState) oneBotResizer(c *ui.Context, docked float32) {
	if !ob.open || ob.shown < 1 || ob.qaActiveSpace() == nil {
		ob.dragging = false
		return
	}
	if ob.oneBotHorizontal() {
		hint := i18n.T("拖动调整高度；双击恢复默认；方向键微调")
		h := ui.Box(c.Key("onebot-resizer")).Absolute().Left(0).Right(0).Height(8).
			Cursor(ui.CursorResizeNS).Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整 OneBot 高度")).Description(hint)
		direction := float32(1)
		if ob.oneBotPosition() == oneBotBottom {
			direction = -1
		}
		set := func(height float32) {
			ob.host.preferences().OneBotWidth = height
			ob.host.preferences().OneBotWidth = ob.oneBotHeight(c)
			if ob.host.preferences().OneBotWidth == qaWidth {
				ob.host.preferences().OneBotWidth = 0
			}
			ob.resizing = true
			c.After(0)
		}
		_, dy, held := h.Dragged()
		if held {
			if !ob.dragging {
				ob.dragging = true
				ob.dragWidth = ob.oneBotHeight(c)
			}
			ob.dragWidth += direction * dy
			set(ob.dragWidth)
		} else if ob.dragging {
			ob.dragging = false
			ob.host.savePrefs()
		}
		switch {
		case h.DoubleClicked() || h.Shortcut(0, ui.KeyEnter):
			set(qaWidth)
			ob.dragWidth = ob.oneBotHeight(c)
			ob.host.savePrefs()
		case h.Shortcut(0, ui.KeyUp):
			set(ob.oneBotHeight(c) - direction*10)
			ob.host.savePrefs()
		case h.Shortcut(0, ui.KeyDown):
			set(ob.oneBotHeight(c) + direction*10)
			ob.host.savePrefs()
		}
		if ob.oneBotPosition() == oneBotTop {
			h.Top(ob.shown)
		} else {
			h.Bottom(ob.shown)
		}
		resizeGrip(c, h, true, ui.Center, false)
		ob.host.resizerTipAt(c, h, hint, true, ob.oneBotPosition() == oneBotTop)
		return
	}
	hint := i18n.T("拖动调整宽度；双击恢复默认；方向键微调")
	bottom := float32(8)
	if ob.host.sidebarBarVisible(true) || ob.host.sidebarUtilityBarVisible() {
		bottom = 0
	}
	h := ui.Box(c.Key("onebot-resizer")).Absolute().Top(ob.oneBotResizerTop(c)).Bottom(bottom).Width(8).
		Cursor(ui.CursorResizeEW).Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整 OneBot 宽度")).Description(hint)
	direction := float32(-1)
	if ob.oneBotPosition() == oneBotLeft {
		direction = 1
	}
	set := func(w float32) {
		ob.host.preferences().OneBotWidth = w
		ob.host.preferences().OneBotWidth = ob.oneBotWidth(docked)
		if ob.host.preferences().OneBotWidth == qaWidth {
			ob.host.preferences().OneBotWidth = 0
		}
		ob.resizing = true
		c.After(0)
	}
	dx, _, held := h.Dragged()
	if held {
		if !ob.dragging {
			ob.dragging = true
			ob.dragWidth = ob.oneBotWidth(docked)
		}
		ob.dragWidth += direction * dx
		set(ob.dragWidth)
	} else if ob.dragging {
		ob.dragging = false
		ob.host.savePrefs()
	}
	switch {
	case h.DoubleClicked() || h.Shortcut(0, ui.KeyEnter):
		set(qaWidth)
		ob.dragWidth = ob.oneBotWidth(docked)
		ob.host.savePrefs()
	case h.Shortcut(0, ui.KeyLeft):
		set(ob.oneBotWidth(docked) - direction*10)
		ob.host.savePrefs()
	case h.Shortcut(0, ui.KeyRight):
		set(ob.oneBotWidth(docked) + direction*10)
		ob.host.savePrefs()
	}
	if ob.oneBotPosition() == oneBotLeft {
		h.Left(ob.oneBotWidth(docked))
	} else {
		h.Right(ob.oneBotWidth(docked))
	}
	resizeGrip(c, h, false, ui.Center, false)
	ob.host.resizerTipAt(c, h, hint, false, ob.oneBotPosition() == oneBotLeft)
}
