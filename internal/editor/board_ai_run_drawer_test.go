package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func TestParseAIProgressFraction(t *testing.T) {
	cases := []struct {
		in   string
		want float32
		ok   bool
	}{
		{"45%", 0.45, true},
		{"生成中 100%", 1, true},
		{"3/10", 0.3, true},
		{"", 0, false},
		{"queued", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseAIProgressFraction(tc.in)
		if ok != tc.ok {
			t.Fatalf("%q: ok=%v want %v", tc.in, ok, tc.ok)
		}
		if ok && (got < tc.want-0.001 || got > tc.want+0.001) {
			t.Fatalf("%q: got=%v want %v", tc.in, got, tc.want)
		}
	}
}

func TestBoardAIRunTraceStatusPillAndDrawer(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())

	promptID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{100, 100}, o)
	b.updateAINode(o, promptID, func(n *whiteboard.AINode) {
		n.Instruction = "Draw a quiet mountain"
	})
	imgID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{460, 100}, o)
	b.edit(o, func() {
		b.setAILink(imgID, "prompt", promptID)
	})

	// Verify link run state transitions.
	b.ai.runs[imgID] = &boardAIRun{status: "running"}
	if got := b.aiLinkRunState(promptID, imgID); got != "pulsing" {
		t.Fatalf("expected pulsing link while target running, got %q", got)
	}
	b.ai.runs[imgID] = &boardAIRun{status: "done"}
	if got := b.aiLinkRunState(promptID, imgID); got != "done" {
		t.Fatalf("expected done link after target finished, got %q", got)
	}
	delete(b.ai.runs, imgID)

	// Synchronous RunAI populates runTrace with steps & logs.
	b.RunAI(nil, false, false, o)
	if b.ai.runTrace == nil || b.ai.runTrace.Running || len(b.ai.runTrace.Steps) != 2 {
		t.Fatalf("unexpected runTrace: %+v", b.ai.runTrace)
	}
	finished, failed, _ := b.ai.runTrace.counts()
	if finished != 2 || failed != 0 {
		t.Fatalf("unexpected trace counts: finished=%d failed=%d", finished, failed)
	}

	tt := ui.NewTester(func(c *ui.Context) {
		BoardView(c, b, o)
	}, 1100, 760)
	tt.Frame()
	if !tt.HasText(i18n.T("运行详情")) {
		t.Fatalf("expected live status pill details button, texts=%q", tt.Texts())
	}
	if err := tt.Click(i18n.T("运行详情")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !b.ai.runDrawerOpen || !tt.HasText(i18n.T("第 1 次运行")) {
		t.Fatalf("run drawer did not open, open=%v texts=%q", b.ai.runDrawerOpen, tt.Texts())
	}
	for _, tab := range []string{i18n.T("日志"), i18n.T("数据"), i18n.T("步骤")} {
		if err := tt.Click(tab); err != nil {
			t.Fatalf("click drawer tab %s: %v", tab, err)
		}
		tt.Frame()
	}
	// Clicking "设为参考图" creates a connected downstream AIImage node and undoes cleanly.
	b.selectIDs([]string{imgID})
	tt.Frame()
	beforeCount := len(b.Scene.Elements)
	if err := tt.Click(i18n.T("设为参考图")); err != nil {
		t.Fatalf("click use as reference: %v", err)
	}
	tt.Frame()
	if len(b.Scene.Elements) != beforeCount+1 {
		t.Fatalf("expected new downstream image node, count %d -> %d", beforeCount, len(b.Scene.Elements))
	}
	ids := b.SelectedIDs()
	if len(ids) != 1 {
		t.Fatalf("expected newly created node selected, got %v", ids)
	}
	newNode := b.aiNode(b.Scene.ElementByID(ids[0]))
	if newNode == nil || newNode.Role != whiteboard.AIImage || newNode.LinkAt("image.0") != imgID {
		t.Fatalf("unexpected reference node: %+v", newNode)
	}
	b.RunAction("undo", o)
	if len(b.Scene.Elements) != beforeCount {
		t.Fatalf("undo did not remove reference node, count=%d", len(b.Scene.Elements))
	}
}
