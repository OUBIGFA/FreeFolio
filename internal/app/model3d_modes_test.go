package app

import (
	"bytes"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestPreviewModesAndCamera(t *testing.T) {
	app, _ := newTestApp(t)
	host := &queued3DHost{App: app}
	viewer := model3DFeature{host: host}
	data := cube3D(t)
	model, err := model3d.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	session, err := model.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	window := &model3DWindow{data: data, model: model, session: session, name: "cube.glb", view: model3d.PreviewView(640, 420, 3)}
	tester := ui.NewTester(func(ctx *ui.Context) { viewer.view(ctx, window) }, 720, 540)
	finish := func() {
		for range 3 {
			tester.Frame()
			tester.Advance(time.Second)
			for len(host.jobs) > 0 {
				host.complete(t)
			}
		}
	}
	finish()
	previous := "白模+线条"
	var plain []byte
	for _, label := range []string{"白模", "白模+线条", "线框", "法线", "UV 棋盘格", "原色", "材质+线条", "材质"} {
		if err := tester.Click(previous); err != nil {
			t.Fatal(err)
		}
		tester.Advance(200 * time.Millisecond)
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		finish()
		if window.err != "" || window.lastFrame == nil {
			t.Fatalf("%s: %s", label, window.err)
		}
		frame := image.NewRGBA(window.lastFrame.Bounds())
		draw.Draw(frame, frame.Bounds(), window.lastFrame, image.Point{}, draw.Src)
		if label == "白模" {
			plain = frame.Pix
		}
		if label == "白模+线条" && (bytes.Equal(plain, frame.Pix) || !window.view.Edges || window.view.Shading != model3d.Clay) {
			t.Fatal("clay edges did not render")
		}
		if os.Getenv("FREEFOLIO_SNAPSHOT") != "" {
			savePNG(t, filepath.Join(snapshotDir(t, ""), "preview-"+label+".png"), tester)
		}
		previous = label
	}
	if err := tester.Click("视角"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
	if err := tester.Click("正交投影"); err != nil {
		t.Fatal(err)
	}
	finish()
	if !window.view.Orthographic {
		t.Fatal("orthographic view not set")
	}
}
