package luadata

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type tokenKind uint16

const (
	tokEOF tokenKind = iota
	tokIdent
	tokInt
	tokFloat
	tokString

	// Keywords
	tokAnd
	tokBreak
	tokDo
	tokElse
	tokElseif
	tokEnd
	tokFalse
	tokFor
	tokFunction
	tokGoto
	tokIf
	tokIn
	tokLocal
	tokNil
	tokNot
	tokOr
	tokRepeat
	tokReturn
	tokThen
	tokTrue
	tokUntil
	tokWhile

	// Operators and punctuation
	tokPlus     // +
	tokMinus    // -
	tokStar     // *
	tokSlash    // /
	tokFloorDiv // //
	tokPercent  // %
	tokCaret    // ^
	tokHash     // #
	tokAmp      // &
	tokTilde    // ~
	tokPipe     // |
	tokShl      // <<
	tokShr      // >>
	tokEq       // ==
	tokNe       // ~=
	tokLe       // <=
	tokGe       // >=
	tokLt       // <
	tokGt       // >
	tokAssign   // =
	tokLParen   // (
	tokRParen   // )
	tokLBrace   // {
	tokRBrace   // }
	tokLBracket // [
	tokRBracket // ]
	tokDblColon // ::
	tokSemi     // ;
	tokColon    // :
	tokComma    // ,
	tokDot      // .
	tokConcat   // ..
	tokVararg   // ...
)

type token struct {
	kind tokenKind
	str  string
	iVal int64
	fVal float64
	line int
	col  int
}

func keywordKind(ident string) (tokenKind, bool) {
	switch ident {
	case "and":
		return tokAnd, true
	case "break":
		return tokBreak, true
	case "do":
		return tokDo, true
	case "else":
		return tokElse, true
	case "elseif":
		return tokElseif, true
	case "end":
		return tokEnd, true
	case "false":
		return tokFalse, true
	case "for":
		return tokFor, true
	case "function":
		return tokFunction, true
	case "goto":
		return tokGoto, true
	case "if":
		return tokIf, true
	case "in":
		return tokIn, true
	case "local":
		return tokLocal, true
	case "nil":
		return tokNil, true
	case "not":
		return tokNot, true
	case "or":
		return tokOr, true
	case "repeat":
		return tokRepeat, true
	case "return":
		return tokReturn, true
	case "then":
		return tokThen, true
	case "true":
		return tokTrue, true
	case "until":
		return tokUntil, true
	case "while":
		return tokWhile, true
	default:
		return 0, false
	}
}

type lexer struct {
	src  []byte
	pos  int
	line int
	col  int
	path string
}

func newLexer(src []byte, path string) *lexer {
	pos := 0
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		pos = 3
	}
	return &lexer{
		src:  src,
		pos:  pos,
		line: 1,
		col:  1,
		path: path,
	}
}

func (l *lexer) syntaxErr(line, col int, msg string) error {
	return &Error{
		Kind:        ErrSyntax,
		LogicalPath: l.path,
		Line:        line,
		Column:      col,
		Snippet:     extractSnippet(l.src, line),
		Msg:         msg,
	}
}

func (l *lexer) eof() bool {
	return l.pos >= len(l.src)
}

func (l *lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *lexer) peekAt(offset int) byte {
	idx := l.pos + offset
	if idx < 0 || idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *lexer) advance() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	b := l.src[l.pos]
	l.pos++
	if b == '\n' || b == '\r' {
		if l.pos < len(l.src) && ((b == '\r' && l.src[l.pos] == '\n') || (b == '\n' && l.src[l.pos] == '\r')) {
			l.pos++
		}
		l.line++
		l.col = 1
		return '\n'
	}
	l.col++
	return b
}

func isLuaSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	default:
		return -1
	}
}

func (l *lexer) skipLongBracketCount() (int, bool) {
	if l.peek() != '[' {
		return 0, false
	}
	eq := 0
	idx := l.pos + 1
	for idx < len(l.src) && l.src[idx] == '=' {
		eq++
		idx++
	}
	if idx < len(l.src) && l.src[idx] == '[' {
		l.pos = idx + 1
		l.col += eq + 2
		return eq, true
	}
	return 0, false
}

