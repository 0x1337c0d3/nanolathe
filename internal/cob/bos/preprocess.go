package bos

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

const (
	maxIncludeDepth    = 32
	maxIncludeCount    = 4096
	maxMacroExpansions = 250000
	maxExpandedTokens  = 1 << 20
	maxMacroDepth      = 512
	maxIfExprDepth     = 256
)

type ppTokKind uint8

const (
	ppTokIdent ppTokKind = iota
	ppTokNumber
	ppTokString
	ppTokPunct
	ppTokEOF
)

type ppToken struct {
	kind     ppTokKind
	text     string
	file     string
	provider string
	line     int
	col      int
	rawLine  string
	spacePre bool // whitespace preceded this token on the same line
}

type ppMacro struct {
	name   string
	isFunc bool
	params []string
	body   []ppToken
}

type ppIfFrame struct {
	parentActive bool
	active       bool
	seenTrue     bool
	seenElse     bool
	line         int
	col          int
	rawLine      string
	file         string
}

type ppState struct {
	fs         vfs.FSOps
	rootFile   string
	macros     map[string]ppMacro // indexed only; NEVER range over this map
	deps       []string
	out        []ppToken
	includes   int
	expansions int
	tokens     int
}

var hyphenatedKeywords = []string{
	"static-var",
	"x-axis",
	"y-axis",
	"z-axis",
	"wait-for-turn",
	"wait-for-move",
	"stop-spin",
	"dont-cache",
	"dont-shade",
	"dont-shadow",
	"emit-sfx",
	"call-script",
	"start-script",
	"set-signal-mask",
	"attach-unit",
	"drop-unit",
	"move-now",
	"turn-now",
	"get-unit-value",
	"set-unit-value",
	"play-sound",
	"mission-command",
}

func isHyphenatedKeyword(s string) bool {
	low := strings.ToLower(s)
	for _, kw := range hyphenatedKeywords {
		if low == kw {
			return true
		}
	}
	return false
}

func preprocess(src []byte, logicalPath string, fs vfs.FSOps) ([]ppToken, []string, error) {
	if logicalPath == "" {
		logicalPath = "<memory>.bos"
	}
	prov := providerForPath(fs, logicalPath)
	st := &ppState{
		fs:       fs,
		rootFile: logicalPath,
		macros:   make(map[string]ppMacro),
	}
	if err := st.processFile(string(src), logicalPath, prov, 0); err != nil {
		return nil, nil, err
	}
	sort.Strings(st.deps)
	st.out = append(st.out, ppToken{
		kind:     ppTokEOF,
		file:     logicalPath,
		provider: prov,
		line:     1,
		col:      1,
	})
	return st.out, st.deps, nil
}

func (st *ppState) accountTokens(n int, file, provider string, line, col int, rawLine string) error {
	if n <= 0 {
		return nil
	}
	if n > maxExpandedTokens-st.tokens {
		st.tokens = maxExpandedTokens + 1
		return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("preprocessed token count exceeds limit %d", maxExpandedTokens))
	}
	st.tokens += n
	return nil
}

func (st *ppState) recordMacroExpansion(file, provider string, line, col int, rawLine string) error {
	st.expansions++
	if st.expansions > maxMacroExpansions {
		return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("macro expansion count exceeds limit %d", maxMacroExpansions))
	}
	return nil
}

func (st *ppState) addDep(logical string) {
	for _, existing := range st.deps {
		if existing == logical {
			return
		}
	}
	st.deps = append(st.deps, logical)
}

func (st *ppState) makeErr(file, provider string, line, col int, snippet, msg string) *Error {
	var provs []string
	if provider != "" {
		provs = append(provs, provider)
	}
	for _, p := range lookupProviders(st.fs, file) {
		found := false
		for _, existing := range provs {
			if existing == p {
				found = true
				break
			}
		}
		if !found {
			provs = append(provs, p)
		}
	}
	return &Error{
		LogicalPath: file,
		Providers:   provs,
		Line:        line,
		Column:      col,
		Snippet:     snippet,
		Message:     msg,
	}
}

type logicalLine struct {
	text    string
	lineNum int
	rawLine string
}

