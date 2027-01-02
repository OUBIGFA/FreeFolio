package app

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chatgpt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/trashbin"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/egoist/mygo"
)

// Feature panels (versionsPanel, gitUIState, cloudState, …) keep their own
// state and methods and reach the window only through a narrow host
// interface that App implements. These accessors expose the App fields the
// hosts read; panels never write App fields directly.

// wirePanels gives every feature panel its host. Every App constructor
// calls it, so a panel never runs without one.
func (a *App) wirePanels() {
	a.stickies.host = a
	a.navigation.host = a
	a.merging.host = a
	a.backups.host = a
	a.publishing.host = a
	a.knowledge.host = a
	a.recovery.host = a
	a.writing.host = a
	a.exports.host = a
	a.sections.host = a
	a.clips.host = a
	a.docSync.host = a
	a.assetBrowser.host = a
	a.tasks.host = a
	a.chatArchive.host = a
	a.transcription.host = a
	a.workflows.host = a
	a.memTrim.host = a
	a.attachments.host = a
	a.versions.host = a
	a.resources.host = a
	a.gitSync.host = a
	a.cloud.host = a
	a.updates.host = a
	a.chatgpt.host = a
	a.fonts.host = a
	a.qa.host = a
	a.mdzFiles.host = a
	a.trashView.host = a
	a.pdfPages.host = a
	a.bookmarks.host = a
	a.boardAI.host = a
	a.databases.host = a
	a.boardImages.host = a
	a.model3D.host = a
	a.pdfExports.host = a
	a.clipboard.host = a
	a.sourceMode.host = a
	a.links.host = a
	a.zoom.host = a
}

func (a *App) navigationSpace() *space.Space  { return a.state.ActiveSpace() }
func (a *App) navigationNodes() []*vault.Node { return a.docs }
func (a *App) navigationTreeVersion() uint64  { return a.treeVersion }
func (a *App) navigationTreeReady() bool {
	sp := a.state.ActiveSpace()
	return sp != nil && a.treeFor == sp.ID && !a.treeLoading && a.treeErr == nil
}
func (a *App) navigationLoading() bool {
	return a.search.index == nil && (a.treeLoading || a.launch.deferSearch || a.search.busy)
}
func (a *App) navigationFolders() []string {
	var out []string
	for _, f := range collectFolders(a.tree) {
		out = append(out, f.Path)
	}
	return out
}
func (a *App) navigationRenaming(rel string) bool {
	sp := a.state.ActiveSpace()
	return sp != nil && a.renameInList && a.renameSpace == sp.ID && a.renaming == rel
}
func (a *App) navigationRenameField(c *ui.Context) { a.renameField(c) }
func (a *App) navigationSpaceRail(c *ui.Context)   { a.spaceRailBar(c) }
func (a *App) navigationCurrent() string {
	if a.doc != nil {
		return a.doc.rel
	}
	return ""
}
func (a *App) navigationOpen(rel string) {
	sp := a.state.ActiveSpace()
	a.prepareNavigation(sp, rel, func() {
		a.open(rel)
		// List navigation keeps keyboard focus until the document is clicked.
		if a.isShown(sp, rel) {
			if a.doc.ed != nil {
				a.doc.ed.RequestFocus = false
			}
			if a.doc.dbView != nil {
				a.doc.dbView.RequestFocus = false
			}
		}
	})
}

func (a *App) navigationTitleBar(c *ui.Context) ui.TitleBar { return a.workspaceTitleBar(c) }

func (a *App) navigationTemplateMenu(m *ui.Menu) { a.templateMenu(m, a.creationDir()) }

func (a *App) sidebarOnLeft() bool {
	if a.floatingSidebarActive() {
		return !a.floatNoteLeft
	}
	return a.prefs.SidebarLeft || a.sidebarHorizontal()
}

// sidebarBarVisible reports whether the horizontal sidebar bar is currently
// shown at the given edge (foot == true for bottom, foot == false for top).
func (a *App) sidebarBarVisible(foot bool) bool {
	if !a.sidebarHorizontal() || a.folded() || a.trashView.open || a.focus {
		return false
	}
	return foot == (a.prefs.SidebarEdge == "bottom")
}

