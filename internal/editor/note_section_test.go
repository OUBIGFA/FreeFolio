package editor

import (
	"github.com/egoist/mygo/ui"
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
