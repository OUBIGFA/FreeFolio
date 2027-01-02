package ui

import (
	n "github.com/egoist/mygo/ui"
	"time"
)

type InputKind = n.InputKind

const (
	InputKeyDown               = n.InputKeyDown
	InputKeyUp                 = n.InputKeyUp
	InputPointerDown           = n.InputPointerDown
	InputPointerUp             = n.InputPointerUp
	InputCommand               = n.InputCommand
	InputPointerMove InputKind = 100 + iota
	InputScroll
	InputSelect
	InputZoom
)

type InputEvent struct {
	Kind              InputKind
	Key, PhysicalKey  Key
	Code              n.KeyCode
	Mods              Modifiers
	Repeat            bool
	Text              string
	Caret             int
	X, Y              float32
	Button, Clicks    int
	Canceled          bool
	Pointer           n.PointerType
	Pressure, DX, DY  float32
	Precise, Momentum bool
	Scale, Rotation   float32
	Start, End        int
	Time              time.Time
}
type input struct {
	hover, pressed, down, dragging, filesOver, wantsFocus bool
	client                                                TextInputClient
	button                                                int
	mods                                                  Modifiers
	lastPoint                                             Point
	lastTime                                              time.Time
	velocity                                              Point
	movedX, movedY                                        bool
	events
	flags          uint64
	shortcuts      map[chord]*shortcutBinding
	handler        func(InputEvent) bool
	observe        func(InputEvent)
	drops, overs   map[any]bool
	drag, dragOver any
}
type events struct {
	click, double, canceled, outside, left, submitted, changed, dismissed, ended bool
	delta                                                                        Point
	files                                                                        []string
	drop                                                                         any
}

func (w *node) resetEvents() {
	w.events = events{}
	for _, binding := range w.shortcuts {
		if binding.fired {
			w.c.request()
			binding.fired = false
		}
		if binding.enabled != nil {
			binding.enabled.Set(binding.frame == w.c.generation)
		}
	}
}
func (e Element) listen(flag uint64, bind func(n.Element)) {
	if e.flags&flag == 0 {
		e.flags |= flag
		e.apply(bind)
	}
}
func (e Element) Clicked() bool {
	e.listen(1, func(x n.Element) {
		if e.field != nil || e.area != nil {
			x.OnPointer(func(p n.PointerEvent) {
				if p.Button != 0 {
					return
				}
				switch p.Kind {
				case n.PointerPress:
					e.mods = p.Mods
				case n.PointerRelease:
					if r := x.LayoutBounds(); p.X >= 0 && p.Y >= 0 && p.X < r.W && p.Y < r.H {
						e.click = true
						e.c.request()
					}
				}
			})
		} else {
			x.OnClick(func() { e.click = true; e.mods = e.c.Modifiers(); e.c.request() })
		}
	})
	return e.click
}
func (e Element) ClickModifiers() Modifiers { return e.mods }
func (e Element) DoubleClicked() bool       { e.pointer(); return e.double }
func (e Element) HitTest(fn func(x, y float32, r Rect) bool) Element {
	return e.apply(func(el n.Element) { el.HitTest(fn) })
}
func (e Element) Hovered() bool {
	e.listen(2, func(x n.Element) { x.OnHover(func(on bool) { e.hover = on; e.c.request() }) })
	return e.hover
}
func (e Element) Pressed() bool {
	e.listen(4, func(x n.Element) { x.OnPress(func(on bool) { e.pressed = on; e.c.request() }) })
	// A drag may already be in progress when the first OnPress is installed.
	return e.pressed || e.down && e.button == 0
}
func (e Element) PressedOutside() bool {
	e.listen(8, func(x n.Element) {
		x.OnPressOutside(func() {
			if !e.c.PopoverMenuOpen() {
				e.outside = true
				e.c.request()
			}
		})
	})
	return e.outside
}
func (e Element) PressCanceled() bool        { e.pointer(); return e.canceled }
func (e Element) PressedButton() (int, bool) { e.pointer(); return e.button, e.down }
func (e Element) PointerPosition() (float32, float32, bool) {
	if e.node == e.c.root {
		return e.c.pointer.X, e.c.pointer.Y, e.c.inside
	}
	e.Hovered()
	e.listen(16, func(el n.Element) { el.OnPointerMove(func(x, y float32) { e.c.movePointer(el.LocalToWindow(x, y)) }) })
	x, y, ok := e.el.WindowToLocal(e.c.pointer.X, e.c.pointer.Y)
	r := e.LayoutBounds()
	return x, y, ok && e.c.inside && x >= 0 && y >= 0 && x < r.W && y < r.H
}
func (e Element) Dragged() (float32, float32, bool) {
	e.pointer()
	// Move and release can arrive in the same frame. Deliver that last
	// delta to the resize handle before it commits the drag.
	if e.button == 0 && (e.down || e.ended && e.delta != (Point{})) {
		return e.delta.X, e.delta.Y, true
	}
	return 0, 0, false
}

