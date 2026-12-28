package ui

import (
	"fmt"
	n "github.com/egoist/mygo/ui"
	"image"
	"time"
)

func Render(view func(*Context), w, h int, scale float32) *image.RGBA {
	return n.Render(func() { mount(view) }, w, h, scale)
}
func RenderDraw(w, h int, scale float32, fn func(*Painter, Rect)) *image.RGBA {
	return n.RenderDraw(w, h, scale, func(p *n.Painter, r Rect) { fn(&Painter{p, nil}, r) })
}

type Tester struct {
	*n.Tester
	c         *Context
	last      Point
	clicks    int
	lastPress time.Time
	now       time.Time
}

func NewTester(view func(*Context), w, h int) *Tester {
	return NewTesterWith(view, w, h, TesterOptions{})
}
func NewTesterWith(view func(*Context), w, h int, o TesterOptions) *Tester {
	t := &Tester{now: o.Now}
	if t.now.IsZero() {
		t.now = time.Unix(1_000_000, 0)
	}
	t.Tester = n.NewTesterWith(func() { t.c = mount(view); windows.Delete(t.c.Context); t.c.clock = t.Now }, float32(w), float32(h), o)
	return t
}

// Keep application timers independent of the native test driver's 16 ms
// per input. Explicit Advance moves the application clock and the animations.
func (t *Tester) Now() time.Time { return t.now }
func (t *Tester) settle() {
	for i := 0; i < 4 && t.c.loop.Running() && (t.c.dirty || !t.c.again); i++ {
		t.Tester.Frame()
	}
	if !t.c.loop.Running() && t.FrameRequested() {
		t.Tester.Frame()
	}
}
func (t *Tester) Click(s string) error {
	err := t.Tester.Click(s)
	t.settle()
	return err
}
func (t *Tester) RightClick(s string) error {
	if len(t.Menu()) > 0 {
		t.CloseMenu()
	}
	err := t.Tester.RightClick(s)
	t.settle()
	return err
}
func (t *Tester) Key(m Modifiers, k Key)      { t.Tester.Key(m, k); t.settle() }
func (t *Tester) Compose(s string, caret int) { t.Tester.Compose(s, caret); t.settle() }
func (t *Tester) Type(s string)               { t.Tester.Type(s); t.settle() }
func (t *Tester) SetDark(on bool)             { t.c.request(); t.Tester.SetDark(on); t.settle() }
func (t *Tester) SetReduceMotion(on bool)     { t.c.request(); t.Tester.SetReduceMotion(on); t.settle() }
func (t *Tester) Frame()                      { t.c.request(); t.Tester.Frame(); t.settle() }
func (t *Tester) Advance(d time.Duration) {
	end := t.now.Add(max(0, d))
	for t.now.Before(end) {
		step := end.Sub(t.now)
		if a := t.c.after; a > 0 && a < step {
			step = a
		}
		if t.c.loop.Running() || t.FrameRequested() {
			step = min(step, 16*time.Millisecond)
		}
		t.now = t.now.Add(step)
		if t.c.after > 0 {
			t.c.request()
		}
		t.Tester.Advance(max(0, step-16*time.Millisecond))
	}
	t.settle()
}
func (t *Tester) SetSize(w, h int)                      { t.c.request(); t.Resize(float32(w), float32(h)) }
func (t *Tester) Access(name string) (AccessInfo, bool) { return t.AccessNamed(name) }
func (t *Tester) FramePending() bool                    { return t.FrameRequested() }

