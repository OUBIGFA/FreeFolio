package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestSidebarPositionWhilePeeking(t *testing.T) {
	a, tt := titleBarTestApp(t, "folded", 1200, windowsTitleBar)
	a.prefs.SidebarWidth = sidebarMin
	a.prefs.SidebarLeft = false
	tt.Move(1197, 400)
	settle(tt)
	dock, ok := tt.Find("停靠侧边栏")
	if !ok {
		t.Fatal("missing floating sidebar")
	}
	var menu ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "侧边栏位置" && info.Bounds.Y == dock.Y {
			menu = info.Bounds
		}
	}
	if menu.W < 28 || menu.Y < windowsTitleBar.Height && menu.X+menu.W > 1200-windowsTitleBar.Right {
		t.Fatalf("position menu overlaps the caption buttons: %+v", menu)
	}
	tt.ClickAt(menu.X+menu.W/2, menu.Y+menu.H/2)
	if err := tt.ChooseMenuItem("顶部"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.peek || a.folded() || !a.sidebarBarVisible(false) {
		t.Fatal("choosing the top bar did not dismiss the peek")
	}
}

func TestSidebarPositionMenu(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.prefs.SidebarWidth = sidebarMin
	a.prefs.SidebarLeft = true
	doc := a.doc
	choose := func(current, next string) {
		t.Helper()
		settle(tt)
		b, ok := tt.AccessByRole(ui.RoleMenuButton, "侧边栏位置")
		if !ok || b.Bounds.W < 28 || b.Bounds.H < 28 {
			t.Fatalf("position menu clipped: %+v", b.Bounds)
		}
		if err := tt.Click("侧边栏位置"); err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"左侧", "右侧", "顶部", "底部"} {
			if item, ok := tt.Access(label); !ok || item.Checked != (label == current) {
				t.Fatalf("menu on %s: %s = %+v", current, label, item)
			}
		}
		if err := tt.ChooseMenuItem(next); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if a.folded() || a.doc != doc || a.barMenu != "" {
			t.Fatalf("switch to %s lost workspace state", next)
		}
	}
	choose("左侧", "顶部")
	if err := tt.Click("侧边栏"); err != nil {
		t.Fatal(err)
	}
	choose("顶部", "底部")
	if a.prefs.SidebarEdge != "bottom" || !a.prefs.SidebarLeft {
		t.Fatal("horizontal bar lost the preferred edge")
	}
	a.toggleSidebar()
	choose("底部", "右侧")
	tt.SetTitleBar(windowsTitleBar)
	tt.SetSize(640, 420)
	choose("右侧", "左侧")
	if next, err := New(a.cfg); err != nil || !next.prefs.SidebarLeft || next.prefs.SidebarEdge != "" {
		t.Fatalf("sidebar position after reopening: %v", err)
	}
	tt.SetSize(1280, 760)
	a.addSplitPane()
	split := a.split
	a.toggleSidebar()
	settle(tt)
	if err := tt.Click("侧边栏位置"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.folded() || a.prefs.SidebarEdge != "bottom" || a.split != split {
		t.Fatal("keyboard choice from the rail did not keep the split")
	}
	a.toggleSidebar()
	settle(tt)
	if err := tt.Click("侧边栏位置"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !a.folded() || a.prefs.SidebarEdge != "bottom" || a.split != split || len(tt.Menu()) != 0 {
		t.Fatal("Escape did not dismiss the folded split menu cleanly")
	}
}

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
			bar, ok := tt.Find("工作区工具栏")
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
			if err := tt.Click("Ideas.md"); err != nil {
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
			if _, ok := tt.Find("工作区工具栏"); ok {
				t.Fatal("folded bar stayed")
			}
			if err := tt.Click("展开侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			tt.SetSize(700, 600)
			settle(tt)
			if _, ok := tt.Find("工作区工具栏"); !ok || a.folded() {
				t.Fatal("a narrow window folded the bar")
			}
		})
	}
}

func TestWorkspaceToolbarOnTop(t *testing.T) {
	for _, tc := range []struct {
		width int
		side  int
		bar   ui.TitleBar
	}{
		{640, sidebarLeft, windowsTitleBar},
		{1400, sidebarRight, windowsTitleBar},
		{1700, sidebarLeft, ui.TitleBar{Left: 88, Height: 34}},
	} {
		t.Run(fmt.Sprint(tc.width), func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetTitleBar(tc.bar)
			tt.SetSize(tc.width, 800)
			a.prefs.WorkspaceToolbarTop = true
			a.setSidebarPosition(tc.side)
			settle(tt)
			if a.folded() {
				a.toggleSidebar()
			}
			if tc.width > 1000 {
				a.qa.open, a.prefs.OneBotLeft = true, true
				a.openSplit(a.state.ActiveSpace(), "Journal/Ideas.md", false, false)
			}
			for i := 0; i < 20; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			settle(tt)
			bar, ok := tt.Find("工作区工具栏")
			if !ok || bar.Y != 0 || bar.W != float32(tc.width) {
				t.Fatalf("top toolbar bounds %v", bar)
			}
			last := tc.bar.Left
			for _, name := range []string{"FreeFolio", "后退", "空间栏", "搜索或打开文档", "设置"} {
				r, ok := tt.Find(name)
				if !ok || r.X < last || r.Y < 0 || r.Y+r.H > bar.H || r.X+r.W > bar.W-tc.bar.Right {
					t.Fatalf("%s overlaps its neighbor or title controls: %v, previous edge=%g, bar=%v", name, r, last, bar)
				}
				last = r.X + r.W
			}
			if action, ok := tt.Find("收起侧边栏"); !ok || action.Y < bar.H {
				t.Fatalf("sidebar header collides with toolbar: %v", action)
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, fmt.Sprintf("workspace-top-%d.png", tc.width)), tt)
			}
		})
	}
}

