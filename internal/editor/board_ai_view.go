package editor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

var (
	aiStatusNames = map[string]string{"queued": "排队中", "running": "生成中", "done": "已完成", "cached": "输入未变化，沿用上次结果", "blocked": "上游节点失败，未运行", "stopped": "已停止"}
	aiRoleIcons   = map[whiteboard.AIRole]string{
		whiteboard.AI3D:           "rectangle",
		whiteboard.AIBob3D:        "diamond",
		whiteboard.AIThree3D:      "diamond",
		whiteboard.AISculta3D:     "diamond",
		whiteboard.AI3DInput:      "rectangle",
		whiteboard.AISVG:          "sloppiness-artist",
		whiteboard.AIPrompt:       "text",
		whiteboard.AIImageInput:   "image",
		whiteboard.AIText:         "text",
		whiteboard.AIPromptRefine: "sparkles",
		whiteboard.AIImage:        "image",
		whiteboard.AIOutpaint:     "frame",
		whiteboard.AIReframe:      "crop",
		whiteboard.AICrop:         "crop",
		whiteboard.AIResize:       "zoom-in",
		whiteboard.AIAdjust:       "sloppiness-artist",
		whiteboard.AIComposite:    "distribute-horizontally",
		whiteboard.AIEnhance:      "sparkles",
		whiteboard.AILayers:       "duplicate",
		whiteboard.AIModel:        "rectangle",
		whiteboard.AILoRA:         "sparkles",
		whiteboard.AIVideo:        "player-play",
		whiteboard.AIAudio:        "player-play",
		whiteboard.AIConcat:       "group",
		whiteboard.AINote:         "sticky-note",
		whiteboard.AICutout:       "eraser",
		whiteboard.AIUpscale:      "zoom-in",
		whiteboard.AICompare:      "distribute-horizontally",
		whiteboard.AIRetopo:       "fill-cross-hatch",
	}
)

func aiRoleTone(role whiteboard.AIRole) string {
	switch role {
	case whiteboard.AIPrompt, whiteboard.AIImageInput, whiteboard.AINote:
		return "input"
	case whiteboard.AIText, whiteboard.AIPromptRefine, whiteboard.AIConcat:
		return "text"
	case whiteboard.AIImage:
		return "image"
	case whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIComposite:
		return "compose"
	case whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AISVG, whiteboard.AIAdjust, whiteboard.AICompare:
		return "process"
	case whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AI3DInput, whiteboard.AIRetopo, whiteboard.AIModel, whiteboard.AILoRA:
		return "model"
	case whiteboard.AIVideo:
		return "video"
	case whiteboard.AIAudio:
		return "audio"
	}
	return "template"
}

// aiStatus is the card's status line and whether it reports a failure.
func (b *Board) aiStatus(e *whiteboard.Element, n *whiteboard.AINode) (string, bool) {
	if n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA {
		if _, err := b.Scene.AIModelFlow(e.ID); err != nil {
			return i18n.T(err.Error()), true
		}
		return i18n.T("随下游节点运行"), false
	}
	if n.Role == whiteboard.AICompare {
		if b.aiCompareInputAt(n, "a").ok && b.aiCompareInputAt(n, "b").ok {
			return i18n.T("对比中"), false
		}
		return i18n.T("待连接图片"), false
	}
	if n.Role == whiteboard.AIImageInput && n.Error == "" {
		if b.imageErrors[e.FileID] != nil {
			return i18n.T("图片无法读取"), true
		}
		if b.images[e.FileID] == nil {
			return i18n.T("正在加载图片"), false
		}
		return i18n.T("可作为参考图"), false
	}
	if n.Role == whiteboard.AI3DInput && n.Error == "" {
		if out := n.Output(); out != nil && out.Kind == "3d" {
			if b.aiState().mediaErr[out.Path] != nil {
				return i18n.T("3D 模型无法预览"), false
			}
			return i18n.T("可连接到 3D 节点"), false
		}
		return i18n.T("未选择 3D 文件"), false
	}
	r := b.aiState().runs[e.ID]
	if r != nil {
		switch r.status {
		case "error":
			return i18n.T("失败：") + r.err.Error(), true
		case "running":
			if r.progress != "" {
				return i18n.T("生成中") + " " + r.progress, false
			}
			return i18n.T("生成中"), false
		case "queued", "blocked", "stopped":
			if name := aiStatusNames[r.status]; name != "" {
				return i18n.T(name), false
			}
		case "done", "cached":
			if n.Stale && len(n.Outputs) > 0 {
				return i18n.T("输入已更新，建议重新生成"), false
			}
			if name := aiStatusNames[r.status]; name != "" {
				return i18n.T(name), false
			}
		}
	}
	if n.Error != "" {
		return i18n.T("失败：") + n.Error, true
	}
	if n.Stale && len(n.Outputs) > 0 {
		return i18n.T("输入已更新，建议重新生成"), false
	}
	if len(n.Outputs) > 0 {
		return i18n.T("已生成"), false
	}
	return i18n.T("未运行"), false
}

func (b *Board) aiCardTextFont(id, text string, width float32, font ui.Font) *ui.TextLayout {
	s := b.aiState()
	if font.Family == "" {
		font.Family = b.options.InterfaceFont
	}
	if len(text) > 6000 {
		text = text[:6000] + "…"
	}
	if c, ok := s.texts[id]; ok && c.text == text && c.width == width && c.font == font {
		return c.layout
	}
	if len(s.texts) > 512 {
		clear(s.texts)
	}
	layout := ui.ShapeText(text, font, width)
	s.texts[id] = boardAICardText{text: text, width: width, font: font, layout: layout}
	return layout
}

func (b *Board) aiCardTextScaled(id, text string, width float32, font ui.Font, scale float32) (*ui.TextLayout, float32, float32) {
	if scale <= 0 {
		scale = 1
	}
	if scale != 1 {
		font.Size *= scale
		width *= scale
	}
	layout := b.aiCardTextFont(id, text, width, font)
	w, h := layout.Size()
	return layout, w / scale, h / scale
}

// aiPrepareMedia loads the pictures the cards show, off the main thread.
func (b *Board) aiPrepareMedia(o BoardOptions) {
	if o.AI == nil || o.AI.ReadFile == nil {
		return
	}
	s := b.aiState()
	if s.mediaWanted == nil {
		s.mediaWanted = map[string]int{}
	}
	needed := s.mediaWanted
	clear(needed)
	// A result shown by its node and by a comparison serves the larger.
	for _, e := range b.Scene.Elements {
		if e == nil || e.IsDeleted || len(e.CustomData) == 0 || !b.mediaVisible(e) {
			continue
		}
		if n := b.aiNode(e); n != nil {
			for _, rel := range b.aiPreviewPaths(e, n) {
				side := b.imageSide(e.W, e.H)
				if old, ok := needed[rel]; ok {
					side = widerSide(old, side)
				}
				needed[rel] = side
			}
		}
	}
	for rel, side := range needed {
		if s.mediaErr[rel] != nil || s.mediaPending[rel] {
			continue
		}
		// A result of the wrong size stays shown until its redecode lands.
		if bm := s.media[rel]; bm != nil && bm.fits(side) {
			continue
		}
		if o.Dispatch != nil && b.imageLoads >= boardImageLoadLimit {
			continue
		}
		s.mediaPending[rel] = true
		read := o.AI.ReadFile
		load := func() (*boardBitmap, error) {
			data, err := read(rel)
			if err != nil {
				return nil, err
			}
			return decodeBoardBitmap(data, side)
		}
		apply := func(bm *boardBitmap, err error) {
			if b.ai.mediaPending == nil {
				return
			}
			delete(s.mediaPending, rel)
			if _, ok := s.mediaWanted[rel]; !ok {
				return
			}
			if err != nil {
				delete(s.media, rel)
				s.mediaErr[rel] = err
			} else {
				s.media[rel] = bm
				b.imageGen++
			}
		}
		if !b.loadBitmap(o, load, apply) {
			delete(s.mediaPending, rel)
		}
	}
	// History stores lightweight references. Retain decoded images only
	// while a node displays them, so browsing does not retain every bitmap.
	for rel := range s.media {
		if _, ok := needed[rel]; !ok {
			delete(s.media, rel)
		}
	}
	for rel := range s.mediaErr {
		if _, ok := needed[rel]; !ok {
			delete(s.mediaErr, rel)
		}
	}
	b.pruneAI3DViews()
	b.prepareSavedAI3DViews(o)
	for _, entry := range s.compareDiffs {
		entry.wanted = false
	}
	for _, e := range b.Scene.Elements {
		if e == nil || e.IsDeleted || len(e.CustomData) == 0 || !b.mediaVisible(e) {
			continue
		}
		if n := b.aiNode(e); n != nil && n.Role == whiteboard.AICompare {
			b.prepareCompareMedia(o, e, n, needed)
		}
	}
	for key, entry := range s.compareDiffs {
		if !entry.wanted && !entry.pending {
			delete(s.compareDiffs, key)
		}
	}
}

// screenRect is a scene box in the canvas's own coordinates.
func (b *Board) canvasRect(x, y, w, h float64) (float32, float32, float32, float32) {
	return float32(x*b.Zoom + b.PanX), float32(y*b.Zoom + b.PanY), float32(w * b.Zoom), float32(h * b.Zoom)
}

func (b *Board) selectedAllAINodes() bool {
	ids := b.SelectedIDs()
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if b.aiNode(b.Scene.ElementByID(id)) == nil {
			return false
		}
	}
	return true
}

func (b *Board) selectedAINode() (*whiteboard.Element, *whiteboard.AINode) {
	ids := b.SelectedIDs()
	if len(ids) != 1 {
		return nil, nil
	}
	e := b.Scene.ElementByID(ids[0])
	if n := b.aiNode(e); n != nil {
		return e, n
	}
	return nil, nil
}

