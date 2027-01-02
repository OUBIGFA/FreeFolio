package app

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fuzzy"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/update"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// paletteIdleLimit keeps the initial suggestions compact before a query.
const paletteIdleLimit = 9

// palette is the command bar's state.
type palette struct {
	matchField, scopeSpace, scopeDir string
	recentFirst, includeExcluded     bool
	folders                          bool
	collapseOthers                   bool
	folderPaths                      []string
	open                             bool
	popup                            appFloatingState
	query                            string
	lastQuery                        string
	index                            int
	reveal                           bool
	pane                             *splitPane // document picker for one split pane
	// bookmarks lists the bookmarks instead (bookmarks.go); renaming is
	// the one being named while renameOn, newLabel what is typed.
	bookmarks     bool
	renaming      space.Bookmark
	renameOn      bool
	renameFocused bool
	newLabel      string
	// confirm is the dangerous command waiting for its second Enter.
	confirm string
	// Cached result snapshot for unchanged open frames.
	cacheGen   uint64
	cacheValid bool
	cacheKey   paletteCacheKey
	cached     []action
}

type paletteCacheKey struct {
	query           string
	matchField      string
	scopeSpace      string
	scopeDir        string
	recentFirst     bool
	includeExcluded bool
	folders         bool
	pane            *splitPane
	spaceID         string
	doc             place
	docReadOnly     bool
	docSource       bool
	docSaveErr      bool
	docConflict     bool
	docMissing      bool
	picksLen        int
	appearance      string
	noteListHidden  bool
	noteListCompact bool
	treeGen         uint64
	liveRev         uint64
	cacheGen        uint64
	spacesLen       int
	recentDocsLen   int
	recentFirstDoc  place
	recentCmdsLen   int
	recentFirstCmd  string
	lang            string
	fileMode        bool
	folderPathsLen  int
	searchBusy      bool
}

// action is a result of the command bar.
type action struct {
	kind  string // "文档", "最近", "内容", "空间", "命令"
	title string
	hint  string
	run   func()
	// doc is the document a document's action opens, to leave its text hit
	// out; snippet and match show where a text hit found the query.
	doc      place
	snippet  string
	match    [2]int
	findTerm string
	// bookmark is the bookmark a bookmark's action goes to; faded marks one
	// whose block is gone.
	bookmark *space.Bookmark
	faded    bool
	// danger asks for a second Enter or click before running: what it
	// cannot take back, as discarding edits.
	danger bool
	// urgent floats context-critical recovery/batch commands to the top of idle results.
	urgent bool
	// searchOnly hides low-frequency direct jumps from the compact idle list
	// while keeping them immediately searchable and available in ">" mode.
	searchOnly bool
}