// DividerDrag starts only after motion across the divider. A stationary
// press (including a double click) must not commit the displayed size.
func (e Element) DividerDrag(horizontal bool) (delta float32, dragging bool) {
	dx, dy, held := e.Dragged()
	if horizontal {
		return dy, held && e.movedY
	}
	return dx, held && e.movedX
}

func (e Element) DragEnded() (float32, float32, bool) {
	e.pointer()
	return e.velocity.X, e.velocity.Y, e.ended
}
func (e Element) pointer() {
	e.listen(32, func(x n.Element) {
		x.OnPointer(func(p n.PointerEvent) {
			now := e.c.Now()
			e.c.movePointer(p.Window.X, p.Window.Y)
			ev := InputEvent{X: p.X, Y: p.Y, Button: p.Button, Clicks: p.Clicks, Pointer: p.Pointer, Pressure: p.Pressure, Mods: p.Mods, Time: now}
			switch p.Kind {
			case n.PointerPress:
				e.down = true
				e.button = p.Button
				e.mods = p.Mods
				e.movedX, e.movedY = false, false
				e.velocity = Point{}
				e.double = p.Button == 0 && p.Clicks == 2
				ev.Kind = InputPointerDown
			case n.PointerMove:
				ev.Kind = InputPointerMove
				if e.down {
					px, py, _ := x.WindowToLocal(e.lastPoint.X, e.lastPoint.Y)
					dx, dy := p.X-px, p.Y-py
					e.delta.X += dx
					e.delta.Y += dy
					e.movedX = e.movedX || dx != 0
					e.movedY = e.movedY || dy != 0
					if elapsed := float32(now.Sub(e.lastTime).Seconds()); elapsed > 0 {
						e.velocity = Point{X: dx / elapsed, Y: dy / elapsed}
					}
				}
			case n.PointerCancel, n.PointerRelease:
				e.down = false
				e.canceled = p.Kind == n.PointerCancel
				e.ended = e.button == 0 && (e.movedX || e.movedY) && !e.canceled
				ev.Kind = InputPointerUp
				ev.Canceled = e.canceled
			}
			e.lastPoint = p.Window
			e.lastTime = now
			if e.handler != nil {
				e.handler(ev)
			}
			e.c.request()
		})
	})
}
func (e Element) HandleInput(f func(InputEvent) bool) Element {
	e.handler = f
	e.pointer()
	e.listen(64, func(x n.Element) {
		dispatch := func(v InputEvent) bool { v.Time = e.c.Now(); e.c.request(); return e.handler(v) }
		key := func(k n.KeyEvent, kind InputKind) bool {
			return dispatch(InputEvent{Kind: kind, Key: k.Key, PhysicalKey: k.Physical, Code: k.Code, Mods: k.Mods, Repeat: k.Repeat})
		}
		x.OnMenuPress(func(at Point) {
			if px, py, ok := x.WindowToLocal(at.X, at.Y); ok {
				e.c.movePointer(at.X, at.Y)
				dispatch(InputEvent{Kind: InputPointerDown, X: px, Y: py, Button: 1, Clicks: 1, Mods: e.c.Modifiers()})
			}
		})
		x.OnKey(func(k n.KeyEvent) bool { return key(k, InputKeyDown) }).OnKeyUp(func(k n.KeyEvent) bool { return key(k, InputKeyUp) })
		x.OnScroll(func(v n.ScrollEvent) bool {
			dx, dy := v.Distance()
			return dispatch(InputEvent{Kind: InputScroll, X: v.X, Y: v.Y, DX: dx, DY: dy, Precise: v.Precise, Momentum: v.Momentum, Mods: v.Mods})
		})
		x.OnPinch(func(v n.Pinch) {
			dispatch(InputEvent{Kind: InputZoom, X: v.X, Y: v.Y, Scale: v.Scale, Rotation: v.Rotation})
		})
		x.OnPointerMove(func(x, y float32) {
			if !e.down {
				e.c.movePointer(e.el.LocalToWindow(x, y))
				dispatch(InputEvent{Kind: InputPointerMove, X: x, Y: y, Mods: e.c.Modifiers()})
			}
		})
	})
	return e
}
func (e Element) ObserveInput(f func(InputEvent)) Element {
	e.observe = f
	e.listen(128, func(x n.Element) {
		x.ObserveInput(func(v n.InputEvent) {
			e.observe(InputEvent{Kind: v.Kind, Key: v.Key, PhysicalKey: v.Physical, Code: v.Code, Mods: v.Mods, Repeat: v.Repeat, Text: v.Text, Caret: v.Caret, X: v.X, Y: v.Y, Button: v.Button, Clicks: v.Clicks, Pointer: v.Pointer, Pressure: v.Pressure, Canceled: v.Canceled, Time: e.c.Now()})
			e.c.request()
		})
	})
	return e
}
func (e Element) HandleTextInput(client TextInputClient) Element {
	if e.client != client {
		e.client = client
		e.apply(func(x n.Element) { x.TextInputClient(client) })
	}
	return e
}

