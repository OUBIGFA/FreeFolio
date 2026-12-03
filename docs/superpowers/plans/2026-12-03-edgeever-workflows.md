# Navigation and Complete Note Workflows Implementation Plan

**Goal:** Deliver the approved navigation and high/medium workflow improvements, font styles, outline controls and responsive long-document minimap.

**Architecture:** Keep the native Go/MyGo application and Markdown files. Use existing panel hosts, committed-document snapshots, search index, atomic writes, import preview and trash-backed recovery. EdgeEver is a behavior reference only; do not copy its AGPL implementation.

**Scope:** Approved in the conversation on 2026-12-03: all layout/sidebar recommendations and high/medium workflows. ACP, hosted publishing, public forms and mobile apps remain out of scope. Final installer includes all changes present in the working tree.

## Decisions

- Normal workspace shows navigation, note list and document when their minimum widths fit; otherwise navigation and list share one sidebar, retaining two columns. Opening OneBot or splits reserves their width before choosing three columns.
- A collapsed sidebar leaves a narrow rail; full focus mode hides the rail too. Keep keyboard access, tooltips, left/right placement, files mode, pins, favorites and cross-space operations.
- List search, folder/tag scope, preview/compact density, sorting, selection and bulk actions use existing document identities. No filesystem reads from View.
- Merge creates a new note with sources and copied/rewritten attachments; originals remain by default. Read-only and external-change protections apply.
- Platform clipping identifies the chosen page/post and reports incomplete captures; existing generic extraction remains fallback for other pages.
- Publishing creates a preview copy with inline formatting and rendered diagrams. Remote image publication requires an explicit configured destination and user action; ordinary copy does not silently publish files.
- Image/poster output uses editable template settings and previews without introducing a separate application/runtime.
- Import adapters cover ENEX, flomo, Joplin and Notion exports using the existing preview/cancel/continue mechanism.
- Whole-space backups have manifests, integrity checks, optional password encryption, retention and restore preview; restoration uses a new directory rather than overwriting an active space.
- User's sample Markdown is read only for performance measurement; no content or local path is committed.

## Execution checklist

- [x] 1. Reproduce minimap initialization and cache invalidation; fix outline icon direction and raise sidebar size limit; verify targeted behavior and measurements
- [x] 2. Enumerate real font styles, expose weight choices and apply/persist/preview them for interface and body fonts; verify OPPOSans and preference migration
- [x] 3. Implement responsive navigation rail and three/two-column workspace with note list, contextual search/filter/sort, tags and bulk actions
- [x] 4. Implement source-preserving note merge and unified tag management
- [x] 5. Implement platform clipping adapters, capture completeness and post-save organization
- [x] 6. Implement styled publishing copy and image/poster template previews and output
- [x] 7. Implement format-specific migration adapters and preview behavior
- [x] 8. Implement whole-space backup/restore center with scheduling, integrity, encryption and retention
- [x] 9. Update product docs, UI rules, local project rules and provenance; review implementation against the full approved scope
- [x] 10. Run formatting, vet, full tests, Windows/Linux builds, extension checks, repository checks and native snapshots; fix failures
- [ ] 11. Commit and push controlled changes, build unified Windows installer, verify installer/hash/build-info and report actual validation limits

## Validation focus

- Layout transitions must preserve open document, selection, scroll, widths, unsaved edits and split state
- Font variants must refer to installed real faces, with correct cancellation and missing-face behavior
- Minimap must not force full text shaping or rebuild on every frame; scrolling and document edits stay correct
- Imports/merges/backups preserve non-ASCII paths, attachments and source data; unsafe archive paths and changed files are rejected
- Publishing cancellation, unsupported blocks and missing images cannot silently produce incomplete output

## Progress

- Baseline: clean working tree at task start; MyGo v0.11.1 matches latest stable checked at task start
- Found: outline close button uses a fixed right chevron regardless of OutlineLeft
- Found: font picker exposes FontFamilies only; styles are not represented in its saved choice

- Review: author review as requested, no subagents; addressed missing caption space, database-view discoverability, unsafe import outputs, stale publishing previews and font face metadata
- Verification: full Go suite passed; Windows/Linux builds passed; extension 24 tests and typecheck/package passed; 31 repository checker behavior tests passed; final source revision checks remain below
- Scope detail: backup snapshots cover saved workspace files, not external original-location attachments or app credentials; limits are visible in the workflow documentation

- Final verification: full Go suite passed after list keyboard fix; vet, formatting and Windows/Linux builds passed; extension typecheck, 24 tests and ZIP passed; 31 repository behavior tests and staged repository check passed
- Delivery step 11 is recorded by the final build-info and local validation report after packaging, so the tracked source does not change during the installer build
