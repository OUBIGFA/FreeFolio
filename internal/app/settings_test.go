package app

import (
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestMoreMenuAndSettings(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != tabGeneral || !tt.HasText("新空间的默认位置") {
		t.Fatalf("settings: open %v, tab %q", a.settingsOpen, a.settingsTab)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("命令栏") || !tt.HasText(a.keyLabel("replace")) || !tt.HasText(a.keyLabel("back")) {
		t.Errorf("shortcuts tab: %q", tt.Texts())
	}
	if err := tt.Click("空间"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Personal") {
		t.Errorf("spaces tab: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("Escape kept the settings open")
	}

	// ⌘, opens them too; About remains available inside settings.
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("⌘, did not open the settings")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Click("更多")
	tt.Frame()
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关于"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsTab != tabAbout || !tt.HasText("版本 "+Version) {
		t.Errorf("about: tab %q", a.settingsTab)
	}
	if err := tt.Click("GitHub 开源仓库"); err != nil {
		t.Fatal(err)
	}
	wantURL := "https://github.com/OUBIGFA/FreeFolio"
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{wantURL}) {
		t.Fatalf("repository link: %q", got)
	}
	tt.Key(0, ui.KeyEnter)
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{wantURL, wantURL}) {
		t.Fatalf("repository link from keyboard: %q", got)
	}
}

// Export is one menu entry, with both formats reachable by pointer or keyboard.
func TestMoreMenuExport(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		t.Run(fmt.Sprintf("keyboard=%v", keyboard), func(t *testing.T) {
			a, tt := newTestApp(t)
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			if tt.HasText("导出 Markdown 文件") || tt.HasText("导出 PDF") {
				t.Fatal("export formats should only appear in the submenu")
			}
			if keyboard {
				tt.Key(0, ui.KeyHome)
				for range 6 {
					tt.Key(0, ui.KeyDown)
				}
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("导出"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("导出 Markdown 文件") || !tt.HasText("导出 PDF") {
				t.Fatal("export submenu did not show both formats")
			}
			if keyboard {
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("导出 Markdown 文件"); err != nil {
				t.Fatal(err)
			}
			got, err := vault.Read(root(a), "Welcome Export.md")
			if err != nil || got != a.doc.text() {
				t.Fatalf("exported Markdown differs from the document: %v", err)
			}
		})
	}
}

func TestMoreMenuWithoutUsableDocument(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("load-error=%v", failed), func(t *testing.T) {
			a, tt := newTestApp(t)
			if failed {
				a.doc.loadErr = errors.New("unreadable document")
			} else {
				a.doc = nil
			}
			tt.Frame()
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("导出"); err != nil {
				t.Fatal(err)
			}
			if tt.HasText("导出 Markdown 文件") || tt.HasText("导出 PDF") {
				t.Fatal("export opened without a usable document")
			}
			if err := tt.Click("设置"); err != nil {
				t.Fatal(err)
			}
			if !a.settingsOpen {
				t.Fatal("settings should remain reachable without a usable document")
			}
		})
	}
}

