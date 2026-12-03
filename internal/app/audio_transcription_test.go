package app

import (
	"context"
	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"testing"
)

func TestTranscriptionRejectsUnsupportedAndSendsNoTools(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{func(r agent.Request) agent.Message {
		if len(r.Tools) != 0 || len(r.Messages[0].Parts) != 1 {
			t.Fatal(r)
		}
		return agent.Message{Role: agent.Assistant, Text: "Transcript"}
	}}}
	s := agent.Settings{Protocol: agent.Chat, Capabilities: agent.Capabilities{Input: []string{"audio"}}}
	part := agent.ContentPart{Type: "audio", MIME: "audio/wav", Data: "data:audio/wav;base64,AA=="}
	if text, err := transcribeAudio(context.Background(), model, s, part); err != nil || text != "Transcript" {
		t.Fatalf("%s %v", text, err)
	}
	s.Protocol = agent.ChatGPT
	if _, err := transcribeAudio(context.Background(), model, s, part); err == nil {
		t.Fatal("unsupported connection accepted")
	}
}
