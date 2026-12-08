package space

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoteListFolderMigrationAndExplicitAll(t *testing.T) {
	file := filepath.Join(t.TempDir(), "spaces.json")
	const legacy = `{"version":17,"active":"nested","spaces":[
		{"id":"nested","lastOpen":"Work/Notes/Plan.md","expanded":["Work"],"pins":["Work/Notes/Plan.md"]},
		{"id":"root","lastOpen":"Home.md"},{"id":"empty"}]}`
	if err := os.WriteFile(file, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(file)
	st, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"nested": "Work/Notes", "root": ".", "empty": ""} {
		if got := st.Get(id).NoteListFolder; got != want {
			t.Errorf("%s migrated folder = %q, want %q", id, got, want)
		}
	}
	sp := st.Get("nested")
	if !sp.IsExpanded("Work") || !sp.IsPinned("Work/Notes/Plan.md") || sp.LastOpen != "Work/Notes/Plan.md" {
		t.Fatal("folder migration changed existing navigation state")
	}
	sp.NoteListFolder = ""
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	st, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != CurrentVersion || st.Get("nested").NoteListFolder != "" {
		t.Fatal("migration overwrote the saved all-folders choice")
	}
}

func TestNoteListFolderFollowsRenameAndDeletion(t *testing.T) {
	s := &Space{NoteListFolder: "Work/Notes"}
	s.Renamed("Work", "Projects")
	if s.NoteListFolder != "Projects/Notes" {
		t.Fatalf("renamed folder = %q", s.NoteListFolder)
	}
	s.Forget("Projects/Notes/Old.md")
	if s.NoteListFolder != "Projects/Notes" {
		t.Fatal("removing a note cleared its folder selection")
	}
	s.Forget("Projects")
	if s.NoteListFolder != "" {
		t.Fatal("removed folder left an unusable list scope")
	}
}
