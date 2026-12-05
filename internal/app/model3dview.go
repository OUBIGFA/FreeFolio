package app

import (
	"context"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type model3DHost interface {
	backgroundResult(func() func())
	makeWindow(string, func(*ui.Context), func() bool) windowHandle
	interfaceFont() string
}
type model3DFeature struct {
	host    model3DHost
	windows []*model3DWindow
}
type model3DWindow struct {
	win                   windowHandle
	name                  string
	data                  []byte
	model                 *model3d.Model
	bitmap                *ui.Bitmap
	view                  model3d.View
	requested, rendering  model3d.View
	cancel, cancelPreview context.CancelFunc
	loading, busy, closed bool
	preparing             bool
	err                   string
	width, height         int
	now, refineAt         time.Time
}

func (mf *model3DFeature) open(name string, read func() ([]byte, error)) {
	w := &model3DWindow{name: name, loading: true, view: model3d.View{Width: 800, Height: 600, Yaw: .45, Pitch: .2, Distance: 3}}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	mf.windows = append(mf.windows, w)
	w.win = mf.host.makeWindow(i18n.T("3D 预览"), func(c *ui.Context) { mf.view(c, w) }, func() bool {
		w.closed = true
		if w.cancel != nil {
			w.cancel()
		}
		if w.cancelPreview != nil {
			w.cancelPreview()
		}
		w.data, w.model, w.bitmap = nil, nil, nil
		for i, v := range mf.windows {
			if v == w {
				mf.windows = append(mf.windows[:i], mf.windows[i+1:]...)
				break
			}
		}
		return true
	})
	mf.host.backgroundResult(func() func() {
		data, err := read()
		var model *model3d.Model
		if err == nil {
			model, err = model3d.ParseContext(ctx, data)
		}
		cancel()
		return func() {
			if w.closed {
				return
			}
			w.loading = false
			w.data = data
			w.model = model
			if err != nil {
				w.err = err.Error()
			} else {
				mf.render(w)
				mf.prepare(w)
			}
			mf.redraw(w)
		}
	})
}

func (mf *model3DFeature) prepare(w *model3DWindow) {
	model := w.model
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelPreview = cancel
	w.preparing = true
	// Keep the first image and camera controls usable while preparing the LOD.
	// The worker returns a new model; it never mutates geometry being rendered.
	mf.host.backgroundResult(func() func() {
		preview, err := model.Preview(ctx)
		cancel()
		return func() {
			if w.closed {
				return
			}
			w.preparing = false
			if err != nil {
				w.err = err.Error()
			} else if preview != model {
				w.model = preview
				mf.render(w)
			}
			mf.redraw(w)
		}
	})
}
func (mf *model3DFeature) redraw(w *model3DWindow) {
	if win, ok := w.win.(*mygo.Window); ok {
		win.Update(func() {})
	}
}
func (mf *model3DFeature) render(w *model3DWindow) {
	w.refineAt = w.now.Add(180 * time.Millisecond)
	view := w.view
	view.Interactive = true
	// Raster work, as well as triangle count, stays bounded during interaction.
	if side := max(view.Width, view.Height); side > 480 {
		scale := 480. / float64(side)
		view.Width, view.Height = max(1, int(float64(view.Width)*scale)), max(1, int(float64(view.Height)*scale))
	}
	mf.requestRender(w, view)
}

func (mf *model3DFeature) requestRender(w *model3DWindow, view model3d.View) {
	if w.closed || w.model == nil {
		return
	}
	w.requested = view
	if w.busy {
		// Finish short interactive frames so continuous input cannot starve the
		// display. Only a superseded full-detail frame is worth canceling.
		if !w.rendering.Interactive && w.rendering != view && w.cancel != nil {
			w.cancel()
		}
		return
	}
	w.busy = true
	w.rendering = view
	model := w.model
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	mf.host.backgroundResult(func() func() {
		im, err := model.Render(ctx, view)
		canceled := ctx.Err() != nil
		cancel()
		return func() {
			w.busy = false
			if w.closed {
				return
			}
			if err == nil && !canceled && (view.Interactive || view == w.requested) {
				w.bitmap = ui.NewBitmap(im)
			} else if !canceled {
				if err != nil {
					w.err = err.Error()
				}
			}
			if w.requested != view {
				mf.requestRender(w, w.requested)
			}
			mf.redraw(w)
		}
	})
}
func (mf *model3DFeature) view(c *ui.Context, w *model3DWindow) {
	w.now = c.Now()
	c.Root().Font(mf.host.interfaceFont())
	t := c.Theme()
	top := c.TitleBar().Height
	if hasAppWindowControls() {
		top = max(top, captionBand)
	}
	ui.Column(c.Key("model3d-view")).Grow(1).Padding(top+12, 16, 16, 16).Gap(12).Children(func() {
		ui.Text(c, path.Base(strings.ReplaceAll(w.name, "\\", "/"))).FontSize(15).MinWidth(0).SingleLine()
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			button := func(key, label string, fn func()) {
				if ui.Button(c.Key(key), i18n.T(label)).Disabled(w.model == nil).Clicked() {
					fn()
					mf.render(w)
				}
			}
			button("zoom-in", "放大", func() { w.view.Distance = math.Max(1.25, w.view.Distance*.85) })
			button("zoom-out", "缩小", func() { w.view.Distance = math.Min(12, w.view.Distance/.85) })
			button("reset", "复位视角", func() { w.view.Yaw = .45; w.view.Pitch = .2; w.view.Distance = 3 })
			wire := w.view.Wireframe
			if ui.Checkbox(c.Key("wireframe"), &wire, i18n.T("线框")).Disabled(w.model == nil).Changed() {
				w.view.Wireframe = wire
				mf.render(w)
			}
			if ui.Button(c.Key("export"), i18n.T("导出 GLB")).Disabled(len(w.data) == 0).Clicked() {
				mf.export(w)
			}
		})
		if w.err != "" {
			ui.Text(c, w.err).TextColor(t.Danger).FontSize(13)
		}
		canvas := ui.Box(c.Key("model3d-canvas")).Grow(1).MinHeight(160).Focusable().Label(i18n.T("3D 模型，拖动旋转，方向键旋转，加减键缩放")).Background(t.Surface).Radius(panelRadius)
		canvas.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				w.view.Distance = math.Max(1.25, math.Min(12, w.view.Distance*math.Exp(float64(ev.DY)*.003)))
				mf.render(w)
				return true
			}
			if ev.Kind == ui.InputZoom && ev.Scale > 0 {
				w.view.Distance = math.Max(1.25, math.Min(12, w.view.Distance/float64(ev.Scale)))
				mf.render(w)
				return true
			}
			return false
		})
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			w.width, w.height = max(1, int(r.W)), max(1, int(r.H))
			if w.bitmap != nil {
				bw, bh := w.bitmap.Size()
				scale := min(r.W/float32(bw), r.H/float32(bh))
				p.ImageRegion(w.bitmap, ui.Rect{}, ui.Rect{X: r.X + (r.W-float32(bw)*scale)/2, Y: r.Y + (r.H-float32(bh)*scale)/2, W: float32(bw) * scale, H: float32(bh) * scale}, ui.ImageOptions{})
			}
		})
		dx, dy, held := canvas.Dragged()
		changed := false
		if held && (dx != 0 || dy != 0) {
			w.view.Yaw += float64(dx) * .01
			w.view.Pitch = math.Max(-1.5, math.Min(1.5, w.view.Pitch+float64(dy)*.01))
			changed = true
		}
		for _, key := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown} {
			if canvas.Shortcut(0, key) {
				switch key {
				case ui.KeyLeft:
					w.view.Yaw -= .15
				case ui.KeyRight:
					w.view.Yaw += .15
				case ui.KeyUp:
					w.view.Pitch -= .15
				case ui.KeyDown:
					w.view.Pitch += .15
				}
				changed = true
			}
		}
		if canvas.Shortcut(0, ui.KeyEqual) {
			w.view.Distance = math.Max(1.25, w.view.Distance*.85)
			changed = true
		}
		if canvas.Shortcut(0, ui.KeyMinus) {
			w.view.Distance = math.Min(12, w.view.Distance/.85)
			changed = true
		}
		if w.width > 0 && w.height > 0 {
			width, height := w.width, w.height
			if max(width, height) > 1000 {
				scale := 1000. / float64(max(width, height))
				width = int(float64(width) * scale)
				height = int(float64(height) * scale)
			}
			if width != w.view.Width || height != w.view.Height {
				w.view.Width, w.view.Height = width, height
				changed = true
			}
		}
		if changed {
			mf.render(w)
		}
		if !w.refineAt.IsZero() && w.model != nil {
			if !held && !c.Now().Before(w.refineAt) {
				w.refineAt = time.Time{}
				mf.requestRender(w, w.view)
			} else if !held {
				c.After(w.refineAt.Sub(c.Now()))
			}
		}
		if w.loading || w.busy || w.preparing {
			ui.Text(c, i18n.T("正在准备 3D 预览")).FontSize(12).TextColor(t.TextMuted)
		} else if w.model != nil {
			ui.Text(c, fmt.Sprintf(i18n.T("%d 个三角面，拖动旋转，按钮缩放"), w.model.Faces)).FontSize(12).TextColor(t.TextMuted)
		}
	})
	if win, ok := w.win.(*mygo.Window); ok && hasAppWindowControls() {
		windowButtons(c, win)
	}
	if c.Shortcut(0, ui.KeyEscape) && w.win != nil {
		w.win.Close()
	}
}
func (mf *model3DFeature) export(w *model3DWindow) {
	data := w.data
	name := path.Base(strings.ReplaceAll(w.name, "\\", "/"))
	mf.host.backgroundResult(func() func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: i18n.T("导出 GLB"), DefaultPath: name, Filters: []mygo.FileFilter{{Name: "GLB", Extensions: []string{"glb"}}}})
		if err == nil && dest != "" {
			err = fsutil.WriteFileAtomic(dest, data, 0644)
		}
		return func() {
			if err != nil && !w.closed {
				w.err = err.Error()
				mf.redraw(w)
			}
		}
	})
}
