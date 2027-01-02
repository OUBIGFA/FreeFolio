package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

const mapSample = "# 阅读笔记\n\n普通正文，包含 ==重点==、**粗体** 和 `行内代码`。\n\n## 算法\n\n```go\nfunc sum(a, b int) int {\n    return a + b\n}\n```\n\n## 公式\n\n$$\nE = mc^2\n$$\n\n## 实验\n\n| 组别 | 得分 |\n| --- | ---: |\n| A | 12 |\n| B | 24 |"

func TestDocumentMapToggleAndJump(t *testing.T) {
	a, tt := newTestApp(t)
	openSample(t, a, "Map.arcmd", mapSample)
	tt.Frame()
	rev := a.doc.ed.Revision()
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.mindMap == nil {
		t.Fatal("missing map")
	}
	// Selecting a paragraph in the document brings that node into view.
	b := a.doc.ed.Doc.Blocks[1]
	a.doc.ed.Engine.FocusBlock(b.ID)
	tt.Frame()
	selected, exists := tt.AccessByRole(ui.RoleButton, editor.BlockExcerpt(b))
	if !exists || !selected.Checked {
		t.Fatal("left caret did not select the corresponding right node")
	}
	r, ok := tt.Find(editor.BlockExcerpt(b))
	if !ok || r.W < 5 {
		t.Fatal("missing paragraph node", r)
	}
	// Move the caret away without another frame, then click the card.
	a.doc.ed.Engine.FocusBlock(a.doc.ed.Doc.Blocks[0].ID)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if got := a.doc.ed.Engine.LeafAt(a.doc.ed.Caret).Owner; got != b.ID {
		t.Fatalf("map click selected %q; want %q", got, b.ID)
	}
	if got := a.doc.ed.Revision(); got != rev {
		t.Fatal("navigation edited document", rev, got)
	}
}
func TestDocumentMapSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the mind map")
	a, _ := newTestApp(t)
	openSample(t, a, "Map.arcmd", mapSample)
	a.doc.ed.Doc.Blocks[2].Runs[0].Style.Annotation = "box"
	if !a.folded() {
		a.toggleSidebar()
	}
	toggleDocumentMap(a.doc)
	tt := ui.NewTester(a.View, 1480, 880)
	tt.Frame()
	tt.Frame()
	for _, name := range []string{"document-map-one.png", "document-map-both.png", "document-map-dark.png", "document-map-long.png"} {
		switch name {
		case "document-map-both.png":
			if err := tt.Click("双侧布局"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		case "document-map-dark.png":
			tt.SetDark(true)
			settle(tt)
		case "document-map-long.png":
			tt.SetDark(false)
			var long strings.Builder
			long.WriteString("# 长内容文档\n\n## 超长代码块\n\n```go\n")
			for i := 1; i <= 120; i++ {
				long.WriteString("step := processBatchItem(item)\n")
			}
			long.WriteString("```\n\n## 超长段落\n\n")
			long.WriteString(strings.Repeat("这是一段较长的技术说明文字，包含公式 $E=mc^2$ 与示例说明。", 8))
			long.WriteString("\n\n## 大表格\n\n| 列 A | 列 B | 列 C |\n| --- | --- | --- |\n")
			for r := 1; r <= 30; r++ {
				long.WriteString("| Row | Data | Value |\n")
			}
			openSample(t, a, "LongMap.arcmd", long.String())
			if !a.folded() {
				a.toggleSidebar()
			}
			toggleDocumentMap(a.doc)
			settle(tt)
			if err := tt.Click("单侧布局"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}
}

func TestDocumentMapLayoutSwitchAndRestore(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1680, 850)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	openSample(t, a, "Map.arcmd", mapSample)
	toggleDocumentMap(a.doc)
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, "算法"); !ok {
		t.Fatal("map fixture is missing its headings")
	}
	revision := a.doc.ed.Revision()
	for _, opt := range editor.MapLayouts() {
		if err := tt.Click(opt.Name); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		a.waitPrefsSave()
		saved, err := a.prefStore.Load()
		if err != nil || saved.MindMapLayout != opt.ID {
			t.Fatalf("saving %s: %v", opt.Name, err)
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			savePNG(t, filepath.Join(dir, "layout-"+opt.ID+".png"), tt)
		}
		if err := tt.Click("关闭思维导图"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("思维导图"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if choice, ok := tt.AccessByRole(ui.RoleRadio, opt.Name); !ok || !choice.Checked {
			t.Fatalf("reopened map lost %s", opt.Name)
		}
	}
	if a.doc.ed.Revision() != revision {
		t.Fatal("changing layout edited the document")
	}
}

func TestDocumentMapLayoutPreference(t *testing.T) {
	a, tt := newTestApp(t)
	openSample(t, a, "Layout.arcmd", "# Root\n\n## First\n\nOne\n\n## Second\n\nTwo")
	tt.Frame()
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.MindMapLayout != "" {
		t.Fatal("new installations must open on one side")
	}
	if err := tt.Click("双侧布局"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if choice, ok := tt.AccessByRole(ui.RoleRadio, "双侧布局"); !ok || !choice.Checked {
		t.Fatal("two-sided segment not selected")
	}
	saved, err := a.prefStore.Load()
	if err != nil || saved.MindMapLayout != "both" {
		t.Fatalf("layout not saved: %v", err)
	}
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("单侧布局"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.MindMapLayout != "" {
		t.Fatal("single-side toggle did not clear preference")
	}
}

func TestDocumentMapFollowsCaretIntoTable(t *testing.T) {
	a, tt := newTestApp(t)
	openSample(t, a, "Navigation.arcmd", "# Navigation\n\n"+strings.Repeat("A paragraph.\n\n", 45)+"## End\n\n| A | B |\n| --- | --- |\n| 1 | 2 |")
	tt.Frame()
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	d := a.doc.ed
	d.SetSelection(d.Len(), d.Len())
	tt.Frame()
	table := d.Doc.Blocks[len(d.Doc.Blocks)-1]
	item, ok := tt.AccessByRole(ui.RoleButton, editor.BlockExcerpt(table))
	if !ok || !item.Checked || item.Bounds.H <= 0 || item.Bounds.W <= 0 {
		t.Fatalf("last cell did not reveal its table in the dock: %+v", item)
	}
}

func TestMapDividerAdjustsRichWidth(t *testing.T) {
	a, tt := newTestApp(t)
	openSample(t, a, "Divider.arcmd", mapSample)
	tt.Frame()
	if err := tt.Click("思维导图"); err != nil {
		t.Fatal(err)
	}
	h, ok := tt.Find("调整思维导图宽度")
	if !ok {
		t.Fatal("missing divider")
	}
	start := a.doc.mapFraction
	x, y := h.X+h.W/2, h.Y+h.H/2
	tt.Press(x, y)
	tt.Move(x-60, y)
	tt.Release(x-60, y)
	tt.Frame()
	if a.doc.mapFraction <= start {
		t.Fatalf("dock fraction %v → %v", start, a.doc.mapFraction)
	}
}

func TestDocumentMapShortcutPaletteCloseAndResponsive(t *testing.T) {
	a, tt := newTestApp(t)
	openSample(t, a, "MapShortcuts.arcmd", mapSample)
	focusDocument(a, tt)
	rev := a.doc.ed.Revision()

	// ⌃⌘M (Ctrl+Alt+M off macOS) toggles the mind map even while the writing surface has focus.
	tt.Key(ctrlCmd(), ui.KeyM)
	tt.Frame()
	if a.doc.mindMap == nil {
		t.Fatal("⌃⌘M did not open the mind map while editing")
	}
	if a.doc.ed.Revision() != rev {
		t.Fatal("⌃⌘M typed into the document")
	}

	// Close button inside the mind map header closes it and updates prefs.
	if err := tt.Click("关闭思维导图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.mindMap != nil || a.prefs.MindMapOpen {
		t.Fatal("header close button did not close mind map")
	}

	// Command Palette reaches mind map toggle and layout commands.
	a.openPalette()
	a.palette.query = "展开思维导图"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.doc.mindMap == nil {
		t.Fatal("command palette did not open mind map")
	}
	a.openPalette()
	a.palette.query = "思维导图：切换为双侧布局"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.prefs.MindMapLayout != "both" {
		t.Fatal("command palette did not toggle mind map layout")
	}

	// Narrow width (< 580 card width) stacks editor and mind map vertically.
	tt.SetSize(520, 760)
	settle(tt)
	if _, ok := tt.Find("调整思维导图高度"); !ok {
		t.Fatal("narrow width did not switch mind map splitter to vertical stack")
	}

	// Multi-pane splits do not auto-open mind map across newly opened split panes.
	a.prefs.MindMapOpen = true
	a.openSplit(a.state.ActiveSpace(), "Journal/Ideas.md", false, false)
	tt.Frame()
	if a.split != nil && len(a.split.panes) > 1 {
		if second := a.split.panes[1].doc; second != nil && second.mindMap != nil {
			t.Fatal("secondary split pane auto-opened mind map")
		}
	}

	if ui.Cmd == ui.Super {
		if a.rebind("mindmap", &editor.Combo{Mods: ui.Cmd | ui.Alt, Key: ui.KeyM}) {
			t.Fatal("rebind allowed macOS Minimize All shortcut ⌥⌘M")
		}
	}
}

func TestDocumentMapFindFocus(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1680, 850)
	openSample(t, a, "MapSearch.arcmd", mapSample)
	toggleDocumentMap(a.doc)
	a.doc.ed.ReadOnly = true
	rev := a.doc.ed.Revision()
	settle(tt)
	focusDocument(a, tt)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if _, open := a.doc.ed.FindQuery(); !open {
		t.Fatal("Ctrl+F on the page did not open document search")
	}
	if _, ok := tt.Find("关闭节点搜索"); ok {
		t.Fatal("Ctrl+F on the page opened map search")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if err := tt.Click("算法"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDelete)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if _, ok := tt.Find("关闭节点搜索"); !ok {
		t.Fatal("Ctrl+F on a node did not open map search")
	}
	tt.Type("公式")
	tt.Frame()
	if _, open := a.doc.ed.FindQuery(); open || !tt.HasText("1/1") {
		t.Fatalf("map search routed to document: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("关闭节点搜索"); ok || a.doc.ed.Revision() != rev {
		t.Fatal("map search did not close cleanly in read-only mode")
	}
}
