package editor

import (
	"sort"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// sourcePositions uses parser byte spans in the original input. It never
// searches canonical Markdown, whose whitespace and line endings can differ.
func sourcePositions(doc *document.Document, source string) []int {
	if doc == nil {
		return nil
	}
	parsed := parseMarkdownSource(source)
	body, _, _, _, _, _, _ := splitFrontmatter(source)
	base := len(source) - len(body)
	positions := make([]int, len(doc.Blocks))
	last := base
	chunk := 0
	previousByte, runes := 0, 0
	for i := range positions {
		for chunk+1 < len(parsed.chunks) && parsed.chunks[chunk+1].from <= i {
			chunk++
		}
		if chunk < len(parsed.chunks) && parsed.chunks[chunk].from <= i && i < parsed.chunks[chunk].to {
			last = base + parsed.chunks[chunk].start
		}
		next := min(len(source), max(previousByte, last))
		runes += utf8.RuneCountInString(source[previousByte:next])
		previousByte = next
		positions[i] = runes
	}
	return positions
}

// MarkdownBlockSourceOffset locates a top-level rich block in its source.
func MarkdownBlockSourceOffset(doc *document.Document, source, blockID string) int {
	positions := sourcePositions(doc, source)
	if doc == nil {
		return 0
	}
	for i, b := range doc.Blocks {
		if b.ID == blockID {
			return positions[i]
		}
	}
	return 0
}

// MarkdownBlockAtRuneOffset locates the top-level block for a source caret.
func MarkdownBlockAtRuneOffset(doc *document.Document, source string, offset int) (string, bool) {
	positions := sourcePositions(doc, source)
	if len(positions) == 0 {
		return "", true
	}
	chosen := 0
	for i, pos := range positions {
		if pos > offset {
			break
		}
		chosen = i
	}
	return doc.Blocks[chosen].ID, offset < positions[0]
}

// MarkdownBlockSourceOffsets locates every top-level block of doc in
// source, as rune offsets in block order. Hosts that map many places at
// once, as scroll sync does, parse the source once with it.
func MarkdownBlockSourceOffsets(doc *document.Document, source string) []int {
	return sourcePositions(doc, source)
}

// BlockAtY reports the top-level block whose band holds page y, as an
// index into Doc.Blocks, and how far into the band y lies, 0 to 1. A band
// runs from its block's top to the next shown block's; the first band
// starts at the page top, so y 0 is the start of the first block and the
// page's top margin maps to it. ok is false before the page is laid out.
func (e *Editor) BlockAtY(y float32) (index int, frac float32, ok bool) {
	n := len(e.handles)
	if n == 0 {
		return 0, 0, false
	}
	// The first handle whose top is past y; the band before it holds y.
	j := sort.Search(n, func(i int) bool { return e.indexedHandle(i).top > y }) - 1
	j = max(0, j)
	top, bottom := e.handleBand(j)
	if bottom <= top {
		return e.handles[j].index, 0, true
	}
	return e.handles[j].index, min(max((y-top)/(bottom-top), 0), 1), true
}

// BlockY is the page y frac into the band of the top-level block at index,
// as BlockAtY measures it. A block hidden under a folded heading takes the
// end of the nearest shown band before it.
func (e *Editor) BlockY(index int, frac float32) (float32, bool) {
	for i := min(index, len(e.Doc.Blocks)-1); i >= 0; i-- {
		j, ok := e.handleIDs[e.Doc.Blocks[i].ID]
		if !ok {
			frac = 1
			continue
		}
		top, bottom := e.handleBand(j)
		return top + min(max(frac, 0), 1)*max(0, bottom-top), true
	}
	return 0, len(e.handles) > 0
}

// handleBand is the page band of the j-th shown top-level block for
// BlockAtY and BlockY.
func (e *Editor) handleBand(j int) (top, bottom float32) {
	if j > 0 {
		top = e.indexedHandle(j).top
	}
	bottom = e.contentEnd
	if j+1 < len(e.handles) {
		bottom = e.indexedHandle(j + 1).top
	}
	return top, bottom
}
