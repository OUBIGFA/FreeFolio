// Package dateinput provides the native year and month fields shared by calendars.
package dateinput

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// YearMonth selects a nearby year or accepts a typed four-digit year. Only a
// confirmed choice changes the date, preserving the local clock and offset.
func YearMonth(c *ui.Context, date *time.Time) bool {
	year, month, day := date.Date()
	row := ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0)
	row.Children(func() {
		draft := ui.Local(row, "draft", func() string { return "" })
		shown := ui.Local(row, "year", func() int { return -1 })
		if *shown != year {
			*draft, *shown = fmt.Sprintf("%04d", year), year
		}
		t := c.Theme()
		box := ui.ComboboxBase(c.Key("year"), draft)
		box.Input.Width(58).Height(26).PaddingX(8).Radius(6).FontSize(12.5).FontFeatures("tnum").
			Background(t.Surface).Border(1, t.Border).
			Label(i18n.T("年份")).Tooltip(i18n.T("选择或输入年份")).AutoComplete(ui.AutoCompleteList)
		box.Popup(func(panel ui.Element) {
			chrome.DropdownPanel(panel, t).Margin(6, 0, 0, 0).Padding(4).Radius(8)
			ui.Scroll(c.Key("years")).MaxHeight(176).PaddingEnd(12).Children(func() {
				option := func(value string) {
					item := box.Item(value).Label(value).Height(26).PaddingX(8).Radius(6).AlignItems(ui.Center)
					if item.Highlighted() {
						item.Background(t.SurfaceHover)
					}
					item.Children(func() { ui.Text(c, value).FontSize(12.5).FontFeatures("tnum").SingleLine() })
				}
				if box.Filtering() && *draft != "" {
					// A complete year is selectable even outside the nearby choices.
					if n, err := strconv.Atoi(*draft); len(*draft) == 4 && err == nil && n >= 1 && fmt.Sprintf("%04d", n) == *draft {
						option(*draft)
						return
					}
				}
				for y := max(1, year-5); y <= min(9999, year+5); y++ {
					s := fmt.Sprintf("%04d", y)
					if !box.Filtering() || strings.HasPrefix(s, *draft) {
						option(s)
					}
				}
			})
		})
		if choice, ok := box.Chosen(); ok {
			year, _ = strconv.Atoi(choice)
			*draft, *shown = choice, year
		} else if !box.Open() {
			*draft = fmt.Sprintf("%04d", year)
		}
		var months [12]string
		for i := range months {
			months[i] = fmt.Sprintf(i18n.T("%d月"), i+1)
		}
		choice := months[month-1]
		if chrome.Select(c.Key("month"), &choice, months[:]).MinWidth(0).Width(70).PaddingX(6).Gap(4).Height(26).FontSize(12.5).FontFeatures("tnum").Label(i18n.T("月份")).Changed() {
			month = time.Month(slices.Index(months[:], choice) + 1)
		}
	})
	if year == date.Year() && month == date.Month() {
		return false
	}
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	*date = time.Date(year, month, min(day, last), date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), date.Location())
	return true
}
