package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"testing"
)

func TestSearchFiltersPreserveAllMatchesAndLiveContent(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	for name, body := range map[string]string{"Needle.md": "other", "Folder/Body.md": "Needle", "Skip/Hidden.md": "Needle"} {
		if err := vault.Write(sp.Root, name, body); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.refreshSearch()
	a.palette.query = "Needle"
	a.palette.matchField = "title"
	if got := a.results(); len(got) != 1 || got[0].doc.rel != "Needle.md" {
		t.Fatalf("title matches %+v", got)
	}
	a.palette.matchField = "body"
	a.palette.scopeDir = "Folder"
	a.palette.scopeSpace = sp.ID
	if got := a.results(); len(got) != 1 || got[0].doc.rel != "Folder/Body.md" {
		t.Fatalf("folder matches %+v", got)
	}
	a.palette.scopeDir = ""
	a.prefs.SearchExcluded = map[string][]string{sp.ID: {"Skip"}}
	if got := a.results(); len(got) != 1 || got[0].doc.rel != "Folder/Body.md" {
		t.Fatalf("exclusion matches %+v", got)
	}
	a.palette.includeExcluded = true
	if got := a.results(); len(got) != 2 {
		t.Fatalf("include excluded: %d", len(got))
	}
}
