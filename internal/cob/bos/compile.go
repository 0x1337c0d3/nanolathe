package bos

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

const (
	maxCompileStmtDepth = 512
	maxCompileExprDepth = 512
)

// Compile preprocesses and compiles BOS source bytes into an immutable
// *cob.Program and canonical COB v4 bytes.
func Compile(src []byte, logicalPath string, fs vfs.FSOps) (*cob.Program, []byte, error) {
	prog, raw, _, err := CompileWithDeps(src, logicalPath, fs)
	return prog, raw, err
}

// CompileWithDeps preprocesses and compiles BOS source bytes, additionally
// returning the sorted deduplicated list of VFS logical paths included via #include.
func CompileWithDeps(src []byte, logicalPath string, fs vfs.FSOps) (*cob.Program, []byte, []string, error) {
	if logicalPath == "" {
		logicalPath = "<memory>.bos"
	}
	toks, deps, err := preprocess(src, logicalPath, fs)
	if err != nil {
		return nil, nil, nil, err
	}

	c := &compiler{
		fs:          fs,
		logicalPath: logicalPath,
		toks:        toks,
		pieceByName: make(map[string]int),
		staticByLow: make(map[string]int),
	}
	if err := c.parseTopLevel(); err != nil {
		return nil, nil, nil, err
	}
	c.indexFuncs()

	var code []uint32
	scriptIndexes := make([]uint32, len(c.funcs))
	scriptNames := make([]string, len(c.funcs))
	for i := range c.funcs {
		scriptNames[i] = c.funcs[i].name
		scriptIndexes[i] = uint32(len(code))
		fnWords, err := c.compileFunc(i, len(code))
		if err != nil {
			return nil, nil, nil, err
		}
		code = append(code, fnWords...)
	}

	raw, err := packCanonicalCOB(code, scriptNames, scriptIndexes, c.pieces, len(c.statics))
	if err != nil {
		return nil, nil, nil, c.errAt(ppToken{file: logicalPath, line: 1, col: 1}, err.Error())
	}
	prog, err := cob.Load(raw)
	if err != nil {
		return nil, nil, nil, c.errAt(ppToken{file: logicalPath, line: 1, col: 1}, err.Error())
	}
	return prog, raw, deps, nil
}

func packCanonicalCOB(code []uint32, scriptNames []string, scriptIndexes []uint32, pieces []string, numStatics int) ([]byte, error) {
	if len(scriptNames) != len(scriptIndexes) {
		return nil, fmt.Errorf("script names %d != indexes %d", len(scriptNames), len(scriptIndexes))
	}
	if numStatics < 0 || uint64(numStatics) > uint64(cob.MaxProgramStaticBytes/4) {
		return nil, fmt.Errorf("static storage %d words exceeds VM budget", numStatics)
	}
	const headerSize = 44
	nScripts := len(scriptNames)
	nPieces := len(pieces)
	codeLen := len(code)

	offCode := uint32(headerSize)
	offScriptCodeIndex := offCode + uint32(codeLen*4)
	offScriptNameOff := offScriptCodeIndex + uint32(nScripts*4)
	offPieceNameOff := offScriptNameOff + uint32(nScripts*4)
	strStart := offPieceNameOff + uint32(nPieces*4)

	strBytes := 0
	for _, s := range scriptNames {
		strBytes += len(s) + 1
	}
	for _, s := range pieces {
		strBytes += len(s) + 1
	}
	offTrailing := uint32(0)
	if strBytes > 0 {
		offTrailing = strStart
	}

	out := make([]byte, int(strStart)+strBytes)
	binary.LittleEndian.PutUint32(out[0x00:], 4)
	binary.LittleEndian.PutUint32(out[0x04:], uint32(nScripts))
	binary.LittleEndian.PutUint32(out[0x08:], uint32(nPieces))
	binary.LittleEndian.PutUint32(out[0x0C:], uint32(codeLen))
	binary.LittleEndian.PutUint32(out[0x10:], uint32(numStatics))
	binary.LittleEndian.PutUint32(out[0x14:], 0)
	binary.LittleEndian.PutUint32(out[0x18:], offScriptCodeIndex)
	binary.LittleEndian.PutUint32(out[0x1C:], offScriptNameOff)
	binary.LittleEndian.PutUint32(out[0x20:], offPieceNameOff)
	binary.LittleEndian.PutUint32(out[0x24:], offCode)
	binary.LittleEndian.PutUint32(out[0x28:], offTrailing)

	for i, w := range code {
		binary.LittleEndian.PutUint32(out[int(offCode)+i*4:], w)
	}
	for i, idx := range scriptIndexes {
		binary.LittleEndian.PutUint32(out[int(offScriptCodeIndex)+i*4:], idx)
	}
	cursor := strStart
	for i, s := range scriptNames {
		binary.LittleEndian.PutUint32(out[int(offScriptNameOff)+i*4:], cursor)
		copy(out[cursor:], s)
		out[int(cursor)+len(s)] = 0
		cursor += uint32(len(s) + 1)
	}
	for i, s := range pieces {
		binary.LittleEndian.PutUint32(out[int(offPieceNameOff)+i*4:], cursor)
		copy(out[cursor:], s)
		out[int(cursor)+len(s)] = 0
		cursor += uint32(len(s) + 1)
	}
	return out, nil
}

type parsedFunc struct {
	name    string
	nameTok ppToken
	params  []string
	body    []ppToken
}

type compiler struct {
	fs          vfs.FSOps
	logicalPath string
	toks        []ppToken
	pos         int

	pieces      []string
	pieceByName map[string]int // indexed only; NEVER range over this map
	statics     []string
	staticByLow map[string]int // indexed only; NEVER range over this map
	funcs       []parsedFunc
	funcByExact map[string]int // indexed only; NEVER range over this map
	funcByLow   map[string]int // indexed only; NEVER range over this map
}

func (c *compiler) errAt(tok ppToken, msg string) *Error {
	file := tok.file
	if file == "" {
		file = c.logicalPath
	}
	var provs []string
	if tok.provider != "" {
		provs = append(provs, tok.provider)
	}
	for _, p := range lookupProviders(c.fs, file, c.logicalPath) {
		seen := false
		for _, ex := range provs {
			if ex == p {
				seen = true
				break
			}
		}
		if !seen {
			provs = append(provs, p)
		}
	}
	return &Error{
		LogicalPath: file,
		Providers:   provs,
		Line:        tok.line,
		Column:      tok.col,
		Snippet:     tok.rawLine,
		Message:     msg,
	}
}

