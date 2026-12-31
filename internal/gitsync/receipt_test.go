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

func TestGitConfirmationAndPullPreserveUnicodePaths(t *testing.T) {
	root, remote, g, b := repository(t)
	ctx := context.Background()
	path := "资料/计划\u00a0与\u200b总结-👩‍💻.md"
	put(t, root, path, "first\n")
	fixtureGit(t, root, "add", "--", path)
	fixtureGit(t, root, "commit", "-m", "add note")
	fixtureGit(t, root, "push", "origin", "main")
	files, err := g.ConfirmedFiles(ctx, root, b)
	if err != nil || files[path] == "" || files["note.md"] == "" {
		t.Fatalf("one Unicode path invalidated confirmation: %v %v", files, err)
	}
	peer := t.TempDir()
	fixtureGit(t, peer, "clone", "-b", "main", remote, ".")
	put(t, peer, path, "second\n")
	fixtureGit(t, peer, "commit", "-am", "update")
	fixtureGit(t, peer, "push", "origin", "main")
	if merge, err := g.Pull(ctx, root, b); err != nil || merge != nil {
		t.Fatalf("pull: %v %v", merge, err)
	}
	filesAfter, err := g.ConfirmedFiles(ctx, root, b)
	if err != nil || filesAfter[path] == "" || filesAfter[path] == files[path] {
		t.Fatalf("updated file was not confirmed: %v %v", filesAfter, err)
	}
}
