package localresource

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

var hunyuan3DPack = ResourcePack{
	ID: "hunyuan3d-2.1", Name: "Hunyuan3D 2.1", Description: "图片生成 3D 几何模型，约需 10 GB 显存，不生成贴图", Kind: "3d-geometry", ModelID: "hunyuan3d-2.1", MinVRAMGiB: 10, License: "Tencent Hunyuan 3D 2.1 Community", Category: "3D", ImageInputs: 1,
	Files: []PackFile{{RelPath: "comfyui/checkpoints/hunyuan_3d_v2.1.safetensors", URL: "https://huggingface.co/Comfy-Org/Hunyuan-3D-2.1/resolve/d28dcff0eb85a3740955e24cb1d53def66591278/hunyuan_3d_v2.1.safetensors", Size: 7365943290, SHA: "5f21e98a6cb99b13b5e224abaee33929570fff7af2b6a0060001559a04ba9d72"}},
}

// Hunyuan3DNodes are the stock geometry nodes, with no cloud or custom-node fallback.
func Hunyuan3DNodes() []string {
	return []string{"LoadImage", "ImageOnlyCheckpointLoader", "CLIPVisionEncode", "Hunyuan3Dv2Conditioning", "EmptyLatentHunyuan3Dv2", "ModelSamplingAuraFlow", "KSampler", "VAEDecodeHunyuan3D", "VoxelToMesh", "SaveGLB"}
}

func hunyuan3DGraph(image string, o ComfyOptions, p model3d.Options) (map[string]any, error) {
	seed, steps, cfg, err := o.sampling(randomComfySeed(), 30, 5)
	if err != nil {
		return nil, err
	}
	resolution, octree, chunks := p.Resolution, p.Octree, p.Chunks
	if resolution == 0 {
		resolution = 4096
	}
	if octree == 0 {
		octree = 256
	}
	if chunks == 0 {
		chunks = 8000
	}
	threshold := .6
	if p.Threshold != nil {
		threshold = *p.Threshold
	}
	algorithm := p.Algorithm
	if algorithm == "" {
		algorithm = "surface net"
	}
	if resolution < 1 || resolution > 8192 || octree < 16 || octree > 512 || chunks < 1000 || chunks > 500000 || threshold < -1 || threshold > 1 || threshold != threshold || algorithm != "surface net" && algorithm != "basic" {
		return nil, errors.New("invalid Hunyuan3D geometry parameters")
	}
	if len(o.Native) > 0 || o.NegativePrompt != nil {
		return nil, errors.New("Hunyuan3D geometry does not accept text parameters")
	}
	return map[string]any{
		"image":     mediaNode("LoadImage", map[string]any{"image": image}),
		"model":     mediaNode("ImageOnlyCheckpointLoader", map[string]any{"ckpt_name": "hunyuan_3d_v2.1.safetensors"}),
		"vision":    mediaNode("CLIPVisionEncode", map[string]any{"clip_vision": mediaRef("model", 1), "image": mediaRef("image", 0), "crop": "center"}),
		"condition": mediaNode("Hunyuan3Dv2Conditioning", map[string]any{"clip_vision_output": mediaRef("vision", 0)}),
		"latent":    mediaNode("EmptyLatentHunyuan3Dv2", map[string]any{"resolution": resolution, "batch_size": 1}),
		"sampling":  mediaNode("ModelSamplingAuraFlow", map[string]any{"model": mediaRef("model", 0), "shift": 1.0}),
		"sample":    mediaNode("KSampler", map[string]any{"model": mediaRef("sampling", 0), "positive": mediaRef("condition", 0), "negative": mediaRef("condition", 1), "latent_image": mediaRef("latent", 0), "seed": seed, "steps": steps, "cfg": cfg, "sampler_name": "euler", "scheduler": "normal", "denoise": 1.0}),
		"decode":    mediaNode("VAEDecodeHunyuan3D", map[string]any{"samples": mediaRef("sample", 0), "vae": mediaRef("model", 2), "num_chunks": chunks, "octree_resolution": octree}),
		"mesh":      mediaNode("VoxelToMesh", map[string]any{"voxel": mediaRef("decode", 0), "algorithm": algorithm, "threshold": threshold}),
		"save":      mediaNode("SaveGLB", map[string]any{"mesh": mediaRef("mesh", 0), "filename_prefix": "freefolio/3d"}),
	}, nil
}

// GenerateGeometry starts only on an explicit node run and publishes one validated GLB.
func (m *ComfyManager) GenerateGeometry(ctx context.Context, cfg ComfyConfig, input []byte, o ComfyOptions, p model3d.Options) (ComfyOutput, error) {
	if len(input) == 0 {
		return ComfyOutput{}, errors.New("Hunyuan3D requires one input image")
	}
	if _, err := hunyuan3DGraph("input.png", o, p); err != nil {
		return ComfyOutput{}, err
	}
	if cfg.ResourceDir != "" && !PackPresent(cfg.ResourceDir, hunyuan3DPack) {
		return ComfyOutput{}, errors.New("download Hunyuan3D 2.1 in Optional resources first")
	}
	base, err := m.EnsureRunning(ctx, cfg)
	if err != nil {
		return ComfyOutput{}, err
	}
	caps, _, err := m.ensureCaps(ctx, cfg)
	if err != nil {
		return ComfyOutput{}, err
	}
	for _, node := range Hunyuan3DNodes() {
		if !caps.NodeTypes[node] {
			return ComfyOutput{}, fmt.Errorf("ComfyUI is missing 3D node %s", node)
		}
	}
	name, _, _, err := m.encodeAndUploadPNG(ctx, base, input)
	if err != nil {
		return ComfyOutput{}, err
	}
	graph, err := hunyuan3DGraph(name, o, p)
	if err != nil {
		return ComfyOutput{}, err
	}
	files, err := m.runFilesWorkflow(ctx, base, graph)
	if err != nil {
		return ComfyOutput{}, err
	}
	if len(files) != 1 || strings.ToLower(path.Ext(files[0].Filename)) != ".glb" {
		return ComfyOutput{}, errors.New("expected one generated GLB")
	}
	if err = model3d.Validate(files[0].Data); err != nil {
		return ComfyOutput{}, err
	}
	return files[0], nil
}
