package dbview_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/editor/dbview"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func TestPlannerViewsInNarrowPanes(t *testing.T) {
	st := buildTestStore(t)
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	defer i18n.SetLanguage("zh-Hans")
	for _, spec := range dbview.EnabledViewSpecs() {
		v := dbview.NewViewConfig(spec.Type, spec.Label(), st.Database())
		if err := st.AddView(v, true); err != nil {
			t.Fatal(err)
		}
		for _, lang := range []string{"zh-Hans", "en"} {
			i18n.SetLanguage(lang)
			state := dbview.NewState(st)
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
					ui.Column(c).Width(380).MinHeight(0).Clip().Children(func() {
						dbview.View(c, state, dbview.Options{Width: 380, HideViewTabs: true, Now: now})
					})
				})
			}, 1080, 620)
			tt.SetLocale(lang)
			tt.Frame()
			tt.Advance(220 * time.Millisecond)
			tt.Frame()
			verify := func(label string) {
				t.Helper()
				info, ok := tt.Access(label)
				rect := info.Bounds
				if !ok || rect.W < 12 || rect.X < 0 || rect.X+rect.W > 380 || rect.Y+rect.H > 620 {
					t.Errorf("%s %s: %s outside pane: %+v", spec.Type, lang, label, rect)
				}
			}
			for _, key := range []string{"筛选", "排序", "属性", "布局", "搜索"} {
				verify(i18n.T(key))
			}
			if spec.Type == database.ViewTimeline {
				verify(i18n.T("今天"))
				verify(i18n.T("显示表格"))
				if !tt.HasText("2026-11-23") {
					t.Errorf("%s: no date under the task name", lang)
				}
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" && lang == "en" {
				saveDBViewSnapshot(t, filepath.Join(dir, fmt.Sprintf("pane-%s-en.png", spec.Type)), tt)
			}
			if spec.Type == database.ViewCalendar {
				for range 2 {
					if err := tt.Click(i18n.T("切换日历侧边栏")); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
				}
				if err := tt.Click(i18n.T("未排期") + " (0)"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				verify(i18n.T("关闭未排期列表"))
			}
			if err := tt.Click(i18n.T("搜索")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			tt.Frame()
			verify(i18n.T("搜索记录"))
			verify("+ " + i18n.T("新建"))
		}
	}
}
