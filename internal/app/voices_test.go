package app

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// testWAV is a mono 16-bit PCM WAV, seconds long at 16 kHz.
func testWAV(seconds float64) []byte {
	frames := int(seconds * 16000)
	data := make([]byte, 44+frames*2)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 16000)
	binary.LittleEndian.PutUint32(data[28:], 32000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(frames*2))
	return data
}

// A speech node's reference audio saved to the library can be used by
// another node, on any board: it gets its own copy, so removing the voice
// from the library leaves the board working.
func TestVoiceLibrarySaveUseAndDelete(t *testing.T) {
	a, tt := newTestApp(t)
	a.trashFile = os.Remove
	a.newWhiteboard("")
	tt.Frame()
	d, b := a.doc, a.doc.board
	o := a.boardOptionsWith(nil, d)
	mossNode := func() string {
		id := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{600, 360}, o)
		e := b.Scene.ElementByID(id)
		n := whiteboard.AINodeOf(e)
		n.Connection, n.Model = "local-moss", "moss-tts-nano"
		_ = whiteboard.SetAINode(e, n)
		return id
	}
	first, second := mossNode(), mossNode()
	if err := vault.Write(root(a), "assets/narrator.wav", string(testWAV(4))); err != nil {
		t.Fatal(err)
	}
	if err := b.SetAIReferenceAudio(first, "assets/narrator.wav"); err != nil {
		t.Fatal(err)
	}

	var saveErr error
	saved := false
	a.boardAI.saveVoice(d, first, "旁白", func(err error) { saveErr, saved = err, true })
	settle(tt)
	if !saved || saveErr != nil {
		t.Fatalf("save: done=%v err=%v", saved, saveErr)
	}
	voices := a.boardAI.boardVoices()
	if len(voices) != 1 || voices[0].Name != "旁白" || voices[0].Seconds < 3.9 {
		t.Fatalf("library %+v", voices)
	}
	if n := whiteboard.AINodeOf(b.Scene.ElementByID(first)); n.Params.ReferenceVoice != "旁白" {
		t.Fatalf("saved node not named: %+v", n.Params)
	}
	a.boardAI.saveVoice(d, first, "旁白", func(err error) { saveErr = err })
	settle(tt)
	if saveErr == nil || saveErr.Error() != "已有同名音色" {
		t.Fatalf("duplicate name: %v", saveErr)
	}

	a.boardAI.useVoice(d, second, voices[0].ID)
	settle(tt)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(second))
	if n.Params.ReferenceVoice != "旁白" || n.Params.ReferenceAudio == "" || n.Params.ReferenceAudio == "assets/narrator.wav" {
		t.Fatalf("used voice: %+v", n.Params)
	}
	full, err := boardAttachmentPath(d, n.Params.ReferenceAudio)
	if err != nil {
		t.Fatal(err)
	}

	a.boardAI.deleteVoice(voices[0].ID)
	settle(tt)
	if len(a.boardAI.boardVoices()) != 0 {
		t.Fatal("voice still listed after delete")
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatalf("the board's copy went with the library voice: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.cfg.ConfigDir, "voices", "voices.json")); err != nil {
		t.Fatal(err)
	}
}
