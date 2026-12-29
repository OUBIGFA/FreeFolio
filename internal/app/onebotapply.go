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

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// A proposal is always relative to the captured file, never to the open
// editor's block IDs. Combine the selected native operations on that capture
// once: individual exports can share incidental Markdown formatting changes.
type oneBotProposal struct {
	path, before, after string
}

func (task *oneBotTask) proposal(changes []*oneBotChange) (oneBotProposal, error) {
	first := changes[0]
	p := oneBotProposal{first.Path, first.FileBefore, first.FileAfter}
	if p.before == "" && p.after == "" {
		return p, model.ErrEditConflict
	}
	for _, t := range task.Targets {
		if t.ID != first.TargetID || t.Path != first.Path || t.Base == nil {
			continue
		}
		if editor.ExportMarkdown(t.Base) != p.before {
			return p, model.ErrEditConflict
		}
		ops := make([]model.EditOperation, 0, len(changes))
		for _, ch := range changes {
			if ch.FileBefore != p.before || ch.Path != p.path {
				return p, model.ErrEditConflict
			}
			ops = append(ops, ch.Operation)
		}
		work := model.NewEngine(t.Base)
		if _, err := work.ApplyAI(ops); err != nil {
			return p, err
		}
		p.after = editor.ExportMarkdown(work.Doc)
		return p, nil
	}
	if len(changes) > 1 {
		return p, model.ErrEditConflict
	}
	return p, nil
}

type oneBotMergeConflict struct {
	oneBotProposal
	current string
}

func (e *oneBotMergeConflict) Error() string {
	return fmt.Sprintf(i18n.T("%s 的同一位置有不同修改"), e.path)
}
func (*oneBotMergeConflict) Unwrap() error { return model.ErrEditConflict }

// Decisions belong to one click (including its retries), never to a path in
// future proposals. A changed input invalidates the decision before writing.
type oneBotMergeReview struct {
	index, only int
	conflict    *oneBotMergeConflict
	choices     map[oneBotMergeConflict]bool
	showDiff    bool
	diff        []history.Line
}

func (r *oneBotMergeReview) report(task *oneBotTask, err error) {
	var conflict *oneBotMergeConflict
	if errors.As(err, &conflict) {
		r.conflict, r.showDiff, r.diff = conflict, false, nil
		task.review = r
	}
}

func (p oneBotProposal) merge(current string, review *oneBotMergeReview) (string, error) {
	base, mine, theirs := strings.Split(p.before, "\n"), strings.Split(current, "\n"), strings.Split(p.after, "\n")
	conflict := oneBotMergeConflict{p, current}
	if review != nil {
		if take, ok := review.choices[conflict]; ok {
			if take {
				mine, theirs = theirs, mine
			}
			return strings.Join(history.Prefer3(base, mine, theirs), "\n"), nil
		}
	}
	next, ok := history.Merge3(base, mine, theirs)
	if !ok {
		return "", &conflict
	}
	return strings.Join(next, "\n"), nil
}

func (ob *qaState) resolveOneBotConflict(task *oneBotTask, take bool) {
	r := task.review
	if r == nil || r.index != task.Selected || task.Applying {
		return
	}
	if r.choices == nil {
		r.choices = make(map[oneBotMergeConflict]bool)
	}
	r.choices[*r.conflict] = take
	if err := ob.applyOneBotReview(task, r); err != nil {
		task.Error = err.Error()
	}
}

// oneBotFileDoc finds the live document for rel in the task's space, or loads
// the file without showing it: applying never depends on what is on screen.
func (ob *qaState) oneBotFileDoc(task *oneBotTask, p string) (*document, error) {
	sp, rel := ob.oneBotPathSpace(task, p)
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
		if t := task.Targets[i].doc; d == nil && task.Targets[i].Path == p && t != nil && !t.closed.Load() {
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
		if task.Targets[i].Path == p {
			task.Targets[i].doc = d
		}
	}
	switch {
	case d.ed.ReadOnly || d.ed.Locked || savedDocumentLock(ob.host.preferences(), sp.ID, rel):
		return nil, errors.New(i18n.T("文档处于只读状态"))
	case d.sourceComposing || d.ed.Composing():
		return nil, errors.New(i18n.T("请先完成输入法输入"))
	case d.conflict || d.missing:
		return nil, model.ErrEditConflict
	}
	return d, nil
}

