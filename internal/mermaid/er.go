package mermaid

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type erAttr struct {
	typ     string
	name    string
	keys    []string // "PK", "FK" and "UK"
	comment string
}

func (a erAttr) primary() bool { return slices.Contains(a.keys, "PK") }

type erDoc struct {
	title  string
	dir    flowDir
	tables []*flowNode
	rels   []flowEdge
}

func layoutERDiagram(lines []string, fmTitle string, measure MeasureFunc) (Diagram, error) {
	doc, err := parseERDiagram(lines, fmTitle)
	if err != nil {
		return Diagram{}, err
	}
	l := newFlowLayout(doc.dir, doc.tables, doc.rels, nil, measure)
	l.title, l.markers = doc.title, erMarkerRoom
	d := l.layoutTables()
	d.Kind = "er"
	return d, nil
}

func parseERDiagram(lines []string, fmTitle string) (erDoc, error) {
	doc := erDoc{
		title: normalizeLabel(fmTitle),
		dir:   dirTD,
	}

	// Allow optional direction on header line (e.g. "erDiagram LR").
	if headFields := strings.Fields(lines[0]); len(headFields) >= 2 {
		if d, ok := parseERDirection(headFields[1]); ok {
			doc.dir = d
		}
	}

	entMap := map[string]int{}
	ensureEntity := func(id, alias string) int {
		if idx, ok := entMap[id]; ok {
			if alias != "" {
				doc.tables[idx].label = alias
			}
			return idx
		}
		title := alias
		if title == "" {
			title = id
		}
		idx := len(doc.tables)
		doc.tables = append(doc.tables, &flowNode{
			id: id, label: title, shape: ShapeEntity, subgraph: -1, table: &erTable{},
		})
		entMap[id] = idx
		return idx
	}

	addAttr := func(table int, line string) {
		if attr, ok := parseERAttrLine(line); ok {
			t := doc.tables[table].table
			t.attrs = append(t.attrs, attr)
		}
	}

	inEntity := -1
	inAccDescr := false

	for _, raw := range lines[1:] {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			continue
		}
		if inAccDescr {
			if strings.Contains(ln, "}") {
				inAccDescr = false
			}
			continue
		}

		if inEntity >= 0 {
			if ln == "}" {
				inEntity = -1
				continue
			}
			closeHere := false
			if strings.HasSuffix(ln, "}") && !hasUnclosedQuote(ln[:len(ln)-1]) {
				closeHere = true
				ln = strings.TrimSpace(ln[:len(ln)-1])
			}
			if ln != "" {
				addAttr(inEntity, ln)
			}
			if closeHere {
				inEntity = -1
			}
			continue
		}

		low := strings.ToLower(ln)
		switch {
		case strings.HasPrefix(low, "acctitle:"):
			continue
		case strings.HasPrefix(low, "accdescr:"):
			continue
		case low == "accdescr" || strings.HasPrefix(low, "accdescr ") || strings.HasPrefix(low, "accdescr{"):
			if strings.Contains(ln, "{") && !strings.Contains(ln, "}") {
				inAccDescr = true
			}
			continue
		case strings.HasPrefix(low, "classdef ") || strings.HasPrefix(low, "class ") || strings.HasPrefix(low, "style "):
			continue
		}

		if titleArg, ok := timelineKeywordArg(ln, "title"); ok {
			doc.title = normalizeLabel(titleArg)
			continue
		}
		if strings.HasPrefix(low, "direction ") {
			if d, ok := parseERDirection(strings.TrimSpace(ln[len("direction "):])); ok {
				doc.dir = d
				continue
			}
		}

		// Try relationship line first: "<left> <op> <right> [: <label>]".
		if rel, ok := parseERRelationLine(ln); ok {
			u := ensureEntity(rel.leftID, rel.leftAlias)
			v := ensureEntity(rel.rightID, rel.rightAlias)
			doc.rels = append(doc.rels, flowEdge{
				from:   flowEndpoint{index: u},
				to:     flowEndpoint{index: v},
				label:  rel.label,
				style:  rel.style,
				startM: rel.startM,
				endM:   rel.endM,
			})
			continue
		}

		// Try entity block opening (multi-line "ENTITY {" or inline "ENTITY { ... }").
		if openIdx := findUnquotedByte(ln, '{'); openIdx >= 0 {
			head := strings.TrimSpace(ln[:openIdx])
			rest := strings.TrimSpace(ln[openIdx+1:])
			id, alias, ok := parseEREntityRef(head)
			if !ok {
				return erDoc{}, fmt.Errorf("invalid entity declaration %q", ln)
			}
			entIdx := ensureEntity(id, alias)
			if closeIdx := findUnquotedByte(rest, '}'); closeIdx >= 0 {
				inner := strings.TrimSpace(rest[:closeIdx])
				if inner != "" {
					for _, seg := range splitSemicolons(inner) {
						addAttr(entIdx, strings.TrimSpace(seg))
					}
				}
			} else {
				if rest != "" {
					addAttr(entIdx, rest)
				}
				inEntity = entIdx
			}
			continue
		}

		// Standalone entity declaration (e.g. `USER` or `p["Person"]`).
		if id, alias, ok := parseEREntityRef(ln); ok {
			ensureEntity(id, alias)
			continue
		}

		return erDoc{}, fmt.Errorf("invalid erDiagram statement %q", ln)
	}

	if inAccDescr {
		return erDoc{}, errors.New("unclosed accDescr block")
	}
	if inEntity >= 0 {
		return erDoc{}, errors.New("unclosed entity block")
	}
	if len(doc.tables) == 0 {
		return erDoc{}, errors.New("erDiagram has no entities")
	}
	return doc, nil
}

