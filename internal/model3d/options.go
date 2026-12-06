package model3d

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
