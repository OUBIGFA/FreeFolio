package mermaid

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

type c4ElemKind uint8

const (
	c4KindPerson c4ElemKind = iota
	c4KindSystem
	c4KindContainer
	c4KindComponent
)

type c4ShapeStyle uint8

const (
	c4ShapeBox c4ShapeStyle = iota
	c4ShapePerson
	c4ShapeDB
	c4ShapeQueue
)

type c4Element struct {
	alias      string
	label      string
	techn      string
	metaLines  string
	descr      string
	descrLines string
	kind       c4ElemKind
	shape      c4ShapeStyle
	external   bool
	boundary   int // index into boundaries, or -1
	order      int
	tone       uint8

	x, y    float32
	w, h    float32
	titleH  float32
	metaH   float32
	descrH  float32
	shapeID int
}

type c4Boundary struct {
	alias     string
	label     string
	kindLabel string
	parent    int // parent boundary index, or -1
	tone      uint8
	elemIDs   []int // direct & nested element indices
	children  []int // direct child boundary indices

	x, y    float32
	w, h    float32
	shapeID int
}

type c4Rel struct {
	fromIdx int
	toIdx   int
	label   string
	techn   string
	biDir   bool
	lineNo  int
}

const (
	c4PadX          float32 = 28
	c4PadY          float32 = 24
	c4TitleSize     float32 = 15
	c4CardTitleSize float32 = 13
	c4MetaSize      float32 = 10.5
	c4DescrSize     float32 = 11.5
	c4EdgeSize      float32 = 11
	c4BoundSize     float32 = 12
	c4CardMinW      float32 = 186
	c4CardMaxW      float32 = 244
	c4GapX          float32 = 108
	c4GapY          float32 = 92
	c4BoundPadX     float32 = 24
	c4BoundPadTop   float32 = 22
	c4BoundPadBot   float32 = 42 // room for bottom-left C4 boundary title
	c4PersonHeadR   float32 = 10.5
	c4PersonTopDrop float32 = 16
)

type c4TopBlock struct {
	isBound  bool
	boundIdx int
	elemIdx  int
	elems    []int
	w, h     float32
	x, y     float32
	rank     int
	sideOf   int // if >= 0, external sink placed cleanly beside that boundary block
	sideDir  int // -1 = left column, +1 = right column
}