func (a *App) navigationChangeTag(from, to string) error {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return fmt.Errorf("no active space")
	}
	var files []replacedFile
	var edited []*document
	items := a.liveIndex().Summaries(sp.ID)
	for _, item := range items {
		for _, tag := range item.Tags {
			if strings.EqualFold(tag, from) {
				if err := a.checkControlWrite(sp, item.Path); err != nil {
					return err
				}
				break
			}
		}
	}
	// Even a later file failure keeps an undo entry for completed changes.
	defer func() {
		if len(files)+len(edited) > 0 {
			a.refreshSearch()
			a.offerUndo(i18n.T("已更新属性标签"), from, func() { a.undoReplace(files, edited) })
		}
	}()
	for _, item := range items {
		matched := false
		for _, tag := range item.Tags {
			if strings.EqualFold(tag, from) {
				matched = true
			}
		}
		if !matched || !vault.IsMarkdown(item.Path) {
			continue
		}
		if d := a.residentDocument(sp.ID, item.Path); d != nil {
			if d.ed.ReadOnly || d.sourceHasPendingEdits() {
				return fmt.Errorf("note is locked or has pending source edits: %s", item.Path)
			}
			if d.ed.ChangePropertyTag(from, to) {
				edited = append(edited, d)
			}
			continue
		}
		before, err := readFile(sp, item.Path)
		if err != nil {
			return err
		}
		d := openDocument(sp, item.Path, before, false)
		if d.loadErr != nil {
			return d.loadErr
		}
		if !d.ed.ChangePropertyTag(from, to) {
			continue
		}
		if err = d.save(); err != nil {
			return err
		}
		after, err := readFile(sp, item.Path)
		if err != nil {
			return err
		}
		files = append(files, replacedFile{sp.ID, item.Path, before, after})
	}
	return nil
}

func (a *App) mainWindow() *mygo.Window { return a.win }

func (a *App) showPublishing(d *document, mode string) { a.publishing.show(d, mode) }

