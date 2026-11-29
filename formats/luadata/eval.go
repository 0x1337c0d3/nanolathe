package luadata

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// EvalOptions configures EvalWithOptions.
type EvalOptions struct {
	Limits  Limits
	Globals *Table
}

type localVar struct {
	name    string
	cell    *upvalueCell
	isConst bool
}

type upvalueCell struct {
	val Value
}

type envFrame struct {
	parent *envFrame
	lv     localVar
}

func (f *envFrame) lookup(name string) (*localVar, bool) {
	for cur := f; cur != nil; cur = cur.parent {
		if cur.lv.cell != nil && cur.lv.name == name {
			return &cur.lv, true
		}
	}
	return nil, false
}

func (f *envFrame) declare(name string, val Value, isConst bool) *envFrame {
	return &envFrame{
		parent: f,
		lv: localVar{
			name:    name,
			cell:    &upvalueCell{val: val},
			isConst: isConst,
		},
	}
}

type flowKind uint8

const (
	flowNone flowKind = iota
	flowBreak
	flowReturn
)

type evalState struct {
	limits       Limits
	steps        int
	allocCells   int
	callDepth    int
	totalBytes   int
	fs           vfs.FSOps
	globals      *Table
	loaded       *Table
	loadingStack []string
	curPath      string
	curSrc       []byte
}

// Eval evaluates a Lua data chunk from src under the provided limits.
func Eval(src []byte, logicalPath string, fs vfs.FSOps, limits Limits) (Value, error) {
	if err := limits.Validate(); err != nil {
		return Nil(), WithContext(fs, err, logicalPath)
	}
	v, _, err := evalInternalWithDeps(src, logicalPath, fs, EvalOptions{Limits: limits})
	return v, err
}

// EvalFS reads logicalPath from fs (enforcing limits.MaxBytes) and evaluates it.
func EvalFS(fs vfs.FSOps, logicalPath string, limits Limits) (Value, error) {
	if err := limits.Validate(); err != nil {
		return Nil(), WithContext(fs, err, logicalPath)
	}
	return EvalFSWithOptions(fs, logicalPath, EvalOptions{Limits: limits})
}

// EvalFSWithOptions reads logicalPath from fs (enforcing opts.Limits.MaxBytes)
// and evaluates it with opts. Zero Limits defaults to DefaultLimits().
func EvalFSWithOptions(fs vfs.FSOps, logicalPath string, opts EvalOptions) (Value, error) {
	v, _, err := EvalFSWithDeps(fs, logicalPath, opts)
	return v, err
}

// EvalFSWithDeps reads logicalPath from fs and evaluates it with opts, also
// returning the logical paths of all `require`d sub-modules in deterministic
// evaluation order.
func EvalFSWithDeps(fs vfs.FSOps, logicalPath string, opts EvalOptions) (Value, []string, error) {
	if opts.Limits == (Limits{}) {
		opts.Limits = DefaultLimits()
	} else if err := opts.Limits.Validate(); err != nil {
		return Nil(), nil, WithContext(fs, err, logicalPath)
	}
	if fs == nil {
		return Nil(), nil, &Error{
			Kind:        ErrIO,
			LogicalPath: logicalPath,
			Msg:         "nil VFS provided to EvalFS",
		}
	}
	src, err := fs.ReadFileLimit(logicalPath, int64(opts.Limits.MaxBytes))
	if err != nil {
		if errors.Is(err, vfs.ErrTooLarge) {
			return Nil(), nil, WithContext(fs, &Error{
				Kind:        ErrLimit,
				LogicalPath: logicalPath,
				Msg:         fmt.Sprintf("file exceeds MaxBytes limit (%d)", opts.Limits.MaxBytes),
				Cause:       err,
			}, logicalPath)
		}
		return Nil(), nil, WithContext(fs, err, logicalPath)
	}
	return evalInternalWithDeps(src, logicalPath, fs, opts)
}

// EvalWithOptions evaluates a Lua data chunk with custom options (including
// caller-injected Globals). Zero Limits defaults to DefaultLimits().
func EvalWithOptions(src []byte, logicalPath string, fs vfs.FSOps, opts EvalOptions) (Value, error) {
	if opts.Limits == (Limits{}) {
		opts.Limits = DefaultLimits()
	} else if err := opts.Limits.Validate(); err != nil {
		return Nil(), WithContext(fs, err, logicalPath)
	}
	v, _, err := evalInternalWithDeps(src, logicalPath, fs, opts)
	return v, err
}

func evalInternalWithDeps(src []byte, logicalPath string, fs vfs.FSOps, opts EvalOptions) (Value, []string, error) {
	if len(src) > opts.Limits.MaxBytes {
		return Nil(), nil, WithContext(fs, &Error{
			Kind:        ErrLimit,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("source size %d exceeds MaxBytes limit %d", len(src), opts.Limits.MaxBytes),
		}, logicalPath)
	}

	b, err := parseChunk(src, logicalPath, opts.Limits.MaxCallDepth)
	if err != nil {
		return Nil(), nil, WithContext(fs, err, logicalPath)
	}

	st := &evalState{
		limits:     opts.Limits,
		totalBytes: len(src),
		fs:         fs,
		globals:    NewTable(),
		loaded:     NewTable(),
		curPath:    logicalPath,
		curSrc:     src,
	}
	st.installStdlib()
	if opts.Globals != nil {
		for _, e := range opts.Globals.Entries() {
			if err := st.globals.SetAt(e.Key, e.Value, e.Line, e.Column); err != nil {
				return Nil(), nil, WithContext(fs, err, logicalPath)
			}
		}
	}

	chunkFn := &luaFunc{
		name:   logicalPath,
		vararg: true,
		body:   b,
		env:    nil,
		path:   logicalPath,
		src:    src,
	}
	rets, err := st.callLuaFunc(chunkFn, nil, 0, 0)
	deps := st.loaded.StringKeys()
	if err != nil {
		return Nil(), deps, WithContext(fs, err, logicalPath)
	}
	if len(rets) == 0 {
		return Nil(), deps, nil
	}
	return rets[0], deps, nil
}

