package mermaid

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type kbCard struct {
	id       string
	title    string
	wrapped  string
	ticket   string
	assigned string
	priority string
	prioTone uint8
	hasPrio  bool

	textH    float32
	metaRows [][]kbChip
	cardH    float32
}

type kbChip struct {
	text string
	tone uint8
	kind uint8 // 0=ticket, 1=priority, 2=assigned
	w, h float32
	x, y float32
}

type kbColumn struct {
	id      string
	title   string
	wrapped string
	tone    uint8
	cards   []*kbCard
	headH   float32
	colH    float32
}

const (
	kbPadX      float32 = 24
	kbPadY      float32 = 22
	kbTitleSize float32 = 15
	kbColSize   float32 = 12.5
	kbCountSize float32 = 10.5
	kbCardSize  float32 = 12
	kbMetaSize  float32 = 10
	kbColGap    float32 = 14
	kbRowGap    float32 = 18
	kbCardGap   float32 = 10
	kbColPad    float32 = 10
)

func layoutKanban(rawBody string, baseLine int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	rawLines := strings.Split(rawBody, "\n")

	type indLine struct {
		indent int
		text   string
		lineNo int
	}
	var lines []indLine
	headerLine := baseLine
	headerSeen := false
	inAccDescr := false
	for i := 0; i < len(rawLines); i++ {
		lineNo := baseLine + i
		noComment := stripLineComment(rawLines[i])
		trimmed := strings.TrimSpace(noComment)
		if trimmed == "" {
			continue
		}
		if !headerSeen {
			headerSeen = true
			headerLine = lineNo
			continue // skip "kanban" header line
		}
		if inAccDescr {
			if strings.Contains(trimmed, "}") {
				inAccDescr = false
			}
			continue
		}
		low := strings.ToLower(trimmed)
		if strings.HasPrefix(low, "acctitle") {
			continue
		}
		if low == "accdescr" || strings.HasPrefix(low, "accdescr ") || strings.HasPrefix(low, "accdescr:") || strings.HasPrefix(low, "accdescr{") {
			if strings.Contains(trimmed, "{") && !strings.Contains(trimmed, "}") {
				inAccDescr = true
			}
			continue
		}
		indent := countLeadingIndent(noComment)
		// Join multi-line @{ ... } metadata blocks onto the owning line.
		if idx := strings.Index(trimmed, "@{"); idx >= 0 && findUnquotedCloseBrace(trimmed, idx+2) < 0 {
			joined := trimmed
			closed := false
			for j := i + 1; j < len(rawLines); j++ {
				part := strings.TrimSpace(stripLineComment(rawLines[j]))
				if part == "" {
					continue
				}
				if strings.Contains(part, "@{") {
					return Diagram{}, fmt.Errorf("line %d: unclosed kanban metadata block", lineNo)
				}
				closeIdx := findUnquotedCloseBrace(part, 0)
				beforeClose := part
				if closeIdx >= 0 {
					beforeClose = strings.TrimSpace(part[:closeIdx])
				}
				if beforeClose != "" && beforeClose != "," && !isKanbanMetaEntries(beforeClose) {
					return Diagram{}, fmt.Errorf("line %d: unclosed kanban metadata block", lineNo)
				}
				joined += "\n" + part
				if closeIdx >= 0 {
					i = j
					closed = true
					break
				}
			}
			if !closed {
				return Diagram{}, fmt.Errorf("line %d: unclosed kanban metadata block", lineNo)
			}
			trimmed = joined
		}
		lines = append(lines, indLine{indent: indent, text: trimmed, lineNo: lineNo})
	}

	title := strings.TrimSpace(fmTitle)
	var cols []*kbColumn
	colIndent := -1

	for _, ln := range lines {
		low := strings.ToLower(ln.text)
		if len(cols) == 0 && strings.HasPrefix(low, "title") && (len(ln.text) == 5 || ln.text[5] == ' ' || ln.text[5] == '\t' || ln.text[5] == ':') {
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln.text[5:]), ":"))
			if cand := unquoteMermaidText(rest); cand != "" {
				title = cand
			}
			continue
		}
		if colIndent < 0 {
			colIndent = ln.indent
		}
		id, label, meta, err := parseKanbanItem(ln.text)
		if err != nil {
			return Diagram{}, fmt.Errorf("line %d: %w", ln.lineNo, err)
		}
		if label == "" {
			continue
		}
		if ln.indent <= colIndent {
			col := &kbColumn{
				id:    id,
				title: label,
				tone:  kanbanColumnTone(label, len(cols)),
			}
			cols = append(cols, col)
			continue
		}
		if len(cols) == 0 {
			return Diagram{}, fmt.Errorf("line %d: kanban card appears before any column", ln.lineNo)
		}
		card := &kbCard{
			id:       id,
			title:    label,
			ticket:   meta["ticket"],
			assigned: meta["assigned"],
			priority: meta["priority"],
		}
		if card.priority != "" {
			card.hasPrio = true
			card.prioTone = kanbanPriorityTone(card.priority)
		}
		cols[len(cols)-1].cards = append(cols[len(cols)-1].cards, card)
	}

	if len(cols) == 0 {
		return Diagram{}, fmt.Errorf("line %d: kanban diagram has no columns", headerLine)
	}

	// Choose clean column width and wrap into multiple board rows when >= 6 columns.
	colsPerRow := len(cols)
	colW := float32(224)
	if len(cols) == 4 {
		colW = 216
	} else if len(cols) == 5 {
		colW = 196
	} else if len(cols) >= 6 {
		colsPerRow = 4
		colW = 216
	}

	cardW := colW - 2*kbColPad
	// Measure every column header and every card's wrapped text + metadata chip rows.
	for _, col := range cols {
		countText := strconv.Itoa(len(col.cards))
		cw, _ := measure(countText, kbCountSize, true)
		pillW := max(float32(22), cw+12)
		maxTitleW := colW - 26 - pillW - 14
		col.wrapped, _, col.headH = wrapClassText(col.title, kbColSize, true, maxTitleW, measure)
		col.headH = max(float32(38), col.headH+20)

		h := col.headH + kbColPad
		for _, c := range col.cards {
			leftPad := float32(12)
			if c.hasPrio {
				leftPad = 14
			}
			innerW := cardW - leftPad - 10
			c.wrapped, _, c.textH = wrapClassText(c.title, kbCardSize, false, innerW, measure)

			var chips []kbChip
			if c.ticket != "" {
				txt := truncateBoldChartText(c.ticket, kbMetaSize, innerW-12, measure)
				tw, th := measure(txt, kbMetaSize, true)
				chips = append(chips, kbChip{text: txt, kind: 0, w: min(innerW, tw+12), h: max(18, th+4)})
			}
			if c.hasPrio {
				txt := truncateBoldChartText(c.priority, kbMetaSize, innerW-12, measure)
				pw, ph := measure(txt, kbMetaSize, true)
				chips = append(chips, kbChip{text: txt, tone: c.prioTone, kind: 1, w: min(innerW, pw+12), h: max(18, ph+4)})
			}
			if c.assigned != "" {
				txt := truncateChartText(c.assigned, kbMetaSize, innerW-10, measure)
				aw, ah := measure(txt, kbMetaSize, false)
				chips = append(chips, kbChip{text: txt, kind: 2, w: min(innerW, aw+10), h: max(18, ah+4)})
			}
			metaH := float32(0)
			if len(chips) > 0 {
				var curRow []kbChip
				curX := float32(0)
				for _, ch := range chips {
					if len(curRow) > 0 && curX+ch.w > innerW {
						c.metaRows = append(c.metaRows, curRow)
						curRow = nil
						curX = 0
					}
					ch.x = curX
					curRow = append(curRow, ch)
					curX += ch.w + 6
				}
				if len(curRow) > 0 {
					c.metaRows = append(c.metaRows, curRow)
				}
				metaH = float32(len(c.metaRows))*20 + float32(len(c.metaRows)-1)*4 + 8
			}
			c.cardH = 11 + c.textH + metaH + 10
			h += c.cardH + kbCardGap
		}
		col.colH = max(float32(116), h+2)
	}

	boardW := float32(colsPerRow)*colW + float32(colsPerRow-1)*kbColGap
	var titleWrapped string
	var titleW, titleH float32
	if title != "" {
		titleWrapped, titleW, titleH = wrapClassText(title, kbTitleSize, true, max(boardW, 480), measure)
		boardW = max(boardW, titleW)
	}

	numRows := (len(cols) + colsPerRow - 1) / colsPerRow
	rowHeights := make([]float32, numRows)
	for i, col := range cols {
		r := i / colsPerRow
		rowHeights[r] = max(rowHeights[r], col.colH)
	}

	topY := kbPadY
	if titleH > 0 {
		topY += titleH + 14
	}
	totalH := topY
	for r, rh := range rowHeights {
		if r > 0 {
			totalH += kbRowGap
		}
		totalH += rh
	}
	totalH += kbPadY
	totalW := boardW + 2*kbPadX

	d := Diagram{
		Kind: "kanban",
		W:    totalW,
		H:    totalH,
	}

	if titleWrapped != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  titleWrapped,
			X:     kbPadX,
			Y:     kbPadY,
			W:     max(titleW+2, totalW-2*kbPadX),
			H:     titleH,
			Size:  kbTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	rowY := topY
	for r := 0; r < numRows; r++ {
		rh := rowHeights[r]
		start := r * colsPerRow
		end := min(len(cols), start+colsPerRow)
		for ci := start; ci < end; ci++ {
			col := cols[ci]
			cx := kbPadX + float32(ci-start)*(colW+kbColGap)
			cy := rowY

			// Column container backdrop
			d.Ops = append(d.Ops, DrawOp{
				X:      cx,
				Y:      cy,
				W:      colW,
				H:      rh,
				Radius: 12,
				Fill:   Ink{Kind: InkToneFill, Tone: col.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: col.tone},
				Width:  1.0,
			})
			// Header status dot + title + task count pill
			dotY := cy + col.headH/2
			d.Ops = append(d.Ops, DrawOp{
				Verbs: circleVerbs(cx+16, dotY, 4.0),
				Fill:  Ink{Kind: InkToneSolid, Tone: col.tone},
			})
			countText := strconv.Itoa(len(col.cards))
			cw, ch := measure(countText, kbCountSize, true)
			pillW := max(float32(22), cw+12)
			pillH := float32(18)
			pillX := cx + colW - pillW - 10
			pillY := cy + col.headH/2 - pillH/2
			d.Ops = append(d.Ops, DrawOp{
				X:      pillX,
				Y:      pillY,
				W:      pillW,
				H:      pillH,
				Radius: pillH / 2,
				Fill:   Ink{Kind: InkPaper},
				Stroke: Ink{Kind: InkToneLine, Tone: col.tone},
				Width:  1.0,
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  countText,
				X:     pillX,
				Y:     pillY + (pillH-ch)/2,
				W:     pillW,
				H:     ch,
				Size:  kbCountSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: col.tone},
			})
			_, th := measure(col.wrapped, kbColSize, true)
			d.Labels = append(d.Labels, LabelOp{
				Text:  col.wrapped,
				X:     cx + 26,
				Y:     cy + (col.headH-th)/2,
				W:     pillX - (cx + 26) - 6,
				H:     th,
				Size:  kbColSize,
				Bold:  true,
				Align: -1,
				Ink:   Ink{Kind: InkToneText, Tone: col.tone},
			})

			// Task cards
			cardY := cy + col.headH
			for _, card := range col.cards {
				x := cx + kbColPad
				d.Ops = append(d.Ops, DrawOp{
					X:      x,
					Y:      cardY,
					W:      cardW,
					H:      card.cardH,
					Radius: 9,
					Fill:   Ink{Kind: InkCard},
					Stroke: Ink{Kind: InkCardLine},
					Width:  1.0,
					Shadow: true,
				})
				leftPad := float32(12)
				if card.hasPrio {
					d.Ops = append(d.Ops, DrawOp{
						X:      x + 1.5,
						Y:      cardY + 8,
						W:      3.2,
						H:      max(8, card.cardH-16),
						Radius: 1.6,
						Fill:   Ink{Kind: InkToneSolid, Tone: card.prioTone},
					})
					leftPad = 14
				}
				d.Labels = append(d.Labels, LabelOp{
					Text:  card.wrapped,
					X:     x + leftPad,
					Y:     cardY + 11,
					W:     cardW - leftPad - 10,
					H:     card.textH,
					Size:  kbCardSize,
					Align: -1,
					Ink:   Ink{Kind: InkText},
				})

				if len(card.metaRows) > 0 {
					my := cardY + 11 + card.textH + 8
					for _, mrow := range card.metaRows {
						for _, chip := range mrow {
							chipX := x + leftPad + chip.x
							_, lth := measure(chip.text, kbMetaSize, chip.kind != 2)
							switch chip.kind {
							case 0: // ticket badge
								d.Ops = append(d.Ops, DrawOp{
									X:      chipX,
									Y:      my,
									W:      chip.w,
									H:      18,
									Radius: 5,
									Fill:   Ink{Kind: InkToneFill, Tone: toneGray},
									Stroke: Ink{Kind: InkCardLine},
									Width:  0.9,
								})
								d.Labels = append(d.Labels, LabelOp{
									Text:  chip.text,
									X:     chipX,
									Y:     my + (18-lth)/2,
									W:     chip.w,
									H:     lth,
									Size:  kbMetaSize,
									Bold:  true,
									Align: 0,
									Ink:   Ink{Kind: InkMuted},
								})
							case 1: // priority badge
								d.Ops = append(d.Ops, DrawOp{
									X:      chipX,
									Y:      my,
									W:      chip.w,
									H:      18,
									Radius: 5,
									Fill:   Ink{Kind: InkToneFill, Tone: chip.tone},
									Stroke: Ink{Kind: InkToneLine, Tone: chip.tone},
									Width:  0.9,
								})
								d.Labels = append(d.Labels, LabelOp{
									Text:  chip.text,
									X:     chipX,
									Y:     my + (18-lth)/2,
									W:     chip.w,
									H:     lth,
									Size:  kbMetaSize,
									Bold:  true,
									Align: 0,
									Ink:   Ink{Kind: InkToneText, Tone: chip.tone},
								})
							default: // assigned name
								d.Labels = append(d.Labels, LabelOp{
									Text:  chip.text,
									X:     chipX + 2,
									Y:     my + (18-lth)/2,
									W:     chip.w,
									H:     lth,
									Size:  kbMetaSize,
									Align: -1,
									Ink:   Ink{Kind: InkMuted},
								})
							}
						}
						my += 24
					}
				}
				cardY += card.cardH + kbCardGap
			}
		}
		rowY += rh + kbRowGap
	}

	return d, nil
}

