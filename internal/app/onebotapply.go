package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// oneBotMergeConflict reports a proposal whose lines were also changed in
// the latest document, so it cannot be merged without the user's review.
type oneBotMergeConflict struct{ path string }

func (e oneBotMergeConflict) Error() string {
	return fmt.Sprintf(i18n.T("%s 的同一位置已有其他修改，无法自动合并，请重新生成"), e.path)
}
func (oneBotMergeConflict) Unwrap() error { return model.ErrEditConflict }

// mergeOneBotChanges merges whole-file proposals into current, or takes them
// back out of it when revert is set; unrelated edits made meanwhile stay.
func mergeOneBotChanges(current string, changes []*oneBotChange, revert bool) (string, error) {
	acc := strings.Split(current, "\n")
	for i := range changes {
		ch := changes[i]
		if revert {
			ch = changes[len(changes)-1-i]
		}
		if ch.FileBefore == "" && ch.FileAfter == "" {
			return "", model.ErrEditConflict
		}
		base, theirs := ch.FileBefore, ch.FileAfter
		if revert {
			base, theirs = theirs, base
		}
		next, ok := history.Merge3(strings.Split(base, "\n"), acc, strings.Split(theirs, "\n"))
		if !ok {
			return "", oneBotMergeConflict{ch.Path}
		}
		acc = next
	}
	return strings.Join(acc, "\n"), nil
}

// oneBotFileDoc finds the live document for rel in the task's space, or loads
// the file without showing it: applying never depends on what is on screen.
func (ob *qaState) oneBotFileDoc(task *oneBotTask, rel string) (*document, error) {
	sp := ob.taskSpace(task)
	if sp == nil {
		return nil, errors.New(i18n.T("空间已不存在"))
	}
	var d *document
	for _, open := range ob.host.residentDocuments() {
		if open.space.ID == sp.ID && open.rel == rel && !open.closed.Load() {
			d = open
			break
		}
	}
	for i := range task.Targets {
		if t := task.Targets[i].doc; d == nil && task.Targets[i].Path == rel && t != nil && !t.closed.Load() {
			d = t
		}
	}
	if d == nil {
		text, err := readFile(sp, rel)
		if err != nil {
			return nil, err
		}
		d = openDocument(sp, rel, text, false)
	}
	if d.loadErr != nil {
		return nil, d.loadErr
	}
	for i := range task.Targets {
		if task.Targets[i].Path == rel {
			task.Targets[i].doc = d
		}
	}
	switch {
	case d.ed.ReadOnly:
		return nil, errors.New(i18n.T("文档处于只读状态"))
	case d.ed.Composing():
		return nil, errors.New(i18n.T("请先完成输入法输入"))
	case d.conflict || d.missing:
		return nil, model.ErrEditConflict
	}
	return d, nil
}

// writeOneBotMerge merges changes into the latest text of d as one undoable
// native transaction. A nil receipt means the text already had the result.
func writeOneBotMerge(d *document, changes []*oneBotChange, revert bool) (*model.EditReceipt, error) {
	merged, err := mergeOneBotChanges(editor.ExportMarkdown(d.ed.Committed()), changes, revert)
	if err != nil {
		return nil, err
	}
	ops, err := editor.MarkdownFileEdits(d.ed.Committed(), merged)
	if err != nil || len(ops) == 0 {
		return nil, err
	}
	receipt, err := d.ed.ApplyAI(ops)
	if err != nil {
		return nil, err
	}
	return &receipt, nil
}

func oneBotCheckpointText(d *document) (string, error) {
	if d.isArcmd() {
		return d.ed.Committed().Encode()
	}
	return d.text(), nil
}

func (ob *qaState) saveOneBotCheckpoint(task *oneBotTask, sp *space.Space, rel string, historyOff bool, content string) error {
	if !historyOff {
		_, err := history.SaveMilestone(sp.Root, rel, content, "OneBot "+task.Created.Format("2006-01-02 15:04:05"), time.Now())
		return err
	}
	dir := filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "recovery", task.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, model.NewID()+path.Ext(rel)), []byte(content), 0600)
}

type oneBotApplyFile struct {
	path, checkpoint, expectedDisk string
	space                          space.Space
	historyOff                     bool
	changes                        []*oneBotChange
}

