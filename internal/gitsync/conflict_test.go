package gitsync

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the three versions in separate real Git commits. The gap separates
// two conflicting regions and the last remote change merges automatically.
func conflictedNote(t *testing.T) (string, string, *Git, Binding, *Merge) {
	t.Helper()
	root, remote, g, b := repository(t)
	base := "heading\none\na\nb\nc\nd\ne\nf\ntwo\ng\nh\ni\nj\nk\nend\n"
	put(t, root, "note.md", base)
	fixtureGit(t, root, "commit", "-am", "base")
	fixtureGit(t, root, "push")
	other := filepath.Join(filepath.Dir(root), "other")
	fixtureGit(t, root, "clone", "-b", "main", remote, other)
	put(t, other, "note.md", strings.NewReplacer("one", "remote one", "two", "remote two", "end", "remote end").Replace(base))
	fixtureGit(t, other, "commit", "-am", "remote")
	fixtureGit(t, other, "push")
	put(t, root, "note.md", strings.NewReplacer("one", "local one", "two", "local two").Replace(base))
	fixtureGit(t, root, "commit", "-am", "local")
	p, err := g.Pull(t.Context(), root, b)
	if err != nil || p == nil || len(p.Conflicts) != 1 {
		t.Fatal("expected one isolated conflict", p, err)
	}
	return root, remote, g, b, p
}

func TestReadyMergeAndResolvedPreview(t *testing.T) {
	root, remote, g, b, p := conflictedNote(t)
	ctx := t.Context()
	versions, err := g.ConflictVersions(ctx, root, "note.md")
	if err != nil || len(versions.Blocks) != 2 || !strings.Contains(versions.Blocks[0].Local, "local") || !strings.Contains(versions.Blocks[1].Remote, "remote") || !strings.Contains(versions.Tail, "remote end") {
		t.Fatalf("incorrect conflict locations: %+v %v", versions, err)
	}
	if err := g.Resolve(ctx, root, "note.md", "local", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := g.ConflictVersions(ctx, root, "note.md"); err != nil {
		t.Errorf("cannot reopen the selected result: %v", err)
	}
	if err := g.Push(ctx, root, b); err == nil || errors.Is(err, ErrConflict) {
		t.Errorf("ready merge must ask to finish, got %v", err)
	}
	put(t, root, "unrelated.md", "keep editing\n")
	if err := g.FinishMerge(ctx, root, b); err != nil {
		t.Fatal("unrelated edit stranded a resolved merge", err)
	}
	if err := g.Push(ctx, root, b); err != nil {
		t.Fatal(err)
	}
	if fixtureGit(t, root, "rev-parse", "HEAD") != fixtureGit(t, remote, "rev-parse", "main") || !strings.Contains(fixtureGit(t, remote, "show", "main:note.md"), "local one") {
		t.Fatal("chosen version did not reach remote")
	}
	if _, err := os.Stat(p.Worktree); !errors.Is(err, os.ErrNotExist) || fixtureGit(t, root, "status", "--porcelain") != "?? unrelated.md" {
		t.Fatal("merge not cleaned up or unrelated edit lost", err)
	}
}

func TestDeleteAndBinaryMergeChoices(t *testing.T) {
	root, remote, g, b := repository(t)
	put(t, root, "asset.bin", "\x00base")
	fixtureGit(t, root, "add", "asset.bin")
	fixtureGit(t, root, "commit", "-m", "binary")
	fixtureGit(t, root, "push")
	other := filepath.Join(filepath.Dir(root), "peer")
	fixtureGit(t, root, "clone", "-b", "main", remote, other)
	put(t, other, "asset.bin", "\x00remote")
	put(t, other, "note.md", "first edition\n")
	fixtureGit(t, other, "commit", "-am", "remote")
	fixtureGit(t, other, "push")
	put(t, root, "asset.bin", "\x00local")
	fixtureGit(t, root, "rm", "note.md")
	fixtureGit(t, root, "commit", "-am", "local deletion")
	ctx := t.Context()
	p, err := g.Pull(ctx, root, b)
	if err != nil || p == nil || p.Remaining() != 2 {
		t.Fatal(p, err)
	}
	v, err := g.ConflictVersions(ctx, root, "asset.bin")
	if err != nil || !v.Binary || len(v.Blocks) != 0 {
		t.Fatal("binary entered text comparison", v, err)
	}
	if err = g.ResolveReviewed(ctx, root, "asset.bin", "remote", "", [4]string{}); err == nil {
		t.Fatal("accepted a stale review")
	}
	if err = g.ResolveReviewed(ctx, root, "asset.bin", "remote", "", v.IDs); err != nil {
		t.Fatal(err)
	}
	v, err = g.ConflictVersions(ctx, root, "note.md")
	if err != nil || v.LocalExists || !v.RemoteExists || len(v.Blocks) != 1 || !strings.Contains(v.Blocks[0].Remote, "edition") {
		t.Fatal(v, err)
	}
	if err = g.ResolveReviewed(ctx, root, "note.md", "local", "", v.IDs); err != nil {
		t.Fatal(err)
	}
	if err = g.FinishMerge(ctx, root, b); err != nil {
		t.Fatal(err)
	}
	if err = g.Push(ctx, root, b); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "asset.bin")); err != nil || string(data) != "\x00remote" {
		t.Fatal(data, err)
	}
	if got := fixtureGit(t, remote, "ls-tree", "--name-only", "main", "--", "note.md"); got != "" {
		t.Fatal("file deletion was lost", got)
	}
}

