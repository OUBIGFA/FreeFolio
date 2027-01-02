package mermaid

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// A layered architecture diagram, the kind that used to be scaled down until
// its text was unreadable.
const layeredFlow = `graph TB
  subgraph S0["Clients"]
    WEB["Web app / Mobile app / Partner integrations"]
  end
  subgraph S1["1. Business platform"]
    CORE["core-platform<br/>gateway(8064) / record(8060) / system(8061)<br/>search(8062) / process(8063) / open(8065)"]
  end
  subgraph S2["2. Capability layer"]
    CAP["capability-integration (8086)<br/>Data processing / model scheduling / open API"]
    RAG["retrieval-service<br/>Recall / writing assistant / proofreading"]
  end
  subgraph S3["3. Applications"]
    APP["language-application<br/>Compare documents (8805) + answers (8810)"]
    DRAFT["draft-service<br/>Stage one: writing gateway<br/>Stage two: algorithm scheduling"]
  end
  subgraph S4["4. Models"]
    ADAPTER["model-adapter<br/>embedding(5377) / reranker(5277)"]
    ALGO["algorithm-service<br/>vector (8800/8801) / splitter / online (8816)"]
  end
  subgraph S5["5. Infrastructure"]
    PLUGIN["plugins<br/>config(8848) / convert(8091) / ocr(8090)"]
    STORE["storage<br/>Search / cache / queue / objects / SQL"]
  end
  WEB --> CORE
  WEB --> CAP
  WEB --> PLUGIN
  CORE --> CAP
  CORE --> PLUGIN
  CAP --> RAG
  CAP --> APP
  APP --> CAP
  CAP --> DRAFT
  CAP --> ALGO
  RAG --> CORE
  RAG --> DRAFT
  RAG --> ADAPTER
  RAG --> ALGO
  APP --> DRAFT
  APP --> ALGO
  DRAFT --> ADAPTER
  DRAFT --> ALGO
  CORE -.->|config| PLUGIN
  CORE -.->|data| STORE
  CAP -.->|config| PLUGIN
  CAP -.->|data| STORE
  APP -.->|cache| STORE
  RAG -.->|data| STORE`

func layoutFlow(t testing.TB, src string) Diagram {
	t.Helper()
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return d
}

func shapesOf(d Diagram, role Role) []ShapeOp {
	var out []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == role {
			out = append(out, s)
		}
	}
	return out
}

func assertFlowchartReadable(t *testing.T, d Diagram) {
	t.Helper()
	assertDiagramBounds(t, d)
	assertNoOverlap(t, shapesOf(d, RoleNode))
	assertNoLabelOverlap(t, d.Labels)
	assertNoPathCutsNonEndpointNodes(t, d)
	assertNoEdgeLabelOverlapsNode(t, d)
}

func TestFlowchartLayeredDiagramFitsThePage(t *testing.T) {
	d := layoutFlow(t, layeredFlow)
	assertFlowchartReadable(t, d)
	assertNoOverlap(t, shapesOf(d, RoleSubgraph))
	if d.W > flowTargetW {
		t.Fatalf("diagram is %.0f wide, want at most %.0f", d.W, flowTargetW)
	}
	// Edges keep clear of the titles of subgraphs they pass.
	for _, lb := range d.Labels {
		if lb.Role != RoleSubgraph {
			continue
		}
		box := ShapeOp{X: lb.X, Y: lb.Y, W: lb.W, H: lb.H}
		for _, p := range d.Paths {
			for i := 1; i < len(p.Points); i++ {
				if segmentCutsRectInterior(p.Points[i-1], p.Points[i], box, 0) {
					t.Errorf("an edge crosses the title %q", lb.Text)
				}
			}
		}
	}
}

