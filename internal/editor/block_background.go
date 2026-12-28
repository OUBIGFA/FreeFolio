package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func (e *Editor) SetBlockBackground(color string) {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	if len(e.blocks.ids) > 0 {
		e.Engine.SetBlocksBackground(e.BlockSelection(), color)
	} else {
		e.Engine.SetBlockBackground(e.Engine.LeafAt(e.Caret).Block.ID, color)
	}
	e.sync()
	e.ready = false
}

func (e *Editor) blockBackgroundMenu(m *ui.Menu) {
	m.Submenu(i18n.T("块背景"), func(sub *ui.Menu) {
		if sub.Item(i18n.T("无")).Chosen() {
			e.SetBlockBackground("")
		}
		for _, name := range document.TextHighlights {
			if sub.Item(ColorName(name, true)).Chosen() {
				e.SetBlockBackground(name)
			}
		}
	})
}
