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

func TestMinimapClearsScrollEndsAndBuildsBlockProfile(t *testing.T) {
	section := "# Heading One\n\nIntroductory paragraph with enough text to wrap.\n\n## Heading Two\n\n- Bullet item one\n- Bullet item two\n\n### Heading Three\n\n> Quoted line of text\n\n---\n\n```go\nfunc demo() int { return 42 }\n```\n\n"
	e := New(strings.Repeat(section, 10))
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 1400, Column: 700, Theme: c.Theme(), Minimap: true})
	}, 1400, 700)
	tt.Frame()
	if e.minimap.room == 0 {
		t.Fatal("minimap missing")
	}
	if !e.scrollEndsShown() {
		t.Fatal("expected scrollEnds to be shown on long document")
	}
	track, _ := e.minimapGeometry()
	stripTop := max(float32(0), e.minimapTop()-minimapStripPadY)
	trackBottom := stripTop + track.Y + track.H
	scrollEndsTop := e.viewport - float32(16+scrollEndsH+16)
	if trackBottom > scrollEndsTop+0.5 {
		t.Fatalf("minimap track bottom %g overlaps scrollEnds clearance %g", trackBottom, scrollEndsTop)
	}
	seen := map[minimapKind]bool{}
	for _, item := range e.minimapProfile().items {
		seen[item.kind] = true
	}
	for _, want := range []minimapKind{
		minimapKindHeading1,
		minimapKindHeading2,
		minimapKindHeading3,
		minimapKindText,
		minimapKindList,
		minimapKindQuote,
		minimapKindCard,
		minimapKindRule,
	} {
		if !seen[want] {
			t.Fatalf("minimap profile missing kind %v (seen=%v)", want, seen)
		}
	}
}
