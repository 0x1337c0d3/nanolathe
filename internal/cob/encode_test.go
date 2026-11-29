package cob

import (
	"slices"
	"testing"
)

func TestProgramScriptNames(t *testing.T) {
	var nilProg *Program
	if got := nilProg.ScriptNames(); got != nil {
		t.Fatalf("nil.ScriptNames() = %v, want nil", got)
	}
	emptyProg := &Program{}
	if got := emptyProg.ScriptNames(); got != nil {
		t.Fatalf("empty.ScriptNames() = %v, want nil", got)
	}

	raw := makeCOB(
		[]uint32{0x10065000, 0x10065000, 0x10065000},
		[]string{"Create", "AimPrimary", "Create"},
		[]uint32{0, 1, 2},
		[]string{"base", "turret"},
	)
	prog, err := Load(raw)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	names := prog.ScriptNames()
	want := []string{"Create", "AimPrimary", "Create"}
	if !slices.Equal(names, want) {
		t.Fatalf("ScriptNames() = %v, want %v", names, want)
	}
	names[0] = "Mutated"
	if again := prog.ScriptNames(); !slices.Equal(again, want) {
		t.Fatalf("ScriptNames() mutated internal slice: %v", again)
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	raw := makeCOB(
		[]uint32{
			0x10021001, 0, // push 0
			0x10065000,    // return (StartBuilding @ 0)
			0x10021001, 1, // push 1
			0x10065000,       // return (Helper @ 3)
			0x10062000, 1, 0, // call-script Helper
			0x10021001, 0,
			0x10065000, // return (Create @ 6)
		},
		[]string{"StartBuilding", "Helper", "Create"},
		[]uint32{0, 3, 6},
		[]string{"base", "arm"},
	)
	prog, err := Load(raw)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	prog.Statics = 4
	encoded, err := Encode(prog)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	reloaded, err := Load(encoded)
	if err != nil {
		t.Fatalf("Load(Encode): %v", err)
	}
	if !slices.Equal(reloaded.Code, prog.Code) {
		t.Fatalf("Code mismatch: got %v want %v", reloaded.Code, prog.Code)
	}
	if !slices.Equal(reloaded.Pieces, prog.Pieces) {
		t.Fatalf("Pieces mismatch: got %v want %v", reloaded.Pieces, prog.Pieces)
	}
	if reloaded.Statics != prog.Statics {
		t.Fatalf("Statics = %d, want %d", reloaded.Statics, prog.Statics)
	}
	if !slices.Equal(reloaded.ScriptsByID, prog.ScriptsByID) {
		t.Fatalf("ScriptsByID = %v, want %v", reloaded.ScriptsByID, prog.ScriptsByID)
	}
	if !slices.Equal(reloaded.ScriptNames(), prog.ScriptNames()) {
		t.Fatalf("ScriptNames = %v, want %v", reloaded.ScriptNames(), prog.ScriptNames())
	}
	if len(reloaded.Scripts) != len(prog.Scripts) {
		t.Fatalf("Scripts map len = %d, want %d", len(reloaded.Scripts), len(prog.Scripts))
	}
	for k, v := range prog.Scripts {
		if reloaded.Scripts[k] != v {
			t.Fatalf("Scripts[%q] = %d, want %d", k, reloaded.Scripts[k], v)
		}
	}
	if !slices.Equal(reloaded.buildAnimation, prog.buildAnimation) {
		t.Fatalf("buildAnimation = %v, want %v", reloaded.buildAnimation, prog.buildAnimation)
	}
	if reloaded.SourceChecksum != ContentChecksum(encoded) {
		t.Fatalf("SourceChecksum = %#x, want %#x", reloaded.SourceChecksum, ContentChecksum(encoded))
	}
}

func TestEncodeEmptyProgram(t *testing.T) {
	prog := &Program{}
	encoded, err := Encode(prog)
	if err != nil {
		t.Fatalf("Encode empty: %v", err)
	}
	reloaded, err := Load(encoded)
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if len(reloaded.Code) != 0 || len(reloaded.Pieces) != 0 || len(reloaded.ScriptNames()) != 0 {
		t.Fatalf("unexpected non-empty reload: %+v", reloaded)
	}
}

func TestEncodeValidationErrors(t *testing.T) {
	if _, err := Encode(nil); err == nil {
		t.Fatal("expected error for nil program")
	}
	if _, err := Encode(&Program{Statics: -1}); err == nil {
		t.Fatal("expected error for negative statics")
	}
	if _, err := Encode(&Program{ScriptsByID: []int{0}}); err == nil {
		t.Fatal("expected error when scriptNames length mismatches ScriptsByID")
	}
	if _, err := Encode(&Program{
		Code:        []uint32{0x10065000},
		ScriptsByID: []int{0},
		scriptNames: []string{""},
	}); err == nil {
		t.Fatal("expected error for empty script name")
	}
	if _, err := Encode(&Program{
		Code:        []uint32{0x10065000},
		ScriptsByID: []int{0},
		scriptNames: []string{"Create\x00bad"},
	}); err == nil {
		t.Fatal("expected error for NUL byte in script name")
	}
	if _, err := Encode(&Program{
		Code:        []uint32{0x10065000},
		ScriptsByID: []int{0},
		scriptNames: []string{"Create"},
		Pieces:      []string{""},
	}); err == nil {
		t.Fatal("expected error for empty piece name")
	}
	if _, err := Encode(&Program{
		Code:        []uint32{0x10065000},
		ScriptsByID: []int{0},
		scriptNames: []string{"Create"},
		Pieces:      []string{"base\x00x"},
	}); err == nil {
		t.Fatal("expected error for NUL byte in piece name")
	}
	if _, err := Encode(&Program{
		Code:        []uint32{0x10065000},
		ScriptsByID: []int{5},
		scriptNames: []string{"Create"},
	}); err == nil {
		t.Fatal("expected error for out-of-bounds ScriptsByID")
	}
	if _, err := Encode(&Program{
		Code:        nil,
		ScriptsByID: []int{1},
		scriptNames: []string{"Create"},
	}); err == nil {
		t.Fatal("expected error for non-zero ScriptsByID with empty Code")
	}
}

func TestBindingPathSupportsBOS(t *testing.T) {
	prog, err := Load(makeCOB([]uint32{0x10065000}, []string{"Create"}, []uint32{0}, []string{"base"}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := BindStrict(nil, BindingRequest{
		UnitName:    "TestUnit",
		ScriptPath:  "scripts/testunit.bos",
		Program:     prog,
		ModelPieces: []string{"base"},
	})
	if err != nil {
		t.Fatalf("BindStrict with .bos Program: %v", err)
	}
	if b.ScriptPath != "scripts/testunit.bos" {
		t.Fatalf("ScriptPath = %q, want scripts/testunit.bos", b.ScriptPath)
	}

	fs := bindingFS(t, nil)
	_, err = BindStrict(fs, BindingRequest{
		UnitName:    "TestUnit",
		ScriptPath:  "scripts/testunit.bos",
		ModelPieces: []string{"base"},
	})
	be, ok := err.(*BindingError)
	if !ok || !be.Has(BindingMalformedCOB) {
		t.Fatalf("BindStrict with nil Program & .bos = %v, want BindingMalformedCOB", err)
	}
}
