package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestStartupRecoveryKeepsSavedLayoutUntilExplicitRetry(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs"), StartupGuard: true}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1240, 800)
	tt.Frame()
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Heavy.md", "# Heavy\n\nBody\n"); err != nil {
		t.Fatal(err)
	}
	sp.LastOpen = "Heavy.md"
	sp.Split = &space.Split{Shown: true, Panes: []space.SplitPane{{Space: sp.ID, Path: "Welcome.md", Share: .5}, {Space: sp.ID, Path: "Heavy.md", Share: .5}}}
	if err := a.store.Save(a.state); err != nil {
		t.Fatal(err)
	}
	// Constructing a launch writes the marker; not drawing a frame models failure.
	_, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.doc != nil || recovered.split != nil || !recovered.recovery.blocked {
		t.Fatal("unsafe restore was not skipped")
	}
	saved, err := recovered.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.ActiveSpace().LastOpen != "Heavy.md" || saved.ActiveSpace().Split == nil {
		t.Fatal("saved layout was erased")
	}
	view := ui.NewTester(recovered.View, 1240, 800)
	view.Frame()
	if !view.HasText("上次未完成恢复文档") {
		t.Fatal("missing recovery explanation")
	}
	if err := view.Click("重新恢复"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if recovered.split == nil || len(recovered.split.panes) != 2 {
		t.Fatal("explicit retry did not restore panes")
	}
	if marker, err := os.ReadFile(filepath.Join(cfg.ConfigDir, "startup.pending")); err != nil || string(marker) != "ready\n" {
		t.Fatalf("marker not completed after successful frame: %q %v", marker, err)
	}
}

func TestMyGoLocaleFollowsSystemAfterOverride(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	var calls []string
	a.setLocale = func(tag string) { calls = append(calls, tag) }
	a.systemLanguages = []string{"zh-CN"}
	a.systemLanguage = "zh-Hans"
	a.prefs.Language = "en"
	a.applyLanguage()
	a.prefs.Language = ""
	a.applyLanguage()
	if len(calls) != 2 || calls[0] != "en" || calls[1] != "" {
		t.Fatalf("locale calls %q", calls)
	}
}
