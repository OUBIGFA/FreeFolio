package app

import (
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

func TestNavigationLatestRequestWinsAcrossSpaces(t *testing.T) {
	a, _ := newTestApp(t)
	here, initial := a.state.ActiveSpace(), a.doc
	other := addSpace(t, a, "Other", map[string]string{"Folder/Note.md": "# Work"})
	updates := make(chan func(), 8)
	a.runAsync = func(fn func()) { updates <- fn }
	favorite := space.Favorite{Space: other, Path: "Folder/Note.md"}
	a.openFavorite(favorite)
	late := awaitTreeUpdate(t, updates)
	if a.state.ActiveSpace() != here || a.doc != initial {
		t.Fatal("left the current editor before the target was ready")
	}
	a.navigationOpen("Journal/Ideas.md")
	a.navigationFocusDocument()
	awaitTreeUpdate(t, updates)()
	late()
	if !a.isShown(here, "Journal/Ideas.md") || !a.doc.ed.RequestFocus || a.state.Get(other).LastOpen != "" {
		t.Fatal("late favorite stole focus or entered history")
	}
	a.openFavorite(favorite)
	awaitTreeUpdate(t, updates)()
	if a.state.ActiveSpace().ID != other || !a.isShown(a.state.Get(other), favorite.Path) || !a.doc.space.IsExpanded("Folder") {
		t.Fatal("favorite did not open in its space")
	}
	a.goHistory(-1)
	awaitTreeUpdate(t, updates)()
	if a.state.ActiveSpace() != here || !a.isShown(here, "Journal/Ideas.md") {
		t.Fatal("history did not go back to the last completed selection")
	}
}

func TestNavigationRechecksDiskAndIsolatesEditor(t *testing.T) {
	a, _ := newTestApp(t)
	updates := make(chan func(), 8)
	a.runAsync = func(fn func()) { updates <- fn }
	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	visit := func(path string) {
		t.Helper()
		a.navigationOpen(path)
		awaitTreeUpdate(t, updates)()
		if !a.isShown(sp, path) {
			t.Fatalf("did not open %s", path)
		}
	}
	visit(rel)
	first := a.doc
	parsed := a.navigation.recentNotes[0].doc
	visit("Welcome.md")
	visit(rel)
	if !first.closed.Load() || first == a.doc || a.navigation.recentNotes[0].doc != parsed || a.doc.ed.Doc.Blocks[0] == parsed.Blocks[0] {
		t.Fatal("expected a fresh editor with isolated blocks from the previous parse")
	}
	visit("Welcome.md")
	writeElsewhere(t, a, rel, "# New version")
	visit(rel)
	if a.doc.diskText != "# New version" || a.navigation.recentNotes[0].doc == parsed {
		t.Fatal("used old parse after external edit")
	}
	visit("Welcome.md")
	a.navigationOpen(rel)
	stale := awaitTreeUpdate(t, updates)
	writeElsewhere(t, a, rel, "# Changed during load")
	a.filesChanged(sp.ID, []mygo.FileEvent{written(rel)})
	stale()
	awaitTreeUpdate(t, updates)()
	if a.doc.diskText != "# Changed during load" || a.doc.dirty() {
		t.Fatal("lost the file event posted during loading")
	}
}

func TestNavigationPreservesEditsAndSavePrompt(t *testing.T) {
	a, _ := newTestApp(t)
	updates := make(chan func(), 8)
	a.runAsync = func(fn func()) { updates <- fn }
	a.prefs.NoAutosave = true
	before := a.doc
	a.navigationOpen("Journal/Ideas.md")
	apply := awaitTreeUpdate(t, updates)
	before.ed.ReplaceText(nil, "edit")
	apply()
	if !a.unsaved.open || a.doc != before || !before.dirty() {
		t.Fatal("navigation bypassed unsaved changes")
	}
	if raw, err := vault.Read(before.space.Root, before.rel); err != nil || raw != before.diskText {
		t.Fatalf("unexpected disk write: %v", err)
	}
}

func TestNavigationLoadsDocumentFormatsInBackground(t *testing.T) {
	a, _ := newTestApp(t)
	a.newWhiteboard("Journal")
	board := a.doc.rel
	a.open("Welcome.md")
	writeElsewhere(t, a, "Reader.pdf", string(samplePDF(t)))
	writeElsewhere(t, a, "Book.mdz", string(buildTestProjectMDZ(t)))
	writeElsewhere(t, a, "Note.arcmd", "# Native")
	writeElsewhere(t, a, "Large.md", strings.Repeat("x", maxCachedMarkdownBytes+1))
	updates := make(chan func(), 8)
	a.runAsync = func(fn func()) { updates <- fn }
	for _, rel := range []string{board, "Reader.pdf", "Book.mdz", "Note.arcmd", "Large.md"} {
		prev := a.doc
		a.openFavorite(space.Favorite{Space: a.state.Active, Path: rel})
		ready := awaitTreeUpdate(t, updates)
		if a.doc != prev {
			t.Fatalf("switched to %s before the result was posted", rel)
		}
		ready()
		d := a.doc
		if d == nil || d.space != a.state.ActiveSpace() || d.rel != rel || d.loadErr != nil || d.boardLoading || d.dirty() {
			t.Fatalf("did not finish opening %s", rel)
		}
		switch rel {
		case board:
			if d.board == nil {
				t.Fatal("board was not decoded")
			}
		case "Reader.pdf":
			if !d.isPDF() || d.pdf.PageCount() != 1 {
				t.Fatal("missing PDF page")
			}
		case "Book.mdz":
			if !d.isMDZ() || len(d.mdz.pages) != 3 {
				t.Fatal("missing package pages")
			}
		}
	}
	if a.navigation.recentNotes[0].doc != nil {
		t.Fatal("retained an oversized note")
	}
}

func TestNavigationLateResultAfterHomeOrDirectOpen(t *testing.T) {
	a, _ := newTestApp(t)
	updates := make(chan func(), 8)
	a.runAsync = func(fn func()) { updates <- fn }
	a.navigationOpen("Journal/Ideas.md")
	late := awaitTreeUpdate(t, updates)
	a.showSpaceHome()
	late()
	if a.doc != nil {
		t.Fatal("late result reopened the editor after returning home")
	}
	a.navigationOpen("Journal/Ideas.md")
	late = awaitTreeUpdate(t, updates)
	a.open("Welcome.md")
	late()
	if !a.isShown(a.state.ActiveSpace(), "Welcome.md") {
		t.Fatal("late result replaced a direct open")
	}
}

// Separate work blocking the event loop from time until the editor is ready.
func BenchmarkNavigateLargeNote(b *testing.B) {
	for _, entry := range []string{"favorite", "list"} {
		b.Run(entry, func(b *testing.B) {
			a, _ := newTestApp(b)
			sp := a.state.ActiveSpace()
			const rel = "Journal/Large.md"
			text := strings.Repeat("A paragraph with **emphasis**, [a link](./Ideas.md) and 中文文字.\n\n", 4000)
			if err := writeNative(sp.Root, rel, text); err != nil {
				b.Fatal(err)
			}
			f := space.Favorite{Space: sp.ID, Path: rel}
			a.state.Favorites = []space.Favorite{f}
			updates := make(chan func(), 16)
			a.runAsync = func(fn func()) { updates <- fn }
			var blocked time.Duration
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				a.open("Welcome.md")
				a.waitNavigationSave()
				b.StartTimer()
				start := time.Now()
				if entry == "favorite" {
					a.openFavorite(f)
				} else {
					a.navigationOpen(rel)
				}
				blocked += time.Since(start)
				for a.doc == nil || a.doc.rel != rel {
					select {
					case apply := <-updates:
						start = time.Now()
						apply()
						blocked += time.Since(start)
					case <-time.After(10 * time.Second):
						b.Fatal("navigation did not finish")
					}
				}
				if a.doc.loadErr != nil || a.doc.diskText != text {
					b.Fatal("incorrect document")
				}
			}
			b.ReportMetric(float64(blocked.Microseconds())/float64(b.N), "us/UI")
		})
	}
}
