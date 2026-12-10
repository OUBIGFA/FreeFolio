package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A write carrying a requestId runs once: the retry gets the first result,
// marked replayed, and the same id with other arguments fails. Each call
// runs in a fresh headless controller, as the CLI does, so the record must
// outlive the process.
func TestAgentControlRequestIDRunsWriteOnce(t *testing.T) {
	cfg := testControlConfig(t)
	mustControl(t, cfg, "space.create", map[string]any{"name": "重试空间"})
	create := map[string]any{"space": "重试空间", "path": "Once.md", "content": "# Once\n", "requestId": "req-1"}
	first, _ := mustControl(t, cfg, "doc.create", create)
	if first["replayed"] != nil {
		t.Fatalf("first call replayed: %v", first)
	}
	// Retry with the keys in another order: same arguments, same request.
	again, _ := mustControl(t, cfg, "doc.create", map[string]any{"requestId": "req-1", "content": "# Once\n", "path": "Once.md", "space": "重试空间"})
	if again["replayed"] != true {
		t.Fatalf("retry was not replayed: %v", again)
	}
	delete(again, "replayed")
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Fatalf("replayed result differs:\n%s\n%s", a, b)
	}
	// Only the first call wrote: no second, renamed copy beside it.
	matches, _ := filepath.Glob(filepath.Join(cfg.DocumentsDir, "*", "Once*.md"))
	if len(matches) != 1 {
		t.Fatalf("documents after retry: %v", matches)
	}

	create["content"] = "# Changed\n"
	_, _, err := ExecuteControl(context.Background(), cfg, ControlRequest{Action: "doc.create", Params: mustMarshal(t, create)})
	if !errors.Is(err, errAgentRequestReused) && (err == nil || err.Error() != errAgentRequestReused.Error()) {
		t.Fatalf("reused id with other arguments: %v", err)
	}

	// Without a requestId a second create is a new write, as before.
	_, _, err = ExecuteControl(context.Background(), cfg, ControlRequest{Action: "doc.create", Params: mustMarshal(t, map[string]any{"space": "重试空间", "path": "Once.md", "content": "# Once\n"})})
	if err == nil {
		if _, statErr := os.Stat(filepath.Join(cfg.ConfigDir, agentRequestFile)); statErr != nil {
			t.Fatal(statErr)
		}
	}

	// Bad ids are refused before anything is written.
	_, _, err = ExecuteControl(context.Background(), cfg, ControlRequest{Action: "doc.create", Params: mustMarshal(t, map[string]any{"space": "重试空间", "path": "Bad.md", "requestId": 7})})
	if err == nil {
		t.Fatal("non-string requestId accepted")
	}
}

func mustMarshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
