package dbview_test

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
)

func TestUngroupKeepsRecordAndKeyboardFocus(t *testing.T) {
	store := buildTestStore(t)
	db := store.SchemaSnapshot()
	view, _ := db.ViewByID(db.ActiveView)
	view.Group = &database.GroupConfig{PropertyID: "prop_status", Sort: "desc"}
	if err := store.UpdateView(*view); err != nil {
		t.Fatal(err)
	}
	state, tt, _, _, _ := makeTester(t, store)
	if err := tt.Click("Alice"); err != nil {
		t.Fatal(err)
	}
	if state.EditText != "Alice" {
		t.Fatal("owner cell did not open", state.EditText)
	}
	tt.Key(0, ui.KeyEscape)
	col := state.FocusCol
	state.GroupOpen = true
	tt.Frame()
	if err := tt.Click("取消分组"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if state.GroupOpen || state.ActiveView().Group != nil || state.FocusCol != col {
		t.Fatal("group menu or column focus not restored")
	}
	tt.Key(0, ui.KeyEnter)
	if !state.Editing || state.EditText != "Alice" {
		t.Fatalf("did not return to Alice: row %d, col %d, text %q", state.FocusRow, state.FocusCol, state.EditText)
	}
}

func TestGridArrowCompositionAndHandoff(t *testing.T) {
	store := buildTestStore(t)
	state, tt, _, _, _ := makeTester(t, store)
	if err := tt.Click("Alice"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	row, col := state.FocusRow, state.FocusCol
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if state.FocusRow != row+1 || state.FocusCol != col || state.Editing {
		t.Fatalf("arrow after Escape: (%d,%d) -> (%d,%d), editing=%v", row, col, state.FocusRow, state.FocusCol, state.Editing)
	}
	client := tt.TextInputState().Client
	if active, noIM := tt.TextInputActive(); client == nil || !active || noIM {
		t.Fatal("no input method on the selected cell")
	}
	for _, s := range []string{"n", "nihao"} {
		tt.Compose(s, len(s))
		if tt.TextInputState().Client != client || !tt.HasText(s) || state.Editing {
			t.Fatalf("lost composition %q, active=%v, texts=%v", s, tt.TextInputState().Client == client, tt.Texts())
		}
		tt.Key(0, ui.KeyDown)
	}
	tt.Type("你好")
	tt.Frame()
	if !state.Editing || state.FocusRow != row+1 || state.EditText != "你好" {
		t.Fatalf("unexpected handoff: %q at row %d", state.EditText, state.FocusRow)
	}
	tt.Compose("shi", 3)
	tt.Type("世界")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if state.Editing || !tt.HasText("你好世界") {
		t.Fatalf("lost committed segments: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyUp)
	if state.FocusRow != row {
		t.Fatal("grid did not regain focus after commit")
	}
}

func TestGridBrowsingMonthDoesNotEditDate(t *testing.T) {
	store := buildTestStore(t)
	state, tt, changed, _, _ := makeTester(t, store)
	header, ok := tt.AccessNamed("日期")
	row, found := tt.AccessNamed("行选项: 计划开发")
	if !ok || !found {
		t.Fatalf("missing header or row: %v %v", ok, found)
	}
	tt.ClickAt(header.Bounds.X+header.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
	tt.Frame()
	rev := store.Revision()
	for _, label := range []string{"下个月", "上个月", "月份", "12月"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v, texts=%v", label, err, tt.Texts())
		}
		tt.Frame()
		if store.Revision() != rev || len(*changed) != 0 || state.EditDateStart != "2026-11-23" {
			t.Fatalf("browsing %s wrote %q", label, state.EditDateStart)
		}
	}
	if err := tt.Click("December 17, 2026"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(*changed) != 1 || store.RecordByPath("产品路线图/plan.md").Props["prop_date"].Date.Start != "2026-12-17" {
		t.Fatal("expected one write on day selection")
	}
}
