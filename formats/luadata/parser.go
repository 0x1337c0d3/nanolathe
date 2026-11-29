package luadata

import "fmt"

type block struct {
	stmts []stmt
}

type stmt interface {
	stmtPos() (int, int)
}

type stmtEmpty struct{ line, col int }
type stmtDo struct {
	line, col int
	body      *block
}
type stmtAssign struct {
	line, col int
	targets   []expr
	values    []expr
}
type localDecl struct {
	name    string
	isConst bool
}
type stmtLocal struct {
	line, col int
	decls     []localDecl
	values    []expr
}
type stmtCall struct {
	line, col int
	call      *exprCall
}
type stmtWhile struct {
	line, col int
	cond      expr
	body      *block
}
type stmtRepeat struct {
	line, col int
	body      *block
	cond      expr
}
type ifBranch struct {
	cond expr
	body *block
}
type stmtIf struct {
	line, col int
	branches  []ifBranch
	elseBody  *block
}
type stmtForNum struct {
	line, col int
	varName   string
	start     expr
	limit     expr
	step      expr
	body      *block
}
type stmtForIn struct {
	line, col int
	names     []string
	iters     []expr
	body      *block
}
type stmtFuncDecl struct {
	line, col  int
	isLocal    bool
	target     []string
	isMethod   bool
	methodName string
	fn         *exprFunc
}
type stmtReturn struct {
	line, col int
	values    []expr
}
type stmtBreak struct{ line, col int }

func (s *stmtEmpty) stmtPos() (int, int)    { return s.line, s.col }
func (s *stmtDo) stmtPos() (int, int)       { return s.line, s.col }
func (s *stmtAssign) stmtPos() (int, int)   { return s.line, s.col }
func (s *stmtLocal) stmtPos() (int, int)    { return s.line, s.col }
func (s *stmtCall) stmtPos() (int, int)     { return s.line, s.col }
func (s *stmtWhile) stmtPos() (int, int)    { return s.line, s.col }
func (s *stmtRepeat) stmtPos() (int, int)   { return s.line, s.col }
func (s *stmtIf) stmtPos() (int, int)       { return s.line, s.col }
func (s *stmtForNum) stmtPos() (int, int)   { return s.line, s.col }
func (s *stmtForIn) stmtPos() (int, int)    { return s.line, s.col }
func (s *stmtFuncDecl) stmtPos() (int, int) { return s.line, s.col }
func (s *stmtReturn) stmtPos() (int, int)   { return s.line, s.col }
func (s *stmtBreak) stmtPos() (int, int)    { return s.line, s.col }

type expr interface {
	exprPos() (int, int)
}

type exprNil struct{ line, col int }
type exprBool struct {
	line, col int
	val       bool
}
type exprInt struct {
	line, col int
	val       int64
}
type exprFloat struct {
	line, col int
	val       float64
}
type exprString struct {
	line, col int
	val       string
}
type exprVararg struct{ line, col int }
type exprIdent struct {
	line, col int
	name      string
}
type exprParen struct {
	line, col int
	inner     expr
}
type tableFieldKind uint8

const (
	fieldPositional tableFieldKind = iota
	fieldNamed
	fieldIndexed
)

type tableField struct {
	kind tableFieldKind
	line int
	col  int
	key  expr
	val  expr
}
type exprTable struct {
	line, col int
	fields    []tableField
}
type exprFunc struct {
	line, col int
	name      string
	params    []string
	hasVararg bool
	body      *block
}
type exprUnary struct {
	line, col int
	op        tokenKind
	rhs       expr
}
type exprBinary struct {
	line, col int
	op        tokenKind
	lhs       expr
	rhs       expr
}
type exprIndex struct {
	line, col int
	base      expr
	key       expr
}
type exprCall struct {
	line, col  int
	fn         expr
	args       []expr
	isMethod   bool
	methodName string
}

func (e *exprNil) exprPos() (int, int)    { return e.line, e.col }
func (e *exprBool) exprPos() (int, int)   { return e.line, e.col }
func (e *exprInt) exprPos() (int, int)    { return e.line, e.col }
func (e *exprFloat) exprPos() (int, int)  { return e.line, e.col }
func (e *exprString) exprPos() (int, int) { return e.line, e.col }
func (e *exprVararg) exprPos() (int, int) { return e.line, e.col }
func (e *exprIdent) exprPos() (int, int)  { return e.line, e.col }
func (e *exprParen) exprPos() (int, int)  { return e.line, e.col }
func (e *exprTable) exprPos() (int, int)  { return e.line, e.col }
func (e *exprFunc) exprPos() (int, int)   { return e.line, e.col }
func (e *exprUnary) exprPos() (int, int)  { return e.line, e.col }
func (e *exprBinary) exprPos() (int, int) { return e.line, e.col }
func (e *exprIndex) exprPos() (int, int)  { return e.line, e.col }
func (e *exprCall) exprPos() (int, int)   { return e.line, e.col }

