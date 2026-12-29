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
// reports false when both sides changed overlapping lines
// differently; identical changes on both sides merge once.
func Merge3(base, mine, theirs []string) ([]string, bool) {
	return merge3(base, mine, theirs, false)
}

// Prefer3 keeps preferred at conflicts and applies all independent edits from
// other. Callers must obtain a decision for this exact pair before saving it.
func Prefer3(base, preferred, other []string) []string {
	out, _ := merge3(base, preferred, other, true)
	return out
}

// Split one-for-one replacements so a choice on one row does not discard an
// independent edit on the next row. Insertions and deletions stay atomic.
func splitReplacements(edits []hunk) []hunk {
	var out []hunk
	for _, h := range edits {
		if h.z-h.a > 1 && h.z-h.a == len(h.lines) {
			for i := range h.lines {
				out = append(out, hunk{h.a + i, h.a + i + 1, h.lines[i : i+1]})
			}
		} else {
			out = append(out, h)
		}
	}
	return out
}

func merge3(base, mine, theirs []string, preferMine bool) ([]string, bool) {
	if slices.Equal(base, theirs) {
		return mine, true
	}
	if slices.Equal(base, mine) || slices.Equal(mine, theirs) {
		return theirs, true
	}
	ours, others := splitReplacements(hunks(base, mine)), splitReplacements(hunks(base, theirs))
	var picked []hunk
	start := 0
	for _, t := range others {
		// Both lists are sorted. Avoid comparing every pair of rows when
		// both versions have a long run of one-for-one replacements.
		for start < len(ours) && ours[start].z <= t.a && ours[start].a < t.a {
			start++
		}
		skip := false
		for _, m := range ours[start:] {
			if m.a > t.z {
				break
			}
			if m.a == t.a && m.z == t.z && slices.Equal(m.lines, t.lines) {
				skip = true
				break
			}
			if m.a < t.z && t.a < m.z || m.a == t.a && (m.a == m.z || t.a == t.z) {
				if preferMine {
					skip = true
					break
				}
				return nil, false
			}
		}
		if !skip {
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
