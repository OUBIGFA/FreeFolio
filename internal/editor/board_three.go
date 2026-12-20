package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func (b *Board) aiScultaFields(c *ui.Context, o BoardOptions, id string, node *whiteboard.AINode, disabled, inline, details bool) {
	p := node.Params.Three
	v, err := (model3d.ScultaOptions{Format: p.Format, CAD: p.CAD, Drawing: p.Drawing, View: p.View, Size: p.Size, Unit: p.Unit, Dialect: p.Dialect, Profile: p.Profile, Pivot: p.Pivot, Smooth: p.Smooth, LastOnly: p.LastOnly, Relaxed: p.Relaxed, Disjoint: p.Disjoint, RawBox: p.RawBox, Tolerance: p.Tolerance, MaxSteps: p.MaxSteps, StartFresh: p.StartFresh, Critique: p.Critique}).Values()
	if err != nil {
		v, _ = (model3d.ScultaOptions{}).Values()
	}
	strict := p.Strict == nil || *p.Strict
	scene := p.Scene == nil || *p.Scene
	set := func(fn func(*model3d.ThreeOptions)) {
		if !disabled {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params.Three) })
		}
	}
	if inline {
		if format, ok := b.aiInlineSelect(c, o, "inline-sculta-format-"+id, i18n.T("网格格式"), v.Format, []string{"glb", "obj", "stl"}, []string{"GLB", "OBJ", "STL"}, disabled); ok {
			set(func(x *model3d.ThreeOptions) { x.Format = format })
		}
		return
	}
	if details {
		aiCardHeader(c, o.Theme, "几何与质量", nil)
		aiParamNumber(c, "sculta-smooth", "自动平滑角度（0 为平面）", float64(v.Smooth), 0, 180, 1, disabled, func(n float64) { set(func(x *model3d.ThreeOptions) { x.Smooth = int(n) }) })
		aiParamNumber(c, "sculta-tolerance", "接触检测容差", v.Tolerance, 0, 0.01, 0.00001, disabled, func(n float64) { set(func(x *model3d.ThreeOptions) { x.Tolerance = n }) })
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-strict", "严格水密检查", strict, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.Strict = &value })
		}
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-scene", "导出完整场景", scene, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.Scene = &value })
		}
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-disjoint", "报告分离零件", v.Disjoint, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.Disjoint = value })
		}
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-raw-box", "使用原始包围盒", v.RawBox, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.RawBox = value })
		}
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-critique", "检查装配接触与工艺", *v.Critique, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.Critique = &value })
		}
		aiParamNumber(c, "sculta-attempts", "最大修正轮数", float64(v.MaxSteps), 1, 12, 1, disabled, func(n float64) { set(func(x *model3d.ThreeOptions) { x.MaxSteps = int(n) }) })
		if value, changed := aiSwitchRow(c, o.Theme, "sculta-iterative", "基于已有模型增量修改", !v.StartFresh, disabled); changed {
			set(func(x *model3d.ThreeOptions) { x.StartFresh = !value })
		}
		return
	}
	aiCardHeader(c, o.Theme, "Sculta 建模参数", func() {
		if aiGhostAction(c, o.Theme, "sculta-defaults", "恢复默认参数", iconRefreshCW, disabled).Clicked() {
			set(func(x *model3d.ThreeOptions) {
				script := x.Script
				*x = model3d.ThreeOptions{Engine: "sculta", Script: script}
			})
		}
	})
	choice := func(key, label, current string, values, labels []string, save func(*model3d.ThreeOptions, string)) {
		next := aiSelectControl(c, o.Theme, key, label, current, values, labels, disabled)
		if next != current {
			set(func(x *model3d.ThreeOptions) { save(x, next) })
		}
	}
	choice("sculta-format", "网格格式", v.Format, model3d.ScultaFormats, []string{"GLB", "OBJ", "STL"}, func(x *model3d.ThreeOptions, s string) { x.Format = s })
	choice("sculta-cad", "CAD 输出", v.CAD, model3d.ScultaCAD, []string{i18n.T("关闭"), "STEP", "3MF", i18n.T("STEP 与 3MF")}, func(x *model3d.ThreeOptions, s string) { x.CAD = s })
	choice("sculta-drawing", "图纸输出", v.Drawing, model3d.ScultaDrawings, []string{i18n.T("关闭"), "PNG", "SVG", i18n.T("PNG 与 SVG")}, func(x *model3d.ThreeOptions, s string) { x.Drawing = s })
	choice("sculta-view", "预览角度", v.View, model3d.ScultaViews, []string{i18n.T("四视图"), i18n.T("前视"), i18n.T("后视"), i18n.T("右视"), i18n.T("左视"), i18n.T("顶视"), i18n.T("等轴测")}, func(x *model3d.ThreeOptions, s string) { x.View = s })
	choice("sculta-unit", "模型单位", v.Unit, model3d.ScultaUnits, []string{"m", "cm", "mm", "μm", "in", "ft"}, func(x *model3d.ThreeOptions, s string) { x.Unit = s })
	choice("sculta-dialect", "建模语言", v.Dialect, model3d.ScultaDialects, []string{"Sculta-Pipe", "Sculta-DSL"}, func(x *model3d.ThreeOptions, s string) { x.Dialect = s })
	choice("sculta-profile", "几何规范", v.Profile, model3d.ScultaProfiles, []string{i18n.T("通用"), i18n.T("机械"), i18n.T("打印")}, func(x *model3d.ThreeOptions, s string) { x.Profile = s })
	choice("sculta-pivot", "模型原点", v.Pivot, model3d.ScultaPivots, []string{i18n.T("原点"), i18n.T("中心"), i18n.T("底面")}, func(x *model3d.ThreeOptions, s string) { x.Pivot = s })
	aiParamNumber(c, "sculta-size", "预览尺寸", float64(v.Size), 64, 4096, 64, disabled, func(n float64) { set(func(x *model3d.ThreeOptions) { x.Size = int(n) }) })
}

