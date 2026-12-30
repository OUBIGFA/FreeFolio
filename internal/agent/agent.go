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

// ReasoningFallbackProvider is optionally implemented by providers that can
// return a clone without explicit reasoning effort / thinking budget fields
// when a custom or uncatalogued upstream model rejects those parameters.
type ReasoningFallbackProvider interface {
	WithoutReasoning() Provider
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
	// SteeringInjected reports that queued mid-run user steering messages were
	// injected into the active conversation at a safe step boundary.
	SteeringInjected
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
	// MaxOutputTokens is the model's declared or configured output token limit.
	MaxOutputTokens int
	// MaxContinuations automatically continues truncated plain-text replies
	// (finish_reason == "length") up to this many times when > 0.
	MaxContinuations int
	// Compaction configures optional automatic summarization before threshold.
	// Overflow fallback compaction remains active when SelfHeal is true.
	Compaction CompactionConfig
	// EnablePruneTool exposes the controlled prune_context tool to the model.
	EnablePruneTool bool
	// ToolOutputDir, when non-empty, spills oversized tool results into
	// private retention-cleaned files and exposes read_tool_output for
	// paginated read-back instead of discarding truncated tails.
	ToolOutputDir string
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
	// DrainSteering, when set, is polled at safe execution boundaries (after
	// tool calls or before ending a turn) to inject mid-run user steering
	// messages directly into the active conversation without discarding work.
	DrainSteering func() []Message
}

// RunResult returns the incremental messages and final session state of RunSession.
type RunResult struct {
	Added             []Message
	History           []Message
	Replaced          bool
	Usage             Usage
	LastContextTokens int
	Steps             int
	FinishReason      string
	Partial           Message
	CombinedText      string
}

