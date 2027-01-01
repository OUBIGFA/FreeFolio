package mermaid

import (
	"fmt"
	"strconv"
	"strings"
)

type pktField struct {
	start  int
	end    int
	label  string
	tone   uint8
	lineNo int
}

type pktConfig struct {
	bitsPerRow int
	showBits   bool
}

const (
	pktPadX       float32 = 24
	pktPadY       float32 = 22
	pktTitleSize  float32 = 15
	pktRulerSize  float32 = 9.5
	pktOffsetSize float32 = 10.5
	pktBitIdxSize float32 = 9
	pktMinRowH    float32 = 38
	pktRowGap     float32 = 22
	pktMaxRows    int     = 512
)

// pktFieldTones cycles multi-bit fields across distinct tones while reserving
// toneRed exclusively for 1-bit flag cells.
var pktFieldTones = []uint8{
	toneBlue,
	tonePurple,
	toneGreen,
	toneOrange,
	toneTeal,
	tonePink,
	toneYellow,
	toneGray,
}

func parsePacketBitsPerRow(val string, lineNo int) (int, error) {
	clean := strings.TrimSpace(unquoteMermaidText(strings.TrimSpace(val)))
	n, err := strconv.Atoi(clean)
	if err != nil || n < 4 || n > 64 {
		return 0, fmt.Errorf("line %d: invalid bitsPerRow %q (expected 4..64)", lineNo, clean)
	}
	return n, nil
}

func stripYAMLInlineComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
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
		if (c == '"' || c == '\'') && (i == 0 || isQuoteBoundary(s[i-1])) {
			quote = c
			continue
		}
		if c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

func parsePacketShowBits(val string, lineNo int) (bool, error) {
	clean := strings.ToLower(strings.TrimSpace(unquoteMermaidText(strings.TrimSpace(val))))
	switch clean {
	case "true", "yes":
		return true, nil
	case "false", "no":
		return false, nil
	default:
		return false, fmt.Errorf("line %d: invalid showBits %q (expected true or false)", lineNo, clean)
	}
}

