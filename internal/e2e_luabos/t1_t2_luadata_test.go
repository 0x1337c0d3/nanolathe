//go:build e2e_luabos

package e2e_luabos_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// Compile-time check for contracted luadata value and table types.
var (
	_ luadata.Value
	_ *luadata.Table
)

func mustEvalLua(t *testing.T, src, logicalPath string, fs vfs.FSOps, limits luadata.Limits) luadata.Value {
	t.Helper()
	val, err := luadata.Eval([]byte(src), logicalPath, fs, limits)
	if err != nil {
		t.Fatalf("luadata.Eval(%s) unexpected error: %v", logicalPath, err)
	}
	return val
}

func TestLuadataF1CoreEvaluator_Tier1(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("comments_and_strings", func(t *testing.T) {
		src := `
-- single line comment
--[[ multi-line
     block comment ]]
local short = "hello\n\tworld\"\\"
local long1 = [[plain long string]]
local long2 = [=[nested [[brackets]] inside]=]
if #short ~= 14 then error("short len") end
if long1 ~= "plain long string" then error("long1") end
if long2 ~= "nested [[brackets]] inside" then error("long2") end
return { short = short, long1 = long1, long2 = long2 }
`
		mustEvalLua(t, src, "test/f1_strings.lua", nil, limits)
	})

	t.Run("scalars_and_types", func(t *testing.T) {
		src := `
local n = nil
local b1, b2 = true, false
local i = 0x2A
local f = 1.5e2
if n ~= nil or b1 ~= true or b2 ~= false then error("bool/nil") end
if i ~= 42 then error("hex int") end
if f ~= 150.0 then error("float sci") end
return { i = i, f = f }
`
		mustEvalLua(t, src, "test/f1_scalars.lua", nil, limits)
	})

	t.Run("locals_and_closures", func(t *testing.T) {
		src := `
local x = 10
local function makeCounter(start)
	local count = start
	return function(step)
		count = count + step
		return count
	end
end
local c1 = makeCounter(5)
local c2 = makeCounter(100)
if c1(2) ~= 7 or c1(3) ~= 10 then error("c1") end
if c2(1) ~= 101 then error("c2") end
if x ~= 10 then error("outer x") end
return c1(0)
`
		mustEvalLua(t, src, "test/f1_closures.lua", nil, limits)
	})

	t.Run("control_flow", func(t *testing.T) {
		src := `
local sum = 0
for i = 1, 10, 2 do
	if i == 9 then
		break
	elseif i == 3 then
		sum = sum + 30
	else
		sum = sum + i
	end
end
local w = 0
while w < 3 do
	w = w + 1
end
local r = 0
repeat
	r = r + 2
until r >= 6
if sum ~= (1 + 30 + 5 + 7) then error("for/if/break") end
if w ~= 3 or r ~= 6 then error("while/repeat") end
return sum
`
		mustEvalLua(t, src, "test/f1_flow.lua", nil, limits)
	})

	t.Run("operators", func(t *testing.T) {
		src := `
local a, b = 13, 5
if a + b ~= 18 or a - b ~= 8 or a * b ~= 65 then error("arith") end
if a // b ~= 2 or a % b ~= 3 or (2 ^ 4) ~= 16.0 then error("div/pow") end
if -a ~= -13 then error("unm") end
if (0xF0 & 0x3C) ~= 0x30 or (0x0A | 0x05) ~= 0x0F or (0xFF ~ 0x0F) ~= 0xF0 then error("bitwise") end
if (1 << 4) ~= 16 or (64 >> 3) ~= 8 then error("shift") end
if ("ab" .. "cd") ~= "abcd" or #"abcd" ~= 4 then error("concat/len") end
if not (a > b and b >= 5 and b < a and a <= 13 and a ~= b and a == 13) then error("rel") end
return true
`
		mustEvalLua(t, src, "test/f1_ops.lua", nil, limits)
	})

	t.Run("EvalFS_loads_from_vfs", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"gamedata/sample.lua": []byte(`
local t = { ok = true, count = 3 + 4 }
if t.ok ~= true or t.count ~= 7 then error("evalfs validation failed") end
return t
`),
			},
		}})
		val, err := luadata.EvalFS(fs, "gamedata/sample.lua", limits)
		if err != nil {
			t.Fatalf("luadata.EvalFS: %v", err)
		}
		if reflect.ValueOf(val).IsZero() {
			t.Fatal("luadata.EvalFS returned zero Value")
		}
	})
}

