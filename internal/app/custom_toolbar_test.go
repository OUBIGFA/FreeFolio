package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"testing"
)

func TestCustomToolbarOrderAndPersistence(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Welcome.md")
	a.writing.setItems([]string{"table", "bold", "table", "unknown"})
	a.writing.move(1, -1)
	got, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || len(got.ToolbarItems) != 2 || got.ToolbarItems[0] != "bold" {
		t.Fatalf("stored toolbar %+v, %v", got, err)
	}
	tt.Frame()
	before := len(a.doc.ed.Doc.Blocks)
	if err := tt.Click("插入表格"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.doc.ed.Doc.Blocks) != before+1 {
		t.Fatal("toolbar table did not reach active editor")
	}
}
