package editor

import (
	"fmt"
	"strconv"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Comparison is view state only. Current remains the image supplied to
// downstream nodes; read-only browsing has a temporary selection instead.
type aiImageHistory struct {
	compare  bool
	a, b     int
	c, d     int
	mode     string
	split    float32
	view     int
	current  int
	revision int64
}

func aiImageBatchCount(n *whiteboard.AINode) int {
	if !n.ImageHistory() {
		return 1
	}
	count := max(1, n.Params.Count)
	if len(n.Outputs) == 0 {
		return min(4, count)
	}
	current := max(0, min(n.Current, len(n.Outputs)-1))
	run := n.Outputs[current].Run
	if run > 0 {
		start, end := current, current+1
		for start > 0 && n.Outputs[start-1].Run == run {
			start--
		}
		for end < len(n.Outputs) && n.Outputs[end].Run == run {
			end++
		}
		count = max(count, end-start)
	}
	return min(4, count)
}

// Expand in the same undo step as changing the batch or receiving results.
// Keep the board viewport and the node's position stable, and never shrink a
// node the user made larger. Each tile gets the area of a full single image.
func growAIImageGallery(e *whiteboard.Element, n *whiteboard.AINode) {
	count := aiImageBatchCount(n)
	if count < 2 {
		// A second single-image run needs a history row, not a gallery.
		// The compact layout also fits that row on a short canvas.
		if n.ImageHistory() && len(n.Outputs) >= 2 {
			e.H = max(e.H, 300)
		}
		return
	}
	e.W = max(e.W, 720)
	rows := 1
	if count > 2 {
		rows = 2
	}
	const gridGap = 8.0
	tileWidth := (e.W - 2*aiPad - gridGap) / 2
	preview := float64(rows)*(tileWidth+26) + float64(rows-1)*gridGap
	e.H = max(e.H, aiMinHeight(n)-float64(aiPreviewMin(n.Role))+preview+70)
}

func (b *Board) aiHistory(e *whiteboard.Element, n *whiteboard.AINode) *aiImageHistory {
	s := b.aiState()
	if s.history == nil {
		s.history = map[string]*aiImageHistory{}
	}
	h := s.history[e.ID]
	if h == nil {
		h = &aiImageHistory{a: max(0, n.Current-1), b: n.Current, split: .5, view: -1, current: n.Current}
		s.history[e.ID] = h
	}
	_, nonce := e.ShapeRevision()
	if h.revision != nonce {
		h.view = -1
		h.revision = nonce
	}
	if h.current != n.Current {
		// Selecting another output (or completing a run) returns to that
		// image so the displayed reference agrees with downstream input.
		h.compare, h.current = false, n.Current
	}
	h.a = max(0, min(h.a, len(n.Outputs)-1))
	h.b = max(0, min(h.b, len(n.Outputs)-1))
	h.c = max(0, min(h.c, len(n.Outputs)-1))
	h.d = max(0, min(h.d, len(n.Outputs)-1))
	if len(n.Outputs) < 2 {
		h.compare = false
	}
	return h
}

func (b *Board) aiHistoryCurrent(e *whiteboard.Element, n *whiteboard.AINode) int {
	h := b.aiHistory(e, n)
	if (b.ReadOnly || e.Locked) && h.view >= 0 {
		return h.view
	}
	return max(0, min(n.Current, len(n.Outputs)-1))
}

func (b *Board) aiSelectImage(o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, index int) {
	if index < 0 || index >= len(n.Outputs) {
		return
	}
	b.aiHistory(e, n).compare = false
	if b.ReadOnly || e.Locked {
		b.aiHistory(e, n).view = index
		return
	}
	b.updateAINode(o, e.ID, func(n *whiteboard.AINode) { n.Current = index })
}

func (b *Board) aiPreviewPaths(e *whiteboard.Element, n *whiteboard.AINode) []string {
	if n.Role == whiteboard.AICompare {
		var paths []string
		for _, slot := range []string{"a", "b"} {
			from := b.Scene.AILinkSource(n, slot)
			if from == nil {
				continue
			}
			if fn := b.aiNode(from); fn != nil && (fn.ImageHistory() || fn.Role == whiteboard.AICutout || fn.Role == whiteboard.AIUpscale) {
				if rel := b.DisplayedAIImage(from.ID); rel != "" {
					paths = append(paths, rel)
				}
			}
		}
		return paths
	}
	if n.ImageHistory() && len(n.Outputs) > 0 {
		var paths []string
		for _, index := range b.aiHistoryImages(e, n) {
			paths = append(paths, n.Outputs[index].Path)
		}
		return paths
	}
	if out := n.Output(); out != nil && (out.Kind == "image" || out.Kind == "svg" || out.Kind == "3d" && model3d.Previewable(out.Path)) && out.Path != "" {
		return []string{out.Path}
	}
	return nil
}

// The current output selects a batch, while comparison picks remain local to
// the view. Legacy outputs without run metadata are still browsed individually.
func (b *Board) aiHistoryImages(e *whiteboard.Element, n *whiteboard.AINode) []int {
	h := b.aiHistory(e, n)
	if h.compare {
		if h.mode == "four" {
			return []int{h.a, h.b, h.c, h.d}
		}
		return []int{h.a, h.b}
	}
	current := b.aiHistoryCurrent(e, n)
	run := n.Outputs[current].Run
	start, end := current, current+1
	if run > 0 {
		for start > 0 && n.Outputs[start-1].Run == run {
			start--
		}
		for end < len(n.Outputs) && n.Outputs[end].Run == run {
			end++
		}
	}
	// Providers normally return at most four. Keep larger legacy batches
	// reachable through history, four at a time, without discarding results.
	start += (current - start) / 4 * 4
	var indices []int
	for i := start; i < min(start+4, end); i++ {
		indices = append(indices, i)
	}
	return indices
}

// Shared geometry keeps the painted tiles and their click targets aligned.
func aiHistoryCell(r ui.Rect, count, index int) ui.Rect {
	if count <= 1 {
		return r
	}
	rows := 1
	if count > 2 {
		rows = 2
	}
	const gridGap = float32(8)
	w, h := (r.W-gridGap)/2, (r.H-float32(rows-1)*gridGap)/float32(rows)
	return ui.Rect{X: r.X + float32(index%2)*(w+gridGap), Y: r.Y + float32(index/2)*(h+gridGap), W: w, H: h}
}

func aiHistoryLabels(n *whiteboard.AINode) ([]string, []string) {
	values, labels := make([]string, len(n.Outputs)), make([]string, len(n.Outputs))
	layers := map[int]int{}
	for i, out := range n.Outputs {
		values[i] = strconv.Itoa(i)
		if n.Role == whiteboard.AILayers {
			layers[out.Run]++
			if out.Run > 0 {
				labels[i] = fmt.Sprintf(i18n.T("第 %d 层 · 第 %d 次"), layers[out.Run], out.Run)
			} else {
				labels[i] = fmt.Sprintf(i18n.T("第 %d 层"), layers[out.Run])
			}
			continue
		}
		if out.Run > 0 {
			labels[i] = fmt.Sprintf(i18n.T("第 %d 张 · 第 %d 次"), i+1, out.Run)
		} else {
			labels[i] = fmt.Sprintf(i18n.T("第 %d 张"), i+1)
		}
	}
	return values, labels
}

// In narrow cells keep the image number legible. The menu still identifies
// the full image or layer and the run it came from.
func (b *Board) aiHistorySelect(c *ui.Context, o BoardOptions, key, label string, index int, values, labels []string, width float32) (int, bool) {
	shown := labels[index]
	textW, _ := c.MeasureText(0, ui.Span{Text: shown, Font: c.Theme().Font, Size: 12})
	if textW+36 > width {
		shown = "#" + strconv.Itoa(index+1)
	}
	v, changed := b.aiInlineMenu(c, o, key, label, values[index], shown, values, labels, false)
	next, _ := strconv.Atoi(v)
	return next, changed
}

func (b *Board) aiHistoryImageControls(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, l aiCardLayout, x, y, z float32) {
	if !n.ImageHistory() || len(n.Outputs) == 0 || l.preview.H <= 12 {
		return
	}
	h := b.aiHistory(e, n)
	if h.compare && h.mode != "two" && h.mode != "four" {
		return
	}
	images := b.aiHistoryImages(e, n)
	if len(images) <= 1 {
		return
	}
	st := boardChromeFor(o.Theme)
	values, labels := aiHistoryLabels(n)
	for i, index := range images {
		r := aiHistoryCell(l.preview, len(images), i)
		ui.Row(c.Key(fmt.Sprintf("ai-image-cell-%s-%d", e.ID, i))).Absolute().Left(x+(r.X+4)*z).Top(y+(r.Y+r.H-25)*z).Size(max(0, r.W-8), 24).TransformOrigin(0, 0).Scale(z, z).Gap(8).AlignItems(ui.Center).Children(func() {
			if h.compare {
				field := []string{"对比图片 A", "对比图片 B", "对比图片 C", "对比图片 D"}[i]
				ui.Box(c).Size(18, 18).Radius(8).Background(st.surface).Border(1, st.border).Center().Shrink(0).Children(func() {
					ui.Text(c, string(rune('A'+i))).FontSize(11).FontWeight(600).TextColor(st.text)
				})
				if selected, ok := b.aiHistorySelect(c, o, "image", i18n.T(field), index, values, labels, r.W-96); ok {
					*[]*int{&h.a, &h.b, &h.c, &h.d}[i] = selected
				}
			} else {
				selected := index == b.aiHistoryCurrent(e, n)
				label := i18n.T("设为输出")
				if selected {
					label = i18n.T("已选输出")
				}
				if boardFlatButton(c, "select", label, selected, st).Height(22).Grow(1).MinWidth(0).PaddingX(8).Label(fmt.Sprintf(i18n.T("使用第 %d 张图片"), index+1)).Clicked() {
					b.aiSelectImage(o, e, n, index)
				}
			}
			if o.AI.OpenHistoryImage != nil && boardFlatButton(c, "open", i18n.T("查看"), false, st).Height(22).PaddingX(12).Label(fmt.Sprintf(i18n.T("查看第 %d 张图片"), index+1)).Clicked() {
				o.AI.OpenHistoryImage(e.ID, index)
			}
		})
	}
}

func (b *Board) aiHistoryControls(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, l aiCardLayout, x, y, z float32) {
	if l.history.H == 0 {
		return
	}
	h := b.aiHistory(e, n)
	current := b.aiHistoryCurrent(e, n)
	values, labels := aiHistoryLabels(n)
	st := boardChromeFor(o.Theme)
	ins := aiInspectorColors(o.Theme)
	navRow := func() {
		// The selected node already has fixed-size arrows in its toolbar.
		inlineArrows := !b.Selected[e.ID] || len(b.Selected) != 1
		if inlineArrows && boardFlatIconButton(c, "previous", iconChevronLeft, 14, i18n.T("上张图片"), false, current == 0, st, z).Clicked() {
			b.aiSelectImage(o, e, n, current-1)
		}
		width := l.history.W - 84
		if inlineArrows {
			width -= 64
		}
		if index, ok := b.aiHistorySelect(c, o, "current", i18n.T("图片历史"), current, values, labels, width); ok {
			b.aiSelectImage(o, e, n, index)
		}
		if inlineArrows && boardFlatIconButton(c, "next", iconChevronRight, 14, i18n.T("下张图片"), false, current == len(n.Outputs)-1, st, z).Clicked() {
			b.aiSelectImage(o, e, n, current+1)
		}
		text, label := i18n.T("对比"), i18n.T("对比图片")
		if h.compare {
			text, label = i18n.T("退出"), i18n.T("退出对比")
		}
		compareBtn := boardFlatButton(c, "compare", text, h.compare, st).Height(26).PaddingX(10).Radius(8).Label(label).Disabled(len(n.Outputs) < 2)
		if !h.compare {
			if !compareBtn.Hovered() {
				compareBtn.Background(ins.fieldBg)
			}
			borderCol := ins.fieldBorder
			if compareBtn.Hovered() {
				borderCol = st.border
			}
			compareBtn.Border(1, borderCol)
		}
		if compareBtn.Clicked() {
			images := b.aiHistoryImages(e, n)
			h.compare = !h.compare
			if h.compare {
				h.mode = "slider"
				h.b, h.a = current, max(0, current-1)
				if h.a == h.b {
					h.a = min(current+1, len(n.Outputs)-1)
				}
				h.c, h.d = min(current+2, len(n.Outputs)-1), min(current+3, len(n.Outputs)-1)
				if len(images) > 1 {
					h.a, h.b, h.mode = images[0], images[1], "two"
					if len(images) > 2 {
						h.c, h.d, h.mode = images[2], images[len(images)-1], "four"
					}
				}
			}
		}
	}
	if !h.compare {
		ui.Row(c.Key("ai-history-"+e.ID)).Absolute().Left(x+l.history.X*z).Top(y+l.history.Y*z).Size(l.history.W, l.history.H).TransformOrigin(0, 0).Scale(z, z).Gap(6).AlignItems(ui.Center).Children(navRow)
		return
	}
	history := ui.Column(c.Key("ai-history-"+e.ID)).Absolute().Left(x+l.history.X*z).Top(y+l.history.Y*z).Size(l.history.W, l.history.H).TransformOrigin(0, 0).Scale(z, z).Gap(6)
	compact := l.widgets.H == 0
	if !compact {
		history.Padding(6, 8).Radius(8).Background(st.surfaceMuted)
	}
	history.Children(func() {
		if !compact {
			ui.Row(c).Height(26).Gap(6).AlignItems(ui.Center).Children(navRow)
		}
		ui.Row(c).Height(26).Gap(2).Padding(2).Radius(8).Background(st.surface).AlignItems(ui.Center).Children(func() {
			for _, mode := range []struct{ value, label string }{{"slider", "滑杆"}, {"two", "两格"}, {"four", "四格"}} {
				if boardFlatButton(c, mode.value, i18n.T(mode.label), h.mode == mode.value, st).Height(20).Grow(1).Radius(6).Label(i18n.T(mode.label)).Clicked() {
					h.mode = mode.value
				}
			}
			if compact && boardFlatIconButton(c, "exit", iconClose, 14, i18n.T("退出对比"), false, false, st, z).Size(22, 22).Clicked() {
				h.compare = false
			}
		})
		if h.mode == "two" || h.mode == "four" {
			return
		}
		fields := []struct {
			label, description string
			value              *int
		}{{"A", i18n.T("对比图片 A"), &h.a}, {"B", i18n.T("对比图片 B"), &h.b}}
		ui.Row(c).Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, field := range fields {
				ui.Box(c).Size(18, 18).Radius(6).Background(st.surface).Border(1, st.border).Center().Shrink(0).Children(func() {
					ui.Text(c, field.label).FontSize(11).FontWeight(600).TextColor(st.text)
				})
				if index, ok := b.aiHistorySelect(c, o, field.label, field.description, *field.value, values, labels, l.history.W/2-36); ok {
					*field.value = index
				}
			}
		})
	})
	if !h.compare || l.preview.H < 12 {
		return
	}
	b.aiHistoryCompareHandle(c, e, n, l, x, y, z)
}

