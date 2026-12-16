package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
)

const otherSpaceDatabase = "---\nicon: 📋\n---\n\n# 需求\n\n<!-- arcmd-db:schema\n{\n  \"title\": \"需求\",\n  \"views\": [{\"id\": \"view_gantt\", \"type\": \"timeline\"}]\n}\n-->\n"

func writeSpaceFile(t *testing.T, root, rel, text string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func jsonArgs(t *testing.T, v map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Every other space is the conversation's without asking: it reads their
// full source, a database's too, and changes their files by full local
// path, reviewed, applied and reverted with its own space's.
func TestOneBotChangesOtherSpaces(t *testing.T) {
	fake := &scripted{}
	app, _ := qaApp(t, fake)
	app.trashFile = os.RemoveAll
	current := app.state.ActiveSpace()
	other := app.state.Add("B", t.TempDir())
	database := writeSpaceFile(t, other.Root, "04-数据库/需求.db.md", otherSpaceDatabase)
	notes := writeSpaceFile(t, other.Root, "notes.md", "# Notes\n\nold line\n")
	old := writeSpaceFile(t, other.Root, "old.md", "# Old\n")
	created := filepath.Join(other.Root, "new.txt")
	writeSpaceFile(t, current.Root, "Own.db.md", otherSpaceDatabase)
	fake.steps = []func(agent.Request) agent.Message{
		call("read", `{"path":"Own.db.md"}`),
		call(agent.ToolReference, jsonArgs(t, map[string]any{"action": "read", "path": database})),
		call("read", jsonArgs(t, map[string]any{"path": database})),
		call("edit", jsonArgs(t, map[string]any{"path": database, "oldString": `"id": "view_gantt"`, "newString": `"id": "view_plan"`})),
		call("edit", jsonArgs(t, map[string]any{"path": notes, "oldString": "old line", "newString": "new line"})),
		call("write", jsonArgs(t, map[string]any{"path": created, "content": "hello\n"})),
		call("delete", jsonArgs(t, map[string]any{"path": old})),
		call("write", jsonArgs(t, map[string]any{"path": "draft.md", "content": "# Local\n"})),
		reply("已修改"),
	}
	app.qa.ask(current.ID, "参考 B 的数据库视图修改", nil)
	turn := app.qa.qaSession(current.ID).turns[0]
	for _, st := range turn.steps {
		if st.failed {
			t.Fatalf("%s failed: %s", st.call.Name, st.result)
		}
	}
	if turn.err != nil || turn.edit == nil || len(turn.steps) < 2 {
		t.Fatalf("turn: %v %+v", turn.err, turn.steps)
	}
	for _, st := range turn.steps[:3] {
		if !strings.Contains(st.result, "arcmd-db:schema") || !strings.Contains(st.result, "view_gantt") {
			t.Fatalf("%s showed no database source: %s", st.call.Name, st.result)
		}
	}
	if err := app.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	read := func(full string) string {
		data, _ := os.ReadFile(full)
		return string(data)
	}
	if !strings.Contains(read(database), "view_plan") || !strings.Contains(read(notes), "new line") || read(created) != "hello\n" {
		t.Fatalf("other space not changed: %q %q %q", read(database), read(notes), read(created))
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("deleted file stayed in the other space")
	}
	if read(filepath.Join(current.Root, "draft.md")) != "# Local\n" {
		t.Fatal("own space file missing")
	}
	app.qa.revertOneBotCandidate(turn.edit, turn.edit.Candidates[0])
	for _, ch := range turn.edit.Candidates[0].Changes {
		if ch.Status != "reverted" {
			t.Fatalf("%s: %s %s", ch.Path, ch.Status, ch.Error)
		}
	}
	if read(database) != otherSpaceDatabase || !strings.Contains(read(notes), "old line") || read(old) != "# Old\n" {
		t.Fatalf("revert left the other space changed: %q %q", read(database), read(notes))
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatal("created file stayed after revert")
	}
}

func TestOneBotReferenceScope(t *testing.T) {
	app, _ := qaApp(t, &scripted{})
	current := app.state.ActiveSpace()
	other := app.state.Add("B", t.TempDir())
	app.state.Add("C", t.TempDir())
	writeSpaceFile(t, other.Root, "Template.custom", "Title\nBody")
	writeSpaceFile(t, other.Root, "docs/Guide.md", "# Guide\n\n## Steps\n\nSee [[Template]]\n")
	writeSpaceFile(t, other.Root, ".git/config", "secret")
	tools := app.qa.referenceTools(current.ID, false)
	if len(tools) != 1 || !strings.Contains(string(tools[0].Spec.Parameters), `"C"`) {
		t.Fatal("other spaces not all open")
	}
	tool := tools[0]
	for _, args := range []string{`{"space":"X","action":"list"}`, `{"space":"B","action":"write"}`, `{"space":"B","action":"list","path":".."}`, `{"space":"B","action":"read","path":".git/config"}`, `{"space":"B","action":"read","path":"../Template.custom"}`} {
		if _, err := tool.Run(t.Context(), []byte(args)); err == nil {
			t.Fatal(args)
		}
	}
	for args, want := range map[string]string{
		`{"space":"B","action":"read","path":"Template.custom","start_line":2}`: "Body",
		`{"space":"B","action":"grep","query":"Steps"}`:                         "Guide.md",
		`{"space":"B","action":"outline","path":"docs/Guide.md"}`:               "Steps",
		`{"space":"B","action":"list","path":"docs"}`:                           "Guide.md",
		`{"space":"B","action":"glob","path":"**/*.md"}`:                        "Guide",
		`{"space":"B","action":"links","path":"docs/Guide.md"}`:                 "Template",
	} {
		text, err := tool.Run(t.Context(), []byte(args))
		if err != nil || !strings.Contains(text, want) {
			t.Fatalf("%s: %q %v", args, text, err)
		}
	}
	full := filepath.Join(other.Root, "Template.custom")
	escaped := strings.ReplaceAll(strings.ReplaceAll(full, `\`, `\`), "_", `\_`)
	for _, p := range []string{full, `"` + escaped + `"`, filepath.ToSlash(full)} {
		text, err := tool.Run(t.Context(), []byte(jsonArgs(t, map[string]any{"space": "C", "action": "read", "path": p})))
		if err != nil || !strings.Contains(text, "Body") || !strings.Contains(text, `"B"`) {
			t.Fatalf("%s: %q %v", p, text, err)
		}
	}
}
