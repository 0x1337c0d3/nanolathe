package luadata

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func (st *evalState) installStdlib() {
	g := st.globals

	g.SetString("_G", TableValue(g))
	g.SetString("_VERSION", String("Lua 5.4"))

	g.SetString("pairs", st.native("pairs", st.fnPairs))
	g.SetString("ipairs", st.native("ipairs", st.fnIPairs))
	g.SetString("next", st.native("next", st.fnNext))
	g.SetString("type", st.native("type", st.fnType))
	g.SetString("tostring", st.native("tostring", st.fnTostring))
	g.SetString("tonumber", st.native("tonumber", st.fnTonumber))
	g.SetString("select", st.native("select", st.fnSelect))
	g.SetString("unpack", st.native("unpack", st.fnTableUnpack))
	g.SetString("error", st.native("error", st.fnError))
	g.SetString("assert", st.native("assert", st.fnAssert))
	g.SetString("pcall", st.native("pcall", st.fnPCall))
	g.SetString("xpcall", st.native("xpcall", st.fnXPCall))
	g.SetString("require", st.native("require", st.fnRequire))

	tblLib := NewTable()
	tblLib.SetString("insert", st.native("table.insert", st.fnTableInsert))
	tblLib.SetString("remove", st.native("table.remove", st.fnTableRemove))
	tblLib.SetString("concat", st.native("table.concat", st.fnTableConcat))
	tblLib.SetString("sort", st.native("table.sort", st.fnTableSort))
	tblLib.SetString("unpack", st.native("table.unpack", st.fnTableUnpack))
	tblLib.SetString("pack", st.native("table.pack", st.fnTablePack))
	tblLib.SetString("move", st.native("table.move", st.fnTableMove))
	g.SetString("table", TableValue(tblLib))

	strLib := NewTable()
	strLib.SetString("len", st.native("string.len", st.fnStringLen))
	strLib.SetString("sub", st.native("string.sub", st.fnStringSub))
	strLib.SetString("lower", st.native("string.lower", st.fnStringLower))
	strLib.SetString("upper", st.native("string.upper", st.fnStringUpper))
	strLib.SetString("rep", st.native("string.rep", st.fnStringRep))
	strLib.SetString("reverse", st.native("string.reverse", st.fnStringReverse))
	strLib.SetString("byte", st.native("string.byte", st.fnStringByte))
	strLib.SetString("char", st.native("string.char", st.fnStringChar))
	strLib.SetString("format", st.native("string.format", st.fnStringFormat))
	strLib.SetString("find", st.native("string.find", st.fnStringFind))
	strLib.SetString("match", st.native("string.match", st.fnStringMatch))
	g.SetString("string", TableValue(strLib))

	mathLib := NewTable()
	mathLib.SetString("pi", Float64(math.Pi))
	mathLib.SetString("huge", Float64(math.Inf(1)))
	mathLib.SetString("maxinteger", Int64(math.MaxInt64))
	mathLib.SetString("mininteger", Int64(math.MinInt64))
	mathLib.SetString("abs", st.native("math.abs", st.fnMathAbs))
	mathLib.SetString("floor", st.native("math.floor", st.fnMathFloor))
	mathLib.SetString("ceil", st.native("math.ceil", st.fnMathCeil))
	mathLib.SetString("min", st.native("math.min", st.fnMathMin))
	mathLib.SetString("max", st.native("math.max", st.fnMathMax))
	mathLib.SetString("sqrt", st.native("math.sqrt", st.fnMathSqrt))
	mathLib.SetString("fmod", st.native("math.fmod", st.fnMathFmod))
	mathLib.SetString("tointeger", st.native("math.tointeger", st.fnMathToInteger))
	mathLib.SetString("type", st.native("math.type", st.fnMathType))
	mathLib.SetString("ult", st.native("math.ult", st.fnMathUlt))
	mathLib.SetString("sin", st.native("math.sin", st.fnMathSin))
	mathLib.SetString("cos", st.native("math.cos", st.fnMathCos))
	mathLib.SetString("tan", st.native("math.tan", st.fnMathTan))
	mathLib.SetString("atan", st.native("math.atan", st.fnMathAtan))
	mathLib.SetString("acos", st.native("math.acos", st.fnMathAcos))
	g.SetString("math", TableValue(mathLib))
}

func (st *evalState) native(name string, fn func(args []Value) ([]Value, error)) Value {
	return Value{kind: KindFunction, fn: &luaFunc{name: name, goFn: fn}}
}

func argAt(args []Value, idx int) Value {
	if idx < 0 || idx >= len(args) {
		return Nil()
	}
	return args[idx]
}

// --- Base library ---

func (st *evalState) fnPairs(args []Value) ([]Value, error) {
	tVal := argAt(args, 0)
	if _, ok := tVal.AsTable(); !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #1 to 'pairs' (table expected, got %s)", tVal.Kind())}
	}
	return []Value{st.native("next", st.fnNext), tVal, Nil()}, nil
}

func (st *evalState) fnIPairs(args []Value) ([]Value, error) {
	tVal := argAt(args, 0)
	if _, ok := tVal.AsTable(); !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #1 to 'ipairs' (table expected, got %s)", tVal.Kind())}
	}
	iter := st.native("ipairs_aux", func(iargs []Value) ([]Value, error) {
		tbl, ok := argAt(iargs, 0).AsTable()
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'ipairs' iterator (table expected)"}
		}
		idx, ok := argAt(iargs, 1).AsInt64()
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'ipairs' iterator (integer expected)"}
		}
		nextIdx := idx + 1
		v, exists := tbl.GetInt(nextIdx)
		if !exists || v.IsNil() {
			return []Value{Nil()}, nil
		}
		return []Value{Int64(nextIdx), v}, nil
	})
	return []Value{iter, tVal, Int64(0)}, nil
}

func (st *evalState) fnNext(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #1 to 'next' (table expected, got %s)", argAt(args, 0).Kind())}
	}
	k, v, found, err := tbl.Next(argAt(args, 1))
	if err != nil {
		return nil, err
	}
	if !found {
		return []Value{Nil()}, nil
	}
	return []Value{k, v}, nil
}

func (st *evalState) fnType(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'type' (value expected)"}
	}
	return []Value{String(args[0].Kind().String())}, nil
}

func (st *evalState) fnTostring(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'tostring' (value expected)"}
	}
	return []Value{String(args[0].String())}, nil
}

