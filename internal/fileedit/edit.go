// Package fileedit ports OpenCode's file edit and patch algorithms to Go.
// Copyright (c) 2025 opencode. MIT; see third_party/opencode/LICENSE.
// Source revision and function mapping: third_party/opencode/README.md.
package fileedit

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type match struct{ start, end int }

// Edit has OpenCode edit.ts semantics: exact, then typography, then trailing
// whitespace matching. Offsets use runes so its one-to-one Unicode mappings
// remain correct in Go's UTF-8 strings. Unmatched bytes and line endings survive.
func Edit(source, oldString, newString string, replaceAll bool) (string, int, error) {
	if !utf8.ValidString(source) || !utf8.ValidString(oldString) || !utf8.ValidString(newString) {
		return "", 0, errors.New("file edits require valid UTF-8")
	}
	if oldString == newString {
		return "", 0, errors.New("No changes to apply: oldString and newString are identical.")
	}
	if oldString == "" {
		return "", 0, errors.New("oldString must not be empty. Use write to create or overwrite a file.")
	}
	endingsOnly := strings.ReplaceAll(oldString, "\r", "") == strings.ReplaceAll(newString, "\r", "")
	var matches []match
	replace := func(match) (string, error) { return newString, nil }
	original := []rune(source)
	if endingsOnly {
		matches = findOccurrences(original, []rune(oldString))
	} else {
		view := []rune(strings.ReplaceAll(source, "\r\n", "\n"))
		search := strings.ReplaceAll(oldString, "\r\n", "\n")
		matches = findOccurrences(view, []rune(search))
		if len(matches) == 0 {
			matches = findOccurrences([]rune(normalize(string(view))), []rune(normalize(search)))
		}
		if len(matches) == 0 {
			matches = findLineOccurrences(string(view), search)
		}
		replacement := strings.ReplaceAll(newString, "\r\n", "\n")
		if !strings.Contains(source, "\r") {
			replace = func(match) (string, error) { return replacement, nil }
		} else {
			var removed []int
			for i := 0; i+1 < len(original); i++ {
				if original[i] == '\r' && original[i+1] == '\n' {
					removed = append(removed, i-len(removed))
				}
			}
			for i := range matches {
				matches[i] = match{matches[i].start + sort.SearchInts(removed, matches[i].start), matches[i].end + sort.SearchInts(removed, matches[i].end)}
			}
			fileEnding := lineEnding(source, "\n")
			replace = func(m match) (string, error) {
				region := string(original[m.start:m.end])
				return withRegionEndings(region, replacement, lineEnding(region, fileEnding))
			}
		}
	}
	if len(matches) == 0 {
		hint := missHint(source, oldString, newString)
		if hint != "" {
			hint = "\n\n" + hint
		}
		return "", 0, fmt.Errorf("Could not find oldString. It must match exactly, including whitespace and indentation.%s", hint)
	}
	if len(matches) > 1 && !replaceAll {
		return "", 0, fmt.Errorf("Found %d matches for oldString, but expected exactly one. Add more surrounding context to make oldString unique, or set replaceAll to true to replace every occurrence.\n\n%s", len(matches), matchHint(original, matches))
	}
	var result strings.Builder
	result.Grow(len(source))
	start := 0
	for _, m := range matches {
		text, err := replace(m)
		if err != nil {
			return "", 0, err
		}
		result.WriteString(string(original[start:m.start]))
		result.WriteString(text)
		start = m.end
	}
	result.WriteString(string(original[start:]))
	if result.String() == source {
		return "", 0, errors.New("No changes to apply: the edit leaves the file unchanged. Line endings follow the file; to change them, write \\r explicitly in oldString or newString.")
	}
	return result.String(), len(matches), nil
}

func normalize(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune("‘’‚‛", r):
			return '\''
		case strings.ContainsRune("“”„‟", r):
			return '"'
		case strings.ContainsRune("‐‑‒–—―−", r):
			return '-'
		case r == '\u00a0' || r >= '\u2002' && r <= '\u200a' || r == '\u202f' || r == '\u205f' || r == '\u3000':
			return ' '
		}
		return r
	}, value)
}

// JS trim includes BOM and excludes U+0085, unlike unicode.IsSpace.
func jsSpace(r rune) bool     { return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r) }
func trimEnd(s string) string { return strings.TrimRightFunc(s, jsSpace) }
func trim(s string) string    { return strings.TrimFunc(s, jsSpace) }

func findOccurrences(content, search []rune) []match {
	var result []match
	if len(search) == 0 {
		return result
	}
	text, needle := string(content), string(search)
	byteOffset, runeOffset := 0, 0
	for byteOffset < len(text) {
		found := strings.Index(text[byteOffset:], needle)
		if found < 0 {
			break
		}
		start := runeOffset + utf8.RuneCountInString(text[byteOffset:byteOffset+found])
		result = append(result, match{start, start + len(search)})
		byteOffset += found + len(needle)
		runeOffset = start + len(search)
	}
	return result
}

