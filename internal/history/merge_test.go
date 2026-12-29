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

func TestPrefer3ConflictRanges(t *testing.T) {
	for _, tc := range []struct{ base, local, edit, localFirst, editFirst string }{
		{"a b c", "A mine c", "a bot C", "A mine C", "A bot C"},
		{"a b c", "a middle b c", "a add b C", "a middle b C", "a add b C"},
		{"a b c d", "a b x c d", "a d", "a b x c d", "a d"},
		{"a b c d", "a local d", "a b new d", "a local d", "a b new d"},
	} {
		base, mine, theirs := strings.Fields(tc.base), strings.Fields(tc.local), strings.Fields(tc.edit)
		if _, ok := Merge3(base, mine, theirs); ok {
			t.Fatal("missing conflict", tc)
		}
		if got := strings.Join(Prefer3(base, mine, theirs), " "); got != tc.localFirst {
			t.Errorf("keep %q: %s", tc.local, got)
		}
		if got := strings.Join(Prefer3(base, theirs, mine), " "); got != tc.editFirst {
			t.Errorf("take %q: %s", tc.edit, got)
		}
	}
}
