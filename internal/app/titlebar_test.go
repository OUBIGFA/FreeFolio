package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Windows keeps three 46-DIP caption buttons at the right of the client
// area, even with a hidden title bar. Tester does not draw those buttons.
var windowsTitleBar = ui.TitleBar{Height: 32, Right: 138}

func titleBarTestApp(t *testing.T, mode string, width int, bar ui.TitleBar) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTestApp(t)
	tt.SetTitleBar(bar)
	tt.SetSize(width, 760)
	switch mode {
	case "folded":
		a.sidebarHidden = true
	case "focus":
		a.toggleFocus()
	case "split", "split-folded", "split-vertical":
		a.openSplit(a.state.ActiveSpace(), "Journal/Ideas.md", false, false)
		a.sidebarHidden = mode == "split-folded"
		a.split.vertical = mode == "split-vertical"
	}
	settle(tt)
	if mode == "focus" {
		tt.Move(float32(width)/2, 16)
		tt.Advance(time.Second)
		tt.Frame()
	}
	return a, tt
}

func TestTitleBarControlsStayClear(t *testing.T) {
	for _, profile := range []struct {
		name string
		bar  ui.TitleBar
	}{
		{"windows", windowsTitleBar},
		{"macos", ui.TitleBar{Height: 46, Left: 78}},
		{"fullscreen", ui.TitleBar{}},
	} {
		for _, mode := range []string{"normal", "folded", "focus", "split", "split-folded", "split-vertical"} {
			for _, width := range []int{640, 1240} {
				t.Run(fmt.Sprintf("%s/%s/%d", profile.name, mode, width), func(t *testing.T) {
					a, tt := titleBarTestApp(t, mode, width, profile.bar)
					labels := []string{"后退", "前进", "重新载入", "文档路径", "添加分屏", "更多格式", "更多"}
					if a.focus {
						labels = []string{"退出专注模式"}
					} else if a.split != nil {
						labels = []string{"分屏 1 文档路径", "分屏 2 文档路径", "添加分屏", "关闭分屏 1", "关闭分屏 2"}
						if a.folded() {
							labels = append(labels, "展开导航栏", "更多")
						}
					}
					for _, label := range labels {
						r, ok := tt.Find(label)
						if !ok || r.W <= 0 || r.H <= 0 {
							t.Fatalf("%q is missing or empty: %+v", label, r)
						}
						if r.Y < profile.bar.Height && (r.X < profile.bar.Left || r.X+r.W > float32(width)-profile.bar.Right) {
							t.Errorf("%q overlaps native window controls: bounds %+v, title bar %+v", label, r, profile.bar)
						}
					}
				})
			}
		}
	}
}

func TestWindowsTitleBarFullscreen(t *testing.T) {
	_, tt := titleBarTestApp(t, "folded", 1240, windowsTitleBar)
	// Display scaling must not turn the native button reserve into pixels.
	tt.SetScale(1.5)
	before, ok := tt.Find("更多")
	if !ok || before.X+before.W > 1240-windowsTitleBar.Right {
		t.Fatalf("toolbar overlaps caption buttons at 150%% scale: %+v", before)
	}
	if err := tt.Click("更多"); err != nil || !tt.HasText("设置") {
		t.Fatalf("toolbar menu did not open: %v", err)
	}
	tt.CloseMenu()
	tt.SetTitleBar(ui.TitleBar{})
	after, ok := tt.Find("更多")
	if !ok || after.X-before.X < windowsTitleBar.Right-navigationRailWidth-1 {
		t.Fatalf("fullscreen did not reclaim caption space: before %+v, after %+v", before, after)
	}
	tt.SetTitleBar(windowsTitleBar)
	restored, ok := tt.Find("更多")
	if !ok || restored.X+restored.W > 1240-windowsTitleBar.Right {
		t.Fatalf("leaving fullscreen overlaps caption buttons: %+v", restored)
	}
}

func TestWindowsTitleBarSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the Windows title bar layout")
	for _, mode := range []string{"normal", "folded", "focus", "split", "split-folded"} {
		for _, width := range []int{640, 1240} {
			name := fmt.Sprintf("%s-%d", mode, width)
			t.Run(name, func(t *testing.T) {
				_, tt := titleBarTestApp(t, mode, width, windowsTitleBar)
				savePNG(t, filepath.Join(dir, "windows-titlebar-"+name+".png"), tt)
			})
		}
	}
}

func TestWorkspaceControlsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render sidebar and split controls")
	a, tt := titleBarTestApp(t, "normal", 1440, windowsTitleBar)
	a.prefs.SidebarEdge = "top"
	a.qa.open = true
	for _, left := range []bool{false, true} {
		a.prefs.SidebarLeft, a.prefs.OneBotLeft = left, left
		settle(tt)
		checkEditorTitle(t, tt, "Welcome.md", mainBarHeight)
		savePNG(t, filepath.Join(dir, fmt.Sprintf("workspace-title-chat-left-%t.png", left)), tt)
	}
	for _, left := range []bool{false, true} {
		for _, mode := range []string{"normal", "folded", "split", "split-folded"} {
			name := fmt.Sprintf("%s-%s", map[bool]string{false: "right", true: "left"}[left], mode)
			t.Run(name, func(t *testing.T) {
				a, tt := titleBarTestApp(t, mode, 1240, windowsTitleBar)
				a.prefs.SidebarLeft = left
				settle(tt)
				savePNG(t, filepath.Join(dir, "workspace-controls-"+name+".png"), tt)
			})
		}
	}
}

func TestLongDocumentNameKeepsToolbarReachable(t *testing.T) {
	for _, left := range []bool{false, true} {
		a, tt := titleBarTestApp(t, "folded", 640, windowsTitleBar)
		a.prefs.SidebarLeft = left
		a.doc.rel = "这是一篇标题很长很长的文档用于检查窄窗口中的工具栏不会丢失任何操作按钮.arcmd"
		settle(tt)
		for _, label := range []string{"文档路径", "更多格式", "更多"} {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.X+r.W > 640-windowsTitleBar.Right {
				t.Fatalf("left=%v: %s is unreachable: %+v", left, label, r)
			}
		}
	}
}

func TestLongTitleSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render long document names")
	for _, width := range []int{640, 1240} {
		a, tt := titleBarTestApp(t, "folded", width, windowsTitleBar)
		a.doc.rel = "这是一篇标题很长很长的文档用于检查窄窗口中的工具栏不会丢失任何操作按钮.arcmd"
		settle(tt)
		savePNG(t, filepath.Join(dir, fmt.Sprintf("long-title-%d.png", width)), tt)
	}
}

// The resizer spans the window, so its tip has no room above or below it:
// it shows beside the line at the pointer's height, toward the document,
// never over the toolbar's controls next to the line.
func TestSidebarResizerTipStaysOffTheToolbar(t *testing.T) {
	for _, left := range []bool{true, false} {
		a, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
		a.prefs.SidebarLeft = left
		settle(tt)
		line, ok := tt.Find("调整侧边栏宽度")
		if !ok {
			t.Fatal("no resizer")
		}
		tt.Move(line.X+line.W/2, 300)
		tt.Advance(time.Second)
		tt.Frame()
		tip, ok := tt.Find("拖动调整宽度；双击恢复默认，默认宽度时双击展开到最宽")
		if !ok {
			t.Fatalf("left=%v: the resizer's tip does not show", left)
		}
		for _, label := range []string{"更多格式", "更多", "问答"} {
			r, _ := tt.Find(label)
			if tip.X < r.X+r.W && r.X < tip.X+tip.W && tip.Y < r.Y+r.H && r.Y < tip.Y+tip.H {
				t.Errorf("left=%v: tip %+v covers %q %+v", left, tip, label, r)
			}
		}
		if tip.Y > 300 || tip.Y+tip.H < 300 {
			t.Errorf("left=%v: tip %+v is not at the pointer's height", left, tip)
		}
		if left && tip.X < line.X || !left && tip.X+tip.W > line.X+line.W {
			t.Errorf("left=%v: tip %+v is not on the document's side of %+v", left, tip, line)
		}
	}
}

