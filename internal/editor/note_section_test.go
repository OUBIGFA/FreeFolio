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
	child := ImportMarkdown("## Topic\n\nReferenced text\n")
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 900, Theme: c.Theme(), LoadNoteSection: func(string) (NoteSection, error) { return NoteSection{Document: child, Key: ref, Revision: 1}, nil }})
	}, 900, 650)
	tt.Frame()
	if len(e.noteSections) == 0 {
		t.Fatal("section not laid out")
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