// Only shortcuts declared by the current view may consume a key. Window
// and overlay registrations live until their watch is cleaned up. OnKey
// handlers instead leave inactive keys to the focused control.
type shortcutBinding struct {
	frame   uint64
	fired   bool
	enabled *n.Signal[bool]
}

func (e Element) shortcut(m Modifiers, k Key, overlay bool) bool {
	if e.shortcuts == nil {
		e.shortcuts = map[chord]*shortcutBinding{}
	}
	key := chord{m, k, overlay}
	b := e.shortcuts[key]
	if b == nil {
		b = &shortcutBinding{}
		e.shortcuts[key] = b
		e.apply(func(x n.Element) {
			fn := func() { b.fired = true; e.c.request() }
			if overlay || e.node == e.c.root {
				b.enabled = n.NewSignal(true)
				n.Watch(b.enabled.Get, func(on, _ bool) {
					if !on {
						return
					}
					if overlay {
						x.OverlayShortcut(m, k, fn)
					} else {
						x.Children(func() { n.Shortcut(m, k, fn) })
					}
				})
				return
			}
			// As in MyGo's OnShortcut, leave character keys to a nested
			// text field. A function or navigation key can still bubble up.
			typing := m & ^n.Shift == 0 || n.Cmd == n.Super && m & ^n.Shift == n.Alt
			typing = typing && (k == n.KeyUnknown || k == n.KeySpace || k >= n.KeyMinus && k <= n.KeyBackquote ||
				k >= n.Key0 && k <= n.Key9 || k >= n.KeyA && k <= n.KeyZ)
			x.OnKey(func(ev n.KeyEvent) bool {
				if ev.Key != k || ev.Mods != m || b.frame != e.c.generation {
					return false
				}
				if typing && !x.Focused() && e.c.FocusTakesText() {
					return false
				}
				fn()
				return true
			})
		})
	}
	b.frame = e.c.generation
	return b.fired
}
func (e Element) Shortcut(m Modifiers, k Key) bool        { return e.shortcut(m, k, false) }
func (e Element) OverlayShortcut(m Modifiers, k Key) bool { return e.shortcut(m, k, true) }
func (e Element) Dragging() bool {
	e.listen(256, func(x n.Element) { x.OnDragging(func(on bool) { e.dragging = on; e.c.request() }) })
	return e.dragging
}
func (e Element) Drag(v any) Element {
	e.drag = v
	e.listen(512, func(x n.Element) { x.DragFrom(func() any { return e.drag }) })
	return e
}
func Drop[T any](e Element) (T, bool) {
	if e.drops == nil {
		e.drops = map[any]bool{}
	}
	key := (*T)(nil)
	if !e.drops[key] {
		e.drops[key] = true
		e.apply(func(x n.Element) {
			x.OnDragMove(func(v T, p Point) { e.c.movePointer(p.X, p.Y) })
			x.OnDrop(func(v T, p Point) { e.drop = v; e.c.movePointer(p.X, p.Y) })
		})
	}
	v, ok := e.drop.(T)
	return v, ok
}
func DragOver[T any](e Element) (T, bool) {
	if e.overs == nil {
		e.overs = map[any]bool{}
	}
	key := (*T)(nil)
	if !e.overs[key] {
		e.overs[key] = true
		e.apply(func(x n.Element) {
			x.OnDragMove(func(v T, p Point) { e.c.movePointer(p.X, p.Y) }).OnDragOver(func(v T, on bool) {
				if on {
					e.dragOver = v
				} else {
					e.dragOver = nil
				}
				e.c.request()
			})
		})
	}
	v, ok := e.dragOver.(T)
	return v, ok
}
func (e Element) DroppedFiles() []string {
	e.listen(4096, func(x n.Element) { x.OnFileDrop(func(f []string) { e.files = f; e.c.request() }) })
	return e.files
}
func (e Element) FileDragOver() bool {
	e.listen(8192, func(x n.Element) {
		x.OnFileDragMove(func(p Point) { e.c.movePointer(p.X, p.Y) }).OnFileDragOver(func(b bool) { e.filesOver = b; e.c.request() })
	})
	return e.filesOver
}
func (e Element) focusEvents() {
	e.listen(16384, func(x n.Element) { x.OnFocus(func(bool) { e.c.request() }) })
}
func (e Element) Focused() bool {
	if e.node == nil {
		return false
	}
	e.focusEvents()
	return e.wantsFocus || e.el.Focused()
}
func (e Element) FocusVisible() bool { e.focusEvents(); return e.el.FocusVisible() }
func (e Element) FocusWithin() bool {
	if e.node == nil {
		return false
	}
	e.focusEvents()
	return e.el.FocusWithin()
}
func (e Element) FocusLeft() bool {
	e.listen(32768, func(x n.Element) { x.OnFocusLeave(func() { e.left = true; e.c.request() }) })
	return e.left
}
func (e Element) Focus(opts ...FocusOptions) Element {
	e.wantsFocus = true
	return e.apply(func(x n.Element) {
		e.wantsFocus = false
		if !x.Focused() {
			x.Focus(opts...)
		}
	})
}
func (e Element) AutoFocus(opts ...FocusOptions) Element {
	return e.once(func(x n.Element) { x.AutoFocus(opts...) })
}
func (e Element) LabelledBy(label Element) Element {
	return e.apply(func(x n.Element) { x.LabelledBy(label.el) })
}
func (e Element) Bounds() Rect {
	if e.node == nil {
		return Rect{}
	}
	return e.el.Bounds()
}
func (e Element) LayoutBounds() Rect {
	if e.node == nil {
		return Rect{}
	}
	return e.el.LayoutBounds()
}
func (e Element) InView() bool {
	if !e.el.Valid() {
		return false
	}
	return e.el.Shown().W > 0 && e.el.Shown().H > 0
}
func (e Element) Truncated() bool {
	if !e.el.Valid() {
		return false
	}
	if e.id.kind == "text" || e.id.kind == "rich" || e.id.kind == "paragraph" || len(e.children) == 0 {
		return e.el.Truncated().Peek()
	}
	for _, ch := range e.children {
		if (Element{ch}).Truncated() {
			return true
		}
	}
	return false
}
func (e Element) Dismissed() bool { return e.dismissed }
func (e Element) ScrollIntoView(o ...ScrollIntoViewOptions) Element {
	var v ScrollIntoViewOptions
	if len(o) > 0 {
		v = o[0]
	}
	return e.apply(func(x n.Element) {
		x.ScrollIntoView(v)
		if !e.c.running {
			e.c.request()
		}
	})
}
