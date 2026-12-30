package app

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo"
)

// pickReplacementImage retains the document and block identities across the
// native dialog. Switching panes or deleting the block cannot redirect it.
func (a *App) pickReplacementImage(d *document, id, expected string) {
	current := func() bool {
		if d == nil || d.ed.ReadOnly || d.loadErr != nil || d.source || a.residentDocument(d.space.ID, d.rel) != d {
			return false
		}
		for _, leaf := range d.ed.Doc.Leaves() {
			if leaf.Block.ID == id {
				return leaf.Block.Kind == "image" && leaf.Block.URL == expected
			}
		}
		return false
	}
	if !current() {
		return
	}
	done := func(files []string) {
		if len(files) == 0 || !current() {
			return
		}
		data, err := os.ReadFile(files[0])
		if err == nil {
			_, err = ui.DecodeBitmap(data)
		}
		if err != nil {
			a.notify("无法使用所选的图片；%v", err)
			return
		}
		active := a.doc == d
		a.withDocument(d, func() {
			rel, err := a.writeAsset(path.Dir(d.rel), filepath.Base(files[0]), data)
			if err != nil {
				a.notify("替换图片失败；%v", err)
				return
			}
			if d.ed.ReplaceImage(id, expected, rel) && active {
				d.ed.RequestFocus = true
			}
		})
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("重新选择图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		files, err := mygo.Dialog.Open(opts)
		windowUpdate(win)(func() {
			if err != nil {
				a.notify("无法选择图片；%v", err)
				return
			}
			done(files)
		})
	}()
}

func (a *App) revealImage(d *document, src string) {
	file, err := d.localImage(src)
	if err != nil {
		return
	}
	for {
		_, err := os.Stat(file)
		if err == nil {
			if a.revealFile != nil {
				a.revealFile(file)
			} else {
				mygo.Shell.ShowItemInFolder(file)
			}
			return
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(file) == file {
			a.notify("无法定位图片；%v", err)
			return
		}
		file = filepath.Dir(file)
	}
}

// cropImage keeps the part r of the picture id of d as a new PNG beside
// the document and points the picture at it, as one step of its history.
// The original file stays: other pictures may show it.
func (a *App) cropImage(d *document, id, expected string, r image.Rectangle) {
	if d == nil || d.ed.ReadOnly || d.loadErr != nil || d.source {
		return
	}
	full, err := d.localImage(expected)
	if err != nil {
		a.notify("无法裁剪这张图片；%v", err)
		return
	}
	data, err := os.ReadFile(full)
	var src image.Image
	if err == nil {
		src, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		a.notify("无法裁剪这张图片；%v", err)
		return
	}
	r = r.Intersect(src.Bounds().Sub(src.Bounds().Min)).Add(src.Bounds().Min)
	if r.Empty() {
		return
	}
	cut := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(cut, cut.Bounds(), src, r.Min, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, cut); err != nil {
		a.notify("裁剪图片失败；%v", err)
		return
	}
	name := strings.TrimSuffix(filepath.Base(full), filepath.Ext(full)) + i18n.T("-裁剪.png")
	a.withDocument(d, func() {
		rel, err := a.writeAsset(path.Dir(d.rel), name, out.Bytes())
		if err != nil {
			a.notify("裁剪图片失败；%v", err)
			return
		}
		d.ed.ReplaceImage(id, expected, rel)
	})
}

// Always publish a new attachment. Other documents and cards can share the
// original file, including documents outside this space.
func (a *App) savePictureCopy(d *document, id, expected string, data []byte) error {
	stale := errors.New(i18n.T("图片已变化，请重新打开"))
	if d == nil || d.ed.ReadOnly || d.source || d.loadErr != nil || a.residentDocument(d.space.ID, d.rel) != d {
		return stale
	}
	if b := d.ed.Engine.BlockByID(id); b == nil || b.URL != expected {
		return stale
	}
	base := filepath.Base(expected)
	rel, err := a.writeAssetFor(d, path.Dir(d.rel), strings.TrimSuffix(base, filepath.Ext(base))+i18n.T("-标注.png"), data)
	if err != nil {
		return err
	}
	if !d.ed.ReplaceImage(id, expected, rel) {
		return stale
	}
	return nil
}
