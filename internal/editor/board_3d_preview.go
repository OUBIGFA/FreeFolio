package editor

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

const (
	maxActive3DSessions = 4
	ai3DRefineDelay     = 180 * time.Millisecond
	ai3DCommitDelay     = 260 * time.Millisecond
	ai3DDefaultYaw      = 0.45
	ai3DDefaultPitch    = 0.2
	ai3DDefaultDistance = 2.35
	ai3DMinDistance     = 1.25
	ai3DMaxDistance     = 12.0
)

type board3DMode struct {
	label       string
	shading     model3d.Shading
	edges, wire bool
}

var board3DModes = []board3DMode{
	{"材质", model3d.Material, false, false},
	{"材质+线条", model3d.Material, true, false},
	{"白模", model3d.Clay, false, false},
	{"白模+线条", model3d.Clay, true, false},
	{"线框", model3d.Material, false, true},
	{"法线", model3d.Normals, false, false},
	{"原色", model3d.Unlit, false, false},
	{"UV 棋盘格", model3d.UVChecker, false, false},
}

func isAI3DRole(role whiteboard.AIRole) bool {
	switch role {
	case whiteboard.AI3D, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AI3DInput, whiteboard.AIRetopo:
		return true
	}
	return false
}

type ai3DPreviewRects struct {
	stage   ui.Rect
	fileRow ui.Rect
	metrics ui.Rect
	parsed  []ai3DMetric
}

func ai3DPreviewLayout(r ui.Rect, out *whiteboard.AIOutput) ai3DPreviewRects {
	metrics := parse3DMetrics(out.Text)
	const fileRowH float32 = 24
	var metricsH float32
	if len(metrics) > 0 && r.H >= 148 {
		metricsH = 48
	} else if len(metrics) == 0 && strings.TrimSpace(out.Text) != "" && r.H >= 132 {
		metricsH = 28
	}
	footerH := fileRowH
	if metricsH > 0 {
		footerH += 8 + metricsH
	}
	stageH := max(0, r.H-footerH-8)
	stage := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: stageH}
	fileY := stage.Y + stage.H + 8
	if stage.H < 28 {
		fileY = r.Y
	}
	fileRow := ui.Rect{X: r.X, Y: fileY, W: r.W, H: fileRowH}
	var metricsRect ui.Rect
	if metricsH > 0 {
		metricsRect = ui.Rect{X: r.X, Y: fileY + fileRowH + 8, W: r.W, H: metricsH}
	}
	return ai3DPreviewRects{stage: stage, fileRow: fileRow, metrics: metricsRect, parsed: metrics}
}

type board3DViewState struct {
	path                  string
	model                 *model3d.Model
	session               *model3d.Session
	bitmap                *ui.Bitmap
	frameBuf, spareBuf    *image.RGBA
	view                  model3d.View
	requested, rendering  model3d.View
	synced                *whiteboard.AI3DPreviewView
	cancel, cancelPreview context.CancelFunc
	loading, busy         bool
	preparing, closed     bool
	err                   error
	panDrag, wasDragging  bool
	panX, panY            float32
	dirtyCommit           bool
	now                   time.Time
	refineAt, commitAt    time.Time
	lastUsed              uint64
}

func (st *board3DViewState) releaseModel() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	if st.cancelPreview != nil {
		st.cancelPreview()
		st.cancelPreview = nil
	}
	if st.session != nil {
		st.session.Close()
		st.session = nil
	}
	st.model = nil
	st.loading = false
	st.busy = false
	st.preparing = false
}

func (st *board3DViewState) close() {
	st.closed = true
	st.releaseModel()
	st.bitmap = nil
	st.frameBuf = nil
	st.spareBuf = nil
}

func clone3DPreviewView(p *whiteboard.AI3DPreviewView) *whiteboard.AI3DPreviewView {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func equal3DPreviewView(a, b *whiteboard.AI3DPreviewView) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	near := func(x, y float64) bool { return math.Abs(x-y) <= 1e-6 }
	return near(a.Yaw, b.Yaw) && near(a.Pitch, b.Pitch) && near(a.Distance, b.Distance) &&
		near(a.PanX, b.PanX) && near(a.PanY, b.PanY) &&
		a.Shading == b.Shading && a.Edges == b.Edges && a.Wireframe == b.Wireframe
}

