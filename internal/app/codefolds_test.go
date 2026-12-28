package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// A code block opened by hand stays open when the document is read again
// after a restart, and folding it by hand forgets it.
func TestCodeFoldKeptAcrossLaunches(t *testing.T) {
	a, tt := newTestApp(t)
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("line(%d)", i))
	}
	if err := vault.Write(root(a), "Code.md", "# Code\n\n```go\n"+strings.Join(lines, "\n")+"\n```\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Code.md")
	settle(tt)
	code := a.doc.ed.Doc.Blocks[1]
	a.doc.ed.ToggleCodeFold(code.ID)
	settle(tt)
	want := editor.CodeKey(code)
	a.saveState()

	b, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	b.tour = tour{}
	tt2 := ui.NewTester(b.View, 1200, 760)
	settle(tt2)
	if b.doc == nil || b.doc.rel != "Code.md" {
		t.Fatalf("relaunch shows %v", b.doc)
	}
	if keys, ok := b.doc.ed.CodeFoldKeys(); !ok || len(keys) != 1 || keys[0] != want {
		t.Fatalf("relaunch keeps %v (%v), want %s", keys, ok, want)
	}
	b.doc.ed.ToggleCodeFold(b.doc.ed.Doc.Blocks[1].ID)
	settle(tt2)
	if kept := b.keptCodeFolds(b.doc); len(kept) != 0 {
		t.Fatalf("folded by hand, still kept: %v", kept)
	}
}
