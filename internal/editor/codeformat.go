package editor

import (
	"bytes"
	"encoding/json"
	"go/format"
	"strings"
	"unicode"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

const maxAutoFormatCodeBytes = 512 << 10

type codeFormatKind uint8

const (
	fmtNone codeFormatKind = iota
	fmtGo
	fmtJSON
	fmtJSONC
	fmtHTML
	fmtXML
	fmtCSS
	fmtSQL
	fmtBrace2
	fmtBrace4
	fmtDedent
	fmtYAML
	fmtMarkdown
)

func codeFormatKindOf(language string) codeFormatKind {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "", "plain", "plaintext", "text", "txt", "mermaid", "excalidraw", "whiteboard":
		return fmtNone
	case "go", "golang":
		return fmtGo
	case "echarts", "json":
		return fmtJSON
	case "jsonc":
		return fmtJSONC
	case "html", "htm":
		return fmtHTML
	case "xml", "svg":
		return fmtXML
	case "css", "scss", "less":
		return fmtCSS
	case "sql":
		return fmtSQL
	case "javascript", "js", "jsx", "mjs", "cjs", "typescript", "ts", "tsx", "mts", "cts",
		"dart", "graphql", "gql", "protobuf", "proto", "terraform", "tf", "hcl":
		return fmtBrace2
	case "java", "c", "h", "cpp", "c++", "cc", "cxx", "hpp",
		"csharp", "cs", "c#", "rust", "rs", "swift", "kotlin", "kt", "php", "zig":
		return fmtBrace4
	case "yaml", "yml":
		return fmtYAML
	case "markdown", "md":
		return fmtMarkdown
	case "python", "py", "toml", "ruby", "rb", "lua", "bash", "sh", "zsh", "shell", "dockerfile", "docker":
		return fmtDedent
	default:
		return fmtDedent
	}
}

// CanFormatCodeLanguage reports whether language supports formatting.
func CanFormatCodeLanguage(language string) bool {
	return codeFormatKindOf(language) != fmtNone
}

// FormatCode formats src according to language using pure Go formatters.
// It returns (src, false) when formatting is unsupported, unnecessary, or fails.
func FormatCode(language, src string) (string, bool) {
	kind := codeFormatKindOf(language)
	if kind == fmtNone || src == "" || len(src) > maxAutoFormatCodeBytes || strings.TrimSpace(src) == "" {
		return src, false
	}
	norm := normalizeLineBreaks(src)
	var out string
	var ok bool
	switch kind {
	case fmtGo:
		out, ok = formatGoCode(norm)
	case fmtJSON:
		out, ok = formatJSONCode(norm)
	case fmtJSONC:
		out, ok = formatJSONCCode(norm)
	case fmtHTML:
		out, ok = formatMarkupCode(norm, true)
	case fmtXML:
		out, ok = formatMarkupCode(norm, false)
	case fmtCSS:
		out, ok = formatCSSCode(norm)
	case fmtSQL:
		out, ok = formatSQLCode(norm)
	case fmtBrace2:
		out, ok = formatBraceCode(norm, "  ")
	case fmtBrace4:
		out, ok = formatBraceCode(norm, "    ")
	case fmtYAML:
		out, ok = formatDedentCode(norm, true, false)
	case fmtMarkdown:
		out, ok = formatDedentCode(norm, false, true)
	case fmtDedent:
		out, ok = formatDedentCode(norm, false, false)
	}
	if !ok {
		return src, false
	}
	if !strings.HasSuffix(norm, "\n") {
		out = strings.TrimSuffix(out, "\n")
	}
	if out == norm && norm == src {
		return src, false
	}
	return out, out != src
}

func formatGoCode(norm string) (string, bool) {
	if b, err := format.Source([]byte(norm)); err == nil {
		return string(b), true
	}
	const pkgPrefix = "package p\n"
	if b, err := format.Source([]byte(pkgPrefix + norm)); err == nil {
		s := strings.TrimPrefix(string(b), pkgPrefix)
		s = strings.TrimPrefix(s, "\n")
		return s, true
	}
	const fnPrefix = "package p\n\nfunc _() {\n"
	const fnSuffix = "\n}\n"
	if b, err := format.Source([]byte(fnPrefix + norm + fnSuffix)); err == nil {
		s := string(b)
		start := strings.Index(s, "func _() {\n")
		end := strings.LastIndex(s, "\n}")
		if start >= 0 && end > start+len("func _() {\n") {
			body := s[start+len("func _() {\n") : end]
			lines := strings.Split(body, "\n")
			for i, ln := range lines {
				lines[i] = strings.TrimPrefix(ln, "\t")
			}
			return strings.Join(lines, "\n") + "\n", true
		}
		if start >= 0 && end == start+len("func _() {") {
			return "", true
		}
	}
	return "", false
}

func formatJSONCode(norm string) (string, bool) {
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" {
		return "", false
	}
	if json.Valid([]byte(trimmed)) {
		var buf bytes.Buffer
		if err := json.Indent(&buf, []byte(trimmed), "", "  "); err == nil {
			return buf.String(), true
		}
	}
	return formatJSONCCode(norm)
}