func (c *compiler) peek() ppToken {
	if c.pos >= len(c.toks) {
		return ppToken{kind: ppTokEOF, file: c.logicalPath, line: 1, col: 1}
	}
	return c.toks[c.pos]
}

func (c *compiler) next() ppToken {
	t := c.peek()
	if c.pos < len(c.toks) {
		c.pos++
	}
	return t
}

func (c *compiler) isIdent(t ppToken, kw string) bool {
	return t.kind == ppTokIdent && strings.EqualFold(t.text, kw)
}

func (c *compiler) isPunct(t ppToken, p string) bool {
	return t.kind == ppTokPunct && t.text == p
}

func (c *compiler) expectPunct(p string) (ppToken, error) {
	t := c.peek()
	if !c.isPunct(t, p) {
		return t, c.errAt(t, fmt.Sprintf("expected %q, got %q", p, tokDesc(t)))
	}
	c.next()
	return t, nil
}

func (c *compiler) expectIdent(msg string) (ppToken, error) {
	t := c.peek()
	if t.kind != ppTokIdent {
		return t, c.errAt(t, fmt.Sprintf("expected %s, got %q", msg, tokDesc(t)))
	}
	c.next()
	return t, nil
}

func tokDesc(t ppToken) string {
	if t.kind == ppTokEOF {
		return "<eof>"
	}
	return t.text
}

func (c *compiler) parseTopLevel() error {
	for c.peek().kind != ppTokEOF {
		t := c.peek()
		if c.isPunct(t, ";") {
			c.next()
			continue
		}
		if c.isIdent(t, "piece") {
			c.next()
			if err := c.parsePieceDecl(); err != nil {
				return err
			}
			continue
		}
		if c.isIdent(t, "static-var") {
			c.next()
			if err := c.parseStaticDecl(); err != nil {
				return err
			}
			continue
		}
		if t.kind == ppTokIdent {
			if err := c.parseFuncDecl(); err != nil {
				return err
			}
			continue
		}
		return c.errAt(t, fmt.Sprintf("unexpected top-level token %q", tokDesc(t)))
	}
	return nil
}

func (c *compiler) parsePieceDecl() error {
	for {
		tok, err := c.expectIdent("piece name")
		if err != nil {
			return err
		}
		low := strings.ToLower(tok.text)
		if _, exists := c.pieceByName[low]; exists {
			return c.errAt(tok, fmt.Sprintf("duplicate piece declaration %q", tok.text))
		}
		c.pieceByName[low] = len(c.pieces)
		c.pieces = append(c.pieces, tok.text)
		if c.isPunct(c.peek(), ",") {
			c.next()
			continue
		}
		break
	}
	_, err := c.expectPunct(";")
	return err
}

func (c *compiler) parseStaticDecl() error {
	for {
		tok, err := c.expectIdent("static variable name")
		if err != nil {
			return err
		}
		low := strings.ToLower(tok.text)
		if _, exists := c.staticByLow[low]; exists {
			return c.errAt(tok, fmt.Sprintf("duplicate static-var declaration %q", tok.text))
		}
		c.staticByLow[low] = len(c.statics)
		c.statics = append(c.statics, tok.text)
		if c.isPunct(c.peek(), ",") {
			c.next()
			continue
		}
		break
	}
	_, err := c.expectPunct(";")
	return err
}

func (c *compiler) parseFuncDecl() error {
	nameTok, err := c.expectIdent("function name")
	if err != nil {
		return err
	}
	if _, err := c.expectPunct("("); err != nil {
		return err
	}
	var params []string
	paramSeen := make(map[string]bool) // indexed only; NEVER range over this map
	if !c.isPunct(c.peek(), ")") {
		for {
			pt, err := c.expectIdent("parameter name")
			if err != nil {
				return err
			}
			low := strings.ToLower(pt.text)
			if paramSeen[low] {
				return c.errAt(pt, fmt.Sprintf("duplicate parameter %q in function %s", pt.text, nameTok.text))
			}
			paramSeen[low] = true
			params = append(params, pt.text)
			if c.isPunct(c.peek(), ",") {
				c.next()
				continue
			}
			break
		}
	}
	if _, err := c.expectPunct(")"); err != nil {
		return err
	}
	openBrace, err := c.expectPunct("{")
	if err != nil {
		return err
	}
	bodyStart := c.pos
	depth := 1
	for c.peek().kind != ppTokEOF {
		t := c.next()
		if c.isPunct(t, "{") {
			depth++
		} else if c.isPunct(t, "}") {
			depth--
			if depth == 0 {
				bodyEnd := c.pos - 1
				body := make([]ppToken, bodyEnd-bodyStart+1)
				copy(body, c.toks[bodyStart:bodyEnd])
				body[len(body)-1] = ppToken{
					kind:     ppTokEOF,
					file:     t.file,
					provider: t.provider,
					line:     t.line,
					col:      t.col,
					rawLine:  t.rawLine,
				}
				c.funcs = append(c.funcs, parsedFunc{
					name:    nameTok.text,
					nameTok: nameTok,
					params:  params,
					body:    body,
				})
				return nil
			}
		}
	}
	return c.errAt(openBrace, fmt.Sprintf("unterminated function body for %s", nameTok.text))
}

func (c *compiler) indexFuncs() {
	c.funcByExact = make(map[string]int, len(c.funcs))
	c.funcByLow = make(map[string]int, len(c.funcs))
	for i := range c.funcs {
		name := c.funcs[i].name
		if _, ok := c.funcByExact[name]; !ok {
			c.funcByExact[name] = i
		}
		low := strings.ToLower(name)
		if _, ok := c.funcByLow[low]; !ok {
			c.funcByLow[low] = i
		}
	}
}

func (c *compiler) resolveScriptID(nameTok ppToken) (int, error) {
	if c.funcByExact != nil {
		if id, ok := c.funcByExact[nameTok.text]; ok {
			return id, nil
		}
		if id, ok := c.funcByLow[strings.ToLower(nameTok.text)]; ok {
			return id, nil
		}
		return -1, c.errAt(nameTok, fmt.Sprintf("undeclared script function %q", nameTok.text))
	}
	for i := range c.funcs {
		if c.funcs[i].name == nameTok.text {
			return i, nil
		}
	}
	for i := range c.funcs {
		if strings.EqualFold(c.funcs[i].name, nameTok.text) {
			return i, nil
		}
	}
	return -1, c.errAt(nameTok, fmt.Sprintf("undeclared script function %q", nameTok.text))
}

