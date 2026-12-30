package mermaid

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
)

// assertNoEdgeCrossesAnyCard verifies that no non-self edge interior passes
// through ANY node card (including its own source or target card interior).
func assertNoEdgeCrossesAnyCard(t *testing.T, d Diagram) {
	t.Helper()
	for _, op := range d.Ops {
		if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
			continue
		}
		p := d.Paths[op.Path-1]
		if p.From == p.To {
			continue
		}
		var segs [][2][2]float32
		var cur [2]float32
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				cur = v.P[0]
			case 'L':
				segs = append(segs, [2][2]float32{cur, v.P[0]})
				cur = v.P[0]
			case 'C':
				p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
				prev := p0
				for s := 1; s <= 12; s++ {
					pt := evalCubicPt(p0, p1, p2, p3, float32(s)/12)
					segs = append(segs, [2][2]float32{prev, pt})
					prev = pt
				}
				cur = p3
			}
		}
		for _, seg := range segs {
			for si, s := range d.Shapes {
				if s.Role != RoleNode {
					continue
				}
				inner := detourRect{s.X + 2, s.Y + 2, s.X + s.W - 2, s.Y + s.H - 2}
				if inner.segHits(seg[0], seg[1]) {
					t.Errorf("edge path %d (%d->%d) crosses card %d interior: seg=(%.1f,%.1f)->(%.1f,%.1f) card=(%.1f,%.1f %.1fx%.1f)",
						op.Path, p.From, p.To, si+1, seg[0][0], seg[0][1], seg[1][0], seg[1][1], s.X, s.Y, s.W, s.H)
					return
				}
			}
		}
	}
}

func edgeEndpoints(d Diagram) map[int][2][2]float32 {
	out := make(map[int][2][2]float32)
	for _, op := range d.Ops {
		if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
			continue
		}
		if _, exists := out[op.Path]; exists {
			continue
		}
		start := op.Verbs[0].P[0]
		lastV := op.Verbs[len(op.Verbs)-1]
		end := lastV.P[0]
		if lastV.Op == 'C' {
			end = lastV.P[2]
		}
		out[op.Path] = [2][2]float32{start, end}
	}
	return out
}

