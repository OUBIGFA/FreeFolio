package model3d

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"github.com/qmuntal/gltf/modeler"
)

const quadOBJ = "# two quads\nv 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nv 2 0 0\nv 2 1 0\nvt 0 0\nf 1/1 2/1 3/1 4/1\nf -5 5 6 3\n"

func TestOBJPreviewKeepsQuadEdges(t *testing.T) {
	if !IsOBJ([]byte(quadOBJ)) || IsOBJ(triangleGLB()) || IsOBJ([]byte("v 1 2 3\n")) {
		t.Fatal("OBJ detection is wrong")
	}
	// Large binary images (JPEG/PNG) frequently contain random "\nv " and "\nf "
	// byte sequences inside compressed scan data; they must never match OBJ/STL.
	fakeJPEG := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10}, []byte("Exif\x00\x00\nv 1 2 3\nf 1 2 3\n")...)
	if IsOBJ(fakeJPEG) || IsSTL(fakeJPEG) {
		t.Fatal("compressed JPEG containing \\nv and \\nf bytes was misclassified as 3D model")
	}
	fakeBinary := []byte("header\x00\nv 1 2 3\nf 1 2 3\n")
	if IsOBJ(fakeBinary) {
		t.Fatal("NUL-containing binary data was misclassified as OBJ")
	}
	m, err := Parse([]byte(quadOBJ))
	if err != nil {
		t.Fatal(err)
	}
	if m.Faces != 4 || len(m.parts) != 1 || len(m.parts[0].edges) != 16 {
		t.Fatalf("faces=%d parts=%d edges=%d", m.Faces, len(m.parts), len(m.parts[0].edges))
	}
	for _, wire := range []bool{false, true} {
		im, err := m.renderCPU(context.Background(), View{Width: 64, Height: 64, Yaw: .4, Pitch: .2, Distance: 3, Wireframe: wire})
		if err != nil {
			t.Fatal(err)
		}
		painted := false
		for i := 3; i < len(im.Pix); i += 4 {
			painted = painted || im.Pix[i] != 0
		}
		if !painted {
			t.Fatalf("wireframe=%v rendered nothing", wire)
		}
	}
	s, err := StatsOBJ(context.Background(), []byte(quadOBJ+"f 1 2 5\n"))
	if err != nil || s != (MeshStats{Vertices: 6, Faces: 3, Quads: 2}) {
		t.Fatalf("stats %+v %v", s, err)
	}
	for _, bad := range []string{"v 0 0 0\nf 1 2\n", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 9\n", "v 0 0 nan\nv 1 0 0\nv 0 1 0\nf 1 2 3\n", "v 0 0 0\nv 0 0 0\nv 0 0 0\nf 1 2 3\n"} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func objCounts(t *testing.T, data []byte) (vertices, faces int) {
	t.Helper()
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "v "):
			vertices++
		case strings.HasPrefix(line, "f "):
			if len(strings.Fields(line)) != 4 {
				t.Fatalf("not a triangle: %q", line)
			}
			faces++
		}
	}
	return
}