func board3DModeIndex(v model3d.View) int {
	for i, m := range board3DModes {
		if v.Shading == m.shading && v.Edges == m.edges && v.Wireframe == m.wire {
			return i
		}
	}
	return 0
}

func (b *Board) closeAI3DViews() {
	for _, st := range b.ai.views3D {
		if st != nil {
			st.close()
		}
	}
	b.ai.views3D = nil
}

func (b *Board) dropAI3DView(id string) {
	if st := b.ai.views3D[id]; st != nil {
		st.close()
		delete(b.ai.views3D, id)
	}
}

func (b *Board) pruneAI3DViews() {
	if len(b.ai.views3D) == 0 {
		return
	}
	for id, st := range b.ai.views3D {
		e := b.Scene.ElementByID(id)
		n := b.aiNode(e)
		if e == nil || e.IsDeleted || n == nil || !isAI3DRole(n.Role) {
			st.close()
			delete(b.ai.views3D, id)
			continue
		}
		out := n.Output()
		if out == nil || out.Kind != "3d" || !model3d.Previewable(out.Path) {
			st.close()
			delete(b.ai.views3D, id)
			continue
		}
		if st.path != out.Path {
			st.releaseModel()
			st.bitmap = nil
			st.err = nil
			st.path = out.Path
		}
		if !b.mediaVisible(e) && !st.busy && !st.loading {
			st.releaseModel()
		}
	}
}

func (b *Board) evictExcess3DSessions(keepID string) {
	type item struct {
		id       string
		lastUsed uint64
	}
	var active []item
	for id, st := range b.ai.views3D {
		if st != nil && (st.model != nil || st.session != nil) {
			active = append(active, item{id: id, lastUsed: st.lastUsed})
		}
	}
	if len(active) <= maxActive3DSessions {
		return
	}
	slices.SortFunc(active, func(a, b item) int {
		if a.lastUsed < b.lastUsed {
			return -1
		}
		if a.lastUsed > b.lastUsed {
			return 1
		}
		return 0
	})
	for _, it := range active {
		if len(active) <= maxActive3DSessions {
			break
		}
		if it.id == keepID {
			continue
		}
		st := b.ai.views3D[it.id]
		if st == nil || st.busy || st.loading {
			continue
		}
		st.releaseModel()
		active = active[1:]
	}
}

func (b *Board) ai3DStageBitmap(id, rel string) (*ui.Bitmap, error) {
	st := b.ai.views3D[id]
	if st == nil || st.path != rel {
		return nil, nil
	}
	return st.bitmap, st.err
}

func (b *Board) ai3DStageSize(stage ui.Rect, z float32) (int, int) {
	scale := max(float32(1), b.pixelScale)
	w := max(1, int(math.Round(float64(stage.W*z*scale))))
	h := max(1, int(math.Round(float64(stage.H*z*scale))))
	longest := max(w, h)
	if longest < 256 {
		k := 256.0 / float64(longest)
		w = max(1, int(math.Round(float64(w)*k)))
		h = max(1, int(math.Round(float64(h)*k)))
		longest = max(w, h)
	}
	if longest > board3DMaxSide {
		k := float64(board3DMaxSide) / float64(longest)
		w = max(1, int(math.Round(float64(w)*k)))
		h = max(1, int(math.Round(float64(h)*k)))
	}
	return w, h
}

func (b *Board) ensureAI3DView(o BoardOptions, id string, n *whiteboard.AINode, rel string, width, height int) *board3DViewState {
	s := b.aiState()
	if s.views3D == nil {
		s.views3D = map[string]*board3DViewState{}
	}
	s.view3DSeq++
	st := s.views3D[id]
	if st == nil {
		view := n.Preview3DView(width, height)
		st = &board3DViewState{
			path:     rel,
			view:     view,
			synced:   clone3DPreviewView(n.Params.Preview3D),
			lastUsed: s.view3DSeq,
		}
		s.views3D[id] = st
	} else {
		st.lastUsed = s.view3DSeq
		if st.path != rel {
			st.releaseModel()
			st.bitmap = nil
			st.err = nil
			st.path = rel
		}
		// Sync external scene changes (such as undo/redo) when no edit is in flight.
		if !st.dirtyCommit && !st.panDrag && !st.wasDragging && !equal3DPreviewView(st.synced, n.Params.Preview3D) {
			st.synced = clone3DPreviewView(n.Params.Preview3D)
			st.view = n.Preview3DView(max(1, st.view.Width), max(1, st.view.Height))
			b.renderAI3DState(o, id, st, false)
		}
	}
	if st.model == nil && !st.loading && st.err == nil {
		b.loadAI3DModel(o, id, st)
	}
	return st
}

