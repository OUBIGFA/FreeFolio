package app

import (
	"context"
	"fmt"
	"image"
	"math"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/egoist/mygo"
)

type model3DHost interface {
	backgroundResult(func() func())
	makeWindow(string, func(*ui.Context), func() bool) windowHandle
	interfaceFont() string
	optionalResources() *resourceState
}
type model3DFeature struct {
	host    model3DHost
	windows []*model3DWindow
}
type model3DWindow struct {
	studio                localresource.F3DSession
	studioBusy            bool
	lastFrame             image.Image
	win                   windowHandle
	name                  string
	data                  []byte
	model                 *model3d.Model
	session               *model3d.Session
	bitmap                *ui.Bitmap
	frameBuf              *image.RGBA
	spareBuf              *image.RGBA
	frameGen              uint64
	view                  model3d.View
	requested, rendering  model3d.View
	cancel, cancelPreview context.CancelFunc
	loading, busy, closed bool
	exporting             bool
	pinned                bool
	preparing             bool
	err                   string
	width, height         int
	pixelScale            float32
	panDrag               bool
	panX, panY            float32
	now, refineAt         time.Time
}

func (mf *model3DFeature) open(name string, read func() ([]byte, error)) {
	mf.host.optionalResources().ensureResourcesInspected()
	w := &model3DWindow{name: name, loading: true, view: model3d.PreviewView(800, 600, 3)}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	mf.windows = append(mf.windows, w)
	w.win = mf.host.makeWindow(i18n.T("3D 预览"), func(c *ui.Context) { mf.view(c, w) }, func() bool {
		w.closed = true
		w.lastFrame = nil
		if !w.studioBusy {
			go w.studio.Close()
		}
		if w.cancel != nil {
			w.cancel()
		}
		if w.cancelPreview != nil {
			w.cancelPreview()
		}
		if w.session != nil {
			w.session.Close()
			w.session = nil
		}
		w.data, w.model, w.bitmap, w.frameBuf, w.spareBuf = nil, nil, nil, nil, nil
		for i, v := range mf.windows {
			if v == w {
				mf.windows = append(mf.windows[:i], mf.windows[i+1:]...)
				break
			}
		}
		return true
	})
	watchViewerOutsidePress(w.win, func() { mf.dismissOutside(w) })
	mf.host.backgroundResult(func() func() {
		data, err := read()
		var model *model3d.Model
		var session *model3d.Session
		if err == nil {
			model, err = model3d.ParseContext(ctx, data)
		}
		if err == nil && model != nil {
			session, _ = model.NewSession()
		}
		cancel()
		return func() {
			if w.closed {
				if session != nil {
					session.Close()
				}
				return
			}
			w.loading = false
			w.data = data
			w.model = model
			w.session = session
			if err != nil {
				w.err = err.Error()
			} else {
				mf.render(w)
				if !session.GPU() {
					mf.prepare(w)
				}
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
		windowUpdate(win)(func() {})
	}
}

func (mf *model3DFeature) dismissOutside(w *model3DWindow) {
	// Clicking outside the preview window closes it automatically, while a
	// pinned window or active export file dialog keeps the window alive.
	if !w.closed && !w.pinned && !w.exporting && w.win != nil {
		w.win.Close()
	}
}
func (mf *model3DFeature) render(w *model3DWindow) {
	if w.session != nil && w.session.GPU() && !studioRender(w.view) {
		w.refineAt = time.Time{}
		view := w.view
		view.Interactive = false
		mf.requestRender(w, view)
		return
	}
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
		if (w.studioBusy || w.session == nil || !w.session.GPU()) && !w.rendering.Interactive && w.rendering != view && w.cancel != nil {
			w.cancel()
		}
		return
	}
	w.busy = true
	w.rendering = view
	w.studioBusy = studioRender(view)
	studio := w.studioBusy
	root := ""
	if studio {
		root = mf.host.optionalResources().resourceDirectory()
	}
	data := w.data
	model := w.model
	session := w.session
	buf := w.spareBuf
	w.spareBuf = nil
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	mf.host.backgroundResult(func() func() {
		var rgba *image.RGBA
		var im image.Image
		var err error
		if studio {
			im, err = w.studio.Render(ctx, root, model, data, view)
		} else if session != nil {
			rgba, err = session.RenderInto(ctx, view, buf)
		} else {
			im, err = model.Render(ctx, view)
		}
		canceled := ctx.Err() != nil
		cancel()
		return func() {
			w.busy = false
			w.studioBusy = false
			if w.closed && studio {
				go w.studio.Close()
			}
			if w.closed {
				return
			}
			if err == nil && !canceled && (view.Interactive || !studio && session.GPU() || view == w.requested) {
				var src image.Image
				if rgba != nil {
					w.spareBuf = w.frameBuf
					w.frameBuf = rgba
					src = rgba
				} else if im != nil {
					src = im
				}
				if src != nil {
					if w.bitmap == nil {
						w.bitmap = ui.NewBitmap(src)
					} else {
						w.bitmap.Update(src)
					}
					w.frameGen++
					w.lastFrame = src
					w.err = ""
				}
			} else if !canceled {
				if rgba != nil && w.spareBuf == nil {
					w.spareBuf = rgba
				}
				if err != nil {
					w.err = err.Error()
				}
			} else if rgba != nil && w.spareBuf == nil {
				w.spareBuf = rgba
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
	c.Root().Background(t.Background)
	bar := c.TitleBar()
	headerH := max(52, bar.Height)
	if hasAppWindowControls() {
		headerH = max(headerH, captionBand)
	}
	resetView := func() {
		w.view.Yaw = .45
		w.view.Pitch = .2
		w.view.Distance = 3
		w.view.PanX = 0
		w.view.PanY = 0
	}
	ui.Column(c.Key("model3d-view")).Fill().Background(t.Background).Children(func() {
		ui.Row(c.Key("model3d-header")).Height(headerH).Background(t.Surface).
			Padding(0, bar.Right+16, 0, bar.Left+16).Gap(12).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Text(c, path.Base(strings.ReplaceAll(w.name, "\\", "/"))).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			ui.Row(c.Key("model3d-header-actions")).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if viewerPinButton(c, "model3d-pin", w.pinned).Clicked() {
					w.pinned = !w.pinned
					if w.win != nil {
						w.win.SetAlwaysOnTop(w.pinned)
					}
				}
				if win, ok := w.win.(*mygo.Window); ok && hasAppWindowControls() {
					windowButtons(c, win)
				}
			})
		})
		ui.Column(c.Key("model3d-body")).Grow(1).MinHeight(0).Padding(12, 16, 16, 16).Gap(12).Children(func() {
			ui.Row(c.Key("model3d-toolbar")).Gap(8).Wrap().AlignItems(ui.Center).DragWindow().Children(func() {
				button := func(key, label string, fn func()) {
					if chrome.Button(c.Key(key), i18n.T(label)).Disabled(w.model == nil).Clicked() {
						fn()
						mf.render(w)
					}
				}
				button("zoom-in", "放大", func() { w.view.Distance = math.Max(1.25, w.view.Distance*.85) })
				button("zoom-out", "缩小", func() { w.view.Distance = math.Min(12, w.view.Distance/.85) })
				button("reset", "复位视角", resetView)
				mf.previewModes(c, w)
				if chrome.Button(c.Key("snapshot"), i18n.T("导出 PNG")).Disabled(w.exporting || w.lastFrame == nil || w.studioBusy || studioRender(w.view) && !w.refineAt.IsZero()).Clicked() {
					mf.exportFrame(w)
				}
				if chrome.Button(c.Key("export"), i18n.T("导出 3D 文件")).Disabled(len(w.data) == 0 || w.exporting).Clicked() {
					mf.export(w)
				}
			})
			if w.err != "" {
				ui.Text(c, w.err).TextColor(t.Danger).FontSize(13).SingleLine().Tooltip(w.err)
			}
			canvas := ui.Box(c.Key("model3d-canvas")).Grow(1).MinHeight(160).Focusable().Label(i18n.T("3D 模型，拖动旋转，方向键旋转，加减键缩放")).Background(t.Surface).Radius(panelRadius)
			canvas.HandleInput(func(ev ui.InputEvent) bool {
				switch ev.Kind {
				case ui.InputScroll:
					w.view.Distance = math.Max(1.25, math.Min(12, w.view.Distance*math.Exp(float64(ev.DY)*.003)))
					mf.render(w)
					return true
				case ui.InputZoom:
					if ev.Scale > 0 {
						w.view.Distance = math.Max(1.25, math.Min(12, w.view.Distance/float64(ev.Scale)))
						mf.render(w)
						return true
					}
				case ui.InputPointerDown:
					if ev.Button == 0 && ev.Clicks >= 2 {
						resetView()
						mf.render(w)
						return true
					}
					if ev.Button == 1 || ev.Button == 2 || (ev.Button == 0 && ev.Mods&ui.Shift != 0) {
						w.panDrag = true
						w.panX, w.panY = ev.X, ev.Y
						return true
					}
				case ui.InputPointerMove:
					if w.panDrag {
						dx := float64(ev.X - w.panX)
						dy := float64(ev.Y - w.panY)
						w.panX, w.panY = ev.X, ev.Y
						scale := w.view.Distance / max(240., float64(max(w.width, w.height)))
						w.view.PanX = math.Max(-4, math.Min(4, w.view.PanX-dx*scale))
						w.view.PanY = math.Max(-4, math.Min(4, w.view.PanY+dy*scale))
						mf.render(w)
						return true
					}
				case ui.InputPointerUp:
					if w.panDrag {
						w.panDrag = false
						return true
					}
				}
				return false
			})
			canvas.Draw(func(p *ui.Painter, r ui.Rect) {
				w.width, w.height = max(1, int(r.W)), max(1, int(r.H))
				w.pixelScale = max(float32(1), p.Scale())
				if w.bitmap != nil {
					bw, bh := w.bitmap.Size()
					scale := min(r.W/float32(bw), r.H/float32(bh))
					p.ImageRegion(w.bitmap, ui.Rect{}, ui.Rect{X: r.X + (r.W-float32(bw)*scale)/2, Y: r.Y + (r.H-float32(bh)*scale)/2, W: float32(bw) * scale, H: float32(bh) * scale}, ui.ImageOptions{})
				}
			})
			dx, dy, held := canvas.Dragged()
			if held || w.panDrag {
				canvas.Cursor(ui.CursorGrabbing)
			} else {
				canvas.Cursor(ui.CursorGrab)
			}
			changed := false
			if held && !w.panDrag && (dx != 0 || dy != 0) {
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
				pixelScale := float64(max(float32(1), w.pixelScale))
				maxSide := 1000.
				if w.session != nil && w.session.GPU() || studioRender(w.view) {
					maxSide = 1600.
				}
				width := max(1, int(math.Round(float64(w.width)*pixelScale)))
				height := max(1, int(math.Round(float64(w.height)*pixelScale)))
				if float64(max(width, height)) > maxSide {
					scale := maxSide / float64(max(width, height))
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
			if w.studioBusy {
				ui.Text(c, i18n.T("F3D 正在渲染，移动视角可中断")).FontSize(12).TextColor(t.TextMuted)
			} else if w.loading || w.preparing || (w.busy && w.bitmap == nil) {
				ui.Text(c, i18n.T("正在准备 3D 预览")).FontSize(12).TextColor(t.TextMuted)
			} else if w.model != nil {
				hint := fmt.Sprintf(i18n.T("%d 个三角面，拖动旋转，右键平移，滚轮缩放"), w.model.Faces)
				if w.pinned {
					hint += i18n.T("，窗口已置顶，按 Esc 关闭")
				} else if viewerOutsidePressSupported {
					hint += i18n.T("，点击窗口外或按 Esc 关闭")
				}
				ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
	if c.Shortcut(0, ui.KeyEscape) && w.win != nil {
		w.win.Close()
	}
}
func (mf *model3DFeature) export(w *model3DWindow) {
	if w.exporting || len(w.data) == 0 {
		return
	}
	w.exporting = true
	data := w.data
	name := path.Base(strings.ReplaceAll(w.name, "\\", "/"))
	parent, _ := w.win.(*mygo.Window)
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	var filters []mygo.FileFilter
	switch ext {
	case "obj":
		filters = []mygo.FileFilter{{Name: "OBJ", Extensions: []string{"obj"}}}
	case "stl":
		filters = []mygo.FileFilter{{Name: "STL", Extensions: []string{"stl"}}}
	default:
		filters = []mygo.FileFilter{{Name: "GLB", Extensions: []string{"glb"}}}
	}
	mf.host.backgroundResult(func() func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: i18n.T("导出 3D 文件"), DefaultPath: name, Filters: filters})
		if err == nil && dest != "" {
			err = fsutil.WriteFileAtomic(dest, data, 0644)
		}
		return func() {
			w.exporting = false
			if err != nil && !w.closed {
				w.err = err.Error()
			}
			if !w.closed {
				mf.redraw(w)
			}
		}
	})
}
