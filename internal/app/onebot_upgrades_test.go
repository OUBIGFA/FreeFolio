package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

func TestOneBotContextBreakdownAndPopover(t *testing.T) {
	bd := estimateContextBreakdown([]agent.Message{
		{Role: agent.User, Text: strings.Repeat("请总结笔记要点 ", 20), Parts: []agent.ContentPart{{Type: "text", Text: strings.Repeat("附件内容 ", 15)}}},
		{Role: agent.Assistant, Reasoning: strings.Repeat("思考推理 ", 10), Calls: []agent.ToolCall{{ID: "c1", Name: agent.ToolSearch, Args: `{"query":"总结"}`}}},
		{Role: agent.ToolRole, CallID: "c1", Text: strings.Repeat("检索命中结果 ", 30)},
		{Role: agent.Assistant, Text: strings.Repeat("已经完成总结。", 20)},
	})
	if bd.conversation <= 0 || bd.tools <= 0 || bd.attachments <= 0 {
		t.Fatalf("expected non-zero breakdown categories, got %+v", bd)
	}
	if bd.total != bd.conversation+bd.tools+bd.attachments {
		t.Fatalf("expected total=%d to match sum, got %+v", bd.conversation+bd.tools+bd.attachments, bd)
	}

	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
		reply("整理完成。"),
	}})
	a.prefs.AI.Current().Models[0].Capabilities.Context = 10000
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	a.qa.input = "总结一下"
	a.qa.askQA()
	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	qaSettle(t, tt, s.turns[0])
	s.contextTokens = 2400
	s.cachedTokens = 1200
	s.totalInput = 3600
	s.totalOutput = 480
	tt.Frame()

	if err := tt.Click(i18n.T("当前上下文")); err != nil {
		t.Fatalf("open context meter popover: %v", err)
	}
	tt.Frame()
	if !a.qa.meterOpen {
		t.Fatal("expected context meter popover to open")
	}
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		i18n.T("上下文占用"),
		i18n.T("对话正文"),
		i18n.T("工具结果"),
		i18n.T("附件内容"),
		i18n.T("缓存命中"),
		i18n.T("累计输入 / 输出"),
		i18n.T("压缩上下文"),
		i18n.T("清除上下文"),
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected popover label %q in texts:\n%s", want, joined)
		}
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.qa.meterOpen {
		t.Fatal("expected Escape to dismiss context meter popover")
	}
}

type reasoningStreamProvider struct{}

func (reasoningStreamProvider) Complete(_ context.Context, _ agent.Request, onDelta func(agent.Delta)) (agent.Response, error) {
	if onDelta != nil {
		onDelta(agent.Delta{Reasoning: "先梳理笔记结构，再核对结论。"})
		onDelta(agent.Delta{Text: "最终回答：已完成结构梳理。"})
	}
	return agent.Response{
		FinishReason: "stop",
		Message: agent.Message{
			Role:      agent.Assistant,
			Reasoning: "先梳理笔记结构，再核对结论。",
			Text:      "最终回答：已完成结构梳理。",
		},
	}, nil
}

func TestOneBotReasoningTrailToggleAndPersistence(t *testing.T) {
	a, tt := qaApp(t, nil)
	a.qa.provider = func(agent.Settings) agent.Provider { return reasoningStreamProvider{} }
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	a.qa.input = "请梳理结构"
	a.qa.askQA()
	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	qaSettle(t, tt, s.turns[0])

	turn := s.turns[0]
	if !strings.Contains(turn.reasoning, "先梳理笔记结构") {
		t.Fatalf("expected turn reasoning captured, got %q", turn.reasoning)
	}
	turn.thinkDuration = 1200 * time.Millisecond
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "已思考 1.2 秒") {
		t.Fatalf("expected duration label in reasoning header, got texts:\n%s", joined)
	}
	if turn.reasoningExpanded() {
		t.Fatal("expected completed reasoning trail to collapse by default")
	}

	if err := tt.Click(i18n.T("思考过程")); err != nil {
		t.Fatalf("toggle reasoning trail: %v", err)
	}
	tt.Frame()
	if !turn.reasoningExpanded() {
		t.Fatal("expected clicking reasoning header to expand body")
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "先梳理笔记结构") {
		t.Fatal("expected expanded reasoning text to render")
	}

	a.qa.saveOneBotConversation(sp, s)
	if s.id == "" {
		t.Fatal("expected session id assigned on save")
	}
	convID := s.id

	// Reset session and reload from disk to verify reasoning + duration persistence.
	s.turns = nil
	a.qa.openOneBotConversation(sp, convID)
	tt.Frame()
	reloaded := a.qa.qaSession(sp)
	if len(reloaded.turns) != 1 {
		t.Fatalf("expected 1 reloaded turn, got %d", len(reloaded.turns))
	}
	if !strings.Contains(reloaded.turns[0].reasoning, "先梳理笔记结构") {
		t.Fatalf("expected persisted reasoning, got %q", reloaded.turns[0].reasoning)
	}
	if reloaded.turns[0].thinkDuration != 1200*time.Millisecond {
		t.Fatalf("expected persisted thinkDuration 1.2s, got %v", reloaded.turns[0].thinkDuration)
	}
}

