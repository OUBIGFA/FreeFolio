package mermaid

import (
	"strings"
	"testing"
)

func TestRadarPolygonCircleNamedValuesAndSVG(t *testing.T) {
	src := `radar-beta
    title 桌面编辑器架构方案评估
    axis perf["渲染性能"], mem["内存控制"], offline["离线体验"], privacy["数据隐私"], ext["插件扩展"], start["启动速度"]
    curve freefolio["FreeFolio 原生 Go"]{95, 92, 98, 96, 78, 94}
    curve electron["Electron 方案"]{perf: 74, mem: 52, offline: 86, privacy: 84, ext: 94, start: 58}
    max 100
    min 0
    ticks 5
    graticule polygon
    showLegend true
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout radar failed: %v", err)
	}
	if d.Kind != "radar" {
		t.Fatalf("Kind = %q, want radar", d.Kind)
	}
	if d.W <= 300 || d.H <= 300 {
		t.Fatalf("unexpected radar dimensions: %.1fx%.1f", d.W, d.H)
	}
	// Verify all labels stay inside diagram bounds.
	for _, lb := range d.Labels {
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
			t.Errorf("radar label %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
		}
	}
	svg := ExportSVG(d, testStyle(), "雷达图")
	if !strings.Contains(svg, `aria-label="雷达图"`) || !strings.Contains(svg, "渲染性能") || !strings.Contains(svg, "FreeFolio 原生 Go") {
		t.Fatalf("exported radar SVG missing expected text")
	}

	// Standard "radar" keyword, circle graticule, showLegend false, out-of-range auto-clamping.
	srcCirc := `radar
    axis a["Speed"], b["Quality"], c["Reliability"], d["Usability"]
    curve s1["Alpha"]{120, 80, 90, 70}
    max 100
    min 0
    graticule circle
    showLegend false
`
	dc, err := ParseAndLayout(srcCirc, nil)
	if err != nil {
		t.Fatalf("circle radar failed: %v", err)
	}
	for _, lb := range dc.Labels {
		if lb.Text == "Alpha" {
			t.Errorf("legend label Alpha should be hidden when showLegend false")
		}
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > dc.W+0.5 || lb.Y+lb.H > dc.H+0.5 {
			t.Errorf("circle radar label %q overflows bounds", lb.Text)
		}
	}
	// Verify auto-expanded scale (120) keeps all polygon vertices inside canvas bounds.
	for _, op := range dc.Ops {
		for _, v := range op.Verbs {
			nPts := 1
			if v.Op == 'C' {
				nPts = 3
			} else if v.Op == 'Z' {
				nPts = 0
			}
			for _, pt := range v.P[:nPts] {
				if pt[0] < 0 || pt[1] < 0 || pt[0] > dc.W || pt[1] > dc.H {
					t.Errorf("radar vertex (%.1f,%.1f) escaped canvas %.1fx%.1f", pt[0], pt[1], dc.W, dc.H)
				}
			}
		}
	}
	// Verify tick labels do not use opaque pills that cut through data curves.
	for _, lb := range d.Labels {
		if lb.Pill {
			t.Errorf("radar label %q should not use opaque Pill backdrop", lb.Text)
		}
	}

	// Multi-line curves, colon header, and unquoted apostrophes in axis labels.
	srcMulti := `radar-beta:
    axis a[User's App], b[Bob's Plan], c[Core]
    curve s1["Plan A"]{
      80,
      90,
      70
    }
    curve s2["Plan B"]{
      a: 60
      b: 75
      c: 85
    }
`
	dm, err := ParseAndLayout(srcMulti, nil)
	if err != nil {
		t.Fatalf("multiline radar failed: %v", err)
	}
	if dm.Kind != "radar" {
		t.Fatalf("Kind = %q, want radar", dm.Kind)
	}
}

func TestRadarErrorsPreserveOriginalLineNumbers(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"empty", "radar-beta\n", "line 1: radar diagram has no axes or curves"},
		{"no_axes", "radar-beta\n  curve a{1,2,3}\n", "line 1: radar diagram has no axes"},
		{"too_few_axes", "radar-beta\n  axis a, b\n  curve c{1, 2}\n", "line 2: radar diagram requires at least 3 axes"},
		{"no_curves", "radar-beta\n  axis a, b, c\n", "line 1: radar diagram has no curves"},
		{"count_mismatch", "\nradar-beta\n  axis a, b, c\n  curve c1{1, 2}\n", "line 4:"},
		{"unknown_axis", "radar-beta\n  axis a, b, c\n  curve c1{a: 1, z: 2}\n", "line 3:"},
		{"multiline_unknown_axis", "radar-beta\n  axis a, b, c\n  curve c1{\n    a: 1\n    z: 2\n    c: 3\n  }\n", "line 5: curve \"c1\" references unknown axis \"z\""},
		{"multiline_bad_number", "radar-beta\n  axis a, b, c\n  curve c1{\n    10,\n    x,\n    30\n  }\n", "line 5: invalid curve value \"x\""},
		{"missing_named_axis", "radar-beta\n  axis a, b, c, d\n  curve c1{a: 1, b: 2}\n", "line 3: curve \"c1\" missing value for axis \"c\""},
		{"unclosed_multiline_curve", "radar-beta\n  axis a, b, c\n  curve c1{\n    1, 2, 3\n  max 100\n", "line 3: unclosed curve block"},
		{"min_ge_max", "radar-beta\n  axis a, b, c\n  curve c1{10, 20, 30}\n  min 50\n  max 20\n", "line 5: radar min"},
		{"bad_graticule", "radar-beta\n  axis a, b, c\n  curve c1{1, 2, 3}\n  graticule star\n", "line 4:"},
		{"bad_number", "radar-beta\n  axis a, b, c\n  curve c1{1, abc, 3}\n", "line 3:"},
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