func TestLuadataF1CoreEvaluator_Tier2_Boundary(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("empty_and_comment_only_chunk", func(t *testing.T) {
		mustEvalLua(t, "   -- nothing here\n--[[ block ]]  ", "test/f1_empty.lua", nil, limits)
	})

	t.Run("int64_min_max_boundaries", func(t *testing.T) {
		src := `
local maxI = 0x7fffffffffffffff
local minI = -0x7fffffffffffffff - 1
if maxI <= 0 or minI >= 0 then error("sign") end
if maxI + 1 ~= minI then error("wrap") end
return maxI
`
		mustEvalLua(t, src, "test/f1_int64.lua", nil, limits)
	})

	t.Run("nested_long_brackets_and_leading_newline", func(t *testing.T) {
		src := "local s = [==[\nfirst line\n[=[inner]=]\n]==]\nif s ~= \"first line\\n[=[inner]=]\\n\" then error(\"long bracket\") end\nreturn s\n"
		mustEvalLua(t, src, "test/f1_longbracket.lua", nil, limits)
	})

	t.Run("short_circuit_and_or", func(t *testing.T) {
		src := `
local function boom()
	error("must not execute")
end
local a = false and boom()
local b = true or boom()
if a ~= false or b ~= true then error("short circuit") end
return true
`
		mustEvalLua(t, src, "test/f1_shortcircuit.lua", nil, limits)
	})

	t.Run("syntax_error_reports_location", func(t *testing.T) {
		src := "local a = 1\nlocal b = (\nreturn a\n"
		_, err := luadata.Eval([]byte(src), "units/broken.lua", nil, limits)
		if err == nil {
			t.Fatal("expected syntax error, got nil")
		}
		var lerr *luadata.Error
		if !errors.As(err, &lerr) {
			t.Fatalf("expected *luadata.Error, got %T (%v)", err, err)
		}
		if lerr.LogicalPath != "units/broken.lua" || lerr.Line < 2 || lerr.Column <= 0 {
			t.Fatalf("unexpected Error metadata: %+v", lerr)
		}
	})

	t.Run("eval_fs_missing_file_error", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 10, Files: map[string][]byte{}}})
		_, err := luadata.EvalFS(fs, "units/does_not_exist.lua", limits)
		if err == nil {
			t.Fatal("expected error for missing file")
		}
		if !strings.Contains(err.Error(), "units/does_not_exist.lua") {
			t.Fatalf("missing path in error: %v", err)
		}
	})
}