// The brand leads the window; the history's buttons share the sidebar's
// search row while it is docked and return to the toolbar
// when it folds; the navigation rail owns the expansion button.
func TestToolbarAndSidebarControlsFollowTheSidebar(t *testing.T) {
	for _, left := range []bool{true, false} {
		a, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
		a.prefs.SidebarLeft = left
		settle(tt)
		search, _ := tt.Find("搜索或打开文档")
		back, _ := tt.Find("后退")
		reload, _ := tt.Find("重新载入")
		sort, _ := tt.Find("排序方式")
		if math.Abs(float64(back.Y+back.H/2-search.Y-search.H/2)) > 1 || reload.X+reload.W > search.X || sort.X < search.X+search.W {
			t.Errorf("left=%v: history %+v..%+v and sort %+v do not flank the search field %+v", left, back, reload, sort, search)
		}
		path, _ := tt.Find("文档路径")
		logo, ok := tt.Find("FreeFolio")
		if !ok || logo.Y > 40 || logo.X > path.X {
			t.Errorf("left=%v: brand %+v does not lead the toolbar (path %+v)", left, logo, path)
		}
		if err := tt.Click("收起侧边栏"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		show, ok := tt.Find("展开导航栏")
		more, _ := tt.Find("更多")
		back, _ = tt.Find("后退")
		if !ok || back.Y > 40 {
			t.Fatalf("left=%v: folded, toggle %v %+v, back %+v", left, ok, show, back)
		}
		if show.Y < mainBarHeight || left && show.X+show.W > navigationRailWidth || !left && show.X < 1240-navigationRailWidth {
			t.Errorf("left=%v: the toggle %+v is not on the sidebar's side (back %+v, more %+v)", left, show, back, more)
		}
	}
}

// Compact controls must remain usable at the minimum width on either side.
func TestSidebarActionRowFitsAtEveryWidth(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	for _, width := range []float32{sidebarMin, 247, 248, sidebarWidth, 300, 400, sidebarMax} {
		for _, left := range []bool{true, false} {
			for _, language := range []string{"zh-Hans", "en"} {
				a, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
				a.prefs.SidebarWidth, a.prefs.SidebarLeft = width, left
				a.prefs.Language = language
				a.applyLanguage()
				settle(tt)
				bar, ok := tt.AccessByRole(ui.RoleToolbar, i18n.T("侧边栏工具栏"))
				if !ok {
					t.Fatalf("width=%g left=%v: missing bottom utility bar", width, left)
				}
				last, center := bar.Bounds.X, float32(0)
				// A narrow sidebar merges New Document and New Whiteboard
				// into one "新建" menu button.
				labels := []string{"后退", "前进", "重新载入", "搜索或打开文档", "新建便签", "新建文档", "新建白板", "排序方式"}
				if width < 300 {
					labels = []string{"后退", "前进", "重新载入", "搜索或打开文档", "新建便签", "新建", "排序方式"}
				}
				for _, label := range labels {
					r, ok := tt.Find(i18n.T(label))
					if !ok || r.W < 28 || r.H < 28 || r.X < last || r.X+r.W > bar.Bounds.X+bar.Bounds.W+0.5 ||
						r.Y < bar.Bounds.Y || r.Y+r.H > bar.Bounds.Y+bar.Bounds.H+0.5 {
						t.Fatalf("width=%g left=%v: %s is clipped or overlaps: %+v (previous right=%g bar=%+v)", width, left, label, r, last, bar.Bounds)
					}
					if center != 0 && math.Abs(float64(r.Y+r.H/2-center)) > 1 {
						t.Fatalf("width=%g left=%v: %s is on another row: %+v", width, left, label, r)
					}
					last, center = r.X+r.W, r.Y+r.H/2
				}
				if err := tt.Click(i18n.T("搜索或打开文档")); err != nil || !a.palette.open {
					t.Fatalf("compact search is unusable: %v", err)
				}
			}
		}
	}
}

// Moving the sidebar must not push the brand into the document's column,
// duplicate it, or let it cover native controls or the sidebar toggle.
func TestBrandStaysAtWindowStart(t *testing.T) {
	for _, profile := range []struct {
		name string
		bar  ui.TitleBar
	}{
		{"windows", windowsTitleBar},
		{"macos", ui.TitleBar{Height: 46, Left: 78}},
	} {
		for _, sidebarWidth := range []float32{220, 480} {
			t.Run(fmt.Sprintf("%s/sidebar-%g", profile.name, sidebarWidth), func(t *testing.T) {
				a, tt := titleBarTestApp(t, "normal", 1240, profile.bar)
				a.prefs.SidebarWidth = sidebarWidth
				for _, left := range []bool{true, false, true} {
					a.prefs.SidebarLeft = left
					for _, mode := range []string{"normal", "folded", "trash"} {
						folded := mode == "folded"
						a.trashView.open = false
						if mode == "trash" {
							a.trashView.openTrash()
						}
						a.sidebarHidden = folded
						settle(tt)
						logo, ok := tt.Find("FreeFolio")
						startExtra := float32(0)
						if folded && left {
							startExtra = navigationRailWidth
						}
						if !ok || logo.X < profile.bar.Left || logo.X > profile.bar.Left+64+startExtra || logo.Y < 0 || logo.Y+logo.H > 52 {
							t.Errorf("left=%v mode=%s: brand is not at the window start: %+v", left, mode, logo)
						}
						count := 0
						for _, info := range tt.AccessAll() {
							if info.Name == "FreeFolio" {
								count++
							}
						}
						if count != 1 {
							t.Errorf("left=%v mode=%s: got %d brands, want one", left, mode, count)
						}
						if left && mode != "trash" {
							label := "收起侧边栏"
							if folded {
								label = "展开导航栏"
							}
							toggle, found := tt.Find(label)
							if !found || !folded && (toggle.X < logo.X+logo.W || toggle.X+toggle.W > sidebarWidth) || folded && toggle.Y < logo.Y+logo.H {
								t.Errorf("left=%v folded=%v: brand %+v overlaps or clips the sidebar toggle %+v", left, folded, logo, toggle)
							}
						}
					}
				}
			})
		}
	}
}

func checkEditorTitle(t *testing.T, tt *ui.Tester, name string, height float32) {
	t.Helper()
	page, ok := tt.Find(i18n.T("文档"))
	if !ok {
		t.Fatal("missing editor")
	}
	for _, item := range tt.AccessAll() {
		r := item.Bounds
		if item.Name == name && r.Y < height {
			// The caption and the borderless writing surface share a center.
			if r.W <= 0 || math.Abs(float64(r.X+r.W/2-(page.X+page.W/2))) > 1 {
				t.Fatalf("title %+v not centered over editor %+v", r, page)
			}
			return
		}
	}
	t.Fatalf("missing title %q", name)
}

func TestSourceToggleKeepsToolPosition(t *testing.T) {
	a, tt := titleBarTestApp(t, "normal", 640, windowsTitleBar)
	a.prefs.Language = "en"
	a.applyLanguage()
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	name := i18n.T("Markdown 源码")
	check := func() {
		t.Helper()
		settle(tt)
		initial, ok := tt.Find(name)
		if !ok {
			t.Fatal("missing source toggle")
		}
		for _, source := range []bool{true, false} {
			tt.ClickAt(initial.Center().X, initial.Center().Y)
			settle(tt)
			current, found := tt.Find(name)
			if !found || a.doc.source != source || current != initial {
				t.Fatalf("source=%t, toolbar toggle moved from %v to %v", a.doc.source, initial, current)
			}
		}
	}
	for _, left := range []bool{false, true} {
		a.prefs.SidebarLeft = left
		for _, width := range []int{640, 720, 800, 900, 1080, 1440} {
			tt.SetSize(width, 760)
			check()
			if !left && width == 640 {
				checkEditorTitle(t, tt, "Welcome.md", mainBarHeight)
			}
		}
	}
	if !a.openSystemFile(externalFile(t, "Weekend.md", "# Weekend")) {
		t.Fatal("could not open file browser")
	}
	check()
}

func TestDocumentTitleTracksEditor(t *testing.T) {
	a, tt := titleBarTestApp(t, "normal", 1440, windowsTitleBar)
	for _, edge := range []string{"", "top", "bottom"} {
		for _, left := range []bool{false, true} {
			a.prefs.SidebarEdge, a.prefs.SidebarLeft = edge, left
			a.prefs.OneBotLeft = left
			a.qa.open = edge != ""
			settle(tt)
			checkEditorTitle(t, tt, "Welcome.md", mainBarHeight)
		}
	}
}

// The title follows the page's center, independently of the width taken
// by caption buttons and document actions; those actions hug the right.
func TestLeftSidebarTitleCentersOverPage(t *testing.T) {
	// Exercise both tool placements as the sidebar takes more room.
	for _, profile := range []struct {
		name   string
		bar    ui.TitleBar
		widths []int
	}{
		{"windows", windowsTitleBar, []int{1740, 1840}},
		{"macos", ui.TitleBar{Height: 46, Left: 78}, []int{1380, 1640}},
	} {
		for _, width := range profile.widths {
			t.Run(fmt.Sprintf("%s/%d", profile.name, width), func(t *testing.T) {
				a, tt := titleBarTestApp(t, "normal", width, profile.bar)
				a.prefs.SidebarLeft = true
				for _, sidebarWidth := range []float32{220, 480} {
					a.prefs.SidebarWidth = sidebarWidth
					settle(tt)
					findToolbarTitle := func() (ui.Rect, bool) {
						addr, ok := tt.Find("文档路径")
						if !ok {
							return ui.Rect{}, false
						}
						for _, info := range tt.AccessAll() {
							b := info.Bounds
							if info.Name == "Welcome.md" && b.Y < addr.Y+addr.H+2 && b.X >= addr.X-1 {
								return b, true
							}
						}
						return ui.Rect{}, false
					}
					title, found := findToolbarTitle()
					page, ok := tt.Find("文档")
					if !ok {
						t.Fatal("missing editor")
					}
					center := page.X + page.W/2
					if !found || math.Abs(float64(title.X+title.W/2-center)) > 1 {
						t.Errorf("sidebar=%g: title %+v is not centered over the page at %g", sidebarWidth, title, center)
					}
					// Closing the document is the last action.
					more, found := tt.Find("关闭文档")
					right := float32(width) - profile.bar.Right
					if !found || more.X+more.W > right || right-(more.X+more.W) > 8.5 {
						t.Errorf("sidebar=%g: toolbar actions %+v are not at the right edge before native controls at %g", sidebarWidth, more, right)
					}
					a.doc.ed.ReplaceText(nil, "editing ")
					tt.Frame()
					title, found = findToolbarTitle()
					if !a.doc.dirty() || tt.HasText("已修改") || !found || math.Abs(float64(title.X+title.W/2-center)) > 1 {
						t.Errorf("sidebar=%g: autosave dirty state unexpected or displaced title %+v from %g", sidebarWidth, title, center)
					}
					a.prefs.NoAutosave = true
					tt.Frame()
					title, found = findToolbarTitle()
					if !tt.HasText("已修改") || !found || math.Abs(float64(title.X+title.W/2-center)) > 1 {
						t.Errorf("sidebar=%g: save status displaced the title %+v from %g", sidebarWidth, title, center)
					}
					a.prefs.NoAutosave = false
					a.flushCurrent()
				}
			})
		}
	}
}

func TestSidebarBrandSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render sidebar brand placement")
	for _, side := range []string{"left", "right"} {
		for _, mode := range []string{"normal", "folded", "trash", "settings"} {
			t.Run(side+"/"+mode, func(t *testing.T) {
				a, tt := titleBarTestApp(t, mode, 1240, windowsTitleBar)
				a.prefs.SidebarLeft = side == "left"
				if mode == "trash" {
					a.trashView.openTrash()
				} else if mode == "settings" {
					a.openSettings(tabAppearance)
				}
				settle(tt)
				savePNG(t, filepath.Join(dir, "sidebar-brand-"+side+"-"+mode+".png"), tt)
			})
		}
	}
}

