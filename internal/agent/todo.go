package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Multi-step task progress checklist tool adapted from OpenCode
// (anomalyco/opencode, MIT, packages/core/src/tool/plugin/todo.ts).

const ToolTodoWrite = "todowrite"

// TodoItem is one tracked step in a multi-step OneBot turn.
type TodoItem struct {
	Content string `json:"content"`
	Status  string `json:"status"` // pending, in_progress, completed, cancelled
}

func normalizeTodoStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "pending", "in_progress", "completed", "cancelled":
		return strings.ToLower(strings.TrimSpace(s))
	case "canceled":
		return "cancelled"
	case "done":
		return "completed"
	default:
		return "pending"
	}
}

// SummarizeTodos produces a concise progress summary for the model.
func SummarizeTodos(todos []TodoItem) string {
	if len(todos) == 0 {
		return "Todos cleared"
	}
	counts := map[string]int{}
	var active []string
	for _, it := range todos {
		counts[it.Status]++
		if it.Status == "in_progress" {
			active = append(active, fmt.Sprintf("%q", it.Content))
		}
	}
	parts := []string{fmt.Sprintf("%d/%d completed", counts["completed"], len(todos))}
	for _, st := range []struct{ key, label string }{
		{"in_progress", "in progress"},
		{"pending", "pending"},
		{"cancelled", "cancelled"},
	} {
		if n := counts[st.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, st.label))
		}
	}
	summary := "Todos updated: " + strings.Join(parts, ", ")
	if len(active) > 0 {
		summary += ". In progress: " + strings.Join(active, ", ")
	}
	return summary
}

// TodoTool builds the in-memory progress checklist tool for multi-step runs.
func TodoTool(onUpdate func(items []TodoItem)) Tool {
	return Tool{
		Mutates: true,
		Spec: ToolSpec{
			Name:        ToolTodoWrite,
			Description: "Create or update a concise task checklist for multi-step work so progress stays visible. Keep one item in_progress at a time and mark items completed as soon as finished.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"todos": {
						"type": "array",
						"description": "The full updated task list",
						"items": {
							"type": "object",
							"properties": {
								"content": {"type": "string", "description": "Brief description of the step"},
								"status": {"type": "string", "enum": ["pending", "in_progress", "completed", "cancelled"]}
							},
							"required": ["content", "status"]
						}
					}
				},
				"required": ["todos"]
			}`),
		},
		Run: func(_ context.Context, raw json.RawMessage) (string, error) {
			var args struct {
				Todos []TodoItem `json:"todos"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			cleaned := make([]TodoItem, 0, len(args.Todos))
			for _, item := range args.Todos {
				text := strings.TrimSpace(item.Content)
				if text == "" {
					continue
				}
				cleaned = append(cleaned, TodoItem{
					Content: text,
					Status:  normalizeTodoStatus(item.Status),
				})
			}
			if onUpdate != nil {
				onUpdate(cleaned)
			}
			return SummarizeTodos(cleaned), nil
		},
	}
}
