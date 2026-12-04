package gitsync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitCRLFWorktreeIncludesOnlyRealChanges(t *testing.T) {
	root, _, g, binding := repository(t)
	put(t, root, "unchanged.md", "unchanged\nsecond line\n")
	fixtureGit(t, root, "add", "unchanged.md")
	fixtureGit(t, root, "commit", "-m", "add unchanged note")
	// Model a repository checked out by another Windows Git installation.
	put(t, root, "unchanged.md", "unchanged\r\nsecond line\r\n")
	put(t, root, "note.md", "first\r\nreal edit\r\n")
	indexBefore, err := os.ReadFile(filepath.Join(root, ".git/index"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo, err := g.Inspect(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.Changes) != 1 || repo.Changes[0].Path != "note.md" {
		t.Errorf("reported changes = %+v, want only note.md", repo.Changes)
	}
	if indexAfter, err := os.ReadFile(filepath.Join(root, ".git/index")); err != nil || !bytes.Equal(indexAfter, indexBefore) {
		t.Fatalf("inspection changed the user's index: %v", err)
	}
	// Automatic sync selects all reported changes, including false positives.
	var paths []string
	for _, change := range repo.Changes {
		paths = append(paths, change.Path)
	}
	if err = g.Commit(ctx, root, binding, paths, "edit one note", repo.Fingerprint); err != nil {
		t.Fatal(err)
	}
	if got := fixtureGit(t, root, "show", "--format=", "--name-only", "HEAD"); got != "note.md" {
		t.Errorf("committed paths = %q, want note.md", got)
	}
	for name, want := range map[string]string{
		"note.md":      "first\nreal edit\n",
		"unchanged.md": "unchanged\nsecond line\n",
	} {
		data, err := g.run(ctx, root, nil, nil, "show", "HEAD:"+name)
		if err != nil || string(data) != want {
			t.Errorf("committed %s = %q, %v; want %q", name, data, err, want)
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "unchanged.md")); err != nil || string(data) != "unchanged\r\nsecond line\r\n" {
		t.Fatalf("untouched worktree file = %q, %v", data, err)
	}
	repo, err = g.Inspect(ctx, root)
	if err != nil || len(repo.Changes) != 0 {
		t.Fatalf("after commit: changes = %+v, error = %v", repo.Changes, err)
	}
}

func TestGitRespectsRepositoryAutocrlf(t *testing.T) {
	for _, value := range []string{"true", "false", "input"} {
		t.Run(value, func(t *testing.T) {
			root, _, g, binding := repository(t)
			fixtureGit(t, root, "config", "--local", "core.autocrlf", value)
			ctx := context.Background()
			got, err := g.text(ctx, root, "config", "--show-scope", "--get", "core.autocrlf")
			if err != nil || got != "local\t"+value {
				t.Errorf("effective autocrlf = %q, %v; want local %s", got, err, value)
			}
			put(t, root, "note.md", "first\r\nreal edit\r\n")
			repo, err := g.Inspect(ctx, root)
			if err != nil {
				t.Fatal(err)
			}
			if err := g.Commit(ctx, root, binding, []string{"note.md"}, "edit", repo.Fingerprint); err != nil {
				t.Fatal(err)
			}
			want := "first\nreal edit\n"
			if value == "false" {
				want = "first\r\nreal edit\r\n"
			}
			data, err := g.run(ctx, root, nil, nil, "show", "HEAD:note.md")
			if err != nil || string(data) != want {
				t.Fatalf("committed note = %q, %v; want %q", data, err, want)
			}
		})
	}
}

func TestGitRespectsIncludedAutocrlfInLinkedWorktree(t *testing.T) {
	root, _, g, _ := repository(t)
	put(t, root, ".git/line-endings", "[core]\n\tautocrlf = true\n")
	fixtureGit(t, root, "config", "--local", "include.path", "line-endings")
	linked := filepath.Join(filepath.Dir(root), "linked")
	fixtureGit(t, root, "worktree", "add", "--detach", linked, "HEAD")
	ctx := context.Background()
	got, err := g.text(ctx, linked, "config", "--show-scope", "--get", "core.autocrlf")
	if err != nil || got != "local\ttrue" {
		t.Fatalf("linked worktree autocrlf = %q, %v; want local true", got, err)
	}
	put(t, linked, "note.md", "first\r\n")
	status, err := g.text(ctx, linked, "status", "--porcelain")
	if err != nil || status != "" {
		t.Fatalf("unchanged linked worktree status = %q, %v", status, err)
	}
	fixtureGit(t, root, "config", "extensions.worktreeConfig", "true")
	fixtureGit(t, linked, "config", "--worktree", "core.autocrlf", "input")
	got, err = g.text(ctx, linked, "config", "--show-scope", "--get", "core.autocrlf")
	if err != nil || got != "worktree\tinput" {
		t.Fatalf("worktree-specific autocrlf = %q, %v; want worktree input", got, err)
	}
}

func TestGitLineEndingFallbackIgnoresGlobalAutocrlf(t *testing.T) {
	root, _, g, _ := repository(t)
	configDir := t.TempDir()
	put(t, configDir, "gitconfig", "[core]\n\tautocrlf = false\n")
	g.Env = append(g.Env, "GIT_CONFIG_GLOBAL="+filepath.Join(configDir, "gitconfig"))
	put(t, root, "note.md", "first\r\n")
	repo, err := g.Inspect(context.Background(), root)
	if err != nil || len(repo.Changes) != 0 {
		t.Fatalf("global autocrlf overrode fallback: changes = %+v, error = %v", repo.Changes, err)
	}
}

func TestGitLineEndingFallbackPreservesAttributes(t *testing.T) {
	root, _, g, binding := repository(t)
	put(t, root, ".gitattributes", "lf.md text eol=lf\r\ncrlf.md text eol=crlf\r\nraw.md -text\r\n")
	for _, name := range []string{"lf.md", "crlf.md", "raw.md"} {
		put(t, root, name, "first\r\nsecond\r\n")
	}
	ctx := context.Background()
	repo, err := g.Inspect(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Commit(ctx, root, binding, []string{".gitattributes", "lf.md", "crlf.md", "raw.md"}, "attributes", repo.Fingerprint); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		".gitattributes": "lf.md text eol=lf\ncrlf.md text eol=crlf\nraw.md -text\n",
		"lf.md":          "first\nsecond\n",
		"crlf.md":        "first\nsecond\n",
		"raw.md":         "first\r\nsecond\r\n",
	} {
		data, err := g.run(ctx, root, nil, nil, "show", "HEAD:"+name)
		if err != nil || string(data) != want {
			t.Errorf("committed %s = %q, %v; want %q", name, data, err, want)
		}
	}
	checkout := t.TempDir()
	if _, err := g.run(ctx, root, nil, nil, "checkout-index", "--all", "--prefix="+filepath.ToSlash(checkout)+"/"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"lf.md":   "first\nsecond\n",
		"crlf.md": "first\r\nsecond\r\n",
		"raw.md":  "first\r\nsecond\r\n",
	} {
		data, err := os.ReadFile(filepath.Join(checkout, name))
		if err != nil || string(data) != want {
			t.Errorf("checked out %s = %q, %v; want %q", name, data, err, want)
		}
	}
	if config := fixtureGit(t, root, "config", "--local", "--list"); strings.Contains(config, "core.autocrlf") {
		t.Fatalf("fallback persisted a repository setting: %s", config)
	}
}