func TestConflictGraphemesAndOmittedText(t *testing.T) {
	root := t.TempDir()
	g := &Git{StateDir: t.TempDir()}
	p := &Merge{Root: root, Worktree: root}
	if err := os.MkdirAll(g.mergeDir(root), 0700); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("相同的正文", 1000)
	local := "周三发布中文说明，" + long + "图标👩🏽‍💻"
	remote := "周五发布中英文说明，" + long + "图标👩🏻‍💻"
	v := Versions{Blocks: []ConflictBlock{{Local: local, Remote: remote}}}
	if err := g.refineConflicts(t.Context(), p, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Blocks) != 2 {
		t.Fatal("distant changes were not separated", len(v.Blocks))
	}
	var l, r strings.Builder
	for _, b := range v.Blocks {
		l.WriteString(b.Before + b.Local)
		r.WriteString(b.Before + b.Remote)
	}
	if l.String()+v.Tail != local || r.String()+v.Tail != remote {
		t.Fatal("hidden text changed")
	}
	changed := func(parts []ConflictSpan) string {
		var s strings.Builder
		for _, p := range parts {
			if strings.Contains(p.Text, long) {
				t.Fatal("complete paragraph reached preview")
			}
			if p.Changed {
				s.WriteString(p.Text)
			}
		}
		return s.String()
	}
	if changed(v.Blocks[0].LocalSpans) != "三" || changed(v.Blocks[0].RemoteSpans) != "五英" || changed(v.Blocks[1].LocalSpans) != "👩🏽‍💻" || changed(v.Blocks[1].RemoteSpans) != "👩🏻‍💻" {
		t.Fatal("incorrect grapheme highlights")
	}
}

func TestChangedHeadReportsRecoveryRatherThanConflict(t *testing.T) {
	root, _, g, b, p := conflictedNote(t)
	ctx := t.Context()
	if err := g.Resolve(ctx, root, "note.md", "local", ""); err != nil {
		t.Fatal(err)
	}
	// The installed journal had a prepared target and an independently
	// rewritten branch. Exercise the same shape without touching user data.
	fixtureGit(t, p.Worktree, "commit", "-m", "prepared resolution")
	p.Target = fixtureGit(t, p.Worktree, "rev-parse", "HEAD")
	p.Conflicts[0].Resolved = true
	if err := g.saveMerge(p); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, root, "reset", "--hard", "origin/main")
	put(t, root, "current.md", "new history\n")
	fixtureGit(t, root, "add", "current.md")
	fixtureGit(t, root, "commit", "-m", "current history")
	before := fixtureGit(t, root, "rev-parse", "HEAD")
	if err := g.FinishMerge(ctx, root, b); err == nil || !strings.Contains(err.Error(), "分支提交已改变") {
		t.Fatalf("expected actionable changed-branch error, got %v", err)
	}
	if fixtureGit(t, root, "rev-parse", "HEAD") != before {
		t.Fatal("rewrote current history")
	}
	backup, err := g.ArchiveMerge(ctx, root, b, before)
	if err != nil {
		t.Fatal(err)
	}
	if fixtureGit(t, backup, "rev-parse", "HEAD") != p.Target || !strings.Contains(fixtureGit(t, backup, "show", "HEAD:note.md"), "local one") {
		t.Fatal("lost old resolution")
	}
	if p, err := g.Pull(ctx, root, b); err != nil || p != nil {
		t.Fatal("stale merge still blocks pull", p, err)
	}
	if err := g.Push(ctx, root, b); err != nil {
		t.Fatal(err)
	}
}

func TestNativeMergeProtectsOriginalIndex(t *testing.T) {
	root, _, g, b, _ := conflictedNote(t)
	ctx := t.Context()
	if _, err := g.run(ctx, root, nil, nil, "merge", "--no-commit", "--no-ff", "origin/main"); err == nil {
		t.Fatal("expected native conflict")
	}
	s, err := g.Inspect(ctx, root)
	if err != nil || !s.ExternalMerge || s.ExternalMergeError() == nil || !strings.Contains(s.ExternalMergeError().Error(), "note.md") {
		t.Fatal(s.ExternalMergeError(), err)
	}
	fixtureGit(t, root, "checkout", "--ours", "--", "note.md")
	fixtureGit(t, root, "add", "note.md")
	before := fixtureGit(t, root, "rev-parse", "HEAD")
	if err = g.FinishMerge(ctx, root, b); err == nil || !strings.Contains(err.Error(), "发起合并的 Git 工具") {
		t.Fatal("interfered with native merge", err)
	}
	if fixtureGit(t, root, "rev-parse", "HEAD") != before || fixtureGit(t, root, "rev-parse", "MERGE_HEAD") == "" {
		t.Fatal("lost native merge state")
	}
}
