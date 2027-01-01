package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func aiSettingsTextHeight(c *ui.Context, preferred float32) float32 {
	_, height := c.Size()
	if height < 600 {
		return min(preferred, 56)
	}
	if height < 760 {
		return min(preferred, 120)
	}
	return preferred
}

// aiNodeHasModel reports whether the node exposes a model selector in its
// settings header bar.
func aiNodeHasModel(n *whiteboard.AINode) bool {
	switch n.Role {
	case whiteboard.AIPrompt, whiteboard.AIImageInput, whiteboard.AI3DInput, whiteboard.AINote,
		whiteboard.AIConcat, whiteboard.AICompare, whiteboard.AICrop, whiteboard.AIResize,
		whiteboard.AIAdjust, whiteboard.AIComposite:
		return false
	case whiteboard.AIReframe:
		return n.Params.ReframeMode == "" || n.Params.ReframeMode == "ai"
	default:
		return true
	}
}

// aiSettingsContextNote returns a concise top-bar usage note for nodes that
// have no interactive content editor, avoiding a dedicated empty column.
func aiSettingsContextNote(n *whiteboard.AINode) string {
	switch n.Role {
	case whiteboard.AI3D:
		if n.Connection == "comfyui-3d" {
			if n.Model == "pixal3d" {
				return i18n.T("支持单图或正、左、后、右多视图连线，在本机生成带 PBR 贴图的模型")
			}
			if trellis3D(n.Model) {
				return i18n.T("连接一张图片，在本机生成带 PBR 贴图的模型")
			}
			return i18n.T("连接一张图片，在本机生成几何模型")
		}
	case whiteboard.AISVG:
		return i18n.T("连接一张图片，生成完整 SVG 附件")
	case whiteboard.AIRetopo:
		if n.Model == "openclare" {
			return i18n.T("使用 openclare 在本机重拓扑，另存 OBJ，不修改输入模型")
		}
		return i18n.T("连接 3D 节点的结果，在本机用 CPU 转换为四边面 OBJ") + " · " + i18n.T("支持 GLB、OBJ 和 STL；结果不含 UV 与贴图")
	}
	return ""
}

// aiHasContentEditor reports whether the node renders an interactive content
// editor (prompt, template, note picker, multi-view URLs, or model picker).
func aiHasContentEditor(n *whiteboard.AINode) bool {
	switch n.Role {
	case whiteboard.AIPrompt, whiteboard.AINote, whiteboard.AIConcat, whiteboard.AI3DInput,
		whiteboard.AIText, whiteboard.AIImage, whiteboard.AIEnhance, whiteboard.AILayers,
		whiteboard.AIVideo, whiteboard.AIAudio, whiteboard.AICutout, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D:
		return true
	case whiteboard.AI3D:
		return n.Connection != "comfyui-3d"
	default:
		return false
	}
}

const (
	aiCommonView = iota
	aiParametersView
	aiConnectionsView
)