type gotoFixup struct {
	wordIdx int
	label   string
	tok     ppToken
}

type funcCompiler struct {
	c           *compiler
	toks        []ppToken
	pos         int
	locals      []string
	localByLow  map[string]int // indexed only; NEVER range over this map
	code        []uint32
	labels      map[string]int // indexed only; NEVER range over this map
	gotos       []gotoFixup
	jumpTargets []int
	stmtDepth   int
	exprDepth   int
}

func (fc *funcCompiler) enterStmt(tok ppToken) error {
	if fc.stmtDepth >= maxCompileStmtDepth {
		return fc.c.errAt(tok, fmt.Sprintf("statement nesting depth exceeds limit %d", maxCompileStmtDepth))
	}
	fc.stmtDepth++
	return nil
}

func (fc *funcCompiler) leaveStmt() {
	fc.stmtDepth--
}

func (fc *funcCompiler) enterExpr(tok ppToken) error {
	if fc.exprDepth >= maxCompileExprDepth {
		return fc.c.errAt(tok, fmt.Sprintf("expression nesting depth exceeds limit %d", maxCompileExprDepth))
	}
	fc.exprDepth++
	return nil
}

func (fc *funcCompiler) leaveExpr() {
	fc.exprDepth--
}

func (c *compiler) compileFunc(funcIdx, globalBase int) ([]uint32, error) {
	fn := c.funcs[funcIdx]
	fc := &funcCompiler{
		c:          c,
		toks:       fn.body,
		localByLow: make(map[string]int),
		labels:     make(map[string]int),
	}
	for _, p := range fn.params {
		low := strings.ToLower(p)
		fc.localByLow[low] = len(fc.locals)
		fc.locals = append(fc.locals, p)
	}

	for fc.peek().kind != ppTokEOF {
		if err := fc.parseStmt(); err != nil {
			return nil, err
		}
	}

	// Patch goto statements.
	for _, g := range fc.gotos {
		target, ok := fc.labels[strings.ToLower(g.label)]
		if !ok {
			return nil, c.errAt(g.tok, fmt.Sprintf("undefined label %q", g.label))
		}
		fc.code[g.wordIdx] = uint32(target)
		fc.jumpTargets = append(fc.jumpTargets, target)
	}

	// Match Cavedog's compiler epilogue rule: emit implicit `push 0; return`
	// when the function body is empty, does not end in an explicit return, or
	// has a goto targeting a label at the end of the body. Conditional branches
	// whose then-block ends in `return` do not append a second trailing return
	// in retail COBs.
	needTrailingReturn := len(fc.code) == 0 || !fc.endsWithReturn()
	if !needTrailingReturn {
		for _, g := range fc.gotos {
			if fc.labels[strings.ToLower(g.label)] == len(fc.code) {
				needTrailingReturn = true
				break
			}
		}
	}
	if needTrailingReturn {
		fc.emitPushConst(0)
		fc.emit(0x10065000)
	}

	nLocals := len(fc.locals)
	out := make([]uint32, nLocals+len(fc.code))
	for i := 0; i < nLocals; i++ {
		out[i] = 0x10022000 // alloc-local
	}
	copy(out[nLocals:], fc.code)

	// Relocate all jump targets inside fc.code from local-body-relative to global code-relative.
	shift := uint32(globalBase + nLocals)
	for pc := nLocals; pc < len(out); {
		op := out[pc] & 0x100FF000
		if op == 0x10064000 || op == 0x10066000 {
			out[pc+1] += shift
			pc += 2
			continue
		}
		w := cobOpcodeWords(op)
		pc += w
	}
	return out, nil
}

func (fc *funcCompiler) endsWithReturn() bool {
	pc := 0
	lastOp := uint32(0)
	for pc < len(fc.code) {
		op := fc.code[pc] & 0x100FF000
		lastOp = op
		pc += cobOpcodeWords(op)
	}
	return lastOp == 0x10065000
}

func cobOpcodeWords(op uint32) int {
	switch op {
	case 0x10001000, 0x10002000, 0x10003000, 0x10004000, 0x1000B000, 0x1000C000,
		0x10011000, 0x10012000, 0x10061000, 0x10062000, 0x10063000:
		return 3
	case 0x10005000, 0x10006000, 0x10007000, 0x10008000, 0x10009000, 0x1000A000,
		0x1000D000, 0x1000E000, 0x1000F000, 0x10021000, 0x10023000, 0x10064000,
		0x10066000, 0x10071000:
		return 2
	default:
		return 1
	}
}

func (fc *funcCompiler) peek() ppToken {
	if fc.pos >= len(fc.toks) {
		return ppToken{kind: ppTokEOF, file: fc.c.logicalPath, line: 1, col: 1}
	}
	return fc.toks[fc.pos]
}

func (fc *funcCompiler) peekAt(off int) ppToken {
	idx := fc.pos + off
	if idx < 0 || idx >= len(fc.toks) {
		return ppToken{kind: ppTokEOF, file: fc.c.logicalPath, line: 1, col: 1}
	}
	return fc.toks[idx]
}

func (fc *funcCompiler) next() ppToken {
	t := fc.peek()
	if fc.pos < len(fc.toks) {
		fc.pos++
	}
	return t
}

func (fc *funcCompiler) isIdent(t ppToken, kw string) bool {
	return t.kind == ppTokIdent && strings.EqualFold(t.text, kw)
}

func (fc *funcCompiler) isPunct(t ppToken, p string) bool {
	return t.kind == ppTokPunct && t.text == p
}

func (fc *funcCompiler) expectPunct(p string) (ppToken, error) {
	t := fc.peek()
	if !fc.isPunct(t, p) {
		return t, fc.c.errAt(t, fmt.Sprintf("expected %q, got %q", p, tokDesc(t)))
	}
	fc.next()
	return t, nil
}

func (fc *funcCompiler) expectIdent(msg string) (ppToken, error) {
	t := fc.peek()
	if t.kind != ppTokIdent {
		return t, fc.c.errAt(t, fmt.Sprintf("expected %s, got %q", msg, tokDesc(t)))
	}
	fc.next()
	return t, nil
}

func (fc *funcCompiler) expectKeyword(kw string) (ppToken, error) {
	t := fc.peek()
	if !fc.isIdent(t, kw) {
		return t, fc.c.errAt(t, fmt.Sprintf("expected %q, got %q", kw, tokDesc(t)))
	}
	fc.next()
	return t, nil
}

