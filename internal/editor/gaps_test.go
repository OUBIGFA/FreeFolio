package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func TestGapBetweenCodeAndHeadingInsertsParagraph(t *testing.T) {
	e, tt := newTester("```go\nfmt.Println(1)\n```\n\n## Section Title\n")
	focus(e, tt)
	bounds, _ := tt.Find("文档")

	var between *gap
	for _, g := range e.gaps() {
		if !g.end && g.index == 1 {
			gg := g
			between = &gg
			break
		}
	}
	if between == nil {
		t.Fatalf("expected gap between code block and heading, got %+v", e.gaps())
	}

	// Hovering the midpoint shows pointer cursor and hoveredGap.
	px := bounds.X + between.rect.X + 40
	py := bounds.Y + between.rect.Y + between.rect.H/2
	tt.Move(px, py)
	tt.Frame()
	tt.Frame()
	if got, ok := e.hoveredGap(); !ok || got.index != 1 || tt.Cursor() != ui.CursorPointer {
		t.Fatalf("hover between code and heading: ok=%v got=%+v cursor=%v", ok, got, tt.Cursor())
	}

	// Clicking inserts an empty paragraph between the code block and heading.
	tt.ClickAt(px, py)
	tt.Type("Inserted note")
	if len(e.Doc.Blocks) != 3 {
		t.Fatalf("expected 3 blocks after insertion, got %d", len(e.Doc.Blocks))
	}
	if e.Doc.Blocks[0].Kind != "code" || e.Doc.Blocks[1].Kind != "paragraph" || e.Doc.Blocks[1].Text() != "Inserted note" || e.Doc.Blocks[2].Kind != "heading" {
		t.Fatalf("unexpected block order: %s / %s(%q) / %s", e.Doc.Blocks[0].Kind, e.Doc.Blocks[1].Kind, e.Doc.Blocks[1].Text(), e.Doc.Blocks[2].Kind)
	}
}

func TestGapsCoverAllAdjacentBlockTypes(t *testing.T) {
	doc := &document.Document{
		Blocks: []*document.Block{
			document.NewBlock("code", "a := 1"),
			{ID: document.NewID(), Kind: "code", Language: "mermaid", Runs: []document.Run{{Text: "graph TD\nA-->B"}}},
			{ID: document.NewID(), Kind: "heading", Level: 2, Runs: []document.Run{{Text: "H2"}}},
			document.NewBlock("paragraph", "Paragraph text"),
			document.NewBlock("rule", ""),
			document.NewBlock("quote", "Quoted line"),
			document.NewBlock("bullet", "Bullet item"),
			document.NewBlock("numbered", "Numbered item"),
			document.NewBlock("task", "Task item"),
			document.NewBlock("toggle", "Toggle item"),
			{ID: document.NewID(), Kind: "callout", Color: "blue", Runs: []document.Run{{Text: "Callout body"}}},
			document.NewBlock("math", "x^2 + y^2 = z^2"),
			document.Table(2, 2),
			{ID: document.NewID(), Kind: "image", URL: "pic.png", Runs: []document.Run{{Text: "caption"}}},
			{ID: document.NewID(), Kind: "columns", Children: []*document.Block{
				{ID: document.NewID(), Kind: "column", Children: []*document.Block{document.NewBlock("paragraph", "Col 1")}},
				{ID: document.NewID(), Kind: "column", Children: []*document.Block{document.NewBlock("paragraph", "Col 2")}},
			}},
			document.NewBlock("raw", "<div>raw html</div>"),
			document.NewBlock("raw", FormatDatabaseEmbed(DatabaseEmbedSpec{Target: "tasks.db.md"}, "")),
			{ID: document.NewID(), Kind: "paragraph", URL: "note.md#intro", Runs: []document.Run{{Text: "![[note.md#intro]]"}}},
			{ID: document.NewID(), Kind: "footnote", NoteLabel: "1", Runs: []document.Run{{Text: "Footnote text"}}},
		},
	}
	e := FromDocument(doc)
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, e, Options{Width: w, Theme: c.Theme()})
	}, 960, 3400)
	tt.Frame()
	tt.Frame()

	gaps := e.gaps()
	have := map[int]gap{}
	for _, g := range gaps {
		if !g.end {
			have[g.index] = g
		}
	}
	// Leading closed block (code at 0) offers top gap at index 0.
	if _, ok := have[0]; !ok {
		t.Fatalf("missing top gap before leading code block; gaps=%+v", gaps)
	}
	// Every seam between adjacent non-blank top-level blocks (indices 1..N-1)
	// must be present and hit-testable via gapAt.
	for i := 1; i < len(doc.Blocks); i++ {
		g, ok := have[i]
		if !ok {
			t.Fatalf("missing gap between %s[%d] and %s[%d]", doc.Blocks[i-1].Kind, i-1, doc.Blocks[i].Kind, i)
		}
		hit, ok := e.gapAt(g.rect.X+40, g.rect.Y+g.rect.H/2)
		if !ok || hit.index != i {
			t.Fatalf("gapAt failed between %s[%d] and %s[%d]: ok=%v hit=%+v rect=%+v", doc.Blocks[i-1].Kind, i-1, doc.Blocks[i].Kind, i, ok, hit, g.rect)
		}
	}
}