// aiToolbar adds the AI node bar toggle and the whole-board run controls.
func (b *Board) aiToolbar(c *ui.Context, o BoardOptions) {
	if o.AI == nil {
		return
	}
	st := boardChromeFor(o.Theme)
	boardToolbarDivider(c, "board-ai-sep", st)
	aiBtn := ui.ButtonBase(c.Key("board-ai")).Height(boardToolSize).PaddingX(8).Gap(4).Center().Radius(6).Focusable().Label(i18n.T("AI 节点")).Tooltip(i18n.T("AI 节点"))
	aiInk := st.text
	if b.ai.bar {
		aiBtn.Background(st.activeBg)
		aiInk = st.activeInk
	} else if aiBtn.Hovered() {
		aiBtn.Background(st.hover)
	}
	aiBtn.Children(func() {
		ui.Icon(c, iconWorkflow).FontSize(14).TextColor(aiInk)
		ui.Text(c, "AI").FontSize(12.5).FontWeight(600).TextColor(aiInk).NoWrap()
	})
	if aiBtn.Clicked() {
		b.ai.bar = !b.ai.bar
		b.ai.barFocus = b.ai.bar
	}
	if b.AIRunning() {
		stop := ui.ButtonBase(c.Key("board-ai-stop")).Size(boardToolSize, boardToolSize).Center().Radius(6).Background(st.dangerSoft).Focusable().Label(i18n.T("停止全部运行")).Tooltip(i18n.T("停止全部运行"))
		stop.Children(func() {
			if icon := boardIcon("player-stop"); icon != nil {
				ui.Icon(c, icon).FontSize(16).TextColor(st.danger)
			}
		})
		if stop.Clicked() {
			b.StopAI()
		}
	} else {
		has := false
		for _, e := range b.Scene.Elements {
			if b.aiNode(e) != nil {
				has = true
				break
			}
		}
		if has && boardIconButton(c, "board-ai-run-all", "player-play", i18n.T("全部运行"), false).Clicked() {
			b.RunAI(nil, false, false, o)
		}
		if stale := b.Scene.AIStaleNodeIDs(); len(stale) > 0 {
			label := fmt.Sprintf(i18n.T("更新过期 (%d)"), len(stale))
			btn := boardFlatButton(c, "board-ai-run-stale", label, false, st).Height(28).PaddingX(8).
				Tooltip(i18n.T("重新运行上游已变更的过期节点"))
			if btn.Clicked() {
				b.RunAIStale(o)
			}
		}
	}
	if b.hasAIRunTraces() && boardFlatButton(c, "board-ai-run-log", i18n.T("运行记录"), b.ai.runDrawerOpen, st).Height(28).PaddingX(8).Clicked() {
		b.ai.runDrawerOpen = !b.ai.runDrawerOpen
	}
}

type aiBarItem struct {
	key, label, group, icon, kind string
	run                           func()
}

func aiItemBadge(c *ui.Context, icon, kind string, dark bool) {
	color := aiCategoryColor(kind, dark)
	ui.Box(c).Size(24, 24).Radius(6).Background(color.Alpha(0.16)).Center().Shrink(0).Children(func() {
		if svg := boardIcon(icon); svg != nil {
			ui.Icon(c, svg).FontSize(boardCompactIconSize).TextColor(color)
		}
	})
}

// aiBarCatalog builds the grouped node catalog shared by the AI node sidebar
// and the board's right-click context menu.
func (b *Board) aiBarCatalog(o BoardOptions) ([]aiBarItem, map[string]string, map[string]string) {
	return b.aiCatalogAt(o, b.viewCenter())
}

func (b *Board) aiCatalogAt(o BoardOptions, at whiteboard.Point) ([]aiBarItem, map[string]string, map[string]string) {
	add := func(role whiteboard.AIRole, title string) func() {
		return func() {
			id := b.AddAINode(role, at, o)
			if title != "" && id != "" {
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Title = i18n.T(title) })
			}
			b.RequestFocus = true
		}
	}
	unavailable := map[string]string{}
	descriptions := map[string]string{}
	items := []aiBarItem{
		{"ai-prompt", "文字节点", "输入", "text", "input", add(whiteboard.AIPrompt, "")},
		{"note", "便签文字", "输入", "sticky-note", "input", func() {
			b.edit(o, func() {
				e := b.newElement(whiteboard.KindNote, whiteboard.Point{at[0] - 110, at[1] - 80}, 220, 160)
				b.Scene.Elements = append(b.Scene.Elements, e)
				b.selectIDs([]string{e.ID})
			})
			if ids := b.SelectedIDs(); len(ids) == 1 {
				b.startText(b.Scene.ElementByID(ids[0]), at, o)
			}
		}},
		{"picture", "插入图片", "输入", "image", "input", func() {
			if o.PickImage != nil {
				o.PickImage(at)
			}
		}},
		{"frame", "标注画框", "输入", "frame", "input", func() {
			b.edit(o, func() {
				f := whiteboard.NewElement(whiteboard.KindFrame, at[0]-170, at[1]-160, 340, 320)
				f.Name = i18n.T("标注区：放入底图并圈画")
				b.Scene.Elements = append([]*whiteboard.Element{f}, b.Scene.Elements...)
				b.selectIDs([]string{f.ID})
			})
		}},
		{"ai-note", "笔记引用", "输入", "sticky-note", "input", add(whiteboard.AINote, "")},
		{"ai-text", "文本生成", "文本", "text", "text", add(whiteboard.AIText, "")},
		{"ai-prompt-refine", "提示词优化", "文本", "freedraw", "text", add(whiteboard.AIPromptRefine, "")},
		{"ai-concat", "提示词拼接", "文本", "group", "text", add(whiteboard.AIConcat, "")},
		{"ai-base", "加载底模", "ComfyUI 模型", "rectangle", "model", add(whiteboard.AIModel, "")},
		{"ai-lora", "加载 LoRA", "ComfyUI 模型", "duplicate", "model", add(whiteboard.AILoRA, "")},
		{"ai-image", "生成图像", "图像", "image", "image", add(whiteboard.AIImage, "")},
		{"ai-edit", "编辑图像", "图像", "sloppiness-artist", "image", add(whiteboard.AIImage, "编辑图像")},
		{"ai-outpaint", "图片扩图", "构图与尺寸", "frame", "compose", add(whiteboard.AIOutpaint, "")},
		{"ai-reframe", "修改比例", "构图与尺寸", "crop", "compose", add(whiteboard.AIReframe, "")},
		{"ai-crop", "图片裁剪", "构图与尺寸", "crop", "compose", add(whiteboard.AICrop, "")},
		{"ai-resize", "调整尺寸", "构图与尺寸", "zoom-in", "compose", add(whiteboard.AIResize, "")},
		{"ai-composite", "拼图合成", "构图与尺寸", "distribute-horizontally", "compose", add(whiteboard.AIComposite, "")},
		{"ai-cutout", "本地抠图", "图片处理", "eraser", "process", add(whiteboard.AICutout, "")},
		{"ai-upscale", "图片放大", "图片处理", "zoom-in", "process", add(whiteboard.AIUpscale, "")},
		{"ai-enhance", "图片增强", "图片处理", "sloppiness-architect", "process", add(whiteboard.AIEnhance, "")},
		{"ai-adjust", "调色滤镜", "图片处理", "sloppiness-artist", "process", add(whiteboard.AIAdjust, "")},
		{"ai-layers", "图层拆分", "图片处理", "duplicate", "process", add(whiteboard.AILayers, "")},
		{"ai-3d-import", "导入 3D 模型", "3D", "rectangle", "model", func() {
			if o.AI != nil && o.AI.Import3D != nil {
				o.AI.Import3D(at)
				return
			}
			add(whiteboard.AI3DInput, "")()
		}},
		{"ai-3d", "3D 生成", "3D", "rectangle", "model", add(whiteboard.AI3D, "")},
		{"ai-bob3d", "Bob 3D 建模", "3D", "diamond", "model", add(whiteboard.AIBob3D, "")},
		{"ai-threejs", "Three.js 建模", "3D", "diamond", "model", add(whiteboard.AIThree3D, "")},
		{"ai-sculta", "Sculta 参数化建模", "3D", "diamond", "model", add(whiteboard.AISculta3D, "")},
		{"ai-3d-multiview", "多视图 3D", "3D", "rectangle", "model", func() {
			id := b.AddAINode(whiteboard.AI3D, at, o)
			if id == "" {
				return
			}
			b.updateAINode(o, id, func(n *whiteboard.AINode) {
				n.Title = i18n.T("多视图 3D")
				n.Params.Geometry.Input = "multi"
				// Prefer a model that supports multi-view directly: local Pixal3D if ready, else cloud Hy3D 3.6 in multi-view mode.
				picked := false
				if o.AI != nil && o.AI.Models != nil {
					models := o.AI.Models(whiteboard.AI3D)
					for _, m := range models {
						if m.Connection == "comfyui-3d" && m.Model == "pixal3d" && !m.NeedsDownload && m.Unavailable == "" {
							n.Connection, n.Model = m.Connection, m.Model
							picked = true
							break
						}
					}
					if !picked {
						for _, m := range models {
							if m.Connection != "comfyui-3d" && !m.NeedsDownload && m.Unavailable == "" {
								n.Connection, n.Model = m.Connection, m.Model
								n.Params.Geometry.Input = "multi"
								picked = true
								break
							}
						}
					}
				}
				if !picked {
					if n.Connection == "comfyui-3d" {
						n.Model = "pixal3d"
					} else {
						n.Params.Geometry.Input = "multi"
					}
				}
				if e := b.Scene.ElementByID(id); e != nil {
					e.H = max(e.H, aiMinHeight(n))
					e.Y = at[1] - e.H/2
				}
			})
			b.RequestFocus = true
		}},
		{"ai-retopo", "四边面重拓扑", "3D", "fill-cross-hatch", "model", add(whiteboard.AIRetopo, "")},
		{"ai-svg", "图片转 SVG", "图片处理", "sloppiness-artist", "process", add(whiteboard.AISVG, "")},
		{"ai-compare", "图片对比", "图片处理", "distribute-horizontally", "process", add(whiteboard.AICompare, "")},
		{"ai-video", "文生视频", "视频", "player-play", "video", add(whiteboard.AIVideo, "")},
		{"ai-i2v", "图生视频", "视频", "player-play", "video", add(whiteboard.AIVideo, "图生视频")},
	}
	if o.AI.Unavailable != nil {
		for key, role := range map[string]whiteboard.AIRole{"ai-3d": whiteboard.AI3D, "ai-bob3d": whiteboard.AIBob3D, "ai-threejs": whiteboard.AIThree3D, "ai-sculta": whiteboard.AISculta3D, "ai-3d-multiview": whiteboard.AI3D, "ai-svg": whiteboard.AISVG, "ai-text": whiteboard.AIText, "ai-prompt-refine": whiteboard.AIPromptRefine, "ai-image": whiteboard.AIImage, "ai-edit": whiteboard.AIImage, "ai-outpaint": whiteboard.AIOutpaint, "ai-base": whiteboard.AIModel, "ai-lora": whiteboard.AILoRA, "ai-cutout": whiteboard.AICutout, "ai-upscale": whiteboard.AIUpscale, "ai-enhance": whiteboard.AIEnhance, "ai-layers": whiteboard.AILayers, "ai-video": whiteboard.AIVideo, "ai-i2v": whiteboard.AIVideo, "ai-retopo": whiteboard.AIRetopo} {
			unavailable[key] = o.AI.Unavailable(role)
		}
		for _, template := range aiTemplates {
			for _, step := range template.steps {
				if reason := o.AI.Unavailable(step.role); reason != "" {
					unavailable["tpl-"+template.key] = reason
					break
				}
			}
		}
	}
	if o.AI.Presets != nil {
		for _, isLoRA := range []bool{true, false} {
			for _, preset := range o.AI.Presets() {
				if (preset.Model.BaseModel != "") != isLoRA {
					continue
				}
				m := preset.Model
				label := m.Name
				if m.Category != "" {
					label = i18n.T(m.Category) + " · " + label
				}
				group := "图片处理"
				tone := "process"
				icon := "sparkles"
				if preset.Role == whiteboard.AIAudio {
					group = "音频"
					tone = "audio"
					icon = "player-play"
				}
				if preset.Role == whiteboard.AIVideo {
					group = "视频"
					tone = "video"
					icon = "player-play"
				}
				if m.BaseModel != "" {
					group = "LoRA 流程（自动连线）"
					tone = "model"
					icon = "sparkles"
				}
				unavailable["model-"+m.Model] = m.Unavailable
				if m.NeedsDownload {
					unavailable["model-"+m.Model] = i18n.T("请先下载模型及依赖")
				}
				descriptions["model-"+m.Model] = m.Description
				items = append(items, aiBarItem{"model-" + m.Model, label, group, icon, tone, func() { b.insertAIModelPreset(preset, label, at, o) }})
			}
		}

	}
	for _, t := range aiTemplates {
		items = append(items, aiBarItem{"tpl-" + t.key, t.label, "模板", "sparkles", "template", func() { b.insertAITemplate(t.key, at, o) }})
	}
	if o.AI.ImportCanvas != nil {
		items = append(items, aiBarItem{"canvas-import", "导入 JSON Canvas", "交换", "duplicate", "template", func() {
			o.AI.ImportCanvas(func(data []byte, err error) {
				if err == nil {
					err = b.ImportCanvas(data, o)
				}
				b.err = err
			})
		}})
	}
	if o.Export != nil {
		items = append(items, aiBarItem{"canvas-export", "导出 JSON Canvas", "交换", "duplicate", "template", func() { o.Export("canvas") }})
	}
	groupOrder := map[string]int{}
	for _, item := range items {
		if _, ok := groupOrder[item.group]; !ok {
			groupOrder[item.group] = len(groupOrder)
		}
	}
	slices.SortStableFunc(items, func(a, b aiBarItem) int { return groupOrder[a.group] - groupOrder[b.group] })
	return items, unavailable, descriptions
}