func TestVerticalSidebarUtilityBar(t *testing.T) {
	for _, left := range []bool{true, false} {
		t.Run(map[bool]string{true: "left", false: "right"}[left], func(t *testing.T) {
			a, tt := newTestApp(t)
			for i := 2; i <= 5; i++ {
				a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
			}
			a.prefs.SidebarLeft = left
			tt.SetSize(1400, 850)
			settle(tt)
			bar, ok := tt.AccessByRole(ui.RoleToolbar, "工作区工具栏")
			if !ok || bar.Bounds.Y < 780 {
				t.Fatalf("utility bar is not at the window foot: %+v", bar.Bounds)
			}
			spaces, ok := tt.AccessByRole(ui.RoleGroup, "空间栏")
			if !ok {
				t.Fatal("missing centered bottom space bar")
			}
			if math.Abs(float64(spaces.Bounds.X+spaces.Bounds.W/2-700)) > 2 {
				t.Fatalf("bottom space bar is not centered on the window: %+v", spaces.Bounds)
			}
			newSpace, ok := tt.Find("新建空间")
			if !ok {
				t.Fatal("missing bottom new-space action")
			}
			if newSpace.X < spaces.Bounds.X || newSpace.X+newSpace.W > spaces.Bounds.X+spaces.Bounds.W ||
				newSpace.Y < spaces.Bounds.Y || newSpace.Y+newSpace.H > spaces.Bounds.Y+spaces.Bounds.H {
				t.Fatalf("new-space button %+v is not inside the bottom space bar %+v", newSpace, spaces.Bounds)
			}
			visibleCount := func(name string) int {
				count := 0
				for _, info := range tt.AccessAll() {
					if info.Name == name && !info.Offscreen && info.Bounds.W > 0 && info.Bounds.H > 0 {
						count++
					}
				}
				return count
			}
			for _, label := range []string{"空间栏", "新建空间", "立即同步", "云端同步", "打开文件", "最近删除", "设置"} {
				if got := visibleCount(label); got != 1 {
					t.Fatalf("%q is duplicated or missing outside the shared bottom bar: count=%d", label, got)
				}
			}
			for _, label := range []string{"后退", "前进", "重新载入", "搜索或打开文档", "新建便签", "排序方式"} {
				if got := visibleCount(label); got != 1 {
					t.Fatalf("%q is duplicated or missing outside the shared bottom bar: count=%d", label, got)
				}
				r, found := tt.Find(label)
				if !found || r.Y < bar.Bounds.Y || r.Y+r.H > bar.Bounds.Y+bar.Bounds.H+0.5 {
					t.Fatalf("%q did not move into the bottom bar: rect=%+v bar=%+v", label, r, bar.Bounds)
				}
			}
			barCenterY := bar.Bounds.Y + bar.Bounds.H/2
			prevRight := spaces.Bounds.X + spaces.Bounds.W
			var settings ui.Rect
			for _, label := range []string{"搜索或打开文档", "新建便签", "排序方式", "立即同步", "云端同步", "打开文件", "最近删除", "设置"} {
				r, found := tt.Find(label)
				if !found || r.X < prevRight || r.X+r.W > bar.Bounds.X+bar.Bounds.W+0.5 ||
					r.Y < bar.Bounds.Y || r.Y+r.H > bar.Bounds.Y+bar.Bounds.H+0.5 {
					t.Fatalf("%q escaped right utility group: %+v (bar=%+v prevRight=%g)", label, r, bar.Bounds, prevRight)
				}
				if math.Abs(float64(r.Y+r.H/2-barCenterY)) > 1.5 {
					t.Fatalf("%q is not vertically centered in the bottom bar: %+v bar=%+v", label, r, bar.Bounds)
				}
				prevRight = r.X + r.W
				if label == "设置" {
					settings = r
				}
			}
			if math.Abs(float64((bar.Bounds.X+bar.Bounds.W-sidebarBarMargin)-(settings.X+settings.W))) > 2 {
				t.Fatalf("settings icon is not pinned to the right edge of the bottom bar: settings=%+v bar=%+v", settings, bar.Bounds)
			}
			// The bottom bar must paint a visible 1px hairline border along its top edge.
			img := tt.Image()
			borderY := int(bar.Bounds.Y)
			if img.RGBAAt(700, borderY) == img.RGBAAt(700, borderY+4) {
				t.Fatalf("bottom bar top border missing at y=%d: border=%v fill=%v", borderY, img.RGBAAt(700, borderY), img.RGBAAt(700, borderY+4))
			}
			// The editor card must meet the bottom bar's 1px divider with zero gap and no double seam.
			if got, paper := img.RGBAAt(700, borderY-1), img.RGBAAt(700, borderY-20); got != paper {
				t.Fatalf("editor card does not sit flush on the bottom bar border at y=%d: above=%v paper=%v border=%v", borderY, got, paper, img.RGBAAt(700, borderY))
			}
			// Opening the new-space form must not reintroduce a duplicate space bar inside the sidebar.
			a.newSpaceForm()
			settle(tt)
			if got := visibleCount("空间栏"); got != 1 {
				t.Fatalf("drafting a space duplicated the space bar: count=%d", got)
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

			barClosed, ok := tt.Find("工作区工具栏")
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
			barOpen, ok := tt.Find("工作区工具栏")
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
			barSplit, ok := tt.Find("工作区工具栏")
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
			barRect, _ := tt.Find("工作区工具栏")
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

func TestSidebarAcrossWindowDropdownFooter(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		for _, width := range []float32{sidebarMin, 320, 440} {
			t.Run(fmt.Sprintf("%s/%.0f", edge, width), func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetSize(1400, 850)
				a.prefs.SidebarEdge, a.prefs.SidebarWidth = edge, width
				a.prefs.NoteListHidden = true
				for i := 2; i <= 12; i++ {
					a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
				}
				settle(tt)
				trigger, ok := tt.Find("侧边栏")
				if !ok {
					t.Fatal("missing sidebar trigger")
				}
				tt.Move(trigger.X+trigger.W/2, trigger.Y+trigger.H/2)
				settle(tt)
				check := func() ui.Rect {
					t.Helper()
					dialog, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
					if !ok {
						t.Fatal("missing sidebar panel")
					}
					p := dialog.Bounds
					inside := map[string]ui.Rect{}
					var word ui.Rect
					for _, info := range tt.AccessAll() {
						b := info.Bounds
						if info.Offscreen || b.W <= 0 || b.H <= 0 || b.X < p.X || b.X+b.W > p.X+p.W || b.Y < p.Y || b.Y+b.H > p.Y+p.H {
							continue
						}
						inside[info.Name] = b
						if strings.HasSuffix(info.Name, " 字") {
							word = b
						}
					}
					for _, name := range []string{"切换到 Personal", "新建空间", "全部空间", "空间栏"} {
						if b, ok := inside[name]; ok {
							t.Fatalf("duplicate %s in dropdown: %v", name, b)
						}
					}
					if _, ok := tt.Find("空间栏"); !ok {
						t.Fatal("missing main space bar")
					}
					var prev ui.Rect
					for i, name := range []string{"立即同步", "云端同步", "打开文件", "最近删除", "设置"} {
						b, ok := inside[name]
						if !ok || b.W != 28 || b.H != 28 || b.Y < p.Y+p.H-52 {
							t.Fatalf("bad %s in %v: %v", name, p, b)
						}
						if i == 0 {
							if word.W == 0 || word.Y != b.Y || word.X < p.X+8 || word.X > p.X+22 || word.X+word.W+3 > b.X {
								t.Fatalf("word count %v beside %v in %v", word, b, p)
							}
						} else if b.X-prev.X != 32 || b.Y != prev.Y {
							t.Fatalf("utilities not grouped: %v %v", prev, b)
						}
						prev = b
					}
					if right := p.X + p.W - prev.X - prev.W; right < 10 || right > 22 {
						t.Fatalf("settings not aligned to right: %v in %v", prev, p)
					}
					return prev
				}
				before := check()
				if err := tt.Click("固定悬浮侧边栏"); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				if after := check(); after != before || !a.sidebarPinned() {
					t.Fatalf("footer on pin: %v -> %v", before, after)
				}
				tt.ClickAt(before.X+14, before.Y+14)
				settle(tt)
				if !a.settingsOpen {
					t.Fatal("settings unreachable")
				}
			})
		}
	}
}

func TestSpaceBarFirstFrame(t *testing.T) {
	a, _ := switchApp(t)
	normal, empty := a.state.ActiveSpace(), a.state.Spaces[1]
	external := a.state.EnsureExternal("Files", t.TempDir())
	for len(a.state.Spaces) < 8 {
		a.state.Add(fmt.Sprintf("Space %d", len(a.state.Spaces)+1), t.TempDir())
	}
	var ctx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) {
		ctx = c
		a.View(c)
	}, 1400, 650)
	tt.SetTitleBar(windowsTitleBar)
	tt.SetLocale("zh-Hans")
	a.setSidebarPosition(sidebarLeft)
	settle(tt)

	// The wrapper normally settles structural changes before returning.
	// Sample individual native frames so a one-frame jump cannot hide.
	type geometry struct{ bar, add, icon, selected ui.Rect }
	frame := func() geometry {
		t.Helper()
		ctx.Invalidate()
		tt.Tester.Frame()
		bar, ok := tt.Find("空间栏")
		add, found := tt.Find("新建空间")
		icon, _ := tt.Find("切换到 Travel")
		selected, _ := tt.Find("切换到 " + active(a))
		if !ok || !found || add.X < bar.X || add.X+add.W > bar.X+bar.W {
			t.Fatalf("space bar %+v does not contain add button %+v", bar, add)
		}
		if selected.W < 29.99 || selected.H < 29.99 {
			t.Fatalf("active button clipped in %+v: %+v", bar, selected)
		}
		return geometry{bar, add, icon, selected}
	}
	check := func(stage string) geometry {
		t.Helper()
		first := frame()
		for i := 1; i <= 3; i++ {
			if got := frame(); got != first {
				t.Fatalf("%s changed on frame %d: %+v -> %+v", stage, i, first, got)
			}
		}
		return first
	}
	for _, width := range []int{1400, 1120, 920} {
		tt.SetSize(width, 650)
		settle(tt)
		before := check("initial")
		for _, sp := range []*space.Space{empty, external, normal} {
			a.switchSpace(sp.ID)
			got := check(sp.Name)
			if got.bar != before.bar || got.add != before.add || got.icon != before.icon {
				t.Fatalf("space switch moved the strip: %+v -> %+v", before, got)
			}
			settle(tt)
		}
	}
	a.switchSpace(a.state.Spaces[len(a.state.Spaces)-1].ID)
	for _, width := range []int{1400, 1120, 920, 640} {
		tt.SetSize(width, 650)
		a.narrowShown = true
		settle(tt)
		for _, side := range []int{sidebarBottom, sidebarTop, sidebarRight, sidebarLeft} {
			a.prefs.WorkspaceToolbarTop = false
			a.setSidebarPosition(side)
			a.revealSidebar()
			check(fmt.Sprintf("width %d side %d", width, side))
			if !a.sidebarHorizontal() {
				a.prefs.WorkspaceToolbarTop = true
				check(fmt.Sprintf("top toolbar width %d side %d", width, side))
			}
			settle(tt)
		}
	}
}

func TestSpaceBarCenterWithCompactRecents(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for len(a.state.Spaces) < 9 {
		a.state.Add(fmt.Sprintf("Space %d", len(a.state.Spaces)+1), t.TempDir())
	}
	for _, side := range []int{sidebarTop, sidebarBottom} {
		a.setSidebarPosition(side)
		for _, width := range []int{1500, 1520} {
			tt.SetSize(width, 720)
			settle(tt)
			recent, ok := tt.Find("最近打开")
			if !ok || (recent.W == 28) != (width == 1500) {
				t.Fatalf("unexpected recent button at %d: %+v", width, recent)
			}
			bar, ok := tt.Find("空间栏")
			if !ok || math.Abs(float64(bar.X+bar.W/2)-float64(width)/2) > 0.5 {
				t.Fatalf("space bar off center at %d on side %d: %+v", width, side, bar)
			}
		}
	}
}

func TestSpaceBarKeepsRoomForAddAndPicker(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	a, tt := newTestApp(t)
	a.prefs.Language = "en"
	a.applyLanguage()
	a.prefs.SidebarWidth = 460
	tt.SetTitleBar(windowsTitleBar)
	check := func(count, width int, adjacent string) {
		t.Helper()
		tt.SetSize(width, 650)
		a.narrowShown = true
		settle(tt)
		bar, _ := tt.Find(i18n.T("空间栏"))
		first, _ := tt.Find(i18n.T("切换到 ") + "Personal")
		picker, _ := tt.Find(i18n.T("全部空间"))
		add, _ := tt.Find(i18n.T("新建空间"))
		side, _ := tt.Find(adjacent)
		if first.W < 29.99 || picker.W == 0 || add.W < 27.99 ||
			first.X+first.W > picker.X || picker.X+picker.W > add.X ||
			add.X+add.W > bar.X+bar.W-5.9 || bar.X+bar.W > side.X {
			t.Fatalf("%d spaces at %d: bar=%v first=%v picker=%v add=%v %s=%v", count, width, bar, first, picker, add, adjacent, side)
		}
	}
	for _, count := range []int{8, 100} {
		for len(a.state.Spaces) < count {
			a.state.Add(fmt.Sprintf("Space %d", len(a.state.Spaces)+1), t.TempDir())
		}
		a.setSidebarPosition(sidebarBottom)
		for _, width := range []int{640, 676, 976, 1136, 1296} {
			check(count, width, i18n.T("侧边栏"))
		}
		a.setSidebarPosition(sidebarLeft)
		a.prefs.WorkspaceToolbarTop = true
		for _, width := range []int{640, 820, 956, 1036} {
			check(count, width, i18n.T("搜索或打开文档"))
		}
	}
}

func TestSidebarBarDoesNotSelfScheduleFrames(t *testing.T) {
	cases := []struct {
		name string
		side int
	}{
		{name: "left", side: sidebarLeft},
		{name: "right", side: sidebarRight},
		{name: "top", side: sidebarTop},
		{name: "bottom", side: sidebarBottom},
		{name: "workspace-top", side: sidebarRight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetTitleBar(windowsTitleBar)
			tt.SetSize(640, 620)
			other := a.state.Add("Other", t.TempDir())
			external := a.state.EnsureExternal("Files", t.TempDir())
			normal := a.state.ActiveSpace()
			a.prefs.WorkspaceToolbarTop = tc.name == "workspace-top"
			a.setSidebarPosition(tc.side)
			if tc.side == sidebarLeft || tc.side == sidebarRight {
				// A narrow vertical sidebar folds automatically. Reveal it so the
				// shared utility bar remains part of this regression.
				a.toggleSidebar()
			}
			settle(tt)

			readBar := func() (ui.Rect, ui.Rect) {
				t.Helper()
				bar, ok := tt.AccessByRole(ui.RoleToolbar, "工作区工具栏")
				if !ok {
					t.Fatal("sidebar toolbar missing")
				}
				spaces, ok := tt.AccessByRole(ui.RoleGroup, "空间栏")
				if !ok {
					t.Fatal("space bar missing")
				}
				return bar.Bounds, spaces.Bounds
			}
			assertStable := func(stage string) {
				t.Helper()
				beforeBar, beforeSpaces := readBar()
				for frame := 0; frame < 3; frame++ {
					tt.Frame()
					if tt.FramePending() {
						t.Fatalf("%s kept requesting frames after layout settled", stage)
					}
					afterBar, afterSpaces := readBar()
					if afterBar != beforeBar || afterSpaces != beforeSpaces {
						t.Fatalf("%s changed at rest: bar %+v -> %+v, spaces %+v -> %+v", stage, beforeBar, afterBar, beforeSpaces, afterSpaces)
					}
				}
			}

			for _, target := range []*space.Space{other, external, normal, external} {
				a.switchSpace(target.ID)
				tt.Frame()
				if tt.FramePending() {
					t.Fatalf("switch to %s kept requesting frames", target.Name)
				}
				assertStable("switch to " + target.Name)
			}
		})
	}
}

