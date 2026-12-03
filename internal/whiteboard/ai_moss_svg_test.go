package whiteboard

import (
	"encoding/json"
	"testing"
)

func TestSVGAndSpeechReferenceCapabilities(t *testing.T) {
	svg := &AINode{Role: AISVG, Connection: "comfyui-svg", Model: "unlimited-svg"}
	if svg.AcceptsPrompt() || len(AISlots(svg)) != 1 || AISlots(svg)[0].Type != AITypeImage {
		t.Fatal("SVG should consume exactly one image")
	}
	voice := &AINode{Role: AIAudio, Connection: "local-moss", Model: "moss-tts-nano"}
	ref, ok := AISlotByName(voice, "reference")
	if !ok || ref.Disabled || ref.Type != AITypeAudio {
		t.Fatal("missing reference audio slot")
	}
	voice.Model = "qwen3-tts"
	voice.Connection = "comfyui-media"
	ref, _ = AISlotByName(voice, "reference")
	if !ref.Disabled {
		t.Fatal("Qwen CustomVoice must not consume reference audio")
	}
	p := AIParams{ReferenceAudio: "attachments/voice.wav"}
	b, _ := json.Marshal(p)
	var got AIParams
	if err := json.Unmarshal(b, &got); err != nil || got.ReferenceAudio != p.ReferenceAudio {
		t.Fatal("reference audio did not persist")
	}
}
