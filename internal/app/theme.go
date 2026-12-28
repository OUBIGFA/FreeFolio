package app

import (
	"math"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

// Design tokens. Colors come from the window's theme and the active
// space's look; nothing else in the package names a color.

const (
	controlRadius = 6
	panelRadius   = 8
	dialogRadius  = 10
	// workspaceCardRadius keeps the editor and OneBot surfaces flush with
	// their pane dividers instead of rounding or insetting their shared edge.
	workspaceCardRadius = 0

	// scrollbarGutter matches MyGo's default overlay scrollbar track width
	// (ThumbWidth 6 + 3 DIP margin on each side) so scrolled content and row
	// fills never sit beneath a scrollbar.
	scrollbarGutter = 12
)

// appearanceTheme is the system's theme as the appearance setting has it:
// unchanged while following the system, turned light or dark otherwise. The
// chrome and the paper derive their darkness from its Dark.
func (a *App) appearanceTheme(system *ui.Theme) *ui.Theme {
	dark := system.Dark
	if a.prefs != nil {
		switch a.prefs.Appearance {
		case "light":
			dark = false
		case "dark":
			dark = true
		}
	}
	if dark == system.Dark {
		return system
	}
	t := *system
	t.Dark = dark
	return &t
}

// grid4 rounds a length computed from the window down to the 4px grid every
// spacing of the chrome sits on.
func grid4(v float32) float32 { return float32(math.Floor(float64(v)/4) * 4) }

// revealOnIntent shows a row's secondary actions only while the pointer is
// on the row or the keyboard focus is inside it, fading them in and out.
// They stay in the layout and in the focus order, so Tab reaches them and
// brings them into view.
func revealOnIntent(row, actions ui.Element) {
	actions.Opacity(row.Animate("reveal", b2f(row.Hovered() || row.FocusWithin()), 150*time.Millisecond))
}

// tooltipIfTruncated attaches tip only when el's previous frame ellipsized its
// text, avoiding redundant hover tooltips on already-visible labels.
func tooltipIfTruncated(el ui.Element, tip string) ui.Element {
	if tip != "" && el.Truncated() {
		el.Tooltip(tip)
	}
	return el
}

// chromeSpacing is MyGo's spacing unit on the chrome. It stays MyGo's 4:
// MyGo sizes its controls (check boxes, sliders, color pickers, table rows)
// in this unit too, so raising it would grow the controls rather than the
// room around them. The 1.5x whitespace lives in FreeFolio's own paddings
// and gaps (docs/ui-design.md).
const chromeSpacing = 4

// editorCardBorder is the subtle hairline around the document card so the
// white paper separates cleanly from the neutral window chrome.
func editorCardBorder(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.08), white.Alpha(0.08))
}

// Match MyGo's border width even when a DIP spans a fractional device pixel.
func dividerWidth(p *ui.Painter) float32 {
	return max(1, float32(math.Round(float64(p.Scale())))) / p.Scale()
}

func drawPaneDivider(pane ui.Element, ink ui.Color, onLeft bool) {
	pane.DrawOver(func(p *ui.Painter, r ui.Rect) {
		width := min(r.W, dividerWidth(p))
		if onLeft {
			r.X += r.W - width
		}
		r.W = width
		p.Fill(r, ink, 0)
	})
}

type sharedEdges struct{ left, right, bottom bool }

func workspaceSides(docked, onLeft bool) sharedEdges {
	return sharedEdges{left: docked && onLeft, right: docked && !onLeft}
}

// Keep the outer window inset, with no gutter between neighboring panels.
func (e sharedEdges) insets() (left, right float32) {
	if !e.left {
		left = 8
	}
	if !e.right {
		right = 8
	}
	return
}

type workspaceBorder struct{ top, right, bottom, left ui.Color }

func (e sharedEdges) border(ink ui.Color) workspaceBorder {
	b := workspaceBorder{top: ink}
	if !e.left {
		b.left = ink
	}
	if !e.right {
		b.right = ink
	}
	if !e.bottom {
		b.bottom = ink
	}
	return b
}

// DrawOver runs outside the element's child clip. Paint only owned edges
// inside the box, with the corners belonging to the horizontal strokes.
func (b workspaceBorder) paint(p *ui.Painter, r ui.Rect) {
	w := dividerWidth(p)
	if r.W < 2*w || r.H < 2*w {
		return
	}
	if b.top.A > 0 {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: w}, b.top, 0)
		r.Y += w
		r.H -= w
	}
	if b.bottom.A > 0 {
		r.H -= w
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H, W: r.W, H: w}, b.bottom, 0)
	}
	if b.left.A > 0 {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, b.left, 0)
	}
	if b.right.A > 0 {
		p.Fill(ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}, b.right, 0)
	}
}

// neutralTheme is MyGo's light or dark theme with its zinc tints taken out:
// pure grays, primary ink #181818 and secondary ink #6A6A6A on light, and
// the same contrast turned over on dark.
func neutralTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background, t.Surface = ui.Hex("#161616"), chrome.Surface(true)
		t.SurfaceHover, t.SurfacePressed = ui.Hex("#2E2E2E"), ui.Hex("#383838")
		t.Border = ui.Hex("#3A3A3A")
		t.Text, t.TextMuted = ui.Hex("#EDEDED"), ui.Hex("#A0A0A0")
		return t
	}
	t := ui.LightTheme()
	t.Background, t.Surface = ui.Hex("#F5F5F5"), chrome.Surface(false)
	t.SurfaceHover, t.SurfacePressed = ui.Hex("#EBEBEB"), ui.Hex("#E0E0E0")
	t.Border = ui.Hex("#D6D6D6")
	t.Text, t.TextMuted = ui.Hex("#181818"), ui.Hex("#6A6A6A")
	return t
}

