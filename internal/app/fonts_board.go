package app

import (
	"fmt"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fontlibrary"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func (fs *fontState) openBoardFonts() {
	fs.boardOpen = true
	fs.loadFonts()
}

// Board font management does not preview or change interface/body preferences.
func (fs *fontState) boardFontsView(c *ui.Context) {
	if !fs.boardOpen {
		return
	}
	w, h := c.Size()
	styledFloatingModal(c, "board-font-downloads", &fs.boardOpen, &fs.boardPopup, func(drag func(string, func()), pin func(string)) {
		dialogMaxH := max(180, h-88)
		listMaxH := max(120, dialogMaxH-88)
		if fs.err != "" {
			listMaxH = max(96, dialogMaxH-148)
		}
		ui.Column(c.Key("board-font-download-dialog")).Width(min(560, w-48)).MaxHeight(dialogMaxH).Gap(12).Children(func() {
			modalHeader(c, "board-font-head", iconDownload, i18n.T("白板字体"), drag, pin, nil, func() { fs.boardOpen = false })
			ui.Text(c, i18n.T("安装到系统字体目录，其他软件也可使用；已打开的软件可能需要重启")).FontSize(13).LineHeight(1.4).TextColor(c.Theme().TextMuted)
			if fs.err != "" {
				modalBanner(c, "board-font-error", fs.err, "danger", nil)
			}
			ui.Scroll(c.Key("board-font-list")).MaxHeight(listMaxH).MinHeight(0).Shrink(1).Padding(0, scrollbarGutter, 4, 0).Gap(6).Children(func() {
				for _, font := range fontlibrary.Catalog {
					if font.BoardID == 0 {
						continue
					}
					ui.Row(c.Key(font.ID)).Height(40).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, font.Name).FontSize(14).Grow(1).MinWidth(0).SingleLine()
						var size int64
						for _, file := range font.Files {
							size += file.Bytes
						}
						ui.Text(c, fmt.Sprintf("%.2f MiB", float64(size)/(1<<20))).FontSize(12).TextColor(c.Theme().TextMuted).Shrink(0).NoWrap()
						if fs.systemInstalled[font.ID] {
							ui.Text(c, i18n.T("已安装")).FontSize(13).TextColor(c.Theme().TextMuted).Shrink(0).NoWrap()
						} else if fs.busy == font.ID {
							if fs.progress != nil && fs.total > 0 {
								ui.Progress(c.Key("progress"), min(1, float64(fs.progress.Load())/float64(fs.total))).Width(72).Shrink(0)
							}
							if chrome.Button(c.Key("cancel"), i18n.T("取消")).Shrink(0).Clicked() && fs.cancel != nil {
								fs.cancel()
							}
							c.After(100 * time.Millisecond)
						} else if chrome.Button(c.Key("download"), i18n.T("下载并安装")).Shrink(0).Disabled(fs.busy != "" || fs.loading).Clicked() {
							fs.downloadAndInstallFont(font, true)
						}
					})
				}
			})
		})
	})
}
