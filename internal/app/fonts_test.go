package app

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestSnapshotBoardFontDownloads(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render board font downloads")
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, dark := range []bool{false, true} {
			a, tt := newTestApp(t)
			tt.SetDark(dark)
			i18n.SetLanguage(lang)
			a.fonts.loaded = true
			a.fonts.openBoardFonts()
			tt.SetSize(900, 700)
			settle(tt)
			savePNG(t, filepath.Join(dir, fmt.Sprintf("board-fonts-%s-%v.png", lang, dark)), tt)
			tt.SetSize(640, 420)
			settle(tt)
			savePNG(t, filepath.Join(dir, fmt.Sprintf("board-fonts-narrow-%s-%v.png", lang, dark)), tt)
			tt.Scroll(500, 300, 0, 800)
			settle(tt)
			if bounds, ok := tt.Find("Assistant"); !ok || bounds.Y+bounds.H > 420 {
				t.Fatal("last font is unreachable in a short window")
			}
		}
	}
}

func TestBoardFontDownloadsOpenWithoutChangingPreferences(t *testing.T) {
	a, tt := newTestApp(t)
	a.newWhiteboard("")
	e := whiteboard.NewElement(whiteboard.KindText, 300, 200, 200, 40)
	e.Text = "Board fonts"
	a.doc.board.Scene.Elements = append(a.doc.board.Scene.Elements, e)
	a.doc.board.Selected = map[string]bool{e.ID: true}
	a.fonts.loaded = true
	a.prefs.BodyFont, a.prefs.InterfaceFont = "Body", "Interface"
	settle(tt)
	if err := tt.Click("图形样式"); err != nil {
		t.Fatalf("missing board style toggle: %v", err)
	}
	settle(tt)
	style, ok := tt.AccessByRole(ui.RoleGroup, "图形样式")
	if !ok {
		t.Fatal("missing board style panel")
	}
	tt.Scroll(style.Bounds.X+style.Bounds.W/2, style.Bounds.Y+style.Bounds.H/2, 0, 400)
	settle(tt)
	if err := tt.Click("下载白板字体"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, name := range []string{"Excalifont", "小赖手写体", "Virgil", "Cascadia", "Nunito", "Lilita One", "Comic Shanns", "Assistant"} {
		if _, ok := tt.Find(name); !ok {
			t.Fatalf("missing optional board font %s", name)
		}
	}
	if a.fonts.busy != "" || a.prefs.BodyFont != "Body" || a.prefs.InterfaceFont != "Interface" {
		t.Fatal("opening the board fonts downloaded or changed a text preference")
	}
}

func TestFontPreviewCancelAndCommit(t *testing.T) {
	a, tt := newTestApp(t)
	a.fonts.families = []ui.FontFamily{{Name: "Arial"}, {Name: "SimSun"}}
	a.fonts.loaded = true
	a.fonts.openFontPicker(false)
	a.fonts.previewFont("SimSun")
	tt.Frame()
	if a.fonts.bodyFont() != "SimSun" || a.prefs.BodyFont != "" {
		t.Fatal("preview must not persist choice")
	}
	a.fonts.closeFontPicker()
	if a.fonts.bodyFont() != "" {
		t.Fatal("cancel did not restore font")
	}
	a.fonts.openFontPicker(false)
	a.fonts.chooseFont("Arial")
	if a.prefs.BodyFont != "Arial" || len(a.prefs.RecentBodyFonts) != 1 {
		t.Fatal("font choice not saved")
	}
	a.fonts.openFontPicker(true)
	a.fonts.previewFont("SimSun")
	if a.fonts.interfaceFont() != "SimSun" || a.fonts.bodyFont() != "Arial" {
		t.Fatal("UI preview changed body font")
	}
	a.fonts.closeFontPicker()
	a.fonts.openFontPicker(false)
	a.fonts.previewFont("")
	if a.fonts.bodyFont() != "" {
		t.Fatal("system-font preview kept the saved custom font")
	}
	a.fonts.closeFontPicker()
}

func TestInterfaceFontUsesAvailableWeights(t *testing.T) {
	a, _ := newTestApp(t)
	for value, want := range map[int]int{0: 400, 400: 400, 500: 500, 600: 600, 700: 600} {
		a.prefs.InterfaceFontWeight = value
		if got := a.fonts.interfaceRenderWeight(); got != want {
			t.Errorf("default UI weight %d rendered at %d, want %d", value, got, want)
		}
	}
	a.prefs.InterfaceFont = "OPPOSans"
	a.prefs.InterfaceFontWeight = 700
	if got := a.fonts.interfaceRenderWeight(); got != 700 {
		t.Fatalf("user font weight changed to %d", got)
	}
}

func TestFontWeightPreviewCancelAndCommit(t *testing.T) {
	a, _ := newTestApp(t)
	a.fonts.loaded = true
	a.fonts.weights = map[string][]int{"opposans": {300, 400, 500, 700, 900}}
	a.prefs.BodyFont = "OPPOSans"
	a.prefs.BodyFontWeight = 400
	a.fonts.openFontPicker(false)
	a.fonts.previewFont("OPPOSans")
	a.fonts.previewWeight = 300
	if a.fonts.bodyWeight() != 300 || a.prefs.BodyFontWeight != 400 {
		t.Fatal("weight preview persisted")
	}
	a.fonts.closeFontPicker()
	if a.fonts.bodyWeight() != 400 {
		t.Fatal("cancel did not restore weight")
	}
	a.fonts.openFontPicker(false)
	a.fonts.previewFont("OPPOSans")
	a.fonts.previewWeight = 700
	a.fonts.chooseFont("OPPOSans")
	if a.prefs.BodyFontWeight != 700 {
		t.Fatal("weight was not saved")
	}
	stored, err := a.prefStore.Load()
	if err != nil || stored.BodyFontWeight != 700 {
		t.Fatal(stored, err)
	}
}

func TestFontFamilyClickKeepsWeightPickerOpen(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabAppearance)
	a.fonts.loaded = true
	a.fonts.weights = map[string][]int{"opposans": {300, 400, 500, 700, 900}}
	a.fonts.families = []ui.FontFamily{{Name: "OPPOSans"}}
	a.fonts.openFontPicker(false)
	settle(tt)
	if err := tt.Click("OPPOSans"); err != nil {
		t.Fatal(err)
	}
	if !a.fonts.open || a.prefs.BodyFont != "" {
		t.Fatal("family selection committed before choosing a weight")
	}
	if err := tt.Click("Regular · 400"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Bold · 700"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用字体"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.BodyFont != "OPPOSans" || a.prefs.BodyFontWeight != 700 {
		t.Fatal("selected face not saved")
	}
}

func TestFontKeyboardSelectionStaysVisibleAndCancelDoesNotPersist(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabAppearance)
	a.fonts.loaded = true
	for i := 0; i < 80; i++ {
		a.fonts.families = append(a.fonts.families, ui.FontFamily{Name: fmt.Sprintf("Font %03d", i)})
	}
	a.fonts.openFontPicker(false)
	tt.Frame()
	tt.Frame()
	for i := 0; i < 35; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	selected := a.fonts.fontChoices()[a.fonts.index]
	if a.fonts.bodyFont() != selected.name || a.prefs.BodyFont != "" {
		t.Fatal("keyboard preview changed saved choice")
	}
	if _, ok := tt.Find(selected.label); !ok {
		t.Fatal("selected font was not rendered in the virtual list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.fonts.open || a.prefs.BodyFont != "" {
		t.Fatal("escape did not cancel")
	}
}

func TestFontUIPreviewButtonsDoNotJumpAndUseNewSpecimen(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1280, 820)
	a.openSettings(tabAppearance)
	a.fonts.loaded = true
	a.fonts.families = []ui.FontFamily{
		{Name: "Arial"},
		{Name: "Georgia"},
		{Name: "Microsoft YaHei"},
		{Name: "SimSun"},
		{Name: "Consolas", Monospaced: true},
	}
	a.fonts.openFontPicker(true)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("自由的文字胜于一切 · Abc 123") {
		t.Fatalf("missing updated specimen copy: %q", tt.Texts())
	}
	if tt.HasText("春风与笔记 · Abc 123") {
		t.Fatal("old specimen copy still present")
	}
	wantSettings, ok := tt.Find("设置")
	if !ok {
		t.Fatal("preview settings button missing")
	}
	wantSave, ok := tt.Find("保存")
	if !ok {
		t.Fatal("preview save button missing")
	}
	sameCenter := func(a, b ui.Rect) bool {
		return math.Abs(float64((a.X+a.W/2)-(b.X+b.W/2))) < 1.0 &&
			math.Abs(float64((a.Y+a.H/2)-(b.Y+b.H/2))) < 1.0
	}
	for _, family := range []string{"Arial", "Georgia", "Microsoft YaHei", "SimSun", "Consolas", ""} {
		a.fonts.previewFont(family)
		tt.Frame()
		tt.Frame()
		gotSettings, ok := tt.Find("设置")
		if !ok || !sameCenter(gotSettings, wantSettings) {
			t.Fatalf("settings button jumped for %q: got %+v, want %+v", family, gotSettings, wantSettings)
		}
		gotSave, ok := tt.Find("保存")
		if !ok || !sameCenter(gotSave, wantSave) {
			t.Fatalf("save button jumped for %q: got %+v, want %+v", family, gotSave, wantSave)
		}
	}
	if err := tt.Click("等宽"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rows := a.fonts.fontChoices()
	if len(rows) != 1 || rows[0].name != "Consolas" {
		t.Fatalf("category filter failed: %+v", rows)
	}
}
