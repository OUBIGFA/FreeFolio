package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestGeminiIdleDeadline(t *testing.T) {
	for _, test := range []struct {
		name            string
		delay, deadline time.Duration
		want            error
	}{
		{"slow headers", 123 * time.Second, 0, nil},
		{"silent service", geminiIdleLimit + time.Minute, 0, ErrGeminiIdle},
		{"caller deadline", time.Minute, time.Second, context.DeadlineExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if test.deadline != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, test.deadline)
					defer cancel()
				}
				client := &http.Client{Transport: webResponse(func(writer http.ResponseWriter, request *http.Request) {
					select {
					case <-request.Context().Done():
					case <-time.After(test.delay):
						fmt.Fprintln(writer, `data: {"candidates":[{"content":{"parts":[{"text":"ready"}]},"finishReason":"STOP"}]}`)
					}
				})}
				provider := Settings{BaseURL: "https://example.invalid", Protocol: Gemini, Model: "test", Client: client}.NewProvider()
				res, err := provider.Complete(ctx, Request{}, nil)
				if !errors.Is(err, test.want) || err == nil && res.Message.Text != "ready" || Retryable(err) {
					t.Fatalf("response %q, error %v", res.Message.Text, err)
				}
			})
		})
	}
}

type slowGeminiStream struct{}

func (slowGeminiStream) RoundTrip(request *http.Request) (*http.Response, error) {
	reader, writer := io.Pipe()
	go func() {
		defer writer.Close()
		for _, part := range []string{
			`data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"summary"}]}}]}`,
			`data: {"candidates":[{"content":{"parts":[{"text":"ready"}]},"finishReason":"STOP"}]}`,
		} {
			select {
			case <-request.Context().Done():
				return
			case <-time.After(6 * time.Minute):
				fmt.Fprintln(writer, part)
				fmt.Fprintln(writer)
			}
		}
	}()
	return &http.Response{StatusCode: http.StatusOK, Body: reader, Request: request}, nil
}

func TestGeminiActiveStreamOutlivesIdleLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		settings := Settings{BaseURL: "https://example.invalid", Protocol: Gemini, Model: "test", Client: &http.Client{Transport: slowGeminiStream{}}}
		res, err := settings.NewProvider().Complete(context.Background(), Request{}, nil)
		if err != nil || res.Message.Text != "ready" || res.Message.Reasoning != "summary" {
			t.Fatalf("active stream ended prematurely: %+v, %v", res, err)
		}
	})
}

func TestGeminiNodeSummaryKeepsModelDefaultBudget(t *testing.T) {
	for _, test := range []struct {
		capability Support
		effort     string
		want       bool
	}{{Supported, "", true}, {Supported, "off", false}, {Unknown, "", false}, {Unsupported, "", false}} {
		var efforts []string
		if test.capability == Supported {
			efforts = []string{"off", "on"}
		}
		settings := Settings{Protocol: Gemini, Model: "gemini-2.5-flash", Capabilities: Capabilities{Reasoning: test.capability, Efforts: efforts}, Parameters: Parameters{Reasoning: test.effort}}
		node, err := settings.WithNodeParameters(nil)
		if err != nil {
			t.Fatal(err)
		}
		body, _, err := (&nativeProvider{settings: node}).body(Request{})
		if err != nil {
			t.Fatal(err)
		}
		config := object(object(body["generationConfig"])["thinkingConfig"])
		if (config["includeThoughts"] == true) != test.want || test.want && len(config) != 1 || test.effort == "off" && config["thinkingBudget"] != 0 {
			t.Errorf("settings %+v got %+v", test, config)
		}
	}
}

