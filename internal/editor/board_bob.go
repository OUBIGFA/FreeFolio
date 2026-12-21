package editor

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func (b *Board) aiScultaContent(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	_, height := c.Size()
	short := height < 600
	s := b.aiState()
	aiCardHeader(c, o.Theme, "建模要求", nil)
	linked := b.aiPromptSource(n)
	value, placeholder := &b.ai.buf.instruction, i18n.T("描述目标 3D 造型、尺寸、材质、灯光，或输入修改要求")
	if linked != "" {
		value, placeholder = new(string), fmt.Sprintf(i18n.T("已连接：%s"), linked)
	}
	instrH := aiSettingsTextHeight(c, 120)
	area := b.aiPanelTextArea(c, "sculta-prompt", value, instrH, o.Theme).Radius(8).FontSize(12.5).Placeholder(placeholder).Disabled(disabled || linked != "").Label(i18n.T("建模说明"))
	if s.focusInstruction && linked == "" && !disabled {
		area.Focus()
		s.focusInstruction = false
	}
	if area.Changed() {
		b.setAINodeText(o, id, b.ai.buf.instruction)
	}
	if !short {
		aiHintStrip(c, o.Theme, i18n.T("在隔离工作目录中运行官方 Sculta 建模"))
	}
}

func (b *Board) aiModelScriptContent(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	width, height := c.Size()
	short := height < 600
	narrow := width < 760
	s := b.aiState()
	three := n.Role == whiteboard.AIThree3D
	local := localModelScript(n)
	script := n.ModelScript()
	setScript := func(value string) {
		b.ai.buf.modelScript = value
		b.updateAINode(o, id, func(node *whiteboard.AINode) { node.SetModelScript(value) })
	}
	var headerActions func()
	if three && strings.TrimSpace(script) == "" {
		headerActions = func() {
			if aiGhostAction(c, o.Theme, "three-example", "插入示例", iconCode, disabled).Clicked() {
				setScript(model3d.ThreeExample)
			}
		}
	}
	if !narrow && strings.TrimSpace(script) != "" {
		headerActions = func() {
			if aiGhostAction(c, o.Theme, "bob-copy-script", "复制脚本", iconCopy, false).Clicked() {
				b.services.WriteClipboard(script)
			}
			if aiGhostAction(c, o.Theme, "bob-clear-script", "清空脚本", iconClose, disabled).Clicked() {
				setScript("")
			}
		}
	}
	aiCardHeader(c, o.Theme, i18n.T("建模与脚本"), headerActions)
	if o.AI != nil && o.AI.ImportModelScript != nil && strings.TrimSpace(script) == "" {
		if aiGhostAction(c, o.Theme, "model-import", "导入脚本", iconCode, disabled).Clicked() {
			o.AI.ImportModelScript(n.ModelScriptExt(), func(value string, err error) {
				if err != nil {
					b.err = err
					return
				}
				element := b.Scene.ElementByID(id)
				if element == nil || element.IsDeleted || element.Locked || b.ReadOnly || s.edit != id {
					return
				}
				if current := b.aiNode(element); current != nil && current.Role == n.Role && current.ModelScript() == script {
					setScript(value)
				}
			})
		}
	}
	if local {
		if !short {
			if three {
				aiHintStrip(c, o.Theme, i18n.T("在本机执行脚本，使用 scene 添加物体，使用 input 读取上游模型"))
			} else {
				aiHintStrip(c, o.Theme, i18n.T("在本机执行下方 Bob 脚本，不调用对话模型"))
			}
		}
	} else {
		linked := b.aiPromptSource(n)
		value, placeholder := &b.ai.buf.instruction, i18n.T("描述目标 3D 造型、尺寸、材质、灯光，或输入修改要求")
		if linked != "" {
			value, placeholder = new(string), fmt.Sprintf(i18n.T("已连接：%s"), linked)
		}
		instrH := aiSettingsTextHeight(c, 84)
		area := b.aiPanelTextArea(c, "bob-prompt", value, instrH, o.Theme).Radius(8).FontSize(12.5).Placeholder(placeholder).Disabled(disabled || linked != "").Label(i18n.T("建模说明"))
		if s.focusInstruction && linked == "" && !disabled {
			area.Focus()
			s.focusInstruction = false
		}
		if area.Changed() {
			b.setAINodeText(o, id, b.ai.buf.instruction)
		}
	}
	scriptH := aiSettingsTextHeight(c, 118)
	if local {
		scriptH = aiSettingsTextHeight(c, 180)
	}
	placeholder, label := i18n.T("Bob .pipe 脚本：AI 运行后自动写入，也可直接手改并重跑"), i18n.T("Bob 脚本")
	if three {
		placeholder, label = i18n.T("输入 JavaScript，或让 AI 根据建模说明生成脚本"), i18n.T("Three.js 脚本")
		if local {
			placeholder = i18n.T("输入 JavaScript，或插入示例后运行")
		}
	}
	scriptArea := b.aiPanelTextArea(c, "model-script", &b.ai.buf.modelScript, scriptH, o.Theme).Radius(8).FontSize(12).Placeholder(placeholder).Disabled(disabled).Label(label)
	if scriptArea.Changed() {
		b.editAINode(o, id, func(node *whiteboard.AINode) { node.SetModelScript(b.ai.buf.modelScript) })
	}
	if !three && !short && strings.TrimSpace(n.Params.Bob.Report) != "" {
		aiHintStrip(c, o.Theme, n.Params.Bob.Report)
	}
	if !short && n.Checkpoint.HasProgress() {
		aiHintStrip(c, o.Theme, i18n.T("已保留上次中断时的中间进度，点击「继续生成」可在原基础上接着完成"))
	}
}

