package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponsesKeepTextWithMalformedUsage(t *testing.T) {
	for _, usage := range []any{"unknown", map[string]any{
		"input_tokens_details": false, "input_tokens": []any{}, "output_tokens": "unknown",
	}} {
		s := nativeStream{protocol: Responses, emit: func(Delta) {}}
		if err := s.consume(map[string]any{"type": "response.output_text.delta", "delta": "ok"}); err != nil {
			t.Fatal(err)
		}
		err := s.consume(map[string]any{"type": "response.completed", "response": map[string]any{"usage": usage}})
		if err != nil || !s.finished || s.response.Message.Text != "ok" || s.response.Usage != (Usage{}) {
			t.Fatalf("unexpected completion with usage %v: %+v, %v", usage, s.response, err)
		}
	}
}

func TestCachedUsageAndPromptCacheKey(t *testing.T) {
	t.Run("chat-completions-and-deepseek", func(t *testing.T) {
		var sawOpenCodeHeader bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("x-opencode-session") != "" {
				sawOpenCodeHeader = true
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"prompt_tokens_details\":{\"cached_tokens\":60}}}\n\ndata: [DONE]\n\n")
		}))
		defer srv.Close()
		p := Settings{BaseURL: srv.URL, Model: "m", Protocol: Chat, Session: "ses_abc"}.NewProvider()
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if sawOpenCodeHeader {
			t.Fatal("x-opencode-session leaked to non-opencode host")
		}
		if resp.Usage != (Usage{Input: 100, CachedInput: 60, Output: 20}) {
			t.Fatalf("usage = %+v", resp.Usage)
		}

		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":80,\"completion_tokens\":10,\"prompt_cache_hit_tokens\":48}}\n\ndata: [DONE]\n\n")
		}))
		defer srv2.Close()
		resp2, err := (&ChatCompletions{BaseURL: srv2.URL, Model: "deepseek-chat"}).Complete(context.Background(), Request{}, nil)
		if err != nil || resp2.Usage.CachedInput != 48 {
			t.Fatalf("deepseek usage = %+v, err = %v", resp2.Usage, err)
		}
	})

	t.Run("responses-prompt-cache-key-and-cached-tokens", func(t *testing.T) {
		var gotKey string
		var sawOpenCodeHeader bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("x-opencode-session") != "" {
				sawOpenCodeHeader = true
			}
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			gotKey = str(body["prompt_cache_key"])
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":120,\"output_tokens\":15,\"input_tokens_details\":{\"cached_tokens\":90}}}}\n\n")
		}))
		defer srv.Close()
		p := Settings{BaseURL: srv.URL, Model: "m", Protocol: Responses, Session: "ses_123"}.NewProvider()
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "hi"}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if sawOpenCodeHeader || gotKey != "ses_123" {
			t.Fatalf("gotKey=%q sawOpenCodeHeader=%v", gotKey, sawOpenCodeHeader)
		}
		if resp.Usage != (Usage{Input: 120, CachedInput: 90, Output: 15}) {
			t.Fatalf("usage = %+v", resp.Usage)
		}
	})

	t.Run("anthropic-and-gemini-cached-usage", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10,\"cache_read_input_tokens\":70,\"cache_creation_input_tokens\":20}}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":5}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
		}))
		defer srv.Close()
		resp, err := (Settings{BaseURL: srv.URL, Model: "claude", APIKey: "k", Protocol: Anthropic}).NewProvider().Complete(context.Background(), Request{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp.Usage != (Usage{Input: 100, CachedInput: 70, CacheWrite: 20, Output: 5}) {
			t.Fatalf("anthropic usage = %+v", resp.Usage)
		}

		srvG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":90,\"cachedContentTokenCount\":50,\"candidatesTokenCount\":8}}\n\n")
		}))
		defer srvG.Close()
		respG, err := (Settings{BaseURL: srvG.URL, Model: "gemini", APIKey: "k", Protocol: Gemini}).NewProvider().Complete(context.Background(), Request{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if respG.Usage != (Usage{Input: 90, CachedInput: 50, Output: 8}) {
			t.Fatalf("gemini usage = %+v", respG.Usage)
		}
	})
}

