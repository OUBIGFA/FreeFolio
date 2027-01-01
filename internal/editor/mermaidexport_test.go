package editor

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func TestMermaidExportBackground(t *testing.T) {
	e, _ := newTester(flowMermaidMD)
	r := MermaidExport{diagram: *e.rows[0].mermaid, scale: 1}
	th := ui.DarkTheme()
	img, err := r.Raster(th, Page{})
	if err != nil || img.RGBAAt(0, 0).A != 255 {
		t.Fatal("missing background", err)
	}
	r.background = "透明"
	r.scale = 3
	alpha, err := r.Raster(th, Page{})
	if err != nil {
		t.Fatal(err)
	}
	if alpha.RGBAAt(0, 0).A != 0 || alpha.Bounds().Dx() != 3*img.Bounds().Dx() || alpha.Bounds().Dy() != 3*img.Bounds().Dy() {
		t.Fatalf("bad transparent PNG %v %v corner=%v", img.Bounds(), alpha.Bounds(), alpha.RGBAAt(0, 0))
	}
	if svg := r.Vector(th, Page{}); !bytes.Contains(svg, []byte("Begin")) || bytes.Contains(svg, []byte(`<rect x="0" y="0"`)) {
		t.Fatalf("bad SVG: %s", svg)
	}
	r.diagram.H = 2100
	tall, err := r.Raster(th, Page{})
	if err != nil || tall.Bounds().Dy() != 6372 {
		t.Fatal("standalone export inherited the DOCX limit", err)
	}
	r.diagram.H = 20000
	if _, err := r.Raster(th, Page{}); err == nil {
		t.Fatal("oversized allocation allowed")
	}
}

func TestDiagramExportInteraction(t *testing.T) {
	for _, locked := range []bool{false, true} {
		e := New(flowMermaidMD)
		e.SetReadOnly(locked)
		var got MermaidExport
		tt := ui.NewTester(func(c *ui.Context) {
			w, _ := c.Size()
			View(c, e, Options{Width: w, Theme: c.Theme(), ExportMermaid: func(r MermaidExport) { got = r }})
		}, 900, 650)
		defer tt.Close()
		tt.Frame()
		d := *e.indexedDecoration(e.decorationIDs[e.rows[0].leaf.Block.ID])
		b, _ := tt.Find("文档")
		r := mermaidExportButton(d, locked)
		tt.Move(b.X+r.X+8, b.Y+r.Y+8)
		tt.Frame()
		tt.ClickAt(b.X+r.X+8, b.Y+r.Y+8)
		tt.Frame()
		if err := tt.Click("导出 SVG…"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if !got.SVG || got.scale != 2 {
			t.Fatal("no export", locked)
		}
	}
}

func TestDiagramExportAfterScroll(t *testing.T) {
	e := New(strings.Repeat("Before\n\n", 30) + flowMermaidMD + "\n\n" + strings.Repeat("After\n\n", 25))
	var got MermaidExport
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, e, Options{Width: w, Theme: c.Theme(), ExportMermaid: func(r MermaidExport) { got = r }})
	}, 620, 450)
	defer tt.Close()
	tt.Frame()
	e.Scroll.Y = e.indexedRow(30).rect.Y - 50
	tt.Frame()
	tt.Frame()
	d := *e.indexedDecoration(e.decorationIDs[e.indexedRow(30).leaf.Block.ID])
	r := mermaidExportButton(d, false)
	x, y := e.scrollBounds.X+r.X+8, e.scrollBounds.Y+r.Y-e.Scroll.Y+8
	tt.Move(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if err := tt.ChooseMenuItem("复制为 PNG 图片"); err != nil || !got.Copy {
		t.Fatalf("export at %.0f,%.0f after scroll %.0f: %v, %v", x, y, e.Scroll.Y, err, tt.Menu())
	}
}

func TestDiagramStarters(t *testing.T) {
	for _, src := range []string{defaultMermaidRadar, defaultMermaidKanban, defaultMermaidPacket} {
		e, tt := newTester(strings.Repeat("`", 3) + "mermaid\n" + src + "\n" + strings.Repeat("`", 3))
		if e.rows[0].mermaid == nil {
			t.Fatalf("%s %v", src, e.rows[0].mermaidErr)
		}
		req := MermaidExport{diagram: *e.rows[0].mermaid, scale: 1}
		if img, err := req.Raster(ui.LightTheme(), Page{}); err != nil || img.Bounds().Empty() || len(req.Vector(ui.LightTheme(), Page{})) < 300 {
			t.Fatal(err)
		}
		tt.Close()
	}
}
func TestFenceCompletionAndEscape(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyEnter, ui.KeyEscape} {
		e, tt := newTester("")
		defer tt.Close()
		focus(e, tt)
		tt.Type("```py")
		tt.Frame()
		if !e.complete.open {
			t.Fatal(e.Text())
		}
		tt.Key(0, key)
		tt.Frame()
		switch key {
		case ui.KeyTab:
			if e.Text() != "```python" {
				t.Fatal(e.Text())
			}
		case ui.KeyEnter:
			if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != "python" {
				t.Fatal(b.Kind, b.Language, e.Text())
			}
		case ui.KeyEscape:
			if e.complete.open || e.Text() != "```py" {
				t.Fatal(e.Text())
			}
		}
	}
}
func TestDecoratedGraphemeSpacing(t *testing.T) {
	for _, text := range []string{"1️⃣", "👨‍👩‍👧", "🇨🇳", "é"} {
		spans := padAnnotations([]ui.Span{{Text: text}}, []document.Run{{Text: text, Style: document.Style{Kbd: true}}}, 15)
		if len(spans) != 1 || spans[0].Text != text || spans[0].LetterSpacing == 0 {
			t.Fatalf("%q %#v", text, spans)
		}
	}
}

func BenchmarkDecoratedSpacing(b *testing.B) {
	for _, count := range []int{100, 200, 400, 800} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			var runs []document.Run
			for range count {
				runs = append(runs, document.Run{Text: "test", Style: document.Style{Kbd: true}}, document.Run{Text: " text "})
			}
			spans := []ui.Span{{Text: strings.Repeat("test text ", count)}}
			for b.Loop() {
				padAnnotations(spans, runs, 15)
			}
		})
	}
}

func TestMarkdownLiteralHashRoundTrip(t *testing.T) {
	e, tt := newTester("")
	defer tt.Close()
	focus(e, tt)
	tt.Type("\\")
	tt.Type("#")
	tt.Type("abc")
	if got := strings.TrimSpace(ExportMarkdown(e.Doc)); got != "\\#abc" {
		t.Fatal(got)
	}
	e, tt = newTester("")
	defer tt.Close()
	focus(e, tt)
	e.pasteSelection(func() string { return "\\#" })
	if e.Text() != "#" || strings.TrimSpace(ExportMarkdown(e.Doc)) != "\\#" {
		t.Fatalf("%q %q", e.Text(), ExportMarkdown(e.Doc))
	}
	doc := ImportMarkdown("[[A|\\#one]] [[B|\\#two]] and \\#note")
	doc.MapProse(func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "[[A|", "[[Longer|"), "[[B|", "[[中文|")
	})
	if got := strings.TrimSpace(ExportMarkdown(doc)); got != "[[Longer|\\#one]] [[中文|\\#two]] and \\#note" {
		t.Fatal(got)
	}
}
