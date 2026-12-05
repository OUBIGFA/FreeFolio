package model3d

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"slices"
	"testing"

	"github.com/fogleman/fauxgl"
)

func TestPreviewPreservesFullGeometryAndMaterial(t *testing.T) {
	m := denseModel(128)
	p := &m.parts[0]
	p.unlit = true
	p.color = fauxgl.Color{R: .5, G: 1, B: 1, A: 1}
	texture := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			texture.SetNRGBA(x, y, color.NRGBA{255, 255, 0, 255})
		}
	}
	p.texture = fauxgl.NewImageTexture(texture)
	for range p.positions {
		p.uv = append(p.uv, [2]float32{.5, .5})
		p.colors = append(p.colors, [4]uint16{65535, 32768, 65535, 65535})
	}
	indices := slices.Clone(p.indices)
	view := View{Width: 160, Height: 120, Distance: 3, Yaw: .45, Pitch: .2}
	before, err := m.Render(context.Background(), view)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := m.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if preview.Faces != m.Faces || !slices.Equal(indices, m.parts[0].indices) || m.parts[0].preview != nil {
		t.Fatal("preview preparation changed original geometry")
	}
	if count := len(preview.parts[0].preview) / 3; count == 0 || count > 14000 {
		t.Fatalf("dense smooth geometry did not produce a bounded LOD: %d faces", count)
	}
	after, err := preview.Render(context.Background(), view)
	if err != nil || !bytes.Equal(before.Pix, after.Pix) {
		t.Fatalf("settled full-detail frame changed: %v", err)
	}
	view.Interactive = true
	fast, err := preview.Render(context.Background(), view)
	if err != nil {
		t.Fatal(err)
	}
	c := fast.NRGBAAt(80, 60)
	if c.R < 126 || c.R > 129 || c.G < 126 || c.G > 129 || c.B != 0 || c.A < 254 {
		t.Fatalf("interactive LOD lost texture, vertex color or unlit material: %+v", c)
	}
	// At this size a subpixel silhouette difference is acceptable; dropped
	// triangles or an empty preview would change a large part of the mask.
	different := 0
	for i := 3; i < len(before.Pix); i += 4 {
		if (before.Pix[i] != 0) != (fast.Pix[i] != 0) {
			different++
		}
	}
	if different > 160 {
		t.Fatalf("interactive silhouette changed at %d pixels", different)
	}
}

func TestPreviewCancellationAndSmallMesh(t *testing.T) {
	m := denseModel(4)
	preview, err := m.Preview(context.Background())
	if err != nil || preview != m {
		t.Fatalf("small mesh should not allocate a simplified copy: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := denseModel(128).Preview(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled preparation returned %v", err)
	}
}
