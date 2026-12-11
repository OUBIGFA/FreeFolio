package app

import (
	"context"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

type renameCall struct {
	settings agent.Settings
	request  agent.Request
}

type recordingProvider struct {
	settings agent.Settings
	calls    *[]renameCall
	answer   func(agent.Settings, agent.Request) (string, error)
}

func (p recordingProvider) Complete(_ context.Context, req agent.Request, onDelta func(agent.Delta)) (agent.Response, error) {
	*p.calls = append(*p.calls, renameCall{settings: p.settings, request: req})
	text, err := p.answer(p.settings, req)
	if err != nil {
		return agent.Response{}, err
	}
	if text != "" {
		onDelta(agent.Delta{Text: text})
	}
	return agent.Response{
		Message:      agent.Message{Role: agent.Assistant, Text: text},
		FinishReason: "stop",
	}, nil
}

func setupTwoOneBotProviders(t *testing.T, a *App) (chatConnID, renameConnID string) {
	t.Helper()
	setupOneBot(a, "sk-chat")
	chatConn := a.prefs.AI.Current()
	chatConn.Name = "ChatProvider"
	chatConn.Parameters = agent.Parameters{Reasoning: "high", MaxOutput: 4096}
	chatConnID = chatConn.ID

	renameConn := prefs.AIConnection{
		ID:       "rename-conn",
		Name:     "FastProvider",
		BaseURL:  "https://fast.example.com/v1",
		Protocol: agent.Chat,
		Model:    "fast-mini",
		Models: []agent.ModelInfo{
			{ID: "fast-mini", Enabled: true, Capabilities: agent.Capabilities{Output: []string{"text"}}},
		},
	}
	a.prefs.AI.Connections = append(a.prefs.AI.Connections, renameConn)
	a.qa.selectAIConnection(renameConn.ID)
	a.qa.keyInput = "sk-fast"
	if err := a.qa.saveAIKey(); err != nil {
		t.Fatal(err)
	}
	a.qa.selectAIConnection(chatConnID)
	a.savePrefs()
	return chatConnID, renameConn.ID
}

func TestOneBotAutoRenameUsesConversationModelByDefault(t *testing.T) {
	a, tt := newTestApp(t)
	setupTwoOneBotProviders(t, a)
	a.qa.sync = true

	var calls []renameCall
	a.qa.provider = func(s agent.Settings) agent.Provider {
		return recordingProvider{
			settings: s,
			calls:    &calls,
			answer: func(_ agent.Settings, req agent.Request) (string, error) {
				if req.System == agent.TitlePrompt {
					return "<think>总结一下</think>\n「发布清单整理」", nil
				}
				return "已列出发布检查项", nil
			},
		}
	}

	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	a.qa.input = "帮我整理这次版本发布前需要核对的清单"
	a.qa.askQA()
	tt.Frame()

	if len(calls) != 2 {
		t.Fatalf("expected 2 calls (chat + auto-rename), got %d", len(calls))
	}
	rename := calls[1]
	if rename.settings.Model != "test-model" || rename.settings.APIKey != "sk-chat" {
		t.Fatalf("default auto-rename must use conversation model, got %+v", rename.settings)
	}
	if rename.settings.Parameters != (agent.Parameters{}) || rename.settings.Session != "" {
		t.Fatalf("auto-rename must clear heavy parameters and session, got %+v", rename.settings)
	}
	if len(rename.request.Tools) != 0 {
		t.Fatalf("auto-rename request must not send tools: %+v", rename.request.Tools)
	}

	sp := a.qa.qaActiveSpace()
	s := a.qa.qaSession(sp.ID)
	qaSettle(t, tt, s.turns[0])
	if s.title != "发布清单整理" || s.titleSource != "auto" {
		t.Fatalf("session title = %q (%q), want 发布清单整理 (auto)", s.title, s.titleSource)
	}
	if !tt.HasText("发布清单整理") {
		t.Fatalf("title bar did not render generated title: %q", tt.Texts())
	}

	// Second turn must not trigger auto-rename again once already named.
	a.qa.input = "再补充回滚步骤"
	a.qa.askQA()
	qaSettle(t, tt, s.turns[1])
	if len(calls) != 3 {
		t.Fatalf("second turn unexpectedly re-ran auto-rename: %d calls", len(calls))
	}
}

func TestOneBotRenameUsesCustomProviderAndModelAndFallsBackWhenDisabled(t *testing.T) {
	a, tt := newTestApp(t)
	_, renameConnID := setupTwoOneBotProviders(t, a)
	a.prefs.AI.RenameModel = &prefs.AIModelRef{Connection: renameConnID, Model: "fast-mini"}
	a.qa.sync = true

	var calls []renameCall
	a.qa.provider = func(s agent.Settings) agent.Provider {
		return recordingProvider{
			settings: s,
			calls:    &calls,
			answer: func(settings agent.Settings, req agent.Request) (string, error) {
				if req.System == agent.TitlePrompt {
					return "标题：" + settings.Model + "命名结果", nil
				}
				return "这是正文回答", nil
			},
		}
	}

	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	a.qa.input = "分析一下数据库迁移方案"
	a.qa.askQA()
	tt.Frame()

	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	if calls[1].settings.ConnectionID != renameConnID || calls[1].settings.Model != "fast-mini" || calls[1].settings.APIKey != "sk-fast" {
		t.Fatalf("custom rename model not used: %+v", calls[1].settings)
	}
	sp := a.qa.qaActiveSpace()
	s := a.qa.qaSession(sp.ID)
	if s.title != "fast-mini命名结果" {
		t.Fatalf("title = %q, want fast-mini命名结果", s.title)
	}

	// Disable the custom rename model; manual AI rename should fall back to
	// the conversation's original model rather than failing.
	renameConn := a.prefs.AI.Find(renameConnID)
	renameConn.Models[0].Enabled = false
	a.qa.renameOneBotConversationWithAI(sp.ID, s.id, true, agent.Settings{})
	tt.Frame()
	if len(calls) != 3 {
		t.Fatalf("expected manual AI rename call, got %d calls", len(calls))
	}
	if calls[2].settings.Model != "test-model" || calls[2].settings.APIKey != "sk-chat" {
		t.Fatalf("disabled custom model did not fall back to conversation model: %+v", calls[2].settings)
	}
	if s.title != "test-model命名结果" {
		t.Fatalf("fallback title = %q, want test-model命名结果", s.title)
	}
}

func TestOneBotInlineRenameCancelDoesNotSaveAndManualTitleStaysLocked(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "sk-test")
	a.prefs.AI.NoAutoRename = true
	a.qa.sync = true
	a.qa.provider = func(s agent.Settings) agent.Provider {
		return recordingProvider{
			settings: s,
			calls:    &[]renameCall{},
			answer: func(_ agent.Settings, req agent.Request) (string, error) {
				if req.System == agent.TitlePrompt {
					return "AI 生成标题", nil
				}
				return "好的", nil
			},
		}
	}

	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	a.qa.input = "初始问题"
	a.qa.askQA()
	tt.Frame()

	sp := a.qa.qaActiveSpace()
	s := a.qa.qaSession(sp.ID)
	a.qa.applyManualConversationTitle(sp.ID, s.id, "原定任务名")
	tt.Frame()

	// Start inline rename, edit draft text, then click Cancel; original title
	// must remain untouched instead of being saved on input blur.
	a.qa.beginInlineRenameConversation(s.id, s.title, true)
	tt.Frame()
	a.qa.renameEditText = "不该保存的草稿"
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if s.title != "原定任务名" || a.qa.renameEditID != "" {
		t.Fatalf("cancel modified title or stayed editing: title=%q editID=%q", s.title, a.qa.renameEditID)
	}

	// Re-enabling AutoRename must not overwrite a manually named task.
	a.prefs.AI.NoAutoRename = false
	a.qa.maybeAutoRenameConversation(sp.ID, s, a.qa.qaSettings())
	if s.title != "原定任务名" || s.titleSource != "manual" {
		t.Fatalf("auto-rename overwrote manual title: %q (%q)", s.title, s.titleSource)
	}
}

func TestOneBotRemovingProviderClearsRenameModel(t *testing.T) {
	a, _ := newTestApp(t)
	_, renameConnID := setupTwoOneBotProviders(t, a)
	a.prefs.AI.Active = renameConnID
	a.prefs.AI.RenameModel = &prefs.AIModelRef{Connection: renameConnID, Model: "fast-mini"}

	a.qa.removeAIConnection()
	if a.prefs.AI.RenameModel != nil {
		t.Fatalf("removing connection kept stale RenameModel: %+v", a.prefs.AI.RenameModel)
	}
}
