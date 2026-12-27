package app

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The file registry lives only as long as this session. Its resolver accepts
// individual user-selected paths and never walks their parent directories.
//
// The browser comes when a loose file opens and goes with its last tab.
// Opening a space document or "返回空间" restores the suspended workspace.
type fileSession struct {
	marks     space.State
	locations *space.Space
	previous  *document
	split     *splitGroup
	// order lists the tabs, left to right, by their names in locations.
	order []string
	// readOnly remembers each tab's lock while another tab is shown, since
	// only the shown tab keeps an editor.
	readOnly map[string]bool
	// middle is the tab a middle press began on; releasing over it closes it.
	middle string
	// revealed is the tab last scrolled into the tab strip's view.
	revealed string
	// endWidth caches the right-side toolbar group width from the previous frame
	// so narrow windows can bound the left-side word count without hiding tabs.
	endWidth float32
	// openWidth is the open button's width from the previous frame, taken
	// from the room the tabs share.
	openWidth float32
	// closing is set once the last tab asked the window to close. Close is
	// posted, so frames still draw until it lands; they draw nothing rather
	// than flash the empty browser the user did not ask to keep.
	closing bool
	// shown and place are the tab shown when the browser was left for the
	// spaces and where it was read to, kept even when places are not
	// remembered across launches, since going back continues the session.
	shown    string
	place    filePlace
	hasPlace bool
	// wheel gathers a touchpad's vertical scrolling over the title bar until
	// it amounts to one tab.
	wheel float32
}

// fileTabWheelStep is how far a touchpad scrolls over the title bar to move
// one tab; a mouse wheel moves one tab a notch.
const fileTabWheelStep = 48

func (a *App) openLooseFile(full string) bool {
	if a.doc != nil && a.doc.fullPath() == full && a.files != nil {
		a.settingsOpen = false
		return true
	}
	f := a.files
	if f == nil && a.filesAway != nil {
		// The browser left for the spaces comes back with its tabs.
		f = a.filesAway
		f.previous, f.split = a.doc, a.split
	}
	if f == nil {
		f = &fileSession{locations: &space.Space{ID: space.ExternalID, Name: i18n.T("文件浏览"), AttachmentReadRoots: a.prefs.LooseAttachmentReadRoots, OriginalFiles: a.prefs.LooseOriginalFiles, SharedAttachments: a.prefs.Files.SharedAttachments, BesideNote: a.prefs.Files.BesideNote, PerDocAssets: a.prefs.Files.PerDocAssets}, previous: a.doc, split: a.split, readOnly: map[string]bool{}}
	}
	if a.files != nil && a.split != nil {
		for i, pane := range a.split.panes {
			if pane.doc != nil && pane.doc.fullPath() == full {
				a.focusPane(i, true)
				a.palette.open = false
				a.settingsOpen = false
				return true
			}
		}
	}
	name := f.locations.AddExternal(full)
	text, err := readFile(f.locations, name)
	if err != nil {
		// A tab whose file is gone closes with the failed attempt to show it.
		if !slices.Contains(f.order, name) || errors.Is(err, os.ErrNotExist) && a.fileTabShown() != name {
			f.order = slices.DeleteFunc(f.order, func(n string) bool { return n == name })
			delete(f.locations.ExternalFiles, name)
			delete(f.readOnly, name)
		}
		a.notify("无法打开文件；%v", err)
		return false
	}
	if a.files == nil {
		a.suspendSplit()
		a.files, a.filesAway = f, nil
	}
	shown := a.fileTabShown()
	if !slices.Contains(f.order, name) {
		at := len(f.order)
		if i := slices.Index(f.order, shown); i >= 0 && a.prefs.Files.TabAfterCurrent {
			at = i + 1
		}
		f.order = slices.Insert(f.order, at, name)
	}
	f.closing = false
	if shown != "" {
		f.readOnly[shown] = a.doc.ed.ReadOnly
		a.noteFilePlace(a.doc)
	}
	old := a.doc
	a.doc = openDocument(f.locations, name, text, false)
	a.syncSplit()
	a.palette.open = false
	// The browser shows the file opened: the settings page, which covers the
	// window, gives way to it.
	a.settingsOpen = false
	a.retireClosedDocuments(old)
	a.restoreFilePlace(a.doc)
	readOnly, seen := f.readOnly[name]
	if !seen {
		readOnly = a.prefs.Files.ReadOnly
	}
	a.doc.ed.SetReadOnly(readOnly)
	a.doc.restoreReading(a.prefs)
	// Opening a file tab is a browsing action; wait for explicit user input
	// before giving the editor focus and showing a content selection.
	return true
}

