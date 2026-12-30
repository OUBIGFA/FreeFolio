package mermaid

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const userThreeTableER = `erDiagram
    shop_tree_daily ||--o{ report_shop_daily : "同一account+stat_date的shop_id归属/名称/地区"
    shop_tree_daily ||--o{ report_user_daily : "同一account+stat_date的shop_id归属/名称"
    report_user_daily {
        UInt64 account_id PK
        Date stat_date PK
        String user_id PK
        String user_name
        String shop_id FK
        UInt8 active
        String status
        UInt64 ctime
    }
    report_shop_daily {
        UInt64 account_id PK
        String report_code PK
        String shop_id PK,FK
        Date stat_date PK
        Float64 value
        UInt64 ctime
    }
    shop_tree_daily {
        UInt64 account_id PK,FK
        String shop_id PK,FK
        Date stat_date PK
        String parent_id
        String shop_name
        String abs_path
        String region
        UInt16 shop_level
        UInt64 ctime
    }`

func layoutER(t testing.TB, src string) Diagram {
	t.Helper()
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v\n%s", err, src)
	}
	return d
}

// assertERReadable checks that nothing in the diagram covers anything else,
// and that every edge runs straight for as long as its markers are.
func assertERReadable(t *testing.T, d Diagram) {
	t.Helper()
	assertDiagramBounds(t, d)
	assertNoOverlap(t, d.Shapes)
	assertNoEdgeLabelOverlapsNode(t, d)
	for _, p := range d.Paths {
		for i := 1; i < len(p.Points); i++ {
			for _, s := range d.Shapes {
				if segmentCutsRectInterior(p.Points[i-1], p.Points[i], s, 1) {
					t.Fatalf("path %v cuts table %+v", p.Points, s)
				}
			}
		}
		n := len(p.Points)
		_, _, first := segDirLen(p.Points[0], p.Points[1])
		_, _, last := segDirLen(p.Points[n-2], p.Points[n-1])
		if min(first, last) < erMarkerLen+3 {
			t.Fatalf("path %v bends inside its marker", p.Points)
		}
	}
}

func erLabel(d Diagram, text string) *LabelOp {
	for i := range d.Labels {
		if d.Labels[i].Text == text {
			return &d.Labels[i]
		}
	}
	return nil
}

func TestParseAndLayoutERThreeTables(t *testing.T) {
	d := layoutER(t, userThreeTableER)
	if d.Kind != "er" {
		t.Fatalf("Kind = %q, want er", d.Kind)
	}
	if len(d.Shapes) != 3 || len(d.Paths) != 2 {
		t.Fatalf("tables = %d, relationships = %d, want 3 and 2", len(d.Shapes), len(d.Paths))
	}
	assertERReadable(t, d)
	for i, s := range d.Shapes {
		if s.Kind != ShapeEntity || s.DividerY <= 0 {
			t.Fatalf("shape[%d] = %+v, want an entity with a header", i, s)
		}
	}
	if d.Shapes[0].Y != d.Shapes[1].Y && d.Shapes[1].Y != d.Shapes[2].Y && d.Shapes[0].Y != d.Shapes[2].Y {
		t.Fatalf("the two daily tables do not share their upper edge: %+v", d.Shapes)
	}

	// Verify Crow's Foot cardinality markers on both edges: ||--o{
	for i, p := range d.Paths {
		if p.Style != EdgeSolid {
			t.Fatalf("path[%d].Style = %v, want EdgeSolid", i, p.Style)
		}
		if p.StartMarker != MarkerEROne || p.EndMarker != MarkerERZeroMany {
			t.Fatalf("path[%d] markers = (%v, %v), want (MarkerEROne, MarkerERZeroMany)", i, p.StartMarker, p.EndMarker)
		}
	}

	// Both keys of a column get a badge of their own, in a box from Ops.
	badges := map[string]int{}
	for _, lb := range d.Labels {
		if !lb.Badge {
			continue
		}
		badges[lb.Text]++
		if !slices.ContainsFunc(d.Ops, func(op DrawOp) bool {
			return op.Shape == lb.Shape && op.Radius == 4 && op.X < lb.X && op.X+op.W > lb.X+lb.W
		}) {
			t.Fatalf("badge %+v has no box", lb)
		}
	}
	if badges["PK"] != 10 || badges["FK"] != 4 {
		t.Fatalf("badges = %v, want 10 PK and 4 FK", badges)
	}
	// Primary keys stand out from the other columns.
	if pk, plain := erLabel(d, "user_id"), erLabel(d, "user_name"); !pk.Bold || plain.Bold {
		t.Fatalf("user_id bold = %v, user_name bold = %v", pk.Bold, plain.Bold)
	}

	svg := ExportSVG(d, testStyle(), "实体关系图")
	for _, want := range []string{
		`aria-label="实体关系图"`,
		`>shop_tree_daily</text>`,
		`>report_shop_daily</text>`,
		`>report_user_daily</text>`,
		`>account_id</text>`,
		`>PK</text>`,
		`>FK</text>`,
	} {
		if !strings.Contains(svg, want) {
			t.Fatalf("ExportSVG missing %q:\n%s", want, svg)
		}
	}
}