func TestHorizontalFlowUsesSpacingBeforeShrinkingLabels(t *testing.T) {
	for _, dir := range []string{"LR", "RL"} {
		d := layoutFlow(t, "flowchart "+dir+"\n"+
			"A[提交入库申请] --> B[检查物料信息] --> C[确定入库数量] --> D[分配存放位置] --> E[登记库存变化] --> F[通知申请人员]")
		assertFlowchartReadable(t, d)
		if d.W > flowTargetW {
			t.Errorf("%s diagram requires shrinking to fit: width %g", dir, d.W)
		}
		for _, label := range d.Labels {
			if strings.Contains(label.Text, "\n") || label.Size != flowTitleSize {
				t.Errorf("short node label was wrapped or resized: %+v", label)
			}
		}
	}
}

func TestFlowchartWrapsLongNodeText(t *testing.T) {
	long := strings.Repeat("schedule the retraining job and ", 8)
	d := layoutFlow(t, "flowchart LR\n  A[Title<br/>"+long+"] --> B[Next] --> C[Last]")
	assertFlowchartReadable(t, d)
	if d.W > flowTargetW {
		t.Fatalf("diagram is %.0f wide", d.W)
	}
	var parts []string
	for _, lb := range d.Labels {
		if lb.Shape == 1 {
			parts = append(parts, lb.Text)
		}
	}
	if len(parts) < 2 || parts[0] != "Title" {
		t.Fatalf("the title and details should be separate labels: %q", parts)
	}
	got := strings.Join(strings.Fields(strings.Join(parts[1:], " ")), " ")
	if got != strings.TrimSpace(long) {
		t.Fatalf("wrapping changed the text: %q", got)
	}
}

func TestFlowchartMergesPlainEdgesAndPairs(t *testing.T) {
	d := layoutFlow(t, "flowchart TB\n  A --> Z\n  B --> Z\n  C --> Z\n  C -->|named| Z")
	ends := map[[2]float32]int{}
	for _, p := range d.Paths[:3] {
		ends[p.Points[len(p.Points)-1]]++
	}
	if len(ends) == 3 {
		t.Errorf("edges to one target should share an end: %v", ends)
	}
	named := d.Paths[3].Points
	if ends[named[len(named)-1]] > 0 {
		t.Errorf("a labelled edge needs its own end")
	}

	d = layoutFlow(t, "flowchart LR\n  A --> B\n  B --> A")
	if len(d.Paths) != 1 || d.Paths[0].StartMarker != MarkerArrow || d.Paths[0].EndMarker != MarkerArrow {
		t.Errorf("a pair of opposite edges should become one: %+v", d.Paths)
	}
}

func TestFlowchartTones(t *testing.T) {
	d := layoutFlow(t, "flowchart LR\n  Q{Ok?} --> A\n  subgraph One\n    subgraph Inner\n      A\n    end\n  end\n  subgraph Two\n    B\n  end\n  A --> B")
	tone := map[string]uint8{}
	for _, lb := range d.Labels {
		if lb.Role == RoleSubgraph {
			tone[lb.Text] = lb.Ink.Tone
		}
	}
	if tone["One"] != 1 || tone["Inner"] != 1 || tone["Two"] != 2 {
		t.Errorf("top-level subgraphs take tones in order, and share them with nested ones: %v", tone)
	}
	for _, op := range d.Ops {
		if op.Shape == 0 || d.Shapes[op.Shape-1].Kind != ShapeDiamond {
			continue
		}
		if op.Fill != (Ink{InkToneFill, toneOrange}) {
			t.Errorf("a loose decision should be tinted: %+v", op.Fill)
		}
	}
}

