// Package agent answers questions about a space's documents the way a
// coding agent explores a repository: the model is given tools to list,
// search and read the documents (package spacefs), calls them as it sees
// fit, step after step, and answers citing the lines it read. There is no
// embedding or vector index; recall comes from the model choosing what to
// search for and reading on from what it finds.
//
// The package holds a provider-neutral conversation (Message), the loop
// that runs a model's tool calls (Agent.Run), and adapters to the wire
// formats of model services (ChatCompletions). It does not depend on the
// window: events go out through a callback the app forwards to the main
// thread.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Role is who said a message.
type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
	// ToolRole carries one tool call's result back to the model.
	ToolRole Role = "tool"
)

// ToolCall is a model's request to run a tool, Args its JSON arguments.
type ToolCall struct {
	ID   string
	Name string
	Args string
}

// Message is one turn of a conversation, in no provider's format.
type Message struct {
	Role Role
	Text string
	// Reasoning is what a thinking model sent as its reasoning, kept for
	// providers that want it back with the calls it led to.
	Reasoning string
	// Calls are an assistant message's tool calls.
	Calls []ToolCall
	// CallID is the call a tool message answers.
	CallID string
	// IsError marks a tool message whose call failed.
	IsError bool
	// Parts carries user attachments; Native preserves signed thinking/tool
	// records only for the exact service/model that produced them.
	Parts  []ContentPart
	Native json.RawMessage
	Source string
}

type ContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Data string `json:"data,omitempty"`
	MIME string `json:"mime,omitempty"`
	Name string `json:"name,omitempty"`
}

// ToolSpec describes a tool to the model; Parameters is a JSON schema.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Request is one step's input to a model.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
}

// Delta is a piece of a streamed reply.
type Delta struct {
	Text, Reasoning string
}

// Usage is what a step cost, when the provider says.
type Usage struct {
	Input       int `json:"input,omitempty"`
	CachedInput int `json:"cachedInput,omitempty"`
	CacheWrite  int `json:"cacheWrite,omitempty"`
	Output      int `json:"output,omitempty"`
}

// Response is a step's complete reply.
type Response struct {
	Message      Message
	Usage        Usage
	FinishReason string
}

// Provider is a model service. Complete streams the reply's text through
// onDelta as it comes and returns the whole reply; it stops when ctx is
// done.
type Provider interface {
	Complete(ctx context.Context, req Request, onDelta func(Delta)) (Response, error)
}

// Tool is a tool the model may call. Run returns the text the model reads;
// an error is told to the model as the result, so it can try again.
type Tool struct {
	Spec ToolSpec
	Run  func(ctx context.Context, args json.RawMessage) (string, error)
	// Mutates orders a file mutation after earlier calls in the same model
	// response. Independent read-only discovery still runs in parallel.
	Mutates bool
}

// EventKind is what happened during a run.
type EventKind int

const (
	// TextDelta and ReasoningDelta are streamed text of the reply.
	TextDelta EventKind = iota
	ReasoningDelta
	// ToolStart and ToolDone frame one tool call.
	ToolStart
	ToolDone
	// StepDone ends a model step; Message is the step's message.
	StepDone
	// Retrying reports a failed request about to be sent again.
	Retrying
	// Compacting and Compacted frame automatic or overflow context summarization.
	Compacting
	Compacted
	// ContextPruned reports that the model folded older tool outputs via prune_context.
	ContextPruned
	// Recovered reports automatic repair of dangling tool pairs, reasoning, images, or failed pruning.
	Recovered
)

// Event is something the user may be shown while the agent works.
type Event struct {
	Kind         EventKind
	Text         string
	Call         ToolCall
	Result       string
	IsError      bool
	Message      Message
	Usage        Usage
	FinishReason string
	Context      *ContextChange
}

// Defaults of an Agent's budgets.
const (
	DefaultMaxSteps = 16
	// EditMaxSteps lets a turn that may edit files read, search and edit
	// through a whole request instead of stopping with a progress report.
	EditMaxSteps = 100
	// DefaultContextChars is how much text the conversation may hold
	// before older tool results are dropped from it; about 100k tokens of
	// Chinese, within every current model's window.
	DefaultContextChars = 120_000
	maxToolResult       = 30_000
)

