package app

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

const (
	// Both docking positions use the same document tree and measures:
	// sidebarWidth wide unless the user drags it between sidebarMin and
	// sidebarMax.
	sidebarWidth = 260
	sidebarMin   = 220
	sidebarMax   = 800
	// sidebarPadX is the docked sidebar's horizontal content inset on each side.
	sidebarPadX    = 20
	mainBarHeight  = 40
	iconButtonSize = 28
	// Docked panels open and close together.
	slide = ui.MotionSidebarDuration
	// peekDelay lets the pointer cross the floating panel's small outer gap.
	peekDelay = 160 * time.Millisecond
)

// Content returns the window's content: the view of the app.
func (a *App) Content() *ui.Content { return ui.View(a.View) }

// View builds the window from the state, every frame.
func (a *App) View(c *ui.Context) {
	defer a.fonts.boardFontsView(c)
	defer a.writing.view(c)
	defer a.exports.view(c)
	defer a.docSync.view(c)
	defer a.assetBrowser.view(c)
	defer a.tasks.view(c)
	defer a.chatArchive.view(c)
	defer a.transcription.view(c)
	defer a.workflows.view(c)
	defer a.merging.view(c)
	defer a.backups.view(c)
	defer a.publishing.view(c)
	defer a.knowledge.view(c)
	defer a.navigation.dialogs(c)
	a.backups.tick(c)
	a.tasks.tick(c)
	defer func() {
		if failure := recover(); failure != nil {
			panic(failure)
		}
		a.recovery.frameComplete(c)
	}()
	defer a.gitSync.gitApplyingView(c)
	defer a.importGuideView(c)
	c.Root().Font(a.fonts.interfaceFont()).FontWeight(a.fonts.interfaceRenderWeight())
	defer a.recovery.view(c)
	a.now, a.reduceMotion = c.Now(), c.Preferences().ReduceMotion
	a.sidebarMenuOpenPrev, a.sidebarMenuOpen = a.sidebarMenuOpen || c.PopoverMenuOpen(), false
	a.databases.applyPendingDatabasePeekMode()
	a.frame++
	a.rowFocus, a.rowFocusNow = a.rowFocusNow, rowFocus{}
	a.launchTick(c)
	// A rename ended by any other path (switching away, deleting, another
	// rename) still offers the pending duplicate's undo.
	if a.clipboard.pendingDupUndo != nil && a.renaming == "" {
		a.clipboard.flushPendingDupUndo("", "")
	}
	a.cloud.cloudTick(c)
	a.gitSync.gitTick(c)
	a.memTrim.tick(c)
	if a.versions.open && a.versions.for_ == a.doc {
		a.versions.view(c)
		return
	}
	if a.win != nil {
		a.remote.releasePixels(c.Now())
	}
	a.splitResizing, a.qa.resizing = false, false
	if a.files != nil {
		a.fileView(c)
		return
	}
	winW, _ := c.Size()
	a.resized = winW != a.winW
	a.winW = winW
	if winW > 0 {
		a.narrowTick(winW)
	}
	a.carried, a.carrying = a.carrying, nil
	if a.carrying == nil && a.carried == nil && a.picksSpace != "" {
		if sp := a.state.ActiveSpace(); sp == nil || a.picksSpace != sp.ID {
			a.clearPicks("")
		}
	}
	a.syncOpen()
	a.overClosed, a.overClose = a.overClose, place{}
	clear(a.tour.marks)
	a.shortcuts(c)
	// Finish swipe and spring state before deriving the chrome and paper,
	// so even the landing frame uses one consistent space and position.
	a.pagerTick(c)
	a.tourTheme()
	sp := a.state.ActiveSpace()
	base := a.appearanceTheme(c.Theme())
	a.docTheme = base
	th := space.ThemeOf(sp)
	if f := &a.spaceForm; f.open && (f.id == "" || sp != nil && f.id == sp.ID) {
		th = f.theme // the space being made or edited shows its look at once
	}
	a.look = lookOf(th, base.Dark)
	a.paperDark = a.look.Dark
	if !a.spaceForm.open && a.pager.moving() {
		// Paging, the window's tint is the two spaces either side mixed.
		pos := a.pagerShown(c.Now())
		last := float64(len(a.state.Spaces) - 1)
		pos = min(max(pos, 0), last)
		lo := int(pos)
		hi := min(lo+1, int(last))
		x := lookOf(space.ThemeOf(a.state.Spaces[lo]), base.Dark)
		y := lookOf(space.ThemeOf(a.state.Spaces[hi]), base.Dark)
		a.look = mixLooks(x, y, float32(pos-float64(lo)))
	}
	t := spaceTheme(base, a.look)
	t.Font = a.fonts.interfaceFont()
	c.SetTheme(t)
	a.syncTree()
	if !a.launch.pending {
		a.syncWatches()
	}
	post := a.asyncPost()
	visibleDocs := a.visibleDocuments()
	if a.databases.dbPeek.open {
		visibleDocs = append(visibleDocs, a.databases.dbPeek.doc)
	}
	for _, d := range visibleDocs {
		if d != nil && d.boardOverlay != nil {
			visibleDocs = append(visibleDocs, d.boardOverlay)
		}
	}
	for _, d := range a.residentDocuments() {
		d.maintainRendering(slices.Contains(visibleDocs, d))
		if a.win != nil {
			d.releaseShownImagePixels(c.Now())
		}
		a.withDocument(d, func() {
			if d.diskCheckPending && !d.sourceComposing && (d.ed == nil || !d.ed.Composing()) {
				a.checkDisk()
				if a.doc != d {
					return
				}
			}
			if a.autosaveEnabled() {
				d.autosaveWith(c, post)
			}
			a.documentSaved(d)
			a.followTitle()
			a.bookmarks.syncExcerpts(a.doc)
			a.syncCodeFolds(a.doc)
		})
	}
	for _, n := range a.notices {
		c.Toast(n)
	}
	a.notices = a.notices[:0]
	for _, u := range a.undos {
		c.AddToast(u)
	}
	a.undos = a.undos[:0]
	a.updates.updateTick(c)
	a.updates.updateToastTick()

	var docked float32
	reserved := float32(0)
	if a.qa.open && !a.qa.oneBotHorizontal() {
		reserved = a.qa.oneBotWidth(a.sidebarW())
	}
	if a.split != nil {
		reserved += 400
	}
	window := ui.Column(c).Fill().MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	if a.workspaceToolbarOnTop() {
		window.Reverse()
	}
	window.Children(func() {
		frame := ui.Row(c.Key("window-frame")).Fill().MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
		if !a.prefs.SidebarLeft {
			frame.Reverse()
		}
		// The chrome is an opaque solid surface; declaring it on Root and frame
		// keeps MyGo's opaque-background stack intact so DirectWrite uses ClearType
		// subpixel rendering across the sidebar, note list, toolbar, and overlays.
		bg := a.look.opaqueTop()
		c.Root().Background(bg)
		frame.Background(bg)
		// Only outside documents are imported at the drop target (filedrop.go).
		a.fileDrop.kind = fileDropNone
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
			if frame.FileDragOver() {
				a.setFileDropOver(fileDropWindow, sp.Name)
			}
			if files := frame.DroppedFiles(); len(files) > 0 {
				a.importDroppedFiles(sp, "", files)
			}
		}
		defer a.fileDropOverlay(c)
		// The floating sidebar (peeked or pinned) shows the note list beside it, as docked.
		a.navigation.layout(winW, a.sidebarW(), reserved, a.folded() && !a.sidebarPinned() && !a.peek, a.sidebarHorizontal())
		frame.Children(func() {
			if a.focus {
				a.focusView(c)
				return
			}
			// The docked sidebar slides as it folds: its column narrows while
			// what is in it keeps its width, cut by the column.
			dock := ui.Column(c.Key("dock")).Shrink(0).Clip().Background(sidebarSurface(t))
			target := a.sidebarW()
			switch {
			case a.sidebarHorizontal():
				// Across the window, the sidebar is a bar over the page
				// (sidebarbar.go); the column holds only the library.
				target = 0
			case a.folded():
				target = navigationRailWidth
			}
			inner := a.sidebarW()
			if a.trashView.open {
				// Recently deleted takes over the sidebar, shown even when the
				// sidebar is folded away.
				inner = a.trashView.width()
				target = inner
			}
			// Dragged, or the window resized, the edge follows at once; across
			// the window the sidebar is the bar, never a column folding away.
			if a.layoutResizing() || a.sidebarHorizontal() && !a.trashView.open {
				docked = dock.Jump("width", target)
			} else {
				docked = dock.AnimateTo("width", target, ui.MotionSidebar)
			}
			var sideGrip ui.Element
			dock.Width(docked).Hidden(docked < 0.5).Children(func() {
				if a.folded() && !a.trashView.open && !a.sidebarHorizontal() {
					a.navigation.rail(c)
					return
				}
				if docked < 0.5 {
					return
				}
				if a.trashView.open {
					a.trashView.view(c, inner)
					return
				}
				side := ui.Column(c.Key("side")).Width(a.sidebarW()).Grow(1)
				// Back from recently deleted, the spaces fade in again.
				pose := ui.Pose{}
				if a.trashView.frames == 0 {
					pose.Fade = 1
				}
				side.AnimatePose(pose, ui.MotionEnter)
				if a.trashView.frames++; a.trashView.frames == 1 {
					c.AnimationFrame()
				}
				side.Children(func() { a.sidebar(c, false, a.sidebarW()) })
				sideGrip = a.sidebarResizer(c, docked)
			})
			if docked >= 0.5 {
				drawPaneDivider(dock, paneGripInk(t, sideGrip, false, false), a.prefs.SidebarLeft)
			}
			if a.navigation.three && !a.folded() && !a.trashView.open && !a.settingsOpen && !a.sidebarHorizontal() {
				noteCol := ui.Column(c.Key("note-list-column")).Width(a.navigation.width).Shrink(0).MinHeight(0).
					Background(noteListSurface(t))
				noteCol.Children(func() {
					a.navigation.view(c)
					drawPaneDivider(noteCol, paneGripInk(t, a.navigation.resizer(c), false, false), a.prefs.SidebarLeft)
				})
				a.splitResizing = a.splitResizing || a.navigation.dragging
				docked += a.navigation.width
			}
			a.main(c, docked)
		})
		a.sidebarUtilityBar(c)
	})
	if a.folded() && docked <= navigationRailWidth+0.5 && !a.trashView.open && !a.focus && !a.sidebarHorizontal() {
		a.peekSidebar(c, reserved)
	} else {
		a.peek = false
		a.peekLeave = time.Time{}
		if a.sidebarHorizontal() && (a.floatingSidebarVisible() || a.barMenu == "sidebar") {
			ui.Overlay(c.Key("floating-sidebar-overlay"), func() {
				w, h := c.Size()
				a.horizontalFloatingSidebar(c, w, h)
			})
		}
	}
	if side := a.pendingSidebarPosition; side != nil {
		a.pendingSidebarPosition = nil
		a.setSidebarPosition(*side)
		a.revealSidebar()
		c.AnimationFrame()
	}
	a.dragOverlayView(c)
	a.previewView(c)
	a.paletteView(c)
	a.newModalView(c)
	a.updates.updateToast(c)
	a.settingsView(c)
	a.chatgpt.chatGPTWelcomeView(c)
	a.replaceView(c)
	a.unsavedPromptView(c)
	a.tagRenameView(c)
	a.versions.view(c)
	a.pdfExports.pdfExportView(c)
	if !a.inWindow(a.pdfPages.doc) {
		a.pdfPages.pdfPagesView(c)
	}
	a.databases.databasePeekModal(c)
	a.tourView(c)
	a.mainWindowButtons(c)
	if a.captureSplits() {
		a.saveState()
	}
}

