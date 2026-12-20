package agent

import (
	"slices"
	"testing"
)

func TestNodeReasoningUsesProviderVariants(t *testing.T) {
	for _, test := range []struct {
		protocol, vendor, model string
		caps                    Capabilities
	}{
		{Gemini, "google", "gemini-4-neon", Capabilities{Reasoning: Supported, Efforts: []string{"low", "medium", "high", "xhigh"}}},
		{Gemini, "google", "gemini-3-pro-preview", Capabilities{Reasoning: Supported, Efforts: []string{"low", "high"}}},
		{Ollama, "ollama", "gpt-oss", Capabilities{Reasoning: Supported, Efforts: []string{"off", "on"}}},
		{Anthropic, "anthropic", "claude-sonnet-4-6", Capabilities{Reasoning: Supported, Efforts: []string{"off", "low", "medium", "high"}}},
		{Chat, "deepseek", "deepseek-v4-pro", Capabilities{Reasoning: Supported, Efforts: []string{"off", "high", "max"}}},
		{ChatGPT, "chatgpt", "model", Capabilities{Efforts: []string{"medium", "xhigh"}}},
		{Gemini, "google", "gemini-4-helium", Capabilities{Reasoning: Supported}},
		{Chat, "custom", "model", Capabilities{}},
		{Chat, "custom", "model", Capabilities{Reasoning: Unsupported}},
	} {
		settings := Settings{Protocol: test.protocol, Vendor: test.vendor, Model: test.model, Capabilities: test.caps, Parameters: Parameters{Reasoning: "stale", ThinkingBudget: 512}}
		want := ReasoningChoices(test.protocol, test.vendor, test.model, test.caps)
		var choices []string
		for _, field := range NodeParameters(test.protocol, test.vendor, test.model, test.caps, settings.Parameters) {
			if field.Key == "text.reasoning" {
				choices = field.Choices
				if field.Default != "" {
					t.Errorf("%s inherited invalid effort", test.model)
				}
			}
		}
		if !slices.Equal(choices, want) {
			t.Errorf("%s: choices %v, OneBot %v", test.model, choices, want)
		}
		for _, level := range choices {
			out, err := settings.WithNodeParameters(map[string]any{"text.reasoning": level})
			if err != nil || out.Parameters.Reasoning != level || out.Parameters.ThinkingBudget != 0 {
				t.Fatalf("%s level %q: %+v, %v", test.model, level, out.Parameters, err)
			}
		}
		if _, err := settings.WithNodeParameters(map[string]any{"text.reasoning": "invalid"}); err == nil {
			t.Fatalf("%s accepted unsupported override", test.model)
		}
	}
}

func TestModelSwitchDoesNotReplaceEffortWithOldBudget(t *testing.T) {
	settings := Settings{Protocol: Gemini, Model: "gemini-4-neon", Capabilities: Capabilities{Reasoning: Supported, Efforts: []string{"low", "medium", "high", "xhigh"}}, Parameters: Parameters{Reasoning: "high", ThinkingBudget: 512}}
	settings.MatchReasoning()
	if settings.Parameters.ThinkingBudget != 0 || settings.Parameters.Reasoning != "high" {
		t.Fatal("unexpected inherited budget", settings.Parameters)
	}
	for _, wrong := range []map[string]any{{"text.reasoning": "off"}, {"text.thinking_budget": 512.0}} {
		if _, err := settings.WithNodeParameters(wrong); err == nil {
			t.Errorf("invalid Gemini level override accepted: %v", wrong)
		}
	}
	settings.Model = "gemini-2.5-flash"
	settings.Capabilities.Efforts = []string{"off", "on"}
	next, err := settings.WithNodeParameters(map[string]any{"text.reasoning": "on", "text.thinking_budget": 512.0})
	if err != nil || next.Parameters.ThinkingBudget != 512 || next.Parameters.Reasoning != "on" {
		t.Fatal("model supporting budgets rejected settings", next.Parameters, err)
	}
}

func TestNodeParametersPreserveConnectionAndRejectUnsupported(t *testing.T) {
	s := Settings{Protocol: Responses, Model: "gpt-5", Capabilities: Capabilities{Reasoning: Supported, Efforts: []string{"minimal", "low", "medium", "high"}}, Parameters: Parameters{MaxOutput: 100}}
	next, err := s.WithNodeParameters(map[string]any{"text.max_output": 200.0, "text.temperature": .4, "text.reasoning": "high"})
	if err != nil || next.Parameters.MaxOutput != 200 || *next.Parameters.Temperature != .4 || s.Parameters.MaxOutput != 100 || s.Parameters.Temperature != nil {
		t.Fatalf("override leaked or missing: %+v %v", next, err)
	}
	for _, bad := range []map[string]any{{"text.temperature": 3.0}, {"text.max_output": 1.5}, {"text.reasoning": "invented"}, {"endpoint": "elsewhere"}} {
		if _, err := s.WithNodeParameters(bad); err == nil {
			t.Fatalf("invalid parameter accepted: %v", bad)
		}
	}
	s.Protocol = ChatGPT
	if _, err := s.WithNodeParameters(map[string]any{"text.temperature": 1.0}); err == nil {
		t.Fatal("ChatGPT temperature silently ignored")
	}
}
