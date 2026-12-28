package editor

import (
	"errors"
	"fmt"
	"path"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// aiModel3DInput reads the model an upstream node supplies: this run's
// result when the node ran, else its current output file, so a cached 3D
// node does not reread a large model unless a remesher needs it.
func aiModel3DInput(snap *whiteboard.Scene, from string, upstream func(string) *boardAIResult, o BoardOptions) (*BoardAIModel3D, error) {
	if r := upstream(from); r != nil {
		for _, m := range r.media {
			if m.Output.Kind == "3d" {
				return &BoardAIModel3D{Name: path.Base(m.Output.Path), Data: m.Data}, nil
			}
		}
	}
	out := whiteboard.AINodeOf(snap.ElementByID(from)).Output()
	if up := whiteboard.AINodeOf(snap.ElementByID(from)); up != nil && (out == nil || out.Kind != "3d") {
		// Nodes such as Bob 3D store both a 3D model and path-traced renders in
		// one run. Resolve the 3D asset even while the user views a render.
		run := 0
		if out != nil {
			run = out.Run
		}
		out = nil
		for idx := range up.Outputs {
			if up.Outputs[idx].Kind == "3d" && up.Outputs[idx].Path != "" && (run == 0 || up.Outputs[idx].Run == run) {
				out = &up.Outputs[idx]
				break
			}
		}
		if out == nil {
			for idx := len(up.Outputs) - 1; idx >= 0; idx-- {
				if up.Outputs[idx].Kind == "3d" && up.Outputs[idx].Path != "" {
					out = &up.Outputs[idx]
					break
				}
			}
		}
	}
	if out == nil || out.Kind != "3d" {
		return nil, errors.New(i18n.T("上游节点还没有 3D 结果"))
	}
	if o.AI == nil || o.AI.ReadFile == nil {
		return nil, errors.New(i18n.T("无法读取上游 3D 模型"))
	}
	data, err := o.AI.ReadFile(out.Path)
	if err != nil {
		return nil, err
	}
	return &BoardAIModel3D{Name: path.Base(out.Path), Data: data}, nil
}

// aiRemeshFields shows every AutoRemesher control with its program range:
// face budget and features in the parameters column, surface shaping in the
// details column. Stored zero values keep following the program's defaults.
func (b *Board) aiRemeshFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled, details bool) {
	if n.Model == "openclare" {
		b.aiOpenClareFields(c, o, id, n, disabled, details)
		return
	}
	p := n.Params.Remesh
	v, err := p.Values()
	if err != nil {
		// A hand-edited board can hold values outside the ranges; show the
		// defaults' controls and the reason, which running also reports.
		v, _ = model3d.RemeshOptions{}.Values()
		ui.Text(c, err.Error()).FontSize(12).TextColor(o.Theme.Danger)
	}
	set := func(fn func(*model3d.RemeshOptions)) {
		if !disabled {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params.Remesh) })
		}
	}
	muted := boardChromeFor(o.Theme).muted
	// A short window has no room for the hints; the popover does not scroll,
	// so every control stays visible instead. Labels go above the controls,
	// as in the 3D settings, so narrow columns keep the whole number shown.
	_, height := c.Size()
	field := func(key, label, hint string, value float64, r model3d.RemeshRange, step float64, fn func(float64)) {
		if height >= 600 {
			ui.Column(c.Key("remesh-grp-" + key)).WidthPercent(100).Shrink(0).Gap(4).Children(func() {
				aiParamNumber(c, "remesh-"+key, label, value, r.Min, r.Max, step, disabled, fn)
				if height >= 760 {
					ui.Text(c, i18n.T(hint)).FontSize(11.5).TextColor(muted)
				}
			})
			return
		}
		aiParamNumber(c, "remesh-"+key, label, value, r.Min, r.Max, step, disabled, fn)
	}
	if details {
		aiCardHeader(c, o.Theme, "表面细节", func() {
			if aiGhostAction(c, o.Theme, "remesh-defaults", "恢复默认参数", iconRefreshCW, disabled || p == (model3d.RemeshOptions{})).Clicked() {
				set(func(p *model3d.RemeshOptions) { *p = model3d.RemeshOptions{} })
			}
		})
		field("smooth", "平滑法线角度", "0 按面片计算，数值越大表面越平滑", v.SmoothNormal, model3d.RemeshSmoothNormal, 1, func(x float64) {
			set(func(p *model3d.RemeshOptions) { p.SmoothNormal = x })
		})
		field("adaptivity", "曲率自适应密度", "0 为均匀分布，1 时高曲率处更密", v.Adaptivity, model3d.RemeshAdaptivity, .05, func(x float64) {
			set(func(p *model3d.RemeshOptions) { p.Adaptivity = &x })
		})
		field("anisotropy", "各向异性", "0 为方形，1 时沿平坦方向拉长", v.Anisotropy, model3d.RemeshAnisotropy, .05, func(x float64) {
			set(func(p *model3d.RemeshOptions) { p.Anisotropy = &x })
		})
		return
	}
	aiCardHeader(c, o.Theme, "重拓扑参数", nil)
	field("quads", "目标四边面数", "结果面数接近此值", float64(v.TargetQuads), model3d.RemeshTargetQuads, 1000, func(x float64) {
		set(func(p *model3d.RemeshOptions) { p.TargetQuads = int(x) })
	})
	field("scaling", "边长缩放", "数值越大面越少，用于生成低模", v.EdgeScaling, model3d.RemeshEdgeScaling, .1, func(x float64) {
		set(func(p *model3d.RemeshOptions) { p.EdgeScaling = x })
	})
	field("sharp", "锐边角度", "比此角度更尖锐的边保留为特征边", v.SharpEdge, model3d.RemeshSharpEdge, 1, func(x float64) {
		set(func(p *model3d.RemeshOptions) { p.SharpEdge = x })
	})
}