// sidebarW is the docked sidebar's width as the user left it, within
// bounds; the window's own width caps it so the page keeps room.
func (a *App) sidebarW() float32 {
	w := a.prefs.SidebarWidth
	if w == 0 {
		w = sidebarWidth
	}
	hi := float32(sidebarMax)
	if a.winW > 0 {
		hi = min(hi, max(sidebarMin, a.winW-400))
	}
	return min(max(w, sidebarMin), hi)
}

// sidebarResizer is the sidebar's inner edge, docked or pinned floating:
// dragging it sets the width, a double click goes back to the standard one
// or, from it, to the widest, and the arrow keys move it by 10. Floating,
// its outer edge stays as docked it stays at the window's.
func (a *App) sidebarResizer(c *ui.Context, docked float32) ui.Element {
	floating := a.floatingSidebarActive()
	if a.folded() && !floating || a.trashView.open || docked < sidebarMin-1 {
		a.sidebarResizing = false
		return ui.Element{}
	}
	onLeft := a.sidebarOnLeft()
	label := i18n.T("调整侧边栏宽度")
	hint := i18n.T("拖动调整宽度；双击恢复默认，默认宽度时双击展开到最宽")
	h := ui.Box(c.Key("sidebar-resizer")).Absolute().Top(0).Bottom(0).Width(8).Cursor(ui.CursorResizeEW).
		Focusable().Role(ui.RoleSplitter).Label(label).Description(hint)
	if onLeft {
		h.Right(0)
	} else {
		h.Left(0)
	}
	a.resizerTip(c, h, hint)
	set := func(w float32) {
		old := a.sidebarW()
		a.prefs.SidebarWidth = w
		a.prefs.SidebarWidth = a.sidebarW()
		if a.prefs.SidebarWidth == sidebarWidth {
			a.prefs.SidebarWidth = 0
		}
		if a.floatingSidebarVisible() && !onLeft {
			f := a.floatEdit()
			f.X -= a.sidebarW() - old
			if a.floatWin[0] > 0 && a.floatWin[1] > 0 {
				*f = a.placeFloating(*f, a.floatWin[0], a.floatWin[1])
			}
		}
	}
	dx, held := h.DividerDrag(false)
	if held {
		if !a.sidebarResizing {
			a.sidebarResizing, a.sidebarDrag = true, a.sidebarW()
		}
		// The sidebar on the right widens as its left edge goes left.
		if !onLeft {
			dx = -dx
		}
		a.sidebarDrag += dx
		set(a.sidebarDrag)
	} else if a.sidebarResizing {
		a.sidebarResizing = false
		a.savePrefs()
	}
	step := float32(10)
	if !onLeft {
		step = -step
	}
	switch {
	case h.DoubleClicked():
		// Away from the standard width it goes back there; at it, out to
		// the widest the window allows.
		if a.sidebarW() != sidebarWidth {
			set(sidebarWidth)
		} else {
			set(sidebarMax)
		}
		a.savePrefs()
	case h.Shortcut(0, ui.KeyLeft):
		set(a.sidebarW() - step)
		a.savePrefs()
	case h.Shortcut(0, ui.KeyRight):
		set(a.sidebarW() + step)
		a.savePrefs()
	}
	return h
}

