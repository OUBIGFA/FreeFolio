package editor

import (
	"slices"
	"strings"
	"unicode"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/wordboundary"
)

type leafComposition struct {
	state        document.LeafState
	committedDoc *document.Document
	committedRev uint64
}

type Buffer struct {
	*document.Engine
	text          string
	textDoc       *document.Document
	textVersion   uint64
	textLength    int
	textKnown     bool
	markAtCaret   bool
	mark          *ui.TextInputRange
	markUntouched bool // The IME only marked existing text (e.g. setComposingRegion) without edits.
	composition   *document.Snapshot
	leafComp      *leafComposition
	// refused is set when typing reached a read-only document, so the page
	// can say why nothing happened.
	refused       bool
	readOnlySpace bool
}

func newBuffer(doc *document.Document) *Buffer {
	b := &Buffer{Engine: document.NewEngine(doc)}
	b.sync()
	return b
}

func newOwnedBuffer(doc *document.Document) *Buffer {
	b := &Buffer{Engine: document.NewEngineOwned(doc)}
	b.sync()
	return b
}
func (b *Buffer) sync() {
	if b.textDoc == b.Doc && b.textVersion == b.Revision() {
		return
	}
	b.textLength = b.Engine.TextLength()
	b.text, b.textKnown = "", false
	b.textDoc, b.textVersion = b.Doc, b.Revision()
}
func (b *Buffer) Composing() bool {
	return b.composition != nil || b.leafComp != nil || b.markUntouched
}

func (b *Buffer) Text() string {
	if b.composition != nil || b.leafComp != nil {
		return b.Committed().PlainText()
	}
	return b.displayText()
}

// TextSelection is the anchor and the caret in Text. While an input method
// composes, that is where they were before, for Text has nothing of it yet.
func (b *Buffer) TextSelection() (anchor, caret int) {
	switch {
	case b.composition != nil:
		return b.composition.Anchor, b.composition.Caret
	case b.leafComp != nil:
		return b.leafComp.state.Anchor, b.leafComp.state.Caret
	}
	return b.Anchor, b.Caret
}

// displayText materializes only when a consumer needs the complete value.
// Native input ranges and navigation read the engine's leaves directly.
func (b *Buffer) displayText() string {
	b.sync()
	if !b.textKnown {
		b.text = b.Engine.TextRange(0, b.textLength)
		b.textKnown = true
	}
	return b.text
}
func (b *Buffer) Committed() *document.Document {
	if b.composition != nil {
		return b.composition.Doc
	}
	if b.leafComp != nil {
		rev := b.Revision()
		if b.leafComp.committedDoc == nil || b.leafComp.committedRev != rev {
			clone := b.Doc.Clone()
			replaceBlockLeafByID(clone.Blocks, b.leafComp.state.BlockID, b.leafComp.state.Runs, b.leafComp.state.Comments)
			b.leafComp.committedDoc = clone
			b.leafComp.committedRev = rev
		}
		return b.leafComp.committedDoc
	}
	return b.Doc
}

func replaceBlockLeafByID(blocks []*document.Block, id string, runs []document.Run, comments []document.InlineComment) bool {
	for _, blk := range blocks {
		if blk.ID == id {
			blk.Runs = slices.Clone(runs)
			blk.Comments = slices.Clone(comments)
			return true
		}
		if len(blk.Children) > 0 && replaceBlockLeafByID(blk.Children, id, runs, comments) {
			return true
		}
	}
	return false
}

func (b *Buffer) Len() int     { b.sync(); return b.textLength }
func (b *Buffer) ByteLen() int { b.sync(); return b.Engine.TextByteLength() }
func (b *Buffer) Selection() ui.TextInputSelection {
	return ui.TextInputSelection{Range: ui.TextInputRange{Start: min(b.Anchor, b.Caret), End: max(b.Anchor, b.Caret)}, Reversed: b.Caret < b.Anchor}
}
func (b *Buffer) MarkedRange() (ui.TextInputRange, bool) {
	if b.mark != nil {
		return *b.mark, true
	}
	return ui.TextInputRange{}, false
}
func (b *Buffer) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	b.sync()
	r = b.validRange(r)
	return b.slice(r.Start, r.End), r
}