func TestIsContextOverflowAndRetryable(t *testing.T) {
	if IsContextOverflow(nil) {
		t.Fatal("nil error should not be overflow")
	}
	if IsContextOverflow(&APIError{Status: 429, Message: "Rate limit exceeded; context length"}) {
		t.Fatal("rate limit must not classify as context overflow")
	}
	if IsContextOverflow(&APIError{Status: 413, Message: "Payload too large"}) {
		t.Fatal("byte limit on a request must not compact the conversation")
	}
	for _, err := range []error{
		&APIError{Status: 413, Message: "Prompt token limit exceeded"},
		&APIError{Status: 400, Code: "context_length_exceeded", Message: "too long"},
		&APIError{Status: 500, Message: "input token count exceeds the model's context size"},
		&APIError{Status: 400, Message: "Input is too long for requested model"},
		&APIError{Status: 400, Message: "Prompt exceeds max length"},
		&APIError{Status: 400, Message: "Range of input length should be [1, 8192]"},
		&APIError{Status: 400, Message: "Prompt token count of 9800 exceeds the limit of 8192"},
		&APIError{Status: 400, Message: "Request exceeds the maximum allowed input length"},
		&APIError{Status: 400, Message: "Input (12,345 tokens) is longer than the model's context length"},
		&APIError{Status: 400, Message: "Initial prompt is greater than the context length"},
		&APIError{Status: 400, Message: "Prompt has 12,345 tokens, but the configured context size is 8192"},
	} {
		if !IsContextOverflow(err) {
			t.Fatalf("expected overflow for %v", err)
		}
		if Retryable(err) {
			t.Fatalf("overflow error %v must not be Retryable", err)
		}
	}
}

func TestPrepareAndCompactHistoryPreservesToolPairs(t *testing.T) {
	longText := strings.Repeat("这是较早的一段文档搜索内容。", 120)
	msgs := []Message{
		{Role: User, Text: "第一轮问题"},
		{Role: Assistant, Calls: []ToolCall{{ID: "c1", Name: "read", Args: `{"path":"a.md"}`}}},
		{Role: ToolRole, CallID: "c1", Text: longText},
		{Role: Assistant, Text: "第一轮回答。"},
		{Role: User, Text: "第二轮问题"},
		{Role: Assistant, Calls: []ToolCall{{ID: "c2", Name: "grep", Args: `{"pattern":"b"}`}}},
		{Role: ToolRole, CallID: "c2", Text: longText},
		{Role: Assistant, Text: "第二轮回答。"},
		{Role: User, Text: "第三轮问题"},
	}
	plan := PrepareCompaction(msgs, 50)
	if plan == nil {
		t.Fatal("expected valid compaction plan")
	}
	if plan.Cut <= 0 || plan.Kept[0].Role == ToolRole {
		t.Fatalf("cut point broke tool pairing: %+v", plan)
	}

	// Unpaired trailing call returns nil plan until repaired.
	unpaired := append(cloneMessages(msgs), Message{Role: Assistant, Calls: []ToolCall{{ID: "c3", Name: "read", Args: "{}"}}})
	if PrepareCompaction(unpaired, 50) != nil {
		t.Fatal("expected nil plan for unpaired tool call")
	}

	p := &script{replies: []func(Request, func(Delta)) (Response, error){
		answer("## Goal\n总结文档\n## Critical Context\n[a.md#L1]"),
		answer("正在处理第二轮检索"),
	}}
	compacted, change, err := CompactHistory(context.Background(), p, "sys", nil, msgs, CompactionConfig{KeepRecentTokens: 50}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(compacted[0].Text, SummaryPrefix) || !strings.HasSuffix(compacted[0].Text, SummarySuffix) {
		t.Fatalf("missing summary envelope: %q", compacted[0].Text)
	}
	if change.TokensAfter >= change.TokensBefore || len(change.Archive) != len(msgs) {
		t.Fatalf("unexpected change: %+v", change)
	}
	if len(p.reqs[0].Tools) != 0 {
		t.Fatal("compaction summary request must not pass tools")
	}
	for reason, response := range map[string]Response{
		"empty":            {FinishReason: "stop"},
		"requested a tool": {Message: Message{Calls: []ToolCall{{Name: "read"}}}},
		"blocked":          {FinishReason: "refusal", Message: Message{Text: "declined"}},
		"before finishing": {FinishReason: "unknown", Message: Message{Text: "partial"}},
	} {
		provider := funcProvider(func(Request, func(Delta)) (Response, error) { return response, nil })
		next, change, err := CompactHistory(context.Background(), provider, "sys", nil, msgs, CompactionConfig{KeepRecentTokens: 50}, false)
		if next != nil || change != nil || err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("invalid summary (%s) replaced history or reported the wrong cause: %v", reason, err)
		}
	}

	// Clean turn-boundary compaction (no split prefix, 1 summary call).
	turnMsgs := []Message{
		{Role: User, Text: "第一轮问题"},
		{Role: Assistant, Calls: []ToolCall{{ID: "c1", Name: "read", Args: `{"path":"a.md"}`}}},
		{Role: ToolRole, CallID: "c1", Text: longText},
		{Role: Assistant, Text: "第一轮回答。"},
		{Role: User, Text: strings.Repeat("第二轮详细问题。", 15)},
		{Role: Assistant, Text: "第二轮回答。"},
	}
	p2 := &script{replies: []func(Request, func(Delta)) (Response, error){
		answer("## Goal\n第一轮总结"),
	}}
	compacted2, change2, err := CompactHistory(context.Background(), p2, "sys", nil, turnMsgs, CompactionConfig{KeepRecentTokens: 50}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.reqs) != 1 || len(compacted2) != 3 || compacted2[1].Role != User {
		t.Fatalf("expected single-call user-boundary compaction: reqs=%d compacted=%+v change=%+v", len(p2.reqs), compacted2, change2)
	}

	// Split-turn compaction when cut lands on an Assistant message inside a turn.
	splitMsgs := []Message{
		{Role: User, Text: "最早任务"},
		{Role: Assistant, Text: strings.Repeat("早期详细分析。", 120)},
		{Role: User, Text: "当前多步任务"},
		{Role: Assistant, Calls: []ToolCall{{ID: "s1", Name: "read", Args: `{}`}}},
		{Role: ToolRole, CallID: "s1", Text: longText},
		{Role: Assistant, Text: "阶段结论，请继续。"},
	}
	splitPlan := PrepareCompaction(splitMsgs, 40)
	if splitPlan == nil || len(splitPlan.Prefix) == 0 {
		t.Fatalf("expected split-turn prefix, got %+v", splitPlan)
	}
}

