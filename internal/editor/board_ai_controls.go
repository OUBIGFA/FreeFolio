package editor

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// aiInspectorPalette derives every inspector surface, control well, hairline,
// and state token from the active theme so the AI settings popover matches
// FreeFolio's quiet neutral card system in both light and dark modes.
type aiInspectorPalette struct {
	chrome      boardChrome
	shellBg     ui.Color
	cardBg      ui.Color
	fieldBg     ui.Color
	fieldHover  ui.Color
	fieldBorder ui.Color
	segActiveBg ui.Color
	dark        bool
}

func aiInspectorColors(theme *ui.Theme) aiInspectorPalette {
	if theme == nil {
		theme = ui.LightTheme()
	}
	st := boardChromeFor(theme)
	if theme.Dark {
		return aiInspectorPalette{
			chrome:      st,
			shellBg:     chrome.Panel(true),
			cardBg:      st.surface,
			fieldBg:     chrome.Well(true),
			fieldHover:  st.hover,
			fieldBorder: st.border,
			segActiveBg: st.surfaceMuted.Mix(st.text, .14),
			dark:        true,
		}
	}
	// On light paper themes, theme.Background is pure white (#FFFFFF) and
	// theme.Surface is neutral gray (#F5F5F5); use muted gray for the modal
	// shell and pure white for elevated section cards (matching modalCard).
	return aiInspectorPalette{
		chrome:      st,
		shellBg:     st.surfaceMuted,
		cardBg:      st.surface,
		fieldBg:     st.surfaceMuted,
		fieldHover:  st.hover,
		fieldBorder: st.border.Alpha(0.75),
		segActiveBg: st.surface,
		dark:        false,
	}
}

// aiCardSpacing returns vertical/horizontal padding and internal gap tuned to
// the current viewport height so every control stays visible without scrolling.
func aiCardSpacing(c *ui.Context) (padV, padH, gap float32) {
	winW, winH := c.Size()
	switch {
	case winH < 600:
		return 8, 12, 8
	case winH < 760 || winW < 900:
		return 12, 14, 10
	default:
		return 16, 20, 16
	}
}

// aiSettingsCard renders one elevated neutral surface group inside the
// inspector canvas, eliminating nested borders and raw flat form walls.
func aiSettingsCard(c *ui.Context, theme *ui.Theme, key string, fill func()) {
	ins := aiInspectorColors(theme)
	padV, padH, gap := aiCardSpacing(c)
	ui.Column(c.Key(key)).WidthPercent(100).MinWidth(0).Background(ins.cardBg).Radius(8).Padding(padV, padH).Gap(gap).Children(fill)
}

func aiCardHeader(c *ui.Context, theme *ui.Theme, title string, action func()) {
	st := boardChromeFor(theme)
	ui.Row(c.Key("hdr-row-" + title)).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, i18n.T(title)).FontSize(13).FontWeight(600).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
		if action != nil {
			action()
		}
	})
}

// aiGhostAction renders a quiet utility button (e.g. reset defaults) sized to
// sit cleanly inside a section header rather than occupying its own form row.
func aiGhostAction(c *ui.Context, theme *ui.Theme, key, label string, icon *ui.SVG, disabled bool) ui.Element {
	st := boardChromeFor(theme)
	btn := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 8).Gap(4).Radius(8).AlignItems(ui.Center).Focusable().Disabled(disabled).Label(i18n.T(label))
	fg := st.muted
	if !disabled && btn.Hovered() {
		btn.Background(st.hover)
		fg = st.text
	}
	if disabled {
		fg = st.muted.Alpha(0.45)
	}
	w, _ := c.Size()
	iconOnly := icon == iconRefreshCW && w < 1060
	if iconOnly {
		btn.Tooltip(i18n.T(label))
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(12).TextColor(fg).Shrink(0)
		}
		if !iconOnly {
			ui.Text(c, i18n.T(label)).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		}
	})
	return btn
}

// aiHintStrip displays concise contextual guidance with a quiet info icon.
func aiHintStrip(c *ui.Context, theme *ui.Theme, text string) {
	st := boardChromeFor(theme)
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).PaddingTop(2).Shrink(0).Children(func() {
			ui.Icon(c, iconInfo).FontSize(13).TextColor(st.muted)
		})
		ui.Text(c, text).FontSize(12).TextColor(st.muted).Grow(1).MinWidth(0)
	})
}

