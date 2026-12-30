package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Past conversation search tool adapted from OpenCode
// (anomalyco/opencode, MIT, packages/core/src/tool/plugin/session-search.ts).

const (
	ToolSearchHistory        = "search_history"
	defaultHistorySearchHits = 5
	maxHistorySearchHits     = 10
)

// HistorySearchHit is one matched past conversation returned to the model.
type HistorySearchHit struct {
	ID        string
	Title     string
	SpaceName string
	Updated   string
	Snippets  []string
}

// HistorySearchTool builds a read-only tool letting OneBot search past saved
// conversations when the user refers to earlier discussions or decisions.
func HistorySearchTool(search func(ctx context.Context, query string, allSpaces bool, limit int) ([]HistorySearchHit, error)) Tool {
	return Tool{
		Spec: ToolSpec{
			Name:        ToolSearchHistory,
			Description: "Search past OneBot conversations by keywords to recall earlier conclusions, plans, or discussions. Searches the current space by default; set all_spaces=true to search across all spaces.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"query": {"type": "string", "description": "Keywords or phrase to search in past conversation titles, questions, and answers"},
					"limit": {"type": "integer", "description": "Maximum conversations to return (default 5, max 10)"},
					"all_spaces": {"type": "boolean", "description": "Search across all spaces instead of only the current space"}
				},
				"required": ["query"]
			}`),
		},
		Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
			if search == nil {
				return "", errors.New("conversation history search is unavailable")
			}
			var args struct {
				Query     string `json:"query"`
				Limit     int    `json:"limit"`
				AllSpaces bool   `json:"all_spaces"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			q := strings.TrimSpace(args.Query)
			if q == "" {
				return "", errors.New("search query is required")
			}
			limit := args.Limit
			if limit <= 0 {
				limit = defaultHistorySearchHits
			}
			if limit > maxHistorySearchHits {
				limit = maxHistorySearchHits
			}
			hits, err := search(ctx, q, args.AllSpaces, limit)
			if err != nil {
				return "", err
			}
			if len(hits) == 0 {
				return fmt.Sprintf("No past conversations matched %q.", q), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Found %d past conversation(s) matching %q:\n", len(hits), q)
			for i, h := range hits {
				title := strings.TrimSpace(h.Title)
				if title == "" {
					title = "(untitled)"
				}
				fmt.Fprintf(&b, "\n%d. %s", i+1, title)
				meta := make([]string, 0, 2)
				if h.SpaceName != "" {
					meta = append(meta, "space: "+h.SpaceName)
				}
				if h.Updated != "" {
					meta = append(meta, h.Updated)
				}
				if len(meta) > 0 {
					fmt.Fprintf(&b, " (%s)", strings.Join(meta, ", "))
				}
				b.WriteByte('\n')
				for _, snip := range h.Snippets {
					if s := strings.TrimSpace(snip); s != "" {
						fmt.Fprintf(&b, "   - %s\n", s)
					}
				}
			}
			return strings.TrimSpace(b.String()), nil
		},
	}
}
