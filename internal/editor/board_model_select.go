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

func (m BoardAIModel) modelLabel() string {
	name := cmpOr(m.Name, m.Model)
	if m.NeedsDownload {
		name += " · " + i18n.T("未下载")
	} else if m.Unavailable != "" {
		name += " · " + m.Unavailable
	}
	return name
}

func (m BoardAIModel) localModel() bool {
	return m.Local || m.Connection == "local" || strings.HasPrefix(m.Connection, "local-") || strings.HasPrefix(m.Connection, "comfyui")
}

func (m BoardAIModel) sourceTag() string {
	if m.localModel() {
		return i18n.T("本地模型")
	}
	return i18n.T("供应商模型")
}

func (m BoardAIModel) providerName() string {
	if m.ConnectionName != "" {
		return m.ConnectionName
	}
	if strings.HasPrefix(m.Connection, "comfyui") {
		return "ComfyUI"
	}
	if m.localModel() {
		return "FreeFolio"
	}
	return i18n.T("供应商")
}

// Keep the full source in the accessible option name, even when the
// corresponding group heading has scrolled out of view.
func (m BoardAIModel) label() string {
	return m.sourceTag() + " · " + m.providerName() + " · " + m.modelLabel()
}

func (m BoardAIModel) sourceLabel(role whiteboard.AIRole) string {
	if role == whiteboard.AIRetopo {
		return m.modelLabel()
	}
	return m.label()
}

func (m BoardAIModel) sourceColor() ui.Color {
	if strings.HasPrefix(m.Connection, "comfyui") {
		return ui.Hex("#9159C7")
	}
	if m.localModel() {
		return ui.Hex("#27965B")
	}
	return ui.Hex("#397BC8")
}

// Keep provider and model order from settings. Local packs for one engine
// can occur on either side of the configured connections.
func aiModelGroups(models []BoardAIModel) [][]BoardAIModel {
	type provider struct {
		name  string
		local bool
	}
	indices := make(map[provider]int)
	var groups [][]BoardAIModel
	for _, m := range models {
		key := provider{m.providerName(), m.localModel()}
		i, ok := indices[key]
		if !ok {
			i = len(groups)
			indices[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], m)
	}
	return groups
}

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
	label := shown.modelLabel()
	grouped := n.Role != whiteboard.AIRetopo
	if n.Model == "" {
		label = i18n.T("选择模型")
	} else if grouped && (shown.ConnectionName != "" || shown.localModel()) {
		label = shown.providerName() + " / " + label
	}
	textSize := float32(12.5)
	inlineCard := height <= 26
	padH := float32(10)
	bgCol := ins.fieldBg
	borderCol := ins.fieldBorder
	radius := float32(8)
	if inlineCard {
		textSize = 12
		padH = 8
		bgCol = st.controlBg
		borderCol = ui.Transparent
		radius = 7
	}
	trig := sel.Trigger.Height(height).Grow(1).MinWidth(0).Padding(0, padH).Gap(6).Justify(ui.Start).AlignItems(ui.Center).Background(bgCol).Radius(radius).Disabled(disabled).Label(i18n.T(aiSourceLabel(n.Role))).Value(label).Description(label)
	if n.Model != "" {
		trig.Description(shown.sourceLabel(n.Role))
	}
	tooltipIfTruncated(trig, label)
	if !disabled && trig.Hovered() {
		if inlineCard {
			trig.Background(st.controlHover)
		}
		borderCol = st.border
	}
	if trig.FocusVisible() || !inlineCard && trig.Focused() {
		borderCol = st.activeInk
	}
	trig.Border(1, borderCol).Children(func() {
		if n.Model != "" {
			ui.Box(c).Size(7, 7).Radius(999).Background(shown.sourceColor()).Shrink(0)
		}
		ui.Text(c, label).FontSize(textSize).TextColor(st.text).Grow(1).MinWidth(0).TextAlign(ui.Start).SingleLine()
		if zoom != 1 {
			boardScaledIcon(c, iconChevron, 12, st.muted, zoom)
		} else {
			ui.Icon(c, iconChevron).FontSize(12).TextColor(st.muted).Shrink(0)
		}
	})
	sel.Popup(func(panel ui.Element) {
		theme := o.Theme
		if theme == nil {
			theme = c.Theme()
		}
		groups := [][]BoardAIModel{models}
		var width float32
		if grouped {
			groups = aiModelGroups(models)
			for _, group := range groups {
				m := group[0]
				w, _ := c.MeasureText(0, ui.Span{Text: m.providerName(), Size: 12, Weight: 500})
				tag, _ := c.MeasureText(0, ui.Span{Text: m.sourceTag(), Size: 11.5})
				// The panel already budgets a trailing check and its gap.
				width = max(width, w+tag+12)
			}
		}
		for _, m := range models {
			w, _ := c.MeasureText(0, ui.Span{Text: m.modelLabel(), Size: textSize})
			width = max(width, w)
		}
		maxH, padding := aiMenuPanel(c, panel, trig, theme, width, grouped)
		ui.Scroll(c.Key("model-options")).MinHeight(0).MaxHeight(maxH).WidthPercent(100).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Gap(chrome.ChoiceGap).Children(func() {
			for i, group := range groups {
				indent := float32(12)
				if grouped {
					m := group[0]
					indent += 16
					header := ui.Row(c.Key(i)).WidthPercent(100).Padding(4, 12).Gap(8).Justify(ui.Start).AlignItems(ui.Center)
					if i > 0 {
						header.Margin(6, 0, 0, 0)
					}
					header.Children(func() {
						ui.Box(c).Size(8, 8).Radius(999).Background(m.sourceColor()).Shrink(0)
						tooltipIfTruncated(ui.Text(c, m.providerName()).FontSize(12).FontWeight(500).TextColor(st.text).SingleLine().Grow(1).MinWidth(0), m.providerName())
						ui.Row(c).Height(20).PaddingX(6).Radius(6).Background(st.text.Alpha(0.06)).AlignItems(ui.Center).Shrink(0).Children(func() {
							ui.Text(c, m.sourceTag()).FontSize(11.5).TextColor(st.muted).NoWrap()
						})
					})
				}
				for _, m := range group {
					val := m.Connection + "\x00" + m.Model
					isCurrent := val == current
					item := sel.Item(val).Padding(padding, 12, padding, indent).Gap(8).Radius(8).Justify(ui.Start).AlignItems(ui.Center).Label(m.sourceLabel(n.Role)).WidthPercent(100).Disabled(m.NeedsDownload || m.Unavailable != "").Tooltip(m.Unavailable)
					if item.Highlighted() {
						item.Background(st.hover)
					}
					item.Children(func() {
						tooltipIfTruncated(ui.Text(c, m.modelLabel()).FontSize(textSize).TextColor(st.text).Grow(1).MinWidth(0).TextAlign(ui.Start).SingleLine(), m.sourceLabel(n.Role))
						if isCurrent {
							ui.Icon(c, iconCheck).FontSize(13).TextColor(st.activeInk).Shrink(0)
						}
					})
				}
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
