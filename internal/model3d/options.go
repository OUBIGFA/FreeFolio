package model3d

import "fmt"

// Options are stored with a 3D node. Cloud and local controls have separate names
// so switching providers never sends an unsupported parameter silently.
type Options struct {
	Input         string    `json:"input,omitempty"`
	Views         [8]string `json:"views,omitempty"`
	GenerateType  string    `json:"generateType,omitempty"`
	FaceCount     int       `json:"faceCount,omitempty"`
	StrictFaces   bool      `json:"strictFaces,omitempty"`
	Style         string    `json:"style,omitempty"`
	PBR           bool      `json:"pbr,omitempty"`
	Seamless      bool      `json:"seamless,omitempty"`
	TextureSize   string    `json:"textureSize,omitempty"`
	TextureFormat string    `json:"textureFormat,omitempty"`
	BakeLighting  bool      `json:"bakeLighting,omitempty"`
	AO            float64   `json:"ao,omitempty"`
	ResultFormat  string    `json:"resultFormat,omitempty"`
	Resolution    int       `json:"resolution,omitempty"`
	Octree        int       `json:"octree,omitempty"`
	Chunks        int       `json:"chunks,omitempty"`
	Threshold     *float64  `json:"threshold,omitempty"`
	Algorithm     string    `json:"algorithm,omitempty"`
	// TRELLIS.2 and Pixal3D: upsampled voxel grid, baked PBR map size, mesh
	// face budget, and whether the texture stage runs at all.
	VoxelResolution int  `json:"voxelResolution,omitempty"`
	BakeSize        int  `json:"bakeSize,omitempty"`
	TargetFaces     int  `json:"targetFaces,omitempty"`
	ShapeOnly       bool `json:"shapeOnly,omitempty"`
}

// TRELLIS.2/Pixal3D defaults follow ComfyUI's official template: a 1536 voxel
// cascade, 4096 PBR maps and a 700,000-face mesh.
const (
	DefaultVoxelResolution = 1536
	DefaultBakeSize        = 4096
	DefaultTargetFaces     = 700000
)

// Task persists a submitted cloud job for explicit retry without billing twice.
// Hash binds it to the original inputs; keys and signed download URLs are excluded.
type Task struct {
	Credential string `json:"credential,omitempty"`
	ID         string `json:"id"`
	Hash       string `json:"hash"`
	Connection string `json:"connection"`
	Model      string `json:"model"`
	Created    int64  `json:"created"`
}

// RemeshOptions are the AutoRemesher 1.2.0 command-line controls, stored with
// a quad remeshing node. Zero values select the program's defaults; pointers
// keep an explicit zero where the default is not zero.
type RemeshOptions struct {
	TargetQuads  int      `json:"targetQuads,omitempty"`
	EdgeScaling  float64  `json:"edgeScaling,omitempty"`
	SharpEdge    float64  `json:"sharpEdge,omitempty"`
	SmoothNormal float64  `json:"smoothNormal,omitempty"`
	Adaptivity   *float64 `json:"adaptivity,omitempty"`
	Anisotropy   *float64 `json:"anisotropy,omitempty"`
}

// RemeshValues are resolved AutoRemesher settings.
type RemeshValues struct {
	TargetQuads                                                  int
	EdgeScaling, SharpEdge, SmoothNormal, Adaptivity, Anisotropy float64
}

// RemeshRange is one control's accepted range and default, from the
// program's command-line help and the bounds of its own settings panel.
type RemeshRange struct{ Min, Max, Default float64 }

var (
	RemeshTargetQuads  = RemeshRange{1000, 1000000, 50000}
	RemeshEdgeScaling  = RemeshRange{1, 4, 1}
	RemeshSharpEdge    = RemeshRange{30, 180, 90}
	RemeshSmoothNormal = RemeshRange{0, 180, 0}
	RemeshAdaptivity   = RemeshRange{0, 1, 1}
	RemeshAnisotropy   = RemeshRange{0, 1, 1}
)

// Values resolves defaults and rejects values outside the program's ranges,
// which it would otherwise accept and clamp or misuse silently.
func (o RemeshOptions) Values() (RemeshValues, error) {
	pick := func(v float64, r RemeshRange) float64 {
		if v == 0 {
			return r.Default
		}
		return v
	}
	ptr := func(v *float64, r RemeshRange) float64 {
		if v == nil {
			return r.Default
		}
		return *v
	}
	v := RemeshValues{
		TargetQuads:  int(pick(float64(o.TargetQuads), RemeshTargetQuads)),
		EdgeScaling:  pick(o.EdgeScaling, RemeshEdgeScaling),
		SharpEdge:    pick(o.SharpEdge, RemeshSharpEdge),
		SmoothNormal: o.SmoothNormal,
		Adaptivity:   ptr(o.Adaptivity, RemeshAdaptivity),
		Anisotropy:   ptr(o.Anisotropy, RemeshAnisotropy),
	}
	for _, c := range []struct {
		name  string
		value float64
		r     RemeshRange
	}{
		{"target quads", float64(v.TargetQuads), RemeshTargetQuads},
		{"edge scaling", v.EdgeScaling, RemeshEdgeScaling},
		{"sharp edge", v.SharpEdge, RemeshSharpEdge},
		{"smooth normal", v.SmoothNormal, RemeshSmoothNormal},
		{"adaptivity", v.Adaptivity, RemeshAdaptivity},
		{"anisotropy", v.Anisotropy, RemeshAnisotropy},
	} {
		if !finite(c.value) || c.value < c.r.Min || c.value > c.r.Max {
			return RemeshValues{}, fmt.Errorf("remesh %s must be between %g and %g", c.name, c.r.Min, c.r.Max)
		}
	}
	return v, nil
}
