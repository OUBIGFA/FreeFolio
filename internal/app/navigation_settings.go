package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func (w *writingPanel) navigationSettings(c *ui.Context) {
	settingsGroup(c, "document-navigation", func() {
		toggleRow(c, "minimap", i18n.T("文档小地图"), "", &w.host.preferences().Minimap, w.host.savePrefs)
		settingsSeparator(c)
		toggleRow(c, "outline-left", i18n.T("目录放在左侧"), "", &w.host.preferences().OutlineLeft, w.host.savePrefs)
		settingsSeparator(c)
		settingRow(c, "outline-width", i18n.T("目录宽度"), "", func() {
			width := w.host.preferences().OutlineWidth
			if width == 0 {
				width = 248
			}
			chrome.MenuButton(c.Key("outline-width"), fmt.Sprintf("%g px", width), func(m *ui.Menu) {
				for _, v := range []float32{160, 200, 248, 320, 400} {
					if m.Item(fmt.Sprintf("%g px", v)).Checked(v == width).Chosen() {
						w.host.preferences().OutlineWidth = v
						w.host.savePrefs()
					}
				}
			}).Label(i18n.T("目录宽度"))
		})
		settingsSeparator(c)
		settingRow(c, "outline-density", i18n.T("目录密度"), "", func() {
			labels := []string{i18n.T("标准"), i18n.T("紧凑"), i18n.T("宽松")}
			values := []string{"", "compact", "comfortable"}
			index := 0
			for i, v := range values {
				if w.host.preferences().OutlineDensity == v {
					index = i
				}
			}
			before := index
			segmentedChoice(c, &index, labels...).Label(i18n.T("目录密度"))
			if index != before {
				w.host.preferences().OutlineDensity = values[index]
				w.host.savePrefs()
			}
		})
	})
}
