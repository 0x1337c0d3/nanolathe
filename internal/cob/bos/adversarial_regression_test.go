package bos

import (
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
)

func loadCraftedCOBProgram(t *testing.T, statics int, code []uint32) *cob.Program {
	t.Helper()
	stub, _, err := Compile([]byte("Create() { return 0; }"), "scripts/stub.bos", nil)
	if err != nil {
		t.Fatalf("stub compile: %v", err)
	}
	stub.Code = code
	stub.Statics = statics
	stub.Scripts = map[string]int{"Create": 0}
	stub.ScriptsByID = []int{0}
	raw, err := cob.Encode(stub)
	if err != nil {
		t.Fatalf("cob.Encode: %v", err)
	}
	prog, err := cob.Load(raw)
	if err != nil {
		t.Fatalf("cob.Load: %v", err)
	}
	return prog
}

// Reproduces F1 and F2: Decompile must not panic on out-of-range static slots
// and must reject absurd local slot indices or call arg counts instead of
// growing slices unboundedly.
func TestDecompileRejectsOutOfRangeStaticAndHugeLocalSlots(t *testing.T) {
	t.Run("static_slot_out_of_range_no_panic", func(t *testing.T) {
		prog := loadCraftedCOBProgram(t, 0, []uint32{
			0x10021001, 1, // push const 1
			0x10023004, 5, // pop static 5 (Statics == 0)
			0x10065000, // return
		})
		src, err := Decompile(prog)
		if err == nil && !strings.Contains(src, "static_5") {
			t.Fatalf("expected error or safe fallback for out-of-range static slot, got:\n%s", src)
		}
	})

	t.Run("huge_local_slot_bounded", func(t *testing.T) {
		prog := loadCraftedCOBProgram(t, 0, []uint32{
			0x10021001, 1, // push const 1
			0x10023002, ^uint32(0), // pop local 0xFFFFFFFF
			0x10065000, // return
		})
		if _, err := Decompile(prog); err == nil {
			t.Fatal("expected Decompile to reject absurd 0xFFFFFFFF local slot index")
		}
	})

	t.Run("oversized_local_slot_25000_rejected", func(t *testing.T) {
		prog := loadCraftedCOBProgram(t, 0, []uint32{
			0x10021001, 1, // push const 1
			0x10023002, 25000, // pop local 25000
			0x10065000, // return
		})
		if _, err := Decompile(prog); err == nil {
			t.Fatal("expected Decompile to reject oversized local slot index 25000")
		}
	})

	t.Run("huge_call_argc_bounded", func(t *testing.T) {
		prog := loadCraftedCOBProgram(t, 0, []uint32{
			0x10061000, 0, ^uint32(0), // start-script 0 with 0xFFFFFFFF args
			0x10065000, // return
		})
		if _, err := Decompile(prog); err == nil {
			t.Fatal("expected Decompile to reject absurd 0xFFFFFFFF call argc")
		}
	})
}

// Reproduces F6: preprocessor tokenizer rejects leading-dot literals .5
// even though compile.go parseScaledLiteral supports empty integer parts.
func TestCompileLeadingDotNumericLiterals(t *testing.T) {
	src := []byte("piece base;\nCreate() {\n\tmove base to y-axis [.5] now;\n\tturn base to x-axis <.5> now;\n\tmove base to x-axis [-.5] now;\n\tturn base to z-axis <-.5> now;\n}\n")
	prog, _, err := Compile(src, "scripts/leading_dot.bos", nil)
	if err != nil {
		t.Fatalf("expected leading-dot literals [.5], <.5>, [-.5], <-.5> to compile, got: %v", err)
	}
	if prog == nil || len(prog.Code) == 0 {
		t.Fatalf("expected non-empty compiled program, got %v", prog)
	}
}
