# Freehand runtime patterns

Source: [microsoft/FreeHand](https://github.com/microsoft/FreeHand), MIT,
Copyright (c) Microsoft Corporation.
Pinned revision: `67a968330f376e5b3791e2778caf27cd908c5781`.

Compaction logic in Freehand is adapted from [badlogic/pi-mono](https://github.com/badlogic/pi-mono),
MIT, Copyright (c) 2026 Earendil Inc. (retained in [PI-MONO-LICENSE](PI-MONO-LICENSE)).

OneBot retains FreeFolio's pure Go + MyGo runtime, read-only `internal/spacefs`
tools, and isolated snapshot file-editing tools (`internal/agent/edit.go`). Only
the selected runtime capabilities below are adapted into native Go:

| Upstream source at the pinned revision | FreeFolio destination | Reused behavior |
| --- | --- | --- |
| `src/freehand/runtime/compaction.py` | `internal/agent/compaction.go` | Cut-point selection preserving tool call/result pairs, structured summary prompts, overflow error matching, summary token-reduction check |
| `src/freehand/runtime/agent.py` | `internal/agent/recovery.go`, `internal/agent/agent.go` | Dangling tool-pair repair, empty-reply retry, cross-model reasoning/image error stripping, controlled context pruning recovery, `prompt_cache_key` session hint |
| `src/freehand/meter.py` | `internal/app/onebotmeter.go` | Context window occupancy, cached token reporting, and manual/auto compaction state |

## Excluded upstream components

- Python runtime, `bash` shell execution, and POSIX process-group management.
- Freehand desktop app, web UI, ACP server, and MCP subprocess hosting.
- Microsoft brand assets, model icons, and third-party telemetry/favicon requests.
