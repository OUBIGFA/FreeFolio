# Bob

The whiteboard's Bob 3D modeling node runs the official, unmodified Bob 0.1.9
static binary as a separate process. FreeFolio does not bundle, modify or
redistribute the program; it is downloaded on request from the GitHub release
and verified against the published SHA-256 digest recorded in
[bob.json](../manifests/bob.json). Usage, parameters and platform runtime
requirements are in [Bob 3D modeling](../../docs/bob-3d.md).

- Project: <https://github.com/Bndrwe/bob>
- Release: `v0.1.9`, tag commit `dfaadbf5f467db732e067873fd21637b49306a14`
- License: [MIT](LICENSE.txt), Copyright (c) 2026 Andrew

FreeFolio's integration code (`internal/localresource/bob.go`,
`internal/agent/bob.go`, `internal/model3d/bob.go`,
`internal/editor/board_bob.go`, `internal/app/whiteboard_bob.go`) is written
independently in Go; no Bob source files are copied. CLI options, JSON report
fields and platform execution rules (WSL on Windows, Docker with QEMU on Apple
Silicon) were verified against the tagged release's `src/cli.rt`,
`tools/install.ps1`, `tools/install.sh` and `tools/mcp/bob-mcp.py`.
