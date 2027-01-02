package editor

import (
	"bytes"
	"context"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
	"image"
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

const boardImageLoadLimit = 2

// Include the dense scene's padded render target so panning into its retained
// pixels never shows an image that was omitted from preparation. Exports and
// image annotation snapshots have no viewport and load all live resources.
func (b *Board) mediaVisible(e *whiteboard.Element) bool {
	if e == nil || e.IsDeleted {
		return false
	}
	if b.lastRect.W <= 0 || b.lastRect.H <= 0 || b.ai.panel && b.ai.edit == e.ID {
		return true
	}
	view := whiteboard.Box{X: -b.PanX / b.Zoom, Y: -b.PanY / b.Zoom, W: float64(b.lastRect.W) / b.Zoom, H: float64(b.lastRect.H) / b.Zoom}
	return view.Expand(240 / b.Zoom).Intersects(b.elementBounds(e))
}

// boardImageMinSide is the smallest side a picture is decoded to, so that
// a board zoomed far out redecodes nothing as it zooms in a little.
const (
	boardImageMinSide  = 256
	boardSVGExportSide = 2048
	boardSVGMaxSide    = 4096
	board3DMaxSide     = 1024
)

// boardBitmap is a picture decoded no larger than the board shows it: a
// board zoomed out to see all of it holds the memory of thumbnails, not of
// its photos, and so do the textures the GPU keeps of them. Crops stay
// measured in the picture's own pixels, w by h.
type boardBitmap struct {
	bm   *ui.Bitmap
	w, h int
	// side is the longest side asked for, which the bitmap has; 0 when it
	// holds the full picture.
	side                int
	maxSide, exportSide int
}

// natural is the size of the full picture, upright.
func (bb *boardBitmap) natural() (float32, float32) { return float32(bb.w), float32(bb.h) }

// region is crop, in the picture's own pixels, in the bitmap's; empty for
// the whole bitmap.
func (bb *boardBitmap) region(crop *whiteboard.ImageCrop) ui.Rect {
	if crop == nil {
		return ui.Rect{}
	}
	bw, _ := bb.bm.Size()
	k := float32(bw) / float32(bb.w)
	return ui.Rect{X: float32(crop.X) * k, Y: float32(crop.Y) * k, W: float32(crop.Width) * k, H: float32(crop.Height) * k}
}

// fits tells whether the bitmap can stay for a picture wanted at side:
// sharp enough, and at most one step larger, so that zooming back and forth
// across a step redecodes nothing.
func (bb *boardBitmap) fits(side int) bool {
	if bb.maxSide > 0 {
		want := side
		if want == 0 {
			want = bb.exportSide
		} else if want > bb.maxSide {
			want = bb.maxSide
		}
		return bb.side >= want && bb.side <= 2*want
	}
	if bb.side == 0 {
		return side == 0 || max(bb.w, bb.h) <= 2*side
	}
	return side != 0 && bb.side >= side && bb.side <= 2*side
}

// Decode for the larger of the zoomed card and the unscaled settings
// preview. Exports have no viewport and request the original pixels.
func (b *Board) imageSide(e *whiteboard.Element) int {
	if b.lastRect.W <= 0 || b.lastRect.H <= 0 {
		return 0
	}
	scale := float64(b.pixelScale)
	if scale <= 0 {
		scale = 2 // before the first paint, the sharper of the usual screens
	}
	need := math.Max(math.Abs(e.W), math.Abs(e.H)) * b.Zoom
	if b.ai.panel && b.ai.edit == e.ID {
		r := b.ai.settingsPreview.LayoutBounds()
		need = max(need, float64(max(r.W, r.H)))
	}
	need *= scale
	side := boardImageMinSide
	for float64(side) < need {
		if side >= 1<<14 {
			return 1 << 14
		}
		side *= 2
	}
	return side
}

// widerSide is the side that serves both a and b, where 0 is the full
// picture.
func widerSide(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	return max(a, b)
}

// decodeBoardBitmap decodes data no longer on either side than side, or
// whole for 0. The bitmap keeps neither data nor the full pixels.
func decodeBoardBitmap(data []byte, side int) (*boardBitmap, error) {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		if int64(cfg.Width)*int64(cfg.Height) > 100_000_000 {
			return nil, fmt.Errorf("image dimensions exceed limit")
		}
		if side >= max(cfg.Width, cfg.Height) {
			side = 0
		}
		bm, err := ui.DecodeBitmapScaled(data, side)
		if err != nil {
			return nil, err
		}
		// A JPEG turned by its EXIF orientation shows with its sides swapped,
		// which the bitmap, shrunk or not, has kept.
		w, h := cfg.Width, cfg.Height
		if bw, bh := bm.Size(); (bw > bh) != (w > h) && bw != bh && w != h {
			w, h = h, w
		}
		return &boardBitmap{bm: bm, w: w, h: h, side: side}, nil
	}
	if bytes.HasPrefix(data, []byte("glTF")) || model3d.IsOBJ(data) || model3d.IsSTL(data) {
		model, err := model3d.Parse(data)
		if err != nil {
			return nil, err
		}
		size := min(board3DMaxSide, max(128, side))
		if side == 0 {
			size = board3DMaxSide
		}
		image, err := model.Render(context.Background(), model3d.ThumbnailView(size))
		if err != nil {
			return nil, err
		}
		return &boardBitmap{bm: ui.NewBitmap(image), w: size, h: size, side: size, maxSide: board3DMaxSide, exportSide: board3DMaxSide}, nil
	}
	if svgasset.IsSVG(data) {
		if err := svgasset.Validate(data); err != nil {
			return nil, err
		}
		s, err := ui.ParseSVG(data)
		if err != nil {
			return nil, err
		}
		w, h := s.Size()
		if w <= 0 || h <= 0 || math.IsNaN(float64(w)) || math.IsNaN(float64(h)) || w > 1e6 || h > 1e6 {
			return nil, fmt.Errorf("invalid SVG size")
		}
		target := side
		if target == 0 {
			target = boardSVGExportSide
		} else if target > boardSVGMaxSide {
			target = boardSVGMaxSide
		}
		scale := float32(target) / max(w, h)
		rw := max(1, int(math.Round(float64(w*scale))))
		rh := max(1, int(math.Round(float64(h*scale))))
		image := s.Image(rw, rh, nil)
		return &boardBitmap{bm: ui.NewBitmap(image), w: max(1, int(w)), h: max(1, int(h)), side: target, maxSide: boardSVGMaxSide, exportSide: boardSVGExportSide}, nil
	}
	_, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("invalid image dimensions")
}

// Share two decode slots between imported pictures and generated previews.
// Defer unscheduled work to the frame requested by the next completion rather
// than spawning a goroutine for every image in a large scene.
func (b *Board) loadBitmap(o BoardOptions, load func() (*boardBitmap, error), apply func(*boardBitmap, error)) bool {
	if o.Dispatch == nil {
		apply(load())
		return true
	}
	if b.imageLoads >= boardImageLoadLimit {
		return false
	}
	b.imageLoads++
	go func() {
		bitmap, err := load()
		if o.ImageDecoded != nil {
			o.ImageDecoded()
		}
		o.Dispatch(func() {
			b.imageLoads--
			apply(bitmap, err)
		})
	}()
	return true
}