func (st *evalState) fnTonumber(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'tonumber' (value expected)"}
	}
	val := args[0]
	if len(args) == 1 || args[1].IsNil() {
		switch val.kind {
		case KindInt, KindFloat:
			return []Value{val}, nil
		case KindString:
			if n, ok := parseLuaNumber(val.s); ok {
				return []Value{n}, nil
			}
			return []Value{Nil()}, nil
		default:
			return []Value{Nil()}, nil
		}
	}

	base, ok := args[1].AsInt64()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'tonumber' (integer expected)"}
	}
	if base < 2 || base > 36 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'tonumber' (base out of range)"}
	}
	s, ok := val.AsString()
	if !ok {
		return []Value{Nil()}, nil
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return []Value{Nil()}, nil
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		s = s[1:]
	}
	if s == "" {
		return []Value{Nil()}, nil
	}
	var acc uint64
	for i := 0; i < len(s); i++ {
		d := digitInBase(s[i], int(base))
		if d < 0 {
			return []Value{Nil()}, nil
		}
		acc = acc*uint64(base) + uint64(d)
	}
	res := int64(acc)
	if neg {
		res = -res
	}
	return []Value{Int64(res)}, nil
}

func digitInBase(b byte, base int) int {
	var d int
	switch {
	case b >= '0' && b <= '9':
		d = int(b - '0')
	case b >= 'a' && b <= 'z':
		d = int(b-'a') + 10
	case b >= 'A' && b <= 'Z':
		d = int(b-'A') + 10
	default:
		return -1
	}
	if d >= base {
		return -1
	}
	return d
}

func (st *evalState) fnSelect(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'select' (number or '#' expected)"}
	}
	idxVal := args[0]
	rest := args[1:]
	if s, ok := idxVal.AsString(); ok && s == "#" {
		return []Value{Int64(int64(len(rest)))}, nil
	}
	n, ok := toIntOperand(idxVal)
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'select' (number expected)"}
	}
	if n < 0 {
		n = int64(len(rest)) + n + 1
	}
	if n < 1 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'select' (index out of range)"}
	}
	if n > int64(len(rest)) {
		return nil, nil
	}
	return append([]Value(nil), rest[n-1:]...), nil
}

func (st *evalState) fnError(args []Value) ([]Value, error) {
	v := argAt(args, 0)
	msg := v.String()
	if v.IsNil() {
		msg = "error"
	}
	return nil, &Error{
		Kind:      ErrRuntime,
		Msg:       msg,
		hasThrown: true,
		thrown:    v,
	}
}

func (st *evalState) fnAssert(args []Value) ([]Value, error) {
	if len(args) == 0 || !args[0].Truthy() {
		if len(args) >= 2 && !args[1].IsNil() {
			return nil, &Error{
				Kind:      ErrRuntime,
				Msg:       args[1].String(),
				hasThrown: true,
				thrown:    args[1],
			}
		}
		return nil, &Error{
			Kind:      ErrRuntime,
			Msg:       "assertion failed!",
			hasThrown: true,
			thrown:    String("assertion failed!"),
		}
	}
	return args, nil
}

func extractErrValue(err error) Value {
	var luaErr *Error
	if errors.As(err, &luaErr) {
		if luaErr.hasThrown {
			return luaErr.thrown
		}
		return String(luaErr.Msg)
	}
	return String(err.Error())
}

func isLimitError(err error) bool {
	var luaErr *Error
	return errors.As(err, &luaErr) && luaErr.Kind == ErrLimit
}

func (st *evalState) fnPCall(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'pcall' (value expected)"}
	}
	rets, err := st.callValue(args[0], args[1:], 0, 0)
	if err != nil {
		// Limits MUST NEVER be caught by pcall.
		if isLimitError(err) {
			return nil, err
		}
		return []Value{Bool(false), extractErrValue(err)}, nil
	}
	out := make([]Value, 1+len(rets))
	out[0] = Bool(true)
	copy(out[1:], rets)
	return out, nil
}

func (st *evalState) fnXPCall(args []Value) ([]Value, error) {
	if len(args) < 2 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'xpcall' (function expected)"}
	}
	fn := args[0]
	msgh := args[1]
	if msgh.kind != KindFunction {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'xpcall' (function expected)"}
	}
	rets, err := st.callValue(fn, args[2:], 0, 0)
	if err != nil {
		// Limits MUST NEVER be caught by xpcall.
		if isLimitError(err) {
			return nil, err
		}
		errVal := extractErrValue(err)
		mRets, mErr := st.callValue(msgh, []Value{errVal}, 0, 0)
		if mErr != nil {
			if isLimitError(mErr) {
				return nil, mErr
			}
			return []Value{Bool(false), String("error in error handling")}, nil
		}
		return []Value{Bool(false), argAt(mRets, 0)}, nil
	}
	out := make([]Value, 1+len(rets))
	out[0] = Bool(true)
	copy(out[1:], rets)
	return out, nil
}

// --- Sandboxed require ---

func validateModuleName(modname string) (string, error) {
	if modname == "" {
		return "", fmt.Errorf("empty module name")
	}
	if strings.HasPrefix(modname, "/") || strings.ContainsRune(modname, '\\') {
		return "", fmt.Errorf("invalid module path %q", modname)
	}
	normalized := strings.ReplaceAll(modname, ".", "/")
	parts := strings.Split(normalized, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid module path segment in %q", modname)
		}
	}
	return strings.Join(parts, "/") + ".lua", nil
}

func (st *evalState) fnRequire(args []Value) ([]Value, error) {
	modname, ok := argAt(args, 0).AsString()
	if !ok {
		return nil, &Error{Kind: ErrRequire, Msg: "bad argument #1 to 'require' (string expected)"}
	}
	if st.fs == nil {
		return nil, &Error{Kind: ErrRequire, Msg: fmt.Sprintf("cannot require %q without VFS", modname)}
	}
	logicalPath, err := validateModuleName(modname)
	if err != nil {
		return nil, &Error{Kind: ErrRequire, LogicalPath: modname, Msg: err.Error()}
	}

	if cached, exists := st.loaded.GetString(logicalPath); exists && !cached.IsNil() {
		return []Value{cached}, nil
	}

	for _, active := range st.loadingStack {
		if active == logicalPath {
			chain := append(append([]string(nil), st.loadingStack...), logicalPath)
			return nil, WithContext(st.fs, &Error{
				Kind:        ErrRequire,
				LogicalPath: logicalPath,
				Msg:         fmt.Sprintf("circular require detected: %s", strings.Join(chain, " -> ")),
			}, logicalPath)
		}
	}

	remaining := st.limits.MaxBytes - st.totalBytes
	if remaining <= 0 {
		return nil, st.limitErr(0, 0, fmt.Sprintf("MaxBytes limit (%d) exceeded while requiring %s", st.limits.MaxBytes, logicalPath))
	}

	src, err := st.fs.ReadFileLimit(logicalPath, int64(remaining))
	if err != nil {
		if errors.Is(err, vfs.ErrTooLarge) {
			return nil, WithContext(st.fs, &Error{
				Kind:        ErrLimit,
				LogicalPath: logicalPath,
				Msg:         fmt.Sprintf("module %s exceeds remaining MaxBytes budget (%d)", logicalPath, remaining),
				Cause:       err,
			}, logicalPath)
		}
		return nil, WithContext(st.fs, &Error{
			Kind:        ErrRequire,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("module %q not found", modname),
			Cause:       err,
		}, logicalPath)
	}
	st.totalBytes += len(src)
	if st.totalBytes > st.limits.MaxBytes {
		return nil, st.limitErr(0, 0, fmt.Sprintf("cumulative MaxBytes limit (%d) exceeded", st.limits.MaxBytes))
	}

	b, err := parseChunk(src, logicalPath, st.limits.MaxCallDepth)
	if err != nil {
		return nil, WithContext(st.fs, err, logicalPath)
	}

	st.loadingStack = append(st.loadingStack, logicalPath)
	defer func() {
		st.loadingStack = st.loadingStack[:len(st.loadingStack)-1]
	}()

	modFn := &luaFunc{
		name:   logicalPath,
		vararg: true,
		body:   b,
		env:    nil,
		path:   logicalPath,
		src:    src,
	}
	rets, err := st.callLuaFunc(modFn, []Value{String(modname), String(logicalPath)}, 0, 0)
	if err != nil {
		return nil, WithContext(st.fs, err, logicalPath)
	}
	res := Bool(true)
	if len(rets) > 0 && !rets[0].IsNil() {
		res = rets[0]
	}
	st.loaded.SetString(logicalPath, res)
	return []Value{res}, nil
}

