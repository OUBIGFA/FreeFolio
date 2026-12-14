package history

import "slices"

type hunk struct {
	a, z  int
	lines []string
}

// hunks lists the base line ranges [a, z) that Diff replaces in other.
func hunks(base, other []string) []hunk {
	var out []hunk
	i := 0
	var cur *hunk
	for _, l := range Diff(base, other) {
		if l.Op == Same {
			if cur != nil {
				out = append(out, *cur)
				cur = nil
			}
			i++
			continue
		}
		if cur == nil {
			cur = &hunk{a: i, z: i}
		}
		if l.Op == Removed {
			i++
			cur.z = i
		} else {
			cur.lines = append(cur.lines, l.Text)
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// Merge3 applies the changes from base to theirs onto mine, line by line. It
// reports false when both sides changed the same or touching lines
// differently; identical changes on both sides merge once.
func Merge3(base, mine, theirs []string) ([]string, bool) {
	if slices.Equal(base, theirs) {
		return mine, true
	}
	if slices.Equal(base, mine) || slices.Equal(mine, theirs) {
		return theirs, true
	}
	ours, others := hunks(base, mine), hunks(base, theirs)
	var picked []hunk
	for _, t := range others {
		dup := false
		for _, m := range ours {
			if m.a == t.a && m.z == t.z && slices.Equal(m.lines, t.lines) {
				dup = true
				break
			}
			if m.a < t.z && t.a < m.z || m.a == t.a && (m.a == m.z || t.a == t.z) {
				return nil, false
			}
		}
		if !dup {
			picked = append(picked, t)
		}
	}
	all := append(ours, picked...)
	slices.SortStableFunc(all, func(x, y hunk) int { return x.a - y.a })
	var out []string
	at := 0
	for _, h := range all {
		out = append(out, base[at:h.a]...)
		out = append(out, h.lines...)
		at = h.z
	}
	return append(out, base[at:]...), true
}
