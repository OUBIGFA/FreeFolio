package mermaid

import (
	"strings"
	"testing"
)

func TestQuadrantChartLayoutAndSVG(t *testing.T) {
	src := `quadrantChart
    title 优先级矩阵
    x-axis "实现成本低" --> "实现成本高"
    y-axis "低频" --> "高频"
    quadrant-1 重点规划
    quadrant-2 优先补齐
    quadrant-3 按需补充
    quadrant-4 暂缓投入
    Pie: [0.16, 0.84]
    Sankey: [0.30, 0.72]
    Class:::heavy: [0.84, 0.82] radius: 8
    C4: [0.76, 0.34]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout quadrantChart failed: %v", err)
	}
	if d.Kind != "quadrant" {
		t.Fatalf("Kind = %q, want quadrant", d.Kind)
	}
	// 4 quadrant rects + 2 dashed crosshairs + 1 outer border + 4 point dots = 11 Ops.
	if len(d.Ops) != 11 {
		t.Fatalf("len(Ops) = %d, want 11", len(d.Ops))
	}
	wantLabels := []string{"优先级矩阵", "重点规划", "优先补齐", "按需补充", "暂缓投入", "实现成本低", "实现成本高", "高频", "低频", "Pie", "Sankey", "Class", "C4"}
	for _, want := range wantLabels {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing quadrant label %q", want)
		}
	}
	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", CardLine: "#DADDE2",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#5B86E8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#8D63E3"},
			{Fill: "#F0FBEF", Line: "#B7EDB1", Text: "#23801A", Solid: "#4DA844"},
			{Fill: "#FFF5EB", Line: "#FED4A4", Text: "#B26206", Solid: "#DE8A2E"},
			{Fill: "#EAF8F7", Line: "#A9E3DD", Text: "#0F7A70", Solid: "#36A398"},
			{Fill: "#F5F6F7", Line: "#DEE0E3", Text: "#646A73", Solid: "#8C939E"},
		},
	}), "quadrant")
	if !strings.Contains(svg, `stroke-dasharray="4 3"`) || !strings.Contains(svg, "重点规划") {
		t.Fatalf("unexpected quadrant SVG:\n%s", svg)
	}
}

func TestQuadrantChartErrorCases(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"out_of_range", "quadrantChart\n  A: [1.2, 0.5]\n"},
		{"negative", "quadrantChart\n  A: [-0.1, 0.5]\n"},
		{"bad_syntax", "quadrantChart\n  NotAPoint\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestQuadrantCenterPointAvoidsCrosshairsAndBorder(t *testing.T) {
	src := `quadrantChart
    title 路线图评估
    x-axis 低成本 --> 高成本
    y-axis 低价值 --> 高价值
    quadrant-1 重点规划
    quadrant-2 立即推进
    quadrant-3 观望
    quadrant-4 暂缓
    Plugin API: [0.5, 0.5]
    公证签名: [0.65, 0.06]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout quadrantChart failed: %v", err)
	}
	// Outer border rect is Ops[6]; vertical crosshair is Ops[4], horizontal is Ops[5].
	border := d.Ops[6]
	mx := border.X + border.W/2
	my := border.Y + border.H/2

	var foundCenter, foundBottom bool
	for _, lb := range d.Labels {
		switch lb.Text {
		case "Plugin API":
			foundCenter = true
			if lb.X < mx && lb.X+lb.W > mx {
				t.Fatalf("center label %q crosses vertical crosshair mx=%.1f (label X=[%.1f,%.1f])", lb.Text, mx, lb.X, lb.X+lb.W)
			}
			if lb.Y < my && lb.Y+lb.H > my {
				t.Fatalf("center label %q crosses horizontal crosshair my=%.1f (label Y=[%.1f,%.1f])", lb.Text, my, lb.Y, lb.Y+lb.H)
			}
		case "公证签名":
			foundBottom = true
			if lb.Y+lb.H > border.Y+border.H-4 {
				t.Fatalf("bottom label %q hugs bottom border: bottom=%.1f borderBottom=%.1f", lb.Text, lb.Y+lb.H, border.Y+border.H)
			}
		}
	}
	if !foundCenter || !foundBottom {
		t.Fatalf("missing test point labels: center=%v bottom=%v", foundCenter, foundBottom)
	}
}

func TestQuadrantCornerPointsAvoidQuadrantTitles(t *testing.T) {
	src := `quadrantChart
    title 边角点
    quadrant-1 重点投入
    quadrant-2 优先推进
    quadrant-3 有空再做
    quadrant-4 谨慎投入
    左上角: [0, 1]
    右上角: [1, 1]
    左下角: [0, 0]
    右下角: [1, 0]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout corner quadrant failed: %v", err)
	}
	quadTitles := map[string]LabelOp{}
	pointLabels := map[string]LabelOp{}
	for _, lb := range d.Labels {
		switch lb.Text {
		case "重点投入", "优先推进", "有空再做", "谨慎投入":
			quadTitles[lb.Text] = lb
		case "左上角", "右上角", "左下角", "右下角":
			pointLabels[lb.Text] = lb
		}
	}
	if len(quadTitles) != 4 || len(pointLabels) != 4 {
		t.Fatalf("expected 4 quadrant titles and 4 point labels, got %d and %d", len(quadTitles), len(pointLabels))
	}
	border := d.Ops[6]
	overlaps := func(a, b LabelOp) bool {
		return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
	}
	for pn, pl := range pointLabels {
		if pl.X < border.X || pl.X+pl.W > border.X+border.W || pl.Y < border.Y || pl.Y+pl.H > border.Y+border.H {
			t.Errorf("point label %q (%.1f,%.1f %.1fx%.1f) overflows plot border (%.1f,%.1f %.1fx%.1f)",
				pn, pl.X, pl.Y, pl.W, pl.H, border.X, border.Y, border.W, border.H)
		}
		for qn, ql := range quadTitles {
			if overlaps(pl, ql) {
				t.Errorf("point label %q (%.1f,%.1f %.1fx%.1f) overlaps quadrant title %q (%.1f,%.1f %.1fx%.1f)",
					pn, pl.X, pl.Y, pl.W, pl.H, qn, ql.X, ql.Y, ql.W, ql.H)
			}
		}
	}
}

func TestQuadrantReportsOriginalSourceLineNumber(t *testing.T) {
	src := "quadrantChart\n\n%% comment\n  title Demo\n  A: [0.3, 0.4]\n\n  Bad: [1.5, 0.5]\n"
	_, err := ParseAndLayout(src, nil)
	if err == nil {
		t.Fatal("expected error for out-of-range quadrant point on line 7")
	}
	if !strings.Contains(err.Error(), "line 7:") {
		t.Fatalf("error = %q, want original source line 7", err.Error())
	}
}
