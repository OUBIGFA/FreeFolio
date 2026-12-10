package editor

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func aiSettingsTextHeight(c *ui.Context, preferred float32) float32 {
	_, height := c.Size()
	if height < 600 {
		return min(preferred, 48)
	}
	if height < 800 {
		return min(preferred, 72)
	}
	return preferred
}

// Keep every setting in the same popover. Content, model parameters and native
// sampling have separate columns instead of a height-limited scrolling form.
func (b *Board) aiSettingsPopup(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode) {
	s := b.aiState()
	id := e.ID
	st := boardChromeFor(o.Theme)
	disabled := b.ReadOnly || e.Locked
	effective := b.Scene.AIInputNode(n)
	simple := n.Role == whiteboard.AIPrompt || n.Role == whiteboard.AIImageInput || n.Role == whiteboard.AI3DInput || n.Role == whiteboard.AINote || n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA
	details := strings.HasPrefix(effective.Connection, "comfyui") && !simple && (effective.Connection != "comfyui" || n.Role == whiteboard.AICutout)
	columns := 2
	if simple {
		columns = 1
	} else if details {
		columns = 3
	}
	inputs := b.Scene.AIInputs(id)
	if n.Role == whiteboard.AI3D || n.Role == whiteboard.AIRetopo {
		details = true
		columns = 3
	}
	if len(inputs) > 3 {
		columns++
	}
	resultColumn := n.Output() != nil && !simple
	if resultColumn {
		columns++
	}
	winW, winH := c.Size()
	if (n.Role == whiteboard.AI3D || n.Role == whiteboard.AIRetopo) && (winH < 600 || winW < 1000) {
		resultColumn = false
		columns = 3
	}
	width := min(float32(columns)*320+48+float32(columns-1)*32, max(240, winW-24))
	if s.parameterView {
		width = min(1040, max(240, winW-24))
	}
	// Room in and around the panel's parts, tighter in a short window.
	pad, gap, sectionGap := float32(24), float32(16), float32(24)
	switch {
	case winH < 600:
		pad, gap, sectionGap = 12, 8, 8
	case winH < 760:
		pad, gap, sectionGap = 16, 12, 12
	}
	floatingAnchoredPopup(c, "board-ai-properties-popup", s.settingsAnchor, &s.panel, &s.settingsPopup, func(popup ui.Element, drag func(string, func()), togglePin func()) {
		boardSurface(popup, st).Width(width).Radius(16)
		ui.Column(c.Key("board-ai-props")).WidthPercent(100).Role(ui.RoleGroup).Label(i18n.T("节点属性")).Children(func() {
			// Header: draggable icon and kind, the view switch, pin, and close.
			ui.Row(c.Key("settings-heading")).Padding(pad-4, pad-8, gap, pad).Gap(12).AlignItems(ui.Center).Children(func() {
				drag("settings-drag", func() {
					if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil {
						ui.Icon(c, icon).FontSize(18).TextColor(o.Theme.Accent).Shrink(0)
					}
					ui.Text(c, i18n.T(aiRoleNames[n.Role])).FontSize(16).FontWeight(600).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
				})
				if n.Role == whiteboard.AI3D && n.Task3D != nil && winH < 600 {
					if ui.Button(c.Key("3d-clear-task"), i18n.T("清除任务")).Disabled(disabled || b.AIRunning()).Tooltip(fmt.Sprintf(i18n.T("已保存任务：%s，运行将继续查询"), n.Task3D.ID) + "\n" + i18n.T("再次生成可能重新计费")).Clicked() {
						b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Task3D = nil })
					}
				}
				if b.hasNativeControls(o, n) {
					view := 0
					if s.parameterView {
						view = 1
					}
					before := view
					boardSegmented(c, "settings-view", &view, []string{i18n.T("常用设置"), i18n.T("模型参数")}, st)
					if view != before {
						s.parameterView = view == 1
						s.parameterPage = 0
						s.nativeText = nil
					}
				} else {
					s.parameterView = false
				}
				if floatingPinButton(c, "settings-pin", s.settingsPopup.pinned).Clicked() {
					togglePin()
				}
				if boardIconButton(c, "close", "close", i18n.T("关闭"), false).Size(32, 32).Clicked() {
					s.panel = false
				}
			})
			body := ui.Column(c.Key("settings-body")).WidthPercent(100).Padding(0, pad, pad, pad).Gap(sectionGap)
			body.Children(func() {
				if s.parameterView {
					b.aiNativeParameterFields(c, o, id, n, disabled)
					return
				}
				ui.Row(c.Key("settings-identity")).Gap(16).AlignItems(ui.Start).Children(func() {
					ui.Column(c.Key("identity-name")).Grow(1).MinWidth(0).Children(func() {
						aiField(c, "name-field", "名称", func(compact bool) {
							in := ui.TextInput(c.Key("board-ai-title"), &s.buf.title).Disabled(disabled).Label(i18n.T("名称"))
							if compact {
								in.WidthPercent(50).Height(28)
							} else {
								in.WidthPercent(100).Height(aiFieldHeight)
							}
							if in.Changed() {
								b.editAINode(o, id, func(n *whiteboard.AINode) { n.Title = s.buf.title })
							}
						})
					})
					if n.Role != whiteboard.AIPrompt && n.Role != whiteboard.AIImageInput && n.Role != whiteboard.AI3DInput && n.Role != whiteboard.AINote && n.Role != whiteboard.AIConcat && n.Role != whiteboard.AICompare && n.Role != whiteboard.AICrop && n.Role != whiteboard.AIResize && n.Role != whiteboard.AIAdjust && n.Role != whiteboard.AIComposite && !(n.Role == whiteboard.AIReframe && n.Params.ReframeMode != "" && n.Params.ReframeMode != "ai") {
						ui.Column(c.Key("identity-model")).Grow(2).MinWidth(0).Children(func() { b.aiModelField(c, o, id, n) })
					}
				})
				// Columns of sections, apart by whitespace alone.
				if n.Role == whiteboard.AI3D && winH < 600 && n.Connection != "comfyui-3d" {
					ui.Text(c, i18n.T("云端生成可能计费，停止等待不会取消云端任务")).FontSize(12).TextColor(st.muted)
				}
				ui.Row(c.Key("settings-columns")).Gap(32).AlignItems(ui.Start).Children(func() {
					column := func(key string, fill func()) {
						ui.Column(c.Key(key)).Grow(1).MinWidth(0).Gap(gap).Children(fill)
					}
					column("settings-content", func() {
						b.aiSettingsContent(c, o, e, n)
						b.aiLyricsField(c, o, id, n, disabled)
						if len(inputs) <= 3 {
							b.aiSettingsInputs(c, o, id, n, inputs, disabled)
						}
						if simple {
							b.aiMainParamsFields(c, o, id, n)
							b.aiPlacementField(c, o, id, n)
						}
					})
					if !simple {
						column("settings-parameters", func() {
							b.aiMainParamsFields(c, o, id, n)
							b.aiPlacementField(c, o, id, n)
						})
						if details {
							column("settings-details", func() {
								if n.Role == whiteboard.AI3D {
									b.ai3DFields(c, o, id, n, disabled, true)
								} else if n.Role == whiteboard.AIRetopo {
									b.aiRemeshFields(c, o, id, n, disabled, true)
								} else {
									b.aiComfySamplingParams(c, o, id, n, disabled)
								}
							})
						}
					}
					if len(inputs) > 3 {
						column("settings-inputs", func() { b.aiSettingsInputs(c, o, id, n, inputs, disabled) })
					}
					if resultColumn {
						column("settings-result", func() { b.aiOutputActions(c, o, id, n) })
					}
				})
				if !resultColumn && !(n.Role == whiteboard.AI3D && winH < 600) {
					b.aiOutputActions(c, o, id, n)
				}
			})
			// Footer: running is the panel's main action, at its bottom right.
			// A window too short for it keeps the node's own run button and
			// the selection bar's upstream run instead.
			if !s.parameterView && aiRunnableRole(n.Role) && winH >= 600 {
				ui.Row(c.Key("settings-footer")).WidthPercent(100).Padding(gap, pad, pad, pad).Background(st.surfaceMuted).Children(func() {
					b.aiRunControls(c, o, id)
				})
			}
		})
	})
}

