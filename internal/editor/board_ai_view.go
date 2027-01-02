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
	"github.com/OUBIGFA/FreeFolio/internal/solar"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

var (
	iconBoardSettings = solar.Must("settings")
	iconBoardView     = solar.Must("eye")
	aiStatusNames     = map[string]string{"queued": "排队中", "running": "生成中", "done": "已完成", "cached": "输入未变化，沿用上次结果", "blocked": "上游节点失败，未运行", "stopped": "已停止"}
	aiRoleIcons       = map[whiteboard.AIRole]string{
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
				side := b.imageSide(e)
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

const aiStaleRowH = 48

func (b *Board) aiStaleMenu(c *ui.Context, o BoardOptions, st boardChrome) {
	ids := b.Scene.AIStaleNodeIDs()
	if len(ids) == 0 {
		b.ai.staleOpen = false
		return
	}
	label := fmt.Sprintf(i18n.T("更新过期 (%d)"), len(ids))
	pal := aiNodePalette("text", o.Theme.Dark)
	var btn ui.Element
	boardDockSurface(ui.Row(c.Key("board-ai-stale-wrap")).Padding(4).AlignItems(ui.Center), st).Children(func() {
		btn = ui.ButtonBase(c.Key("board-ai-run-stale")).Height(26).PaddingX(8).Gap(6).Center().Radius(7).
			Background(pal.warningSoft).Focusable().Expanded(b.ai.staleOpen).
			Label(label).Tooltip(i18n.T("查看过期节点，定位或清除标记"))
		btn.Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(pal.warning).Shrink(0)
			ui.Text(c, label).FontSize(11.5).FontWeight(600).TextColor(pal.warning).NoWrap()
		})
	})
	if btn.Clicked() {
		b.ai.staleOpen = !b.ai.staleOpen
		if b.ai.staleOpen && len(ids) == 1 {
			b.RevealElement(ids[0])
		}
	}
	if !b.ai.staleOpen {
		return
	}
	ui.Overlay(c.Key("board-ai-stale-overlay"), func() {
		ui.PopoverBase(c.Key("board-ai-stale"), btn, &b.ai.staleOpen, func(panel ui.Element) {
			winW, winH := c.Size()
			r := btn.Bounds()
			const gap, inset, headerH, headerGap = 8, 8, 26, 6
			maxH := max(96, winH-r.Y-r.H-2*gap)
			listH := maxH - (2*(inset+1) + headerH + headerGap)
			width := float32(0)
			editable := 0
			for _, id := range ids {
				e := b.Scene.ElementByID(id)
				if !e.Locked {
					editable++
				}
				w, _ := c.MeasureText(0, ui.Span{Text: b.aiSourceName(e), Size: 13, Weight: 500})
				width = max(width, w)
			}
			chrome.DropdownPanel(panel, o.Theme).AttachTo(btn, ui.AnchorBottomLeft, ui.AnchorTopLeft).
				AnchorGap(gap).Width(min(winW-2*gap, max(312, min(420, width+120)))).
				MaxHeight(maxH).Padding(inset).Gap(headerGap).Radius(10).Role(ui.RoleDialog).Label(i18n.T("过期节点"))
			panel.Children(func() {
				ui.Row(c.Key("stale-actions")).WidthPercent(100).Height(headerH).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.T("过期节点")).FontSize(13).FontWeight(600).TextColor(st.text).MarginStart(8).Grow(1).MinWidth(0).SingleLine()
					if editable > 1 && boardFlatButton(c, "clear-all", i18n.T("全部清除"), false, st).
						Tooltip(i18n.T("只清除未锁定节点的过期标记，保留生成结果")).Clicked() {
						b.clearAIStale(ids, o)
					}
					if editable > 0 && boardFlatButton(c, "rerun", fmt.Sprintf(i18n.T("重新生成 (%d)"), editable), false, st).
						Tooltip(i18n.T("重新运行上游已变更的过期节点")).Clicked() {
						b.ai.staleOpen = false
						b.RunAIStale(o)
					}
				})
				list := ui.Scroll(c.Key("stale-list")).WidthPercent(100).MaxHeight(listH).MinHeight(0).Gap(chrome.ChoiceGap)
				if float32(len(ids))*(aiStaleRowH+chrome.ChoiceGap)-chrome.ChoiceGap > listH {
					list.PaddingEnd(scrollbarGutter + chrome.ChoiceGap)
				}
				list.Children(func() {
					for _, id := range ids {
						b.aiStaleRow(c, o, st, id)
					}
				})
			})
		})
	})
}

func (b *Board) aiStaleRow(c *ui.Context, o BoardOptions, st boardChrome, id string) {
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	title := b.aiSourceName(e)
	row := ui.Row(c.Key(id)).WidthPercent(100).Height(aiStaleRowH).Shrink(0).Gap(4).PaddingEnd(8).Radius(6).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(st.hover)
	} else if b.Selected[id] {
		row.Background(st.activeBg)
	}
	row.Children(func() {
		locate := ui.ButtonBase(c.Key("locate")).Grow(1).MinWidth(0).HeightPercent(100).PaddingX(8).Gap(8).
			Justify(ui.Start).AlignItems(ui.Center).Focusable().Label(fmt.Sprintf(i18n.T("定位到「%s」"), title)).Tooltip(i18n.T("定位节点"))
		locate.Children(func() {
			aiItemBadge(c, aiRoleIcons[n.Role], aiRoleTone(n.Role), o.Theme.Dark)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tooltipIfTruncated(ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(st.text).SingleLine(), title)
				detail, _, _ := strings.Cut(strings.TrimSpace(n.Instruction), "\n")
				ui.Text(c, cmpOr(detail, cmpOr(n.Model, i18n.T(aiNodeRoleName(n))))).FontSize(11.5).TextColor(st.muted).SingleLine()
			})
		})
		if locate.Clicked() {
			b.ai.staleOpen = false
			b.RevealElement(id)
			b.RequestFocus = true
		}
		if e.Locked {
			ui.Text(c, i18n.T("已锁定")).FontSize(12).TextColor(st.muted).NoWrap()
		} else if boardFlatButton(c, "clear", i18n.T("清除"), false, st).Label(fmt.Sprintf(i18n.T("清除「%s」的过期标记"), title)).
			Tooltip(i18n.T("只清除过期标记，保留生成结果")).Clicked() {
			b.clearAIStale([]string{id}, o)
		}
	})
}

type aiBarItem struct {
	key, label, group, icon, kind string
	run                           func()
}