func (a *App) mergeSource(rel string) (string, error) {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return "", fmt.Errorf("no active space")
	}
	if d := a.residentDocument(sp.ID, rel); d != nil {
		if d.loadErr != nil {
			return "", d.loadErr
		}
		if d.sourceHasPendingEdits() {
			return d.preview, nil
		}
		if d.ed != nil {
			return editor.ExportMarkdown(d.ed.Committed()), nil
		}
	}
	return readFile(sp, rel)
}
func (a *App) navigationAction(id string) {
	switch id {
	case "expand", "notes", "tags":
		// The rail restores the sidebar through the same path as its shortcut;
		// a pinned floating sidebar shows the note list in place.
		switch {
		case !a.folded():
		case id == "expand" || !a.sidebarPinned():
			a.toggleSidebar()
		case id == "notes" && a.navigation.roomForThree && a.prefs.NoteListHidden:
			a.navigation.expandColumn()
		}
	case "new-space":
		a.newSpaceForm()
	case "new":
		a.newDoc(a.creationDir())
	case "new-sticky":
		a.stickies.add()
	case "templates":
		a.openTemplatesFolder()
	case "trash":
		a.trashView.toggle()
	case "settings":
		a.openSettings(tabGeneral)
	default:
		a.runWorkflowEntry(id)
	}
}
func (a *App) navigationMenu(m *ui.Menu, rel string) {
	if sp := a.state.ActiveSpace(); sp != nil {
		if n := a.treeNodes[rel]; n != nil {
			before := a.renaming
			a.nodeMenu(m, sp, n)
			if a.renaming != "" && a.renaming != before {
				a.renameInList = true
			}
		}
	}
}
func (a *App) noteSidebarMenuOpen() { a.sidebarMenuOpen = true }
func (a *App) navigationNewDoc(dir string) {
	if dir == "." {
		dir = ""
	}
	a.newDoc(dir)
}
func (a *App) navigationFocusDocument() {
	if req := a.navigation.opening; req != nil {
		req.focus = true
		return
	}
	if a.doc != nil && a.doc.loadErr == nil && a.doc.ed != nil {
		a.doc.ed.RequestFocus = true
	}
}
func (a *App) navigationStartRename(rel string) {
	if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && rel != "" {
		a.startRename(rel)
		a.renameInList = true
	}
}
func (a *App) navigationTrash(paths []string) {
	if len(paths) > 0 {
		a.trashGroup(paths)
	}
}
func (a *App) navigationTrackDrag(c *ui.Context, sp *space.Space, rel, title string, rowRect ui.Rect) {
	a.sees(dragged{sp.ID, rel})
	px, py, _ := c.Root().PointerPosition()
	rh := a.sidebarRowHeight()
	cardW := rowRect.W
	if cardW <= 0 {
		cardW = a.navigation.width - 32
	}
	if !a.dragGrab.active || a.dragGrab.space != sp.ID || a.dragGrab.rel != rel {
		gx := min(max(px-rowRect.X, 8), max(8, cardW-8))
		gy := min(max(py-rowRect.Y, 4), rh-4)
		a.dragGrab = dragGrab{
			active:  true,
			space:   sp.ID,
			rel:     rel,
			count:   len(a.dragGroup(sp.ID, rel)),
			title:   title,
			grabX:   gx,
			grabY:   gy,
			cardW:   cardW,
			x:       px - gx,
			y:       py - gy,
			started: c.Now(),
		}
		return
	}
	a.dragGrab.x = px - a.dragGrab.grabX
	a.dragGrab.y = py - a.dragGrab.grabY
	a.dragGrab.count = len(a.dragGroup(sp.ID, rel))
}
func (a *App) navigationBatch(m *ui.Menu, paths []string) {
	if m.Item(i18n.T("导出选中笔记包")).Chosen() {
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
			copySpace := *sp
			live := a.navigationLiveSources(paths)
			paths = append([]string(nil), paths...)
			a.backgroundResult(func() func() {
				file, err := exportNoteCollection(&copySpace, paths, live)
				return func() {
					if err != nil {
						a.notify("导出失败，%v", err)
					} else {
						a.notify("已导出 %s", file)
						a.refreshTree()
					}
				}
			})
		}
	}
	if sp := a.state.ActiveSpace(); sp != nil && len(paths) > 0 {
		a.pickedMenu(m, sp, paths)
	}
}

func (a *App) navigationLiveSources(paths []string) map[string]string {
	live := map[string]string{}
	sp := a.state.ActiveSpace()
	if sp == nil {
		return live
	}
	for _, rel := range paths {
		if d := a.residentDocument(sp.ID, rel); d != nil && d.loadErr == nil {
			if d.sourceHasPendingEdits() {
				live[rel] = d.preview
			} else if d.ed != nil {
				live[rel] = editor.ExportMarkdown(d.ed.Committed())
			}
		}
	}
	return live
}

// retryStartupLayout is only called by the explicit recovery action.
func (a *App) retryStartupLayout() {
	a.restoreSplits()
	a.resumeSpace()
}

// recordPeekOpen reports whether a database record shows beside its database.
func (a *App) recordPeekOpen() bool { return a.databases.dbPeek.open }

// queryPalette opens the command bar on q, for the focused pane when split.
func (a *App) queryPalette(q string) {
	a.openPalette()
	if a.split != nil {
		a.palette.pane = a.split.panes[a.split.active]
	}
	a.palette.query = q
}

// setPaletteQuery shows q in the open command bar.
func (a *App) setPaletteQuery(q string) {
	a.palette.open = true
	a.palette.query = q
}

// indexedLive is the revision of d the search index holds, if any.
func (a *App) indexedLive(d *document) (liveStamp, bool) {
	stamp, ok := a.search.liveDocs[d]
	return stamp, ok
}

// indexedIcon is the page icon the search index knows for a document.
func (a *App) indexedIcon(spaceID, rel string) string { return a.search.index.Icon(spaceID, rel) }

