package editor

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard/rough"
)

type boardPath struct {
	path  *ui.Path
	style whiteboard.Primitive
}
type boardPathCache struct {
	version, nonce int64
	scale          float32
	paths          []boardPath
}
type boardTextCache struct {
	version, nonce int64
	fonts          uint64
	scale          float32
	lines          []*ui.TextLayout
}

type boardBoundsCache struct {
	version, nonce int64
	box            whiteboard.Box
}
type boardViewCache struct {
	layer     *ui.Canvas
	signature uint64
	dark      bool
	zoom      float64
	world     whiteboard.Box
	used      bool
}

func (b *Board) elementBounds(e *whiteboard.Element) whiteboard.Box {
	if b.bounds == nil {
		b.bounds = map[string]boardBoundsCache{}
	}
	if c, ok := b.bounds[e.ID]; ok && c.version == e.Version && c.nonce == e.VersionNonce {
		return c.box
	}
	box := whiteboard.ElementBounds(e)
	b.bounds[e.ID] = boardBoundsCache{e.Version, e.VersionNonce, box}
	return box
}

func boardColor(s string, dark bool) ui.Color {
	if s == "" || s == "none" || s == "transparent" {
		return ui.Color{}
	}
	if len(s) == 4 && s[0] == '#' {
		s = fmt.Sprintf("#%c%c%c%c%c%c", s[1], s[1], s[2], s[2], s[3], s[3])
	}
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil {
		return ui.RGB(30, 30, 30)
	}
	r, g, b := float64((v>>16)&255)/255, float64((v>>8)&255)/255, float64(v&255)/255
	if dark {
		// Excalidraw's invert(93%) hue-rotate(180deg), applied per color.
		r, g, b = .93-.86*r, .93-.86*g, .93-.86*b
		r, g, b = (-.574*r + 1.43*g + .144*b), (.426*r + .43*g + .144*b), (.426*r + 1.43*g - .856*b)
	}
	clamp := func(x float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(1, x)) * 255)) }
	return ui.RGB(clamp(r), clamp(g), clamp(b))
}
func nativeBoardPath(ops []rough.Op, scale float32) *ui.Path {
	p := new(ui.Path).Cap(ui.RoundCap).Join(ui.RoundJoin)
	for _, o := range ops {
		at := func(index int) float32 { return float32(o.Data[index]) * scale }
		switch o.Op {
		case "move":
			p.MoveTo(at(0), at(1))
		case "lineTo":
			p.LineTo(at(0), at(1))
		case "bcurveTo":
			p.CubeTo(at(0), at(1), at(2), at(3), at(4), at(5))
		case "quadTo":
			p.QuadTo(at(0), at(1), at(2), at(3))
		case "close":
			p.Close()
		}
	}
	return p
}
func boardPathScale(zoom float32) float32 {
	if zoom <= 0.125 {
		return 0.125
	}
	return float32(math.Pow(2, math.Ceil(math.Log2(float64(zoom)))))
}

func (b *Board) elementPaths(e *whiteboard.Element, scale float32) []boardPath {
	version, nonce := e.ShapeRevision()
	c, ok := b.paths[e.ID]
	if ok && c.version == version && c.nonce == nonce && c.scale == scale {
		return c.paths
	}
	if !ok || c.version != version || c.nonce != nonce {
		c = boardPathCache{version: version, nonce: nonce}
		for _, primitive := range whiteboard.ElementPrimitives(e) {
			c.paths = append(c.paths, boardPath{style: primitive})
		}
	}
	c.scale = scale
	for index := range c.paths {
		p := c.paths[index].style
		np := nativeBoardPath(p.Ops, scale)
		if len(p.Dash) > 0 {
			ds := make([]float32, len(p.Dash))
			for i, d := range p.Dash {
				ds[i] = float32(d) * scale
			}
			np.Dash(0, ds...)
		}
		c.paths[index].path = np
	}
	b.paths[e.ID] = c
	return c.paths
}

// boardTextScale splits canvas zoom above MyGo's 8x glyph raster cap into
// coarse power-of-two layout scales so the remaining painter transform stays
// <= 8x with zero overhead below 8x.
func boardTextScale(zoom float32) float32 {
	switch {
	case zoom > 16:
		return 4
	case zoom > 8:
		return 2
	default:
		return 1
	}
}

