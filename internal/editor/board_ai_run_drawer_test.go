package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardAIRunDetailReturnsActualEvents(t *testing.T) {
	board := NewBoard(nil)
	defer board.Close()
	options := (&fakeAI{}).options(t)
	options.AI.Default = func(whiteboard.AIRole) BoardAIModel {
		return BoardAIModel{Connection: "provider", Model: "gemini-4-neon"}
	}
	const reasoning = "已核对参考图中的把手位置和杯口比例"
	const answer = "杯体高度为 9 厘米，杯口直径为 8 厘米，右侧保留圆弧把手。使用浅蓝色陶瓷材质，底座边缘做小圆角，杯底与工作平面对齐。"
	options.AI.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{Text: func(_ context.Context, job BoardAIJob) (string, error) {
			job.OnEvent(agent.Event{Kind: agent.ReasoningDelta, Text: "已核对参考图"})
			job.OnEvent(agent.Event{Kind: agent.ReasoningDelta, Text: "中的把手位置和杯口比例"})
			job.OnEvent(agent.Event{Kind: agent.TextDelta, Text: "杯体高度"})
			job.OnEvent(agent.Event{Kind: agent.StepDone, Message: agent.Message{Text: answer, Reasoning: reasoning, Native: json.RawMessage("private-signature")}, Usage: agent.Usage{Input: 974, Output: 106}})
			return answer, nil
		}}, nil
	}
	nodeID := board.AddAINode(whiteboard.AIText, whiteboard.Point{240, 270}, options)
	board.RunAI([]string{nodeID}, false, false, options)
	node := board.Scene.ElementByID(nodeID)
	if out := board.aiNode(node).Output(); out == nil || out.Text != answer || strings.Contains(string(node.CustomData), reasoning) {
		t.Fatal("reasoning mixed into board output")
	}
	tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 960, 670)
	tester.Frame()
	if err := tester.Click(i18n.T("运行详情")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, label := range []string{reasoning, answer, i18n.T("思考过程"), "用量：输入 974，输出 106（Token）"} {
		if !tester.HasText(label) {
			t.Fatalf("missing %s in drawer: %v", label, tester.Texts())
		}
	}
	if strings.Contains(strings.Join(tester.Texts(), " "), "private-signature") {
		t.Fatal("provider metadata displayed")
	}
	for _, layout := range []struct {
		width int
		dark  bool
		name  string
	}{{960, false, "run"}, {620, true, "run-side"}, {619, false, "run-stack"}, {380, true, "run-compact"}} {
		tester.SetSize(layout.width, 560)
		tester.SetDark(layout.dark)
		tester.Advance(time.Second)
		tester.Frame()
		status, found := tester.AccessByRole(ui.RoleStatus, "")
		redo, visible := tester.Find(i18n.T("重做"))
		if !found || !visible || status.Bounds.Y+status.Bounds.H > redo.Y-4 && status.Bounds.X < redo.X+redo.W+4 {
			t.Errorf("%d: run status %+v conflicts with footer %+v", layout.width, status.Bounds, redo)
		}
		var last float32
		for _, label := range []string{"步骤", "日志", "数据"} {
			bounds, ok := tester.Find(label)
			if !ok || bounds.X < last || bounds.X+bounds.W > float32(layout.width) {
				t.Fatalf("%s: invalid tab bounds %+v", label, bounds)
			}
			last = bounds.X + bounds.W
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tester, filepath.Join(dir, layout.name+".png"))
		}
	}
	board.RunAI([]string{nodeID}, false, false, options)
	tester.Frame()
	if tester.HasText(reasoning) || !tester.HasText(i18n.T("输入未变化，沿用上次结果")) {
		t.Fatal("cached result replayed a prior response")
	}
}