var (
	white = ui.RGB(255, 255, 255)
	black = ui.RGB(0, 0, 0)
)

func splitFocus(t *ui.Theme) ui.Color { return t.Accent }
func splitEmpty(t *ui.Theme) ui.Color { return glass(t) }
func splitDropColors(t *ui.Theme) (ui.Color, ui.Color) {
	return t.Accent.Alpha(0.18), t.Accent.Alpha(0.7)
}

// quickModalPalette holds the colors of the floating creation bar
// (newmodal.go): an opaque neutral sheet, neutral ink, the accent only on
// the default kind's icon and the chip naming where it creates.
type quickModalPalette struct {
	backdrop, surface, outerBorder          ui.Color
	text, muted, rowActive                  ui.Color
	accent, chipBg, chipMarkBg, chipMarkInk ui.Color
}

func quickModalColors(dark bool, accent ui.Color) quickModalPalette {
	t := neutralTheme(dark)
	pal := quickModalPalette{
		backdrop: black.Alpha(0.12), surface: t.Surface, outerBorder: t.Border,
		text: t.Text, muted: t.TextMuted, rowActive: t.SurfaceHover,
		accent: accent, chipBg: t.SurfaceHover, chipMarkBg: t.SurfacePressed, chipMarkInk: t.Text,
	}
	if dark {
		pal.backdrop = black.Alpha(0.36)
	}
	return pal
}

// spaceTheme is the window's chrome: MyGo's own light or dark theme, as
// the system appearance is, with the space's accent. The document's card
// uses its own paper theme (documentTheme).
func spaceTheme(base *ui.Theme, l spaceLook) *ui.Theme {
	t := mixThemes(neutralTheme(false), neutralTheme(true), l.darkness)
	t.Dark = l.Dark
	t.Font, t.FontSize, t.ScrollbarWidth = base.Font, base.FontSize*13/14, base.ScrollbarWidth
	t.Spacing = chromeSpacing
	t.Text, t.TextMuted = l.text, l.muted
	t.Background = l.opaqueTop()
	acc := l.accent
	t.Accent = acc
	t.AccentText = white
	t.AccentHover = acc.Mix(black, 0.1)
	t.AccentPressed = acc.Mix(black, 0.2)
	t.Focus = acc.Alpha(0.55)
	t.Selection = acc.Alpha(0.28)
	t.Radius = controlRadius
	return &t
}

// mixThemes is the theme f of the way from x to y, color by color.
func mixThemes(x, y *ui.Theme, f float32) ui.Theme {
	if f <= 0 {
		return *x
	}
	if f >= 1 {
		return *y
	}
	out := *x
	for _, c := range []struct{ out, x, y *ui.Color }{
		{&out.Background, &x.Background, &y.Background}, {&out.Surface, &x.Surface, &y.Surface},
		{&out.SurfaceHover, &x.SurfaceHover, &y.SurfaceHover}, {&out.SurfacePressed, &x.SurfacePressed, &y.SurfacePressed},
		{&out.Border, &x.Border, &y.Border}, {&out.Text, &x.Text, &y.Text}, {&out.TextMuted, &x.TextMuted, &y.TextMuted},
		{&out.Accent, &x.Accent, &y.Accent}, {&out.AccentHover, &x.AccentHover, &y.AccentHover},
		{&out.AccentPressed, &x.AccentPressed, &y.AccentPressed}, {&out.AccentText, &x.AccentText, &y.AccentText},
		{&out.Danger, &x.Danger, &y.Danger}, {&out.Warning, &x.Warning, &y.Warning}, {&out.Success, &x.Success, &y.Success},
		{&out.Selection, &x.Selection, &y.Selection}, {&out.Focus, &x.Focus, &y.Focus},
		{&out.Inverse, &x.Inverse, &y.Inverse}, {&out.InverseText, &x.InverseText, &y.InverseText},
		{&out.Scrollbar, &x.Scrollbar, &y.Scrollbar},
	} {
		*c.out = mixColor(*c.x, *c.y, f)
	}
	return out
}

// darknessOf is how dark a theme is, from its background: 0 for a light
// one, 1 for a dark one, and between while two spaces' looks are mixed.
func darknessOf(t *ui.Theme) float32 {
	b := t.Background
	l := (float32(b.R) + float32(b.G) + float32(b.B)) / (3 * 255)
	return min(max((0.9-l)/0.7, 0), 1)
}

// pick is light on a light theme and dark on a dark one, mixed by how
// dark the theme is, so that chrome mixed between two spaces' looks
// changes gradually.
func pick(t *ui.Theme, light, dark ui.Color) ui.Color {
	return mixColor(light, dark, darknessOf(t))
}

// glass is the fill of what is chosen on the chrome: the document shown,
// as Arc's current tab (Cra's selectedFill).
func glass(t *ui.Theme) ui.Color {
	return pick(t, white.Alpha(0.74), white.Alpha(0.13))
}

// glassHover is the brighter chrome button fill under the pointer.
func glassHover(t *ui.Theme) ui.Color {
	return pick(t, white.Alpha(0.90), white.Alpha(0.20))
}

// separator is the hairline between the list's pinned and the rest.
func separator(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.09), white.Alpha(0.12))
}