func paintScaledTextLayout(p *ui.Painter, layout *ui.TextLayout, x, y float32, color ui.Color, scale float32) {
	if scale == 1 {
		p.TextLayout(layout, x, y, color)
		return
	}
	p.Transform(ui.Scaling(1/scale, 1/scale), 0, 0, func() {
		p.TextLayout(layout, x*scale, y*scale, color)
	})
}

func (b *Board) elementText(e *whiteboard.Element) []*ui.TextLayout {
	return b.elementTextScaled(e, 1)
}

func (b *Board) elementTextScaled(e *whiteboard.Element, scale float32) []*ui.TextLayout {
	if scale <= 0 {
		scale = 1
	}
	version, nonce := e.ShapeRevision()
	c, ok := b.texts[e.ID]
	fonts := boardFontGeneration.Load()
	if ok && c.version == version && c.nonce == nonce && c.fonts == fonts && c.scale == scale {
		return c.lines
	}
	c = boardTextCache{version: version, nonce: nonce, fonts: fonts, scale: scale}
	for _, line := range strings.Split(e.Text, "\n") {
		c.lines = append(c.lines, boardShapeText(line, whiteboard.Font{Size: e.FontSize * float64(scale), Family: e.FontFamily}, e.W*float64(scale), e.TextAlign))
	}
	b.texts[e.ID] = c
	return c.lines
}
func boardFileBytes(f *whiteboard.FileData, o BoardOptions) ([]byte, error) {
	if f == nil {
		return nil, fmt.Errorf("missing image")
	}
	if f.DataURL != "" {
		header, data, ok := strings.Cut(f.DataURL, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return nil, fmt.Errorf("invalid image data")
		}
		if len(data) > 48<<20 {
			return nil, fmt.Errorf("image exceeds size limit")
		}
		return base64.StdEncoding.DecodeString(data)
	}
	if o.ResolveFile != nil {
		return o.ResolveFile(f)
	}
	return nil, fmt.Errorf("image cannot be found")
}
func (b *Board) prepareImages(o BoardOptions) {
	if b.imageWanted == nil {
		b.imageWanted = map[string]int{}
	}
	clear(b.imageWanted)
	want := func(id string, side int) {
		if old, ok := b.imageWanted[id]; ok {
			side = widerSide(old, side)
		}
		b.imageWanted[id] = side
	}
	for _, e := range b.Scene.Elements {
		if e.FileID != "" && b.mediaVisible(e) {
			want(e.FileID, b.imageSide(e))
		}
		// A comparison shows its inputs at its own size.
		if n := b.aiNode(e); n != nil && n.Role == whiteboard.AICompare && b.mediaVisible(e) {
			for _, slot := range []string{"a", "b"} {
				if from := b.Scene.AILinkSource(n, slot); from != nil && from.FileID != "" {
					want(from.FileID, b.imageSide(e))
				}
			}
		}
	}
	for id := range b.images {
		if _, ok := b.imageWanted[id]; !ok {
			delete(b.images, id)
		}
	}
	for id := range b.imageErrors {
		if _, ok := b.imageWanted[id]; !ok {
			delete(b.imageErrors, id)
		}
	}
	for id, side := range b.imageWanted {
		if b.imageErrors[id] != nil || b.imagePending[id] {
			continue
		}
		// A picture of the wrong size stays shown until its redecode lands.
		if bb := b.images[id]; bb != nil && bb.fits(side) {
			continue
		}
		if o.Dispatch != nil && b.imageLoads >= boardImageLoadLimit {
			continue
		}
		source := b.Scene.Files[id]
		f := source.Clone()
		b.imagePending[id] = true
		load := func() (*boardBitmap, error) {
			data, err := boardFileBytes(f, o)
			if err != nil {
				return nil, err
			}
			return decodeBoardBitmap(data, side)
		}
		apply := func(bitmap *boardBitmap, err error) {
			if b.imagePending == nil {
				return
			}
			delete(b.imagePending, id)
			if _, ok := b.imageWanted[id]; !ok || b.Scene.Files[id] != source {
				return // The viewport or scene changed while this file decoded.
			}
			if err != nil {
				delete(b.images, id)
				b.imageErrors[id] = err
			} else {
				b.images[id] = bitmap
				b.imageGen++
			}
		}
		if !b.loadBitmap(o, load, apply) {
			delete(b.imagePending, id)
		}
	}
}
func (b *Board) paint(p *ui.Painter, r ui.Rect, dark bool, controls bool) {
	b.pixelScale = p.Scale()
	background := boardColor(b.Scene.AppState.ViewBackgroundColor, dark)
	if controls && !b.options.ImageAnnotation && strings.EqualFold(b.Scene.AppState.ViewBackgroundColor, "#ffffff") {
		background = ui.Hex("#F4F4F7")
		if dark {
			background = ui.Hex("#111114")
		}
	}
	p.Fill(r, background, 0)
	if controls && !b.options.ImageAnnotation {
		gridUnit := b.Scene.AppState.GridSize
		if gridUnit <= 0 {
			gridUnit = 24
		}
		step := gridUnit * b.Zoom
		if step > 0 {
			for step < 18 {
				step *= 2
			}
			for step > 48 {
				step /= 2
			}
			dotAlpha := float32(0.085)
			dotRadius := float32(1.0)
			if dark {
				dotAlpha = 0.08
			}
			if b.ShowGrid {
				dotAlpha = 0.19
				dotRadius = 1.25
			}
			dot := ui.Hex("#141418").Alpha(dotAlpha)
			if dark {
				dot = ui.Hex("#FFFFFF").Alpha(dotAlpha)
			}
			startX := math.Mod(math.Mod(b.PanX, step)+step, step)
			startY := math.Mod(math.Mod(b.PanY, step)+step, step)
			d := dotRadius * 2
			for x := startX; x < float64(r.W); x += step {
				for y := startY; y < float64(r.H); y += step {
					p.Fill(ui.Rect{X: r.X + float32(x) - dotRadius, Y: r.Y + float32(y) - dotRadius, W: d, H: d}, dot, dotRadius)
				}
			}
		}
	}
	viewport := whiteboard.Box{X: -b.PanX / b.Zoom, Y: -b.PanY / b.Zoom, W: float64(r.W) / b.Zoom, H: float64(r.H) / b.Zoom}.Expand(40)
	b.aiPainting = controls
	if controls && len(b.Scene.Elements) > 500 && b.paintDenseScene(p, r, dark, viewport) {
		p.Clip(r, 0, func() {
			p.Transform(ui.Scaling(float32(b.Zoom), float32(b.Zoom)).Then(ui.Translation(r.X+float32(b.PanX), r.Y+float32(b.PanY))), 0, 0, func() { b.paintAIOverlay(p, dark) })
		})
		b.paintSelection(p, r, dark)
		return
	}
	p.Clip(r, 0, func() {
		b.paintGroupsScreen(p, r, viewport, dark)
		p.Transform(ui.Scaling(float32(b.Zoom), float32(b.Zoom)).Then(ui.Translation(r.X+float32(b.PanX), r.Y+float32(b.PanY))), 0, 0, func() {
			b.paintScene(p, viewport, dark, float32(b.Zoom))
			if controls {
				b.paintAIOverlay(p, dark)
			}
		})
	})
	if controls {
		b.paintSelection(p, r, dark)
	}
}