// kbFallbackTones cycles untitled/custom columns across distinct non-semantic tones,
// avoiding toneGreen (Done) and toneRed (Blocked) on arbitrary fallback columns.
var kbFallbackTones = []uint8{
	toneBlue,
	tonePurple,
	toneTeal,
	toneOrange,
	tonePink,
	toneGray,
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func hasASCIIWord(low, word string) bool {
	off := 0
	for {
		idx := strings.Index(low[off:], word)
		if idx < 0 {
			return false
		}
		pos := off + idx
		end := pos + len(word)
		leftOK := pos == 0 || !isASCIIAlphaNum(low[pos-1])
		rightOK := end == len(low) || !isASCIIAlphaNum(low[end])
		if leftOK && rightOK {
			return true
		}
		off = pos + 1
	}
}

func kanbanColumnTone(title string, idx int) uint8 {
	low := strings.ToLower(strings.TrimSpace(title))
	switch {
	case strings.Contains(low, "未完成") || strings.Contains(low, "待完成") || strings.Contains(low, "未开始") ||
		strings.Contains(low, "待办") || strings.Contains(low, "待规划") ||
		strings.Contains(low, "not done") || strings.Contains(low, "to do") ||
		hasASCIIWord(low, "incomplete") || hasASCIIWord(low, "unfinished") ||
		hasASCIIWord(low, "inactive") || hasASCIIWord(low, "pending") ||
		hasASCIIWord(low, "todo") || hasASCIIWord(low, "backlog"):
		return toneGray
	case hasASCIIWord(low, "block") || hasASCIIWord(low, "blocked") || hasASCIIWord(low, "urgent") || strings.Contains(low, "阻塞"):
		return toneRed
	case hasASCIIWord(low, "done") || hasASCIIWord(low, "complete") || hasASCIIWord(low, "completed") ||
		hasASCIIWord(low, "finish") || hasASCIIWord(low, "finished") ||
		strings.Contains(low, "完成") || strings.Contains(low, "已发布"):
		return toneGreen
	case hasASCIIWord(low, "progress") || hasASCIIWord(low, "doing") || hasASCIIWord(low, "active") ||
		strings.Contains(low, "进行中") || strings.Contains(low, "开发中"):
		return toneBlue
	case hasASCIIWord(low, "review") || hasASCIIWord(low, "test") || hasASCIIWord(low, "testing") ||
		hasASCIIWord(low, "qa") || strings.Contains(low, "审查") || strings.Contains(low, "测试"):
		return tonePurple
	default:
		return kbFallbackTones[idx%len(kbFallbackTones)]
	}
}

func kanbanPriorityTone(prio string) uint8 {
	low := strings.ToLower(strings.TrimSpace(prio))
	switch low {
	case "very high", "critical", "p0", "极高", "紧急":
		return toneRed
	case "high", "p1", "高":
		return toneOrange
	case "low", "p3", "低":
		return toneBlue
	case "very low", "p4", "极低", "normal", "medium", "p2", "普通", "中":
		return toneGray
	default:
		return toneGray
	}
}

func findUnquotedCloseBrace(s string, start int) int {
	var quote byte
	for i := start; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if (c == '"' || c == '\'') && (i == start || isQuoteBoundary(s[i-1])) {
			quote = c
			continue
		}
		if c == '}' {
			return i
		}
	}
	return -1
}

