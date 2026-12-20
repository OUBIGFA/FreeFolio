package localresource

import (
	"context"
	"os"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestF3DReal(t *testing.T) {
	root := os.Getenv("FREEFOLIO_F3D_TEST_ROOT")
	if root == "" {
		t.Skip("set FREEFOLIO_F3D_TEST_ROOT to verify the upstream F3D package")
	}
	data := []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nv 0 0 1\nf 1 3 2\nf 1 2 4\nf 1 4 3\nf 2 3 4\n")
	model, err := model3d.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var session F3DSession
	defer session.Close()
	for _, options := range []model3d.StudioOptions{{Axis: true, Grid: true, AO: true, Tone: true}, {Raytrace: true, Samples: 2, Denoise: true}, {Points: true, Depth: true}} {
		view := model3d.View{Width: 256, Height: 192, Distance: 3, Pitch: .3, Yaw: .3, Shading: model3d.Clay, Edges: true, Studio: options}
		frame, err := session.Render(context.Background(), root, model, data, view)
		if err != nil {
			t.Fatalf("%+v: %v", options, err)
		}
		if frame.Bounds().Dx() != 256 || frame.Bounds().Dy() != 192 {
			t.Fatal(frame.Bounds())
		}
	}
}
