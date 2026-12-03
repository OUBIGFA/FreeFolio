# OpenMOSS/MOSS-TTS-Nano

Source: https://github.com/OpenMOSS/MOSS-TTS-Nano/tree/dc75ef90620157bc73cd2950614c79b4eba3ee01

License: Apache-2.0

CPU speech inference adapted to Go from the official ONNX runtime. Model weights are optional downloads and are not bundled.

The Go port changes host language, cancellation, bounded output, tensor ownership and reference audio conversion. Upstream sources: `ort_cpu_runtime.py` and `onnx_tts_runtime.py`. The precompiled model normalization data and ONNX weights remain optional downloads.
