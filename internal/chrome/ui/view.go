package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	n "github.com/egoist/mygo/ui"
	"slices"
	"sync"
	"time"
)

// A window owns one frame loop. It sleeps between events, timers and changes
// posted to the window. Only structural changes update a container's For.
type Context struct {
	*n.Context
	root, parent          *node
	nextKey               any
	view                  func(*Context)
	loop                  *n.FrameLoop
	running, again, dirty bool
	clock                 func() time.Time
	theme                 *Theme
	light, dark           *Theme
	after                 time.Duration
	cancel                func()
	pointer               Point
	inside                bool
	generation            uint64
}
type chord struct {
	mods    Modifiers
	key     Key
	overlay bool
}
type identity struct {
	key   any
	kind  string
	index int
}
type node struct {
	c              *Context
	parentNode     *node
	id             identity
	el             n.Element
	makeElement    func() n.Element
	setup          []func(n.Element)
	children, next []*node
	rows           *n.Signal[[]*node]
	counts         map[identity]int
	byID           map[identity]*node
	locals         map[any]any
	attrs, last    []s.Attr
	look           n.Signal[uint64]
	text           n.Signal[string]
	description    n.Signal[string]
	picture        n.Signal[ImageSource]
	icon           n.Signal[*SVG]
	theme          *Theme
	themed         n.Signal[*Theme]
	rich           n.Signal[[]n.Span]
	onSync         func()
	input
	controls
}
type Element struct{ *node }
type Handle struct{ elem Element }

func (e Element) Bind(h *Handle) Element { h.elem = e; return e }
func (e Element) Valid() bool            { return e.node != nil && (e.el.Valid() || e.makeElement != nil) }

// Mounted reports whether the native control is ready to read this frame.
func (e Element) Mounted() bool { return e.node != nil && e.el.Valid() }

func (c *Context) movePointer(x, y float32) {
	c.pointer = Point{X: x, Y: y}
	c.inside = true
	c.request()
}
func (c *Context) Key(k any) *Context       { c.nextKey = k; return c }
func (c *Context) Root() Element            { return Element{c.root} }
func (c *Context) Size() (float32, float32) { z := c.Context.Size().Peek(); return z.Width, z.Height }
func (c *Context) TitleBar() TitleBar       { return c.Context.TitleBar().Peek() }
func (c *Context) WindowHidden() bool       { return c.Context.WindowHidden().Peek() }

