package chrome

import (
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/solar"
)

var dropdownArrow = solar.Must("alt-arrow-down")

// Surface is shared by the window chrome and dropdowns, including menus
// opened from a document or whiteboard with its own surface colors.
func Surface(dark bool) ui.Color {
	if dark {
		return ui.RGB(35, 35, 38)
	}
	return ui.RGB(255, 255, 255)
}

func DropdownPanel(panel ui.Element, t *ui.Theme) ui.Element {
	if t == nil {
		t = ui.LightTheme()
	}
	return panel.Background(Surface(t.Dark)).Border(1, t.Border).NoShadow()
}

// Menu draws the dropdown in the window so its panel and every submenu
// use the app's surface and border, including when the OS uses shadows.
func Menu(c *ui.Context, button ui.Element, build func(*ui.Menu), options ...ui.PopoverMenuButtonOptions) ui.Element {
	var opt ui.PopoverMenuButtonOptions
	if len(options) != 0 {
		opt = options[0]
	}
	opt.Panel, opt.Item = menuStyles(c, opt.Panel, opt.Item)
	return button.PopoverMenuButton(build, opt)
}

func ContextMenu(c *ui.Context, target ui.Element, build func(*ui.Menu)) ui.Element {
	panel, item := menuStyles(c, nil, nil)
	return target.PopoverMenu(build, ui.PopoverMenuOptions{Panel: panel, Item: item})
}

func menuStyles(c *ui.Context, panelStyle, itemStyle func(ui.Element)) (func(ui.Element), func(ui.Element)) {
	const panelGap = 5
	theme := c.Theme()
	rowInset := theme.Space(1) + 1
	var current ui.Element
	var level int
	var firstItem, opensAtStart bool
	panel := func(next ui.Element) {
		if level == 1 {
			bounds := current.LayoutBounds()
			width, _ := c.Size()
			moreRoomOnLeft := bounds.X > width-bounds.X-bounds.W
			opensAtStart = bounds.W > 0 && moreRoomOnLeft != (c.Direction() == ui.RightToLeft)
		} else if level > 1 {
			_, self := current.AttachedAnchors()
			opensAtStart = self == ui.AnchorTopEnd || self == ui.AnchorBottomEnd
		}
		level++
		current, firstItem = next, true
		next.MinWidth(0)
		if panelStyle != nil {
			panelStyle(next)
		}
		DropdownPanel(next, theme)
	}
	item := func(row ui.Element) {
		if firstItem && level > 1 {
			if opensAtStart {
				current.Attach(ui.AnchorTopStart, ui.AnchorTopEnd).MarginEnd(rowInset + panelGap)
			} else {
				current.MarginStart(rowInset + panelGap)
			}
		}
		firstItem = false
		if itemStyle != nil {
			itemStyle(row)
		}
	}
	return panel, item
}

func MenuButton(c *ui.Context, label string, build func(*ui.Menu)) ui.Element {
	button := Button(c, label)
	button.Children(func() { dropdownChevron(c) })
	return Menu(c, button, build)
}

func dropdownChevron(c *ui.Context) ui.Element {
	return ui.Icon(c, dropdownArrow).FontSize(12).Shrink(0).TextColor(c.Theme().TextMuted)
}

func Select(c *ui.Context, selected *string, options []string) ui.Element {
	t := c.Theme()
	sel := ui.SelectBase(c, selected)
	b := compact(c, sel.Trigger).MinWidth(0).Justify(ui.SpaceBetween).Border(1, t.Border).TextColor(t.Text)
	switch {
	case b.Pressed():
		b.Background(t.SurfacePressed)
	case b.Hovered():
		b.Background(t.SurfaceHover)
	default:
		b.Background(t.Surface)
	}
	b.Children(func() {
		ui.Text(c, *selected).SingleLine()
		dropdownChevron(c)
	})
	sel.Popup(func(panel ui.Element) {
		optionList(c, panel, options, sel.Item)
	})
	return b
}

func optionList(c *ui.Context, panel ui.Element, options []string, item func(string) ui.Element) {
	t := c.Theme()
	// MyGo AttachTo offsets vertically by top - bottom and mirrors automatically when flipping.
	DropdownPanel(panel, t).Padding(4).Radius(8)
	// Let the anchored panel use the available window height before scrolling.
	list := ui.Scroll(c).MinHeight(0).Shrink(1).Gap(ChoiceGap)
	scroll := ui.Local(list, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	list.TrackScroll(scroll)
	if scroll.MaxY > 0 {
		list.PaddingEnd(12 + ChoiceGap)
	}
	list.Children(func() {
		for _, value := range options {
			row := item(value).Padding(5, 10).Radius(6).Justify(ui.Start).Shrink(0)
			if row.Highlighted() {
				row.Background(t.Accent.Alpha(.10)).TextColor(t.Text)
			}
			row.Children(func() { ui.Text(c, value).SingleLine() })
		}
	})
}

// Combobox edits a filter locally and commits only an explicit choice.
func Combobox(c *ui.Context, selected *string, options []string, width float32, placeholder string) bool {
	t := c.Theme()
	field := ui.Row(c).Width(width).Padding(6, 10).Gap(6).Radius(6).Background(t.Surface).Border(1, t.Border)
	draft := ui.Local(field, "filter", func() string { return *selected })
	before := *selected
	field.Children(func() {
		box := ui.ComboboxBase(c.Key("input"), draft)
		input := box.Input.MinWidth(0).Grow(1).Placeholder(placeholder).AutoComplete(ui.AutoCompleteList)
		arrow := dropdownChevron(c).KeepFocus().Cursor(ui.CursorPointer)
		wasOpen := box.Open()
		if arrow.Clicked() {
			input.Focus()
			box.SetOpen(!wasOpen)
		} else if field.Clicked() {
			input.Focus()
		}
		if input.Focused() {
			field.BorderColor(t.Accent)
		}
		if input.Clicked() && !box.Filtering() || arrow.Clicked() && !wasOpen {
			input.SetTextSelection(0, len(*draft))
		}
		box.Popup(func(panel ui.Element) {
			panel.MinWidth(width).OffsetLayer(-11, 7)
			if box.Filtering() {
				query := strings.ToLower(strings.TrimSpace(*draft))
				var prefix, other []string
				for _, value := range options {
					lower := strings.ToLower(value)
					switch {
					case strings.HasPrefix(lower, query):
						prefix = append(prefix, value)
					case strings.Contains(lower, query):
						other = append(other, value)
					}
				}
				options = append(prefix, other...)
			}
			if len(options) > 0 {
				optionList(c, panel, options, box.Item)
			}
		})
		if value, ok := box.Chosen(); ok {
			*selected = value
		}
		if !box.Filtering() {
			*draft = *selected
		}
	})
	return *selected != before
}