func findLineOccurrences(content, search string) []match {
	trailing := strings.HasSuffix(search, "\n")
	expected := strings.Split(search, "\n")
	if trailing {
		expected = expected[:len(expected)-1]
	}
	type line struct {
		text                   string
		start, end, contentEnd int
		newline                bool
	}
	var lines []line
	start := 0
	for _, s := range strings.SplitAfter(content, "\n") {
		if s == "" {
			continue
		}
		text := strings.TrimSuffix(s, "\n")
		end := start + utf8.RuneCountInString(s)
		lines = append(lines, line{text, start, end, start + utf8.RuneCountInString(strings.TrimSuffix(text, "\r")), strings.HasSuffix(s, "\n")})
		start = end
	}
	var result []match
	for i := 0; i+len(expected) <= len(lines); i++ {
		same := true
		for j, s := range expected {
			if normalize(trimEnd(lines[i+j].text)) != normalize(trimEnd(s)) {
				same = false
				break
			}
		}
		if !same {
			continue
		}
		last := lines[i+len(expected)-1]
		if trailing && !last.newline {
			continue
		}
		end := last.contentEnd
		if trailing {
			end = last.end
		}
		candidate := match{lines[i].start, end}
		if len(result) > 0 && result[len(result)-1].end > candidate.start {
			continue
		}
		result = append(result, candidate)
	}
	return result
}

func lineEnding(text, fallback string) string {
	crlf := strings.Count(text, "\r\n")
	lf := strings.Count(text, "\n") - crlf
	if crlf == lf {
		return fallback
	}
	if crlf > lf {
		return "\r\n"
	}
	return "\n"
}

func withRegionEndings(region, replacement, fallback string) (string, error) {
	if !strings.Contains(replacement, "\n") {
		return replacement, nil
	}
	if !strings.Contains(region, "\n") || fallback == "\r\n" && strings.Count(region, "\n") == strings.Count(region, "\r\n") {
		return strings.ReplaceAll(replacement, "\n", fallback), nil
	}
	if fallback == "\n" && !strings.Contains(region, "\r\n") {
		return replacement, nil
	}
	before := strings.Split(strings.ReplaceAll(region, "\r\n", "\n"), "\n")
	var endings []string
	for i, r := range region {
		if r == '\n' {
			end := "\n"
			if i > 0 && region[i-1] == '\r' {
				end = "\r\n"
			}
			endings = append(endings, end)
		}
	}
	after := strings.Split(replacement, "\n")
	keys := func(lines []string) []string {
		out := make([]string, len(lines))
		for i, s := range lines {
			out[i] = normalize(trimEnd(s))
		}
		return out
	}
	source, err := alignLines(keys(before), keys(after))
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for i, line := range after {
		out.WriteString(line)
		if i == len(after)-1 {
			break
		}
		ending := fallback
		if source[i] >= 0 && source[i] < len(endings) {
			ending = endings[source[i]]
		}
		out.WriteString(ending)
	}
	return out.String(), nil
}

func alignLines(before, after []string) ([]int, error) {
	width := len(after) + 1
	// A desktop host must not allocate an unbounded quadratic table. Report
	// the limit so the model can issue smaller edits; do not change matching.
	if int64(len(before)+1)*int64(width) > 16_000_000 {
		return nil, errors.New("edit has too many lines; split it into smaller exact edits")
	}
	table := make([]uint32, (len(before)+1)*width)
	for i := len(before) - 1; i >= 0; i-- {
		for j := len(after) - 1; j >= 0; j-- {
			if before[i] == after[j] {
				table[i*width+j] = table[(i+1)*width+j+1] + 1
			} else {
				table[i*width+j] = max(table[(i+1)*width+j], table[i*width+j+1])
			}
		}
	}
	result := make([]int, len(after))
	for i := range result {
		result[i] = -1
	}
	var gapBefore, gapAfter []int
	flush := func() {
		for k, j := range gapAfter {
			if k < len(gapBefore) {
				result[j] = gapBefore[k]
			}
		}
		gapBefore, gapAfter = nil, nil
	}
	i, j := 0, 0
	for i < len(before) && j < len(after) {
		if before[i] == after[j] {
			flush()
			result[j] = i
			i++
			j++
			continue
		}
		if table[(i+1)*width+j] >= table[i*width+j+1] {
			gapBefore = append(gapBefore, i)
			i++
		} else {
			gapAfter = append(gapAfter, j)
			j++
		}
	}
	for ; i < len(before); i++ {
		gapBefore = append(gapBefore, i)
	}
	for ; j < len(after); j++ {
		gapAfter = append(gapAfter, j)
	}
	flush()
	return result, nil
}

