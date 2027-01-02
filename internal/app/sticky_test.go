package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

func TestStickyCompactEditor(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.prefs.Language = lang
			a.applyLanguage()
			tt.SetDark(lang == "en")
			sp := a.state.ActiveSpace()
			sp.Name = strings.Repeat("Work 笔记 ", 10)
			var win *fakeWindow
			a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
				win = &fakeWindow{title: title, view: view, close: close}
				return win
			}
			settle(tt)
			a.stickies.add()
			w := a.windows[0]
			opts := a.stickies.noteOptions(w, 0)
			if !opts.SkipTaskbar || runtime.GOOS == "windows" && !opts.Panel || documentWindowOptions("Page").SkipTaskbar {
				t.Error("only stickies should be tool windows outside the taskbar")
			}
			note := ui.NewTester(win.view, opts.MinWidth, opts.MinHeight)
			note.SetLocale(lang)
			settle(note)
			note.Move(60, 62)
			settle(note)
			checkFirstLine := func() {
				t.Helper()
				for _, name := range []string{"添加图标", "添加封面", "添加元数据", "添加书签"} {
					if b, ok := note.Find(i18n.T(name)); ok {
						t.Errorf("%s covers the writing area at %+v", name, b)
					}
				}
			}
			checkFirstLine()
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "sticky-empty-"+lang+".png"), note)
			}
			if !note.Focused(i18n.T("文档")) || note.HasText(i18n.T("快速开始")) {
				t.Error("new sticky is not ready for typing")
			}
			note.Wheel(90, 100, 0, 80)
			settle(note)
			if w.doc.ed.Scroll.Y != 0 {
				t.Errorf("blank sticky scrolled to %v", w.doc.ed.Scroll.Y)
			}
			insert := func(name string) string { return fmt.Sprintf(i18n.T("插入%s"), i18n.T(name)) }
			last, top := float32(8), float32(0)
			for _, name := range []string{"任务", "无序列表", "表格", "高亮块", "代码块", "图片", "分栏"} {
				b, ok := note.Find(insert(name))
				if !ok || b.X < last+4 || b.X+b.W > float32(opts.MinWidth)-12 || b.W < 24 || b.W > 30 || b.H != 24 ||
					top != 0 && b.Y != top || b.Y+b.H > float32(opts.MinHeight)-8 {
					t.Errorf("%s outside compact starter row: %+v", name, b)
				}
				last, top = b.X+b.W, b.Y
			}
			if err := note.Click(insert("任务")); err != nil {
				t.Fatal(err)
			}
			settle(note)
			if w.doc.ed.Doc.Blocks[0].Kind != "task" {
				t.Fatal("insert task")
			}
			note.Key(ui.Cmd, ui.KeyZ)
			settle(note)
			note.Type("明天上午核对日程")
			note.Move(60, 62)
			settle(note)
			checkFirstLine()
			if !strings.Contains(w.doc.ed.Text(), "明天上午核对日程") || note.HasText(insert("任务")) {
				t.Fatal("the first line must accept typing and dismiss the starter")
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "sticky-writing-"+lang+".png"), note)
				note.SetSize(opts.Width, opts.Height)
				settle(note)
				savePNG(t, filepath.Join(dir, "sticky-default-"+lang+".png"), note)
			}
		})
	}
}

func TestStickySidebarCreation(t *testing.T) {
	for _, mode := range []string{"left", "right", "folded", "top", "bottom"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetTitleBar(windowsTitleBar)
			a.prefs.SidebarLeft = mode == "left"
			switch mode {
			case "folded":
				a.sidebarHidden = true
				tt.SetSize(960, 420)
			case "top", "bottom":
				a.prefs.SidebarEdge = mode
				tt.SetSize(640, 420)
			}
			a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
				return &fakeWindow{title: title, view: view, close: close}
			}
			settle(tt)
			sp, doc := a.state.ActiveSpace(), a.doc
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "sticky-sidebar-"+mode+".png"), tt)
			}
			if err := tt.Click("新建便签"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if len(a.windows) != 1 || !a.windows[0].sticky || a.windows[0].doc.space != sp ||
				a.doc != doc || a.newModal.open || a.folded() != (mode == "folded") {
				t.Fatal("one click must open a sticky in this space without changing the workspace")
			}
			external := a.state.EnsureExternal("Files", t.TempDir())
			a.switchSpace(external.ID)
			settle(tt)
			if _, ok := tt.Find("新建便签"); ok {
				t.Fatal("outside files have no sticky folder")
			}
		})
	}
}

