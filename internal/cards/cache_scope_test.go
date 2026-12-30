package cards

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCardCacheRespectsCurrentSpaces(t *testing.T) {
	sp := SpaceRef{ID: "private", Name: "Original", Root: t.TempDir()}
	if _, _, err := Save(sp.Root, Card{SpaceID: sp.ID, Title: "Memo", Body: "private contents"}); err != nil {
		t.Fatal(err)
	}
	index := NewIndex()
	index.Refresh([]SpaceRef{sp})
	cache := filepath.Join(t.TempDir(), "index.json")
	if err := SaveCache(cache, index); err != nil {
		t.Fatal(err)
	}
	for _, spaces := range [][]SpaceRef{nil, {}, {{ID: sp.ID, Root: t.TempDir()}}, {{ID: "other", Root: sp.Root}}} {
		got, err := LoadCache(cache, spaces)
		if err == nil && len(got.All()) != 0 {
			t.Errorf("removed space visible in cache for %v", spaces)
		}
	}
	sp.Name = "Renamed"
	got, err := LoadCache(cache, []SpaceRef{sp})
	if err != nil || len(got.All()) != 1 || got.All()[0].SpaceName != sp.Name {
		t.Fatalf("failed to load current space after rename: %v", err)
	}
	// A damaged but structurally valid body must not supersede Markdown
	// indefinitely just because the source timestamp and size still match.
	data, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(data, []byte("private contents"))
	if i < 0 {
		t.Fatal("missing card body in saved cache")
	}
	data[i] ^= 1
	if err := os.WriteFile(cache, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(cache, []SpaceRef{sp}); err == nil {
		t.Fatal("accepted a corrupted cache")
	}
}

func TestCardSnapshotRenameAndDelete(t *testing.T) {
	sp := SpaceRef{ID: "s", Root: t.TempDir()}
	c, _, err := Save(sp.Root, Card{SpaceID: sp.ID, Title: "One", Body: "First"})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := RefreshSnapshot(nil, []SpaceRef{sp})
	if ix, changed := RefreshSnapshot(before, []SpaceRef{sp}); changed || ix != before {
		t.Fatal("unchanged snapshot replaced")
	}
	c.Title = "Two"
	c, old, err := Save(sp.Root, c)
	if err != nil {
		t.Fatal(err)
	}
	after := before.WithSaved(c, old, sp.Root)
	deleted := after.WithoutRel(sp.ID, c.RelPath)
	if got, ok := before.FindByRel(sp.ID, old); !ok || got.Title != "One" {
		t.Fatal("rename mutated previous snapshot")
	}
	if _, ok := after.FindByRel(sp.ID, old); ok {
		t.Fatal("old path survived rename")
	}
	if got, ok := after.FindByRel(sp.ID, c.RelPath); !ok || got.Title != "Two" {
		t.Fatal("delete mutated previous snapshot")
	}
	if len(deleted.All()) != 0 {
		t.Fatal("deleted card remains indexed")
	}
}