func (b *Board) loadAI3DModel(o BoardOptions, id string, st *board3DViewState) {
	if o.AI == nil || o.AI.ReadFile == nil || st.loading || st.closed || st.path == "" {
		return
	}
	st.loading = true
	rel := st.path
	read := o.AI.ReadFile
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	load := func() (*model3d.Model, *model3d.Session, error) {
		data, err := read(rel)
		if err != nil {
			return nil, nil, err
		}
		model, err := model3d.ParseContext(ctx, data)
		if err != nil {
			return nil, nil, err
		}
		session, _ := model.NewSession()
		return model, session, nil
	}
	apply := func(model *model3d.Model, session *model3d.Session, err error) {
		cancel()
		if st.closed || st.path != rel {
			if session != nil {
				session.Close()
			}
			return
		}
		st.loading = false
		if err != nil {
			if ctx.Err() == nil {
				st.err = err
			}
			return
		}
		st.model = model
		st.session = session
		st.err = nil
		b.evictExcess3DSessions(id)
		b.renderAI3DState(o, id, st, false)
		if o.Dispatch != nil && (session == nil || !session.GPU()) {
			b.prepareAI3DLOD(o, id, st)
		}
	}
	if o.Dispatch == nil {
		apply(load())
		return
	}
	go func() {
		model, session, err := load()
		o.Dispatch(func() { apply(model, session, err) })
	}()
}

func (b *Board) prepareAI3DLOD(o BoardOptions, id string, st *board3DViewState) {
	if st.closed || st.model == nil || st.preparing {
		return
	}
	model := st.model
	rel := st.path
	ctx, cancel := context.WithCancel(context.Background())
	st.cancelPreview = cancel
	st.preparing = true
	go func() {
		preview, err := model.Preview(ctx)
		cancel()
		o.Dispatch(func() {
			if st.closed || st.path != rel {
				return
			}
			st.preparing = false
			if err == nil && preview != nil && preview != model {
				st.model = preview
				b.renderAI3DState(o, id, st, false)
			}
		})
	}()
}

func (b *Board) renderAI3DState(o BoardOptions, id string, st *board3DViewState, interactive bool) {
	if st == nil || st.closed || st.model == nil {
		return
	}
	view := st.view
	if view.Width < 1 {
		view.Width = 256
	}
	if view.Height < 1 {
		view.Height = 256
	}
	if o.Dispatch == nil || !interactive || (st.session != nil && st.session.GPU()) {
		st.refineAt = time.Time{}
		view.Interactive = false
		b.requestAI3DRender(o, id, st, view)
		return
	}
	st.refineAt = st.now.Add(ai3DRefineDelay)
	view.Interactive = true
	if side := max(view.Width, view.Height); side > 360 {
		scale := 360.0 / float64(side)
		view.Width = max(1, int(float64(view.Width)*scale))
		view.Height = max(1, int(float64(view.Height)*scale))
	}
	b.requestAI3DRender(o, id, st, view)
}

func (b *Board) requestAI3DRender(o BoardOptions, id string, st *board3DViewState, view model3d.View) {
	if st.closed || st.model == nil {
		return
	}
	st.requested = view
	if st.busy {
		if (st.session == nil || !st.session.GPU()) && !st.rendering.Interactive && st.rendering != view && st.cancel != nil {
			st.cancel()
		}
		return
	}
	st.busy = true
	st.rendering = view
	model := st.model
	session := st.session
	buf := st.spareBuf
	st.spareBuf = nil
	rel := st.path
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel

	doRender := func() (*image.RGBA, image.Image, error) {
		if session != nil {
			rgba, err := session.RenderInto(ctx, view, buf)
			return rgba, nil, err
		}
		im, err := model.Render(ctx, view)
		return nil, im, err
	}
	apply := func(rgba *image.RGBA, im image.Image, err error) {
		canceled := ctx.Err() != nil
		cancel()
		if st.closed || st.path != rel {
			return
		}
		st.busy = false
		if err == nil && !canceled && (view.Interactive || (session != nil && session.GPU()) || view == st.requested) {
			var src image.Image
			if rgba != nil {
				st.spareBuf = st.frameBuf
				st.frameBuf = rgba
				src = rgba
			} else if im != nil {
				src = im
			}
			if src != nil {
				if st.bitmap == nil {
					st.bitmap = ui.NewBitmap(src)
				} else {
					st.bitmap.Update(src)
				}
				st.err = nil
				b.imageGen++
			}
		} else {
			if rgba != nil && st.spareBuf == nil {
				st.spareBuf = rgba
			}
			if err != nil && !canceled {
				st.err = err
			}
		}
		if st.requested != view && st.model != nil && !st.closed {
			b.requestAI3DRender(o, id, st, st.requested)
		}
	}
	if o.Dispatch == nil {
		rgba, im, err := doRender()
		apply(rgba, im, err)
		return
	}
	go func() {
		rgba, im, err := doRender()
		o.Dispatch(func() { apply(rgba, im, err) })
	}()
}

