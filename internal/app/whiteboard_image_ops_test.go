package app

import (
	"bytes"
	"image"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func decodeDims(t *testing.T, raw []byte) (int, int, image.Image) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	b := img.Bounds()
	return b.Dx(), b.Dy(), img
}

func TestOutpaintCanvasAndMaskGeometry(t *testing.T) {
	src := makeTestPNG(100, 80)
	canvas, mask, summary, err := buildOutpaintCanvasAndMask(src, whiteboard.AIParams{
		OutpaintDirection: "horizontal",
		OutpaintRatio:     25,
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Fatal("expected outpaint direction summary")
	}
	cw, ch, _ := decodeDims(t, canvas)
	mw, mh, mImg := decodeDims(t, mask)
	if cw != 150 || ch != 80 || mw != cw || mh != ch {
		t.Fatalf("unexpected outpaint geometry canvas=%dx%d mask=%dx%d", cw, ch, mw, mh)
	}
	_, _, _, borderA := mImg.At(5, 40).RGBA()
	_, _, _, centerA := mImg.At(75, 40).RGBA()
	if borderA != 0 || centerA == 0 {
		t.Fatalf("unexpected mask alpha: border=%d center=%d", borderA, centerA)
	}
}

func TestLocalReframeCropResizeAdjustComposite(t *testing.T) {
	src := makeTestPNG(120, 120)

	cropped, err := runLocalReframe(src, whiteboard.AIParams{AspectRatio: "16:9", ReframeMode: "crop"})
	if err != nil {
		t.Fatal(err)
	}
	w, h, _ := decodeDims(t, cropped)
	if w != 120 || h < 66 || h > 69 {
		t.Fatalf("reframe crop 16:9 got %dx%d", w, h)
	}

	padded, err := runLocalReframe(src, whiteboard.AIParams{AspectRatio: "16:9", ReframeMode: "blur-pad"})
	if err != nil {
		t.Fatal(err)
	}
	pw, ph, _ := decodeDims(t, padded)
	if ph != 120 || pw < 212 || pw > 215 {
		t.Fatalf("reframe blur-pad 16:9 got %dx%d", pw, ph)
	}

	trimmed, err := runLocalCrop(src, whiteboard.AIParams{CropInset: 10})
	if err != nil {
		t.Fatal(err)
	}
	tw, th, _ := decodeDims(t, trimmed)
	if tw != 96 || th != 96 {
		t.Fatalf("crop inset 10%% got %dx%d, want 96x96", tw, th)
	}

	resized, err := runLocalResize(src, whiteboard.AIParams{Size: "240x120", ResizeMode: "cover"})
	if err != nil {
		t.Fatal(err)
	}
	rw, rh, _ := decodeDims(t, resized)
	if rw != 240 || rh != 120 {
		t.Fatalf("resize cover got %dx%d, want 240x120", rw, rh)
	}

	adjusted, err := runLocalAdjust(src, whiteboard.AIParams{FilterPreset: "bw", Brightness: 10, Contrast: 10})
	if err != nil {
		t.Fatal(err)
	}
	_, _, adjImg := decodeDims(t, adjusted)
	r, g, b, _ := adjImg.At(10, 20).RGBA()
	if r != g || g != b {
		t.Fatalf("bw filter expected equal RGB, got %d,%d,%d", r, g, b)
	}

	comp, err := runLocalComposite([][]byte{src, src}, whiteboard.AIParams{CompositeLayout: "horizontal", CompositeGap: 10, CompositeBg: "white"})
	if err != nil {
		t.Fatal(err)
	}
	cw, ch, _ := decodeDims(t, comp)
	if cw != 250 || ch != 120 {
		t.Fatalf("horizontal composite got %dx%d, want 250x120", cw, ch)
	}
}