func formatJSONCCode(norm string) (string, bool) {
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return "", false
	}
	var out strings.Builder
	depth := 0
	inStr := false
	esc := false
	inLineComment := false
	inBlockComment := false
	needIndent := false
	pendingSpace := false

	writeIndent := func(d int) {
		for range max(0, d) {
			out.WriteString("  ")
		}
	}
	ensureNewlineIndent := func(d int) {
		s := strings.TrimRight(out.String(), " \t")
		out.Reset()
		out.WriteString(s)
		if out.Len() > 0 && s[len(s)-1] != '\n' {
			out.WriteByte('\n')
		}
		writeIndent(d)
		needIndent = false
		pendingSpace = false
	}

	n := len(trimmed)
	for i := 0; i < n; i++ {
		ch := trimmed[i]
		if inLineComment {
			out.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
				needIndent = true
			}
			continue
		}
		if inBlockComment {
			out.WriteByte(ch)
			if ch == '*' && i+1 < n && trimmed[i+1] == '/' {
				out.WriteByte('/')
				i++
				inBlockComment = false
				pendingSpace = true
			}
			continue
		}
		if inStr {
			out.WriteByte(ch)
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			if needIndent {
				ensureNewlineIndent(depth)
			} else if pendingSpace {
				out.WriteByte(' ')
				pendingSpace = false
			}
			inStr = true
			out.WriteByte(ch)
		case '/':
			if i+1 < n && trimmed[i+1] == '/' {
				if needIndent {
					ensureNewlineIndent(depth)
				} else if out.Len() > 0 {
					last := out.String()[out.Len()-1]
					if last != '\n' && last != ' ' && last != '\t' {
						out.WriteByte(' ')
					}
				}
				out.WriteString("//")
				i++
				inLineComment = true
				continue
			}
			if i+1 < n && trimmed[i+1] == '*' {
				if needIndent {
					ensureNewlineIndent(depth)
				} else if pendingSpace {
					out.WriteByte(' ')
					pendingSpace = false
				}
				out.WriteString("/*")
				i++
				inBlockComment = true
				continue
			}
			return "", false
		case '{', '[':
			if needIndent {
				ensureNewlineIndent(depth)
			} else if pendingSpace {
				out.WriteByte(' ')
				pendingSpace = false
			}
			closeCh := byte('}')
			if ch == '[' {
				closeCh = ']'
			}
			j := skipWSAndCommentsJSON(trimmed, i+1)
			if j < n && trimmed[j] == closeCh && j == i+1 {
				out.WriteByte(ch)
				out.WriteByte(closeCh)
				i = j
				continue
			}
			out.WriteByte(ch)
			depth++
			needIndent = true
		case '}', ']':
			depth--
			if depth < 0 {
				return "", false
			}
			ensureNewlineIndent(depth)
			out.WriteByte(ch)
		case ',':
			out.WriteByte(',')
			needIndent = true
		case ':':
			out.WriteByte(':')
			pendingSpace = true
		case ' ', '\t', '\r', '\n':
			if ch == '\n' && !needIndent {
				// Preserve intentional comment breaks or keep inline spacing compact.
			}
		default:
			if needIndent {
				ensureNewlineIndent(depth)
			} else if pendingSpace {
				out.WriteByte(' ')
				pendingSpace = false
			}
			out.WriteByte(ch)
		}
	}
	if inStr || inBlockComment || depth != 0 {
		return "", false
	}
	return strings.TrimRight(out.String(), " \t\n"), true
}

