package ui

import (
	"image"
	"image/color"
	"testing"
)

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
