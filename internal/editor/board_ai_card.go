package editor

import (
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

// A card reads top to bottom as a ComfyUI node: title bar, slot rows
// (inputs on the left, the output on the right), the node's own controls,
// its result, and a status line. The controls are real widgets laid out in
// card units and scaled with the board, so they never vanish or jump while
// the board pans, zooms or a selection box is dragged.

// aiInlineMinZoom is the zoom below which cards are drawn without widgets.
const aiInlineMinZoom = 0.3

func (b *Board) aiInlineActive() bool {
	return b.options.AI != nil && b.Zoom >= aiInlineMinZoom
}

func (b *Board) aiPromptExpanded(e *whiteboard.Element, n *whiteboard.AINode) bool {
	if e == nil || n == nil || n.Role != whiteboard.AIPrompt || b.Zoom >= 0.85 {
		return false
	}
	s := b.aiState()
	disabled := e.Locked || b.ReadOnly
	return s.inlineFocused == e.ID || (b.Selected[e.ID] && len(b.Selected) == 1 && !disabled)
}

func (b *Board) aiPromptExpandedRect(e *whiteboard.Element, n *whiteboard.AINode) ui.Rect {
	x, y, w, h := b.canvasRect(e.X, e.Y, e.W, e.H)
	ew := max(w, float32(296))
	eh := max(h, float32(172))
	if size, ok := b.aiState().promptSizes[e.ID]; ok {
		ew, eh = size.X, size.Y
	}
	if b.lastRect.W > 24 {
		ew = min(ew, b.lastRect.W-16)
	}
	if b.lastRect.H > 24 {
		eh = min(eh, b.lastRect.H-16)
	}
	ex, ey := x, y
	if b.lastRect.W > 0 {
		ex = min(max(float32(8), ex), max(float32(8), b.lastRect.W-ew-8))
	}
	if b.lastRect.H > 0 {
		ey = min(max(float32(8), ey), max(float32(8), b.lastRect.H-eh-8))
	}
	return ui.Rect{X: ex, Y: ey, W: ew, H: eh}
}

// aiSlotLabel is a slot's name in the interface.
func aiSlotLabel(sl whiteboard.AISlot) string {
	if sl.Number > 0 {
		return fmt.Sprintf("%s %d", i18n.T(sl.Label), sl.Number)
	}
	return i18n.T(sl.Label)
}

// aiSourceName names an element that feeds a node.
func (b *Board) aiSourceName(e *whiteboard.Element) string {
	if e == nil {
		return ""
	}
	if n := b.aiNode(e); n != nil {
		return cmpOr(n.Title, i18n.T(aiNodeRoleName(n)))
	}
	switch {
	case e.Kind == whiteboard.KindImage:
		return i18n.T("图片")
	case e.IsFrame():
		return cmpOr(e.Name, i18n.T("画框"))
	}
	text := strings.Join(strings.Fields(b.Scene.ElementText(e)), " ")
	if text == "" {
		if note := whiteboard.WikiTarget(e.Link); note != "" {
			return "[[" + note + "]]"
		}
		return i18n.T("文字")
	}
	if r := []rune(text); len(r) > 24 {
		text = string(r[:24]) + "…"
	}
	return text
}

// aiPromptSource names what is linked into a node's instruction slot, or "".
func (b *Board) aiPromptSource(n *whiteboard.AINode) string {
	return b.aiSourceName(b.Scene.AILinkSource(n, "prompt"))
}

// aiSlotUsable reports whether a slot can take the link being dragged;
// LiteGraph fades the slots that cannot.
func (b *Board) aiSlotUsable(nodeID string, typ string, input bool) bool {
	d := b.ai.drag
	if d == nil || !d.live {
		return true
	}
	if input {
		return d.from != "" && d.from != nodeID && whiteboard.AIValidConnection(d.typ, typ)
	}
	return d.to != "" && d.to != nodeID && whiteboard.AIValidConnection(typ, d.typ)
}

// paintAINode draws a node as a card in the element's local coordinates.
func (b *Board) paintAINode(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, dark bool, zoom float32) {
	if b.aiPainting && b.aiPromptExpanded(e, n) {
		return
	}
	s := b.aiState()
	w, h := float32(e.W), float32(e.H)
	pal := aiNodePalette(n.Kind(), dark)
	l := b.aiLayout(e, n)
	card := ui.Rect{W: w, H: h}
	run := s.runs[e.ID]
	running := run != nil && (run.status == "running" || run.status == "queued")
	status, failed := b.aiStatus(e, n)

	p.Fill(card, pal.cardBg, aiCardRadius)
	p.Clip(card, aiCardRadius, func() {
		if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil {
			tint := aiCategoryColor(aiRoleTone(n.Role), dark)
			p.Fill(ui.Rect{X: aiPad, Y: (aiHeader - 24) / 2, W: 24, H: 24}, tint.Alpha(0.16), 6)
			paintBoardIcon(p, icon, ui.Rect{X: aiPad + 4, Y: (aiHeader - boardCompactIconSize) / 2, W: boardCompactIconSize, H: boardCompactIconSize}, tint, zoom)
		}
		tx := float32(aiPad + 24 + 8)
		maxW := w - tx - aiPad
		if l.headerRun.W > 0 {
			maxW = l.headerRun.X - tx - 8
		}
		titleFontSize := float32(13)
		if zoom < 0.5 {
			titleFontSize = min(float32(22), 13.5/max(float32(0.45), zoom))
		}
		ts := boardTextScale(zoom)
		title, _, th := b.aiCardTextScaled(e.ID+"#title", cmpOr(n.Title, i18n.T(aiNodeRoleName(n))), 0, ui.Font{Size: titleFontSize, Weight: 600}, ts)
		p.Clip(ui.Rect{X: tx, Y: 2, W: max(0, maxW), H: aiHeader - 4}, 0, func() {
			paintScaledTextLayout(p, title, tx, (aiHeader-th)/2, pal.ink, ts)
		})

		// Slot rows: what flows in and out.
		for i, sl := range l.slots {
			y := l.slotTop + float32(i)*aiSlotRow
			color := pal.muted
			if b.Scene.AILinkSource(n, sl.Name) != nil {
				color = pal.secondary
			}
			if sl.Disabled || !b.aiSlotUsable(e.ID, sl.Type, true) {
				color = color.Alpha(0.30)
			}
			slLayout, _, sh := b.aiCardTextScaled(e.ID+"#slot"+sl.Name, aiSlotLabel(sl), 0, ui.Font{Size: 12}, ts)
			paintScaledTextLayout(p, slLayout, aiPad, y+(aiSlotRow-sh)/2, color, ts)
		}
		if l.out != "" {
			label, lw, lh := b.aiCardTextScaled(e.ID+"#out", aiTypeName(l.out), 0, ui.Font{Size: 12}, ts)
			color := pal.muted
			if s.linkedOut[e.ID] {
				color = pal.secondary
			}
			if !b.aiSlotUsable(e.ID, l.out, false) {
				color = color.Alpha(0.30)
			}
			paintScaledTextLayout(p, label, w-aiPad-lw, l.slotTop+(aiSlotRow-lh)/2, color, ts)
		}

		// Without widgets (far out, or in an export) the controls' values
		// are drawn in their place.
		if !b.aiInlineActive() || !b.aiPainting {
			b.paintAIWidgetValues(p, e, n, l.widgets, pal, zoom)
		}
		if l.preview.H > 12 {
			if n.ImageHistory() && len(n.Outputs) > 0 {
				b.paintAIImageHistory(p, e, n, l.preview, pal, zoom)
			} else {
				p.Clip(l.preview, 8, func() { b.paintAIPreview(p, e, n, l.preview, pal, zoom) })
			}
		}

		// Status footer, on the card itself.
		fy := h - aiFooter
		if running && run != nil {
			if frac, ok := parseAIProgressFraction(run.progress); ok && frac > 0 {
				p.Fill(ui.Rect{Y: fy, W: w * frac, H: 2}, pal.accent, 0)
			}
		}
		var meta string
		if len(n.Outputs) > 0 && n.Role != whiteboard.AI3DInput {
			cur := n.Current
			if n.ImageHistory() {
				cur = b.aiHistoryCurrent(e, n)
			}
			cur = max(0, min(cur, len(n.Outputs)-1))
			if n.ImageHistory() && n.Outputs[cur].Run > 0 {
				meta = fmt.Sprintf(i18n.T("第 %d 次 · %d/%d"), n.Outputs[cur].Run, cur+1, len(n.Outputs))
			} else if len(n.Outputs) > 1 {
				meta = fmt.Sprintf("%d/%d", cur+1, len(n.Outputs))
			}
		}
		var metaW float32
		if meta != "" {
			ml, mw, mh := b.aiCardTextScaled(e.ID+"#meta", meta, 0, ui.Font{Size: 11, Weight: 500, Features: "tnum"}, ts)
			metaW = mw + 12
			paintScaledTextLayout(p, ml, w-aiPad-mw, fy+(aiFooter-mh)/2, pal.muted, ts)
		}
		dotCol := pal.muted.Alpha(0.45)
		color := pal.muted
		stale := !running && !failed && n.Stale && len(n.Outputs) > 0
		switch {
		case failed:
			dotCol, color = pal.danger, pal.danger
		case running:
			dotCol, color = pal.accent, pal.accent
		case stale:
			dotCol, color = pal.warning, pal.warning
		case n.Output() != nil:
			dotCol = pal.success
		}
		const dotSize = float32(6)
		p.Fill(ui.Rect{X: aiPad, Y: fy + (aiFooter-dotSize)/2, W: dotSize, H: dotSize}, dotCol, dotSize/2)
		sl, _, sh := b.aiCardTextScaled(e.ID+"#status", status, 0, ui.Font{Size: 11.5}, ts)
		sx := float32(aiPad + dotSize + 6)
		p.Clip(ui.Rect{X: sx, Y: fy, W: max(0, w-sx-aiPad-metaW), H: aiFooter}, 0, func() {
			paintScaledTextLayout(p, sl, sx, fy+(aiFooter-sh)/2, color, ts)
		})
	})

	border, bw := pal.border, float32(1)
	stale := !running && !failed && n.Stale && len(n.Outputs) > 0
	switch {
	case failed:
		border, bw = pal.danger, 1.5
	case b.Selected[e.ID] || running:
		border, bw = pal.accent, 1.5
		if stale && !running {
			border = pal.warning
		}
		// Soft restrained focus ring replaces the harsh heavy electric outline.
		halo := ui.Rect{X: -2, Y: -2, W: w + 4, H: h + 4}
		p.Stroke(halo, border.Alpha(0.16), aiCardRadius+2, 3)
	case stale:
		border, bw = pal.warning, 1.5
	}
	if zoom < 1 {
		zScale := max(float32(0.2), zoom)
		bw = max(bw, bw/zScale*0.8)
	}
	p.Stroke(card, border, aiCardRadius, bw)

	// Slots: filled when linked, hollow when free, as LiteGraph draws them.
	d := s.drag
	for i, sl := range l.slots {
		y := float32(aiInputPoint(e, l, i)[1] - e.Y)
		c := aiTypeColor(sl.Type, dark)
		if sl.Disabled || !b.aiSlotUsable(e.ID, sl.Type, true) {
			c = c.Alpha(0.30)
		}
		lit := d != nil && d.target == e.ID && d.targetSlot == sl.Name
		b.paintAISlot(p, 0, y, c, pal.cardBg, b.Scene.AILinkSource(n, sl.Name) != nil, lit, zoom)
	}
	if l.out != "" {
		c := aiTypeColor(l.out, dark)
		if !b.aiSlotUsable(e.ID, l.out, false) {
			c = c.Alpha(0.30)
		}
		lit := d != nil && d.to != "" && d.target == e.ID
		b.paintAISlot(p, w, l.slotTop+aiSlotRow/2, c, pal.cardBg, s.linkedOut[e.ID], lit, zoom)
	}
}

func (b *Board) paintAISlot(p *ui.Painter, x, y float32, c, bg ui.Color, filled, lit bool, zoom float32) {
	z := max(float32(0.2), min(float32(1), zoom))
	r := min(float32(12), float32(aiPort)/z)
	if lit {
		halo := r + 5/z
		p.Fill(ui.Rect{X: x - halo, Y: y - halo, W: 2 * halo, H: 2 * halo}, c.Alpha(0.24), halo)
	}
	cut := r + 1.5/z
	p.Fill(ui.Rect{X: x - cut, Y: y - cut, W: 2 * cut, H: 2 * cut}, bg, cut)
	box := ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}
	if filled {
		p.Fill(box, c, r)
		return
	}
	p.Fill(box, bg, r)
	p.Stroke(box, c, r, max(1.75, 1.75/z*0.8))
}

