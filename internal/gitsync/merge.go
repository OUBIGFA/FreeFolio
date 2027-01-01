package gitsync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

type Conflict struct {
	Path     string
	Resolved bool
}
type Merge struct {
	// A draft is replayed onto Target only in the working tree, never the index.
	Drafts map[string]pullDraft `json:",omitempty"`
	Manual bool                 `json:",omitempty"`

	Applying                                          []AppliedFile
	Root, Worktree, Head, Fingerprint, Target, Backup string
	Binding                                           Binding
	Conflicts                                         []Conflict
	Applied                                           bool
	PushAfter                                         bool   `json:",omitempty"`
	Archive                                           string `json:",omitempty"`
}

// Applying is persisted before each replacement, allowing safe recovery after
// cancellation or process exit without discarding a concurrent external edit.
type AppliedFile struct {
	Path, Before, After string
	Existed, Deleted    bool
}

// Remaining counts files still awaiting a decision. A prepared merge can
// also be waiting to apply, or its original branch tip may have moved.
func (p *Merge) Remaining() int {
	n := 0
	for _, c := range p.Conflicts {
		if !c.Resolved {
			n++
		}
	}
	return n
}

func (p *Merge) Stale(head string) bool {
	return p.Archive != "" || head != p.Head && head != p.Target && !p.Applied
}

func (p *Merge) PendingError(head string) error {
	if p.Stale(head) {
		return errMergeHeadChanged
	}
	for _, c := range p.Conflicts {
		if !c.Resolved {
			return fmt.Errorf("%w · %s", ErrConflict, c.Path)
		}
	}
	return errors.New(i18n.T("合并结果待应用，请完成合并"))
}

var errMergeHeadChanged error = translatedError("分支提交已改变，请保留旧结果并重新拉取")

