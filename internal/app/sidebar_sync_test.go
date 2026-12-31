package app

import (
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"golang.org/x/net/webdav"
)

func TestSidebarSyncMenuShowsEnabledServices(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		git, cloud, selected bool
		providers            []string
		want                 []string
	}{
		{name: "none"},
		{name: "git only", git: true, want: []string{"GitHub"}},
		{name: "webdav", cloud: true, selected: true, providers: []string{"webdav"}, want: []string{"WebDAV"}},
		{name: "s3", cloud: true, selected: true, providers: []string{"s3"}, want: []string{"S3"}},
		{name: "all", git: true, cloud: true, selected: true, providers: []string{"webdav", "s3"}, want: []string{"GitHub", "WebDAV", "S3"}},
		{name: "cloud off", git: true, selected: true, providers: []string{"webdav", "s3"}, want: []string{"GitHub"}},
		{name: "other space only", cloud: true, providers: []string{"webdav", "s3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.gitSync.initGitSync()
			a.gitSync.loaded = true
			a.gitSync.gitSpaceConfig(a.state.Active).Enabled = tc.git
			a.gitSync.saved[a.state.Active] = *a.gitSync.gitSpaceConfig(a.state.Active)
			a.cloud.config.Enabled = tc.cloud
			a.cloud.config.Providers = tc.providers
			a.state.Spaces = append(a.state.Spaces, &space.Space{ID: "other", Name: "Other", Root: t.TempDir()})
			a.cloud.config.Spaces["other"] = "Other"
			if tc.selected {
				a.cloud.config.Spaces[a.state.Active] = "Notes"
			}
			settle(tt)
			if _, ok := tt.AccessByRole(ui.RoleMenuButton, "立即同步"); !ok {
				t.Fatal("sync now must open a menu")
			}
			if err := tt.Click("立即同步"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			for _, label := range []string{"GitHub", "WebDAV", "S3"} {
				if slices.Contains(tt.Menu(), label) != slices.Contains(tc.want, label) {
					t.Fatalf("menu=%q want services=%q", tt.Menu(), tc.want)
				}
				if slices.Contains(tc.want, label) {
					item, ok := tt.AccessByRole(ui.RoleMenuItem, label)
					if !ok || item.Bounds.W > 120 {
						t.Fatalf("service menu keeps excessive blank width: %s %+v", label, item.Bounds)
					}
				}
			}
			if len(tc.want) == 0 && !slices.Contains(tt.Menu(), "当前空间未启用同步") {
				t.Fatal("empty menu has no explanation", tt.Menu())
			}
			if a.cloud.busy || a.gitSync.busy {
				t.Fatal("opening the menu started synchronization")
			}
		})
	}
}

func newGitSyncTestRepository(t *testing.T) (*App, *ui.Tester, string, func(string, ...string) string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is unavailable")
	}
	a, tt := newTestApp(t)
	gs := &a.gitSync
	gs.initGitSync()
	gs.loaded = true
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root(a)))
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	t.Cleanup(cancel)
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, git, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	remote := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the real SSH boundary using a local receive-pack process.
	t.Setenv("FREEFOLIO_TEST_SSH_REMOTE", remote)
	t.Setenv("GIT_SSH_COMMAND", "'"+filepath.ToSlash(executable)+"' -test.run=^TestSidebarSyncGitTransport$ --")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	run(remote, "init", "--bare", "--initial-branch=main")
	run(root(a), "init", "--initial-branch=main")
	run(root(a), "config", "user.name", "Test")
	run(root(a), "config", "user.email", "test@example.invalid")
	run(root(a), "add", "Welcome.md")
	run(root(a), "commit", "-m", "Initial")
	address := "git@github.com:example/notes.git"
	run(root(a), "remote", "add", "origin", address)
	cfg := gs.gitSpaceConfig(a.state.Active)
	cfg.Enabled, cfg.Mode = true, "push"
	cfg.Binding = gitsync.Binding{Root: root(a), Remote: "origin", URL: address, Branch: "main"}
	return a, tt, remote, run
}