func skipWSAndCommentsJSON(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

var htmlVoidTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var htmlRawTags = map[string]bool{
	"script": true, "style": true, "pre": true, "textarea": true,
}

type markupTokenKind uint8

const (
	mkOpen markupTokenKind = iota
	mkClose
	mkSelfClose
	mkComment
	mkRaw
	mkText
)

type markupToken struct {
	kind    markupTokenKind
	tag     string
	raw     string
	rawBody string
	close   string
}

func formatMarkupCode(norm string, isHTML bool) (string, bool) {
	tokens, ok := tokenizeMarkup(norm, isHTML)
	if !ok || len(tokens) == 0 {
		return "", false
	}
	// Check if there are any tags at all.
	hasTag := false
	for _, tk := range tokens {
		if tk.kind != mkText {
			hasTag = true
			break
		}
	}
	if !hasTag {
		return "", false
	}

	var lines []string
	depth := 0
	indentStr := func(d int) string {
		return strings.Repeat("  ", max(0, d))
	}

	for i := 0; i < len(tokens); i++ {
		tk := tokens[i]
		switch tk.kind {
		case mkComment, mkSelfClose:
			lines = append(lines, indentStr(depth)+tk.raw)
		case mkRaw:
			body := strings.TrimSpace(tk.rawBody)
			if body == "" {
				lines = append(lines, indentStr(depth)+tk.raw+tk.close)
			} else if !strings.ContainsRune(body, '\n') && len(tk.raw)+len(body)+len(tk.close) <= 80 {
				lines = append(lines, indentStr(depth)+tk.raw+body+tk.close)
			} else {
				lines = append(lines, indentStr(depth)+tk.raw)
				dedented, _ := formatDedentCode(strings.Trim(tk.rawBody, "\r\n"), false, false)
				if dedented != "" {
					for _, ln := range strings.Split(dedented, "\n") {
						if ln == "" {
							lines = append(lines, "")
						} else {
							lines = append(lines, indentStr(depth+1)+ln)
						}
					}
				}
				lines = append(lines, indentStr(depth)+tk.close)
			}
		case mkOpen:
			// Keep short single-line leaf elements compact: <tag>text</tag>.
			if i+2 < len(tokens) && tokens[i+1].kind == mkText && tokens[i+2].kind == mkClose && tokens[i+2].tag == tk.tag {
				txt := tokens[i+1].raw
				if !strings.ContainsRune(txt, '\n') && len(tk.raw)+len(txt)+len(tokens[i+2].raw) <= 80 {
					lines = append(lines, indentStr(depth)+tk.raw+txt+tokens[i+2].raw)
					i += 2
					continue
				}
			}
			// Keep empty element compact: <tag></tag>.
			if i+1 < len(tokens) && tokens[i+1].kind == mkClose && tokens[i+1].tag == tk.tag {
				lines = append(lines, indentStr(depth)+tk.raw+tokens[i+1].raw)
				i++
				continue
			}
			lines = append(lines, indentStr(depth)+tk.raw)
			depth++
		case mkClose:
			depth--
			if depth < 0 {
				return "", false
			}
			lines = append(lines, indentStr(depth)+tk.raw)
		case mkText:
			for _, ln := range strings.Split(tk.raw, "\n") {
				t := strings.TrimSpace(ln)
				if t != "" {
					lines = append(lines, indentStr(depth)+t)
				}
			}
		}
	}
	if !isHTML && depth != 0 {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}

func tokenizeMarkup(s string, isHTML bool) ([]markupToken, bool) {
	var tokens []markupToken
	n := len(s)
	i := 0
	for i < n {
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			if txt := strings.TrimSpace(s[i:]); txt != "" {
				tokens = append(tokens, markupToken{kind: mkText, raw: txt})
			}
			break
		}
		if lt > 0 {
			if txt := strings.TrimSpace(s[i : i+lt]); txt != "" {
				tokens = append(tokens, markupToken{kind: mkText, raw: txt})
			}
			i += lt
		}
		switch {
		case strings.HasPrefix(s[i:], "<!--"):
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				return nil, false
			}
			raw := s[i : i+4+end+3]
			tokens = append(tokens, markupToken{kind: mkComment, raw: raw})
			i += len(raw)
		case strings.HasPrefix(s[i:], "<![CDATA["):
			end := strings.Index(s[i+9:], "]]>")
			if end < 0 {
				return nil, false
			}
			raw := s[i : i+9+end+3]
			tokens = append(tokens, markupToken{kind: mkComment, raw: raw})
			i += len(raw)
		case strings.HasPrefix(s[i:], "<?"):
			end := strings.Index(s[i+2:], "?>")
			if end < 0 {
				return nil, false
			}
			raw := s[i : i+2+end+2]
			tokens = append(tokens, markupToken{kind: mkSelfClose, raw: raw})
			i += len(raw)
		case strings.HasPrefix(s[i:], "<!"):
			end := findTagEnd(s, i+2)
			if end < 0 {
				return nil, false
			}
			raw := s[i : end+1]
			tokens = append(tokens, markupToken{kind: mkSelfClose, raw: raw})
			i = end + 1
		default:
			end := findTagEnd(s, i+1)
			if end < 0 {
				return nil, false
			}
			raw := s[i : end+1]
			inner := strings.TrimSpace(s[i+1 : end])
			if inner == "" {
				return nil, false
			}
			if strings.HasPrefix(inner, "/") {
				name := parseMarkupTagName(inner[1:])
				if name == "" {
					return nil, false
				}
				tokens = append(tokens, markupToken{kind: mkClose, tag: strings.ToLower(name), raw: raw})
				i = end + 1
				continue
			}
			selfClose := strings.HasSuffix(inner, "/")
			name := strings.ToLower(parseMarkupTagName(inner))
			if name == "" {
				return nil, false
			}
			if selfClose || (isHTML && htmlVoidTags[name]) {
				tokens = append(tokens, markupToken{kind: mkSelfClose, tag: name, raw: raw})
				i = end + 1
				continue
			}
			if isHTML && htmlRawTags[name] {
				closeTag := "</" + name + ">"
				lowerRest := strings.ToLower(s[end+1:])
				closeIdx := strings.Index(lowerRest, closeTag)
				if closeIdx >= 0 {
					body := s[end+1 : end+1+closeIdx]
					cRaw := s[end+1+closeIdx : end+1+closeIdx+len(closeTag)]
					tokens = append(tokens, markupToken{kind: mkRaw, tag: name, raw: raw, rawBody: body, close: cRaw})
					i = end + 1 + closeIdx + len(closeTag)
					continue
				}
			}
			tokens = append(tokens, markupToken{kind: mkOpen, tag: name, raw: raw})
			i = end + 1
		}
	}
	return tokens, true
}

func findTagEnd(s string, start int) int {
	var quote byte
	for i := start; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
		} else if ch == '>' {
			return i
		}
	}
	return -1
}

