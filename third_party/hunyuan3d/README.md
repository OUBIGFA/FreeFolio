# Hunyuan3D optional integration

FreeFolio implements the Tencent TokenHub Hy3D 3.6 HTTP protocol and a ComfyUI
native Hunyuan3D 2.1 geometry workflow. No Tencent inference source is copied
into FreeFolio. Model weights and ComfyUI are external optional resources.

- Tencent source: <https://github.com/Tencent-Hunyuan/Hunyuan3D-2.1>
- Reviewed revision: `82920d643c0dc2f7bfd7255f45f62d386edfe60c`
- Model export: <https://huggingface.co/Comfy-Org/Hunyuan-3D-2.1/tree/d28dcff0eb85a3740955e24cb1d53def66591278>
- Model license: [Tencent Hunyuan 3D 2.1 Community License Agreement](LICENSE.txt), including its Acceptable Use Policy
- Required notice: [NOTICE.txt](NOTICE.txt)
- Fixed file size and SHA-256: [hunyuan3d.json](../manifests/hunyuan3d.json)

The model license excludes the EU, UK and South Korea. It includes commercial
scale and use restrictions, including restrictions on improving other AI models.
Read the agreement before downloading or using the model. The optional resource
page links to the complete agreement and states the territorial limits. Weights
are not redistributed in the repository or installer. The agreement and notice
are included in the installer with the other third-party notices.

This integration is provided by FreeFolio's maintainer OUBIGFA/BIGFA. Tencent is
not affiliated with, associated with, sponsoring or endorsing FreeFolio.

Native preview uses `github.com/qmuntal/gltf` (BSD-2-Clause) and
`github.com/fogleman/fauxgl` (MIT), with versions and hashes in
[go-mod.json](../manifests/go-mod.json). Their original licenses are retained
beside this file. The cube GLB hex fixture is generated for FreeFolio's tests.