func layoutC4(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("C4 diagram has no elements")
	}

	title := strings.TrimSpace(fmTitle)
	type c4PendingRel struct {
		fromAlias string
		toAlias   string
		label     string
		techn     string
		biDir     bool
		lineNo    int
	}
	var elems []*c4Element
	elemByAlias := make(map[string]int)
	var boundaries []*c4Boundary
	boundByAlias := make(map[string]int)
	var pendingRels []c4PendingRel
	var rels []c4Rel
	var boundStack []int
	var boundLineStack []int
	lastClosedBoundIdx := -1
	lastClosedBoundLine := 0
	maxPerRow := 3
	inAccDescr := false

	addElemToBounds := func(eIdx int) {
		for _, bIdx := range boundStack {
			boundaries[bIdx].elemIDs = append(boundaries[bIdx].elemIDs, eIdx)
		}
	}

	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if inAccDescr {
			if strings.Contains(t, "}") {
				inAccDescr = false
			}
			continue
		}
		if t == "{" && lastClosedBoundIdx >= 0 {
			boundStack = append(boundStack, lastClosedBoundIdx)
			boundLineStack = append(boundLineStack, lastClosedBoundLine)
			lastClosedBoundIdx = -1
			continue
		}
		lastClosedBoundIdx = -1
		if t == "}" {
			if len(boundStack) == 0 {
				return Diagram{}, fmt.Errorf("line %d: unexpected closing brace", lineNo)
			}
			boundStack = boundStack[:len(boundStack)-1]
			boundLineStack = boundLineStack[:len(boundLineStack)-1]
			continue
		}

		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(low, "acctitle"):
			continue
		case low == "accdescr" || strings.HasPrefix(low, "accdescr ") || strings.HasPrefix(low, "accdescr:") || strings.HasPrefix(low, "accdescr{"):
			if strings.Contains(t, "{") && !strings.Contains(t, "}") {
				inAccDescr = true
			}
			continue
		case strings.HasPrefix(low, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t' || t[5] == ':'):
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[5:]), ":"))
			if cand := unquoteMermaidText(rest); cand != "" {
				title = cand
			}
			continue
		}

		// Parse function-style C4 statement: Name(arg1, arg2, ...) [{]
		fnName, args, named, opensBlock, ok := parseC4Call(t)
		if !ok {
			return Diagram{}, fmt.Errorf("line %d: unrecognized C4 statement %q", lineNo, t)
		}
		fnLow := strings.ToLower(fnName)
		switch fnLow {
		case "updateelementstyle", "updaterelstyle", "addreltag", "addelementtag", "addboundarytag", "showlegend":
			continue
		case "updatelayoutconfig":
			if v := c4Arg(args, named, 0, "c4shapeinrow"); v != "" {
				var n int
				if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 1 && n <= 6 {
					maxPerRow = n
				}
			}
			continue
		}

		// Boundaries (Enterprise_Boundary, System_Boundary, Container_Boundary, Boundary, Deployment_Node/Node with '{').
		if kindLabel, isBound := c4BoundaryKind(fnLow, opensBlock); isBound {
			alias := c4Arg(args, named, 0, "alias")
			label := c4Arg(args, named, 1, "label")
			if label == "" {
				label = alias
			}
			if customType := c4Arg(args, named, 2, "type"); customType != "" {
				kindLabel = customType
			}
			parent := -1
			if len(boundStack) > 0 {
				parent = boundStack[len(boundStack)-1]
			}
			bIdx := len(boundaries)
			b := &c4Boundary{
				alias:     alias,
				label:     label,
				kindLabel: kindLabel,
				parent:    parent,
				tone:      c4BoundaryTone(fnLow, bIdx),
			}
			boundaries = append(boundaries, b)
			if alias != "" {
				boundByAlias[alias] = bIdx
			}
			if parent >= 0 {
				boundaries[parent].children = append(boundaries[parent].children, bIdx)
			}
			if opensBlock {
				boundStack = append(boundStack, bIdx)
				boundLineStack = append(boundLineStack, lineNo)
			} else {
				lastClosedBoundIdx = bIdx
				lastClosedBoundLine = lineNo
			}
			continue
		}

		// Relationships (Rel, BiRel, Rel_U/D/L/R, Rel_Back, RelIndex) — resolved after all elements are registered.
		if isRel, biDir, indexed, reverse := c4RelKind(fnLow); isRel {
			offset := 0
			idxPrefix := ""
			if indexed {
				idxPrefix = c4Arg(args, named, 0, "index")
				offset = 1
			}
			fromAlias := c4Arg(args, named, offset, "from")
			toAlias := c4Arg(args, named, offset+1, "to")
			label := c4Arg(args, named, offset+2, "label")
			techn := c4Arg(args, named, offset+3, "techn")
			if idxPrefix != "" && label != "" {
				label = idxPrefix + ". " + label
			}
			if reverse {
				fromAlias, toAlias = toAlias, fromAlias
			}
			pendingRels = append(pendingRels, c4PendingRel{
				fromAlias: fromAlias,
				toAlias:   toAlias,
				label:     replaceLabelBreaks(label),
				techn:     techn,
				biDir:     biDir,
				lineNo:    lineNo,
			})
			continue
		}

		// Elements (Person, System, Container, Component, Node + _Ext / Db / Queue variants).
		if kind, shape, ext, hasTechn, isElem := c4ElementKind(fnLow); isElem {
			alias := c4Arg(args, named, 0, "alias")
			label := c4Arg(args, named, 1, "label")
			if alias == "" {
				return Diagram{}, fmt.Errorf("line %d: C4 element requires an alias", lineNo)
			}
			if label == "" {
				label = alias
			}
			var techn, descr string
			if hasTechn {
				techn = c4Arg(args, named, 2, "techn")
				descr = c4Arg(args, named, 3, "descr")
			} else {
				descr = c4Arg(args, named, 2, "descr")
				if tArg := named["techn"]; tArg != "" {
					techn = tArg
				}
			}
			bIdx := -1
			if len(boundStack) > 0 {
				bIdx = boundStack[len(boundStack)-1]
			}
			eIdx := len(elems)
			el := &c4Element{
				alias:    alias,
				label:    replaceLabelBreaks(label),
				techn:    techn,
				descr:    replaceLabelBreaks(descr),
				kind:     kind,
				shape:    shape,
				external: ext,
				boundary: bIdx,
				order:    eIdx,
				tone:     c4ElementTone(kind, ext),
			}
			elems = append(elems, el)
			elemByAlias[alias] = eIdx
			addElemToBounds(eIdx)
			continue
		}

		return Diagram{}, fmt.Errorf("line %d: unsupported C4 statement %q", lineNo, fnName)
	}

	if len(boundStack) > 0 {
		return Diagram{}, fmt.Errorf("line %d: unclosed C4 boundary block", boundLineStack[len(boundLineStack)-1])
	}
	if len(elems) == 0 {
		return Diagram{}, errors.New("C4 diagram has no elements")
	}

	resolveC4Alias := func(alias string) (int, bool) {
		if idx, ok := elemByAlias[alias]; ok {
			return idx, true
		}
		if bIdx, ok := boundByAlias[alias]; ok && len(boundaries[bIdx].elemIDs) > 0 {
			return boundaries[bIdx].elemIDs[0], true
		}
		return 0, false
	}
	for _, pr := range pendingRels {
		fi, okF := resolveC4Alias(pr.fromAlias)
		if !okF {
			return Diagram{}, fmt.Errorf("line %d: unknown C4 element %q", pr.lineNo, pr.fromAlias)
		}
		ti, okT := resolveC4Alias(pr.toAlias)
		if !okT {
			return Diagram{}, fmt.Errorf("line %d: unknown C4 element %q", pr.lineNo, pr.toAlias)
		}
		rels = append(rels, c4Rel{
			fromIdx: fi,
			toIdx:   ti,
			label:   pr.label,
			techn:   pr.techn,
			biDir:   pr.biDir,
			lineNo:  pr.lineNo,
		})
	}

	// Measure every element card.
	for _, el := range elems {
		measureC4Element(el, measure)
	}

	// Measure relation labels so horizontal/vertical channels always give labels room.
	relLabelText := make([]string, len(rels))
	relLabelW := make([]float32, len(rels))
	relLabelH := make([]float32, len(rels))
	for i, r := range rels {
		txt := r.label
		if r.techn != "" {
			if txt != "" {
				txt += "\n[" + r.techn + "]"
			} else {
				txt = "[" + r.techn + "]"
			}
		}
		relLabelText[i] = txt
		if txt != "" {
			w, h := measure(txt, c4EdgeSize, false)
			relLabelW[i], relLabelH[i] = w+8, h+4
		}
	}

	// Precompute exact horizontal self-loop extents per element so multi-ring
	// self-loops never overlap neighboring sibling cards or boundary walls.
	elemSelfLeft := make([]float32, len(elems))
	elemSelfRight := make([]float32, len(elems))
	{
		simCnt := make([]int, len(elems))
		for ei, r := range rels {
			if r.fromIdx != r.toIdx {
				continue
			}
			idx := r.fromIdx
			cnt := simCnt[idx]
			simCnt[idx] = cnt + 1
			if cnt%2 == 0 {
				apex := max(float32(25.5), elemSelfRight[idx]+16)
				next := apex + 10
				if txt := relLabelText[ei]; txt != "" {
					lw, _ := measure(txt, c4EdgeSize, false)
					next = apex + 8 + lw + 10
				}
				elemSelfRight[idx] = next
			} else {
				apex := max(float32(25.5), elemSelfLeft[idx]+16)
				next := apex + 10
				if txt := relLabelText[ei]; txt != "" {
					lw, _ := measure(txt, c4EdgeSize, false)
					next = apex + 8 + lw + 10
				}
				elemSelfLeft[idx] = next
			}
		}
	}

	// Build top-level layout blocks: each top-level boundary (parent == -1) is one
	// atomic block whose internal elements are laid out recursively first; every
	// ungrouped element is its own atomic block.
	var blocks []*c4TopBlock
	elemToBlock := make([]int, len(elems))
	for i := range elemToBlock {
		elemToBlock[i] = -1
	}

	// Helper: recursively lay out a boundary's contents in local coordinates (origin 0,0).
	var layoutBoundaryLocal func(bIdx int) (float32, float32)
	layoutBoundaryLocal = func(bIdx int) (float32, float32) {
		b := boundaries[bIdx]
		// Direct items inside this boundary: child boundaries + direct elements.
		type subItem struct {
			isBound           bool
			idx               int
			elems             []int
			w, h              float32
			leftExt, rightExt float32
			x, y              float32
		}
		var items []subItem
		elemToSub := make(map[int]int)
		for _, cb := range b.children {
			if len(boundaries[cb].elemIDs) == 0 {
				continue
			}
			cw, ch := layoutBoundaryLocal(cb)
			si := len(items)
			items = append(items, subItem{isBound: true, idx: cb, elems: boundaries[cb].elemIDs, w: cw, h: ch})
			for _, eid := range boundaries[cb].elemIDs {
				elemToSub[eid] = si
			}
		}
		for _, el := range elems {
			if el.boundary == bIdx {
				si := len(items)
				items = append(items, subItem{
					isBound:  false,
					idx:      el.order,
					elems:    []int{el.order},
					w:        el.w,
					h:        el.h,
					leftExt:  elemSelfLeft[el.order],
					rightExt: elemSelfRight[el.order],
				})
				elemToSub[el.order] = si
			}
		}
		if len(items) == 0 {
			b.w, b.h = 180, 90
			return b.w, b.h
		}

		// Determine rows inside the boundary using internal relations, capped at maxPerRow.
		subRanks := assignC4ItemRanks(len(items), elemToSub, rels, maxPerRow)
		maxR := 0
		for _, r := range subRanks {
			maxR = max(maxR, r)
		}
		rows := make([][]int, maxR+1)
		for idx, r := range subRanks {
			rows[r] = append(rows[r], idx)
		}

		// Compute label-aware gaps between items inside this boundary.
		colGap := c4GapX
		rowGap := c4GapY
		for ri, r := range rels {
			si, ok1 := elemToSub[r.fromIdx]
			sj, ok2 := elemToSub[r.toIdx]
			if !ok1 || !ok2 || si == sj {
				continue
			}
			if subRanks[si] == subRanks[sj] {
				colGap = max(colGap, relLabelW[ri]+40)
			} else {
				rowGap = max(rowGap, relLabelH[ri]+58)
			}
		}

		itemGap := func(prevID, curID int) float32 {
			return max(colGap, items[prevID].rightExt+items[curID].leftExt+24)
		}

		var maxRowW float32
		rowW := make([]float32, len(rows))
		rowH := make([]float32, len(rows))
		for r, ids := range rows {
			var rw, rh float32
			if len(ids) > 0 {
				rw += items[ids[0]].leftExt
			}
			for k, id := range ids {
				if k > 0 {
					rw += itemGap(ids[k-1], id)
				}
				rw += items[id].w
				rh = max(rh, items[id].h)
			}
			if len(ids) > 0 {
				rw += items[ids[len(ids)-1]].rightExt
			}
			rowW[r], rowH[r] = rw, rh
			maxRowW = max(maxRowW, rw)
		}

		titleTxt := c4BoundaryTitleText(b)
		tw, _ := measure(titleTxt, c4BoundSize, true)
		innerW := max(maxRowW, tw+16)

		curY := c4BoundPadTop
		for r, ids := range rows {
			curX := c4BoundPadX + (innerW-rowW[r])/2
			if len(ids) > 0 {
				curX += items[ids[0]].leftExt
			}
			for k, id := range ids {
				if k > 0 {
					curX += itemGap(ids[k-1], id)
				}
				ix := curX
				iy := curY + (rowH[r]-items[id].h)/2
				shiftC4SubItem(items[id].isBound, items[id].idx, ix, iy, elems, boundaries)
				curX += items[id].w
			}
			curY += rowH[r]
			if r < len(rows)-1 {
				curY += rowGap
			}
		}
		b.x, b.y = 0, 0
		b.w = innerW + 2*c4BoundPadX
		b.h = curY + c4BoundPadBot
		return b.w, b.h
	}

	// Collect top-level blocks in declaration order.
	seenBound := make(map[int]bool)
	for _, el := range elems {
		topB := c4TopBoundaryOf(el.boundary, boundaries)
		if topB >= 0 {
			if seenBound[topB] {
				continue
			}
			seenBound[topB] = true
			bw, bh := layoutBoundaryLocal(topB)
			bi := len(blocks)
			blocks = append(blocks, &c4TopBlock{
				isBound:  true,
				boundIdx: topB,
				elems:    boundaries[topB].elemIDs,
				w:        bw,
				h:        bh,
				sideOf:   -1,
			})
			for _, eid := range boundaries[topB].elemIDs {
				elemToBlock[eid] = bi
			}
		} else {
			bi := len(blocks)
			blocks = append(blocks, &c4TopBlock{
				isBound: false,
				elemIdx: el.order,
				elems:   []int{el.order},
				w:       el.w,
				h:       el.h,
				sideOf:  -1,
			})
			elemToBlock[el.order] = bi
		}
	}

	// Detect external sink elements fed solely by a multi-row boundary whose source
	// element has an unobstructed line of sight to the right or left edge of the boundary.
	hasSideBlocker := func(bBlk *c4TopBlock, srcEl *c4Element, dir int) bool {
		sy0, sy1 := srcEl.y, srcEl.y+srcEl.h
		for _, eid := range bBlk.elems {
			other := elems[eid]
			if other == srcEl {
				continue
			}
			// Check vertical overlap on the same band.
			if other.y >= sy1 || other.y+other.h <= sy0 {
				continue
			}
			if dir > 0 && other.x >= srcEl.x+srcEl.w-1 {
				return true
			}
			if dir < 0 && other.x+other.w <= srcEl.x+1 {
				return true
			}
		}
		return false
	}

	leftColOf := make(map[int][]int)
	rightColOf := make(map[int][]int)
	for bi, blk := range blocks {
		if blk.isBound {
			continue
		}
		srcBound := -1
		var srcElems []*c4Element
		hasOut := false
		for _, rel := range rels {
			fb, tb := elemToBlock[rel.fromIdx], elemToBlock[rel.toIdx]
			if fb == bi && tb != bi {
				hasOut = true
				break
			}
			if tb == bi && fb != bi {
				if !blocks[fb].isBound || (srcBound >= 0 && srcBound != fb) {
					srcBound = -2
					break
				}
				srcBound = fb
				srcElems = append(srcElems, elems[rel.fromIdx])
			}
		}
		if hasOut || srcBound < 0 || blocks[srcBound].h < 220 || len(srcElems) == 0 {
			continue
		}
		canRight := true
		for _, se := range srcElems {
			if hasSideBlocker(blocks[srcBound], se, +1) {
				canRight = false
				break
			}
		}
		if canRight {
			blk.sideOf = srcBound
			blk.sideDir = +1
			rightColOf[srcBound] = append(rightColOf[srcBound], bi)
			continue
		}
		canLeft := true
		for _, se := range srcElems {
			if hasSideBlocker(blocks[srcBound], se, -1) {
				canLeft = false
				break
			}
		}
		if canLeft {
			blk.sideOf = srcBound
			blk.sideDir = -1
			leftColOf[srcBound] = append(leftColOf[srcBound], bi)
		}
	}

	// Rank remaining main-flow top-level blocks (with Sugiyama rank tightening for root nodes).
	var mainBlocks []int
	mainIdxOf := make(map[int]int)
	for bi, blk := range blocks {
		if blk.sideOf >= 0 {
			continue
		}
		mainIdxOf[bi] = len(mainBlocks)
		mainBlocks = append(mainBlocks, bi)
	}
	mainElemToIdx := make(map[int]int)
	for _, bi := range mainBlocks {
		mi := mainIdxOf[bi]
		for _, eid := range blocks[bi].elems {
			mainElemToIdx[eid] = mi
		}
	}
	mainRanks := assignC4ItemRanks(len(mainBlocks), mainElemToIdx, rels, maxPerRow)
	maxMainR := 0
	for i, bi := range mainBlocks {
		blocks[bi].rank = mainRanks[i]
		maxMainR = max(maxMainR, mainRanks[i])
	}

	// Compute generous inter-block horizontal and vertical gaps based on cross-block edge labels.
	topColGap := c4GapX
	topRowGap := c4GapY
	leftGap := c4GapX + 24
	rightGap := c4GapX + 24
	for ri, rel := range rels {
		fb, tb := elemToBlock[rel.fromIdx], elemToBlock[rel.toIdx]
		if fb == tb {
			continue
		}
		if blocks[tb].sideOf == fb || blocks[fb].sideOf == tb {
			sb := blocks[tb]
			if sb.sideOf < 0 {
				sb = blocks[fb]
			}
			if sb.sideDir < 0 {
				leftGap = max(leftGap, relLabelW[ri]+48)
			} else {
				rightGap = max(rightGap, relLabelW[ri]+48)
			}
		} else if blocks[fb].rank == blocks[tb].rank {
			topColGap = max(topColGap, relLabelW[ri]+44)
		} else {
			topRowGap = max(topRowGap, relLabelH[ri]+58)
		}
	}

	// Place main-flow blocks row by row (including any attached left/right sink columns),
	// ordering each row by barycenter against adjacent ranks to minimize edge crossings.
	rows := make([][]int, maxMainR+1)
	for _, bi := range mainBlocks {
		rows[blocks[bi].rank] = append(rows[blocks[bi].rank], bi)
	}
	orderC4Rows(rows, elemToBlock, rels)

	effW := make([]float32, len(blocks))
	effH := make([]float32, len(blocks))
	leftPad := make([]float32, len(blocks))
	for bi, blk := range blocks {
		var selfL, selfR float32
		if !blk.isBound {
			selfL = elemSelfLeft[blk.elemIdx]
			selfR = elemSelfRight[blk.elemIdx]
		}
		effW[bi] = blk.w
		effH[bi] = blk.h
		if sinks := leftColOf[bi]; len(sinks) > 0 {
			var maxSW, sumSH, maxSR float32
			for k, si := range sinks {
				sL, sR := float32(0), float32(0)
				if !blocks[si].isBound {
					sL = elemSelfLeft[blocks[si].elemIdx]
					sR = elemSelfRight[blocks[si].elemIdx]
				}
				maxSW = max(maxSW, blocks[si].w+sL)
				maxSR = max(maxSR, sR)
				if k > 0 {
					sumSH += 44
				}
				sumSH += blocks[si].h
			}
			leftPad[bi] = maxSW + max(leftGap, maxSR+selfL+24)
			effW[bi] += leftPad[bi]
			effH[bi] = max(effH[bi], sumSH)
		} else if selfL > 0 {
			leftPad[bi] = selfL
			effW[bi] += selfL
		}
		if sinks := rightColOf[bi]; len(sinks) > 0 {
			var maxSW, sumSH, maxSL float32
			for k, si := range sinks {
				sL, sR := float32(0), float32(0)
				if !blocks[si].isBound {
					sL = elemSelfLeft[blocks[si].elemIdx]
					sR = elemSelfRight[blocks[si].elemIdx]
				}
				maxSW = max(maxSW, blocks[si].w+sR)
				maxSL = max(maxSL, sL)
				if k > 0 {
					sumSH += 44
				}
				sumSH += blocks[si].h
			}
			effW[bi] += max(rightGap, selfR+maxSL+24) + maxSW
			effH[bi] = max(effH[bi], sumSH)
		} else if selfR > 0 {
			effW[bi] += selfR
		}
	}

	var maxTopW float32
	rowW := make([]float32, len(rows))
	rowH := make([]float32, len(rows))
	for r, list := range rows {
		var rw, rh float32
		for k, bi := range list {
			if k > 0 {
				rw += topColGap
			}
			rw += effW[bi]
			rh = max(rh, effH[bi])
		}
		rowW[r], rowH[r] = rw, rh
		maxTopW = max(maxTopW, rw)
	}

	placeSideSinks := func(bi int, blk *c4TopBlock, sinks []int, sx float32, by float32) {
		type sinkTarget struct {
			bi    int
			wantY float32
		}
		targets := make([]sinkTarget, 0, len(sinks))
		for _, si := range sinks {
			var sumY float32
			var cnt int
			for _, rel := range rels {
				if elemToBlock[rel.toIdx] == si && elemToBlock[rel.fromIdx] == bi {
					srcEl := elems[rel.fromIdx]
					sumY += srcEl.y + srcEl.h/2
					cnt++
				}
			}
			wantY := by + blk.h/2
			if cnt > 0 {
				wantY = sumY / float32(cnt)
			}
			targets = append(targets, sinkTarget{bi: si, wantY: wantY})
		}
		slices.SortStableFunc(targets, func(a, b sinkTarget) int {
			if a.wantY < b.wantY {
				return -1
			}
			if a.wantY > b.wantY {
				return 1
			}
			return a.bi - b.bi
		})
		var prevBottom float32 = -1e9
		for _, tg := range targets {
			sb := blocks[tg.bi]
			sy := tg.wantY - sb.h/2
			if sy < prevBottom+36 {
				sy = prevBottom + 36
			}
			sb.x, sb.y = sx, sy
			shiftC4TopBlock(sb, sx, sy, elems, boundaries)
			prevBottom = sy + sb.h
		}
	}

	curY := float32(0)
	for r, list := range rows {
		curX := (maxTopW - rowW[r]) / 2
		for k, bi := range list {
			if k > 0 {
				curX += topColGap
			}
			blk := blocks[bi]
			bx := curX + leftPad[bi]
			by := curY + (rowH[r]-blk.h)/2
			blk.x, blk.y = bx, by
			shiftC4TopBlock(blk, bx, by, elems, boundaries)

			if sinks := leftColOf[bi]; len(sinks) > 0 {
				var maxSW, maxSR float32
				for _, si := range sinks {
					maxSW = max(maxSW, blocks[si].w)
					if !blocks[si].isBound {
						maxSR = max(maxSR, elemSelfRight[blocks[si].elemIdx])
					}
				}
				selfL := float32(0)
				if !blk.isBound {
					selfL = elemSelfLeft[blk.elemIdx]
				}
				placeSideSinks(bi, blk, sinks, bx-max(leftGap, maxSR+selfL+24)-maxSW, by)
			}
			if sinks := rightColOf[bi]; len(sinks) > 0 {
				var maxSL float32
				for _, si := range sinks {
					if !blocks[si].isBound {
						maxSL = max(maxSL, elemSelfLeft[blocks[si].elemIdx])
					}
				}
				selfR := float32(0)
				if !blk.isBound {
					selfR = elemSelfRight[blk.elemIdx]
				}
				placeSideSinks(bi, blk, sinks, bx+blk.w+max(rightGap, selfR+maxSL+24), by)
			}
			curX += effW[bi]
		}
		curY += rowH[r]
		if r < len(rows)-1 {
			curY += topRowGap
		}
	}

	// Align single-parent upstream elements (e.g. a lone Person feeding one container inside a boundary)
	// directly above their target element so the connecting arrow drops straight down.
	for r := 0; r < len(rows)-1; r++ {
		if len(rows[r]) != 1 {
			continue
		}
		bi := rows[r][0]
		blk := blocks[bi]
		if blk.isBound {
			continue
		}
		var sumX float32
		var cnt int
		for _, rel := range rels {
			if elemToBlock[rel.fromIdx] == bi && elemToBlock[rel.toIdx] != bi {
				dst := elems[rel.toIdx]
				sumX += dst.x + dst.w/2
				cnt++
			}
		}
		if cnt > 0 {
			wantX := sumX/float32(cnt) - blk.w/2
			dx := wantX - blk.x
			blk.x = wantX
			shiftC4TopBlock(blk, dx, 0, elems, boundaries)
		}
	}

	// Compute tight diagram bounds and normalize into positive coordinates.
	minX, minY := float32(1e9), float32(1e9)
	maxX, maxY := float32(-1e9), float32(-1e9)
	for i, el := range elems {
		minX = min(minX, el.x-elemSelfLeft[i]-8)
		minY = min(minY, el.y)
		maxX = max(maxX, el.x+el.w+elemSelfRight[i]+8)
		maxY = max(maxY, el.y+el.h)
	}
	for _, b := range boundaries {
		if len(b.elemIDs) == 0 {
			continue
		}
		minX = min(minX, b.x)
		minY = min(minY, b.y)
		maxX = max(maxX, b.x+b.w)
		maxY = max(maxY, b.y+b.h)
	}

	var titleW, titleH float32
	topOffset := c4PadY
	if title != "" {
		titleW, titleH = measure(title, c4TitleSize, true)
		topOffset += titleH + 18
	}

	contentW := maxX - minX
	totalW := max(contentW+2*c4PadX, titleW+2*c4PadX)
	totalH := (maxY - minY) + topOffset + c4PadY
	shiftX := (totalW-contentW)/2 - minX
	shiftY := topOffset - minY

	for _, el := range elems {
		el.x += shiftX
		el.y += shiftY
	}
	for _, b := range boundaries {
		if len(b.elemIDs) == 0 {
			continue
		}
		b.x += shiftX
		b.y += shiftY
	}

	d := Diagram{
		Kind: "c4",
		W:    totalW,
		H:    totalH,
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     c4PadX,
			Y:     c4PadY,
			W:     totalW - 2*c4PadX,
			H:     titleH,
			Size:  c4TitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Register boundaries as RoleSubgraph (outermost first) with bottom-left titles.
	var blockedBoxes [][4]float32
	var boundTitleObs []detourRect
	for _, b := range boundaries {
		if len(b.elemIDs) == 0 {
			continue
		}
		d.Shapes = append(d.Shapes, ShapeOp{
			Kind: ShapeRound, Role: RoleSubgraph,
			X: b.x, Y: b.y, W: b.w, H: b.h, Radius: 14, Dashed: true,
		})
		b.shapeID = len(d.Shapes)
		d.Ops = append(d.Ops, DrawOp{
			X:      b.x,
			Y:      b.y,
			W:      b.w,
			H:      b.h,
			Radius: 14,
			Fill:   Ink{Kind: InkToneFill, Tone: b.tone},
			Stroke: Ink{Kind: InkToneLine, Tone: b.tone},
			Width:  1.35,
			Alpha:  0.34,
			Dash:   true,
			Shape:  b.shapeID,
		})
		// Bottom-left C4 boundary label + [type] badge so top incoming arrows never collide with it.
		bTitle := b.label
		bw, bh := measure(bTitle, c4BoundSize, true)
		bx := b.x + 16
		by := b.y + b.h - bh - 12
		d.Labels = append(d.Labels, LabelOp{
			Text:  bTitle,
			X:     bx,
			Y:     by,
			W:     bw + 2,
			H:     bh,
			Size:  c4BoundSize,
			Bold:  true,
			Align: -1,
			Role:  RoleSubgraph,
			Ink:   Ink{Kind: InkToneText, Tone: b.tone},
			Shape: b.shapeID,
		})
		titleRight := bx + bw + 6
		if b.kindLabel != "" {
			tag := "[" + b.kindLabel + "]"
			tw, th := measure(tag, c4MetaSize, false)
			d.Labels = append(d.Labels, LabelOp{
				Text:  tag,
				X:     titleRight,
				Y:     by + (bh-th)/2,
				W:     tw + 2,
				H:     th,
				Size:  c4MetaSize,
				Align: -1,
				Role:  RoleSubgraph,
				Ink:   Ink{Kind: InkMuted},
				Shape: b.shapeID,
			})
			titleRight += tw + 4
		}
		blockedBoxes = append(blockedBoxes, [4]float32{bx - 4, by - 4, titleRight + 4, by + bh + 4})
		boundTitleObs = append(boundTitleObs, detourRect{bx - 6, by - 6, titleRight + 6, by + bh + 6})
	}

	// 2. Register all C4 elements in d.Shapes so edge From/To indices are ready.
	for _, el := range elems {
		d.Shapes = append(d.Shapes, ShapeOp{
			Kind: ShapeRound, Role: RoleNode,
			X: el.x, Y: el.y, W: el.w, H: el.h, Radius: 10,
		})
		el.shapeID = len(d.Shapes)
		blockedBoxes = append(blockedBoxes, [4]float32{el.x - 4, el.y - 4, el.x + el.w + 4, el.y + el.h + 4})
	}

	// 3. Plan separated ports per element side: same-row edges use left/right,
	// cross-row edges use bottom/top so diagonal crossings never fight horizontal arrows.
	type c4Side uint8
	const (
		c4Top c4Side = iota
		c4Bottom
		c4Left
		c4Right
	)
	type c4EdgePort struct {
		fs, ts   c4Side
		fSlot    float32
		tSlot    float32
		crossing bool
	}
	// Emit relationship paths: self-loops first, then direct clear curves, then
	// obstacle-free detours with port spreading, and finally collision-free labels.
	pathIDs := make([]int, len(rels))
	for ei, rel := range rels {
		a, b := elems[rel.fromIdx], elems[rel.toIdx]
		d.Paths = append(d.Paths, PathOp{Role: RoleEdge, From: a.shapeID, To: b.shapeID})
		pathIDs[ei] = len(d.Paths)
	}

	hardBaseObs := append([]detourRect(nil), boundTitleObs...)
	edgeSegs := make([][][2][2]float32, len(rels))
	var usedPorts [][2]float32

	// Pass 3a: Self-referencing Rel(a, a, ...) alternating right/left so multiple
	// self-loops on one element never overlap labels or cross inner arcs.
	selfLoops := make(map[int]int)
	selfRightExt := make(map[int]float32)
	selfLeftExt := make(map[int]float32)
	selfRightHalfH := make(map[int]float32)
	selfLeftHalfH := make(map[int]float32)
	for ei, rel := range rels {
		if rel.fromIdx != rel.toIdx {
			continue
		}
		a := elems[rel.fromIdx]
		pathID := pathIDs[ei]
		cnt := selfLoops[rel.fromIdx]
		selfLoops[rel.fromIdx] = cnt + 1

		bodyTop := a.y
		if a.shape == c4ShapePerson {
			bodyTop += c4PersonTopDrop
		}
		bodyH := a.y + a.h - bodyTop
		rightSide := cnt%2 == 0
		ring := cnt / 2
		yFrac := max(float32(0.14), float32(0.28)-float32(ring)*0.07)
		y0 := bodyTop + bodyH*yFrac
		y1 := bodyTop + bodyH*(1-yFrac)
		midY := (y0 + y1) / 2

		var verbs []PathVerb
		if rightSide {
			apex := max(float32(25.5), selfRightExt[rel.fromIdx]+16)
			reach := apex / 0.75
			x0 := a.x + a.w
			s0 := [2]float32{x0, y0}
			s1 := [2]float32{x0 + 5, y1}
			if rel.biDir {
				s0[0] += 5
			}
			cy0, cy1 := y0, y1
			if ring > 0 && selfRightHalfH[rel.fromIdx] > 0 {
				pad := selfRightHalfH[rel.fromIdx] + 18
				cy0 = min(cy0, midY-pad)
				cy1 = max(cy1, midY+pad)
			}
			verbs = []PathVerb{
				{Op: 'M', P: [3][2]float32{s0}},
				{Op: 'C', P: [3][2]float32{{x0 + reach, cy0}, {x0 + reach, cy1}, s1}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkEdge},
				Width:  1.5,
				Path:   pathID,
			})
			usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x0, y1})
			appendC4Arrow(&d, x0, y1, -1, 0, pathID)
			if rel.biDir {
				appendC4Arrow(&d, x0, y0, -1, 0, pathID)
			}
			hardBaseObs = append(hardBaseObs, detourRect{x0, min(y0, cy0) - 6, x0 + apex + 6, max(y1, cy1) + 6})
			nextExt := apex + 10
			if txt := relLabelText[ei]; txt != "" {
				lw, lh := measure(txt, c4EdgeSize, false)
				lx, ly := x0+apex+8, midY-lh/2
				d.Labels = append(d.Labels, LabelOp{
					Text:  txt,
					X:     lx,
					Y:     ly,
					W:     lw + 4,
					H:     lh,
					Size:  c4EdgeSize,
					Align: -1,
					Pill:  true,
					Ink:   Ink{Kind: InkMuted},
					Path:  pathID,
				})
				blockedBoxes = append(blockedBoxes, [4]float32{lx - 6, ly - 4, lx + lw + 10, ly + lh + 4})
				hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 10, ly + lh + 4})
				nextExt = apex + 8 + lw + 10
				selfRightHalfH[rel.fromIdx] = max(selfRightHalfH[rel.fromIdx], lh/2+5)
			}
			selfRightExt[rel.fromIdx] = nextExt
		} else {
			apex := max(float32(25.5), selfLeftExt[rel.fromIdx]+16)
			reach := apex / 0.75
			x0 := a.x
			s0 := [2]float32{x0, y0}
			s1 := [2]float32{x0 - 5, y1}
			if rel.biDir {
				s0[0] -= 5
			}
			cy0, cy1 := y0, y1
			if ring > 0 && selfLeftHalfH[rel.fromIdx] > 0 {
				pad := selfLeftHalfH[rel.fromIdx] + 18
				cy0 = min(cy0, midY-pad)
				cy1 = max(cy1, midY+pad)
			}
			verbs = []PathVerb{
				{Op: 'M', P: [3][2]float32{s0}},
				{Op: 'C', P: [3][2]float32{{x0 - reach, cy0}, {x0 - reach, cy1}, s1}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkEdge},
				Width:  1.5,
				Path:   pathID,
			})
			usedPorts = append(usedPorts, [2]float32{x0, y0}, [2]float32{x0, y1})
			appendC4Arrow(&d, x0, y1, 1, 0, pathID)
			if rel.biDir {
				appendC4Arrow(&d, x0, y0, 1, 0, pathID)
			}
			hardBaseObs = append(hardBaseObs, detourRect{x0 - apex - 6, min(y0, cy0) - 6, x0, max(y1, cy1) + 6})
			nextExt := apex + 10
			if txt := relLabelText[ei]; txt != "" {
				lw, lh := measure(txt, c4EdgeSize, false)
				lx, ly := x0-apex-8-lw, midY-lh/2
				d.Labels = append(d.Labels, LabelOp{
					Text:  txt,
					X:     lx,
					Y:     ly,
					W:     lw + 4,
					H:     lh,
					Size:  c4EdgeSize,
					Align: 1,
					Pill:  true,
					Ink:   Ink{Kind: InkMuted},
					Path:  pathID,
				})
				blockedBoxes = append(blockedBoxes, [4]float32{lx - 6, ly - 4, lx + lw + 10, ly + lh + 4})
				hardBaseObs = append(hardBaseObs, detourRect{lx - 6, ly - 4, lx + lw + 10, ly + lh + 4})
				nextExt = apex + 8 + lw + 10
				selfLeftHalfH[rel.fromIdx] = max(selfLeftHalfH[rel.fromIdx], lh/2+5)
			}
			selfLeftExt[rel.fromIdx] = nextExt
		}
		edgeSegs[ei] = sampleEdgeSegments(verbs)
	}

	c4Anchor := func(el *c4Element, side c4Side, slot float32) [2]float32 {
		switch side {
		case c4Top:
			x := el.x + el.w*slot
			topY := el.y
			if el.shape == c4ShapePerson && abs32(x-(el.x+el.w/2)) > c4PersonHeadR+5 {
				topY = el.y + c4PersonTopDrop
			}
			return [2]float32{x, topY}
		case c4Bottom:
			return [2]float32{el.x + el.w*slot, el.y + el.h}
		case c4Left:
			return [2]float32{el.x, el.y + el.h*slot}
		default:
			return [2]float32{el.x + el.w, el.y + el.h*slot}
		}
	}

	c4CardRect := func(el *c4Element) detourRect {
		// Use the solid rounded card body for Person so left/right detour ports
		// always land on the card edge instead of floating beside the head badge.
		topY := el.y
		if el.shape == c4ShapePerson {
			topY += c4PersonTopDrop
		}
		return detourRect{el.x, topY, el.x + el.w, el.y + el.h}
	}

	snapPersonTopDetour := func(el *c4Element, pt *[2]float32, uInto [2]float32) {
		if el.shape == c4ShapePerson && uInto[1] > 0.5 && abs32(pt[0]-(el.x+el.w/2)) <= c4PersonHeadR+5 {
			pt[1] = el.y
		}
	}

	edgeHardObstacles := func(fromIdx, toIdx int) []detourRect {
		obs := make([]detourRect, 0, len(elems)+len(hardBaseObs))
		for ni, el := range elems {
			if ni == fromIdx || ni == toIdx {
				continue
			}
			obs = append(obs, detourRect{el.x - 5, el.y - 5, el.x + el.w + 5, el.y + el.h + 5})
		}
		obs = append(obs, hardBaseObs...)
		return obs
	}

	directC4Curve := func(a, b *c4Element, ep c4EdgePort) (p0, p1, p2, p3, uStart, uEnd [2]float32) {
		p0 = c4Anchor(a, ep.fs, ep.fSlot)
		p3 = c4Anchor(b, ep.ts, ep.tSlot)
		if ep.fs == c4Left || ep.fs == c4Right {
			cx := (p0[0] + p3[0]) / 2
			p1, p2 = [2]float32{cx, p0[1]}, [2]float32{cx, p3[1]}
			if ep.fs == c4Right {
				uStart = [2]float32{-1, 0}
			} else {
				uStart = [2]float32{1, 0}
			}
			if ep.ts == c4Left {
				uEnd = [2]float32{1, 0}
			} else {
				uEnd = [2]float32{-1, 0}
			}
		} else {
			cy := (p0[1] + p3[1]) / 2
			p1, p2 = [2]float32{p0[0], cy}, [2]float32{p3[0], cy}
			if ep.fs == c4Bottom {
				uStart = [2]float32{0, -1}
			} else {
				uStart = [2]float32{0, 1}
			}
			if ep.ts == c4Top {
				uEnd = [2]float32{0, 1}
			} else {
				uEnd = [2]float32{0, -1}
			}
		}
		return p0, p1, p2, p3, uStart, uEnd
	}

	// Pre-detect blocked non-self relations so they don't push direct edges off-center.
	ports := make([]c4EdgePort, len(rels))
	type c4PortReq struct {
		ei       int
		isFrom   bool
		otherPos float32
	}
	sideReqs := make(map[[2]int][]c4PortReq)
	needsDetour := make([]bool, len(rels))

	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx {
			continue
		}
		a, b := elems[rel.fromIdx], elems[rel.toIdx]
		acx, acy := a.x+a.w/2, a.y+a.h/2
		bcx, bcy := b.x+b.w/2, b.y+b.h/2
		sameRow := abs32(acy-bcy) < max(a.h, b.h)*0.55
		var fs, ts c4Side
		var aOther, bOther float32
		if sameRow {
			if bcx >= acx {
				fs, ts = c4Right, c4Left
			} else {
				fs, ts = c4Left, c4Right
			}
			aOther, bOther = bcy, acy
		} else {
			if bcy >= acy {
				fs, ts = c4Bottom, c4Top
			} else {
				fs, ts = c4Top, c4Bottom
			}
			aOther, bOther = bcx, acx
		}
		ports[ei] = c4EdgePort{fs: fs, ts: ts, fSlot: 0.5, tSlot: 0.5}
		p0, p1, p2, p3, _, _ := directC4Curve(a, b, ports[ei])
		if cubicHitsRects(p0, p1, p2, p3, edgeHardObstacles(rel.fromIdx, rel.toIdx)) {
			needsDetour[ei] = true
			continue
		}
		sideReqs[[2]int{rel.fromIdx, int(fs)}] = append(sideReqs[[2]int{rel.fromIdx, int(fs)}], c4PortReq{ei: ei, isFrom: true, otherPos: aOther})
		sideReqs[[2]int{rel.toIdx, int(ts)}] = append(sideReqs[[2]int{rel.toIdx, int(ts)}], c4PortReq{ei: ei, isFrom: false, otherPos: bOther})
	}
	for _, list := range sideReqs {
		if len(list) <= 1 {
			continue
		}
		slices.SortStableFunc(list, func(a, b c4PortReq) int {
			if a.otherPos < b.otherPos {
				return -1
			}
			if a.otherPos > b.otherPos {
				return 1
			}
			return a.ei - b.ei
		})
		n := len(list)
		for k, req := range list {
			slot := float32(0.28) + float32(0.44)*float32(k)/float32(n-1)
			if req.isFrom {
				ports[req.ei].fSlot = slot
			} else {
				ports[req.ei].tSlot = slot
			}
		}
	}

	type routedC4Edge struct {
		ei             int
		pathID         int
		usedDetour     bool
		det            routedDetour
		ep             c4EdgePort
		p0, p1, p2, p3 [2]float32
	}
	var routedEdges []routedC4Edge

	// Pass 3b-1: Direct unobstructed relations.
	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx || needsDetour[ei] {
			continue
		}
		a, b := elems[rel.fromIdx], elems[rel.toIdx]
		pathID := pathIDs[ei]
		ep := ports[ei]
		p0, p1, p2, p3, uStart, uEnd := directC4Curve(a, b, ep)
		if cubicHitsRects(p0, p1, p2, p3, edgeHardObstacles(rel.fromIdx, rel.toIdx)) {
			needsDetour[ei] = true
			continue
		}
		s0, s3 := p0, p3
		if rel.biDir {
			s0[0] -= uStart[0] * 5
			s0[1] -= uStart[1] * 5
		}
		s3[0] -= uEnd[0] * 5
		s3[1] -= uEnd[1] * 5
		verbs := []PathVerb{
			{Op: 'M', P: [3][2]float32{s0}},
			{Op: 'C', P: [3][2]float32{p1, p2, s3}},
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  verbs,
			Stroke: Ink{Kind: InkEdge},
			Width:  1.5,
			Path:   pathID,
		})
		appendC4Arrow(&d, p3[0], p3[1], uEnd[0], uEnd[1], pathID)
		if rel.biDir {
			appendC4Arrow(&d, p0[0], p0[1], uStart[0], uStart[1], pathID)
		}
		usedPorts = append(usedPorts, p0, p3)
		edgeSegs[ei] = sampleEdgeSegments(verbs)
		routedEdges = append(routedEdges, routedC4Edge{
			ei: ei, pathID: pathID, ep: ep, p0: p0, p1: p1, p2: p2, p3: p3,
		})
	}

	// Pass 3b-2: Blocked relations routed around cards/titles with port spreading.
	var laneObs []detourRect
	for ei, rel := range rels {
		if rel.fromIdx == rel.toIdx || !needsDetour[ei] {
			continue
		}
		a, b := elems[rel.fromIdx], elems[rel.toIdx]
		pathID := pathIDs[ei]
		det := findObstacleFreeDetour(c4CardRect(a), c4CardRect(b), edgeHardObstacles(rel.fromIdx, rel.toIdx), laneObs, usedPorts, 28)
		snapPersonTopDetour(a, &det.p0, det.uStart)
		snapPersonTopDetour(b, &det.p3, det.uEnd)
		if len(det.pts) >= 2 {
			det.pts[0] = det.p0
			det.pts[len(det.pts)-1] = det.p3
		}
		p0, p3 := det.p0, det.p3
		uStart, uEnd := det.uStart, det.uEnd
		startInset := float32(0)
		if rel.biDir {
			startInset = 5
		}
		verbs := roundedPolylineVerbs(det.pts, startInset, 5, uStart, uEnd)
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  verbs,
			Stroke: Ink{Kind: InkEdge},
			Width:  1.5,
			Path:   pathID,
		})
		appendC4Arrow(&d, p3[0], p3[1], uEnd[0], uEnd[1], pathID)
		if rel.biDir {
			appendC4Arrow(&d, p0[0], p0[1], uStart[0], uStart[1], pathID)
		}
		usedPorts = append(usedPorts, p0, p3)
		edgeSegs[ei] = sampleEdgeSegments(verbs)
		laneObs = append(laneObs, detourRect{
			min(det.trunkA[0], det.trunkB[0]) - 12,
			min(det.trunkA[1], det.trunkB[1]) - 12,
			max(det.trunkA[0], det.trunkB[0]) + 12,
			max(det.trunkA[1], det.trunkB[1]) + 12,
		})
		routedEdges = append(routedEdges, routedC4Edge{
			ei: ei, pathID: pathID, usedDetour: true, det: det,
			p0: p0, p3: p3,
		})
	}

	// Pass 3b-3: Place relationship labels avoiding cards, titles, labels, and other edges.
	for _, info := range routedEdges {
		txt := relLabelText[info.ei]
		if txt == "" {
			continue
		}
		lw, lh := measure(txt, c4EdgeSize, false)
		var lx, ly float32
		if info.usedDetour {
			var otherSegs [][2][2]float32
			for ej, segs := range edgeSegs {
				if ej != info.ei {
					otherSegs = append(otherSegs, segs...)
				}
			}
			lx, ly = placeSegmentLabelClear(info.det.trunkA, info.det.trunkB, lw, lh, blockedBoxes, otherSegs)
		} else {
			isDiagonal := (info.ep.fs == c4Bottom || info.ep.fs == c4Top) && abs32(info.p0[0]-info.p3[0]) > 48
			lx, ly = placeC4EdgeLabel(info.p0, info.p1, info.p2, info.p3, lw, lh, isDiagonal, blockedBoxes, totalW, totalH)
		}
		d.Labels = append(d.Labels, LabelOp{
			Text:  txt,
			X:     lx,
			Y:     ly,
			W:     lw + 4,
			H:     lh,
			Size:  c4EdgeSize,
			Align: 0,
			Pill:  true,
			Ink:   Ink{Kind: InkMuted},
			Path:  info.pathID,
		})
		blockedBoxes = append(blockedBoxes, [4]float32{lx - 6, ly - 4, lx + lw + 10, ly + lh + 4})
	}

	// 4. Emit foreground C4 element cards (person, box, cylinder DB, horizontal queue).
	for _, el := range elems {
		appendC4Element(&d, el, measure)
	}

	expandDiagramToFitOpsAndLabels(&d, c4PadX, c4PadY, topOffset)
	return d, nil
}

