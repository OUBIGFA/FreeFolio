package editor

import (
	"image/color"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardAILinkDrawsArrowlessBezierCurve(t *testing.T) {
	b := NewBoard(whiteboard.NewScene())
	o := BoardOptions{AI: &BoardAI{}}
	src := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{180, 260}, o)
	dst := b.AddAINode(whiteboard.AIText, whiteboard.Point{760, 260}, o)
	b.setAILink(dst, "prompt", src)
	b.Selected = map[string]bool{}
	b.Zoom, b.PanX, b.PanY = 1, 0, 0
	b.fitted = true

	links := b.aiLinks()
	if len(links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(links))
	}
	end := links[0].curve[3]
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.Hex("#FFFFFF"), 0)
			b.paintAILink(p, links[0].curve, ui.Hex("#2563EB"), 2.2, 1)
		})
	}, 1000, 600, 1)

	// Measure the vertical thickness of colored pixels 6px before the target port.
	// A plain 2.2px cubic stroke occupies ~2-4 rows; a filled arrowhead would be >= 9 rows tall.
	sampleX := int(end[0]) - 6
	sampleY := int(end[1])
	colored := 0
	for dy := -12; dy <= 12; dy++ {
		px := color.NRGBAModel.Convert(img.At(sampleX, sampleY+dy)).(color.NRGBA)
		if int(px.B)-int(px.R) > 40 {
			colored++
		}
	}
	if colored < 1 || colored > 5 {
		t.Fatalf("expected arrowless link stroke (1..5px tall) at x=%d y=%d, got %d colored rows", sampleX, sampleY, colored)
	}
}

func TestBoardAIPortClickQuickConnectSpawnsWithoutOverlap(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	srcID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{220, 320}, o)
	b.Selected = map[string]bool{}
	tt.Frame()

	// Click the output port without dragging to open OpenTV-style quick connect menu.
	ox, oy := slotAt(b, srcID, "")
	tt.ClickAt(ox, oy)
	tt.Frame()
	if b.ai.picker == nil || !b.ai.picker.portClick {
		t.Fatalf("port click did not open quick-connect picker: %+v", b.ai.picker)
	}
	if !tt.HasText(i18n.T("引用此输出创建下游")) {
		t.Fatalf("missing port-click quick-connect header: %q", tt.Texts())
	}
	if err := tt.Click(i18n.T("文本生成")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	var created *whiteboard.Element
	for _, e := range b.Scene.Elements {
		if n := whiteboard.AINodeOf(e); n != nil && n.Role == whiteboard.AIText {
			created = e
		}
	}
	if created == nil {
		t.Fatal("quick-connect did not spawn downstream text node")
	}
	srcEl := b.Scene.ElementByID(srcID)
	if whiteboard.AINodeOf(created).LinkAt("prompt") != srcID {
		t.Fatal("quick-connect did not wire output to prompt slot")
	}
	if created.X < srcEl.X+srcEl.W+50 {
		t.Fatalf("spawned node overlapped or not placed to the right: src=%+v created=%+v", srcEl, created)
	}
	noArrows(t, b)
}

func TestBoardAIStalePropagationBranchAndDownstreamRun(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()

	aID := b.AddAINode(whiteboard.AIText, whiteboard.Point{160, 280}, o)
	bID := b.AddAINode(whiteboard.AIText, whiteboard.Point{620, 280}, o)
	cID := b.AddAINode(whiteboard.AIText, whiteboard.Point{1080, 280}, o)
	b.updateAINode(o, aID, func(n *whiteboard.AINode) { n.Instruction = "step A" })
	b.updateAINode(o, bID, func(n *whiteboard.AINode) { n.Instruction = "step B" })
	b.updateAINode(o, cID, func(n *whiteboard.AINode) { n.Instruction = "step C" })
	b.edit(o, func() {
		_ = b.connectAI(b.Scene.ElementByID(aID), b.Scene.ElementByID(bID), true)
		_ = b.connectAI(b.Scene.ElementByID(bID), b.Scene.ElementByID(cID), true)
	})

	// Run entire chain so all outputs exist and are fresh.
	b.RunAI(nil, false, false, o)
	if len(b.Scene.AIStaleNodeIDs()) != 0 {
		t.Fatalf("fresh graph reported stale nodes: %v", b.Scene.AIStaleNodeIDs())
	}

	// Mutating A marks downstream B and C stale.
	b.updateAINode(o, aID, func(n *whiteboard.AINode) { n.Instruction = "step A updated" })
	stale := b.Scene.AIStaleNodeIDs()
	if len(stale) != 2 {
		t.Fatalf("expected 2 stale downstream nodes (B and C), got %v", stale)
	}
	tt.Frame()
	if !tt.HasText(i18n.T("更新过期 (2)")) {
		t.Fatalf("toolbar did not expose stale rerun pill: %q", tt.Texts())
	}

	// Branching B creates a sibling right below B with its incoming link from A preserved and outputs cleared.
	branchID := b.BranchAINode(bID, o)
	if branchID == "" {
		t.Fatal("BranchAINode failed")
	}
	branchEl := b.Scene.ElementByID(branchID)
	bEl := b.Scene.ElementByID(bID)
	branchNode := whiteboard.AINodeOf(branchEl)
	if branchNode.LinkAt("text.0") != aID || len(branchNode.Outputs) != 0 || branchEl.Y < bEl.Y+bEl.H {
		t.Fatalf("unexpected branch node state: el=%+v node=%+v", branchEl, branchNode)
	}

	// Running from A with RunAIDownstream executes A, B, C, and branchID, clearing stale state.
	beforeJobs := len(f.jobs)
	b.RunAIDownstream(aID, true, o)
	if len(f.jobs) != beforeJobs+4 {
		t.Fatalf("expected 4 jobs for A + B + C + branch, got %d", len(f.jobs)-beforeJobs)
	}
	if len(b.Scene.AIStaleNodeIDs()) != 0 {
		t.Fatalf("downstream run left stale nodes: %v", b.Scene.AIStaleNodeIDs())
	}
}

func TestBoardAIMultiSelectBarAndCanvasNodeList(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()

	id1 := b.AddAINode(whiteboard.AIText, whiteboard.Point{200, 260}, o)
	id2 := b.AddAINode(whiteboard.AIText, whiteboard.Point{680, 420}, o)
	b.updateAINode(o, id1, func(n *whiteboard.AINode) { n.Title = "剧本初稿"; n.Instruction = "write" })
	b.updateAINode(o, id2, func(n *whiteboard.AINode) { n.Title = "分镜润色"; n.Instruction = "polish" })
	b.selectIDs([]string{id1, id2})
	tt.Frame()

	for _, want := range []string{i18n.T("已选 2 个节点"), i18n.T("批量运行"), i18n.T("自动整理")} {
		if !tt.HasText(want) {
			t.Fatalf("missing multi-select bar item %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click(i18n.T("批量运行")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(f.jobs) != 2 {
		t.Fatalf("multi-select batch run executed %d jobs, want 2", len(f.jobs))
	}

	// Open AI bar and switch to active canvas node list tab.
	b.ai.bar = true
	b.ai.barTab = 1
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "剧本初稿") || !strings.Contains(joined, "分镜润色") {
		t.Fatalf("canvas node list missing active nodes:\n%s", joined)
	}
}
