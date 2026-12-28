package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// The speech settings list the voice library and hand use, preview and
// save to the host.
func TestSpeechVoiceLibraryField(t *testing.T) {
	b := NewBoard(nil)
	var used, played, savedName string
	o := BoardOptions{AI: &BoardAI{
		Voices:       func() []BoardVoice { return []BoardVoice{{ID: "v1", Name: "旁白", Seconds: 4}} },
		UseVoice:     func(node, voice string) { used = voice },
		PreviewVoice: func(voice string) { played = voice },
		SaveVoice:    func(node, name string, done func(error)) { savedName = name; done(nil) },
	}}
	id := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model = "local-moss", "moss-tts-nano"
		n.Params.ReferenceAudio = "assets/me.wav"
	})
	tt := ui.NewTester(func(c *ui.Context) {
		o.Theme = c.Theme()
		b.aiMossFields(c, o, id, whiteboard.AINodeOf(b.Scene.ElementByID(id)), false, false)
	}, 520, 900)
	tt.Frame()
	if !tt.HasText("旁白（4 秒）") {
		t.Fatalf("library not listed: %q", tt.Texts())
	}
	for _, label := range []string{"使用此音色", "试听"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if used != "v1" || played != "v1" {
		t.Fatalf("used %q played %q", used, played)
	}
	if err := tt.Click("音色名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("我的声音")
	tt.Frame()
	if err := tt.Click("保存到音色库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if savedName != "我的声音" || b.ai.voiceName != "" {
		t.Fatalf("saved %q, field %q", savedName, b.ai.voiceName)
	}
	// A node already using a library voice offers no second save.
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.ReferenceVoice = "我的声音" })
	tt.Frame()
	if tt.HasText("保存到音色库") || !tt.HasText("音色库：我的声音") {
		t.Fatalf("named node: %q", tt.Texts())
	}
}
