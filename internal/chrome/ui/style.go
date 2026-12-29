package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
	"math"
	"strings"
)

func (e Element) style(a ...s.Attr) Element { e.attrs = append(e.attrs, a...); return e }
func length(v float32) s.Length {
	if v == Auto {
		return s.Auto
	}
	return s.Px(v)
}

// Insets are signed positions. Px is only for sizes and clamps negatives to zero.
func offset(v float32) s.Length {
	if v == Auto {
		return s.Auto
	}
	return s.Offset(v)
}

func (e Element) Absolute() Element { return e.style(s.Position(s.Absolute), s.ZIndex(1)) }
func (e Element) AccessHidden(hide bool) Element {
	e.frameFlags |= 16
	return e.apply(func(x n.Element) { x.AccessHidden(hide) })
}
func (e Element) AccessSelected(on bool) Element {
	e.frameFlags |= 64
	return e.apply(func(x n.Element) { x.AccessSelected(on) })
}
func (e Element) AlignItems(a Align) Element            { return e.style(s.Align(a)) }
func (e Element) AlignSelf(a Align) Element             { return e.style(s.AlignSelf(a)) }
func (e Element) Attach(at Anchor, self Anchor) Element { return e.style(s.Attach(at, self)) }
func (e Element) Background(c Color) Element            { return e.style(s.Background(c)) }
func (e Element) Basis(v float32) Element               { return e.style(s.Basis(length(v))) }
func (e Element) Baseline(y float32) Element            { return e.apply(func(x n.Element) { x.Baseline(y) }) }
func (e Element) Bold() Element                         { return e.style(s.FontWeight(s.Bold)) }
func (e Element) Border(width float32, c Color) Element {
	return e.style(s.BorderWidth(width), s.BorderColor(c))
}
func (e Element) BorderColor(c Color) Element      { return e.style(s.BorderColor(c)) }
func (e Element) BorderWidth(v ...float32) Element { return e.style(s.BorderWidth(v[0], v[1:]...)) }
func (e Element) Bottom(v float32) Element         { return e.style(s.Bottom(offset(v))) }
func (e Element) Center() Element                  { return e.style(s.Justify(s.Center), s.Align(s.Center)) }
func (e Element) Checked(on bool) Element {
	e.frameFlags |= 32
	return e.apply(func(x n.Element) { x.Checked(on) })
}
func (e Element) Clip() Element             { return e.style(s.Overflow(s.Clip)) }
func (e Element) ColumnIndex(i int) Element { return e.apply(func(x n.Element) { x.ColumnIndex(i) }) }
func (e Element) ColumnSpan(n int) Element  { return e.style(s.ColumnSpan(n)) }
func (e Element) Columns(n int) Element     { return e.style(s.Columns(s.Repeat(n, s.Fr(1)))) }
func (e Element) Cursor(c Cursor) Element   { return e.style(s.Cursor(c)) }
func (e Element) Description(s string) Element {
	e.frameFlags |= 2048
	e.description.Set(s)
	e.listen(1<<23, func(x n.Element) { x.Description(&e.description) })
	return e
}
func (e Element) DimDisabled(dim bool) Element {
	return e.apply(func(x n.Element) { x.DimDisabled(dim) })
}
func (e Element) Disabled(d bool) Element {
	e.frameFlags |= 4
	return e.apply(func(x n.Element) { x.Disabled(d) })
}
func (e Element) DragWindow() Element        { return e.once(func(x n.Element) { x.DragWindow() }) }
func (e Element) Expanded(open bool) Element { return e.apply(func(x n.Element) { x.Expanded(open) }) }
func (e Element) Fill() Element              { return e.style(s.Width(s.Fill), s.Height(s.Fill)) }
func (e Element) FillHeight() Element        { return e.style(s.Height(s.Fill)) }
func (e Element) FillWidth() Element         { return e.style(s.Width(s.Fill)) }
func (e Element) FocusGroup(o Orientation) Element {
	return e.once(func(x n.Element) { x.FocusGroup(o) })
}
func (e Element) FocusRing(show bool) Element { return e.once(func(x n.Element) { x.FocusRing(show) }) }
func (e Element) Focusable() Element          { return e.once(func(x n.Element) { x.Focusable() }) }
func (e Element) Font(family string) Element  { return e.style(s.Font(family)) }
func (e Element) FontFeatures(features ...string) Element {
	return e.style(s.FontFeatures(strings.Join(features, ",")))
}
func (e Element) FontSize(v float32) Element      { return e.style(s.FontSize(v)) }
func (e Element) FontWeight(w int) Element        { return e.style(s.FontWeight(s.Weight(w))) }
func (e Element) Gap(v float32) Element           { return e.style(s.Gap(v)) }
func (e Element) Grow(f float32) Element          { return e.style(s.Grow(f)) }
func (e Element) Height(v float32) Element        { return e.style(s.Height(length(v))) }
func (e Element) HeightPercent(p float32) Element { return e.style(s.Height(s.Percent(p))) }
func (e Element) Hidden(hide bool) Element {
	e.frameFlags |= 1
	return e.apply(func(x n.Element) { x.Hidden(hide) })
}
func (e Element) IgnoreInput(ignore bool) Element {
	e.frameFlags |= 2
	return e.apply(func(x n.Element) { x.IgnoreInput(ignore) })
}
func (e Element) Invisible() Element      { return e.style(s.Invisible(true)) }
func (e Element) Justify(a Align) Element { return e.style(s.Justify(a)) }
func (e Element) KeepFocus() Element      { return e.once(func(x n.Element) { x.KeepFocus() }) }
func (e Element) Label(s string) Element {
	e.label = s
	e.frameFlags |= 1024
	return e.apply(func(x n.Element) { x.Label(s) })
}
func (e Element) Left(v float32) Element             { return e.style(s.Left(offset(v))) }
func (e Element) LetterSpacing(v float32) Element    { return e.style(s.LetterSpacing(v)) }
func (e Element) Level(level int) Element            { return e.apply(func(x n.Element) { x.Level(level) }) }
func (e Element) LineHeight(m float32) Element       { return e.style(s.LineHeight(m)) }
func (e Element) Margin(v ...float32) Element        { return e.style(s.Margin(v[0], v[1:]...)) }
func (e Element) MarginEnd(v float32) Element        { return e.style(s.MarginEnd(v)) }
func (e Element) MarginStart(v float32) Element      { return e.style(s.MarginStart(v)) }
func (e Element) MaxHeight(v float32) Element        { return e.style(s.MaxHeight(length(v))) }
func (e Element) MaxLines(n int) Element             { return e.style(s.MaxLines(n)) }
func (e Element) MaxWidth(v float32) Element         { return e.style(s.MaxWidth(length(v))) }
func (e Element) MaxWidthPercent(p float32) Element  { return e.style(s.MaxWidth(s.Percent(p))) }
func (e Element) MinHeight(v float32) Element        { return e.style(s.MinHeight(length(v))) }
func (e Element) MinHeightPercent(p float32) Element { return e.style(s.MinHeight(s.Percent(p))) }
func (e Element) MinWidth(v float32) Element         { return e.style(s.MinWidth(length(v))) }
func (e Element) Modal() Element                     { return e.once(func(x n.Element) { x.Modal() }) }
func (e Element) NoShadow() Element                  { return e.style(s.Shadow(s.BoxShadow{})) }
func (e Element) NoWrap() Element                    { return e.style(s.NoWrap(true)) }
func (e Element) Opacity(o float32) Element          { return e.style(s.Opacity(o)) }
func (e Element) Padding(v ...float32) Element       { return e.style(s.Padding(v[0], v[1:]...)) }
func (e Element) PaddingBottom(v float32) Element    { return e.style(s.PaddingBottom(v)) }
func (e Element) PaddingEnd(v float32) Element       { return e.style(s.PaddingEnd(v)) }
func (e Element) PaddingStart(v float32) Element     { return e.style(s.PaddingStart(v)) }
func (e Element) PaddingTop(v float32) Element       { return e.style(s.PaddingTop(v)) }
func (e Element) PaddingX(v float32) Element         { return e.style(s.PaddingX(v)) }
func (e Element) PaddingY(v float32) Element         { return e.style(s.PaddingY(v)) }
func (e Element) PassThrough() Element {
	e.frameFlags |= 8
	return e.apply(func(x n.Element) { x.PassThrough(true) })
}
func (e Element) Radius(r ...float32) Element { return e.style(s.Radius(r[0], r[1:]...)) }
func (e Element) Range(lo float64, hi float64, value float64) Element {
	return e.apply(func(x n.Element) { x.Range(lo, hi, value) })
}
func (e Element) Reverse() Element        { return e.style(s.Reverse(true)) }
func (e Element) Right(v float32) Element { return e.style(s.Right(offset(v))) }
func (e Element) Role(r Role) Element     { return e.apply(func(x n.Element) { x.Role(r) }) }
func (e Element) RoleDescription(s string) Element {
	return e.apply(func(x n.Element) { x.RoleDescription(s) })
}
func (e Element) Rotate(degrees float32) Element     { return e.style(s.Rotate(degrees)) }
func (e Element) Row() Element                       { return e.style(s.Direction(s.Horizontal)) }
func (e Element) RowSpan(n int) Element              { return e.style(s.RowSpan(n)) }
func (e Element) Scale(x float32, y float32) Element { return e.style(s.ScaleX(x), s.ScaleY(y)) }
func (e Element) ScrollbarStyle(s ScrollbarStyle) Element {
	return e.apply(func(x n.Element) { x.ScrollbarStyle(s) })
}
func (e Element) Scrollbars(visible bool) Element {
	return e.apply(func(x n.Element) { x.Scrollbars(visible) })
}
func (e Element) Selectable() Element { return e.once(func(x n.Element) { x.Selectable() }) }
func (e Element) Selected(on bool) Element {
	// Rows and tabs paint their own selection. MyGo's Selected also
	// installs an opaque accent fill, even over a transparent row.
	return e.Checked(on)
}
func (e Element) Shrink(f float32) Element { return e.style(s.Shrink(f)) }
func (e Element) SingleLine() Element      { return e.style(s.SingleLine(true)) }
func (e Element) Size(w float32, h float32) Element {
	return e.style(s.Width(length(w)), s.Height(length(h)))
}
func (e Element) Step(step float64) Element    { return e.apply(func(x n.Element) { x.Step(step) }) }
func (e Element) Strikethrough() Element       { return e.style(s.Strikethrough(true)) }
func (e Element) TextAlign(a Align) Element    { return e.style(s.TextAlign(a)) }
func (e Element) TextColor(c Color) Element    { return e.style(s.TextColor(c)) }
func (e Element) Top(v float32) Element        { return e.style(s.Top(offset(v))) }
func (e Element) TopPercent(p float32) Element { return e.style(s.Top(s.Percent(p))) }
func (e Element) Transform(t Transform) Element {
	return e.style(s.Pose(s.Transform{X: t.X, Y: t.Y, Rotate: float32(math.Atan2(float64(t.B), float64(t.A)) * 180 / math.Pi), ScaleX: float32(math.Hypot(float64(t.A), float64(t.B))), ScaleY: float32(math.Hypot(float64(t.C), float64(t.D)))}))
}
func (e Element) TransformOrigin(x float32, y float32) Element { return e.style(s.Origin(x, y)) }
func (e Element) Translate(x float32, y float32) Element       { return e.style(s.Translate(x, y)) }
func (e Element) Value(s string) Element                       { return e.apply(func(x n.Element) { x.Value(s) }) }
func (e Element) Width(v float32) Element                      { return e.style(s.Width(length(v))) }
func (e Element) WidthPercent(p float32) Element               { return e.style(s.Width(s.Percent(p))) }
func (e Element) Wrap() Element                                { return e.style(s.Wrap(true)) }
