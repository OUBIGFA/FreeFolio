package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ToolPruneContext lets capable models fold stale tool outputs without shell access.
const ToolPruneContext = "prune_context"

const prunedPrefix = "[Context pruned"

// PruneToolSpec returns the stable tool specification for prune_context.
func PruneToolSpec() ToolSpec {
	return ToolSpec{
		Name:        ToolPruneContext,
		Description: "Fold older tool results in your own conversation history to save context space and stay focused. Never affects user notes or recent messages. Prefer keeping a brief note of key facts you already extracted.",
		Parameters: schema(`{
			"mode": {"type": "string", "enum": ["older_tool_results", "tool_calls"], "description": "Select all older tool outputs before keep_recent, or specific tool call IDs"},
			"call_ids": {"type": "array", "items": {"type": "string"}, "description": "Tool call IDs to fold when mode is tool_calls"},
			"keep_recent": {"type": "integer", "minimum": 2, "maximum": 20, "description": "Recent messages to keep verbatim (default 6)"},
			"note": {"type": "string", "description": "Short reminder of what you already learned from those outputs"}
		}`, "mode"),
	}
}

type pruneController struct {
	mu                sync.Mutex
	system            string
	specs             []ToolSpec
	active            *[]Message
	lastGood          *[]Message
	prunedPending     *bool
	replaced          *bool
	lastContextTokens *int
	send              func(Event)
}

func (p *pruneController) tool() Tool {
	return Tool{
		Spec:    PruneToolSpec(),
		Mutates: true,
		Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			var args struct {
				Mode       string   `json:"mode"`
				CallIDs    []string `json:"call_ids"`
				KeepRecent *int     `json:"keep_recent"`
				Note       string   `json:"note"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if args.Mode != "older_tool_results" && args.Mode != "tool_calls" {
				return "", errors.New("mode must be older_tool_results or tool_calls")
			}
			keepRecent := 6
			if args.KeepRecent != nil {
				keepRecent = min(max(*args.KeepRecent, 2), 20)
			}
			note := strings.TrimSpace(args.Note)
			if r := []rune(note); len(r) > 400 {
				note = string(r[:400])
			}
			replacement := "[Context pruned to save space; call the tool again if needed.]"
			if note != "" {
				replacement = fmt.Sprintf("[Context pruned: %s; call the tool again if needed.]", note)
			}

			var targetIDs map[string]bool
			if args.Mode == "tool_calls" {
				if len(args.CallIDs) == 0 {
					return "", errors.New("call_ids is required when mode is tool_calls")
				}
				targetIDs = make(map[string]bool, len(args.CallIDs))
				for _, id := range args.CallIDs {
					if id = strings.TrimSpace(id); id != "" {
						targetIDs[id] = true
					}
				}
				if len(targetIDs) == 0 {
					return "", errors.New("call_ids must contain at least one ID")
				}
			}

			p.mu.Lock()
			defer p.mu.Unlock()
			msgs := *p.active
			cutoff := len(msgs) - keepRecent
			if cutoff <= 0 {
				return "No eligible older tool results to prune.", nil
			}
			beforeEst := EstimateTokens(p.system, p.specs, msgs)
			snapshot := cloneMessages(msgs)
			pruned := 0
			for i := 0; i < cutoff; i++ {
				m := &msgs[i]
				if m.Role != ToolRole {
					continue
				}
				if strings.HasPrefix(m.Text, prunedPrefix) || strings.HasPrefix(m.Text, omitted) {
					continue
				}
				if len(m.Text) <= len(replacement) {
					continue
				}
				if targetIDs != nil && !targetIDs[m.CallID] {
					continue
				}
				m.Text = replacement
				pruned++
			}
			if pruned == 0 {
				return "No eligible older tool results to prune.", nil
			}
			if !*p.prunedPending {
				*p.lastGood = snapshot
				*p.prunedPending = true
			}
			*p.replaced = true
			afterEst := EstimateTokens(p.system, p.specs, msgs)
			*p.lastContextTokens = afterEst
			if p.send != nil {
				p.send(Event{
					Kind: ContextPruned,
					Context: &ContextChange{
						TokensBefore: beforeEst,
						TokensAfter:  afterEst,
						OldItems:     len(msgs),
						NewItems:     len(msgs),
						Pruned:       pruned,
						Reason:       "model_prune",
					},
				})
			}
			return fmt.Sprintf("Pruned %d tool results (~%d -> ~%d tokens).", pruned, beforeEst, afterEst), nil
		},
	}
}
