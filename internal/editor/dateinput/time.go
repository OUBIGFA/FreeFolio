package dateinput

import (
	"fmt"
	"strconv"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/solar"
)

var iconClock = solar.Must("clock-circle")

var (
	hourOptions   = makeTwoDigitOptions(24)
	minuteOptions = makeTwoDigitOptions(60)
)

func makeTwoDigitOptions(count int) []string {
	out := make([]string, count)
	for i := range count {
		out[i] = fmt.Sprintf("%02d", i)
	}
	return out
}

// TimeField renders a compact tabular-numeral time selector (HH:MM or HH:MM:SS)
// styled to match FreeFolio's chrome controls instead of stock spinboxes.
func TimeField(c *ui.Context, date *time.Time, showSeconds bool) bool {
	t := c.Theme()
	hour, minute, second := date.Hour(), date.Minute(), date.Second()
	changed := false

	ui.Row(c).Height(28).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconClock).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, i18n.T("时间")).FontSize(12.5).TextColor(t.TextMuted).NoWrap()
		})
		ui.Row(c.Key("time-pill")).Height(28).Padding(0, 4).Gap(2).Radius(6).
			Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
			hourStr := fmt.Sprintf("%02d", hour)
			if timeSegment(c.Key("hour"), &hourStr, hourOptions, i18n.T("小时")) {
				if parsed, err := strconv.Atoi(hourStr); err == nil && parsed != hour {
					hour = parsed
					changed = true
				}
			}
			ui.Text(c, ":").FontSize(12.5).FontWeight(500).TextColor(t.TextMuted).NoWrap()
			minStr := fmt.Sprintf("%02d", minute)
			if timeSegment(c.Key("minute"), &minStr, minuteOptions, i18n.T("分钟")) {
				if parsed, err := strconv.Atoi(minStr); err == nil && parsed != minute {
					minute = parsed
					changed = true
				}
			}
			if showSeconds {
				ui.Text(c, ":").FontSize(12.5).FontWeight(500).TextColor(t.TextMuted).NoWrap()
				secStr := fmt.Sprintf("%02d", second)
				if timeSegment(c.Key("second"), &secStr, minuteOptions, i18n.T("秒")) {
					if parsed, err := strconv.Atoi(secStr); err == nil && parsed != second {
						second = parsed
						changed = true
					}
				}
			}
		})
	})
	if changed {
		*date = time.Date(date.Year(), date.Month(), date.Day(), hour, minute, second, date.Nanosecond(), date.Location())
	}
	return changed
}

func timeSegment(c *ui.Context, value *string, options []string, label string) bool {
	t := c.Theme()
	before := *value
	sel := ui.SelectBase(c, value)
	trigger := sel.Trigger.Size(28, 22).Radius(4).Center().Label(label).Cursor(ui.CursorPointer)
	if trigger.Pressed() {
		trigger.Background(t.SurfacePressed)
	} else if trigger.Hovered() || trigger.FocusVisible() {
		trigger.Background(t.SurfaceHover)
	}
	trigger.Children(func() {
		ui.Text(c, *value).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(t.Text).NoWrap()
	})
	sel.Popup(func(panel ui.Element) {
		chrome.DropdownPanel(panel, t).Margin(6, 0, 0, 0).Padding(4).Radius(8).MinWidth(56)
		ui.Scroll(c.Key("scroll")).MaxHeight(184).PaddingEnd(12).Children(func() {
			for _, opt := range options {
				active := opt == *value
				item := sel.Item(opt).Shrink(0).Height(24).PaddingX(8).Radius(6).Center().Label(opt)
				ink := t.Text
				weight := 400
				if item.Highlighted() {
					item.Background(t.Accent)
					ink, weight = t.AccentText, 600
				} else if active {
					item.Background(t.Accent.Alpha(0.12))
					ink, weight = t.Accent, 600
				}
				item.Children(func() {
					ui.Text(c, opt).FontSize(12.5).FontWeight(weight).FontFeatures("tnum").TextColor(ink).NoWrap()
				})
			}
		})
	})
	return *value != before
}