// prepareSavedAI3DViews warms visible 3D nodes that have persisted custom camera
// or shading overrides so reopened boards display the saved view immediately.
func (b *Board) prepareSavedAI3DViews(o BoardOptions) {
	if o.AI == nil || o.AI.ReadFile == nil {
		return
	}
	for _, e := range b.Scene.Elements {
		if e == nil || e.IsDeleted || len(e.CustomData) == 0 || !b.mediaVisible(e) {
			continue
		}
		n := b.aiNode(e)
		if n == nil || !isAI3DRole(n.Role) || n.Params.Preview3D == nil {
			continue
		}
		out := n.Output()
		if out == nil || out.Kind != "3d" || !model3d.Previewable(out.Path) {
			continue
		}
		st := b.ai.views3D[e.ID]
		if st != nil && st.path == out.Path && (st.bitmap != nil || st.loading || st.err != nil) {
			continue
		}
		l := b.aiLayout(e, n)
		rects := ai3DPreviewLayout(l.preview, out)
		if rects.stage.H < 28 {
			continue
		}
		w, h := b.ai3DStageSize(rects.stage, max(float32(0.3), float32(b.Zoom)))
		b.ensureAI3DView(o, e.ID, n, out.Path, w, h)
	}
}

func (b *Board) commitAI3DPreview(o BoardOptions, e *whiteboard.Element, st *board3DViewState) {
	if st == nil || e == nil {
		return
	}
	st.dirtyCommit = false
	st.commitAt = time.Time{}
	if b.ReadOnly || e.Locked {
		return
	}
	n := b.aiNode(e)
	if n == nil || !isAI3DRole(n.Role) {
		return
	}
	want := whiteboard.AI3DPreviewFromView(st.view)
	if equal3DPreviewView(n.Params.Preview3D, want) {
		st.synced = clone3DPreviewView(want)
		return
	}
	next := *n
	next.Outputs = slices.Clone(n.Outputs)
	next.Params.Native = maps.Clone(n.Params.Native)
	next.Params.Preview3D = clone3DPreviewView(want)
	st.synced = clone3DPreviewView(want)
	b.edit(o, func() {
		b.err = whiteboard.SetAINode(e, &next)
		b.Scene.MarkAIImageDownstreamStale(e.ID, "上游 3D 预览已更新")
	})
}

func (b *Board) resetAI3DView(o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, rel string, w, h int) {
	st := b.ensureAI3DView(o, e.ID, n, rel, w, h)
	st.view.Yaw = ai3DDefaultYaw
	st.view.Pitch = ai3DDefaultPitch
	st.view.Distance = ai3DDefaultDistance
	st.view.PanX = 0
	st.view.PanY = 0
	b.renderAI3DState(o, e.ID, st, false)
	b.commitAI3DPreview(o, e, st)
}

func (b *Board) setAI3DMode(o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, rel string, w, h int, shading model3d.Shading, edges, wire bool) {
	st := b.ensureAI3DView(o, e.ID, n, rel, w, h)
	st.view.Shading = shading
	st.view.Edges = edges
	st.view.Wireframe = wire
	b.renderAI3DState(o, e.ID, st, false)
	b.commitAI3DPreview(o, e, st)
}

func (b *Board) ai3DCurrentView(id string, n *whiteboard.AINode) model3d.View {
	if st := b.ai.views3D[id]; st != nil {
		return st.view
	}
	return n.Preview3DView(board3DMaxSide, board3DMaxSide)
}

func (b *Board) snapshotLive3DViews() map[string]model3d.View {
	if len(b.ai.views3D) == 0 {
		return nil
	}
	out := make(map[string]model3d.View, len(b.ai.views3D))
	for id, st := range b.ai.views3D {
		if st != nil {
			out[id] = st.view
		}
	}
	return out
}

