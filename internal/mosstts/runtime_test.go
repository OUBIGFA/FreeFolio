package mosstts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOptionsRejectInvalidAndKeepDefaults(t *testing.T) {
	o, err := ParseOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.Threads != 4 || o.MaxFrames != 375 || o.ChunkTokens != 75 || o.Mode != "fixed" {
		t.Fatalf("bad defaults: %+v", o)
	}
	for _, v := range []map[string]any{{"threads": 0}, {"mode": "other"}, {"text_temperature": 0}, {"audio_top_p": 2}, {"unknown": 1}, {"max_frames": 100000}} {
		if _, err := ParseOptions(v); err == nil {
			t.Fatalf("accepted %+v", v)
		}
	}
}

func TestSynthesisCancellationBeforeLoading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Synthesize(ctx, "missing", "missing", Request{Text: "hello"}, nil); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

// Opt-in real ONNX inference checks both preset and cloned voices. The result
// stays in an isolated validation directory and is never written into notes.
func TestRealInference(t *testing.T) {
	dir, dll := os.Getenv("FREEFOLIO_MOSS_MODELS"), os.Getenv("FREEFOLIO_MOSS_ORT")
	if dir == "" || dll == "" {
		t.Skip("set model and runtime paths for real inference")
	}
	ctx := t.Context()
	b, err := Synthesize(ctx, dir, dll, Request{Text: "你好，这是语音测试。", Voice: "Junhao", Seed: 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 48000 {
		t.Fatalf("unexpected audio length %d", len(b))
	}
	if _, err = ReferencePCM(b); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("FREEFOLIO_MOSS_OUTPUT"); out != "" {
		if err = os.WriteFile(filepath.Join(out, "moss-preset.wav"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	clone, err := Synthesize(ctx, dir, dll, Request{Text: "欢迎使用本地语音。", Reference: b, Seed: 9, Options: map[string]any{"mode": "full"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReferencePCM(clone); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("FREEFOLIO_MOSS_OUTPUT"); out != "" {
		if err = os.WriteFile(filepath.Join(out, "moss-clone.wav"), clone, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRealLongText(t *testing.T) {
	dir, dll := os.Getenv("FREEFOLIO_MOSS_MODELS"), os.Getenv("FREEFOLIO_MOSS_ORT")
	if dir == "" || dll == "" {
		t.Skip("set model and runtime paths")
	}
	segments := 0
	b, err := Synthesize(t.Context(), dir, dll, Request{Text: "你好，这是第一段。欢迎，这是第二段。", Options: map[string]any{"mode": "fixed", "chunk_tokens": 8, "streaming": false}}, func(_, total int) { segments = total })
	if err != nil {
		t.Fatal(err)
	}
	if segments < 2 || len(b) < 48000 {
		t.Fatal("long input did not produce complete audio segments")
	}
}

func TestRealFrameLimitIsNotSuccess(t *testing.T) {
	dir, dll := os.Getenv("FREEFOLIO_MOSS_MODELS"), os.Getenv("FREEFOLIO_MOSS_ORT")
	if dir == "" || dll == "" {
		t.Skip("set model and runtime paths")
	}
	b, err := Synthesize(t.Context(), dir, dll, Request{Text: "你好，这是语音测试。", Options: map[string]any{"mode": "greedy", "max_frames": 1}}, nil)
	if err == nil || !strings.Contains(err.Error(), "frame limit") || len(b) != 0 {
		t.Fatalf("incomplete speech published: %d bytes, %v", len(b), err)
	}
}
