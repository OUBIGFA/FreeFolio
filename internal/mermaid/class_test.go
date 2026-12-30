package mermaid

import (
	"strings"
	"testing"
)

func TestClassDiagramNamespacesStereotypesRelationsAndSVG(t *testing.T) {
	src := `classDiagram
    title FreeFolio 文档引擎核心类图
    namespace Storage {
        class Vault {
            +string root
            +Read(path) []byte
            +Write(path, data) error
        }
        class DocStatus {
            <<enumeration>>
            Draft
            Saved
            Archived
        }
    }
    class Renderer {
        <<interface>>
        +Layout(src) Diagram
        +ExportSVG(d) string
    }
    class BaseDiagram {
        <<abstract>>
        #float32 width
        #float32 height
        +Bounds() Rect
    }
    class Document {
        +string ID
        -DocStatus status
        +Blocks []*Block
        +Apply(tx) error
    }
    class Block {
        +string Kind
        +[]Run Runs
    }
    Renderer <|.. BaseDiagram : implements
    Document *-- "1..*" Block : contains
    Document --> "1" DocStatus : state
    Vault ..> Document : loads
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout classDiagram failed: %v", err)
	}
	if d.Kind != "class" {
		t.Fatalf("Kind = %q, want class", d.Kind)
	}
	if len(d.Shapes) != 7 { // 1 namespace + 6 classes
		t.Fatalf("expected 7 shapes (1 namespace + 6 classes), got %d", len(d.Shapes))
	}
	if len(d.Paths) != 4 {
		t.Fatalf("expected 4 relationship paths, got %d", len(d.Paths))
	}

	wantLabels := []string{
		"FreeFolio 文档引擎核心类图",
		"namespace Storage",
		"«interface»",
		"«abstract»",
		"«enumeration»",
		"Renderer",
		"BaseDiagram",
		"Document",
		"Block",
		"implements",
		"contains",
		"1..*",
		"loads",
	}
	for _, want := range wantLabels {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected class diagram label %q", want)
		}
	}

	// Verify hover hit-testing resolves class cards (not namespace container).
	var docShape ShapeOp
	for _, s := range d.Shapes {
		if s.Role == RoleNode {
			docShape = s
			break
		}
	}
	if hit := d.FlowNodeAt(docShape.X+docShape.W/2, docShape.Y+docShape.H/2); hit <= 0 {
		t.Fatalf("FlowNodeAt failed to hit class card: %d", hit)
	}

	// Verify class cards do not overlap each other and stay inside diagram bounds.
	var nodeShapes []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == RoleNode {
			nodeShapes = append(nodeShapes, s)
		}
		if s.X < -0.5 || s.Y < -0.5 || s.X+s.W > d.W+0.5 || s.Y+s.H > d.H+0.5 {
			t.Fatalf("shape (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", s.X, s.Y, s.W, s.H, d.W, d.H)
		}
	}
	for i := 0; i < len(nodeShapes); i++ {
		a := nodeShapes[i]
		for j := i + 1; j < len(nodeShapes); j++ {
			b := nodeShapes[j]
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Fatalf("class cards %d and %d overlap: %+v vs %+v", i, j, a, b)
			}
		}
	}

	// Verify every DrawOp has Shape > 0 or Path > 0 so hover rendering never drops geometry.
	for i, op := range d.Ops {
		if op.Shape == 0 && op.Path == 0 {
			t.Fatalf("DrawOp %d has Shape=0 and Path=0 (would vanish during hover)", i)
		}
	}

	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", Card: "#FFFFFF", CardLine: "#DADDE2", Edge: "#8A919C",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}), "class")
	if !strings.Contains(svg, "BaseDiagram") || !strings.Contains(svg, `stroke-dasharray="4 3"`) {
		t.Fatalf("unexpected class SVG:\n%s", svg)
	}
}

func TestClassDiagramLRGenericsNoteSelfLoopAndErrors(t *testing.T) {
	src := `classDiagram-v2
    direction LR
    class Box~T~["Generic Box"] {
        +T value
        +Get() T
    }
    class Node
    Node : +int id
    <<service>> Node
    note for Node "Tree node"
    Box~T~ o-- Node : wraps
    Node --> Node : next
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout classDiagram-v2 failed: %v", err)
	}
	for _, want := range []string{"Generic Box", "«service»", "Tree node", "wraps", "next"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing label %q in %+v", want, d.Labels)
		}
	}

	// Error cases with accurate original line numbers.
	cases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{"empty", "classDiagram\n  title Empty\n", "no classes"},
		{"unclosed_class", "classDiagram\n  class A {\n    +int x\n", "line 2: unclosed class"},
		{"unclosed_ns", "classDiagram\n  namespace N {\n    class A\n", "line 2: unclosed namespace"},
		{"bad_line", "classDiagram\n\n%% comment\n  not a valid stmt\n", "line 4:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAndLayout(tc.src, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantSub)
			}
		})
	}
}