func placeC4EdgeLabel(p0, p1, p2, p3 [2]float32, w, h float32, preferSource bool, blocked [][4]float32, maxW, maxH float32) (float32, float32) {
	overlapsAny := func(x, y float32) bool {
		x0, y0, x1, y1 := x-5, y-3, x+w+5, y+h+3
		for _, b := range blocked {
			if x0 < b[2] && x1 > b[0] && y0 < b[3] && y1 > b[1] {
				return true
			}
		}
		return false
	}
	inBounds := func(x, y float32) bool {
		return x >= 4 && y >= 4 && x+w <= maxW-4 && y+h <= maxH-4
	}
	tCands := []float32{0.50, 0.34, 0.66, 0.26, 0.74, 0.42, 0.58}
	if preferSource {
		tCands = []float32{0.28, 0.72, 0.36, 0.64, 0.50, 0.22, 0.78}
	}
	for _, t := range tCands {
		pt := evalCubicPt(p0, p1, p2, p3, t)
		x, y := pt[0]-w/2, pt[1]-h/2
		if inBounds(x, y) && !overlapsAny(x, y) {
			return x, y
		}
	}
	return placeCubicLabelClear(p0, p1, p2, p3, w, h, blocked, maxW, maxH)
}

func appendC4Arrow(d *Diagram, tipX, tipY, ux, uy float32, pathID int) {
	px, py := -uy, ux
	const size, halfW float32 = 9, 4.4
	d.Ops = append(d.Ops, DrawOp{
		Verbs: []PathVerb{
			{Op: 'M', P: [3][2]float32{{tipX, tipY}}},
			{Op: 'L', P: [3][2]float32{{tipX - ux*size + px*halfW, tipY - uy*size + py*halfW}}},
			{Op: 'L', P: [3][2]float32{{tipX - ux*size - px*halfW, tipY - uy*size - py*halfW}}},
			{Op: 'Z'},
		},
		Fill: Ink{Kind: InkEdge},
		Path: pathID,
	})
}

