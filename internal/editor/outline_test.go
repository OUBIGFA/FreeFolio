package editor

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func TestOutlineMotion(t *testing.T) {
	for _, tc := range []struct {
		name       string
		width      int
		dark, left bool
	}{
		{"right", 1400, false, false},
		{"left", 1400, true, true},
		{"floating", 660, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := outlineDoc()
			tt := ui.NewTesterWith(func(c *ui.Context) {
				w, _ := c.Size()
				View(c, e, Options{Width: w, Theme: c.Theme(), Outline: true, OutlineLeft: tc.left, SetOutline: func(bool) {}})
			}, tc.width, 650, ui.TesterOptions{Dark: tc.dark})
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if !e.OutlineOpen() {
				click("展开目录")
				tt.Advance(outlineSlide)
			}
			shot := func(stage string) {
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, "jump-"+tc.name+"-"+stage+".png"))
				}
			}
			// A jump starts at rest and can change direction without visiting the
			// old destination or successively selecting the intervening headings.
			click("跳到 Gamma")
			shot("start")
			tt.Advance(16 * time.Millisecond)
			first := e.Scroll.Y
			tt.Advance(112 * time.Millisecond)
			mid := e.Scroll.Y
			if first <= 0 || first > mid/10 || mid >= e.outline[3].y-24 || e.activeOutline() != 3 {
				t.Fatalf("unexpected launch: first=%g mid=%g active=%d", first, mid, e.activeOutline())
			}
			shot("moving")
			click("跳到 Alpha")
			if e.Scroll.Y != mid || e.activeOutline() != 1 {
				t.Fatalf("retarget moved page or missed selection: y=%g active=%d", e.Scroll.Y, e.activeOutline())
			}
			tt.Advance(64 * time.Millisecond)
			if e.Scroll.Y >= mid {
				t.Fatalf("still following the old target: %g >= %g", e.Scroll.Y, mid)
			}
			shot("reverse")
			tt.Advance(jumpDuration)
			landed := func(i int) {
				t.Helper()
				want := min(max(0, e.indexedOutline(i).y-24), e.outlineState.scrollMax)
				if abs32(e.Scroll.Y-want) > .5 || e.activeOutline() != i || e.outlineState.jump.id != "" {
					t.Fatalf("heading %d: y=%g want=%g active=%d jump=%+v", i, e.Scroll.Y, want, e.activeOutline(), e.outlineState.jump)
				}
			}
			landed(1)
			shot("rest")
			// A second click on the same heading must not extend the deadline.
			click("跳到 Gamma")
			tt.Advance(128 * time.Millisecond)
			click("跳到 Gamma")
			tt.Advance(jumpDuration - 128*time.Millisecond)
			landed(3)
			click("跳到 Alpha")
			tt.Advance(80 * time.Millisecond)
			tt.Scroll(float32(tc.width)/2, 330, 0, 32)
			tt.Frame()
			hand := e.Scroll.Y
			tt.Advance(jumpDuration)
			if e.Scroll.Y != hand || e.activeOutline() == 1 {
				t.Fatalf("manual scroll lost: %g -> %g", hand, e.Scroll.Y)
			}
			click("跳到 Alpha")
			tt.Advance(64 * time.Millisecond)
			tt.SetReduceMotion(true)
			tt.Frame()
			landed(1)
			click("跳到 Beta")
			tt.Frame()
			landed(2)
			shot("reduced")
			tt.Advance(ui.MotionFadeDuration)
			shot("settled")
		})
	}
}

func TestLongOutlineFollowsDocumentScroll(t *testing.T) {
	var md strings.Builder
	md.WriteString("# Title\n\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&md, "## Heading %d\n\ntext\n\n", i)
	}
	e := New(md.String())
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, e, Options{Width: w, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 650)
	tt.Frame()
	if e.outlineState.list.MaxY <= 0 {
		t.Fatalf("expected a scrollable outline, maxY=%g", e.outlineState.list.MaxY)
	}
	start := e.outlineState.list.Y
	e.Scroll.Y = e.outlineState.scrollMax
	tt.Frame()
	tt.Frame()
	if e.outlineState.list.Y <= start {
		t.Fatalf("outline did not follow the document to its end: %g -> %g", start, e.outlineState.list.Y)
	}
	if !tt.HasText("Heading 300") || tt.HasText("Heading 1") {
		t.Fatalf("outline did not show its active end: %q", tt.Texts())
	}
}

