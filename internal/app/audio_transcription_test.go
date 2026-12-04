package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
	"os"
	"path/filepath"
	"strings"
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

func TestLocalTranscriptionSegmentsKeepEntireAudio(t *testing.T) {
	const rate = 8000
	samples := make([]float32, rate*61)
	for i := range samples {
		samples[i] = 0.25
	}
	wav, err := mosstts.EncodeWAV([][]float32{samples, samples}, rate)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := transcriptionChunks(context.Background(), wav)
	if err != nil || len(chunks) != 3 {
		t.Fatalf("segments %d, %v", len(chunks), err)
	}
	frames := 0
	for _, b := range chunks {
		if len(b) > 44+28*16000*2 || binary.LittleEndian.Uint32(b[24:]) != 16000 || binary.LittleEndian.Uint16(b[22:]) != 1 {
			t.Fatal("invalid normalized segment")
		}
		frames += (len(b) - 44) / 2
		if got := int16(binary.LittleEndian.Uint16(b[44:])); got < 8190 || got > 8193 {
			t.Fatalf("mono/resampling changed constant amplitude: %d", got)
		}
	}
	if frames != 61*16000 {
		t.Fatalf("audio lost or duplicated at split: %d frames", frames)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := transcriptionChunks(ctx, wav); err != context.Canceled {
		t.Fatalf("cancelled decoding: %v", err)
	}
	if _, err := transcriptionChunks(context.Background(), []byte("invalid audio")); err == nil {
		t.Fatal("invalid audio accepted")
	}
}

func TestTranscriptionMethodSelectionAndResourceEntry(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.ResourceDir = t.TempDir()
	a.transcription.open = true
	tt.Frame()
	if !tt.HasText("本地模型") || !tt.HasText("管理转写模型") || tt.HasText("开始后会将音频发送给当前 OneBot 模型，可能产生费用") {
		t.Fatal("local transcription method is missing")
	}
	if err := tt.Click("OneBot 在线模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p, err := a.prefStore.Load()
	if err != nil || !p.TranscriptionOnline || !tt.HasText("开始后会将音频发送给当前 OneBot 模型，可能产生费用") {
		t.Fatal("online choice was not saved or disclosed")
	}
	if err := tt.Click("本地模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("管理转写模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.transcription.open || !a.settingsOpen || a.settingsTab != tabResources || a.resources.tab != 6 {
		t.Fatal("resource entry did not reach the transcription tab")
	}
	if tt.HasText("先在「ComfyUI 模型」页连接引擎") {
		t.Fatal("transcription incorrectly requires ComfyUI")
	}
	for _, m := range localresource.ASRModels {
		if !tt.HasText(m.Name) {
			t.Fatalf("missing model %s", m.Name)
		}
	}
}

func TestOnlineTranscriptionKeepsOriginalAudioAndInserts(t *testing.T) {
	provider := &scripted{steps: []func(agent.Request) agent.Message{func(r agent.Request) agent.Message {
		if len(r.Tools) != 0 || len(r.Messages) != 1 || r.Messages[0].Parts[0].Type != "audio" {
			t.Fatal("invalid transcription request")
		}
		return agent.Message{Role: agent.Assistant, Text: "A local test recording"}
	}}}
	a, _ := qaApp(t, provider)
	a.prefs.TranscriptionOnline = true
	conn := a.prefs.AI.Current()
	conn.Protocol = agent.Chat
	conn.Models[0].Capabilities.Input = []string{"audio", "text"}
	wav, _ := mosstts.EncodeWAV([][]float32{make([]float32, 1600)}, 16000)
	file := filepath.Join(t.TempDir(), "recording.wav")
	if err := os.WriteFile(file, wav, 0600); err != nil {
		t.Fatal(err)
	}
	a.transcription.file = file
	a.transcription.start()
	if a.transcription.err != "" || a.transcription.text != "A local test recording" || !bytes.Equal(a.transcription.audio, wav) {
		t.Fatalf("transcription: %q %q", a.transcription.text, a.transcription.err)
	}
	a.transcription.insert()
	if !strings.Contains(a.doc.ed.Doc.PlainText(), "A local test recording") {
		t.Fatal("transcription was not inserted")
	}
}

func TestTranscriptionSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render transcription")
	for _, name := range []string{"transcription-local", "transcription-online", "transcription-resources", "transcription-narrow-result"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.prefs.ResourceDir = t.TempDir()
			a.transcription.open = name != "transcription-resources"
			a.prefs.TranscriptionOnline = name == "transcription-online"
			if name == "transcription-narrow-result" {
				tt.SetSize(640, 420)
				a.transcription.text = strings.Repeat("转写结果，可核对后插入笔记\n", 8)
			}
			if !a.transcription.open {
				a.openSettings(tabResources)
				a.resources.tab = 6
			}
			settle(tt)
			savePNG(t, filepath.Join(dir, name+".png"), tt)
			if name == "transcription-narrow-result" {
				tt.Scroll(320, 350, 0, 10000)
				settle(tt)
				close, ok := tt.Find("关闭")
				if !ok || close.Y < 20 || close.Y+close.H > 400 {
					t.Fatal("small-window transcription controls are not reachable")
				}
				savePNG(t, filepath.Join(dir, name+"-scrolled.png"), tt)
			}
		})
	}
}

func TestLocalTranscriptionInstalledPipeline(t *testing.T) {
	resourceDir, sample := os.Getenv("FREEFOLIO_ASR_TEST_ROOT"), os.Getenv("FREEFOLIO_ASR_TEST_WAV")
	if resourceDir == "" || sample == "" {
		t.Skip("set the ASR resource paths for local panel inference")
	}
	a, _ := newTestApp(t)
	a.prefs.ResourceDir = resourceDir
	a.prefs.TranscriptionModel = "qwen3-asr-1.7b-int8"
	a.resources.ensureResourcesInspected()
	a.transcription.file = sample
	a.transcription.start()
	if a.transcription.busy || a.transcription.err != "" || len(a.transcription.text) < 8 {
		t.Fatalf("local panel result: %q %s", a.transcription.text, a.transcription.err)
	}
	original, err := os.ReadFile(sample)
	if err != nil || !bytes.Equal(original, a.transcription.audio) {
		t.Fatal("local transcription lost the original audio", err)
	}
	text := a.transcription.text
	a.transcription.insert()
	if !strings.Contains(a.doc.ed.Doc.PlainText(), text) {
		t.Fatal("local transcription result was not inserted")
	}
	t.Log(text)
}
