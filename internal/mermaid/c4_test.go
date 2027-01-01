package mermaid

import (
	"strings"
	"testing"
)

func TestC4ContainerBoundaryShapesNoOverlapAndSVG(t *testing.T) {
	src := `C4Container
    title FreeFolio 桌面端与外部协作系统 · 容器架构图
    Person(user, "写作者", "使用原生桌面端撰写与管理多空间知识库")
    System_Boundary(freefolio, "FreeFolio 原生桌面应用") {
        Container(ui, "原生渲染与编辑器", "Go / MyGo UI", "纯 Go 富文本排版、白板、多维数据库与 Mermaid 引擎")
        Container(agent, "空间问答 Agent", "Go / spacefs", "无向量库检索空间文档并生成带行号引用的回答")
        ContainerDb(vault, "本地 Space 文档库", "Markdown / .freefolio", "纯本地文件与原子写入存储")
        ContainerQueue(syncq, "同步与版本队列", "go-git / snapshot", "串行执行 Git 提交、历史快照与冲突合并")
    }
    System_Ext(llm, "大模型 API", "OpenAI / Anthropic / 本地服务")
    System_Ext(git, "远程 Git 托管", "GitHub / GitLab / 自建仓库")

    Rel(user, ui, "编辑与浏览", "原生窗口")
    Rel(ui, vault, "读写文档", "本地文件系统")
    Rel(ui, agent, "发起空间提问", "进程内调用")
    Rel(agent, vault, "只读搜索与阅读", "spacefs")
    Rel(agent, llm, "流式推理", "HTTPS / SSE")
    Rel(ui, syncq, "触发提交与同步", "异步任务")
    Rel(syncq, git, "拉取与推送", "HTTPS / SSH")
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout C4Container failed: %v", err)
	}
	if d.Kind != "c4" {
		t.Fatalf("Kind = %q, want c4", d.Kind)
	}
	if len(d.Shapes) != 8 { // 1 boundary + 7 elements
		t.Fatalf("expected 8 shapes (1 boundary + 7 elements), got %d", len(d.Shapes))
	}
	if len(d.Paths) != 7 {
		t.Fatalf("expected 7 relation paths, got %d", len(d.Paths))
	}

	// Verify element cards never overlap each other and stay inside diagram bounds.
	var elemShapes []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == RoleNode {
			elemShapes = append(elemShapes, s)
		}
		if s.X < -0.5 || s.Y < -0.5 || s.X+s.W > d.W+0.5 || s.Y+s.H > d.H+0.5 {
			t.Fatalf("shape (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", s.X, s.Y, s.W, s.H, d.W, d.H)
		}
	}
	for i := 0; i < len(elemShapes); i++ {
		a := elemShapes[i]
		for j := i + 1; j < len(elemShapes); j++ {
			b := elemShapes[j]
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Fatalf("C4 elements %d and %d overlap: %+v vs %+v", i, j, a, b)
			}
		}
	}

	// Verify no two edge label pills overlap each other or overlap any element card / boundary title!
	var edgeLabels []LabelOp
	var boundLabels []LabelOp
	for _, lb := range d.Labels {
		if lb.Path > 0 {
			edgeLabels = append(edgeLabels, lb)
		}
		if lb.Role == RoleSubgraph {
			boundLabels = append(boundLabels, lb)
		}
	}
	if len(edgeLabels) != 7 {
		t.Fatalf("expected 7 edge labels, got %d", len(edgeLabels))
	}
	for i, a := range edgeLabels {
		for j := i + 1; j < len(edgeLabels); j++ {
			b := edgeLabels[j]
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Errorf("C4 edge labels %q and %q overlap: (%.1f,%.1f %.1fx%.1f) vs (%.1f,%.1f %.1fx%.1f)",
					a.Text, b.Text, a.X, a.Y, a.W, a.H, b.X, b.Y, b.W, b.H)
			}
		}
		for _, bl := range boundLabels {
			if a.X < bl.X+bl.W && a.X+a.W > bl.X && a.Y < bl.Y+bl.H && a.Y+a.H > bl.Y {
				t.Errorf("C4 edge label %q overlaps boundary title %q", a.Text, bl.Text)
			}
		}
		for _, es := range elemShapes {
			if a.X < es.X+es.W && a.X+a.W > es.X && a.Y < es.Y+es.H && a.Y+a.H > es.Y {
				t.Errorf("C4 edge label %q overlaps element box (%.1f,%.1f %.1fx%.1f)", a.Text, es.X, es.Y, es.W, es.H)
			}
		}
	}

	// Verify every DrawOp has Shape > 0 or Path > 0 for clean hover highlighting.
	for i, op := range d.Ops {
		if op.Shape == 0 && op.Path == 0 {
			t.Fatalf("DrawOp %d has Shape=0 and Path=0", i)
		}
	}
	if hit := d.FlowNodeAt(elemShapes[0].X+elemShapes[0].W/2, elemShapes[0].Y+elemShapes[0].H/2); hit <= 0 {
		t.Fatalf("FlowNodeAt failed to hit C4 element: %d", hit)
	}

	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", Card: "#FFFFFF", CardLine: "#DADDE2", Edge: "#8A919C",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}), "c4")
	if !strings.Contains(svg, "FreeFolio 原生桌面应用") || !strings.Contains(svg, "[System Boundary]") {
		t.Fatalf("unexpected C4 SVG:\n%s", svg)
	}
}

func TestC4ContextComponentNamedArgsBiRelAndErrors(t *testing.T) {
	src := `C4Context
    title FreeFolio 知识工作台
    Person(writer, "个人写作者", $descr="本地知识库")
    Person_Ext(collab, "协作者", "审阅者")
    System(freefolio, "FreeFolio 桌面端", "原生富文本编辑器")
    System_Ext(git, "Git 托管", "远程同步")
    BiRel(writer, freefolio, "编辑与问答", "原生 UI")
    Rel(freefolio, git, "同步", "HTTPS")
    Rel(collab, git, "审阅", "PR")
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("C4Context failed: %v", err)
	}
	for _, want := range []string{"个人写作者", "[Person]", "[External Person]", "[Software System]", "[External System]"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected C4Context label %q", want)
		}
	}

	// C4Component + C4Dynamic RelIndex.
	srcDyn := `C4Dynamic
    Component(api, "API Handler", "Go", "Handles requests")
    ComponentDb(store, "SQLite", "SQLite3", "Local store")
    RelIndex(1, api, store, "Query rows", "SQL")
`
	dd, err := ParseAndLayout(srcDyn, nil)
	if err != nil {
		t.Fatalf("C4Dynamic failed: %v", err)
	}
	foundIdx := false
	for _, lb := range dd.Labels {
		if strings.Contains(lb.Text, "1. Query rows") {
			foundIdx = true
			break
		}
	}
	if !foundIdx {
		t.Fatalf("missing indexed RelIndex label in %+v", dd.Labels)
	}

	cases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{"empty", "C4Context\n  title Empty\n", "no elements"},
		{"unknown_rel", "C4Context\n  Person(a, \"A\")\n\n  Rel(a, missing, \"uses\")\n", "line 4:"},
		{"unclosed_boundary", "C4Container\n  System_Boundary(b, \"B\") {\n    Container(c, \"C\")\n", "line 2: unclosed C4 boundary"},
		{"bad_stmt", "C4Context\n  Person(a, \"A\")\n  not valid c4\n", "line 3:"},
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

