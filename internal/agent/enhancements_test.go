package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAnthropicCacheControlBreakpoints(t *testing.T) {
	p := &nativeProvider{settings: Settings{
		Protocol: Anthropic,
		Model:    "claude-sonnet-4-6",
		BaseURL:  "https://api.anthropic.com/v1",
	}}
	req := Request{
		System: "You are a helpful assistant.",
		Tools: []ToolSpec{
			{Name: "search", Description: "Search", Parameters: json.RawMessage(`{"type":"object"}`)},
			{Name: "read", Description: "Read", Parameters: json.RawMessage(`{"type":"object"}`)},
		},
		Messages: []Message{
			{Role: User, Text: "first question"},
			{Role: Assistant, Text: "first answer"},
			{Role: User, Text: "second question"},
		},
	}
	body, _, err := p.body(req)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	// Last tool gets cache_control; first does not.
	tools := body["tools"].([]any)
	if _, ok := object(tools[0])["cache_control"]; ok {
		t.Fatalf("first tool should not have cache_control")
	}
	if cc := object(object(tools[1])["cache_control"]); str(cc["type"]) != "ephemeral" {
		t.Fatalf("last tool missing ephemeral cache_control: %+v", tools[1])
	}
	// System becomes a block list with ephemeral cache_control.
	sysBlocks, ok := body["system"].([]any)
	if !ok || len(sysBlocks) != 1 {
		t.Fatalf("system not converted to cacheable block list: %#v", body["system"])
	}
	if cc := object(object(sysBlocks[0])["cache_control"]); str(cc["type"]) != "ephemeral" {
		t.Fatalf("system block missing cache_control: %+v", sysBlocks[0])
	}
	// Trailing 2 messages marked, total breakpoints <= 4.
	msgs := body["messages"].([]any)
	marked := 0
	for _, raw := range msgs {
		parts := object(raw)["content"].([]any)
		for _, pr := range parts {
			if cc := object(object(pr)["cache_control"]); str(cc["type"]) == "ephemeral" {
				marked++
			}
		}
	}
	if marked != 2 {
		t.Fatalf("expected 2 message breakpoints (4 total), got %d", marked)
	}
}

func TestGatewayChatCacheControlTargets(t *testing.T) {
	var seenBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &seenBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	// OpenRouter Anthropic model receives system + trailing user cache_control.
	c := &ChatCompletions{
		BaseURL: srv.URL,
		Model:   "anthropic/claude-sonnet-4.6",
		Vendor:  "openrouter",
		Client:  srv.Client(),
	}
	_, err := c.Complete(context.Background(), Request{
		System:   "system prompt",
		Messages: []Message{{Role: User, Text: "hello"}},
	}, nil)
	if err != nil {
		t.Fatalf("complete openrouter anthropic: %v", err)
	}
	msgs := seenBody["messages"].([]any)
	sysContent, ok := object(msgs[0])["content"].([]any)
	if !ok || len(sysContent) != 1 || str(object(object(sysContent[0])["cache_control"])["type"]) != "ephemeral" {
		t.Fatalf("expected OpenRouter system cache_control, got %#v", msgs[0])
	}
	userContent, ok := object(msgs[1])["content"].([]any)
	if !ok || len(userContent) != 1 || str(object(object(userContent[0])["cache_control"])["type"]) != "ephemeral" {
		t.Fatalf("expected OpenRouter user cache_control, got %#v", msgs[1])
	}

	// OpenRouter OpenAI model does NOT receive explicit cache_control.
	seenBody = nil
	c.Model = "openai/gpt-5.4"
	_, err = c.Complete(context.Background(), Request{
		System:   "system prompt",
		Messages: []Message{{Role: User, Text: "hello"}},
	}, nil)
	if err != nil {
		t.Fatalf("complete openrouter openai: %v", err)
	}
	msgs = seenBody["messages"].([]any)
	if _, isStr := object(msgs[0])["content"].(string); !isStr {
		t.Fatalf("expected non-target OpenRouter model to keep string content, got %#v", msgs[0])
	}
}