// FinalText returns the complete assistant reply produced by the run,
// stitching segments when output-limit auto-continuation occurred.
func (r RunResult) FinalText() string {
	if r.CombinedText != "" {
		return r.CombinedText
	}
	for i := len(r.Added) - 1; i >= 0; i-- {
		if r.Added[i].Role == Assistant && r.Added[i].Text != "" {
			return r.Added[i].Text
		}
	}
	return r.Partial.Text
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

	toolsList := make([]Tool, 0, len(a.Tools)+2)
	toolsList = append(toolsList, a.Tools...)
	hasReadOutput := false
	for _, t := range toolsList {
		if t.Spec.Name == ToolReadOutput {
			hasReadOutput = true
			break
		}
	}
	if a.ToolOutputDir != "" && len(a.Tools) > 0 && !hasReadOutput {
		toolsList = append(toolsList, readToolOutputTool(a.ToolOutputDir, a.toolResultLimit()))
	}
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
	provider := a.Provider
	overflowCompacted := false
	pairsRepaired := false
	reasoningParamsCleared := false
	reasoningStripped := false
	imagesStripped := false
	emptyRetries := 0
	continuations := 0
	var stitchedText strings.Builder

	compactionCfg := a.Compaction
	if compactionCfg.ContextWindow <= 0 {
		compactionCfg.ContextWindow = a.ContextWindow
	}
	if compactionCfg.MaxOutputTokens <= 0 {
		compactionCfg.MaxOutputTokens = a.MaxOutputTokens
	}

	for step := 1; ; {
		if compactionCfg.Enabled && !overflowCompacted {
			th := CompactionThreshold(a.ContextWindow, compactionCfg)
			if th > 0 && lastContextTokens >= th {
				send(Event{Kind: Compacting, Text: "threshold"})
				if compacted, change, cerr := CompactHistory(ctx, provider, a.System, specs, active, compactionCfg, false); cerr == nil && change != nil {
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

		resp, err := a.completeWith(ctx, provider, req, send)
		if err != nil {
			if resp.FinishReason != "" {
				res.FinishReason = resp.FinishReason
			}
			if resp.Message.Text != "" || resp.Message.Reasoning != "" || len(resp.Message.Calls) > 0 {
				partial := resp.Message
				partial.Role = Assistant
				if stitchedText.Len() > 0 {
					partial.Text = stitchedText.String() + partial.Text
				}
				res.Partial = partial
			}
			if ctx.Err() == nil {
				lengthCut := errors.Is(err, ErrIncomplete) && resp.FinishReason == "length"
				streamCut := errors.Is(err, ErrStreamCut)
				if a.MaxContinuations > 0 && continuations < a.MaxContinuations && (lengthCut || streamCut) && len(resp.Message.Calls) == 0 && strings.TrimSpace(resp.Message.Text) != "" {
					if streamCut {
						send(Event{Kind: Retrying, Text: err.Error()})
						if werr := a.waitRetry(ctx, continuations, 500*time.Millisecond); werr != nil {
							res.History = active
							res.Replaced = replaced
							res.LastContextTokens = lastContextTokens
							return res, werr
						}
					}
					prunedPending = false
					overflowCompacted = false
					res.Usage.Input += resp.Usage.Input
					res.Usage.CachedInput += resp.Usage.CachedInput
					res.Usage.CacheWrite += resp.Usage.CacheWrite
					res.Usage.Output += resp.Usage.Output
					msg := resp.Message
					msg.Role = Assistant
					stitchedText.WriteString(msg.Text)
					res.CombinedText = stitchedText.String()
					res.Steps++
					continuations++
					active = append(active, msg)
					res.Added = append(res.Added, msg)
					send(Event{Kind: StepDone, Message: msg, Usage: resp.Usage, FinishReason: resp.FinishReason})
					contPrompt := "Your previous response stopped at the output token limit. Continue immediately from the exact point where you stopped without repeating anything already written."
					if streamCut {
						contPrompt = "Your previous response stream disconnected before completion. Continue immediately from the exact point where you stopped without repeating anything already written."
					}
					contMsg := Message{Role: User, Text: contPrompt}
					active = append(active, contMsg)
					res.Added = append(res.Added, contMsg)
					if resp.Usage.Input > 0 {
						lastContextTokens = resp.Usage.Input + resp.Usage.Output
					} else {
						lastContextTokens = EstimateTokens(a.System, specs, active)
					}
					continue
				}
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
						if compacted, change, cerr := CompactHistory(ctx, provider, a.System, specs, active, compactionCfg, true); cerr == nil && change != nil {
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
					if IsReasoningRejectedError(err) {
						if !reasoningParamsCleared {
							if fp, ok := provider.(ReasoningFallbackProvider); ok {
								if fb := fp.WithoutReasoning(); fb != nil {
									provider = fb
									reasoningParamsCleared = true
									if StripReasoning(&active) > 0 {
										reasoningStripped = true
										replaced = true
									}
									send(Event{Kind: Recovered, Text: "dropped_reasoning_params"})
									continue
								}
							}
						}
						if !reasoningStripped && StripReasoning(&active) > 0 {
							reasoningStripped = true
							replaced = true
							send(Event{Kind: Recovered, Text: "stripped_reasoning"})
							continue
						}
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
		res.FinishReason = resp.FinishReason
		if stitchedText.Len() > 0 && len(msg.Calls) == 0 {
			if !strings.HasSuffix(stitchedText.String(), "\n") && strings.HasPrefix(msg.Text, "```") {
				stitchedText.WriteByte('\n')
			}
			stitchedText.WriteString(msg.Text)
			res.CombinedText = stitchedText.String()
		} else if len(msg.Calls) > 0 {
			stitchedText.Reset()
			res.CombinedText = ""
		}
		active = append(active, msg)
		res.Added = append(res.Added, msg)
		send(Event{Kind: StepDone, Message: msg, Usage: resp.Usage, FinishReason: resp.FinishReason})
		if len(msg.Calls) == 0 {
			if a.DrainSteering != nil && step < maxSteps {
				if steered := a.DrainSteering(); len(steered) > 0 {
					for _, sm := range steered {
						sm.Role = User
						active = append(active, sm)
						res.Added = append(res.Added, sm)
						send(Event{Kind: SteeringInjected, Text: sm.Text, Message: sm})
					}
					stitchedText.Reset()
					res.CombinedText = ""
					lastContextTokens = EstimateTokens(a.System, specs, active)
					step++
					continue
				}
			}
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
				out, err := runToolWithSpill(ctx, byName, call, a.toolResultLimit(), a.ToolOutputDir)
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
		if a.DrainSteering != nil && ctx.Err() == nil {
			if steered := a.DrainSteering(); len(steered) > 0 {
				for _, sm := range steered {
					sm.Role = User
					active = append(active, sm)
					res.Added = append(res.Added, sm)
					send(Event{Kind: SteeringInjected, Text: sm.Text, Message: sm})
				}
				lastContextTokens = EstimateTokens(a.System, specs, active)
			}
		}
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

func (a *Agent) toolResultLimit() int {
	if a.ContextWindow <= 0 {
		return maxToolResult
	}
	// Allow tool outputs up to ~25% of the model's context window (in bytes),
	// keeping small-context models safe and large-context models unthrottled.
	return min(240_000, max(8192, a.ContextWindow))
}

func runTool(ctx context.Context, tools map[string]Tool, call ToolCall) (string, error) {
	return runToolWithSpill(ctx, tools, call, maxToolResult, "")
}

func runToolWithLimit(ctx context.Context, tools map[string]Tool, call ToolCall, limit int) (string, error) {
	return runToolWithSpill(ctx, tools, call, limit, "")
}

func runToolWithSpill(ctx context.Context, tools map[string]Tool, call ToolCall, limit int, outputDir string) (string, error) {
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
	if limit <= 0 {
		limit = maxToolResult
	}
	if len(out) > limit {
		if outputDir != "" && call.Name != ToolReadOutput {
			out = spillToolOutput(outputDir, out, limit)
		} else {
			out = truncateUTF8(out, limit) + "\n(result cut; ask for less)"
		}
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

// completeWith sends one step, again when it fails in a way worth retrying
// and nothing of the reply was shown yet.
func (a *Agent) completeWith(ctx context.Context, provider Provider, req Request, send func(Event)) (Response, error) {
	for attempt := 0; ; attempt++ {
		streamed := false
		streamedText := false
		var partialText, partialReasoning strings.Builder
		resp, err := provider.Complete(ctx, req, func(d Delta) {
			if d.Reasoning != "" {
				streamed = true
				partialReasoning.WriteString(d.Reasoning)
				send(Event{Kind: ReasoningDelta, Text: d.Reasoning})
			}
			if d.Text != "" {
				streamed = true
				streamedText = true
				partialText.WriteString(d.Text)
				send(Event{Kind: TextDelta, Text: d.Text})
			}
		})
		if err == nil {
			return resp, nil
		}
		if resp.Message.Text == "" && partialText.Len() > 0 {
			resp.Message.Text = partialText.String()
		}
		if resp.Message.Reasoning == "" && partialReasoning.Len() > 0 {
			resp.Message.Reasoning = partialReasoning.String()
		}
		if ctx.Err() != nil {
			return resp, ctx.Err()
		}
		canRetryStreamCut := errors.Is(err, ErrStreamCut) && !streamedText
		if (streamed && !canRetryStreamCut) || attempt >= a.Retries || !Retryable(err) {
			return resp, err
		}
		send(Event{Kind: Retrying, Text: err.Error()})
		if a.Wait != nil {
			if err := a.Wait(ctx, attempt); err != nil {
				return Response{}, err
			}
			continue
		}
		if err := waitWithDelay(ctx, RetryDelay(attempt, err)); err != nil {
			return Response{}, err
		}
	}
}

func waitWithDelay(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// fit drops the text of the oldest tool results while the conversation is
// longer than the budget, keeping the latest turn's results whole as long
// as it can: the model can read again what it needs.
func (a *Agent) fit(msgs []Message) []Message {
	if a.ContextChars <= 0 && a.ContextWindow > 0 {
		cfg := a.Compaction
		if cfg.ContextWindow <= 0 {
			cfg.ContextWindow = a.ContextWindow
		}
		if cfg.MaxOutputTokens <= 0 {
			cfg.MaxOutputTokens = a.MaxOutputTokens
		}
		budgetTokens := CompactionThreshold(a.ContextWindow, cfg)
		if budgetTokens <= 0 {
			budgetTokens = a.ContextWindow
		}
		total := EstimateTokens(a.System, nil, msgs)
		omittedTokens := EstimateMessageTokens(Message{Role: ToolRole, Text: omitted})
		for i := range msgs {
			if total <= budgetTokens {
				break
			}
			if msgs[i].Role != ToolRole || strings.HasPrefix(msgs[i].Text, omitted) {
				continue
			}
			cur := EstimateMessageTokens(msgs[i])
			if cur <= omittedTokens {
				continue
			}
			total -= cur - omittedTokens
			msgs[i].Text = omitted
		}
		return msgs
	}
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
	RetryAfter                    time.Duration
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
		case "subscription_sharing_usage_limit_exceeded", "subscription_sharing_user_not_eligible",
			"subscription_sharing_unsupported_capability", "subscription_sharing_route_not_supported",
			"subscription_sharing_invalid_user", "chatpass_v2_scope_not_authorized",
			"chatpass_v2_invalid_authorization_context", "insufficient_quota", "credit_balance_exhausted",
			"quota_exceeded", "usage_limit_reached", "billing_hard_limit_reached", "invalid_api_key",
			"contract_spend_limit_reached", "enforced_spend_limit_reached",
			"authentication_error", "permission_error", "invalid_request_error", "context_length_exceeded",
			"model_not_found", "content_policy_violation", "invalid_prompt", "reasoning_deadline_exceeded":
			return false
		}
		return api.Status == 429 || api.Status == 408 || api.Status >= 500
	}
	return errors.Is(err, ErrStreamCut)
}