func TestSidebarAcrossWindowFloatingPin(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			settle(tt)

			sideBtn, ok := tt.Find("侧边栏")
			if !ok {
				t.Fatal("sidebar dropdown trigger missing")
			}
			tt.Move(sideBtn.X+sideBtn.W/2, sideBtn.Y+sideBtn.H/2)
			settle(tt)
			if a.barMenu != "sidebar" {
				t.Fatalf("sidebar dropdown did not open on hover: menu=%q", a.barMenu)
			}
			// Pin from the dropdown using the unified floating sidebar.
			if err := tt.Click("固定悬浮侧边栏"); err != nil {
				t.Fatalf("pin button missing in horizontal sidebar dropdown: %v", err)
			}
			settle(tt)
			if !a.sidebarPinned() || !a.floatingSidebarVisible() || a.barMenu != "" {
				t.Fatalf("pin did not promote dropdown to floating sidebar: pinned=%v visible=%v menu=%q", a.sidebarPinned(), a.floatingSidebarVisible(), a.barMenu)
			}
			// Moving pointer away and opening a document keeps the pinned floating sidebar open.
			tt.Move(100, 400)
			tt.Advance(time.Second)
			settle(tt)
			if !tt.HasText("Journal") || !tt.HasText("搜索当前列表") {
				t.Fatalf("pinned floating sidebar did not stay open with note list: %v", tt.Texts())
			}
			if err := tt.Click("Ideas.md"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != "Journal/Ideas.md" || !a.floatingSidebarVisible() || !tt.HasText("Journal") {
				t.Fatalf("opening a note closed the pinned floating sidebar: doc=%v visible=%v", a.doc, a.floatingSidebarVisible())
			}
			if _, ok := tt.Find("停靠侧边栏"); ok {
				t.Fatal("horizontal floating sidebar should not show vertical dock button")
			}

			drag := func(x, y, dx, dy float32) {
				t.Helper()
				tt.Press(x, y)
				tt.Move(x+dx, y+dy)
				tt.Frame()
				tt.Release(x+dx, y+dy)
				tt.Frame()
			}
			f := a.prefs.FloatingSidebar
			start := *f
			// Drag height via bottom grip.
			drag(f.X+a.sidebarW()/2, f.Y+f.Height, 0, -120)
			if math.Abs(float64(f.Height-(start.Height-120))) > 1 && f.Height != floatingMinHeight {
				t.Fatalf("bottom grip did not resize floating sidebar: %+v -> %+v", start, *f)
			}
			afterH := *f
			// Drag top bar to reposition freely.
			unpinRect, ok := tt.Find("取消固定")
			if !ok {
				t.Fatal("unpin button missing in pinned floating sidebar")
			}
			drag(unpinRect.X-80, unpinRect.Y+unpinRect.H/2, -160, 40)
			if f.X == afterH.X && f.Y == afterH.Y {
				t.Fatalf("top bar drag did not move floating sidebar: %+v -> %+v", afterH, *f)
			}
			// Resize sidebar width and note-list width via the same edge resizers.
			widthBefore := a.sidebarW()
			sideEdge, ok := tt.Find("调整侧边栏宽度")
			if !ok {
				t.Fatal("sidebar width resizer missing")
			}
			drag(sideEdge.X+sideEdge.W/2, sideEdge.Y+sideEdge.H/2, 50, 0)
			if math.Abs(float64(a.sidebarW()-(widthBefore+50))) > 1 {
				t.Fatalf("sidebar width drag failed: %v -> %v", widthBefore, a.sidebarW())
			}
			listBefore := a.navigation.width
			listEdge, ok := tt.Find("调整笔记列表宽度")
			if !ok {
				t.Fatal("note list width resizer missing")
			}
			drag(listEdge.X+listEdge.W/2, listEdge.Y+listEdge.H/2, 40, 0)
			if math.Abs(float64(a.navigation.width-(listBefore+40))) > 1 {
				t.Fatalf("note list width drag failed: %v -> %v", listBefore, a.navigation.width)
			}
			// Collapse and expand note list inside the floating sidebar.
			if err := tt.Click("收起笔记列表"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if tt.HasText("搜索当前列表") {
				t.Fatal("note list did not collapse inside floating sidebar")
			}
			if err := tt.Click("展开笔记列表"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !tt.HasText("搜索当前列表") {
				t.Fatal("note list did not re-expand inside floating sidebar")
			}

			// Persists in prefs and is shared directly with left/right folded mode.
			placed := *a.prefs.FloatingSidebar
			p, err := a.prefStore.Load()
			if err != nil || p.FloatingSidebar == nil || *p.FloatingSidebar != placed {
				t.Fatalf("floating sidebar place not saved: %+v %v", p.FloatingSidebar, err)
			}
			a.prefs.SidebarEdge = ""
			a.sidebarHidden = true
			settle(tt)
			if !a.sidebarPinned() || !a.peek || !tt.HasText("Journal") || *a.prefs.FloatingSidebar != placed {
				t.Fatalf("switching to folded left/right mode did not share floating sidebar: pinned=%v peek=%v place=%+v", a.sidebarPinned(), a.peek, a.prefs.FloatingSidebar)
			}

			// Return to horizontal mode and unpin via "取消固定".
			a.prefs.SidebarEdge = edge
			a.sidebarHidden = false
			settle(tt)
			if err := tt.Click("取消固定"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.sidebarPinned() || a.floatingSidebarVisible() || tt.HasText("搜索当前列表") {
				t.Fatalf("unpin did not close floating sidebar: pinned=%v visible=%v", a.sidebarPinned(), a.floatingSidebarVisible())
			}
			if p, _ := a.prefStore.Load(); p.FloatingSidebar != nil {
				t.Fatal("unpinning was not saved")
			}

			// Pin again and verify clicking "侧边栏" in the horizontal bar also unpins cleanly.
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if err := tt.Click("固定悬浮侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !a.sidebarPinned() {
				t.Fatal("re-pinning failed")
			}
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.sidebarPinned() || a.barMenu != "" {
				t.Fatalf("clicking sidebar bar button while pinned did not unpin cleanly: pinned=%v menu=%q", a.sidebarPinned(), a.barMenu)
			}
		})
	}
}

func TestSidebarAcrossWindowFoldedBrandBeforeExpand(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		for _, left := range []bool{false, true} {
			for _, split := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/left=%t/split=%t", edge, left, split), func(t *testing.T) {
					a, tt := newTestApp(t)
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
					tt.SetTitleBar(windowsTitleBar)
					tt.SetSize(1400, 850)
					a.prefs.SidebarEdge = edge
					a.prefs.SidebarLeft = left
					if split {
						a.addSplitPane()
					}
					settle(tt)

					a.toggleSidebar()
					settle(tt)
					brandRect, ok := tt.Find("FreeFolio")
					if !ok {
						t.Fatal("brand missing when horizontal bar is folded")
					}
					expandRect, ok := tt.Find("展开侧边栏")
					if !ok {
						t.Fatal("expand sidebar icon missing when horizontal bar is folded")
					}
					if brandRect.X+brandRect.W > expandRect.X+1 {
						t.Fatalf("expand sidebar icon (%+v) must sit after brand (%+v)", expandRect, brandRect)
					}
					if err := tt.Click("展开侧边栏"); err != nil {
						t.Fatal(err)
					}
					settle(tt)
					if a.folded() {
						t.Fatal("clicking expand icon did not restore horizontal bar")
					}
				})
			}
		}
	}
}

