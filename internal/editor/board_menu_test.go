package editor

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func chooseBoardMenu(tester *ui.Tester, labels ...string) error {
	tester.Advance(200 * time.Millisecond)
	for _, label := range labels[:len(labels)-1] {
		bounds, ok := tester.Find(label)
		if !ok {
			return fmt.Errorf("missing submenu %q", label)
		}
		tester.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
		tester.Advance(400 * time.Millisecond)
	}
	return tester.Click(labels[len(labels)-1])
}

func TestBoardNodeAtContextClick(t *testing.T) {
	for _, zoom := range []float64{.6, 1.7} {
		board := NewBoard(nil)
		defer board.Close()
		options := (&fakeAI{}).options(t)
		options.PickImage = func(at whiteboard.Point) {
			if err := board.InsertImageAt(testPNG(t), at); err != nil {
				t.Fatal(err)
			}
		}
		options.AI.Presets = func() []BoardAIPreset {
			return []BoardAIPreset{{Role: whiteboard.AIImage, Model: BoardAIModel{Connection: "comfyui-zimage", Model: "z-detail", BaseModel: "z-image-turbo-int8", Name: "Detailer"}}}
		}
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(44, 66).Children(func() { BoardView(c, board, options) })
		}, 1400, 900)
		tester.Frame()
		board.Zoom, board.PanX, board.PanY = zoom, -357, 219
		tester.Frame()
		for _, choice := range []struct {
			group, label string
			role         whiteboard.AIRole
			x, y         float32
		}{
			{"输入", "文字节点", whiteboard.AIPrompt, 260, 335},
			{"LoRA 流程（自动连线）", "Detailer", whiteboard.AILoRA, 1100, 680},
			{"输入", "插入图片", whiteboard.AIImageInput, 735, 168},
		} {
			at := board.scenePoint(choice.x, choice.y)
			tester.RightClickAt(board.lastRect.X+choice.x, board.lastRect.Y+choice.y)
			tester.Move(560, 240)
			if err := chooseBoardMenu(tester, "添加 AI 节点", choice.group, choice.label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			found := false
			for _, element := range board.Scene.Elements {
				if node := whiteboard.AINodeOf(element); node != nil && node.Role == choice.role {
					found = true
					if center := whiteboard.ElementBounds(element).Center(); whiteboard.Distance(center, at) > 1e-6 {
						t.Fatalf("%s was placed at %v, click was %v", choice.label, center, at)
					}
				}
			}
			if !found || board.Zoom != zoom || board.PanX != -357 || board.PanY != 219 {
				t.Fatalf("%s missing or viewport moved", choice.label)
			}
		}
	}
}

func TestBoardNodeAtLinkRelease(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		board := NewBoard(nil)
		defer board.Close()
		options := (&fakeAI{}).options(t)
		tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 1400, 900)
		tester.Frame()
		board.Zoom, board.PanX, board.PanY = .8, 110, -60
		role, slot, label := whiteboard.AIPrompt, "", "文本生成"
		if reverse {
			role, slot, label = whiteboard.AIText, "prompt", "文字节点"
		}
		anchor := board.AddAINode(role, board.scenePoint(540, 380), options)
		board.Selected = map[string]bool{}
		tester.Frame()
		startX, startY := slotAt(board, anchor, slot)
		dropX, dropY := float32(1220), float32(700)
		if reverse {
			dropX, dropY = 135, 235
		}
		at := board.scenePoint(dropX, dropY)
		tester.Press(startX, startY)
		tester.Move(dropX-25, dropY-30)
		tester.Release(dropX, dropY)
		tester.Frame()
		if err := tester.Click(label); err != nil {
			t.Fatalf("reverse=%t picker=%+v: %v", reverse, board.ai.picker, err)
		}
		tester.Frame()
		ids := board.SelectedIDs()
		if len(ids) != 1 || ids[0] == anchor {
			t.Fatalf("missing linked node: %v", ids)
		}
		added := board.Scene.ElementByID(ids[0])
		if center := whiteboard.ElementBounds(added).Center(); whiteboard.Distance(center, at) > 1e-6 {
			t.Fatalf("node at %v, release was %v", center, at)
		}
		from, to := anchor, added.ID
		if reverse {
			from, to = to, from
		}
		if board.aiNode(board.Scene.ElementByID(to)).LinkAt("prompt") != from || !board.Undo() || len(board.Scene.Elements) != 1 {
			t.Fatal("connection and node should undo together")
		}
	}
}

