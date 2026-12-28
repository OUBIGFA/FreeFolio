package chrome

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

var DisclosureMotion = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}

func compact(c *ui.Context, control ui.Element) ui.Element {
	size := max(float32(13), c.Theme().FontSize)
	return control.Height(max(28, 1.5*size+8)).FontSize(size).Radius(6).Padding(0, 10).Gap(6)
}

func Button(c *ui.Context, label string) ui.Element {
	return compact(c, ui.Button(c, label))
}

func PrimaryButton(c *ui.Context, label string) ui.Element {
	return compact(c, ui.PrimaryButton(c, label)).PaddingX(12)
}

func TextInput(c *ui.Context, value *string) ui.Element {
	return compact(c, ui.TextInput(c, value)).PaddingX(8)
}

func InlineSwitch(c *ui.Context, value *bool, label string) ui.Element {
	var control ui.Element
	ui.Row(c).MinHeight(26).Gap(6).AlignItems(ui.Center).Children(func() {
		control = ui.Switch(c.Key("switch"), value).Shrink(0)
		caption := ui.Text(c, label).FontSize(13).SingleLine().MinWidth(0)
		control.LabelledBy(caption)
	})
	return control
}
