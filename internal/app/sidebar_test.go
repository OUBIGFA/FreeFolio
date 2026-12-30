package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestSpaceHeaderHoverRequiresPins(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			sp := a.state.ActiveSpace()
			sp.Pinned = nil
			for _, pinned := range []bool{false, true} {
				if pinned {
					a.togglePin(sp, "Welcome.md")
				}
				tt.Move(400, 400)
				settle(tt)
				r, ok := tt.Find("空间标题")
				if !ok {
					t.Fatal("space header missing")
				}
				// Sample the header's blank padding, away from text and menu icons.
				x, y := int(r.X+r.W/2), int(r.Y+3)
				before := tt.Image().RGBAAt(x, y)
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				settle(tt)
				after := tt.Image().RGBAAt(x, y)
				if changed := before != after; changed != pinned {
					t.Fatalf("pinned=%v header hover changed=%v", pinned, changed)
				}
			}
		})
	}
}

func TestSidebarHierarchyAlignsFilesAndFolders(t *testing.T) {
	app, tester := newTestApp(t)
	spaceID := addSpace(t, app, "工作笔记", map[string]string{
		"📝 总览.md":               "",
		"📁 项目/📝 本周计划.md":        "",
		"📁 项目/📁 参考资料/📝 访谈记录.md": "",
	})
	app.switchSpace(spaceID)
	space := app.state.ActiveSpace()
	space.SetExpanded("📁 项目", true)
	space.SetExpanded("📁 项目/📁 参考资料", true)
	app.open("📁 项目/📝 本周计划.md")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tester)
	labelX := func(name string) float32 {
		t.Helper()
		bounds, found := tester.Find(name)
		if !found || bounds.W <= 0 || bounds.H <= 0 {
			t.Fatalf("missing visible tree label %q: %v", name, bounds)
		}
		return bounds.X
	}
	parent, child, grandchild := labelX("项目"), labelX("本周计划.md"), labelX("访谈记录.md")
	if rootFile, subfolder := labelX("总览.md"), labelX("参考资料"); rootFile != parent || subfolder != child {
		t.Errorf("siblings use different name columns: root file/folder %.0f/%.0f, nested file/folder %.0f/%.0f", rootFile, parent, child, subfolder)
	}
	if child-parent < 12 || grandchild-child != child-parent {
		t.Errorf("inconsistent indentation: parent %.0f, child %.0f, grandchild %.0f", parent, child, grandchild)
	}
	for name, level := range map[string]int{"📁 项目": 1, "📝 本周计划.md": 2, "📁 参考资料": 2, "📝 访谈记录.md": 3} {
		if item, found := tester.AccessByRole(ui.RoleTreeItem, name); !found || item.Level != level {
			t.Errorf("%q has accessible level %d, want %d", name, item.Level, level)
		}
	}
	if os.Getenv("FREEFOLIO_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, "sidebar hierarchy"), "sidebar-hierarchy.png"), tester)
	}
}

func TestSidebarCurrentDocumentHasNoAccentRail(t *testing.T) {
	app, tester := newTestApp(t)
	app.open("Journal/Ideas.md")
	settle(tester)
	item, found := tester.AccessByRole(ui.RoleTreeItem, "Ideas.md")
	if !found || !item.Selected {
		t.Fatal("the open document must remain selected")
	}
	start := int(item.Bounds.X) + rowIndent
	center := int(item.Bounds.Y + item.Bounds.H/2)
	frame := tester.Image()
	if frame.RGBAAt(start+2, center) != frame.RGBAAt(start+7, center) {
		t.Fatal("an accent rail interrupts the selected row fill")
	}
}

func TestSidebarDoubleClickDoesNotRename(t *testing.T) {
	for _, name := range []string{"Journal", "Ideas.md"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			sp := a.state.ActiveSpace()
			for click := 1; click <= 2; click++ {
				if err := tt.Click(name); err != nil {
					t.Fatal(err)
				}
				if a.renaming != "" || tt.Focused("名称") {
					t.Fatalf("click %d started renaming %q", click, a.renaming)
				}
				if name == "Journal" {
					if sp.IsExpanded("Journal") != (click == 2) {
						t.Fatalf("click %d did not toggle the folder", click)
					}
				} else if a.doc == nil || a.doc.rel != "Journal/Ideas.md" {
					t.Fatalf("click %d did not open the document", click)
				}
			}
			// Renaming remains an explicit action in the row's menu.
			if err := tt.RightClick(name); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem("重命名"); err != nil {
				t.Fatal(err)
			}
			if a.renaming == "" || !tt.Focused("名称") {
				t.Fatal("the context menu did not focus the rename field")
			}
		})
	}
}