// Cards outside subgraphs are colored by branch, with tones nothing else has.
func TestFlowchartLooseCardsTakeATonePerBranch(t *testing.T) {
	fills := func(src string) map[string]Ink {
		d := layoutFlow(t, src)
		out := map[string]Ink{}
		for _, lb := range d.Labels {
			for _, op := range d.Ops {
				if lb.Role == RoleNode && op.Shape == lb.Shape && op.Fill.Kind != InkNone {
					out[lb.Text] = op.Fill
				}
			}
		}
		return out
	}
	tone := func(tone uint8) Ink { return Ink{InkToneFill, tone} }
	card := Ink{Kind: InkCard}
	for _, tc := range []struct {
		name, src string
		want      map[string]Ink
	}{
		{"one for each branch", "flowchart LR\n  A --> H\n  B --> H\n  H --> C\n  H --> D\n  C --> E\n  E --> F\n  E --> G",
			map[string]Ink{"A": tone(toneBlue), "B": tone(toneBlue), "H": tone(toneBlue), "C": tone(tonePurple), "D": tone(toneGreen),
				"E": tone(tonePurple), "F": tone(tonePurple), "G": tone(tonePurple)}},
		{"the trunk's where branches join", "flowchart TB\n  A --> B\n  A --> C\n  B --> D\n  C --> D\n  D --> E\n  D --> F\n  F --> A",
			map[string]Ink{"A": tone(toneBlue), "B": tone(tonePurple), "C": tone(toneGreen), "D": tone(toneBlue), "E": tone(toneOrange), "F": tone(toneTeal)}},
		{"one for each rank without branches", "flowchart LR\n  A --> C\n  B --> C\n  C --> D",
			map[string]Ink{"A": tone(toneBlue), "B": tone(toneBlue), "C": tone(tonePurple), "D": tone(toneGreen)}},
		{"not that of a subgraph", "flowchart TB\n  A --> G\n  subgraph S\n    G\n    H\n  end\n  G --> B\n  H --> C",
			map[string]Ink{"A": tone(tonePurple), "G": card, "H": card, "C": tone(toneGreen), "B": tone(toneOrange)}},
		{"not those of other shapes", "flowchart TB\n  S([Start]) --> A\n  A --> Q{Ok?}\n  Q --> B\n  Q --> C\n  B --> E([End])\n  C --> E",
			map[string]Ink{"Start": tone(toneBlue), "A": tone(tonePurple), "Ok?": tone(toneOrange), "B": tone(toneTeal), "C": tone(tonePink), "End": tone(toneGreen)}},
	} {
		got := fills(tc.src)
		for text, want := range tc.want {
			if got[text] != want {
				t.Errorf("%s: %q is filled with %+v, want %+v", tc.name, text, got[text], want)
			}
		}
	}
}

// Seven branches and the trunk all look different.
func TestFlowchartManyBranchesDiffer(t *testing.T) {
	src := "flowchart LR"
	for i := range 7 {
		src += fmt.Sprintf("\n  Hub --> N%d", i)
	}
	d := layoutFlow(t, src)
	seen := map[Ink]bool{}
	for _, op := range d.Ops {
		if op.Shape > 0 {
			seen[op.Fill] = true
		}
	}
	if len(seen) != 8 {
		t.Errorf("8 cards have %d colors: %v", len(seen), seen)
	}
}

