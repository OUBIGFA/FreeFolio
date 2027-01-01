package gitsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// The recovery journal lives outside the repository. Never add a draft to
// Git's object store, even temporarily, or commit it in a divergent merge.
type pullDraft struct {
	IDs                         [4]string
	Base, Local, Remote, Result string
}

func draftDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (g *Git) prepareDraft(ctx context.Context, p *Merge, path string) error {
	blocked := func() error {
		return fmt.Errorf(i18n.T("合并会覆盖本地改动，请先备份或移开 %s"), path)
	}
	read := func(root string) ([]byte, error) {
		file, err := validPath(root, path)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > previewLimit {
			return nil, blocked()
		}
		return os.ReadFile(file)
	}
	local, err := read(p.Root)
	if err != nil {
		return err
	}
	remote, err := read(p.Worktree)
	if err != nil {
		return err
	}
	if prev, ok := p.Drafts[path]; ok {
		if prev.IDs[2] != draftDigest(local) || prev.IDs[3] != draftDigest(remote) {
			return ErrChanged
		}
		return nil
	}
	base, err := g.run(ctx, p.Root, nil, nil, "show", p.Head+":"+path)
	if err != nil {
		return err
	}
	var d pullDraft
	for i, data := range [][]byte{base, local, remote} {
		if len(data) > previewLimit || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || isLFSPointer(data) {
			return blocked()
		}
		d.IDs[i+1] = draftDigest(data)
	}
	d.Local, d.Remote, d.Base = string(local), string(remote), string(base)
	// Git stores LF even in repositories checked out with autocrlf.
	if strings.Contains(d.Local, "\r\n") && strings.Contains(d.Remote, "\r\n") && !strings.Contains(d.Base, "\r\n") {
		d.Base = strings.ReplaceAll(d.Base, "\n", "\r\n")
	}
	var v Versions
	if err = g.compareConflict(ctx, p, &v, d.Local, d.Base, d.Remote); err != nil {
		return err
	}
	if len(v.Blocks) > 0 {
		idx := slices.IndexFunc(p.Conflicts, func(c Conflict) bool { return c.Path == path })
		if idx >= 0 {
			p.Conflicts[idx].Resolved = false
		} else {
			p.Conflicts = append(p.Conflicts, Conflict{Path: path})
		}
	} else {
		d.Result = v.Tail
		if err := validateMergedFile(path, []byte(d.Result)); err != nil {
			return err
		}
	}
	if p.Drafts == nil {
		p.Drafts = map[string]pullDraft{}
	}
	p.Drafts[path] = d
	return nil
}
