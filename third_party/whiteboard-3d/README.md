# Whiteboard 3D resources

The [initial releases and digests](../manifests/whiteboard-3d.json) identify the optional downloads. FreeFolio does not ship the upstream archives, applications, examples or datasets. Check the respective project's terms before redistributing its files.

- [Deno v2.9.9](https://github.com/denoland/deno/tree/v2.9.9) — [MIT](https://github.com/denoland/deno/blob/v2.9.9/LICENSE.md)
- [F3D v4.0.1](https://github.com/f3d-app/f3d/tree/v4.0.1) — [BSD-3-Clause](https://github.com/f3d-app/f3d/blob/v4.0.1/LICENSE.md)
- [openclare v0.44.2](https://github.com/marcgardent/openclare/tree/v0.44.2) — [GPL-3.0-or-later](https://github.com/marcgardent/openclare/blob/v0.44.2/LICENSE)
- [Three.js r188](https://github.com/mrdoob/three.js/tree/r188) — [MIT](https://github.com/mrdoob/three.js/blob/r188/LICENSE)
- [Sculta v0.4.7](https://github.com/wrong-nebula/sculta/tree/v0.4.7) — [GPL-3.0-or-later](https://github.com/wrong-nebula/sculta/blob/v0.4.7/LICENSE)

The Three.js module and official add-ons run in Deno without a browser. The modeling process does not get permission to load native libraries. The separate openclare worker uses the unmodified C API release with its own fixed adapter in a different process. The public C interface and [licensing notice](https://github.com/marcgardent/openclare/blob/v0.44.2/crates/openclare-capi/README.md) describe the linking terms. No Blender add-on or Blender runtime is used. The F3D raytracing release runs in output mode only, writing a local PNG frame for the existing viewer. No model is sent to the download sites.

Updates use the GitHub release asset digests and the npm registry integrity field for Three.js. The release archives include their own upstream notices and dependencies. See [whiteboard 3D](../../docs/whiteboard-3d.md) and [retopology](../../docs/retopology.md).
