package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestPaletteCommandModeQuickCreateAndContextPriority(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	// Context awareness: when the active document failed to save, the retry
	// command floats to the very top of idle palette results.
	a.doc.saveErr = errors.New("disk full")
	a.openPalette()
	tt.Frame()
	res := a.results()
	if len(res) == 0 || res[0].title != "重试保存当前文档" {
		t.Fatalf("expected urgent save retry command first, got %+v", res[:min(3, len(res))])
	}
	a.doc.saveErr = nil

	// Command-only mode via ">" hides document search filters and reaches
	// settings tabs and appearance switches directly.
	a.palette.query = ">云端同步"
	tt.Frame()
	if !tt.HasText("仅显示命令 · ↑↓ 选择 · Enter 执行 · Esc 关闭") {
		t.Fatalf("command-only footer hint missing: %v", tt.Texts())
	}
	if tt.HasText("标题和正文") {
		t.Fatal("document search filters should be hidden in command-only mode")
	}
	foundCloudSync := false
	for _, act := range a.results() {
		if act.kind != "命令" {
			t.Fatalf("non-command result in > mode: %+v", act)
		}
		if act.title == "设置：云端同步" {
			foundCloudSync = true
		}
	}
	if !foundCloudSync {
		t.Fatalf("expected direct settings jump in > mode, got %+v", a.results())
	}

	// Full-width "＞" works identically.
	a.palette.query = "＞深色"
	tt.Frame()
	if len(a.results()) == 0 || a.results()[0].title != "外观模式：深色" {
		t.Fatalf("expected dark mode command for full-width prefix, got %+v", a.results())
	}

	// Intent-driven search-or-create when no document or command matches.
	a.palette.query = "2026 年度计划"
	tt.Frame()
	if !tt.HasText("新建文档「2026 年度计划」") {
		t.Fatalf("expected search-or-create button, got %v", tt.Texts())
	}
	if err := tt.Click("新建文档「2026 年度计划」"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.palette.open {
		t.Fatal("palette should close after quick-creating document")
	}
	if a.doc == nil || a.doc.rel != "2026 年度计划.md" {
		t.Fatalf("expected newly created doc to open, got %v", a.doc)
	}
	if got := a.doc.text(); !strings.Contains(got, "# 2026 年度计划") {
		t.Fatalf("expected heading seeded from query, got %q", got)
	}
}

func TestUndoOverConfirmationForReversibleAppActions(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	// 1. Un-favoriting offers undo and restores the favorite.
	sp := a.state.ActiveSpace()
	if !a.state.IsFavorite(sp.ID, "Welcome.md") {
		a.toggleFavorite(sp, "Welcome.md")
	}
	a.undos = nil
	a.toggleFavorite(sp, "Welcome.md")
	if a.state.IsFavorite(sp.ID, "Welcome.md") {
		t.Fatal("expected Welcome.md to be un-favorited")
	}
	if len(a.undos) != 1 || a.undos[0].Title != "已取消收藏" {
		t.Fatalf("expected favorite undo toast, got %+v", a.undos)
	}
	a.undos[0].OnAction()
	if !a.state.IsFavorite(sp.ID, "Welcome.md") {
		t.Fatal("undo did not restore favorite")
	}

	// 2. Clearing recents offers undo and restores recent history.
	a.prefs.ShowRecentDocuments = true
	a.open("Welcome.md")
	a.closeShownDoc()
	a.undos = nil
	tt.Frame()
	if err := tt.Click("清空最近打开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.recentPlaces(6, sp.ID)) != 0 {
		t.Fatal("expected recents to be cleared")
	}
	if !tt.HasText("已清空最近记录") {
		t.Fatalf("expected clear-recents undo toast to appear, got %v", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("expected undo action button on toast: %v", err)
	}
	tt.Frame()
	if len(a.recentPlaces(6, sp.ID)) == 0 {
		t.Fatal("undo did not restore recent documents")
	}

	// 3. Removing a bookmark offers undo and restores it.
	a.open("Welcome.md")
	a.bookmarks.toggleBookmarkAtCaret()
	if len(a.state.Bookmarks) != 1 {
		t.Fatalf("expected 1 bookmark, got %d", len(a.state.Bookmarks))
	}
	a.undos = nil
	a.bookmarks.toggleBookmarkAtCaret()
	if len(a.state.Bookmarks) != 0 {
		t.Fatal("expected bookmark to be removed")
	}
	if len(a.undos) != 1 || a.undos[0].Title != "已移除书签" {
		t.Fatalf("expected bookmark undo toast, got %+v", a.undos)
	}
	a.undos[0].OnAction()
	if len(a.state.Bookmarks) != 1 {
		t.Fatal("undo did not restore bookmark")
	}

	// 4. Removing a space offers undo and restores it.
	secondRoot := filepath.Join(t.TempDir(), "SecondSpace")
	second := a.state.Add("Second", secondRoot)
	a.undos = nil
	a.removeSpace(second.ID)
	if a.state.Get(second.ID) != nil {
		t.Fatal("expected space to be removed")
	}
	if len(a.undos) != 1 || a.undos[0].Title != "已移除空间" {
		t.Fatalf("expected remove-space undo toast, got %+v", a.undos)
	}
	a.undos[0].OnAction()
	if a.state.Get(second.ID) == nil {
		t.Fatal("undo did not restore removed space")
	}
}

func TestToolbarSaveStatusPillIsClickableAndDocumentErrorOffersRecovery(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	tt.Frame()

	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "X")
	tt.Frame()
	if !a.doc.dirty() || !tt.HasText("已修改") {
		t.Fatalf("expected dirty pill, dirty=%v texts=%v", a.doc.dirty(), tt.Texts())
	}
	if err := tt.Click("已修改"); err != nil {
		t.Fatalf("expected dirty pill to be clickable: %v", err)
	}
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("clicking dirty pill did not save the document")
	}

	// Load error state exposes direct recovery actions.
	a.doc.loadErr = errors.New("corrupted file")
	tt.Frame()
	for _, label := range []string{"重新载入", "在文件管理器中显示文档", "关闭文档"} {
		if !tt.HasText(label) {
			t.Fatalf("load error state missing recovery action %q", label)
		}
	}
}