// fileTabShown is the name of the tab the browser shows, "" for none.
func (a *App) fileTabShown() string {
	if f := a.files; f != nil && a.doc != nil && a.doc.space == f.locations {
		return a.doc.rel
	}
	return ""
}

// showFileTab saves the shown tab and shows the tab of rel.
func (a *App) showFileTab(rel string) bool {
	f := a.files
	if f == nil || a.fileTabShown() == rel {
		return f != nil
	}
	return a.flushCurrent() && a.openLooseFile(f.locations.ExternalFiles[rel])
}

// stepFileTab shows the tab by after the shown one, wrapping around.
func (a *App) stepFileTab(by int) {
	f := a.files
	if f == nil || len(f.order) < 2 {
		return
	}
	i := max(0, slices.Index(f.order, a.fileTabShown()))
	a.showFileTab(f.order[(i+by+len(f.order))%len(f.order)])
}

func (a *App) leaveFileMode() bool {
	if a.files == nil {
		return true
	}
	if !a.flush() {
		return false
	}
	var closed []*document
	if a.split != nil {
		for _, p := range a.split.panes {
			if p.doc != nil {
				a.noteFilePlace(p.doc)
				closed = append(closed, p.doc)
			}
		}
	}
	a.noteFilePlace(a.doc)
	f := a.files
	f.shown, f.hasPlace = a.fileTabShown(), false
	if f.shown != "" {
		f.readOnly[f.shown] = a.doc.ed.ReadOnly
		f.place, f.hasPlace = placeOf(a.doc)
	}
	old := a.doc
	a.doc, a.split = f.previous, f.split
	// Kept for the file-mode shortcut, without the space's documents it held.
	f.previous, f.split, f.wheel = nil, nil, 0
	a.files, a.filesAway = nil, nil
	if len(f.order) > 0 {
		a.filesAway = f
	}
	a.palette.open = false
	a.retireClosedDocuments(append(closed, old)...)
	if a.launch.resumeSpace {
		a.launch.resumeSpace = false
		a.resumeLaunchSpace(a.launch.firstRun, nil)
	}
	return true
}

// returnToFileMode shows again the file browser left for the spaces: its
// tabs as they were, the tab then shown at the place it was read to.
func (a *App) returnToFileMode() bool {
	f := a.filesAway
	if a.files != nil {
		return true
	}
	if f != nil {
		a.dropMissingFileTabs(f)
	}
	if f == nil || len(f.order) == 0 {
		a.filesAway = nil
		a.notify("没有可返回的文件浏览标签页")
		return false
	}
	shown := f.shown
	if !slices.Contains(f.order, shown) {
		shown = f.order[0]
	}
	if !a.flushForTask() || !a.openLooseFile(f.locations.ExternalFiles[shown]) {
		return false
	}
	if f.hasPlace && shown == f.shown {
		applyFilePlace(a.doc, f.place)
	}
	return true
}

// wheelFileTab switches tabs by the vertical scrolling over the title bar:
// a tab a notch of a mouse wheel, down to the right; sideways scrolling is
// left to the tab strip. It reports whether it took the event.
func (a *App) wheelFileTab(f *fileSession, ev ui.InputEvent) bool {
	if a.prefs.Files.NoWheelTabs || ev.Kind != ui.InputScroll || len(f.order) < 2 || abs32(ev.DY) <= abs32(ev.DX) {
		return false
	}
	if ev.Momentum {
		return true // a touchpad's coasting moves no further tabs
	}
	if !ev.Precise {
		f.wheel = 0
		if ev.DY > 0 {
			a.stepFileTab(1)
		} else {
			a.stepFileTab(-1)
		}
		return true
	}
	f.wheel += ev.DY
	for abs32(f.wheel) >= fileTabWheelStep {
		if f.wheel > 0 {
			f.wheel -= fileTabWheelStep
			a.stepFileTab(1)
		} else {
			f.wheel += fileTabWheelStep
			a.stepFileTab(-1)
		}
	}
	return true
}

// Reopening a tray-resident window should not resurrect an empty file browser.
// Otherwise the window comes back as it was left: FreeFolio never quit, so the
// home page preference (StartAtHome) waits for the next launch.
func (a *App) prepareWindowReopen() {
	if a.files != nil && len(a.files.order) == 0 {
		a.leaveFileMode()
	}
}