type parser struct {
	lex       *lexer
	cur       token
	peekTok   token
	hasPeek   bool
	loopDepth int
	isVararg  bool
	depth     int
	maxDepth  int
}

func parseChunk(src []byte, path string, maxDepth int) (*block, error) {
	if maxDepth <= 0 {
		maxDepth = 256
	}
	p := &parser{
		lex:      newLexer(src, path),
		isVararg: true,
		maxDepth: maxDepth,
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	b, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	if p.cur.kind != tokEOF {
		return nil, p.syntaxErr(p.cur.line, p.cur.col, fmt.Sprintf("unexpected symbol near %s", tokenDesc(p.cur)))
	}
	return b, nil
}

func tokenDesc(t token) string {
	switch t.kind {
	case tokEOF:
		return "<eof>"
	case tokIdent:
		return t.str
	case tokString:
		return "<string>"
	case tokInt, tokFloat:
		return "<number>"
	default:
		if t.str != "" {
			return t.str
		}
		return "token"
	}
}

func (p *parser) syntaxErr(line, col int, msg string) error {
	return p.lex.syntaxErr(line, col, msg)
}

func (p *parser) advance() error {
	if p.hasPeek {
		p.cur = p.peekTok
		p.hasPeek = false
		return nil
	}
	tok, err := p.lex.nextToken()
	if err != nil {
		return err
	}
	p.cur = tok
	return nil
}

func (p *parser) peek() (token, error) {
	if !p.hasPeek {
		tok, err := p.lex.nextToken()
		if err != nil {
			return token{}, err
		}
		p.peekTok = tok
		p.hasPeek = true
	}
	return p.peekTok, nil
}

func (p *parser) expect(kind tokenKind, what string) (token, error) {
	if p.cur.kind != kind {
		return token{}, p.syntaxErr(p.cur.line, p.cur.col, fmt.Sprintf("expected %s near %s", what, tokenDesc(p.cur)))
	}
	tok := p.cur
	if err := p.advance(); err != nil {
		return token{}, err
	}
	return tok, nil
}

func (p *parser) enterDepth() error {
	p.depth++
	if p.depth > p.maxDepth {
		return &Error{
			Kind:        ErrLimit,
			LogicalPath: p.lex.path,
			Line:        p.cur.line,
			Column:      p.cur.col,
			Snippet:     extractSnippet(p.lex.src, p.cur.line),
			Msg:         "syntax nesting depth limit exceeded",
		}
	}
	return nil
}

func (p *parser) leaveDepth() {
	p.depth--
}

func isBlockFollow(k tokenKind) bool {
	switch k {
	case tokEOF, tokEnd, tokElse, tokElseif, tokUntil:
		return true
	default:
		return false
	}
}

func (p *parser) parseBlock() (*block, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.leaveDepth()

	b := &block{}
	for !isBlockFollow(p.cur.kind) {
		if p.cur.kind == tokReturn {
			s, err := p.parseReturn()
			if err != nil {
				return nil, err
			}
			b.stmts = append(b.stmts, s)
			break
		}
		s, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		b.stmts = append(b.stmts, s)
	}
	return b, nil
}

func (p *parser) parseStmt() (stmt, error) {
	tok := p.cur
	switch tok.kind {
	case tokSemi:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &stmtEmpty{line: tok.line, col: tok.col}, nil
	case tokDo:
		if err := p.advance(); err != nil {
			return nil, err
		}
		body, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokEnd, "'end'"); err != nil {
			return nil, err
		}
		return &stmtDo{line: tok.line, col: tok.col, body: body}, nil
	case tokWhile:
		return p.parseWhile()
	case tokRepeat:
		return p.parseRepeat()
	case tokIf:
		return p.parseIf()
	case tokFor:
		return p.parseFor()
	case tokFunction:
		return p.parseFuncStmt(false)
	case tokLocal:
		return p.parseLocal()
	case tokBreak:
		if p.loopDepth == 0 {
			return nil, p.syntaxErr(tok.line, tok.col, "break outside loop")
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &stmtBreak{line: tok.line, col: tok.col}, nil
	case tokGoto, tokDblColon:
		return nil, p.syntaxErr(tok.line, tok.col, "goto and labels are not supported in luadata")
	default:
		return p.parseExprStmt()
	}
}

func (p *parser) parseReturn() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	var values []expr
	if !isBlockFollow(p.cur.kind) && p.cur.kind != tokSemi {
		var err error
		values, err = p.parseExprList()
		if err != nil {
			return nil, err
		}
	}
	if p.cur.kind == tokSemi {
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	return &stmtReturn{line: tok.line, col: tok.col, values: values}, nil
}

func (p *parser) parseWhile() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokDo, "'do'"); err != nil {
		return nil, err
	}
	p.loopDepth++
	body, err := p.parseBlock()
	p.loopDepth--
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokEnd, "'end'"); err != nil {
		return nil, err
	}
	return &stmtWhile{line: tok.line, col: tok.col, cond: cond, body: body}, nil
}

