package agent

import (
	"slices"
	"strings"
)

// ReasoningChoices follows OpenCode's protocol variants (packages/core/src/variant.ts).
// The account or catalogue has priority. Empty selects provider defaults.
func ReasoningChoices(protocol, vendor, model string, c Capabilities) []string {
	if c.Reasoning == Unsupported || protocol == Media || strings.TrimSpace(model) == "" {
		return nil
	}
	values := []string{""}
	for _, v := range c.Efforts {
		if norm := normalizeEffort(v); norm != "" && !slices.Contains(values, norm) {
			values = append(values, norm)
		}
	}
	if len(values) > 1 {
		return values
	}
	return nil
}

func SupportsThinkingBudget(protocol, vendor string, choices []string) bool {
	return len(choices) > 1 && ((protocol == Anthropic || protocol == Gemini) && slices.Contains(choices, "on") || protocol == Chat && vendor == "openrouter")
}

// A connection can serve several models with different advertised levels.
func (s *Settings) MatchReasoning() {
	if s.Parameters.Reasoning == "" {
		s.Parameters.ThinkingBudget = 0
		return
	}
	choices := ReasoningChoices(s.Protocol, s.Vendor, s.Model, s.Capabilities)
	if s.Parameters.Reasoning == "none" {
		s.Parameters.Reasoning = "off"
	}
	if !slices.Contains(choices, s.Parameters.Reasoning) {
		s.Parameters.Reasoning = ""
	}
	if s.Parameters.Reasoning == "" || s.Parameters.Reasoning == "off" || !SupportsThinkingBudget(s.Protocol, s.Vendor, choices) {
		s.Parameters.ThinkingBudget = 0
	}
}
