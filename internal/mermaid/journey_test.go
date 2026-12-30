package mermaid

import (
	"strings"
	"testing"
)

func TestJourneySectionsScoresActorsAndSVG(t *testing.T) {
	src := `journey
    title 新用户首次体验 FreeFolio 写作旅程
    section 发现与启动
      下载并打开应用: 5: 写作者
      新建本地空间: 4: 写作者, 系统
    section 撰写与排版
      输入 / 插入 Mermaid 图表: 5: 写作者
      配置双链与多维数据库: 3: 写作者
      排查导入格式错乱: 2: 写作者, 团队成员
    section 导出与分享
      一键导出矢量 PDF: 5: 写作者, 团队成员
      同步到 Git 仓库: 4: 写作者, 系统
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout journey failed: %v", err)
	}
	if d.Kind != "journey" {
		t.Fatalf("Kind = %q, want journey", d.Kind)
	}
	if d.W < 600 || d.H < 300 {
		t.Fatalf("unexpected journey size: %.1fx%.1f", d.W, d.H)
	}

	for _, want := range []string{"新用户首次体验 FreeFolio 写作旅程", "发现与启动", "撰写与排版", "导出与分享", "写作者", "系统", "团队成员", "5", "2"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected journey label %q", want)
		}
	}

	// Verify English words ("Mermaid", "PDF") are never broken mid-word across lines.
	for _, lb := range d.Labels {
		if strings.Contains(lb.Text, "插入") && !strings.Contains(lb.Text, "Mermaid") {
			t.Errorf("journey wrapped 'Mermaid' mid-word: %q", lb.Text)
		}
		if strings.Contains(lb.Text, "导出矢量") && !strings.Contains(lb.Text, "PDF") {
			t.Errorf("journey wrapped 'PDF' mid-word: %q", lb.Text)
		}
	}

	// Verify all labels stay inside diagram bounds.
	for i, lb := range d.Labels {
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
			t.Fatalf("label %d %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", i, lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
		}
	}

	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", Card: "#FFFFFF", CardLine: "#DADDE2",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}), "journey")
	if !strings.Contains(svg, "发现与启动") || !strings.Contains(svg, "C") {
		t.Fatalf("unexpected journey SVG:\n%s", svg)
	}
}

func TestJourneySectionlessActorlessColonInTaskAndErrors(t *testing.T) {
	src := `journey
    Step 1: Open editor: 5
    Step 2: Write draft: 1: Alice
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("sectionless journey failed: %v", err)
	}
	foundStep1 := false
	for _, lb := range d.Labels {
		if strings.Contains(lb.Text, "Step 1") {
			foundStep1 = true
			break
		}
	}
	if !foundStep1 {
		t.Fatalf("missing task with colon in title, labels=%+v", d.Labels)
	}

	cases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{"empty", "journey\n  title Empty\n", "no tasks"},
		{"no_colon", "journey\n  Just a task\n", "line 2:"},
		{"bad_score", "journey\n\n%% comment\n  Task: nope: Alice\n", "line 4:"},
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

func TestJourneyLongTitleLongActorAndHyphenWrapStayInBounds(t *testing.T) {
	// High 4: Single-task journey with a long title or long actor name must fit inside [0, d.W].
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "long_title",
			src:  "journey\n    title 新成员加入团队第一天从领取电脑到提交第一个 Pull Request 的完整体验旅程\n    打开: 4: 用户\n",
		},
		{
			name: "long_actor",
			src:  "journey\n    title 短标题\n    section 甲\n      打开: 4: Platform Reliability Engineering On-call Lead, 用户\n",
		},
		{
			name: "hyphen_wrap",
			src:  "journey\n    title 长任务名\n    section 写作\n      Internationalization-and-localization configuration walkthrough: 2: 用户\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseAndLayout(tc.src, nil)
			if err != nil {
				t.Fatalf("ParseAndLayout failed: %v", err)
			}
			for _, lb := range d.Labels {
				tw, _ := defaultMeasure(lb.Text, lb.Size, lb.Bold)
				if lb.X < -0.5 || lb.Y < -0.5 || lb.X+max(lb.W, tw) > d.W+1 {
					t.Errorf("label %q (X=%.1f W=%.1f tw=%.1f) overflows diagram W=%.1f", lb.Text, lb.X, lb.W, tw, d.W)
				}
				if tc.name == "hyphen_wrap" && strings.Contains(lb.Text, "localization") {
					if !strings.Contains(lb.Text, "configuration") || !strings.Contains(lb.Text, "walkthrough") {
						t.Errorf("expected hyphen/word wrap to keep localization/configuration/walkthrough intact: %q", lb.Text)
					}
				}
			}
		})
	}

	// Low 1: Long hyphenated word Internationalization-and-localization breaks at '-' instead of mid-word.
	srcIntl := `journey
    title 单任务加长标题
    Internationalization-and-localization: 3: 用户
`
	di, err := ParseAndLayout(srcIntl, nil)
	if err != nil {
		t.Fatalf("intl journey failed: %v", err)
	}
	found := false
	for _, lb := range di.Labels {
		if strings.Contains(lb.Text, "International") {
			found = true
			if !strings.Contains(lb.Text, "Internationalization") || !strings.Contains(lb.Text, "localization") {
				t.Errorf("expected Internationalization-and-localization to break at hyphen, got %q", lb.Text)
			}
		}
	}
	if !found {
		t.Fatalf("missing Internationalization task label in %+v", di.Labels)
	}
}