func TestRepairAndRecoveryHelpers(t *testing.T) {
	msgs := []Message{
		{Role: ToolRole, CallID: "orphan", Text: "stray"},
		{Role: Assistant, Calls: []ToolCall{{ID: "a", Name: "read", Args: "{}"}, {ID: "b", Name: "grep", Args: "{}"}}},
		{Role: ToolRole, CallID: "a", Text: "ok"},
		{Role: User, Text: "next", Parts: []ContentPart{{Type: "image", Data: "data:image/png;base64,AA=="}}},
	}
	msgs[1].Reasoning = "secret thought"
	msgs[1].Native = json.RawMessage(`[{"type":"thinking"}]`)
	msgs[1].Source = "sig"

	if n := RepairToolPairs(&msgs); n != 2 {
		t.Fatalf("repairs = %d, want 2: %+v", n, msgs)
	}
	if msgs[0].Role != Assistant || msgs[1].CallID != "a" || msgs[2].CallID != "b" || !msgs[2].IsError {
		t.Fatalf("repaired order invalid: %+v", msgs)
	}
	if n := StripReasoning(&msgs); n != 1 || msgs[0].Reasoning != "" || len(msgs[0].Native) != 0 {
		t.Fatalf("StripReasoning failed: n=%d msgs=%+v", n, msgs)
	}
	if n := StripImages(&msgs); n != 1 || msgs[3].Parts[0].Type != "text" {
		t.Fatalf("StripImages failed: n=%d msgs=%+v", n, msgs)
	}
}