func (b *Board) aiHistoryCompareHandle(c *ui.Context, e *whiteboard.Element, n *whiteboard.AINode, l aiCardLayout, x, y, z float32) {
	if !n.ImageHistory() || len(n.Outputs) < 2 || l.preview.H < 12 {
		return
	}
	h := b.aiHistory(e, n)
	if !h.compare || h.mode == "two" || h.mode == "four" {
		return
	}
	r := l.preview
	// A fixed full-preview hit area keeps pointer capture stable while the
	// divider moves and prevents the gesture from dragging the board node.
	handle := ui.Box(c.Key("ai-compare-handle-"+e.ID)).Absolute().Left(x+r.X*z).Top(y+r.Y*z).Size(r.W, r.H).TransformOrigin(0, 0).Scale(z, z).Focusable().Role(ui.RoleSlider).Label(i18n.T("图片对比分隔线")).Value(fmt.Sprintf("%.0f%%", h.split*100)).Cursor(ui.CursorResizeEW)
	if _, _, held := handle.Dragged(); held {
		if px, _, ok := handle.PointerPosition(); ok {
			h.split = max(0, min(1, px/r.W))
		}
	}
	if handle.Shortcut(0, ui.KeyLeft) {
		h.split = max(0, h.split-.05)
	}
	if handle.Shortcut(0, ui.KeyRight) {
		h.split = min(1, h.split+.05)
	}
	if handle.Shortcut(0, ui.KeyHome) {
		h.split = 0
	}
	if handle.Shortcut(0, ui.KeyEnd) {
		h.split = 1
	}
}