func TestERDiagramCardinalitiesLineStylesAliasesAndFeatures(t *testing.T) {
	src := `---
title: E-Commerce Schema
---
erDiagram
    direction LR
    CUSTOMER["客户表"]:::highlight ||--o{ ORDER : places
    ORDER ||..|{ LINE-ITEM : "contains"
    PRODUCT }o--|| CATEGORY : belongs_to
    EMPLOYEE |o..o| EMPLOYEE : manages
    CUSTOMER one or zero optionally to one or more ADDRESS : "ships to"
    ORDER {
        varchar(64) order_id PK "订单主键"
        decimal(10, 2) total_amount "金额"
        bigint customer_id FK
    }
    "LINE-ITEM" {
        Map~String,Int~ meta
        int qty UK
    }
    AUDIT_LOG {}`

	d := layoutER(t, src)
	assertERReadable(t, d)
	if len(d.Shapes) != 8 {
		t.Fatalf("entities = %d, want 8", len(d.Shapes))
	}
	if len(d.Paths) != 5 {
		t.Fatalf("paths = %d, want 5", len(d.Paths))
	}

	// Verify marker combinations & dashed lines.
	wantPaths := []struct {
		style  EdgeKind
		startM MarkerKind
		endM   MarkerKind
	}{
		{EdgeSolid, MarkerEROne, MarkerERZeroMany},
		{EdgeDashed, MarkerEROne, MarkerEROneMany},
		{EdgeSolid, MarkerERZeroMany, MarkerEROne},
		{EdgeDashed, MarkerERZeroOne, MarkerERZeroOne},
		{EdgeDashed, MarkerERZeroOne, MarkerEROneMany},
	}
	for i, w := range wantPaths {
		got := d.Paths[i]
		if got.Style != w.style || got.StartMarker != w.startM || got.EndMarker != w.endM {
			t.Fatalf("path[%d] = (style=%v, start=%v, end=%v), want (%v, %v, %v)",
				i, got.Style, got.StartMarker, got.EndMarker, w.style, w.startM, w.endM)
		}
	}

	// Verify title, entity alias, parameterized types, and comments appear in labels.
	labels := map[string]bool{}
	for _, lb := range d.Labels {
		labels[lb.Text] = true
	}
	for _, want := range []string{
		"E-Commerce Schema",
		"客户表",
		"varchar(64)",
		"decimal(10, 2)",
		"订单主键",
		"Map~String,Int~",
		"AUDIT_LOG",
	} {
		if !labels[want] {
			t.Fatalf("missing expected label %q", want)
		}
	}

	// The title is centered above everything else.
	title := erLabel(d, "E-Commerce Schema")
	if abs32(title.X+title.W/2-d.W/2) > 1 {
		t.Fatalf("title %+v is not centered in %v", title, d.W)
	}
	for _, s := range d.Shapes {
		if s.Y < title.Y+title.H {
			t.Fatalf("table %+v is not below the title %+v", s, title)
		}
	}
}

