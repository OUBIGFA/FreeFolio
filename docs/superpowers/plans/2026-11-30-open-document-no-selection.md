# 打开文档不自动选中内容 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 打开普通文档后保持未聚焦、未选中，直到用户明确操作文档。

**Architecture:** 在文件浏览的普通文档打开入口移除自动 `RequestFocus`，保留编辑器内部光标、滚动和撤销状态。新建文档、插入图片说明、搜索/书签定位以及分屏操作等明确操作继续由现有代码请求焦点。

**Tech Stack:** Go 1.27.3、MyGo `ui.Tester`、FreeFolio `internal/app`。

**Spec:** `docs/superpowers/specs/2026-11-30-open-document-no-selection-design.md`

## Global Constraints

- 采用最小充分改动，不引入新依赖或重构。
- 不清除内部光标位置、阅读位置或撤销历史。
- 不改变白板、PDF、数据库和源代码模式的专用焦点策略。
- Windows UI 验证使用无窗口 `ui.NewTester`；不操作用户当前桌面。

## Review Focus

- 文件浏览普通文档首帧保持未聚焦；由 `TestSystemOpenDoesNotFocusDocument` 覆盖。
- 首块为图片时不显示自动图片强调；由同一测试通过 `!Focused()` 与首帧回归覆盖。
- 明确请求焦点的新建文档行为不回归；由现有 `TestNewDocument`/相关测试继续覆盖。
- 分屏操作仍能请求焦点；由现有多选分屏和分屏测试继续覆盖。

---

### Task 1: 移除普通文档打开时的自动焦点并添加回归

**Files:**
- Modify: `internal/app/filemode.go`，移除文件浏览普通文档打开后的无条件 `RequestFocus`。
- Test: `internal/app/openfile_test.go`，新增文件浏览打开后未聚焦回归。

**Interfaces:**
- Consumes: 现有 `openLooseFile`, `newTestApp`, `settle`。
- Produces: 文件浏览打开普通文档后 `Editor.Focused()` 为 false 且 `RequestFocus` 为 false；用户后续显式操作仍可获得焦点。

- [ ] **Step 1: 写失败回归测试**

  在 `internal/app/openfile_test.go` 对外部 Markdown 文件调用 `a.openSystemFile` 并稳定一帧，断言 `!a.doc.ed.Focused()`、`!tt.Focused("文档")` 且 `!a.doc.ed.RequestFocus`；文件内容包含首块图片和普通文本，覆盖图片自动强调和文字焦点。

- [ ] **Step 2: 运行目标测试确认按预期失败**

  运行：`CGO_ENABLED=0 go test ./internal/app -run 'TestSystemOpenDoesNotFocusDocument' -count=1 -v`

  预期：新增测试因文件浏览入口仍设置 `RequestFocus` 而失败。

- [ ] **Step 3: 实施最小修复**

  删除文件浏览普通文档打开入口的无条件 `RequestFocus = true`。不修改 `newDoc`、复制文档、批量分屏、文件模式显式编辑入口和 `focusPane(..., true)`。

- [ ] **Step 4: 运行目标测试确认通过**

  重跑同一目标测试，预期新增测试通过且现有相关测试不失败。

- [ ] **Step 5: 运行完整验证**

  运行 `gofmt -l .`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test ./...`、`CGO_ENABLED=0 GOOS=windows go build ./...` 和 `CGO_ENABLED=0 GOOS=linux go build ./...`。