func aiTypeName(typ string) string {
	typ, _, _ = strings.Cut(typ, ",")
	switch typ {
	case whiteboard.AIType3D:
		return "3D"
	case whiteboard.AITypeModel:
		return i18n.T("模型")
	case whiteboard.AITypeImage:
		return i18n.T("图片")
	case whiteboard.AITypeVideo:
		return i18n.T("视频")
	case whiteboard.AITypeAudio:
		return i18n.T("音频")
	}
	return i18n.T("文本")
}

// paintAIWidgetValues draws the controls' values where the widgets are not
// shown.
func (b *Board) paintAIWidgetValues(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, r ui.Rect, pal aiNodeColors, zoom float32) {
	if r.H < 16 {
		return
	}
	value := n.Instruction
	switch n.Role {
	case whiteboard.AINote:
		value = "[[" + n.Note + "]]"
	case whiteboard.AIConcat:
		value = n.Params.Template
	case whiteboard.AICompare:
		return
	}
	color := pal.secondary
	if n.Role == whiteboard.AICutout && !n.AcceptsPrompt() {
		value, color = i18n.T("此模型不支持提示词"), pal.muted
	}
	if src := b.aiPromptSource(n); src != "" {
		value, color = fmt.Sprintf(i18n.T("已连接：%s"), src), pal.muted
	}
	p.Fill(r, pal.mediaBg, 8)
	if n.Model != "" && n.Role != whiteboard.AIPrompt && n.Role != whiteboard.AINote && n.Role != whiteboard.AIConcat {
		value = n.Model + "\n" + value
	}
	ts := boardTextScale(zoom)
	tl, _, _ := b.aiCardTextScaled(e.ID+"#values", value, r.W-16, ui.Font{Size: 12.5, LineHeight: 1.4}, ts)
	p.Clip(r, 8, func() {
		paintScaledTextLayout(p, tl, r.X+8, r.Y+6, color, ts)
	})
}

type ai3DMetric struct {
	label, value string
}

func formatThousands(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out strings.Builder
	if neg {
		out.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		out.WriteString(s[:rem])
		if rem < len(s) {
			out.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			out.WriteByte(',')
		}
		out.WriteString(s[i : i+3])
	}
	return out.String()
}

// parse3DMetrics turns stored Chinese or English mesh summary lines into
// labeled tabular metrics for the card's dedicated metadata strip.
func parse3DMetrics(text string) []ai3DMetric {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	parts := strings.FieldsFunc(text, func(r rune) bool { return r == '，' || r == ',' || r == '·' || r == '\n' })
	var out []ai3DMetric
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		var label string
		var numStr string
		switch {
		case strings.HasPrefix(part, "四边面 "):
			label, numStr = i18n.T("四边面"), strings.TrimSpace(strings.TrimPrefix(part, "四边面 "))
		case strings.HasPrefix(part, "其他面 "):
			label, numStr = i18n.T("其他面"), strings.TrimSpace(strings.TrimPrefix(part, "其他面 "))
		case strings.HasPrefix(part, "三角面 "):
			label, numStr = i18n.T("三角面"), strings.TrimSpace(strings.TrimPrefix(part, "三角面 "))
		case strings.HasPrefix(part, "顶点 "):
			label, numStr = i18n.T("顶点"), strings.TrimSpace(strings.TrimPrefix(part, "顶点 "))
		case strings.HasSuffix(part, " quads"):
			label, numStr = i18n.T("四边面"), strings.TrimSpace(strings.TrimSuffix(part, " quads"))
		case strings.HasSuffix(part, " other faces"):
			label, numStr = i18n.T("其他面"), strings.TrimSpace(strings.TrimSuffix(part, " other faces"))
		case strings.HasSuffix(part, " triangles"):
			label, numStr = i18n.T("三角面"), strings.TrimSpace(strings.TrimSuffix(part, " triangles"))
		case strings.HasSuffix(part, " vertices"):
			label, numStr = i18n.T("顶点"), strings.TrimSpace(strings.TrimSuffix(part, " vertices"))
		}
		if label == "" {
			continue
		}
		if v, err := strconv.Atoi(strings.ReplaceAll(numStr, ",", "")); err == nil {
			out = append(out, ai3DMetric{label: label, value: formatThousands(v)})
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

func ai3DFormatTag(rel string) string {
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".obj.zip") {
		return "OBJ"
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(rel)), ".")
	if ext == "" {
		return "3D"
	}
	return strings.ToUpper(ext)
}