// aiWarnStrip highlights mandatory cost or workflow caveats visibly without
// turning into a heavy alert box.
func aiWarnStrip(c *ui.Context, theme *ui.Theme, text string) {
	if theme == nil {
		theme = ui.LightTheme()
	}
	st := boardChromeFor(theme)
	_, winH := c.Size()
	padV := float32(8)
	if winH < 600 {
		padV = 4
	}
	ui.Row(c).WidthPercent(100).Gap(8).Padding(padV, 12).Radius(8).Background(theme.Warning.Alpha(0.10)).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconWarn).FontSize(14).TextColor(theme.Warning).Shrink(0)
		ui.Text(c, text).FontSize(12).TextColor(st.text).Grow(1).MinWidth(0)
	})
}

// Keep the caption in the same hit target as its switch.
func aiSwitchRow(c *ui.Context, _ *ui.Theme, key, label string, value bool, disabled bool) (bool, bool) {
	v := value
	sw := ui.LabeledSwitch(c.Key("sw-"+key), &v, i18n.T(label)).WidthPercent(100).MinHeight(24).Disabled(disabled)
	return v, !disabled && (sw.Changed() || v != value)
}

// aiSegmentedChoice renders a single-click segmented pill selector for short
// 2–4 item enumerations (e.g. geometry mode, voxel tier, texture resolution).
func aiSegmentedChoice(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) string {
	winW, winH := c.Size()
	if winW < 900 || winH < 600 {
		return aiSelectControl(c, o, key, label, current, values, labels, disabled)
	}
	// The selected weight must fit in every segment without shifting its neighbors.
	const inset, pad = 4, 8
	widths := make([]float32, len(values))
	required := float32(2*inset + (len(values)-1)*chrome.ChoiceGap)
	for i := range values {
		for _, weight := range []int{400, 600} {
			w, _ := c.MeasureText(0, ui.Span{Text: labels[i], Font: c.Theme().Font, Size: 12, Weight: weight})
			widths[i] = max(widths[i], float32(math.Ceil(float64(w)))+2*pad)
		}
		required += widths[i]
	}
	if o.aiFieldWidth > 0 && required > o.aiFieldWidth {
		return aiSelectControl(c, o, key, label, current, values, labels, disabled)
	}
	ins := aiInspectorColors(o.Theme)
	st := ins.chrome
	next := current
	aiField(c, "seg-field-"+key, label, func(bool) {
		track := ui.Row(c.Key("seg-track-" + key)).WidthPercent(100).Height(32).Padding(inset).Gap(chrome.ChoiceGap).Radius(8).Background(ins.fieldBg).AlignItems(ui.Center)
		track.Children(func() {
			for i, val := range values {
				active := current == val
				itemLabel := labels[i]
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("seg-%s-%d", key, i))).Grow(1).MinWidth(widths[i]).Height(24).Padding(0, pad).Radius(6).Center().Focusable().Disabled(disabled).Label(itemLabel)
				fg := st.muted
				weight := 400
				if active {
					btn.Background(ins.segActiveBg)
					fg = st.text
					weight = 600
				} else if !disabled && btn.Hovered() {
					btn.Background(ins.fieldHover)
					fg = st.text
				}
				if disabled {
					fg = st.muted.Alpha(0.5)
				}
				btn.Children(func() {
					ui.Text(c, itemLabel).FontSize(12).FontWeight(weight).TextColor(fg).SingleLine()
				})
				if btn.Clicked() && !disabled {
					next = val
				}
			}
		})
	})
	return next
}

