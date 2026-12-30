package mermaid

import (
	"math"
	"strings"
	"testing"
)

func TestSankeyUserScreenshotExample(t *testing.T) {
	src := `sankey

%% source,target,value
Electricity grid,Over generation / exports,104.453
Electricity grid,Heating and cooling - homes,113.726
Electricity grid,H2 conversion,27.14
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout sankey failed: %v", err)
	}
	if d.Kind != "sankey" {
		t.Fatalf("Kind = %q, want sankey", d.Kind)
	}
	if d.W < 400 || d.H < 200 {
		t.Fatalf("unexpected diagram size: %.1fx%.1f", d.W, d.H)
	}
	if len(d.Shapes) != 4 {
		t.Fatalf("len(Shapes) = %d, want 4 nodes", len(d.Shapes))
	}
	if len(d.Paths) != 3 {
		t.Fatalf("len(Paths) = %d, want 3 links", len(d.Paths))
	}
	// 3 ribbons + 4 node bars = 7 DrawOps (outer columns sit on clean paper with no pill backdrop).
	if len(d.Ops) != 7 {
		t.Fatalf("len(Ops) = %d, want 7", len(d.Ops))
	}
	// Verify hover hit-testing finds Electricity grid bar.
	grid := d.Shapes[0]
	if hit := d.FlowNodeAt(grid.X+grid.W/2, grid.Y+grid.H/2); hit != 1 {
		t.Fatalf("FlowNodeAt(grid) = %d, want 1", hit)
	}
	// Verify all 4 labels and exact formatted values are emitted.
	wantTexts := []string{
		"Electricity grid", "245.319",
		"Over generation / exports", "104.453",
		"Heating and cooling - homes", "113.726",
		"H2 conversion", "27.14",
	}
	for _, want := range wantTexts {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected label %q in %+v", want, d.Labels)
		}
	}
}

func TestSankeyBetaMultiLayerQuotedCSVAndFrontmatter(t *testing.T) {
	src := `---
title: Energy Flow
---
sankey-beta

"Solar, Wind","Grid ""Main""",135.3
Nuclear,"Grid ""Main""",110.019
,,
"Grid ""Main""",Homes,150
"Grid ""Main""",Exports,95.319
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout sankey-beta failed: %v", err)
	}
	if d.Kind != "sankey" {
		t.Fatalf("Kind = %q, want sankey", d.Kind)
	}
	if len(d.Shapes) != 5 || len(d.Paths) != 4 {
		t.Fatalf("got %d shapes and %d paths, want 5 and 4", len(d.Shapes), len(d.Paths))
	}
	// 4 ribbons + 5 node bars + 1 intermediate-column pill = 10 DrawOps.
	if len(d.Ops) != 10 {
		t.Fatalf("len(Ops) = %d, want 10 (only intermediate node should emit a paper pill)", len(d.Ops))
	}
	// Verify 3 distinct columns (col0 < col1 < col2).
	if !(d.Shapes[0].X < d.Shapes[1].X && d.Shapes[1].X < d.Shapes[3].X) {
		t.Fatalf("expected 3 increasing columns, got X: %v, %v, %v", d.Shapes[0].X, d.Shapes[1].X, d.Shapes[3].X)
	}
	// Verify quoted comma & escaped quote unescaped properly + frontmatter title.
	var hasTitle, hasQuotedComma, hasQuotedEsc bool
	for _, lb := range d.Labels {
		switch lb.Text {
		case "Energy Flow":
			hasTitle = true
		case "Solar, Wind":
			hasQuotedComma = true
		case `Grid "Main"`:
			hasQuotedEsc = true
		}
	}
	if !hasTitle || !hasQuotedComma || !hasQuotedEsc {
		t.Fatalf("missing labels: title=%v comma=%v esc=%v", hasTitle, hasQuotedComma, hasQuotedEsc)
	}

	// Verify SVG export contains translucent cubic-Bezier ribbons.
	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF",
		Tones: []TonePalette{{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#5B86E8"}},
	}), "energy")
	if !strings.Contains(svg, `fill-opacity="0.280"`) || !strings.Contains(svg, "Solar, Wind") {
		t.Fatalf("unexpected sankey SVG output:\n%s", svg)
	}
}