func TestC4DetourRoutingSelfRelAndWrappedLongTechnology(t *testing.T) {
	// High 2: Component, Dynamic, and Official Bank Example must not route edges through cards or boundary titles.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "T3-3_Component",
			src: `C4Component
    Enterprise_Boundary(corp, "FreeFolio 团队") {
        System_Boundary(app, "桌面应用") {
            Component(loop, "Agent 循环", "Go", "并行调用工具并控制预算")
            ComponentDb(idx, "搜索索引", "二进制缓存", "按修改时间增量刷新")
        }
        System(kb, "知识库", "团队共享的空间")
    }
    Rel(loop, idx, "检索段落", "BM25")
    Rel(loop, kb, "阅读文档", "文件")
`,
		},
		{
			name: "T3-4_Dynamic",
			src: `C4Dynamic
    title 发起一次问答的调用顺序
    Person(u, "写作者")
    Container_Boundary(b, "桌面应用") {
        Component(qa, "问答面板", "MyGo UI")
        Component(loop, "Agent 循环", "Go")
        ComponentDb(idx, "搜索索引", "二进制缓存")
    }
    System_Ext(llm, "大模型 API")
    RelIndex(1, u, qa, "输入问题")
    RelIndex(2, qa, loop, "发起一轮", "进程内")
    RelIndex(3, loop, idx, "检索段落", "BM25")
    RelIndex(4, loop, llm, "流式推理", "HTTPS")
    RelIndex(5, llm, loop, "返回回答", "SSE")
`,
		},
		{
			name: "T3-5_Bank",
			src: `C4Context
    title System Context diagram for Internet Banking System
    Enterprise_Boundary(b0, "BankBoundary0") {
        Person(customerA, "Banking Customer A", "A customer of the bank, with personal bank accounts.")
        Person(customerB, "Banking Customer B")
        Person_Ext(customerC, "Banking Customer C", "desc")
        Person(customerD, "Banking Customer D", "A customer of the bank, <br/> with personal bank accounts.")
        System(SystemAA, "Internet Banking System", "Allows customers to view information about their bank accounts, and make payments.")
        Enterprise_Boundary(b1, "BankBoundary") {
            SystemDb_Ext(SystemE, "Mainframe Banking System", "Stores all of the core banking information about customers, accounts, transactions, etc.")
            System_Boundary(b2, "BankBoundary2") {
                System(SystemA, "Banking System A")
                System(SystemB, "Banking System B", "A system of the bank, with personal bank accounts. next line.")
            }
            System_Ext(SystemC, "E-mail system", "The internal Microsoft Exchange e-mail system.")
            SystemDb(SystemD, "Banking System D Database", "A system of the bank, with personal bank accounts.")
            Boundary(b3, "BankBoundary3", "boundary") {
                SystemQueue(SystemF, "Banking System F Queue", "A system of the bank.")
                SystemQueue_Ext(SystemG, "Banking System G Queue", "A system of the bank, with personal bank accounts.")
            }
        }
    }
    BiRel(customerA, SystemAA, "Uses")
    BiRel(SystemAA, SystemE, "Uses")
    Rel(SystemAA, SystemC, "Sends e-mails", "SMTP")
    Rel(SystemC, customerA, "Sends e-mails to")
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseAndLayout(tc.src, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout failed: %v", err)
			}
			assertNoEdgeCrossesUnrelatedCards(t, d)
			// Verify no edge label overlaps boundary titles or element cards.
			for _, lb := range d.Labels {
				if lb.Path == 0 {
					continue
				}
				if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
					t.Errorf("edge label %q overflows %.1fx%.1f", lb.Text, d.W, d.H)
				}
				for _, other := range d.Labels {
					if other.Role != RoleSubgraph {
						continue
					}
					if lb.X < other.X+other.W && lb.X+lb.W > other.X && lb.Y < other.Y+other.H && lb.Y+lb.H > other.Y {
						t.Errorf("edge label %q overlaps boundary title %q", lb.Text, other.Text)
					}
				}
			}
		})
	}

	// High 3 + Med 3: Self-calling Rel renders visibly with label, and long techn wraps cleanly without touching title.
	srcSelf := `C4Container
    title 长技术说明、外部数据库与自调用
    Container(api, "网关服务", "Kotlin, Spring Boot 3, WebFlux, gRPC, OpenTelemetry", "对外接口")
    ContainerDb_Ext(pg, "外部数据库", "PostgreSQL 16 with pgvector and TimescaleDB extensions", "主库")
    Container(w, "后台任务", "Go", "消费事件")
    Rel(api, pg, "读写", "JDBC")
    Rel(w, w, "失败重试", "定时器")
`
	ds, err := ParseAndLayout(srcSelf, nil)
	if err != nil {
		t.Fatalf("C4 self-rel / long-techn failed: %v", err)
	}
	assertNoEdgeCrossesUnrelatedCards(t, ds)
	foundSelfLabel := false
	foundSelfOp := false
	for _, lb := range ds.Labels {
		if strings.Contains(lb.Text, "失败重试") && strings.Contains(lb.Text, "[定时器]") {
			foundSelfLabel = true
		}
		if strings.Contains(lb.Text, "Kotlin") {
			if !strings.Contains(lb.Text, "\n") {
				t.Errorf("expected long technology string to wrap, got %q", lb.Text)
			}
		}
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > ds.W+0.5 || lb.Y+lb.H > ds.H+0.5 {
			t.Errorf("label %q overflows %.1fx%.1f", lb.Text, ds.W, ds.H)
		}
	}
	// Self-rel is path 2 (Rel(w, w, ...)).
	for _, op := range ds.Ops {
		if op.Path == 2 {
			foundSelfOp = true
			break
		}
	}
	if !foundSelfLabel || !foundSelfOp {
		t.Fatalf("self-calling C4 Rel missing: label=%v op=%v", foundSelfLabel, foundSelfOp)
	}
	// Verify no two labels inside the same C4 element card overlap vertically.
	for i := 0; i < len(ds.Labels); i++ {
		a := ds.Labels[i]
		if a.Shape == 0 {
			continue
		}
		for j := i + 1; j < len(ds.Labels); j++ {
			b := ds.Labels[j]
			if b.Shape != a.Shape {
				continue
			}
			if a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Errorf("labels inside C4 card %d overlap: %q (%.1f..%.1f) vs %q (%.1f..%.1f)",
					a.Shape, a.Text, a.Y, a.Y+a.H, b.Text, b.Y, b.Y+b.H)
			}
		}
	}
}

func TestC4MultiSelfRelNoOverlapAndDistinctPorts(t *testing.T) {
	// Med 2: Two self-calling Rels on same C4 element must not overlap labels or cross each other's label.
	src := `C4Container
    Container(a, "网关", "Go", "入口")
    Rel(a, a, "健康检查")
    Rel(a, a, "刷新配置", "定时器")
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("C4 multi self-rel failed: %v", err)
	}
	var edgeLabels []LabelOp
	for _, lb := range d.Labels {
		if lb.Path > 0 {
			edgeLabels = append(edgeLabels, lb)
			if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
				t.Errorf("self-loop label %q overflows %.1fx%.1f", lb.Text, d.W, d.H)
			}
		}
	}
	if len(edgeLabels) != 2 {
		t.Fatalf("expected 2 self-loop labels, got %d", len(edgeLabels))
	}
	a, b := edgeLabels[0], edgeLabels[1]
	if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
		t.Errorf("C4 self-loop labels overlap: %q (%.1f,%.1f %.1fx%.1f) vs %q (%.1f,%.1f %.1fx%.1f)",
			a.Text, a.X, a.Y, a.W, a.H, b.Text, b.X, b.Y, b.W, b.H)
	}

	// Low 2: In Bank example, BiRel(customerA, SystemAA) and Rel(SystemC, customerA) must not share the exact same port.
	bankSrc := `C4Context
    Enterprise_Boundary(b0, "BankBoundary0") {
        Person(customerA, "Banking Customer A", "desc")
        Person_Ext(customerC, "Banking Customer C", "desc")
        System(SystemAA, "Internet Banking System", "desc")
        Enterprise_Boundary(b1, "BankBoundary") {
            System_Ext(SystemC, "E-mail system", "desc")
        }
    }
    BiRel(customerA, SystemAA, "Uses")
    Rel(SystemAA, SystemC, "Sends e-mails", "SMTP")
    Rel(SystemC, customerA, "Sends e-mails to")
`
	db, err := ParseAndLayout(bankSrc, nil)
	if err != nil {
		t.Fatalf("bank subset failed: %v", err)
	}
	assertNoEdgeCrossesAnyCard(t, db)
	eps := edgeEndpoints(db)
	// Path 1 starts at customerA, Path 3 ends at customerA.
	p1 := eps[1][0]
	p3 := eps[3][1]
	if abs32(p1[0]-p3[0]) < 8 && abs32(p1[1]-p3[1]) < 8 {
		t.Errorf("bank edges share customerA port: Uses=(%.1f,%.1f) vs Sends=(%.1f,%.1f)", p1[0], p1[1], p3[0], p3[1])
	}
}

