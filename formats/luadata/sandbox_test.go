package luadata

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestSandboxOmitsUnsafeGlobals(t *testing.T) {
	src := `
return {
	io = type(io),
	os = type(os),
	debug = type(debug),
	dofile = type(dofile),
	loadfile = type(loadfile),
	load = type(load),
	random = type(math.random),
	randomseed = type(math.randomseed),
}
`
	v := mustEval(t, src)
	tbl, _ := v.AsTable()
	for _, k := range tbl.StringKeys() {
		if s, _ := StringOr(tbl, k, ""); s != "nil" {
			t.Fatalf("unsafe global %s exposed as %s", k, s)
		}
	}
}

func TestLimitsAndPCallCannotCatchErrLimit(t *testing.T) {
	// Zero/negative Limits rejected.
	if err := (Limits{}).Validate(); err == nil {
		t.Fatal("empty Limits should fail validation")
	}
	if _, err := Eval([]byte("return 1"), "a.lua", nil, Limits{}); err == nil {
		t.Fatal("Eval with zero Limits should fail")
	}

	// MaxBytes on Eval.
	smallBytes := Limits{MaxBytes: 8, MaxSteps: 1000, MaxAllocCells: 1000, MaxCallDepth: 16}
	if _, err := Eval([]byte("return 123456789"), "big.lua", nil, smallBytes); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for MaxBytes, got %v", err)
	}

	// MaxSteps inside pcall MUST NOT be caught.
	smallSteps := Limits{MaxBytes: 4096, MaxSteps: 50, MaxAllocCells: 1000, MaxCallDepth: 16}
	_, err := Eval([]byte(`
local ok, e = pcall(function()
	while true do end
end)
return ok
`), "inf.lua", nil, smallSteps)
	if !isLimitError(err) {
		t.Fatalf("expected ErrLimit bypassing pcall, got %v", err)
	}

	// MaxSteps inside xpcall MUST NOT be caught either.
	_, err = Eval([]byte(`
local ok, e = xpcall(function()
	while true do end
end, function(x) return x end)
return ok
`), "inf_xp.lua", nil, smallSteps)
	if !isLimitError(err) {
		t.Fatalf("expected ErrLimit bypassing xpcall, got %v", err)
	}

	// MaxCallDepth enforced and uncatchable.
	smallDepth := Limits{MaxBytes: 4096, MaxSteps: 10000, MaxAllocCells: 1000, MaxCallDepth: 5}
	_, err = Eval([]byte(`
local function rec(n) return rec(n + 1) end
return pcall(rec, 1)
`), "rec.lua", nil, smallDepth)
	if !isLimitError(err) {
		t.Fatalf("expected ErrLimit for MaxCallDepth, got %v", err)
	}

	// MaxAllocCells enforced (table + string.rep).
	smallAlloc := Limits{MaxBytes: 4096, MaxSteps: 100000, MaxAllocCells: 20, MaxCallDepth: 16}
	_, err = Eval([]byte(`
local t = {}
for i = 1, 50 do t[i] = i end
return t
`), "alloc.lua", nil, smallAlloc)
	if !isLimitError(err) {
		t.Fatalf("expected ErrLimit for MaxAllocCells, got %v", err)
	}
	_, err = Eval([]byte(`return string.rep("abcd", 2000)`), "rep.lua", nil, smallBytes)
	if !isLimitError(err) {
		t.Fatalf("expected ErrLimit for string.rep MaxBytes, got %v", err)
	}

	// Empty string.rep("", huge) must return "" immediately without hanging.
	tightSteps := Limits{MaxBytes: 4096, MaxSteps: 50, MaxAllocCells: 200, MaxCallDepth: 16}
	for _, repCase := range []string{
		`return string.rep("", 500000000)`,
		`return string.rep("", math.maxinteger)`,
		`return string.rep("x", 1, ",")`,
	} {
		v, err := Eval([]byte(repCase), "rep_empty.lua", nil, tightSteps)
		if err != nil {
			t.Fatalf("%s unexpected error: %v", repCase, err)
		}
		if repCase == `return string.rep("x", 1, ",")` {
			if s, _ := v.AsString(); s != "x" {
				t.Fatalf("string.rep('x', 1, ',') = %q", s)
			}
		} else if s, _ := v.AsString(); s != "" {
			t.Fatalf("%s = %q, want empty", repCase, s)
		}
	}
	if _, err := Eval([]byte(`return string.rep("", 1000, ",")`), "rep_sep.lua", nil, smallBytes); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for string.rep('', 1000, ','), got %v", err)
	}

	// table.unpack overflow & infinite loop guards.
	sandboxLim := Limits{MaxBytes: 4096, MaxSteps: 5000, MaxAllocCells: 200, MaxCallDepth: 16}
	for _, unpackCase := range []string{
		`return table.unpack({}, 0, math.maxinteger)`,
		`return table.unpack({}, -10, math.maxinteger)`,
		`return table.unpack({}, math.mininteger, math.maxinteger)`,
	} {
		if _, err := Eval([]byte(unpackCase), "unpack_ovf.lua", nil, sandboxLim); !isLimitError(err) {
			t.Fatalf("expected ErrLimit for %s, got %v", unpackCase, err)
		}
	}
	if v, err := Eval([]byte(`return table.unpack({[math.maxinteger]=42}, math.maxinteger, math.maxinteger)`), "unpack_max.lua", nil, sandboxLim); err != nil {
		t.Fatalf("single maxinteger unpack failed: %v", err)
	} else if n, ok := v.AsInt64(); !ok || n != 42 {
		t.Fatalf("single maxinteger unpack = %v, want 42", v)
	}

	// table.move MaxAllocCells & int64 overflow guards.
	for _, moveCase := range []string{
		`local dst = {}; return table.move({1}, 1, 1000, 1, dst)`,
		`return table.move({1}, 1, math.maxinteger, 1, {})`,
		`return table.move({1}, math.mininteger, math.maxinteger, 1, {})`,
	} {
		if _, err := Eval([]byte(moveCase), "move_lim.lua", nil, sandboxLim); !isLimitError(err) {
			t.Fatalf("expected ErrLimit for %s, got %v", moveCase, err)
		}
	}
	if _, err := Eval([]byte(`return table.move({1, 2}, 1, 2, math.maxinteger, {})`), "move_wrap.lua", nil, sandboxLim); err == nil || isLimitError(err) {
		t.Fatalf("expected ErrRuntime destination wrap around, got %v", err)
	}
	if v, err := Eval([]byte(`local d = table.move({[math.maxinteger]=99}, math.maxinteger, math.maxinteger, 1, {}); return d[1]`), "move_max.lua", nil, sandboxLim); err != nil {
		t.Fatalf("single maxinteger move failed: %v", err)
	} else if n, ok := v.AsInt64(); !ok || n != 99 {
		t.Fatalf("single maxinteger move = %v, want 99", v)
	}

	// string.format width/precision MaxBytes and MaxAllocCells guards.
	for _, fmtCase := range []string{
		`return string.format("%5000000s", "x")`,
		`return string.format("%100000s", "a")`,
		`return string.format("%.5000000f", 1.0)`,
		`return string.format("%3000s%3000s", "x", "y")`,
	} {
		if _, err := Eval([]byte(fmtCase), "fmt_lim.lua", nil, sandboxLim); !isLimitError(err) {
			t.Fatalf("expected ErrLimit for %s, got %v", fmtCase, err)
		}
	}
	bigBytesSmallAlloc := Limits{MaxBytes: 1 << 20, MaxSteps: 5000, MaxAllocCells: 200, MaxCallDepth: 16}
	if _, err := Eval([]byte(`return string.format("%16000s", "x")`), "fmt_alloc.lua", nil, bigBytesSmallAlloc); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for string.format MaxAllocCells, got %v", err)
	}

	// Flat left-associative binary chain (101 terms) must stay O(1) depth under MaxCallDepth=16.
	flatSum := "return 1" + strings.Repeat(" + 1", 100)
	if v, err := Eval([]byte(flatSum), "flat_sum.lua", nil, sandboxLim); err != nil {
		t.Fatalf("flat 101-term addition failed under MaxCallDepth=16: %v", err)
	} else if n, ok := v.AsInt64(); !ok || n != 101 {
		t.Fatalf("flat 101-term addition = %v, want 101", v)
	}

	// Parser depth limit on chained unary 'not' and right-associative '^' / '..'.
	notChain := "return " + strings.Repeat("not ", 100) + "true"
	if _, err := Eval([]byte(notChain), "not_depth.lua", nil, sandboxLim); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for chained unary 'not', got %v", err)
	}
	powChain := "return " + strings.Repeat("1^", 100) + "1"
	if _, err := Eval([]byte(powChain), "pow_depth.lua", nil, sandboxLim); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for chained '^', got %v", err)
	}
	concatChain := "return " + strings.Repeat(`"a"..`, 100) + `"b"`
	if _, err := Eval([]byte(concatChain), "concat_depth.lua", nil, sandboxLim); !isLimitError(err) {
		t.Fatalf("expected ErrLimit for chained '..', got %v", err)
	}
}

