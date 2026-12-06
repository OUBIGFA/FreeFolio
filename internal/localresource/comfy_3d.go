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
	ID: "hunyuan3d-2.1", Name: "Hunyuan3D 2.1", Description: "图片生成 3D 几何模型，约需 10 GB 显存，不生成贴图", Kind: "3d-geometry", ModelID: "hunyuan3d-2.1", MinVRAMGiB: 10, License: "Tencent Hunyuan 3D 2.1 Community", LicenseURL: "https://github.com/Tencent-Hunyuan/Hunyuan3D-2.1/blob/82920d643c0dc2f7bfd7255f45f62d386edfe60c/LICENSE", Category: "3D", ImageInputs: 1,
	Files: []PackFile{{RelPath: "comfyui/checkpoints/hunyuan_3d_v2.1.safetensors", URL: "https://huggingface.co/Comfy-Org/Hunyuan-3D-2.1/resolve/d28dcff0eb85a3740955e24cb1d53def66591278/hunyuan_3d_v2.1.safetensors", Size: 7365943290, SHA: "5f21e98a6cb99b13b5e224abaee33929570fff7af2b6a0060001559a04ba9d72"}},
}

// TRELLIS.2 and Pixal3D share the Comfy-Org repackaged decoders, the DINOv3
// encoder with NAF upsampler and the BiRefNet cutout, all pinned to reviewed
// revisions. Shared files are listed as dependencies so removing one model
// keeps the other usable.
const (
	trellis2Repo = "https://huggingface.co/Comfy-Org/TRELLIS.2/resolve/430a9d09b2416687018c8fe8edced2ad4858a439/"
	pixal3DRepo  = "https://huggingface.co/Comfy-Org/Pixal3D/resolve/18e1dedea2294d98e81a74897e6e760fb268ac07/"
)

var trellis2Shared = []PackFile{
	hfPackFile("comfyui/vae", trellis2Repo+"vae/", "trellis_2_shape_vae_bf16.safetensors", 1095844024, "de0cb4949a76c59ee5c091a995a69bcc8c51d5aeda939f0c641a50d2a72341f4"),
	hfPackFile("comfyui/vae", trellis2Repo+"vae/", "trellis_2_texture_vae_bf16.safetensors", 948461364, "714e5ebf094a610e12a8e3b5175c18a62f37f6ea4218acb6073644456b73ab0e"),
	hfPackFile("comfyui/clip_vision", pixal3DRepo+"clip_vision/", "dino_v3_L_naf_fp32.safetensors", 1215214176, "4ad2ec4e0879a5b5b04cd97325cc37da954a7b6edca5170b86510f17f2b2290f"),
	hfPackFile("comfyui/background_removal", "https://huggingface.co/Comfy-Org/BiRefNet/resolve/884af709e9b795d89dafbf97f29c8d6a2386f5c6/background_removal/", "birefnet.safetensors", 444473596, "9ab37426bf4de0567af6b5d21b16151357149139362e6e8992021b8ce356a154"),
}

var trellis2Pack = ResourcePack{
	ID: "trellis2", Name: "TRELLIS.2", Description: "单张图片生成带 PBR 贴图的 3D 模型", Kind: "3d-geometry", ModelID: "trellis2", MinVRAMGiB: 12, License: "MIT", LicenseURL: "https://github.com/OUBIGFA/FreeFolio/blob/main/third_party/trellis2/README.md", Category: "3D", ImageInputs: 1,
	Files:        []PackFile{hfPackFile("comfyui/diffusion_models", trellis2Repo+"diffusion_models/", "trellis_2_int8_convrot.safetensors", 5253048192, "d01952ad137213f6a868f86b6b877026276f84af5eec23069217475a0bad3a31")},
	Dependencies: trellis2Shared,
}

