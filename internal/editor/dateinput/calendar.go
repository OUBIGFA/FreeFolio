package dateinput

import (
	"fmt"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/solar"
)

var (
	iconPrevMonth = solar.Must("alt-arrow-left")
	iconNextMonth = solar.Must("alt-arrow-right")
)

type calendarViewState struct {
	viewMonth time.Time
	lastDate  time.Time
}

// Calendar renders FreeFolio's unified single-header month calendar grid,
// replacing stock MyGo calendars so note properties and database popovers
// share one refined native visual style without duplicate month/year bars.
// It reports whether a specific day cell was clicked (dayPicked) and whether
// the date changed at all (changed, including year/month selection).
func Calendar(c *ui.Context, date *time.Time, today time.Time) (dayPicked, changed bool) {
	t := c.Theme()
	root := ui.Column(c).WidthPercent(100).Gap(8)
	state := ui.Local(root, "cal-view", func() calendarViewState {
		return calendarViewState{
			viewMonth: time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location()),
			lastDate:  *date,
		}
	})
	if state.lastDate.Year() != date.Year() || state.lastDate.Month() != date.Month() {
		state.viewMonth = time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location())
		state.lastDate = *date
	}
	viewMonth := state.viewMonth
	if viewMonth.IsZero() {
		viewMonth = time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location())
		state.viewMonth = viewMonth
	}

	root.Children(func() {
		ui.Row(c.Key("cal-head")).Height(28).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).Children(func() {
			navBtn := func(key string, icon *ui.SVG, label string, delta int) {
				btn := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().Shrink(0).
					Focusable().Cursor(ui.CursorPointer).Label(label).Tooltip(label)
				if btn.Pressed() {
					btn.Background(t.SurfacePressed)
				} else if btn.Hovered() || btn.FocusVisible() {
					btn.Background(t.SurfaceHover)
				}
				btn.Children(func() {
					ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted)
				})
				if btn.Clicked() {
					state.viewMonth = viewMonth.AddDate(0, delta, 0)
				}
			}
			navBtn("prev-month", iconPrevMonth, i18n.T("上个月"), -1)

			lastDay := time.Date(viewMonth.Year(), viewMonth.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
			cursor := time.Date(viewMonth.Year(), viewMonth.Month(), min(date.Day(), lastDay),
				date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), date.Location())
			if YearMonth(c.Key("year-month"), &cursor) {
				*date = cursor
				state.viewMonth = time.Date(cursor.Year(), cursor.Month(), 1, 0, 0, 0, 0, cursor.Location())
				state.lastDate = *date
				changed = true
			}

			navBtn("next-month", iconNextMonth, i18n.T("下个月"), 1)
		})

		weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		ui.Grid(c.Key("cal-weekdays")).Columns(7).Gap(2).Children(func() {
			for _, wd := range weekdays {
				ui.Box(c).Height(20).Center().Children(func() {
					ui.Text(c, i18n.T(wd)).FontSize(11).FontWeight(500).TextColor(t.TextMuted).NoWrap()
				})
			}
		})

		first := time.Date(viewMonth.Year(), viewMonth.Month(), 1, 0, 0, 0, 0, viewMonth.Location())
		offset := (int(first.Weekday()) + 6) % 7
		gridStart := first.AddDate(0, 0, -offset)
		ui.Grid(c.Key("cal-days")).Columns(7).Gap(2).Children(func() {
			for idx := range 42 {
				dayDate := gridStart.AddDate(0, 0, idx)
				inMonth := dayDate.Month() == viewMonth.Month()
				isSelected := dayDate.Year() == date.Year() && dayDate.Month() == date.Month() && dayDate.Day() == date.Day()
				isToday := !today.IsZero() && dayDate.Year() == today.Year() && dayDate.Month() == today.Month() && dayDate.Day() == today.Day()

				cell := ui.ButtonBase(c.Key(dayDate.Format("2006-01-02"))).Height(28).Radius(6).Center().
					Focusable().Cursor(ui.CursorPointer).Label(dayDate.Format("January 2, 2006"))
				ink := t.Text
				weight := 400
				switch {
				case isSelected:
					cell.Background(t.Accent)
					ink, weight = t.AccentText, 600
				case cell.Pressed():
					cell.Background(t.SurfacePressed)
				case cell.Hovered() || cell.FocusVisible():
					cell.Background(t.SurfaceHover)
				}
				if !isSelected {
					if isToday {
						cell.Border(1, t.Accent.Alpha(0.55))
						ink, weight = t.Accent, 600
					} else if !inMonth {
						ink = t.TextMuted.Alpha(0.38)
					}
				}
				cell.Children(func() {
					ui.Text(c, fmt.Sprint(dayDate.Day())).FontSize(12.5).FontWeight(weight).FontFeatures("tnum").TextColor(ink).NoWrap()
				})
				if cell.Clicked() {
					*date = time.Date(dayDate.Year(), dayDate.Month(), dayDate.Day(),
						date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), date.Location())
					state.viewMonth = time.Date(dayDate.Year(), dayDate.Month(), 1, 0, 0, 0, 0, date.Location())
					state.lastDate = *date
					dayPicked, changed = true, true
				}
			}
		})
	})
	return dayPicked, changed
}
