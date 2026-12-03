package gitsync

import (
	"context"
	"testing"
)

func TestConfirmedFilesUsesRemoteCommitNotLocalHead(t *testing.T) {
	root, _, g, b := repository(t)
	files, err := g.ConfirmedFiles(context.Background(), root, b)
	if err != nil || files["note.md"] == "" {
		t.Fatalf("confirmation %v %v", files, err)
	}
	put(t, root, "note.md", "unpublished\n")
	fixtureGit(t, root, "add", "note.md")
	fixtureGit(t, root, "commit", "-m", "local only")
	files, err = g.ConfirmedFiles(context.Background(), root, b)
	if err != nil {
		t.Fatal(err)
	}
	if files["note.md"] != "" {
		t.Fatal("local commit marked remote-confirmed")
	}
}

func TestConfirmedFilesRejectsAssumeUnchangedWorkingEdit(t *testing.T) {
	root, _, g, b := repository(t)
	fixtureGit(t, root, "update-index", "--assume-unchanged", "note.md")
	put(t, root, "note.md", "unpublished editing\n")
	files, err := g.ConfirmedFiles(context.Background(), root, b)
	if err != nil {
		t.Fatal(err)
	}
	if files["note.md"] != "" {
		t.Fatal("index shortcut falsely confirmed edited bytes")
	}
}
