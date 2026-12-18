package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
)

func toolArgs(m map[string]string) string {
	data, _ := json.Marshal(m)
	return string(data)
}

func TestOneBotMoveAndRenameUsesFinalDestination(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	source := writeSpaceFile(t, sp.Root, "Notes/old.md", "original\n")
	taken := writeSpaceFile(t, sp.Root, "Archive/taken.md", "existing\n")
	if _, err := a.oneBotMovePath(sp, "Notes/old.md", "Archive/taken"); err == nil {
		t.Fatal("expected a conflict after restoring the Markdown extension")
	}
	check := func(file, want string) {
		t.Helper()
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("%s: got %q, %v, want %q", file, data, err, want)
		}
	}
	check(source, "original\n")
	check(taken, "existing\n")
	other := writeSpaceFile(t, sp.Root, "Archive/old.md", "unrelated\n")
	to, err := a.oneBotMovePath(sp, "Notes/old.md", "Archive/new")
	if err != nil || to != "Archive/new.md" {
		t.Fatalf("move to a free name: %q, %v", to, err)
	}
	check(other, "unrelated\n")
	check(filepath.Join(sp.Root, to), "original\n")
	if _, err := a.oneBotMovePath(sp, to, "Notes/old.md"); err != nil {
		t.Fatal(err)
	}
	check(source, "original\n")
}

// A conversation turn may create files in folders that do not exist yet,
// edit plain text files, and delete, move and create files and folders of
// its space; applying does them all and reverting takes them back.
func TestOneBotSpaceTurnManagesFilesAndFolders(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	a.trashFile = func(p string) error { return os.RemoveAll(p) }
	r := root(a)
	for rel, text := range map[string]string{"Old.md": "# Old\n\nbye\n", "Notes/a.md": "# A\n\nalpha\n", "data.csv": "name,qty\napple,1\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(r, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	spaceID := a.state.ActiveSpace().ID
	fake.steps = []func(agent.Request) agent.Message{
		call("write", toolArgs(map[string]string{"path": "02_ASSETS/项目排期甘特图.md", "content": "# 项目排期\n\n```mermaid\ngantt\n```\n"})),
		call("edit", toolArgs(map[string]string{"path": "data.csv", "oldString": "apple,1", "newString": "apple,2"})),
		call("delete", toolArgs(map[string]string{"path": "Old.md"})),
		call("move", toolArgs(map[string]string{"from": "Notes", "to": "Archive/Notes"})),
		call("mkdir", toolArgs(map[string]string{"path": "Inbox"})),
		reply("已整理"),
	}
	a.qa.ask(spaceID, "整理空间并新建排期", nil)
	turn := a.qa.qaSession(spaceID).turns[0]
	if turn.err != nil || turn.edit == nil {
		var failed []string
		for _, st := range turn.steps {
			if st.failed {
				failed = append(failed, st.call.Name+": "+st.result)
			}
		}
		t.Fatalf("turn: err=%v edit=%v failed=%q", turn.err, turn.edit != nil, failed)
	}
	changes := turn.edit.Candidates[0].Changes
	if len(changes) != 5 {
		t.Fatalf("changes %d: %+v", len(changes), changes)
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	read := func(rel string) string {
		data, _ := os.ReadFile(filepath.Join(r, filepath.FromSlash(rel)))
		return string(data)
	}
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(r, filepath.FromSlash(rel)))
		return err == nil
	}
	if !strings.Contains(read("02_ASSETS/项目排期甘特图.md"), "gantt") || read("data.csv") != "name,qty\napple,2\n" ||
		exists("Old.md") || exists("Notes") || !exists("Archive/Notes/a.md") || !exists("Inbox") {
		t.Fatalf("applied: csv=%q old=%v notes=%v archive=%v inbox=%v", read("data.csv"), exists("Old.md"), exists("Notes"), exists("Archive/Notes/a.md"), exists("Inbox"))
	}
	for _, ch := range changes {
		if ch.Status != "saved" {
			t.Fatalf("%s %s: %q %q", ch.Operation.Kind, ch.Path, ch.Status, ch.Error)
		}
	}
	a.qa.revertOneBotCandidate(turn.edit, turn.edit.Candidates[0])
	for _, ch := range changes {
		if ch.Status != "reverted" {
			t.Fatalf("revert %s %s: %q %q", ch.Operation.Kind, ch.Path, ch.Status, ch.Error)
		}
	}
	if read("data.csv") != "name,qty\napple,1\n" || !exists("Old.md") || !exists("Notes/a.md") || exists("Inbox") || exists("02_ASSETS/项目排期甘特图.md") {
		t.Fatalf("reverted: csv=%q old=%v notes=%v inbox=%v", read("data.csv"), exists("Old.md"), exists("Notes/a.md"), exists("Inbox"))
	}
}
