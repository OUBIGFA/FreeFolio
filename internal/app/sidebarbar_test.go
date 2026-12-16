package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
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
			// Space bar is horizontal and centered; sidebar dropdown sits directly to the left of search.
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
			if gap := searchRect.X - (sideBtn.X + sideBtn.W); gap < -1 || gap > 16 {
				t.Fatalf("sidebar dropdown (%+v) should sit directly left of search (%+v), got gap %g", sideBtn, searchRect, gap)
			}
			if _, ok := tt.Find("最近删除"); !ok {
				t.Fatal("recently deleted button missing from horizontal bar")
			}
			if _, ok := tt.Find("资料库"); ok {
				t.Fatal("removed library button should not appear in horizontal bar")
			}
			if diff := math.Abs(float64(spaceRect.X + spaceRect.W/2 - 700)); diff > 2 {
				t.Fatalf("space bar should center on full window (700): rect=%+v center=%g", spaceRect, spaceRect.X+spaceRect.W/2)
			}
			// Collapse button through common entries sit directly to the left of the space bar.
			collapseRect, ok := tt.Find("收起侧边栏")
			if !ok {
				t.Fatal("collapse sidebar button missing")
			}
			commonRect, ok := tt.Find("常用入口")
			if !ok {
				t.Fatal("common entries button missing")
			}
			if collapseRect.X >= commonRect.X || commonRect.X+commonRect.W > spaceRect.X+1 {
				t.Fatalf("expected collapse (%+v) .. common entries (%+v) left of space bar (%+v)", collapseRect, commonRect, spaceRect)
			}
			if gap := spaceRect.X - (commonRect.X + commonRect.W); gap > 16 {
				t.Fatalf("common entries (%+v) should sit adjacent to space bar (%+v), got gap %g", commonRect, spaceRect, gap)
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

func TestSidebarAcrossWindowFullWidthWithOneBotAndSplit(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetTitleBar(windowsTitleBar)
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			settle(tt)

			barClosed, ok := tt.Find("侧边栏工具栏")
			if !ok {
				t.Fatal("sidebar bar missing")
			}
			spacesClosed, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing")
			}

			// Opening OneBot must not squeeze the horizontal sidebar bar.
			a.qa.open = true
			settle(tt)
			barOpen, ok := tt.Find("侧边栏工具栏")
			if !ok {
				t.Fatal("sidebar bar missing with OneBot open")
			}
			spacesOpen, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing with OneBot open")
			}
			if barOpen.W < 1400-24 || math.Abs(float64(barOpen.W-barClosed.W)) > 1 {
				t.Fatalf("OneBot squeezed horizontal sidebar bar: closed=%+v open=%+v", barClosed, barOpen)
			}
			if math.Abs(float64(spacesOpen.W-spacesClosed.W)) > 1 || math.Abs(float64(spacesOpen.X-spacesClosed.X)) > 1 {
				t.Fatalf("OneBot shifted or resized space bar: closed=%+v open=%+v", spacesClosed, spacesOpen)
			}
			if diff := math.Abs(float64(spacesOpen.X + spacesOpen.W/2 - 700)); diff > 2 {
				t.Fatalf("space bar lost window center with OneBot open: %+v", spacesOpen)
			}
			qaClose, ok := tt.Find("关闭 OneBot")
			if !ok {
				t.Fatal("OneBot header missing")
			}
			if edge == "top" {
				if barOpen.Y < windowsTitleBar.Height-1 {
					t.Fatalf("top bar overlapped title bar: %+v", barOpen)
				}
				if qaClose.Y < barOpen.Y+barOpen.H-1 {
					t.Fatalf("OneBot header (%+v) should sit below top sidebar bar (%+v)", qaClose, barOpen)
				}
			} else {
				if barOpen.Y+barOpen.H < 850-16 {
					t.Fatalf("bottom bar should sit at window foot: %+v", barOpen)
				}
				if qaClose.Y >= barOpen.Y {
					t.Fatalf("OneBot header (%+v) should sit above bottom sidebar bar (%+v)", qaClose, barOpen)
				}
			}

			// Split view + OneBot keeps the bar full width and clear of window caption buttons.
			a.addSplitPane()
			settle(tt)
			barSplit, ok := tt.Find("侧边栏工具栏")
			if !ok {
				t.Fatal("sidebar bar missing in split view")
			}
			if barSplit.W < 1400-24 {
				t.Fatalf("split view squeezed horizontal sidebar bar: %+v", barSplit)
			}
			if edge == "top" && barSplit.Y < windowsTitleBar.Height-1 {
				t.Fatalf("top bar overlapped title bar in split view: %+v", barSplit)
			}
		})
	}
}