func appendC4Element(d *Diagram, el *c4Element, measure MeasureFunc) {
	meta := el.metaLines
	switch el.shape {
	case c4ShapePerson:
		cardY := el.y + c4PersonTopDrop
		cardH := el.h - c4PersonTopDrop
		d.Ops = append(d.Ops, DrawOp{
			X:      el.x,
			Y:      cardY,
			W:      el.w,
			H:      cardH,
			Radius: 10,
			Fill:   Ink{Kind: InkToneFill, Tone: el.tone},
			Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
			Width:  1.35,
			Dash:   el.external,
			Shadow: true,
			Shape:  el.shapeID,
		})
		// Overlapping circular person silhouette badge at top center.
		cx := el.x + el.w/2
		headY := el.y + c4PersonHeadR + 1
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs: circleVerbs(cx, headY, c4PersonHeadR+2),
				Fill:  Ink{Kind: InkPaper},
				Shape: el.shapeID,
			},
			DrawOp{
				Verbs: circleVerbs(cx, headY, c4PersonHeadR),
				Fill:  Ink{Kind: InkToneSolid, Tone: el.tone},
				Shape: el.shapeID,
			},
		)
		appendC4ElementLabels(d, el, meta, el.x+12, cardY+10, el.w-24, cardH-18)

	case c4ShapeDB:
		ry := float32(9)
		kx := el.w * 0.28
		x, y, w, h := el.x, el.y, el.w, el.h
		body := []PathVerb{
			{Op: 'M', P: [3][2]float32{{x, y + ry}}},
			{Op: 'L', P: [3][2]float32{{x, y + h - ry}}},
			{Op: 'C', P: [3][2]float32{{x, y + h - ry + ry*0.9}, {x + kx, y + h}, {x + w/2, y + h}}},
			{Op: 'C', P: [3][2]float32{{x + w - kx, y + h}, {x + w, y + h - ry + ry*0.9}, {x + w, y + h - ry}}},
			{Op: 'L', P: [3][2]float32{{x + w, y + ry}}},
			{Op: 'C', P: [3][2]float32{{x + w, y + ry - ry*0.9}, {x + w - kx, y}, {x + w/2, y}}},
			{Op: 'C', P: [3][2]float32{{x + kx, y}, {x, y + ry - ry*0.9}, {x, y + ry}}},
			{Op: 'Z'},
		}
		rim := []PathVerb{
			{Op: 'M', P: [3][2]float32{{x, y + ry}}},
			{Op: 'C', P: [3][2]float32{{x, y + ry + ry*0.9}, {x + kx, y + 2*ry}, {x + w/2, y + 2*ry}}},
			{Op: 'C', P: [3][2]float32{{x + w - kx, y + 2*ry}, {x + w, y + ry + ry*0.9}, {x + w, y + ry}}},
		}
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs:  body,
				Fill:   Ink{Kind: InkToneFill, Tone: el.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
				Width:  1.35,
				Dash:   el.external,
				Shape:  el.shapeID,
			},
			DrawOp{
				Verbs:  rim,
				Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
				Width:  1.2,
				Shape:  el.shapeID,
			},
		)
		appendC4ElementLabels(d, el, meta, x+12, y+2*ry+4, w-24, h-2*ry-14)

	case c4ShapeQueue:
		rx := float32(10)
		ky := el.h * 0.28
		x, y, w, h := el.x, el.y, el.w, el.h
		body := []PathVerb{
			{Op: 'M', P: [3][2]float32{{x + rx, y}}},
			{Op: 'L', P: [3][2]float32{{x + w - rx, y}}},
			{Op: 'C', P: [3][2]float32{{x + w - rx + rx*0.9, y}, {x + w, y + ky}, {x + w, y + h/2}}},
			{Op: 'C', P: [3][2]float32{{x + w, y + h - ky}, {x + w - rx + rx*0.9, y + h}, {x + w - rx, y + h}}},
			{Op: 'L', P: [3][2]float32{{x + rx, y + h}}},
			{Op: 'C', P: [3][2]float32{{x + rx - rx*0.9, y + h}, {x, y + h - ky}, {x, y + h/2}}},
			{Op: 'C', P: [3][2]float32{{x, y + ky}, {x + rx - rx*0.9, y}, {x + rx, y}}},
			{Op: 'Z'},
		}
		capCurve := []PathVerb{
			{Op: 'M', P: [3][2]float32{{x + w - rx, y}}},
			{Op: 'C', P: [3][2]float32{{x + w - rx - rx*0.9, y}, {x + w - 2*rx, y + ky}, {x + w - 2*rx, y + h/2}}},
			{Op: 'C', P: [3][2]float32{{x + w - 2*rx, y + h - ky}, {x + w - rx - rx*0.9, y + h}, {x + w - rx, y + h}}},
		}
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs:  body,
				Fill:   Ink{Kind: InkToneFill, Tone: el.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
				Width:  1.35,
				Dash:   el.external,
				Shape:  el.shapeID,
			},
			DrawOp{
				Verbs:  capCurve,
				Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
				Width:  1.2,
				Shape:  el.shapeID,
			},
		)
		appendC4ElementLabels(d, el, meta, x+14, y+8, w-2*rx-18, h-16)

	default:
		d.Ops = append(d.Ops, DrawOp{
			X:      el.x,
			Y:      el.y,
			W:      el.w,
			H:      el.h,
			Radius: 10,
			Fill:   Ink{Kind: InkToneFill, Tone: el.tone},
			Stroke: Ink{Kind: InkToneLine, Tone: el.tone},
			Width:  1.35,
			Dash:   el.external,
			Shadow: true,
			Shape:  el.shapeID,
		})
		if !el.external {
			d.Ops = append(d.Ops, DrawOp{
				X:      el.x + 1,
				Y:      el.y + 10,
				W:      4,
				H:      max(12, el.h-20),
				Radius: 2,
				Fill:   Ink{Kind: InkToneSolid, Tone: el.tone},
				Shape:  el.shapeID,
			})
		}
		appendC4ElementLabels(d, el, meta, el.x+14, el.y+8, el.w-24, el.h-16)
	}
	_ = measure
}

