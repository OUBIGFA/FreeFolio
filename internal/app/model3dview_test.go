package app

import (
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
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
	t.Cleanup(func() {
		if w.session != nil {
			w.session.Close()
		}
	})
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
	before := w.frameGen
	mf.requestRender(w, w.view)
	w.view.Yaw += .4
	mf.render(w)
	h.complete(t) // The old full frame must not replace the latest displayed image.
	if w.frameGen != before {
		t.Fatal("superseded full-detail render replaced the display")
	}
	h.complete(t)
	if w.frameGen == before {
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
	if w.view.Shading != model3d.Clay || !w.view.Edges || w.view.Wireframe {
		t.Fatal("expected clay with visible edges by default")
	}
	window.close()
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	if w.model != nil || w.session != nil || w.bitmap != nil || w.data != nil || len(mf.windows) != 0 {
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
	var window *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		window = &fakeWindow{title: title, view: view, close: close}
		return window
	}
	t.Cleanup(func() {
		if window != nil {
			window.close()
		}
	})
	h := &queued3DHost{App: a}
	mf := &model3DFeature{host: h}
	mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
	for len(h.jobs) > 0 {
		h.complete(t)
	}
	w := mf.windows[0]
	for frame := 0; frame < 4; frame++ {
		before := w.frameGen
		firstBitmap := w.bitmap
		mf.render(w)
		for i := 0; i < 5; i++ {
			w.view.Yaw += .1
			mf.render(w)
		}
		h.complete(t)
		if w.bitmap == nil || w.frameGen == before {
			t.Fatal("continuous input starved the displayed frame")
		}
		if firstBitmap != nil && w.bitmap != firstBitmap {
			t.Fatal("frame update allocated a new bitmap instead of updating in place")
		}
	}
	h.complete(t)
	if w.busy || len(h.jobs) != 0 {
		t.Fatal("latest view did not finish after input stopped")
	}
}

func Test3DViewerOutsideDismissPreservesExportAndInternalClicks(t *testing.T) {
	for _, mode := range []string{"view", "loading", "pinned", "exporting", "closed"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := newTestApp(t)
			var window *fakeWindow
			a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
				window = &fakeWindow{title: title, view: view, close: close}
				return window
			}
			mf := &model3DFeature{host: a}
			mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
			w := mf.windows[0]
			t.Cleanup(func() {
				if !w.closed {
					window.close()
				}
			})
			if mode == "closed" && w.session != nil {
				w.session.Close()
			}
			w.loading = mode == "loading"
			w.pinned = mode == "pinned"
			w.exporting = mode == "exporting"
			w.closed = mode == "closed"
			mf.dismissOutside(w)
			want := 0
			if mode == "view" || mode == "loading" {
				want = 1
			}
			if window.closed != want {
				t.Fatalf("%s close count = %d, want %d", mode, window.closed, want)
			}
		})
	}

	// Internal clicks inside the 3D viewer must not dismiss the window.
	a, _ := newTestApp(t)
	var window *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		window = &fakeWindow{title: title, view: view, close: close}
		return window
	}
	mf := &model3DFeature{host: a}
	mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
	t.Cleanup(func() { window.close() })
	tt := ui.NewTester(window.view, 900, 760)
	tt.Frame()
	tt.ClickAt(450, 400)
	tt.Frame()
	if window.closed != 0 {
		t.Fatal("internal click closed the 3D viewer")
	}
}

func Test3DViewerPinTogglesAlwaysOnTopAndOutsideDismiss(t *testing.T) {
	a, _ := newTestApp(t)
	var window *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		window = &fakeWindow{title: title, view: view, close: close}
		return window
	}
	mf := &model3DFeature{host: a}
	mf.open("cube.glb", func() ([]byte, error) { return cube3D(t), nil })
	w := mf.windows[0]
	t.Cleanup(func() {
		if !w.closed {
			window.close()
		}
	})
	tt := ui.NewTester(window.view, 900, 760)
	tt.Frame()
	if !tt.HasText("cube.glb") {
		t.Fatal("3D viewer header missing file name")
	}
	if err := tt.Click("置顶窗口"); err != nil {
		t.Fatalf("pin button missing: %v", err)
	}
	tt.Frame()
	if !w.pinned || !window.alwaysOnTop {
		t.Fatalf("expected pinned 3D viewer: pinned=%v alwaysOnTop=%v", w.pinned, window.alwaysOnTop)
	}
	mf.dismissOutside(w)
	if window.closed != 0 {
		t.Fatal("outside click closed pinned 3D viewer")
	}
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("unpin button missing: %v", err)
	}
	tt.Frame()
	if w.pinned || window.alwaysOnTop {
		t.Fatalf("expected unpinned 3D viewer: pinned=%v alwaysOnTop=%v", w.pinned, window.alwaysOnTop)
	}
	mf.dismissOutside(w)
	if window.closed != 1 {
		t.Fatalf("outside click did not close unpinned 3D viewer: closed=%d", window.closed)
	}
}

func TestChatGPTWelcomeDismissesOnOutsideClick(t *testing.T) {
	a, tt := newTestApp(t)
	a.chatgpt.welcome = true
	tt.SetSize(1000, 700)
	tt.Frame()
	if !tt.HasText("正在使用 ChatGPT 套餐") {
		t.Fatal("welcome modal did not open")
	}
	tt.ClickAt(12, 12)
	tt.Frame()
	if a.chatgpt.welcome || !a.prefs.AI.ChatGPTWelcomeSeen {
		t.Fatalf("outside click did not dismiss welcome modal: welcome=%v seen=%v", a.chatgpt.welcome, a.prefs.AI.ChatGPTWelcomeSeen)
	}
}
