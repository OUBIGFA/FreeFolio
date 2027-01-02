package mermaid

import (
	"slices"
	"strings"
	"testing"
)

// Mermaid's gantt reads dates, durations, "after" and implicit starts, and
// draws one bar per task within its axis.
func TestGanttResolvesTasksAndDrawsBars(t *testing.T) {
	src := `gantt
  title 项目开发流程
  dateFormat YYYY-MM-DD
  section 项目确定
    需求分析       :a1, 2019-06-22, 3d
    可行性报告     :after a1, 5d
    概念验证       : 5d
  section 项目实施
    概要设计      :2019-07-05  , 5d
    里程碑        :milestone, m1, 2019-07-10, 0d
    测试          :crit, done, 2019-07-22, 2019-07-27`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, d)
	var bars []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == RoleTask {
			bars = append(bars, s)
		}
	}
	if len(bars) != 6 {
		t.Fatalf("got %d bars, want 6", len(bars))
	}
	// 需求分析 ends where 可行性报告 starts, which ends where 概念验证 starts.
	if abs32(bars[0].X+bars[0].W-bars[1].X) > 0.5 || abs32(bars[1].X+bars[1].W-bars[2].X) > 0.5 {
		t.Fatalf("after/implicit starts not chained: %+v", bars[:3])
	}
	if bars[4].Kind != ShapeDiamond || bars[4].Tone != ToneMilestone {
		t.Fatalf("milestone: %+v", bars[4])
	}
	if bars[5].Tone != ToneDone {
		t.Fatalf("tags: %+v", bars[5])
	}
	if _, err := ParseAndLayout("gantt\n  task :after missing, 1d", nil); err == nil {
		t.Fatal("an unknown after task should fail")
	}
}

func TestMermaidPieAndEChartsCharts(t *testing.T) {
	pie, err := ParseAndLayout("pie showData\n  title Pets\n  \"Dogs\" : 386\n  \"Cats\" : 85", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, pie)
	slices := 0
	for _, s := range pie.Shapes {
		if s.Kind == ShapePolygon {
			slices++
		}
	}
	if slices != 2 || pie.Kind != "pie" {
		t.Fatalf("pie: %d slices, kind %q", slices, pie.Kind)
	}

	echart, err := ParseECharts(`{"backgroundColor":"#212121","title":{"text":"访问来源","x":"center","textStyle":{"color":"#f2f2f2"}},
		"legend":{"orient":"vertical","left":"left","data":["搜索引擎","直接访问"]},
		"series":[{"type":"pie","radius":"55%","center":["50%","60%"],"data":[{"value":10440,"name":"搜索引擎","itemStyle":{"color":"#ef4136"}},{"value":4770,"name":"直接访问"}]}]}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, echart)
	if echart.Shapes[0].Role != RoleChartBack || echart.Shapes[0].Fill != [4]uint8{0x21, 0x21, 0x21, 255} {
		t.Fatalf("background: %+v", echart.Shapes[0])
	}
	found := false
	for _, s := range echart.Shapes {
		if s.Kind == ShapePolygon && s.Fill == [4]uint8{0xef, 0x41, 0x36, 255} {
			found = true
		}
	}
	if !found {
		t.Fatal("itemStyle color not used")
	}

	bars, err := ParseECharts(`{"xAxis":{"type":"category","data":["Mon","Tue","Wed"]},"yAxis":{"type":"value"},
		"series":[{"name":"A","type":"bar","data":[120,200,150]},{"name":"B","type":"line","data":[80,90,70],"areaStyle":{}}]}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, bars)
	rects := 0
	for _, s := range bars.Shapes {
		if s.Kind == ShapeRect && s.Role == RoleChart {
			rects++
		}
	}
	if rects != 3 {
		t.Fatalf("got %d bars, want 3", rects)
	}

	if _, err := ParseECharts(`{"series":[{"type":"sankey"}]}`, nil); err == nil || !strings.Contains(err.Error(), "sankey") {
		t.Fatalf("unsupported type error: %v", err)
	}
	if _, err := ParseECharts(`{series: []}`, nil); err == nil {
		t.Fatal("non-JSON option should fail")
	}
}

