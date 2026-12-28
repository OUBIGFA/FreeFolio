package editor

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestSourceMapUsesOriginalCRLFAndRepeatedBlocks(t *testing.T) {
	md := "---\r\ntitle: 测试\r\n---\r\n\r\n# Same\r\n\r\ntext\r\n\r\n# Same\r\n\r\ntext\r\n"
	doc := ImportMarkdown(md)
	last := doc.Blocks[len(doc.Blocks)-1]
	want := utf8.RuneCountInString(md[:strings.LastIndex(md, "text")])
	if got := MarkdownBlockSourceOffset(doc, md, last.ID); got != want {
		t.Fatalf("offset %d want %d", got, want)
	}
	if id, before := MarkdownBlockAtRuneOffset(doc, md, want+2); id != last.ID || before {
		t.Fatalf("block %s before %t", id, before)
	}
	if _, before := MarkdownBlockAtRuneOffset(doc, md, 3); !before {
		t.Fatal("frontmatter not recognized")
	}
}

// TextMargins reports the margins layout uses, so a host can set other
// text in the rich page's column at any width, column and zoom.
func TestTextMarginsMatchLayout(t *testing.T) {
	for _, o := range []Options{
		{Width: 1400},
		{Width: 1400, Column: 640},
		{Width: 1400, Column: 640, Zoom: 1.5},
		{Width: 1400, Column: FullColumn},
		{Width: 1400, FullWidth: true},
		{Width: 600},
	} {
		e := New("Body\n")
		o.Theme = ui.LightTheme()
		e.layout(o)
		left, right := TextMargins(o)
		if left != e.padding || right != e.rightPadding {
			t.Fatalf("%+v: margins %v %v, layout %v %v", o, left, right, e.padding, e.rightPadding)
		}
	}
}

// BlockAtY and BlockY are inverse, and the first band starts at the page
// top so both panes of a split meet at 0.
func TestBlockAtYRoundTrips(t *testing.T) {
	e := New(strings.Repeat("Paragraph text.\n\n", 30))
	e.layout(Options{Width: 900, Theme: ui.LightTheme()})
	if i, frac, ok := e.BlockAtY(0); !ok || i != 0 || frac != 0 {
		t.Fatalf("top: %v %v %v", i, frac, ok)
	}
	for _, y := range []float32{37, 400, 911} {
		i, frac, ok := e.BlockAtY(y)
		if !ok {
			t.Fatal("not laid out")
		}
		if back, _ := e.BlockY(i, frac); back < y-0.5 || back > y+0.5 {
			t.Fatalf("y %v: block %d frac %v back %v", y, i, frac, back)
		}
	}
	offsets := MarkdownBlockSourceOffsets(e.Doc, strings.Repeat("Paragraph text.\n\n", 30))
	if len(offsets) != len(e.Doc.Blocks) || offsets[1] != 17 {
		t.Fatalf("offsets %v", offsets[:min(3, len(offsets))])
	}
}