// paletteCommandQuery reports whether q uses the ">" (or full-width "＞")
// prefix to filter commands only, returning the stripped command query.
func paletteCommandQuery(q string) (string, bool) {
	trimmed := strings.TrimSpace(q)
	for _, prefix := range []string{">", "＞"} {
		if rest, ok := strings.CutPrefix(trimmed, prefix); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

func (a *App) openPalette() {
	a.palette = palette{open: true}
	if a.files != nil {
		return
	}
	// Other spaces' folders are read again for their documents' names,
	// and the index takes in what changed since.
	active := a.state.ActiveSpace()
	post := a.runAsync
	if post == nil && a.win != nil {
		post = windowUpdate(a.win)
	}
	if !a.search.async || post == nil {
		for id := range a.pageTrees {
			if active == nil || id != active.ID {
				delete(a.pageTrees, id)
			}
		}
		a.refreshSearch()
		return
	}
	if a.pageTrees == nil {
		a.pageTrees = map[string]pageTree{}
	}
	type spaceJob struct {
		id       string
		root     string
		external bool
		files    map[string]string
	}
	var jobs []spaceJob
	for _, sp := range a.state.Spaces {
		if active != nil && sp.ID == active.ID {
			continue
		}
		if _, ok := a.pageTrees[sp.ID]; !ok {
			// Seed an empty placeholder so frame 0 opens with zero main-thread
			// directory I/O; the background scan fills it in right after.
			a.pageTrees[sp.ID] = pageTree{}
		}
		jobs = append(jobs, spaceJob{
			id:       sp.ID,
			root:     sp.Root,
			external: sp.IsExternal(),
			files:    maps.Clone(sp.ExternalFiles),
		})
	}
	if len(jobs) > 0 {
		go func() {
			type scanned struct {
				id    string
				nodes []*vault.Node
				err   error
			}
			out := make([]scanned, 0, len(jobs))
			for _, j := range jobs {
				if j.external {
					out = append(out, scanned{id: j.id, nodes: vault.Files(j.files).Tree()})
				} else {
					nodes, err := vault.Tree(j.root)
					out = append(out, scanned{id: j.id, nodes: nodes, err: err})
				}
			}
			post(func() {
				if a.pageTrees == nil {
					a.pageTrees = map[string]pageTree{}
				}
				curActive := a.state.ActiveSpace()
				for _, res := range out {
					if curActive != nil && curActive.ID == res.id {
						continue
					}
					if sp := a.state.Get(res.id); sp != nil {
						nodes := res.nodes
						if res.err == nil {
							nodes = dropTreeFolder(nodes, attachmentFolder(sp))
						}
						arrangeNodes(sp, "", nodes)
						a.pageTrees[res.id] = pageTree{nodes: nodes, err: res.err}
					}
				}
				a.palette.cacheGen++
			})
		}()
	}
	a.refreshSearch()
}

// actions lists everything the command bar can do, before filtering.
func (a *App) actions() []action {
	var out []action
	if f := a.files; f != nil && a.palette.pane != nil {
		for _, rel := range f.order {
			name := rel
			out = append(out, action{kind: i18n.T("文档"), title: vault.Title(name), doc: place{f.locations.ID, name}, run: func() { a.showFileTab(name) }})
		}
		out = append(out, action{kind: i18n.T("命令"), title: i18n.T("打开文件"), run: a.chooseExternalFiles})
		return out
	}
	doc := func(id string, n *vault.Node) {
		rel := n.Path
		out = append(out, action{kind: i18n.T("文档"), title: n.Title(), hint: a.docHint(id, rel),
			doc: place{id, rel}, run: func() { a.openAnywhere(id, rel) }})
	}
	active := a.state.ActiveSpace()
	if active != nil {
		for _, n := range a.docs {
			doc(active.ID, n)
		}
	}
	// Then every other space's, so that a document is found wherever it is.
	for _, sp := range a.state.Spaces {
		if active != nil && sp.ID == active.ID {
			continue
		}
		nodes, _ := a.treeOf(sp)
		var walk func([]*vault.Node)
		walk = func(nodes []*vault.Node) {
			for _, n := range nodes {
				if n.Dir {
					walk(n.Children)
				} else {
					doc(sp.ID, n)
				}
			}
		}
		walk(nodes)
	}
	if a.palette.pane != nil {
		return out
	}
	if a.zoom.canZoomPage(a.doc) {
		out = append(out, action{kind: i18n.T("命令"), title: i18n.T("放大页面"), run: func() { a.zoom.stepPageZoom(1) }}, action{kind: i18n.T("命令"), title: i18n.T("缩小页面"), run: func() { a.zoom.stepPageZoom(-1) }}, action{kind: i18n.T("命令"), title: i18n.T("重置页面缩放"), run: a.zoom.resetPageZoom})
	}
	if d := a.doc; d != nil && d.source {
		label := i18n.T("源码模式：开启分栏预览")
		if d.sourceSplit {
			label = i18n.T("源码模式：关闭分栏预览")
		}
		out = append(out, action{kind: i18n.T("命令"), title: label, run: func() { a.sourceMode.toggleSourceSplit(d) }}, action{kind: i18n.T("命令"), title: i18n.T("源码模式：对调左右分栏"), run: a.sourceMode.swapSourceSplit})
	} else if d != nil && d.board == nil && !d.isPDF() && d.srcFile == nil && !d.converted && !d.isMDZ() && !d.isDatabase() {
		// From rich text, one step to the rendered page and its source side
		// by side, scrolled together. Listed when searched, so the default
		// list keeps its room for the commands at hand.
		out = append(out, action{kind: i18n.T("命令"), title: i18n.T("富文本与源码双屏对照"), searchOnly: true, run: func() {
			d.toggleMode()
			if d.source && !d.sourceSplit {
				a.sourceMode.toggleSourceSplit(d)
			}
		}})
	}

	for _, s := range a.state.Spaces {
		if active != nil && s.ID == active.ID {
			continue
		}
		id := s.ID
		out = append(out, action{kind: i18n.T("空间"), title: i18n.T("切换到 ") + s.Name, hint: s.Icon, run: func() { a.switchSpace(id) }})
	}
	cmd := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run})
	}
	urgentCmd := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run, urgent: true})
	}
	searchCmd := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run, searchOnly: true})
	}
	if a.doc != nil && a.doc.saveErr != nil {
		urgentCmd(i18n.T("重试保存当前文档"), a.keyLabel("save"), func() { a.flushCurrent() })
	}
	if a.recovery.available {
		urgentCmd(i18n.T("重新恢复"), "", a.recovery.retry)
	}
	danger := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run, danger: true})
	}
	if group := a.activePickedGroup(); len(group) > 1 {
		sp := a.state.ActiveSpace()
		raw := a.activePickedRaw()
		anyDir := false
		var docPaths []string
		for _, p := range raw {
			node := vault.Find(a.tree, p)
			if node != nil && node.Dir {
				anyDir = true
			} else if vault.IsDocument(p) {
				docPaths = append(docPaths, p)
			}
		}
		if !sp.IsExternal() {
			g := slices.Clone(group)
			cmd(fmt.Sprintf(i18n.T("新建包含这 %d 项的文件夹"), len(g)), "", func() { a.newFolderWithGroup(g) })
			for _, f := range collectFolders(a.tree) {
				invalid := false
				allThere := true
				for _, p := range g {
					if under(f.Path, p) {
						invalid = true
						break
					}
					if parentDir(p) != f.Path || sp.IsPinned(p) {
						allThere = false
					}
				}
				if !invalid && !allThere {
					dst := f.Path
					cmd(fmt.Sprintf(i18n.T("将已选 %d 项移到「%s」"), len(g), folderMenuLabel(dst)), "", func() {
						a.placeEntries(g, dst, len(a.childrenOf(dst)))
					})
				}
			}
		}
		if !anyDir && len(docPaths) >= 2 && len(docPaths) <= splitLimit {
			docs := slices.Clone(docPaths)
			urgentCmd(i18n.T("在分屏中打开已选文档"), "", func() { a.openPickedInSplit(sp, docs) })
		}
		g := slices.Clone(group)
		urgentCmd(fmt.Sprintf(i18n.T("复制已选 %d 项"), len(g)), "", func() { a.clipboard.copyEntries(sp, g) })
		urgentCmd(fmt.Sprintf(i18n.T("将已选 %d 项移到废纸篓"), len(g)), "", func() { a.trashGroup(g) })
		cmd(i18n.T("取消侧边栏多选"), "Esc", func() { a.clearPicks("") })
	}
	if a.doc != nil {
		if a.split == nil {
			cmd(i18n.T("关闭文档"), combo(ui.Cmd, ui.KeyW).Label(), a.closeShownDoc)
		}
		cmd(i18n.T("添加分屏"), a.keyLabel("split-add"), a.addSplitPane)
	}
	if a.split != nil {
		cmd(i18n.T("关闭此分屏"), a.keyLabel("split-close"), func() { a.closePane(a.split.active) })
		cmd(i18n.T("切换到下一个分屏"), a.keyLabel("split-next"), a.cyclePane)
		cmd(i18n.T("切换分屏排列方向"), "", func() { a.split.vertical = !a.split.vertical })
		cmd(i18n.T("均分所有分屏"), "", a.equalSplit)
		cmd(i18n.T("从分屏中分离"), "", a.separateSplit)
	}
	dir := a.creationDir()
	cmd(i18n.T("打开文件"), "", a.chooseExternalFiles)
	cmd(i18n.T("在所有文档中查找和替换"), a.keyLabel("replace-all"), a.openReplaceAll)
	if ext := a.state.Get(space.ExternalID); ext != nil && len(ext.ExternalFiles) > 0 {
		cmd(i18n.T("清理外部空间中不存在的文件"), "", func() { a.cleanMissingExternal(ext) })
	}
	if !active.IsExternal() {
		cmd(i18n.T("新建文档"), a.keyLabel("new-doc"), func() { a.newDoc(dir) })
		cmd(i18n.T("新建白板"), a.keyLabel("new-board"), func() { a.newWhiteboard(dir) })
		cmd(i18n.T("新建便签"), a.keyLabel("new-sticky"), a.stickies.add)
		cmd(i18n.T("空间便签"), a.keyLabel("sticky-shelf"), a.stickies.show)
		cmd(i18n.T("新建数据库"), a.keyLabel("new-database"), func() { a.databases.newDatabase(dir) })
		cmd(i18n.T("从 CSV 导入数据库…"), "", func() { a.databases.pickAndImportCSV(nil) })
		cmd(i18n.T("从 Notion 导出导入 (ZIP)…"), "", a.databases.pickAndImportNotionZIP)
		cmd(i18n.T("从 Notion 导出导入 (文件夹)…"), "", a.databases.pickAndImportNotionFolder)
		cmd(i18n.T("新建文件夹"), a.keyLabel("new-folder"), func() { a.newFolder(dir) })
		if dest := a.currentDir(); a.clipboard.canPasteInto(active, dest) {
			cmd(i18n.T("粘贴到当前文件夹"), "", func() { a.clipboard.pasteInto(active, dest, "") })
		}
		cmd(i18n.T("今日笔记"), a.keyLabel("daily"), a.openDaily)
		for _, t := range a.spaceTemplates(a.state.ActiveSpace()) {
			cmd(i18n.T("从模板新建：")+t.Name, "", func() { a.newFromTemplate(dir, t) })
		}
		cmd(i18n.T("打开模板文件夹"), "", a.openTemplatesFolder)
	}
	cmd(i18n.T("新建空间"), "", a.newSpaceForm)
	if active != nil {
		cmd(i18n.T("编辑主题颜色"), "", func() { a.editSpace(active) })
		cmd(i18n.T("更改空间图标"), "", func() { a.editSpaceProperty(active, "icon") })
		if !active.IsExternal() {
			cmd(i18n.T("重命名空间"), "", func() { a.editSpaceProperty(active, "name") })
			cmd(i18n.T("目录速跳"), "", a.openFolderJump)
			cmd(i18n.T("选择附件目录"), "", func() { a.chooseAttachmentsFolder(active) })
			cmd(i18n.T("恢复默认附件目录"), "", func() { a.setAttachmentsFolder(active, "") })
		}
	}
	cmd(i18n.T("切换侧边栏"), a.keyLabel("sidebar"), a.toggleSidebar)
	if a.navigation.roomForThree {
		searchCmd(i18n.T("切换笔记列表"), "", func() {
			if a.prefs.NoteListHidden {
				a.navigation.expandColumn()
			} else {
				a.navigation.collapseColumn()
			}
		})
	}
	searchCmd(i18n.T("切换紧凑笔记列表"), "", func() {
		a.prefs.NoteListCompact = !a.prefs.NoteListCompact
		a.savePrefs()
	})
	cmd(i18n.T("最近删除"), a.keyLabel("trash"), a.trashView.toggle)
	if a.files == nil && a.filesAway != nil {
		cmd(i18n.T("返回文件浏览"), a.keyLabel("file-mode"), func() { a.returnToFileMode() })
	}
	focus := i18n.T("进入专注模式")
	if a.focus {
		focus = i18n.T("退出专注模式")
	}
	cmd(focus, a.keyLabel("focus"), a.toggleFocus)
	if a.doc != nil && a.doc.isPDF() && a.doc.loadErr == nil {
		outline := i18n.T("展开缩略图与目录")
		if a.outlineOpen() {
			outline = i18n.T("收起缩略图与目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
	}
	if a.doc != nil && !a.doc.isPDF() && a.doc.loadErr == nil && !a.doc.source {
		outline := i18n.T("展开目录")
		if a.outlineOpen() {
			outline = i18n.T("收起目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
		if a.prefs.FullWidth() {
			cmd(i18n.T("退出全宽显示"), a.keyLabel("full-width"), a.toggleFullWidth)
		}
		for _, opt := range pageWidthChoices {
			if opt.value == a.prefs.Page {
				continue
			}
			key, page := "", opt.value
			if page == "full" {
				key = a.keyLabel("full-width")
			}
			cmd(fmt.Sprintf(i18n.T("页面宽度：%s"), i18n.T(opt.label)), key, func() { a.setPageWidth(page) })
		}
		mm := i18n.T("展开思维导图")
		if a.doc.mindMap != nil {
			mm = i18n.T("收起思维导图")
		}
		cmd(mm, a.keyLabel("mindmap"), a.toggleActiveDocumentMap)
		if a.doc.mindMap != nil {
			for _, opt := range editor.MapLayouts() {
				if opt.ID == a.prefs.MindMapLayout {
					continue
				}
				cmd(fmt.Sprintf(i18n.T("思维导图：切换为%s"), opt.Name), "", func() {
					a.prefs.MindMapLayout = opt.ID
					a.savePrefs()
				})
			}
			cmd(i18n.T("思维导图：搜索节点"), "", a.doc.mindMap.Find)
			cmd(i18n.T("思维导图：居中并适应画布"), "", func() {
				if a.doc != nil && a.doc.mindMap != nil {
					a.doc.mindMap.CenterAndFit()
				}
			})
			if a.doc.mindMap.HasFoldable() {
				if a.doc.mindMap.HasFolded() {
					cmd(i18n.T("思维导图：展开全部节点"), "", func() {
						if a.doc != nil && a.doc.mindMap != nil {
							a.doc.mindMap.UnfoldAll()
						}
					})
				} else {
					cmd(i18n.T("思维导图：折叠分支"), "", func() {
						if a.doc != nil && a.doc.mindMap != nil {
							a.doc.mindMap.CollapseBranches()
						}
					})
				}
			}
		}
	}
	typewriter := i18n.T("开启打字机滚动")
	if a.prefs.Typewriter {
		typewriter = i18n.T("关闭打字机滚动")
	}
	cmd(typewriter, "", a.toggleTypewriter)
	dim := i18n.T("专注模式下不淡化其他段落")
	if a.prefs.NoDim {
		dim = i18n.T("专注模式下淡化其他段落")
	}
	cmd(dim, "", a.toggleDim)
	space := i18n.T("开启中英文自动加空格")
	if a.prefs.AutoSpace {
		space = i18n.T("关闭中英文自动加空格")
	}
	cmd(space, "", func() { a.prefs.AutoSpace = !a.prefs.AutoSpace; a.savePrefs() })
	autosave := i18n.T("关闭自动保存")
	if a.prefs.NoAutosave {
		autosave = i18n.T("开启自动保存")
	}
	cmd(autosave, "", a.toggleAutosave)
	if a.doc != nil && a.doc.loadErr == nil {
		cmd(i18n.T("立即保存"), a.keyLabel("save"), func() { a.flush() })
		if a.prefs.NoAutosave && a.doc.dirty() {
			danger(i18n.T("放弃未保存的修改"), "", a.discardCurrentEdits)
		}
	}
	cmd(i18n.T("外观设置"), "", func() { a.openSettings(tabAppearance) })
	ask := i18n.T("向当前空间提问")
	if a.qa.open {
		ask = i18n.T("关闭 OneBot")
	}
	cmd(ask, a.keyLabel("ask"), a.qa.toggleQA)
	cmd(i18n.T("OneBot：新对话"), "", func() { a.qa.setOneBotOpen(true); a.qa.clearQA() })
	cmd(i18n.T("OneBot 设置"), "", func() { a.openSettings(tabAI) })
	cmd(i18n.T("OneBot：修改选区"), "", func() { a.qa.beginOneBotEdit("selection") })
	cmd(i18n.T("OneBot：修改当前章节"), "", func() { a.qa.beginOneBotEdit("section") })
	cmd(i18n.T("OneBot：修改整篇文档"), "", func() { a.qa.beginOneBotEdit("document") })
	cmd(i18n.T("知识卡片"), "", a.knowledge.showLibrary)
	if d := a.doc; d != nil && d.space != nil && !d.space.IsExternal() && d.loadErr == nil && (vault.IsMarkdown(d.rel) || d.isPDF()) && !d.source {
		cmd(i18n.T("新建知识卡片"), "", func() { a.knowledge.excerpt(d) })
		if vault.IsMarkdown(d.rel) {
			cmd(i18n.T("行内批注"), "", func() { a.knowledge.showComments(d) })
		}
	}
	cmd(i18n.T("书签"), a.keyLabel("bookmarks"), a.bookmarks.openBookmarks)
	cmd(i18n.T("本地 Agent 接入设置…"), "", func() { a.openSettings(tabAgents) })
	cmd(i18n.T("安装本地 Agent Skill"), "", a.installAgentSkillsAction)
	cmd(i18n.T("浏览全部命令"), ">", func() { a.openPalette(); a.palette.query = ">" })
	cmd(i18n.T("按标签浏览"), "#", func() { a.openPalette(); a.palette.query = "#" })
	if len(a.state.Spaces) > 1 {
		cmd(i18n.T("下一个空间"), a.keyLabel("next-space"), func() { a.stepSpace(1) })
		cmd(i18n.T("上一个空间"), a.keyLabel("prev-space"), func() { a.stepSpace(-1) })
	}
	cmd(i18n.T("设置"), a.keyLabel("settings"), func() { a.openSettings(tabGeneral) })
	cmd(i18n.T("键盘快捷键"), "", func() { a.openSettings(tabShortcuts) })
	cmd(i18n.T("关于 FreeFolio"), "", func() { a.openSettings(tabAbout) })
	cmd(i18n.T("新手教程"), "", a.startTour)
	cmd(i18n.T("检查更新"), "", a.updates.checkForUpdates)
	if n := a.updates.updateNotice(); n != nil && n.Kind == update.Ready {
		cmd(i18n.T("重新启动以安装更新"), "", a.updates.installUpdate)
	}
	auto := i18n.T("关闭自动更新")
	if a.prefs.NoAutoUpdate {
		auto = i18n.T("开启自动更新")
	}
	cmd(auto, "", a.updates.toggleAutoUpdate)
	cmd(i18n.T("刷新文档列表"), "", a.refreshTree)
	if a.canGo(-1) {
		cmd(i18n.T("后退"), "⌘[", func() { a.goHistory(-1) })
	}
	if a.canGo(1) {
		cmd(i18n.T("前进"), "⌘]", func() { a.goHistory(1) })
	}
	if a.doc != nil {
		rel := a.doc.rel
		sp := a.doc.space
		if sp.IsExternal() {
			cmd(i18n.T("从外部空间移除"), "", func() { a.forgetExternal(sp, rel) })
		}
		fav := i18n.T("添加到收藏")
		if a.state.IsFavorite(sp.ID, rel) {
			fav = i18n.T("从收藏中移除")
		}
		cmd(fav, "", func() { a.toggleFavorite(sp, rel) })
		pin := i18n.T("置顶文档")
		if sp.IsPinned(rel) {
			pin = i18n.T("取消置顶文档")
		}
		cmd(pin, "", func() { a.togglePin(sp, rel) })
		if d := a.bookmarks.bookmarkable(); d != nil {
			mark := i18n.T("添加书签")
			if a.bookmarks.caretMarked(d) {
				mark = i18n.T("移除书签")
			}
			cmd(mark, a.keyLabel("bookmark"), a.bookmarks.toggleBookmarkAtCaret)
			cmd(i18n.T("上一个书签"), a.keyLabel("prev-bookmark"), func() { a.bookmarks.stepBookmark(-1) })
			cmd(i18n.T("下一个书签"), a.keyLabel("next-bookmark"), func() { a.bookmarks.stepBookmark(1) })
		}
		if inPins(sp, rel) {
			cmd(i18n.T("关闭并保持置顶"), "", func() { a.closeOpen(sp, rel) })
		}
		switch {
		case a.doc.conflict:
			urgentCmd(i18n.T("保留我的修改"), "", a.keepMine)
			danger(i18n.T("使用磁盘上的版本（放弃我的修改）"), "⌘R", a.useDisk)
		case a.doc.missing:
			urgentCmd(i18n.T("重新保存到原位置"), "", a.keepMine)
			danger(i18n.T("放弃修改并关闭"), "", a.useDisk)
		}
		formatDoc := a.doc.srcFile != nil || a.doc.converted
		if a.doc.isPDF() {
			a.pdfActions(cmd)
		} else if a.doc.isMDZ() {
			mdzDoc := a.doc
			if mdzDoc.mdz.hasActivePage() {
				cmd(i18n.T("在文档中查找…"), a.keyLabel("find"), func() {
					if ed := mdzDoc.mdz.activeEditor(); ed != nil {
						ed.OpenFind(false)
					}
				})
				if len(mdzDoc.mdz.pages) > 1 {
					railLabel := i18n.T("MDZip：展开包内文件")
					if mdzDoc.mdz.sidebarOpen {
						railLabel = i18n.T("MDZip：收起包内文件")
					}
					cmd(railLabel, "", func() { mdzDoc.mdz.sidebarOpen = !mdzDoc.mdz.sidebarOpen })
					cmd(i18n.T("MDZip：上一页"), "", func() { mdzDoc.mdz.stepPage(-1) })
					cmd(i18n.T("MDZip：下一页"), "", func() { mdzDoc.mdz.stepPage(1) })
				}
			}
			if mdzDoc.mdz.archive != nil && len(mdzDoc.mdz.pages) > 0 {
				cmd(i18n.T("MDZip：解包另存为文档"), "", func() { a.mdzFiles.unpackMDZAsDocument(mdzDoc) })
			}
		} else if a.doc.isDatabase() {
			dbDoc := a.doc
			cmd(i18n.T("导出 CSV 文件"), "", func() { _, _ = a.databases.exportDatabaseCSV(dbDoc) })
			if !sp.IsExternal() {
				cmd(i18n.T("向当前数据库导入 CSV…"), "", func() { a.databases.pickAndImportCSV(dbDoc) })
				cmd(i18n.T("新建记录"), "", func() {
					if rec, err := dbDoc.dbView.Store.CreateRecord(i18n.T("无标题"), nil, ""); err == nil && rec != nil {
						dbDoc.dbDirtySnapshot = true
						a.refreshTree()
						a.refreshSearch()
					}
				})
				cmd(i18n.T("撤销"), "⌘Z", func() {
					if paths, ok := dbDoc.dbView.Store.Undo(); ok {
						a.databases.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, paths)
					}
				})
				cmd(i18n.T("重做"), "⇧⌘Z", func() {
					if paths, ok := dbDoc.dbView.Store.Redo(); ok {
						a.databases.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, paths)
					}
				})
			}
		} else if formatDoc {
			a.formatActions(cmd)
		} else {
			mode := i18n.T("Markdown 源码")
			if a.doc.source {
				mode = i18n.T("返回富文本编辑")
			}
			cmd(mode, a.keyLabel("source"), a.toggleSource)
			cmd(i18n.T("版本历史"), a.keyLabel("history"), a.versions.show)
			cmd(i18n.T("导出 PDF"), a.keyLabel("export-pdf"), a.pdfExports.exportPDF)
			cmd(i18n.T("打印"), "", a.pdfExports.printDoc)
		}
		cmd(i18n.T("重命名文档"), "", func() { a.renameIn(sp, rel) })
		// Only a registered space is a copy source; the file browser's
		// locations are not one.
		if a.state.Get(sp.ID) == sp {
			cmd(i18n.T("复制当前文档"), "", func() { a.clipboard.copyEntries(sp, []string{rel}) })
			if !sp.IsExternal() {
				cmd(i18n.T("创建当前文档副本"), "", func() { a.clipboard.duplicateEntry(sp, rel) })
			}
		}
		if formatDoc && a.doc.loadErr == nil && !a.doc.boardLoading {
			a.editorActions(cmd)
		}
		if !a.doc.isPDF() && !formatDoc && !a.doc.isMDZ() && !a.doc.isDatabase() {
			if a.doc.loadErr == nil && !a.doc.source {
				a.editorActions(cmd)
			}
			cmd(i18n.T("导出 Markdown 文件"), "", a.exportMarkdown)
			cmd(i18n.T("将当前文档存为模板"), "", a.saveAsTemplate)
			cmd(i18n.T("导出 HTML 网页"), "", a.exportHTML)
			cmd(i18n.T("导出 MDZip (.mdz)"), "", a.mdzFiles.exportMDZ)
		}
		cmd(i18n.T("在新窗口中打开当前文档"), "", func() { a.openInWindow(sp, rel) })
		cmd(i18n.T("在文件管理器中显示文档"), a.keyLabel("reveal-file"), func() { a.revealIn(sp, rel) })
	}
	cmd(i18n.T("自定义写作工具栏"), "", func() { a.palette.open = false; a.writing.open = true })
	cmd(i18n.T("附件素材库"), "", func() { a.palette.open = false; a.assetBrowser.show() })
	cmd(i18n.T("全部任务"), "", func() { a.palette.open = false; a.tasks.show(false) })
	cmd(i18n.T("每日回顾"), "", func() { a.palette.open = false; a.tasks.show(true) })
	cmd(i18n.T("导入 AI 对话"), "", func() { a.palette.open = false; a.chatArchive.show() })
	cmd(i18n.T("音频转写"), "", func() { a.palette.open = false; a.transcription.open = true })
	if a.exports.eligible(a.doc) {
		cmd(i18n.T("导出 Word 文档"), "", func() { a.exports.start(a.doc, "docx") })
		cmd(i18n.T("导出长图片"), "", func() { a.exports.start(a.doc, "png") })
	}
	for _, opt := range []struct {
		value, label string
	}{
		{"", "外观模式：跟随系统"},
		{"light", "外观模式：浅色"},
		{"dark", "外观模式：深色"},
	} {
		if a.prefs != nil && a.prefs.Appearance == opt.value {
			continue
		}
		mode := opt.value
		searchCmd(i18n.T(opt.label), "", func() {
			a.prefs.Appearance = mode
			a.savePrefs()
		})
	}
	for _, tab := range settingsTabs() {
		switch tab.id {
		case tabGeneral, tabAppearance, tabAI, tabShortcuts, tabAbout, tabAgents:
			continue
		}
		id := tab.id
		searchCmd(i18n.T("设置：")+tab.label, "", func() { a.openSettings(id) })
	}
	return out
}

// results lists recent documents and commands when the query is empty.
// Document searches group title and body matches by space, active space first.
func (a *App) results() []action {
	q := a.palette.query
	if a.palette.bookmarks {
		return a.bookmarks.bookmarkResults(q)
	}
	key := a.paletteKey()
	if a.palette.cacheValid && a.palette.cacheKey == key {
		return a.palette.cached
	}
	out := a.computeResults()
	a.palette.cacheKey = key
	a.palette.cached = out
	a.palette.cacheValid = true
	return out
}

func (a *App) paletteKey() paletteCacheKey {
	p := &a.palette
	k := paletteCacheKey{
		query:           p.query,
		matchField:      p.matchField,
		scopeSpace:      p.scopeSpace,
		scopeDir:        p.scopeDir,
		recentFirst:     p.recentFirst,
		includeExcluded: p.includeExcluded,
		folders:         p.folders,
		pane:            p.pane,
		treeGen:         a.treeGen,
		liveRev:         a.liveSearchRevision(),
		cacheGen:        p.cacheGen,
		spacesLen:       len(a.state.Spaces),
		recentDocsLen:   len(a.state.Recent),
		recentCmdsLen:   len(a.prefs.RecentCommands),
		lang:            a.prefs.Language,
		fileMode:        a.files != nil,
		folderPathsLen:  len(p.folderPaths),
		searchBusy:      a.search.busy,
		picksLen:        len(a.picks),
	}
	if a.prefs != nil {
		k.appearance = a.prefs.Appearance
		k.noteListHidden = a.prefs.NoteListHidden
		k.noteListCompact = a.prefs.NoteListCompact
	}
	if sp := a.state.ActiveSpace(); sp != nil {
		k.spaceID = sp.ID
	}
	if a.doc != nil && a.doc.space != nil {
		k.doc = place{a.doc.space.ID, a.doc.rel}
		k.docReadOnly = a.doc.ed != nil && a.doc.ed.ReadOnly
		k.docSource = a.doc.source
		k.docSaveErr = a.doc.saveErr != nil
		k.docConflict = a.doc.conflict
		k.docMissing = a.doc.missing
	}
	if len(a.state.Recent) > 0 {
		r := a.state.Recent[0]
		k.recentFirstDoc = place{r.Space, r.Path}
	}
	if len(a.prefs.RecentCommands) > 0 {
		k.recentFirstCmd = a.prefs.RecentCommands[0]
	}
	return k
}

func (a *App) computeResults() []action {
	q := a.palette.query
	if a.palette.folders {
		return a.folderJumpResults(q)
	}
	if strings.TrimSpace(q) == "" {
		return a.idleResults()
	}
	if cmdQuery, cmdMode := paletteCommandQuery(q); cmdMode && a.palette.pane == nil {
		all := a.actions()
		if cmdQuery == "" {
			var out []action
			seen := map[string]bool{}
			for _, act := range all {
				if act.kind == i18n.T("命令") && act.urgent {
					out = append(out, act)
					seen[act.title] = true
				}
			}
			for _, title := range a.prefs.RecentCommands {
				for _, act := range all {
					if act.kind == i18n.T("命令") && act.title == title && !act.danger && !seen[act.title] {
						act.hint = strings.TrimPrefix(act.hint+i18n.T(" · 最近使用"), " · ")
						out = append(out, act)
						seen[act.title] = true
						break
					}
				}
			}
			for _, act := range all {
				if act.kind == i18n.T("命令") && !seen[act.title] {
					out = append(out, act)
				}
			}
			return out
		}
		type scored struct {
			action
			score int
		}
		var ms []scored
		for _, act := range all {
			if act.kind != i18n.T("命令") {
				continue
			}
			s, ok := fuzzy.Score(cmdQuery, act.title)
			if !ok {
				continue
			}
			if act.kind == i18n.T("命令") && slices.Contains(a.prefs.RecentCommands, act.title) {
				s += recentBonus
			}
			ms = append(ms, scored{act, s})
		}
		slices.SortStableFunc(ms, func(x, y scored) int { return y.score - x.score })
		out := make([]action, 0, len(ms))
		for _, m := range ms {
			out = append(out, m.action)
		}
		return out
	}
	if strings.HasPrefix(strings.TrimSpace(q), "#") {
		return a.filterSearchResults(a.links.tagResults(q))
	}
	type scored struct {
		action
		score int
	}
	var ms []scored
	if a.palette.matchField != "body" {
		for _, act := range a.actions() {
			var s int
			var ok bool
			if act.kind == i18n.T("文档") {
				s, ok = fuzzy.ScoreWithHint(q, act.title, act.hint)
			} else {
				s, ok = fuzzy.Score(q, act.title)
			}
			if !ok {
				continue
			}
			if act.kind == i18n.T("命令") && slices.Contains(a.prefs.RecentCommands, act.title) {
				s += recentBonus // a command used lately before its peers
			}
			ms = append(ms, scored{act, s})
		}
	}
	slices.SortStableFunc(ms, func(x, y scored) int { return y.score - x.score })
	var hits []search.Hit
	if a.palette.matchField != "title" {
		hits = a.textHits(q)
	}
	out := make([]action, 0, len(ms)+len(hits))
	named := map[place]bool{}
	for _, m := range ms {
		out = append(out, m.action)
		if m.kind == i18n.T("文档") {
			named[m.doc] = true
		}
	}
	query := q
	for _, h := range hits {
		p := place{h.Space, h.Path}
		if named[p] {
			continue // already listed by its name
		}
		hint := a.docHint(h.Space, h.Path)
		if h.Count > 1 {
			hint = strings.TrimPrefix(hint+fmt.Sprintf(i18n.T(" · %d 处"), h.Count), " · ")
		}
		id, rel, term := h.Space, h.Path, h.Term
		out = append(out, action{kind: i18n.T("内容"), title: vault.Title(rel), hint: hint, doc: p,
			snippet: h.Snippet, match: h.Match, findTerm: term, run: func() { a.openAtTextTerm(id, rel, query, term) }})
	}
	return a.filterSearchResults(out)
}

// groupSearchResults puts the active space first, keeping the other spaces
// and folders in first-match order. Commands and tag suggestions follow.
func groupSearchResults(results []action, activeSpace string) []action {
	type folders struct {
		order []string
		items map[string][]action
	}
	spaces := map[string]*folders{}
	var order []string
	var other []action
	for _, act := range results {
		if act.doc.rel == "" {
			other = append(other, act)
			continue
		}
		f := spaces[act.doc.space]
		if f == nil {
			f = &folders{items: map[string][]action{}}
			spaces[act.doc.space] = f
			if act.doc.space == activeSpace {
				order = slices.Insert(order, 0, act.doc.space)
			} else {
				order = append(order, act.doc.space)
			}
		}
		dir := path.Dir(act.doc.rel)
		if _, ok := f.items[dir]; !ok {
			f.order = append(f.order, dir)
		}
		f.items[dir] = append(f.items[dir], act)
	}
	out := make([]action, 0, len(results))
	for _, id := range order {
		f := spaces[id]
		for _, dir := range f.order {
			out = append(out, f.items[dir]...)
		}
	}
	return append(out, other...)
}

// recentBonus lifts the commands used lately in the bar's matches, and
// recentCommands is how many it remembers.
const (
	recentBonus    = 12
	recentCommands = 5
)

// rememberCommand keeps title as the command used last.
func (a *App) rememberCommand(title string) {
	list := slices.DeleteFunc(slices.Clone(a.prefs.RecentCommands), func(s string) bool { return s == title })
	list = append([]string{title}, list...)
	a.prefs.RecentCommands = list[:min(len(list), recentCommands)]
	a.savePrefs()
}

// recentLimit is how many documents last shown the idle bar lists.
const recentLimit = 4

// idleResults are the bar's results before anything is typed: the
// documents last shown, then commands, then the rest of the documents.
func (a *App) idleResults() []action {
	var out []action
	all := a.actions()
	seen := map[string]bool{}
	// Context-critical actions (save retry, conflict resolution, active multi-select)
	// float to the top so the user does not have to hunt for them.
	for _, act := range all {
		if act.urgent && !seen[act.title] {
			out = append(out, act)
			seen[act.title] = true
		}
	}
	for _, p := range a.recentPlaces(recentLimit, "") {
		id, rel := p.space, p.rel
		out = append(out, action{kind: i18n.T("最近"), title: vault.Title(rel), hint: a.docHint(id, rel), doc: p,
			run: func() { a.openAnywhere(id, rel) }})
	}
	// The commands used last come first.
	for _, title := range a.prefs.RecentCommands {
		for _, act := range all {
			if act.kind == i18n.T("命令") && act.title == title && !act.danger && !seen[act.title] {
				act.hint = strings.TrimPrefix(act.hint+i18n.T(" · 最近使用"), " · ")
				out = append(out, act)
				seen[title] = true
				break
			}
		}
	}
	for _, act := range all {
		if act.kind == i18n.T("命令") && !act.searchOnly && !seen[act.title] {
			out = append(out, act)
			seen[act.title] = true
		}
	}
	for _, act := range all {
		if act.kind != i18n.T("命令") {
			out = append(out, act)
		}
	}
	return out[:min(len(out), paletteIdleLimit)]
}

// paletteView is the command bar, over the dimmed window.
func (a *App) paletteView(c *ui.Context) {
	p := &a.palette
	if !p.open {
		return
	}
	t := c.Theme()
	winW, winH := c.Size()
	width := min(float32(840), winW-80)
	resultHeight := max(float32(80), winH-160)
	showFooter := winH >= 460
	if showFooter {
		resultHeight -= 28
	}
	var top float32
	var bounds ui.Rect
	if p.pane != nil && p.pane.bounds.W > 0 {
		bounds = p.pane.bounds
		width = min(width, max(float32(280), bounds.W-64))
		top = max(24, min(bounds.Y+46, winH-260))
		// The split picker is anchored below its toolbar instead of centered.
		// Reserve space below that anchor for the input, padding and window edge.
		resultHeight = min(resultHeight, max(80, winH-top-120))
	}
	panel, _ := floatingModal(c, "palette", &p.open, &p.popup, func(_, panel ui.Element, drag func(string, func()), pin func(string)) {
		panel.Background(chrome.Panel(t.Dark)).Radius(dialogRadius).Padding(12).Border(1, t.Border)
		if bounds.W > 0 {
			panel.Absolute().Left(min(max(20, bounds.X+(bounds.W-width-40)/2), winW-width-60)).Top(top)
		}
		res := a.results()
		_, cmdMode := paletteCommandQuery(p.query)
		// TextInput can change query later in this frame; headings must describe
		// the result snapshot, not the next query's yet-unbuilt groups.
		grouped := strings.TrimSpace(p.query) != "" && !p.bookmarks && !cmdMode
		if p.query != p.lastQuery {
			p.lastQuery, p.index, p.confirm, p.reveal = p.query, 0, "", true
		}
		if panel.OverlayShortcut(0, ui.KeyDown) || c.Shortcut(ui.Ctrl, ui.KeyN) {
			p.index++
			p.reveal = true
		}
		if panel.OverlayShortcut(0, ui.KeyUp) || c.Shortcut(ui.Ctrl, ui.KeyP) {
			p.index--
			p.reveal = true
		}
		if panel.OverlayShortcut(0, ui.KeyPageDown) {
			p.index += 8
			p.reveal = true
		}
		if panel.OverlayShortcut(0, ui.KeyPageUp) {
			p.index -= 8
			p.reveal = true
		}
		p.index = max(0, min(p.index, len(res)-1))
		run := func(act action) {
			a.runPaletteAction(act)
		}
		placeholder := i18n.T("搜索文档、内容或执行命令")
		if p.pane != nil {
			placeholder = i18n.T("选择分屏文档")
		}
		if p.folders {
			placeholder = i18n.T("搜索文件夹")
		}
		if p.bookmarks {
			placeholder = i18n.T("搜索书签")
		}
		ui.Column(c).Width(width).Gap(12).Children(func() {
			var input ui.Element
			head := ui.Row(c.Key("search-head")).Padding(2, 12).Gap(10).Radius(panelRadius).Background(chrome.Well(t.Dark)).AlignItems(ui.Center).Cursor(ui.CursorGrab)
			if dx, dy, held := head.Dragged(); held {
				head.Cursor(ui.CursorGrabbing)
				if dx != 0 || dy != 0 {
					p.popup.dx += dx
					p.popup.dy += dy
				}
			}
			head.Children(func() {
				ui.Icon(c, iconSearch).FontSize(16).TextColor(t.TextMuted)
				input = ui.TextInputBase(c.Key("query"), &p.query).Placeholder(placeholder).
					AutoFocus().Label(i18n.T("命令栏")).FontSize(14).Height(36).Grow(1).MinWidth(0)
				pin("palette-pin")
			})
			if !p.folders && !p.bookmarks && p.pane == nil && !cmdMode {
				a.searchFiltersView(c)
			}
			if p.folders {
				ui.Row(c).Padding(0, 16).Children(func() {
					chrome.InlineSwitch(c.Key("collapse-others"), &p.collapseOthers, i18n.T("跳转时收起其他目录"))
				})
			}
			trimmed := strings.TrimSpace(p.query)
			canQuickCreate := len(res) == 0 && trimmed != "" && !p.folders && !p.bookmarks && p.pane == nil &&
				!cmdMode && !strings.HasPrefix(trimmed, "#") &&
				a.state.ActiveSpace() != nil && !a.state.ActiveSpace().IsExternal()
			if input.Submitted() {
				if len(res) > 0 {
					run(res[p.index])
					return
				}
				if canQuickCreate {
					p.open = false
					a.newDocWithTitle(a.creationDir(), trimmed)
					return
				}
			}
			if len(res) == 0 {
				empty := i18n.T("没有匹配的结果")
				switch {
				case p.bookmarks && len(a.bookmarks.listedBookmarks().Bookmarks) == 0:
					empty = i18n.T("还没有书签 · 按 ") + a.bookmarks.firstKey("bookmark") + i18n.T(" 标记当前段落")
				case p.bookmarks:
					empty = i18n.T("没有匹配的书签")
				}
				hasFilters := !p.folders && !p.bookmarks && p.pane == nil && !cmdMode &&
					(p.matchField != "" || p.scopeSpace != "" || p.scopeDir != "" || p.includeExcluded)
				ui.Column(c).Padding(16, 20).Gap(12).Children(func() {
					ui.Text(c, empty).TextColor(t.TextMuted)
					if hasFilters || canQuickCreate {
						ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
							if canQuickCreate {
								if chrome.PrimaryButton(c.Key("palette-quick-create"), fmt.Sprintf(i18n.T("新建文档「%s」"), trimmed)).Clicked() {
									p.open = false
									a.newDocWithTitle(a.creationDir(), trimmed)
								}
							}
							if hasFilters {
								if chrome.Button(c.Key("palette-clear-filters"), i18n.T("清除筛选")).Clicked() {
									p.matchField, p.scopeSpace, p.scopeDir, p.includeExcluded = "", "", "", false
									p.index = 0
								}
							}
						})
					}
				})
				return
			}
			// Bound the viewport, not the results; keep the input visible while
			// the user scrolls through long document searches.
			ui.Scroll(c.Key("palette-results")).Role(ui.RoleListBox).Label(i18n.T("搜索结果")).MaxHeight(resultHeight).MinHeight(0).Padding(4, scrollbarGutter+chrome.ChoiceGap, 4, 8).Gap(chrome.ChoiceGap).Children(func() {
				duplicates := make(map[[5]string]int)
				lastSpace, lastFolder := "", ""
				for i, act := range res {
					if grouped && act.doc.rel != "" {
						dir := path.Dir(act.doc.rel)
						sp := a.state.Get(act.doc.space)
						if sp != nil && sp.IsExternal() {
							dir = filepath.Dir(sp.ExternalFiles[act.doc.rel])
						}
						if act.doc.space != lastSpace {
							name := act.doc.space
							if sp != nil {
								name = sp.Name
							}
							topPad := float32(20)
							if i == 0 {
								topPad = 8
							}
							tooltipIfTruncated(ui.Text(c.Key("space:"+act.doc.space), name).FontSize(13).FontWeight(600).Padding(topPad, 12, 4, 12).TextColor(t.Text).SingleLine(), name)
							lastSpace, lastFolder = act.doc.space, ""
						}
						if dir != lastFolder {
							label := dir
							if label == "." {
								label = i18n.T("空间根目录")
							}
							ui.Row(c.Key("folder:"+act.doc.space+":"+dir)).Gap(8).Padding(8, 12, 4, 12).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, iconFolder).FontSize(14).TextColor(t.TextMuted)
								tooltipIfTruncated(ui.Text(c, label).FontSize(13).TextColor(t.TextMuted).SingleLine().MinWidth(0).Shrink(1), label)
							})
							lastFolder = dir
						}
					}
					key := [5]string{act.kind, act.title, act.hint, act.doc.space, act.doc.rel}
					if mark := act.bookmark; mark != nil {
						key = [5]string{act.kind, mark.Space, mark.Path, mark.Block}
					}
					ordinal := duplicates[key]
					duplicates[key]++
					rowKey := struct {
						identity [5]string
						ordinal  int
					}{key, ordinal}
					row := ui.Row(c.Key(rowKey)).Gap(10).Padding(8, 12).Radius(controlRadius).AlignItems(ui.Center).Cursor(ui.CursorPointer).Role(ui.RoleOption).AccessSelected(i == p.index).Label(act.title)
					hint := act.hint
					if grouped && act.doc.rel != "" {
						hint = ""
					}
					if act.hint != "" && (hint == "" || row.Truncated()) {
						row.Tooltip(act.hint)
					}
					confirming := act.danger && p.confirm == act.title
					if confirming {
						row.Background(t.Danger.Alpha(0.14))
					} else if i == p.index {
						row.Background(navigationFill(t))
					} else if i != p.index && row.Hovered() {
						row.Background(t.Text.Alpha(0.06))
					}
					if i == p.index && p.reveal {
						row.ScrollIntoView()
					}
					if act.bookmark != nil && a.bookmarks.bookmarkRow(c, row, act) {
						continue
					}
					row.Children(func() {
						// The kind shows as a glyph, not a word, and is named for
						// assistive technology.
						iconInk := t.TextMuted
						if i == p.index {
							iconInk = t.Accent
						}
						if act.danger {
							iconInk = t.Danger
						}
						hintInk := t.TextMuted
						if act.faded {
							row.TextColor(t.Text.Alpha(.55))
							iconInk, hintInk = iconInk.Alpha(.55), hintInk.Alpha(.55)
						}
						ui.Icon(c, paletteKindIcon(act.kind)).FontSize(14).TextColor(iconInk).Shrink(0).Label(act.kind)
						if act.snippet == "" {
							title := ui.Text(c, act.title).FontSize(13).FontWeight(500).Grow(1).SingleLine().MinWidth(0)
							if act.danger {
								title.TextColor(t.Danger)
							}
							if confirming {
								ui.Text(c, i18n.T("再按一次确认，此操作无法撤销")).FontSize(12).TextColor(t.Danger).NoWrap()
								return
							}
							if hint != "" {
								ui.Text(c, hint).FontSize(12).TextColor(hintInk).SingleLine().Shrink(1).MinWidth(0)
							}
							return
						}
						// A text hit: the name over the line it was found on, the
						// match marked as the find box marks it.
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
								ui.Text(c, act.title).FontSize(13).FontWeight(500).Grow(1).SingleLine().MinWidth(0)
								if hint != "" {
									ui.Text(c, hint).FontSize(12).TextColor(hintInk).SingleLine().Shrink(1).MinWidth(0)
								}
							})
							s, m := act.snippet, act.match
							ui.RichText(c,
								ui.Span{Text: s[:m[0]]},
								ui.Span{Text: s[m[0]:m[1]], Color: t.Text, Weight: 600, Background: searchMark(t), Radius: 3},
								ui.Span{Text: s[m[1]:]},
							).FontSize(13).TextColor(t.TextMuted).SingleLine().MinWidth(0)
						})
					})
					if row.Clicked() {
						run(act)
						return
					}
				}
			})
			p.reveal = false
			if showFooter {
				hintText := i18n.T("↑↓ 选择 · Enter 执行 · > 仅命令 · # 标签 · Esc 关闭")
				switch {
				case cmdMode:
					hintText = i18n.T("仅显示命令 · ↑↓ 选择 · Enter 执行 · Esc 关闭")
				case p.folders || p.bookmarks || p.pane != nil:
					hintText = i18n.T("↑↓ 选择 · Enter 打开 · Esc 关闭")
				}
				ui.Row(c.Key("search-keys")).Padding(4, 16).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, hintText).FontSize(12).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
					if p.query != "" {
						ui.Text(c, fmt.Sprintf(i18n.T("%d 个结果"), len(res))).FontSize(12).TextColor(t.TextMuted).NoWrap().Shrink(0)
					}
				})
			}
		})
	})
	_ = panel
}