func parseMarkupTagName(s string) string {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '/' {
			break
		}
		i++
	}
	return s[:i]
}

func formatCSSCode(norm string) (string, bool) {
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" || !strings.ContainsRune(trimmed, '{') {
		return "", false
	}
	var out strings.Builder
	var cur strings.Builder
	depth := 0
	var quote byte
	esc := false
	inBlockComment := false
	inLineComment := false
	parenDepth := 0

	flushLine := func(d int, text string) {
		t := strings.TrimSpace(text)
		if t == "" {
			return
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat("  ", max(0, d)))
		out.WriteString(t)
	}

	n := len(trimmed)
	for i := 0; i < n; i++ {
		ch := trimmed[i]
		if inLineComment {
			cur.WriteByte(ch)
			if ch == '\n' {
				flushLine(depth, cur.String())
				cur.Reset()
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			cur.WriteByte(ch)
			if ch == '*' && i+1 < n && trimmed[i+1] == '/' {
				cur.WriteByte('/')
				i++
				inBlockComment = false
				flushLine(depth, cur.String())
				cur.Reset()
			}
			continue
		}
		if quote != 0 {
			cur.WriteByte(ch)
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
			cur.WriteByte(ch)
		case '/':
			if i+1 < n && trimmed[i+1] == '*' {
				if strings.TrimSpace(cur.String()) != "" {
					flushLine(depth, cur.String())
					cur.Reset()
				}
				cur.WriteString("/*")
				i++
				inBlockComment = true
				continue
			}
			if i+1 < n && trimmed[i+1] == '/' {
				if strings.TrimSpace(cur.String()) != "" {
					flushLine(depth, cur.String())
					cur.Reset()
				}
				cur.WriteString("//")
				i++
				inLineComment = true
				continue
			}
			cur.WriteByte(ch)
		case '(':
			parenDepth++
			cur.WriteByte(ch)
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
			cur.WriteByte(ch)
		case '{':
			header := strings.Join(strings.Fields(cur.String()), " ")
			cur.Reset()
			if depth == 0 && out.Len() > 0 {
				out.WriteByte('\n')
			}
			if header == "" {
				flushLine(depth, "{")
			} else {
				flushLine(depth, header+" {")
			}
			depth++
		case '}':
			if strings.TrimSpace(cur.String()) != "" {
				flushLine(depth, normalizeCSSDecl(cur.String()))
				cur.Reset()
			}
			depth--
			if depth < 0 {
				return "", false
			}
			flushLine(depth, "}")
		case ';':
			if parenDepth > 0 {
				cur.WriteByte(ch)
				continue
			}
			stmt := normalizeCSSDecl(cur.String() + ";")
			cur.Reset()
			flushLine(depth, stmt)
		case '\n', '\r', '\t', ' ':
			if cur.Len() > 0 {
				s := cur.String()
				if s[len(s)-1] != ' ' {
					cur.WriteByte(' ')
				}
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if quote != 0 || inBlockComment || depth != 0 {
		return "", false
	}
	if rest := strings.TrimSpace(cur.String()); rest != "" {
		flushLine(depth, rest)
	}
	return out.String(), true
}

func normalizeCSSDecl(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	colon := -1
	var quote byte
	paren := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '(' {
			paren++
		} else if ch == ')' && paren > 0 {
			paren--
		} else if ch == ':' && paren == 0 {
			// Skip pseudo-classes/elements like a:hover or ::before when no semicolon/value follows cleanly.
			colon = i
			break
		}
	}
	if colon <= 0 {
		return s
	}
	prop := strings.TrimSpace(s[:colon])
	val := strings.TrimSpace(s[colon+1:])
	if prop == "" || val == "" || strings.HasPrefix(val, ":") {
		return s
	}
	return prop + ": " + val
}

type sqlTokKind uint8

const (
	sqlWord sqlTokKind = iota
	sqlString
	sqlComment
	sqlSymbol
	sqlComma
	sqlSemi
	sqlLParen
	sqlRParen
)

type sqlTok struct {
	kind sqlTokKind
	val  string
	up   string
}

var sqlMajorClauses = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true,
	"HAVING": true, "LIMIT": true, "OFFSET": true, "INSERT": true, "VALUES": true,
	"UPDATE": true, "SET": true, "DELETE": true, "UNION": true, "WITH": true,
	"RETURNING": true,
}

var sqlJoinPrefixes = map[string]bool{
	"INNER": true, "LEFT": true, "RIGHT": true, "FULL": true, "CROSS": true, "OUTER": true,
}

func formatSQLCode(norm string) (string, bool) {
	toks, ok := tokenizeSQL(norm)
	if !ok || len(toks) == 0 {
		return "", false
	}
	// Require at least one recognized SQL keyword so non-SQL snippets aren't mangled.
	hasKeyword := false
	for _, tk := range toks {
		if tk.kind == sqlWord && (sqlMajorClauses[tk.up] || tk.up == "JOIN" || tk.up == "CREATE" || tk.up == "ALTER" || tk.up == "DROP") {
			hasKeyword = true
			break
		}
	}
	if !hasKeyword {
		return "", false
	}

	var out strings.Builder
	var line strings.Builder
	indent := 0
	paren := 0
	inSelectCols := false

	flush := func(ind int) {
		s := strings.TrimSpace(line.String())
		line.Reset()
		if s == "" {
			return
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat("  ", max(0, ind)))
		out.WriteString(s)
	}
	appendTok := func(s string) {
		if line.Len() > 0 {
			last := line.String()[line.Len()-1]
			if last != '(' && last != '.' && s != ")" && s != "," && s != ";" && s != "." {
				line.WriteByte(' ')
			}
		}
		line.WriteString(s)
	}

	for i := 0; i < len(toks); i++ {
		tk := toks[i]
		if tk.kind == sqlComment {
			if line.Len() > 0 {
				line.WriteByte(' ')
				line.WriteString(tk.val)
				flush(indent)
			} else {
				appendTok(tk.val)
				flush(indent)
			}
			continue
		}
		if tk.kind == sqlLParen {
			paren++
			appendTok("(")
			continue
		}
		if tk.kind == sqlRParen {
			if paren == 0 {
				return "", false
			}
			paren--
			appendTok(")")
			continue
		}
		if tk.kind == sqlSemi {
			appendTok(";")
			flush(0)
			indent = 0
			inSelectCols = false
			continue
		}
		if tk.kind == sqlComma {
			line.WriteByte(',')
			if paren == 0 && inSelectCols {
				flush(indent)
			}
			continue
		}

		if paren == 0 && tk.kind == sqlWord {
			// Compound clauses: GROUP BY, ORDER BY, INSERT INTO, DELETE FROM, UNION ALL, LEFT/INNER/... JOIN
			if (tk.up == "GROUP" || tk.up == "ORDER") && i+1 < len(toks) && toks[i+1].up == "BY" {
				flush(indent)
				indent = 0
				inSelectCols = false
				appendTok(tk.up + " BY")
				i++
				continue
			}
			if tk.up == "INSERT" && i+1 < len(toks) && toks[i+1].up == "INTO" {
				flush(0)
				indent = 0
				inSelectCols = false
				appendTok("INSERT INTO")
				i++
				continue
			}
			if tk.up == "DELETE" && i+1 < len(toks) && toks[i+1].up == "FROM" {
				flush(0)
				indent = 0
				inSelectCols = false
				appendTok("DELETE FROM")
				i++
				continue
			}
			if tk.up == "UNION" && i+1 < len(toks) && toks[i+1].up == "ALL" {
				flush(0)
				indent = 0
				inSelectCols = false
				appendTok("UNION ALL")
				i++
				continue
			}
			if sqlJoinPrefixes[tk.up] {
				if i+1 < len(toks) && toks[i+1].up == "JOIN" {
					flush(0)
					indent = 0
					inSelectCols = false
					appendTok(tk.up + " JOIN")
					i++
					continue
				}
				if i+2 < len(toks) && toks[i+1].up == "OUTER" && toks[i+2].up == "JOIN" {
					flush(0)
					indent = 0
					inSelectCols = false
					appendTok(tk.up + " OUTER JOIN")
					i += 2
					continue
				}
			}
			if tk.up == "JOIN" {
				flush(0)
				indent = 0
				inSelectCols = false
				appendTok("JOIN")
				continue
			}
			if sqlMajorClauses[tk.up] {
				flush(indent)
				indent = 0
				inSelectCols = tk.up == "SELECT"
				appendTok(tk.up)
				if tk.up == "SELECT" {
					// Check whether SELECT has multiple columns at paren == 0 before FROM/;/end.
					hasComma := false
					p := 0
					for j := i + 1; j < len(toks); j++ {
						nt := toks[j]
						if nt.kind == sqlLParen {
							p++
						} else if nt.kind == sqlRParen {
							if p == 0 {
								break
							}
							p--
						} else if p == 0 {
							if nt.kind == sqlComma {
								hasComma = true
								break
							}
							if nt.kind == sqlSemi || (nt.kind == sqlWord && sqlMajorClauses[nt.up]) {
								break
							}
						}
					}
					if hasComma {
						flush(0)
						indent = 1
					}
				}
				continue
			}
			if tk.up == "AND" || tk.up == "OR" || tk.up == "ON" {
				flush(indent)
				indent = 1
				inSelectCols = false
				appendTok(tk.up)
				continue
			}
			if tk.up == "AS" || tk.up == "DISTINCT" || tk.up == "IN" || tk.up == "NOT" || tk.up == "NULL" || tk.up == "IS" || tk.up == "DESC" || tk.up == "ASC" || tk.up == "BY" {
				appendTok(tk.up)
				continue
			}
		}

		appendTok(tk.val)
	}
	if paren != 0 {
		return "", false
	}
	flush(indent)
	return out.String(), true
}

func tokenizeSQL(s string) ([]sqlTok, bool) {
	var out []sqlTok
	n := len(s)
	i := 0
	for i < n {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if ch == '-' && i+1 < n && s[i+1] == '-' {
			j := i + 2
			for j < n && s[j] != '\n' {
				j++
			}
			out = append(out, sqlTok{kind: sqlComment, val: s[i:j]})
			i = j
			continue
		}
		if ch == '/' && i+1 < n && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return nil, false
			}
			raw := s[i : i+2+end+2]
			out = append(out, sqlTok{kind: sqlComment, val: raw})
			i += len(raw)
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			q := ch
			j := i + 1
			closed := false
			for j < n {
				if s[j] == '\\' && j+1 < n && q != '\'' {
					j += 2
					continue
				}
				if s[j] == q {
					if j+1 < n && s[j+1] == q {
						j += 2
						continue
					}
					j++
					closed = true
					break
				}
				j++
			}
			if !closed {
				return nil, false
			}
			out = append(out, sqlTok{kind: sqlString, val: s[i:j]})
			i = j
			continue
		}
		switch ch {
		case ',':
			out = append(out, sqlTok{kind: sqlComma, val: ","})
			i++
		case ';':
			out = append(out, sqlTok{kind: sqlSemi, val: ";"})
			i++
		case '(':
			out = append(out, sqlTok{kind: sqlLParen, val: "("})
			i++
		case ')':
			out = append(out, sqlTok{kind: sqlRParen, val: ")"})
			i++
		default:
			if isSQLWordStart(ch) {
				j := i + 1
				for j < n && isSQLWordPart(s[j]) {
					j++
				}
				word := s[i:j]
				out = append(out, sqlTok{kind: sqlWord, val: word, up: strings.ToUpper(word)})
				i = j
				continue
			}
			// Two-char comparison operators.
			if i+1 < n {
				two := s[i : i+2]
				if two == "<>" || two == "<=" || two == ">=" || two == "!=" || two == "||" {
					out = append(out, sqlTok{kind: sqlSymbol, val: two})
					i += 2
					continue
				}
			}
			out = append(out, sqlTok{kind: sqlSymbol, val: s[i : i+1]})
			i++
		}
	}
	return out, true
}

func isSQLWordStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isSQLWordPart(b byte) bool {
	return isSQLWordStart(b) || (b >= '0' && b <= '9') || b == '$'
}

func formatBraceCode(norm, indentUnit string) (string, bool) {
	work := norm
	if !strings.ContainsRune(work, '\n') && (strings.ContainsRune(work, '{') || strings.ContainsRune(work, ';')) {
		expanded, ok := expandCompactBraceLine(work)
		if !ok {
			return "", false
		}
		work = expanded
	}
	lines := strings.Split(work, "\n")
	if strings.ContainsRune(norm, '\n') && hasTabIndent(lines) {
		indentUnit = "\t"
	}
	out := make([]string, len(lines))
	depth := 0
	var quote byte
	inBlockComment := false

	for li, rawLine := range lines {
		trimmedRight := strings.TrimRight(rawLine, " \t")
		if inBlockComment {
			out[li] = trimmedRight
			_, depth, quote, inBlockComment = scanBraceLineState(trimmedRight, depth, quote, inBlockComment)
			continue
		}
		if quote != 0 {
			out[li] = rawLine
			_, depth, quote, inBlockComment = scanBraceLineState(rawLine, depth, quote, inBlockComment)
			continue
		}
		trimmed := strings.TrimSpace(trimmedRight)
		if trimmed == "" {
			out[li] = ""
			continue
		}
		leadClosers := leadingCloseBraces(trimmed)
		lineDepth := max(0, depth-leadClosers)
		if strings.HasPrefix(trimmed, "case ") || strings.HasPrefix(trimmed, "case\t") || strings.HasPrefix(trimmed, "default:") {
			lineDepth = max(0, lineDepth-1)
		}
		out[li] = strings.Repeat(indentUnit, lineDepth) + trimmed
		ok, nextDepth, nextQuote, nextBlock := scanBraceLineState(trimmed, depth, 0, false)
		if !ok {
			return "", false
		}
		depth, quote, inBlockComment = nextDepth, nextQuote, nextBlock
	}
	if quote != 0 || inBlockComment || depth != 0 {
		return "", false
	}
	return strings.Join(out, "\n"), true
}