func TestClassDiagramDetourRoutingGenericsLongNameAndEmptyCard(t *testing.T) {
	// 1. High 1: LR and TB multi-rank edges must detour around intermediate cards; sync label must not hit Node.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "T1-2_LR",
			src: `classDiagram-v2
    direction LR
    class Box~T~["Generic Box"] {
        +T value
        +Get() T
    }
    class Node {
        <<service>>
        +int id
        +Next() Node
    }
    class API
    note for Node "自环与泛型节点"
    Box~T~ o-- Node : wraps
    Node --> Node : next
    Node ()-- API : exposes
    Box~T~ <--> API : sync
`,
		},
		{
			name: "T1-6_TB",
			src: `classDiagram
    Animal <|-- Duck : 继承
    Duck *-- Egg : 产
    Egg *-- Shell : 包含
    Animal --> Shell : 隔两层引用
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseAndLayout(tc.src, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout failed: %v", err)
			}
			assertNoEdgeCrossesUnrelatedCards(t, d)
			// Verify no edge label overlaps any node card.
			for _, lb := range d.Labels {
				if lb.Path == 0 {
					continue
				}
				for si, s := range d.Shapes {
					if s.Role != RoleNode {
						continue
					}
					if lb.X < s.X+s.W && lb.X+lb.W > s.X && lb.Y < s.Y+s.H && lb.Y+lb.H > s.Y {
						t.Errorf("edge label %q overlaps node shape %d: label=(%.1f,%.1f %.1fx%.1f) shape=(%.1f,%.1f %.1fx%.1f)",
							lb.Text, si+1, lb.X, lb.Y, lb.W, lb.H, s.X, s.Y, s.W, s.H)
					}
				}
			}
			// Verify all shapes and labels stay inside diagram bounds.
			for _, lb := range d.Labels {
				if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
					t.Errorf("label %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
				}
			}
		})
	}

	// 2. Med 1 + Med 2: Generic class declaration merges with bare-name member attachment,
	//    and nested generics format as List<List<int>>.
	srcGen := `classDiagram
    class Square~Shape~ {
        int id
    }
    Square : +getMessages() List~string~
    Square : +getDistanceMatrix() List~List~int~~
`
	dg, err := ParseAndLayout(srcGen, nil)
	if err != nil {
		t.Fatalf("generic merge failed: %v", err)
	}
	nodeCount := 0
	for _, s := range dg.Shapes {
		if s.Role == RoleNode {
			nodeCount++
		}
	}
	if nodeCount != 1 {
		t.Fatalf("expected Square~Shape~ and Square to merge into 1 class card, got %d", nodeCount)
	}
	foundTitle, foundNested := false, false
	for _, lb := range dg.Labels {
		if lb.Text == "Square<Shape>" {
			foundTitle = true
		}
		if strings.Contains(lb.Text, "List<List<int>>") {
			foundNested = true
		}
	}
	if !foundTitle || !foundNested {
		t.Fatalf("generic formatting mismatch: foundTitle=%v foundNested=%v labels=%+v", foundTitle, foundNested, dg.Labels)
	}

	// 3. Med 5: Very long class name wraps inside card width instead of overflowing.
	srcLong := `classDiagram
    class AbstractWorkspaceSynchronizationCoordinatorFactoryBean {
        +Create() Coordinator
    }
`
	dl, err := ParseAndLayout(srcLong, nil)
	if err != nil {
		t.Fatalf("long class name failed: %v", err)
	}
	card := dl.Shapes[0]
	for _, lb := range dl.Labels {
		if strings.Contains(lb.Text, "AbstractWorkspace") {
			if !strings.Contains(lb.Text, "\n") {
				t.Fatalf("expected very long class name to wrap, got single line %q", lb.Text)
			}
			tw, _ := defaultMeasure(lb.Text, lb.Size, lb.Bold)
			if tw > card.W-12 {
				t.Fatalf("wrapped class name width %.1f overflows card width %.1f", tw, card.W)
			}
		}
	}

	// 4. Low 1: Empty class card header fills full card height (no white bottom strip).
	de, err := ParseAndLayout("classDiagram\n  class API\n", nil)
	if err != nil {
		t.Fatalf("empty class failed: %v", err)
	}
	cardH := de.Shapes[0].H
	var maxHeaderY float32
	for _, op := range de.Ops {
		if op.Fill.Kind == InkToneFill {
			for _, v := range op.Verbs {
				if v.Op == 'M' || v.Op == 'L' {
					maxHeaderY = max(maxHeaderY, v.P[0][1])
				} else if v.Op == 'C' {
					maxHeaderY = max(maxHeaderY, v.P[2][1])
				}
			}
		}
	}
	if gap := (de.Shapes[0].Y + cardH) - maxHeaderY; gap > 1.5 {
		t.Fatalf("empty class header stops %.1fpx short of card bottom", gap)
	}
}

func TestClassDiagramUnicodeGenericsMultiSelfLoopAndCamelWrap(t *testing.T) {
	// Med 1: Unicode and Go symbol generic arguments convert to angle brackets.
	srcGen := `classDiagram
    class Repo~文档~ {
        +List~文档~ items
        +Channel~[]byte~ out
        +List~*Block~ refs
        +List~List~文档~~ nested
        +Convert(in Map~K, V~) List~string~[]
    }
`
	dg, err := ParseAndLayout(srcGen, nil)
	if err != nil {
		t.Fatalf("unicode generic failed: %v", err)
	}
	wantSubstrs := []string{
		"Repo<文档>",
		"List<文档>",
		"Channel<[]byte>",
		"List<*Block>",
		"List<List<文档>>",
		"Convert(in Map<K, V>) List<string>[]",
	}
	for _, want := range wantSubstrs {
		found := false
		for _, lb := range dg.Labels {
			if strings.Contains(lb.Text, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected generic label %q in %+v", want, dg.Labels)
		}
	}
	for _, lb := range dg.Labels {
		if strings.ContainsRune(lb.Text, '~') {
			t.Errorf("unexpected unconverted tilde in label %q", lb.Text)
		}
	}

	// Med 2: Multiple self-loops on the same vertical class card must not overlap labels.
	srcSelf := `classDiagram
    Node --> Node : next
    Node --> Node : parent
    Node --> Node : retry
`
	ds, err := ParseAndLayout(srcSelf, nil)
	if err != nil {
		t.Fatalf("multi self-loop failed: %v", err)
	}
	var selfLabels []LabelOp
	for _, lb := range ds.Labels {
		if lb.Path > 0 {
			selfLabels = append(selfLabels, lb)
		}
	}
	if len(selfLabels) != 3 {
		t.Fatalf("expected 3 self-loop labels, got %d", len(selfLabels))
	}
	for i := 0; i < len(selfLabels); i++ {
		for j := i + 1; j < len(selfLabels); j++ {
			a, b := selfLabels[i], selfLabels[j]
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Errorf("self-loop labels overlap: %q (%.1f,%.1f %.1fx%.1f) vs %q (%.1f,%.1f %.1fx%.1f)",
					a.Text, a.X, a.Y, a.W, a.H, b.Text, b.X, b.Y, b.W, b.H)
			}
		}
	}

	// Low 4: Long CamelCase class name breaks at word boundaries, not mid-word ("Synchroniz" / "ation").
	srcCamel := `classDiagram
    class AbstractWorkspaceSynchronizationCoordinatorFactoryBean {
        +Create() Coordinator
    }
`
	dc, err := ParseAndLayout(srcCamel, nil)
	if err != nil {
		t.Fatalf("camel wrap failed: %v", err)
	}
	for _, lb := range dc.Labels {
		if strings.Contains(lb.Text, "AbstractWorkspace") {
			if strings.Contains(lb.Text, "Synchroniz\n") || !strings.Contains(lb.Text, "Synchronization") {
				t.Errorf("expected CamelCase word-boundary wrap keeping Synchronization intact, got %q", lb.Text)
			}
		}
	}
}

// assertNoEdgeCrossesUnrelatedCards samples every edge path op and fails if any
// interior curve/line segment passes through an unrelated node card.
func assertNoEdgeCrossesUnrelatedCards(t *testing.T, d Diagram) {
	t.Helper()
	for _, op := range d.Ops {
		if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
			continue
		}
		p := d.Paths[op.Path-1]
		if p.From == p.To {
			continue
		}
		var pts [][2]float32
		var cur [2]float32
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				cur = v.P[0]
				pts = append(pts, cur)
			case 'L':
				next := v.P[0]
				for s := 1; s <= 12; s++ {
					u := float32(s) / 12
					pts = append(pts, [2]float32{cur[0] + (next[0]-cur[0])*u, cur[1] + (next[1]-cur[1])*u})
				}
				cur = next
			case 'C':
				p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
				for s := 1; s <= 12; s++ {
					pts = append(pts, evalCubicPt(p0, p1, p2, p3, float32(s)/12))
				}
				cur = p3
			}
		}
		// Skip first and last few samples right at source/target borders.
		if len(pts) <= 6 {
			continue
		}
		for _, pt := range pts[2 : len(pts)-2] {
			for si, s := range d.Shapes {
				if s.Role != RoleNode || si+1 == p.From || si+1 == p.To {
					continue
				}
				if pt[0] > s.X+1 && pt[0] < s.X+s.W-1 && pt[1] > s.Y+1 && pt[1] < s.Y+s.H-1 {
					t.Errorf("edge path %d (%d->%d) passes through unrelated node %d at (%.1f,%.1f), card=(%.1f,%.1f %.1fx%.1f)",
						op.Path, p.From, p.To, si+1, pt[0], pt[1], s.X, s.Y, s.W, s.H)
					return
				}
			}
		}
	}
}

func TestClassDiagramBraceTypesAllmanAndIssue606SelfLoops(t *testing.T) {
	// 1. Go inline brace types (`interface{}`, `struct{}`) and Allman next-line `{`.
	srcGo := `classDiagram
    namespace runtime
    {
        class Cache
        {
            +items map[string]interface{}
            +done chan struct{}
            +Empty() interface{}
        }
        class InlineBox { +payload struct{}; +Reset() }
    }
    Cache --> InlineBox
`
	dGo, err := ParseAndLayout(srcGo, nil)
	if err != nil {
		t.Fatalf("brace types / Allman braces failed: %v", err)
	}
	var sawIface, sawStruct, sawEmpty, sawReset bool
	for _, lb := range dGo.Labels {
		if strings.Contains(lb.Text, "map[string]interface{}") {
			sawIface = true
		}
		if strings.Contains(lb.Text, "chan struct{}") {
			sawStruct = true
		}
		if strings.Contains(lb.Text, "Empty() interface{}") {
			sawEmpty = true
		}
		if strings.Contains(lb.Text, "Reset()") {
			sawReset = true
		}
	}
	if !sawIface || !sawStruct || !sawEmpty || !sawReset {
		t.Fatalf("missing Go brace members: iface=%v struct=%v empty=%v reset=%v", sawIface, sawStruct, sawEmpty, sawReset)
	}

	// 2. Issue #606 Case 1: 3+ self-loops on a node beside a sibling card must not overlap the sibling card.
	for _, dirLine := range []string{"", "direction LR"} {
		src1 := "classDiagram\n    " + dirLine + `
    App --> Cache : 读缓存
    App --> Worker : 派发
    Cache --> Cache : 重试
    Cache --> Cache : 心跳
    Cache --> Cache : 清理过期缓存
`
		d1, err := ParseAndLayout(src1, nil)
		if err != nil {
			t.Fatalf("case 1 (%s) failed: %v", dirLine, err)
		}
		for _, op := range d1.Ops {
			if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
				continue
			}
			p := d1.Paths[op.Path-1]
			var cur [2]float32
			for _, v := range op.Verbs {
				switch v.Op {
				case 'M':
					cur = v.P[0]
				case 'C':
					p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
					for s := 1; s < 32; s++ {
						pt := evalCubicPt(p0, p1, p2, p3, float32(s)/32)
						for si, sh := range d1.Shapes {
							if sh.Role != RoleNode || si+1 == p.From || si+1 == p.To {
								continue
							}
							if pt[0] >= sh.X-2 && pt[0] <= sh.X+sh.W+2 && pt[1] >= sh.Y-2 && pt[1] <= sh.Y+sh.H+2 {
								t.Fatalf("case 1 (%s): path %d overlaps sibling card %d at (%.1f,%.1f), card=(%.1f,%.1f %.1fx%.1f)",
									dirLine, op.Path, si+1, pt[0], pt[1], sh.X, sh.Y, sh.W, sh.H)
							}
						}
					}
					cur = p3
				}
			}
		}
		for _, lb := range d1.Labels {
			if lb.Path == 0 {
				continue
			}
			for si, sh := range d1.Shapes {
				if sh.Role != RoleNode {
					continue
				}
				if lb.X < sh.X+sh.W && lb.X+lb.W > sh.X && lb.Y < sh.Y+sh.H && lb.Y+lb.H > sh.Y {
					t.Fatalf("case 1 (%s): edge label %q overlaps node card %d", dirLine, lb.Text, si+1)
				}
			}
		}
	}

	// 3. Issue #606 Case 2: Horizontal 3+ self-loops with long inner label must not clip outer Bezier arcs.
	src2 := `classDiagram
    direction LR
    class Node {
        +int id
    }
    Node --> Node : 下一个节点引用
    Node --> Node : 父节点引用
    Node --> Node : 失败后重试
    Node --> Node : 回收站恢复
`
	d2, err := ParseAndLayout(src2, nil)
	if err != nil {
		t.Fatalf("case 2 failed: %v", err)
	}
	for _, op := range d2.Ops {
		if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
			continue
		}
		var cur [2]float32
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				cur = v.P[0]
			case 'C':
				p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
				for s := 1; s < 64; s++ {
					pt := evalCubicPt(p0, p1, p2, p3, float32(s)/64)
					for _, lb := range d2.Labels {
						if lb.Path == 0 || lb.Path == op.Path {
							continue
						}
						// Include pill backdrop padding around inner label.
						if pt[0] > lb.X-3 && pt[0] < lb.X+lb.W+3 && pt[1] > lb.Y-2 && pt[1] < lb.Y+lb.H+2 {
							t.Fatalf("case 2: outer self-loop path %d clipped by inner label pill %q at (%.1f,%.1f), pill=(%.1f,%.1f %.1fx%.1f)",
								op.Path, lb.Text, pt[0], pt[1], lb.X, lb.Y, lb.W, lb.H)
						}
					}
				}
				cur = p3
			}
		}
	}

	// 4. Issue #606 Case 3: Self-loop cardinality labels ("1", "0..*") must render without overlapping card or label.
	for _, dirLine := range []string{"", "direction LR"} {
		src3 := "classDiagram\n    " + dirLine + `
    class Node {
        +int id
    }
    Node "1" --> "0..*" Node : children
`
		d3, err := ParseAndLayout(src3, nil)
		if err != nil {
			t.Fatalf("case 3 (%s) failed: %v", dirLine, err)
		}
		found := map[string]LabelOp{}
		for _, lb := range d3.Labels {
			if lb.Path > 0 {
				found[lb.Text] = lb
				if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d3.W+0.5 || lb.Y+lb.H > d3.H+0.5 {
					t.Errorf("case 3 (%s): label %q overflows diagram %.1fx%.1f", dirLine, lb.Text, d3.W, d3.H)
				}
				for _, sh := range d3.Shapes {
					if sh.Role == RoleNode && lb.X < sh.X+sh.W && lb.X+lb.W > sh.X && lb.Y < sh.Y+sh.H && lb.Y+lb.H > sh.Y {
						t.Errorf("case 3 (%s): self-loop label %q overlaps node card", dirLine, lb.Text)
					}
				}
			}
		}
		for _, want := range []string{"1", "0..*", "children"} {
			if _, ok := found[want]; !ok {
				t.Fatalf("case 3 (%s): missing self-loop label %q, got %v", dirLine, want, found)
			}
		}
		keys := []string{"1", "0..*", "children"}
		for i := 0; i < len(keys); i++ {
			for j := i + 1; j < len(keys); j++ {
				a, b := found[keys[i]], found[keys[j]]
				if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
					t.Errorf("case 3 (%s): self-loop labels %q and %q overlap", dirLine, a.Text, b.Text)
				}
			}
		}
	}
}
