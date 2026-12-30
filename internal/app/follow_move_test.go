package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/comments"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"strings"
	"testing"
	"time"
)

func TestMoveFolderReferencesAndMetadata(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	raw := "[[A/Note#Title|alias]] and [[B/Note]] and `[[A/Note]]`\n\n[other](A/Note.md#title)\n\n![[A/Note#Title]]\n"
	for p, body := range map[string]string{"A/Note.md": "# Title\n", "B/Note.md": "other\n", "Index.md": raw} {
		if err := vault.Write(sp.Root, p, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := history.Record(sp.Root, "A/Note.md", "keep", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := comments.Update(sp.Root, "A/Note.md", 0, func(dc *comments.DocumentComments) error { comments.RecordIdempotency(dc, "ref", "note"); return nil }); err != nil {
		t.Fatal(err)
	}
	a.state.AddBookmark(space.Bookmark{Space: sp.ID, Path: "A/Note.md", Block: "body"})
	a.refreshTree()
	if got := a.links.wikiSuggestFor(a.doc, "Note"); len(got) < 2 {
		t.Fatal(got)
	}
	a.renameIn(sp, "A")
	a.newName = "Archived"
	a.commitRename()
	got, err := vault.Read(sp.Root, "Index.md")
	for _, part := range []string{"[[Archived/Note#Title|alias]]", "[[B/Note]]", "[other](Archived/Note.md#title)", "![[Archived/Note#Title]]", "`[[A/Note]]`"} {
		if err != nil || !strings.Contains(got, part) {
			t.Errorf("missing %q in %q: %v", part, got, err)
		}
	}
	if versions, err := history.List(sp.Root, "Archived/Note.md"); err != nil || len(versions) == 0 {
		t.Fatal("history", versions, err)
	}
	if a.state.BookmarkIndex(sp.ID, "Archived/Note.md", "body") < 0 {
		t.Fatal("bookmark")
	}
	if dc, err := comments.Load(sp.Root, "Archived/Note.md"); err != nil || dc.CommentsRevision == 0 {
		t.Fatal("comments", dc, err)
	}
	if versions, err := history.List(sp.Root, "Index.md"); err != nil || len(versions) == 0 {
		t.Fatal(err)
	} else {
		old, err := history.Read(sp.Root, "Index.md", versions[len(versions)-1])
		if err != nil || old != raw {
			t.Fatal(old, err)
		}
	}
}
func TestMoveCrossSpaceKeepsPathTarget(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	for rel, body := range map[string]string{"X/N.md": "note", "Index.md": "[[X/N|old]]", "N.md": "namesake"} {
		if err := vault.Write(sp.Root, rel, body); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	if got := a.moveAcross(sp.ID, "X/N.md", dst.ID, ""); got != "N.md" {
		t.Fatal(got)
	}
	text, err := vault.Read(sp.Root, "Index.md")
	if err != nil || !strings.Contains(text, "[[//"+dst.ID+"/N|old]]") {
		t.Fatal(text, err)
	}
}
func TestMoveEmbeddedDatabase(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	db := database.NewDefault("List", database.SourceConfig{Type: database.SourceInline})
	text, err := database.EncodeDatabaseMarkdown(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = vault.Write(sp.Root, "List.db.md", text); err != nil {
		t.Fatal(err)
	}
	if err = vault.Write(sp.Root, "Page.md", editor.FormatDatabaseEmbed(editor.DatabaseEmbedSpec{Target: "List.db.md", ViewID: "grid"}, "Snapshot")+"\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.renameIn(sp, "List.db.md")
	a.newName = "People"
	a.commitRename()
	got, err := vault.Read(sp.Root, "Page.md")
	spec, snap, ok := editor.ParseDatabaseEmbed(got)
	if !ok || err != nil || spec.Target != "People.db.md" || spec.ViewID != "grid" || snap != "Snapshot" {
		t.Fatal(got, err)
	}
}
