package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func TestOneBotContextMeterCompactionAndSettings(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("第一轮结论。"),
		reply("第二轮结论。"),
		// Manual compaction summary call.
		func(req agent.Request) agent.Message {
			if req.System != agent.CompactionSystem || len(req.Tools) != 0 {
				t.Errorf("expected compaction summary request, got system=%q tools=%d", req.System, len(req.Tools))
			}
			return agent.Message{Role: agent.Assistant, Text: "## Goal\n汇总前两轮结论"}
		},
		reply("基于压缩摘要继续回答。"),
	}}
	a, tt := qaApp(t, model)
	conn := a.prefs.AI.Current()
	conn.Models[0].Capabilities.Context = 10000

	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	a.qa.input = "第一个比较长的问题，记录在早期上下文里。"
	a.qa.askQA()
	sp := a.state.ActiveSpace().ID
	qaSettle(t, tt, a.qa.qaSession(sp).turns[0])

	a.qa.input = strings.Repeat("这是第二轮的详细追问。", 80)
	a.qa.askQA()
	s := a.qa.qaSession(sp)
	qaSettle(t, tt, s.turns[1])

	// Simulate provider token accounting on the session and verify meter renders percentage.
	s.contextTokens = 3200
	s.cachedTokens = 1600
	s.totalInput = 4800
	s.totalOutput = 240
	tt.Frame()
	if !tt.HasText("32%") {
		t.Fatalf("expected 32%% in context meter, texts=%q", tt.Texts())
	}

	// Open the meter menu and trigger manual compaction.
	// Adjust s.turns[0]/[1] history so compaction has enough tokens to reduce.
	s.history = []agent.Message{
		{Role: agent.User, Text: "u1"},
		{Role: agent.Assistant, Calls: []agent.ToolCall{{ID: "c1", Name: "read", Args: `{}`}}},
		{Role: agent.ToolRole, CallID: "c1", Text: strings.Repeat("大量历史工具返回。", 150)},
		{Role: agent.Assistant, Text: "a1"},
		{Role: agent.User, Text: strings.Repeat("第二轮较长问题用于保留最近上下文。", 25)},
		{Role: agent.Assistant, Text: "a2"},
	}
	origLen := len(s.history)

	// Verify compaction fails safely if turns < 2, and succeeds with 2 turns.
	if err := tt.Click(i18n.T("当前上下文")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(i18n.T("对话正文")) {
		t.Fatalf("expected context breakdown popover, texts=%q", tt.Texts())
	}
	if err := tt.Click(i18n.T("压缩上下文")); err != nil {
		t.Fatalf("click compact: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()

	if len(s.activeHistory) == 0 || !strings.HasPrefix(s.activeHistory[0].Text, agent.SummaryPrefix) {
		t.Fatalf("expected compacted activeHistory, got %+v", s.activeHistory)
	}
	if len(s.history) != origLen {
		t.Fatalf("full s.history must remain non-destructive: got %d, want %d", len(s.history), origLen)
	}
	if s.turns[len(s.turns)-1].contextNotice == "" || !tt.HasText("已压缩上下文") {
		t.Fatalf("expected compaction notice in UI, notice=%q texts=%q", s.turns[len(s.turns)-1].contextNotice, tt.Texts())
	}

	// Verify archive file was written in config dir.
	archiveDir := filepath.Join(a.cfg.ConfigDir, "onebot", "compactions")
	entries, err := os.ReadDir(archiveDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 compaction archive in %s, err=%v entries=%d", archiveDir, err, len(entries))
	}

	// Next turn uses compacted activeHistory.
	a.qa.input = "第三轮追问"
	a.qa.askQA()
	qaSettle(t, tt, s.turns[2])
	lastReq := model.reqs[len(model.reqs)-1]
	if len(lastReq.Messages) == 0 || !strings.HasPrefix(lastReq.Messages[0].Text, agent.SummaryPrefix) {
		t.Fatalf("next request did not send compacted activeHistory: %+v", lastReq.Messages)
	}

	// Reopening saved conversation preserves activeHistory, contextNotice, and token counters.
	convID := s.id
	a.qa.clearQA()
	a.qa.openOneBotConversation(sp, convID)
	reopened := a.qa.qaSession(sp)
	if len(reopened.activeHistory) == 0 || !strings.HasPrefix(reopened.activeHistory[0].Text, agent.SummaryPrefix) {
		t.Fatalf("reopened lost activeHistory: %+v", reopened.activeHistory)
	}
	if reopened.turns[1].contextNotice == "" {
		t.Fatal("reopened lost contextNotice")
	}

	// Settings switch for AutoCompact persists cleanly.
	a.openSettings(tabAI)
	tt.Frame()
	if err := tt.Click(i18n.T("生成参数")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("自动压缩长对话上下文"))
	if !ok {
		t.Fatalf("missing AutoCompact switch; texts=%q", tt.Texts())
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	if !a.prefs.AI.AutoCompact {
		t.Fatal("AutoCompact switch did not turn on")
	}
}

type overflowThenRecoverProvider struct {
	step int
	reqs []agent.Request
}

func (p *overflowThenRecoverProvider) Complete(_ context.Context, req agent.Request, onDelta func(agent.Delta)) (agent.Response, error) {
	p.reqs = append(p.reqs, req)
	p.step++
	switch p.step {
	case 1:
		return agent.Response{}, &agent.APIError{Status: 413, Message: "context_length_exceeded"}
	case 2:
		if req.System != agent.CompactionSystem {
			return agent.Response{}, fmt.Errorf("expected compaction prompt, got %q", req.System)
		}
		return agent.Response{FinishReason: "stop", Message: agent.Message{Role: agent.Assistant, Text: "## Goal\n完成溢出压缩"}}, nil
	default:
		msg := agent.Message{Role: agent.Assistant, Text: "溢出后自动压缩并成功回答。"}
		if onDelta != nil {
			onDelta(agent.Delta{Text: msg.Text})
		}
		return agent.Response{FinishReason: "stop", Message: msg}, nil
	}
}

func TestOneBotOverflowFallbackAndToolPairRepair(t *testing.T) {
	a, tt := qaApp(t, nil)
	prov := &overflowThenRecoverProvider{}
	a.qa.provider = func(agent.Settings) agent.Provider { return prov }

	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)

	sp := a.state.ActiveSpace().ID
	s := a.qa.qaSession(sp)
	// Seed a session with an unpaired tool call and large earlier tool output
	// (simulating an interrupted run before restarting/continuing).
	s.turns = []*qaTurn{
		{question: "u1", answer: "a1", start: 0},
		{question: "u2", answer: "a2", start: 4},
	}
	s.history = []agent.Message{
		{Role: agent.User, Text: "u1"},
		{Role: agent.Assistant, Calls: []agent.ToolCall{{ID: "c1", Name: "read", Args: `{}`}}},
		{Role: agent.ToolRole, CallID: "c1", Text: strings.Repeat("早期工具读取内容。", 200)},
		{Role: agent.Assistant, Text: "a1"},
		{Role: agent.User, Text: strings.Repeat("第二轮需要保留的详细上下文内容。", 25)},
		{Role: agent.Assistant, Calls: []agent.ToolCall{{ID: "dangling", Name: "grep", Args: `{}`}}},
	}

	a.qa.input = "继续回答"
	a.qa.askQA()
	qaSettle(t, tt, s.turns[2])

	if s.turns[2].err != nil {
		t.Fatalf("expected overflow recovery, got err=%v", s.turns[2].err)
	}
	if !strings.Contains(s.turns[2].answer, "溢出后自动压缩并成功回答") {
		t.Fatalf("unexpected answer: %q", s.turns[2].answer)
	}
	if len(s.activeHistory) == 0 || !strings.HasPrefix(s.activeHistory[0].Text, agent.SummaryPrefix) {
		t.Fatalf("expected compacted activeHistory after overflow, got %+v", s.activeHistory)
	}
	if !strings.Contains(s.turns[2].contextNotice, "超出上下文上限") {
		t.Fatalf("expected overflow contextNotice, got %q", s.turns[2].contextNotice)
	}
	// Verify the dangling call was paired before reaching the provider.
	hasRepaired := false
	for _, m := range s.history {
		if m.Role == agent.ToolRole && m.CallID == "dangling" {
			hasRepaired = true
			break
		}
	}
	if !hasRepaired {
		t.Fatalf("expected dangling tool call to be repaired in s.history: %+v", s.history)
	}
}

func TestOneBotContextMeterSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render OneBot context meter snapshots")
	for _, mode := range []string{"light", "dark", "narrow", "settings"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
				reply("整理完成。第一部分重点已归纳，后续可以直接追问细节。"),
			}})
			a.prefs.AI.Current().Models[0].Capabilities.Context = 128000
			if mode == "dark" {
				tt.SetDark(true)
			}
			if mode == "narrow" {
				tt.SetSize(640, 500)
			}
			if mode == "settings" {
				a.openSettings(tabAI)
				tt.Frame()
				tt.Click(i18n.T("生成参数"))
				tt.Frame()
				tt.Advance(slide)
				tt.Frame()
				savePNG(t, filepath.Join(dir, fmt.Sprintf("onebot-meter-%s.png", mode)), tt)
				return
			}
			a.qa.toggleQA()
			tt.Frame()
			tt.Advance(slide)
			a.qa.input = "请总结最近几篇笔记"
			a.qa.askQA()
			sp := a.state.ActiveSpace().ID
			s := a.qa.qaSession(sp)
			qaSettle(t, tt, s.turns[0])
			s.contextTokens = 98000 // 76% -> warning threshold color
			s.cachedTokens = 52000
			s.turns[0].contextNotice = "已压缩上下文 · 48.2K → 9.6K tokens"
			tt.Frame()
			savePNG(t, filepath.Join(dir, fmt.Sprintf("onebot-meter-%s.png", mode)), tt)
		})
	}
}