func appendC4ElementLabels(d *Diagram, el *c4Element, meta string, tx, ty, tw, bodyH float32) {
	totalH := el.titleH
	if meta != "" {
		totalH += 3 + el.metaH
	}
	if el.descrLines != "" {
		totalH += 5 + el.descrH
	}
	y := ty + max(0, (bodyH-totalH)/2)
	d.Labels = append(d.Labels, LabelOp{
		Text:  el.label,
		X:     tx,
		Y:     y,
		W:     tw,
		H:     el.titleH,
		Size:  c4CardTitleSize,
		Bold:  true,
		Align: 0,
		Ink:   Ink{Kind: InkToneText, Tone: el.tone},
		Shape: el.shapeID,
	})
	y += el.titleH + 3
	if meta != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  meta,
			X:     tx,
			Y:     y,
			W:     tw,
			H:     el.metaH,
			Size:  c4MetaSize,
			Align: 0,
			Ink:   Ink{Kind: InkToneText, Tone: el.tone},
			Shape: el.shapeID,
		})
		y += el.metaH + 5
	}
	if el.descrLines != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  el.descrLines,
			X:     tx,
			Y:     y,
			W:     tw,
			H:     el.descrH,
			Size:  c4DescrSize,
			Align: 0,
			Ink:   Ink{Kind: InkMuted},
			Shape: el.shapeID,
		})
	}
}

