package gitsync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

const previewLimit = 1 << 20

type ConflictSpan struct {
	Text    string
	Changed bool
}
type ConflictBlock struct {
	Before, Local, Remote   string
	LocalSpans, RemoteSpans []ConflictSpan
}

type Versions struct {
	IDs                                                     [4]string // stage 0 is the chosen result, stages 1–3 are base, ours and theirs
	BaseExists, LocalExists, RemoteExists, Binary, Resolved bool
	Blocks                                                  []ConflictBlock
	Tail                                                    string
}

// The index is authoritative if the process exited between git add/rm and
// the journal update. Keep resolved filenames even after their stages vanish.
func (g *Git) pending(ctx context.Context, root string) (*Merge, error) {
	p, err := g.loadMerge(root)
	if err != nil || p == nil || p.Target != "" || p.Applied || p.Archive != "" {
		return p, err
	}
	data, err := g.run(ctx, p.Worktree, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, err
	}
	paths := strings.FieldsFunc(string(data), func(r rune) bool { return r == 0 })
	unmerged := make(map[string]bool, len(paths))
	for _, path := range paths {
		unmerged[path] = true
	}
	for i, c := range p.Conflicts {
		p.Conflicts[i].Resolved = !unmerged[c.Path]
		delete(unmerged, c.Path)
	}
	for _, path := range paths {
		if unmerged[path] {
			p.Conflicts = append(p.Conflicts, Conflict{Path: path})
		}
	}
	return p, nil
}

func (g *Git) conflictStages(ctx context.Context, p *Merge, path string) ([4]string, error) {
	var ids [4]string
	if _, err := validPath(p.Worktree, path); err != nil {
		return ids, err
	}
	data, err := g.run(ctx, p.Worktree, nil, nil, "ls-files", "--stage", "-z", "--", path)
	if err != nil {
		return ids, err
	}
	for _, entry := range bytes.Split(data, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(meta)
		if !ok || name != path || len(fields) != 3 || len(fields[2]) != 1 || fields[2][0] < '0' || fields[2][0] > '3' {
			return ids, errors.New(i18n.T("合并恢复记录无效"))
		}
		ids[fields[2][0]-'0'] = fields[1]
	}
	return ids, nil
}