func leadingCloseBraces(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '}', ']', ')':
			n++
		case ' ', '\t':
			continue
		default:
			return n
		}
	}
	return n
}

func hasTabIndent(lines []string) bool {
	for _, ln := range lines {
		if strings.HasPrefix(ln, "\t") {
			return true
		}
		if strings.HasPrefix(ln, " ") {
			return false
		}
	}
	return false
}

func expandCompactBraceLine(s string) (string, bool) {
	var out strings.Builder
	var quote byte
	esc := false
	inBlockComment := false
	paren := 0
	n := len(s)
	for i := 0; i < n; i++ {
		ch := s[i]
		if inBlockComment {
			out.WriteByte(ch)
			if ch == '*' && i+1 < n && s[i+1] == '/' {
				out.WriteByte('/')
				i++
				inBlockComment = false
			}
			continue
		}
		if quote != 0 {
			out.WriteByte(ch)
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
			out.WriteByte(ch)
		case '/':
			if i+1 < n && s[i+1] == '*' {
				out.WriteString("/*")
				i++
				inBlockComment = true
				continue
			}
			if i+1 < n && s[i+1] == '/' {
				out.WriteString(s[i:])
				return out.String(), true
			}
			out.WriteByte(ch)
		case '(':
			paren++
			out.WriteByte(ch)
		case ')':
			if paren > 0 {
				paren--
			}
			out.WriteByte(ch)
		case '{':
			j := i + 1
			for j < n && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < n && s[j] == '}' {
				out.WriteString("{}")
				i = j
				continue
			}
			cur := strings.TrimRight(out.String(), " \t")
			out.Reset()
			out.WriteString(cur)
			if len(cur) > 0 && cur[len(cur)-1] != ' ' && cur[len(cur)-1] != '\n' && cur[len(cur)-1] != '(' {
				out.WriteByte(' ')
			}
			out.WriteString("{\n")
		case '}':
			cur := strings.TrimRight(out.String(), " \t")
			out.Reset()
			out.WriteString(cur)
			if len(cur) > 0 && cur[len(cur)-1] != '\n' {
				out.WriteByte('\n')
			}
			out.WriteByte('}')
			// Keep "} else" or "});" together without splitting prematurely.
			j := i + 1
			for j < n && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < n && s[j] != ';' && s[j] != ')' && s[j] != ',' && s[j] != '}' && !strings.HasPrefix(s[j:], "else") && !strings.HasPrefix(s[j:], "catch") && !strings.HasPrefix(s[j:], "finally") && !strings.HasPrefix(s[j:], "while") {
				out.WriteByte('\n')
			} else if j < n && (strings.HasPrefix(s[j:], "else") || strings.HasPrefix(s[j:], "catch") || strings.HasPrefix(s[j:], "finally") || strings.HasPrefix(s[j:], "while")) {
				out.WriteByte(' ')
				i = j - 1
			}
		case ';':
			out.WriteByte(';')
			if paren == 0 {
				j := i + 1
				for j < n && (s[j] == ' ' || s[j] == '\t') {
					j++
				}
				if j < n && s[j] != '}' {
					out.WriteByte('\n')
					i = j - 1
				}
			}
		default:
			out.WriteByte(ch)
		}
	}
	if quote != 0 || inBlockComment {
		return "", false
	}
	return out.String(), true
}