// closeFileTab closes the tab of rel, showing its right neighbor, else its
// left, when it was shown. The last tab takes the window with it unless the
// user keeps the empty browser; it never returns to the spaces.
func (a *App) closeFileTab(rel string) {
	f := a.files
	i := -1
	if f != nil {
		i = slices.Index(f.order, rel)
	}
	if i < 0 {
		return
	}
	if a.split != nil {
		for i, p := range a.split.panes {
			if p.doc != nil && p.doc.rel == rel && p.doc.space == f.locations {
				a.focusPane(i, false)
				if !a.flushCurrent() {
					return
				}
				a.noteFilePlace(p.doc)
				a.closePane(i)
				if a.split != nil && slices.Contains(a.split.panes, p) {
					return
				}
				break
			}
		}
	}
	shown := a.fileTabShown() == rel
	if shown && !a.flushCurrent() {
		return
	}
	if shown {
		a.noteFilePlace(a.doc)
	}
	delete(f.locations.ExternalFiles, rel)
	delete(f.readOnly, rel)
	f.order = slices.Delete(f.order, i, i+1)
	if !shown {
		return
	}
	old := a.doc
	a.doc = nil
	defer a.retireClosedDocuments(old)
	if len(f.order) > 0 {
		a.openLooseFile(f.locations.ExternalFiles[f.order[min(i, len(f.order)-1)]])
		return
	}
	if !a.prefs.Files.KeepOpen && a.closeMain != nil {
		f.closing = true
		a.closeMain()
	}
}

// closeOtherFileTabs keeps the tab of rel and closes those drop picks by
// their index, rel's being keep. It shows rel first, so no tab that closes
// has to open another on the way.
func (a *App) closeOtherFileTabs(rel string, drop func(i, keep int) bool) {
	f := a.files
	if f == nil || !a.showFileTab(rel) {
		return
	}
	keep := slices.Index(f.order, rel)
	var gone []string
	for i, name := range f.order {
		if i != keep && drop(i, keep) {
			gone = append(gone, name)
		}
	}
	for _, name := range gone {
		a.closeFileTab(name)
	}
}

func (a *App) chooseSaveAs() {
	d, win := a.doc, a.win
	if d == nil || d.loadErr != nil || d.isPDF() || win == nil {
		return
	}
	options := mygo.SaveDialogOptions{Parent: win, Title: i18n.T("另存为"), DefaultPath: d.fullPath(), Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md", "markdown", "mdx"}}, {Name: "Legacy", Extensions: []string{"arcmd"}}}}
	go func() {
		dest, err := mygo.Dialog.Save(options)
		win.Update(func() {
			if err != nil {
				a.notify("另存为失败；%v", err)
				return
			}
			if dest != "" && a.doc == d {
				a.saveAs(dest)
			}
		})
	}()
}

// The destination receives the committed model. A conflict on the original
// can thus be rescued to a different file without overwriting the original.
func (a *App) saveAs(dest string) bool {
	d := a.doc
	if d == nil || d.loadErr != nil || d.isPDF() {
		return false
	}
	if filepath.Ext(dest) == "" {
		dest += ".md"
	}
	if !vault.IsText(dest) {
		a.notify("请选择 Markdown 或兼容文档格式")
		return false
	}
	d.waitAsyncSave()
	srcInfo, _ := os.Stat(d.fullPath())
	dstInfo, statErr := os.Stat(dest)
	if srcInfo != nil && dstInfo != nil && os.SameFile(srcInfo, dstInfo) {
		return a.flushCurrent()
	}
	for _, other := range a.residentDocuments() {
		if other != d && dstInfo != nil {
			info, _ := os.Stat(other.fullPath())
			if info != nil && os.SameFile(info, dstInfo) {
				a.notify("文件已打开，请先关闭目标文件")
				return false
			}
		}
	}
	committed := d.ed.Committed()
	text := d.diskText
	err := committed.Validate()
	if err == nil {
		switch {
		case strings.EqualFold(filepath.Ext(dest), ".arcmd"):
			text, err = committed.Encode()
		case d.dirty() || strings.EqualFold(filepath.Ext(d.rel), ".arcmd"):
			text = editor.ExportMarkdown(committed)
		}
	}
	if err == nil {
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			err = fsutil.CreateFileAtomic(dest, []byte(text), 0644)
		case statErr != nil:
			err = statErr
		default:
			err = fsutil.WriteFileAtomic(dest, []byte(text), dstInfo.Mode().Perm())
		}
	}
	if err != nil {
		a.notify("另存为失败；%v", err)
		return false
	}
	// Restore the original's on-disk model before navigation flushes editors.
	if d.dirty() || d.conflict || d.missing {
		if original, e := readFile(d.space, d.rel); e == nil {
			a.replaceDoc(original)
		} else {
			a.replaceReferences(d, nil)
		}
	}
	f, from := a.files, d.rel
	// Save As replaces this tab; a separate open follows folder ownership.
	if f != nil {
		if !a.flushForTask() || !a.openLooseFile(dest) {
			return false
		}
	} else if !a.openSystemFile(dest) {
		return false
	}
	if f != nil && a.files == f && d.space == f.locations && a.doc.rel != from {
		// The copy takes the original's tab, as an editor's save as does.
		to := a.doc.rel
		f.order = slices.DeleteFunc(f.order, func(name string) bool { return name == to })
		if i := slices.Index(f.order, from); i >= 0 {
			f.order[i] = to
			delete(f.locations.ExternalFiles, from)
			delete(f.readOnly, from)
		} else {
			f.order = append(f.order, to)
		}
	}
	return true
}

