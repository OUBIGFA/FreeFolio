package app

import (
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/egoist/mygo/ui"
)

// Queue the actual background work so input can arrive before a render finishes,
// without sleeps or replacing the parser/rasterizer with a mock.
type queued3DHost struct {
	*App
	jobs []func() func()
}

func Test3DSettlesToFullDetailAndCancelsStaleDetail(t *testing.T) {
	a, _ := newTestApp(t)
	h := &queued3DHost{App: a}
	mf := &model3DFeature{host: h}
	model, err := model3d.Parse(cube3D(t))
	if err != nil {
		t.Fatal(err)
	}
	w := &model3DWindow{model: model, view: model3d.View{Width: 800, Height: 600, Distance: 3}}
	tt := ui.NewTester(func(c *ui.Context) { mf.view(c, w) }, 900, 760)
	tt.Frame()
	mf.render(w)
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	tt.Frame()
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if w.requested.Interactive {
		t.Fatal("idle viewer never requested full detail")
	}
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	bw, bh := w.bitmap.Size()
	if bw != w.view.Width || bh != w.view.Height {
		t.Fatalf("idle image stayed at interactive resolution: %dx%d", bw, bh)
	}
	before := w.bitmap
	mf.requestRender(w, w.view)
	w.view.Yaw += .4
	mf.render(w)
	h.complete(t) // The old full frame must not replace the latest displayed image.
	if w.bitmap != before {
		t.Fatal("superseded full-detail render replaced the display")
	}
	h.complete(t)
	if w.bitmap == before {
		t.Fatal("interactive frame did not follow canceled detail")
	}
}

func Test3DCloseCancelsWorkAndReleasesImages(t *testing.T) {
	a, _ := newTestApp(t)
	var window *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		window = &fakeWindow{title: title, view: view, close: close}
		return window
	}
	h := &queued3DHost{App: a}
	mf := &model3DFeature{host: h}
	mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
	h.complete(t)
	w := mf.windows[0]
	window.close()
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	if w.model != nil || w.bitmap != nil || w.data != nil || len(mf.windows) != 0 {
		t.Fatal("closed viewer retained images or unfinished work")
	}
}

func (h *queued3DHost) backgroundResult(work func() func()) { h.jobs = append(h.jobs, work) }
func (h *queued3DHost) complete(t *testing.T) {
	t.Helper()
	if len(h.jobs) == 0 || len(h.jobs) > 2 {
		t.Fatalf("expected bounded background work, got %d jobs", len(h.jobs))
	}
	job := h.jobs[0]
	h.jobs = h.jobs[1:]
	job()()
}

func Test3DContinuousInputPublishesFrames(t *testing.T) {
	a, _ := newTestApp(t)
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		return &fakeWindow{title: title, view: view, close: close}
	}
	h := &queued3DHost{App: a}
	mf := &model3DFeature{host: h}
	mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	w := mf.windows[0]
	for frame := 0; frame < 4; frame++ {
		before := w.bitmap
		mf.render(w)
		for i := 0; i < 5; i++ {
			w.view.Yaw += .1
			mf.render(w)
		}
		h.complete(t)
		if w.bitmap == nil || w.bitmap == before {
			t.Fatal("continuous input starved the displayed frame")
		}
	}
	h.complete(t)
	if w.busy || len(h.jobs) != 0 {
		t.Fatal("latest view did not finish after input stopped")
	}
}