func TestSidebarAcrossWindowSpaceBarAdaptiveWidthAndOverflow(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			a.state.Add("Space 2", t.TempDir())
			settle(tt)

			rect2, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing with 2 spaces")
			}
			if _, hasPicker := tt.Find("全部空间"); hasPicker {
				t.Fatal("overflow menu should not appear when 2 spaces fit")
			}

			// 8 spaces should widen the space bar and show all spaces without an overflow dropdown.
			for i := 3; i <= 8; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			settle(tt)
			rect8, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing with 8 spaces")
			}
			if rect8.W <= rect2.W+180 {
				t.Fatalf("space bar did not widen for 8 spaces: w2=%g w8=%g", rect2.W, rect8.W)
			}
			if _, hasPicker := tt.Find("全部空间"); hasPicker {
				t.Fatalf("overflow menu should not appear when all 8 spaces fit: rect=%+v", rect8)
			}
			if _, ok := tt.Find("切换到 Space 8"); !ok {
				t.Fatal("Space 8 icon missing from space bar")
			}

			// 12 spaces still fit on a 1400-wide bar and keep widening without a dropdown.
			for i := 9; i <= 12; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			settle(tt)
			rect12, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing with 12 spaces")
			}
			if rect12.W <= rect8.W+100 {
				t.Fatalf("space bar did not widen further for 12 spaces: w8=%g w12=%g", rect8.W, rect12.W)
			}
			if _, hasPicker := tt.Find("全部空间"); hasPicker {
				t.Fatalf("overflow menu should not appear when all 12 spaces fit: rect=%+v", rect12)
			}

			// Narrowing the window until 12 spaces cannot fit triggers the overflow dropdown.
			tt.SetSize(860, 850)
			settle(tt)
			if _, hasPicker := tt.Find("全部空间"); !hasPicker {
				t.Fatal("overflow menu should appear when spaces exceed available width")
			}
			if err := tt.Click("全部空间"); err != nil {
				t.Fatalf("failed to open overflow space menu: %v", err)
			}
			settle(tt)
			if !tt.HasText("Space 12") {
				t.Fatal("overflow space menu did not list all spaces")
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)

			// Widening back hides the overflow dropdown again.
			tt.SetSize(1400, 850)
			settle(tt)
			if _, hasPicker := tt.Find("全部空间"); hasPicker {
				t.Fatal("overflow menu stayed after window widened enough to fit all spaces")
			}

			// Many spaces on a 1400-wide window genuinely overflow and show the dropdown.
			for i := 13; i <= 24; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			settle(tt)
			barRect, _ := tt.Find("侧边栏工具栏")
			rect24, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing with 24 spaces")
			}
			if _, hasPicker := tt.Find("全部空间"); !hasPicker {
				t.Fatal("overflow menu should appear when 24 spaces do not fit")
			}
			if rect24.X+rect24.W > barRect.X+barRect.W {
				t.Fatalf("space bar overflowed toolbar: spaces=%+v bar=%+v", rect24, barRect)
			}

			// On an ultrawide screen, all 24 spaces fit directly without an overflow menu.
			tt.SetSize(2560, 1080)
			settle(tt)
			rectUltra, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing on ultrawide screen")
			}
			if diff := math.Abs(float64(rectUltra.X + rectUltra.W/2 - 1280)); diff > 2 {
				t.Fatalf("space bar should center on ultrawide window (1280): rect=%+v center=%g", rectUltra, rectUltra.X+rectUltra.W/2)
			}
			if _, hasPicker := tt.Find("全部空间"); hasPicker {
				t.Fatal("overflow menu should not appear on an ultrawide screen when all 24 spaces fit")
			}
			if _, ok := tt.Find("切换到 Space 24"); !ok {
				t.Fatal("Space 24 icon missing on ultrawide screen")
			}
		})
	}
}

