package mermaid

import (
	"strings"
	"testing"
)

func TestMindmapBilateralLayoutShapesAndSVG(t *testing.T) {
	src := `---
title: 架构总览
---
mindmap
  root((FreeFolio 图表引擎))
    结构与流程
      流程图
        子图分组
        分支配色
      时序图
    数据可视化
      桑基图
      饼图
    工程与树图
      [Git 分支图]
      (思维导图)
      {{甘特排期}}
      ::icon(fa fa-book)
      :::highlight
    导出与交互
      核心模块(一期)
      矢量 PDF
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout mindmap failed: %v", err)
	}
	if d.Kind != "mindmap" {
		t.Fatalf("Kind = %q, want mindmap", d.Kind)
	}

	var rootLb *LabelOp
	var leftCount, rightCount int
	wantLabels := map[string]bool{
		"架构总览":           false,
		"FreeFolio 图表引擎": false,
		"结构与流程":          false,
		"数据可视化":          false,
		"工程与树图":          false,
		"导出与交互":          false,
		"Git 分支图":        false,
		"甘特排期":           false,
		"核心模块(一期)":       false,
	}
	for i := range d.Labels {
		lb := &d.Labels[i]
		if lb.Text == "FreeFolio 图表引擎" {
			rootLb = lb
		}
		if _, ok := wantLabels[lb.Text]; ok {
			wantLabels[lb.Text] = true
		}
		if strings.Contains(lb.Text, "::icon") || strings.Contains(lb.Text, ":::highlight") {
			t.Fatalf("modifier leaked as node label: %q", lb.Text)
		}
	}
	for k, found := range wantLabels {
		if !found {
			t.Fatalf("missing expected mindmap label %q", k)
		}
	}
	if rootLb == nil {
		t.Fatal("missing root label")
	}
	rootCX := rootLb.X + rootLb.W/2
	for _, lb := range d.Labels {
		if lb.Text == "结构与流程" || lb.Text == "数据可视化" || lb.Text == "工程与树图" || lb.Text == "导出与交互" {
			if lb.X+lb.W/2 < rootCX {
				leftCount++
			} else {
				rightCount++
			}
		}
	}
	if leftCount == 0 || rightCount == 0 {
		t.Fatalf("expected balanced bilateral layout for 4 branches, got left=%d right=%d", leftCount, rightCount)
	}
	// Verify no two labels overlap and all stay inside diagram bounds.
	for i, a := range d.Labels {
		if a.X < -0.5 || a.Y < -0.5 || a.X+a.W > d.W+0.5 || a.Y+a.H > d.H+0.5 {
			t.Fatalf("label %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", a.Text, a.X, a.Y, a.W, a.H, d.W, d.H)
		}
		for j := i + 1; j < len(d.Labels); j++ {
			b := d.Labels[j]
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Fatalf("labels %q and %q overlap", a.Text, b.Text)
			}
		}
	}

	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}), "mindmap")
	if !strings.Contains(svg, "FreeFolio 图表引擎") || !strings.Contains(svg, "C") {
		t.Fatalf("unexpected mindmap SVG:\n%s", svg)
	}
}

func TestMindmapSmallRightOnlyAndErrors(t *testing.T) {
	src := "mindmap\n  Root\n    Branch A\n      Leaf 1\n    Branch B\n"
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("2-branch mindmap failed: %v", err)
	}
	var rootX, aX, bX float32
	for _, lb := range d.Labels {
		switch lb.Text {
		case "Root":
			rootX = lb.X
		case "Branch A":
			aX = lb.X
		case "Branch B":
			bX = lb.X
		}
	}
	if !(aX > rootX && bX > rootX) {
		t.Fatalf("expected <=2 branches to expand right: root=%.1f A=%.1f B=%.1f", rootX, aX, bX)
	}

	if _, err := ParseAndLayout("mindmap\n\n%% empty\n", nil); err == nil {
		t.Fatal("expected error for empty mindmap")
	}

	multiRoot := "mindmap\n\n%% comment\n  Root1\n    Child\n\n  Root2\n"
	_, err = ParseAndLayout(multiRoot, nil)
	if err == nil || !strings.Contains(err.Error(), "line 7:") {
		t.Fatalf("expected line 7 multiple-root error, got %v", err)
	}
}

func TestMindmapDistinctShapesAndWordAwareWrap(t *testing.T) {
	src := `mindmap
  root((Root))
    Shapes
      ((Circle))
      )Cloud(
      ))Bang((
      {{Hexagon}}
    Words
      Support internationalization and localization cleanly
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout mindmap failed: %v", err)
	}
	// Count vector path shapes (circle/ellipse, cloud, bang, hexagon -> at least 5 including root((Root))).
	filledPathShapes := 0
	for _, op := range d.Ops {
		if len(op.Verbs) >= 5 && op.Fill.Kind != InkNone {
			filledPathShapes++
		}
	}
	if filledPathShapes < 5 {
		t.Fatalf("expected distinct vector paths for circle/cloud/bang/hexagon shapes, got %d filled paths", filledPathShapes)
	}
	// Word-aware wrap must keep "internationalization" intact on a line rather than breaking mid-word.
	foundWord := false
	for _, lb := range d.Labels {
		if strings.Contains(lb.Text, "Support") {
			foundWord = true
			if !strings.Contains(lb.Text, "internationalization") {
				t.Fatalf("English word broken mid-word in mindmap wrap: %q", lb.Text)
			}
		}
	}
	if !foundWord {
		t.Fatal("missing wrapped English mindmap node")
	}
}