func matchHint(source []rune, matches []match) string {
	var out strings.Builder
	out.WriteString("Matches:")
	line, start, last, count, total := 1, 0, 0, 0, 0
	flush := func() {
		if count == 0 || total > 5 {
			return
		}
		end := start
		for end < len(source) && source[end] != '\n' {
			end++
		}
		s := []rune(strings.TrimSpace(string(source[start:end])))
		if len(s) > 120 {
			s = append(s[:120], '…')
		}
		fmt.Fprintf(&out, "\n%d: %s", line, string(s))
		if count > 1 {
			fmt.Fprintf(&out, " (%d matches)", count)
		}
	}
	for _, m := range matches {
		at := m.start
		for at < m.end && (source[at] == '\r' || source[at] == '\n') {
			at++
		}
		if at == m.end {
			at = m.start
		}
		for ; last < at; last++ {
			if source[last] == '\n' {
				flush()
				count = 0
				line++
				start = last + 1
			}
		}
		if count == 0 {
			total++
		}
		count++
	}
	flush()
	if total == 6 {
		out.WriteString("\n... and 1 more line")
	} else if total > 6 {
		fmt.Fprintf(&out, "\n... and %d more lines", total-5)
	}
	return out.String()
}

func missHint(source, oldString, newString string) string {
	view := strings.ReplaceAll(source, "\r\n", "\n")
	replacement := strings.ReplaceAll(newString, "\r\n", "\n")
	if utf8.RuneCountInString(trim(replacement)) >= 20 && strings.Contains(normalize(view), normalize(replacement)) {
		return "newString is already in the file, so this edit may already be applied."
	}
	key := func(s string) string { return strings.Join(strings.FieldsFunc(normalize(s), jsSpace), " ") }
	distinct := func(s string) bool {
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				return true
			}
		}
		return false
	}
	lines, search := strings.Split(view, "\n"), strings.Split(strings.ReplaceAll(oldString, "\r\n", "\n"), "\n")
	positions := map[string][]int{}
	for i, s := range lines {
		k := key(s)
		if distinct(k) {
			positions[k] = append(positions[k], i)
		}
	}
	votes := map[int]int{}
	var order []int
	wanted := 0
	for offset, s := range search {
		k := key(s)
		if !distinct(k) {
			continue
		}
		wanted++
		for _, i := range positions[k] {
			start := i - offset
			if votes[start] == 0 {
				order = append(order, start)
			}
			votes[start]++
		}
	}
	start, count := 0, 0
	for _, i := range order {
		if votes[i] > count {
			start, count = i, votes[i]
		}
	}
	if count == 0 || count*2 < wanted {
		if search[len(search)-1] == "" {
			search = search[:len(search)-1]
		}
		if len(search) == 0 || len(search) > 3 {
			return ""
		}
		needle := []rune(key(strings.Join(search, " ")))
		if len(needle) < 6 || len(needle) > 400 || !distinct(string(needle)) {
			return ""
		}
		// Similarity changes only the hint. Never silently apply a near match.
		pairs := make(map[[2]rune]int)
		for i := 1; i < len(needle); i++ {
			pairs[[2]rune{needle[i-1], needle[i]}]++
		}
		best, score := -1, 0.6
		seen := make(map[[2]rune]int)
		for i := 0; i+len(search) <= min(len(lines), 20000); i++ {
			candidate := []rune(key(strings.Join(lines[i:i+len(search)], " ")))
			if len(candidate) > 400 || len(candidate)*5 < len(needle)*2 || len(candidate)*2 > len(needle)*5 {
				continue
			}
			clear(seen)
			shared := 0
			for j := 1; j < len(candidate); j++ {
				p := [2]rune{candidate[j-1], candidate[j]}
				if seen[p] < pairs[p] {
					seen[p]++
					shared++
				}
			}
			sim := float64(2*shared) / float64(len(needle)+len(candidate)-2)
			if sim > score || best < 0 && sim == score {
				best, score = i, sim
			}
		}
		if best < 0 {
			return ""
		}
		return hintLines(lines, best, best+len(search))
	}
	first, last := 0, len(search)-1
	for key(search[first]) == "" {
		first++
	}
	for key(search[last]) == "" {
		last--
	}
	from, to := max(0, start+first), min(len(lines), start+last+1)
	for i := first; i <= last; i++ {
		pos := start + i
		if pos < from || pos >= to || normalize(strings.TrimRightFunc(lines[pos], jsSpace)) != normalize(strings.TrimRightFunc(search[i], jsSpace)) {
			from = max(from, min(pos-3, to-12))
			break
		}
	}
	return hintLines(lines, from, min(from+12, to))
}

func hintLines(lines []string, from, to int) string {
	out := []string{"The closest lines in the file:"}
	for i := from; i < to; i++ {
		s := []rune(lines[i])
		if len(s) > 200 {
			s = append(s[:200], '…')
		}
		out = append(out, fmt.Sprintf("%d: %s", i+1, string(s)))
	}
	return strings.Join(out, "\n")
}
