package agent

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"
)

// spaceWorkspace is a space-wide workspace over files, by path, whose
// folders follow from the paths.
func spaceWorkspace(files map[string]string) *EditWorkspace {
	w, _ := NewEditWorkspace(nil, nil)
	isDir := func(p string) bool {
		for f := range files {
			if strings.HasPrefix(f, p+"/") {
				return true
			}
		}
		return false
	}
	w.Load = func(_ context.Context, p string) (string, error) {
		if s, ok := files[p]; ok {
			return s, nil
		}
		return "", errors.New("missing")
	}
	w.Stat = func(_ context.Context, p string) (bool, bool, error) {
		if _, ok := files[p]; ok {
			return true, false, nil
		}
		return isDir(p), isDir(p), nil
	}
	w.List = func(_ context.Context, dir string) ([]DirEntry, error) {
		seen := map[string]bool{}
		var out []DirEntry
		for f := range files {
			rest := f
			if dir != "" {
				var ok bool
				if rest, ok = strings.CutPrefix(f, dir+"/"); !ok {
					continue
				}
			}
			name, more, _ := strings.Cut(rest, "/")
			if !seen[name] {
				seen[name] = true
				out = append(out, DirEntry{Name: name, Dir: more != ""})
			}
		}
		return out, nil
	}
	return w
}

func TestSpaceWideTurnCreatesFilesInMissingFolders(t *testing.T) {
	w := spaceWorkspace(map[string]string{"01_DOCS/a.md": "a\n"})
	if _, err := runEditTool(t, w, "write", `{"path":"02_ASSETS/项目排期甘特图.md","content":"# 排期\n"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := runEditTool(t, w, "write", `{"path":"02_ASSETS/data.csv","content":"a,b\n"}`); err != nil {
		t.Fatal(err)
	}
	changes := w.Changes()
	if len(changes) != 2 || !changes[0].Created || changes[1].Path != "02_ASSETS/项目排期甘特图.md" {
		t.Fatalf("changes %+v", changes)
	}
	text, err := runEditTool(t, w, "list", `{"path":""}`)
	if err != nil || !strings.Contains(text, "01_DOCS/") || !strings.Contains(text, "02_ASSETS/") {
		t.Fatalf("list %q %v", text, err)
	}
	if _, err := runEditTool(t, w, "write", `{"path":"01_DOCS/a.md/x.md","content":"x"}`); err == nil {
		t.Fatal("created a file inside a file")
	}
	if _, err := runEditTool(t, w, "write", `{"path":".freefolio/x.md","content":"x"}`); err == nil {
		t.Fatal("wrote into a hidden folder")
	}
}

func TestSpaceWideTurnStagesDeleteMoveAndMkdir(t *testing.T) {
	w := spaceWorkspace(map[string]string{"old/a.md": "alpha\n", "old/b.md": "beta\n", "gone.md": "x\n"})
	steps := [][2]string{
		{"edit", `{"path":"gone.md","oldString":"x","newString":"y"}`},
		{"delete", `{"path":"gone.md"}`},
		{"move", `{"from":"old","to":"archive/2026"}`},
		{"edit", `{"path":"archive/2026/a.md","oldString":"alpha","newString":"ALPHA"}`},
		{"mkdir", `{"path":"inbox"}`},
		{"write", `{"path":"gone.md","content":"again\n"}`},
	}
	for _, s := range steps {
		if _, err := runEditTool(t, w, s[0], s[1]); err != nil {
			t.Fatalf("%s %s: %v", s[0], s[1], err)
		}
	}
	ops := w.Ops()
	if len(ops) != 3 || ops[0] != (FileOp{Kind: FileDelete, Path: "gone.md"}) || ops[1] != (FileOp{Kind: FileMove, Path: "old", To: "archive/2026"}) || ops[2].Kind != FileMkdir {
		t.Fatalf("ops %+v", ops)
	}
	changes := w.Changes()
	if len(changes) != 2 || changes[0].Path != "gone.md" || !changes[0].Created || changes[1].Path != "old/a.md" || changes[1].After != "ALPHA\n" {
		t.Fatalf("changes %+v", changes)
	}
	if _, err := runEditTool(t, w, "read", `{"path":"old/b.md"}`); err == nil {
		t.Fatal("read a moved file at its old path")
	}
	text, err := runEditTool(t, w, "read", `{"path":"archive/2026/b.md"}`)
	if err != nil || !strings.Contains(text, "1: beta") {
		t.Fatalf("read moved file %q %v", text, err)
	}
	listed, _ := runEditTool(t, w, "list", `{"path":""}`)
	if strings.Contains(listed, "old/") || !strings.Contains(listed, "archive/") || !strings.Contains(listed, "inbox/") {
		t.Fatalf("list %q", listed)
	}
	if _, err := runEditTool(t, w, "move", `{"from":"inbox","to":"archive/2026"}`); err == nil {
		t.Fatal("moved onto an existing folder")
	}
}

func TestSpaceWidePatchDeletesAndRenamesAtomically(t *testing.T) {
	w := spaceWorkspace(map[string]string{"a.md": "one\n", "b.md": "two\n"})
	patch := "*** Begin Patch\n*** Update File: a.md\n*** Move to: notes/a.md\n@@\n-one\n+uno\n*** Delete File: b.md\n*** Delete File: missing.md\n*** End Patch"
	if err := w.Patch(patch); err == nil || len(w.Ops()) != 0 || len(w.Changes()) != 0 {
		t.Fatal("a failing patch left staged changes")
	}
	if err := w.Patch(strings.Replace(patch, "*** Delete File: missing.md\n", "", 1)); err != nil {
		t.Fatal(err)
	}
	ops := w.Ops()
	if len(ops) != 2 || ops[0].To != "notes/a.md" || ops[1].Path != "b.md" || path.Base(w.Changes()[0].Path) != "a.md" {
		t.Fatalf("ops %+v changes %+v", ops, w.Changes())
	}
}

func TestScopedTurnKeepsFileOperationsOut(t *testing.T) {
	w, _ := NewEditWorkspace([]EditFile{{"a.md", "one\n"}}, nil)
	for _, tool := range w.Tools(nil) {
		if tool.Spec.Name == "delete" || tool.Spec.Name == "move" {
			t.Fatal("a scoped turn offers file operations")
		}
	}
	if err := w.Patch("*** Begin Patch\n*** Delete File: a.md\n*** End Patch"); err == nil {
		t.Fatal("a scoped turn deleted a file")
	}
}