// fileBarHeight is the least height of the file browser's bar.
const fileBarHeight = 44

// fileView is the file browser: one bar of tabs over the page. It shows no
// paths; "返回空间" restores the suspended workspace.
func (a *App) fileView(c *ui.Context) {
	f := a.files
	w, _ := c.Size()
	base := a.appearanceTheme(c.Theme())
	a.docTheme = base
	a.paperDark = base.Dark
	a.look = lookOf(space.NewTheme(0), a.paperDark)
	t := spaceTheme(base, a.look)
	c.SetTheme(t)
	a.syncWatches()
	if a.autosaveEnabled() {
		for _, d := range a.visibleDocuments() {
			d.autosaveWith(c, a.asyncPost())
		}
	}
	for _, n := range a.notices {
		c.Toast(n)
	}
	a.notices = nil
	for _, u := range a.undos {
		c.AddToast(u)
	}
	a.undos = a.undos[:0]
	if !a.settingsOpen && !a.oneBotEditShortcuts(c) {
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyO):
			a.chooseExternalFiles()
		case a.pressed(c, "settings"):
			a.openSettings(tabFiles)
		case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS):
			a.chooseSaveAs()
		case a.pressed(c, "save"):
			if a.doc.isPDF() && a.doc.pdf.HasMarks() {
				a.pdfPages.saveMarks(a.doc)
			} else {
				a.flushCurrent()
			}
		case c.Shortcut(ui.Cmd, ui.KeyW):
			a.closeFileTab(a.fileTabShown())
		case c.Shortcut(ui.Ctrl, ui.KeyTab):
			a.stepFileTab(1)
		case c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab):
			a.stepFileTab(-1)
		case a.pressed(c, "file-mode"):
			a.leaveFileMode()
		case a.pressed(c, "split-add"):
			a.addSplitPane()
		case a.pressed(c, "split-close"):
			if a.split != nil {
				a.closePane(a.split.active)
			}
		case a.pressed(c, "split-next"):
			a.cyclePane()
		case a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-in"):
			a.zoom.stepPageZoom(1)
		case a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-out"):
			a.zoom.stepPageZoom(-1)
		case a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-reset"):
			a.zoom.resetPageZoom()
		case a.pressed(c, "source"):
			a.toggleSource()
		case a.pressed(c, "full-width"):
			a.toggleFullWidth()
		case a.pressed(c, "outline"):
			a.toggleOutline()
		case a.pressed(c, "export-pdf"):
			a.pdfExports.exportPDF()
		case a.pressed(c, "ask"):
			a.qa.toggleQA()
		}
	}
	a.resized = w != a.winW
	a.winW = w
	a.qa.resizing = false
	c.Root().Background(t.Background)
	// Read-only previews have no editor drop target. The window also covers
	// the tab bar and any area not handled by a more specific target.
	frame := ui.Column(c.Key("file-mode")).Fill().Background(t.Background)
	for _, file := range frame.DroppedFiles() {
		a.openSystemFile(file)
	}
	if a.files != f {
		return
	}
	frame.Children(func() {
		if f.closing && len(f.order) == 0 {
			return
		}
		if a.fileBar(c, f); a.files != f {
			return
		}
		// The bar keeps the whole width; OneBot slides in flat beside the
		// page, parted from it by a line, as the page lies flat under the bar.
		drawFileContent := func(panel float32) {
			if a.split != nil {
				ui.Column(c.Key("file-split")).Grow(1).MinWidth(0).MinHeight(0).Padding(4, 8, 8, 8).Children(func() { a.splitView(c) })
			} else if d := a.doc; d != nil {
				paper := ui.Themed(c.Key("file-paper"), documentTheme(a.paperDark)).Grow(1).MinWidth(0).MinHeight(0).Clip()
				borderCol := editorCardBorder(t)
				paper.DrawOver(func(p *ui.Painter, r ui.Rect) {
					if r.W > 0 {
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, borderCol, 0)
					}
				})
				paper.Children(func() { a.documentContent(c, d, w-panel) })
			} else {
				ui.Column(c.Key("file-empty-pane")).Grow(1).MinWidth(0).Children(func() { a.fileEmpty(c) })
			}
		}
		if a.qa.oneBotHorizontal() {
			body := ui.Column(c.Key("file-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
			body.Children(func() {
				target := float32(0)
				if a.qa.open {
					target = a.qa.oneBotExtent(c, 0)
				}
				motion := a.qa.oneBotMotion()
				if motion == 0 {
					a.qa.shown = body.Jump("qa-width", target)
				} else {
					a.qa.shown = body.Animate("qa-width", target, motion)
				}
				a.qa.resizing = a.qa.resizing || a.qa.dragging || a.qa.shown != target
				a.qa.oneBotResizer(c, 0)
				if a.qa.oneBotPosition() == oneBotTop {
					a.qa.qaPanel(c, 0)
					drawFileContent(0)
				} else {
					drawFileContent(0)
					a.qa.qaPanel(c, 0)
				}
			})
		} else {
			body := ui.Row(c.Key("file-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
			if a.qa.oneBotPosition() == oneBotLeft {
				body.Reverse()
			}
			body.Children(func() {
				a.qa.oneBotResizer(c, 0)
				target := float32(0)
				if a.qa.open {
					target = a.qa.oneBotExtent(c, 0)
				}
				motion := a.qa.oneBotMotion()
				if motion == 0 {
					a.qa.shown = body.Jump("qa-width", target)
				} else {
					a.qa.shown = body.Animate("qa-width", target, motion)
				}
				a.qa.resizing = a.qa.resizing || a.qa.dragging || a.qa.shown != target
				drawFileContent(a.qa.shown)
				a.qa.qaPanel(c, 0)
			})
		}
	})
	a.paletteView(c)
	a.unsavedPromptView(c)
	a.databases.databasePeekModal(c)
	a.settingsView(c)
	a.chatgpt.chatGPTWelcomeView(c)
	a.pdfExports.pdfExportView(c)
	if !a.inWindow(a.pdfPages.doc) {
		a.pdfPages.pdfPagesView(c)
	}
	a.mainWindowButtons(c)
}

// fileBar holds the tabs and, at its end, the page's tools, the menu and
// the way back. Its free stretch drags the window; files dropped on it open.
func (a *App) fileBar(c *ui.Context, f *fileSession) {
	bar := a.titleBar(c)
	row := ui.Row(c.Key("file-toolbar")).Height(max(bar.Height, fileBarHeight)).Shrink(0).Gap(8).AlignItems(ui.Center).DragWindow().
		HandleInput(func(ev ui.InputEvent) bool { return a.files == f && a.wheelFileTab(f, ev) })
	row.Children(func() {
		start := ui.Row(c.Key("file-toolbar-start")).Shrink(0).Gap(8).AlignItems(ui.Center).PaddingStart(bar.Left + 10).Children(func() {
			logo := ui.Image(c, brandLogo()).Size(18, 18).Shrink(0)
			if d := a.doc; hasWordCount(d) {
				logo.Margin(0, 4, 0, 0)
				maxW := float32(0)
				if rowW := row.LayoutBounds().W; rowW > 0 && f.endWidth > 0 {
					// Keep room for at least a tab and the trailing "+" open button on narrow windows.
					maxW = max(64, rowW-(bar.Left+36)-f.endWidth-108)
				}
				d.ed.WordButtonFit(c, maxW, 30)
			} else {
				logo.Margin(0, 8, 0, 0)
			}
		})
		end := ui.Row(c.Key("file-toolbar-end")).Shrink(0).Gap(8).AlignItems(ui.Center).PaddingEnd(bar.Right + 8).MarginStart(ui.Auto).Children(func() {
			if a.split != nil || a.doc != nil && a.doc.loadErr == nil {
				a.addSplitButton(c, a.addSplitPane)
			}
			if d := a.doc; d != nil && d.loadErr == nil {
				a.documentCorner(c, d)
			}
			ask := iconButton(c, "ask", iconAsk, i18n.T("OneBot"), a.withKey(i18n.T("向打开的文件提问"), "ask"), false).Shrink(0)
			if a.qa.open {
				ask.Background(navigationFill(c.Theme()))
			}
			if ask.Clicked() {
				a.qa.toggleQA()
			}
			a.fileMenu(c, f)
			if shellAction(c, "return", iconBack, i18n.T("返回空间")).Tooltip(a.withKey(i18n.T("返回空间"), "file-mode")).Clicked() {
				a.leaveFileMode()
			}
		})
		if w := end.LayoutBounds().W; w > 0 {
			f.endWidth = w
		}
		if a.files != f {
			return
		}
		// Center the tabs while their trailing open button also clears the
		// page tools. Narrow windows keep the button outside the scrolling strip.
		b, l, r := row.LayoutBounds(), start.LayoutBounds(), end.LayoutBounds()
		from, to := l.X+l.W-b.X+12, r.X-b.X-12
		area := ui.Row(c.Key("file-tab-area")).Absolute().Top(0).Bottom(0).Gap(8).AlignItems(ui.Center).Clip()
		var strip, tabs, open ui.Element
		tabMax := a.fileTabMaxWidth(c, f, to-from-8-f.openWidth)
		area.Children(func() {
			strip = ui.ScrollHorizontal(c.Key("file-tabs")).Shrink(1).MinWidth(0).Role(ui.RoleTabList).Label(i18n.T("已打开的文件"))
			strip.Children(func() {
				tabs = ui.Row(c.Key("file-tab-row")).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
					for i, rel := range slices.Clone(f.order) {
						if a.files != f {
							return
						}
						a.fileTab(c, f, i, rel, tabMax)
					}
				})
			})
			open = iconButton(c, "open", iconPlus, i18n.T("打开文件"), i18n.T("打开文件")+" ("+combo(ui.Cmd, ui.KeyO).Label()+")", false).Shrink(0)
			if open.Clicked() {
				a.chooseExternalFiles()
			}
		})
		if w := open.LayoutBounds().W; w > 0 {
			f.openWidth = w
		}
		width := tabs.LayoutBounds().W
		groupWidth := width + 8 + open.LayoutBounds().W
		centered := (b.W - width) / 2
		if width > 0 && centered >= from && centered+groupWidth <= to {
			area.Left(centered).Width(groupWidth)
		} else {
			area.Left(from).Width(max(0, to-from))
		}
		// Measured bounds arrive after building the view. Recheck placement
		// and reveal the active tab when a resize changes its visible space.
		for _, element := range []ui.Element{row, start, end, tabs, strip, open} {
			before := element.LayoutBounds()
			isStrip := element == strip
			element.Draw(func(_ *ui.Painter, now ui.Rect) {
				if now != before {
					if isStrip && now.W != before.W {
						f.revealed = ""
					}
					c.AnimationFrame()
				}
			})
		}
	})
}

