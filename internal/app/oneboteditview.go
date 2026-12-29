package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func (ob *qaState) oneBotScopeView(c *ui.Context) {
	ui.Row(c.Key("scope")).Gap(8).Wrap().Children(func() {
		label := i18n.T("选择修改范围")
		if task := ob.editTask; task != nil {
			label = oneBotScopeLabel(task.Scope)
		}
		chrome.MenuButton(c.Key("choose"), label, func(m *ui.Menu) {
			for _, scope := range []string{"selection", "section", "document", "documents", "new"} {
				if m.Item(oneBotScopeLabel(scope)).Chosen() {
					if ob.editTask != nil && ob.editTask.Running {
						return
					}
					if scope == "documents" {
						ob.editScope = scope
						ob.editDocumentsOpen = true
					} else {
						ob.beginOneBotEdit(scope)
					}
				}
			}
		})
		before := ob.host.preferences().AI.Direct
		chrome.InlineSwitch(c.Key("direct"), &ob.host.preferences().AI.Direct, i18n.T("直接修改"))
		if before != ob.host.preferences().AI.Direct {
			ob.host.savePrefs()
		}
	})
	ui.Row(c.Key("candidate-count")).Gap(12).Children(func() {
		ui.Text(c, i18n.T("候选数量"))
		n := ob.editCount
		if n < 1 {
			n = 1
		}
		value := fmt.Sprint(n)
		chrome.Combobox(c.Key("count"), &value, []string{"1", "2", "3", "4", "5"}, 70, "")
		fmt.Sscan(value, &ob.editCount)
		if chrome.Button(c.Key("three"), i18n.T("提供三个方案")).Clicked() {
			ob.editCount = 3
			ob.host.preferences().AI.Direct = false
			ob.host.savePrefs()
		}
	})
	if ob.editScope == "new" {
		chrome.TextInput(c.Key("new-path"), &ob.editNewPath).Placeholder("New document.md").Label(i18n.T("新文档路径"))
	}
	if task := ob.editTask; task != nil && len(task.Targets) > 0 {
		paths := map[string]bool{}
		for _, target := range task.Targets {
			paths[target.Path] = true
		}
		var names []string
		for p := range paths {
			names = append(names, p)
		}
		slices.Sort(names)
		ui.Text(c, strings.Join(names, " · ")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	if ob.editDocumentsOpen {
		chrome.TextInput(c.Key("find-doc"), &ob.editDocQuery).Placeholder(i18n.T("搜索文档"))
		for _, node := range ob.host.docNodes() {
			if !strings.Contains(strings.ToLower(node.Path), strings.ToLower(ob.editDocQuery)) {
				continue
			}
			checked := slices.Contains(ob.editPaths, node.Path)
			if ui.Checkbox(c.Key(node.Path), &checked, node.Path).Changed() {
				if checked {
					ob.editPaths = append(ob.editPaths, node.Path)
				} else {
					ob.editPaths = slices.DeleteFunc(ob.editPaths, func(p string) bool { return p == node.Path })
				}
			}
		}
		if chrome.Button(c.Key("confirm-docs"), i18n.T("使用选定文档")).Clicked() {
			ob.beginOneBotEdit("documents")
			ob.editDocumentsOpen = false
		}
	}
}

func oneBotScopeLabel(scope string) string {
	switch scope {
	case "selection":
		return i18n.T("选中文字")
	case "section":
		return i18n.T("当前章节")
	case "documents":
		return i18n.T("选定多篇文档")
	case "new":
		return i18n.T("创建新文档")
	default:
		return i18n.T("整篇文档")
	}
}
func oneBotChangeStatus(s string) string {
	switch s {
	case "saved":
		return i18n.T("已保存")
	case "applied":
		return i18n.T("已应用，等待保存")
	case "kept":
		return i18n.T("已保留当前内容")
	case "rejected":
		return i18n.T("已拒绝")
	case "reverted":
		return i18n.T("已回退")
	case "conflict":
		return i18n.T("原文已变化")
	case "stale":
		return i18n.T("方案已过期")
	default:
		return i18n.T("待审阅")
	}
}

func (ob *qaState) oneBotChangeView(c *ui.Context, task *oneBotTask, candidate, index int, ch *oneBotChange) {
	t := c.Theme()
	ui.Column(c.Key("change")).Children(func() {
		ui.Row(c.Key("change-head")).Gap(8).Padding(8, 12).AlignItems(ui.Center).
			Background(t.Text.Alpha(0.02)).Children(func() {
			ui.Icon(c, iconFile).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, oneBotChangeTitle(ch)).FontSize(12).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
			statusInk := t.TextMuted
			switch ch.Status {
			case "saved":
				statusInk = t.Success
			case "conflict", "stale":
				statusInk = t.Danger
			}
			ui.Text(c, oneBotChangeStatus(ch.Status)).FontSize(11.5).FontWeight(500).TextColor(statusInk).NoWrap().Shrink(0)
		})
		if ch.Explanation != "" {
			ui.Text(c, ch.Explanation).FontSize(12).TextColor(t.TextMuted).LineHeight(1.45).Padding(8, 12, 4, 12)
		}
		if len(ch.Diff) == 0 && !oneBotFileOp(ch) {
			before := ""
			for _, target := range task.Targets {
				if target.ID == ch.TargetID {
					before = target.Markdown
					break
				}
			}
			after := ch.Operation.Text
			if ch.Operation.Kind == "replace_file" {
				before, after = ch.FileBefore, ch.FileAfter
			}
			if ch.NewText != "" {
				after = ch.NewText
			}
			ch.Diff = history.Diff(strings.Split(before, "\n"), strings.Split(after, "\n"))
		}
		ui.Column(c.Key("diff-lines")).Padding(4, 0).Children(func() {
			if !task.DiffLineMode {
				blocks := buildInlineDiffBlocks(ch.Diff)
				for i, blk := range blocks {
					spans := inlineDiffSpans(t, blk.segments)
					ui.Box(c.Key(i)).Padding(4, 12).Children(func() {
						ui.RichText(c, spans...).FontSize(12.5).LineHeight(1.55)
					})
				}
				return
			}
			for i, line := range ch.Diff {
				prefix := "  "
				ink := t.Text
				fill := ui.Color{}
				switch line.Op {
				case history.Added:
					prefix = "+ "
					ink = t.Success
					fill = t.Success.Alpha(0.09)
				case history.Removed:
					prefix = "− "
					ink = t.Danger
					fill = t.Danger.Alpha(0.08)
				}
				ui.Box(c.Key(i)).Background(fill).Padding(4, 12).Children(func() {
					ui.Text(c, prefix+line.Text).FontSize(12.5).LineHeight(1.5).TextColor(ink)
				})
			}
		})
		if ch.Error != "" {
			ui.Text(c, ch.Error).TextColor(t.Danger).FontSize(12).Padding(4, 12)
		}
		ui.Row(c.Key("change-actions")).Wrap().Gap(8).Padding(8, 12).AlignItems(ui.Center).Children(func() {
			if !oneBotFileOp(ch) && quietOneBotAction(c, "locate", i18n.T("定位原文")).Clicked() {
				if sp, rel := ob.oneBotPathSpace(task, ch.Path); sp != nil {
					ob.host.openAnywhere(sp.ID, rel)
				}
				if ob.host.activeDocument() != nil {
					if start, end, err := ob.host.activeDocument().ed.ResolveEdit(ch.Operation.Target); err == nil {
						ob.host.activeDocument().ed.SetSelection(start, end)
						ob.host.activeDocument().ed.RequestFocus = true
					}
				}
			}
			if ch.Status == "applied" && quietOneBotAction(c, "save", i18n.T("重试保存")).Clicked() {
				ob.retryOneBotSave(task, ch)
			}
			ui.Spacer(c)
			if ch.Status == "pending" {
				if quietOneBotAction(c, "reject", i18n.T("拒绝这处")).Disabled(task.Applying).Clicked() {
					task.review, task.Error, ch.Error = nil, "", ""
					ch.Status = "rejected"
					ob.keepOneBotTask(task)
				}
				if oneBotApplyButton(c, "accept", i18n.T("应用这处")).Disabled(task.Applying).Clicked() {
					if err := ob.applyOneBotCandidate(task, candidate, index); err != nil {
						task.Error = err.Error()
					}
				}
			}
		})
	})
}

func (ob *qaState) oneBotConflictView(c *ui.Context, task *oneBotTask) {
	r, t := task.review, c.Theme()
	conflict := r.conflict
	ui.Column(c.Key("conflict")).Gap(6).Padding(8, 12).Background(t.Danger.Alpha(0.05)).Children(func() {
		ui.Text(c, conflict.Error()).FontSize(12.5).FontWeight(600).TextColor(t.Danger).Selectable()
		ui.Text(c, i18n.T("选择此文件所有冲突处的内容，其他修改照常合并，写入前会备份")).FontSize(12).LineHeight(1.45)
		ui.Row(c.Key("actions")).Gap(6).Wrap().Children(func() {
			if quietOneBotAction(c, "keep", i18n.T("保留当前内容")).Clicked() {
				ob.resolveOneBotConflict(task, false)
			}
			if oneBotApplyButton(c, "force", i18n.T("强制应用本次修改")).Clicked() {
				ob.resolveOneBotConflict(task, true)
			}
		})
		ui.Row(c.Key("details")).Gap(6).Wrap().Children(func() {
			label := i18n.T("查看冲突内容")
			if r.showDiff {
				label = i18n.T("收起冲突内容")
			}
			if quietOneBotAction(c, "toggle", label).Clicked() {
				r.showDiff = !r.showDiff
			}
			if quietOneBotAction(c, "cancel", i18n.T("取消")).Clicked() {
				task.review, task.Error = nil, ""
				ob.keepOneBotTask(task)
			}
		})
		if r.showDiff {
			if r.diff == nil {
				base := strings.Split(conflict.before, "\n")
				mine, theirs := strings.Split(conflict.current, "\n"), strings.Split(conflict.after, "\n")
				r.diff = history.Diff(history.Prefer3(base, mine, theirs), history.Prefer3(base, theirs, mine))
			}
			ui.Text(c, i18n.T("− 当前内容    + 本次修改")).FontSize(12).TextColor(t.TextMuted)
			for i, line := range r.diff {
				if line.Op == history.Same {
					continue
				}
				prefix, ink := "− ", t.Danger
				if line.Op == history.Added {
					prefix, ink = "+ ", t.Success
				}
				ui.Text(c.Key(i), prefix+line.Text).FontSize(12.5).TextColor(ink).LineHeight(1.45).Selectable()
			}
		}
	})
}

func (ob *qaState) keepOneBotTask(task *oneBotTask) {
	if err := ob.persistOneBotTask(task); err != nil {
		task.Error = err.Error()
		return
	}
	if s := ob.sessions[task.SpaceID]; s != nil {
		for _, turn := range s.turns {
			if turn.edit == task {
				ob.saveOneBotConversation(task.SpaceID, s)
				break
			}
		}
	}
}
func (ob *qaState) restartOneBotTask(task *oneBotTask) {
	if task.Running {
		return
	}
	ob.keepOneBotTask(task)
	ob.editTask = nil
	ob.editPaths = nil
	seen := map[string]bool{}
	for _, target := range task.Targets {
		if !seen[target.Path] {
			seen[target.Path] = true
			ob.editPaths = append(ob.editPaths, target.Path)
		}
	}
	scope := task.Scope
	if scope == "selection" {
		ob.host.notify("%s", i18n.T("请重新选择需要修改的内容"))
		return
	}
	next, err := ob.captureOneBotTask(scope)
	if err != nil {
		task.Error = err.Error()
		ob.editTask = task
		return
	}
	ob.editTask = next
	ob.input = task.Instruction
	ob.focusInput = true
}

func (ob *qaState) retryOneBotSave(task *oneBotTask, ch *oneBotChange) {
	// Only the document holding the applied, unsaved change can save it.
	var d *document
	for i := range task.Targets {
		if t := task.Targets[i].doc; task.Targets[i].Path == ch.Path && t != nil && !t.closed.Load() {
			d = t
			break
		}
	}
	if d == nil {
		ch.Error = i18n.T("请重新打开文档并检查保存状态")
		return
	}
	if err := d.save(); err != nil {
		ch.Error = err.Error()
		return
	}
	ch.Status = "saved"
	ch.Error = ""
	ob.keepOneBotTask(task)
}

func (ob *qaState) revertOneBotCandidate(task *oneBotTask, candidate *oneBotCandidate) {
	seen := map[string]bool{}
	for i := len(candidate.Changes) - 1; i >= 0; i-- {
		ch := candidate.Changes[i]
		if ch.Status != "saved" && ch.Status != "applied" {
			continue
		}
		if oneBotFileOp(ch) || ch.Operation.Kind == "replace_file" {
			var err error
			if oneBotFileOp(ch) {
				err = ob.revertOneBotFileOp(task, ch)
			} else if sp, rel := ob.oneBotPathSpace(task, ch.Path); sp == nil {
				err = errors.New(i18n.T("空间已不存在"))
			} else if err = ob.oneBotRawFileFree(sp, rel); err == nil {
				if _, err = ob.writeOneBotRawFile(task, sp, rel, oneBotProposal{ch.Path, ch.FileAfter, ch.FileBefore}, nil); err == nil {
					ob.reloadOneBotFile(sp, rel)
				}
			}
			if err != nil {
				ch.Error = err.Error()
			} else {
				ch.Status, ch.Error = "reverted", ""
			}
			continue
		}
		if ch.Operation.Kind == "create_document" {
			if err := ob.revertOneBotCreation(task, ch); err != nil {
				ch.Error = err.Error()
			} else {
				ch.Status = "reverted"
				ch.Error = ""
			}
			continue
		}
		if seen[ch.Batch] {
			continue
		}
		seen[ch.Batch] = true
		var batch []*oneBotChange
		for _, other := range candidate.Changes {
			if other.Batch == ch.Batch && (other.Status == "saved" || other.Status == "applied") {
				batch = append(batch, other)
			}
		}
		fail := func(err error) {
			for _, other := range batch {
				other.Error = err.Error()
			}
		}
		if ch.FileBefore == "" && ch.FileAfter == "" {
			fail(errors.New(i18n.T("缺少修改恢复记录")))
			continue
		}
		// Take the change back out of the latest text by the same merge,
		// in place or in a closed file, keeping edits made since.
		d, err := ob.oneBotFileDoc(task, ch.Path)
		if err != nil {
			fail(err)
			continue
		}
		if d.saving {
			fail(errors.New(i18n.T("请先完成输入或等待保存")))
			continue
		}
		if disk, err := readFile(d.space, d.rel); err != nil || disk != d.diskText {
			fail(model.ErrEditConflict)
			continue
		}
		// The actual transaction includes the user's pre-conflict text and
		// excludes any proposed changes they chose not to take.
		inverse := oneBotProposal{ch.Path, ch.FileAfter, ch.FileBefore}
		if rec := task.Receipts[ch.Batch]; rec != nil && rec.Before != nil && rec.After != nil {
			inverse.before = editor.ExportMarkdown(rec.After)
			inverse.after = editor.ExportMarkdown(rec.Before)
		} else if len(batch) > 1 {
			p, err := task.proposal(batch)
			if err != nil {
				fail(err)
				continue
			}
			inverse.before, inverse.after = p.after, p.before
		}
		receipt, err := writeOneBotMerge(d, inverse, nil)
		if err != nil {
			fail(err)
			continue
		}
		if receipt != nil {
			if err := d.save(); err != nil {
				fail(err)
				continue
			}
		}
		for _, other := range batch {
			other.Status = "reverted"
			other.Error = ""
		}
	}
	ob.keepOneBotTask(task)
}

func (ob *qaState) revertOneBotCreation(task *oneBotTask, ch *oneBotChange) error {
	sp, rel := ob.oneBotPathSpace(task, ch.Path)
	if sp == nil {
		return errors.New(i18n.T("空间已不存在"))
	}
	for _, d := range ob.host.residentDocuments() {
		if d.space.ID == sp.ID && d.rel == rel && (d.dirty() || d.saving) {
			return model.ErrEditConflict
		}
	}
	disk, err := readFile(sp, rel)
	if err != nil {
		return err
	}
	if disk != ch.NewText {
		return model.ErrEditConflict
	}
	full, err := resolveFile(sp, rel)
	if err != nil {
		return err
	}
	kept, err := ob.host.recycleDocument(sp, rel, full, false)
	if err != nil {
		return err
	}
	for _, d := range ob.host.residentDocuments() {
		if d.space.ID == sp.ID && d.rel == rel {
			ob.host.replaceReferences(d, nil)
		}
	}
	ob.host.spaces().Forget(sp.ID, rel)
	ob.host.saveState()
	ob.host.refreshTree()
	ob.host.offerUndo(i18n.T("已移到废纸篓"), ch.Path, func() { ob.host.restoreDeleted(kept) })
	return nil
}

func (ob *qaState) loadOneBotHistory() {
	dir := filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "tasks")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		ob.host.notify("%s", err.Error())
		return
	}
	ob.editHistory = nil
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() > 32<<20 {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var task oneBotTask
		if json.Unmarshal(data, &task) != nil || task.Version != 1 {
			continue
		}
		for _, candidate := range task.Candidates {
			for _, ch := range candidate.Changes {
				ch.Receipt = task.Receipts[ch.Batch]
			}
		}
		ob.editHistory = append(ob.editHistory, &task)
	}
	slices.SortFunc(ob.editHistory, func(a, b *oneBotTask) int { return b.Created.Compare(a.Created) })
}
func (ob *qaState) oneBotHistoryView(c *ui.Context) {
	t := c.Theme()
	if len(ob.editHistory) == 0 {
		ui.Text(c, i18n.T("暂无编辑记录")).FontSize(12.5).TextColor(t.TextMuted).Padding(8, 0)
		return
	}
	ui.Column(c).Gap(8).Children(func() {
		for _, task := range ob.editHistory {
			ui.Row(c.Key(task.ID)).Gap(12).Padding(12, 12).Radius(8).AlignItems(ui.Center).
				Background(t.Surface).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, task.Instruction).FontSize(12.5).FontWeight(500).SingleLine()
					ui.Text(c, task.Created.Format("2006-01-02 15:04")).FontSize(11).TextColor(t.TextMuted)
				})
				if quietOneBotAction(c, "open", i18n.T("打开记录")).Clicked() {
					ob.editTask = task
					ob.attachOneBotTask(task)
					ob.editHistoryOpen = false
					ob.editScope = task.Scope
					ob.editNewPath = task.NewPath
					task.Stopped = false
				}
				del := ui.Box(c.Key("delete")).Size(26, 26).Radius(8).Center().Shrink(0).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
					Label(i18n.T("删除记录：") + task.Instruction).Tooltip(i18n.T("删除记录"))
				delInk := t.TextMuted.Alpha(0.65)
				if del.Hovered() || del.FocusVisible() {
					del.Background(t.Danger.Alpha(0.12))
					delInk = t.Danger
				}
				del.Children(func() { ui.Icon(c, iconTrash).FontSize(13.5).TextColor(delInk) })
				if del.Clicked() {
					ob.deleteOneBotEditTask(task.ID)
				}
			})
		}
	})
}

// oneBotChangeTitle names a change in the review list: the file edited or
// created, or what a file operation does.
func oneBotChangeTitle(ch *oneBotChange) string {
	switch ch.Operation.Kind {
	case "delete_path":
		return fmt.Sprintf(i18n.T("删除 %s"), ch.Path)
	case "move_path":
		return fmt.Sprintf(i18n.T("移动 %s → %s"), ch.Path, ch.To)
	case "create_folder":
		return fmt.Sprintf(i18n.T("新建文件夹 %s"), ch.Path)
	case "create_document":
		return fmt.Sprintf(i18n.T("新建 %s"), ch.Path)
	}
	return ch.Path
}
