package ui

import "testing"

func TestTextRangesFollowCurrentFrame(t *testing.T) {
	value := "ab cd"
	syntax, match := true, true
	tt := NewTester(func(c *Context) {
		field := TextAreaBase(c, &value).Size(180, 60).Background(RGB(255, 255, 255))
		if syntax {
			field.TextRanges(TextRange{Start: 0, End: 2, Background: RGB(255, 0, 0)})
		}
		if match {
			field.TextRanges(TextRange{Start: 3, End: 5, Background: RGB(0, 0, 255)})
		}
	}, 200, 80)
	defer tt.Close()
	check := func() {
		t.Helper()
		tt.Frame()
		img := tt.Image()
		var red, blue bool
		for i := 0; i < len(img.Pix); i += 4 {
			r, g, b := img.Pix[i], img.Pix[i+1], img.Pix[i+2]
			red = red || r > 240 && g < 10 && b < 10
			blue = blue || b > 240 && g < 10 && r < 10
		}
		if red != syntax || blue != match {
			t.Fatalf("rendered syntax=%t match=%t, want %t %t", red, blue, syntax, match)
		}
	}
	check()
	match = false
	check()
	syntax = false
	check()
	match = true
	check()
}

func TestReplaceTextUpdatesDraftBeforeNextSelection(t *testing.T) {
	draft := "甲😀乙"
	var after string
	replace := false
	tt := NewTester(func(c *Context) {
		field := TextAreaBase(c, &draft).Fill().AutoFocus()
		if replace {
			replace = false
			field.ReplaceText(1, 2, "中文")
			after = draft
			field.SetTextSelection(3, 4)
		}
	}, 200, 80)
	defer tt.Close()
	replace = true
	tt.Frame()
	if after != "甲中文乙" {
		t.Fatalf("next search used the old draft %q", after)
	}
	tt.Key(Cmd, KeyZ)
	if draft != "甲😀乙" {
		t.Fatalf("undo = %q", draft)
	}
}

func TestDragIncludesLastMoveBeforeRelease(t *testing.T) {
	var moved Point
	var ends int
	tt := NewTester(func(c *Context) {
		grip := Box(c).Fill()
		if x, y, held := grip.Dragged(); held {
			moved.X += x
			moved.Y += y
		}
		if _, _, ended := grip.DragEnded(); ended {
			ends++
		}
	}, 200, 100)
	defer tt.Close()
	tt.Drag(Point{X: 20, Y: 40}, Point{X: 80, Y: 30})
	tt.Frame()
	if moved != (Point{X: 60, Y: -10}) || ends != 1 {
		t.Fatalf("quick drag = %v, ended %d times", moved, ends)
	}
	tt.Press(20, 40)
	tt.Move(45, 40)
	tt.Release(70, 60)
	if moved != (Point{X: 110, Y: 10}) || ends != 2 {
		t.Fatalf("split drag = %v, ended %d times", moved, ends)
	}
	tt.PressButton(2, 20, 40)
	tt.Move(50, 40)
	tt.ReleaseButton(2, 50, 40)
	tt.Frame()
	if moved != (Point{X: 110, Y: 10}) || ends != 2 {
		t.Fatalf("middle drag = %v, ended %d times", moved, ends)
	}
}

func TestDividerDragWaitsForMovementAcrossTheLine(t *testing.T) {
	var width, height float32
	var changingWidth, changingHeight bool
	tt := NewTester(func(c *Context) {
		line := Box(c).Fill()
		dx, horizontalMove := line.DividerDrag(false)
		dy, verticalMove := line.DividerDrag(true)
		changingWidth, changingHeight = horizontalMove, verticalMove
		if changingWidth {
			width += dx
		}
		if changingHeight {
			height += dy
		}
	}, 200, 100)
	defer tt.Close()
	tt.Press(20, 40)
	tt.Frame()
	if changingWidth || changingHeight {
		t.Fatal("press started a resize")
	}
	tt.Move(20, 41)
	tt.Frame()
	if changingWidth || !changingHeight || height != 1 {
		t.Fatal("one-pixel vertical drag did not stay active on its own axis")
	}
	tt.Release(20, 41)
	tt.Press(20, 41)
	tt.Move(21, 41)
	tt.Frame()
	if !changingWidth || changingHeight || width != 1 {
		t.Fatal("one-pixel horizontal drag inherited the previous vertical drag")
	}
	tt.Release(21, 41)
	tt.Drag(Point{X: 20, Y: 40}, Point{X: 80, Y: 40})
	tt.Frame()
	if changingWidth || changingHeight || width != 61 || height != 1 {
		t.Fatalf("quick drag left size %g x %g, active %t/%t", width, height, changingWidth, changingHeight)
	}
}

