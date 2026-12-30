package document

import "strings"

type blockBand struct {
	start, end int // inclusive indexes within a sibling or table-row slice
}

type pathStep struct {
	owner *Block    // container block owning list (nil for Doc.Blocks)
	list  *[]*Block // slice holding the child at index
	index int
}

// MoveLines moves the line(s) or block(s) covered by the current selection up
// (delta < 0) or down (delta > 0) as one undo step, preserving the caret and
// selection offsets relative to the moved content.
//
// Inside an unfolded, non-whiteboard multi-line verbatim block (code, math, or
// raw), it moves the selected physical lines within the block. Inside a table,
// it moves body row(s) without displacing the header row or splitting
// vertically merged cells. Otherwise, it moves the selected block(s) within
// their enclosing sibling list (top-level document, column, or blockquote),
// keeping folded sections intact.
func (e *Engine) MoveLines(delta int) bool {
	return e.moveLines(delta, true)
}

// MoveBlocksAtSelection behaves like MoveLines but always moves whole blocks
// or table rows rather than individual physical lines inside a verbatim block.
func (e *Engine) MoveBlocksAtSelection(delta int) bool {
	return e.moveLines(delta, false)
}

func (e *Engine) moveLines(delta int, allowIntraBlock bool) bool {
	if e.ReadOnly || delta == 0 {
		return false
	}
	dir := 1
	if delta < 0 {
		dir = -1
	}

	anchor, caret := e.Anchor, e.Caret
	reversed := anchor > caret
	lo, hi := min(anchor, caret), max(anchor, caret)
	firstLeaf := e.LeafAt(lo)
	lastLeaf := e.LeafAt(hi)

	// When the selection stays inside one unfolded multi-line verbatim text
	// block, move physical '\n'-delimited lines inside that block.
	if allowIntraBlock && firstLeaf.Block.ID == lastLeaf.Block.ID {
		b := firstLeaf.Block
		if isVerbatim(b) && !isWhiteboardBlockLang(b) && !b.Folded && strings.ContainsRune(b.Text(), '\n') {
			return e.moveVerbatimLines(firstLeaf, lo, hi, reversed, dir)
		}
	}

	// Exclude a trailing block when a range selection stops at its offset 0
	// (matching VS Code / Indent behavior after Shift+Down from column 0).
	trailingSep := hi > lo && lastLeaf.Block.ID != firstLeaf.Block.ID && hi == lastLeaf.Start
	effHi := hi
	effLastLeaf := lastLeaf
	if trailingSep {
		effHi = hi - 1
		effLastLeaf = e.LeafAt(effHi)
	}

	loID, loOff := firstLeaf.Block.ID, lo-firstLeaf.Start
	hiID, hiOff := effLastLeaf.Block.ID, effHi-effLastLeaf.Start

	pathA, okA := findBlockPath(nil, &e.Doc.Blocks, firstLeaf.Block.ID)
	pathB, okB := findBlockPath(nil, &e.Doc.Blocks, effLastLeaf.Block.ID)
	if !okA || !okB {
		return false
	}

	// Locate the deepest shared movable sibling slice for pathA and pathB.
	depth := 0
	for depth+1 < len(pathA) && depth+1 < len(pathB) && pathA[depth].index == pathB[depth].index {
		depth++
	}
	stepA, stepB := pathA[depth], pathB[depth]
	for stepA.owner != nil && (stepA.owner.Kind == "row" || stepA.owner.Kind == "columns") {
		if depth == 0 {
			return false
		}
		depth--
		stepA, stepB = pathA[depth], pathB[depth]
	}

	list := stepA.list
	firstIdx := min(stepA.index, stepB.index)
	lastIdx := max(stepA.index, stepB.index)

	var bands []blockBand
	if stepA.owner != nil && stepA.owner.Kind == "table" {
		bands = tableBodyBands(stepA.owner)
	} else {
		bands = siblingBands(*list, e.IsFolded)
	}

	left, right, ok := adjacentBands(bands, firstIdx, lastIdx, dir)
	if !ok {
		return false
	}

	scopeID := ""
	if stepA.owner != nil {
		scopeID = stepA.owner.ID
	}

	beforeVer := e.version
	e.Edit(func() {
		*list = swapAdjacentSlices(*list, left.start, left.end, right.end)
		e.restoreMovedSelection(loID, loOff, hiID, hiOff, trailingSep, reversed, scopeID)
	})
	return e.version != beforeVer
}

