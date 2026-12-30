package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Interactive user clarification tool adapted from OpenCode
// (anomalyco/opencode, MIT, packages/core/src/tool/plugin/question.ts).

const ToolQuestion = "question"

// QuestionOption is one selectable choice in a clarification prompt.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionPrompt describes one question posed to the user.
type QuestionPrompt struct {
	Header   string           `json:"header"`
	Question string           `json:"question"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple,omitempty"`
}

// QuestionRequest is a batch of 1+ clarification questions for the current turn.
type QuestionRequest struct {
	ID        string           `json:"id"`
	Questions []QuestionPrompt `json:"questions"`
}

// QuestionAnswer carries the user's selected/custom answers per question.
type QuestionAnswer struct {
	Answers   [][]string `json:"answers"`
	Cancelled bool       `json:"cancelled,omitempty"`
}

// QuestionTool builds the interactive clarification tool backed by ask.
// Mutates is true so interactive prompts execute sequentially and never overlap
// parallel read tools or another prompt.
func QuestionTool(ask func(ctx context.Context, req QuestionRequest) (QuestionAnswer, error)) Tool {
	return Tool{
		Mutates: true,
		Spec: ToolSpec{
			Name: ToolQuestion,
			Description: "Ask the user clarifying questions with selectable choices during execution to gather preferences, resolve ambiguity, or confirm direction before making major changes. " +
				"A custom free-text answer input is always provided automatically; do not add an 'Other' option. Set multiple=true to allow multiple selections.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"questions": {
						"type": "array",
						"minItems": 1,
						"maxItems": 4,
						"description": "Questions to ask the user",
						"items": {
							"type": "object",
							"properties": {
								"header": {"type": "string", "description": "Very short label (<= 24 chars)"},
								"question": {"type": "string", "description": "Complete question text"},
								"multiple": {"type": "boolean", "description": "Allow selecting multiple options"},
								"options": {
									"type": "array",
									"minItems": 1,
									"maxItems": 6,
									"items": {
										"type": "object",
										"properties": {
											"label": {"type": "string", "description": "Concise option display text"},
											"description": {"type": "string", "description": "Short explanation of this option"}
										},
										"required": ["label"]
									}
								}
							},
							"required": ["header", "question", "options"]
						}
					}
				},
				"required": ["questions"]
			}`),
		},
		Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
			if ask == nil {
				return "", errors.New("interactive questions are not available in this session")
			}
			var args struct {
				Questions []QuestionPrompt `json:"questions"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if len(args.Questions) == 0 {
				return "", errors.New("at least one question is required")
			}
			for i := range args.Questions {
				args.Questions[i].Header = strings.TrimSpace(args.Questions[i].Header)
				args.Questions[i].Question = strings.TrimSpace(args.Questions[i].Question)
				if args.Questions[i].Question == "" {
					return "", fmt.Errorf("question %d is empty", i+1)
				}
				if len(args.Questions[i].Options) == 0 {
					return "", fmt.Errorf("question %d requires at least one option", i+1)
				}
			}
			ans, err := ask(ctx, QuestionRequest{Questions: args.Questions})
			if err != nil {
				return "", err
			}
			if ans.Cancelled {
				return "", errors.New("the user dismissed the question")
			}
			return FormatQuestionAnswers(args.Questions, ans.Answers), nil
		},
	}
}

// FormatQuestionAnswers formats structured user replies for the model.
func FormatQuestionAnswers(questions []QuestionPrompt, answers [][]string) string {
	parts := make([]string, 0, len(questions))
	for i, q := range questions {
		val := "Unanswered"
		if i < len(answers) && len(answers[i]) > 0 {
			cleaned := make([]string, 0, len(answers[i]))
			for _, a := range answers[i] {
				if s := strings.TrimSpace(a); s != "" {
					cleaned = append(cleaned, s)
				}
			}
			if len(cleaned) > 0 {
				val = strings.Join(cleaned, ", ")
			}
		}
		parts = append(parts, fmt.Sprintf("%q=%q", q.Question, val))
	}
	return "User has answered your questions: " + strings.Join(parts, ", ") + ". You can now continue with the user's answers in mind."
}
