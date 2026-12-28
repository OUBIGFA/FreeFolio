package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// inlineCalc holds the active inline calculation preview for the caret.
type inlineCalc struct {
	open          bool
	blockID       string
	exprStart     int       // UTF-16 offset where the expression begins
	exprEnd       int       // UTF-16 offset at the caret (including trailing '=' and spaces)
	expr          string    // raw expression text (without trailing '=')
	result        string    // formatted evaluation result
	hasEquals     bool      // true when the writer typed '=' or '＝' after the expression
	spaceAfterEq  bool      // true when whitespace already follows '='
	spaceBeforeEq bool      // true when whitespace precedes '='
	dismissedSig  string    // signature dismissed with Escape
	copiedAt      time.Time // timestamp of the last clipboard copy for brief check feedback
	copiedResult  string    // result value that was copied
}

// calcMatch describes a valid arithmetic expression found directly before the caret.
type calcMatch struct {
	startByte     int    // byte offset in before where the expression starts
	expr          string // expression slice (excluding trailing '=' and whitespace)
	result        string // formatted numeric result
	hasEquals     bool
	spaceBeforeEq bool
	spaceAfterEq  bool
}

const (
	calcMaxExprBytes = 256
	calcMaxDepth     = 48
)

// evalCalcBefore inspects the text before the caret in the current block and
// returns a calcMatch when a valid, unambiguous arithmetic expression ends
// right at the caret (optionally followed by '=' / '＝').
func evalCalcBefore(before string) (calcMatch, bool) {
	if before == "" {
		return calcMatch{}, false
	}

	var hasEquals, spaceBeforeEq, spaceAfterEq bool
	exprEnd := len(before)

	// Check for a trailing '=' or full-width '＝' (allowing trailing spaces after '=').
	trimmedRight := strings.TrimRightFunc(before, unicode.IsSpace)
	if trimmedRight != "" {
		lastR, lastN := utf8.DecodeLastRuneInString(trimmedRight)
		if lastR == '=' || lastR == '＝' {
			eqPos := len(trimmedRight) - lastN
			// Exclude comparison/assignment operators: ==, !=, <=, >=, :=
			if eqPos > 0 {
				prevR, _ := utf8.DecodeLastRuneInString(trimmedRight[:eqPos])
				if prevR == '=' || prevR == '＝' || prevR == '!' || prevR == '<' || prevR == '>' || prevR == ':' {
					return calcMatch{}, false
				}
			}
			hasEquals = true
			spaceAfterEq = len(trimmedRight) < len(before)
			beforeEq := trimmedRight[:eqPos]
			trimmedBeforeEq := strings.TrimRightFunc(beforeEq, unicode.IsSpace)
			spaceBeforeEq = len(trimmedBeforeEq) < len(beforeEq)
			exprEnd = len(trimmedBeforeEq)
		}
	}

	// Without '=', do not keep the pill open after trailing whitespace.
	if !hasEquals {
		lastR, _ := utf8.DecodeLastRuneInString(before)
		if unicode.IsSpace(lastR) {
			return calcMatch{}, false
		}
	}

	if exprEnd == 0 {
		return calcMatch{}, false
	}

	// Limit how far back we scan so long paragraphs stay O(1).
	scanStart := max(0, exprEnd-calcMaxExprBytes)
	for scanStart > 0 && !utf8.RuneStart(before[scanStart]) {
		scanStart++
	}

	// Walk backward to collect the maximal candidate slice containing characters
	// that can appear inside a math expression.
	candStart := exprEnd
	for i := exprEnd; i > scanStart; {
		r, n := utf8.DecodeLastRuneInString(before[:i])
		if !isCalcCandidateRune(r) {
			break
		}
		i -= n
		candStart = i
	}
	if candStart >= exprEnd {
		return calcMatch{}, false
	}

	segment := before[candStart:exprEnd]
	tokens, ok := lexCalc(segment)
	if !ok || len(tokens) == 0 {
		return calcMatch{}, false
	}

	// Try the longest valid suffix of tokens that parses cleanly and performs
	// at least one mathematical operation.
	for i := 0; i < len(tokens); i++ {
		if !canStartCalcExpr(tokens[i]) {
			continue
		}
		// Never slice off the tail of an incomplete parenthesized expression
		// (e.g. "(1+2") or a larger arithmetic chain (e.g. "10/0+2").
		if i > 0 && isCalcJoinerToken(tokens[i-1].kind) {
			continue
		}
		startByte := candStart + tokens[i].start
		if !validCalcLeftBoundary(before, startByte, tokens[i]) {
			continue
		}
		sub := tokens[i:]
		if !hasEquals && isStandalonePercentTokens(sub) {
			continue
		}
		val, ops, ok := parseCalcTokens(sub)
		if !ok || ops == 0 {
			continue
		}
		if math.IsNaN(val) || math.IsInf(val, 0) {
			continue
		}
		rawExpr := before[startByte:exprEnd]
		if !hasEquals && looksLikeDate(rawExpr) {
			return calcMatch{}, false
		}
		formatted, ok := formatCalcResult(val)
		if !ok {
			continue
		}
		return calcMatch{
			startByte:     startByte,
			expr:          rawExpr,
			result:        formatted,
			hasEquals:     hasEquals,
			spaceBeforeEq: spaceBeforeEq,
			spaceAfterEq:  spaceAfterEq,
		}, true
	}

	return calcMatch{}, false
}

