package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"testing"
)

func TestSectionEmbedRendersAndPreservesReference(t *testing.T) {
	const ref = "Notes#Topic"
	e := New("![[" + ref + "]]\n")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "image" || e.Doc.Blocks[0].URL != ref {
		t.Fatal("section not recognized")
	}
	child := ImportMarkdown("## Topic\n\nReferenced text\n\n### Details\n")
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 900, Theme: c.Theme(), LoadNoteSection: func(string) (NoteSection, error) { return NoteSection{Document: child, Key: ref, Revision: 1}, nil }})
	}, 900, 650)
	tt.Frame()
	if len(e.noteSections) == 0 {
		t.Fatal("section not laid out")
	}
	card := e.rows[0]
	preview := card.noteSection.editor
	if top := preview.rows[0].y; top < 8 || top > 16 {
		t.Errorf("first heading starts %g below the card header", top)
	}
	if later := preview.rows[2]; later.y <= later.rect.Y {
		t.Error("interior heading lost its spacing")
	}
	if abs32(card.rect.H-(36+preview.contentEnd+12+8)) > 0.5 {
		t.Errorf("card did not fit adjusted content, height %g", card.rect.H)
	}
	if got := ExportMarkdown(e.Doc); got != "![["+ref+"]]\n" {
		t.Fatal(got)
	}
}

func TestSectionEmbedCacheKeepsOnlyCurrentLayout(t *testing.T) {
	const ref = "Notes#Topic"
	e := New("![[" + ref + "]]\n")
	child := ImportMarkdown("## Topic\n\nReferenced text\n")
	width := float32(900)
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: width, Theme: c.Theme(), LoadNoteSection: func(string) (NoteSection, error) { return NoteSection{Document: child, Key: ref, Revision: 1}, nil }})
	}, 900, 650)
	tt.Frame()
	for _, w := range []float32{860, 820, 780} {
		width = w
		tt.Frame()
	}
	if len(e.noteSections) != 1 {
		t.Fatalf("section caches after resizing = %d, want 1", len(e.noteSections))
	}
}

func TestNarrowSectionKeepsSourceAndContentInsideCard(t *testing.T) {
	const ref = "设计规范和交互说明#色彩与圆角"
	e := New("![[" + ref + "]]")
	child := ImportMarkdown("## 色彩与圆角\n\n一段需要折行的正文")
	width := float32(354)
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{
			Width: width, Theme: c.Theme(),
			LoadNoteSection:   func(string) (NoteSection, error) { return NoteSection{Document: child, Key: ref}, nil },
			OpenNoteSection:   func(string) {},
			RevealNoteSection: func(string) {},
		})
	}, 354, 500)
	defer tt.Close()
	for _, width = range []float32{354, 234, 182} {
		tt.SetSize(int(width), 500)
		tt.Frame()
		card := e.rows[0]
		for _, row := range card.noteSection.editor.rows {
			if row.rect.X < 0 || row.rect.X+row.rect.W > card.rect.W+0.5 {
				t.Errorf("preview row %+v falls outside %g-wide card", row.rect, card.rect.W)
			}
		}
		source, ok := tt.Find("打开引用章节 " + ref)
		if !ok || source.W < 60 {
			t.Errorf("source title squeezed at width %g: %+v", width, source)
		}
		if _, shown := tt.Find("在文件夹中显示"); shown != (width == 354) {
			t.Errorf("unexpected reveal button at width %g: %t", width, shown)
		}
	}
}

// A section card is painted by its host, so it takes the host's page colors
// for list markers and checkboxes, and heads itself with the label written
// after "|", falling back to the reference.
func TestSectionEmbedUsesHostPageAndLabel(t *testing.T) {
	const ref = "Notes#Topic"
	e := New("![[" + ref + "|发版前必查清单]]\n\n![[" + ref + "]]\n")
	child := ImportMarkdown("## Topic\n\n- [ ] 任务\n- 列表\n")
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 900, Theme: c.Theme(), LoadNoteSection: func(string) (NoteSection, error) { return NoteSection{Document: child, Key: ref, Revision: 1}, nil }})
	}, 900, 650)
	tt.Frame()
	if len(e.noteSections) == 0 {
		t.Fatal("section not laid out")
	}
	for _, cached := range e.noteSections {
		if cached.editor == nil || cached.editor.page.Marker != e.page.Marker || e.page.Marker.A == 0 {
			t.Fatalf("section card did not take the host's page colors")
		}
	}
	if got := noteSectionTitle(e.Doc.Blocks[0]); got != "发版前必查清单" {
		t.Errorf("labeled card title %q", got)
	}
	if got := noteSectionTitle(e.Doc.Blocks[len(e.Doc.Blocks)-1]); got != ref {
		t.Errorf("unlabeled card title %q", got)
	}
}
