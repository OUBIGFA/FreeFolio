package editor

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func threeDChoice(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) string {
	return aiSelectControl(c, o.Theme, key, label, current, values, labels, disabled)
}

// trellis3D reports the local models built on the TRELLIS.2 pipeline.
func trellis3D(model string) bool { return model == "trellis2" || model == "pixal3d" }

func (b *Board) ai3DContent(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	_, height := c.Size()
	short := height < 600
	if n.Connection == "comfyui-3d" {
		return
	}
	ins := aiInspectorColors(o.Theme)
	st := ins.chrome
	aiCardHeader(c, o.Theme, "内容输入", nil)
	mode := cmpOr(n.Params.Geometry.Input, "text")
	if v := aiSegmentedChoice(c, o.Theme, "3d-input", "输入方式", mode, []string{"text", "image", "multi"}, translated("文字", "单张图片", "多视图"), disabled); v != mode {
		b.updateAINode(o, id, func(n *whiteboard.AINode) {
			n.Params.Geometry.Input = v
			if v != "text" {
				n.Params.Geometry.Style = ""
			}
			if v != "multi" {
				n.Params.Geometry.AO = 0
			}
		})
	}
	if mode == "text" {
		if b.aiPanelTextArea(c, "3d-prompt", &b.ai.buf.instruction, 112, o.Theme).Radius(8).FontSize(13).Placeholder(i18n.T("输入指令或提示词")).Label(i18n.T("提示词")).Disabled(disabled || n.LinkAt("prompt") != "").Changed() {
			b.setAINodeText(o, id, b.ai.buf.instruction)
		}
	} else {
		labels := []string{"正视图网址", "后视图网址", "左视图网址", "右视图网址", "顶视图网址", "底视图网址", "左前视图网址", "右前视图网址"}
		count := 1
		cols := 1
		if mode == "multi" {
			count = 8
			cols = 2
			if !short {
				aiHintStrip(c, o.Theme, i18n.T("可直接连接正、左、后、右视图图片，或填写 HTTPS 图片网址"))
			}
		} else {
			aiHintStrip(c, o.Theme, i18n.T("连接图片或填写网址，二选一"))
		}
		urlH := float32(32)
		urlGap := float32(8)
		if short {
			urlH, urlGap = 24, 4
		}
		ui.Grid(c.Key("3d-view-urls")).Columns(cols).WidthPercent(100).Gap(urlGap).Children(func() {
			for i := 0; i < count; i++ {
				i := i
				key := fmt.Sprintf("3d-view-%d", i)
				if b.ai.nativeText == nil {
					b.ai.nativeText = map[string]*string{}
				}
				value := b.ai.nativeText[key]
				if value == nil {
					x := n.Params.Geometry.Views[i]
					value = &x
					b.ai.nativeText[key] = value
				}
				wrap := ui.Row(c.Key("wrap-"+key)).WidthPercent(100).Height(urlH).Padding(0, 8).Radius(8).Background(ins.fieldBg).AlignItems(ui.Center)
				foc := ui.Local(wrap, "focused", func() bool { return false })
				bcol := ins.fieldBorder
				if !disabled && wrap.Hovered() {
					bcol = st.border
				}
				if *foc {
					bcol = st.activeInk
				}
				wrap.Border(1, bcol).Children(func() {
					in := ui.TextInputBase(c.Key(key), value).WidthPercent(100).Height(urlH - 2).FontSize(12).TextColor(st.text).Label(i18n.T(labels[i])).Placeholder(i18n.T(labels[i])).Tooltip(i18n.T("可直接连接正、左、后、右视图图片，或填写 HTTPS 图片网址")).Disabled(disabled)
					*foc = in.Focused()
					if in.Changed() {
						b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Geometry.Views[i] = strings.TrimSpace(*value) })
					}
				})
			}
		})
	}
	if n.Task3D != nil && !short {
		aiPropDivider(c, o)
		ui.Column(c.Key("3d-task-box")).WidthPercent(100).Gap(6).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.T("已保存任务：%s，运行将继续查询"), n.Task3D.ID)).FontSize(12).TextColor(st.muted)
			if chrome.Button(c.Key("3d-clear-task"), i18n.T("清除任务并允许重新生成")).AlignSelf(ui.Start).Disabled(disabled || b.AIRunning()).Tooltip(i18n.T("再次生成可能重新计费")).Clicked() {
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Task3D = nil })
			}
		})
	}
}

