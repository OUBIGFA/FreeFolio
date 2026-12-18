package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func oneBotEditFiles(task *oneBotTask) []agent.EditFile {
	var files []agent.EditFile
	for _, target := range task.Targets {
		if !target.Derived {
			files = append(files, agent.EditFile{Path: target.Path, Content: target.Markdown})
		}
	}
	return files
}
func oneBotEditPaths(files []agent.EditFile, newPaths []string) []string {
	paths := append([]string(nil), newPaths...)
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	return paths
}

// The model sees only OpenCode file tools. This adapter projects their final
// snapshot into FreeFolio's native document transactions and review rows.
func (ob *qaState) prepareOneBotFileCandidate(task *oneBotTask, draft agent.FileDraft) (*oneBotCandidate, error) {
	c := &oneBotCandidate{Title: i18n.T("文档修改"), Text: draft.Summary, Complete: true}
	base := map[string]oneBotTarget{}
	for _, t := range task.Targets {
		if !t.Derived {
			base[t.Path] = t
		}
	}
	var creates []*oneBotChange
	for _, change := range draft.Changes {
		if change.Created {
			// A space-wide turn creates any text file; a task for one new
			// document creates only the path the user gave.
			if !task.SpaceWide && (change.Path != task.NewPath || task.NewPath == "") {
				return nil, errors.New(i18n.T("新文档路径未获指定"))
			}
			sp, rel := ob.oneBotPathSpace(task, change.Path)
			if sp == nil || sp.IsExternal() {
				return nil, errors.New(i18n.T("请在空间中创建文档"))
			}
			if _, err := vault.Resolve(sp.Root, rel); err != nil {
				return nil, err
			}
			if !task.SpaceWide && !strings.EqualFold(path.Ext(change.Path), ".md") {
				return nil, errors.New(i18n.T("新文档须使用 .md 扩展名"))
			}
			creates = append(creates, &oneBotChange{Path: change.Path, NewText: change.After, Operation: model.EditOperation{Kind: "create_document"}, Status: "pending", Diff: history.Diff(nil, strings.Split(change.After, "\n"))})
			continue
		}
		if before, ok := task.raw[change.Path]; ok {
			if change.Before != before {
				return nil, model.ErrEditConflict
			}
			c.Changes = append(c.Changes, &oneBotChange{Path: change.Path, Operation: model.EditOperation{Kind: "replace_file"}, FileBefore: before, FileAfter: change.After, Status: "pending", Diff: history.Diff(strings.Split(strings.TrimRight(before, "\n"), "\n"), strings.Split(strings.TrimRight(change.After, "\n"), "\n"))})
			continue
		}
		target, ok := base[change.Path]
		if !ok || change.Before != target.Markdown {
			return nil, model.ErrEditConflict
		}
		var ops []model.EditOperation
		if target.Whole || task.Scope == "section" {
			var err error
			ops, err = editor.MarkdownFileEdits(target.Native, change.After)
			if err != nil {
				return nil, err
			}
			if !target.Whole {
				for _, op := range ops {
					if op.Kind == "update_metadata" || op.Kind == "update_source" {
						return nil, errors.New(i18n.T("文档属性修改需要整篇文档范围"))
					}
				}
			}
		} else {
			op := model.EditOperation{Target: target.Target, Text: change.After}
			if target.Plain {
				op.Kind = "replace_text"
			} else {
				fragment := editor.ImportMarkdown(change.After)
				if model.PageMetadataOf(fragment) != (model.PageMetadata{}) {
					return nil, errors.New(i18n.T("文档属性修改需要整篇文档范围"))
				}
				op.Kind = "paste_fragment"
				op.Fragment = fragment
				if change.After == "" {
					op.Kind = "delete"
				}
				// A literal selection rewrite preserves native inline marks. A
				// formatted Markdown replacement uses the existing paste path.
				if len(fragment.Blocks) == 1 && fragment.Blocks[0].Kind == "paragraph" && len(fragment.Blocks[0].Comments) == 0 {
					plain := true
					for _, r := range fragment.Blocks[0].Runs {
						if r.Style != (model.Style{}) {
							plain = false
						}
					}
					oldPlain := true
					for _, b := range target.Native.Blocks {
						for _, r := range b.Runs {
							if r.Style != (model.Style{}) {
								oldPlain = false
							}
						}
					}
					if plain && oldPlain {
						op.Kind = "replace_text"
						op.Text = fragment.Blocks[0].Text()
					}
				}
			}
			ops = []model.EditOperation{op}
		}
		if target.Base == nil {
			return nil, model.ErrEditConflict
		}
		fileBefore := editor.ExportMarkdown(target.Base)
		for _, op := range ops {
			t := target
			if target.Whole || task.Scope == "section" {
				t.ID = model.NewID()
				t.Target = op.Target
				t.Derived = true
				t.Whole = false
			}
			// Each change is a whole-file proposal against the captured
			// document, so applying it later merges into the latest text no
			// matter which document object or block IDs exist then.
			work := model.NewEngine(target.Base)
			if _, err := work.ApplyAI([]model.EditOperation{op}); err != nil {
				return nil, err
			}
			before, after := t.Target.Text, op.Text
			if op.Kind == "replace_snapshot" {
				fragment := model.New()
				fragment.Blocks = op.Target.Blocks
				before = editor.ExportMarkdown(fragment)
				fragment.Blocks = op.Blocks
				after = editor.ExportMarkdown(fragment)
				op.Text = after
			}
			if op.Kind == "paste_fragment" {
				before, after = target.Markdown, change.After
			}
			if op.Kind == "update_metadata" || op.Kind == "update_source" {
				before = editor.ExportMarkdown(target.Native)
				after = change.After
			}
			t.Markdown = before
			if t.Derived {
				task.Targets = append(task.Targets, t)
			}
			c.Changes = append(c.Changes, &oneBotChange{TargetID: t.ID, Path: change.Path, Operation: op, FileBefore: fileBefore, FileAfter: editor.ExportMarkdown(work.Doc), Status: "pending", Diff: history.Diff(strings.Split(strings.TrimRight(before, "\n"), "\n"), strings.Split(strings.TrimRight(after, "\n"), "\n"))})
		}
	}
	// File operations apply after the edits of existing files, in the
	// order staged, and the new files after them.
	if len(draft.Ops) > 0 && !task.SpaceWide {
		return nil, errors.New(i18n.T("当前修改范围不能删除、移动或新建文件夹"))
	}
	for _, op := range draft.Ops {
		kind := map[string]string{agent.FileDelete: "delete_path", agent.FileMove: "move_path", agent.FileMkdir: "create_folder"}[op.Kind]
		if kind == "" {
			return nil, fmt.Errorf("unknown file operation %q", op.Kind)
		}
		c.Changes = append(c.Changes, &oneBotChange{Path: op.Path, To: op.To, Operation: model.EditOperation{Kind: kind}, Status: "pending"})
	}
	c.Changes = append(c.Changes, creates...)
	return c, nil
}

