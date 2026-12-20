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
		{Gemini, "google", "gemini-3-pro-preview", Capabilities{Reasoning: Supported}, nil},
		{Gemini, "google", "gemini-4-helium", Capabilities{}, nil},
		{Gemini, "google", "gemini-4-helium", Capabilities{Reasoning: Supported, Efforts: []string{"minimal", "low", "medium", "high", "xhigh"}}, []string{"", "minimal", "low", "medium", "high", "xhigh"}},
		{Gemini, "google", "gemini-4-helium", Capabilities{Reasoning: Unsupported, Efforts: []string{"high"}}, nil},
		{Chat, "deepseek", "deepseek-v4-pro", Capabilities{Reasoning: Supported}, nil},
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
		{ChatGPT, "none", `"effort":"none"`}, {Responses, "xhigh", `"effort":"xhigh"`}, {Ollama, "on", `"think":true`}, {Gemini, "off", `"thinkingBudget":0`}, {Gemini, "high", `"thinkingLevel":"HIGH"`}, {Anthropic, "on", `"budget_tokens":1024`}, {Anthropic, "high", `"effort":"high"`},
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

func TestGeminiHeliumUsesOnlyGoogleThinkingLevels(t *testing.T) {
	s := Settings{Protocol: Gemini, Model: "gemini-4-helium", Capabilities: Capabilities{Reasoning: Supported, Efforts: []string{"minimal", "low", "medium", "high", "xhigh"}}, Parameters: Parameters{Reasoning: "xhigh", ThinkingBudget: 4096}}
	s.MatchReasoning()
	if s.Parameters.Reasoning != "xhigh" || s.Parameters.ThinkingBudget != 0 {
		t.Fatalf("Gemini Helium parameters: %+v", s.Parameters)
	}
	body, _, err := (&nativeProvider{settings: s}).body(Request{})
	encoded, _ := json.Marshal(body)
	if err != nil || !strings.Contains(string(encoded), "\"thinkingLevel\":\"XHIGH\"") || strings.Contains(string(encoded), "thinkingBudget") {
		t.Fatalf("Gemini Helium request: %s, %v", encoded, err)
	}
}