func parseERDirection(s string) (flowDir, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TB", "TD":
		return dirTD, true
	case "BT":
		return dirBT, true
	case "LR":
		return dirLR, true
	case "RL":
		return dirRL, true
	default:
		return dirTD, false
	}
}

type parsedERRel struct {
	leftID     string
	leftAlias  string
	rightID    string
	rightAlias string
	style      EdgeKind
	startM     MarkerKind
	endM       MarkerKind
	label      string
}

func parseERRelationLine(line string) (parsedERRel, bool) {
	if rel, ok := parseERSymbolRelation(line); ok {
		return rel, true
	}
	return parseERWordRelation(line)
}

func parseERSymbolRelation(line string) (parsedERRel, bool) {
	inQuote := false
	n := len(line)
	for i := 0; i < n-1; i++ {
		c := line[i]
		if inQuote {
			if c == '\\' && i+1 < n {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			continue
		}
		var edgeStyle EdgeKind
		switch {
		case c == '-' && line[i+1] == '-':
			edgeStyle = EdgeSolid
		case c == '.' && line[i+1] == '.':
			edgeStyle = EdgeDashed
		default:
			continue
		}

		startM, leftLen, okL := matchERLeftSymbol(line[:i])
		endM, rightLen, okR := matchERRightSymbol(line[i+2:])
		if !okL || !okR {
			continue
		}

		leftPart := strings.TrimSpace(line[:i-leftLen])
		rightAndLabel := strings.TrimSpace(line[i+2+rightLen:])
		if leftPart == "" || rightAndLabel == "" {
			continue
		}

		leftID, leftAlias, ok := parseEREntityRef(leftPart)
		if !ok {
			continue
		}
		rightID, rightAlias, label, ok := parseERRightAndLabel(rightAndLabel)
		if !ok {
			continue
		}
		return parsedERRel{
			leftID:     leftID,
			leftAlias:  leftAlias,
			rightID:    rightID,
			rightAlias: rightAlias,
			style:      edgeStyle,
			startM:     startM,
			endM:       endM,
			label:      label,
		}, true
	}
	return parsedERRel{}, false
}

func matchERLeftSymbol(prefix string) (MarkerKind, int, bool) {
	if len(prefix) >= 2 {
		switch prefix[len(prefix)-2:] {
		case "||":
			return MarkerEROne, 2, true
		case "|o", "o|":
			return MarkerERZeroOne, 2, true
		case "}|", "|{":
			return MarkerEROneMany, 2, true
		case "}o", "o{":
			return MarkerERZeroMany, 2, true
		case "0+":
			return MarkerERZeroMany, 2, true
		case "1+":
			return MarkerEROneMany, 2, true
		}
	}
	if len(prefix) >= 1 && prefix[len(prefix)-1] == '1' && (len(prefix) == 1 || prefix[len(prefix)-2] == ' ' || prefix[len(prefix)-2] == '\t') {
		return MarkerEROne, 1, true
	}
	return MarkerNone, 0, false
}

func matchERRightSymbol(suffix string) (MarkerKind, int, bool) {
	if len(suffix) >= 2 {
		switch suffix[:2] {
		case "||":
			return MarkerEROne, 2, true
		case "o|", "|o":
			return MarkerERZeroOne, 2, true
		case "|{", "}|":
			return MarkerEROneMany, 2, true
		case "o{", "}o":
			return MarkerERZeroMany, 2, true
		case "0+":
			return MarkerERZeroMany, 2, true
		case "1+":
			return MarkerEROneMany, 2, true
		}
	}
	if len(suffix) >= 1 && suffix[0] == '1' && (len(suffix) == 1 || suffix[1] == ' ' || suffix[1] == '\t') {
		return MarkerEROne, 1, true
	}
	return MarkerNone, 0, false
}

// parseERWordRelation supports Mermaid's human-readable cardinality aliases such as:
// `CUSTOMER one or zero to one or more ORDER : places`
// `A only one optionally to zero or many B : "optional link"`
func parseERWordRelation(line string) (parsedERRel, bool) {
	leftEnd, leftID, leftAlias, ok := consumeLeadingEntityRef(line)
	if !ok {
		return parsedERRel{}, false
	}
	rest := strings.TrimSpace(line[leftEnd:])
	if rest == "" {
		return parsedERRel{}, false
	}

	startM, rest, ok := consumeERWordCard(rest)
	if !ok {
		return parsedERRel{}, false
	}

	var edgeStyle EdgeKind
	low := strings.ToLower(rest)
	switch {
	case strings.HasPrefix(low, "optionally to "):
		edgeStyle = EdgeDashed
		rest = strings.TrimSpace(rest[len("optionally to "):])
	case strings.HasPrefix(low, "to "):
		edgeStyle = EdgeSolid
		rest = strings.TrimSpace(rest[len("to "):])
	default:
		return parsedERRel{}, false
	}

	endM, rest, ok := consumeERWordCard(rest)
	if !ok {
		return parsedERRel{}, false
	}
	rightID, rightAlias, label, ok := parseERRightAndLabel(rest)
	if !ok {
		return parsedERRel{}, false
	}
	return parsedERRel{
		leftID:     leftID,
		leftAlias:  leftAlias,
		rightID:    rightID,
		rightAlias: rightAlias,
		style:      edgeStyle,
		startM:     startM,
		endM:       endM,
		label:      label,
	}, true
}

func consumeERWordCard(s string) (MarkerKind, string, bool) {
	low := strings.ToLower(s)
	for _, entry := range []struct {
		phrase string
		marker MarkerKind
	}{
		{"zero or more", MarkerERZeroMany},
		{"zero or many", MarkerERZeroMany},
		{"one or more", MarkerEROneMany},
		{"one or many", MarkerEROneMany},
		{"zero or one", MarkerERZeroOne},
		{"one or zero", MarkerERZeroOne},
		{"only one", MarkerEROne},
		{"many(0)", MarkerERZeroMany},
		{"many(1)", MarkerEROneMany},
		{"0+", MarkerERZeroMany},
		{"1+", MarkerEROneMany},
		{"one", MarkerEROne},
		{"1", MarkerEROne},
	} {
		if strings.HasPrefix(low, entry.phrase) {
			after := s[len(entry.phrase):]
			if len(after) > 0 && (after[0] == ' ' || after[0] == '\t') {
				return entry.marker, strings.TrimSpace(after), true
			}
		}
	}
	return MarkerNone, s, false
}

func parseERRightAndLabel(s string) (id, alias, label string, ok bool) {
	end, id, alias, ok := consumeLeadingEntityRef(s)
	if !ok {
		return "", "", "", false
	}
	rem := strings.TrimSpace(s[end:])
	if rem == "" {
		return id, alias, "", true
	}
	if rem[0] != ':' {
		return "", "", "", false
	}
	rawLabel := strings.TrimSpace(rem[1:])
	return id, alias, normalizeLabel(rawLabel), true
}

// consumeLeadingEntityRef parses a single entity reference at the start of s:
// `"Quoted Name"`, `id["Display Label"]`, `id[Display Label]`, or `id`, with
// optional trailing `:::className`.
func consumeLeadingEntityRef(s string) (end int, id, alias string, ok bool) {
	lead := 0
	for lead < len(s) && (s[lead] == ' ' || s[lead] == '\t') {
		lead++
	}
	s = s[lead:]
	if s == "" {
		return 0, "", "", false
	}
	i := 0
	if s[0] == '"' {
		i = 1
		for i < len(s) {
			if s[i] == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if s[i] == '"' {
				id = strings.ReplaceAll(s[1:i], `\"`, `"`)
				i++
				break
			}
			i++
		}
		if id == "" {
			return 0, "", "", false
		}
	} else {
		for i < len(s) {
			c := s[i]
			if c == ' ' || c == '\t' || c == ':' || c == '[' || c == '{' || c == '}' {
				break
			}
			i++
		}
		if i == 0 {
			return 0, "", "", false
		}
		id = s[:i]
	}

	// Optional display alias `[...]` immediately following ID.
	if i < len(s) && s[i] == '[' {
		j := i + 1
		inQ := false
		for j < len(s) {
			c := s[j]
			if inQ {
				if c == '\\' && j+1 < len(s) {
					j += 2
					continue
				}
				if c == '"' {
					inQ = false
				}
				j++
				continue
			}
			if c == '"' {
				inQ = true
				j++
				continue
			}
			if c == ']' {
				alias = normalizeLabel(s[i+1 : j])
				i = j + 1
				break
			}
			j++
		}
	}

	// Optional `:::className` suffix.
	if strings.HasPrefix(s[i:], ":::") {
		j := i + 3
		for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != ':' && s[j] != '{' {
			j++
		}
		i = j
	}

	if id == "" {
		return 0, "", "", false
	}
	return lead + i, id, alias, true
}

func parseEREntityRef(s string) (id, alias string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	end, id, alias, ok := consumeLeadingEntityRef(s)
	if !ok || strings.TrimSpace(s[end:]) != "" {
		return "", "", false
	}
	return id, alias, true
}

func parseERAttrLine(line string) (erAttr, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return erAttr{}, false
	}

	// Extract optional trailing quoted comment `"..."`.
	var comment string
	if strings.HasSuffix(line, `"`) {
		if qStart := findLastUnescapedQuotePair(line); qStart >= 0 {
			before := strings.TrimSpace(line[:qStart])
			if before != "" {
				comment = strings.ReplaceAll(line[qStart+1:len(line)-1], `\"`, `"`)
				line = before
			}
		}
	}

	toks := splitERAttrTokens(line)
	if len(toks) == 0 {
		return erAttr{}, false
	}
	if len(toks) == 1 {
		return erAttr{name: toks[0], comment: comment}, true
	}

	attr := erAttr{
		typ:     toks[0],
		name:    toks[1],
		comment: comment,
	}
	if len(toks) >= 3 {
		keyRaw := strings.Join(toks[2:], " ")
		if keys, ok := parseERKeyList(keyRaw); ok {
			attr.keys = keys
		} else if attr.comment == "" {
			attr.comment = keyRaw
		}
	}
	return attr, true
}