// paintAI3DPreview separates the 3D render stage from its file header and
// structured topology strip so metadata never collides with the model.
func (b *Board) paintAI3DPreview(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, r ui.Rect, out *whiteboard.AIOutput, pal aiNodeColors, zoom float32) {
	s := b.aiState()
	rects := ai3DPreviewLayout(r, out)
	stage := rects.stage
	fileRow := rects.fileRow
	metrics := rects.parsed
	if stage.H >= 28 {
		p.Fill(stage, pal.mediaBg, 8)
		p.Clip(stage, 8, func() {
			liveBM, liveErr := b.ai3DStageBitmap(e.ID, out.Path)
			if liveBM != nil {
				bw, bh := liveBM.Size()
				if bw > 0 && bh > 0 {
					scale := min(stage.W/float32(bw), stage.H/float32(bh))
					dw, dh := float32(bw)*scale, float32(bh)*scale
					p.ImageRegion(liveBM, ui.Rect{}, ui.Rect{X: stage.X + (stage.W-dw)/2, Y: stage.Y + (stage.H-dh)/2, W: dw, H: dh}, ui.ImageOptions{})
					return
				}
			}
			if bm := s.media[out.Path]; bm != nil {
				pad := float32(8)
				availW, availH := max(1, stage.W-2*pad), max(1, stage.H-2*pad)
				iw, ih := bm.natural()
				scale := min(availW/iw, availH/ih)
				dw, dh := iw*scale, ih*scale
				p.ImageRegion(bm.bm, ui.Rect{}, ui.Rect{X: stage.X + (stage.W-dw)/2, Y: stage.Y + (stage.H-dh)/2, W: dw, H: dh}, ui.ImageOptions{})
				return
			}
			msg := i18n.T("正在生成 3D 预览")
			if liveErr != nil || s.mediaErr[out.Path] != nil || !model3d.Previewable(out.Path) {
				msg = i18n.T("无法预览此 3D 文件，可导出原文件")
			}
			ts := boardTextScale(zoom)
			ml, mw, mh := b.aiCardTextScaled(e.ID+"#3d-state", msg, max(0, stage.W-24), ui.Font{Size: 12, LineHeight: 1.4}, ts)
			if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil && stage.H >= 72 {
				paintBoardIcon(p, icon, ui.Rect{X: stage.X + (stage.W-20)/2, Y: stage.Y + stage.H/2 - 20, W: 20, H: 20}, pal.muted, zoom)
				paintScaledTextLayout(p, ml, stage.X+(stage.W-mw)/2, stage.Y+stage.H/2+6, pal.muted, ts)
			} else {
				paintScaledTextLayout(p, ml, stage.X+(stage.W-mw)/2, stage.Y+(stage.H-mh)/2, pal.muted, ts)
			}
		})
		p.Stroke(stage, pal.divider.Alpha(0.75), 8, 1)
	}

	fileY := fileRow.Y
	fileRowH := fileRow.H
	ts := boardTextScale(zoom)
	badgeText, bw, bh := b.aiCardTextScaled(e.ID+"#3d-fmt", ai3DFormatTag(out.Path), 0, ui.Font{Size: 11, Weight: 600}, ts)
	badgeW, badgeH := bw+16, float32(20)
	badgeRect := ui.Rect{X: r.X, Y: fileY + (fileRowH-badgeH)/2, W: badgeW, H: badgeH}
	p.Fill(badgeRect, pal.mediaBg, 999)
	paintScaledTextLayout(p, badgeText, badgeRect.X+8, badgeRect.Y+(badgeH-bh)/2, pal.secondary, ts)

	var actionW float32
	if model3d.Previewable(out.Path) {
		act, aw, ah := b.aiCardTextScaled(e.ID+"#3d-act", i18n.T("预览 3D"), 0, ui.Font{Size: 12, Weight: 500}, ts)
		actionW = max(float32(58), aw+12) + 6
		if !b.aiInlineActive() || !b.aiPainting || b.options.AI == nil || b.options.AI.Open3D == nil {
			paintScaledTextLayout(p, act, r.X+r.W-aw-6, fileY+(fileRowH-ah)/2, pal.accent, ts)
		}
	}
	nameX := badgeRect.X + badgeRect.W + 8
	nameMaxW := max(0, r.X+r.W-actionW-nameX)
	if nameMaxW > 8 {
		nl, _, nh := b.aiCardTextScaled(e.ID+"#3d-name", path.Base(out.Path), 0, ui.Font{Size: 12, Weight: 500}, ts)
		p.Clip(ui.Rect{X: nameX, Y: fileY, W: nameMaxW, H: fileRowH}, 0, func() {
			paintScaledTextLayout(p, nl, nameX, fileY+(fileRowH-nh)/2, pal.ink, ts)
		})
	}

	if rects.metrics.H <= 0 {
		return
	}
	strip := rects.metrics
	p.Fill(strip, pal.mediaBg, 8)
	if len(metrics) > 0 {
		colW := strip.W / float32(len(metrics))
		for i, m := range metrics {
			cx := strip.X + float32(i)*colW
			if i > 0 {
				p.Fill(ui.Rect{X: cx, Y: strip.Y + 10, W: 1, H: strip.H - 20}, pal.divider.Alpha(0.55), 0)
			}
			ll, _, _ := b.aiCardTextScaled(fmt.Sprintf("%s#3d-ml-%d", e.ID, i), m.label, 0, ui.Font{Size: 11}, ts)
			vl, _, _ := b.aiCardTextScaled(fmt.Sprintf("%s#3d-mv-%d", e.ID, i), m.value, 0, ui.Font{Size: 13, Weight: 600}, ts)
			cellClip := ui.Rect{X: cx + 12, Y: strip.Y, W: max(0, colW-20), H: strip.H}
			p.Clip(cellClip, 0, func() {
				paintScaledTextLayout(p, ll, cx+12, strip.Y+8, pal.muted, ts)
				paintScaledTextLayout(p, vl, cx+12, strip.Y+24, pal.ink, ts)
			})
		}
		return
	}
	fl, _, fh := b.aiCardTextScaled(e.ID+"#3d-meta", out.Text, 0, ui.Font{Size: 11.5}, ts)
	p.Clip(ui.Rect{X: strip.X + 12, Y: strip.Y, W: max(0, strip.W-24), H: strip.H}, 0, func() {
		paintScaledTextLayout(p, fl, strip.X+12, strip.Y+(strip.H-fh)/2, pal.secondary, ts)
	})
}

// paintAIPreview draws the node's result, its streamed text while it runs,
// or what it will show.
func (b *Board) paintAIPreview(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, r ui.Rect, pal aiNodeColors, zoom float32) {
	if n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA {
		return
	}
	if n.Role == whiteboard.AICompare {
		b.paintAIComparePreview(p, e, n, r, pal, zoom)
		return
	}
	if n.ImageHistory() && len(n.Outputs) > 0 {
		b.paintAIImageHistory(p, e, n, r, pal, zoom)
		return
	}
	s := b.aiState()
	drawBox := func() {
		p.Fill(r, pal.mediaBg, 8)
	}
	drawBorder := func() {
		p.Stroke(r, pal.divider.Alpha(0.75), 8, 1)
	}
	ts := boardTextScale(zoom)
	text := func(id, t string, color ui.Color) {
		tl, _, _ := b.aiCardTextScaled(id, t, max(0, r.W-20), ui.Font{Size: 12.5, LineHeight: 1.5}, ts)
		paintScaledTextLayout(p, tl, r.X+10, r.Y+8, color, ts)
	}
	if n.Role == whiteboard.AIImageInput {
		drawBox()
		bm := b.images[e.FileID]
		if bm == nil {
			message, _ := b.aiStatus(e, n)
			text(e.ID+"#picture", message, pal.muted)
			drawBorder()
			return
		}
		iw, ih := bm.natural()
		src := ui.Rect{W: iw, H: ih}
		if crop := e.Crop; crop != nil {
			src = ui.Rect{X: float32(crop.X), Y: float32(crop.Y), W: float32(crop.Width), H: float32(crop.Height)}
		}
		scale := min(r.W/src.W, r.H/src.H)
		w, h := src.W*scale, src.H*scale
		p.ImageRegion(bm.bm, bm.region(e.Crop), ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}, ui.ImageOptions{FlipX: e.Scale[0] < 0, FlipY: e.Scale[1] < 0, Tint: ui.RGB(255, 255, 255).Alpha(float32(e.Opacity / 100))})
		drawBorder()
		return
	}
	if run := s.runs[e.ID]; run != nil && run.status == "running" && run.stream != "" {
		drawBox()
		stream := run.stream
		if len(stream) > 4000 {
			stream = "…" + stream[len(stream)-4000:]
		}
		text(e.ID+"#stream", stream, pal.ink)
		drawBorder()
		return
	}
	out := n.Output()
	if out == nil {
		if run := s.runs[e.ID]; run != nil && (run.status == "running" || run.status == "queued") && isAIMediaGeneratingRole(n.Role) {
			b.paintAIGeneratingPlaceholder(p, e, n, r, run, pal, zoom)
			return
		}
		hint := i18n.T("运行后显示文本")
		switch n.Role {
		case whiteboard.AIImage:
			hint = i18n.T("运行后显示图像")
		case whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AISVG:
			hint = i18n.T("请连接一张输入图片")
		case whiteboard.AIAudio:
			hint = i18n.T("运行后生成音频")
		case whiteboard.AI3D, whiteboard.AIThree3D, whiteboard.AISculta3D:
			hint = i18n.T("运行后生成 3D 模型")
		case whiteboard.AIBob3D:
			hint = i18n.T("运行后生成 3D 模型")
			if n.Params.Bob.RenderMode != "none" {
				hint = i18n.T("运行后生成 3D 模型与渲染图")
			}
		case whiteboard.AI3DInput:
			hint = i18n.T("点击选择或拖入 GLB / OBJ / STL")
		case whiteboard.AIRetopo:
			hint = i18n.T("请连接一个 3D 模型")
		case whiteboard.AIVideo:
			hint = i18n.T("运行后显示视频")
		case whiteboard.AINote:
			hint = i18n.T("运行后读取笔记正文")
		}
		drawBox()
		hl, hw, hh := b.aiCardTextScaled(e.ID+"#hint", hint, 0, ui.Font{Size: 12}, ts)
		if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil && r.H >= 72 {
			paintBoardIcon(p, icon, ui.Rect{X: r.X + (r.W-20)/2, Y: r.Y + r.H/2 - 20, W: 20, H: 20}, pal.muted, zoom)
			paintScaledTextLayout(p, hl, r.X+(r.W-hw)/2, r.Y+r.H/2+6, pal.muted, ts)
		} else {
			paintScaledTextLayout(p, hl, r.X+(r.W-hw)/2, r.Y+(r.H-hh)/2, pal.muted, ts)
		}
		drawBorder()
		return
	}
	switch out.Kind {
	case "text":
		drawBox()
		text(e.ID+"#out-text", out.Text, pal.ink)
		drawBorder()
	case "image", "svg":
		drawBox()
		bm := s.media[out.Path]
		if bm == nil {
			msg := i18n.T("正在加载图片")
			if s.mediaErr[out.Path] != nil {
				msg = i18n.T("图片无法读取：") + out.Path
			}
			text(e.ID+"#img-msg", msg, pal.muted)
			drawBorder()
			return
		}
		iw, ih := bm.natural()
		scale := min(r.W/iw, r.H/ih)
		dw, dh := iw*scale, ih*scale
		p.ImageRegion(bm.bm, ui.Rect{}, ui.Rect{X: r.X + (r.W-dw)/2, Y: r.Y + (r.H-dh)/2, W: dw, H: dh}, ui.ImageOptions{})
		drawBorder()
	case "3d":
		b.paintAI3DPreview(p, e, n, r, out, pal, zoom)
	case "cad":
		drawBox()
		label := i18n.T("CAD 文件")
		if out.Path != "" {
			label = path.Base(out.Path)
		}
		text(e.ID+"#cad-file", label, pal.ink)
		drawBorder()
	case "video", "audio":
		p.Fill(r, ui.Hex("#161616"), 8)
		cx, cy := r.X+r.W/2, r.Y+r.H/2-12
		p.Fill(ui.Rect{X: cx - 19, Y: cy - 19, W: 38, H: 38}, ui.RGBA(255, 255, 255, 0.18), 19)
		if icon := boardIcon("player-play"); icon != nil {
			paintBoardIcon(p, icon, ui.Rect{X: cx - 8, Y: cy - 8, W: boardCompactIconSize, H: boardCompactIconSize}, ui.Hex("#FAFAFA"), zoom)
		}
		p.Clip(ui.Rect{X: r.X + 12, Y: r.Y + r.H - 44, W: max(0, r.W-24), H: 20}, 0, func() {
			nl, _, _ := b.aiCardTextScaled(e.ID+"#media-name", path.Base(out.Path), 0, ui.Font{Size: 12}, ts)
			paintScaledTextLayout(p, nl, r.X+12, r.Y+r.H-40, ui.Hex("#EBEBEB"), ts)
		})
		ml, _, _ := b.aiCardTextScaled(e.ID+"#media-hint", i18n.T("选中节点后播放"), 0, ui.Font{Size: 11}, ts)
		paintScaledTextLayout(p, ml, r.X+12, r.Y+r.H-20, ui.Hex("#A0A0A0"), ts)
		drawBorder()
	}
	if run := s.runs[e.ID]; run != nil && (run.status == "running" || run.status == "queued") && isAIMediaGeneratingRole(n.Role) {
		b.paintAIRerunBanner(p, e, r, run, pal, zoom)
	}
}