// renderAI3DReferencePNG renders a 3D model using its current preview view into
// an opaque studio-lit PNG suitable as a reference image for image generation.
func renderAI3DReferencePNG(ctx context.Context, data []byte, name string, view model3d.View) ([]byte, error) {
	if name != "" && !model3d.Previewable(name) {
		return nil, errors.New(i18n.T("无法渲染上游 3D 预览图"))
	}
	model, err := model3d.ParseContext(ctx, data)
	if err != nil {
		return nil, errors.New(i18n.T("无法渲染上游 3D 预览图"))
	}
	view.Width = board3DMaxSide
	view.Height = board3DMaxSide
	view.Interactive = false
	if view.Distance < ai3DMinDistance || view.Distance > ai3DMaxDistance || math.IsNaN(view.Distance) || math.IsInf(view.Distance, 0) {
		view.Distance = ai3DDefaultDistance
	}
	rendered, err := model.Render(ctx, view)
	if err != nil {
		return nil, err
	}
	// Composite onto a clean neutral studio background so image generators that
	// drop alpha channels keep full silhouette, shadow and wireframe contrast.
	dst := image.NewRGBA(rendered.Bounds())
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{244, 244, 245, 255}}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), rendered, rendered.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ai3DPreviewControls wires direct stage manipulation (orbit, pan, zoom, reset),
// material mode and reset-view buttons, and the explicit "预览 3D" trigger.
func (b *Board) ai3DPreviewControls(c *ui.Context, o BoardOptions, e *whiteboard.Element, n *whiteboard.AINode, l aiCardLayout, x, y, z float32, fullWidgets bool) {
	out := n.Output()
	if out == nil || out.Kind != "3d" || !model3d.Previewable(out.Path) {
		return
	}
	id := e.ID
	rects := ai3DPreviewLayout(l.preview, out)
	pal := aiNodePalette(n.Kind(), o.Theme.Dark)
	stChrome := boardChromeFor(o.Theme)

	if fullWidgets && rects.stage.H >= 28 {
		stageW, stageH := b.ai3DStageSize(rects.stage, z)
		viewState := b.ai.views3D[id]
		if viewState != nil {
			viewState.now = c.Now()
			if viewState.path != out.Path {
				viewState.releaseModel()
				viewState.bitmap = nil
				viewState.err = nil
				viewState.path = out.Path
			}
			// Sync undo/redo changes when idle.
			if !viewState.dirtyCommit && !viewState.panDrag && !viewState.wasDragging && !equal3DPreviewView(viewState.synced, n.Params.Preview3D) {
				viewState.synced = clone3DPreviewView(n.Params.Preview3D)
				viewState.view = n.Preview3DView(stageW, stageH)
				b.renderAI3DState(o, id, viewState, false)
			}
			// Re-render when the stage size changes substantially (e.g. card resize).
			if viewState.model != nil && (absInt(stageW-viewState.view.Width) > 32 || absInt(stageH-viewState.view.Height) > 32) {
				viewState.view.Width, viewState.view.Height = stageW, stageH
				b.renderAI3DState(o, id, viewState, false)
			}
		} else if n.Params.Preview3D != nil {
			viewState = b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
			viewState.now = c.Now()
		}

		stageBox := ui.Box(c.Key("ai-3d-stage-"+id)).Absolute().
			Left(x+rects.stage.X*z).Top(y+rects.stage.Y*z).
			Size(rects.stage.W*z, rects.stage.H*z).
			Focusable().FocusRing(false).Role(ui.RoleGroup).
			Label(i18n.T("3D 预览区域")).
			Tooltip(i18n.T("拖动旋转，右键平移，滚轮缩放，双击复位视角"))

		stageBox.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputScroll:
				if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
					return false
				}
				st := b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
				st.now = c.Now()
				st.view.Distance = math.Max(ai3DMinDistance, math.Min(ai3DMaxDistance, st.view.Distance*math.Exp(float64(ev.DY)*0.003)))
				st.dirtyCommit = true
				st.commitAt = st.now.Add(ai3DCommitDelay)
				b.renderAI3DState(o, id, st, true)
				return true
			case ui.InputZoom:
				if ev.Scale > 0 {
					st := b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
					st.now = c.Now()
					st.view.Distance = math.Max(ai3DMinDistance, math.Min(ai3DMaxDistance, st.view.Distance/float64(ev.Scale)))
					st.dirtyCommit = true
					st.commitAt = st.now.Add(ai3DCommitDelay)
					b.renderAI3DState(o, id, st, true)
					return true
				}
			case ui.InputPointerDown:
				if ev.Button == 0 && ev.Clicks >= 2 {
					b.resetAI3DView(o, e, n, out.Path, stageW, stageH)
					return true
				}
				if ev.Button == 1 || ev.Button == 2 || (ev.Button == 0 && ev.Mods&ui.Shift != 0) {
					st := b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
					st.now = c.Now()
					st.panDrag = true
					st.panX, st.panY = ev.X, ev.Y
					return true
				}
			case ui.InputPointerMove:
				if st := b.ai.views3D[id]; st != nil && st.panDrag {
					dx := float64(ev.X - st.panX)
					dy := float64(ev.Y - st.panY)
					st.panX, st.panY = ev.X, ev.Y
					scale := st.view.Distance / max(180.0, float64(max(rects.stage.W*z, rects.stage.H*z)))
					st.view.PanX = math.Max(-4, math.Min(4, st.view.PanX-dx*scale))
					st.view.PanY = math.Max(-4, math.Min(4, st.view.PanY+dy*scale))
					st.now = c.Now()
					st.dirtyCommit = true
					b.renderAI3DState(o, id, st, true)
					return true
				}
			case ui.InputPointerUp:
				if st := b.ai.views3D[id]; st != nil && st.panDrag {
					st.panDrag = false
					if st.dirtyCommit {
						b.commitAI3DPreview(o, e, st)
					}
					return true
				}
			}
			return false
		})

		dx, dy, held := stageBox.Dragged()
		panActive := viewState != nil && viewState.panDrag
		if held || panActive {
			stageBox.Cursor(ui.CursorGrabbing)
		} else {
			stageBox.Cursor(ui.CursorGrab)
		}

		changed := false
		interactive := false
		if held && !panActive && (dx != 0 || dy != 0) {
			viewState = b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
			viewState.now = c.Now()
			viewState.view.Yaw += float64(dx) * 0.01
			viewState.view.Pitch = math.Max(-1.5, math.Min(1.5, viewState.view.Pitch+float64(dy)*0.01))
			viewState.dirtyCommit = true
			changed = true
			interactive = true
		}
		for _, key := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown} {
			if stageBox.Shortcut(0, key) {
				viewState = b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
				viewState.now = c.Now()
				switch key {
				case ui.KeyLeft:
					viewState.view.Yaw -= 0.15
				case ui.KeyRight:
					viewState.view.Yaw += 0.15
				case ui.KeyUp:
					viewState.view.Pitch = math.Max(-1.5, viewState.view.Pitch-0.15)
				case ui.KeyDown:
					viewState.view.Pitch = math.Min(1.5, viewState.view.Pitch+0.15)
				}
				viewState.dirtyCommit = true
				viewState.commitAt = viewState.now.Add(ai3DCommitDelay)
				changed = true
			}
		}
		if stageBox.Shortcut(0, ui.KeyEqual) {
			viewState = b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
			viewState.now = c.Now()
			viewState.view.Distance = math.Max(ai3DMinDistance, viewState.view.Distance*0.85)
			viewState.dirtyCommit = true
			viewState.commitAt = viewState.now.Add(ai3DCommitDelay)
			changed = true
		}
		if stageBox.Shortcut(0, ui.KeyMinus) {
			viewState = b.ensureAI3DView(o, id, n, out.Path, stageW, stageH)
			viewState.now = c.Now()
			viewState.view.Distance = math.Min(ai3DMaxDistance, viewState.view.Distance/0.85)
			viewState.dirtyCommit = true
			viewState.commitAt = viewState.now.Add(ai3DCommitDelay)
			changed = true
		}
		if changed && viewState != nil {
			b.renderAI3DState(o, id, viewState, interactive)
		}
		if viewState != nil {
			if viewState.wasDragging && !held && viewState.dirtyCommit {
				b.commitAI3DPreview(o, e, viewState)
			}
			viewState.wasDragging = held
			if !viewState.refineAt.IsZero() && viewState.model != nil {
				if !held && !viewState.panDrag && !c.Now().Before(viewState.refineAt) {
					viewState.refineAt = time.Time{}
					b.renderAI3DState(o, id, viewState, false)
				} else if !held && !viewState.panDrag {
					c.After(viewState.refineAt.Sub(c.Now()))
				}
			}
			if viewState.dirtyCommit && !viewState.commitAt.IsZero() && !held && !viewState.panDrag {
				if !c.Now().Before(viewState.commitAt) {
					b.commitAI3DPreview(o, e, viewState)
				} else {
					c.After(viewState.commitAt.Sub(c.Now()))
				}
			}
		}

		// Floating material selector and reset-view buttons at top-right of stage.
		if rects.stage.W >= 150 && rects.stage.H >= 56 {
			curView := b.ai3DCurrentView(id, n)
			curMode := board3DModeIndex(curView)
			modeLabel := i18n.T(board3DModes[curMode].label)
			ui.Row(c.Key("ai-3d-controls-"+id)).Absolute().
				Left(x+(rects.stage.X+6)*z).Top(y+(rects.stage.Y+6)*z).
				Width(max(0, rects.stage.W-12)).Height(24).
				TransformOrigin(0, 0).Scale(z, z).
				Justify(ui.End).AlignItems(ui.Center).Gap(4).PassThrough().Children(func() {
				modeBtn := ui.ButtonBase(c.Key("ai-3d-mode-"+id)).Height(22).Padding(0, 7).Gap(4).AlignItems(ui.Center).
					Radius(6).Border(1, stChrome.border).Focusable().Cursor(ui.CursorPointer).
					Label(modeLabel).Tooltip(i18n.T("切换 3D 材质与着色模式"))
				if modeBtn.Hovered() {
					modeBtn.Background(stChrome.hover)
				} else {
					modeBtn.Background(stChrome.surface)
				}
				modeBtn.Children(func() {
					ui.Text(c, modeLabel).FontSize(11).FontWeight(500).TextColor(stChrome.text).SingleLine()
					boardScaledIcon(c, iconChevron, 10, stChrome.muted, max(z, 0.3))
				})
				chrome.Menu(c, modeBtn, func(menu *ui.Menu) {
					for idx, mode := range board3DModes {
						if menu.Item(i18n.T(mode.label)).Checked(curMode == idx).Chosen() {
							b.setAI3DMode(o, e, n, out.Path, stageW, stageH, mode.shading, mode.edges, mode.wire)
						}
					}
				})

				resetBtn := ui.ButtonBase(c.Key("ai-3d-reset-"+id)).Height(22).Padding(0, 7).Center().
					Radius(6).Border(1, stChrome.border).Focusable().Cursor(ui.CursorPointer).
					Label(i18n.T("复位视角")).Tooltip(i18n.T("复位 3D 视角"))
				if resetBtn.Hovered() {
					resetBtn.Background(stChrome.hover)
				} else {
					resetBtn.Background(stChrome.surface)
				}
				resetBtn.Children(func() {
					ui.Text(c, i18n.T("复位视角")).FontSize(11).FontWeight(500).TextColor(stChrome.text).SingleLine()
				})
				if resetBtn.Clicked() {
					b.resetAI3DView(o, e, n, out.Path, stageW, stageH)
				}
			})
		}
	}

	// Explicit "预览 3D" button in the file row opens the dedicated 3D viewer window.
	if o.AI != nil && o.AI.Open3D != nil && b.Zoom >= 0.2 {
		_, aw, _ := b.aiCardTextScaled(id+"#3d-act", i18n.T("预览 3D"), 0, ui.Font{Size: 12, Weight: 500}, 1)
		btnW := max(float32(58), aw+12)
		bx := rects.fileRow.X + rects.fileRow.W - btnW
		btn := ui.ButtonBase(c.Key("ai-3d-preview-"+id)).Absolute().
			Left(x+bx*z).Top(y+rects.fileRow.Y*z).
			Size(btnW, rects.fileRow.H).
			TransformOrigin(0, 0).Scale(z, z).
			Center().Radius(6).Focusable().Cursor(ui.CursorPointer).
			Label(i18n.T("预览 3D")).Tooltip(i18n.T("点击预览 3D"))
		if btn.Hovered() {
			btn.Background(stChrome.hover)
		}
		if fullWidgets {
			btn.Children(func() {
				ui.Text(c, i18n.T("预览 3D")).FontSize(12).FontWeight(500).TextColor(pal.accent).SingleLine()
			})
		}
		if btn.Clicked() {
			o.AI.Open3D(out.Path)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