// aiBar is the node bar, combining the add-node catalog with an active canvas
// node list tab (adapted from OpenTV's NodeListDrawer, Apache-2.0).
func (b *Board) aiBar(c *ui.Context, o BoardOptions) {
	if !b.ai.bar || o.AI == nil || b.ReadOnly {
		b.ai.barPopup.reset()
		return
	}
	items, unavailable, descriptions := b.aiBarCatalog(o)
	st := boardChromeFor(o.Theme)
	var liveNodes []*whiteboard.Element
	for _, e := range b.Scene.Elements {
		if e != nil && !e.IsDeleted && b.aiNode(e) != nil {
			liveNodes = append(liveNodes, e)
		}
	}
	panel := boardSurface(ui.Scroll(c.Key("board-ai-bar")).Absolute().Top(56).Left(12).Width(min(360, max(1, b.lastRect.W-24))).MaxHeight(max(120, b.lastRect.H-112)).Padding(12).Gap(4).AlignItems(ui.Stretch), st).Role(ui.RoleGroup).Label(i18n.T("AI 节点"))
	floatingBoardPanel(c, panel, b.lastRect, &b.ai.barPopup, func(drag func(string, func()), togglePin func()) {
		boardPanelHeader(c, st, i18n.T("AI 节点"), "", "", o.Theme.Dark, drag, b.ai.barPopup.pinned, togglePin, func() { b.ai.bar = false })
		ui.Row(c.Key("board-ai-bar-tabs")).WidthPercent(100).Padding(4, 0, 4, 0).Children(func() {
			listLabel := i18n.T("画布节点")
			if len(liveNodes) > 0 {
				listLabel = fmt.Sprintf(i18n.T("画布节点 (%d)"), len(liveNodes))
			}
			boardSegmented(c, "board-ai-bar-seg", &b.ai.barTab, []string{i18n.T("添加节点"), listLabel}, st)
		})
		ui.Box(c).Height(1).Margin(4, 0, 8, 0).Background(st.divider)
		if b.ai.barTab == 1 {
			b.aiCanvasNodeList(c, o, liveNodes, st)
			return
		}
		ui.Row(c).WidthPercent(100).Gap(12).Padding(0, 4, 4, 4).Justify(ui.Start).Children(func() {
			for _, source := range []struct{ label, connection string }{{"本地", "local"}, {"ComfyUI", "comfyui"}, {"供应商", "cloud"}} {
				ui.Row(c.Key(source.connection)).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(999).Background((BoardAIModel{Connection: source.connection}).sourceColor())
					ui.Text(c, i18n.T(source.label)).FontSize(11.5).TextColor(st.muted)
				})
			}
		})
		search := chrome.TextInput(c.Key("board-ai-search"), &b.ai.query).Placeholder(i18n.T("搜索节点")).Label(i18n.T("搜索节点")).WidthPercent(100)
		if b.ai.barFocus {
			search.Focus()
			b.ai.barFocus = false
		}
		query := strings.ToLower(strings.TrimSpace(b.ai.query))
		group := ""
		for _, it := range items {
			label := i18n.T(it.label)
			if query != "" && !strings.Contains(strings.ToLower(label+" "+i18n.T(it.group)+" "+descriptions[it.key]), query) {
				continue
			}
			if it.group != group {
				group = it.group
				ui.Row(c.Key("g-"+group)).WidthPercent(100).Justify(ui.Start).Padding(12, 8, 4, 8).Children(func() {
					ui.Text(c, i18n.T(group)).FontSize(11.5).FontWeight(600).TextColor(st.muted)
				})
			}
			row := ui.ButtonBase(c.Key("board-ai-item-"+it.key)).WidthPercent(100).Padding(4, 8).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Radius(6).Focusable().Label(label).Disabled(unavailable[it.key] != "").Description(unavailable[it.key])
			if row.Hovered() {
				row.Background(st.hover)
			}
			row.Children(func() {
				aiItemBadge(c, it.icon, it.kind, o.Theme.Dark)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, label).FontSize(13).TextColor(st.text).WidthPercent(100).TextAlign(ui.Start).SingleLine()
					if desc := descriptions[it.key]; desc != "" {
						ui.Text(c, desc).FontSize(11.5).TextColor(st.muted).WidthPercent(100).TextAlign(ui.Start)
					}
					if reason := unavailable[it.key]; reason != "" {
						ui.Text(c, reason).FontSize(11.5).TextColor(st.muted).WidthPercent(100).TextAlign(ui.Start)
					}
				})
			})
			if row.Clicked() && unavailable[it.key] == "" {
				it.run()
			}
		}
	})
}

// aiCanvasNodeList lists active AI nodes on the current whiteboard with search,
// status dots, focus-to-node, quick run, branch compare, and delete actions.
func (b *Board) aiCanvasNodeList(c *ui.Context, o BoardOptions, nodes []*whiteboard.Element, st boardChrome) {
	search := chrome.TextInput(c.Key("board-ai-list-search"), &b.ai.listQuery).Placeholder(i18n.T("搜索画布节点")).Label(i18n.T("搜索画布节点")).WidthPercent(100)
	if b.ai.barFocus {
		search.Focus()
		b.ai.barFocus = false
	}
	if len(nodes) == 0 {
		ui.Text(c, i18n.T("当前白板还没有 AI 节点")).FontSize(12.5).TextColor(st.muted).Padding(16, 8)
		return
	}
	q := strings.ToLower(strings.TrimSpace(b.ai.listQuery))
	shown := 0
	for _, e := range nodes {
		n := b.aiNode(e)
		if n == nil {
			continue
		}
		title := cmpOr(n.Title, i18n.T(aiNodeRoleName(n)))
		roleName := i18n.T(aiNodeRoleName(n))
		if q != "" && !strings.Contains(strings.ToLower(title+" "+roleName+" "+n.Model+" "+n.Instruction), q) {
			continue
		}
		shown++
		pal := aiNodePalette(n.Kind(), o.Theme.Dark)
		status, failed := b.aiStatus(e, n)
		running := b.AINodeRunning(e.ID)
		stale := !running && !failed && n.Stale && len(n.Outputs) > 0
		dotCol := pal.muted.Alpha(0.45)
		switch {
		case failed:
			dotCol = pal.danger
		case running:
			dotCol = pal.accent
		case stale:
			dotCol = pal.warning
		case n.Output() != nil:
			dotCol = pal.success
		}
		selected := b.Selected[e.ID]
		row := ui.Row(c.Key("board-ai-live-"+e.ID)).WidthPercent(100).Padding(6, 8).Gap(8).Radius(6).AlignItems(ui.Center)
		if selected {
			row.Background(st.activeBg)
		} else if row.Hovered() {
			row.Background(st.hover)
		}
		row.Children(func() {
			focusBtn := ui.ButtonBase(c.Key("focus-" + e.ID)).Grow(1).MinWidth(0).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Focusable().Label(title)
			focusBtn.Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
				aiItemBadge(c, aiRoleIcons[n.Role], aiRoleTone(n.Role), o.Theme.Dark)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(st.text).SingleLine().MinWidth(0)
					sub := status
					if n.Model != "" {
						sub = n.Model + " · " + status
					}
					ui.Text(c, sub).FontSize(11).TextColor(st.muted).SingleLine().MinWidth(0)
				})
			})
			if focusBtn.Clicked() {
				b.RevealElement(e.ID)
			}
			if aiRunnableRole(n.Role) && !e.Locked {
				if running {
					if boardFlatIconButton(c, "list-stop-"+e.ID, boardIcon("player-stop"), 13, i18n.T("停止运行"), false, false, st, 0).Clicked() {
						b.StopAINode(e.ID)
					}
				} else if boardFlatIconButton(c, "list-run-"+e.ID, boardIcon("player-play"), 13, i18n.T("运行此节点"), false, false, st, 0).Clicked() {
					b.RunAI([]string{e.ID}, false, false, o)
				}
			}
			if !e.Locked && boardFlatIconButton(c, "list-del-"+e.ID, boardIcon("trash"), 13, i18n.T("删除节点"), false, false, st, 0).Clicked() {
				b.edit(o, func() { b.Scene.Delete([]string{e.ID}) })
			}
		})
	}
	if shown == 0 {
		ui.Text(c, i18n.T("没有匹配的画布节点")).FontSize(12.5).TextColor(st.muted).Padding(16, 8)
	}
}

// aiChoice is a labeled select over values; it returns the chosen value.
func aiChoice(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string) string {
	return aiChoiceControl(c, o, key, label, current, values, labels, false)
}

func aiChoiceControl(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) string {
	return aiSelectControl(c, o.Theme, key, label, current, values, labels, disabled)
}

func translated(values ...string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = i18n.T(v)
	}
	return out
}

// aiEditBuffers are the panel's text fields, kept while a node is edited so
// typing and IME composition survive frames.
type aiEditBuffers struct {
	title, instruction, note, template, extra, lyrics, voiceStyle, negative, modelScript, openClareSettings string
}

// The settings panel's form (docs/ui-design.md, "AI node settings"): each
// field is its label over its control, 8 apart, controls aiFieldHeight tall;
// fields stand 16 apart in a section, sections 24 apart in a column, and
// no rule divides them.
const aiFieldHeight = 28