// resizerTip shows the resizer's hint beside the line, toward the document,
// at the pointer's height. The line spans the window, so Element.Tooltip
// would find no room above or below it and pin the tip to the window's top,
// over the toolbar's controls next to the line.
func (a *App) resizerTip(c *ui.Context, h ui.Element, hint string) {
	a.resizerTipAt(c, h, hint, false, a.sidebarOnLeft())
}

// resizerTipAt places a resizer hint on the content side of the line. The
// caller supplies the edge that owns the line instead of borrowing the
// sidebar's position, because OneBot can be docked independently.
func (a *App) resizerTipAt(c *ui.Context, h ui.Element, hint string, horizontal, towardEnd bool) {
	t := c.Theme()
	r := h.Bounds()
	if horizontal {
		tip := func(tip ui.Element) {
			fill, text := t.Inverse, t.InverseText
			if fill == ui.Transparent {
				fill = t.Text
			}
			if text == ui.Transparent {
				text = t.Background
			}
			tip.MaxWidth(320).Padding(8, 12).Radius(controlRadius).
				Background(fill).TextColor(text).FontSize(t.FontSize - 1)
			tip.Children(func() { ui.Text(c, hint) })
			if towardEnd {
				tip.AttachTo(h, ui.AnchorBottom, ui.AnchorTop).Margin(8, 0, 0, 0)
			} else {
				tip.AttachTo(h, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 8, 0)
			}
		}
		ui.TooltipBase(c, h, tip)
		return
	}
	_, y, inside := c.Root().PointerPosition()
	if !inside || r.H <= 0 {
		y = r.Y + r.H/2
	}
	// Keep the tip off the toolbar band and the window's bottom edge.
	y = min(max(y, r.Y+64), r.Y+r.H-48)
	ui.TooltipBase(c, h, func(tip ui.Element) {
		fill, text := t.Inverse, t.InverseText
		if fill == ui.Transparent {
			fill = t.Text
		}
		if text == ui.Transparent {
			text = t.Background
		}
		tip.MaxWidth(320).Padding(8, 12).Radius(controlRadius).
			Background(fill).TextColor(text).FontSize(t.FontSize - 1)
		tip.Children(func() { ui.Text(c, hint) })
		if towardEnd {
			tip.AttachTo(h, ui.AnchorRight, ui.AnchorLeft).MarginStart(8)
		} else {
			tip.AttachTo(h, ui.AnchorLeft, ui.AnchorRight).MarginEnd(8)
		}
		tip.OffsetLayer(0, y-(r.Y+r.H/2))
	})
}

// spaceKeys are the digits that, with ⌘, go to the first nine spaces.
var spaceKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

// oneBotEditShortcuts handles OneBot's edit-mode keys and reports whether
// one was used.
func (a *App) oneBotEditShortcuts(c *ui.Context) bool {
	if !a.qa.open || !a.qa.editMode {
		return false
	}
	if task := a.qa.editTask; task != nil && (task.Running || task.Applying) && c.Shortcut(0, ui.KeyEscape) {
		a.qa.stopOneBotEdit()
		return true
	}
	if c.Shortcut(ui.Cmd, ui.KeyEnter) {
		a.qa.askQA()
		return true
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter) {
		if task := a.qa.editTask; task != nil {
			if err := a.qa.applyOneBotCandidate(task, task.Selected, -1); err != nil {
				task.Error = err.Error()
			}
		}
		return true
	}
	return false
}

// shortcuts handles the window's keys.
func (a *App) shortcuts(c *ui.Context) {
	if a.oneBotEditShortcuts(c) {
		return
	}
	if len(a.picks) > 0 && !a.modalOrOverlayBlocksEsc() && c.Shortcut(0, ui.KeyEscape) {
		a.clearPicks("")
		return
	}

	if a.settingsOpen || a.recording != "" || a.tour.open {
		return // the settings take the next key, the tour its own
	}
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyO):
		a.chooseExternalFiles()
	case c.Shortcut(ui.Cmd, ui.KeyW):
		a.closeShownDoc()
	case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS):
		a.chooseSaveAs()
	case a.pressed(c, "palette"):
		a.openPalette()
	case a.pressed(c, "split-add"):
		a.addSplitPane()
	case a.pressed(c, "split-close"):
		if a.split != nil {
			a.closePane(a.split.active)
		}
	case a.pressed(c, "split-next"):
		a.cyclePane()
	case a.pressed(c, "new-doc"):
		a.newDoc(a.creationDir())
	case a.pressed(c, "new-board"):
		a.newWhiteboard(a.creationDir())
	case a.pressed(c, "new-sticky"):
		a.stickies.add()
	case a.pressed(c, "sticky-shelf"):
		a.stickies.show()
	case a.pressed(c, "new-database"):
		a.databases.newDatabase(a.creationDir())
	case a.pressed(c, "new-folder"):
		a.newFolder(a.creationDir())
	case a.pressed(c, "daily"):
		a.openDaily()
	case a.pressed(c, "replace-all"):
		a.openReplaceAll()
	case a.pressed(c, "sidebar"):
		a.toggleSidebar()
	case a.pressed(c, "focus"):
		a.toggleFocus()
	case a.pressed(c, "source"):
		a.toggleSource()
	case a.pressed(c, "back"):
		a.goHistory(-1)
	case a.pressed(c, "forward"):
		a.goHistory(1)
	case a.pressed(c, "prev-space"), c.Shortcut(0, ui.KeyBack):
		a.stepSpace(-1)
	case a.pressed(c, "next-space"), c.Shortcut(0, ui.KeyForward):
		a.stepSpace(1)
	case a.pressed(c, "reload"):
		a.reload()
	case a.pressed(c, "save"):
		if a.doc.isPDF() && a.doc.pdf.HasMarks() {
			a.pdfPages.saveMarks(a.doc)
		} else {
			a.flush()
		}
	case a.pressed(c, "settings"):
		a.openSettings(tabGeneral)
	case a.pressed(c, "trash"):
		a.trashView.toggle()
	case a.pressed(c, "reveal-file"):
		if d := a.doc; d != nil {
			a.revealIn(d.space, d.rel)
		}
	case a.pressed(c, "file-mode"):
		a.returnToFileMode()
	case a.pressed(c, "mindmap"):
		a.toggleActiveDocumentMap()
	case a.pressed(c, "history"):
		a.versions.show()
	default:
		a.readingShortcuts(c)
	}
	for i, k := range spaceKeys {
		if c.Shortcut(ui.Cmd, k) || c.Shortcut(ui.Ctrl, k) {
			a.switchSpaceAt(i)
		}
	}
}