func aiItemBadge(c *ui.Context, icon, kind string, dark bool) {
	color := aiCategoryColor(kind, dark)
	ui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
		if svg := boardIcon(icon); svg != nil {
			ui.Icon(c, svg).FontSize(14).TextColor(color)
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
			b.ai.focusInstruction = ""
			if role == whiteboard.AIPrompt && id != "" && !b.aiPromptSmall(b.Scene.ElementByID(id)) {
				b.ai.focusInstruction = id
			}
			b.RequestFocus = b.ai.focusInstruction == ""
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

// aiBar is the left studio node catalog & canvas outline drawer (Figma Weave /
// FLORA pattern), docked beside the vertical left rail.
const aiNodeLibraryWidth = 344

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
	leftPos := float32(64)
	if b.lastRect.W > 0 && b.lastRect.W < 480 {
		leftPos = 12
	}
	panelW := min(float32(aiNodeLibraryWidth), max(1, b.lastRect.W-leftPos-12))
	panelMaxH := max(140, b.lastRect.H-82)
	panel := boardDockSurface(ui.Scroll(c.Key("board-ai-bar")).Absolute().Top(14).Left(leftPos).Width(panelW).MaxHeight(panelMaxH).Padding(12).Gap(6).AlignItems(ui.Stretch), st).Role(ui.RoleGroup).Label(i18n.T("AI 节点"))
	floatingBoardPanel(c, panel, b.lastRect, &b.ai.barPopup, func(drag func(string, func()), togglePin func()) {
		boardPanelHeader(c, st, i18n.T("AI 节点"), "", "", o.Theme.Dark, drag, b.ai.barPopup.pinned, togglePin, func() { b.ai.bar = false })
		ui.Row(c.Key("board-ai-bar-tabs")).WidthPercent(100).Padding(2, 0, 2, 0).Children(func() {
			listLabel := i18n.T("画布节点")
			if len(liveNodes) > 0 {
				listLabel = fmt.Sprintf(i18n.T("画布节点 (%d)"), len(liveNodes))
			}
			boardSegmented(c, "board-ai-bar-seg", &b.ai.barTab, []string{i18n.T("添加节点"), listLabel}, st)
		})
		if b.ai.barTab == 1 {
			ui.Box(c).Height(1).Margin(2, 0, 4, 0).Background(st.divider)
			b.aiCanvasNodeList(c, o, liveNodes, st)
			return
		}
		search := chrome.TextInput(c.Key("board-ai-search"), &b.ai.query).Placeholder(i18n.T("搜索节点")).Label(i18n.T("搜索节点")).WidthPercent(100)
		if b.ai.barFocus {
			search.Focus()
			b.ai.barFocus = false
		}
		// Concise top-level category filter pills (rolls fine subgroups under
		// short scannable tags so the filter bar stays compact in 1–2 rows).
		aiCatOf := func(group string) string {
			switch group {
			case "输入":
				return "输入"
			case "文本":
				return "文本"
			case "图像", "构图与尺寸", "图片处理":
				return "图像"
			case "3D":
				return "3D"
			case "ComfyUI 模型", "LoRA 流程（自动连线）":
				return "模型"
			case "视频":
				return "视频"
			case "音频":
				return "音频"
			default:
				return "模板"
			}
		}
		var cats []string
		for _, it := range items {
			cat := aiCatOf(it.group)
			if !slices.Contains(cats, cat) {
				cats = append(cats, cat)
			}
		}
		if b.aiBarGroup != "" && !slices.Contains(cats, b.aiBarGroup) {
			b.aiBarGroup = ""
		}
		ui.Row(c.Key("board-ai-cat-pills")).WidthPercent(100).Gap(4).Wrap().Padding(2, 0, 4, 0).Children(func() {
			allActive := b.aiBarGroup == ""
			allBtn := ui.ButtonBase(c.Key("cat-all")).Height(22).PaddingX(8).Radius(999).Center().Focusable().Label(i18n.T("全部"))
			allInk := st.muted
			if allActive {
				allBtn.Background(st.activeBg)
				allInk = st.activeInk
			} else if allBtn.Hovered() {
				allBtn.Background(st.hover)
				allInk = st.text
			}
			allBtn.Children(func() { ui.Text(c, i18n.T("全部")).FontSize(11).FontWeight(500).TextColor(allInk).NoWrap() })
			if allBtn.Clicked() {
				b.aiBarGroup = ""
			}
			for _, cat := range cats {
				active := b.aiBarGroup == cat
				lbl := i18n.T(cat)
				pill := ui.ButtonBase(c.Key("cat-" + cat)).Height(22).PaddingX(8).Radius(999).Center().Focusable().Label(lbl)
				ink := st.muted
				if active {
					pill.Background(st.activeBg)
					ink = st.activeInk
				} else if pill.Hovered() {
					pill.Background(st.hover)
					ink = st.text
				}
				pill.Children(func() { ui.Text(c, lbl).FontSize(11).FontWeight(500).TextColor(ink).NoWrap() })
				if pill.Clicked() {
					if active {
						b.aiBarGroup = ""
					} else {
						b.aiBarGroup = cat
					}
				}
			}
		})
		query := strings.ToLower(strings.TrimSpace(b.ai.query))
		type groupBucket struct {
			name  string
			items []aiBarItem
		}
		var buckets []groupBucket
		bucketIdx := map[string]int{}
		for _, it := range items {
			if query == "" && b.aiBarGroup != "" && aiCatOf(it.group) != b.aiBarGroup {
				continue
			}
			label := i18n.T(it.label)
			if query != "" && !strings.Contains(strings.ToLower(label+" "+i18n.T(it.group)+" "+descriptions[it.key]), query) {
				continue
			}
			idx, ok := bucketIdx[it.group]
			if !ok {
				idx = len(buckets)
				bucketIdx[it.group] = idx
				buckets = append(buckets, groupBucket{name: it.group})
			}
			buckets[idx].items = append(buckets[idx].items, it)
		}
		useGrid := panelW >= 260
		for _, bk := range buckets {
			ui.Row(c.Key("g-"+bk.name)).WidthPercent(100).Justify(ui.Start).Padding(8, 2, 4, 2).Children(func() {
				ui.Text(c, i18n.T(bk.name)).FontSize(11).FontWeight(600).TextColor(st.muted)
			})
			renderTile := func(it aiBarItem, grow bool) {
				label := i18n.T(it.label)
				reason := unavailable[it.key]
				desc := descriptions[it.key]
				tile := ui.ButtonBase(c.Key("board-ai-item-"+it.key)).Padding(7, 9).Gap(7).Justify(ui.Start).AlignItems(ui.Center).Radius(8).Background(st.controlBg).Focusable().Label(label).Disabled(reason != "").Description(reason)
				if grow {
					tile.Grow(1).MinWidth(0)
				} else {
					tile.WidthPercent(100)
				}
				if reason != "" {
					tile.Tooltip(reason)
				} else if desc != "" {
					tile.Tooltip(desc)
				}
				if reason == "" && tile.Hovered() {
					tile.Background(st.controlHover)
				}
				tile.Children(func() {
					aiItemBadge(c, it.icon, it.kind, o.Theme.Dark)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						textCol := st.text
						if reason != "" {
							textCol = st.muted.Alpha(0.65)
						}
						ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(textCol).WidthPercent(100).TextAlign(ui.Start).SingleLine()
						if reason != "" {
							ui.Text(c, reason).FontSize(10.5).TextColor(st.muted).WidthPercent(100).TextAlign(ui.Start).SingleLine()
						} else if desc != "" && !useGrid {
							ui.Text(c, desc).FontSize(10.5).TextColor(st.muted).WidthPercent(100).TextAlign(ui.Start).SingleLine()
						}
					})
				})
				if tile.Clicked() && reason == "" {
					it.run()
					if !b.ai.barPopup.pinned {
						b.ai.bar = false
					}
				}
			}
			if useGrid {
				for i := 0; i < len(bk.items); i += 2 {
					ui.Row(c.Key(fmt.Sprintf("g-%s-r-%d", bk.name, i))).WidthPercent(100).Gap(6).Children(func() {
						renderTile(bk.items[i], true)
						if i+1 < len(bk.items) {
							renderTile(bk.items[i+1], true)
						} else {
							ui.Box(c).Grow(1).MinWidth(0)
						}
					})
				}
			} else {
				for _, it := range bk.items {
					renderTile(it, false)
				}
			}
		}
		ui.Row(c.Key("board-ai-legend")).WidthPercent(100).Gap(12).Padding(8, 2, 2, 2).Justify(ui.Start).Children(func() {
			for _, source := range []struct{ label, connection string }{{"本地", "local"}, {"ComfyUI", "comfyui"}, {"供应商", "cloud"}} {
				ui.Row(c.Key(source.connection)).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(999).Background((BoardAIModel{Connection: source.connection}).sourceColor())
					ui.Text(c, i18n.T(source.label)).FontSize(11).TextColor(st.muted)
				})
			}
		})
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