// Position conversion reads only the containing leaf. The engine updates both
// offset indexes on text edits and rebuilds them after structural changes/IME.
func (b *Buffer) byteOffset(at int) int {
	b.sync()
	l := b.Engine.LeafAt(at)
	return l.ByteStart + ui.UTF16ByteOffset(l.Block.Text(), at-l.Start)
}
func (b *Buffer) textOffset(at int) int {
	b.sync()
	l := b.Engine.LeafAtByte(at)
	return l.Start + ui.UTF16Len(l.Block.Text()[:max(0, min(at-l.ByteStart, l.ByteEnd-l.ByteStart))])
}
func (b *Buffer) clamp(at int) int {
	b.sync()
	l := b.Engine.LeafAt(at)
	text := l.Block.Text()
	return l.Start + ui.UTF16Len(text[:ui.UTF16ByteOffset(text, at-l.Start)])
}
func (b *Buffer) validRange(r ui.TextInputRange) ui.TextInputRange {
	return ui.TextInputRange{Start: b.clamp(min(r.Start, r.End)), End: b.clamp(max(r.Start, r.End))}
}
func (b *Buffer) slice(a, z int) string {
	b.sync()
	return b.Engine.TextRange(a, z)
}
func (b *Buffer) ReplaceText(r *ui.TextInputRange, text string) {
	if b.ReadOnly {
		if b.readOnlySpace && text == " " && r == nil {
			b.readOnlySpace = false
			return
		}
		b.readOnlySpace = false
		b.refused = true
		return
	}
	b.readOnlySpace = false
	b.markUntouched = false
	b.sync()
	target := b.Selection().Range
	if b.mark != nil {
		target = *b.mark
	}
	if r != nil {
		target = b.validRange(*r)
	}
	switch {
	case b.leafComp != nil:
		ls := b.leafComp.state
		b.leafComp, b.mark = nil, nil
		if !b.Engine.CommitLeaf(ls, target.Start, target.End, text) {
			preview := b.Engine.Capture()
			b.Engine.RestoreLeaf(ls)
			b.Engine.Edit(func() {
				b.Engine.Restore(preview)
				b.Engine.Replace(target.Start, target.End, text)
			})
		}
	case b.composition != nil:
		preview := b.Engine.Capture()
		b.Engine.Restore(*b.composition)
		b.composition, b.mark = nil, nil
		b.Engine.Edit(func() {
			b.Engine.Restore(preview)
			b.Engine.Replace(target.Start, target.End, text)
		})
	default:
		b.mark = nil
		b.Engine.Replace(target.Start, target.End, text)
	}
	b.sync()
}

