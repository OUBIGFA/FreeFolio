package editor

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const fragmentFormat transfer.Format = "application/vnd.freefolio.document+json"

// CopyAsPlainText writes no rich clipboard flavors, so another editor cannot
// prefer a hidden formatted fragment over the explicitly requested plain text.
func (e *Editor) CopyAsPlainText() {
	r := e.Selection().Range
	if r.Start == r.End {
		return
	}
	fragment := e.Engine.Fragment()
	e.services.WriteClipboard(plainFragmentText(fragment))
}

func (e *Editor) copySelection(write func(string)) {
	r := e.Selection().Range
	if r.Start == r.End {
		return
	}
	text := strings.ReplaceAll(e.slice(r.Start, r.End), "\u2028", "\n")
	fragment := e.Engine.Fragment()
	if e.copyPlainText {
		write(plainFragmentText(fragment))
		return
	}
	fragment.ImportSource = ""
	data, err := fragment.Encode()
	if err != nil {
		write(text)
		return
	}
	text = e.clipboardPlainText(r, fragment, text)
	e.writeClipboard(fragment, data, text)
}

func (e *Editor) clipboardPlainText(r ui.TextInputRange, fragment *document.Document, slice string) string {
	if e.copyPlainText {
		return plainFragmentText(fragment)
	}
	a, z := e.LeafAt(r.Start), e.LeafAt(r.End)
	if literalBlock(a.Block.Kind) {
		return slice
	}
	// Copying inside a single table cell or inline code/keycap span puts the
	// literal characters on the plain-text pasteboard so passwords, identifiers,
	// and commands paste into chat apps, terminals, and login inputs without
	// Markdown backslash escapes or wrapper markup.
	if a.Block == z.Block && (a.Block.Kind == "cell" || inlineLiteralRuns(a.Block, r.Start-a.Start, r.End-a.Start)) {
		return slice
	}
	if tableID, cr, ok := e.cellRange(); ok {
		if table := e.blockByID(tableID); table != nil {
			return exportCellRangePlainText(table, cr)
		}
	}
	if !rich(fragment) {
		if a.Block == z.Block {
			return slice
		}
		return plainFragmentText(fragment)
	}
	return trimNewline(ExportMarkdown(fragment))
}

func inlineLiteralRuns(b *document.Block, from, to int) bool {
	runs := document.SliceRuns(b.Runs, max(0, from), max(0, to))
	if len(runs) == 0 {
		return false
	}
	for _, r := range runs {
		if !r.Style.Code && !r.Style.Kbd {
			return false
		}
	}
	return true
}