func aiChoiceControl(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) string {
	return aiSelectControl(c, o, key, label, current, values, labels, disabled)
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
const (
	aiFieldHeight = 28
	aiFieldGap    = 8
)

// aiField lays out one field: the label over the control, or, in a window
// too short for that, the label beside it (compact).
func aiField(c *ui.Context, key, label string, control func(compact bool)) {
	_, height := c.Size()
	aiFieldLayout(c, key, label, height < 600, control)
}

func aiFieldLayout(c *ui.Context, key, label string, compact bool, control func(bool)) {
	t := c.Theme()
	if compact {
		ui.Row(c.Key(key)).WidthPercent(100).Gap(aiFieldGap).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T(label)).FontSize(13).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			control(true)
		})
		return
	}
	ui.Column(c.Key(key)).WidthPercent(100).Gap(aiFieldGap).Children(func() {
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
	s.settingsPreview = ui.Element{}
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
		s.settingsView = aiCommonView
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

func (b *Board) aiSettingsPreview(c *ui.Context, e *whiteboard.Element, n *whiteboard.AINode, dark bool, height float32) ui.Element {
	preview := ui.Box(c.Key("settings-media")).WidthPercent(100).Height(height).Grow(1).MinHeight(0).Radius(10).Clip()
	b.ai.settingsPreview = preview
	measured := preview.LayoutBounds()
	pal := aiNodePalette(n.Kind(), dark)
	preview.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W != measured.W || r.H != measured.H {
			c.After(0)
		}
		p.Clip(r, 10, func() { b.paintAIPreview(p, e, n, r, pal, 1) })
	})
	return preview
}

func (b *Board) aiSettingsContent(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode) {
	id := e.ID
	s := b.aiState()
	edit := func(fn func(*whiteboard.AINode)) { b.editAINode(o, id, fn) }
	switch n.Role {
	case whiteboard.AICompare, whiteboard.AIImageInput:
		_, height := c.Size()
		preview := b.aiSettingsPreview(c, e, n, o.Theme.Dark, min(780, height*.70))
		if n.Role == whiteboard.AICompare {
			b.aiCompareHandle(preview, e, n)
		}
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
		_, height := c.Size()
		area := b.aiPanelTextArea(c, "board-ai-text", &b.ai.buf.instruction, min(680, height*.6), o.Theme).Disabled(b.ReadOnly || e.Locked).Placeholder(i18n.T("输入提示词或文本")).Label(i18n.T("文字内容"))
		if s.focusInstruction == id {
			area.Focus()
			s.focusInstruction = ""
		}
		if area.Changed() {
			b.setAINodeText(o, id, b.ai.buf.instruction)
		}
	case whiteboard.AINote:
		aiPropSection(c, o, "引用笔记")
		if chrome.TextInput(c.Key("board-ai-note"), &b.ai.buf.note).Disabled(b.ReadOnly || e.Locked).Placeholder(i18n.T("文档名称")).WidthPercent(100).Changed() {
			edit(func(n *whiteboard.AINode) { n.Note = strings.Trim(strings.TrimSpace(b.ai.buf.note), "[]") })
		}
		if o.WikiSuggest != nil && strings.TrimSpace(b.ai.buf.note) != "" {
			for i, name := range o.WikiSuggest(strings.Trim(b.ai.buf.note, "[]")) {
				if i >= 5 {
					break
				}
				if chrome.Button(c.Key("sug-"+name), name).Disabled(b.ReadOnly || e.Locked).Clicked() {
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
		_, height := c.Size()
		if b.aiPanelTextArea(c, "board-ai-template", &b.ai.buf.template, min(480, height*.44), o.Theme).Label(i18n.T("拼接模板")).Disabled(b.ReadOnly || e.Locked).Changed() {
			b.setAINodeText(o, id, b.ai.buf.template)
		}
	}
	if aiHasInstructionEditor(n) {
		placeholder := i18n.T("输入指令或提示词")
		if n.Role == whiteboard.AICutout {
			placeholder = i18n.T("可选：指定对象或材质，如「左边的人」或「透明玻璃」")
		}
		linked := b.aiPromptSource(n)
		unsupported := !b.Scene.AIInputNode(n).AcceptsPrompt()
		st := boardChromeFor(o.Theme)
		ui.Row(c.Key("instruction-heading")).WidthPercent(100).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("指令")).FontSize(13).FontWeight(600).TextColor(st.text).Shrink(0)
			if linked != "" && !unsupported {
				ui.Icon(c, iconLink).FontSize(13).TextColor(st.muted).Shrink(0)
				source := fmt.Sprintf(i18n.T("已连接：%s"), linked)
				ui.Text(c, source).FontSize(12).TextColor(st.muted).SingleLine().Grow(1).MinWidth(0).Tooltip(source)
				if boardFlatIconButton(c, "disconnect-prompt", iconClose, 13, i18n.T("断开连接"), false, b.ReadOnly || e.Locked, st, 0).Clicked() {
					b.deleteAILink(aiLinkRef{id, "prompt"}, o)
				}
			}
		})
		_, height := c.Size()
		preferred := min(float32(480), height*.44)
		if n.Connection == "local-moss" || n.Connection == "comfyui-media" && n.Model == "ace15-turbo" {
			preferred = min(200, height*.2)
		}
		if unsupported {
			preferred = 72
		}
		b.aiInstructionField(c, o, id, n, "board-ai-instruction", i18n.T("指令"), placeholder, preferred, b.ReadOnly || e.Locked)
	}
}