func scanBraceLineState(s string, depth int, quote byte, inBlockComment bool) (bool, int, byte, bool) {
	esc := false
	n := len(s)
	for i := 0; i < n; i++ {
		ch := s[i]
		if inBlockComment {
			if ch == '*' && i+1 < n && s[i+1] == '/' {
				i++
				inBlockComment = false
			}
			continue
		}
		if quote != 0 {
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '/' && i+1 < n {
			if s[i+1] == '/' {
				break
			}
			if s[i+1] == '*' {
				i++
				inBlockComment = true
				continue
			}
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
			if depth < 0 {
				return false, depth, quote, inBlockComment
			}
		}
	}
	// Single-line quotes (except backtick template literals) cannot remain open cleanly across lines in this heuristic.
	if quote != 0 && quote != '`' {
		return false, depth, quote, inBlockComment
	}
	return true, depth, quote, inBlockComment
}

func formatDedentCode(norm string, tabsToTwoSpaces, preserveMarkdownHardBreak bool) (string, bool) {
	lines := strings.Split(norm, "\n")
	if tabsToTwoSpaces {
		for i, ln := range lines {
			lines[i] = expandLeadingTabs(ln, "  ")
		}
	}
	minIndent := -1
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		w := 0
		for w < len(ln) && (ln[w] == ' ' || ln[w] == '\t') {
			w++
		}
		if minIndent < 0 || w < minIndent {
			minIndent = w
		}
	}
	if minIndent > 0 {
		for i, ln := range lines {
			if strings.TrimSpace(ln) == "" {
				lines[i] = ""
				continue
			}
			if len(ln) >= minIndent {
				lines[i] = ln[minIndent:]
			}
		}
	}
	for i, ln := range lines {
		if preserveMarkdownHardBreak && strings.HasSuffix(ln, "  ") && strings.TrimSpace(ln) != "" {
			lines[i] = strings.TrimRight(ln, " \t") + "  "
		} else {
			lines[i] = strings.TrimRight(ln, " \t")
		}
	}
	return strings.Join(lines, "\n"), true
}

func expandLeadingTabs(s, rep string) string {
	i := 0
	var b strings.Builder
	for i < len(s) && (s[i] == '\t' || s[i] == ' ') {
		if s[i] == '\t' {
			b.WriteString(rep)
		} else {
			b.WriteByte(' ')
		}
		i++
	}
	return b.String() + s[i:]
}

