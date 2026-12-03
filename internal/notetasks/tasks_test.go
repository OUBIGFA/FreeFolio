package notetasks

import (
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"testing"
	"time"
)

func TestTaskMetadataAndRepeatStayInSourceDocument(t *testing.T) {
	doc := document.New()
	b := document.NewBlock("task", "Submit report")
	doc.Blocks = []*document.Block{b}
	engine := document.NewEngine(doc)
	meta := Metadata{Due: "2026-12-03", Repeat: "weekly", Reminder: "2026-12-03T09:00", Today: true}
	item := Collect(engine.Doc)[0]
	if err := Update(engine, item, meta, false, time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}
	item = Collect(engine.Doc)[0]
	if item.Metadata != meta {
		t.Fatal(item)
	}
	if err := Update(engine, item, meta, true, time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}
	items := Collect(engine.Doc)
	if len(items) != 2 || !items[0].Checked || items[1].Checked || items[1].Metadata.Due != "2026-12-10" {
		t.Fatal(items)
	}
	engine.Undo()
	if len(Collect(engine.Doc)) != 1 {
		t.Fatal("repeat not undoable")
	}
}

func TestTaskEditRejectsStaleAndInvalidDates(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{document.NewBlock("task", "Task")}
	e := document.NewEngine(doc)
	item := Collect(e.Doc)[0]
	if err := Update(e, item, Metadata{Due: "2026-02-30"}, false, time.Now()); err == nil {
		t.Fatal("bad date accepted")
	}
	e.MapText(func(string) string { return "Changed" })
	if err := Update(e, item, Metadata{}, true, time.Now()); err == nil {
		t.Fatal("stale task edited")
	}
}