func isKanbanMetaEntries(s string) bool {
	parts := splitTopLevelDelim(s, true)
	sawAny := false
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		sawAny = true
		colon := strings.IndexByte(p, ':')
		if colon <= 0 {
			return false
		}
		key := strings.TrimSpace(p[:colon])
		if strings.ContainsAny(key, "[](){}") {
			return false
		}
	}
	return sawAny
}

func unwrapKanbanMarkdownText(raw string) string {
	s := strings.TrimSpace(raw)
	isMD := false
	if len(s) >= 4 && strings.HasPrefix(s, "\"`") && strings.HasSuffix(s, "`\"") {
		s = s[2 : len(s)-2]
		isMD = true
	} else if len(s) >= 4 && strings.HasPrefix(s, "'`") && strings.HasSuffix(s, "`'") {
		s = s[2 : len(s)-2]
		isMD = true
	} else {
		s = unquoteMermaidText(s)
	}
	if isMD {
		s = strings.ReplaceAll(s, "\\n", "\n")
		s = strings.ReplaceAll(s, "**", "")
		s = strings.ReplaceAll(s, "__", "")
		s = strings.ReplaceAll(s, "`", "")
	}
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	return strings.TrimSpace(s)
}

var kbShapeDelims = [][2]string{
	{"((", "))"},
	{"([", "])"},
	{"[[", "]]"},
	{"[(", ")]"},
	{"{{", "}}"},
	{"[", "]"},
	{"(", ")"},
	{"{", "}"},
}

