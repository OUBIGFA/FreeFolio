package editor

import (
	"strconv"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func layerCount(p whiteboard.AIParams) int {
	if p.Layers == 0 {
		return 3
	}
	return p.Layers
}

func layerChoices() []string {
	values := make([]string, 16)
	for i := range values {
		values[i] = strconv.Itoa(i + 1)
	}
	return values
}

func (b *Board) aiLayerInline(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	values := layerChoices()
	if v, ok := b.aiInlineSelect(c, o, "inline-layers-"+id, i18n.T("图层数量"), strconv.Itoa(layerCount(n.Params)), values, values, disabled); ok {
		count, _ := strconv.Atoi(v)
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Layers = count })
	}
}

func (b *Board) aiLayerFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	aiPropSection(c, o, "拆分设置")
	values := layerChoices()
	current := strconv.Itoa(layerCount(n.Params))
	if v := aiChoiceControl(c, o, "layers", "图层数量", current, values, values, disabled); v != current {
		count, _ := strconv.Atoi(v)
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Layers = count })
	}
	resolution := n.Params.LayerResolution
	if resolution == 0 {
		resolution = 1024
		if n.Model == "qwen-image-layered-fp8" {
			resolution = 640
		}
	}
	current = strconv.Itoa(resolution)
	resolutions, labels := []string{"512", "1024"}, []string{"512 px", "1024 px"}
	if n.Model == "qwen-image-layered-fp8" {
		resolutions, labels = []string{"512", "640", "1024"}, []string{"512 px", "640 px", "1024 px"}
	}
	if v := aiChoiceControl(c, o, "layer-resolution", "处理长边", current, resolutions, labels, disabled); v != current {
		size, _ := strconv.Atoi(v)
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.LayerResolution = size })
	}
	ui.Text(c, i18n.T("保留输入比例，每层保存为透明 PNG")).FontSize(12).TextColor(o.Theme.TextMuted)
}
