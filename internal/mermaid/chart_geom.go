package mermaid

import (
	"math"
	"strconv"
	"strings"
)

// appendCubicArc appends cubic Bezier curves approximating a circular arc from
// angle a0 to a1 (radians) around (cx, cy) with radius r. The caller must have
// positioned the current point at (cx + r*cos(a0), cy + r*sin(a0)).
func appendCubicArc(v []PathVerb, cx, cy, r float32, a0, a1 float64) []PathVerb {
	sweep := a1 - a0
	if math.Abs(sweep) < 1e-6 {
		return v
	}
	steps := max(1, int(math.Ceil(math.Abs(sweep)/(math.Pi/2))))
	d := sweep / float64(steps)
	k := (4.0 / 3.0) * math.Tan(d/4.0)
	rf := float64(r)
	cxf, cyf := float64(cx), float64(cy)
	for i := range steps {
		t0 := a0 + float64(i)*d
		t1 := t0 + d
		c0, s0 := math.Cos(t0), math.Sin(t0)
		c1, s1 := math.Cos(t1), math.Sin(t1)
		p1 := [2]float32{float32(cxf + rf*(c0-k*s0)), float32(cyf + rf*(s0+k*c0))}
		p2 := [2]float32{float32(cxf + rf*(c1+k*s1)), float32(cyf + rf*(s1-k*c1))}
		end := [2]float32{float32(cxf + rf*c1), float32(cyf + rf*s1)}
		v = append(v, PathVerb{Op: 'C', P: [3][2]float32{p1, p2, end}})
	}
	return v
}

// circleVerbs returns a closed cubic-Bezier circle centered at (cx, cy).
func circleVerbs(cx, cy, r float32) []PathVerb {
	v := make([]PathVerb, 0, 6)
	v = append(v, PathVerb{Op: 'M', P: [3][2]float32{{cx + r, cy}}})
	v = appendCubicArc(v, cx, cy, r, 0, 2*math.Pi)
	v = append(v, PathVerb{Op: 'Z'})
	return v
}

// roundCornersRectVerbs builds a closed path for a rectangle with per-corner
// radii [topLeft, topRight, bottomRight, bottomLeft].
func roundCornersRectVerbs(x, y, w, h float32, rad [4]float32) []PathVerb {
	if w <= 0 || h <= 0 {
		return nil
	}
	maxR := min(w/2, h/2)
	for i := range rad {
		rad[i] = max(0, min(rad[i], maxR))
	}
	tl, tr, br, bl := rad[0], rad[1], rad[2], rad[3]
	const kappa float32 = 0.55228475
	v := make([]PathVerb, 0, 10)
	v = append(v, PathVerb{Op: 'M', P: [3][2]float32{{x + tl, y}}})
	v = append(v, PathVerb{Op: 'L', P: [3][2]float32{{x + w - tr, y}}})
	if tr > 0 {
		k := tr * kappa
		v = append(v, PathVerb{Op: 'C', P: [3][2]float32{
			{x + w - tr + k, y},
			{x + w, y + tr - k},
			{x + w, y + tr},
		}})
	}
	v = append(v, PathVerb{Op: 'L', P: [3][2]float32{{x + w, y + h - br}}})
	if br > 0 {
		k := br * kappa
		v = append(v, PathVerb{Op: 'C', P: [3][2]float32{
			{x + w, y + h - br + k},
			{x + w - br + k, y + h},
			{x + w - br, y + h},
		}})
	}
	v = append(v, PathVerb{Op: 'L', P: [3][2]float32{{x + bl, y + h}}})
	if bl > 0 {
		k := bl * kappa
		v = append(v, PathVerb{Op: 'C', P: [3][2]float32{
			{x + bl - k, y + h},
			{x, y + h - bl + k},
			{x, y + h - bl},
		}})
	}
	v = append(v, PathVerb{Op: 'L', P: [3][2]float32{{x, y + tl}}})
	if tl > 0 {
		k := tl * kappa
		v = append(v, PathVerb{Op: 'C', P: [3][2]float32{
			{x, y + tl - k},
			{x + tl - k, y},
			{x + tl, y},
		}})
	}
	v = append(v, PathVerb{Op: 'Z'})
	return v
}

func lineVerbs(x0, y0, x1, y1 float32) []PathVerb {
	return []PathVerb{
		{Op: 'M', P: [3][2]float32{{x0, y0}}},
		{Op: 'L', P: [3][2]float32{{x1, y1}}},
	}
}

func formatChartNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	if math.Abs(v) < 1e-9 {
		return "0"
	}
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func unquoteMermaidText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if s[0] == '"' && s[len(s)-1] == '"' {
			inner := s[1 : len(s)-1]
			inner = strings.ReplaceAll(inner, `""`, `"`)
			inner = strings.ReplaceAll(inner, `\"`, `"`)
			return inner
		}
		if s[0] == '\'' && s[len(s)-1] == '\'' {
			inner := s[1 : len(s)-1]
			inner = strings.ReplaceAll(inner, `\'`, `'`)
			return inner
		}
	}
	return s
}

// niceAxisTicks computes human-readable bounds and tick values covering [minV, maxV].
func niceAxisTicks(minV, maxV float64, targetSteps int) (lo, hi float64, ticks []float64) {
	if targetSteps < 2 {
		targetSteps = 4
	}
	if maxV < minV {
		minV, maxV = maxV, minV
	}
	if math.Abs(maxV-minV) < 1e-9 {
		if minV == 0 {
			return 0, 4, []float64{0, 1, 2, 3, 4}
		}
		pad := math.Abs(minV) * 0.25
		minV -= pad
		maxV += pad
	}
	rawStep := (maxV - minV) / float64(targetSteps)
	mag := math.Pow(10, math.Floor(math.Log10(rawStep)))
	norm := rawStep / mag
	var niceNorm float64
	switch {
	case norm <= 1:
		niceNorm = 1
	case norm <= 2:
		niceNorm = 2
	case norm <= 2.5:
		niceNorm = 2.5
	case norm <= 5:
		niceNorm = 5
	default:
		niceNorm = 10
	}
	step := niceNorm * mag
	if step <= 0 {
		step = 1
	}
	lo = math.Floor(minV/step+1e-9) * step
	hi = math.Ceil(maxV/step-1e-9) * step
	if hi <= lo {
		hi = lo + step
	}
	for v := lo; v <= hi+step*0.01; v += step {
		if math.Abs(v) < step*1e-6 {
			v = 0
		}
		ticks = append(ticks, v)
	}
	return lo, hi, ticks
}

// explicitAxisTicks divides a user-specified [lo, hi] range into clean ticks
// preserving exact lo and hi endpoints.
func explicitAxisTicks(lo, hi float64) []float64 {
	span := hi - lo
	if span <= 0 {
		return []float64{lo}
	}
	steps := 4
	for _, cand := range []int{4, 5, 3, 6} {
		step := span / float64(cand)
		mag := math.Pow(10, math.Floor(math.Log10(step)))
		scaled := step / mag
		if math.Abs(scaled-math.Round(scaled)) < 1e-6 || math.Abs(scaled*2-math.Round(scaled*2)) < 1e-6 {
			steps = cand
			break
		}
	}
	ticks := make([]float64, steps+1)
	for i := 0; i <= steps; i++ {
		v := lo + span*float64(i)/float64(steps)
		if math.Abs(v) < span*1e-9 {
			v = 0
		}
		ticks[i] = v
	}
	ticks[0] = lo
	ticks[steps] = hi
	return ticks
}
