# TRELLIS.2 and Pixal3D optional integration

FreeFolio builds a ComfyUI API graph that follows ComfyUI's
"Pixal3D & TRELLIS.2: Image to Model" template (workflow_templates
`3d_pixal3d_trellis2_image_to_model`) and runs only ComfyUI core nodes
(`comfy_extras/nodes_trellis2.py`, reviewed at ComfyUI v0.46.2). No model
source, template file or ComfyUI code is copied into FreeFolio. Weights and
ComfyUI are external optional resources downloaded on request.

| Component | Use | License | Reviewed source |
| --- | --- | --- | --- |
| TRELLIS.2 4B (Microsoft) | Image-to-3D diffusion, shape and texture VAEs | [MIT](TRELLIS.2-LICENSE.txt) | <https://github.com/microsoft/TRELLIS.2> at `75fbf0183001ed9876c8dbb35de6b68552ee08bd` |
| Pixal3D (Tencent ARC) | Pixel-aligned image-to-3D diffusion | [MIT](Pixal3D-LICENSE.txt) | <https://github.com/TencentARC/Pixal3D> at `f7cf38429b0bd264f1995f0f8743a88b1c728b94` |
| DINOv3 ViT-L/16 (Meta) | Image encoder inside `dino_v3_L_naf_fp32.safetensors` | [DINOv3 License](DINOv3-LICENSE.md) | <https://github.com/facebookresearch/dinov3> at `6876159a11b4df116f30f667f8c9888617df0751` |
| NAF (valeo.ai) | Feature upsampler merged into the same encoder file | [Apache-2.0](NAF-LICENSE.txt) | <https://github.com/valeoai/NAF> at `37f2dfc180f2de53d98bd601109c0da0dd6b0f43` |
| MoGe-2 ViT-L (Microsoft) | Pixal3D field-of-view estimate | [MIT](MoGe-LICENSE.txt) | <https://github.com/microsoft/MoGe> at `74fbce054ebed49800de42d0ad0e83495065719a` |
| BiRefNet | Foreground mask before cropping | [MIT](BiRefNet-LICENSE.txt) | <https://github.com/ZhengPeng7/BiRefNet> at `7982911c8eaf343995f73bf7d73f48a9a0e4fef6` |

Weights come from the Comfy-Org repackages at fixed revisions; file paths,
sizes and SHA-256 values are in [trellis2.json](../manifests/trellis2.json).

The DINOv3 License allows commercial use. It requires a copy of the agreement
with any redistribution, compliance with trade controls, and bars ITAR and
military, nuclear, espionage or weapons uses. FreeFolio does not redistribute
the weights; the optional resource page states this restriction and opens this
file. TRELLIS.2's official pipeline uses the non-commercial RMBG-2.0 cutout;
FreeFolio uses the MIT BiRefNet export instead.

Microsoft, Tencent, Meta, valeo.ai and Comfy Org are not affiliated with,
sponsoring or endorsing FreeFolio.