func (b *Buffer) remarkOnlyTarget(r *ui.TextInputRange, text string, selected ui.TextInputRange) (ui.TextInputRange, bool) {
	if r == nil {
		return ui.TextInputRange{}, false
	}
	b.sync()
	target := b.validRange(*r)
	if target.Start >= target.End {
		return ui.TextInputRange{}, false
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	if norm != b.slice(target.Start, target.End) {
		return ui.TextInputRange{}, false
	}
	textLen := target.End - target.Start
	selStart := b.clamp(target.Start + max(0, min(selected.Start, textLen)))
	selEnd := b.clamp(target.Start + max(0, min(selected.End, textLen)))
	cur := b.Selection().Range
	if min(selStart, selEnd) != cur.Start || max(selStart, selEnd) != cur.End {
		return ui.TextInputRange{}, false
	}
	return target, true
}

func (b *Buffer) SetMarkedText(r *ui.TextInputRange, text string, selected ui.TextInputRange) {
	if b.ReadOnly {
		b.readOnlySpace = false
		b.refused = text != ""
		return
	}
	b.sync()
	if text == "" && r == nil {
		if b.Composing() {
			b.cancelComposition()
		}
		return
	}
	if target, ok := b.remarkOnlyTarget(r, text, selected); ok {
		if b.mark == nil {
			b.markAtCaret = false
			b.markUntouched = true
		} else if target != *b.mark {
			b.markAtCaret = false
		}
		marked := target
		b.mark = &marked
		b.sync()
		return
	}
	b.markUntouched = false
	target := b.Selection().Range
	if b.mark != nil {
		target = *b.mark
	}
	if r != nil {
		target = b.validRange(*r)
	}
	if b.mark == nil {
		b.markAtCaret = b.Anchor == b.Caret && target.Start == b.Caret && target.End == b.Caret
	} else if target != *b.mark {
		b.markAtCaret = false
	}
	handledInLeaf := false
	if b.composition == nil {
		if b.leafComp == nil {
			if state, ok := b.Engine.CaptureLeaf(target.Start, target.End); ok && b.Engine.PreviewLeafReplace(target.Start, target.End, text) {
				b.leafComp = &leafComposition{state: state}
				handledInLeaf = true
			}
		} else {
			b.leafComp.committedDoc = nil
			if b.Engine.PreviewLeafReplace(target.Start, target.End, text) {
				handledInLeaf = true
			} else {
				preview := b.Engine.Capture()
				ls := b.leafComp.state
				b.leafComp = nil
				b.Engine.RestoreLeaf(ls)
				before := b.Engine.Capture()
				b.composition = &before
				b.Engine.Restore(preview)
			}
		}
		if !handledInLeaf && b.composition == nil {
			before := b.Engine.Capture()
			b.composition = &before
		}
	}
	if !handledInLeaf {
		b.Engine.PreviewReplace(target.Start, target.End, text)
	}
	textLen := ui.UTF16Len(strings.ReplaceAll(text, "\r\n", "\n"))
	start := max(0, b.Engine.Caret-textLen)
	marked := ui.TextInputRange{Start: start, End: start + textLen}
	b.mark = &marked
	b.Engine.SetSelection(marked.Start+max(0, min(selected.Start, textLen)), marked.Start+max(0, min(selected.End, textLen)))
	b.sync()
}
func (b *Buffer) UnmarkText() {
	if b.mark == nil {
		return
	}
	if b.markUntouched {
		b.mark = nil
		b.markUntouched = false
		return
	}
	collapsed := b.Anchor == b.Caret
	prevCaret := b.Caret
	prevLen := b.Len()
	mark := *b.mark
	text := b.slice(mark.Start, mark.End)
	b.ReplaceText(nil, text)
	if collapsed && prevCaret >= mark.Start && prevCaret < mark.End &&
		b.Len() == prevLen && b.Anchor == b.Caret && b.Caret == mark.End {
		b.Engine.SetSelection(prevCaret, prevCaret)
	}
}
func (b *Buffer) cancelComposition() {
	if b.leafComp != nil {
		b.Engine.RestoreLeaf(b.leafComp.state)
		b.leafComp = nil
	} else if b.composition != nil {
		b.Engine.Restore(*b.composition)
	}
	b.composition, b.mark = nil, nil
	b.markUntouched = false
	b.sync()
}
func (b *Buffer) Undo() {
	if b.markUntouched {
		b.mark = nil
		b.markUntouched = false
	} else if b.Composing() {
		b.cancelComposition()
		return
	}
	b.Engine.Undo()
	b.sync()
}
func (b *Buffer) Redo() { b.UnmarkText(); b.Engine.Redo(); b.sync() }
func (b *Buffer) Wrap(marker string) {
	b.UnmarkText()
	marks := map[string]string{"**": "bold", "*": "italic", "~~": "strike", "`": "code", "_": "underline", "<kbd>": "kbd"}
	b.Engine.Toggle(marks[marker])
	b.sync()
}
func (b *Buffer) Prefix(prefix string) {
	b.UnmarkText()
	kind, level := "paragraph", 0
	switch prefix {
	case "- ":
		kind = "bullet"
	case "1. ":
		kind = "numbered"
	case "- [ ] ":
		kind = "task"
	case "> ":
		kind = "quote"
	default:
		if strings.HasPrefix(prefix, "#") {
			kind, level = "heading", len(strings.TrimSpace(prefix))
		}
	}
	b.Engine.SetKind(kind, level)
	b.sync()
}

func (b *Buffer) lineRange(at int) (int, int) {
	l := b.Engine.LeafAt(at)
	text := l.Block.Text()
	i := ui.UTF16ByteOffset(text, at-l.Start)
	a := strings.LastIndexByte(text[:i], '\n') + 1
	z := len(text)
	if n := strings.IndexByte(text[i:], '\n'); n >= 0 {
		z = i + n
	}
	if z > a && text[z-1] == '\r' {
		z--
	}
	return l.Start + ui.UTF16Len(text[:a]), l.Start + ui.UTF16Len(text[:z])
}

func (b *Buffer) boundary(at, direction int) int {
	a, z := b.lineRange(at)
	if direction < 0 && at <= a {
		if a >= 2 && b.slice(a-2, a) == "\r\n" {
			return a - 2
		}
		return max(0, a-1)
	}
	if direction > 0 && at >= z {
		if z+2 <= b.Len() && b.slice(z, z+2) == "\r\n" {
			return z + 2
		}
		return min(b.Len(), z+1)
	}
	line := ui.ShapeText(b.slice(a, z), ui.Font{Size: 16}, 0)
	if direction < 0 {
		return a + line.PreviousBoundary(at-a)
	}
	return a + line.NextBoundary(at-a)
}

func (b *Buffer) wordBoundary(at, direction int) int {
	at = b.clamp(at)
	for {
		leaf := b.Engine.LeafAt(at)
		text := leaf.Block.Text()
		local := ui.UTF16ByteOffset(text, at-leaf.Start)
		moved := wordboundary.Move(text, local, direction)
		if direction < 0 {
			if moved > 0 || strings.TrimSpace(text[:local]) != "" {
				return leaf.Start + ui.UTF16Len(text[:moved])
			}
			if leaf.Start == 0 {
				return 0
			}
			at = leaf.Start - 1
			continue
		}
		if moved < len(text) {
			return leaf.Start + ui.UTF16Len(text[:moved])
		}
		// Finishing a word also crosses trailing whitespace, including the
		// synthetic separators of empty paragraphs/table cells, but never the
		// next word. Read only those leaves instead of flattening the document.
		end := leaf.End
		for end < b.Len() {
			next := b.Engine.LeafAt(end + 1)
			content := next.Block.Text()
			rest := strings.TrimLeftFunc(content, unicode.IsSpace)
			if rest != "" {
				return next.Start + ui.UTF16Len(content[:len(content)-len(rest)])
			}
			end = next.End
		}
		return b.Len()
	}
}
