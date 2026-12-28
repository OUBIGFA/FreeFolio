package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestQuietAdoptionSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect adopted interactions")
	for _, name := range []string{"fonts", "fonts-ui", "history", "import", "cleanup", "quick-settings"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(1280, 820)
			switch name {
			case "fonts":
				a.openSettings(tabAppearance)
				a.fonts.loaded = true
				a.fonts.families = []ui.FontFamily{{Name: "Arial"}, {Name: "Georgia"}, {Name: "Microsoft YaHei"}, {Name: "SimSun"}, {Name: "KaiTi"}, {Name: "Consolas", Monospaced: true}}
				a.fonts.openFontPicker(false)
			case "fonts-ui":
				a.openSettings(tabAppearance)
				a.fonts.loaded = true
				a.fonts.families = []ui.FontFamily{{Name: "Arial"}, {Name: "Georgia"}, {Name: "Microsoft YaHei"}, {Name: "SimSun"}, {Name: "KaiTi"}, {Name: "Consolas", Monospaced: true}}
				a.fonts.openFontPicker(true)
			case "history":
				if e := vault.Write(root(a), "Preview.md", "# 当前稿\n\n当前内容\n"); e != nil {
					t.Fatal(e)
				}
				if e := history.Record(root(a), "Preview.md", "# 设计草稿\n\n一段 **重要内容**。\n\n| 项目 | 状态 |\n| --- | --- |\n| 字体预览 | 完成 |\n| 笔记迁移 | 验证中 |\n", time.Now().Add(-time.Hour), true); e != nil {
					t.Fatal(e)
				}
				a.refreshTree()
				a.open("Preview.md")
				a.versions.show()
			case "import":
				a.imports.open = true
				a.imports.spaceID = a.state.ActiveSpace().ID
			case "cleanup":
				if e := os.MkdirAll(filepath.Join(root(a), "assets"), 0755); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(filepath.Join(root(a), "assets", "unused-image.png"), []byte("image"), 0600); e != nil {
					t.Fatal(e)
				}
				a.openSettings(tabSpaces)
				a.scanUnusedAssets()
			case "quick-settings":
				a.openSettings(tabGeneral)
			}
			tt.Frame()
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			savePNG(t, filepath.Join(dir, "adoption-"+name+".png"), tt)
		})
	}
}

func TestReadingToolsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the composer and recent files")
	for _, edge := range []string{"top", "bottom"} {
		a, tt := qaApp(t, &scripted{})
		a.prefs.SidebarEdge = edge
		tt.SetSize(1280, 760)
		if edge == "bottom" {
			tt.SetSize(640, 600)
			tt.SetDark(true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		}
		m := a.prefs.AI.Current().CurrentModel()
		m.Capabilities.Reasoning = agent.Supported
		m.Capabilities.Efforts = []string{"low", "high"}
		a.prefs.AI.Current().Parameters.Reasoning = "high"
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyJ)
		settle(tt)
		savePNG(t, filepath.Join(dir, "composer-"+edge+".png"), tt)
		tt.Key(ui.Cmd, ui.KeyJ)
		settle(tt)
		if err := tt.Click("最近打开"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		savePNG(t, filepath.Join(dir, "recent-"+edge+".png"), tt)
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		a.knowledge.excerpt(a.doc)
		settle(tt)
		savePNG(t, filepath.Join(dir, "card-"+edge+".png"), tt)
	}
}

func TestSuspendAndTrimDocumentImages(t *testing.T) {
	d := &document{ed: editor.New("alpha"), imgCache: map[string]cachedImage{}}
	d.ed.SetSelection(2, 2)
	d.ed.ReplaceText(nil, "x")
	d.ed.Scroll.Y = 200
	for i := range 45 {
		d.imgCache[fmt.Sprint(i)] = cachedImage{loading: i == 0, lastUsed: uint64(i)}
	}
	d.imgClock = 45
	d.trimImages(map[string]bool{"1": true})
	if len(d.imgCache) != 16 || !d.imgCache["0"].loading || d.imgCache["1"].lastUsed != 46 {
		t.Fatal(d.imgCache)
	}
	d.maintainRendering(false)
	if len(d.imgCache) != 1 || d.ed.Scroll.Y != 200 || d.ed.Caret != 3 {
		t.Fatal("lost reading state or inflight image")
	}
	d.ed.Engine.Undo()
	if d.ed.Doc.PlainText() != "alpha" {
		t.Fatal("lost undo")
	}
}