func TestScheduledGitSyncRecoversAfterPushConfirmationFails(t *testing.T) {
	a, tt, remote, run := newGitSyncTestRepository(t)
	gs, id := &a.gitSync, a.state.Active
	settle(tt)
	cfg := gs.gitSpaceConfig(id)
	cfg.Automatic, cfg.IntervalMinutes, cfg.RetryLimit = true, 120, 1
	stale := *cfg
	stale.IntervalMinutes = 1
	gs.config.Spaces["missing"] = &stale
	if !gs.saveGitSync() {
		t.Fatal(gs.message)
	}
	sch := gs.schedules[id]
	due := sch.Next
	tt.Frame()
	tt.Advance(119 * time.Minute)
	stale.IntervalMinutes = 2
	if gs.busy || !gs.saveGitSync() || gs.schedules[id].Next != due {
		t.Fatal("another space displaced a pending sync")
	}
	if err := os.WriteFile(filepath.Join(root(a), "new.md"), []byte("scheduled edit"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FREEFOLIO_TEST_FAIL_UPLOAD_PACK", "1")
	tt.Advance(due.Sub(a.now))
	if !gs.busy {
		t.Fatalf("missed interval: now=%v clock=%v due=%v schedule=%v", a.now, tt.Now(), due, sch.Next)
	}
	finishGitCreationWork(t, gs)
	first := run(remote, "rev-parse", "main")
	if !gs.failed || !strings.Contains(gs.message, "已推送，未能核对远端版本") || run(remote, "show", "main:new.md") != "scheduled edit" || !sch.Next.Equal(a.now.Add(time.Minute)) {
		t.Fatal("expected an unverified push and a scheduled retry", gs.message, sch.Next, a.now)
	}
	a.docSync.show(a.doc)
	settle(tt)
	if !tt.HasText("尚未核实") || !strings.Contains(strings.Join(tt.Texts(), " "), "已推送，未能核对远端版本") {
		t.Fatal(tt.Texts())
	}
	t.Setenv("FREEFOLIO_TEST_FAIL_UPLOAD_PACK", "")
	tt.Advance(sch.Next.Sub(a.now))
	finishGitCreationWork(t, gs)
	settle(tt)
	if gs.failed || run(remote, "rev-parse", "main") != first || !tt.HasText("当前版本已获远端确认") || strings.Contains(strings.Join(tt.Texts(), " "), "未能核对") || !sch.Next.Equal(due.Add(120*time.Minute)) {
		t.Fatal("retry did not confirm the same commit and restore the plan", gs.message, tt.Texts(), sch.Next)
	}
}

func TestSidebarSyncGitDiscoversChangesAndProtectsStaging(t *testing.T) {
	a, tt, remote, run := newGitSyncTestRepository(t)
	gs := &a.gitSync
	cfg := gs.gitSpaceConfig(a.state.Active)
	if !gs.saveGitSync() {
		t.Fatal(gs.message)
	}
	gs.commitMessage = "Draft for manual review"
	if err := os.WriteFile(filepath.Join(root(a), "new.md"), []byte("new note"), 0600); err != nil {
		t.Fatal(err)
	}
	// The shortcut must discover changes without a previous settings-page scan.
	settle(tt)
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("GitHub"); err != nil {
		t.Fatal(err)
	}
	if a.documentSyncService(a.state.Active) != "GitHub" || a.documentSyncService("other") != "" {
		t.Fatal("GitHub did not report the selected space")
	}
	a.docSync.next = time.Now().Add(time.Hour)
	finishGitCreationWork(t, gs)
	if a.documentSyncService(a.state.Active) != "" || !a.docSync.next.IsZero() {
		t.Fatal("GitHub completion did not request a receipt check")
	}
	if gs.failed || run(remote, "show", "main:new.md") != "new note" || cfg.Automatic || a.cloud.busy || gs.commitMessage != "Draft for manual review" {
		t.Fatal("shortcut did not sync the configured Git space", gs.message)
	}
	before := run(remote, "rev-parse", "main")
	if err := os.WriteFile(filepath.Join(root(a), "new.md"), []byte("staged note"), 0600); err != nil {
		t.Fatal(err)
	}
	run(root(a), "add", "new.md")
	tt.Frame()
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("GitHub"); err != nil {
		t.Fatal(err)
	}
	finishGitCreationWork(t, gs)
	if !gs.failed || !strings.Contains(gs.message, "已暂存") || run(remote, "rev-parse", "main") != before || run(root(a), "diff", "--cached", "--name-only") != "new.md" {
		t.Fatal("shortcut changed staged work or pushed it", gs.message)
	}
	tt.Frame()
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("解决 Git 同步问题"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.settingsTab != tabGit {
		t.Fatal("Git failure has no settings entry")
	}
}

func TestSidebarSyncGitTransport(t *testing.T) {
	remote := os.Getenv("FREEFOLIO_TEST_SSH_REMOTE")
	if remote == "" {
		return
	}
	command := os.Args[len(os.Args)-1]
	if command != "git-receive-pack 'example/notes.git'" && command != "git-upload-pack 'example/notes.git'" {
		os.Exit(2)
	}
	operation := "receive-pack"
	if strings.HasPrefix(command, "git-upload-pack") {
		if os.Getenv("FREEFOLIO_TEST_FAIL_UPLOAD_PACK") == "1" {
			os.Stderr.WriteString("fatal: The requested URL returned error: 503\n")
			os.Exit(1)
		}
		operation = "upload-pack"
	}
	cmd := exec.Command("git", operation, remote)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestSidebarSyncMenuCancellationAndProblemEntry(t *testing.T) {
	a, tt := newTestApp(t)
	a.gitSync.initGitSync()
	a.gitSync.loaded = true
	a.cloud.busy = true
	canceled := false
	a.cloud.cancel = func() { canceled = true }
	settle(tt)
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("取消同步"); err != nil || !canceled {
		t.Fatal("cancel entry did not cancel the running cloud sync", err)
	}
	a.cloud.busy, a.cloud.failed = false, true
	a.cloud.message = "同步失败"
	tt.Frame()
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("解决同步问题"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.settingsTab != tabCloud {
		t.Fatal("problem entry did not open cloud settings")
	}
}

func TestSidebarSyncMenuSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the sidebar sync menu")
	for _, dark := range []bool{false, true} {
		a, tt := newTestApp(t)
		tt.SetSize(860, 640)
		a.narrowShown = true
		tt.SetDark(dark)
		a.gitSync.initGitSync()
		a.gitSync.loaded = true
		cfg := gitsync.DefaultSpace()
		cfg.Enabled = true
		a.gitSync.saved[a.state.Active] = *cfg
		a.cloud.config.Enabled = true
		a.cloud.config.Providers = []string{"webdav", "s3"}
		a.cloud.config.Spaces[a.state.Active] = "Notes"
		settle(tt)
		if err := tt.Click("立即同步"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		name := "sidebar-sync-light.png"
		if dark {
			name = "sidebar-sync-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
}

func TestSidebarSyncRunsOnlyChosenCloudServiceAndSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.gitSync.initGitSync()
	a.gitSync.loaded = true
	remote := t.TempDir()
	dav := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(remote), LockSystem: webdav.NewMemLS()})
	defer dav.Close()
	var s3Calls atomic.Int32
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s3Calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer s3.Close()
	s := &a.cloud
	s.config.Enabled = true
	s.config.Providers = []string{"webdav", "s3"}
	s.config.WebDAVURL = dav.URL
	s.config.S3Endpoint, s.config.S3Bucket = s3.URL, "bucket"
	s.config.S3AccessKey, s.config.S3SecretKey = "key", "secret"
	id, other := a.state.Active, "other"
	a.state.Spaces = append(a.state.Spaces, &space.Space{ID: other, Name: "Other", Root: t.TempDir()})
	s.config.Spaces = map[string]string{id: "Notes", other: "Other"}
	webdavTarget := s.config.TargetID()
	s.config.Provider = "s3"
	s3Target := s.config.TargetID()
	s.conflicts = []cloudConflict{
		{space: other, target: webdavTarget, detail: cloudsync.Conflict{Path: "keep.md"}},
		{space: id, target: s3Target, detail: cloudsync.Conflict{Path: "keep.md"}},
	}
	settle(tt)
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("WebDAV"); err != nil {
		t.Fatal(err)
	}
	if s.done == nil {
		t.Fatal("choosing WebDAV did not start synchronization")
	}
	defer s.cancelCloudSync()
	if a.documentSyncService(id) != "WebDAV" || a.documentSyncService(other) != "" {
		t.Fatal("WebDAV did not report the selected space")
	}
	a.docSync.next = time.Now().Add(time.Hour)
	select {
	case out := <-s.done:
		if out.err != nil || out.onlySpace != id || out.onlyTarget != webdavTarget {
			t.Fatalf("wrong synchronization scope: %+v", out)
		}
		s.done <- out
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not finish")
	}
	tt.Frame()
	if a.documentSyncService(id) != "" || !a.docSync.next.IsZero() {
		t.Fatal("WebDAV completion did not request a receipt check")
	}
	if _, err := os.Stat(filepath.Join(remote, "FreeFolio", "Notes", "Welcome.md")); err != nil {
		t.Fatal("chosen space was not uploaded", err)
	}
	if _, err := os.Stat(filepath.Join(remote, "FreeFolio", "Other")); !os.IsNotExist(err) {
		t.Fatal("another space was synchronized", err)
	}
	if s3Calls.Load() != 0 || len(s.conflicts) != 2 || s.config.Provider != "s3" || len(s.config.Providers) != 2 || len(s.config.Spaces) != 2 {
		t.Fatal("selection changed another service, its conflicts, or saved settings")
	}
}
