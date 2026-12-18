package mermaid

import (
	"cmp"
	"os"
	"slices"
	"testing"
)

// This is the diagram from the v0.6.1 follow-up on issue #163. All three
// subgraphs link individual nodes to the controller, so Mermaid lays out
// their nodes along the parent axis even though they declare direction TB.
func TestFlowchartIssue163SiblingSubgraphs(t *testing.T) {
	src, err := os.ReadFile("testdata/issue163-subgraphs.mmd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := ParseAndLayout(string(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, d)
	var groups, nodes []ShapeOp
	for _, shape := range d.Shapes {
		switch shape.Role {
		case RoleSubgraph:
			groups = append(groups, shape)
		case RoleNode:
			nodes = append(nodes, shape)
		}
	}
	if len(groups) != 3 || len(nodes) != 32 || len(d.Paths) != 31 {
		t.Fatalf("got %d subgraphs, %d nodes and %d paths", len(groups), len(nodes), len(d.Paths))
	}
	assertNoOverlap(t, groups)
	assertNoOverlap(t, nodes)
	assertNoLabelOverlap(t, d.Labels)
	assertNoPathCutsNonEndpointNodes(t, d)

	members := map[string][]string{
		"5 路串口":  {"五路串口分配", "串口屏", "显示测试状态", "RS232", "扫码枪/打印机", "产测串口线", "MAX485", "上位机", "日志串口", "分方向的type-c,串口不通可以看这个", "磁吸线", "探针", "新板子写地址号AT+SADDR", "抓日志"},
		"IO 外设":  {"IO 分配", "按键", "用于启动测试", "继电器", "测试接线款继电器和ACC", "LED灯珠/电磁铁", "光敏/霍尔测试", "12接线座", "可以断电,防拆测试", "5V充电短路保护", "功耗测试板", "长待机产品测试", "三色报警灯", "废弃"},
		"SPI 存储": {"SPI 总线", "外置Flash", "存放日志", "存放模板"},
	}
	labels := map[string]LabelOp{}
	for _, lb := range d.Labels {
		labels[lb.Text] = lb
	}
	for title, names := range members {
		lb := labels[title]
		var box ShapeOp
		for _, group := range groups {
			if pointInBox([2]float32{lb.X, lb.Y}, group, 0) {
				box = group
			}
		}
		for _, member := range names {
			label, ok := labels[member]
			if !ok || !pointInBox([2]float32{label.X, label.Y}, box, 0) || !pointInBox([2]float32{label.X + label.W, label.Y + label.H}, box, 0) {
				t.Fatalf("%q outside %q", member, title)
			}
		}
	}
	controller, ok := labels["主控"]
	if !ok {
		t.Fatal("missing controller")
	}
	for _, group := range groups {
		assertNoOverlap(t, []ShapeOp{group, {X: controller.X, Y: controller.Y, W: controller.W, H: controller.H}})
	}
	for _, path := range d.Paths {
		start, end := path.Points[0], path.Points[len(path.Points)-1]
		if start[0] >= end[0] {
			t.Fatalf("edge does not follow parent LR direction: %v", path.Points)
		}
		for _, group := range groups {
			if pointInBox(start, group, 0) || pointInBox(end, group, 0) {
				continue
			}
			for j := 1; j < len(path.Points); j++ {
				if segmentCutsRectInterior(path.Points[j-1], path.Points[j], group, 0) {
					t.Fatalf("edge %v crosses unrelated subgraph %+v", path.Points, group)
				}
			}
		}
	}
	// Branches leaving one node need separate elbows so they can be traced
	// through the dense IO and serial fan-outs in the zoomed preview.
	for _, node := range nodes {
		type elbow struct{ x, top, bottom float32 }
		var bends []elbow
		for _, path := range d.Paths {
			if !pointInBox(path.Points[0], node, 1) {
				continue
			}
			for i := 1; i < len(path.Points); i++ {
				a, b := path.Points[i-1], path.Points[i]
				if a[0] != b[0] {
					continue
				}
				bend := elbow{a[0], min(a[1], b[1]), max(a[1], b[1])}
				for _, prev := range bends {
					if abs32(bend.x-prev.x) < 2 && min(bend.bottom, prev.bottom)-max(bend.top, prev.top) > 4 {
						t.Fatalf("branches share a vertical run: %+v, %+v", prev, bend)
					}
				}
				bends = append(bends, bend)
			}
		}
	}
}

func TestFlowchartNestedSiblingFrames(t *testing.T) {
	const body = `
	Controller --> A & B & Outside
	subgraph Outer[Subsystems]
		subgraph First[First subsystem with a long title]
			A --> A1 & A2 & A3
			A3 --> FinalA
			A --> |shortcut| FinalA
		end
		subgraph Second[Second subsystem]
			B --> B1 & B2
			B2 --> FinalB
		end
	end
	Outside --> Other
	`
	for _, dir := range []string{"LR", "RL", "TD", "BT"} {
		t.Run(dir, func(t *testing.T) {
			d, err := ParseAndLayout("flowchart "+dir+"\n"+body, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertDiagramBounds(t, d)
			var frames []ShapeOp
			for _, s := range d.Shapes {
				if s.Role == RoleSubgraph {
					frames = append(frames, s)
				}
			}
			if len(frames) != 3 {
				t.Fatalf("got %d frames", len(frames))
			}
			outer := frames[0]
			assertNoOverlap(t, frames[1:])
			for _, b := range frames[1:] {
				if !pointInBox([2]float32{b.X, b.Y}, outer, 0) || !pointInBox([2]float32{b.X + b.W, b.Y + b.H}, outer, 0) {
					t.Fatalf("outer frame %+v excludes child %+v", outer, b)
				}
			}
			for _, lb := range d.Labels {
				if lb.Text == "Outside" || lb.Text == "Other" {
					assertNoOverlap(t, []ShapeOp{outer, {X: lb.X, Y: lb.Y, W: lb.W, H: lb.H}})
				}
			}
			assertNoLabelOverlap(t, d.Labels)
			assertNoPathCutsNonEndpointNodes(t, d)
		})
	}
}

func TestFlowchartSubgraphEdgesLR(t *testing.T) {
	src := `flowchart LR
	subgraph 1["a"]
		2["b"]
		3["c"]
		4["d"]
	end
	subgraph A["a"]
		B["b"]
		C["c"]
		D["d"]
	end
	subgraph AA["aa"]
		BB["bb"]
	end

	1 -- "test" --> A
	A -. "test" .-> AA`

	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	assertDiagramBounds(t, d)

	var groups, nodes []ShapeOp
	for _, s := range d.Shapes {
		switch s.Role {
		case RoleSubgraph:
			groups = append(groups, s)
		case RoleNode:
			nodes = append(nodes, s)
		}
	}
	if len(groups) != 3 || len(nodes) != 7 || len(d.Paths) != 2 {
		t.Fatalf("got %d subgraphs, %d nodes, %d paths; want 3, 7, 2", len(groups), len(nodes), len(d.Paths))
	}
	assertNoOverlap(t, groups)
	assertNoOverlap(t, nodes)
	assertNoLabelOverlap(t, d.Labels)
	assertNoEdgeLabelOverlapsNode(t, d)
	assertNoPathCutsNonEndpointNodes(t, d)

	for _, lb := range d.Labels {
		if lb.Role == RoleNode && (lb.Text == "1" || lb.Text == "A" || lb.Text == "AA") {
			t.Fatalf("unexpected standalone node label %q created for subgraph ID", lb.Text)
		}
	}

	slices.SortFunc(groups, func(a, b ShapeOp) int {
		return cmp.Compare(a.X, b.X)
	})
	g1, gA, gAA := groups[0], groups[1], groups[2]
	if g1.X+g1.W >= gA.X || gA.X+gA.W >= gAA.X {
		t.Fatalf("expected subgraphs ordered strictly left-to-right: g1=%+v gA=%+v gAA=%+v", g1, gA, gAA)
	}

	var solidEdge, dashedEdge PathOp
	for _, p := range d.Paths {
		switch p.Style {
		case EdgeSolid:
			solidEdge = p
		case EdgeDashed:
			dashedEdge = p
		}
	}
	if len(solidEdge.Points) < 2 || len(dashedEdge.Points) < 2 {
		t.Fatalf("expected both solid and dashed paths, got %+v", d.Paths)
	}
	if abs32(solidEdge.Points[0][0]-(g1.X+g1.W)) > 1 || abs32(solidEdge.Points[len(solidEdge.Points)-1][0]-gA.X) > 1 {
		t.Fatalf("solid edge endpoints %v do not attach to g1->gA borders (%+v -> %+v)", solidEdge.Points, g1, gA)
	}
	if abs32(dashedEdge.Points[0][0]-(gA.X+gA.W)) > 1 || abs32(dashedEdge.Points[len(dashedEdge.Points)-1][0]-gAA.X) > 1 {
		t.Fatalf("dashed edge endpoints %v do not attach to gA->gAA borders (%+v -> %+v)", dashedEdge.Points, gA, gAA)
	}

	var edgeLabels []LabelOp
	for _, lb := range d.Labels {
		if lb.Role == RoleEdgeLabel {
			edgeLabels = append(edgeLabels, lb)
			for _, g := range groups {
				if lb.X < g.X+g.W && g.X < lb.X+lb.W && lb.Y < g.Y+g.H && g.Y < lb.Y+lb.H {
					t.Fatalf("edge label %+v overlaps subgraph %+v", lb, g)
				}
			}
		}
	}
	if len(edgeLabels) != 2 {
		t.Fatalf("expected 2 edge labels, got %d", len(edgeLabels))
	}
}

func TestFlowchartSubgraphMixedAndMultiRankEdges(t *testing.T) {
	const body = `
	Start --> S1
	subgraph S1[First]
		A1 --> A2
	end
	subgraph S2[Second]
		B1
		B2
	end
	subgraph S3[Third]
		C1
	end
	S1 -- "step" --> S2
	S2 -. "next" .-> S3
	S1 -->|skip| S3
	S2 -.-> S1
	S3 --> Done`

	for _, dir := range []string{"LR", "RL", "TD", "BT"} {
		t.Run(dir, func(t *testing.T) {
			d, err := ParseAndLayout("flowchart "+dir+"\n"+body, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout %s failed: %v", dir, err)
			}
			assertDiagramBounds(t, d)

			var groups, nodes []ShapeOp
			for _, s := range d.Shapes {
				switch s.Role {
				case RoleSubgraph:
					groups = append(groups, s)
				case RoleNode:
					nodes = append(nodes, s)
				}
			}
			if len(groups) != 3 || len(nodes) != 7 || len(d.Paths) != 7 {
				t.Fatalf("%s: got %d subgraphs, %d nodes, %d paths; want 3, 7, 7", dir, len(groups), len(nodes), len(d.Paths))
			}
			assertNoOverlap(t, groups)
			assertNoOverlap(t, nodes)
			assertNoLabelOverlap(t, d.Labels)
			assertNoEdgeLabelOverlapsNode(t, d)
			assertNoPathCutsNonEndpointNodes(t, d)
		})
	}
}
