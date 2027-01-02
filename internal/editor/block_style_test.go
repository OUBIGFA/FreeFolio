package editor

import (
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func TestOrderedStartAndBlockBackgroundRoundTrip(t *testing.T) {
	doc := ImportMarkdown("5. first\n6. second\n")
	if doc.Blocks[0].Start != 5 {
		t.Fatal("ordered start lost")
	}
	doc.Blocks[0].Runs = []document.Run{{Text: "edited"}}
	if out := ExportMarkdown(doc); !strings.Contains(out, "5. edited") || !strings.Contains(out, "6. second") {
		t.Fatal(out)
	}
	e := FromDocument(ImportMarkdown("## Heading\n\nbody\n"))
	e.Engine.SetBlockBackground(e.Doc.Blocks[1].ID, "blue")
	md := ExportMarkdown(e.Doc)
	got := ImportMarkdown(md)
	if got.Blocks[1].Background != "blue" {
		t.Fatalf("background lost: %s", md)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ExportHTML(got), "background-color") {
		t.Fatal("HTML lost background")
	}
}

func TestBlockBackgroundFitsTextLines(t *testing.T) {
	e := New("## 复核\n\n" + strings.Repeat("这段说明需要换行。", 10) + "\n\n- 条目\n- [ ] 任务")
	for _, b := range e.Doc.Blocks {
		b.Background = "light-blue"
	}
	fill := ui.RGB(190, 224, 255)
	page := Page{CellFills: map[string]ui.Color{"light-blue": fill}}
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 560, Theme: c.Theme(), Page: page})
	}, 560, 600)
	defer tt.Close()
	tt.Frame()
	bounds, ok := tt.Find("文档")
	if !ok || len(e.rows) != 4 || len(e.rows[1].layout.Lines()) < 2 {
		t.Fatal("missing heading, wrapped paragraph or list")
	}
	img := tt.Image()
	for _, r := range e.rows {
		// Read a column inside the right padding, away from the glyphs.
		x := int(bounds.X + r.rect.X + r.rect.W - 5)
		top, end := img.Bounds().Max.Y, -1
		for y := int(bounds.Y + r.rect.Y); y < int(bounds.Y+r.rect.Y+r.rect.H); y++ {
			p := img.RGBAAt(x, y)
			if p.R == fill.R && p.G == fill.G && p.B == fill.B {
				top, end = min(top, y), y+1
			}
		}
		_, h := r.layout.Size()
		textY := bounds.Y + r.y
		if abs32(float32(top)-textY) > 1 || abs32(float32(end)-textY-h) > 1 {
			t.Errorf("%s fill %d..%d, text %.2f..%.2f", r.leaf.Block.Kind, top, end, textY, textY+h)
		}
	}
}

func TestCalloutIconFollowsFirstLine(t *testing.T) {
	e := New("> [!TIP]\n> **复核**\n>\n> - 说明\n\n正文\n\n> [!WARNING]\n> ### 需要确认的长标题，折行后图标应对齐第一行\n>\n> 正文\n\n正文\n\n> [!NOTE]\n> 单行提示")
	zoom := float32(1)
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 680, Theme: c.Theme(), FontSize: 18, LineHeight: 1.9, Zoom: zoom})
	}, 680, 1000)
	defer tt.Close()
	for _, zoom = range []float32{1, 1.5, 0.7} {
		tt.Frame()
		count := 0
		for _, b := range e.Doc.Blocks {
			if b.Kind != "callout" {
				continue
			}
			count++
			first := b
			if len(b.Children) > 0 {
				first = b.Children[0]
			}
			r := e.indexedRow(e.rowIDs[first.ID])
			line := r.layout.Lines()[0].Rect
			icon := e.calloutIconBox(*e.indexedDecoration(e.decorationIDs[b.ID]))
			if abs32(icon.Y+icon.H/2-(r.y+line.Y+line.H/2)) > 0.5 || icon.X+icon.W > r.x+0.5 {
				t.Errorf("%s at zoom %g: icon %+v, first line %+v at %v,%v", first.Kind, zoom, icon, line, r.x, r.y)
			}
			e.OpenColorPicker(b.ID)
			if !e.colorOpen || e.colorAt != icon {
				t.Errorf("picker anchored at %+v, want %+v", e.colorAt, icon)
			}
			e.colorOpen = false
		}
		if count != 3 {
			t.Fatalf("got %d callouts", count)
		}
	}
}