var pixal3DPack = ResourcePack{
	ID: "pixal3d", Name: "Pixal3D", Description: "单张图片生成带 PBR 贴图的 3D 模型，形状更贴近原图", Kind: "3d-geometry", ModelID: "pixal3d", MinVRAMGiB: 12, License: "MIT", LicenseURL: "https://github.com/OUBIGFA/FreeFolio/blob/main/third_party/trellis2/README.md", Category: "3D", ImageInputs: 1,
	Files: []PackFile{hfPackFile("comfyui/diffusion_models", pixal3DRepo+"diffusion_models/", "pixal3d_int8_convrot.safetensors", 5584555824, "4621eac3b715484f79303c7152af641fe0b2b14f4d0e3d394fd6922d00f955ec")},
	Dependencies: append(append([]PackFile(nil), trellis2Shared...),
		hfPackFile("comfyui/geometry_estimation", "https://huggingface.co/Comfy-Org/MoGe/resolve/1484985258ba7ef45c314144fcf0e90924ffbf44/geometry_estimation/", "moge_2_vitl_normal_fp16.safetensors", 661859924, "cb1a692d03235671e959e81360d7b4d9f44aefadb1f852d6ca6aa17799d5e31f")),
}

var model3DPacks = []ResourcePack{hunyuan3DPack, trellis2Pack, pixal3DPack}

// Model3DNodes are the stock ComfyUI nodes one local 3D model needs, with no
// cloud or custom-node fallback.
func Model3DNodes(model string) []string {
	switch model {
	case "trellis2", "pixal3d":
		nodes := []string{"LoadImage", "LoadBackgroundRemovalModel", "RemoveBackground", "ImageCropToMask", "CLIPVisionLoader", "UNETLoader", "VAELoader", "CFGOverride", "RescaleCFG", "ModelSamplingSD3", "KSampler", "EmptyTrellis2LatentStructure", "VaeDecodeStructureTrellis2", "Trellis2ShapeStage", "Trellis2UpsampleStage", "VaeDecodeShapeTrellis", "RemeshMesh", "DecimateMesh", "MeshSmoothNormals", "Trellis2TextureStage", "VaeDecodeTextureTrellis", "UnwrapMesh", "BakeTextureFromVoxel", "BakeNormalMapFromMesh", "BakeAmbientOcclusion", "ApplyTextureToMesh", "SaveGLB"}
		if model == "pixal3d" {
			return append(nodes, "LoadMoGeModel", "MoGeInference", "MoGeGeometryToFOV", "Pixal3DConditioning")
		}
		return append(nodes, "Trellis2Conditioning")
	case "hunyuan3d-2.1":
		return []string{"LoadImage", "ImageOnlyCheckpointLoader", "CLIPVisionEncode", "Hunyuan3Dv2Conditioning", "EmptyLatentHunyuan3Dv2", "ModelSamplingAuraFlow", "KSampler", "VAEDecodeHunyuan3D", "VoxelToMesh", "SaveGLB"}
	}
	return nil
}