func TestSidebarWidthAndPinning(t *testing.T) {
	a, tt := newTestApp(t)
	back, ok := tt.Find("新建空间")
	settings, settingsOK := tt.Find("设置")
	deltaY := (back.Y + back.H/2) - (settings.Y + settings.H/2)
	if deltaY < 0 {
		deltaY = -deltaY
	}
	if !ok || !settingsOK || back.Y < 700 || deltaY > 1.5 || a.sidebarHidden {
		t.Fatalf("default bottom actions: new=%+v settings=%+v hidden=%v", back, settings, a.sidebarHidden)
	}
	tt.Click("收起侧边栏")
	tt.Advance(time.Second)
	folded, _ := tt.Find("文档路径")
	tt.Move(1197, 400)
	if !a.peek {
		t.Fatal("edge hover did not start opening without another input")
	}
	// Cross into the panel before its opening animation has finished.
	tt.Move(1020, 400)
	tt.Advance(time.Second)
	if !a.peek || !tt.HasText("Journal") {
		t.Fatal("moving ahead of the animation closed the panel")
	}
	floating, _ := tt.Find("文档路径")
	if floating != folded {
		t.Fatalf("peek moved the document: %+v -> %+v", folded, floating)
	}
	tt.Move(500, 400)
	tt.Advance(peekDelay / 2)
	tt.Move(1020, 400)
	tt.Advance(peekDelay)
	if !a.peek {
		t.Fatal("briefly leaving the floating panel made it disappear")
	}
	if err := tt.Click("停靠侧边栏"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Move(900, 400)
	tt.Advance(time.Second)
	if a.sidebarHidden || a.peek || !tt.HasText("Journal") {
		t.Fatal("pinned sidebar did not remain open")
	}
}

func TestSidebarPeekRenameAndModal(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Move(1197, 400)
	if !a.peek || !tt.HasText("Journal") {
		t.Fatal("reduced-motion peek did not open immediately")
	}
	if err := tt.RightClick("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	tt.Move(450, 400)
	tt.Advance(time.Second)
	if err := tt.ChooseMenuItem("重命名"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.peek || !tt.Focused("名称") {
		t.Fatal("rename lost its floating sidebar or focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.peek || a.renaming != "" {
		t.Fatal("canceling rename did not release the sidebar")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Move(1197, 400)
	if a.peek || !a.palette.open {
		t.Fatal("edge hover opened a sidebar behind the command bar")
	}
}

func TestSpaceSwitchWhilePeeking(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil // a favorite would stay open across the switch
	first := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(time.Second)
	tt.Move(1197, 400)
	tt.Advance(time.Second)
	if err := tt.Click("切换到 Work"); err != nil {
		t.Fatal(err)
	}
	if a.state.ActiveSpace() != work || a.doc != nil || !a.sidebarHidden || !a.peek {
		t.Fatal("space switch changed the peek mode or showed another space's document")
	}
	if err := tt.Click("切换到 Personal"); err != nil {
		t.Fatal(err)
	}
	if a.state.ActiveSpace() != first || a.doc.rel != "Welcome.md" || !a.peek {
		t.Fatal("switching back did not restore Personal in the floating sidebar")
	}
	tt.Move(900, 400)
	tt.Advance(time.Second)
	if a.peek || !a.sidebarHidden || tt.HasText("Journal") {
		t.Fatal("space switch pinned the floating sidebar")
	}
}

func TestSpaceBarHoldToReorder(t *testing.T) {
	for _, edge := range []string{"left", "right", "top", "bottom", "rail"} {
		t.Run(edge, func(t *testing.T) {
			app, tester := newTestApp(t)
			if edge == "top" || edge == "bottom" {
				app.prefs.SidebarEdge = edge
			} else {
				app.prefs.SidebarEdge = ""
				app.prefs.SidebarLeft = edge == "left"
				app.sidebarHidden = edge == "rail"
			}
			home := app.state.ActiveSpace()
			work := app.state.Add("Work", t.TempDir())
			last := app.state.Add("Studio", t.TempDir())
			tester.SetSize(1580, 820)
			settle(tester)
			point := func(name string) ui.Point {
				t.Helper()
				box, found := tester.Find("切换到 " + name)
				if !found {
					t.Fatalf("missing space %s", name)
				}
				return ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
			}
			first, end := point(home.Name), point(last.Name)
			drag := func(from, to ui.Point, delay time.Duration) {
				tester.Move(from.X, from.Y)
				tester.Press(from.X, from.Y)
				tester.Frame()
				tester.Advance(delay)
				tester.Frame()
				tester.Move(to.X, to.Y)
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" && from == first && to == end && delay >= spaceHoldDelay {
					tester.Frame()
					savePNG(t, filepath.Join(dir, "space-drag-"+edge+".png"), tester)
				}
				tester.Release(to.X, to.Y)
				settle(tester)
			}
			drag(first, end, 50*time.Millisecond)
			drag(first, first, time.Second)
			drag(first, ui.Point{X: 700, Y: 200}, time.Second)
			if app.state.Spaces[0] != home || app.spaceForm.open {
				t.Fatal("quick drag, hold or canceled drop changed the space")
			}
			drag(first, end, spaceHoldDelay)
			if app.state.Spaces[0] != work || app.state.Spaces[2] != home || app.state.ActiveSpace() != home || app.spaceForm.open {
				t.Fatal("dragging active space to end did not preserve selection")
			}
			drag(point(last.Name), point(work.Name), time.Second)
			app.waitNavigationSave()
			saved, err := app.store.Load()
			if err != nil || len(saved.Spaces) != 3 || saved.Spaces[0].ID != last.ID || saved.Spaces[1].ID != work.ID || saved.ActiveSpace().ID != home.ID {
				t.Fatalf("reordered spaces were not persisted: %v, %v", saved, err)
			}
			target := point(work.Name)
			tester.ClickAt(target.X, target.Y)
			if app.state.ActiveSpace() != work {
				t.Fatal("short click did not switch spaces")
			}
		})
	}
}

func TestSpaceBarOverflowAndKeyboard(t *testing.T) {
	a, tt := newTestApp(t)
	for i := 1; i < 12; i++ {
		a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
	}
	tt.SetSize(640, 420)
	a.narrowShown = true
	settle(tt)
	newSpace, ok := tt.Find("新建空间")
	if !ok || newSpace.Y < 360 || newSpace.X < 0 || newSpace.X+newSpace.W > 640 {
		t.Fatalf("新建空间 left the window-foot bar: %+v", newSpace)
	}
	trash, ok := tt.Find("最近删除")
	if !ok || trash.Y < 360 || trash.X < 0 || trash.X+trash.W > 640 {
		t.Fatalf("最近删除 left the window-foot bar: %+v", trash)
	}
	if err := tt.Click("切换到 Personal"); err != nil {
		t.Fatal(err)
	}
	// The active icon opens its picker. Dismissing it must return the
	// keyboard to the space bar, including its overflow navigation.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if a.state.ActiveSpace().Name != "Space 11" || a.spaceScroll.X == 0 {
		t.Fatalf("keyboard could not reach the last space: %s, scroll %v", a.state.ActiveSpace().Name, a.spaceScroll.X)
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.state.ActiveSpace().Name != "Personal" || a.spaceScroll.X != 0 {
		t.Fatal("switching with a shortcut did not reveal the active space")
	}
}

func TestSpaceBarAllSpacesMenuOnOverflow(t *testing.T) {
	a, tt := newTestApp(t)
	for i := 1; i < 12; i++ {
		a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
	}
	tt.SetSize(640, 420)
	a.narrowShown = true
	settle(tt)
	r, ok := tt.Find("全部空间")
	if !ok || r.Y < 360 || r.X < 0 || r.X+r.W > 640 {
		t.Fatalf("all-spaces picker missing or overflowed: found=%v rect=%+v", ok, r)
	}
	if err := tt.Click("全部空间"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The menu's taller rows scroll within the short window.
	if r, ok := tt.Find("Space 10"); ok {
		for range 10 {
			if r, _ = tt.Find("Space 10"); r.Y+r.H <= 420 {
				break
			}
			tt.Scroll(r.X+r.W/2, 300, 0, 120)
			tt.Frame()
		}
	}
	if err := tt.Click("Space 10"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.state.ActiveSpace().Name != "Space 10" {
		t.Fatalf("active space = %q, want Space 10", a.state.ActiveSpace().Name)
	}
}

func TestSpaceBarNormalModeHidesPickerWhenAllSpacesFit(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1600, 850)
	for i := 2; i <= 12; i++ {
		a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
	}
	// At 1600px the bottom space bar fits all 12 spaces without an overflow menu.
	settle(tt)
	if _, ok := tt.Find("全部空间"); ok {
		t.Fatal("overflow menu should hide when bottom space bar fits all 12 spaces")
	}
	if _, ok := tt.Find("切换到 Space 12"); !ok {
		t.Fatal("Space 12 icon should be directly visible when window is wide enough")
	}
	// Narrowing the window forces the bottom space bar into overflow.
	tt.SetSize(640, 850)
	a.narrowShown = true
	settle(tt)
	if _, ok := tt.Find("全部空间"); !ok {
		t.Fatal("expected overflow menu when 12 spaces do not fit in narrow bottom bar")
	}
	// Widening back hides the overflow menu again.
	tt.SetSize(1600, 850)
	settle(tt)
	if _, ok := tt.Find("全部空间"); ok {
		t.Fatal("overflow menu did not hide when window widened again")
	}
}

func TestSpaceRestoresEditorAndTreeScroll(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	for i := 0; i < 35; i++ {
		if err := vault.Write(first.Root, fmt.Sprintf("Note %02d.md", i), "# Note\n"); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	tt.Frame()
	tt.Scroll(1080, 400, 0, 350)
	tt.Advance(time.Second)
	scrolled := a.session(first.ID).tree.Y
	if scrolled == 0 {
		t.Fatal("test did not scroll the file tree")
	}
	original := a.doc
	original.ed.ReplaceText(nil, "Saved ")
	original.ed.SetSelection(2, 5)
	tt.Key(ui.Cmd, ui.Key2)
	if a.state.ActiveSpace() != work || original.dirty() {
		t.Fatal("leaving the space did not save the edited document")
	}
	tt.Key(ui.Cmd, ui.Key1)
	anchor, caret := a.doc.ed.Positions()
	if a.doc != original || !a.doc.ed.CanUndo() || anchor != 2 || caret != 5 {
		t.Fatal("space switch discarded the editor's undo or selection")
	}
	if a.session(first.ID).tree.Y != scrolled {
		t.Fatal("space switch discarded the file tree's scroll position")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	source := a.doc.ed
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.Key1)
	if !a.doc.source || a.doc.ed != source {
		t.Fatal("space switch discarded source mode")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(time.Second)
	tt.Move(1197, 400)
	tt.Advance(time.Second)
	if a.session(first.ID).tree.Y != scrolled {
		t.Fatal("floating sidebar discarded the file tree's scroll position")
	}
}

func TestSpaceRestoreUsesChangedFile(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil // a favorite would stay open across the switch
	first := a.state.ActiveSpace()
	a.state.Add("Work", t.TempDir())
	original := a.doc
	tt.Key(ui.Cmd, ui.Key2)
	changed := "# Changed externally\n"
	if err := vault.Write(first.Root, "Welcome.md", changed); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.doc == original || a.doc.diskText != changed || a.doc.dirty() {
		t.Fatal("restored a stale editor over an externally changed file")
	}
	tt.Key(ui.Cmd, ui.Key2)
	if err := os.Remove(filepath.Join(first.Root, "Welcome.md")); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.doc != nil || first.LastOpen != "" {
		t.Fatal("restored an externally deleted document")
	}
}

func TestSpaceKeepsCollapsedFolders(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.state.ActiveSpace()
	a.state.Add("Work", t.TempDir())
	if err := tt.Click("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.Key1)
	if a.doc.rel != "Journal/Ideas.md" || first.IsExpanded("Journal") {
		t.Fatal("restoring the last document changed the space's collapsed folders")
	}
}

func TestSpaceSwitchStopsOnSaveFailure(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.state.ActiveSpace()
	a.state.Add("Work", t.TempDir())
	original, originalRoot, at := a.doc, first.Root, a.at
	original.ed.ReplaceText(nil, "Unsaved ")
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("blocks directory creation"), 0o600); err != nil {
		t.Fatal(err)
	}
	first.Root = filepath.Join(blocker, "space")
	tt.Key(ui.Cmd, ui.Key2)
	if a.state.ActiveSpace() != first || a.doc != original || !a.doc.dirty() || a.at != at || a.doc.saveErr == nil {
		t.Fatal("failed save discarded the document or changed the space")
	}
	first.Root = originalRoot
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.Key1)
	if a.doc != original || a.doc.dirty() || a.doc.saveErr != nil {
		t.Fatal("retry did not save and restore the original editor")
	}
}

// Dragging the sidebar's inner edge sets its width, kept in the prefs and
// bounded; a double click goes back to the standard width.
func TestSidebarResizesByDraggingItsEdge(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1200, 800)
	settle(tt)
	edge, ok := tt.Find("调整侧边栏宽度")
	if !ok || edge.X < 1200-sidebarWidth-8 || edge.X > 1200-sidebarWidth+8 {
		t.Fatalf("the edge is not at the sidebar's inner side: %+v", edge)
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	tt.Press(x, y)
	tt.Move(x-40, y)
	tt.Frame()
	tt.Move(x-80, y)
	tt.Frame()
	tt.Release(x-80, y)
	settle(tt)
	if a.prefs.SidebarWidth != sidebarWidth+80 || a.sidebarW() != sidebarWidth+80 {
		t.Fatal("dragged width", a.prefs.SidebarWidth)
	}
	stored, err := a.prefStore.Load()
	if err != nil || stored.SidebarWidth != sidebarWidth+80 {
		t.Fatal("kept", stored, err)
	}
	a.prefs.SidebarWidth = 5000
	if a.sidebarW() != sidebarMax {
		t.Fatal("bounded", a.sidebarW())
	}
	a.prefs.SidebarWidth = 0
	if a.sidebarW() != sidebarWidth {
		t.Fatal("standard")
	}
}

func TestSidebarSupportsWideNavigation(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 900)
	settle(tt)
	a.prefs.SidebarWidth = 700
	if got := a.sidebarW(); got != 700 {
		t.Fatalf("wide sidebar = %g, want 700", got)
	}
	tt.SetSize(800, 600)
	settle(tt)
	if got := a.sidebarW(); got > 400 {
		t.Fatalf("narrow window loses document room: %g", got)
	}
	if a.prefs.SidebarWidth != 700 {
		t.Fatal("temporary window clamp overwrote preferred width")
	}
}

// A double click on the sidebar's edge goes back to the standard width,
// and from the standard width out to the widest the window allows.
func TestSidebarEdgeDoubleClick(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1200, 800)
	a.prefs.SidebarWidth = sidebarWidth + 80
	settle(tt)
	double := func() {
		t.Helper()
		edge, ok := tt.Find("调整侧边栏宽度")
		if !ok {
			t.Fatal("no edge")
		}
		x, y := edge.X+edge.W/2, edge.Y+edge.H/2
		for range 2 {
			tt.Press(x, y)
			tt.Frame()
			tt.Release(x, y)
			tt.Frame()
		}
		settle(tt)
	}
	double()
	if a.sidebarW() != sidebarWidth || a.prefs.SidebarWidth != 0 {
		t.Fatal("standard width", a.sidebarW(), a.prefs.SidebarWidth)
	}
	double()
	if a.sidebarW() != sidebarMax {
		t.Fatal("widest", a.sidebarW())
	}
	if stored, err := a.prefStore.Load(); err != nil || stored.SidebarWidth != sidebarMax {
		t.Fatal("kept", stored, err)
	}
	double()
	if a.sidebarW() != sidebarWidth {
		t.Fatal("back to standard", a.sidebarW())
	}
}

// The row being renamed is often the open, chosen one. Its name field keeps
// the theme's text color instead of the chosen row's accent text, which is
// white on the transparent row and made the name unreadable.
func TestSidebarRenameFieldKeepsReadableText(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Journal/Ideas.md")
	tt.Advance(time.Second)
	a.startRename("Journal/Ideas.md")
	tt.Frame()
	tt.Advance(time.Second)
	row, ok := tt.Find("Ideas.md")
	if !ok || !tt.Focused("名称") || a.newName != "Ideas" {
		t.Fatalf("rename field not shown: row %v, %v", row, ok)
	}
	// Past the file icon, where the field draws the name.
	img := tt.Image()
	darkest := 255
	for y := int(row.Y + 10); y < int(row.Y+row.H-10); y++ {
		for x := int(row.X + 76); x < int(row.X+130); x++ {
			c := img.RGBAAt(x, y)
			darkest = min(darkest, (int(c.R)+int(c.G)+int(c.B))/3)
		}
	}
	if darkest > 120 {
		t.Fatalf("rename text is not drawn in a readable color: darkest gray %d", darkest)
	}
}

func TestFolderHoverPinFixesFolderAtTopOfList(t *testing.T) {
	a, tt := newTestApp(t)
	spaceID := addSpace(t, a, "固定", map[string]string{
		"Alpha/a.md": "",
		"Beta/b.md":  "",
		"Zulu/z.md":  "",
	})
	a.switchSpace(spaceID)
	sp := a.state.ActiveSpace()
	sp.SetSort("name")
	a.refreshTree()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if tt.HasText("固定到列表顶部") {
		t.Fatal("pin shows before hover")
	}
	r, ok := tt.Find("Zulu")
	if !ok {
		t.Fatalf("folder row missing: %q", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if err := tt.Click("固定到列表顶部"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !sp.IsTopFolder("Zulu") || sp.IsPinned("Zulu") {
		t.Fatalf("top folders %q, pins %q", sp.TopFolders, sp.Pins)
	}
	var names []string
	for _, n := range a.tree {
		if n.Dir {
			names = append(names, n.Name)
		}
	}
	if len(names) < 3 || names[0] != "Zulu" {
		t.Fatalf("tree order %q, want Zulu first", names)
	}
	tt.Move(5, 700)
	settle(tt)
	if !tt.HasText("取消固定到列表顶部") {
		t.Fatal("fixed folder's pin hides without hover")
	}
	sp.Renamed("Zulu", "Yankee")
	if !sp.IsTopFolder("Yankee") {
		t.Fatal("rename lost the fixed folder")
	}
}

// Pinned, the floating sidebar stays as the pointer leaves, moves by its top
// bar, sizes by its edges and shows the note list beside it, as docked. The
// preferences keep it; a smaller window moves it inside and the larger one
// puts it back; unpinned it peeks from the edge again.
func TestFloatingSidebarPin(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1400, 850)
	settle(tt)
	tt.Click("收起侧边栏")
	tt.Advance(time.Second)
	tt.Move(1397, 400)
	tt.Move(1250, 400)
	tt.Advance(time.Second)
	if err := tt.Click("固定悬浮侧边栏"); err != nil {
		t.Fatal(err)
	}
	tt.Move(300, 400)
	tt.Advance(time.Second)
	if !a.sidebarPinned() || !a.peek || !tt.HasText("Journal") {
		t.Fatal("pinned floating sidebar closed as the pointer left")
	}
	if !tt.HasText("搜索当前列表") {
		t.Fatalf("no note list beside the pinned sidebar: %v", tt.Texts())
	}
	drag := func(label string, x, y, dx, dy float32) {
		t.Helper()
		tt.Press(x, y)
		tt.Move(x+dx, y+dy)
		tt.Frame()
		tt.Release(x+dx, y+dy)
		tt.Frame()
	}
	f := a.prefs.FloatingSidebar
	start := *f
	// The bottom edge sizes it up from the window's foot, then the top bar
	// moves it, and the left edge widens it.
	drag("bottom", f.X+a.sidebarW()/2, f.Y+f.Height, 0, -300)
	if f.Height != start.Height-300 || f.Y != start.Y {
		t.Fatalf("bottom edge: %+v -> %+v", start, *f)
	}
	pin, _ := tt.Find("取消固定")
	drag("top bar", f.X+a.sidebarW()/2, pin.Y+pin.H/2, -200, 120)
	if f.X != start.X-200 || f.Y != start.Y+120 {
		t.Fatalf("top bar: %+v -> %+v", start, *f)
	}
	// The same edges as docked set the same widths: the sidebar's between
	// it and the note list, its outer edge staying; the note list's outside.
	before, width := *f, a.sidebarW()
	edge, _ := tt.Find("调整侧边栏宽度")
	drag("sidebar edge", edge.X+edge.W/2, edge.Y+edge.H/2, -60, 0)
	if a.sidebarW() != width+60 || a.prefs.SidebarWidth != width+60 || f.X != before.X-60 {
		t.Fatalf("sidebar edge: width %v -> %v, %+v -> %+v", width, a.sidebarW(), before, *f)
	}
	list := a.navigation.width
	edge, _ = tt.Find("调整笔记列表宽度")
	drag("note list edge", edge.X+edge.W/2, edge.Y+edge.H/2, -40, 0)
	if a.navigation.width != list+40 || a.prefs.NoteListWidth != list+40 || f.X != before.X-60 {
		t.Fatalf("note list edge: width %v -> %v, %+v", list, a.navigation.width, *f)
	}
	placed := *f
	p, err := a.prefStore.Load()
	if err != nil || p.FloatingSidebar == nil || *p.FloatingSidebar != placed {
		t.Fatalf("place not saved: %+v %v", p.FloatingSidebar, err)
	}
	// Collapsing and expanding the note list keeps the sidebar in place.
	shown, _ := tt.Find("取消固定")
	if err := tt.Click("收起笔记列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("搜索当前列表") {
		t.Fatal("note list stayed after collapsing")
	}
	if err := tt.Click("展开笔记列表"); err != nil {
		t.Fatalf("no expand button in the pinned sidebar: %v", err)
	}
	tt.Frame()
	if again, _ := tt.Find("取消固定"); again != shown || !tt.HasText("搜索当前列表") {
		t.Fatalf("note list toggle moved the sidebar: %+v -> %+v", shown, again)
	}
	// A small window moves it inside; the large one puts it back.
	tt.SetSize(700, 520)
	tt.Frame()
	small, _ := tt.Find("取消固定")
	if small.X+small.W > 700 || small.Y < 0 || *f != placed {
		t.Fatalf("small window: button %+v, place %+v", small, *f)
	}
	tt.SetSize(1400, 850)
	tt.Frame()
	if back, _ := tt.Find("取消固定"); back != shown {
		t.Fatalf("window size back did not restore the place: %+v -> %+v", shown, back)
	}
	// Docking and folding again keeps the pin.
	if err := tt.Click("停靠侧边栏"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Click("收起侧边栏")
	tt.Advance(time.Second)
	if !a.peek || !a.sidebarPinned() || !tt.HasText("Journal") {
		t.Fatal("folding again lost the pinned floating sidebar")
	}
	if err := tt.Click("取消固定"); err != nil {
		t.Fatal(err)
	}
	tt.Move(300, 400)
	tt.Advance(time.Second)
	if a.sidebarPinned() || a.peek {
		t.Fatal("unpinned sidebar did not return to peeking")
	}
	if p, _ := a.prefStore.Load(); p.FloatingSidebar != nil {
		t.Fatal("unpinning was not saved")
	}
}

func TestFloatingSidebarNoteListSidePrecomputed(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1280, 760)
	a.prefs.SidebarLeft = true
	a.prefs.NoteListHidden = true
	settle(tt)
	tt.Click("收起侧边栏")
	tt.Advance(time.Second)
	tt.Move(3, 300)
	tt.Move(120, 300)
	tt.Advance(time.Second)
	if err := tt.Click("固定悬浮侧边栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Drag the pinned sidebar near the right edge while the note list is still collapsed.
	f := a.prefs.FloatingSidebar
	f.X = 1280 - 6 - a.sidebarW()
	tt.Frame()
	if !a.floatNoteLeft {
		t.Fatalf("expected floatNoteLeft=true near right edge even with note list collapsed")
	}
	beforeX := a.floatShown.X
	if err := tt.Click("展开笔记列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.floatShown.X != beforeX || !a.floatNoteLeft {
		t.Fatalf("expanding note list shifted anchored sidebar or flipped side: X %v -> %v, noteLeft=%v", beforeX, a.floatShown.X, a.floatNoteLeft)
	}
}

func TestSidebarDisplaysFileExtensionsAndKeepsFoldersPlain(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Notes/Doc.md", "# Doc\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "Notes/Board.excalidraw", `{"type":"excalidraw","version":2,"elements":[]}`); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "Notes/Tasks.db.md", "---\nfreefolio-db: 1\n---\n"); err != nil {
		t.Fatal(err)
	}
	sp.SetExpanded("Notes", true)
	a.refreshTree()
	settle(tt)

	for _, want := range []string{"Notes", "Doc.md", "Board.excalidraw", "Tasks.db.md"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected sidebar label %q in %q", want, tt.Texts())
		}
	}
}

func TestHorizontalHoverSidebarContextMenuTrashWorksOnFirstClick(t *testing.T) {
	for _, edge := range []string{"top", "bottom"} {
		t.Run(edge, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1400, 850)
			a.prefs.SidebarEdge = edge
			a.prefs.NoteListHidden = true
			a.state.Favorites = nil
			sp := a.state.ActiveSpace()
			var trashed []string
			a.trashFile = func(p string) error {
				trashed = append(trashed, p)
				return os.RemoveAll(p)
			}
			a.newWhiteboard("")
			settle(tt)
			if a.doc == nil || !vault.IsWhiteboard(a.doc.rel) {
				t.Fatalf("expected newly created whiteboard open, got %+v", a.doc)
			}
			boardRel := a.doc.rel
			boardLabel := sidebarFileTitle(boardRel, vault.Title(boardRel), false)

			// Open sidebar dropdown purely by hover (unpinned) like bottom/top bar users do.
			sideBtn, ok := tt.Find("侧边栏")
			if !ok {
				t.Fatal("missing horizontal sidebar trigger")
			}
			tt.Move(sideBtn.X+sideBtn.W/2, sideBtn.Y+sideBtn.H/2)
			settle(tt)
			if a.barMenu != "sidebar" || a.barMenuPinned {
				t.Fatalf("expected unpinned hover sidebar dropdown, menu=%q pinned=%v", a.barMenu, a.barMenuPinned)
			}

			// Right-click the newly created whiteboard row inside the sidebar dropdown,
			// move away for longer than barHoverLeaveDelay while the context menu stays open,
			// and click "移到废纸篓" once.
			row, ok := tt.AccessByRole(ui.RoleTreeItem, boardLabel)
			if !ok {
				t.Fatalf("sidebar tree item %q not found", boardLabel)
			}
			tt.RightClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
			if len(tt.Menu()) == 0 {
				t.Fatalf("context menu did not open for %q (barMenu=%q texts=%v)", boardLabel, a.barMenu, tt.Texts())
			}
			tt.Move(20, 400)
			tt.Advance(barHoverLeaveDelay + 250*time.Millisecond)
			tt.Frame()
			if a.barMenu != "sidebar" {
				t.Fatalf("hover sidebar dropdown closed while context menu was open: menu=%q", a.barMenu)
			}
			if err := tt.ChooseMenuItem("移到废纸篓"); err != nil {
				t.Fatalf("first click on 移到废纸篓 failed: %v; menu=%q", err, tt.Menu())
			}
			settle(tt)
			if len(trashed) != 1 {
				t.Fatalf("expected whiteboard trashed on first click, trashed=%v", trashed)
			}
			if _, err := os.Stat(filepath.Join(sp.Root, filepath.FromSlash(boardRel))); !os.IsNotExist(err) {
				t.Fatalf("whiteboard still exists on disk after first trash click: %v", err)
			}
		})
	}
}
