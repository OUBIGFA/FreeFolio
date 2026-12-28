package editor

import (
	"context"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// fourImageRuns makes the fake service return four images per run.
func fourImageRuns(o BoardOptions) {
	prepare := o.AI.Prepare
	o.AI.Prepare = func() (*BoardAIRunner, error) {
		runner, err := prepare()
		media := runner.Media
		runner.Media = func(ctx context.Context, job BoardAIJob, report func(string)) ([]BoardAIMedia, error) {
			out, err := media(ctx, job, report)
			if err != nil {
				return nil, err
			}
			return []BoardAIMedia{out[0], out[0], out[0], out[0]}, nil
		}
		return runner, err
	}
}

// "全部铺开" puts the run's images beside the node as one named group in one
// undo step; the node keeps its results.
func TestBoardAISpreadBatch(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	fourImageRuns(o)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 1000)
	tt.Frame()
	id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{300, 300}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "four" })
	b.RunAI([]string{id}, false, true, o)
	node := b.Scene.ElementByID(id)
	if got := len(b.aiNode(node).BatchImages()); got != 4 {
		t.Fatalf("batch %d", got)
	}
	before := len(b.Scene.Elements)
	b.selectIDs([]string{id})
	tt.Frame()
	b.ai.panel = true
	tt.Frame()
	if !tt.HasText("完成后自动铺开到白板") {
		t.Fatal("the settings panel misses the placement option")
	}
	b.ai.panel = false
	tt.Frame()
	if err := tt.Click("全部铺开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ids := b.SelectedIDs()
	if len(b.Scene.Elements) != before+4 || len(ids) != 4 {
		t.Fatalf("elements %d (was %d), selected %d", len(b.Scene.Elements), before, len(ids))
	}
	first, last := b.Scene.ElementByID(ids[0]), b.Scene.ElementByID(ids[3])
	if first.X <= node.X+node.W || last.Y <= first.Y || last.X <= first.X {
		t.Fatalf("not a 2×2 grid beside the node: first %v,%v last %v,%v", first.X, first.Y, last.X, last.Y)
	}
	if g := first.GroupIDs; len(g) != 1 || b.Scene.GroupNames[g[0]] != "第 1 次生成" {
		t.Fatalf("group %v %v", g, b.Scene.GroupNames)
	}
	if len(b.aiNode(node).Outputs) != 4 {
		t.Fatal("spreading changed the node's results")
	}
	if !b.Undo() || len(b.Scene.Elements) != before {
		t.Fatal("one undo should take the spread back")
	}
}

// With "完成后自动铺开到白板" a finished run spreads by itself; toggling the
// option keeps the cached result.
func TestBoardAIAutoSpread(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	fourImageRuns(o)
	b := NewBoard(whiteboard.NewScene())
	id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{300, 300}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "four" })
	hashBefore := whiteboard.AIHash(b.aiNode(b.Scene.ElementByID(id)), nil)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.AutoSpread = true })
	if whiteboard.AIHash(b.aiNode(b.Scene.ElementByID(id)), nil) != hashBefore {
		t.Fatal("the placement option changed the run's hash")
	}
	before := len(b.Scene.Elements)
	b.RunAI([]string{id}, false, true, o)
	if len(b.Scene.Elements) != before+4 {
		t.Fatalf("auto spread placed %d", len(b.Scene.Elements)-before)
	}
	if !b.Undo() || len(b.Scene.Elements) != before || len(b.aiNode(b.Scene.ElementByID(id)).Outputs) != 4 {
		t.Fatal("undo should first take back the spread, keeping the results")
	}
}