func isCalcCandidateRune(r rune) bool {
	if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
		return true
	}
	switch r {
	case ' ', '\t', '.', ',', '+', '-', '*', '/', '^', '%', '!', '(', ')',
		'×', '÷', '·', '−', '√', 'π', 'Π',
		'（', '）', '＋', '－', '＊', '／':
		return true
	}
	return false
}

// validCalcLeftBoundary rejects expressions glued to the tail of an identifier,
// number, URL path, timestamp, or inline LaTeX delimiter.
func validCalcLeftBoundary(before string, startByte int, first calcToken) bool {
	if startByte <= 0 {
		return true
	}
	prev, n := utf8.DecodeLastRuneInString(before[:startByte])
	if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '.' || prev == '$' {
		// Allow CJK text directly before an expression (e.g. "共3*4" or "约12+8=").
		if !unicode.Is(unicode.Han, prev) && !unicode.Is(unicode.Hiragana, prev) && !unicode.Is(unicode.Katakana, prev) && !unicode.Is(unicode.Hangul, prev) {
			return false
		}
	}
	// Avoid evaluating the trailing segment of a time like "12:30-14".
	if prev == ':' && startByte-n > 0 {
		beforeColon, _ := utf8.DecodeLastRuneInString(before[:startByte-n])
		if unicode.IsDigit(beforeColon) {
			return false
		}
	}
	// Avoid evaluating the trailing segment of a URL path like "foo.com/1+2".
	if prev == '/' {
		return false
	}
	// If the expression begins with a unary sign glued to a closing paren or digit,
	// we would already have included the left side in a longer suffix; reject
	// stray fragments glued to punctuation like "a-1+2".
	if (first.kind == tokPlus || first.kind == tokMinus) && (prev == ')' || prev == ']' || prev == '}') {
		return false
	}
	return true
}