func isAIMediaGeneratingRole(role whiteboard.AIRole) bool {
	switch role {
	case whiteboard.AIImage, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AIEnhance,
		whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AILayers, whiteboard.AIVideo, whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AISVG:
		return true
	}
	return false
}

func (b *Board) paintAIGeneratingPlaceholder(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, r ui.Rect, run *boardAIRun, pal aiNodeColors, zoom float32) {
	count := aiImageBatchCount(n)
	if !n.ImageHistory() {
		count = 1
	}
	label := i18n.T("生成中")
	if run.status == "queued" {
		label = i18n.T("排队中")
	} else if run.progress != "" {
		label = i18n.T("生成中") + " " + run.progress
	}
	frac, hasFrac := parseAIProgressFraction(run.progress)
	phase := float32(math.Mod(float64(p.Now().UnixMilli())/1400.0, 1.0))
	for i := 0; i < count; i++ {
		cell := aiHistoryCell(r, count, i)
		p.Fill(cell, pal.mediaBg, 8)
		p.Clip(cell, 8, func() {
			if run.status == "running" && !b.reduceMotion {
				bandW := cell.W * 0.45
				bx := cell.X - bandW + (cell.W+bandW)*phase
				p.Fill(ui.Rect{X: bx, Y: cell.Y, W: bandW, H: cell.H}, pal.accent.Alpha(0.06), 0)
				p.AnimationFrame()
			}
			if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil && cell.H >= 64 {
				paintBoardIcon(p, icon, ui.Rect{X: cell.X + (cell.W-18)/2, Y: cell.Y + cell.H/2 - 18, W: 18, H: 18}, pal.muted, zoom)
			}
			if i == 0 || count == 1 {
				ts := boardTextScale(zoom)
				tl, tw, th := b.aiCardTextScaled(e.ID+"#gen-ph", label, max(0, cell.W-16), ui.Font{Size: 11.5, Weight: 500}, ts)
				ty := cell.Y + (cell.H-th)/2
				if cell.H >= 64 {
					ty = cell.Y + cell.H/2 + 6
				}
				paintScaledTextLayout(p, tl, cell.X+(cell.W-tw)/2, ty, pal.muted, ts)
			}
			if hasFrac && frac > 0 {
				p.Fill(ui.Rect{X: cell.X, Y: cell.Y + cell.H - 2, W: cell.W * frac, H: 2}, pal.accent, 0)
			}
		})
		p.Stroke(cell, pal.divider.Alpha(0.75), 8, 1)
	}
}

func (b *Board) paintAIRerunBanner(p *ui.Painter, e *whiteboard.Element, r ui.Rect, run *boardAIRun, pal aiNodeColors, zoom float32) {
	if r.H < 48 {
		return
	}
	msg := i18n.T("正在生成新结果")
	if run.status == "queued" {
		msg = i18n.T("排队中")
	} else if run.progress != "" {
		msg = msg + " · " + run.progress
	}
	bar := ui.Rect{X: r.X + 8, Y: r.Y + r.H - 32, W: max(0, r.W-16), H: 24}
	p.Fill(bar, pal.cardBg.Alpha(0.92), 6)
	p.Stroke(bar, pal.divider.Alpha(0.8), 6, 1)
	ts := boardTextScale(zoom)
	tl, _, th := b.aiCardTextScaled(e.ID+"#rerun-msg", msg, max(0, bar.W-16), ui.Font{Size: 11.5, Weight: 500}, ts)
	p.Clip(bar, 6, func() {
		paintScaledTextLayout(p, tl, bar.X+8, bar.Y+(bar.H-th)/2, pal.ink, ts)
		if frac, ok := parseAIProgressFraction(run.progress); ok && frac > 0 {
			p.Fill(ui.Rect{X: bar.X, Y: bar.Y + bar.H - 2, W: bar.W * frac, H: 2}, pal.accent, 0)
		}
	})
}

// aiInlineSelect is a compact select over values; it returns the chosen
// value and whether it changed. Built without .Cache() so borders, rounded
// corners, text and chevron stay sharp at any board zoom.
func (b *Board) aiInlineSelect(c *ui.Context, o BoardOptions, key, label, current string, values, labels []string, disabled bool) (string, bool) {
	if len(values) == 0 {
		return current, false
	}
	selected := values[0]
	shown := selected
	if len(labels) > 0 {
		shown = labels[0]
	}
	for i, v := range values {
		if v == current {
			selected = v
			if i < len(labels) {
				shown = labels[i]
			} else {
				shown = v
			}
		}
	}
	before := selected
	st := boardChromeFor(o.Theme)
	ins := aiInspectorColors(o.Theme)
	sel := ui.SelectBase(c.Key(key), &selected)
	trig := sel.Trigger.Grow(1).MinWidth(0).Height(26).Padding(0, 8).Gap(4).Justify(ui.SpaceBetween).AlignItems(ui.Center).
		Background(ins.fieldBg).Radius(8).Disabled(disabled).Label(label).Value(shown).Tooltip(label)
	borderCol := ins.fieldBorder
	if !disabled && trig.Hovered() {
		borderCol = st.border
	}
	if trig.Focused() {
		borderCol = st.activeInk
	}
	fg := st.text
	if disabled {
		fg = st.muted
	}
	zoom := max(float32(b.Zoom), 0.01)
	if b.Zoom <= 0 {
		zoom = 1
	}
	trig.Border(1, borderCol).Children(func() {
		ui.Text(c, shown).FontSize(11.5).TextColor(fg).Grow(1).MinWidth(0).TextAlign(ui.Start).SingleLine()
		boardScaledIcon(c, iconChevron, 12, st.muted, zoom)
	})
	sel.Popup(func(panel ui.Element) {
		theme := o.Theme
		if theme == nil {
			theme = c.Theme()
		}
		chrome.DropdownPanel(panel, theme).Margin(6, 0, 0, 0).Padding(4).Gap(4).Radius(8).MinWidth(140).MaxHeight(320)
		ui.Scroll(c.Key("inline-sel-scroll-" + key)).MaxHeight(310).WidthPercent(100).PaddingEnd(scrollbarGutter).Children(func() {
			for i, val := range values {
				itemText := val
				if i < len(labels) {
					itemText = labels[i]
				}
				isCurrent := val == selected
				item := sel.Item(val).Padding(8, 12).Gap(8).Radius(8).Justify(ui.Start).AlignItems(ui.Center).WidthPercent(100).Label(itemText)
				if item.Highlighted() {
					item.Background(st.hover)
				}
				item.Children(func() {
					weight := 400
					if isCurrent {
						weight = 600
					}
					ui.Text(c, itemText).FontSize(13).FontWeight(weight).TextColor(st.text).Grow(1).MinWidth(0).SingleLine()
					if isCurrent {
						ui.Icon(c, iconCheck).FontSize(13).TextColor(st.activeInk).Shrink(0)
					}
				})
			}
		})
	})
	if selected != before && !disabled {
		return selected, true
	}
	return current, false
}