// All prompt editors show the same input that will be used on the next run.
// Keep a linked source selectable without writing into either node.
func (b *Board) aiInstructionField(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, key, label, placeholder string, preferred float32, disabled bool) {
	s := b.aiState()
	linked := b.aiPromptSource(n)
	unsupported := !b.Scene.AIInputNode(n).AcceptsPrompt()
	value := &s.buf.instruction
	var sourceText string
	if unsupported {
		value, placeholder = &sourceText, i18n.T("此模型不支持提示词")
	} else if linked != "" {
		sourceText = b.aiLinkedText(n, "prompt")
		value, placeholder = &sourceText, fmt.Sprintf(i18n.T("已连接：%s"), linked)
	}
	area := b.aiPanelTextArea(c, key, value, preferred, o.Theme).Placeholder(placeholder).
		ReadOnly(linked != "").Disabled(unsupported || disabled).Label(label).Description(placeholder)
	if unsupported || linked != "" || disabled {
		return
	}
	if s.focusInstruction == id {
		area.Focus()
		s.focusInstruction = ""
	}
	if area.Changed() {
		b.setAINodeText(o, id, s.buf.instruction)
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

func (b *Board) aiParamsFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	o.aiFieldWidth, _ = c.Size()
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
	if v, changed := aiSwitchRow(c, o.Theme, "auto-spread", "完成后自动铺开到白板", n.Params.AutoSpread, b.ReadOnly || b.Scene.ElementByID(id).Locked); changed {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.AutoSpread = v })
	}
}

