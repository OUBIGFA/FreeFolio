package mermaid

import (
	"strings"
	"testing"
)

func TestKanbanColumnsMetadataWrapAndSVG(t *testing.T) {
	src := `---
title: FreeFolio v1.2 迭代看板
config:
  kanban:
    ticketBaseUrl: 'https://example.com/browse/#TICKET#'
---
kanban
  backlog[待规划]
    k1[支持 radar-beta 雷达图与极坐标刻度网]@{ ticket: "ARC-610", assigned: "林川", priority: "High" }
    k2[补充 packet-beta 报文头解析]@{ ticket: 'ARC-611', assigned: '陈默', priority: 'Low' }
  doing[进行中]
    k3[完成 kanban 看板卡片与优先级色条]@{
      ticket: "ARC-612",
      assigned: "林川",
      priority: "Very High"
    }
  empty[空列测试]
  done[已完成]
    k4[第三批图表合入主干]@{ ticket: "ARC-605", priority: "Very Low" }
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout kanban failed: %v", err)
	}
	if d.Kind != "kanban" {
		t.Fatalf("Kind = %q, want kanban", d.Kind)
	}
	wantLabels := []string{"FreeFolio v1.2 迭代看板", "待规划", "进行中", "空列测试", "已完成", "ARC-610", "ARC-612", "Very High", "林川"}
	for _, want := range wantLabels {
		found := false
		for _, lb := range d.Labels {
			if strings.Contains(lb.Text, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected kanban label %q", want)
		}
	}
	for _, lb := range d.Labels {
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
			t.Errorf("kanban label %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
		}
	}
	svg := ExportSVG(d, testStyle(), "看板图")
	if !strings.Contains(svg, `aria-label="看板图"`) || !strings.Contains(svg, "ARC-612") {
		t.Fatalf("exported kanban SVG missing expected markup")
	}

	// 6+ columns wrap cleanly into 2 board rows instead of shrinking to tiny slivers.
	srcMany := `kanban
  c1[Col 1]
    t1[Task 1]
  c2[Col 2]
    t2[Task 2]
  c3[Col 3]
    t3[Task 3]
  c4[Col 4]
    t4[Task 4]
  c5[Col 5]
    t5[Task 5]
  c6[Col 6]
    t6[Task 6]
`
	dm, err := ParseAndLayout(srcMany, nil)
	if err != nil {
		t.Fatalf("6-column kanban failed: %v", err)
	}
	if dm.W > 1050 {
		t.Errorf("expected 6-column kanban to wrap into 2 rows, got wide width %.1f", dm.W)
	}
	if dm.H < 260 {
		t.Errorf("expected 6-column kanban to have 2 row heights, got H=%.1f", dm.H)
	}
}

func TestKanbanMultilineCommaFreeApostropheShapesAndTones(t *testing.T) {
	src := `kanban
  col1[未完成]
    t1[多行元信息不带逗号]@{
      ticket: ARC-703
      assigned: '林川'
      priority: 'Very High'
    }
    t2[含撇号负责人]@{ assigned: O'Brien, priority: High }
    t2b[/api/login 返回 500]@{ ticket: X;1, assigned: 张三; 李四, priority: High }
    t2c[/a/]
    t2d[(P0) 修复登录]
    t2e[[前端] 修复登录]
  col2[Incomplete]
    t3((圆形任务))
    t4{{六边形任务}}
    t5([胶囊任务])
    t5b)云朵卡片(
    t5c))爆炸卡片((
    t6["` + "`支持 **粗体** 与 `code``" + `"]
    Fix bug (urgent)
  col3[阶段三]
    t7[普通任务]
  col4[Inactive]
    t8[归档]
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout kanban variants failed: %v", err)
	}
	wantLabels := []string{
		"ARC-703", "林川", "Very High", "O'Brien", "High",
		"/api/login 返回 500", "X;1", "张三; 李四", "/a/", "(P0) 修复登录", "[前端] 修复登录",
		"圆形任务", "六边形任务", "胶囊任务", "云朵卡片", "爆炸卡片", "支持 粗体 与 code", "Fix bug (urgent)",
	}
	for _, want := range wantLabels {
		found := false
		for _, lb := range d.Labels {
			if strings.Contains(lb.Text, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected label %q", want)
		}
	}
	// Verify column semantic tones: negated words -> gray, fallback col3 -> not green/red.
	if got := kanbanColumnTone("未完成", 0); got != toneGray {
		t.Errorf("kanbanColumnTone(未完成) = %d, want toneGray (%d)", got, toneGray)
	}
	if got := kanbanColumnTone("Incomplete", 1); got != toneGray {
		t.Errorf("kanbanColumnTone(Incomplete) = %d, want toneGray (%d)", got, toneGray)
	}
	if got := kanbanColumnTone("Inactive", 2); got != toneGray {
		t.Errorf("kanbanColumnTone(Inactive) = %d, want toneGray (%d)", got, toneGray)
	}
	if got := kanbanColumnTone("阶段三", 2); got == toneGreen || got == toneRed {
		t.Errorf("fallback column 3 tone = %d, should avoid semantic green/red", got)
	}
	if got := kanbanColumnTone("已完成", 0); got != toneGreen {
		t.Errorf("kanbanColumnTone(已完成) = %d, want toneGreen (%d)", got, toneGreen)
	}
	if got := kanbanColumnTone("Active", 0); got != toneBlue {
		t.Errorf("kanbanColumnTone(Active) = %d, want toneBlue (%d)", got, toneBlue)
	}
}

func TestKanbanErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"empty", "kanban\n", "line 1: kanban diagram has no columns"},
		{"empty_with_leading_blanks_and_comment", "\n\n%% comment\nkanban\n", "line 4: kanban diagram has no columns"},
		{"unclosed_meta_eof", "kanban\n  todo[Todo]\n    t1[Task]@{ ticket: 'A-1'\n", "line 3: unclosed kanban metadata"},
		{"unclosed_meta_middle_with_meta", "kanban\n  a[待办]\n    t1[任务一]@{ ticket: \"A-1\"\n    t2[任务二]@{ ticket: \"A-2\" }\n    t3[任务三]\n", "line 3: unclosed kanban metadata"},
		{"unclosed_meta_middle_plain", "kanban\n  a[待办]\n    t1[任务一]@{ ticket: \"A-1\"\n    t2[任务二]\n    t3[任务三]@{ ticket: \"A-3\" }\n", "line 3: unclosed kanban metadata"},
		{"unclosed_meta_middle_colon", "kanban\n  a[待办]\n    t1[任务一]@{ ticket: \"A-1\"\n    t2[修复: 登录]\n    t3[任务三]@{ ticket: \"A-3\" }\n", "line 3: unclosed kanban metadata"},
		{"unclosed_bracket", "kanban\n  a[待办\n", "line 2: unclosed bracket"},
		{"unclosed_round", "kanban\n  a[待办]\n    t1((Round)\n", "line 3: unclosed bracket"},
		{"bad_meta", "kanban\n  todo[Todo]\n    t1[Task]@{ badentry }\n", "line 3: invalid kanban metadata"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAndLayout(tc.src, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}
