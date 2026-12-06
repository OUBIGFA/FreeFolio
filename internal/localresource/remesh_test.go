package localresource

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestRemeshRuntimeArgsAndOutput(t *testing.T) {
	if rt, ok := RemeshRuntime(); ok {
		if !strings.HasPrefix(rt.URL, "https://github.com/huxingyi/autoremesher/releases/download/1.2.0/") || len(rt.SHA) != 64 || rt.Size <= 0 || rt.member == "" {
			t.Fatalf("invalid remesher metadata: %+v", rt)
		}
	}
	zero := 0.
	v, err := model3d.RemeshOptions{TargetQuads: 3000, EdgeScaling: 1.5, SharpEdge: 45, SmoothNormal: 30, Adaptivity: &zero}.Values()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--input", "input.obj", "--output", "output.obj", "--target-quads", "3000", "--edge-scaling", "1.5", "--sharp-edge", "45", "--smooth-normal", "30", "--adaptivity", "0", "--anisotropy", "1"}
	if got := remeshArgs(v); !slices.Equal(got, want) {
		t.Fatalf("args %q", got)
	}

	var seen []int
	killed := false
	failure, tail := scanRemeshOutput(strings.NewReader("0% done. Computing voxel size\r\n37% done. Solving frame field\nwarning\nError: Failed to load input.obj\n"), func(p int) { seen = append(seen, p) }, func() { killed = true })
	if !slices.Equal(seen, []int{0, 37}) || !killed || failure != "Failed to load input.obj" || !strings.Contains(tail, "warning") {
		t.Fatalf("progress=%v killed=%v failure=%q tail=%q", seen, killed, failure, tail)
	}
	if _, err := Remesh(context.Background(), t.TempDir(), []byte("not a mesh"), model3d.RemeshOptions{}, nil); err == nil {
		t.Fatal("accepted non-OBJ input")
	}
	if _, err := Remesh(context.Background(), t.TempDir(), []byte("v 0 0 0\nf 1 1 1\n"), model3d.RemeshOptions{TargetQuads: 5}, nil); err == nil {
		t.Fatal("accepted out-of-range options")
	}
}

// FREEFOLIO_REMESH_TEST_ROOT names a resource folder that holds the pinned
// AutoRemesher release, so the real program runs without a download.
func TestRemeshRunsPinnedRelease(t *testing.T) {
	root := os.Getenv("FREEFOLIO_REMESH_TEST_ROOT")
	rt, ok := RemeshRuntime()
	if root == "" || !ok || !Present(root, rt) {
		t.Skip("set FREEFOLIO_REMESH_TEST_ROOT to a folder with the AutoRemesher release")
	}
	root, _ = filepath.Abs(root)
	// A bumpy torus: a closed surface with curvature, like a generated model.
	var b strings.Builder
	const nu, nv = 96, 40
	for i := range nu {
		for j := range nv {
			u, w := 6.2831853*float64(i)/nu, 6.2831853*float64(j)/nv
			x, y, z := torusPoint(u, w)
			fmt.Fprintf(&b, "v %g %g %g\n", x, y, z)
		}
	}
	for i := range nu {
		for j := range nv {
			a, c := i*nv+j+1, (i+1)%nu*nv+j+1
			d, e := (i+1)%nu*nv+(j+1)%nv+1, i*nv+(j+1)%nv+1
			fmt.Fprintf(&b, "f %d %d %d\nf %d %d %d\n", a, c, d, a, d, e)
		}
	}
	var progress []int
	res, err := Remesh(context.Background(), root, []byte(b.String()), model3d.RemeshOptions{TargetQuads: 2000}, func(p int) { progress = append(progress, p) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Stats.Faces == 0 || res.Stats.Quads*10 < res.Stats.Faces*9 || len(progress) == 0 {
		t.Fatalf("stats %+v progress %v", res.Stats, progress)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Remesh(ctx, root, []byte(b.String()), model3d.RemeshOptions{}, nil); err == nil {
		t.Fatal("cancelled remesh succeeded")
	}
}

func torusPoint(u, w float64) (x, y, z float64) {
	r := .35 * (1 + .15*math.Sin(5*u)*math.Cos(3*w))
	return (1 + r*math.Cos(w)) * math.Cos(u), (1 + r*math.Cos(w)) * math.Sin(u), r * math.Sin(w)
}
