package app

import (
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestNewModalCreateDocumentDatabaseAndNamed(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1200, 760)
	tt.Frame()

	// 1. Clicking "+ 新建" opens the Cra-style creation modal listing Document, Database, Whiteboard, Folder.
	if err := tt.Click("快速新建"); err != nil {
		t.Fatalf("click 新建 failed: %v", err)
	}
	tt.Frame()
	if !a.newModal.open {
		t.Fatal("expected newModal open")
	}
	for _, want := range []string{"新建文档", "新建数据库", "新建白板", "新建文件夹"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in creation modal, texts=%v", want, tt.Texts())
		}
	}

	// 2. Typing keyword "db" filters to database creation and Enter creates & opens it.
	a.newModal.query = "db"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.newModal.open {
		t.Fatal("expected newModal closed after Enter")
	}
	if a.doc == nil || !a.doc.isDatabase() {
		t.Fatalf("expected new database created and opened, got %+v", a.doc)
	}

	// 3. Typing a custom title offers named creation across core types and creates a named database.
	a.openNewModal("")
	a.newModal.query = "Q4 产品规划"
	tt.Frame()
	if !tt.HasText("新建数据库「Q4 产品规划」") {
		t.Fatalf("expected named database option, texts=%v", tt.Texts())
	}
	if err := tt.Click("新建数据库「Q4 产品规划」"); err != nil {
		t.Fatalf("click named database option failed: %v", err)
	}
	tt.Frame()
	if a.doc == nil || !vault.IsDatabase(a.doc.rel) || vault.Title(a.doc.rel) != "Q4 产品规划" {
		t.Fatalf("expected Q4 产品规划.db.md opened, got %+v", a.doc)
	}

	// 4. Escape dismisses the modal without creating anything.
	prevRel := a.doc.rel
	a.openNewModal("")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.newModal.open {
		t.Fatal("expected Escape to close newModal")
	}
	if a.doc.rel != prevRel {
		t.Fatalf("Escape changed open doc from %q to %q", prevRel, a.doc.rel)
	}
}

func TestNewModalSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render quick creation")
	for _, tc := range []struct {
		name          string
		width, height int
		dark, english bool
	}{{"light", 1200, 760, false, false}, {"dark", 1200, 760, true, false}, {"small", 640, 420, true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			if tc.english {
				t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
				a.prefs.Language = "en"
				a.applyLanguage()
				a.state.ActiveSpace().Name = "Field notes and interviews for the winter exhibition"
			}
			tt.SetSize(tc.width, tc.height)
			tt.SetDark(tc.dark)
			a.openNewModal("")
			settle(tt)
			tt.Key(0, ui.KeyDown)
			settle(tt)
			if r, ok := tt.Find(i18n.T("新建")); !ok || r.W < 90 || r.X < 8 || r.X+r.W > float32(tc.width)-8 {
				t.Fatalf("creation field has no room beside the destination: %+v", r)
			}
			savePNG(t, filepath.Join(dir, "new-modal-"+tc.name+".png"), tt)
		})
	}
}