// splitLogicalLines normalizes line endings, strips comments (preserving line
// numbers), and joins `\` line continuations.
func (st *ppState) splitLogicalLines(src, file, provider string) ([]logicalLine, error) {
	// Normalize \r\n and \r -> \n.
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	rawLines := strings.Split(norm, "\n")

	getRawLine := func(ln int) string {
		if ln >= 1 && ln <= len(rawLines) {
			return rawLines[ln-1]
		}
		return ""
	}

	var lines []logicalLine
	var cur strings.Builder
	curStartLine := 1
	inBlockComment := false
	commentStartLine := 0
	commentStartCol := 0

	i := 0
	line := 1
	col := 1
	n := len(norm)

	flushLine := func() {
		s := cur.String()
		lines = append(lines, logicalLine{
			text:    s,
			lineNum: curStartLine,
			rawLine: getRawLine(curStartLine),
		})
		cur.Reset()
	}

	for i < n {
		ch := norm[i]
		if inBlockComment {
			if ch == '*' && i+1 < n && norm[i+1] == '/' {
				inBlockComment = false
				cur.WriteByte(' ')
				i += 2
				col += 2
				continue
			}
			if ch == '\n' {
				line++
				col = 1
			} else {
				col++
			}
			i++
			continue
		}

		// Line continuation: backslash immediately followed by newline.
		if ch == '\\' && i+1 < n && norm[i+1] == '\n' {
			i += 2
			line++
			col = 1
			continue
		}

		if ch == '\n' {
			flushLine()
			i++
			line++
			col = 1
			curStartLine = line
			continue
		}

		// String literal: preserve contents literally (do not strip // or /* inside strings).
		if ch == '"' {
			cur.WriteByte(ch)
			i++
			col++
			for i < n && norm[i] != '\n' {
				if norm[i] == '\\' && i+1 < n && norm[i+1] != '\n' {
					cur.WriteByte(norm[i])
					cur.WriteByte(norm[i+1])
					i += 2
					col += 2
					continue
				}
				cur.WriteByte(norm[i])
				if norm[i] == '"' {
					i++
					col++
					break
				}
				i++
				col++
			}
			continue
		}

		// Line comment //
		if ch == '/' && i+1 < n && norm[i+1] == '/' {
			for i < n && norm[i] != '\n' {
				i++
				col++
			}
			continue
		}

		// Block comment /*
		if ch == '/' && i+1 < n && norm[i+1] == '*' {
			inBlockComment = true
			commentStartLine = line
			commentStartCol = col
			i += 2
			col += 2
			continue
		}

		cur.WriteByte(ch)
		i++
		col++
	}
	if inBlockComment {
		return nil, st.makeErr(file, provider, commentStartLine, commentStartCol, getRawLine(commentStartLine), "unterminated block comment")
	}
	if cur.Len() > 0 {
		flushLine()
	}
	return lines, nil
}

