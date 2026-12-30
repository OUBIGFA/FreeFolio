package editor

import (
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func aiSourceLabel(role whiteboard.AIRole) string {
	if role == whiteboard.AIRetopo {
		return "重拓扑引擎"
	}
	return "模型"
}

func (m BoardAIModel) sourceLabel(role whiteboard.AIRole) string {
	if role != whiteboard.AIRetopo {
		return m.label()
	}
	name := cmpOr(m.Name, m.Model)
	if m.NeedsDownload {
		name += " · " + i18n.T("未下载")
	} else if m.Unavailable != "" {
		name += " · " + m.Unavailable
	}
	return name
}

func (m BoardAIModel) sourceColor() ui.Color {
	if strings.HasPrefix(m.Connection, "comfyui") {
		return ui.Hex("#9159C7")
	}
	if m.Local || m.Connection == "local" || m.Connection == "local-ncnn" || m.Connection == "local-moss" || m.Connection == "local-remesh" {
		return ui.Hex("#27965B")
	}
	return ui.Hex("#397BC8")
}

// aiModelSelect uses the same colored source mark in the trigger and every
// option, while the full text label remains available to keyboard and AT users.
func (b *Board) aiModelSelect(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, key string, disabled bool, height float32) {
	b.aiModelSelectScaled(c, o, id, n, key, disabled, height, 1)
}

func (b *Board) aiModelSelectScaled(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, key string, disabled bool, height, zoom float32) {
	if n.ImageHistory() && n.LinkAt("model") != "" {
		ui.Text(c, i18n.T("模型来自左侧连线")).FontSize(12).TextColor(o.Theme.TextMuted).Grow(1)
		return
	}
	var models []BoardAIModel
	if o.AI != nil && o.AI.Models != nil {
		models = o.AI.Models(n.Role)
	}
	// Old saved combined presets still display correctly; new image selectors
	// list base models while dedicated LoRA nodes list adapters.
	shown := BoardAIModel{Connection: n.Connection, Model: n.Model}
	filtered := make([]BoardAIModel, 0, len(models))
	for _, m := range models {
		if m.Connection == n.Connection && m.Model == n.Model {
			shown = m
		}
		if n.ImageHistory() && m.BaseModel != "" && m.Model != n.Model {
			continue
		}
		if n.Role == whiteboard.AILoRA && n.LinkAt("model") != "" {
			if flow, err := b.Scene.AIModelFlow(n.LinkAt("model")); err == nil && flow != nil && m.BaseModel != flow.Model && m.Model != n.Model {
				continue
			}
		}
		filtered = append(filtered, m)
	}
	models = filtered
	current := n.Connection + "\x00" + n.Model
	before := current
	sel := ui.SelectBase(c.Key(key), &current)
	st := boardChromeFor(o.Theme)
	ins := aiInspectorColors(o.Theme)
	label := shown.sourceLabel(n.Role)
	if n.Model == "" {
		label = i18n.T("选择模型")
	}
	textSize := float32(13)
	if height <= 26 {
		textSize = 12.5
	}
	content := func(m BoardAIModel, text string) {
		ui.Box(c).Size(8, 8).Radius(999).Background(m.sourceColor()).Shrink(0)
		ui.Text(c, text).FontSize(textSize).TextColor(st.text).Grow(1).MinWidth(0).TextAlign(ui.Start).SingleLine()
	}
	trig := sel.Trigger.Height(height).Grow(1).MinWidth(0).Padding(0, 12).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Background(ins.fieldBg).Radius(8).Disabled(disabled).Label(i18n.T(aiSourceLabel(n.Role))).Value(label).Description(label)
	tooltipIfTruncated(trig, label)
	borderCol := ins.fieldBorder
	if !disabled && trig.Hovered() {
		borderCol = st.border
	}
	if trig.Focused() {
		borderCol = st.activeInk
	}
	trig.Border(1, borderCol).Children(func() {
		content(shown, label)
		if zoom != 1 {
			boardScaledIcon(c, iconChevron, 13, st.muted, zoom)
		} else {
			ui.Icon(c, iconChevron).FontSize(13).TextColor(st.muted).Shrink(0)
		}
	})
	sel.Popup(func(panel ui.Element) {
		theme := o.Theme
		if theme == nil {
			theme = c.Theme()
		}
		var width float32
		for _, m := range models {
			w, _ := c.MeasureText(0, ui.Span{Text: m.sourceLabel(n.Role), Size: textSize})
			width = max(width, w)
		}
		maxH, padding := aiMenuPanel(c, panel, trig, theme, width, true)
		ui.Scroll(c.Key("model-options")).MinHeight(0).MaxHeight(maxH).WidthPercent(100).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Gap(chrome.ChoiceGap).Children(func() {
			for _, m := range models {
				val := m.Connection + "\x00" + m.Model
				isCurrent := val == current
				item := sel.Item(val).Padding(padding, 12).Gap(8).Radius(8).Justify(ui.Start).AlignItems(ui.Center).Label(m.sourceLabel(n.Role)).WidthPercent(100).Disabled(m.NeedsDownload || m.Unavailable != "").Tooltip(m.Unavailable)
				if item.Highlighted() {
					item.Background(st.hover)
				}
				item.Children(func() {
					content(m, m.sourceLabel(n.Role))
					if isCurrent {
						ui.Icon(c, iconCheck).FontSize(13).TextColor(st.activeInk).Shrink(0)
					}
				})
			}
		})
	})
	if current != before {
		for _, m := range models {
			if current == m.Connection+"\x00"+m.Model && !m.NeedsDownload && m.Unavailable == "" {
				b.chooseAIModel(o, id, n, m)
				break
			}
		}
	}
	for _, field := range shown.TextControls {
		if field.Key != "text.reasoning" {
			continue
		}
		effort, ok := n.Params.Native[field.Key].(string)
		if !ok {
			effort, _ = field.Default.(string)
		}
		chrome.ReasoningMenu(c.Key(key+"-reasoning"), field.Choices, effort, disabled, func(value string) {
			b.setAIReasoning(o, id, value)
		})
	}
}

func (b *Board) setAIReasoning(o BoardOptions, id, value string) {
	b.updateAINode(o, id, func(node *whiteboard.AINode) {
		if node.Params.Native == nil {
			node.Params.Native = map[string]any{}
		}
		node.Params.Native["text.reasoning"] = value
		delete(node.Params.Native, "text.thinking_budget")
	})
}
