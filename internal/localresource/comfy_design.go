package localresource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// DesignRequest keeps layer count separate from independent generation batches.
type DesignRequest struct {
	Model, Prompt, Size, AspectRatio string
	Images                           [][]byte
	Count, Layers, Resolution        int
	Options                          ComfyOptions
}

// GenerateDesign executes native ComfyUI graphs without a prompt rewriting
// service. The single save node preserves the backend's layer order and alpha.
func (m *ComfyManager) GenerateDesign(ctx context.Context, cfg ComfyConfig, req DesignRequest) ([][]byte, error) {
	pack, ok := ComfyPack(req.Model)
	if !ok || len(DesignNodes(req.Model)) == 0 {
		return nil, errors.New("unknown local design model")
	}
	layered := pack.Kind != "ming-design"
	if layered && len(req.Images) != 1 {
		return nil, errors.New("layer decomposition requires one input image")
	}
	if !layered && len(req.Images) > 1 {
		return nil, errors.New("Ming image editing accepts one reference image")
	}
	if req.Layers == 0 {
		req.Layers = 3
	}
	if layered && (req.Layers < 1 || req.Layers > 16) {
		return nil, errors.New("layer count must be between 1 and 16")
	}
	if req.Count < 0 || req.Count > 4 {
		return nil, errors.New("image count must be between 1 and 4")
	}
	count := max(1, req.Count)
	if layered {
		count = req.Layers
	}
	prompt := strings.TrimSpace(req.Prompt)
	if !layered && prompt == "" {
		return nil, errors.New("prompt is required")
	}
	if pack.Kind == "ming-layer" {
		var err error
		prompt, err = mingLayerPrompt(prompt, req.Layers)
		if err != nil {
			return nil, err
		}
	}
	if pack.Kind != "qwen-layer" && req.Options.negative("") != "" {
		return nil, errors.New("Ming does not support a negative prompt")
	}
	steps, cfgValue := 12, 1.0
	if pack.Kind == "ming-layer" {
		cfgValue = 2
	}
	if pack.Kind == "qwen-layer" {
		steps, cfgValue = 20, 2.5
	}
	seed, steps, cfgValue, err := req.Options.sampling(randomComfySeed(), steps, cfgValue)
	if err != nil {
		return nil, err
	}
	w, h, err := designGeometry(req.Size, req.AspectRatio)
	if err != nil {
		return nil, err
	}
	if len(req.Images) > 0 {
		if len(req.Images[0]) > maxInput {
			return nil, errors.New("input image exceeds 64 MiB")
		}
		ic, _, err := image.DecodeConfig(bytes.NewReader(req.Images[0]))
		if err != nil {
			return nil, err
		}
		if ic.Width < 1 || ic.Height < 1 || int64(ic.Width)*int64(ic.Height) > 64*1024*1024 {
			return nil, errors.New("input image dimensions exceed the supported limit")
		}
		resolution := req.Resolution
		if resolution == 0 {
			resolution = 1024
			if pack.Kind == "qwen-layer" {
				resolution = 640
			}
		}
		if layered && resolution != 512 && resolution != 1024 && (pack.Kind != "qwen-layer" || resolution != 640) {
			return nil, errors.New("unsupported layer working resolution")
		}
		if layered || (req.Size == "" || req.Size == "auto") && req.AspectRatio == "" {
			scale := float64(resolution) / float64(max(ic.Width, ic.Height))
			w = max(16, int(math.Round(float64(ic.Width)*scale/16))*16)
			h = max(16, int(math.Round(float64(ic.Height)*scale/16))*16)
		}
	}
	caps, _, err := m.ensureCaps(ctx, cfg)
	if err != nil {
		return nil, err
	}
	for _, node := range DesignNodes(req.Model) {
		if !caps.NodeTypes[node] {
			return nil, fmt.Errorf("ComfyUI is missing %s; update the engine", node)
		}
	}
	// Resolve exact catalog filenames, never substitute a similarly named model.
	files := append(append([]PackFile{}, pack.Files...), pack.Dependencies...)
	names := make([]string, len(files))
	for i, f := range files {
		parts := strings.Split(f.RelPath, "/")
		for _, name := range caps.ModelFiles[parts[1]] {
			if path.Base(strings.ReplaceAll(name, "\\", "/")) == path.Base(f.RelPath) {
				names[i] = name
				break
			}
		}
		if names[i] == "" {
			return nil, fmt.Errorf("ComfyUI model file missing: %s", path.Base(f.RelPath))
		}
	}
	base := caps.BaseURL
	if base == "" {
		base, err = m.EnsureRunning(ctx, cfg)
		if err != nil {
			return nil, err
		}
	}
	graph := map[string]any{
		"1":  mediaNode("UNETLoader", map[string]any{"unet_name": names[0], "weight_dtype": "default"}),
		"2":  mediaNode("ModelSamplingFlux", map[string]any{"model": []any{"1", 0}, "max_shift": 1.15, "base_shift": .5, "width": w, "height": h}),
		"3":  mediaNode("CLIPLoader", map[string]any{"clip_name": names[1], "type": "qwen_image", "device": "default"}),
		"4":  mediaNode("CLIPTextEncode", map[string]any{"clip": []any{"3", 0}, "text": prompt}),
		"5":  mediaNode("ConditioningZeroOut", map[string]any{"conditioning": []any{"4", 0}}),
		"6":  mediaNode("VAELoader", map[string]any{"vae_name": names[2]}),
		"7":  mediaNode("EmptyLatentImage", map[string]any{"width": w, "height": h, "batch_size": count}),
		"8":  mediaNode("KSampler", map[string]any{"model": []any{"2", 0}, "positive": []any{"4", 0}, "negative": []any{"5", 0}, "latent_image": []any{"7", 0}, "seed": seed, "steps": steps, "cfg": cfgValue, "sampler_name": "euler", "scheduler": "simple", "denoise": 1.0}),
		"9":  mediaNode("VAEDecode", map[string]any{"samples": []any{"8", 0}, "vae": []any{"6", 0}}),
		"10": mediaNode("SaveImage", map[string]any{"images": []any{"9", 0}, "filename_prefix": "freefolio_design"}),
	}
	if len(req.Images) > 0 {
		uploaded, _, _, err := m.encodeAndUploadPNG(ctx, base, req.Images[0])
		if err != nil {
			return nil, err
		}
		graph["input"] = mediaNode("LoadImage", map[string]any{"image": uploaded})
		graph["resize"] = mediaNode("ImageScale", map[string]any{"image": []any{"input", 0}, "upscale_method": "lanczos", "width": w, "height": h, "crop": "disabled"})
		if pack.Kind != "qwen-layer" {
			graph["4"] = mediaNode("TextEncodeMingImageEdit", map[string]any{"clip": []any{"3", 0}, "vae": []any{"6", 0}, "prompt": prompt, "images.image_1": []any{"resize", 0}})
		}
	}
	if layered {
		graph["7"] = mediaNode("EmptyQwenImageLayeredLatentImage", map[string]any{"width": w, "height": h, "layers": req.Layers, "batch_size": 1})
		// Frame zero reconstructs the full canvas. Remove it before splitting the
		// frame axis into independent RGBA images; a batch axis cannot replace it.
		graph["cut"] = mediaNode("LatentCut", map[string]any{"samples": []any{"8", 0}, "dim": "t", "index": 1, "amount": req.Layers})
		graph["batch"] = mediaNode("LatentCutToBatch", map[string]any{"samples": []any{"cut", 0}, "dim": "t", "slice_size": 1})
		graph["9"] = mediaNode("VAEDecode", map[string]any{"samples": []any{"batch", 0}, "vae": []any{"6", 0}})
	}
	if pack.Kind == "qwen-layer" {
		graph["2"] = mediaNode("ModelSamplingAuraFlow", map[string]any{"model": []any{"1", 0}, "shift": 1.0})
		graph["5"] = mediaNode("CLIPTextEncode", map[string]any{"clip": []any{"3", 0}, "text": req.Options.negative("")})
		graph["encode"] = mediaNode("VAEEncode", map[string]any{"pixels": []any{"resize", 0}, "vae": []any{"6", 0}})
		for _, id := range []string{"4", "5"} {
			graph["ref"+id] = mediaNode("ReferenceLatent", map[string]any{"conditioning": []any{id, 0}, "latent": []any{"encode", 0}})
		}
		graph["8"].(map[string]any)["inputs"].(map[string]any)["positive"] = []any{"ref4", 0}
		graph["8"].(map[string]any)["inputs"].(map[string]any)["negative"] = []any{"ref5", 0}
	}
	connection := "comfyui-ming"
	if layered {
		connection = "comfyui-layers"
	}
	if err := applyNativeControls(graph, connection, req.Model, req.Options.Native, caps.InputSpecs); err != nil {
		return nil, err
	}
	results, err := m.runImagesWorkflow(ctx, base, graph)
	if err != nil {
		return nil, err
	}
	if len(results) != count {
		return nil, fmt.Errorf("expected %d design outputs, got %d", count, len(results))
	}
	for _, data := range results {
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != "png" || img.Bounds().Dx() != w || img.Bounds().Dy() != h {
			return nil, errors.New("invalid design output image or dimensions")
		}
	}
	return results, nil
}

