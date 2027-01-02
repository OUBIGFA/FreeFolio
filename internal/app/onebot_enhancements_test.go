package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

func TestOneBotSpaceInstructionsAndCustomSlashCommands(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("已按空间规范完成周报整理"),
	}}
	a, tt := qaApp(t, model)
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	// Space-level persistent instructions.
	freefolioDir := filepath.Join(root(a), ".freefolio")
	if err := os.MkdirAll(filepath.Join(freefolioDir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(freefolioDir, "instructions.md"), []byte("始终使用简洁条目输出，并在文末标出风险项。"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Global custom command + space-level override + blocked built-in override.
	globalCmdDir := filepath.Join(a.cfg.ConfigDir, "onebot", "commands")
	if err := os.MkdirAll(globalCmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(globalCmdDir, "weekly.md"), []byte("---\ndescription: 全局周报模板\n---\n全局版本：$ARGUMENTS\n"), 0o644)
	_ = os.WriteFile(filepath.Join(freefolioDir, "commands", "weekly.md"), []byte("---\ndescription: 空间周报模板\n---\n请根据以下内容整理本周周报：\n$ARGUMENTS\n"), 0o644)
	_ = os.WriteFile(filepath.Join(freefolioDir, "commands", "plan.md"), []byte("不应覆盖内置 plan"), 0o644)

	// Slash popover lists space custom command (overriding global) without replacing /plan.
	if err := tt.Click(i18n.T("快捷指令")); err != nil {
		t.Fatalf("open slash popover: %v", err)
	}
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "/weekly") || !strings.Contains(joined, "空间周报模板") {
		t.Fatalf("expected /weekly custom command in slash popover:\n%s", joined)
	}
	if strings.Contains(joined, "全局周报模板") {
		t.Fatalf("space command should override global command:\n%s", joined)
	}
	if strings.Contains(joined, "不应覆盖内置 plan") {
		t.Fatalf("built-in /plan must not be overridden:\n%s", joined)
	}

	// Clicking /weekly inserts "/weekly " into the composer.
	if err := tt.Click("/weekly 空间周报模板"); err != nil {
		t.Fatalf("click /weekly: %v", err)
	}
	tt.Frame()
	if a.qa.input != "/weekly " {
		t.Fatalf("input = %q, want %q", a.qa.input, "/weekly ")
	}

	// Sending expands $ARGUMENTS and appends space instructions to System.
	a.qa.input = "/weekly 完成协议缓存与重试优化"
	a.qa.askQA()
	tt.Frame()
	if len(model.reqs) != 1 {
		t.Fatalf("expected 1 request, got %d", len(model.reqs))
	}
	if !strings.Contains(model.reqs[0].System, "始终使用简洁条目输出") {
		t.Fatalf("space instructions missing from system prompt:\n%s", model.reqs[0].System)
	}
	lastMsg := model.reqs[0].Messages[len(model.reqs[0].Messages)-1].Text
	if !strings.Contains(lastMsg, "请根据以下内容整理本周周报：\n完成协议缓存与重试优化") {
		t.Fatalf("custom command not expanded in user message: %q", lastMsg)
	}
}

func TestOneBotQuestionCardAndTodoPanelUI(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)

	// Render pending question card and submit selected + custom answer.
	replyCh := make(chan agent.QuestionAnswer, 1)
	s.pendingQuestion = &oneBotPendingQuestion{
		id:    "q1",
		runID: 1,
		questions: []agent.QuestionPrompt{{
			Header:   "输出格式",
			Question: "希望按哪种结构整理这篇笔记？",
			Multiple: false,
			Options: []agent.QuestionOption{
				{Label: "大纲要点", Description: "按层级列出结论与待办"},
				{Label: "完整短文", Description: "整理成连贯段落"},
			},
		}},
		selected: make([][]string, 1),
		custom:   make([]string, 1),
		replyCh:  replyCh,
	}
	tt.Frame()

	if !tt.HasText(i18n.T("需要确认后再继续")) || !tt.HasText("大纲要点") {
		t.Fatalf("question card not rendered: %q", tt.Texts())
	}
	if err := tt.Click("大纲要点"); err != nil {
		t.Fatalf("select option: %v", err)
	}
	s.pendingQuestion.custom[0] = "保留原链接"
	tt.Frame()
	if err := tt.Click(i18n.T("提交回答")); err != nil {
		t.Fatalf("submit question: %v", err)
	}
	tt.Frame()

	select {
	case ans := <-replyCh:
		if ans.Cancelled || len(ans.Answers) != 1 || len(ans.Answers[0]) != 2 || ans.Answers[0][0] != "大纲要点" || ans.Answers[0][1] != "保留原链接" {
			t.Fatalf("unexpected question answer: %+v", ans)
		}
	default:
		t.Fatal("expected question reply on channel")
	}
	if s.pendingQuestion != nil {
		t.Fatal("pendingQuestion should clear after submit")
	}

	// Todo checklist panel: collapsed progress -> expand -> clear when idle.
	s.todos = []agent.TodoItem{
		{Content: "读取空间目录", Status: "completed"},
		{Content: "整理重复标签", Status: "in_progress"},
		{Content: "生成修改方案", Status: "pending"},
	}
	tt.Frame()
	if !tt.HasText("任务进度 (1/3)") || !tt.HasText("整理重复标签") {
		t.Fatalf("collapsed todo panel missing progress or active step: %q", tt.Texts())
	}
	if err := tt.Click(i18n.T("任务进度")); err != nil {
		t.Fatalf("expand todo panel: %v", err)
	}
	tt.Frame()
	if !a.qa.todoOpen || !tt.HasText("读取空间目录") || !tt.HasText("生成修改方案") {
		t.Fatalf("expanded todo items missing: open=%v texts=%q", a.qa.todoOpen, tt.Texts())
	}
	if err := tt.Click(i18n.T("清除")); err != nil {
		t.Fatalf("clear todo panel: %v", err)
	}
	tt.Frame()
	if len(s.todos) != 0 {
		t.Fatalf("expected todos cleared, got %+v", s.todos)
	}
	if !a.qa.todoOpen {
		t.Fatalf("clicking sibling clear button should not toggle todoOpen")
	}
}