func TestLuadataF2OrderedTable_Tier1(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("record_keys_preserve_insertion_order", func(t *testing.T) {
		src := `
local t = { z = 1, a = 2, m = 3, b = 4 }
local order = {}
for k, v in pairs(t) do
	order[#order + 1] = k .. "=" .. tostring(v)
end
local joined = table.concat(order, ",")
if joined ~= "z=1,a=2,m=3,b=4" then error("order=" .. joined) end
return t
`
		mustEvalLua(t, src, "test/f2_record.lua", nil, limits)
	})

	t.Run("array_and_ipairs_order", func(t *testing.T) {
		src := `
local arr = { "first", "second", "third" }
if #arr ~= 3 then error("len") end
local out = ""
for i, v in ipairs(arr) do
	out = out .. tostring(i) .. ":" .. v .. ";"
end
if out ~= "1:first;2:second;3:third;" then error("ipairs=" .. out) end
return arr
`
		mustEvalLua(t, src, "test/f2_array.lua", nil, limits)
	})

	t.Run("computed_bracket_keys", func(t *testing.T) {
		src := `
local t = { ["k" .. 2] = 20, [10] = "ten", ["k1"] = 10 }
local keys = {}
for k in pairs(t) do
	keys[#keys + 1] = tostring(k)
end
local got = table.concat(keys, ",")
if got ~= "k2,10,k1" then error("keys=" .. got) end
return t
`
		mustEvalLua(t, src, "test/f2_computed.lua", nil, limits)
	})

	t.Run("repeated_eval_determinism", func(t *testing.T) {
		src := `
local t = { alpha = 1, [99] = 2, zeta = 3, beta = 4, [2] = 5 }
local acc = {}
for k, v in pairs(t) do
	acc[#acc + 1] = tostring(k) .. "=" .. tostring(v)
end
local want = "alpha=1,99=2,zeta=3,beta=4,2=5"
if table.concat(acc, ",") ~= want then error("determinism") end
return t
`
		for i := 0; i < 20; i++ {
			mustEvalLua(t, src, "test/f2_repeat.lua", nil, limits)
		}
	})

	t.Run("nested_section_order_for_catalog_semantics", func(t *testing.T) {
		src := `
local weapons = {
	LASER_B = { id = 1, range = 200 },
	LASER_A = { id = 1, range = 350 },
}
local lastRange = 0
for _, def in pairs(weapons) do
	lastRange = def.range
end
if lastRange ~= 350 then error("lastRange=" .. tostring(lastRange)) end
return weapons
`
		mustEvalLua(t, src, "test/f2_sections.lua", nil, limits)
	})
}

func TestLuadataF2OrderedTable_Tier2_Boundary(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("empty_table_pairs_and_len", func(t *testing.T) {
		src := `
local t = {}
if #t ~= 0 then error("non-zero empty len") end
local count = 0
for _ in pairs(t) do
	count = count + 1
end
if count ~= 0 then error("non-empty pairs") end
return t
`
		mustEvalLua(t, src, "test/f2_empty.lua", nil, limits)
	})

	t.Run("overwrite_existing_key_preserves_unique_entry", func(t *testing.T) {
		src := `
local t = { a = 1, b = 2, c = 3 }
t.a = 99
local out = {}
for k, v in pairs(t) do
	out[#out + 1] = k .. "=" .. tostring(v)
end
if #out ~= 3 then error("duplicate key count=" .. tostring(#out)) end
if t.a ~= 99 then error("value not updated") end
return t
`
		mustEvalLua(t, src, "test/f2_overwrite.lua", nil, limits)
	})

	t.Run("delete_key_with_nil_omits_from_pairs", func(t *testing.T) {
		src := `
local t = { a = 1, b = 2, c = 3 }
t.b = nil
local out = {}
for k in pairs(t) do
	out[#out + 1] = k
end
local got = table.concat(out, ",")
if got ~= "a,c" then error("after nil=" .. got) end
return t
`
		mustEvalLua(t, src, "test/f2_delete.lua", nil, limits)
	})

	t.Run("sparse_integer_keys_with_holes", func(t *testing.T) {
		src := `
local t = { [1] = "a", [5] = "e", [3] = "c" }
local ip = {}
for i, v in ipairs(t) do
	ip[#ip + 1] = tostring(i) .. ":" .. v
end
if table.concat(ip, ",") ~= "1:a" then error("ipairs did not stop at hole") end
local p = {}
for k, v in pairs(t) do
	p[#p + 1] = tostring(k) .. ":" .. v
end
if table.concat(p, ",") ~= "1:a,5:e,3:c" then error("pairs=" .. table.concat(p, ",")) end
return t
`
		mustEvalLua(t, src, "test/f2_sparse.lua", nil, limits)
	})

	t.Run("mixed_int_float_equivalent_key", func(t *testing.T) {
		src := `
local t = {}
t[1] = "one"
if t[1.0] ~= "one" then error("1.0 did not alias 1") end
t[2.0] = "two"
if t[2] ~= "two" then error("2 did not alias 2.0") end
return t
`
		mustEvalLua(t, src, "test/f2_intfloat_key.lua", nil, limits)
	})
}

