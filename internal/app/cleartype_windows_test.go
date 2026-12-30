package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestClearTypeNoteListMenu(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.25, 1.5} {
			t.Run(fmt.Sprintf("dark=%t/scale=%g", dark, scale), func(t *testing.T) {
				a, tt := newTestApp(t)
				a.prefs.Appearance = "light"
				if dark {
					a.prefs.Appearance = "dark"
				}
				a.prefs.SidebarLeft = !dark
				tt.SetSize(1600, 850)
				tt.SetScale(scale)
				settle(tt)
				if err := tt.Click("列表选项"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(300 * time.Millisecond)
				trigger, ok := tt.AccessByRole(ui.RoleMenuItem, "排序方式")
				if !ok {
					t.Fatal("missing sort submenu trigger")
				}
				sort := trigger.Bounds
				tt.Move(sort.X+sort.W/2, sort.Y+sort.H/2)
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
				img := tt.Image()
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					writePNG(t, filepath.Join(dir, fmt.Sprintf("note-menu-%t-%g.png", dark, scale)), img)
				}
				for _, label := range []string{"紧凑列表", "手动排序", "最早修改", "标题 Z–A"} {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing menu row %q", label)
					}
					// Exclude the check column and border. Only sample resting rows.
					r.X += 26
					r.W -= 30
					checkNeutralText(t, img, label, r, scale)
				}
				r, ok := tt.Find("最早修改")
				if !ok {
					t.Fatal("missing sort option")
				}
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
				r.X += 26
				r.W -= 30
				checkNeutralText(t, tt.Image(), "hovered sort option", r, scale)
			})
		}
	}
}

// Only sample neutral ink on neutral surfaces. A checkmark or an accent
// highlight can produce color even if DirectWrite used grayscale glyphs.
func checkNeutralText(t *testing.T, img image.Image, label string, r ui.Rect, scale float32) {
	t.Helper()
	n, d := regionSubpixelChromaCount(img, r, scale)
	if n < 12 || d < 24 {
		t.Errorf("%s: lost ClearType at %v (colored pixels=%d, max difference=%d)", label, r, n, d)
	}
}

func TestClearTypeOffsetPanels(t *testing.T) {
	const scale = 1.25
	t.Run("splitter hint", func(t *testing.T) {
		_, tt := titleBarTestApp(t, "normal", 1240, windowsTitleBar)
		tt.SetScale(scale)
		settle(tt)
		line, ok := tt.Find("调整侧边栏宽度")
		if !ok {
			t.Fatal("missing splitter")
		}
		tt.Move(line.X+line.W/2, 260)
		settle(tt)
		tip, ok := tt.Find("拖动调整宽度；双击恢复默认，默认宽度时双击展开到最宽")
		if !ok {
			t.Fatal("missing splitter hint")
		}
		checkNeutralText(t, tt.Image(), "splitter hint", tip, scale)
	})
	t.Run("combobox", func(t *testing.T) {
		value := "Apple"
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(32).AlignItems(ui.Start).Children(func() {
				chrome.Combobox(c, &value, []string{"Apple", "Orange", "Pear"}, 144, "")
			})
		}, 360, 280)
		defer tt.Close()
		tt.SetScale(scale)
		for range 2 {
			tt.Frame()
			tt.ClickAt(56, 46)
			settle(tt)
			r, ok := tt.Find("Orange")
			if !ok {
				t.Fatal("combobox did not open")
			}
			checkNeutralText(t, tt.Image(), "combobox", r, scale)
			tt.Key(0, ui.KeyEscape)
		}
	})
	t.Run("dragged dialog", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetScale(scale)
		tt.SetSize(1200, 820)
		a.workflows.open = true
		settle(tt)
		r, ok := tt.Find("自定义常用入口")
		if !ok {
			t.Fatal("missing dialog title")
		}
		dragAppTester(tt, r.X+24, r.Y+r.H/2, r.X+90, r.Y+r.H/2+50)
		settle(tt)
		moved, ok := tt.Find("自定义常用入口")
		if !ok || moved.X-r.X != 66 || moved.Y-r.Y != 50 {
			t.Fatalf("dialog drifted from drag position: %v -> %v", r, moved)
		}
		checkNeutralText(t, tt.Image(), "dragged dialog", moved, scale)
	})
}