func c4ElementMetaText(el *c4Element) string {
	var prefix string
	switch el.kind {
	case c4KindPerson:
		if el.external {
			prefix = "External Person"
		} else {
			prefix = "Person"
		}
	case c4KindSystem:
		if el.external {
			prefix = "External System"
		} else {
			prefix = "Software System"
		}
	case c4KindContainer:
		switch el.shape {
		case c4ShapeDB:
			prefix = "Database"
		case c4ShapeQueue:
			prefix = "Queue"
		default:
			if el.external {
				prefix = "External Container"
			} else {
				prefix = "Container"
			}
		}
	case c4KindComponent:
		if el.external {
			prefix = "External Component"
		} else {
			prefix = "Component"
		}
	}
	if el.techn != "" {
		return "[" + prefix + ": " + el.techn + "]"
	}
	return "[" + prefix + "]"
}

func measureC4Element(el *c4Element, measure MeasureFunc) {
	innerMax := c4CardMaxW - 28
	if el.shape == c4ShapeQueue {
		innerMax -= 16
	}
	titleWrapped, tw, th := wrapClassText(el.label, c4CardTitleSize, true, innerMax, measure)
	el.label = titleWrapped
	el.titleH = th

	meta := c4ElementMetaText(el)
	metaWrapped, mw, mh := wrapClassText(meta, c4MetaSize, false, innerMax, measure)
	el.metaLines = metaWrapped
	el.metaH = mh

	var dw float32
	if el.descr != "" {
		dWrapped, w, h := wrapClassText(el.descr, c4DescrSize, false, innerMax, measure)
		el.descrLines = dWrapped
		dw, el.descrH = w, h
	}

	padW := float32(28)
	if el.shape == c4ShapeQueue {
		padW = 44
	}
	el.w = clamp32(max(tw, max(mw, dw))+padW, c4CardMinW, c4CardMaxW)

	contentH := el.titleH + 3 + el.metaH
	if el.descrH > 0 {
		contentH += 5 + el.descrH
	}
	switch el.shape {
	case c4ShapePerson:
		el.h = max(84, c4PersonTopDrop+contentH+24)
	case c4ShapeDB:
		el.h = max(88, 18+contentH+24)
	default:
		el.h = max(78, contentH+22)
	}
}

