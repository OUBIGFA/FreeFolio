package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestOneBotPlanModeSlashCommandsAndMentions(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("规划完成：先梳理结构，再修改正文。"),
	}}
	a, tt := qaApp(t, model)
	os.WriteFile(filepath.Join(root(a), "大纲.md"), []byte("# 大纲\n\n第一幕\n"), 0o644)
	a.refreshTree()
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	// Open slash command popover and toggle plan-only mode.
	if err := tt.Click(i18n.T("快捷指令")); err != nil {
		t.Fatalf("open slash popover: %v", err)
	}
	tt.Frame()
	if !a.qa.slashOpen || !tt.HasText("/plan") {
		t.Fatalf("slash commands popover missing: open=%v texts=%q", a.qa.slashOpen, tt.Texts())
	}
	if err := tt.Click("/plan " + i18n.T("切换规划模式（只读）")); err != nil {
		t.Fatalf("select /plan: %v", err)
	}
	tt.Frame()
	if a.qa.agentMode != "plan" || !tt.HasText(i18n.T("规划模式")) {
		t.Fatalf("plan mode not active: mode=%q texts=%q", a.qa.agentMode, tt.Texts())
	}

	// Open @ mention popover and attach a document.
	if err := tt.Click(i18n.T("引用文档或节点")); err != nil {
		t.Fatalf("open mention popover: %v", err)
	}
	tt.Frame()
	if !a.qa.mentionOpen || !tt.HasText("大纲") {
		t.Fatalf("mention popover missing document: open=%v texts=%q", a.qa.mentionOpen, tt.Texts())
	}
	if err := tt.Click(i18n.T("引用：") + "大纲"); err != nil {
		t.Fatalf("pick document mention: %v", err)
	}
	tt.Frame()
	if a.qa.mentionOpen || len(a.qa.attachments) == 0 {
		t.Fatalf("document mention did not attach: open=%v atts=%+v", a.qa.mentionOpen, a.qa.attachments)
	}

	// Ask in plan mode: edit tools must not be exposed and system prompt carries plan constraint.
	a.qa.input = "制定修改计划"
	a.qa.askQA()
	tt.Frame()
	if len(model.reqs) != 1 {
		t.Fatalf("expected 1 request, got %d", len(model.reqs))
	}
	if !strings.Contains(model.reqs[0].System, "Plan-only mode is active") {
		t.Fatalf("plan mode constraint missing from system prompt")
	}
	for _, tool := range model.reqs[0].Tools {
		if tool.Name == "edit" || tool.Name == "write" || tool.Name == "patch" {
			t.Fatalf("plan-only mode exposed mutating tool %q", tool.Name)
		}
	}
}

func TestOneBotQueuedFollowUpLongPromptCollapseAndHistoryPin(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("队列消息已执行。"),
	}}
	a, tt := qaApp(t, model)
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)

	// Simulate an active running turn and queue a follow-up message while running.
	longPrompt := strings.Join([]string{
		"第一行背景说明",
		"第二行目标拆解",
		"第三行约束条件",
		"第四行验收标准",
		"第五行补充细节",
	}, "\n")
	s.turns = []*qaTurn{{
		question:  longPrompt,
		startedAt: time.Now().Add(-3 * time.Second),
		running:   true,
	}}
	s.cancel = func() {}
	tt.Frame()

	// Long user prompt collapses with an expand toggle.
	if !tt.HasText("展开完整内容 (5 行)") {
		t.Fatalf("expected long prompt collapse toggle, texts=%q", tt.Texts())
	}
	if err := tt.Click("展开完整内容 (5 行)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.turns[0].questionOpen || !tt.HasText(i18n.T("收起")) {
		t.Fatalf("long prompt did not expand")
	}

	// Sending a message while running prompts the user by default (ask mode),
	// allowing them to choose between inserting into the active chat or queueing.
	a.qa.input = "顺便检查结论是否一致"
	a.qa.askQA()
	tt.Frame()
	if !a.qa.pendingMidRunOpen || !tt.HasText(i18n.T("插入当前对话")) || !tt.HasText(i18n.T("加入队列")) {
		t.Fatalf("mid-run choice prompt missing in default ask mode: open=%v texts=%q", a.qa.pendingMidRunOpen, tt.Texts())
	}
	if err := tt.Click(i18n.T("加入队列")); err != nil {
		t.Fatalf("choose queue in mid-run prompt: %v", err)
	}
	tt.Frame()
	if len(s.queued) != 1 || s.queued[0].text != "顺便检查结论是否一致" {
		t.Fatalf("follow-up was not queued after choosing queue: %+v", s.queued)
	}
	if !tt.HasText("待发送队列 (1)") {
		t.Fatalf("queued messages drawer missing: %q", tt.Texts())
	}
	// Switching default preference to queue skips the prompt.
	a.prefs.AI.RunningSendMode = "queue"
	a.qa.agentMode = "plan"
	a.qa.input = "请再核对标题"
	a.qa.askQA()
	a.qa.agentMode = ""
	a.prefs.AI.RunningSendMode = ""
	tt.Frame()
	if err := tt.Click(i18n.T("移除")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(s.queued) != 1 || s.queued[0].text != "请再核对标题" {
		t.Fatalf("removing the first item changed the next message: %+v", s.queued)
	}

	// Clicking "Send now" stops the active turn and dispatches the queued message immediately.
	if err := tt.Click(i18n.T("立即发送")); err != nil {
		t.Fatalf("send queued now: %v", err)
	}
	tt.Frame()
	if len(s.queued) != 0 || len(s.turns) != 2 || s.turns[1].answer != "队列消息已执行。" {
		t.Fatalf("send now failed: queued=%d turns=%d", len(s.queued), len(s.turns))
	}
	if !strings.Contains(model.reqs[0].System, "Plan-only mode is active") {
		t.Fatal("queued message lost its read-only mode")
	}

	// Pinning a conversation persists and sorts it above newer unpinned conversations.
	a.qa.saveOneBotConversation(sp, s)
	firstID := s.id
	a.qa.clearQA()
	a.qa.input = "第二段对话"
	model.steps = append(model.steps, reply("第二段回复"))
	a.qa.askQA()
	qaSettle(t, tt, a.qa.qaSession(sp).turns[0])
	a.qa.togglePinOneBotConversation(sp, firstID)
	a.qa.loadOneBotConversations()
	if len(a.qa.history) < 2 || a.qa.history[0].ID != firstID || !a.qa.history[0].Pinned {
		t.Fatalf("pinned conversation did not sort first: %+v", a.qa.history)
	}
}