func TestProviderErrorsDoNotEchoCredentials(t *testing.T) {
	for _, protocol := range []string{Chat, Responses, Anthropic, Gemini, Ollama} {
		t.Run(protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(401)
				fmt.Fprint(w, `{"error":{"message":"Rejected secret-test-token"}}`)
			}))
			defer srv.Close()
			_, err := (Settings{BaseURL: srv.URL, Model: "m", APIKey: "secret-test-token", Protocol: protocol}).NewProvider().Complete(context.Background(), Request{}, nil)
			var api *APIError
			if !errors.As(err, &api) || strings.Contains(err.Error(), "secret-test-token") || !strings.Contains(err.Error(), "[redacted]") {
				t.Fatalf("credential echoed: %v", err)
			}
		})
	}
}

func TestProviderParametersKeepNativeShapes(t *testing.T) {
	temperature := 0.6
	for _, tc := range []struct {
		protocol string
		params   Parameters
		key      string
	}{
		{Responses, Parameters{MaxOutput: 8192, Reasoning: "high"}, "reasoning"},
		{Anthropic, Parameters{MaxOutput: 8192, Reasoning: "high", ThinkingBudget: 2048}, "thinking"},
		{Gemini, Parameters{Temperature: &temperature, Reasoning: "low"}, "generationConfig"},
		{Ollama, Parameters{MaxOutput: 4096, Reasoning: "high"}, "think"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			s := Settings{BaseURL: "https://example.test/v1", Model: "m", Protocol: tc.protocol, Parameters: tc.params}
			body, _, err := (&nativeProvider{settings: s}).body(Request{Messages: []Message{{Role: User, Text: "hi"}}})
			if err != nil {
				t.Fatal(err)
			}
			if body[tc.key] == nil {
				t.Fatalf("missing native parameter: %+v", body)
			}
			if tc.protocol == Anthropic && object(body["thinking"])["budget_tokens"] != 2048 {
				t.Fatal("lost thinking budget")
			}
		})
	}
}

func TestNativeProtocolsStreamAndEncodeToolResults(t *testing.T) {
	for _, tc := range []struct{ protocol, path, stream string }{
		{Responses, "/responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n"},
		{Anthropic, "/messages", "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{Gemini, "/models/model:streamGenerateContent", "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":5,\"candidatesTokenCount\":2}}\n\n"},
		{Ollama, "/api/chat", "{\"message\":{\"role\":\"assistant\",\"content\":\"hello\"},\"done\":false}\n{\"done\":true,\"done_reason\":\"stop\",\"prompt_eval_count\":5,\"eval_count\":2}\n"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("path %s", r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				encoded, _ := json.Marshal(body)
				if !strings.Contains(string(encoded), "tool result") {
					t.Errorf("lost result: %s", encoded)
				}
				if tc.protocol == Anthropic && (r.Header.Get("x-api-key") != "key" || number(body["max_tokens"]) == 0) {
					t.Error("invalid Anthropic request")
				}
				if tc.protocol == Gemini && r.Header.Get("x-goog-api-key") != "key" {
					t.Error("invalid Gemini auth")
				}
				fmt.Fprint(w, tc.stream)
			}))
			defer srv.Close()
			settings := Settings{BaseURL: srv.URL, Model: "model", APIKey: "key", Protocol: tc.protocol}
			var shown strings.Builder
			response, err := settings.NewProvider().Complete(context.Background(), Request{System: "system", Messages: []Message{
				{Role: User, Text: "question"}, {Role: Assistant, Calls: []ToolCall{{ID: "call", Name: "read", Args: `{"path":"a.md"}`}}}, {Role: ToolRole, CallID: "call", Text: "tool result"},
			}}, func(d Delta) { shown.WriteString(d.Text) })
			if err != nil || response.Message.Text != "hello" || shown.String() != "hello" || response.FinishReason != "stop" {
				t.Fatalf("response %+v, shown %s, err %v", response, shown.String(), err)
			}
		})
	}
}

