package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ChatCompletions is a service speaking OpenAI's Chat Completions format,
// which most model services offer (DeepSeek, Qwen, Kimi, GLM, OpenRouter,
// Ollama…): POST {BaseURL}/chat/completions, the reply streamed as
// server-sent events.
type ChatCompletions struct {
	Session string
	// BaseURL is the service's API root, as "https://api.openai.com/v1".
	BaseURL string
	Model   string
	APIKey  string
	Client  *http.Client
	// ReplayReasoning sends every assistant message's reasoning back as
	// reasoning_content, which DeepSeek's thinking models require when
	// tools are offered (a 400 otherwise). Other services may refuse the
	// field, so it is off by default.
	ReplayReasoning bool
	Parameters      Parameters
	Capabilities    Capabilities
	Vendor          string
}

func (c *ChatCompletions) WithoutReasoning() Provider {
	if c == nil || (c.Parameters.Reasoning == "" && c.Parameters.ThinkingBudget == 0) {
		return nil
	}
	cp := *c
	cp.Parameters.Reasoning = ""
	cp.Parameters.ThinkingBudget = 0
	return &cp
}

type chatMessage struct {
	Role             string         `json:"role"`
	Content          *string        `json:"content"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
}

type chatToolCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools,omitempty"`
	Stream   bool          `json:"stream"`
}

type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content          string         `json:"content"`
			ReasoningContent string         `json:"reasoning_content"`
			ToolCalls        []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func text(s string) *string { return &s }

// body is the request in the service's format.
func (c *ChatCompletions) body(req Request) chatRequest {
	out := chatRequest{Model: c.Model, Stream: true}
	if req.System != "" {
		out.Messages = append(out.Messages, chatMessage{Role: "system", Content: text(req.System)})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case User:
			out.Messages = append(out.Messages, chatMessage{Role: "user", Content: text(m.Text)})
		case ToolRole:
			out.Messages = append(out.Messages, chatMessage{Role: "tool", Content: text(m.Text), ToolCallID: m.CallID})
		case Assistant:
			cm := chatMessage{Role: "assistant"}
			if m.Text != "" || len(m.Calls) == 0 {
				cm.Content = text(m.Text)
			}
			if c.ReplayReasoning {
				cm.ReasoningContent = m.Reasoning
			}
			for _, call := range m.Calls {
				tc := chatToolCall{ID: call.ID, Type: "function"}
				tc.Function.Name, tc.Function.Arguments = call.Name, call.Args
				cm.ToolCalls = append(cm.ToolCalls, tc)
			}
			out.Messages = append(out.Messages, cm)
		}
	}
	for _, t := range req.Tools {
		ct := chatTool{Type: "function"}
		ct.Function.Name, ct.Function.Description, ct.Function.Parameters = t.Name, t.Description, t.Parameters
		out.Tools = append(out.Tools, ct)
	}
	return out
}

