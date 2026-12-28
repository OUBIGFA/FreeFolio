package app

import (
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo"
)

// Reading presets use the existing paper controls and theme tokens. They do
// not change document bytes or load executable style definitions.
func (w *writingPanel) readingPreset(name string) {
	p := w.host.preferences()
	p.Font, p.BodyFont, p.FontSize, p.LineHeight, p.Page = "", "", 16, 1.625, ""
	switch name {
	case "reading":
		p.Font, p.FontSize, p.LineHeight, p.Page = "serif", 18, 1.8, "narrow"
	case "code":
		p.Font, p.FontSize, p.LineHeight, p.Page = "mono", 15, 1.6, "wide"
	}
	w.host.savePrefs()
}
func (w *writingPanel) readingSettings(c *ui.Context) {
	settingRow(c, "reading-preset", i18n.T("阅读预设"), "", func() {
		chrome.MenuButton(c.Key("reading-preset"), i18n.T("选择"), func(m *ui.Menu) {
			for _, item := range []struct{ id, label string }{{"", "常规阅读"}, {"reading", "长文阅读"}, {"code", "代码阅读"}} {
				if m.Item(i18n.T(item.label)).Chosen() {
					w.readingPreset(item.id)
				}
			}
		}).Label(i18n.T("阅读预设"))
	})
}
func (w *writingPanel) spaceDefaults(c *ui.Context) {
	p := w.host.preferences()
	parent := p.NewSpaceParent
	if parent == "" {
		parent = w.host.appConfig().DocumentsDir
	}
	settingDetailRow(c, "documents", i18n.T("新空间的默认位置"), shortPath(parent), func() {
		if chrome.Button(c.Key("open"), i18n.T("在文件管理器中显示")).Tooltip(parent).Clicked() {
			os.MkdirAll(parent, 0o755)
			revealDir(parent)
		}
		if chrome.Button(c.Key("choose-parent"), i18n.T("选择文件夹")).Clicked() {
			win := w.host.window()
			if win != nil {
				go func() {
					files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("新空间的默认位置"), Directory: true})
					windowUpdate(win)(func() {
						if err != nil {
							w.host.notify("选择文件夹失败，%v", err)
							return
						}
						if err == nil && len(files) > 0 {
							p.NewSpaceParent = files[0]
							w.host.savePrefs()
						}
					})
				}()
			}
		}
		if p.NewSpaceParent != "" && chrome.Button(c.Key("reset-parent"), i18n.T("恢复默认")).Clicked() {
			p.NewSpaceParent = ""
			w.host.savePrefs()
		}
	})
}