func (fc *funcCompiler) expectPiece() (uint32, error) {
	t, err := fc.expectIdent("piece name")
	if err != nil {
		return 0, err
	}
	idx, ok := fc.c.pieceByName[strings.ToLower(t.text)]
	if !ok {
		return 0, fc.c.errAt(t, fmt.Sprintf("undeclared piece %q", t.text))
	}
	return uint32(idx), nil
}

func (fc *funcCompiler) expectAxis() (uint32, error) {
	t := fc.peek()
	if fc.isIdent(t, "x-axis") {
		fc.next()
		return 0, nil
	}
	if fc.isIdent(t, "y-axis") {
		fc.next()
		return 1, nil
	}
	if fc.isIdent(t, "z-axis") {
		fc.next()
		return 2, nil
	}
	return 0, fc.c.errAt(t, fmt.Sprintf("expected axis (x-axis, y-axis, z-axis), got %q", tokDesc(t)))
}

func (fc *funcCompiler) emit(words ...uint32) {
	fc.code = append(fc.code, words...)
}

func (fc *funcCompiler) emitPushConst(v int32) {
	fc.emit(0x10021001, uint32(v))
}

func (fc *funcCompiler) emitJumpPlaceholder(op uint32) int {
	fc.emit(op, 0)
	return len(fc.code) - 1
}

func (fc *funcCompiler) patchJump(wordIdx, target int) {
	fc.code[wordIdx] = uint32(target)
	fc.jumpTargets = append(fc.jumpTargets, target)
}