// looksLikeDate filters out ISO-style dates such as "2026-04-16", "2026/04/16",
// or "2026-04" when no trailing '=' was typed.
func looksLikeDate(expr string) bool {
	s := strings.TrimSpace(expr)
	for _, sep := range []string{"-", "/"} {
		parts := strings.Split(s, sep)
		if len(parts) != 2 && len(parts) != 3 {
			continue
		}
		allDigits := true
		vals := make([]int, len(parts))
		for i, p := range parts {
			if p == "" || len(p) > 4 {
				allDigits = false
				break
			}
			for _, r := range p {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if !allDigits {
				break
			}
			v, err := strconv.Atoi(p)
			if err != nil {
				allDigits = false
				break
			}
			vals[i] = v
		}
		if !allDigits {
			continue
		}
		// YYYY-MM-DD or YYYY/MM/DD
		if len(parts) == 3 && len(parts[0]) == 4 && vals[0] >= 1900 && vals[0] <= 2199 &&
			vals[1] >= 1 && vals[1] <= 12 && vals[2] >= 1 && vals[2] <= 31 {
			return true
		}
		// YYYY-MM (with 2-digit month like 2026-04)
		if len(parts) == 2 && len(parts[0]) == 4 && len(parts[1]) == 2 &&
			vals[0] >= 1900 && vals[0] <= 2199 && vals[1] >= 1 && vals[1] <= 12 {
			return true
		}
	}
	return false
}

// --- Lexer ---

type calcTokKind int

const (
	tokNumber calcTokKind = iota
	tokIdent
	tokPlus
	tokMinus
	tokMul
	tokDiv
	tokPow
	tokPercent
	tokBang
	tokSqrt
	tokLParen
	tokRParen
	tokComma
)

type calcToken struct {
	kind  calcTokKind
	num   float64
	text  string
	start int // byte offset in lexed segment
	end   int
}

func canStartCalcExpr(t calcToken) bool {
	switch t.kind {
	case tokNumber, tokIdent, tokLParen, tokSqrt, tokPlus, tokMinus:
		return true
	}
	return false
}

// canFollowModulo reports whether the token directly after '%' starts a modulo
// right-hand operand (e.g. "10 % 3", "10 % (1+2)") rather than continuing an
// outer expression after a postfix percentage (e.g. "50% + 10", "100% - 25%").
func canFollowModulo(t calcToken) bool {
	switch t.kind {
	case tokNumber, tokIdent, tokLParen, tokSqrt:
		return true
	}
	return false
}

func isStandalonePercentTokens(tokens []calcToken) bool {
	if len(tokens) == 2 && tokens[0].kind == tokNumber && tokens[1].kind == tokPercent {
		return true
	}
	if len(tokens) == 3 && (tokens[0].kind == tokPlus || tokens[0].kind == tokMinus) &&
		tokens[1].kind == tokNumber && tokens[2].kind == tokPercent {
		return true
	}
	return false
}

func isCalcFuncName(name string) bool {
	switch name {
	case "sqrt", "cbrt", "abs", "round", "floor", "ceil",
		"sin", "cos", "tan", "asin", "acos", "atan",
		"ln", "log", "log10", "log2", "exp", "pow", "max", "min":
		return true
	}
	return false
}

func isCalcJoinerToken(k calcTokKind) bool {
	switch k {
	case tokPlus, tokMinus, tokMul, tokDiv, tokPow, tokPercent, tokSqrt, tokLParen, tokComma:
		return true
	}
	return false
}

func lexCalc(src string) ([]calcToken, bool) {
	var out []calcToken
	var inFuncCall []bool
	i := 0
	for i < len(src) {
		r, n := utf8.DecodeRuneInString(src[i:])
		if unicode.IsSpace(r) {
			i += n
			continue
		}
		start := i
		switch {
		case r >= '0' && r <= '9' || (r == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9'):
			// Read integer/decimal with optional thousands separators (1,234) and
			// optional scientific exponent (1e5, 2.5e-3).
			hasDot := false
			var buf strings.Builder
			for i < len(src) {
				ch := src[i]
				if ch >= '0' && ch <= '9' {
					buf.WriteByte(ch)
					i++
					continue
				}
				if ch == '.' && !hasDot {
					hasDot = true
					buf.WriteByte(ch)
					i++
					continue
				}
				// Thousands separator: ',' followed by exactly 3 digits and not another digit,
				// except directly inside a function argument list such as max(1,234).
				inFuncArgs := len(inFuncCall) > 0 && inFuncCall[len(inFuncCall)-1]
				if !inFuncArgs && ch == ',' && !hasDot && buf.Len() > 0 && i+3 < len(src) &&
					src[i+1] >= '0' && src[i+1] <= '9' &&
					src[i+2] >= '0' && src[i+2] <= '9' &&
					src[i+3] >= '0' && src[i+3] <= '9' &&
					(i+4 >= len(src) || src[i+4] < '0' || src[i+4] > '9') {
					i++ // skip comma
					continue
				}
				break
			}
			// Optional scientific notation exponent (e.g. 1.5e-3).
			if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
				j := i + 1
				if j < len(src) && (src[j] == '+' || src[j] == '-') {
					j++
				}
				k := j
				for k < len(src) && src[k] >= '0' && src[k] <= '9' {
					k++
				}
				if k > j {
					buf.WriteString(src[i:k])
					i = k
				}
			}
			v, err := strconv.ParseFloat(buf.String(), 64)
			if err != nil {
				return nil, false
			}
			out = append(out, calcToken{kind: tokNumber, num: v, text: src[start:i], start: start, end: i})

		case r == 'π' || r == 'Π':
			i += n
			out = append(out, calcToken{kind: tokIdent, text: "pi", start: start, end: i})

		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			for i < len(src) {
				ch := src[i]
				if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
					i++
				} else {
					break
				}
			}
			out = append(out, calcToken{kind: tokIdent, text: strings.ToLower(src[start:i]), start: start, end: i})

		case r == '+' || r == '＋':
			i += n
			out = append(out, calcToken{kind: tokPlus, start: start, end: i})

		case r == '-' || r == '−' || r == '－':
			i += n
			out = append(out, calcToken{kind: tokMinus, start: start, end: i})

		case r == '*' || r == '＊':
			if r == '*' && i+1 < len(src) && src[i+1] == '*' {
				i += 2
				out = append(out, calcToken{kind: tokPow, start: start, end: i})
			} else {
				i += n
				out = append(out, calcToken{kind: tokMul, start: start, end: i})
			}

		case r == '×' || r == '·':
			i += n
			out = append(out, calcToken{kind: tokMul, start: start, end: i})

		case r == '/' || r == '÷' || r == '／':
			i += n
			out = append(out, calcToken{kind: tokDiv, start: start, end: i})

		case r == '^':
			i += n
			out = append(out, calcToken{kind: tokPow, start: start, end: i})

		case r == '%':
			i += n
			out = append(out, calcToken{kind: tokPercent, start: start, end: i})

		case r == '!':
			i += n
			out = append(out, calcToken{kind: tokBang, start: start, end: i})

		case r == '√':
			i += n
			out = append(out, calcToken{kind: tokSqrt, start: start, end: i})

		case r == '(' || r == '（':
			isFn := len(out) > 0 && out[len(out)-1].kind == tokIdent && isCalcFuncName(out[len(out)-1].text)
			inFuncCall = append(inFuncCall, isFn)
			i += n
			out = append(out, calcToken{kind: tokLParen, start: start, end: i})

		case r == ')' || r == '）':
			if len(inFuncCall) > 0 {
				inFuncCall = inFuncCall[:len(inFuncCall)-1]
			}
			i += n
			out = append(out, calcToken{kind: tokRParen, start: start, end: i})

		case r == ',':
			i += n
			out = append(out, calcToken{kind: tokComma, start: start, end: i})

		default:
			return nil, false
		}
	}
	return out, true
}

