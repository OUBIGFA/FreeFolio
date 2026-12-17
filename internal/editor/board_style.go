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
			surface:      ui.Hex("#161618"),
			surfaceMuted: ui.Hex("#232326"),
			border:       ui.Hex("#29292F"),
			divider:      t.Text.Alpha(0.08),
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
		surface:      ui.Hex("#FFFFFF"),
		surfaceMuted: ui.Hex("#F2F2F5"),
		border:       ui.Hex("#DCDCE3"),
		divider:      t.Text.Alpha(0.08),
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
	return el.Background(st.surface).Border(1, st.border).Radius(8).Shadow(0, 2, 8, 0, st.shadow)
}

func (b *Board) selectionToolbar(c *ui.Context, key, label string, selection ui.Rect, st boardChrome) ui.Element {
	bar := boardSurface(ui.Row(c.Key(key)).Absolute().Padding(4, 6).Gap(4).Wrap().AlignItems(ui.Center), st).Role(ui.RoleToolbar).Label(label)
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
	barH := max(36, measured.H)
	// The board toolbar holds the top 56 DIP; the footer, run status pill and
	// drawer hold the bottom 64. A selection too tall for the bar above or
	// below it gets the bar over its top edge, never under bottom chrome.
	bottom := height - 64 - barH
	top := selection.Y - barH - 8
	if top < 56 {
		top = selection.Y + selection.H + 8
		if top > bottom {
			top = max(56, selection.Y+8)
		}
	}
	bar.Left(left).Top(max(8, min(top, bottom)))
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
	ui.Row(c.Key(key)).Height(28).Padding(2).Gap(2).Radius(8).Background(st.surfaceMuted).Shrink(0).Role(ui.RoleRadioGroup).Children(func() {
		for i, label := range labels {
			on := i == *current
			item := ui.ButtonBase(c.Key(i)).Height(24).PaddingX(8).Center().Radius(6).Focusable().Role(ui.RoleRadio).Checked(on).Label(label)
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
	e := ui.ButtonBase(c.Key(id)).Height(26).PaddingX(8).Center().Radius(6).Focusable().Label(label)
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

func boardFlatIconButton(c *ui.Context, id string, icon *ui.SVG, iconSize float32, label string, active, disabled bool, st boardChrome, zoom float32) ui.Element {
	e := ui.ButtonBase(c.Key(id)).Size(26, 26).Center().Radius(6).Focusable().Disabled(disabled).Label(label).Tooltip(label)
	ink := st.text
	switch {
	case disabled:
		ink = st.muted.Alpha(0.45)
	case active:
		e.Background(st.activeBg)
		ink = st.activeInk
	case e.Hovered() || e.FocusVisible():
		e.Background(st.hover)
	}
	e.Children(func() {
		if zoom > 0 {
			boardScaledIcon(c, icon, iconSize, ink, zoom)
		} else {
			ui.Icon(c, icon).FontSize(iconSize).TextColor(ink)
		}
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
	accent, accentSoft       ui.Color
	cardBg                   ui.Color
	mediaBg, divider, border ui.Color
	ink, secondary, muted    ui.Color
	success                  ui.Color
	warning, warningSoft     ui.Color
	danger, dangerSoft       ui.Color
}

func aiNodePalette(kind string, dark bool) aiNodeColors {
	if dark {
		accent := ui.Hex("#5B93FF")
		return aiNodeColors{
			accent:      accent,
			accentSoft:  accent.Alpha(0.16),
			cardBg:      ui.Hex("#161618"),
			mediaBg:     ui.Hex("#232326"),
			divider:     ui.Hex("#29292F"),
			border:      ui.Hex("#29292F"),
			ink:         ui.Hex("#EDEDED"),
			secondary:   ui.Hex("#C8C8C8"),
			muted:       ui.Hex("#A0A0A0"),
			success:     ui.Hex("#22C55E"),
			warning:     ui.Hex("#F59E0B"),
			warningSoft: ui.Hex("#F59E0B").Alpha(0.16),
			danger:      ui.Hex("#F76964"),
			dangerSoft:  ui.Hex("#F76964").Alpha(0.16),
		}
	}
	accent := ui.Hex("#2563EB")
	return aiNodeColors{
		accent:      accent,
		accentSoft:  accent.Alpha(0.10),
		cardBg:      ui.Hex("#FFFFFF"),
		mediaBg:     ui.Hex("#F2F2F5"),
		divider:     ui.Hex("#EBEBEB"),
		border:      ui.Hex("#DCDCE3"),
		ink:         ui.Hex("#181818"),
		secondary:   ui.Hex("#3D3D3D"),
		muted:       ui.Hex("#6A6A6A"),
		success:     ui.Hex("#16A34A"),
		warning:     ui.Hex("#D97706"),
		warningSoft: ui.Hex("#D97706").Alpha(0.12),
		danger:      ui.Hex("#D83931"),
		dangerSoft:  ui.Hex("#D83931").Alpha(0.10),
	}
}

// aiCategoryColor assigns low-saturation, muted architectural tints per
// functional node group so sidebar entries stay scannable without neon clutter.
func aiCategoryColor(tone string, dark bool) ui.Color {
	if dark {
		switch tone {
		case "input":
			return ui.Hex("#8FA8C8")
		case "text":
			return ui.Hex("#7FAEA8")
		case "image":
			return ui.Hex("#9B9EC8")
		case "compose":
			return ui.Hex("#C2AB7E")
		case "process":
			return ui.Hex("#C48F98")
		case "model":
			return ui.Hex("#AE98C2")
		case "video":
			return ui.Hex("#7FAEC4")
		case "audio":
			return ui.Hex("#82B394")
		case "template":
			return ui.Hex("#9A9FA6")
		default:
			return ui.Hex("#A0A0A0")
		}
	}
	switch tone {
	case "input":
		return ui.Hex("#4B678E")
	case "text":
		return ui.Hex("#3F736E")
	case "image":
		return ui.Hex("#565B8C")
	case "compose":
		return ui.Hex("#8B6E3E")
	case "process":
		return ui.Hex("#8E515E")
	case "model":
		return ui.Hex("#6F5689")
	case "video":
		return ui.Hex("#3D6E85")
	case "audio":
		return ui.Hex("#437356")
	case "template":
		return ui.Hex("#636870")
	default:
		return ui.Hex("#525252")
	}
}
