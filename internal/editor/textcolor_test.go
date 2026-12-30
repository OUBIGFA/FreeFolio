package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// The selection bar's highlighter sets the text's color and background, as
// AFFiNE's does, and Markdown keeps both.
func TestTextColorPanelSetsColorAndBackground(t *testing.T) {
	e, tt := newTester("Plain colored text")
	focus(e, tt)
	e.SetSelection(6, 13)
	tt.Frame()
	if err := tt.Click("颜色与背景"); err != nil {
		t.Fatal(err)
	}
	if !e.colorPanel || !tt.HasText("默认颜色") || !tt.HasText("默认背景") {
		t.Fatalf("picker not open: %q", tt.Texts())
	}
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	if e.colorPanel {
		t.Fatal("picker stayed open after a choice")
	}
	tt.Frame()
	if err := tt.Click("颜色与背景"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("浅黄"); err != nil {
		t.Fatal(err)
	}
	r := e.Doc.Blocks[0].Runs[1]
	if r.Text != "colored" || r.Style.Color != "red" || r.Style.Background != "light-yellow" {
		t.Fatalf("styled runs %+v", e.Doc.Blocks[0].Runs)
	}
	round := ImportMarkdown(ExportMarkdown(e.Doc))
	if s := round.Blocks[0].Runs[1].Style; s.Color != "red" || s.Background != "light-yellow" {
		t.Fatalf("Markdown lost the colors: %+v", round.Blocks[0].Runs)
	}
	// The defaults take each away; Escape closes the picker.
	tt.Frame()
	tt.Click("颜色与背景")
	if err := tt.Click("默认颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Click("颜色与背景")
	if err := tt.Click("默认背景"); err != nil {
		t.Fatal(err)
	}
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || runs[0].Style.Color != "" || runs[0].Style.Background != "" {
		t.Fatalf("defaults kept colors: %+v", runs)
	}
	tt.Frame()
	tt.Click("颜色与背景")
	tt.Key(0, ui.KeyEscape)
	if e.colorPanel {
		t.Fatal("escape")
	}
}