func (b *Board) aiMainParamsFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	n = b.Scene.AIInputNode(n)
	disabled := b.ReadOnly || b.Scene.ElementByID(id).Locked
	if n.Role == whiteboard.AI3D {
		b.ai3DFields(c, o, id, n, disabled, false)
		return
	}
	if n.Role == whiteboard.AIThree3D {
		b.aiThreeFields(c, o, id, n, disabled, false)
		return
	}
	if n.Role == whiteboard.AISculta3D {
		b.aiScultaFields(c, o, id, n, disabled, false, false)
		return
	}
	if n.Role == whiteboard.AIBob3D {
		b.aiBobFields(c, o, id, n, disabled, false)
		return
	}
	if n.Role == whiteboard.AIRetopo {
		b.aiRemeshFields(c, o, id, n, disabled, false)
		return
	}
	if n.Connection == "local-moss" {
		b.aiMossFields(c, o, id, n, false, disabled)
		return
	}
	if n.Connection == "comfyui-svg" {
		b.aiSVGFields(c, o, id, n, disabled)
		return
	}
	if n.Connection == "comfyui-media" {
		aiPropSection(c, o, "生成参数")
		b.aiLocalMediaFields(c, o, id, n, false, disabled)
		return
	}
	set := func(fn func(*whiteboard.AIParams)) {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params) })
	}
	p := n.Params
	choice := func(key, label, current string, values, labels []string) string {
		return aiChoiceControl(c, o, key, label, current, values, labels, disabled)
	}
	if n.Params.LoRAStrength != nil {
		ui.Row(c.Key("lora-strength-prop")).Height(28).Gap(8).AlignItems(ui.Center).Children(func() { b.aiLoRAStrength(c, o, id, n, disabled) })
		trigger := "true"
		if p.LoRAAutoTrigger != nil && !*p.LoRAAutoTrigger {
			trigger = "false"
		}
		if v := aiChoiceControl(c, o, "lora-trigger", "自动添加 LoRA 触发词", trigger, []string{"true", "false"}, translated("开启", "关闭"), disabled); v != trigger {
			value := v == "true"
			set(func(p *whiteboard.AIParams) { p.LoRAAutoTrigger = &value })
		}

	}
	switch n.Role {
	case whiteboard.AILayers:
		b.aiLayerFields(c, o, id, n, disabled)
		return
	case whiteboard.AIEnhance:
		return
	case whiteboard.AIText:
		b.aiPresetRow(c, o, id, disabled || b.aiPromptSource(n) != "")
		aiPropDivider(c, o)
		aiPropSection(c, o, "输出方式")
		if v := choice("write", "结果写到", p.Write, []string{"", "replace", "note"}, translated("仅节点内", "改写第一个文字输入", "节点旁新建便签")); v != p.Write {
			set(func(p *whiteboard.AIParams) { p.Write = v })
		}
	case whiteboard.AIPromptRefine:
		aiPropSection(c, o, "提示词优化")
		mode := cmpOr(p.RefineMode, "image-prompt")
		if v := choice("refine", "优化方向", mode, []string{"image-prompt", "video-prompt", "img2prompt", "en-prompt", "detail"}, translated("绘图提示词", "视频提示词", "图生提示词", "中译英提示词", "细节强化")); v != mode {
			set(func(p *whiteboard.AIParams) { p.RefineMode = v })
		}
	case whiteboard.AIOutpaint:
		aiPropSection(c, o, "扩图参数")
		dir := cmpOr(p.OutpaintDirection, "all")
		if v := choice("outpaint-dir", "扩展方向", dir, []string{"all", "horizontal", "vertical", "left", "right", "up", "down"}, translated("四周扩展", "左右扩展", "上下扩展", "向左扩展", "向右扩展", "向上扩展", "向下扩展")); v != dir {
			set(func(p *whiteboard.AIParams) { p.OutpaintDirection = v })
		}
		pct := p.OutpaintRatio
		if pct <= 0 {
			pct = 25
		}
		if v := choice("outpaint-pct", "扩展幅度", strconv.Itoa(pct), []string{"15", "25", "40", "60"}, []string{"15%", "25%", "40%", "60%"}); v != strconv.Itoa(pct) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.OutpaintRatio = k })
		}
	case whiteboard.AIReframe:
		aiPropSection(c, o, "改比例设置")
		mode := cmpOr(p.ReframeMode, "ai")
		if v := choice("reframe-mode", "改比例方式", mode, []string{"ai", "crop", "pad", "blur-pad"}, translated("AI 扩画", "居中裁切", "白边填充", "模糊填充")); v != mode {
			set(func(p *whiteboard.AIParams) { p.ReframeMode = v })
		}
		ratio := cmpOr(p.AspectRatio, "16:9")
		if v := choice("reframe-ratio", "目标比例", ratio, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}); v != ratio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	case whiteboard.AICrop:
		aiPropSection(c, o, "裁剪设置")
		if v := choice("crop-ratio", "裁剪比例", p.AspectRatio, []string{"", "1:1", "16:9", "9:16", "4:3", "3:4"}, []string{i18n.T("自由"), "1:1", "16:9", "9:16", "4:3", "3:4"}); v != p.AspectRatio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
		anchor := cmpOr(p.CropAnchor, "center")
		if v := choice("crop-anchor", "对齐", anchor, []string{"center", "top", "bottom", "left", "right"}, translated("居中", "靠上", "靠下", "靠左", "靠右")); v != anchor {
			set(func(p *whiteboard.AIParams) { p.CropAnchor = v })
		}
		if v := choice("crop-inset", "裁边", strconv.Itoa(p.CropInset), []string{"0", "5", "10", "15", "20", "30"}, []string{"0%", "5%", "10%", "15%", "20%", "30%"}); v != strconv.Itoa(p.CropInset) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.CropInset = k })
		}
	case whiteboard.AIResize:
		aiPropSection(c, o, "尺寸设置")
		sz := cmpOr(p.Size, "1024")
		if v := choice("resize-size", "目标尺寸", sz, []string{"512", "768", "1024", "1536", "2048", "1280x720", "720x1280", "1920x1080"}, []string{"512", "768", "1024", "1536", "2048", "1280×720", "720×1280", "1920×1080"}); v != sz {
			set(func(p *whiteboard.AIParams) { p.Size = v })
		}
		mode := cmpOr(p.ResizeMode, "long-edge")
		if v := choice("resize-mode", "缩放方式", mode, []string{"long-edge", "fit", "cover"}, translated("按长边", "等比适配", "居中裁满")); v != mode {
			set(func(p *whiteboard.AIParams) { p.ResizeMode = v })
		}
	case whiteboard.AIAdjust:
		aiPropSection(c, o, "调色与滤镜")
		if v := choice("filter", "滤镜", p.FilterPreset, []string{"", "bw", "warm", "cool", "film", "invert", "blur"}, translated("原图", "黑白", "暖色调", "冷色调", "胶片", "反色", "柔焦模糊")); v != p.FilterPreset {
			set(func(p *whiteboard.AIParams) { p.FilterPreset = v })
		}
		if v := choice("bright", "亮度", strconv.Itoa(p.Brightness), []string{"-40", "-20", "0", "20", "40"}, []string{"-40", "-20", "0", "+20", "+40"}); v != strconv.Itoa(p.Brightness) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Brightness = k })
		}
		if v := choice("contrast", "对比度", strconv.Itoa(p.Contrast), []string{"-40", "-20", "0", "20", "40"}, []string{"-40", "-20", "0", "+20", "+40"}); v != strconv.Itoa(p.Contrast) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Contrast = k })
		}
		if v := choice("saturation", "饱和度", strconv.Itoa(p.Saturation), []string{"-100", "-50", "0", "25", "50"}, []string{"-100", "-50", "0", "+25", "+50"}); v != strconv.Itoa(p.Saturation) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Saturation = k })
		}
	case whiteboard.AIComposite:
		aiPropSection(c, o, "合成设置")
		layout := cmpOr(p.CompositeLayout, "horizontal")
		if v := choice("comp-layout", "排布方式", layout, []string{"horizontal", "vertical", "grid", "overlay"}, translated("横向拼接", "纵向拼接", "网格拼图", "图层叠加")); v != layout {
			set(func(p *whiteboard.AIParams) { p.CompositeLayout = v })
		}
		if v := choice("comp-gap", "间距", strconv.Itoa(p.CompositeGap), []string{"0", "8", "16", "24"}, []string{"0 px", "8 px", "16 px", "24 px"}); v != strconv.Itoa(p.CompositeGap) {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.CompositeGap = k })
		}
		if v := choice("comp-bg", "背景", p.CompositeBg, []string{"", "white", "black"}, translated("透明", "白色", "黑色")); v != p.CompositeBg {
			set(func(p *whiteboard.AIParams) { p.CompositeBg = v })
		}
	case whiteboard.AIImage:
		aiPropSection(c, o, "生成参数")
		b.aiImageFields(c, o, id, n, o.aiFieldWidth, disabled)
	case whiteboard.AIUpscale:
		aiPropSection(c, o, "放大设置")
		scale := strconv.Itoa(aiUpscaleFactor(p.Scale))
		if v := choice("upscale", "放大倍数", scale, []string{"2", "4"}, []string{"2×", "4×"}); v != scale {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Scale = k })
		}
	case whiteboard.AICompare:
		aiPropSection(c, o, "对比设置")
		mode := b.aiCompareMode(b.Scene.ElementByID(id), n)
		if v := choice("cmp-mode", "对比模式", mode, compareModeValues, translated(compareModeLabels...)); v != mode {
			b.setCompareMode(o, b.Scene.ElementByID(id), v)
		}
		bg := b.aiCompareBg(b.Scene.ElementByID(id), n)
		if v := choice("cmp-bg", "对比背景", bg, compareBgValues, translated(compareBgLabels...)); v != bg {
			b.setCompareBg(o, b.Scene.ElementByID(id), v)
		}
		if !disabled && chrome.Button(c.Key("cmp-swap"), i18n.T("交换图片 A 与图片 B")).Clicked() {
			b.swapCompareInputs(o, b.Scene.ElementByID(id))
		}
	case whiteboard.AIVideo:
		aiPropSection(c, o, "生成参数")
		secs := strconv.Itoa(p.Seconds)
		if v := choice("seconds", "时长", secs, []string{"0", "4", "5", "8", "10", "12"}, translated("服务默认", "4 秒", "5 秒", "8 秒", "10 秒", "12 秒")); v != secs {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Seconds = k })
		}

		if v := choice("vsize", "分辨率", p.Size, []string{"", "1280x720", "720x1280", "1792x1024", "1024x1792"}, translated("服务默认", "1280×720 横向", "720×1280 竖向", "1792×1024 横向高清", "1024×1792 竖向高清")); v != p.Size {
			set(func(p *whiteboard.AIParams) { p.Size = v })
		}
		if v := choice("vaspect", "画幅比例（Veo）", p.AspectRatio, []string{"", "16:9", "9:16"}, []string{i18n.T("服务默认"), "16:9", "9:16"}); v != p.AspectRatio {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	default:
		return
	}
}

func aiHasExtraParams(n *whiteboard.AINode) bool {
	switch n.Role {
	case whiteboard.AIImage, whiteboard.AIVideo, whiteboard.AIOutpaint, whiteboard.AIUpscale:
	case whiteboard.AIReframe:
		if n.Params.ReframeMode != "" && n.Params.ReframeMode != "ai" {
			return false
		}
	default:
		return false
	}
	return !strings.HasPrefix(n.Connection, "comfyui") && !strings.HasPrefix(n.Connection, "local")
}

