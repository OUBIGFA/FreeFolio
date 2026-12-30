package app

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func TestFileBrowserOneBotIsTemporary(t *testing.T) {
	for _, open := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "open"}[open], func(t *testing.T) {
			a, tt := newTestApp(t)
			a.qa.setOneBotOpen(open)
			a.savePrefs()
			check := func(want bool) {
				t.Helper()
				settle(tt)
				_, visible := tt.Find("关闭 OneBot")
				if visible != want || a.qa.open != want || a.prefs.OneBotOpen != open {
					t.Fatalf("visible=%v open=%v want=%v, space preference=%v want=%v", visible, a.qa.open, want, a.prefs.OneBotOpen, open)
				}
			}
			if !a.openSystemFile(externalFile(t, "First.md", "# First")) {
				t.Fatal("open first file")
			}
			check(false)
			if err := tt.Click("OneBot"); err != nil {
				t.Fatal(err)
			}
			check(true)
			if !a.openSystemFile(externalFile(t, "Second.md", "# Second")) {
				t.Fatal("open second file")
			}
			a.stepFileTab(-1)
			check(true)
			if open {
				if err := tt.Click("关闭 OneBot"); err != nil {
					t.Fatal(err)
				}
				check(false)
			}
			persisted, err := a.prefStore.Load()
			if err != nil || persisted.OneBotOpen != open {
				t.Fatalf("file browser changed the saved preference: %v, %v", persisted, err)
			}
			if !a.leaveFileMode() {
				t.Fatal("leave file mode")
			}
			check(open)
			if !a.returnToFileMode() {
				t.Fatal("return to file mode")
			}
			check(false)
		})
	}
}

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
