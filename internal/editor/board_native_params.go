package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func (b *Board) nativeControls(o BoardOptions, n *whiteboard.AINode) []localresource.NativeControl {
	if n.Role == whiteboard.AIRetopo && n.Model == "openclare" {
		return openClareControls(n)
	}
	if (n.Role == whiteboard.AIText || n.Role == whiteboard.AIPromptRefine || n.Role == whiteboard.AIThree3D || n.Role == whiteboard.AISculta3D || n.Role == whiteboard.AIBob3D) && o.AI != nil && o.AI.Models != nil {
		var out []localresource.NativeControl
		for _, m := range o.AI.Models(n.Role) {
			if m.Model == n.Model && m.Connection == n.Connection {
				effort, overridden := n.Params.Native["text.reasoning"].(string)
				for _, p := range m.TextControls {
					if p.Key == "text.reasoning" && !overridden {
						effort, _ = p.Default.(string)
					}
					if p.Key == "text.thinking_budget" {
						if effort == "" || effort == "off" {
							continue
						}
						if overridden {
							p.Default = float64(0)
						}
					}
					kind := "INT"
					step := 1.0
					if p.Key == "text.temperature" {
						kind = "FLOAT"
						step = .05
					}
					if len(p.Choices) > 0 {
						kind = "COMBO"
					}
					out = append(out, localresource.NativeControl{Key: p.Key, Label: p.Label, Kind: kind, Default: p.Default, Min: 0, Max: p.Max, Step: step, Choices: p.Choices})
				}
				break
			}
		}
		return out
	}
	effective := b.Scene.AIInputNode(n)
	base := effective.Model
	if flow, err := b.Scene.AIModelFlow(n.LinkAt("model")); err == nil && flow != nil {
		base = flow.Model
	}
	var specs localresource.ComfyInputSpecs
	if o.AI != nil && o.AI.NativeSpecs != nil {
		specs = o.AI.NativeSpecs()
	}
	connection := effective.Connection
	if connection == "comfyui" && n.Role == whiteboard.AIUpscale {
		connection = "comfyui-upscale"
	}
	controls := localresource.NativeControls(connection, base, specs)
	if n.Role == whiteboard.AILoRA {
		return nil
	}
	if n.Role == whiteboard.AIModel {
		return slices.DeleteFunc(controls, func(c localresource.NativeControl) bool { return !c.Loader })
	}
	return controls
}

