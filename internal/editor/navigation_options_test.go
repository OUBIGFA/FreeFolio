package editor

import (
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
	"time"
)

func TestOutlineLeftWidthAndDensity(t *testing.T) {
	e := New("# Title\n\n## Topic\n\nBody\n")
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 1600, Column: 560, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}, OutlineLeft: true, OutlineWidth: 320, OutlineDensity: "comfortable"})
	}, 1600, 700)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if e.outlineState.width != 320 || e.outlineState.rowHeight != 36 {
		t.Fatalf("outline %+v", e.outlineState)
	}
	if !e.outlineState.left || e.outlineState.width > e.padding {
		t.Fatalf("outline overlaps content: padding %g", e.padding)
	}
}

func TestMinimapShowsOnlyInFreeMarginAndNavigates(t *testing.T) {
	e := New("# Title\n\n" + strings.Repeat("Paragraph\n\n", 140))
	width := float32(1400)
	tt := ui.NewTester(func(c *ui.Context) { View(c, e, Options{Width: width, Column: 700, Theme: c.Theme(), Minimap: true}) }, 1400, 700)
	tt.Frame()
	if e.minimap.room == 0 {
		t.Fatal("minimap missing")
	}
	track, thumb := e.minimapGeometry()
	if got := minimapScrollFor(track.Y+track.H, track.Y, track.H, thumb.H, thumb.H/2, e.outlineState.scrollMax); got != e.outlineState.scrollMax {
		t.Fatal(got)
	}
	width = 560
	tt.Frame()
	if e.minimap.room != 0 {
		t.Fatal("minimap covered narrow content")
	}
}