// --- table library ---

func (st *evalState) fnTableInsert(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'table.insert' (table expected)"}
	}
	n := tbl.Len()
	var pos int64
	var val Value
	switch len(args) {
	case 2:
		pos = n + 1
		val = args[1]
	case 3:
		p, ok := toIntOperand(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.insert' (integer expected)"}
		}
		pos = p
		val = args[2]
		if pos < 1 || pos > n+1 {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.insert' (position out of bounds)"}
		}
	default:
		return nil, &Error{Kind: ErrRuntime, Msg: "wrong number of arguments to 'table.insert'"}
	}
	if err := st.chargeAlloc(1, 0, 0); err != nil {
		return nil, err
	}
	for i := n; i >= pos; i-- {
		if err := st.chargeStep(0, 0); err != nil {
			return nil, err
		}
		v, _ := tbl.GetInt(i)
		tbl.SetInt(i+1, v)
	}
	tbl.SetInt(pos, val)
	return nil, nil
}

func (st *evalState) fnTableRemove(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'table.remove' (table expected)"}
	}
	n := tbl.Len()
	pos := n
	if len(args) >= 2 && !args[1].IsNil() {
		p, ok := toIntOperand(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.remove' (integer expected)"}
		}
		pos = p
	}
	if pos != n && (pos < 1 || pos > n+1) {
		return nil, &Error{Kind: ErrRuntime, Msg: "position out of bounds in 'table.remove'"}
	}
	if pos < 1 || pos > n {
		return []Value{Nil()}, nil
	}
	removed, _ := tbl.GetInt(pos)
	for i := pos; i < n; i++ {
		if err := st.chargeStep(0, 0); err != nil {
			return nil, err
		}
		v, _ := tbl.GetInt(i + 1)
		tbl.SetInt(i, v)
	}
	tbl.SetInt(n, Nil())
	return []Value{removed}, nil
}

func (st *evalState) fnTableConcat(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'table.concat' (table expected)"}
	}
	sep := ""
	if len(args) >= 2 && !args[1].IsNil() {
		s, ok := toConcatString(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.concat' (string expected)"}
		}
		sep = s
	}
	i := int64(1)
	if len(args) >= 3 && !args[2].IsNil() {
		v, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'table.concat' (integer expected)"}
		}
		i = v
	}
	j := tbl.Len()
	if len(args) >= 4 && !args[3].IsNil() {
		v, ok := toIntOperand(args[3])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #4 to 'table.concat' (integer expected)"}
		}
		j = v
	}
	if i > j {
		return []Value{String("")}, nil
	}
	var b strings.Builder
	for k := i; k <= j; k++ {
		if err := st.chargeStep(0, 0); err != nil {
			return nil, err
		}
		v, exists := tbl.GetInt(k)
		if !exists {
			v = Nil()
		}
		s, ok := toConcatString(v)
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid value (%s) at index %d in table for 'concat'", v.Kind(), k)}
		}
		if k > i {
			b.WriteString(sep)
		}
		b.WriteString(s)
		if b.Len() > st.limits.MaxBytes {
			return nil, st.limitErr(0, 0, "table.concat result exceeds MaxBytes")
		}
		if k == j {
			break
		}
	}
	if err := st.chargeAlloc(1+(b.Len()/64), 0, 0); err != nil {
		return nil, err
	}
	return []Value{String(b.String())}, nil
}

func (st *evalState) fnTableSort(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'table.sort' (table expected)"}
	}
	var comp Value
	if len(args) >= 2 && !args[1].IsNil() {
		if args[1].kind != KindFunction {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.sort' (function expected)"}
		}
		comp = args[1]
	}
	n := tbl.Len()
	if n <= 1 {
		return nil, nil
	}
	if n > int64(st.limits.MaxAllocCells) {
		return nil, st.limitErr(0, 0, "table too large for sort")
	}
	arr := make([]Value, n)
	for i := int64(0); i < n; i++ {
		arr[i] = tbl.Get(Int64(i + 1))
	}

	var sortErr error
	sort.SliceStable(arr, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if err := st.chargeStep(0, 0); err != nil {
			sortErr = err
			return false
		}
		if comp.kind == KindFunction {
			rets, err := st.callValue(comp, []Value{arr[i], arr[j]}, 0, 0)
			if err != nil {
				sortErr = err
				return false
			}
			return argAt(rets, 0).Truthy()
		}
		less, err := st.compareLess(arr[i], arr[j], 0, 0)
		if err != nil {
			sortErr = err
			return false
		}
		return less
	})
	if sortErr != nil {
		return nil, sortErr
	}
	for i := int64(0); i < n; i++ {
		tbl.SetInt(i+1, arr[i])
	}
	return nil, nil
}

func (st *evalState) fnTableUnpack(args []Value) ([]Value, error) {
	tbl, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'unpack' (table expected)"}
	}
	i := int64(1)
	if len(args) >= 2 && !args[1].IsNil() {
		v, ok := toIntOperand(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'unpack' (integer expected)"}
		}
		i = v
	}
	j := tbl.Len()
	if len(args) >= 3 && !args[2].IsNil() {
		v, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'unpack' (integer expected)"}
		}
		j = v
	}
	if i > j {
		return nil, nil
	}
	span := uint64(j) - uint64(i)
	maxResults := uint64(65536)
	if uint64(st.limits.MaxAllocCells) < maxResults {
		maxResults = uint64(st.limits.MaxAllocCells)
	}
	if span >= maxResults {
		return nil, st.limitErr(0, 0, "too many results to unpack")
	}
	count := int(span + 1)
	if err := st.chargeAlloc(count, 0, 0); err != nil {
		return nil, err
	}
	out := make([]Value, count)
	for offset := 0; offset < count; offset++ {
		if err := st.chargeStep(0, 0); err != nil {
			return nil, err
		}
		out[offset] = tbl.Get(Int64(i + int64(offset)))
	}
	return out, nil
}