// The same reading and pane shortcuts apply to spaces and loose files.
func (a *App) readingShortcuts(c *ui.Context) {
	switch {
	case a.pressed(c, "outline"):
		a.toggleOutline()
	case a.pressed(c, "full-width"):
		a.toggleFullWidth()
	case !a.zoom.overlayBlocksZoom() && a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-in"):
		a.zoom.stepPageZoom(1)
	case !a.zoom.overlayBlocksZoom() && a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-out"):
		a.zoom.stepPageZoom(-1)
	case !a.zoom.overlayBlocksZoom() && a.zoom.canZoomPage(a.doc) && a.pressed(c, "zoom-reset"):
		a.zoom.resetPageZoom()
	case a.pressed(c, "bookmark"):
		a.bookmarks.toggleBookmarkAtCaret()
	case a.pressed(c, "bookmarks"):
		a.bookmarks.openBookmarks()
	case a.pressed(c, "prev-bookmark"):
		a.bookmarks.stepBookmark(-1)
	case a.pressed(c, "next-bookmark"):
		a.bookmarks.stepBookmark(1)
	case a.pressed(c, "ask"):
		a.qa.toggleQA()
	case a.pressed(c, "export-pdf"):
		a.pdfExports.exportPDF()
	}
	for i, k := range spaceKeys[:splitLimit] {
		if c.Shortcut(ui.Ctrl|ui.Shift, k) {
			a.focusPane(i, true)
		}
	}
}

// The selected folder belongs to the space, even when the list is hidden.
// Only All folders has no target of its own.
func (a *App) creationDir() string {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || sp.NoteListFolder == "." {
		return ""
	}
	if sp.NoteListFolder != "" {
		return sp.NoteListFolder
	}
	return a.currentDir()
}

// currentDir is the open document's folder, used for relative links and imports.
func (a *App) currentDir() string {
	if a.doc == nil || a.doc.space != a.state.ActiveSpace() {
		return ""
	}
	if dir := path.Dir(a.doc.rel); dir != "." {
		return dir
	}
	return ""
}

// peekSidebar measures pointer distance from the selected docking edge.
func (a *App) peekSidebar(c *ui.Context, reserved float32) {
	x, _, inside := c.Root().PointerPosition()
	w, _ := c.Size()
	if !a.prefs.SidebarLeft {
		x = w - x
	}
	panelW := a.sidebarW()
	if a.navigation.three {
		panelW += a.navigation.width
	}
	// Test the final panel area, so moving into it during the slide does
	// not close it before the animated panel reaches the pointer.
	over := inside && (x < 8 || a.peek && x < panelW+12)
	wasPeek := a.peek
	switch {
	case a.sidebarPinned():
		a.peek = true
		a.peekLeave = time.Time{}
	case a.palette.open || a.settingsOpen:
		a.peek = false
		a.peekLeave = time.Time{}
	case over || a.peek && c.PopoverMenuOpen() || a.sidebarMenuOpen || a.sidebarMenuOpenPrev || a.renaming != "" || a.sidebarResizing || a.navigation.dragging || a.carrying != nil || a.listDragging || a.spaceForm.open || a.doc != nil && a.doc.ed.EditingGoal():
		a.peek = true
		a.peekLeave = time.Time{}
	case a.peek:
		if a.peekLeave.IsZero() {
			a.peekLeave = c.Now().Add(peekDelay)
		}
		if wait := a.peekLeave.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			a.peek = false
			a.peekLeave = time.Time{}
		}
	}
	if !wasPeek && a.peek && !a.sidebarPinned() {
		a.navigation.layout(w, a.sidebarW(), reserved, false, false)
	}
	ui.Overlay(c.Key("floating-sidebar-overlay"), func() {
		_, h := c.Size()
		if a.sidebarPinned() {
			a.floatingSidebar(c, w, h)
			return
		}
		a.peekFloatingSidebar(c, w, h)
	})
}