func TestC4ForwardRelsAllmanBracesAndThreePlusSelfLoops(t *testing.T) {
	// Forward-referenced Rels declared before elements, Allman next-line `{`, and 3+ self-loops beside sibling cards (#606).
	src := `C4Container
    Rel(app, cache, "读缓存")
    Rel(app, worker, "派发")
    Rel(cache, cache, "重试")
    Rel(cache, cache, "心跳")
    Rel(cache, cache, "清理过期缓存")
    System_Boundary(b0, "后端服务")
    {
        Container(cache, "缓存服务", "Redis")
        Container(worker, "异步工作器", "Go")
    }
    Container(app, "主应用", "Go")
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("C4 forward rels / 3+ self-loops failed: %v", err)
	}
	assertNoEdgeCrossesAnyCard(t, d)
	for _, op := range d.Ops {
		if op.Path == 0 || len(op.Verbs) < 2 || op.Fill.Kind != InkNone {
			continue
		}
		p := d.Paths[op.Path-1]
		var cur [2]float32
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				cur = v.P[0]
			case 'C':
				p0, p1, p2, p3 := cur, v.P[0], v.P[1], v.P[2]
				for s := 1; s < 32; s++ {
					pt := evalCubicPt(p0, p1, p2, p3, float32(s)/32)
					for si, sh := range d.Shapes {
						if sh.Role != RoleNode || si+1 == p.From || si+1 == p.To {
							continue
						}
						if pt[0] >= sh.X-2 && pt[0] <= sh.X+sh.W+2 && pt[1] >= sh.Y-2 && pt[1] <= sh.Y+sh.H+2 {
							t.Fatalf("C4 self-loop path %d overlaps sibling card %d at (%.1f,%.1f)", op.Path, si+1, pt[0], pt[1])
						}
					}
				}
				cur = p3
			}
		}
	}
	for _, lb := range d.Labels {
		if lb.Path == 0 {
			continue
		}
		for si, sh := range d.Shapes {
			if sh.Role == RoleNode && lb.X < sh.X+sh.W && lb.X+lb.W > sh.X && lb.Y < sh.Y+sh.H && lb.Y+lb.H > sh.Y {
				t.Fatalf("C4 edge label %q overlaps node card %d", lb.Text, si+1)
			}
		}
	}
}
