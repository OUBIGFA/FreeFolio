package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestFloatingSelectionBarDropdownClearsBarBorder(t *testing.T) {
	e := New("Hello world sample text for selection toolbar")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).Children(func() {
			View(c, e, Options{
				Width:      680,
				Theme:      c.Theme(),
				EditWithAI: func(string) {},
				AddToAI:    func() {},
			})
		})
	}, 760, 480)
	e.RequestFocus = true
	tt.Frame()
	e.SetSelection(0, 11)
	tt.Frame()

	trigger, ok := tt.Find("OneBot 修改选区")
	if !ok {
		t.Fatal("selection bar OneBot dropdown trigger not shown")
	}
	// The visual selection bar is 38px tall centered on the 42px anchor (bar bottom = trigger.Y + trigger.H - 2).
	barBottom := trigger.Y + trigger.H - 2
	if err := tt.Click("OneBot 修改选区"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	item, ok := tt.Find("自定义修改")
	if !ok {
		t.Fatal("OneBot dropdown menu did not open")
	}
	// Item sits ~5px inside the dropdown panel (1px border + 4px padding), so
	// panel top is item.Y - 5. Require at least 4px clear gap below barBottom.
	panelTop := item.Y - 5
	if gap := panelTop - barBottom; gap < 4 {
		t.Fatalf("floating toolbar dropdown touches toolbar border: barBottom=%g panelTop=%g gap=%g", barBottom, panelTop, gap)
	}
}
