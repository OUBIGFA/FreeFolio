package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func (b *Board) aiThreeFields(c *ui.Context, o BoardOptions, id string, node *whiteboard.AINode, disabled, inline bool) {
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
