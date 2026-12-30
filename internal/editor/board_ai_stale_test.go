package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func staleBoard(t *testing.T, count int) (*Board, BoardOptions, []string) {
	t.Helper()
	b := NewBoard(nil)
	t.Cleanup(b.Close)
	o := (&fakeAI{}).options(t)
	b.Zoom, b.fitted = 0.75, true
	var ids []string
	for i := range count {
		e := whiteboard.NewAINode(whiteboard.AIText, 3000+float64(i)*600, -1400)
		n := whiteboard.AINodeOf(e)
		n.Title = fmt.Sprintf("分镜 %02d", i+1)
		n.Connection, n.Model = "c", "m-text"
		n.Instruction = "根据剧本生成镜头说明"
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "text", Text: "山间小路"}, {Kind: "text", Text: "大海"}})
		n.InputHash, n.Stale, n.StaleReason = "original", true, "上游节点已修改"
		if err := whiteboard.SetAINode(e, n); err != nil {
			t.Fatal(err)
		}
		b.Scene.Elements = append(b.Scene.Elements, e)
		ids = append(ids, e.ID)
	}
	return b, o, ids
}

func clickStaleAction(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok || button.Offscreen {
		t.Fatalf("cannot reach %q: %v, %q", label, button.Bounds, tt.Texts())
	}
	r := button.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

func TestBoardAIStaleLocateAndClear(t *testing.T) {
	b, o, ids := staleBoard(t, 2)
	b.setAILink(ids[1], "text.0", ids[0])
	o.AI.LoadRunHistory = func() []BoardAIRunRecord {
		return []BoardAIRunRecord{{RunNumber: 1, Steps: []BoardAIRunStepRecord{{NodeID: ids[0], Status: "done"}}}}
	}
	changes := 0
	o.OnChange = func() { changes++ }
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1100, 720)
	tt.Frame()
	history := b.ExportRunHistory(tt.Now())
	before, err := b.Scene.Encode()
	if err != nil {
		t.Fatal(err)
	}
	checkLocation := func(id string) {
		t.Helper()
		e := b.Scene.ElementByID(id)
		x, y := b.screenPoint(whiteboard.ElementBounds(e).Center())
		if !slices.Equal(b.SelectedIDs(), []string{id}) || x != 550 || y != 360 || b.Zoom != .75 {
			t.Fatalf("view missed %s: selected %v, screen (%v, %v), zoom %v", id, b.SelectedIDs(), x, y, b.Zoom)
		}
	}
	clickStaleAction(t, tt, "更新过期 (2)")
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "stale-two.png"))
	}
	clickStaleAction(t, tt, "定位到「分镜 02」")
	checkLocation(ids[1])
	if after, err := b.Scene.Encode(); err != nil || after != before || b.AIRunSeq() != 1 || changes != 0 || tt.HasText("过期节点") {
		t.Fatalf("locating changed the board, ran a node or left the list open: %v, %d changes", err, changes)
	}
	clickStaleAction(t, tt, "更新过期 (2)")
	want := whiteboard.AINodeOf(b.Scene.ElementByID(ids[1]))
	want.Stale, want.StaleReason = false, ""
	clickStaleAction(t, tt, "清除「分镜 02」的过期标记")
	if !slices.Equal(b.Scene.AIStaleNodeIDs(), ids[:1]) || !tt.HasText("更新过期 (1)") || changes != 1 {
		t.Fatalf("single clear: %v, %d changes, %q", b.Scene.AIStaleNodeIDs(), changes, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	clickStaleAction(t, tt, "更新过期 (1)")
	checkLocation(ids[0])
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "stale-one.png"))
	}
	clickStaleAction(t, tt, "清除「分镜 01」的过期标记")
	if tt.HasText("过期节点") || tt.HasText("更新过期 (1)") || len(b.Scene.AIStaleNodeIDs()) != 0 || b.AIRunSeq() != 1 || changes != 2 {
		t.Fatalf("last clear left a stale marker or ran a node: %q", tt.Texts())
	}
	if len(history) != 1 || !reflect.DeepEqual(b.ExportRunHistory(tt.Now()), history) {
		t.Fatal("clearing stale markers changed run history")
	}
	raw, err := b.Scene.Encode()
	if err != nil {
		t.Fatal(err)
	}
	scene, err := whiteboard.Decode(raw)
	if err != nil || len(scene.AIStaleNodeIDs()) != 0 || !reflect.DeepEqual(whiteboard.AINodeOf(scene.ElementByID(ids[1])), want) {
		t.Fatalf("cleared marker or output history did not round-trip: %v", err)
	}
	b.updateAINode(o, ids[0], func(n *whiteboard.AINode) { n.Instruction = "new prompt" })
	if !slices.Equal(b.Scene.AIStaleNodeIDs(), ids[1:]) {
		t.Fatal("clearing a marker suppressed subsequent upstream changes")
	}
}