func (fc *funcCompiler) parseStmt() error {
	t := fc.peek()
	if err := fc.enterStmt(t); err != nil {
		return err
	}
	defer fc.leaveStmt()
	if fc.isPunct(t, ";") {
		fc.next()
		return nil
	}
	if fc.isPunct(t, "{") {
		fc.next()
		for fc.peek().kind != ppTokEOF && !fc.isPunct(fc.peek(), "}") {
			if err := fc.parseStmt(); err != nil {
				return err
			}
		}
		_, err := fc.expectPunct("}")
		return err
	}
	if fc.isIdent(t, "var") {
		fc.next()
		return fc.parseVarDecl()
	}
	if fc.isIdent(t, "if") {
		fc.next()
		return fc.parseIf()
	}
	if fc.isIdent(t, "while") {
		fc.next()
		return fc.parseWhile()
	}
	if fc.isIdent(t, "for") {
		fc.next()
		return fc.parseFor()
	}
	if fc.isIdent(t, "do") {
		fc.next()
		return fc.parseDoWhile()
	}
	if fc.isIdent(t, "goto") {
		fc.next()
		lblTok, err := fc.expectIdent("label name")
		if err != nil {
			return err
		}
		if _, err := fc.expectPunct(";"); err != nil {
			return err
		}
		w := fc.emitJumpPlaceholder(0x10064000)
		fc.gotos = append(fc.gotos, gotoFixup{wordIdx: w, label: lblTok.text, tok: lblTok})
		return nil
	}
	if fc.isIdent(t, "return") {
		fc.next()
		if fc.isPunct(fc.peek(), ";") {
			fc.next()
			fc.emitPushConst(0)
			fc.emit(0x10065000)
			return nil
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(";"); err != nil {
			return err
		}
		fc.emit(0x10065000)
		return nil
	}
	if fc.isIdent(t, "turn") {
		fc.next()
		return fc.parseTurnOrMove(false, false)
	}
	if fc.isIdent(t, "turn-now") {
		fc.next()
		return fc.parseTurnOrMove(false, true)
	}
	if fc.isIdent(t, "move") {
		fc.next()
		return fc.parseTurnOrMove(true, false)
	}
	if fc.isIdent(t, "move-now") {
		fc.next()
		return fc.parseTurnOrMove(true, true)
	}
	if fc.isIdent(t, "spin") {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("around"); err != nil {
			return err
		}
		axis, err := fc.expectAxis()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("speed"); err != nil {
			return err
		}
		speedStart := len(fc.code)
		if err := fc.parseExpr(); err != nil {
			return err
		}
		speedWords := append([]uint32(nil), fc.code[speedStart:]...)
		fc.code = fc.code[:speedStart]
		if fc.isIdent(fc.peek(), "accelerate") {
			fc.next()
			if err := fc.parseExpr(); err != nil {
				return err
			}
		} else {
			fc.emitPushConst(0)
		}
		fc.emit(speedWords...)
		fc.emit(0x10003000, piece, axis)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "stop-spin") {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("around"); err != nil {
			return err
		}
		axis, err := fc.expectAxis()
		if err != nil {
			return err
		}
		if fc.isIdent(fc.peek(), "decelerate") {
			fc.next()
			if err := fc.parseExpr(); err != nil {
				return err
			}
		} else {
			fc.emitPushConst(0)
		}
		fc.emit(0x10004000, piece, axis)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "wait-for-turn") {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("around"); err != nil {
			return err
		}
		axis, err := fc.expectAxis()
		if err != nil {
			return err
		}
		fc.emit(0x10011000, piece, axis)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "wait-for-move") {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("along"); err != nil {
			return err
		}
		axis, err := fc.expectAxis()
		if err != nil {
			return err
		}
		fc.emit(0x10012000, piece, axis)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "sleep") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10013000)
		_, err := fc.expectPunct(";")
		return err
	}
	if op, ok := pieceFlagOpcode(t.text); ok {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		fc.emit(op, piece)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "emit-sfx") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectKeyword("from"); err != nil {
			return err
		}
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		fc.emit(0x1000F000, piece)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "explode") {
		fc.next()
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectKeyword("type"); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10071000, piece)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "call-script") || fc.isIdent(t, "start-script") {
		isStart := fc.isIdent(t, "start-script")
		fc.next()
		fnTok, err := fc.expectIdent("script function name")
		if err != nil {
			return err
		}
		scriptID, err := fc.c.resolveScriptID(fnTok)
		if err != nil {
			return err
		}
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		argc := 0
		if !fc.isPunct(fc.peek(), ")") {
			for {
				if err := fc.parseExpr(); err != nil {
					return err
				}
				argc++
				if fc.isPunct(fc.peek(), ",") {
					fc.next()
					continue
				}
				break
			}
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		op := uint32(0x10062000)
		if isStart {
			op = 0x10061000
		}
		fc.emit(op, uint32(scriptID), uint32(argc))
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "signal") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10067000)
		_, err := fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "set-signal-mask") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10068000)
		_, err := fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "set") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectKeyword("to"); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10082000)
		_, err := fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "attach-unit") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectKeyword("to"); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emitPushConst(0)
		fc.emit(0x10083000)
		_, err := fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "drop-unit") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		fc.emit(0x10084000)
		_, err := fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "play-sound") || fc.isIdent(t, "mission-command") {
		return fc.c.errAt(t, fmt.Sprintf("TAK-only opcode %q is not supported in Total Annihilation COB v4", t.text))
	}
	if fc.isIdent(t, "__legacy_effect") {
		fc.next()
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		piece, err := fc.expectPiece()
		if err != nil {
			return err
		}
		if _, err := fc.expectPunct(","); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(","); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		fc.emit(0x10009000, piece)
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isIdent(t, "__pop_n") {
		fc.next()
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		ign, err := fc.parseSignedInt32("expected integer operand for __pop_n")
		if err != nil {
			return err
		}
		if _, err := fc.expectPunct(","); err != nil {
			return err
		}
		cnt, err := fc.parseSignedInt32("expected integer count for __pop_n")
		if err != nil {
			return err
		}
		for fc.isPunct(fc.peek(), ",") {
			fc.next()
			if err := fc.parseExpr(); err != nil {
				return err
			}
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		fc.emit(0x10063000, uint32(ign), uint32(cnt))
		_, err = fc.expectPunct(";")
		return err
	}
	if fc.isPunct(t, "++") || fc.isPunct(t, "--") {
		op := t.text
		fc.next()
		idTok, err := fc.expectIdent("variable name")
		if err != nil {
			return err
		}
		if err := fc.emitIncDec(idTok, op == "++"); err != nil {
			return err
		}
		_, err = fc.expectPunct(";")
		return err
	}

	// Label: ident ':'
	if t.kind == ppTokIdent && fc.isPunct(fc.peekAt(1), ":") {
		fc.next()
		fc.next()
		low := strings.ToLower(t.text)
		if _, exists := fc.labels[low]; exists {
			return fc.c.errAt(t, fmt.Sprintf("duplicate label %q", t.text))
		}
		fc.labels[low] = len(fc.code)
		return nil
	}

	// Assignment or post-inc/dec: ident = expr; | ident++; | ident--;
	if t.kind == ppTokIdent {
		if fc.isPunct(fc.peekAt(1), "=") || fc.isPunct(fc.peekAt(1), "++") || fc.isPunct(fc.peekAt(1), "--") {
			if err := fc.parseAssignOrIncStmt(); err != nil {
				return err
			}
			_, err := fc.expectPunct(";")
			return err
		}
	}

	return fc.c.errAt(t, fmt.Sprintf("unexpected statement token %q", tokDesc(t)))
}

func pieceFlagOpcode(kw string) (uint32, bool) {
	switch strings.ToLower(kw) {
	case "show":
		return 0x10005000, true
	case "hide":
		return 0x10006000, true
	case "cache":
		return 0x10007000, true
	case "dont-cache":
		return 0x10008000, true
	case "dont-shadow":
		return 0x1000A000, true
	case "shade":
		return 0x1000D000, true
	case "dont-shade":
		return 0x1000E000, true
	}
	return 0, false
}

func (fc *funcCompiler) parseVarDecl() error {
	for {
		tok, err := fc.expectIdent("local variable name")
		if err != nil {
			return err
		}
		low := strings.ToLower(tok.text)
		if _, exists := fc.localByLow[low]; exists {
			return fc.c.errAt(tok, fmt.Sprintf("duplicate local variable %q", tok.text))
		}
		slot := len(fc.locals)
		fc.localByLow[low] = slot
		fc.locals = append(fc.locals, tok.text)
		if fc.isPunct(fc.peek(), "=") {
			fc.next()
			if err := fc.parseExpr(); err != nil {
				return err
			}
			fc.emit(0x10023002, uint32(slot))
		}
		if fc.isPunct(fc.peek(), ",") {
			fc.next()
			continue
		}
		break
	}
	_, err := fc.expectPunct(";")
	return err
}

func (fc *funcCompiler) parseAssignOrIncStmt() error {
	idTok, err := fc.expectIdent("variable name")
	if err != nil {
		return err
	}
	if fc.isPunct(fc.peek(), "++") || fc.isPunct(fc.peek(), "--") {
		op := fc.next().text
		return fc.emitIncDec(idTok, op == "++")
	}
	if _, err := fc.expectPunct("="); err != nil {
		return err
	}
	if err := fc.parseExpr(); err != nil {
		return err
	}
	return fc.emitStoreVar(idTok)
}

func (fc *funcCompiler) emitIncDec(idTok ppToken, inc bool) error {
	if err := fc.emitLoadVar(idTok); err != nil {
		return err
	}
	fc.emitPushConst(1)
	if inc {
		fc.emit(0x10031000)
	} else {
		fc.emit(0x10032000)
	}
	return fc.emitStoreVar(idTok)
}

func (fc *funcCompiler) emitLoadVar(idTok ppToken) error {
	low := strings.ToLower(idTok.text)
	if idx, ok := fc.localByLow[low]; ok {
		fc.emit(0x10021002, uint32(idx))
		return nil
	}
	if idx, ok := fc.c.staticByLow[low]; ok {
		fc.emit(0x10021004, uint32(idx))
		return nil
	}
	return fc.c.errAt(idTok, fmt.Sprintf("undeclared variable %q", idTok.text))
}

func (fc *funcCompiler) emitStoreVar(idTok ppToken) error {
	low := strings.ToLower(idTok.text)
	if idx, ok := fc.localByLow[low]; ok {
		fc.emit(0x10023002, uint32(idx))
		return nil
	}
	if idx, ok := fc.c.staticByLow[low]; ok {
		fc.emit(0x10023004, uint32(idx))
		return nil
	}
	return fc.c.errAt(idTok, fmt.Sprintf("undeclared variable %q", idTok.text))
}

func (fc *funcCompiler) parseTurnOrMove(isMove, isNow bool) error {
	piece, err := fc.expectPiece()
	if err != nil {
		return err
	}
	if _, err := fc.expectKeyword("to"); err != nil {
		return err
	}
	axis, err := fc.expectAxis()
	if err != nil {
		return err
	}
	targetStart := len(fc.code)
	if err := fc.parseExpr(); err != nil {
		return err
	}
	if isNow || fc.isIdent(fc.peek(), "now") {
		if fc.isIdent(fc.peek(), "now") {
			fc.next()
		} else if !isNow {
			return fc.c.errAt(fc.peek(), "expected 'speed' or 'now'")
		}
		if _, err := fc.expectPunct(";"); err != nil {
			return err
		}
		op := uint32(0x1000C000)
		if isMove {
			op = 0x1000B000
		}
		fc.emit(op, piece, axis)
		return nil
	}
	if _, err := fc.expectKeyword("speed"); err != nil {
		return err
	}
	// Stack order requires speed pushed first, then target.
	targetWords := append([]uint32(nil), fc.code[targetStart:]...)
	fc.code = fc.code[:targetStart]
	if err := fc.parseExpr(); err != nil {
		return err
	}
	fc.emit(targetWords...)
	op := uint32(0x10002000)
	if isMove {
		op = 0x10001000
	}
	fc.emit(op, piece, axis)
	_, err = fc.expectPunct(";")
	return err
}

func (fc *funcCompiler) parseIf() error {
	var endJumps []int
	for {
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		jifWord := fc.emitJumpPlaceholder(0x10066000)
		if err := fc.parseStmt(); err != nil {
			return err
		}
		if fc.isIdent(fc.peek(), "else") {
			fc.next()
			jmpWord := fc.emitJumpPlaceholder(0x10064000)
			endJumps = append(endJumps, jmpWord)
			fc.patchJump(jifWord, len(fc.code))
			if fc.isIdent(fc.peek(), "if") {
				fc.next()
				continue
			}
			if err := fc.parseStmt(); err != nil {
				return err
			}
		} else {
			fc.patchJump(jifWord, len(fc.code))
		}
		break
	}
	for i := len(endJumps) - 1; i >= 0; i-- {
		fc.patchJump(endJumps[i], len(fc.code))
	}
	return nil
}

func (fc *funcCompiler) parseWhile() error {
	loopStart := len(fc.code)
	if _, err := fc.expectPunct("("); err != nil {
		return err
	}
	if err := fc.parseExpr(); err != nil {
		return err
	}
	if _, err := fc.expectPunct(")"); err != nil {
		return err
	}
	jifWord := fc.emitJumpPlaceholder(0x10066000)
	if err := fc.parseStmt(); err != nil {
		return err
	}
	jBack := fc.emitJumpPlaceholder(0x10064000)
	fc.patchJump(jBack, loopStart)
	fc.patchJump(jifWord, len(fc.code))
	return nil
}

func (fc *funcCompiler) parseFor() error {
	if _, err := fc.expectPunct("("); err != nil {
		return err
	}
	if !fc.isPunct(fc.peek(), ";") {
		if fc.isPunct(fc.peek(), "++") || fc.isPunct(fc.peek(), "--") {
			op := fc.next().text
			idTok, err := fc.expectIdent("variable name")
			if err != nil {
				return err
			}
			if err := fc.emitIncDec(idTok, op == "++"); err != nil {
				return err
			}
		} else if err := fc.parseAssignOrIncStmt(); err != nil {
			return err
		}
	}
	if _, err := fc.expectPunct(";"); err != nil {
		return err
	}

	loopStart := len(fc.code)
	jifWord := -1
	if !fc.isPunct(fc.peek(), ";") {
		if err := fc.parseExpr(); err != nil {
			return err
		}
		jifWord = fc.emitJumpPlaceholder(0x10066000)
	}
	if _, err := fc.expectPunct(";"); err != nil {
		return err
	}

	// Capture post-step bytecode by recording tokens or compiling into a temp buffer.
	postStart := len(fc.code)
	if !fc.isPunct(fc.peek(), ")") {
		if fc.isPunct(fc.peek(), "++") || fc.isPunct(fc.peek(), "--") {
			op := fc.next().text
			idTok, err := fc.expectIdent("variable name")
			if err != nil {
				return err
			}
			if err := fc.emitIncDec(idTok, op == "++"); err != nil {
				return err
			}
		} else if err := fc.parseAssignOrIncStmt(); err != nil {
			return err
		}
	}
	postWords := append([]uint32(nil), fc.code[postStart:]...)
	fc.code = fc.code[:postStart]

	if _, err := fc.expectPunct(")"); err != nil {
		return err
	}
	if err := fc.parseStmt(); err != nil {
		return err
	}
	fc.emit(postWords...)
	jBack := fc.emitJumpPlaceholder(0x10064000)
	fc.patchJump(jBack, loopStart)
	if jifWord >= 0 {
		fc.patchJump(jifWord, len(fc.code))
	}
	return nil
}

func (fc *funcCompiler) parseDoWhile() error {
	loopStart := len(fc.code)
	if err := fc.parseStmt(); err != nil {
		return err
	}
	if _, err := fc.expectKeyword("while"); err != nil {
		return err
	}
	if _, err := fc.expectPunct("("); err != nil {
		return err
	}
	if err := fc.parseExpr(); err != nil {
		return err
	}
	if _, err := fc.expectPunct(")"); err != nil {
		return err
	}
	if _, err := fc.expectPunct(";"); err != nil {
		return err
	}
	jifWord := fc.emitJumpPlaceholder(0x10066000)
	jBack := fc.emitJumpPlaceholder(0x10064000)
	fc.patchJump(jBack, loopStart)
	fc.patchJump(jifWord, len(fc.code))
	return nil
}

func (fc *funcCompiler) parseExpr() error {
	if err := fc.enterExpr(fc.peek()); err != nil {
		return err
	}
	defer fc.leaveExpr()
	return fc.parseLogicalOr()
}

func (fc *funcCompiler) parseLogicalOr() error {
	if err := fc.parseLogicalXor(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "||") || fc.isIdent(fc.peek(), "or") {
		fc.next()
		if err := fc.parseLogicalXor(); err != nil {
			return err
		}
		fc.emit(0x10058000)
	}
	return nil
}

func (fc *funcCompiler) parseLogicalXor() error {
	if err := fc.parseLogicalAnd(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "^^") {
		fc.next()
		if err := fc.parseLogicalAnd(); err != nil {
			return err
		}
		fc.emit(0x10059000)
	}
	return nil
}

func (fc *funcCompiler) parseLogicalAnd() error {
	if err := fc.parseBitOr(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "&&") || fc.isIdent(fc.peek(), "and") {
		fc.next()
		if err := fc.parseBitOr(); err != nil {
			return err
		}
		fc.emit(0x10057000)
	}
	return nil
}

func (fc *funcCompiler) parseBitOr() error {
	if err := fc.parseBitXor(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "|") {
		fc.next()
		if err := fc.parseBitXor(); err != nil {
			return err
		}
		fc.emit(0x10036000)
	}
	return nil
}

func (fc *funcCompiler) parseBitXor() error {
	if err := fc.parseBitAnd(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "^") {
		fc.next()
		if err := fc.parseBitAnd(); err != nil {
			return err
		}
		fc.emit(0x10037000)
	}
	return nil
}

func (fc *funcCompiler) parseBitAnd() error {
	if err := fc.parseEq(); err != nil {
		return err
	}
	for fc.isPunct(fc.peek(), "&") {
		fc.next()
		if err := fc.parseEq(); err != nil {
			return err
		}
		fc.emit(0x10035000)
	}
	return nil
}

func (fc *funcCompiler) parseEq() error {
	if err := fc.parseRel(); err != nil {
		return err
	}
	for {
		switch {
		case fc.isPunct(fc.peek(), "=="):
			fc.next()
			if err := fc.parseRel(); err != nil {
				return err
			}
			fc.emit(0x10055000)
		case fc.isPunct(fc.peek(), "!="):
			fc.next()
			if err := fc.parseRel(); err != nil {
				return err
			}
			fc.emit(0x10056000)
		default:
			return nil
		}
	}
}

func (fc *funcCompiler) parseRel() error {
	if err := fc.parseAdd(); err != nil {
		return err
	}
	for {
		switch {
		case fc.isPunct(fc.peek(), "<"):
			fc.next()
			if err := fc.parseAdd(); err != nil {
				return err
			}
			fc.emit(0x10051000)
		case fc.isPunct(fc.peek(), "<="):
			fc.next()
			if err := fc.parseAdd(); err != nil {
				return err
			}
			fc.emit(0x10052000)
		case fc.isPunct(fc.peek(), ">"):
			fc.next()
			if err := fc.parseAdd(); err != nil {
				return err
			}
			fc.emit(0x10053000)
		case fc.isPunct(fc.peek(), ">="):
			fc.next()
			if err := fc.parseAdd(); err != nil {
				return err
			}
			fc.emit(0x10054000)
		case fc.isPunct(fc.peek(), "<<"), fc.isPunct(fc.peek(), ">>"):
			t := fc.peek()
			return fc.c.errAt(t, fmt.Sprintf("bitwise shift operator %q is not supported by COB VM", t.text))
		default:
			return nil
		}
	}
}

func (fc *funcCompiler) parseAdd() error {
	if err := fc.parseMul(); err != nil {
		return err
	}
	for {
		switch {
		case fc.isPunct(fc.peek(), "+"):
			fc.next()
			if err := fc.parseMul(); err != nil {
				return err
			}
			fc.emit(0x10031000)
		case fc.isPunct(fc.peek(), "-"):
			fc.next()
			if err := fc.parseMul(); err != nil {
				return err
			}
			fc.emit(0x10032000)
		default:
			return nil
		}
	}
}

func (fc *funcCompiler) parseMul() error {
	if err := fc.parseUnary(); err != nil {
		return err
	}
	for {
		switch {
		case fc.isPunct(fc.peek(), "*"):
			fc.next()
			if err := fc.parseUnary(); err != nil {
				return err
			}
			fc.emit(0x10033000)
		case fc.isPunct(fc.peek(), "/"):
			fc.next()
			if err := fc.parseUnary(); err != nil {
				return err
			}
			fc.emit(0x10034000)
		case fc.isPunct(fc.peek(), "%"):
			t := fc.peek()
			return fc.c.errAt(t, "modulo operator '%' is not supported by COB VM")
		default:
			return nil
		}
	}
}

func (fc *funcCompiler) parseUnary() error {
	t := fc.peek()
	if fc.isPunct(t, "!") || fc.isIdent(t, "not") {
		if err := fc.enterExpr(t); err != nil {
			return err
		}
		defer fc.leaveExpr()
		fc.next()
		if err := fc.parseUnary(); err != nil {
			return err
		}
		fc.emit(0x1005A000)
		return nil
	}
	if fc.isPunct(t, "~") {
		if err := fc.enterExpr(t); err != nil {
			return err
		}
		defer fc.leaveExpr()
		fc.next()
		if err := fc.parseUnary(); err != nil {
			return err
		}
		fc.emit(0x10038000)
		return nil
	}
	if fc.isPunct(t, "+") {
		if err := fc.enterExpr(t); err != nil {
			return err
		}
		defer fc.leaveExpr()
		fc.next()
		return fc.parseUnary()
	}
	if fc.isPunct(t, "-") {
		fc.next()
		if fc.peek().kind == ppTokNumber {
			numTok := fc.next()
			v, err := parseScaledLiteral(numTok.text, -1, 1, 1)
			if err != nil {
				return fc.c.errAt(numTok, err.Error())
			}
			fc.emitPushConst(v)
			return nil
		}
		if err := fc.enterExpr(t); err != nil {
			return err
		}
		defer fc.leaveExpr()
		fc.emitPushConst(0)
		if err := fc.parseUnary(); err != nil {
			return err
		}
		fc.emit(0x10032000)
		return nil
	}
	return fc.parsePrimary()
}

func (fc *funcCompiler) parsePrimary() error {
	t := fc.peek()
	if fc.isPunct(t, "(") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		_, err := fc.expectPunct(")")
		return err
	}
	if fc.isPunct(t, "<") {
		return fc.parseScaledBracketed("<", ">", 65536, 360)
	}
	if fc.isPunct(t, "[") {
		return fc.parseScaledBracketed("[", "]", 163840, 1)
	}
	if t.kind == ppTokNumber {
		fc.next()
		v, err := parseScaledLiteral(t.text, 1, 1, 1)
		if err != nil {
			return fc.c.errAt(t, err.Error())
		}
		fc.emitPushConst(v)
		return nil
	}
	if fc.isIdent(t, "true") {
		fc.next()
		fc.emitPushConst(1)
		return nil
	}
	if fc.isIdent(t, "false") {
		fc.next()
		fc.emitPushConst(0)
		return nil
	}
	if fc.isIdent(t, "rand") {
		fc.next()
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(","); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		fc.emit(0x10041000)
		return nil
	}
	if fc.isIdent(t, "get") {
		fc.next()
		if err := fc.parseGetPortExpr(); err != nil {
			return err
		}
		if fc.isPunct(fc.peek(), "(") {
			fc.next()
			argc := 0
			if !fc.isPunct(fc.peek(), ")") {
				for {
					if argc >= 4 {
						return fc.c.errAt(fc.peek(), "get(...) accepts at most 4 arguments")
					}
					if err := fc.parseExpr(); err != nil {
						return err
					}
					argc++
					if fc.isPunct(fc.peek(), ",") {
						fc.next()
						continue
					}
					break
				}
			}
			if _, err := fc.expectPunct(")"); err != nil {
				return err
			}
			for argc < 4 {
				fc.emitPushConst(0)
				argc++
			}
			fc.emit(0x10043000)
			return nil
		}
		fc.emit(0x10042000)
		return nil
	}
	if fc.isIdent(t, "__cargo_contains") {
		fc.next()
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		if err := fc.parseExpr(); err != nil {
			return err
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		fc.emit(0x10044000)
		return nil
	}
	if fc.isIdent(t, "__carrier_identity") {
		fc.next()
		if _, err := fc.expectPunct("("); err != nil {
			return err
		}
		if _, err := fc.expectPunct(")"); err != nil {
			return err
		}
		fc.emit(0x10045000)
		return nil
	}
	if fc.isIdent(t, "play-sound") || fc.isIdent(t, "mission-command") {
		return fc.c.errAt(t, fmt.Sprintf("TAK-only opcode %q is not supported in Total Annihilation COB v4", t.text))
	}
	if t.kind == ppTokIdent {
		fc.next()
		low := strings.ToLower(t.text)
		if idx, ok := fc.localByLow[low]; ok {
			fc.emit(0x10021002, uint32(idx))
			return nil
		}
		if idx, ok := fc.c.staticByLow[low]; ok {
			fc.emit(0x10021004, uint32(idx))
			return nil
		}
		if idx, ok := fc.c.pieceByName[low]; ok {
			fc.emitPushConst(int32(idx))
			return nil
		}
		return fc.c.errAt(t, fmt.Sprintf("undeclared identifier %q", t.text))
	}
	return fc.c.errAt(t, fmt.Sprintf("unexpected token %q in expression", tokDesc(t)))
}

func (fc *funcCompiler) parseSignedInt32(msg string) (int32, error) {
	sign := int64(1)
	if fc.isPunct(fc.peek(), "-") {
		sign = -1
		fc.next()
	} else if fc.isPunct(fc.peek(), "+") {
		fc.next()
	}
	tok := fc.peek()
	if tok.kind != ppTokNumber {
		return 0, fc.c.errAt(tok, msg)
	}
	fc.next()
	v, err := parseScaledLiteral(tok.text, sign, 1, 1)
	if err != nil {
		return 0, fc.c.errAt(tok, err.Error())
	}
	return v, nil
}

func (fc *funcCompiler) parseGetPortExpr() error {
	t := fc.peek()
	if err := fc.enterExpr(t); err != nil {
		return err
	}
	defer fc.leaveExpr()
	if fc.isPunct(t, "(") {
		fc.next()
		if err := fc.parseExpr(); err != nil {
			return err
		}
		_, err := fc.expectPunct(")")
		return err
	}
	return fc.parsePrimary()
}

func (fc *funcCompiler) parseScaledBracketed(openCh, closeCh string, numScale, denScale int64) error {
	openTok, err := fc.expectPunct(openCh)
	if err != nil {
		return err
	}
	sign := int64(1)
	if fc.isPunct(fc.peek(), "-") {
		sign = -1
		fc.next()
	} else if fc.isPunct(fc.peek(), "+") {
		fc.next()
	}
	numTok := fc.peek()
	if numTok.kind != ppTokNumber {
		return fc.c.errAt(numTok, fmt.Sprintf("expected numeric literal inside %s...%s, got %q", openCh, closeCh, tokDesc(numTok)))
	}
	fc.next()
	if _, err := fc.expectPunct(closeCh); err != nil {
		return fc.c.errAt(openTok, fmt.Sprintf("missing %q for %s literal", closeCh, openCh))
	}
	v, err := parseScaledLiteral(numTok.text, sign, numScale, denScale)
	if err != nil {
		return fc.c.errAt(numTok, err.Error())
	}
	fc.emitPushConst(v)
	return nil
}

// parseScaledLiteral parses decimal or hex literals without any float64.
// For decimals, returns trunc((sign * value * numScale) / denScale).
func parseScaledLiteral(raw string, sign, numScale, denScale int64) (int32, error) {
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		u, err := strconv.ParseUint(raw[2:], 16, 32)
		if err != nil {
			return 0, fmt.Errorf("hex literal %q out of 32-bit range: %w", raw, err)
		}
		if numScale == 1 && denScale == 1 {
			if sign < 0 {
				return -int32(u), nil
			}
			return int32(u), nil
		}
		num := new(big.Int).SetUint64(u)
		if sign < 0 {
			num.Neg(num)
		}
		num.Mul(num, big.NewInt(numScale))
		num.Quo(num, big.NewInt(denScale))
		v := num.Int64()
		if !num.IsInt64() || v < -2147483648 || v > 2147483647 {
			return 0, fmt.Errorf("scaled literal %q out of int32 range", raw)
		}
		return int32(v), nil
	}

	intStr := raw
	fracStr := ""
	if dot := strings.IndexByte(raw, '.'); dot >= 0 {
		intStr = raw[:dot]
		fracStr = raw[dot+1:]
	}
	if intStr == "" {
		intStr = "0"
	}
	if numScale == 1 && denScale == 1 && fracStr == "" {
		if sign > 0 {
			u, err := strconv.ParseUint(intStr, 10, 32)
			if err == nil {
				return int32(u), nil
			}
		} else {
			v, err := strconv.ParseInt("-"+intStr, 10, 32)
			if err == nil {
				return int32(v), nil
			}
		}
		return 0, fmt.Errorf("integer literal %q out of 32-bit range", raw)
	}

	combined := intStr + fracStr
	num, ok := new(big.Int).SetString(combined, 10)
	if !ok {
		return 0, fmt.Errorf("invalid numeric literal %q", raw)
	}
	if sign < 0 {
		num.Neg(num)
	}
	num.Mul(num, big.NewInt(numScale))

	den := big.NewInt(denScale)
	if len(fracStr) > 0 {
		pow10 := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(fracStr))), nil)
		den.Mul(den, pow10)
	}
	num.Quo(num, den)
	if !num.IsInt64() {
		return 0, fmt.Errorf("scaled literal %q out of int32 range", raw)
	}
	v := num.Int64()
	if v < -2147483648 || v > 2147483647 {
		return 0, fmt.Errorf("scaled literal %q out of int32 range", raw)
	}
	return int32(v), nil
}