// aiNodeInlineControls puts each visible card's controls on it: header run
// action, prompt/instruction, model, settings, and image history. The
// instruction field is disabled while its slot is linked.
func (b *Board) aiNodeInlineControls(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	s.hoverTextArea = false
	if o.AI == nil || b.Zoom <= 0 {
		if s.inlineFocused != "" {
			s.inlineFocused = ""
			b.flushAIEdit()
		}
		return
	}
	fullWidgets := b.aiInlineActive()
	keepFocusedPrompt := false
	if !fullWidgets && s.inlineFocused != "" {
		if fe := b.Scene.ElementByID(s.inlineFocused); fe != nil {
			if fn := b.aiNode(fe); fn != nil && fn.Role == whiteboard.AIPrompt {
				keepFocusedPrompt = true
			}
		}
	}
	if !fullWidgets && s.inlineFocused != "" && !keepFocusedPrompt {
		s.inlineFocused = ""
		b.flushAIEdit()
	}
	z := float32(b.Zoom)
	st := boardChromeFor(o.Theme)
	focusedNow := ""
	for _, e := range b.Scene.Elements {
		n := b.aiNode(e)
		if n == nil || e.IsDeleted || e.Angle != 0 {
			continue
		}
		x, y, w, h := b.canvasRect(e.X, e.Y, e.W, e.H)
		if x+w < 0 || y+h < 0 || x > b.lastRect.W || y > b.lastRect.H {
			continue
		}
		l := b.aiLayout(e, n)
		id := e.ID
		if status, failed := b.aiStatus(e, n); failed {
			fh := max(float32(18), float32(aiFooter)*z)
			if ui.ButtonBase(c.Key("ai-error-"+id)).Absolute().Left(x).Top(y+h-fh).Size(w, fh).Focusable().Label(i18n.T("查看完整错误")).Tooltip(i18n.T("点击查看完整错误")).Clicked() {
				s.errorOpen = true
				s.errorFocus = true
				s.errorNodeID = id
				s.errorTitle = cmpOr(n.Title, i18n.T(aiNodeRoleName(n)))
				s.errorText = fmt.Sprintf(i18n.T("节点：%s\n模型：%s\n%s"), s.errorTitle, n.Model, status)
				if !s.settingsPopup.pinned {
					s.panel = false
				}
			}
		}
		disabled := b.ReadOnly || e.Locked
		if l.headerRun.W > 0 && b.Zoom >= 0.2 {
			hr := l.headerRun
			btnScale := z
			if !fullWidgets {
				// Keep the header run button comfortably clickable at 20%–29% zoom.
				btnScale = max(z, 0.45)
			}
			ui.Row(c.Key("ai-header-run-"+id)).Absolute().Left(x+(hr.X+hr.W)*z-hr.W*btnScale).Top(y+(hr.Y+hr.H/2)*z-(hr.H/2)*btnScale).Size(hr.W, hr.H).TransformOrigin(0, 0).Scale(btnScale, btnScale).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				b.aiInlineRun(c, o, id, n, disabled, btnScale)
			})
		}
		if n.Role == whiteboard.AICompare {
			b.aiCompareHandleControls(c, e, n, l, x, y, z)
			if fullWidgets {
				b.aiCompareBarControls(c, o, e, n, l, x, y, z, disabled)
			}
			continue
		}
		if isAI3DRole(n.Role) && n.Output() != nil && n.Output().Kind == "3d" && model3d.Previewable(n.Output().Path) {
			b.ai3DPreviewControls(c, o, e, n, l, x, y, z, fullWidgets)
		} else if n.Role == whiteboard.AI3DInput && n.Output() == nil && !disabled && o.AI.Replace3D != nil {
			r := l.preview
			if ui.ButtonBase(c.Key("ai-3d-import-"+id)).Absolute().Left(x+r.X*z).Top(y+r.Y*z).Size(r.W*z, r.H*z).Focusable().Cursor(ui.CursorPointer).Label(i18n.T("选择 3D 模型")).Clicked() {
				o.AI.Replace3D(id)
			}
		}
		b.aiHistoryImageControls(c, o, e, n, l, x, y, z)
		// Prompt/text nodes stay directly editable at every canvas zoom level:
		// at normal zoom they edit inline; when zoomed out they expand into a
		// crisp 1:1 input anchored to the node as soon as selected or clicked.
		if n.Role == whiteboard.AIPrompt {
			r := l.widgets
			if r.W >= 80 && r.H >= 24 {
				pal := aiNodePalette(n.Kind(), o.Theme.Dark)
				buf := b.aiNodeBuf(e, n)
				focusPrompt := func(el ui.Element) {
					if s.focusInstruction && b.Selected[id] && len(b.Selected) == 1 && !disabled {
						el.Focus()
						s.focusInstruction = false
					}
					if el.Focused() {
						focusedNow = id
						if !b.Selected[id] || len(b.Selected) != 1 {
							b.selectIDs([]string{id})
						}
					}
					if el.Changed() {
						b.setAINodeText(o, id, buf.text)
					}
					if el.Shortcut(0, ui.KeyEscape) {
						b.RequestFocus = true
					}
				}
				switch {
				case b.aiPromptExpanded(e, n):
					rect := b.aiPromptExpandedRect(e, n)
					box := ui.Column(c.Key("ai-inline-"+id)).Absolute().Left(rect.X).Top(rect.Y).Size(rect.W, rect.H).Radius(aiCardRadius).
						Background(pal.cardBg).Border(1.5, pal.accent)
					box.Children(func() {
						ui.Row(c.Key("ai-inline-head-"+id)).Height(32).Padding(0, 12, 0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
							if icon := boardIcon(aiRoleIcons[n.Role]); icon != nil {
								ui.Icon(c, icon).FontSize(14).TextColor(aiCategoryColor(aiRoleTone(n.Role), o.Theme.Dark)).Shrink(0)
							}
							ui.Text(c, cmpOr(n.Title, i18n.T(aiNodeRoleName(n)))).FontSize(13).FontWeight(600).TextColor(pal.ink).Grow(1).MinWidth(0).SingleLine()
						})
						ui.Column(c.Key("ai-inline-body-"+id)).Grow(1).Padding(0, 12, 12, 12).Children(func() {
							ui.Column(c.Key("ai-inline-inset-"+id)).Grow(1).Radius(8).Background(pal.mediaBg).Padding(8, 12, 8, 12).Children(func() {
								el := ui.TextAreaBase(c.Key("board-ai-inline-text-"+id), &buf.text).FocusRing(false).Placeholder(i18n.T("输入提示词或文本，从右侧输出连到其他节点")).FontSize(13).TextColor(pal.ink).WidthPercent(100).Grow(1).MinHeight(0).Disabled(disabled).Label(i18n.T("文字内容"))
								if el.Hovered() {
									s.hoverTextArea = true
								}
								focusPrompt(el)
							})
						})
						b.aiExpandedPromptGrip(c, o, id, rect)
					})
				case fullWidgets:
					ui.Column(c.Key("ai-inline-"+id)).Absolute().Left(x+r.X*z).Top(y+r.Y*z).Size(r.W, r.H).TransformOrigin(0, 0).Scale(z, z).Radius(8).Background(pal.mediaBg).Padding(8, 12, 8, 12).Children(func() {
						el := ui.TextAreaBase(c.Key("board-ai-inline-text-"+id), &buf.text).FocusRing(false).Placeholder(i18n.T("输入提示词或文本，从右侧输出连到其他节点")).FontSize(13).TextColor(pal.ink).WidthPercent(100).Grow(1).MinHeight(0).Disabled(disabled).Label(i18n.T("文字内容"))
						if el.Hovered() {
							s.hoverTextArea = true
						}
						focusPrompt(el)
						if !disabled {
							b.aiCardTextGrip(c, o, id, false)
						}
					})
				case !disabled:
					hitW := max(w, float32(32))
					hitH := max(h-float32(aiHeader)*z, float32(28))
					btn := ui.ButtonBase(c.Key("ai-prompt-zoom-hit-"+id)).Absolute().Left(x).Top(y+float32(aiHeader)*z).Size(hitW, hitH).
						Focusable().Cursor(ui.CursorText).Label(i18n.T("编辑文字节点")).Tooltip(i18n.T("点击随时编辑文字内容"))
					if btn.Clicked() {
						b.selectIDs([]string{id})
						s.focusInstruction = true
					}
				}
			}
			continue
		}
		if !fullWidgets {
			b.aiHistoryCompareHandle(c, e, n, l, x, y, z)
			continue
		}
		b.aiHistoryControls(c, o, e, n, l, x, y, z)
		r := l.widgets
		if r.W < 120 || r.H < 24 {
			continue
		}
		buf := b.aiNodeBuf(e, n)
		focus := func(el ui.Element) {
			if s.focusInstruction && b.Selected[id] && len(b.Selected) == 1 && !disabled {
				el.Focus()
				s.focusInstruction = false
			}
			if el.Focused() {
				focusedNow = id
				if !b.Selected[id] || len(b.Selected) != 1 {
					b.selectIDs([]string{id})
				}
			}
			if el.Changed() {
				b.setAINodeText(o, id, buf.text)
			}
			if el.Shortcut(0, ui.KeyEscape) {
				b.RequestFocus = true
			}
		}
		ui.Column(c.Key("ai-inline-"+id)).Absolute().Left(x+r.X*z).Top(y+r.Y*z).Size(r.W, r.H).TransformOrigin(0, 0).Scale(z, z).Gap(8).Children(func() {
			switch n.Role {
			case whiteboard.AIModel, whiteboard.AILoRA:
				ui.Row(c).Height(26).Children(func() { b.aiInlineModelSelect(c, o, id, n, disabled) })
				if n.Role == whiteboard.AILoRA {
					ui.Row(c).Height(26).Gap(8).AlignItems(ui.Center).Children(func() { b.aiLoRAStrength(c, o, id, n, disabled) })
				}
			case whiteboard.AINote:
				ui.Row(c).Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
					focus(chrome.TextInput(c.Key("board-ai-inline-text-"+id), &buf.text).Placeholder(i18n.T("输入引用的笔记名称")).FontSize(12).Grow(1).MinWidth(0).Height(28).Disabled(disabled).Label(i18n.T("引用的笔记")))
					if n.Note != "" && o.OpenWiki != nil && boardFlatButton(c, "inline-open-note-"+id, i18n.T("打开"), false, st).Height(28).Clicked() {
						o.OpenWiki(n.Note, false)
					}
				})
			case whiteboard.AIConcat:
				ui.Box(c.Key("ai-inline-field-" + id)).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
					el := ui.TextArea(c.Key("board-ai-inline-text-"+id), &buf.text).Placeholder(i18n.T("{1}、{2} 为输入，{all} 为全部")).FontSize(12).Fill().MinHeight(0).Disabled(disabled).Label(i18n.T("拼接模板"))
					if el.Hovered() {
						s.hoverTextArea = true
					}
					focus(el)
					if !disabled {
						b.aiCardTextGrip(c, o, id, true)
					}
				})
			case whiteboard.AICutout:
				ui.Row(c).Height(26).Children(func() { b.aiInlineModelSelect(c, o, id, n, disabled) })
				if !n.AcceptsPrompt() {
					empty := ""
					note := i18n.T("此模型不支持提示词")
					chrome.TextInput(c.Key("board-ai-inline-unsupported-"+id), &empty).Placeholder(note).FontSize(11.5).WidthPercent(100).Height(28).Disabled(true).Label(i18n.T("抠图说明")).Description(note)
				} else if src := b.aiPromptSource(n); src != "" {
					empty := ""
					note := fmt.Sprintf(i18n.T("已连接：%s"), src)
					chrome.TextInput(c.Key("board-ai-inline-linked-"+id), &empty).Placeholder(note).FontSize(12).WidthPercent(100).Height(28).Disabled(true).Label(i18n.T("抠图说明")).Description(note)
				} else {
					focus(chrome.TextInput(c.Key("board-ai-inline-text-"+id), &buf.text).Placeholder(i18n.T("可选：指定对象或材质，如「左边的人」或「透明玻璃」")).FontSize(11.5).WidthPercent(100).Height(28).Disabled(disabled).Label(i18n.T("抠图说明")))
				}
			case whiteboard.AIUpscale:
				ui.Row(c).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
					b.aiInlineModelSelect(c, o, id, n, disabled)
					scale := strconv.Itoa(aiUpscaleFactor(n.Params.Scale))
					ui.Row(c.Key("inline-upscale-box-" + id)).Width(64).Shrink(0).Children(func() {
						if v, ok := b.aiInlineSelect(c, o, "inline-upscale-"+id, i18n.T("放大倍数"), scale, []string{"2", "4"}, []string{"2×", "4×"}, disabled); ok {
							k, _ := strconv.Atoi(v)
							b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Scale = k })
						}
					})
				})
			case whiteboard.AIRetopo:
				ui.Row(c.Key("inline-remesh-" + id)).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
					b.aiRemeshInline(c, o, id, n, disabled)
				})
			case whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite:
				ui.Row(c.Key("inline-params-" + id)).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
					b.aiInlineParams(c, o, id, n, disabled)
				})
			default:
				effective := b.Scene.AIInputNode(n)
				if aiInlineShowsPrompt(effective) {
					src := b.aiPromptSource(n)
					if !effective.AcceptsPrompt() {
						empty := ""
						note := i18n.T("当前模式无需提示词")
						chrome.TextInput(c.Key("board-ai-inline-unsupported-"+id), &empty).Placeholder(note).FontSize(11.5).WidthPercent(100).Height(30).Disabled(true).Label(i18n.T("指令")).Description(note)
					} else if src != "" && !localModelScript(n) {
						// Linked: the upstream text is the instruction. The
						// field shows the source, never the hidden own value.
						empty := ""
						note := fmt.Sprintf(i18n.T("已连接：%s"), src)
						chrome.TextInput(c.Key("board-ai-inline-linked-"+id), &empty).Placeholder(note).FontSize(12).WidthPercent(100).Height(30).Disabled(true).Label(i18n.T("指令")).Description(note)
					} else {
						ph, label := i18n.T("输入指令或要求"), i18n.T("指令")
						if localModelScript(n) {
							ph = i18n.T("输入脚本，或打开全部设置")
							label = i18n.T("Bob 脚本")
							if n.Role == whiteboard.AIThree3D {
								label = i18n.T("Three.js 脚本")
							}
						}
						switch n.Role {
						case whiteboard.AIImage:
							ph = i18n.T("描述画面或输入提示词")
						case whiteboard.AIOutpaint:
							ph = i18n.T("可选：描述向外扩展区域的画面内容")
						case whiteboard.AIReframe:
							ph = i18n.T("可选：描述改比例后补全的背景内容")
						case whiteboard.AIPromptRefine:
							ph = i18n.T("输入简单想法，或接入参考图反推提示词")
						case whiteboard.AIVideo:
							ph = i18n.T("描述视频画面或动作")
						}
						// Match the reserved area, including the text area's native minimum.
						ui.Box(c.Key("ai-inline-field-" + id)).WidthPercent(100).Height(aiPromptHeightFor(n)).MinHeight(0).Shrink(0).Children(func() {
							el := ui.TextArea(c.Key("board-ai-inline-text-"+id), &buf.text).FocusRing(false).Placeholder(ph).FontSize(12).Fill().MinHeight(0).Disabled(disabled).Label(label)
							if el.Hovered() {
								s.hoverTextArea = true
							}
							focus(el)
							if !disabled {
								b.aiCardTextGrip(c, o, id, true)
							}
						})
					}
				}
				ui.Column(c.Key("inline-cfg-" + id)).Gap(8).Children(func() {
					if aiInlineShowsModel(effective) {
						ui.Row(c.Key("inline-bar-" + id)).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
							b.aiInlineModelSelect(c, o, id, n, disabled)
						})
					}
					if aiInlineHasParams(effective) {
						ui.Row(c.Key("inline-params-" + id)).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
							b.aiInlineParams(c, o, id, n, disabled)
						})
					}
					if n.Role == whiteboard.AIImage && n.Params.LoRAStrength != nil {
						ui.Row(c.Key("inline-lora-" + id)).Height(26).Gap(8).AlignItems(ui.Center).Children(func() { b.aiLoRAStrength(c, o, id, n, disabled) })
					}
				})
			}
		})
	}
	if s.inlineFocused != "" && s.inlineFocused != focusedNow {
		b.flushAIEdit()
	}
	s.inlineFocused = focusedNow
}

