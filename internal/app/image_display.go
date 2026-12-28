package app

import (
	"bytes"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"image"
	"os"
)

// Display images retain intrinsic geometry while limiting decoded display
// pixels. Cropping, image viewers and exports continue reading the full source.
func decodeLocalImageDisplay(file string) editor.ImageResource {
	if vault.IsWhiteboard(file) {
		return decodeLocalImageSync(file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return decodeLocalImageSync(file)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format == "gif" || max(cfg.Width, cfg.Height) <= 3072 {
		return decodeImageData(data, true)
	}
	bmp, err := ui.DecodeBitmapScaled(data, 3072)
	if err != nil {
		return editor.ImageResource{Problem: editor.ImageUnsupported, Local: true}
	}
	return editor.ImageResource{Bitmap: bmp, Width: cfg.Width, Height: cfg.Height, Local: true}
}
