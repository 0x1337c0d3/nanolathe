package luadata

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func mustEval(t *testing.T, src string) Value {
	t.Helper()
	val, err := Eval([]byte(src), "test.lua", nil, DefaultLimits())
	if err != nil {
		t.Fatalf("Eval failed: %v\nsource:\n%s", err, src)
	}
	return val
}

func TestPrimitivesAndValues(t *testing.T) {
	if !Nil().IsNil() || Nil().Truthy() {
		t.Fatal("nil invariants failed")
	}
	if b, ok := Bool(true).AsBool(); !ok || !b || !Bool(true).Truthy() {
		t.Fatal("bool true failed")
	}
	if Bool(false).Truthy() {
		t.Fatal("bool false should be falsy")
	}
	if _, ok := Int64(1).AsBool(); ok {
		t.Fatal("int should not pass strict AsBool")
	}
	if f, ok := Int64(42).AsFlag(); !ok || !f {
		t.Fatal("int 42 AsFlag failed")
	}
	if f, ok := String("TRUE").AsFlag(); !ok || !f {
		t.Fatal("string TRUE AsFlag failed")
	}
	if f, ok := String("0").AsFlag(); !ok || f {
		t.Fatal("string 0 AsFlag failed")
	}
	if f, ok := Float64(1.5).AsFlag(); !ok || !f {
		t.Fatal("float 1.5 AsFlag failed")
	}
	if n, ok := Float64(7.0).AsInt64(); !ok || n != 7 {
		t.Fatal("exact float AsInt64 failed")
	}
	if _, ok := Float64(7.5).AsInt64(); ok {
		t.Fatal("fractional float should fail AsInt64")
	}
	if n, ok := Int64(123).AsInt32(); !ok || n != 123 {
		t.Fatal("AsInt32 failed")
	}
	if _, ok := Int64(math.MaxInt32 + 1).AsInt32(); ok {
		t.Fatal("overflow AsInt32 should fail")
	}
	if f, ok := Int64(5).AsFloat64(); !ok || f != 5.0 {
		t.Fatal("AsFloat64 failed")
	}
	if s, ok := String("abc").AsString(); !ok || s != "abc" {
		t.Fatal("AsString failed")
	}
	if tbl, ok := TableValue(NewTable()).AsTable(); !ok || tbl == nil {
		t.Fatal("AsTable failed")
	}
	if !TableValue(nil).IsNil() {
		t.Fatal("TableValue(nil) should be Nil")
	}
	if !GoFunc(nil).IsNil() {
		t.Fatal("GoFunc(nil) should be Nil")
	}

	kinds := []Kind{KindNil, KindBool, KindInt, KindFloat, KindString, KindTable, KindFunction}
	for _, k := range kinds {
		if k.String() == "" || k.String() == "unknown" {
			t.Fatalf("unexpected kind string for %d: %q", k, k.String())
		}
	}
}

