package editor

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// quadrantPNG is w×h with a distinct colour in each quadrant.
func quadrantPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{A: 255}
			if x >= w/2 {
				c.R = 255
			}
			if y >= h/2 {
				c.G = 255
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tileColor(t *testing.T, tile gridTile) color.NRGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(tile.data))
	if err != nil {
		t.Fatal(err)
	}
	return color.NRGBAModel.Convert(img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2)).(color.NRGBA)
}

// Tiles come in reading order, add up to the source, and follow the crop
// and flips the board shows.
func TestSplitImageGrid(t *testing.T) {
	data := quadrantPNG(t, 101, 60)
	tiles, err := splitImageGrid(data, nil, false, false, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(tiles) != 4 || tiles[0].w+tiles[1].w != 101 || tiles[0].h+tiles[2].h != 60 {
		t.Fatalf("tiles %+v", tiles)
	}
	want := []color.NRGBA{{0, 0, 0, 255}, {255, 0, 0, 255}, {0, 255, 0, 255}, {255, 255, 0, 255}}
	for i, tile := range tiles {
		if got := tileColor(t, tile); got != want[i] {
			t.Fatalf("tile %d colour %v, want %v", i, got, want[i])
		}
	}
	// Flipped horizontally, the red half comes first.
	flipped, _ := splitImageGrid(data, nil, true, false, 1, 2)
	if got := tileColor(t, flipped[0]); got.R != 255 {
		t.Fatalf("flipped first tile %v", got)
	}
	// Cropped to the lower half, the split only sees green and yellow.
	crop := &whiteboard.ImageCrop{X: 0, Y: 30, Width: 101, Height: 30, NaturalWidth: 101, NaturalHeight: 60}
	lower, _ := splitImageGrid(data, crop, false, false, 1, 2)
	if a, b := tileColor(t, lower[0]), tileColor(t, lower[1]); a.G != 255 || b != (color.NRGBA{255, 255, 0, 255}) || lower[0].h != 30 {
		t.Fatalf("cropped tiles %v %v", a, b)
	}
	if _, err := splitImageGrid(quadrantPNG(t, 2, 2), nil, false, false, 3, 3); err == nil {
		t.Fatal("a picture smaller than the grid was split")
	}
}

// A grid split places the tiles beside the source as one named group in
// one undo step, keeping the source.
func TestBoardGridSplitPlacesGroup(t *testing.T) {
	b := NewBoard(nil)
	o := b.options
	if err := b.insertImage(quadrantPNG(t, 300, 200), whiteboard.Point{150, 100}, false); err != nil {
		t.Fatal(err)
	}
	src := b.SelectedIDs()[0]
	before := len(b.Scene.Elements)
	if _, ok := b.gridSplitTarget(o); !ok {
		t.Fatal("selected image cannot be split")
	}
	b.GridSplit(src, 2, 3, o)
	if b.err != nil {
		t.Fatal(b.err)
	}
	ids := b.SelectedIDs()
	if len(b.Scene.Elements) != before+6 || len(ids) != 6 {
		t.Fatalf("elements %d (was %d), selected %d", len(b.Scene.Elements), before, len(ids))
	}
	s := b.Scene.ElementByID(src)
	first := b.Scene.ElementByID(ids[0])
	if first.X <= s.X+s.W || first.W < 99 || first.W > 101 {
		t.Fatalf("tile at %v width %v beside source %v..%v", first.X, first.W, s.X, s.X+s.W)
	}
	g := first.GroupIDs
	if len(g) != 1 || b.Scene.GroupNames[g[0]] != "宫格 2×3" {
		t.Fatalf("group %v names %v", g, b.Scene.GroupNames)
	}
	if !b.Undo() || len(b.Scene.Elements) != before {
		t.Fatal("one undo should remove the whole split")
	}
	b.ReadOnly = true
	if _, ok := b.gridSplitTarget(o); ok {
		t.Fatal("read-only board offers a split")
	}
}