func (st *evalState) runtimeErr(line, col int, msg string) error {
	return &Error{
		Kind:        ErrRuntime,
		LogicalPath: st.curPath,
		Line:        line,
		Column:      col,
		Snippet:     extractSnippet(st.curSrc, line),
		Msg:         msg,
	}
}

func (st *evalState) limitErr(line, col int, msg string) error {
	return &Error{
		Kind:        ErrLimit,
		LogicalPath: st.curPath,
		Line:        line,
		Column:      col,
		Snippet:     extractSnippet(st.curSrc, line),
		Msg:         msg,
	}
}

func (st *evalState) chargeStep(line, col int) error {
	st.steps++
	if st.steps > st.limits.MaxSteps {
		return st.limitErr(line, col, fmt.Sprintf("step limit exceeded (%d)", st.limits.MaxSteps))
	}
	return nil
}

func (st *evalState) chargeAlloc(cells int, line, col int) error {
	if cells <= 0 {
		cells = 1
	}
	st.allocCells += cells
	if st.allocCells > st.limits.MaxAllocCells {
		return st.limitErr(line, col, fmt.Sprintf("allocation cell limit exceeded (%d)", st.limits.MaxAllocCells))
	}
	return nil
}

func (st *evalState) enterCall(line, col int) error {
	if st.callDepth >= st.limits.MaxCallDepth {
		return st.limitErr(line, col, fmt.Sprintf("call depth limit exceeded (%d)", st.limits.MaxCallDepth))
	}
	st.callDepth++
	return nil
}

func (st *evalState) leaveCall() {
	st.callDepth--
}

func (st *evalState) evalBlock(b *block, env *envFrame, varargs []Value) (flowKind, []Value, *envFrame, error) {
	if b == nil {
		return flowNone, nil, env, nil
	}
	curEnv := env
	for _, s := range b.stmts {
		line, col := s.stmtPos()
		if err := st.chargeStep(line, col); err != nil {
			return flowNone, nil, curEnv, err
		}
		fk, rets, nextEnv, err := st.evalStmt(s, curEnv, varargs)
		if err != nil {
			return flowNone, nil, curEnv, err
		}
		curEnv = nextEnv
		if fk != flowNone {
			return fk, rets, curEnv, nil
		}
	}
	return flowNone, nil, curEnv, nil
}

func (st *evalState) evalStmt(s stmt, env *envFrame, varargs []Value) (flowKind, []Value, *envFrame, error) {
	switch node := s.(type) {
	case *stmtEmpty:
		return flowNone, nil, env, nil
	case *stmtDo:
		fk, rets, _, err := st.evalBlock(node.body, env, varargs)
		return fk, rets, env, err
	case *stmtBreak:
		return flowBreak, nil, env, nil
	case *stmtReturn:
		vals, err := st.evalExprList(node.values, -1, env, varargs)
		if err != nil {
			return flowNone, nil, env, err
		}
		return flowReturn, vals, env, nil
	case *stmtCall:
		_, err := st.evalCall(node.call, env, varargs)
		return flowNone, nil, env, err
	case *stmtLocal:
		vals, err := st.evalExprList(node.values, len(node.decls), env, varargs)
		if err != nil {
			return flowNone, nil, env, err
		}
		curEnv := env
		for i, decl := range node.decls {
			var v Value
			if i < len(vals) {
				v = vals[i]
			} else {
				v = Nil()
			}
			if err := st.chargeAlloc(1, node.line, node.col); err != nil {
				return flowNone, nil, curEnv, err
			}
			curEnv = curEnv.declare(decl.name, v, decl.isConst)
		}
		return flowNone, nil, curEnv, nil
	case *stmtAssign:
		return flowNone, nil, env, st.evalAssign(node, env, varargs)
	case *stmtIf:
		for _, br := range node.branches {
			cond, err := st.evalSingle(br.cond, env, varargs)
			if err != nil {
				return flowNone, nil, env, err
			}
			if cond.Truthy() {
				fk, rets, _, err := st.evalBlock(br.body, env, varargs)
				return fk, rets, env, err
			}
		}
		if node.elseBody != nil {
			fk, rets, _, err := st.evalBlock(node.elseBody, env, varargs)
			return fk, rets, env, err
		}
		return flowNone, nil, env, nil
	case *stmtWhile:
		for {
			if err := st.chargeStep(node.line, node.col); err != nil {
				return flowNone, nil, env, err
			}
			cond, err := st.evalSingle(node.cond, env, varargs)
			if err != nil {
				return flowNone, nil, env, err
			}
			if !cond.Truthy() {
				break
			}
			fk, rets, _, err := st.evalBlock(node.body, env, varargs)
			if err != nil {
				return flowNone, nil, env, err
			}
			if fk == flowBreak {
				break
			}
			if fk == flowReturn {
				return flowReturn, rets, env, nil
			}
		}
		return flowNone, nil, env, nil
	case *stmtRepeat:
		for {
			if err := st.chargeStep(node.line, node.col); err != nil {
				return flowNone, nil, env, err
			}
			fk, rets, bodyEnv, err := st.evalBlock(node.body, env, varargs)
			if err != nil {
				return flowNone, nil, env, err
			}
			if fk == flowBreak {
				break
			}
			if fk == flowReturn {
				return flowReturn, rets, env, nil
			}
			cond, err := st.evalSingle(node.cond, bodyEnv, varargs)
			if err != nil {
				return flowNone, nil, env, err
			}
			if cond.Truthy() {
				break
			}
		}
		return flowNone, nil, env, nil
	case *stmtForNum:
		fk, rets, err := st.evalForNum(node, env, varargs)
		return fk, rets, env, err
	case *stmtForIn:
		fk, rets, err := st.evalForIn(node, env, varargs)
		return fk, rets, env, err
	case *stmtFuncDecl:
		nextEnv, err := st.evalFuncDecl(node, env)
		return flowNone, nil, nextEnv, err
	default:
		line, col := s.stmtPos()
		return flowNone, nil, env, st.runtimeErr(line, col, "unsupported statement")
	}
}