// TestSettingsSnapshot renders the ⋯ menu and each settings tab, for review.
func TestSettingsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the settings")
	for _, name := range []string{"more-menu", "more-menu@dark", "more-menu@narrow", "export-menu", tabGeneral, tabWriting, tabAI, tabUpdates, "writing@narrow", "ai@narrow", tabAppearance, tabSpaces, tabShortcuts, tabAbout, "about@dark", "about@narrow"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(1240, 760)
			tab, variant, _ := strings.Cut(name, "@")
			if variant == "dark" {
				tt.SetDark(true)
			}
			if variant == "narrow" {
				tt.SetSize(640, 500)
			}
			settle(tt)
			if tab == "more-menu" || tab == "export-menu" {
				tt.Click("更多")
				if tab == "export-menu" {
					tt.Click("导出")
				}
			} else {
				a.openSettings(tab)
			}
			for range 4 {
				tt.Frame()
			}
			file, err := os.Create(filepath.Join(dir, fmt.Sprintf("settings-%s.png", name)))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The format menu sits in the toolbar beside the address, while the word count
// sits at the left end of the bottom utility bar, and both leave in Markdown source mode.
func TestToolbarCorner(t *testing.T) {
	a, tt := newTestApp(t)
	setWordCountFixture(a)
	tt.Frame()
	r, ok := tt.Find("更多格式")
	if !ok || r.Y > 46 {
		t.Fatalf("format menu at %v, found %v", r, ok)
	}
	if _, ok := tt.Find("Markdown 源码"); !ok {
		t.Fatal("the source toggle is missing from the toolbar")
	}
	word, ok := tt.Find("148 字")
	utility, utilityOK := tt.AccessByRole(ui.RoleToolbar, "侧边栏工具栏")
	if !ok || !utilityOK || word.Y < utility.Bounds.Y || word.Y+word.H > utility.Bounds.Y+utility.Bounds.H+0.5 || word.X < utility.Bounds.X || word.X > 120 {
		t.Fatalf("word count is not at the left of the bottom utility bar: %+v found=%v bar=%+v", word, ok, utility.Bounds)
	}
	if err := tt.Click("更多格式"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); !slices.Contains(menu, "文字") || !slices.Contains(menu, "段落") || !slices.Contains(menu, "插入") || slices.Contains(menu, "撤销") {
		t.Fatalf("format menu: %q", tt.Menu())
	}
	tt.CloseMenu()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if !a.doc.source {
		t.Fatal("⇧⌘M did not open the export preview")
	}
	if _, ok := tt.Find("更多格式"); ok {
		t.Fatal("format menu shown over the export preview")
	}
	if _, ok := tt.Find("148 字"); ok {
		t.Fatal("word count shown in source mode")
	}
}

func TestSettingsPageWidthAndPositionChoices(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	a, tt := newTestApp(t)
	for _, lang := range []string{"zh-Hans", "en"} {
		a.prefs.Language = lang
		a.applyLanguage()
		a.openSettings(tabAI)
		for _, w := range []int{640, 719, 720, 800, 1042, 1440} {
			tt.SetSize(w, 760)
			settle(tt)
			name := i18n.T("OneBot 位置")
			label, found := tt.Find(name)
			choices, ok := tt.AccessByRole(ui.RoleRadioGroup, name)
			if !found || !ok || label.W <= 0 || label.X+label.W+15 > choices.Bounds.X {
				t.Fatalf("%s at %d: label %v, choices %v", lang, w, label, choices.Bounds)
			}
			left, right := label.X-16, choices.Bounds.X+choices.Bounds.W+16
			pane := float32(0)
			if w >= 720 {
				tab, ok := tt.AccessByRole(ui.RoleTab, "OneBot")
				if !ok {
					t.Fatal("missing settings navigation")
				}
				pane = tab.Bounds.X + tab.Bounds.W + 16 + 1
			}
			if left < pane+16 || right > float32(w)-16 || math.Abs(float64(left-pane-(float32(w)-right))) > 1 {
				t.Fatalf("%s at %d: page %g..%g not centered after %g", lang, w, left, right, pane)
			}
			if w == 1440 && right-left != 840 || w == 1042 && right-left <= 700 {
				t.Fatalf("%s at %d: page width %g", lang, w, right-left)
			}
		}
	}
}

func TestFixedSettingsFitMinimumWindow(t *testing.T) {
	for tab, labels := range map[string][]string{
		tabGeneral:    {"新空间的默认位置", "配置文件夹（spaces.json）"},
		tabAppearance: {"界面语言", "正文字体", "页面宽度", "正文字号", "行距", "恢复默认外观"},
		tabWriting:    {"打字机滚动", "打开文档时画出手绘标注", "专注模式淡化其他段落", "括号与引号自动配对", "中英文之间自动加空格", "代码块自动换行", "宽表格延展到页边", "滚动时固定表头"},
		tabSpaces:     {"新建空间"}, tabUpdates: {"检查更新"}, tabAbout: {"重新观看"}, tabAI: {"输入模型名称", "获取模型"},
	} {
		t.Run(tab, func(t *testing.T) {
			a, tt := newTestApp(t)
			if tab == tabAI {
				setupOneBot(a, "")
			}
			tt.SetSize(640, 420)
			a.openSettings(tab)
			tt.Frame()
			tt.Frame()
			for _, label := range labels {
				scrollIntoView(tt, label, 641, 421)
				r, ok := tt.Find(label)
				if !ok || r.W < 1 || r.H < 1 || r.Y < 0 || r.X < 0 || r.X+r.W > 641 || r.Y+r.H > 421 {
					t.Errorf("%q out of view: %+v found=%v", label, r, ok)
				}
			}
			if tab == tabAI {
				scrollIntoView(tt, "供应商与连接", 641, 421)
				if err := tt.Click("供应商与连接"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				for _, label := range []string{"服务地址", "粘贴 API Key"} {
					scrollIntoView(tt, label, 641, 421)
					r, ok := tt.Find(label)
					if !ok || r.W < 1 || r.H < 1 || r.Y < 0 || r.X < 0 || r.X+r.W > 641 || r.Y+r.H > 421 {
						t.Errorf("%q out of view: %+v found=%v", label, r, ok)
					}
				}
			}
		})
	}
}

// scrollIntoView scrolls the settings page until what shows label is in a
// window w by h, as a reader scrolls to it.
func scrollIntoView(tt *ui.Tester, label string, w, h float32) {
	for range 20 {
		// Use the full bounds for the scroll direction, even when the
		// viewport clips the entire control. Click targets its center.
		r, ok := tt.Tester.Find(label)
		shown, visible := tt.Find(label)
		center := r.Y + r.H/2
		if !ok || visible && center >= max(0, shown.Y) && center < min(h, shown.Y+shown.H) {
			return
		}
		// A label clipped off the top was scrolled past; go back up.
		dy := float32(120)
		if r.Y < h/2 {
			dy = -120
		}
		tt.Scroll(w-40, h/2, 0, dy)
		tt.Frame()
	}
}

func TestStickyTableHeadersSetting(t *testing.T) {
	const label = "滚动时固定表头"
	a, tt := newTestApp(t)
	tt.SetSize(640, 420)
	a.openSettings(tabWriting)
	settle(tt)
	scrollIntoView(tt, label, 640, 420)
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok || !sw.Checked {
		t.Fatal("sticky headers should be enabled by default")
	}
	for _, disabled := range []bool{true, false} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok || sw.Checked == disabled {
			t.Fatalf("sticky headers switch: found=%v checked=%v, want %v", ok, sw.Checked, !disabled)
		}
		saved, err := a.prefStore.Load()
		if err != nil || saved.NoStickyTableHeaders != disabled || a.prefs.NoStickyTableHeaders != disabled || saved.NoWideTables {
			t.Fatalf("saving sticky headers with disabled=%v failed: %v", disabled, err)
		}
	}
}

func TestFileBrowserSettings(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabFiles)
	tt.Frame()
	for _, label := range []string{"显示标签页关闭按钮", "双击标签页关闭", "以只读方式打开文件", "关闭最后一个标签页时关闭窗口"} {
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatal("no switch", label)
		}
		tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
		tt.Frame()
	}
	if err := tt.Click("当前标签页右侧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := prefs.Files{KeepOpen: true, NoDoubleClickClose: true, HideTabClose: true, TabAfterCurrent: true, ReadOnly: true}
	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || a.prefs.Files != want || saved.Files != want {
		t.Fatalf("file browser choices: %+v, saved %+v, %v", a.prefs.Files, saved, err)
	}
}