func (st *ppState) processFile(src, file, provider string, depth int) error {
	if depth > maxIncludeDepth {
		return st.makeErr(file, provider, 1, 1, "", fmt.Sprintf("include depth exceeds limit %d", maxIncludeDepth))
	}
	lines, err := st.splitLogicalLines(src, file, provider)
	if err != nil {
		return err
	}

	var ifStack []ppIfFrame
	isActive := func() bool {
		if len(ifStack) == 0 {
			return true
		}
		return ifStack[len(ifStack)-1].active
	}

	// Accumulate non-directive tokens per file so multi-line macro calls expand cleanly.
	var pendingNonDir []ppToken
	flushNonDir := func() error {
		if len(pendingNonDir) == 0 {
			return nil
		}
		firstTok := pendingNonDir[0]
		expanded, err := st.expandTokens(pendingNonDir, nil, 0)
		pendingNonDir = nil
		if err != nil {
			return err
		}
		if len(expanded) > maxExpandedTokens-len(st.out) {
			return st.makeErr(firstTok.file, firstTok.provider, firstTok.line, firstTok.col, firstTok.rawLine, fmt.Sprintf("preprocessed token count exceeds limit %d", maxExpandedTokens))
		}
		st.out = append(st.out, expanded...)
		return nil
	}

	for _, ln := range lines {
		trimmed := strings.TrimLeft(ln.text, " \t")
		if strings.HasPrefix(trimmed, "#") {
			if err := flushNonDir(); err != nil {
				return err
			}
			dirCol := len(ln.text) - len(trimmed) + 1
			rest := strings.TrimLeft(trimmed[1:], " \t")
			if rest == "" {
				continue
			}
			dirEnd := 0
			for dirEnd < len(rest) && (isAlphaNum(rest[dirEnd]) || rest[dirEnd] == '_') {
				dirEnd++
			}
			dirName := strings.ToLower(rest[:dirEnd])
			argStr := strings.TrimSpace(rest[dirEnd:])

			switch dirName {
			case "ifdef", "ifndef":
				parent := isActive()
				ident, extra := splitFirstIdent(argStr)
				if ident == "" {
					if parent {
						return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, fmt.Sprintf("#%s missing identifier", dirName))
					}
				}
				_ = extra
				_, defined := st.macros[ident]
				cond := defined
				if dirName == "ifndef" {
					cond = !defined
				}
				ifStack = append(ifStack, ppIfFrame{
					parentActive: parent,
					active:       parent && cond,
					seenTrue:     cond,
					line:         ln.lineNum,
					col:          dirCol,
					rawLine:      ln.rawLine,
					file:         file,
				})
			case "if":
				parent := isActive()
				cond := false
				if parent {
					v, err := st.evalIfExpr(argStr, file, provider, ln.lineNum, dirCol, ln.rawLine)
					if err != nil {
						return err
					}
					cond = v != 0
				}
				ifStack = append(ifStack, ppIfFrame{
					parentActive: parent,
					active:       parent && cond,
					seenTrue:     cond,
					line:         ln.lineNum,
					col:          dirCol,
					rawLine:      ln.rawLine,
					file:         file,
				})
			case "elif":
				if len(ifStack) == 0 {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "unexpected #elif without matching #if")
				}
				top := &ifStack[len(ifStack)-1]
				if top.seenElse {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "#elif after #else")
				}
				if top.parentActive && !top.seenTrue {
					v, err := st.evalIfExpr(argStr, file, provider, ln.lineNum, dirCol, ln.rawLine)
					if err != nil {
						return err
					}
					if v != 0 {
						top.active = true
						top.seenTrue = true
					} else {
						top.active = false
					}
				} else {
					top.active = false
				}
			case "else":
				if len(ifStack) == 0 {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "unexpected #else without matching #if")
				}
				top := &ifStack[len(ifStack)-1]
				if top.seenElse {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "duplicate #else")
				}
				top.seenElse = true
				top.active = top.parentActive && !top.seenTrue
			case "endif":
				if len(ifStack) == 0 {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "unexpected #endif without matching #if")
				}
				ifStack = ifStack[:len(ifStack)-1]
			case "define":
				if !isActive() {
					continue
				}
				if err := st.handleDefine(rest[dirEnd:], file, provider, ln.lineNum, dirCol, ln.rawLine); err != nil {
					return err
				}
			case "undef":
				if !isActive() {
					continue
				}
				ident, _ := splitFirstIdent(argStr)
				if ident == "" {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, "#undef missing identifier")
				}
				delete(st.macros, ident)
			case "include":
				if !isActive() {
					continue
				}
				incPath, err := st.parseIncludePath(argStr, file, provider, ln.lineNum, dirCol, ln.rawLine)
				if err != nil {
					return err
				}
				if err := st.handleInclude(incPath, file, provider, ln.lineNum, dirCol, ln.rawLine, depth); err != nil {
					return err
				}
			default:
				if isActive() {
					return st.makeErr(file, provider, ln.lineNum, dirCol, ln.rawLine, fmt.Sprintf("unsupported preprocessor directive #%s", dirName))
				}
			}
			continue
		}

		if !isActive() {
			continue
		}

		toks, err := st.tokenizeLine(ln.text, file, provider, ln.lineNum, ln.rawLine, false)
		if err != nil {
			return err
		}
		if err := st.accountTokens(len(toks), file, provider, ln.lineNum, 1, ln.rawLine); err != nil {
			return err
		}
		pendingNonDir = append(pendingNonDir, toks...)
	}

	if err := flushNonDir(); err != nil {
		return err
	}
	if len(ifStack) > 0 {
		unclosed := ifStack[len(ifStack)-1]
		return st.makeErr(unclosed.file, provider, unclosed.line, unclosed.col, unclosed.rawLine, "unterminated #if/#ifdef/#ifndef block")
	}
	return nil
}

