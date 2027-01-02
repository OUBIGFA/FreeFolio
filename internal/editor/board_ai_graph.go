package editor

import (
	"math"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// The node graph's interaction ports LiteGraph's (Comfy-Org/litegraph.js,
// MIT, revision ea0e1a85) and OpenTV's semantic node-graph UX
// (nexu-io/opentv, Apache-2.0):
//   - LinkConnector: dragging from an output connects to an input; from a
//     free input, to an output; from a linked input, the link is picked up
//     (MovingInputLink) and dropping it on nothing disconnects it;
//   - Clicking a port directly (without dragging) opens the quick-connect
//     picker to spawn a compatible upstream or downstream node and auto-wire it;
//   - a link dropped on a node's body goes to its first free slot of the
//     link's type (findInputByType), on a slot to that slot, replacing its
//     link (connectSlots);
//   - a new link dropped on empty canvas offers the nodes it can feed
//     (release_link_on_empty_shows_menu);
//   - links render as clean arrowless cubic Bezier curves with flowing pulses
//     for running or selected connections and semantic hover/selected badges.
// Board elements that show text, pictures or frames can be sources too, as
// the board is the workflow's material; their links leave their right edge.

// Card geometry, in scene units.
const (
	aiHeader       = 38
	aiSlotRow      = 22
	aiFooter       = 24
	aiPad          = 12
	aiPort         = 5
	aiNodeGap      = 120
	aiCardRadius   = 14
	aiPromptHeight = 136
	// A dragged text field stays between these heights, and a card
	// resized by its text grip at least aiCardMinWidth wide.
	aiTextMinHeight = 30
	aiTextMaxHeight = 1200
	aiCardMinWidth  = 180
)

// aiMediaFirstRole reports whether the node presents its visual/media preview
// at the top of the card as the hero surface, placing compact controls below.
func aiMediaFirstRole(role whiteboard.AIRole) bool {
	switch role {
	case whiteboard.AIImage, whiteboard.AIImageInput, whiteboard.AIOutpaint, whiteboard.AIReframe,
		whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite,
		whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AIEnhance, whiteboard.AILayers,
		whiteboard.AISVG, whiteboard.AICompare, whiteboard.AIVideo, whiteboard.AIAudio,
		whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D,
		whiteboard.AI3DInput, whiteboard.AIRetopo:
		return true
	}
	return false
}

// aiCardLayout places a card's parts in its local coordinates.
type aiCardLayout struct {
	slots            []whiteboard.AISlot
	out              string
	slotTop          float32
	headerRun        ui.Rect
	widgets, preview ui.Rect
	history          ui.Rect
	comparing        bool
	promptWidth      float32
	compactImage     bool
}

func aiRunnableRole(role whiteboard.AIRole) bool {
	switch role {
	case whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AISVG, whiteboard.AIText, whiteboard.AIPromptRefine, whiteboard.AIImage, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite, whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AIVideo, whiteboard.AIAudio, whiteboard.AIConcat, whiteboard.AINote, whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AIRetopo:
		return true
	}
	return false
}

// aiPromptHeightFor is the height of a card's text field: the one the
// user dragged its grip to, else the default for a new card.
func aiPromptHeightFor(n *whiteboard.AINode) float32 {
	if n.Params.TextHeight > 0 {
		return float32(min(max(n.Params.TextHeight, aiTextMinHeight), aiTextMaxHeight))
	}
	return aiPromptHeight
}

// aiInlineShowsPrompt reports whether a default-layout card renders an
// instruction field or disabled prompt notice. Roles without a prompt slot
// (such as SVG conversion) omit the field altogether.
func aiInlineShowsPrompt(n *whiteboard.AINode) bool {
	return n.Role != whiteboard.AISVG
}

// aiInlineShowsModel reports whether a default-layout card renders its model
// selector row.
func aiInlineShowsModel(n *whiteboard.AINode) bool {
	return n.Role != whiteboard.AIReframe || n.Params.ReframeMode == "" || n.Params.ReframeMode == "ai"
}

// aiInlineHasParams reports whether aiInlineParams renders any controls for n.
// Keeping layout height in sync with actual rows prevents empty voids between
// controls and the preview area.
func aiInlineHasParams(n *whiteboard.AINode) bool {
	if n.Role == whiteboard.AI3D {
		return n.Connection != "comfyui-3d"
	}
	if n.Connection == "local-moss" || n.Connection == "comfyui-media" {
		return true
	}
	if n.Connection == "comfyui-svg" || n.Role == whiteboard.AISVG {
		return false
	}
	switch n.Role {
	case whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AILayers, whiteboard.AIEnhance, whiteboard.AIText, whiteboard.AIPromptRefine, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite, whiteboard.AIImage, whiteboard.AIVideo:
		return true
	}
	return false
}

func aiNodeWidgetHeight(n *whiteboard.AINode, linkedPrompt bool) float32 {
	switch n.Role {
	case whiteboard.AIConcat:
		return aiPromptHeightFor(n)
	case whiteboard.AIModel, whiteboard.AIUpscale, whiteboard.AIRetopo, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite, whiteboard.AICompare:
		return 26
	case whiteboard.AILoRA:
		return 26 + 6 + 26
	case whiteboard.AINote:
		return 28
	case whiteboard.AIPrompt, whiteboard.AIImageInput, whiteboard.AI3DInput:
		return 0
	}
	var h float32
	addRow := func(rowH float32) {
		if rowH <= 0 {
			return
		}
		if h > 0 {
			h += 6
		}
		h += rowH
	}
	if aiInlineShowsPrompt(n) {
		if !n.AcceptsPrompt() || linkedPrompt {
			addRow(30)
		} else {
			addRow(aiPromptHeightFor(n))
		}
	}
	if aiInlineShowsModel(n) {
		addRow(26)
	}
	if aiInlineHasParams(n) {
		addRow(26)
	}
	if n.Role == whiteboard.AIImage && n.Params.LoRAStrength != nil {
		addRow(26)
	}
	return h
}

// aiPreviewMin is the least room a role's result needs.
func aiPreviewMin(role whiteboard.AIRole) float32 {
	switch role {
	case whiteboard.AIModel, whiteboard.AILoRA:
		return 0
	case whiteboard.AIPrompt:
		return 80
	case whiteboard.AINote:
		return 44
	case whiteboard.AIConcat:
		return 56
	case whiteboard.AIText, whiteboard.AIPromptRefine:
		return 100
	case whiteboard.AIVideo:
		return 150
	case whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D:
		return 196
	case whiteboard.AI3DInput, whiteboard.AIRetopo:
		return 196
	}
	return 136
}

func aiSlotRows(slots []whiteboard.AISlot, out string) int {
	rows := len(slots)
	if out != "" {
		rows = max(rows, 1)
	}
	return rows
}

// aiMinHeight is the card height that shows every slot, the controls and
// some of the result.
func aiMinHeight(n *whiteboard.AINode) float64 {
	rows := aiSlotRows(whiteboard.AISlots(n), whiteboard.AIOutputType(n.Role))
	linkedPrompt := n.AcceptsPrompt() && n.LinkAt("prompt") != ""
	wh := aiNodeWidgetHeight(n, linkedPrompt)
	pm := aiPreviewMin(n.Role)
	sectionGap := float32(10)
	if wh == 0 || pm == 0 {
		sectionGap = 0
	}
	contentH := aiHeader + 4 + wh + sectionGap + pm + 6 + aiFooter
	if n.ImageHistory() && len(n.Outputs) >= 2 {
		contentH += 110
	}
	portH := aiHeader + 14 + float32(rows)*aiSlotRow + 8 + aiFooter
	return float64(max(contentH, portH))
}

func (b *Board) aiLayout(e *whiteboard.Element, n *whiteboard.AINode) aiCardLayout {
	s := b.aiState()
	var slots []whiteboard.AISlot
	cached, ok := s.nodes[e.ID]
	if n.LinkAt("model") != "" {
		slots = whiteboard.AISlots(b.Scene.AIInputNode(n))
	} else if ok && cached.node == n && cached.layout != nil {
		slots = cached.layout.slots
	} else {
		slots = whiteboard.AISlots(n)
		if ok && cached.node == n {
			cached.layout = &aiCardLayout{slots: slots}
			s.nodes[e.ID] = cached
		}
	}
	l := aiCardLayout{slots: slots, out: whiteboard.AIOutputType(n.Role), slotTop: aiHeader + 14}
	w, h := float32(e.W), float32(e.H)
	innerW := max(0, w-2*aiPad)
	if aiRunnableRole(n.Role) && w >= 180 {
		runW := float32(72)
		if w < 248 && !n.Checkpoint.HasProgress() {
			runW = 56
		}
		if n.Stale && len(n.Outputs) > 0 {
			runW = 92
		}
		l.headerRun = ui.Rect{X: w - aiPad - runW, Y: (aiHeader - 22) / 2, W: runW, H: 22}
	}
	linkedPrompt := b.Scene.AILinkSource(n, "prompt") != nil
	effective := b.Scene.AIInputNode(n)
	wh := aiNodeWidgetHeight(effective, linkedPrompt)
	bodyTop := float32(aiHeader + 2)
	bodyBottom := max(bodyTop, h-aiFooter-6)
	if n.Role == whiteboard.AICompare || n.Role == whiteboard.AIPrompt {
		bodyBottom = max(bodyTop, h-aiPad)
	}
	availTotal := max(0, bodyBottom-bodyTop)

	if n.Role == whiteboard.AIPrompt {
		// A text node's field is its body.
		l.widgets = ui.Rect{X: aiPad, Y: bodyTop, W: innerW, H: availTotal}
		l.preview = ui.Rect{X: aiPad, Y: bodyTop + availTotal, W: innerW}
		return l
	}
	if n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA {
		l.widgets = ui.Rect{X: aiPad, Y: bodyTop + 2, W: innerW, H: wh}
		l.preview = ui.Rect{X: aiPad, Y: bodyBottom, W: innerW}
		return l
	}

	// Only reserve space for rows that are on screen. History can be a
	// single row or an expanded comparison with its own selectors.
	var historyH float32
	if n.ImageHistory() && len(n.Outputs) >= 2 {
		historyH = 26
		if hh := b.aiHistory(e, n); hh.compare {
			// While comparing, lend the instruction area to the images.
			// Exiting restores the exact text height, including custom sizes.
			l.comparing = true
			promptH := aiPromptHeightFor(effective)
			if linkedPrompt || !effective.AcceptsPrompt() {
				promptH = 30
			}
			wh = max(0, wh-promptH-6)
			historyH = 72
			if hh.mode != "two" && hh.mode != "four" {
				historyH = 104
			}
			if h < 480 {
				// On short cards keep just the comparison mode and its A/B
				// selectors. Exit returns to the history and generation rows.
				historyH -= 46
				wh = 0
			}
		}
		availTotal = max(0, availTotal-historyH-6)
	}
	if wh > 0 && n.Role == whiteboard.AIImage && innerW < 304 {
		// On very short, narrow cards keep the model next to the prompt.
		// The two rows of image options are available in All settings.
		l.compactImage = h < 430 && !l.comparing
		if l.compactImage {
			wh -= 32
		} else {
			wh += 32 // Two rows of image options.
		}
	}

	// Compact and legacy cards share the space left by fixed controls.
	// The media gets priority unless the user set a specific text height.
	media := aiMediaFirstRole(n.Role)
	if !l.comparing && !linkedPrompt && aiHasInlineEditor(effective) {
		fixed := wh - aiPromptHeightFor(effective)
		room := max(0, availTotal-fixed-10)
		// In a low, wide card two stacked strips leave neither a useful
		// image nor a readable paragraph. Put them side by side instead.
		if media && innerW >= 304 && room < 246 && effective.Params.TextHeight == 0 {
			left := (innerW - 10) / 2
			l.preview = ui.Rect{X: aiPad, Y: bodyTop, W: left, H: availTotal}
			l.widgets = ui.Rect{X: aiPad + left + 10, Y: bodyTop, W: left, H: availTotal}
			if innerW < 464 {
				// Only the editor goes beside the image. Let the model
				// and its options use the entire width below both.
				l.widgets.X, l.widgets.W = aiPad, innerW
				l.promptWidth = left
				l.preview.H -= fixed
			}
			if historyH > 0 {
				l.history = ui.Rect{X: aiPad, Y: bodyTop + availTotal + 6, W: innerW, H: historyH}
			}
			return l
		}
		textRoom := room - min(aiPreviewMin(n.Role), room/2)
		if media && effective.Params.TextHeight == 0 {
			textRoom = min(textRoom, max(80, room*.30))
			if l.compactImage {
				textRoom = min(textRoom, max(56, room-100))
			}
		}
		wh = min(wh, fixed+max(aiTextMinHeight, textRoom))
	}

	if media {
		gap := float32(10)
		if wh == 0 {
			gap = 0
		}
		prevH := max(0, availTotal-wh-gap)
		l.preview = ui.Rect{X: aiPad, Y: bodyTop, W: innerW, H: prevH}
		widgetTop := bodyTop + prevH + gap
		if historyH > 0 {
			l.history = ui.Rect{X: aiPad, Y: bodyTop + prevH + 6, W: innerW, H: historyH}
			widgetTop += historyH + 6
		}
		l.widgets = ui.Rect{X: aiPad, Y: widgetTop, W: innerW, H: wh}
		return l
	}
	// Text / prompt-refine / concat / note: controls on top, result below.
	l.widgets = ui.Rect{X: aiPad, Y: bodyTop, W: innerW, H: wh}
	outGap := float32(10)
	if wh == 0 {
		outGap = 0
	}
	outTop := bodyTop + wh + outGap
	avail := max(0, bodyBottom-outTop)
	l.preview = ui.Rect{X: aiPad, Y: outTop, W: innerW, H: avail}
	return l
}

// aiInputPoint is an input slot's point on the board.
func aiInputPoint(e *whiteboard.Element, l aiCardLayout, i int) whiteboard.Point {
	return whiteboard.Point{e.X, e.Y + float64(l.slotTop) + float64(i)*aiSlotRow + aiSlotRow/2}
}

// aiOutputPoint is a node's output slot on the board.
func aiOutputPoint(e *whiteboard.Element, l aiCardLayout) whiteboard.Point {
	return whiteboard.Point{e.X + e.W, e.Y + float64(l.slotTop) + aiSlotRow/2}
}

// aiSourcePoint is where links from an element start: a node's output
// slot, or the middle of another element's right edge.
func (b *Board) aiSourcePoint(e *whiteboard.Element) whiteboard.Point {
	if n := b.aiNode(e); n != nil {
		return aiOutputPoint(e, b.aiLayout(e, n))
	}
	box := b.elementBounds(e)
	return whiteboard.Point{box.X + box.W, box.Y + box.H/2}
}

// aiSpline ports dim0/canvas-harness autoRouteControls, with fixed outward
// normals for the node editor's right output and left input ports.
func aiSpline(a, z whiteboard.Point) [4]whiteboard.Point {
	d := math.Min(200, whiteboard.Distance(a, z)*0.4)
	return [4]whiteboard.Point{a, {a[0] + d, a[1]}, {z[0] - d, z[1]}, z}
}

// aiSplineAt is the curve's point at t: computeConnectionPoint.
func aiSplineAt(c [4]whiteboard.Point, t float64) whiteboard.Point {
	c1, c2, c3, c4 := (1-t)*(1-t)*(1-t), 3*(1-t)*(1-t)*t, 3*(1-t)*t*t, t*t*t
	return whiteboard.Point{c1*c[0][0] + c2*c[1][0] + c3*c[2][0] + c4*c[3][0], c1*c[0][1] + c2*c[1][1] + c3*c[2][1] + c4*c[3][1]}
}

// aiLinkRef names a link by its input.
type aiLinkRef struct{ node, slot string }

// aiLink is a drawn link.
type aiLink struct {
	aiLinkRef
	from      *whiteboard.Element
	typ       string
	slotLabel string
	curve     [4]whiteboard.Point
}

// aiLinks are the board's live links, in scene order of their nodes.
func (b *Board) aiLinks() []aiLink {
	s := b.aiState()
	signature := uint64(len(b.Scene.Elements))
	for _, e := range b.Scene.Elements {
		signature = (signature ^ uint64(e.Version) ^ uint64(e.VersionNonce)) * 1099511628211
		if e.IsDeleted {
			signature ^= 1
		}
	}
	if s.linkScene == b.Scene && s.linkSignature == signature {
		return s.links
	}
	var out []aiLink
	for _, e := range b.Scene.Elements {
		n := b.aiNode(e)
		if n == nil || e.IsDeleted || len(n.Links) == 0 {
			continue
		}
		l := b.aiLayout(e, n)
		for i, sl := range l.slots {
			from := b.Scene.AILinkSource(n, sl.Name)
			if from == nil || from.ID == e.ID {
				continue
			}
			linkType := sl.Type
			if strings.Contains(linkType, ",") {
				if srcType := b.Scene.AISourceType(from); srcType != "" {
					linkType = srcType
				}
			}
			out = append(out, aiLink{aiLinkRef{e.ID, sl.Name}, from, linkType, aiSlotLabel(sl), aiSpline(b.aiSourcePoint(from), aiInputPoint(e, l, i))})
		}
	}
	s.linkScene, s.linkSignature, s.links = b.Scene, signature, out
	return s.links
}

// The canvas adds a tolerance around cards. In a tight gap it can swallow
// an exposed link, so only the actual card gets priority over that link.
func (b *Board) aiCardCoversLink(p whiteboard.Point, hit *whiteboard.Element) bool {
	return b.aiNode(hit) != nil && b.elementBounds(hit).Contains(p)
}

func (b *Board) visibleAILinkAt(p whiteboard.Point, hit *whiteboard.Element) *aiLink {
	if b.aiCardCoversLink(p, hit) {
		return nil
	}
	return b.aiLinkHit(p)
}

// The canvas paints card headers, so sibling order alone cannot keep
// a link's larger hit target from intercepting a drag on a header.
func (b *Board) aiLinkControlHit(x, y float32, _ ui.Rect) bool {
	p := b.scenePoint(x-b.lastRect.X, y-b.lastRect.Y)
	return !b.aiCardCoversLink(p, b.canvasHit(p))
}

// aiLinkHit is the link under a board point, by the curve's distance.
func (b *Board) aiLinkHit(p whiteboard.Point) *aiLink {
	tol := 6 / max(0.25, b.Zoom)
	links := b.aiLinks()
	for i := len(links) - 1; i >= 0; i-- {
		if !whiteboard.PointsBounds(links[i].curve[:]).Expand(tol).Contains(p) {
			continue
		}
		prev := links[i].curve[0]
		for k := 1; k <= 24; k++ {
			next := aiSplineAt(links[i].curve, float64(k)/24)
			if whiteboard.SegmentDistance(p, prev, next) <= tol {
				return &links[i]
			}
			prev = next
		}
	}
	return nil
}

// aiTypeColor is a slot's and a link's color by what flows through it, as
// LiteGraph colors its types. These muted hues are functional, the one place
// a node shows more than the board's single accent (docs/ui-design.md).
func aiTypeColor(typ string, dark bool) ui.Color {
	typ, _, _ = strings.Cut(typ, ",")
	switch typ {
	case whiteboard.AIType3D, whiteboard.AITypeModel:
		return ui.Hex("#9562CD")
	case whiteboard.AITypeImage:
		if dark {
			return ui.Hex("#34D399")
		}
		return ui.Hex("#15803D")
	case whiteboard.AITypeVideo:
		if dark {
			return ui.Hex("#FB923C")
		}
		return ui.Hex("#C2410C")
	}
	if dark {
		return ui.Hex("#60A5FA")
	}
	return ui.Hex("#2563EB")
}

func aiSplinePath(c [4]whiteboard.Point) *ui.Path {
	return new(ui.Path).Cap(ui.RoundCap).MoveTo(float32(c[0][0]), float32(c[0][1])).CubeTo(float32(c[1][0]), float32(c[1][1]), float32(c[2][0]), float32(c[2][1]), float32(c[3][0]), float32(c[3][1]))
}

// paintAILink draws a clean, arrowless cubic Bezier data cable matching
// OpenTV's SemanticEdge styling. Node links remain separate from drawing
// arrows and retain their typed slot semantics.
func (b *Board) paintAILink(p *ui.Painter, c [4]whiteboard.Point, color ui.Color, width, zoom float32) {
	p.Transform(ui.Scaling(1/zoom, 1/zoom), 0, 0, func() {
		scaled := c
		for index := range c {
			scaled[index] = whiteboard.ScalePoint(c[index], float64(zoom))
		}
		p.StrokePath(aiSplinePath(scaled), max(1.6, width*zoom), color)
	})
}

func (b *Board) aiLinkRunState(fromID, toID string) string {
	s := b.aiState()
	toRun := s.runs[toID]
	fromRun := s.runs[fromID]
	if toRun != nil {
		switch toRun.status {
		case "running":
			return "pulsing"
		case "queued":
			if fromRun != nil && fromRun.status == "running" {
				return "pulsing"
			}
		case "done", "cached":
			if fromRun == nil || (fromRun.status != "error" && fromRun.status != "blocked") {
				return "done"
			}
		case "blocked":
			return "error"
		}
	}
	if fromRun != nil && (fromRun.status == "error" || fromRun.status == "blocked") {
		return "error"
	}
	return ""
}

func (b *Board) paintAILinkPulse(p *ui.Painter, c [4]whiteboard.Point, color ui.Color, width, zoom, phase float32) {
	if b.reduceMotion {
		b.paintAILink(p, c, color, width+0.4, zoom)
		return
	}
	startT := float64(max(0, phase-0.18))
	endT := float64(min(1, phase))
	if endT <= startT {
		return
	}
	const steps = 12
	p.Transform(ui.Scaling(1/zoom, 1/zoom), 0, 0, func() {
		path := new(ui.Path).Cap(ui.RoundCap)
		for i := 0; i <= steps; i++ {
			t := startT + (endT-startT)*(float64(i)/steps)
			pt := whiteboard.ScalePoint(aiSplineAt(c, t), float64(zoom))
			if i == 0 {
				path.MoveTo(float32(pt[0]), float32(pt[1]))
			} else {
				path.LineTo(float32(pt[0]), float32(pt[1]))
			}
		}
		p.StrokePath(path, max(2.2, (width+1.4)*zoom), color)
		head := whiteboard.ScalePoint(aiSplineAt(c, endT), float64(zoom))
		r := max(2.5, 3.2*zoom)
		p.Fill(ui.Rect{X: float32(head[0]) - r, Y: float32(head[1]) - r, W: r * 2, H: r * 2}, color, r)
	})
}

// paintAILinks draws the stored links, under the cards and over the rest.
func (b *Board) paintAILinks(p *ui.Painter, dark bool, viewport whiteboard.Box, zoom float32) {
	s := b.aiState()
	clear(s.linkedOut)
	phase := float32(math.Mod(float64(p.Now().UnixMilli())/1100.0, 1.0))
	anyPulsing := false
	restingAlpha := float32(0.48)
	if dark {
		restingAlpha = 0.56
	}
	for _, l := range b.aiLinks() {
		s.linkedOut[l.from.ID] = true
		if !viewport.Intersects(whiteboard.PointsBounds(l.curve[:]).Expand(8)) {
			continue
		}
		color := aiTypeColor(l.typ, dark)
		state := b.aiLinkRunState(l.from.ID, l.node)
		selectedEnd := b.Selected[l.from.ID] || b.Selected[l.node]
		switch state {
		case "pulsing":
			b.paintAILink(p, l.curve, color.Alpha(0.42), 2.0, zoom)
			b.paintAILinkPulse(p, l.curve, color, 2.2, zoom, phase)
			anyPulsing = true
		case "done":
			if selectedEnd {
				b.paintAILink(p, l.curve, color.Alpha(0.92), 2.1, zoom)
				b.paintAILinkPulse(p, l.curve, color, 2.0, zoom, phase)
				anyPulsing = true
			} else {
				b.paintAILink(p, l.curve, color.Alpha(restingAlpha+0.12), 1.85, zoom)
			}
		case "error":
			b.paintAILink(p, l.curve, color.Alpha(0.32), 1.75, zoom)
		default:
			if selectedEnd {
				b.paintAILink(p, l.curve, color.Alpha(0.92), 2.1, zoom)
				b.paintAILinkPulse(p, l.curve, color, 2.0, zoom, phase)
				anyPulsing = true
			} else {
				b.paintAILink(p, l.curve, color.Alpha(restingAlpha), 1.75, zoom)
			}
		}
	}
	if anyPulsing && !b.reduceMotion {
		p.AnimationFrame()
	}
}

// paintAIOverlay draws, in board units, what is not part of the scene: the
// hovered or selected link and the link being dragged.
func (b *Board) paintAIOverlay(p *ui.Painter, dark bool) {
	s := &b.ai
	if d := s.drag; d != nil && d.live {
		var a, z whiteboard.Point
		switch {
		case d.from != "":
			a, z = b.aiSourcePoint(b.Scene.ElementByID(d.from)), d.at
			if t := b.Scene.ElementByID(d.target); t != nil {
				n := b.aiNode(t)
				l := b.aiLayout(t, n)
				for i, sl := range l.slots {
					if sl.Name == d.targetSlot {
						z = aiInputPoint(t, l, i)
					}
				}
			}
		default:
			to := b.Scene.ElementByID(d.to)
			l := b.aiLayout(to, b.aiNode(to))
			for i, sl := range l.slots {
				if sl.Name == d.slot {
					z = aiInputPoint(to, l, i)
				}
			}
			a = d.at
			if t := b.Scene.ElementByID(d.target); t != nil {
				a = b.aiSourcePoint(t)
			}
		}
		curve := aiSpline(a, z)
		color := aiTypeColor(d.typ, dark)
		b.paintAILink(p, curve, color.Alpha(0.55), 2.2, float32(b.Zoom))
		phase := float32(math.Mod(float64(p.Now().UnixMilli())/1100.0, 1.0))
		if d.to != "" {
			phase = 1 - phase
		}
		b.paintAILinkPulse(p, curve, color, 2.2, float32(b.Zoom), phase)
		if !b.reduceMotion {
			p.AnimationFrame()
		}
		return
	}
	if pk := s.picker; pk != nil {
		var a, z whiteboard.Point
		if pk.from != "" {
			if fromEl := b.Scene.ElementByID(pk.from); fromEl != nil {
				a, z = b.aiSourcePoint(fromEl), pk.at
			}
		} else if toEl := b.Scene.ElementByID(pk.to); toEl != nil {
			l := b.aiLayout(toEl, b.aiNode(toEl))
			for i, sl := range l.slots {
				if sl.Name == pk.slot {
					z = aiInputPoint(toEl, l, i)
					break
				}
			}
			a = pk.at
		}
		if a != (whiteboard.Point{}) || z != (whiteboard.Point{}) {
			curve := aiSpline(a, z)
			color := aiTypeColor(pk.typ, dark)
			b.paintAILink(p, curve, color.Alpha(0.65), 2.0, float32(b.Zoom))
			r := float32(4.0 / max(0.25, b.Zoom))
			p.Fill(ui.Rect{X: float32(pk.at[0]) - r, Y: float32(pk.at[1]) - r, W: r * 2, H: r * 2}, color, r)
		}
	}
	var shown *aiLink
	if s.link != nil {
		for _, l := range b.aiLinks() {
			if l.aiLinkRef == *s.link {
				shown = &l
			}
		}
		if shown == nil {
			s.link = nil
		}
	}
	if shown == nil && b.mode == "" && b.Tool == ToolSelect {
		shown = b.aiHoveredLink()
	}
	if shown == nil {
		return
	}
	color := aiTypeColor(shown.typ, dark)
	b.paintAILink(p, shown.curve, color, 2.6, float32(b.Zoom))
	// Reveal a crisp midpoint handle only when hovered or selected.
	mid := aiSplineAt(shown.curve, .5)
	radius := float32(4.5 / max(0.25, b.Zoom))
	halo := radius + float32(1.75/max(0.25, b.Zoom))
	canvasBg := aiNodePalette("text", dark).canvasBg
	p.Fill(ui.Rect{X: float32(mid[0]) - halo, Y: float32(mid[1]) - halo, W: halo * 2, H: halo * 2}, canvasBg, halo)
	p.Fill(ui.Rect{X: float32(mid[0]) - radius, Y: float32(mid[1]) - radius, W: radius * 2, H: radius * 2}, color, radius)
	if s.link != nil && *s.link == shown.aiLinkRef {
		phase := float32(math.Mod(float64(p.Now().UnixMilli())/1100.0, 1.0))
		b.paintAILinkPulse(p, shown.curve, color, 2.4, float32(b.Zoom), phase)
		if !b.reduceMotion {
			p.AnimationFrame()
		}
	}
}

// The canvas tracks pointer coordinates even under a text field.
func (b *Board) aiHoveredLink() *aiLink {
	if b.ai.hoverTextArea {
		return nil
	}
	link := b.aiLinkHit(b.hover)
	if link != nil && b.aiCardCoversLink(b.hover, b.canvasHit(b.hover)) {
		return nil
	}
	return link
}

// aiLinkControls gives the small centre marker a screen-sized hit target.
// Selecting reveals a delete button; disconnection requires a second click.
func (b *Board) aiLinkControls(c *ui.Context, o BoardOptions) {
	if o.AI == nil || b.ReadOnly || b.Tool != ToolSelect || b.spaceDown || b.mode != "" || b.editing != nil {
		return
	}
	hovered := b.aiHoveredLink()
	for _, l := range b.aiLinks() {
		mid := aiSplineAt(l.curve, .5)
		x, y, _, _ := b.canvasRect(mid[0], mid[1], 0, 0)
		if x < 0 || y < 0 || x > b.lastRect.W || y > b.lastRect.H {
			continue
		}
		node := b.Scene.ElementByID(l.node)
		selected := b.ai.link != nil && *b.ai.link == l.aiLinkRef
		hoveredLink := hovered != nil && hovered.aiLinkRef == l.aiLinkRef
		st := boardChromeFor(o.Theme)
		color := aiTypeColor(l.typ, o.Theme.Dark)
		// Links run behind the cards. Their midpoint controls must also
		// stay below card inputs, even when the curve crosses a third node.
		button := ui.ButtonBase(c.Key("board-ai-link:"+l.node+":"+l.slot)).
			Absolute().ZIndex(0).Left(x-14).Top(y-14).Size(28, 28).Radius(999).HitTest(b.aiLinkControlHit).
			Focusable().Label(i18n.T("选择连线")).Tooltip(i18n.T("选择连线，再次点击删除")).
			Cursor(ui.CursorPointer).Disabled(node == nil || node.Locked)
		if node == nil || node.Locked {
			button.Cursor(ui.CursorNotAllowed)
		}
		if selected && button.PressedOutside() && !hoveredLink {
			b.ai.link = nil
			selected = false
		}
		showPill := (selected || button.Hovered() || hoveredLink) && l.slotLabel != ""
		if showPill {
			pillY := y - 34
			if pillY < 56 {
				pillY = y + 18
			}
			ui.Row(c.Key("board-ai-link-pill:"+l.node+":"+l.slot)).Absolute().ZIndex(0).
				Left(max(8, x-46)).Top(pillY).Height(22).Padding(0, 8).Gap(6).Radius(999).
				AlignItems(ui.Center).Background(st.surface).Border(1, color.Alpha(0.55)).
				PassThrough().Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(color).Shrink(0)
				ui.Text(c, l.slotLabel).FontSize(11).FontWeight(500).TextColor(st.text).NoWrap()
			})
		}
		if selected {
			button.Label(i18n.T("删除连线")).Tooltip(i18n.T("删除连线")).
				Background(st.surface).Border(1, st.danger).Center()
			if button.Hovered() {
				button.Background(st.hover)
			}
			button.Children(func() {
				if icon := boardIcon("trash"); icon != nil {
					ui.Icon(c, icon).FontSize(16).TextColor(st.danger)
				}
			})
		} else if button.Hovered() {
			button.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Stroke(ui.Rect{X: r.X + 5, Y: r.Y + 5, W: 18, H: 18}, color, 9, 2)
			})
		}
		selectLink := func() {
			ref := l.aiLinkRef
			b.ai.link = &ref
			b.Selected = map[string]bool{}
			b.RequestFocus = true
		}
		if button.Clicked() {
			if selected {
				b.deleteAILink(l.aiLinkRef, o)
				b.RequestFocus = true
			} else {
				selectLink()
			}
		}
		chrome.ContextMenu(c, button, func(m *ui.Menu) {
			selectLink()
			b.contextMenu(m, o)
		})
	}
}