// fileTabLabel names rel's tab by its file name, and its folder too when
// another open file has the same name.
func fileTabLabel(f *fileSession, rel string) string {
	full := f.locations.ExternalFiles[rel]
	name := filepath.Base(full)
	for _, other := range f.order {
		if other != rel && filepath.Base(f.locations.ExternalFiles[other]) == name {
			// The folder tells two files of one name apart without a path.
			return vault.DisplayName(name + " · " + filepath.Base(filepath.Dir(full)))
		}
	}
	return vault.DisplayName(name)
}

// Tab widths: the least a tab takes, and the most each takes when the
// tabs do not all fit, so that the strip scrolls rather than squeezing
// every name.
const (
	fileTabMinWidth = 72
	fileTabCapWidth = 240
)

// fileTabMaxWidth is the widest a tab may grow within avail, the strip's
// room. Tabs that all fit show their names whole; otherwise the room is
// shared out, short names keeping their width and long ones splitting the
// rest, but never below fileTabCapWidth.
func (a *App) fileTabMaxWidth(c *ui.Context, f *fileSession, avail float32) float32 {
	if avail <= 0 || len(f.order) == 0 {
		return fileTabCapWidth
	}
	// Match fileTab's insets and child gaps, with a pixel for rounding.
	// Reserve the selected weight so switching tabs still shows the whole title.
	extra := float32(16 + 8 + 8 + 1)
	if !a.prefs.Files.HideTabClose {
		extra += 8 + 20
	}
	widths := make([]float32, len(f.order))
	for i, rel := range f.order {
		w, _ := c.MeasureText(0, ui.Span{Text: fileTabLabel(f, rel), Size: 13, Weight: 600})
		widths[i] = max(fileTabMinWidth, float32(math.Ceil(float64(w)))+extra)
	}
	avail -= float32(4 * (len(widths) - 1))
	slices.Sort(widths)
	for i, w := range widths {
		// What is left, shared by this tab and the wider ones after it.
		share := avail / float32(len(widths)-i)
		if w > share {
			return max(fileTabCapWidth, share)
		}
		avail -= w
	}
	return widths[len(widths)-1]
}