func TestStickyHorizontalBarKeepsTrailingActions(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	a, tt := newTestApp(t)
	a.prefs.Language = "en"
	a.applyLanguage()
	a.prefs.SidebarWidth = sidebarMax
	tt.SetTitleBar(windowsTitleBar)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, edge := range []string{"top", "bottom"} {
		a.prefs.SidebarEdge = edge
		for _, width := range []int{640, 676, 976, 1136, 1296} {
			tt.SetSize(width, 470)
			settle(tt)
			bar, ok := tt.Find(i18n.T("工作区工具栏"))
			if !ok {
				t.Fatal("missing horizontal bar")
			}
			last := bar.X
			for _, name := range []string{"侧边栏", "搜索或打开文档", "新建便签", "打开文件", "最近删除", "设置"} {
				b, ok := tt.Find(i18n.T(name))
				if !ok || b.W < 28 || b.X < last || b.X+b.W > bar.X+bar.W {
					t.Fatalf("%s width %d: %s clipped or overlapping: %+v", edge, width, name, b)
				}
				last = b.X + b.W
			}
		}
	}
}

func TestStickySpacesWindowsAndShelf(t *testing.T) {
	a, tt := newTestApp(t)
	var made []*fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		made = append(made, w)
		return w
	}
	tt.Frame()
	first := a.state.ActiveSpace()
	a.openNewModal("")
	tt.Frame()
	if err := tt.Click("新建便签"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if len(a.windows) != 1 || !made[0].alwaysOnTop || !a.windows[0].sticky {
		t.Fatal("expected a pinned sticky window")
	}
	doc := a.windows[0].doc
	rel := doc.rel
	if !isStickyPath(rel) {
		t.Fatal(rel)
	}
	test := ui.NewTester(made[0].view, 288, 230)
	test.Frame()
	doc.ed.ReplaceText(nil, "明早核对日程")
	test.Frame()
	test.Advance(3 * time.Second)
	test.Frame()
	if text, err := vault.Read(first.Root, rel); err != nil || !strings.Contains(text, "明早核对日程") {
		t.Fatalf("autosave: %q %v", text, err)
	}
	if err := test.Click("取消置顶"); err != nil {
		t.Fatal(err, test.Texts())
	}
	test.Frame()
	if made[0].alwaysOnTop {
		t.Fatal("pin not cleared")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "sticky-note.png"), test)
	}
	second := a.state.Add("Other", t.TempDir())
	a.switchSpace(second.ID)
	if err := test.Click("新建便签"); err != nil {
		t.Fatal(err)
	}
	test.Frame()
	if len(a.windows) != 2 || a.windows[1].doc.space.ID != first.ID || a.windows[1].doc.rel == rel {
		t.Fatal("the plus button must add another note to the original space")
	}
	a.stickies.showFor(second)
	if len(a.stickies.shelf.cards) != 0 {
		t.Fatal("leaked notes across spaces")
	}
	a.stickies.showFor(first)
	rail := a.stickies.shelf
	if len(rail.cards) != 2 {
		t.Fatalf("shelf: %+v", rail)
	}
	if !made[0].close() {
		t.Fatal("close failed")
	}
	wt := ui.NewTester(made[2].view, 920, 228)
	wt.Frame()
	if !wt.HasText("明早核对日程") {
		t.Fatal(wt.Texts())
	}
	if err := wt.Click(vault.Title(rel)); err != nil {
		t.Fatal(err, wt.Texts())
	}
	wt.Frame()
	if len(made) != 4 || made[3].alwaysOnTop || !strings.Contains(a.windows[1].doc.ed.Text(), "明早核对日程") {
		t.Fatal("reopen lost text or pin")
	}
	if err := wt.Click(vault.Title(rel)); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if len(made) != 4 || made[3].focused == 0 {
		t.Fatal("duplicate window")
	}
	wt.Wheel(400, 100, 0, 40)
	wt.Frame()
	if rail.selected != 1 {
		t.Fatalf("wheel: %d", rail.selected)
	}
	if err := wt.Click("平铺便签"); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if !a.prefs.StickyStrip {
		t.Fatal("layout")
	}
	if err := wt.Click("收起便签栏"); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if !rail.folded {
		t.Fatal("not folded")
	}
	wt.SetSize(264, 44)
	wt.Move(112, 20)
	wt.Frame()
	wt.Advance(550 * time.Millisecond)
	wt.Frame()
	if rail.folded {
		t.Fatal("hover did not reveal the shelf")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		for _, text := range []string{"确认上线时间", "查阅工作记录", "补充会议纪要"} {
			if _, err := vault.CreateFile(first.Root, stickyFolder, text, ".md", text+"\n周五下午三点"); err != nil {
				t.Fatal(err)
			}
		}
		a.stickies.load(rail)
		a.stickies.selectCard(rail, 2)
		wt.SetSize(920, 228)
		wt.Frame()
		savePNG(t, filepath.Join(dir, "sticky-strip.png"), wt)
		a.prefs.StickyStrip = false
		a.paperDark = true
		wt.Frame()
		savePNG(t, filepath.Join(dir, "sticky-fan.png"), wt)
	}
}