func TestPlanBarFileArea(t *testing.T) {
	const pickerW, compactW = float32(44), float32(60)
	// Tier 1: plenty of room fits every item at its full natural width.
	nat := []float32{80, 120, 180}
	t1 := planBarFileArea(nat, 450, pickerW, compactW)
	if t1.overflow || len(t1.widths) != 3 {
		t.Fatalf("tier 1 expected full fit: %+v", t1)
	}
	for i, w := range nat {
		if t1.widths[i] != w || t1.truncated[i] {
			t.Fatalf("tier 1 item %d = (%g, trunc=%v), want (%g, false)", i, t1.widths[i], t1.truncated[i], w)
		}
	}
	// Tier 2: room runs tight so only the long item truncates while short ones stay full.
	t2 := planBarFileArea(nat, 345, pickerW, compactW)
	if t2.overflow || len(t2.widths) != 3 {
		t.Fatalf("tier 2 expected all 3 items without overflow: %+v", t2)
	}
	if t2.truncated[0] || t2.widths[0] != 80 || t2.truncated[1] || t2.widths[1] != 120 {
		t.Fatalf("tier 2 should preserve short names: %+v", t2)
	}
	if !t2.truncated[2] || t2.widths[2] < barFileMinItemW || t2.widths[2] >= nat[2] {
		t.Fatalf("tier 2 should truncate only long item: %+v", t2)
	}
	// Tier 3A: tighter room falls back to partial chips + overflow dropdown.
	t3a := planBarFileArea(nat, 220, pickerW, compactW)
	if !t3a.overflow || len(t3a.widths) == 0 || len(t3a.widths) >= len(nat) {
		t.Fatalf("tier 3A expected partial chips + overflow: %+v", t3a)
	}
	if t3a.boxW > 220.5 {
		t.Fatalf("tier 3A exceeded maxW: %+v", t3a)
	}
	// Tier 3B: very narrow room collapses to compact dropdown only.
	t3b := planBarFileArea(nat, 90, pickerW, compactW)
	if !t3b.overflow || len(t3b.widths) != 0 || t3b.boxW > 90.5 {
		t.Fatalf("tier 3B expected compact dropdown only: %+v", t3b)
	}
}