// listDivider is the faint hairline between the note list's rows, lighter
// than separator so the rows read apart without drawing the eye.
func listDivider(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.05), white.Alpha(0.06))
}

// pinnedDivider parts the pinned rows from the others: a full line, firmer
// than the hairline between ordinary rows.
func pinnedDivider(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.10), white.Alpha(0.12))
}

// hoverFill is the fill of a row under the pointer on the chrome.
func hoverFill(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.045), white.Alpha(0.07))
}

func navigationFill(t *ui.Theme) ui.Color {
	return pick(t, t.Accent.Alpha(0.10), t.Accent.Alpha(0.16))
}

// closedIconAlpha and closedInk dim a pinned document that is closed, as
// Zen dims an unloaded pinned tab, so the open ones stand out beside them.
const closedIconAlpha = 0.5

func closedInk(t *ui.Theme) ui.Color { return t.Text.Alpha(0.55) }

// closeMarkInk is the ink of a row's close button: Arc's row glyph tone,
// a touch brighter on dark chrome.
func closeMarkInk(t *ui.Theme) ui.Color {
	return pick(t, t.Text.Alpha(0.55), white.Alpha(0.6))
}

// docPalette are the colors of documents' icons (documentmap.go): quiet hues
// spread around the wheel, each dark enough to read on its own tint.
var docPalette = []ui.Color{
	ui.RGB(0x3B, 0x82, 0xF6), // blue
	ui.RGB(0x63, 0x66, 0xF1), // indigo
	ui.RGB(0x8B, 0x5C, 0xF6), // violet
	ui.RGB(0xD9, 0x46, 0xEF), // fuchsia
	ui.RGB(0xEC, 0x48, 0x99), // pink
	ui.RGB(0xF4, 0x3F, 0x5E), // rose
	ui.RGB(0xEA, 0x58, 0x0C), // orange
	ui.RGB(0xCA, 0x8A, 0x04), // amber
	ui.RGB(0x65, 0xA3, 0x0D), // lime
	ui.RGB(0x16, 0xA3, 0x4A), // green
	ui.RGB(0x0D, 0x94, 0x88), // teal
	ui.RGB(0x08, 0x91, 0xB2), // cyan
}

// spaceLook is the window's chrome while a space is shown: MyGo's own
// light or dark surface, as the system appearance is, and the space's
// color only as the accent of what is chosen on it.
type spaceLook struct {
	space.Look
	systemDark bool
	// stops are the chrome's fill from top to bottom; both are the same
	// native surface, kept as a list so two spaces mix while paging.
	stops []ui.Color
	// accent colors icons and what is chosen on the chrome; text and muted
	// color its text.
	accent, text, muted ui.Color
	// darkness is 1 for dark chrome and 0 for light chrome.
	darkness float32
}

// chromeFill is the window's chrome behind the paper.
func chromeFill(dark bool) ui.Color { return neutralTheme(dark).Background }

// sidebarSurface is the recessed neutral surface for the navigation sidebar
// and settings rail, stepped subtly darker than the note list and paper so
// workspace columns separate by tone without heavy borders (docs/ui-design.md).
func sidebarSurface(t *ui.Theme) ui.Color {
	return pick(t, ui.Hex("#EFEFEF"), ui.Hex("#161616"))
}

// noteListSurface is the intermediate neutral surface for the note list column,
// stepped cleanly between sidebarSurface and the writing paper.
func noteListSurface(t *ui.Theme) ui.Color {
	return pick(t, ui.Hex("#F7F7F7"), ui.Hex("#1B1B1B"))
}

// paneDivider is the 1px low-contrast hairline between adjacent workspace panes.
func paneDivider(t *ui.Theme) ui.Color {
	return pick(t, black.Alpha(0.075), white.Alpha(0.08))
}

// spaceAccent turns a space's color into an accent that reads on the
// native chrome: its hue and some of its chroma kept at one OKLCH
// lightness, so every space's accent has the same contrast. Near-grey
// colors take MyGo's blue instead.
func spaceAccent(hex string, dark bool) ui.Color {
	l := float32(0.46)
	if dark {
		l = 0.66
	}
	chroma, hue := oklchOf(hex)
	if chroma < 0.035 {
		return ui.Oklch(l, 0.16, 263) // MyGo's blue at the same lightness
	}
	return ui.Oklch(l, min(max(chroma, 0.09), 0.14), hue)
}

