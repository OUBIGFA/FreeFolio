package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
	"slices"
	"strings"
)

type controls struct {
	label                 string
	frameFlags, prevFlags uint16
	container             bool
	draw, over            func(*Painter, Rect)
	field                 *n.TextInputElement
	area                  *n.TextAreaElement
	img                   *n.ImageElement
	paste                 func(string) bool
	textKey               func(TextKey) bool
	lines                 n.Reader[TextLines]
	styles                *textStyles
	textAnchor, textCaret int
	choice                string
	chosen                bool
	itemKey               func(int) any
	list                  *listBinding
	scroll                *ScrollState
	layer                 func(*node)
	anchor                *node
	place                 n.Placement
	menu                  menuState
}

// Keep document text available to screen readers without adding
// clickable labels for the pixels drawn by the editor.
func (e Element) SemanticText(name string) Element {
	value := Local(e, "semantic", func() *n.Signal[string] { return n.NewSignal(name) })
	(*value).Set(name)
	return e.once(func(x n.Element) {
		x.Children(func() { x.LabelledBy(n.Box().Hidden(true).Label(*value)) })
	})
}
func Box(c *Context) Element        { return c.add("box", n.Box) }
func Column(c *Context) Element     { return c.add("column", n.Column) }
func Row(c *Context) Element        { return c.add("row", n.Row) }
func Grid(c *Context) Element       { return c.add("grid", n.Box) }
func Spinner(c *Context) Element    { return c.add("spinner", n.Spinner) }
func Spacer(c *Context) Element     { return c.add("spacer", n.Spacer) }
func ButtonBase(c *Context) Element { return c.add("button", n.ButtonBase) }
func Button(c *Context, label string) Element {
	e := c.add("button-label", nil)
	e.text.Set(label)
	e.makeElement = func() n.Element {
		// Only a literal empty label omits the native text child and its gap.
		if e.container && label == "" {
			return n.Button("")
		}
		return n.Button(&e.text)
	}
	return e
}
func PrimaryButton(c *Context, label string) Element {
	e := c.add("primary", nil)
	e.text.Set(label)
	e.makeElement = func() n.Element {
		// Only a literal empty label omits the native text child and its gap.
		if e.container && label == "" {
			return n.PrimaryButton("")
		}
		return n.PrimaryButton(&e.text)
	}
	return e
}

type localButtonPalette struct {
	theme        Theme
	plain        s.Attr
	primary      s.Attr
	active       n.Reader[bool]
	style        s.Attr
	styleChanged *n.Signal[uint64]
	version      uint64
}

// MyGo starts token-based fades from the window palette. Give animated
// buttons on paper local defaults, below any explicit application styles.
func (e Element) localButtonColors() {
	t := e.c.theme
	if t == nil {
		return
	}
	palette := *Local(e, "local-button-palette", func() *localButtonPalette {
		p := &localButtonPalette{}
		if e.id.kind == "primary" {
			p.active = e.c.WindowActive()
			p.styleChanged = n.NewSignal(uint64(0))
			p.style = s.Dynamic(func() s.Attr {
				p.styleChanged.Get()
				if !p.active.Get() && p.theme.InactiveAccent.IsSet() &&
					p.theme.Resolve(p.theme.InactiveAccent) != p.theme.Resolve(p.theme.Accent) {
					return p.plain
				}
				return p.primary
			})
		}
		return p
	})
	if palette.theme != *t {
		if *t == *e.c.Context.Theme() {
			palette.plain, palette.primary = s.Attr{}, s.Attr{}
		} else {
			palette.plain = s.Of(s.Background(t.Surface), s.BorderColor(t.Border),
				s.Hover(s.Background(t.SurfaceHover)), s.Pressed(s.Background(t.SurfacePressed)))
			palette.primary = s.Of(s.Background(t.Accent), s.TextColor(t.AccentText),
				s.BorderColor(Transparent), s.Hover(s.Background(t.AccentHover)),
				s.Pressed(s.Background(t.AccentPressed)))
		}
		palette.theme = *t
		palette.version++
		if palette.styleChanged != nil {
			palette.styleChanged.Set(palette.version)
		}
	}
	if *t != *e.c.Context.Theme() {
		if e.id.kind == "primary" {
			e.attrs = slices.Insert(e.attrs, 0, palette.style)
		} else {
			e.attrs = slices.Insert(e.attrs, 0, palette.plain)
		}
	}
}