func (p *parser) parseRepeat() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	p.loopDepth++
	body, err := p.parseBlock()
	p.loopDepth--
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokUntil, "'until'"); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &stmtRepeat{line: tok.line, col: tok.col, body: body, cond: cond}, nil
}

func (p *parser) parseIf() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokThen, "'then'"); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	branches := []ifBranch{{cond: cond, body: body}}
	for p.cur.kind == tokElseif {
		if err := p.advance(); err != nil {
			return nil, err
		}
		eCond, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokThen, "'then'"); err != nil {
			return nil, err
		}
		eBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		branches = append(branches, ifBranch{cond: eCond, body: eBody})
	}
	var elseBody *block
	if p.cur.kind == tokElse {
		if err := p.advance(); err != nil {
			return nil, err
		}
		elseBody, err = p.parseBlock()
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(tokEnd, "'end'"); err != nil {
		return nil, err
	}
	return &stmtIf{line: tok.line, col: tok.col, branches: branches, elseBody: elseBody}, nil
}

func (p *parser) parseFor() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	firstName, err := p.expect(tokIdent, "identifier")
	if err != nil {
		return nil, err
	}
	if p.cur.kind == tokAssign {
		if err := p.advance(); err != nil {
			return nil, err
		}
		start, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokComma, "','"); err != nil {
			return nil, err
		}
		limit, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		var step expr
		if p.cur.kind == tokComma {
			if err := p.advance(); err != nil {
				return nil, err
			}
			step, err = p.parseExpr()
			if err != nil {
				return nil, err
			}
		}
		if _, err := p.expect(tokDo, "'do'"); err != nil {
			return nil, err
		}
		p.loopDepth++
		body, err := p.parseBlock()
		p.loopDepth--
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokEnd, "'end'"); err != nil {
			return nil, err
		}
		return &stmtForNum{
			line: tok.line, col: tok.col,
			varName: firstName.str,
			start:   start, limit: limit, step: step,
			body: body,
		}, nil
	}

	names := []string{firstName.str}
	for p.cur.kind == tokComma {
		if err := p.advance(); err != nil {
			return nil, err
		}
		n, err := p.expect(tokIdent, "identifier")
		if err != nil {
			return nil, err
		}
		names = append(names, n.str)
	}
	if _, err := p.expect(tokIn, "'in'"); err != nil {
		return nil, err
	}
	iters, err := p.parseExprList()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokDo, "'do'"); err != nil {
		return nil, err
	}
	p.loopDepth++
	body, err := p.parseBlock()
	p.loopDepth--
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokEnd, "'end'"); err != nil {
		return nil, err
	}
	return &stmtForIn{
		line: tok.line, col: tok.col,
		names: names, iters: iters, body: body,
	}, nil
}

