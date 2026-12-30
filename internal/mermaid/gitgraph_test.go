package mermaid

import (
	"strings"
	"testing"
)

func TestGitGraphFullWorkflowAndSVG(t *testing.T) {
	src := `---
title: Release Flow
---
gitGraph
    commit id: "init" tag: "v1.0.0"
    branch develop order: 2
    checkout develop
    commit id: "core-api"
    branch feat/charts order: 3
    checkout feat/charts
    commit id: "sankey"
    commit id: "pie-ui" type: HIGHLIGHT
    checkout develop
    commit id: "revert-wip" type: REVERSE
    merge feat/charts id: "merge-charts"
    checkout main
    branch hotfix order: 1
    checkout hotfix
    commit id: "fix-pdf"
    checkout main
    merge hotfix tag: "v1.0.1"
    checkout develop
    cherry-pick id: "fix-pdf"
    checkout main
    merge develop tag: "v1.1.0"
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout gitGraph failed: %v", err)
	}
	if d.Kind != "gitgraph" {
		t.Fatalf("Kind = %q, want gitgraph", d.Kind)
	}
	if len(d.Shapes) != 10 {
		t.Fatalf("len(Shapes) = %d, want 10 commits", len(d.Shapes))
	}
	// 9 primary/branch edges + 3 merge secondary edges + 1 cherry-pick dashed edge = 13 paths.
	if len(d.Paths) != 13 {
		t.Fatalf("len(Paths) = %d, want 13", len(d.Paths))
	}
	// Verify hover hit-testing finds first commit.
	c0 := d.Shapes[0]
	if hit := d.FlowNodeAt(c0.X+c0.W/2, c0.Y+c0.H/2); hit != 1 {
		t.Fatalf("FlowNodeAt(init) = %d, want 1", hit)
	}
	// Verify branch ordering respected `order:` (hotfix between main and develop).
	var mainY, hotfixY, devY float32
	for _, lb := range d.Labels {
		switch lb.Text {
		case "main":
			mainY = lb.Y
		case "hotfix":
			hotfixY = lb.Y
		case "develop":
			devY = lb.Y
		}
	}
	if !(mainY < hotfixY && hotfixY < devY) {
		t.Fatalf("branch lane order violated: main=%.1f hotfix=%.1f develop=%.1f", mainY, hotfixY, devY)
	}
	// Verify expected labels & tags emitted.
	for _, want := range []string{"Release Flow", "main", "develop", "feat/charts", "hotfix", "init", "v1.0.0", "v1.0.1", "v1.1.0", "cp:fix-pdf"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected label %q", want)
		}
	}
	// Verify SVG export contains dashed cherry-pick / lane lines and tags.
	svg := ExportSVG(d, styleForTest(Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", CardLine: "#DADDE2",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}), "git")
	if !strings.Contains(svg, `stroke-dasharray="4 3"`) || !strings.Contains(svg, "v1.1.0") {
		t.Fatalf("unexpected gitGraph SVG:\n%s", svg)
	}
}

func TestGitGraphVerticalOrientationsAndBounds(t *testing.T) {
	for _, dir := range []string{"TB:", "BT:"} {
		t.Run(dir, func(t *testing.T) {
			src := "gitGraph " + dir + "\n" +
				"  commit id: \"c1\" tag: \"v1\"\n" +
				"  branch dev\n" +
				"  commit id: \"c2\"\n" +
				"  checkout main\n" +
				"  merge dev id: \"m1\"\n"
			d, err := ParseAndLayout(src, nil)
			if err != nil {
				t.Fatalf("gitGraph %s failed: %v", dir, err)
			}
			if d.Kind != "gitgraph" || d.W <= 0 || d.H <= 0 {
				t.Fatalf("unexpected size for %s: %.1fx%.1f", dir, d.W, d.H)
			}
			if dir == "TB:" && !(d.Shapes[0].Y < d.Shapes[2].Y) {
				t.Fatalf("TB should flow downward: c0.Y=%.1f c2.Y=%.1f", d.Shapes[0].Y, d.Shapes[2].Y)
			}
			if dir == "BT:" && !(d.Shapes[0].Y > d.Shapes[2].Y) {
				t.Fatalf("BT should flow upward: c0.Y=%.1f c2.Y=%.1f", d.Shapes[0].Y, d.Shapes[2].Y)
			}
			for i, lb := range d.Labels {
				if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
					t.Fatalf("label %d %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", i, lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
				}
			}
		})
	}
}

func TestGitGraphErrorCasesAndOriginalLineNumbers(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{"empty", "gitGraph\n%% comment\n", "no commits"},
		{"dup_branch", "gitGraph\n  commit\n  branch dev\n  branch dev\n", "line 4:"},
		{"unknown_checkout", "gitGraph\n  commit\n  checkout nope\n", "line 3:"},
		{"self_merge", "gitGraph\n  commit\n  merge main\n", "line 3:"},
		{"unknown_cherry", "gitGraph\n  commit id: \"a\"\n  cherry-pick id: \"missing\"\n", "line 3:"},
		{"dup_commit_id", "gitGraph\n  commit id: \"a\"\n  commit id: \"a\"\n", "line 3:"},
		{"bad_type", "gitGraph\n  commit type: BOGUS\n", "line 2:"},
		{"bad_cmd_with_offset", "---\ntitle: T\n---\ngitGraph\n\n%% note\n  commit\n  rebase main\n", "line 8:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAndLayout(tc.src, nil)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestGitGraphVerticalLongTagStaysInsideBounds(t *testing.T) {
	src := `gitGraph TB:
    commit id: "init"
    branch feature/auth-login
    commit id: "feature-auth-token-refresh-v2" tag: "v2.0.0-beta.1+build.20261228"
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout vertical gitGraph failed: %v", err)
	}
	for i, op := range d.Ops {
		if op.Verbs == nil {
			if op.X < -0.5 || op.Y < -0.5 || op.X+op.W > d.W+0.5 || op.Y+op.H > d.H+0.5 {
				t.Fatalf("op %d rect (%.1f,%.1f %.1fx%.1f) overflows canvas %.1fx%.1f", i, op.X, op.Y, op.W, op.H, d.W, d.H)
			}
		}
	}
	for i, lb := range d.Labels {
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
			t.Fatalf("label %d %q (%.1f,%.1f %.1fx%.1f) overflows canvas %.1fx%.1f", i, lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
		}
	}
}