func TestOneBotToolStepTimingAndDetailToggle(t *testing.T) {
	a, tt := qaApp(t, nil)
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	st := &qaStep{
		call: agent.ToolCall{
			ID:   "call-web",
			Name: agent.ToolWebFetch,
			Args: `{"url":"https://example.com/guide"}`,
		},
		done:     true,
		failed:   true,
		result:   "HTTP 502 upstream gateway error",
		duration: 420 * time.Millisecond,
	}
	s.turns = []*qaTurn{{
		question: "读取参考网页",
		steps:    []*qaStep{st},
		answer:   "网页读取失败。",
	}}
	tt.Frame()

	if err := tt.Click(i18n.T("查找过程")); err != nil {
		t.Fatalf("expand tool steps disclosure: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "0.4s") {
		t.Fatalf("expected 0.4s step duration in texts:\n%s", joined)
	}

	stepBtnLabel := i18n.T("读取网页") + " https://example.com/guide"
	if err := tt.Click(stepBtnLabel); err != nil {
		t.Fatalf("click tool step detail toggle %q: %v", stepBtnLabel, err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !st.open {
		t.Fatal("expected clicking tool step to expand detail drawer")
	}
	after := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(after, "HTTP 502 upstream gateway error") {
		t.Fatalf("expected step result error inside detail drawer, got:\n%s", after)
	}
	if !strings.Contains(after, `https://example.com/guide`) {
		t.Fatalf("expected step args inside detail drawer, got:\n%s", after)
	}
}

func TestOneBotModelPickerSearchGroupingAndEffort(t *testing.T) {
	a, tt := qaApp(t, nil)
	a.prefs.AI.Connections = []prefs.AIConnection{
		{
			ID:       "conn-a",
			Name:     "OpenAI 官方",
			Protocol: agent.Responses,
			Model:    "gpt-5",
			Models: []agent.ModelInfo{
				{
					ID:      "gpt-5",
					Enabled: true,
					Capabilities: agent.Capabilities{
						Context:   128000,
						Reasoning: agent.Supported,
						Input:     []string{"text", "image"},
						Efforts:   []string{"low", "medium", "high"},
					},
				},
				{ID: "gpt-4.1", Enabled: true},
				{ID: "gpt-4o-mini", Enabled: true},
			},
		},
		{
			ID:       "conn-b",
			Name:     "Anthropic 直连",
			Protocol: agent.Anthropic,
			Model:    "claude-sonnet-4",
			Models: []agent.ModelInfo{
				{ID: "claude-sonnet-4", Enabled: true, Capabilities: agent.Capabilities{Context: 200000}},
				{ID: "claude-haiku-3.5", Enabled: true},
				{ID: "claude-opus-4", Enabled: true},
			},
		},
	}
	a.prefs.AI.Active = "conn-a"

	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	if err := tt.Click(i18n.T("选择模型")); err != nil {
		t.Fatalf("open model picker: %v", err)
	}
	tt.Frame()
	if !a.qa.modelPickerOpen {
		t.Fatal("expected model picker popover to open")
	}

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"OpenAI 官方", "Anthropic 直连", "128.0K · 推理 · 视觉", i18n.T("推理强度"), i18n.T("管理供应商")} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in model picker texts:\n%s", want, joined)
		}
	}

	if err := tt.Click(i18n.T("搜索模型")); err != nil {
		t.Fatalf("focus model search input: %v", err)
	}
	tt.Type("sonnet")
	tt.Frame()
	filtered := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(filtered, "claude-sonnet-4") || strings.Contains(filtered, "gpt-4.1") {
		t.Fatalf("expected filtered model list to keep claude-sonnet-4 and hide gpt-4.1:\n%s", filtered)
	}

	target := oneBotModelName("Anthropic 直连", "claude-sonnet-4")
	if err := tt.Click(target); err != nil {
		t.Fatalf("select filtered model %q: %v", target, err)
	}
	tt.Frame()
	if a.prefs.AI.Active != "conn-b" || a.prefs.AI.Current().Model != "claude-sonnet-4" {
		t.Fatalf("expected active connection switched to conn-b/claude-sonnet-4, got %s/%s", a.prefs.AI.Active, a.prefs.AI.Current().Model)
	}
	if a.qa.modelPickerOpen {
		t.Fatal("expected selecting a model to close model picker popover")
	}

	// Reopen and dismiss via Escape.
	if err := tt.Click(i18n.T("选择模型")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.qa.modelPickerOpen {
		t.Fatal("expected model picker to reopen")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.qa.modelPickerOpen {
		t.Fatal("expected Escape to dismiss model picker")
	}
}

func TestOneBotCollapsedSourcesSummary(t *testing.T) {
	if got := qaCollapsedSourcesSummary(nil); got != "" {
		t.Fatalf("expected empty summary, got %q", got)
	}
	single := qaCollapsedSourcesSummary([]citeRef{{title: "周报.md"}})
	if single != "周报.md" {
		t.Fatalf("expected title '周报.md', got %q", single)
	}
	multi := qaCollapsedSourcesSummary([]citeRef{
		{title: "笔记甲.md"},
		{title: "笔记甲.md"},
		{cite: agent.Citation{Path: "folder/设计稿.md"}},
		{title: "笔记丙.md"},
	})
	if multi != "笔记甲.md、设计稿…" {
		t.Fatalf("expected deduplicated summary '笔记甲.md、设计稿…', got %q", multi)
	}
}
