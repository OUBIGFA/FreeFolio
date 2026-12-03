package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestClipperCreateAppendDailyAndDuplicateURL(t *testing.T) {
	cfg := testControlConfig(t)
	ping, _ := mustControl(t, cfg, "clip.ping", nil)
	if ping["hostName"] != "com.freefolio.clipper" {
		t.Fatal(ping)
	}
	first, _ := mustControl(t, cfg, "clip.save", map[string]any{"title": "Article", "content": "# Article\n\nBody", "frontmatter": map[string]any{"source": "https://example.org/article?utm_source=test"}})
	rel := first["path"].(string)
	mustControl(t, cfg, "clip.save", map[string]any{"mode": "append", "path": rel, "content": "Added"})
	read, _ := mustControl(t, cfg, "doc.read", map[string]any{"path": rel})
	b, _ := json.Marshal(read)
	if !strings.Contains(string(b), "Added") || !strings.Contains(string(b), "Body") {
		t.Fatal(string(b))
	}
	check, _ := mustControl(t, cfg, "clip.checkUrl", map[string]any{"url": "https://example.org/article"})
	if len(check["matches"].([]any)) != 1 {
		t.Fatal(check)
	}
	mustControl(t, cfg, "clip.save", map[string]any{"mode": "daily", "content": "Today's clip"})
	raw := json.RawMessage(`{"mode":"append","path":"../../outside.md","content":"bad"}`)
	if _, _, err := ExecuteControl(context.Background(), cfg, ControlRequest{Action: "clip.save", Params: raw}); err == nil {
		t.Fatal("outside path accepted")
	}
}

func TestClipperOrganizeSavedNote(t *testing.T) {
	cfg := testControlConfig(t)
	first, _ := mustControl(t, cfg, "clip.save", map[string]any{"title": "Clip", "content": "Body"})
	result, _ := mustControl(t, cfg, "clip.organize", map[string]any{"path": first["path"], "tags": []string{"work", "web"}})
	if result["path"] != first["path"] {
		t.Fatal(result)
	}
	read, _ := mustControl(t, cfg, "doc.read", map[string]any{"path": first["path"]})
	raw, _ := json.Marshal(read)
	if !strings.Contains(string(raw), "work") {
		t.Fatal(string(raw))
	}
}