func TestChatReportsTruncationAndKeepsPartialOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"choices":[{"delta":{"content":"partial"},"finish_reason":"length"}]}`)
	}))
	defer srv.Close()
	res, err := (Settings{BaseURL: srv.URL, Model: "m"}).NewProvider().Complete(context.Background(), Request{}, func(Delta) {})
	if err == nil || res.FinishReason != "length" {
		t.Fatalf("truncation accepted: %+v %v", res, err)
	}
}

func TestNativeToolCallsAndSignedReasoningRoundTrip(t *testing.T) {
	for _, tc := range []struct{ protocol, stream string }{
		{Anthropic, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"consider\"}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"signed\"}}\n\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"native-call\",\"name\":\"read\",\"input\":{}}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"path\\\":\\\"a.md\\\"}\"}}\n\ndata: {\"type\":\"content_block_stop\",\"index\":1}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{Gemini, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"consider\",\"thought\":true},{\"functionCall\":{\"name\":\"read\",\"args\":{\"path\":\"a.md\"}},\"thoughtSignature\":\"signed\"}]},\"finishReason\":\"STOP\"}]}\n\n"},
		{Responses, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"reasoning\",\"id\":\"r\",\"encrypted_content\":\"signed\",\"summary\":[]},{\"type\":\"function_call\",\"call_id\":\"native-call\",\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"a.md\\\"}\"}]}}\n\n"},
		{Ollama, "{\"message\":{\"role\":\"assistant\",\"thinking\":\"consider\",\"tool_calls\":[{\"function\":{\"name\":\"read\",\"arguments\":{\"path\":\"a.md\"}}}]},\"done\":true,\"done_reason\":\"stop\"}\n"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.stream) }))
			defer srv.Close()
			s := Settings{BaseURL: srv.URL, Model: "m", Protocol: tc.protocol}
			res, err := s.NewProvider().Complete(context.Background(), Request{}, func(Delta) {})
			if err != nil || len(res.Message.Calls) != 1 || res.Message.Calls[0].Name != "read" || res.Message.Calls[0].Args != `{"path":"a.md"}` || res.FinishReason != "tool_calls" {
				t.Fatalf("native calls %+v %v", res, err)
			}
			request := Request{Messages: []Message{{Role: User, Text: "q"}, res.Message, {Role: ToolRole, CallID: res.Message.Calls[0].ID, Text: "result"}}}
			body, _, err := (&nativeProvider{settings: s}).body(request)
			encoded, _ := json.Marshal(body)
			if err != nil || tc.protocol != Ollama && !strings.Contains(string(encoded), "signed") {
				t.Fatalf("signed history lost %s %v", encoded, err)
			}
			if tc.protocol == Gemini && !strings.Contains(string(encoded), "thoughtSignature") {
				t.Fatalf("Gemini signed function-call part lost: %s", encoded)
			}
			neutral := NeutralHistory(request.Messages)
			for _, m := range neutral {
				if m.Source != "" || len(m.Native) > 0 || m.Reasoning != "" || len(m.Calls) > 0 || m.Role == ToolRole {
					t.Fatal("provider-specific payload survived switching")
				}
			}
		})
	}
}

func TestNativeCancellationAndIncompleteResponses(t *testing.T) {
	for _, protocol := range []string{Responses, Anthropic, Gemini, Ollama} {
		t.Run(protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "") }))
			defer srv.Close()
			s := Settings{BaseURL: srv.URL, Model: "m", Protocol: protocol}
			if _, err := s.NewProvider().Complete(context.Background(), Request{}, func(Delta) {}); err == nil {
				t.Fatal("missing completion accepted")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := s.NewProvider().Complete(ctx, Request{}, func(Delta) {}); err == nil {
				t.Fatal("cancelled request accepted")
			}
		})
	}
}

func TestChatCompletionsEncodesMultimodalPartsAndAllowsTextWithImageCatalog(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	settings := Settings{
		BaseURL:      srv.URL,
		Model:        "m",
		Protocol:     Chat,
		Capabilities: Capabilities{Input: []string{"image", "pdf"}},
	}
	res, err := settings.NewProvider().Complete(context.Background(), Request{
		Messages: []Message{{
			Role: User,
			Text: "请分析这些内容",
			Parts: []ContentPart{
				{Type: "text", Text: "文档内容"},
				{Type: "image", Name: "pic.png", MIME: "image/png", Data: "data:image/png;base64,AAAA"},
				{Type: "file", Name: "doc.pdf", MIME: "application/pdf", Data: "data:application/pdf;base64,JVBERg=="},
			},
		}},
	}, nil)
	if err != nil || res.Message.Text != "ok" {
		t.Fatalf("complete failed: %+v %v", res, err)
	}
	msgs, _ := seen["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %+v", msgs)
	}
	content, _ := object(msgs[0])["content"].([]any)
	if len(content) != 4 {
		t.Fatalf("expected 4 content parts, got %+v", content)
	}
	if object(content[1])["type"] != "text" || object(content[2])["type"] != "image_url" || object(content[3])["type"] != "file" {
		t.Fatalf("unexpected content types: %+v", content)
	}
	if object(object(content[3])["file"])["filename"] != "doc.pdf" {
		t.Fatalf("missing filename in file part: %+v", content[3])
	}
}

func TestRequiredMaxOutputRespectsModelCapabilities(t *testing.T) {
	if got := requiredMaxOutput(Capabilities{MaxOutput: 64000}, Parameters{}); got != 64000 {
		t.Fatalf("expected provider MaxOutput 64000, got %d", got)
	}
	if got := requiredMaxOutput(Capabilities{MaxOutput: 64000}, Parameters{MaxOutput: 12000}); got != 12000 {
		t.Fatalf("expected explicit override 12000, got %d", got)
	}
	if got := requiredMaxOutput(Capabilities{}, Parameters{}); got < 16384 {
		t.Fatalf("expected safe unknown fallback >= 16384, got %d", got)
	}
	if got := requiredMaxOutput(Capabilities{}, Parameters{ThinkingBudget: 20000}); got <= 20000 {
		t.Fatalf("expected fallback above thinking budget 20000, got %d", got)
	}
}

func TestTruncatedToolUseReportsOutputLimitReached(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call_1","name":"bob_eval","input":{}}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"script\":\"part = box(1,1,1"}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":4096}}`,
		`data: {"type":"message_stop"}`,
	}, "\n\n") + "\n\n"
	var gotMaxTokens int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotMaxTokens = number(body["max_tokens"])
		fmt.Fprint(w, stream)
	}))
	defer srv.Close()
	s := Settings{
		BaseURL:      srv.URL,
		Model:        "m",
		APIKey:       "k",
		Protocol:     Anthropic,
		Capabilities: Capabilities{MaxOutput: 32000},
	}
	res, err := s.NewProvider().Complete(context.Background(), Request{Messages: []Message{{Role: User, Text: "model"}}}, nil)
	if gotMaxTokens != 32000 {
		t.Fatalf("expected max_tokens=32000 from Capabilities, got %d", gotMaxTokens)
	}
	if !errors.Is(err, ErrIncomplete) || res.FinishReason != "length" {
		t.Fatalf("expected ErrIncomplete length, got finish=%q err=%v", res.FinishReason, err)
	}
}