func (b *Board) ai3DFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled, details bool) {
	p := n.Params.Geometry
	set := func(fn func(*model3d.Options)) {
		if !disabled {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params.Geometry) })
		}
	}
	choice := func(key, label, current string, values, labels []string, fn func(string)) {
		v := threeDChoice(c, o, "3d-"+key, label, current, values, labels, disabled)
		if v != current {
			fn(v)
		}
	}
	seg := func(key, label, current string, values, labels []string, fn func(string)) {
		v := aiSegmentedChoice(c, o.Theme, "3d-"+key, label, current, values, labels, disabled)
		if v != current {
			fn(v)
		}
	}
	number := func(key, label string, value, lo, hi, step float64, fn func(float64)) {
		aiParamNumber(c, "3d-"+key, label, value, lo, hi, step, disabled, fn)
	}
	toggle := func(key, label string, value bool, fn func(bool)) {
		if v, changed := aiSwitchRow(c, o.Theme, "3d-"+key, label, value, disabled); changed {
			fn(v)
		}
	}
	seedField := func() {
		seed := -1.
		if n.Params.Seed != nil {
			seed = float64(*n.Params.Seed)
		}
		number("seed", "种子（-1 为默认）", seed, -1, 9007199254740991, 1, func(v float64) {
			b.updateAINode(o, id, func(n *whiteboard.AINode) {
				if v < 0 {
					n.Params.Seed = nil
				} else {
					value := int64(v)
					n.Params.Seed = &value
				}
			})
		})
	}
	if n.Connection == "comfyui-3d" && trellis3D(n.Model) {
		// Only the controls the TRELLIS.2/Pixal3D template reads; stage steps
		// and CFG schedules stay at the official values.
		if details {
			aiCardHeader(c, o.Theme, "采样设置", nil)
			seedField()
			return
		}
		aiCardHeader(c, o.Theme, "模型输出", nil)
		kind := "Normal"
		if p.ShapeOnly {
			kind = "Geometry"
		}
		seg("kind", "生成内容", kind, []string{"Normal", "Geometry"}, translated("几何与纹理", "仅几何"), func(v string) { set(func(p *model3d.Options) { p.ShapeOnly = v == "Geometry" }) })
		voxels := strconv.Itoa(cmp.Or(p.VoxelResolution, model3d.DefaultVoxelResolution))
		seg("voxels", "体素分辨率", voxels, []string{"1024", "1536", "2048"}, []string{"1024", "1536", "2048"}, func(v string) {
			set(func(p *model3d.Options) { p.VoxelResolution, _ = strconv.Atoi(v) })
		})
		number("faces", "目标面数", float64(cmp.Or(p.TargetFaces, model3d.DefaultTargetFaces)), 10000, 2000000, 10000, func(v float64) { set(func(p *model3d.Options) { p.TargetFaces = int(v) }) })
		if !p.ShapeOnly {
			bake := strconv.Itoa(cmp.Or(p.BakeSize, model3d.DefaultBakeSize))
			seg("bake", "纹理分辨率", bake, []string{"1024", "2048", "4096"}, []string{"1K", "2K", "4K"}, func(v string) {
				set(func(p *model3d.Options) { p.BakeSize, _ = strconv.Atoi(v) })
			})
		}
		_, winH := c.Size()
		if winH >= 600 {
			aiHintStrip(c, o.Theme, i18n.T("提高体素分辨率会增加显存与运行时间，结果保存为 GLB"))
		}
		return
	}
	if n.Connection == "comfyui-3d" {
		if details {
			aiCardHeader(c, o.Theme, "采样与网格", nil)
			seedField()
			steps := n.Params.Steps
			if steps == 0 {
				steps = 30
			}
			number("steps", "采样步数", float64(steps), 1, 150, 1, func(v float64) { b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Steps = int(v) }) })
			cfg := 5.
			if n.Params.Guidance != nil {
				cfg = *n.Params.Guidance
			}
			number("guidance", "引导强度", cfg, 0, 30, .1, func(v float64) { b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Guidance = &v }) })
			threshold := .6
			if p.Threshold != nil {
				threshold = *p.Threshold
			}
			number("threshold", "表面阈值", threshold, -1, 1, .01, func(v float64) { set(func(p *model3d.Options) { p.Threshold = &v }) })
			seg("algorithm", "网格算法", cmpOr(p.Algorithm, "surface net"), []string{"surface net", "basic"}, []string{"Surface Net", "Basic"}, func(v string) { set(func(p *model3d.Options) { p.Algorithm = v }) })
		} else {
			aiCardHeader(c, o.Theme, "几何生成", nil)
			resolution := p.Resolution
			if resolution == 0 {
				resolution = 4096
			}
			number("resolution", "几何采样分辨率", float64(resolution), 1, 8192, 1, func(v float64) { set(func(p *model3d.Options) { p.Resolution = int(v) }) })
			octree := p.Octree
			if octree == 0 {
				octree = 256
			}
			number("octree", "网格解码分辨率", float64(octree), 16, 512, 16, func(v float64) { set(func(p *model3d.Options) { p.Octree = int(v) }) })
			chunks := p.Chunks
			if chunks == 0 {
				chunks = 8000
			}
			number("chunks", "解码分块", float64(chunks), 1000, 500000, 1000, func(v float64) { set(func(p *model3d.Options) { p.Chunks = int(v) }) })
			_, winH := c.Size()
			if winH >= 600 {
				aiHintStrip(c, o.Theme, i18n.T("提高分辨率会增加显存与运行时间，结果保存为 GLB"))
			}
		}
		return
	}
	kind := cmpOr(p.GenerateType, "Normal")
	if !details {
		aiCardHeader(c, o.Theme, "模型与格式", nil)
		seg("kind", "生成内容", kind, []string{"Normal", "Geometry"}, translated("几何与纹理", "仅几何"), func(v string) { set(func(p *model3d.Options) { p.GenerateType = v }) })
		faces := p.FaceCount
		if faces == 0 {
			faces = 2000000
		}
		number("faces", "目标面数", float64(faces), 1000, 2000000, 1000, func(v float64) { set(func(p *model3d.Options) { p.FaceCount = int(v) }) })
		toggle("strict", "严格目标面数", p.StrictFaces, func(v bool) { set(func(p *model3d.Options) { p.StrictFaces = v }) })
		choice("format", "结果格式", p.ResultFormat, []string{"", "stl", "usdz", "fbx"}, translated("默认 GLB / OBJ", "STL", "USDZ", "FBX"), func(v string) { set(func(p *model3d.Options) { p.ResultFormat = v }) })
		if p.Input == "" || p.Input == "text" {
			choice("style", "模型风格", p.Style, []string{"", "qinghuaci", "china_style", "sculpture", "cartoon", "cyberpunk"}, translated("默认", "青花瓷", "中国风", "雕塑", "卡通", "赛博朋克"), func(v string) { set(func(p *model3d.Options) { p.Style = v }) })
		}
		if p.ResultFormat != "" {
			aiHintStrip(c, o.Theme, i18n.T("此格式保留原文件，原生预览仅支持 GLB"))
		}
		return
	}
	aiCardHeader(c, o.Theme, "纹理与材质", nil)
	if kind == "Geometry" {
		aiHintStrip(c, o.Theme, i18n.T("仅几何不使用纹理参数"))
		return
	}
	toggle("pbr", "PBR 材质", p.PBR, func(v bool) { set(func(p *model3d.Options) { p.PBR = v }) })
	seg("tex-size", "纹理分辨率", cmpOr(p.TextureSize, "4k"), []string{"2k", "4k", "8k"}, []string{"2K", "4K", "8K"}, func(v string) { set(func(p *model3d.Options) { p.TextureSize = v }) })
	seg("tex-format", "纹理格式", cmpOr(p.TextureFormat, "jpeg"), []string{"jpeg", "png", "webp"}, []string{"JPEG", "PNG", "WebP"}, func(v string) { set(func(p *model3d.Options) { p.TextureFormat = v }) })
	toggle("seamless", "优先减少接缝", p.Seamless, func(v bool) { set(func(p *model3d.Options) { p.Seamless = v }) })
	toggle("lighting", "保留输入光照", p.BakeLighting, func(v bool) { set(func(p *model3d.Options) { p.BakeLighting = v }) })
	if p.Input == "multi" {
		number("ao", "环境遮蔽强度", p.AO, 0, 1, .05, func(v float64) { set(func(p *model3d.Options) { p.AO = v }) })
	}
}