// Keep every setting in the same popover. Content, model parameters and native
// sampling have separate columns instead of a height-limited scrolling form.
func (b *Board) aiSettingsPopup(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode) {
	s := b.aiState()
	id := e.ID
	st := boardChromeFor(o.Theme)
	ins := aiInspectorColors(o.Theme)
	disabled := b.ReadOnly || e.Locked
	effective := b.Scene.AIInputNode(n)
	simple := n.Role == whiteboard.AIPrompt || n.Role == whiteboard.AIImageInput || n.Role == whiteboard.AI3DInput || n.Role == whiteboard.AINote || n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA
	details := strings.HasPrefix(effective.Connection, "comfyui") && !simple && (effective.Connection != "comfyui" || n.Role == whiteboard.AICutout)
	inputs := b.Scene.AIInputs(id)
	if n.Role == whiteboard.AI3D || n.Role == whiteboard.AIBob3D || n.Role == whiteboard.AISculta3D || n.Role == whiteboard.AIRetopo {
		details = true
	}
	winW, winH := c.Size()
	hasContentCol := aiHasContentEditor(n) || n.Role == whiteboard.AILoRA && n.Params.LoRAStrength != nil
	hasParamsCol := !simple && n.Role != whiteboard.AICutout
	hasDetailsCol := !simple && details
	hasInputsCol := len(inputs) > 3
	resultColumn := n.Output() != nil && !simple
	count := func(groups ...bool) int {
		total := 0
		for _, shown := range groups {
			if shown {
				total++
			}
		}
		return total
	}
	mainColumns := count(hasContentCol, hasParamsCol, hasDetailsCol)
	columns := mainColumns + count(hasInputsCol, resultColumn)
	// A result or a long list of inputs must not squeeze the working
	// columns. Give them a separate view when there isn't room alongside.
	separate := (resultColumn || hasInputsCol) && winW < float32(columns)*300+40 ||
		len(inputs) > 0 && (winH < 600 || !hasContentCol || len(inputs) > 8 || n.Connection == "local-moss" || n.Role == whiteboard.AI3D)
	if separate {
		columns = mainColumns
	}
	hasNative := b.hasNativeControls(o, n)
	views := []int{aiCommonView}
	labels := []string{i18n.T("常用设置")}
	if hasNative {
		views = append(views, aiParametersView)
		labels = append(labels, i18n.T("模型参数"))
	}
	if separate {
		views = append(views, aiConnectionsView)
		labels = append(labels, i18n.T("输入与结果"))
	}
	// Right-docked studio inspector sizing (Figma Weave pattern): compact
	// single-column width by default so the central canvas stays visible,
	// expanding smoothly only for multi-group parameter nodes.
	available := max(240, winW-24)
	width := min(available, max(360, min(420, winW*.34)))
	switch {
	case columns == 2:
		width = min(available, max(690, min(780, winW*.64)))
	case columns > 2:
		width = min(available, max(float32(columns)*304, min(float32(columns)*350, winW*.84)))
	}
	if hasNative && columns > 1 {
		width = max(width, min(available, 740))
	}
	if !slices.Contains(views, s.settingsView) {
		s.settingsView = aiCommonView
	}
	pad, colGap := float32(16), float32(12)
	switch {
	case winH < 600:
		pad, colGap = 8, 8
	case winH < 760 || winW < 900:
		pad, colGap = 12, 10
	}
	// Keep short forms readable by moving secondary image options below
	// the prompt, leaving an entire line for each generation control.
	compactImage := winH < 600 && n.Role == whiteboard.AIImage
	_, cardPad, _ := aiCardSpacing(c)
	o.aiFieldWidth = (width-2-2*pad-colGap*float32(columns-1))/float32(max(1, columns)) - 2*cardPad
	s.settingsPopup.lockedRight = true
	floatingAnchoredPopup(c, "board-ai-properties-popup", s.settingsAnchor, b.lastRect, &s.panel, &s.settingsPopup, func(popup ui.Element, drag func(string, func()), togglePin func()) {
		popup.Width(width).NoShadow().Radius(12).Background(ins.shellBg).Border(1, st.border).Clip()
		ui.Column(c.Key("board-ai-props")).WidthPercent(100).Role(ui.RoleGroup).Label(i18n.T("节点属性")).Children(func() {
			ui.Row(c.Key("settings-heading")).WidthPercent(100).Padding(max(8, pad-4), pad, 0, pad).Gap(8).AlignItems(ui.Center).Children(func() {
				drag("settings-drag", func() {
					if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil {
						ui.Icon(c, icon).FontSize(16).TextColor(st.activeInk).Shrink(0)
					}
					ui.Text(c, i18n.T(aiNodeRoleName(n))).FontSize(16).FontWeight(600).TextColor(st.text).SingleLine()
					ui.Box(c).Width(1).Height(14).Background(st.divider).Shrink(0)
					// Quiet inline node name input: transparent at rest, framed on hover/focus.
					nameW := min(float32(320), width*.32)
					if width < 720 {
						nameW = 108
					}
					nameWrap := ui.Row(c.Key("identity-name")).Width(nameW).MinWidth(0).Height(28).Radius(8).Padding(0, 8).AlignItems(ui.Center)
					nameFocus := ui.Local(nameWrap, "focused", func() bool { return false })
					if *nameFocus {
						nameWrap.Background(ins.fieldBg).Border(1, st.activeInk)
					} else if !disabled && nameWrap.Hovered() {
						nameWrap.Background(ins.fieldBg).Border(1, ins.fieldBorder)
					} else {
						nameWrap.Border(1, ui.Transparent)
					}
					nameWrap.Children(func() {
						in := ui.TextInputBase(c.Key("board-ai-title"), &s.buf.title).
							WidthPercent(100).Height(24).FontSize(12.5).
							TextColor(st.text).
							Placeholder(i18n.T("自定义名称")).
							Disabled(disabled).
							Label(i18n.T("名称"))
						*nameFocus = in.Focused()
						if in.Changed() {
							b.editAINode(o, id, func(n *whiteboard.AINode) { n.Title = s.buf.title })
						}
					})
				})
				if n.Role == whiteboard.AI3D && n.Task3D != nil && winH < 600 {
					if aiGhostAction(c, o.Theme, "3d-clear-task", "清除任务", iconClose, disabled || b.AIRunning()).Tooltip(fmt.Sprintf(i18n.T("已保存任务：%s，运行将继续查询"), n.Task3D.ID) + "\n" + i18n.T("再次生成可能重新计费")).Clicked() {
						b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Task3D = nil })
					}
				}
				if len(views) > 1 {
					view := slices.Index(views, s.settingsView)
					boardSegmented(c, "settings-view", &view, labels, st)
					if s.settingsView != views[view] {
						s.settingsView = views[view]
						s.parameterPage = 0
						s.nativeText = nil
					}
				}
				if floatingPinButton(c, "settings-pin", s.settingsPopup.pinned).Clicked() {
					togglePin()
				}
				if boardIconButton(c, "close", "close", i18n.T("关闭"), false).Size(28, 28).Clicked() {
					s.panel = false
				}
			})
			body := ui.Column(c.Key("settings-body")).WidthPercent(100).Padding(pad).Gap(colGap)
			body.Children(func() {
				if s.settingsView == aiParametersView {
					b.aiNativeParameterFields(c, o, id, n, disabled, width)
					return
				}
				if s.settingsView == aiConnectionsView {
					ui.Grid(c.Key("settings-connections")).Columns(count(len(inputs) > 0, n.Output() != nil)).WidthPercent(100).Gap(colGap).AlignItems(ui.Stretch).Children(func() {
						if len(inputs) > 0 {
							aiSettingsCard(c, o.Theme, "settings-inputs", func() {
								b.aiSettingsInputs(c, o, id, n, inputs, disabled)
							})
						}
						if n.Output() != nil {
							aiSettingsCard(c, o.Theme, "settings-result", func() {
								b.aiOutputActions(c, o, id, n)
							})
						}
					})
					return
				}
				// Model bar + contextual usage/cost strip on one unified horizontal band.
				hasModel := aiNodeHasModel(n)
				ctxNote := aiSettingsContextNote(n)
				cloud3DWarn := n.Role == whiteboard.AI3D && n.Connection != "comfyui-3d"
				if hasModel || ctxNote != "" || cloud3DWarn {
					barPadV, barPadH, _ := aiCardSpacing(c)
					bar := ui.Column(c.Key("settings-identity")).WidthPercent(100).Background(ins.cardBg).Radius(8).Padding(barPadV, barPadH).Gap(8)
					if cloud3DWarn && winH < 600 {
						// Both model notices must fit above the multi-view controls.
						bar.Gap(4)
					}
					bar.Children(func() {
						if hasModel {
							ui.Row(c.Key("identity-model")).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Text(c, i18n.T(aiSourceLabel(n.Role))).FontSize(12.5).FontWeight(500).TextColor(st.muted).Shrink(0)
								ui.Row(c.Key("identity-model-select")).Grow(1).MinWidth(0).Children(func() {
									b.aiModelSelect(c, o, id, n, "board-ai-model", disabled, aiFieldHeight)
								})
							})
						}
						if ctxNote != "" && winH >= 600 {
							aiHintStrip(c, o.Theme, ctxNote)
						}
						if cloud3DWarn {
							aiWarnStrip(c, o.Theme, i18n.T("云端生成可能计费，停止等待不会取消云端任务"))
							if n.Params.Geometry.ResultFormat != "" {
								aiHintStrip(c, o.Theme, i18n.T("此格式保留原文件，原生预览仅支持 GLB"))
							}
						}
					})
				}
				// Elevated neutral cards for each active group — never allocate a blank column.
				if columns > 0 {
					ui.Grid(c.Key("settings-columns")).Columns(columns).WidthPercent(100).Gap(colGap).AlignItems(ui.Stretch).Children(func() {
						if hasContentCol {
							aiSettingsCard(c, o.Theme, "settings-content", func() {
								b.aiSettingsContent(c, o, e, n)
								if compactImage {
									b.aiPlacementField(c, o, id, n)
								}
								b.aiLyricsField(c, o, id, n, disabled)
								if n.Connection == "local-moss" && winH < 800 {
									b.aiVoiceLibrary(c, o, id, n, disabled)
								}
								if !separate && len(inputs) > 0 && len(inputs) <= 3 {
									b.aiSettingsInputs(c, o, id, n, inputs, disabled)
								}
								if simple {
									b.aiMainParamsFields(c, o, id, n)
									b.aiPlacementField(c, o, id, n)
								}
							})
						}
						if hasParamsCol {
							aiSettingsCard(c, o.Theme, "settings-parameters", func() {
								b.aiMainParamsFields(c, o, id, n)
								if !compactImage {
									b.aiPlacementField(c, o, id, n)
								}
							})
						}
						if hasDetailsCol {
							aiSettingsCard(c, o.Theme, "settings-details", func() {
								if n.Role == whiteboard.AISculta3D {
									b.aiScultaFields(c, o, id, n, disabled, false, true)
								} else if n.Role == whiteboard.AI3D {
									b.ai3DFields(c, o, id, n, disabled, true)
								} else if n.Role == whiteboard.AIBob3D {
									b.aiBobFields(c, o, id, n, disabled, true)
								} else if n.Role == whiteboard.AIRetopo {
									b.aiRemeshFields(c, o, id, n, disabled, true)
								} else {
									b.aiComfySamplingParams(c, o, id, n, disabled)
								}
							})
						}
						if !separate && hasInputsCol {
							aiSettingsCard(c, o.Theme, "settings-inputs", func() {
								b.aiSettingsInputs(c, o, id, n, inputs, disabled)
							})
						}
						if !separate && resultColumn {
							aiSettingsCard(c, o.Theme, "settings-result", func() {
								b.aiOutputActions(c, o, id, n)
							})
						}
					})
				}
				if !separate && !resultColumn && (n.Output() != nil || n.Role == whiteboard.AIImageInput) {
					aiSettingsCard(c, o.Theme, "settings-result-inline", func() {
						b.aiOutputActions(c, o, id, n)
					})
				}
			})
			if s.settingsView == aiCommonView && aiRunnableRole(n.Role) && winH >= 600 {
				ui.Row(c.Key("settings-footer")).WidthPercent(100).Padding(0, pad, pad, pad).AlignItems(ui.Center).Children(func() {
					b.aiRunControls(c, o, id)
				})
			}
		})
	})
}