// Complete sends the request and reads the streamed reply.
func (c *ChatCompletions) Complete(ctx context.Context, req Request, onDelta func(Delta)) (Response, error) {
	if onDelta == nil {
		onDelta = func(Delta) {}
	}
	if err := validateParameters(c.Parameters, c.Capabilities, req); err != nil {
		return Response{}, err
	}
	payload, err := json.Marshal(c.body(req))
	if err != nil {
		return Response{}, err
	}
	var body map[string]any
	if err = json.Unmarshal(payload, &body); err != nil {
		return Response{}, err
	}
	if c.Parameters.MaxOutput > 0 {
		key := "max_tokens"
		if c.Vendor == "openai" || strings.Contains(c.BaseURL, "api.openai.com") {
			key = "max_completion_tokens"
		}
		body[key] = c.Parameters.MaxOutput
	}
	if c.Parameters.Temperature != nil {
		body["temperature"] = *c.Parameters.Temperature
	}
	if c.Parameters.Reasoning != "" {
		effort := c.Parameters.Reasoning
		switch c.Vendor {
		case "deepseek":
			if effort == "off" {
				body["thinking"] = map[string]any{"type": "disabled"}
			} else {
				body["thinking"] = map[string]any{"type": "enabled"}
				body["reasoning_effort"] = effort
			}
		case "openrouter":
			if effort == "off" {
				body["reasoning"] = map[string]any{"enabled": false}
			} else if c.Parameters.ThinkingBudget > 0 {
				body["reasoning"] = map[string]any{"max_tokens": c.Parameters.ThinkingBudget}
			} else {
				body["reasoning"] = map[string]any{"effort": effort}
			}
		default:
			if effort == "off" {
				effort = "none"
			}
			body["reasoning_effort"] = effort
		}
	}
	// Attachment content uses the provider's multipart message shape without
	// changing the plain-text wire type used by existing conversations.
	if messages, ok := body["messages"].([]any); ok {
		offset := 0
		if req.System != "" {
			offset = 1
		}
		for i, m := range req.Messages {
			if len(m.Parts) == 0 {
				continue
			}
			var parts []any
			if m.Text != "" {
				parts = append(parts, map[string]any{"type": "text", "text": m.Text})
			}
			for _, p := range m.Parts {
				switch p.Type {
				case "text":
					parts = append(parts, map[string]any{"type": "text", "text": p.Text})
				case "image":
					parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": p.Data}})
				case "file":
					parts = append(parts, map[string]any{"type": "file", "file": map[string]any{"filename": p.Name, "file_data": p.Data}})
				case "audio":
					mime, data, err := dataPart(p)
					if err != nil {
						return Response{}, err
					}
					format := ""
					switch mime {
					case "audio/wav", "audio/x-wav", "audio/vnd.wave":
						format = "wav"
					case "audio/mpeg":
						format = "mp3"
					}
					if format == "" {
						return Response{}, errors.New("audio input requires WAV or MP3")
					}
					parts = append(parts, map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": data, "format": format}})
				default:
					return Response{}, fmt.Errorf("Chat Completions cannot send attachment type %q", p.Type)
				}
			}
			if i+offset < len(messages) {
				object(messages[i+offset])["content"] = parts
			}
		}
	}
	applyGatewayChatCacheControl(body, c.Vendor, c.BaseURL, c.Model)
	payload, err = json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/chat/completions"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	applyOpenCodeHeaders(hr, c.Session)
	if c.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	var response Response
	var gotResponse bool
	err = doStreamRequest(ctx, c.Client, hr, func(streamCtx context.Context, res *http.Response, streamBody io.Reader) error {
		gotResponse = true
		if res.StatusCode != http.StatusOK {
			return apiError(res, c.APIKey)
		}
		var readErr error
		response, readErr = readChatStream(streamCtx, streamBody, onDelta)
		return readErr
	})
	if err != nil {
		if errors.Is(err, ErrStreamIdle) {
			return response, ErrStreamIdle
		}
		if ctx.Err() != nil {
			return response, ctx.Err()
		}
		if !gotResponse {
			return Response{}, fmt.Errorf("cannot reach the model service: %w", err)
		}
		return response, err
	}
	if err == nil {
		err = completionError(response.FinishReason)
	}
	return response, err
}

// apiError reads a refusal's message from its body, in OpenAI's
// {"error": {"message": …}} or as plain text.
func apiError(res *http.Response, secrets ...string) error {
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var body struct {
		Error  json.RawMessage `json:"error"`
		Detail string          `json:"detail"`
	}
	out := &APIError{
		Status:     res.StatusCode,
		RequestID:  res.Header.Get("x-request-id"),
		Shape:      "text",
		RetryAfter: ParseRetryAfter(res.Header, time.Now()),
	}
	msg := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &body) == nil && len(body.Error) > 0 {
		var e struct {
			Message string          `json:"message"`
			Code    json.RawMessage `json:"code"`
			Details json.RawMessage `json:"details"`
			Status  string          `json:"status"`
			Param   string          `json:"param"`
		}
		var s string
		if json.Unmarshal(body.Error, &e) == nil && e.Message != "" {
			msg = e.Message
			code := ""
			if len(e.Code) > 0 {
				if json.Unmarshal(e.Code, &code) != nil {
					code = strings.TrimSpace(string(e.Code))
				}
			}
			if code == "" || (e.Status != "" && code == strconv.Itoa(res.StatusCode)) {
				if e.Status != "" {
					code = e.Status
				}
			}
			var details struct {
				Code string `json:"error_code"`
			}
			if res.StatusCode == http.StatusTooManyRequests && json.Unmarshal(e.Details, &details) == nil {
				switch details.Code {
				case "contract_spend_limit_reached", "enforced_spend_limit_reached":
					code = details.Code
				}
			}
			out.Code, out.Param, out.Shape = code, e.Param, "error"
		} else if json.Unmarshal(body.Error, &s) == nil {
			msg = s
		}
	} else if body.Detail != "" {
		msg, out.Shape = body.Detail, "detail"
	}
	out.Message = msg
	redactAPIError(out, secrets...)
	return out
}

