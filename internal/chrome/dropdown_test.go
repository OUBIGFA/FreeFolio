package chrome

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestChoiceFillPreservesHitAreaAndSeparatesRows(t *testing.T) {
	clicked := -1
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.RGB(255, 255, 255)).Children(func() {
			for i := range 2 {
				row := ui.ButtonBase(c.Key(i)).Height(32)
				if i == 0 || row.Hovered() {
					ChoiceFill(row, ui.RGB(20, 40, 80))
				}
				if row.Clicked() {
					clicked = i
				}
			}
		})
	}, 100, 64)
	defer tt.Close()
	tt.Move(50, 33)
	tt.Frame()
	img := tt.Image()
	for y := 0; y < 64; y++ {
		filled := img.RGBAAt(50, y).R < 128
		if filled != (y%32 >= 2 && y%32 < 30) {
			t.Fatalf("unexpected highlight at y=%d: %v", y, img.RGBAAt(50, y))
		}
	}
	for i, y := range []float32{31, 33} {
		tt.ClickAt(50, y)
		tt.Frame()
		if clicked != i {
			t.Fatalf("click at %g activated %d, want %d", y, clicked, i)
		}
	}
}

func TestMenuButtonSubmenuGapAndSelection(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		selected := false
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Children(func() {
				MenuButton(c, "Display", func(menu *ui.Menu) {
					menu.Submenu("Lighting", func(sub *ui.Menu) {
						if sub.Item("Studio").Chosen() {
							selected = true
						}
					})
				})
			})
		}, 520, 280)
		tester.Frame()
		if err := tester.Click("Display"); err != nil {
			t.Fatal(err)
		}
		tester.Advance(300 * time.Millisecond)
		if keyboard {
			tester.Key(0, ui.KeyDown)
			tester.Key(0, ui.KeyRight)
			tester.Key(0, ui.KeyEnter)
		} else {
			row, ok := tester.Find("Lighting")
			if !ok {
				t.Fatal("missing submenu trigger")
			}
			tester.Move(row.X+row.W/2, row.Y+row.H/2)
			tester.Advance(300 * time.Millisecond)
			root, shown := tester.AccessByRole(ui.RoleMenu, "")
			child, open := tester.AccessByRole(ui.RoleMenu, "Lighting")
			edge := root.Bounds.X + root.Bounds.W
			if !shown || !open || child.Bounds.X-edge < 4 {
				t.Fatalf("overlapping menus: %+v, %+v", root.Bounds, child.Bounds)
			}
			tester.Move((edge+child.Bounds.X)/2, row.Y+row.H/2)
			if err := tester.Click("Studio"); err != nil {
				t.Fatal(err)
			}
		}
		if !selected || tester.HasText("Studio") {
			t.Fatalf("submenu selection failed, keyboard=%t", keyboard)
		}
	}
}

func TestSubmenuScrollAndFlip(t *testing.T) {
	for _, tc := range []struct{ x, limit float32 }{{30, 0}, {520, 0}, {520, 96}, {835, 0}} {
		x := tc.x
		selected := -1
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(16, 0, 0, x).AlignItems(ui.Start).Children(func() {
				MenuButton(c, "Sort", func(menu *ui.Menu) {
					if tc.limit > 0 {
						menu.MaxWidth(tc.limit)
					}
					menu.Submenu("Order", func(sub *ui.Menu) {
						for i := range 16 {
							if sub.Item(fmt.Sprintf("Item %d", i)).Subtitle("Full description").Chosen() {
								selected = i
							}
						}
					})
				})
			})
		}, 960, 280)
		defer tt.Close()
		tt.Frame()
		if err := tt.Click("Sort"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyRight)
		tt.Advance(300 * time.Millisecond)
		parent, ok := tt.AccessByRole(ui.RoleMenu, "")
		child, open := tt.AccessByRole(ui.RoleMenu, "Order")
		a, b := parent.Bounds, child.Bounds
		if tc.limit > 0 && b.W > tc.limit {
			t.Fatalf("submenu width %g exceeds inherited limit %g", b.W, tc.limit)
		}
		gap := max(b.X-a.X-a.W, a.X-b.X-b.W)
		if !ok || !open || gap < 4 || gap > 6 {
			t.Fatalf("button at %g: gap %g, parent %v child %v", x, gap, a, b)
		}
		for range 15 {
			tt.Key(0, ui.KeyDown)
		}
		tt.Advance(300 * time.Millisecond)
		r, found := tt.Find("Item 15")
		if !found || r.X < b.X || r.X+r.W > b.X+b.W || r.Y < b.Y || r.Y+r.H > b.Y+b.H {
			t.Fatalf("button at %g: last row %v outside %v", x, r, b)
		}
		tt.Key(0, ui.KeyEnter)
		if selected != 15 {
			t.Fatalf("button at %g: selected %d", x, selected)
		}
	}
}