// paintScene draws the board's elements, then the node links over them,
// then the node cards on top, as a node editor layers its canvas: the
// cards carry live widgets that sit above every drawing anyway.
func (b *Board) paintScene(p *ui.Painter, viewport whiteboard.Box, dark bool, zoom float32) {
	paint := func(nodes bool) {
		for _, e := range b.Scene.Elements {
			if e.IsDeleted || (b.aiNode(e) != nil) != nodes || !viewport.Intersects(b.elementBounds(e).Expand(e.StrokeWidth*5)) {
				continue
			}
			if b.editing != nil && b.editing.id == e.ID {
				continue
			}
			draw := func() { b.paintElement(p, e, dark, zoom) }
			if frame := b.Scene.ElementByID(e.FrameID); frame != nil {
				cx, cy := float32(frame.X+frame.W/2), float32(frame.Y+frame.H/2)
				p.Transform(ui.Rotation(float32(frame.Angle*180/math.Pi)), cx, cy, func() {
					p.Clip(ui.Rect{X: float32(frame.X), Y: float32(frame.Y), W: float32(frame.W), H: float32(frame.H)}, 0, func() { p.Transform(ui.Rotation(float32(-frame.Angle*180/math.Pi)), cx, cy, draw) })
				})
			} else {
				draw()
			}
		}
	}
	paint(false)
	b.paintAILinks(p, dark, viewport, zoom)
	paint(true)
}

