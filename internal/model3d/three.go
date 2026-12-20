package model3d

import (
	"errors"
	"strings"
)

const ThreeExample = `const geometry = new THREE.TorusKnotGeometry(1, 0.3, 160, 16)
const material = new THREE.MeshStandardMaterial({ color: 0x367aba, roughness: 0.35, metalness: 0.5 })
scene.add(new THREE.Mesh(geometry, material))`

type ThreeOptions struct {
	Script     string  `json:"script,omitempty"`
	Format     string  `json:"format,omitempty"`
	Scale      float64 `json:"scale,omitempty"`
	MaxSteps   int     `json:"maxSteps,omitempty"`
	StartFresh bool    `json:"startFresh,omitempty"`
}

func (options ThreeOptions) Values() (ThreeOptions, error) {
	options.Format = strings.ToLower(strings.TrimSpace(options.Format))
	if options.Format == "" {
		options.Format = "glb"
	}
	switch options.Format {
	case "glb", "obj", "stl":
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
	}
	if options.MaxSteps < 1 || options.MaxSteps > 12 {
		return options, errors.New("Three.js: expected 1 to 12 modeling attempts")
	}
	return options, nil
}
