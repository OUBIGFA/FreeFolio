package localresource

// ASRModels are fixed ONNX exports for the optional sherpa-onnx CPU runner.
var ASRModels = []ResourcePack{
	{ID: "sensevoice-small-int8", Name: "SenseVoiceSmall INT8", ModelID: "sensevoice-small-int8", Kind: "asr", License: "FunASR Model License 1.1", Description: "中文、粤语、英语、日语和韩语", Files: []PackFile{
		{RelPath: "asr/sensevoice-small-int8/model.int8.onnx", URL: "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/2365baeacb507f821a0c8120fcee3d484dba7a07/model.int8.onnx", Size: 239233841, SHA: "c71f0ce00bec95b07744e116345e33d8cbbe08cef896382cf907bf4b51a2cd51"},
		{RelPath: "asr/sensevoice-small-int8/tokens.txt", URL: "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/2365baeacb507f821a0c8120fcee3d484dba7a07/tokens.txt", Size: 315894, SHA: "f449eb28dc567533d7fa59be34e2abca8784f771850c78a47fb731a31429a1dc"},
	}},
	{ID: "qwen3-asr-0.6b-int8", Name: "Qwen3-ASR 0.6B INT8", ModelID: "qwen3-asr-0.6b-int8", Kind: "asr", License: "Apache-2.0", Description: "30 种语言，含中文和日语，较小的 Qwen 转写模型", Files: []PackFile{
		{RelPath: "asr/qwen3-asr-0.6b-int8/conv_frontend.onnx", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/conv_frontend.onnx", Size: 44148281, SHA: "d22dc4423e0940e49884e903d2ea2f7e5567c14fc1aed97e4e26d6b8f208ef9e"},
		{RelPath: "asr/qwen3-asr-0.6b-int8/decoder.int8.onnx", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/decoder.int8.onnx", Size: 755914231, SHA: "4f6885be5959ae26af3089d38ee7972c5fafbeeb1cf8d5e76eab6d8b61ca5771"},
		{RelPath: "asr/qwen3-asr-0.6b-int8/encoder.int8.onnx", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/encoder.int8.onnx", Size: 182491662, SHA: "60748d3e6744a57c9c91e1b17424a6c2990567e8adceb0783940c03ed98fa9d9"},
		{RelPath: "asr/qwen3-asr-0.6b-int8/tokenizer/merges.txt", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/tokenizer/merges.txt", Size: 1671853, SHA: "8831e4f1a044471340f7c0a83d7bd71306a5b867e95fd870f74d0c5308a904d5"},
		{RelPath: "asr/qwen3-asr-0.6b-int8/tokenizer/tokenizer_config.json", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/tokenizer/tokenizer_config.json", Size: 12487, SHA: "4942d005604266809309cabc9f4e9cb89ce855d59b14681fdc0e1cc62ea26c4c"},
		{RelPath: "asr/qwen3-asr-0.6b-int8/tokenizer/vocab.json", URL: "https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/resolve/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a/tokenizer/vocab.json", Size: 2776833, SHA: "ca10d7e9fb3ed18575dd1e277a2579c16d108e32f27439684afa0e10b1440910"},
	}},
	{ID: "qwen3-asr-1.7b-int8", Name: "Qwen3-ASR 1.7B INT8", ModelID: "qwen3-asr-1.7b-int8", Kind: "asr", License: "Apache-2.0", Description: "30 种语言，含中文和日语，需更多内存", Files: []PackFile{
		{RelPath: "asr/qwen3-asr-1.7b-int8/conv_frontend.onnx", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/conv_frontend.onnx", Size: 48080441, SHA: "fa894a4ba53da6a4238f2a6ca0b09362e505d39cecbd646051b033e2e8d7e2fb"},
		{RelPath: "asr/qwen3-asr-1.7b-int8/decoder.int8.onnx", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/decoder.int8.onnx", Size: 2037458645, SHA: "c43c853fa6e97d08365cb8a5502b360b595cd43c00dc60e4d8ca7cc18cad460b"},
		{RelPath: "asr/qwen3-asr-1.7b-int8/encoder.int8.onnx", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/encoder.int8.onnx", Size: 314222162, SHA: "436fbd910a0c8914851e5ac1354e807be9f283d08a5da728adaa609731c41469"},
		{RelPath: "asr/qwen3-asr-1.7b-int8/tokenizer/merges.txt", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/tokenizer/merges.txt", Size: 1671853, SHA: "8831e4f1a044471340f7c0a83d7bd71306a5b867e95fd870f74d0c5308a904d5"},
		{RelPath: "asr/qwen3-asr-1.7b-int8/tokenizer/tokenizer_config.json", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/tokenizer/tokenizer_config.json", Size: 12487, SHA: "4942d005604266809309cabc9f4e9cb89ce855d59b14681fdc0e1cc62ea26c4c"},
		{RelPath: "asr/qwen3-asr-1.7b-int8/tokenizer/vocab.json", URL: "https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/resolve/66fb5ea2d4d1682ff8a663bf7e788913604996a0/tokenizer/vocab.json", Size: 2776833, SHA: "ca10d7e9fb3ed18575dd1e277a2579c16d108e32f27439684afa0e10b1440910"},
	}},
	{ID: "whisper-small-int8", Name: "Whisper Small INT8", ModelID: "whisper-small-int8", Kind: "asr", License: "MIT", Description: "多语言转写，含中文和日语", Files: []PackFile{
		{RelPath: "asr/whisper-small-int8/small-decoder.int8.onnx", URL: "https://huggingface.co/csukuangfj/sherpa-onnx-whisper-small/resolve/8f3c18b358db4d1f2fc1eae49d75cd20989e4309/small-decoder.int8.onnx", Size: 262226114, SHA: "acad50b5c782696e91b55914cc5ab4f756f1532f76e22aa6fc615f39fb69a8ee"},
		{RelPath: "asr/whisper-small-int8/small-encoder.int8.onnx", URL: "https://huggingface.co/csukuangfj/sherpa-onnx-whisper-small/resolve/8f3c18b358db4d1f2fc1eae49d75cd20989e4309/small-encoder.int8.onnx", Size: 112442483, SHA: "4cbe7b22fa9026b843b60a68640c747de05bafb1a11b57edc0e66c232d9f33a9"},
		{RelPath: "asr/whisper-small-int8/small-tokens.txt", URL: "https://huggingface.co/csukuangfj/sherpa-onnx-whisper-small/resolve/8f3c18b358db4d1f2fc1eae49d75cd20989e4309/small-tokens.txt", Size: 816730, SHA: "b34b360dbb493e781e479794586d661700670d65564001f23024971d1f2fa126"},
	}},
}

// ASRModel returns a supported transcription model, never a generation model.
func ASRModel(id string) (ResourcePack, bool) {
	for _, p := range ASRModels {
		if p.ID == id {
			return p, true
		}
	}
	return ResourcePack{}, false
}
