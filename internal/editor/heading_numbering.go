package editor

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// headingNumbers follows the document order, including headings inside folded
// sections. A level jump creates a single child of the closest preceding parent.
// Headings that already start with a manual section number still advance the
// hierarchy counters so following automatic numbers stay continuous, without
// receiving a duplicate automatic prefix.
func headingNumbers(doc *document.Document) map[string]string {
	numbers, _ := headingNumbersAndCounted(doc)
	return numbers
}

func headingNumbersAndCounted(doc *document.Document) (map[string]string, map[string]bool) {
	if !doc.HeadingNumbering {
		return nil, nil
	}
	numbers := make(map[string]string)
	counted := make(map[string]bool)
	first := 0
	if doc.HasPageTitle() {
		first = 1
	}
	var levels, counts [6]int
	depth := 0
	var walk func([]*document.Block)
	walk = func(blocks []*document.Block) {
		for _, block := range blocks {
			if block == nil {
				continue
			}
			if block.Kind == "toggle" && len(block.Children) > 0 {
				walk(block.Children)
				continue
			}
			if block.Kind != "heading" {
				continue
			}
			text := block.VisibleText()
			if text == "" {
				continue
			}
			counted[block.ID] = true
			level := min(6, max(1, block.Level))
			for depth > 0 && levels[depth-1] >= level {
				depth--
			}
			levels[depth] = level
			counts[depth]++
			clear(counts[depth+1:])
			depth++
			if hasManualHeadingNumber(text) {
				continue
			}
			var number [32]byte
			label := number[:0]
			for i, count := range counts[:depth] {
				if i > 0 {
					label = append(label, '.')
				}
				label = strconv.AppendInt(label, int64(count), 10)
			}
			numbers[block.ID] = string(label)
		}
	}
	walk(doc.Blocks[first:])
	return numbers, counted
}

// hasManualHeadingNumber reports whether text already begins with a manual
// chapter or section prefix (such as "2. ", "2.1 ", "1、", "(1) ", "一、", or
// "第一章 "). Leading years, standalone numbers, IPv4 addresses, and version
// numbers in prose are rejected so automatic numbering still applies.
func hasManualHeadingNumber(text string) bool {
	s := strings.TrimSpace(text)
	if s == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(s)
	switch {
	case r == '(' || r == '（':
		return hasBracketedHeadingNumber(s, r, size)
	case r >= '0' && r <= '9':
		return hasArabicHeadingNumber(s)
	case r == '第':
		return hasOrdinalChapterPrefix(s[size:])
	case isChineseNumeralRune(r):
		return hasChineseNumeralPrefix(s)
	default:
		return false
	}
}

func hasBracketedHeadingNumber(s string, open rune, openSize int) bool {
	closeRune := ')'
	if open == '（' {
		closeRune = '）'
	}
	inner := s[openSize:]
	closeIdx := strings.IndexRune(inner, closeRune)
	if closeIdx <= 0 {
		return false
	}
	token := inner[:closeIdx]
	if !isSingleArabicHeadingIndex(token) && !isChineseNumeralString(token) {
		return false
	}
	rest := inner[closeIdx+utf8.RuneLen(closeRune):]
	if open == '(' {
		return rest == "" || startsWithManualBoundary(rest)
	}
	return !startsWithOperator(rest)
}

func hasArabicHeadingNumber(s string) bool {
	i := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	seg1 := s[:i]
	if !isSingleArabicHeadingIndex(seg1) {
		return false
	}
	rest := s[i:]
	if rest == "" {
		return false
	}
	switch rest[0] {
	case '.':
		if len(rest) > 1 && isASCIIDigit(rest[1]) {
			return hasMultiLevelArabicHeadingNumber(seg1, rest)
		}
		if len(rest) > 1 && rest[1] == '.' {
			return false
		}
		tail := rest[1:]
		return tail == "" || startsWithManualBoundary(tail)
	case ')':
		tail := rest[1:]
		return tail == "" || startsWithManualBoundary(tail)
	}
	r, size := utf8.DecodeRuneInString(rest)
	switch r {
	case '、':
		return !strings.HasPrefix(rest[size:], "、")
	case '）':
		return !startsWithOperator(rest[size:])
	default:
		return false
	}
}

func hasMultiLevelArabicHeadingNumber(seg1, rest string) bool {
	if !isMultiLevelArabicSegment(seg1) {
		return false
	}
	segments := 1
	rem := rest
	for len(rem) > 1 && rem[0] == '.' && isASCIIDigit(rem[1]) {
		rem = rem[1:]
		j := 0
		for j < len(rem) && isASCIIDigit(rem[j]) {
			j++
		}
		if !isMultiLevelArabicSegment(rem[:j]) {
			return false
		}
		segments++
		if segments > 6 {
			return false
		}
		rem = rem[j:]
	}
	if segments < 2 {
		return false
	}
	if rem == "" {
		return true
	}
	switch rem[0] {
	case '.':
		if len(rem) > 1 && rem[1] == '.' {
			return false
		}
		tail := rem[1:]
		return tail == "" || startsWithManualBoundary(tail)
	case ')':
		tail := rem[1:]
		return tail == "" || startsWithManualBoundary(tail)
	case ':':
		tail := rem[1:]
		if tail != "" && isASCIIDigit(tail[0]) {
			return false
		}
		return tail == "" || startsWithManualBoundary(tail)
	}
	r, size := utf8.DecodeRuneInString(rem)
	switch r {
	case '、':
		return !strings.HasPrefix(rem[size:], "、")
	case '）':
		return !startsWithOperator(rem[size:])
	case '：':
		tail := rem[size:]
		return tail == "" || !isASCIIDigit(tail[0])
	default:
		return startsWithManualBoundary(rem)
	}
}

