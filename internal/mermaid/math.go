package mermaid

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MathSpan identifies a TeX formula span ($...$ or $$...$$) inside a Mermaid label.
type MathSpan struct {
	Start   int    // byte offset of the opening delimiter
	End     int    // byte offset immediately after the closing delimiter
	Source  string // trimmed TeX source inside delimiters
	Display bool   // true for $$...$$, false for $...$
}

// ScanMathSpans finds valid TeX formula spans inside s. Display spans ($$...$$)
// may cross newlines; inline spans ($...$) stay on a single line and follow
// currency-safe Pandoc/Markdown delimiter rules so prices like "$5 to $10" stay
// plain text.
func ScanMathSpans(s string) []MathSpan {
	if !strings.ContainsRune(s, '$') {
		return nil
	}
	var out []MathSpan
	for i := 0; i < len(s); {
		if s[i] == '\\' {
			_, n := utf8.DecodeRuneInString(s[min(i+1, len(s)):])
			i += 1 + n
			continue
		}
		if s[i] != '$' {
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '$' {
			if i+2 < len(s) && s[i+2] == '$' {
				for i < len(s) && s[i] == '$' {
					i++
				}
				continue
			}
			z := findClosingDoubleDollar(s, i+2)
			if z >= 0 {
				src := strings.TrimSpace(s[i+2 : z])
				if src != "" {
					out = append(out, MathSpan{
						Start:   i,
						End:     z + 2,
						Source:  src,
						Display: true,
					})
				}
				i = z + 2
				continue
			}
			i += 2
			continue
		}
		if z, ok := findClosingSingleDollar(s, i); ok {
			out = append(out, MathSpan{
				Start:   i,
				End:     z + 1,
				Source:  s[i+1 : z],
				Display: false,
			})
			i = z + 1
			continue
		}
		i++
	}
	return out
}

// mathSpanEndAt reports the byte offset immediately after a valid math span
// starting at s[i], or -1 if s[i:] does not begin a closed math span.
func mathSpanEndAt(s string, i int) int {
	if i < 0 || i >= len(s) || s[i] != '$' {
		return -1
	}
	if i+1 < len(s) && s[i+1] == '$' {
		if i+2 < len(s) && s[i+2] == '$' {
			return -1
		}
		z := findClosingDoubleDollar(s, i+2)
		if z < 0 || strings.TrimSpace(s[i+2:z]) == "" {
			return -1
		}
		return z + 2
	}
	if z, ok := findClosingSingleDollar(s, i); ok {
		return z + 1
	}
	return -1
}

func findClosingDoubleDollar(s string, from int) int {
	for j := from; j < len(s); {
		if s[j] == '\\' {
			if j+1 < len(s) {
				_, n := utf8.DecodeRuneInString(s[j+1:])
				j += 1 + n
				continue
			}
			break
		}
		if s[j] == '$' && j+1 < len(s) && s[j+1] == '$' {
			return j
		}
		j++
	}
	return -1
}

func findClosingSingleDollar(s string, open int) (int, bool) {
	if open+1 >= len(s) || s[open+1] == '$' {
		return 0, false
	}
	first, _ := utf8.DecodeRuneInString(s[open+1:])
	if unicode.IsSpace(first) {
		return 0, false
	}
	z := open + 1
	for z < len(s) && s[z] != '\n' && s[z] != '\r' {
		if s[z] == '\\' {
			if z+1 < len(s) {
				_, rn := utf8.DecodeRuneInString(s[z+1:])
				z += 1 + rn
				continue
			}
			break
		}
		if s[z] == '$' {
			break
		}
		z++
	}
	if z >= len(s) || s[z] != '$' {
		return 0, false
	}
	last, _ := utf8.DecodeLastRuneInString(s[open+1 : z])
	if z == open+1 || unicode.IsSpace(last) {
		return 0, false
	}
	if z+1 < len(s) && ((s[z+1] >= '0' && s[z+1] <= '9') || s[z+1] == '$') {
		return 0, false
	}
	return z, true
}

func splitLinesOutsideMath(s string) []string {
	spans := ScanMathSpans(s)
	if len(spans) == 0 {
		return strings.Split(s, "\n")
	}
	var out []string
	lineStart := 0
	spanIdx := 0
	for i := 0; i < len(s); {
		if spanIdx < len(spans) && i == spans[spanIdx].Start {
			i = spans[spanIdx].End
			spanIdx++
			continue
		}
		if s[i] == '\n' {
			out = append(out, s[lineStart:i])
			lineStart = i + 1
		}
		i++
	}
	out = append(out, s[lineStart:])
	return out
}

func splitWordsPreservingMath(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); {
		if s[i] == '$' {
			if end := mathSpanEndAt(s, i); end > i {
				cur.WriteString(s[i:end])
				i = end
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			flush()
		} else {
			cur.WriteString(s[i : i+n])
		}
		i += n
	}
	flush()
	return out
}
