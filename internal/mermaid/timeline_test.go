package mermaid

import (
	"strings"
	"testing"
)

const issue193Timeline = `timeline
    title 项目迭代流程
 B版本 : 模式继承至 A
    C 测试版本 : 更换硬件
                 : 增加通话功能
                 : 去除 TTS
  D版本 : 更换 PCB
             : 软件型号暂定为 D`

func TestTimelineIssue193Layout(t *testing.T) {
	d, err := ParseAndLayout(issue193Timeline, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	if d.Kind != "timeline" {
		t.Fatalf("Kind = %q, want timeline", d.Kind)
	}
	assertDiagramBounds(t, d)

	labels := map[string]LabelOp{}
	for _, lb := range d.Labels {
		labels[lb.Text] = lb
	}
	wantTexts := []string{
		"项目迭代流程",
		"B版本",
		"模式继承至 A",
		"C 测试版本",
		"更换硬件",
		"增加通话功能",
		"去除 TTS",
		"D版本",
		"更换 PCB",
		"软件型号暂定为 D",
	}
	for _, w := range wantTexts {
		if _, ok := labels[w]; !ok {
			t.Fatalf("missing label %q in %v", w, labels)
		}
	}

	// Time periods advance strictly left-to-right.
	if !(labels["B版本"].X < labels["C 测试版本"].X && labels["C 测试版本"].X < labels["D版本"].X) {
		t.Fatalf("expected period X positions to increase left-to-right: B=%v C=%v D=%v",
			labels["B版本"].X, labels["C 测试版本"].X, labels["D版本"].X)
	}

	// Events under C 测试版本 stack vertically without overlapping.
	c1, c2, c3 := labels["更换硬件"], labels["增加通话功能"], labels["去除 TTS"]
	if !(c1.Y < c2.Y && c2.Y < c3.Y) {
		t.Fatalf("expected C events to stack vertically: %v < %v < %v", c1.Y, c2.Y, c3.Y)
	}

	// No two foreground cards (period/event/milestone) overlap.
	for i := 0; i < len(d.Shapes); i++ {
		for j := i + 1; j < len(d.Shapes); j++ {
			a, b := d.Shapes[i], d.Shapes[j]
			overlapX := a.X < b.X+b.W && b.X < a.X+a.W
			overlapY := a.Y < b.Y+b.H && b.Y < a.Y+a.H
			if overlapX && overlapY {
				t.Fatalf("overlapping shapes %+v and %+v", a, b)
			}
		}
	}
}

func TestTimelineSectionsInlineMultiEventsAndStandalonePeriods(t *testing.T) {
	src := `timeline
    title History of Social Media Platform
    2000 : Early Experiment
    section Social Networks
        2002 : LinkedIn
        2004 : Facebook : Google
        2005 : Youtube
    section Modern Era
        2006 : Twitter
        2010
        2012 : Instagram : Snapchat`

	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	assertDiagramBounds(t, d)

	labels := map[string]LabelOp{}
	for _, lb := range d.Labels {
		labels[lb.Text] = lb
	}
	for _, want := range []string{
		"History of Social Media Platform",
		"2000", "Early Experiment",
		"Social Networks", "2002", "LinkedIn", "2004", "Facebook", "Google", "2005", "Youtube",
		"Modern Era", "2006", "Twitter", "2010", "2012", "Instagram", "Snapchat",
	} {
		if _, ok := labels[want]; !ok {
			t.Fatalf("missing label %q", want)
		}
	}
	// Facebook and Google share the 2004 column and stack vertically.
	if !(labels["Facebook"].Y < labels["Google"].Y) {
		t.Fatalf("expected inline multi-events to stack vertically")
	}
	// Sections sit above periods and span their columns.
	if !(labels["Social Networks"].Y < labels["2002"].Y && labels["Social Networks"].X <= labels["2002"].X) {
		t.Fatalf("section header misaligned relative to first period")
	}
	if labels["2000"].X >= labels["Social Networks"].X {
		t.Fatalf("pre-section period should sit to the left of first section")
	}

	// Standalone period followed by a `: event` continuation line on the next line.
	src2 := `timeline
    2024
        : Launch Alpha
        : Ship Beta`
	d2, err := ParseAndLayout(src2, nil)
	if err != nil {
		t.Fatalf("standalone period with continuation failed: %v", err)
	}
	assertDiagramBounds(t, d2)
	seen := map[string]bool{}
	for _, lb := range d2.Labels {
		seen[lb.Text] = true
	}
	for _, want := range []string{"2024", "Launch Alpha", "Ship Beta"} {
		if !seen[want] {
			t.Fatalf("missing %q in %v", want, seen)
		}
	}
}

func TestTimelineSpecialSyntaxFrontmatterCommentsAndWrap(t *testing.T) {
	src := `---
title: Frontmatter Title
---
%%{init: {'theme':'base'}}%%
timeline
    accTitle: Accessible timeline
    accDescr {
      Multi-line accessibility description
      spanning two lines
    }
    %% inline comment should be stripped
    2025-01 : 会议时间 10:30；议题：架构评审
            : "Quoted: keep colon"
            : 参考链接 https://example.com/docs/v1
            : 第一行<br/>第二行
            : 这是一条非常非常长的测试事件文案用于验证自动换行不会溢出卡片边界且保持完整展示`

	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	assertDiagramBounds(t, d)

	var gotTexts []string
	for _, lb := range d.Labels {
		gotTexts = append(gotTexts, lb.Text)
	}
	joined := strings.Join(gotTexts, "\n")
	for _, want := range []string{
		"Frontmatter Title",
		"2025-01",
		"会议时间 10:30；议题：架构评审",
		"Quoted: keep colon",
		"参考链接",
		"https://example.com/docs/v1",
		"第一行\n第二行",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in rendered labels:\n%s", want, joined)
		}
	}
	// Long event should be wrapped with at least one newline.
	var foundWrapped bool
	for _, txt := range gotTexts {
		if strings.Contains(txt, "这是一条非常非常长") && strings.Contains(txt, "\n") {
			foundWrapped = true
		}
	}
	if !foundWrapped {
		t.Fatalf("expected long event text to wrap into multiple lines: %v", gotTexts)
	}

	// Explicit `title` directive overrides frontmatter title.
	srcOverride := "---\ntitle: Old\n---\ntimeline\n  title New Title\n  Q1 : Ship"
	dOverride, err := ParseAndLayout(srcOverride, nil)
	if err != nil {
		t.Fatalf("override failed: %v", err)
	}
	var hasNew, hasOld bool
	for _, lb := range dOverride.Labels {
		if lb.Text == "New Title" {
			hasNew = true
		}
		if lb.Text == "Old" {
			hasOld = true
		}
	}
	if !hasNew || hasOld {
		t.Fatalf("expected explicit title to override frontmatter: hasNew=%v hasOld=%v", hasNew, hasOld)
	}

	// SVG export renders title, periods, events, and RGBA tint colors.
	pal := testStyle()
	svg := ExportSVG(d, pal, "时间线图")
	if !strings.Contains(svg, `aria-label="时间线图"`) ||
		!strings.Contains(svg, "Frontmatter Title") ||
		!strings.Contains(svg, "rgba(") {
		t.Fatalf("ExportSVG missing expected timeline content:\n%s", svg)
	}
}

func TestTimelineErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", "timeline\n"},
		{"title_only", "timeline\n  title Only Title\n"},
		{"event_before_period", "timeline\n  : orphan event\n"},
		{"empty_period_with_event", "timeline\n  : \n  2024 : ok\n"},
		{"unclosed_accdescr", "timeline\n  accDescr {\n  dangling\n  2024 : ok\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
