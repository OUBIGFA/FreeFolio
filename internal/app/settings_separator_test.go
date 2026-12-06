package app

import (
	"fmt"
	"image"
	"image/color"
	"testing"
)

// TestSettingsCardsHaveNoEdgeSeparators renders every settings page tall
// enough to show all of its rows and fails when a hairline sits directly
// against a card's top or bottom edge. Separators belong only between rows;
// one before the first row or after the last row is a stray line.
func TestSettingsCardsHaveNoEdgeSeparators(t *testing.T) {
	// Light mode only: separators come from the same layout in both modes.
	for _, dark := range []bool{false} {
		for _, tab := range settingsTabs() {
			subs := []int{0}
			if tab.id == tabResources {
				subs = []int{0, 1, 2, 3, 4, 5, 6}
			}
			for _, sub := range subs {
				name := fmt.Sprintf("%s/%d/dark=%v", tab.id, sub, dark)
				t.Run(name, func(t *testing.T) {
					a, tt := newTestApp(t)
					tt.SetSize(1240, 4200)
					tt.SetDark(dark)
					a.resources.tab = sub
					a.openSettings(tab.id)
					for range 4 {
						tt.Frame()
					}
					if hit := edgeSeparator(tt.Image()); hit != "" {
						t.Fatal(hit)
					}
				})
			}
		}
	}
}

// edgeSeparator reports a horizontal hairline at least 300 px wide whose
// only neighbor within 10 px, above or below, is a different uniform fill:
// the card's edge with the page showing through.
func edgeSeparator(im *image.RGBA) string {
	b := im.Bounds()
	same := func(p, q color.RGBA, tol int) bool {
		d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
		return d(p.R, q.R) <= tol && d(p.G, q.G) <= tol && d(p.B, q.B) <= tol
	}
	at := func(x, y int) color.RGBA { return im.RGBAAt(x, y) }
	for y := b.Min.Y + 12; y < b.Max.Y-12; y++ {
		for x := b.Min.X; x < b.Max.X; {
			above, line, below := at(x, y-1), at(x, y), at(x, y+1)
			if !same(above, below, 3) || same(line, above, 6) {
				x++
				continue
			}
			x0 := x
			for x < b.Max.X && same(at(x, y), line, 6) && same(at(x, y-1), above, 3) && same(at(x, y+1), above, 3) {
				x++
			}
			if x-x0 < 300 {
				continue
			}
			fill := above
			samples := make([]int, 0, 12)
			for i := range 12 {
				samples = append(samples, x0+(x-x0)/10+i*(x-x0)*8/10/11)
			}
			for _, dir := range []int{1, -1} {
				for k := 2; k <= 10; k++ {
					yy := y + dir*k
					first := at(samples[0], yy)
					uniform, plain := true, true
					for _, sx := range samples {
						p := at(sx, yy)
						uniform = uniform && same(p, first, 3)
						plain = plain && same(p, fill, 3)
					}
					if plain {
						continue
					}
					next := at(samples[0], yy+dir)
					if uniform && !same(next, fill, 3) {
						side := "after the last row"
						if dir < 0 {
							side = "before the first row"
						}
						return fmt.Sprintf("separator %s at y=%d, x=%d–%d", side, y, x0, x)
					}
					break
				}
			}
		}
	}
	return ""
}