// The native popup may open above or below the trigger. Fit the scroll
// viewport on the longer side, including the anchor gap and the edge inset.
func aiMenuPanel(c *ui.Context, panel, trigger ui.Element, theme *ui.Theme, textWidth float32, sourceMark bool) (height, padding float32) {
	winW, winH := c.Size()
	r := trigger.Bounds()
	height = min(320, max(60, max(r.Y, winH-r.Y-r.H)-20))
	padding = 8
	if height < 240 {
		padding = 4
	}
	// Two panel insets, row padding, selection mark, scrollbar and its gap.
	w := textWidth + 10 + 24 + 8 + 14 + scrollbarGutter + chrome.ChoiceGap
	if sourceMark {
		w += 16
	}
	chrome.DropdownPanel(panel, theme).Padding(4).Radius(8).Width(min(max(0, winW-24), w)).MaxHeight(height)
	return height - 10, padding
}

// Both inline and settings pickers use the same list, including the space
// reserved for the check mark. Only measure choices while the menu is open.
func aiChoiceMenu(c *ui.Context, sel *ui.SelectParts[string], key, selected string, values, labels []string, theme *ui.Theme) {
	sel.Popup(func(panel ui.Element) {
		st := boardChromeFor(theme)
		label := func(i int) string {
			if i < len(labels) {
				return labels[i]
			}
			return values[i]
		}
		var width float32
		for i := range values {
			w, _ := c.MeasureText(0, ui.Span{Text: label(i), Size: 13, Weight: 600})
			width = max(width, w)
		}
		height, padding := aiMenuPanel(c, panel, sel.Trigger, theme, width, false)
		ui.Scroll(c.Key("choices-" + key)).MinHeight(0).MaxHeight(height).WidthPercent(100).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Gap(chrome.ChoiceGap).Children(func() {
			for i, val := range values {
				text := label(i)
				item := sel.Item(val).Padding(padding, 12).Gap(8).Radius(6).Justify(ui.Start).AlignItems(ui.Center).WidthPercent(100).Label(text)
				if item.Highlighted() {
					item.Background(st.hover)
				}
				item.Children(func() {
					weight := 400
					if val == selected {
						weight = 600
					}
					ui.Text(c, text).FontSize(13).FontWeight(weight).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
					if val == selected {
						ui.Icon(c, iconCheck).FontSize(13).TextColor(st.activeInk).Shrink(0)
					}
				})
			}
		})
	})
}

// aiSelectControl renders a refined SelectBase dropdown matching the inspector
// palette while preserving RolePopUpButton accessibility and keyboard support.
func aiSelectControl(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) string {
	_, height := c.Size()
	return aiSelectField(c, o, key, label, current, values, labels, disabled, height < 600)
}

func aiSelectField(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled, compact bool) string {
	ins := aiInspectorColors(o.Theme)
	st := ins.chrome
	shown := current
	if len(labels) > 0 {
		shown = labels[0]
	}
	for i, val := range values {
		if current == val && i < len(labels) {
			shown = labels[i]
			break
		}
	}
	selected := current
	before := selected
	// Size for the longest choice, even when the current one is short.
	// If it would crowd the caption, put the picker on its own line.
	pad, gap := float32(12), float32(8)
	if compact {
		pad, gap = 8, 4
	}
	var need float32
	if o.aiFieldWidth > 0 {
		for _, text := range labels {
			w, _ := c.MeasureText(0, ui.Span{Text: text, Font: c.Theme().Font, Size: 13})
			need = max(need, w)
		}
		// Include both insets, the chevron and the one-pixel borders.
		need = float32(math.Ceil(float64(need))) + 2*pad + gap + 13 + 2
		if compact {
			caption, _ := c.MeasureText(0, ui.Span{Text: i18n.T(label), Font: c.Theme().Font, Size: 13})
			space := o.aiFieldWidth - caption - aiFieldGap
			compact = need <= max(space, o.aiFieldWidth*2/3)
			need = max(need, min(space, o.aiFieldWidth*.55))
		}
	}
	aiFieldLayout(c, "field-"+key, label, compact, func(compact bool) {
		h := float32(aiFieldHeight)
		sel := ui.SelectBase(c.Key("board-ai-"+key), &selected)
		trig := sel.Trigger.MinWidth(0).Padding(0, pad).Gap(gap).Radius(8).Background(ins.fieldBg).AlignItems(ui.Center).Justify(ui.Start).Disabled(disabled).Label(i18n.T(label)).Value(shown)
		lines := 1
		if compact && need > 0 {
			trig.Width(need)
		} else if compact {
			trig.WidthPercent(55)
		} else {
			trig.WidthPercent(100)
			if need > o.aiFieldWidth {
				lines, h = 2, 40
			}
		}
		trig.Height(h)
		tooltipIfTruncated(trig, shown)
		borderCol := ins.fieldBorder
		if !disabled && trig.Hovered() {
			borderCol = st.border
		}
		if trig.Focused() {
			borderCol = st.activeInk
		}
		trig.Border(1, borderCol).Children(func() {
			fg := st.text
			if disabled {
				fg = st.muted
			}
			ui.Text(c, shown).FontSize(13).TextColor(fg).Grow(1).MinWidth(0).TextAlign(ui.Start).MaxLines(lines)
			ui.Icon(c, iconChevron).FontSize(13).TextColor(st.muted).Shrink(0)
		})
		aiChoiceMenu(c, sel, key, selected, values, labels, o.Theme)
	})
	if selected != before && !disabled {
		return selected
	}
	return current
}

