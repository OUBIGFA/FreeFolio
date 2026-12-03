package localresource

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
)

func svgGraph(image string, options ComfyOptions) (map[string]any, error) {
	if len(options.Native) > 2 {
		return nil, errors.New("unsupported SVG parameters")
	}
	length, temperature := 30000, 0.0
	for k, v := range options.Native {
		n := 0.0
		switch x := v.(type) {
		case int:
			n = float64(x)
		case float64:
			n = x
		default:
			return nil, errors.New("invalid SVG parameter type")
		}
		switch k {
		case "svg.max_length":
			if n < 1 || n > 32768 || float64(int(n)) != n {
				return nil, errors.New("SVG token limit must be 1 to 32768")
			}
			length = int(n)
		case "svg.temperature":
			if n < 0 || n > 2 {
				return nil, errors.New("SVG temperature must be 0 to 2")
			}
			temperature = n
		default:
			return nil, errors.New("unsupported SVG parameter")
		}
	}
	seed := randomComfySeed()
	if options.Seed != nil {
		if *options.Seed < 0 {
			return nil, errors.New("invalid SVG seed")
		}
		seed = uint64(*options.Seed)
	}
	return map[string]any{
		"image": mediaNode("LoadImage", map[string]any{"image": image}),
		"model": mediaNode("UnlimitedSVGLoader", map[string]any{"model_name": "unlimited_svg.safetensors"}),
		"svg":   mediaNode("FreeFolioUnlimitedSVG", map[string]any{"image": mediaRef("image", 0), "mask": mediaRef("image", 1), "clip": mediaRef("model", 0), "max_length": length, "temperature": temperature, "seed": seed}),
		"save":  mediaNode("SaveSVGNode", map[string]any{"svg": mediaRef("svg", 0), "filename_prefix": "freefolio/svg"}),
	}, nil
}
func (m *ComfyManager) GenerateSVG(ctx context.Context, cfg ComfyConfig, input []byte, options ComfyOptions) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("SVG generation requires an input image")
	}
	if _, err := svgGraph("input.png", options); err != nil {
		return nil, err
	}
	base, err := m.EnsureRunning(ctx, cfg)
	if err != nil {
		return nil, err
	}
	caps, _, err := m.ensureCaps(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if cfg.ResourceDir != "" && !PackPresent(cfg.ResourceDir, svgPack) {
		return nil, errors.New("download Unlimited-SVG in Optional resources first")
	}
	for _, kind := range []string{"LoadImage", "UnlimitedSVGLoader", "FreeFolioUnlimitedSVG", "SaveSVGNode"} {
		if !caps.NodeTypes[kind] {
			return nil, errors.New("ComfyUI is missing SVG node: " + kind)
		}
	}
	name, _, _, err := m.encodeAndUploadPNG(ctx, base, input)
	if err != nil {
		return nil, err
	}
	graph, err := svgGraph(name, options)
	if err != nil {
		return nil, err
	}
	files, err := m.runFilesWorkflow(ctx, base, graph)
	if err != nil {
		return nil, err
	}
	if len(files) != 1 || strings.ToLower(path.Ext(files[0].Filename)) != ".svg" {
		return nil, errors.New("expected one generated SVG")
	}
	if err = svgasset.Validate(files[0].Data); err != nil {
		return nil, err
	}
	return files[0].Data, nil
}
