package model3d

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type OpenClareOptions struct {
	Preset    string  `json:"preset,omitempty"`
	Output    string  `json:"output,omitempty"`
	Target    int     `json:"target,omitempty"`
	Symmetry  string  `json:"symmetry,omitempty"`
	UV        string  `json:"uv,omitempty"`
	SizeRange bool    `json:"sizeRange,omitempty"`
	Largest   float64 `json:"largest,omitempty"`
	Smallest  float64 `json:"smallest,omitempty"`
	Settings  string  `json:"settings,omitempty"`
	Guides    string  `json:"guides,omitempty"`
}

var openClareSetting = regexp.MustCompile(`^[a-z][a-z_0-9]*[ \t]*=[ \t]*[-a-zA-Z0-9.+_]+$`)

func (options OpenClareOptions) Values() (OpenClareOptions, error) {
	if options.Target == 0 {
		options.Target = 3000
	}
	if options.Preset == "" {
		options.Preset = "organic"
	}
	if options.Output == "" {
		options.Output = "quads"
	}
	if options.Target < 1 || options.Target > 1000000 {
		return options, errors.New("openclare: expected 1 to 1000000 faces")
	}
	switch options.Preset {
	case "organic", "animation", "hard-surface":
	default:
		return options, errors.New("openclare: invalid preset")
	}
	switch options.Output {
	case "quads", "triangles", "ngons":
	default:
		return options, errors.New("openclare: invalid output")
	}
	switch options.Symmetry {
	case "", "x", "y", "z":
	default:
		return options, errors.New("openclare: invalid symmetry")
	}
	switch options.UV {
	case "", "grid", "atlas":
	default:
		return options, errors.New("openclare: invalid UV layer")
	}
	if options.SizeRange && (!(options.Smallest > 0) || !(options.Largest >= options.Smallest)) {
		return options, errors.New("openclare: expected 0 < smallest <= largest")
	}
	if len(options.Guides) > 16<<20 {
		return options, errors.New("openclare: guides exceed 16 MiB")
	}
	if len(options.Settings) > 8192 {
		return options, errors.New("openclare: settings too long")
	}
	for raw := range strings.SplitSeq(options.Settings, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		key, _, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "quads", "largest_quad", "smallest_quad", "method", "faces", "symmetry":
			return options, fmt.Errorf("openclare: duplicate setting %s", key)
		}
		if !openClareSetting.MatchString(line) {
			return options, fmt.Errorf("openclare: invalid setting %q", line)
		}
	}
	return options, nil
}

func (options OpenClareOptions) Config() string {
	var cfg strings.Builder
	if options.SizeRange {
		fmt.Fprintf(&cfg, "largest_quad = %g\nsmallest_quad = %g\n", options.Largest, options.Smallest)
	} else {
		fmt.Fprintf(&cfg, "quads = %d\n", options.Target)
	}
	if options.Symmetry != "" {
		fmt.Fprintf(&cfg, "symmetry = %s\n", options.Symmetry)
	}
	switch options.Output {
	case "triangles":
		cfg.WriteString("method = triangles\n")
	case "ngons":
		cfg.WriteString("faces = ngons\n")
	}
	cfg.WriteString(strings.TrimSpace(options.Settings))
	return cfg.String()
}
