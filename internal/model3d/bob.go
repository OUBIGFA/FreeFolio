package model3d

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// BobOptions holds persistent modeling, export, path-tracing render and AI
// iteration settings for a Bob 3D whiteboard node. Zero values select defaults;
// pointer booleans preserve explicit false where the default is true.
type BobOptions struct {
	Format        string `json:"format,omitempty"`
	Scene         *bool  `json:"scene,omitempty"`
	RenderMode    string `json:"renderMode,omitempty"`
	RenderSize    string `json:"renderSize,omitempty"`
	SPP           int    `json:"spp,omitempty"`
	Frames        int    `json:"frames,omitempty"`
	FPS           int    `json:"fps,omitempty"`
	MaxSteps      int    `json:"maxSteps,omitempty"`
	VisualReview  *bool  `json:"visualReview,omitempty"`
	IterativeEdit *bool  `json:"iterativeEdit,omitempty"`
	Script        string `json:"script,omitempty"`
	// Report holds the latest evaluation summary for display; excluded from AIHash.
	Report string `json:"report,omitempty"`
}

// BobValues are resolved and validated Bob 3D settings.
type BobValues struct {
	Format        string
	Scene         bool
	RenderMode    string
	RenderWidth   int
	RenderHeight  int
	SPP           int
	Frames        int
	FPS           int
	MaxSteps      int
	VisualReview  bool
	IterativeEdit bool
}

const (
	DefaultBobFormat   = "glb"
	DefaultBobRender   = "png"
	DefaultBobSPP      = 32
	DefaultBobFrames   = 24
	DefaultBobFPS      = 12
	DefaultBobMaxSteps = 6
)

var (
	BobFormats     = []string{"glb", "stl", "obj"}
	BobRenderModes = []string{"png", "gif", "none"}
	BobRenderSizes = []string{"", "800x600", "1024x1024", "1280x720", "1920x1080"}
)

func NewBobOptions() BobOptions {
	return BobOptions{RenderMode: "none", VisualReview: new(bool)}
}

// Values resolves defaults and rejects out-of-range or unsupported Bob controls.
func (opts BobOptions) Values() (BobValues, error) {
	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = DefaultBobFormat
	}
	if !slices.Contains(BobFormats, format) {
		return BobValues{}, fmt.Errorf("bob format must be glb, stl or obj, got %q", opts.Format)
	}
	renderMode := strings.ToLower(strings.TrimSpace(opts.RenderMode))
	if renderMode == "" {
		renderMode = DefaultBobRender
	}
	if !slices.Contains(BobRenderModes, renderMode) {
		return BobValues{}, fmt.Errorf("bob render mode must be png, gif or none, got %q", opts.RenderMode)
	}
	width, height, err := ParseBobSize(opts.RenderSize)
	if err != nil {
		return BobValues{}, err
	}
	spp := opts.SPP
	if spp < 0 || spp > 512 {
		return BobValues{}, fmt.Errorf("bob spp must be between 0 and 512, got %d", spp)
	}
	frames := opts.Frames
	if frames == 0 && renderMode == "gif" {
		frames = DefaultBobFrames
	}
	if renderMode == "gif" && (frames < 2 || frames > 120) {
		return BobValues{}, fmt.Errorf("bob animation frames must be between 2 and 120, got %d", frames)
	}
	if renderMode != "gif" && (frames < 0 || frames > 120) {
		return BobValues{}, fmt.Errorf("bob animation frames must be between 0 and 120, got %d", frames)
	}
	fps := opts.FPS
	if fps == 0 && renderMode == "gif" {
		fps = DefaultBobFPS
	}
	if renderMode == "gif" && (fps < 1 || fps > 60) {
		return BobValues{}, fmt.Errorf("bob animation fps must be between 1 and 60, got %d", fps)
	}
	if renderMode != "gif" && (fps < 0 || fps > 60) {
		return BobValues{}, fmt.Errorf("bob animation fps must be between 0 and 60, got %d", fps)
	}
	maxSteps := opts.MaxSteps
	if maxSteps == 0 {
		maxSteps = DefaultBobMaxSteps
	}
	if maxSteps < 1 || maxSteps > 12 {
		return BobValues{}, fmt.Errorf("bob max steps must be between 1 and 12, got %d", maxSteps)
	}
	scene := true
	if opts.Scene != nil {
		scene = *opts.Scene
	}
	visualReview := true
	if opts.VisualReview != nil {
		visualReview = *opts.VisualReview
	}
	iterativeEdit := true
	if opts.IterativeEdit != nil {
		iterativeEdit = *opts.IterativeEdit
	}
	return BobValues{
		Format:        format,
		Scene:         scene,
		RenderMode:    renderMode,
		RenderWidth:   width,
		RenderHeight:  height,
		SPP:           spp,
		Frames:        frames,
		FPS:           fps,
		MaxSteps:      maxSteps,
		VisualReview:  visualReview,
		IterativeEdit: iterativeEdit,
	}, nil
}