func TestBoardAIStaleBulkClearAndRerun(t *testing.T) {
	b, o, ids := staleBoard(t, 3)
	b.Scene.ElementByID(ids[2]).Locked = true
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 960, 640)
	tt.Frame()
	clickStaleAction(t, tt, "更新过期 (3)")
	clickStaleAction(t, tt, "全部清除")
	if !slices.Equal(b.Scene.AIStaleNodeIDs(), ids[2:]) || !tt.HasText("已锁定") || b.AIRunSeq() != 0 {
		t.Fatal("bulk clear should keep only the locked marker without running")
	}
	clickStaleAction(t, tt, "定位到「分镜 03」")
	if !b.Selected[ids[2]] || !b.Undo() || !slices.Equal(b.Scene.AIStaleNodeIDs(), ids) {
		t.Fatal("locked node could not be located or batch undo failed")
	}
	b.ReadOnly = true
	b.clearAIStale(ids, o)
	if !slices.Equal(b.Scene.AIStaleNodeIDs(), ids) {
		t.Fatal("read-only board changed")
	}
	tt.Frame()
	clickStaleAction(t, tt, "更新过期 (3)")
	clickStaleAction(t, tt, "重新生成 (2)")
	if b.AIRunSeq() != 1 || !slices.Equal(b.Scene.AIStaleNodeIDs(), ids[2:]) {
		t.Fatalf("explicit rerun left %v, error %v", b.Scene.AIStaleNodeIDs(), b.err)
	}
}

func TestBoardAIStaleListFitsAndScrolls(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLanguage(lang)
		b, o, ids := staleBoard(t, 24)
		title := strings.Repeat("山间小路和远处的树林", 6)
		b.updateAINode(o, ids[0], func(n *whiteboard.AINode) { n.Title = title })
		tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 640, 420)
		if lang == "en" {
			tt.SetDark(true)
			tt.SetScale(1.5)
		}
		tt.Frame()
		trigger := fmt.Sprintf(i18n.T("更新过期 (%d)"), len(ids))
		clickStaleAction(t, tt, trigger)
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "stale-"+lang+".png"))
		}
		panel, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("过期节点"))
		r := panel.Bounds
		btn, _ := tt.AccessByRole(ui.RoleButton, trigger)
		clear, _ := tt.AccessByRole(ui.RoleButton, fmt.Sprintf(i18n.T("清除「%s」的过期标记"), title))
		if !ok || r.X < 0 || r.X+r.W > 640 || r.Y+r.H > 420 || r.Y < btn.Bounds.Y+btn.Bounds.H+8 ||
			clear.Bounds.W == 0 || clear.Bounds.X+clear.Bounds.W > r.X+r.W-scrollbarGutter-8 {
			t.Fatalf("%s invalid panel %v, trigger %v, clear %v", lang, r, btn.Bounds, clear.Bounds)
		}
		tt.Scroll(r.X+50, r.Y+r.H-50, 0, 2000)
		tt.Frame()
		if b.PanX != 0 || b.PanY != 0 || b.Zoom != .75 {
			t.Fatal("scrolling the list moved the canvas")
		}
		clickStaleAction(t, tt, fmt.Sprintf(i18n.T("定位到「%s」"), "分镜 24"))
		if !b.Selected[ids[23]] {
			t.Fatal("last entry did not locate its node")
		}
		clickStaleAction(t, tt, trigger)
		clickStaleAction(t, tt, i18n.T("全部清除"))
		if tt.HasText(trigger) || tt.HasText(i18n.T("过期节点")) || !b.Undo() || !slices.Equal(b.Scene.AIStaleNodeIDs(), ids) {
			t.Fatal("bulk clear did not dismiss or undo in a single step")
		}
	}
}
