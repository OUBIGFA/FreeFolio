package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
	"time"
)

type ElementTransition struct {
	Duration, ExitDuration, ExitDelay                                             time.Duration
	Ease, ExitEase                                                                Easing
	Animation                                                                     *Animation
	Position, Size, Colors, Shadows, Width, Height, AfterExits, Fly, ScaleContent bool
	Match                                                                         any
	Enter, Exit                                                                   *Motion
}
type Motion struct {
	X, Y, XPercent, YPercent, Opacity, Scale, Rotate, Blur float32
	Collapse, Flip                                         bool
}
type Pose struct{ X, Y, Scale, Rotate, Fade, XPercent, YPercent float32 }

func (m Motion) attrs() s.Attr {
	return s.Of(s.Pose(s.Transform{X: m.X, Y: m.Y, XPercent: m.XPercent, YPercent: m.YPercent, Scale: m.Scale, Rotate: m.Rotate}), s.Opacity(m.Opacity), s.Collapse(m.Collapse), s.Blur(m.Blur))
}
func (e Element) Transition(t ElementTransition) Element {
	if t.Duration < 0 {
		return e
	}
	if t.Colors && (e.id.kind == "button-label" || e.id.kind == "primary") {
		e.localButtonColors()
	}
	tr := &n.Transition{Position: t.Position, Size: t.Size, Colors: t.Colors, Shadow: t.Shadows, Width: t.Width, Height: t.Height, ExitDuration: t.ExitDuration, ExitEase: t.ExitEase, ExitDelay: t.ExitDelay, AfterExits: t.AfterExits, Match: t.Match, Fly: t.Fly, ScaleContent: t.ScaleContent}
	if t.Animation != nil {
		tr.Animation = *t.Animation
	} else {
		tr.Animation = Animation{Duration: t.Duration, Ease: t.Ease}
		if tr.Animation.Duration == 0 {
			tr.Animation.Duration = MotionLayoutDuration
		}
	}
	if t.Enter != nil {
		e.style(s.Enter(t.Enter.attrs()))
		tr.Flip = t.Enter.Flip
	}
	if t.Exit != nil {
		e.style(s.Exit(t.Exit.attrs()))
		tr.Flip = tr.Flip || t.Exit.Flip
	}
	return e.style(n.Animate(tr))
}
func (e Element) AnimatePose(p Pose, a Animation) Element {
	return e.style(n.Animate(&n.Transition{Animation: a, Pose: true, Opacity: true}), s.Pose(s.Transform{X: p.X, Y: p.Y, XPercent: p.XPercent, YPercent: p.YPercent, Scale: p.Scale, Rotate: p.Rotate}), s.Opacity(1-p.Fade))
}

type floatKey struct{ k any }
type colorKey struct{ k any }

func (e Element) AnimateTo(key any, v float32, a Animation) float32 {
	x := *Local(e, floatKey{key}, func() *n.Animated { return n.NewAnimated(v, a) })
	if x.Target() != v {
		x.Animate(v, a)
	}
	if !x.Settled() {
		e.c.AnimationFrame()
	}
	return x.Peek()
}
func (e Element) Jump(key any, v float32) float32 {
	x := *Local(e, floatKey{key}, func() *n.Animated { return n.NewAnimated(v, n.Smooth) })
	x.Jump(v)
	return v
}
func (e Element) Animate(key any, v float32, d time.Duration) float32 {
	if d <= 0 {
		return e.Jump(key, v)
	}
	return e.AnimateTo(key, v, Animation{Duration: d})
}
func (e Element) AnimateColor(key any, v Color, a Animation) Color {
	x := *Local(e, colorKey{key}, func() *n.AnimatedColor { return n.NewAnimatedColor(v, a) })
	if x.Target() != v {
		x.Animate(v, a)
	}
	if !x.Settled() {
		e.c.AnimationFrame()
	}
	return x.Peek()
}