func splitERAttrTokens(s string) []string {
	var out []string
	var buf strings.Builder
	depthParen := 0
	depthAngle := 0
	inTilde := false
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, buf.String())
			buf.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			depthParen++
			buf.WriteByte(c)
		case ')':
			if depthParen > 0 {
				depthParen--
			}
			buf.WriteByte(c)
		case '<':
			depthAngle++
			buf.WriteByte(c)
		case '>':
			if depthAngle > 0 {
				depthAngle--
			}
			buf.WriteByte(c)
		case '~':
			inTilde = !inTilde
			buf.WriteByte(c)
		case ' ', '\t':
			if depthParen > 0 || depthAngle > 0 || inTilde {
				buf.WriteByte(c)
			} else {
				flush()
			}
		default:
			buf.WriteByte(c)
		}
	}
	flush()
	return out
}

func parseERKeyList(s string) (keys []string, ok bool) {
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		switch key := strings.ToUpper(tok); key {
		case "PK", "FK", "UK":
			keys = append(keys, key)
		default:
			return nil, false
		}
	}
	return keys, len(keys) > 0
}

func findUnquotedByte(s string, target byte) int {
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			continue
		}
		if c == target {
			return i
		}
	}
	return -1
}

func hasUnclosedQuote(s string) bool {
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
		}
	}
	return inQuote
}

func findLastUnescapedQuotePair(s string) int {
	if len(s) < 2 || s[len(s)-1] != '"' {
		return -1
	}
	// Walk forward tracking quote open/close to find the opening quote of the final pair.
	inQuote := false
	lastOpen := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			lastOpen = i
		}
	}
	if inQuote || lastOpen < 0 {
		return -1
	}
	return lastOpen
}
