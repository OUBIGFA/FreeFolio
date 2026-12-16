package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Across the window the sidebar is a bar under the title bar or at the
// foot: the horizontal space bar sits centered with the sidebar + note list
// dropdown to its right (auto-expanding on hover and resizing in width and
// height), search moves to the right group, and the files/notes buttons are
// replaced by the sidebar dropdown.
func TestSidebarAcrossWindow(t *testing.T) {
	for _, edge := range []struct{ label, value string }{{"顶部", "top"}, {"底部", "bottom"}} {
		t.Run(edge.value, func(t *testing.T) {
			a, tt := newTestApp(t)
			other := a.state.Add("Other", t.TempDir())
			tt.SetSize(1400, 850)
			a.openSettings(tabAppearance)
			tt.Frame()
			if err := tt.Click(edge.label); err != nil {
				t.Fatal(err)
			}
			tt.Click("返回")
			settle(tt)
			if next, err := New(a.cfg); err != nil || next.prefs.SidebarEdge != edge.value {
				t.Fatalf("setting not kept: %v", err)
			}
			bar, ok := tt.Find("侧边栏工具栏")
			if !ok || edge.value == "top" && bar.Y > 120 || edge.value == "bottom" && bar.Y < 700 {
				t.Fatalf("bar at %+v", bar)
			}
			if _, ok := tt.Find("调整侧边栏宽度"); ok || tt.HasText("Journal") {
				t.Fatal("the side column stayed")
			}
			// Files and Notes dropdown buttons are removed on top/bottom bars.
			if slices.Contains(tt.Texts(), "文件") || slices.Contains(tt.Texts(), "笔记") {
				t.Fatalf("files/notes buttons should be removed from horizontal bar: %v", tt.Texts())
			}
			// Space bar is horizontal and centered; sidebar dropdown is to its right; search is on the right side.
			spaceRect, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("horizontal space bar missing")
			}
			sideBtn, ok := tt.Find("侧边栏")
			if !ok {
				t.Fatal("sidebar dropdown button missing")
			}
			searchRect, ok := tt.Find("搜索或打开文档")
			if !ok {
				t.Fatal("search button missing")
			}
			if sideBtn.X < spaceRect.X+spaceRect.W-1 {
				t.Fatalf("sidebar dropdown (%+v) should sit to the right of space bar (%+v)", sideBtn, spaceRect)
			}
			if searchRect.X < sideBtn.X+sideBtn.W-1 {
				t.Fatalf("search (%+v) should sit to the right of center controls (%+v)", searchRect, sideBtn)
			}
			if spaceRect.X < 180 || spaceRect.X+spaceRect.W > 1220 {
				t.Fatalf("space bar should be centered: %+v", spaceRect)
			}

			// Hovering the sidebar dropdown automatically expands the sidebar + note list panel.
			tt.Move(sideBtn.X+sideBtn.W/2, sideBtn.Y+sideBtn.H/2)
			settle(tt)
			if a.barMenu != "sidebar" || !tt.HasText("Journal") {
				t.Fatalf("hover did not auto-expand sidebar dropdown: menu=%q texts=%v", a.barMenu, tt.Texts())
			}
			if !tt.HasText("搜索当前列表") {
				t.Fatalf("note list did not appear alongside sidebar: %v", tt.Texts())
			}
			// Moving the pointer away closes the hover-opened dropdown after the leave delay.
			tt.Move(20, 400)
			tt.Frame()
			tt.Advance(barHoverLeaveDelay + 40*time.Millisecond)
			settle(tt)
			if a.barMenu != "" || tt.HasText("Journal") {
				t.Fatalf("hover dropdown did not close after pointer left: menu=%q", a.barMenu)
			}

			// Collapsing and re-expanding the note list inside the dropdown automatically adjusts its width and keeps it open.
			tt.Move(sideBtn.X+sideBtn.W/2, sideBtn.Y+sideBtn.H/2)
			settle(tt)
			if err := tt.Click("收起笔记列表"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if tt.HasText("搜索当前列表") || !a.prefs.NoteListHidden || a.barMenu != "sidebar" {
				t.Fatalf("note list did not collapse cleanly: hidden=%v menu=%q", a.prefs.NoteListHidden, a.barMenu)
			}
			if err := tt.Click("展开笔记列表"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !tt.HasText("搜索当前列表") || a.prefs.NoteListHidden {
				t.Fatal("note list did not re-expand inside dropdown")
			}
			// Height resizer grip is present and auto-height adapts when window resizes.
			gripTall, ok := tt.Find("调整下拉面板高度")
			if !ok {
				t.Fatal("dropdown height resizer missing")
			}
			tt.SetSize(1400, 620)
			settle(tt)
			gripShort, ok := tt.Find("调整下拉面板高度")
			if !ok {
				t.Fatal("dropdown height resizer missing after resize")
			}
			if edge.value == "top" && gripShort.Y >= gripTall.Y {
				t.Fatalf("top dropdown height did not auto-shrink with window: tall=%+v short=%+v", gripTall, gripShort)
			}
			tt.SetSize(1400, 850)
			settle(tt)

			// Escape closes it; clicking the sidebar button pins it open; clicking a note opens and closes it.
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			if tt.HasText("Journal") || a.barMenu != "" {
				t.Fatal("Escape left the dropdown open")
			}
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.barMenu != "sidebar" || !a.barMenuPinned || !tt.HasText("Journal") {
				t.Fatalf("click did not pin sidebar dropdown: menu=%q pinned=%v", a.barMenu, a.barMenuPinned)
			}
			if err := tt.Click("Ideas"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != "Journal/Ideas.md" || a.barMenu != "" {
				t.Fatalf("opening a note: doc %v, list %q", a.doc != nil && a.doc.rel != "", a.barMenu)
			}

			// Horizontal space bar switches spaces directly on click.
			if err := tt.Click("切换到 Other"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.state.ActiveSpace() != other {
				t.Fatal("horizontal space bar did not switch space")
			}

			tt.Click("收起侧边栏")
			settle(tt)
			if _, ok := tt.Find("侧边栏工具栏"); ok {
				t.Fatal("folded bar stayed")
			}
			if err := tt.Click("展开侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			tt.SetSize(700, 600)
			settle(tt)
			if _, ok := tt.Find("侧边栏工具栏"); !ok || a.folded() {
				t.Fatal("a narrow window folded the bar")
			}
		})
	}
}