func TestDropdownSurface(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, kind := range []string{"menu", "select", "combobox"} {
			t.Run(fmt.Sprintf("%s/dark=%t", kind, dark), func(t *testing.T) {
				options := []string{"Apple", "Pear", "Orange"}
				selected := options[0]
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Column(c).Fill().Padding(32).AlignItems(ui.Start).Background(ui.RGB(128, 128, 128)).Children(func() {
						switch kind {
						case "menu":
							MenuButton(c, selected, func(m *ui.Menu) {
								for _, value := range options {
									if m.Item(value).Radio(value == selected).Chosen() {
										selected = value
									}
								}
							}).Width(144)
						case "select":
							Select(c, &selected, options).Width(144)
						case "combobox":
							Combobox(c, &selected, options, 144, "")
						}
					})
				}, 360, 280)
				tt.SetDark(dark)
				tt.Frame()
				tt.ClickAt(56, 46)
				r, ok := tt.Find("Pear")
				if !ok {
					t.Fatal("dropdown did not open", tt.Texts())
				}
				// Sample the inside padding and the bare canvas just outside the border.
				img := tt.Image()
				y := int(r.Y + r.H/2)
				want := color.RGBA{255, 255, 255, 255}
				if dark {
					want = color.RGBA{35, 35, 38, 255}
				}
				if got := img.RGBAAt(34, y); got != want {
					t.Errorf("dropdown background = %v, want %v", got, want)
				}
				if got := img.RGBAAt(29, y); got != img.RGBAAt(0, y) {
					t.Errorf("shadow outside dropdown = %v", got)
				}
				if kind == "combobox" {
					tt.Type("pe")
					if tt.HasText("Orange") || selected != "Apple" {
						t.Fatal("filtering changed the choice or kept unrelated options", tt.Texts())
					}
					tt.Key(0, ui.KeyEnter)
				} else if err := tt.Click("Pear"); err != nil {
					t.Fatal(err)
				}
				if selected != "Pear" || tt.HasText("Orange") {
					t.Fatal("failed to commit selection and close", selected, tt.Texts())
				}
			})
		}
	}
}

func TestSelectScrollAndDismiss(t *testing.T) {
	var options []string
	for i := range 24 {
		options = append(options, fmt.Sprintf("Item %02d", i))
	}
	selected := options[0]
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Children(func() {
			Select(c, &selected, options).Width(140)
		})
	}, 300, 240)
	tt.Frame()
	if err := tt.Click(selected); err != nil {
		t.Fatal(err)
	}
	for range len(options) - 1 {
		tt.Key(0, ui.KeyDown)
	}
	last := options[len(options)-1]
	if r, ok := tt.Find(last); !ok || r.Y < 0 || r.Y+r.H > 240 {
		t.Fatalf("keyboard selection scrolled out of view: %+v", r)
	}
	tt.Key(0, ui.KeyEnter)
	if selected != last {
		t.Fatal("wrong selection", selected)
	}
	for _, dismiss := range []func(){func() { tt.Key(0, ui.KeyEscape) }, func() { tt.ClickAt(275, 80) }} {
		if err := tt.Click(selected); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyUp)
		dismiss()
		if selected != last || tt.HasText(options[0]) {
			t.Fatal("dismissal changed the selection or left the list open", selected, tt.Texts())
		}
	}
}