func TestParseRetryAfterAndRetryDelay(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	h := http.Header{}
	h.Set("retry-after-ms", "2500")
	if d := ParseRetryAfter(h, now); d != 2500*time.Millisecond {
		t.Fatalf("retry-after-ms = %v, want 2.5s", d)
	}

	h = http.Header{}
	h.Set("Retry-After", "7")
	if d := ParseRetryAfter(h, now); d != 7*time.Second {
		t.Fatalf("Retry-After seconds = %v, want 7s", d)
	}

	h = http.Header{}
	h.Set("Retry-After", now.Add(45*time.Second).Format(http.TimeFormat))
	if d := ParseRetryAfter(h, now); d != 45*time.Second {
		t.Fatalf("Retry-After date = %v, want 45s", d)
	}

	h = http.Header{}
	h.Set("Retry-After", "99999")
	if d := ParseRetryAfter(h, now); d != maxRetryAfter {
		t.Fatalf("Retry-After clamp = %v, want %v", d, maxRetryAfter)
	}

	// RetryDelay floors by APIError.RetryAfter.
	apiErr := &APIError{Status: 429, Message: "rate limited", RetryAfter: 12 * time.Second}
	if d := retryDelayWithFactor(0, apiErr, 1.0); d != 12*time.Second {
		t.Fatalf("retryDelayWithFactor with RetryAfter = %v, want 12s", d)
	}
	// Without RetryAfter, attempt 0 is 2s, attempt 5 caps at 10s.
	if d := retryDelayWithFactor(0, &APIError{Status: 503}, 1.0); d != 2*time.Second {
		t.Fatalf("attempt 0 delay = %v, want 2s", d)
	}
	if d := retryDelayWithFactor(5, &APIError{Status: 503}, 1.0); d != 10*time.Second {
		t.Fatalf("attempt 5 delay = %v, want 10s", d)
	}
}

func TestToolOutputSpillAndPaginatedReadBack(t *testing.T) {
	dir := t.TempDir()
	var big strings.Builder
	for i := 1; i <= 400; i++ {
		if i == 350 {
			fmt.Fprintf(&big, "line %03d: NEEDLE_SECRET_FINDING\n", i)
		} else {
			fmt.Fprintf(&big, "line %03d: %s\n", i, strings.Repeat("x", 80))
		}
	}
	fullOutput := big.String()

	var capturedSpillID string
	step := 0
	prov := funcProvider(func(req Request, _ func(Delta)) (Response, error) {
		step++
		switch step {
		case 1:
			return Response{
				FinishReason: "tool_calls",
				Message: Message{
					Role:  Assistant,
					Calls: []ToolCall{{ID: "c1", Name: "dump", Args: `{}`}},
				},
			}, nil
		case 2:
			last := req.Messages[len(req.Messages)-1]
			if !strings.Contains(last.Text, ToolReadOutput) {
				t.Fatalf("expected spill notice with %s, got: %s", ToolReadOutput, last.Text)
			}
			// Extract saved tool_* ID from truncation notice.
			idx := strings.Index(last.Text, "tool_")
			if idx < 0 {
				t.Fatalf("missing tool_ id in spill notice: %s", last.Text)
			}
			rest := last.Text[idx:]
			end := strings.IndexByte(rest, '"')
			capturedSpillID = rest[:end]
			return Response{
				FinishReason: "tool_calls",
				Message: Message{
					Role: Assistant,
					Calls: []ToolCall{{
						ID:   "c2",
						Name: ToolReadOutput,
						Args: fmt.Sprintf(`{"id":%q,"query":"NEEDLE_SECRET"}`, capturedSpillID),
					}},
				},
			}, nil
		default:
			last := req.Messages[len(req.Messages)-1]
			if !strings.Contains(last.Text, "350: line 350: NEEDLE_SECRET_FINDING") {
				t.Fatalf("expected read_tool_output match, got: %s", last.Text)
			}
			return Response{
				FinishReason: "stop",
				Message:      Message{Role: Assistant, Text: "Found line 350"},
			}, nil
		}
	})

	ag := &Agent{
		Provider:      prov,
		ToolOutputDir: dir,
		ContextWindow: 10000, // small context -> small toolResultLimit (< len(fullOutput))
		Tools: []Tool{{
			Spec: ToolSpec{Name: "dump", Description: "dump text", Parameters: json.RawMessage(`{"type":"object"}`)},
			Run:  func(context.Context, json.RawMessage) (string, error) { return fullOutput, nil },
		}},
	}
	res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "find needle"}}, nil)
	if err != nil {
		t.Fatalf("RunSession: %v", err)
	}
	if res.FinalText() != "Found line 350" {
		t.Fatalf("unexpected answer: %q", res.FinalText())
	}
	// Reject path traversal IDs.
	readTool := readToolOutputTool(dir, 4096)
	if _, err := readTool.Run(context.Background(), json.RawMessage(`{"id":"../escape"}`)); err == nil {
		t.Fatal("expected invalid tool output id error")
	}
	// Cleanup removes expired tool_*.txt files but keeps fresh & unrelated files.
	oldPath := filepath.Join(dir, "tool_0123456789abcdef.txt")
	if err := os.WriteFile(oldPath, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-10 * 24 * time.Hour)
	_ = os.Chtimes(oldPath, oldTime, oldTime)
	keepPath := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(keepPath, []byte("keep"), 0o600)
	_ = os.Chtimes(keepPath, oldTime, oldTime)
	if err := cleanupToolOutputs(dir, time.Now(), toolOutputRetention); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expired tool output should have been removed")
	}
	if _, err := os.Stat(filepath.Join(dir, capturedSpillID+".txt")); err != nil {
		t.Fatalf("fresh tool output should be kept: %v", err)
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("unrelated file should be kept: %v", err)
	}
}