func TestGapDoesNotStealTextClicksOrInsertIntoFoldedHeading(t *testing.T) {
	e, tt := newTester("First paragraph\n\nSecond paragraph")
	focus(e, tt)
	bounds, _ := tt.Find("文档")
	// Clicking the middle of the second paragraph's text line places the caret
	// inside it rather than inserting a new paragraph.
	row := e.rows[1]
	tt.ClickAt(bounds.X+row.x+12, bounds.Y+row.y+10)
	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("clicking text line inserted a block: %d blocks", len(e.Doc.Blocks))
	}

	// Folded heading must not expose a gap immediately after it.
	e2, tt2 := newTester("## Folded\n\nHidden body\n\n## Next")
	e2.Doc.Blocks[0].Folded = true
	e2.ready = false
	tt2.Frame()
	for _, g := range e2.gaps() {
		if g.index == 1 || g.index == 2 {
			t.Fatalf("folded heading exposed gap %+v", g)
		}
	}
}

func TestDragSelectionStartingInGapDoesNotInsertParagraph(t *testing.T) {
	e, tt := newTester("# Title\n\n## Section\n\nFirst paragraph line\n\nSecond paragraph line")
	focus(e, tt)
	bounds, _ := tt.Find("文档")

	var between *gap
	for _, g := range e.gaps() {
		if !g.end && g.index == 2 {
			gg := g
			between = &gg
			break
		}
	}
	if between == nil {
		t.Fatalf("expected gap between heading and paragraph, got %+v", e.gaps())
	}

	startX := bounds.X + between.rect.X + 40
	startY := bounds.Y + between.rect.Y + between.rect.H/2
	endY := bounds.Y + e.rows[3].y + 10
	tt.Press(startX, startY)
	tt.Move(startX, endY)
	tt.Release(startX, endY)
	if len(e.Doc.Blocks) != 4 {
		t.Fatalf("drag starting in gap inserted a paragraph: got %d blocks", len(e.Doc.Blocks))
	}
	if e.Anchor == e.Caret {
		t.Fatalf("drag starting in gap did not select text: %d:%d", e.Anchor, e.Caret)
	}
}

func TestTopGapInsertsParagraphAboveAnyLeadingBlock(t *testing.T) {
	cases := []struct {
		name string
		md   string
	}{
		{"heading", "# Document Title\n\nBody"},
		{"paragraph", "Leading paragraph\n\nSecond paragraph"},
		{"bullet", "- First bullet\n- Second bullet"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester(tc.md)
			focus(e, tt)
			bounds, _ := tt.Find("文档")
			var top *gap
			for _, g := range e.gaps() {
				if !g.end && g.index == 0 {
					gg := g
					top = &gg
					break
				}
			}
			if top == nil {
				t.Fatalf("missing top gap above %s; gaps=%+v", tc.name, e.gaps())
			}
			// Must stay below the header hover button bar (y=12..40).
			if top.rect.Y < 40 {
				t.Fatalf("top gap overlaps header hover buttons: %+v", top.rect)
			}
			tt.Move(bounds.X+top.rect.X+40, bounds.Y+top.rect.Y+top.rect.H/2)
			tt.Frame()
			if tt.Cursor() != ui.CursorPointer {
				t.Fatalf("cursor on top gap = %v, want pointer", tt.Cursor())
			}
			beforeCount := len(e.Doc.Blocks)
			tt.ClickAt(bounds.X+top.rect.X+40, bounds.Y+top.rect.Y+top.rect.H/2)
			if len(e.Doc.Blocks) != beforeCount+1 || e.Doc.Blocks[0].Kind != "paragraph" || e.Doc.Blocks[0].Text() != "" {
				t.Fatalf("clicking top gap did not insert leading paragraph: %+v", e.Doc.Blocks)
			}
			// While the newly inserted leading paragraph is empty, top gap hides.
			for _, g := range e.gaps() {
				if g.index == 0 {
					t.Fatalf("top gap remained above blank leading paragraph: %+v", g)
				}
			}
			tt.Type("intro")
			if e.Doc.Blocks[0].Text() != "intro" {
				t.Fatalf("caret not placed in leading paragraph: %q", e.Doc.Blocks[0].Text())
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Key(ui.Cmd, ui.KeyZ)
			if len(e.Doc.Blocks) != beforeCount {
				t.Fatalf("undo did not remove top inserted paragraph: %d blocks", len(e.Doc.Blocks))
			}
		})
	}
}
