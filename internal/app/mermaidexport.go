package app

import (
	"bytes"
	"image"
	"image/png"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

func (a *App) exportMermaid(d *document, req editor.MermaidExport, t *ui.Theme, pg editor.Page, services ui.Services) {
	if req.WhitePaper() {
		t, pg = documentTheme(false), pageStyle(false)
	}
	var data []byte
	var img *image.RGBA
	var err error
	ext := ".png"
	if req.SVG {
		ext = ".svg"
		data = req.Vector(t, pg)
	} else {
		img, err = req.Raster(t, pg)
		if err != nil {
			a.notify("导出失败，%v", err)
			return
		}
	}
	win, name := a.win, d.title()+" - "+req.Title()+ext
	a.backgroundResult(func() func() {
		if img != nil {
			var buf bytes.Buffer
			err = png.Encode(&buf, img)
			data = buf.Bytes()
		}
		if err == nil && !req.Copy {
			var dest string
			dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: i18n.T("导出图表"), DefaultPath: name})
			if err == nil && dest != "" {
				err = fsutil.WriteFileAtomic(dest, data, 0644)
			}
		}
		return func() {
			if err != nil {
				a.notify("导出失败，%v", err)
				return
			}
			if req.Copy {
				services.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
				a.notify("已复制图片")
			}
		}
	})
}
