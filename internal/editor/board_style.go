package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// boardChrome holds centralized surface, ink, and interaction tokens for
// floating whiteboard panels, toolbars, and swatches.
type boardChrome struct {
	dark                             bool
	surface, surfaceMuted, border    ui.Color
	controlBg, controlHover          ui.Color
	divider, hover                   ui.Color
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
			surface:      ui.Hex("#1A1A1F"),
			surfaceMuted: ui.Hex("#121216"),
			controlBg:    ui.Hex("#23232A"),
			controlHover: ui.Hex("#2C2C35"),
			border:       ui.Hex("#2E2E36"),
			divider:      t.Text.Alpha(0.08),
			hover:        ui.Hex("#27272F"),
			activeBg:     t.Accent.Alpha(0.18),
			activeInk:    t.Accent,
			text:         ui.Hex("#F2F2F5"),
			muted:        ui.Hex("#9A9AA6"),
			danger:       t.Danger,
			dangerSoft:   t.Danger.Alpha(0.16),
		}
	}
	return boardChrome{
		dark:         false,
		surface:      ui.Hex("#FFFFFF"),
		surfaceMuted: ui.Hex("#F4F4F7"),
		controlBg:    ui.Hex("#F2F2F6"),
		controlHover: ui.Hex("#E8E8EE"),
		border:       ui.Hex("#DFDFE7"),
		divider:      t.Text.Alpha(0.08),
		hover:        ui.Hex("#EFEFF4"),
		activeBg:     t.Accent.Alpha(0.10),
		activeInk:    t.Accent,
		text:         ui.Hex("#141418"),
		muted:        ui.Hex("#686875"),
		danger:       t.Danger,
		dangerSoft:   t.Danger.Alpha(0.10),
	}
}

func boardSurface(el ui.Element, st boardChrome) ui.Element {
	return el.Background(st.surface).Border(1, st.border).Radius(10).NoShadow()
}

func boardDockSurface(el ui.Element, st boardChrome) ui.Element {
	return el.Background(st.surface).Border(1, st.border).Radius(12).NoShadow()
}

func (b *Board) selectionToolbar(c *ui.Context, key, label string, selection ui.Rect, st boardChrome) ui.Element {
	bar := boardSurface(ui.Row(c.Key(key)).Absolute().Padding(4, 6).Gap(4).Wrap().AlignItems(ui.Center), st).Role(ui.RoleToolbar).Label(label)
	measured := bar.LayoutBounds()
	width, height := b.lastRect.W, b.lastRect.H
	topSafe := float32(12)
	leftSafe := float32(boardNodeSideClearance)
	if width < 520 && key != "board-ai-node-bar" || b.ReadOnly || b.options.ImageAnnotation {
		leftSafe = 12
	}
	if b.options.ImageAnnotation {
		topSafe = 56
	}
	if width <= 0 || height <= 0 {
		return bar.Left(max(leftSafe, selection.X)).Top(max(topSafe, selection.Y-44))
	}
	if selection.X+selection.W < 0 || selection.X > width || selection.Y+selection.H < 0 || selection.Y > height {
		return bar.Hidden(true)
	}
	maxW := max(1, width-leftSafe-12)
	bar.MaxWidth(maxW)
	idealLeft := selection.X
	topGap := float32(10)
	preferBelow := key == "board-ai-selection"
	if key == "board-style-bar" {
		// Leave room above ordinary shapes so their top rotation handle stays clear at every zoom.
		topGap = max(float32(34), float32(25*b.Zoom)+14)
		if measured.W > 0 {
			idealLeft = selection.X + selection.W/2 - measured.W/2
		}
	} else if preferBelow && measured.W > 0 {
		idealLeft = selection.X + selection.W/2 - measured.W/2
	}
	left := max(leftSafe, min(idealLeft, width-measured.W-12))
	barH := max(34, measured.H)
	bottomSafe := float32(66)
	if b.options.ImageAnnotation {
		bottomSafe = 58
	}
	bottom := height - bottomSafe - barH
	var top float32
	if preferBelow {
		top = selection.Y + selection.H + 10
		if top > bottom {
			top = selection.Y - barH - 10
			if top < topSafe {
				top = max(topSafe, min(selection.Y, bottom))
			}
		}
	} else {
		top = selection.Y - barH - topGap
		if top < topSafe {
			top = selection.Y + selection.H + 10
			if top > bottom {
				top = max(topSafe, selection.Y)
				switch {
				case measured.W > 0 && selection.X+selection.W+measured.W+16 <= width:
					left = selection.X + selection.W + 10
				case measured.W > 0 && selection.X >= leftSafe+measured.W+10:
					left = selection.X - measured.W - 10
				default:
					top = max(topSafe, selection.Y-barH-topGap)
				}
			}
		}
	}
	bar.Left(max(8, left)).Top(max(topSafe, min(top, max(topSafe, bottom))))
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
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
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
	return boardFlatControl(c, ui.ButtonBase(c.Key(id)), label, nil, 0, active, false, st, 0)
}

func boardFlatIconButton(c *ui.Context, id string, icon *ui.SVG, iconSize float32, label string, active, disabled bool, st boardChrome, zoom float32) ui.Element {
	return boardFlatControl(c, ui.ButtonBase(c.Key(id)), label, icon, iconSize, active, disabled, st, zoom)
}

func boardFlatControl(c *ui.Context, e ui.Element, label string, icon *ui.SVG, iconSize float32, active, disabled bool, st boardChrome, zoom float32) ui.Element {
	e.Height(26).Center().Radius(6).Focusable().Disabled(disabled).Label(label)
	if icon == nil {
		e.PaddingX(8)
	} else {
		e.Width(26).Tooltip(label)
	}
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
		if icon == nil {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ink).NoWrap()
		} else if zoom > 0 {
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
	cardBg, controlBg        ui.Color
	canvasBg                 ui.Color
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
			accentSoft:  accent.Alpha(0.18),
			cardBg:      ui.Hex("#1A1A1F"),
			controlBg:   ui.Hex("#23232A"),
			canvasBg:    ui.Hex("#111114"),
			mediaBg:     ui.Hex("#121216"),
			divider:     ui.Hex("#2A2A32"),
			border:      ui.Hex("#2D2D36"),
			ink:         ui.Hex("#F2F2F5"),
			secondary:   ui.Hex("#C8C8D2"),
			muted:       ui.Hex("#8C8C98"),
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
		controlBg:   ui.Hex("#F3F3F7"),
		canvasBg:    ui.Hex("#F4F4F7"),
		mediaBg:     ui.Hex("#F5F5F8"),
		divider:     ui.Hex("#EAEAEF"),
		border:      ui.Hex("#DFDFE7"),
		ink:         ui.Hex("#141418"),
		secondary:   ui.Hex("#3F3F46"),
		muted:       ui.Hex("#71717E"),
		success:     ui.Hex("#16A34A"),
		warning:     ui.Hex("#D97706"),
		warningSoft: ui.Hex("#D97706").Alpha(0.12),
		danger:      ui.Hex("#DC2626"),
		dangerSoft:  ui.Hex("#DC2626").Alpha(0.10),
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