// aiField lays out one field: the label over the control, or, in a window
// too short for that, the label beside it (compact).
func aiField(c *ui.Context, key, label string, control func(compact bool)) {
	t := c.Theme()
	_, height := c.Size()
	if height < 600 {
		ui.Row(c.Key(key)).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T(label)).FontSize(13).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			control(true)
		})
		return
	}
	ui.Column(c.Key(key)).WidthPercent(100).Gap(8).Children(func() {
		ui.Text(c, i18n.T(label)).FontSize(13).TextColor(t.TextMuted)
		control(false)
	})
}

// aiPropDivider once drew a rule between sections; whitespace parts them now.
func aiPropDivider(c *ui.Context, o BoardOptions) {
	ui.Box(c).Height(8).Shrink(0)
}

// aiPropSection is a section's title in the settings panel.
func aiPropSection(c *ui.Context, o BoardOptions, title string) {
	aiCardHeader(c, o.Theme, title, nil)
}

// aiProperties is the selected node's panel, as Vibe-Workflow's Properties:
// header, run controls, basic config, instruction/inputs, params, and output actions.
func (b *Board) aiProperties(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	e, n := b.selectedAINode()
	if (e == nil || n == nil) && s.panel && s.settingsPopup.pinned && s.edit != "" {
		if pinnedEl := b.Scene.ElementByID(s.edit); pinnedEl != nil && !pinnedEl.IsDeleted {
			if pinnedNode := b.aiNode(pinnedEl); pinnedNode != nil {
				e, n = pinnedEl, pinnedNode
			}
		}
	}
	if e == nil || o.AI == nil {
		if s.edit != "" {
			b.flushAIEdit()
			s.edit = ""
		}
		s.panel = false
		s.settingsPopup.reset()
		return
	}
	if (b.panel != "" && !s.settingsPopup.pinned) || !s.panel {
		if !s.panel {
			s.settingsPopup.reset()
		}
		return
	}
	if s.edit != e.ID {
		b.flushAIEdit()
		s.edit = e.ID
		s.parameterView = false
		s.nativeText = nil
		extra := ""
		if len(n.Params.Extra) > 0 {
			raw, _ := json.Marshal(n.Params.Extra)
			extra = string(raw)
		}
		b.ai.buf = aiEditBuffers{n.Title, n.Instruction, n.Note, n.Params.Template, extra, n.Params.Lyrics, n.Params.VoiceStyle, defaultNegativePrompt(n), n.ModelScript(), n.Params.OpenClare.Settings}
		s.extraErr = ""
	}
	b.aiSettingsPopup(c, o, e, n)
}

func (b *Board) aiSettingsContent(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode) {
	id := e.ID
	s := b.aiState()
	edit := func(fn func(*whiteboard.AINode)) { b.editAINode(o, id, fn) }
	switch n.Role {
	case whiteboard.AI3D:
		b.ai3DContent(c, o, id, n, b.ReadOnly || e.Locked)
	case whiteboard.AIBob3D, whiteboard.AIThree3D:
		b.aiModelScriptContent(c, o, id, n, b.ReadOnly || e.Locked)
	case whiteboard.AISculta3D:
		b.aiScultaContent(c, o, id, n, b.ReadOnly || e.Locked)
	case whiteboard.AI3DInput:
		ui.Text(c, i18n.T("导入外部 GLB、OBJ 或 STL 模型，可预览并连接到四边面重拓扑节点")).FontSize(12).TextColor(o.Theme.TextMuted)
		if !b.ReadOnly && !e.Locked && o.AI != nil && o.AI.Replace3D != nil {
			label := i18n.T("更换 3D 模型")
			if n.Output() == nil {
				label = i18n.T("选择 3D 模型")
			}
			if chrome.Button(c.Key("replace-3d"), label).Disabled(b.AIRunning()).Clicked() {
				o.AI.Replace3D(id)
			}
		}
	case whiteboard.AISVG:
		ui.Text(c, i18n.T("连接一张图片，生成完整 SVG 附件")).FontSize(12).TextColor(o.Theme.TextMuted)
	case whiteboard.AIRetopo:
		ui.Text(c, i18n.T("连接 3D 节点的结果，在本机用 CPU 转换为四边面 OBJ")).FontSize(12).TextColor(o.Theme.TextMuted)
		ui.Text(c, i18n.T("支持 GLB、OBJ 和 STL；结果不含 UV 与贴图")).FontSize(12).TextColor(o.Theme.TextMuted)
	case whiteboard.AIPrompt:
		aiPropSection(c, o, "文字内容")
		area := b.aiPanelTextArea(c, "board-ai-instruction", &b.ai.buf.instruction, 140, o.Theme).Placeholder(i18n.T("输入提示词或文本")).Label(i18n.T("文字内容"))
		if s.focusInstruction {
			area.Focus()
			s.focusInstruction = false
		}
		if area.Changed() {
			b.setAINodeText(o, id, b.ai.buf.instruction)
		}
	case whiteboard.AINote:
		aiPropSection(c, o, "引用笔记")
		if chrome.TextInput(c.Key("board-ai-note"), &b.ai.buf.note).Placeholder(i18n.T("文档名称")).WidthPercent(100).Changed() {
			edit(func(n *whiteboard.AINode) { n.Note = strings.Trim(strings.TrimSpace(b.ai.buf.note), "[]") })
		}
		if o.WikiSuggest != nil && strings.TrimSpace(b.ai.buf.note) != "" {
			for i, name := range o.WikiSuggest(strings.Trim(b.ai.buf.note, "[]")) {
				if i >= 5 {
					break
				}
				if chrome.Button(c.Key("sug-"+name), name).Clicked() {
					b.ai.buf.note = name
					edit(func(n *whiteboard.AINode) { n.Note = name })
				}
			}
		}
		if n.Note != "" && o.OpenWiki != nil && chrome.Button(c.Key("open-note"), i18n.T("打开笔记")).Clicked() {
			o.OpenWiki(n.Note, false)
		}
	case whiteboard.AIConcat:
		aiPropSection(c, o, "拼接模板")
		ui.Text(c, i18n.T("{1}、{2} 为输入，{all} 为全部")).FontSize(12).TextColor(o.Theme.TextMuted)
		if b.aiPanelTextArea(c, "board-ai-template", &b.ai.buf.template, 88, o.Theme).Changed() {
			edit(func(n *whiteboard.AINode) { n.Params.Template = b.ai.buf.template })
		}
	}
	if n.Role == whiteboard.AIText || n.Role == whiteboard.AIImage || n.Role == whiteboard.AIEnhance || n.Role == whiteboard.AILayers || n.Role == whiteboard.AIVideo || n.Role == whiteboard.AIAudio || n.Role == whiteboard.AICutout {
		aiPropSection(c, o, "指令")
		value, placeholder := &b.ai.buf.instruction, i18n.T("输入指令或提示词")
		if n.Role == whiteboard.AICutout {
			placeholder = i18n.T("可选：指定对象或材质，如「左边的人」或「透明玻璃」")
		}
		linked := b.aiPromptSource(n)
		unsupported := !n.AcceptsPrompt()
		if unsupported {
			value, placeholder = new(string), i18n.T("此模型不支持提示词")
		} else if linked != "" {
			// The linked slot feeds the instruction, so the field is
			// disabled and shows the source, as ComfyUI's widget inputs.
			value, placeholder = new(string), fmt.Sprintf(i18n.T("已连接：%s"), linked)
		}
		area := b.aiPanelTextArea(c, "board-ai-instruction", value, 104, o.Theme).Placeholder(placeholder).Disabled(unsupported || linked != "" || b.ReadOnly || e.Locked).Label(i18n.T("指令")).Description(placeholder)
		if s.focusInstruction && !unsupported && linked == "" && !b.ReadOnly && !e.Locked {
			area.Focus()
			s.focusInstruction = false
		}
		if area.Changed() {
			b.setAINodeText(o, id, b.ai.buf.instruction)
		}
	}
}

func (b *Board) aiModelField(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	aiField(c, "model-field", aiSourceLabel(n.Role), func(compact bool) {
		height, width := float32(aiFieldHeight), float32(100)
		if compact {
			height, width = 28, 70
		}
		ui.Row(c).WidthPercent(width).Children(func() {
			b.aiModelSelect(c, o, id, n, "board-ai-model", b.ReadOnly || b.Scene.ElementByID(id).Locked, height)
		})
	})
}

// aiImageModelSpec finds the BoardAIModel metadata matching n's connection and model.
func aiImageModelSpec(o BoardOptions, n *whiteboard.AINode) (BoardAIModel, bool) {
	if o.AI == nil || o.AI.Models == nil || n == nil {
		return BoardAIModel{}, false
	}
	for _, m := range o.AI.Models(whiteboard.AIImage) {
		if m.Connection == n.Connection && m.Model == n.Model {
			return m, true
		}
	}
	return BoardAIModel{}, false
}

// aiImageDefaults resolves the text-to-image default size and aspect ratio for
// n's provider/model, falling back to universal defaults (ImageSizes[0] or
// 1024x1024, and 1:1) when the provider does not declare specific values.
func aiImageDefaults(o BoardOptions, n *whiteboard.AINode) (defaultSize, defaultAspect string, nativeSize bool) {
	if n != nil && n.Connection == "comfyui-ming" {
		return "2048x2048", "1:1", false
	}
	m, ok := aiImageModelSpec(o, n)
	defaultAspect = cmpOr(m.DefaultAspectRatio, "1:1")
	if ok && len(m.ImageSizes) > 0 {
		return cmpOr(m.DefaultSize, m.ImageSizes[0]), defaultAspect, true
	}
	return cmpOr(m.DefaultSize, "1024x1024"), defaultAspect, false
}

// aiImageSizeChoices shares provider-specific resolutions between the card
// and its settings panel; stored values remain the provider's API values.
// "Follow input image" is offered and defaulted only when an image input is
// connected; text-to-image uses the provider/model default or universal default.
func aiImageSizeChoices(o BoardOptions, n *whiteboard.AINode, compact, hasImageInput bool) (values, labels []string, current string, nativeSize bool) {
	defaultSize, _, nativeSize := aiImageDefaults(o, n)
	current = n.Params.Size
	if !hasImageInput {
		current = cmpOr(current, defaultSize)
	}
	if n.Connection == "comfyui-ming" {
		values = []string{"1024x1024", "2048x2048", "2560x1440", "1440x2560"}
		labels = []string{"1024×1024", "2048×2048", "2560×1440", "1440×2560"}
		if hasImageInput {
			values = append([]string{""}, values...)
			labels = append([]string{i18n.T("跟随输入图")}, labels...)
		}
		return values, labels, current, false
	}
	if m, ok := aiImageModelSpec(o, n); ok && len(m.ImageSizes) > 0 {
		values = append([]string(nil), m.ImageSizes...)
		labels = append([]string(nil), m.ImageSizes...)
		if hasImageInput {
			values = append([]string{""}, values...)
			labels = append([]string{i18n.T("跟随输入图")}, labels...)
		}
		return values, labels, current, true
	}
	if compact {
		values = []string{"1024x1024", "1536x1024", "1024x1536"}
		labels = []string{"1024×1024", "1536×1024", "1024×1536"}
		if defaultSize == "auto" || current == "auto" {
			values = append([]string{"auto"}, values...)
			labels = append([]string{i18n.T("自动")}, labels...)
		}
		if hasImageInput {
			values = append([]string{""}, values...)
			labels = append([]string{i18n.T("跟随输入图")}, labels...)
		}
		return values, labels, current, false
	}
	values = []string{"1024x1024", "1536x1024", "1024x1536", "1792x1024", "1024x1792"}
	labels = translated("1024×1024 方形", "1536×1024 横向", "1024×1536 纵向", "1792×1024 宽屏", "1024×1792 竖屏")
	if !strings.HasPrefix(n.Connection, "comfyui") || current == "auto" {
		values = append([]string{"auto"}, values...)
		labels = append([]string{i18n.T("自动")}, labels...)
	}
	if hasImageInput {
		values = append([]string{""}, values...)
		labels = append([]string{i18n.T("跟随输入图")}, labels...)
	}
	return values, labels, current, false
}

