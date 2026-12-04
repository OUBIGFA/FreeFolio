package gitsync

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func assertSyncCounts(t *testing.T, g *Git, root string, ahead, behind int) {
	t.Helper()
	repo, err := g.Inspect(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Ahead != ahead || repo.Behind != behind {
		t.Fatalf("sync counts = (%d, %d), want (%d, %d)", repo.Ahead, repo.Behind, ahead, behind)
	}
}

func TestPushRefreshesSyncCounts(t *testing.T) {
	root, remote, g, binding := repository(t)
	put(t, root, "note.md", "local update\n")
	fixtureGit(t, root, "add", "note.md")
	fixtureGit(t, root, "commit", "-m", "local")
	assertSyncCounts(t, g, root, 1, 0)
	if err := g.Push(context.Background(), root, binding); err != nil {
		t.Fatal(err)
	}
	if got, want := fixtureGit(t, root, "rev-parse", "HEAD"), fixtureGit(t, remote, "rev-parse", "main"); got != want {
		t.Fatal("push did not synchronize heads", got, want)
	}
	assertSyncCounts(t, g, root, 0, 0)
}

func TestBothSyncRefreshesCountsWithoutHidingRejectedPush(t *testing.T) {
	root, remote, g, binding := repository(t)
	other := t.TempDir()
	fixtureGit(t, other, "clone", "-b", "main", remote, ".")
	put(t, other, "remote.md", "remote update\n")
	fixtureGit(t, other, "add", "remote.md")
	fixtureGit(t, other, "commit", "-m", "remote")
	fixtureGit(t, other, "push")
	put(t, root, "local.md", "local update\n")
	fixtureGit(t, root, "add", "local.md")
	fixtureGit(t, root, "commit", "-m", "local")
	ctx := context.Background()
	// The fixture disables system/global config; divergent pulls must not
	// require a pull policy from either those scopes or the repository.
	for _, entry := range []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull} {
		if !slices.Contains(g.Env, entry) {
			t.Fatalf("missing config isolation: %s", entry)
		}
	}
	config := fixtureGit(t, root, "config", "--local", "--list")
	if strings.Contains(config, "pull.rebase=") || strings.Contains(config, "pull.ff=") {
		t.Fatalf("fixture already defines a pull policy: %s", config)
	}
	localHead := fixtureGit(t, root, "rev-parse", "HEAD")
	remoteHead := fixtureGit(t, other, "rev-parse", "HEAD")
	// A rejected push must retain the last known remote state, not clear counts.
	trackedBefore := fixtureGit(t, root, "rev-parse", "@{upstream}")
	if err := g.Push(ctx, root, binding); err == nil {
		t.Fatal("divergent push unexpectedly succeeded")
	}
	if got := fixtureGit(t, root, "rev-parse", "@{upstream}"); got != trackedBefore {
		t.Fatal("rejected push changed the tracked remote", got)
	}
	assertSyncCounts(t, g, root, 1, 0)
	merge, err := g.Pull(ctx, root, binding)
	if err != nil || merge != nil {
		t.Fatal("nonconflicting pull failed", merge, err)
	}
	if got := fixtureGit(t, root, "show", "-s", "--format=%P", "HEAD"); got != localHead+" "+remoteHead {
		t.Fatalf("pull did not merge both divergent tips: parents = %q", got)
	}
	// The local update and merge commit still need pushing after the pull.
	assertSyncCounts(t, g, root, 2, 0)
	if err := g.Push(ctx, root, binding); err != nil {
		t.Fatal(err)
	}
	if got, want := fixtureGit(t, root, "rev-parse", "HEAD"), fixtureGit(t, remote, "rev-parse", "main"); got != want {
		t.Fatal("bidirectional sync did not synchronize heads", got, want)
	}
	for name, want := range map[string]string{"local.md": "local update", "remote.md": "remote update"} {
		if got := fixtureGit(t, root, "show", "HEAD:"+name); got != want {
			t.Fatalf("local %s = %q", name, got)
		}
		if got := fixtureGit(t, remote, "show", "main:"+name); got != want {
			t.Fatalf("remote %s = %q", name, got)
		}
	}
	assertSyncCounts(t, g, root, 0, 0)
}
