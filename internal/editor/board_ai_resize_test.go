package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAITextNodeHeaderMovesWithoutEditing(t *testing.T) {
	for _, zoom := range []float64{.2, .5, 1} {
		t.Run(fmt.Sprint(zoom), func(t *testing.T) {
			b := NewBoard(nil)
			defer b.Close()
			o := BoardOptions{AI: &BoardAI{}}
			id := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{}, o)
			e := b.Scene.ElementByID(id)
			if zoom == 1 {
				// Saved cards can need expansion at normal zoom.
				e.X, e.Y, e.W, e.H = -145, -90, 290, 180
				whiteboard.Touch(e)
			}
			b.selectIDs(nil)
			b.Zoom, b.PanX, b.PanY, b.fitted = zoom, 480, 380, true
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
			defer tt.Close()
			tt.Frame()
			check := func(stage string, expanded bool) {
				t.Helper()
				area, ok := tt.Find("文字内容")
				if (ok && area.W > 400) != expanded {
					t.Fatalf("%s: field=%+v, want expanded=%t", stage, area, expanded)
				}
			}
			x, y, _, _ := b.canvasRect(0, e.Y+aiHeader/2, 0, 0)
			oldX := e.X
			tt.Press(x, y)
			check("press header", false)
			tt.Move(x+60, y)
			check("drag header", false)
			tt.Release(x+60, y)
			check("selection", false)
			if !b.Selected[id] || e.X != oldX+60/zoom {
				t.Fatalf("header drag moved node from %g to %g", oldX, e.X)
			}
			tt.ClickAt(x+60, 380)
			check("click input", true)
			tt.Type("输入")
			tt.Key(0, ui.KeyEscape)
			check("escape", false)
			if b.aiNode(e).Instruction != "输入" {
				t.Fatal("leaving the editor lost the text")
			}
			tt.Key(0, ui.KeyEnter)
			check("keyboard edit", true)
		})
	}
}

func TestAIExpandedTextOwnsCoveredControls(t *testing.T) {
	for _, zoom := range []float64{.2, .5} {
		t.Run(fmt.Sprint(zoom), func(t *testing.T) {
			b := NewBoard(nil)
			defer b.Close()
			o := BoardOptions{AI: &BoardAI{}}
			left := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{}, o)
			right := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{520, 0}, o)
			b.selectIDs(nil)
			b.Zoom, b.PanX, b.PanY, b.fitted = zoom, 480, 380, true
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
			defer tt.Close()
			tt.Frame()
			tt.ClickAt(480, 380)
			tt.Type(strings.Repeat("Long line of text\n", 30))
			if !b.Selected[left] {
				t.Fatal("first field did not open")
			}
			// This point is inside the second node's field (or its zoom
			// button), behind the right half of the expanded first field.
			x, y, _, _ := b.canvasRect(410, 0, 0, 0)
			tt.Move(x, y)
			wantBoardCursor(t, tt, ui.CursorText)
			tt.Wheel(x, y, 0, -40)
			drag(tt, 260, 310, x, y)
			tt.ClickAt(x, y)
			tt.Type("输入")
			node := b.Scene.ElementByID(left)
			rect := b.aiPromptExpandedRect(node)
			edge := rect.X + rect.W - 5
			tt.Move(edge, y)
			tt.Wheel(edge, y, 0, 50)
			tt.ClickAt(edge, y)
			tt.Type("边缘")
			gx, gy := rect.X+rect.W-10, rect.Y+rect.H-10
			drag(tt, gx, gy, gx+40, gy+48)
			tt.Type("调整")
			if b.aiPromptExpandedRect(node).W <= rect.W || b.PanY != 380 || !b.Selected[left] {
				t.Fatalf("editor resize changed canvas or selection: pan=%g selected=%v", b.PanY, b.Selected)
			}
			if !strings.Contains(b.aiNode(node).Instruction, "输入边缘调整") || b.aiNode(b.Scene.ElementByID(right)).Instruction != "" {
				t.Fatal("typing left the expanded field")
			}
			tt.ClickAt(950, 590)
			tt.ClickAt(x, y)
			tt.Type("下一个")
			if got := b.aiNode(b.Scene.ElementByID(right)).Instruction; got != "下一个" {
				t.Fatalf("second node after dismissal = %q", got)
			}
		})
	}
}

func TestAITextCardCoversLinkMidpoint(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := BoardOptions{AI: &BoardAI{}}
	from := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{-700, 0}, o)
	to := b.AddAINode(whiteboard.AIText, whiteboard.Point{700, 0}, o)
	b.setAILink(to, "prompt", from)
	mid := aiSplineAt(b.aiLinks()[0].curve, .5)
	id := b.AddAINode(whiteboard.AIPrompt, mid, o)
	b.PanX, b.PanY, b.fitted = 600-mid[0], 390-mid[1], true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(40, 0, 0, 90).Children(func() { BoardView(c, b, o) })
	}, 1200, 800)
	defer tt.Close()
	tt.Frame()
	x, y := b.screenPoint(mid)
	tt.Move(x, y)
	wantBoardCursor(t, tt, ui.CursorText)
	tt.ClickAt(x, y)
	tt.Type("编辑")
	e := b.Scene.ElementByID(id)
	if b.ai.link != nil || b.aiNode(e).Instruction != "编辑" {
		t.Fatal("link midpoint intercepted text input")
	}
	tt.Key(0, ui.KeyEscape)
	e.Y = mid[1] - aiHeader/2
	whiteboard.Touch(e)
	tt.Frame()
	tt.Move(x, y)
	wantBoardCursor(t, tt, ui.CursorGrab)
	oldX := e.X
	drag(tt, x, y, x+45, y)
	if b.ai.link != nil || e.X != oldX+45 {
		t.Fatal("link midpoint intercepted a header drag")
	}
}

func TestAIExpandedTextRestoresCachedCardOnEscape(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := BoardOptions{AI: &BoardAI{}}
	for i := range 510 {
		x, y := float64(680+i%20*24), float64(-600+i/20*24)
		b.Scene.Elements = append(b.Scene.Elements, whiteboard.NewElement(whiteboard.KindRectangle, x, y, 18, 12))
	}
	id := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{}, o)
	b.Zoom, b.PanX, b.PanY, b.fitted = .2, 480, 380, true
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	defer tt.Close()
	tt.Frame()
	tt.ClickAt(480, 380)
	tt.Type("正文")
	layer := b.viewCache.layer
	tt.Key(0, ui.KeyEscape)
	if layer == nil || layer == b.viewCache.layer || !b.Selected[id] {
		t.Fatal("the selected card was not restored in the dense scene")
	}
}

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
