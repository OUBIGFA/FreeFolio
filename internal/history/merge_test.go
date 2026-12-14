package history

import (
	"strings"
	"testing"
)

func TestMerge3(t *testing.T) {
	split := func(s string) []string { return strings.Split(s, "\n") }
	for _, c := range []struct {
		name, base, mine, theirs, want string
		ok                             bool
	}{
		{"theirs only", "a\nb\nc", "a\nb\nc", "a\nB\nc", "a\nB\nc", true},
		{"mine only", "a\nb\nc", "A\nb\nc", "a\nb\nc", "A\nb\nc", true},
		{"separate lines", "a\nb\nc\nd", "A\nb\nc\nd", "a\nb\nc\nD", "A\nb\nc\nD", true},
		{"same change", "a\nb", "a\nB", "a\nB", "a\nB", true},
		{"insert and edit apart", "a\nb\nc", "a\nb\nc\nx", "A\nb\nc", "A\nb\nc\nx", true},
		{"same line differs", "a\nb", "a\nmine", "a\ntheirs", "", false},
		{"inserts at one point", "a\nb", "a\nx\nb", "a\ny\nb", "", false},
		{"insert inside removal", "a\nb\nc", "a\nb\nx\nc", "a", "", false},
	} {
		got, ok := Merge3(split(c.base), split(c.mine), split(c.theirs))
		if ok != c.ok || ok && strings.Join(got, "\n") != c.want {
			t.Errorf("%s: %q %v", c.name, strings.Join(got, "\n"), ok)
		}
	}
}
