package editor

import (
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// A change whose last block has no text, as an image without a description,
// a divider or an empty paragraph, still maps to a native edit.
func TestMarkdownFileEditsEndingAtTextlessBlock(t *testing.T) {
	for _, tail := range []string{"![](photo.png)", "---"} {
		source := "intro\n\nmoved entry\n\n" + tail + "\n\nlast\n"
		after := "intro\n\nlast\n"
		d := ImportMarkdown(source)
		e := document.NewEngine(d)
		ops, err := MarkdownFileEdits(d, after)
		if err != nil {
			t.Fatalf("%s: %v", tail, err)
		}
		if _, err = e.ApplyAI(ops); err != nil {
			t.Fatalf("%s: %v", tail, err)
		}
		if got := ExportMarkdown(e.Doc); strings.TrimSpace(got) != strings.TrimSpace(after) {
			t.Fatalf("%s: %q", tail, got)
		}
	}
}