type lvalue struct {
	isLocal bool
	local   *localVar
	name    string
	table   *Table
	key     Value
	line    int
	col     int
}

func (st *evalState) evalAssign(node *stmtAssign, env *envFrame, varargs []Value) error {
	lvals := make([]lvalue, len(node.targets))
	for i, tgt := range node.targets {
		switch t := tgt.(type) {
		case *exprIdent:
			if lv, ok := env.lookup(t.name); ok {
				if lv.isConst {
					return st.runtimeErr(t.line, t.col, fmt.Sprintf("attempt to assign to const variable '%s'", t.name))
				}
				lvals[i] = lvalue{isLocal: true, local: lv, name: t.name, line: t.line, col: t.col}
			} else {
				lvals[i] = lvalue{table: st.globals, key: String(t.name), line: t.line, col: t.col}
			}
		case *exprIndex:
			baseVal, err := st.evalSingle(t.base, env, varargs)
			if err != nil {
				return err
			}
			tbl, ok := baseVal.AsTable()
			if !ok {
				return st.runtimeErr(t.line, t.col, fmt.Sprintf("attempt to index a %s value", baseVal.Kind()))
			}
			keyVal, err := st.evalSingle(t.key, env, varargs)
			if err != nil {
				return err
			}
			lvals[i] = lvalue{table: tbl, key: keyVal, line: t.line, col: t.col}
		default:
			l, c := tgt.exprPos()
			return st.runtimeErr(l, c, "invalid assignment target")
		}
	}

	vals, err := st.evalExprList(node.values, len(lvals), env, varargs)
	if err != nil {
		return err
	}

	for i := len(lvals) - 1; i >= 0; i-- {
		lv := lvals[i]
		val := Nil()
		if i < len(vals) {
			val = vals[i]
		}
		if lv.isLocal {
			lv.local.cell.val = val
		} else {
			if err := st.chargeAlloc(1, lv.line, lv.col); err != nil {
				return err
			}
			if err := lv.table.SetAt(lv.key, val, lv.line, lv.col); err != nil {
				return st.wrapErrPos(err, lv.line, lv.col)
			}
		}
	}
	return nil
}

func (st *evalState) evalFuncDecl(node *stmtFuncDecl, env *envFrame) (*envFrame, error) {
	if err := st.chargeAlloc(1, node.line, node.col); err != nil {
		return env, err
	}
	if node.isLocal {
		name := node.target[0]
		nextEnv := env.declare(name, Nil(), false)
		fnVal := Value{
			kind: KindFunction,
			fn: &luaFunc{
				name:   node.fn.name,
				params: node.fn.params,
				vararg: node.fn.hasVararg,
				body:   node.fn.body,
				env:    nextEnv,
				path:   st.curPath,
				src:    st.curSrc,
			},
		}
		nextEnv.lv.cell.val = fnVal
		return nextEnv, nil
	}

	fnVal := Value{
		kind: KindFunction,
		fn: &luaFunc{
			name:   node.fn.name,
			params: node.fn.params,
			vararg: node.fn.hasVararg,
			body:   node.fn.body,
			env:    env,
			path:   st.curPath,
			src:    st.curSrc,
		},
	}

	if len(node.target) == 1 && !node.isMethod {
		name := node.target[0]
		if lv, ok := env.lookup(name); ok {
			if lv.isConst {
				return env, st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to assign to const variable '%s'", name))
			}
			lv.cell.val = fnVal
			return env, nil
		}
		return env, st.globals.SetAt(String(name), fnVal, node.line, node.col)
	}

	var curVal Value
	rootName := node.target[0]
	if lv, ok := env.lookup(rootName); ok {
		curVal = lv.cell.val
	} else {
		curVal = st.globals.Get(String(rootName))
	}

	steps := node.target[1:len(node.target):len(node.target)]
	if node.isMethod {
		steps = append(steps, node.methodName)
	}
	for i := 0; i < len(steps)-1; i++ {
		tbl, ok := curVal.AsTable()
		if !ok {
			return env, st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to index a %s value", curVal.Kind()))
		}
		curVal = tbl.Get(String(steps[i]))
	}
	tbl, ok := curVal.AsTable()
	if !ok {
		return env, st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to index a %s value", curVal.Kind()))
	}
	return env, tbl.SetAt(String(steps[len(steps)-1]), fnVal, node.line, node.col)
}