// --- Recursive-descent parser & evaluator ---

type calcParser struct {
	tokens []calcToken
	pos    int
	ops    int
	depth  int
	err    bool
}

func parseCalcTokens(tokens []calcToken) (val float64, ops int, ok bool) {
	p := calcParser{tokens: tokens}
	v := p.parseAddSub()
	if p.err || p.pos != len(p.tokens) {
		return 0, 0, false
	}
	return v, p.ops, true
}

func (p *calcParser) peek() (calcToken, bool) {
	if p.pos >= len(p.tokens) {
		return calcToken{}, false
	}
	return p.tokens[p.pos], true
}

func (p *calcParser) next() calcToken {
	t := p.tokens[p.pos]
	p.pos++
	return t
}

func (p *calcParser) parseAddSub() float64 {
	if p.err || p.depth > calcMaxDepth {
		p.err = true
		return 0
	}
	p.depth++
	defer func() { p.depth-- }()

	left := p.parseMulDiv()
	for !p.err {
		t, ok := p.peek()
		if !ok || (t.kind != tokPlus && t.kind != tokMinus) {
			break
		}
		p.next()
		right := p.parseMulDiv()
		p.ops++
		if t.kind == tokPlus {
			left += right
		} else {
			left -= right
		}
	}
	return left
}

