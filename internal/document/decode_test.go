package document

import (
	"fmt"
	"testing"
)

func TestDecodeRejectsMalformedTableCells(t *testing.T) {
	for version := 1; version <= CurrentVersion; version++ {
		for _, cells := range []string{
			`null`,
			`{"id":"a","kind":"cell"},null`,
			`{"id":"a","kind":"cell","colspan":2},null`,
			`{"id":"a","kind":"paragraph"}`,
			`{"id":"a","kind":"cell","colspan":9223372036854775807}`,
		} {
			t.Run(fmt.Sprintf("v%d/%s", version, cells), func(t *testing.T) {
				text := fmt.Sprintf(`{"format":"arcmd","version":%d,"blocks":[{"id":"table","kind":"table","children":[{"id":"row","kind":"row","children":[%s]}]}]}`, version, cells)
				if _, err := Decode(text); err == nil {
					t.Fatal("accepted a malformed table")
				}
			})
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(`{"format":"arcmd","version":6,"blocks":[{"id":"p","kind":"paragraph"}]}`)
	f.Add(`{"format":"arcmd","version":6,"blocks":[{"id":"t","kind":"table","children":[{"id":"r","kind":"row","children":[null]}]}]}`)
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 1<<20 {
			t.Skip("input exceeds the fuzz corpus size limit")
		}
		doc, err := Decode(text)
		if err != nil {
			return
		}
		encoded, err := doc.Encode()
		if err != nil {
			t.Fatal("decoded document cannot be encoded", err)
		}
		again, err := Decode(encoded)
		if err != nil {
			t.Fatal("encoded document cannot be decoded", err)
		}
		if roundTrip, err := again.Encode(); err != nil || roundTrip != encoded {
			t.Fatal("native round trip changed the document", err)
		}
	})
}

func TestStructuredToggleFormatMigration(t *testing.T) {
	// Legacy flat toggle (v21) migrates indented body blocks (including nested toggles) into Children.
	const legacy = `{"format":"arcmd","version":21,"blocks":[` +
		`{"id":"t1","kind":"toggle","folded":true,"runs":[{"text":"Outer"}]},` +
		`{"id":"t2","kind":"toggle","indent":1,"runs":[{"text":"Inner"}]},` +
		`{"id":"p1","kind":"paragraph","indent":2,"runs":[{"text":"Deep"}]},` +
		`{"id":"p2","kind":"paragraph","indent":1,"runs":[{"text":"Sibling"}]},` +
		`{"id":"p3","kind":"paragraph","runs":[{"text":"After"}]}` +
		`]}`
	doc, err := Decode(legacy)
	if err != nil {
		t.Fatalf("legacy toggle migration failed: %v", err)
	}
	if doc.Version != CurrentVersion || len(doc.Blocks) != 2 {
		t.Fatalf("migrated top-level blocks = %d, version = %d", len(doc.Blocks), doc.Version)
	}
	outer := doc.Blocks[0]
	if outer.Kind != "toggle" || len(outer.Children) != 2 || outer.Children[0].ID != "t2" || outer.Children[0].Indent != 0 ||
		len(outer.Children[0].Children) != 1 || outer.Children[0].Children[0].ID != "p1" || outer.Children[0].Children[0].Indent != 0 ||
		outer.Children[1].ID != "p2" || outer.Children[1].Indent != 0 || doc.Blocks[1].ID != "p3" {
		t.Fatalf("unexpected migrated toggle tree: %+v", outer)
	}
	if got := doc.PlainText(); got != "Outer\nInner\nDeep\nSibling\nAfter" {
		t.Fatalf("PlainText = %q", got)
	}

	// Pre-v22 documents must reject structured toggle children.
	const premature = `{"format":"arcmd","version":21,"blocks":[{"id":"t1","kind":"toggle","runs":[{"text":"T"}],"children":[{"id":"p1","kind":"paragraph","runs":[{"text":"X"}]}]}]}`
	if _, err := Decode(premature); err == nil {
		t.Fatal("accepted structured toggle in a v21 document")
	}

	// EncodeFile writes v22 for a document with an empty toggle followed by an indented sibling
	// so reopening never absorbs the independent sibling into the toggle.
	d2 := New()
	tg := NewBlock("toggle", "Empty")
	ind := NewBlock("paragraph", "Independent")
	ind.Indent = 1
	d2.Blocks = []*Block{tg, ind}
	saved, err := d2.EncodeFile()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Decode(saved)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Blocks) != 2 || len(reopened.Blocks[0].Children) != 0 || reopened.Blocks[1].Indent != 1 {
		t.Fatalf("empty toggle absorbed independent indented sibling on round-trip: %+v", reopened.Blocks)
	}
}

func TestStructuredCalloutFormatMigration(t *testing.T) {
	const legacy = `{"format":"arcmd","version":19,"blocks":[{"id":"a","kind":"callout","runs":[{"text":"old"}]}]}`
	doc, err := Decode(legacy)
	if err != nil || doc.Version != CurrentVersion || doc.PlainText() != "old" {
		t.Fatalf("legacy callout failed to migrate: %v", err)
	}
	const children = `"children":[{"id":"p","kind":"paragraph"}]`
	for _, raw := range []string{
		`{"format":"arcmd","version":19,"blocks":[{"id":"a","kind":"callout",` + children + `}]}`,
		`{"format":"arcmd","version":20,"blocks":[{"id":"a","kind":"callout","runs":[{"text":"lost"}],` + children + `}]}`,
	} {
		if _, err := Decode(raw); err == nil {
			t.Fatalf("accepted invalid callout %s", raw)
		}
	}
}
