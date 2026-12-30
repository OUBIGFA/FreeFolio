package app

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

const (
	oneBotCornerSize         = 20
	modelListRowHeight       = 36
	modelListInset           = 8
	modelListMinWidth        = 240
	oneBotComposerMinHeight  = 24
	oneBotComposerKeyStep    = 16
	oneBotComposerGripHeight = 9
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

// The editor owns its seam with OneBot, except when the editor toolbar
// sits below a top-docked chat. Both the workspace and preview use this map.
func workspaceBorders(t *ui.Theme, position int, topBar bool, opacity float32) (page, chat workspaceBorder) {
	ink := paneDivider(t)
	page.top, chat.top = ink, ink
	line := dividerInk(t, ink, opacity)
	switch position {
	case oneBotLeft:
		page.left = line
	case oneBotRight:
		page.right = line
	case oneBotTop:
		if topBar {
			chat.bottom, page.top = ui.Color{}, line
		} else {
			chat.bottom = line
		}
	case oneBotBottom:
		page.bottom = line
	}
	return page, chat
}

// Resolve input before sizing either pane, then anchor the handle to the
// extent shown this frame, including during the opening animation.
func (ob *qaState) layoutOneBot(c *ui.Context, body ui.Element, docked float32, visible bool) float32 {
	position := ob.oneBotPosition()
	horizontal := ob.oneBotHorizontal()
	leading := position == oneBotTop || position == oneBotLeft
	var h ui.Element
	var hint string
	target := float32(0)
	if visible && ob.open && ob.qaActiveSpace() != nil {
		h = ui.Box(c.Key("onebot-resizer")).Absolute().Focusable().Role(ui.RoleSplitter)
		if horizontal {
			hint = i18n.T("拖动调整高度；双击恢复默认；方向键微调")
			h.Cursor(ui.CursorResizeNS).Label(i18n.T("调整 OneBot 高度"))
		} else {
			hint = i18n.T("拖动调整宽度；双击恢复默认；方向键微调")
			h.Cursor(ui.CursorResizeEW).Label(i18n.T("调整 OneBot 宽度"))
		}
		h.Description(hint)
		ob.resizeOneBot(c, h, docked, horizontal, leading)
		target = ob.oneBotExtent(c, docked)
	} else {
		ob.dragging = false
	}
	if motion := ob.oneBotMotion(); motion == 0 {
		ob.shown = body.Jump("qa-width", target)
	} else {
		ob.shown = body.Animate("qa-width", target, motion)
	}
	ob.resizing = ob.resizing || ob.dragging || ob.shown != target
	if target == 0 {
		return 0
	}
	if ob.shown < 1 {
		h.Hidden(true)
		return 0
	}

	const hit = 8
	offset := ob.shown - hit/2
	if horizontal {
		h.Left(0).Right(0).Height(hit)
		if leading {
			h.Top(offset)
		} else {
			h.Bottom(offset)
		}
	} else {
		h.Top(ob.oneBotResizerTop(c)).Bottom(0).Width(hit)
		if leading {
			h.Left(offset)
		} else {
			h.Right(offset)
		}
	}
	ob.host.resizerTipAt(c, h, hint, horizontal, leading)
	return resizeGripOpacity(h, false)
}

func (ob *qaState) resizeOneBot(c *ui.Context, h ui.Element, docked float32, horizontal, leading bool) {
	direction := float32(-1)
	if leading {
		direction = 1
	}
	set := func(size float32) {
		p := ob.host.preferences()
		p.OneBotWidth = size
		p.OneBotWidth = ob.oneBotExtent(c, docked)
		if p.OneBotWidth == qaWidth {
			p.OneBotWidth = 0
		}
		ob.resizing = true
		c.After(0)
	}
	dx, dy, held := h.Dragged()
	delta, back, forward := dx, ui.KeyLeft, ui.KeyRight
	if horizontal {
		delta, back, forward = dy, ui.KeyUp, ui.KeyDown
	}
	if held {
		if !ob.dragging {
			ob.dragging = true
			ob.dragWidth = ob.oneBotExtent(c, docked)
		}
		ob.dragWidth += direction * delta
		set(ob.dragWidth)
	} else if ob.dragging {
		ob.dragging = false
		ob.host.savePrefs()
	}
	switch {
	case h.DoubleClicked() || h.Shortcut(0, ui.KeyEnter):
		set(qaWidth)
		ob.dragWidth = ob.oneBotExtent(c, docked)
		ob.host.savePrefs()
	case h.Shortcut(0, back):
		set(ob.oneBotExtent(c, docked) - direction*10)
		ob.host.savePrefs()
	case h.Shortcut(0, forward):
		set(ob.oneBotExtent(c, docked) + direction*10)
		ob.host.savePrefs()
	}
}

// oneBotComposerMaxHeight caps the composer input height to the current panel
// without overwriting the saved preference when the window shrinks temporarily.
func (ob *qaState) oneBotComposerMaxHeight(c *ui.Context, hasRefs bool) float32 {
	_, windowH := c.Size()
	panelH := windowH
	if ob.oneBotHorizontal() && ob.shown > 0 {
		panelH = ob.shown
	}
	if panelH <= 0 {
		panelH = 850
	}
	reserve := float32(220)
	if hasRefs {
		reserve += min(float32(108), panelH/5) + 8
	}
	return max(oneBotComposerMinHeight, min(panelH*0.65, panelH-reserve))
}

func (ob *qaState) oneBotComposerHeight(c *ui.Context, hasRefs bool) float32 {
	h := ob.host.preferences().OneBotComposerHeight
	if h <= 0 {
		return 0
	}
	return max(oneBotComposerMinHeight, min(ob.oneBotComposerMaxHeight(c, hasRefs), h))
}

func (ob *qaState) resizeOneBotComposer(c *ui.Context, grip ui.Element, hasRefs bool) {
	maxH := ob.oneBotComposerMaxHeight(c, hasRefs)
	clamp := func(h float32) float32 {
		return max(oneBotComposerMinHeight, min(maxH, h))
	}
	currentH := func() float32 {
		if h := ob.oneBotComposerHeight(c, hasRefs); h > 0 {
			return h
		}
		if ob.composerLastH > 0 {
			return clamp(ob.composerLastH)
		}
		return oneBotComposerMinHeight
	}
	p := ob.host.preferences()
	_, dy, held := grip.Dragged()
	_, _, ended := grip.DragEnded()
	if held {
		if !ob.composerDragging {
			ob.composerDragging = true
			ob.composerDragMoved = false
			ob.composerDragH = currentH()
		}
		if dy != 0 {
			ob.composerDragMoved = true
			ob.composerDragH -= dy
			p.OneBotComposerHeight = clamp(ob.composerDragH)
		}
		c.After(0)
	}
	if ended || (!held && ob.composerDragging) {
		moved := ob.composerDragMoved
		ob.composerDragging = false
		ob.composerDragMoved = false
		if moved {
			ob.host.savePrefs()
		}
	}
	switch {
	case grip.DoubleClicked() || grip.Shortcut(0, ui.KeyEnter):
		if p.OneBotComposerHeight != 0 {
			p.OneBotComposerHeight = 0
			ob.host.savePrefs()
		}
		ob.composerDragging = false
		ob.composerDragMoved = false
	case grip.Shortcut(0, ui.KeyUp):
		p.OneBotComposerHeight = clamp(currentH() + oneBotComposerKeyStep)
		ob.host.savePrefs()
	case grip.Shortcut(0, ui.KeyDown):
		p.OneBotComposerHeight = clamp(currentH() - oneBotComposerKeyStep)
		ob.host.savePrefs()
	}
}
