package chrome

import "github.com/egoist/mygo/ui"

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

func Select(c *ui.Context, selected *string, options []string) ui.Element {
	return compact(c, ui.Select(c, selected, options)).MinWidth(0)
}

func MenuButton(c *ui.Context, label string, build func(*ui.Menu)) ui.Element {
	return compact(c, ui.MenuButton(c, label, build))
}

func PopoverMenuButton(c *ui.Context, label string, build func(*ui.Menu), options ...ui.PopoverMenuButtonOptions) ui.Element {
	return compact(c, ui.PopoverMenuButton(c, label, build, options...))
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