func (b *Board) aiInlineRun(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool, iconScale float32) {
	pal := aiNodePalette(n.Kind(), o.Theme.Dark)
	if b.AINodeRunning(id) {
		btn := ui.ButtonBase(c.Key("inline-stop-" + id)).Height(24).PaddingX(8).Gap(4).Center().Radius(6).Background(pal.dangerSoft).Focusable().Label(i18n.T("停止运行"))
		btn.Children(func() {
			if icon := boardIcon("player-stop"); icon != nil {
				boardScaledIcon(c, icon, 14, pal.danger, iconScale)
			}
			ui.Text(c, i18n.T("停止")).FontSize(11.5).FontWeight(600).TextColor(pal.danger).NoWrap()
		})
		if btn.Clicked() {
			b.StopAINode(id)
		}
		return
	}
	btn := ui.ButtonBase(c.Key("inline-run-" + id)).Height(24).PaddingX(8).Gap(4).Center().Radius(6).
		Focusable().Disabled(disabled).
		Label(i18n.T("运行此节点")).Tooltip(i18n.T("运行此节点"))
	canResume := n.Checkpoint.HasProgress()
	stale := n.Stale && len(n.Outputs) > 0
	ink := pal.secondary
	btnLabel := i18n.T("运行")
	if canResume {
		btnLabel = i18n.T("继续")
		btn.Label(i18n.T("继续生成")).Tooltip(i18n.T("上次任务已中断，点击在原基础上继续"))
		btn.Background(pal.accentSoft)
		ink = pal.accent
	} else if stale {
		btnLabel = i18n.T("重新生成")
		btn.Tooltip(i18n.T("上游已更新，点击重新生成"))
		btn.Background(pal.warningSoft)
		ink = pal.warning
	}
	if btn.Hovered() || btn.FocusVisible() {
		if canResume {
			btn.Background(pal.accent.Alpha(0.22))
			ink = pal.accent
		} else if stale {
			btn.Background(pal.warning.Alpha(0.22))
			ink = pal.warning
		} else {
			btn.Background(pal.accentSoft)
			ink = pal.accent
		}
	} else if disabled {
		ink = pal.muted.Alpha(0.45)
	}
	btn.Children(func() {
		if icon := boardIcon("player-play"); icon != nil {
			boardScaledIcon(c, icon, 13, ink, iconScale)
		}
		ui.Text(c, btnLabel).FontSize(11.5).FontWeight(500).TextColor(ink).NoWrap()
	})
	if btn.Clicked() {
		b.selectIDs([]string{id})
		if canResume {
			b.ResumeAI(id, o)
			return
		}
		// A deliberate image run requests a new variation, even with the
		// same prompt. Whole-workflow runs still use the input cache.
		role := b.aiNode(b.Scene.ElementByID(id)).Role
		force := (b.aiNode(b.Scene.ElementByID(id)).ImageHistory() || role == whiteboard.AI3D || role == whiteboard.AIBob3D || role == whiteboard.AIThree3D || role == whiteboard.AISculta3D)
		b.RunAI([]string{id}, false, force, o)
	}
}

