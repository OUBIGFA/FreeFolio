package app

// File manager drops, adapted from ArcMD fcb7cd3. Documents already in a
// registered space open in place. Only outside documents can be imported.

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

const fileDropFadeDur = 180 * time.Millisecond

type fileDropKind uint8

const (
	fileDropNone fileDropKind = iota
	fileDropWindow
	fileDropSidebar
	fileDropFolder
)

// fileDropState is the drop target under files dragged over the window
// this frame, and the one the overlay last showed, which it fades out.
type fileDropState struct {
	kind      fileDropKind
	name      string
	lastKind  fileDropKind
	lastName  string
	overSince time.Time
}

// setFileDropOver records the target under the dragged files; a later,
// more specific target in the same frame (sidebar, folder) wins.
func (a *App) setFileDropOver(kind fileDropKind, name string) {
	a.fileDrop.kind, a.fileDrop.name = kind, name
}

// splitSpaceDrop keeps all owned documents out of the copy paths. Open the
// first one after processing the rest, while the drop target is still active.
func (a *App) splitSpaceDrop(paths []string) (owner *space.Space, rel string, rest []string) {
	for _, src := range paths {
		if !vault.IsDocument(src) {
			rest = append(rest, src)
			continue
		}
		full, err := resolveSystemPath(src)
		if err != nil {
			a.notify("无法打开文件；%v", err)
			continue
		}
		if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() || !vault.IsDocument(full) {
			a.notify("不支持打开此文件类型：%s", filepath.Base(src))
			continue
		}
		if sp, name := a.owningSpace(full); sp == nil {
			rest = append(rest, src)
		} else if owner == nil {
			owner, rel = sp, name
		}
	}
	return owner, rel, rest
}