func TestBrandStaysAtTopLeftWithLeftOneBot(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, profile := range []struct {
		name string
		bar  ui.TitleBar
	}{
		{"windows", windowsTitleBar},
		{"macos", ui.TitleBar{Height: 46, Left: 78}},
	} {
		for _, width := range []float32{sidebarMin, sidebarWidth, sidebarMax} {
			t.Run(fmt.Sprintf("%s/%g", profile.name, width), func(t *testing.T) {
				for _, mode := range []string{"normal", "split"} {
					t.Run(mode, func(t *testing.T) {
						a, tt := titleBarTestApp(t, mode, 1400, profile.bar)
						setupOneBot(a, "key")
						a.prefs.SidebarWidth = width
						a.prefs.SidebarLeft = false
						a.prefs.OneBotLeft = true
						a.qa.open = true
						settle(tt)
						logo, ok := tt.Find("FreeFolio")
						if !ok {
							t.Fatal("missing brand at window top-left")
						}
						if logo.X < profile.bar.Left || logo.X > profile.bar.Left+64 || logo.Y < 0 || logo.Y+logo.H > mainBarHeight {
							t.Fatalf("brand %+v is not at the window top-left (bar=%+v)", logo, profile.bar)
						}
						if logo.X+logo.W > 1400-width {
							t.Fatalf("brand %+v moved into the right sidebar (sidebar starts at %g)", logo, 1400-width)
						}
						for _, label := range []string{"收起侧边栏", "侧边栏位置", "OneBot 菜单", "关闭 OneBot"} {
							control, found := tt.Find(label)
							if found && logo.X < control.X+control.W && control.X < logo.X+logo.W &&
								logo.Y < control.Y+control.H && control.Y < logo.Y+logo.H {
								t.Fatalf("brand %+v overlaps %s %+v", logo, label, control)
							}
						}
						count := 0
						for _, text := range tt.Texts() {
							if text == "FreeFolio" {
								count++
							}
						}
						if count != 1 {
							t.Fatalf("got %d brands, want one", count)
						}
						if dir != "" {
							savePNG(t, filepath.Join(dir, fmt.Sprintf("brand-onebot-left-%s-%g-%s.png", profile.name, width, mode)), tt)
						}
					})
				}
			})
		}
	}
	// Right sidebar in split mode without OneBot also keeps a single brand at window top-left.
	a, tt := titleBarTestApp(t, "split", 1400, windowsTitleBar)
	a.prefs.SidebarLeft = false
	settle(tt)
	logo, ok := tt.Find("FreeFolio")
	if !ok || logo.X < 0 || logo.X > 64 || logo.Y < 0 || logo.Y+logo.H > mainBarHeight {
		t.Fatalf("split right-sidebar brand %+v is not at window top-left", logo)
	}
}