func TestPressedFirstReadDuringDrag(t *testing.T) {
	var pressed, dragging bool
	tt := NewTester(func(c *Context) {
		node := ButtonBase(c).Fill()
		if dx, _, held := node.Dragged(); held && dx != 0 {
			dragging = true
		}
		if dragging {
			pressed = node.Pressed()
		}
	}, 200, 80)
	defer tt.Close()
	tt.Press(20, 20)
	tt.Move(40, 20)
	if !pressed {
		t.Fatal("first press query missed a drag already in progress")
	}
	tt.Release(40, 20)
	if pressed {
		t.Fatal("press survived release")
	}
	tt.PressButton(2, 20, 20)
	tt.Frame()
	if pressed {
		t.Fatal("middle button counted as a primary press")
	}
	tt.ReleaseButton(2, 20, 20)
}

func TestInactiveFieldShortcutReleasesArrowKeys(t *testing.T) {
	value, enabled := "ab", true
	var field Element
	var hits int
	tt := NewTester(func(c *Context) {
		field = TextInputBase(c, &value).Fill().AutoFocus()
		if enabled && field.Shortcut(0, KeyLeft) {
			hits++
		}
	}, 200, 80)
	defer tt.Close()
	field.SetTextSelection(2, 2)
	tt.Key(0, KeyLeft)
	if hits != 1 {
		t.Fatalf("active shortcut fired %d times", hits)
	}
	enabled = false
	tt.Frame()
	tt.Key(0, KeyLeft)
	if start, end := field.TextSelection(); start != 1 || end != 1 {
		t.Fatalf("inactive shortcut swallowed Left, selection %d..%d", start, end)
	}
}

func TestSourceSelectionTracksActiveEnd(t *testing.T) {
	text := "甲😀乙丙"
	var area Element
	var anchor, caret int
	tt := NewTester(func(c *Context) {
		area = TextAreaBase(c, &text).Fill().AutoFocus()
		anchor, caret = area.TextAnchorCaret()
	}, 200, 80)
	defer tt.Close()
	area.SetTextSelection(3, 3)
	tt.Frame()
	tt.Key(Shift, KeyLeft)
	tt.Key(Shift, KeyLeft)
	tt.Frame()
	if anchor != 3 || caret != 1 {
		t.Fatalf("backward selection = %d..%d", anchor, caret)
	}
	if a, b := area.TextSelection(); a != 1 || b != 3 {
		t.Fatalf("ordered range = %d..%d", a, b)
	}
	area.SetTextSelection(1, 3)
	tt.Frame()
	if anchor != 1 || caret != 3 {
		t.Fatalf("forward selection = %d..%d", anchor, caret)
	}
	area.SetTextSelection(0, 0)
	tt.Drag(Point{X: 150, Y: 10}, Point{X: 1, Y: 10})
	tt.Frame()
	if anchor != 4 || caret != 0 {
		t.Fatalf("quick backward drag = %d..%d", anchor, caret)
	}
	tt.Key(Cmd, KeyA)
	if anchor != 0 || caret != 4 {
		t.Fatalf("select all = %d..%d", anchor, caret)
	}
}