// oneBotFileOp reports a change that creates, deletes or moves a file or
// folder rather than editing text.
func oneBotFileOp(ch *oneBotChange) bool {
	switch ch.Operation.Kind {
	case "delete_path", "move_path", "create_folder":
		return true
	}
	return false
}

// oneBotSpaceStat and oneBotSpaceList let a space-wide turn see the files
// and folders of the space at root, off the main thread.
func oneBotSpaceStat(root string, others []string) func(context.Context, string) (bool, bool, error) {
	return func(_ context.Context, p string) (bool, bool, error) {
		base, rel := oneBotRoot(root, others, p)
		full := base
		if rel != "" {
			var err error
			if full, err = vault.Resolve(base, rel); err != nil {
				return false, false, err
			}
		}
		info, err := os.Stat(full)
		if errors.Is(err, os.ErrNotExist) {
			return false, false, nil
		}
		if err != nil {
			return false, false, err
		}
		return true, info.IsDir(), nil
	}
}

func oneBotSpaceList(root string, others []string) func(context.Context, string) ([]agent.DirEntry, error) {
	return func(_ context.Context, dir string) ([]agent.DirEntry, error) {
		base, rel := oneBotRoot(root, others, dir)
		full := base
		if rel != "" {
			var err error
			if full, err = vault.Resolve(base, rel); err != nil {
				return nil, err
			}
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			return nil, err
		}
		var out []agent.DirEntry
		for _, e := range entries {
			if name := e.Name(); !strings.HasPrefix(name, ".") && name != "node_modules" {
				out = append(out, agent.DirEntry{Name: name, Dir: e.IsDir()})
			}
		}
		return out, nil
	}
}

