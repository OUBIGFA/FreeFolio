package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
)

// boardChrome holds centralized surface, ink, and interaction tokens for
// floating whiteboard panels, toolbars, and swatches.
type boardChrome struct {
	dark                             bool
	surface, surfaceMuted, border    ui.Color
	divider, shadow, hover           ui.Color
	activeBg, activeInk, text, muted ui.Color
	danger, dangerSoft               ui.Color
}

func boardChromeFor(t *ui.Theme) boardChrome {
	if t == nil {
		t = ui.LightTheme()
	}
	if t.Dark {
		return boardChrome{
			dark:         true,
			surface:      t.Surface,
			surfaceMuted: t.Surface.Mix(t.Text, 0.055),
			border:       t.Border,
			divider:      t.Border.Alpha(0.75),
			shadow:       ui.RGBA(0, 0, 0, 0.18),
			hover:        t.SurfaceHover,
			activeBg:     t.Accent.Alpha(0.20),
			activeInk:    t.Accent,
			text:         t.Text,
			muted:        t.TextMuted,
			danger:       t.Danger,
			dangerSoft:   t.Danger.Alpha(0.14),
		}
	}
	// Floating board chrome is the paper's white; its muted track is the
	// paper's gray surface.
	return boardChrome{
		dark:         false,
		surface:      t.Background,
		surfaceMuted: t.Surface,
		border:       t.Border,
		divider:      t.Border.Alpha(0.65),
		shadow:       ui.RGBA(0, 0, 0, 0.06),
		hover:        t.SurfaceHover,
		activeBg:     t.Accent.Alpha(0.14),
		activeInk:    t.Accent,
		text:         t.Text,
		muted:        t.TextMuted,
		danger:       t.Danger,
		dangerSoft:   t.Danger.Alpha(0.10),
	}
}

// floatShadow is the one shadow the editor draws, under what floats over
// the page or the board (menus, popovers, toolbars, dragged items); what
// sits in place has none (docs/ui-design.md).
func floatShadow(dark bool) ui.Color {
	if dark {
		return ui.RGBA(0, 0, 0, 0.40)
	}
	return ui.RGBA(0, 0, 0, 0.10)
}

func boardSurface(el ui.Element, st boardChrome) ui.Element {
	return el.Background(st.surface).Border(1, st.border).Radius(12).Shadow(0, 8, 24, 0, floatShadow(st.dark))
}

func (b *Board) selectionToolbar(c *ui.Context, key, label string, selection ui.Rect, st boardChrome) ui.Element {
	bar := boardSurface(ui.Row(c.Key(key)).Absolute().Padding(8, 8).Gap(4).Wrap().AlignItems(ui.Center), st).Role(ui.RoleToolbar).Label(label)
	measured := bar.LayoutBounds()
	width, height := b.lastRect.W, b.lastRect.H
	if width <= 0 || height <= 0 {
		return bar.Left(max(8, selection.X)).Top(max(56, selection.Y-44))
	}
	if selection.X+selection.W < 0 || selection.X > width || selection.Y+selection.H < 0 || selection.Y > height {
		return bar.Hidden(true)
	}
	bar.MaxWidth(max(1, width-16))
	left := max(8, min(selection.X, width-measured.W-8))
	top := selection.Y - max(36, measured.H) - 8
	if top < 56 {
		top = selection.Y + selection.H + 8
	}
	bar.Left(left).Top(max(8, min(top, height-max(36, measured.H)-8)))
	bar.Draw(func(_ *ui.Painter, bounds ui.Rect) {
		if measured.W != bounds.W || measured.H != bounds.H {
			c.AnimationFrame()
		}
	})
	return bar
}

func boardToolbarDivider(c *ui.Context, key string, st boardChrome) {
	ui.Box(c.Key(key)).Width(1).Height(18).Margin(0, 4).Background(st.divider).AlignSelf(ui.Center)
}

func boardPanelHeader(c *ui.Context, st boardChrome, title, iconName, iconKind string, dark bool, drag func(string, func()), pinned bool, onTogglePin, onClose func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Margin(0, 0, 4, 0).Children(func() {
		body := func() {
			if iconName != "" {
				aiItemBadge(c, iconName, iconKind, dark)
			}
			ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
		}
		if drag != nil {
			drag("board-panel-drag", body)
		} else {
			body()
		}
		if onTogglePin != nil && floatingPinButton(c, "board-panel-pin", pinned).Clicked() {
			onTogglePin()
		}
		if onClose != nil {
			if boardIconButton(c, "close", "close", i18n.T("关闭"), false).Size(26, 26).Clicked() {
				onClose()
			}
		}
	})
}

// boardStylePanelW is the width of the style panels (shape, annotation):
// with 16 of padding a side it holds a row of seven 22-wide swatches and
// their 8 gaps, or six and the "…" button, without overflowing.
const boardStylePanelW = 248

// boardSegmented is a row of exclusive choices on a muted track, the chosen
// one raised on the surface, as the settings pages' segmented controls.
func boardSegmented(c *ui.Context, key string, current *int, labels []string, st boardChrome) {
	ui.Row(c.Key(key)).Height(32).Padding(4).Gap(4).Radius(12).Background(st.surfaceMuted).Shrink(0).Role(ui.RoleRadioGroup).Children(func() {
		for i, label := range labels {
			on := i == *current
			item := ui.ButtonBase(c.Key(i)).Height(24).PaddingX(12).Center().Radius(8).Focusable().Role(ui.RoleRadio).Checked(on).Label(label)
			ink := st.muted
			switch {
			case on:
				item.Background(st.surface)
				ink = st.text
			case item.Hovered():
				ink = st.text
			}
			item.Children(func() { ui.Text(c, label).FontSize(13).TextColor(ink).NoWrap() })
			if item.Clicked() {
				*current = i
			}
		}
	})
}

