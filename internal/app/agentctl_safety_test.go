package app

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/comments"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestCommentFollowsTrashRestoreToFreeName(t *testing.T) {
	for _, rel := range []string{"Notes/demo.md", "Notes"} {
		t.Run(rel, func(t *testing.T) {
			a, _ := newTestApp(t)
			sp := a.state.ActiveSpace()
			const note = "Notes/demo.md"
			writeSpaceFile(t, sp.Root, note, "alpha beta\n")
			args := toolArgs(map[string]string{"op": "create", "path": note, "quote": "beta", "body": "review"})
			if _, err := a.knowledge.control([]byte(args), a.resolveTargetSpace, a.readMarkdownForControl); err != nil {
				t.Fatal(err)
			}
			a.trashFile = func(string) error { return os.ErrPermission }
			if _, err := a.oneBotTrashPath(sp, rel); err == nil {
				t.Fatal("recycling should have failed")
			}
			if dc, err := comments.Load(sp.Root, note); err != nil || len(dc.Threads) != 1 {
				t.Fatalf("comment after failed recycling: %+v, %v", dc, err)
			}
			trash := filepath.Join(t.TempDir(), "removed")
			a.trashFile = func(file string) error { return os.Rename(file, trash) }
			id, err := a.oneBotTrashPath(sp, rel)
			if err != nil {
				t.Fatal(err)
			}
			writeSpaceFile(t, sp.Root, note, "replacement\n")
			if dc, err := comments.Load(sp.Root, note); err != nil || len(dc.Threads) != 0 {
				t.Fatalf("replacement inherited comments: %+v, %v", dc, err)
			}
			restored, err := a.oneBotRestorePath(sp, id)
			if err != nil {
				t.Fatal(err)
			}
			actual := path.Join(restored, strings.TrimPrefix(note, rel))
			if dc, err := comments.Load(sp.Root, actual); err != nil || len(dc.Threads) != 1 {
				t.Fatalf("restored %s: %+v, %v", actual, dc, err)
			}
		})
	}
}

func TestClosedDocumentLockAppliesToAgents(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel, original = "locked.md", "# Locked\n\noriginal\n"
	writeSpaceFile(t, sp.Root, rel, original)
	task := a.qa.captureOneBotEditableDocs(sp, []string{rel})
	if task == nil {
		t.Fatal("unlocked document was not editable")
	}
	d := openDocument(sp, rel, original, false)
	d.toggleLock(a.prefs, a.savePrefs)
	if a.qa.captureOneBotEditableDocs(sp, []string{rel}) != nil {
		t.Error("OneBot captured a locked document for editing")
	}
	if _, err := a.qa.oneBotFileDoc(task, rel); err == nil {
		t.Error("OneBot accepted a proposal after the document was locked")
	}
	if err := a.commitMarkdownForControl(sp, rel, "replacement\n"); err == nil {
		t.Error("local agent wrote a locked document")
	}
	if data, err := vault.Read(sp.Root, rel); err != nil || data != original {
		t.Fatalf("locked document changed: %q, %v", data, err)
	}
	d.toggleLock(a.prefs, a.savePrefs)
	if err := a.commitMarkdownForControl(sp, rel, "replacement\n"); err != nil {
		t.Fatalf("write after unlock: %v", err)
	}
}

func TestControlEditPreservesReadOnlyAndExternalChanges(t *testing.T) {
	for _, mode := range []string{"read-only", "external-change"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := newTestApp(t)
			d := a.doc
			before := d.ed.Text()
			if mode == "read-only" {
				d.ed.SetReadOnly(true)
			} else if err := vault.Write(d.space.Root, d.rel, "# External replacement\n"); err != nil {
				t.Fatal(err)
			}
			disk, _ := vault.Read(d.space.Root, d.rel)
			err := a.commitMarkdownForControl(d.space, d.rel, "# Agent replacement\n")
			if err == nil {
				t.Fatal("control edit bypassed a document write guard")
			}
			if d.ed.Text() != before {
				t.Fatal("rejected edit changed the live document")
			}
			after, _ := vault.Read(d.space.Root, d.rel)
			if after != disk {
				t.Fatal("rejected edit changed the file")
			}
		})
	}
}

func TestControlReadsUnsavedSource(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.doc
	d.toggleMode()
	d.preview = "# Pending source\n\nUnsaved control text\n"
	text, dirty, err := a.readMarkdownForControl(d.space, d.rel)
	if err != nil || !dirty || !strings.Contains(text, "Unsaved control text") {
		t.Fatalf("control did not read current source: dirty=%v err=%v text=%q", dirty, err, text)
	}
}