func (b *Board) aiSettingsInputs(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, inputs []whiteboard.AIInput, disabled bool) {
	if len(inputs) == 0 {
		return
	}
	st := boardChromeFor(o.Theme)
	aiPropSection(c, o, fmt.Sprintf(i18n.T("输入（%d）"), len(inputs)))
	_, height := c.Size()
	columns := 1
	if height < 600 && len(inputs) > 8 {
		columns = 2
	}
	ui.Grid(c.Key("input-rows")).Columns(columns).Gap(4).WidthPercent(100).Children(func() {
		for i, in := range inputs {
			sl, _ := whiteboard.AISlotByName(b.Scene.AIInputNode(n), in.Slot)
			ui.Row(c.Key(fmt.Sprint("in", i))).Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, aiSlotLabel(sl)).FontSize(12).TextColor(st.muted).SingleLine()
				ui.Text(c, b.aiSourceName(b.Scene.ElementByID(in.From))).FontSize(12).TextColor(st.text).SingleLine().Grow(1).MinWidth(0)
				if boardIconButton(c, "disconnect", "close", i18n.T("断开连接"), false).Size(22, 22).Disabled(disabled).Clicked() {
					b.deleteAILink(aiLinkRef{id, in.Slot}, o)
				}
			})
		}
	})
}
