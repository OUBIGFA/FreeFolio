package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/egoist/mygo"
)

// exportBoardImages saves the board's selected pictures into a folder the
// user picks, each with the export watermark when one is set. Existing
// files are never replaced: a taken name gets a number.
func (a *App) exportBoardImages(images []editor.BoardExportImage) {
	if a.win == nil || len(images) == 0 {
		return
	}
	win, mark := a.win, a.exportWatermark()
	go func() {
		dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("导出所选图片"), Directory: true, CreateDirectories: true})
		if err == nil && len(dirs) == 0 {
			return
		}
		n := 0
		if err == nil {
			n, err = writeExportImages(dirs[0], images, mark)
		}
		windowUpdate(win)(func() {
			if err != nil {
				a.notify("导出图片失败；%v", err)
				return
			}
			a.notify("已导出 %d 张图片", n)
		})
	}()
}

// writeExportImages writes the pictures into dir and returns how many it
// wrote; it stops at the first failure.
func writeExportImages(dir string, images []editor.BoardExportImage, mark watermark.Settings) (int, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return 0, errors.New(i18n.T("所选位置不是文件夹"))
	}
	for i, img := range images {
		data, ext, err := editor.WatermarkFile(img.Data, mark)
		if err != nil {
			return i, err
		}
		if ext == "" {
			ext = filepath.Ext(img.Name)
		}
		base := clipper.SafeDocTitle(strings.TrimSuffix(img.Name, filepath.Ext(img.Name)))
		if base == "" {
			base = fmt.Sprintf("image-%02d", i+1)
		}
		dest := filepath.Join(dir, base+ext)
		for k := 2; fileExists(dest); k++ {
			dest = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, k, ext))
		}
		if err := fsutil.WriteFileAtomic(dest, data, 0o644); err != nil {
			return i, err
		}
	}
	return len(images), nil
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}