func TestEChartsLegendCentersSwatchesOnMeasuredLabels(t *testing.T) {
	measure := func(text string, size float32, bold bool) (float32, float32) {
		if text == "品牌词计划" {
			return 60, 19
		}
		return 42, 15
	}
	for _, orient := range []string{"horizontal", "vertical"} {
		d, err := ParseECharts(`{"legend":{"orient":"`+orient+`"},"series":[
			{"type":"scatter","name":"品牌词计划","data":[[1,2]]},
			{"type":"scatter","name":"Organic","data":[[3,4]]}]}`, measure)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Shapes) < 2 || len(d.Labels) < 2 {
			t.Fatal("legend missing")
		}
		for i, name := range []string{"品牌词计划", "Organic"} {
			box, text := d.Shapes[i], d.Labels[i]
			if text.Text != name || box.Kind != ShapeRect || abs32(box.Y+box.H/2-text.Y-text.H/2) > 0.01 {
				t.Errorf("%s legend %q: swatch %+v, label %+v", orient, name, box, text)
			}
		}
	}
}

// Even the shortest task has a full-size label in the task column.
func TestGanttNamesAlignBesideTheirBars(t *testing.T) {
	src := `gantt
  title 项目开发流程
  section 项目确定
    需求分析       :a1, 2019-06-22, 3d
    可行性报告     :after a1, 5d
    概念验证       : 5d
  section 项目实施
    概要设计      :2019-07-05  , 5d
    详细设计      :2019-07-08, 10d
    编码          :2019-07-15, 10d
    测试          :2019-07-22, 5d
  section 发布验收
    发布: 2d
    验收: 3d
    一个名字很长很长很长的任务: 1h`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, d)
	var bars []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == RoleTask {
			bars = append(bars, s)
		}
	}
	var names []LabelOp
	for _, lb := range d.Labels {
		if lb.Role == 0 && !lb.Bold {
			names = append(names, lb)
		}
	}
	if len(bars) != 10 || len(names) != len(bars) {
		t.Fatalf("got %d bars and %d names, want 10 each", len(bars), len(names))
	}
	for i, b := range bars {
		lb := names[i]
		if lb.Size != 12 || lb.X != names[0].X || lb.X+lb.W > bars[0].X-12 || abs32(lb.Y+lb.H/2-b.Y-b.H/2) > 0.5 {
			t.Fatalf("name %q (%+v) misaligned with its task %+v", lb.Text, lb, b)
		}
	}
	right := float32(0)
	for _, lb := range d.Labels {
		if lb.Role == RoleSubgraph && !lb.Bold {
			if lb.X < right || lb.Y+lb.H >= bars[0].Y {
				t.Fatalf("overlapping date ticks: %+v", lb)
			}
			right = lb.X + lb.W + 10
		}
	}
	if right == 0 {
		t.Fatal("missing time axis")
	}
}

// A value xAxis places each [x, y] point by its x, as ECharts does for
// scatter plots, instead of spacing the points by their order: two series
// with different x values must not line up on the same columns.
func TestEChartsValueXAxisPlacesPointsByX(t *testing.T) {
	d, err := ParseECharts(`{"xAxis":{"type":"value"},"yAxis":{"type":"value"},
		"series":[{"name":"A","type":"scatter","data":[[10,20],[40,80]]},{"name":"B","type":"scatter","data":[[20,30],[30,50]]}]}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertDiagramBounds(t, d)
	var xs []float32
	for _, s := range d.Shapes {
		if s.Kind == ShapeCircle && s.Role == RoleChart {
			xs = append(xs, s.X+s.W/2)
		}
	}
	if len(xs) != 4 {
		t.Fatalf("got %d points, want 4", len(xs))
	}
	// A at x=10 and 40, B at 20 and 30: evenly spaced by value, in order.
	a0, a1, b0, b1 := xs[0], xs[1], xs[2], xs[3]
	if !(a0 < b0 && b0 < b1 && b1 < a1) {
		t.Fatalf("points not placed by x: A %v %v, B %v %v", a0, a1, b0, b1)
	}
	if step := b0 - a0; abs32(b1-b0-step) > 0.5 || abs32(a1-b1-step) > 0.5 {
		t.Fatalf("points not spaced by value: %v", xs)
	}
	var labels []string
	for _, l := range d.Labels {
		labels = append(labels, l.Text)
	}
	if !slices.Contains(labels, "40") || slices.Contains(labels, "1") {
		t.Fatalf("value axis labels missing or category indexes shown: %v", labels)
	}
}