// sidebarShown reports whether the sidebar is on screen.
func (a *App) sidebarShown() bool { return !a.focus && (!a.folded() || a.peek) }

// openAfterRenaming opens rel once its inline rename is confirmed.
func (a *App) openAfterRenaming(rel string) { a.openAfterRename = rel }

func (a *App) dbFeature() *databaseFeature { return &a.databases }

// remoteImage is a web image already downloaded, or nil.
func (a *App) remoteImage(url string) image.Image { return a.remote.raw(url) }

// printHook is the test hook that replaces opening the PDF to print.
func (a *App) printHook() func(path string) { return a.printFile }

// interfaceFont is the interface's font family, previewed while picking.
func (a *App) interfaceFont() string { return a.fonts.interfaceFont() }

// boardFileReader reads the files of d's whiteboard AI nodes.
func (a *App) boardFileReader(d *document) func(string) ([]byte, error) {
	return a.boardAI.boardAI(d).ReadFile
}

// moveOpenDocuments follows a move from → to in the open documents.
func (a *App) moveOpenDocuments(sp *space.Space, from, to string) {
	for p, od := range a.openDocs {
		if od != nil && od.space == sp && under(od.rel, from) {
			delete(a.openDocs, p)
			od.rel = to + od.rel[len(from):]
			od.syncMovedPath()
			a.openDocs[place{sp.ID, od.rel}] = od
		}
	}
	if d := a.doc; d != nil && d.space == sp && under(d.rel, from) {
		d.rel = to + d.rel[len(from):]
		d.syncMovedPath()
	}
}

// cancelRenameUnder stops renaming rel, or anything inside it, of the space.
func (a *App) cancelRenameUnder(spaceID, rel string) {
	if a.renameSpace == spaceID && a.renaming != "" && under(a.renaming, rel) {
		a.renaming, a.renameInList = "", false
		a.openAfterRename = ""
	}
}

// relationHost lets a database store resolve and sync relations across the
// space's open documents.
func (a *App) relationHost(sp *space.Space, store *database.Store) *appRelationHost {
	return &appRelationHost{app: a, sp: sp, src: store}
}

func (a *App) resolvedImageCached(key imageKey) (resolvedImage, bool) {
	r, ok := a.imgResolved[key]
	return r, ok
}

// keepResolvedImage caches an image lookup while its document stays open.
func (a *App) keepResolvedImage(owner *document, key imageKey, r resolvedImage) {
	if owner != nil && a.documentContext == 0 && !a.isResidentDocument(owner) {
		return
	}
	if a.imgResolved == nil {
		a.imgResolved = map[imageKey]resolvedImage{}
	}
	a.imgResolved[key] = r
}

func (a *App) optionalResources() *resourceState { return &a.resources }
func (a *App) modelWindows() *model3DFeature     { return &a.model3D }
func (a *App) imageWindows() *boardImageFeature  { return &a.boardImages }

// providerFactory makes model services; tests replace it.
func (a *App) providerFactory() func(agent.Settings) agent.Provider { return a.qa.provider }

func (a *App) palettePanel() *palette { return &a.palette }

// fileMarks are the file browser's bookmarks while it is shown.
func (a *App) fileMarks() *space.State {
	if a.files == nil {
		return nil
	}
	return &a.files.marks
}

// reservedCombos are the keys of the bookmark commands.
func (a *App) reservedCombos() []editor.Combo {
	a.ensureKeyCache()
	return a.cachedReserved
}

// dismissForTrash closes what recently deleted replaces: the space form, a
// rename and the command bar.
func (a *App) dismissForTrash() {
	a.spaceForm = spaceForm{}
	a.renaming, a.renameInList = "", false
	a.palette.open = false
}

// activeTreeOf is the active space's folder tree when id is that space.
func (a *App) activeTreeOf(id string) ([]*vault.Node, bool, error) {
	if id != a.treeFor {
		return nil, false, nil
	}
	return a.tree, true, a.treeErr
}

// overlayOpen reports whether the command bar or settings cover the window.
func (a *App) overlayOpen() bool { return a.palette.open || a.settingsOpen }

