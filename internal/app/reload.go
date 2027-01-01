package app

import (
	"strings"
	"unicode/utf8"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/history"
)

// Map unchanged lines by the actual edit script. Within a replacement keep
// the common prefix and suffix, clamping positions in the overwritten part.
// Source selections count runes, editor selections count UTF-16 units.
func reloadPositions(before, after string, length func(string) int) func(int) int {
	if before == after {
		return func(at int) int { return at }
	}
	lines := history.DiffLines(strings.SplitAfter(before, "\n"), strings.SplitAfter(after, "\n"))
	return func(at int) int {
		a, b := 0, 0
		for i := 0; i < len(lines); {
			if lines[i].Op == history.Same {
				n := length(lines[i].Text)
				if at < a+n {
					return b + max(0, at-a)
				}
				a += n
				b += n
				i++
				continue
			}
			var left, right strings.Builder
			for i < len(lines) && lines[i].Op != history.Same {
				if lines[i].Op == history.Removed {
					left.WriteString(lines[i].Text)
				} else {
					right.WriteString(lines[i].Text)
				}
				i++
			}
			x, y := left.String(), right.String()
			old, next := length(x), length(y)
			if at < a+old {
				pos := max(0, at-a)
				for x != "" && y != "" {
					r, n := utf8.DecodeRuneInString(x)
					s, m := utf8.DecodeRuneInString(y)
					if r != s {
						break
					}
					x, y = x[n:], y[m:]
				}
				prefix := old - length(x)
				if pos <= prefix && prefix > 0 {
					return b + pos
				}
				for x != "" && y != "" {
					r, n := utf8.DecodeLastRuneInString(x)
					s, m := utf8.DecodeLastRuneInString(y)
					if r != s {
						break
					}
					x, y = x[:len(x)-n], y[:len(y)-m]
				}
				if pos >= prefix+length(x) {
					return b + next - (old - pos)
				}
				return b + min(pos, prefix+length(y))
			}
			a += old
			b += next
		}
		return b
	}
}

func (d *document) restoreSourceSelection(old *document, before string) {
	pos := reloadPositions(before, d.preview, utf8.RuneCountInString)
	d.sourceSelStart, d.sourceSelEnd, d.sourceCaret = pos(old.sourceSelStart), pos(old.sourceSelEnd), pos(old.sourceCaret)
	d.previewCaretPending = false
	d.sourceSelectionPending = true
	d.sourceCaretMoved = old.sourceCaretMoved
	d.sourceFocusPending = old.sourceFocused || old.sourceFocusPending
}

func restoreReloadView(old, d *document) {
	d.ed.Locked = old.ed.Locked
	d.ed.SetReadOnly(old.ed.ReadOnly)
	if d.source && old.source {
		d.ensureSourceInit()
		d.restoreSourceSelection(old, old.preview)
		return
	}
	if d.source != old.source {
		return
	}
	anchor, caret := old.ed.TextSelection()
	pos := reloadPositions(old.ed.Text(), d.ed.Text(), model.Len)
	d.ed.SetSelection(pos(anchor), pos(caret))
	d.ed.RequestFocus = old.ed.Focused() || old.ed.RequestFocus
	d.ed.Scroll = old.ed.Scroll
	if old.ed.Scroll.Y > 0 {
		i, frac := old.ed.ReadingPlace()
		if i < len(old.ed.Doc.Blocks) {
			id := old.ed.Doc.Blocks[i].ID
			for _, l := range old.ed.Doc.Leaves() {
				if l.Owner != id {
					continue
				}
				owner := d.ed.Engine.LeafAt(pos(l.Start)).Owner
				for j, b := range d.ed.Doc.Blocks {
					if b.ID == owner {
						d.ed.ScrollToReadingPlace(j, frac)
						break
					}
				}
				break
			}
		}
	}
}