func TestRunSessionPruneCompactionAndSelfHeal(t *testing.T) {
	t.Run("prune-and-revert-on-400", func(t *testing.T) {
		bigOut := strings.Repeat("大量原始搜索输出。", 120)
		hist := []Message{
			{Role: User, Text: "q1"},
			{Role: Assistant, Calls: []ToolCall{{ID: "old1", Name: "grep", Args: `{"pattern":"a"}`}}},
			{Role: ToolRole, CallID: "old1", Text: bigOut},
			{Role: Assistant, Text: "a1"},
			{Role: User, Text: "q2"},
			{Role: Assistant, Text: "a2"},
			{Role: User, Text: "q3"},
			{Role: Assistant, Text: "a3"},
			{Role: User, Text: "q4"},
		}
		p := &script{replies: []func(Request, func(Delta)) (Response, error){
			func(req Request, _ func(Delta)) (Response, error) {
				return Response{
					Usage:   Usage{Input: 8000, Output: 20},
					Message: Message{Role: Assistant, Calls: []ToolCall{{ID: "p1", Name: ToolPruneContext, Args: `{"mode":"older_tool_results","keep_recent":4,"note":"已记录 old1 结论"}`}}},
				}, nil
			},
			func(req Request, _ func(Delta)) (Response, error) {
				// Simulate upstream rejecting the pruned payload -> triggers revert.
				if strings.Contains(req.Messages[2].Text, "[Context pruned") {
					return Response{}, &APIError{Status: 400, Message: "bad history"}
				}
				return Response{}, errors.New("unexpected")
			},
			answer("恢复后完成。"),
		}}
		ag := &Agent{Provider: p, System: "sys", EnablePruneTool: true, SelfHeal: true, ContextWindow: 10000}
		var kinds []EventKind
		res, err := ag.RunSession(context.Background(), hist, func(e Event) { kinds = append(kinds, e.Kind) })
		if err != nil {
			t.Fatal(err)
		}
		if res.History[2].Text != bigOut {
			t.Fatalf("expected reverted original tool text, got %q", res.History[2].Text)
		}
		if res.Added[len(res.Added)-1].Text != "恢复后完成。" {
			t.Fatalf("unexpected final answer: %+v", res.Added)
		}
	})

	t.Run("overflow-compaction-and-empty-retry", func(t *testing.T) {
		longTool := strings.Repeat("历史记录片段。", 150)
		hist := []Message{
			{Role: User, Text: "u1"},
			{Role: Assistant, Calls: []ToolCall{{ID: "c1", Name: "read", Args: `{}`}}},
			{Role: ToolRole, CallID: "c1", Text: longTool},
			{Role: Assistant, Text: "a1"},
			{Role: User, Text: "这是第二轮比较长一点的追问，确保保留区刚好停在第二轮。"},
			{Role: Assistant, Text: "a2"},
			{Role: User, Text: "u3"},
		}
		p := &script{replies: []func(Request, func(Delta)) (Response, error){
			func(Request, func(Delta)) (Response, error) {
				return Response{}, &APIError{Status: 413, Message: "context_length_exceeded"}
			},
			// Compaction summary call (Tools == nil, CompactionSystem).
			func(req Request, _ func(Delta)) (Response, error) {
				if req.System != CompactionSystem || len(req.Tools) != 0 {
					return Response{}, errors.New("expected compaction call")
				}
				return Response{FinishReason: "stop", Message: Message{Role: Assistant, Text: "## Goal\n完成压缩"}}, nil
			},
			// Empty reply -> retried automatically.
			func(Request, func(Delta)) (Response, error) {
				return Response{FinishReason: "stop", Message: Message{Role: Assistant, Text: ""}}, nil
			},
			answer("压缩并重试后成功。"),
		}}
		ag := &Agent{
			Provider:     p,
			System:       "sys",
			SelfHeal:     true,
			EmptyRetries: 2,
			Compaction:   CompactionConfig{Enabled: false, KeepRecentTokens: 20},
			Wait:         func(context.Context, int) error { return nil },
		}
		res, err := ag.RunSession(context.Background(), hist, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Replaced || !strings.HasPrefix(res.History[0].Text, SummaryPrefix) {
			t.Fatalf("expected compacted history, got %+v", res.History)
		}
		if res.Added[len(res.Added)-1].Text != "压缩并重试后成功。" {
			t.Fatalf("unexpected answer: %+v", res.Added)
		}
	})

	t.Run("meter-hint-on-high-context", func(t *testing.T) {
		p := &script{replies: []func(Request, func(Delta)) (Response, error){
			func(Request, func(Delta)) (Response, error) {
				return Response{
					Usage:   Usage{Input: 6000, Output: 10},
					Message: Message{Role: Assistant, Calls: []ToolCall{{ID: "t1", Name: ToolGlob, Args: `{}`}}},
				}, nil
			},
			answer("done"),
		}}
		ag := &Agent{
			Provider:        p,
			Tools:           SpaceTools(testSpace(t)),
			EnablePruneTool: true,
			ContextWindow:   10000,
		}
		res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "list"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Added[1].Text, "[context: 6.0K / 10.0K tokens (60%)]") {
			t.Fatalf("missing meter hint in tool result: %q", res.Added[1].Text)
		}
	})
}