func (a *App) documentTheme() *ui.Theme { return a.docTheme }

func (a *App) splitShown() bool { return a.split != nil }

// forgetPageTree drops a space's cached folder tree so it is read again.
func (a *App) forgetPageTree(id string) { delete(a.pageTrees, id) }

func (a *App) chatGPT() *chatGPTState    { return &a.chatgpt }
func (a *App) activeTree() []*vault.Node { return a.tree }
func (a *App) docNodes() []*vault.Node   { return a.docs }
func (a *App) trashBin() *trashbin.Bin   { return &a.bin }
func (a *App) configDir() string         { return a.cfg.ConfigDir }

// exportWatermark is the watermark exported pictures get.
func (a *App) exportWatermark() watermark.Settings {
	if a.prefs == nil {
		return watermark.Settings{}
	}
	return a.prefs.Watermark
}

// voiceLibrary is the voice library in the configuration directory.
func (a *App) voiceLibrary() *voiceLibraryState {
	if a.voices.lib.Dir == "" {
		a.voices.lib.Dir = filepath.Join(a.cfg.ConfigDir, "voices")
	}
	return &a.voices
}
func (a *App) windowWidth() float32 { return a.winW }
func (a *App) consumeDragGrab()     { a.dragGrab.consumed = true }

// filePicker is the test hook that replaces the system file dialog.
func (a *App) filePicker() func(done func(paths []string)) { return a.pickFiles }

// cachedTree is a background space's last read folder tree, if any.
func (a *App) cachedTree(id string) []*vault.Node {
	if cached, ok := a.pageTrees[id]; ok && cached.err == nil {
		return cached.nodes
	}
	return nil
}

// fileLocations is the file browser's opened files while it is shown.
func (a *App) fileLocations() *space.Space {
	if a.files == nil {
		return nil
	}
	return a.files.locations
}

// layoutResizing reports whether the window or the sidebar's edge is
// resizing this frame: panels sized from them follow at once, as a slide
// chasing every frame's new width lags behind the pointer.
func (a *App) layoutResizing() bool { return a.resized || a.sidebarResizing || a.navigation.dragging }

// boardOnScreen reports whether a whiteboard shows in the document area.
// Squeezing a media-heavy canvas every animation frame is costly, so side
// panels switch width at once while one does.
func (a *App) boardOnScreen() bool {
	board := func(d *document) bool { return d != nil && (d.board != nil || d.boardLoading || d.boardOverlay != nil) }
	if a.split != nil {
		for _, p := range a.split.panes {
			if board(p.doc) {
				return true
			}
		}
		return false
	}
	return board(a.doc)
}

// oneBotSync reports whether OneBot work runs synchronously, as in tests.
func (a *App) oneBotSync() bool { return a.qa.sync }

// resetModelFetch stops listing models so the next fetch starts over.
func (a *App) resetModelFetch() {
	a.qa.cancelModelFetch()
	a.qa.modelsFor = ""
}

// stopOneBotWorkFor stops every running turn bound to the connection id,
// in any space, and its running document edit.
func (a *App) stopOneBotWorkFor(id string) {
	for _, s := range a.qa.sessions {
		if strings.HasPrefix(s.source, id+"|") && s.cancel != nil {
			s.cancel()
		}
	}
	if task := a.qa.editTask; task != nil && task.Running && task.connectionID == id {
		a.qa.stopOneBotEdit()
	}
}

// releaseOneBotDocument saves and closes a document OneBot kept for a turn
// once nothing else shows or keeps it.
func (a *App) releaseOneBotDocument(d *document) {
	for _, r := range a.residentDocuments() {
		if r == d {
			return
		}
	}
	if d.dirty() {
		if err := d.save(); err != nil {
			a.notify("%s", err.Error())
			return
		}
	}
	a.retireClosedDocuments(d)
}

func (a *App) currentLook() spaceLook { return a.look }
func (a *App) focusMode() bool        { return a.focus }
func (a *App) trashOpen() bool        { return a.trashView.open }

