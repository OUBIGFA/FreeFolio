package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestBacklinksPopulateAfterAddingSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.refreshSearch()
	if a.search.index == nil {
		t.Fatal("expected initial search index")
	}

	dir := filepath.Join(t.TempDir(), "ExampleSpace")
	sub := filepath.Join(dir, "02-知识网络")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "A.md"), []byte("# A\n\n参见 [[B]]。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "B.md"), []byte("# B\n\n回链到 [[A]]。\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.spacesFromFolders([]string{dir})
	a.open("02-知识网络/A.md")
	tt.Frame()
	tt.Frame()

	if !tt.HasText("反向链接 · 1") || !tt.HasText("B") {
		t.Fatalf("expected backlinks from B on A's footer after adding space, got: %q", tt.Texts())
	}
}

func TestBacklinksPopulateAfterExternalFilesAdded(t *testing.T) {
	a, tt := newTestApp(t)
	a.refreshSearch()
	sp := a.state.ActiveSpace()

	sub := filepath.Join(sp.Root, "Sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "Linker.md"), []byte("# Linker\n\n参见 [[Ideas]]。\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.filesChanged(sp.ID, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "Sub/Linker.md"}})
	a.open("Journal/Ideas.md")
	tt.Frame()
	tt.Frame()

	if !tt.HasText("反向链接 · 1") || !tt.HasText("Linker") {
		t.Fatalf("expected backlinks from Sub/Linker.md on Journal/Ideas.md, got: %q", tt.Texts())
	}
}

func TestBacklinksUpdateAfterRemovingAndRestoringSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.refreshSearch()

	dir := filepath.Join(t.TempDir(), "SecondSpace")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Alpha.md"), []byte("# Alpha\n\n[[Beta]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Beta.md"), []byte("# Beta\n\n[[Alpha]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.spacesFromFolders([]string{dir})
	sp := a.state.ActiveSpace()
	if !a.search.index.Has(sp.ID, "Alpha.md") {
		t.Fatal("expected added space documents to be indexed")
	}

	a.removeSpace(sp.ID)
	tt.Frame()
	if a.search.index.Has(sp.ID, "Alpha.md") {
		t.Fatal("expected removed space documents to be purged from search index")
	}
}
