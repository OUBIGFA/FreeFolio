# meshoptimizer interactive preview

FreeFolio uses the unmodified WASM simplifier from meshoptimizer 1.3, under the
[MIT license](LICENSE.md), through the existing pure-Go wazero runtime. This does
not require a browser, JavaScript runtime, native library or cgo.

- Source: <https://github.com/zeux/meshoptimizer>
- Release: `v1.3`
- Revision: `9e1f07b159d3cb777f1c67ed31fc11fd117986f4`
- Official distribution: [js/meshopt_simplifier.js](https://github.com/zeux/meshoptimizer/blob/9e1f07b159d3cb777f1c67ed31fc11fd117986f4/js/meshopt_simplifier.js)
- JS SHA-256: `c3098ee4cb4fc242b84f064c88898e76e44bf58b0e1f693507f323c08cdbb5ed`
- Embedded WASM: `internal/model3d/meshopt_simplifier.wasm`, 40,919 bytes
- WASM SHA-256: `a357a388a66eb7b039d888c8f44e3de1fd23c1e82f4ad19d89f48f080340e9b2`

To reproduce the embedded file, download the pinned JS distribution and run
`python -X utf8 tools/extract_meshopt.py <downloaded-file>`. The extractor verifies
the source checksum and decodes the official `unpack` representation without
executing JavaScript. The binary is registered in
[repository-exceptions.json](../../references/repository-exceptions.json).

The integration follows the upstream `simplify` wrapper's allocator and ABI and
the [mesh simplification guidance](https://github.com/zeux/meshoptimizer/blob/9e1f07b159d3cb777f1c67ed31fc11fd117986f4/README.md#mesh-simplification).
It uses `meshopt_simplify`, not triangle subsampling or the topology-discarding
sloppy mode. Index-defined attribute seams and per-primitive material boundaries
are retained. The 1% relative geometry error limit takes priority over the target
of 12,000 triangles; complex or disconnected geometry can retain more triangles.

Only interactive frames use these indices and a bounded raster size. Settled
views render all original triangles, and exports preserve original GLB bytes.
The immutable LOD holds extra indices into existing vertex arrays; the temporary
WASM instance and its memory are closed after preparation. No source models or
model textures are bundled with this component.