// main is the toolbar over the card holding the open document.
func (a *App) main(c *ui.Context, docked float32) {
	topBar := a.sidebarBarVisible(false)
	bottomBar := a.sidebarBarVisible(true)
	var alignTitle func(ui.Element)
	if a.sidebarHorizontal() && !topBar && !bottomBar {
		a.closeBarMenu("")
	}
	drafting := a.spaceForm.open && a.spaceForm.id == ""
	split := a.split != nil && !drafting

	shell := ui.Column(c.Key("main-shell")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	shell.Children(func() {
		if topBar {
			if split {
				bar := a.titleBar(c)
				height := float32(8)
				if bar.Right > 0 || bar.Left > 0 {
					height = max(height, bar.Height)
				}
				ui.Box(c.Key("split-top-band")).Height(height).Shrink(0).DragWindow()
			} else {
				ui.Column(c.Key("top-toolbar-wrap")).Shrink(0).DragWindow().Children(func() {
					alignTitle = a.toolbar(c, docked)
				})
			}
			a.sidebarBar(c, false)
		}

		drawDocument := func(panel, opacity float32) {
			position := oneBotClosed
			if a.qa.shown > 0.5 && !drafting {
				position = a.qa.oneBotPosition()
			}
			page, _ := workspaceBorders(c.Theme(), position, topBar, opacity)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if split {
					a.splitView(c, page)
					return
				}
				if !topBar {
					alignTitle = a.toolbar(c, docked)
				}
				card := ui.Themed(c.Key("card"), documentTheme(a.paperDark)).Grow(1).MinHeight(0).Radius(workspaceCardRadius).Clip()
				card.DrawOver(page.paint)
				alignTitle(card)
				w, _ := c.Size()
				a.splitDropTarget(c, card)
				a.tourMark("bookmarks", card)
				card.Children(func() { a.documentContent(c, a.doc, w-docked-panel, page) })
			})
		}

		if a.qa.oneBotHorizontal() {
			main := ui.Column(c.Key("main")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
			main.Children(func() {
				opacity := a.qa.layoutOneBot(c, main, docked, !drafting)
				if a.qa.oneBotPosition() == oneBotTop {
					if !drafting {
						a.qa.qaPanel(c, docked, opacity)
					}
					drawDocument(0, opacity)
				} else {
					drawDocument(0, opacity)
					if !drafting {
						a.qa.qaPanel(c, docked, opacity)
					}
				}
			})
		} else {
			main := ui.Row(c.Key("main")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
			if a.qa.oneBotPosition() == oneBotLeft {
				main.Reverse()
			}
			main.Children(func() {
				opacity := a.qa.layoutOneBot(c, main, docked, !drafting)
				drawDocument(a.qa.shown, opacity)
				if !drafting {
					a.qa.qaPanel(c, docked, opacity)
				}
			})
		}
		if bottomBar {
			a.sidebarBar(c, true)
		}
	})
}

func (a *App) documentContent(c *ui.Context, d *document, cardWidth float32, border workspaceBorder) {

	if a.spaceForm.open && a.spaceForm.id == "" {
		a.draftState(c)
		return
	}
	if d == nil {
		a.emptyState(c)
		return
	}
	if d.boardLoading {
		loading := i18n.T("正在加载白板")
		if d.converted {
			loading = i18n.T("正在读取文件")
		}
		ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
			ui.Spinner(c.Key("doc-loading")).Size(20, 20).TextColor(c.Theme().Accent).Label(loading)
			ui.Text(c, loading).FontSize(14).TextColor(c.Theme().TextMuted)
		})
		return
	}
	if d.loadErr != nil {
		t := c.Theme()
		ui.Column(c).Grow(1).Center().Padding(24).Gap(16).Children(func() {
			ui.Box(c).Size(24, 24).Center().Children(func() {
				ui.Icon(c, iconAlert).FontSize(20).TextColor(t.Danger)
			})
			ui.Text(c, i18n.T("文档无法打开")).FontSize(18).FontWeight(600)
			ui.Text(c, d.loadErr.Error()).FontSize(13).TextColor(t.Danger).MaxWidth(460).TextAlign(ui.Center)
			ui.Row(c).Gap(12).Wrap().Justify(ui.Center).Children(func() {
				if chrome.PrimaryButton(c.Key("load-err-reload"), i18n.T("重新载入")).Clicked() {
					a.activateDocument(d)
					a.reload()
				}
				if chrome.Button(c.Key("load-err-reveal"), i18n.T("在文件管理器中显示文档")).Clicked() {
					a.revealIn(d.space, d.rel)
				}
				if chrome.Button(c.Key("load-err-close"), i18n.T("关闭文档")).Clicked() {
					a.activateDocument(d)
					a.closeShownDoc()
				}
			})
		})
		return
	}
	if d.boardOverlay != nil {
		child := d.boardOverlay
		o := a.boardOptions(c, child)
		o.Done = func() { a.closeBoardOverlay(d) }
		editor.BoardView(c, child.board, o)
		return
	}
	if d.isPDF() {
		editor.PDFView(c.Key(d.viewKey()), d.pdf, a.pdfOptionsFor(c, d))
		return
	}
	if d.board != nil {
		a.whiteboardView(c, d)
		return
	}
	applyModeFade := func(el ui.Element) {
		if d.modeSwitchPending {
			d.modeSwitchPending = false
			if !a.reduceMotion {
				d.modeAt = c.Now()
			}
		}
		if !d.modeAt.IsZero() && !a.reduceMotion {
			const dur = ui.MotionFeedbackDuration
			if elapsed := c.Now().Sub(d.modeAt); elapsed >= 0 && elapsed < dur {
				p := float32(elapsed) / float32(dur)
				k := ui.MotionFeedback.Ease(p)
				el.Opacity(0.84 + 0.16*k)
				c.After(0)
			} else {
				d.modeAt = time.Time{}
			}
		}
	}
	// One column always, so that the bar coming and going keeps the
	// editor's place in the tree, and with it its scroll and focus.
	page := ui.Column(c.Key("page")).Grow(1).MinHeight(0)
	applyModeFade(page)
	if d == a.doc && a.navDir != 0 && !a.reduceMotion {
		if a.navAt.IsZero() {
			a.navAt = c.Now()
		}
		elapsed := c.Now().Sub(a.navAt)
		const dur = ui.MotionFeedbackDuration
		if elapsed >= 0 && elapsed < dur {
			p := float32(elapsed) / float32(dur)
			k := ui.MotionFeedback.Ease(p)
			page.Opacity(0.86+0.14*k).Translate(float32(a.navDir)*6*(1-k), 0)
			c.After(0)
		} else {
			a.navDir = 0
			a.navAt = time.Time{}
		}
	}
	page.Children(func() {
		if d.conflict || d.missing {
			border.top = ui.Color{}
		}
		a.conflictBarFor(c, d)
		if d.isMDZ() {
			a.mdzFiles.mdzView(c, d, cardWidth, false)
		} else if d.isDatabase() {
			a.databases.databaseWorkspace(c, d, cardWidth, border)
		} else {
			a.documentMapWorkspace(c, d, cardWidth, border)
		}
	})
}