func TestERDiagramCyclesParallelEdgesAndDirections(t *testing.T) {
	base := `erDiagram
    A ||--o{ B : first
    A ||..|{ B : second
    B ||--|{ C : next
    C }o--|| A : cycle
    A {
        int id PK
    }
    B {
        int id PK
    }
    C {
        int id PK
    }`

	for _, dir := range []string{"TB", "BT", "LR", "RL"} {
		src := strings.Replace(base, "erDiagram\n", "erDiagram\n    direction "+dir+"\n", 1)
		d := layoutER(t, src)
		if len(d.Shapes) != 3 || len(d.Paths) != 4 {
			t.Fatalf("dir=%s shapes=%d paths=%d, want 3 and 4", dir, len(d.Shapes), len(d.Paths))
		}
		assertERReadable(t, d)
	}
}

// Tables around one main table do not fit beside each other, so they take
// several rows, above and below it.
func TestERDiagramFoldsWideRows(t *testing.T) {
	var b strings.Builder
	b.WriteString("erDiagram\n")
	for i := range 8 {
		fmt.Fprintf(&b, "  USER ||--o{ T%d : has\n  T%d {\n    bigint id PK\n    bigint user_id FK\n  }\n", i, i)
	}
	b.WriteString("  USER {\n    bigint id PK\n  }\n  SETTINGS {\n    string key PK\n  }\n")
	d := layoutER(t, b.String())
	assertERReadable(t, d)
	if d.W > flowTargetW {
		t.Fatalf("width = %v, want at most %v", d.W, flowTargetW)
	}
	user, alone := d.Shapes[0], d.Shapes[len(d.Shapes)-1]
	above := 0
	for _, s := range d.Shapes[1 : len(d.Shapes)-1] {
		if s.Y < user.Y {
			above++
		}
		if s.Y+s.H > alone.Y {
			t.Fatalf("the table without a relationship %+v is not below %+v", alone, s)
		}
	}
	if above == 0 {
		t.Fatal("no tables above the main one")
	}

	// The family shares a tone, and the other table starts the next.
	tone := func(name string) uint8 { return erLabel(d, name).Ink.Tone }
	if tone("USER") != tone("T7") || tone("USER") == tone("SETTINGS") {
		t.Fatalf("tones: USER %d, T7 %d, SETTINGS %d", tone("USER"), tone("T7"), tone("SETTINGS"))
	}
}

func TestERDiagramRandomLayoutsStayReadable(t *testing.T) {
	for _, dir := range []string{"TB", "BT", "LR", "RL"} {
		for seed := range uint64(60) {
			r := rand.New(rand.NewPCG(seed, 7))
			n := 3 + r.IntN(10)
			var b strings.Builder
			fmt.Fprintf(&b, "erDiagram\n  direction %s\n", dir)
			for i := 1; i < n; i++ {
				fmt.Fprintf(&b, "  T%d ||--o{ T%d : has\n", r.IntN(i), i)
			}
			for range r.IntN(4) {
				fmt.Fprintf(&b, "  T%d }o..|| T%d : uses\n", r.IntN(n), r.IntN(n))
			}
			for i := range n {
				fmt.Fprintf(&b, "  T%d {\n    bigint id PK\n", i)
				for c := range r.IntN(7) {
					fmt.Fprintf(&b, "    varchar(64) column_%d FK \"a comment\"\n", c)
				}
				b.WriteString("  }\n")
			}
			assertERReadable(t, layoutER(t, b.String()))
		}
	}
}

func TestERDiagramMarkers(t *testing.T) {
	d := layoutER(t, "erDiagram\n  A ||--o{ B : x\n  C |o..|{ D : y")
	// An optional end has a ring filled with the paper; a dashed line is solid
	// under its markers.
	rings := 0
	for _, op := range d.Ops {
		if op.Path == 0 {
			continue
		}
		if op.W > 0 && op.Fill.Kind == InkPaper {
			rings++
		}
	}
	if rings != 2 {
		t.Fatalf("rings = %d, want one for o{ and one for |o", rings)
	}
}

func TestERDiagramErrorsAndUnsupportedSentinel(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", "erDiagram\n"},
		{"unclosed_entity", "erDiagram\n  USER {\n    int id PK\n"},
		{"unclosed_accdescr", "erDiagram\n  accDescr {\n    missing close\n  USER {}"},
		{"invalid_stmt", "erDiagram\n  A invalid syntax B C\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	_, err := ParseAndLayout("zenuml\n  title Demo", nil)
	if !errors.Is(err, ErrUnsupportedDiagram) {
		t.Fatalf("expected ErrUnsupportedDiagram for zenuml, got %v", err)
	}
}
