package localresource

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestASRCatalogAndMissingResources(t *testing.T) {
	for _, id := range []string{"sensevoice-small-int8", "qwen3-asr-1.7b-int8", "qwen3-asr-0.6b-int8", "whisper-small-int8"} {
		pack, ok := ASRModel(id)
		if !ok || pack.ResourceTab() != 6 {
			t.Fatalf("missing transcription model %s", id)
		}
		download, err := PackDownload(pack)
		if err != nil || len(download.Files) <= len(pack.Files) {
			t.Fatalf("model lacks runtime: %s %v", id, err)
		}
		for _, f := range download.Files {
			if len(f.SHA) != 64 || f.Size <= 0 || !strings.HasPrefix(f.URL, "https://") {
				t.Fatalf("unverified file %+v", f)
			}
		}
		if _, err := Transcribe(context.Background(), t.TempDir(), id, [][]byte{{1}}, nil); err == nil {
			t.Fatal("missing resources accepted")
		}
	}
}

func TestASRResultValidation(t *testing.T) {
	for _, raw := range []string{"", "not json", `{}`, `{"text":12}`, `{"text":"hello"} garbage`} {
		if _, err := parseASRResults([]byte(raw), 1); err == nil {
			t.Fatalf("accepted invalid result %s", raw)
		}
	}
	text, err := parseASRResults([]byte("{\"text\":\"你好\"}\n{\"text\":\"hello\"}\n"), 2)
	if err != nil || text != "你好\nhello" {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := parseASRResults([]byte(`{"text":"incomplete"}`), 2); err == nil {
		t.Fatal("partial result accepted")
	}
}

// Opt-in real inference uses downloaded, checksum-verified models and a public
// upstream speech sample. Normal tests neither download nor access user data.
func TestASRInstalledModels(t *testing.T) {
	root, sample := os.Getenv("FREEFOLIO_ASR_TEST_ROOT"), os.Getenv("FREEFOLIO_ASR_TEST_WAV")
	if root == "" || sample == "" {
		t.Skip("set FREEFOLIO_ASR_TEST_ROOT and FREEFOLIO_ASR_TEST_WAV for real inference")
	}
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, pack := range ASRModels {
		t.Run(pack.ID, func(t *testing.T) {
			download, err := PackDownload(pack)
			if err != nil {
				t.Fatal(err)
			}
			if err := InstallPack(context.Background(), root, download, nil); err != nil {
				t.Fatal("resource download/verification failed", err)
			}
			// Two segments exercise the real runner's ordered multi-result JSON.
			completed := 0
			text, err := Transcribe(context.Background(), filepath.Clean(root), pack.ID, [][]byte{data, data}, func(done, total int) {
				if total != 2 || done < completed {
					t.Fatal("invalid transcription progress")
				}
				completed = done
			})
			if err != nil || len(strings.TrimSpace(text)) < 8 {
				t.Fatalf("transcription = %q, %v", text, err)
			}
			lines := strings.Split(text, "\n")
			if completed != 2 || len(lines) != 2 || lines[0] != lines[1] {
				t.Fatalf("batch lost or changed a segment: %q", text)
			}
			t.Log(text)
		})
	}
}

func TestASRInstalledCancellation(t *testing.T) {
	root, sample := os.Getenv("FREEFOLIO_ASR_TEST_ROOT"), os.Getenv("FREEFOLIO_ASR_TEST_WAV")
	if root == "" || sample == "" {
		t.Skip("set the ASR test resource paths for real cancellation")
	}
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var timer *time.Timer
	text, err := Transcribe(ctx, root, "qwen3-asr-1.7b-int8", [][]byte{data}, func(done, total int) {
		if done == 0 {
			timer = time.AfterFunc(100*time.Millisecond, cancel)
		}
	})
	if timer != nil {
		timer.Stop()
	}
	if err != context.Canceled || text != "" {
		t.Fatalf("cancelled inference published output: %q, %v", text, err)
	}
}