func Text(c *Context, label string) Element {
	e := c.add("text", nil)
	if e.text.Peek() != label {
		e.text.Set(label)
	}
	e.makeElement = func() n.Element { return n.Text(&e.text) }
	return e
}
func Link(c *Context, label, url string) Element {
	e := c.add("link:"+url, nil)
	e.text.Set(label)
	e.makeElement = func() n.Element { return n.Link(&e.text, url) }
	return e
}
func Icon(c *Context, svg *SVG) Element {
	e := c.add("icon", nil)
	if e.icon.Peek() != svg {
		e.icon.Set(svg)
	}
	e.makeElement = func() n.Element { return n.Icon(&e.icon) }
	return e
}
func Themed(c *Context, t *Theme) Element {
	e := c.add("theme", nil)
	e.theme = t
	e.themed.Set(t)
	// Resolve the default fill here. Otherwise a window theme change
	// animates the local background from the old window's color.
	if t != nil {
		e.Background(t.Background)
	}
	e.makeElement = func() n.Element { return n.Themed(&e.themed) }
	return e
}
func Image(c *Context, src ImageSource) Element {
	e := c.add("image", nil)
	e.picture.Set(src)
	e.makeElement = func() n.Element { e.img = n.Image(&e.picture); return e.img.Element }
	return e
}

// MyGo captures these inputs at mount time. Preserve the caller's key
// and remount only the affected control when its source or limits change.
func (c *Context) configured(config any) *Context {
	return c.Key(struct{ key, config any }{c.nextKey, config})
}

func Video(c *Context, p *VideoPlayer) Element {
	e := c.configured(p).add("video", nil)
	e.makeElement = func() n.Element { e.img = n.Video(p); return e.img.Element }
	return e
}
func (e Element) Fit(v Fit) Element {
	return e.apply(func(n.Element) {
		if e.img != nil {
			e.img.Fit(v)
		}
	})
}
func RichText(c *Context, a ...Span) Element {
	if len(a) == 0 {
		return c.add("paragraph", func() n.Element { return n.RichText(func() {}) })
	}
	e := c.add("rich", nil)
	e.rich.Set(runs(a))
	e.makeElement = func() n.Element { return n.Spans(&e.rich) }
	return e
}
func Avatar(c *Context, name string, b *Bitmap) Element {
	return c.configured(b).add("avatar:"+name, func() n.Element { return n.Avatar(name, b) })
}
func Toolbar(c *Context, f func()) Element {
	return c.add("toolbar", func() n.Element { return n.Toolbar(func() {}) }).Children(f)
}
func Progress(c *Context, v float64) Element {
	e := c.add("progress", nil)
	value := Local(e, "progress", func() *n.Signal[float64] { return n.NewSignal(v) })
	(*value).Set(v)
	e.makeElement = func() n.Element { return n.ProgressBar(*value) }
	return e
}

// Each control owns its signal. In particular, an edit is applied to the
// current draft, not a pointer captured when the field was first mounted.
type binding[T comparable] struct {
	state   *n.Signal[T]
	written T
	target  *T
}