func (l *lexer) readLongString(eq int, startLine, startCol int, isComment bool) (string, error) {
	// Strip a single immediate leading newline.
	if l.peek() == '\n' || l.peek() == '\r' {
		l.advance()
	}
	var sb strings.Builder
	for !l.eof() {
		if l.peek() == ']' {
			match := true
			idx := l.pos + 1
			for k := 0; k < eq; k++ {
				if idx+k >= len(l.src) || l.src[idx+k] != '=' {
					match = false
					break
				}
			}
			if match && idx+eq < len(l.src) && l.src[idx+eq] == ']' {
				l.pos = idx + eq + 1
				l.col += eq + 2
				return sb.String(), nil
			}
		}
		b := l.advance()
		if !isComment {
			sb.WriteByte(b)
		}
	}
	if isComment {
		return "", l.syntaxErr(startLine, startCol, "unfinished long comment")
	}
	return "", l.syntaxErr(startLine, startCol, "unfinished long string")
}

func (l *lexer) readShortString(quote byte, startLine, startCol int) (string, error) {
	l.advance() // consume opening quote
	var sb strings.Builder
	for !l.eof() {
		b := l.peek()
		if b == quote {
			l.advance()
			return sb.String(), nil
		}
		if b == '\n' || b == '\r' {
			return "", l.syntaxErr(startLine, startCol, "unfinished string")
		}
		if b != '\\' {
			l.advance()
			sb.WriteByte(b)
			continue
		}
		escLine, escCol := l.line, l.col
		l.advance() // consume '\'
		if l.eof() {
			return "", l.syntaxErr(startLine, startCol, "unfinished string")
		}
		esc := l.peek()
		switch esc {
		case 'a':
			l.advance()
			sb.WriteByte('\a')
		case 'b':
			l.advance()
			sb.WriteByte('\b')
		case 'f':
			l.advance()
			sb.WriteByte('\f')
		case 'n':
			l.advance()
			sb.WriteByte('\n')
		case 'r':
			l.advance()
			sb.WriteByte('\r')
		case 't':
			l.advance()
			sb.WriteByte('\t')
		case 'v':
			l.advance()
			sb.WriteByte('\v')
		case '\\', '\'', '"':
			l.advance()
			sb.WriteByte(esc)
		case '\n', '\r':
			l.advance()
			sb.WriteByte('\n')
		case 'z':
			l.advance()
			for !l.eof() && isLuaSpace(l.peek()) {
				l.advance()
			}
		case 'x':
			l.advance()
			h1 := hexVal(l.peek())
			if h1 < 0 {
				return "", l.syntaxErr(escLine, escCol, "hexadecimal digit expected in \\x escape")
			}
			l.advance()
			h2 := hexVal(l.peek())
			if h2 < 0 {
				return "", l.syntaxErr(escLine, escCol, "hexadecimal digit expected in \\x escape")
			}
			l.advance()
			sb.WriteByte(byte((h1 << 4) | h2))
		case 'u':
			l.advance()
			if l.peek() != '{' {
				return "", l.syntaxErr(escLine, escCol, "missing '{' in \\u escape")
			}
			l.advance()
			if !isHexDigit(l.peek()) {
				return "", l.syntaxErr(escLine, escCol, "hexadecimal digit expected in \\u escape")
			}
			var cp uint64
			for !l.eof() && isHexDigit(l.peek()) {
				cp = (cp << 4) | uint64(hexVal(l.peek()))
				if cp > 0x10FFFF {
					return "", l.syntaxErr(escLine, escCol, "UTF-8 value too large")
				}
				l.advance()
			}
			if l.peek() != '}' {
				return "", l.syntaxErr(escLine, escCol, "missing '}' in \\u escape")
			}
			l.advance()
			var buf [utf8.UTFMax]byte
			n := utf8.EncodeRune(buf[:], rune(cp))
			sb.Write(buf[:n])
		default:
			if isDigit(esc) {
				val := 0
				for count := 0; count < 3 && !l.eof() && isDigit(l.peek()); count++ {
					val = val*10 + int(l.advance()-'0')
				}
				if val > 255 {
					return "", l.syntaxErr(escLine, escCol, "decimal escape too large")
				}
				sb.WriteByte(byte(val))
			} else {
				return "", l.syntaxErr(escLine, escCol, fmt.Sprintf("invalid escape sequence '\\%c'", esc))
			}
		}
	}
	return "", l.syntaxErr(startLine, startCol, "unfinished string")
}