// When a diagram has more branches than non-trunk tones, wrapping skips the
// trunk's tone so a branch never looks like the trunk.
func TestFlowchartWrappedBranchesKeepDistinctFromTrunk(t *testing.T) {
	fillByText := func(d Diagram) map[string]Ink {
		out := map[string]Ink{}
		for _, lb := range d.Labels {
			for _, op := range d.Ops {
				if lb.Role == RoleNode && op.Shape == lb.Shape && op.Fill.Kind != InkNone {
					out[lb.Text] = op.Fill
				}
			}
		}
		return out
	}

	// 10 branches off one trunk node: none of N0..N9 may take Hub's tone.
	src := "flowchart LR"
	for i := range 10 {
		src += fmt.Sprintf("\n  Hub --> N%d", i)
	}
	fills := fillByText(layoutFlow(t, src))
	trunk := fills["Hub"]
	if trunk.Kind != InkToneFill {
		t.Fatalf("Hub fill = %+v, want tinted tone", trunk)
	}
	for i := range 10 {
		name := fmt.Sprintf("N%d", i)
		if fills[name] == trunk {
			t.Errorf("branch %s wrapped onto trunk fill %+v", name, trunk)
		}
	}

	// Multi-stage graph where a second fork's branch (DeepSeek) is the 8th branch:
	// DeepSeek must not share the trunk tone of plss-nlp-draft / nlp-cap.
	arch := `flowchart LR
  FE[前端 / 业务系统] --> CAP[nlp-cap<br/>业务能力 + 模型调度]
  CAP -->|写作、总结、润色、排版等| DRAFT[plss-nlp-draft<br/>prompt + /chat 接口]
  CAP -->|问答、以文搜文| APP[plss-nlp-application<br/>问答、联网搜索、以文搜文、查重]
  CAP -->|文档入库| OFFLINE[plss-algorithm 离线算法服务]
  CAP -->|检索词转向量、检索结果重排| ONLINE[plss-algorithm 在线算法服务]
  CAP -->|生成内容| LLM[百度、阿里的大模型]
  CAP -->|文档任务| SPECIAL[单独部署的专用模型<br/>知识提取、元数据提取、智能分件等]
  CAP -->|校对、审核| AUDIT[校对和审核服务<br/>黑马校对、金山内容审核]
  CAP -->|文件处理| TOOLS[文档工具<br/>格式转换、OCR]
  APP -->|生成回答| DRAFT
  APP -->|向量化、重排、意图识别| ONLINE
  DRAFT --> ADAPTER[plss-model-adapter<br/>青丘推理镜像]
  DRAFT --> DS[DeepSeek]`
	archFills := fillByText(layoutFlow(t, arch))
	if archFills["DeepSeek"] == archFills["plss-nlp-draft"] {
		t.Errorf("DeepSeek (%+v) should not match trunk plss-nlp-draft (%+v)", archFills["DeepSeek"], archFills["plss-nlp-draft"])
	}
	if archFills["DeepSeek"] == archFills["plss-model-adapter"] {
		t.Errorf("DeepSeek (%+v) should not match sibling branch plss-model-adapter (%+v)", archFills["DeepSeek"], archFills["plss-model-adapter"])
	}
}

// Lines that cross must not read as a junction: the horizontal one is open
// there, and every line is open under its label.
func TestFlowchartEdgeGaps(t *testing.T) {
	d := Diagram{
		Paths: []PathOp{
			{Points: [][2]float32{{0, 50}, {100, 50}}},
			{Points: [][2]float32{{40, 0}, {40, 100}}},
		},
		Labels: []LabelOp{{Role: RoleEdgeLabel, X: 70, Y: 44, W: 10, H: 12, Path: 1}},
	}
	gaps := flowEdgeGaps(&d, []int32{0, 1})
	if len(gaps[0]) != 2 || len(gaps[1]) != 0 {
		t.Fatalf("gaps = %v", gaps)
	}
	covers := func(at float32) bool {
		return slices.ContainsFunc(gaps[0], func(g [2]float32) bool { return g[0] <= at && at <= g[1] })
	}
	if !covers(40) || !covers(75) || covers(55) {
		t.Fatalf("gaps = %v", gaps[0])
	}
	if gaps := flowEdgeGaps(&d, []int32{0, 0}); len(gaps[0]) != 1 {
		t.Fatalf("merging lines should stay joined: %v", gaps)
	}
}

func randomFlow(seed uint64, dir string, nodes int) string {
	r := rand.New(rand.NewPCG(seed, 7))
	var b strings.Builder
	fmt.Fprintf(&b, "flowchart %s\n", dir)
	shapes := []string{"[%s]", "(%s)", "([%s])", "{%s}", "[(%s)]", "{{%s}}", "[/%s/]", "((%s))", "[[%s]]"}
	groups := r.IntN(4)
	for g := range groups {
		fmt.Fprintf(&b, "  subgraph G%d[Group number %d]\n", g, g)
		for i := g; i < nodes; i += groups + 1 {
			fmt.Fprintf(&b, "    N%d\n", i)
		}
		b.WriteString("  end\n")
	}
	for i := range nodes {
		label := fmt.Sprintf("Step %d", i)
		if r.IntN(3) == 0 {
			label += "<br/>with some more detail"
		}
		fmt.Fprintf(&b, "  N%d"+shapes[r.IntN(len(shapes))]+"\n", i, label)
	}
	for i := 1; i < nodes; i++ {
		link := []string{"-->", "-.->", "==>", "-->|label|", "---"}[r.IntN(5)]
		fmt.Fprintf(&b, "  N%d %s N%d\n", r.IntN(i), link, i)
		if r.IntN(4) == 0 {
			fmt.Fprintf(&b, "  N%d --> N%d\n", r.IntN(nodes), r.IntN(nodes))
		}
	}
	return b.String()
}

