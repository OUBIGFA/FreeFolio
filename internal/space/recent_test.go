package space

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecentDocumentsFollowRenameMoveAndDeletion(t *testing.T) {
	s := &State{}
	a, b := s.Add("A", "/a"), s.Add("B", "/b")
	s.RememberOpen(a.ID, "folder/note.md")
	s.RememberOpen(b.ID, "other.md")
	s.RememberOpen(a.ID, "folder/note.md")
	if len(s.Recent) != 2 || s.Recent[1].Space != a.ID {
		t.Fatal("reopening must reorder without duplicating")
	}
	s.Renamed(a.ID, "folder", "renamed")
	if s.Recent[1].Path != "renamed/note.md" {
		t.Fatal(s.Recent)
	}
	s.MovedAcross(a.ID, "renamed", b.ID, "moved")
	if s.Recent[1] != (Favorite{b.ID, "moved/note.md"}) {
		t.Fatal(s.Recent)
	}
	s.Forget(b.ID, "moved")
	if len(s.Recent) != 1 {
		t.Fatal(s.Recent)
	}
	if err := s.Remove(b.ID); err != nil || len(s.Recent) != 0 {
		t.Fatal(s.Recent, err)
	}
}

func TestRecentMigrationAndClearStayEmpty(t *testing.T) {
	file := filepath.Join(t.TempDir(), "spaces.json")
	if err := os.WriteFile(file, []byte(`{"version":16,"spaces":[{"id":"a","lastOpen":"old.md"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(file)
	s, err := store.Load()
	if err != nil || len(s.Recent) != 1 || s.Recent[0].Path != "old.md" {
		t.Fatal(s, err)
	}
	s.ClearRecent("a")
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	s, err = store.Load()
	if err != nil || len(s.Recent) != 0 {
		t.Fatal("clearing was undone by migration", s, err)
	}
}
