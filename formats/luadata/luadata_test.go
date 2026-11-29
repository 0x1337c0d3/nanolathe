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

	// Deleting >50% and 100% of keys during pairs(t) and manual next(t, k) loops.
	delSrc := `
local t1 = { a = 1, b = 2, c = 3, d = 4 }
local seen1 = {}
for k, v in pairs(t1) do
	seen1[#seen1 + 1] = k .. "=" .. tostring(v)
	t1[k] = nil
end

local t2 = { w = 10, x = 20, y = 30, z = 40 }
local seen2 = {}
local k = next(t2)
while k ~= nil do
	local nk = next(t2, k)
	seen2[#seen2 + 1] = k .. "=" .. tostring(t2[k])
	t2[k] = nil
	-- Re-test next(t2, k) AFTER deleting k as Lua loops do:
	k = nk
end

-- Also delete current key before calling next(t, k):
local t3 = { p = 100, q = 200, r = 300, s = 400 }
local seen3 = {}
local cur = next(t3)
while cur ~= nil do
	seen3[#seen3 + 1] = cur .. "=" .. tostring(t3[cur])
	t3[cur] = nil
	cur = next(t3, cur)
end
t3.p = 101
t3.r = 301
local re3 = {}
for rk, rv in pairs(t3) do
	re3[#re3 + 1] = rk .. "=" .. tostring(rv)
end

return {
	s1 = table.concat(seen1, ","),
	s2 = table.concat(seen2, ","),
	s3 = table.concat(seen3, ","),
	re3 = table.concat(re3, ","),
	rem1 = next(t1),
	rem3 = #t3,
}
`
	dv := mustEval(t, delSrc)
	dtbl, _ := dv.AsTable()
	if got, _ := StringOr(dtbl, "s1", ""); got != "a=1,b=2,c=3,d=4" {
		t.Fatalf("pairs delete-all = %q", got)
	}
	if got, _ := StringOr(dtbl, "s2", ""); got != "w=10,x=20,y=30,z=40" {
		t.Fatalf("next pre-advance delete-all = %q", got)
	}
	if got, _ := StringOr(dtbl, "s3", ""); got != "p=100,q=200,r=300,s=400" {
		t.Fatalf("next post-delete delete-all = %q", got)
	}
	if got, _ := StringOr(dtbl, "re3", ""); got != "p=101,r=301" {
		t.Fatalf("re-insert after delete = %q", got)
	}
	if !dtbl.Get(String("rem1")).IsNil() {
		t.Fatal("expected nil next(t1) after deleting all keys")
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

func TestLexicalClosureShadowingAndConstUpvalues(t *testing.T) {
	src := `
local x = 1
local function getx() return x end
local x = 2

g_y = 100
local function gety() return g_y end
local g_y = 200

-- Nested block closure must not see later outer shadowed local.
local outer = 10
local innerFn
do
	local inner = 5
	innerFn = function() return outer + inner end
end
local outer = 999

-- Mutual recursion of pre-declared locals works.
local even, odd
function even(n)
	if n == 0 then return true end
	return odd(n - 1)
end
function odd(n)
	if n == 0 then return false end
	return even(n - 1)
end

-- Upvalue mutation still updates shared cell.
local mut = 1
local function incMut() mut = mut + 1 end
local function getMut() return mut end
incMut()

-- <const> inside closure upvalue can be read, and reassigning it errors.
local cVal <const> = 77
local function readConst() return cVal end
local function writeConst() cVal = 88 end
local okWrite, writeErr = pcall(writeConst)

-- Multi-level method declaration without AST slice corruption.
local root = { sub = { leaf = { base = 10 } } }
function root.sub.leaf:bump(v)
	return self.base + v
end

return {
	getx = getx(),
	x = x,
	gety = gety(),
	g_y = g_y,
	innerRes = innerFn(),
	even4 = even(4),
	odd4 = odd(4),
	mut = getMut(),
	readConst = readConst(),
	okWrite = okWrite,
	writeErr = writeErr,
	bump = root.sub.leaf:bump(5),
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	if got, _ := Int64Or(tbl, "getx", 0); got != 1 {
		t.Fatalf("getx() = %d, want 1", got)
	}
	if got, _ := Int64Or(tbl, "x", 0); got != 2 {
		t.Fatalf("x = %d, want 2", got)
	}
	if got, _ := Int64Or(tbl, "gety", 0); got != 100 {
		t.Fatalf("gety() = %d, want 100", got)
	}
	if got, _ := Int64Or(tbl, "g_y", 0); got != 200 {
		t.Fatalf("g_y = %d, want 200", got)
	}
	if got, _ := Int64Or(tbl, "innerRes", 0); got != 15 {
		t.Fatalf("innerFn() = %d, want 15", got)
	}
	if got, _ := BoolOr(tbl, "even4", false); !got {
		t.Fatal("even(4) should be true")
	}
	if got, _ := BoolOr(tbl, "odd4", true); got {
		t.Fatal("odd(4) should be false")
	}
	if got, _ := Int64Or(tbl, "mut", 0); got != 2 {
		t.Fatalf("getMut() = %d, want 2", got)
	}
	if got, _ := Int64Or(tbl, "readConst", 0); got != 77 {
		t.Fatalf("readConst() = %d, want 77", got)
	}
	if ok, _ := BoolOr(tbl, "okWrite", true); ok {
		t.Fatal("writeConst() should have failed on <const> upvalue")
	}
	if errMsg, _ := StringOr(tbl, "writeErr", ""); !strings.Contains(errMsg, "const") {
		t.Fatalf("unexpected const upvalue error: %q", errMsg)
	}
	if got, _ := Int64Or(tbl, "bump", 0); got != 15 {
		t.Fatalf("bump = %d, want 15", got)
	}
}

func TestHexFloatsTonumberAndVarargSyntax(t *testing.T) {
	src := `
return {
	lit1 = 0x1.8,
	lit2 = 0x.8,
	lit3 = 0x1.,
	tonumHex = tonumber("0x1.8"),
	tonumHexNeg = tonumber(" -0x1.8 "),
	tonumHexPos = tonumber("+0x1.8"),
	tonumInf = tonumber("inf"),
	tonumInfinity = tonumber("Infinity"),
	tonumNaN = tonumber("nan"),
	tonumUnderDec = tonumber("1_000"),
	tonumUnderHex = tonumber("0x1_0p0"),
	tonumDotOnly = tonumber("."),
	tonumHexDotOnly = tonumber("0x."),
	coerceInfOk = pcall(function() return "inf" + 1 end),
	topVararg = select("#", ...),
	varargFn = (function(...) return select("#", ...), ... end)(7, 8),
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	if got, _ := Float64Or(tbl, "lit1", 0); got != 1.5 {
		t.Fatalf("0x1.8 = %v, want 1.5", got)
	}
	if got, _ := Float64Or(tbl, "lit2", 0); got != 0.5 {
		t.Fatalf("0x.8 = %v, want 0.5", got)
	}
	if got, _ := Float64Or(tbl, "lit3", 0); got != 1.0 {
		t.Fatalf("0x1. = %v, want 1.0", got)
	}
	if got, _ := Float64Or(tbl, "tonumHex", 0); got != 1.5 {
		t.Fatalf("tonumber('0x1.8') = %v", got)
	}
	if got, _ := Float64Or(tbl, "tonumHexNeg", 0); got != -1.5 {
		t.Fatalf("tonumber('-0x1.8') = %v", got)
	}
	if got, _ := Float64Or(tbl, "tonumHexPos", 0); got != 1.5 {
		t.Fatalf("tonumber('+0x1.8') = %v", got)
	}
	for _, nilKey := range []string{"tonumInf", "tonumInfinity", "tonumNaN", "tonumUnderDec", "tonumUnderHex", "tonumDotOnly", "tonumHexDotOnly"} {
		if !tbl.Get(String(nilKey)).IsNil() {
			t.Fatalf("%s = %v, want nil", nilKey, tbl.Get(String(nilKey)))
		}
	}
	if ok, _ := BoolOr(tbl, "coerceInfOk", true); ok {
		t.Fatal("'inf' + 1 should fail")
	}
	if n, _ := Int64Or(tbl, "topVararg", -1); n != 0 {
		t.Fatalf("topVararg = %d", n)
	}
	if n, _ := Int64Or(tbl, "varargFn", 0); n != 2 {
		t.Fatalf("varargFn = %d", n)
	}

	// Non-vararg functions must reject '...' at parse time.
	for _, bad := range []string{
		`local function f() return ... end`,
		`local function f(...) return function() return ... end end`,
	} {
		_, err := Eval([]byte(bad), "vararg_err.lua", nil, DefaultLimits())
		var luaErr *Error
		if !errors.As(err, &luaErr) || luaErr.Kind != ErrSyntax {
			t.Fatalf("expected ErrSyntax for %q, got %v", bad, err)
		}
	}
}

func TestStringFormatAndTableSortEdgeCases(t *testing.T) {
	src := `
local tMut = { 3, 1, 2 }
table.sort(tMut, function(a, b)
	tMut[4] = 99
	return a < b
end)

local tNonWeak = { 5, 2, 8, 1, 4 }
table.sort(tNonWeak, function(a, b) return a <= b end)

local okQTbl = pcall(string.format, "%q", {})
local okQFn = pcall(string.format, "%q", function() end)
local okQMod = pcall(string.format, "%10q", "hi")
local okCBad = pcall(string.format, "%05c", 65)
local okCDot = pcall(string.format, "%.2c", 65)

return {
	cPadR = string.format("[%5c]", 65),
	cPadL = string.format("[%-5c]", 65),
	cNeg = string.byte(string.format("%c", -1)),
	cWrap = string.byte(string.format("%c", 256)),
	hexNeg = string.format("%x|%.4x|%#x|%#o|%u", -1, 15, 0, 8, -1),
	qCtrl = string.format("%q", "\0012"),
	qNan = string.format("%q", 0/0),
	qInf = string.format("%q", 1/0),
	qNInf = string.format("%q", -1/0),
	qBoolNil = string.format("%q,%q", true, nil),
	okQTbl = okQTbl,
	okQFn = okQFn,
	okQMod = okQMod,
	okCBad = okCBad,
	okCDot = okCDot,
	tMut4 = tMut[4],
	tNonWeakLen = #tNonWeak,
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	if s, _ := StringOr(tbl, "cPadR", ""); s != "[    A]" {
		t.Fatalf("cPadR = %q", s)
	}
	if s, _ := StringOr(tbl, "cPadL", ""); s != "[A    ]" {
		t.Fatalf("cPadL = %q", s)
	}
	if b, _ := Int64Or(tbl, "cNeg", 0); b != 255 {
		t.Fatalf("cNeg = %d", b)
	}
	if b, _ := Int64Or(tbl, "cWrap", -1); b != 0 {
		t.Fatalf("cWrap = %d", b)
	}
	if s, _ := StringOr(tbl, "hexNeg", ""); s != "ffffffffffffffff|000f|0|010|18446744073709551615" {
		t.Fatalf("hexNeg = %q", s)
	}
	if s, _ := StringOr(tbl, "qCtrl", ""); s != `"\0012"` {
		t.Fatalf("qCtrl = %q", s)
	}
	if s, _ := StringOr(tbl, "qNan", ""); s != "(0/0)" {
		t.Fatalf("qNan = %q", s)
	}
	if s, _ := StringOr(tbl, "qInf", ""); s != "1e9999" {
		t.Fatalf("qInf = %q", s)
	}
	if s, _ := StringOr(tbl, "qNInf", ""); s != "-1e9999" {
		t.Fatalf("qNInf = %q", s)
	}
	if s, _ := StringOr(tbl, "qBoolNil", ""); s != "true,nil" {
		t.Fatalf("qBoolNil = %q", s)
	}
	for _, failKey := range []string{"okQTbl", "okQFn", "okQMod", "okCBad", "okCDot"} {
		if ok, _ := BoolOr(tbl, failKey, true); ok {
			t.Fatalf("%s should have failed", failKey)
		}
	}
	if n, _ := Int64Or(tbl, "tNonWeakLen", 0); n != 5 {
		t.Fatalf("tNonWeakLen = %d", n)
	}
}

func TestDecodeAllHelpersAndErrorPaths(t *testing.T) {
	tbl := mustEval(t, `return { s = "hi", i32 = 42, big = 1 << 40, bad = true, sub = { k = 1 } }`)
	root, _ := tbl.AsTable()

	if s, err := RequireString(root, "s"); err != nil || s != "hi" {
		t.Fatalf("RequireString: %q, %v", s, err)
	}
	if _, err := RequireString(root, "missing"); err == nil {
		t.Fatal("RequireString missing should fail")
	}
	if _, err := RequireString(root, "i32"); err == nil {
		t.Fatal("RequireString wrong type should fail")
	}
	if _, err := RequireString(nil, "s"); err == nil {
		t.Fatal("RequireString nil parent should fail")
	}

	if n, err := RequireInt32(root, "i32"); err != nil || n != 42 {
		t.Fatalf("RequireInt32: %d, %v", n, err)
	}
	if _, err := RequireInt32(root, "missing"); err == nil {
		t.Fatal("RequireInt32 missing should fail")
	}
	if _, err := RequireInt32(root, "big"); err == nil {
		t.Fatal("RequireInt32 overflow should fail")
	}
	if _, err := RequireInt32(nil, "i32"); err == nil {
		t.Fatal("RequireInt32 nil parent should fail")
	}

	if n, err := RequireInt64(root, "big"); err != nil || n != (int64(1)<<40) {
		t.Fatalf("RequireInt64: %d, %v", n, err)
	}
	if _, err := RequireInt64(root, "missing"); err == nil {
		t.Fatal("RequireInt64 missing should fail")
	}
	if _, err := RequireInt64(root, "s"); err == nil {
		t.Fatal("RequireInt64 wrong type should fail")
	}
	if _, err := RequireInt64(nil, "big"); err == nil {
		t.Fatal("RequireInt64 nil parent should fail")
	}

	if sub, err := TableOr(root, "sub", nil); err != nil || sub == nil {
		t.Fatalf("TableOr present: %v, %v", sub, err)
	}
	if sub, err := TableOr(nil, "sub", nil); err != nil || sub != nil {
		t.Fatalf("TableOr nil parent: %v, %v", sub, err)
	}
	if n, err := Int32Or(nil, "i32", 9); err != nil || n != 9 {
		t.Fatalf("Int32Or nil parent: %d, %v", n, err)
	}
}

func TestLeftAssociativeOperatorsHugeHexAndFormatFlags(t *testing.T) {
	f300 := strings.Repeat("f", 300)
	src := `
return {
	sub_chain = (1 - 2 - 3 == -4),
	sub_add = (1 - 2 + 3 == 2),
	div_chain = (8 / 2 / 2 == 2.0),
	fdiv_chain = (16 // 2 // 2 == 4),
	mod_chain = (10 % 7 % 4 == 3),
	shl_chain = (1 << 1 << 2 == 8),
	shr_chain = (8 >> 1 >> 1 == 2),
	eq_chain = (1 == 1 == true),
	eq_false = (1 == 2 == false),
	lt_eq = ((1 < 2 == true) == true),
	or_and = (true or false and false),
	bor_chain = (1 | 2 | 4 == 7),
	bxor_chain = (15 ~ 3 ~ 1 == 13),
	band_chain = (15 & 7 & 3 == 3),
	pow_right = (2 ^ 3 ^ 2 == 512.0),
	concat_right = ("a" .. "b" .. "c" == "abc"),
	huge_hex = 0x` + f300 + `,
	huge_hex_type = math.type(0x` + f300 + `),
	hex_2_64 = 0x10000000000000000,
	hex_2_64_type = math.type(0x10000000000000000),
	tonum_hex_2_64 = tonumber("0x10000000000000000"),
	tonum_hex_2_64_type = math.type(tonumber("0x10000000000000000")),
	tonum_neg_hex_2_64 = tonumber("-0x10000000000000000"),
	tonum_huge_hex = tonumber("0x` + f300 + `"),
	huge_hex_float = 0x` + f300 + `.0,
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	for _, key := range []string{
		"sub_chain", "sub_add", "div_chain", "fdiv_chain", "mod_chain",
		"shl_chain", "shr_chain", "eq_chain", "eq_false", "lt_eq",
		"or_and", "bor_chain", "bxor_chain", "band_chain", "pow_right", "concat_right",
	} {
		if ok, _ := BoolOr(tbl, key, false); !ok {
			t.Fatalf("%s evaluated to false, want true", key)
		}
	}
	if n, _ := Int64Or(tbl, "huge_hex", 0); n != -1 {
		t.Fatalf("huge_hex = %d, want -1", n)
	}
	if s, _ := StringOr(tbl, "huge_hex_type", ""); s != "integer" {
		t.Fatalf("huge_hex_type = %q, want integer", s)
	}
	if n, _ := Int64Or(tbl, "hex_2_64", -1); n != 0 {
		t.Fatalf("0x10000000000000000 = %d, want 0", n)
	}
	if s, _ := StringOr(tbl, "hex_2_64_type", ""); s != "integer" {
		t.Fatalf("hex_2_64_type = %q, want integer", s)
	}
	if n, _ := Int64Or(tbl, "tonum_hex_2_64", -1); n != 0 {
		t.Fatalf("tonumber(0x10000000000000000) = %d, want 0", n)
	}
	if s, _ := StringOr(tbl, "tonum_hex_2_64_type", ""); s != "integer" {
		t.Fatalf("tonum_hex_2_64_type = %q, want integer", s)
	}
	if n, _ := Int64Or(tbl, "tonum_neg_hex_2_64", -1); n != 0 {
		t.Fatalf("tonumber(-0x10000000000000000) = %d, want 0", n)
	}
	if n, _ := Int64Or(tbl, "tonum_huge_hex", 0); n != -1 {
		t.Fatalf("tonumber(huge_hex) = %d, want -1", n)
	}
	if f, _ := Float64Or(tbl, "huge_hex_float", 0); !math.IsInf(f, 1) {
		t.Fatalf("huge_hex_float = %v, want +Inf", f)
	}

	// Invalid string.format flag/conversion combinations must fail.
	badFormats := []struct {
		spec string
		arg  string
	}{
		{"%+u", "5"},
		{"%#d", "5"},
		{"%+s", `"hi"`},
		{"%#u", "5"},
		{"% u", "5"},
		{"% s", `"hi"`},
		{"%#i", "5"},
		{"%+o", "5"},
		{"% o", "5"},
		{"%+x", "5"},
		{"% X", "5"},
		{"%#s", `"hi"`},
		{"%0s", `"hi"`},
		{"%0c", "65"},
	}
	for _, tc := range badFormats {
		code := `return string.format(` + `"` + tc.spec + `", ` + tc.arg + `)`
		if res, err := Eval([]byte(code), "fmt_bad.lua", nil, DefaultLimits()); err == nil {
			t.Fatalf("string.format(%q, %s) unexpectedly succeeded with %v", tc.spec, tc.arg, res)
		}
	}
}

func TestMathTrigDomainBoundaries(t *testing.T) {
	src := `
return {
	sin_0 = math.sin(0),
	sin_halfpi = math.sin(math.pi / 2),
	sin_neghalfpi = math.sin(-math.pi / 2),
	sin_nan = math.sin(0 / 0),
	sin_inf = math.sin(1 / 0),
	cos_0 = math.cos(0),
	cos_pi = math.cos(math.pi),
	cos_nan = math.cos(0 / 0),
	cos_inf = math.cos(1 / 0),
	tan_0 = math.tan(0),
	tan_qpi = math.tan(math.pi / 4),
	tan_nan = math.tan(0 / 0),
	tan_inf = math.tan(1 / 0),
	atan_0 = math.atan(0),
	atan_0_neg1 = math.atan(0, -1),
	atan_1_0 = math.atan(1, 0),
	atan_neg1_0 = math.atan(-1, 0),
	atan_0_0 = math.atan(0, 0),
	atan_nan = math.atan(0 / 0),
	acos_1 = math.acos(1),
	acos_neg1 = math.acos(-1),
	acos_0 = math.acos(0),
	acos_over = math.acos(1.0001),
	acos_under = math.acos(-1.0001),
	acos_nan = math.acos(0 / 0),
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()

	checkApprox := func(key string, want, tol float64) {
		t.Helper()
		got, err := Float64Or(tbl, key, math.NaN())
		if err != nil || math.IsNaN(got) || math.Abs(got-want) > tol {
			t.Fatalf("%s = %v (err=%v), want %v (+/- %g)", key, got, err, want, tol)
		}
	}
	checkNaN := func(key string) {
		t.Helper()
		got, ok := tbl.Get(String(key)).AsFloat64()
		if !ok || !math.IsNaN(got) {
			t.Fatalf("%s = %v, want NaN", key, tbl.Get(String(key)))
		}
	}

	checkApprox("sin_0", 0.0, 1e-15)
	checkApprox("sin_halfpi", 1.0, 1e-15)
	checkApprox("sin_neghalfpi", -1.0, 1e-15)
	checkNaN("sin_nan")
	checkNaN("sin_inf")

	checkApprox("cos_0", 1.0, 1e-15)
	checkApprox("cos_pi", -1.0, 1e-15)
	checkNaN("cos_nan")
	checkNaN("cos_inf")

	checkApprox("tan_0", 0.0, 1e-15)
	checkApprox("tan_qpi", 1.0, 1e-15)
	checkNaN("tan_nan")
	checkNaN("tan_inf")

	checkApprox("atan_0", 0.0, 1e-15)
	checkApprox("atan_0_neg1", math.Pi, 1e-15)
	checkApprox("atan_1_0", math.Pi/2, 1e-15)
	checkApprox("atan_neg1_0", -math.Pi/2, 1e-15)
	checkApprox("atan_0_0", 0.0, 1e-15)
	checkNaN("atan_nan")

	checkApprox("acos_1", 0.0, 1e-15)
	checkApprox("acos_neg1", math.Pi, 1e-15)
	checkApprox("acos_0", math.Pi/2, 1e-15)
	checkNaN("acos_over")
	checkNaN("acos_under")
	checkNaN("acos_nan")
}

func TestStringFormatLuaParityEdgeCases(t *testing.T) {
	src := `
local qMin = string.format("%q", math.mininteger)
return {
	q_min = qMin,
	nonfinite = string.format("%f %g %e", 0/0, 1/0, -1/0),
	nonfinite_upper = string.format("%E %G %G", 0/0, 1/0, -1/0),
	nonfinite_flags = string.format("%+f|% f|%6f|%-6f|%06f|%+6f|%-+6f|%6f|%6E", 1/0, 1/0, 1/0, 1/0, 1/0, 1/0, 1/0, -1/0, 0/0),
	nonfinite_nan_flags = string.format("%+f|% f|%06f|%-+6f", 0/0, 0/0, 0/0, 0/0),
	hex_08x = string.format("%#08x", 15),
	hex_08X = string.format("%#08X", 15),
	hex_8x = string.format("%#8x", 15),
	hex_left = string.format("%-#8x", 15),
	hex_left_zero = string.format("%-#08x", 15),
	hex_08x_zero = string.format("%#08x", 0),
	hex_8x_zero = string.format("%#8x", 0),
	hex_prec = string.format("%#08.4x|%#8.4x|%-#8.4x", 15, 15, 15),
	hex_over = string.format("%#04x|%#02x|%#03x", 0x1234, 1, 1),
	hex_neg = string.format("%#08x", -1),
	oct_hash_prec0_zero = string.format("%#.0o", 0),
	oct_hash_prec0_nonzero = string.format("%#.0o", 8),
	oct_hash_width = string.format("%#5.0o|%-#5.0o|%#05.0o|%#08o|%#8o|%#08o", 0, 0, 0, 15, 15, 0),
	oct_hash_prec = string.format("%#8.4o|%#8.4o", 8, 15),
	hex_prec0_zero = string.format("%#.0x|%#.0X|%.0o", 0, 0, 0),
	str_right_pad = string.format("%5s", "\xc3\xa9"),
	str_left_pad = string.format("%-5s", "\xc3\xa9"),
	str_trunc_bytes = string.format("%.2s", "\xc3\xa9\xc3\xa9"),
	str_pad_trunc = string.format("%5.2s", "\xc3\xa9\xc3\xa9"),
	str_bare_nul = string.format("%s", "a\0b"),
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()

	qMin, err := StringOr(tbl, "q_min", "")
	if err != nil || qMin != "0x8000000000000000" {
		t.Fatalf("q_min = %q (err=%v), want %q", qMin, err, "0x8000000000000000")
	}
	roundTrip, err := Eval([]byte("return "+qMin+" + 1"), "q_min_rt.lua", nil, DefaultLimits())
	if err != nil {
		t.Fatalf("re-eval %q + 1 failed: %v", qMin, err)
	}
	if roundTrip.Kind() != KindInt {
		t.Fatalf("re-eval %q + 1 kind = %v, want KindInt", qMin, roundTrip.Kind())
	}
	if got, ok := roundTrip.AsInt64(); !ok || got != math.MinInt64+1 {
		t.Fatalf("re-eval %q + 1 = %d (ok=%v), want %d", qMin, got, ok, int64(math.MinInt64+1))
	}

	checks := []struct {
		key  string
		want string
	}{
		{"nonfinite", "nan inf -inf"},
		{"nonfinite_upper", "NAN INF -INF"},
		{"nonfinite_flags", "+inf| inf|   inf|inf   |   inf|  +inf|+inf  |  -inf|   NAN"},
		{"nonfinite_nan_flags", "nan|nan|   nan|nan   "},
		{"hex_08x", "0x00000f"},
		{"hex_08X", "0X00000F"},
		{"hex_8x", "     0xf"},
		{"hex_left", "0xf     "},
		{"hex_left_zero", "0xf     "},
		{"hex_08x_zero", "00000000"},
		{"hex_8x_zero", "       0"},
		{"hex_prec", "  0x000f|  0x000f|0x000f  "},
		{"hex_over", "0x1234|0x1|0x1"},
		{"hex_neg", "0xffffffffffffffff"},
		{"oct_hash_prec0_zero", "0"},
		{"oct_hash_prec0_nonzero", "010"},
		{"oct_hash_width", "    0|0    |    0|00000017|     017|00000000"},
		{"oct_hash_prec", "    0010|    0017"},
		{"hex_prec0_zero", "||"},
		{"str_right_pad", "   \xc3\xa9"},
		{"str_left_pad", "\xc3\xa9   "},
		{"str_trunc_bytes", "\xc3\xa9"},
		{"str_pad_trunc", "   \xc3\xa9"},
		{"str_bare_nul", "a\x00b"},
	}
	for _, tc := range checks {
		got, err := StringOr(tbl, tc.key, "")
		if err != nil || got != tc.want {
			t.Fatalf("%s = %q (err=%v), want %q", tc.key, got, err, tc.want)
		}
	}

	for _, expr := range []string{
		`return string.format("%5s", "a\0b")`,
		`return string.format("%.2s", "a\0b")`,
		`return string.format("%-s", "a\0b")`,
	} {
		_, err := Eval([]byte(expr), "str_nul_err.lua", nil, DefaultLimits())
		var luaErr *Error
		if !errors.As(err, &luaErr) || luaErr.Kind != ErrRuntime || !strings.Contains(luaErr.Msg, "string contains zeros") {
			t.Fatalf("%s: got err=%v, want ErrRuntime containing %q", expr, err, "string contains zeros")
		}
	}
}

func TestDecodeTypeErrorAttachesSourcePathAndSnippet(t *testing.T) {
	src := "return {\n\tmaxvelocity = \"fast\",\n\tbad = true,\n}\n"
	v, err := Eval([]byte(src), "units/bad.lua", nil, DefaultLimits())
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	tbl, ok := v.AsTable()
	if !ok {
		t.Fatal("expected table")
	}
	if _, err := Int64Or(tbl, "maxvelocity", 0); err == nil {
		t.Fatal("expected type error for maxvelocity")
	} else {
		var luaErr *Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("expected *luadata.Error, got %T", err)
		}
		if luaErr.Kind != ErrType {
			t.Fatalf("Kind = %v, want ErrType", luaErr.Kind)
		}
		if luaErr.LogicalPath != "units/bad.lua" {
			t.Fatalf("LogicalPath = %q, want units/bad.lua", luaErr.LogicalPath)
		}
		if luaErr.Line != 2 {
			t.Fatalf("Line = %d, want 2", luaErr.Line)
		}
		if luaErr.Snippet == "" || !strings.Contains(luaErr.Snippet, "maxvelocity") {
			t.Fatalf("Snippet = %q, want line containing maxvelocity", luaErr.Snippet)
		}
	}

	wrapped := WithContext(nil, WithSourceSnippet(
		&Error{Kind: ErrType, Line: 2, Column: 1, Msg: "bad field", Providers: []string{"dev-dir"}},
		[]byte(src),
	), "units/bad.lua")
	text := wrapped.Error()
	for _, want := range []string{"units/bad.lua", "providers searched [dev-dir]", "(2:1):", "maxvelocity"} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostic %q missing %q", text, want)
		}
	}
}