// oneBotRoot is the folder and space path of a turn's path: root's for a
// space path, another space's for the full local path of one of its files.
func oneBotRoot(root string, others []string, p string) (string, string) {
	if other, rel, ok := agent.OwnerOf(others, p); ok {
		return other, rel
	}
	return root, p
}

// oneBotWorkspaceLoader lets a conversation edit any Markdown document of
// its space: the first use captures the file on the UI thread, from its
// open editor or the disk, as a whole-document target of the task.
func (ob *qaState) oneBotWorkspaceLoader(task *oneBotTask, deliver func(func())) func(context.Context, string) (string, error) {
	return func(ctx context.Context, rel string) (string, error) {
		type loaded struct {
			text string
			err  error
		}
		ch := make(chan loaded, 1)
		deliver(func() {
			text, err := ob.loadOneBotEditable(task, rel)
			ch <- loaded{text, err}
		})
		select {
		case r := <-ch:
			return r.text, r.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func (ob *qaState) loadOneBotEditable(task *oneBotTask, p string) (string, error) {
	for _, t := range task.Targets {
		if t.Path == p && t.Whole {
			return t.Markdown, nil
		}
	}
	if text, ok := task.raw[p]; ok {
		return text, nil
	}
	markdown := vault.IsMarkdown(p) || strings.EqualFold(path.Ext(p), ".arcmd")
	// A space-wide turn edits any other text file as typed: code, data, a
	// database's or a whiteboard's source.
	if task.SpaceWide && !markdown {
		return ob.loadOneBotRawFile(task, p)
	}
	if !markdown {
		return "", fmt.Errorf("%s is not a text document; edit Markdown (.md, .arcmd) and plain text files, or move or delete this file", p)
	}
	sp, rel := ob.oneBotPathSpace(task, p)
	extra := ob.captureOneBotEditableDocs(sp, []string{rel})
	if extra == nil {
		return "", fmt.Errorf("%s cannot be edited: it does not exist, is read-only, is being typed in, or changed on disk", p)
	}
	target := extra.Targets[0]
	target.Path = p
	task.Targets = append(task.Targets, target)
	if len(task.Targets) > 1 {
		task.Scope = "documents"
	}
	return target.Markdown, nil
}

// loadOneBotRawFile captures a text file other than Markdown as typed, for
// a space-wide turn to edit; a PDF, archive, converted or binary file has
// no text to edit.
func (ob *qaState) loadOneBotRawFile(task *oneBotTask, p string) (string, error) {
	sp, rel := ob.oneBotPathSpace(task, p)
	if sp == nil {
		return "", errors.New(i18n.T("空间已不存在"))
	}
	if vault.IsPDF(rel) || vault.IsMDZ(rel) || vault.IsConverted(rel) {
		return "", fmt.Errorf("%s has no text to edit; read it, or move or delete it", p)
	}
	if savedDocumentLock(ob.host.preferences(), sp.ID, rel) {
		return "", errors.New(i18n.T("文档处于只读状态"))
	}
	for _, d := range ob.host.residentDocuments() {
		if d.space.ID != sp.ID || d.rel != rel || d.closed.Load() {
			continue
		}
		if d.ed != nil && (d.ed.ReadOnly || d.ed.Locked) || d.board != nil && d.board.ReadOnly {
			return "", errors.New(i18n.T("文档处于只读状态"))
		}
		if d.dirty() || d.saving || d.sourceComposing || d.ed != nil && d.ed.Composing() {
			return "", fmt.Errorf("%s has unsaved edits in an open tab; ask the user to save it first", p)
		}
	}
	text, err := readFile(sp, rel)
	if err != nil {
		return "", err
	}
	if len(text) > 8<<20 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", fmt.Errorf("%s is not UTF-8 text up to 8 MiB; it can be moved or deleted, not edited", p)
	}
	if task.raw == nil {
		task.raw = map[string]string{}
	}
	task.raw[p] = text
	return text, nil
}