func (st *evalState) fnTablePack(args []Value) ([]Value, error) {
	if err := st.chargeAlloc(1+len(args), 0, 0); err != nil {
		return nil, err
	}
	tbl := NewTable()
	for i, v := range args {
		tbl.SetInt(int64(i+1), v)
	}
	tbl.SetString("n", Int64(int64(len(args))))
	return []Value{TableValue(tbl)}, nil
}

func (st *evalState) fnTableMove(args []Value) ([]Value, error) {
	src, ok := argAt(args, 0).AsTable()
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'table.move' (table expected)"}
	}
	f, ok := toIntOperand(argAt(args, 1))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'table.move' (integer expected)"}
	}
	e, ok := toIntOperand(argAt(args, 2))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'table.move' (integer expected)"}
	}
	t, ok := toIntOperand(argAt(args, 3))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #4 to 'table.move' (integer expected)"}
	}
	dst := src
	if len(args) >= 5 && !args[4].IsNil() {
		d, ok := args[4].AsTable()
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #5 to 'table.move' (table expected)"}
		}
		dst = d
	}
	if e >= f {
		span := uint64(e) - uint64(f)
		if span >= uint64(st.limits.MaxAllocCells) || span >= 1<<30 {
			return nil, st.limitErr(0, 0, "too many elements to move")
		}
		if span > uint64(math.MaxInt64)-uint64(t) {
			return nil, &Error{Kind: ErrRuntime, Msg: "destination wrap around in 'table.move'"}
		}
		count := int(span + 1)
		if err := st.chargeAlloc(count, 0, 0); err != nil {
			return nil, err
		}
		if t > f && dst == src {
			for offset := count - 1; offset >= 0; offset-- {
				if err := st.chargeStep(0, 0); err != nil {
					return nil, err
				}
				dst.SetInt(t+int64(offset), src.Get(Int64(f+int64(offset))))
			}
		} else {
			for offset := 0; offset < count; offset++ {
				if err := st.chargeStep(0, 0); err != nil {
					return nil, err
				}
				dst.SetInt(t+int64(offset), src.Get(Int64(f+int64(offset))))
			}
		}
	}
	return []Value{TableValue(dst)}, nil
}

// --- string library ---

func luaStrArg(args []Value, idx int, fn string) (string, error) {
	v := argAt(args, idx)
	if v.kind == KindString {
		return v.s, nil
	}
	if v.kind == KindInt || v.kind == KindFloat {
		return v.String(), nil
	}
	return "", &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #%d to '%s' (string expected, got %s)", idx+1, fn, v.Kind())}
}

func posRelat(pos, length int64) int64 {
	if pos >= 0 {
		return pos
	}
	if -pos > length {
		return 0
	}
	return length + pos + 1
}

func (st *evalState) fnStringLen(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.len")
	if err != nil {
		return nil, err
	}
	return []Value{Int64(int64(len(s)))}, nil
}

func (st *evalState) fnStringSub(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.sub")
	if err != nil {
		return nil, err
	}
	iArg, ok := toIntOperand(argAt(args, 1))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'string.sub' (integer expected)"}
	}
	n := int64(len(s))
	jArg := n
	if len(args) >= 3 && !args[2].IsNil() {
		j, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'string.sub' (integer expected)"}
		}
		jArg = j
	}
	start := posRelat(iArg, n)
	end := posRelat(jArg, n)
	if start < 1 {
		start = 1
	}
	if end > n {
		end = n
	}
	if start > end {
		return []Value{String("")}, nil
	}
	return []Value{String(s[start-1 : end])}, nil
}

func (st *evalState) fnStringLower(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.lower")
	if err != nil {
		return nil, err
	}
	return []Value{String(foldASCII(s))}, nil
}

func (st *evalState) fnStringUpper(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.upper")
	if err != nil {
		return nil, err
	}
	b := []byte(s)
	changed := false
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
			changed = true
		}
	}
	if !changed {
		return []Value{String(s)}, nil
	}
	return []Value{String(string(b))}, nil
}

func (st *evalState) fnStringRep(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.rep")
	if err != nil {
		return nil, err
	}
	n, ok := toIntOperand(argAt(args, 1))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'string.rep' (integer expected)"}
	}
	sep := ""
	if len(args) >= 3 && !args[2].IsNil() {
		sp, err := luaStrArg(args, 2, "string.rep")
		if err != nil {
			return nil, err
		}
		sep = sp
	}
	if n <= 0 || (s == "" && sep == "") {
		return []Value{String("")}, nil
	}
	if n == 1 {
		if len(s) > st.limits.MaxBytes {
			return nil, st.limitErr(0, 0, "resulting string too large in 'string.rep'")
		}
		if err := st.chargeAlloc(1+(len(s)/64), 0, 0); err != nil {
			return nil, err
		}
		return []Value{String(s)}, nil
	}
	// Guard against overflow / excessive allocation before building string.
	maxBytes := uint64(st.limits.MaxBytes)
	sLen := uint64(len(s))
	sepLen := uint64(len(sep))
	unit := sLen + sepLen
	if uint64(n) > (maxBytes+sepLen)/unit {
		return nil, st.limitErr(0, 0, "resulting string too large in 'string.rep'")
	}
	total := uint64(n)*sLen + uint64(n-1)*sepLen
	if total > maxBytes {
		return nil, st.limitErr(0, 0, "resulting string too large in 'string.rep'")
	}
	if err := st.chargeAlloc(1+int(total/64), 0, 0); err != nil {
		return nil, err
	}
	if sep == "" {
		return []Value{String(strings.Repeat(s, int(n)))}, nil
	}
	var b strings.Builder
	b.Grow(int(total))
	for i := int64(0); i < n; i++ {
		if i > 0 {
			if i&4095 == 0 {
				if err := st.chargeStep(0, 0); err != nil {
					return nil, err
				}
			}
			b.WriteString(sep)
		}
		b.WriteString(s)
	}
	return []Value{String(b.String())}, nil
}

func (st *evalState) fnStringReverse(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.reverse")
	if err != nil {
		return nil, err
	}
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return []Value{String(string(b))}, nil
}

