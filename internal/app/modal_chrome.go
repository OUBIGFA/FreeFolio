package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func styleModalPanel(c *ui.Context, panel ui.Element) {
	t := c.Theme()
	panel.Background(t.Background).Radius(dialogRadius).Padding(16).Border(1, t.Border)
}

func modalHeader(c *ui.Context, key string, icon *ui.SVG, title string, drag func(string, func()), pin func(string), trailing func(), onClose func()) {
	t := c.Theme()
	ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(12).Shrink(0).Children(func() {
		body := func() {
			if icon != nil {
				ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
					ui.Icon(c, icon).FontSize(16).TextColor(t.TextMuted)
				})
			}
			ui.Text(c, title).FontSize(16).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
		}
		if drag != nil {
			drag(key+"-drag", body)
		} else {
			body()
		}
		if trailing != nil {
			ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(trailing)
		}
		if pin != nil {
			pin(key + "-pin")
		}
		if onClose != nil {
			if iconButton(c, key+"-close", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Size(28, 28).Clicked() {
				onClose()
			}
		}
	})
}

func modalCard(c *ui.Context, key string) ui.Element {
	return ui.Column(c.Key(key)).Background(c.Theme().Surface).Radius(panelRadius).Padding(12, 16).Gap(8).Clip()
}

func modalBanner(c *ui.Context, key, text, tone string, action func()) {
	t := c.Theme()
	bg, ink, icon := t.SurfaceHover, t.TextMuted, iconInfo
	switch tone {
	case "danger":
		bg, ink, icon = t.Danger.Alpha(0.10), t.Danger, iconAlert
	case "success":
		bg, ink, icon = t.Success.Alpha(0.10), t.Text, iconCheck
	case "warning":
		bg, ink, icon = t.Warning.Alpha(0.10), t.Text, iconAlert
	case "accent":
		bg, ink = t.Accent.Alpha(0.10), t.Text
	}
	ui.Row(c.Key(key)).WidthPercent(100).Background(bg).Radius(controlRadius).Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		if tone == "accent" {
			ui.Spinner(c).TextColor(t.Accent).Size(15, 15).Shrink(0)
		} else {
			iconInk := ink
			switch tone {
			case "success":
				iconInk = t.Success
			case "warning":
				iconInk = t.Warning
			}
			ui.Icon(c, icon).FontSize(15).TextColor(iconInk).Shrink(0)
		}
		ui.Text(c, text).FontSize(13).TextColor(ink).LineHeight(1.45).Grow(1).MinWidth(0)
		if action != nil {
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(action)
		}
	})
}

const quietTextInset = 8

func quietTextButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, quietTextInset).Radius(controlRadius).
		AlignItems(ui.Center).Justify(ui.Center).Focusable().Cursor(ui.CursorPointer).Label(label)
	ink := t.TextMuted
	if b.Pressed() {
		b.Background(t.SurfacePressed)
		ink = t.Text
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(t.SurfaceHover)
		ink = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine()
	})
	return b
}

func quietReorderButtons(c *ui.Context, canUp, canDown bool, onMove func(delta int)) {
	ui.Row(c.Key("reorder")).Shrink(0).Gap(0).AlignItems(ui.Center).Children(func() {
		if iconButton(c, "up", iconChevronUp, i18n.T("向前移动"), i18n.T("向前移动"), !canUp).Size(28, 28).Clicked() {
			onMove(-1)
		}
		if iconButton(c, "down", iconChevronDown, i18n.T("向后移动"), i18n.T("向后移动"), !canDown).Size(28, 28).Clicked() {
			onMove(1)
		}
	})
}
