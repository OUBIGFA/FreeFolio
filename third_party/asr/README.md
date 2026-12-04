# Optional speech recognition resources

FreeFolio invokes the unmodified sherpa-onnx 2.0.3 CPU command-line runner in a cancellable child process. Runtime archives and model weights are downloaded only on request. They are not embedded or included in the installer. Archive SHA-256 values are published by the official GitHub release. Each model file is pinned to a Hugging Face commit, byte count and SHA-256 in [asr.json](../manifests/asr.json).

| Component | Original source | Download export | License notice |
| --- | --- | --- | --- |
| sherpa-onnx | [k2-fsa/sherpa-onnx v2.0.3](https://github.com/k2-fsa/sherpa-onnx/tree/v2.0.3) | Official release archives, including the ONNX Runtime dependencies | [Apache-2.0](LICENSE-sherpa-onnx.txt) |
| SenseVoiceSmall | [FunAudioLLM/SenseVoiceSmall](https://huggingface.co/FunAudioLLM/SenseVoiceSmall), Alibaba/FunAudioLLM | [csukuangfj ONNX export](https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/tree/2365baeacb507f821a0c8120fcee3d484dba7a07) | [FunASR Model License 1.1](LICENSE-SenseVoice.txt) |
| Qwen3-ASR 0.6B | [Qwen/Qwen3-ASR-0.6B](https://huggingface.co/Qwen/Qwen3-ASR-0.6B), Qwen team | [csukuangfj2 ONNX export](https://huggingface.co/csukuangfj2/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/tree/68818b2313fe77bd06f6a7c5068ff3ef59d02b8a) | [Apache-2.0](LICENSE-Qwen3-ASR.txt) |
| Qwen3-ASR 1.7B | [Qwen/Qwen3-ASR-1.7B](https://huggingface.co/Qwen/Qwen3-ASR-1.7B), Qwen team | [ilmina community ONNX export](https://huggingface.co/ilmina/qwen3-asr-1.7b-sherpa-onnx/tree/66fb5ea2d4d1682ff8a663bf7e788913604996a0) | [Apache-2.0](LICENSE-Qwen3-ASR.txt), original weights license |
| Whisper Small | [openai/whisper](https://github.com/openai/whisper), OpenAI | [csukuangfj ONNX export](https://huggingface.co/csukuangfj/sherpa-onnx-whisper-small/tree/8f3c18b358db4d1f2fc1eae49d75cd20989e4309) | [MIT](LICENSE-Whisper.txt) |

SenseVoice's model license is distinct from the Apache-2.0 FunASR code license. The original model name, attribution and actual model agreement are retained. The Qwen INT8 exports quantize encoder/decoder weights and retain a floating-point convolution frontend. The 1.7B export is a community conversion, not an official Qwen release artifact; FreeFolio does not assert numerical equivalence with original weights.

The integration uses documented command-line flags and JSON output. No sherpa-onnx, Qwen, SenseVoice or Whisper implementation source is copied into FreeFolio. Audio decoding reuses MyGo's pure Go audio decoders; its additional Ogg Vorbis dependency is [jfreymuth/oggvorbis v1.0.6](https://github.com/jfreymuth/oggvorbis/tree/v1.0.6), MIT, with its [license notice](LICENSE-oggvorbis.txt) retained here.

The optional real inference test uses `test_wavs/en.wav` from the pinned SenseVoice export. It remains in the ignored local validation cache and is not shipped or committed.