type delayedStreamTransport struct {
	chunks []struct {
		delay time.Duration
		line  string
	}
}

func (tr delayedStreamTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	reader, writer := io.Pipe()
	go func() {
		defer writer.Close()
		for _, ch := range tr.chunks {
			select {
			case <-request.Context().Done():
				return
			case <-time.After(ch.delay):
				_, _ = fmt.Fprintln(writer, ch.line)
				_, _ = fmt.Fprintln(writer)
			}
		}
	}()
	return &http.Response{StatusCode: http.StatusOK, Body: reader, Request: request}, nil
}

func TestStreamingProtocolsOutlive120sAndHonorIdleLimit(t *testing.T) {
	defaultClient := streamingHTTPClient(nil)
	if defaultClient.Timeout != 0 {
		t.Fatalf("default streaming HTTP client must not impose wall-clock timeout, got %v", defaultClient.Timeout)
	}
	if tr, ok := defaultClient.Transport.(*http.Transport); !ok || tr.ResponseHeaderTimeout != streamIdleLimit {
		t.Fatalf("default streaming transport must set ResponseHeaderTimeout=%v, got %#v", streamIdleLimit, defaultClient.Transport)
	}
	// Even if a caller passes an http.Client with a wall-clock Timeout, streaming
	// must strip it so active generations are guarded only by context & idle watchdog.
	if stripped := streamingHTTPClient(&http.Client{Timeout: 30 * time.Second}); stripped.Timeout != 0 {
		t.Fatalf("streamingHTTPClient kept wall-clock Timeout=%v", stripped.Timeout)
	}

	protocols := []struct {
		name     string
		protocol string
		chunks   []struct {
			delay time.Duration
			line  string
		}
		wantText string
		wantIdle error
	}{
		{
			name:     "openai-responses",
			protocol: Responses,
			chunks: []struct {
				delay time.Duration
				line  string
			}{
				{15 * time.Second, `data: {"type":"response.reasoning_summary_text.delta","delta":"Validating script"}`},
				{6 * time.Minute, `data: {"type":"response.output_text.delta","delta":"done"}`},
				{6 * time.Minute, `data: {"type":"response.completed","response":{"status":"completed"}}`},
			},
			wantText: "done",
			wantIdle: ErrStreamIdle,
		},
		{
			name:     "anthropic",
			protocol: Anthropic,
			chunks: []struct {
				delay time.Duration
				line  string
			}{
				{15 * time.Second, `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
				{6 * time.Minute, `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"done"}}`},
				{6 * time.Minute, `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}`},
				{time.Second, `data: {"type":"message_stop"}`},
			},
			wantText: "done",
			wantIdle: ErrStreamIdle,
		},
		{
			name:     "ollama",
			protocol: Ollama,
			chunks: []struct {
				delay time.Duration
				line  string
			}{
				{6 * time.Minute, `{"message":{"content":"do"},"done":false}`},
				{6 * time.Minute, `{"message":{"content":"ne"},"done":true,"done_reason":"stop"}`},
			},
			wantText: "done",
			wantIdle: ErrStreamIdle,
		},
		{
			name:     "openai-chat",
			protocol: Chat,
			chunks: []struct {
				delay time.Duration
				line  string
			}{
				{15 * time.Second, `data: {"choices":[{"delta":{"reasoning_content":"thinking"}}]}`},
				{6 * time.Minute, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`},
				{6 * time.Minute, `data: [DONE]`},
			},
			wantText: "done",
			wantIdle: ErrStreamIdle,
		},
	}

	for _, tc := range protocols {
		t.Run(tc.name+"/active-stream-outlives-120s-and-idle-limit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				settings := Settings{
					BaseURL:  "https://example.invalid",
					Protocol: tc.protocol,
					Model:    "test",
					Client:   &http.Client{Timeout: 30 * time.Second, Transport: delayedStreamTransport{chunks: tc.chunks}},
				}
				res, err := settings.NewProvider().Complete(context.Background(), Request{}, nil)
				if err != nil || res.Message.Text != tc.wantText {
					t.Fatalf("%s active stream failed: res=%+v err=%v", tc.name, res, err)
				}
			})
		})
		t.Run(tc.name+"/silent-service-hits-idle-limit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := &http.Client{Transport: webResponse(func(writer http.ResponseWriter, request *http.Request) {
					select {
					case <-request.Context().Done():
					case <-time.After(streamIdleLimit + time.Minute):
					}
				})}
				settings := Settings{
					BaseURL:  "https://example.invalid",
					Protocol: tc.protocol,
					Model:    "test",
					Client:   client,
				}
				_, err := settings.NewProvider().Complete(context.Background(), Request{}, nil)
				if !errors.Is(err, tc.wantIdle) || Retryable(err) {
					t.Fatalf("%s silent stream got err=%v, want %v (non-retryable)", tc.name, err, tc.wantIdle)
				}
			})
		})
	}
}