func assignC4ItemRanks(n int, elemToItem map[int]int, rels []c4Rel, maxPerRow int) []int {
	adj := make([][]int, n)
	inDeg := make([]int, n)
	seen := make(map[[2]int]bool)
	for _, r := range rels {
		u, ok1 := elemToItem[r.fromIdx]
		v, ok2 := elemToItem[r.toIdx]
		if !ok1 || !ok2 || u == v || seen[[2]int{u, v}] {
			continue
		}
		seen[[2]int{u, v}] = true
		adj[u] = append(adj[u], v)
		inDeg[v]++
	}

	rank := make([]int, n)
	visited := make([]bool, n)
	var queue []int
	for i := 0; i < n; i++ {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 || slices.Contains(visited, false) {
		if len(queue) == 0 {
			for i := 0; i < n; i++ {
				if !visited[i] {
					queue = append(queue, i)
					break
				}
			}
		}
		u := queue[0]
		queue = queue[1:]
		if visited[u] {
			continue
		}
		visited[u] = true
		for _, v := range adj[u] {
			if !visited[v] && rank[v] < rank[u]+1 {
				rank[v] = rank[u] + 1
			}
			inDeg[v]--
			if inDeg[v] <= 0 && !visited[v] {
				queue = append(queue, v)
			}
		}
	}

	// Pull root-only nodes (inDeg==0 originally) down right above their highest child
	// so side callers (e.g. a collaborator feeding a lower-rank external system) stay close.
	hasIn := make([]bool, n)
	for u := range adj {
		for _, v := range adj[u] {
			hasIn[v] = true
		}
	}
	for u := 0; u < n; u++ {
		if !hasIn[u] && len(adj[u]) > 0 {
			minChildR := rank[adj[u][0]]
			for _, v := range adj[u][1:] {
				minChildR = min(minChildR, rank[v])
			}
			if minChildR-1 > rank[u] {
				rank[u] = minChildR - 1
			}
		}
	}

	// If a diagram has no cross-item edges at all (or packs > maxPerRow items on one rank),
	// wrap wide rows cleanly into balanced rows of at most maxPerRow items.
	if maxPerRow < 1 {
		maxPerRow = 3
	}
	counts := make(map[int][]int)
	var rankKeys []int
	for i, r := range rank {
		if _, ok := counts[r]; !ok {
			rankKeys = append(rankKeys, r)
		}
		counts[r] = append(counts[r], i)
	}
	slices.Sort(rankKeys)
	outRank := make([]int, n)
	nextR := 0
	for _, rk := range rankKeys {
		ids := counts[rk]
		if len(ids) <= maxPerRow {
			for _, id := range ids {
				outRank[id] = nextR
			}
			nextR++
			continue
		}
		// Split cleanly into balanced chunks <= maxPerRow.
		rowsNeeded := int(math.Ceil(float64(len(ids)) / float64(maxPerRow)))
		perRow := (len(ids) + rowsNeeded - 1) / rowsNeeded
		for k, id := range ids {
			outRank[id] = nextR + k/perRow
		}
		nextR += rowsNeeded
	}
	return outRank
}

func c4TopBoundaryOf(bIdx int, boundaries []*c4Boundary) int {
	if bIdx < 0 {
		return -1
	}
	for boundaries[bIdx].parent >= 0 {
		bIdx = boundaries[bIdx].parent
	}
	return bIdx
}

func shiftC4SubItem(isBound bool, idx int, dx, dy float32, elems []*c4Element, boundaries []*c4Boundary) {
	if !isBound {
		elems[idx].x += dx
		elems[idx].y += dy
		return
	}
	b := boundaries[idx]
	b.x += dx
	b.y += dy
	for _, cb := range b.children {
		shiftC4SubItem(true, cb, dx, dy, elems, boundaries)
	}
	for _, el := range elems {
		if el.boundary == idx {
			el.x += dx
			el.y += dy
		}
	}
}

func shiftC4TopBlock(blk *c4TopBlock, dx, dy float32, elems []*c4Element, boundaries []*c4Boundary) {
	if blk.isBound {
		shiftC4SubItem(true, blk.boundIdx, dx, dy, elems, boundaries)
	} else {
		elems[blk.elemIdx].x += dx
		elems[blk.elemIdx].y += dy
	}
}

// orderC4Rows applies a light top-down and bottom-up barycenter pass so blocks
// feeding the same downstream target sit directly above it with minimal crossings.
func orderC4Rows(rows [][]int, elemToBlock []int, rels []c4Rel) {
	reorderAgainst := func(targetRow, refRow []int) {
		if len(targetRow) <= 1 || len(refRow) == 0 {
			return
		}
		refPos := make(map[int]float32, len(refRow))
		for i, bi := range refRow {
			refPos[bi] = float32(i)
		}
		bary := make(map[int]float32, len(targetRow))
		orig := make(map[int]int, len(targetRow))
		for i, bi := range targetRow {
			orig[bi] = i
			var sum float32
			var cnt int
			for _, rel := range rels {
				fb, tb := elemToBlock[rel.fromIdx], elemToBlock[rel.toIdx]
				if fb == bi {
					if p, ok := refPos[tb]; ok {
						sum += p
						cnt++
					}
				} else if tb == bi {
					if p, ok := refPos[fb]; ok {
						sum += p
						cnt++
					}
				}
			}
			if cnt > 0 {
				bary[bi] = sum / float32(cnt)
			} else {
				bary[bi] = float32(i) + 0.5
			}
		}
		slices.SortStableFunc(targetRow, func(a, b int) int {
			if bary[a] < bary[b] {
				return -1
			}
			if bary[a] > bary[b] {
				return 1
			}
			return orig[a] - orig[b]
		})
	}
	for r := 1; r < len(rows); r++ {
		reorderAgainst(rows[r], rows[r-1])
	}
	for r := len(rows) - 2; r >= 0; r-- {
		reorderAgainst(rows[r], rows[r+1])
	}
}

func c4BoundaryTitleText(b *c4Boundary) string {
	if b.kindLabel != "" {
		return b.label + " [" + b.kindLabel + "]"
	}
	return b.label
}

func c4ElementTone(kind c4ElemKind, external bool) uint8 {
	if external {
		return toneGray
	}
	switch kind {
	case c4KindPerson, c4KindSystem:
		return toneBlue
	case c4KindContainer:
		return toneTeal
	case c4KindComponent:
		return tonePurple
	default:
		return toneBlue
	}
}

func c4BoundaryTone(fnLow string, idx int) uint8 {
	switch fnLow {
	case "enterprise_boundary":
		return toneBlue
	case "system_boundary":
		return toneTeal
	case "container_boundary":
		return tonePurple
	default:
		return chartToneAt(idx + 4)
	}
}

func c4BoundaryKind(fnLow string, opensBlock bool) (string, bool) {
	switch fnLow {
	case "enterprise_boundary":
		return "Enterprise", true
	case "system_boundary":
		return "System Boundary", true
	case "container_boundary":
		return "Container Boundary", true
	case "boundary":
		return "Boundary", true
	case "deployment_node", "deployment_node_l", "deployment_node_r", "node", "node_l", "node_r":
		if opensBlock {
			return "Deployment Node", true
		}
	}
	return "", false
}

func c4RelKind(fnLow string) (isRel, biDir, indexed, reverse bool) {
	switch fnLow {
	case "rel", "rel_u", "rel_up", "rel_d", "rel_down", "rel_l", "rel_left", "rel_r", "rel_right", "rel_neighbor":
		return true, false, false, false
	case "rel_back":
		return true, false, false, true
	case "birel", "birel_u", "birel_up", "birel_d", "birel_down", "birel_l", "birel_left", "birel_r", "birel_right":
		return true, true, false, false
	case "relindex":
		return true, false, true, false
	}
	return false, false, false, false
}

func c4ElementKind(fnLow string) (kind c4ElemKind, shape c4ShapeStyle, ext, hasTechn, ok bool) {
	switch fnLow {
	case "person":
		return c4KindPerson, c4ShapePerson, false, false, true
	case "person_ext":
		return c4KindPerson, c4ShapePerson, true, false, true
	case "system":
		return c4KindSystem, c4ShapeBox, false, false, true
	case "system_ext":
		return c4KindSystem, c4ShapeBox, true, false, true
	case "systemdb":
		return c4KindSystem, c4ShapeDB, false, false, true
	case "systemdb_ext":
		return c4KindSystem, c4ShapeDB, true, false, true
	case "systemqueue":
		return c4KindSystem, c4ShapeQueue, false, false, true
	case "systemqueue_ext":
		return c4KindSystem, c4ShapeQueue, true, false, true
	case "container":
		return c4KindContainer, c4ShapeBox, false, true, true
	case "container_ext":
		return c4KindContainer, c4ShapeBox, true, true, true
	case "containerdb":
		return c4KindContainer, c4ShapeDB, false, true, true
	case "containerdb_ext":
		return c4KindContainer, c4ShapeDB, true, true, true
	case "containerqueue":
		return c4KindContainer, c4ShapeQueue, false, true, true
	case "containerqueue_ext":
		return c4KindContainer, c4ShapeQueue, true, true, true
	case "component":
		return c4KindComponent, c4ShapeBox, false, true, true
	case "component_ext":
		return c4KindComponent, c4ShapeBox, true, true, true
	case "componentdb":
		return c4KindComponent, c4ShapeDB, false, true, true
	case "componentdb_ext":
		return c4KindComponent, c4ShapeDB, true, true, true
	case "componentqueue":
		return c4KindComponent, c4ShapeQueue, false, true, true
	case "componentqueue_ext":
		return c4KindComponent, c4ShapeQueue, true, true, true
	case "node", "node_l", "node_r", "deployment_node", "deployment_node_l", "deployment_node_r":
		return c4KindContainer, c4ShapeBox, false, true, true
	}
	return 0, 0, false, false, false
}

// parseC4Call parses `Name(arg1, "arg2", $descr="arg3") [{]`.
func parseC4Call(line string) (name string, positional []string, named map[string]string, opensBlock bool, ok bool) {
	s := strings.TrimSpace(line)
	if strings.HasSuffix(s, "{") {
		opensBlock = true
		s = strings.TrimSpace(s[:len(s)-1])
	}
	lp := strings.IndexByte(s, '(')
	rp := strings.LastIndexByte(s, ')')
	if lp <= 0 || rp <= lp || strings.TrimSpace(s[rp+1:]) != "" {
		return "", nil, nil, false, false
	}
	name = strings.TrimSpace(s[:lp])
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return "", nil, nil, false, false
		}
	}
	inner := s[lp+1 : rp]
	named = make(map[string]string)
	for _, rawArg := range splitC4Args(inner) {
		a := strings.TrimSpace(rawArg)
		if a == "" {
			continue
		}
		if strings.HasPrefix(a, "$") {
			if eq := strings.IndexByte(a, '='); eq > 1 {
				k := strings.ToLower(strings.TrimSpace(a[1:eq]))
				v := unquoteMermaidText(strings.TrimSpace(a[eq+1:]))
				named[k] = v
				continue
			}
		}
		positional = append(positional, unquoteMermaidText(a))
	}
	return name, positional, named, opensBlock, true
}

func splitC4Args(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				cur.WriteByte(c)
				i++
				cur.WriteByte(s[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == ',' {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	out = append(out, cur.String())
	return out
}

func c4Arg(pos []string, named map[string]string, idx int, key string) string {
	if v, ok := named[key]; ok {
		return v
	}
	if idx >= 0 && idx < len(pos) {
		return pos[idx]
	}
	return ""
}
