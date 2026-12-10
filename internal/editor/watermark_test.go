package editor

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func blackPicture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

// brightPixels counts pixels lighter than black in r.
func brightPixels(img image.Image, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA); c.R > 40 {
				n++
			}
		}
	}
	return n
}

// A text mark is shaped with the system's fonts into the corner it is set
// to, and nowhere else.
func TestApplyWatermarkText(t *testing.T) {
	img := blackPicture(800, 400)
	s := watermark.Settings{Enabled: true, Text: "FreeFolio 水印", Position: "bottom-right", Opacity: 1}
	marked, err := ApplyWatermark(img, s)
	if err != nil {
		t.Fatal(err)
	}
	if brightPixels(marked, image.Rect(500, 300, 800, 400)) < 200 {
		t.Fatal("no mark in the bottom-right corner")
	}
	if brightPixels(marked, image.Rect(0, 0, 400, 200)) != 0 {
		t.Fatal("mark outside its corner")
	}
	if off, _ := ApplyWatermark(img, watermark.Settings{Text: "off"}); off != image.Image(img) {
		t.Fatal("an inactive mark changed the picture")
	}
}

// A picture mark is scaled to its share of the width; a JPEG stays JPEG.
func TestWatermarkFilePicture(t *testing.T) {
	logo := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for i := range logo.Pix {
		logo.Pix[i] = 255
	}
	var lb bytes.Buffer
	png.Encode(&lb, logo)
	path := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(path, lb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var src bytes.Buffer
	jpeg.Encode(&src, blackPicture(1000, 500), nil)
	s := watermark.Settings{Enabled: true, Kind: watermark.KindImage, Image: path, Size: 10, Opacity: 1, Position: "top-left"}
	out, ext, err := WatermarkFile(src.Bytes(), s)
	if err != nil || ext != ".jpg" {
		t.Fatalf("ext %q err %v", ext, err)
	}
	img, format, err := image.Decode(bytes.NewReader(out))
	if err != nil || format != "jpeg" {
		t.Fatalf("format %q err %v", format, err)
	}
	// 10% of 1000 is a 100×50 mark 15 from the top-left corner.
	if brightPixels(img, image.Rect(25, 25, 105, 55)) < 2000 || brightPixels(img, image.Rect(130, 80, 300, 200)) != 0 {
		t.Fatal("picture mark not at its size and place")
	}
	s.Image = filepath.Join(t.TempDir(), "missing.png")
	if _, _, err := WatermarkFile(src.Bytes(), s); err == nil {
		t.Fatal("a missing picture mark was skipped silently")
	}
}

// Board exports carry the mark: PNG in its pixels, SVG as a group drawn
// last.
func TestBoardExportsWatermark(t *testing.T) {
	scene := whiteboard.NewScene()
	scene.Elements = append(scene.Elements, whiteboard.NewElement(whiteboard.KindRectangle, 0, 0, 600, 300))
	s := watermark.Settings{Enabled: true, Text: "mark"}
	svg, err := BoardSVG(scene, BoardOptions{Watermark: s})
	if err != nil {
		t.Fatal(err)
	}
	if i := strings.Index(svg, `class="freefolio-watermark"`); i < 0 || !strings.HasSuffix(svg, "</g></svg>") {
		t.Fatalf("svg has no trailing mark: %s", svg[max(0, len(svg)-200):])
	}
	plain, err := BoardPNG(scene, BoardOptions{})
	if err != nil {
		t.Fatal(err)
	}
	marked, err := BoardPNG(scene, BoardOptions{Watermark: s})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(plain, marked) {
		t.Fatal("PNG export ignored the mark")
	}
	if _, err := whiteboard.DecodePNGMetadata(marked); err != nil {
		t.Fatalf("marked PNG lost the embedded scene: %v", err)
	}
}
