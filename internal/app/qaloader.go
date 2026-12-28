package app

// Native Go port of minimalist loaders from n3r4zzurr0/svg-spinners (Utkarsh Verma, MIT),
// pinned in third_party/svg-spinners:
// - Ring Resize (svg-css/ring-resize.svg)
// - Bars Scale Fade (svg-css/bars-scale-fade.svg)
// - 3 Dots Fade (svg-css/3-dots-fade.svg)

import (
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// qaLoaderStyle selects one of the three ported minimalist vector loaders.
type qaLoaderStyle uint8

const (
	loaderRingResize qaLoaderStyle = iota
	loaderBarsFade
	loaderDotsFade
	loaderStyleCount
)

func (s qaLoaderStyle) next() qaLoaderStyle {
	return (s + 1) % loaderStyleCount
}

type spinnerArc struct {
	startAngle float64
	sweepAngle float64
}

type spinnerBar struct {
	x, y, w, h float64
	alpha      float64
}

type spinnerDot struct {
	cx, cy, r float64
	alpha     float64
}

var spinnerEaseInOut = ui.CubicBezier(0.42, 0, 0.58, 1)

func spinnerFrac(x float64) float64 {
	return x - math.Floor(x)
}

// ringResizeArc evaluates svg-spinners/ring-resize.svg:
// 2.0s linear rotation combined with a 1.5s ease-in-out variable-length stroke arc.
func ringResizeArc(tSec float64) spinnerArc {
	const (
		rotPeriod  = 2.0
		dashPeriod = 1.5
		circ       = 2.0 * math.Pi * 9.5 // ~59.69026 in 24x24 viewBox
		maxDash    = 42.0
		midOffset  = -16.0
		endOffset  = -59.0
	)
	frameAngle := spinnerFrac(tSec/rotPeriod) * 2 * math.Pi
	p := spinnerFrac(tSec / dashPeriod)
	var dash, offset float64
	switch {
	case p < 0.475:
		u := float64(spinnerEaseInOut(float32(p / 0.475)))
		dash = maxDash * u
		offset = midOffset * u
	case p < 0.95:
		u := float64(spinnerEaseInOut(float32((p - 0.475) / 0.475)))
		dash = maxDash
		offset = midOffset + (endOffset-midOffset)*u
	default:
		dash = maxDash
		offset = endOffset
	}
	startPos := max(0.0, -offset)
	endPos := min(circ, startPos+dash)
	sweep := max(0.08, ((endPos-startPos)/circ)*2*math.Pi)
	return spinnerArc{
		startAngle: frameAngle - math.Pi/2 + (startPos/circ)*2*math.Pi,
		sweepAngle: sweep,
	}
}

// spinnerFadeEnvelope matches svg-spinners' 0.8s linear decay (0 -> 93.75%) with
// a brief smooth rebound over the last 6.25% so frames loop without harsh pops.
func spinnerFadeEnvelope(p float64) float64 {
	if p < 0.9375 {
		return 1.0 - p/0.9375
	}
	return (p - 0.9375) / 0.0625
}

// barsScaleFadeBars evaluates svg-spinners/bars-scale-fade.svg in a size x size box.
func barsScaleFadeBars(size, tSec float64) [3]spinnerBar {
	const period = 0.8
	delays := [3]float64{-0.8, -0.65, -0.5}
	barW := size * (4.0 / 24.0)
	centers := [3]float64{size * (5.0 / 24.0), size * 0.5, size * (19.0 / 24.0)}
	minH := size * (10.0 / 24.0)
	maxH := size * (19.0 / 24.0)
	var bars [3]spinnerBar
	for i, delay := range delays {
		p := spinnerFrac((tSec - delay) / period)
		env := spinnerFadeEnvelope(p)
		h := minH + (maxH-minH)*env
		bars[i] = spinnerBar{
			x:     centers[i] - barW/2,
			y:     (size - h) / 2,
			w:     barW,
			h:     h,
			alpha: 0.22 + 0.78*env,
		}
	}
	return bars
}

// threeDotsFadeDots evaluates svg-spinners/3-dots-fade.svg in a size x size box.
func threeDotsFadeDots(size, tSec float64) [3]spinnerDot {
	const period = 0.8
	delays := [3]float64{-0.8, -0.65, -0.5}
	r := size * (2.6 / 24.0)
	centers := [3]float64{size * (4.5 / 24.0), size * 0.5, size * (19.5 / 24.0)}
	var dots [3]spinnerDot
	for i, delay := range delays {
		p := spinnerFrac((tSec - delay) / period)
		env := spinnerFadeEnvelope(p)
		dots[i] = spinnerDot{
			cx:    centers[i],
			cy:    size * 0.5,
			r:     r,
			alpha: 0.22 + 0.78*env,
		}
	}
	return dots
}