func TestDetourMultiSkipRandomStressZeroCardCrossings(t *testing.T) {
	// 1. Exact Run 2 High 1 repro: 4-layer classDiagram with 3 skip-rank edges.
	t.Run("T1_12_four_layer_class", func(t *testing.T) {
		src := `classDiagram
    Controller --> Service : 调用
    Service --> Repository : 查询
    Repository --> Entity : 映射
    Controller --> Entity : 返回
    Service --> Entity : 组装
    Controller --> Repository : 直接读取
`
		d, err := ParseAndLayout(src, nil)
		if err != nil {
			t.Fatalf("ParseAndLayout failed: %v", err)
		}
		assertNoEdgeCrossesAnyCard(t, d)
	})

	// 2. Exact Run 2 High 1 repro: 4-layer C4Container with 3 skip-rank edges.
	t.Run("T3_8_four_layer_c4", func(t *testing.T) {
		src := `C4Container
    title 四层互相调用
    Container(web, "网页端", "Vue", "界面")
    Container(api, "网关", "Go", "鉴权与转发")
    Container(svc, "订单服务", "Go", "下单与查询")
    ContainerDb(db, "主库", "PostgreSQL", "订单数据")
    Rel(web, api, "请求", "HTTPS")
    Rel(api, svc, "转发", "gRPC")
    Rel(svc, db, "读写", "SQL")
    Rel(web, db, "导出报表", "JDBC")
    Rel(api, db, "校验会话", "SQL")
    Rel(web, svc, "推送订阅", "WebSocket")
`
		d, err := ParseAndLayout(src, nil)
		if err != nil {
			t.Fatalf("ParseAndLayout failed: %v", err)
		}
		assertNoEdgeCrossesAnyCard(t, d)
	})

	// 3. Exact Run 2 Low 2 + High 1 repro: T1-11 multi-skip TB & LR classDiagram.
	t.Run("T1_11_multi_skip_distinct_ports", func(t *testing.T) {
		src := `classDiagram
    A <|-- B : 继承
    B *-- C : 组合
    C o-- D : 聚合
    A --> D : 跨两层
    A --> C : 跨一层
    B --> D : 再跨一层
    D ..> A : 回指
`
		d, err := ParseAndLayout(src, nil)
		if err != nil {
			t.Fatalf("ParseAndLayout failed: %v", err)
		}
		assertNoEdgeCrossesAnyCard(t, d)
		// Paths 5 (A-->C) and 7 (D..>A) must not share the exact same attachment point on A.
		eps := edgeEndpoints(d)
		pAtoC := eps[5][0]
		pDtoA := eps[7][1]
		if dist := math.Hypot(float64(pAtoC[0]-pDtoA[0]), float64(pAtoC[1]-pDtoA[1])); dist < 6 {
			t.Errorf("detours A-->C (%.1f,%.1f) and D..>A (%.1f,%.1f) share attachment point (dist=%.1f)",
				pAtoC[0], pAtoC[1], pDtoA[0], pDtoA[1], dist)
		}
	})

	// 4. Exact Run 2 Low 3 repro: T1-7 RL class diagram label must not intersect another edge shaft.
	t.Run("T1_7_RL_label_clear_of_other_edges", func(t *testing.T) {
		src := `classDiagram
    direction RL
    class Shape {
        <<abstract>>
        +count$ int
        +area()* float
        +create()$ Shape
    }
    Circle --|> Shape
    Square --|> Shape
    Tri --|> Shape
    Circle "1" --> "0..*" Square : 相邻
    Square *.. Tri : 虚线
    Tri "1" <--> "1" Circle : 双向
`
		d, err := ParseAndLayout(src, nil)
		if err != nil {
			t.Fatalf("ParseAndLayout failed: %v", err)
		}
		assertNoEdgeCrossesAnyCard(t, d)
		var biLabel *LabelOp
		for i := range d.Labels {
			if d.Labels[i].Text == "双向" {
				biLabel = &d.Labels[i]
				break
			}
		}
		if biLabel == nil {
			t.Fatalf("missing label 双向")
		}
		lbRect := detourRect{biLabel.X - 2, biLabel.Y - 1, biLabel.X + biLabel.W + 2, biLabel.Y + biLabel.H + 1}
		for _, op := range d.Ops {
			if op.Path == 0 || op.Path == biLabel.Path || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
				continue
			}
			var cur [2]float32
			for _, v := range op.Verbs {
				switch v.Op {
				case 'M':
					cur = v.P[0]
				case 'L':
					if lbRect.segHits(cur, v.P[0]) {
						t.Errorf("label 双向 %+v intersects other edge path %d seg (%.1f,%.1f)->(%.1f,%.1f)",
							lbRect, op.Path, cur[0], cur[1], v.P[0][0], v.P[0][1])
					}
					cur = v.P[0]
				case 'C':
					p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
					prev := p0
					for s := 1; s <= 12; s++ {
						pt := evalCubicPt(p0, p1, p2, p3, float32(s)/12)
						if lbRect.segHits(prev, pt) {
							t.Errorf("label 双向 %+v intersects other edge path %d curve", lbRect, op.Path)
						}
						prev = pt
					}
					cur = p3
				}
			}
		}
	})

	// 5. Deterministic stress test: 300 random graphs covering single chains with 1-4
	//    skip-rank edges AND dense 5-7 node 6-9 edge general graphs across TB/BT/LR/RL/C4.
	t.Run("random_graphs_zero_card_crossings", func(t *testing.T) {
		rng := rand.New(rand.NewSource(42))
		dirs := []string{"TB", "LR", "BT", "RL"}
		for trial := 0; trial < 300; trial++ {
			var b strings.Builder
			if trial < 120 {
				// Single-chain graphs with 1..4 skip-rank edges (both classDiagram and C4).
				n := 4 + rng.Intn(3) // 4..6 nodes
				isC4 := trial%3 == 2
				if isC4 {
					b.WriteString("C4Container\n")
					for i := 0; i < n; i++ {
						fmt.Fprintf(&b, "    Container(n%d, \"Node %d\", \"Go\", \"desc\")\n", i, i)
					}
					for i := 0; i < n-1; i++ {
						fmt.Fprintf(&b, "    Rel(n%d, n%d, \"e%d\")\n", i, i+1, i)
					}
				} else {
					fmt.Fprintf(&b, "classDiagram\n    direction %s\n", dirs[trial%len(dirs)])
					for i := 0; i < n-1; i++ {
						fmt.Fprintf(&b, "    N%d --> N%d : e%d\n", i, i+1, i)
					}
				}
				skips := 1 + trial%4
				seen := map[[2]int]bool{}
				for k := 0; k < skips*3 && len(seen) < skips; k++ {
					u := rng.Intn(n)
					v := rng.Intn(n)
					if u == v || u+1 == v || v+1 == u || seen[[2]int{u, v}] {
						continue
					}
					seen[[2]int{u, v}] = true
					if isC4 {
						fmt.Fprintf(&b, "    Rel(n%d, n%d, \"s%d\")\n", u, v, len(seen))
					} else {
						fmt.Fprintf(&b, "    N%d --> N%d : s%d\n", u, v, len(seen))
					}
				}
			} else {
				// General multi-branch 5..7 node, 6..9 edge random graphs (classDiagram + C4).
				n := 5 + rng.Intn(3)
				edges := 6 + rng.Intn(4)
				isC4 := trial%3 == 0
				if isC4 {
					b.WriteString("C4Container\n")
					for i := 0; i < n; i++ {
						fmt.Fprintf(&b, "    Container(n%d, \"Svc %d\", \"Go\", \"desc %d\")\n", i, i, i)
					}
				} else {
					fmt.Fprintf(&b, "classDiagram\n    direction %s\n", dirs[trial%len(dirs)])
					for i := 0; i < n; i++ {
						fmt.Fprintf(&b, "    class N%d\n", i)
					}
				}
				seen := map[[2]int]bool{}
				for attempt := 0; attempt < edges*4 && len(seen) < edges; attempt++ {
					u := rng.Intn(n)
					v := rng.Intn(n)
					if u == v || seen[[2]int{u, v}] {
						continue
					}
					seen[[2]int{u, v}] = true
					if isC4 {
						fmt.Fprintf(&b, "    Rel(n%d, n%d, \"r%d\")\n", u, v, len(seen))
					} else {
						fmt.Fprintf(&b, "    N%d --> N%d : r%d\n", u, v, len(seen))
					}
				}
			}
			d, err := ParseAndLayout(b.String(), nil)
			if err != nil {
				t.Fatalf("trial %d failed: %v\nsrc:\n%s", trial, err, b.String())
			}
			assertNoEdgeCrossesAnyCard(t, d)
		}
	})
}