func (st *evalState) evalForNum(node *stmtForNum, env *envFrame, varargs []Value) (flowKind, []Value, error) {
	vInit, err := st.evalSingle(node.start, env, varargs)
	if err != nil {
		return flowNone, nil, err
	}
	vLimit, err := st.evalSingle(node.limit, env, varargs)
	if err != nil {
		return flowNone, nil, err
	}
	vStep := Int64(1)
	if node.step != nil {
		vStep, err = st.evalSingle(node.step, env, varargs)
		if err != nil {
			return flowNone, nil, err
		}
	}

	vInit, ok := coerceForNumber(vInit)
	if !ok {
		return flowNone, nil, st.runtimeErr(node.line, node.col, "bad 'for' initial value (number expected)")
	}
	vLimit, ok = coerceForNumber(vLimit)
	if !ok {
		return flowNone, nil, st.runtimeErr(node.line, node.col, "bad 'for' limit (number expected)")
	}
	vStep, ok = coerceForNumber(vStep)
	if !ok {
		return flowNone, nil, st.runtimeErr(node.line, node.col, "bad 'for' step (number expected)")
	}

	if vInit.kind == KindInt && vStep.kind == KindInt {
		initVal := vInit.i
		stepVal := vStep.i
		if stepVal == 0 {
			return flowNone, nil, st.runtimeErr(node.line, node.col, "'for' step is zero")
		}
		var limVal int64
		stopImmediate := false
		if vLimit.kind == KindInt {
			limVal = vLimit.i
		} else {
			f := vLimit.f
			if math.IsNaN(f) {
				stopImmediate = true
			} else if stepVal > 0 {
				if f < -0x1p63 {
					stopImmediate = true
				} else if f >= 0x1p63 {
					limVal = math.MaxInt64
				} else {
					limVal = numeric.TruncateFloat64ToInt64(math.Floor(f))
				}
			} else {
				if f >= 0x1p63 {
					stopImmediate = true
				} else if f < -0x1p63 {
					limVal = math.MinInt64
				} else {
					limVal = numeric.TruncateFloat64ToInt64(math.Ceil(f))
				}
			}
		}

		if stopImmediate {
			return flowNone, nil, nil
		}

		var count uint64
		if stepVal > 0 {
			if initVal > limVal {
				return flowNone, nil, nil
			}
			count = uint64(limVal-initVal) / uint64(stepVal)
		} else {
			if initVal < limVal {
				return flowNone, nil, nil
			}
			count = uint64(initVal-limVal) / uint64(-stepVal)
		}

		cur := initVal
		for {
			if err := st.chargeStep(node.line, node.col); err != nil {
				return flowNone, nil, err
			}
			inner := env.declare(node.varName, Int64(cur), true)
			fk, rets, _, err := st.evalBlock(node.body, inner, varargs)
			if err != nil {
				return flowNone, nil, err
			}
			if fk == flowBreak {
				break
			}
			if fk == flowReturn {
				return flowReturn, rets, nil
			}
			if count == 0 {
				break
			}
			count--
			cur += stepVal
		}
		return flowNone, nil, nil
	}

	initF, _ := vInit.AsFloat64()
	limF, _ := vLimit.AsFloat64()
	stepF, _ := vStep.AsFloat64()
	if stepF == 0 {
		return flowNone, nil, st.runtimeErr(node.line, node.col, "'for' step is zero")
	}

	cur := initF
	for (stepF > 0 && cur <= limF) || (stepF < 0 && cur >= limF) {
		if err := st.chargeStep(node.line, node.col); err != nil {
			return flowNone, nil, err
		}
		inner := env.declare(node.varName, Float64(cur), true)
		fk, rets, _, err := st.evalBlock(node.body, inner, varargs)
		if err != nil {
			return flowNone, nil, err
		}
		if fk == flowBreak {
			break
		}
		if fk == flowReturn {
			return flowReturn, rets, nil
		}
		cur += stepF
	}
	return flowNone, nil, nil
}

func coerceForNumber(v Value) (Value, bool) {
	if v.kind == KindInt || v.kind == KindFloat {
		return v, true
	}
	if v.kind == KindString {
		return parseLuaNumber(v.s)
	}
	return Nil(), false
}

func (st *evalState) evalForIn(node *stmtForIn, env *envFrame, varargs []Value) (flowKind, []Value, error) {
	vals, err := st.evalExprList(node.iters, 4, env, varargs)
	if err != nil {
		return flowNone, nil, err
	}
	iterFn := vals[0]
	state := vals[1]
	ctrl := vals[2]

	for {
		if err := st.chargeStep(node.line, node.col); err != nil {
			return flowNone, nil, err
		}
		rets, err := st.callValue(iterFn, []Value{state, ctrl}, node.line, node.col)
		if err != nil {
			return flowNone, nil, err
		}
		if len(rets) == 0 || rets[0].IsNil() {
			break
		}
		ctrl = rets[0]
		inner := env
		for i, name := range node.names {
			v := Nil()
			if i < len(rets) {
				v = rets[i]
			}
			inner = inner.declare(name, v, false)
		}
		fk, bodyRets, _, err := st.evalBlock(node.body, inner, varargs)
		if err != nil {
			return flowNone, nil, err
		}
		if fk == flowBreak {
			break
		}
		if fk == flowReturn {
			return flowReturn, bodyRets, nil
		}
	}
	return flowNone, nil, nil
}