// aiSlotHit finds the slot under a board point: a node's outer output handle,
// or one of its outer input handles on the card's edge.
func (b *Board) aiSlotHit(p whiteboard.Point) (id, slot string, output bool) {
	r := max(10/max(0.25, b.Zoom), aiPort+5)
	for i := len(b.Scene.Elements) - 1; i >= 0; i-- {
		e := b.Scene.Elements[i]
		n := b.aiNode(e)
		if n == nil || e.IsDeleted || e.Locked {
			continue
		}
		if !(whiteboard.Box{X: e.X, Y: e.Y, W: e.W, H: e.H}).Expand(r + 60).Contains(p) {
			continue
		}
		l := b.aiLayout(e, n)
		if l.out != "" {
			op := aiOutputPoint(e, l)
			if whiteboard.Distance(p, op) <= r || (p[0] >= op[0]-6 && p[0] <= op[0]+r+40 && math.Abs(p[1]-op[1]) <= aiSlotRow/2 && b.aiLinkHit(p) == nil) {
				return e.ID, "", true
			}
		}
		for k, sl := range l.slots {
			if sl.Disabled {
				continue
			}
			ip := aiInputPoint(e, l, k)
			if whiteboard.Distance(p, ip) <= r || (p[0] >= ip[0]-r-52 && p[0] <= ip[0]+6 && math.Abs(p[1]-ip[1]) <= aiSlotRow/2 && b.aiLinkHit(p) == nil) {
				return e.ID, sl.Name, false
			}
		}
		if (whiteboard.Box{X: e.X, Y: e.Y, W: e.W, H: e.H}).Contains(p) {
			return "", "", false
		}
	}
	return "", "", false
}

