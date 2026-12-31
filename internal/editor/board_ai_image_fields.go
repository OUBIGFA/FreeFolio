package editor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Do not carry rendering quality into thinking effort, even for a shared
// value such as "high". Compatible selections survive a model change.
func resetImageOptions(p *whiteboard.AIParams, previous, next BoardAIModel) {
	old, opts := previous.Image, next.Image
	if opts.NoSize || (len(old.Tiers) > 0) != (len(opts.Tiers) > 0) ||
		len(opts.Tiers) > 0 && !slices.Contains(opts.Tiers, p.Size) ||
		len(opts.Pixels) > 0 && !slices.Contains(opts.Pixels, p.Size) ||
		next.Connection == "comfyui-ming" && !slices.Contains(mingSizes, p.Size) {
		p.Size = ""
	}
	if len(opts.Pixels) > 0 || len(opts.Ratios) > 0 && !slices.Contains(opts.Ratios, p.AspectRatio) ||
		len(opts.Ratios) == 0 && len(old.Ratios) > 0 && !slices.Contains(commonRatios, p.AspectRatio) {
		p.AspectRatio = ""
	}
	if old.Thinking != opts.Thinking || !slices.Contains(opts.Quality, p.Quality) {
		p.Quality = ""
	}
	if !opts.Background {
		p.ImageBackground = ""
	}
	if !opts.Format {
		p.ImageFormat = ""
	}
	if !opts.Complexity {
		p.ImageComplexity = ""
	}
}

var (
	mingSizes    = []string{"1024x1024", "2048x2048", "2560x1440", "1440x2560"}
	commonRatios = []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}
)

type imageChoice struct {
	key, label, current string
	values, labels      []string
}

func (f *imageChoice) followInput(connected bool, fallback string) {
	if connected {
		f.values = append([]string{""}, f.values...)
		f.labels = append([]string{i18n.T("跟随输入图")}, f.labels...)
	} else if f.current == "" {
		f.current = fallback
	}
}

func imageQualityLabels(levels []string, inline bool) []string {
	labels := []string{i18n.T("服务默认")}
	if inline {
		labels[0] = i18n.T("质量")
	}
	for _, level := range levels {
		switch level {
		case "minimal":
			labels = append(labels, i18n.T("最低"))
		case "low":
			labels = append(labels, i18n.T("低"))
		case "medium":
			labels = append(labels, i18n.T("中"))
		case "high":
			labels = append(labels, i18n.T("高"))
		case "xhigh":
			labels = append(labels, i18n.T("超高"))
		case "max":
			labels = append(labels, i18n.T("最高"))
		case "standard":
			labels = append(labels, i18n.T("标准"))
		case "hd":
			labels = append(labels, i18n.T("高清"))
		default:
			labels = append(labels, level)
		}
	}
	return labels
}