// oklchOf is the chroma and hue, in degrees, of an sRGB hex color.
func oklchOf(hex string) (chroma, hue float32) {
	r, g, b := space.Components(hex)
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b = lin(r), lin(g), lin(b)
	lc := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	mc := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	sc := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	A := 1.9779984951*lc - 2.4285922050*mc + 0.4505937099*sc
	B := 0.0259040371*lc + 0.7827717662*mc - 0.8086757660*sc
	h := math.Atan2(B, A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return float32(math.Hypot(A, B)), float32(h)
}

func lookOf(t space.Theme, systemDark bool) spaceLook {
	l := spaceLook{Look: t.Look(systemDark), systemDark: systemDark}
	l.Dark, l.Solid, l.Noise = systemDark, false, 0
	native := neutralTheme(systemDark)
	if systemDark {
		l.darkness = 1
	}
	fill := chromeFill(systemDark)
	l.stops = []ui.Color{fill, fill}
	l.text, l.muted = native.Text, native.TextMuted
	if !systemDark {
		// #6A6A6A keeps 4.5:1 on white surfaces but not on the gray chrome
		// under a selected row's accent tint, so the chrome's secondary ink
		// is a step darker there.
		l.muted = ui.Hex("#666666")
	}
	l.accent = spaceAccent(space.ThemeOf(&space.Space{Theme: &t}).Colors[0], systemDark)
	return l
}

// opaqueTop is the chrome's face, as the floating sidebar shows it.
func (l spaceLook) opaqueTop() ui.Color { return l.stops[0] }

// paint fills r with the chrome.
func (l spaceLook) paint(p *ui.Painter, r ui.Rect, radius float32, _ bool) {
	p.Fill(r, l.stops[0], radius)
}

// docIconColors are the letter's color and the tint behind it of the
// document titled title: the color itself on a light tint, lighter on a
// deeper tint in the dark.
func docIconColors(t *ui.Theme, title string) (ink, fill ui.Color) {
	c := docPalette[docColorIndex(title)]
	return pick(t, c.Mix(black, 0.08), c.Mix(white, 0.35)), pick(t, c.Alpha(0.16), c.Alpha(0.28))
}

// previewLook are the colors of the card a folder or a document shows
// under the pointer (preview.go).
type previewLook struct {
	fill, title, muted, row, hairline, outline, rim ui.Color
}

// previewColors are the card's colors in the space's look: the face of the
// floating sidebar, lightened on a light theme and darkened on a dark one,
// with the theme's ink and hairlines, so the card sits in the space as its
// sidebar does.
func previewColors(t *ui.Theme, l spaceLook) previewLook {
	face := l.opaqueTop()
	if t.Dark {
		return previewLook{
			fill: face.Mix(black, 0.25), title: t.Text, muted: t.TextMuted,
			row: white.Alpha(0.08), hairline: white.Alpha(0.1),
			outline: black.Alpha(0.4), rim: white.Alpha(0.12),
		}
	}
	return previewLook{
		fill: face.Mix(white, 0.72), title: t.Text, muted: t.TextMuted,
		row: black.Alpha(0.05), hairline: black.Alpha(0.08),
		outline: black.Alpha(0.12), rim: white.Alpha(0.7),
	}
}

// favoriteFill is the fill of a favorite's tile, as Cra measures Arc's:
// at rest a little darker than the sidebar (lighter in the dark), darker
// still under the pointer, and the open favorite light.
func favoriteFill(t *ui.Theme, open, hovered bool) ui.Color {
	switch {
	case open:
		return pick(t, white.Alpha(0.38), white.Alpha(0.13))
	case hovered:
		return pick(t, black.Alpha(0.09), white.Alpha(0.15))
	}
	return pick(t, black.Alpha(0.045), white.Alpha(0.08))
}

// dragCardLook are the colors of a sidebar row lifted on its floating card
// while dragged or settling back into place (treedrag.go).
type dragCardLook struct {
	fill, rim, badgeFill, badgeText ui.Color
}

func dragCardColors(t *ui.Theme, l spaceLook) dragCardLook {
	face := l.opaqueTop()
	if t.Dark {
		return dragCardLook{
			fill:      face.Mix(white, 0.12).Alpha(0.96),
			rim:       white.Alpha(0.16),
			badgeFill: white.Alpha(0.15),
			badgeText: t.Text,
		}
	}
	return dragCardLook{
		fill:      face.Mix(white, 0.86).Alpha(0.97),
		rim:       black.Alpha(0.10),
		badgeFill: black.Alpha(0.08),
		badgeText: t.Text,
	}
}

// dashedSlotColors are the fill and dashed outline of an insertion slot or
// new-document row in the sidebar, scaled by strength in [0, 1].
func dashedSlotColors(t *ui.Theme, strength float32) (fill, border ui.Color) {
	s := min(max(strength, 0), 1)
	fill = pick(t, black.Alpha(0.035*s), white.Alpha(0.055*s))
	border = pick(t, black.Alpha(0.14+0.18*s), white.Alpha(0.15+0.20*s))
	return fill, border
}

func scaleAlpha(c ui.Color, f float32) ui.Color {
	return c.Alpha(float32(c.A) / 255 * min(max(f, 0), 1))
}

// field is the fill of the address field.
func field(t *ui.Theme) ui.Color {
	return pick(t, white.Alpha(0.45), white.Alpha(0.08))
}

// documentTheme is the writing surface: white paper, or, while the system
// appearance is dark, dark paper, as a web page that follows
// prefers-color-scheme does in Arc whatever the space's own look.
func documentTheme(dark bool) *ui.Theme {
	if dark {
		return darkPaperTheme()
	}
	// The paper keeps the chrome's neutral grays and inks (docs/ui-design.md);
	// only the document's own named colors stay tinted.
	t := *ui.LightTheme()
	t.Font = "system-ui"
	t.Background = ui.Hex("#FFFFFF")
	t.Surface = ui.Hex("#F5F5F5")
	t.SurfaceHover, t.SurfacePressed = ui.Hex("#EBEBEB"), ui.Hex("#E0E0E0")
	t.Text = ui.Hex("#181818")
	t.TextMuted = ui.Hex("#6A6A6A")
	t.Border = ui.Hex("#D6D6D6")
	t.Accent = ui.Hex("#336DF4")
	t.Selection = ui.Hex("#1456F02E")
	t.Focus = t.Accent.Alpha(0.55)
	return &t
}

// darkPaperTheme is the paper of Feishu's dark document theme: a near-black
// sheet, softened white text and a lighter blue.
func darkPaperTheme() *ui.Theme {
	t := *ui.DarkTheme()
	t.Font = "system-ui"
	t.Background = ui.Hex("#1E1E1E")
	t.Surface = ui.Hex("#2A2A2A")
	t.SurfaceHover, t.SurfacePressed = ui.Hex("#333333"), ui.Hex("#3D3D3D")
	t.Text = ui.Hex("#EDEDED")
	t.TextMuted = ui.Hex("#A0A0A0")
	t.Border = ui.Hex("#3A3A3A")
	t.Accent = ui.Hex("#5B93FF")
	t.Selection = ui.Hex("#5B93FF4D")
	t.Focus = t.Accent.Alpha(0.55)
	return &t
}

// pageStyle are the page's colors beyond the theme, from the same Feishu
// document theme: blue list markers, gray code blocks with line numbers,
// and callouts tinted with a matching border. Dark paper has its own.
func pageStyle(dark bool) editor.Page {
	if dark {
		p := darkPageStyle()
		p.ImageShadow = ui.Hex("#00000026")
		return p
	}
	return editor.Page{
		ImageShadow: ui.Hex("#00000014"),
		MathBorder:  ui.Hex("#D6D6D6"),
		MathShadow:  ui.Hex("#0000001F"),
		Marker:      ui.Hex("#1456F0"),
		Caption:     ui.Hex("#6A6A6A"),
		Placeholder: ui.Hex("#B8B8B8"),
		TaskBorder:  ui.Hex("#00000038"),
		TaskDone:    ui.Hex("#666666"),
		QuoteBar:    ui.Hex("#B8B8B8"),
		Rule:        ui.Hex("#18181826"),
		CodeFill:    ui.Hex("#F5F5F5"),
		CodeBorder:  ui.Hex("#D6D6D6"),
		CodeText:    ui.Hex("#2B2B2B"),
		CodeHover:   ui.Hex("#336DF4"),
		InlineFill:  ui.Hex("#F2F2F2"),
		InlineText:  ui.Hex("#2B2B2B"),
		TableLine:   ui.Hex("#D6D6D6"),
		TableHeader: ui.Hex("#F2F2F2"),
		Hover:       ui.Hex("#18181814"),
		TurnActive:  ui.Hex("#E0E9FF"),
		// Table bars and the selected line, from the same theme's tokens.
		BarFill:      ui.Hex("#EFEFEF"),
		BarHover:     ui.Hex("#D6D6D6"),
		CellSelected: ui.Hex("#1456F01A"),
		Danger:       ui.Hex("#F54A45"),
		DangerCell:   ui.Hex("#FEF0F0"),
		OnMarker:     ui.Hex("#FFFFFF"),
		// Cell fills: the theme's block backgrounds, light then medium.
		CellFills: map[string]ui.Color{
			"light-gray": ui.Hex("#F5F6F7E6"), "light-red": ui.Hex("#FEF1F1"), "light-orange": ui.Hex("#FFF5EB"),
			"light-yellow": ui.Hex("#FEFFF0"), "light-green": ui.Hex("#F0FBEF"), "light-blue": ui.Hex("#F0F4FF"),
			"light-purple": ui.Hex("#F6F1FE"), "medium-gray": ui.Hex("#F2F3F5"), "gray": ui.Hex("#EFF0F1"),
			"red": ui.Hex("#FDE2E2"), "orange": ui.Hex("#FEEAD2"), "yellow": ui.Hex("#FFFFCC"), "green": ui.Hex("#D9F5D6"),
			"blue": ui.Hex("#E1EAFF"), "purple": ui.Hex("#ECE2FE"),
		},
		FindMatch:   ui.Hex("#FFF67ACC"),
		FindCurrent: ui.Hex("#FFA53D"),
		// Text colors and highlights, by document.TextColors and
		// document.TextHighlights name. Calibrated for >= 4.5:1 on light paper.
		TextColors: map[string]ui.Color{
			"gray": ui.Hex("#6A6F78"), "red": ui.Hex("#C92A2A"), "orange": ui.Hex("#B55800"), "yellow": ui.Hex("#946800"),
			"green": ui.Hex("#1D7E2B"), "blue": ui.Hex("#245BDB"), "purple": ui.Hex("#6425D0"),
		},
		Highlights: map[string]ui.Color{
			"light-gray": ui.Hex("#F2F3F5"), "light-red": ui.Hex("#FBBFBC"), "light-orange": ui.Hex("#FED4A4CC"),
			"light-yellow": ui.Hex("#FFF67ACC"), "light-green": ui.Hex("#B7EDB1CC"), "light-blue": ui.Hex("#BACEFDB3"),
			"light-purple": ui.Hex("#CDB2FAB3"), "medium-gray": ui.Hex("#DEE0E3CC"), "gray": ui.Hex("#C6CACF"),
			"red": ui.Hex("#FCA5A5"), "orange": ui.Hex("#FDBA74"), "yellow": ui.Hex("#FFE928"), "green": ui.Hex("#86EFAC"),
			"blue": ui.Hex("#93C5FD"), "purple": ui.Hex("#C4B5FD"),
		},
		Popover: ui.Hex("#FFFFFF"),
		// The slash menu tints its rows by block family.
		Tints: map[string]ui.Color{
			"blue": ui.Hex("#336DF4"), "indigo": ui.Hex("#5B65F5"), "green": ui.Hex("#35BD4B"),
			"orange": ui.Hex("#FF811A"), "teal": ui.Hex("#2DBEAB"), "yellow": ui.Hex("#FFC60A"), "wathet": ui.Hex("#1295CA"),
		},
		Tokens: editor.CodeTokens{
			Comment:  ui.Hex("#6B6B6B"),
			Keyword:  ui.Hex("#A6434A"),
			String:   ui.Hex("#7A6024"),
			Number:   ui.Hex("#82469E"),
			Type:     ui.Hex("#2B69A0"),
			Function: ui.Hex("#4B6B2E"),
		},
		// Keyed as document.CalloutColors: the GitHub alert tones in
		// Feishu's light callout fills, borders and text colors.
		Callouts: map[string]editor.Callout{
			"":       {Fill: ui.Hex("#F0F4FF"), Border: ui.Hex("#BACEFD"), Icon: ui.Hex("#245BDB")},
			"green":  {Fill: ui.Hex("#F0FBEF"), Border: ui.Hex("#B7EDB1"), Icon: ui.Hex("#1D7E2B")},
			"purple": {Fill: ui.Hex("#F6F1FE"), Border: ui.Hex("#CDB2FA"), Icon: ui.Hex("#6425D0")},
			"yellow": {Fill: ui.Hex("#FFF5EB"), Border: ui.Hex("#FED4A4"), Icon: ui.Hex("#A65200")},
			"red":    {Fill: ui.Hex("#FEF1F1"), Border: ui.Hex("#FBBFBC"), Icon: ui.Hex("#C92A2A")},
		},
	}
}

// searchMark marks the query in the command bar's text hits: the find
// box's yellow, and in a dark theme a dimmer one that keeps light text
// readable.
func searchMark(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Warning.Alpha(0.3)
	}
	return pageStyle(false).FindMatch
}