// Advanced controls use bounded pages of flat columns. No setting is clipped
// or hidden in a scroll area on a small window; keyboard focus stays available.
func (b *Board) aiNativeParameterFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool, width float32) {
	controls := b.nativeControls(o, n)
	openClare := n.Role == whiteboard.AIRetopo && n.Model == "openclare"
	inherited := map[string]any{}
	if n.LinkAt("model") != "" {
		if flow, err := b.Scene.AIModelFlow(n.LinkAt("model")); err == nil && flow != nil {
			inherited = flow.Native
		}
	}
	effectiveValues := map[string]any{}
	for _, field := range controls {
		effectiveValues[field.Key] = field.Default
	}
	for key, value := range inherited {
		effectiveValues[key] = value
	}
	for key, value := range n.Params.Native {
		effectiveValues[key] = value
	}
	winW, winH := c.Size()
	const columnGap, minColumnWidth, rowGap = 20, 280, 12
	columns := max(1, min(3, int((width+columnGap)/(minColumnWidth+columnGap))))
	reserved, rowHeight := float32(210), float32(80)
	if winW < 640 {
		reserved += aiFieldHeight + 8 // Page selector below the heading.
	}
	if winH < 600 {
		// Compact fields put the caption beside the control, without a slider.
		rowHeight = aiFieldHeight + rowGap
	} else if openClare {
		rowHeight = 96
	}
	rows := max(1, int((winH-reserved)/rowHeight))
	perPage := columns * rows
	pages := max(1, (len(controls)+perPage-1)/perPage)
	s := b.aiState()
	s.parameterPage = max(0, min(s.parameterPage, pages-1))
	set := func(key string, value any) {
		if disabled {
			return
		}
		if openClare {
			b.setOpenClareSetting(o, id, key, value)
			return
		}
		b.updateAINode(o, id, func(node *whiteboard.AINode) {
			if node.Params.Native == nil {
				node.Params.Native = map[string]any{}
			}
			node.Params.Native[key] = value
		})
	}
	aiSettingsColumn(c, "native-card").WidthPercent(100).Children(func() {
		aiCardHeader(c, o.Theme, "模型参数", func() {
			ui.Row(c.Key("native-navigation")).Gap(8).AlignItems(ui.Center).Children(func() {
				aiSettingsPager(c, o.Theme, &s.parameterPage, pages)
				if aiGhostAction(c, o.Theme, "native-reset", "恢复模型参数默认值", iconRefreshCW, disabled).Clicked() {
					if openClare {
						b.setOpenClareSetting(o, id, "", nil)
					} else {
						b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Native = nil })
					}
					s.nativeText = nil
				}
			})
		})
		begin := s.parameterPage * perPage
		end := min(begin+perPage, len(controls))
		// This page has its own columns. A short final page can use fewer
		// columns, so measure its pickers against the actual space they share.
		columnRows := max(1, (end-begin+columns-1)/columns)
		visibleColumns := (end - begin + columnRows - 1) / columnRows
		o.aiFieldWidth = (width+columnGap)/float32(max(1, visibleColumns)) - columnGap
		ui.Row(c.Key("native-columns")).WidthPercent(100).Gap(columnGap).AlignItems(ui.Start).Children(func() {
			for col := range visibleColumns {
				first := begin + col*columnRows
				last := min(first+columnRows, end)
				ui.Column(c.Key(fmt.Sprint("native-column-", col))).Grow(1).Basis(0).MinWidth(0).Gap(rowGap).Children(func() {
					for _, field := range controls[first:last] {
						fieldDisabled := disabled || !field.Enabled(effectiveValues)
						value, exists := n.Params.Native[field.Key]
						if !exists {
							value, exists = inherited[field.Key]
						}
						if !exists {
							value = field.Default
						}
						key := id + ":" + field.Key
						switch field.Kind {
						case "FLOAT", "INT":
							v, _ := value.(float64)
							aiParamNumber(c, key, field.Label, v, field.Min, field.Max, field.Step, fieldDisabled, func(v float64) { set(field.Key, v) })
						case "COMBO":
							v, _ := value.(string)
							if field.Key == "text.reasoning" {
								labels := make([]string, len(field.Choices))
								for index, choice := range field.Choices {
									labels[index] = chrome.ReasoningLabel(choice)
								}
								if next := aiParamChoice(c, o, key, field.Label, v, field.Choices, labels, fieldDisabled); next != v {
									b.setAIReasoning(o, id, next)
								}
								continue
							}
							if next := aiParamChoice(c, o, key, field.Label, v, field.Choices, field.Choices, fieldDisabled); next != v {
								set(field.Key, next)
							}
						case "BOOLEAN":
							v, _ := value.(bool)
							if next, changed := aiSwitchRow(c, o.Theme, "native-bool-"+key, field.Label, v, fieldDisabled); changed {
								set(field.Key, next)
							}
						case "STRING":
							v, _ := value.(string)
							if s.nativeText == nil {
								s.nativeText = map[string]*string{}
							}
							buf := s.nativeText[key]
							if buf == nil {
								buf = new(string)
								*buf = v
								s.nativeText[key] = buf
							} else if *buf != v {
								// Undo and upstream edits replace saved state while the
								// settings stay open; reflect that state in the text widget.
								*buf = v
							}
							changed := false
							aiField(c, "native-field-"+key, field.Label, func(compact bool) {
								in := chrome.TextInput(c.Key("native-text-"+key), buf).Disabled(fieldDisabled).Label(i18n.T(field.Label))
								if compact {
									in.WidthPercent(50).Height(28)
								} else {
									in.WidthPercent(100).Height(aiFieldHeight)
								}
								changed = in.Changed()
							})
							if changed {
								set(field.Key, *buf)
							}
						}
						if err := field.Validate(value); err != nil {
							ui.Text(c, i18n.T("参数值超出模型支持范围")).FontSize(12).TextColor(o.Theme.Danger)
						}
					}
				})
			}
		})
	})
}

func (b *Board) hasNativeControls(o BoardOptions, n *whiteboard.AINode) bool {
	return (n.Role == whiteboard.AIRetopo && n.Model == "openclare" || n.Role == whiteboard.AIText || n.Role == whiteboard.AIThree3D || n.Role == whiteboard.AISculta3D || n.Role == whiteboard.AIBob3D || strings.HasPrefix(b.Scene.AIInputNode(n).Connection, "comfyui") || n.Connection == "local-ncnn" || n.Connection == "local-moss") && len(b.nativeControls(o, n)) > 0
}