func (st *evalState) fnStringByte(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.byte")
	if err != nil {
		return nil, err
	}
	n := int64(len(s))
	iArg := int64(1)
	if len(args) >= 2 && !args[1].IsNil() {
		v, ok := toIntOperand(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'string.byte' (integer expected)"}
		}
		iArg = v
	}
	jArg := iArg
	if len(args) >= 3 && !args[2].IsNil() {
		v, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'string.byte' (integer expected)"}
		}
		jArg = v
	}
	start := posRelat(iArg, n)
	end := posRelat(jArg, n)
	if start < 1 {
		start = 1
	}
	if end > n {
		end = n
	}
	if start > end {
		return nil, nil
	}
	out := make([]Value, 0, end-start+1)
	for k := start - 1; k < end; k++ {
		out = append(out, Int64(int64(s[k])))
	}
	return out, nil
}

func (st *evalState) fnStringChar(args []Value) ([]Value, error) {
	if err := st.chargeAlloc(1+(len(args)/64), 0, 0); err != nil {
		return nil, err
	}
	buf := make([]byte, len(args))
	for i, a := range args {
		v, ok := toIntOperand(a)
		if !ok || v < 0 || v > 255 {
			return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #%d to 'string.char' (value out of range)", i+1)}
		}
		buf[i] = byte(v)
	}
	return []Value{String(string(buf))}, nil
}

func (st *evalState) fnStringFormat(args []Value) ([]Value, error) {
	fmtStr, err := luaStrArg(args, 0, "string.format")
	if err != nil {
		return nil, err
	}
	argIdx := 1
	var out strings.Builder
	for i := 0; i < len(fmtStr); i++ {
		if fmtStr[i] != '%' {
			if out.Len()+1 > st.limits.MaxBytes {
				return nil, st.limitErr(0, 0, "string.format result exceeds MaxBytes")
			}
			out.WriteByte(fmtStr[i])
			continue
		}
		i++
		if i >= len(fmtStr) {
			return nil, &Error{Kind: ErrRuntime, Msg: "invalid format (ends with '%')"}
		}
		if fmtStr[i] == '%' {
			if out.Len()+1 > st.limits.MaxBytes {
				return nil, st.limitErr(0, 0, "string.format result exceeds MaxBytes")
			}
			out.WriteByte('%')
			continue
		}
		specStart := i - 1
		var hasMinus, hasPlus, hasSpace, hasHash, hasZero bool
		for i < len(fmtStr) {
			switch fmtStr[i] {
			case '-':
				hasMinus = true
			case '+':
				hasPlus = true
			case ' ':
				hasSpace = true
			case '#':
				hasHash = true
			case '0':
				hasZero = true
			default:
				goto flagsDone
			}
			i++
		}
	flagsDone:
		width := 0
		for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
			d := int(fmtStr[i] - '0')
			if width > (st.limits.MaxBytes-d)/10 {
				return nil, st.limitErr(0, 0, "format width exceeds MaxBytes")
			}
			width = width*10 + d
			i++
		}
		hasDot := false
		prec := 0
		if i < len(fmtStr) && fmtStr[i] == '.' {
			hasDot = true
			i++
			for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
				d := int(fmtStr[i] - '0')
				if prec > (st.limits.MaxBytes-d)/10 {
					return nil, st.limitErr(0, 0, "format precision exceeds MaxBytes")
				}
				prec = prec*10 + d
				i++
			}
		}
		if i >= len(fmtStr) {
			return nil, &Error{Kind: ErrRuntime, Msg: "invalid format specifier"}
		}
		conv := fmtStr[i]
		spec := fmtStr[specStart : i+1]
		if out.Len()+width > st.limits.MaxBytes {
			return nil, st.limitErr(0, 0, "string.format result exceeds MaxBytes")
		}
		if st.allocCells+1+(out.Len()+width)/64 > st.limits.MaxAllocCells {
			return nil, st.limitErr(0, 0, "string.format exceeds MaxAllocCells")
		}
		if conv != 'f' && conv != 'e' && conv != 'E' && conv != 'g' && conv != 'G' && conv != 's' {
			if prec > st.limits.MaxBytes {
				return nil, st.limitErr(0, 0, "format precision exceeds MaxBytes")
			}
		} else if conv != 's' && out.Len()+prec > st.limits.MaxBytes {
			return nil, st.limitErr(0, 0, "string.format result exceeds MaxBytes")
		}
		if conv != 's' && conv != 'q' && conv != 'c' && st.allocCells+1+(out.Len()+prec)/64 > st.limits.MaxAllocCells {
			return nil, st.limitErr(0, 0, "string.format exceeds MaxAllocCells")
		}

		if argIdx >= len(args) {
			return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #%d to 'string.format' (no value)", argIdx+1)}
		}
		val := args[argIdx]
		argIdx++

		var piece string
		switch conv {
		case 'd', 'i':
			if hasHash {
				return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid conversion '%s' to 'format'", spec)}
			}
			n, ok := toIntOperand(val)
			if !ok {
				return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'string.format' (integer expected)"}
			}
			goSpec := strings.ReplaceAll(spec, "i", "d")
			piece = fmt.Sprintf(goSpec, n)
		case 'u', 'o', 'x', 'X':
			if hasPlus || hasSpace || (conv == 'u' && hasHash) {
				return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid conversion '%s' to 'format'", spec)}
			}
			n, ok := toIntOperand(val)
			if !ok {
				return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'string.format' (integer expected)"}
			}
			if conv == 'u' {
				goSpec := strings.ReplaceAll(spec, "u", "d")
				piece = fmt.Sprintf(goSpec, uint64(n))
			} else {
				piece = formatLuaBaseInt(uint64(n), conv, hasMinus, hasHash, hasZero, width, hasDot, prec)
			}
		case 'f', 'e', 'E', 'g', 'G':
			f, ok := toFloatOperand(val)
			if !ok {
				return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'string.format' (number expected)"}
			}
			if math.IsNaN(f) || math.IsInf(f, 0) {
				piece = formatLuaNonFiniteFloat(f, conv, hasMinus, hasPlus, hasSpace, width)
			} else {
				piece = fmt.Sprintf(spec, f)
			}
		case 'c':
			if hasPlus || hasSpace || hasHash || hasZero || hasDot {
				return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid conversion '%s' to 'format'", spec)}
			}
			n, ok := toIntOperand(val)
			if !ok {
				return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'string.format' (integer expected)"}
			}
			ch := string([]byte{byte(n)})
			if width > 0 {
				cSpec := spec[:len(spec)-1] + "s"
				piece = fmt.Sprintf(cSpec, ch)
			} else {
				piece = ch
			}
		case 's':
			if hasPlus || hasSpace || hasHash || hasZero {
				return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid conversion '%s' to 'format'", spec)}
			}
			formatted, ferr := formatLuaString(val.String(), spec, hasMinus, width, hasDot, prec)
			if ferr != nil {
				return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("bad argument #%d to 'format' (%s)", argIdx, ferr.Error())}
			}
			piece = formatted
		case 'q':
			if spec != "%q" {
				return nil, &Error{Kind: ErrRuntime, Msg: "specifier '%q' cannot have modifiers"}
			}
			q, err := quoteLuaValue(val)
			if err != nil {
				return nil, err
			}
			piece = q
		default:
			return nil, &Error{Kind: ErrRuntime, Msg: fmt.Sprintf("invalid conversion '%%%c' to 'format'", conv)}
		}
		if out.Len()+len(piece) > st.limits.MaxBytes {
			return nil, st.limitErr(0, 0, "string.format result exceeds MaxBytes")
		}
		out.WriteString(piece)
	}
	if err := st.chargeAlloc(1+(out.Len()/64), 0, 0); err != nil {
		return nil, err
	}
	return []Value{String(out.String())}, nil
}

