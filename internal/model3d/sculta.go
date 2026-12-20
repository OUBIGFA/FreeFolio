package model3d

import (
	"errors"
	"slices"
)

// ScultaOptions configures script evaluation, geometry export, and drawing output.
type ScultaOptions struct {
	Script       string  `json:"script,omitempty"`
	Format       string  `json:"format,omitempty"`
	CAD          string  `json:"cad,omitempty"`
	Drawing      string  `json:"drawing,omitempty"`
	View         string  `json:"view,omitempty"`
	Size         int     `json:"size,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Dialect      string  `json:"dialect,omitempty"`
	Profile      string  `json:"profile,omitempty"`
	Pivot        string  `json:"pivot,omitempty"`
	Smooth       int     `json:"smooth,omitempty"`
	LastOnly     bool    `json:"lastOnly,omitempty"`
	Relaxed      bool    `json:"relaxed,omitempty"`
	Disjoint     bool    `json:"disjoint,omitempty"`
	RawBox       bool    `json:"rawBox,omitempty"`
	Tolerance    float64 `json:"tolerance,omitempty"`
	MaxSteps     int     `json:"maxSteps,omitempty"`
	VisualReview bool    `json:"visualReview,omitempty"`
	StartFresh   bool    `json:"startFresh,omitempty"`
	Strict       *bool   `json:"strict,omitempty"`
	Scene        *bool   `json:"scene,omitempty"`
	Critique     *bool   `json:"critique,omitempty"`
}

func (v ScultaOptions) StrictEnabled() bool {
	if v.Strict != nil {
		return *v.Strict
	}
	return !v.Relaxed
}

func (v ScultaOptions) SceneEnabled() bool {
	if v.Scene != nil {
		return *v.Scene
	}
	return !v.LastOnly
}

func (v ScultaOptions) CritiqueEnabled() bool {
	return v.Critique == nil || *v.Critique
}

var (
	ScultaFormats  = []string{"glb", "obj", "stl"}
	ScultaCAD      = []string{"none", "step", "3mf", "both"}
	ScultaDrawings = []string{"none", "png", "svg", "both"}
	ScultaViews    = []string{"quad", "front", "back", "right", "left", "top", "iso"}
	ScultaUnits    = []string{"m", "cm", "mm", "um", "in", "ft"}
	ScultaDialects = []string{"pipe", "compact"}
	ScultaProfiles = []string{"general", "mechanical", "print"}
	ScultaPivots   = []string{"origin", "center", "base"}
)

func (v ScultaOptions) Values() (ScultaOptions, error) {
	for _, field := range []struct {
		value   *string
		choices []string
	}{
		{&v.Format, ScultaFormats}, {&v.CAD, ScultaCAD}, {&v.Drawing, ScultaDrawings}, {&v.View, ScultaViews},
		{&v.Unit, ScultaUnits}, {&v.Dialect, ScultaDialects}, {&v.Profile, ScultaProfiles}, {&v.Pivot, ScultaPivots},
	} {
		if *field.value == "" {
			*field.value = field.choices[0]
		}
		if !slices.Contains(field.choices, *field.value) {
			return v, errors.New("Sculta: invalid option: " + *field.value)
		}
	}
	if v.Size == 0 {
		v.Size = 512
	}
	if v.MaxSteps == 0 {
		v.MaxSteps = 6
	}
	if v.Critique == nil {
		enabled := true
		v.Critique = &enabled
	}
	if v.MaxSteps < 1 || v.MaxSteps > 12 || v.Size < 64 || v.Size > 4096 || v.Smooth < 0 || v.Smooth > 180 || v.Tolerance < 0 || v.Tolerance > 1000 {
		return v, errors.New("Sculta: invalid iterations, image size, smoothing angle or contact tolerance")
	}
	return v, nil
}