// applyOneBotCandidate merges the chosen proposals into the latest content of
// each file, whether it is open, in another tab or closed. Disk checks and
// checkpoints run off the UI thread; only the UI thread changes documents.
func (ob *qaState) applyOneBotCandidate(task *oneBotTask, index, only int) error {
	if task == nil || task.Running || task.Applying || task.Stopped || index < 0 || index >= len(task.Candidates) {
		return errors.New(i18n.T("当前方案不能应用"))
	}
	candidate := task.Candidates[index]
	if !candidate.Complete {
		return errors.New(i18n.T("模型未完整结束，草稿未应用"))
	}
	sync := ob.sync || ob.host.window() == nil
	var jobs []*oneBotApplyFile
	byPath := map[string]*oneBotApplyFile{}
	var creates, raws, ops []*oneBotChange
	for i, ch := range candidate.Changes {
		if ch.Status != "pending" || only >= 0 && only != i {
			continue
		}
		switch {
		case ch.Operation.Kind == "create_document":
			creates = append(creates, ch)
			continue
		case ch.Operation.Kind == "replace_file":
			raws = append(raws, ch)
			continue
		case oneBotFileOp(ch):
			ops = append(ops, ch)
			continue
		}
		job := byPath[ch.Path]
		if job == nil {
			d, err := ob.oneBotFileDoc(task, ch.Path)
			if err != nil {
				return err
			}
			if sync {
				d.waitAsyncSave()
			} else if d.saving {
				return errors.New(i18n.T("文档正在保存，请稍后应用"))
			}
			content, err := oneBotCheckpointText(d)
			if err != nil {
				return err
			}
			job = &oneBotApplyFile{path: ch.Path, checkpoint: content, expectedDisk: d.diskText, space: *d.space, historyOff: d.historyOff}
			if d.space.ExternalFiles != nil {
				job.space.ExternalFiles = map[string]string{}
				for k, v := range d.space.ExternalFiles {
					job.space.ExternalFiles[k] = v
				}
			}
			byPath[ch.Path] = job
			jobs = append(jobs, job)
		}
		job.changes = append(job.changes, ch)
	}
	if len(jobs)+len(creates)+len(raws)+len(ops) == 0 {
		return errors.New(i18n.T("没有待应用的修改"))
	}
	for _, job := range jobs {
		d, _ := ob.oneBotFileDoc(task, job.path)
		if _, err := mergeOneBotChanges(editor.ExportMarkdown(d.ed.Committed()), job.changes, false); err != nil {
			return err
		}
	}
	sp := ob.taskSpace(task)
	if sp == nil {
		return model.ErrEditConflict
	}
	for _, ch := range raws {
		if err := ob.oneBotRawFileFree(sp, ch.Path); err != nil {
			return err
		}
	}
	root := sp.Root
	bg, onUI := func(f func()) { go f() }, func(f func()) { ob.host.window().Update(f) }
	if sync {
		bg, onUI = func(f func()) { f() }, func(f func()) { f() }
	}
	save := func(d *document, done func(error)) {
		if sync {
			done(d.save())
			return
		}
		d.startAsyncAutosave(func(poll func()) {
			onUI(func() {
				poll()
				err := d.saveErr
				if err == nil && (d.conflict || d.missing) {
					err = model.ErrEditConflict
				}
				done(err)
			})
		})
	}
	task.Applying = true
	task.Error = ""
	ctx, cancel := context.WithCancel(context.Background())
	task.cancel = cancel
	var result error
	finish := func(err error) {
		cancel()
		task.Applying = false
		task.cancel = nil
		if err != nil {
			task.Error = err.Error()
		}
		result = err
		ob.keepOneBotTask(task)
	}
	preflight := func() error {
		for _, ch := range creates {
			full, err := vault.Resolve(root, ch.Path)
			if err != nil {
				return err
			}
			if _, err = os.Stat(full); err == nil {
				return os.ErrExist
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		for _, job := range jobs {
			if err := ctx.Err(); err != nil {
				return err
			}
			disk, err := readFile(&job.space, job.path)
			if err != nil {
				return err
			}
			if disk != job.expectedDisk {
				return model.ErrEditConflict
			}
			if err = ob.saveOneBotCheckpoint(task, &job.space, job.path, job.historyOff, job.checkpoint); err != nil {
				return err
			}
		}
		return nil
	}
	var applyNext func(int)
	applyNext = func(at int) {
		if err := ctx.Err(); err != nil {
			finish(err)
			return
		}
		if at >= len(jobs) {
			// Plain text files, then the file operations in order, then
			// the new files.
			writeCreates := func() {
				for _, ch := range creates {
					if err := ctx.Err(); err != nil {
						onUI(func() { finish(err) })
						return
					}
					full, err := vault.Resolve(root, ch.Path)
					if err == nil {
						err = os.MkdirAll(filepath.Dir(full), 0755)
					}
					if err == nil {
						err = fsutil.CreateFileAtomic(full, []byte(ch.NewText), 0644)
					}
					if err != nil {
						onUI(func() { ch.Error = err.Error(); finish(err) })
						return
					}
					onUI(func() { ch.Status = "saved" })
				}
				onUI(func() { finish(nil) })
			}
			runOps := func() {
				for _, ch := range ops {
					if err := ob.applyOneBotFileOp(task, ch); err != nil {
						ch.Error = err.Error()
						finish(err)
						return
					}
					ch.Status, ch.Error = "saved", ""
				}
				ob.keepOneBotTask(task)
				bg(writeCreates)
			}
			bg(func() {
				for _, ch := range raws {
					if err := ctx.Err(); err != nil {
						onUI(func() { finish(err) })
						return
					}
					err := ob.writeOneBotRawFile(task, sp, ch, false)
					onUI(func() {
						if err != nil {
							ch.Error = err.Error()
							return
						}
						ch.Status, ch.Error = "saved", ""
						ob.reloadOneBotFile(sp, ch.Path)
					})
					if err != nil {
						onUI(func() { finish(err) })
						return
					}
				}
				onUI(runOps)
			})
			return
		}
		job := jobs[at]
		// The user may have switched articles since the click: resolve the
		// file again and merge into whatever its latest content is.
		d, err := ob.oneBotFileDoc(task, job.path)
		if err != nil {
			finish(err)
			return
		}
		d.waitAsyncSave()
		if d.diskText != job.expectedDisk {
			finish(model.ErrEditConflict)
			return
		}
		receipt, err := writeOneBotMerge(d, job.changes, false)
		if err != nil {
			finish(err)
			return
		}
		batch := model.NewID()
		if receipt != nil {
			if task.Receipts == nil {
				task.Receipts = map[string]*model.EditReceipt{}
			}
			task.Receipts[batch] = receipt
		}
		for _, ch := range job.changes {
			ch.Status = "applied"
			ch.Receipt = receipt
			ch.Batch = batch
		}
		// Keep the inverse record durable before the save can finish.
		if err := ob.persistOneBotTask(task); err != nil {
			finish(err)
			return
		}
		for ci, other := range task.Candidates {
			if ci == index {
				continue
			}
			for _, ch := range other.Changes {
				if ch.Status == "pending" {
					ch.Status = "stale"
				}
			}
		}
		done := func(err error) {
			if err != nil {
				for _, ch := range job.changes {
					ch.Error = err.Error()
				}
				finish(err)
				return
			}
			for _, ch := range job.changes {
				ch.Status = "saved"
				ch.Error = ""
			}
			ob.keepOneBotTask(task)
			applyNext(at + 1)
		}
		if receipt == nil {
			done(nil)
			return
		}
		save(d, done)
	}
	bg(func() {
		err := preflight()
		onUI(func() {
			if err != nil {
				finish(err)
				return
			}
			applyNext(0)
		})
	})
	if sync {
		return result
	}
	return nil
}

// holdOneBotDocument keeps d open while a turn works on it, wherever the
// user goes meanwhile; reopening the file shows this same document.
func (ob *qaState) holdOneBotDocument(d *document) {
	if d == nil {
		return
	}
	if ob.working == nil {
		ob.working = map[*document]int{}
	}
	ob.working[d]++
}

func (ob *qaState) releaseOneBotHold(d *document) {
	if d == nil || ob.working[d] == 0 {
		return
	}
	if ob.working[d]--; ob.working[d] == 0 {
		delete(ob.working, d)
		ob.host.releaseOneBotDocument(d)
	}
}

// taskSpace keeps a task working after the user leaves its space or the
// file browser, whose space a lookup by ID no longer finds.
func (ob *qaState) taskSpace(t *oneBotTask) *space.Space {
	if sp := ob.qaSpaceByID(t.SpaceID); sp != nil {
		return sp
	}
	return t.space
}

// oneBotRawFileFree checks a plain text file OneBot rewrites has no unsaved
// edits in an open tab, which writing the file would cast aside.
func (ob *qaState) oneBotRawFileFree(sp *space.Space, rel string) error {
	for _, d := range ob.host.residentDocuments() {
		if d.space.ID == sp.ID && d.rel == rel && (d.dirty() || d.saving || d.ed.Composing()) {
			return fmt.Errorf(i18n.T("%s 有未保存的修改，请先保存"), rel)
		}
	}
	return nil
}

// writeOneBotRawFile merges a plain text file's proposal into its latest
// text on disk, or takes it back out when revert is set, keeping a
// checkpoint of the text it replaces. It runs off the main thread.
func (ob *qaState) writeOneBotRawFile(task *oneBotTask, sp *space.Space, ch *oneBotChange, revert bool) error {
	disk, err := readFile(sp, ch.Path)
	if err != nil {
		return err
	}
	base, theirs := ch.FileBefore, ch.FileAfter
	if revert {
		base, theirs = theirs, base
	}
	merged, ok := history.Merge3(strings.Split(base, "\n"), strings.Split(disk, "\n"), strings.Split(theirs, "\n"))
	if !ok {
		return oneBotMergeConflict{ch.Path}
	}
	if err := ob.saveOneBotCheckpoint(task, sp, ch.Path, false, disk); err != nil {
		return err
	}
	return vault.Write(sp.Root, ch.Path, strings.Join(merged, "\n"))
}

// reloadOneBotFile has an open tab of rel take up the text OneBot wrote.
func (ob *qaState) reloadOneBotFile(sp *space.Space, rel string) {
	for _, d := range ob.host.residentDocuments() {
		if d.space.ID == sp.ID && d.rel == rel {
			ob.host.reloadFromDisk(d)
		}
	}
}

// applyOneBotFileOp deletes, moves or creates the change's file or folder,
// as the sidebar does.
func (ob *qaState) applyOneBotFileOp(task *oneBotTask, ch *oneBotChange) error {
	sp := ob.taskSpace(task)
	if sp == nil {
		return errors.New(i18n.T("空间已不存在"))
	}
	switch ch.Operation.Kind {
	case "delete_path":
		id, err := ob.host.oneBotTrashPath(sp, ch.Path)
		ch.TrashID = id
		return err
	case "move_path":
		to, err := ob.host.oneBotMovePath(sp, ch.Path, ch.To)
		if err == nil {
			ch.To = to
		}
		return err
	default:
		return ob.host.oneBotMkdir(sp, ch.Path)
	}
}

// revertOneBotFileOp undoes an applied file operation: a deleted item comes
// back from Recently Deleted, a moved one goes back, and a created folder
// goes to the trash while it is still empty.
func (ob *qaState) revertOneBotFileOp(task *oneBotTask, ch *oneBotChange) error {
	sp := ob.taskSpace(task)
	if sp == nil {
		return errors.New(i18n.T("空间已不存在"))
	}
	switch ch.Operation.Kind {
	case "delete_path":
		if ch.TrashID == "" {
			return errors.New(i18n.T("没有保留副本，请在系统回收站中找回"))
		}
		_, err := ob.host.oneBotRestorePath(sp, ch.TrashID)
		return err
	case "move_path":
		_, err := ob.host.oneBotMovePath(sp, ch.To, ch.Path)
		return err
	default:
		full, err := vault.Resolve(sp.Root, ch.Path)
		if err != nil {
			return err
		}
		if entries, err := os.ReadDir(full); err != nil {
			return err
		} else if len(entries) > 0 {
			return fmt.Errorf(i18n.T("文件夹 %s 已有内容，未删除"), ch.Path)
		}
		_, err = ob.host.oneBotTrashPath(sp, ch.Path)
		return err
	}
}
