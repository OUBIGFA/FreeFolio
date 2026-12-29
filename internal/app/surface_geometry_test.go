package app

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestToolbarIconCenter(t *testing.T) {
	for _, size := range []float32{24, 28, 30} {
		var b ui.Element
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Center().Background(white).Children(func() {
				b = iconButton(c, "plus", iconPlus, "Add", "Add", false).Size(size, size).Background(c.Theme().Accent.Alpha(.1))
			})
		}, 120, 70)
		defer tt.Close()
		settle(tt)
		r := b.Bounds()
		img := tt.Image()
		x0, y0, x1, y1 := 120, 70, 0, 0
		for y := 0; y < 70; y++ {
			for x := 0; x < 120; x++ {
				if img.RGBAAt(x, y).R < 155 {
					x0 = min(x, x0)
					y0 = min(y, y0)
					x1 = max(x, x1)
					y1 = max(y, y1)
				}
			}
		}
		if x1 <= x0 || y1 <= y0 || abs32(float32(x0+x1+1)-2*r.X-r.W) > 2 || abs32(float32(y0+y1+1)-2*r.Y-r.H) > 2 {
			t.Errorf("icon [%d %d %d %d] not centered in %+v", x0, y0, x1, y1, r)
		}
	}
}

func TestSpaceSlideRowFollowsPage(t *testing.T) {
	a, tt := switchApp(t)
	a.prefs.SidebarLeft = true
	for i, s := range a.state.Spaces {
		if err := vault.Write(s.Root, fmt.Sprintf("Slide%d.md", i), "# Test"); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	settle(tt)
	for _, fraction := range []float32{0, .25, .5, .75, .4, 0} {
		a.pager.swipe = fraction
		tt.Frame()
		for i := 0; i < 2; i++ {
			if fraction == 0 && i == 1 {
				continue
			}
			r, found := tt.Tester.Find(fmt.Sprintf("Slide%d.md", i))
			h, header := tt.Tester.Find(a.state.Spaces[i].Name)
			want := rowInset + (float32(i)-fraction)*a.pager.width
			if !found || !header || abs32(r.X-want) > 0.5 || h.X < r.X || h.X+h.W > r.X+r.W {
				t.Errorf("fraction %.2f page %d: header %+v row %+v, expected x=%v", fraction, i, h, r, want)
			}
		}
	}
}

func TestWorkspacePolishSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT for workspace rendering")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	for _, tc := range []struct {
		name     string
		w, h     int
		dark, en bool
	}{{"light", 1380, 810, false, false}, {"dark", 1060, 700, true, false}, {"en", 750, 560, false, true}, {"small", 640, 500, true, true}} {
		a, tt := newTestApp(t)
		if tc.en {
			a.prefs.Language = "en"
			a.applyLanguage()
		}
		tt.SetTitleBar(windowsTitleBar)
		tt.SetDark(tc.dark)
		tt.SetSize(tc.w, tc.h)
		shot := func(key string) { settle(tt); savePNG(t, filepath.Join(dir, "polish-"+key+"-"+tc.name+".png"), tt) }
		name := "周末手记.md"
		sample := "# 去湖边走走\n\n周六早晨，坐第一班车去湖边。\n\n## 随身物品\n\n- 相机和水壶\n- 速写本\n"
		label := "出发前的清单"
		if tc.en {
			name = "Weekend journal.md"
			sample = "# By the lake\n\nTake the first bus to the lake.\n\n## Packing list\n\n- Camera and water bottle\n- Sketchbook\n"
			label = "A checklist for the lakeside trip"
		}
		if err := vault.Write(root(a), name, sample); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open(name)
		a.doc.ed.SetReadOnly(true)
		shot("lock")
		if r, ok := tt.Find(i18n.T("Markdown 源码")); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
		}
		shot("hover")
		tt.Move(10, float32(tc.h)-10)
		a.doc.ed.SetReadOnly(false)
		a.doc.toggleMode()
		shot("source")
		a.doc.toggleMode()
		a.openSettings(tabAppearance)
		shot("appearance")
		a.prefs.FontSize = 24
		shot("large-type")
		a.prefs.FontSize = 16
		a.settingsOpen = false
		at := time.Now().Truncate(time.Minute)
		for i := 14; i >= 0; i-- {
			content := sample + fmt.Sprintf("\n%02d:30\n", i+6)
			when := at.Add(-time.Duration(i) * time.Hour * 3)
			if i%4 == 0 {
				if _, err := history.SaveMilestone(root(a), name, content, label, when); err != nil {
					t.Fatal(err)
				}
			} else if err := history.Record(root(a), name, content, when, i == 1); err != nil {
				t.Fatal(err)
			}
		}
		a.versions.show()
		settle(tt)
		if len(a.versions.versions) < 2 {
			t.Fatal("no history")
		}
		r, ok := tt.Find(i18n.T("版本 ") + a.versions.versions[1].Time.Format(time.DateTime))
		if !ok {
			t.Fatal("no version row")
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		shot("history")
		if err := tt.Click(i18n.T("文字差异")); err != nil {
			t.Fatal(err)
		}
		shot("diff")
		if err := tt.Click(i18n.T("保存里程碑")); err != nil {
			t.Fatal(err)
		}
		shot("create")
		tt.Key(0, ui.KeyEscape)
		if err := tt.Click(i18n.T("里程碑")); err != nil {
			t.Fatal(err)
		}
		shot("milestones")
		a.versions.open = false
		settle(tt)
		i18n.SetLanguage("zh-Hans")
	}
}

// Use the production pages so long English controls and the compact selector
// are exercised together with the same scrolling and title-bar constraints.
func TestSettingsPagesSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to review every settings page")
	for _, tc := range []struct {
		name, lang string
		w, h       int
		dark       bool
	}{
		{"desktop", "zh-Hans", 1280, 800, false},
		{"compact", "en", 640, 420, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
			a, tt := newTestApp(t)
			a.prefs.Language = tc.lang
			a.applyLanguage()
			tt.SetTitleBar(windowsTitleBar)
			tt.SetSize(tc.w, tc.h)
			tt.SetDark(tc.dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			for _, tab := range settingsTabs() {
				a.openSettings(tab.id)
				settle(tt)
				if tc.w < 720 {
					if _, ok := tt.Find(i18n.T("选择设置页面")); !ok {
						t.Fatalf("%s: page selector missing", tab.id)
					}
				} else {
					item, ok := tt.AccessByRole(ui.RoleTab, tab.label)
					if !ok || item.Bounds.X < 8 || item.Bounds.X+item.Bounds.W > 212-12 || item.Bounds.H < 28 {
						t.Errorf("%s: selected navigation row is outside the rail: %+v", tab.id, item.Bounds)
					}
				}
				savePNG(t, filepath.Join(dir, "page-"+tc.name+"-"+tab.id+".png"), tt)
			}
		})
	}
}