// toolbar builds the window controls and returns the title layout to bind
// once the document card exists, even when a top sidebar separates them.
func (a *App) toolbar(c *ui.Context, docked float32) func(ui.Element) {
	bar := a.workspaceTitleBar(c)
	// The sidebar reserves the left controls; Windows and Linux can keep
	// their window buttons on the right, over this toolbar instead.
	left, right := bar.Left, bar.Right
	qaReserve := float32(0)
	if !a.qa.oneBotHorizontal() && !a.sidebarBarVisible(false) {
		qaReserve = a.qa.shown
	}
	if a.prefs.SidebarLeft {
		left = max(0, left-docked)
	} else {
		right = max(0, right-docked)
	}
	if a.qa.oneBotPosition() == oneBotLeft {
		left = max(0, left-qaReserve)
	} else if a.prefs.SidebarLeft {
		// Continuously trade caption-button reserve against the sliding OneBot
		// width so toolbar icons stop cleanly at the caption buttons instead of
		// overshooting right and snapping back when OneBot finishes closing.
		right = max(min(8, qaReserve), right-qaReserve)
	} else {
		right = max(0, right-qaReserve)
	}
	besideQA := qaReserve > 0.5
	// Separate adjacent hover and active fills without moving the title anchor.
	toolbar := ui.Row(c.Key("toolbar")).Height(max(bar.Height, mainBarHeight)).Padding(0, right+8, 0, left+8).Gap(chrome.ChoiceGap).AlignItems(ui.Center).DragWindow()
	if besideQA {
		// A narrow document's controls must not paint or receive clicks over
		// the question panel while it takes room beside the document.
		toolbar.Clip()
	}
	leading := func() {
		if (!a.prefs.SidebarLeft || a.sidebarHorizontal() || a.folded()) && !a.workspaceToolbarOnTop() && !a.brandInLeftOneBot() && !(a.folded() && toolbar.LayoutBounds().W < 680) {
			ui.Row(c.Key("brand")).PaddingX(8).Shrink(0).Children(func() {
				// With a narrow docked editor and left-side window controls,
				// keep the logo but leave room for document and window actions.
				if w := toolbar.LayoutBounds().W; w > 0 && w < 560 && !a.folded() && len(a.prefs.ToolbarItems) > 0 && hasWordCount(a.doc) {
					actions := 5 // split, writing, OneBot, more and close
					if a.filesAway != nil {
						actions++
					}
					name, _ := c.MeasureText(0, ui.Span{Text: "FreeFolio", Size: 13, Weight: 600})
					if w-left-right < 2*8+2*8+20+8+name+float32(actions)*(iconButtonSize+chrome.ChoiceGap) {
						ui.Image(c, brandLogo()).Size(20, 20).Shrink(0).Label("FreeFolio")
						return
					}
				}
				brand(c, "", true)
			})
		}
		// Folded away, the bar across the window comes back from here.
		if a.sidebarHorizontal() && a.folded() {
			label := i18n.T("展开侧边栏")
			if iconButton(c, "expand-sidebar", a.sidebarIcon(true), label, a.withKey(label, "sidebar"), false).Shrink(0).Clicked() {
				a.toggleSidebar()
			}
			a.sidebarPositionButton(c)
		}
		// The history's arrows live beside the sidebar's search field; with
		// the sidebar folded away they come back here to stay reachable.
		// A pane too narrow for them (beside OneBot in a small window) drops
		// them first: back/forward keep their shortcuts, while the OneBot and
		// more buttons have no other place.
		if a.folded() && toolbar.LayoutBounds().W >= 440 {
			a.historyButtons(c)
		}
	}
	showCorner := a.doc != nil && a.doc.loadErr == nil && !a.trashView.open && toolbar.LayoutBounds().W >= 560
	var showSource bool
	documentTools := func() {
		if a.doc != nil && a.doc.loadErr == nil {
			a.addSplitButton(c, a.addSplitPane)
		}
		if showCorner {
			showSource = a.documentTools(c, a.doc, toolbar.LayoutBounds().W)
		} else if !a.trashView.open {
			a.writing.compact(c, a.doc)
		}
	}
	actions := func() {
		// Keep the toggle under the pointer when rich-text actions disappear
		// or move to the other side of the title.
		if showSource {
			a.sourceMode.toggleButton(c, a.doc)
		}
		if showCorner {
			if toolbar.LayoutBounds().W >= 900 || a.navigation.three && toolbar.LayoutBounds().W >= 720 {
				a.docSync.button(c, a.doc)
			}
			ui.Box(c).Width(8).Shrink(0)
		}
		ask := iconButton(c, "ask", iconAsk, i18n.T("OneBot"), a.withKey(i18n.T("向当前空间提问"), "ask"), a.state.ActiveSpace() == nil).Shrink(0)
		if a.qa.open {
			ask.Background(navigationFill(c.Theme()))
		}
		if ask.Clicked() {
			a.qa.toggleQA()
		}
		a.moreMenu(c)
		// Where the file browser has "返回空间", the space offers the way back
		// to the tabs it left, while it keeps them.
		if a.filesAway != nil {
			tip := a.withKey(i18n.T("返回文件浏览"), "file-mode")
			var back ui.Element
			if toolbar.LayoutBounds().W >= 560 {
				back = shellAction(c, "return-files", iconBack, i18n.T("返回文件浏览")).Tooltip(tip)
			} else {
				back = iconButton(c, "return-files", iconBack, i18n.T("返回文件浏览"), tip, false)
			}
			if back.Shrink(0).Clicked() {
				a.returnToFileMode()
			}
		}
		// Closing the document, at the page's top-right corner, shows the
		// space's home page; a split closes its panes from their own bars.
		if a.doc != nil {
			close := iconButton(c, "close-doc", iconX, i18n.T("关闭文档"), i18n.T("关闭文档")+" ("+combo(ui.Cmd, ui.KeyW).Label()+")", false).Shrink(0)
			if close.Clicked() {
				a.closeShownDoc()
			}
		}
	}
	var middle, title, tools ui.Element
	toolbar.Children(func() {
		leading()
		middle = ui.Row(c.Key("toolbar-middle")).MinWidth(0).Grow(1).AlignSelf(ui.Stretch).AlignItems(ui.Center)
		middle.Children(func() {
			title = titleSlot(c)
			tools = ui.Row(c.Key("document-tools")).Gap(chrome.ChoiceGap).Shrink(0).AlignItems(ui.Center).Children(documentTools)
		})
		actions()
	})
	return func(page ui.Element) {
		// If the window controls crowd the center, use the free space on
		// the left for the document tools. Keep their order and shortcuts.
		m, p := middle.LayoutBounds(), page.LayoutBounds()
		center := p.X + p.W/2
		before, after := center-m.X, m.X+m.W-center
		const titleHalfWidth = 56 // Room for a short file name and its padding.
		// When neither side fits the whole title, use the larger side.
		if w := tools.LayoutBounds().W; after-w < titleHalfWidth && before > after {
			middle.Reverse()
		}
		centeredTitle(c, title, page, func() { a.address(c) })
	}
}

func titleSlot(c *ui.Context) ui.Element {
	return ui.Row(c.Key("title-slot")).Grow(1).Basis(0).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).Clip()
}

// Center the caption on the actual editor, including when the top toolbar
// also spans OneBot. The slot stays in flow so buttons always keep their space.
func centeredTitle(c *ui.Context, slot, editor ui.Element, content func()) {
	s, page := slot.LayoutBounds(), editor.LayoutBounds()
	center := page.X + page.W/2
	clearance := min(center-s.X, s.X+s.W-center)
	slot.Children(func() {
		row := ui.Row(c.Key("centered-title")).Grow(1).MinWidth(0).Center().Clip()
		if clearance >= 24 {
			row.Margin(0, max(0, s.X+s.W-center-clearance), 0, max(0, center-clearance-s.X))
		}
		row.Children(content)
	})
	// LayoutBounds reflects the previous frame. Refresh when either the
	// editor or the space between the buttons moves.
	for _, element := range []ui.Element{slot, editor} {
		before := element.LayoutBounds()
		element.Draw(func(_ *ui.Painter, _ ui.Rect) {
			now := element.LayoutBounds()
			if now.X != before.X || now.W != before.W {
				// Paint runs after the frame callback has returned. Wake the
				// view even when swapping the tools was the last layout change.
				c.After(0)
			}
		})
	}
}

// historyButtons are the back, forward and reload buttons.
func (a *App) historyButtons(c *ui.Context) {
	if iconButton(c, "back", iconBack, i18n.T("后退"), a.withKey(i18n.T("后退"), "back"), !a.canGo(-1)).Clicked() {
		a.goHistory(-1)
	}
	if iconButton(c, "forward", iconForward, i18n.T("前进"), a.withKey(i18n.T("前进"), "forward"), !a.canGo(1)).Clicked() {
		a.goHistory(1)
	}
	if iconButton(c, "reload", iconReload, i18n.T("重新载入"), a.withKey(i18n.T("从磁盘重新载入"), "reload"), a.doc == nil).Clicked() {
		a.reload()
	}
}