func (st *evalState) evalExprList(exprs []expr, wanted int, env *envFrame, varargs []Value) ([]Value, error) {
	if len(exprs) == 0 {
		if wanted <= 0 {
			return nil, nil
		}
		out := make([]Value, wanted)
		for i := range out {
			out[i] = Nil()
		}
		return out, nil
	}
	var out []Value
	for i := 0; i < len(exprs)-1; i++ {
		v, err := st.evalSingle(exprs[i], env, varargs)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	lastVals, err := st.evalMulti(exprs[len(exprs)-1], env, varargs)
	if err != nil {
		return nil, err
	}
	out = append(out, lastVals...)
	if wanted >= 0 {
		if len(out) > wanted {
			out = out[:wanted]
		}
		for len(out) < wanted {
			out = append(out, Nil())
		}
	}
	return out, nil
}

func (st *evalState) evalMulti(e expr, env *envFrame, varargs []Value) ([]Value, error) {
	switch node := e.(type) {
	case *exprVararg:
		return append([]Value(nil), varargs...), nil
	case *exprCall:
		return st.evalCall(node, env, varargs)
	default:
		v, err := st.evalSingle(e, env, varargs)
		if err != nil {
			return nil, err
		}
		return []Value{v}, nil
	}
}

func (st *evalState) evalSingle(e expr, env *envFrame, varargs []Value) (Value, error) {
	line, col := e.exprPos()
	if err := st.chargeStep(line, col); err != nil {
		return Nil(), err
	}
	switch node := e.(type) {
	case *exprNil:
		return Nil(), nil
	case *exprBool:
		return Bool(node.val), nil
	case *exprInt:
		return Int64(node.val), nil
	case *exprFloat:
		return Float64(node.val), nil
	case *exprString:
		return String(node.val), nil
	case *exprVararg:
		if len(varargs) == 0 {
			return Nil(), nil
		}
		return varargs[0], nil
	case *exprParen:
		return st.evalSingle(node.inner, env, varargs)
	case *exprIdent:
		if lv, ok := env.lookup(node.name); ok {
			return lv.cell.val, nil
		}
		return st.globals.Get(String(node.name)), nil
	case *exprFunc:
		if err := st.chargeAlloc(1, node.line, node.col); err != nil {
			return Nil(), err
		}
		return Value{
			kind: KindFunction,
			fn: &luaFunc{
				name:   node.name,
				params: node.params,
				vararg: node.hasVararg,
				body:   node.body,
				env:    env,
				path:   st.curPath,
				src:    st.curSrc,
			},
		}, nil
	case *exprTable:
		return st.evalTable(node, env, varargs)
	case *exprIndex:
		baseVal, err := st.evalSingle(node.base, env, varargs)
		if err != nil {
			return Nil(), err
		}
		tbl, ok := baseVal.AsTable()
		if !ok {
			return Nil(), st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to index a %s value", baseVal.Kind()))
		}
		keyVal, err := st.evalSingle(node.key, env, varargs)
		if err != nil {
			return Nil(), err
		}
		return tbl.Get(keyVal), nil
	case *exprCall:
		rets, err := st.evalCall(node, env, varargs)
		if err != nil {
			return Nil(), err
		}
		if len(rets) == 0 {
			return Nil(), nil
		}
		return rets[0], nil
	case *exprUnary:
		return st.evalUnary(node, env, varargs)
	case *exprBinary:
		return st.evalBinary(node, env, varargs)
	default:
		return Nil(), st.runtimeErr(line, col, "unsupported expression")
	}
}

func (st *evalState) evalTable(node *exprTable, env *envFrame, varargs []Value) (Value, error) {
	if err := st.chargeAlloc(1, node.line, node.col); err != nil {
		return Nil(), err
	}
	tbl := NewTable()
	tbl.sourcePath = st.curPath
	tbl.source = st.curSrc
	arrayIdx := int64(1)
	for i, field := range node.fields {
		switch field.kind {
		case fieldPositional:
			isLast := i == len(node.fields)-1
			if isLast {
				vals, err := st.evalMulti(field.val, env, varargs)
				if err != nil {
					return Nil(), err
				}
				for _, v := range vals {
					if err := st.chargeAlloc(1, field.line, field.col); err != nil {
						return Nil(), err
					}
					if err := tbl.SetAt(Int64(arrayIdx), v, field.line, field.col); err != nil {
						return Nil(), st.wrapErrPos(err, field.line, field.col)
					}
					arrayIdx++
				}
			} else {
				val, err := st.evalSingle(field.val, env, varargs)
				if err != nil {
					return Nil(), err
				}
				if err := st.chargeAlloc(1, field.line, field.col); err != nil {
					return Nil(), err
				}
				if err := tbl.SetAt(Int64(arrayIdx), val, field.line, field.col); err != nil {
					return Nil(), st.wrapErrPos(err, field.line, field.col)
				}
				arrayIdx++
			}
		case fieldNamed, fieldIndexed:
			kVal, err := st.evalSingle(field.key, env, varargs)
			if err != nil {
				return Nil(), err
			}
			vVal, err := st.evalSingle(field.val, env, varargs)
			if err != nil {
				return Nil(), err
			}
			if err := st.chargeAlloc(1, field.line, field.col); err != nil {
				return Nil(), err
			}
			if err := tbl.SetAt(kVal, vVal, field.line, field.col); err != nil {
				return Nil(), st.wrapErrPos(err, field.line, field.col)
			}
		}
	}
	return TableValue(tbl), nil
}

func (st *evalState) evalCall(node *exprCall, env *envFrame, varargs []Value) ([]Value, error) {
	if node.isMethod {
		objVal, err := st.evalSingle(node.fn, env, varargs)
		if err != nil {
			return nil, err
		}
		var fnVal Value
		if tbl, ok := objVal.AsTable(); ok {
			fnVal = tbl.Get(String(node.methodName))
		} else if objVal.kind == KindString {
			if strLib, ok := st.globals.GetString("string"); ok {
				if strTbl, ok := strLib.AsTable(); ok {
					fnVal = strTbl.Get(String(node.methodName))
				}
			}
		} else {
			return nil, st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to index a %s value", objVal.Kind()))
		}
		argVals, err := st.evalExprList(node.args, -1, env, varargs)
		if err != nil {
			return nil, err
		}
		fullArgs := make([]Value, 1+len(argVals))
		fullArgs[0] = objVal
		copy(fullArgs[1:], argVals)
		return st.callValue(fnVal, fullArgs, node.line, node.col)
	}

	fnVal, err := st.evalSingle(node.fn, env, varargs)
	if err != nil {
		return nil, err
	}
	argVals, err := st.evalExprList(node.args, -1, env, varargs)
	if err != nil {
		return nil, err
	}
	return st.callValue(fnVal, argVals, node.line, node.col)
}

func (st *evalState) callValue(fnVal Value, args []Value, line, col int) ([]Value, error) {
	if fnVal.kind != KindFunction || fnVal.fn == nil {
		return nil, st.runtimeErr(line, col, fmt.Sprintf("attempt to call a %s value", fnVal.Kind()))
	}
	if fnVal.fn.goFn != nil {
		if err := st.enterCall(line, col); err != nil {
			return nil, err
		}
		defer st.leaveCall()
		rets, err := fnVal.fn.goFn(args)
		if err != nil {
			return nil, st.wrapErrPos(err, line, col)
		}
		return rets, nil
	}
	return st.callLuaFunc(fnVal.fn, args, line, col)
}

func (st *evalState) callLuaFunc(fn *luaFunc, args []Value, line, col int) ([]Value, error) {
	if err := st.enterCall(line, col); err != nil {
		return nil, err
	}
	defer st.leaveCall()

	prevPath, prevSrc := st.curPath, st.curSrc
	if fn.path != "" || fn.src != nil {
		st.curPath, st.curSrc = fn.path, fn.src
	}
	defer func() {
		st.curPath, st.curSrc = prevPath, prevSrc
	}()

	frame := fn.env
	for i, name := range fn.params {
		v := Nil()
		if i < len(args) {
			v = args[i]
		}
		frame = frame.declare(name, v, false)
	}
	var varargs []Value
	if fn.vararg && len(args) > len(fn.params) {
		varargs = args[len(fn.params):]
	}

	fk, rets, _, err := st.evalBlock(fn.body, frame, varargs)
	if err != nil {
		return nil, err
	}
	if fk == flowReturn {
		return rets, nil
	}
	return nil, nil
}

func (st *evalState) evalUnary(node *exprUnary, env *envFrame, varargs []Value) (Value, error) {
	rhs, err := st.evalSingle(node.rhs, env, varargs)
	if err != nil {
		return Nil(), err
	}
	switch node.op {
	case tokNot:
		return Bool(!rhs.Truthy()), nil
	case tokHash:
		switch rhs.kind {
		case KindString:
			return Int64(int64(len(rhs.s))), nil
		case KindTable:
			return Int64(rhs.t.Len()), nil
		default:
			return Nil(), st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to get length of a %s value", rhs.Kind()))
		}
	case tokMinus:
		num, ok := toArithmeticNumber(rhs)
		if !ok {
			return Nil(), st.runtimeErr(node.line, node.col, fmt.Sprintf("attempt to negate a %s value", rhs.Kind()))
		}
		if num.kind == KindInt {
			return Int64(-num.i), nil
		}
		return Float64(-num.f), nil
	case tokTilde:
		i, ok := rhs.AsInt64()
		if !ok {
			if rhs.kind == KindString {
				if n, nok := parseLuaNumber(rhs.s); nok {
					i, ok = n.AsInt64()
				}
			}
		}
		if !ok {
			return Nil(), st.runtimeErr(node.line, node.col, "number has no integer representation")
		}
		return Int64(^i), nil
	default:
		return Nil(), st.runtimeErr(node.line, node.col, "unsupported unary operator")
	}
}

func (st *evalState) evalBinary(node *exprBinary, env *envFrame, varargs []Value) (Value, error) {
	switch node.op {
	case tokAnd:
		lhs, err := st.evalSingle(node.lhs, env, varargs)
		if err != nil {
			return Nil(), err
		}
		if !lhs.Truthy() {
			return lhs, nil
		}
		return st.evalSingle(node.rhs, env, varargs)
	case tokOr:
		lhs, err := st.evalSingle(node.lhs, env, varargs)
		if err != nil {
			return Nil(), err
		}
		if lhs.Truthy() {
			return lhs, nil
		}
		return st.evalSingle(node.rhs, env, varargs)
	}

	lhs, err := st.evalSingle(node.lhs, env, varargs)
	if err != nil {
		return Nil(), err
	}
	rhs, err := st.evalSingle(node.rhs, env, varargs)
	if err != nil {
		return Nil(), err
	}

	switch node.op {
	case tokEq:
		return Bool(valuesEqual(lhs, rhs)), nil
	case tokNe:
		return Bool(!valuesEqual(lhs, rhs)), nil
	case tokLt:
		res, err := st.compareLess(lhs, rhs, node.line, node.col)
		if err != nil {
			return Nil(), err
		}
		return Bool(res), nil
	case tokLe:
		res, err := st.compareLessEq(lhs, rhs, node.line, node.col)
		if err != nil {
			return Nil(), err
		}
		return Bool(res), nil
	case tokGt:
		res, err := st.compareLess(rhs, lhs, node.line, node.col)
		if err != nil {
			return Nil(), err
		}
		return Bool(res), nil
	case tokGe:
		res, err := st.compareLessEq(rhs, lhs, node.line, node.col)
		if err != nil {
			return Nil(), err
		}
		return Bool(res), nil
	case tokConcat:
		ls, lok := toConcatString(lhs)
		rs, rok := toConcatString(rhs)
		if !lok || !rok {
			return Nil(), st.runtimeErr(node.line, node.col, "attempt to concatenate non-string value")
		}
		totalLen := len(ls) + len(rs)
		if err := st.chargeAlloc(1+(totalLen/64), node.line, node.col); err != nil {
			return Nil(), err
		}
		return String(ls + rs), nil
	case tokPlus, tokMinus, tokStar, tokFloorDiv, tokPercent:
		return st.evalArith(node.op, lhs, rhs, node.line, node.col)
	case tokSlash:
		a, okA := toFloatOperand(lhs)
		b, okB := toFloatOperand(rhs)
		if !okA || !okB {
			return Nil(), st.runtimeErr(node.line, node.col, "attempt to perform arithmetic on non-number")
		}
		return Float64(a / b), nil
	case tokCaret:
		a, okA := toFloatOperand(lhs)
		b, okB := toFloatOperand(rhs)
		if !okA || !okB {
			return Nil(), st.runtimeErr(node.line, node.col, "attempt to perform arithmetic on non-number")
		}
		return Float64(powFloat64(a, b)), nil
	case tokAmp, tokPipe, tokTilde, tokShl, tokShr:
		return st.evalBitwise(node.op, lhs, rhs, node.line, node.col)
	default:
		return Nil(), st.runtimeErr(node.line, node.col, "unsupported binary operator")
	}
}

func toConcatString(v Value) (string, bool) {
	switch v.kind {
	case KindString:
		return v.s, true
	case KindInt, KindFloat:
		return v.String(), true
	default:
		return "", false
	}
}

func toArithmeticNumber(v Value) (Value, bool) {
	switch v.kind {
	case KindInt, KindFloat:
		return v, true
	case KindString:
		return parseLuaNumber(v.s)
	default:
		return Nil(), false
	}
}

func toFloatOperand(v Value) (float64, bool) {
	n, ok := toArithmeticNumber(v)
	if !ok {
		return 0, false
	}
	return n.AsFloat64()
}

func toIntOperand(v Value) (int64, bool) {
	if n, ok := v.AsInt64(); ok {
		return n, true
	}
	if v.kind == KindString {
		if num, ok := parseLuaNumber(v.s); ok {
			return num.AsInt64()
		}
	}
	return 0, false
}

func (st *evalState) evalArith(op tokenKind, lhs, rhs Value, line, col int) (Value, error) {
	a, okA := toArithmeticNumber(lhs)
	b, okB := toArithmeticNumber(rhs)
	if !okA || !okB {
		return Nil(), st.runtimeErr(line, col, "attempt to perform arithmetic on non-number")
	}
	if a.kind == KindInt && b.kind == KindInt {
		switch op {
		case tokPlus:
			return Int64(a.i + b.i), nil
		case tokMinus:
			return Int64(a.i - b.i), nil
		case tokStar:
			return Int64(a.i * b.i), nil
		case tokFloorDiv:
			res, err := intFloorDiv(a.i, b.i)
			if err != nil {
				return Nil(), st.wrapErrPos(err, line, col)
			}
			return Int64(res), nil
		case tokPercent:
			res, err := intMod(a.i, b.i)
			if err != nil {
				return Nil(), st.wrapErrPos(err, line, col)
			}
			return Int64(res), nil
		}
	}
	fa, _ := a.AsFloat64()
	fb, _ := b.AsFloat64()
	switch op {
	case tokPlus:
		return Float64(fa + fb), nil
	case tokMinus:
		return Float64(fa - fb), nil
	case tokStar:
		return Float64(fa * fb), nil
	case tokFloorDiv:
		return Float64(math.Floor(fa / fb)), nil
	case tokPercent:
		return Float64(floatMod(fa, fb)), nil
	default:
		return Nil(), st.runtimeErr(line, col, "unsupported arithmetic operator")
	}
}

func (st *evalState) evalBitwise(op tokenKind, lhs, rhs Value, line, col int) (Value, error) {
	a, okA := toIntOperand(lhs)
	b, okB := toIntOperand(rhs)
	if !okA || !okB {
		return Nil(), st.runtimeErr(line, col, "number has no integer representation")
	}
	switch op {
	case tokAmp:
		return Int64(a & b), nil
	case tokPipe:
		return Int64(a | b), nil
	case tokTilde:
		return Int64(a ^ b), nil
	case tokShl:
		return Int64(shiftLeft(a, b)), nil
	case tokShr:
		return Int64(shiftRight(a, b)), nil
	default:
		return Nil(), st.runtimeErr(line, col, "unsupported bitwise operator")
	}
}

func (st *evalState) compareLess(a, b Value, line, col int) (bool, error) {
	if a.kind == KindInt && b.kind == KindInt {
		return a.i < b.i, nil
	}
	if a.kind == KindFloat && b.kind == KindFloat {
		return a.f < b.f, nil
	}
	if a.kind == KindInt && b.kind == KindFloat {
		c, ok := cmpIntFloat(a.i, b.f)
		return ok && c < 0, nil
	}
	if a.kind == KindFloat && b.kind == KindInt {
		c, ok := cmpIntFloat(b.i, a.f)
		return ok && c > 0, nil
	}
	if a.kind == KindString && b.kind == KindString {
		return a.s < b.s, nil
	}
	return false, st.runtimeErr(line, col, fmt.Sprintf("attempt to compare %s with %s", a.Kind(), b.Kind()))
}

func (st *evalState) compareLessEq(a, b Value, line, col int) (bool, error) {
	if a.kind == KindInt && b.kind == KindInt {
		return a.i <= b.i, nil
	}
	if a.kind == KindFloat && b.kind == KindFloat {
		return a.f <= b.f, nil
	}
	if a.kind == KindInt && b.kind == KindFloat {
		c, ok := cmpIntFloat(a.i, b.f)
		return ok && c <= 0, nil
	}
	if a.kind == KindFloat && b.kind == KindInt {
		c, ok := cmpIntFloat(b.i, a.f)
		return ok && c >= 0, nil
	}
	if a.kind == KindString && b.kind == KindString {
		return a.s <= b.s, nil
	}
	return false, st.runtimeErr(line, col, fmt.Sprintf("attempt to compare %s with %s", a.Kind(), b.Kind()))
}

func (st *evalState) wrapErrPos(err error, line, col int) error {
	if err == nil {
		return nil
	}
	var luaErr *Error
	if errors.As(err, &luaErr) {
		cloned := *luaErr
		if cloned.LogicalPath == "" {
			cloned.LogicalPath = st.curPath
		}
		if cloned.Line == 0 && line > 0 {
			cloned.Line = line
			cloned.Column = col
			if cloned.Snippet == "" {
				cloned.Snippet = extractSnippet(st.curSrc, line)
			}
		}
		return &cloned
	}
	return &Error{
		Kind:        ErrRuntime,
		LogicalPath: st.curPath,
		Line:        line,
		Column:      col,
		Snippet:     extractSnippet(st.curSrc, line),
		Msg:         err.Error(),
		Cause:       err,
	}
}

func trimLuaSpace(s string) string {
	start := 0
	for start < len(s) && isLuaSpace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isLuaSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func parseLuaNumber(s string) (Value, bool) {
	trimmed := trimLuaSpace(s)
	if trimmed == "" {
		return Nil(), false
	}
	neg := false
	body := trimmed
	if body[0] == '+' {
		body = body[1:]
	} else if body[0] == '-' {
		neg = true
		body = body[1:]
	}
	if body == "" {
		return Nil(), false
	}

	// Hexadecimal numeral: 0[xX] hexDigits [. hexDigits] ([pP] [+-]? decDigits)?
	if len(body) >= 2 && body[0] == '0' && (body[1] == 'x' || body[1] == 'X') {
		i := 2
		hasDigits := false
		for i < len(body) && isHexDigit(body[i]) {
			i++
			hasDigits = true
		}
		hasDot := false
		if i < len(body) && body[i] == '.' {
			hasDot = true
			i++
			for i < len(body) && isHexDigit(body[i]) {
				i++
				hasDigits = true
			}
		}
		if !hasDigits {
			return Nil(), false
		}
		hasExp := false
		if i < len(body) && (body[i] == 'p' || body[i] == 'P') {
			hasExp = true
			i++
			if i < len(body) && (body[i] == '+' || body[i] == '-') {
				i++
			}
			expDigits := false
			for i < len(body) && isDigit(body[i]) {
				i++
				expDigits = true
			}
			if !expDigits {
				return Nil(), false
			}
		}
		if i != len(body) {
			return Nil(), false
		}
		if !hasDot && !hasExp {
			val := int64(parseHexUint64Mod(body[2:]))
			if neg {
				val = -val
			}
			return Int64(val), true
		}
		parseSrc := trimmed
		if !hasExp {
			parseSrc += "p0"
		}
		f, err := strconv.ParseFloat(parseSrc, 64)
		if err != nil && !isRangeErr(err) {
			return Nil(), false
		}
		if math.IsNaN(f) {
			return Nil(), false
		}
		return Float64(f), true
	}

	// Decimal numeral: decDigits [. decDigits] ([eE] [+-]? decDigits)?
	i := 0
	hasDigits := false
	for i < len(body) && isDigit(body[i]) {
		i++
		hasDigits = true
	}
	hasDot := false
	if i < len(body) && body[i] == '.' {
		hasDot = true
		i++
		for i < len(body) && isDigit(body[i]) {
			i++
			hasDigits = true
		}
	}
	if !hasDigits {
		return Nil(), false
	}
	hasExp := false
	if i < len(body) && (body[i] == 'e' || body[i] == 'E') {
		hasExp = true
		i++
		if i < len(body) && (body[i] == '+' || body[i] == '-') {
			i++
		}
		expDigits := false
		for i < len(body) && isDigit(body[i]) {
			i++
			expDigits = true
		}
		if !expDigits {
			return Nil(), false
		}
	}
	if i != len(body) {
		return Nil(), false
	}
	if !hasDot && !hasExp {
		if iv, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return Int64(iv), true
		}
	}
	f, err := strconv.ParseFloat(trimmed, 64)
	if err != nil && !isRangeErr(err) {
		return Nil(), false
	}
	if math.IsNaN(f) {
		return Nil(), false
	}
	return Float64(f), true
}
