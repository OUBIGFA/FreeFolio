# OpenTV design & algorithm adaptation

FreeFolio adapts selected node-graph and Agent UI patterns from
[nexu-io/opentv](https://github.com/nexu-io/opentv) at commit
`c8e0ce89b9105e8127dc40aee9dccb81e7f47744` (with Agent execution edge-case
follow-up reviewed at `5f24d3f4cc9ce211b54f8f5ab9b2f35368ca58e4`), under the [Apache License 2.0](LICENSE)
(with its upstream [NOTICE](NOTICE) preserved). All adapted behaviors are
implemented natively in pure Go + MyGo with no React, Electron, Node.js,
hosted billing, telemetry, or proprietary sidecar code included.

| OpenTV reference | FreeFolio native implementation |
| --- | --- |
| `web/src/components/canvas/edges/SemanticEdge.tsx`, `FlowingConnectionLine.tsx` | Arrowless cubic Bezier AI node links, running/selected/dragging flowing pulses, and hover/selected semantic slot badge (`internal/editor/board_ai_graph.go`) |
| `web/src/components/canvas/QuickConnectMenu.tsx`, `shared/canvas-graph.ts` (`computeQuickSpawnPosition`, `findDownstreamNodeIds`, `markDownstreamStale`, `computeCompactAutoLayout`) | Port-click quick-connect menu with non-overlapping placement, downstream stale tracking and rerun controls, downstream run, A/B node branching, and barycenter-ordered auto-layout (`internal/whiteboard/ai.go`, `internal/whiteboard/arrange.go`, `internal/editor/board_ai.go`, `internal/editor/board_ai_card.go`, `internal/editor/board_ai_graph.go`, `internal/editor/board_ai_view.go`) |
| `web/src/components/canvas/MultiSelectBar.tsx`, `web/src/components/drawers/NodeListDrawer.tsx` | Floating multi-node AI selection toolbar (align, distribute, auto-layout, batch run, duplicate, delete) and active canvas node list tab inside the AI sidebar (`internal/editor/board_ai_view.go`) |
| `web/src/components/agent/AgentPanel.tsx`, `ExecutionTimeline.tsx`, `SessionDrawer.tsx` | OneBot queued follow-ups while running (inline edit, send now, remove), slash command picker (`/plan`, `/compact`, `/clear`, `/new`, `/export`, `/board`), `@` mention picker (documents, whiteboard nodes, other spaces), plan-only read-only mode, whiteboard selection indicator & step node locate button, collapsible long user prompts with turn duration & timestamps, pinned / cross-space session history, fallback `reasoning_effort` recovery for unknown/custom models, and strict per-space mid-run send / cancel isolation (`internal/agent/agent.go`, `internal/agent/recovery.go`, `internal/app/qa.go`, `internal/app/qaview.go`, `internal/app/onebotconversation.go`, `internal/app/onebot_agent_ux.go`, `internal/app/onebothistory.go`) |
