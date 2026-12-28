package editor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func openClareControls(node *whiteboard.AINode) []localresource.NativeControl {
	options := node.Params.OpenClare
	settings := map[string]string{}
	for line := range strings.SplitSeq(options.Settings, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			settings[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	var fields []localresource.NativeControl
	number := func(key, label string, value, minimum, maximum, step float64) {
		if raw, exists := settings[key]; exists {
			if raw == "none" && key == "edge_angle" {
				value = 0
			} else if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= minimum && parsed <= maximum {
				value = parsed
			}
		}
		fields = append(fields, localresource.NativeControl{Key: key, Label: label, Kind: "FLOAT", Default: value, Min: minimum, Max: maximum, Step: step})
	}
	toggle := func(key, label string, value bool) {
		if raw, exists := settings[key]; exists {
			value = raw == "true"
		}
		fields = append(fields, localresource.NativeControl{Key: key, Label: label, Kind: "BOOLEAN", Default: value})
	}
	adaptivity, around, turn, alignment, reach := 0.5, 6., 12., 0.05, 2.
	switch options.Preset {
	case "hard-surface":
		adaptivity, around, turn, alignment = 0, 0, 0, 0.02
	case "animation":
		reach = 3
	}
	number("edge_angle", "硬边角度（0 关闭）", 30, 0, 179, 1)
	if options.SizeRange {
		number("quads_a_turn", "每圈面数", turn, 0, 128, 1)
		number("most_quads", "面数上限", 200000, 1, 1000000, 1000)
	} else {
		number("adaptivity", "曲率自适应密度", adaptivity, 0, 1, .05)
	}
	number("quads_around", "薄处环绕面数", around, 0, 128, 1)
	if options.Output != "triangles" {
		number("alignment", "曲率对齐", alignment, 0, 1, .01)
		number("singularity_reach", "奇点消除距离", reach, 0, 32, .5)
		number("singularity_tolerance", "奇点容差", 1, 0, 32, .1)
		number("volume_fit", "体积拟合", 1, 0, 1, .05)
		toggle("close_loops", "闭合边环", true)
		toggle("merge_singularities", "合并奇点", false)
		toggle("draft", "草稿网格", false)
	}
	if node.LinkAt("guides") != "" || options.Guides != "" {
		number("density_contrast", "密度对比度", 4, 1, 64, .1)
	}
	number("skip_pieces_under", "跳过小部件的阈值", 0, 0, 1000000, .01)
	number("seed", "随机种子", 1, 0, 2147483647, 1)
	return fields
}

func (b *Board) setOpenClareSetting(o BoardOptions, id, key string, value any) {
	b.updateAINode(o, id, func(node *whiteboard.AINode) {
		var settings []string
		if key != "" {
			for line := range strings.SplitSeq(node.Params.OpenClare.Settings, "\n") {
				name, _, _ := strings.Cut(line, "=")
				if strings.TrimSpace(name) != key && strings.TrimSpace(line) != "" {
					settings = append(settings, line)
				}
			}
			if key == "edge_angle" && value == float64(0) {
				value = "none"
			}
			text := fmt.Sprint(value)
			if number, ok := value.(float64); ok {
				text = strconv.FormatFloat(number, 'f', -1, 64)
			}
			settings = append(settings, key+" = "+text)
		}
		node.Params.OpenClare.Settings = strings.Join(settings, "\n")
		b.ai.buf.openClareSettings = node.Params.OpenClare.Settings
	})
}

func (b *Board) aiOpenClareFields(c *ui.Context, o BoardOptions, id string, node *whiteboard.AINode, disabled, details bool) {
	values, _ := node.Params.OpenClare.Values()
	set := func(change func(*model3d.OpenClareOptions)) {
		if !disabled {
			b.updateAINode(o, id, func(current *whiteboard.AINode) { change(&current.Params.OpenClare) })
		}
	}
	choice := func(key, label, current string, items, labels []string, apply func(*model3d.OpenClareOptions, string)) {
		if updated := aiSelectControl(c, o.Theme, "openclare-"+key, label, current, items, labels, disabled); updated != current {
			set(func(options *model3d.OpenClareOptions) { apply(options, updated) })
		}
	}
	if details {
		aiCardHeader(c, o.Theme, "表面细节", func() {
			if aiGhostAction(c, o.Theme, "openclare-reset", "恢复默认参数", iconRefreshCW, disabled).Clicked() {
				b.ai.buf.openClareSettings = ""
				set(func(options *model3d.OpenClareOptions) { *options = model3d.OpenClareOptions{} })
			}
		})
		choice("axis", "对称轴", values.Symmetry, []string{"", "x", "y", "z"}, []string{i18n.T("无"), "X", "Y", "Z"}, func(options *model3d.OpenClareOptions, value string) { options.Symmetry = value })
		choice("uv", "UV 展开", values.UV, []string{"", "atlas", "grid"}, []string{i18n.T("无"), "Atlas", "Grid"}, func(options *model3d.OpenClareOptions, value string) { options.UV = value })
		ui.Text(c, i18n.T("拓扑高级参数")).FontSize(12).TextColor(o.Theme.TextMuted)
		area := b.aiPanelTextArea(c, "openclare-settings", &b.ai.buf.openClareSettings, aiSettingsTextHeight(c, 100), o.Theme).Radius(8).FontSize(12).Disabled(disabled).Label(i18n.T("拓扑高级参数")).Placeholder(i18n.T("每行一个参数，如 adaptivity = 0.5"))
		if area.Changed() {
			b.editAINode(o, id, func(current *whiteboard.AINode) { current.Params.OpenClare.Settings = b.ai.buf.openClareSettings })
		}
		return
	}
	aiCardHeader(c, o.Theme, "重拓扑参数", nil)
	choice("preset", "拓扑预设", values.Preset, []string{"organic", "animation", "hard-surface"}, translated("有机曲面", "动画", "硬表面"), func(options *model3d.OpenClareOptions, value string) { options.Preset = value })
	choice("output", "输出面型", values.Output, []string{"quads", "triangles", "ngons"}, translated("四边面", "三角面", "多边形"), func(options *model3d.OpenClareOptions, value string) { options.Output = value })
	if enabled, changed := aiSwitchRow(c, o.Theme, "openclare-range", "边长范围", values.SizeRange, disabled); changed {
		set(func(options *model3d.OpenClareOptions) {
			options.SizeRange = enabled
			if enabled && options.Largest == 0 {
				options.Largest, options.Smallest = 0.25, 0.05
			}
		})
	}
	if values.SizeRange {
		aiParamNumber(c, "openclare-min", "最小边长", values.Smallest, 0.000001, 1000000, 0.01, disabled, func(value float64) { set(func(options *model3d.OpenClareOptions) { options.Smallest = value }) })
		aiParamNumber(c, "openclare-max", "最大边长", values.Largest, 0.000001, 1000000, 0.01, disabled, func(value float64) { set(func(options *model3d.OpenClareOptions) { options.Largest = value }) })
	} else {
		aiParamNumber(c, "openclare-count", "目标面数", float64(values.Target), 1, 1000000, 100, disabled, func(value float64) { set(func(options *model3d.OpenClareOptions) { options.Target = int(value) }) })
	}
}
