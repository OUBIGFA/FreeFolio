package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestNativeSelectionUsesUTF16(t *testing.T) {
	e, tt := newTester("甲😀乙")
	defer tt.Close()
	focus(e, tt)
	client, ok := tt.TextInputState().Client.(interface{ SetTextSelection(ui.TextInputRange) })
	if !ok {
		t.Fatal("missing native selection support")
	}
	client.SetTextSelection(ui.TextInputRange{Start: 1, End: 3})
	if !tt.Command("copy") || tt.Clipboard() != "😀" {
		t.Fatalf("copied %q from native selection", tt.Clipboard())
	}
}

// While an input method composes, the caret it is told about stays at the
// composition's start, so its candidate window is not moved on every key;
// the editor still draws the caret inside the composition, and committing
// moves the input method's caret past the committed text.
func TestInputMethodCaretStaysAtCompositionStart(t *testing.T) {
	defer func(was bool) { anchorCompositionStart = was }(anchorCompositionStart)
	anchorCompositionStart = true
	e, tt := newTester("Intro\n\nhello")
	focus(e, tt)
	end := e.Len()
	e.SetSelection(end, end)
	tt.Frame()
	start, ok := tt.TextCaret()
	drawn, _, _ := e.BoundsForRange(e.Selection().Range)
	if !ok {
		t.Fatal("no input method caret")
	}
	for _, s := range []string{"n", "ni", "nih", "niha", "nihao"} {
		tt.Compose(s, len(s))
		if got, _ := tt.TextCaret(); got != start {
			t.Fatalf("composing %q moved the input method caret from %v to %v", s, start, got)
		}
		if r, _, _ := e.BoundsForRange(e.Selection().Range); r.X <= drawn.X {
			t.Fatalf("editor caret %v did not follow the composition", r)
		}
	}
	tt.Type("你好")
	if got, _ := tt.TextCaret(); got.X <= start.X {
		t.Fatalf("commit left the input method caret at %v", got)
	}
	// Without the anchor, the caret follows the composition, as before.
	anchorCompositionStart = false
	base, _ := tt.TextCaret()
	tt.Compose("ab", 2)
	if got, _ := tt.TextCaret(); got.X <= base.X {
		t.Fatalf("unanchored caret %v did not move from %v", got, base)
	}
}
