package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// textColorPanelWidth and textColorPanelHeight are the selection bar's color
// picker's size: two headings of 20 and sixteen rows of 32 within 8 padding.
const (
	textColorPanelWidth  = 200
	textColorPanelHeight = 8 + 2*(20+8) + 4 + 16*32 + 8
)

// textColorBackgrounds are the backgrounds the picker offers: the light
// highlights, as AFFiNE's highlight menu offers its soft ones. The strong
// highlights stay readable from Markdown but are not offered here.
var textColorBackgrounds = []string{"light-gray", "light-red", "light-orange", "light-yellow", "light-green", "light-blue", "light-purple"}

// textColorButton is the selection bar's highlighter, after AFFiNE's format
// bar: it opens the picker of the text's color and background.
func (e *Editor) textColorButton(c *ui.Context) ui.Element {
	pg := e.page
	tip := i18n.T("颜色与背景")
	b := ui.ButtonBase(c.Key("float:text-color")).Size(44, 24).Radius(8).Label(tip).Tooltip(tip).KeepFocus().Cursor(ui.CursorPointer)
	if b.Hovered() || e.colorPanel {
		b.Background(pg.Hover)
	}
	b.Children(func() {
		ui.Row(c).Grow(1).Gap(8).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHighlighter).FontSize(18).TextColor(pg.CodeText)
			ui.Icon(c, iconChevron).FontSize(12).TextColor(pg.Placeholder)
		})
	})
	if b.Clicked() {
		e.colorPanel, e.colorPanelOpened = !e.colorPanel, true
		e.annotatePanel = false
	}
	return b
}

// textColorPanel lists the text colors, then the backgrounds, each as an "A"
// shown in it beside its name, as AFFiNE's highlight menu does. A choice
// applies to the selection and closes the panel.
func (e *Editor) textColorPanel(c *ui.Context, x, y float32) {
	pg := e.page
	t := c.Theme()
	style := e.Engine.CurrentStyle()
	id, r, cells := e.cellRange()
	if cells {
		style = e.Engine.CellsStyle(id, r)
	}
	applyColor := func(color, highlight *string) {
		if cells {
			e.Engine.SetCellsTextColor(id, r, color, highlight)
			e.sync()
		} else {
			e.Engine.SetTextColor(color, highlight)
		}
	}
	windowW, _ := c.Size()
	x = max(8, min(x, windowW-textColorPanelWidth-8))
	heading := func(text string) {
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Margin(4, 8, 4, 8)
	}
	row := func(key, label string, ink, fill ui.Color, on bool, apply func()) {
		r := ui.ButtonBase(c.Key(key)).Height(32).PaddingX(8).Gap(8).Radius(8).AlignItems(ui.Center).Justify(ui.Start).
			Label(label).AccessSelected(on).KeepFocus().Cursor(ui.CursorPointer)
		if r.Hovered() {
			r.Background(pg.Hover)
		}
		r.Children(func() {
			ui.Box(c).Size(20, 20).Radius(4).Border(1, t.Border).Background(fill).Center().Children(func() {
				ui.Text(c, "A").FontSize(13).FontWeight(600).TextColor(ink)
			})
			ui.Text(c, label).FontSize(13).TextColor(t.Text).Grow(1)
			if on {
				ui.Icon(c, iconCheck).FontSize(14).TextColor(pg.CodeText)
			}
		})
		if r.Clicked() {
			apply()
			e.colorPanel = false
			e.RequestFocus = true
		}
	}
	panel := ui.Column(c.Key("text-color-panel")).Absolute().Left(x).Top(y).Width(textColorPanelWidth).Padding(8)
	menuPanel(c, panel).Children(func() {
		heading(i18n.T("颜色"))
		for _, name := range append([]string{""}, document.TextColors...) {
			label, ink := i18n.T("默认颜色"), t.Text
			if name != "" {
				label, ink = ColorName(name, false), pg.TextColors[name]
			}
			color := name
			row("fg:"+name, label, ink, ui.Color{}, style.Color == name, func() { applyColor(&color, nil) })
		}
		ui.Box(c).Height(4)
		heading(i18n.T("背景"))
		for _, name := range append([]string{""}, textColorBackgrounds...) {
			label, fill := i18n.T("默认背景"), ui.Color{}
			if name != "" {
				label, fill = ColorName(name, true), pg.Highlights[name]
			}
			highlight := name
			row("bg:"+name, label, t.Text, fill, style.Highlight == name, func() { applyColor(nil, &highlight) })
		}
	})
	if panel.PressedOutside() && !e.colorPanelOpened {
		e.colorPanel = false
	}
	e.colorPanelOpened = false
}