func TestStickyRailGeometry(t *testing.T) {
	for _, width := range []int{360, 640, 900, 1920} {
		area := mygo.Rectangle{X: -width, Y: 30, Width: width, Height: 768}
		for _, folded := range []bool{true, false} {
			b := stickyShelfBounds(area, folded)
			if b.X < area.X+12 || b.X+b.Width > -12 || b.Y != area.Y {
				t.Fatal(b)
			}
			if folded {
				continue
			}
			for i := -2; i <= 2; i++ {
				rect, _, ok := stickyCardSlot(float32(b.Width-2), float32(i), false)
				if i == 0 && !ok {
					t.Fatal("no center card")
				}
				if ok && (rect.X < 18 || rect.Y < 12 || rect.X+rect.W > float32(b.Width-20) || rect.Y+rect.H > float32(b.Height-44-18)) {
					t.Fatal(b, rect)
				}
			}
		}
	}
}

func TestStickyConflictAndManualSave(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLanguage(lang)
			checkStickySave(t, lang)
		})
	}
}

func checkStickySave(t *testing.T, lang string) {
	a, tt := newTestApp(t)
	i18n.SetLanguage(lang)
	var win *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		win = &fakeWindow{title: title, view: view, close: close}
		return win
	}
	tt.Frame()
	main := a.doc
	tt.Key(ui.Cmd|ui.Alt, ui.KeyN)
	tt.Frame()
	if win == nil {
		t.Fatal("new sticky shortcut")
	}
	wt := ui.NewTester(win.view, 288, 190)
	wt.SetLocale(lang)
	checkActions := func(names ...string) {
		t.Helper()
		for _, name := range names {
			b, ok := wt.Find(i18n.T(name))
			if !ok || b.W < 20 || b.H < 16 || b.X < 0 || b.Y < 0 || b.X+b.W > 288 || b.Y+b.H > 190 {
				t.Errorf("%s outside note: %+v, %v", name, b, wt.Texts())
			}
		}
	}
	wt.Frame()
	d := a.windows[0].doc
	d.ed.ReplaceText(nil, "保留便签草稿")
	if err := vault.Write(root(a), d.rel, "外部修改\n"); err != nil {
		t.Fatal(err)
	}
	if win.close() || !d.conflict || a.doc != main {
		t.Fatal("save conflict must keep the sticky open without replacing the main document")
	}
	wt.Frame()
	checkActions("保留我的修改", "使用磁盘上的版本")
	if !wt.HasText(i18n.T("文件已在其他地方修改")) || a.flushDocs([]*document{d}) || a.doc != main || win.focused == 0 {
		t.Fatal("a save request must reveal the conflict inside the sticky")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "sticky-conflict-"+lang+".png"), wt)
	}
	if err := wt.Click(i18n.T("使用磁盘上的版本")); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	d = a.windows[0].doc
	if d == nil || d.conflict || !strings.Contains(d.ed.Text(), "外部修改") {
		t.Fatal("reload failed")
	}
	a.prefs.NoAutosave = true
	d.ed.ReplaceText(nil, "手动保存")
	if win.close() || !a.unsaved.open {
		t.Fatal("missing save prompt")
	}
	wt.Frame()
	wt.Advance(300 * time.Millisecond)
	wt.Frame()
	checkActions("不保存", "取消", "保存")
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "sticky-save-"+lang+".png"), wt)
	}
	if err := wt.Click(i18n.T("保存")); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	text, err := vault.Read(root(a), d.rel)
	if err != nil || !strings.Contains(text, "手动保存") || win.closed == 0 {
		t.Fatalf("manual save: %q %v", text, err)
	}
}
