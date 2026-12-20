package model3d

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// TriangleGLB is built locally so validation and preview tests need no model download.
func triangleGLB() []byte {
	js := []byte(`{"asset":{"version":"2.0"},"buffers":[{"byteLength":36}],"bufferViews":[{"buffer":0,"byteLength":36}],"accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],"nodes":[{"mesh":0}],"scenes":[{"nodes":[0]}],"scene":0}`)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	b := new(bytes.Buffer)
	for _, v := range []uint32{0x46546c67, 2, uint32(28 + len(js) + 36), uint32(len(js)), 0x4e4f534a} {
		_ = binary.Write(b, binary.LittleEndian, v)
	}
	b.Write(js)
	_ = binary.Write(b, binary.LittleEndian, uint32(36))
	_ = binary.Write(b, binary.LittleEndian, uint32(0x004e4942))
	for _, f := range []float32{-1, -1, 0, 1, -1, 0, 0, 1, 0} {
		_ = binary.Write(b, binary.LittleEndian, math.Float32bits(f))
	}
	return b.Bytes()
}

func encodeTestDocument(t *testing.T, d *gltf.Document) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gltf.NewEncoder(&b).Encode(d); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGLBEmbeddedTextureColorAndTransform(t *testing.T) {
	d, err := document(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	p := d.Meshes[0].Primitives[0]
	p.Attributes["TEXCOORD_0"] = modeler.WriteTextureCoord(d, [][2]float32{{.1, .1}, {.9, .1}, {.5, .9}})
	p.Attributes["COLOR_0"] = modeler.WriteColor(d, [][4]uint8{{255, 128, 255, 255}, {255, 128, 255, 255}, {255, 128, 255, 255}})
	im := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			im.SetNRGBA(x, y, color.NRGBA{255, 255, 0, 255})
		}
	}
	var pngBytes bytes.Buffer
	if err = png.Encode(&pngBytes, im); err != nil {
		t.Fatal(err)
	}
	src, err := modeler.WriteImage(d, "texture", "image/png", &pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	d.Textures = []*gltf.Texture{{Source: &src}}
	mat := 0
	p.Material = &mat
	factor := [4]float64{.5, 1, 1, 1}
	d.Materials = []*gltf.Material{{PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorFactor: &factor, BaseColorTexture: &gltf.TextureInfo{Index: 0}}}}
	d.Nodes[0].Translation = [3]float64{10, 20, 30}
	data := encodeTestDocument(t, d)
	if err = Validate(data); err != nil {
		t.Fatal(err)
	}
	m, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.center.X != 10 || m.center.Y != 20 || m.center.Z != 30 {
		t.Fatalf("node translation lost: %+v", m.center)
	}
	out, err := m.Render(context.Background(), View{Width: 100, Height: 100, Distance: 3})
	if err != nil {
		t.Fatal(err)
	}
	c := out.NRGBAAt(50, 50)
	if c.R < 50 || c.G < 50 || c.B > 4 || math.Abs(float64(c.R)-float64(c.G)) > 3 {
		t.Fatalf("material/vertex/texture colors not multiplied: %+v", c)
	}
	d.Images[0].URI = "https://example.com/texture.png"
	if err = Validate(encodeTestDocument(t, d)); err == nil {
		t.Fatal("external texture accepted")
	}
}

func TestGLBNonFiniteAndInvalidReferences(t *testing.T) {
	d, err := document(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint32(d.Buffers[0].Data[:4], math.Float32bits(float32(math.NaN())))
	if err = Validate(encodeTestDocument(t, d)); err == nil {
		t.Fatal("nonfinite geometry accepted")
	}
	d, err = document(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	d.Nodes[0].Children = []int{0}
	if _, err = Parse(encodeTestDocument(t, d)); err == nil {
		t.Fatal("cyclic scene accepted")
	}
	d, err = document(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	idx := modeler.WriteIndices(d, []uint16{0, 1, 9})
	d.Meshes[0].Primitives[0].Indices = &idx
	if err = Validate(encodeTestDocument(t, d)); err == nil {
		t.Fatal("invalid geometry indices accepted")
	}
}

func Test3DAssetArchivesAndFormats(t *testing.T) {
	archive := func(name string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		content := []byte("content")
		if name == "3D/3dmodel.model" {
			content = []byte("<model><resources></resources><build></build></model>")
		}
		f.Write(content)
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, tc := range []struct {
		format string
		data   []byte
		valid  bool
	}{{"obj", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"), true}, {"obj", archive("model/model.obj"), true}, {"usdz", archive("model.usdc"), true}, {"3mf", archive("3D/3dmodel.model"), true}, {"3mf", archive("other.xml"), false}, {"obj", archive("../outside.obj"), false}, {"usdz", archive("preview.png"), false}, {"fbx", []byte("; FBX 7.4.0 project file"), true}, {"fbx", []byte("<html>error</html>"), false}, {"stl", []byte("solid mesh\nfacet normal 0 0 1\nendsolid mesh"), true}, {"step", []byte("ISO-10303-21;DATA;ENDSEC;END-ISO-10303-21;"), true}, {"step", []byte("error"), false}, {"glb", triangleGLB(), true}} {
		if err := ValidateAsset(tc.format, tc.data); (err == nil) != tc.valid {
			t.Errorf("%s valid=%t: %v", tc.format, tc.valid, err)
		}
	}
}

func TestGLBPreviewAndValidation(t *testing.T) {
	data := triangleGLB()
	m, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.Faces != 1 {
		t.Fatalf("faces %d", m.Faces)
	}
	im, err := m.Render(context.Background(), View{Width: 160, Height: 120, Distance: 3})
	if err != nil {
		t.Fatal(err)
	}
	if im.NRGBAAt(80, 60).A == 0 {
		t.Fatal("triangle was not rendered")
	}
	rotated, err := m.Render(context.Background(), View{Width: 160, Height: 120, Distance: 3, Yaw: 1})
	if err != nil || bytes.Equal(im.Pix, rotated.Pix) {
		t.Fatalf("rotation did not change preview: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = m.Render(ctx, View{Width: 160, Height: 120, Distance: 3}); err == nil {
		t.Fatal("canceled render succeeded")
	}
	for _, bad := range [][]byte{nil, data[:20], append(bytes.Clone(data), 0), bytes.ReplaceAll(data, []byte(`"count":3`), []byte(`"count":9`))} {
		if _, err := Parse(bad); err == nil {
			t.Fatal("invalid GLB accepted")
		}
	}
}
