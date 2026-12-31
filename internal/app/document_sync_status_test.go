package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func TestDocumentGitSyncDistinguishesRunErrorAndFileConflict(t *testing.T) {
	a, tt := newTestApp(t)
	gs := &a.gitSync
	gs.initGitSync()
	gs.loaded = true
	id := a.doc.space.ID
	cfg := gs.gitSpaceConfig(id)
	cfg.Enabled, cfg.Automatic = true, true
	cfg.Binding = gitsync.Binding{Root: root(a), Remote: "origin", URL: "https://github.com/example/notes.git", Branch: "main"}
	if !gs.saveGitSync() {
		t.Fatal(gs.message)
	}
	dir := filepath.Join(a.cfg.ConfigDir, "git-sync-state")
	record := func(files map[string]string, err error, conflicts ...string) {
		t.Helper()
		if e := gitsync.SaveReceipt(dir, root(a), cfg.Binding, files, err, conflicts...); e != nil {
			t.Fatal(e)
		}
		a.syncReceiptsChanged()
		settle(tt)
	}
	a.docSync.show(a.doc)
	msg := "已推送，未能核对远端版本 · Git ls-remote: connection reset"
	record(nil, errors.New(msg))
	if !tt.HasText("尚未核实") || tt.HasText("同步失败") || !tt.HasText("GitHub · "+msg) || !tt.HasText(gs.gitPlanStatus(id)) {
		t.Fatal(tt.Texts())
	}
	for _, tc := range []struct {
		name string
		w, h int
		dark bool
	}{{"light", 1100, 720, false}, {"dark", 640, 420, true}} {
		tt.SetSize(tc.w, tc.h)
		tt.SetDark(tc.dark)
		settle(tt)
		dialog := refreshDialogBounds(t, tt)
		if dialog.W < min(740, float32(tc.w)-64) || a.docSync.results.MaxY > 0 {
			t.Fatalf("ordinary error should fit without scrolling: %s dialog=%v overflow=%v", tc.name, dialog, a.docSync.results.MaxY)
		}
		button, ok := tt.AccessByRole(ui.RoleMenuButton, "立即同步")
		if !ok || button.Offscreen || button.Bounds.Y+button.Bounds.H > dialog.Y+dialog.H-8 || dialog.Y+dialog.H > float32(tc.h) {
			t.Fatalf("sync action clipped: %+v in %+v", button.Bounds, dialog)
		}
		if shots := os.Getenv("FREEFOLIO_SNAPSHOT"); shots != "" {
			savePNG(t, filepath.Join(shots, "git-receipt-"+tc.name+".png"), tt)
		}
	}
	gs.busy, gs.syncSpace = true, id
	tt.Frame()
	if !tt.HasText("正在同步") || tt.HasText("GitHub · "+msg) {
		t.Fatal("previous error leaked into new run", tt.Texts())
	}
	gs.busy, gs.syncSpace = false, ""
	record(nil, gitsync.ErrConflict, "other.md")
	if !tt.HasText("尚未核实") || tt.HasText("存在冲突") {
		t.Fatal("unrelated file reported a conflict", tt.Texts())
	}
	record(nil, gitsync.ErrConflict, a.doc.rel)
	if !tt.HasText("存在冲突") {
		t.Fatal("missing conflict", tt.Texts())
	}
	record(map[string]string{a.doc.rel: fmt.Sprintf("%x", sha256.Sum256([]byte(a.doc.diskText)))}, nil)
	if !tt.HasText("当前版本已获远端确认") || tt.HasText("存在冲突") || tt.HasText("GitHub · "+gitsync.ErrConflict.Error()) {
		t.Fatal("successful sync did not clear error", tt.Texts())
	}
	gs.selected = "other"
	if err := tt.Click("GitHub 同步"); err != nil || gs.selected != id {
		t.Fatal("settings did not select this document's space", err, gs.selected)
	}
}

