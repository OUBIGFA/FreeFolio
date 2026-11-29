package localresource

// Design model packs pin complete, matching checkpoint families. Ming Layer's
// encoder differs from Design's even though their sizes happen to be identical.
var designPacks = []ResourcePack{
	mingPack("ming-image-0.2-int8", "Ming-Image 0.2 Design (INT8)", "ming-design", "界面 · 海报 · 透明素材 · INT8 编码器", "ming_image_0.2_design_int8_convrot.safetensors", 6175239953, "40732a86d99e47df8decc99acdee45ee42fd5d7ea6d3c70d5b6d40ec999a55a1", "ming_image_0.2_ling_mini_2.0_int8_convrot.safetensors", "ea4403f8b20a46585273e277ea3ce505e0b96469e0b6ff3e9884654691fd9310"),
	mingPack("ming-image-layer-int8", "Ming-Image 0.1 Design-Layer (INT8)", "ming-layer", "按说明拆分透明图层 · 单图 · INT8 编码器", "ming_image_0.1_design_layer_int8_convrot.safetensors", 6175255481, "ef3f306c7981ac477f1fc28693144338ea35fb3f17cb0954c570553f53727a92", "ming_image_0.1_ling_mini_2.0_layer_int8_convrot.safetensors", "086324b766a04844dc918866e48e40b5cede499d869ac3fa05ceaa87ad7c6850"),
	{ID: "qwen-image-layered-fp8", ModelID: "qwen-image-layered-fp8", Name: "Qwen-Image-Layered (FP8 Mixed)", Kind: "qwen-layer", Description: "拆分透明图层 · 单图 · FP8 编码器", License: "Apache-2.0", Category: "图层拆分",
		Files: []PackFile{hfPackFile("comfyui/diffusion_models", "https://huggingface.co/Comfy-Org/Qwen-Image-Layered_ComfyUI/resolve/02130716aaf54a36f84c9fcfa8a373ab06284e2b/split_files/diffusion_models/", "qwen_image_layered_fp8mixed.safetensors", 20533591821, "e68c406b1bc08c97382a46dce6ed46699bc18a0f50422d97952ee4e8b63ad50a")},
		Dependencies: []PackFile{
			hfPackFile("comfyui/text_encoders", "https://huggingface.co/Comfy-Org/Qwen-Image_ComfyUI/resolve/1f12b17be14c89b026c51a91d67c32f84bb047bc/split_files/text_encoders/", "qwen_2.5_vl_7b_fp8_scaled.safetensors", 9384670680, "cb5636d852a0ea6a9075ab1bef496c0db7aef13c02350571e388aea959c5c0b4"),
			hfPackFile("comfyui/vae", "https://huggingface.co/Comfy-Org/Qwen-Image-Layered_ComfyUI/resolve/02130716aaf54a36f84c9fcfa8a373ab06284e2b/split_files/vae/", "qwen_image_layered_vae.safetensors", 253816616, "c5320595fc61859ccdd0282184208f7b781c983b8ce4c6bc3e7723a807d3d28d"),
		}},
}

func mingPack(id, name, kind, description, file string, size int64, sha, encoder, encoderSHA string) ResourcePack {
	const source = "https://huggingface.co/Comfy-Org/Ming-Image/resolve/a9c56d4ca8f91013ed55b698fa43197856769a39/"
	return ResourcePack{ID: id, ModelID: id, Name: name, Kind: kind, Description: description, License: "MIT", Category: "设计",
		Files: []PackFile{hfPackFile("comfyui/diffusion_models", source+"diffusion_models/", file, size, sha)},
		Dependencies: []PackFile{
			hfPackFile("comfyui/text_encoders", source+"text_encoders/", encoder, 19507670525, encoderSHA),
			hfPackFile("comfyui/vae", source+"vae/", "ming_image_vae_bf16.safetensors", 253816696, "7f5bed402dc8c77dc2e0ab1929a85d4df433b7cf7b599dfa8c353da98db0b90a"),
		}}
}

// DesignNodes lists backend nodes actually used by these fixed workflows.
func DesignNodes(model string) []string {
	common := []string{"UNETLoader", "CLIPLoader", "VAELoader", "CLIPTextEncode", "KSampler", "VAEDecode", "SaveImage"}
	switch model {
	case "ming-image-0.2-int8":
		return append(common, "ModelSamplingFlux", "ConditioningZeroOut", "EmptyLatentImage", "TextEncodeMingImageEdit", "LoadImage", "ImageScale")
	case "ming-image-layer-int8":
		return append(common, "ModelSamplingFlux", "ConditioningZeroOut", "EmptyQwenImageLayeredLatentImage", "TextEncodeMingImageEdit", "LoadImage", "ImageScale", "LatentCut", "LatentCutToBatch")
	case "qwen-image-layered-fp8":
		return append(common, "ModelSamplingAuraFlow", "EmptyQwenImageLayeredLatentImage", "LoadImage", "ImageScale", "VAEEncode", "ReferenceLatent", "LatentCut", "LatentCutToBatch")
	}
	return nil
}
