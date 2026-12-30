package agent

import (
	"errors"
	"regexp"
)

var (
	unpairedToolRe = regexp.MustCompile(`(?i)no tool output found|tool_use_id|tool_call_id|missing tool|without a corresponding|function_call_output`)
	reasoningRejRe = regexp.MustCompile(`(?i)reasoning(?:_effort)?|encrypted|thinking(?:_budget|Config|Level)?|budget_tokens|signature|thought|\bthink\b`)
	imageProcessRe = regexp.MustCompile("(?i)^could not process (?:the )?image[.!]?$")
	imageRejRe     = regexp.MustCompile(`(?i)input_image image_url normalization error|\binvalid_image(?:_[a-z]+)?\b|\binvalid image\b|\bimage data\b.*\b(?:invalid|valid image|decode)\b|unsupported media|(?:image|vision|multimodal).*?(?:unsupported|not supported|not allowed|too large)|(?:unsupported|does not support|cannot accept).*?(?:image|vision|multimodal)`)
)

// RepairToolPairs repairs dangling tool calls (missing ToolRole replies) and
// removes orphan ToolRole messages that lack a preceding matching Assistant call.
// Returns the number of repairs applied.
func RepairToolPairs(msgs *[]Message) int {
	if msgs == nil || len(*msgs) == 0 {
		return 0
	}
	src := *msgs
	out := make([]Message, 0, len(src))
	repairs := 0
	i := 0
	for i < len(src) {
		m := src[i]
		if m.Role == Assistant && len(m.Calls) > 0 {
			out = append(out, m)
			callOrder := make([]string, 0, len(m.Calls))
			expected := make(map[string]bool, len(m.Calls))
			for _, c := range m.Calls {
				if c.ID != "" && !expected[c.ID] {
					expected[c.ID] = true
					callOrder = append(callOrder, c.ID)
				}
			}
			answered := make(map[string]bool, len(m.Calls))
			j := i + 1
			for j < len(src) && src[j].Role == ToolRole {
				tm := src[j]
				if tm.CallID != "" && expected[tm.CallID] && !answered[tm.CallID] {
					answered[tm.CallID] = true
					out = append(out, tm)
				} else {
					repairs++
				}
				j++
			}
			for _, id := range callOrder {
				if !answered[id] {
					out = append(out, Message{
						Role:    ToolRole,
						CallID:  id,
						IsError: true,
						Text:    "[interrupted before this tool finished]",
					})
					repairs++
				}
			}
			i = j
			continue
		}
		if m.Role == ToolRole {
			// Orphan tool result without a preceding Assistant tool-call message.
			repairs++
			i++
			continue
		}
		out = append(out, m)
		i++
	}
	if repairs > 0 {
		*msgs = out
	}
	return repairs
}

// StripReasoning removes provider-specific reasoning and signed Native payloads
// from every message in msgs. Returns the number of messages modified.
func StripReasoning(msgs *[]Message) int {
	if msgs == nil {
		return 0
	}
	modified := 0
	s := *msgs
	for i := range s {
		if s[i].Reasoning != "" || len(s[i].Native) > 0 || s[i].Source != "" {
			s[i].Reasoning = ""
			s[i].Native = nil
			s[i].Source = ""
			modified++
		}
	}
	return modified
}

// StripImages replaces image attachments with placeholder text parts when a
// model rejects image inputs mid-conversation. Returns the number of images removed.
func StripImages(msgs *[]Message) int {
	if msgs == nil {
		return 0
	}
	removed := 0
	s := *msgs
	for i := range s {
		for j := range s[i].Parts {
			if s[i].Parts[j].Type == "image" {
				s[i].Parts[j] = ContentPart{
					Type: "text",
					Text: "[attached image removed because the model rejected image input]",
				}
				removed++
			}
		}
	}
	return removed
}

func apiErrorText(err error) (int, string, bool) {
	var api *APIError
	if !errors.As(err, &api) {
		return 0, "", false
	}
	return api.Status, api.Message + " " + api.Code + " " + api.Param, true
}

// IsUnpairedToolError reports whether err is a 400 indicating mismatched tool call/result pairs.
func IsUnpairedToolError(err error) bool {
	status, text, ok := apiErrorText(err)
	return ok && status == 400 && unpairedToolRe.MatchString(text)
}

// IsReasoningRejectedError reports whether err is a 400/422 rejecting prior reasoning items or reasoning parameters.
func IsReasoningRejectedError(err error) bool {
	status, text, ok := apiErrorText(err)
	return ok && (status == 400 || status == 422) && reasoningRejRe.MatchString(text)
}

// IsImageRejectedError reports whether err is a 400/422 rejecting attached image input.
func IsImageRejectedError(err error) bool {
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 && api.Status != 422 {
		return false
	}
	// A transient processing failure is not permission to drop the image.
	return imageRejRe.MatchString(api.Message+" "+api.Code+" "+api.Param) || api.Code == "invalid_request_error" && imageProcessRe.MatchString(api.Message)
}
