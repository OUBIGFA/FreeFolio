package model3d

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/fogleman/fauxgl"
	"github.com/qmuntal/gltf"
)

// IsOBJ reports text that declares OBJ vertices and faces. Binary formats
// (including GLB, ZIP and compressed images containing arbitrary bytes) are
// rejected before scanning for text directives.
func IsOBJ(data []byte) bool {
	if len(data) == 0 || len(data) > MaxBytes || bytes.HasPrefix(data, []byte("glTF")) || bytes.HasPrefix(data, []byte("PK")) {
		return false
	}
	if hasBinaryImageMagic(data) || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	return (bytes.HasPrefix(data, []byte("v ")) || bytes.Contains(data, []byte("\nv "))) &&
		(bytes.HasPrefix(data, []byte("f ")) || bytes.Contains(data, []byte("\nf ")))
}

// IsSTL reports whether data is a binary or ASCII STL mesh.
func IsSTL(data []byte) bool {
	if len(data) == 0 || len(data) > MaxBytes || bytes.HasPrefix(data, []byte("glTF")) || bytes.HasPrefix(data, []byte("PK")) {
		return false
	}
	if hasBinaryImageMagic(data) {
		return false
	}
	if len(data) >= 84 {
		count := uint64(binary.LittleEndian.Uint32(data[80:84]))
		if count > 0 && count*50+84 == uint64(len(data)) {
			return true
		}
	}
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	return bytes.HasPrefix(bytes.TrimSpace(head), []byte("solid")) && bytes.Contains(data, []byte("facet normal"))
}

// hasBinaryImageMagic rejects common raster image headers so compressed image
// streams are never misclassified as Wavefront OBJ or STL meshes.
func hasBinaryImageMagic(data []byte) bool {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return true // JPEG
	case len(data) >= 8 && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return true // PNG
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return true // GIF
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return true // WebP
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return true // BMP
	}
	return false
}

// polyMesh keeps polygons flat: sizes[i] corners of face i follow the
// previous faces' corners, which keeps two million faces compact.
type polyMesh struct {
	uv        [][2]float32
	cornerUV  []uint32
	positions [][3]float32
	corners   []uint32
	sizes     []uint32
}

func parseOBJ(ctx context.Context, data []byte) (*polyMesh, error) {
	if !IsOBJ(data) {
		return nil, errors.New("invalid OBJ model")
	}
	m := &polyMesh{}
	triangles := 0
	// Indices are resolved after reading so forward references, which some
	// exporters write, are checked against the final vertex count.
	var raw []int64
	for line := 0; len(data) > 0; line++ {
		if line%65536 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var text []byte
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			text, data = data[:i], data[i+1:]
		} else {
			text, data = data, nil
		}
		fields := bytes.Fields(text)
		if len(fields) == 0 {
			continue
		}
		switch string(fields[0]) {
		case "v":
			if len(fields) < 4 {
				return nil, errors.New("invalid OBJ vertex")
			}
			var p [3]float32
			for i := range p {
				f, err := strconv.ParseFloat(string(fields[i+1]), 32)
				if err != nil || !finite(f) {
					return nil, errors.New("invalid OBJ vertex")
				}
				p[i] = float32(f)
			}
			if len(m.positions) >= maxVertices {
				return nil, errors.New("OBJ exceeds vertex limit")
			}
			m.positions = append(m.positions, p)
		case "vt":
			if len(fields) < 3 || len(m.uv) >= maxFaces*3 {
				continue
			}
			var coord [2]float32
			for axis := range coord {
				value, err := strconv.ParseFloat(string(fields[axis+1]), 32)
				if err != nil || !finite(value) {
					return nil, errors.New("invalid OBJ texture coordinate")
				}
				coord[axis] = float32(value)
			}
			m.uv = append(m.uv, coord)
		case "f":
			n := len(fields) - 1
			if n < 3 {
				return nil, errors.New("invalid OBJ face")
			}
			triangles += n - 2
			if triangles > maxFaces {
				return nil, errors.New("OBJ exceeds two million triangles")
			}
			for _, field := range fields[1:] {
				ref, attrs, _ := bytes.Cut(field, []byte("/"))
				if len(m.uv) > 0 && len(raw) == len(m.cornerUV) {
					tex, _, _ := bytes.Cut(attrs, []byte("/"))
					if index, err := strconv.Atoi(string(tex)); err == nil {
						if index < 0 {
							index += len(m.uv) + 1
						}
						if index > 0 && index <= len(m.uv) {
							m.cornerUV = append(m.cornerUV, uint32(index-1))
						}
					}
				}
				i, err := strconv.ParseInt(string(ref), 10, 64)
				if err != nil || i == 0 {
					return nil, errors.New("invalid OBJ face index")
				}
				if i < 0 {
					// Relative indices count back from the vertices read so far.
					i += int64(len(m.positions))
				} else {
					i--
				}
				raw = append(raw, i)
			}
			m.sizes = append(m.sizes, uint32(n))
		}
	}
	if len(m.sizes) == 0 {
		return nil, errors.New("OBJ has no faces")
	}
	m.corners = make([]uint32, len(raw))
	for i, v := range raw {
		if v < 0 || v >= int64(len(m.positions)) {
			return nil, errors.New("OBJ index outside vertices")
		}
		m.corners[i] = uint32(v)
	}
	return m, nil
}