func (g *Git) ConflictVersions(ctx context.Context, root, path string) (Versions, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var v Versions
	p, err := g.pending(ctx, root)
	if err != nil {
		return v, err
	}
	if p == nil {
		return v, errors.New(i18n.T("没有待处理的合并"))
	}
	i := slices.IndexFunc(p.Conflicts, func(c Conflict) bool { return c.Path == path })
	if i < 0 {
		return v, errors.New(i18n.T("冲突已改变，请刷新"))
	}
	if draft, ok := p.Drafts[path]; ok {
		v.IDs, v.Resolved = draft.IDs, p.Conflicts[i].Resolved
		if v.Resolved {
			return v, nil
		}
		v.BaseExists, v.LocalExists, v.RemoteExists = true, true, true
		return v, g.compareConflict(ctx, p, &v, draft.Local, draft.Base, draft.Remote)
	}
	v.IDs, err = g.conflictStages(ctx, p, path)
	if err != nil {
		return v, err
	}
	v.Resolved = p.Conflicts[i].Resolved
	if v.Resolved {
		return v, nil
	} // A resolved entry shows status, never the whole document.
	v.BaseExists, v.LocalExists, v.RemoteExists = v.IDs[1] != "", v.IDs[2] != "", v.IDs[3] != ""
	var stages [3]string
	for i := range stages {
		id := v.IDs[i+1]
		if id == "" {
			continue
		}
		size, err := g.text(ctx, p.Worktree, "cat-file", "-s", id)
		if err != nil {
			return v, err
		}
		n, err := strconv.ParseInt(size, 10, 64)
		if err != nil {
			return v, err
		}
		if n > previewLimit {
			v.Binary = true
			return v, nil
		}
		data, err := g.run(ctx, p.Worktree, nil, nil, "cat-file", "blob", id)
		if err != nil {
			return v, err
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || isLFSPointer(data) {
			v.Binary = true
			return v, nil
		}
		stages[i] = string(data)
	}
	if v.LocalExists && v.RemoteExists {
		err = g.compareConflict(ctx, p, &v, stages[1], stages[0], stages[2])
	} else if v.BaseExists {
		// For delete/modify conflicts compare the surviving edit against its
		// base, so the user sees the changed words before choosing a whole file.
		local, remote := stages[1], stages[2]
		if !v.LocalExists {
			local = stages[0]
		}
		if !v.RemoteExists {
			remote = stages[0]
		}
		v.Blocks = []ConflictBlock{{Local: local, Remote: remote}}
		err = g.refineConflicts(ctx, p, &v)
	}
	return v, err
}

// Ask Git's three-way text merger for only the overlapping changes. The
// marker length is absent from all inputs so Markdown examples stay literal.
func (g *Git) compareConflict(ctx context.Context, p *Merge, v *Versions, local, base, remote string) error {
	inputs := []string{local, base, remote}
	used := map[int]bool{}
	for _, text := range inputs {
		for line := range strings.SplitSeq(text, "\n") {
			if line == "" {
				continue
			}
			switch line[0] {
			case '<', '|', '=', '>':
				used[len(line)-len(strings.TrimLeft(line, line[:1]))] = true
			}
		}
	}
	size := 7
	for used[size] {
		size++
	}
	dir, err := os.MkdirTemp(g.mergeDir(p.Root), "compare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := []string{"merge-file", "-p", "--diff3", "--marker-size", strconv.Itoa(size), "-L", "local", "-L", "base", "-L", "remote"}
	for i, input := range inputs {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err = os.WriteFile(path, []byte(input), 0600); err != nil {
			return err
		}
		args = append(args, path)
	}
	data, err := g.run(ctx, p.Worktree, nil, nil, args...)
	if err == nil {
		v.Tail = string(data)
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > 127 {
		return err
	}
	start, ancestor, divider, end := strings.Repeat("<", size)+" local", strings.Repeat("|", size)+" base", strings.Repeat("=", size), strings.Repeat(">", size)+" remote"
	var chunk ConflictBlock
	var text strings.Builder
	state := 0
	for line := range strings.SplitAfterSeq(string(data), "\n") {
		marker := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		switch {
		case state == 0 && marker == start:
			chunk = ConflictBlock{Before: text.String()}
			state = 1
		case state == 1 && marker == ancestor:
			chunk.Local = text.String()
			state = 2
		case state == 2 && marker == divider:
			state = 3
		case state == 3 && marker == end:
			chunk.Remote = text.String()
			v.Blocks = append(v.Blocks, chunk)
			state = 0
		default:
			text.WriteString(line)
			continue
		}
		text.Reset()
	}
	if state != 0 || len(v.Blocks) == 0 {
		return err
	}
	v.Tail = text.String()
	if v.Tail == "" {
		last := &v.Blocks[len(v.Blocks)-1]
		if !strings.HasSuffix(local, "\n") {
			last.Local = strings.TrimSuffix(last.Local, "\n")
		}
		if !strings.HasSuffix(remote, "\n") {
			last.Remote = strings.TrimSuffix(last.Remote, "\n")
		}
	}
	return g.refineConflicts(ctx, p, v)
}

func (g *Git) Resolve(ctx context.Context, root, path, choice, text string) error {
	return g.resolve(ctx, root, path, choice, text, nil)
}

// ResolveReviewed refuses choices made against a different set of Git blobs.
func (g *Git) ResolveReviewed(ctx context.Context, root, path, choice, text string, seen [4]string) error {
	return g.resolve(ctx, root, path, choice, text, &seen)
}

func (g *Git) resolve(ctx context.Context, root, path, choice, text string, seen *[4]string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	release, err := g.operationLock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	p, err := g.pending(ctx, root)
	if err != nil {
		return err
	}
	if p == nil {
		return errors.New(i18n.T("没有待处理的合并"))
	}
	i := slices.IndexFunc(p.Conflicts, func(c Conflict) bool { return c.Path == path && !c.Resolved })
	ctx = bindNetwork(ctx, p.Binding)
	if i < 0 {
		return errors.New(i18n.T("冲突已改变，请刷新"))
	}
	if draft, ok := p.Drafts[path]; ok {
		if seen != nil && *seen != draft.IDs {
			return ErrChanged
		}
		switch choice {
		case "local":
			text = draft.Local
		case "remote":
			text = draft.Remote
		case "edit":
			if len(text) > previewLimit || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
				return errors.New(i18n.T("编辑后的冲突内容无效"))
			}
		default:
			return errors.New(i18n.T("请选择冲突版本"))
		}
		if err := validateMergedFile(path, []byte(text)); err != nil {
			return err
		}
		draft.Result = text
		p.Drafts[path] = draft
		p.Conflicts[i].Resolved = true
		return g.saveMerge(p)
	}
	ids, err := g.conflictStages(ctx, p, path)
	if err != nil {
		return err
	}
	if seen != nil && *seen != ids {
		return errors.New(i18n.T("冲突已改变，请刷新"))
	}
	switch choice {
	case "local", "remote":
		stage, flag := 2, "--ours"
		if choice == "remote" {
			stage, flag = 3, "--theirs"
		}
		if ids[stage] == "" {
			_, err = g.run(ctx, p.Worktree, nil, nil, "rm", "-f", "--", path)
		} else {
			// Git checks out the selected stage with its attributes and mode;
			// large attachments never pass through the text editor or a Go buffer.
			_, err = g.run(ctx, p.Worktree, nil, nil, "checkout", flag, "--", path)
			if err == nil {
				_, err = g.run(ctx, p.Worktree, nil, nil, "add", "--", path)
			}
		}
	case "edit":
		if len(text) > previewLimit || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return errors.New(i18n.T("编辑后的冲突内容无效"))
		}
		if err = validateMergedFile(path, []byte(text)); err != nil {
			return err
		}
		dest, err := validPath(p.Worktree, path)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		if err = fsutil.WriteFileAtomic(dest, []byte(text), 0600); err != nil {
			return err
		}
		if _, err = g.run(ctx, p.Worktree, nil, nil, "add", "--", path); err != nil {
			return err
		}
	default:
		return errors.New(i18n.T("请选择冲突版本"))
	}
	if err != nil {
		return err
	}
	p.Conflicts[i].Resolved = true
	return g.saveMerge(p)
}