// savePrefsAfterLaunch saves prefs.json now, or once a deferred launch has
// shown the window; an unreadable prefs file is left untouched.
func (a *App) savePrefsAfterLaunch() {
	if a.prefsBroken {
		return
	}
	if a.cfg.DeferStartup {
		a.launch.savePrefs = true
	} else {
		a.savePrefs()
	}
}

// documentSaved tells the sync features a document was written: Git first,
// then cloud sync, each scheduling its own save-triggered run.
func (a *App) documentSaved(d *document) {
	if d.justSaved {
		a.noteSavedModTime(d.space, d.rel, d.savedMod)
	}
	a.gitSync.gitSaved(d)
	a.cloud.cloudSaved(d)
}

// gitBusy reports whether a Git operation is running.
func (a *App) gitBusy() bool { return a.gitSync.busy }

// sidebarGitSyncItem lets Git own its eligibility and action in the shared menu.
func (a *App) sidebarGitSyncItem(m *ui.Menu) bool { return a.gitSync.sidebarGitSyncItem(m) }

func (a *App) sidebarSyncMenu(m *ui.Menu) { a.cloud.sidebarSyncMenu(m) }

// Connection tests and local Git work do not synchronize documents.
func (a *App) documentSyncService(spaceID string) string {
	if a.gitSync.busy && a.gitSync.syncSpace == spaceID {
		return "GitHub"
	}
	if a.cloud.busy && a.cloud.activeSpace == spaceID {
		return a.cloud.activeService
	}
	return ""
}

func (a *App) syncReceiptsChanged() { a.docSync.next = time.Time{} }

func (a *App) documentGitPlan(id string) string { return a.gitSync.gitPlanStatus(id) }

func (a *App) openDocumentGitSettings(id string) {
	a.gitSync.selected = id
	a.openSettings(tabGit)
}

// trashBinDir is where deleted files keep their recovery copies.
func (a *App) trashBinDir() string { return a.bin.Dir }

// Cross-feature questions panels ask each other through App.

// cloudBusy reports whether a cloud sync is running.
func (a *App) cloudBusy() bool { return a.cloud.busy }

// chatGPTTokenSource signs requests in as the ChatGPT connection id.
func (a *App) chatGPTTokenSource(id string) *chatgpt.TokenSource {
	a.chatgpt.ensureChatGPT()
	return a.chatgpt.client.Source(id)
}

func (a *App) appConfig() Config         { return a.cfg }
func (a *App) preferences() *prefs.Prefs { return a.prefs }

func (a *App) persistPreferences() error {
	if a.prefsBroken {
		return fmt.Errorf("%s", i18n.T("偏好设置文件无法读取，修改不会保存"))
	}
	return a.prefStore.Save(a.prefs)
}
func (a *App) window() *mygo.Window      { return a.win }
func (a *App) clock() time.Time          { return a.now }
func (a *App) spaces() *space.State      { return a.state }
func (a *App) activeDocument() *document { return a.doc }
func (a *App) paperIsDark() bool         { return a.paperDark }
func (a *App) motionReduced() bool       { return a.reduceMotion }

// backgroundResult runs filesystem work away from the native view and applies
// its result on the window thread. Headless tests run the same work directly.
func (a *App) backgroundResult(work func() func()) {
	if a.win == nil {
		work()()
		return
	}
	win := a.win
	go func() { apply := work(); windowUpdate(win)(apply) }()
}

// OneBot services other features use.

func (a *App) readAIKeys() (aiKeyring, error) { return a.qa.readAIKeys() }
func (a *App) cancelModelFetch()              { a.qa.cancelModelFetch() }
func (a *App) fetchModels()                   { a.qa.fetchModels() }
func (a *App) selectAIConnection(id string)   { a.qa.selectAIConnection(id) }

// The whiteboard AI image tool OneBot offers in conversations.

func (a *App) chatImageTool(d *document) *agent.Tool { return a.boardAI.chatImageTool(d) }

// oneBotImageModels are the image models OneBot's own image setting offers.
func (a *App) oneBotImageModels() []editor.BoardAIModel { return a.boardAI.oneBotImageModels() }

