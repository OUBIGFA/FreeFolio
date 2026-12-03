package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func TestDocumentSyncStatusPlacementAndModal(t *testing.T) {
	if iconDocSync == settingsIcons["cloud"] || iconDocSync == iconCloudSync {
		t.Fatal("document sync icon must differ from sidebar cloud sync icons")
	}

	for _, left := range []bool{false, true} {
		a, tt := titleBarTestApp(t, "normal", 1400, windowsTitleBar)
		a.prefs.SidebarLeft = left
		settle(tt)

		addr, okAddr := tt.Find("文档路径")
		syncBtn, okSync := tt.Find("同步状态")
		if !okAddr || !okSync {
			t.Fatalf("left=%v: missing address=%v or sync=%v", left, okAddr, okSync)
		}
		if syncBtn.X < addr.X+addr.W {
			t.Fatalf("left=%v: sync button %+v should sit outside address %+v", left, syncBtn, addr)
		}

		if err := tt.Click("同步状态"); err != nil {
			t.Fatalf("left=%v: click sync status: %v", left, err)
		}
		settle(tt)
		if !a.docSync.open || !tt.HasText("远端确认不代表另一台设备已下载") || !tt.HasText("本机已保存") {
			t.Fatalf("left=%v: sync modal did not open cleanly: open=%v texts=%v", left, a.docSync.open, tt.Texts())
		}
		if err := tt.Click("关闭"); err != nil {
			t.Fatalf("left=%v: close sync modal: %v", left, err)
		}
		settle(tt)
		if a.docSync.open {
			t.Fatalf("left=%v: sync modal did not close", left)
		}
	}

	// Narrow panes hide the toolbar icon and keep sync status in the More menu.
	a, tt := titleBarTestApp(t, "normal", 800, windowsTitleBar)
	settle(tt)
	if r, ok := tt.Find("同步状态"); ok && r.W > 0 {
		t.Fatalf("narrow toolbar should hide sync status button, got %+v", r)
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more menu: %v", err)
	}
	if err := tt.ChooseMenuItem("同步状态"); err != nil {
		t.Fatalf("choose sync status in more menu: %v", err)
	}
	settle(tt)
	if !a.docSync.open {
		t.Fatal("expected sync modal to open from more menu")
	}
	if err := tt.Click("立即同步"); err != nil || len(tt.Menu()) == 0 {
		t.Fatalf("open immediate sync menu from modal: err=%v menu=%v", err, tt.Menu())
	}
	tt.CloseMenu()
	if err := tt.Click("云端同步"); err != nil {
		t.Fatalf("open cloud settings from modal: %v", err)
	}
	settle(tt)
	if a.docSync.open || !a.settingsOpen || a.settingsTab != tabCloud {
		t.Fatalf("expected cloud settings to open: docSync=%v settings=%v tab=%q", a.docSync.open, a.settingsOpen, a.settingsTab)
	}
	a.settingsOpen = false
	a.docSync.show(a.doc)
	settle(tt)
	if err := tt.Click("GitHub 同步"); err != nil {
		t.Fatalf("open git settings from modal: %v", err)
	}
	settle(tt)
	if a.docSync.open || !a.settingsOpen || a.settingsTab != tabGit {
		t.Fatalf("expected git settings to open: docSync=%v settings=%v tab=%q", a.docSync.open, a.settingsOpen, a.settingsTab)
	}
}

func TestMinimapAndSyncStatusSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect minimap and sync status UI")
	section := "# Overview\n\nA calm paragraph with enough words to illustrate a real document layout on screen.\n\n## Architecture\n\n- First item in the list\n- Second item with details\n\n### Details\n\n> Important note quoted from the spec.\n\n---\n\n```go\nfunc render() string { return \"ok\" }\n```\n\n"
	longMD := strings.Repeat(section, 10)

	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		t.Run("minimap-"+theme, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(1440, 860)
			tt.SetDark(dark)
			a.prefs.Minimap = true
			a.prefs.OutlineClosed = true
			a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown(longMD))
			settle(tt)
			savePNG(t, filepath.Join(dir, fmt.Sprintf("minimap-%s.png", theme)), tt)
		})
	}

	for _, tc := range []struct {
		name  string
		w, h  int
		dark  bool
		empty bool
	}{
		{"wide-light", 1200, 760, false, false},
		{"wide-dark", 1200, 760, true, false},
		{"narrow-light", 800, 640, false, false},
		{"empty-light", 1200, 760, false, true},
	} {
		t.Run("sync-modal-"+tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(tc.w, tc.h)
			tt.SetDark(tc.dark)
			a.docSync.open = true
			a.docSync.forDoc = a.doc
			a.docSync.next = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
			if !tc.empty {
				a.docSync.rows = []syncStatusRow{
					{
						service: "WebDAV",
						state:   i18n.T("当前版本已获远端确认"),
						checked: time.Date(2026, 12, 3, 19, 30, 0, 0, time.Local),
					},
					{
						service: "GitHub",
						state:   i18n.T("等待同步"),
						checked: time.Date(2026, 12, 3, 19, 15, 0, 0, time.Local),
					},
				}
			}
			settle(tt)
			savePNG(t, filepath.Join(dir, fmt.Sprintf("sync-status-%s.png", tc.name)), tt)
		})
	}
}
