// Package model3d reads self-contained GLB assets without external file or network access.
package model3d

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"github.com/fogleman/fauxgl"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	_ "golang.org/x/image/webp"
)

const MaxBytes = 256 << 20
const maxVertices = 6000000

// maxFaces bounds preview and conversion triangles, after polygon fan splitting.
const maxFaces = 2000000

// Model holds immutable geometry for background rendering, not the original asset bytes.
type Model struct {
	Faces  int
	parts  []part
	center fauxgl.Vector
	radius float64
}
type part struct {
	positions, normals [][3]float32
	uv                 [][2]float32
	colors             [][4]uint16
	indices            []uint32
	preview            []uint32
	// edges are polygon sides for wireframes; nil draws triangle sides.
	edges      []uint32
	transform  fauxgl.Matrix
	color      fauxgl.Color
	texture    fauxgl.Texture
	textureImg *image.NRGBA
	unlit      bool
}

// Validate checks the container before an attachment is published. Parse additionally
// checks the static geometry supported by the native preview.
func Validate(data []byte) error {
	doc, err := document(data)
	if err != nil {
		return err
	}
	for _, mesh := range doc.Meshes {
		if mesh == nil {
			return errors.New("invalid GLB mesh")
		}
		for _, p := range mesh.Primitives {
			if p == nil {
				return errors.New("invalid GLB primitive")
			}
			// Geometry validation is independent of preview materials and
			// animation support. Never decode large textures just to save a file.
			if _, err := readGeometry(doc, p); err != nil {
				return err
			}
		}
	}
	if len(doc.Meshes) == 0 {
		return errors.New("GLB has no mesh")
	}
	return nil
}
func document(data []byte) (*gltf.Document, error) {
	if len(data) < 20 || len(data) > MaxBytes || string(data[:4]) != "glTF" || binary.LittleEndian.Uint32(data[4:8]) != 2 || int(binary.LittleEndian.Uint32(data[8:12])) != len(data) {
		return nil, errors.New("invalid GLB 2.0 container")
	}
	n := int(binary.LittleEndian.Uint32(data[12:16]))
	if n <= 0 || n > 16<<20 || n%4 != 0 || n > len(data)-20 || string(data[16:20]) != "JSON" {
		return nil, errors.New("invalid GLB JSON chunk")
	}
	var doc gltf.Document
	if err := json.Unmarshal(data[20:20+n], &doc); err != nil {
		return nil, err
	}
	if doc.Asset.Version != "2.0" || len(doc.Buffers) != 1 || doc.Buffers[0] == nil || doc.Buffers[0].URI != "" {
		return nil, errors.New("GLB must contain one embedded buffer")
	}
	bin := 20 + n
	if len(data)-bin < 8 || binary.LittleEndian.Uint32(data[bin+4:bin+8]) != 0x004e4942 {
		return nil, errors.New("missing GLB binary chunk")
	}
	size := int(binary.LittleEndian.Uint32(data[bin : bin+4]))
	if size%4 != 0 || size != len(data)-bin-8 || doc.Buffers[0].ByteLength < 0 || doc.Buffers[0].ByteLength > size || size-doc.Buffers[0].ByteLength > 3 {
		return nil, errors.New("invalid GLB binary length")
	}
	doc.Buffers[0].Data = data[bin+8 : bin+8+doc.Buffers[0].ByteLength]
	for _, im := range doc.Images {
		if im == nil || im.URI != "" && !strings.HasPrefix(im.URI, "data:image/") {
			return nil, errors.New("GLB external images are not allowed")
		}
	}
	total := 0
	for _, a := range doc.Accessors {
		if a == nil || a.Count < 0 || a.Count > maxVertices {
			return nil, errors.New("GLB accessor exceeds preview limits")
		}
		total += a.Count
		if total > 40_000_000 {
			return nil, errors.New("GLB accessor data exceeds preview limits")
		}
	}
	for _, v := range doc.BufferViews {
		if _, err := modeler.ReadBufferView(&doc, v); err != nil {
			return nil, err
		}
	}
	return &doc, nil
}

