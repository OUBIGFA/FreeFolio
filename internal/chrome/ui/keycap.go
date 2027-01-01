package ui

import (
	"regexp"
	"runtime"
	"strings"
)

// emojiFamily is the system's color emoji font.
func emojiFamily() string {
	switch runtime.GOOS {
	case "windows":
		return "Segoe UI Emoji"
	case "darwin":
		return "Apple Color Emoji"
	}
	return "Noto Color Emoji"
}

// ColorKeycaps gives keycap emoji, as 1️⃣ (a digit, # or * with an optional
// U+FE0F and the enclosing keycap U+20E3), the color emoji font. The text
// fonts hold the digit, so font fallback draws it in them with the keycap
// as a box or an outline. Only fonts change: the text and its offsets stay.
func ColorKeycaps(spans []Span) []Span {
	var all strings.Builder
	found := false
	for _, s := range spans {
		if strings.ContainsRune(s.Text, '\u20e3') {
			found = true
			break
		}
	}
	if !found {
		return spans
	}
	for _, s := range spans {
		all.WriteString(s.Text)
	}
	text := all.String()
	keys := keycapPattern.FindAllStringIndex(text, -1)
	if len(keys) == 0 {
		return spans
	}
	var out []Span
	done, end := 0, 0
	for _, s := range spans {
		end += len(s.Text)
		for len(keys) > 0 && keys[0][0] < end {
			pair := keys[0]
			keys = keys[1:]
			if done < pair[0] {
				part := s
				part.Text = text[done:pair[0]]
				out = append(out, part)
			}
			k := s
			k.Text = text[pair[0]:pair[1]]
			k.Font = emojiFamily()
			out = append(out, k)
			done = pair[1]
		}
		if done < end {
			s.Text = text[done:end]
			out = append(out, s)
			done = end
		}
	}
	return out
}

var keycapPattern = regexp.MustCompile("[0-9#*]\ufe0f?\u20e3")
