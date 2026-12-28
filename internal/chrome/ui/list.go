package ui

import (
	n "github.com/egoist/mygo/ui"
	"slices"
)

type ListRow struct {
	Context *Context
	Index   int
}
type ListState struct {
	KeepOffset, FollowEnd          bool
	FollowAnimation, MoveAnimation *Animation
	offset                         *n.ScrollState
	current                        Element
	pending                        func(*n.ListElement[listKey, listKey])
}
type GridState struct {
	Key      func(int) any
	Label    func(int) string
	Selected *int
	current  Element
	pending  func(*n.GridElement[listKey, listKey])
}
type listKey struct {
	key   any
	index int
}
type listBinding struct {
	data          *n.Signal[[]listKey]
	count         int
	row           func(ListRow)
	live          map[*node]n.ListRow
	list          *n.ListElement[listKey, listKey]
	grid          *n.GridElement[listKey, listKey]
	state         *ListState
	cells         *GridState
	width, height float32
}

func List(c *Context, state *ListState, count int, rows ...func(int)) Element {
	e := c.add("list", nil)
	if e.list == nil {
		e.list = &listBinding{state: state, live: map[*node]n.ListRow{}}
	}
	e.list.count = count
	e.list.state = state
	state.current = e
	e.makeElement = func() n.Element { return e.list.mount(e.node) }
	if len(rows) > 0 {
		e.Rows(func(r ListRow) { rows[0](r.Index) })
	}
	return e
}
func GridView(c *Context, state *GridState, count int, minWidth, height float32, item func(int)) Element {
	e := c.add("grid-view", nil)
	if e.list == nil {
		e.list = &listBinding{cells: state, live: map[*node]n.ListRow{}}
	}
	e.list.count = count
	e.list.cells = state
	state.current = e
	e.list.width, e.list.height = minWidth, height
	e.itemKey = state.Key
	e.makeElement = func() n.Element { return e.list.mount(e.node) }
	e.Rows(func(r ListRow) { item(r.Index) })
	return e
}
func (e Element) ItemKey(fn func(int) any) Element { e.itemKey = fn; return e }
func (e Element) Rows(fn func(ListRow)) Element {
	e.list.row = fn
	// Let visible rows report hover and actions before the parent closes
	// the frame (citation previews and keyboard navigation depend on this).
	e.list.update(e.node)
	return e
}
func (b *listBinding) keys(w *node) []listKey {
	keys := make([]listKey, b.count)
	for i := range keys {
		if w.itemKey != nil {
			keys[i].key = w.itemKey(i)
		} else {
			keys[i].index = i
		}
	}
	return keys
}
func (b *listBinding) mount(w *node) n.Element {
	b.data = n.NewSignalFunc(b.keys(w), slices.Equal[[]listKey])
	build := func(k listKey, r n.ListRow) {
		row := &node{c: w.c, el: r.Element(), container: true}
		b.live[row] = r
		n.OnCleanup(func() { delete(b.live, row) })
		b.render(row, r)
		row.mountChildren()
	}
	key := func(k listKey) listKey { return k }
	if b.cells != nil {
		b.grid = n.GridView(b.data, key, build).CellSize(b.width, b.height)
		index := func(v listKey) int { return slices.Index(b.data.Peek(), v) }
		if b.cells.Label != nil {
			b.grid.ItemLabel(func(v listKey) string {
				i := index(v)
				if i < 0 {
					return ""
				}
				return b.cells.Label(i)
			})
		}
		if b.cells.Selected != nil {
			selected := n.NewSignal(listKey{index: -1})
			w.onSync = func() {
				i := *b.cells.Selected
				if i >= 0 && i < len(b.data.Peek()) {
					selected.Set(b.data.Peek()[i])
				} else {
					selected.Set(listKey{index: -1})
				}
			}
			w.onSync()
			n.Watch(selected.Get, func(v, _ listKey) { *b.cells.Selected = index(v); w.c.request() })
			b.grid.Select(selected)
		}
		b.grid.OnActivate(func(v listKey) { w.submitted = true; w.c.request() })
		b.flush()
		return b.grid.Element
	}
	l := n.List(b.data, key, build)
	b.list = l
	if b.state.offset == nil {
		b.state.offset = n.NewScrollState()
	}
	l.Element.TrackScroll(b.state.offset)
	if b.state.FollowEnd {
		l.FollowEnd()
		if b.state.offset.Y() < b.state.offset.MaxY() {
			l.HoldPlace()
		}
	}
	if a := b.state.FollowAnimation; a != nil {
		l.FollowAnimation(*a)
	}
	if a := b.state.MoveAnimation; a != nil {
		l.MoveAnimation(*a)
	}
	l.KeepOffset(b.state.KeepOffset)
	b.flush()
	return l.Element
}
func (b *listBinding) render(w *node, r n.ListRow) {
	i := r.Index()
	if i < 0 || i >= b.count || b.row == nil {
		return
	}
	c := w.c
	parent, key := c.parent, c.nextKey
	c.parent = w
	c.nextKey = nil
	defer func() { c.parent, c.nextKey = parent, key }()
	w.begin()
	b.row(ListRow{c, i})
	w.finish()
}
func (b *listBinding) update(w *node) {
	if b.data == nil {
		return
	}
	keys := b.keys(w)
	if !slices.Equal(b.data.Peek(), keys) {
		// Row indexes are updated by MyGo after this frame's signal batch.
		b.data.Set(keys)
		w.c.request()
		b.flush()
		return
	}
	for row, r := range b.live {
		if row.el.Valid() {
			b.render(row, r)
		}
	}
	b.flush()
}
func (b *listBinding) flush() {
	if b.state != nil && b.state.pending != nil && b.list != nil {
		f := b.state.pending
		b.state.pending = nil
		f(b.list)
	}
	if b.cells != nil && b.cells.pending != nil && b.grid != nil {
		f := b.cells.pending
		b.cells.pending = nil
		f(b.grid)
	}
}
func (v *ListState) Visible() (int, int) {
	if v.current.node == nil || v.current.list.list == nil {
		return -1, -1
	}
	return v.current.list.list.Visible()
}
func (v *ListState) AtEnd() bool {
	return v.current.node == nil || v.current.list.list == nil || v.current.list.list.AtEnd()
}
func (v *ListState) FocusWithin(c *Context) bool { return v.current.FocusWithin() }
func (v *ListState) Shortcut(c *Context, m Modifiers, k Key) bool {
	return v.current.node != nil && v.current.Shortcut(m, k)
}
func (v *ListState) ScrollTo(i int, a Align) {
	v.pending = func(l *n.ListElement[listKey, listKey]) { l.ScrollTo(i, a) }
}
func (v *ListState) ScrollIntoView(i int) { v.ScrollTo(i, 0) }
func (v *ListState) ScrollToEnd() {
	v.pending = func(l *n.ListElement[listKey, listKey]) { l.ScrollToEnd() }
}
func (v *GridState) ScrollTo(i int, a Align) {
	v.pending = func(g *n.GridElement[listKey, listKey]) { g.ScrollTo(i, a) }
}
func (v *GridState) ScrollIntoView(i int) { v.ScrollTo(i, 0) }