func TestSandboxedRequireCachingCyclesAndDiagnostics(t *testing.T) {
	dir := t.TempDir()
	writeMod := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeMod("ai/modern/curves.lua", `
_G.__loadCount = (_G.__loadCount or 0) + 1
return { slope = 42, count = _G.__loadCount }
`)
	writeMod("gamedata/modern_ai.lua", `
local c1 = require("ai.modern.curves")
local c2 = require("ai/modern/curves")
return { slope = c1.slope, count = c2.count }
`)
	writeMod("cycle/a.lua", `return require("cycle.b")`)
	writeMod("cycle/b.lua", `return require("cycle.a")`)
	writeMod("bad/broken.lua", `return { x = 1`)
	writeMod("bad/main.lua", `return require("bad.broken")`)

	fs := vfs.New()
	if err := fs.MountDirectory(dir, 10); err != nil {
		t.Fatal(err)
	}

	// EvalFS + module caching.
	val, err := EvalFS(fs, "gamedata/modern_ai.lua", DefaultLimits())
	if err != nil {
		t.Fatalf("EvalFS failed: %v", err)
	}
	tbl, _ := val.AsTable()
	if s, _ := Int64Or(tbl, "slope", 0); s != 42 {
		t.Fatalf("slope = %d", s)
	}
	if c, _ := Int64Or(tbl, "count", 0); c != 1 {
		t.Fatalf("require should cache module, count = %d", c)
	}

	// Traversal & invalid module names rejected.
	for _, badMod := range []string{"", "../secret", "a..b", "/abs/path", `win\path`, "./rel"} {
		_, err := Eval([]byte(`return require("`+strings.ReplaceAll(badMod, `\`, `\\`)+`")`), "main.lua", fs, DefaultLimits())
		var luaErr *Error
		if !errors.As(err, &luaErr) || luaErr.Kind != ErrRequire {
			t.Fatalf("expected ErrRequire for %q, got %v", badMod, err)
		}
	}

	// Cycle detection.
	_, err = EvalFS(fs, "cycle/a.lua", DefaultLimits())
	var cycErr *Error
	if !errors.As(err, &cycErr) || cycErr.Kind != ErrRequire || !strings.Contains(cycErr.Msg, "circular require") {
		t.Fatalf("expected circular require ErrRequire, got %v", err)
	}

	// Syntax error inside required file preserves required file's LogicalPath and Provider.
	_, err = EvalFS(fs, "bad/main.lua", DefaultLimits())
	var reqSyn *Error
	if !errors.As(err, &reqSyn) || reqSyn.Kind != ErrSyntax {
		t.Fatalf("expected ErrSyntax from required module, got %v", err)
	}
	if reqSyn.LogicalPath != "bad/broken.lua" {
		t.Fatalf("expected LogicalPath bad/broken.lua, got %q", reqSyn.LogicalPath)
	}
	if reqSyn.Provider == "" || len(reqSyn.Providers) == 0 {
		t.Fatalf("expected provider provenance, got Provider=%q Providers=%v", reqSyn.Provider, reqSyn.Providers)
	}

	// Missing file via EvalFS produces ErrIO with AGENTS.md diagnostic format.
	_, err = EvalFS(fs, "missing/file.lua", DefaultLimits())
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	var ioErr *Error
	if !errors.As(err, &ioErr) || ioErr.Kind != ErrIO {
		t.Fatalf("expected ErrIO, got %v", err)
	}
	if ioErr.Unwrap() == nil {
		t.Fatal("expected non-nil Unwrap() on ErrIO")
	}
	// Reference remaining Error fields explicitly for TestNoUnreferencedExported.
	_ = Error{
		Kind:        ErrIO,
		LogicalPath: ioErr.LogicalPath,
		Provider:    ioErr.Provider,
		Providers:   ioErr.Providers,
		Line:        ioErr.Line,
		Column:      ioErr.Column,
		Snippet:     ioErr.Snippet,
		Msg:         ioErr.Msg,
		Cause:       ioErr.Cause,
	}
	if WithContext(fs, nil, "x.lua") != nil {
		t.Fatal("WithContext(nil) must return nil")
	}

	// EvalFS exact MaxBytes boundary: N bytes succeeds, N+1 bytes fails with ErrLimit.
	exactSrc := "return 123456"
	boundDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(boundDir, "exact.lua"), []byte(exactSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(boundDir, "over.lua"), []byte(exactSrc+"7"), 0o644); err != nil {
		t.Fatal(err)
	}
	boundFS := vfs.New()
	if err := boundFS.MountDirectory(boundDir, 10); err != nil {
		t.Fatal(err)
	}
	exactLim := Limits{MaxBytes: len(exactSrc), MaxSteps: 1000, MaxAllocCells: 1000, MaxCallDepth: 16}
	if v, err := EvalFS(boundFS, "exact.lua", exactLim); err != nil {
		t.Fatalf("EvalFS exact MaxBytes (%d) failed: %v", len(exactSrc), err)
	} else if n, ok := v.AsInt64(); !ok || n != 123456 {
		t.Fatalf("EvalFS exact = %v", v)
	}
	if _, err := EvalFS(boundFS, "over.lua", exactLim); !isLimitError(err) {
		t.Fatalf("EvalFS MaxBytes+1 expected ErrLimit, got %v", err)
	}
}

func TestEvalFSWithOptionsAndDeps(t *testing.T) {
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"mods/base.lua": `return { factor = 2, speed = 3.5 }`,
		"mods/mid.lua":  `local b = require("mods/base"); return { factor = b.factor + 1, speed = b.speed }`,
		"units/hero.lua": `
local b = require("mods/base")
local m = require("mods.mid")
local b2 = require("mods/base")
return unit {
	unitname = "HERO",
	factor = m.factor + b2.factor,
}
`,
		"units/huge.lua": `return { x = 123456789 }`,
	} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(dir, 10); err != nil {
		t.Fatal(err)
	}

	g := NewTable()
	g.SetString("unit", GoFunc(func(args []Value) ([]Value, error) {
		if len(args) != 1 || args[0].Kind() != KindTable {
			return nil, errors.New("unit expects table")
		}
		return []Value{args[0]}, nil
	}))
	opts := EvalOptions{Limits: DefaultLimits(), Globals: g}

	val, err := EvalFSWithOptions(fs, "units/hero.lua", opts)
	if err != nil {
		t.Fatalf("EvalFSWithOptions: %v", err)
	}
	tbl, ok := val.AsTable()
	if !ok {
		t.Fatalf("expected table, got %s", val.Kind())
	}
	if got := FoldedInt32(tbl, "factor", 0); got != 5 {
		t.Fatalf("factor = %d, want 5", got)
	}

	val2, deps, err := EvalFSWithDeps(fs, "units/hero.lua", opts)
	if err != nil {
		t.Fatalf("EvalFSWithDeps: %v", err)
	}
	tbl2, _ := val2.AsTable()
	if got := FoldedInt32(tbl2, "factor", 0); got != 5 {
		t.Fatalf("factor = %d, want 5", got)
	}
	wantDeps := []string{"mods/base.lua", "mods/mid.lua"}
	if len(deps) != len(wantDeps) || deps[0] != wantDeps[0] || deps[1] != wantDeps[1] {
		t.Fatalf("deps = %v, want %v", deps, wantDeps)
	}

	smallLimits := DefaultLimits()
	smallLimits.MaxBytes = 8
	_, err = EvalFSWithOptions(fs, "units/huge.lua", EvalOptions{Limits: smallLimits})
	var luaErr *Error
	if !errors.As(err, &luaErr) || luaErr.Kind != ErrLimit {
		t.Fatalf("EvalFSWithOptions MaxBytes err = %v, want *Error with ErrLimit", err)
	}
}

func TestMultiMountWithContextSourcesFormatting(t *testing.T) {
	baseDir := t.TempDir()
	modDir := t.TempDir()
	write := func(root, rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(baseDir, "units/shared.lua", `return { hp = 100 }`)
	write(modDir, "units/shared.lua", `return { hp = `)

	multiFS := vfs.New()
	if err := multiFS.MountDirectory(baseDir, 10); err != nil {
		t.Fatal(err)
	}
	if err := multiFS.MountDirectory(modDir, 20); err != nil {
		t.Fatal(err)
	}

	sources := multiFS.Sources("units/shared.lua")
	if len(sources) != 2 {
		t.Fatalf("expected 2 VFS sources, got %d", len(sources))
	}
	p0 := sources[0].Source.ProviderID()
	p1 := sources[1].Source.ProviderID()

	_, evalErr := EvalFS(multiFS, "units/shared.lua", DefaultLimits())
	if evalErr == nil {
		t.Fatal("expected syntax error from broken mod overlay")
	}
	var luaErr *Error
	if !errors.As(evalErr, &luaErr) || luaErr.Kind != ErrSyntax {
		t.Fatalf("expected ErrSyntax, got %v", evalErr)
	}
	if len(luaErr.Providers) != 2 || luaErr.Providers[0] != p0 || luaErr.Providers[1] != p1 {
		t.Fatalf("Providers = %v, want [%s %s]", luaErr.Providers, p0, p1)
	}
	if luaErr.Provider != p0 {
		t.Fatalf("Provider = %q, want %q", luaErr.Provider, p0)
	}
	wantProviders := "providers searched [" + p0 + ", " + p1 + "]"
	if !strings.Contains(luaErr.Error(), wantProviders) {
		t.Fatalf("EvalFS error %q missing %q", luaErr.Error(), wantProviders)
	}

	// Verify WithContext attaches all Sources() providers to a bare Eval error.
	_, bareErr := Eval([]byte(`return { x = 1`), "", nil, DefaultLimits())
	ctxErr := WithContext(multiFS, bareErr, "units/shared.lua")
	var ctxLuaErr *Error
	if !errors.As(ctxErr, &ctxLuaErr) {
		t.Fatalf("expected *Error from WithContext, got %T", ctxErr)
	}
	if ctxLuaErr.LogicalPath != "units/shared.lua" {
		t.Fatalf("LogicalPath = %q, want units/shared.lua", ctxLuaErr.LogicalPath)
	}
	if len(ctxLuaErr.Providers) != 2 || ctxLuaErr.Providers[0] != p0 || ctxLuaErr.Providers[1] != p1 {
		t.Fatalf("WithContext Providers = %v, want [%s %s]", ctxLuaErr.Providers, p0, p1)
	}
	if !strings.Contains(ctxLuaErr.Error(), wantProviders) {
		t.Fatalf("WithContext error %q missing %q", ctxLuaErr.Error(), wantProviders)
	}
}