func (b *Board) aiThreeFields(c *ui.Context, o BoardOptions, id string, node *whiteboard.AINode, disabled, inline bool) {
	engine := node.Params.Three.Engine
	if engine == "" {
		engine = "threejs"
	}
	selected := aiSelectControl(c, o.Theme, "three-engine", "建模引擎", engine, []string{"threejs", "sculta"}, []string{"Three.js", "Sculta"}, disabled)
	if selected != engine {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Three.Engine = selected })
		if selected == "sculta" && node.Connection == "local-threejs" && o.AI != nil && o.AI.Models != nil {
			for _, candidate := range o.AI.Models(whiteboard.AIThree3D) {
				if candidate.Connection != "local-threejs" && candidate.Connection != "local-sculta" && !candidate.NeedsDownload && candidate.Unavailable == "" {
					b.chooseAIModel(o, id, node, candidate)
					break
				}
			}
		}
		engine = selected
	}
	if engine == "sculta" {
		b.aiScultaFields(c, o, id, node, disabled, inline, false)
		return
	}
	values, err := node.Params.Three.Values()
	if err != nil {
		values, _ = model3d.ThreeOptions{}.Values()
	}
	set := func(change func(*model3d.ThreeOptions)) {
		if !disabled {
			b.updateAINode(o, id, func(current *whiteboard.AINode) { change(&current.Params.Three) })
		}
	}
	formats, labels := []string{"glb", "stl", "obj"}, []string{"GLB", "STL", "OBJ"}
	if inline {
		if format, ok := b.aiInlineSelect(c, o, "inline-three-format-"+id, i18n.T("导出格式"), values.Format, formats, labels, disabled); ok {
			set(func(options *model3d.ThreeOptions) { options.Format = format })
		}
		return
	}
	aiCardHeader(c, o.Theme, "生成参数", func() {
		if aiGhostAction(c, o.Theme, "three-defaults", "恢复默认参数", iconRefreshCW, disabled).Clicked() {
			set(func(options *model3d.ThreeOptions) { *options = model3d.ThreeOptions{Script: options.Script} })
		}
	})
	if format := aiSegmentedChoice(c, o.Theme, "three-format", "3D 格式", values.Format, formats, labels, disabled); format != values.Format {
		set(func(options *model3d.ThreeOptions) { options.Format = format })
	}
	aiParamNumber(c, "three-scale", "模型缩放", values.Scale, 0.01, 100, 0.01, disabled, func(value float64) {
		set(func(options *model3d.ThreeOptions) { options.Scale = value })
	})
	if node.Connection != "local-threejs" {
		aiParamNumber(c, "three-attempts", "最大迭代轮数", float64(values.MaxSteps), 1, 12, 1, disabled, func(value float64) {
			set(func(options *model3d.ThreeOptions) { options.MaxSteps = int(value) })
		})
		if enabled, changed := aiSwitchRow(c, o.Theme, "three-iterative", "基于已有脚本增量修改", !values.StartFresh, disabled); changed {
			set(func(options *model3d.ThreeOptions) { options.StartFresh = !enabled })
		}
	}
}