// aiNumberControl replaces MyGo's fixed-80px disconnected NumberInput with a
// full-width unified single-frame stepper with tabular numbers, integrated
// −/+ buttons, keyboard arrow stepping, and optional seed randomization.
// When slider is true and viewport height permits, a sleek StepSlider sits
// beneath the inline label + readout row.
func aiNumberControl(c *ui.Context, theme *ui.Theme, key, label string, value, lo, hi, step float64, disabled, slider, seed bool, change func(float64)) {
	ins := aiInspectorColors(theme)
	st := ins.chrome
	decimals := 0
	if s := strconv.FormatFloat(step, 'f', -1, 64); strings.Contains(s, ".") {
		decimals = len(s) - strings.IndexByte(s, '.') - 1
	}
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', decimals, 64) }
	pow := math.Pow(10, float64(decimals))
	bottom, top := math.Round(lo*pow)/pow, math.Round(hi*pow)/pow
	if bottom < lo {
		bottom = math.Ceil(lo*pow) / pow
	}
	if top > hi {
		top = math.Floor(hi*pow) / pow
	}

	cur := value
	changed := false

	renderStepper := func(widthPct, fixedW, h float32) {
		frame := ui.Row(c.Key("num-frame-" + key)).Height(h).Radius(8).Background(ins.fieldBg).AlignItems(ui.Center).Clip()
		if fixedW > 0 {
			frame.Width(fixedW).Shrink(0)
		} else {
			frame.WidthPercent(widthPct)
		}
		text := ui.Local(frame, "text", func() string { return format(cur) })
		shown := ui.Local(frame, "shown", func() float64 { return cur })
		if cur != *shown {
			*text, *shown = format(cur), cur
		}
		apply := func(v float64) {
			if disabled {
				return
			}
			v = math.Round(math.Max(lo, math.Min(hi, v))*pow) / pow
			if v > hi {
				v = top
			} else if v < lo {
				v = bottom
			}
			if v != cur {
				cur = v
				*shown = v
				changed = true
			}
		}
		inputFocused := ui.Local(frame, "focused", func() bool { return false })
		borderCol := ins.fieldBorder
		if !disabled && frame.Hovered() {
			borderCol = st.border
		}
		if *inputFocused {
			borderCol = st.activeInk
		}
		frame.Border(1, borderCol).Children(func() {
			fg := st.text
			if disabled {
				fg = st.muted
			}
			in := ui.TextInputBase(c.Key("parameter-"+key), text).
				Grow(1).MinWidth(0).Height(h-2).Padding(0, 8).
				FontSize(13).FontFeatures("tnum").
				TextColor(fg).
				Disabled(disabled).
				Label(i18n.T(label)).
				Range(lo, hi, cur).
				Step(step)
			*inputFocused = in.Focused()
			if in.Changed() {
				if v, err := strconv.ParseFloat(strings.TrimSpace(*text), 64); err == nil && v >= lo && v <= hi {
					apply(v)
				}
			}
			if in.Shortcut(0, ui.KeyUp) {
				apply(cur + step)
				*text = format(cur)
			}
			if in.Shortcut(0, ui.KeyDown) {
				apply(cur - step)
				*text = format(cur)
			}
			if !in.Focused() {
				*text = format(cur)
			}
			winW, winH := c.Size()
			tight := winH < 600 && winW < 1000

			if seed && !disabled && !tight {
				if cur >= 0 {
					ui.Box(c).Width(1).Height(h - 10).Background(st.divider).Shrink(0)
					clr := ui.ButtonBase(c.Key("seed-clear-" + key)).Width(26).Height(h - 2).Center().Focusable().Label(i18n.T("恢复默认种子")).Tooltip(i18n.T("恢复默认种子"))
					if clr.Hovered() {
						clr.Background(ins.fieldHover)
					}
					clr.Children(func() { ui.Icon(c, iconClose).FontSize(11).TextColor(st.muted) })
					if clr.Clicked() {
						apply(-1)
						*text = format(cur)
					}
				}
				ui.Box(c).Width(1).Height(h - 10).Background(st.divider).Shrink(0)
				rnd := ui.ButtonBase(c.Key("seed-rnd-" + key)).Width(26).Height(h - 2).Center().Focusable().Label(i18n.T("随机种子")).Tooltip(i18n.T("随机种子"))
				if rnd.Hovered() {
					rnd.Background(ins.fieldHover)
				}
				rnd.Children(func() { ui.Icon(c, iconRefreshCW).FontSize(12).TextColor(st.muted) })
				if rnd.Clicked() {
					apply(float64(rand.IntN(2147483647) + 1))
					*text = format(cur)
				}
			}

			if tight {
				return
			}
			stepBtn := func(idSuffix, sym, aria string, delta float64, atLimit bool) {
				ui.Box(c).Width(1).Height(h - 10).Background(st.divider).Shrink(0)
				btnDis := disabled || atLimit
				btn := ui.ButtonBase(c.Key("num-" + idSuffix + "-" + key)).Width(26).Height(h - 2).Center().Focusable().Disabled(btnDis).Label(aria)
				btnFg := st.text
				if btnDis {
					btnFg = st.muted.Alpha(0.38)
				} else if btn.Hovered() {
					btn.Background(ins.fieldHover)
				}
				btn.Children(func() {
					ui.Text(c, sym).FontSize(13).FontWeight(500).TextColor(btnFg)
				})
				if btn.Clicked() && !btnDis {
					apply(cur + delta)
					*text = format(cur)
				}
			}
			stepBtn("dec", "−", "Decrease", -step, cur <= bottom)
			stepBtn("inc", "+", "Increase", step, cur >= top)
		})
	}

	_, winH := c.Size()
	if slider && winH >= 720 {
		// Compact creative-tool slider row: label left + unified numeric readout
		// right (ordered first so keyboard/AT range queries hit the text input),
		// with a tactile StepSlider directly underneath.
		ui.Column(c.Key("number-" + key)).WidthPercent(100).Shrink(0).Gap(4).Children(func() {
			ui.Row(c.Key("num-top-" + key)).WidthPercent(100).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T(label)).FontSize(12.5).TextColor(st.muted).Grow(1).MinWidth(0)
				renderStepper(0, 118, 26)
			})
			sv := cur
			sl := ui.StepSlider(c.Key("slider-"+key), &sv, lo, hi, step).WidthPercent(100).Shrink(0).Disabled(disabled).Label(i18n.T(label))
			if sl.Changed() && !disabled && sv != cur {
				cur = math.Round(math.Max(lo, math.Min(hi, sv))*pow) / pow
				changed = true
			}
		})
	} else {
		aiField(c, "number-"+key, label, func(compact bool) {
			if compact {
				renderStepper(48, 0, 28)
			} else {
				renderStepper(100, 0, aiFieldHeight)
			}
		})
	}
	if changed && cur != value && !disabled {
		change(cur)
	}
}

// aiSliderFriendly reports whether a bounded continuous parameter benefits from
// direct drag manipulation on tall viewports.
func aiSliderFriendly(key string, lo, hi, step float64) bool {
	if strings.Contains(key, "seed") || lo < -10 || hi <= lo {
		return false
	}
	span := hi - lo
	return span > 0 && span <= 300 && step > 0
}
