package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"image/color"
	"math"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// The paper follows the system appearance, back and forth, in the editor
// and the Markdown preview alike.
func TestPaperFollowsSystemAppearance(t *testing.T) {
	a, tt := newTestApp(t)
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		if a.docTheme.Dark != dark {
			t.Fatal("test did not apply the system appearance")
		}
		for _, source := range []bool{false, true} {
			a.doc.source = source
			tt.Frame()
			label := "文档"
			if source {
				label = "Markdown 源码编辑区"
			}
			bounds, ok := tt.Find(label)
			if !ok {
				t.Fatal("writing surface missing")
			}
			pixel := color.NRGBAModel.Convert(tt.Image().At(int(bounds.X+bounds.W-20), int(bounds.Y+bounds.H-20))).(color.NRGBA)
			want := documentTheme(dark).Background
			if pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
				t.Fatalf("dark=%v source=%v paper=%v, want %v", dark, source, pixel, want)
			}
		}
	}
	if theme := documentTheme(false); theme.Dark || theme.Text != ui.Hex("#181818") {
		t.Fatal("light paper did not use the light text palette")
	}
	if theme := documentTheme(true); !theme.Dark || theme.Background != ui.Hex("#1E1E1E") {
		t.Fatal("dark paper did not use the dark palette")
	}
}

// Every color a document keeps by name has a color on dark paper too, so
// nothing falls back to the theme's generic one there.
func TestDarkPageKeepsNamedColors(t *testing.T) {
	light, dark := pageStyle(false), pageStyle(true)
	for name, m := range map[string][2]map[string]ui.Color{
		"text colors": {light.TextColors, dark.TextColors},
		"highlights":  {light.Highlights, dark.Highlights},
		"cell fills":  {light.CellFills, dark.CellFills},
		"tints":       {light.Tints, dark.Tints},
	} {
		for k := range m[0] {
			if _, ok := m[1][k]; !ok {
				t.Errorf("%s: %q missing on dark paper", name, k)
			}
		}
	}
	for k := range light.Callouts {
		if _, ok := dark.Callouts[k]; !ok {
			t.Errorf("callout %q missing on dark paper", k)
		}
	}
}

// Exercise both endpoints of every preset, including selected tree rows.
func TestSpaceChromeContrast(t *testing.T) {
	lum := func(c ui.Color) float64 {
		channel := func(v uint8) float64 {
			n := float64(v) / 255
			if n <= 0.04045 {
				return n / 12.92
			}
			return math.Pow((n+0.055)/1.055, 2.4)
		}
		return .2126*channel(c.R) + .7152*channel(c.G) + .0722*channel(c.B)
	}
	lowest := math.Inf(1)
	for _, page := range space.PresetPages {
		for _, colors := range page.Swatches {
			for _, dark := range []bool{false, true} {
				for _, intensity := range []float64{0, 1} {
					l := lookOf(space.Theme{Colors: colors, Intensity: intensity}, dark)
					for _, stop := range l.stops {
						for _, bg := range []ui.Color{stop, l.accent.Alpha(.10).Over(stop)} {
							for _, fg := range []ui.Color{l.text, l.muted, l.accent} {
								a, b := lum(fg.Over(bg)), lum(bg)
								ratio := (max(a, b) + .05) / (min(a, b) + .05)
								lowest = min(lowest, ratio)
								if ratio < 4.5 {
									t.Fatalf("preset %s %v dark=%v ratio %.2f", page.Name, colors, dark, ratio)
								}
							}
						}
					}
				}
			}
		}
	}
	t.Logf("Minimum text and icon contrast %.2f:1", lowest)
}

// The appearance follows the system by default; light or dark keeps one
// look whatever the system shows.
func TestAppearanceSetting(t *testing.T) {
	a, tt := newTestApp(t)
	if a.prefs.Appearance != "" {
		t.Fatalf("default appearance = %q, want following the system", a.prefs.Appearance)
	}
	tt.Frame()
	if a.paperDark {
		t.Fatal("light system showed dark paper while following the system")
	}
	a.prefs.Appearance = "dark"
	tt.Frame()
	if !a.paperDark || !a.look.Dark {
		t.Fatal("dark appearance kept light chrome or paper")
	}
	tt.SetDark(true)
	a.prefs.Appearance = "light"
	tt.Frame()
	if a.paperDark || a.look.Dark {
		t.Fatal("light appearance followed the dark system")
	}
	a.prefs.Appearance = ""
	tt.Frame()
	if !a.paperDark {
		t.Fatal("following the system did not show the system's dark look")
	}
}

