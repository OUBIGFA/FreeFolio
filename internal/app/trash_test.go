package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestTrashPanelOpenCloseAndShortcuts(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)

	if _, ok := tt.Find("资料库"); ok {
		t.Fatal("removed library button should not exist")
	}
	if err := tt.Click("最近删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.trashView.open || !tt.HasText("这里什么都没有") {
		t.Fatalf("button did not open recently deleted: open=%v texts=%q", a.trashView.open, tt.Texts())
	}
	if !tt.Focused("搜索最近删除") {
		t.Fatal("recently deleted search field was not focused on open")
	}
	// Escape closes recently deleted even while its search input holds focus.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.trashView.open {
		t.Fatal("Escape left recently deleted open")
	}
	// Cmd+Shift+L toggles recently deleted open and the back button closes it.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	settle(tt)
	if !a.trashView.open {
		t.Fatal("shortcut did not open recently deleted")
	}
	if err := tt.Click("关闭最近删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.trashView.open {
		t.Fatal("close button left recently deleted open")
	}
	// Recently deleted also opens over a folded sidebar.
	a.toggleSidebar()
	settle(tt)
	if err := tt.Click("最近删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.trashView.open || !tt.HasText("这里什么都没有") {
		t.Fatalf("folded rail button did not open recently deleted: open=%v", a.trashView.open)
	}
}

func TestTrashPanelSearchForgetAndRestore(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.trashFile = os.RemoveAll
	a.trash("Journal/Ideas.md")
	a.trash("Welcome.md")
	a.trashView.openTrash()
	settle(tt)
	if !tt.HasText("Ideas") || !tt.HasText("Welcome") {
		t.Fatalf("deleted items missing: %q", tt.Texts())
	}
	a.trashView.query = "idea"
	tt.Frame()
	if _, ok := tt.Find("恢复 Ideas.md"); !ok {
		t.Fatalf("query filter hid matching item: %q", tt.Texts())
	}
	if _, ok := tt.Find("恢复 Welcome.md"); ok {
		t.Fatalf("query filter failed: %q", tt.Texts())
	}
	a.trashView.query = "zzz"
	tt.Frame()
	if !tt.HasText("没有符合搜索的项目") {
		t.Fatalf("missing empty search hint: %q", tt.Texts())
	}
	a.trashView.query = ""
	tt.Frame()
	if err := tt.Click("从列表移除 Ideas.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("恢复 Ideas.md"); ok || !a.trashView.open {
		t.Fatalf("forget did not remove item cleanly: open=%v texts=%q", a.trashView.open, tt.Texts())
	}
	if err := tt.Click("恢复 Welcome.md"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.trashView.open || a.doc == nil || a.doc.rel != "Welcome.md" {
		t.Fatalf("restore failed: open=%v doc=%+v", a.trashView.open, a.doc)
	}
}

func TestTrashPanelSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render recently deleted")
	for _, side := range []struct {
		name string
		left bool
	}{{"right", false}, {"left", true}} {
		t.Run(side.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetTitleBar(windowsTitleBar)
			tt.SetSize(1280, 820)
			a.prefs.SidebarLeft = side.left
			a.trashFile = os.RemoveAll
			a.trash("Journal/Ideas.md")
			a.trashView.openTrash()
			settle(tt)
			savePNG(t, filepath.Join(dir, "trash-panel-"+side.name+".png"), tt)
		})
	}
}