func TestLuadataF3NumericPortability_Tier1(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("float64_rounding_barrier", func(t *testing.T) {
		src := `
local a = 1.0000001
local b = 1.0000002
local c = -1.0000003
-- Without FMA fusion, a*b rounds to float64 before + c.
local res = a * b + c
local prod = a * b
if res ~= (prod + c) then error("fused multiply-add detected") end
return res
`
		mustEvalLua(t, src, "test/f3_barrier.lua", nil, limits)
	})

	t.Run("math_exact_allowlist", func(t *testing.T) {
		wantDist := numeric.Distance(1.0, 1.0)
		wantTrunc := numeric.TruncateFloat64ToInt64(-3.9)
		src := `
if math.abs(-42) ~= 42 then error("abs") end
if math.floor(3.9) ~= 3 or math.ceil(3.1) ~= 4 then error("floor/ceil") end
if math.floor(-3.1) ~= -4 or math.ceil(-3.9) ~= -3 then error("neg floor/ceil") end
if math.min(5, 2, 9) ~= 2 or math.max(5, 2, 9) ~= 9 then error("min/max") end
if math.sqrt(9.0) ~= 3.0 or math.sqrt(2.25) ~= 1.5 then error("sqrt") end
return { dist = math.sqrt(2.0), trunc = -math.floor(3.9) }
`
		val := mustEvalLua(t, src, "test/f3_math.lua", nil, limits)
		if reflect.ValueOf(val).IsZero() || wantDist <= 1.414 || wantTrunc != -3 {
			t.Fatalf("unexpected math numeric check: val=%v wantDist=%v wantTrunc=%d", val, wantDist, wantTrunc)
		}
	})

	t.Run("integer_floor_division_and_modulo", func(t *testing.T) {
		src := `
if 7 // 2 ~= 3 then error("pos idiv") end
if -7 // 2 ~= -4 then error("neg idiv") end
if -7 % 2 ~= 1 then error("neg mod") end
return true
`
		mustEvalLua(t, src, "test/f3_idiv.lua", nil, limits)
	})

	t.Run("float_to_int_narrowing_exact", func(t *testing.T) {
		src := `
if (10.0 & 6) ~= 2 then error("band") end
if (1 << 3.0) ~= 8 then error("shl") end
return true
`
		mustEvalLua(t, src, "test/f3_narrow.lua", nil, limits)
	})

	t.Run("numeric_equality_int_and_float", func(t *testing.T) {
		src := `
if not (42 == 42.0) then error("42 == 42.0") end
if 1.5 == 1 then error("1.5 == 1") end
return true
`
		mustEvalLua(t, src, "test/f3_eq.lua", nil, limits)
	})
}

