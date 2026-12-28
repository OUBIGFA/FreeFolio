package editor

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardIconsRasterizeAtDisplayedSize(t *testing.T) {
	for _, name := range []string{"text", "image", "group", "sticky-note", "sparkles", "player-play", "player-stop", "trash"} {
		for _, zoom := range []float32{0.5, 1, 1.25, 1.5, 2, 4} {
			t.Run(fmt.Sprintf("%s/%g", name, zoom), func(t *testing.T) {
				icon := boardIcon(name)
				if icon == nil {
					t.Fatal("missing icon")
				}
				for _, scale := range []float32{1, 1.25, 1.5, 2} {
					for _, dark := range []bool{false, true} {
						render := func(surface string) []byte {
							tt := ui.NewTester(func(c *ui.Context) {
								root := ui.Box(c).Fill().Background(c.Theme().Background)
								if surface == "widget" {
									root.Children(func() {
										ui.Box(c).Fill().TransformOrigin(0, 0).Scale(zoom, zoom).Children(func() {
											boardScaledIcon(c, icon, 16, c.Theme().Text, zoom).Absolute().Left(8).Top(8)
										})
									})
									return
								}
								root.Draw(func(p *ui.Painter, _ ui.Rect) {
									if surface == "canvas" {
										p.Transform(ui.Scaling(zoom, zoom), 0, 0, func() {
											paintBoardIcon(p, icon, ui.Rect{X: 8, Y: 8, W: 16, H: 16}, c.Theme().Text, zoom)
										})
									} else {
										p.Icon(icon, ui.Rect{X: 8 * zoom, Y: 8 * zoom, W: 16 * zoom, H: 16 * zoom}, c.Theme().Text)
									}
								})
							}, 128, 128)
							tt.SetScale(scale)
							tt.SetDark(dark)
							tt.Frame()
							return tt.Image().Pix
						}
						want := render("native")
						for _, surface := range []string{"canvas", "widget"} {
							if !bytes.Equal(render(surface), want) {
								t.Fatalf("zoomed %s icon differs from native size at display scale %g, dark=%v", surface, scale, dark)
							}
						}
					}
				}
			})
		}
	}
}

func TestBoardInlineSelectAndRunIconScaling(t *testing.T) {
	b := NewBoard(whiteboard.NewScene())
	defer b.Close()
	models := []BoardAIModel{
		{Connection: "cloud", Model: "m1", Name: "Model 1"},
		{Connection: "cloud", Model: "m2", Name: "Model 2"},
	}
	o := BoardOptions{AI: &BoardAI{Models: func(whiteboard.AIRole) []BoardAIModel { return models }}}
	id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{40, 40}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model = "cloud", "m1"
	})
	b.Zoom, b.PanX, b.PanY = 2.0, 40, 40
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	if btn, ok := tt.AccessByRole(ui.RolePopUpButton, "画幅比例"); !ok || btn.Value == "" {
		t.Fatalf("inline select missing PopUpButton role or value: ok=%v btn=%+v", ok, btn)
	}
	if err := tt.Click("画幅比例"); err != nil {
		t.Fatalf("click inline select: %v", err)
	}
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("pick inline select option: %v", err)
	}
	if got := whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.AspectRatio; got != "16:9" {
		t.Fatalf("inline select did not update AspectRatio: got %q", got)
	}
	// Verify low-zoom run button (btnScale=0.45 at zoom=0.25) renders cleanly.
	b.Zoom = 0.25
	tt.Frame()
	if _, ok := tt.Find("运行此节点"); !ok {
		t.Fatal("low-zoom inline run button missing")
	}
}