// darkPageStyle is pageStyle for dark paper. Fills are deep tints of the
// light theme's hues and text colors are lifted, so that what a document
// keeps by name (text colors, highlights, cell fills, callout tones) reads
// as the same color on either paper.
func darkPageStyle() editor.Page {
	return editor.Page{
		MathBorder:   ui.Hex("#3A3A3A"),
		MathShadow:   ui.Hex("#00000059"),
		Marker:       ui.Hex("#5B93FF"),
		Caption:      ui.Hex("#A0A0A0"),
		Placeholder:  ui.Hex("#646464"),
		TaskBorder:   ui.Hex("#FFFFFF4D"),
		TaskDone:     ui.Hex("#A0A0A0"),
		QuoteBar:     ui.Hex("#5C5C5C"),
		Rule:         ui.Hex("#FFFFFF26"),
		CodeFill:     ui.Hex("#262626"),
		CodeBorder:   ui.Hex("#383838"),
		CodeText:     ui.Hex("#D6D6D6"),
		CodeHover:    ui.Hex("#5B93FF"),
		InlineFill:   ui.Hex("#303030"),
		InlineText:   ui.Hex("#D6D6D6"),
		TableLine:    ui.Hex("#3A3A3A"),
		TableHeader:  ui.Hex("#282828"),
		Hover:        ui.Hex("#FFFFFF14"),
		TurnActive:   ui.Hex("#22355C"),
		BarFill:      ui.Hex("#2E2E2E"),
		BarHover:     ui.Hex("#404040"),
		CellSelected: ui.Hex("#4C88FF2E"),
		Danger:       ui.Hex("#F76964"),
		DangerCell:   ui.Hex("#4A2627"),
		OnMarker:     ui.Hex("#FFFFFF"),
		CellFills: map[string]ui.Color{
			"light-gray": ui.Hex("#FFFFFF0D"), "light-red": ui.Hex("#3B2527"), "light-orange": ui.Hex("#3B2D21"),
			"light-yellow": ui.Hex("#37341F"), "light-green": ui.Hex("#22342A"), "light-blue": ui.Hex("#222D44"),
			"light-purple": ui.Hex("#2E2640"), "medium-gray": ui.Hex("#FFFFFF14"), "gray": ui.Hex("#FFFFFF1F"),
			"red": ui.Hex("#572B2C"), "orange": ui.Hex("#573D22"), "yellow": ui.Hex("#545023"), "green": ui.Hex("#264D2D"),
			"blue": ui.Hex("#253D6B"), "purple": ui.Hex("#3D2E63"),
		},
		FindMatch:   ui.Hex("#FFE92859"),
		FindCurrent: ui.Hex("#C9761E"),
		TextColors: map[string]ui.Color{
			"gray": ui.Hex("#A0A6B0"), "red": ui.Hex("#FA7A75"), "orange": ui.Hex("#FF9A2E"), "yellow": ui.Hex("#FFC60A"),
			"green": ui.Hex("#51C443"), "blue": ui.Hex("#6B9EFF"), "purple": ui.Hex("#B28CF8"),
		},
		Highlights: map[string]ui.Color{
			"light-gray": ui.Hex("#FFFFFF1A"), "light-red": ui.Hex("#F7696440"), "light-orange": ui.Hex("#FFA53D3B"),
			"light-yellow": ui.Hex("#FFE92836"), "light-green": ui.Hex("#62D25638"), "light-blue": ui.Hex("#4E83FD47"),
			"light-purple": ui.Hex("#935AF647"), "medium-gray": ui.Hex("#FFFFFF29"), "gray": ui.Hex("#FFFFFF38"),
			"red": ui.Hex("#B83B37"), "orange": ui.Hex("#945414"), "yellow": ui.Hex("#6E5F0A"), "green": ui.Hex("#246E24"),
			"blue": ui.Hex("#2E53A6"), "purple": ui.Hex("#59379E"),
		},
		Popover: ui.Hex("#2A2A2A"),
		Tints: map[string]ui.Color{
			"blue": ui.Hex("#4C88FF"), "indigo": ui.Hex("#7880F7"), "green": ui.Hex("#45C95A"),
			"orange": ui.Hex("#FF9233"), "teal": ui.Hex("#35C9B5"), "yellow": ui.Hex("#FFC60A"), "wathet": ui.Hex("#2AA8DA"),
		},
		Tokens: editor.CodeTokens{
			Comment:  ui.Hex("#9E9E9E"),
			Keyword:  ui.Hex("#E8838A"),
			String:   ui.Hex("#D6B66E"),
			Number:   ui.Hex("#C495E6"),
			Type:     ui.Hex("#72A9DB"),
			Function: ui.Hex("#9CC56F"),
		},
		Callouts: map[string]editor.Callout{
			"":       {Fill: ui.Hex("#222D44"), Border: ui.Hex("#2F4880"), Icon: ui.Hex("#6B9EFF")},
			"green":  {Fill: ui.Hex("#22342A"), Border: ui.Hex("#2F5C38"), Icon: ui.Hex("#51C443")},
			"purple": {Fill: ui.Hex("#2E2640"), Border: ui.Hex("#4B3A76"), Icon: ui.Hex("#B28CF8")},
			"yellow": {Fill: ui.Hex("#3B2D21"), Border: ui.Hex("#694824"), Icon: ui.Hex("#FF9A2E")},
			"red":    {Fill: ui.Hex("#3B2527"), Border: ui.Hex("#6B3435"), Icon: ui.Hex("#FA7A75")},
		},
	}
}