// paletteKindIcon is the glyph standing for a result's kind.
func paletteKindIcon(kind string) *ui.SVG {
	switch kind {
	case i18n.T("文件夹"):
		return iconFolder
	case i18n.T("命令"):
		return iconCommand
	case i18n.T("空间"):
		return iconFolder
	case i18n.T("内容"):
		return iconSearch
	case i18n.T("最近"):
		return iconHistory
	}
	return iconFile
}

// editorActions exposes Markdown operations without permanent formatting UI.
func (a *App) editorActions(cmd func(string, string, func())) {
	ed := a.doc.ed
	after := func(run func()) func() {
		return func() { run(); ed.RequestFocus = true }
	}
	if !ed.Locked {
		lock := i18n.T("锁定文档（只读）")
		if ed.ReadOnly {
			lock = i18n.T("解锁文档")
		}
		cmd(lock, "", func() { a.doc.toggleLock(a.prefs, a.savePrefs) })
	}
	cmd(i18n.T("阅读设置"), "", func() { a.openSettings(tabAppearance) })
	cmd(i18n.T("跳转脚注 / 返回正文"), "", func() { ed.FollowFootnote() })
	cmd(i18n.T("查找"), a.keyLabel("find"), func() { ed.OpenFind(false) })
	if ed.ReadOnly {
		return
	}
	cmd(i18n.T("查找和替换"), a.keyLabel("replace"), func() { ed.OpenFind(true) })
	for _, n := range []int{500, 1000, 2000, 3000, 5000} {
		cmd(fmt.Sprintf(i18n.T("字数目标：%d 字"), n), "", after(func() { ed.SetGoal(n) }))
	}
	if ed.Doc.Goal > 0 {
		cmd(i18n.T("移除字数目标"), "", after(func() { ed.SetGoal(0) }))
	}
	cmd(i18n.T("插入双链"), "[[", after(ed.StartWikiLink))
	cmd(i18n.T("插入公式"), "", after(ed.InsertMath))
	cmd(i18n.T("插入行内公式"), "", after(ed.InsertInlineMath))
	cmd(i18n.T("插入流程图"), "", after(ed.InsertMermaidFlowchart))
	cmd(i18n.T("插入时序图"), "", after(ed.InsertMermaidSequence))
	cmd(i18n.T("插入雷达图"), "", after(ed.InsertMermaidRadar))
	cmd(i18n.T("插入看板图"), "", after(ed.InsertMermaidKanban))
	cmd(i18n.T("插入数据包位图"), "", after(ed.InsertMermaidPacket))
	cmd(i18n.T("插入状态图"), "", after(ed.InsertMermaidState))
	cmd(i18n.T("插入脚注"), "", after(ed.InsertFootnote))
	cmd(i18n.T("上标"), "", after(func() { ed.SetScript("sup") }))
	cmd(i18n.T("下标"), "", after(func() { ed.SetScript("sub") }))
	cmd(i18n.T("键盘按键"), "", after(func() { ed.Wrap("<kbd>") }))
	if ed.Doc.Icon == "" {
		cmd(i18n.T("添加页面图标"), "", ed.EditPageIcon)
	} else {
		cmd(i18n.T("更换页面图标"), "", ed.EditPageIcon)
		cmd(i18n.T("移除页面图标"), "", after(func() { ed.Engine.SetPageIcon("") }))
	}
	if ed.Doc.Cover == "" {
		cmd(i18n.T("添加封面"), "", ed.EditCover)
	} else {
		cmd(i18n.T("更换封面"), "", ed.EditCover)
		cmd(i18n.T("移除封面"), "", after(func() { ed.Engine.SetCover("") }))
	}
	hasDB := false
	if a.doc != nil {
		store, _, _, _ := a.databases.owningDatabaseFor(a.doc)
		hasDB = store != nil
	}
	if !hasDB {
		if strings.TrimSpace(ed.Doc.Frontmatter) == "" {
			cmd(i18n.T("添加元数据"), "", ed.EditFrontmatter)
		} else {
			cmd(i18n.T("编辑元数据"), "", ed.EditFrontmatter)
			cmd(i18n.T("移除元数据"), "", after(func() { ed.Engine.SetFrontmatter("") }))
		}
	}
	numberHeadings := i18n.T("开启标题编号")
	if ed.Doc.HeadingNumbering {
		numberHeadings = i18n.T("关闭标题编号")
	}
	cmd(numberHeadings, "", after(func() { ed.SetHeadingNumbering(!ed.Doc.HeadingNumbering) }))
	numberLists := i18n.T("开启列表多级编号")
	if ed.Doc.ListNumbering {
		numberLists = i18n.T("关闭列表多级编号")
	}
	cmd(numberLists, "", after(func() { ed.SetListNumbering(!ed.Doc.ListNumbering) }))
	cmd(i18n.T("插入时间线图"), "", after(ed.InsertMermaidTimeline))
	cmd(i18n.T("章节上移"), "", after(func() { ed.MoveSectionAtCaret(-1) }))
	cmd(i18n.T("章节下移"), "", after(func() { ed.MoveSectionAtCaret(1) }))
	cmd(i18n.T("折叠/展开当前块"), "", after(ed.ToggleFoldAtCaret))
	cmd(i18n.T("全部展开"), "", after(ed.UnfoldAll))
	cmd(i18n.T("合并选中的单元格"), "", after(ed.MergeSelectedCells))
	cmd(i18n.T("拆分单元格"), "", after(ed.SplitCaretCell))
	cmd(i18n.T("撤销"), "⌘Z", after(ed.Undo))
	cmd(i18n.T("重做"), "⇧⌘Z", after(ed.Redo))
	cmd(i18n.T("加粗"), a.keyLabel("bold"), after(func() { ed.Wrap("**") }))
	cmd(i18n.T("斜体"), a.keyLabel("italic"), after(func() { ed.Wrap("*") }))
	cmd(i18n.T("删除线"), a.keyLabel("strike"), after(func() { ed.Wrap("~~") }))
	cmd(i18n.T("行内代码"), a.keyLabel("code"), after(func() { ed.Wrap("`") }))
	for _, item := range []struct{ name, prefix string }{
		{i18n.T("正文"), ""}, {i18n.T("一级标题"), "# "}, {i18n.T("二级标题"), "## "}, {i18n.T("三级标题"), "### "},
		{i18n.T("四级标题"), "#### "}, {i18n.T("五级标题"), "##### "}, {i18n.T("六级标题"), "###### "},
		{i18n.T("引用"), "> "}, {i18n.T("无序列表"), "- "}, {i18n.T("有序列表"), "1. "}, {i18n.T("任务列表"), "- [ ] "},
	} {
		cmd(i18n.T("转换为")+item.name, "", after(func() { ed.Prefix(item.prefix) }))
	}
	cmd(i18n.T("在下方新建段落"), a.keyLabel("newline"), after(func() { ed.Engine.Insert(model.NewBlock("paragraph", "")) }))
	cmd(i18n.T("插入链接"), "", ed.EditLink)
	cmd(i18n.T("下划线"), a.keyLabel("underline"), after(func() { ed.Wrap("_") }))
	cmd(i18n.T("清除样式"), a.keyLabel("clear-format"), after(ed.ClearFormatting))
	cmd(i18n.T("插入表格"), "", after(func() { ed.Engine.Insert(model.Table(3, 3)) }))
	cmd(i18n.T("插入双栏"), "", after(func() { ed.Engine.Insert(model.Columns()) }))
	cmd(i18n.T("插入折叠块"), "", after(func() { ed.InsertToggle() }))
	for _, item := range []struct{ name, kind string }{{i18n.T("插入代码块"), "code"}, {i18n.T("插入高亮块"), "callout"}, {i18n.T("插入分隔线"), "rule"}} {
		cmd(item.name, "", after(func() { ed.Engine.Insert(model.NewBlock(item.kind, "")) }))
	}
	for _, item := range []struct{ name, align string }{{i18n.T("左对齐"), "left"}, {i18n.T("居中对齐"), "center"}, {i18n.T("右对齐"), "right"}} {
		cmd(item.name, "", after(func() { ed.Engine.Align(item.align) }))
	}
	for _, tone := range model.CalloutColors {
		cmd(i18n.T("高亮块颜色：")+editor.CalloutName(tone), "", after(func() { ed.Engine.SetColor("", tone) }))
	}
	for _, name := range model.Annotations {
		cmd(i18n.T("手绘标注：")+i18n.T(editor.AnnotationNames[name]), "", after(func() { ed.Annotate(name, "") }))
	}
	cmd(i18n.T("移除手绘标注"), "", after(func() { ed.Annotate("", "") }))
	cmd(i18n.T("增加表格行"), "", after(func() { ed.Engine.ResizeTable(true, 1) }))
	cmd(i18n.T("表格按当前列升序排序"), "", after(func() {
		if !ed.SortCaretColumn(false) {
			a.notify("光标不在可排序的表格里（需要表头以下至少两行，且没有合并单元格）")
		}
	}))
	cmd(i18n.T("表格按当前列降序排序"), "", after(func() {
		if !ed.SortCaretColumn(true) {
			a.notify("光标不在可排序的表格里（需要表头以下至少两行，且没有合并单元格）")
		}
	}))
	cmd(i18n.T("将剪贴板粘贴为表格"), "", after(func() {
		if !ed.PasteAsTable() {
			a.notify("剪贴板里没有可以转换为表格的文字（用制表符、逗号或分号分隔，至少两行两列）")
		}
	}))
	cmd(i18n.T("增加表格列"), "", after(func() { ed.Engine.ResizeTable(false, 1) }))
	cmd(i18n.T("删除表格末行"), "", after(func() { ed.Engine.ResizeTable(true, -1) }))
	cmd(i18n.T("删除表格末列"), "", after(func() { ed.Engine.ResizeTable(false, -1) }))
	for _, item := range []struct {
		name  string
		delta int
	}{{i18n.T("上移内容块"), -1}, {i18n.T("下移内容块"), 1}} {
		cmd(item.name, "", after(func() {
			id := ed.Engine.LeafAt(ed.Caret).Owner
			for i, b := range ed.Doc.Blocks {
				if b.ID == id {
					ed.Engine.MoveBlock(id, i+item.delta)
					break
				}
			}
		}))
	}
	cmd(i18n.T("选择当前内容块"), "Esc", after(func() { ed.SelectCaretBlock() }))
	cmd(i18n.T("选择全部内容块"), "", after(func() { ed.SelectAllBlocks() }))
	cmd(i18n.T("复制内容块"), "", after(func() { ed.Engine.Duplicate(ed.Engine.LeafAt(ed.Caret).Owner) }))
	cmd(i18n.T("删除内容块"), "", after(func() { ed.Engine.DeleteBlock(ed.Engine.LeafAt(ed.Caret).Owner) }))
	cmd(i18n.T("增加缩进"), "", after(func() { ed.Engine.Indent(1) }))
	cmd(i18n.T("减少缩进"), "", after(func() { ed.Engine.Indent(-1) }))
	cmd(i18n.T("插入图片"), "", a.pickImages)
	if d := a.doc; acceptsAttachments(d) {
		cmd(i18n.T("引用原位置的文件"), "", func() { a.attachments.pickFiles(d, false) })
		cmd(i18n.T("保存网络图片到本地"), "", func() { a.attachments.localizeRemotePictures(d) })
	}
	if b := ed.Engine.LeafAt(ed.Caret).Block; b.Kind == "code" && !editor.IsDiagramLanguage(b.Language) {
		cmd(i18n.T("代码块：切换自动换行"), "", after(func() { ed.ToggleCodeWrap(b.ID) }))
	}
	if b := ed.Engine.LeafAt(ed.Caret).Block; b.Kind == "image" {
		cmd(i18n.T("裁剪图片"), "", func() { ed.OpenCropper(b.ID) })
	}
}
