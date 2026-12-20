package localresource

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestOpenClareReal(t *testing.T) {
	root := os.Getenv("FREEFOLIO_OPENCLARE_TEST_ROOT")
	if root == "" {
		t.Skip("set FREEFOLIO_OPENCLARE_TEST_ROOT for openclare and Deno")
	}
	ctx := context.Background()
	mesh := []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nv 0 0 1\nf 1 3 2\nf 1 2 4\nf 1 4 3\nf 2 3 4\n")
	for _, options := range []model3d.OpenClareOptions{
		{Target: 300, Guides: `{"density":[0,0.5,1,0.5],"groups":[1,1,2,2],"edges":[0,1]}`, UV: "grid", Settings: "adaptivity = 0.5"},
		{Output: "triangles", Target: 300, Preset: "animation"},
		{Output: "ngons", Preset: "hard-surface", Target: 300, UV: "atlas"},
		{SizeRange: true, Smallest: 0.04, Largest: 0.12},
	} {
		stages := 0
		result, err := OpenClare(ctx, root, mesh, options, func(string) { stages++ })
		if err != nil {
			t.Fatalf("%+v: %v", options, err)
		}
		if stages == 0 && options.Output != "ngons" || result.Stats.Faces < 1 || options.Output == "triangles" && result.Stats.Quads != 0 || options.Output == "" && result.Stats.Quads == 0 || (options.UV != "") != bytes.Contains(result.Data, []byte("vt ")) {
			t.Fatalf("unexpected mesh: %+v stages=%d", result.Stats, stages)
		}
		t.Logf("%s: %+v stages=%d", options.Output, result.Stats, stages)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err := OpenClare(ctx, root, mesh, model3d.OpenClareOptions{}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}