// The node-local A/B selection and clipped, aspect-preserving comparison
// follow rgthree Image Comparer's interaction, implemented with MyGo.
func (b *Board) paintAIImageHistory(p *ui.Painter, e *whiteboard.Element, n *whiteboard.AINode, r ui.Rect, pal aiNodeColors, zoom float32) {
	h := b.aiHistory(e, n)
	paths := b.aiPreviewPaths(e, n)
	ts := boardTextScale(zoom)
	draw := func(rel string, r ui.Rect) {
		p.Fill(r, pal.mediaBg, 0)
		bm := b.ai.media[rel]
		if bm == nil {
			msg := i18n.T("正在加载图片")
			if b.ai.mediaErr[rel] != nil {
				msg = i18n.T("图片无法读取：") + rel
			}
			tl, _, _ := b.aiCardTextScaled(e.ID+"#history-"+rel, msg, max(0, r.W-20), ui.Font{Size: 12}, ts)
			paintScaledTextLayout(p, tl, r.X+10, r.Y+16, pal.muted, ts)
			return
		}
		iw, ih := bm.natural()
		scale := min(r.W/iw, r.H/ih)
		w, height := iw*scale, ih*scale
		p.ImageRegion(bm.bm, ui.Rect{}, ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-height)/2, W: w, H: height}, ui.ImageOptions{})
	}
	if h.compare && h.mode != "two" && h.mode != "four" {
		p.Clip(r, 8, func() {
			draw(paths[0], r)
			splitX := r.X + r.W*h.split
			p.Clip(ui.Rect{X: splitX, Y: r.Y, W: r.W * (1 - h.split), H: r.H}, 0, func() { draw(paths[1], r) })
			paintCompareDivider(p, r, h.split, zoom)
			s := compareBadgeScale(zoom)
			pad := 8 * s
			b.paintCompareBadge(p, r.X+pad, r.Y+pad, zoom, "A")
			b.paintCompareBadgeRight(p, r.X+r.W-pad, r.Y+pad, zoom, "B")
		})
		p.Stroke(r, pal.divider.Alpha(0.75), 8, 1)
		return
	}
	indices := b.aiHistoryImages(e, n)
	if len(paths) <= 1 {
		p.Clip(r, 8, func() {
			for _, rel := range paths {
				draw(rel, r)
			}
		})
		p.Stroke(r, pal.divider.Alpha(0.75), 8, 1)
		return
	}
	for i, rel := range paths {
		cell := aiHistoryCell(r, len(paths), i)
		selected := !h.compare && indices[i] == b.aiHistoryCurrent(e, n)
		p.Fill(cell, pal.cardBg, 8)
		p.Clip(cell, 8, func() {
			picture := ui.Rect{X: cell.X, Y: cell.Y, W: cell.W, H: max(0, cell.H-26)}
			draw(rel, picture)
			strip := ui.Rect{X: cell.X, Y: cell.Y + picture.H, W: cell.W, H: cell.H - picture.H}
			p.Fill(strip, pal.cardBg, 0)
			p.Line(cell.X, cell.Y+picture.H, cell.X+cell.W, cell.Y+picture.H, 1, pal.divider.Alpha(0.75))
			// Corner tile badge kept clear of center image pixels.
			if picture.W >= 64 && picture.H >= 48 {
				badgeText := fmt.Sprintf("#%d", indices[i]+1)
				badgeBg, badgeInk := ui.RGBA(24, 24, 24, 0.62), ui.RGB(255, 255, 255)
				if h.compare {
					badgeText = string(rune('A' + i))
				} else if selected {
					badgeText = fmt.Sprintf("#%d · %s", indices[i]+1, i18n.T("输出"))
					badgeBg = pal.accent
				}
				bl, bw, bh := b.aiCardTextScaled(fmt.Sprintf("%s#tile-%d-%s", e.ID, i, badgeText), badgeText, 0, ui.Font{Size: 10.5, Weight: 600}, ts)
				br := ui.Rect{X: cell.X + 7, Y: cell.Y + 7, W: bw + 10, H: max(18, bh+4)}
				p.Fill(br, badgeBg, 5)
				paintScaledTextLayout(p, bl, br.X+5, br.Y+(br.H-bh)/2, badgeInk, ts)
			}
		})
		borderCol, borderW := pal.divider, float32(1)
		if selected {
			borderCol, borderW = pal.accent, 2
		}
		p.Stroke(cell, borderCol, 8, borderW)
	}
	if run := b.aiState().runs[e.ID]; run != nil && (run.status == "running" || run.status == "queued") && isAIMediaGeneratingRole(n.Role) {
		b.paintAIRerunBanner(p, e, r, run, pal, zoom)
	}
}
