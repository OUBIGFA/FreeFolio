package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDisplayDecodeKeepsIntrinsicDimensions(t *testing.T) {
	file := filepath.Join(t.TempDir(), "large.png")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 4096, 1024)))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	r := decodeLocalImageDisplay(file)
	if r.Bitmap == nil {
		t.Fatal(r)
	}
	w, h := r.Bitmap.Size()
	if r.Width != 4096 || r.Height != 1024 || w > 3072 || h > 768 {
		t.Fatalf("dimensions %+v bitmap %d/%d", r, w, h)
	}
}