// aiDrag is a link being dragged. With from set it looks for an input; with
// to and slot set, for a source.
type aiDrag struct {
	from, to, slot, typ string
	// detach is the link picked up from a linked input, taken off once the
	// pointer moves, so a click on a slot changes nothing.
	detach   *aiLinkRef
	detached bool
	live     bool
	at       whiteboard.Point
	// target and targetSlot are where the link would land.
	target, targetSlot string
	// over is an element under the pointer that cannot take the link.
	over bool
}

// aiBeginDrag starts a link drag from a slot under p, if any.
func (b *Board) aiBeginDrag(p whiteboard.Point) bool {
	id, slot, output := b.aiSlotHit(p)
	if id == "" {
		return false
	}
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	b.ai.link = nil
	if output {
		b.ai.drag = &aiDrag{from: id, typ: whiteboard.AIOutputType(n.Role), at: p}
		return true
	}
	sl, _ := whiteboard.AISlotByName(n, slot)
	if from := b.Scene.AILinkSource(n, slot); from != nil {
		b.ai.drag = &aiDrag{from: from.ID, typ: b.Scene.AISourceType(from), detach: &aiLinkRef{id, slot}, at: p}
		return true
	}
	b.ai.drag = &aiDrag{to: id, slot: slot, typ: sl.Type, at: p}
	return true
}

