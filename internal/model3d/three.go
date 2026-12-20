package model3d

import (
	"errors"
	"strings"
)

const ThreeExample = `const geometry = new THREE.TorusKnotGeometry(1, 0.3, 160, 16)
const material = new THREE.MeshStandardMaterial({ color: 0x367aba, roughness: 0.35, metalness: 0.5 })
scene.add(new THREE.Mesh(geometry, material))`

type ThreeOptions struct {
	Script       string  `json:"script,omitempty"`
	Format       string  `json:"format,omitempty"`
	Scale        float64 `json:"scale,omitempty"`
	MaxSteps     int     `json:"maxSteps,omitempty"`
	StartFresh   bool    `json:"startFresh,omitempty"`
	Engine       string  `json:"engine,omitempty"`
	Critique     *bool   `json:"critique,omitempty"`
	CAD          string  `json:"cad,omitempty"`
	Drawing      string  `json:"drawing,omitempty"`
	View         string  `json:"view,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Dialect      string  `json:"dialect,omitempty"`
	Profile      string  `json:"profile,omitempty"`
	Pivot        string  `json:"pivot,omitempty"`
	Size         int     `json:"size,omitempty"`
	Smooth       int     `json:"smooth,omitempty"`
	Tolerance    float64 `json:"tolerance,omitempty"`
	Scene        *bool   `json:"scene,omitempty"`
	Strict       *bool   `json:"strict,omitempty"`
	LastOnly     bool    `json:"lastOnly,omitempty"`
	Relaxed      bool    `json:"relaxed,omitempty"`
	Disjoint     bool    `json:"disjoint,omitempty"`
	RawBox       bool    `json:"rawBox,omitempty"`
	VisualReview bool    `json:"visualReview,omitempty"`
}

func (options ThreeOptions) Values() (ThreeOptions, error) {
	if options.Engine == "" {
		options.Engine = "threejs"
	}
	options.Format = strings.ToLower(strings.TrimSpace(options.Format))
	if options.Format == "" {
		options.Format = "glb"
	}
	switch options.Format {
	case "glb", "obj", "stl":
	case "3mf", "step":
		if options.Engine != "sculta" {
			return options, errors.New("Three.js: expected GLB, OBJ or STL")
		}
	default:
		return options, errors.New("Three.js: expected GLB, OBJ or STL")
	}
	if options.Scale == 0 {
		options.Scale = 1
	}
	if options.Scale < 0.01 || options.Scale > 100 {
		return options, errors.New("Three.js: scale must be between 0.01 and 100")
	}
	if options.MaxSteps == 0 {
		options.MaxSteps = 3
		if options.Engine == "sculta" {
			options.MaxSteps = 6
		}
	}
	if options.MaxSteps < 1 || options.MaxSteps > 12 {
		return options, errors.New("Three.js: expected 1 to 12 modeling attempts")
	}
	if options.Engine != "threejs" && options.Engine != "sculta" {
		return options, errors.New("3D: expected Three.js or Sculta")
	}
	if options.Engine == "threejs" {
		return options, nil
	}
	s := ScultaOptions{CAD: options.CAD, Drawing: options.Drawing, View: options.View, Unit: options.Unit, Dialect: options.Dialect, Profile: options.Profile, Pivot: options.Pivot, Size: options.Size, Smooth: options.Smooth, LastOnly: options.LastOnly, Relaxed: options.Relaxed, Disjoint: options.Disjoint, RawBox: options.RawBox, Tolerance: options.Tolerance, MaxSteps: options.MaxSteps, VisualReview: options.VisualReview, StartFresh: options.StartFresh, Critique: options.Critique}
	if options.Strict != nil {
		s.Strict = *options.Strict
	}
	if options.Scene != nil {
		s.Scene = *options.Scene
	}
	if _, err := s.Values(); err != nil {
		return options, err
	}
	return options, nil
}