func TestParentShortcutDuringTextInput(t *testing.T) {
	var text string
	var letter, action bool
	tt := NewTester(func(c *Context) {
		panel := Box(c).Fill()
		panel.Children(func() { TextInputBase(c, &text).Fill().AutoFocus() })
		if panel.Shortcut(0, KeyA) {
			letter = true
		}
		if panel.Shortcut(0, KeyF2) {
			action = true
		}
	}, 200, 80)
	defer tt.Close()
	tt.Key(0, KeyA)
	tt.Key(0, KeyF2)
	if letter || !action {
		t.Fatalf("panel took letter=%t F2=%t", letter, action)
	}
}

func TestPointerLeavesWindow(t *testing.T) {
	var inside, over bool
	tt := NewTester(func(c *Context) {
		_, _, inside = c.Root().PointerPosition()
		_, _, over = Box(c).Fill().PointerPosition()
	}, 200, 80)
	defer tt.Close()
	tt.Move(12, 34)
	if !inside || !over {
		t.Fatal("pointer did not enter")
	}
	tt.SetFocused(false)
	tt.Frame()
	if inside || over {
		t.Fatal("window retained hover on blur")
	}
	tt.SetFocused(true)
	tt.FingerDown(Point{X: 20, Y: 40})
	tt.FingerUp(Point{X: 20, Y: 40})
	tt.Frame()
	if inside || over {
		t.Fatal("window retained hover after finger lift")
	}
	tt.Move(50, 50)
	if !inside || !over {
		t.Fatal("pointer did not re-enter")
	}
}

func TestStationaryPointerAcrossOverlay(t *testing.T) {
	var open, inside, over bool
	tt := NewTester(func(c *Context) {
		Box(c).Fill().Hovered()
		if open {
			Overlay(c, func() {
				over = Box(c).Size(100, 50).Hovered()
			})
		}
		_, _, inside = c.Root().PointerPosition()
	}, 200, 80)
	defer tt.Close()
	tt.Move(20, 20)
	open = true
	tt.Frame()
	if !inside || !over {
		t.Fatalf("overlay entered: inside=%t over=%t", inside, over)
	}
	open = false
	tt.Frame()
	if !inside {
		t.Fatal("closing the overlay lost the pointer")
	}
	open = true
	tt.Frame()
	tt.SetFocused(false)
	tt.Frame()
	if inside || over {
		t.Fatal("window retained overlay hover on blur")
	}
}

func TestTextFieldClickRequiresPrimaryReleaseInside(t *testing.T) {
	text := "test"
	clicks := 0
	tt := NewTester(func(c *Context) {
		if TextInputBase(c, &text).Size(100, 35).Clicked() {
			clicks++
		}
	}, 200, 80)
	defer tt.Close()
	tt.ClickAt(30, 20)
	tt.Press(30, 20)
	tt.Release(150, 40)
	tt.PressButton(2, 30, 20)
	tt.ReleaseButton(2, 30, 20)
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("got %d field clicks, want one", clicks)
	}
}

func TestInactiveWindowAndOverlayShortcutsReleaseTab(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		enabled := true
		var first, second Element
		hits := 0
		tt := NewTester(func(c *Context) {
			first = Button(c, "First").AutoFocus()
			second = Button(c, "Second")
			if overlay {
				Overlay(c, func() {
					panel := Box(c).Size(10, 10)
					if enabled && panel.OverlayShortcut(0, KeyTab) {
						hits++
					}
				})
			} else if enabled && c.Shortcut(0, KeyTab) {
				hits++
			}
		}, 200, 120)
		defer tt.Close()
		for i := 1; i <= 2; i++ {
			enabled = true
			first.Focus()
			tt.Frame()
			tt.Key(0, KeyTab)
			if !first.Focused() || hits != i {
				t.Fatalf("overlay=%v active Tab: first focused=%t, hits=%d", overlay, first.Focused(), hits)
			}
			enabled = false
			tt.Frame()
			tt.Key(0, KeyTab)
			if !second.Focused() {
				t.Fatalf("overlay=%v inactive shortcut swallowed Tab", overlay)
			}
		}
	}
}