func TestDocumentGitSyncUsesAvailableRoomBeforeScrolling(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	a, tt := newTestApp(t)
	a.prefs.Language = "en"
	a.applyLanguage()
	a.docSync.open, a.docSync.forDoc, a.docSync.forRel = true, a.doc, a.doc.rel
	a.docSync.next = tt.Now().Add(time.Hour)
	a.docSync.rows = []syncStatusRow{
		{service: "GitHub", state: i18n.T("尚未核实"), checked: tt.Now(), problem: "Push failed · The remote branch has new commits, pull the latest changes and try again"},
		{service: "WebDAV", state: i18n.T("当前版本已获远端确认"), checked: tt.Now()},
		{service: "S3", state: i18n.T("等待同步"), checked: tt.Now()},
	}
	for i, size := range [][2]int{{1440, 900}, {640, 420}, {960, 680}} {
		tt.SetSize(size[0], size[1])
		tt.SetDark(i == 1)
		settle(tt)
		dialog := refreshDialogBounds(t, tt)
		if i == 1 {
			if a.docSync.results.MaxY <= 0 {
				t.Fatal("overflow was clipped instead of remaining reachable", dialog)
			}
			a.docSync.results.ScrollTo(0, a.docSync.results.MaxY, ui.Animation{})
			settle(tt)
		} else if a.docSync.results.MaxY > 0 || a.docSync.results.Y > 0 {
			t.Fatalf("unused height at %v: %v %v", size, dialog, a.docSync.results.MaxY)
		}
		if msg, ok := tt.AccessByRole(ui.RoleText, "GitHub · "+a.docSync.rows[0].problem); !ok || msg.Offscreen || msg.Bounds.Y+msg.Bounds.H > dialog.Y+dialog.H-48 {
			t.Fatal("unreachable error", msg, dialog)
		}
		if button, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.T("立即同步")); !ok || button.Offscreen || button.Bounds.Y+button.Bounds.H > dialog.Y+dialog.H-8 {
			t.Fatal("unreachable sync button", button, dialog)
		}
		if shots := os.Getenv("FREEFOLIO_SNAPSHOT"); shots != "" {
			savePNG(t, filepath.Join(shots, fmt.Sprintf("git-receipt-en-%d.png", i)), tt)
		}
	}
}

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

func TestDocumentSyncStatusShowsActiveSync(t *testing.T) {
	a, tt := newTestApp(t)
	a.docSync.open, a.docSync.forDoc, a.docSync.forRel = true, a.doc, a.doc.rel
	a.docSync.next = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	a.docSync.rows = []syncStatusRow{{service: "WebDAV", state: i18n.T("等待同步")}, {service: "S3", state: i18n.T("尚未核实")}}
	settle(tt)
	before := refreshDialogBounds(t, tt)
	a.cloud.busy, a.cloud.activeSpace, a.cloud.activeService = true, a.state.Active, "WebDAV"
	tt.Frame()
	if !tt.HasText("正在同步") || tt.HasText("等待同步") || !tt.HasText("WebDAV") || !tt.HasText("S3") || !tt.HasText("尚未核实") ||
		a.documentSyncService("other") != "" || a.documentSyncService(a.state.Active) != "WebDAV" {
		t.Fatalf("incorrect active service: %v", tt.Texts())
	}
	action, ok := tt.AccessByRole(ui.RoleMenuButton, "正在同步")
	if !ok {
		t.Fatal("the action did not show progress")
	}
	b := action.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	if !tt.HasText("取消同步") {
		t.Fatalf("no cancel action during sync: menu=%v", tt.Menu())
	}
	tt.CloseMenu()
	a.cloud.busy, a.cloud.activeSpace, a.cloud.activeService = false, "", ""
	a.docSync.rows[0].checked = time.Now()
	tt.Frame()
	if tt.HasText("正在同步") || !tt.HasText("等待同步") || !tt.HasText("尚未核实") || refreshDialogBounds(t, tt) != before {
		t.Fatalf("final receipts not displayed immediately: %v", tt.Texts())
	}
}

func refreshDialogBounds(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleDialog {
			return node.Bounds
		}
	}
	t.Fatal("missing dialog")
	return ui.Rect{}
}

// Hold the result until the test has rendered the intervening frame.
type delayedScanHost struct {
	*App
	apply func()
}

func (h *delayedScanHost) backgroundResult(work func() func()) { h.apply = work() }

func TestDocumentSyncStatusRefreshKeepsLayout(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		a, tt := newTestApp(t)
		a.cloud.config.Enabled = enabled
		a.cloud.config.Spaces[a.state.Active] = "Notes"
		a.cloud.config.Providers = []string{"webdav", "s3"}
		if err := cloudsync.SaveConfig(a.cfg.ConfigDir, a.cloud.config); err != nil {
			t.Fatal(err)
		}
		a.docSync.show(a.doc)
		settle(tt)
		before := refreshDialogBounds(t, tt)
		host := &delayedScanHost{App: a}
		a.docSync.host = host
		tt.Advance(5 * time.Second)
		if !a.docSync.busy || tt.HasText("正在核实同步状态") || tt.HasText("WebDAV") != enabled ||
			tt.HasText("此空间未启用同步") == enabled || refreshDialogBounds(t, tt) != before {
			t.Fatalf("refresh changed content or dialog bounds: enabled=%t %v", enabled, tt.Texts())
		}
		host.apply()
		tt.Frame()
		if refreshDialogBounds(t, tt) != before {
			t.Fatal("refresh moved the dialog")
		}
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
		{"syncing-dark", 800, 640, true, false},
		{"empty-light", 1200, 760, false, true},
	} {
		t.Run("sync-modal-"+tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(tc.w, tc.h)
			tt.SetDark(tc.dark)
			a.docSync.open = true
			a.docSync.forDoc = a.doc
			a.docSync.forRel = a.doc.rel
			a.docSync.next = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
			if tc.name == "syncing-dark" {
				a.cloud.busy, a.cloud.activeSpace, a.cloud.activeService = true, a.state.Active, "WebDAV"
			}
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