// ParseBobSize parses an optional "WxH" or square "W" render dimension string.
// Empty string yields (0, 0), meaning use the script's render(...) setting.
func ParseBobSize(raw string) (int, int, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return 0, 0, nil
	}
	trimmed = strings.ReplaceAll(trimmed, "×", "x")
	parts := strings.Split(trimmed, "x")
	if len(parts) == 1 {
		side, err := strconv.Atoi(parts[0])
		if err != nil || side < 64 || side > 4096 {
			return 0, 0, fmt.Errorf("bob render size must be between 64 and 4096, got %q", raw)
		}
		return side, side, nil
	}
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("bob render size must be WxH, got %q", raw)
	}
	width, errW := strconv.Atoi(parts[0])
	height, errH := strconv.Atoi(parts[1])
	if errW != nil || errH != nil || width < 64 || width > 4096 || height < 64 || height > 4096 {
		return 0, 0, fmt.Errorf("bob render size dimensions must be between 64 and 4096, got %q", raw)
	}
	return width, height, nil
}

// BobPartReport is one part's geometry check returned by `bob eval --json`.
type BobPartReport struct {
	Faces            int        `json:"faces"`
	Verts            int        `json:"verts,omitempty"`
	Tris             int        `json:"tris,omitempty"`
	Watertight       bool       `json:"watertight"`
	Components       int        `json:"components"`
	Genus            int        `json:"genus"`
	Volume           *float64   `json:"volume,omitempty"`
	SurfaceArea      *float64   `json:"surface_area,omitempty"`
	BBoxMin          [3]float64 `json:"bbox_min"`
	BBoxMax          [3]float64 `json:"bbox_max"`
	Material         string     `json:"material,omitempty"`
	BoundaryEdges    int        `json:"boundary_edges,omitempty"`
	NonManifoldEdges int        `json:"non_manifold_edges,omitempty"`
	OpenAt           []float64  `json:"open_at,omitempty"`
}

// BobEvalReport is the parsed JSON payload returned by `bob eval --json`.
type BobEvalReport struct {
	OK        bool                     `json:"ok"`
	Error     string                   `json:"error,omitempty"`
	ElapsedMS float64                  `json:"elapsed_ms,omitempty"`
	EvalMS    float64                  `json:"eval_ms,omitempty"`
	Parts     map[string]BobPartReport `json:"parts,omitempty"`
	Lights    int                      `json:"lights,omitempty"`
	Warnings  []string                 `json:"warnings,omitempty"`
	Log       []string                 `json:"log,omitempty"`
	Written   []string                 `json:"written,omitempty"`
	Render    string                   `json:"render,omitempty"`
}

// AllWatertight reports whether every evaluated part is closed and watertight.
func (report BobEvalReport) AllWatertight() bool {
	if !report.OK || len(report.Parts) == 0 {
		return false
	}
	for _, part := range report.Parts {
		if !part.Watertight {
			return false
		}
	}
	return true
}

// TotalFaces returns the sum of polygon faces across all parts.
func (report BobEvalReport) TotalFaces() int {
	total := 0
	for _, part := range report.Parts {
		total += part.Faces
	}
	return total
}

// TotalVerts returns the sum of vertices across all parts when available.
func (report BobEvalReport) TotalVerts() int {
	total := 0
	for _, part := range report.Parts {
		total += part.Verts
	}
	return total
}

// NonWatertightParts returns sorted names of parts that failed watertight checks.
func (report BobEvalReport) NonWatertightParts() []string {
	var leaky []string
	for name, part := range report.Parts {
		if !part.Watertight {
			leaky = append(leaky, name)
		}
	}
	slices.Sort(leaky)
	return leaky
}

// BobInspectReport is the structured mesh check parsed from `bob inspect`.
type BobInspectReport struct {
	Raw              string
	Verts            int
	Faces            int
	Watertight       bool
	NonManifoldEdges int
	BoundaryEdges    int
	Genus            int
	Volume           float64
	BBox             string
}
