# Bob

The whiteboard's Bob 3D modeling node runs the official, unmodified Bob
static binary as a separate process. FreeFolio does not bundle, modify or
redistribute the program; it is downloaded on request from the GitHub release
and verified against the published SHA-256 digest. The initial digest is in
[bob.json](../manifests/bob.json). Usage, parameters and platform runtime
requirements are in [Bob 3D modeling](../../docs/bob-3d.md).

- Project: <https://github.com/Bndrwe/bob>
- Current pinned release: `v1.0.1`, tag commit `5cb7dc1f640704612fa0dd576ab11752f8ec91ab`
- License: [MIT](LICENSE.txt), Copyright (c) 2026 Andrew

FreeFolio's integration code (`internal/localresource/bob.go`,
`internal/agent/bob.go`, `internal/model3d/bob.go`,
`internal/editor/board_bob.go`, `internal/app/whiteboard_bob.go`) is written
independently in Go; no Bob source files are copied. CLI options, JSON report
fields and platform execution rules (WSL on Windows, Docker with QEMU on Apple
Silicon) were verified against the tagged release's `src/cli.rt`,
`tools/install.ps1` and the official release binary. Updates use the SHA-256
digest provided by GitHub for the matching stable release asset.