func TestAutosaveHidesModifiedBadgeUntilManualOrError(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1280, 760)
	tt.Frame()

	// Main toolbar: autosave ON hides "已修改" while dirty, but still shows "保存失败".
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "X")
	tt.Frame()
	if !a.doc.dirty() || tt.HasText("已修改") {
		t.Fatalf("autosave ON should hide modified pill: dirty=%v texts=%v", a.doc.dirty(), tt.Texts())
	}
	a.doc.saveErr = errors.New("disk full")
	tt.Frame()
	if !tt.HasText("保存失败") {
		t.Fatalf("expected save failure pill with autosave ON, got %v", tt.Texts())
	}
	a.doc.saveErr = nil
	tt.Frame()
	if tt.HasText("保存失败") || tt.HasText("已修改") {
		t.Fatalf("unexpected status pill after clearing saveErr: %v", tt.Texts())
	}

	// Main toolbar: autosave OFF shows clickable "已修改" and clears it on click.
	a.prefs.NoAutosave = true
	tt.Frame()
	if !tt.HasText("已修改") {
		t.Fatalf("expected modified pill when autosave is OFF, got %v", tt.Texts())
	}
	if err := tt.Click("已修改"); err != nil {
		t.Fatalf("expected dirty pill to be clickable: %v", err)
	}
	tt.Frame()
	if a.doc.dirty() || tt.HasText("已修改") {
		t.Fatalf("clicking dirty pill did not clear state: dirty=%v texts=%v", a.doc.dirty(), tt.Texts())
	}

	// Split view: same behavior in paneToolbar, plus conflict precedence.
	a.prefs.NoAutosave = false
	a.addSplitPane()
	a.focusPane(0, false)
	tt.Frame()
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "Y")
	tt.Frame()
	if !a.doc.dirty() || tt.HasText("已修改") {
		t.Fatalf("split pane with autosave ON should hide modified label: dirty=%v texts=%v", a.doc.dirty(), tt.Texts())
	}
	a.doc.saveErr = errors.New("disk full")
	tt.Frame()
	if !tt.HasText("保存失败") {
		t.Fatalf("split pane missing save failure label: %v", tt.Texts())
	}
	a.doc.conflict = true
	tt.Frame()
	if !tt.HasText("文件冲突") {
		t.Fatalf("split pane missing conflict label: %v", tt.Texts())
	}
	a.doc.conflict = false
	a.doc.saveErr = nil
	a.prefs.NoAutosave = true
	tt.Frame()
	if !tt.HasText("已修改") {
		t.Fatalf("split pane missing modified label when autosave is OFF: %v", tt.Texts())
	}
}