// aiImageAspectChoices returns the aspect-ratio selector values, labels, and
// active value for an AIImage node. Only nodes with a connected image input
// expose and default to "follow input image".
func aiImageAspectChoices(o BoardOptions, n *whiteboard.AINode, compact, hasImageInput bool) (values, labels []string, current string) {
	_, defaultAspect, _ := aiImageDefaults(o, n)
	if compact {
		values = []string{"1:1", "16:9", "9:16", "4:3", "3:4"}
	} else {
		values = []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}
	}
	current = n.Params.AspectRatio
	if !hasImageInput {
		current = cmpOr(current, defaultAspect)
	}
	if current != "" && !slices.Contains(values, current) {
		values = append(values, current)
	}
	labels = append([]string(nil), values...)
	if hasImageInput {
		values = append([]string{""}, values...)
		labels = append([]string{i18n.T("跟随输入图")}, labels...)
	}
	return values, labels, current
}

func (b *Board) aiParamsFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	b.aiMainParamsFields(c, o, id, n)
	b.aiLyricsField(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked)
	b.aiComfySamplingParams(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked)
	b.aiPlacementField(c, o, id, n)
}

// aiPlacementField offers where an image node's finished results go: only
// into the node, or also spread on the board beside it, grouped.
func (b *Board) aiPlacementField(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	if !n.ImageHistory() {
		return
	}
	aiPropSection(c, o, "结果放置")
	value := strconv.FormatBool(n.Params.AutoSpread)
	if v := aiChoiceControl(c, o, "auto-spread", "完成后自动铺开到白板", value, []string{"false", "true"}, translated("关闭", "开启"), b.ReadOnly || b.Scene.ElementByID(id).Locked); v != value {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.AutoSpread = v == "true" })
	}
}

func (b *Board) aiMainParamsFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	n = b.Scene.AIInputNode(n)
	if n.Role == whiteboard.AI3D {
		b.ai3DFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked, false)
		return
	}
	if n.Role == whiteboard.AIThree3D {
		b.aiThreeFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked, false)
		return
	}
	if n.Role == whiteboard.AISculta3D {
		b.aiScultaFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked, false, false)
		return
	}
	if n.Role == whiteboard.AIBob3D {
		b.aiBobFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked, false)
		return
	}
	if n.Role == whiteboard.AIRetopo {
		b.aiRemeshFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked, false)
		return
	}
	if n.Connection == "local-moss" {
		b.aiMossFields(c, o, id, n, false, b.ReadOnly || b.Scene.ElementByID(id).Locked)
		return
	}
	if n.Connection == "comfyui-svg" {
		b.aiSVGFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked)
		return
	}
	if n.Connection == "comfyui-media" {
		aiPropSection(c, o, "生成参数")
		b.aiLocalMediaFields(c, o, id, n, false, b.ReadOnly || b.Scene.ElementByID(id).Locked)
		return
	}
	set := func(fn func(*whiteboard.AIParams)) {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params) })
	}
	p := n.Params
	if n.Params.LoRAStrength != nil {
		ui.Row(c.Key("lora-strength-prop")).Height(28).Gap(8).AlignItems(ui.Center).Children(func() { b.aiLoRAStrength(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked) })
		trigger := "true"
		if p.LoRAAutoTrigger != nil && !*p.LoRAAutoTrigger {
			trigger = "false"
		}
		if v := aiChoiceControl(c, o, "lora-trigger", "自动添加 LoRA 触发词", trigger, []string{"true", "false"}, translated("开启", "关闭"), b.ReadOnly || b.Scene.ElementByID(id).Locked); v != trigger {
			value := v == "true"
			set(func(p *whiteboard.AIParams) { p.LoRAAutoTrigger = &value })
		}

	}
	switch n.Role {
	case whiteboard.AILayers:
		b.aiLayerFields(c, o, id, n, b.ReadOnly || b.Scene.ElementByID(id).Locked)
		return
	case whiteboard.AIEnhance:
		return
	case whiteboard.AIText:
		b.aiPresetRow(c, o, id)
		aiPropDivider(c, o)
		aiPropSection(c, o, "输出方式")
		if v := aiChoice(c, o, "write", "结果写到", p.Write, []string{"", "replace", "note"}, translated("仅节点内", "改写第一个文字输入", "节点旁新建便签")); v != p.Write {
			set(func(p *whiteboard.AIParams) { p.Write = v })
		}
	case whiteboard.AIPromptRefine:
		aiPropDivider(c, o)
		aiPropSection(c, o, "提示词优化")
		mode := cmpOr(p.RefineMode, "image-prompt")
		if v := aiChoice(c, o, "refine", "优化方向", mode, []string{"image-prompt", "video-prompt", "img2prompt", "en-prompt", "detail"}, translated("绘图提示词", "视频提示词", "图生提示词", "中译英提示词", "细节强化")); v != mode {
			set(func(p *whiteboard.AIParams) { p.RefineMode = v })
		}
	case whiteboard.AIOutpaint:
		aiPropDivider(c, o)
		aiPropSection(c, o, "扩图参数")
		dir := cmpOr(p.OutpaintDirection, "all")
		if v := aiChoice(c, o, "outpaint-dir", "扩展方向", dir, []string{"all", "horizontal", "vertical", "left", "right", "up", "down"}, translated("四周扩展", "左右扩展", "上下扩展", "向左扩展", "向右扩展", "向上扩展", "向下扩展")); v != dir {
			set(func(p *whiteboard.AIParams) { p.OutpaintDirection = v })
		}
		pct := p.OutpaintRatio
		if pct <= 0 {
			pct = 25
		}
		if v := aiChoice(c, o, "outpaint-pct", "扩展幅度", strconv.Itoa(pct), []string{"15", "25", "40", "60"}, []string{"15%", "25%", "40%", "60%"}); v != strconv.Itoa(pct) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.OutpaintRatio = k })
		}
	case whiteboard.AIReframe:
		aiPropDivider(c, o)
		aiPropSection(c, o, "改比例设置")
		mode := cmpOr(p.ReframeMode, "ai")
		if v := aiChoice(c, o, "reframe-mode", "改比例方式", mode, []string{"ai", "crop", "pad", "blur-pad"}, translated("AI 扩画", "居中裁切", "白边填充", "模糊填充")); v != mode {
			set(func(p *whiteboard.AIParams) { p.ReframeMode = v })
		}
		ratio := cmpOr(p.AspectRatio, "16:9")
		if v := aiChoice(c, o, "reframe-ratio", "目标比例", ratio, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}); v != ratio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	case whiteboard.AICrop:
		aiPropDivider(c, o)
		aiPropSection(c, o, "裁剪设置")
		if v := aiChoice(c, o, "crop-ratio", "裁剪比例", p.AspectRatio, []string{"", "1:1", "16:9", "9:16", "4:3", "3:4"}, []string{i18n.T("自由"), "1:1", "16:9", "9:16", "4:3", "3:4"}); v != p.AspectRatio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
		anchor := cmpOr(p.CropAnchor, "center")
		if v := aiChoice(c, o, "crop-anchor", "对齐", anchor, []string{"center", "top", "bottom", "left", "right"}, translated("居中", "靠上", "靠下", "靠左", "靠右")); v != anchor {
			set(func(p *whiteboard.AIParams) { p.CropAnchor = v })
		}
		if v := aiChoice(c, o, "crop-inset", "裁边", strconv.Itoa(p.CropInset), []string{"0", "5", "10", "15", "20", "30"}, []string{"0%", "5%", "10%", "15%", "20%", "30%"}); v != strconv.Itoa(p.CropInset) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.CropInset = k })
		}
	case whiteboard.AIResize:
		aiPropDivider(c, o)
		aiPropSection(c, o, "尺寸设置")
		sz := cmpOr(p.Size, "1024")
		if v := aiChoice(c, o, "resize-size", "目标尺寸", sz, []string{"512", "768", "1024", "1536", "2048", "1280x720", "720x1280", "1920x1080"}, []string{"512", "768", "1024", "1536", "2048", "1280×720", "720×1280", "1920×1080"}); v != sz {
			set(func(p *whiteboard.AIParams) { p.Size = v })
		}
		mode := cmpOr(p.ResizeMode, "long-edge")
		if v := aiChoice(c, o, "resize-mode", "缩放方式", mode, []string{"long-edge", "fit", "cover"}, translated("按长边", "等比适配", "居中裁满")); v != mode {
			set(func(p *whiteboard.AIParams) { p.ResizeMode = v })
		}
	case whiteboard.AIAdjust:
		aiPropDivider(c, o)
		aiPropSection(c, o, "调色与滤镜")
		if v := aiChoice(c, o, "filter", "滤镜", p.FilterPreset, []string{"", "bw", "warm", "cool", "film", "invert", "blur"}, translated("原图", "黑白", "暖色调", "冷色调", "胶片", "反色", "柔焦模糊")); v != p.FilterPreset {
			set(func(p *whiteboard.AIParams) { p.FilterPreset = v })
		}
		if v := aiChoice(c, o, "bright", "亮度", strconv.Itoa(p.Brightness), []string{"-40", "-20", "0", "20", "40"}, []string{"-40", "-20", "0", "+20", "+40"}); v != strconv.Itoa(p.Brightness) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Brightness = k })
		}
		if v := aiChoice(c, o, "contrast", "对比度", strconv.Itoa(p.Contrast), []string{"-40", "-20", "0", "20", "40"}, []string{"-40", "-20", "0", "+20", "+40"}); v != strconv.Itoa(p.Contrast) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Contrast = k })
		}
		if v := aiChoice(c, o, "saturation", "饱和度", strconv.Itoa(p.Saturation), []string{"-100", "-50", "0", "25", "50"}, []string{"-100", "-50", "0", "+25", "+50"}); v != strconv.Itoa(p.Saturation) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Saturation = k })
		}
	case whiteboard.AIComposite:
		aiPropDivider(c, o)
		aiPropSection(c, o, "合成设置")
		layout := cmpOr(p.CompositeLayout, "horizontal")
		if v := aiChoice(c, o, "comp-layout", "排布方式", layout, []string{"horizontal", "vertical", "grid", "overlay"}, translated("横向拼接", "纵向拼接", "网格拼图", "图层叠加")); v != layout {
			set(func(p *whiteboard.AIParams) { p.CompositeLayout = v })
		}
		if v := aiChoice(c, o, "comp-gap", "间距", strconv.Itoa(p.CompositeGap), []string{"0", "8", "16", "24"}, []string{"0 px", "8 px", "16 px", "24 px"}); v != strconv.Itoa(p.CompositeGap) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.CompositeGap = k })
		}
		if v := aiChoice(c, o, "comp-bg", "背景", p.CompositeBg, []string{"", "white", "black"}, translated("透明", "白色", "黑色")); v != p.CompositeBg {
			set(func(p *whiteboard.AIParams) { p.CompositeBg = v })
		}
	case whiteboard.AIImage:
		hasImageInput := b.Scene.AIHasImageInput(id)
		values, labels, curSize, nativeSize := aiImageSizeChoices(o, n, false, hasImageInput)
		aspectVals, aspectLabels, curAspect := aiImageAspectChoices(o, n, false, hasImageInput)
		aiPropDivider(c, o)
		aiPropSection(c, o, "生成参数")
		ui.Row(c.Key("img-row-1")).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				if v := aiChoice(c, o, "size", "尺寸", curSize, values, labels); v != curSize {
					set(func(p *whiteboard.AIParams) {
						p.Size = v
						if nativeSize {
							p.Quality = ""
						}
					})
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				if v := aiChoice(c, o, "aspect", "画幅比例", curAspect, aspectVals, aspectLabels); v != curAspect {
					set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
				}
			})
		})
		ui.Row(c.Key("img-row-2")).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				count := strconv.Itoa(max(1, p.Count))
				if v := aiChoice(c, o, "count", "数量", count, []string{"1", "2", "3", "4"}, []string{"1", "2", "3", "4"}); v != count {
					k, _ := strconv.Atoi(v)
					set(func(p *whiteboard.AIParams) { p.Count = k })
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				if nativeSize || strings.HasPrefix(n.Connection, "comfyui") {
					return
				}
				if v := aiChoice(c, o, "quality", "质量", p.Quality, []string{"", "low", "medium", "high", "standard", "hd"}, translated("服务默认", "低", "中", "高", "标准", "高清")); v != p.Quality {
					set(func(p *whiteboard.AIParams) { p.Quality = v })
				}
			})
		})
	case whiteboard.AIUpscale:
		aiPropDivider(c, o)
		aiPropSection(c, o, "放大设置")
		scale := strconv.Itoa(aiUpscaleFactor(p.Scale))
		if v := aiChoice(c, o, "upscale", "放大倍数", scale, []string{"2", "4"}, []string{"2×", "4×"}); v != scale {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Scale = k })
		}
	case whiteboard.AICompare:
		aiPropDivider(c, o)
		aiPropSection(c, o, "对比设置")
		mode := b.aiCompareMode(b.Scene.ElementByID(id), n)
		if v := aiChoice(c, o, "cmp-mode", "对比模式", mode, compareModeValues, translated(compareModeLabels...)); v != mode {
			b.setCompareMode(o, b.Scene.ElementByID(id), v)
		}
		bg := b.aiCompareBg(b.Scene.ElementByID(id), n)
		if v := aiChoice(c, o, "cmp-bg", "对比背景", bg, compareBgValues, translated(compareBgLabels...)); v != bg {
			b.setCompareBg(o, b.Scene.ElementByID(id), v)
		}
		if !b.ReadOnly && !b.Scene.ElementByID(id).Locked && chrome.Button(c.Key("cmp-swap"), i18n.T("交换图片 A 与图片 B")).Clicked() {
			b.swapCompareInputs(o, b.Scene.ElementByID(id))
		}
	case whiteboard.AIVideo:
		aiPropDivider(c, o)
		aiPropSection(c, o, "生成参数")
		ui.Row(c.Key("vid-row-1")).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				secs := strconv.Itoa(p.Seconds)
				if v := aiChoice(c, o, "seconds", "时长", secs, []string{"0", "4", "5", "8", "10", "12"}, translated("服务默认", "4 秒", "5 秒", "8 秒", "10 秒", "12 秒")); v != secs {
					k, _ := strconv.Atoi(v)
					set(func(p *whiteboard.AIParams) { p.Seconds = k })
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				if v := aiChoice(c, o, "vsize", "分辨率", p.Size, []string{"", "1280x720", "720x1280", "1792x1024", "1024x1792"}, translated("服务默认", "1280×720 横向", "720×1280 竖向", "1792×1024 横向高清", "1024×1792 竖向高清")); v != p.Size {
					set(func(p *whiteboard.AIParams) { p.Size = v })
				}
			})
		})
		if v := aiChoice(c, o, "vaspect", "画幅比例（Veo）", p.AspectRatio, []string{"", "16:9", "9:16"}, []string{i18n.T("服务默认"), "16:9", "9:16"}); v != p.AspectRatio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	default:
		return
	}
	if n.Role == whiteboard.AIText || n.Role == whiteboard.AIPromptRefine || n.Role == whiteboard.AICrop || n.Role == whiteboard.AIResize || n.Role == whiteboard.AIAdjust || n.Role == whiteboard.AIComposite || (n.Role == whiteboard.AIReframe && n.Params.ReframeMode != "" && n.Params.ReframeMode != "ai") || strings.HasPrefix(n.Connection, "comfyui") || n.Connection == "local" || n.Connection == "local-ncnn" {
		return
	}
	// Services add options of their own; they pass through as given, as
	// Vibe-Workflow renders each model's own input schema.
	ui.Text(c, i18n.T("附加参数（JSON，可选）")).FontSize(13).TextColor(o.Theme.TextMuted)
	if chrome.TextInput(c.Key("board-ai-extra"), &b.ai.buf.extra).Placeholder(`{"style": "vivid"}`).WidthPercent(100).Height(aiFieldHeight).Changed() {
		raw := strings.TrimSpace(b.ai.buf.extra)
		var extra map[string]any
		b.ai.extraErr = ""
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &extra); err != nil {
				b.ai.extraErr = i18n.T("不是有效的 JSON 对象")
				return
			}
		}
		b.editAINode(o, id, func(n *whiteboard.AINode) { n.Params.Extra = extra })
	}
	if b.ai.extraErr != "" {
		ui.Text(c, b.ai.extraErr).FontSize(12).TextColor(o.Theme.Danger)
	}
}