func TestSankeyErrorCases(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", "sankey\n\n%% only comment\n"},
		{"bad_fields", "sankey\nA,B\n"},
		{"non_numeric", "sankey\nA,B,abc\n"},
		{"zero_val", "sankey\nA,B,0\n"},
		{"negative_val", "sankey\nA,B,-5\n"},
		{"self_loop", "sankey\nA,A,10\n"},
		{"cycle_2", "sankey\nA,B,10\nB,A,5\nB,C,3\n"},
		{"cycle_3", "sankey\nA,B,5\nB,C,5\nC,A,5\n"},
		{"unclosed_quote", "sankey\n\"A,B,10\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestSankeyManySmallNodesStayAlignedWithBars(t *testing.T) {
	src := `sankey
总预算,部门1,30
总预算,部门2,3
总预算,部门3,2
总预算,部门4,1.5
总预算,部门5,1
总预算,部门6,0.8
总预算,部门7,0.5
总预算,部门8,0.2
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout sankey failed: %v", err)
	}
	if len(d.Shapes) != 9 || len(d.Paths) != 8 {
		t.Fatalf("got %d shapes and %d paths, want 9 and 8", len(d.Shapes), len(d.Paths))
	}
	// Collect vertical span [minY, maxY] of labels per node shape.
	type span struct {
		minY, maxY float32
		x, w       float32
		count      int
	}
	spans := make(map[int]*span)
	for _, lb := range d.Labels {
		if lb.Shape == 0 {
			continue
		}
		sp := spans[lb.Shape]
		if sp == nil {
			sp = &span{minY: lb.Y, maxY: lb.Y + lb.H, x: lb.X, w: lb.W}
			spans[lb.Shape] = sp
		} else {
			sp.minY = min(sp.minY, lb.Y)
			sp.maxY = max(sp.maxY, lb.Y+lb.H)
		}
		sp.count++
	}
	if len(spans) != 9 {
		t.Fatalf("expected labels for all 9 nodes, got %d", len(spans))
	}
	// Every node's label pair must be vertically centered on its own bar (<=1px drift)
	// and outer labels must sit cleanly outside the bars.
	for id := 1; id <= len(d.Shapes); id++ {
		bar := d.Shapes[id-1]
		sp := spans[id]
		barCenter := bar.Y + bar.H/2
		lblCenter := (sp.minY + sp.maxY) / 2
		if diff := math.Abs(float64(barCenter - lblCenter)); diff > 1.0 {
			t.Fatalf("node %d label center %.2f drifted from bar center %.2f (diff=%.2f)", id, lblCenter, barCenter, diff)
		}
		if id == 1 {
			if sp.x+sp.w > bar.X {
				t.Fatalf("source label overlaps left bar: label right=%.1f bar.X=%.1f", sp.x+sp.w, bar.X)
			}
		} else if sp.x < bar.X+bar.W {
			t.Fatalf("target %d label overlaps right bar: label X=%.1f bar right=%.1f", id, sp.x, bar.X+bar.W)
		}
	}
	// Right-column node labels must not overlap each other vertically.
	for i := 2; i < len(d.Shapes); i++ {
		if spans[i].maxY > spans[i+1].minY {
			t.Fatalf("node %d label bottom %.1f overlaps node %d top %.1f", i, spans[i].maxY, i+1, spans[i+1].minY)
		}
	}
}

func TestSankeyReportsOriginalSourceLineNumber(t *testing.T) {
	src := "---\ntitle: Flow\n---\nsankey\n\n%% comment line\nA,B,10\n\nB,C,-5\n"
	_, err := ParseAndLayout(src, nil)
	if err == nil {
		t.Fatal("expected error for negative flow on line 9")
	}
	if !strings.Contains(err.Error(), "line 9:") {
		t.Fatalf("error = %q, want original source line 9", err.Error())
	}
}