// Error metadata is just as untrusted as the message. Redact before any part
// can be displayed, persisted in conversation history or included in a report.
func redactAPIError(e *APIError, secrets ...string) {
	for _, field := range []*string{&e.Message, &e.Code, &e.Param, &e.RequestID} {
		for _, secret := range secrets {
			if secret != "" {
				*field = strings.ReplaceAll(*field, secret, "[redacted]")
			}
		}
		if len(*field) > 500 {
			*field = truncateUTF8(*field, 500) + "…"
		}
	}
}

// readChatStream assembles the reply from its events: text and reasoning
// as they come, tool calls from the pieces of their arguments, by index.
func readChatStream(ctx context.Context, r io.Reader, onDelta func(Delta)) (Response, error) {
	var resp Response
	var content, reasoning strings.Builder
	calls := map[int]*ToolCall{}
	finished := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			finished = true
			if resp.FinishReason == "" {
				resp.FinishReason = "unknown"
			}
			break
		}
		var chunk chatChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue // a keep-alive or a field this reader does not know
		}
		if chunk.Error != nil {
			return Response{}, &APIError{Status: 500, Message: chunk.Error.Message}
		}
		if chunk.Usage != nil {
			cached := chunk.Usage.PromptCacheHitTokens
			if chunk.Usage.PromptTokensDetails != nil && chunk.Usage.PromptTokensDetails.CachedTokens > 0 {
				cached = chunk.Usage.PromptTokensDetails.CachedTokens
			}
			resp.Usage = Usage{
				Input:       chunk.Usage.PromptTokens,
				CachedInput: cached,
				Output:      chunk.Usage.CompletionTokens,
			}
		}
		for _, ch := range chunk.Choices {
			d := ch.Delta
			if d.ReasoningContent != "" {
				reasoning.WriteString(d.ReasoningContent)
			}
			if d.Content != "" {
				content.WriteString(d.Content)
			}
			if d.Content != "" || d.ReasoningContent != "" {
				onDelta(Delta{Text: d.Content, Reasoning: d.ReasoningContent})
			}
			for _, tc := range d.ToolCalls {
				i := len(calls)
				if tc.Index != nil {
					i = *tc.Index
				} else if tc.ID == "" && tc.Function.Name == "" && len(calls) > 0 {
					i = len(calls) - 1
				}
				call := calls[i]
				if call == nil {
					call = &ToolCall{}
					calls[i] = call
				}
				if tc.ID != "" {
					call.ID = tc.ID
				}
				if tc.Function.Name != "" {
					call.Name = tc.Function.Name
				}
				call.Args += tc.Function.Arguments
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finished = true
				resp.FinishReason = *ch.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, fmt.Errorf("%w: %v", ErrStreamCut, err)
	}
	if !finished {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, ErrStreamCut
	}
	resp.Message = Message{Role: Assistant, Text: content.String(), Reasoning: reasoning.String()}
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for n, i := range idx {
		c := *calls[i]
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d", n)
		}
		resp.Message.Calls = append(resp.Message.Calls, c)
	}
	return resp, nil
}

// Models lists the service's models, GET {BaseURL}/models in OpenAI's
// format ({"data": [{"id": …}]}), which the services speaking Chat
// Completions offer too; sorted by name, without repeats.
func (c *ChatCompletions) Models(ctx context.Context) ([]string, error) {
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/models"
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(hr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("cannot reach the model service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, apiError(res, c.APIKey)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("the model list is not in the expected format: %w", err)
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range body.Data {
		id := strings.TrimSpace(m.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}