// openRecordPeek shows a database record beside its database (OneBot cites
// records this way).
func (a *App) openRecordPeek(dbDoc *document, store *database.Store, sp *space.Space, rec *database.Record, mode string) {
	a.databases.openRecordPeek(dbDoc, store, sp, rec, mode)
}

// documentForExport is d's content to export, a database as its snapshot.
func (a *App) documentForExport(d *document) *model.Document { return a.databases.documentForExport(d) }

func (a *App) sectionExportSnapshot(d *document, doc *model.Document) func() (*model.Document, map[string]string, error) {
	return a.sections.exportSnapshot(d, doc)
}

// The sidebar clipboard follows moves and deletions made elsewhere.

func (a *App) followCopied(fromSpace, fromRel, toSpace, toRel string) {
	a.clipboard.followCopied(fromSpace, fromRel, toSpace, toRel)
}
func (a *App) forgetCopied(spID, rel string) { a.clipboard.forgetCopied(spID, rel) }

func (a *App) findNamedFrom(id, name string) (*space.Space, string, bool) {
	return a.links.findNamedFrom(id, name)
}

func (a *App) pageZoomButton(c *ui.Context, d *document) ui.Element {
	return a.zoom.pageZoomButton(c, d)
}

func (a *App) showPageZoomButton(d *document) bool { return a.zoom.showPageZoomButton(d) }

// Loose files use preferences since their temporary space does not enter spaces.json.
func (a *App) persistAttachmentLocations(sp *space.Space) error {
	if sp.IsExternal() {
		if a.prefsBroken {
			return fmt.Errorf("%s", i18n.T("偏好设置文件无法读取，修改不会保存"))
		}
		next := *a.prefs
		next.LooseAttachmentReadRoots = sp.AttachmentReadRoots
		next.LooseOriginalFiles, next.Files.SharedAttachments, next.Files.BesideNote = sp.OriginalFiles, sp.SharedAttachments, sp.BesideNote
		next.Files.PerDocAssets = sp.PerDocAssets
		if err := a.prefStore.Save(&next); err != nil {
			return err
		}
		*a.prefs = next
		return nil
	}
	return a.saveStateStrict()
}

func (a *App) attachmentLocationChanged(sp *space.Space) {
	delete(a.pageTrees, sp.ID)
	delete(a.attachmentRelinks, sp.ID)
	a.invalidateResolvedImages()
	a.syncWatches()
	if sp == a.state.ActiveSpace() {
		a.refreshTree()
	}
}

func (a *App) webPictureBytes(raw string) ([]byte, string, error) { return a.remote.pictureBytes(raw) }

// liveSearchRevision identifies the current snapshot without retaining it.
func (a *App) liveSearchRevision() uint64 { return a.search.liveRevision }

func (a *App) cachedRemoteImagePath(url string) string { return a.remote.cachePath(url) }

func (a *App) qaFeature() *qaState { return &a.qa }

func (a *App) runWorkflowEntry(id string) {
	switch id {
	case "backup":
		a.backups.show()
	case "tasks":
		a.tasks.show(false)
	case "daily":
		a.tasks.show(true)
	case "assets":
		a.assetBrowser.show()
	case "import":
		a.openImportGuide()
	case "archive":
		a.chatArchive.show()
	case "audio":
		a.transcription.open = true
	case "clipper":
		a.openSettings(tabWriting)
	}
}

func (a *App) insertLibraryAsset(d *document, file string) {
	if d != nil && d.board != nil {
		a.assetBrowser.insertBoard(d, file)
		return
	}
	a.withDocument(d, func() { a.attachments.insertOriginalFiles(d, []string{file}, -1) })
}

func (a *App) knownNotePath(spaceID, rel string) bool {
	if a.residentDocument(spaceID, rel) != nil {
		return true
	}
	if sp := a.state.ActiveSpace(); sp != nil && sp.ID == spaceID && a.docPaths[rel] {
		return true
	}
	return a.search.index.Has(spaceID, rel)
}

