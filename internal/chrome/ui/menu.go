package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
)

type PopoverMenuOptions struct{ Panel, Item func(Element) }
type PopoverMenuButtonOptions struct {
	At, Self    Anchor
	Open        *bool
	Panel, Item func(Element)
}
type menuState struct {
	build  func(*Menu)
	chosen menuChoice
	opts   PopoverMenuOptions
}
type menuChoice struct {
	seq   int
	label string
}
type menuRun struct {
	next       int
	chosen     menuChoice
	selectItem func(menuChoice)
}
type Menu struct {
	native   *n.Menu
	run      *menuRun
	items    []*MenuItem
	maxWidth float32
}

func (m *Menu) track(item *n.MenuItem, label string) *MenuItem {
	i := &MenuItem{native: item, label: label}
	m.items = append(m.items, i)
	return i
}

type MenuItem struct {
	native                    *n.MenuItem
	chosen, mark              bool
	label, shortcut, subtitle string
	sub                       *Menu
}

func (m *Menu) MaxWidth(w float32) *Menu {
	if m.native != nil {
		m.maxWidth = w
		m.native.MaxWidth(w)
	}
	return m
}
func (m *Menu) Separator() {
	if m.native != nil {
		m.native.Separator()
	}
}
func (m *Menu) Item(label string) *MenuItem {
	if m.run == nil {
		m.run = &menuRun{}
	}
	m.run.next++
	id := menuChoice{m.run.next, label}
	if m.native == nil {
		return &MenuItem{chosen: m.run.chosen == id}
	}
	item := m.native.Item(label)
	item.OnClick(func() { m.run.selectItem(id) })
	return m.track(item, label)
}
func (m *Menu) Submenu(label string, fn func(*Menu)) *MenuItem {
	if m.native == nil {
		fn(&Menu{run: m.run})
		return &MenuItem{}
	}
	child := &Menu{run: m.run, maxWidth: m.maxWidth}
	item := m.track(m.native.Submenu(label, func(sub *n.Menu) { child.native = sub; fn(child) }), label)
	item.sub = child
	return item
}
func (i *MenuItem) Chosen() bool { return i.chosen }
func (i *MenuItem) Disabled(b bool) *MenuItem {
	if b {
		i.chosen = false
	}
	if i.native != nil {
		i.native.Disabled(b)
	}
	return i
}
func (i *MenuItem) Radio(b bool) *MenuItem {
	if i.native != nil {
		i.mark = true
		i.native.Radio(b)
	}
	return i
}
func (i *MenuItem) Checked(b bool) *MenuItem {
	if i.native != nil {
		i.mark = true
		i.native.Checked(b)
	}
	return i
}
func (i *MenuItem) Subtitle(v string) *MenuItem {
	if i.native != nil {
		i.subtitle = v
		i.native.Subtitle(v)
	}
	return i
}
func (i *MenuItem) Tooltip(v string) *MenuItem {
	if i.native != nil {
		i.native.Tooltip(v)
	}
	return i
}
func (i *MenuItem) Danger() *MenuItem {
	if i.native != nil {
		i.native.Danger()
	}
	return i
}
func (i *MenuItem) Shortcut(m Modifiers, k Key) *MenuItem {
	if i.native != nil {
		i.shortcut = n.ShortcutText(m, k)
		i.native.Shortcut(m, k)
	}
	return i
}
func (e Element) menuBuild(fn func(*Menu)) {
	e.menu.build = fn
	if id := e.menu.chosen; id.seq != 0 {
		e.menu.chosen = menuChoice{}
		fn(&Menu{run: &menuRun{chosen: id}})
		e.c.request()
	}
}
func (e Element) nativeMenu(m *n.Menu) {
	if st := e.menu.opts; st.Panel != nil {
		m.Style(e.menuStyle(st.Panel))
		if st.Item != nil {
			m.ItemStyle(e.menuStyle(st.Item))
		}
	}
	x := e.c.pointer.X
	if e.flags&(1<<21) != 0 {
		x = e.Bounds().Center().X
	}
	width, _ := e.c.Size()
	root := &Menu{native: m, run: &menuRun{selectItem: func(id menuChoice) { e.menu.chosen = id; e.c.request() }}}
	e.menu.build(root)
	root.place(e.c, x, width, 0, 0)
}

