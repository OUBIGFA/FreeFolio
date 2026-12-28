package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
)

// watermarkImageLimit bounds a picture mark read from disk.
const watermarkImageLimit = 32 << 20

// ApplyWatermark returns img with the export watermark blended in, or img
// itself when the mark is off. It runs off the main thread, as exports do.
func ApplyWatermark(img image.Image, s watermark.Settings) (image.Image, error) {
	if !s.Active() {
		return img, nil
	}
	s = s.Normalized()
	b := img.Bounds()
	mark, err := watermarkMark(s, b.Dx())
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	watermark.Blend(dst, mark, s)
	return dst, nil
}

// WatermarkFile marks an encoded picture for export. A JPEG stays JPEG,
// anything else becomes PNG; ext is the extension that now fits, "" when
// the mark is off and data is returned as it was.
func WatermarkFile(data []byte, s watermark.Settings) (out []byte, ext string, err error) {
	if !s.Active() {
		return data, "", nil
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	marked, err := ApplyWatermark(img, s)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	if format == "jpeg" {
		err, ext = jpeg.Encode(&buf, marked, &jpeg.Options{Quality: 95}), ".jpg"
	} else {
		err, ext = png.Encode(&buf, marked), ".png"
	}
	return buf.Bytes(), ext, err
}

// watermarkMark is the mark for a picture width wide: the picture mark
// scaled to its share of the width, or the text shaped to that width.
func watermarkMark(s watermark.Settings, width int) (image.Image, error) {
	mw := s.Width(width)
	if s.Kind == watermark.KindImage {
		pic, err := readWatermarkImage(s.Image)
		if err != nil {
			return nil, err
		}
		return watermark.ScaleMark(pic, mw), nil
	}
	// Measure at a reference size, then set the size that makes the line
	// mw wide. The text is rendered white on black, a coverage mask that
	// watermark.TextMark colours.
	const ref = 100
	font := ui.Font{Size: ref, Weight: 600}
	tw, th := ui.ShapeText(s.Text, font, 0).Size()
	if tw <= 0 {
		return nil, fmt.Errorf("watermark text cannot be shaped")
	}
	size := float32(ref) * float32(mw) / tw
	w := mw + 4
	h := int(math.Ceil(float64(th*size/ref))) + 4
	coverage := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Padding(2).Children(func() {
			ui.Text(c, s.Text).FontSize(size).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).NoWrap()
		})
	}, w, h, 1)
	return watermark.TextMark(coverage, s.Dark), nil
}

func readWatermarkImage(path string) (image.Image, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("watermark image: %w", err)
	}
	if st.Size() > watermarkImageLimit {
		return nil, fmt.Errorf("watermark image exceeds 32 MiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// watermarkSVG is the SVG overlay of the mark for a drawing's view box,
// nil when the mark is off. A picture mark is read here, so a missing file
// fails the export instead of leaving the mark out.
func watermarkSVG(s watermark.Settings) (func(x, y, w, h float64) string, error) {
	if !s.Active() {
		return nil, nil
	}
	var data []byte
	var mime string
	var iw, ih int
	if s.Normalized().Kind == watermark.KindImage {
		st, err := os.Stat(s.Image)
		if err != nil {
			return nil, fmt.Errorf("watermark image: %w", err)
		}
		if st.Size() > watermarkImageLimit {
			return nil, fmt.Errorf("watermark image exceeds 32 MiB")
		}
		if data, err = os.ReadFile(s.Image); err != nil {
			return nil, err
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		mime, iw, ih = "image/"+format, cfg.Width, cfg.Height
	}
	return func(x, y, w, h float64) string { return watermark.SVG(s, x, y, w, h, data, mime, iw, ih) }, nil
}