func formatLuaBaseInt(u uint64, conv byte, hasMinus, hasHash, hasZero bool, width int, hasDot bool, prec int) string {
	base := 16
	if conv == 'o' {
		base = 8
	}
	var digits string
	if u == 0 && hasDot && prec == 0 {
		digits = ""
	} else {
		digits = strconv.FormatUint(u, base)
		if conv == 'X' {
			digits = strings.ToUpper(digits)
		}
	}
	if hasDot && len(digits) < prec {
		digits = strings.Repeat("0", prec-len(digits)) + digits
	}
	prefix := ""
	if hasHash {
		if conv == 'o' {
			if digits == "" || digits[0] != '0' {
				digits = "0" + digits
			}
		} else if u != 0 {
			if conv == 'X' {
				prefix = "0X"
			} else {
				prefix = "0x"
			}
		}
	}
	totalLen := len(prefix) + len(digits)
	if width <= totalLen {
		return prefix + digits
	}
	padLen := width - totalLen
	if hasZero && !hasMinus && !hasDot {
		return prefix + strings.Repeat("0", padLen) + digits
	}
	pad := strings.Repeat(" ", padLen)
	if hasMinus {
		return prefix + digits + pad
	}
	return pad + prefix + digits
}

func formatLuaNonFiniteFloat(f float64, conv byte, hasMinus, hasPlus, hasSpace bool, width int) string {
	upper := conv == 'E' || conv == 'G'
	var body string
	switch {
	case math.IsNaN(f):
		if upper {
			body = "NAN"
		} else {
			body = "nan"
		}
	case math.IsInf(f, -1):
		if upper {
			body = "-INF"
		} else {
			body = "-inf"
		}
	default:
		sign := ""
		if hasPlus {
			sign = "+"
		} else if hasSpace {
			sign = " "
		}
		if upper {
			body = sign + "INF"
		} else {
			body = sign + "inf"
		}
	}
	if width <= len(body) {
		return body
	}
	pad := strings.Repeat(" ", width-len(body))
	if hasMinus {
		return body + pad
	}
	return pad + body
}

func formatLuaString(s string, spec string, hasMinus bool, width int, hasDot bool, prec int) (string, error) {
	if spec != "%s" && strings.IndexByte(s, 0) >= 0 {
		return "", errors.New("string contains zeros")
	}
	if hasDot && prec < len(s) {
		s = s[:prec]
	}
	if width <= len(s) {
		return s, nil
	}
	pad := strings.Repeat(" ", width-len(s))
	if hasMinus {
		return s + pad, nil
	}
	return pad + s, nil
}

func quoteLuaValue(v Value) (string, error) {
	switch v.kind {
	case KindNil:
		return "nil", nil
	case KindBool:
		return v.String(), nil
	case KindInt:
		if v.i == math.MinInt64 {
			return "0x8000000000000000", nil
		}
		return strconv.FormatInt(v.i, 10), nil
	case KindFloat:
		if math.IsNaN(v.f) {
			return "(0/0)", nil
		}
		if math.IsInf(v.f, 1) {
			return "1e9999", nil
		}
		if math.IsInf(v.f, -1) {
			return "-1e9999", nil
		}
		return strconv.FormatFloat(v.f, 'x', -1, 64), nil
	case KindString:
		var b strings.Builder
		b.WriteByte('"')
		for i := 0; i < len(v.s); i++ {
			c := v.s[i]
			switch c {
			case '"', '\\', '\n':
				b.WriteByte('\\')
				if c == '\n' {
					b.WriteByte('n')
				} else {
					b.WriteByte(c)
				}
			case '\r':
				b.WriteString("\\r")
			default:
				if c < 0x20 || c == 0x7f {
					fmt.Fprintf(&b, "\\%03d", c)
				} else {
					b.WriteByte(c)
				}
			}
		}
		b.WriteByte('"')
		return b.String(), nil
	default:
		return "", &Error{Kind: ErrRuntime, Msg: "bad argument to 'string.format' (value has no literal form)"}
	}
}

func (st *evalState) fnStringFind(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.find")
	if err != nil {
		return nil, err
	}
	pat, err := luaStrArg(args, 1, "string.find")
	if err != nil {
		return nil, err
	}
	n := int64(len(s))
	initPos := int64(1)
	if len(args) >= 3 && !args[2].IsNil() {
		v, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'string.find' (integer expected)"}
		}
		initPos = posRelat(v, n)
		if initPos < 1 {
			initPos = 1
		}
	}
	plain := false
	if len(args) >= 4 {
		plain = args[3].Truthy()
	}
	if initPos > n+1 {
		return []Value{Nil()}, nil
	}
	if plain || !strings.ContainsAny(pat, "^$()%.[]*+-?") {
		if pat == "" {
			return []Value{Int64(initPos), Int64(initPos - 1)}, nil
		}
		idx := strings.Index(s[initPos-1:], pat)
		if idx < 0 {
			return []Value{Nil()}, nil
		}
		start := initPos + int64(idx)
		end := start + int64(len(pat)) - 1
		return []Value{Int64(start), Int64(end)}, nil
	}
	start, end, caps, ok, err := luaPatternFind(st, s, pat, int(initPos-1))
	if err != nil {
		return nil, err
	}
	if !ok {
		return []Value{Nil()}, nil
	}
	out := []Value{Int64(int64(start + 1)), Int64(int64(end))}
	out = append(out, caps...)
	return out, nil
}

func (st *evalState) fnStringMatch(args []Value) ([]Value, error) {
	s, err := luaStrArg(args, 0, "string.match")
	if err != nil {
		return nil, err
	}
	pat, err := luaStrArg(args, 1, "string.match")
	if err != nil {
		return nil, err
	}
	n := int64(len(s))
	initPos := int64(1)
	if len(args) >= 3 && !args[2].IsNil() {
		v, ok := toIntOperand(args[2])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #3 to 'string.match' (integer expected)"}
		}
		initPos = posRelat(v, n)
		if initPos < 1 {
			initPos = 1
		}
	}
	if initPos > n+1 {
		return []Value{Nil()}, nil
	}
	start, end, caps, ok, err := luaPatternFind(st, s, pat, int(initPos-1))
	if err != nil {
		return nil, err
	}
	if !ok {
		return []Value{Nil()}, nil
	}
	if len(caps) > 0 {
		return caps, nil
	}
	return []Value{String(s[start:end])}, nil
}