// address shows where the document is, centered in the toolbar: its name
// over the space and its folders. It only shows; the toolbar around it
// drags the window, and the sidebar's field opens the command bar.
func (a *App) address(c *ui.Context) {
	t := c.Theme()
	f := ui.Row(c.Key("address")).Grow(1).MinWidth(0).Height(mainBarHeight).PaddingX(12).Gap(8).
		AlignItems(ui.Center).Justify(ui.Center).Label(i18n.T("文档路径"))
	// Suppress unreadable fragments when even the full gap is too narrow.
	if w := f.LayoutBounds().W; w > 0 && w < 96 {
		f.PaddingX(4)
		if w < 48 {
			return
		}
	}
	f.Children(func() {
		if a.spaceForm.open && a.spaceForm.id == "" {
			ui.Text(c, i18n.T("新空间")).TextColor(t.TextMuted).NoWrap()
			return
		}
		if a.doc == nil {
			if sp := a.state.ActiveSpace(); sp != nil {
				ui.Text(c, sp.Name).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
			}
			return
		}
		status, color, pill, statusTip := "", t.TextMuted, ui.Transparent, ""
		switch {
		case a.doc.saveErr != nil:
			status, color, pill = i18n.T("保存失败"), t.Danger, t.Danger.Alpha(0.10)
			statusTip = i18n.T("点击重试保存")
			if msg := errText(a.doc.saveErr); msg != "" {
				statusTip = msg + " · " + statusTip
			}
		case !a.autosaveEnabled() && a.doc.dirty():
			status, color, pill = i18n.T("已修改"), t.TextMuted, t.Text.Alpha(0.06)
			statusTip = a.withKey(i18n.T("点击立即保存"), "save")
		}
		saveStatus := func() {
			if status != "" {
				btn := ui.ButtonBase(c.Key("save-status")).Background(pill).Radius(8).Padding(4, 8).
					Center().Focusable().Cursor(ui.CursorPointer).Label(status).Tooltip(statusTip)
				if btn.Hovered() || btn.FocusVisible() {
					if a.doc.saveErr != nil {
						btn.Background(t.Danger.Alpha(0.18))
					} else {
						btn.Background(t.Text.Alpha(0.12))
					}
				}
				btn.Children(func() {
					ui.Text(c, status).FontSize(11).FontWeight(500).TextColor(color).NoWrap()
				})
				if btn.Clicked() {
					a.flushCurrent()
				}
			}
		}
		ui.Column(c).MinWidth(0).Shrink(1).Gap(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, path.Base(a.doc.rel)).FontSize(13).FontWeight(600).SingleLine().MinWidth(0).Shrink(1).Tooltip(a.doc.shownPath())
			breadcrumb := a.doc.space.Name
			if dir := path.Dir(a.doc.rel); dir != "." {
				breadcrumb += " / " + strings.ReplaceAll(dir, "/", " / ")
			}
			// Saving must never push the document name sideways.
			ui.Row(c).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, breadcrumb).FontSize(11.5).TextColor(t.TextMuted).SingleLine().MinWidth(0).Shrink(1)
				saveStatus()
			})
		})
	})
}

// iconButton is a quiet button showing only an icon, named by label for
// assistive technology, with tip as its tooltip.
// sourceApplyDelay is the pause in typing Markdown source after which the
// editor takes it in.
const sourceApplyDelay = 300 * time.Millisecond

// sourceView shows the page's Markdown in place of the rich text, in every
// mode, the space's and the file browser's alike: the same text column,
// size and line height, set in monospace. A page source mode cannot edit,
// read-only or .arcmd, shows its Markdown read-only.

func iconButton(c *ui.Context, key string, icon *ui.SVG, label, tip string, disabled bool) ui.Element {
	return quietButton(c, key, func(b ui.Element) ui.Element {
		return b.Size(iconButtonSize, iconButtonSize).Padding(0).Gap(0).Center().Label(label).Tooltip(tip).Disabled(disabled).
			Children(func() { ui.Icon(c, icon).FontSize(14) })
	})
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return i18n.T(err.Error())
}

// followLink opens a link of the document: another document of the space,
// or a web address in the browser.
func (a *App) followLink(url string) {
	if a.doc != nil {
		if full, err := a.doc.localImage(url); err == nil && knownAttachment(a.doc.space, full) {
			if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() {
				a.notify("无法引用此文件：%s", full)
				return
			}
			if vault.IsDocument(full) || strings.EqualFold(filepath.Ext(full), ".glb") {
				a.openSystemFile(full)
			} else {
				openLinkedFile(full, a.revealFile)
			}
			return
		}
		if a.doc.space.IsExternal() {
			file, _, _ := strings.Cut(url, "#")
			if vault.IsDocument(file) {
				if full, err := a.doc.localImage(file); err == nil {
					a.openSystemFile(full)
					return
				}
			}
		}
		if rel, ok := a.doc.resolveLink(url); ok {
			a.openIn(a.doc.space, rel)
			return
		}
	}
	if a.doc != nil && !strings.Contains(url, ":") && !strings.HasPrefix(url, "#") {
		if file, err := a.doc.localImage(url); err == nil {
			if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
				if strings.EqualFold(filepath.Ext(file), ".glb") {
					a.openSystemFile(file)
					return
				}
				openLinkedFile(file, a.revealFile)
				return
			}
		}
	}
	if ui.SafeToOpen(url) {
		mygo.Shell.OpenExternal(url)
	}
}

const (
	recentListWidth = 440
	recentRowHeight = 40
	recentHeaderGap = 12
	recentListInset = 4
)

// emptyState shows when no document is open.
func (a *App) emptyState(c *ui.Context) {
	a.emptyStateFor(c, func() {})
}

