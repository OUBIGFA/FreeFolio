package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestUnidirectionalLinkHoverPreviewAndActions(t *testing.T) {
	e := New("Visit [FreeFolio](https://github.com/OUBIGFA/FreeFolio) today.")
	opened := ""
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{
			Width:    800,
			Theme:    c.Theme(),
			OpenLink: func(u string) { opened = u },
		})
	}, 800, 600)
	tt.Frame()
	r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 9, End: 9})
	if !ok {
		t.Fatal("link bounds missing")
	}
	b, _ := tt.Find("文档")
	tt.Move(b.X+r.X+2, b.Y+r.Y+8)
	tt.Frame()
	if tt.HasText("复制链接") {
		t.Fatal("hover preview opened before delay")
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("github.com") || !tt.HasText("https://github.com/OUBIGFA/FreeFolio") || !tt.HasText("复制链接") {
		t.Fatalf("unidirectional link hover card missing content: %q", tt.Texts())
	}
	if err := tt.Click("复制链接"); err != nil {
		t.Fatalf("copy link click failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已复制") {
		t.Fatalf("expected copied feedback, got %q", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("edit link click failed: %v", err)
	}
	tt.Frame()
	if !e.linkOpen || !tt.HasText("编辑链接") {
		t.Fatalf("edit button did not open link popover: open=%v texts=%q", e.linkOpen, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.linkOpen {
		t.Fatal("escape did not close link popover")
	}
	// Hover again and click 打开链接.
	tt.Move(b.X+r.X+2, b.Y+r.Y+8)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("打开链接"); err != nil {
		t.Fatalf("open link click failed: %v", err)
	}
	if opened != "https://github.com/OUBIGFA/FreeFolio" {
		t.Fatalf("opened = %q, want repo URL", opened)
	}
}

func TestWikiHoverPreviewRichCardAndMissingCreate(t *testing.T) {
	e := New("See [[Roadmap]] and [[Unwritten]].")
	opened := ""
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{
			Width:    800,
			Theme:    c.Theme(),
			OpenWiki: func(name string) { opened = name },
			PreviewWiki: func(name string) WikiPreview {
				if name == "Unwritten" {
					return WikiPreview{Title: name, Missing: true}
				}
				return WikiPreview{
					Title:     "Roadmap",
					Location:  "Personal / Product",
					Updated:   "修改于 2 小时前",
					Text:      "本季度重点打磨桌面端视觉一致性、白板 AI 节点体验与离线搜索速度。",
					Tags:      []string{"设计", "路线图"},
					Backlinks: 4,
				}
			},
		})
	}, 800, 600)
	tt.Frame()
	b, _ := tt.Find("文档")
	r, _, _ := e.BoundsForRange(ui.TextInputRange{Start: 8, End: 8})
	tt.Move(b.X+r.X+2, b.Y+r.Y+8)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"Roadmap", "Personal / Product · 修改于 2 小时前", "#设计", "打开笔记"} {
		if !tt.HasText(want) {
			t.Fatalf("wiki hover card missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("打开笔记"); err != nil {
		t.Fatalf("open note click failed: %v", err)
	}
	if opened != "Roadmap" {
		t.Fatalf("opened = %q, want Roadmap", opened)
	}

	// Missing note offers quick create action.
	r2, _, _ := e.BoundsForRange(ui.TextInputRange{Start: 24, End: 24})
	tt.Move(b.X+r2.X+2, b.Y+r2.Y+8)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("尚未创建这篇笔记") || !tt.HasText("创建笔记") {
		t.Fatalf("missing note card incomplete: %q", tt.Texts())
	}
}

func TestLinkHoverPreviewsSnapshot(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir == "" {
		t.Skip("set FREEFOLIO_SNAPSHOT to inspect link hover previews")
	}
	save := func(name string, tt *ui.Tester) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		e := New("# 链接与双链预览\n\n查看双链 [[产品设计规范]] 与单向链接 [FreeFolio 仓库](https://github.com/OUBIGFA/FreeFolio) 的悬停效果。")
		tt := ui.NewTester(func(c *ui.Context) {
			View(c, e, Options{
				Width:    760,
				Theme:    c.Theme(),
				OpenLink: func(string) {},
				OpenWiki: func(string) {},
				PreviewWiki: func(name string) WikiPreview {
					return WikiPreview{
						Title:    name,
						Location: "Personal / 设计",
						Updated:  "修改于 1 小时前",
						Text:     "FreeFolio 采用克制安静的中性桌面写作视觉体系，强调清晰的三阶信息分层、4px 栅格对齐与极简功能动效。",
						Tags:     []string{"视觉规范", "桌面端"},
					}
				},
			})
		}, 760, 420)
		tt.SetDark(dark)
		tt.Frame()
		b, _ := tt.Find("文档")
		// Wiki link hover snapshot.
		rw, _, _ := e.BoundsForRange(ui.TextInputRange{Start: 18, End: 18})
		tt.Move(b.X+rw.X+4, b.Y+rw.Y+8)
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		save("link-wiki-hover-"+suffix+".png", tt)

		// Unidirectional link hover snapshot.
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		rl, _, _ := e.BoundsForRange(ui.TextInputRange{Start: 35, End: 35})
		tt.Move(b.X+rl.X+4, b.Y+rl.Y+8)
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		save("link-url-hover-"+suffix+".png", tt)

		// Link edit popover snapshot.
		if err := tt.Click("编辑"); err != nil {
			t.Fatalf("open edit popover (%s): %v", suffix, err)
		}
		tt.Frame()
		save("link-edit-popover-"+suffix+".png", tt)
	}
}