// writeOneBotMerge merges changes into the latest text of d as one undoable
// native transaction. A nil receipt means the text already had the result.
func writeOneBotMerge(d *document, p oneBotProposal, review *oneBotMergeReview) (*model.EditReceipt, error) {
	if d.source && d.sourceInit && d.sourceHasPendingEdits() {
		d.syncSourceToModel()
	}
	merged, err := p.merge(editor.ExportMarkdown(d.ed.Committed()), review)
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
	// Carry the merged source alongside the native blocks. Otherwise restoring
	// a changed table re-renders its Markdown and loses the author's spacing.
	if !d.isArcmd() {
		d.ed.Doc.ImportSource = merged
		receipt.After.ImportSource = merged
	}
	if d.source && d.sourceInit {
		d.preview = d.text()
		d.sourceSynced = d.preview
		d.sourceObserved = d.preview
		d.sourceBaselineStale = false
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
	// path is the task's path of the file, rel its path in space.
	path, rel, checkpoint, expectedDisk string
	space                               space.Space
	historyOff                          bool
	changes                             []*oneBotChange
	proposal                            oneBotProposal
}

// applyOneBotCandidate merges the chosen proposals into the latest content of
// each file, whether it is open, in another tab or closed. Disk checks and
// checkpoints run off the UI thread; only the UI thread changes documents.
func (ob *qaState) applyOneBotCandidate(task *oneBotTask, index, only int) error {
	return ob.applyOneBotReview(task, &oneBotMergeReview{index: index, only: only})
}

func (ob *qaState) applyOneBotReview(task *oneBotTask, review *oneBotMergeReview) error {
	index, only := review.index, review.only
	if task == nil || task.Running || task.Applying || task.Stopped || index < 0 || index >= len(task.Candidates) {
		return errors.New(i18n.T("当前方案不能应用"))
	}
	task.review = nil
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
		ch.Error = ""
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
			d.waitAsyncSave()
			if !d.dirty() {
				ob.host.reloadFromDisk(d)
				d, err = ob.oneBotFileDoc(task, ch.Path)
				if err != nil {
					return err
				}
				d.waitAsyncSave()
			}
			if d.conflict || d.missing {
				return model.ErrEditConflict
			}
			if d.source && d.sourceInit && d.sourceHasPendingEdits() {
				d.syncSourceToModel()
			}
			content, err := oneBotCheckpointText(d)
			if err != nil {
				return err
			}
			job = &oneBotApplyFile{path: ch.Path, rel: d.rel, checkpoint: content, expectedDisk: d.diskText, space: *d.space, historyOff: d.historyOff}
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
		d, err := ob.oneBotFileDoc(task, job.path)
		if err != nil {
			return err
		}
		job.proposal, err = task.proposal(job.changes)
		if err != nil {
			return err
		}
		if _, err := job.proposal.merge(editor.ExportMarkdown(d.ed.Committed()), review); err != nil {
			review.report(task, err)
			return err
		}
	}
	// Each path's space and space path, resolved here on the UI thread for
	// the work off it: a change may be in another space than the task's.
	places := map[*oneBotChange]oneBotPlace{}
	for _, ch := range append(append(append([]*oneBotChange(nil), raws...), creates...), ops...) {
		sp, rel := ob.oneBotPathSpace(task, ch.Path)
		if sp == nil {
			return model.ErrEditConflict
		}
		places[ch] = oneBotPlace{sp, rel}
	}
	for _, ch := range raws {
		if err := ob.oneBotRawFileFree(places[ch].sp, places[ch].rel); err != nil {
			return err
		}
	}
	freedByOps := func(spID, rel string) bool {
		for _, op := range ops {
			if op.Operation.Kind != "delete_path" && op.Operation.Kind != "move_path" {
				continue
			}
			at := places[op]
			if at.sp != nil && at.sp.ID == spID && within(rel, at.rel) {
				return true
			}
		}
		return false
	}
	bg, onUI := func(f func()) { go f() }, func(f func()) { windowUpdate(ob.host.window())(f) }
	if sync {
		bg, onUI = func(f func()) { f() }, func(f func()) { f() }
	}
	save := func(d *document, done func(error)) {
		if sync {
			done(d.save())
			return
		}
		if d.loadErr != nil {
			done(d.loadErr)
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
	var touched []oneBotPlace
	noteTouched := func(sp *space.Space, rel string) {
		if sp == nil || rel == "" {
			return
		}
		touched = append(touched, oneBotPlace{sp, rel})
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
			review.report(task, err)
		}
		result = err
		for _, at := range touched {
			ob.host.noteOneBotApplied(at.sp, at.rel)
		}
		ob.keepOneBotTask(task)
	}
	preflight := func() error {
		for _, ch := range raws {
			at := places[ch]
			disk, err := readFile(at.sp, at.rel)
			if err != nil {
				return err
			}
			p := oneBotProposal{ch.Path, ch.FileBefore, ch.FileAfter}
			if _, err := p.merge(disk, review); err != nil {
				return err
			}
		}
		for _, ch := range creates {
			at := places[ch]
			if freedByOps(at.sp.ID, at.rel) {
				continue
			}
			full, err := vault.Resolve(at.sp.Root, at.rel)
			if err != nil {
				return err
			}
			if _, err = os.Stat(full); err == nil {
				return fmt.Errorf(i18n.T("%s 已存在，无法新建"), ch.Path)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		for _, job := range jobs {
			if err := ctx.Err(); err != nil {
				return err
			}
			disk, err := readFile(&job.space, job.rel)
			if err != nil {
				return err
			}
			if disk != job.expectedDisk {
				return model.ErrEditConflict
			}
			if err = ob.saveOneBotCheckpoint(task, &job.space, job.rel, job.historyOff, job.checkpoint); err != nil {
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
			var reloadRaws []oneBotPlace
			writeCreates := func() {
				for _, ch := range creates {
					if err := ctx.Err(); err != nil {
						onUI(func() { finish(err) })
						return
					}
					place := places[ch]
					full, err := vault.Resolve(place.sp.Root, place.rel)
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
					onUI(func() {
						ch.Status = "saved"
						noteTouched(place.sp, place.rel)
					})
				}
				onUI(func() {
					for _, place := range reloadRaws {
						ob.reloadOneBotFile(place.sp, place.rel)
					}
					finish(nil)
				})
			}
			runOps := func() {
				for _, ch := range ops {
					if err := ob.applyOneBotFileOp(task, ch); err != nil {
						ch.Error = err.Error()
						for _, place := range reloadRaws {
							ob.reloadOneBotFile(place.sp, place.rel)
						}
						finish(err)
						return
					}
					ch.Status, ch.Error = "saved", ""
					noteTouched(places[ch].sp, places[ch].rel)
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
					place := places[ch]
					p := oneBotProposal{ch.Path, ch.FileBefore, ch.FileAfter}
					applied, err := ob.writeOneBotRawFile(task, place.sp, place.rel, p, review)
					onUI(func() {
						if err != nil {
							ch.Error = err.Error()
							return
						}
						ch.Status, ch.Error = "saved", ""
						ch.FileBefore, ch.FileAfter = applied.before, applied.after
						if applied.before == applied.after {
							ch.Status = "kept"
							return
						}
						reloadRaws = append(reloadRaws, place)
						noteTouched(place.sp, place.rel)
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
		if d.conflict || d.missing {
			finish(model.ErrEditConflict)
			return
		}
		receipt, err := writeOneBotMerge(d, job.proposal, review)
		if err != nil {
			finish(err)
			return
		}
		if receipt == nil {
			for _, ch := range job.changes {
				ch.Status, ch.Error = "kept", ""
			}
			applyNext(at + 1)
			return
		}
		batch := model.NewID()
		if task.Receipts == nil {
			task.Receipts = map[string]*model.EditReceipt{}
		}
		task.Receipts[batch] = receipt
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
			noteTouched(d.space, d.rel)
			ob.keepOneBotTask(task)
			applyNext(at + 1)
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

// oneBotPlace is where a change's file is: its space and its space path.
type oneBotPlace struct {
	sp  *space.Space
	rel string
}

// oneBotPathSpace returns the space holding a task's path and the path in
// it: the task's own space for a space path, the deepest other space for
// the full local path of one of its files; nil when no space holds it.
func (ob *qaState) oneBotPathSpace(task *oneBotTask, p string) (*space.Space, string) {
	if !strings.Contains(p, ":") && !strings.HasPrefix(p, "/") {
		return ob.taskSpace(task), p
	}
	var best *space.Space
	var rel string
	for _, sp := range ob.host.spaces().Spaces {
		if sp.IsExternal() || sp.Root == "" {
			continue
		}
		if r, ok := agent.SpacePath(sp.Root, p); ok && r != "" && (best == nil || len(sp.Root) > len(best.Root)) {
			best, rel = sp, r
		}
	}
	return best, rel
}

// oneBotPathIn names rel of sp as a task's paths do: a space path in the
// task's own space, the full local path in another.
func oneBotPathIn(task *oneBotTask, sp *space.Space, rel string) string {
	if sp.ID == task.SpaceID {
		return rel
	}
	return strings.TrimSuffix(agent.PastedPath(sp.Root), "/") + "/" + rel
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
	if savedDocumentLock(ob.host.preferences(), sp.ID, rel) {
		return errors.New(i18n.T("文档处于只读状态"))
	}
	for _, d := range ob.host.residentDocuments() {
		if d.space == nil || d.space.ID != sp.ID || d.rel != rel || d.closed.Load() {
			continue
		}
		d.waitAsyncSave()
		if d.ed != nil && (d.ed.ReadOnly || d.ed.Locked) || d.board != nil && d.board.ReadOnly {
			return errors.New(i18n.T("文档处于只读状态"))
		}
		if d.sourceComposing || d.ed != nil && d.ed.Composing() {
			return errors.New(i18n.T("请先完成输入法输入"))
		}
		if d.conflict || d.missing {
			return model.ErrEditConflict
		}
		if d.dirty() {
			if ob.host.autosaveEnabled() {
				if err := d.save(); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf(i18n.T("%s 有未保存的修改，请先保存"), rel)
		}
	}
	return nil
}

// writeOneBotRawFile merges a forward or inverse proposal into the latest
// text on disk. Return the actual change so undo can restore the user's text.
func (ob *qaState) writeOneBotRawFile(task *oneBotTask, sp *space.Space, rel string, p oneBotProposal, review *oneBotMergeReview) (oneBotProposal, error) {
	disk, err := readFile(sp, rel)
	if err != nil {
		return p, err
	}
	merged, err := p.merge(disk, review)
	if err != nil {
		return p, err
	}
	applied := oneBotProposal{p.path, disk, merged}
	if disk == merged {
		return applied, nil
	}
	if err := ob.saveOneBotCheckpoint(task, sp, rel, false, disk); err != nil {
		return p, err
	}
	if latest, err := readFile(sp, rel); err != nil {
		return p, err
	} else if latest != disk {
		return p, model.ErrEditConflict
	}
	return applied, vault.Write(sp.Root, rel, merged)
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
	sp, rel := ob.oneBotPathSpace(task, ch.Path)
	if sp == nil {
		return errors.New(i18n.T("空间已不存在"))
	}
	switch ch.Operation.Kind {
	case "delete_path":
		id, err := ob.host.oneBotTrashPath(sp, rel)
		ch.TrashID = id
		return err
	case "move_path":
		toSpace, toRel := ob.oneBotPathSpace(task, ch.To)
		if toSpace != sp {
			return errors.New(i18n.T("不能在空间之间移动，请在目标空间新建后删除原文件"))
		}
		to, err := ob.host.oneBotMovePath(sp, rel, toRel)
		if err == nil {
			ch.To = oneBotPathIn(task, sp, to)
		}
		return err
	default:
		return ob.host.oneBotMkdir(sp, rel)
	}
}

// revertOneBotFileOp undoes an applied file operation: a deleted item comes
// back from Recently Deleted, a moved one goes back, and a created folder
// goes to the trash while it is still empty.
func (ob *qaState) revertOneBotFileOp(task *oneBotTask, ch *oneBotChange) error {
	sp, rel := ob.oneBotPathSpace(task, ch.Path)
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
		_, to := ob.oneBotPathSpace(task, ch.To)
		_, err := ob.host.oneBotMovePath(sp, to, rel)
		return err
	default:
		full, err := vault.Resolve(sp.Root, rel)
		if err != nil {
			return err
		}
		if entries, err := os.ReadDir(full); err != nil {
			return err
		} else if len(entries) > 0 {
			return fmt.Errorf(i18n.T("文件夹 %s 已有内容，未删除"), ch.Path)
		}
		_, err = ob.host.oneBotTrashPath(sp, rel)
		return err
	}
}
