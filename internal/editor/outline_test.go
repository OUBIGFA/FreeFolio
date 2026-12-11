package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Wide blocks must not hide behind the outline, including on locked pages.
func TestOutlineCollapsesAroundVisibleWideTable(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		for _, column := range []float32{560, 820, 1100} {
			t.Run(fmt.Sprintf("locked=%t/column=%g", readOnly, column), func(t *testing.T) {
				table := "| A | B | C | D |\n| --- | --- | --- | --- |\n|" + strings.Repeat(strings.Repeat("wide text ", 8)+"|", 4) + "\n\n"
				e := New("# Title\n\n## Before\n\n" + strings.Repeat("Body text.\n\n", 30) + "## Table\n\n" + table + "## After\n\n" + strings.Repeat("More text.\n\n", 30))
				e.ReadOnly = readOnly
				open := true
				tt := ui.NewTester(func(c *ui.Context) {
					w, _ := c.Size()
					View(c, e, Options{Width: w, Column: column, Theme: c.Theme(), Outline: open, SetOutline: func(v bool) { open = v }})
				}, 1600, 650)
				tt.Frame()
				tt.Frame()
				if !e.OutlineOpen() {
					t.Fatal("an offscreen table collapsed the outline")
				}
				var tableRect ui.Rect
				for _, d := range e.decorations {
					if d.kind == "table" {
						tableRect = d.rect
						break
					}
				}
				if tableRect.W <= 1300 || tableRect.Y <= 650 {
					t.Fatalf("expected a wide offscreen table, got %+v", tableRect)
				}
				padding := e.padding
				e.Scroll.Y = tableRect.Y - 100
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if e.OutlineOpen() || tt.HasText("收起目录") {
					t.Fatal("the outline still covers the visible table")
				}
				if !open || e.padding != padding {
					t.Fatal("automatic collapse changed the saved preference or writing column")
				}
				if err := tt.Click("展开目录"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				tt.Frame()
				if !e.OutlineOpen() || !tt.HasText("跳到 Table") {
					t.Fatal("the collapsed outline cannot be opened temporarily")
				}
				tt.Move(100, 400)
				tt.Key(0, ui.KeyEscape)
				e.Scroll.Y = 0
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if !e.OutlineOpen() {
					t.Fatal("the outline did not return after the wide table left the viewport")
				}
				e.Scroll.Y = tableRect.Y - 100
				tt.Frame()
				if e.OutlineOpen() {
					t.Fatal("returning to the wide table kept the outline open")
				}
				tt.SetSize(2800, 650)
				tt.Advance(time.Second)
				tt.Frame()
				if !e.OutlineOpen() {
					t.Fatal("the outline did not use the clear margin after widening the window")
				}
			})
		}
	}
}

func TestOutlineSelectionAndHoverKeepRowGap(t *testing.T) {
	md := "# Title\n\n## Alpha\n\nBody.\n\n## Beta\n\nMore body.\n"
	for _, tc := range []struct {
		name    string
		width   int
		density string
		dark    bool
	}{
		{name: "default-light", width: 1400, density: "", dark: false},
		{name: "default-dark", width: 1400, density: "", dark: true},
		{name: "compact-light", width: 1400, density: "compact", dark: false},
		{name: "comfortable-dark", width: 1400, density: "comfortable", dark: true},
		{name: "floating-light", width: 700, density: "", dark: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(md)
			open := true
			tt := ui.NewTester(func(c *ui.Context) {
				w, _ := c.Size()
				View(c, e, Options{
					Width:          w,
					Theme:          c.Theme(),
					Outline:        open,
					OutlineDensity: tc.density,
					SetOutline:     func(o bool) { open = o },
				})
			}, tc.width, 650)
			tt.SetDark(tc.dark)
			tt.Frame()
			if tc.width == 700 {
				if err := tt.Click("展开目录"); err != nil {
					t.Fatal(err)
				}
				tt.Move(10, 10)
				tt.Advance(time.Second)
				tt.Frame()
			}
			first, ok1 := tt.Find("跳到 Title")
			second, ok2 := tt.Find("跳到 Alpha")
			if !ok1 || !ok2 {
				t.Fatalf("missing outline rows: first=%v second=%v", ok1, ok2)
			}
			gap := second.Y - (first.Y + first.H)
			if gap != outlineRowGap {
				t.Fatalf("outline row gap = %g, want %d", gap, outlineRowGap)
			}

			// Hover the active row: it must keep its single active fill without extra hover tint.
			tt.Move(10, 10)
			tt.Frame()
			restImg := tt.Image()
			activeRest := restImg.RGBAAt(int(first.X+4), int(first.Y+first.H/2))
			gapBg := restImg.RGBAAt(int(first.X+first.W/2), int(first.Y+first.H+gap/2))
			if activeRest == gapBg {
				t.Fatalf("active outline row fill equals background: %v", activeRest)
			}

			tt.Move(first.X+4, first.Y+first.H/2)
			tt.Frame()
			hoverActiveImg := tt.Image()
			activeHovered := hoverActiveImg.RGBAAt(int(first.X+4), int(first.Y+first.H/2))
			if activeHovered != activeRest {
				t.Fatalf("hovering active outline row changed its fill from %v to %v", activeRest, activeHovered)
			}

			// Hover the adjacent row: the gap between active and hovered rows stays clear.
			tt.Move(second.X+4, second.Y+second.H/2)
			tt.Frame()
			hoverNextImg := tt.Image()
			nextHovered := hoverNextImg.RGBAAt(int(second.X+4), int(second.Y+second.H/2))
			if nextHovered == gapBg {
				t.Fatalf("hovered outline row fill equals background: %v", nextHovered)
			}
			for _, x := range []int{int(first.X + 4), int(first.X + first.W/2), int(first.X + first.W - 4)} {
				got := hoverNextImg.RGBAAt(x, int(first.Y+first.H+gap/2))
				if got != gapBg {
					t.Fatalf("gap pixel at x=%d is %v, want background %v (active=%v hovered=%v)", x, got, gapBg, activeRest, nextHovered)
				}
			}
		})
	}
}