func TestBoardAIRunDetailModelingAttemptsAndFailure(t *testing.T) {
	board := NewBoard(nil)
	defer board.Close()
	options := (&fakeAI{}).options(t)
	options.AI.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{Media: func(_ context.Context, job BoardAIJob, progress func(string)) ([]BoardAIMedia, error) {
			progress("modeling")
			job.OnEvent(agent.Event{Kind: agent.StepDone, Message: agent.Message{Reasoning: "first summary"}})
			call := agent.ToolCall{Name: "bob_eval", Args: "not for display"}
			job.OnEvent(agent.Event{Kind: agent.ToolStart, Call: call})
			job.OnEvent(agent.Event{Kind: agent.ToolDone, Call: call, Result: "invalid shape", IsError: true})
			job.OnEvent(agent.Event{Kind: agent.ReasoningDelta, Text: "second summary"})
			return nil, errors.New("provider interrupted")
		}}, nil
	}
	nodeID := board.AddAINode(whiteboard.AIBob3D, whiteboard.Point{200, 200}, options)
	board.updateAINode(options, nodeID, func(node *whiteboard.AINode) { node.Instruction = "model a cup" })
	board.RunAI([]string{nodeID}, false, true, options)
	step := board.ai.runTrace.detailStep("")
	if step.Error != "provider interrupted" || len(step.Replies) != 2 || step.Replies[0].Reasoning.String() != "first summary" || step.Replies[1].Reasoning.String() != "second summary" {
		t.Fatalf("lost responses on error: %+v", step)
	}
	if tools := step.Replies[0].Tools; len(tools) != 1 || !strings.Contains(tools[0], "invalid shape") || strings.Contains(tools[0], "not for display") {
		t.Fatalf("unexpected tools: %v", tools)
	}
}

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

func TestBoardAIMultiRunStatusSwitchingAndIndependentStop(t *testing.T) {
	board := NewBoard(nil)
	defer board.Close()

	updates := make(chan func(), 64)
	// A runner returns before the flow posts its completion to the UI.
	// Process updates until the requested transition has actually happened.
	drainUntil := func(ready func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !ready() {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for the run status update")
			}
		}
	}

	var startedA, startedB bool
	releaseB := make(chan struct{})

	options := (&fakeAI{}).options(t)
	options.Dispatch = func(fn func()) { updates <- fn }
	options.AI.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{
			Text: func(ctx context.Context, job BoardAIJob) (string, error) {
				if strings.Contains(job.Node.Instruction, "Alpha") {
					job.OnEvent(agent.Event{Kind: agent.ReasoningDelta, Text: "任务一思考：分析 Alpha 构图"})
					job.OnEvent(agent.Event{Kind: agent.TextDelta, Text: "Alpha 阶段输出"})
					options.Dispatch(func() { startedA = true })
					<-ctx.Done()
					return "", ctx.Err()
				}
				job.OnEvent(agent.Event{Kind: agent.ReasoningDelta, Text: "任务二思考：推演 Beta 配色"})
				job.OnEvent(agent.Event{Kind: agent.TextDelta, Text: "Beta 阶段输出"})
				options.Dispatch(func() { startedB = true })
				select {
				case <-releaseB:
					job.OnEvent(agent.Event{Kind: agent.StepDone, Message: agent.Message{
						Text:      "Beta 完成结果",
						Reasoning: "任务二思考：推演 Beta 配色",
					}, Usage: agent.Usage{Input: 320, Output: 88}})
					return "Beta 完成结果", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			},
		}, nil
	}

	nodeA := board.AddAINode(whiteboard.AIText, whiteboard.Point{180, 200}, options)
	board.updateAINode(options, nodeA, func(n *whiteboard.AINode) {
		n.Title = "节点 Alpha"
		n.Instruction = "Alpha"
	})
	nodeB := board.AddAINode(whiteboard.AIText, whiteboard.Point{520, 200}, options)
	board.updateAINode(options, nodeB, func(n *whiteboard.AINode) {
		n.Title = "节点 Beta"
		n.Instruction = "Beta"
	})

	board.RunAI([]string{nodeA}, false, true, options)
	drainUntil(func() bool { return startedA })
	board.ai.runTraces[0].markProgress(nodeA, "35%")

	board.RunAI([]string{nodeB}, false, true, options)
	drainUntil(func() bool { return startedB })
	board.ai.runTraces[1].markProgress(nodeB, "70%")

	tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 960, 670)
	tester.Frame()

	// Bottom-right status card must show BOTH currently running tasks at once.
	for _, want := range []string{
		fmt.Sprintf(i18n.T("正在运行 %d 个任务"), 2),
		"节点 Alpha · 35%",
		"节点 Beta · 70%",
	} {
		if !tester.HasText(want) {
			t.Fatalf("bottom-right status missing %q, texts=%v", want, tester.Texts())
		}
	}

	// Clicking task #1 opens its own detail (previously impossible because task #2 overwrote runTrace).
	if err := tester.Click(fmt.Sprintf(i18n.T("查看第 %d 次运行详情"), 1)); err != nil {
		t.Fatalf("click run #1 details: %v", err)
	}
	tester.Frame()
	if !tester.HasText("任务一思考：分析 Alpha 构图") || tester.HasText("任务二思考：推演 Beta 配色") {
		t.Fatalf("drawer did not show run #1 detail: %v", tester.Texts())
	}

	// Check multi-run layout across desktop and narrow widths in light & dark themes.
	for _, layout := range []struct {
		width int
		dark  bool
		name  string
	}{{960, false, "multi-run-light"}, {960, true, "multi-run-dark"}, {619, false, "multi-run-stack"}, {380, true, "multi-run-compact"}} {
		tester.SetSize(layout.width, 620)
		tester.SetDark(layout.dark)
		tester.Advance(time.Second)
		tester.Frame()
		status, found := tester.AccessByRole(ui.RoleStatus, "")
		redo, visible := tester.Find(i18n.T("重做"))
		if !found || !visible || status.Bounds.Y+status.Bounds.H > redo.Y-4 && status.Bounds.X < redo.X+redo.W+4 {
			t.Errorf("%d: multi-run status %+v overlaps footer %+v", layout.width, status.Bounds, redo)
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tester, filepath.Join(dir, layout.name+".png"))
		}
	}

	// Switch to task #2 inside the drawer.
	tester.SetSize(960, 670)
	tester.SetDark(false)
	tester.Frame()
	if err := tester.Click(fmt.Sprintf(i18n.T("第 %d 次运行"), 2)); err != nil {
		t.Fatalf("switch to run #2 in drawer: %v", err)
	}
	tester.Frame()
	if !tester.HasText("任务二思考：推演 Beta 配色") {
		t.Fatalf("drawer did not switch to run #2: %v", tester.Texts())
	}

	// Stop ONLY task #1; task #2 must keep running.
	if err := tester.Click(fmt.Sprintf(i18n.T("停止第 %d 次运行"), 1)); err != nil {
		t.Fatalf("stop run #1: %v", err)
	}
	drainUntil(func() bool { return !board.AIRunInProgress(1) })
	if r := board.ai.runs[nodeA]; r == nil || r.status != "stopped" {
		t.Fatalf("run #1 was not stopped: %+v", r)
	}
	if !board.AIRunInProgress(2) {
		t.Fatal("stopping run #1 also stopped run #2")
	}

	// Let task #2 finish, then verify both #1 and #2 remain inspectable in history.
	close(releaseB)
	drainUntil(func() bool { return !board.AIRunInProgress(2) })
	tester.Frame()
	if board.AIRunning() {
		t.Fatal("expected all runs finished")
	}
	if err := tester.Click(fmt.Sprintf(i18n.T("第 %d 次运行"), 1)); err != nil {
		t.Fatalf("reopen run #1 from history: %v", err)
	}
	tester.Frame()
	if !tester.HasText("任务一思考：分析 Alpha 构图") {
		t.Fatalf("lost run #1 history after run #2 finished: %v", tester.Texts())
	}
}