func TestOneBotSendDuringRevealAndAfterStop(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{reply("first"), reply("second")}}
	a, _ := qaApp(t, model)
	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	a.qa.ask(sp, "question", nil)
	if !s.turns[0].revealing || s.turns[0].running {
		t.Fatal("expected an answer that is still being displayed")
	}
	a.qa.input = "follow up"
	a.qa.askQA()
	if len(s.queued) != 0 || len(s.turns) != 2 || s.turns[1].answer != "second" {
		t.Error("follow-up is waiting on an already completed request")
	}
	model.steps = append(model.steps, func(agent.Request) agent.Message {
		a.qa.stopQA()
		// The next request starts before the old provider returns.
		s.history = append(s.history, agent.Message{Role: agent.User, Text: "next"})
		s.cancel = func() {}
		return agent.Message{Role: agent.Assistant, Text: "late"}
	})
	a.qa.ask(sp, "stop me", nil)
	n := len(s.history)
	if s.cancel == nil || n < 2 || s.history[n-1].Text != "next" || s.history[n-2].Role != agent.Assistant {
		t.Fatalf("late response changed the new request: %+v", s.history)
	}
}

func TestOneBotBoardStepLocateNodeButton(t *testing.T) {
	a, tt := qaApp(t, nil)
	tt.SetSize(1280, 820)
	a.newWhiteboard("")
	tt.Frame()
	b := a.doc.board
	o := a.boardOptionsWith(nil, a.doc)
	nodeID := b.AddAINode(whiteboard.AIText, whiteboard.Point{1200, 900}, o)
	b.Selected = map[string]bool{}

	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	s.turns = []*qaTurn{{
		question: "添加一个文本节点",
		expanded: true,
		steps: []*qaStep{{
			call:   agent.ToolCall{ID: "c1", Name: "board_add_ai_node", Args: `{"role":"text","title":"分镜脚本"}`},
			done:   true,
			result: "created " + nodeID,
		}},
		answer: "已创建文本节点。",
	}}
	tt.Frame()

	if !tt.HasText(i18n.T("创建 AI 节点")) || !tt.HasText(i18n.T("定位")) {
		t.Fatalf("missing board step label or locate button: %q", tt.Texts())
	}
	if err := tt.Click(i18n.T("定位节点")); err != nil {
		t.Fatalf("click locate node: %v", err)
	}
	tt.Frame()
	if !b.Selected[nodeID] {
		t.Fatalf("locate button did not reveal and select node %s", nodeID)
	}
}