func (p *calcParser) parseMulDiv() float64 {
	left := p.parseUnary()
	for !p.err {
		t, ok := p.peek()
		if !ok {
			break
		}
		switch t.kind {
		case tokMul:
			p.next()
			right := p.parseUnary()
			p.ops++
			left *= right
		case tokDiv:
			p.next()
			right := p.parseUnary()
			if right == 0 {
				p.err = true
				return 0
			}
			p.ops++
			left /= right
		case tokPercent:
			// Binary modulo when followed by an unsigned operand starter (e.g. "10 % 3").
			if p.pos+1 < len(p.tokens) && canFollowModulo(p.tokens[p.pos+1]) {
				p.next()
				right := p.parseUnary()
				if right == 0 {
					p.err = true
					return 0
				}
				p.ops++
				left = math.Mod(left, right)
				continue
			}
			return left
		case tokLParen, tokIdent, tokSqrt:
			// Implicit multiplication: 2(3+4), 2pi, 3sqrt(9), (1+2)(3+4).
			right := p.parseUnary()
			p.ops++
			left *= right
		default:
			return left
		}
	}
	return left
}

func (p *calcParser) parseUnary() float64 {
	if p.err || p.depth > calcMaxDepth {
		p.err = true
		return 0
	}
	p.depth++
	defer func() { p.depth-- }()

	t, ok := p.peek()
	if !ok {
		p.err = true
		return 0
	}
	switch t.kind {
	case tokPlus:
		p.next()
		return p.parseUnary()
	case tokMinus:
		p.next()
		return -p.parseUnary()
	case tokSqrt:
		p.next()
		v := p.parseUnary()
		if v < 0 {
			p.err = true
			return 0
		}
		p.ops++
		return math.Sqrt(v)
	}
	return p.parsePower()
}

func (p *calcParser) parsePower() float64 {
	base := p.parsePostfix()
	if p.err {
		return 0
	}
	if t, ok := p.peek(); ok && t.kind == tokPow {
		p.next()
		exp := p.parseUnary()
		res := math.Pow(base, exp)
		if math.IsNaN(res) || math.IsInf(res, 0) {
			p.err = true
			return 0
		}
		p.ops++
		return res
	}
	return base
}

func (p *calcParser) parsePostfix() float64 {
	val := p.parsePrimary()
	for !p.err {
		t, ok := p.peek()
		if !ok {
			break
		}
		switch t.kind {
		case tokPercent:
			// Suffix percentage when NOT followed by an unsigned operand (e.g. "200 * 15%", "50% + 10").
			if p.pos+1 < len(p.tokens) && canFollowModulo(p.tokens[p.pos+1]) {
				return val
			}
			p.next()
			p.ops++
			val *= 0.01
		case tokBang:
			p.next()
			if val < 0 || val > 170 || val != math.Trunc(val) {
				p.err = true
				return 0
			}
			p.ops++
			val = calcFactorial(int(val))
		default:
			return val
		}
	}
	return val
}

