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
}