func hasOrdinalChapterPrefix(afterDi string) bool {
	s := strings.TrimLeftFunc(afterDi, unicode.IsSpace)
	if s == "" {
		return false
	}
	if isASCIIDigit(s[0]) {
		j := 0
		for j < len(s) && isASCIIDigit(s[j]) {
			j++
		}
		seg1 := s[:j]
		if !isSingleArabicHeadingIndex(seg1) {
			return false
		}
		s = s[j:]
		if len(s) > 1 && s[0] == '.' && isASCIIDigit(s[1]) {
			if !isMultiLevelArabicSegment(seg1) {
				return false
			}
			segs := 1
			for len(s) > 1 && s[0] == '.' && isASCIIDigit(s[1]) {
				s = s[1:]
				k := 0
				for k < len(s) && isASCIIDigit(s[k]) {
					k++
				}
				if !isMultiLevelArabicSegment(s[:k]) {
					return false
				}
				segs++
				if segs > 4 {
					return false
				}
				s = s[k:]
			}
		}
	} else {
		n, idx := scanChineseNumerals(s)
		if n == 0 || n > 4 {
			return false
		}
		s = s[idx:]
	}
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	for _, unit := range []string{"章", "节", "篇", "部分"} {
		if after, ok := strings.CutPrefix(s, unit); ok {
			// Require a chapter/section title after the unit so standalone
			// headings like "第 3 章" keep their existing numbering behavior.
			title := strings.TrimLeftFunc(after, func(r rune) bool {
				return unicode.IsSpace(r) || r == ':' || r == '：' || r == '、' || r == '.' || r == '-' || r == '—'
			})
			return title != ""
		}
	}
	return false
}

func hasChineseNumeralPrefix(s string) bool {
	n, idx := scanChineseNumerals(s)
	if n == 0 || n > 4 {
		return false
	}
	rest := s[idx:]
	if rest == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(rest)
	switch r {
	case '、':
		return !strings.HasPrefix(rest[size:], "、")
	case '）':
		return !startsWithOperator(rest[size:])
	case ')':
		tail := rest[size:]
		return tail == "" || startsWithManualBoundary(tail)
	default:
		return false
	}
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

// isSingleArabicHeadingIndex accepts 1..999 (allowing leading zeros like "01"
// while rejecting "0", "00", and 4-digit years like "2026").
func isSingleArabicHeadingIndex(seg string) bool {
	if len(seg) == 0 || len(seg) > 3 {
		return false
	}
	nonZero := false
	for i := 0; i < len(seg); i++ {
		if !isASCIIDigit(seg[i]) {
			return false
		}
		if seg[i] != '0' {
			nonZero = true
		}
	}
	return nonZero
}

// isMultiLevelArabicSegment accepts 1..99 without leading zeros, rejecting
// version zeros ("0.9.5", "1.0"), dates ("2026.03", "01.05"), decimals ("1.05"),
// and IPv4 octets ("192.168.1.1").
func isMultiLevelArabicSegment(seg string) bool {
	if len(seg) == 0 || len(seg) > 2 || seg[0] < '1' || seg[0] > '9' {
		return false
	}
	for i := 1; i < len(seg); i++ {
		if !isASCIIDigit(seg[i]) {
			return false
		}
	}
	return true
}

func isChineseNumeralRune(r rune) bool {
	switch r {
	case '一', '二', '三', '四', '五', '六', '七', '八', '九', '十', '百':
		return true
	default:
		return false
	}
}

func scanChineseNumerals(s string) (count, end int) {
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if !isChineseNumeralRune(r) {
			break
		}
		count++
		end += size
	}
	return count, end
}

func isChineseNumeralString(s string) bool {
	n, end := scanChineseNumerals(s)
	return n >= 1 && n <= 4 && end == len(s)
}

func startsWithManualBoundary(s string) bool {
	if s == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsSpace(r) || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func startsWithOperator(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '+', '-', '*', '/', '=', '%':
		return true
	default:
		return false
	}
}

// SetHeadingNumbering updates the document setting from an editor command.
func (e *Editor) SetHeadingNumbering(enabled bool) {
	if !e.ReadOnly {
		e.Engine.SetHeadingNumbering(enabled)
		e.sync()

	}
}

func (e *Editor) outlineHeadingLabel(item outlineItem) string {
	if number := e.layoutInputs.headingNumbers[item.id]; number != "" {
		return number + " " + item.text
	}
	return item.text
}

func headingNumberInset(number string, headingSize float32) float32 {
	return (float32(len(number))*0.65 + 0.35) * headingSize
}

func (e *Editor) numberLabel(r row, indent int) string {
	if n, ok := e.layoutInputs.listNumbers[r.leaf.Block.ID]; ok {
		return n.label(n.ordinal)
	}
	return listNumber(max(1, r.number), indent) + "."
}