func (l *lexer) readNumber(startLine, startCol int) (token, error) {
	startPos := l.pos
	isHex := false
	isFloat := false

	if l.peek() == '0' && (l.peekAt(1) == 'x' || l.peekAt(1) == 'X') {
		isHex = true
		l.advance()
		l.advance()
		hasDigits := false
		for !l.eof() && isHexDigit(l.peek()) {
			l.advance()
			hasDigits = true
		}
		if l.peek() == '.' && l.peekAt(1) != '.' {
			isFloat = true
			l.advance()
			for !l.eof() && isHexDigit(l.peek()) {
				l.advance()
				hasDigits = true
			}
		}
		if !hasDigits {
			return token{}, l.syntaxErr(startLine, startCol, "malformed number")
		}
		if l.peek() == 'p' || l.peek() == 'P' {
			isFloat = true
			l.advance()
			if l.peek() == '+' || l.peek() == '-' {
				l.advance()
			}
			if !isDigit(l.peek()) {
				return token{}, l.syntaxErr(startLine, startCol, "malformed number exponent")
			}
			for !l.eof() && isDigit(l.peek()) {
				l.advance()
			}
		}
	} else {
		for !l.eof() && isDigit(l.peek()) {
			l.advance()
		}
		if l.peek() == '.' && l.peekAt(1) != '.' {
			isFloat = true
			l.advance()
			for !l.eof() && isDigit(l.peek()) {
				l.advance()
			}
		}
		if l.peek() == 'e' || l.peek() == 'E' {
			isFloat = true
			l.advance()
			if l.peek() == '+' || l.peek() == '-' {
				l.advance()
			}
			if !isDigit(l.peek()) {
				return token{}, l.syntaxErr(startLine, startCol, "malformed number exponent")
			}
			for !l.eof() && isDigit(l.peek()) {
				l.advance()
			}
		}
	}

	// Trailing identifier characters immediately after a number are malformed in Lua.
	if !l.eof() && isIdentStart(l.peek()) {
		return token{}, l.syntaxErr(startLine, startCol, "malformed number")
	}

	raw := string(l.src[startPos:l.pos])
	if !isFloat {
		if isHex {
			u, err := strconv.ParseUint(raw[2:], 16, 64)
			if err == nil {
				return token{kind: tokInt, iVal: int64(u), line: startLine, col: startCol}, nil
			}
			// Hex literal >64 bits falls back to float64 if possible.
			f, ferr := strconv.ParseFloat(raw+"p0", 64)
			if ferr == nil || ferr == strconv.ErrRange {
				return token{kind: tokFloat, fVal: f, line: startLine, col: startCol}, nil
			}
			return token{}, l.syntaxErr(startLine, startCol, "malformed number")
		}
		i, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return token{kind: tokInt, iVal: i, line: startLine, col: startCol}, nil
		}
		// Decimal integer > MaxInt64 promotes to float64 per Lua 5.4.
		f, ferr := strconv.ParseFloat(raw, 64)
		if ferr != nil && !isRangeErr(ferr) {
			return token{}, l.syntaxErr(startLine, startCol, "malformed number")
		}
		return token{kind: tokFloat, fVal: f, line: startLine, col: startCol}, nil
	}

	parseSrc := raw
	if isHex && !strings.ContainsAny(raw, "pP") {
		parseSrc += "p0"
	}
	f, err := strconv.ParseFloat(parseSrc, 64)
	if err != nil && !isRangeErr(err) {
		return token{}, l.syntaxErr(startLine, startCol, "malformed number")
	}
	if math.IsNaN(f) {
		return token{}, l.syntaxErr(startLine, startCol, "malformed number")
	}
	return token{kind: tokFloat, fVal: f, line: startLine, col: startCol}, nil
}

func isRangeErr(err error) bool {
	if ne, ok := err.(*strconv.NumError); ok {
		return ne.Err == strconv.ErrRange
	}
	return false
}

