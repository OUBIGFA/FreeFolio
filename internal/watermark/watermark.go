// Package watermark holds the export watermark the user sets once in the
// settings: a line of text or a picture, its corner, size and opacity. It
// places and blends the mark into exported pictures and writes it into SVG;
// shaping the text into pixels is left to the UI layer, which has the fonts.
package watermark

import (
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// Kinds of mark.
const (
	KindText  = "text"
	KindImage = "image"
)

// Positions are where the mark sits, in reading order of a 3×3 grid.
var Positions = []string{"top-left", "top", "top-right", "left", "center", "right", "bottom-left", "bottom", "bottom-right"}

// Defaults and bounds of the adjustable values.
const (
	DefaultPosition = "bottom-right"
	DefaultSize     = 20.0
	MinSize         = 5.0
	MaxSize         = 60.0
	DefaultOpacity  = 0.5
	MinOpacity      = 0.1
	// marginShare is the gap to the picture's edges, a share of its shorter
	// side, so the mark keeps its place across sizes.
	marginShare = 0.03
)

// Settings is the watermark as saved in the preferences. Zero values are
// the defaults: off, text, bottom right, 20% wide, half opaque, light.
type Settings struct {
	Enabled bool   `json:"enabled,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Text    string `json:"text,omitempty"`
	// Image is the absolute path of a PNG or JPEG on this computer.
	Image    string `json:"image,omitempty"`
	Position string `json:"position,omitempty"`
	// Size is the mark's width as a percentage of the picture's width.
	Size float64 `json:"size,omitempty"`
	// Opacity is from MinOpacity to 1.
	Opacity float64 `json:"opacity,omitempty"`
	// Dark draws text in black instead of white, for light pictures.
	Dark bool `json:"dark,omitempty"`
}

// Normalized fills in defaults and clamps values a hand-edited file may
// have put out of range.
func (s Settings) Normalized() Settings {
	if s.Kind != KindImage {
		s.Kind = KindText
	}
	s.Text = strings.TrimSpace(s.Text)
	if !validPosition(s.Position) {
		s.Position = DefaultPosition
	}
	if s.Size == 0 || math.IsNaN(s.Size) {
		s.Size = DefaultSize
	}
	s.Size = min(MaxSize, max(MinSize, s.Size))
	if s.Opacity == 0 || math.IsNaN(s.Opacity) {
		s.Opacity = DefaultOpacity
	}
	s.Opacity = min(1, max(MinOpacity, s.Opacity))
	return s
}

// Active reports whether exports get a mark: it is on and has something
// to draw.
func (s Settings) Active() bool {
	s = s.Normalized()
	return s.Enabled && (s.Kind == KindText && s.Text != "" || s.Kind == KindImage && s.Image != "")
}

func validPosition(p string) bool {
	for _, q := range Positions {
		if p == q {
			return true
		}
	}
	return false
}

// Width is the mark's width on a picture w wide.
func (s Settings) Width(w int) int {
	return max(1, int(math.Round(float64(w)*s.Normalized().Size/100)))
}

// Place is the top-left corner of a mw×mh mark on a w×h picture.
func Place(w, h, mw, mh int, position string) image.Point {
	m := int(math.Round(float64(min(w, h)) * marginShare))
	x := []int{m, (w - mw) / 2, w - mw - m}
	y := []int{m, (h - mh) / 2, h - mh - m}
	i := 8
	for k, p := range Positions {
		if p == position {
			i = k
		}
	}
	return image.Pt(x[i%3], y[i/3])
}

// Blend draws mark onto dst at its place, at the settings' opacity. dst
// is changed in place.
func Blend(dst draw.Image, mark image.Image, s Settings) {
	s = s.Normalized()
	b := dst.Bounds()
	mb := mark.Bounds()
	at := Place(b.Dx(), b.Dy(), mb.Dx(), mb.Dy(), s.Position).Add(b.Min)
	r := image.Rectangle{Min: at, Max: at.Add(mb.Size())}
	draw.DrawMask(dst, r, mark, mb.Min, image.NewUniform(color.Alpha{A: uint8(math.Round(s.Opacity * 255))}), image.Point{}, draw.Over)
}

// TextMark colours a coverage mask (white text on black, as the UI layer
// renders it) into a mark: white or black text, transparent elsewhere.
func TextMark(coverage image.Image, dark bool) *image.NRGBA {
	b := coverage.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	var ink uint8 = 255
	if dark {
		ink = 0
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			g := color.GrayModel.Convert(coverage.At(x, y)).(color.Gray).Y
			o := out.PixOffset(x-b.Min.X, y-b.Min.Y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = ink, ink, ink, g
		}
	}
	return out
}

// ScaleMark resizes a picture mark to width, keeping its proportions.
func ScaleMark(src image.Image, width int) *image.NRGBA {
	b := src.Bounds()
	height := max(1, int(math.Round(float64(b.Dy())*float64(width)/float64(max(1, b.Dx())))))
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	xdraw.CatmullRom.Scale(out, out.Bounds(), src, b, draw.Src, nil)
	return out
}

// SVG is the mark as an SVG group for a drawing w×h user units with its
// origin at (x, y). Text is set in the system's sans-serif with a height
// that makes it about Size% of the width; a picture mark is embedded as a
// data URL, imageMIME its type, with the picture's own proportions iw×ih.
func SVG(s Settings, x, y, w, h float64, picture []byte, imageMIME string, iw, ih int) string {
	s = s.Normalized()
	if !s.Active() {
		return ""
	}
	mw := w * s.Size / 100
	if s.Kind == KindImage {
		if len(picture) == 0 || iw <= 0 || ih <= 0 {
			return ""
		}
		mh := mw * float64(ih) / float64(iw)
		at := placeF(w, h, mw, mh, s.Position)
		return fmt.Sprintf(`<g class="freefolio-watermark" opacity="%.2f"><image x="%.2f" y="%.2f" width="%.2f" height="%.2f" href="data:%s;base64,%s"/></g>`,
			s.Opacity, x+at[0], y+at[1], mw, mh, imageMIME, base64.StdEncoding.EncodeToString(picture))
	}
	// textLength fits the text to the mark's width whatever font the viewer
	// has; the font size follows from an average glyph about 0.6 em wide,
	// CJK about 1 em.
	ems := 0.0
	for _, r := range s.Text {
		if r > 0x2E80 {
			ems++
		} else {
			ems += 0.6
		}
	}
	size := mw / max(1, ems)
	mh := size * 1.2
	at := placeF(w, h, mw, mh, s.Position)
	fill := "#ffffff"
	if s.Dark {
		fill = "#000000"
	}
	return fmt.Sprintf(`<g class="freefolio-watermark" opacity="%.2f"><text x="%.2f" y="%.2f" font-family="sans-serif" font-size="%.2f" fill="%s" textLength="%.2f" lengthAdjust="spacingAndGlyphs" dominant-baseline="hanging">%s</text></g>`,
		s.Opacity, x+at[0], y+at[1]+size*0.1, size, fill, mw, html.EscapeString(s.Text))
}

func placeF(w, h, mw, mh float64, position string) [2]float64 {
	m := math.Min(w, h) * marginShare
	xs := []float64{m, (w - mw) / 2, w - mw - m}
	ys := []float64{m, (h - mh) / 2, h - mh - m}
	i := 8
	for k, p := range Positions {
		if p == position {
			i = k
		}
	}
	return [2]float64{xs[i%3], ys[i/3]}
}
