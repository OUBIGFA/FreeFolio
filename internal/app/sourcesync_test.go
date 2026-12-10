package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// In the split, the pane the reader scrolls leads and the other follows to
// the same block; the tops and the ends of both panes meet.
func TestSourceSplitScrollSync(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1240, 820)
	var b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "## Section %d\n\nBody of section %d.\n\n", i, i)
	}
	if err := vault.Write(root(a), "Long.md", b.String()); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Long.md")
	tt.Frame()
	// From rich text the palette opens source and preview side by side.
	a.openPalette()
	tt.Frame()
	a.palette.query = "双屏对照"
	settle(tt)
	if err := tt.Click("富文本与源码双屏对照"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.doc.source || !a.doc.sourceSplit {
		t.Fatalf("side by side: source=%v split=%v", a.doc.source, a.doc.sourceSplit)
	}
	d := a.doc
	ed := d.sourcePreviewEd
	if ed == nil || d.previewScroll.MaxY <= 0 || ed.Scroll.MaxY <= 0 {
		t.Fatalf("split not scrollable: ed=%v src=%v", ed != nil, d.previewScroll.MaxY)
	}
	if d.previewScroll.Y != 0 || ed.Scroll.Y != 0 {
		t.Fatalf("tops differ: source %v preview %v", d.previewScroll.Y, ed.Scroll.Y)
	}

	// Source leads: the block at the preview's top is the one the source's
	// top line belongs to, section 20 starting at line 76.
	d.previewScroll.Y = d.sourceLines.Top(76)
	tt.Frame()
	tt.Frame()
	if i, _, _ := ed.BlockAtY(ed.Scroll.Y); ed.Doc.Blocks[i].Text() != "Section 20" {
		t.Fatalf("preview top %q at %v", ed.Doc.Blocks[i].Text(), ed.Scroll.Y)
	}

	// Preview leads: scroll the preview to section 40, the source follows.
	y, _ := ed.BlockY(78, 0)
	ed.Scroll.Y = y
	tt.Frame()
	tt.Frame()
	if line := d.sourceLines.At(d.previewScroll.Y + 1); line != 156 {
		t.Fatalf("source top line %d, want 156 (section 40)", line)
	}

	// Ends meet.
	d.previewScroll.Y = d.previewScroll.MaxY
	tt.Frame()
	tt.Frame()
	if ed.Scroll.Y < ed.Scroll.MaxY-1 {
		t.Fatalf("preview %v of %v at the source's end", ed.Scroll.Y, ed.Scroll.MaxY)
	}
}