func TestLRRLCardinalityLabelsNeverHitOtherEdges(t *testing.T) {
	checkLabelsClearOfOtherEdges := func(t *testing.T, name, src string) {
		t.Helper()
		d, err := ParseAndLayout(src, nil)
		if err != nil {
			t.Fatalf("%s: ParseAndLayout failed: %v", name, err)
		}
		assertNoEdgeCrossesAnyCard(t, d)
		segsByPath := make(map[int][][2][2]float32)
		for _, op := range d.Ops {
			if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
				continue
			}
			segsByPath[op.Path] = append(segsByPath[op.Path], sampleEdgeSegments(op.Verbs)...)
		}
		for _, lb := range d.Labels {
			if lb.Path == 0 {
				continue
			}
			lr := detourRect{lb.X - 1, lb.Y - 1, lb.X + lb.W + 1, lb.Y + lb.H + 1}
			for pid, segs := range segsByPath {
				if pid == lb.Path {
					continue
				}
				for _, seg := range segs {
					if lr.segHits(seg[0], seg[1]) {
						t.Errorf("%s: label %q (path %d, %+v) intersects other edge path %d seg (%.1f,%.1f)->(%.1f,%.1f)",
							name, lb.Text, lb.Path, lr, pid, seg[0][0], seg[0][1], seg[1][0], seg[1][1])
						return
					}
				}
			}
		}
	}

	checkLabelsClearOfOtherEdges(t, "minimal_LR", `classDiagram
    direction LR
    Order --> Item : 包含
    Item --> Product : 对应
    Order "1" --> "0..*" Product : 统计
`)
	checkLabelsClearOfOtherEdges(t, "minimal_RL", `classDiagram
    direction RL
    Order --> Item : 包含
    Item --> Product : 对应
    Order "1" --> "0..*" Product : 统计
`)
	checkLabelsClearOfOtherEdges(t, "T1_11_LR", `classDiagram
    direction LR
    A <|-- B : 继承
    B *-- C : 组合
    C o-- D : 聚合
    B --> B : 自环
    A "1" --> "many" D : 跨两层
    A "1" --> "0..*" C : 跨一层
    D ..> A : 回指
`)
	checkLabelsClearOfOtherEdges(t, "T1_7_RL", `classDiagram
    direction RL
    class Shape {
        <<abstract>>
        +count$ int
        +area()* float
        +create()$ Shape
    }
    Circle --|> Shape
    Square --|> Shape
    Tri --|> Shape
    Circle "1" --> "0..*" Square : 相邻
    Square *.. Tri : 虚线
    Tri "1" <--> "1" Circle : 双向
`)

	// 60 random horizontal class diagrams with cardinalities on skip edges.
	rng := rand.New(rand.NewSource(99))
	for trial := 0; trial < 60; trial++ {
		dir := "LR"
		if trial%2 == 1 {
			dir = "RL"
		}
		n := 3 + rng.Intn(3) // 3..5 nodes
		var b strings.Builder
		fmt.Fprintf(&b, "classDiagram\n    direction %s\n", dir)
		for i := 0; i < n-1; i++ {
			fmt.Fprintf(&b, "    C%d --> C%d : e%d\n", i, i+1, i)
		}
		fmt.Fprintf(&b, "    C0 \"1\" --> \"0..*\" C%d : skip\n", n-1)
		if n >= 4 {
			fmt.Fprintf(&b, "    C0 \"1\" --> \"many\" C%d : skip2\n", n-2)
		}
		checkLabelsClearOfOtherEdges(t, fmt.Sprintf("rand_%s_%d", dir, trial), b.String())
	}
}

