package ui

import (
	"image"
	"image/color"
	"testing"
	"time"
)

func TestThemedColorsStayLocalOnWindowRefresh(t *testing.T) {
	window := DarkTheme()
	paper := LightTheme()
	var plainButton, primaryButton *node
	tt := NewTester(func(c *Context) {
		// Window views derive a fresh theme on every update.
		next := *window
		c.SetTheme(&next)
		fade := ElementTransition{Animation: &MotionFeedback, Colors: true}
		Themed(c, paper).Size(160, 60).Transition(fade).Children(func() {
			plain := Button(c, "").Size(60, 32).Transition(fade)
			plainButton = plain.node
			primary := PrimaryButton(c, "").Absolute().Left(64).Size(60, 32).Transition(fade)
			primaryButton = primary.node
		})
		Themed(c, paper).Absolute().Left(160).Size(40, 60).Background(Transparent)
	}, 200, 60)
	defer tt.Close()
	tt.Move(180, 40)
	tt.Advance(time.Second)
	check := func(x int, want Color) {
		t.Helper()
		if got := tt.Image().RGBAAt(x, 16); got != (color.RGBA{want.R, want.G, want.B, want.A}) {
			t.Fatalf("at x=%d: got %v, want %v", x, got, want)
		}
	}
	applied := tt.c.Context.Theme()
	plainPalette := *plainButton.locals["local-button-palette"].(**localButtonPalette)
	primaryPalette := *primaryButton.locals["local-button-palette"].(**localButtonPalette)
	plainVersion, primaryVersion := plainPalette.version, primaryPalette.version
	checkStyles := func() {
		t.Helper()
		if plainPalette.version != plainVersion || primaryPalette.version != primaryVersion {
			t.Fatal("unchanged local button palettes rebuilt their styles")
		}
	}
	for range 12 {
		tt.Frame()
		if tt.c.Context.Theme() != applied {
			t.Fatal("identical window theme reapplied")
		}
		checkStyles()
		check(24, paper.Surface)
		check(88, paper.Accent)
		check(140, paper.Background)
	}
	// A real change to the window must not tint the paper either.
	changeWindow := func(background, button, primary Color) {
		t.Helper()
		window.Background = background
		tt.Frame()
		checkStyles()
		check(180, window.Background)
		check(140, paper.Background)
		check(24, button)
		check(88, primary)
	}
	changeWindow(Hex("#323235"), paper.Surface, paper.Accent)
	tt.Move(24, 16)
	tt.Advance(time.Second)
	changeWindow(Hex("#3C3C3C"), paper.SurfaceHover, paper.Accent)
	tt.Press(24, 16)
	tt.Advance(time.Second)
	changeWindow(Hex("#444444"), paper.SurfacePressed, paper.Accent)
	tt.Release(24, 16)
	tt.Move(88, 16)
	tt.Advance(time.Second)
	changeWindow(Hex("#323235"), paper.Surface, paper.AccentHover)
	tt.Press(88, 16)
	tt.Advance(time.Second)
	changeWindow(Hex("#3C3C3C"), paper.Surface, paper.AccentPressed)
	tt.Release(88, 16)
	tt.Move(180, 40)
	tt.Advance(time.Second)
	tt.SetWindowActive(false)
	tt.Advance(time.Second)
	checkStyles()
	changeWindow(Hex("#444444"), paper.Surface, paper.Surface)
	tt.SetWindowActive(true)
	tt.Advance(time.Second)
	checkStyles()
	check(88, paper.Accent)
	paper = DarkTheme()
	tt.Frame()
	if plainPalette.version != plainVersion+1 || primaryPalette.version != primaryVersion+1 {
		t.Fatal("changed local button palettes did not update their styles")
	}
	tt.Advance(time.Second)
	check(140, paper.Background)
	check(24, paper.Surface)
	check(88, paper.Accent)
	check(180, window.Background)
}

func TestSignedInsetsMoveContentPastEachEdge(t *testing.T) {
	tt := NewTester(func(c *Context) {
		Box(c).Fill().Clip().Children(func() {
			Box(c).Absolute().Left(-17).Top(-11).Size(32, 32).Label("start")
			Box(c).Absolute().Right(-17).Bottom(-11).Size(32, 32).Label("end")
		})
	}, 120, 80)
	defer tt.Close()
	tt.Frame()
	for label, want := range map[string]Rect{
		"start": {X: -17, Y: -11, W: 32, H: 32},
		"end":   {X: 105, Y: 59, W: 32, H: 32},
	} {
		if got, ok := tt.Tester.Find(label); !ok || got != want {
			t.Fatalf("%s: got %v, want %v", label, got, want)
		}
	}
}