// Measure only menus with children. Native menu rows have eight pixels
// on each side, a five-pixel panel inset and an optional mark column.
func (m *Menu) measure(c *Context) float32 {
	text := func(label string) float32 { return c.ShapeText(label, s.Attr{}, 0).Width }
	var w, marks float32
	for _, i := range m.items {
		row := text(i.label)
		if i.subtitle != "" {
			row = max(row, c.ShapeText(i.subtitle, s.FontSize(c.Theme().FontSize-1), 0).Width)
		}
		if i.mark {
			marks = 20
		}
		if i.shortcut != "" {
			row += 8 + text(i.shortcut)
		}
		if i.sub != nil {
			row += 8 + text("›")
		}
		w = max(w, row)
	}
	w += 26 + marks
	if m.maxWidth > 0 {
		w = min(w, m.maxWidth)
	}
	return w
}

// The native submenu opens two pixels past the row, three pixels inside
// the panel. Leave five pixels and keep cascading away from ancestors.
func (m *Menu) place(c *Context, x, width, dir, w float32) {
	for _, item := range m.items {
		sub := item.sub
		if sub == nil {
			continue
		}
		if dir == 0 {
			w = m.measure(c)
			if x+w > width-4 {
				x -= w
			}
			dir = 1
			if x > width-x-w {
				dir = -1
			}
		}
		subWidth := sub.measure(c)
		left, right := x-1, width-x-w-1
		native := float32(1)
		if right < subWidth && left > right {
			native = -1
		}
		side := dir
		if side < 0 && left < subWidth+8 || side > 0 && right < subWidth+8 {
			side = native
		}
		dx := 8 * side
		if side != native {
			dx = (w + 2 + subWidth) * side
		}
		// MyGo positions the layer root itself, so an inset cannot move it.
		// Lay each row out at its final X and cancel the panel transform on
		// the row. This keeps hit bounds and clears the transform for text.
		sub.native.Style(s.Translate(dx, 0))
		sub.native.ItemStyle(s.Left(dx), s.Translate(-dx, 0))
		next := x + w + 5
		if side < 0 {
			next = x - subWidth - 5
		}
		sub.place(c, next, width, side, subWidth)
	}
}
func (e Element) menuStyle(fn func(Element)) s.Attr {
	panel := Element{&node{c: e.c}}
	if fn != nil {
		fn(panel)
	}
	return s.Of(panel.attrs...)
}
func (e Element) ContextMenu(fn func(*Menu)) Element {
	e.menuBuild(fn)
	e.listen(1<<19, func(x n.Element) { x.ContextMenu(e.nativeMenu) })
	return e
}
func (e Element) PopoverMenu(fn func(*Menu), opts ...PopoverMenuOptions) Element {
	if len(opts) > 0 {
		e.menu.opts = opts[0]
	}
	e.menuBuild(fn)
	e.listen(1<<20, func(x n.Element) { x.PopoverMenu(e.nativeMenu) })
	return e
}
func (e Element) PopoverMenuButton(fn func(*Menu), opts ...PopoverMenuButtonOptions) Element {
	var o PopoverMenuButtonOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	e.menu.opts = PopoverMenuOptions{o.Panel, o.Item}
	e.menuBuild(fn)
	var open *n.Signal[bool]
	if o.Open != nil {
		open = bind(e, "menu", o.Open)
	}
	e.listen(1<<21, func(x n.Element) {
		opt := n.PopoverMenuButtonOptions{Open: open}
		if o.At != 0 || o.Self != 0 {
			opt.Placement = placement(o.At, o.Self)
		}
		opt.Placement.Offset = 6
		x.PopoverMenuButton(e.nativeMenu, opt)
	})
	return e
}

// OffsetLayer keeps the panel's own opaque background and text together
// when the native popup anchor needs a visual offset. MyGo rasterizes a
// cached layer before translating it, retaining subpixel text at rest.
func (e Element) OffsetLayer(dx, dy float32) Element {
	return e.once(func(el n.Element) { el.Cache() }).Translate(dx, dy)
}