func (l *lexer) nextToken() (token, error) {
	for !l.eof() {
		b := l.peek()
		if isLuaSpace(b) {
			l.advance()
			continue
		}
		if b == '-' && l.peekAt(1) == '-' {
			startLine, startCol := l.line, l.col
			l.advance()
			l.advance()
			if l.peek() == '[' {
				if eq, ok := l.skipLongBracketCount(); ok {
					if _, err := l.readLongString(eq, startLine, startCol, true); err != nil {
						return token{}, err
					}
					continue
				}
			}
			for !l.eof() && l.peek() != '\n' && l.peek() != '\r' {
				l.advance()
			}
			continue
		}

		startLine, startCol := l.line, l.col

		if isIdentStart(b) {
			start := l.pos
			for !l.eof() && isIdentPart(l.peek()) {
				l.advance()
			}
			ident := string(l.src[start:l.pos])
			if kw, ok := keywordKind(ident); ok {
				return token{kind: kw, str: ident, line: startLine, col: startCol}, nil
			}
			return token{kind: tokIdent, str: ident, line: startLine, col: startCol}, nil
		}

		if isDigit(b) || (b == '.' && isDigit(l.peekAt(1))) {
			return l.readNumber(startLine, startCol)
		}

		if b == '\'' || b == '"' {
			s, err := l.readShortString(b, startLine, startCol)
			if err != nil {
				return token{}, err
			}
			return token{kind: tokString, str: s, line: startLine, col: startCol}, nil
		}

		if b == '[' {
			if eq, ok := l.skipLongBracketCount(); ok {
				s, err := l.readLongString(eq, startLine, startCol, false)
				if err != nil {
					return token{}, err
				}
				return token{kind: tokString, str: s, line: startLine, col: startCol}, nil
			}
			if l.peekAt(1) == '=' {
				return token{}, l.syntaxErr(startLine, startCol, "invalid long string delimiter")
			}
			l.advance()
			return token{kind: tokLBracket, line: startLine, col: startCol}, nil
		}

		switch b {
		case '+':
			l.advance()
			return token{kind: tokPlus, line: startLine, col: startCol}, nil
		case '-':
			l.advance()
			return token{kind: tokMinus, line: startLine, col: startCol}, nil
		case '*':
			l.advance()
			return token{kind: tokStar, line: startLine, col: startCol}, nil
		case '/':
			l.advance()
			if l.peek() == '/' {
				l.advance()
				return token{kind: tokFloorDiv, line: startLine, col: startCol}, nil
			}
			return token{kind: tokSlash, line: startLine, col: startCol}, nil
		case '%':
			l.advance()
			return token{kind: tokPercent, line: startLine, col: startCol}, nil
		case '^':
			l.advance()
			return token{kind: tokCaret, line: startLine, col: startCol}, nil
		case '#':
			l.advance()
			return token{kind: tokHash, line: startLine, col: startCol}, nil
		case '&':
			l.advance()
			return token{kind: tokAmp, line: startLine, col: startCol}, nil
		case '|':
			l.advance()
			return token{kind: tokPipe, line: startLine, col: startCol}, nil
		case '~':
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return token{kind: tokNe, line: startLine, col: startCol}, nil
			}
			return token{kind: tokTilde, line: startLine, col: startCol}, nil
		case '<':
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return token{kind: tokLe, line: startLine, col: startCol}, nil
			}
			if l.peek() == '<' {
				l.advance()
				return token{kind: tokShl, line: startLine, col: startCol}, nil
			}
			return token{kind: tokLt, line: startLine, col: startCol}, nil
		case '>':
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return token{kind: tokGe, line: startLine, col: startCol}, nil
			}
			if l.peek() == '>' {
				l.advance()
				return token{kind: tokShr, line: startLine, col: startCol}, nil
			}
			return token{kind: tokGt, line: startLine, col: startCol}, nil
		case '=':
			l.advance()
			if l.peek() == '=' {
				l.advance()
				return token{kind: tokEq, line: startLine, col: startCol}, nil
			}
			return token{kind: tokAssign, line: startLine, col: startCol}, nil
		case '(':
			l.advance()
			return token{kind: tokLParen, line: startLine, col: startCol}, nil
		case ')':
			l.advance()
			return token{kind: tokRParen, line: startLine, col: startCol}, nil
		case '{':
			l.advance()
			return token{kind: tokLBrace, line: startLine, col: startCol}, nil
		case '}':
			l.advance()
			return token{kind: tokRBrace, line: startLine, col: startCol}, nil
		case ']':
			l.advance()
			return token{kind: tokRBracket, line: startLine, col: startCol}, nil
		case ';':
			l.advance()
			return token{kind: tokSemi, line: startLine, col: startCol}, nil
		case ':':
			l.advance()
			if l.peek() == ':' {
				l.advance()
				return token{kind: tokDblColon, line: startLine, col: startCol}, nil
			}
			return token{kind: tokColon, line: startLine, col: startCol}, nil
		case ',':
			l.advance()
			return token{kind: tokComma, line: startLine, col: startCol}, nil
		case '.':
			l.advance()
			if l.peek() == '.' {
				l.advance()
				if l.peek() == '.' {
					l.advance()
					return token{kind: tokVararg, line: startLine, col: startCol}, nil
				}
				return token{kind: tokConcat, line: startLine, col: startCol}, nil
			}
			return token{kind: tokDot, line: startLine, col: startCol}, nil
		default:
			return token{}, l.syntaxErr(startLine, startCol, fmt.Sprintf("unexpected symbol %q", b))
		}
	}
	return token{kind: tokEOF, line: l.line, col: l.col}, nil
}
