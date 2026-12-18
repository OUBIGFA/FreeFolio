package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestProviderReasoningChoices(t *testing.T) {
	for _, tc := range []struct {
		protocol, vendor, id string
		caps                 Capabilities
		want                 []string
	}{
		{ChatGPT, "chatgpt", "test", Capabilities{Efforts: []string{"medium", "xhigh"}}, []string{"", "medium", "xhigh"}},
		{Chat, "custom", "unknown", Capabilities{}, nil},
		{Gemini, "google", "gemini-3-pro-preview", Capabilities{Reasoning: Supported}, []string{"", "low", "high"}},
		{Chat, "deepseek", "deepseek-v4-pro", Capabilities{Reasoning: Supported}, []string{"", "off", "high", "max"}},
		{Chat, "custom", "test", Capabilities{Reasoning: Supported, Efforts: []string{"default", "none", "high", "high"}}, []string{"", "off", "high"}},
		{Chat, "custom", "test", Capabilities{Reasoning: Unsupported, Efforts: []string{"high"}}, nil},
	} {
		got := ReasoningChoices(tc.protocol, tc.vendor, tc.id, tc.caps)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %v want %v", tc.id, got, tc.want)
		}
	}
}

func TestReasoningWireChoices(t *testing.T) {
	for _, tc := range []struct{ protocol, level, fragment string }{
		{ChatGPT, "none", `"effort":"none"`}, {Responses, "xhigh", `"effort":"xhigh"`}, {Ollama, "on", `"think":true`}, {Gemini, "off", `"thinkingBudget":0`}, {Gemini, "high", `"thinkingLevel":"high"`}, {Anthropic, "on", `"budget_tokens":1024`}, {Anthropic, "high", `"effort":"high"`},
	} {
		s := Settings{Protocol: tc.protocol, Model: "sample", Capabilities: Capabilities{Efforts: []string{tc.level}}, Parameters: Parameters{Reasoning: tc.level}}
		s.MatchReasoning()
		body, _, err := (&nativeProvider{settings: s}).body(Request{})
		data, _ := json.Marshal(body)
		if err != nil || !strings.Contains(string(data), tc.fragment) {
			t.Errorf("%s %s: %s %v", tc.protocol, tc.level, data, err)
		}
	}
}