// Services accept their own JSON options in addition to the visible fields.
func (b *Board) aiExtraParams(c *ui.Context, o BoardOptions, id string, disabled bool) {
	ui.Column(c.Key("extra-options")).WidthPercent(100).MinHeight(0).Grow(1).Gap(8).Children(func() {
		title := i18n.T("附加参数（JSON，可选）")
		ui.Text(c, title).FontSize(13).TextColor(o.Theme.TextMuted)
		_, height := c.Size()
		h := min(float32(620), height*.56)
		if b.aiPanelTextArea(c, "board-ai-extra", &b.ai.buf.extra, h, o.Theme).Label(title).Placeholder(`{"style": "vivid"}`).Disabled(disabled).Changed() {
			raw := strings.TrimSpace(b.ai.buf.extra)
			var extra map[string]any
			b.ai.extraErr = ""
			if raw != "" {
				if err := json.Unmarshal([]byte(raw), &extra); err != nil {
					b.ai.extraErr = i18n.T("不是有效的 JSON 对象")
				}
			}
			if b.ai.extraErr == "" {
				b.editAINode(o, id, func(n *whiteboard.AINode) { n.Params.Extra = extra })
			}
		}
		if b.ai.extraErr != "" {
			ui.Text(c, b.ai.extraErr).FontSize(12).TextColor(o.Theme.Danger)
		}
	})
}

func (b *Board) aiPresetRow(c *ui.Context, o BoardOptions, id string, disabled bool) {
	aiPropSection(c, o, "常用指令")
	ui.Row(c.Key("board-ai-presets")).Gap(8).Wrap().Children(func() {
		for _, preset := range aiTextPresets {
			chip := ui.ButtonBase(c.Key("preset-" + preset.label)).Height(28).PaddingX(12).Center().Radius(999).Background(o.Theme.Surface).Focusable().Disabled(disabled).Label(i18n.T(preset.label))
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
		st := boardChromeFor(o.Theme)
		if boardFlatButton(c, "force", i18n.T("强制重新运行"), false, st).Height(aiFieldHeight).Clicked() {
			b.RunAI([]string{id}, false, true, o)
		}
		if boardFlatButton(c, "run-up", i18n.T("连同上游运行"), false, st).Height(aiFieldHeight).Clicked() {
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

// Use the same result order and permissions in the toolbar and in settings.
// The toolbar lives in screen coordinates, independent of the canvas zoom.
func (b *Board) aiResultNavigation(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, current int, counter bool) {
	total := len(n.Outputs)
	if total < 2 {
		return
	}
	blocked := (b.ReadOnly || e.Locked) && !n.ImageHistory()
	st := boardChromeFor(o.Theme)
	selectResult := func(index int) {
		if n.ImageHistory() {
			b.aiSelectImage(o, e, n, index)
		} else if !blocked {
			b.updateAINode(o, e.ID, func(node *whiteboard.AINode) { node.Current = index })
		}
	}
	if boardFlatIconButton(c, "result-prev", iconChevronLeft, 16, i18n.T("上一个结果"), false, blocked || current == 0, st, 0).Shrink(0).Clicked() {
		selectResult(current - 1)
	}
	if counter {
		width := float32(14 + 16*len(strconv.Itoa(total)))
		ui.Text(c, fmt.Sprintf("%d/%d", current+1, total)).Width(width).TextAlign(ui.Center).FontSize(12).FontFeatures("tnum").TextColor(st.muted).SingleLine()
	}
	if boardFlatIconButton(c, "result-next", iconChevronRight, 16, i18n.T("下一个结果"), false, blocked || current == total-1, st, 0).Shrink(0).Clicked() {
		selectResult(current + 1)
	}
}

func (b *Board) aiOutputActions(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode) {
	if n.Role == whiteboard.AIImageInput {
		b.aiImageInputButtons(c, o, id)
		return
	}
	out := n.Output()
	if out == nil {
		return
	}
	e := b.Scene.ElementByID(id)
	disabled := b.ReadOnly || e.Locked
	st := boardChromeFor(o.Theme)
	current := max(0, min(n.Current, len(n.Outputs)-1))
	if n.ImageHistory() {
		current = b.aiHistoryCurrent(e, n)
		out = &n.Outputs[current]
	}
	title := fmt.Sprintf(i18n.T("结果 %d/%d"), current+1, len(n.Outputs))
	if out.Kind == "image" && out.Prompt != "" {
		title = fmt.Sprintf(i18n.T("结果提示词 %d/%d"), current+1, len(n.Outputs))
	}
	ui.Row(c.Key("result-header")).WidthPercent(100).Height(26).AlignItems(ui.Center).Gap(2).Children(func() {
		heading := ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(st.text).SingleLine().Grow(1).MinWidth(0)
		tooltipIfTruncated(heading, title)
		b.aiResultNavigation(c, o, e, n, current, false)
		if out.Kind == "text" && boardFlatIconButton(c, "copy", iconCopy, 14, i18n.T("复制文字"), false, false, st, 0).Clicked() {
			b.services.WriteClipboard(out.Text)
		}
		if out.Kind == "image" && o.AI.OpenImage != nil && boardFlatIconButton(c, "view-node-image", iconImage, 15, i18n.T("查看图片"), false, false, st, 0).Clicked() {
			b.OpenAIImage(id, false, o)
		}
		if (out.Kind == "image" || out.Kind == "text") && boardFlatIconButton(c, "place", boardIcon("sticky-note"), 15, i18n.T("放到白板"), false, disabled, st, 0).Clicked() {
			b.placeAIOutput(id, o)
		}
		if out.Kind == "image" {
			b.aiResultImageMenu(c, o, e, n, out)
		}
		if boardFlatIconButton(c, "remove", iconTrash, 14, i18n.T("移除此结果"), false, disabled, st, 0).Tooltip(i18n.T("只从节点移除，文件保留在附件中")).Clicked() {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.RemoveOutput(current) })
		}
	})
	content, label := out.Prompt, i18n.T("服务改写的提示词：")
	if out.Kind == "text" {
		content, label = out.Text, i18n.T("文字内容")
	}
	_, height := c.Size()
	readingH := min(float32(440), height*.4)
	if content != "" {
		b.aiPanelTextArea(c, "output-prompt", &content, readingH, o.Theme).ReadOnly(true).Label(label)
	} else if out.Kind == "image" {
		b.aiSettingsPreview(c, e, n, st.dark, readingH)
	}
	if out.Kind == "text" || out.Kind == "image" {
		return
	}
	ui.Row(c.Key("board-ai-out")).Gap(8).Wrap().Children(func() {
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
		if out.Kind == "audio" && out.Path != "" && o.AI.OpenFile != nil && chrome.Button(c.Key("play-audio"), i18n.T("播放音频")).Clicked() {
			o.AI.OpenFile(out.Path)
		}
		if out.Path != "" && o.AI.OpenFile != nil && chrome.Button(c.Key("open"), i18n.T("打开文件")).Clicked() {
			o.AI.OpenFile(out.Path)
		}
	})
}

func (b *Board) chooseAIModel(o BoardOptions, id string, n *whiteboard.AINode, model BoardAIModel) {
	if model.NeedsDownload || model.Unavailable != "" {
		return
	}
	var previous BoardAIModel
	if n.Role == whiteboard.AIImage {
		previous, _ = aiImageModelSpec(o, n)
	}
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
			if b.ai.edit == id {
				b.ai.buf.instruction = node.Instruction
			}
		}
		if node.Role == whiteboard.AIImage {
			resetImageOptions(&node.Params, previous, model)
		}
	})
	if o.AI.Remember != nil {
		o.AI.Remember(n.Role, model)
	}
}