func TestOneBotHistoryFullTextSearchAndTool(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	dir := a.qa.oneBotConversationDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	conv := oneBotConversation{
		Version: oneBotConversationVersion,
		ID:      "conv_hist_fulltext_1",
		SpaceID: sp,
		Title:   "季度复盘",
		Preview: "好的，已经整理完毕",
		Created: now.Add(-2 * time.Hour),
		Updated: now.Add(-time.Hour),
		Turns: []oneBotSavedTurn{
			{Question: "总结 Q4 关键里程碑", Answer: "核心决定：把白板导出格式默认改为高精度矢量方案 ALPHA_MARKER。"},
			{Question: "谢谢", Answer: "好的，已经整理完毕"},
		},
	}
	raw, err := json.Marshal(conv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, conv.ID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	a.qa.historyLoaded = false
	a.qa.loadOneBotConversations()

	// UI full-text filtering matches keyword that only exists in an earlier turn.
	_, filtered := a.qa.oneBotHistoryItems(sp, "ALPHA_MARKER")
	if len(filtered) != 1 || filtered[0].ID != conv.ID {
		t.Fatalf("expected full-text history hit, got %+v", filtered)
	}
	snip := extractHistoryMatchSnippet(filtered[0].SearchText, "ALPHA_MARKER")
	if !strings.Contains(snip, "ALPHA_MARKER") {
		t.Fatalf("expected snippet containing ALPHA_MARKER, got %q", snip)
	}

	// Agent search_history tool returns the same conversation and excludes active ID.
	tool := a.qa.historySearchTool(sp, "other_active_conv")
	out, err := tool.Run(context.Background(), json.RawMessage(`{"query":"ALPHA_MARKER"}`))
	if err != nil {
		t.Fatalf("historySearchTool: %v", err)
	}
	if !strings.Contains(out, "季度复盘") || !strings.Contains(out, "ALPHA_MARKER") {
		t.Fatalf("unexpected historySearchTool output:\n%s", out)
	}
	excludedTool := a.qa.historySearchTool(sp, conv.ID)
	out, err = excludedTool.Run(context.Background(), json.RawMessage(`{"query":"ALPHA_MARKER"}`))
	if err != nil || !strings.Contains(out, "No past conversations matched") {
		t.Fatalf("active conversation should be excluded, got %q err=%v", out, err)
	}
}

func TestOneBotPromptSuggestionsOptInAndTabAccept(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("已为你整理完三段摘要"),
		reply("把摘要转成行动清单"),
	}}
	a, tt := qaApp(t, model)
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	// Default off: only 1 request is sent (no background suggestion call).
	if a.prefs.AI.PromptSuggestions {
		t.Fatal("PromptSuggestions must default to false")
	}
	a.qa.input = "帮我总结一下这篇笔记"
	a.qa.askQA()
	tt.Frame()
	if len(model.reqs) != 1 {
		t.Fatalf("default off should only send 1 request, got %d", len(model.reqs))
	}

	// Enable opt-in suggestions and run next turn: suggestion is generated and accepted via Tab.
	a.prefs.AI.PromptSuggestions = true
	model.steps = []func(agent.Request) agent.Message{
		reply("第二轮回答完成"),
		reply("继续细化风险评估"),
	}
	model.reqs = nil
	a.qa.input = "补充下一步计划"
	a.qa.askQA()
	tt.Frame()
	if len(model.reqs) != 2 {
		t.Fatalf("enabled suggestions should trigger 2nd lightweight request, got %d", len(model.reqs))
	}
	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	if s.suggestion != "继续细化风险评估" {
		t.Fatalf("suggestion = %q, want %q", s.suggestion, "继续细化风险评估")
	}
	if err := tt.Focus(i18n.T("问题")); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.qa.input != "继续细化风险评估" || s.suggestion != "" {
		t.Fatalf("Tab did not fill suggestion: input=%q remaining=%q", a.qa.input, s.suggestion)
	}

	// Turning suggestions off also withdraws pending work in other spaces.
	other := a.qa.qaSession(a.state.Add("Space B", t.TempDir()).ID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	other.suggestCancel = cancel
	s.suggestion = "整理为表格"
	a.openSettings(tabAI)
	settle(tt)
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "下一步输入建议")
	if !ok || !sw.Checked {
		t.Fatal("missing enabled suggestion switch")
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	if a.prefs.AI.PromptSuggestions || ctx.Err() == nil || s.suggestion != "" {
		t.Fatal("disabled suggestions must clear existing hints and cancel pending ones")
	}
}