// Agent runs a conversation's next turn.
type Agent struct {
	Provider Provider
	System   string
	Tools    []Tool
	// MaxSteps is how many model steps one turn may take, tool calls
	// between them; the last step is asked to answer without tools.
	MaxSteps       int
	stopAfterTools func() bool
	// ContextChars bounds the conversation sent each step.
	ContextChars int
	// ContextWindow is the model's context limit in tokens when known.
	ContextWindow int
	// Compaction configures optional automatic summarization before threshold.
	// Overflow fallback compaction remains active when SelfHeal is true.
	Compaction CompactionConfig
	// EnablePruneTool exposes the controlled prune_context tool to the model.
	EnablePruneTool bool
	// SelfHeal enables overflow compaction, unpaired tool repair, and
	// cross-model reasoning/image stripping on API rejection.
	SelfHeal bool
	// EmptyRetries retries completed responses that contain neither text nor tool calls.
	EmptyRetries int
	// Retries is how many times a failed request is sent again when the
	// service says it may be (rate limits, overload, a dropped stream).
	Retries int
	// Wait waits before a retry; tests replace it so they never sleep.
	Wait func(ctx context.Context, attempt int) error
}

// RunResult returns the incremental messages and final session state of RunSession.
type RunResult struct {
	Added             []Message
	History           []Message
	Replaced          bool
	Usage             Usage
	LastContextTokens int
	Steps             int
}

// Run continues the conversation (history ends with the user's message)
// until the model answers without calling tools, and returns the messages
// it added. Events are delivered one at a time, in order. A cancelled ctx
// stops it with ctx's error and the messages added so far.
func (a *Agent) Run(ctx context.Context, history []Message, emit func(Event)) ([]Message, error) {
	res, err := a.RunSession(ctx, history, emit)
	return res.Added, err
}