// triangles fans each polygon from its first corner, which keeps quads and
// the convex polygons remeshers emit intact.
func (m *polyMesh) triangles() []uint32 {
	out := make([]uint32, 0, 3*(len(m.corners)-2*len(m.sizes)))
	at := 0
	for _, n := range m.sizes {
		f := m.corners[at : at+int(n)]
		for i := 1; i+1 < len(f); i++ {
			out = append(out, f[0], f[i], f[i+1])
		}
		at += int(n)
	}
	return out
}

// edges lists every polygon side once per face, so wireframes show quads
// instead of the triangles used to shade them.
func (m *polyMesh) edges() []uint32 {
	out := make([]uint32, 0, 2*len(m.corners))
	at := 0
	for _, n := range m.sizes {
		f := m.corners[at : at+int(n)]
		for i := range f {
			out = append(out, f[i], f[(i+1)%len(f)])
		}
		at += int(n)
	}
	return out
}

func parseOBJModel(ctx context.Context, data []byte) (*Model, error) {
	mesh, err := parseOBJ(ctx, data)
	if err != nil {
		return nil, err
	}
	var coords [][2]float32
	if len(mesh.cornerUV) == len(mesh.corners) {
		positions := make([][3]float32, len(mesh.corners))
		coords = make([][2]float32, len(mesh.corners))
		for index, vertex := range mesh.corners {
			positions[index] = mesh.positions[vertex]
			coords[index] = mesh.uv[mesh.cornerUV[index]]
			mesh.corners[index] = uint32(index)
		}
		mesh.positions = positions
	}
	p := part{uv: coords, positions: mesh.positions, indices: mesh.triangles(), edges: mesh.edges(), transform: fauxgl.Identity(), color: fauxgl.Color{R: .72, G: .75, B: .79, A: 1}}
	lo, hi := fauxgl.V(1e30, 1e30, 1e30), fauxgl.V(-1e30, -1e30, -1e30)
	for _, pos := range p.positions {
		v := vector(pos)
		lo, hi = lo.Min(v), hi.Max(v)
	}
	m := &Model{Faces: len(p.indices) / 3, parts: []part{p}, center: lo.Add(hi).MulScalar(.5), radius: hi.Sub(lo).Length() / 2}
	if !finite(m.radius) || m.radius <= 0 {
		return nil, errors.New("OBJ has empty bounds")
	}
	return m, nil
}

func parseSTLModel(ctx context.Context, data []byte) (*Model, error) {
	if len(data) == 0 || len(data) > MaxBytes {
		return nil, errors.New("STL is empty or too large")
	}
	w := newWelder()
	if err := w.addSTL(ctx, data); err != nil {
		return nil, err
	}
	if len(w.triangles) == 0 {
		return nil, errors.New("STL has no triangle geometry")
	}
	p := part{positions: w.positions, indices: w.triangles, transform: fauxgl.Identity(), color: fauxgl.Color{R: .72, G: .75, B: .79, A: 1}}
	lo, hi := fauxgl.V(1e30, 1e30, 1e30), fauxgl.V(-1e30, -1e30, -1e30)
	for _, pos := range p.positions {
		v := vector(pos)
		lo, hi = lo.Min(v), hi.Max(v)
	}
	m := &Model{Faces: len(p.indices) / 3, parts: []part{p}, center: lo.Add(hi).MulScalar(.5), radius: hi.Sub(lo).Length() / 2}
	if !finite(m.radius) || m.radius <= 0 {
		return nil, errors.New("STL has empty bounds")
	}
	return m, nil
}

// MeshStats counts an OBJ's polygons for result summaries.
type MeshStats struct {
	Vertices, Faces, Quads int
}

// StatsOBJ validates an OBJ and counts its vertices, faces and quads.
func StatsOBJ(ctx context.Context, data []byte) (MeshStats, error) {
	mesh, err := parseOBJ(ctx, data)
	if err != nil {
		return MeshStats{}, err
	}
	s := MeshStats{Vertices: len(mesh.positions), Faces: len(mesh.sizes)}
	for _, n := range mesh.sizes {
		if n == 4 {
			s.Quads++
		}
	}
	return s, nil
}