// fileTab is the tab of rel: a click shows it; a double click, if allowed,
// a middle click or its close button closes it.
func (a *App) fileTab(c *ui.Context, f *fileSession, i int, rel string, maxWidth float32) {
	t := c.Theme()
	full := f.locations.ExternalFiles[rel]
	label := fileTabLabel(f, rel)
	shown := a.fileTabShown() == rel
	tab := ui.ButtonBase(c.Key("tab-"+rel)).Role(ui.RoleTab).AccessSelected(shown).Label(label).
		Height(30).MinWidth(fileTabMinWidth).MaxWidth(maxWidth).Shrink(0).Radius(controlRadius).Padding(0, 8, 0, 16).Gap(8).Justify(ui.Start)
	ink := t.TextMuted
	switch {
	case shown:
		tab.Background(t.Surface)
		ink = t.Text
		if f.revealed != rel {
			f.revealed = rel
			tab.ScrollIntoView()
		}
	case tab.Hovered():
		tab.Background(t.Text.Alpha(0.06))
	}
	if button, ok := tab.PressedButton(); ok && button == 2 {
		f.middle = rel
	} else if f.middle == rel {
		f.middle = ""
		if tab.Hovered() {
			a.closeFileTab(rel)
			return
		}
	}
	tab.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("关闭标签页")).Chosen() {
			a.closeFileTab(rel)
		}
		if m.Item(i18n.T("关闭其他标签页")).Disabled(len(f.order) < 2).Chosen() {
			a.closeOtherFileTabs(rel, func(int, int) bool { return true })
		}
		if m.Item(i18n.T("关闭右侧标签页")).Disabled(i == len(f.order)-1).Chosen() {
			a.closeOtherFileTabs(rel, func(at, keep int) bool { return at > keep })
		}
		m.Separator()
		if m.Item(i18n.T("复制文件路径")).Chosen() {
			c.WriteClipboard(full)
		}
		if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
			a.revealIn(f.locations, rel)
		}
	})
	closing := false
	tab.Children(func() {
		weight := 400
		if shown {
			weight = 600
		}
		ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		if a.prefs.Files.HideTabClose {
			return
		}
		x := ui.ButtonBase(c.Key("close")).Size(20, 20).Shrink(0).Radius(8).Center().Cursor(ui.CursorPointer).
			Label(i18n.T("关闭标签页 ") + label).Tooltip(i18n.T("关闭标签页"))
		if x.Hovered() {
			x.Background(t.Text.Alpha(0.1))
		}
		closing = x.Clicked()
		x.Children(func() { ui.Icon(c, iconX).FontSize(12).TextColor(ink) })
	})
	switch {
	case closing, !a.prefs.Files.NoDoubleClickClose && tab.DoubleClicked():
		a.closeFileTab(rel)
	case tab.Clicked():
		a.showFileTab(rel)
	}
}

