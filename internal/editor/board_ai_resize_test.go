package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAITextEntryFollowsZoomAndPreservesOldCard(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := BoardOptions{AI: &BoardAI{}}
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1180, 780)
	defer tt.Close()
	tt.Frame()
	b.ai.bar = true
	tt.Frame()
	if err := tt.Click("文字节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e, _ := b.selectedAINode()
	if e == nil || e.W < 460 || e.H < 330 || b.ai.bar {
		t.Fatalf("new text node is too small or covered by the library: %+v", e)
	}
	paragraph := "从清晨的书店开始，镜头跟随读者走到窗边。\n\n请保留玻璃上的雨痕和木桌的纹理，让窗外的街景轻微虚化。"
	tt.Type(paragraph)
	tt.Frame()
	if got := b.aiNode(e).Instruction; got != paragraph {
		t.Fatalf("new node did not receive text: %q", got)
	}
	center := b.viewCenter()
	snapshot := func(name string) {
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "text-"+name+".png"))
		}
	}
	snapshot("new")
	b.zoomAt(590, 390, .2)
	tt.Frame()
	more := strings.Repeat("\n\n"+paragraph, 6)
	tt.SetClipboard(more)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	snapshot("pasted")
	b.zoomAt(590, 390, 5)
	tt.Frame()
	tt.Type("结束")
	tt.Frame()
	if got := b.aiNode(e).Instruction; got != paragraph+more+"结束" {
		t.Fatalf("changing zoom interrupted editing: %q", got)
	}
	// A saved node at the old size needs a large editor at 100% too.
	e.W, e.H = 290, 180
	e.X, e.Y = center[0]-145, center[1]-90
	whiteboard.Touch(e)
	tt.Frame()
	field, ok := tt.Access("文字内容")
	if !ok || field.Bounds.W < 420 || field.Bounds.H < 240 {
		t.Fatalf("cramped legacy editor: %+v", field)
	}
	snapshot("legacy")
	tt.Key(0, ui.KeyEscape)
	tt.ClickAt(880, 650)
	tt.Frame()
	if e.W != 290 || e.H != 180 || e.X+145 != center[0] || e.Y+90 != center[1] {
		t.Fatal("opening the editor moved or resized a saved node")
	}
}

// dragTextGrip shows a board with one node of role and drags its text
// grip by (dx, dy), returning the board and the node.
func dragTextGrip(t *testing.T, role whiteboard.AIRole, dx, dy float32) (*Board, string, float64, float64) {
	t.Helper()
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	id := b.AddAINode(role, whiteboard.Point{400, 300}, o)
	b.fitted = true
	b.Zoom = 1
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	tt.Frame()
	e := b.Scene.ElementByID(id)
	w, h := e.W, e.H
	grip, ok := tt.Find("调整输入框大小")
	if !ok {
		t.Fatalf("%s node has no resize grip: %q", role, tt.Texts())
	}
	x, y := grip.X+grip.W/2, grip.Y+grip.H/2
	drag(tt, x, y, x+dx, y+dy)
	return b, id, w, h
}

func TestAIPromptFieldResizesByGrip(t *testing.T) {
	b, id, _, startH := dragTextGrip(t, whiteboard.AIImage, 0, 60)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
	if got := n.Params.TextHeight; got < aiPromptHeight+50 || got > aiPromptHeight+70 {
		t.Fatalf("prompt height = %v, want about %v", got, aiPromptHeight+60)
	}
	if grown := b.Scene.ElementByID(id).H - startH; grown < 50 || grown > 70 {
		t.Fatalf("card grew by %v, want the prompt's growth", grown)
	}
	if !b.Undo() || whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.TextHeight != 0 || b.Scene.ElementByID(id).H != startH {
		t.Fatal("prompt resize is not one undo step")
	}
}

func TestAITextNodeResizesByGrip(t *testing.T) {
	b, id, w, h := dragTextGrip(t, whiteboard.AIPrompt, 80, 100)
	e := b.Scene.ElementByID(id)
	if e.W < w+70 || e.H < h+90 {
		t.Fatalf("text node %vx%v, want about %vx%v", e.W, e.H, w+80, h+100)
	}
	if !b.Undo() || b.Scene.ElementByID(id).W != w || b.Scene.ElementByID(id).H != h {
		t.Fatal("text node resize is not one undo step")
	}
}

func TestAIHashIgnoresTextHeight(t *testing.T) {
	n := &whiteboard.AINode{Role: whiteboard.AIImage, Instruction: "cat"}
	before := whiteboard.AIHash(n, nil)
	n.Params.TextHeight = 240
	if whiteboard.AIHash(n, nil) != before {
		t.Fatal("resizing the prompt invalidated the cached result")
	}
}