// Match a labeled element to the part visible within its scroll ancestors.
// Native Find reports its complete (possibly off-screen) layout rectangle.
func (t *Tester) Find(label string) (Rect, bool) {
	b, ok := t.Tester.Find(label)
	if !ok || b.W == 0 || b.H == 0 {
		return b, ok
	}
	var visit func(*node) (Rect, bool)
	visit = func(w *node) (Rect, bool) {
		if w.label == label && w.el.Valid() && w.el.Bounds() == b {
			part := w.el.Shown()
			if part.W == 0 || part.H == 0 {
				return Rect{}, true
			}
			a := w.el.LayoutBounds()
			if a.W > 0 && a.H > 0 {
				return Rect{X: b.X + part.X*b.W/a.W, Y: b.Y + part.Y*b.H/a.H, W: part.W * b.W / a.W, H: part.H * b.H / a.H}, true
			}
		}
		for _, ch := range w.children {
			if r, yes := visit(ch); yes {
				return r, true
			}
		}
		if w.list != nil {
			for row := range w.list.live {
				if r, yes := visit(row); yes {
					return r, true
				}
			}
		}
		return Rect{}, false
	}
	if part, found := visit(t.c.root); found {
		return part, part.W > 0 && part.H > 0
	}
	return b, ok
}
func (t *Tester) Move(x, y float32)    { t.MoveTo(Point{X: x, Y: y}); t.settle() }
func (t *Tester) Press(x, y float32)   { t.PressButton(0, x, y) }
func (t *Tester) Release(x, y float32) { t.Tester.Release(Point{X: x, Y: y}); t.settle() }
func (t *Tester) PressButton(b int, x, y float32) {
	p := Point{X: x, Y: y}
	if b == 0 && t.last == p && t.Now().Sub(t.lastPress) < 500*time.Millisecond {
		t.clicks = t.clicks%3 + 1
	} else {
		t.clicks = 1
	}
	t.last = p
	t.lastPress = t.Now()
	t.Tester.PressButton(p, b, t.clicks)
}
func (t *Tester) ReleaseButton(b int, x, y float32) { t.Tester.ReleaseButton(Point{X: x, Y: y}, b) }
func (t *Tester) ClickAt(x, y float32) {
	if t.last == (Point{X: x, Y: y}) && t.Now().Sub(t.lastPress) < 500*time.Millisecond {
		t.Press(x, y)
		t.Release(x, y)
		return
	}
	t.last, t.lastPress, t.clicks = Point{X: x, Y: y}, t.Now(), 1
	t.Tester.ClickAt(t.last)
	t.settle()
}
func (t *Tester) RightClickAt(x, y float32) { t.Tester.RightClickAt(Point{X: x, Y: y}); t.settle() }
func (t *Tester) ClickAtWith(m Modifiers, x, y float32) {
	t.Tester.Press(Point{X: x, Y: y}, m)
	t.Release(x, y)
}
func (t *Tester) ClickWith(m Modifiers, name string) error {
	t.HoldModifiers(m)
	defer t.HoldModifiers(0)
	return t.Click(name)
}
func (t *Tester) DragFiles(x, y float32) bool { return t.Tester.DragFiles(Point{X: x, Y: y}) }
func (t *Tester) DropFiles(x, y float32, files ...string) bool {
	return t.Tester.DropFiles(Point{X: x, Y: y}, files...)
}
func (t *Tester) Scroll(x, y, dx, dy float32) { t.Tester.Scroll(Point{X: x, Y: y}, dx, dy); t.settle() }
func (t *Tester) Wheel(x, y, dx, dy float32) {
	t.SendScroll(Point{X: x, Y: y}, n.ScrollEvent{DX: dx, DY: dy})
	t.settle()
}
func (t *Tester) Pinch(x, y, scale float32) { t.Tester.Pinch(Point{X: x, Y: y}, scale) }
func (t *Tester) HoldModifiers(m Modifiers) { t.c.request(); t.Tester.HoldModifiers(m); t.settle() }
func (t *Tester) KeyDown(k Key)             { t.KeyPress(0, k) }
func (t *Tester) KeyUp(k Key)               { t.KeyRelease(0, k) }
func (t *Tester) TypeKey(m Modifiers, k Key, s string) {
	t.KeyPress(m, k)
	t.Type(s)
	t.KeyRelease(m, k)
}

func (t *Tester) AccessByRole(r Role, name string) (AccessInfo, bool) {
	switch r {
	case n.RoleOption:
		r = n.RoleListItem
	case n.RoleListBox:
		r = n.RoleList
	}
	return t.Tester.AccessByRole(r, name)
}

// MyGo exposes only system menus through Tester.Menu. Read the actual
// in-window menu tree and use the same pointer path as a user.
func (t *Tester) Menu() []string {
	if m := t.Tester.Menu(); m != nil {
		return m
	}
	var labels []string
	var root uint64
	for _, a := range t.AccessAll() {
		if a.Role == RoleMenu && root == 0 {
			root = a.ID
			continue
		}
		if root != 0 && a.ParentID == root {
			switch a.Role {
			case n.RoleMenuItem, n.RoleMenuItemCheckBox, n.RoleMenuItemRadio:
				labels = append(labels, a.Name)
			case RoleSeparator:
				labels = append(labels, "-")
			}
		}
	}
	return labels
}
func (t *Tester) ChooseMenuItem(path ...string) error {
	if t.SystemMenu() != nil {
		return t.Tester.ChooseMenuItem(path...)
	}
	if len(path) == 0 || len(t.Menu()) == 0 {
		return fmt.Errorf("no open menu for %q", path)
	}
	for i, label := range path {
		var item AccessInfo
		for _, a := range t.AccessAll() {
			if (a.Role == n.RoleMenuItem || a.Role == n.RoleMenuItemCheckBox || a.Role == n.RoleMenuItemRadio) && a.Name == label {
				item = a
			}
		}
		if item.ID == 0 || item.Disabled {
			return fmt.Errorf("menu item %q unavailable", label)
		}
		if i == len(path)-1 {
			return t.Click(label)
		}
		t.MoveTo(item.Bounds.Center())
		t.Advance(350 * time.Millisecond)
	}
	return nil
}
func (t *Tester) CloseMenu() {
	if t.SystemMenu() != nil {
		t.Tester.CloseMenu()
		return
	}
	if len(t.Menu()) > 0 {
		t.Key(0, KeyEscape)
	}
}