// Keep a three-digit count for the narrow footer without depending on the welcome note.
func setWordCountFixture(a *App) {
	a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown(strings.Repeat("example ", 148)))
}

func TestWordCountPlacementAndGoalPopover(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	for _, width := range []float32{sidebarMin, sidebarWidth, 350, sidebarMax} {
		for _, left := range []bool{false, true} {
			for _, language := range []string{"zh-Hans", "en"} {
				a, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
				a.prefs.SidebarWidth, a.prefs.SidebarLeft = width, left
				a.prefs.Language = language
				a.applyLanguage()
				setWordCountFixture(a)
				a.doc.ed.SetGoal(500)
				a.doc.ed.SetSelection(0, 7)
				settle(tt)
				wordLabel := fmt.Sprintf(i18n.T("已选 %d / %d 字"), 1, 148)
				utility, utilityOK := tt.AccessByRole(ui.RoleToolbar, i18n.T("侧边栏工具栏"))
				spaces, spacesOK := tt.AccessByRole(ui.RoleGroup, i18n.T("空间栏"))
				if !utilityOK || !spacesOK {
					t.Fatalf("width=%g left=%v lang=%s: missing bottom bar (%v) or space bar (%v)", width, left, language, utilityOK, spacesOK)
				}
				wordRect, wordFound := tt.Find(wordLabel)
				if !wordFound {
					t.Fatalf("width=%g left=%v lang=%s: missing word button %q", width, left, language, wordLabel)
				}
				if wordRect.Y < utility.Bounds.Y || wordRect.Y+wordRect.H > utility.Bounds.Y+utility.Bounds.H+0.5 ||
					wordRect.X < utility.Bounds.X || wordRect.X+wordRect.W > spaces.Bounds.X {
					t.Fatalf("width=%g left=%v lang=%s: word button %+v outside bottom bar left [%+v] before spaces %+v", width, left, language, wordRect, utility.Bounds, spaces.Bounds)
				}
				last := spaces.Bounds.X + spaces.Bounds.W
				center := wordRect.Y + wordRect.H/2
				for _, label := range []string{"立即同步", "云端同步", "打开文件", "最近删除", "设置"} {
					r, found := tt.Find(i18n.T(label))
					if !found || r.W < 26 || r.H < 26 || r.X < last || r.X+r.W > utility.Bounds.X+utility.Bounds.W+0.5 {
						t.Fatalf("width=%g left=%v lang=%s: %s out of bounds: %+v (prevRight=%g bar=%+v)", width, left, language, label, r, last, utility.Bounds)
					}
					last = r.X + r.W
					if math.Abs(float64(r.Y+r.H/2-center)) > 2 {
						t.Fatalf("width=%g left=%v lang=%s: %s misaligned vertically: %+v", width, left, language, label, r)
					}
				}
			}
		}
	}

	// Custom word goal popover opens above the bottom bar word button inside the window.
	a, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
	setWordCountFixture(a)
	settle(tt)
	wordBefore, ok := tt.Find("148 字")
	utility, utilityOK := tt.AccessByRole(ui.RoleToolbar, i18n.T("侧边栏工具栏"))
	if !ok || !utilityOK || wordBefore.Y < utility.Bounds.Y || wordBefore.Y+wordBefore.H > utility.Bounds.Y+utility.Bounds.H+0.5 {
		t.Fatalf("expected bottom bar word count, got %+v ok=%v bar=%+v", wordBefore, ok, utility.Bounds)
	}
	if err := tt.Click("148 字"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("字数目标", "自定义"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	setBtn, ok := tt.Find("设定")
	if !ok || setBtn.Y+setBtn.H >= wordBefore.Y || setBtn.Y < 0 {
		t.Fatalf("sidebar goal popover did not open above word button: set=%+v word=%+v", setBtn, wordBefore)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	// File browsing mode places the word count right of the left brand icon.
	file := externalFile(t, "Sample.md", "# Title\n\nOne two three\n")
	if !a.openSystemFile(file) {
		t.Fatal("open external file")
	}
	settle(tt)
	wordFile, ok := tt.Find("4 字")
	strip, hasStrip := tt.Find("已打开的文件")
	srcBtn, hasSrc := tt.Find("Markdown 源码")
	if !ok || !hasStrip || !hasSrc {
		t.Fatalf("missing file mode controls: word=%v strip=%v src=%v", ok, hasStrip, hasSrc)
	}
	if wordFile.Y > 44 || wordFile.X < 28 || wordFile.X+wordFile.W > strip.X || wordFile.X > srcBtn.X {
		t.Fatalf("file mode word count %+v is not right of brand before tabs %+v / tools %+v", wordFile, strip, srcBtn)
	}
	if err := tt.Click("4 字"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("字数目标", "自定义"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	setFileBtn, ok := tt.Find("设定")
	if !ok || setFileBtn.Y <= wordFile.Y || setFileBtn.Y+setFileBtn.H > 760 {
		t.Fatalf("file mode goal popover did not open below word button: set=%+v word=%+v", setFileBtn, wordFile)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if _, ok := tt.Find("4 字"); ok {
		t.Fatal("file mode word count stayed visible in source mode")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if _, ok := tt.Find("4 字"); !ok {
		t.Fatal("file mode word count did not return after leaving source mode")
	}
	a.prefs.Files.KeepOpen = true
	a.closeFileTab(a.fileTabShown())
	tt.Frame()
	if _, ok := tt.Find("4 字"); ok {
		t.Fatal("empty file browser showed word count")
	}
}

type testCaption struct {
	fullscreen, maximized bool
	minimized, closed     int
}

func (w *testCaption) IsFullScreen() bool { return w.fullscreen }
func (w *testCaption) IsMaximized() bool  { return w.maximized }
func (w *testCaption) Minimize()          { w.minimized++ }
func (w *testCaption) ToggleMaximize()    { w.maximized = !w.maximized }
func (w *testCaption) Close()             { w.closed++ }

// Ported from upstream a51bce7: on KDE Wayland FreeFolio draws the window
// controls itself; they stay reachable over every layout, hide in full
// screen, and the top bars keep clear of them.
func TestClientCaptionStaysReachable(t *testing.T) {
	for _, mode := range []string{"normal", "folded", "focus", "split", "split-folded"} {
		for _, width := range []int{640, 1240} {
			t.Run(fmt.Sprintf("%s/%d", mode, width), func(t *testing.T) {
				a, tt := titleBarTestApp(t, mode, width, ui.TitleBar{})
				w := &testCaption{}
				a.testCaptionWindow = w
				settle(tt)
				if mode == "focus" {
					tt.Move(float32(width)/2, 16)
					tt.Advance(time.Second)
					tt.Frame()
				}
				caption, ok := tt.Find("关闭窗口")
				if !ok {
					t.Fatal("missing client close button")
				}
				left := float32(width) - a.captionWidth()
				for _, label := range []string{"最小化窗口", "最大化窗口", "关闭窗口"} {
					r, ok := tt.Find(label)
					if !ok || r.W < 30 || r.X < left || r.X+r.W > float32(width) || r.Y+r.H > captionBand {
						t.Fatalf("%q outside the caption area: %+v", label, r)
					}
				}
				labels := []string{"后退", "前进", "重新载入", "文档路径", "更多格式", "更多"}
				if a.focus {
					labels = []string{"退出专注模式"}
				} else if a.split != nil {
					labels = []string{"分屏 1 文档路径", "分屏 2 文档路径", "关闭分屏 1", "关闭分屏 2"}
				}
				for _, label := range labels {
					r, ok := tt.Find(label)
					if !ok || r.W <= 0 {
						continue // narrow layouts may fold a control into a menu
					}
					if r.Y < caption.Y+caption.H && r.X+r.W > left {
						t.Errorf("%q overlaps the client window controls: %+v (controls from x=%v)", label, r, left)
					}
				}
			})
		}
	}

	a, tt := titleBarTestApp(t, "split", 640, ui.TitleBar{})
	w := &testCaption{}
	a.testCaptionWindow = w
	settle(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("最大化窗口")
	click("还原窗口")
	if w.maximized {
		t.Fatal("restore did not leave maximized mode")
	}
	a.trashView.openTrash()
	settle(tt)
	a.qa.open = true
	settle(tt)
	click("最小化窗口")
	click("关闭窗口")
	if w.minimized != 1 || w.closed != 1 {
		t.Fatalf("caption actions: minimize=%d, close=%d", w.minimized, w.closed)
	}
	w.fullscreen = true
	tt.Frame()
	if _, ok := tt.Find("关闭窗口"); ok {
		t.Fatal("caption buttons remain visible in fullscreen")
	}
	if a.captionWidth() != 0 {
		t.Fatal("full screen still reserves caption room")
	}
}
