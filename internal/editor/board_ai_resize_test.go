package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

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
