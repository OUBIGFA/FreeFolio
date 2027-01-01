package document

import (
	"cmp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// CanSortTable reports whether table id can be sorted: it has at least two
// sortable rows (below its header, or all rows when header is disabled) and no
// merged cells, which rows moving apart would break.
func (d *Document) CanSortTable(id string) bool {
	for _, b := range d.Blocks {
		if b.ID == id && b.Kind == "table" {
			minRows := 3
			if b.NoHeader {
				minRows = 2
			}
			return len(b.Children) >= minRows && CoveredCells(b) == nil
		}
	}
	return false
}

// SortTable orders the sortable rows of table id by the text of column col,
// as one step of the history: numbers by value, other text in natural order
// (file 2 before file 10), ignoring case; empty cells last either way.
// The sort is stable.
func (e *Engine) SortTable(id string, col int, descending bool) {
	if !e.Doc.CanSortTable(id) {
		return
	}
	e.Edit(func() {
		parent, index := e.find(id)
		if parent == nil {
			return
		}
		table := (*parent)[index]
		if col < 0 || col >= len(table.Children[0].Children) {
			return
		}
		body := table.Children[1:]
		if table.NoHeader {
			body = table.Children
		}
		// A comma can mean either a decimal point or a thousands separator.
		// Choose once so all values in the column use the same scale.
		decimalComma := false
		for _, row := range body {
			if hasDecimalComma(strings.TrimSpace(row.Children[col].Text())) {
				decimalComma = true
				break
			}
		}
		sort.SliceStable(body, func(i, j int) bool {
			a, b := strings.TrimSpace(body[i].Children[col].Text()), strings.TrimSpace(body[j].Children[col].Text())
			if (a == "") != (b == "") {
				return b == ""
			}
			if descending {
				return naturalLess(b, a, decimalComma)
			}
			return naturalLess(a, b, decimalComma)
		})
		e.FocusBlock(table.ID)
	})
}

// naturalLess also recognizes formatted numbers occupying a whole table cell.
func naturalLess(a, b string, decimalComma bool) bool {
	if x, err := parseCellNumber(a, decimalComma); err == nil {
		if y, err := parseCellNumber(b, decimalComma); err == nil {
			return x < y
		}
	}
	return CompareNaturalText(a, b) < 0
}

// A single comma in a number like 1,5 or 1234,567 cannot group thousands.
// Ambiguous values such as 1,000 retain their usual meaning without such a clue.
func hasDecimalComma(s string) bool {
	whole, fraction, found := strings.Cut(s, ",")
	if !found || strings.ContainsAny(fraction, ",.") {
		return false
	}
	if _, err := strconv.ParseFloat(whole+"."+fraction, 64); err != nil {
		return false
	}
	digits := strings.TrimLeft(whole, "+-")
	tail, _, _ := strings.Cut(fraction, "e")
	tail, _, _ = strings.Cut(tail, "E")
	return len(digits) > 3 || strings.HasPrefix(digits, "0") || len(tail) != 3
}

func parseCellNumber(s string, decimalComma bool) (float64, error) {
	if decimalComma && strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		return strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	}
	return strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
}

// CompareNaturalText compares text case-insensitively, treating each run of
// digits as a number so that "file 2" sorts before "file 10". Leading zeros
// do not break ties, so later parts of the text can decide the order.
func CompareNaturalText(a, b string) int {
	a, b = strings.Map(naturalRune, a), strings.Map(naturalRune, b)
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			na, restA := cutDigits(a)
			nb, restB := cutDigits(b)
			// Compare significant digits directly, even for numbers too long
			// to fit in a machine integer.
			if c := cmp.Compare(len(na), len(nb)); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			a, b = restA, restB
			continue
		}
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

// naturalRune folds case and maps decimal digits to ASCII so mixed widths
// compare by value. Unicode encodes decimal digits in consecutive sets of ten.
func naturalRune(r rune) rune {
	if r <= unicode.MaxASCII || !unicode.IsDigit(r) {
		return unicode.ToLower(r)
	}
	first := r
	for unicode.IsDigit(first - 1) {
		first--
	}
	return '0' + (r-first)%10
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

func cutDigits(s string) (digits, rest string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return strings.TrimLeft(s[:i], "0"), s[i:]
}

// DelimitedTable builds a table from rows of fields, the first row its
// header. Ragged rows are padded with empty cells.
func DelimitedTable(rows [][]string) *Block {
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	table := Table(len(rows), cols)
	for i, r := range rows {
		for j, field := range r {
			table.Children[i].Children[j].Runs = []Run{{Text: strings.ReplaceAll(field, "\r\n", "\n")}}
		}
	}
	return table
}