// bannerLook are the colors of the update banners above the spaces
// (updateview.go): a flat neutral sheet with neutral ink; the space's accent
// marks only the badge and the icons of what can be done.
type bannerLook struct {
	fill, hover                ui.Color
	border, divider            ui.Color
	title, secondary, tertiary ui.Color
	badgeFill, badgeInk        ui.Color
	readyFill, readyInk        ui.Color
	icon, hoverIcon            ui.Color
	tileHover                  ui.Color
}

func bannerColors(l spaceLook) bannerLook {
	t := neutralTheme(l.Dark)
	return bannerLook{
		fill: t.Surface, hover: t.SurfaceHover,
		border: t.Border, divider: t.Border,
		title: l.text, secondary: l.muted, tertiary: l.muted,
		badgeFill: l.accent.Alpha(0.12), badgeInk: l.accent,
		readyFill: l.accent.Alpha(0.12), readyInk: l.accent,
		icon: l.accent, hoverIcon: l.accent,
		tileHover: t.SurfaceHover,
	}
}

// toastLook are the colors of the update toast: the neutral surface with a
// hairline, its button in the space's accent.
type toastLook struct{ fill, outline, text, action, actionText ui.Color }

func toastColors(l spaceLook) toastLook {
	t := neutralTheme(l.Dark)
	return toastLook{fill: t.Surface, outline: t.Border, text: l.text, action: l.accent, actionText: white}
}

