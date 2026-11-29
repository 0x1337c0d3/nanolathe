//go:build e2e_luabos

package e2e_luabos_test

import (
	"errors"
	"math"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestLuadataAdversarialBoundaries_Tier5(t *testing.T) {
	opts := luadata.EvalOptions{Limits: luadata.DefaultLimits()}

	t.Run("pcall_cannot_catch_limits_and_tombstone_churn_charges_alloc", func(t *testing.T) {
		_, err := luadata.EvalWithOptions([]byte(`return pcall(function() while true do end end)`), "pcall_steps.lua", nil, luadata.EvalOptions{
			Limits: luadata.Limits{MaxBytes: 1 << 20, MaxSteps: 500, MaxAllocCells: 1000, MaxCallDepth: 64},
		})
		var le *luadata.Error
		if !errors.As(err, &le) || le.Kind != luadata.ErrLimit {
			t.Fatalf("expected ErrLimit from pcall step exhaustion, got: %v", err)
		}

		_, err = luadata.EvalWithOptions([]byte(`
			local tbl = {}
			for i = 1, 20000 do
				tbl.k = i
				tbl.k = nil
			end
			return tbl
		`), "churn.lua", nil, luadata.EvalOptions{
			Limits: luadata.Limits{MaxBytes: 1 << 20, MaxSteps: 200000, MaxAllocCells: 500, MaxCallDepth: 64},
		})
		if !errors.As(err, &le) || le.Kind != luadata.ErrLimit {
			t.Fatalf("expected ErrLimit from delete/reinsert churn, got: %v", err)
		}
	})

	t.Run("integer_bounds_for_loops_fmod_zero_and_z_escape", func(t *testing.T) {
		src := []byte("local up = {}\nfor i = math.maxinteger - 1, math.maxinteger do up[#up + 1] = i end\nlocal down = {}\nfor i = math.mininteger + 1, math.mininteger, -1 do down[#down + 1] = i end\nlocal z = \"hello\\z   \n\t  world\"\nreturn { up_n = #up, up_last = up[2], down_n = #down, down_last = down[2], fmod00 = math.fmod(0.0, 0.0), z = z }\n")
		v, err := luadata.EvalWithOptions(src, "bounds.lua", nil, opts)
		if err != nil {
			t.Fatalf("EvalWithOptions failed: %v", err)
		}
		tbl, _ := v.AsTable()
		if got, ok := tbl.GetString("up_last"); !ok || got.String() != "9223372036854775807" {
			t.Fatalf("up_last = %v, want math.maxinteger", got)
		}
		if got, ok := tbl.GetString("down_last"); !ok || got.String() != "-9223372036854775808" {
			t.Fatalf("down_last = %v, want math.mininteger", got)
		}
		if got, ok := tbl.GetString("z"); !ok || got.String() != "helloworld" {
			t.Fatalf("z = %q, want helloworld", got.String())
		}
		if fval, ok := tbl.GetString("fmod00"); !ok {
			t.Fatal("missing fmod00")
		} else if f, ok := fval.AsFloat64(); !ok || !math.IsNaN(f) {
			t.Fatalf("math.fmod(0.0, 0.0) = %v, want NaN", f)
		}
	})

	t.Run("require_false_cache_isolation_and_traversal", func(t *testing.T) {
		root := writeDirTree(t, t.TempDir(), map[string][]byte{
			"mods/ret_false.lua": []byte(`_count = (_count or 0) + 1; return false`),
			"main.lua":           []byte(`local a = require("mods.ret_false"); local b = require("mods.ret_false"); return { a = a, b = b, count = _count }`),
			"trav.lua":           []byte(`return require("../secret")`),
		})
		fs := vfs.New()
		t.Cleanup(func() { _ = fs.Close() })
		if err := fs.MountDirectory(root, 10); err != nil {
			t.Fatal(err)
		}
		v, deps, err := luadata.EvalFSWithDeps(fs, "main.lua", opts)
		if err != nil {
			t.Fatalf("EvalFSWithDeps failed: %v", err)
		}
		tbl, _ := v.AsTable()
		if a, _ := tbl.GetString("a"); a.String() != "false" {
			t.Fatalf("first require(ret_false) = %v, want false", a)
		}
		if c, _ := tbl.GetString("count"); c.String() != "1" {
			t.Fatalf("ret_false evaluated %v times, want 1 (cached false)", c)
		}
		if len(deps) != 1 || deps[0] != "mods/ret_false.lua" {
			t.Fatalf("deps = %v, want [mods/ret_false.lua]", deps)
		}
		if _, err := luadata.EvalFSWithOptions(fs, "trav.lua", opts); err == nil {
			t.Fatal("expected require(../secret) to fail")
		}
	})
}

func TestBOSVFSHeaderOverrideAndMacroNesting_Tier5(t *testing.T) {
	root := writeDirTree(t, t.TempDir(), map[string][]byte{
		"scripts/sfxtype.h": []byte("#define CUSTOM_SFX 777\n"),
		"scripts/a.h":       []byte("#include \"b.h\"\n"),
		"scripts/b.h":       []byte("#include \"a.h\"\n"),
	})
	fs := vfs.New()
	t.Cleanup(func() { _ = fs.Close() })
	if err := fs.MountDirectory(root, 10); err != nil {
		t.Fatal(err)
	}

	prog, _, deps, err := bos.CompileWithDeps([]byte("#include \"sfxtype.h\"\npiece base;\nCreate() { return CUSTOM_SFX; }\n"), "scripts/over.bos", fs)
	if err != nil || prog == nil || len(deps) != 1 || deps[0] != "scripts/sfxtype.h" {
		t.Fatalf("VFS sfxtype.h override failed: err=%v deps=%v prog=%v", err, deps, prog)
	}

	if _, _, err := bos.Compile([]byte("#include \"a.h\"\nCreate(){}\n"), "scripts/cyc.bos", fs); err == nil {
		t.Fatal("expected #include cycle error")
	}

	nest := []byte("#define ADD(a,b) ((a)+(b))\n#define OUTER 1\npiece base;\nCreate() {\n#ifdef OUTER\n  #ifndef INNER\n    return ADD(2, 3);\n  #else\n    return 99;\n  #endif\n#else\n  return 0;\n#endif\n}\n")
	if p, _, _, err := bos.CompileWithDeps(nest, "scripts/nest.bos", fs); err != nil || p == nil {
		t.Fatalf("nested #ifdef + function-like macro failed: err=%v", err)
	}
}
