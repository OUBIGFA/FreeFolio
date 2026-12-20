package agent

import (
	"slices"
	"strings"
)

// ReasoningChoices follows OpenCode's protocol variants (packages/core/src/variant.ts).
// The account or catalogue has priority. Empty selects provider defaults.
func ReasoningChoices(protocol, vendor, model string, c Capabilities) []string {
	if c.Reasoning == Unsupported || protocol == Media || model == "" {
		return nil
	}
	id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "models/"))
	values := []string{""}
	for _, v := range c.Efforts {
		switch v {
		case "default", "":
			continue
		case "none", "disabled":
			v = "off"
		}
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	if len(values) > 1 {
		return values
	}
	// Google documents these five thinkingLevel values for gemini-helium.
	// https://docs.cloud.google.com/gemini/platform/models/capabilities/thinking
	// Keep the exact model fallback available when a user adds the official
	// model manually before provider or models.dev capabilities are refreshed.
	if protocol == Gemini && id == "gemini-helium" {
		return []string{"", "minimal", "low", "medium", "high", "xhigh"}
	}
	if protocol == ChatGPT || c.Reasoning != Supported && !(protocol == Gemini && id == "gemini-helium") {
		return nil
	}
	switch protocol {
	case Gemini:
		switch {
		case strings.Contains(id, "gemini-3.1-pro"):
			return []string{"", "low", "medium", "high"}
		case strings.Contains(id, "gemini-3-pro"):
			return []string{"", "low", "high"}
		case strings.Contains(id, "gemini-3") && strings.Contains(id, "flash"):
			return []string{"", "minimal", "low", "medium", "high"}
		case strings.Contains(id, "gemini-2.5-flash"):
			return []string{"", "off", "on"}
		}
	case Anthropic:
		if strings.Contains(id, "opus-4-6") || strings.Contains(id, "opus-4.6") {
			return []string{"", "off", "low", "medium", "high", "max"}
		}
		if strings.Contains(id, "sonnet-4-6") || strings.Contains(id, "sonnet-4.6") {
			return []string{"", "off", "low", "medium", "high"}
		}
		if strings.Contains(id, "claude-3-7") || strings.Contains(id, "claude-3.7") || strings.Contains(id, "claude-sonnet-4") || strings.Contains(id, "claude-haiku-4") || strings.Contains(id, "claude-opus-4") {
			return []string{"", "off", "on"}
		}
	case Ollama:
		if strings.Contains(id, "gpt-oss") {
			return []string{"", "low", "medium", "high"}
		}
		return []string{"", "off", "on"}
	case Responses, Chat:
		if vendor == "deepseek" && strings.Contains(id, "deepseek-v4") {
			return []string{"", "off", "high", "max"}
		}
		if vendor == "openrouter" {
			return []string{"", "off", "low", "medium", "high"}
		}
		if vendor == "openai" || protocol == Responses {
			switch {
			case strings.Contains(id, "codex") || strings.Contains(id, "pro"):
				return nil
			case strings.HasPrefix(id, "gpt-5.1"):
				return []string{"", "off", "low", "medium", "high"}
			case strings.HasPrefix(id, "gpt-5."):
				return []string{"", "off", "low", "medium", "high", "xhigh"}
			case id == "gpt-5" || id == "gpt-5-mini" || id == "gpt-5-nano":
				return []string{"", "minimal", "low", "medium", "high"}
			case strings.HasPrefix(id, "o3") || strings.HasPrefix(id, "o4-mini"):
				return []string{"", "low", "medium", "high"}
			}
		}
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