// aiDragTo follows the pointer, picking up a link on the first move and
// finding where the link would land.
func (b *Board) aiDragTo(p whiteboard.Point) {
	d := b.ai.drag
	d.at = p
	if !d.live && whiteboard.Distance(p, b.start) < 4/b.Zoom {
		return
	}
	d.live = true
	if d.detach != nil && !d.detached {
		b.setAILink(d.detach.node, d.detach.slot, "")
		d.detached = true
	}
	d.target, d.targetSlot, d.over = "", "", false
	pad := 8 / max(0.25, b.Zoom)
	for i := len(b.Scene.Elements) - 1; i >= 0; i-- {
		e := b.Scene.Elements[i]
		if e.IsDeleted || e.Kind == whiteboard.KindText && e.ContainerID != "" || !b.elementBounds(e).Expand(pad).Contains(p) {
			continue
		}
		if d.from != "" {
			n := b.Scene.AIInputNode(b.aiNode(e))
			if n == nil {
				continue
			}
			d.over = true
			if e.ID == d.from || b.Scene.AICreatesCycle(d.from, e.ID) {
				return
			}
			l := b.aiLayout(e, n)
			for k, sl := range l.slots {
				if !sl.Disabled && math.Abs(p[1]-aiInputPoint(e, l, k)[1]) <= aiSlotRow/2 && p[0] <= e.X+e.W/2 && whiteboard.AIValidConnection(d.typ, sl.Type) {
					d.target, d.targetSlot = e.ID, sl.Name
					return
				}
			}
			if sl, ok := whiteboard.AIFindInputByType(n, d.typ); ok {
				d.target, d.targetSlot = e.ID, sl.Name
			}
			return
		}
		typ := b.Scene.AISourceType(e)
		if typ == "" || e.ID == d.to {
			continue
		}
		d.over = true
		if whiteboard.AIValidConnection(typ, d.typ) && !b.Scene.AICreatesCycle(e.ID, d.to) {
			d.target = e.ID
		}
		return
	}
}