// aiInlineParams are a role's common settings on its card; the rest are in
// the node's full settings.
func (b *Board) aiInlineParams(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	n = b.Scene.AIInputNode(n)
	if n.Role == whiteboard.AI3D {
		if n.Connection != "comfyui-3d" {
			ui.Text(c, i18n.T("云端生成可能计费")).FontSize(11.5).TextColor(boardChromeFor(o.Theme).muted)
		}
		return
	}
	if n.Role == whiteboard.AIThree3D {
		b.aiThreeFields(c, o, id, n, disabled, true)
		return
	}
	if n.Role == whiteboard.AISculta3D {
		b.aiScultaFields(c, o, id, n, disabled, true, false)
		return
	}
	if n.Role == whiteboard.AIBob3D {
		b.aiBobInline(c, o, id, n, disabled)
		return
	}
	if n.Connection == "local-moss" {
		b.aiMossFields(c, o, id, n, true, disabled)
		return
	}
	if n.Connection == "comfyui-svg" {
		return
	}
	if n.Connection == "comfyui-media" {
		b.aiLocalMediaParams(c, o, id, n, true, disabled)
		return
	}
	set := func(fn func(*whiteboard.AIParams)) {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { fn(&n.Params) })
	}
	p := n.Params
	key := func(k string) string { return "inline-" + k + "-" + id }
	switch n.Role {
	case whiteboard.AILayers:
		b.aiLayerInline(c, o, id, n, disabled)
	case whiteboard.AIEnhance:
		b.aiLoRAStrength(c, o, id, n, disabled)
	case whiteboard.AIText:
		values, labels := []string{""}, []string{i18n.T("常用指令")}
		for _, pr := range aiTextPresets {
			values, labels = append(values, i18n.T(pr.instruction)), append(labels, i18n.T(pr.label))
		}
		if v, ok := b.aiInlineSelect(c, o, key("preset"), i18n.T("常用指令"), "", values, labels, disabled || b.aiPromptSource(n) != ""); ok {
			b.setAINodeText(o, id, v)
			b.flushAIEdit()
		}
		if v, ok := b.aiInlineSelect(c, o, key("write"), i18n.T("结果写到"), p.Write, []string{"", "replace", "note"}, translated("仅节点内", "改写第一个文字输入", "节点旁新建便签"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.Write = v })
		}
	case whiteboard.AIPromptRefine:
		mode := cmpOr(p.RefineMode, "image-prompt")
		if v, ok := b.aiInlineSelect(c, o, key("refine"), i18n.T("优化方向"), mode, []string{"image-prompt", "video-prompt", "img2prompt", "en-prompt", "detail"}, translated("绘图提示词", "视频提示词", "图生提示词", "中译英提示词", "细节强化"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.RefineMode = v })
		}
	case whiteboard.AIOutpaint:
		dir := cmpOr(p.OutpaintDirection, "all")
		if v, ok := b.aiInlineSelect(c, o, key("outpaint-dir"), i18n.T("扩展方向"), dir, []string{"all", "horizontal", "vertical", "left", "right", "up", "down"}, translated("四周扩展", "左右扩展", "上下扩展", "向左扩展", "向右扩展", "向上扩展", "向下扩展"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.OutpaintDirection = v })
		}
		pct := p.OutpaintRatio
		if pct <= 0 {
			pct = 25
		}
		if v, ok := b.aiInlineSelect(c, o, key("outpaint-pct"), i18n.T("扩展幅度"), strconv.Itoa(pct), []string{"15", "25", "40", "60"}, []string{"15%", "25%", "40%", "60%"}, disabled); ok {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.OutpaintRatio = k })
		}
	case whiteboard.AIReframe:
		mode := cmpOr(p.ReframeMode, "ai")
		if v, ok := b.aiInlineSelect(c, o, key("reframe-mode"), i18n.T("改比例方式"), mode, []string{"ai", "crop", "pad", "blur-pad"}, translated("AI 扩画", "居中裁切", "白边填充", "模糊填充"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.ReframeMode = v })
		}
		ratio := cmpOr(p.AspectRatio, "16:9")
		if v, ok := b.aiInlineSelect(c, o, key("reframe-ratio"), i18n.T("目标比例"), ratio, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}, []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"}, disabled); ok {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	case whiteboard.AICrop:
		if v, ok := b.aiInlineSelect(c, o, key("crop-ratio"), i18n.T("裁剪比例"), p.AspectRatio, []string{"", "1:1", "16:9", "9:16", "4:3", "3:4"}, []string{i18n.T("自由"), "1:1", "16:9", "9:16", "4:3", "3:4"}, disabled); ok {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
		anchor := cmpOr(p.CropAnchor, "center")
		if v, ok := b.aiInlineSelect(c, o, key("crop-anchor"), i18n.T("对齐"), anchor, []string{"center", "top", "bottom", "left", "right"}, translated("居中", "靠上", "靠下", "靠左", "靠右"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.CropAnchor = v })
		}
		if v, ok := b.aiInlineSelect(c, o, key("crop-inset"), i18n.T("裁边"), strconv.Itoa(p.CropInset), []string{"0", "5", "10", "15", "20"}, []string{"0%", "5%", "10%", "15%", "20%"}, disabled); ok {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.CropInset = k })
		}
	case whiteboard.AIResize:
		sz := cmpOr(p.Size, "1024")
		if v, ok := b.aiInlineSelect(c, o, key("resize-size"), i18n.T("目标尺寸"), sz, []string{"512", "768", "1024", "1536", "2048", "1280x720", "720x1280", "1920x1080"}, []string{"512", "768", "1024", "1536", "2048", "1280×720", "720×1280", "1920×1080"}, disabled); ok {
			set(func(p *whiteboard.AIParams) { p.Size = v })
		}
		mode := cmpOr(p.ResizeMode, "long-edge")
		if v, ok := b.aiInlineSelect(c, o, key("resize-mode"), i18n.T("缩放方式"), mode, []string{"long-edge", "fit", "cover"}, translated("按长边", "等比适配", "居中裁满"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.ResizeMode = v })
		}
	case whiteboard.AIAdjust:
		if v, ok := b.aiInlineSelect(c, o, key("filter"), i18n.T("滤镜"), p.FilterPreset, []string{"", "bw", "warm", "cool", "film", "invert", "blur"}, translated("原图", "黑白", "暖色调", "冷色调", "胶片", "反色", "柔焦模糊"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.FilterPreset = v })
		}
		if v, ok := b.aiInlineSelect(c, o, key("bright"), i18n.T("亮度"), strconv.Itoa(p.Brightness), []string{"-30", "-15", "0", "15", "30"}, []string{"-30", "-15", "0", "+15", "+30"}, disabled); ok {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Brightness = k })
		}
		if v, ok := b.aiInlineSelect(c, o, key("contrast"), i18n.T("对比度"), strconv.Itoa(p.Contrast), []string{"-30", "-15", "0", "15", "30"}, []string{"-30", "-15", "0", "+15", "+30"}, disabled); ok {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Contrast = k })
		}
	case whiteboard.AIComposite:
		layout := cmpOr(p.CompositeLayout, "horizontal")
		if v, ok := b.aiInlineSelect(c, o, key("comp-layout"), i18n.T("排布方式"), layout, []string{"horizontal", "vertical", "grid", "overlay"}, translated("横向拼接", "纵向拼接", "网格拼图", "图层叠加"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.CompositeLayout = v })
		}
		if v, ok := b.aiInlineSelect(c, o, key("comp-bg"), i18n.T("背景"), p.CompositeBg, []string{"", "white", "black"}, translated("透明", "白色", "黑色"), disabled); ok {
			set(func(p *whiteboard.AIParams) { p.CompositeBg = v })
		}
	case whiteboard.AIImage:
		hasImageInput := b.Scene.AIHasImageInput(id)
		aspectVals, aspectLabels, curAspect := aiImageAspectChoices(o, n, true, hasImageInput)
		// "Follow input" is the longest ratio label; keep it readable instead
		// of letting the size control squeeze it to its first character.
		ratioMinW, ratioGrow := float32(58), float32(0.95)
		if hasImageInput {
			ratioMinW, ratioGrow = 96, 1.35
		}
		ui.Row(c.Key(key("ratio-control"))).Grow(ratioGrow).MinWidth(ratioMinW).Children(func() {
			if v, ok := b.aiInlineSelect(c, o, key("ratio"), i18n.T("画幅比例"), curAspect, aspectVals, aspectLabels, disabled); ok {
				set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
			}
		})
		values, labels, curSize, nativeSize := aiImageSizeChoices(o, n, true, hasImageInput)
		size := ui.Row(c.Key(key("size-control"))).Grow(1).MinWidth(0)
		if !nativeSize {
			// Pixel dimensions need room for both axes and the dropdown arrow.
			// The four minimums together fit the default 356 DIP content width.
			size.Grow(1.55).MinWidth(108)
		}
		size.Children(func() {
			if v, ok := b.aiInlineSelect(c, o, key("size"), i18n.T("尺寸"), curSize, values, labels, disabled); ok {
				set(func(p *whiteboard.AIParams) {
					p.Size = v
					if nativeSize {
						p.Quality = ""
					}
				})
			}
		})
		count := strconv.Itoa(max(1, p.Count))
		ui.Row(c.Key(key("count-control"))).Grow(0.75).MinWidth(48).Children(func() {
			if v, ok := b.aiInlineSelect(c, o, key("count"), i18n.T("数量"), count, []string{"1", "2", "3", "4"}, []string{"×1", "×2", "×3", "×4"}, disabled); ok {
				k, _ := strconv.Atoi(v)
				set(func(p *whiteboard.AIParams) { p.Count = k })
			}
		})
		if nativeSize || strings.HasPrefix(n.Connection, "comfyui") {
			return
		}
		ui.Row(c.Key(key("quality-control"))).Grow(1.05).MinWidth(56).Children(func() {
			if v, ok := b.aiInlineSelect(c, o, key("quality"), i18n.T("质量"), p.Quality, []string{"", "low", "medium", "high"}, translated("质量", "低", "中", "高"), disabled); ok {
				set(func(p *whiteboard.AIParams) { p.Quality = v })
			}
		})
	case whiteboard.AIVideo:
		secs := strconv.Itoa(p.Seconds)
		if v, ok := b.aiInlineSelect(c, o, key("seconds"), i18n.T("时长"), secs, []string{"0", "4", "5", "8", "10", "12"}, []string{i18n.T("时长"), "4s", "5s", "8s", "10s", "12s"}, disabled); ok {
			k, _ := strconv.Atoi(v)
			set(func(p *whiteboard.AIParams) { p.Seconds = k })
		}
		if v, ok := b.aiInlineSelect(c, o, key("vsize"), i18n.T("分辨率"), p.Size, []string{"", "1280x720", "720x1280"}, []string{i18n.T("分辨率"), "1280×720", "720×1280"}, disabled); ok {
			set(func(p *whiteboard.AIParams) { p.Size = v })
		}
		if v, ok := b.aiInlineSelect(c, o, key("vratio"), i18n.T("画幅比例"), p.AspectRatio, []string{"", "16:9", "9:16"}, []string{i18n.T("比例"), "16:9", "9:16"}, disabled); ok {
			set(func(p *whiteboard.AIParams) { p.AspectRatio = v })
		}
	}
}