func TestGitGraphMiddleTruncationPreservesSuffix(t *testing.T) {
	src := `gitGraph
    commit id: "feature-auth-token-refresh-v2"
    commit id: "feature-auth-token-refresh-v3"
    commit id: "feature-auth-token-refresh-v4"
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	seen := map[string]bool{}
	for _, lb := range d.Labels {
		if lb.Shape > 0 {
			seen[lb.Text] = true
		}
	}
	if len(seen) != 3 {
		t.Fatalf("expected 3 distinct truncated commit labels, got %v", seen)
	}
	for _, suf := range []string{"v2", "v3", "v4"} {
		found := false
		for txt := range seen {
			if strings.HasSuffix(txt, suf) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("truncated labels %v lost distinguishing suffix %q", seen, suf)
		}
	}
}

func TestGitGraphMainBranchNameAndCommitMsgSyntax(t *testing.T) {
	src := `%%{init: {'gitGraph': {'mainBranchName': 'trunk'}}}%%
gitGraph
    commit "initial import"
    commit id: "a1" msg: "add core parser"
    branch dev
    commit id: "b1"
    checkout trunk
    merge dev tag: "v1.0"
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("gitGraph with mainBranchName and msg failed: %v", err)
	}
	hasTrunk, hasMain := false, false
	for _, lb := range d.Labels {
		if lb.Text == "trunk" {
			hasTrunk = true
		}
		if lb.Text == "main" {
			hasMain = true
		}
	}
	if !hasTrunk || hasMain {
		t.Fatalf("expected trunk branch pill without main, hasTrunk=%v hasMain=%v", hasTrunk, hasMain)
	}

	// Frontmatter YAML config form of mainBranchName.
	fmSrc := `---
config:
  gitGraph:
    mainBranchName: trunk
---
gitGraph
    commit id: "c1"
    branch feat
    commit id: "c2"
    checkout trunk
    merge feat
`
	dFM, err := ParseAndLayout(fmSrc, nil)
	if err != nil {
		t.Fatalf("gitGraph with frontmatter mainBranchName failed: %v", err)
	}
	foundTrunk := false
	for _, lb := range dFM.Labels {
		if lb.Text == "trunk" {
			foundTrunk = true
		}
		if lb.Text == "main" {
			t.Fatal("unexpected main branch pill when frontmatter sets mainBranchName: trunk")
		}
	}
	if !foundTrunk {
		t.Fatal("missing trunk branch pill from frontmatter mainBranchName")
	}
}