// ShiftTableRow moves a row selected by its handle independently of the text
// caret. It returns the row's new index, or the original index on a no-op.
func (e *Engine) ShiftTableRow(id string, row, delta int) int {
	table := e.table(id)
	if table == nil || e.ReadOnly || delta == 0 {
		return row
	}
	left, right, ok := adjacentBands(tableBodyBands(table), row, row, delta)
	if !ok {
		return row
	}
	first, shift := left.start, right.end-right.start+1
	if delta < 0 {
		first, shift = right.start, left.start-right.start
	}
	// A row inside a vertical merge can be completely covered. The first
	// cell of the whole band is always visible.
	cell := table.Children[first].Children[0]
	e.Edit(func() {
		table.Children = swapAdjacentSlices(table.Children, left.start, left.end, right.end)
		e.FocusBlock(cell.ID)
	})
	return row + shift
}

// adjacentBands expands the selection over any folded or merged content
// and returns it and its neighbor in document order.
func adjacentBands(bands []blockBand, first, last, delta int) (blockBand, blockBand, bool) {
	lo, hi := bandIndexOf(bands, first), bandIndexOf(bands, last)
	if lo >= 0 && hi >= lo {
		selected := blockBand{bands[lo].start, bands[hi].end}
		if delta < 0 && lo > 0 {
			return bands[lo-1], selected, true
		}
		if delta > 0 && hi+1 < len(bands) {
			return selected, bands[hi+1], true
		}
	}
	return blockBand{}, blockBand{}, false
}

func (e *Engine) moveVerbatimLines(leaf Leaf, lo, hi int, reversed bool, dir int) bool {
	b := leaf.Block
	text := b.Text()
	totalU16 := leaf.End - leaf.Start
	localLo := lo - leaf.Start
	localHi := hi - leaf.Start
	bLo := ByteOffset(text, localLo)
	bHi := ByteOffset(text, localHi)

	rangeStart := 0
	if nl := strings.LastIndexByte(text[:bLo], '\n'); nl >= 0 {
		rangeStart = nl + 1
	}
	effBHi := bHi
	if bHi > bLo && text[bHi-1] == '\n' {
		effBHi = bHi - 1
	}
	rangeEnd := len(text)
	if nl := strings.IndexByte(text[effBHi:], '\n'); nl >= 0 {
		rangeEnd = effBHi + nl
	}

	var outRuns []Run
	var newLocalLo, newLocalHi int
	runs := b.Runs
	if dir < 0 {
		if rangeStart == 0 {
			return false
		}
		prevStart := 0
		if nl := strings.LastIndexByte(text[:rangeStart-1], '\n'); nl >= 0 {
			prevStart = nl + 1
		}
		uPrevStart := Len(text[:prevStart])
		uRangeStart := Len(text[:rangeStart])
		uRangeEnd := Len(text[:rangeEnd])
		shift := -(uRangeStart - uPrevStart) // -(Len(prevLine) + 1)

		outRuns = make([]Run, 0, len(runs)+3)
		if uPrevStart > 0 {
			outRuns = append(outRuns, SliceRuns(runs, 0, uPrevStart)...)
		}
		outRuns = append(outRuns, SliceRuns(runs, uRangeStart, uRangeEnd)...)
		outRuns = append(outRuns, Run{Text: "\n"})
		outRuns = append(outRuns, SliceRuns(runs, uPrevStart, uRangeStart-1)...)
		if uRangeEnd < totalU16 {
			outRuns = append(outRuns, SliceRuns(runs, uRangeEnd, totalU16)...)
		}
		newLocalLo = localLo + shift
		newLocalHi = localHi + shift
	} else {
		if rangeEnd >= len(text) {
			return false
		}
		nextEnd := len(text)
		if nl := strings.IndexByte(text[rangeEnd+1:], '\n'); nl >= 0 {
			nextEnd = rangeEnd + 1 + nl
		}
		uRangeStart := Len(text[:rangeStart])
		uRangeEnd := Len(text[:rangeEnd])
		uNextEnd := Len(text[:nextEnd])
		shift := uNextEnd - uRangeEnd // Len(nextLine) + 1

		outRuns = make([]Run, 0, len(runs)+3)
		if uRangeStart > 0 {
			outRuns = append(outRuns, SliceRuns(runs, 0, uRangeStart)...)
		}
		outRuns = append(outRuns, SliceRuns(runs, uRangeEnd+1, uNextEnd)...)
		outRuns = append(outRuns, Run{Text: "\n"})
		outRuns = append(outRuns, SliceRuns(runs, uRangeStart, uRangeEnd)...)
		if uNextEnd < totalU16 {
			outRuns = append(outRuns, SliceRuns(runs, uNextEnd, totalU16)...)
		}
		newLocalLo = localLo + shift
		newLocalHi = min(totalU16, localHi+shift)
	}

	newAnchor, newCaret := leaf.Start+newLocalLo, leaf.Start+newLocalHi
	if reversed {
		newAnchor, newCaret = newCaret, newAnchor
	}

	origAnchor, origCaret := e.Anchor, e.Caret
	beforeVer := e.version
	e.Edit(func() {
		b.Runs = Compact(outRuns)
		e.Anchor, e.Caret = newAnchor, newCaret
		e.Explicit = false
	})
	if e.version == beforeVer && e.OnChange != nil && (e.Anchor != origAnchor || e.Caret != origCaret) {
		e.OnChange()
	}
	return true
}

