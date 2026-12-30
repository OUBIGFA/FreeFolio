package mermaid

import (
	"strings"
	"testing"
)

func TestXYChartBarAndLineLayoutAndSVG(t *testing.T) {
	src := `xychart-beta
    title "2026 上半年活跃文档增长"
    x-axis [1月, 2月, 3月, 4月, 5月, 6月]
    y-axis "文档数（篇）" 0 --> 120
    bar "新增文档" [42, 58, 65, 84, 96, 112]
    line "活跃文档" [35, 48, 62, 74, 88, 106]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout xychart failed: %v", err)
	}
	if d.Kind != "xychart" {
		t.Fatalf("Kind = %q, want xychart", d.Kind)
	}
	if len(d.Ops) < 15 {
		t.Fatalf("expected gridlines + bars + line + dots ops, got %d", len(d.Ops))
	}
	wantLabels := []string{"2026 上半年活跃文档增长", "文档数（篇）", "新增文档", "活跃文档", "1月", "6月", "0", "120"}
	for _, want := range wantLabels {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing xychart label %q", want)
		}
	}
	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", CardLine: "#DADDE2", Edge: "#8A919C",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#5B86E8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#8D63E3"},
		},
	}), "xychart")
	if !strings.Contains(svg, `stroke-dasharray="4 3"`) || !strings.Contains(svg, "#5B86E8") {
		t.Fatalf("unexpected xychart SVG:\n%s", svg)
	}
}

func TestXYChartHorizontalAutoScaleAndErrors(t *testing.T) {
	src := `xychart horizontal
    title "Team Velocity"
    x-axis [Q1, Q2, Q3, Q4]
    y-axis "Points"
    bar [18, 25, 31, 42]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("horizontal xychart failed: %v", err)
	}
	if d.Kind != "xychart" || d.W <= 0 || d.H <= 0 {
		t.Fatalf("unexpected horizontal xychart: kind=%q %.1fx%.1f", d.Kind, d.W, d.H)
	}

	for _, tc := range []struct {
		name string
		src  string
	}{
		{"no_series", "xychart-beta\n  x-axis [a, b]\n"},
		{"bad_number", "xychart-beta\n  bar [1, oops]\n"},
		{"empty_array", "xychart-beta\n  line []\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestXYChartOutOfRangeDataExpandsAxisWithinBounds(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "vertical",
			src: `xychart-beta
    title "超出范围的柱状折线图"
    x-axis [一月, 二月, 三月, 四月]
    y-axis "数值" 0 --> 100
    bar "预算" [40, 250, 80, 120]
    line "实际" [30, 280, -25, 110]
`,
		},
		{
			name: "horizontal",
			src: `xychart horizontal
    title "超出范围的横向图"
    x-axis "分组" [A, B, C]
    y-axis "分数" 0 --> 100
    bar "实测" [60, 240, 150]
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseAndLayout(tc.src, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout failed: %v", err)
			}
			var titleBottom float32
			for _, lb := range d.Labels {
				if strings.HasPrefix(lb.Text, "超出范围") {
					titleBottom = lb.Y + lb.H
				}
			}
			for i, op := range d.Ops {
				if op.Verbs == nil {
					if op.X < -0.5 || op.Y < -0.5 || op.X+op.W > d.W+0.5 || op.Y+op.H > d.H+0.5 {
						t.Fatalf("op %d rect (%.1f,%.1f %.1fx%.1f) overflows diagram %.1fx%.1f", i, op.X, op.Y, op.W, op.H, d.W, d.H)
					}
					// Bars must not draw on top of the chart title row.
					if op.Fill.Kind == InkToneSolid && op.W > 12 && op.Y < titleBottom {
						t.Fatalf("bar op %d top %.1f overlaps title bottom %.1f", i, op.Y, titleBottom)
					}
				} else {
					for _, v := range op.Verbs {
						if v.Op == 'Z' {
							continue
						}
						pts := 1
						if v.Op == 'C' {
							pts = 3
						}
						for k := range pts {
							x, y := v.P[k][0], v.P[k][1]
							if x < -0.5 || y < -0.5 || x > d.W+0.5 || y > d.H+0.5 {
								t.Fatalf("op %d vertex (%.1f,%.1f) overflows diagram %.1fx%.1f", i, x, y, d.W, d.H)
							}
							if op.Fill.Kind == InkToneSolid && y < titleBottom {
								t.Fatalf("bar op %d vertex y=%.1f overlaps title bottom %.1f", i, y, titleBottom)
							}
						}
					}
				}
			}
		})
	}
}

func TestXYChartHorizontalShowsLegendAndBothAxisTitles(t *testing.T) {
	src := `xychart horizontal
    title "各空间文档分布"
    x-axis "空间" [产品, 研发, 设计]
    y-axis "文档数" 0 --> 50
    bar "草稿" [12, 24, 18]
    line "已发布" [8, 20, 15]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("horizontal xychart failed: %v", err)
	}
	for _, want := range []string{"各空间文档分布", "空间", "文档数", "草稿", "已发布", "产品", "研发", "设计"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing label %q in horizontal xychart labels: %+v", want, d.Labels)
		}
	}
}

func TestXYChartMoreDataThanCategoriesRendersAllData(t *testing.T) {
	src := `xychart-beta
    x-axis [一月, 二月]
    bar [10, 20, 30, 40]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("xychart failed: %v", err)
	}
	for _, want := range []string{"一月", "二月", "3", "4"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing auto-extended category %q", want)
		}
	}
	bars := 0
	for _, op := range d.Ops {
		if op.Verbs != nil && op.Fill.Kind == InkToneSolid {
			bars++
		}
	}
	if bars != 4 {
		t.Fatalf("bar count = %d, want 4", bars)
	}
}

func TestXYChartManyLongCategoriesWrapWithoutOversizedWidth(t *testing.T) {
	src := `xychart-beta
    title "年度月度指标"
    x-axis ["产品规划与评审", "多维数据库设计", "原生图表渲染", "双链与标签重构", "云同步增量协议", "性能与内存优化", "移动端适配调研", "插件沙箱安全", "全文索引提速", "离线缓存机制", "导出排版引擎", "年度回归发布"]
    bar [20, 35, 42, 38, 50, 61, 48, 55, 70, 64, 78, 92]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("xychart with 12 long categories failed: %v", err)
	}
	if d.W > 780 {
		t.Fatalf("diagram width %.1f exceeds compact cap (780)", d.W)
	}
	wrapped := 0
	for _, lb := range d.Labels {
		if strings.Contains(lb.Text, "\n") {
			wrapped++
		}
	}
	if wrapped == 0 {
		t.Fatal("expected long category labels to wrap across lines")
	}
}

func TestXYChartReportsOriginalSourceLineNumber(t *testing.T) {
	src := "xychart-beta\n\n%% comment\n  x-axis [a, b]\n\n  bar [1, 2]\n  unknown-token 123\n"
	_, err := ParseAndLayout(src, nil)
	if err == nil {
		t.Fatal("expected error for invalid xychart line 7")
	}
	if !strings.Contains(err.Error(), "line 7:") {
		t.Fatalf("error = %q, want original source line 7", err.Error())
	}
}