func (b *Board) aiInlineModelSelect(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	b.aiModelSelectScaled(c, o, id, n, "inline-model-"+id, disabled, 26, max(float32(b.Zoom), 0.01))
}

// Share the top row when a node reaches the status area. The two surfaces
// then lay out together, even on the first frame of a new run.
func (b *Board) aiNodeOverlay(c *ui.Context, o BoardOptions) {
	e, n := b.selectedAINode()
	var anchor ui.Rect
	if e != nil {
		anchor.X, anchor.Y, anchor.W, anchor.H = b.canvasRect(e.X, e.Y, e.W, e.H)
		if b.ai.expandedPrompt == e.ID {
			anchor = b.ai.promptRect
		}
	}
	width := b.lastRect.W
	if width <= 0 {
		width, _ = c.Size()
	}
	st := boardChromeFor(o.Theme)
	share := false
	space := max(0, width-boardNodeSideClearance-12)
	if o.AI != nil && !o.ImageAnnotation {
		pillH := b.aiRunPillHeight()
		share = pillH > 0 && e != nil && anchor.Y < pillH+72 && anchor.Y+anchor.H >= 0 && anchor.X < width && anchor.X+anchor.W >= 0
		row := ui.Row(c.Key("board-top-row")).Absolute().Top(14).Left(boardNodeSideClearance).Right(12).Gap(10).AlignItems(ui.Start).Justify(ui.End).PassThrough()
		if share {
			row.Justify(ui.SpaceBetween)
		}
		row.Children(func() {
			statusWidth := space
			if share {
				// Leave space for navigation, two image actions, settings and more.
				statusWidth = min(400, max(36, space-280))
				bar := boardSurface(ui.Row(c.Key("board-ai-node-bar")).Padding(4, 6).Gap(4).AlignItems(ui.Center).Shrink(0), st).Role(ui.RoleToolbar).Label(i18n.T("节点操作"))
				bar.Children(func() { b.aiNodeActions(c, o, e, n, space-statusWidth-10) })
			}
			// On short canvases an expanded list would cover the node's
			// header. Opening the details restores the individual run rows.
			short := b.lastRect.H < 600 && anchor.Y < pillH+22 && !b.ai.runDrawerOpen
			b.aiRunStatusPill(c, o, statusWidth, share && short)
		})
	}
	if e != nil && !share {
		b.selectionToolbar(c, "board-ai-node-bar", i18n.T("节点操作"), anchor, st).Children(func() {
			b.aiNodeActions(c, o, e, n, space)
		})
	}
}