func (p *parser) parseLocal() (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.cur.kind == tokFunction {
		return p.parseFuncStmt(true)
	}
	var decls []localDecl
	for {
		nameTok, err := p.expect(tokIdent, "identifier")
		if err != nil {
			return nil, err
		}
		isConst := false
		if p.cur.kind == tokLt {
			if err := p.advance(); err != nil {
				return nil, err
			}
			attrTok, err := p.expect(tokIdent, "attribute name")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokGt, "'>'"); err != nil {
				return nil, err
			}
			if attrTok.str == "const" {
				isConst = true
			} else if attrTok.str == "close" {
				return nil, p.syntaxErr(attrTok.line, attrTok.col, "<close> attribute is not supported in luadata")
			} else {
				return nil, p.syntaxErr(attrTok.line, attrTok.col, fmt.Sprintf("unknown attribute %q", attrTok.str))
			}
		}
		decls = append(decls, localDecl{name: nameTok.str, isConst: isConst})
		if p.cur.kind != tokComma {
			break
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	var values []expr
	if p.cur.kind == tokAssign {
		if err := p.advance(); err != nil {
			return nil, err
		}
		var err error
		values, err = p.parseExprList()
		if err != nil {
			return nil, err
		}
	}
	return &stmtLocal{line: tok.line, col: tok.col, decls: decls, values: values}, nil
}

func (p *parser) parseFuncStmt(isLocal bool) (stmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	nameTok, err := p.expect(tokIdent, "function name")
	if err != nil {
		return nil, err
	}
	if isLocal {
		fn, err := p.parseFuncBody(nameTok.str, false, tok.line, tok.col)
		if err != nil {
			return nil, err
		}
		return &stmtFuncDecl{
			line: tok.line, col: tok.col,
			isLocal: true,
			target:  []string{nameTok.str},
			fn:      fn,
		}, nil
	}
	target := []string{nameTok.str}
	for p.cur.kind == tokDot {
		if err := p.advance(); err != nil {
			return nil, err
		}
		fieldTok, err := p.expect(tokIdent, "identifier")
		if err != nil {
			return nil, err
		}
		target = append(target, fieldTok.str)
	}
	isMethod := false
	methodName := ""
	if p.cur.kind == tokColon {
		isMethod = true
		if err := p.advance(); err != nil {
			return nil, err
		}
		mTok, err := p.expect(tokIdent, "method name")
		if err != nil {
			return nil, err
		}
		methodName = mTok.str
	}
	dispName := target[len(target)-1]
	if isMethod {
		dispName = methodName
	}
	fn, err := p.parseFuncBody(dispName, isMethod, tok.line, tok.col)
	if err != nil {
		return nil, err
	}
	return &stmtFuncDecl{
		line: tok.line, col: tok.col,
		target:     target,
		isMethod:   isMethod,
		methodName: methodName,
		fn:         fn,
	}, nil
}

func (p *parser) parseFuncBody(name string, implicitSelf bool, line, col int) (*exprFunc, error) {
	if _, err := p.expect(tokLParen, "'('"); err != nil {
		return nil, err
	}
	var params []string
	if implicitSelf {
		params = append(params, "self")
	}
	hasVararg := false
	if p.cur.kind != tokRParen {
		for {
			if p.cur.kind == tokVararg {
				hasVararg = true
				if err := p.advance(); err != nil {
					return nil, err
				}
				break
			}
			paramTok, err := p.expect(tokIdent, "parameter name or '...'")
			if err != nil {
				return nil, err
			}
			params = append(params, paramTok.str)
			if p.cur.kind != tokComma {
				break
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
		}
	}
	if _, err := p.expect(tokRParen, "')'"); err != nil {
		return nil, err
	}
	savedLoop := p.loopDepth
	savedVararg := p.isVararg
	p.loopDepth = 0
	p.isVararg = hasVararg
	body, err := p.parseBlock()
	p.loopDepth = savedLoop
	p.isVararg = savedVararg
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokEnd, "'end'"); err != nil {
		return nil, err
	}
	return &exprFunc{
		line: line, col: col,
		name:      name,
		params:    params,
		hasVararg: hasVararg,
		body:      body,
	}, nil
}

func isAssignable(e expr) bool {
	switch e.(type) {
	case *exprIdent, *exprIndex:
		return true
	default:
		return false
	}
}

func (p *parser) parseExprStmt() (stmt, error) {
	line, col := p.cur.line, p.cur.col
	first, err := p.parseSuffixedExpr()
	if err != nil {
		return nil, err
	}
	if call, ok := first.(*exprCall); ok && p.cur.kind != tokComma && p.cur.kind != tokAssign {
		return &stmtCall{line: line, col: col, call: call}, nil
	}
	if !isAssignable(first) {
		return nil, p.syntaxErr(line, col, "syntax error: expected assignment or function call")
	}
	targets := []expr{first}
	for p.cur.kind == tokComma {
		if err := p.advance(); err != nil {
			return nil, err
		}
		tLine, tCol := p.cur.line, p.cur.col
		next, err := p.parseSuffixedExpr()
		if err != nil {
			return nil, err
		}
		if !isAssignable(next) {
			return nil, p.syntaxErr(tLine, tCol, "invalid assignment target")
		}
		targets = append(targets, next)
	}
	if _, err := p.expect(tokAssign, "'='"); err != nil {
		return nil, err
	}
	values, err := p.parseExprList()
	if err != nil {
		return nil, err
	}
	return &stmtAssign{line: line, col: col, targets: targets, values: values}, nil
}

func (p *parser) parseExprList() ([]expr, error) {
	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	list := []expr{first}
	for p.cur.kind == tokComma {
		if err := p.advance(); err != nil {
			return nil, err
		}
		next, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		list = append(list, next)
	}
	return list, nil
}

func (p *parser) parseExpr() (expr, error) {
	return p.parseSubExpr(0)
}

func binaryPrec(k tokenKind) (left, right int, ok bool) {
	switch k {
	case tokOr:
		return 1, 1, true
	case tokAnd:
		return 2, 2, true
	case tokLt, tokGt, tokLe, tokGe, tokNe, tokEq:
		return 3, 3, true
	case tokPipe:
		return 4, 4, true
	case tokTilde:
		return 5, 5, true
	case tokAmp:
		return 6, 6, true
	case tokShl, tokShr:
		return 7, 7, true
	case tokConcat:
		return 9, 8, true // right-associative
	case tokPlus, tokMinus:
		return 10, 10, true
	case tokStar, tokSlash, tokFloorDiv, tokPercent:
		return 11, 11, true
	case tokCaret:
		return 14, 13, true // right-associative, binds tighter than unary (12)
	default:
		return 0, 0, false
	}
}

func isUnaryOp(k tokenKind) bool {
	switch k {
	case tokNot, tokHash, tokMinus, tokTilde:
		return true
	default:
		return false
	}
}

func (p *parser) parseSubExpr(minPrec int) (expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.leaveDepth()
	var lhs expr
	var err error
	if isUnaryOp(p.cur.kind) {
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		rhs, err := p.parseSubExpr(12)
		if err != nil {
			return nil, err
		}
		lhs = &exprUnary{line: tok.line, col: tok.col, op: tok.kind, rhs: rhs}
	} else {
		lhs, err = p.parseSimpleExpr()
		if err != nil {
			return nil, err
		}
	}

	for {
		lPrec, rPrec, ok := binaryPrec(p.cur.kind)
		if !ok || lPrec < minPrec {
			break
		}
		opTok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		rhs, err := p.parseSubExpr(rPrec)
		if err != nil {
			return nil, err
		}
		lhs = &exprBinary{line: opTok.line, col: opTok.col, op: opTok.kind, lhs: lhs, rhs: rhs}
	}
	return lhs, nil
}

func (p *parser) parseSimpleExpr() (expr, error) {
	tok := p.cur
	switch tok.kind {
	case tokNil:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprNil{line: tok.line, col: tok.col}, nil
	case tokTrue:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprBool{line: tok.line, col: tok.col, val: true}, nil
	case tokFalse:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprBool{line: tok.line, col: tok.col, val: false}, nil
	case tokInt:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprInt{line: tok.line, col: tok.col, val: tok.iVal}, nil
	case tokFloat:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprFloat{line: tok.line, col: tok.col, val: tok.fVal}, nil
	case tokString:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprString{line: tok.line, col: tok.col, val: tok.str}, nil
	case tokVararg:
		if !p.isVararg {
			return nil, p.syntaxErr(tok.line, tok.col, "cannot use '...' outside a vararg function")
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &exprVararg{line: tok.line, col: tok.col}, nil
	case tokLBrace:
		return p.parseTable()
	case tokFunction:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return p.parseFuncBody("anonymous", false, tok.line, tok.col)
	default:
		return p.parseSuffixedExpr()
	}
}

func (p *parser) parseSuffixedExpr() (expr, error) {
	tok := p.cur
	var base expr
	switch tok.kind {
	case tokIdent:
		if err := p.advance(); err != nil {
			return nil, err
		}
		base = &exprIdent{line: tok.line, col: tok.col, name: tok.str}
	case tokLParen:
		if err := p.advance(); err != nil {
			return nil, err
		}
		inner, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen, "')'"); err != nil {
			return nil, err
		}
		base = &exprParen{line: tok.line, col: tok.col, inner: inner}
	default:
		return nil, p.syntaxErr(tok.line, tok.col, fmt.Sprintf("unexpected symbol near %s", tokenDesc(tok)))
	}

	for {
		switch p.cur.kind {
		case tokDot:
			opTok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			fieldTok, err := p.expect(tokIdent, "field name")
			if err != nil {
				return nil, err
			}
			base = &exprIndex{
				line: opTok.line, col: opTok.col,
				base: base,
				key:  &exprString{line: fieldTok.line, col: fieldTok.col, val: fieldTok.str},
			}
		case tokLBracket:
			opTok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			key, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokRBracket, "']'"); err != nil {
				return nil, err
			}
			base = &exprIndex{line: opTok.line, col: opTok.col, base: base, key: key}
		case tokColon:
			opTok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			mTok, err := p.expect(tokIdent, "method name")
			if err != nil {
				return nil, err
			}
			args, err := p.parseCallArgs()
			if err != nil {
				return nil, err
			}
			base = &exprCall{
				line: opTok.line, col: opTok.col,
				fn: base, args: args,
				isMethod: true, methodName: mTok.str,
			}
		case tokLParen, tokLBrace, tokString:
			opTok := p.cur
			args, err := p.parseCallArgs()
			if err != nil {
				return nil, err
			}
			base = &exprCall{line: opTok.line, col: opTok.col, fn: base, args: args}
		default:
			return base, nil
		}
	}
}