// Closing to the tray is on by default and the general page turns it off.
func TestCloseToTraySetting(t *testing.T) {
	a, tt := newTestApp(t)
	if a.prefs.KeepRunningOff {
		t.Fatal("on by default")
	}
	a.openSettings(tabGeneral)
	tt.Frame()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "关闭窗口时最小化到托盘")
	if !ok || !sw.Checked {
		t.Fatal("the switch shows on", sw)
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	stored, err := a.prefStore.Load()
	if !a.prefs.KeepRunningOff || err != nil || !stored.KeepRunningOff {
		t.Fatal("turned off and kept", stored, err)
	}
}

// The line height shows as set, one decimal, not the float32 it is kept as.
func TestAppearanceLineHeightShowsOneDecimal(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.LineHeight = 1.7
	a.openSettings(tabAppearance)
	tt.Frame()
	// The number field's text is the value; the page no longer repeats it
	// in a caption.
	var shown []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTextField && info.Value != "" {
			shown = append(shown, info.Value)
		}
	}
	for _, v := range shown {
		if strings.HasPrefix(v, "1.70") {
			t.Fatalf("line height shown as %q", v)
		}
	}
	if !slices.Contains(shown, "1.7") {
		t.Fatalf("line height not shown as 1.7: %q", shown)
	}
}

func TestNewSpaceStarterSettingAndDraftChoice(t *testing.T) {
	a, tt := newTestApp(t)
	if a.prefs.NoSpaceStarter {
		t.Fatal("starter template should be enabled by default")
	}
	a.openSettings(tabSpaces)
	tt.Frame()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "新建空白空间时从模板开始")
	if !ok || !sw.Checked {
		t.Fatalf("space starter switch should default on: %+v", sw)
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	saved, err := a.prefStore.Load()
	if err != nil || !a.prefs.NoSpaceStarter || !saved.NoSpaceStarter {
		t.Fatalf("NoSpaceStarter not saved: %+v, %v", saved, err)
	}
	a.settingsOpen = false
	a.newSpaceForm()
	if a.spaceForm.starter {
		t.Fatal("newSpaceForm should inherit disabled starter preference")
	}
	a.spaceForm.name = "BlankSpace"
	a.submitSpace()
	tt.Frame()
	blank := a.state.ActiveSpace()
	if _, err := os.Stat(filepath.Join(blank.Root, starterFile())); err == nil {
		t.Fatal("blank space created starter file despite preference off")
	}

	// Re-enabling on an individual draft creates the starter file.
	a.newSpaceForm()
	tt.Frame()
	draftSw, ok := tt.AccessByRole(ui.RoleSwitch, "从模板开始")
	if !ok || draftSw.Checked {
		t.Fatalf("draft starter switch should inherit off: %+v", draftSw)
	}
	tt.ClickAt(draftSw.Bounds.X+draftSw.Bounds.W/2, draftSw.Bounds.Y+draftSw.Bounds.H/2)
	tt.Frame()
	a.spaceForm.name = "TemplateSpace"
	a.submitSpace()
	tt.Frame()
	withTpl := a.state.ActiveSpace()
	if _, err := os.Stat(filepath.Join(withTpl.Root, starterFile())); err != nil {
		t.Fatalf("starter file missing when enabled on draft: %v", err)
	}
}