func TestSegmentedFitsEachLabel(t *testing.T) {
	for _, labels := range [][]string{
		{"左侧", "右侧", "上", "下"},
		{"末尾", "当前标签页右侧"},
		{"Two-way Sync", "Pull Only", "Commit and Push"},
		{"WebDAV", "S3"},
	} {
		selected := 0
		var group Element
		tt := NewTester(func(c *Context) {
			Row(c).AlignItems(Center).Children(func() {
				group = Segmented(c, &selected, labels...)
			})
		}, 460, 60)
		t.Cleanup(tt.Close)
		for _, scale := range []float32{1, 1.25, 1.5} {
			tt.SetScale(scale)
			tt.Frame()
			if group.Truncated() {
				t.Errorf("clipped label in %q at scale %g", labels, scale)
			}
			before := group.Bounds()
			for i, label := range labels {
				segment, ok := tt.AccessByRole(RoleRadio, label)
				if !ok || segment.Bounds.W <= 0 || segment.Bounds.X+segment.Bounds.W > before.X+before.W {
					t.Fatalf("%q outside group %v: %v", label, before, segment.Bounds)
				}
				tt.ClickAt(segment.Bounds.Center().X, segment.Bounds.Center().Y)
				tt.Frame()
				if selected != i || group.Bounds() != before || group.Truncated() {
					t.Fatalf("selecting %q: index %d, bounds %v -> %v, truncated %t", label, selected, before, group.Bounds(), group.Truncated())
				}
			}
		}
	}
}

func TestSwitchCaptionAndKeyboardShareOneTarget(t *testing.T) {
	enabled := false
	tt := NewTester(func(c *Context) {
		LabeledSwitch(c, &enabled, "Show outline").Height(40)
	}, 210, 60)
	defer tt.Close()
	tt.SetReduceMotion(true)
	sw, ok := tt.AccessByRole(RoleSwitch, "Show outline")
	if !ok {
		t.Fatal("no accessible switch")
	}
	tt.ClickAt(sw.Bounds.X+58, sw.Bounds.Center().Y)
	tt.Frame()
	if !enabled {
		t.Fatal("clicking the caption did not enable the switch")
	}
	tt.Key(0, KeySpace)
	tt.Frame()
	if enabled {
		t.Fatal("space did not disable the focused switch")
	}
}

func TestSelectedTreeRowKeepsCustomFill(t *testing.T) {
	selected := true
	tt := NewTester(func(c *Context) {
		Box(c).Fill().Background(RGB(239, 239, 239)).Children(func() {
			Row(c.Key("file")).Size(100, 28).Role(RoleTreeItem).Label("File").
				Selected(selected).Background(Transparent)
		})
	}, 120, 60)
	defer tt.Close()
	for _, selected = range []bool{true, false, true} {
		tt.Frame()
		row, ok := tt.AccessByRole(RoleTreeItem, "File")
		if !ok || row.Selected != selected {
			t.Fatalf("tree selection = %t, want %t", row.Selected, selected)
		}
		p := row.Bounds.Center()
		if got := tt.Image().RGBAAt(int(p.X), int(p.Y)); got != (color.RGBA{239, 239, 239, 255}) {
			t.Fatalf("transparent row obscured the background with %v", got)
		}
	}
}

func TestAvatarUpdatesWithoutRenaming(t *testing.T) {
	icon := func(c color.RGBA) *Bitmap {
		src := image.NewRGBA(image.Rect(0, 0, 1, 1))
		src.SetRGBA(0, 0, c)
		return NewBitmap(src)
	}
	picture := icon(color.RGBA{R: 255, A: 255})
	tt := NewTester(func(c *Context) {
		Avatar(c.Key("assistant"), "Assistant", picture).Size(40, 40)
	}, 80, 80)
	defer tt.Close()
	check := func(red bool) {
		t.Helper()
		b, ok := tt.Find("Assistant")
		if !ok {
			t.Fatal("avatar missing")
		}
		p := b.Center()
		pixel := tt.Image().RGBAAt(int(p.X), int(p.Y))
		if red && pixel.R <= pixel.B || !red && pixel.B <= pixel.R {
			t.Fatalf("avatar center = %v, want red = %t", pixel, red)
		}
	}
	check(true)
	picture = icon(color.RGBA{B: 255, A: 255})
	tt.Frame()
	check(false)
}

func TestSliderUsesCurrentModelRange(t *testing.T) {
	value, limit := 0.0, 10.0
	tt := NewTester(func(c *Context) {
		StepSlider(c.Key("steps"), &value, 0, limit, 1).Width(200).Label("Steps")
	}, 240, 80)
	defer tt.Close()
	limit = 100
	tt.Frame()
	b, ok := tt.Find("Steps")
	if !ok {
		t.Fatal("slider missing")
	}
	tt.ClickAt(b.Center().X, b.Center().Y)
	if value != 50 {
		t.Fatalf("midpoint = %v, want 50", value)
	}
}
