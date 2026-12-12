# Designme.dev (designme-dev) Design & Interaction Reference

- **Upstream**: https://github.com/bydesignme/designme-dev
- **License**: MIT (`LICENSE`)

FreeFolio implements the following design and interaction patterns natively in pure Go + MyGo (without importing any HTML, CSS, JavaScript, React, or Astro code, and without importing any non-MIT photography, AI-generated portraits, or third-party brand trademarks listed in upstream `NOTICE.md`):

1. **Markdown Paper Contrast & Inline Rewrite Diff**:
   - WCAG 4.5:1 + APCA Lc 60 contrast calibration for light/dark document paper palettes (`internal/app/theme.go`).
   - Inline word/grapheme-level strikethrough/addition rewrite diff and view mode toggle (`inline-text-diff` / `rewrite-toolbar`, implemented in `internal/app/onebotdiff.go` & `internal/app/oneboteditview.go`).
2. **Whiteboard AI Workflow Run Feedback**:
   - Execution pulse along active Bézier wires and completed-wire highlighting (`automation-canvas`, implemented in `internal/editor/board_ai_graph.go`).
   - Bottom workflow run drawer with Steps waterfall, Logs, and Step Data inspection (`run-drawer` / `trace-view`, implemented in `internal/editor/board_ai_run_drawer.go`).
   - Compact live workflow status pill with bottom progress track (`status-pill`, implemented in `internal/editor/board_ai_run_drawer.go`).
   - Image-generation waiting placeholders, failed-node quick retry, and one-click "Use as reference" flow (`image-generation`, implemented in `internal/editor/board_ai_card.go`, `internal/editor/board_ai_view.go`, `internal/editor/board_ai_error.go`, `internal/editor/board_ai.go`).
3. **OneBot Conversation Panel**:
   - Collapsible live reasoning trail with duration tracking (`reasoning-trail` / `thinking`, implemented in `internal/app/qa.go`, `internal/app/qarows.go`, `internal/app/qaview.go`).
   - Tool-call timing and inspectable argument/result details (`tool-call`, implemented in `internal/app/qaview.go`).
   - Context meter breakdown popover with stacked composition bar (`context-meter`, implemented in `internal/app/onebotmeter.go`).
   - Grouped, searchable model picker popover with capability badges and reasoning effort control (`model-picker`, implemented in `internal/app/onebotconversation.go`).
   - Quoted excerpt accent bar in citation hover card and compact source summary (`citation-hover-card` / `source-stack`, implemented in `internal/app/qacitations.go`).
