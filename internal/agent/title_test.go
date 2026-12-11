package agent

import (
	"context"
	"strings"
	"testing"
)

func TestCleanTitleHandlesReasoningJSONAndFormatting(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain zh", "支付联调延期分析。", "支付联调延期分析"},
		{"think tags", "<think>用户问了发布延期的原因，总结一下。</think>\n「发布延期原因梳理」", "发布延期原因梳理"},
		{"unclosed think", "<thinking>internal notes", ""},
		{"json object", "```json\n{\"title\": \"Go Concurrency Patterns\"}\n```", "Go Concurrency Patterns"},
		{"markdown prefix and quotes", "## 标题：\"架构设计评审总结！\"\n\n补充说明行", "架构设计评审总结"},
		{"long truncation", strings.Repeat("字", 60), strings.Repeat("字", 40)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CleanTitle(tc.in); got != tc.want {
				t.Fatalf("CleanTitle(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTitleSettingsClearsHeavyParametersAndSession(t *testing.T) {
	temp := 0.8
	base := Settings{
		ConnectionID: "c1",
		Protocol:     ChatGPT,
		Model:        "gpt-5",
		Session:      "ses_123",
		Parameters:   Parameters{MaxOutput: 4096, Temperature: &temp, Reasoning: "high", ThinkingBudget: 2048},
	}
	got := TitleSettings(base)
	if got.Model != "gpt-5" || got.ConnectionID != "c1" || got.Protocol != ChatGPT {
		t.Fatalf("identity lost: %+v", got)
	}
	if got.Session != "" || got.Parameters != (Parameters{}) {
		t.Fatalf("parameters or session not cleared: %+v", got)
	}
}

func TestGenerateTitleUsesToolFreeCompactRequest(t *testing.T) {
	var captured Request
	prov := fakeTitleProvider(func(req Request) (Response, error) {
		captured = req
		return Response{Message: Message{Role: Assistant, Text: "<think>ok</think>\"发布延期排查\""}}, nil
	})
	got, err := GenerateTitle(context.Background(), prov, []TitleTurn{
		{Question: "为什么本周发布延期了？", Answer: "因为支付联调尚未完成。"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "发布延期排查" {
		t.Fatalf("title = %q, want 发布延期排查", got)
	}
	if len(captured.Tools) != 0 {
		t.Fatalf("title request must not expose tools: %+v", captured.Tools)
	}
	if len(captured.Messages) != 1 || !strings.Contains(captured.Messages[0].Text, "为什么本周发布延期了") {
		t.Fatalf("unexpected request messages: %+v", captured.Messages)
	}
}

type fakeTitleProvider func(Request) (Response, error)

func (f fakeTitleProvider) Complete(_ context.Context, req Request, onDelta func(Delta)) (Response, error) {
	resp, err := f(req)
	if err == nil && onDelta != nil && resp.Message.Text != "" {
		onDelta(Delta{Text: resp.Message.Text})
	}
	return resp, err
}