// aiDrop ends a drag: connects where the link would land, disconnects a
// picked-up link dropped on nothing, offers new nodes on empty canvas, or
// opens the port quick-connect menu on a plain click (without dragging) on a
// free slot, adapted from OpenTV's port-click QuickConnectMenu (Apache-2.0).
// It reports whether the scene changed.
func (b *Board) aiDrop(o BoardOptions) bool {
	d := b.ai.drag
	b.ai.drag = nil
	if d == nil {
		return false
	}
	if !d.live {
		if d.detach != nil {
			return false
		}
		anchor := d.at
		if d.from != "" {
			if e := b.Scene.ElementByID(d.from); e != nil {
				anchor = b.aiSourcePoint(e)
				anchor[0] += 16 / max(0.25, b.Zoom)
			}
		} else if d.to != "" {
			if e := b.Scene.ElementByID(d.to); e != nil {
				l := b.aiLayout(e, b.aiNode(e))
				for i, sl := range l.slots {
					if sl.Name == d.slot {
						anchor = aiInputPoint(e, l, i)
						anchor[0] -= 16 / max(0.25, b.Zoom)
						break
					}
				}
			}
		}
		b.ai.picker = &aiPicker{at: anchor, from: d.from, to: d.to, slot: d.slot, typ: d.typ, portClick: true}
		return false
	}
	switch {
	case d.target != "" && d.from != "":
		b.setAILink(d.target, d.targetSlot, d.from)
		return true
	case d.target != "":
		b.setAILink(d.to, d.slot, d.target)
		return true
	case d.detached || d.over:
		return d.detached
	}
	b.ai.picker = &aiPicker{at: d.at, from: d.from, to: d.to, slot: d.slot, typ: d.typ}
	return false
}