func TestLexerStringsCommentsAndNumbers(t *testing.T) {
	src := "\xEF\xBB\xBF" + `-- line comment
--[[ long
comment ]]
--[=[ nested [[]] comment ]=]
local a = "hello\a\b\f\n\r\t\v\\\'\"\x41\065\u{1F600}"
local b = 'single\z
   skipped'
local c = [==[
first line
second line]==]
local d = 1..2
local e = 0x8000000000000000
local f = 0xffffffffffffffff
local g = 9223372036854775808
local h = 0x1.8p3
return {
	a = a, b = b, c = c, d = d,
	e = e, f = f, g = g, h = h,
	e_type = math.type(e),
	g_type = math.type(g),
}
`
	v := mustEval(t, src)
	tbl, ok := v.AsTable()
	if !ok {
		t.Fatalf("expected table, got %s", v.Kind())
	}
	if got, _ := StringOr(tbl, "a", ""); got != "hello\a\b\f\n\r\t\v\\'\"AA😀" {
		t.Fatalf("escape mismatch: %q", got)
	}
	if got, _ := StringOr(tbl, "b", ""); got != "singleskipped" {
		t.Fatalf("\\z mismatch: %q", got)
	}
	if got, _ := StringOr(tbl, "c", ""); got != "first line\nsecond line" {
		t.Fatalf("long string mismatch: %q", got)
	}
	if got, _ := StringOr(tbl, "d", ""); got != "12" {
		t.Fatalf("1..2 lookahead failed: %q", got)
	}
	if got, _ := Int64Or(tbl, "e", 0); got != math.MinInt64 {
		t.Fatalf("0x8000000000000000 got %d, want MinInt64", got)
	}
	if got, _ := Int64Or(tbl, "f", 0); got != -1 {
		t.Fatalf("0xffffffffffffffff got %d, want -1", got)
	}
	if got, _ := StringOr(tbl, "e_type", ""); got != "integer" {
		t.Fatalf("e_type = %q", got)
	}
	if got, _ := StringOr(tbl, "g_type", ""); got != "float" {
		t.Fatalf("g_type = %q", got)
	}
	if got, _ := Float64Or(tbl, "h", 0); got != 12.0 {
		t.Fatalf("hex float 0x1.8p3 got %v, want 12.0", got)
	}
}

func TestOperatorPrecedenceAndNumericPortability(t *testing.T) {
	src := `
local big = (1 << 53)
local bigPlus1 = big + 1
return {
	pow_neg = -2 ^ 2,
	pow_right = 2 ^ 3 ^ 2,
	pow_frac = 9 ^ 0.5,
	pow_cubert = 8.0 ^ (1.0 / 3.0),
	pow_neg_exp = 2 ^ -3,
	concat_right = "a" .. "b" .. "c",
	floor_div_neg = -7 // 2,
	floor_div_min = math.mininteger // -1,
	mod_neg_int = -7 % 3,
	mod_min_int = math.mininteger % -1,
	mod_neg_float = -5.5 % 2.0,
	mod_pos_neg_float = 5.5 % -2.0,
	shl_neg = 16 << -2,
	shr_neg = 4 >> -2,
	shl_big = 1 << 64,
	shr_min = 1 >> math.mininteger,
	band = 0xff & 0x0f,
	bor = 0x10 | 0x01,
	bxor = 0xff ~ 0x0f,
	bnot = ~0,
	cmp_exact_eq = (big == float_big),
	cmp_exact_lt = (big < bigPlus1) and (float_big < bigPlus1),
}
`
	g := NewTable()
	g.SetString("float_big", Float64(float64(int64(1)<<53)))
	v, err := EvalWithOptions([]byte(src), "ops.lua", nil, EvalOptions{
		Limits:  DefaultLimits(),
		Globals: g,
	})
	if err != nil {
		t.Fatalf("EvalWithOptions failed: %v", err)
	}
	tbl, _ := v.AsTable()

	if got, _ := Float64Or(tbl, "pow_neg", 0); got != -4.0 {
		t.Fatalf("-2^2 = %v, want -4.0", got)
	}
	if got, _ := Float64Or(tbl, "pow_right", 0); got != 512.0 {
		t.Fatalf("2^3^2 = %v, want 512.0", got)
	}
	if got, _ := Float64Or(tbl, "pow_frac", 0); got != 3.0 {
		t.Fatalf("9^0.5 = %v, want 3.0", got)
	}
	if got, _ := Float64Or(tbl, "pow_cubert", 0); math.Abs(got-2.0) > 1e-12 {
		t.Fatalf("8^(1/3) = %v, want 2.0", got)
	}
	if got, _ := Float64Or(tbl, "pow_neg_exp", 0); got != 0.125 {
		t.Fatalf("2^-3 = %v, want 0.125", got)
	}
	if got, _ := StringOr(tbl, "concat_right", ""); got != "abc" {
		t.Fatalf("concat = %q", got)
	}
	if got, _ := Int64Or(tbl, "floor_div_neg", 0); got != -4 {
		t.Fatalf("-7 // 2 = %d", got)
	}
	if got, _ := Int64Or(tbl, "floor_div_min", 0); got != math.MinInt64 {
		t.Fatalf("minint // -1 = %d", got)
	}
	if got, _ := Int64Or(tbl, "mod_neg_int", 0); got != 2 {
		t.Fatalf("-7 %% 3 = %d", got)
	}
	if got, _ := Int64Or(tbl, "mod_min_int", 1); got != 0 {
		t.Fatalf("minint %% -1 = %d", got)
	}
	if got, _ := Float64Or(tbl, "mod_neg_float", 0); got != 0.5 {
		t.Fatalf("-5.5 %% 2.0 = %v", got)
	}
	if got, _ := Float64Or(tbl, "mod_pos_neg_float", 0); got != -0.5 {
		t.Fatalf("5.5 %% -2.0 = %v", got)
	}
	if got, _ := Int64Or(tbl, "shl_neg", 0); got != 4 {
		t.Fatalf("16 << -2 = %d", got)
	}
	if got, _ := Int64Or(tbl, "shr_neg", 0); got != 16 {
		t.Fatalf("4 >> -2 = %d", got)
	}
	if got, _ := Int64Or(tbl, "shl_big", 1); got != 0 {
		t.Fatalf("1 << 64 = %d", got)
	}
	if got, _ := Int64Or(tbl, "shr_min", 1); got != 0 {
		t.Fatalf("1 >> minint = %d", got)
	}
	if got, _ := Int64Or(tbl, "band", 0); got != 0x0f {
		t.Fatalf("band = %d", got)
	}
	if got, _ := Int64Or(tbl, "bor", 0); got != 0x11 {
		t.Fatalf("bor = %d", got)
	}
	if got, _ := Int64Or(tbl, "bxor", 0); got != 0xf0 {
		t.Fatalf("bxor = %d", got)
	}
	if got, _ := Int64Or(tbl, "bnot", 0); got != -1 {
		t.Fatalf("~0 = %d", got)
	}
	if got, _ := BoolOr(tbl, "cmp_exact_eq", false); !got {
		t.Fatal("cmp_exact_eq failed")
	}
	if got, _ := BoolOr(tbl, "cmp_exact_lt", false); !got {
		t.Fatal("cmp_exact_lt failed")
	}
}

