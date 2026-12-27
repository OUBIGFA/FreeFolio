package app

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func TestOneBotOpenStateIsSharedAcrossSpaces(t *testing.T) {
	a, _ := newTestApp(t)
	first := a.state.ActiveSpace()
	second := &space.Space{ID: "space-b", Name: "Work", Root: t.TempDir()}
	a.state.Spaces = append(a.state.Spaces, second)

	a.qa.toggleQA()
	if !a.qa.open || !a.prefs.OneBotOpen {
		t.Fatalf("opening OneBot did not update the shared state: open=%v pref=%v", a.qa.open, a.prefs.OneBotOpen)
	}
	persisted, err := a.prefStore.Load()
	if err != nil || !persisted.OneBotOpen {
		t.Fatalf("opening OneBot was not persisted: %+v, %v", persisted, err)
	}

	if !a.switchSpaceOnly(second.ID) {
		t.Fatal("switching to the second space failed")
	}
	if !a.qa.open || a.qa.qaActiveSpace() != second {
		t.Fatalf("OneBot did not stay open for the active space: open=%v active=%v", a.qa.open, a.qa.qaActiveSpace())
	}
	if a.qa.qaSession(first.ID) == a.qa.qaSession(second.ID) {
		t.Fatal("spaces share one OneBot conversation session")
	}

	a.qa.toggleQA()
	if a.qa.open || a.prefs.OneBotOpen {
		t.Fatalf("closing OneBot did not update the shared state: open=%v pref=%v", a.qa.open, a.prefs.OneBotOpen)
	}
	persisted, err = a.prefStore.Load()
	if err != nil || persisted.OneBotOpen {
		t.Fatalf("closing OneBot was not persisted: %+v, %v", persisted, err)
	}
}
