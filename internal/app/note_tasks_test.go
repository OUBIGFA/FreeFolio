package app

import (
	"encoding/json"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/notetasks"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"strings"
	"testing"
)

func TestEmptyTaskRefreshKeepsLayout(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.ActiveSpace().Root = t.TempDir()
	a.tasks.show(false)
	settle(tt)
	before := refreshDialogBounds(t, tt)
	host := &delayedScanHost{App: a}
	a.tasks.host = host
	a.tasks.scan()
	tt.Frame()
	if !a.tasks.busy || !tt.HasText("没有符合条件的任务") || refreshDialogBounds(t, tt) != before {
		t.Fatalf("empty list moved during refresh: %v", tt.Texts())
	}
	host.apply()
	tt.Frame()
	if refreshDialogBounds(t, tt) != before {
		t.Fatal("task dialog moved after refresh")
	}
}

func TestTaskOverviewWritesSourceAndRespectsReadOnly(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Tasks.md", "# Tasks\n\n- [ ] First\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Tasks.md")
	a.tasks.show(false)
	if len(a.tasks.items) < 1 {
		t.Fatal(a.tasks.items)
	}
	entry := a.tasks.items[0]
	a.tasks.apply(entry, notetasks.Metadata{Due: "2026-12-31"}, true)
	if a.tasks.err != "" {
		t.Fatal(a.tasks.err)
	}
	if got := editor.ExportMarkdown(a.doc.ed.Doc); !strings.Contains(got, "[x]") || !strings.Contains(got, "[due:: 2026-12-31]") {
		t.Fatal(got)
	}
	a.doc.ed.SetReadOnly(true)
	entry = a.tasks.items[0]
	raw, _ := json.Marshal(struct {
		Entry    taskEntry
		Metadata notetasks.Metadata
		Checked  bool
	}{entry, entry.Item.Metadata, false})
	if _, err := a.handleControl(ControlRequest{Action: "task.update", Params: raw}); err == nil {
		t.Fatal("read-only task changed")
	}
}