func TestBoardAIRunHistoryLatestTwentyRetention(t *testing.T) {
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.Local)
	records := make([]BoardAIRunRecord, 0, 25)
	for i := 1; i <= 25; i++ {
		records = append(records, BoardAIRunRecord{
			RunNumber: i,
			StartedAt: now.Add(time.Duration(i) * time.Minute),
			EndedAt:   now.Add(time.Duration(i)*time.Minute + 3*time.Second),
			Steps:     []BoardAIRunStepRecord{{NodeID: fmt.Sprintf("n%d", i), Title: fmt.Sprintf("任务 %d", i), Status: "done", Output: fmt.Sprintf("output %d", i)}},
		})
	}

	board := NewBoard(nil)
	defer board.Close()
	board.LoadRunHistory(records, now)

	if len(board.ai.runTraces) != 20 || board.ai.runTraces[0].RunNumber != 6 || board.ai.runTraces[19].RunNumber != 25 {
		t.Fatalf("expected latest 20 records (6..25) kept, got len=%d first=%d", len(board.ai.runTraces), board.ai.runTraces[0].RunNumber)
	}
	if board.ai.runSeq != 25 {
		t.Fatalf("runSeq=%d, want 25", board.ai.runSeq)
	}
	// Persisted history must not pop into the bottom-right live status bar on open.
	if got := board.ai.visiblePillTraces(); len(got) != 0 {
		t.Fatalf("persisted history should stay out of live pill, got %d", len(got))
	}
	// Opening the drawer shows the retained history.
	board.ai.runDrawerOpen = true
	board.ai.runDrawerTab = runDataTab
	options := (&fakeAI{}).options(t)
	tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 960, 620)
	tester.Frame()
	if !tester.HasText("任务 25") || !tester.HasText("output 25") {
		t.Fatalf("retained history not visible in drawer: %v", tester.Texts())
	}
	// Advancing time does not drop records within the latest 20 limit.
	if board.ai.pruneExpiredRunTraces(now.AddDate(0, 2, 0)) || len(board.ai.runTraces) != 20 {
		t.Fatalf("expected latest 20 records retained regardless of age, remaining=%d", len(board.ai.runTraces))
	}
}