func bind[T comparable](e Element, key string, target *T) *n.Signal[T] {
	b := Local(e, key, func() binding[T] { return binding[T]{state: n.NewSignal(*target), written: *target} })
	b.target = target
	b.read(e)
	if *target != b.written {
		b.state.Set(*target)
		b.written = *target
	}
	e.once(func(x n.Element) {
		n.Watch(b.state.Get, func(v, old T) {
			if v != b.written {
				e.c.request()
			}
		})
	})
	return b.state
}
func (b *binding[T]) read(e Element) {
	if value := b.state.Peek(); value != b.written {
		*b.target, b.written = value, value
		e.changed = true
		e.c.request()
	}
}
func inputField(c *Context, kind string, v *string, makeInput func(*n.Signal[string]) *n.TextInputElement) Element {
	e := c.add(kind, nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element { e.field = makeInput(sig); return e.field.Element }
	return e
}
func areaField(c *Context, kind string, v *string, makeArea func(*n.Signal[string]) *n.TextAreaElement) Element {
	e := c.add(kind, nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element { e.area = makeArea(sig); return e.area.Element }
	return e
}
func TextInput(c *Context, v *string) Element { return inputField(c, "input", v, n.TextInput) }
func TextInputBase(c *Context, v *string) Element {
	return inputField(c, "input-base", v, n.TextInputBase)
}
func TextArea(c *Context, v *string) Element     { return areaField(c, "area", v, n.TextArea) }
func TextAreaBase(c *Context, v *string) Element { return areaField(c, "area-base", v, n.TextAreaBase) }
func SearchField(c *Context, v *string) Element  { return inputField(c, "search", v, n.SearchField) }
func (e Element) Changed() bool                  { return e.changed }
func (e Element) Submitted() bool {
	e.listen(1<<17, func(x n.Element) {
		f := func() { e.submitted = true; e.c.request() }
		if e.field != nil {
			e.field.OnSubmit(f)
		} else if e.area != nil {
			e.area.OnSubmit(f)
		}
	})
	return e.submitted
}
func (e Element) Placeholder(v string) Element {
	return e.apply(func(x n.Element) {
		if e.field != nil {
			e.field.Placeholder(v)
		} else if e.area != nil {
			e.area.Placeholder(v)
		} else {
			x.Placeholder(v)
		}
	})
}
func (e Element) Password() Element { return e.once(func(x n.Element) { e.field.Password(true) }) }
func (e Element) Lines(lo, hi int) Element {
	return e.apply(func(x n.Element) { e.area.Lines(lo, hi) })
}
func (e Element) AutoComplete(k AutoComplete) Element {
	return e.once(func(x n.Element) { e.field.AutoComplete(k) })
}
func (e Element) ReadOnly(v bool) Element {
	return e.apply(func(x n.Element) {
		if e.field != nil {
			e.field.ReadOnly(v)
		} else if e.area != nil {
			e.area.ReadOnly(v)
		} else {
			x.ReadOnly(v)
		}
	})
}
func (e Element) Composing() bool {
	if e.field != nil {
		return e.field.Composing()
	}
	return e.area != nil && e.area.Composing()
}
func (e Element) SetTextSelection(a, b int) Element {
	return e.apply(func(x n.Element) {
		if e.field != nil {
			e.field.SetTextSelection(a, b)
		} else if e.area != nil {
			e.area.SetTextSelection(a, b)
		}
		e.textAnchor, e.textCaret = e.TextSelection()
		if a > b {
			e.textAnchor, e.textCaret = e.textCaret, e.textAnchor
		}
	})
}
func (e Element) TextSelection() (int, int) {
	if e.field != nil {
		return e.field.TextSelection()
	}
	if e.area != nil {
		return e.area.TextSelection()
	}
	return 0, 0
}
func (e Element) TextAnchorCaret() (int, int) {
	// Native TextSelection sorts the endpoints. Keep the fixed end as the
	// anchor while Shift or a pointer drag moves the caret in either direction.
	e.listen(1<<24, func(x n.Element) {
		x.OnPointer(func(p n.PointerEvent) {
			// OnPointer runs before the native move. The press and first
			// move can both arrive before the next frame reads the caret.
			if p.Kind == n.PointerMove && p.Button == 0 {
				if a, b := e.TextSelection(); a == b {
					e.textAnchor = a
				}
			}
			e.c.request()
		})
		x.OnKey(func(k n.KeyEvent) bool {
			if k.Key == n.KeyA && k.Mods == n.Cmd {
				e.textAnchor = 0
			}
			e.c.request()
			return false
		})
	})
	a, b := e.TextSelection()
	if e.textAnchor == b {
		a, b = b, a
	}
	if e.textCaret != b {
		e.c.request()
	}
	e.textAnchor, e.textCaret = a, b
	return a, b
}
func (e Element) ReplaceText(a, b int, text string) Element {
	return e.apply(func(x n.Element) {
		if e.field != nil {
			e.field.ReplaceText(a, b, text)
		} else if e.area != nil {
			e.area.ReplaceText(a, b, text)
		}
		// A find/replace operation computes its next match in this same frame.
		if value, ok := e.locals["value"].(*binding[string]); ok {
			value.read(e)
		}
	})
}
func (e Element) OnPaste(f func(string) bool) Element {
	e.paste = f
	return e.once(func(x n.Element) {
		cb := func(s string) bool { e.c.request(); return e.paste(s) }
		if e.field != nil {
			e.field.OnPaste(cb)
		} else {
			e.area.OnPaste(cb)
		}
	})
}
func (e Element) OnTextKey(f func(TextKey) bool) Element {
	e.textKey = f
	return e.once(func(x n.Element) {
		cb := func(k TextKey) bool { e.c.request(); return e.textKey(k) }
		if e.field != nil {
			e.field.OnTextKey(cb)
		} else {
			e.area.OnTextKey(cb)
		}
	})
}
func (e Element) TrackLines(t *TextLines) Element {
	return e.apply(func(x n.Element) { e.trackArea(); *t = e.lines.Peek() })
}
func (e Element) trackArea() {
	if e.lines != nil {
		return
	}
	e.lines = e.area.TrackLines()
	n.Watch(e.lines.Get, func(_, _ TextLines) { e.c.request() })
}

// Native TextRanges adds a permanent binding per call. Combine the layers of
// one frame in order and replace them together, including an empty frame.
type textStyles struct {
	ranges *n.Signal[[]TextRange]
	next   []TextRange
}

func (e Element) TextRanges(r ...TextRange) Element {
	if e.styles == nil {
		e.styles = &textStyles{ranges: n.NewSignalFunc[[]TextRange](nil, nil)}
		e.apply(func(x n.Element) {
			if e.field != nil {
				e.field.TextRanges(e.styles.ranges)
			} else if e.area != nil {
				e.area.TextRanges(e.styles.ranges)
			}
		})
	}
	e.styles.next = append(e.styles.next, r...)
	return e
}

func (s *textStyles) flush() {
	if prev := s.ranges.Peek(); !slices.Equal(prev, s.next) {
		s.ranges.Set(s.next)
		s.next = prev
	}
	s.next = s.next[:0]
}
func Switch(c *Context, value *bool) Element {
	return LabeledSwitch(c, value, "")
}

// The native switch owns focus, checked state and keyboard activation. Keep
// the caption in its hit area and use the same shadowless track on every surface.
func LabeledSwitch(c *Context, value *bool, label string) Element {
	e := c.add("switch", nil)
	sig := bind(e, "value", value)
	e.makeElement = func() n.Element { return n.SwitchBase(sig) }
	e.Row().Justify(Start).AlignItems(Center).Gap(8).Radius(6).Cursor(CursorPointer).Label(label)
	if label == "" {
		e.Size(36, 20)
	}
	t := c.Theme()
	pos := float32(0)
	if *value {
		pos = 1
	}
	if !c.Preferences().ReduceMotion {
		pos = e.AnimateTo("switch", pos, MotionControl)
	} else {
		e.Jump("switch", pos)
	}
	fill := t.Border.Mix(t.Text, .16).Mix(t.Accent, pos)
	if c.Direction() == RightToLeft {
		pos = 1 - pos
	}
	e.Children(func() {
		Box(c.Key("track")).Size(36, 20).Shrink(0).Radius(10).Background(fill).PassThrough().Children(func() {
			Box(c.Key("knob")).Absolute().Left(2+16*pos).Top(2).Size(16, 16).Radius(8).Background(RGB(255, 255, 255)).PassThrough()
		})
		if label != "" {
			Text(c, label).FontSize(13).MinWidth(0).Shrink(1).PassThrough()
		}
	})
	return e
}
func Checkbox(c *Context, value *bool, label string) Element {
	e := c.add("checkbox:"+label, nil)
	sig := bind(e, "value", value)
	e.makeElement = func() n.Element { return n.Checkbox(sig, label) }
	return e
}
func CheckboxBase(c *Context, value *bool) Element {
	e := c.add("checkbox-base", nil)
	sig := bind(e, "value", value)
	e.makeElement = func() n.Element { return n.CheckboxBase(sig) }
	return e
}
func ToggleBase(c *Context, value *bool) Element {
	e := c.add("toggle", nil)
	sig := bind(e, "value", value)
	e.makeElement = func() n.Element { return n.ToggleBase(sig) }
	return e
}
func ColorPicker(c *Context, value *Color) Element {
	e := c.add("color-picker", nil)
	sig := bind(e, "value", value)
	e.makeElement = func() n.Element { return n.ColorPicker(sig) }
	return e
}
func NumberInput(c *Context, v *float64, lo, hi, step float64) Element {
	e := c.configured([3]float64{lo, hi, step}).add("number", nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element {
		field := n.NumberInput(sig, lo, hi, step)
		e.field = field.Input()
		return field.Element
	}
	return e
}
func Slider(c *Context, v *float64, lo, hi float64) Element {
	e := c.configured([2]float64{lo, hi}).add("slider", nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element { return n.Slider(sig, lo, hi) }
	return e
}
func StepSlider(c *Context, v *float64, lo, hi, step float64) Element {
	e := c.configured([3]float64{lo, hi, step}).add("step-slider", nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element { return n.StepSlider(sig, lo, hi, step) }
	return e
}
func Tabs(c *Context, v *int, labels ...string) Element {
	e := c.add("tabs:"+strings.Join(labels, "\x00"), nil)
	sig := bind(e, "value", v)
	e.makeElement = func() n.Element { return n.Tabs(sig, labels...).Element }
	return e
}
func Segmented(c *Context, v *int, labels ...string) Element {
	p := SegmentedBase(c, v, len(labels))
	t := c.Theme()
	size := max(12.5, t.FontSize-.5)
	const padX = 12
	p.Track.Row().Padding(4).Gap(4).Radius(8).Background(t.Text.Alpha(.065)).AlignItems(Stretch).Children(func() {
		for i, label := range labels {
			// Grow starts at zero. Reserve each label before sharing any extra space.
			width, _ := c.MeasureText(0, Span{Text: label, Font: t.Font, Size: size, Weight: 500})
			seg := p.Segment(i).Padding(3, padX).MinWidth(width + 2*padX).Grow(1).Center().Radius(5)
			if i == *v {
				seg.Background(RGB(255, 255, 255))
				if t.Dark {
					seg.Background(t.SurfacePressed.Mix(t.Text, .1))
				}
			} else if seg.Hovered() {
				seg.Background(t.Text.Alpha(.06))
			}
			seg.Children(func() { Text(c, label).FontSize(size).FontWeight(500).SingleLine() })
		}
	})
	return p.Track
}

type SegmentedParts struct {
	Track Element
	parts *n.SegmentedParts
}

func SegmentedBase(c *Context, v *int, count int) SegmentedParts {
	e := c.add("segments", nil)
	sig := bind(e, "value", v)
	p := Local(e, "segments", func() SegmentedParts { return SegmentedParts{Track: e} })
	e.makeElement = func() n.Element { p.parts = n.SegmentedBase(sig); return p.parts.Group }
	return *p
}
func (p SegmentedParts) Segment(i int) Element {
	ptr := p.Track.locals["segments"].(*SegmentedParts)
	return p.Track.c.add("segment", func() n.Element { return ptr.parts.Segment() })
}
func (e Element) Tooltip(text string) Element {
	e.frameFlags |= 512
	value := Local(e, "tooltip", func() *n.Signal[string] { return n.NewSignal(text) })
	(*value).Set(text)
	if e.prevFlags&512 == 0 {
		e.apply(func(x n.Element) { x.Tooltip(*value) })
	}
	return e
}
func (e Element) Highlighted() bool {
	focus := e.Focused()
	if focus {
		e.ScrollIntoView()
	}
	return focus || e.Hovered()
}
func (e Element) AttachedAnchors() (Anchor, Anchor) {
	p := e.el.AttachedPlacement()
	if p.Side == n.SideLeft {
		return AnchorTopStart, AnchorTopEnd
	}
	if p.Side == n.SideTop {
		return AnchorTopStart, AnchorBottomStart
	}
	return AnchorBottomStart, AnchorTopStart
}
func (e Element) AttachTo(target Element, at, self Anchor) Element {
	e.anchor = target.node
	e.place = placement(at, self)
	return e
}

// AnchorGap sets the space between an attached panel and its trigger, including when flipped.
func (e Element) AnchorGap(gap float32) Element {
	e.place.Offset = gap
	return e
}

func placement(at, self Anchor) n.Placement {
	ax, ay := at.Fractions()
	sx, sy := self.Fractions()
	p := n.Placement{Side: n.SideBottom, Align: Center}
	if ay < sy {
		p.Side = n.SideTop
	} else if ax < sx {
		p.Side = n.SideLeft
	} else if ax > sx {
		p.Side = n.SideRight
	}
	if p.Side == n.SideLeft || p.Side == n.SideRight {
		ax = ay
	}
	if ax == 0 {
		p.Align = Start
	} else if ax == 1 {
		p.Align = End
	}
	return p
}
func Scroll(c *Context) Element { return c.add("scroll", n.ScrollView).Shrink(1) }
func ScrollHorizontal(c *Context) Element {
	return c.add("scroll-x", n.Box).style(s.Overflow(s.ScrollX))
}
func ScrollBoth(c *Context) Element {
	return c.add("scroll-both", n.Box).style(s.Overflow(s.ScrollBoth))
}

type ScrollState struct {
	X, Y, MaxX, MaxY float32
	area             n.Element
	state            *n.ScrollState
	x, y             float32
}

func (v *ScrollState) native() *n.ScrollState {
	if v.state == nil {
		v.state = n.NewScrollState()
	}
	return v.state
}
func (v *ScrollState) Scrolling() bool { return v.state != nil && v.state.Scrolling() }
func (v *ScrollState) ScrollTo(x, y float32, a Animation) {
	if v.area.Valid() {
		v.area.ScrollTo(x, y, a)
		return
	}
	v.native().ScrollTo(x, y, a)
}
func (e Element) TrackTextScroll(v *ScrollState, padding float32) Element {
	return e.apply(func(x n.Element) {
		e.trackArea()
		l := e.lines.Peek()
		v.MaxY = max(0, l.Height()+padding-x.LayoutBounds().H)
		if v.area != x || v.X != v.x || v.Y != v.y {
			x.ScrollTo(v.X, v.Y)
		} else {
			v.X, v.Y = l.ScrollX, l.ScrollY
		}
		v.area, v.x, v.y = x, v.X, v.Y
	})
}
func (e Element) TrackScroll(v *ScrollState) Element {
	state := v.native()
	if e.scroll != v {
		e.scroll = v
		e.apply(func(x n.Element) {
			restore := v.X != 0 || v.Y != 0
			x.TrackScroll(state)
			n.Effect(func() {
				x, y := state.X(), state.Y()
				mx, my := state.MaxX(), state.MaxY()
				if v.state != state || e.scroll != v {
					return
				}
				if !e.el.Valid() || e.el.LayoutBounds().H <= 0 || e.el.LayoutBounds().W <= 0 {
					return
				}
				if restore {
					restore = false
					if x != v.X || y != v.Y {
						state.ScrollTo(v.X, v.Y)
						e.c.request()
						return
					}
				}
				if v.X == v.x {
					v.X = x
				}
				if v.Y == v.y {
					v.Y = y
				}
				if v.x != x || v.y != y || v.MaxX != mx || v.MaxY != my {
					e.c.request()
				}
				v.x, v.y, v.MaxX, v.MaxY = x, y, mx, my
			})
		})
	}
	if v.X != v.x || v.Y != v.y {
		v.x, v.y = v.X, v.Y
		state.ScrollTo(v.X, v.Y)
	}
	return e
}