func (e *Engine) restoreMovedSelection(loID string, loOff int, hiID string, hiOff int, trailingSep, reversed bool, scopeID string) {
	e.InvalidateIndex()
	loLeaf, okLo := e.LeafByID(loID)
	hiLeaf, okHi := e.LeafByID(hiID)
	if !okLo || !okHi {
		return
	}
	newLo := loLeaf.Start + min(loOff, loLeaf.End-loLeaf.Start)
	newHi := hiLeaf.Start + min(hiOff, hiLeaf.End-hiLeaf.Start)
	if trailingSep {
		nextPos := hiLeaf.End + 1
		if nextPos <= e.TextLength() {
			nextLeaf := e.LeafAt(nextPos)
			if nextLeaf.Block.ID != hiLeaf.Block.ID && (scopeID == "" || e.isWithinBlock(nextLeaf.Block.ID, scopeID)) {
				newHi = nextLeaf.Start
			}
		}
	}
	if reversed {
		e.Anchor, e.Caret = newHi, newLo
	} else {
		e.Anchor, e.Caret = newLo, newHi
	}
	e.Explicit = false
}

func (e *Engine) isWithinBlock(blockID, scopeID string) bool {
	if blockID == scopeID {
		return true
	}
	scope := e.BlockByID(scopeID)
	target := e.BlockByID(blockID)
	if scope == nil || target == nil {
		return false
	}
	return e.contains(scope, target)
}

func findBlockPath(owner *Block, list *[]*Block, targetID string) ([]pathStep, bool) {
	for i, b := range *list {
		if b.ID == targetID {
			return []pathStep{{owner: owner, list: list, index: i}}, true
		}
		if len(b.Children) > 0 {
			if rest, ok := findBlockPath(b, &b.Children, targetID); ok {
				return append([]pathStep{{owner: owner, list: list, index: i}}, rest...), true
			}
		}
	}
	return nil, false
}

// siblingBands partitions a sibling block list into atomic visible units where
// each folded block owns the hidden blocks in its foldReach.
func siblingBands(list []*Block, isFolded func(*Block) bool) []blockBand {
	bands := make([]blockBand, 0, len(list))
	for i := 0; i < len(list); {
		reach := 0
		if isFolded(list[i]) {
			reach = foldReach(list, i)
		}
		bands = append(bands, blockBand{start: i, end: i + reach})
		i += 1 + reach
	}
	return bands
}

// tableBodyBands groups vertically merged rows and excludes the header
// and any rows merged into it.
func tableBodyBands(table *Block) []blockBand {
	n := len(table.Children)
	if n == 0 {
		return nil
	}
	maxEnd := make([]int, n)
	for r, row := range table.Children {
		maxEnd[r] = r
		for _, cell := range row.Children {
			_, span := Span(cell)
			if end := min(n-1, r+span-1); end > maxEnd[r] {
				maxEnd[r] = end
			}
		}
	}
	bands := make([]blockBand, 0, n)
	for i := 0; i < n; {
		end := maxEnd[i]
		for j := i; j <= end; j++ {
			if maxEnd[j] > end {
				end = maxEnd[j]
			}
		}
		if i > 0 || table.NoHeader {
			bands = append(bands, blockBand{start: i, end: end})
		}
		i = end + 1
	}
	return bands
}

func bandIndexOf(bands []blockBand, idx int) int {
	for i, b := range bands {
		if idx >= b.start && idx <= b.end {
			return i
		}
	}
	return -1
}

// swapAdjacentSlices swaps list[aStart:aEnd+1] with list[aEnd+1:bEnd+1].
func swapAdjacentSlices(list []*Block, aStart, aEnd, bEnd int) []*Block {
	out := make([]*Block, 0, len(list))
	out = append(out, list[:aStart]...)
	out = append(out, list[aEnd+1:bEnd+1]...)
	out = append(out, list[aStart:aEnd+1]...)
	out = append(out, list[bEnd+1:]...)
	return out
}
