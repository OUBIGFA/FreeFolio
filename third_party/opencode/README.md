# OpenCode native file tools

Source: [anomalyco/opencode](https://github.com/anomalyco/opencode), MIT,
Copyright (c) 2025 opencode.
Pinned revision: `7457139e5c4c85062e88607b4b4636780ffa73a0`.

OneBot uses native Go ports of OpenCode's actual file-edit algorithms and
model-facing tool contracts. It does not require Node, Bun, a web view or the
OpenCode process. The copyright notice is retained in [LICENSE](LICENSE).

| Upstream source at the pinned revision | FreeFolio destination | Reused behavior |
| --- | --- | --- |
| `packages/core/src/tool/plugin/edit.ts` | `internal/fileedit/edit.go`, `internal/agent/edit.go` | `edit(path, oldString, newString, replaceAll)`, matching tiers, ambiguity checks, LF/CRLF mapping, region line alignment, miss hints |
| `packages/util/src/patch.ts` | `internal/fileedit/patch.go` | Envelope/heredoc parser, add/update/delete/move hunks, context/EOF matching, BOM and trailing newline handling |
| `packages/core/src/tool/plugin/patch.ts` | `internal/agent/edit.go` | `patch(patchText)`, prepare the complete batch before mutation, sequential updates to a path |
| `packages/core/src/tool/patch.txt` | `internal/agent/edit.go` | Full upstream model-facing patch description |
| `packages/core/src/tool/plugin/read.ts` | `internal/agent/edit.go` | `read(path, offset, limit)` and numbered text results |
| `packages/core/src/tool/plugin/write.ts` | `internal/agent/edit.go` | `write(path, content)` and preference for local edits |
| `packages/core/test/patch.test.ts` | `internal/fileedit/testdata/opencode-patch.json` | 89 invocations recorded from the upstream tests and original parser/deriver |
| `packages/core/test/tool-edit.test.ts` | `internal/fileedit/testdata/opencode-edit.json` | 36 matching fixtures executed against the upstream edit helpers, including one additional CJK/emoji fixture |
| `packages/ai/src/cache-policy.ts` | `internal/agent/cache_policy.go` | Automatic Anthropic Messages and Claude/OpenRouter gateway prompt-caching breakpoints on system, tools, and recent turns |
| `packages/core/src/model-retry.ts` | `internal/agent/retry.go` | `Retry-After` / `Retry-After-Ms` header parsing and jittered exponential backoff for 429/503 rate limits |
| `packages/core/src/tool-output.ts` | `internal/agent/tool_output.go` | Oversized tool-output spillover to `onebot/tool-outputs/` and paginated `read_tool_output` read-back |
| `packages/core/src/tool/plugin/question.ts` | `internal/agent/question.go`, `internal/app/onebot_enhancements.go` | Interactive `question` clarification tool with single/multi-select options and custom input |
| `packages/core/src/tool/plugin/todo.ts` | `internal/agent/todo.go`, `internal/app/onebot_enhancements.go` | Multi-step `todowrite` progress checklist tool and collapsible task bar |
| `packages/core/src/tool/plugin/session-search.ts` | `internal/agent/history_search.go`, `internal/app/onebot_enhancements.go` | Past-conversation `search_history` tool excluding the active session |
| `packages/core/src/config/plugin/instruction.ts`, `packages/core/src/config/plugin/command.ts` | `internal/app/onebot_instructions.go` | Space-level `.freefolio/instructions.md` injection and custom Markdown `/` slash command templates (`$ARGUMENTS`) |

`internal/fileedit/opencode_test.go` compares the Go implementation to these
recorded upstream results. Tests need no network or JavaScript runtime. The
source hashes are recorded in `third_party/manifests/upstreams.json`.

The pinned update preserves the file tools and reasoning variants used here.
Upstream delegates retry scheduling to the shared AI package. FreeFolio retains native tool permissions,
local review and the 15-minute cap on provider-requested delays.

The dev revision preserves trailing blank lines in patches, normalizes
Unicode for fallback context matching, and avoids unnecessary line alignment
for uniform line endings. The Go port retains its mixed-ending safeguards.
The models.dev v2 reasoning adapter reads declared support, effort, budget
and toggle metadata alongside the earlier reasoning options.

The current source also informs nearby line suggestions for a failed edit and
input-window and spending-limit errors from `packages/ai/src/provider-error.ts`. Suggestions never
authorize a replacement. The recorded fixtures remain the compatibility baseline.
See `internal/fileedit/opencode_test.go` and `internal/agent/service_boundary_test.go`.

## Native host adaptations

- Missing or ambiguous matches produce an error before any edit is staged for
  review. FreeFolio retains its workspace checks and local approval flow.
- Tool mutations are applied to an isolated snapshot. User acceptance or the
  selected direct-edit mode commits through FreeFolio's document engine, history
  checkpoint and atomic save. Tool output states that files are not yet saved.
  Accepted changes are merged line by line into the file's latest content, so a
  closed or switched document still applies, like OpenCode reading the live
  file at commit time. A reviewer can keep the live text or apply the proposal
  at conflicting ranges. Undo uses the actual saved transaction.
- The host resolves only the user's selected document paths. Reading references
  does not grant write access. Selection mode exposes only that excerpt under
  its document path. File deletion/rename is parsed by the upstream engine but
  denied by this content-edit scope; it is not reinterpreted as text deletion.
- File size is bounded to 8 MiB. A line-alignment matrix over 16 million cells
  returns an explicit request to split the edit; matching semantics do not
  silently change. Go uses rune offsets for the upstream one-to-one Unicode
  matching and byte strings for exact file contents.
- Read handles selected text snapshots; existing FreeFolio attachment handling
  supplies binary image/PDF/media input. OpenCode's machine/environment routing,
  terminal, formatter/LSP, external-directory permissions and plugin runtime
  are not needed by this document-edit feature and are not embedded.
- `internal/editor/aifileedit.go` maps the resulting Markdown differences into
  native blocks, preserving unchanged structures and local identity. Its
  transaction representation is never exposed as a model response protocol.

## Conversation layout reference

The original FreeFolio Q&A timeline remains the interface. The compact composer,
combined provider/model menu and inline expandable file review follow these
MIT OpenCode desktop sources at the original layout revision `85951cb08614dfe6443905552cae49d59d2d6615`:

- `packages/app/src/composer/composer.tsx`
- `packages/app/src/composer/editor/quote-comment.tsx`
- `packages/app/src/session/timeline/message-timeline.tsx`
- `packages/session-ui/src/components/session-review.tsx`

These are interaction/layout references, rebuilt with the existing native
MyGo controls; no React/Solid component or web runtime is included.

## Reasoning options

OneBot and the whiteboard use a native Go adaptation of the provider variants in [packages/core/src/variant.ts](https://github.com/anomalyco/opencode/blob/48847441809689c7e1362a3ac657a4d7a0034fa7/packages/core/src/variant.ts). The adapter distinguishes effort levels, token budgets and on/off controls. Account and model metadata take precedence. The implementation and provider payload tests are in `internal/agent/reasoning*.go` and `internal/agent/node_parameters*.go`. The MIT license above applies to this source as well.