// fileMenu holds the shown file's actions and the settings.
func (a *App) fileMenu(c *ui.Context, f *fileSession) {
	b := iconButton(c, "file-actions", iconEllipsis, i18n.T("更多"), i18n.T("更多"), false).Role(ui.RoleMenuButton)
	chrome.Menu(c, b, func(m *ui.Menu) {
		d := a.doc
		noDoc := d == nil || d.loadErr != nil
		noText := noDoc || d.isPDF() || d.isMDZ() || d.isDatabase()
		if acceptsAttachments(d) {
			m.Submenu(i18n.T("附件"), func(sub *ui.Menu) { a.attachments.attachmentCommands(sub, d) })
			m.Submenu(i18n.T("附件目录"), func(sub *ui.Menu) {
				if sub.Item(i18n.T("文档旁的 assets（默认）")).Radio(!d.space.BesideNote && !d.space.PerDocAssets && d.space.SharedAttachments == "").Chosen() {
					a.attachments.setAttachmentLocation(d.space, "", false)
				}
				a.attachments.attachmentLocationsMenu(sub, d.space)
			})
		}
		if !noDoc && !d.isPDF() && !d.isMDZ() && !d.isDatabase() {
			m.Submenu(i18n.T("更多格式"), d.ed.FormattingMenu).Disabled(d.ed.ReadOnly || d.source)
		}
		if !noDoc && !d.isMDZ() && !d.isDatabase() {
			if m.Item(i18n.T("锁定文档（只读）")).Checked(d.ed.ReadOnly).Disabled(d.ed.Locked || d.isPDF() && (d.dirty() || d.saving)).Chosen() {
				d.toggleLock(a.prefs, a.savePrefs)
			}
		}
		if m.Item(i18n.T("另存为")).Disabled(noText).Chosen() {
			a.chooseSaveAs()
		}
		if m.Item(i18n.T("Markdown 源码")).Checked(d != nil && d.source).Disabled(noText).Chosen() {
			a.toggleSource()
		}
		m.Submenu(i18n.T("页面宽度"), a.pageWidthMenu).Disabled(!canAdjustPageWidth(d))
		m.Submenu(i18n.T("页面缩放"), a.zoom.pageZoomMenu).Disabled(!a.zoom.canZoomPage(d))
		if m.Item(i18n.T("导出 MDZip (.mdz)")).Disabled(noDoc || d.isPDF() || d.isMDZ() || d.isDatabase() || d.isWhiteboard()).Chosen() {
			a.mdzFiles.exportMDZ()
		}
		if m.Item(i18n.T("清理不存在的文件")).Chosen() {
			a.cleanMissingFileTabs()
		}
		if m.Item(i18n.T("目录")).Checked(a.outlineOpen()).Disabled(noDoc || d.source).Chosen() {
			a.toggleOutline()
		}
		if m.Item(i18n.T("导出 PDF")).Disabled(noText).Chosen() {
			a.pdfExports.exportPDF()
		}
		a.exports.menu(c, m, d)
		m.Separator()
		if m.Item(i18n.T("复制文件路径")).Disabled(d == nil).Chosen() {
			c.WriteClipboard(d.fullPath())
		}
		if m.Item(i18n.T("在文件管理器中显示")).Disabled(d == nil).Chosen() {
			a.revealIn(f.locations, d.rel)
		}
		m.Separator()
		if m.Item(i18n.T("文件浏览设置")).Chosen() {
			a.openSettings(tabFiles)
		}
	})
}