func (p *calcParser) parsePrimary() float64 {
	t, ok := p.peek()
	if !ok {
		p.err = true
		return 0
	}
	switch t.kind {
	case tokNumber:
		p.next()
		return t.num

	case tokLParen:
		p.next()
		v := p.parseAddSub()
		if closeTok, ok := p.peek(); !ok || closeTok.kind != tokRParen {
			p.err = true
			return 0
		}
		p.next()
		return v

	case tokIdent:
		p.next()
		// Function call: name(arg1, arg2, ...)
		if nextTok, ok := p.peek(); ok && nextTok.kind == tokLParen {
			p.next()
			var args []float64
			if closeTok, ok := p.peek(); ok && closeTok.kind == tokRParen {
				p.err = true
				return 0
			}
			for {
				args = append(args, p.parseAddSub())
				if p.err {
					return 0
				}
				sep, ok := p.peek()
				if !ok {
					p.err = true
					return 0
				}
				if sep.kind == tokComma {
					p.next()
					continue
				}
				if sep.kind == tokRParen {
					p.next()
					break
				}
				p.err = true
				return 0
			}
			res, ok := evalCalcFunc(t.text, args)
			if !ok {
				p.err = true
				return 0
			}
			p.ops++
			return res
		}
		// Known mathematical constants.
		switch t.text {
		case "pi":
			return math.Pi
		case "e":
			return math.E
		default:
			p.err = true
			return 0
		}

	default:
		p.err = true
		return 0
	}
}

func calcFactorial(n int) float64 {
	res := 1.0
	for i := 2; i <= n; i++ {
		res *= float64(i)
	}
	return res
}

func evalCalcFunc(name string, args []float64) (float64, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch name {
	case "sqrt":
		if len(args) != 1 || args[0] < 0 {
			return 0, false
		}
		return math.Sqrt(args[0]), true
	case "cbrt":
		if len(args) != 1 {
			return 0, false
		}
		return math.Cbrt(args[0]), true
	case "abs":
		if len(args) != 1 {
			return 0, false
		}
		return math.Abs(args[0]), true
	case "round":
		if len(args) != 1 {
			return 0, false
		}
		return math.Round(args[0]), true
	case "floor":
		if len(args) != 1 {
			return 0, false
		}
		return math.Floor(args[0]), true
	case "ceil":
		if len(args) != 1 {
			return 0, false
		}
		return math.Ceil(args[0]), true
	case "sin":
		if len(args) != 1 {
			return 0, false
		}
		return math.Sin(args[0]), true
	case "cos":
		if len(args) != 1 {
			return 0, false
		}
		return math.Cos(args[0]), true
	case "tan":
		if len(args) != 1 {
			return 0, false
		}
		return math.Tan(args[0]), true
	case "asin":
		if len(args) != 1 || args[0] < -1 || args[0] > 1 {
			return 0, false
		}
		return math.Asin(args[0]), true
	case "acos":
		if len(args) != 1 || args[0] < -1 || args[0] > 1 {
			return 0, false
		}
		return math.Acos(args[0]), true
	case "atan":
		if len(args) != 1 {
			return 0, false
		}
		return math.Atan(args[0]), true
	case "ln":
		if len(args) != 1 || args[0] <= 0 {
			return 0, false
		}
		return math.Log(args[0]), true
	case "log", "log10":
		if len(args) != 1 || args[0] <= 0 {
			return 0, false
		}
		return math.Log10(args[0]), true
	case "log2":
		if len(args) != 1 || args[0] <= 0 {
			return 0, false
		}
		return math.Log2(args[0]), true
	case "exp":
		if len(args) != 1 {
			return 0, false
		}
		return math.Exp(args[0]), true
	case "pow":
		if len(args) != 2 {
			return 0, false
		}
		return math.Pow(args[0], args[1]), true
	case "max":
		best := args[0]
		for _, a := range args[1:] {
			if a > best {
				best = a
			}
		}
		return best, true
	case "min":
		best := args[0]
		for _, a := range args[1:] {
			if a < best {
				best = a
			}
		}
		return best, true
	}
	return 0, false
}

