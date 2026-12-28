package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

const assetsDir = "assets"

var imageExtensions = []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}

// pickImages asks for pictures, copies them beside the document and
// inserts them at the caret as one step of the undo history.
func (a *App) pickImages() {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	done := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) == d {
			a.withDocument(d, func() { a.insertImages(paths, -1) })
		}
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("插入图片"), Multiple: true,
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			windowUpdate(win)(func() { done(paths) })
		}
	}()
}

// pickCover asks for a picture for the open document's cover, copies it
// beside the document and gives its URL to done.
func (a *App) pickCover(done func(url string)) {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	got := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) != d || d.ed.ReadOnly || len(paths) == 0 {
			return
		}
		if !isImage(paths[0]) {
			a.notify("封面只能是图片（%s）", strings.Join(imageExtensions, "、"))
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.notify("设置封面失败；%v", err)
			return
		}
		target := managedAttachmentTarget(d)
		rel, err := writeAssetForTarget(target, path.Dir(d.rel), filepath.Base(paths[0]), data, a.markSelfWrite)
		if err == nil && !model.ValidCover(rel) {
			if full, e := target.localImage(rel); e == nil {
				if p, e := filepath.Rel(d.space.Root, full); e == nil {
					rel = escapeImagePath(filepath.ToSlash(p))
				}
			}
		}
		if err != nil {
			a.notify("设置封面失败；%v", err)
			return
		}
		done(rel)
	}
	if a.pickFiles != nil {
		a.pickFiles(got)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择封面图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			windowUpdate(win)(func() { got(paths) })
		}
	}()
}

// isImage reports whether a file's name says it is a picture FreeFolio shows.
func isImage(name string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return slices.Contains(imageExtensions, ext)
}

// insertImages copies the pictures among paths beside the document and
// inserts them, in order, as one step of the undo history: before the
// top-level block at index, or at the caret for -1. Files that are no
// pictures are inserted as links.
func (a *App) insertImages(paths []string, at int) {
	if a.doc == nil || a.doc.ed.ReadOnly || a.doc.isMDZ() || a.doc.isDatabase() {
		return
	}
	d := a.doc
	if d == nil || d.loadErr != nil || d.source {
		return
	}
	var blocks []*model.Block
	var skipped []string
	for _, src := range paths {
		if info, err := os.Stat(src); err != nil || !info.Mode().IsRegular() {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		rel, _, err := a.copyAsset(path.Dir(d.rel), src)
		if err != nil {
			a.notify("插入 %s 失败；%v", filepath.Base(src), err)
			continue
		}
		if isImage(src) {
			blocks = append(blocks, imageBlock(filepath.Base(src), rel))
		} else {
			b := model.NewBlock("paragraph", filepath.Base(src))
			b.Runs[0].Style.Link = rel
			blocks = append(blocks, b)
		}
	}
	if len(skipped) > 0 {
		a.notify("未能插入文件，%s", strings.Join(skipped, "、"))
	}
	a.placeImages(blocks, at)
}

// pasteImage saves a picture pasted from the clipboard beside the document
// as a PNG and inserts it at the caret.
func (a *App) pasteImage(png []byte) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	d := a.doc
	if d == nil || d.loadErr != nil || d.source {
		return
	}
	rel, err := a.writeAsset(path.Dir(d.rel), i18n.T("粘贴的图片.png"), png)
	if err != nil {
		a.notify("粘贴图片失败；%v", err)
		return
	}
	a.placeImages([]*model.Block{imageBlock(i18n.T("粘贴的图片"), rel)}, -1)
}

func imageBlock(alt, rel string) *model.Block {
	block := model.NewBlock("image", alt)
	block.URL = rel
	return block
}