func (st *ppState) handleDefine(afterDefine, file, provider string, line, col int, rawLine string) error {
	s := strings.TrimLeft(afterDefine, " \t")
	if s == "" || !(isAlpha(s[0]) || s[0] == '_') {
		return st.makeErr(file, provider, line, col, rawLine, "#define missing macro name")
	}
	end := 0
	for end < len(s) && (isAlphaNum(s[end]) || s[end] == '_') {
		end++
	}
	name := s[:end]
	rest := s[end:]

	var macro ppMacro
	macro.name = name

	// Function-like macro ONLY when '(' immediately follows macro name without space.
	if strings.HasPrefix(rest, "(") {
		macro.isFunc = true
		closeIdx := strings.IndexByte(rest, ')')
		if closeIdx < 0 {
			return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("#define %s(...) missing closing ')'", name))
		}
		paramList := strings.TrimSpace(rest[1:closeIdx])
		if paramList != "" {
			parts := strings.Split(paramList, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" || !isValidIdent(p) {
					return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("#define %s invalid parameter %q", name, p))
				}
				macro.params = append(macro.params, p)
			}
		}
		rest = rest[closeIdx+1:]
	}

	bodyStr := strings.TrimSpace(rest)
	if bodyStr != "" {
		toks, err := st.tokenizeLine(bodyStr, file, provider, line, rawLine, false)
		if err != nil {
			return err
		}
		macro.body = toks
	}
	st.macros[name] = macro
	return nil
}

func (st *ppState) parseIncludePath(argStr, file, provider string, line, col int, rawLine string) (string, error) {
	if len(argStr) >= 2 && argStr[0] == '"' {
		if end := strings.IndexByte(argStr[1:], '"'); end >= 0 {
			return argStr[1 : 1+end], nil
		}
	}
	if len(argStr) >= 2 && argStr[0] == '<' {
		if end := strings.IndexByte(argStr[1:], '>'); end >= 0 {
			return argStr[1 : 1+end], nil
		}
	}
	return "", st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("malformed #include path %q", argStr))
}

func cleanIncludeRel(raw string) (string, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	s = strings.ToLower(s)
	if s == "" || strings.HasPrefix(s, "/") {
		return "", false
	}
	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func (st *ppState) handleInclude(rawInc, file, provider string, line, col int, rawLine string, depth int) error {
	st.includes++
	if st.includes > maxIncludeCount {
		return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("include count exceeds limit %d", maxIncludeCount))
	}
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(rawInc), "\\", "/"))
	var candidates []string
	addCand := func(c string) {
		c = path.Clean(c)
		if c == "." || c == ".." || strings.HasPrefix(c, "../") || strings.HasPrefix(c, "/") {
			return
		}
		for _, existing := range candidates {
			if existing == c {
				return
			}
		}
		candidates = append(candidates, c)
	}

	if file != "" && !strings.HasPrefix(file, "<") {
		dir := path.Dir(strings.ToLower(strings.ReplaceAll(file, "\\", "/")))
		if dir != "." && dir != "" {
			addCand(dir + "/" + norm)
		}
	}
	if clean, ok := cleanIncludeRel(rawInc); ok {
		addCand("scripts/" + clean)
		addCand("scripts/headers/" + clean)
		addCand(clean)
	}

	if st.fs != nil {
		for _, cand := range candidates {
			data, err := st.fs.ReadFileLimit(cand, 4<<20)
			if err == nil {
				st.addDep(cand)
				incProv := providerForPath(st.fs, cand)
				return st.processFile(string(data), cand, incProv, depth+1)
			}
		}
	}

	if virt, ok := virtualHeaderSource(rawInc); ok {
		return st.processFile(virt, "<virtual>/"+strings.ToLower(path.Base(norm)), "builtin", depth+1)
	}

	return st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("cannot open include file %q (searched %v)", rawInc, candidates))
}