func TestLRMultiSelfLoopsAndOuterArcClearInnerLabels(t *testing.T) {
	// Low 1: Horizontal classDiagram with 3 self-loops: no label touches another arc,
	// and every label stays close to its own arc apex.
	srcLR := `classDiagram
    direction LR
    class Node {
        +int id
    }
    Node --> Node : next
    Node --> Node : parent
    Node --> Node : retry
`
	dLR, err := ParseAndLayout(srcLR, nil)
	if err != nil {
		t.Fatalf("LR multi self-loop failed: %v", err)
	}
	for _, lb := range dLR.Labels {
		if lb.Path == 0 {
			continue
		}
		lr := detourRect{lb.X - 2, lb.Y - 2, lb.X + lb.W + 2, lb.Y + lb.H + 2}
		for _, op := range dLR.Ops {
			if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
				continue
			}
			segs := sampleEdgeSegments(op.Verbs)
			if op.Path == lb.Path {
				if op.Verbs[1].Op != 'C' {
					continue // skip endpoint marker strokes at card border
				}
				// Label should sit within 8px of its own arc's extreme Y.
				minY, maxY := float32(1e9), float32(-1e9)
				for _, s := range segs {
					minY = min(minY, min(s[0][1], s[1][1]))
					maxY = max(maxY, max(s[0][1], s[1][1]))
				}
				gapAbove := minY - (lb.Y + lb.H)
				gapBelow := lb.Y - maxY
				if gapAbove > 8 || gapBelow > 8 {
					t.Errorf("LR self-loop label %q floats too far from its own arc (gapAbove=%.1f gapBelow=%.1f)", lb.Text, gapAbove, gapBelow)
				}
				continue
			}
			for _, seg := range segs {
				if lr.segHits(seg[0], seg[1]) {
					t.Errorf("LR self-loop label %q (path %d) intersects other self-loop path %d", lb.Text, lb.Path, op.Path)
					break
				}
			}
		}
	}

	// Low 2: Outer 3rd self-loop arc must not intersect the 1st self-loop's label pill box
	// (both empty class card and C4 multi-line label).
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "empty_class_3_loops",
			src: `classDiagram
    C --> C : 重试
    C --> C : 刷新缓存
    C --> C : 健康检查
`,
		},
		{
			name: "c4_multiline_3_loops",
			src: `C4Container
    Container(t, "任务", "Go", "消费")
    Rel(t, t, "失败重试", "定时器")
    Rel(t, t, "心跳")
    Rel(t, t, "清理过期任务", "每天")
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseAndLayout(tc.src, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout failed: %v", err)
			}
			for _, lb := range d.Labels {
				if lb.Path == 0 {
					continue
				}
				pill := detourRect{lb.X - 4, lb.Y - 2, lb.X + lb.W + 4, lb.Y + lb.H + 2}
				for _, op := range d.Ops {
					if op.Path == 0 || op.Path == lb.Path || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
						continue
					}
					for _, seg := range sampleEdgeSegments(op.Verbs) {
						if pill.segHits(seg[0], seg[1]) {
							t.Errorf("outer self-loop path %d intersects inner label %q pill %+v", op.Path, lb.Text, pill)
							return
						}
					}
				}
			}
		})
	}
}

func TestC4PersonDetourPortsStayOnCardBody(t *testing.T) {
	// Low 3: Person with self-loop and detour must attach side arrows strictly onto the
	// rounded card body (below c4PersonTopDrop + corner clearance), never floating outside.
	src := `C4Context
    Person(u, "顾客", "下单")
    System(a, "网站", "展示")
    System(b, "订单", "处理")
    Rel(u, a, "浏览")
    Rel(a, b, "提交")
    Rel(u, u, "自助修改")
    Rel(u, b, "查询进度")
    Rel(b, u, "发送通知")
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	assertNoEdgeCrossesAnyCard(t, d)
	personShape := d.Shapes[0] // Shape 1 = Person u
	bodyTop := personShape.Y + c4PersonTopDrop
	eps := edgeEndpoints(d)
	for pid, p := range d.Paths {
		pathID := pid + 1
		if p.From == p.To {
			continue
		}
		ep, ok := eps[pathID]
		if !ok {
			continue
		}
		checkPt := func(pt [2]float32, role string) {
			onSide := abs32(pt[0]-personShape.X) < 7 || abs32(pt[0]-(personShape.X+personShape.W)) < 7
			if onSide && pt[1] < bodyTop+6 {
				t.Errorf("path %d %s attaches to Person side at y=%.1f above card body top %.1f (corner floating)",
					pathID, role, pt[1], bodyTop+6)
			}
		}
		if p.From == 1 {
			checkPt(ep[0], "start")
		}
		if p.To == 1 {
			checkPt(ep[1], "end")
		}
	}
}