func TestControlFlowClosuresAndMultiReturn(t *testing.T) {
	src := `
local function makeCounter(start)
	local n = start
	return function(step)
		n = n + (step or 1)
		return n
	end
end

local c = makeCounter(10)
local c1 = c()
local c2 = c(5)

-- Closures inside numeric for capture fresh per-iteration loop variable.
local fns = {}
for i = 1, 3 do
	fns[i] = function() return i end
end

-- repeat..until condition sees inner scope locals.
local rCount = 0
repeat
	local done = (rCount == 2)
	rCount = rCount + 1
until done

-- Numeric for boundary near maxinteger runs once without overflow.
local maxHits = 0
for i = math.maxinteger, math.maxinteger, 1 do
	maxHits = maxHits + 1
end

local function pair() return "x", "y", "z" end
local a, b = pair()
local p1, p2 = (pair())
local tSpread = { 10, pair() }
local tTrunc = { 10, (pair()) }

-- Method call sugar and string call sugar.
local obj = { val = 7 }
function obj:add(k)
	self.val = self.val + k
	return self.val
end
local objRes = obj:add(3)

local function id(x) return x end
local strSugar = id "hello"
local tblSugar = id { 1, 2, 3 }

-- <const> attribute prevents reassignment.
local K <const> = 99
local okConst, errConst = pcall(function()
	local C <const> = 1
	return C
end)

return {
	c1 = c1, c2 = c2,
	f1 = fns[1](), f2 = fns[2](), f3 = fns[3](),
	rCount = rCount,
	maxHits = maxHits,
	a = a, b = b,
	p1 = p1, p2 = p2,
	tSpreadLen = #tSpread,
	tSpread4 = tSpread[4],
	tTruncLen = #tTrunc,
	objRes = objRes,
	strSugar = strSugar,
	tblSugarLen = #tblSugar,
	constK = K,
	okConst = okConst,
	errConst = errConst,
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	if got, _ := Int64Or(tbl, "c1", 0); got != 11 {
		t.Fatalf("c1 = %d", got)
	}
	if got, _ := Int64Or(tbl, "c2", 0); got != 16 {
		t.Fatalf("c2 = %d", got)
	}
	if f1, _ := Int64Or(tbl, "f1", 0); f1 != 1 {
		t.Fatalf("f1 = %d", f1)
	}
	if f2, _ := Int64Or(tbl, "f2", 0); f2 != 2 {
		t.Fatalf("f2 = %d", f2)
	}
	if f3, _ := Int64Or(tbl, "f3", 0); f3 != 3 {
		t.Fatalf("f3 = %d", f3)
	}
	if rc, _ := Int64Or(tbl, "rCount", 0); rc != 3 {
		t.Fatalf("rCount = %d", rc)
	}
	if mh, _ := Int64Or(tbl, "maxHits", 0); mh != 1 {
		t.Fatalf("maxHits = %d", mh)
	}
	if s, _ := StringOr(tbl, "a", ""); s != "x" {
		t.Fatalf("a = %q", s)
	}
	if s, _ := StringOr(tbl, "b", ""); s != "y" {
		t.Fatalf("b = %q", s)
	}
	if s, _ := StringOr(tbl, "p1", ""); s != "x" {
		t.Fatalf("p1 = %q", s)
	}
	if !tbl.Get(String("p2")).IsNil() {
		t.Fatal("p2 should be nil after (pair()) truncation")
	}
	if n, _ := Int64Or(tbl, "tSpreadLen", 0); n != 4 {
		t.Fatalf("tSpreadLen = %d", n)
	}
	if s, _ := StringOr(tbl, "tSpread4", ""); s != "z" {
		t.Fatalf("tSpread4 = %q", s)
	}
	if n, _ := Int64Or(tbl, "tTruncLen", 0); n != 2 {
		t.Fatalf("tTruncLen = %d", n)
	}
	if n, _ := Int64Or(tbl, "objRes", 0); n != 10 {
		t.Fatalf("objRes = %d", n)
	}
	if s, _ := StringOr(tbl, "strSugar", ""); s != "hello" {
		t.Fatalf("strSugar = %q", s)
	}
	if n, _ := Int64Or(tbl, "tblSugarLen", 0); n != 3 {
		t.Fatalf("tblSugarLen = %d", n)
	}
	if n, _ := Int64Or(tbl, "constK", 0); n != 99 {
		t.Fatalf("constK = %d", n)
	}

	_, err := Eval([]byte(`local x <const> = 1; x = 2`), "const.lua", nil, DefaultLimits())
	if err == nil {
		t.Fatal("expected error assigning to <const> local")
	}
}

func TestOrderedTableAndDeterministicPairs(t *testing.T) {
	src := `
local t = {
	zeta = 1,
	alpha = 2,
	beta = 3,
	[1.0] = "one",
	[-0.0] = "zero",
}
t.gamma = 4
t.alpha = 20 -- updating keeps original insertion slot
t.beta = nil -- deleting during iteration or before

local out = {}
for k, v in pairs(t) do
	out[#out + 1] = tostring(k) .. "=" .. tostring(v)
end

local arr = { "p", "q", "r" }
local ip = {}
for i, v in ipairs(arr) do
	ip[#ip + 1] = tostring(i) .. ":" .. v
end

return {
	t = t,
	joined = table.concat(out, ","),
	ipJoined = table.concat(ip, ","),
}
`
	for run := 0; run < 20; run++ {
		v := mustEval(t, src)
		root, _ := v.AsTable()
		joined, _ := StringOr(root, "joined", "")
		want := "zeta=1,alpha=20,1=one,0=zero,gamma=4"
		if joined != want {
			t.Fatalf("run %d: pairs() order = %q, want %q", run, joined, want)
		}
		ipJoined, _ := StringOr(root, "ipJoined", "")
		if ipJoined != "1:p,2:q,3:r" {
			t.Fatalf("ipairs() = %q", ipJoined)
		}
	}

	// Exercise Table Go methods & Entry fields.
	tbl := NewTable()
	tbl.SetString("first", Int64(10))
	tbl.SetInt(1, String("a"))
	tbl.Append(String("b"))
	if tbl.KeyCount() != 3 {
		t.Fatalf("KeyCount = %d", tbl.KeyCount())
	}
	if len(tbl.Keys()) != 3 {
		t.Fatalf("Keys len = %d", len(tbl.Keys()))
	}
	if len(tbl.StringKeys()) != 1 || tbl.StringKeys()[0] != "first" {
		t.Fatalf("StringKeys = %v", tbl.StringKeys())
	}
	if len(tbl.Array()) != 2 {
		t.Fatalf("Array len = %d", len(tbl.Array()))
	}
	if len(tbl.Pairs()) != 3 {
		t.Fatalf("Pairs len = %d", len(tbl.Pairs()))
	}
	if len(tbl.IPairs()) != 2 {
		t.Fatalf("IPairs len = %d", len(tbl.IPairs()))
	}
	for _, e := range tbl.Entries() {
		_ = Entry{Key: e.Key, Value: e.Value, Line: e.Line, Column: e.Column}
	}
	if v := tbl.Get(Float64(1.0)); v.String() != "a" {
		t.Fatalf("normalized float key lookup = %v", v)
	}
	if err := tbl.Set(Nil(), Int64(1)); err == nil {
		t.Fatal("expected error setting nil key")
	}
	if err := tbl.Set(Float64(math.NaN()), Int64(1)); err == nil {
		t.Fatal("expected error setting NaN key")
	}
}

func TestStdlibAndUnitGlobalSugar(t *testing.T) {
	g := NewTable()
	g.SetString("unit", GoFunc(func(args []Value) ([]Value, error) {
		if len(args) != 1 || args[0].Kind() != KindTable {
			return nil, errors.New("unit expects table")
		}
		return []Value{args[0]}, nil
	}))

	src := `
local s = "Hello, Lua 5.4!"
local f1, f2, cap = string.find(s, "(Lua) (%d+%.%d+)")
local m = string.match(s, "Lua %d+%.%d+")

local list = { 3, 1, 4, 1, 5 }
table.insert(list, 2, 9)
local rem = table.remove(list, 1)
table.sort(list)
local packed = table.pack(10, 20, 30)
local u1, u2, u3 = unpack(packed, 1, packed.n)
local moved = table.move({100, 200, 300}, 1, 3, 2, {99})

local okP, pRes = pcall(function() return 1 + 2 end)
local okErr, errMsg = pcall(function() error("boom") end)
local okXp, xpMsg = xpcall(function() assert(false, "bad") end, function(e) return "handled:" .. e end)

return unit {
	id = "ARMPW",
	buildtime = 1420,
	maxvelocity = 2.8,
	canmove = true,
	EnglishName = "Peewee",
	Name = "DefaultName",
	findStart = f1,
	findEnd = f2,
	findCap = cap,
	matchStr = m,
	sorted = table.concat(list, ","),
	rem = rem,
	unpacked = u1 + u2 + u3,
	movedStr = table.concat(moved, ","),
	fmt = string.format("%s:%04d:%.2f", "u", 7, 1.5),
	upper = string.upper("ab"),
	lower = string.lower("AB"),
	rev = string.reverse("abc"),
	rep = string.rep("x", 3, "-"),
	sub = string.sub("abcdef", 2, -2),
	byteVal = string.byte("A"),
	charVal = string.char(66),
	tonum16 = tonumber("ff", 16),
	selCount = select("#", "a", "b", "c"),
	selTail = select(2, "a", "b", "c"),
	mathFloor = math.floor(3.9),
	mathCeil = math.ceil(3.1),
	mathAbs = math.abs(-42),
	mathMin = math.min(5, 2, 8),
	mathMax = math.max(5, 2, 8),
	mathFmod = math.fmod(5.5, 2.0),
	mathToInt = math.tointeger(12.0),
	mathUlt = math.ult(1, -1),
	mathSin = math.sin(0),
	mathCos = math.cos(0),
	mathTan = math.tan(0),
	mathAtan = math.atan(0, 1),
	mathAcos = math.acos(1),
	okP = okP, pRes = pRes,
	okErr = okErr, errMsg = errMsg,
	okXp = okXp, xpMsg = xpMsg,
}
`
	v, err := EvalWithOptions([]byte(src), "units/armpw.lua", nil, EvalOptions{
		Limits:  DefaultLimits(),
		Globals: g,
	})
	if err != nil {
		t.Fatalf("EvalWithOptions failed: %v", err)
	}
	tbl, _ := v.AsTable()

	if id, ok := FoldedString(tbl, "ID", ""); !ok || id != "ARMPW" {
		t.Fatalf("FoldedString = %q, %v", id, ok)
	}
	if name, ok := FoldedLanguageString(tbl, "english", "name", ""); !ok || name != "Peewee" {
		t.Fatalf("FoldedLanguageString = %q, %v", name, ok)
	}
	if bt := FoldedInt32(tbl, "BUILDTIME", 0); bt != 1420 {
		t.Fatalf("FoldedInt32 = %d", bt)
	}
	if mv := FoldedFloat64(tbl, "MAXVELOCITY", 0); mv != 2.8 {
		t.Fatalf("FoldedFloat64 = %v", mv)
	}
	if fx := FoldedFixed(tbl, "maxvelocity", 0); fx != 183500 {
		t.Fatalf("FoldedFixed = %d, want 183500", fx)
	}
	if cm := FoldedFlag(tbl, "CANMOVE", false); !cm {
		t.Fatal("FoldedFlag expected true")
	}
	if _, ok := FoldedTable(tbl, "missing"); ok {
		t.Fatal("FoldedTable expected false")
	}

	if s, _ := StringOr(tbl, "sorted", ""); s != "1,1,4,5,9" {
		t.Fatalf("sorted = %q", s)
	}
	if s, _ := StringOr(tbl, "movedStr", ""); s != "99,100,200,300" {
		t.Fatalf("movedStr = %q", s)
	}
	if s, _ := StringOr(tbl, "fmt", ""); s != "u:0007:1.50" {
		t.Fatalf("fmt = %q", s)
	}
	if s, _ := StringOr(tbl, "xpMsg", ""); s != "handled:bad" {
		t.Fatalf("xpMsg = %q", s)
	}
	if b, _ := BoolOr(tbl, "mathUlt", false); !b {
		t.Fatal("math.ult(1, -1) should be true")
	}
}

func TestDecodeStrictSchemaHelpers(t *testing.T) {
	src := `
return {
	nested = { k = "v" },
	name = "alpha",
	count = 42,
	big = 1 << 40,
	ratio = 0.75,
	enabled = true,
	bad_int = 1.5,
	out_of_range = 200,
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()

	if _, err := RequireTable(tbl, "nested"); err != nil {
		t.Fatalf("RequireTable: %v", err)
	}
	if _, err := RequireTable(tbl, "missing"); err == nil {
		t.Fatal("RequireTable missing should fail")
	}
	if s, err := RequireString(tbl, "name"); err != nil || s != "alpha" {
		t.Fatalf("RequireString: %q, %v", s, err)
	}
	if n, err := RequireInt32(tbl, "count"); err != nil || n != 42 {
		t.Fatalf("RequireInt32: %d, %v", n, err)
	}
	if n, err := RequireInt64(tbl, "big"); err != nil || n != (int64(1)<<40) {
		t.Fatalf("RequireInt64: %d, %v", n, err)
	}
	if _, err := TableOr(tbl, "missing_tbl", nil); err != nil {
		t.Fatalf("TableOr missing: %v", err)
	}
	if _, err := TableOr(tbl, "name", nil); err == nil {
		t.Fatal("TableOr wrong type should fail")
	}
	if _, err := RequireInt32(tbl, "bad_int"); err == nil {
		t.Fatal("RequireInt32 on float 1.5 should fail")
	} else {
		var luaErr *Error
		if !errors.As(err, &luaErr) || luaErr.Kind != ErrType || luaErr.Line == 0 || luaErr.Column == 0 {
			t.Fatalf("expected ErrType with line/col, got %+v", luaErr)
		}
	}
	if n, err := Int32Or(tbl, "count", 7); err != nil || n != 42 {
		t.Fatalf("Int32Or present failed: %d, %v", n, err)
	}
	if n, err := Int32Or(tbl, "absent", 7); err != nil || n != 7 {
		t.Fatalf("Int32Or default failed: %d, %v", n, err)
	}
	if _, err := Int32Or(tbl, "bad_int", 7); err == nil {
		t.Fatal("Int32Or on float 1.5 should fail")
	}
	if n, err := Int32Range(tbl, "count", 0, 100, 10); err != nil || n != 42 {
		t.Fatalf("Int32Range valid failed: %d, %v", n, err)
	}
	if _, err := Int32Range(tbl, "out_of_range", 0, 100, 10); err == nil {
		t.Fatal("Int32Range out of range should fail")
	}
	if n, err := Int32Range(tbl, "absent", 0, 100, 10); err != nil || n != 10 {
		t.Fatalf("Int32Range default failed: %d, %v", n, err)
	}
}

func TestExtraLuaConstructsAndEdgeCases(t *testing.T) {
	src := `
local sum = 0
local i = 1
while i <= 5 do
	if i == 4 then break end
	sum = sum + i
	i = i + 1
end

local function gen(max, cur)
	cur = cur + 1
	if cur <= max then return cur, cur * 10 end
end
local iterSum = 0
for k, v in gen, 3, 0 do
	iterSum = iterSum + v
end

local desc = { 1, 3, 2 }
table.sort(desc, function(a, b) return a > b end)

local okTbl, thrown = pcall(function() error({ code = 503 }) end)
local qStr = string.format("%q|%q", "a\nb", 1.5)
local p1, p2 = string.find("abc.def", ".", 1, true)
local sMath = math.sqrt(16) .. ":" .. math.type(16.0)

return {
	sum = sum,
	iterSum = iterSum,
	desc = table.concat(desc, ","),
	okTbl = okTbl,
	thrownCode = thrown.code,
	qStr = qStr,
	plainPos = p1 .. "-" .. p2,
	sMath = sMath,
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	if got, _ := Int32Or(tbl, "sum", 0); got != 6 {
		t.Fatalf("while/break sum = %d", got)
	}
	if got, _ := Int32Or(tbl, "iterSum", 0); got != 60 {
		t.Fatalf("for..in iterSum = %d", got)
	}
	if got, _ := StringOr(tbl, "desc", ""); got != "3,2,1" {
		t.Fatalf("desc = %q", got)
	}
	if ok, _ := BoolOr(tbl, "okTbl", true); ok {
		t.Fatal("pcall should return false on error table")
	}
	if got, _ := Int32Or(tbl, "thrownCode", 0); got != 503 {
		t.Fatalf("thrownCode = %d", got)
	}
	if got, _ := StringOr(tbl, "plainPos", ""); got != "4-4" {
		t.Fatalf("plain find = %q", got)
	}
	if got, _ := StringOr(tbl, "sMath", ""); got != "4.0:float" {
		t.Fatalf("sMath = %q", got)
	}
}

func TestSyntaxErrorsRejectGoto(t *testing.T) {
	_, err := Eval([]byte("goto done\n::done::"), "bad.lua", nil, DefaultLimits())
	if err == nil {
		t.Fatal("expected syntax error on goto")
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) || luaErr.Kind != ErrSyntax {
		t.Fatalf("expected ErrSyntax, got %v", err)
	}
	if !strings.Contains(luaErr.Error(), "logical path bad.lua") {
		t.Fatalf("unexpected error formatting: %v", luaErr)
	}
}
