package editor

import (
	"bytes"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardLinkAtDisplayedScale(t *testing.T) {
	curve := [4]whiteboard.Point{{4, 4}, {12, 2}, {9, 18}, {24, 14}}
	board := NewBoard(whiteboard.NewScene())
	board.Zoom = 4
	render := func(zoomed bool) []byte {
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, ui.RGB(255, 255, 255), 0)
				ink := ui.RGB(9, 48, 80)
				if zoomed {
					p.Transform(ui.Scaling(4, 4), 0, 0, func() { board.paintAILink(p, curve, ink, 1, 4) })
				} else {
					path := new(ui.Path).Cap(ui.RoundCap).MoveTo(16, 16).CubeTo(48, 8, 36, 72, 96, 56)
					p.StrokePath(path, 4, ink)
				}
			})
		}, 128, 104)
		tester.Frame()
		picture := tester.Image()
		var sample []byte
		for row := 0; row < 80; row++ {
			sample = append(sample, picture.Pix[row*picture.Stride:row*picture.Stride+40*4]...)
		}
		return sample
	}
	if !bytes.Equal(render(true), render(false)) {
		t.Fatal("zoomed link differs from the same curve drawn at display resolution")
	}
}

func TestBoardVectorShapeAtDisplayedScale(t *testing.T) {
	render := func(drawZoom float32) []byte {
		board := NewBoard(whiteboard.NewScene())
		size := float64(4 / drawZoom)
		shape := whiteboard.NewElement(whiteboard.KindDiamond, 3*size, 3*size, 17*size, 19*size)
		shape.Roundness = nil
		shape.Seed = 11
		shape.Roughness = 0
		shape.StrokeWidth = 1.5 * size
		shape.FillColor = "#7788aa"
		shape.FillStyle = whiteboard.FillSolid
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, ui.RGB(255, 255, 255), 0)
				p.Transform(ui.Scaling(drawZoom, drawZoom), 0, 0, func() { board.paintElement(p, shape, false, drawZoom) })
			})
		}, 112, 116)
		tester.SetScale(1.5)
		tester.Frame()
		return tester.Image().Pix
	}
	if !bytes.Equal(render(4), render(1)) {
		t.Fatal("zoomed shape differs from the same vector drawn at physical resolution")
	}
}

func TestBoardTextScaleAndSharpAbove8x(t *testing.T) {
	for _, tc := range []struct {
		zoom, want float32
	}{
		{0.5, 1},
		{1, 1},
		{8, 1},
		{8.1, 2},
		{12, 2},
		{16, 2},
		{16.1, 4},
		{30, 4},
	} {
		if got := boardTextScale(tc.zoom); got != tc.want {
			t.Fatalf("boardTextScale(%v) = %v, want %v", tc.zoom, got, tc.want)
		}
	}

	// Render KindText at 12x zoom (boardTextScale=2, remaining scale=6) and
	// verify it produces the exact same pixels as double-size text at 6x zoom,
	// proving glyphs are rasterized above MyGo's 8x limit.
	renderText := func(zoom float32, fontSize, w, h float64) []byte {
		b := NewBoard(whiteboard.NewScene())
		defer b.Close()
		txt := whiteboard.NewElement(whiteboard.KindText, 0, 0, w, h)
		txt.Text = "提示词ABC"
		txt.FontFamily = 5
		txt.FontSize = fontSize
		txt.StrokeColor = "#111111"
		b.Scene.Elements = append(b.Scene.Elements, txt)
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, ui.RGB(255, 255, 255), 0)
				p.Transform(ui.Scaling(zoom, zoom), 0, 0, func() {
					b.paintElement(p, txt, false, zoom)
				})
			})
		}, 360, 120)
		tt.Frame()
		tt.Frame()
		return tt.Image().Pix
	}
	if !bytes.Equal(renderText(12, 16, 200, 40), renderText(6, 32, 400, 80)) {
		t.Fatal("12x zoomed text differs from 2x-sized text rasterized at 6x")
	}

	// Verify a visible Group does not poison scaleWatch for canvas text at 4x zoom.
	renderWithGroup := func(withGroup bool) []byte {
		b := NewBoard(whiteboard.NewScene())
		defer b.Close()
		txt := whiteboard.NewElement(whiteboard.KindText, 200, 200, 160, 40)
		txt.Text = "Vector Text"
		txt.FontFamily = 5
		txt.FontSize = 16
		txt.StrokeColor = "#111111"
		b.Scene.Elements = append(b.Scene.Elements, txt)
		if withGroup {
			other := whiteboard.NewElement(whiteboard.KindRectangle, 20, 20, 80, 60)
			gid := whiteboard.NewID()
			other.GroupIDs = []string{gid}
			b.Scene.Elements = append(b.Scene.Elements, other)
		}
		b.Zoom = 4
		b.PanX = -760
		b.PanY = -760
		b.fitted = true
		tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, BoardOptions{}) }, 400, 240)
		tt.Frame()
		tt.Frame()
		return tt.Image().Pix
	}
	if !bytes.Equal(renderWithGroup(true), renderWithGroup(false)) {
		t.Fatal("group title altered scaled canvas text rendering")
	}
}
