// Package colorutil provides the shared color math for theme and inline pickers.
package colorutil

import "math"

// Adapted from the Cra theme model (MIT, Copyright (c) 2026 Victor Kildahl).
// HSB returns a color's hue in degrees, saturation and brightness.
func HSB(r, g, b float64) (h, s, v float64) {
	mx, mn := max(r, g, b), min(r, g, b)
	d := mx - mn
	if d > 1e-5 {
		switch mx {
		case r:
			h = math.Mod((g-b)/d, 6)
		case g:
			h = (b-r)/d + 2
		default:
			h = (r-g)/d + 4
		}
		h = math.Mod(h*60+360, 360)
	}
	if mx > 0 {
		s = d / mx
	}
	return h, s, mx
}

// FromHSB returns the channels of a hue in degrees (any, wrapped),
// saturation and brightness.
func FromHSB(h, s, v float64) (r, g, b float64) {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	s, v = min(1, max(0, s)), min(1, max(0, v))
	i := math.Floor(h)
	f := h - i
	p, q, t := v*(1-s), v*(1-f*s), v*(1-(1-f)*s)
	switch int(i) % 6 {
	case 0:
		return v, t, p
	case 1:
		return q, v, p
	case 2:
		return p, v, t
	case 3:
		return p, q, v
	case 4:
		return t, p, v
	}
	return v, p, q
}