func plainFragmentText(doc *document.Document) string {
	var blocks func([]*document.Block) string
	blocks = func(list []*document.Block) string {
		var parts []string
		for _, b := range list {
			if b.Kind == "table" {
				parts = append(parts, exportCellRangePlainText(b, document.CellRange{Row0: 0, Row1: len(b.Children) - 1, Col0: 0, Col1: 1000000}))
				continue
			}
			text := b.Text()
			for _, token := range slices.Backward(inlineTokensInBlock(b, text)) {
				if token.image != "" {
					text = text[:token.start] + token.alt + text[token.end:]
				}
			}
			if text != "" {
				parts = append(parts, strings.ReplaceAll(text, "\u2028", "\n"))
			}
			if len(b.Children) > 0 {
				parts = append(parts, blocks(b.Children))
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return blocks(doc.Blocks)
}

func exportCellRangePlainText(table *document.Block, cr document.CellRange) string {
	covered := document.CoveredCells(table)
	var rows []string
	for ri := max(0, cr.Row0); ri <= min(cr.Row1, len(table.Children)-1); ri++ {
		row := table.Children[ri]
		var cols []string
		for ci := max(0, cr.Col0); ci <= min(cr.Col1, len(row.Children)-1); ci++ {
			cell := row.Children[ci]
			if covered[cell] {
				cols = append(cols, "")
				continue
			}
			cols = append(cols, strings.ReplaceAll(cell.Text(), "\u2028", "\n"))
		}
		rows = append(rows, strings.Join(cols, "\t"))
	}
	return strings.Join(rows, "\n")
}

// SelectedMarkdown is the selection as copying puts it on the clipboard as
// text: Markdown, or the literal text of a code-like block.
func (e *Editor) SelectedMarkdown() string {
	r := e.Selection().Range
	if r.Start == r.End {
		return ""
	}
	if literalBlock(e.LeafAt(r.Start).Block.Kind) {
		return e.slice(r.Start, r.End)
	}
	fragment := e.Engine.Fragment()
	fragment.ImportSource = ""
	return trimNewline(ExportMarkdown(fragment))
}

func trimNewline(s string) string { return strings.TrimSuffix(s, "\n") }

// writeClipboard offers a fragment, encoded as data, with its text,
// Markdown and HTML.
func (e *Editor) writeClipboard(fragment *document.Document, data, text string) {
	e.services.WriteClipboardData(transfer.New(transfer.NewItem(
		transfer.Bytes(fragmentFormat, []byte(data)),
		transfer.Bytes(transfer.Text, []byte(text)),
		transfer.Bytes(transfer.Markdown, []byte(ExportMarkdown(fragment))),
		transfer.Bytes(transfer.HTML, []byte(ExportHTML(fragment))),
	)))
}

func (e *Editor) pasteSelection(read func() string) {
	if e.ReadOnly {
		return
	}
	kind := e.Engine.LeafAt(e.Caret).Block.Kind
	inLiteral := kind == "code" || kind == "raw" || kind == "math"
	offered := e.services.ClipboardFormats()
	hasFormat := func(f transfer.Format) bool {
		return len(offered) == 0 || slices.Contains(offered, f)
	}
	readFormat := func(f transfer.Format) ([]byte, bool) {
		if !hasFormat(f) {
			return nil, false
		}
		b, err := e.services.ReadClipboardData(f).Read(f)
		return b, err == nil && len(b) > 0
	}

	if data, ok := readFormat(fragmentFormat); ok && len(data) < 16<<20 {
		if doc, err := document.Decode(string(data)); err == nil {
			if inLiteral {
				e.Buffer.ReplaceText(nil, doc.PlainText())
				return
			}
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	}
	// Files copied in Finder go in as dropped at the caret.
	if e.dropFiles != nil && hasFormat(transfer.FileList) {
		if files, err := e.services.ReadClipboardData(transfer.FileList).Files(); err == nil && len(files) > 0 {
			e.UnmarkText()
			e.dropFiles(files, -1)
			return
		}
	}

	// Read structured text formats before deciding whether a clipboard PNG is
	// an actual picture (screenshot, browser "Copy Image", chat image, Excel
	// chart) or a fallback bitmap snapshot attached alongside spreadsheet or
	// office content (Excel, WPS, Numbers, LibreOffice Calc, Word).
	var htmlStr string
	htmlSubstantive := false
	if data, ok := readFormat(transfer.HTML); ok && len(data) < 8<<20 {
		htmlStr = string(data)
		htmlSubstantive = htmlHasNonImageContent(htmlStr)
	}
	mdBytes, hasMD := readFormat(transfer.Markdown)
	if hasMD && len(mdBytes) >= 8<<20 {
		mdBytes, hasMD = nil, false
	}
	text := read()
	hasPNG := e.pasteImage != nil && hasFormat(transfer.PNG)
	if hasPNG && !htmlSubstantive && !hasMD && !isSpreadsheetPlainText(text) {
		if png, ok := readFormat(transfer.PNG); ok {
			e.UnmarkText()
			e.pasteImage(png)
			return
		}
	}
	if kind != "code" && kind != "raw" && kind != "cell" && !e.Engine.CurrentStyle().Code && !e.Engine.CurrentStyle().Kbd {
		if hasMD {
			text = string(mdBytes)
		}
	}
	// A complete display formula copied from a chat or Markdown document
	// is math even when the clipboard also offers a styled HTML code block.
	// A formula editor accepts the body alone; other literal contexts keep
	// the text, including its delimiters.
	if !inLiteral && kind != "cell" && !e.Engine.CurrentStyle().Code && !e.Engine.CurrentStyle().Kbd {
		if doc := pastedMath(text); doc != nil {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	} else if kind == "math" && !e.Engine.CurrentStyle().Code {
		if doc := pastedMath(text); doc != nil && len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "math" {
			e.ReplaceText(nil, doc.Blocks[0].Text())
			return
		}
	}
	// Rich text from a browser, spreadsheet or another editor keeps its
	// structure; HTML that holds only plain text pastes as the text. Inside a
	// code block, if plain text lost leading indentation, recover it from HTML.
	if htmlStr != "" {
		doc := ImportHTML(htmlStr)
		if !inLiteral {
			if singleCell, ok := unwrapSingleCellTable(doc); ok {
				e.UnmarkText()
				e.Engine.Paste(singleCell)
				e.sync()
				return
			}
			if rich(doc) {
				e.UnmarkText()
				e.Engine.Paste(doc)
				e.sync()
				return
			}
		} else if kind == "code" && strings.ContainsRune(text, '\n') && !hasIndentedLine(text) {
			if htmlText := doc.PlainText(); hasIndentedLine(htmlText) && sameTrimmedLines(text, htmlText) {
				if strings.HasSuffix(normalizeLineBreaks(text), "\n") && !strings.HasSuffix(htmlText, "\n") {
					text = htmlText + "\n"
				} else {
					text = htmlText
				}
			}
		}
	}
	if !literalBlock(kind) && kind != "cell" && !e.CurrentStyle().Code && !e.CurrentStyle().Kbd && len(text) < 8<<20 {
		// Rows copied from a spreadsheet, as tab-separated lines.
		if doc := tabTable(text); doc != nil {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
		if hasPNG {
			if doc := singleRowTabTable(text); doc != nil {
				e.UnmarkText()
				e.Engine.Paste(doc)
				e.sync()
				return
			}
		}
		style := e.Engine.CurrentStyle()
		if e.decodePastedURLs && style.Link == "" && e.Anchor == e.Caret {
			if label := pastedURLLabel(text); label != text {
				e.UnmarkText()
				doc := document.New()
				style.Link = text
				doc.Blocks[0].Runs[0] = document.Run{Text: label, Style: style}
				e.Engine.Paste(doc)
				e.sync()
				return
			}
		}
		doc := ImportMarkdown(text)
		if e.pasteEscape(text, doc, style) {
			return
		}
		if rich(doc) {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	}
	if kind == "cell" && len(text) < 8<<20 {
		doc := tabTable(text)
		if doc == nil {
			doc = singleRowTabTable(text)
		}
		if doc != nil {
			e.UnmarkText()
			e.Engine.Paste(doc)
			e.sync()
			return
		}
	}
	if kind == "code" {
		text = e.autoFormatCodePaste(text)
	}
	e.Buffer.ReplaceText(nil, text)
}

func isSpreadsheetPlainText(text string) bool {
	return tabTable(text) != nil || singleRowTabTable(text) != nil
}

// unwrapSingleCellTable turns a pasted 1x1 HTML table (such as a single cell
// copied from Excel) into a paragraph with that cell's runs so pasting a single
// value into prose or another cell does not insert a 1x1 table or stray newline.
func unwrapSingleCellTable(doc *document.Document) (*document.Document, bool) {
	if doc == nil || len(doc.Blocks) != 1 || doc.Blocks[0].Kind != "table" {
		return nil, false
	}
	t := doc.Blocks[0]
	if len(t.Children) != 1 || len(t.Children[0].Children) != 1 {
		return nil, false
	}
	cell := t.Children[0].Children[0]
	p := document.NewBlock("paragraph", "")
	if len(cell.Runs) > 0 {
		p.Runs = document.Compact(cell.Runs)
	}
	out := document.New()
	out.Blocks = []*document.Block{p}
	return out, true
}

// pastedMath only opts plain clipboard text into Markdown import when a
// complete display formula exists. Unfinished delimiters, currency and
// dollar signs in fenced code keep the ordinary paste behavior.
func pastedMath(source string) *document.Document {
	if len(source) > 8<<20 || !strings.Contains(source, "$$") && !strings.Contains(source, `\[`) {
		return nil
	}
	parsed := parser.Parse(source)
	found := false
	for i := 1; i < parsed.Block(0).Next; i++ {
		b := parsed.Block(i)
		if b.Kind == parser.MathBlock {
			if b.Open {
				return nil
			}
			found = true
		}
	}
	if !found {
		return nil
	}
	return ImportMarkdown(source)
}

// rich reports whether a document holds more than plain paragraphs of
// plain text, worth pasting as structure.
func rich(doc *document.Document) bool {
	for _, b := range doc.Blocks {
		// Alignment, indentation and hidden comments are structure too: a
		// centered paragraph pastes centered.
		if b.Kind != "paragraph" || b.Align != "" || b.Indent != 0 || len(b.Comments) > 0 {
			return true
		}
		for _, r := range b.Runs {
			st := r.Style
			st.NoMath = false
			if st != (document.Style{}) {
				return true
			}
		}
	}
	return false
}

func normalizeLineBreaks(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func hasIndentedLine(s string) bool {
	for _, line := range strings.Split(normalizeLineBreaks(s), "\n") {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && strings.TrimLeft(line, " \t") != "" {
			return true
		}
	}
	return false
}

func sameTrimmedLines(a, b string) bool {
	na := strings.TrimSuffix(normalizeLineBreaks(a), "\n")
	nb := strings.TrimSuffix(normalizeLineBreaks(b), "\n")
	al := strings.Split(na, "\n")
	bl := strings.Split(nb, "\n")
	if len(al) != len(bl) {
		return false
	}
	for i := range al {
		if strings.TrimLeft(al[i], " \t") != strings.TrimLeft(bl[i], " \t") {
			return false
		}
	}
	return true
}

// InsertMarkdown parses md and inserts the resulting blocks at the caret.
func (e *Editor) InsertMarkdown(md string) bool {
	if e == nil || e.ReadOnly || strings.TrimSpace(md) == "" {
		return false
	}
	e.UnmarkText()
	doc := ImportMarkdown(normalizeLineBreaks(md))
	if len(doc.Blocks) > 0 {
		e.Engine.Paste(doc)
		e.sync()
		return true
	}
	e.Buffer.ReplaceText(nil, md)
	e.sync()
	return true
}

var escapedURLRune = regexp.MustCompile(`(?i)%[c-f][0-9a-f](?:%[89ab][0-9a-f]){1,3}`)

func safeDecodedURLRune(r rune) bool {
	if !unicode.IsPrint(r) || r == utf8.RuneError {
		return false
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
		return false
	}
	switch r {
	case 0x034F, 0x115F, 0x1160, 0x2800, 0x3164, 0xFFA0, // invisible filler / blank glyphs
		0x2044, 0x2215, 0xFF0F, 0xFF20, 0xFF1F, 0xFF03: // URL separator homoglyphs (⁄ ∕ ／ ＠ ？ ＃)
		return false
	}
	if (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) {
		return false
	}
	return true
}

func pastedURLLabel(text string) string {
	if !strings.Contains(text, "%") || (!strings.HasPrefix(text, "https://") && !strings.HasPrefix(text, "http://")) {
		return text
	}
	if end, ok := scanMarkdownBareURL(text, 0); !ok || end != len(text) {
		return text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return text
	}
	// Never percent-decode the scheme/authority (hostname) to prevent visual host spoofing.
	schemeEnd := strings.Index(text, "://") + 3
	suffixRel := strings.IndexAny(text[schemeEnd:], "/?#")
	if suffixRel < 0 {
		return text
	}
	authority := text[:schemeEnd+suffixRel]
	if strings.Contains(authority, "%") {
		return text
	}
	suffix := text[schemeEnd+suffixRel:]
	decodedSuffix := escapedURLRune.ReplaceAllStringFunc(suffix, func(s string) string {
		decoded, err := url.PathUnescape(s)
		r, size := utf8.DecodeRuneInString(decoded)
		if err != nil || size != len(decoded) || !safeDecodedURLRune(r) {
			return s
		}
		return decoded
	})
	return authority + decodedSuffix
}