func (g *Git) mergeDir(root string) string {
	abs, _ := filepath.Abs(root)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return filepath.Join(g.StateDir, fmt.Sprintf("%x", sha256.Sum256([]byte(abs))))
}
func (g *Git) loadMerge(root string) (*Merge, error) {
	b, e := os.ReadFile(filepath.Join(g.mergeDir(root), "merge.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var p Merge
	e = json.Unmarshal(b, &p)
	if e != nil {
		return nil, e
	}
	if p.Root != root || p.Worktree != filepath.Join(g.mergeDir(root), "worktree") {
		return nil, errors.New(i18n.T("合并恢复记录无效"))
	}
	if p.Archive != "" && filepath.Dir(p.Archive) != filepath.Join(g.mergeDir(root), "backups") {
		return nil, errors.New(i18n.T("合并恢复记录无效"))
	}
	return &p, nil
}
func (g *Git) saveMerge(p *Merge) error {
	dir := g.mergeDir(p.Root)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	b, e := json.Marshal(p)
	if e != nil {
		return e
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, "merge.json"), b, 0600)
}
func (g *Git) Pull(ctx context.Context, root string, b Binding) (*Merge, error) {
	return g.pull(ctx, root, b, false, true)
}

// PullForSync remembers the interrupted push across application restarts.
func (g *Git) PullForSync(ctx context.Context, root string, b Binding) (*Merge, error) {
	return g.pull(ctx, root, b, true, false)
}

// PullAutomatic keeps the original stop-on-overlap behavior of scheduled pulls.
func (g *Git) PullAutomatic(ctx context.Context, root string, b Binding) (*Merge, error) {
	return g.pull(ctx, root, b, false, false)
}
func (g *Git) pull(ctx context.Context, root string, b Binding, pushAfter, manual bool) (*Merge, error) {
	ctx = bindNetwork(ctx, b)
	g.mu.Lock()
	defer g.mu.Unlock()
	release, e := g.operationLock(ctx, root)
	if e != nil {
		return nil, e
	}
	defer release()
	s, e := g.check(ctx, root, b)
	if e != nil {
		return nil, e
	}
	if s.Pending != nil {
		return s.Pending, nil
	}
	if e = g.prepareLFS(ctx, root); e != nil {
		return nil, e
	}
	for _, c := range s.Changes {
		if c.Staged || c.Conflict {
			return nil, errors.New(i18n.T("拉取前请先处理已暂存内容和冲突"))
		}
	}
	if s.Head == "" {
		return nil, errors.New(i18n.T("请先为本地仓库创建提交"))
	}
	// Fetch by the verified remote name to refresh its tracking ref as well
	// as FETCH_HEAD, including when the subsequent merge finds conflicts.
	if _, e = g.remote(ctx, root, "fetch", "--no-tags", b.Remote, "refs/heads/"+b.Branch); e != nil {
		return nil, e
	}
	remote, e := g.text(ctx, root, "rev-parse", "FETCH_HEAD")
	if e != nil {
		return nil, e
	}
	if _, e = g.run(ctx, root, nil, nil, "merge-base", "--is-ancestor", remote, "HEAD"); e == nil {
		return nil, nil
	}
	p := &Merge{Manual: manual, Root: root, Head: s.Head, Fingerprint: s.Fingerprint, Binding: b, PushAfter: pushAfter, Worktree: filepath.Join(g.mergeDir(root), "worktree")}
	if _, e = g.run(ctx, root, nil, nil, "merge-base", "--is-ancestor", "HEAD", remote); e == nil {
		p.Target = remote
	}
	if e = os.MkdirAll(g.mergeDir(root), 0700); e != nil {
		return nil, e
	}
	checkout := p.Head
	if p.Target != "" {
		checkout = p.Target
	}
	if _, e = g.run(ctx, root, nil, nil, "worktree", "add", "--detach", p.Worktree, checkout); e != nil {
		return nil, e
	}
	if e = g.saveMerge(p); e != nil {
		return nil, e
	}
	if p.Target != "" {
		if e = g.finish(ctx, p); errors.Is(e, ErrConflict) {
			return p, nil
		} else if e != nil {
			return p, e
		}
		return nil, nil
	}
	if _, e = g.run(ctx, p.Worktree, nil, nil, "merge", "--no-commit", "--no-ff", remote); e != nil {
		raw, readErr := g.run(ctx, p.Worktree, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
		if readErr != nil {
			return nil, readErr
		}
		for _, path := range strings.Split(string(raw), "\x00") {
			if path != "" {
				p.Conflicts = append(p.Conflicts, Conflict{Path: path})
			}
		}
		if len(p.Conflicts) == 0 {
			g.cleanup(context.WithoutCancel(ctx), p)
			return nil, e
		}
	}
	if e = g.saveMerge(p); e != nil {
		return nil, e
	}
	if len(p.Conflicts) > 0 {
		return p, nil
	}
	if e = g.finish(ctx, p); errors.Is(e, ErrConflict) {
		return p, nil
	} else if e != nil {
		return p, e
	}
	return nil, nil
}
func (g *Git) FinishMerge(ctx context.Context, root string, b Binding) error {
	ctx = bindNetwork(ctx, b)
	g.mu.Lock()
	defer g.mu.Unlock()
	release, e := g.operationLock(ctx, root)
	if e != nil {
		return e
	}
	defer release()
	s, e := g.check(ctx, root, b)
	if e != nil {
		return e
	}
	p := s.Pending
	if p == nil {
		return errors.New(i18n.T("没有待处理的合并"))
	}
	if p.Stale(s.Head) {
		return errMergeHeadChanged
	}
	if p.Target != "" && s.Head == p.Target && len(p.Applying) == 0 {
		return g.cleanup(ctx, p)
	}
	return g.finish(ctx, p)
}
func (g *Git) finish(ctx context.Context, p *Merge) (resultErr error) {
	if len(p.Applying) > 0 {
		if e := g.recoverApply(ctx, p); e != nil {
			return e
		}
	}
	if p.Applied {
		return g.cleanup(ctx, p)
	}
	if e := g.prepareLFS(ctx, p.Worktree); e != nil {
		return e
	}
	for _, c := range p.Conflicts {
		if !c.Resolved {
			return p.PendingError(p.Head)
		}
	}
	tip, e := g.text(ctx, p.Worktree, "rev-parse", "HEAD")
	if e != nil {
		return e
	}
	if p.Target == "" && tip != p.Head {
		// Git committed successfully, but the process exited before saving Target.
		parents, err := g.text(ctx, p.Worktree, "show", "-s", "--format=%P", "HEAD")
		if err != nil {
			return err
		}
		ids := strings.Fields(parents)
		if len(ids) != 2 || ids[0] != p.Head {
			return ErrChanged
		}
		p.Target = tip
		if e = g.saveMerge(p); e != nil {
			return e
		}
	} else if p.Target != "" && tip != p.Target {
		return errors.New(i18n.T("合并准备中断，请取消合并后重新拉取"))
	}
	if p.Target == "" {
		if _, e = g.text(ctx, p.Worktree, "rev-parse", "--verify", "MERGE_HEAD"); e != nil {
			return fmt.Errorf("%s: %w", i18n.T("合并准备中断，请取消合并后重新拉取"), e)
		}
		if _, e := g.run(ctx, p.Worktree, nil, nil, "commit", "--no-verify", "-m", "Merge remote notes"); e != nil {
			return e
		}
		target, e := g.text(ctx, p.Worktree, "rev-parse", "HEAD")
		if e != nil {
			return e
		}
		p.Target = target
		if e = g.saveMerge(p); e != nil {
			return e
		}
	}
	if g.LFS {
		if _, e := g.remote(ctx, p.Worktree, "lfs", "pull", p.Binding.Remote); e != nil {
			return e
		}
	}
	index, indexLock, releaseIndex, e := g.claimIndex(ctx, p.Root)
	if e != nil {
		return e
	}
	defer releaseIndex()
	s, e := g.check(ctx, p.Root, p.Binding)
	if e != nil {
		return e
	}
	if s.Head != p.Head {
		return errMergeHeadChanged
	}
	// We replace the index, so even unrelated staged edits must survive.
	// Unstaged edits outside the affected paths need not delay a resolution.
	for _, change := range s.Changes {
		if change.Staged {
			return fmt.Errorf(i18n.T("请先处理已暂存文件 %s，再完成合并"), change.Path)
		}
	}
	raw, e := g.run(ctx, p.Root, nil, nil, "diff", "--raw", "--no-abbrev", "--no-renames", "-z", p.Head, p.Target, "--")
	if e != nil {
		return e
	}
	var paths []string
	beforeIDs := map[string]string{}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		meta, path := strings.Fields(fields[i]), fields[i+1]
		if len(meta) != 5 {
			return errors.New(i18n.T("合并恢复记录无效"))
		}
		if strings.Trim(meta[2], "0") != "" {
			beforeIDs[path] = meta[2]
		}
		if _, e = validPath(p.Root, path); e != nil {
			return e
		}
		if _, e = validPath(p.Worktree, path); e != nil {
			return e
		}
		paths = append(paths, path)
	}
	for _, path := range paths {
		src, _ := validPath(p.Worktree, path)
		data, e := os.ReadFile(src)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if e = validateMergedFile(path, data); e != nil {
			return fmt.Errorf("%s: %w", path, e)
		}
	}
	for _, change := range s.Changes {
		for _, path := range paths {
			if p.Manual && change.Path == path && change.Code == " M" && beforeIDs[path] != "" {
				if e := g.prepareDraft(ctx, p, path); e != nil {
					return e
				}
				continue
			}
			if change.Path == path || strings.HasPrefix(path, change.Path+"/") || strings.HasPrefix(change.Path, path+"/") {
				return fmt.Errorf(i18n.T("合并会覆盖本地改动，请先备份或移开 %s"), change.Path)
			}
		}
	}
	if len(p.Drafts) > 0 {
		if e := g.saveMerge(p); e != nil {
			return e
		}
		if p.Remaining() > 0 {
			return p.PendingError(p.Head)
		}
	}
	if g.Guard != nil {
		if e = g.Guard(paths); e != nil {
			return e
		}
	}
	p.Backup = filepath.Join(g.mergeDir(p.Root), "backups", time.Now().UTC().Format("20060102T150405.000000000"))
	if e = os.MkdirAll(p.Backup, 0700); e != nil {
		return e
	}
	var hashPaths strings.Builder
	var tracked []string
	for _, path := range paths {
		dest, _ := validPath(p.Root, path)
		data, e := os.ReadFile(dest)
		missing := errors.Is(e, os.ErrNotExist)
		if e != nil && !missing {
			return e
		}
		// Status omits ignored, assume-unchanged and skip-worktree entries.
		// Check the actual preimage as well as the porcelain change list.
		if missing != (beforeIDs[path] == "") {
			return fmt.Errorf(i18n.T("合并会覆盖本地改动，请先备份或移开 %s"), path)
		}
		if missing {
			continue
		}
		writeHashPath(&hashPaths, path)
		tracked = append(tracked, path)
		backup := filepath.Join(p.Backup, filepath.FromSlash(path))
		if e = os.MkdirAll(filepath.Dir(backup), 0700); e != nil {
			return e
		}
		if e = fsutil.WriteFileAtomic(backup, data, 0600); e != nil {
			return e
		}
	}
	if len(tracked) > 0 {
		blobs, err := g.run(ctx, p.Root, []byte(hashPaths.String()), nil, "hash-object", "--stdin-paths")
		if err != nil {
			return err
		}
		ids := strings.Fields(string(blobs))
		if len(ids) != len(tracked) {
			return ErrChanged
		}
		for i, path := range tracked {
			if draft, ok := p.Drafts[path]; ok {
				data, err := os.ReadFile(filepath.Join(p.Backup, filepath.FromSlash(path)))
				if err != nil || draft.IDs[2] != draftDigest(data) {
					return ErrChanged
				}
				continue
			}
			if ids[i] != beforeIDs[path] {
				return fmt.Errorf(i18n.T("合并会覆盖本地改动，请先备份或移开 %s"), path)
			}
		}
	}
	if e = g.saveMerge(p); e != nil {
		return e
	}
	defer func() {
		if resultErr != nil && len(p.Applying) > 0 {
			recoverCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if e := g.recoverApply(recoverCtx, p); e != nil {
				resultErr = fmt.Errorf(i18n.T("%w；恢复未完成：%v"), resultErr, e)
			}
		}
	}()
	for _, path := range paths {
		src, _ := validPath(p.Worktree, path)
		dest, _ := validPath(p.Root, path)
		data, e := os.ReadFile(src)
		if draft, ok := p.Drafts[path]; ok {
			if e != nil || draft.IDs[3] != draftDigest(data) {
				return ErrChanged
			}
			data = []byte(draft.Result)
			if e = validateMergedFile(path, data); e != nil {
				return e
			}
		}
		deleted := errors.Is(e, os.ErrNotExist)
		if e != nil && !deleted {
			return e
		}
		before, readErr := os.ReadFile(dest)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return readErr
		}
		item := AppliedFile{Path: path, Existed: readErr == nil, Deleted: deleted, Before: fmt.Sprintf("%x", sha256.Sum256(before)), After: fmt.Sprintf("%x", sha256.Sum256(data))}
		// Backups describe the preflight snapshot. Recheck before each write.
		backup, backupErr := os.ReadFile(filepath.Join(p.Backup, filepath.FromSlash(path)))
		if (backupErr == nil) != item.Existed || item.Existed && sha256.Sum256(backup) != sha256.Sum256(before) {
			return ErrChanged
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		p.Applying = append(p.Applying, item)
		if e = g.saveMerge(p); e != nil {
			return e
		}
		if deleted {
			if _, e = os.Stat(dest); errors.Is(e, os.ErrNotExist) {
				continue
			}
			if g.Trash == nil {
				return errors.New(i18n.T("无法使用系统回收站，原文件已保留"))
			}
			if e = g.Trash(dest); e != nil {
				return e
			}
			continue
		}
		if e != nil {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return e
		}
		if e = fsutil.WriteFileAtomic(dest, data, 0600); e != nil {
			return e
		}
	}
	// Prepare an index outside the space while the native index lock keeps
	// other Git writers from changing staging during this transaction.
	stagedIndex := filepath.Join(g.mergeDir(p.Root), "next-index")
	os.Remove(stagedIndex)
	defer os.Remove(stagedIndex)
	if _, e = g.run(ctx, p.Root, nil, []string{"GIT_INDEX_FILE=" + stagedIndex}, "read-tree", p.Target); e != nil {
		return e
	}
	indexBytes, e := os.ReadFile(stagedIndex)
	if e != nil {
		return e
	}
	if e = os.WriteFile(indexLock, indexBytes, 0600); e != nil {
		return e
	}
	if branch, err := g.text(ctx, p.Root, "symbolic-ref", "--short", "HEAD"); err != nil || branch != p.Binding.Branch {
		return ErrChanged
	}
	ref := "refs/heads/" + p.Binding.Branch
	if _, e = g.run(ctx, p.Root, nil, nil, "update-ref", "-m", "FreeFolio merge", ref, p.Target, p.Head); e != nil {
		return e
	}
	if e = os.Rename(indexLock, index); e != nil {
		g.run(context.WithoutCancel(ctx), p.Root, nil, nil, "update-ref", ref, p.Head, p.Target)
		return e
	}
	p.Applied = true
	p.Applying = nil
	if e = g.saveMerge(p); e != nil {
		return e
	}
	return g.cleanup(ctx, p)
}
func (g *Git) recoverApply(ctx context.Context, p *Merge) error {
	head, e := g.text(ctx, p.Root, "rev-parse", "HEAD")
	if e != nil {
		return e
	}
	if head == p.Target {
		p.Applied = true
		p.Applying = nil
		return g.saveMerge(p)
	}
	if head != p.Head {
		return ErrChanged
	}
	for i := len(p.Applying) - 1; i >= 0; i-- {
		item := p.Applying[i]
		dest, e := validPath(p.Root, item.Path)
		if e != nil {
			return e
		}
		data, readErr := os.ReadFile(dest)
		exists := readErr == nil
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return readErr
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(data))
		if exists == item.Existed && (!exists || hash == item.Before) {
			continue
		}
		if exists == item.Deleted || exists && hash != item.After {
			return ErrChanged
		}
		if item.Existed {
			backup, e := os.ReadFile(filepath.Join(p.Backup, filepath.FromSlash(item.Path)))
			if e != nil {
				return e
			}
			if e = fsutil.WriteFileAtomic(dest, backup, 0600); e != nil {
				return e
			}
		} else if exists {
			if g.Trash == nil {
				return errors.New(i18n.T("恢复新增文件需要系统回收站"))
			}
			if e = g.Trash(dest); e != nil {
				return e
			}
		}
	}
	p.Applying = nil
	return g.saveMerge(p)
}
func (g *Git) cleanup(ctx context.Context, p *Merge) error {
	if _, e := g.run(ctx, p.Root, nil, nil, "worktree", "remove", "--force", p.Worktree); e != nil {
		// A previous cleanup may have removed the worktree just before exit.
		if _, statErr := os.Lstat(p.Worktree); !errors.Is(statErr, os.ErrNotExist) {
			return e
		}
		list, err := g.run(ctx, p.Root, nil, nil, "worktree", "list", "--porcelain", "-z")
		if err != nil {
			return err
		}
		for _, field := range strings.Split(string(list), "\x00") {
			if path, ok := strings.CutPrefix(field, "worktree "); ok && filepath.Clean(path) == p.Worktree {
				return e
			}
		}
	}
	return os.Remove(filepath.Join(g.mergeDir(p.Root), "merge.json"))
}