// Space file operations OneBot applies after review, done as the sidebar
// does them: open documents follow, links to a renamed document change,
// and deleted files are backed up before going to the system's trash.

// oneBotTrashPath deletes the file or folder rel of sp and returns the ID
// of its backup in Recently Deleted.
func (a *App) oneBotTrashPath(sp *space.Space, rel string) (string, error) {
	out, err := a.safeTrashInSpace(sp, rel)
	if err != nil {
		return "", err
	}
	id, _ := out["trashID"].(string)
	return id, nil
}

// oneBotRestorePath puts back the item a OneBot deletion backed up, and
// returns where it went.
func (a *App) oneBotRestorePath(sp *space.Space, trashID string) (string, error) {
	items, err := a.bin.List(time.Now())
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if it.ID == trashID && it.Space == sp.ID {
			rel, err := a.bin.Restore(it, sp.Root)
			if err == nil {
				a.noteExternalWrite(sp, rel)
			}
			return rel, err
		}
	}
	return "", errors.New(i18n.T("最近删除中已没有这一项"))
}

// oneBotMkdir creates the folder rel of sp and the folders above it.
func (a *App) oneBotMkdir(sp *space.Space, rel string) error {
	full, err := vault.Resolve(sp.Root, rel)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(full, 0o755); err != nil {
		return err
	}
	if dir := path.Dir(rel); dir != "." {
		sp.SetExpanded(dir, true)
	}
	a.saveState()
	a.noteExternalWrite(sp, rel)
	return nil
}

// oneBotMovePath moves or renames the file or folder from of sp to the
// path to, making missing folders, and returns where it went: a document
// renamed without its extension keeps it.
func (a *App) oneBotMovePath(sp *space.Space, from, to string) (string, error) {
	if !a.exists(sp, from) {
		return "", fmt.Errorf(i18n.T("%s 已不存在"), from)
	}
	if a.exists(sp, to) {
		return "", fmt.Errorf(i18n.T("%s 已存在"), to)
	}
	dir := path.Dir(to)
	moving := path.Dir(from) != dir
	if moving && dir != "." {
		if err := a.oneBotMkdir(sp, dir); err != nil {
			return "", err
		}
	}

	var name string
	if path.Base(from) != path.Base(to) {
		name = path.Base(to)

	}
	var renamed string
	var err error
	if moving || sp.PerDocAssets && vault.IsDocument(from) {
		renamed, _, err = a.relocateWithResources(sp, from, sp, dir, name)
	} else {
		if !a.flushForTask() {
			return "", errors.New(i18n.T("请先保存文档并解决文件冲突"))
		}
		a.releasePDFHandles(sp, from)
		renamed, err = renameFile(sp, from, name)
		if err != nil || renamed == from {
			a.reopenResidentPDFs(sp, from)
		}
	}
	if err != nil || renamed == from {
		return from, err
	}
	a.moved(sp, from, renamed)

	return renamed, nil
}

// reloadFromDisk has an open document take up its file's text again after
// OneBot wrote it.
func (a *App) reloadFromDisk(d *document) { a.withDocument(d, a.checkDisk) }

// noteOneBotApplied refreshes trees, open databases and search caches after
// OneBot writes or creates files in sp, even when the user switched spaces.
func (a *App) noteOneBotApplied(sp *space.Space, rel string) {
	if sp == nil {
		return
	}
	a.noteExternalWrite(sp, rel)
	if !a.isLiveWindow() {
		a.databases.refreshOpenDatabases(sp.ID)
	}
}

func (a *App) runWritingCommand(d *document, id string) {
	if !a.activateDocument(d) {
		return
	}
	switch id {
	case "lock":
		d.toggleLock(a.prefs, a.savePrefs)
	case "comments":
		a.knowledge.showComments(d)
	case "history":
		a.versions.show()
	case "outline":
		a.toggleOutline()
	case "zoom-in":
		a.zoom.stepPageZoom(1)
	case "zoom-out":
		a.zoom.stepPageZoom(-1)
	case "zoom-reset":
		a.zoom.resetPageZoom()
	}
}