func TestSidebarAcrossWindowDropdownSpaceBar(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			otherRoot := t.TempDir()
			if err := os.WriteFile(filepath.Join(otherRoot, "OtherNote.md"), []byte("# Other\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			other := a.state.Add("Other", otherRoot)
			settle(tt)

			// Open the sidebar dropdown by hovering its button.
			sideBtn, ok := tt.Find("侧边栏")
			if !ok {
				t.Fatal("sidebar dropdown trigger missing")
			}
			tt.Move(sideBtn.X+sideBtn.W/2, sideBtn.Y+sideBtn.H/2)
			settle(tt)
			dialog, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
			if !ok || dialog.Bounds.W <= 0 || dialog.Bounds.H <= 0 {
				t.Fatalf("sidebar dropdown dialog missing: %+v", dialog)
			}
			panelRect := dialog.Bounds
			inPanel := func(r ui.Rect) bool {
				return r.W > 0 && r.H > 0 &&
					r.X >= panelRect.X-1 && r.X+r.W <= panelRect.X+panelRect.W+1 &&
					r.Y >= panelRect.Y-1 && r.Y+r.H <= panelRect.Y+panelRect.H+1
			}
			findInPanel := func(name string) (ui.Rect, bool) {
				for _, info := range tt.AccessAll() {
					if info.Name == name && inPanel(info.Bounds) {
						return info.Bounds, true
					}
				}
				return ui.Rect{}, false
			}

			// The dropdown carries a bottom space bar with space buttons and "+".
			otherBtn, ok := findInPanel("切换到 Other")
			if !ok {
				t.Fatalf("dropdown space bar button missing inside panel %+v", panelRect)
			}
			addBtn, ok := findInPanel("新建空间")
			if !ok {
				t.Fatalf("dropdown add-space button missing inside panel %+v", panelRect)
			}
			if otherBtn.Y < panelRect.Y+panelRect.H-80 || addBtn.Y < panelRect.Y+panelRect.H-80 {
				t.Fatalf("dropdown space bar should sit near panel foot %+v: other=%+v add=%+v", panelRect, otherBtn, addBtn)
			}

			// Clicking another space inside the dropdown switches space and keeps the dropdown open.
			tt.ClickAt(otherBtn.X+otherBtn.W/2, otherBtn.Y+otherBtn.H/2)
			settle(tt)
			if a.state.ActiveSpace() != other {
				t.Fatalf("dropdown space bar did not switch to Other: active=%v", a.state.ActiveSpace())
			}
			if a.barMenu != "sidebar" || !tt.HasText("OtherNote") {
				t.Fatalf("dropdown should stay open showing the new space: menu=%q texts=%v", a.barMenu, tt.Texts())
			}

			// Opening a note from the newly switched space closes the dropdown as usual.
			if err := tt.Click("OtherNote"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != "OtherNote.md" || a.barMenu != "" {
				t.Fatalf("opening note after dropdown space switch: doc=%v menu=%q", a.doc, a.barMenu)
			}

			// With 8 spaces on a 1400px window, the horizontal toolbar fits all spaces
			// while the narrower dropdown space bar independently overflows and scrolls.
			for i := 3; i <= 8; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			settle(tt)
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			dialog, ok = tt.AccessByRole(ui.RoleDialog, "侧边栏")
			if !ok {
				t.Fatal("pinned sidebar dropdown missing")
			}
			panelRect = dialog.Bounds
			pickerRect, ok := findInPanel("全部空间")
			if !ok {
				t.Fatalf("dropdown space bar should show overflow picker for 8 spaces inside %+v", panelRect)
			}
			barRect, _ := tt.Find("侧边栏工具栏")
			for _, info := range tt.AccessAll() {
				if info.Name == "全部空间" && info.Bounds.Y >= barRect.Y-1 && info.Bounds.Y+info.Bounds.H <= barRect.Y+barRect.H+1 {
					t.Fatalf("horizontal toolbar space bar should still fit 8 spaces without picker: %+v", info.Bounds)
				}
			}

			// Scrolling the dropdown space bar persists independently from the toolbar bar's fits reset.
			a.barSpaceScroll.X = 48
			settle(tt)
			if a.barSpaceScroll.X == 0 {
				t.Fatal("horizontal toolbar reset dropdown space bar scroll offset")
			}

			// Switching space via the dropdown's overflow picker keeps the dropdown open.
			tt.ClickAt(pickerRect.X+pickerRect.W/2, pickerRect.Y+pickerRect.H/2)
			settle(tt)
			if err := tt.ChooseMenuItem("Space 8"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.state.ActiveSpace() == nil || a.state.ActiveSpace().Name != "Space 8" {
				t.Fatalf("overflow picker did not switch to Space 8: %v", a.state.ActiveSpace())
			}
			if a.barMenu != "sidebar" {
				t.Fatalf("dropdown closed after switching via overflow picker: menu=%q", a.barMenu)
			}
		})
	}
}

func TestSidebarAcrossWindowSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect horizontal sidebar layouts")
	setup := func(t *testing.T, edge string, spaces int, width, height int, onebot, split, openDropdown, hideList bool) (*App, *ui.Tester) {
		t.Helper()
		a, tt := newTestApp(t)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetTitleBar(windowsTitleBar)
		tt.SetSize(width, height)
		a.prefs.SidebarEdge = edge
		a.prefs.NoteListHidden = hideList
		for i := 2; i <= spaces; i++ {
			a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
		}
		a.qa.open = onebot
		if split {
			a.addSplitPane()
		}
		settle(tt)
		if openDropdown {
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		return a, tt
	}
	cases := []struct {
		name         string
		edge         string
		spaces       int
		w, h         int
		onebot       bool
		split        bool
		openDropdown bool
		hideList     bool
	}{
		{"top-onebot-8spaces", "top", 8, 1400, 850, true, false, false, false},
		{"bottom-onebot-8spaces", "bottom", 8, 1400, 850, true, false, false, false},
		{"top-overflow-22spaces", "top", 22, 1400, 850, true, false, false, false},
		{"top-split-onebot", "top", 6, 1400, 850, true, true, false, false},
		{"top-narrow-8spaces", "top", 8, 760, 620, false, false, false, false},
		{"top-dropdown-3spaces", "top", 3, 1400, 850, false, false, true, false},
		{"bottom-dropdown-8spaces", "bottom", 8, 1400, 850, false, false, true, false},
		{"top-dropdown-collapsed-list", "top", 4, 1400, 850, false, false, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, tt := setup(t, tc.edge, tc.spaces, tc.w, tc.h, tc.onebot, tc.split, tc.openDropdown, tc.hideList)
			savePNG(t, filepath.Join(dir, "sidebar-bar-"+tc.name+".png"), tt)
		})
	}
}