func Overlay(c *Context, fn func()) {
	e := c.add("overlay", nil)
	e.layer = func(w *node) {
		n.Overlay(func() {
			w.el = n.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).PassThrough(true)
			w.bind()
		})
	}
	e.Children(fn)
}
func PopoverBase(c *Context, anchor Element, open *bool, fn func(Element)) Element {
	e := c.add("popover", nil)
	e.place = n.Placement{Side: n.SideBottom, Offset: 6}
	e.container = true
	sig := bind(e, "open", open)
	e.dismissed = e.changed && !*open
	if *open {
		e.Children(func() { fn(e) })
	}
	e.layer = func(w *node) {
		n.PopoverBase(anchor.el, sig, func(panel n.Element) { w.el = panel; w.bind() }, w.place)
		n.Watch(sig.Get, func(_, _ bool) { c.request() })
	}
	return e
}
func TooltipBase(c *Context, anchor Element, fn func(Element)) Element {
	e := c.add("tip", nil)
	e.layer = func(w *node) {
		n.TooltipBase(anchor.el, " ", func(tip n.Element) { w.el = tip; w.bind() })
		if w.place.Side != 0 {
			anchor.el.TooltipPlacement(w.place)
		}
	}
	e.Children(func() { fn(e) })
	return e
}

type SelectParts[T comparable] struct {
	Trigger Element
	native  *n.SelectParts[T]
}

func SelectBase[T comparable](c *Context, v *T) *SelectParts[T] {
	e := c.add("select", nil)
	sig := bind(e, "value", v)
	parts := Local(e, "select", func() SelectParts[T] { return SelectParts[T]{Trigger: e} })
	e.makeElement = func() n.Element {
		parts.native = n.SelectBase(sig)
		n.Watch(parts.native.Open, func(_, _ bool) { c.request() })
		return parts.native.Trigger
	}
	return parts
}
func (p *SelectParts[T]) Item(v T) Element {
	return p.Trigger.c.Key(v).add("option", func() n.Element { return p.native.Item(v) })
}

// A picker needs its options during the native open callback, before
// MyGo looks up the selected item and moves keyboard focus to it.
func (w *node) openPanel(panel n.Element, fn func(Element)) {
	if len(w.children) == 0 {
		w.begin()
		el := Element{w}
		el.Children(func() { fn(el) })
		w.finish()
	}
	w.el = panel
	w.bind()
}
func (p *SelectParts[T]) Popup(fn func(Element)) Element {
	e := p.Trigger.c.add("options", nil)
	e.place.Offset = 6
	e.container = true
	e.layer = func(w *node) { p.native.Popup(func(panel n.Element) { w.openPanel(panel, fn) }, w.place) }
	if p.native != nil && p.native.Open() {
		e.Children(func() { fn(e) })
	}
	return e
}

type ComboboxParts struct {
	Input  Element
	native *n.ComboboxParts
}

func ComboboxBase(c *Context, v *string) *ComboboxParts {
	e := c.add("combo", nil)
	sig := bind(e, "value", v)
	parts := Local(e, "combo", func() ComboboxParts { return ComboboxParts{Input: e} })
	e.makeElement = func() n.Element {
		parts.native = n.ComboboxBase(sig)
		n.Watch(parts.native.Open, func(on, prev bool) {
			if !on && prev && !parts.native.Filtering() && sig.Peek() != *v {
				e.choice = sig.Peek()
				e.chosen = true
			}
			c.request()
		})
		e.field = parts.native.Input
		e.field.OnSubmit(func() { e.choice = sig.Peek(); e.chosen = true; c.request() })
		return e.field.Element
	}
	return parts
}
func (p *ComboboxParts) Popup(fn func(Element)) Element {
	e := p.Input.c.add("suggestions", nil)
	e.place.Offset = 6
	e.container = true
	e.layer = func(w *node) { p.native.Popup(func(panel n.Element) { w.openPanel(panel, fn) }, w.place) }
	if p.Open() {
		e.Children(func() { fn(e) })
	}
	return e
}
func (p *ComboboxParts) Open() bool      { return p.native != nil && p.native.Open() }
func (p *ComboboxParts) Filtering() bool { return p.native != nil && p.native.Filtering() }
func (p *ComboboxParts) SetOpen(on bool) {
	if p.native != nil {
		p.native.SetOpen(on)
		p.Input.c.request()
	}
}
func (p *ComboboxParts) Item(v string) Element {
	return p.Input.c.add("suggestion:"+v, func() n.Element {
		return p.native.Item(v).OnClick(func() { p.Input.choice = v; p.Input.chosen = true; p.Input.c.request() })
	})
}
func (p *ComboboxParts) Chosen() (string, bool) {
	e := p.Input
	ok := e.chosen
	e.chosen = false
	return e.choice, ok
}
