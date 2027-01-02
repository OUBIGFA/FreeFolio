# Ramo mind map

[Ramo 0.20.2](https://github.com/wang5333/ramo/releases/tag/0.20.2) at [8c159e8816fb75bd7621252c737eab36247b625b](https://github.com/wang5333/ramo/tree/8c159e8816fb75bd7621252c737eab36247b625b) offers MIT or Apache-2.0 licensing. FreeFolio uses the [MIT license](LICENSE), copyright 2026 千枝 · Ramo 的贡献者 (the Ramo contributors).

| Upstream reference | Native Go adaptation |
| --- | --- |
| `crates/layout/src/engine.rs` | `internal/mindmap/layout.go` measures visible subtrees before positioning topics. Two-sided maps balance branch height while keeping both sides populated. Organization charts, indented trees and vertical timelines use the same measured nodes. |
| `crates/layout/src/only.rs`, `crates/desktop/src/filtering.rs` | `internal/editor/mindmap_search.go` and `internal/mindmap/mindmap.go` keep matching branches and open their ancestors temporarily. |
| `crates/desktop/src/canvas_focus.rs`, `crates/desktop/src/search.rs` | The map emphasizes the path to the current node and cycles through matching document blocks in source order. |
| `crates/desktop/src/overview.rs` | `internal/mindmap/overview.go` maps the visible tree and viewport to a shared miniature, holding the starting scale during a drag. |

The editor keeps ownership of document blocks, edits, read-only checks and undo. All features use the existing MyGo canvas. Source hashes are recorded in [the upstream manifest](../manifests/upstreams.json).