func (b *Board) aiPresetRow(c *ui.Context, o BoardOptions, id string) {
	ui.Text(c, i18n.T("常用指令")).FontSize(13).TextColor(o.Theme.TextMuted)
	ui.Row(c.Key("board-ai-presets")).Gap(8).Wrap().Children(func() {
		for _, preset := range aiTextPresets {
			chip := ui.ButtonBase(c.Key("preset-" + preset.label)).Height(28).PaddingX(12).Center().Radius(999).Background(o.Theme.Surface).Focusable().Label(i18n.T(preset.label))
			if chip.Hovered() {
				chip.Background(o.Theme.SurfaceHover)
			}
			chip.Children(func() { ui.Text(c, i18n.T(preset.label)).FontSize(12).TextColor(o.Theme.Text).NoWrap() })
			if chip.Clicked() {
				b.ai.buf.instruction = i18n.T(preset.instruction)
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = b.ai.buf.instruction })
			}
		}
	})
}

// aiRunControls are the settings panel's footer actions, right-aligned with
// the main one last: the less used runs, then running the node.
func (b *Board) aiRunControls(c *ui.Context, o BoardOptions, id string) {
	ui.Row(c.Key("board-ai-run")).Grow(1).Gap(12).Justify(ui.End).Wrap().AlignItems(ui.Center).Children(func() {
		if b.AINodeRunning(id) {
			if chrome.Button(c.Key("stop"), i18n.T("停止")).Height(aiFieldHeight).Clicked() {
				b.StopAINode(id)
			}
			return
		}
		node := b.aiNode(b.Scene.ElementByID(id))
		canResume := node != nil && node.Checkpoint.HasProgress()
		if canResume {
			if chrome.Button(c.Key("clear-checkpoint"), i18n.T("放弃进度")).Height(aiFieldHeight).Clicked() {
				b.ClearAICheckpoint(id, o)
			}
		}
		if chrome.Button(c.Key("force"), i18n.T("强制重新运行")).Height(aiFieldHeight).Clicked() {
			b.RunAI([]string{id}, false, true, o)
		}
		if chrome.Button(c.Key("run-up"), i18n.T("连同上游运行")).Height(aiFieldHeight).Clicked() {
			b.RunAI([]string{id}, true, false, o)
		}
		if canResume {
			if chrome.PrimaryButton(c.Key("resume"), i18n.T("继续生成")).Height(aiFieldHeight).Clicked() {
				b.ResumeAI(id, o)
			}
		} else if chrome.PrimaryButton(c.Key("run"), i18n.T("运行节点")).Height(aiFieldHeight).Clicked() {
			b.RunAI([]string{id}, false, (node.ImageHistory() || node.Role == whiteboard.AI3D), o)
		}
	})
}

