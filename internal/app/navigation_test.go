package app

import (
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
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

func TestNavigationNoteListSupportsWideWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1800, 900)
	a.prefs.NoteListWidth = 800
	settle(tt)
	if a.navigation.width != 800 {
		t.Fatalf("wide note list width = %g, want 800", a.navigation.width)
	}
	a.prefs.NoteListWidth = 1200
	settle(tt)
	if a.navigation.width != noteListMaxWidth {
		t.Fatalf("clamped note list max = %g, want %d", a.navigation.width, noteListMaxWidth)
	}
	tt.SetSize(1300, 900)
	settle(tt)
	if got := a.navigation.width; got > 1300-a.sidebarW()-noteListMinDocumentWidth {
		t.Fatalf("note list width %g left less than 400 DIP for document", got)
	}
	if a.prefs.NoteListWidth != 1200 {
		t.Fatalf("temporary window clamp overwrote preferred width: %g", a.prefs.NoteListWidth)
	}
}

func TestNavigationNoteListCollapseByIconAndExpand(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	if !a.navigation.three {
		t.Fatal("expected 3-column mode on wide window")
	}
	if err := tt.Click("收起笔记列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.three || !a.prefs.NoteListHidden || a.navigation.listMode {
		t.Fatalf("did not collapse to 2 columns: three=%v hidden=%v listMode=%v", a.navigation.three, a.prefs.NoteListHidden, a.navigation.listMode)
	}
	if !tt.HasText("Welcome") {
		t.Fatal("collapsed 2-column sidebar did not restore full file tree")
	}
	saved, err := a.prefStore.Load()
	if err != nil || !saved.NoteListHidden {
		t.Fatalf("NoteListHidden not persisted: %+v, %v", saved, err)
	}
	if err := tt.Click("展开笔记列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.navigation.three || a.prefs.NoteListHidden {
		t.Fatalf("did not expand back to 3 columns: three=%v hidden=%v", a.navigation.three, a.prefs.NoteListHidden)
	}
}

func TestNavigationNoteListCollapseByDrag(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.prefs.NoteListWidth = 360
	settle(tt)
	edge, ok := tt.Find("调整笔记列表宽度")
	if !ok {
		t.Fatal("missing note list resizer")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	tt.Press(x, y)
	tt.Move(x+120, y)
	tt.Frame()
	tt.Move(x+250, y)
	tt.Frame()
	tt.Release(x+250, y)
	settle(tt)
	if a.navigation.three || !a.prefs.NoteListHidden {
		t.Fatalf("dragging past threshold did not collapse note list: three=%v hidden=%v", a.navigation.three, a.prefs.NoteListHidden)
	}
	if a.prefs.NoteListWidth != 360 {
		t.Fatalf("collapse by drag lost pre-drag width: %g", a.prefs.NoteListWidth)
	}
}

func TestNavigationResizersHideGrips(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	tt.Move(10, 10)
	settle(tt)
	if !a.navigation.three {
		t.Fatal("expected 3-column mode")
	}
	edge, ok := tt.Find("调整侧边栏宽度")
	if !ok {
		t.Fatal("missing sidebar resizer")
	}
	cx, cy := edge.X+edge.W/2, edge.Y+edge.H/2
	before := tt.Image().At(int(cx), int(cy))
	tt.Move(cx, cy)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if got := tt.Image().At(int(cx), int(cy)); got != before {
		t.Fatalf("sidebar resizer painted hover grip in 3-column mode: got %v, want %v", got, before)
	}
	beforeW := a.sidebarW()
	dragDelta := float32(40)
	if !a.prefs.SidebarLeft {
		dragDelta = -dragDelta
	}
	tt.Press(cx, cy)
	tt.Move(cx+dragDelta, cy)
	tt.Frame()
	tt.Release(cx+dragDelta, cy)
	settle(tt)
	if a.sidebarW() == beforeW {
		t.Fatalf("dragging sidebar resizer in 3-column mode did not resize sidebar (width stayed %g)", beforeW)
	}
	tt.Move(10, 10)
	settle(tt)
	listEdge, ok := tt.Find("调整笔记列表宽度")
	if !ok {
		t.Fatal("missing note list resizer")
	}
	lx, ly := listEdge.X+listEdge.W/2, listEdge.Y+listEdge.H/2
	beforeList := tt.Image().At(int(lx), int(ly))
	tt.Move(lx, ly)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if got := tt.Image().At(int(lx), int(ly)); got != beforeList {
		t.Errorf("note list resizer painted hover grip: got %v, want %v", got, beforeList)
	}
	a.prefs.NoteListHidden = true
	tt.Move(10, 10)
	settle(tt)
	edge2, ok := tt.Find("调整侧边栏宽度")
	if !ok {
		t.Fatal("missing sidebar resizer in 2-column mode")
	}
	cx2, cy2 := edge2.X+edge2.W/2, edge2.Y+edge2.H/2
	before2 := tt.Image().At(int(cx2), int(cy2))
	tt.Move(cx2, cy2)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if got := tt.Image().At(int(cx2), int(cy2)); got != before2 {
		t.Fatalf("sidebar resizer painted hover grip in 2-column mode: got %v, want %v", got, before2)
	}
}
