package assetlibrary

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanReferencesLiveNotesAndDuplicateBytes(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	if err := os.MkdirAll(assets, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.png", "b.png"} {
		if err := os.WriteFile(filepath.Join(assets, name), []byte("same"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	note := filepath.Join(root, "note.md")
	if err := os.WriteFile(note, []byte("![old](assets/b.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := Scan(context.Background(), Request{Root: root, Live: map[string]string{note: "---\ntags: [art]\n---\n![live](assets/a.png)"}})
	if err != nil || len(items) != 2 {
		t.Fatalf("%+v %v", items, err)
	}
	for _, item := range items {
		if item.Duplicates != 2 {
			t.Fatal(item)
		}
		if filepath.Base(item.Path) == "a.png" && (len(item.References) != 1 || len(item.Tags) != 1) {
			t.Fatal(item)
		}
		if filepath.Base(item.Path) == "b.png" && len(item.References) != 0 {
			t.Fatal("stale source reference")
		}
	}
}