// Stats counts vertices, faces and quads for any previewable 3D model.
func Stats(ctx context.Context, data []byte) (MeshStats, error) {
	if IsOBJ(data) {
		return StatsOBJ(ctx, data)
	}
	m, err := ParseContext(ctx, data)
	if err != nil {
		return MeshStats{}, err
	}
	verts := 0
	for _, p := range m.parts {
		verts += len(p.positions)
	}
	return MeshStats{Vertices: verts, Faces: m.Faces}, nil
}

// FormatFromPath maps a supported external 3D model filename to its format key.
func FormatFromPath(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".glb":
		return "glb"
	case ".obj":
		return "obj"
	case ".stl":
		return "stl"
	}
	return ""
}

// TriangleOBJ converts a GLB, OBJ, zipped OBJ or STL model into one welded
// triangle mesh in world space. Vertices that share a position are merged:
// generated GLB files split vertices along UV seams, and remeshers would
// otherwise treat every UV chart as a separate surface. Materials, UVs and
// normals are dropped because remeshing replaces the topology they follow.
func TriangleOBJ(ctx context.Context, data []byte) ([]byte, error) {
	mesh, err := weldTriangles(ctx, data)
	if err != nil {
		return nil, err
	}
	return mesh.obj(), nil
}

func TriangleBuffers(ctx context.Context, data []byte) ([]byte, error) {
	mesh, err := weldTriangles(ctx, data)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, 8+len(mesh.positions)*12+len(mesh.triangles)*4)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(mesh.positions)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(mesh.triangles)/3))
	for _, point := range mesh.positions {
		for _, coord := range point {
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(coord))
		}
	}
	for _, index := range mesh.triangles {
		out = binary.LittleEndian.AppendUint32(out, index)
	}
	return out, nil
}

func weldTriangles(ctx context.Context, data []byte) (*welder, error) {
	if len(data) == 0 || len(data) > MaxBytes {
		return nil, errors.New("3D model is empty or too large")
	}
	w := newWelder()
	var err error
	switch {
	case bytes.HasPrefix(data, []byte("glTF")):
		err = w.addGLB(ctx, data)
	case bytes.HasPrefix(data, []byte("PK")):
		var obj []byte
		if obj, err = zippedOBJ(data); err == nil {
			err = w.addOBJ(ctx, obj)
		}
	case IsOBJ(data):
		err = w.addOBJ(ctx, data)
	default:
		err = w.addSTL(ctx, data)
	}
	if err != nil {
		return nil, err
	}
	if len(w.triangles) == 0 {
		return nil, errors.New("3D model has no triangle geometry")
	}
	return w, nil
}

type welder struct {
	ids       map[[3]float32]uint32
	positions [][3]float32
	triangles []uint32
}

func newWelder() *welder { return &welder{ids: map[[3]float32]uint32{}} }

func (w *welder) vertex(p [3]float32) (uint32, error) {
	for _, v := range p {
		if !finite(float64(v)) {
			return 0, errors.New("non-finite 3D position")
		}
	}
	// -0 and +0 are the same point; float keys would otherwise differ.
	for i := range p {
		if p[i] == 0 {
			p[i] = 0
		}
	}
	if id, ok := w.ids[p]; ok {
		return id, nil
	}
	if len(w.positions) >= maxVertices {
		return 0, errors.New("3D model exceeds vertex limit")
	}
	id := uint32(len(w.positions))
	w.ids[p] = id
	w.positions = append(w.positions, p)
	return id, nil
}

// triangle drops faces that welding collapsed to a line or a point.
func (w *welder) triangle(a, b, c [3]float32) error {
	if len(w.triangles)/3 >= maxFaces {
		return errors.New("3D model exceeds two million triangles")
	}
	ia, err := w.vertex(a)
	if err != nil {
		return err
	}
	ib, err := w.vertex(b)
	if err != nil {
		return err
	}
	ic, err := w.vertex(c)
	if err != nil {
		return err
	}
	if ia != ib && ib != ic && ia != ic {
		w.triangles = append(w.triangles, ia, ib, ic)
	}
	return nil
}