// Activate an empty split before its action so another pane's editor is safe.
func (a *App) emptyStateFor(c *ui.Context, activate func()) {
	t := c.Theme()
	sp := a.state.ActiveSpace()
	ui.Column(c).Grow(1).MinHeight(0).Center().Padding(20).Children(func() {
		ui.Scroll(c.Key("space-home")).WidthPercent(100).MaxWidth(recentListWidth).MinHeight(0).Shrink(1).Padding(16).Gap(48).AlignItems(ui.Center).Children(func() {
			ui.Column(c.Key("space-home-hero")).WidthPercent(100).Gap(16).AlignItems(ui.Center).Children(func() {
				if sp != nil {
					ui.Row(c).WidthPercent(100).Justify(ui.Center).AlignItems(ui.Center).Gap(12).Children(func() {
						a.spaceGlyph(c, sp.Icon, sp.Symbol, sp.Image, sp.Name, 28, t.Accent)
						ui.Text(c, sp.Name).FontSize(20).FontWeight(600).SingleLine().MinWidth(0)
					})
				}
				switch {
				case a.treeErr != nil:
					ui.Column(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconAlert).FontSize(16).TextColor(t.Danger).Shrink(0)
							ui.Text(c, i18n.T("读取空间文件夹失败")+" "+a.treeErr.Error()).FontSize(13).TextColor(t.Danger).MaxWidth(400).TextAlign(ui.Center)
						})
						ui.Row(c).Gap(8).Justify(ui.Center).Children(func() {
							if chrome.PrimaryButton(c.Key("empty-tree-retry"), i18n.T("重试读取")).Clicked() {
								a.refreshTree()
							}
							if sp != nil && !sp.IsExternal() {
								if chrome.Button(c.Key("empty-tree-reveal"), i18n.T("在文件管理器中显示")).Clicked() {
									revealDir(sp.Root)
								}
							}
						})
					})
				case a.treeLoading && len(a.docs) == 0:
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c.Key("empty-tree-loading")).Size(16, 16).TextColor(t.Accent).Label(i18n.T("正在读取空间文件夹"))
						ui.Text(c, i18n.T("正在读取空间文件夹")).FontSize(13).TextColor(t.TextMuted)
					})
				case len(a.docs) == 0 && !sp.IsExternal():
					ui.Text(c, i18n.T("此空间暂无文档")).TextColor(t.TextMuted).TextAlign(ui.Center)
				}
				ui.Row(c).WidthPercent(100).Justify(ui.Center).Gap(8).Wrap().Children(func() {
					if sp.IsExternal() {
						if chrome.PrimaryButton(c.Key("empty-open"), i18n.T("打开文件")).Tooltip(i18n.T("打开文件") + " (" + combo(ui.Cmd, ui.KeyO).Label() + ")").Clicked() {
							activate()
							a.chooseExternalFiles()
						}
					} else {
						if chrome.PrimaryButton(c.Key("empty-new"), i18n.T("新建文档")).Tooltip(a.withKey(i18n.T("新建文档"), "new-doc")).Clicked() {
							activate()
							a.newDoc(a.creationDir())
						}
						// A whiteboard is the other kind of page a space starts with.
						if chrome.Button(c.Key("empty-board"), i18n.T("新建白板")).Tooltip(a.withKey(i18n.T("新建白板"), "new-board")).Clicked() {
							activate()
							a.newWhiteboard(a.creationDir())
						}
					}
					if chrome.Button(c.Key("empty-palette"), i18n.T("命令栏")).Tooltip(a.withKey(i18n.T("命令栏"), "palette")).Clicked() {
						activate()
						a.openPalette()
						if a.split != nil {
							a.palette.pane = a.split.panes[a.split.active]
						}
					}
				})
			})
			if a.prefs.ShowRecentDocuments && sp != nil && a.treeErr == nil && !a.treeLoading {
				a.recentDocuments(c, sp, 0, activate)
			}
		})
	})
}

// recentDocuments renders the same list on the space home and in the bar.
// Only the dropdown limits height. Reserve a full row for the overflow hint
// when more files exist than fit below the header.
func (a *App) recentDocuments(c *ui.Context, sp *space.Space, height float32, activate func()) bool {
	limit := 10
	recent := a.recentPlaces(limit+1, sp.ID)
	if len(recent) == 0 {
		return false
	}
	if height > 0 {
		const header = 28 + recentHeaderGap + 2*recentListInset
		// One DIP separates adjacent rows, with no separator after the last.
		rows := max(2, (int(height)-header+1)/(recentRowHeight+1))
		if len(recent) > rows {
			limit = rows - 1
		}
	}
	t := c.Theme()
	ui.Column(c.Key("space-home-recent")).WidthPercent(100).Gap(recentHeaderGap).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, i18n.T("最近打开")).FontSize(15).FontWeight(600).TextColor(t.Text).Grow(1).Padding(0, 0, 0, quietTextInset)
			if quietTextButton(c, "clear-recents", i18n.T("清空最近打开")).Clicked() {
				spaceID, spaceName := sp.ID, sp.Name
				prevRecent := slices.Clone(a.state.Recent)
				a.state.ClearRecent(sp.ID)
				a.saveState()
				a.offerUndo(i18n.T("已清空最近记录"), spaceName, func() {
					if a.state.Get(spaceID) == nil {
						return
					}
					// Merge restored entries ahead of any newly opened ones without duplicates.
					existing := make(map[space.Favorite]bool, len(a.state.Recent))
					for _, f := range a.state.Recent {
						existing[f] = true
					}
					restored := make([]space.Favorite, 0, len(prevRecent)+len(a.state.Recent))
					for _, f := range prevRecent {
						if f.Space == spaceID && !existing[f] {
							restored = append(restored, f)
						}
					}
					restored = append(restored, a.state.Recent...)
					a.state.Recent = restored
					a.saveState()
				})
			}
		})
		ui.Column(c.Key("space-home-recent-list")).WidthPercent(100).PaddingY(recentListInset).Children(func() {
			shown := recent[:min(limit, len(recent))]
			prevFilled := false
			for i, entry := range shown {
				var sep ui.Element
				if i > 0 {
					sep = ui.Box(c.Key("sep:"+entry.rel)).Height(1).Shrink(0).Margin(0, quietTextInset)
				}
				button := ui.ButtonBase(c.Key(entry.rel)).Height(recentRowHeight).PaddingX(quietTextInset).Gap(12).
					Justify(ui.Start).AlignItems(ui.Center).Radius(controlRadius).Label(i18n.T("继续打开：") + entry.rel)
				tooltipIfTruncated(button, entry.rel)
				filled := false
				if button.Pressed() {
					button.Background(t.SurfacePressed)
					filled = true
				} else if button.Hovered() {
					button.Background(t.SurfaceHover)
					filled = true
				}
				if sep != (ui.Element{}) && !prevFilled && !filled {
					sep.Background(t.Border.Alpha(0.6))
				}
				prevFilled = filled
				button.Children(func() {
					ui.Icon(c, iconFileSimple).FontSize(16).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, vault.Title(entry.rel)).FontSize(14).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
					if dir := path.Dir(entry.rel); dir != "." {
						ui.Text(c, strings.ReplaceAll(dir, "/", " / ")).FontSize(13).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
					}
				})
				if button.Clicked() {
					activate()
					a.prepareNavigation(sp, entry.rel, func() { a.openIn(sp, entry.rel) })
				}
			}
			if len(recent) > limit {
				sep := ui.Box(c.Key("sep:more")).Height(1).Shrink(0).Margin(0, quietTextInset)
				if !prevFilled {
					sep.Background(t.Border.Alpha(0.6))
				}
				ui.Row(c.Key("space-home-recent-more")).Height(recentRowHeight).Center().Children(func() {
					ui.Text(c, "…").FontSize(14).TextColor(t.TextMuted).Label(i18n.T("还有其他最近打开的文件"))
				})
			}
		})
	})
	return true
}