// tourLook are the colors of the first-run tour (tour.go): the scrim over
// the window and the ring round what a step points at, and, for the
// pictures on its card, the space's own tint with a small mock of the
// window drawn in its ink and accent. alt and alt2 are the accent's hue
// turned, standing for other spaces' colors.
type tourLook struct {
	scrim      ui.Color
	scrimAlpha float32
	ring       ui.Color
	// ink draws the mock's bars and glyphs; chrome, sidebar, noteList and
	// surface mirror the stepped neutral workspace surfaces; paper and paperInk
	// draw the document card with cardBorder.
	ink, panel        ui.Color
	chrome, sidebar   ui.Color
	noteList, surface ui.Color
	divider, border   ui.Color
	cardBorder        ui.Color
	paper, paperInk   ui.Color
	accent, alt, alt2 ui.Color
}

func tourColors(l spaceLook) tourLook {
	acc := l.accent
	h, s, v := space.HSB(float64(acc.R)/255, float64(acc.G)/255, float64(acc.B)/255)
	// The other spaces' colors keep some color and light of their own
	// where the accent is nearly grey or nearly black.
	turned := func(by float64) ui.Color {
		r, g, b := space.FromHSB(h+by, min(max(s, 0.5), 0.75), min(max(v, 0.62), 0.9))
		return ui.RGB(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)))
	}
	nt := neutralTheme(l.Dark)
	doc := documentTheme(l.Dark)
	tl := tourLook{
		scrim: black, scrimAlpha: 0.42, ring: acc,
		ink: l.text, panel: chrome.Surface(l.Dark),
		chrome: nt.Background, sidebar: sidebarSurface(nt),
		noteList: noteListSurface(nt), surface: chrome.Surface(l.Dark),
		divider: paneDivider(nt), border: nt.Border,
		cardBorder: editorCardBorder(nt),
		paper:      doc.Background, paperInk: doc.Text,
		accent: acc, alt: turned(140), alt2: turned(-95),
	}
	if l.Dark {
		tl.scrimAlpha = 0.56
	}
	return tl
}