// ArchiveMerge keeps the complete detached worktree, its index and its commit
// reachable. A new pull can then start at the current branch without applying
// obsolete choices. The journal makes a retry after the move idempotent.
func (g *Git) ArchiveMerge(ctx context.Context, root string, b Binding, expectedHead string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	release, err := g.operationLock(ctx, root)
	if err != nil {
		return "", err
	}
	defer release()
	s, err := g.check(ctx, root, b)
	if err != nil {
		return "", err
	}
	p := s.Pending
	if p == nil || !p.Stale(s.Head) || s.Head != expectedHead {
		return "", ErrChanged
	}
	if len(p.Applying) != 0 {
		return "", errors.New(i18n.T("上次合并尚有文件待恢复，请先检查恢复备份"))
	}
	if p.Archive == "" {
		p.Archive = filepath.Join(g.mergeDir(root), "backups", "merge-"+time.Now().UTC().Format("20060102T150405.000000000"))
		if err = os.MkdirAll(p.Archive, 0700); err != nil {
			return "", err
		}
		if err = g.saveMerge(p); err != nil {
			return "", err
		}
	}
	dest := filepath.Join(p.Archive, "worktree")
	if _, err := os.Stat(p.Worktree); err == nil {
		if _, err = g.run(ctx, root, nil, nil, "worktree", "move", p.Worktree, dest); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	top, err := g.text(ctx, dest, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	if filepath.Clean(top) != dest {
		return "", errors.New(i18n.T("合并恢复记录无效"))
	}
	return dest, os.Remove(filepath.Join(g.mergeDir(root), "merge.json"))
}
func (g *Git) CancelMerge(ctx context.Context, root string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	release, e := g.operationLock(ctx, root)
	if e != nil {
		return e
	}
	defer release()
	p, e := g.loadMerge(root)
	if e != nil || p == nil {
		return e
	}
	if len(p.Applying) > 0 {
		if e = g.recoverApply(ctx, p); e != nil {
			return e
		}
	}
	return g.cleanup(ctx, p)
}