func (w *welder) addGLB(ctx context.Context, data []byte) error {
	doc, err := document(data)
	if err != nil {
		return err
	}
	for _, ext := range doc.ExtensionsRequired {
		if ext == "KHR_draco_mesh_compression" || ext == "EXT_meshopt_compression" {
			return errors.New("compressed GLB geometry is not supported")
		}
	}
	return walkPrimitives(ctx, doc, func(primitive *gltf.Primitive, tr fauxgl.Matrix) error {
		// Points and lines carry no surface to remesh.
		if primitive == nil || primitive.Mode != gltf.PrimitiveTriangles {
			return nil
		}
		p, err := readGeometry(doc, primitive)
		if err != nil {
			return err
		}
		world := make([][3]float32, len(p.positions))
		for i, pos := range p.positions {
			v := tr.MulPosition(vector(pos))
			world[i] = [3]float32{float32(v.X), float32(v.Y), float32(v.Z)}
		}
		for i := 0; i+2 < len(p.indices); i += 3 {
			if i%(3*65536) == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if err := w.triangle(world[p.indices[i]], world[p.indices[i+1]], world[p.indices[i+2]]); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *welder) addOBJ(ctx context.Context, data []byte) error {
	mesh, err := parseOBJ(ctx, data)
	if err != nil {
		return err
	}
	t := mesh.triangles()
	for i := 0; i < len(t); i += 3 {
		if err := w.triangle(mesh.positions[t[i]], mesh.positions[t[i+1]], mesh.positions[t[i+2]]); err != nil {
			return err
		}
	}
	return nil
}

func (w *welder) addSTL(ctx context.Context, data []byte) error {
	if len(data) >= 84 && uint64(binary.LittleEndian.Uint32(data[80:84]))*50+84 == uint64(len(data)) {
		for at := 84; at+50 <= len(data); at += 50 {
			if (at-84)%(50*65536) == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			var v [3][3]float32
			for i := range v {
				for j := range v[i] {
					v[i][j] = math.Float32frombits(binary.LittleEndian.Uint32(data[at+12+i*12+j*4:]))
				}
			}
			if err := w.triangle(v[0], v[1], v[2]); err != nil {
				return err
			}
		}
		return nil
	}
	text := bytes.TrimSpace(data)
	if !bytes.HasPrefix(text, []byte("solid")) || !bytes.Contains(text, []byte("facet normal")) {
		return errors.New("unsupported 3D format; use GLB, OBJ or STL")
	}
	var corner [3][3]float32
	n := 0
	for _, line := range strings.Split(string(text), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 4 && fields[0] == "vertex":
			if n == 3 {
				return errors.New("invalid STL facet")
			}
			for j := range 3 {
				f, err := strconv.ParseFloat(fields[j+1], 32)
				if err != nil {
					return errors.New("invalid STL vertex")
				}
				corner[n][j] = float32(f)
			}
			n++
		case len(fields) > 0 && fields[0] == "endfacet":
			if n != 3 {
				return errors.New("invalid STL facet")
			}
			if err := w.triangle(corner[0], corner[1], corner[2]); err != nil {
				return err
			}
			n = 0
		}
	}
	return ctx.Err()
}

func (w *welder) obj() []byte {
	out := make([]byte, 0, len(w.positions)*36+len(w.triangles)*8)
	for _, p := range w.positions {
		out = append(out, 'v')
		for _, v := range p {
			out = append(out, ' ')
			out = strconv.AppendFloat(out, float64(v), 'g', -1, 32)
		}
		out = append(out, '\n')
	}
	for i := 0; i < len(w.triangles); i += 3 {
		out = append(out, 'f')
		for _, v := range w.triangles[i : i+3] {
			out = append(out, ' ')
			out = strconv.AppendUint(out, uint64(v)+1, 10)
		}
		out = append(out, '\n')
	}
	return out
}

// zippedOBJ reads the single OBJ of a material archive, such as the one a
// cloud service returns with its textures. The checks match ValidateAsset.
func zippedOBJ(data []byte) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var found *zip.File
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || path.Clean(f.Name) != strings.TrimSuffix(f.Name, "/") || strings.ContainsAny(f.Name, "\\:") || !f.Mode().IsRegular() && !f.FileInfo().IsDir() {
			return nil, errors.New("unsafe 3D archive path")
		}
		if strings.EqualFold(path.Ext(f.Name), ".obj") {
			if found != nil {
				return nil, errors.New("3D archive contains more than one OBJ")
			}
			found = f
		}
	}
	if found == nil {
		return nil, errors.New("3D archive contains no OBJ")
	}
	if found.UncompressedSize64 > MaxBytes {
		return nil, errors.New("3D archive exceeds limits")
	}
	r, err := found.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	obj, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(obj) > MaxBytes {
		return nil, errors.New("3D archive exceeds limits")
	}
	return obj, nil
}

// Previewable reports files the native 3D preview can open by name.
func Previewable(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".glb" || ext == ".obj" || ext == ".stl"
}