func regionSubpixelChromaCount(img image.Image, r ui.Rect, scale float32) (chromaPixels, maxDiff int) {
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X*scale))
	y0 := max(b.Min.Y, int(r.Y*scale))
	x1 := min(b.Max.X, int((r.X+r.W)*scale))
	y1 := min(b.Max.Y, int((r.Y+r.H)*scale))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			rr, gg, bb := int(cr>>8), int(cg>>8), int(cb>>8)
			d1 := rr - gg
			if d1 < 0 {
				d1 = -d1
			}
			d2 := gg - bb
			if d2 < 0 {
				d2 = -d2
			}
			d3 := rr - bb
			if d3 < 0 {
				d3 = -d3
			}
			d := max(d1, max(d2, d3))
			if d > maxDiff {
				maxDiff = d
			}
			if d >= 6 {
				chromaPixels++
			}
		}
	}
	return chromaPixels, maxDiff
}

func TestClearTypeAcrossWorkspaceSurfaces(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			if dark {
				a.prefs.Appearance = "dark"
			} else {
				a.prefs.Appearance = "light"
			}
			a.prefs.SidebarLeft = true
			if err := vault.Write(root(a), "AlphaNote.md", "# AlphaNote\n\nReadable English and 中文 preview text.\n"); err != nil {
				t.Fatal(err)
			}
			if err := vault.Write(root(a), "BetaNote.md", "# BetaNote\n\nAnother snippet 2026-12-16 中文内容.\n"); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.open("AlphaNote.md")
			a.navigation.three = true
			a.prefs.NoteListHidden = false
			tt.SetSize(1440, 860)
			tt.SetVibrancy(true)
			tt.SetScale(1)
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			tt.Frame()

			// Idle pointer away from chrome rows.
			tt.Move(1430, 850)
			tt.Frame()
			img := tt.Image()

			check := func(label string, rect ui.Rect) {
				t.Helper()
				chroma, maxDiff := regionSubpixelChromaCount(img, rect, 1)
				if chroma == 0 {
					t.Errorf("%s (%s): lost ClearType subpixel rendering (chroma=0, maxDiff=%d, rect=%+v)", label, name, maxDiff, rect)
				}
			}

			spaceTitle, ok := tt.Find("Personal")
			if !ok {
				t.Fatal("space title Personal not found")
			}
			check("space-header", spaceTitle)

			folderRow, ok := tt.Find("Journal")
			if !ok {
				t.Fatal("sidebar folder Journal not found")
			}
			check("sidebar-folder", folderRow)

			noteBtn, ok := tt.Find("打开笔记 BetaNote.md")
			if !ok {
				t.Fatal("note list row BetaNote.md not found")
			}
			check("note-list-idle", noteBtn)

			var toolbarTitle ui.Rect
			ok = false
			if addr, addrOK := tt.Find("文档路径"); addrOK {
				for _, info := range tt.AccessAll() {
					if info.Name == "AlphaNote.md" && info.Bounds.Y < addr.Y+addr.H+2 && info.Bounds.X >= addr.X-1 {
						toolbarTitle = info.Bounds
						ok = true
						break
					}
				}
			}
			if !ok {
				t.Fatal("toolbar centered title AlphaNote.md not found")
			}
			check("toolbar-centered-title", toolbarTitle)

			// Switch to 2-column mode to verify sidebar document rows directly.
			a.navigation.three = false
			a.prefs.NoteListHidden = true
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			img = tt.Image()
			docRow, ok := tt.Find("BetaNote.md")
			if !ok {
				t.Fatal("2-col sidebar doc row BetaNote.md not found")
			}
			check("sidebar-doc-idle", docRow)

			// Verify settings overlay keeps ClearType.
			a.openSettings(tabGeneral)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			img = tt.Image()
			if settingTitle, ok := tt.Find("常规"); ok {
				check("settings-title", settingTitle)
			}
			a.settingsOpen = false

			// Verify file mode keeps ClearType.
			ext := filepath.Join(t.TempDir(), "StandaloneNote.md")
			if err := vault.Write(filepath.Dir(ext), filepath.Base(ext), "# StandaloneNote\n\nBody text.\n"); err != nil {
				t.Fatal(err)
			}
			if !a.openLooseFile(ext) {
				t.Fatal("openLooseFile failed")
			}
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			img = tt.Image()
			if tab, ok := tt.Find("StandaloneNote"); ok {
				check("filemode-tab", tab)
			}
		})
	}
}
