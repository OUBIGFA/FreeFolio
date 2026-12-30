package editor

// Tables from delimited text: rows copied from a spreadsheet arrive as
// tab-separated lines, which paste as a table; comma-separated text
// becomes one through the command bar, since prose has commas too.

import (
	"encoding/csv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/egoist/mygo/transfer"
)

// parseDelimited reads text as rows of fields separated by sep, quoted as
// CSV quotes them. It needs two rows or more, two fields or more in the
// first, and every row as wide as the first (strict, for tabs) or any
// width (else).
func parseDelimited(text string, sep rune, strict bool) ([][]string, bool) {
	text = strings.TrimRight(normalizeLineBreaks(text), "\n")
	if text == "" || len(text) > 4<<20 {
		return nil, false
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = sep
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 || len(rows[0]) < 2 || len(rows) > 2000 || len(rows[0]) > 64 {
		return nil, false
	}
	if strict {
		for _, row := range rows {
			if len(row) != len(rows[0]) {
				return nil, false
			}
		}
	}
	return rows, true
}

// tabTable is the table tab-separated text makes, or nil when it is not
// spreadsheet rows.
func tabTable(text string) *document.Document {
	if !strings.Contains(text, "\t") {
		return nil
	}
	rows, ok := parseDelimited(text, '\t', true)
	if !ok {
		return nil
	}
	return pastedDelimitedTable(rows)
}

// singleRowTabTable parses a single tab-separated row (two or more columns),
// used when a spreadsheet app such as Apple Numbers puts TSV + PNG without HTML.
func singleRowTabTable(text string) *document.Document {
	if !strings.Contains(text, "\t") || len(text) > 4<<20 {
		return nil
	}
	trimmed := strings.TrimRight(normalizeLineBreaks(text), "\n")
	if trimmed == "" || strings.ContainsRune(trimmed, '\n') {
		return nil
	}
	r := csv.NewReader(strings.NewReader(trimmed))
	r.Comma = '\t'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) != 1 || len(rows[0]) < 2 || len(rows[0]) > 64 {
		return nil
	}
	return pastedDelimitedTable(rows)
}

func pastedDelimitedTable(rows [][]string) *document.Document {
	for _, row := range rows {
		for i, field := range row {
			row[i] = pastedCellText(field)
		}
	}
	doc := document.New()
	doc.Blocks = []*document.Block{document.DelimitedTable(rows)}
	return doc
}

// PasteAsTable pastes the clipboard's HTML table or delimited text as a table,
// its fields separated by tabs, commas or semicolons, whichever makes one. It
// reports whether there was a table to paste.
func (e *Editor) PasteAsTable() bool {
	if e.ReadOnly || e.services == (ui.Services{}) {
		return false
	}
	if data, err := e.services.ReadClipboardData(transfer.HTML).Read(transfer.HTML); err == nil && len(data) > 0 && len(data) < 8<<20 {
		if doc := ImportHTML(string(data)); doc.HasKind("table") {
			startID := e.Engine.LeafAt(e.Caret).Block.ID
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			e.dismissInlineMenusOnPaste(startID)
			e.reveal = true
			return true
		}
	}
	text := e.services.ReadClipboard()
	for _, sep := range []rune{'\t', ',', ';'} {
		if rows, ok := parseDelimited(text, sep, false); ok {
			startID := e.Engine.LeafAt(e.Caret).Block.ID
			doc := pastedDelimitedTable(rows)
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			e.dismissInlineMenusOnPaste(startID)
			e.reveal = true
			return true
		}
	}
	return false
}

func pastedCellText(s string) string {
	if !strings.Contains(s, `\(`) && !strings.Contains(s, `\[`) {
		return s
	}
	var out strings.Builder
	last := 0
	for i := 0; i+1 < len(s); {
		switch s[i] {
		case '`':
			i, _ = scanMarkdownBackticks(s, i)
		case '$':
			if z, ok := scanMarkdownInlineDollar(s, i); ok {
				i = z + 1
			} else {
				i++
			}
		case '\\':
			open := s[i+1]
			i += 2
			if open != '(' && open != '[' {
				continue
			}
			k := findInlineBracketMathClose(s[i:], open)
			if k < 0 {
				continue
			}
			body := strings.TrimSpace(s[i : i+k])
			if body != "" && !strings.ContainsAny(s[i:i+k], "\r\n\u2028") {
				out.WriteString(s[last : i-2])
				out.WriteByte('$')
				out.WriteString(body)
				out.WriteByte('$')
				last = i + k + 2
			}
			i += k + 2
		default:
			i++
		}
	}
	if last == 0 {
		return s
	}
	out.WriteString(s[last:])
	return out.String()
}
