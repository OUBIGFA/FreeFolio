package gitsync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

type conflictRun struct {
	same          bool
	local, remote strings.Builder
}

// Diff the displayed graphemes with one native Git invocation for the entire
// file. IDs are scoped to each three-way conflict so matches cannot cross
// unrelated locations. Combining marks and emoji sequences stay together.
func (g *Git) refineConflicts(ctx context.Context, p *Merge, v *Versions) error {
	dir, err := os.MkdirTemp(g.mergeDir(p.Root), "words-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	type glyph struct {
		block int
		text  string
	}
	var glyphs []glyph
	var inputs [2][]byte
	for i, b := range v.Blocks {
		ids := map[string]int{}
		for side, text := range []string{b.Local, b.Remote} {
			for it := graphemes.FromString(text); it.Next(); {
				s := it.Value()
				id, ok := ids[s]
				if !ok {
					id = len(glyphs)
					glyphs = append(glyphs, glyph{i, s})
					ids[s] = id
				}
				inputs[side] = strconv.AppendInt(inputs[side], int64(id), 10)
				inputs[side] = append(inputs[side], '\n')
			}
		}
	}
	// Every input fits the preview limit. Include the matching tokens so the
	// draft can retain all omitted content without searching for repeated text.
	args := []string{"diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "--diff-algorithm=myers", "--no-indent-heuristic", "--unified=" + strconv.Itoa(2*previewLimit), "--"}
	for i, data := range inputs {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
		args = append(args, path)
	}
	data, err := g.runCommand(ctx, p.Worktree, nil, nil, args...)
	if err == nil {
		var clean strings.Builder
		for _, b := range v.Blocks {
			clean.WriteString(b.Before)
			clean.WriteString(b.Local)
		}
		v.Blocks = nil
		v.Tail = clean.String() + v.Tail
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return err
	}
	runs := make([][]*conflictRun, len(v.Blocks))
	inHunk := false
	for row := range bytes.SplitSeq(data, []byte{'\n'}) {
		if bytes.HasPrefix(row, []byte("@@ ")) {
			inHunk = true
			continue
		}
		if !inHunk || len(row) == 0 {
			continue
		}
		id, err := strconv.Atoi(string(row[1:]))
		if err != nil || id < 0 || id >= len(glyphs) {
			return errors.New(i18n.T("无法读取冲突差异"))
		}
		x := glyphs[id]
		list := runs[x.block]
		same := row[0] == ' '
		if len(list) == 0 || list[len(list)-1].same != same {
			list = append(list, &conflictRun{same: same})
			runs[x.block] = list
		}
		r := list[len(list)-1]
		switch row[0] {
		case ' ', '-':
			r.local.WriteString(x.text)
		case '+':
			r.remote.WriteString(x.text)
		default:
			return errors.New(i18n.T("无法读取冲突差异"))
		}
	}
	if !inHunk {
		return errors.New(i18n.T("无法读取冲突差异"))
	}
	var blocks []ConflictBlock
	var carry strings.Builder
	for i, raw := range v.Blocks {
		carry.WriteString(raw.Before)
		var b *ConflictBlock
		var local, remote strings.Builder
		var lead string
		finish := func(trail string) {
			if b == nil {
				return
			}
			if trail != "" {
				span := ConflictSpan{Text: trail}
				b.LocalSpans = append(b.LocalSpans, span)
				b.RemoteSpans = append(b.RemoteSpans, span)
			}
			b.Local, b.Remote = local.String(), remote.String()
			blocks = append(blocks, *b)
			b = nil
			local.Reset()
			remote.Reset()
		}
		for j, r := range runs[i] {
			left, right := r.local.String(), r.remote.String()
			if r.same {
				if b == nil || j == len(runs[i])-1 || strings.ContainsAny(left, "\r\n") || utf8.RuneCountInString(left) > 12 {
					finish(conflictContext(left, false))
					carry.WriteString(left)
					lead = conflictContext(left, true)
					continue
				}
				right = left
			}
			if b == nil {
				b = &ConflictBlock{Before: carry.String()}
				carry.Reset()
				if lead != "" {
					span := ConflictSpan{Text: lead}
					b.LocalSpans = append(b.LocalSpans, span)
					b.RemoteSpans = append(b.RemoteSpans, span)
				}
			}
			if left != "" {
				b.LocalSpans = append(b.LocalSpans, ConflictSpan{left, !r.same})
				local.WriteString(left)
			}
			if right != "" {
				b.RemoteSpans = append(b.RemoteSpans, ConflictSpan{right, !r.same})
				remote.WriteString(right)
			}
		}
		finish("")
	}
	v.Blocks = blocks
	v.Tail = carry.String() + v.Tail
	return nil
}

// Keep only a few adjacent graphemes on the same line. Omitted context is
// retained verbatim in Before/Tail and is never written as an ellipsis.
func conflictContext(s string, leading bool) string {
	if leading {
		if i := strings.LastIndexAny(s, "\r\n"); i >= 0 {
			s = s[i+1:]
		}
	} else if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	const limit = 6
	var ring [limit]int
	n := 0
	for it := graphemes.FromString(s); it.Next(); {
		if !leading && n == limit {
			return s[:it.Start()] + "…"
		}
		ring[n%limit] = it.Start()
		n++
	}
	if leading && n > limit {
		return "…" + s[ring[n%limit]:]
	}
	return s
}