func (b *Board) aiOutputActions(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	if n.Role == whiteboard.AIImageInput {
		b.aiImageButtons(c, o, id, false)
		return
	}
	out := n.Output()
	if out == nil {
		return
	}
	aiPropDivider(c, o)
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		aiPropSection(c, o, fmt.Sprintf(i18n.T("结果 %d/%d"), n.Current+1, len(n.Outputs)))
		ui.Spacer(c)
		if len(n.Outputs) > 1 {
			st := boardChromeFor(o.Theme)
			if boardFlatIconButton(c, "prop-prev", iconChevronLeft, 14, i18n.T("上一个结果"), false, n.Current <= 0, st, 0).Clicked() {
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Current-- })
			}
			if boardFlatIconButton(c, "prop-next", iconChevronRight, 14, i18n.T("下一个结果"), false, n.Current >= len(n.Outputs)-1, st, 0).Clicked() {
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Current++ })
			}
		}
	})
	if out.Prompt != "" {
		prompt := out.Prompt
		b.aiPanelTextArea(c, "output-prompt", &prompt, 64, o.Theme).ReadOnly(true).FontSize(12).Label(i18n.T("服务改写的提示词："))
	}
	ui.Row(c.Key("board-ai-out")).Gap(8).Wrap().Children(func() {
		if out.Kind == "image" {
			b.aiImageButtons(c, o, id, false)
		}
		if out.Kind == "3d" {
			if o.AI.Open3D != nil && model3d.Previewable(out.Path) && chrome.Button(c.Key("preview-3d"), i18n.T("预览 3D")).Clicked() {
				o.AI.Open3D(out.Path)
			}
			if o.AI.Save3D != nil && chrome.Button(c.Key("save-3d"), i18n.T("导出 3D 文件")).Clicked() {
				o.AI.Save3D(out.Path)
			}
			if strings.TrimSpace(n.ModelScript()) != "" && n.Role != whiteboard.AISculta3D && o.AI.SaveModelScript != nil && chrome.Button(c.Key("save-bob-script"), i18n.T("导出脚本")).Clicked() {
				o.AI.SaveModelScript(cmpOr(n.Title, "model")+n.ModelScriptExt(), n.ModelScript())
			}
		}
		if out.Kind == "cad" && o.AI.Save3D != nil && chrome.Button(c.Key("save-cad"), i18n.T("导出 CAD 文件")).Clicked() {
			o.AI.Save3D(out.Path)
		}
		if out.Kind == "svg" {
			if o.AI.CopySVG != nil && chrome.Button(c.Key("copy-svg-code"), i18n.T("复制 SVG 代码")).Clicked() {
				o.AI.CopySVG(out.Path, func(text string, err error) {
					if err != nil {
						b.err = err
					} else {
						b.services.WriteClipboard(text)
					}
				})
			}
			if o.AI.SaveImage != nil && chrome.Button(c.Key("save-svg"), i18n.T("导出 SVG")).Clicked() {
				o.AI.SaveImage(out.Path)
			}
		}
		if out.Kind == "text" && chrome.Button(c.Key("copy"), i18n.T("复制文字")).Clicked() {
			b.services.WriteClipboard(out.Text)
		}
		if (out.Kind == "text" || out.Kind == "image") && chrome.Button(c.Key("place"), i18n.T("放到白板")).Clicked() {
			b.placeAIOutput(id, o)
		}
		if out.Kind == "image" && len(n.BatchImages()) > 1 && chrome.Button(c.Key("spread"), i18n.T("全部铺开")).Tooltip(i18n.T("把本次生成的全部图片放到白板并组合")).Disabled(b.ReadOnly).Clicked() {
			b.spreadAIBatch(id, o)
		}
		if out.Kind == "audio" && out.Path != "" && o.AI.OpenFile != nil && chrome.Button(c.Key("play-audio"), i18n.T("播放音频")).Clicked() {
			o.AI.OpenFile(out.Path)
		}
		if out.Path != "" && o.AI.OpenFile != nil && chrome.Button(c.Key("open"), i18n.T("打开文件")).Clicked() {
			o.AI.OpenFile(out.Path)
		}
		if chrome.Button(c.Key("remove"), i18n.T("移除此结果")).Tooltip(i18n.T("只从节点移除，文件保留在附件中")).Clicked() {
			i := n.Current
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.RemoveOutput(i) })
		}
	})
}

func (b *Board) chooseAIModel(o BoardOptions, id string, n *whiteboard.AINode, model BoardAIModel) {
	if model.NeedsDownload || model.Unavailable != "" {
		return
	}
	_, _, wasNative := aiImageDefaults(o, n)
	b.updateAINode(o, id, func(node *whiteboard.AINode) {
		if (node.Connection == "comfyui-media" || model.Connection == "comfyui-media") && (node.Connection != model.Connection || node.Model != model.Model) {
			// Speech and music use different language codes; each model also
			// has its own duration limits. Keep saved lyrics when switching.
			node.Params.Language, node.Params.Seconds = "", 0
			node.Params.FPS = 0
			node.Params.Size = ""
		}
		if node.Connection != model.Connection || node.Model != model.Model {
			if node.Role == whiteboard.AIAudio {
				node.Params.Speaker = ""
			}
			node.Params.Native = nil
			node.Params.LayerResolution = 0
			node.Params.LoRAAutoTrigger = nil
			node.Params.Steps = 0
			node.Params.Guidance = nil
			node.Params.NegativePrompt = nil
			b.ai.buf.negative = ""
		}
		if node.Role == whiteboard.AI3D {
			keepMulti := node.Params.Geometry.Input == "multi" && (model.Connection == "comfyui-3d" && model.Model == "pixal3d" || model.Connection != "comfyui-3d" && strings.EqualFold(model.Model, "hy-3d-3.6"))
			if keepMulti {
				node.Params.Geometry.Input = "multi"
			} else if model.Connection == "comfyui-3d" {
				node.Params.Geometry.Input = "image"
			} else {
				node.Params.Geometry.Input = "text"
			}
		}
		node.Connection, node.Model = model.Connection, model.Model
		b.ai.buf.negative = defaultNegativePrompt(node)
		node.Params.LoRAStrength = model.LoRAStrength
		if node.Instruction == "" {
			node.Instruction = model.Instruction
		}
		if node.Role == whiteboard.AIImage && wasNative != (len(model.ImageSizes) > 0) {
			node.Params.Size, node.Params.Quality = "", ""
		}
		// A tier only some models offer (8K) falls back to the default.
		if node.Role == whiteboard.AIImage && len(model.ImageSizes) > 0 && node.Params.Size != "" && !slices.Contains(model.ImageSizes, node.Params.Size) {
			node.Params.Size = ""
		}
		if node.Role == whiteboard.AIImage && model.Connection == "comfyui-ming" && node.Params.Size != "" && !slices.Contains([]string{"1024x1024", "2048x2048", "2560x1440", "1440x2560"}, node.Params.Size) {
			node.Params.Size = ""
		}
	})
	if o.AI.Remember != nil {
		o.AI.Remember(n.Role, model)
	}
}

func (b *Board) aiInlineModelSelect(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	b.aiModelSelectScaled(c, o, id, n, "inline-model-"+id, disabled, 26, max(float32(b.Zoom), 0.01))
}

// aiNodeOverlay is the floating action & history bar above the selected node.
func (b *Board) aiNodeOverlay(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	e, n := b.selectedAINode()
	if e == nil {
		return
	}
	x, y, w, h := b.canvasRect(e.X, e.Y, e.W, e.H)
	anchor := ui.Rect{X: x, Y: y, W: w, H: h}
	if b.aiPromptExpanded(e, n) {
		anchor = b.aiPromptExpandedRect(e, n)
	}
	out := n.Output()
	st := boardChromeFor(o.Theme)
	b.selectionToolbar(c, "board-ai-node-bar", i18n.T("节点操作"), anchor, st).Children(func() {
		if n.Role == whiteboard.AIImageInput || out != nil && out.Kind == "image" {
			b.aiImageButtons(c, o, e.ID, true)
		}
		// Running is on the card; the bar holds what a card has no
		// room for, as ComfyUI's selection toolbox.
		settingsButton := boardFlatButton(c, "board-ai-settings", i18n.T("全部设置"), s.panel, st).Height(26).Label(i18n.T("全部设置"))
		s.settingsAnchor = settingsButton
		if s.edit != "" && s.edit != e.ID && !s.settingsPopup.pinned {
			s.panel = false
		}
		if settingsButton.Clicked() {
			s.parameterView = false
			s.parameterPage = 0
			s.panel = !s.panel
		}
		if !b.ReadOnly && aiRunnableRole(n.Role) && !b.AINodeRunning(e.ID) {
			if n.Checkpoint.HasProgress() && !e.Locked {
				if boardFlatButton(c, "board-ai-resume", i18n.T("继续生成"), false, st).Height(26).Tooltip(i18n.T("从上次中断处继续，不重新开始")).Clicked() {
					b.ResumeAI(e.ID, o)
				}
			}
			if _, failed := b.aiStatus(e, n); failed && !e.Locked {
				if boardFlatButton(c, "board-ai-retry", i18n.T("重试"), false, st).Height(26).Clicked() {
					b.RunAI([]string{e.ID}, false, true, o)
				}
			}
			if boardFlatButton(c, "board-ai-run-up", i18n.T("连同上游运行"), false, st).Height(26).Clicked() {
				b.RunAI([]string{e.ID}, true, false, o)
			}
			if len(b.Scene.AIDownstream([]string{e.ID})) > 0 {
				if boardFlatButton(c, "board-ai-run-down", i18n.T("运行及下游"), false, st).Height(26).Clicked() {
					b.RunAIDownstream(e.ID, false, o)
				}
			}
		}
		if !b.ReadOnly && !e.Locked && n.Role != whiteboard.AIImageInput && n.Role != whiteboard.AI3DInput {
			if boardFlatButton(c, "board-ai-branch", i18n.T("创建分支"), false, st).Height(26).Tooltip(i18n.T("复制当前节点并保留上游连线，方便 A/B 调试")).Clicked() {
				b.BranchAINode(e.ID, o)
			}
		}
		if !b.ReadOnly && (n.Role == whiteboard.AIImageInput || out != nil && out.Kind == "image") {
			if boardFlatButton(c, "board-ai-use-ref", i18n.T("设为参考图"), false, st).Height(26).Clicked() {
				b.aiUseAsReference(e.ID, o)
			}
		}
		if n.Role == whiteboard.AI3DInput && !b.ReadOnly && !e.Locked && o.AI != nil && o.AI.Replace3D != nil {
			label := i18n.T("更换 3D 模型")
			if out == nil {
				label = i18n.T("选择 3D 模型")
			}
			if boardFlatButton(c, "board-3d-replace", label, false, st).Height(26).Disabled(b.AIRunning()).Clicked() {
				o.AI.Replace3D(e.ID)
			}
		}
		if out != nil && out.Kind == "3d" && o.AI != nil {
			if o.AI.Open3D != nil && model3d.Previewable(out.Path) && boardFlatButton(c, "board-3d-preview", i18n.T("预览 3D"), false, st).Height(26).Clicked() {
				o.AI.Open3D(out.Path)
			}
			if o.AI.Save3D != nil && boardFlatButton(c, "board-3d-export", i18n.T("导出 3D 文件"), false, st).Height(26).Clicked() {
				o.AI.Save3D(out.Path)
			}
			if strings.TrimSpace(n.ModelScript()) != "" && n.Role != whiteboard.AISculta3D && o.AI.SaveModelScript != nil && boardFlatButton(c, "board-bob-script", i18n.T("导出脚本"), false, st).Height(26).Clicked() {
				o.AI.SaveModelScript(cmpOr(n.Title, "model")+n.ModelScriptExt(), n.ModelScript())
			}
		}
		if out != nil && out.Kind == "cad" && o.AI != nil && o.AI.Save3D != nil && boardFlatButton(c, "board-cad-export", i18n.T("导出 CAD 文件"), false, st).Height(26).Clicked() {
			o.AI.Save3D(out.Path)
		}
		if len(n.Outputs) > 1 && (!n.ImageHistory() || !b.aiInlineActive()) {
			boardToolbarDivider(c, "node-bar-sep-1", st)
			cur := n.Current
			if n.ImageHistory() {
				cur = b.aiHistoryCurrent(e, n)
			}
			if boardFlatIconButton(c, "board-ai-prev", iconChevronLeft, 14, i18n.T("上一个结果"), false, cur <= 0, st, 0).Clicked() {
				if n.ImageHistory() {
					b.aiSelectImage(o, e, n, cur-1)
				} else {
					b.updateAINode(o, e.ID, func(n *whiteboard.AINode) { n.Current-- })
				}
			}
			ui.Text(c, fmt.Sprintf("%d/%d", cur+1, len(n.Outputs))).FontSize(11.5).TextColor(st.muted).PaddingX(4)
			if boardFlatIconButton(c, "board-ai-next", iconChevronRight, 14, i18n.T("下一个结果"), false, cur >= len(n.Outputs)-1, st, 0).Clicked() {
				if n.ImageHistory() {
					b.aiSelectImage(o, e, n, cur+1)
				} else {
					b.updateAINode(o, e.ID, func(n *whiteboard.AINode) { n.Current++ })
				}
			}
		}
		if out != nil && (out.Kind == "text" || out.Kind == "image") {
			boardToolbarDivider(c, "node-bar-sep-2", st)
			if out.Kind == "text" && boardFlatButton(c, "board-ai-copy", i18n.T("复制"), false, st).Height(26).Label(i18n.T("复制文字")).Clicked() {
				b.services.WriteClipboard(out.Text)
			}
			if !b.ReadOnly && boardFlatButton(c, "board-ai-place", i18n.T("放到白板"), false, st).Height(26).Clicked() {
				b.placeAIOutput(e.ID, o)
			}
			if out.Kind == "image" && !b.ReadOnly && len(n.BatchImages()) > 1 && boardFlatButton(c, "board-ai-spread", i18n.T("全部铺开"), false, st).Height(26).Tooltip(i18n.T("把本次生成的全部图片放到白板并组合")).Clicked() {
				b.spreadAIBatch(e.ID, o)
			}
		}
	})
}

