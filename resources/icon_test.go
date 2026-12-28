package resources

import (
	"bytes"
	"image/png"
	"testing"
)

func TestApplicationIconPNGs(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64, 128, 256} {
		img, err := png.Decode(bytes.NewReader(IconPNG(size)))
		if err != nil || img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("invalid %d px icon: %v", size, err)
		}
	}
	for _, size := range []int{-1, 0, 17, 257} {
		if IconPNG(size) != nil {
			t.Fatalf("unexpected %d px icon", size)
		}
	}
}
