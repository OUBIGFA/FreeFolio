package dbview

import (
	"bytes"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
)

// Horizontal scrolling must leave the frozen headers on the same pixels,
// including their antialiasing. Compare only the labels, away from the edge.
func TestFrozenHeaderTextAfterHorizontalScroll(t *testing.T) {
	var state State
	var scrollX float32
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tt := ui.NewTester(func(c *ui.Context) {
		pal := paletteOf(c.Theme())
		ui.Column(c).Absolute().Left(-scrollX).Width(800).Children(func() {
			col := tableCol{prop: database.Property{ID: "title", Name: "记录标题", Type: database.PropTitle}, width: 180}
			renderTableHeaderRow(c, &state, &database.ViewConfig{}, &database.Database{}, col, nil, true,
				230, 800, scrollX, 0, 0, nil, beTablePalette(pal), Options{}, pal)
			renderTimelineHeaderRow(c, &state, 230, 570, 800, scrollX, 400, day, 10, day, 0, timelineScaleFor("day"), true, pal)
		})
	}, 400, 160)
	defer tt.Close()
	tt.Move(390, 150)
	tt.Frame()
	pixels := func(label string) []byte {
		t.Helper()
		r, found := tt.Find(label)
		if !found || r.X < 0 || r.X+r.W > 231 {
			t.Fatalf("missing frozen label %q at %v", label, r)
		}
		img := tt.Image()
		var pix []byte
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			pix = append(pix, img.Pix[img.PixOffset(12, y):img.PixOffset(210, y)]...)
		}
		return pix
	}
	for _, label := range []string{"记录标题", "名称"} {
		scrollX = 0
		tt.Frame()
		before := pixels(label)
		scrollX = 84
		tt.Frame()
		if !bytes.Equal(before, pixels(label)) {
			t.Errorf("%q changed while scrolling", label)
		}
	}
}