// --- Minimal bounded Lua pattern matcher (find / match) ---

type patCapture struct {
	init int
	len  int // -1 unfinished, -2 position capture
}

type patState struct {
	st       *evalState
	src      string
	pat      string
	captures []patCapture
	depth    int
}

func luaPatternFind(st *evalState, src, pat string, initIdx int) (int, int, []Value, bool, error) {
	anchor := false
	pIdx := 0
	if len(pat) > 0 && pat[0] == '^' {
		anchor = true
		pIdx = 1
	}
	ps := &patState{st: st, src: src, pat: pat}
	for pos := initIdx; pos <= len(src); pos++ {
		if err := st.chargeStep(0, 0); err != nil {
			return 0, 0, nil, false, err
		}
		ps.captures = ps.captures[:0]
		ps.depth = 0
		endPos, matched, err := ps.match(pos, pIdx)
		if err != nil {
			return 0, 0, nil, false, err
		}
		if matched {
			caps, err := ps.collectCaptures()
			if err != nil {
				return 0, 0, nil, false, err
			}
			return pos, endPos, caps, true, nil
		}
		if anchor {
			break
		}
	}
	return 0, 0, nil, false, nil
}

func (ps *patState) collectCaptures() ([]Value, error) {
	out := make([]Value, 0, len(ps.captures))
	for _, c := range ps.captures {
		if c.len == -1 {
			return nil, &Error{Kind: ErrRuntime, Msg: "unfinished capture in pattern"}
		}
		if c.len == -2 {
			out = append(out, Int64(int64(c.init+1)))
		} else {
			out = append(out, String(ps.src[c.init:c.init+c.len]))
		}
	}
	return out, nil
}

func (ps *patState) match(sPos, pPos int) (int, bool, error) {
	ps.depth++
	if ps.depth > 200 {
		ps.depth--
		return 0, false, &Error{Kind: ErrLimit, Msg: "pattern too complex"}
	}
	defer func() { ps.depth-- }()

	if err := ps.st.chargeStep(0, 0); err != nil {
		return 0, false, err
	}

	for pPos < len(ps.pat) {
		switch ps.pat[pPos] {
		case '(':
			if pPos+1 < len(ps.pat) && ps.pat[pPos+1] == ')' {
				idx := len(ps.captures)
				ps.captures = append(ps.captures, patCapture{init: sPos, len: -2})
				endPos, ok, err := ps.match(sPos, pPos+2)
				if !ok {
					ps.captures = ps.captures[:idx]
				}
				return endPos, ok, err
			}
			idx := len(ps.captures)
			ps.captures = append(ps.captures, patCapture{init: sPos, len: -1})
			endPos, ok, err := ps.match(sPos, pPos+1)
			if !ok {
				ps.captures = ps.captures[:idx]
			}
			return endPos, ok, err
		case ')':
			closedIdx := -1
			for i := len(ps.captures) - 1; i >= 0; i-- {
				if ps.captures[i].len == -1 {
					closedIdx = i
					break
				}
			}
			if closedIdx < 0 {
				return 0, false, &Error{Kind: ErrRuntime, Msg: "invalid pattern capture"}
			}
			ps.captures[closedIdx].len = sPos - ps.captures[closedIdx].init
			endPos, ok, err := ps.match(sPos, pPos+1)
			if !ok {
				ps.captures[closedIdx].len = -1
			}
			return endPos, ok, err
		case '$':
			if pPos+1 == len(ps.pat) {
				return sPos, sPos == len(ps.src), nil
			}
		}

		classEnd, err := ps.classEnd(pPos)
		if err != nil {
			return 0, false, err
		}
		var quant byte
		if classEnd < len(ps.pat) {
			q := ps.pat[classEnd]
			if q == '*' || q == '+' || q == '-' || q == '?' {
				quant = q
			}
		}

		singleMatch := sPos < len(ps.src) && ps.matchClass(ps.src[sPos], pPos, classEnd)
		switch quant {
		case '?':
			if singleMatch {
				if endPos, ok, err := ps.match(sPos+1, classEnd+1); err != nil {
					return 0, false, err
				} else if ok {
					return endPos, true, nil
				}
			}
			pPos = classEnd + 1
		case '*':
			return ps.maxExpand(sPos, pPos, classEnd)
		case '+':
			if !singleMatch {
				return 0, false, nil
			}
			return ps.maxExpand(sPos+1, pPos, classEnd)
		case '-':
			return ps.minExpand(sPos, pPos, classEnd)
		default:
			if !singleMatch {
				return 0, false, nil
			}
			sPos++
			pPos = classEnd
		}
	}
	return sPos, true, nil
}

func (ps *patState) maxExpand(sPos, pPos, classEnd int) (int, bool, error) {
	i := 0
	for sPos+i < len(ps.src) && ps.matchClass(ps.src[sPos+i], pPos, classEnd) {
		i++
	}
	for i >= 0 {
		endPos, ok, err := ps.match(sPos+i, classEnd+1)
		if err != nil || ok {
			return endPos, ok, err
		}
		i--
	}
	return 0, false, nil
}

func (ps *patState) minExpand(sPos, pPos, classEnd int) (int, bool, error) {
	for {
		endPos, ok, err := ps.match(sPos, classEnd+1)
		if err != nil || ok {
			return endPos, ok, err
		}
		if sPos < len(ps.src) && ps.matchClass(ps.src[sPos], pPos, classEnd) {
			sPos++
		} else {
			return 0, false, nil
		}
	}
}

func (ps *patState) classEnd(pPos int) (int, error) {
	switch ps.pat[pPos] {
	case '%':
		if pPos+1 >= len(ps.pat) {
			return 0, &Error{Kind: ErrRuntime, Msg: "malformed pattern (ends with '%')"}
		}
		return pPos + 2, nil
	case '[':
		p := pPos + 1
		if p < len(ps.pat) && ps.pat[p] == '^' {
			p++
		}
		if p < len(ps.pat) && ps.pat[p] == ']' {
			p++
		}
		for p < len(ps.pat) && ps.pat[p] != ']' {
			if ps.pat[p] == '%' && p+1 < len(ps.pat) {
				p += 2
			} else {
				p++
			}
		}
		if p >= len(ps.pat) {
			return 0, &Error{Kind: ErrRuntime, Msg: "malformed pattern (missing ']')"}
		}
		return p + 1, nil
	default:
		return pPos + 1, nil
	}
}

