package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestNavigationColumnsFollowAvailableRoom(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	if !tt.HasText("笔记列表") {
		t.Fatal("wide workspace has no third column")
	}
	a.navigation.query = "Ideas"
	settle(tt)
	selected := a.doc
	tt.SetSize(900, 700)
	settle(tt)
	if a.navigation.three {
		t.Fatal("narrow workspace kept third column")
	}
	if a.navigation.query != "Ideas" || a.doc != selected {
		t.Fatal("resize lost navigation state")
	}
	a.sidebarHidden = true
	settle(tt)
	if _, ok := tt.Find("展开侧边栏"); !ok {
		t.Fatal("collapsed navigation has no visible entry")
	}
}

func TestNavigationListSearchAndOpen(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	a.navigation.query = "Ideas"
	settle(tt)
	if len(a.navigation.items) != 1 || a.navigation.items[0].Path != "Journal/Ideas.md" {
		t.Fatalf("results %+v", a.navigation.items)
	}
	if _, ok := tt.Find("打开笔记 Ideas"); !ok {
		t.Fatal("missing list row")
	}
	tt.Click("打开笔记 Ideas")
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Journal/Ideas.md" {
		t.Fatal("list did not open selected note")
	}
	tt.Key(ui.Cmd, ui.KeyF)
}

func TestNavigationKeyboardKeepsListFocus(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	first := a.navigation.items[0]
	title := vault.Title(first.Path)
	if err := tt.Click("打开笔记 " + title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if len(a.navigation.items) < 2 || a.doc.rel != a.navigation.items[1].Path {
		t.Fatalf("arrow did not navigate list: %s", a.doc.rel)
	}
}