// Build both surfaces from the same provider choices. Only the card uses
// compact labels and puts aspect before size.
func imageChoices(m BoardAIModel, n *whiteboard.AINode, inline, connected bool) []imageChoice {
	p, opts := n.Params, m.Image
	local := strings.HasPrefix(n.Connection, "comfyui")
	size := imageChoice{key: "size", label: "尺寸", current: p.Size}
	ratio := imageChoice{key: "ratio", label: "画幅比例", current: p.AspectRatio}
	switch {
	case opts.NoSize:
	case len(opts.Tiers) > 0:
		size.values = opts.Tiers
		m.DefaultSize = cmpOr(m.DefaultSize, opts.Tiers[0])
	case len(opts.Pixels) > 0:
		size.values = opts.Pixels
	case n.Connection == "comfyui-ming":
		size.values, m.DefaultSize = mingSizes, "2048x2048"
	default:
		size.values = []string{"1024x1024", "1536x1024", "1024x1536", "1792x1024", "1024x1792"}
		if !local || p.Size == "auto" {
			size.values = append([]string{"auto"}, size.values...)
		}
		if !local {
			opts.Quality = []string{"low", "medium", "high", "standard", "hd"}
		}
	}
	if !opts.NoSize {
		for _, v := range size.values {
			label := strings.ReplaceAll(v, "x", "×")
			switch v {
			case "auto":
				label = i18n.T("自动")
			case "512":
				label = "0.5K"
			}
			if !inline && n.Connection != "comfyui-ming" {
				switch v {
				case "1024x1024":
					label = i18n.T("1024×1024 方形")
				case "1536x1024":
					label = i18n.T("1536×1024 横向")
				case "1024x1536":
					label = i18n.T("1024×1536 纵向")
				case "1792x1024":
					label = i18n.T("1792×1024 宽屏")
				case "1024x1792":
					label = i18n.T("1024×1792 竖屏")
				}
			}
			size.labels = append(size.labels, label)
		}
		size.followInput(connected, cmpOr(m.DefaultSize, "1024x1024"))
	}
	if len(opts.Pixels) == 0 {
		ratio.values = opts.Ratios
		if len(ratio.values) == 0 {
			ratio.values = commonRatios
		}
		ratio.labels = slices.Clone(ratio.values)
		if ratio.values[0] == "auto" {
			ratio.labels[0] = i18n.T("自动")
		}
		ratio.followInput(connected, cmpOr(m.DefaultAspectRatio, "1:1"))
	}
	var fields []imageChoice
	if inline {
		size, ratio = ratio, size
	}
	for _, f := range []imageChoice{size, ratio} {
		if len(f.values) > 0 {
			fields = append(fields, f)
		}
	}
	count := imageChoice{"count", "数量", strconv.Itoa(max(1, p.Count)), []string{"1", "2", "3", "4"}, []string{"1", "2", "3", "4"}}
	if inline {
		count.labels = []string{"×1", "×2", "×3", "×4"}
	}
	fields = append(fields, count)
	if len(opts.Quality) > 0 {
		label := "质量"
		if opts.Thinking {
			label = "质量（推理强度）"
		}
		fields = append(fields, imageChoice{"quality", label, p.Quality, append([]string{""}, opts.Quality...), imageQualityLabels(opts.Quality, inline)})
	}
	if !inline && opts.Background {
		fields = append(fields, imageChoice{"background", "背景", p.ImageBackground, []string{"", "transparent", "opaque"}, translated("服务默认", "透明", "不透明")})
	}
	if !inline && opts.Format {
		fields = append(fields, imageChoice{"format", "输出格式", p.ImageFormat, []string{"", "png", "jpeg", "webp"}, []string{i18n.T("服务默认"), "PNG", "JPEG", "WebP"}})
	}
	if !inline && opts.Complexity {
		fields = append(fields, imageChoice{"complexity", "规划强度", p.ImageComplexity, []string{"", "low", "medium", "high"}, translated("服务默认", "低", "中", "高")})
	}
	return fields
}

func (f imageChoice) set(p *whiteboard.AIParams, v string) {
	switch f.key {
	case "size":
		p.Size = v
	case "ratio":
		p.AspectRatio = v
	case "count":
		p.Count, _ = strconv.Atoi(v)
	case "quality":
		p.Quality = v
	case "background":
		p.ImageBackground = v
		if v == "transparent" && p.ImageFormat == "jpeg" {
			p.ImageFormat = "png"
		}
	case "format":
		p.ImageFormat = v
		if v == "jpeg" && p.ImageBackground == "transparent" {
			p.ImageBackground = "opaque"
		}
	case "complexity":
		p.ImageComplexity = v
	}
}

func (b *Board) aiImageFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, fieldWidth float32, disabled bool) {
	inline := fieldWidth == 0
	m, _ := aiImageModelSpec(o, n)
	connected := b.Scene.AIHasImageInput(id)
	fields := imageChoices(m, n, inline, connected)
	apply := func(f imageChoice, v string) {
		b.updateAINode(o, id, func(node *whiteboard.AINode) { f.set(&node.Params, v) })
	}
	if inline {
		for _, f := range fields {
			key := "inline-" + f.key + "-" + id
			row := ui.Row(c.Key(key + "-control")).Grow(1).Basis(0).MinWidth(0)
			switch f.key {
			case "count":
				row.Grow(0).Basis(52)
			case "size":
				if len(m.Image.Tiers) == 0 {
					row.MinWidth(108)
				}
			case "ratio":
				if !connected {
					row.Grow(0.8)
				}
			}
			row.Children(func() {
				if v, ok := b.aiInlineSelect(c, o, key, i18n.T(f.label), f.current, f.values, f.labels, disabled || len(f.values) == 1); ok {
					apply(f, v)
				}
			})
		}
		return
	}
	_, height := c.Size()
	compact := height < 600 || fieldWidth >= 230 && fieldWidth < 332
	perRow := 2
	if height < 600 || fieldWidth < 332 {
		perRow = 1
	}
	const gap = 16
	for pair := range slices.Chunk(fields, perRow) {
		o.aiFieldWidth = (fieldWidth - gap*float32(len(pair)-1)) / float32(len(pair))
		ui.Row(c.Key("img-row-" + pair[0].key)).WidthPercent(100).Gap(gap).Children(func() {
			for _, f := range pair {
				ui.Column(c.Key(f.key)).Grow(1).Basis(0).MinWidth(0).Children(func() {
					if v := aiSelectField(c, o, f.key, f.label, f.current, f.values, f.labels, disabled || len(f.values) == 1, compact); v != f.current {
						apply(f, v)
					}
				})
			}
		})
	}
}