func (ps *patState) matchClass(c byte, pPos, classEnd int) bool {
	switch ps.pat[pPos] {
	case '.':
		return true
	case '%':
		return matchEscapeClass(c, ps.pat[pPos+1])
	case '[':
		neg := false
		p := pPos + 1
		end := classEnd - 1
		if p < end && ps.pat[p] == '^' {
			neg = true
			p++
		}
		matched := false
		for p < end {
			if ps.pat[p] == '%' && p+1 < end {
				if matchEscapeClass(c, ps.pat[p+1]) {
					matched = true
					break
				}
				p += 2
			} else if p+2 < end && ps.pat[p+1] == '-' {
				if c >= ps.pat[p] && c <= ps.pat[p+2] {
					matched = true
					break
				}
				p += 3
			} else {
				if c == ps.pat[p] {
					matched = true
					break
				}
				p++
			}
		}
		if neg {
			return !matched
		}
		return matched
	default:
		return c == ps.pat[pPos]
	}
}

func matchEscapeClass(c, cls byte) bool {
	res := false
	lower := cls
	if cls >= 'A' && cls <= 'Z' {
		lower = cls + ('a' - 'A')
	}
	switch lower {
	case 'a':
		res = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	case 'c':
		res = c < 0x20 || c == 0x7f
	case 'd':
		res = c >= '0' && c <= '9'
	case 'l':
		res = c >= 'a' && c <= 'z'
	case 'p':
		res = (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
	case 's':
		res = isLuaSpace(c)
	case 'u':
		res = c >= 'A' && c <= 'Z'
	case 'w':
		res = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	case 'x':
		res = isHexDigit(c)
	case 'z':
		res = c == 0
	default:
		return c == cls
	}
	if cls >= 'A' && cls <= 'Z' {
		return !res
	}
	return res
}

// --- math library (no forbidden math.* calls) ---

func (st *evalState) fnMathAbs(args []Value) ([]Value, error) {
	v, ok := toArithmeticNumber(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.abs' (number expected)"}
	}
	if v.kind == KindInt {
		if v.i < 0 {
			return []Value{Int64(-v.i)}, nil
		}
		return []Value{v}, nil
	}
	return []Value{Float64(math.Abs(v.f))}, nil
}

func (st *evalState) fnMathFloor(args []Value) ([]Value, error) {
	v, ok := toArithmeticNumber(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.floor' (number expected)"}
	}
	if v.kind == KindInt {
		return []Value{v}, nil
	}
	f := math.Floor(v.f)
	if i, exact := floatToExactInt64(f); exact {
		return []Value{Int64(i)}, nil
	}
	return []Value{Float64(f)}, nil
}

func (st *evalState) fnMathCeil(args []Value) ([]Value, error) {
	v, ok := toArithmeticNumber(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.ceil' (number expected)"}
	}
	if v.kind == KindInt {
		return []Value{v}, nil
	}
	f := math.Ceil(v.f)
	if i, exact := floatToExactInt64(f); exact {
		return []Value{Int64(i)}, nil
	}
	return []Value{Float64(f)}, nil
}

func (st *evalState) fnMathMin(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.min' (value expected)"}
	}
	best := args[0]
	for i := 1; i < len(args); i++ {
		less, err := st.compareLess(args[i], best, 0, 0)
		if err != nil {
			return nil, err
		}
		if less {
			best = args[i]
		}
	}
	return []Value{best}, nil
}

func (st *evalState) fnMathMax(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.max' (value expected)"}
	}
	best := args[0]
	for i := 1; i < len(args); i++ {
		less, err := st.compareLess(best, args[i], 0, 0)
		if err != nil {
			return nil, err
		}
		if less {
			best = args[i]
		}
	}
	return []Value{best}, nil
}

func (st *evalState) fnMathSqrt(args []Value) ([]Value, error) {
	f, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.sqrt' (number expected)"}
	}
	return []Value{Float64(math.Sqrt(f))}, nil
}

func (st *evalState) fnMathFmod(args []Value) ([]Value, error) {
	a, okA := toArithmeticNumber(argAt(args, 0))
	b, okB := toArithmeticNumber(argAt(args, 1))
	if !okA || !okB {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'math.fmod' (number expected)"}
	}
	if a.kind == KindInt && b.kind == KindInt {
		if b.i == 0 {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'math.fmod' (zero)"}
		}
		if b.i == -1 {
			return []Value{Int64(0)}, nil
		}
		return []Value{Int64(a.i % b.i)}, nil
	}
	fa, _ := a.AsFloat64()
	fb, _ := b.AsFloat64()
	return []Value{Float64(ieeeFmod(fa, fb))}, nil
}

func (st *evalState) fnMathToInteger(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.tointeger' (value expected)"}
	}
	if n, ok := toIntOperand(args[0]); ok {
		return []Value{Int64(n)}, nil
	}
	return []Value{Nil()}, nil
}

func (st *evalState) fnMathType(args []Value) ([]Value, error) {
	if len(args) == 0 {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.type' (value expected)"}
	}
	switch args[0].kind {
	case KindInt:
		return []Value{String("integer")}, nil
	case KindFloat:
		return []Value{String("float")}, nil
	default:
		return []Value{Nil()}, nil
	}
}

func (st *evalState) fnMathUlt(args []Value) ([]Value, error) {
	a, okA := toIntOperand(argAt(args, 0))
	b, okB := toIntOperand(argAt(args, 1))
	if !okA || !okB {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument to 'math.ult' (integer expected)"}
	}
	return []Value{Bool(uint64(a) < uint64(b))}, nil
}

func (st *evalState) fnMathSin(args []Value) ([]Value, error) {
	f, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.sin' (number expected)"}
	}
	return []Value{Float64(numeric.SinRadians(f))}, nil
}

func (st *evalState) fnMathCos(args []Value) ([]Value, error) {
	f, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.cos' (number expected)"}
	}
	return []Value{Float64(numeric.CosRadians(f))}, nil
}

func (st *evalState) fnMathTan(args []Value) ([]Value, error) {
	f, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.tan' (number expected)"}
	}
	return []Value{Float64(numeric.TanRadians(f))}, nil
}

func (st *evalState) fnMathAtan(args []Value) ([]Value, error) {
	y, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.atan' (number expected)"}
	}
	x := 1.0
	if len(args) >= 2 && !args[1].IsNil() {
		xv, ok := toFloatOperand(args[1])
		if !ok {
			return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #2 to 'math.atan' (number expected)"}
		}
		x = xv
	}
	return []Value{Float64(numeric.Atan2Radians(y, x))}, nil
}

func (st *evalState) fnMathAcos(args []Value) ([]Value, error) {
	f, ok := toFloatOperand(argAt(args, 0))
	if !ok {
		return nil, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'math.acos' (number expected)"}
	}
	return []Value{Float64(numeric.AcosRadians(f))}, nil
}