func TestNavigationEmptyStatesFilterChipsAndShortcutsFilter(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)

	// Create an empty folder and select it in the note list.
	if _, err := vault.Mkdir(root(a), "", "EmptyDir"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.navigation.selectFolder("EmptyDir")
	settle(tt)
	if !tt.HasText("当前文件夹暂无笔记") || !tt.HasText("查看全部文件夹") {
		t.Fatalf("expected distinct empty-folder state, got %v", tt.Texts())
	}
	if err := tt.Click("查看全部文件夹"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.folder != "" {
		t.Fatalf("expected viewing all folders after click, got %q", a.navigation.folder)
	}

	// Active filter chip appears and clears on click.
	a.navigation.filter = "tagged"
	settle(tt)
	if err := tt.Click("清除筛选 有标签"); err != nil {
		t.Fatalf("expected active filter chip to be clickable: %v", err)
	}
	settle(tt)
	if a.navigation.filter != "" {
		t.Fatalf("expected filter chip click to clear filter, got %q", a.navigation.filter)
	}

	// Settings shortcuts progressive filter & layered Escape.
	a.openSettings(tabShortcuts)
	tt.Frame()
	if tt.HasText("仅显示已修改") {
		t.Fatal("modified-only checkbox should stay hidden when no shortcut is customized")
	}
	a.shortcutQuery = "专注"
	tt.Frame()
	if !tt.HasText("专注模式") || tt.HasText("导出 PDF") {
		t.Fatalf("shortcut filter did not narrow list: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.settingsOpen || a.shortcutQuery != "" {
		t.Fatalf("Escape should clear shortcut filter first: open=%v query=%q", a.settingsOpen, a.shortcutQuery)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("second Escape should close settings")
	}
}

func TestTaskPanelOptimisticToggleAndUndo(t *testing.T) {
	a, tt := newTestApp(t)
	if err := writeNative(root(a), "Tasks.md", "# Tasks\n\n- [ ] Ship UI polish\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.tasks.show(false)
	settle(tt)
	targetIdx := -1
	for i, item := range a.tasks.items {
		if item.Rel == "Tasks.md" && item.Item.Text == "Ship UI polish" {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 || a.tasks.items[targetIdx].Item.Checked {
		t.Fatalf("expected unchecked task from Tasks.md, got %+v", a.tasks.items)
	}

	a.undos = nil
	a.tasks.apply(a.tasks.items[targetIdx], a.tasks.items[targetIdx].Item.Metadata, true)
	// Optimistic update happens immediately before background rescan settles.
	if !a.tasks.items[targetIdx].Item.Checked {
		t.Fatal("expected task item to update optimistically")
	}
	if len(a.undos) != 1 || a.undos[0].Title != "已完成任务" {
		t.Fatalf("expected task undo toast, got %+v", a.undos)
	}
	// Trigger undo and verify both memory and Markdown file revert.
	a.undos[0].OnAction()
	settle(tt)
	got, err := vault.Read(root(a), "Tasks.md")
	if err != nil || !strings.Contains(got, "- [ ] Ship UI polish") {
		t.Fatalf("undo did not revert task on disk: err=%v content=%q", err, got)
	}
}

func TestSnapshotUIPrinciples(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render UI principles snapshots")
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		// 1. Command palette in ">" command mode.
		a, tt := newTestApp(t)
		tt.SetDark(dark)
		tt.SetSize(1280, 760)
		a.openPalette()
		a.palette.query = ">外观"
		settle(tt)
		savePNG(t, filepath.Join(dir, "palette-cmd-"+mode+".png"), tt)

		// 2. Command palette search-or-create empty state.
		a.palette.query = "2026 年度计划"
		settle(tt)
		savePNG(t, filepath.Join(dir, "palette-create-"+mode+".png"), tt)

		// 3. Note list active filter chip & empty folder state.
		a2, tt2 := newTestApp(t)
		tt2.SetDark(dark)
		tt2.SetSize(1440, 820)
		if _, err := vault.Mkdir(root(a2), "", "EmptyDir"); err != nil {
			t.Fatal(err)
		}
		a2.refreshTree()
		a2.navigation.selectFolder("EmptyDir")
		a2.navigation.filter = "tagged"
		settle(tt2)
		savePNG(t, filepath.Join(dir, "notelist-edge-"+mode+".png"), tt2)

		// 4. Settings shortcuts filter (normal + narrow 640x420).
		a3, tt3 := newTestApp(t)
		tt3.SetDark(dark)
		tt3.SetSize(1080, 720)
		a3.openSettings(tabShortcuts)
		a3.shortcutQuery = "专注"
		settle(tt3)
		savePNG(t, filepath.Join(dir, "shortcuts-filter-"+mode+".png"), tt3)
		if !dark {
			tt3.SetSize(640, 420)
			settle(tt3)
			savePNG(t, filepath.Join(dir, "shortcuts-filter-narrow.png"), tt3)
		}
	}
}