// setAILink links from into a node's slot ("" disconnects it) and grows
// the card to show its slots. The caller records the undo step.
func (b *Board) setAILink(nodeID, slot, from string) {
	e := b.Scene.ElementByID(nodeID)
	n := b.aiNode(e)
	if n == nil {
		return
	}
	next := *n
	if from == "" {
		next.Disconnect(slot)
	} else {
		saved := next.Connection
		next.Connection = b.Scene.AIInputNode(n).Connection
		next.Connect(slot, from)
		next.Connection = saved
	}
	if h := aiMinHeight(&next); e.H < h {
		e.H = h
	}
	b.err = whiteboard.SetAINode(e, &next)
	b.Scene.MarkAIDownstreamStale([]string{nodeID}, true, "连线输入已变化")
}

// connectAI links an element into a node's first free slot of its type,
// as a link dropped on the node's body. Board material (content) goes to
// the first free slot that is not the instruction's, so a selection fed
// to a node never replaces what the user wrote; it takes the instruction
// slot only when nothing else fits. It fails when nothing fits or the link
// would make a cycle.
func (b *Board) connectAI(from, to *whiteboard.Element, content bool) error {
	n := b.Scene.AIInputNode(b.aiNode(to))
	typ := b.Scene.AISourceType(from)
	if n == nil || typ == "" {
		return errAI(i18n.T("只能连接到 AI 节点的输入"))
	}
	if b.Scene.AICreatesCycle(from.ID, to.ID) {
		return errAI(i18n.T("连接会形成循环"))
	}
	if content {
		for _, sl := range whiteboard.AISlots(n) {
			if !sl.Disabled && !sl.Widget && n.LinkAt(sl.Name) == "" && whiteboard.AIValidConnection(typ, sl.Type) {
				b.setAILink(to.ID, sl.Name, from.ID)
				return nil
			}
		}
	}
	sl, ok := whiteboard.AIFindInputByType(n, typ)
	if !ok {
		return errAI(i18n.T("节点没有可接收此类型的输入"))
	}
	b.setAILink(to.ID, sl.Name, from.ID)
	return nil
}

