package app

import (
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

func TestFileTabsCloseWhenFilesAreDeleted(t *testing.T) {
	a, _ := newTestApp(t)
	closed := 0
	a.closeMain = func() { closed++ }
	first := externalFile(t, "First.md", "# First\n")
	second := externalFile(t, "Second.md", "# Second\n")
	if !a.openSystemFile(first) || !a.openSystemFile(second) {
		t.Fatal("open")
	}
	f := a.files
	firstRel, secondRel := f.order[0], f.order[1]

	// A background tab closes as its file goes.
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	a.externalChanged(f.locations, firstRel, first, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "First.md"}})
	if slices.Contains(f.order, firstRel) || a.fileTabShown() != secondRel {
		t.Fatalf("background tab kept: order=%q shown=%q", f.order, a.fileTabShown())
	}

	// The shown tab closes too, leaving the empty browser, not closing the window.
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	a.externalChanged(f.locations, secondRel, second, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "Second.md"}})
	if len(f.order) != 0 || a.doc != nil || a.files != f || closed != 0 {
		t.Fatalf("shown tab kept: order=%q doc=%v closed=%d", f.order, a.doc != nil, closed)
	}
}

func TestDeletedFileTabKeepsUnsavedEdits(t *testing.T) {
	a, _ := newTestApp(t)
	full := externalFile(t, "Draft.md", "# Draft\n")
	if !a.openSystemFile(full) {
		t.Fatal("open")
	}
	f, rel := a.files, a.fileTabShown()
	a.doc.ed.ReplaceText(nil, "unsaved ")
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	a.externalChanged(f.locations, rel, full, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "Draft.md"}})
	if !slices.Contains(f.order, rel) || a.doc == nil {
		t.Fatal("tab with unsaved edits closed")
	}
}
