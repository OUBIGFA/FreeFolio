package app

import (
	"slices"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestFileModeSplitFocusAndRelease(t *testing.T) {
	a, tt := newTestApp(t)
	if !a.openSystemFile(externalFile(t, "First.md", "# First")) {
		t.Fatal("open file")
	}
	first := a.doc
	a.addSplitPane()
	settle(tt)
	r, ok := tt.Find("调整分屏 1 大小")
	if !ok {
		t.Fatal("missing divider")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x+90, y)
	tt.Frame()
	tt.Release(x+90, y)
	settle(tt)
	if a.splitResizing || a.split.dragPane != nil || a.split.panes[0].factor <= 0.5 {
		t.Fatal("file split did not finish resizing")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.Key1)
	settle(tt)
	if a.doc != first || a.split.active != 0 {
		t.Fatal("file split number shortcut did not focus the first pane")
	}
}

func TestFileModeBookmarkShortcutsStayInBrowser(t *testing.T) {
	a, tt := newTestApp(t)
	a.bookmarks.toggleBookmarkAtCaret()
	before := len(a.state.Bookmarks)
	if !a.openSystemFile(externalFile(t, "First.md", "# Start\n\nReturn here")) {
		t.Fatal("open file")
	}
	first := a.fileTabShown()
	focusDocument(a, tt)
	caretOn(a, a.doc.ed.Doc.Blocks[1].ID)
	tt.Key(ui.Cmd, ui.KeyD)
	if len(a.files.marks.Bookmarks) != 1 || a.doc.dirty() {
		t.Fatal("bookmark shortcut did not mark only the loose document")
	}
	if !a.openSystemFile(externalFile(t, "Second.md", "# Second")) {
		t.Fatal("open second file")
	}
	settle(tt)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	settle(tt)
	if !a.palette.bookmarks || !tt.HasText("Return here") || len(a.bookmarks.bookmarkResults("")) != 1 {
		t.Fatal("browser bookmark list must contain only file bookmarks")
	}
	zoom := a.zoom.pageZoom()
	tt.Key(ui.Cmd, ui.KeyEqual)
	if a.zoom.pageZoom() != zoom {
		t.Fatal("zoom shortcut passed through the bookmark list")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.files == nil || a.fileTabShown() != first || a.doc.ed.CaretBlock() != 1 {
		t.Fatal("bookmark did not return to the marked paragraph")
	}
	a.closeFileTab(first)
	if len(a.files.marks.Bookmarks) != 0 || len(a.state.Bookmarks) != before {
		t.Fatal("closed tab kept a bookmark or changed a space bookmark")
	}
}

// Going back to the spaces keeps the browser's tabs: the file-mode shortcut
// shows them again, the tab then shown at the place it was read to and with
// its lock, even when places are not remembered across launches; pressed in
// the browser, the same key goes back to the space.
func TestFileModeShortcutReturnsToTabs(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.Files.NoRememberPlace = true
	spaceDoc := a.doc
	for _, name := range []string{"甲.md", "乙.md", "丙.md"} {
		if !a.openSystemFile(externalFile(t, name, longNote())) {
			t.Fatal("open", name)
		}
	}
	order := slices.Clone(a.files.order)
	if !a.showFileTab(order[1]) {
		t.Fatal("show the middle tab")
	}
	settle(tt)
	a.doc.ed.ScrollToReadingBlock(120)
	a.doc.ed.SetReadOnly(true)
	settle(tt)
	block, _ := a.doc.ed.ReadingPlace()
	if block < 100 {
		t.Fatalf("test could not scroll the tab: block %d", block)
	}
	if err := tt.Click("返回空间"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.files != nil || a.doc != spaceDoc {
		t.Fatalf("not back in the space: files=%v doc=%v", a.files != nil, a.doc != nil)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	settle(tt)
	if a.files == nil || !slices.Equal(a.files.order, order) || a.fileTabShown() != order[1] {
		t.Fatalf("tabs not restored: %v shown %q", a.files != nil, a.fileTabShown())
	}
	if !a.doc.ed.ReadOnly {
		t.Error("the tab lost its lock")
	}
	if got, _ := a.doc.ed.ReadingPlace(); got != block {
		t.Errorf("tab reopened at block %d, left at %d", got, block)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	settle(tt)
	if a.files != nil || a.doc != spaceDoc {
		t.Fatal("the shortcut in the browser did not go back to the space")
	}
	// Where the browser shows "返回空间", the space shows the way back.
	if err := tt.Click("返回文件浏览"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.files == nil || a.fileTabShown() != order[1] {
		t.Fatalf("the button did not return to the tabs: shown %q", a.fileTabShown())
	}
	if err := tt.Click("返回空间"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	// A file opened from the system joins the kept tabs.
	if !a.openSystemFile(externalFile(t, "丁.md", "# 丁\n")) || len(a.files.order) != 4 {
		t.Fatalf("a newly opened file did not join the kept tabs: %v", a.files.order)
	}
}

func TestFileModeShortcutWithoutTabs(t *testing.T) {
	a, tt := newTestApp(t)
	doc := a.doc
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	if a.files != nil || a.doc != doc {
		t.Fatal("the shortcut left the space without tabs to return to")
	}
	if !tt.HasText("没有可返回的文件浏览标签页") {
		t.Fatalf("no notice: %v", tt.Texts())
	}
	// Closing the last tab leaves nothing to return to.
	a.prefs.Files.KeepOpen = true
	if !a.openSystemFile(externalFile(t, "孤.md", "# 孤\n")) {
		t.Fatal("open")
	}
	a.closeFileTab(a.fileTabShown())
	a.leaveFileMode()
	if a.filesAway != nil {
		t.Fatal("an empty browser was kept to return to")
	}
}

// The wheel over the title bar switches tabs, down to the right and around,
// unless turned off in the settings.
func TestFileTitleBarWheelSwitchesTabs(t *testing.T) {
	a, tt := newTestApp(t)
	for _, name := range []string{"一.md", "二.md", "三.md"} {
		if !a.openSystemFile(externalFile(t, name, "# "+name+"\n")) {
			t.Fatal("open", name)
		}
	}
	settle(tt)
	order := a.files.order
	tab, ok := tt.Find("一.md")
	if !ok {
		t.Fatalf("no tab: %v", tt.Texts())
	}
	x, y := tab.X+tab.W/2, tab.Y+tab.H/2
	tt.Wheel(x, y, 0, 40)
	settle(tt)
	if a.fileTabShown() != order[0] {
		t.Fatalf("wheel down from the last tab shows %q, want the first", a.fileTabShown())
	}
	tt.Wheel(x, y, 0, -40)
	settle(tt)
	if a.fileTabShown() != order[2] {
		t.Fatalf("wheel up from the first tab shows %q, want the last", a.fileTabShown())
	}
	// Anywhere on the bar, as over the space between the tabs and the tools.
	tt.Wheel(float32(tt.Image().Bounds().Dx())*3/4, y, 0, -40)
	settle(tt)
	if a.fileTabShown() != order[1] {
		t.Fatalf("wheel over the bar shows %q, want %q", a.fileTabShown(), order[1])
	}
	a.prefs.Files.NoWheelTabs = true
	tt.Wheel(x, y, 0, 40)
	settle(tt)
	if a.fileTabShown() != order[1] {
		t.Fatal("the wheel switched tabs with the option off")
	}
}