func (b *Board) aiBobFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled, details bool) {
	opts := n.Params.Bob
	v, err := opts.Values()
	if err != nil {
		v, _ = model3d.BobOptions{}.Values()
	}
	set := func(fn func(*model3d.BobOptions)) {
		if !disabled {
			b.updateAINode(o, id, func(node *whiteboard.AINode) { fn(&node.Params.Bob) })
		}
	}
	if details {
		aiCardHeader(c, o.Theme, "AI 建模策略", func() {
			defaults, _ := model3d.NewBobOptions().Values()
			hasCustom := err != nil || v != defaults
			if aiGhostAction(c, o.Theme, "bob-defaults", "恢复默认参数", iconRefreshCW, disabled || !hasCustom).Clicked() {
				set(func(p *model3d.BobOptions) {
					savedScript, savedReport := p.Script, p.Report
					*p = model3d.NewBobOptions()
					p.Script, p.Report = savedScript, savedReport
				})
			}
		})
		aiParamNumber(c, "bob-max-steps", "最大迭代轮数", float64(v.MaxSteps), 1, 12, 1, disabled || n.Connection == "local-bob", func(x float64) {
			set(func(p *model3d.BobOptions) { p.MaxSteps = int(x) })
		})
		if val, changed := aiSwitchRow(c, o.Theme, "bob-visual-review", "视觉自检预览", v.VisualReview, disabled || n.Connection == "local-bob"); changed {
			set(func(p *model3d.BobOptions) { p.VisualReview = &val })
		}
		if val, changed := aiSwitchRow(c, o.Theme, "bob-iterative", "基于已有脚本增量修改", v.IterativeEdit, disabled || n.Connection == "local-bob"); changed {
			set(func(p *model3d.BobOptions) { p.IterativeEdit = &val })
		}
		_, height := c.Size()
		if height >= 760 {
			aiHintStrip(c, o.Theme, i18n.T("支持任意供应商对话模型，可连接参考图与 3D 模型辅助建模"))
		}
		return
	}

	aiCardHeader(c, o.Theme, "导出与渲染", nil)
	if fmtChoice := aiSegmentedChoice(c, o.Theme, "bob-format", "3D 格式", v.Format, []string{"glb", "stl", "obj"}, []string{"GLB", "STL", "OBJ"}, disabled); fmtChoice != v.Format {
		set(func(p *model3d.BobOptions) { p.Format = fmtChoice })
	}
	if sceneVal, changed := aiSwitchRow(c, o.Theme, "bob-scene", "导出整场景（含灯光相机）", v.Scene, disabled); changed {
		set(func(p *model3d.BobOptions) { p.Scene = &sceneVal })
	}
	if renderChoice := aiSegmentedChoice(c, o.Theme, "bob-render", "路径追踪渲染", v.RenderMode, []string{"png", "gif", "none"}, translated("PNG 静态", "GIF 动画", "仅模型"), disabled); renderChoice != v.RenderMode {
		set(func(p *model3d.BobOptions) { p.RenderMode = renderChoice })
	}
	if v.RenderMode != "none" {
		sizeLabels := []string{i18n.T("跟随脚本"), "800×600", "1024×1024", "1280×720", "1920×1080"}
		curSize := opts.RenderSize
		if sz := aiSelectControl(c, o.Theme, "bob-size", "渲染尺寸", curSize, model3d.BobRenderSizes, sizeLabels, disabled); sz != curSize {
			set(func(p *model3d.BobOptions) { p.RenderSize = sz })
		}
		aiParamNumber(c, "bob-spp", "采样数 SPP（0 跟随脚本）", float64(v.SPP), 0, 512, 8, disabled, func(x float64) {
			set(func(p *model3d.BobOptions) { p.SPP = int(x) })
		})
	}
	if v.RenderMode == "gif" {
		aiParamNumber(c, "bob-frames", "动画帧数", float64(v.Frames), 2, 120, 2, disabled, func(x float64) {
			set(func(p *model3d.BobOptions) { p.Frames = int(x) })
		})
		aiParamNumber(c, "bob-fps", "动画帧率 FPS", float64(v.FPS), 1, 60, 1, disabled, func(x float64) {
			set(func(p *model3d.BobOptions) { p.FPS = int(x) })
		})
	}
}

func (b *Board) aiBobInline(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	v, err := n.Params.Bob.Values()
	if err != nil {
		v, _ = model3d.BobOptions{}.Values()
	}
	set := func(fn func(*model3d.BobOptions)) {
		b.updateAINode(o, id, func(node *whiteboard.AINode) { fn(&node.Params.Bob) })
	}
	if fmtChoice, ok := b.aiInlineSelect(c, o, "inline-bob-fmt-"+id, i18n.T("导出格式"), v.Format, []string{"glb", "stl", "obj"}, []string{"GLB", "STL", "OBJ"}, disabled); ok {
		set(func(p *model3d.BobOptions) { p.Format = fmtChoice })
	}
	if renderChoice, ok := b.aiInlineSelect(c, o, "inline-bob-render-"+id, i18n.T("渲染输出"), v.RenderMode, []string{"png", "gif", "none"}, translated("PNG 静态", "GIF 动画", "仅模型"), disabled); ok {
		set(func(p *model3d.BobOptions) { p.RenderMode = renderChoice })
	}
}