// Parse uses the glTF accessor implementation for interleaved, normalized and sparse data.
func Parse(data []byte) (*Model, error) {
	return ParseContext(context.Background(), data)
}

// ParseContext accepts the lifetime of the preview window. OBJ text, such as
// a quad remesher's result, is previewed with its polygon edges.
func ParseContext(ctx context.Context, data []byte) (*Model, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if IsOBJ(data) {
		return parseOBJModel(ctx, data)
	}
	if IsSTL(data) {
		return parseSTLModel(ctx, data)
	}
	doc, err := document(data)
	if err != nil {
		return nil, err
	}
	for _, ext := range doc.ExtensionsRequired {
		if ext != "KHR_materials_unlit" {
			return nil, fmt.Errorf("GLB preview does not support required extension %s", ext)
		}
	}
	m := &Model{}
	textures := map[int]fauxgl.Texture{}
	texturePixels := int64(0)
	lo, hi := fauxgl.V(1e30, 1e30, 1e30), fauxgl.V(-1e30, -1e30, -1e30)
	err = walkPrimitives(ctx, doc, func(primitive *gltf.Primitive, tr fauxgl.Matrix) error {
		p, err := readPart(doc, primitive, textures, &texturePixels)
		if err != nil {
			return err
		}
		p.transform = tr
		m.Faces += len(p.indices) / 3
		if m.Faces > maxFaces {
			return errors.New("GLB exceeds two million preview faces")
		}
		for i, pos := range p.positions {
			if i%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			v := tr.MulPosition(vector(pos))
			if !finite(v.X) || !finite(v.Y) || !finite(v.Z) {
				return errors.New("non-finite GLB position")
			}
			lo = lo.Min(v)
			hi = hi.Max(v)
		}
		m.parts = append(m.parts, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if m.Faces == 0 {
		return nil, errors.New("GLB has no triangle geometry")
	}
	m.center = lo.Add(hi).MulScalar(.5)
	m.radius = hi.Sub(lo).Length() / 2
	if !finite(m.radius) || m.radius <= 0 {
		return nil, errors.New("GLB has empty bounds")
	}
	return m, nil
}

// walkPrimitives visits the default scene's mesh primitives with their world
// transforms. Preview parsing and geometry export share the same node rules.
func walkPrimitives(ctx context.Context, doc *gltf.Document, visit func(*gltf.Primitive, fauxgl.Matrix) error) error {
	if len(doc.Nodes) > 10000 {
		return errors.New("too many GLB nodes")
	}
	active := map[int]bool{}
	visits := 0
	var walk func(int, fauxgl.Matrix) error
	walk = func(id int, parent fauxgl.Matrix) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if id < 0 || id >= len(doc.Nodes) || doc.Nodes[id] == nil || active[id] || visits > 10000 || len(active) > 256 {
			return errors.New("invalid GLB node hierarchy")
		}
		visits++
		active[id] = true
		defer delete(active, id)
		n := doc.Nodes[id]
		tr := parent.Mul(nodeMatrix(n))
		if n.Skin != nil {
			return errors.New("skinned GLB preview is not supported")
		}
		if n.Mesh != nil {
			if *n.Mesh < 0 || *n.Mesh >= len(doc.Meshes) || doc.Meshes[*n.Mesh] == nil {
				return errors.New("invalid GLB mesh")
			}
			for _, primitive := range doc.Meshes[*n.Mesh].Primitives {
				if err := visit(primitive, tr); err != nil {
					return err
				}
			}
		}
		for _, child := range n.Children {
			if err := walk(child, tr); err != nil {
				return err
			}
		}
		return nil
	}
	roots := []int{}
	if len(doc.Scenes) > 0 {
		scene := 0
		if doc.Scene != nil {
			scene = *doc.Scene
		}
		if scene < 0 || scene >= len(doc.Scenes) || doc.Scenes[scene] == nil {
			return errors.New("invalid GLB scene")
		}
		roots = doc.Scenes[scene].Nodes
	} else {
		children := map[int]bool{}
		for _, n := range doc.Nodes {
			if n == nil {
				return errors.New("invalid GLB node")
			}
			for _, c := range n.Children {
				children[c] = true
			}
		}
		for i := range doc.Nodes {
			if !children[i] {
				roots = append(roots, i)
			}
		}
	}
	for _, id := range roots {
		if err := walk(id, fauxgl.Identity()); err != nil {
			return err
		}
	}
	return nil
}

func finite(f float64) bool             { return !math.IsNaN(f) && !math.IsInf(f, 0) }
func vector(v [3]float32) fauxgl.Vector { return fauxgl.V(float64(v[0]), float64(v[1]), float64(v[2])) }
func accessor(d *gltf.Document, id int) (*gltf.Accessor, error) {
	if id < 0 || id >= len(d.Accessors) {
		return nil, errors.New("invalid GLB accessor")
	}
	return d.Accessors[id], nil
}
func readGeometry(d *gltf.Document, p *gltf.Primitive) (part, error) {
	out := part{color: fauxgl.Color{R: .72, G: .75, B: .79, A: 1}}
	id, ok := p.Attributes["POSITION"]
	if !ok {
		return out, errors.New("GLB mesh has no positions")
	}
	a, err := accessor(d, id)
	if err != nil {
		return out, err
	}
	out.positions, err = modeler.ReadPosition(d, a, nil)
	if err != nil {
		return out, err
	}
	for _, v := range out.positions {
		if !finite(float64(v[0])) || !finite(float64(v[1])) || !finite(float64(v[2])) {
			return out, errors.New("non-finite GLB position")
		}
	}
	if p.Indices != nil {
		a, err = accessor(d, *p.Indices)
		if err != nil {
			return out, err
		}
		out.indices, err = modeler.ReadIndices(d, a, nil)
		if err != nil {
			return out, err
		}
	} else {
		out.indices = make([]uint32, len(out.positions))
		for i := range out.indices {
			out.indices[i] = uint32(i)
		}
	}
	if p.Mode == gltf.PrimitiveTriangles && len(out.indices)%3 != 0 {
		return out, errors.New("incomplete GLB triangles")
	}
	for _, i := range out.indices {
		if int(i) >= len(out.positions) {
			return out, errors.New("GLB index outside vertices")
		}
	}
	return out, nil
}
func readPart(d *gltf.Document, p *gltf.Primitive, textures map[int]fauxgl.Texture, texturePixels *int64) (part, error) {
	if p == nil || p.Mode != gltf.PrimitiveTriangles || len(p.Targets) > 0 {
		return part{}, errors.New("GLB preview requires static triangle primitives")
	}
	out, err := readGeometry(d, p)
	if err != nil {
		return out, err
	}
	var a *gltf.Accessor
	if id, ok := p.Attributes["NORMAL"]; ok {
		a, err = accessor(d, id)
		if err != nil {
			return out, err
		}
		out.normals, err = modeler.ReadNormal(d, a, nil)
		if err != nil || len(out.normals) != len(out.positions) {
			return out, errors.New("invalid GLB normals")
		}
		for _, v := range out.normals {
			if !finite(float64(v[0])) || !finite(float64(v[1])) || !finite(float64(v[2])) {
				return out, errors.New("non-finite GLB normal")
			}
		}
	}
	if id, ok := p.Attributes["TEXCOORD_0"]; ok {
		a, err = accessor(d, id)
		if err != nil {
			return out, err
		}
		out.uv, err = modeler.ReadTextureCoord(d, a, nil)
		if err != nil || len(out.uv) != len(out.positions) {
			return out, errors.New("invalid GLB texture coordinates")
		}
		for _, v := range out.uv {
			if !finite(float64(v[0])) || !finite(float64(v[1])) {
				return out, errors.New("non-finite GLB texture coordinate")
			}
		}
	}
	if id, ok := p.Attributes["COLOR_0"]; ok {
		a, err = accessor(d, id)
		if err != nil {
			return out, err
		}
		out.colors, err = modeler.ReadColor64(d, a, nil)
		if err != nil || len(out.colors) != len(out.positions) {
			return out, errors.New("invalid GLB vertex colors")
		}
	}
	if p.Material != nil {
		if *p.Material < 0 || *p.Material >= len(d.Materials) || d.Materials[*p.Material] == nil {
			return out, errors.New("invalid GLB material")
		}
		_, out.unlit = d.Materials[*p.Material].Extensions["KHR_materials_unlit"]
		if mat := d.Materials[*p.Material].PBRMetallicRoughness; mat != nil {
			c := mat.BaseColorFactorOrDefault()
			for _, v := range c {
				if !finite(v) || v < 0 || v > 1 {
					return out, errors.New("invalid GLB base color")
				}
			}
			out.color = fauxgl.Color{R: c[0], G: c[1], B: c[2], A: c[3]}
			if mat.BaseColorTexture != nil {
				if mat.BaseColorTexture.TexCoord != 0 {
					return out, errors.New("GLB preview supports TEXCOORD_0")
				}
				id := mat.BaseColorTexture.Index
				out.texture = textures[id]
				if out.texture == nil {
					out.texture, err = readTexture(d, id, texturePixels)
					if err != nil {
						return out, err
					}
					textures[id] = out.texture
				}
				if imgTex, ok := out.texture.(*fauxgl.ImageTexture); ok && imgTex.Image != nil {
					out.textureImg = toNRGBA(imgTex.Image)
				}
			}
		}
	}
	return out, nil
}
func readTexture(d *gltf.Document, id int, texturePixels *int64) (fauxgl.Texture, error) {
	if id < 0 || id >= len(d.Textures) || d.Textures[id] == nil || d.Textures[id].Source == nil {
		return nil, errors.New("invalid GLB texture")
	}
	src := *d.Textures[id].Source
	if src < 0 || src >= len(d.Images) {
		return nil, errors.New("invalid GLB texture image")
	}
	im := d.Images[src]
	var data []byte
	var err error
	if im.BufferView != nil {
		v := *im.BufferView
		if v < 0 || v >= len(d.BufferViews) {
			return nil, errors.New("invalid GLB image buffer")
		}
		data, err = modeler.ReadBufferView(d, d.BufferViews[v])
	} else {
		header, b64, ok := strings.Cut(im.URI, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return nil, errors.New("invalid embedded GLB image")
		}
		data, err = base64.StdEncoding.DecodeString(b64)
	}
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	if cfg.Width <= 0 || cfg.Height <= 0 || pixels > 64<<20 || *texturePixels > 64<<20-pixels {
		return nil, errors.New("GLB textures exceed 64 megapixels")
	}
	*texturePixels += pixels
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return fauxgl.NewImageTexture(picture), nil
}
func nodeMatrix(n *gltf.Node) fauxgl.Matrix {
	// The decoder fills an omitted matrix with identity, even when TRS is set.
	if n.Matrix != [16]float64{} && n.Matrix != gltf.DefaultMatrix {
		v := n.Matrix
		return fauxgl.Matrix{X00: v[0], X01: v[4], X02: v[8], X03: v[12], X10: v[1], X11: v[5], X12: v[9], X13: v[13], X20: v[2], X21: v[6], X22: v[10], X23: v[14], X30: v[3], X31: v[7], X32: v[11], X33: v[15]}
	}
	q := n.RotationOrDefault()
	x, y, z, w := q[0], q[1], q[2], q[3]
	r := fauxgl.Matrix{X00: 1 - 2*y*y - 2*z*z, X01: 2*x*y - 2*z*w, X02: 2*x*z + 2*y*w, X10: 2*x*y + 2*z*w, X11: 1 - 2*x*x - 2*z*z, X12: 2*y*z - 2*x*w, X20: 2*x*z - 2*y*w, X21: 2*y*z + 2*x*w, X22: 1 - 2*x*x - 2*y*y, X33: 1}
	s := n.ScaleOrDefault()
	t := n.Translation
	return fauxgl.Translate(fauxgl.V(t[0], t[1], t[2])).Mul(r).Mul(fauxgl.Scale(fauxgl.V(s[0], s[1], s[2])))
}
