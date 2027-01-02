package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func testMapPane(t *testing.T, text string, width int) (*Editor, *MindMap, *ui.Tester) {
	t.Helper()
	e := New(text)
	m := &MindMap{}
	layout := ""
	tt := ui.NewTester(func(c *ui.Context) {
		m.View(c, e, Options{Theme: c.Theme()}, float32(width), nil, layout, func(next string) { layout = next }, "", func() {})
	}, width, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	return e, m, tt
}

func TestMapFindNestedAndHiddenNodes(t *testing.T) {
	e, m, tt := testMapPane(t, "# Root\n\n## Alpha\n\n### Child\n\n"+strings.Repeat("prose ", 60)+"needle\n\n## Other\n\nunrelated\n\n## Beta\n\n|Kind|Sample|\n|---|---|\n|Word|Needle|", 612)
	first := e.Doc.Blocks[1].ID
	m.tree.SetFolded(first, true)
	tt.Frame()
	rev := e.Revision()
	if err := tt.Click("搜索节点"); err != nil {
		t.Fatal(err)
	}
	tt.Type("needle")
	tt.Frame()
	if len(m.matches) != 2 || m.selected != e.Doc.Blocks[3].ID || !tt.HasText("1/2") {
		t.Fatalf("missing full paragraph or table: %v %q", m.matches, tt.Texts())
	}
	if _, ok := tt.Find("Child"); !ok {
		t.Fatal("current result is folded")
	}
	if err := tt.Click("仅显示匹配路径"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Other"); ok {
		t.Fatal("unrelated branch visible")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "map-filter.png"))
	}
	for _, label := range []string{"Root", "Alpha", "Beta", "Child"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("lost ancestor %q, tree: %v, scope=%v, title=%v", label, tt.Texts(), m.filter, m.title)
		}
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("2/2") || m.selected != e.Doc.Blocks[len(e.Doc.Blocks)-1].ID {
		t.Fatal("Enter did not select table")
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	if !tt.HasText("1/2") {
		t.Fatal("Shift+Enter did not return to paragraph")
	}
	if rev != e.Revision() {
		t.Fatal("search modified document")
	}
	leaf, _ := e.Engine.LeafByID(e.Doc.Blocks[3].ID)
	e.SetSelection(leaf.End-6, leaf.End)
	e.ReplaceText(nil, "edited")
	tt.Frame()
	if !tt.HasText("1/1") || len(m.matches) != 1 {
		t.Fatalf("stale result after edit: %v", m.matches)
	}
	if err := tt.Click("关闭节点搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.finding || !m.tree.IsFolded(first) || m.filter != nil {
		t.Fatal("search changed saved folds")
	}
	if _, ok := tt.Find("Other"); !ok {
		t.Fatal("search left hidden branches")
	}
}

func TestMapFocusBranchAndReturn(t *testing.T) {
	e, m, tt := testMapPane(t, "# Root\n\n## Alpha\n\n### Child\n\nLeaf\n\n## Other\n\nOutside", 520)
	revision := e.Revision()
	for _, label := range []string{"Alpha", "导图选项", "聚焦当前分支"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v menu=%v", label, err, tt.Menu())
		}
		tt.Frame()
	}
	if _, ok := tt.Find("Other"); ok || m.branch != e.Doc.Blocks[1].ID {
		t.Fatal("focus did not restrict the map")
	}
	if _, ok := tt.Find("Leaf"); !ok {
		t.Fatal("focus dropped children")
	}
	if err := tt.Click("返回完整导图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Other"); !ok || e.Revision() != revision {
		t.Fatal("return did not restore full map")
	}
}

func TestMapNarrowControls(t *testing.T) {
	for _, w := range []int{200, 240, 248, 272, 300, 360, 416, 516} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			_, _, tt := testMapPane(t, "# Title\n\n## Section\n\nBody", w)
			for _, label := range []string{"导图布局", "搜索节点", "导图选项", "关闭思维导图"} {
				r, ok := tt.Find(label)
				if !ok || r.X < 6 || r.X+r.W > float32(w)-6 || r.W < 20 {
					t.Fatalf("%s inaccessible at %d: %v", label, w, r)
				}
			}
			if err := tt.Click("搜索节点"); err != nil {
				t.Fatal(err)
			}
			tt.Type("absent")
			if !tt.HasText("0/0") {
				t.Fatal("no zero result count")
			}
			r, ok := tt.Find("关闭节点搜索")
			if !ok || r.X+r.W > float32(w)-6 {
				t.Fatalf("search escaped at %d: %v", w, r)
			}
		})
	}
}

func TestMapOverviewClickAndDrag(t *testing.T) {
	var text strings.Builder
	text.WriteString("# Travel\n")
	for i := range 22 {
		fmt.Fprintf(&text, "\n## Day %d\n\n- Plan\n- Review\n", i+1)
	}
	e, m, tt := testMapPane(t, text.String(), 620)
	rev := e.Revision()
	for _, label := range []string{"时间轴", "导图选项", "显示导图缩略图"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	canvas, _ := tt.Find("思维导图画布")
	r, ok := tt.Find("导图缩略图")
	if !ok || canvas.X+canvas.W-r.X-r.W < 8 || canvas.Y+canvas.H-r.Y-r.H < 8 {
		t.Fatalf("overview %v, canvas %v", r, canvas)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "map-overview.png"))
	}
	x, y := r.X+r.W/2, r.Y+.75*r.H
	before, z := m.panY, m.zoom
	tt.ClickAt(x, y)
	tt.Frame()
	if m.panY >= before-10 || m.zoom != z {
		t.Fatalf("overview click: pan %f -> %f zoom %f -> %f", before, m.panY, z, m.zoom)
	}
	before = m.panY
	tt.Press(x, y)
	tt.Move(x, y-20)
	tt.Release(x, y-20)
	tt.Frame()
	if m.panY <= before+20 || m.zoom != z || e.Revision() != rev {
		t.Fatalf("overview drag: %f -> %f", before, m.panY)
	}
}

func TestMapKeyboardFollowsLayout(t *testing.T) {
	e, m, tt := testMapPane(t, "# Root\n\n## Alpha\n\nInside\n\n## Beta\n\nOutside", 580)
	for _, layout := range []string{"组织结构图", "时间轴"} {
		if err := tt.Click(layout); err != nil {
			t.Fatal(err)
		}
		m.focusID = e.Doc.Blocks[1].ID
		tt.Frame()
		key := ui.KeyRight
		if layout == "时间轴" {
			key = ui.KeyDown
		}
		tt.Key(0, key)
		tt.Frame()
		if m.selected != e.Doc.Blocks[3].ID {
			t.Fatalf("%s did not navigate from Alpha to Beta", layout)
		}
	}
}