func TestOutlineMotionHermiteVelocity(t *testing.T) {
	const (
		from      = float32(10)
		to        = float32(410)
		velocity  = 1200.0
		remaining = 0.22
		t0        = 0.4
		step      = 1e-3
	)
	_, got := outlineJumpSample(from, to, velocity, t0, remaining, 640)
	before, _ := outlineJumpSample(from, to, velocity, t0-step, remaining, 640)
	after, _ := outlineJumpSample(from, to, velocity, t0+step, remaining, 640)
	numeric := (float64(after) - float64(before)) / (2 * step * remaining)
	if math.Abs(got-numeric) > 0.15 {
		t.Fatalf("rebuilt tangent velocity %g differs from curve %g", got, numeric)
	}
	_, atEnd := outlineJumpSample(from, to, velocity, 1, remaining, 640)
	if math.Abs(atEnd) > 1e-9 {
		t.Fatalf("target velocity %g is not zero", atEnd)
	}
}

func TestOutlineMotionReflowAndKeyboard(t *testing.T) {
	e := New("# Title\n\n## Start\n\n" + strings.Repeat(strings.Repeat("text ", 30)+"\n\n", 24) + "## End\n\n" + strings.Repeat("last\n\n", 28))
	e.ReadOnly = true
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, e, Options{Width: w, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 640)
	tt.Frame()
	tt.ClickAt(650, 320)
	if err := tt.Click("跳到 End"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(112 * time.Millisecond)
	tt.SetSize(610, 640)
	tt.Frame()
	tt.Advance(jumpDuration - 112*time.Millisecond)
	want := e.indexedOutline(2).y - 24
	if abs32(e.Scroll.Y-want) > .5 || e.outlineState.jump.id != "" {
		t.Fatalf("reflow lost heading: got %g want %g", e.Scroll.Y, want)
	}
	tt.SetSize(1400, 640)
	tt.Frame()
	if err := tt.Click("跳到 Start"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(96 * time.Millisecond)
	before := e.Scroll.Y
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.Frame()
	after := e.Scroll.Y
	tt.Advance(jumpDuration)
	if after <= before || e.Scroll.Y != after {
		t.Fatalf("Space did not take over: before=%g after=%g rest=%g", before, after, e.Scroll.Y)
	}
}

// Wide blocks must not hide behind the outline, including on locked pages.
func TestOutlineCollapsesAroundVisibleWideTable(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		for _, column := range []float32{560, 820, 1100} {
			t.Run(fmt.Sprintf("locked=%t/column=%g", readOnly, column), func(t *testing.T) {
				table := "| A | B | C | D |\n| --- | --- | --- | --- |\n|" + strings.Repeat("$x^2$ "+strings.Repeat("wide text ", 8)+"|", 4) + "\n\n"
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

func TestOutlineDisclosureWithoutTextMarkers(t *testing.T) {
	ed := New("# Parent\n\n## Child\n\n# Sibling\n")
	tester := ui.NewTester(func(ctx *ui.Context) {
		View(ctx, ed, Options{Width: 1400, Theme: ctx.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 650)
	tester.Frame()
	button, found := tester.Find("折叠子章节")
	if !found || tester.HasText("⌄") {
		t.Fatalf("unexpected outline disclosure: %v", tester.Texts())
	}
	row, ok := tester.Find("跳到 Parent")
	if !ok || button.X < row.X+row.W/2 || button.X+button.W > row.X+row.W-8 {
		t.Fatalf("disclosure must sit inside the trailing edge: button=%v row=%v", button, row)
	}
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "outline-expanded.png"))
	}
	tester.Move(button.X+button.W/2, button.Y+button.H/2)
	tester.Frame()
	if dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "outline-hover.png"))
	}
	if err := tester.Click("折叠子章节"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, found := tester.Find("跳到 Child"); found || tester.HasText("›") {
		t.Fatalf("collapsed outline: %v", tester.Texts())
	}
	if dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "outline-folded.png"))
	}
	if err := tester.Click("展开子章节"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, found := tester.Find("跳到 Child"); !found {
		t.Fatal("expanding did not restore child heading")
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

// Outline entries must not show redundant tooltips when their full heading text
// fits, and must reserve clearance so an overflowing outline scrollbar never
// overlaps the active heading pill.
func TestOutlineNoRedundantTooltipAndScrollbarClearsRows(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Title\n\nIntro\n\n")
	longHeading := "这是一个非常非常非常非常非常非常非常长的文档目录标题用于验证截断后按需显示悬停提示"
	b.WriteString("## Short Heading\n\nBody\n\n")
	b.WriteString("## " + longHeading + "\n\nBody\n\n")
	for i := 1; i <= 28; i++ {
		fmt.Fprintf(&b, "## Section %02d\n\nBody %02d\n\n", i, i)
	}
	ed := New(b.String())
	open := true
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, ed, Options{
			Width:      w,
			Theme:      c.Theme(),
			Outline:    open,
			SetOutline: func(o bool) { open = o },
		})
	}, 1280, 620)
	tt.Frame()
	tt.Frame()

	shortRow, ok := tt.Find("跳到 Short Heading")
	if !ok {
		t.Fatal("missing short outline row")
	}
	tt.Move(shortRow.X+shortRow.W/2, shortRow.Y+shortRow.H/2)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	// Count occurrences of "Short Heading" in Texts(): once for the heading in
	// document/outline, never an extra tooltip copy.
	beforeCount := 0
	tt.Move(10, 10)
	tt.Frame()
	for _, txt := range tt.Texts() {
		if txt == "Short Heading" {
			beforeCount++
		}
	}
	tt.Move(shortRow.X+shortRow.W/2, shortRow.Y+shortRow.H/2)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	afterCount := 0
	for _, txt := range tt.Texts() {
		if txt == "Short Heading" {
			afterCount++
		}
	}
	if afterCount != beforeCount {
		t.Fatalf("unexpected redundant tooltip on short outline row: count %d -> %d", beforeCount, afterCount)
	}

	longRow, ok := tt.Find("跳到 " + longHeading)
	if !ok {
		t.Fatal("missing long outline row")
	}
	beforeLong := 0
	tt.Move(10, 10)
	tt.Frame()
	for _, txt := range tt.Texts() {
		if txt == longHeading {
			beforeLong++
		}
	}
	tt.Move(longRow.X+longRow.W/2, longRow.Y+longRow.H/2)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	afterLong := 0
	for _, txt := range tt.Texts() {
		if txt == longHeading {
			afterLong++
		}
	}
	if afterLong <= beforeLong {
		t.Fatalf("expected truncated outline row to show tooltip, count %d -> %d", beforeLong, afterLong)
	}

	// Active title pill's right edge must stay untouched when hovering the
	// outline scroll area (overlay scrollbar sits in the right gutter).
	titleRow, ok := tt.Find("跳到 Title")
	if !ok {
		t.Fatal("missing title outline row")
	}
	tt.Move(shortRow.X+shortRow.W/2, shortRow.Y+shortRow.H/2)
	tt.Frame()
	img := tt.Image()
	mid := img.RGBAAt(int(titleRow.X+titleRow.W/2), int(titleRow.Y+titleRow.H-4))
	right := img.RGBAAt(int(titleRow.X+titleRow.W-4), int(titleRow.Y+titleRow.H-4))
	if right != mid {
		t.Fatalf("active outline pill near right edge = %+v != interior %+v; scrollbar overlaps pill", right, mid)
	}
}

// Over a cover the outline stands on a backing of the page's color, so its
// entries are as legible as on the plain page.
func TestOutlineBackingOverCover(t *testing.T) {
	for _, cover := range []bool{false, true} {
		t.Run(fmt.Sprintf("cover=%t", cover), func(t *testing.T) {
			e := New("# Title\n\n## Second\n\n## Third\n\n" + strings.Repeat("Body text.\n\n", 40))
			if cover {
				e.Engine.SetCover("gradient:" + document.CoverGradients[0])
			}
			open := true
			var bg ui.Color
			tt := ui.NewTester(func(c *ui.Context) {
				w, _ := c.Size()
				bg = c.Theme().Background
				View(c, e, Options{Width: w, Theme: c.Theme(), Outline: open, SetOutline: func(v bool) { open = v }})
			}, 1600, 700)
			tt.Frame()
			tt.Frame()
			tt.Frame()
			row, ok := tt.Find("跳到 Second")
			if !ok {
				t.Fatal("missing outline row")
			}
			if cover && row.Y+row.H > e.header.coverRect.H {
				t.Fatalf("row %v is not over the cover %v", row, e.header.coverRect)
			}
			// Left of the row's text, beside its first letter.
			px := tt.Image().RGBAAt(int(row.X+3), int(row.Y+row.H/2))
			want := [3]uint8{bg.R, bg.G, bg.B}
			for i, got := range [3]uint8{px.R, px.G, px.B} {
				if d := int(got) - int(want[i]); d < -2 || d > 2 {
					t.Fatalf("outline row stands on %v, want page color %v", px, want)
				}
			}
		})
	}
}

// The scrolled heading breadcrumb must keep symmetric safe clearance from the
// editor pane edges and avoid overlapping the outline and scrollbar in both
// right- and left-docked modes.
func TestHeadingBreadcrumbHasSafeCornerClearance(t *testing.T) {
	md := "# Title\n\n## Alpha Section\n\n" +
		strings.Repeat("Alpha paragraph content.\n\n", 18) +
		"### Beta Detail\n\n" +
		strings.Repeat("Beta paragraph content.\n\n", 24) +
		"## Gamma Section\n\n" +
		strings.Repeat("Gamma paragraph content.\n\n", 18)

	for _, tc := range []struct {
		name        string
		width       int
		outlineLeft bool
		dark        bool
	}{
		{"desktop-right-light", 1280, false, false},
		{"desktop-right-dark", 1280, false, true},
		{"narrow-floating", 680, false, false},
		{"desktop-left-light", 1280, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(md)
			open := true
			tt := ui.NewTester(func(c *ui.Context) {
				w, _ := c.Size()
				View(c, e, Options{
					Width:       w,
					Theme:       c.Theme(),
					Outline:     open,
					OutlineLeft: tc.outlineLeft,
					SetOutline:  func(v bool) { open = v },
				})
			}, tc.width, 640)
			tt.SetDark(tc.dark)
			tt.Frame()
			var betaY float32
			for idx := range e.outline {
				if item := e.indexedOutline(idx); item.text == "Beta Detail" {
					betaY = item.y
					break
				}
			}
			if betaY <= 0 {
				t.Fatalf("missing Beta Detail outline item")
			}
			e.Scroll.Y = betaY + 48
			tt.Frame()
			tt.Frame()

			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, "breadcrumb-"+tc.name+".png"))
			}
			alphaBtn, okAlpha := tt.Find("Alpha Section")
			betaBtn, okBeta := tt.Find("Beta Detail")
			if !okAlpha || !okBeta {
				t.Fatalf("missing breadcrumb buttons: alpha=%v beta=%v texts=%q", okAlpha, okBeta, tt.Texts())
			}
			// The breadcrumb container wraps the buttons with 2px vertical / 3px horizontal padding + 1px border.
			pillTop := min(alphaBtn.Y, betaBtn.Y) - 3
			pillLeft := min(alphaBtn.X, betaBtn.X) - 4
			pillRight := max(alphaBtn.X+alphaBtn.W, betaBtn.X+betaBtn.W) + 4
			if pillTop < float32(editorOverlayInset)-1 {
				t.Fatalf("breadcrumb top=%g touches pane edge, want >= %d", pillTop, editorOverlayInset)
			}
			if !tc.outlineLeft && pillLeft < float32(editorOverlayInset)-1 {
				t.Fatalf("breadcrumb left=%g touches pane edge, want >= %d", pillLeft, editorOverlayInset)
			}
			if tc.outlineLeft {
				barW := (ui.ScrollbarStyle{}).Resolve(ui.LightTheme()).TrackWidth
				if float32(tc.width)-pillRight < barW+float32(editorOverlayInset)-1 {
					t.Fatalf("left-outline breadcrumb right=%g crowds scrollbar/edge (width=%d barW=%g)", pillRight, tc.width, barW)
				}
			}
			if outlineRow, ok := tt.Find("跳到 Alpha Section"); ok {
				if !tc.outlineLeft && pillRight > outlineRow.X {
					t.Fatalf("breadcrumb right=%g overlaps right outline left=%g", pillRight, outlineRow.X)
				}
				if tc.outlineLeft && pillLeft < outlineRow.X+outlineRow.W {
					t.Fatalf("breadcrumb left=%g overlaps left outline right=%g", pillLeft, outlineRow.X+outlineRow.W)
				}
			}
			if err := tt.Click("Alpha Section"); err != nil {
				t.Fatalf("click breadcrumb parent: %v", err)
			}
			tt.Advance(jumpDuration + 50*time.Millisecond)
			tt.Frame()
			if e.Scroll.Y >= betaY {
				t.Fatalf("clicking breadcrumb did not scroll back up: scrollY=%g", e.Scroll.Y)
			}
		})
	}
}