// RunSession runs the conversation turn while supporting automatic compaction,
// overflow fallback, controlled context pruning, and protocol self-healing.
func (a *Agent) RunSession(ctx context.Context, history []Message, emit func(Event)) (RunResult, error) {
	if emit == nil {
		emit = func(Event) {}
	}
	var mu sync.Mutex
	send := func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		emit(e)
	}
	maxSteps := a.MaxSteps
	if maxSteps <= 0 {
		maxSteps = DefaultMaxSteps
	}
	active := cloneMessages(history)
	var lastGood []Message
	prunedPending := false
	replaced := false
	if a.SelfHeal {
		if n := RepairToolPairs(&active); n > 0 {
			replaced = true
			send(Event{Kind: Recovered, Text: "repaired_tool_pairs"})
		}
	}

	toolsList := make([]Tool, 0, len(a.Tools)+1)
	toolsList = append(toolsList, a.Tools...)
	specs := make([]ToolSpec, 0, len(toolsList)+1)
	for _, t := range toolsList {
		specs = append(specs, t.Spec)
	}
	lastContextTokens := EstimateTokens(a.System, specs, active)
	if a.EnablePruneTool {
		specs = append(specs, PruneToolSpec())
		pc := &pruneController{
			system:            a.System,
			specs:             specs,
			active:            &active,
			lastGood:          &lastGood,
			prunedPending:     &prunedPending,
			replaced:          &replaced,
			lastContextTokens: &lastContextTokens,
			send:              send,
		}
		toolsList = append(toolsList, pc.tool())
		lastContextTokens = EstimateTokens(a.System, specs, active)
	}
	byName := make(map[string]Tool, len(toolsList))
	for _, t := range toolsList {
		byName[t.Spec.Name] = t
	}

	var res RunResult
	overflowCompacted := false
	pairsRepaired := false
	reasoningStripped := false
	imagesStripped := false
	emptyRetries := 0

	for step := 1; ; {
		if a.Compaction.Enabled && !overflowCompacted {
			th := CompactionThreshold(a.ContextWindow, a.Compaction)
			if th > 0 && lastContextTokens >= th {
				send(Event{Kind: Compacting, Text: "threshold"})
				if compacted, change, cerr := CompactHistory(ctx, a.Provider, a.System, specs, active, a.Compaction, false); cerr == nil && change != nil {
					active = compacted
					replaced = true
					lastContextTokens = change.TokensAfter
					send(Event{Kind: Compacted, Text: "threshold", Context: change})
				}
			}
		}

		req := Request{System: a.System, Messages: a.fit(cloneMessages(active)), Tools: specs}
		if step >= maxSteps {
			// Out of steps: answer with what was found.
			req.Tools = nil
			req.Messages = append(req.Messages, Message{Role: User, Text: "[You have used all your tool calls for this question. Answer now from what you have read, and say what you could not check.]"})
		}

		resp, err := a.complete(ctx, req, send)
		if err != nil {
			if ctx.Err() == nil {
				if prunedPending && len(lastGood) > 0 && isBadRequest(err) {
					if len(active) >= len(lastGood) {
						copy(active[:len(lastGood)], lastGood)
					} else {
						active = cloneMessages(lastGood)
					}
					prunedPending = false
					lastContextTokens = EstimateTokens(a.System, specs, active)
					send(Event{Kind: Recovered, Text: "reverted_prune"})
					continue
				}
				if a.SelfHeal {
					if !overflowCompacted && IsContextOverflow(err) {
						send(Event{Kind: Compacting, Text: "overflow"})
						if compacted, change, cerr := CompactHistory(ctx, a.Provider, a.System, specs, active, a.Compaction, true); cerr == nil && change != nil {
							active = compacted
							replaced = true
							overflowCompacted = true
							lastContextTokens = change.TokensAfter
							send(Event{Kind: Compacted, Text: "overflow", Context: change})
							continue
						}
					}
					if !pairsRepaired && IsUnpairedToolError(err) && RepairToolPairs(&active) > 0 {
						pairsRepaired = true
						replaced = true
						send(Event{Kind: Recovered, Text: "repaired_tool_pairs"})
						continue
					}
					if !reasoningStripped && IsReasoningRejectedError(err) && StripReasoning(&active) > 0 {
						reasoningStripped = true
						replaced = true
						send(Event{Kind: Recovered, Text: "stripped_reasoning"})
						continue
					}
					if !imagesStripped && IsImageRejectedError(err) && StripImages(&active) > 0 {
						imagesStripped = true
						replaced = true
						send(Event{Kind: Recovered, Text: "stripped_images"})
						continue
					}
				}
			}
			res.History = active
			res.Replaced = replaced
			res.LastContextTokens = lastContextTokens
			return res, err
		}

		prunedPending = false
		overflowCompacted = false
		res.Usage.Input += resp.Usage.Input
		res.Usage.CachedInput += resp.Usage.CachedInput
		res.Usage.CacheWrite += resp.Usage.CacheWrite
		res.Usage.Output += resp.Usage.Output
		if resp.Usage.Input > 0 {
			lastContextTokens = resp.Usage.Input
		} else {
			lastContextTokens = EstimateTokens(a.System, specs, active)
		}

		msg := resp.Message
		msg.Role = Assistant
		if len(msg.Calls) == 0 && strings.TrimSpace(msg.Text) == "" && resp.FinishReason != "length" && a.EmptyRetries > 0 {
			if emptyRetries < a.EmptyRetries {
				emptyRetries++
				send(Event{Kind: Retrying, Text: ErrEmptyReply.Error()})
				if werr := a.waitRetry(ctx, emptyRetries-1, 200*time.Millisecond); werr != nil {
					res.History = active
					res.Replaced = replaced
					res.LastContextTokens = lastContextTokens
					return res, werr
				}
				continue
			}
			res.History = active
			res.Replaced = replaced
			res.LastContextTokens = lastContextTokens
			return res, ErrEmptyReply
		}

		emptyRetries = 0
		res.Steps++
		active = append(active, msg)
		res.Added = append(res.Added, msg)
		send(Event{Kind: StepDone, Message: msg, Usage: resp.Usage, FinishReason: resp.FinishReason})
		if len(msg.Calls) == 0 {
			res.History = active
			res.Replaced = replaced
			res.LastContextTokens = lastContextTokens
			return res, nil
		}
		if step >= maxSteps {
			res.History = active
			res.Replaced = replaced
			res.LastContextTokens = lastContextTokens
			return res, fmt.Errorf("tool step limit reached: %w", ErrIncomplete)
		}

		results := make([]Message, len(msg.Calls))
		var wg sync.WaitGroup
		for i, call := range msg.Calls {
			run := func() {
				send(Event{Kind: ToolStart, Call: call})
				out, err := runTool(ctx, byName, call)
				resMsg := Message{Role: ToolRole, CallID: call.ID, Text: out}
				if err != nil {
					resMsg.Text, resMsg.IsError = "Error: "+err.Error(), true
				} else if a.EnablePruneTool && call.Name != ToolPruneContext && a.ContextWindow > 0 && lastContextTokens*2 >= a.ContextWindow {
					pct := min(100, (lastContextTokens*100)/a.ContextWindow)
					resMsg.Text += fmt.Sprintf("\n[context: %s / %s tokens (%d%%)]", formatMeterTokens(lastContextTokens), formatMeterTokens(a.ContextWindow), pct)
				}
				results[i] = resMsg
				send(Event{Kind: ToolDone, Call: call, Result: resMsg.Text, IsError: resMsg.IsError})
			}
			if byName[call.Name].Mutates {
				wg.Wait()
				run()
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				run()
			}()
		}
		wg.Wait()
		active = append(active, results...)
		res.Added = append(res.Added, results...)
		if err := ctx.Err(); err != nil || a.stopAfterTools != nil && a.stopAfterTools() {
			res.History = active
			res.Replaced = replaced
			res.LastContextTokens = lastContextTokens
			return res, err
		}
		step++
	}
}