// placeImages inserts image blocks as one step of the history: before the
// top-level block at index, or at the caret for -1.
func (a *App) placeImages(blocks []*model.Block, at int) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	if len(blocks) == 0 {
		return
	}
	ed := a.doc.ed
	if at >= 0 {
		ed.Engine.InsertAt(at, blocks...)
	} else {
		ed.Engine.Edit(func() {
			for _, block := range blocks {
				ed.Engine.Insert(block)
			}
		})
	}
	ed.FocusInsertedImage(blocks[len(blocks)-1].ID)
}

// copyAsset copies the file at src into the folder assets beside the
// documents of dir, under a name not taken yet, and returns its URL from
// them, and its bytes.
func (a *App) copyAsset(dir, src string) (string, []byte, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", nil, err
	}
	rel, err := a.writeAsset(dir, filepath.Base(src), data)
	return rel, data, err
}

// Editable embedded boards and document cover fields require workspace-contained paths.
func managedAttachmentTarget(d *document) *document {
	sp := *d.space
	sp.SharedAttachments = ""
	return &document{space: &sp, rel: d.rel}
}

// writeAsset writes data into the folder assets beside the documents of
// dir as a new file named for name, numbered when the name is taken, and
// returns its URL from them. It never replaces a file.
func (a *App) writeAsset(dir, name string, data []byte) (string, error) {
	return a.writeAssetFor(a.doc, dir, name, data)
}

func (a *App) writeAssetFor(d *document, dir, name string, data []byte) (string, error) {
	return writeAssetForTarget(d, dir, name, data, a.markSelfWrite)
}

// Background exports share attachment placement but announce completed writes
// on the UI thread, avoiding concurrent access to the window's file-watch state.
func writeAssetForTarget(d *document, dir, name string, data []byte, written func(string)) (string, error) {
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		return "", err
	}
	// The default is a sibling assets folder; explicit local settings select another target.
	// The URL is relative to the document, so the Markdown also shows the
	// picture in GitHub, VS Code and the HTML export.
	writeDir, urlDir := path.Join(dir, assetsDir), assetsDir
	folderMode := false
	if d.space.IsExternal() {
		writeDir = path.Join(path.Dir(nameOnDisk), assetsDir)
	} else if folder := attachmentFolder(d.space); folder != "" {
		writeDir, urlDir, folderMode = folder, folder, true
	}
	// Refuse a disconnected shared folder instead of silently creating a substitute.
	shared := d.space.SharedAttachments
	if shared != "" {
		if err := checkSharedDirectory(shared); err != nil {
			return "", err
		}
		root, writeDir, urlDir, folderMode = shared, "", "", false
	} else if d.space.BesideNote {
		writeDir, urlDir, folderMode = path.Dir(nameOnDisk), "", false
	} else if d.space.PerDocAssets {
		urlDir = strings.TrimSuffix(path.Base(nameOnDisk), path.Ext(nameOnDisk)) + ".assets"
		writeDir, folderMode = path.Join(path.Dir(nameOnDisk), urlDir), false
	}
	base := assetName(name)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		rel := path.Join(urlDir, name)
		full, err := vault.Resolve(root, path.Join(writeDir, name))
		if err != nil {
			return "", err
		}
		if _, err := os.Lstat(full); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if shared == "" {
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return "", err
			}
		}
		if err := fsutil.CreateFileAtomic(full, data, 0o644); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue // taken meanwhile
			}
			return "", err
		}
		if written != nil {
			written(full)
		}
		if shared != "" {
			docPath, err := resolveFile(d.space, d.rel)
			if err != nil {
				return "", err
			}
			rel = attachmentReference(docPath, full)
		} else if folderMode {
			rel = docRelativeURL(dir, path.Join(urlDir, name))
		}
		return rel, nil
	}
}

// assetName is a file's name as a URL can hold it without escapes:
// spaces and the characters Markdown's links mind become dashes.
func assetName(name string) string {
	r := strings.NewReplacer(" ", "-", "(", "-", ")", "-", "[", "-", "]", "-", "<", "-", ">", "-", "#", "-", "?", "-", "%", "-")
	name = r.Replace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}