// fileEmpty is the browser kept open after its last tab closed.
func (a *App) fileEmpty(c *ui.Context) {
	a.fileEmptyFor(c, func() {})
}

func (a *App) fileEmptyFor(c *ui.Context, activate func()) {
	area := ui.Column(c.Key("file-empty")).Grow(1).MinHeight(0).Center().Gap(20)
	for _, file := range area.DroppedFiles() {
		activate()
		a.openSystemFile(file)
	}
	area.Children(func() {
		ui.Image(c, brandLogo()).Size(44, 44)
		ui.Text(c, i18n.T("没有打开的文件")).FontSize(17).FontWeight(600).TextAlign(ui.Center)
		if chrome.PrimaryButton(c.Key("empty-open"), i18n.T("打开文件")).Margin(8, 0, 0, 0).Clicked() {
			activate()
			a.chooseExternalFiles()
		}
	})
}

// cleanMissingFileTabs drops only stale references and reports them.
func (a *App) cleanMissingFileTabs() {
	if a.files == nil {
		return
	}
	removed, skipped := a.dropMissingFileTabs(a.files)
	a.notify("已清理 %d 个失效引用，跳过 %d 个未保存文件", removed, skipped)
}

// dropMissingFileTabs closes the tabs of f whose files no longer exist.
// Dirty editors remain open so the user can recover their text with Save
// As. Closing the last tab this way keeps the empty browser rather than
// the window closing on its own.
func (a *App) dropMissingFileTabs(f *fileSession) (removed, skipped int) {
	for _, rel := range slices.Clone(f.order) {
		if !vault.Files(f.locations.ExternalFiles).Missing(rel) {
			continue
		}
		var d *document
		for _, open := range a.residentDocuments() {
			if open.space == f.locations && open.rel == rel {
				d = open
			}
		}
		if d != nil {
			d.pollAsyncSave()
			if d.saving || d.dirty() {
				skipped++
				continue
			}
			a.replaceReferences(d, nil)
		}
		delete(f.locations.ExternalFiles, rel)
		delete(f.readOnly, rel)
		f.order = slices.DeleteFunc(f.order, func(name string) bool { return name == rel })
		removed++
	}
	if removed == 0 || a.files != f {
		return removed, skipped
	}
	if a.doc == nil && len(f.order) > 0 {
		a.showFileTab(f.order[0])
	}
	a.syncWatches()
	return removed, skipped
}