func TestTriangleOBJWeldsSeamsAcrossFormats(t *testing.T) {
	ctx := context.Background()
	// Two triangles of one square with the shared edge's vertices split, as
	// UV seams split them in generated GLB files, under a node translation.
	d, err := document(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	p := d.Meshes[0].Primitives[0]
	p.Attributes["POSITION"] = modeler.WritePosition(d, [][3]float32{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 0, 0}, {1, 1, 0}, {0, 1, 0}})
	d.Nodes[0].Translation = [3]float64{5, 0, 0}
	out, err := TriangleOBJ(ctx, encodeTestDocument(t, d))
	if err != nil {
		t.Fatal(err)
	}
	if v, f := objCounts(t, out); v != 4 || f != 2 {
		t.Fatalf("GLB weld: %d vertices %d faces\n%s", v, f, out)
	}
	if !strings.HasPrefix(string(out), "v 5 0 0\n") {
		t.Fatalf("node transform not applied:\n%s", out)
	}

	out, err = TriangleOBJ(ctx, []byte(quadOBJ))
	if err != nil {
		t.Fatal(err)
	}
	if v, f := objCounts(t, out); v != 6 || f != 4 {
		t.Fatalf("OBJ: %d vertices %d faces", v, f)
	}

	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	w, _ := zw.Create("model/model.obj")
	_, _ = w.Write([]byte(quadOBJ))
	w, _ = zw.Create("model/texture.png")
	_, _ = w.Write([]byte("png"))
	_ = zw.Close()
	if out, err = TriangleOBJ(ctx, z.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, f := objCounts(t, out); f != 4 {
		t.Fatalf("zipped OBJ faces %d", f)
	}

	stl := make([]byte, 84+2*50)
	binary.LittleEndian.PutUint32(stl[80:], 2)
	for i, tri := range [][9]float32{{0, 0, 0, 1, 0, 0, 1, 1, 0}, {0, 0, 0, 1, 1, 0, 0, 1, 0}} {
		for j, v := range tri {
			binary.LittleEndian.PutUint32(stl[84+i*50+12+j*4:], math.Float32bits(v))
		}
	}
	if out, err = TriangleOBJ(ctx, stl); err != nil {
		t.Fatal(err)
	}
	if v, f := objCounts(t, out); v != 4 || f != 2 {
		t.Fatalf("binary STL: %d vertices %d faces", v, f)
	}
	ascii := "solid s\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 1 1 0\nendloop\nendfacet\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 1 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid s\n"
	if out, err = TriangleOBJ(ctx, []byte(ascii)); err != nil {
		t.Fatal(err)
	}
	if v, f := objCounts(t, out); v != 4 || f != 2 {
		t.Fatalf("ASCII STL: %d vertices %d faces", v, f)
	}
	for _, bad := range [][]byte{nil, []byte("Kaydara FBX Binary  \x00"), []byte("solid x\nendsolid x\n")} {
		if _, err := TriangleOBJ(ctx, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestRemeshOptionValues(t *testing.T) {
	v, err := RemeshOptions{}.Values()
	if err != nil || v != (RemeshValues{TargetQuads: 50000, EdgeScaling: 1, SharpEdge: 90, SmoothNormal: 0, Adaptivity: 1, Anisotropy: 1}) {
		t.Fatalf("defaults %+v %v", v, err)
	}
	zero := 0.
	v, err = RemeshOptions{TargetQuads: 1000, EdgeScaling: 4, SharpEdge: 30, SmoothNormal: 180, Adaptivity: &zero, Anisotropy: &zero}.Values()
	if err != nil || v.Adaptivity != 0 || v.Anisotropy != 0 || v.TargetQuads != 1000 {
		t.Fatalf("explicit %+v %v", v, err)
	}
	big := 2.
	for _, o := range []RemeshOptions{{TargetQuads: 999}, {EdgeScaling: .5}, {SharpEdge: 181}, {SmoothNormal: -1}, {Adaptivity: &big}, {Anisotropy: &big}} {
		if _, err := o.Values(); err == nil {
			t.Fatalf("accepted %+v", o)
		}
	}
	if !Previewable("a/B.OBJ") || !Previewable("x.glb") || Previewable("x.obj.zip") {
		t.Fatal("Previewable is wrong")
	}
}

// The quad's diagonal passes through the frame center; a polygon wireframe
// leaves it empty, on the GPU session and on the CPU fallback.
func TestOBJWireframeOmitsTriangleDiagonals(t *testing.T) {
	m, err := Parse([]byte("v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf 1 2 3 4\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	view := View{Width: 160, Height: 120, Distance: 3}
	solid, err := s.RenderInto(context.Background(), view, nil)
	if err != nil {
		t.Fatal(err)
	}
	if solid.RGBAAt(80, 60).A == 0 {
		t.Fatal("solid quad not drawn")
	}
	view.Wireframe = true
	wire, err := s.RenderInto(context.Background(), view, nil)
	if err != nil {
		t.Fatal(err)
	}
	if wire.RGBAAt(80, 60).A != 0 {
		t.Fatalf("%s wireframe drew the diagonal", s.Backend())
	}
	cpu, err := m.renderCPU(context.Background(), view)
	if err != nil {
		t.Fatal(err)
	}
	// The software rasterizer's diagonal misses the exact center pixel, so
	// check the area around it; triangle wireframes paint 10 of its pixels.
	for y := 55; y <= 65; y++ {
		for x := 75; x <= 85; x++ {
			if cpu.NRGBAAt(x, y).A != 0 {
				t.Fatal("CPU wireframe drew the diagonal")
			}
		}
	}
}

func TestSTLParseStatsAndPreviewable(t *testing.T) {
	ascii := []byte(`solid cube
facet normal 0 0 1
  outer loop
    vertex 0 0 0
    vertex 1 0 0
    vertex 1 1 0
  endloop
endfacet
facet normal 0 0 1
  outer loop
    vertex 0 0 0
    vertex 1 1 0
    vertex 0 1 0
  endloop
endfacet
endsolid cube
`)
	if !IsSTL(ascii) || !Previewable("mesh.stl") || FormatFromPath("mesh.STL") != "stl" {
		t.Fatal("STL detection failed")
	}
	if err := ValidateAsset("stl", ascii); err != nil {
		t.Fatalf("ValidateAsset STL failed: %v", err)
	}
	m, err := Parse(ascii)
	if err != nil || m.Faces != 2 {
		t.Fatalf("Parse STL: m=%+v err=%v", m, err)
	}
	stats, err := Stats(context.Background(), ascii)
	if err != nil || stats.Faces != 2 || stats.Vertices != 4 || stats.Quads != 0 {
		t.Fatalf("Stats STL: %+v err=%v", stats, err)
	}
	img, err := m.Render(context.Background(), View{Width: 120, Height: 120, Yaw: .45, Pitch: .2, Distance: 2.35})
	if err != nil {
		t.Fatalf("Render STL failed: %v", err)
	}
	nonEmpty := false
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			nonEmpty = true
			break
		}
	}
	if !nonEmpty {
		t.Fatal("rendered STL image was empty")
	}
}