func TestLuadataF3NumericPortability_Tier2_Boundary(t *testing.T) {
	limits := luadata.DefaultLimits()

	t.Run("non_integral_float_bitwise_error", func(t *testing.T) {
		_, err := luadata.Eval([]byte(`return 1.5 & 1`), "test/f3_badbit.lua", nil, limits)
		if err == nil {
			t.Fatal("expected error narrowing non-integral float 1.5 to integer")
		}
	})

	t.Run("forbidden_math_rng_absent_and_trig_deterministic", func(t *testing.T) {
		src := `
if math.random ~= nil or math.randomseed ~= nil then error("rng present") end
if math.sin == nil or math.cos == nil or math.tan == nil or math.atan == nil or math.acos == nil then error("trig missing") end
return { s = math.sin(0), c = math.cos(0), t = math.tan(0), at = math.atan(0, 1), ac = math.acos(1) }
`
		val := mustEvalLua(t, src, "test/f3_trig.lua", nil, limits)
		tbl, ok := val.AsTable()
		if !ok {
			t.Fatalf("expected table, got %s", val.Kind())
		}
		checkTrig := func(key string, want float64) {
			v, exists := tbl.GetString(key)
			if !exists {
				t.Fatalf("missing %s", key)
			}
			got, ok := v.AsFloat64()
			if !ok || got != want {
				t.Fatalf("%s = %v (ok=%v), want %v", key, got, ok, want)
			}
		}
		checkTrig("s", numeric.SinRadians(0))
		checkTrig("c", numeric.CosRadians(0))
		checkTrig("t", numeric.TanRadians(0))
		checkTrig("at", numeric.Atan2Radians(0, 1))
		checkTrig("ac", numeric.AcosRadians(1))
	})

	t.Run("div_by_zero_integer_error", func(t *testing.T) {
		if _, err := luadata.Eval([]byte(`return 1 // 0`), "test/f3_div0.lua", nil, limits); err == nil {
			t.Fatal("expected error for 1 // 0")
		}
		if _, err := luadata.Eval([]byte(`return 1 % 0`), "test/f3_mod0.lua", nil, limits); err == nil {
			t.Fatal("expected error for 1 % 0")
		}
	})

	t.Run("negative_zero_and_nan_handling", func(t *testing.T) {
		src := `
local nz = -0.0
if nz ~= 0.0 then error("-0.0 ~= 0.0") end
local nan = 0.0 / 0.0
if nan == nan then error("NaN == NaN") end
return true
`
		mustEvalLua(t, src, "test/f3_nan.lua", nil, limits)
	})

	t.Run("float_division_preserves_ieee754", func(t *testing.T) {
		src := `
local half = 1 / 2
if half ~= 0.5 then error("1/2=" .. tostring(half)) end
return half
`
		mustEvalLua(t, src, "test/f3_fdiv.lua", nil, limits)
	})
}

func TestLuadataF4SandboxAndLimits_Tier1(t *testing.T) {
	t.Run("default_limits_matches_tdf", func(t *testing.T) {
		got := luadata.DefaultLimits()
		want := formats.DefaultTDFLimits()
		if got.MaxBytes != want.MaxBytes {
			t.Fatalf("DefaultLimits().MaxBytes = %d, want %d", got.MaxBytes, want.MaxBytes)
		}
		if got.MaxSteps <= 0 || got.MaxAllocCells <= 0 || got.MaxCallDepth <= 0 {
			t.Fatalf("invalid positive limits: %+v", got)
		}
	})

	t.Run("sandboxed_require_via_vfs", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"ai/modern/params.lua": []byte(`return { h = 250, calls = 1 }`),
				"gamedata/main.lua": []byte(`
local p1 = require("ai/modern/params")
local p2 = require("ai/modern/params")
if p1 ~= p2 then error("require did not cache module") end
if p1.h ~= 250 then error("bad module field") end
return p1
`),
			},
		}})
		if _, err := luadata.EvalFS(fs, "gamedata/main.lua", luadata.DefaultLimits()); err != nil {
			t.Fatalf("EvalFS with require: %v", err)
		}
	})

	t.Run("sandboxed_globals_omitted", func(t *testing.T) {
		src := `
for _, name in ipairs({ "io", "os", "debug", "loadfile", "dofile", "load", "collectgarbage" }) do
	if _G[name] ~= nil then
		error("unsafe global exposed: " .. name)
	end
end
return true
`
		mustEvalLua(t, src, "test/f4_globals.lua", nil, luadata.DefaultLimits())
	})

	t.Run("structured_error_has_provider_and_snippet", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"units/badunit.lua": []byte("return {\n\tunitname = \"BAD\",\n\tbad = 1 + ,\n}\n"),
			},
		}})
		_, err := luadata.EvalFS(fs, "units/badunit.lua", luadata.DefaultLimits())
		if err == nil {
			t.Fatal("expected structured diagnostic error")
		}
		var lerr *luadata.Error
		if !errors.As(err, &lerr) {
			t.Fatalf("expected *luadata.Error, got %T (%v)", err, err)
		}
		if lerr.LogicalPath != "units/badunit.lua" || lerr.Provider == "" || lerr.Line != 3 || lerr.Column <= 0 || lerr.Snippet == "" {
			t.Fatalf("incomplete *luadata.Error: %+v", lerr)
		}
	})

	t.Run("require_uses_higher_priority_mount", func(t *testing.T) {
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name:     "base.hpi",
			Priority: 10,
			Files: []vfs.ArchiveFile{
				{Path: "ai/modern/params.lua", Data: []byte(`return { h = 100 }`)},
				{Path: "gamedata/main.lua", Data: []byte(`local p = require("ai/modern/params"); if p.h ~= 333 then error("wrong priority") end; return p`)},
			},
		}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"ai/modern/params.lua": []byte(`return { h = 333 }`),
			},
		}})
		if _, err := luadata.EvalFS(fs, "gamedata/main.lua", luadata.DefaultLimits()); err != nil {
			t.Fatalf("EvalFS priority require: %v", err)
		}
	})
}