func (st *ppState) tokenizeLine(text, file, provider string, line int, rawLine string, directiveMode bool) ([]ppToken, error) {
	var toks []ppToken
	i := 0
	n := len(text)
	hadSpace := false
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			hadSpace = true
			i++
			continue
		}
		col := i + 1
		if ch == '"' {
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			toks = append(toks, ppToken{
				kind:     ppTokString,
				text:     text[i:j],
				file:     file,
				provider: provider,
				line:     line,
				col:      col,
				rawLine:  rawLine,
				spacePre: hadSpace,
			})
			hadSpace = false
			i = j
			continue
		}
		if isDigit(ch) || (ch == '.' && i+1 < n && isDigit(text[i+1])) {
			j := i
			if ch == '0' && j+1 < n && (text[j+1] == 'x' || text[j+1] == 'X') {
				j += 2
				if j >= n || !isHexDigit(text[j]) {
					return nil, st.makeErr(file, provider, line, col, rawLine, "malformed hexadecimal literal")
				}
				for j < n && isHexDigit(text[j]) {
					j++
				}
			} else {
				for j < n && isDigit(text[j]) {
					j++
				}
				if j < n && text[j] == '.' {
					j++
					for j < n && isDigit(text[j]) {
						j++
					}
				}
			}
			toks = append(toks, ppToken{
				kind:     ppTokNumber,
				text:     text[i:j],
				file:     file,
				provider: provider,
				line:     line,
				col:      col,
				rawLine:  rawLine,
				spacePre: hadSpace,
			})
			hadSpace = false
			i = j
			continue
		}
		if isAlpha(ch) || ch == '_' {
			j := i + 1
			for j < n && (isAlphaNum(text[j]) || text[j] == '_') {
				j++
			}
			if !directiveMode && j < n && text[j] == '-' {
				longest := j
				k := j
				for k < n && text[k] == '-' {
					m := k + 1
					if m >= n || (!isAlphaNum(text[m]) && text[m] != '_') {
						break
					}
					for m < n && (isAlphaNum(text[m]) || text[m] == '_') {
						m++
					}
					if isHyphenatedKeyword(text[i:m]) {
						longest = m
					}
					k = m
				}
				j = longest
			}
			toks = append(toks, ppToken{
				kind:     ppTokIdent,
				text:     text[i:j],
				file:     file,
				provider: provider,
				line:     line,
				col:      col,
				rawLine:  rawLine,
				spacePre: hadSpace,
			})
			hadSpace = false
			i = j
			continue
		}
		// Multi-character operators
		if i+1 < n {
			two := text[i : i+2]
			switch two {
			case "==", "!=", "<=", ">=", "&&", "||", "^^", "++", "--", "<<", ">>":
				toks = append(toks, ppToken{
					kind:     ppTokPunct,
					text:     two,
					file:     file,
					provider: provider,
					line:     line,
					col:      col,
					rawLine:  rawLine,
					spacePre: hadSpace,
				})
				hadSpace = false
				i += 2
				continue
			}
		}
		toks = append(toks, ppToken{
			kind:     ppTokPunct,
			text:     text[i : i+1],
			file:     file,
			provider: provider,
			line:     line,
			col:      col,
			rawLine:  rawLine,
			spacePre: hadSpace,
		})
		hadSpace = false
		i++
	}
	return toks, nil
}

func isMacroDisabled(disabled []string, name string) bool {
	for _, d := range disabled {
		if d == name {
			return true
		}
	}
	return false
}