func parseKanbanShape(s string) (id, label string, err error) {
	if s == "" {
		return "", "", nil
	}
	if !strings.HasPrefix(s, "\"") && !strings.HasPrefix(s, "'") {
		// Support Mermaid bang `id))text((` and cloud `id)text(` shapes before scanning `[({`.
		if pos := strings.IndexByte(s, ')'); pos >= 0 && !strings.ContainsAny(s[:pos], " \t[({") {
			rest := s[pos:]
			strictBang := strings.HasPrefix(rest, "))")
			for _, d := range [][2]string{{"))", "(("}, {")", "("}} {
				if strictBang && len(d[0]) == 1 {
					break
				}
				if strings.HasPrefix(rest, d[0]) && strings.HasSuffix(rest, d[1]) && len(rest) >= len(d[0])+len(d[1]) {
					id = strings.TrimSpace(s[:pos])
					inner := rest[len(d[0]) : len(rest)-len(d[1])]
					label = unwrapKanbanMarkdownText(inner)
					if id == "" {
						id = label
					}
					return id, label, nil
				}
			}
		}
		// Only treat [, (, { as a Mermaid shape delimiter when preceded by an unquoted identifier without spaces.
		if pos := strings.IndexAny(s, "[({"); pos >= 0 && !strings.ContainsAny(s[:pos], " \t") {
			rest := s[pos:]
			strictDouble := strings.HasPrefix(rest, "((") || strings.HasPrefix(rest, "{{")
			for _, d := range kbShapeDelims {
				if !strings.HasPrefix(rest, d[0]) {
					continue
				}
				if strictDouble && len(d[0]) == 1 {
					break
				}
				if strings.HasSuffix(rest, d[1]) && len(rest) >= len(d[0])+len(d[1]) {
					id = strings.TrimSpace(s[:pos])
					inner := rest[len(d[0]) : len(rest)-len(d[1])]
					label = unwrapKanbanMarkdownText(inner)
					if id == "" {
						id = label
					}
					return id, label, nil
				}
			}
			return "", "", fmt.Errorf("unclosed bracket in %q", s)
		}
	}
	label = unwrapKanbanMarkdownText(s)
	return label, label, nil
}

func parseKanbanItem(raw string) (id, label string, meta map[string]string, err error) {
	s := strings.TrimSpace(raw)
	meta = make(map[string]string)
	if idx := strings.Index(s, "@{"); idx >= 0 {
		rb := findUnquotedCloseBrace(s, idx+2)
		if rb < 0 {
			return "", "", nil, errors.New("unclosed kanban metadata block")
		}
		metaBody := strings.TrimSpace(s[idx+2 : rb])
		s = strings.TrimSpace(s[:idx])
		for _, pair := range splitTopLevelDelim(metaBody, true) {
			if pair == "" {
				continue
			}
			colon := strings.IndexByte(pair, ':')
			if colon < 0 {
				return "", "", nil, fmt.Errorf("invalid kanban metadata entry %q", pair)
			}
			k := strings.ToLower(unquoteMermaidText(strings.TrimSpace(pair[:colon])))
			v := unquoteMermaidText(strings.TrimSpace(pair[colon+1:]))
			if k != "" && v != "" {
				meta[k] = v
			}
		}
	}
	if s == "" {
		return "", "", meta, nil
	}
	id, label, err = parseKanbanShape(s)
	if err != nil {
		return "", "", nil, err
	}
	return id, label, meta, nil
}
