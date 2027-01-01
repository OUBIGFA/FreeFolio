package app

import (
	"path/filepath"
	"testing"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestCustomToolbarOrderAndPersistence(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Welcome.md")
	a.writing.setItems([]string{"table", "bold", "table", "unknown"})
	a.writing.move(1, -1)
	got, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || len(got.ToolbarItems) != 2 || got.ToolbarItems[0] != "bold" {
		t.Fatalf("stored toolbar %+v, %v", got, err)
	}
	tt.Frame()
	before := len(a.doc.ed.Doc.Blocks)
	if err := tt.Click("插入表格"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.doc.ed.Doc.Blocks) != before+1 {
		t.Fatal("toolbar table did not reach active editor")
	}
}

func TestWritingNewTablesKeepStyleAfterReopen(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.DefaultTableStyle = model.TableStyleThreeLine
	a.writing.setItems([]string{"table", "lock", "comments", "history", "outline", "zoom-in", "zoom-out", "zoom-reset"})
	a.waitPrefsSave()
	got, err := a.prefStore.Load()
	if err != nil || got.DefaultTableStyle != model.TableStyleThreeLine || len(got.ToolbarItems) != 8 {
		t.Fatalf("writing preferences: %+v %v", got, err)
	}
	writeSpaceFile(t, root(a), "Tables.md", "Start\n\n| A | B |\n|---|---|\n| 1 | 2 |\n")
	a.open("Tables.md")
	tt.Frame()
	a.writing.run(a.doc, "table")
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	raw, err := vault.Read(root(a), "Tables.md")
	if err != nil {
		t.Fatal(err)
	}
	reopened := openDocument(a.state.ActiveSpace(), "Tables.md", raw, false)
	styles := map[string]int{}
	for _, b := range reopened.ed.Doc.Blocks {
		if b.Kind == "table" {
			styles[b.TableStyle]++
		}
	}
	if styles[""] != 1 || styles[model.TableStyleThreeLine] != 1 {
		t.Fatalf("styles on reopen: %v\n%s", styles, raw)
	}
}

func TestWritingMenuAtNarrowWidths(t *testing.T) {
	for _, v := range folderSymbols[1:] {
		if symbolIcon(v.id) == nil {
			t.Errorf("missing folder symbol %q", v.id)
		}
	}
	for _, width := range []float32{540, 810, 1200} {
		a, tt := newTestApp(t)
		tt.SetSize(int(width), 620)
		a.writing.setItems([]string{"table", "code", "link", "bold", "lock", "zoom-in", "zoom-reset"})
		tt.Frame()
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("width %g: %v", width, err)
			}
			tt.Frame()
		}
		for _, locked := range []bool{false, true} {
			if a.doc.ed.ReadOnly != locked {
				t.Fatalf("width %g: read-only %v", width, a.doc.ed.ReadOnly)
			}
			if _, ok := tt.Find("切换只读"); !ok {
				b, ok := tt.Find("写作工具")
				if !ok || b.X < 0 || b.X+b.W > width || b.W < 24 {
					t.Fatalf("width %g: writing button %v %v", width, b, ok)
				}
				click("写作工具")
			}
			if _, ok := tt.Find("插入表格"); ok && locked {
				t.Fatal("locked menu still includes a write action")
			}
			click("切换只读")
		}
		if a.doc.ed.ReadOnly {
			t.Fatal("toolbar did not unlock the document")
		}
	}
}

func TestWritingMenuBesideDockedSidebar(t *testing.T) {
	for _, left := range []bool{false, true} {
		a, tt := newTestApp(t)
		tt.SetSize(540, 620)
		a.prefs.SidebarLeft = left
		a.writing.setItems([]string{"lock", "comments"})
		settle(tt)
		if err := tt.Click("展开导航栏"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		bar, ok := tt.Find("空间栏")
		if !ok || bar.Y < 550 || bar.X+bar.W/2 != 270 {
			t.Fatalf("wrong docked footer %v", bar)
		}
		write, ok := tt.Find("写作工具")
		ask, _ := tt.Find("OneBot")
		if !ok || write.X+write.W > ask.X {
			t.Fatalf("writing tools %v overlap OneBot %v", write, ask)
		}
		if err := tt.Click("写作工具"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if err := tt.ChooseMenuItem("切换只读"); err != nil {
			t.Fatal(err)
		}
		if !a.doc.ed.ReadOnly {
			t.Fatal("read only not applied")
		}
	}
}

func TestFolderAppearanceMenus(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.prefs.GrayFolderIcons = true
	for _, step := range []struct {
		menu, option string
		want         space.FolderStyle
	}{
		{"文件夹图标", "书本", space.FolderStyle{Symbol: "book"}},
		{"文件夹颜色", "紫色", space.FolderStyle{Symbol: "book", Color: "purple"}},
		{"文件夹图标", "默认", space.FolderStyle{Color: "purple"}},
		{"文件夹颜色", "默认", space.FolderStyle{}},
	} {
		settle(tt)
		if err := tt.RightClick("Journal"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(step.menu, step.option); err != nil {
			t.Fatal(err)
		}
		a.waitNavigationSave()
		saved, err := a.store.Load()
		if err != nil || saved.Get(sp.ID).FolderStyles["Journal"] != step.want || !a.prefs.GrayFolderIcons {
			t.Fatalf("%s %s got %v, %v", step.menu, step.option, sp.FolderStyles, err)
		}
	}
}

func TestWritingCommandsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render writing commands")
	defer i18n.SetLanguage("zh-Hans")
	for _, tc := range []struct {
		name, lang string
		width      float32
		dark       bool
	}{{"compact", "zh-Hans", 540, false}, {"night", "en", 810, true}, {"wide", "zh-Hans", 1280, false}} {
		a, tt := newTestApp(t)
		i18n.SetLanguage(tc.lang)
		tt.SetDark(tc.dark)
		tt.SetSize(int(tc.width), 620)
		tt.Move(tc.width/2, 300)
		settle(tt)
		if a.folded() {
			if err := tt.Click(i18n.T("展开导航栏")); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		a.state.ActiveSpace().SetFolderStyle("Journal", space.FolderStyle{Color: "purple", Symbol: "book"})
		a.writing.setItems([]string{"table", "code", "link", "bold", "lock", "comments", "history", "outline", "zoom-in", "zoom-out", "zoom-reset"})
		tt.Frame()
		if err := tt.Click(i18n.T("写作工具")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(slide)
		savePNG(t, filepath.Join(dir, "commands-"+tc.name+".png"), tt)
	}
}
