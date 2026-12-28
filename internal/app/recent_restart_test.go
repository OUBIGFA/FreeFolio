package app

import (
	"reflect"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestHomeRecentsSurviveRestartAndBackNavigation(t *testing.T) {
	a, _ := newTestApp(t)
	a.open("Journal/Ideas.md")
	a.open("Welcome.md")
	a.goHistory(-1)
	a.doc = nil
	want := a.recentPlaces(3, a.state.Active)
	if len(want) != 2 {
		t.Fatalf("recent documents = %v", want)
	}
	a.saveState()
	a.prefs.StartAtHome = true
	a.savePrefs()
	restarted, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.waitNavigationSave)
	restarted.doc = nil
	if got := restarted.recentPlaces(3, restarted.state.Active); !reflect.DeepEqual(got, want) {
		t.Fatalf("after restart = %v, want %v", got, want)
	}
}

func TestHomeClearRecentsPersistsWithoutDeletingFiles(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.ShowRecentDocuments = true
	a.open("Journal/Ideas.md")
	a.closeShownDoc()
	other := a.state.Add("Other", t.TempDir())
	a.state.RememberOpen(other.ID, "Private.md")
	settle(tt)
	if err := tt.Click("清空最近打开"); err != nil {
		t.Fatal(err)
	}
	st, err := a.store.Load()
	if err != nil || len(st.Recent) != 1 || st.Recent[0].Space != other.ID {
		t.Fatalf("cleared records = %+v, %v", st, err)
	}
	if _, err := vault.Read(root(a), "Journal/Ideas.md"); err != nil {
		t.Fatal("clearing recent documents changed the source file")
	}
	a.state.ActiveSpace().LastOpen = "Journal/Ideas.md"
	a.saveState()
	restarted, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.waitNavigationSave)
	if len(restarted.state.Recent) != 1 || restarted.state.Recent[0].Space != other.ID {
		t.Fatal("restoring the last document repopulated cleared history")
	}
}

func TestHomeRecentsHiddenByDefaultAndSettingKeepsHistory(t *testing.T) {
	a, tt := newTestApp(t)
	a.closeShownDoc()
	settle(tt)
	if a.prefs.ShowRecentDocuments || tt.HasText("最近打开") || len(a.state.Recent) == 0 {
		t.Fatal("recents must be recorded but hidden by default")
	}
	a.openSettings(tabGeneral)
	settle(tt)
	switcher, ok := tt.AccessByRole(ui.RoleSwitch, "显示最近打开")
	if !ok {
		t.Fatal("recent documents setting is missing")
	}
	tt.ClickAt(switcher.Bounds.X+switcher.Bounds.W/2, switcher.Bounds.Y+switcher.Bounds.H/2)
	tt.Frame()
	p, err := a.prefStore.Load()
	if err != nil || !p.ShowRecentDocuments {
		t.Fatalf("preference was not persisted: %+v %v", p, err)
	}
}