func (st *ppState) expandTokens(toks []ppToken, disabled []string, macroDepth int) ([]ppToken, error) {
	out := make([]ppToken, 0, len(toks))
	for i := 0; i < len(toks); {
		tok := toks[i]
		if tok.kind != ppTokIdent {
			out = append(out, tok)
			i++
			continue
		}
		macro, ok := st.macros[tok.text]
		if !ok || isMacroDisabled(disabled, tok.text) {
			out = append(out, tok)
			i++
			continue
		}
		if !macro.isFunc {
			if macroDepth >= maxMacroDepth {
				return nil, st.makeErr(tok.file, tok.provider, tok.line, tok.col, tok.rawLine, fmt.Sprintf("macro expansion depth exceeds limit %d", maxMacroDepth))
			}
			if err := st.recordMacroExpansion(tok.file, tok.provider, tok.line, tok.col, tok.rawLine); err != nil {
				return nil, err
			}
			if err := st.accountTokens(len(macro.body), tok.file, tok.provider, tok.line, tok.col, tok.rawLine); err != nil {
				return nil, err
			}
			nextDisabled := append(append([]string(nil), disabled...), tok.text)
			bodyCopy := make([]ppToken, len(macro.body))
			for bi, bt := range macro.body {
				bt.file = tok.file
				bt.provider = tok.provider
				bt.line = tok.line
				bt.col = tok.col
				bt.rawLine = tok.rawLine
				bodyCopy[bi] = bt
			}
			exp, err := st.expandTokens(bodyCopy, nextDisabled, macroDepth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, exp...)
			i++
			continue
		}

		// Function-like macro call: requires '(' next.
		if i+1 >= len(toks) || toks[i+1].kind != ppTokPunct || toks[i+1].text != "(" {
			out = append(out, tok)
			i++
			continue
		}
		args, endIdx, err := collectMacroArgs(toks, i+1)
		if err != nil {
			return nil, st.makeErr(tok.file, tok.provider, tok.line, tok.col, tok.rawLine, err.Error())
		}
		// Zero-parameter macro allows empty arg list "FOO()" -> collectMacroArgs returns 0 args.
		if len(macro.params) != len(args) {
			return nil, st.makeErr(tok.file, tok.provider, tok.line, tok.col, tok.rawLine, fmt.Sprintf("macro %s expects %d arguments, got %d", macro.name, len(macro.params), len(args)))
		}
		if macroDepth >= maxMacroDepth {
			return nil, st.makeErr(tok.file, tok.provider, tok.line, tok.col, tok.rawLine, fmt.Sprintf("macro expansion depth exceeds limit %d", maxMacroDepth))
		}
		if err := st.recordMacroExpansion(tok.file, tok.provider, tok.line, tok.col, tok.rawLine); err != nil {
			return nil, err
		}
		expandedArgs := make([][]ppToken, len(args))
		for ai, arg := range args {
			ea, err := st.expandTokens(arg, disabled, macroDepth+1)
			if err != nil {
				return nil, err
			}
			expandedArgs[ai] = ea
		}

		var substituted []ppToken
		for _, bt := range macro.body {
			if bt.kind == ppTokIdent {
				paramIdx := -1
				for pi, pname := range macro.params {
					if pname == bt.text {
						paramIdx = pi
						break
					}
				}
				if paramIdx >= 0 {
					if err := st.accountTokens(len(expandedArgs[paramIdx]), tok.file, tok.provider, tok.line, tok.col, tok.rawLine); err != nil {
						return nil, err
					}
					substituted = append(substituted, expandedArgs[paramIdx]...)
					continue
				}
			}
			if err := st.accountTokens(1, tok.file, tok.provider, tok.line, tok.col, tok.rawLine); err != nil {
				return nil, err
			}
			bt.file = tok.file
			bt.provider = tok.provider
			bt.line = tok.line
			bt.col = tok.col
			bt.rawLine = tok.rawLine
			substituted = append(substituted, bt)
		}
		nextDisabled := append(append([]string(nil), disabled...), tok.text)
		exp, err := st.expandTokens(substituted, nextDisabled, macroDepth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, exp...)
		i = endIdx + 1
	}
	return out, nil
}

func collectMacroArgs(toks []ppToken, openParenIdx int) ([][]ppToken, int, error) {
	depth := 1
	var args [][]ppToken
	var cur []ppToken
	hasAnyTok := false
	for i := openParenIdx + 1; i < len(toks); i++ {
		t := toks[i]
		if t.kind == ppTokPunct && t.text == "(" {
			depth++
			cur = append(cur, t)
			hasAnyTok = true
			continue
		}
		if t.kind == ppTokPunct && t.text == ")" {
			depth--
			if depth == 0 {
				if hasAnyTok || len(args) > 0 {
					args = append(args, cur)
				}
				return args, i, nil
			}
			cur = append(cur, t)
			hasAnyTok = true
			continue
		}
		if depth == 1 && t.kind == ppTokPunct && t.text == "," {
			args = append(args, cur)
			cur = nil
			hasAnyTok = true
			continue
		}
		cur = append(cur, t)
		hasAnyTok = true
	}
	return nil, 0, fmt.Errorf("unterminated macro invocation")
}

func (st *ppState) evalIfExpr(exprStr, file, provider string, line, col int, rawLine string) (int64, error) {
	toks, err := st.tokenizeLine(exprStr, file, provider, line, rawLine, true)
	if err != nil {
		return 0, err
	}
	// Resolve defined(X) / defined X before expanding remaining macros.
	var resolved []ppToken
	for i := 0; i < len(toks); {
		t := toks[i]
		if t.kind == ppTokIdent && t.text == "defined" {
			var name string
			next := i + 1
			if next < len(toks) && toks[next].kind == ppTokPunct && toks[next].text == "(" {
				if next+2 < len(toks) && toks[next+1].kind == ppTokIdent && toks[next+2].kind == ppTokPunct && toks[next+2].text == ")" {
					name = toks[next+1].text
					next += 3
				} else {
					return 0, st.makeErr(file, provider, line, col, rawLine, "malformed defined(...) in #if")
				}
			} else if next < len(toks) && toks[next].kind == ppTokIdent {
				name = toks[next].text
				next += 2
			} else {
				return 0, st.makeErr(file, provider, line, col, rawLine, "malformed defined in #if")
			}
			val := "0"
			if _, ok := st.macros[name]; ok {
				val = "1"
			}
			resolved = append(resolved, ppToken{
				kind: ppTokNumber, text: val, file: t.file, provider: t.provider, line: t.line, col: t.col, rawLine: t.rawLine,
			})
			i = next
			continue
		}
		resolved = append(resolved, t)
		i++
	}

	if err := st.accountTokens(len(resolved), file, provider, line, col, rawLine); err != nil {
		return 0, err
	}
	expanded, err := st.expandTokens(resolved, nil, 0)
	if err != nil {
		return 0, err
	}
	for i := range expanded {
		if expanded[i].kind == ppTokIdent {
			expanded[i].kind = ppTokNumber
			expanded[i].text = "0"
		}
	}
	p := &ifExprParser{st: st, toks: expanded, file: file, provider: provider, line: line, col: col, rawLine: rawLine}
	val, err := p.parseOr()
	if err != nil {
		return 0, err
	}
	if p.pos < len(p.toks) {
		return 0, st.makeErr(file, provider, line, col, rawLine, fmt.Sprintf("unexpected token %q in #if expression", p.toks[p.pos].text))
	}
	return val, nil
}