// aiVideoOverlay renders the selected node's video player inside the board viewport.
func (b *Board) aiVideoOverlay(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	e, n := b.selectedAINode()
	shown := ""
	if e != nil {
		x, y, w, h := b.canvasRect(e.X, e.Y, e.W, e.H)
		out := n.Output()
		if out != nil && out.Kind == "audio" && o.AI != nil && o.AI.OpenFile != nil {
			r := b.aiLayout(e, n).preview
			z := float32(b.Zoom)
			if chrome.Button(c.Key("board-ai-play-audio"), i18n.T("播放音频")).Absolute().Left(x + r.X*z + 12).Top(y + r.Y*z + 12).Clicked() {
				o.AI.OpenFile(out.Path)
			}
		}
		if out != nil && out.Kind == "video" && o.AI != nil && o.AI.OpenVideo != nil && w > 60 && h > 60 {
			player := s.videos[out.Path]
			if player == nil {
				var err error
				player, err = o.AI.OpenVideo(out.Path)
				if err != nil {
					b.err = err
				} else {
					s.videos[out.Path] = player
				}
			}
			if player != nil {
				shown = out.Path
				r := b.aiLayout(e, n).preview
				z := float32(b.Zoom)
				bx, by, bw, bh := x+r.X*z, y+r.Y*z, r.W*z, r.H*z
				if bh > 24 && bw > 24 {
					v := ui.Video(c.Key("board-ai-video"), player).Absolute().Left(bx).Top(by).Size(bw, bh).Fit(ui.Contain).Label(i18n.T("播放或暂停视频"))
					if v.Clicked() {
						if player.Playing() {
							player.Pause()
						} else {
							player.Play()
						}
					}
				}
			}
		}
	}
	for rel, player := range s.videos {
		if rel != shown && player.Playing() {
			player.Pause()
		}
	}
}

// aiMultiSelectBar floats above a multi-node AI selection with OpenTV-inspired
// alignment, horizontal distribution, auto-layout, batch run, duplicate, and
// delete controls (nexu-io/opentv MultiSelectBar, Apache-2.0).
func (b *Board) aiMultiSelectBar(c *ui.Context, o BoardOptions) {
	if o.AI == nil || b.ReadOnly || b.mode != "" || b.editing != nil || b.multiLine {
		return
	}
	ids := b.SelectedIDs()
	if len(ids) < 2 {
		return
	}
	var aiIDs []string
	for _, id := range ids {
		if b.aiNode(b.Scene.ElementByID(id)) != nil {
			aiIDs = append(aiIDs, id)
		}
	}
	if len(aiIDs) < 2 {
		return
	}
	box := whiteboard.SelectionBounds(b.Scene, ids)
	x, y, w, h := b.canvasRect(box.X, box.Y, box.W, box.H)
	st := boardChromeFor(o.Theme)
	b.selectionToolbar(c, "board-ai-multi-bar", i18n.T("多选节点操作"), ui.Rect{X: x, Y: y, W: w, H: h}, st).Children(func() {
		ui.Box(c.Key("multi-count")).Height(24).Padding(0, 8).Radius(999).Center().Background(st.activeBg).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.T("已选 %d 个节点"), len(aiIDs))).FontSize(11.5).FontWeight(600).TextColor(st.activeInk).NoWrap()
		})
		boardToolbarDivider(c, "multi-sep-1", st)
		for _, a := range []struct{ id, icon, label string }{
			{"align-x-start", "align-left", "左对齐"},
			{"align-y-start", "align-top", "顶对齐"},
			{"align-y-center", "center-vertically", "垂直居中"},
			{"distribute-x", "distribute-horizontally", "水平等距分布"},
		} {
			if boardFlatIconButton(c, "multi-"+a.id, boardIcon(a.icon), 14, i18n.T(a.label), false, false, st, 0).Clicked() {
				b.RunAction(a.id, o)
			}
		}
		if boardFlatButton(c, "multi-layout", i18n.T("自动整理"), false, st).Height(26).Tooltip(i18n.T("按连线层次自动排列所选节点")).Clicked() {
			b.RunAction("layout-lr", o)
		}
		boardToolbarDivider(c, "multi-sep-2", st)
		if boardFlatButton(c, "multi-run", i18n.T("批量运行"), false, st).Height(26).Clicked() {
			b.RunAI(aiIDs, false, false, o)
		}
		if boardFlatIconButton(c, "multi-dup", boardIcon("duplicate"), 14, i18n.T("复制所选节点"), false, false, st, 0).Clicked() {
			b.RunAction("duplicate", o)
		}
		if boardFlatIconButton(c, "multi-del", boardIcon("trash"), 14, i18n.T("删除所选节点"), false, false, st, 0).Clicked() {
			b.RunAction("delete", o)
		}
	})
}

// aiSelectionBar offers to build a node from the selected elements.
func (b *Board) aiSelectionBar(c *ui.Context, o BoardOptions) {
	if o.AI == nil || b.ReadOnly || b.mode != "" || b.editing != nil || b.multiLine {
		return
	}
	if e, _ := b.selectedAINode(); e != nil {
		return
	}
	inputs := b.aiSelectionInputs()
	if len(inputs) == 0 {
		return
	}
	for _, e := range inputs {
		if b.aiNode(e) != nil {
			return
		}
	}
	box := whiteboard.SelectionBounds(b.Scene, b.SelectedIDs())
	x, y, w, h := b.canvasRect(box.X, box.Y, box.W, box.H)
	st := boardChromeFor(o.Theme)
	b.selectionToolbar(c, "board-ai-selection", i18n.T("用选中内容运行 AI"), ui.Rect{X: x, Y: y, W: w, H: h}, st).Children(func() {
		if len(b.selectedImagesForNodes()) > 0 && boardFlatButton(c, "board-ai-convert-image", i18n.T("转为节点"), false, st).Height(26).Clicked() {
			b.convertImagesToNodes(o)
		}
		for _, a := range []struct {
			role  whiteboard.AIRole
			label string
		}{{whiteboard.AIText, "AI 文本"}, {whiteboard.AIImage, "AI 生图"}, {whiteboard.AIVideo, "AI 视频"}} {
			if boardFlatButton(c, "board-ai-sel-"+string(a.role), i18n.T(a.label), false, st).Height(26).Clicked() {
				if b.AIFromSelection(a.role, o) != "" {
					b.ai.focusInstruction = true
				}
			}
		}
	})
}

// aiNodeGroupsContextMenu mirrors the AI sidebar's grouped node list inside
// the board right-click menu.
func (b *Board) aiNodeGroupsContextMenu(m *ui.Menu, o BoardOptions) {
	if o.AI == nil || b.ReadOnly {
		return
	}
	items, unavailable, _ := b.aiCatalogAt(o, b.menuAt)
	var groups []string
	byGroup := map[string][]aiBarItem{}
	for _, it := range items {
		if _, ok := byGroup[it.group]; !ok {
			groups = append(groups, it.group)
		}
		byGroup[it.group] = append(byGroup[it.group], it)
	}
	for _, g := range groups {
		groupItems := byGroup[g]
		m.Submenu(i18n.T(g), func(sub *ui.Menu) {
			for _, it := range groupItems {
				if sub.Item(i18n.T(it.label)).Disabled(unavailable[it.key] != "").Chosen() {
					it.run()
				}
			}
		})
	}
}

// aiContextMenu adds the AI actions to the board's context menu.
func (b *Board) aiContextMenu(m *ui.Menu, o BoardOptions) {
	if o.AI == nil || b.ReadOnly {
		return
	}
	m.Separator()
	if len(b.selectedImagesForNodes()) > 0 && m.Item(i18n.T("转为节点")).Chosen() {
		b.convertImagesToNodes(o)
	}
	if e, _ := b.selectedAINode(); b.canConvertNodeToImage(e, o) && m.Item(i18n.T("转为图片")).Chosen() {
		b.convertNodeToImage(e.ID, o)
	}
	if ref := b.ai.link; ref != nil && m.Item(i18n.T("删除连线")).Chosen() {
		b.deleteAILink(*ref, o)
	}
	if len(b.aiSelectionInputs()) > 0 {
		for _, a := range []struct {
			role  whiteboard.AIRole
			label string
		}{{whiteboard.AIText, "OneBot 文本编辑或汇总选中内容"}, {whiteboard.AIImage, "OneBot 用选中内容生成或编辑图像"}, {whiteboard.AIVideo, "OneBot 用选中内容生成视频"}} {
			if m.Item(i18n.T(a.label)).Chosen() {
				if b.aiFromSelectionAt(a.role, b.menuAt, o) != "" {
					b.ai.focusInstruction = true
				}
			}
		}
	}
	var nodes []string
	for _, id := range b.SelectedIDs() {
		if b.aiNode(b.Scene.ElementByID(id)) != nil {
			nodes = append(nodes, id)
		}
	}
	if len(nodes) == 1 {
		id := nodes[0]
		if e := b.Scene.ElementByID(id); e != nil && !e.Locked {
			if len(b.Scene.AIDownstream([]string{id})) > 0 && m.Item(i18n.T("运行此节点及下游")).Chosen() {
				b.RunAIDownstream(id, false, o)
			}
			if n := b.aiNode(e); n != nil && n.Role != whiteboard.AIImageInput && n.Role != whiteboard.AI3DInput && m.Item(i18n.T("创建分支")).Chosen() {
				b.BranchAINode(id, o)
			}
		}
	}
	if len(nodes) > 0 && m.Item(i18n.T("运行所选 AI 节点")).Chosen() {
		b.RunAI(nodes, false, false, o)
	}
	if stale := b.Scene.AIStaleNodeIDs(); len(stale) > 0 && m.Item(fmt.Sprintf(i18n.T("重新生成过期节点 (%d)"), len(stale))).Chosen() {
		b.RunAIStale(o)
	}
	if m.Item(i18n.T("运行全部 AI 节点")).Chosen() {
		b.RunAI(nil, false, false, o)
	}
	if m.Item(i18n.T("AI 节点栏")).Chosen() {
		b.ai.bar = true
	}
}