func TestMindmapLongTextFitsInsideEllipseCloudBangAndCloudMeetsConnector(t *testing.T) {
	src := `mindmap
  root)云朵根节点里放一句比较长的文字(
    a)多一些文字的云朵节点(
    b))多一些文字的爆炸节点((
    c((圆形里的长文字也需要自动换行并且四个角不能压住椭圆的边框))
    d))爆炸形里的长文字也需要自动换行并且四个角不能压住内凹边框((
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}

	// Collect bounding boxes of every closed filled path op (ellipse, cloud, bang)
	// and verify both: (1) its associated label box fits strictly inside its safe
	// inner contour, and (2) every cloud contour's left & right cubic midpoint
	// actually reaches the connector x-coordinate (zero visible gap).
	type shapeBox struct {
		op           DrawOp
		minX, maxX   float32
		minY, maxY   float32
		cx, cy       float32
		rx, ry       float32
		isCloudOrBng bool
	}
	var shapes []shapeBox
	for _, op := range d.Ops {
		if len(op.Verbs) < 5 || op.Fill.Kind == InkNone {
			continue
		}
		// Sample cubic curves densely to find exact rendered contour extents.
		minX, maxX := float32(1e9), float32(-1e9)
		minY, maxY := float32(1e9), float32(-1e9)
		var cur [2]float32
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				cur = v.P[0]
				minX, maxX = min(minX, cur[0]), max(maxX, cur[0])
				minY, maxY = min(minY, cur[1]), max(maxY, cur[1])
			case 'C':
				p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
				for step := 1; step <= 16; step++ {
					u := float32(step) / 16
					om := 1 - u
					x := om*om*om*p0[0] + 3*om*om*u*p1[0] + 3*om*u*u*p2[0] + u*u*u*p3[0]
					y := om*om*om*p0[1] + 3*om*om*u*p1[1] + 3*om*u*u*p2[1] + u*u*u*p3[1]
					minX, maxX = min(minX, x), max(maxX, x)
					minY, maxY = min(minY, y), max(maxY, y)
				}
				cur = p3
			}
		}
		shapes = append(shapes, shapeBox{
			op: op, minX: minX, maxX: maxX, minY: minY, maxY: maxY,
			cx: (minX + maxX) / 2, cy: (minY + maxY) / 2,
			rx: (maxX - minX) / 2, ry: (maxY - minY) / 2,
			isCloudOrBng: len(op.Verbs) >= 10,
		})
	}
	if len(shapes) != 5 {
		t.Fatalf("expected 5 filled shape paths, got %d", len(shapes))
	}

	// Verify every label's 4 corners stay well inside its enclosing shape's inner ellipse.
	for i, lb := range d.Labels {
		sb := shapes[i]
		// Measure inner safe radius ratio: ellipse=0.96, cloud/bang valleys<=0.82.
		inner := float32(0.96)
		if sb.isCloudOrBng {
			inner = 0.82
		}
		hx := lb.W / 2
		hy := lb.H / 2
		// Re-measure textW/textH from label text because lb.W is full node box width.
		tw, th := defaultMeasure(lb.Text, lb.Size, lb.Bold)
		hx, hy = tw/2, th/2
		norm := (hx/(sb.rx*inner))*(hx/(sb.rx*inner)) + (hy/(sb.ry*inner))*(hy/(sb.ry*inner))
		if norm > 1.0 {
			t.Errorf("label %d %q text %.1fx%.1f overflows shape %.1fx%.1f (inner=%.2f norm=%.3f > 1.0)",
				i, lb.Text, tw, th, sb.rx*2, sb.ry*2, inner, norm)
		}
		// Connector endpoints use node bounds [lb.X, lb.X+lb.W]; shape outer contour
		// must reach within 0.6px of both edges so branch curves meet flush (no gap).
		if gapL := sb.minX - lb.X; gapL > 0.6 {
			t.Errorf("shape %d %q has %.2fpx gap on left edge (shape minX=%.2f vs node X=%.2f)", i, lb.Text, gapL, sb.minX, lb.X)
		}
		if gapR := (lb.X + lb.W) - sb.maxX; gapR > 0.6 {
			t.Errorf("shape %d %q has %.2fpx gap on right edge (shape maxX=%.2f vs node right=%.2f)", i, lb.Text, gapR, sb.maxX, lb.X+lb.W)
		}
	}
}

func TestMindmapCurvedShapesWrapEarlyAndStayCompact(t *testing.T) {
	srcA := `mindmap
  root)云朵根节点里放一句比较长的文字(
    a)多一些文字的云朵节点(
    b))多一些文字的爆炸节点((
    c((圆形里的长文字也需要自动换行并且四个角不能压住椭圆的边框))
    d))爆炸形里的长文字也需要自动换行并且四个角不能压住内凹边框((
`
	dA, err := ParseAndLayout(srcA, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout srcA failed: %v", err)
	}
	if dA.W > 920 {
		t.Fatalf("F1-A curved-shape mindmap too wide: W=%.1f (want <= 920 so document view stays legible)", dA.W)
	}

	srcB := `mindmap
  root((中英文混排的椭圆根节点))
    a((圆形里的长文字也需要自动换行并且四个角不能压住边框))
      a1((Support internationalization and localization cleanly without mid-word breaks))
    b)云朵里的长文字也需要自动换行并且四个角不能压住边框(
      b1)Support internationalization and localization cleanly without mid-word breaks(
    c))爆炸形里的长文字也需要自动换行并且四个角不能压住边框((
      c1))Support internationalization and localization cleanly without mid-word breaks((
    d)短词(
      d1)四字短词(
`
	dB, err := ParseAndLayout(srcB, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout srcB failed: %v", err)
	}
	if dB.W > 1450 {
		t.Fatalf("F1-B bilateral 2-level curved-shape mindmap too wide: W=%.1f (want <= 1450)", dB.W)
	}
	// Long English word "internationalization" must stay intact inside all 3 curved shapes.
	intactCount := 0
	for _, lb := range dB.Labels {
		if strings.Contains(lb.Text, "Support") {
			if !strings.Contains(lb.Text, "internationalization") {
				t.Errorf("curved-shape wrap broke 'internationalization' mid-word: %q", lb.Text)
			} else {
				intactCount++
			}
		}
	}
	if intactCount != 3 {
		t.Fatalf("expected 3 English curved-shape labels with intact 'internationalization', got %d", intactCount)
	}

	// Verify all shapes in both diagrams still keep text strictly inside their safe inner contour
	// and meet connector endpoints without gaps.
	for name, d := range map[string]Diagram{"F1-A": dA, "F1-B": dB} {
		var shapes [][4]float32 // minX, maxX, minY, maxY
		var isScallop []bool
		for _, op := range d.Ops {
			if len(op.Verbs) < 5 || op.Fill.Kind == InkNone {
				continue
			}
			minX, maxX := float32(1e9), float32(-1e9)
			minY, maxY := float32(1e9), float32(-1e9)
			var cur [2]float32
			for _, v := range op.Verbs {
				switch v.Op {
				case 'M':
					cur = v.P[0]
					minX, maxX = min(minX, cur[0]), max(maxX, cur[0])
					minY, maxY = min(minY, cur[1]), max(maxY, cur[1])
				case 'C':
					p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
					for step := 1; step <= 16; step++ {
						u := float32(step) / 16
						om := 1 - u
						x := om*om*om*p0[0] + 3*om*om*u*p1[0] + 3*om*u*u*p2[0] + u*u*u*p3[0]
						y := om*om*om*p0[1] + 3*om*om*u*p1[1] + 3*om*u*u*p2[1] + u*u*u*p3[1]
						minX, maxX = min(minX, x), max(maxX, x)
						minY, maxY = min(minY, y), max(maxY, y)
					}
					cur = p3
				}
			}
			shapes = append(shapes, [4]float32{minX, maxX, minY, maxY})
			isScallop = append(isScallop, len(op.Verbs) >= 10)
		}
		if len(shapes) != len(d.Labels) {
			t.Fatalf("%s: shapes=%d != labels=%d", name, len(shapes), len(d.Labels))
		}
		for i, lb := range d.Labels {
			sb := shapes[i]
			rx, ry := (sb[1]-sb[0])/2, (sb[3]-sb[2])/2
			inner := float32(0.96)
			if isScallop[i] {
				inner = 0.82
			}
			tw, th := defaultMeasure(lb.Text, lb.Size, lb.Bold)
			hx, hy := tw/2, th/2
			norm := (hx/(rx*inner))*(hx/(rx*inner)) + (hy/(ry*inner))*(hy/(ry*inner))
			if norm > 1.0 {
				t.Errorf("%s label %d %q text %.1fx%.1f overflows shape %.1fx%.1f (norm=%.3f)",
					name, i, lb.Text, tw, th, rx*2, ry*2, norm)
			}
			if gapL := sb[0] - lb.X; gapL > 0.6 {
				t.Errorf("%s shape %d %q has %.2fpx left connector gap", name, i, lb.Text, gapL)
			}
			if gapR := (lb.X + lb.W) - sb[1]; gapR > 0.6 {
				t.Errorf("%s shape %d %q has %.2fpx right connector gap", name, i, lb.Text, gapR)
			}
		}
	}
}

func TestMindmapCJKPunctuationAvoidsLineStartAndEnd(t *testing.T) {
	src := `mindmap
  root((中心))
    a((使用 FreeFolio 编辑器，打开“设置”；选择（外观）、字体。然后保存！))
    b[使用 FreeFolio 编辑器，打开“设置”；选择（外观）、字体。然后保存！再写一些文字让它换行]
    c[在行尾检查左括号位置测试文本（不要让左括号单独留在行尾）以及《书名号》效果]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	noStart := "，。、；：！？）》〉】」』〕］｝”’…—·・％℃～"
	noEnd := "（《〈【「『〔［｛“‘￥"
	checked := 0
	for _, lb := range d.Labels {
		if !strings.Contains(lb.Text, "\n") {
			continue
		}
		checked++
		for _, line := range strings.Split(lb.Text, "\n") {
			runes := []rune(strings.TrimSpace(line))
			if len(runes) == 0 {
				continue
			}
			if strings.ContainsRune(noStart, runes[0]) {
				t.Errorf("wrapped line starts with forbidden CJK punctuation %q in:\n%s", string(runes[0]), lb.Text)
			}
			if strings.ContainsRune(noEnd, runes[len(runes)-1]) {
				t.Errorf("wrapped line ends with forbidden CJK opening punctuation %q in:\n%s", string(runes[len(runes)-1]), lb.Text)
			}
		}
	}
	if checked < 3 {
		t.Fatalf("expected 3 wrapped test labels, got %d", checked)
	}
}