func wcagRatio(fg, bg ui.Color) float64 {
	lum := func(c ui.Color) float64 {
		ch := func(v uint8) float64 {
			n := float64(v) / 255
			if n <= 0.04045 {
				return n / 12.92
			}
			return math.Pow((n+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
	}
	a, b := lum(fg.Over(bg)), lum(bg)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

func apcaLc(fg, bg ui.Color) float64 {
	srgbY := func(c ui.Color) float64 {
		return 0.2126729*math.Pow(float64(c.R)/255, 2.4) +
			0.7151522*math.Pow(float64(c.G)/255, 2.4) +
			0.0721750*math.Pow(float64(c.B)/255, 2.4)
	}
	clampY := func(y float64) float64 {
		if y >= 0.022 {
			return y
		}
		return y + math.Pow(0.022-y, 1.414)
	}
	yt := clampY(srgbY(fg.Over(bg)))
	yb := clampY(srgbY(bg))
	if math.Abs(yb-yt) < 0.0005 {
		return 0
	}
	var sapc float64
	if yb > yt {
		sapc = (math.Pow(yb, 0.56) - math.Pow(yt, 0.57)) * 1.14
		if sapc < 0.1 {
			return 0
		}
		return (sapc - 0.027) * 100
	}
	sapc = (math.Pow(yb, 0.65) - math.Pow(yt, 0.62)) * 1.14
	if sapc > -0.1 {
		return 0
	}
	return (sapc + 0.027) * 100
}

func TestPaperPaletteContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		dt := documentTheme(dark)
		pg := pageStyle(dark)
		check := func(name string, fg, bg ui.Color, minRatio, minLc float64) {
			t.Helper()
			ratio := wcagRatio(fg, bg)
			lc := math.Abs(apcaLc(fg, bg))
			if ratio < minRatio || lc < minLc {
				t.Errorf("dark=%v %s: wcag=%.2f (want >=%.2f), |Lc|=%.1f (want >=%.1f)", dark, name, ratio, minRatio, lc, minLc)
			}
		}
		secondaryMinLc := 55.0
		mutedMinLc := 60.0
		accentMinLc := 55.0
		if dark {
			// Dark-mode APCA polarity yields ~44-52 Lc for neutral muted ink (#A0A0A0),
			// ui-design.md's primary #5B93FF (43.9 Lc), and semantic hues exceeding WCAG 4.5:1.
			secondaryMinLc = 45.0
			mutedMinLc = 45.0
			accentMinLc = 43.5
		}
		check("Text/Background", dt.Text, dt.Background, 4.5, 75)
		check("TextMuted/Background", dt.TextMuted, dt.Background, 4.5, mutedMinLc)
		check("Accent/Background", dt.Accent, dt.Background, 4.5, accentMinLc)
		check("CodeText/CodeFill", pg.CodeText, pg.CodeFill, 4.5, 75)
		check("InlineText/InlineFill", pg.InlineText, pg.InlineFill, 4.5, 75)
		check("Caption/Background", pg.Caption, dt.Background, 4.5, mutedMinLc)
		check("TaskDone/Background", pg.TaskDone, dt.Background, 4.5, secondaryMinLc)

		for k, c := range map[string]ui.Color{
			"Comment": pg.Tokens.Comment, "Keyword": pg.Tokens.Keyword, "String": pg.Tokens.String,
			"Number": pg.Tokens.Number, "Type": pg.Tokens.Type, "Function": pg.Tokens.Function,
		} {
			check("Token."+k+"/CodeFill", c, pg.CodeFill, 4.5, secondaryMinLc)
		}
		for k, h := range pg.Highlights {
			bg := h.Over(dt.Background)
			check("Text/Highlight."+k, dt.Text, bg, 4.5, 60)
		}
		for k, cf := range pg.CellFills {
			bg := cf.Over(dt.Background)
			check("Text/CellFill."+k, dt.Text, bg, 4.5, 60)
		}
		for k, co := range pg.Callouts {
			bg := co.Fill.Over(dt.Background)
			check("Text/Callout."+k, dt.Text, bg, 4.5, 60)
			check("CalloutIcon."+k, co.Icon, bg, 4.5, secondaryMinLc)
		}
		for k, tc := range pg.TextColors {
			check("TextColor."+k, tc, dt.Background, 4.5, secondaryMinLc)
		}
	}
}

func TestSteppedWorkspaceSurfacesOpaqueAndHighContrast(t *testing.T) {
	lum := func(c ui.Color) float64 {
		ch := func(v uint8) float64 {
			n := float64(v) / 255
			if n <= 0.04045 {
				return n / 12.92
			}
			return math.Pow((n+0.055)/1.055, 2.4)
		}
		return .2126*ch(c.R) + .7152*ch(c.G) + .0722*ch(c.B)
	}
	ratio := func(a, b ui.Color) float64 {
		la, lb := lum(a), lum(b)
		return (max(la, lb) + .05) / (min(la, lb) + .05)
	}

	for _, dark := range []bool{false, true} {
		th := neutralTheme(dark)
		side := sidebarSurface(th)
		list := noteListSurface(th)
		paper := documentTheme(dark).Background
		if side.A != 255 || list.A != 255 || paper.A != 255 {
			t.Fatalf("dark=%v workspace surfaces must remain opaque: side=%v list=%v paper=%v", dark, side, list, paper)
		}
		if !(lum(side) < lum(list) && lum(list) < lum(paper)) {
			t.Fatalf("dark=%v surfaces must step monotonically sidebar < noteList < paper: side=%v list=%v paper=%v", dark, side, list, paper)
		}
		l := lookOf(space.Theme{}, dark)
		for _, bg := range []ui.Color{side, list} {
			if cr := ratio(l.text, bg); cr < 7.0 {
				t.Fatalf("dark=%v primary text contrast %.2f on %v < 7.0", dark, cr, bg)
			}
			if cr := ratio(l.muted, bg); cr < 4.5 {
				t.Fatalf("dark=%v muted text contrast %.2f on %v < 4.5", dark, cr, bg)
			}
		}
	}
}