func TestOneBotMultiSpaceMidRunIsolation(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.SetSize(1280, 820)
	spA := a.state.ActiveSpace().ID
	rootB := t.TempDir()
	spB := a.state.Add("Space B", rootB)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sA := a.qa.qaSession(spA)
	sA.turns = []*qaTurn{{question: "running in A", running: true}}
	sA.cancel = func() {}
	a.prefs.AI.RunningSendMode = prefs.OneBotSendAsk
	a.qa.input = "follow up for A"
	a.qa.askQA()
	tt.Frame()
	if !a.qa.pendingMidRunOpen || a.qa.pendingMidRun == nil || a.qa.pendingMidRun.spaceID != spA {
		t.Fatalf("expected pendingMidRun scoped to space A, got %+v", a.qa.pendingMidRun)
	}

	// Switch to Space B: Space A's mid-run prompt must NOT appear or be cleared by stopQA in Space B.
	a.switchSpace(spB.ID)
	tt.Frame()
	if tt.HasText(i18n.T("当前任务正在执行，如何发送这条内容")) {
		t.Fatal("Space A mid-run choice leaked into Space B")
	}
	a.qa.stopQA()
	tt.Frame()
	if a.qa.pendingMidRun == nil || a.qa.pendingMidRun.spaceID != spA {
		t.Fatal("stopQA in Space B must not clear Space A's pendingMidRun")
	}
}

func TestOneBotEnhancementsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render enhancement snapshots")
	render := func(name string, dark bool) {
		a, tt := qaApp(t, &scripted{})
		tt.SetDark(dark)
		tt.SetSize(1280, 820)
		a.qa.toggleQA()
		tt.Frame()
		tt.Advance(slide)

		sp := a.state.ActiveSpace().ID
		s := a.qa.qaSession(sp)
		s.turns = []*qaTurn{{
			question: "帮我整理这个空间里的项目计划，并梳理关键风险",
			answer:   "我已经扫描了空间的 6 篇计划文档，在调整目录前先确认两个细节。",
			duration: 2400 * time.Millisecond,
		}}
		s.todos = []agent.TodoItem{
			{Content: "扫描空间计划文档", Status: "completed"},
			{Content: "确认整理结构与输出方式", Status: "in_progress"},
			{Content: "生成待审阅修改方案", Status: "pending"},
		}
		a.qa.todoOpen = true
		s.pendingQuestion = &oneBotPendingQuestion{
			id:    "snap-q",
			runID: 1,
			questions: []agent.QuestionPrompt{{
				Header:   "整理方式",
				Question: "希望如何输出整理后的项目计划？",
				Options: []agent.QuestionOption{
					{Label: "合并为总览文档", Description: "新建项目总览并保留原笔记链接"},
					{Label: "原地补全各篇笔记", Description: "逐篇补充风险项与时间节点"},
				},
			}},
			selected: [][]string{{"合并为总览文档"}},
			custom:   []string{""},
			replyCh:  make(chan agent.QuestionAnswer, 1),
		}
		s.suggestion = "补充里程碑验收清单"
		tt.Frame()
		savePNG(t, filepath.Join(dir, name+".png"), tt)
	}
	render("onebot-enhancements-light", false)
	render("onebot-enhancements-dark", true)
}