func TestAdaptiveCompactionAndFitUseModelWindow(t *testing.T) {
	// Small 16k model should keep usable headroom instead of collapsing threshold to 1.
	if th := CompactionThreshold(16384, CompactionConfig{}); th < 12000 || th >= 16384 {
		t.Fatalf("unexpected threshold for 16k model: %d", th)
	}
	// Large 200k model should not prematurely drop 150k chars (~37.5k tokens) of tool results.
	bigTool := strings.Repeat("a", 150_000)
	ag := &Agent{ContextWindow: 200_000, MaxOutputTokens: 32_000}
	msgs := []Message{
		{Role: User, Text: "inspect"},
		{Role: ToolRole, CallID: "c1", Text: bigTool},
	}
	fitted := ag.fit(cloneMessages(msgs))
	if fitted[1].Text != bigTool {
		t.Fatalf("200k model prematurely dropped tool result at 150k chars")
	}
	// Small 16k model should drop the 150k char tool result to stay within its window.
	small := &Agent{ContextWindow: 16_384}
	fittedSmall := small.fit(cloneMessages(msgs))
	if fittedSmall[1].Text != omitted {
		t.Fatalf("16k model did not trim oversized tool result")
	}
}

func TestRunSessionAutoContinueOnLengthAndPreservesPartial(t *testing.T) {
	t.Run("auto-continue-stitches-output", func(t *testing.T) {
		calls := 0
		p := &scriptedProvider{replies: []func(Request) (Response, error){
			func(req Request) (Response, error) {
				calls++
				return Response{
					Message:      Message{Role: Assistant, Text: "```js\nconst g = new THREE.BoxGeometry(1,1,1)\n"},
					FinishReason: "length",
					Usage:        Usage{Input: 100, Output: 50},
				}, fmt.Errorf("%w: output limit reached", ErrIncomplete)
			},
			func(req Request) (Response, error) {
				calls++
				return Response{
					Message:      Message{Role: Assistant, Text: "scene.add(new THREE.Mesh(g, new THREE.MeshStandardMaterial()))\n```"},
					FinishReason: "stop",
					Usage:        Usage{Input: 160, Output: 40},
				}, nil
			},
		}}
		ag := &Agent{Provider: p, MaxContinuations: 2}
		res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "make a box"}}, nil)
		if err != nil {
			t.Fatalf("auto-continue failed: %v", err)
		}
		if calls != 2 {
			t.Fatalf("expected 2 provider calls, got %d", calls)
		}
		got := res.FinalText()
		if !strings.Contains(got, "BoxGeometry") || !strings.Contains(got, "scene.add") {
			t.Fatalf("stitched output missing parts: %q", got)
		}
	})

	t.Run("preserves-partial-when-disabled", func(t *testing.T) {
		p := &scriptedProvider{replies: []func(Request) (Response, error){
			func(req Request) (Response, error) {
				return Response{
					Message:      Message{Role: Assistant, Text: "partial script body"},
					FinishReason: "length",
				}, fmt.Errorf("%w: output limit reached", ErrIncomplete)
			},
		}}
		ag := &Agent{Provider: p}
		res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "hi"}}, nil)
		if !errors.Is(err, ErrIncomplete) || res.FinishReason != "length" || res.Partial.Text != "partial script body" {
			t.Fatalf("expected partial preserved on ErrIncomplete, got res=%+v err=%v", res, err)
		}
	})
}

func TestRecoveryRejectsOnlyExplicitFailures(t *testing.T) {
	stream := nativeStream{protocol: Responses}
	for _, code := range []string{"credit_balance_exhausted", "insufficient_quota", "invalid_api_key", "model_not_found", "invalid_request_error"} {
		err := stream.consume(map[string]any{"type": "response.failed", "response": map[string]any{"error": map[string]any{"code": code}}})
		if err == nil || Retryable(err) {
			t.Errorf("permanent stream failure %s was retried", code)
		}
	}
	if !Retryable(&APIError{Status: 429, Code: "rate_limit_exceeded"}) {
		t.Fatal("temporary limit was not retryable")
	}
	if IsImageRejectedError(&APIError{Status: 400, Message: "Could not process the image"}) {
		t.Fatal("transient failure must preserve input")
	}
	for _, err := range []*APIError{{Status: 400, Code: "invalid_image_url"}, {Status: 400, Code: "invalid_request_error", Message: "Could not process the image."}, {Status: 422, Message: "image input not supported"}} {
		if !IsImageRejectedError(err) {
			t.Errorf("explicit rejection missed: %v", err)
		}
	}
}
