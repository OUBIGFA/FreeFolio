# AutoRemesher

The whiteboard's quad retopology node runs the official, unmodified
AutoRemesher 1.2.0 release as a separate process. FreeFolio does not bundle,
modify or redistribute the program; it is downloaded on request from the
GitHub release and checked against the published SHA-256 digests recorded in
[autoremesher.json](../manifests/autoremesher.json). Usage, parameters and
limits are in [Quad retopology](../../docs/retopology.md).

- Project: <https://github.com/huxingyi/autoremesher>
- Release: `1.2.0`, tag commit `d9ef96bd72f0b134dd7e51acf5904f32a5679704`
- License: [MIT](LICENSE.txt), Copyright (c) 2026 Dust3D Project

FreeFolio's integration code (`internal/localresource/remesh.go`,
`internal/model3d/obj.go`) is its own; no AutoRemesher source is copied. The
command-line options, ranges and output format were read from the tag's
`src/main.cpp` and `src/mainwindow.cpp`.

## Components of the official release

At the tag, the source tree vendors QtAwesome, QtWaitingSpinner, Eigen,
isotropicremesher (MIT), meshoptimizer (MIT) and Intel TBB (Apache-2.0), and
embeds tinyobjloader (MIT). The Windows package also ships Qt 5 libraries and
plugins (LGPL-3.0) and the Microsoft Visual C++ runtime. These files come with
the official package under their own terms. The tag's `ACKNOWLEDGEMENTS.html`
still lists libraries used before the 1.0.0 relicensing, such as CoMISo,
libQEx and CGAL; they are not in the 1.2.0 source tree.