func boardSectionLabel(c *ui.Context, st boardChrome, text string) {
	ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(st.muted)
}

func boardFlatButton(c *ui.Context, id, label string, active bool, st boardChrome) ui.Element {
	e := ui.ButtonBase(c.Key(id)).Height(28).PaddingX(12).Center().Radius(8).Focusable().Label(label)
	textColor := st.text
	if active {
		e.Background(st.activeBg)
		textColor = st.activeInk
	} else if e.Hovered() {
		e.Background(st.hover)
	}
	e.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(textColor).NoWrap()
	})
	return e
}

func boardSwatch(c *ui.Context, key, color, label string, active, dark bool, st boardChrome) ui.Element {
	el := ui.ButtonBase(c.Key(key)).Size(22, 22).Radius(8).Background(boardColor(color, dark)).Border(1, st.border).Focusable().Label(label)
	if color == "transparent" {
		el.Draw(func(p *ui.Painter, r ui.Rect) {
			p.StrokePolyline([][2]float32{{r.X + 4, r.Y + r.H - 4}, {r.X + r.W - 4, r.Y + 4}}, 1.5, st.danger)
		})
	}
	if active {
		el.Border(2, st.activeInk)
	}
	return el
}

type aiNodeColors struct {
	accent, accentSoft         ui.Color
	cardBg, headerBg, footerBg ui.Color
	mediaBg, divider, border   ui.Color
	ink, secondary, muted      ui.Color
	danger, dangerSoft, shadow ui.Color
}

// aiNodePalette is a node card's colors. Every kind shares one accent, the
// board's single emphasis color; what a node takes and gives is told by its
// slots' type colors (aiTypeColor) and its icon, not by a tinted card. The
// card is the neutral surface with a hairline, and its header and footer
// are the card itself, apart by whitespace (docs/ui-design.md).
func aiNodePalette(kind string, dark bool) aiNodeColors {
	if dark {
		accent := ui.Hex("#5B93FF")
		return aiNodeColors{
			accent:     accent,
			accentSoft: accent.Alpha(0.16),
			cardBg:     ui.Hex("#232323"),
			headerBg:   ui.Hex("#232323"),
			footerBg:   ui.Hex("#232323"),
			mediaBg:    ui.Hex("#1A1A1A"),
			divider:    ui.Hex("#333333"),
			border:     ui.Hex("#3A3A3A"),
			ink:        ui.Hex("#EDEDED"),
			secondary:  ui.Hex("#C8C8C8"),
			muted:      ui.Hex("#A0A0A0"),
			danger:     ui.Hex("#F76964"),
			dangerSoft: ui.Hex("#F76964").Alpha(0.16),
			shadow:     floatShadow(true),
		}
	}
	accent := ui.Hex("#2563EB")
	return aiNodeColors{
		accent:     accent,
		accentSoft: accent.Alpha(0.10),
		cardBg:     ui.Hex("#FFFFFF"),
		headerBg:   ui.Hex("#FFFFFF"),
		footerBg:   ui.Hex("#FFFFFF"),
		mediaBg:    ui.Hex("#F5F5F5"),
		divider:    ui.Hex("#EBEBEB"),
		border:     ui.Hex("#D6D6D6"),
		ink:        ui.Hex("#181818"),
		secondary:  ui.Hex("#3D3D3D"),
		muted:      ui.Hex("#6A6A6A"),
		danger:     ui.Hex("#D83931"),
		dangerSoft: ui.Hex("#D83931").Alpha(0.10),
		shadow:     floatShadow(false),
	}
}

// aiCategoryColor assigns a restrained, scannable hue per functional node
// group so users can spot input, text, image, framing, processing, model,
// video, and audio nodes at a glance in the sidebar and pickers.
func aiCategoryColor(tone string, dark bool) ui.Color {
	if dark {
		switch tone {
		case "input":
			return ui.Hex("#60A5FA")
		case "text":
			return ui.Hex("#2DD4BF")
		case "image":
			return ui.Hex("#818CF8")
		case "compose":
			return ui.Hex("#FBBF24")
		case "process":
			return ui.Hex("#FB7185")
		case "model":
			return ui.Hex("#C084FC")
		case "video":
			return ui.Hex("#38BDF8")
		case "audio":
			return ui.Hex("#4ADE80")
		case "template":
			return ui.Hex("#94A3B8")
		default:
			return ui.Hex("#5B93FF")
		}
	}
	switch tone {
	case "input":
		return ui.Hex("#2563EB")
	case "text":
		return ui.Hex("#0D9488")
	case "image":
		return ui.Hex("#4F46E5")
	case "compose":
		return ui.Hex("#D97706")
	case "process":
		return ui.Hex("#E11D48")
	case "model":
		return ui.Hex("#9333EA")
	case "video":
		return ui.Hex("#0284C7")
	case "audio":
		return ui.Hex("#16A34A")
	case "template":
		return ui.Hex("#64748B")
	default:
		return ui.Hex("#2563EB")
	}
}