func aiSettingsPager(c *ui.Context, theme *ui.Theme, page *int, pages int) {
	if pages <= 1 {
		return
	}
	if aiGhostAction(c, theme, "page-previous", "上一页", nil, *page == 0).Clicked() {
		*page--
	}
	ui.Text(c, fmt.Sprintf("%d / %d", *page+1, pages)).FontSize(12).FontFeatures("tnum").TextColor(boardChromeFor(theme).muted)
	if aiGhostAction(c, theme, "page-next", "下一页", nil, *page == pages-1).Clicked() {
		*page++
	}
}

func (b *Board) aiSettingsInputs(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, inputs []whiteboard.AIInput, disabled bool) {
	if len(inputs) == 0 {
		return
	}
	ins := aiInspectorColors(o.Theme)
	st := ins.chrome
	title := fmt.Sprintf(i18n.T("输入（%d）"), len(inputs))
	columns := 1
	s := b.aiState()
	if s.settingsView == aiConnectionsView {
		// The result already occupies half the panel. Avoid splitting the
		// remaining space again unless both source names will fit.
		width, height := c.Size()
		reserved := float32(180)
		if height < 600 {
			reserved = 128
		}
		rows := max(1, int((height-reserved)/36))
		if len(inputs) > rows && (n.Output() == nil || width >= 1080) {
			columns = 2
		}
		perPage := columns * rows
		pages := (len(inputs) + perPage - 1) / perPage
		s.parameterPage = min(s.parameterPage, pages-1)
		aiCardHeader(c, o.Theme, title, func() {
			aiSettingsPager(c, o.Theme, &s.parameterPage, pages)
		})
		start := s.parameterPage * perPage
		inputs = inputs[start:min(start+perPage, len(inputs))]
	} else {
		aiCardHeader(c, o.Theme, title, nil)
	}
	ui.Grid(c.Key("input-rows")).Columns(columns).Gap(8).WidthPercent(100).Children(func() {
		for _, in := range inputs {
			sl, _ := whiteboard.AISlotByName(b.Scene.AIInputNode(n), in.Slot)
			ui.Row(c.Key("in-"+in.Slot)).Height(28).Padding(0, 8).Gap(8).Radius(8).Background(ins.fieldBg).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconLink).FontSize(12).TextColor(st.activeInk).Shrink(0)
				ui.Text(c, aiSlotLabel(sl)).FontSize(11.5).FontWeight(500).TextColor(st.muted).SingleLine().Shrink(0)
				ui.Text(c, b.aiSourceName(b.Scene.ElementByID(in.From))).FontSize(12).TextColor(st.text).SingleLine().Grow(1).MinWidth(0)
				if boardIconButton(c, "disconnect", "close", i18n.T("断开连接"), false).Size(22, 22).Disabled(disabled).Clicked() {
					b.deleteAILink(aiLinkRef{id, in.Slot}, o)
				}
			})
		}
	})
}
