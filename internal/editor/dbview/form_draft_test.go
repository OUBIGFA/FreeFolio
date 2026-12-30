package dbview

import (
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"testing"
)

func TestFormSwitchKeepsPendingInput(t *testing.T) {
	db := database.NewDefault("Forms", database.SourceConfig{Type: database.SourceInline})
	st := &State{}
	a, b := database.ViewConfig{ID: "first"}, database.ViewConfig{ID: "second"}
	ensureFormDraftState(st, a, db)
	setFormDraftVal(st.FormTextDrafts, "title", "first draft")
	st.FormErrors["title"] = "required"
	ensureFormDraftState(st, b, db)
	if formDraftVal(st.FormTextDrafts, "title") != "" || len(st.FormErrors) > 0 {
		t.Fatal("leaked form draft")
	}
	setFormDraftVal(st.FormTextDrafts, "title", "second draft")
	ensureFormDraftState(st, a, db)
	if formDraftVal(st.FormTextDrafts, "title") != "first draft" || st.FormErrors["title"] == "" {
		t.Fatal("lost first draft")
	}
	ensureFormDraftState(st, b, db)
	if formDraftVal(st.FormTextDrafts, "title") != "second draft" {
		t.Fatal("lost second draft")
	}
}
