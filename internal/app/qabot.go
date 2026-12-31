package app

import (
	"math"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

const (
	qaLoaderBoxW         = 20
	qaLoaderBoxH         = 20
	qaRingSpinnerSize    = 15.0
	qaBarsSpinnerSize    = 16.0
	qaDotsSpinnerSize    = 16.0
	qaLoaderMorphDur     = ui.MotionControlDuration
	qaLoaderCyclePeriod  = 4500 * time.Millisecond
	qaLoaderReducedPhase = 0.55
)

// qaLoaderState keeps per-turn svg-spinners playback and crossfade state.
type qaLoaderState struct {
	initialized bool
	origin      time.Time
	baseOffset  int
	manualStep  int
	style       qaLoaderStyle
	prevStyle   qaLoaderStyle
	morphAt     time.Time
	morphing    bool
}

// loaderStyle picks a calm minimalist loader for OneBot's live phase so long
// runs stay legible without layout shift or competing motion.
func (t *qaTurn) loaderStyle(now time.Time) qaLoaderStyle {
	if t.retrying {
		return loaderRingResize
	}
	if t.thinking {
		return loaderDotsFade
	}
	for i := len(t.steps) - 1; i >= 0; i-- {
		st := t.steps[i]
		if st.done {
			continue
		}
		switch st.call.Name {
		case agent.ToolRead, agent.ToolOutline, agent.ToolLinks:
			return loaderBarsFade
		case agent.ToolSearch, agent.ToolGrep, agent.ToolGlob, "edit", "write", "patch":
			if (t.loader.baseOffset+i)%2 == 0 {
				return loaderRingResize
			}
			return loaderDotsFade
		}
	}
	cycle := [3]qaLoaderStyle{loaderRingResize, loaderBarsFade, loaderDotsFade}
	slot := t.loader.baseOffset
	if !t.loader.origin.IsZero() && !now.Before(t.loader.origin) {
		slot += int(now.Sub(t.loader.origin) / qaLoaderCyclePeriod)
	}
	return cycle[slot%len(cycle)]
}

func qaLoaderColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Accent
	}
	return t.Accent.Alpha(0.92)
}

func paintRingSpinner(p *ui.Painter, box ui.Rect, size, tSec, opacity float64, col ui.Color) {
	arc := ringResizeArc(tSec)
	cx := float64(box.X) + float64(box.W)/2
	cy := float64(box.Y) + float64(box.H)/2
	strokeW := float32(max(1.5, size*0.125))
	radius := (size - float64(strokeW)) / 2

	const segments = 24
	var path ui.Path
	path.Cap(ui.RoundCap)
	for i := 0; i <= segments; i++ {
		ang := arc.startAngle + arc.sweepAngle*(float64(i)/segments)
		x := float32(cx + radius*math.Cos(ang))
		y := float32(cy + radius*math.Sin(ang))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	p.StrokePath(&path, strokeW, col.Alpha(float32(opacity)))
}

func paintLoaderStyle(p *ui.Painter, box ui.Rect, style qaLoaderStyle, tSec, opacity float64, col ui.Color) {
	if opacity <= 0.01 {
		return
	}
	switch style {
	case loaderRingResize:
		paintRingSpinner(p, box, qaRingSpinnerSize, tSec, opacity, col)
	case loaderBarsFade:
		bars := barsScaleFadeBars(qaBarsSpinnerSize, tSec)
		ox := float64(box.X) + (float64(box.W)-qaBarsSpinnerSize)/2
		oy := float64(box.Y) + (float64(box.H)-qaBarsSpinnerSize)/2
		for _, bar := range bars {
			rad := float32(bar.w / 2)
			p.Fill(ui.Rect{
				X: float32(ox + bar.x),
				Y: float32(oy + bar.y),
				W: float32(bar.w),
				H: float32(bar.h),
			}, col.Alpha(float32(bar.alpha*opacity)), rad)
		}
	case loaderDotsFade:
		dots := threeDotsFadeDots(qaDotsSpinnerSize, tSec)
		ox := float64(box.X) + (float64(box.W)-qaDotsSpinnerSize)/2
		oy := float64(box.Y) + (float64(box.H)-qaDotsSpinnerSize)/2
		for _, d := range dots {
			rad := float32(d.r)
			cx := float32(ox + d.cx)
			cy := float32(oy + d.cy)
			p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, col.Alpha(float32(d.alpha*opacity)), rad)
		}
	}
}

// qaLoader renders the minimalist svg-spinners status indicator via MyGo vector primitives.
// Styles adapt to OneBot's live phase and smoothly crossfade; clicking cycles
// through Ring Resize, Bars Scale Fade, and 3 Dots Fade.
func qaLoader(c *ui.Context, s *qaLoaderState, desired qaLoaderStyle) ui.Element {
	now := c.Now()
	if !s.initialized {
		s.initialized = true
		s.origin = now
		s.style = desired
	}
	reduced := c.Preferences().ReduceMotion
	box := ui.Box(c.Key("qa-thinking-loader")).Size(qaLoaderBoxW, qaLoaderBoxH).Shrink(0).Radius(8).
		Focusable().Role(ui.RoleButton).Label(i18n.T("切换思考动效")).Tooltip(i18n.T("切换思考动效")).Cursor(ui.CursorPointer)
	if box.Focused() {
		box.Border(1, c.Theme().Accent)
	}
	if box.Clicked() {
		s.manualStep++
		next := s.style.next()
		if !reduced {
			s.prevStyle = s.style
			s.morphAt = now
			s.morphing = true
		}
		s.style = next
	} else {
		target := desired
		if s.manualStep > 0 {
			target = qaLoaderStyle((int(desired) + s.manualStep) % int(loaderStyleCount))
		}
		if target != s.style {
			if !reduced {
				s.prevStyle = s.style
				s.morphAt = now
				s.morphing = true
			}
			s.style = target
		}
	}

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if !box.InView() {
			return
		}
		col := qaLoaderColor(p.Theme())
		if reduced {
			paintLoaderStyle(p, r, s.style, qaLoaderReducedPhase, 1, col)
			return
		}
		pNow := p.Now()
		tSec := max(0.0, pNow.Sub(s.origin).Seconds()) + qaLoaderReducedPhase

		if s.morphing {
			f := pNow.Sub(s.morphAt).Seconds() / qaLoaderMorphDur.Seconds()
			if f >= 1 {
				s.morphing = false
			} else {
				f = max(0.0, f)
				ease := f * f * (3 - 2*f)
				paintLoaderStyle(p, r, s.prevStyle, tSec, 1-ease, col)
				paintLoaderStyle(p, r, s.style, tSec, ease, col)
				p.AnimationFrame()
				return
			}
		}
		paintLoaderStyle(p, r, s.style, tSec, 1, col)
		p.AnimationFrame()
	})
	return box
}

// qaStepSpinner draws a compact 12.5 DIP ring-resize spinner for an active tool step.
func qaStepSpinner(c *ui.Context, key string) ui.Element {
	reduced := c.Preferences().ReduceMotion
	box := ui.Box(c.Key(key)).Size(16, 16).Center().Shrink(0)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if !box.InView() {
			return
		}
		col := qaLoaderColor(p.Theme())
		if reduced {
			paintRingSpinner(p, r, 12.5, qaLoaderReducedPhase, 1, col)
			return
		}
		tSec := float64(p.Now().UnixNano()) / 1e9
		paintRingSpinner(p, r, 12.5, tSec, 1, col)
		p.AnimationFrame()
	})
	return box
}
