package editor

import (
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestPastedFormulaAndEscapes(t *testing.T) {
	const html = "<table><tr><td><span class=\"katex\"><span><math><semantics><mi>x</mi><annotation encoding=\"application/x-tex\">x^2</annotation></semantics></math></span><span>x2</span></span></td><td>\\[y^2\\]</td></tr></table>"
	table := ImportHTML(html).Blocks[0]
	row := table.Children[0].Children
	if row[0].Text() != "$x^2$" || row[1].Text() != "$y^2$" {
		t.Fatal(row[0].Text(), row[1].Text())
	}
	pasted := tabTable("A\tB\n\\(x^2\\)\t\\[y^2\\]\n")
	for i, want := range []string{"$x^2$", "$y^2$"} {
		if got := pasted.Blocks[0].Children[1].Children[i].Text(); got != want {
			t.Fatal(got)
		}
	}
	e := New("")
	const path = `C:\Docs\notes\file.txt`
	e.ReplaceText(nil, path)
	if got := ExportMarkdown(e.Doc); strings.TrimSpace(got) != path {
		t.Fatal(got)
	}
}

func TestVisualSpacingAndLatin(t *testing.T) {
	spans, font := readingSpans([]ui.Span{{Text: "中文ABC测试"}}, ui.Font{Family: "Georgia, MiSans", Size: 16}, true)
	if len(spans) != 3 || font.Family != "MiSans" || spans[0].Font != "" || spans[1].Font != "Georgia" || spans[2].Font != "" || spans[1].Size <= 16 || spans[1].PaddingStart == 0 || spans[2].PaddingStart == 0 {
		t.Fatal(spans, font)
	}
	if spans[0].Text+spans[1].Text+spans[2].Text != "中文ABC测试" {
		t.Fatal("changed source")
	}
}

func TestManualMarksWithPairingOff(t *testing.T) {
	e := New("")
	e.noAutoPair = true
	for _, r := range "**bold**" {
		e.ReplaceText(nil, string(r))
	}
	if e.Doc.Blocks[0].Text() != "bold" || !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal(e.Doc.Blocks[0].Runs)
	}
}

func TestEmptyListItemMarkdownRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		source, edited string
	}{
		{"- first\n- \n", "- first\n- next\n"},
		{"- first\n-\n- last\n", "- first\n- next\n- last\n"},
		{"- parent\n  - first\n  - \n", "- parent\n  - first\n  - next\n"},
		{"1. first\n2. \n", "1. first\n2. next\n"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			e, tt := newTester(tc.source)
			focus(e, tt)
			pos := -1
			for _, leaf := range e.Doc.Leaves() {
				if isList(leaf.Block.Kind) && leaf.Block.Text() == "" {
					pos = leaf.Start
					break
				}
			}
			if pos < 0 {
				t.Fatalf("missing empty list item: %v", e.Doc.PlainText())
			}
			e.SetSelection(pos, pos)
			tt.Type("next")
			if got := ExportMarkdown(e.Doc); got != tc.edited {
				t.Fatalf("edited list: %q, want %q", got, tc.edited)
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			if got := ExportMarkdown(e.Doc); got != tc.source {
				t.Fatalf("undo: %q, want %q", got, tc.source)
			}
		})
	}
}

func TestLiveEscapeRetry(t *testing.T) {
	for _, ch := range []string{"#", "*", "$", "\\", "`", "|", "^"} {
		for _, sep := range []string{" ", "\n"} {
			name := "space"
			if sep == "\n" {
				name = "enter"
			}
			t.Run(ch+"/"+name, func(t *testing.T) {
				e, tt := newTester("")
				focus(e, tt)
				src := "\\" + ch
				typeKeys(tt, src)
				tt.Key(0, ui.KeyBackspace)
				if e.Text() != src {
					t.Fatalf("Backspace restored %q, want %q", e.Text(), src)
				}
				if sep == " " {
					tt.Type(" ")
				} else {
					tt.Key(0, ui.KeyEnter)
				}
				want := ch + sep
				if e.Text() != want || e.Caret != 2 || e.Anchor != e.Caret || e.Doc.Blocks[0].Kind != "paragraph" {
					t.Fatalf("retry got %q at %d, want %q in prose", e.Text(), e.Caret, want)
				}
				if ch == "$" && !e.Doc.Blocks[0].Runs[0].Style.NoMath {
					t.Fatal("retry lost literal dollar")
				}
				tt.Key(ui.Cmd, ui.KeyZ)
				if e.Text() != src || e.Caret != 2 {
					t.Fatalf("undo retry got %q at %d", e.Text(), e.Caret)
				}
				tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
				if e.Text() != want {
					t.Fatalf("redo retry got %q", e.Text())
				}
			})
		}
	}
}