type ifExprParser struct {
	st       *ppState
	toks     []ppToken
	pos      int
	depth    int
	file     string
	provider string
	line     int
	col      int
	rawLine  string
}

func (p *ifExprParser) peek() (ppToken, bool) {
	if p.pos >= len(p.toks) {
		return ppToken{}, false
	}
	return p.toks[p.pos], true
}

func (p *ifExprParser) matchPunct(op string) bool {
	if t, ok := p.peek(); ok && t.kind == ppTokPunct && t.text == op {
		p.pos++
		return true
	}
	return false
}

func (p *ifExprParser) parseOr() (int64, error) {
	v, err := p.parseAnd()
	if err != nil {
		return 0, err
	}
	for p.matchPunct("||") {
		r, err := p.parseAnd()
		if err != nil {
			return 0, err
		}
		if v != 0 || r != 0 {
			v = 1
		} else {
			v = 0
		}
	}
	return v, nil
}

func (p *ifExprParser) parseAnd() (int64, error) {
	v, err := p.parseBitOr()
	if err != nil {
		return 0, err
	}
	for p.matchPunct("&&") {
		r, err := p.parseBitOr()
		if err != nil {
			return 0, err
		}
		if v != 0 && r != 0 {
			v = 1
		} else {
			v = 0
		}
	}
	return v, nil
}

func (p *ifExprParser) parseBitOr() (int64, error) {
	v, err := p.parseBitXor()
	if err != nil {
		return 0, err
	}
	for p.matchPunct("|") {
		r, err := p.parseBitXor()
		if err != nil {
			return 0, err
		}
		v |= r
	}
	return v, nil
}

func (p *ifExprParser) parseBitXor() (int64, error) {
	v, err := p.parseBitAnd()
	if err != nil {
		return 0, err
	}
	for p.matchPunct("^") {
		r, err := p.parseBitAnd()
		if err != nil {
			return 0, err
		}
		v ^= r
	}
	return v, nil
}

func (p *ifExprParser) parseBitAnd() (int64, error) {
	v, err := p.parseEq()
	if err != nil {
		return 0, err
	}
	for p.matchPunct("&") {
		r, err := p.parseEq()
		if err != nil {
			return 0, err
		}
		v &= r
	}
	return v, nil
}

func (p *ifExprParser) parseEq() (int64, error) {
	v, err := p.parseRel()
	if err != nil {
		return 0, err
	}
	for {
		switch {
		case p.matchPunct("=="):
			r, err := p.parseRel()
			if err != nil {
				return 0, err
			}
			if v == r {
				v = 1
			} else {
				v = 0
			}
		case p.matchPunct("!="):
			r, err := p.parseRel()
			if err != nil {
				return 0, err
			}
			if v != r {
				v = 1
			} else {
				v = 0
			}
		default:
			return v, nil
		}
	}
}

func (p *ifExprParser) parseRel() (int64, error) {
	v, err := p.parseShift()
	if err != nil {
		return 0, err
	}
	for {
		switch {
		case p.matchPunct("<"):
			r, err := p.parseShift()
			if err != nil {
				return 0, err
			}
			if v < r {
				v = 1
			} else {
				v = 0
			}
		case p.matchPunct("<="):
			r, err := p.parseShift()
			if err != nil {
				return 0, err
			}
			if v <= r {
				v = 1
			} else {
				v = 0
			}
		case p.matchPunct(">"):
			r, err := p.parseShift()
			if err != nil {
				return 0, err
			}
			if v > r {
				v = 1
			} else {
				v = 0
			}
		case p.matchPunct(">="):
			r, err := p.parseShift()
			if err != nil {
				return 0, err
			}
			if v >= r {
				v = 1
			} else {
				v = 0
			}
		default:
			return v, nil
		}
	}
}