// The application derives its colors and type scale from the desktop on
// every refresh. Never use the last derived theme as the next input.
func (c *Context) systemDark() bool {
	t := c.Context.Theme()
	if c.dark != nil {
		return t == c.dark
	}
	return t.Dark
}
func (c *Context) Theme() *Theme {
	if c.theme != nil {
		return c.theme
	}
	if c.dark == nil {
		return c.Context.Theme()
	}
	if c.systemDark() {
		return n.DarkTheme().WithPreferences(c.Preferences())
	}
	return n.LightTheme().WithPreferences(c.Preferences())
}
func (c *Context) SetTheme(t *Theme) {
	c.theme = t
	// MyGo treats a new pointer as a theme change. Reapplying identical
	// colors restarts transitions inside Themed from the window palette.
	if current := c.Context.Theme(); c.dark != nil && t != nil && *t == *current {
		c.theme = current
		return
	}
	if c.systemDark() {
		c.light, c.dark = n.LightTheme(), t
	} else {
		c.light, c.dark = t, n.DarkTheme()
	}
	c.Context.SetThemes(c.light, c.dark)
}
func (c *Context) Invalidate() { c.Post(c.request) }
func (c *Context) Now() time.Time {
	if c.clock != nil {
		return c.clock()
	}
	return c.Context.Now()
}
func (c *Context) AnimationFrame() { c.again = true }
func (c *Context) After(d time.Duration) {
	if d <= 0 {
		c.request()
	} else if c.after == 0 || d < c.after {
		c.after = d
	}
}
func (c *Context) request() {
	if c.running {
		c.again = true
		c.dirty = true
	} else if c.loop != nil {
		c.loop.Start()
	}
}
func (c *Context) Shortcut(m Modifiers, k Key) bool {
	if c.parent != c.root && c.parent != nil && c.parent.id.kind != "overlay" {
		for p := c.parent; p != nil; p = p.parentNode {
			if p.id.kind == "overlay" {
				return (Element{c.parent}).OverlayShortcut(m, k)
			}
		}
	}
	return c.Root().Shortcut(m, k)
}
func (c *Context) add(kind string, makeElement func() n.Element) Element {
	p := c.parent
	id := identity{key: c.nextKey, kind: kind}
	c.nextKey = nil
	if p.counts == nil {
		p.counts = make(map[identity]int)
	}
	index := p.counts[id]
	p.counts[id]++
	id.index = index
	w := p.byID[id]
	if w == nil {
		w = &node{c: c, id: id, parentNode: p}
	}
	w.makeElement = makeElement
	w.begin()
	if p.id.kind == "overlay" {
		el := Element{w}
		el.Hovered()
		el.listen(1<<22, func(x n.Element) { x.OnPointerMove(func(px, py float32) { c.movePointer(x.LocalToWindow(px, py)) }) })
	}
	p.next = append(p.next, w)
	return Element{w}
}
func (w *node) begin() {
	w.label = ""
	w.frameFlags = 0
	w.draw, w.over = nil, nil
	clear(w.counts)
	w.next = w.next[:0]
	w.attrs = w.attrs[:0]

}
func (w *node) finish() {
	for _, child := range w.next {
		child.finish()
	}
	if w.styles != nil {
		w.styles.flush()
	}
	if !slices.Equal(w.children, w.next) {
		w.children, w.next = w.next, w.children
		clear(w.next)
		if w.byID == nil {
			w.byID = make(map[identity]*node)
		}
		clear(w.byID)
		for _, child := range w.children {
			w.byID[child.id] = child
		}
		if w.rows != nil {
			w.rows.Set(slices.Clone(w.children))
			w.c.request()
		}
	}
	if w.el.Valid() {
		removed := w.prevFlags &^ w.frameFlags
		if removed&1 != 0 {
			w.el.Hidden(false)
		}
		if removed&2 != 0 {
			w.el.IgnoreInput(false)
		}
		if removed&4 != 0 {
			w.el.Disabled(false)
		}
		if removed&8 != 0 {
			w.el.PassThrough(false)
		}
		if removed&16 != 0 {
			w.el.AccessHidden(false)
		}
		if removed&32 != 0 {
			w.el.Checked(false)
		}
		if removed&64 != 0 {
			w.el.AccessSelected(false)
		}
		if removed&128 != 0 {
			w.el.Draw(nil)
		}
		if removed&256 != 0 {
			w.el.DrawOver(nil)
		}
		if removed&512 != 0 {
			w.el.Tooltip("")
		}
		if removed&1024 != 0 {
			w.el.Label("")
		}
		if removed&2048 != 0 {
			w.description.Set("")
		}
		if !slices.Equal(w.last, w.attrs) {
			w.last = append(w.last[:0], w.attrs...)
			w.look.Set(w.c.generation)
		}
		if w.onSync != nil {
			w.onSync()
		}
	}
	if w.list != nil {
		w.list.flush()
	}
	if w.click || w.submitted || w.changed || w.ended || w.double || w.drop != nil || w.outside || w.left || len(w.files) > 0 {
		w.c.request()
	}
	w.prevFlags = w.frameFlags
	w.resetEvents()
}
func (w *node) mount() {
	if w.layer != nil {
		w.layer(w)
		return
	}
	if w.anchor != nil {
		if w.place.Offset == 0 {
			w.place.Offset = 6
		}
		n.AttachTo(w.anchor.el, w.place, func(el n.Element) { w.el = el; w.bind() })
		return
	}
	w.el = w.makeElement()
	w.bind()
}
func (w *node) bind() {
	// Native layers have their own hover chain. A panel sliding under a
	// stationary pointer leaves the content root without leaving the window.
	if w == w.c.root || w.layer != nil || w.anchor != nil {
		w.el.OnHover(func(on bool) {
			w.hover, w.c.inside = on, on
			w.c.request()
		}).OnPointerMove(func(x, y float32) { w.c.movePointer(w.el.LocalToWindow(x, y)) })
	}
	w.last = append(w.last[:0], w.attrs...)
	w.el.Style(s.Dynamic(func() s.Attr { w.look.Get(); return s.Of(w.last...) }))
	for _, f := range w.setup {
		f(w.el)
	}
	w.setup = nil
	if w.onSync != nil {
		w.onSync()
	}
	if w.container {
		w.mountChildren()
	}
	n.OnCleanup(func() { w.makeElement = nil; w.rows = nil })
}
func (w *node) mountChildren() {
	w.rows = n.NewSignalFunc(slices.Clone(w.children), slices.Equal[[]*node])
	w.el.Children(func() {
		n.For(w.rows, func(x *node) *node { return x }, func(x *node) { x.mount() })
	})
}
func (e Element) once(f func(n.Element)) Element {
	if !e.el.Valid() {
		e.setup = append(e.setup, f)
	}
	return e
}
func (e Element) apply(f func(n.Element)) Element {
	if e.el.Valid() {
		f(e.el)
	} else {
		e.setup = append(e.setup, f)
	}
	return e
}
func (e Element) Children(fn func()) Element {
	if !e.container {
		e.container = true
		if e.el.Valid() {
			e.mountChildren()
		}
	}
	c := e.c
	prev, theme := c.parent, c.theme
	c.parent = e.node
	if e.theme != nil {
		c.theme = e.theme
	}
	defer func() { c.parent, c.theme = prev, theme }()
	fn()
	return e
}
func Local[T any](e Element, key any, init func() T) *T {
	if e.locals == nil {
		e.locals = map[any]any{}
	}
	if p, ok := e.locals[key].(*T); ok {
		return p
	}
	value := init()
	e.locals[key] = &value
	return &value
}