func TestQuestionTodoHistorySearchAndSuggest(t *testing.T) {
	// Question tool
	qTool := QuestionTool(func(_ context.Context, req QuestionRequest) (QuestionAnswer, error) {
		if len(req.Questions) != 1 || req.Questions[0].Header != "风格" {
			t.Fatalf("unexpected question req: %+v", req)
		}
		return QuestionAnswer{Answers: [][]string{{"简洁提纲", "附带日期"}}}, nil
	})
	out, err := qTool.Run(context.Background(), json.RawMessage(`{
		"questions": [{
			"header": "风格",
			"question": "希望采用哪种写作风格？",
			"multiple": true,
			"options": [{"label": "简洁提纲"}, {"label": "详细叙述"}]
		}]
	}`))
	if err != nil {
		t.Fatalf("question tool: %v", err)
	}
	if !strings.Contains(out, "简洁提纲, 附带日期") {
		t.Fatalf("unexpected formatted question answer: %s", out)
	}

	// Todo tool
	var gotTodos []TodoItem
	tTool := TodoTool(func(items []TodoItem) { gotTodos = items })
	out, err = tTool.Run(context.Background(), json.RawMessage(`{
		"todos": [
			{"content": "梳理大纲", "status": "done"},
			{"content": "润色正文", "status": "in_progress"},
			{"content": "检查引用", "status": "canceled"},
			{"content": "   ", "status": "pending"}
		]
	}`))
	if err != nil {
		t.Fatalf("todo tool: %v", err)
	}
	if len(gotTodos) != 3 || gotTodos[0].Status != "completed" || gotTodos[2].Status != "cancelled" {
		t.Fatalf("unexpected normalized todos: %+v", gotTodos)
	}
	if !strings.Contains(out, "1/3 completed") || !strings.Contains(out, "润色正文") {
		t.Fatalf("unexpected todo summary: %s", out)
	}

	// History search tool
	hTool := HistorySearchTool(func(_ context.Context, query string, allSpaces bool, limit int) ([]HistorySearchHit, error) {
		if query != "发布计划" || !allSpaces || limit != maxHistorySearchHits {
			t.Fatalf("unexpected search args: q=%q all=%v limit=%d", query, allSpaces, limit)
		}
		return []HistorySearchHit{{
			ID:        "c1",
			Title:     "Q4 排期讨论",
			SpaceName: "工作",
			Updated:   "2026-12-28 10:00",
			Snippets:  []string{"Q: 什么时候发布 | A: 定在周五发布计划"},
		}}, nil
	})
	out, err = hTool.Run(context.Background(), json.RawMessage(`{"query":"发布计划","all_spaces":true,"limit":99}`))
	if err != nil {
		t.Fatalf("history search tool: %v", err)
	}
	if !strings.Contains(out, "Q4 排期讨论") || !strings.Contains(out, "space: 工作") {
		t.Fatalf("unexpected history search output: %s", out)
	}

	// Suggest cleanup and generation
	if got := CleanSuggestion("<think>hmm</think>\n建议：\"帮我补充一个风险清单。\""); got != "帮我补充一个风险清单" {
		t.Fatalf("CleanSuggestion = %q", got)
	}
	if got := CleanSuggestion(`{"suggestion":"Add unit tests for retries."}`); got != "Add unit tests for retries" {
		t.Fatalf("CleanSuggestion JSON = %q", got)
	}
	if got := CleanSuggestion("none"); got != "" {
		t.Fatalf("CleanSuggestion none = %q", got)
	}
	sugg, err := GenerateSuggestion(context.Background(), funcProvider(func(req Request, _ func(Delta)) (Response, error) {
		if len(req.Tools) != 0 {
			t.Fatalf("suggestion request must not carry tools")
		}
		return Response{Message: Message{Role: Assistant, Text: "把这份计划转成待办清单"}}, nil
	}), []TitleTurn{{Question: "整理发布计划", Answer: "已列出 4 个阶段"}})
	if err != nil || sugg != "把这份计划转成待办清单" {
		t.Fatalf("GenerateSuggestion = %q, err=%v", sugg, err)
	}
	for _, response := range []Response{
		{FinishReason: "length", Message: Message{Text: "partial"}},
		{FinishReason: "stop", Message: Message{Text: "request", Calls: []ToolCall{{Name: "read"}}}},
	} {
		p := funcProvider(func(Request, func(Delta)) (Response, error) { return response, nil })
		if got, err := GenerateSuggestion(context.Background(), p, []TitleTurn{{Question: "整理发布计划"}}); err != nil || got != "" {
			t.Fatalf("invalid suggestion %q: %v", got, err)
		}
	}
}