func (b *Board) aiNodeActions(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, available float32) {
	s := b.aiState()
	out := n.Output()
	st := boardChromeFor(o.Theme)
	hasImage := n.Role == whiteboard.AIImageInput || (out != nil && out.Kind == "image")
	annotateDisabled := b.ReadOnly || e.Locked || b.AIRunning()
	compact := available < 440 || len(n.Outputs) > 1 && available < 600
	icons := available < 400
	canBranch := !b.ReadOnly && !e.Locked && n.Role != whiteboard.AIImageInput && n.Role != whiteboard.AI3DInput
	canSpread := out != nil && out.Kind == "image" && !b.ReadOnly && len(n.BatchImages()) > 1
	limited := available < 268 && len(n.Outputs) > 1
	action := func(key, short, name string, icon *ui.SVG, active, disabled bool) ui.Element {
		if icons {
			return boardFlatIconButton(c, key, icon, 15, name, active, disabled, st, 0)
		}
		btn := boardFlatButton(c, key, short, active, st).Label(name).Disabled(disabled)
		if short != name {
			btn.Tooltip(name)
		}
		return btn
	}
	if len(n.Outputs) > 1 {
		current := max(0, min(n.Current, len(n.Outputs)-1))
		if n.ImageHistory() {
			current = b.aiHistoryCurrent(e, n)
		}
		b.aiResultNavigation(c, o, e, n, current, available >= 210)
		if !icons {
			boardToolbarDivider(c, "node-bar-results", st)
		}
	}
	if !b.ReadOnly && aiRunnableRole(n.Role) && !b.AINodeRunning(e.ID) {
		if n.Checkpoint.HasProgress() && !e.Locked {
			if action("board-ai-resume", i18n.T("继续生成"), i18n.T("继续生成"), iconPlay, true, false).Tooltip(i18n.T("从上次中断处继续，不重新开始")).Clicked() {
				b.ResumeAI(e.ID, o)
			}
		}
		if _, failed := b.aiStatus(e, n); failed && !e.Locked {
			if action("board-ai-retry", i18n.T("重试"), i18n.T("重试"), iconRefreshCW, false, false).Clicked() {
				b.RunAI([]string{e.ID}, false, true, o)
			}
		}
	}
	// Primary contextual media / output actions (clear concise chips & icons).
	if hasImage && o.AI != nil {
		if o.AI.OpenImage != nil {
			if action("view-node-image", i18n.T("查看"), i18n.T("查看图片"), iconBoardView, false, false).Clicked() {
				b.OpenAIImage(e.ID, false, o)
			}
			if !limited && action("annotate-node-image", i18n.T("标注"), i18n.T("标注图片"), iconPencil, false, annotateDisabled).Clicked() {
				b.OpenAIImage(e.ID, true, o)
			}
		}
		if rel := b.DisplayedAIImage(e.ID); !compact && rel != "" && o.AI.SaveImage != nil {
			if boardFlatIconButton(c, "save-image-as", boardIcon("duplicate"), 14, i18n.T("图片另存为"), false, false, st, 0).Tooltip(i18n.T("另存当前历史图片")).Clicked() {
				o.AI.SaveImage(rel)
			}
		}
		if !b.ReadOnly && !compact {
			if boardFlatIconButton(c, "board-ai-use-ref", boardIcon("image"), 14, i18n.T("设为参考图"), false, false, st, 0).Clicked() {
				b.aiUseAsReference(e.ID, o)
			}
		}
		if canSpread && !compact {
			if boardFlatButton(c, "board-ai-spread", i18n.T("全部铺开"), false, st).Height(26).Tooltip(i18n.T("把本次生成的全部图片放到白板并组合")).Clicked() {
				b.spreadAIBatch(e.ID, o)
			}
		}
	}
	if n.Role == whiteboard.AI3DInput && !b.ReadOnly && !e.Locked && o.AI != nil && o.AI.Replace3D != nil {
		label := i18n.T("更换 3D 模型")
		if out == nil {
			label = i18n.T("选择 3D 模型")
		}
		if action("board-3d-replace", label, label, iconRefreshCW, false, b.AIRunning()).Clicked() {
			o.AI.Replace3D(e.ID)
		}
	}
	if out != nil && out.Kind == "3d" && o.AI != nil {
		if o.AI.Open3D != nil && model3d.Previewable(out.Path) && action("board-3d-preview", i18n.T("预览 3D"), i18n.T("预览 3D"), iconBoardView, false, false).Clicked() {
			o.AI.Open3D(out.Path)
		}
		if !compact && strings.TrimSpace(n.ModelScript()) != "" && n.Role != whiteboard.AISculta3D && o.AI.SaveModelScript != nil && boardFlatButton(c, "board-bob-script", i18n.T("导出脚本"), false, st).Height(26).Clicked() {
			o.AI.SaveModelScript(cmpOr(n.Title, "model")+n.ModelScriptExt(), n.ModelScript())
		}
	}
	if out != nil && (out.Kind == "text" || out.Kind == "image") {
		if out.Kind == "text" {
			if boardFlatIconButton(c, "board-ai-copy", boardIcon("duplicate"), 14, i18n.T("复制文字"), false, false, st, 0).Clicked() {
				b.services.WriteClipboard(out.Text)
			}
		}
		if !b.ReadOnly && !compact {
			if boardFlatIconButton(c, "board-ai-place", boardIcon("sticky-note"), 14, i18n.T("放到白板"), false, false, st, 0).Clicked() {
				b.placeAIOutput(e.ID, o)
			}
		}
	}
	if canBranch && !compact {
		if boardFlatIconButton(c, "board-ai-branch", boardIcon("arrow"), 14, i18n.T("创建分支"), false, false, st, 0).Tooltip(i18n.T("复制当前节点并保留上游连线，方便 A/B 调试")).Clicked() {
			b.BranchAINode(e.ID, o)
		}
	}
	if !icons && (hasImage || canBranch && !compact || out != nil && (out.Kind == "text" || out.Kind == "3d")) {
		boardToolbarDivider(c, "node-bar-sep-settings", st)
	}
	if s.edit != "" && s.edit != e.ID && !s.settingsPopup.pinned {
		s.panel = false
	}
	// Apply the click before painting the toggle and the popup in this frame.
	settingsButton := ui.ButtonBase(c.Key("board-ai-settings"))
	if settingsButton.Clicked() {
		s.settingsView = aiCommonView
		s.parameterPage = 0
		s.panel = !s.panel
	}
	var settingsIcon *ui.SVG
	if icons {
		settingsIcon = iconBoardSettings
	}
	boardFlatControl(c, settingsButton, i18n.T("全部设置"), settingsIcon, 15, s.panel, false, st, 0)
	// Secondary actions neatly grouped inside the trailing overflow menu.
	moreBtn := boardFlatIconButton(c, "board-ai-node-more", boardIcon("dots"), 14, i18n.T("更多操作"), false, false, st, 0)
	chrome.Menu(c, moreBtn, func(m *ui.Menu) {
		if compact && !b.ReadOnly {
			if canBranch && m.Item(i18n.T("创建分支")).Chosen() {
				b.BranchAINode(e.ID, o)
			}
			if hasImage && m.Item(i18n.T("设为参考图")).Chosen() {
				b.aiUseAsReference(e.ID, o)
			}
			if canSpread && m.Item(i18n.T("全部铺开")).Chosen() {
				b.spreadAIBatch(e.ID, o)
			}
			if out != nil && (out.Kind == "image" || out.Kind == "text") && m.Item(i18n.T("放到白板")).Chosen() {
				b.placeAIOutput(e.ID, o)
			}
		}
		if !b.ReadOnly && aiRunnableRole(n.Role) && !b.AINodeRunning(e.ID) {
			if m.Item(i18n.T("连同上游运行")).Chosen() {
				b.RunAI([]string{e.ID}, true, false, o)
			}
			if len(b.Scene.AIDownstream([]string{e.ID})) > 0 && m.Item(i18n.T("运行及下游")).Chosen() {
				b.RunAIDownstream(e.ID, false, o)
			}
		}
		if hasImage && o.AI != nil {
			if limited && o.AI.OpenImage != nil && m.Item(i18n.T("标注图片")).Disabled(annotateDisabled).Chosen() {
				b.OpenAIImage(e.ID, true, o)
			}
			if n.Role == whiteboard.AIImageInput && o.AI.ReplaceImage != nil && m.Item(i18n.T("更换图片")).Disabled(annotateDisabled).Chosen() {
				o.AI.ReplaceImage(e.ID)
			}
			if b.canConvertNodeToImage(e, o) && m.Item(i18n.T("转为图片")).Chosen() {
				b.convertNodeToImage(e.ID, o)
			}
			if rel := b.DisplayedAIImage(e.ID); rel != "" && o.AI.SaveImage != nil && m.Item(i18n.T("图片另存为")).Chosen() {
				o.AI.SaveImage(rel)
			}
		}
		if out != nil && out.Kind == "3d" && o.AI != nil {
			if o.AI.Save3D != nil && m.Item(i18n.T("导出 3D 文件")).Chosen() {
				o.AI.Save3D(out.Path)
			}
			if strings.TrimSpace(n.ModelScript()) != "" && n.Role != whiteboard.AISculta3D && o.AI.SaveModelScript != nil && m.Item(i18n.T("导出脚本")).Chosen() {
				o.AI.SaveModelScript(cmpOr(n.Title, "model")+n.ModelScriptExt(), n.ModelScript())
			}
		}
		if out != nil && out.Kind == "cad" && o.AI != nil && o.AI.Save3D != nil && m.Item(i18n.T("导出 CAD 文件")).Chosen() {
			o.AI.Save3D(out.Path)
		}
		if !b.ReadOnly && !e.Locked {
			m.Separator()
			if m.Item(i18n.T("复制图形")).Chosen() {
				b.RunAction("duplicate", o)
			}
			if m.Item(i18n.T("删除")).Chosen() {
				b.RunAction("delete", o)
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
				b.ai.focusInstruction = b.AIFromSelection(a.role, o)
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
				b.ai.focusInstruction = b.aiFromSelectionAt(a.role, b.menuAt, o)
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
	if stale := b.editableAIStaleIDs(); len(stale) > 0 && m.Item(fmt.Sprintf(i18n.T("重新生成过期节点 (%d)"), len(stale))).Chosen() {
		b.RunAIStale(o)
	}
	if m.Item(i18n.T("运行全部 AI 节点")).Chosen() {
		b.RunAI(nil, false, false, o)
	}
	if m.Item(i18n.T("AI 节点栏")).Chosen() {
		b.ai.bar = true
	}
}