func isBadRequest(err error) bool {
	var api *APIError
	return errors.As(err, &api) && (api.Status == 400 || api.Status == 422)
}

func (a *Agent) waitRetry(ctx context.Context, attempt int, d time.Duration) error {
	if a.Wait != nil {
		return a.Wait(ctx, attempt)
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func formatMeterTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func runTool(ctx context.Context, tools map[string]Tool, call ToolCall) (string, error) {
	t, ok := tools[call.Name]
	if !ok {
		return "", fmt.Errorf("there is no tool named %q", call.Name)
	}
	args := json.RawMessage(strings.TrimSpace(call.Args))
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if !json.Valid(args) {
		return "", fmt.Errorf("the arguments are not valid JSON: %s", call.Args)
	}
	out, err := t.Run(ctx, args)
	if err != nil {
		return "", err
	}
	if len(out) > maxToolResult {
		out = truncateUTF8(out, maxToolResult) + "\n(result cut; ask for less)"
	}
	return out, nil
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

// complete sends one step, again when it fails in a way worth retrying
// and nothing of the reply was shown yet.
func (a *Agent) complete(ctx context.Context, req Request, send func(Event)) (Response, error) {
	for attempt := 0; ; attempt++ {
		streamed := false
		resp, err := a.Provider.Complete(ctx, req, func(d Delta) {
			if d.Reasoning != "" {
				streamed = true
				send(Event{Kind: ReasoningDelta, Text: d.Reasoning})
			}
			if d.Text != "" {
				streamed = true
				send(Event{Kind: TextDelta, Text: d.Text})
			}
		})
		if err == nil {
			return resp, nil
		}
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		if streamed || attempt >= a.Retries || !Retryable(err) {
			return Response{}, err
		}
		send(Event{Kind: Retrying, Text: err.Error()})
		wait := a.Wait
		if wait == nil {
			wait = backoff
		}
		if err := wait(ctx, attempt); err != nil {
			return Response{}, err
		}
	}
}

func backoff(ctx context.Context, attempt int) error {
	select {
	case <-time.After(time.Duration(1<<attempt) * time.Second):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// fit drops the text of the oldest tool results while the conversation is
// longer than the budget, keeping the latest turn's results whole as long
// as it can: the model can read again what it needs.
func (a *Agent) fit(msgs []Message) []Message {
	budget := a.ContextChars
	if budget <= 0 {
		budget = DefaultContextChars
	}
	size := len(a.System)
	for _, m := range msgs {
		size += len(m.Text) + len(m.Reasoning)
		for _, c := range m.Calls {
			size += len(c.Args)
		}
	}
	for i := range msgs {
		if size <= budget {
			break
		}
		if msgs[i].Role != ToolRole || strings.HasPrefix(msgs[i].Text, omitted) {
			continue
		}
		size -= len(msgs[i].Text) - len(omitted)
		msgs[i].Text = omitted
	}
	return msgs
}

const omitted = "[Earlier result omitted to save space; call the tool again if you need it.]"

// APIError is a model service's refusal.
type APIError struct {
	Status                        int
	Message                       string
	Code, Param, RequestID, Shape string
	Protocol                      string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the model service answered %d", e.Status)
	}
	return fmt.Sprintf("the model service answered %d: %s", e.Status, e.Message)
}

// ErrStreamCut is a reply whose stream ended before it was complete.
var ErrStreamCut = errors.New("the reply stopped before it was complete")

// ErrEmptyReply is a completed response with neither assistant text nor tool calls.
var ErrEmptyReply = errors.New("the model returned no answer or tool calls")

// Retryable reports an error worth sending the request again for: rate
// limits, the service's own failures, and a dropped stream.
func Retryable(err error) bool {
	if IsContextOverflow(err) {
		return false
	}
	var api *APIError
	if errors.As(err, &api) {
		switch api.Code {
		case "subscription_sharing_usage_limit_exceeded", "subscription_sharing_user_not_eligible", "subscription_sharing_unsupported_capability", "subscription_sharing_route_not_supported", "subscription_sharing_invalid_user", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
			return false
		}
		return api.Status == 429 || api.Status == 408 || api.Status >= 500
	}
	return errors.Is(err, ErrStreamCut)
}
