package editor

import (
	"sort"
	"strings"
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
	body, _, _, _, _, _, _, _, _ := splitFrontmatter(source)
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

func expandQuoteLineStart(text string, quoteStart, childStart int) int {
	if childStart <= quoteStart || childStart > len(text) {
		return childStart
	}
	lineStart := childStart
	for lineStart > quoteStart && text[lineStart-1] != '\n' {
		lineStart--
	}
	for i := lineStart; i < childStart; i++ {
		if text[i] != ' ' && text[i] != '\t' && text[i] != '>' {
			return childStart
		}
	}
	return lineStart
}

func blankLineByteOffsets(text string, from, to, skipNewlines, count int) []int {
	if count <= 0 {
		return nil
	}
	from = min(max(from, 0), len(text))
	to = min(max(to, from), len(text))
	offs := make([]int, 0, count)
	lineStart := from
	seen := 0
	for i := from; i < to; i++ {
		if text[i] == '\n' {
			seen++
			if seen > skipNewlines && len(offs) < count {
				offs = append(offs, lineStart)
			}
			lineStart = i + 1
		}
	}
	for len(offs) < count {
		offs = append(offs, min(lineStart, to))
	}
	return offs
}

func recordHTMLBlockSpans(blockSpans map[*document.Block][2]int, hbs []*document.Block, text string, start, end int) {
	if len(hbs) == 0 {
		return
	}
	start = min(max(start, 0), len(text))
	end = min(max(end, start), len(text))
	if len(hbs) == 1 {
		blockSpans[hbs[0]] = [2]int{start, end}
		if hbs[0].Kind == "table" {
			recordHTMLTableSpans(blockSpans, hbs[0], text, start, end)
		}
		return
	}
	cursor := start
	for i, hb := range hbs {
		blkStart := cursor
		needle := firstLineNeedle(hb.Text())
		if needle != "" && cursor < end {
			if pos := strings.Index(text[cursor:end], needle); pos >= 0 {
				found := cursor + pos
				lineStart := found
				for lineStart > cursor && text[lineStart-1] != '\n' {
					lineStart--
				}
				blkStart = lineStart
				cursor = found + len(needle)
			}
		}
		if i > 0 {
			if prev, ok := blockSpans[hbs[i-1]]; ok && blkStart > prev[0] {
				blockSpans[hbs[i-1]] = [2]int{prev[0], blkStart}
			}
		}
		blockSpans[hb] = [2]int{blkStart, end}
		if hb.Kind == "table" {
			recordHTMLTableSpans(blockSpans, hb, text, blkStart, end)
		}
	}
}

func recordHTMLTableSpans(blockSpans map[*document.Block][2]int, tbl *document.Block, text string, start, end int) {
	if tbl == nil || start >= end {
		return
	}
	lower := strings.ToLower(text[start:end])
	rowPos := 0
	for _, tr := range tbl.Children {
		idx := strings.Index(lower[rowPos:], "<tr")
		if idx < 0 {
			break
		}
		rStart := rowPos + idx
		rClose := strings.Index(lower[rStart:], "</tr>")
		rEnd := len(lower)
		if rClose >= 0 {
			rEnd = rStart + rClose + len("</tr>")
		}
		blockSpans[tr] = [2]int{start + rStart, start + rEnd}
		cellPos := rStart
		for _, td := range tr.Children {
			tdIdx := strings.Index(lower[cellPos:rEnd], "<td")
			thIdx := strings.Index(lower[cellPos:rEnd], "<th")
			cIdx := -1
			switch {
			case tdIdx >= 0 && thIdx >= 0:
				cIdx = min(tdIdx, thIdx)
			case tdIdx >= 0:
				cIdx = tdIdx
			case thIdx >= 0:
				cIdx = thIdx
			}
			if cIdx < 0 {
				break
			}
			tagStart := cellPos + cIdx
			tagClose := strings.IndexByte(lower[tagStart:rEnd], '>')
			if tagClose < 0 {
				break
			}
			cStart := tagStart + tagClose + 1
			cEnd := rEnd
			if closeTD := strings.Index(lower[cStart:rEnd], "</t"); closeTD >= 0 {
				cEnd = cStart + closeTD
			}
			blockSpans[td] = [2]int{start + cStart, start + cEnd}
			cellPos = cEnd
		}
		rowPos = rEnd
	}
}

func firstLineNeedle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "\r\n\u2028"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > 48 {
		// Trim cleanly on a UTF-8 rune boundary.
		cut := 48
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}