// aiRemeshInline keeps the face budget, the control changed most often, on
// the card; the rest are in the node's full settings.
func (b *Board) aiRemeshInline(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	if n.Model == "openclare" {
		values, _ := n.Params.OpenClare.Values()
		if values.SizeRange {
			ui.Text(c, i18n.T("边长范围")).FontSize(11.5).TextColor(boardChromeFor(o.Theme).muted)
			ui.Text(c, fmt.Sprintf("%g – %g", values.Smallest, values.Largest)).FontSize(12).SingleLine()
			return
		}
		count := float64(values.Target)
		ui.Text(c, i18n.T("目标面数")).FontSize(11.5).TextColor(boardChromeFor(o.Theme).muted).Shrink(0)
		ui.NumberInput(c.Key("inline-openclare-"+id), &count, 1, 1000000, 100).Grow(1).MinWidth(0).Height(26).Disabled(disabled).Label(i18n.T("目标面数"))
		if count != float64(values.Target) && !disabled {
			b.updateAINode(o, id, func(node *whiteboard.AINode) { node.Params.OpenClare.Target = int(count) })
		}
		return
	}
	v, err := n.Params.Remesh.Values()
	if err != nil {
		v, _ = model3d.RemeshOptions{}.Values()
	}
	quads := float64(v.TargetQuads)
	ui.Text(c, i18n.T("目标四边面数")).FontSize(11.5).TextColor(boardChromeFor(o.Theme).muted).Shrink(0)
	r := model3d.RemeshTargetQuads
	ui.NumberInput(c.Key("inline-remesh-quads-"+id), &quads, r.Min, r.Max, 1000).Grow(1).MinWidth(0).Height(26).Disabled(disabled).Label(i18n.T("目标四边面数"))
	if quads != float64(v.TargetQuads) && !disabled {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Remesh.TargetQuads = int(quads) })
	}
}
