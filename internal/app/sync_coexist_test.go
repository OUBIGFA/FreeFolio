package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"golang.org/x/net/webdav"
)

func TestCloudMultipleProvidersUploadAndKeepSeparateBaselines(t *testing.T) {
	a, _ := newTestApp(t)
	remote := t.TempDir()
	dav := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(remote), LockSystem: webdav.NewMemLS()})
	defer dav.Close()
	// The S3 boundary accepts a new object; signing and update conditions are
	// covered by the transport suite, while this test checks both app routes.
	uploads := make(chan []byte, 4)
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>`)
		case r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if strings.HasSuffix(r.URL.Path, "/Welcome.md") {
				uploads <- body
			}
			w.Header().Set("ETag", `"new-object"`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s3.Close()
	a.cloud.config.Enabled = true
	a.cloud.config.Providers = []string{"webdav", "s3"}
	a.cloud.config.WebDAVURL = dav.URL
	a.cloud.config.S3Endpoint, a.cloud.config.S3Region, a.cloud.config.S3Bucket = s3.URL, "auto", "bucket"
	a.cloud.config.S3AccessKey, a.cloud.config.S3SecretKey = "key", "secret"
	a.cloud.config.Spaces[a.state.Active] = "Notes"
	a.gitSync.initGitSync()
	a.gitSync.gitSpaceConfig(a.state.Active).Enabled = true
	a.cloud.startCloudSync(false, true)
	if !a.cloud.busy {
		t.Fatal(a.cloud.message)
	}
	defer a.cloud.cancelCloudSync()
	select {
	case out := <-a.cloud.done:
		if out.err != nil {
			t.Fatal(out.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("multi-provider sync did not finish")
	}
	select {
	case body := <-uploads:
		local, err := os.ReadFile(filepath.Join(root(a), "Welcome.md"))
		if err != nil || string(body) != string(local) {
			t.Fatal("S3 did not receive the document", err)
		}
	default:
		t.Fatal("enabled S3 service was skipped")
	}
	if _, err := os.Stat(filepath.Join(remote, "FreeFolio", "Notes", "Welcome.md")); err != nil {
		t.Fatal("WebDAV did not receive the document", err)
	}
	baselines, err := filepath.Glob(filepath.Join(a.cfg.ConfigDir, "sync-state", "*.json"))
	if err != nil || len(baselines) != 2 {
		t.Fatal("services did not keep separate baselines", baselines, err)
	}
}

func TestCloudProviderSwitchesPersistIndependently(t *testing.T) {
	a, _ := newTestApp(t)
	// Use the real page at full height so both connection selectors are visible.
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.cloud.settingsCloudSync(c) }) }, 1100, 2400)
	tt.Frame()
	if err := tt.Click("S3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	switcher, ok := tt.AccessByRole(ui.RoleSwitch, "启用 S3 同步")
	if !ok {
		t.Fatal("S3 enable switch missing")
	}
	tt.ClickAt(switcher.Bounds.X+switcher.Bounds.W/2, switcher.Bounds.Y+switcher.Bounds.H/2)
	tt.Frame()
	raw, err := os.ReadFile(filepath.Join(a.cfg.ConfigDir, "sync.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Providers []string }
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Providers) != 2 {
		t.Fatal("enabling S3 replaced WebDAV", saved.Providers)
	}
	if a.cloud.busy || a.cloud.config.Enabled {
		t.Fatal("selecting another service enabled the master switch or started sync")
	}
}

func TestCloudSyncRunsWithGitEnabled(t *testing.T) {
	a, _ := newTestApp(t)
	remote := t.TempDir()
	server := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(remote), LockSystem: webdav.NewMemLS()})
	defer server.Close()
	a.gitSync.initGitSync()
	a.gitSync.gitSpaceConfig(a.state.Active).Enabled = true
	a.cloud.config.Enabled = true
	a.cloud.config.WebDAVURL = server.URL
	a.cloud.config.Spaces[a.state.Active] = "Notes"
	a.cloud.startCloudSync(false, true)
	if !a.cloud.busy {
		t.Fatal("Git configuration blocked cloud sync", a.cloud.message)
	}
	defer a.cloud.cancelCloudSync()
	select {
	case out := <-a.cloud.done:
		if out.err != nil {
			t.Fatal(out.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cloud sync did not finish")
	}
	if _, err := os.Stat(filepath.Join(remote, "FreeFolio", "Notes", "Welcome.md")); err != nil {
		t.Fatal("cloud sync did not upload with Git enabled", err)
	}
}

func TestCloudFailureDoesNotSkipAnotherEnabledService(t *testing.T) {
	a, _ := newTestApp(t)
	remote := t.TempDir()
	dav := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(remote), LockSystem: webdav.NewMemLS()})
	defer dav.Close()
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer s3.Close()
	a.cloud.config.Enabled = true
	a.cloud.config.Providers = []string{"s3", "webdav"}
	a.cloud.config.WebDAVURL = dav.URL
	a.cloud.config.S3Endpoint, a.cloud.config.S3Bucket, a.cloud.config.S3Region = s3.URL, "bucket", "auto"
	a.cloud.config.S3AccessKey, a.cloud.config.S3SecretKey = "key", "secret"
	a.cloud.config.Spaces[a.state.Active] = "Notes"
	a.cloud.startCloudSync(false, true)
	defer a.cloud.cancelCloudSync()
	select {
	case out := <-a.cloud.done:
		if out.err == nil || !strings.Contains(out.err.Error(), "S3") {
			t.Fatal("S3 failure was hidden", out.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not finish")
	}
	if _, err := os.Stat(filepath.Join(remote, "FreeFolio", "Notes", "Welcome.md")); err != nil {
		t.Fatal("failed S3 prevented WebDAV upload", err)
	}
}

func TestCloudExplicitChoicesStayBoundToService(t *testing.T) {
	for _, operation := range []string{"recovery", "conflict"} {
		t.Run(operation, func(t *testing.T) {
			a, tt := newTestApp(t)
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
			id := a.state.Active
			s.config.Spaces[id] = "Notes"
			target := s.config.TargetID()
			s.config.Provider = "s3" // Editing another tab must not redirect recovery.
			otherTarget := s.config.TargetID()
			s.conflicts = []cloudConflict{{space: id, name: "S3", target: otherTarget, detail: cloudsync.Conflict{Path: "keep.md"}}}
			if operation == "recovery" {
				s.recovery = &cloudRecoveryTarget{id, "WebDAV", root(a), "Notes", target}
				s.reconcile = "local"
			} else {
				s.resolveTarget = target
				s.resolve = map[string]map[string]cloudsync.Resolution{id: {"Welcome.md": {UseLocal: true}}}
			}
			s.startCloudSync(false, true)
			defer s.cancelCloudSync()
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			for s.busy {
				select {
				case guard := <-s.guards:
					guard.reply <- nil
				case out := <-s.done:
					if out.err != nil || out.onlyTarget != target {
						t.Fatal("scoped sync failed", out.err)
					}
					s.done <- out
					tt.Frame()
				case <-deadline.C:
					t.Fatal("scoped sync did not finish")
				}
			}
			if s3Calls.Load() != 0 || len(s.conflicts) != 1 || s.conflicts[0].target != otherTarget {
				t.Fatal("scoped choice touched another service or cleared its conflict")
			}
		})
	}
}

func TestGitCommitRunsWithBothCloudServicesEnabled(t *testing.T) {
	a, _ := newTestApp(t)
	gs := &a.gitSync
	gs.initGitSync()
	gs.loaded = true
	id := a.state.Active
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root(a)))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	a.cloud.config.Enabled = true
	a.cloud.config.Providers = []string{"webdav", "s3"}
	a.cloud.config.Spaces[id] = "Notes"
	gs.accounts = []gitsync.Account{{ID: "test", Login: "Test", Email: "test@example.invalid"}}
	gs.prepareGitRepository(id)
	finishGitCreationWork(t, gs)
	if gs.failed {
		t.Fatal(gs.message)
	}
	engine, err := gs.gitEngine(context.Background(), id, root(a))
	if err != nil {
		t.Fatal(err)
	}
	// Binding writes local Git metadata only; this test never pushes or logs in.
	gs.gitSpaceConfig(id).Binding, err = engine.BindNewRepository(context.Background(), root(a), "https://github.com/example/notes.git", gs.repos[id].Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	gs.runGit(id, "commit", false)
	finishGitCreationWork(t, gs)
	if gs.failed || gs.repos[id].Head == "" {
		t.Fatal("cloud configuration blocked a real Git commit", gs.message)
	}
}

func TestGitAutomaticSyncWaitsForCloudWithoutLosingSchedule(t *testing.T) {
	a, _ := newTestApp(t)
	gs := &a.gitSync
	gs.initGitSync()
	id := a.state.Active
	cfg := gs.gitSpaceConfig(id)
	cfg.Enabled, cfg.Automatic, cfg.OnStart = true, true, true
	gs.saved[id] = *cfg
	sch := &gitsync.Schedule{}
	sch.Configure(cfg, a.now.Add(-time.Minute), true)
	gs.schedules[id] = sch
	before := sch.Next
	a.cloud.busy = true
	gs.runGit(id, "sync", true)
	if gs.busy || gs.failed || !sch.Next.Equal(before) || !sch.Ready(a.now) {
		t.Fatal("busy cloud transfer failed or consumed the scheduled Git run", gs.message)
	}
	a.cloud.busy = false
	gs.runGit(id, "diff", false)
	if !gs.busy {
		t.Fatal("Git operation did not resume after cloud completed", gs.message)
	}
	finishGitCreationWork(t, gs)
}

func TestCloudAutomaticSyncWaitsForGitWithoutFailure(t *testing.T) {
	a, tt := newCloudScheduleTestApp(t, func(*cloudsync.Config) {})
	a.gitSync.initGitSync()
	a.gitSync.busy = true
	tt.Advance(3 * time.Second)
	if a.cloud.busy || a.cloud.failed || a.cloud.due.IsZero() || a.cloud.count != 0 {
		t.Fatal("busy Git operation failed or consumed the scheduled cloud run", a.cloud.message)
	}
	a.gitSync.busy = false
	tt.Advance(time.Second)
	if a.cloud.count != 1 {
		t.Fatal("cloud sync did not resume after Git completed")
	}
}

func TestCloudNoSelectedServicesDoNotSchedule(t *testing.T) {
	a, tt := newCloudScheduleTestApp(t, func(cfg *cloudsync.Config) { cfg.Providers = []string{} })
	tt.Advance(3 * time.Second)
	a.doc.justSaved = true
	a.cloud.cloudSaved(a.doc)
	if a.cloud.busy || a.cloud.failed || !a.cloud.next.IsZero() || !a.cloud.due.IsZero() || a.cloud.count != 0 {
		t.Fatal("disabled services still scheduled work", a.cloud.message)
	}
}
