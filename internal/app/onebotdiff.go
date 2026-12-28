package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/history"
)

type inlineDiffKind uint8

const (
	inlineDiffSame inlineDiffKind = iota
	inlineDiffDel
	inlineDiffIns
)

type inlineDiffSegment struct {
	kind inlineDiffKind
	text string
}

type inlineDiffBlock struct {
	segments []inlineDiffSegment
}

// tokenizeInlineDiff splits text into word/CJK-character/whitespace tokens so
// inline rewrite diffs work cleanly on both Chinese and English prose.
func tokenizeInlineDiff(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case unicode.IsSpace(r):
			j := i + size
			for j < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[j:])
				if !unicode.IsSpace(nr) {
					break
				}
				j += ns
			}
			out = append(out, s[i:j])
			i = j
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'):
			j := i + size
			for j < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[j:])
				if nr >= 128 || (!unicode.IsLetter(nr) && !unicode.IsDigit(nr) && nr != '_') {
					break
				}
				j += ns
			}
			out = append(out, s[i:j])
			i = j
		default:
			out = append(out, s[i:i+size])
			i += size
		}
	}
	return out
}

func appendInlineSegment(dst []inlineDiffSegment, kind inlineDiffKind, text string) []inlineDiffSegment {
	if text == "" {
		return dst
	}
	if n := len(dst); n > 0 && dst[n-1].kind == kind {
		dst[n-1].text += text
		return dst
	}
	return append(dst, inlineDiffSegment{kind: kind, text: text})
}

func inlineTokenDiff(before, after string) []inlineDiffSegment {
	a := tokenizeInlineDiff(before)
	b := tokenizeInlineDiff(after)
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	// Guard quadratic LCS memory for huge edits by falling back to whole-block diff.
	if len(a)*len(b) > 65536 {
		var segs []inlineDiffSegment
		segs = appendInlineSegment(segs, inlineDiffDel, before)
		segs = appendInlineSegment(segs, inlineDiffIns, after)
		return segs
	}
	ops := history.Diff(a, b)
	var segs []inlineDiffSegment
	for _, op := range ops {
		switch op.Op {
		case history.Same:
			segs = appendInlineSegment(segs, inlineDiffSame, op.Text)
		case history.Removed:
			segs = appendInlineSegment(segs, inlineDiffDel, op.Text)
		case history.Added:
			segs = appendInlineSegment(segs, inlineDiffIns, op.Text)
		}
	}
	return segs
}

// buildInlineDiffBlocks pairs removed/added line runs into token-level inline
// diff blocks, keeping unchanged lines intact.
func buildInlineDiffBlocks(diff []history.Line) []inlineDiffBlock {
	var blocks []inlineDiffBlock
	for i := 0; i < len(diff); {
		if diff[i].Op == history.Same {
			blocks = append(blocks, inlineDiffBlock{
				segments: []inlineDiffSegment{{kind: inlineDiffSame, text: diff[i].Text}},
			})
			i++
			continue
		}
		var removed, added []string
		for i < len(diff) && diff[i].Op != history.Same {
			if diff[i].Op == history.Removed {
				removed = append(removed, diff[i].Text)
			} else if diff[i].Op == history.Added {
				added = append(added, diff[i].Text)
			}
			i++
		}
		segs := inlineTokenDiff(strings.Join(removed, "\n"), strings.Join(added, "\n"))
		if len(segs) > 0 {
			blocks = append(blocks, inlineDiffBlock{segments: segs})
		}
	}
	return blocks
}

func inlineDiffSpans(t *ui.Theme, segs []inlineDiffSegment) []ui.Span {
	spans := make([]ui.Span, 0, len(segs))
	for _, seg := range segs {
		switch seg.kind {
		case inlineDiffDel:
			spans = append(spans, ui.Span{
				Text:          seg.text,
				Color:         t.Danger,
				Background:    versionDiffHighlight(t.Dark, false),
				Strikethrough: true,
			})
		case inlineDiffIns:
			spans = append(spans, ui.Span{
				Text:       seg.text,
				Color:      t.Success,
				Background: versionDiffHighlight(t.Dark, true),
			})
		default:
			spans = append(spans, ui.Span{
				Text:  seg.text,
				Color: t.Text,
			})
		}
	}
	return spans
}