// A dense viewport is a retained native render target. Panning inside its
// padded coverage reuses pixels; changed content and scale rebuild it. This
// is the same production painter, not a reduced-detail representation.
func (b *Board) paintDenseScene(p *ui.Painter, r ui.Rect, dark bool, viewport whiteboard.Box) bool {
	signature := uint64(len(b.Scene.Elements))*31 + boardFontGeneration.Load()
	for _, ch := range b.Scene.AppState.ViewBackgroundColor {
		signature = signature*31 + uint64(ch)
	}
	visible := 0
	for _, e := range b.Scene.Elements {
		signature = (signature ^ uint64(e.VersionNonce) ^ uint64(e.Version)) * 1099511628211
		if !e.IsDeleted && viewport.Intersects(b.elementBounds(e)) {
			if h := b.ai.history[e.ID]; h != nil && (h.compare || h.view >= 0 && (e.Locked || b.ReadOnly)) {
				return false
			}
			if n := b.aiNode(e); n != nil && n.Role == whiteboard.AICompare {
				return false
			}
			visible++
		}
	}
	if visible < 40 {
		b.viewCache = boardViewCache{}
		return false
	}
	for id := range b.images {
		h := uint64(0)
		for _, ch := range id {
			h = h*31 + uint64(ch)
		}
		signature ^= h
	}
	for id, on := range b.Selected {
		if !on {
			continue
		}
		h := uint64(0x9e3779b97f4a7c15)
		for _, ch := range id {
			h = h*31 + uint64(ch)
		}
		signature ^= h
	}
	// Node cards show run state and loaded results outside the scene.
	for id, r := range b.ai.runs {
		h := uint64(len(r.stream))
		for _, ch := range id + r.status + r.progress {
			h = h*31 + uint64(ch)
		}
		signature ^= h * 1099511628211 // order-free: maps iterate at random
	}
	signature = signature*31 + uint64(len(b.ai.media))
	signature = signature*31 + b.imageGen
	if d := b.ai.drag; d != nil && d.live {
		for _, ch := range d.from + d.to + d.typ + d.target + d.targetSlot {
			signature = signature*31 + uint64(ch)
		}
	}
	if b.editing != nil {
		for _, ch := range b.editing.id {
			signature = signature*31 + uint64(ch)
		}
	}
	// Expansion hides one card without changing the selection or scene.
	for _, ch := range b.ai.expandedPrompt {
		signature = signature*31 + uint64(ch)
	}
	c := &b.viewCache
	bucket := math.Pow(2, math.Ceil(math.Log2(b.Zoom)*4)/4) * float64(p.Scale())
	coverage := whiteboard.Box{X: -b.PanX / b.Zoom, Y: -b.PanY / b.Zoom, W: float64(r.W) / b.Zoom, H: float64(r.H) / b.Zoom}
	inside := c.world.Contains(whiteboard.Point{coverage.X, coverage.Y}) && c.world.Contains(whiteboard.Point{coverage.X + coverage.W, coverage.Y + coverage.H})
	if c.layer == nil || c.signature != signature || c.dark != dark || c.zoom != bucket || !inside {
		margin := float64(240)
		world := coverage.Expand(margin / b.Zoom)
		w, h := int(math.Ceil(world.W*bucket)), int(math.Ceil(world.H*bucket))
		if int64(w)*int64(h) > 16<<20 {
			b.viewCache = boardViewCache{}
			return false
		}
		c.layer = ui.NewCanvas(w, h)
		c.world = world
		c.zoom = bucket
		c.signature = signature
		c.dark = dark
		c.layer.Draw(p, func(cp *ui.Painter) {
			cp.Transform(ui.Scaling(float32(bucket), float32(bucket)).Then(ui.Translation(float32(-world.X*bucket), float32(-world.Y*bucket))), 0, 0, func() {
				b.paintGroups(cp, world, dark)
				b.paintScene(cp, world, dark, float32(bucket))
			})
		})
	}
	src := ui.Rect{X: float32((coverage.X - c.world.X) * c.zoom), Y: float32((coverage.Y - c.world.Y) * c.zoom), W: float32(coverage.W * c.zoom), H: float32(coverage.H * c.zoom)}
	p.ImageRegion(c.layer.Bitmap(), src, r, ui.ImageOptions{})
	c.used = true
	return true
}
func (b *Board) paintElement(p *ui.Painter, e *whiteboard.Element, dark bool, zoom float32) {
	p.Transform(ui.Rotation(float32(e.Angle*180/math.Pi)), float32(e.X+e.W/2), float32(e.Y+e.H/2), func() {
		p.Transform(ui.Translation(float32(e.X), float32(e.Y)), 0, 0, func() {
			if n := b.aiNode(e); n != nil {
				b.paintAINode(p, e, n, dark, zoom)
				return
			}
			pathScale := boardPathScale(zoom)
			if paths := b.elementPaths(e, pathScale); len(paths) > 0 {
				p.Transform(ui.Scaling(1/pathScale, 1/pathScale), 0, 0, func() {
					for _, path := range paths {
						s := path.style
						if s.Fill != "" && s.Fill != "transparent" {
							p.FillPath(path.path, boardColor(s.Fill, dark).Alpha(float32(s.Opacity)))
						}
						if s.Stroke != "" && s.Stroke != "transparent" && s.Stroke != "none" {
							p.StrokePath(path.path, float32(s.Width)*pathScale, boardColor(s.Stroke, dark).Alpha(float32(s.Opacity)))
						}
					}
				})
			}
			switch e.Kind {
			case whiteboard.KindText:
				if host := b.Scene.ElementByID(e.ContainerID); host != nil && host.Kind == whiteboard.KindArrow {
					p.Fill(ui.Rect{X: -4, Y: -2, W: float32(e.W + 8), H: float32(e.H + 4)}, boardColor(b.Scene.AppState.ViewBackgroundColor, dark), 2)
				}
				lh := e.FontSize * e.LineHeight
				if lh <= 0 {
					lh = e.FontSize * whiteboard.FontLineHeight(e.FontFamily)
				}
				ts := boardTextScale(zoom)
				for i, layout := range b.elementTextScaled(e, ts) {
					paintScaledTextLayout(p, layout, 0, float32(float64(i)*lh), boardColor(e.StrokeColor, dark).Alpha(float32(e.Opacity/100)), ts)
				}
			case whiteboard.KindImage:
				if bitmap := b.images[e.FileID]; bitmap != nil {
					p.ImageRegion(bitmap.bm, bitmap.region(e.Crop), ui.Rect{W: float32(e.W), H: float32(e.H)}, ui.ImageOptions{FlipX: e.Scale[0] < 0, FlipY: e.Scale[1] < 0, Tint: ui.RGB(255, 255, 255).Alpha(float32(e.Opacity / 100))})
				} else {
					p.Stroke(ui.Rect{W: float32(e.W), H: float32(e.H)}, boardColor("#e03131", dark), 3, 1)
					message := i18n.T("正在加载图片")
					if b.imageErrors[e.FileID] != nil {
						message = i18n.T("图片无法读取")
					}
					ts := boardTextScale(zoom)
					ml, _, _ := b.aiCardTextScaled(e.ID+"#img-err", message, 0, ui.Font{Size: 13}, ts)
					paintScaledTextLayout(p, ml, 8, 8, boardColor("#e03131", dark), ts)
				}
			case whiteboard.KindFrame, whiteboard.KindMagicFrame:
				p.Stroke(ui.Rect{W: float32(e.W), H: float32(e.H)}, boardColor("#adb5bd", dark), 0, 1)
				if e.Name != "" {
					ts := boardTextScale(zoom)
					fl, _, _ := b.aiCardTextScaled(e.ID+"#frame-name", e.Name, 0, ui.Font{Size: 14}, ts)
					paintScaledTextLayout(p, fl, 0, -22, boardColor("#868e96", dark), ts)
				}
			}
		})
	})
}
func (b *Board) paintSelection(p *ui.Painter, r ui.Rect, dark bool) {
	color := ui.Hex("#2563EB")
	if dark {
		color = ui.Hex("#5B93FF")
	}
	if b.options.Theme != nil {
		color = b.options.Theme.Accent
	}
	ids := b.SelectedIDs()
	if len(ids) > 0 {
		var singleEl *whiteboard.Element
		var singleAI *whiteboard.AINode
		if len(ids) == 1 {
			singleEl = b.Scene.ElementByID(ids[0])
			singleAI = b.aiNode(singleEl)
		}
		if singleAI != nil && b.ai.expandedPrompt == singleEl.ID {
			return
		}
		bounds := whiteboard.SelectionBounds(b.Scene, ids)
		x, y := b.screenPoint(whiteboard.Point{bounds.X, bounds.Y})
		if singleAI == nil {
			p.Stroke(ui.Rect{X: x, Y: y, W: float32(bounds.W * b.Zoom), H: float32(bounds.H * b.Zoom)}, color, 2, 1.25)
		}
		_, handles := b.selectionHandles()
		for _, handle := range handles {
			hx, hy := b.screenPoint(handle.point)
			if singleAI != nil {
				if b.mode == "resize" && b.handle == handle.index || whiteboard.Distance(b.hover, handle.point)*b.Zoom < 16 {
					p.Fill(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, aiNodePalette(singleAI.Kind(), dark).accent, 3)
				}
				continue
			}
			p.Fill(ui.Rect{X: hx - 3.5, Y: hy - 3.5, W: 7, H: 7}, boardColor("#ffffff", dark), 2)
			p.Stroke(ui.Rect{X: hx - 3.5, Y: hy - 3.5, W: 7, H: 7}, color, 2, 1.25)
		}
	}
	if b.mode == "marquee" {
		bb := b.selectionBox
		x, y := b.screenPoint(whiteboard.Point{bb.X, bb.Y})
		p.Fill(ui.Rect{X: x, Y: y, W: float32(bb.W * b.Zoom), H: float32(bb.H * b.Zoom)}, color.Alpha(.1), 2)
		p.Stroke(ui.Rect{X: x, Y: y, W: float32(bb.W * b.Zoom), H: float32(bb.H * b.Zoom)}, color, 2, 1)
	}
	if len(b.lasso) > 1 {
		for i := 1; i < len(b.lasso); i++ {
			a, z := b.lasso[i-1], b.lasso[i]
			x, y := b.screenPoint(a)
			X, Y := b.screenPoint(z)
			p.Line(x, y, X, Y, 1, color)
		}
	}
	if e := b.Scene.ElementByID(b.linearEdit); e != nil && !e.IsDeleted && !e.Locked && !b.ReadOnly {
		for _, pt := range boardLineControlPoints(e) {
			x, y := b.screenPoint(pt)
			p.Fill(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, color, 4)
		}
	}
}
func boardHandles(b whiteboard.Box) []whiteboard.Point {
	return []whiteboard.Point{{b.X, b.Y}, {b.X + b.W/2, b.Y}, {b.X + b.W, b.Y}, {b.X + b.W, b.Y + b.H/2}, {b.X + b.W, b.Y + b.H}, {b.X + b.W/2, b.Y + b.H}, {b.X, b.Y + b.H}, {b.X, b.Y + b.H/2}, {b.X + b.W/2, b.Y - 25}}
}

// BoardPNG draws through the same production painter used by the interactive
// board, with content-only framing. Callers run it off the window thread.
func BoardPNG(scene *whiteboard.Scene, o BoardOptions) ([]byte, error) {
	b := NewBoard(scene.Clone())
	o.Dispatch = nil
	b.prepareImages(o)
	for _, err := range b.imageErrors {
		return nil, err
	}
	bounds := whiteboard.SceneBounds(scene).Expand(20)
	if bounds.Empty() {
		bounds = whiteboard.Box{W: 320, H: 180}
	}
	scale := math.Min(2, 4096/math.Max(bounds.W, bounds.H))
	w, h := max(1, int(math.Ceil(bounds.W*scale))), max(1, int(math.Ceil(bounds.H*scale)))
	b.Zoom = scale
	b.PanX = -bounds.X * scale
	b.PanY = -bounds.Y * scale
	var img image.Image = ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { b.paint(p, r, false, false) })
	}, w, h, 1)
	img, err := ApplyWatermark(img, o.Watermark)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	text, err := scene.Encode()
	if err != nil {
		return nil, err
	}
	return whiteboard.EncodePNGMetadata(buf.Bytes(), text)
}
