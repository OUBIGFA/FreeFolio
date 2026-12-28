package app

import (
	"fmt"
	"path"
	"slices"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func TestSearchRanksActiveSpaceBeforeStrongerMatches(t *testing.T) {
	a, tt := newTestApp(t)
	active := a.state.ActiveSpace().ID
	writeElsewhere(t, a, "Journal/Ideas.md", "蓝港计划")
	writeElsewhere(t, a, "Notes/Plan.md", "蓝港计划")
	exact := addSpace(t, a, "Work", map[string]string{"蓝港计划.md": "蓝港计划"})
	partial := addSpace(t, a, "Archive", map[string]string{"旧版蓝港计划.md": "旧稿"})

	typeQuery(a, tt, "蓝港计划")
	var spaces []string
	for _, act := range a.results() {
		spaces = append(spaces, act.doc.space)
	}
	if want := []string{active, active, exact, partial}; !slices.Equal(spaces, want) {
		t.Fatalf("space order = %v, want %v, results = %v", spaces, want, kinds(a.results()))
	}
	a.palette.matchField = "body"
	a.palette.recentFirst = true
	if got := a.results(); len(got) != 3 || got[0].doc.space != active || got[1].doc.space != active || got[2].doc.space != exact {
		t.Fatalf("body matches by modification time = %v", kinds(got))
	}
	a.palette.matchField = ""
	a.palette.recentFirst = false
	first := a.results()[0].doc
	tt.Key(0, ui.KeyEnter)
	if a.state.ActiveSpace().ID != active || a.doc == nil || a.doc.rel != first.rel {
		t.Fatalf("Enter did not open the first match in the active space: %v", first)
	}

	a.switchSpace(partial)
	typeQuery(a, tt, "蓝港计划")
	if got := a.results(); len(got) != 4 || got[0].doc.space != partial {
		t.Fatalf("new active space did not move first: %v", kinds(got))
	}
}

func TestSearchGroupsBySpaceAndFolder(t *testing.T) {
	a, tt := newTestApp(t)
	id := addSpace(t, a, "Research", map[string]string{"A/Needle.md": "Needle", "B/Needle.md": "Needle", "A/Other.md": "Needle"})
	typeQuery(a, tt, "Needle")
	seen, last := map[string]bool{}, ""
	for _, act := range a.results() {
		if act.doc.space != id {
			continue
		}
		dir := path.Dir(act.doc.rel)
		if dir != last && seen[dir] {
			t.Fatalf("folder %s is split across results", dir)
		}
		seen[dir], last = true, dir
	}
	if !tt.HasText("Research") || !tt.HasText("A") || !tt.HasText("B") {
		t.Fatal("missing space/folder headings")
	}
}

func TestSearchFavoriteEntersOwningSpace(t *testing.T) {
	a, tt := newTestApp(t)
	id := addSpace(t, a, "Work", map[string]string{"Folder/Unique.md": "Body"})
	a.state.Favorites = append(a.state.Favorites, space.Favorite{Space: id, Path: "Folder/Unique.md"})
	typeQuery(a, tt, "Unique")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.state.ActiveSpace().ID != id || !a.state.Get(id).IsExpanded("Folder") {
		t.Fatal("favorite search did not locate its owning space")
	}
}

func TestSearchRevealsDistantFile(t *testing.T) {
	a, tt := newTestApp(t)
	docs := map[string]string{}
	for i := range 100 {
		docs[fmt.Sprintf("Folder/Note%03d.md", i)] = "Body"
	}
	id := addSpace(t, a, "Work", docs)
	a.switchSpace(id)
	a.sidebarHidden = true
	typeQuery(a, tt, "Note099")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.sidebarHidden || !a.state.Get(id).IsExpanded("Folder") {
		t.Fatal("search did not reveal sidebar and folder")
	}
	found := false
	for _, row := range a.rows {
		if row.rel == "Folder/Note099.md" {
			found = row.r.Y > 0 && row.r.Y+row.r.H < 740
		}
	}
	if !found {
		t.Fatal("search target did not scroll into sidebar viewport")
	}
}