var windows sync.Map

// Refresh runs on the window thread at the end of an application update.
func Refresh() {
	if c, ok := windows.Load(n.Current()); ok {
		c.(*Context).request()
	}
}
func View(view func(*Context)) *Content { return n.View(func() { mount(view) }) }
func mount(view func(*Context)) *Context {
	c := &Context{Context: n.Current(), view: view}
	windows.Store(c.Context, c)
	n.OnCleanup(func() {
		windows.Delete(c.Context)
		if c.cancel != nil {
			c.cancel()
		}
	})
	c.root = &node{c: c, el: c.Context.Root()}
	c.root.container = true
	c.root.bind()
	c.root.el.ObserveInput(func(v n.InputEvent) {
		if v.Kind == n.InputText || v.Kind == n.InputCompose || v.Kind == n.InputCommand {
			c.request()
		}
	})
	c.loop = n.OnFrame(func(f n.Frame) bool { return n.Untrack(func() bool { c.run(); return c.again }) })
	n.Watch(c.systemDark, func(_, _ bool) { c.request() })
	n.Watch(func() bool { return c.Preferences().ReduceMotion }, func(_, _ bool) { c.request() })
	n.Watch(c.Context.Size().Get, func(_, _ n.Size) { c.request() })
	n.Watch(c.Context.WindowHidden().Get, func(_, _ bool) { c.request() })
	n.Watch(c.Context.TitleBar().Get, func(_, _ TitleBar) { c.request() })
	return c
}
func (c *Context) run() {
	c.running = true
	c.again = false
	c.dirty = false
	c.generation++
	defer func() { c.running = false }()
	c.theme = nil
	c.parent = c.root
	c.nextKey = nil
	c.after = 0
	c.root.begin()
	c.view(c)
	c.root.finish()
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	if c.clock == nil && c.after > 0 {
		c.cancel = c.Context.After(c.after, c.request)
	}
}

type Services struct{ c *Context }

func (c *Context) Services() Services { return Services{c} }
func (v Services) Invalidate() {
	if v.c != nil {
		v.c.Invalidate()
	}
}
func (v Services) ClipboardFormats() []transfer.Format {
	if v.c == nil {
		return nil
	}
	return v.c.Clipboard().Formats()
}
func (v Services) ReadClipboard() string {
	if v.c == nil {
		return ""
	}
	return v.c.Clipboard().Text()
}
func (v Services) ReadClipboardData(f ...transfer.Format) transfer.Data {
	if v.c == nil {
		return transfer.Data{}
	}
	return v.c.Clipboard().Data(f...)
}
func (v Services) WriteClipboard(t string) {
	if v.c != nil {
		v.c.Clipboard().SetText(t)
	}
}
func (v Services) WriteClipboardData(d transfer.Data) {
	if v.c != nil {
		v.c.Clipboard().SetData(d)
	}
}
