package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"strings"
	"testing"
)

func TestMergeNotesCreatesCopyAndRebasesResources(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	vault.Write(sp.Root, "Journal/Ideas.md", "# Ideas\n\n![photo](pic.png)\n\nfirst body")
	a.refreshTree()
	a.merging.prepare([]string{"Journal/Ideas.md", "Welcome.md"})
	if a.merging.err != "" {
		t.Fatal(a.merging.err)
	}
	if !strings.Contains(a.merging.preview, "Journal/pic.png") || !strings.Contains(a.merging.preview, "first body") {
		t.Fatal(a.merging.preview)
	}
	a.merging.save()
	if a.merging.err != "" {
		t.Fatal(a.merging.err)
	}
	if a.doc == nil || !strings.HasPrefix(a.doc.rel, "Merged note") {
		t.Fatal("no merged note")
	}
	original, _ := vault.Read(sp.Root, "Journal/Ideas.md")
	if !strings.Contains(original, "![photo](pic.png)") {
		t.Fatal("source modified")
	}
}

func TestMergeNotesRebasesInlinePicturesWithoutChangingCode(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	text := "# Source\n\nBefore ![photo](pic.png) after\n\n`![example](example.png)`\n"
	if err := vault.Write(sp.Root, "Journal/Inline.md", text); err != nil {
		t.Fatal(err)
	}
	a.merging.prepare([]string{"Journal/Inline.md", "Welcome.md"})
	if a.merging.err != "" {
		t.Fatal(a.merging.err)
	}
	if !strings.Contains(a.merging.preview, "![photo](Journal/pic.png)") {
		t.Fatalf("inline image lost its source directory: %s", a.merging.preview)
	}
	if !strings.Contains(a.merging.preview, "`![example](example.png)`") {
		t.Fatalf("code example was rewritten: %s", a.merging.preview)
	}
}