// Model3DMultiViewNodes lists the stock ComfyUI nodes required for Pixal3D
// multi-view conditioning (front/left/back/right on a fixed orbit rig).
func Model3DMultiViewNodes(model string) []string {
	if model != "pixal3d" {
		return nil
	}
	return []string{"LoadImage", "LoadBackgroundRemovalModel", "RemoveBackground", "ImageCropToMask", "CLIPVisionLoader", "UNETLoader", "VAELoader", "CFGOverride", "RescaleCFG", "ModelSamplingSD3", "KSampler", "EmptyTrellis2LatentStructure", "VaeDecodeStructureTrellis2", "Trellis2ShapeStage", "Trellis2UpsampleStage", "VaeDecodeShapeTrellis", "RemeshMesh", "DecimateMesh", "MeshSmoothNormals", "Trellis2TextureStage", "VaeDecodeTextureTrellis", "UnwrapMesh", "BakeTextureFromVoxel", "BakeNormalMapFromMesh", "BakeAmbientOcclusion", "ApplyTextureToMesh", "SaveGLB", "Pixal3DMultiViewConditioning"}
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

// trellis2Graph mirrors ComfyUI's "Pixal3D & TRELLIS.2: Image to Model"
// template (workflow_templates 3d_pixal3d_trellis2_image_to_model): cutout,
// structure, 512 shape pass, cascade upsample, texture pass, remesh and PBR
// bake. Stage steps, CFG schedules and bake settings are the template's, so
// only controls the workflow actually reads are exposed. Pixal3D adds a MoGe
// field-of-view estimate and uses its own crop margin.
func trellis2Graph(model, image string, o ComfyOptions, p model3d.Options) (map[string]any, error) {
	seed, _, _, err := o.sampling(randomComfySeed(), 1, 1)
	if err != nil {
		return nil, err
	}
	if len(o.Native) > 0 || o.NegativePrompt != nil || o.Steps != 0 || o.Guidance != nil {
		return nil, errors.New("TRELLIS.2 does not accept text or sampler parameters")
	}
	voxels, bake, faces := p.VoxelResolution, p.BakeSize, p.TargetFaces
	if voxels == 0 {
		voxels = model3d.DefaultVoxelResolution
	}
	if bake == 0 {
		bake = model3d.DefaultBakeSize
	}
	if faces == 0 {
		faces = model3d.DefaultTargetFaces
	}
	// The native preview renders at most 2M triangles and 64 MP of textures,
	// which 4096 maps fit and 8192 maps do not.
	if voxels != 1024 && voxels != 1536 && voxels != 2048 || bake != 1024 && bake != 2048 && bake != 4096 || faces < 10000 || faces > 2000000 {
		return nil, errors.New("invalid TRELLIS.2 parameters")
	}
	unet, pad := "trellis_2_int8_convrot.safetensors", 1.0
	if model == "pixal3d" {
		unet, pad = "pixal3d_int8_convrot.safetensors", 1.1
	}
	sampler := func(model, cond, latent string, steps int, cfg float64, scheduler string) any {
		return mediaNode("KSampler", map[string]any{"model": mediaRef(model, 0), "positive": mediaRef(cond, 0), "negative": mediaRef(cond, 1), "latent_image": mediaRef(latent, 2), "seed": seed, "steps": steps, "cfg": cfg, "sampler_name": "euler", "scheduler": scheduler, "denoise": 1.0})
	}
	g := map[string]any{
		"image":         mediaNode("LoadImage", map[string]any{"image": image}),
		"cutout_model":  mediaNode("LoadBackgroundRemovalModel", map[string]any{"bg_removal_name": "birefnet.safetensors"}),
		"cutout":        mediaNode("RemoveBackground", map[string]any{"bg_removal_model": mediaRef("cutout_model", 0), "image": mediaRef("image", 0)}),
		"crop":          mediaNode("ImageCropToMask", map[string]any{"images": mediaRef("image", 0), "masks": mediaRef("cutout", 0), "width": 1024, "height": 1024, "pad_factor": pad, "grow_mask": 0, "background": "#000000"}),
		"dino":          mediaNode("CLIPVisionLoader", map[string]any{"clip_name": "dino_v3_L_naf_fp32.safetensors"}),
		"unet":          mediaNode("UNETLoader", map[string]any{"unet_name": unet, "weight_dtype": "default"}),
		"shape_vae":     mediaNode("VAELoader", map[string]any{"vae_name": "trellis_2_shape_vae_bf16.safetensors"}),
		"structure_cfg": mediaNode("CFGOverride", map[string]any{"model": mediaRef("unet", 0), "cfg": 1.0, "start_percent": 0.667, "end_percent": 1.0}),
		"structure_rs":  mediaNode("RescaleCFG", map[string]any{"model": mediaRef("structure_cfg", 0), "multiplier": 0.7}),
		"structure_m":   mediaNode("ModelSamplingSD3", map[string]any{"model": mediaRef("structure_rs", 0), "shift": 5.0}),
		"shape_cfg":     mediaNode("CFGOverride", map[string]any{"model": mediaRef("unet", 0), "cfg": 1.0, "start_percent": 0.769, "end_percent": 1.0}),
		"shape_m":       mediaNode("RescaleCFG", map[string]any{"model": mediaRef("shape_cfg", 0), "multiplier": 0.5}),
		"empty":         mediaNode("EmptyTrellis2LatentStructure", map[string]any{"batch_size": 1}),
		"structure":     mediaNode("KSampler", map[string]any{"model": mediaRef("structure_m", 0), "positive": mediaRef("condition", 0), "negative": mediaRef("condition", 1), "latent_image": mediaRef("empty", 0), "seed": seed, "steps": 12, "cfg": 7.5, "sampler_name": "euler", "scheduler": "normal", "denoise": 1.0}),
		"voxel":         mediaNode("VaeDecodeStructureTrellis2", map[string]any{"samples": mediaRef("structure", 0), "vae": mediaRef("shape_vae", 0), "resolution": "32"}),
		"shape_stage":   mediaNode("Trellis2ShapeStage", map[string]any{"positive": mediaRef("condition", 0), "negative": mediaRef("condition", 1), "voxel": mediaRef("voxel", 0)}),
		"shape":         sampler("shape_m", "shape_stage", "shape_stage", 20, 7.5, "normal"),
		"upsample":      mediaNode("Trellis2UpsampleStage", map[string]any{"positive": mediaRef("shape_stage", 0), "negative": mediaRef("shape_stage", 1), "shape_latent": mediaRef("shape", 0), "vae": mediaRef("shape_vae", 0), "target_resolution": voxels}),
		"shape_hr":      sampler("shape_m", "upsample", "upsample", 12, 7.5, "simple"),
		"decode":        mediaNode("VaeDecodeShapeTrellis", map[string]any{"samples": mediaRef("shape_hr", 0), "vae": mediaRef("shape_vae", 0)}),
		"remesh":        mediaNode("RemeshMesh", map[string]any{"mesh": mediaRef("decode", 0), "resolution": 768, "sign_mode": "solid", "sign_mode.fill": 20.0, "sign_mode.qef": false, "band": 1.0, "project_back": 0.0, "fix_poles": false, "smooth_iters": 20, "drop_small_components": 0.01, "precluster_max_verts": 20000000}),
		"decimate":      mediaNode("DecimateMesh", map[string]any{"mesh": mediaRef("remesh", 0), "target_face_count": faces, "placement_mode": "midpoint"}),
		"smooth":        mediaNode("MeshSmoothNormals", map[string]any{"mesh": mediaRef("decimate", 0), "crease_angle": 180.0}),
		"save":          mediaNode("SaveGLB", map[string]any{"mesh": mediaRef("smooth", 0), "filename_prefix": "freefolio/3d"}),
	}
	if model == "pixal3d" {
		g["moge_model"] = mediaNode("LoadMoGeModel", map[string]any{"model_name": "moge_2_vitl_normal_fp16.safetensors"})
		g["moge"] = mediaNode("MoGeInference", map[string]any{"moge_model": mediaRef("moge_model", 0), "image": mediaRef("crop", 0), "resolution_level": 9, "fov_x_degrees": 0.0, "batch_size": 4, "force_projection": true, "apply_mask": true, "refine_steps": 3})
		g["fov"] = mediaNode("MoGeGeometryToFOV", map[string]any{"moge_geometry": mediaRef("moge", 0), "axis": "horizontal", "unit": "degrees"})
		g["condition"] = mediaNode("Pixal3DConditioning", map[string]any{"clip_vision_model": mediaRef("dino", 0), "image": mediaRef("crop", 0), "camera_angle_x": mediaRef("fov", 0)})
	} else {
		g["condition"] = mediaNode("Trellis2Conditioning", map[string]any{"clip_vision_model": mediaRef("dino", 0), "image": mediaRef("crop", 0)})
	}
	if p.ShapeOnly {
		return g, nil
	}
	g["texture_vae"] = mediaNode("VAELoader", map[string]any{"vae_name": "trellis_2_texture_vae_bf16.safetensors"})
	g["texture_stage"] = mediaNode("Trellis2TextureStage", map[string]any{"positive": mediaRef("upsample", 0), "negative": mediaRef("upsample", 1), "shape_latent": mediaRef("shape_hr", 0)})
	g["texture"] = sampler("unet", "texture_stage", "texture_stage", 12, 1.0, "normal")
	g["colors"] = mediaNode("VaeDecodeTextureTrellis", map[string]any{"samples": mediaRef("texture", 0), "vae": mediaRef("texture_vae", 0), "shape_subdivides": mediaRef("decode", 1)})
	g["unwrap"] = mediaNode("UnwrapMesh", map[string]any{"mesh": mediaRef("smooth", 0), "segmenter": "pec", "resolution": bake, "padding": 1, "weld_distance": 0.0002})
	g["bake"] = mediaNode("BakeTextureFromVoxel", map[string]any{"mesh": mediaRef("unwrap", 0), "voxel_colors": mediaRef("colors", 0), "texture_size": bake, "reference_mesh": mediaRef("decode", 0)})
	g["normal"] = mediaNode("BakeNormalMapFromMesh", map[string]any{"low_poly": mediaRef("unwrap", 0), "high_poly": mediaRef("remesh", 0), "resolution": 2048, "cage_distance": 0.05, "ignore_backfaces": true})
	g["occlusion"] = mediaNode("BakeAmbientOcclusion", map[string]any{"low_poly": mediaRef("unwrap", 0), "high_poly": mediaRef("remesh", 0), "resolution": 1024, "samples": 64, "max_distance": 0.71, "strength": 1.0, "bias": 0.01})
	g["textured"] = mediaNode("ApplyTextureToMesh", map[string]any{"mesh": mediaRef("unwrap", 0), "base_color": mediaRef("bake", 0), "metallic": mediaRef("bake", 1), "roughness": mediaRef("bake", 2), "occlusion": mediaRef("occlusion", 0), "normal_map": mediaRef("normal", 0)})
	g["final"] = mediaNode("MeshSmoothNormals", map[string]any{"mesh": mediaRef("textured", 0), "crease_angle": 180.0})
	g["save"] = mediaNode("SaveGLB", map[string]any{"mesh": mediaRef("final", 0), "filename_prefix": "freefolio/3d"})
	return g, nil
}

// pixal3DMultiViewGraph builds ComfyUI's native Pixal3DMultiViewConditioning
// workflow over up to four cardinal views (front, left, back, right).
func pixal3DMultiViewGraph(views map[string]string, o ComfyOptions, p model3d.Options) (map[string]any, error) {
	order := []string{"front", "left", "back", "right"}
	first := ""
	for _, name := range order {
		if views[name] != "" {
			first = views[name]
			break
		}
	}
	if first == "" {
		return nil, errors.New("Pixal3D multi-view requires at least one view image")
	}
	g, err := trellis2Graph("pixal3d", first, o, p)
	if err != nil {
		return nil, err
	}
	delete(g, "image")
	delete(g, "cutout")
	delete(g, "crop")
	delete(g, "moge_model")
	delete(g, "moge")
	delete(g, "fov")
	condInputs := map[string]any{
		"clip_vision_model": mediaRef("dino", 0),
		"fov":               20.0,
	}
	for _, name := range order {
		filename := views[name]
		if filename == "" {
			continue
		}
		imgID := "image_" + name
		cutID := "cutout_" + name
		cropID := "crop_" + name
		g[imgID] = mediaNode("LoadImage", map[string]any{"image": filename})
		g[cutID] = mediaNode("RemoveBackground", map[string]any{"bg_removal_model": mediaRef("cutout_model", 0), "image": mediaRef(imgID, 0)})
		g[cropID] = mediaNode("ImageCropToMask", map[string]any{"images": mediaRef(imgID, 0), "masks": mediaRef(cutID, 0), "width": 1024, "height": 1024, "pad_factor": 1.1, "grow_mask": 0, "background": "#000000"})
		condInputs[name] = mediaRef(cropID, 0)
	}
	g["condition"] = mediaNode("Pixal3DMultiViewConditioning", condInputs)
	return g, nil
}

func model3DGraph(model, image string, o ComfyOptions, p model3d.Options) (map[string]any, error) {
	switch model {
	case "trellis2", "pixal3d":
		return trellis2Graph(model, image, o, p)
	case "hunyuan3d-2.1", "":
		// Nodes saved before model choice existed carry no model ID.
		return hunyuan3DGraph(image, o, p)
	}
	return nil, fmt.Errorf("unknown local 3D model: %s", model)
}

// GenerateGeometry starts only on an explicit node run and publishes one validated GLB.
func (m *ComfyManager) GenerateGeometry(ctx context.Context, cfg ComfyConfig, model string, input []byte, o ComfyOptions, p model3d.Options) (ComfyOutput, error) {
	return m.GenerateGeometryViews(ctx, cfg, model, map[string][]byte{"front": input}, o, p)
}

// GenerateGeometryViews runs single-view 3D generation when only a front view is
// provided, and ComfyUI's built-in Pixal3DMultiViewConditioning when extra views
// (left, back, right) are supplied for Pixal3D.
func (m *ComfyManager) GenerateGeometryViews(ctx context.Context, cfg ComfyConfig, model string, views map[string][]byte, o ComfyOptions, p model3d.Options) (ComfyOutput, error) {
	if model == "" {
		model = hunyuan3DPack.ModelID
	}
	nonEmpty := map[string][]byte{}
	for _, name := range []string{"front", "left", "back", "right"} {
		if len(views[name]) > 0 {
			nonEmpty[name] = views[name]
		}
	}
	if len(nonEmpty) == 0 {
		return ComfyOutput{}, errors.New("local 3D generation requires one input image")
	}
	multi := len(nonEmpty) > 1 || len(nonEmpty["front"]) == 0
	if multi && model != "pixal3d" {
		return ComfyOutput{}, fmt.Errorf("%s only supports a single input image", model)
	}
	if multi {
		placeholder := map[string]string{}
		for k := range nonEmpty {
			placeholder[k] = k + ".png"
		}
		if _, err := pixal3DMultiViewGraph(placeholder, o, p); err != nil {
			return ComfyOutput{}, err
		}
	} else if _, err := model3DGraph(model, "input.png", o, p); err != nil {
		return ComfyOutput{}, err
	}
	pack, _ := ComfyPackByModel(model)
	if cfg.ResourceDir != "" && !PackPresent(cfg.ResourceDir, pack) {
		return ComfyOutput{}, fmt.Errorf("download %s in Optional resources first", pack.Name)
	}
	base, err := m.EnsureRunning(ctx, cfg)
	if err != nil {
		return ComfyOutput{}, err
	}
	caps, _, err := m.ensureCaps(ctx, cfg)
	if err != nil {
		return ComfyOutput{}, err
	}
	required := Model3DNodes(model)
	if multi {
		required = Model3DMultiViewNodes(model)
	}
	for _, node := range required {
		if !caps.NodeTypes[node] {
			return ComfyOutput{}, fmt.Errorf("ComfyUI is missing 3D node %s", node)
		}
	}
	var graph map[string]any
	if multi {
		uploaded := map[string]string{}
		for _, name := range []string{"front", "left", "back", "right"} {
			raw := nonEmpty[name]
			if len(raw) == 0 {
				continue
			}
			remoteName, _, _, err := m.encodeAndUploadPNG(ctx, base, raw)
			if err != nil {
				return ComfyOutput{}, err
			}
			uploaded[name] = remoteName
		}
		graph, err = pixal3DMultiViewGraph(uploaded, o, p)
	} else {
		name, _, _, err := m.encodeAndUploadPNG(ctx, base, nonEmpty["front"])
		if err != nil {
			return ComfyOutput{}, err
		}
		graph, err = model3DGraph(model, name, o, p)
	}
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
