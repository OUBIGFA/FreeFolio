package mermaid

import (
	"reflect"
	"strings"
	"testing"
)

func TestScanMathSpans(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []MathSpan
	}{
		{
			name: "display_mathcal",
			in:   `$$\mathcal{F}(x)+x$$`,
			want: []MathSpan{{Start: 0, End: 20, Source: `\mathcal{F}(x)+x`, Display: true}},
		},
		{
			name: "inline_mixed_cjk",
			in:   `输入 $x \in \mathbb{R}^n$ 输出`,
			want: []MathSpan{{Start: 7, End: 27, Source: `x \in \mathbb{R}^n`, Display: false}},
		},
		{
			name: "multiple_spans",
			in:   `$$a$$ 到 $$b$$ 与 $c+d$`,
			want: []MathSpan{
				{Start: 0, End: 5, Source: "a", Display: true},
				{Start: 10, End: 15, Source: "b", Display: true},
				{Start: 20, End: 25, Source: "c+d", Display: false},
			},
		},
		{
			name: "multiline_display_matrix",
			in:   "$$\n\\begin{pmatrix}\n1 & 2 \\\\\n3 & 4\n\\end{pmatrix}\n$$",
			want: []MathSpan{{Start: 0, End: 50, Source: "\\begin{pmatrix}\n1 & 2 \\\\\n3 & 4\n\\end{pmatrix}", Display: true}},
		},
		{
			name: "escaped_dollar_and_trailing_double_backslash",
			in:   `$$\$100 + a\\$$ and $x\$y$`,
			want: []MathSpan{
				{Start: 0, End: 15, Source: `\$100 + a\\`, Display: true},
				{Start: 20, End: 26, Source: `x\$y`, Display: false},
			},
		},
		{
			name: "currency_and_non_math_ignored",
			in:   `Price $100, from $5 to $10, cost $ 5 + $ 3, \$x\$, $$$, $$$$`,
			want: nil,
		},
		{
			name: "unclosed_display_math_ignored",
			in:   `$$unclosed formula`,
			want: nil,
		},
		{
			name: "mismatched_open_double_close_single",
			in:   `$$a$`,
			want: nil,
		},
		{
			name: "mismatched_open_single_close_double",
			in:   `$a$$`,
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ScanMathSpans(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ScanMathSpans(%q) =\n%#v\nwant:\n%#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestMermaidMathParsingAcrossDiagramTypes(t *testing.T) {
	// Issue #446 exact ResNet residual block diagram.
	issue446 := `graph TD
    X["x"] -->|"输入"| W1["weight layer"]
    W1 -->|"ReLU"| W2["weight layer"]
    W2 -->|"$$\mathcal{F}(x)$$"| ADD(("+"))

    X -.->|"x<br>identity"| ADD
    ADD -->|"ReLU输出"| OUT["$$\mathcal{F}(x)+x$$"]`

	diag, err := ParseAndLayout(issue446, nil)
	if err != nil {
		t.Fatalf("issue #446 diagram failed: %v", err)
	}
	assertDiagramBounds(t, diag)
	gotLabels := map[string]Role{}
	for _, lb := range diag.Labels {
		gotLabels[lb.Text] = lb.Role
	}
	if role, ok := gotLabels[`$$\mathcal{F}(x)$$`]; !ok || role != RoleEdgeLabel {
		t.Fatalf("missing edge math label: labels=%v", gotLabels)
	}
	if role, ok := gotLabels[`$$\mathcal{F}(x)+x$$`]; !ok || role != RoleNode {
		t.Fatalf("missing node math label: labels=%v", gotLabels)
	}
	if _, ok := gotLabels["x\nidentity"]; !ok {
		t.Fatalf("expected <br> label outside math to remain multi-line: labels=%v", gotLabels)
	}

	// TeX commands starting with \n (\neq, \nabla, \nu), pipes |x| inside math
	// edge labels, and multi-line display math blocks (both quoted and unquoted).
	trickyFlow := `flowchart TD
    A["$$\alpha \neq \beta$$<br>说明"] -->|"$$\|x\|_2 \neq 0$$"| B["$$
    \begin{pmatrix}
    1 & 0 \\
    0 & 1
    \end{pmatrix}
    $$"]
    B -->|$$|y|$$| C[$$
    \nabla f(x) = 0
    $$]`
	flowDiag, err := ParseAndLayout(trickyFlow, nil)
	if err != nil {
		t.Fatalf("tricky math flowchart failed: %v", err)
	}
	assertDiagramBounds(t, flowDiag)
	wantSub := []string{
		"$$\\alpha \\neq \\beta$$\n说明",
		`$$\|x\|_2 \neq 0$$`,
		"$$\n\\begin{pmatrix}\n1 & 0 \\\\\n0 & 1\n\\end{pmatrix}\n$$",
		`$$|y|$$`,
		"$$\n\\nabla f(x) = 0\n$$",
	}
	found := map[string]bool{}
	// A node's title and details are separate labels of one shape.
	texts := map[int]string{}
	for _, lb := range flowDiag.Labels {
		if lb.Shape == 0 {
			found[lb.Text] = true
		} else if texts[lb.Shape] == "" {
			texts[lb.Shape] = lb.Text
		} else {
			texts[lb.Shape] += "\n" + lb.Text
		}
	}
	for _, text := range texts {
		found[text] = true
	}
	for _, want := range wantSub {
		if !found[want] {
			t.Fatalf("missing expected flowchart math label %q\ngot labels: %v", want, found)
		}
	}

	// Sequence diagram with \; inside math and long note containing math that wraps.
	seqSrc := `sequenceDiagram
    participant A as "Encoder $E_\theta$"
    participant B as "Decoder $D_\phi$"
    A->>B: $$a \; \neq \; b$$
    Note over A,B: Compute $$\mathcal{F}(x) + x$$ and $$\nabla \mathcal{L}$$ cleanly`
	seqDiag, err := ParseAndLayout(seqSrc, nil)
	if err != nil {
		t.Fatalf("sequence math diagram failed: %v", err)
	}
	assertDiagramBounds(t, seqDiag)
	var sawMsg, sawNote bool
	for _, lb := range seqDiag.Labels {
		if lb.Text == `$$a \; \neq \; b$$` {
			sawMsg = true
		}
		if lb.Role == RoleNote {
			sawNote = true
			// Wrapping must never break inside a $$...$$ math span.
			for _, ln := range strings.Split(lb.Text, "\n") {
				if strings.Count(ln, "$$")%2 != 0 {
					t.Fatalf("sequence note wrapping split math delimiter across lines: %q", lb.Text)
				}
			}
		}
	}
	if !sawMsg || !sawNote {
		t.Fatalf("sequence math missing msg=%v note=%v", sawMsg, sawNote)
	}

	// State diagram with colon inside math transition label.
	stateSrc := `stateDiagram-v2
    state "$$\alpha \neq 0$$" as S1
    S1 --> S2 : $$f: X \to Y$$`
	stateDiag, err := ParseAndLayout(stateSrc, nil)
	if err != nil {
		t.Fatalf("state math diagram failed: %v", err)
	}
	assertDiagramBounds(t, stateDiag)
	stateLabels := map[string]bool{}
	for _, lb := range stateDiag.Labels {
		stateLabels[lb.Text] = true
	}
	if !stateLabels[`$$\alpha \neq 0$$`] || !stateLabels[`$$f: X \to Y$$`] {
		t.Fatalf("state math labels lost: %v", stateLabels)
	}

	// Timeline with colon inside math and narrow wrapping keeping math atomic.
	tlSrc := `timeline
    title Loss $$\mathcal{L}$$
    v1.0 : Mapping $f: X \to Y$ with $$\mathcal{F}(x) + x + \nabla f(x)$$`
	tlDiag, err := ParseAndLayout(tlSrc, nil)
	if err != nil {
		t.Fatalf("timeline math diagram failed: %v", err)
	}
	assertDiagramBounds(t, tlDiag)
	var sawColonMath bool
	for _, lb := range tlDiag.Labels {
		if strings.Contains(lb.Text, `$f: X \to Y$`) {
			sawColonMath = true
		}
		for _, ln := range splitLinesOutsideMath(lb.Text) {
			if strings.Count(ln, "$$")%2 != 0 {
				t.Fatalf("timeline wrapping split $$ math across lines: %q", lb.Text)
			}
		}
	}
	if !sawColonMath {
		t.Fatalf("timeline split colon inside inline math: labels=%+v", tlDiag.Labels)
	}
}