func isStructuredSingleLinePaste(language, text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.ContainsRune(trimmed, '\n') {
		return false
	}
	switch codeFormatKindOf(language) {
	case fmtJSON, fmtJSONC:
		return (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
			(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"))
	case fmtHTML, fmtXML:
		return strings.Count(trimmed, "<") >= 2 && strings.ContainsRune(trimmed, '>')
	case fmtCSS:
		return strings.ContainsRune(trimmed, '{') && strings.ContainsRune(trimmed, '}') &&
			(strings.ContainsRune(trimmed, ':') || strings.ContainsRune(trimmed, ';'))
	case fmtSQL:
		toks, ok := tokenizeSQL(trimmed)
		if !ok {
			return false
		}
		clauses := 0
		for _, tk := range toks {
			if tk.kind == sqlWord && (sqlMajorClauses[tk.up] || tk.up == "JOIN") {
				clauses++
			}
		}
		return clauses >= 2
	case fmtGo, fmtBrace2, fmtBrace4:
		return strings.ContainsRune(trimmed, '{') && strings.ContainsRune(trimmed, '}') &&
			(strings.ContainsRune(trimmed, ';') || strings.Contains(trimmed, "func ") ||
				strings.Contains(trimmed, "function ") || strings.Contains(trimmed, "=>") ||
				strings.Contains(trimmed, "class ") || strings.Contains(trimmed, "struct ") ||
				strings.Contains(trimmed, "if ") || strings.Contains(trimmed, "for ") ||
				strings.Contains(trimmed, "return "))
	default:
		return false
	}
}

func caretAllowsStructuredPaste(leaf document.Leaf, selRangeStart, selRangeEnd int) (allow bool, lineIndent string) {
	if leaf.Start == leaf.End || (selRangeStart == leaf.Start && selRangeEnd == leaf.End) {
		return true, ""
	}
	text := leaf.Block.Text()
	startByte := document.ByteOffset(text, max(0, selRangeStart-leaf.Start))
	endByte := document.ByteOffset(text, max(0, min(leaf.End, selRangeEnd)-leaf.Start))
	lineStart := strings.LastIndexByte(text[:startByte], '\n') + 1
	beforeOnLine := text[lineStart:startByte]
	for _, r := range beforeOnLine {
		if !unicode.IsSpace(r) {
			return false, ""
		}
	}
	afterEnd := text[endByte:]
	nextNL := strings.IndexByte(afterEnd, '\n')
	restOnLine := afterEnd
	if nextNL >= 0 {
		restOnLine = afterEnd[:nextNL]
	}
	if strings.TrimSpace(restOnLine) != "" {
		return false, ""
	}
	return true, beforeOnLine
}

func (e *Editor) autoFormatCodePaste(text string) string {
	if e.noCodeAutoFormat || text == "" || len(text) > maxAutoFormatCodeBytes {
		return text
	}
	sel := e.Selection().Range
	a := e.Engine.LeafAt(sel.Start)
	z := e.Engine.LeafAt(sel.End)
	if a.Block == nil || z.Block == nil || a.Block.ID != z.Block.ID || !isNormalCodeBlock(a.Block) {
		return text
	}
	if !CanFormatCodeLanguage(a.Block.Language) {
		return text
	}
	norm := normalizeLineBreaks(text)
	replacesWhole := (a.Start == a.End) || (sel.Start == a.Start && sel.End == a.End)
	isMultiLine := strings.ContainsRune(norm, '\n')
	lineIndent := ""
	if !replacesWhole {
		allow, indent := caretAllowsStructuredPaste(a, sel.Start, sel.End)
		lineIndent = indent
		if !isMultiLine {
			if !allow || !isStructuredSingleLinePaste(a.Block.Language, text) {
				return text
			}
		} else {
			// When pasting multi-line code mid-line right after non-whitespace characters, skip auto-format.
			blockText := a.Block.Text()
			startByte := document.ByteOffset(blockText, max(0, sel.Start-a.Start))
			lineStart := strings.LastIndexByte(blockText[:startByte], '\n') + 1
			if strings.TrimSpace(blockText[lineStart:startByte]) != "" {
				return text
			}
		}
	} else if !isMultiLine && !isStructuredSingleLinePaste(a.Block.Language, text) {
		return text
	}

	formatted, ok := FormatCode(a.Block.Language, text)
	if !ok {
		return text
	}
	if replacesWhole {
		return strings.TrimSuffix(formatted, "\n")
	}
	trailingNL := strings.HasSuffix(norm, "\n")
	formatted = strings.TrimSuffix(formatted, "\n")
	if lineIndent != "" && strings.ContainsRune(formatted, '\n') {
		lines := strings.Split(formatted, "\n")
		for i := 1; i < len(lines); i++ {
			if lines[i] != "" {
				lines[i] = lineIndent + lines[i]
			}
		}
		formatted = strings.Join(lines, "\n")
	}
	if trailingNL {
		formatted += "\n"
	}
	return formatted
}

// FormatCodeBlock formats the entire normal code block identified by id in a single undoable step.
func (e *Editor) FormatCodeBlock(id string) bool {
	if e.ReadOnly || id == "" {
		return false
	}
	b := e.blockByID(id)
	if !isNormalCodeBlock(b) || !CanFormatCodeLanguage(b.Language) {
		return false
	}
	orig := b.Text()
	formatted, ok := FormatCode(b.Language, orig)
	if !ok || formatted == orig {
		return false
	}
	for _, leaf := range e.Doc.Leaves() {
		if leaf.Block.ID == id {
			e.UnmarkText()
			e.Engine.Replace(leaf.Start, leaf.End, formatted)
			e.sync()

			return true
		}
	}
	return false
}

func isNormalCodeBlock(b *document.Block) bool {
	return b != nil && b.Kind == "code" && !isMermaidBlock(b) && !isWhiteboardBlock(b)
}
