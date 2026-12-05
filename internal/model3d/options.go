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
}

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
