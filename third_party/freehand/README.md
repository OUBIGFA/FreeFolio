# Freehand runtime patterns

Source: [microsoft/FreeHand](https://github.com/microsoft/FreeHand), MIT,
Copyright (c) Microsoft Corporation.
Pinned revision: `4bfb4f83f31cbc080b4df2388724be999de60efa`.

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
| `src/freehand/suggestions.py` | `internal/agent/suggest.go`, `internal/app/onebot_enhancements.go` | Opt-in lightweight next-turn prompt suggestion generator with single-line cleanup and Tab acceptance |

The current revision distinguishes token overflow from attachment-size
errors, preserves images on transient failures, and stops automatic retries
on explicit provider quota, billing, authorization and request failures.
The overflow matcher accepts additional provider messages for prompt size
and token limits. Summary failures distinguish empty replies, tool requests,
refusals and incomplete output. Turning off suggestions cancels pending
requests and clears displayed suggestions. The native client uses its own
session and retry state. It ignores malformed usage fields without discarding
completed replies. This is covered by
`TestResponsesKeepTextWithMalformedUsage`. Gateway pricing remains outside
the adopted scope. For additional provider error codes,
see the [OpenCode source mapping](../opencode/README.md).

## Excluded upstream components

- Python runtime, `bash` shell execution, and POSIX process-group management.
- Freehand desktop app, web UI, ACP server, and MCP subprocess hosting.
- Microsoft brand assets, model icons, and third-party telemetry/favicon requests.