func TestLuadataF4SandboxAndLimits_Tier2_Boundary(t *testing.T) {
	t.Run("require_cycle_rejected", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"a.lua": []byte(`return require("b")`),
				"b.lua": []byte(`return require("a")`),
			},
		}})
		_, err := luadata.EvalFS(fs, "a.lua", luadata.DefaultLimits())
		if err == nil {
			t.Fatal("expected require cycle error")
		}
	})

	t.Run("require_path_traversal_rejected", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"ok.lua": []byte(`return { x = 1 }`),
			},
		}})
		for _, mod := range []string{"../ok", "/ok", `..\ok`, "sub/../../ok"} {
			_, err := luadata.Eval([]byte(`return require("`+mod+`")`), "test/trav.lua", fs, luadata.DefaultLimits())
			if err == nil {
				t.Fatalf("expected path traversal rejection for %q", mod)
			}
		}
	})

	t.Run("limit_max_bytes_exceeded", func(t *testing.T) {
		limits := luadata.DefaultLimits()
		limits.MaxBytes = 32
		src := strings.Repeat("local x = 1\n", 10)
		if _, err := luadata.Eval([]byte(src), "test/big.lua", nil, limits); err == nil {
			t.Fatal("expected MaxBytes error")
		}
	})

	t.Run("limit_max_steps_exceeded", func(t *testing.T) {
		limits := luadata.DefaultLimits()
		limits.MaxSteps = 100
		if _, err := luadata.Eval([]byte(`while true do end`), "test/inf.lua", nil, limits); err == nil {
			t.Fatal("expected MaxSteps error")
		}
	})

	t.Run("limit_max_alloc_cells_exceeded", func(t *testing.T) {
		limits := luadata.DefaultLimits()
		limits.MaxAllocCells = 64
		src := `
local t = {}
for i = 1, 200 do
	t[i] = { i, i + 1, i + 2 }
end
return t
`
		if _, err := luadata.Eval([]byte(src), "test/alloc.lua", nil, limits); err == nil {
			t.Fatal("expected MaxAllocCells error")
		}
	})

	t.Run("limit_max_call_depth_exceeded", func(t *testing.T) {
		limits := luadata.DefaultLimits()
		limits.MaxCallDepth = 8
		src := `
local function f(n)
	return f(n + 1)
end
return f(0)
`
		if _, err := luadata.Eval([]byte(src), "test/depth.lua", nil, limits); err == nil {
			t.Fatal("expected MaxCallDepth error")
		}
	})
}