type errAI string

func (e errAI) Error() string { return string(e) }

// deleteAILink removes a link as one undo step.
func (b *Board) deleteAILink(ref aiLinkRef, o BoardOptions) {
	b.ai.link = nil
	node := b.Scene.ElementByID(ref.node)
	if b.ReadOnly || node == nil || node.Locked {
		return
	}
	b.edit(o, func() { b.setAILink(ref.node, ref.slot, "") })
}

// aiPicker is the node menu a link dropped on empty canvas or a port click opens.
type aiPicker struct {
	at                  whiteboard.Point
	from, to, slot, typ string
	portClick           bool
}

// aiPickerRoles are the node roles that can take the dropped link.
func aiPickerRoles(pk *aiPicker) []whiteboard.AIRole {
	var out []whiteboard.AIRole
	if pk.from != "" {
		for _, r := range []whiteboard.AIRole{whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AISVG, whiteboard.AILoRA, whiteboard.AIText, whiteboard.AIPromptRefine, whiteboard.AIImage, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite, whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AIVideo, whiteboard.AIAudio, whiteboard.AIConcat, whiteboard.AICutout, whiteboard.AIUpscale, whiteboard.AICompare, whiteboard.AIRetopo} {
			if _, ok := whiteboard.AIFindInputByType(&whiteboard.AINode{Role: r}, pk.typ); ok {
				out = append(out, r)
			}
		}
		return out
	}
	for _, r := range []whiteboard.AIRole{whiteboard.AI3DInput, whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AIRetopo, whiteboard.AIModel, whiteboard.AILoRA, whiteboard.AIPrompt, whiteboard.AINote, whiteboard.AIText, whiteboard.AIPromptRefine, whiteboard.AIConcat, whiteboard.AIImage, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust, whiteboard.AIComposite, whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AICutout, whiteboard.AIUpscale} {
		if t := whiteboard.AIOutputType(r); t != "" && whiteboard.AIValidConnection(t, pk.typ) {
			out = append(out, r)
		}
	}
	return out
}

// pickAINode adds a node of the role where the link was dropped (or non-overlapping
// beside the anchor node on a port click), linked to the link's other end, as one undo step.
func (b *Board) pickAINode(role whiteboard.AIRole, o BoardOptions) {
	pk := b.ai.picker
	b.ai.picker = nil
	if pk == nil || b.ReadOnly {
		return
	}
	b.edit(o, func() {
		at := pk.at
		e := b.newAINode(role, at, o)
		n := b.aiNode(e)
		if pk.from != "" {
			sl, _ := whiteboard.AIFindInputByType(n, pk.typ)
			b.setAILink(e.ID, sl.Name, pk.from)
		} else {
			b.setAILink(pk.to, pk.slot, e.ID)
		}
		e.X, e.Y = at[0]-e.W/2, at[1]-e.H/2
		if pk.portClick {
			anchorID := pk.from
			if anchorID == "" {
				anchorID = pk.to
			}
			if anchor := b.Scene.ElementByID(anchorID); anchor != nil {
				pos := b.Scene.AIQuickSpawnPosition(anchor, pk.from != "", e.W, e.H)
				e.X, e.Y = pos[0], pos[1]
			}
		}
		whiteboard.Touch(e)
		b.selectIDs([]string{e.ID})
	})
}