// asciiLower lowercases only ASCII A-Z so the returned string always has the
// exact same byte length and byte offsets as s, even with Unicode or invalid UTF-8.
func asciiLower(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func extractDirectiveConfigVal(block, key string) (string, int, bool) {
	lowBlock := asciiLower(block)
	lowKey := asciiLower(key)
	off := 0
	for {
		idx := strings.Index(lowBlock[off:], lowKey)
		if idx < 0 {
			return "", 0, false
		}
		pos := off + idx
		endPos := pos + len(lowKey)
		// Require word boundary around key name (optionally wrapped in quotes).
		prevOK := pos == 0 || !isASCIIAlphaNum(lowBlock[pos-1])
		nextOK := endPos == len(lowBlock) || !isASCIIAlphaNum(lowBlock[endPos])
		if prevOK && nextOK {
			after := block[endPos:]
			afterTrim := strings.TrimLeft(after, "\"' \t\r\n")
			if strings.HasPrefix(afterTrim, ":") {
				valPart := strings.TrimLeft(afterTrim[1:], " \t\r\n")
				stop := strings.IndexAny(valPart, ",}\r\n")
				if stop >= 0 {
					valPart = valPart[:stop]
				}
				return strings.TrimSpace(valPart), pos, true
			}
		}
		off = endPos
	}
}

func extractPacketConfig(src string) (pktConfig, error) {
	cfg := pktConfig{bitsPerRow: 32, showBits: true}
	norm := strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")

	// 1. YAML frontmatter config (--- ... ---).
	trimmed := strings.TrimLeft(norm, " \t\n")
	leadOff := len(norm) - len(trimmed)
	if strings.HasPrefix(trimmed, "---\n") {
		rest := trimmed[4:]
		if end := strings.Index(rest, "\n---"); end >= 0 {
			fmStartLine := 1 + strings.Count(norm[:leadOff], "\n") + 1
			fm := rest[:end]
			for i, ln := range strings.Split(fm, "\n") {
				lineNo := fmStartLine + i
				t := strings.TrimSpace(ln)
				low := strings.ToLower(t)
				if strings.HasPrefix(low, "bitsperrow:") {
					val := stripYAMLInlineComment(t[len("bitsperrow:"):])
					if val == "" {
						continue
					}
					n, err := parsePacketBitsPerRow(val, lineNo)
					if err != nil {
						return cfg, err
					}
					cfg.bitsPerRow = n
				} else if strings.HasPrefix(low, "showbits:") {
					val := stripYAMLInlineComment(t[len("showbits:"):])
					if val == "" {
						continue
					}
					b, err := parsePacketShowBits(val, lineNo)
					if err != nil {
						return cfg, err
					}
					cfg.showBits = b
				}
			}
		}
	}

	// 2. Mermaid %%{init: {"packet": {...}}}%% directives.
	searchOff := 0
	for {
		start := strings.Index(norm[searchOff:], "%%{")
		if start < 0 {
			break
		}
		absStart := searchOff + start
		end := strings.Index(norm[absStart+3:], "}%%")
		if end < 0 {
			break
		}
		block := norm[absStart+3 : absStart+3+end]
		if val, relPos, ok := extractDirectiveConfigVal(block, "bitsPerRow"); ok {
			lineNo := 1 + strings.Count(norm[:absStart+3+relPos], "\n")
			n, err := parsePacketBitsPerRow(val, lineNo)
			if err != nil {
				return cfg, err
			}
			cfg.bitsPerRow = n
		}
		if val, relPos, ok := extractDirectiveConfigVal(block, "showBits"); ok {
			lineNo := 1 + strings.Count(norm[:absStart+3+relPos], "\n")
			b, err := parsePacketShowBits(val, lineNo)
			if err != nil {
				return cfg, err
			}
			cfg.showBits = b
		}
		searchOff = absStart + 3 + end + 3
	}

	return cfg, nil
}

func layoutPacket(cleanLines []string, lineNos []int, fmTitle string, cfg pktConfig, measure MeasureFunc) (Diagram, error) {
	headerLine := 1
	if len(lineNos) > 0 {
		headerLine = lineNos[0]
	}
	if len(cleanLines) < 2 {
		return Diagram{}, fmt.Errorf("line %d: packet diagram has no fields", headerLine)
	}

	title := strings.TrimSpace(fmTitle)
	// Support inline header title: `packet title "UDP Header"` or `packet-beta title "UDP Header"`.
	if headFields := strings.Fields(cleanLines[0]); len(headFields) > 1 {
		headRest := strings.TrimSpace(cleanLines[0][len(headFields[0]):])
		lowRest := strings.ToLower(headRest)
		if strings.HasPrefix(lowRest, "title") && (len(headRest) == 5 || headRest[5] == ' ' || headRest[5] == '\t' || headRest[5] == ':') {
			val := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(headRest[5:]), ":"))
			if cand := unquoteMermaidText(val); cand != "" {
				title = cand
			}
		}
	}

	bitsPerRow := cfg.bitsPerRow
	if bitsPerRow < 4 {
		bitsPerRow = 32
	}
	showBits := cfg.showBits
	maxAllowedBit := pktMaxRows*bitsPerRow - 1

	var fields []*pktField
	nextBit := 0
	inAccDescr := false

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

		colon := strings.IndexByte(t, ':')
		if colon < 0 {
			return Diagram{}, fmt.Errorf("line %d: expected bit specification followed by ':'", lineNo)
		}
		spec := strings.TrimSpace(t[:colon])
		label := unquoteMermaidText(strings.TrimSpace(t[colon+1:]))
		if spec == "" {
			return Diagram{}, fmt.Errorf("line %d: empty bit range", lineNo)
		}

		var sBit, eBit int
		if strings.HasPrefix(spec, "+") {
			count, err := strconv.Atoi(strings.TrimSpace(spec[1:]))
			if err != nil || count <= 0 {
				return Diagram{}, fmt.Errorf("line %d: invalid relative bit count %q", lineNo, spec)
			}
			if nextBit > maxAllowedBit || count > maxAllowedBit-nextBit+1 {
				return Diagram{}, fmt.Errorf("line %d: bit range exceeds maximum %d bits (%d rows)", lineNo, pktMaxRows*bitsPerRow, pktMaxRows)
			}
			sBit = nextBit
			eBit = nextBit + count - 1
		} else if dash := strings.IndexByte(spec, '-'); dash >= 0 {
			s, err1 := strconv.Atoi(strings.TrimSpace(spec[:dash]))
			e, err2 := strconv.Atoi(strings.TrimSpace(spec[dash+1:]))
			if err1 != nil || err2 != nil || s < 0 || e < s {
				return Diagram{}, fmt.Errorf("line %d: invalid bit range %q", lineNo, spec)
			}
			if e > maxAllowedBit {
				return Diagram{}, fmt.Errorf("line %d: bit index %d exceeds maximum %d (%d rows)", lineNo, e, maxAllowedBit, pktMaxRows)
			}
			sBit, eBit = s, e
		} else {
			b, err := strconv.Atoi(spec)
			if err != nil || b < 0 {
				return Diagram{}, fmt.Errorf("line %d: invalid bit index %q", lineNo, spec)
			}
			if b > maxAllowedBit {
				return Diagram{}, fmt.Errorf("line %d: bit index %d exceeds maximum %d (%d rows)", lineNo, b, maxAllowedBit, pktMaxRows)
			}
			sBit, eBit = b, b
		}

		for _, prev := range fields {
			if sBit <= prev.end && eBit >= prev.start {
				return Diagram{}, fmt.Errorf("line %d: bit range %d-%d overlaps previous field %q (%d-%d)",
					lineNo, sBit, eBit, prev.label, prev.start, prev.end)
			}
		}

		f := &pktField{
			start:  sBit,
			end:    eBit,
			label:  label,
			lineNo: lineNo,
		}
		fields = append(fields, f)
		if eBit+1 > nextBit {
			nextBit = eBit + 1
		}
	}

	if len(fields) == 0 {
		return Diagram{}, fmt.Errorf("line %d: packet diagram has no fields", headerLine)
	}

	// Assign balanced tones (1-bit flags exclusively use crisp red accent for instant scannability).
	maxBit := 0
	multiIdx := 0
	for _, f := range fields {
		maxBit = max(maxBit, f.end)
		if f.start == f.end {
			f.tone = toneRed
		} else {
			f.tone = pktFieldTones[multiIdx%len(pktFieldTones)]
			multiIdx++
		}
	}

	numRows := maxBit/bitsPerRow + 1
	bitW := clamp32(768/float32(bitsPerRow), 18, 42)
	if bitsPerRow == 32 {
		bitW = 24
	} else if bitsPerRow == 16 {
		bitW = 38
	}
	gridW := float32(bitsPerRow) * bitW

	// Measure left bit-offset gutter from widest row offset string (e.g., "+192").
	maxOffText := fmt.Sprintf("+%d", (numRows-1)*bitsPerRow)
	offW, _ := measure(maxOffText, pktOffsetSize, false)
	gutterW := max(float32(34), offW+12)

	type pktSeg struct {
		field   *pktField
		row     int
		rs, re  int
		c0      int
		span    int
		isFirst bool
		text    string
		fontSz  float32
		textH   float32
	}

	rowHeights := make([]float32, numRows)
	for r := range rowHeights {
		rowHeights[r] = pktMinRowH
	}
	var segs []pktSeg
	for _, f := range fields {
		sr := f.start / bitsPerRow
		er := f.end / bitsPerRow
		for r := sr; r <= er; r++ {
			rs := max(f.start, r*bitsPerRow)
			re := min(f.end, (r+1)*bitsPerRow-1)
			span := re - rs + 1
			cellW := float32(span)*bitW - 2
			isFirst := r == sr
			rawLabel := f.label
			if !isFirst && rawLabel != "" && span >= 2 {
				rawLabel = rawLabel + " (cont.)"
			}
			fs := float32(12)
			if span == 1 {
				fs = 9.5
			} else if span <= 4 && bitW <= 26 {
				fs = 10.5
			}
			var text string
			var th float32
			if rawLabel != "" {
				availW := max(float32(12), cellW-8)
				if span == 1 {
					// Single-bit cells stay single-line and truncate cleanly using bold metrics.
					text = truncateBoldChartText(rawLabel, fs, cellW-4, measure)
					_, th = measure(text, fs, true)
				} else {
					text, _, th = wrapClassText(rawLabel, fs, true, availW, measure)
				}
			}
			rowHeights[r] = max(rowHeights[r], th+16)
			segs = append(segs, pktSeg{
				field:   f,
				row:     r,
				rs:      rs,
				re:      re,
				c0:      rs % bitsPerRow,
				span:    span,
				isFirst: isFirst,
				text:    text,
				fontSz:  fs,
				textH:   th,
			})
		}
	}

	contentW := gutterW + gridW
	var titleWrapped string
	var titleW, titleH float32
	if title != "" {
		titleWrapped, titleW, titleH = wrapClassText(title, pktTitleSize, true, max(contentW, 560), measure)
		contentW = max(contentW, titleW)
	}

	topY := pktPadY
	if titleH > 0 {
		topY += titleH + 12
	}
	rulerH := float32(22)
	rowGap := pktRowGap
	firstRowLead := float32(18)
	if !showBits {
		rowGap = 10
		firstRowLead = 8
	}
	rowY := make([]float32, numRows)
	curY := topY + rulerH + firstRowLead
	for r := 0; r < numRows; r++ {
		if r > 0 {
			curY += rowGap
		}
		rowY[r] = curY
		curY += rowHeights[r]
	}

	totalW := contentW + 2*pktPadX
	totalH := curY + pktPadY
	gx := pktPadX + gutterW

	d := Diagram{
		Kind: "packet",
		W:    totalW,
		H:    totalH,
	}

	if titleWrapped != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  titleWrapped,
			X:     pktPadX,
			Y:     pktPadY,
			W:     max(titleW+2, totalW-2*pktPadX),
			H:     titleH,
			Size:  pktTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Top bit ruler with byte-boundary ticks.
	rulerBaseY := topY + rulerH - 2
	d.Ops = append(d.Ops, DrawOp{
		Verbs: []PathVerb{
			{Op: 'M', P: [3][2]float32{{gx, rulerBaseY}}},
			{Op: 'L', P: [3][2]float32{{gx + gridW, rulerBaseY}}},
		},
		Stroke: Ink{Kind: InkCardLine},
		Width:  1.0,
	})
	for b := 0; b < bitsPerRow; b++ {
		bx := gx + float32(b)*bitW
		isByte := b%8 == 0
		isMajor := isByte || b == bitsPerRow-1 || (bitsPerRow <= 16 && b%4 == 0)
		tickH := float32(3.5)
		strokeInk := Ink{Kind: InkCardLine}
		w := float32(0.8)
		if isByte {
			tickH = 6.5
			strokeInk = Ink{Kind: InkEdge}
			w = 1.2
		}
		d.Ops = append(d.Ops, DrawOp{
			Verbs: []PathVerb{
				{Op: 'M', P: [3][2]float32{{bx, rulerBaseY - tickH}}},
				{Op: 'L', P: [3][2]float32{{bx, rulerBaseY}}},
			},
			Stroke: strokeInk,
			Width:  w,
		})
		if isMajor {
			lbl := strconv.Itoa(b)
			lw, lh := measure(lbl, pktRulerSize, isByte)
			ink := Ink{Kind: InkMuted}
			if isByte {
				ink = Ink{Kind: InkText}
			}
			d.Labels = append(d.Labels, LabelOp{
				Text:  lbl,
				X:     bx + bitW/2 - lw/2,
				Y:     rulerBaseY - 7 - lh - 1,
				W:     lw + 2,
				H:     lh,
				Size:  pktRulerSize,
				Bold:  isByte,
				Align: 0,
				Ink:   ink,
			})
		}
	}
	// Closing right tick on ruler.
	d.Ops = append(d.Ops, DrawOp{
		Verbs: []PathVerb{
			{Op: 'M', P: [3][2]float32{{gx + gridW, rulerBaseY - 6.5}}},
			{Op: 'L', P: [3][2]float32{{gx + gridW, rulerBaseY}}},
		},
		Stroke: Ink{Kind: InkEdge},
		Width:  1.2,
	})

	// 2. Left bit-offset labels per row.
	for r := 0; r < numRows; r++ {
		lbl := fmt.Sprintf("+%d", r*bitsPerRow)
		lw, lh := measure(lbl, pktOffsetSize, false)
		d.Labels = append(d.Labels, LabelOp{
			Text:  lbl,
			X:     gx - lw - 8,
			Y:     rowY[r] + (rowHeights[r]-lh)/2,
			W:     lw + 2,
			H:     lh,
			Size:  pktOffsetSize,
			Align: 1,
			Ink:   Ink{Kind: InkMuted},
		})
	}

	// 3. Field cells, internal byte dividers, bit indices, and labels.
	for _, seg := range segs {
		x := gx + float32(seg.c0)*bitW + 1
		w := float32(seg.span)*bitW - 2
		y := rowY[seg.row]
		h := rowHeights[seg.row]
		tone := seg.field.tone

		d.Ops = append(d.Ops, DrawOp{
			X:      x,
			Y:      y,
			W:      w,
			H:      h,
			Radius: 5,
			Fill:   Ink{Kind: InkToneFill, Tone: tone},
			Stroke: Ink{Kind: InkToneLine, Tone: tone},
			Width:  1.2,
		})

		// Subtle internal dashed byte-boundary guides for multi-byte fields.
		for b := seg.rs + 1; b <= seg.re; b++ {
			if b%8 == 0 {
				bx := gx + float32(b%bitsPerRow)*bitW
				d.Ops = append(d.Ops, DrawOp{
					Verbs: []PathVerb{
						{Op: 'M', P: [3][2]float32{{bx, y + 4}}},
						{Op: 'L', P: [3][2]float32{{bx, y + h - 4}}},
					},
					Stroke: Ink{Kind: InkToneLine, Tone: tone},
					Width:  1.0,
					Dash:   true,
					Alpha:  0.45,
				})
			}
		}

		// Bit indices above each field cell (when showBits is enabled).
		if showBits {
			sTxt := strconv.Itoa(seg.rs)
			sw, sh := measure(sTxt, pktBitIdxSize, false)
			bitY := y - sh - 2
			if seg.span == 1 {
				d.Labels = append(d.Labels, LabelOp{
					Text:  sTxt,
					X:     x + (w-sw)/2,
					Y:     bitY,
					W:     sw + 2,
					H:     sh,
					Size:  pktBitIdxSize,
					Align: 0,
					Ink:   Ink{Kind: InkMuted},
				})
			} else {
				eTxt := strconv.Itoa(seg.re)
				ew, _ := measure(eTxt, pktBitIdxSize, false)
				if sw+ew+8 <= w-4 {
					d.Labels = append(d.Labels,
						LabelOp{
							Text:  sTxt,
							X:     x + 3,
							Y:     bitY,
							W:     sw + 2,
							H:     sh,
							Size:  pktBitIdxSize,
							Align: -1,
							Ink:   Ink{Kind: InkMuted},
						},
						LabelOp{
							Text:  eTxt,
							X:     x + w - ew - 3,
							Y:     bitY,
							W:     ew + 2,
							H:     sh,
							Size:  pktBitIdxSize,
							Align: 1,
							Ink:   Ink{Kind: InkMuted},
						},
					)
				} else {
					rangeTxt := sTxt + "-" + eTxt
					rw, _ := measure(rangeTxt, pktBitIdxSize, false)
					if rw <= w {
						d.Labels = append(d.Labels, LabelOp{
							Text:  rangeTxt,
							X:     x + (w-rw)/2,
							Y:     bitY,
							W:     rw + 2,
							H:     sh,
							Size:  pktBitIdxSize,
							Align: 0,
							Ink:   Ink{Kind: InkMuted},
						})
					} else {
						d.Labels = append(d.Labels, LabelOp{
							Text:  sTxt,
							X:     x + (w-sw)/2,
							Y:     bitY,
							W:     sw + 2,
							H:     sh,
							Size:  pktBitIdxSize,
							Align: 0,
							Ink:   Ink{Kind: InkMuted},
						})
					}
				}
			}
		}

		// Centered field label inside cell.
		if seg.text != "" {
			d.Labels = append(d.Labels, LabelOp{
				Text:  seg.text,
				X:     x + 2,
				Y:     y + (h-seg.textH)/2,
				W:     max(float32(4), w-4),
				H:     seg.textH,
				Size:  seg.fontSz,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: tone},
			})
		}
	}

	return d, nil
}

func truncateBoldChartText(text string, size, maxW float32, measure MeasureFunc) string {
	if w, _ := measure(text, size, true); w <= maxW {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		cand := string(runes[:len(runes)-1]) + "…"
		if w, _ := measure(cand, size, true); w <= maxW {
			return cand
		}
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}