// aiPickerMenu offers the nodes a link dropped on empty canvas or a port
// click can feed or come from, adapted from OpenTV's QuickConnectMenu (Apache-2.0).
func (b *Board) aiPickerMenu(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	pk := s.picker
	if pk == nil || o.AI == nil {
		return
	}
	if b.Scene.ElementByID(pk.from+pk.to) == nil {
		s.picker = nil
		return
	}
	x, y, _, _ := b.canvasRect(pk.at[0], pk.at[1], 0, 0)
	roles := aiPickerRoles(pk)
	const (
		singleW        = float32(220)
		doubleW        = float32(424)
		edgePad        = float32(12)
		topToolbarSafe = float32(56)
		rowH           = float32(36)
		rowGap         = float32(2)
		chromeH        = float32(94)
	)
	listHeight := func(rows int) float32 {
		if rows <= 0 {
			return 0
		}
		return float32(rows)*rowH + float32(rows-1)*rowGap
	}
	cols := 1
	needScroll := false
	topMin := topToolbarSafe
	singleH := chromeH + listHeight(len(roles))
	twoRows := (len(roles) + 1) / 2
	doubleH := chromeH + listHeight(twoRows)
	panelH := singleH
	var maxPanelH, listMaxH float32
	if b.lastRect.H > 0 {
		availBelowBar := b.lastRect.H - topToolbarSafe - edgePad
		availFull := b.lastRect.H - 2*edgePad
		canTwoCols := len(roles) > 1 && (b.lastRect.W <= 0 || b.lastRect.W >= doubleW+2*edgePad)
		switch {
		case singleH <= availBelowBar:
			cols, topMin, panelH, maxPanelH = 1, topToolbarSafe, singleH, availBelowBar
		case canTwoCols && doubleH <= availBelowBar:
			cols, topMin, panelH, maxPanelH = 2, topToolbarSafe, doubleH, availBelowBar
		case singleH <= availFull:
			cols, topMin, panelH, maxPanelH = 1, edgePad, singleH, availFull
		case canTwoCols && doubleH <= availFull:
			cols, topMin, panelH, maxPanelH = 2, edgePad, doubleH, availFull
		default:
			needScroll = true
			if canTwoCols {
				cols = 2
			}
			if availBelowBar >= 220 {
				topMin = topToolbarSafe
				maxPanelH = availBelowBar
			} else {
				topMin = edgePad
				maxPanelH = max(140, availFull)
			}
			panelH = maxPanelH
			listMaxH = max(72, maxPanelH-chromeH)
		}
	}
	menuW := singleW
	if cols == 2 {
		menuW = doubleW
	}
	left := x + 8
	if pk.to != "" {
		left = x - menuW - 8
	}
	if b.lastRect.W > 0 {
		left = max(edgePad, min(left, b.lastRect.W-menuW-edgePad))
	} else {
		left = max(edgePad, left)
	}
	top := y
	if b.lastRect.H > 0 {
		top = max(topMin, min(y, b.lastRect.H-panelH-edgePad))
	}
	title := i18n.T("接入新节点")
	if pk.portClick {
		if pk.from != "" {
			title = i18n.T("引用此输出创建下游")
		} else {
			title = i18n.T("添加上游输入节点")
		}
	}
	st := boardChromeFor(o.Theme)
	theme := o.Theme
	if theme == nil {
		theme = c.Theme()
	}
	renderRole := func(role whiteboard.AIRole, grow bool) {
		label := i18n.T(aiRoleNames[role])
		row := ui.ButtonBase(c.Key("pick-"+string(role))).Padding(6, 10).Gap(10).AlignItems(ui.Center).Radius(8).Focusable().Label(label)
		if grow {
			row.Grow(1).MinWidth(0)
		} else {
			row.WidthPercent(100)
		}
		if row.Hovered() {
			row.Background(st.hover)
		}
		row.Children(func() {
			aiItemBadge(c, aiRoleIcons[role], aiRoleTone(role), o.Theme.Dark)
			ui.Text(c, label).FontSize(13).TextColor(st.text).SingleLine().Grow(1).MinWidth(0)
		})
		if row.Clicked() {
			b.pickAINode(role, o)
		}
	}
	renderItems := func() {
		ui.Column(c).WidthPercent(100).Gap(rowGap).Children(func() {
			if cols == 2 {
				for i := 0; i < len(roles); i += 2 {
					ui.Row(c.Key(fmt.Sprintf("pick-row-%d", i))).WidthPercent(100).Gap(4).Children(func() {
						renderRole(roles[i], true)
						if i+1 < len(roles) {
							renderRole(roles[i+1], true)
						} else {
							ui.Box(c).Grow(1).MinWidth(0)
						}
					})
				}
				return
			}
			for _, role := range roles {
				renderRole(role, false)
			}
		})
	}
	panel := chrome.DropdownPanel(ui.Column(c.Key("board-ai-picker")), theme).Radius(8).Absolute().Left(left).Top(top).Width(menuW).Padding(12).Gap(4).Role(ui.RoleMenu).Label(i18n.T("接入新节点"))
	if maxPanelH > 0 {
		panel.MaxHeight(maxPanelH)
	}
	panel.Children(func() {
		ui.Row(c).WidthPercent(100).Padding(4, 8, 8, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(aiTypeColor(pk.typ, o.Theme.Dark)).Shrink(0)
			boardSectionLabel(c, st, title)
		})
		if needScroll {
			ui.Scroll(c.Key("board-ai-picker-list")).WidthPercent(100).MinHeight(0).MaxHeight(listMaxH).PaddingEnd(scrollbarGutter).Children(renderItems)
		} else {
			renderItems()
		}
		if boardFlatButton(c, "pick-cancel", i18n.T("取消"), false, st).WidthPercent(100).Height(28).Clicked() {
			s.picker = nil
		}
	})
}