func TestBoardMenuSubmenuOpensOnHover(t *testing.T) {
	b, _ := groupedBoard()
	defer b.Close()
	tt := ui.NewTester(func(c *ui.Context) {
		BoardView(c, b, BoardOptions{AI: &BoardAI{}})
	}, 1200, 800)
	tt.Frame()
	tt.RightClickAt(1100, 600)
	tt.Advance(300 * time.Millisecond)
	r, ok := tt.Find("组合与锁定")
	if !ok {
		t.Fatal("group submenu was not exposed")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(400 * time.Millisecond)
	if !tt.HasText("编辑组内节点") {
		t.Fatal("hovering did not expand group actions")
	}
	if dir := os.Getenv("FREEFOLIO_GROUP_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "group-menu.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoardMenuPanelClearance(t *testing.T) {
	for _, click := range []float32{28, 690, 930} {
		board := NewBoard(nil)
		defer board.Close()
		tester := ui.NewTester(func(c *ui.Context) {
			BoardView(c, board, BoardOptions{AI: &BoardAI{}})
		}, 1000, 640)
		tester.SetDark(click > 500)
		tester.Frame()
		tester.RightClickAt(click, 230)
		for index, label := range []string{"组合与锁定", "添加 AI 节点", "输入"} {
			tester.Advance(350 * time.Millisecond)
			row, found := tester.Find(label)
			if !found {
				t.Fatalf("missing menu item %s", label)
			}
			tester.Move(row.X+row.W/2, row.Y+row.H/2)
			tester.Advance(350 * time.Millisecond)
			var panels []ui.Rect
			for _, element := range tester.AccessAll() {
				if element.Role == ui.RoleMenu {
					panels = append(panels, element.Bounds)
				}
			}
			if len(panels) != max(2, index+1) {
				t.Fatalf("%s: unexpected menu panels: %+v", label, panels)
			}
			parent, child := panels[len(panels)-2], panels[len(panels)-1]
			gap := max(child.X-parent.X-parent.W, parent.X-child.X-child.W)
			if gap < 4 || gap > 6 {
				t.Errorf("%s: gap %.1f, parent %+v, child %+v", label, gap, parent, child)
			}
			if len(panels) == 3 && (child.X-parent.X)*(parent.X-panels[0].X) <= 0 {
				t.Errorf("third level folded over the root: %+v", panels)
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" && index != 1 {
				saveSnapshot(t, tester, filepath.Join(dir, fmt.Sprintf("board-menu-%.0f-%d.png", click, index)))
			}
		}
	}
}

func TestBoardContextMenuGroupsActionsAndKeepsGroupEditing(t *testing.T) {
	b, id := groupedBoard()
	defer b.Close()
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, BoardOptions{AI: &BoardAI{}}) }, 1200, 800)
	tt.Frame()
	tt.RightClickAt(1100, 600)
	if got := tt.Menu(); len(got) == 0 || len(got) > 12 {
		t.Fatalf("expected grouped board menu, got %d actions", len(got))
	}
	if err := chooseBoardMenu(tt, "组合与锁定", "编辑组内节点"); err != nil {
		t.Fatal(err)
	}
	if b.isolatedGroup != id {
		t.Fatal("group submenu did not enter member editing")
	}
	tt.RightClickAt(1100, 600)
	if err := chooseBoardMenu(tt, "组合与锁定", "完成组内编辑"); err != nil {
		t.Fatal(err)
	}
	tt.RightClickAt(1100, 600)
	if err := chooseBoardMenu(tt, "编辑", "复制图形"); err != nil {
		t.Fatal(err)
	}
	if len(b.Scene.Elements) != 4 {
		t.Fatal("nested duplicate action was lost")
	}
}