// importDroppedFiles imports outside documents into the destination folder.
func (a *App) importDroppedFiles(sp *space.Space, dir string, paths []string) {
	if sp == nil || sp.IsExternal() || len(paths) == 0 || !a.flushForTask() {
		return
	}
	owner, original, outside := a.splitSpaceDrop(paths)
	var created, skipped []string
	for _, src := range outside {
		if !vault.IsDocument(src) {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		rel, err := vault.ImportFile(src, sp.Root, dir)
		if err != nil {
			a.notify("导入 %s 失败；%v", filepath.Base(src), err)
			continue
		}
		created = append(created, rel)
	}
	if len(skipped) > 0 {
		a.notify("未导入不支持的文件：%s", strings.Join(skipped, "、"))
	}
	if len(created) > 0 {
		for cur := dir; cur != "." && cur != ""; cur = path.Dir(cur) {
			sp.SetExpanded(cur, true)
		}
		a.saveState()
		a.refreshTree()
		a.refreshSearch()
		a.offerUndo(fmt.Sprintf(i18n.T("已导入到「%s」"), folderName(sp, dir)), countLabel(created), func() {
			// trashGroup acts on the active space, which the undo
			// switches back to if the user has left it.
			if a.state.ActiveSpace() != sp {
				a.switchSpace(sp.ID)
			}
			if a.state.ActiveSpace() == sp {
				a.trashGroup(created)
			}
		})
	}
	if owner != nil {
		a.openSpaceFile(owner, original)
	} else if len(created) > 0 {
		a.openIn(sp, created[0])
	}
}

// A mixed drop must not turn a space document into a copied attachment.
func (a *App) dropAttachments(paths []string, insert func([]string)) {
	owner, rel, rest := a.splitSpaceDrop(paths)
	if len(rest) > 0 {
		insert(rest)
	}
	if owner != nil && a.flushForTask() {
		a.openSpaceFile(owner, rel)
	}
}

// Space documents open in place even when other dropped files become links.
func (a *App) editorFileDrop(d *document, paths []string, at int) {
	link := a.prefs.Files.LinkOnDrop && acceptsAttachments(d)
	if link || slices.ContainsFunc(paths, func(p string) bool { return isImage(p) || !vault.IsDocument(p) }) {
		insert := func(files []string) {
			if link {
				a.attachments.insertOriginalFiles(d, files, at)
			} else {
				a.insertImages(files, at)
			}
		}
		if at < 0 { // Pasting attachments at the caret must not navigate.
			insert(paths)
		} else {
			a.dropAttachments(paths, insert)
		}
		return
	}
	if a.files != nil {
		// Opening a dropped document follows its registered space ownership.
		for _, p := range paths {
			a.openSystemFile(p)
		}
		return
	}
	if d == nil || d.space == nil || d.space.IsExternal() {
		a.dropAttachments(paths, func(files []string) { a.insertImages(files, at) })
		return
	}
	dir := ""
	if parent := path.Dir(d.rel); parent != "." {
		dir = parent
	}
	a.importDroppedFiles(d.space, dir, paths)
}

// fileDropOverlay shows where dragged files would land: a card over the
// window, or a pill at the sidebar's foot naming the folder. It takes no
// input, so the drop reaches the element under it.
func (a *App) fileDropOverlay(c *ui.Context) {
	active := a.fileDrop.kind != fileDropNone
	if !active && a.fileDrop.lastKind == fileDropNone {
		return
	}
	first := active && a.fileDrop.lastKind == fileDropNone
	if active {
		if first {
			a.fileDrop.overSince = c.Now()
		}
		a.fileDrop.lastKind, a.fileDrop.lastName = a.fileDrop.kind, a.fileDrop.name
	}
	kind, name := a.fileDrop.lastKind, a.fileDrop.lastName
	ui.Overlay(c, func() {
		root := ui.Box(c.Key("file-drop-overlay")).Absolute().Left(0).Top(0).Right(0).Bottom(0).IgnoreInput(true)
		if first && !a.reduceMotion {
			root.Jump("in", 0)
		}
		target := float32(0)
		if active {
			target = 1
		}
		v := root.Animate("in", target, fileDropFadeDur)
		if a.reduceMotion {
			v = target
		}
		if v < 0.01 && !active {
			root.Hidden(true)
			a.fileDrop.lastKind, a.fileDrop.lastName, a.fileDrop.overSince = fileDropNone, "", time.Time{}
			return
		}
		t := c.Theme()
		cols := previewColors(t, a.look)
		// The dashed rim breathes while files hover, unless motion is
		// reduced.
		breathe := float32(0)
		if active && !a.reduceMotion {
			breathe = float32(0.5 + 0.5*math.Sin(c.Now().Sub(a.fileDrop.overSince).Seconds()*3.2))
			c.AnimationFrame()
		}
		rim := t.Accent.Alpha((0.6 + 0.25*breathe) * v)
		if kind == fileDropWindow {
			scrim := float32(0.14)
			if t.Dark {
				scrim = 0.32
			}
			root.Background(black.Alpha(scrim * v)).Center()
			root.Children(func() {
				card := ui.Column(c.Key("file-drop-card")).Width(340).Padding(44, 32).Center().Gap(12).Radius(16).
					Background(cols.fill).
					Opacity(v)
				card.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Stroke(r, scaleAlpha(cols.rim, v), 18, 1)
					inset := ui.Rect{X: r.X + 7, Y: r.Y + 7, W: max(0, r.W-14), H: max(0, r.H-14)}
					p.Fill(inset, t.Accent.Alpha(0.045*v), 12)
					p.StrokeDashed(inset, rim, 12, 1.5)
				})
				card.Children(func() {
					ui.Icon(c, iconFileImport).FontSize(36).TextColor(t.Accent.Alpha(v))
					ui.Text(c, i18n.T("在所属空间打开原文档")).FontSize(15).FontWeight(600).TextColor(cols.title).SingleLine()
					ui.Text(c, fmt.Sprintf(i18n.T("空间外的文档导入到「%s」"), name)).FontSize(12).TextColor(cols.muted).SingleLine()
				})
			})
			return
		}
		root.Children(func() {
			pill := ui.Row(c.Key("file-drop-pill")).Absolute().Bottom(56).Width(a.sidebarW()-20).
				Padding(16, 20).Radius(12).Gap(16).AlignItems(ui.Center).Background(cols.fill).
				Opacity(v).Translate(0, 8*(1-v))
			if !a.prefs.SidebarLeft {
				pill.Left(ui.Auto).Right(10)
			}
			pill.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Stroke(r, scaleAlpha(cols.rim, v), 12, 1)
				p.StrokeDashed(ui.Rect{X: r.X + 2.5, Y: r.Y + 2.5, W: max(0, r.W-5), H: max(0, r.H-5)}, rim, 10, 1.25)
			})
			pill.Children(func() {
				ui.Icon(c, iconFileImport).FontSize(20).TextColor(t.Accent.Alpha(v))
				ui.Column(c.Key("file-drop-pill-text")).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, i18n.T("在所属空间打开原文档")).FontSize(12.5).FontWeight(600).TextColor(cols.title).SingleLine()
					ui.Text(c, fmt.Sprintf(i18n.T("空间外的文档导入到「%s」"), name)).FontSize(11).TextColor(cols.muted).SingleLine()
				})
			})
		})
	})
}