func TestSidebarAcrossWindowFileArea(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			sp := a.state.ActiveSpace()
			// Removing default favorite and having no pins hides the file area.
			a.state.Favorites = nil
			sp.Pins = nil
			settle(tt)
			if _, ok := tt.Find("文件区域"); ok {
				t.Fatal("file area should stay hidden when there are no favorites or pinned files")
			}

			// Create documents and a folder; add a cross-space favorite, a pinned file, and a pinned folder.
			otherRoot := t.TempDir()
			if err := os.WriteFile(filepath.Join(otherRoot, "CrossFav.md"), []byte("# CrossFav\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(otherRoot, "OtherPin.md"), []byte("# OtherPin\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			other := a.state.Add("Other", otherRoot)
			if err := os.WriteFile(filepath.Join(sp.Root, "PinOne.md"), []byte("# PinOne\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(sp.Root, "PinnedDir"), 0o755); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.state.ToggleFavorite(other.ID, "CrossFav.md")
			sp.Pin("PinOne.md", 0)
			sp.Pin("PinnedDir", 1)
			other.Pin("OtherPin.md", 0)
			settle(tt)

			areaRect, ok := tt.Find("文件区域")
			if !ok {
				t.Fatal("file area missing with favorites and pinned files")
			}
			collapseRect, ok := tt.Find("收起侧边栏")
			if !ok {
				t.Fatal("collapse button missing")
			}
			spaceRect, ok := tt.Find("空间栏")
			if !ok {
				t.Fatal("space bar missing")
			}
			if areaRect.X+areaRect.W > collapseRect.X {
				t.Fatalf("file area (%+v) should sit at far left before collapse (%+v)", areaRect, collapseRect)
			}
			if diff := math.Abs(float64(spaceRect.X + spaceRect.W/2 - 700)); diff > 2 {
				t.Fatalf("space bar lost center with file area: %+v", spaceRect)
			}
			if _, ok := tt.Find("CrossFav.md"); !ok {
				t.Fatal("cross-space favorite missing in file area")
			}
			if _, ok := tt.Find("PinOne.md"); !ok {
				t.Fatal("current space pinned file missing in file area")
			}
			if _, ok := tt.Find("PinnedDir"); ok {
				t.Fatal("pinned folder should not appear in file area")
			}
			if _, ok := tt.Find("OtherPin.md"); ok {
				t.Fatal("other space pinned file should not appear in file area")
			}
			if _, ok := tt.Find("全部文件"); ok {
				t.Fatal("overflow dropdown should not appear when all files fit")
			}

			// Clicking a file in the file area opens it.
			if err := tt.Click("PinOne.md"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != "PinOne.md" {
				t.Fatalf("clicking pinned file in file area did not open it: %v", a.doc)
			}
			if err := tt.Click("CrossFav.md"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.state.ActiveSpace() != other || a.doc == nil || a.doc.space != other || a.doc.rel != "CrossFav.md" {
				t.Fatalf("clicking cross-space favorite did not switch to its space: active=%v doc=%v", a.state.ActiveSpace(), a.doc)
			}

			// Switching into the favorite's space updates pinned files while keeping favorites.
			if _, ok := tt.Find("CrossFav.md"); !ok {
				t.Fatal("favorite disappeared after space switch")
			}
			if _, ok := tt.Find("OtherPin.md"); !ok {
				t.Fatal("new active space pinned file missing after space switch")
			}
			if _, ok := tt.Find("PinOne.md"); ok {
				t.Fatal("previous space pinned file lingered after space switch")
			}
			a.switchSpace(sp.ID)
			settle(tt)

			// Add long-named pinned files to verify Tier 2 truncation and Tier 3 dropdown.
			longTitle := "Architecture Design Specification With Very Long Name"
			if err := os.WriteFile(filepath.Join(sp.Root, longTitle+".md"), []byte("# Long\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			sp.Pin(longTitle+".md", 1)
			settle(tt)
			longRect, ok := tt.Find(longTitle + ".md")
			if !ok {
				t.Fatal("long pinned file should still be visible in Tier 2")
			}
			if _, ok := tt.Find("全部文件"); ok {
				t.Fatal("Tier 2 truncation should not show overflow dropdown yet")
			}
			// Compare width against its full width on an ultrawide window.
			tt.SetSize(2200, 850)
			settle(tt)
			fullLongRect, ok := tt.Find(longTitle + ".md")
			if !ok {
				t.Fatal("long pinned file missing on ultrawide window")
			}
			if longRect.W >= fullLongRect.W-4 {
				t.Fatalf("expected long filename to truncate on 1400px: 1400=%+v 2200=%+v", longRect, fullLongRect)
			}

			// Add more pinned files and narrow window to trigger Tier 3 overflow dropdown.
			for i := 2; i <= 7; i++ {
				name := fmt.Sprintf("ExtraPinnedNote%d.md", i)
				if err := os.WriteFile(filepath.Join(sp.Root, name), []byte("# Note\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				sp.Pin(name, len(sp.Pins))
			}
			a.refreshTree()
			tt.SetSize(1020, 850)
			settle(tt)
			if _, ok := tt.Find("全部文件"); !ok {
				t.Fatal("overflow dropdown button should appear when files cannot fit")
			}
			if err := tt.Click("全部文件"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if err := tt.ChooseMenuItem("ExtraPinnedNote7.md"); err != nil {
				t.Fatalf("failed to open overflowed file from dropdown: %v", err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != "ExtraPinnedNote7.md" {
				t.Fatalf("choosing file from overflow menu did not open it: %v", a.doc)
			}
			// Widening back enough hides the overflow dropdown again.
			tt.SetSize(2560, 1080)
			settle(tt)
			if _, ok := tt.Find("全部文件"); ok {
				t.Fatal("overflow dropdown stayed after window widened enough to show all files")
			}
		})
	}
}

func TestSidebarAcrossWindowSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect horizontal sidebar layouts")
	type snapCase struct {
		name         string
		edge         string
		spaces       int
		w, h         int
		onebot       bool
		split        bool
		openDropdown bool
		pinFloat     bool
		folded       bool
		hideList     bool
		dark         bool
		pinnedFiles  []string
	}
	setup := func(t *testing.T, tc snapCase) (*App, *ui.Tester) {
		t.Helper()
		a, tt := newTestApp(t)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetTitleBar(windowsTitleBar)
		tt.SetSize(tc.w, tc.h)
		a.prefs.SidebarEdge = tc.edge
		a.prefs.NoteListHidden = tc.hideList
		if tc.dark {
			a.prefs.Appearance = "dark"
		}
		sp := a.state.ActiveSpace()
		for _, title := range tc.pinnedFiles {
			rel := title + ".md"
			if err := os.WriteFile(filepath.Join(sp.Root, rel), []byte("# "+title+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sp.Pin(rel, len(sp.Pins))
		}
		if len(tc.pinnedFiles) > 0 {
			a.refreshTree()
		}
		for i := 2; i <= tc.spaces; i++ {
			a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
		}
		a.qa.open = tc.onebot
		if tc.split {
			a.addSplitPane()
		}
		settle(tt)
		if tc.openDropdown || tc.pinFloat {
			if err := tt.Click("侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		if tc.pinFloat {
			if err := tt.Click("固定悬浮侧边栏"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		if tc.folded {
			a.toggleSidebar()
			settle(tt)
		}
		return a, tt
	}
	cases := []snapCase{
		{name: "top-onebot-8spaces", edge: "top", spaces: 8, w: 1400, h: 850, onebot: true},
		{name: "bottom-onebot-8spaces", edge: "bottom", spaces: 8, w: 1400, h: 850, onebot: true},
		{name: "top-overflow-22spaces", edge: "top", spaces: 22, w: 1400, h: 850, onebot: true},
		{name: "top-split-onebot", edge: "top", spaces: 6, w: 1400, h: 850, onebot: true, split: true},
		{name: "top-narrow-8spaces", edge: "top", spaces: 8, w: 760, h: 620},
		{name: "top-dropdown-3spaces", edge: "top", spaces: 3, w: 1400, h: 850, openDropdown: true},
		{name: "bottom-dropdown-8spaces", edge: "bottom", spaces: 8, w: 1400, h: 850, openDropdown: true},
		{name: "bottom-dropdown-dark", edge: "bottom", spaces: 12, w: 1400, h: 850, openDropdown: true, dark: true},
		{name: "top-dropdown-collapsed-list", edge: "top", spaces: 4, w: 1400, h: 850, openDropdown: true, hideList: true},
		{name: "top-file-area-full", edge: "top", spaces: 4, w: 1400, h: 850, pinnedFiles: []string{"Roadmap", "Specs"}},
		{name: "top-file-area-full-dark", edge: "top", spaces: 4, w: 1400, h: 850, dark: true, pinnedFiles: []string{"Roadmap", "Specs"}},
		{name: "top-file-area-truncated", edge: "top", spaces: 4, w: 1400, h: 850, pinnedFiles: []string{"Roadmap", "Long Architecture Design Specification Document"}},
		{name: "bottom-file-area-overflow", edge: "bottom", spaces: 6, w: 1000, h: 720, pinnedFiles: []string{"Roadmap", "Specs", "Design", "ReleasePlan", "Checklist", "Retro"}},
		{name: "top-floating-pinned", edge: "top", spaces: 4, w: 1400, h: 850, pinFloat: true, pinnedFiles: []string{"Roadmap"}},
		{name: "top-folded-brand-expand", edge: "top", spaces: 4, w: 1400, h: 850, folded: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, tt := setup(t, tc)
			savePNG(t, filepath.Join(dir, "sidebar-bar-"+tc.name+".png"), tt)
		})
	}
}

func TestRecentDropdownBothEdges(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		a, tt := newTestApp(t)
		a.prefs.SidebarEdge = edge
		a.prefs.ShowRecentDocuments = false
		sp := a.state.ActiveSpace()
		const rel = "Journal/Ideas.md"
		a.state.RememberOpen(sp.ID, rel)
		for _, width := range []float32{1280, 640} {
			tt.SetSize(int(width), 640)
			settle(tt)
			if _, ok := tt.AccessByRole(ui.RoleMenuButton, "标签"); ok {
				t.Fatalf("%s %.0f still shows the tags dropdown", edge, width)
			}
			recent, found := tt.AccessByRole(ui.RoleMenuButton, "最近打开")
			if !found || recent.Bounds.X < 0 || recent.Bounds.X+recent.Bounds.W > width {
				t.Fatalf("%s %.0f recent=%+v", edge, width, recent.Bounds)
			}
			if err := tt.Click("最近打开"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.barMenu != "recent" || !a.barMenuPinned {
				t.Fatalf("%s menu %q pinned=%v", edge, a.barMenu, a.barMenuPinned)
			}
			if row, ok := tt.Find("继续打开：" + rel); !ok || row.H != 40 || !tt.HasText("Journal") || !tt.HasText("清空最近打开") {
				t.Fatalf("missing home-style recent file or actions: %+v", row)
			}
			if width == 640 {
				if err := tt.Click("继续打开：" + rel); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				if a.doc == nil || a.doc.rel != rel || a.barMenu != "" {
					t.Fatal("recent item did not open and dismiss the menu")
				}
			} else {
				tt.Key(0, ui.KeyEscape)
				settle(tt)
				if a.barMenu != "" {
					t.Fatal("Escape did not close the menu")
				}
			}
		}
	}
}

func TestRecentDropdownFitsWholeRowsWithoutScrolling(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		a, tt := newTestApp(t)
		a.prefs.SidebarEdge = edge
		sp := a.state.ActiveSpace()
		for i := 1; i <= 12; i++ {
			rel := fmt.Sprintf("Notes/Item %02d.md", i)
			if err := vault.Write(sp.Root, rel, "# Note"); err != nil {
				t.Fatal(err)
			}
			a.state.RememberOpen(sp.ID, rel)
		}
		a.refreshTree()
		tt.SetSize(640, 760)
		settle(tt)
		if err := tt.Click("最近打开"); err != nil {
			t.Fatal(err)
		}
		for _, height := range []int{760, 420, 760} {
			tt.SetSize(640, height)
			settle(tt)
			panel, ok := tt.AccessByRole(ui.RoleDialog, "最近打开")
			p := panel.Bounds
			if !ok || p.Y < 0 || p.Y+p.H > float32(height) {
				t.Fatalf("%s %d panel outside window: %+v", edge, height, p)
			}
			first, ok := tt.Find("继续打开：Notes/Item 12.md")
			more, overflow := tt.Find("还有其他最近打开的文件")
			if !ok || !overflow || first.Y < p.Y || more.Y+more.H > p.Y+p.H {
				t.Fatalf("%s %d clipped rows: %+v %+v in %+v", edge, height, first, more, p)
			}
			_, tenth := tt.Find("继续打开：Notes/Item 03.md")
			if _, eleventh := tt.Find("继续打开：Notes/Item 02.md"); eleventh || tenth != (height == 760) {
				t.Fatalf("%s %d did not fit the newest files", edge, height)
			}
			tt.Scroll(first.X+20, first.Y+20, 0, 600)
			settle(tt)
			if after, ok := tt.Find("继续打开：Notes/Item 12.md"); !ok || after != first {
				t.Fatalf("%s %d scrolled: %+v -> %+v", edge, height, first, after)
			}
		}
		if err := tt.Click("清空最近打开"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !tt.HasText("暂无最近打开的文件") || len(a.recentPlaces(1, sp.ID)) != 0 {
			t.Fatal("clearing did not show the empty dropdown")
		}
		if err := tt.Click("撤销"); err != nil {
			t.Fatal(err)
		}
		if got := len(a.recentPlaces(12, sp.ID)); got != 12 {
			t.Fatalf("undo restored %d recent documents, want 12", got)
		}
	}
}

func TestFloatingSidebarUnifiedAndPinNoShiftOrFlicker(t *testing.T) {
	findInRect := func(tt *ui.Tester, container ui.Rect, name string) (ui.Rect, bool) {
		for _, info := range tt.AccessAll() {
			b := info.Bounds
			if info.Name == name && b.W > 0 && b.H > 0 &&
				b.X >= container.X-1 && b.X+b.W <= container.X+container.W+1 &&
				b.Y >= container.Y-1 && b.Y+b.H <= container.Y+container.H+1 {
				return b, true
			}
		}
		return ui.Rect{}, false
	}

	t.Run("left_right_peek_to_pin", func(t *testing.T) {
		for _, left := range []bool{true, false} {
			name := "right"
			if left {
				name = "left"
			}
			t.Run(name, func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetSize(1400, 850)
				a.prefs.SidebarLeft = left
				a.prefs.SidebarWidth = 360
				a.sidebarHidden = true
				settle(tt)

				// Capture reference background pixel where floating panel's outer edge will sit.
				baseImg := tt.Image()

				edgeX := float32(1397)
				if left {
					edgeX = 3
				}
				tt.Move(edgeX, 400)
				tt.Frame()
				dialog, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
				if !ok {
					t.Fatal("unpinned floating sidebar dialog missing on first peek frame")
				}
				panelBefore := dialog.Bounds
				searchBefore, ok := findInRect(tt, panelBefore, "搜索或打开文档")
				if !ok {
					t.Fatalf("search button missing in peek sidebar: %+v", panelBefore)
				}
				if !tt.HasText("搜索") {
					t.Fatalf("search label flickered/missing on first peek frame: %v", tt.Texts())
				}
				pinBefore, ok := findInRect(tt, panelBefore, "固定悬浮侧边栏")
				if !ok {
					t.Fatal("pin button missing in peek sidebar")
				}
				if !tt.HasText("搜索当前列表") {
					t.Fatal("note list missing in unpinned peek sidebar before pinning")
				}

				// Verify no drop shadow leaks outside the floating panel border.
				peekImg := tt.Image()
				sampleX := int(panelBefore.X + panelBefore.W + 5)
				if !left {
					sampleX = int(panelBefore.X - 5)
				}
				sampleY := int(panelBefore.Y + panelBefore.H/2)
				if got, want := peekImg.RGBAAt(sampleX, sampleY), baseImg.RGBAAt(sampleX, sampleY); got != want {
					t.Fatalf("shadow detected outside unpinned floating sidebar at (%d,%d): got=%v want=%v", sampleX, sampleY, got, want)
				}

				// Click pin and verify zero layout shift or search-box flicker on the very next frame and after settle.
				tt.ClickAt(pinBefore.X+pinBefore.W/2, pinBefore.Y+pinBefore.H/2)
				for _, stage := range []string{"immediate", "settled"} {
					if stage == "settled" {
						settle(tt)
					}
					if !a.sidebarPinned() {
						t.Fatalf("%s: sidebar not pinned", stage)
					}
					dlg, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
					if !ok {
						t.Fatalf("%s: pinned floating sidebar dialog missing", stage)
					}
					if dlg.Bounds != panelBefore {
						t.Fatalf("%s: panel shifted on pin: %+v -> %+v", stage, panelBefore, dlg.Bounds)
					}
					searchAfter, ok := findInRect(tt, dlg.Bounds, "搜索或打开文档")
					if !ok || searchAfter != searchBefore {
						t.Fatalf("%s: search button moved on pin: %+v -> %+v", stage, searchBefore, searchAfter)
					}
					if !tt.HasText("搜索") {
						t.Fatalf("%s: search label flickered away on pin", stage)
					}
					unpinAfter, ok := findInRect(tt, dlg.Bounds, "取消固定")
					if !ok || unpinAfter != pinBefore {
						t.Fatalf("%s: pin button moved on pin: %+v -> %+v", stage, pinBefore, unpinAfter)
					}
				}
				pinnedImg := tt.Image()
				if got, want := pinnedImg.RGBAAt(sampleX, sampleY), baseImg.RGBAAt(sampleX, sampleY); got != want {
					t.Fatalf("shadow detected outside pinned floating sidebar at (%d,%d): got=%v want=%v", sampleX, sampleY, got, want)
				}
			})
		}
	})

	t.Run("horizontal_dropdown_to_pin", func(t *testing.T) {
		for _, tc := range []struct {
			edge   string
			height int
		}{
			{"top", 850},
			{"bottom", 850},
			{"top", 620},
		} {
			t.Run(fmt.Sprintf("%s_%d", tc.edge, tc.height), func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetSize(1400, tc.height)
				a.prefs.SidebarEdge = tc.edge
				a.prefs.SidebarWidth = 360
				settle(tt)
				baseImg := tt.Image()

				if err := tt.Click("侧边栏"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				dialog, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
				if !ok {
					t.Fatal("horizontal dropdown sidebar dialog missing")
				}
				panelBefore := dialog.Bounds
				searchBefore, ok := findInRect(tt, panelBefore, "搜索或打开文档")
				if !ok {
					t.Fatalf("unified dropdown sidebar missing search button inside %+v", panelBefore)
				}
				if _, ok := findInRect(tt, panelBefore, "设置"); !ok {
					t.Fatalf("unified dropdown sidebar missing settings footer inside %+v", panelBefore)
				}
				pinBefore, ok := findInRect(tt, panelBefore, "固定悬浮侧边栏")
				if !ok {
					t.Fatal("pin button missing in horizontal dropdown sidebar")
				}
				if !tt.HasText("搜索") {
					t.Fatalf("search label missing in horizontal dropdown sidebar")
				}

				// Verify no shadow leaks outside the dropdown border.
				dropImg := tt.Image()
				sampleX := int(panelBefore.X - 5)
				sampleY := int(panelBefore.Y + panelBefore.H/2)
				if got, want := dropImg.RGBAAt(sampleX, sampleY), baseImg.RGBAAt(sampleX, sampleY); got != want {
					t.Fatalf("shadow detected outside horizontal dropdown sidebar at (%d,%d): got=%v want=%v", sampleX, sampleY, got, want)
				}

				// Pin and verify zero shift and zero flicker on frame 1 and after settle.
				tt.ClickAt(pinBefore.X+pinBefore.W/2, pinBefore.Y+pinBefore.H/2)
				for _, stage := range []string{"immediate", "settled"} {
					if stage == "settled" {
						settle(tt)
					}
					if !a.sidebarPinned() {
						t.Fatalf("%s: horizontal sidebar not pinned", stage)
					}
					dlg, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
					if !ok {
						t.Fatalf("%s: pinned horizontal floating sidebar missing", stage)
					}
					if dlg.Bounds != panelBefore {
						t.Fatalf("%s: horizontal sidebar shifted on pin: %+v -> %+v", stage, panelBefore, dlg.Bounds)
					}
					searchAfter, ok := findInRect(tt, dlg.Bounds, "搜索或打开文档")
					if !ok || searchAfter != searchBefore {
						t.Fatalf("%s: search button moved on horizontal pin: %+v -> %+v", stage, searchBefore, searchAfter)
					}
					if !tt.HasText("搜索") {
						t.Fatalf("%s: search label flickered away on horizontal pin", stage)
					}
					unpinAfter, ok := findInRect(tt, dlg.Bounds, "取消固定")
					if !ok || unpinAfter != pinBefore {
						t.Fatalf("%s: pin button moved on horizontal pin: %+v -> %+v", stage, pinBefore, unpinAfter)
					}
				}
			})
		}
	})
}

func TestSidebarFoldStatePersistsAcrossRevealAndRestart(t *testing.T) {
	for _, edge := range []struct{ label, value string }{{"顶部", "top"}, {"底部", "bottom"}} {
		t.Run(edge.value, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1280, 760)
			settle(tt)

			// Fold the sidebar in left/right mode, then switch to top/bottom via
			// the position menu (which calls revealSidebar). The revealed bar must
			// stay expanded after restarting.
			a.toggleSidebar()
			settle(tt)
			if !a.prefs.SidebarFolded {
				t.Fatal("folding did not persist SidebarFolded")
			}
			if err := tt.Click("侧边栏位置"); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem(edge.label); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.folded() || a.prefs.SidebarFolded {
				t.Fatalf("switching to %s left sidebar folded: hidden=%v pref=%v", edge.value, a.sidebarHidden, a.prefs.SidebarFolded)
			}
			restarted, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if restarted.prefs.SidebarEdge != edge.value || restarted.folded() || restarted.prefs.SidebarFolded {
				t.Fatalf("restarted %s sidebar did not stay expanded: edge=%q hidden=%v pref=%v",
					edge.value, restarted.prefs.SidebarEdge, restarted.sidebarHidden, restarted.prefs.SidebarFolded)
			}

			// Explicitly folding the top/bottom bar persists across restart.
			a.toggleSidebar()
			settle(tt)
			if !a.folded() || !a.prefs.SidebarFolded {
				t.Fatalf("folding %s bar did not update state: hidden=%v pref=%v", edge.value, a.sidebarHidden, a.prefs.SidebarFolded)
			}
			foldedRestart, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !foldedRestart.folded() || !foldedRestart.prefs.SidebarFolded {
				t.Fatalf("restarted %s sidebar did not remember folded choice: hidden=%v pref=%v",
					edge.value, foldedRestart.sidebarHidden, foldedRestart.prefs.SidebarFolded)
			}

			// Revealing via search/folder navigation clears SidebarFolded too.
			a.revealSidebar()
			settle(tt)
			revealedRestart, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if revealedRestart.folded() || revealedRestart.prefs.SidebarFolded {
				t.Fatalf("restarted %s sidebar did not remember revealSidebar: hidden=%v pref=%v",
					edge.value, revealedRestart.sidebarHidden, revealedRestart.prefs.SidebarFolded)
			}
		})
	}

	t.Run("narrow_unfold_clears_pref", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetSize(1280, 760)
		settle(tt)
		a.toggleSidebar()
		settle(tt)
		if !a.prefs.SidebarFolded {
			t.Fatal("expected folded pref before narrowing")
		}
		tt.SetSize(720, 600)
		tt.Frame()
		a.toggleSidebar()
		tt.Frame()
		if a.sidebarHidden || a.prefs.SidebarFolded {
			t.Fatalf("narrow unfold did not clear SidebarFolded: hidden=%v pref=%v", a.sidebarHidden, a.prefs.SidebarFolded)
		}
		restarted, err := New(a.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if restarted.folded() || restarted.prefs.SidebarFolded {
			t.Fatalf("restarted after narrow unfold stayed folded: hidden=%v pref=%v", restarted.sidebarHidden, restarted.prefs.SidebarFolded)
		}
	})
}

func TestBottomBarDropdownHeightResizeKeepsBottomAnchored(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1400, 850)
	a.prefs.SidebarEdge = "bottom"
	a.prefs.NoteListHidden = true
	a.savePrefs()
	settle(tt)

	trigger, ok := tt.Find("侧边栏")
	if !ok {
		t.Fatal("missing bottom sidebar dropdown trigger")
	}
	tt.ClickAt(trigger.X+trigger.W/2, trigger.Y+trigger.H/2)
	settle(tt)
	dlgBefore, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
	if !ok {
		t.Fatal("missing bottom sidebar dropdown dialog")
	}
	bottomBefore := dlgBefore.Bounds.Y + dlgBefore.Bounds.H

	grip, ok := tt.AccessByRole(ui.RoleSplitter, "调整下拉面板高度")
	if !ok {
		t.Fatal("missing bar-height-resizer")
	}
	cx, cy := grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	tt.Press(cx, cy)
	tt.Frame()
	tt.Release(cx, cy)
	settle(tt)
	if a.prefs.SidebarBarHeight != 0 {
		t.Fatal("clicking the dropdown edge disabled automatic height")
	}
	tt.Press(cx, cy)
	tt.Frame()
	tt.Move(cx, cy+80)
	tt.Frame()
	dlgDuring, ok := tt.AccessByRole(ui.RoleDialog, "侧边栏")
	if !ok {
		t.Fatal("bottom sidebar dropdown disappeared during height drag")
	}
	bottomDuring := dlgDuring.Bounds.Y + dlgDuring.Bounds.H
	if math.Abs(float64(bottomDuring-bottomBefore)) > 1.5 {
		t.Fatalf("bottom edge drifted during drag: before=%v during=%v bounds=%+v", bottomBefore, bottomDuring, dlgDuring.Bounds)
	}
	if dlgDuring.Bounds.H >= dlgBefore.Bounds.H-20 {
		t.Fatalf("height did not shrink during downward drag: before=%v during=%v", dlgBefore.Bounds.H, dlgDuring.Bounds.H)
	}
	tt.Release(cx, cy+80)
	settle(tt)
	grip, ok = tt.AccessByRole(ui.RoleSplitter, "调整下拉面板高度")
	if !ok {
		t.Fatal("missing dropdown edge after drag")
	}
	cy = grip.Bounds.Y + grip.Bounds.H/2
	for range 2 {
		tt.Press(cx, cy)
		tt.Frame()
		tt.Frame()
		tt.Release(cx, cy)
	}
	settle(tt)
	if a.prefs.SidebarBarHeight != 0 || a.floatShown.Height != dlgBefore.Bounds.H {
		t.Fatalf("double click did not restore automatic height: %g, saved %g", a.floatShown.Height, a.prefs.SidebarBarHeight)
	}
}

func TestFloatingSidebarResizerDoubleClickClampsX(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1000, 720)
	a.prefs.SidebarLeft = false
	a.prefs.NoteListHidden = true
	a.toggleSidebar()
	settle(tt)
	tt.Move(997, 360)
	settle(tt)
	if err := tt.Click("固定悬浮侧边栏"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	// Place the pinned sidebar near the left edge while note list is still on its left.
	a.prefs.FloatingSidebar.X = 120
	a.savePrefs()
	tt.Frame()
	grip, ok := tt.AccessByRole(ui.RoleSplitter, "调整侧边栏宽度")
	if !ok {
		t.Fatal("missing floating sidebar resizer")
	}
	x, y := grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	for range 2 {
		tt.Press(x, y)
		tt.Frame()
		tt.Release(x, y)
		tt.Frame()
	}
	settle(tt)
	saved, err := a.prefStore.Load()
	if err != nil || saved.FloatingSidebar == nil {
		t.Fatalf("reload prefs: %+v %v", saved, err)
	}
	if saved.FloatingSidebar.X < 6 {
		t.Fatalf("floating sidebar X went out of bounds after expand: %+v", saved.FloatingSidebar)
	}
}