// Ming's published 2K aspect buckets include edges above 2048 pixels. Keep the
// exact selected canvas instead of using the older one-megapixel size helper.
func designGeometry(size, aspect string) (int, int, error) {
	if size != "" && size != "auto" {
		left, right, ok := strings.Cut(strings.ReplaceAll(size, "×", "x"), "x")
		w, ew := strconv.Atoi(left)
		h, eh := strconv.Atoi(right)
		if !ok || ew != nil || eh != nil || w < 512 || h < 512 || w > 4096 || h > 4096 || w%16 != 0 || h%16 != 0 || w*h > 2048*2048*11/10 {
			return 0, 0, errors.New("unsupported design canvas size")
		}
		return w, h, nil
	}
	sizes := map[string][2]int{"": {2048, 2048}, "1:1": {2048, 2048}, "16:9": {2560, 1440}, "9:16": {1440, 2560}, "4:3": {2432, 1824}, "3:4": {1824, 2432}, "3:2": {2496, 1664}, "2:3": {1664, 2496}}
	if wh, ok := sizes[aspect]; ok {
		return wh[0], wh[1], nil
	}
	return 0, 0, errors.New("unsupported design aspect ratio")
}

var mingLayerCount = regexp.MustCompile(`(?i)(?:number of layers\s*:|decompose this image into)\s*(\d+)`)

func mingLayerPrompt(prompt string, layers int) (string, error) {
	for _, match := range mingLayerCount.FindAllStringSubmatch(prompt, -1) {
		n, _ := strconv.Atoi(match[1])
		if n != layers {
			return "", errors.New("layer count in prompt does not match the selected layer count")
		}
	}
	// The released checkpoint consumes an explicit layer plan. Free-form details
	// remain user-authored; no cloud language model rewrites their instructions.
	return fmt.Sprintf("Decompose this image into %d layers.\nNumber of layers: %d\n%s", layers, layers, prompt), nil
}