func (p *parser) parseCallArgs() ([]expr, error) {
	switch p.cur.kind {
	case tokLParen:
		if err := p.advance(); err != nil {
			return nil, err
		}
		var args []expr
		if p.cur.kind != tokRParen {
			var err error
			args, err = p.parseExprList()
			if err != nil {
				return nil, err
			}
		}
		if _, err := p.expect(tokRParen, "')'"); err != nil {
			return nil, err
		}
		return args, nil
	case tokLBrace:
		tbl, err := p.parseTable()
		if err != nil {
			return nil, err
		}
		return []expr{tbl}, nil
	case tokString:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return []expr{&exprString{line: tok.line, col: tok.col, val: tok.str}}, nil
	default:
		return nil, p.syntaxErr(p.cur.line, p.cur.col, "function arguments expected")
	}
}

func (p *parser) parseTable() (expr, error) {
	tok := p.cur
	if _, err := p.expect(tokLBrace, "'{'"); err != nil {
		return nil, err
	}
	var fields []tableField
	for p.cur.kind != tokRBrace {
		fLine, fCol := p.cur.line, p.cur.col
		switch {
		case p.cur.kind == tokLBracket:
			if err := p.advance(); err != nil {
				return nil, err
			}
			key, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokRBracket, "']'"); err != nil {
				return nil, err
			}
			if _, err := p.expect(tokAssign, "'='"); err != nil {
				return nil, err
			}
			val, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			fields = append(fields, tableField{kind: fieldIndexed, line: fLine, col: fCol, key: key, val: val})
		case p.cur.kind == tokIdent:
			nxt, err := p.peek()
			if err != nil {
				return nil, err
			}
			if nxt.kind == tokAssign {
				nameTok := p.cur
				if err := p.advance(); err != nil {
					return nil, err
				}
				if err := p.advance(); err != nil { // consume '='
					return nil, err
				}
				val, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				fields = append(fields, tableField{
					kind: fieldNamed, line: fLine, col: fCol,
					key: &exprString{line: nameTok.line, col: nameTok.col, val: nameTok.str},
					val: val,
				})
			} else {
				val, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				fields = append(fields, tableField{kind: fieldPositional, line: fLine, col: fCol, val: val})
			}
		default:
			val, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			fields = append(fields, tableField{kind: fieldPositional, line: fLine, col: fCol, val: val})
		}

		if p.cur.kind == tokComma || p.cur.kind == tokSemi {
			if err := p.advance(); err != nil {
				return nil, err
			}
		} else if p.cur.kind != tokRBrace {
			return nil, p.syntaxErr(p.cur.line, p.cur.col, fmt.Sprintf("expected ',' or '}' near %s", tokenDesc(p.cur)))
		}
	}
	if _, err := p.expect(tokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &exprTable{line: tok.line, col: tok.col, fields: fields}, nil
}
