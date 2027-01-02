package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// The selection bar's highlighter sets the text's color and background, as
// AFFiNE's does, and Markdown keeps both.
func TestTextColorPanelSetsColorAndBackground(t *testing.T) {
	e, tt := newTester("Plain colored text")
	focus(e, tt)
	e.SetSelection(6, 13)
	tt.Frame()
	if err := tt.Click("颜色与背景"); err != nil {
		t.Fatal(err)
	}
	if !e.colorPanel || !tt.HasText("默认颜色") || !tt.HasText("默认背景") {
		t.Fatalf("picker not open: %q", tt.Texts())
	}
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	if e.colorPanel {
		t.Fatal("picker stayed open after a choice")
	}
	tt.Frame()
	if err := tt.Click("颜色与背景"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("浅黄"); err != nil {
		t.Fatal(err)
	}
	r := e.Doc.Blocks[0].Runs[1]
	if r.Text != "colored" || r.Style.Color != "red" || r.Style.Background != "light-yellow" {
		t.Fatalf("styled runs %+v", e.Doc.Blocks[0].Runs)
	}
	round := ImportMarkdown(ExportMarkdown(e.Doc))
	if s := round.Blocks[0].Runs[1].Style; s.Color != "red" || s.Background != "light-yellow" {
		t.Fatalf("Markdown lost the colors: %+v", round.Blocks[0].Runs)
	}
	// The defaults take each away; Escape closes the picker.
	tt.Frame()
	tt.Click("颜色与背景")
	if err := tt.Click("默认颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Click("颜色与背景")
	if err := tt.Click("默认背景"); err != nil {
		t.Fatal(err)
	}
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || runs[0].Style.Color != "" || runs[0].Style.Background != "" {
		t.Fatalf("defaults kept colors: %+v", runs)
	}
	tt.Frame()
	tt.Click("颜色与背景")
	tt.Key(0, ui.KeyEscape)
	if e.colorPanel {
		t.Fatal("escape")
	}
}

func TestTextBackgroundCentered(t *testing.T) {
	e := New("# 颜色与背景\n\n正文底色\n\n- 列表项目\n\n## 混合 Text\n\n| 表格内容 | 示例 |\n| --- | --- |\n| 格内底色 | ABC |\n\nHELLO WORLD\n\nexample text\n\n中英文 H")
	fill := ui.RGB(150, 218, 255)
	page := Page{Highlights: map[string]ui.Color{"light-blue": fill}}
	for _, leaf := range e.Doc.Leaves() {
		for i := range leaf.Block.Runs {
			leaf.Block.Runs[i].Style.Background = "light-blue"
			if leaf.Block.Kind == "paragraph" && leaf.Block.Text() != "正文底色" {
				leaf.Block.Runs[i].Style.Size = 2
			}
		}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 700, Theme: c.Theme(), Page: page, FontSize: 24, LineHeight: 1.9})
	}, 700, 700)
	defer tt.Close()
	tt.Frame()
	bounds, ok := tt.Find("文档")
	if !ok || len(e.rows) != 11 {
		t.Fatalf("expected eleven lines of text, got %d", len(e.rows))
	}
	img := tt.Image()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "inline-color.png"))
	}
	for _, r := range e.rows {
		line := r.layout.Lines()[0]
		top, bottom := img.Bounds().Max.Y, -1
		first, last := top, bottom
		for y := int(bounds.Y+r.y+line.Rect.Y) - 8; y < int(bounds.Y+r.y+line.Rect.Y+line.Rect.H)+8; y++ {
			for x := int(bounds.X + r.x + line.Rect.X); x < int(bounds.X+r.x+line.Rect.X+line.Rect.W); x++ {
				p := img.RGBAAt(x, y)
				if p.R == fill.R && p.G == fill.G && p.B == fill.B {
					top, bottom = min(top, y), max(bottom, y)
				}
				if p.R < 96 && p.G < 96 && p.B < 96 {
					first, last = min(first, y), max(last, y)
				}
			}
		}
		if top >= first || last >= bottom || first > last || abs32(float32(top+bottom-first-last)/2) > 1 {
			t.Errorf("%s background %d..%d, ink %d..%d", r.leaf.Block.Text(), top, bottom, first, last)
		}
	}
}

func TestWrappedBackgroundUsesVisualLines(t *testing.T) {
	for _, zoom := range []float32{.7, 1, 1.5, 2} {
		l := ui.ShapeRichText([]ui.Span{
			{Text: "长内容 😀", Highlight: ui.Hex("#A6E2FA")},
			{Text: "混合文字 Mixed text 和多行底色，换行后对齐", Weight: 600, Highlight: ui.Hex("#A6E2FA")},
		}, ui.Font{Size: 20 * zoom, LineHeight: 1.6}, 134*zoom)
		lines, fills := l.Lines(), l.Highlights()
		if len(lines) < 2 || len(lines) != len(fills) {
			t.Fatalf("zoom %g: %d lines, %d backgrounds", zoom, len(lines), len(fills))
		}
		for i, h := range fills {
			if h.Rect.H <= 0 || i > 0 && h.Rect.Y < fills[i-1].Rect.Y+fills[i-1].Rect.H-.01 {
				t.Fatalf("zoom %g: overlapping or empty fill %v", zoom, h)
			}
		}
	}
}