func TestFlowchartRandomLayoutsStayReadable(t *testing.T) {
	for _, dir := range []string{"TB", "BT", "LR", "RL"} {
		for seed := range uint64(40) {
			src := randomFlow(seed, dir, 4+int(seed)%12)
			t.Run(fmt.Sprintf("%s/%d", dir, seed), func(t *testing.T) {
				d := layoutFlow(t, src)
				assertDiagramBounds(t, d)
				assertNoOverlap(t, shapesOf(d, RoleNode))
				assertNoPathCutsNonEndpointNodes(t, d)
				if t.Failed() {
					t.Log(src)
				}
				for _, p := range d.Paths {
					for i := 1; i < len(p.Points); i++ {
						if a, b := p.Points[i-1], p.Points[i]; abs32(a[0]-b[0]) > 0.5 && abs32(a[1]-b[1]) > 0.5 {
							t.Fatalf("edge %v has a slanted piece\n%s", p.Points, src)
						}
					}
				}
			})
		}
	}
}

func TestFlowchartParallelLabeledEdgesDoNotOverlap(t *testing.T) {
	// Architecture graph matching user's diagram: CAP fans out to APP, OFFLINE,
	// ONLINE, etc., and APP also connects to DRAFT and ONLINE with long labels.
	archLR1 := `flowchart LR
  FE[前端 / 业务系统] --> CAP[nlp-cap<br/>业务能力 + 模型调度]
  CAP -->|写作、总结、润色、排版等| DRAFT[plss-nlp-draft<br/>prompt + /chat 接口]
  CAP -->|问答、以文搜文| APP[plss-nlp-application<br/>问答、联网搜索、以文搜文、查重]
  CAP -->|文档入库| OFFLINE[plss-algorithm 离线算法服务]
  CAP -->|检索词转向量、检索结果重排| ONLINE[plss-algorithm 在线算法服务]
  CAP -->|生成内容| LLM[百度、阿里的大模型]
  CAP -->|文档任务| SPECIAL[单独部署的专用模型<br/>知识提取、元数据提取、智能分件等]
  CAP -->|校对、审核| AUDIT[校对和审核服务<br/>黑马校对、金山内容审核]
  CAP -->|文件处理| TOOLS[文档工具<br/>格式转换、OCR]
  APP -->|生成回答| DRAFT
  APP -->|向量化、重排、意图识别| ONLINE
  DRAFT --> ADAPTER[plss-model-adapter<br/>青丘推理镜像]
  DRAFT --> DS[DeepSeek]`

	// Same graph with APP's edges declared before CAP --> ONLINE.
	archLR2 := `flowchart LR
  FE[前端 / 业务系统] --> CAP[nlp-cap<br/>业务能力 + 模型调度]
  CAP -->|写作、总结、润色、排版等| DRAFT[plss-nlp-draft<br/>prompt + /chat 接口]
  CAP -->|问答、以文搜文| APP[plss-nlp-application<br/>问答、联网搜索、以文搜文、查重]
  APP -->|生成回答| DRAFT
  APP -->|向量化、重排、意图识别| ONLINE[plss-algorithm 在线算法服务]
  CAP -->|文档入库| OFFLINE[plss-algorithm 离线算法服务]
  CAP -->|检索词转向量、检索结果重排| ONLINE
  CAP -->|生成内容| LLM[百度、阿里的大模型]
  CAP -->|文档任务| SPECIAL[单独部署的专用模型<br/>知识提取、元数据提取、智能分件等]
  CAP -->|校对、审核| AUDIT[校对和审核服务<br/>黑马校对、金山内容审核]
  CAP -->|文件处理| TOOLS[文档工具<br/>格式转换、OCR]
  DRAFT --> ADAPTER[plss-model-adapter<br/>青丘推理镜像]
  DRAFT --> DS[DeepSeek]`

	// Minimal parallel horizontal edges entering one single-line target node.
	parallelLR := `flowchart LR
  A[Gateway<br/>line1] -->|long label alpha one two| C[Target]
  A -->|direct| B[Middle<br/>line1<br/>line2]
  B -->|long label beta three four| C
  A -->|lower| D[Below]`

	// Minimal parallel vertical edges in TB entering one narrow target node.
	parallelTB := `flowchart TB
  A[Gateway] -->|long label alpha| C[Target]
  A -->|direct| B[Middle]
  B -->|long label beta| C
  A -->|side| D[Beside]`

	// Two parallel horizontal edges between the same two nodes (e.g. different labels).
	multiEdgeLR := `flowchart LR
  A[Source] -->|first long label| B[Target]
  A -->|second long label| B`

	multiEdgeRL := `flowchart RL
  A[Source] -->|first long label| B[Target]
  A -->|second long label| B`

	multiEdgeTB := `flowchart TB
  A[Source] -->|first long label| B[Target]
  A -->|second long label| B`

	multiEdgeBT := `flowchart BT
  A[Source] -->|first long label| B[Target]
  A -->|second long label| B`

	// Three parallel labeled horizontal edges converging into one single-line node
	// whose port range cannot vertically fit three stacked labels.
	tripleTargetLR := `flowchart LR
  A[Source A] -->|first long label text| T[Target]
  B[Source B] -->|second long label text| T
  C[Source C] -->|third long label text| T`

	// Two parallel labeled horizontal edges converging into a narrow-port diamond.
	diamondTargetLR := `flowchart LR
  A[Source A] -->|first long label text| D{Check}
  B[Source B] -->|second long label text| D`

	// Three parallel labeled horizontal edges between the same two single-line nodes.
	tripleSameNodesLR := `flowchart LR
  A[Source] -->|first long label text| B[Target]
  A -->|second long label text| B
  A -->|third long label text| B`

	// Multi-line edge labels on parallel horizontal edges.
	multilineEdgeLR := `flowchart LR
  A[Source] -->|line one<br/>line two| B[Target]
  A -->|line three<br/>line four| B`

	// Parallel horizontal segments carrying labels inside a TB rank channel.
	horizChannelTB := `flowchart TB
  A[Left] -->|long cross label one| D[Bottom Right]
  B[Right] -->|long cross label two| C[Bottom Left]`

	for _, tc := range []struct {
		name string
		src  string
	}{
		{"archLR1", archLR1},
		{"archLR2", archLR2},
		{"parallelLR", parallelLR},
		{"parallelTB", parallelTB},
		{"multiEdgeLR", multiEdgeLR},
		{"multiEdgeRL", multiEdgeRL},
		{"multiEdgeTB", multiEdgeTB},
		{"multiEdgeBT", multiEdgeBT},
		{"tripleTargetLR", tripleTargetLR},
		{"tripleSameNodesLR", tripleSameNodesLR},
		{"diamondTargetLR", diamondTargetLR},
		{"multilineEdgeLR", multilineEdgeLR},
		{"horizChannelTB", horizChannelTB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := layoutFlow(t, tc.src)
			assertFlowchartReadable(t, d)
		})
	}
}

func BenchmarkFlowchartLayout(b *testing.B) {
	for name, src := range map[string]string{"layered": layeredFlow, "100nodes": randomFlow(3, "TB", 100)} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				layoutFlow(b, src)
			}
		})
	}
}
