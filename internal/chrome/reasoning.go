package chrome

import (
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func ReasoningLabel(effort string) string {
	if name, ok := map[string]string{"": "服务默认", "off": "关闭推理", "on": "开启推理", "minimal": "最低", "low": "低", "medium": "中", "high": "高", "xhigh": "超高", "max": "最高"}[effort]; ok {
		return i18n.T(name)
	}
	return effort
}

func ReasoningMenu(c *ui.Context, levels []string, current string, disabled bool, change func(string)) {
	if len(levels) < 2 {
		return
	}
	if current == "none" {
		current = "off"
	}
	if !slices.Contains(levels, current) {
		current = ""
	}
	label := ReasoningLabel(current)
	if current == "" {
		label = i18n.T("推理强度")
	}
	button := ui.ButtonBase(c).Height(26).PaddingX(6).Gap(4).AlignItems(ui.Center).AlignSelf(ui.Center).Radius(6).Shrink(0).Focusable().KeepFocus().Cursor(ui.CursorPointer).Role(ui.RoleMenuButton).Label(i18n.T("推理强度")).Value(ReasoningLabel(current)).Disabled(disabled)
	if current != "" {
		button.Tooltip(i18n.T("推理强度"))
	}
	if button.Hovered() && !disabled {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		ui.Text(c, label).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Icon(c, dropdownArrow).FontSize(10).TextColor(c.Theme().TextMuted)
	})
	Menu(c, button, func(menu *ui.Menu) {
		for _, level := range levels {
			if menu.Item(ReasoningLabel(level)).Radio(current == level).Chosen() && !disabled {
				change(level)
			}
		}
	})
}