// formatCalcResult formats a finite float cleanly, eliminating IEEE-754 noise
// like 0.1 + 0.2 = 0.30000000000000004.
func formatCalcResult(v float64) (string, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", false
	}
	if math.Abs(v) < 1e-12 {
		return "0", true
	}
	if math.Abs(v) < 1e15 && math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10), true
	}
	if math.Abs(v) >= 1e15 || math.Abs(v) < 1e-6 {
		return strconv.FormatFloat(v, 'g', 10, 64), true
	}
	out := strconv.FormatFloat(v, 'g', 12, 64)
	if !strings.ContainsAny(out, "eE") && strings.Contains(out, ".") {
		out = strings.TrimRight(out, "0")
		out = strings.TrimRight(out, ".")
	}
	return out, true
}

// --- Editor state, keyboard handling & Liquid Glass pill ---

// watchCalc refreshes the inline calculation preview for what precedes a
// collapsed caret.
func (e *Editor) watchCalc() {
	m := &e.calc
	m.open = false
	if !e.focused || e.Anchor != e.Caret || e.mark != nil || e.ReadOnly ||
		e.slashOpen || e.wiki.open || e.complete.open || e.inlineEditing != "" {
		return
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if k := leaf.Block.Kind; k == "code" || k == "raw" || k == "math" || e.Engine.CurrentStyle().Code || e.Engine.CurrentStyle().Kbd {
		return
	}
	text := leaf.Block.Text()
	before := text[:document.ByteOffset(text, e.Caret-leaf.Start)]
	match, ok := evalCalcBefore(before)
	if !ok {
		return
	}
	sig := leaf.Block.ID + ":" + before[match.startByte:]
	if sig == m.dismissedSig {
		return
	}
	m.open = true
	m.blockID = leaf.Block.ID
	m.exprStart = leaf.Start + document.Len(before[:match.startByte])
	m.exprEnd = e.Caret
	m.expr = match.expr
	m.result = match.result
	m.hasEquals = match.hasEquals
	m.spaceBeforeEq = match.spaceBeforeEq
	m.spaceAfterEq = match.spaceAfterEq
}

// acceptCalc commits the previewed calculation into the document. When replace
// is true, the entire expression (and optional '=') is replaced by the result;
// otherwise the result is appended cleanly after '='.
func (e *Editor) acceptCalc(replace bool) {
	m := &e.calc
	if !m.open {
		return
	}
	result := m.result
	start, end := m.exprStart, m.exprEnd
	hasEq, spBefore, spAfter := m.hasEquals, m.spaceBeforeEq, m.spaceAfterEq
	m.open = false
	m.dismissedSig = ""
	if replace {
		e.ReplaceText(&ui.TextInputRange{Start: start, End: end}, result)
		return
	}
	var insert string
	switch {
	case hasEq && spAfter:
		insert = result
	case hasEq && spBefore:
		insert = " " + result
	case hasEq:
		insert = result
	default:
		insert = " = " + result
	}
	e.ReplaceText(&ui.TextInputRange{Start: end, End: end}, insert)
}

func (e *Editor) calculation(c *ui.Context, surface ui.Element) {
	e.watchCalc()
	if !e.calc.open {
		return
	}
	caret, _, ok := e.BoundsForRange(e.Selection().Range)
	if !ok {
		return
	}
	bounds := e.surfaceBounds(surface)
	width, height := c.Size()
	x, y, _ := placeMenu(ui.Rect{X: bounds.X + caret.X, Y: bounds.Y + caret.Y, W: caret.W, H: caret.H}, 224, 36, 4, width, height)
	t := c.Theme()
	ui.Overlay(c, func() {
		ui.Row(c.Key("calculation")).Absolute().Left(x).Top(y).Width(224).Height(36).Padding(4, 8).Gap(8).AlignItems(ui.Center).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
			value := e.calc.result
			if ui.ButtonBase(c.Key("accept-calc")).Grow(1).MinWidth(0).KeepFocus().Label(value).Tooltip(i18n.T("插入结果 (Tab)")).Children(func() { ui.Text(c, value).FontSize(13).SingleLine().TextColor(t.Text) }).Clicked() {
				e.acceptCalc(false)
			}
			if markButton(c, e.page, "copy-calc", iconCopy, i18n.T("复制结果"), false).Clicked() {
				e.services.WriteClipboard(value)
			}
		})
	})
}