func TestOneBotMidRunSteerPromptAndSettingsPreference(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("完成。"),
	}}
	a, tt := qaApp(t, model)
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	s.turns = []*qaTurn{{question: "分析这份报告", startedAt: time.Now(), running: true}}
	s.cancel = func() {}
	tt.Frame()

	// Default mode ("ask"): prompts user to pick insert (steer) or queue.
	if got := a.prefs.AI.EffectiveRunningSendMode(); got != "ask" {
		t.Fatalf("default RunningSendMode = %q, want ask", got)
	}
	a.qa.input = "顺便补充风险点"
	a.qa.askQA()
	tt.Frame()
	if !a.qa.pendingMidRunOpen || !tt.HasText(i18n.T("插入当前对话")) {
		t.Fatalf("expected mid-run insert/queue prompt, texts=%q", tt.Texts())
	}
	if err := tt.Click(i18n.T("插入当前对话")); err != nil {
		t.Fatalf("click insert into chat: %v", err)
	}
	tt.Frame()
	if a.qa.pendingMidRunOpen {
		t.Fatal("mid-run prompt stayed open after choosing insert")
	}
	steered := s.snapshotSteering()
	if len(steered) != 1 || steered[0].text != "顺便补充风险点" {
		t.Fatalf("steering message not recorded: %+v", steered)
	}
	if !tt.HasText(i18n.T("即将插入")) {
		t.Fatalf("pending steer badge missing: %q", tt.Texts())
	}

	// Default preference set to "steer": injects directly without prompting.
	a.prefs.AI.RunningSendMode = "steer"
	a.qa.input = "输出控制在 3 条以内"
	a.qa.askQA()
	tt.Frame()
	if a.qa.pendingMidRunOpen {
		t.Fatal("steer default mode should not show choice prompt")
	}
	if steered := s.snapshotSteering(); len(steered) != 2 || steered[1].text != "输出控制在 3 条以内" {
		t.Fatalf("direct steer failed: %+v", steered)
	}

	// Verify setting is visible and persists in OneBot settings.
	a.openSettings(tabAI)
	tt.Frame()
	if !tt.HasText(i18n.T("执行中发送行为")) {
		t.Fatalf("OneBot settings missing RunningSendMode control: %q", tt.Texts())
	}
	a.savePrefs()
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.AI.RunningSendMode != "steer" {
		t.Fatalf("persisted RunningSendMode = %q err=%v", loaded.AI.RunningSendMode, err)
	}
}

func TestOpenTVEnhancementsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect OpenTV node and OneBot enhancements")
	for _, dark := range []bool{false, true} {
		suffix := ""
		if dark {
			suffix = "-dark"
		}
		t.Run("board-multi-stale"+suffix, func(t *testing.T) {
			a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
				reply("Result A"),
				reply("Result B"),
			}})
			tt.SetSize(1280, 820)
			tt.Frame()
			a.newWhiteboard("")
			tt.Frame()
			b := a.doc.board
			o := a.boardOptionsWith(nil, a.doc)
			n1 := b.AddAINode(whiteboard.AIText, whiteboard.Point{220, 360}, o)
			n2 := b.AddAINode(whiteboard.AIText, whiteboard.Point{660, 360}, o)
			_ = b.Connect(o, n1, n2, "prompt")
			b.RunAI(nil, false, false, o)
			b.Edit(o, func() {
				e := b.Scene.ElementByID(n1)
				n := whiteboard.AINodeOf(e)
				n.Instruction = "updated prompt"
				_ = whiteboard.SetAINode(e, n)
				b.Scene.MarkAIDownstreamStale([]string{n1}, false, "上游节点已修改")
			})
			b.Selected = map[string]bool{n1: true, n2: true}
			tt.SetDark(dark)
			a.boardChanged(a.doc)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "opentv-board-multi-stale"+suffix+".png"), tt)
		})
		t.Run("onebot-slash-queue"+suffix, func(t *testing.T) {
			a, tt := qaApp(t, nil)
			tt.SetSize(1280, 820)
			tt.SetDark(dark)
			a.qa.toggleQA()
			tt.Frame()
			tt.Advance(slide)
			sp := a.state.ActiveSpace().ID
			s := a.qa.qaSession(sp)
			a.qa.agentMode = "plan"
			a.qa.slashOpen = true
			a.qa.queueOpen = true
			s.turns = []*qaTurn{{
				question:  "第一行需求\n第二行范围\n第三行限制\n第四行验收\n第五行输出格式",
				startedAt: time.Now().Add(-5 * time.Second),
				duration:  4200 * time.Millisecond,
				model:     "test-model",
				answer:    "已按规划模式分析文档结构，未修改任何文件。",
			}}
			s.queued = []oneBotQueuedMessage{{id: "q1", text: "补充一个白板流程图方案"}}
			tt.Frame()
			savePNG(t, filepath.Join(dir, "opentv-onebot-slash-queue"+suffix+".png"), tt)
		})
	}
}