func TestBoardAIRunDrawerHistorySingleRowAndOverflowMenu(t *testing.T) {
	board := NewBoard(nil)
	defer board.Close()
	now := time.Now()
	records := make([]BoardAIRunRecord, 0, 8)
	for run := 1; run <= 8; run++ {
		title := "图像生成"
		if run >= 7 {
			title = "Bob 3D 建模"
		}
		records = append(records, BoardAIRunRecord{
			RunNumber: run,
			TargetIDs: []string{fmt.Sprintf("node-%d", run)},
			StartedAt: now.Add(-time.Duration(10-run) * time.Minute),
			EndedAt:   now.Add(-time.Duration(10-run)*time.Minute + 30*time.Second),
			Steps: []BoardAIRunStepRecord{{
				NodeID:   fmt.Sprintf("node-%d", run),
				Title:    title,
				Role:     whiteboard.AIText,
				Status:   "done",
				Duration: 30 * time.Second,
				Output:   fmt.Sprintf("run-%d-output", run),
			}},
		})
	}
	board.LoadRunHistory(records, now)
	board.ai.runDrawerOpen = true
	board.ai.runDrawerTab = runDataTab
	options := (&fakeAI{}).options(t)

	tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 960, 670)
	tester.Frame()
	tester.Frame()

	// Check all inline visible chips stay strictly on a single first row (same Y).
	var inlineRuns []int
	var rowY float32
	for run := 8; run >= 1; run-- {
		rect, ok := tester.Find(fmt.Sprintf(i18n.T("第 %d 次运行"), run))
		if !ok {
			continue
		}
		// Skip the drawer header title; chips have height 24 while header text is shorter.
		if rect.H < 20 || rect.H > 26 {
			continue
		}
		if len(inlineRuns) == 0 {
			rowY = rect.Y
		} else if d := rect.Y - rowY; d > 1 || d < -1 {
			t.Fatalf("run chip #%d wrapped to a second row: y=%g vs firstRowY=%g", run, rect.Y, rowY)
		}
		inlineRuns = append(inlineRuns, run)
	}
	if len(inlineRuns) == 0 || len(inlineRuns) >= len(records) {
		t.Fatalf("expected partial first-row chips with overflow, got inline=%v of %d", inlineRuns, len(records))
	}
	moreRect, ok := tester.Find(i18n.T("更多运行历史"))
	if !ok {
		t.Fatalf("missing overflow history dropdown button, texts=%v", tester.Texts())
	}
	if d := moreRect.Y - rowY; d > 1 || d < -1 {
		t.Fatalf("overflow dropdown button not aligned on first row: y=%g vs %g", moreRect.Y, rowY)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "run-drawer-single-row.png"))
	}

	// Open the overflow dropdown menu and select the oldest run (#1).
	if err := tester.Click(i18n.T("更多运行历史")); err != nil {
		t.Fatalf("open overflow history menu: %v", err)
	}
	tester.Frame()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "run-drawer-overflow-open.png"))
	}
	wantOld := "#1 · 图像生成"
	if !tester.HasText(wantOld) {
		t.Fatalf("overflow menu missing oldest run %q, texts=%v", wantOld, tester.Texts())
	}
	if err := tester.Click(wantOld); err != nil {
		t.Fatalf("select oldest run from dropdown: %v", err)
	}
	tester.Frame()
	if !tester.HasText("run-1-output") || board.ai.runSelectedSeq != 1 {
		t.Fatalf("selecting run #1 from dropdown did not switch drawer: selected=%d texts=%v", board.ai.runSelectedSeq, tester.Texts())
	}

	// Verify narrow drawer width still keeps first row single-line and dropdown accessible.
	tester.SetSize(420, 620)
	tester.SetDark(true)
	tester.Frame()
	narrowMore, ok := tester.Find(i18n.T("更多运行历史"))
	if !ok || narrowMore.X+narrowMore.W > 420-12 {
		t.Fatalf("narrow drawer overflow button missing or clipped: ok=%v rect=%+v", ok, narrowMore)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "run-drawer-narrow-dark.png"))
	}
}