// qaCitationLook holds the color tokens for Q&A inline source chips,
// supporting claim highlights, the gliding preview card and the collapsible
// sources list, ported from Kokonut UI's ai-citations component (MIT).
type qaCitationLook struct {
	chipFill, chipHoverFill, chipActiveFill ui.Color
	chipInk, chipActiveInk                  ui.Color
	monoFill, monoInk, stackRing            ui.Color
	claimFill, claimLine                    ui.Color
	cardFill, cardBorder                    ui.Color
	cardTitle, cardMuted                    ui.Color
	toggleInk, toggleHover, chevInk         ui.Color
	rowHover, rowTitle, rowMeta             ui.Color
	arrowInk, arrowHover                    ui.Color
}

func qaCitationColors(t *ui.Theme) qaCitationLook {
	// Derive every citation surface from FreeFolio's pure neutral palette and
	// active space accent so OneBot stays visually unified in light and dark modes.
	return qaCitationLook{
		chipFill:       pick(t, t.Text.Alpha(0.055), t.Text.Alpha(0.10)),
		chipHoverFill:  pick(t, t.Text.Alpha(0.095), t.Text.Alpha(0.16)),
		chipActiveFill: pick(t, t.Accent.Alpha(0.14), t.Accent.Alpha(0.22)),
		chipInk:        t.TextMuted,
		chipActiveInk:  t.Accent,
		monoFill:       pick(t, t.Text.Alpha(0.08), t.Text.Alpha(0.14)),
		monoInk:        t.TextMuted,
		stackRing:      pick(t, white, t.Surface),
		claimFill:      pick(t, t.Accent.Alpha(0.09), t.Accent.Alpha(0.16)),
		claimLine:      pick(t, t.Accent.Alpha(0.55), t.Accent.Alpha(0.65)),
		cardFill:       pick(t, white, t.Surface),
		cardBorder:     t.Border,
		cardTitle:      t.Text,
		cardMuted:      t.TextMuted,
		toggleInk:      t.TextMuted,
		toggleHover:    hoverFill(t),
		chevInk:        t.TextMuted,
		rowHover:       hoverFill(t),
		rowTitle:       t.Text,
		rowMeta:        t.TextMuted,
		arrowInk:       t.TextMuted.Alpha(0.72),
		arrowHover:     t.Text,
	}
}

// versionDiffHighlight returns the intra-line emphasis background behind
// changed grapheme clusters on green (added) or red (removed) diff rows.
func versionDiffHighlight(dark, added bool) ui.Color {
	if dark {
		if added {
			return ui.Hex("#4ADE80").Alpha(0.28)
		}
		return ui.Hex("#F87171").Alpha(0.28)
	}
	if added {
		return ui.Hex("#16A34A").Alpha(0.24)
	}
	return ui.Hex("#DC2626").Alpha(0.22)
}

const resizeGripFade = 120 * time.Millisecond

func resizeGripOpacity(handle ui.Element, snapped bool) float32 {
	active := handle.Pressed() || handle.FocusVisible()
	strength := float32(0)
	if handle.Hovered() {
		strength = .32
	}
	if active {
		strength = .72
	}
	if snapped {
		strength = 1
	}
	opacity := handle.Animate("resize", strength, resizeGripFade)
	if active || snapped {
		opacity = handle.Jump("resize", strength)
	}
	return opacity
}

func dividerInk(t *ui.Theme, ink ui.Color, opacity float32) ui.Color {
	if opacity > 0 {
		return t.Accent.Alpha(opacity).Over(ink)
	}
	return ink
}

func paneGripInk(t *ui.Theme, handle ui.Element, snapped bool) ui.Color {
	if !handle.Valid() {
		return paneDivider(t)
	}
	return dividerInk(t, paneDivider(t), resizeGripOpacity(handle, snapped))
}

// A divider paints one line. Its wider hit target overlays the two panes.
func (b workspaceBorder) dividerGrip(c *ui.Context, handle ui.Element, horizontal, snapped bool) {
	ink := paneGripInk(c.Theme(), handle, snapped)
	handle.DrawOver(func(p *ui.Painter, r ui.Rect) {
		// Stop at the inside of the frame, including T-junctions.
		w := dividerWidth(p)
		if horizontal {
			r.Y += r.H / 2
			r.H = w
			if b.left.A > 0 {
				r.X += w
				r.W -= w
			}
			if b.right.A > 0 {
				r.W -= w
			}
		} else {
			r.X += r.W / 2
			r.W = w
			if b.top.A > 0 {
				r.Y += w
				r.H -= w
			}
			if b.bottom.A > 0 {
				r.H -= w
			}
		}
		if r.W > 0 && r.H > 0 {
			p.Fill(r, ink, 0)
		}
	})
}

func resizeGrip(c *ui.Context, handle ui.Element, horizontal bool, align ui.Align, snapped bool) {
	opacity := resizeGripOpacity(handle, snapped)
	if opacity <= 0 {
		return
	}
	ink := c.Theme().Accent.Alpha(opacity)
	handle.DrawOver(func(painter *ui.Painter, bounds ui.Rect) {
		span := bounds.W
		if horizontal {
			span = bounds.H
		}
		width := min(span, float32(2))
		if snapped {
			width = min(span, float32(3))
		}
		offset := (span - width) / 2
		switch align {
		case ui.Start:
			offset = 0
		case ui.End:
			offset = span - width
		}
		if horizontal {
			bounds.Y += offset
			bounds.H = width
		} else {
			bounds.X += offset
			bounds.W = width
		}
		painter.Fill(bounds, ink, 0)
	})
}

// imageStageBg is the calm backdrop behind the image viewer and annotator canvas.
func imageStageBg(t *ui.Theme) ui.Color {
	return pick(t, t.Background.Mix(black, 0.03), t.Background.Mix(black, 0.28))
}