func (p *ifExprParser) parseShift() (int64, error) {
	v, err := p.parseAdd()
	if err != nil {
		return 0, err
	}
	for {
		switch {
		case p.matchPunct("<<"):
			r, err := p.parseAdd()
			if err != nil {
				return 0, err
			}
			if r >= 0 && r < 64 {
				v <<= uint(r)
			} else {
				v = 0
			}
		case p.matchPunct(">>"):
			r, err := p.parseAdd()
			if err != nil {
				return 0, err
			}
			if r >= 0 && r < 64 {
				v >>= uint(r)
			} else {
				v = 0
			}
		default:
			return v, nil
		}
	}
}

func (p *ifExprParser) parseAdd() (int64, error) {
	v, err := p.parseMul()
	if err != nil {
		return 0, err
	}
	for {
		switch {
		case p.matchPunct("+"):
			r, err := p.parseMul()
			if err != nil {
				return 0, err
			}
			v += r
		case p.matchPunct("-"):
			r, err := p.parseMul()
			if err != nil {
				return 0, err
			}
			v -= r
		default:
			return v, nil
		}
	}
}

func (p *ifExprParser) parseMul() (int64, error) {
	v, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		switch {
		case p.matchPunct("*"):
			r, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			v *= r
		case p.matchPunct("/"):
			r, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			if r == 0 {
				return 0, p.st.makeErr(p.file, p.provider, p.line, p.col, p.rawLine, "division by zero in #if expression")
			}
			v /= r
		case p.matchPunct("%"):
			r, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			if r == 0 {
				return 0, p.st.makeErr(p.file, p.provider, p.line, p.col, p.rawLine, "modulo by zero in #if expression")
			}
			v %= r
		default:
			return v, nil
		}
	}
}

func (p *ifExprParser) parseUnary() (int64, error) {
	p.depth++
	if p.depth > maxIfExprDepth {
		return 0, p.st.makeErr(p.file, p.provider, p.line, p.col, p.rawLine, fmt.Sprintf("#if expression nesting exceeds limit %d", maxIfExprDepth))
	}
	defer func() { p.depth-- }()
	switch {
	case p.matchPunct("!"):
		v, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if v == 0 {
			return 1, nil
		}
		return 0, nil
	case p.matchPunct("~"):
		v, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		return ^v, nil
	case p.matchPunct("-"):
		v, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		return -v, nil
	case p.matchPunct("+"):
		return p.parseUnary()
	case p.matchPunct("("):
		v, err := p.parseOr()
		if err != nil {
			return 0, err
		}
		if !p.matchPunct(")") {
			return 0, p.st.makeErr(p.file, p.provider, p.line, p.col, p.rawLine, "missing ')' in #if expression")
		}
		return v, nil
	default:
		t, ok := p.peek()
		if !ok || t.kind != ppTokNumber {
			return 0, p.st.makeErr(p.file, p.provider, p.line, p.col, p.rawLine, "expected constant in #if expression")
		}
		p.pos++
		return parsePPInt(t.text)
	}
}

func parsePPInt(s string) (int64, error) {
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		s = s[:dot]
		if s == "" {
			return 0, nil
		}
	}
	return strconv.ParseInt(s, 0, 64)
}

func splitFirstIdent(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" || !(isAlpha(s[0]) || s[0] == '_') {
		return "", s
	}
	end := 1
	for end < len(s) && (isAlphaNum(s[end]) || s[end] == '_') {
		end++
	}
	return s[:end], strings.TrimSpace(s[end:])
}

func isValidIdent(s string) bool {
	if s == "" || !(isAlpha(s[0]) || s[0] == '_') {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isAlphaNum(s[i]) && s[i] != '_' {
			return false
		}
	}
	return true
}

func isAlpha(b byte) bool    { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }
func isDigit(b byte) bool    { return b >= '0' && b <= '9' }
func isAlphaNum(b byte) bool { return isAlpha(b) || isDigit(b) }
func isHexDigit(b byte) bool {
	return isDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}
