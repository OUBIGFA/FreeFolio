package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func TestSpaceNameEditsInPlace(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	sp := a.state.ActiveSpace()
	before, _ := tt.Find("Personal")
	row, _ := tt.Find("Journal")
	for click := 1; click <= 2; click++ {
		if err := tt.Click("Personal"); err != nil {
			t.Fatal(err)
		}
		if _, editing := tt.Find("空间名称"); editing || a.spaceForm.open || sp.PinsCollapsed {
			t.Fatalf("click %d started renaming or folded the pins", click)
		}
	}
	rename := func() {
		t.Helper()
		if err := tt.RightClick(sp.Name); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("重命名空间"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	rename()
	field, ok := tt.Find("空间名称")
	after, _ := tt.Find("Journal")
	if !ok || field.X != before.X || field.Y != before.Y || after != row || sp.PinsCollapsed {
		t.Fatalf("rename moved the sidebar: title %v, field %v, row %v -> %v", before, field, row, after)
	}
	tt.Type("工作空间")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sp.Name != "工作空间" || a.spaceForm.open {
		t.Fatalf("Enter did not rename: %q", sp.Name)
	}
	rename()
	tt.Type("取消这个名称")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if sp.Name != "工作空间" || a.spaceForm.open {
		t.Fatal("Escape did not cancel the rename")
	}
	rename()
	tt.Type("阅读")
	tt.Click("Journal")
	tt.Frame()
	if sp.Name != "阅读" || a.spaceForm.open {
		t.Fatal("blur did not save the name")
	}
	rename()
	tt.Type("  ")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sp.Name != "阅读" || !a.spaceForm.open {
		t.Fatal("an empty name must not be saved")
	}
	tt.Click("Journal")
	tt.Frame()
	if a.spaceForm.open || sp.Name != "阅读" {
		t.Fatal("leaving an empty name should restore the original")
	}
	saved, err := a.store.Load()
	if err != nil || saved.Get(sp.ID).Name != "阅读" {
		t.Fatalf("name was not persisted: %v", err)
	}
}

func TestSpaceThemeKeepsSidebar(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	before, _ := tt.Find("Journal")
	tt.RightClick("Personal")
	if err := tt.ChooseMenuItem("编辑主题颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	after, _ := tt.Find("Journal")
	card, ok := tt.Find("空间主题")
	if !ok || card.X+card.W > before.X || before != after || tt.HasText("保存") {
		t.Fatalf("theme editor replaced the sidebar: %v -> %v; card %v", before, after, card)
	}
	typeHex(t, tt, "#c0504d")
	tt.ClickAt(1000, 600)
	tt.Frame()
	if a.spaceForm.open || space.ThemeOf(a.state.ActiveSpace()).Colors[0] != "#C0504D" {
		t.Fatal("clicking away should save and close the theme editor")
	}
}

func TestSpaceIconPickerAnchoredAndImmediate(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	sp := a.state.ActiveSpace()
	before, _ := tt.Find("Journal")
	if err := tt.Click("切换到 Personal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	panel, ok := tt.Find("选择空间图标")
	anchor, _ := tt.Find("切换到 Personal")
	after, _ := tt.Find("Journal")
	// The spaces sit at the sidebar's foot: the picker opens above its
	// icon there, below it where there is room, and never over it.
	if !ok || panel.Y < anchor.Y+anchor.H && panel.Y+panel.H > anchor.Y || after != before || a.spaceForm.cardOpen {
		t.Fatalf("picker should sit beside its icon: %v, anchor %v", panel, anchor)
	}
	if !tt.HasText("搜索表情") {
		if err := tt.Click("表情符号"); err != nil {
			t.Fatal(err)
		}
	}
	tt.Click("搜索表情")
	tt.Type("books")
	tt.Frame()
	if err := tt.Click("📚 books"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.spaceForm.open || sp.Icon != "📚" || sp.Symbol != "" {
		t.Fatal("choosing an emoji did not save and close")
	}
	tt.Click("切换到 Personal")
	tt.Frame()
	tt.Click("图标集")
	tt.Frame()
	if cell, ok := tt.Find("图标 leaf"); !ok || cell.H < pickerCell-0.01 || cell.W < pickerCell-0.01 {
		t.Fatalf("sixth symbol row is clipped: %v", cell)
	}
	if err := tt.Click("图标 leaf"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.spaceForm.open || sp.Symbol != "leaf" || sp.Icon != "" {
		t.Fatal("choosing a symbol did not save and close")
	}
	tt.Click("切换到 Personal")
	tt.Frame()
	tt.Click("移除图标")
	tt.Frame()
	if a.spaceForm.open || sp.Symbol != "" || sp.Icon != "" {
		t.Fatal("removing the icon did not save and close")
	}
	tt.Click("切换到 Personal")
	tt.Frame()
	if !tt.HasText("搜索表情") {
		if err := tt.Click("表情符号"); err != nil {
			t.Fatal(err)
		}
	}
	tt.Click("搜索表情")
	tt.Type("books")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sp.Icon != "📚" || a.spaceForm.open {
		t.Fatal("keyboard did not select the emoji")
	}
	saved, err := a.store.Load()
	if err != nil || saved.Get(sp.ID).Icon != "📚" {
		t.Fatalf("icon was not persisted: %v", err)
	}
}

func TestSpaceEditDismissAndSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.editSpaceProperty(sp, "icon")
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.spaceForm.open || sp.Icon != "" || sp.Symbol != "folder" {
		t.Fatal("Escape should dismiss the icon picker without a change")
	}
	next := a.state.Add("Work", t.TempDir())
	a.editSpace(sp)
	settle(tt)
	typeHex(t, tt, "#c0504d")
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	if a.spaceForm.open || a.state.ActiveSpace() != next || space.ThemeOf(sp).Colors[0] != "#C0504D" {
		t.Fatal("switching spaces should save the old space's theme and close its editor")
	}
}

func TestSpaceEditingSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render independent space editors")
	for _, mode := range []string{"theme", "icon", "name"} {
		for _, size := range []struct {
			name string
			w, h int
		}{{"desktop", 1240, 760}, {"narrow", 640, 600}, {"short", 640, 420}} {
			for _, dark := range []bool{false, true} {
				name := "space-edit-" + mode + "-" + size.name
				if dark {
					name += "-dark"
				}
				t.Run(name, func(t *testing.T) {
					a, tt := newTestApp(t)
					tt.SetSize(size.w, size.h)
					tt.SetDark(dark)
					settle(tt)
					a.editSpaceProperty(a.state.ActiveSpace(), mode)
					settle(tt)
					label := map[string]string{"theme": "空间主题", "icon": "选择空间图标", "name": "空间名称"}[mode]
					r, ok := tt.Find(label)
					if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size.w) || r.Y+r.H > float32(size.h) {
						t.Fatalf("editor outside window: %v", r)
					}
					writePNG(t, filepath.Join(dir, name+".png"), tt.Image())
				})
			}
		}
	}
}

// The picker's own tab takes a short text of the user's or a picture,
// copied into the configuration folder, as the space's icon.
func TestSpaceCustomIconTextAndPicture(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	sp := a.state.ActiveSpace()
	open := func() {
		t.Helper()
		a.editSpaceProperty(sp, "icon")
		tt.Frame()
		if err := tt.Click("自定义"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	open()
	if err := tt.Click("自定义图标文字"); err != nil {
		t.Fatal(err)
	}
	tt.Type("工作区")
	tt.Type("多")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if sp.Icon != "工作区" || sp.Symbol != "" || sp.Image != "" || a.spaceForm.open {
		t.Fatalf("text icon: %+v", sp)
	}
	pic := filepath.Join(t.TempDir(), "Logo.PNG")
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	png.Encode(&buf, img)
	os.WriteFile(pic, buf.Bytes(), 0o644)
	// The system dialog answers after the frame that opened it, as the
	// real one does on its goroutine.
	var answer func([]string)
	a.pickFiles = func(done func([]string)) { answer = done }
	open()
	if err := tt.Click("选择图片"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	answer([]string{pic})
	settle(tt)
	if sp.Image == "" || sp.Icon != "" || filepath.Ext(sp.Image) != ".png" {
		t.Fatalf("picture icon: %+v", sp)
	}
	if _, err := os.Stat(filepath.Join(a.cfg.ConfigDir, "space-icons", sp.Image)); err != nil || a.spaceIconImage(sp.Image) == nil {
		t.Fatal("the picture is kept and shows", err)
	}
	if a.spaceIconImage("../prefs.json") != nil {
		t.Fatal("only file names in the folder")
	}
}

// A new space's draft shows the picture chosen for it, which the space
// keeps once made.
func TestSpaceDraftPictureIcon(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	pic := filepath.Join(t.TempDir(), "draft.png")
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	os.WriteFile(pic, buf.Bytes(), 0o644)
	var answer func([]string)
	a.pickFiles = func(done func([]string)) { answer = done }
	a.newSpaceForm()
	tt.Frame()
	a.spaceForm.openIconPicker()
	tt.Frame()
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择图片"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	answer([]string{pic})
	settle(tt)
	f := &a.spaceForm
	if !f.open || f.image == "" {
		t.Fatalf("draft lost the picture: %+v", f)
	}
	f.name = "图片空间"
	want := f.image
	a.submitSpace()
	settle(tt)
	if sp := a.state.ActiveSpace(); sp.Name != "图片空间" || sp.Image != want {
		t.Fatalf("made space: %+v", sp)
	}
}