type reasoningFallbackTestProvider struct {
	reasoning string
	calls     *int
}

func (p *reasoningFallbackTestProvider) Complete(_ context.Context, _ Request, _ func(Delta)) (Response, error) {
	*p.calls++
	if p.reasoning != "" {
		return Response{}, &APIError{Status: 400, Message: "unknown parameter: reasoning_effort"}
	}
	return Response{FinishReason: "stop", Message: Message{Role: Assistant, Text: "fallback ok"}}, nil
}

func (p *reasoningFallbackTestProvider) WithoutReasoning() Provider {
	if p.reasoning == "" {
		return nil
	}
	cp := *p
	cp.reasoning = ""
	return &cp
}

func TestAgentReasoningEffortFallbackRecovery(t *testing.T) {
	calls := 0
	var events []Event
	ag := &Agent{
		Provider: &reasoningFallbackTestProvider{reasoning: "high", calls: &calls},
		SelfHeal: true,
	}
	res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "hello"}}, func(e Event) {
		events = append(events, e)
	})
	if err != nil {
		t.Fatalf("RunSession failed: %v", err)
	}
	if res.FinalText() != "fallback ok" || calls != 2 {
		t.Fatalf("answer=%q calls=%d", res.FinalText(), calls)
	}
	recovered := false
	for _, e := range events {
		if e.Kind == Recovered && e.Text == "dropped_reasoning_params" {
			recovered = true
		}
	}
	if !recovered {
		t.Fatalf("expected dropped_reasoning_params recovery event, got %+v", events)
	}
}
