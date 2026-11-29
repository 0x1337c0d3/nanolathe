//go:build e2e_luabos

package e2e_luabos_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/sim/rng"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

const (
	cobOpTurn        = uint32(0x10002000)
	cobOpMove        = uint32(0x10001000)
	cobOpPushLocal   = uint32(0x10021002)
	cobOpPushStatic  = uint32(0x10021004)
	cobOpAllocLocal  = uint32(0x10022000)
	cobOpPopLocal    = uint32(0x10023002)
	cobOpPopStatic   = uint32(0x10023004)
	cobOpAdd         = uint32(0x10031000)
	cobOpSub         = uint32(0x10032000)
	cobOpEqual       = uint32(0x10055000)
	cobOpLessThan    = uint32(0x10051000)
	cobOpJump        = uint32(0x10064000)
	cobOpJumpIfFalse = uint32(0x10066000)
	cobOpExplode     = uint32(0x10071000)
)

type testExplosionSink struct {
	shatter []cob.ShatterExplosion
	bitmaps []cob.BitmapExplosion
}

func (s *testExplosionSink) AdmitWholePiece(cob.WholePieceExplosion) bool { return false }
func (s *testExplosionSink) AdmitShatter(e cob.ShatterExplosion) bool {
	s.shatter = append(s.shatter, e)
	return false
}
func (s *testExplosionSink) AdmitBitmap(e cob.BitmapExplosion) bool {
	s.bitmaps = append(s.bitmaps, e)
	return false
}

func runScriptAndCaptureReturn(t *testing.T, prog *cob.Program, name string, args ...int32) int32 {
	t.Helper()
	vm := cob.NewVM(prog)
	if !vm.StartByName(name, args) {
		t.Fatalf("StartByName(%s) failed", name)
	}
	tid := vm.LastStartedThread()
	vm.Drain(1)
	got, ok := vm.ConsumeReturn(tid)
	if !ok {
		t.Fatalf("ConsumeReturn(%s, tid=%d) returned false", name, tid)
	}
	return got
}

func TestCobBosF5Decompiler_Tier1(t *testing.T) {
	t.Run("pieces_and_statics_declarations", func(t *testing.T) {
		raw := buildCOBBytes(cobBuildSpec{
			Statics:       2,
			Scripts:       []string{"Create"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"base", "turret", "barrel"},
			Code: []uint32{
				cobOpPushConst, 7,
				cobOpPopStatic, 0,
				cobOpPushStatic, 0,
				cobOpPopStatic, 1,
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		for _, p := range []string{"piece", "base", "turret", "barrel", "static-var"} {
			if !strings.Contains(src, p) {
				t.Fatalf("decompiled BOS missing %q:\n%s", p, src)
			}
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/test.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if !slices.Equal(recompiled.Pieces, prog.Pieces) || recompiled.Statics != prog.Statics {
			t.Fatalf("recompiled metadata mismatch: pieces=%v statics=%d", recompiled.Pieces, recompiled.Statics)
		}
	})

	t.Run("functions_in_script_code_index_order", func(t *testing.T) {
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Create", "AimPrimary", "Killed"},
			ScriptIndexes: []uint32{0, 3, 10},
			Pieces:        []string{"base", "turret"},
			Code: []uint32{
				// 0: Create()
				cobOpPushConst, 0,
				cobOpReturn,
				// 3: AimPrimary(heading, pitch)
				cobOpPushLocal, 0,
				cobOpPushLocal, 1,
				cobOpAdd,
				cobOpPopLocal, 0,
				cobOpPushConst, 1,
				cobOpReturn,
				// 10: Killed(severity, corpsetype)
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/order.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if !slices.Equal(recompiled.ScriptNames(), prog.ScriptNames()) {
			t.Fatalf("ScriptNames = %v, want %v", recompiled.ScriptNames(), prog.ScriptNames())
		}
		if len(recompiled.ScriptsByID) != len(prog.ScriptsByID) {
			t.Fatalf("ScriptsByID len = %d, want %d", len(recompiled.ScriptsByID), len(prog.ScriptsByID))
		}
	})

	t.Run("structured_if_else_and_while_recovery", func(t *testing.T) {
		// Function Branch(x): if (x == 1) return 10; else return 20;
		// Plus Loop(): local i=0; while (i < 3) { i = i + 1; } return i;
		exactCode := []uint32{
			// 0..20: Branch(x) -> if (x == 1) out = 10; else out = 20; return out;
			cobOpAllocLocal,   // 0 (local 1: out)
			cobOpPushLocal, 0, // 1, 2
			cobOpPushConst, 1, // 3, 4
			cobOpEqual,           // 5
			cobOpJumpIfFalse, 14, // 6, 7 -> else at 14
			cobOpPushConst, 10, // 8, 9
			cobOpPopLocal, 1, // 10, 11
			cobOpJump, 18, // 12, 13 -> join at 18
			cobOpPushConst, 20, // 14, 15
			cobOpPopLocal, 1, // 16, 17
			cobOpPushLocal, 1, // 18, 19
			cobOpReturn, // 20
			// 21..44: Loop() -> i = 0; while (i < 3) { i = i + 1; } return i;
			cobOpAllocLocal,   // 21
			cobOpPushConst, 0, // 22, 23
			cobOpPopLocal, 0, // 24, 25
			cobOpPushLocal, 0, // 26, 27 (loop head)
			cobOpPushConst, 3, // 28, 29
			cobOpLessThan,        // 30
			cobOpJumpIfFalse, 42, // 31, 32 -> exit at 42
			cobOpPushLocal, 0, // 33, 34
			cobOpPushConst, 1, // 35, 36
			cobOpAdd,         // 37
			cobOpPopLocal, 0, // 38, 39
			cobOpJump, 26, // 40, 41
			cobOpPushLocal, 0, // 42, 43
			cobOpReturn, // 44
		}
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Branch", "Loop"},
			ScriptIndexes: []uint32{0, 21},
			Pieces:        []string{"base"},
			Code:          exactCode,
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		if !strings.Contains(src, "if") || !strings.Contains(src, "while") {
			t.Fatalf("expected structured if and while in decompiled BOS:\n%s", src)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/ctrl.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, recompiled, "Branch", 1); got != 10 {
			t.Fatalf("Branch(1) = %d, want 10", got)
		}
		if got := runScriptAndCaptureReturn(t, recompiled, "Branch", 2); got != 20 {
			t.Fatalf("Branch(2) = %d, want 20", got)
		}
		if got := runScriptAndCaptureReturn(t, recompiled, "Loop"); got != 3 {
			t.Fatalf("Loop() = %d, want 3", got)
		}
	})

	t.Run("explode_symbolic_flags", func(t *testing.T) {
		const flags = 0x01 | 0x02 | 0x08 | 0x10 | 0x100 // SHATTER | EXPLODE_ON_HIT | SMOKE | FIRE | BITMAP1
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Killed"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"turret"},
			Code: []uint32{
				cobOpPushConst, flags,
				cobOpExplode, 0,
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		for _, tok := range []string{"explode", "turret", "SHATTER", "EXPLODE_ON_HIT", "SMOKE", "FIRE", "BITMAP1"} {
			if !strings.Contains(src, tok) {
				t.Fatalf("decompiled explode missing %q:\n%s", tok, src)
			}
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/explode.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		reDecompiled, err := bos.Decompile(recompiled)
		if err != nil {
			t.Fatalf("bos.Decompile(recompiled): %v", err)
		}
		if reDecompiled != src {
			t.Fatalf("explode decompile round-trip mismatch:\ngot:\n%s\nwant:\n%s", reDecompiled, src)
		}
		runExplode := func(p *cob.Program) ([]cob.ShatterExplosion, []cob.BitmapExplosion) {
			vm := cob.NewVM(p)
			sim := rng.NewSimulation(1)
			vm.SetSimulationRNG(&sim)
			sink := &testExplosionSink{}
			vm.SetExplosionSink(sink)
			if !vm.StartByName("Killed", []int32{0, 0}) {
				t.Fatal("StartByName(Killed) failed")
			}
			vm.Drain(1)
			return sink.shatter, sink.bitmaps
		}
		origShatter, origBitmaps := runExplode(prog)
		gotShatter, gotBitmaps := runExplode(recompiled)
		if !slices.Equal(gotShatter, origShatter) || !slices.Equal(gotBitmaps, origBitmaps) {
			t.Fatalf("explode VM semantics mismatch: shatter %+v vs %+v, bitmaps %+v vs %+v",
				gotShatter, origShatter, gotBitmaps, origBitmaps)
		}
		if len(gotShatter) != 1 || gotShatter[0].Flags != cob.ExplosionFire|cob.ExplosionSmoke|cob.ExplosionShatter|cob.ExplosionShatterOnHit ||
			len(gotBitmaps) != 1 || gotBitmaps[0].Kind != cob.BitmapExplosionPrimary {
			t.Fatalf("unexpected explode events: shatter=%+v bitmaps=%+v", gotShatter, gotBitmaps)
		}
	})

	t.Run("lossless_exact_degree_and_distance_constants", func(t *testing.T) {
		// 90 deg under 65536/360 = 16384; 1.0 dist under 163840 = 163840.
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Create"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"base"},
			Code: []uint32{
				cobOpPushConst, 16384, // speed
				cobOpPushConst, 16384, // target 90 deg
				cobOpTurn, 0, 1, // turn base to y-axis
				cobOpPushConst, 163840, // speed
				cobOpPushConst, 163840, // target [1]
				cobOpMove, 0, 1, // move base along y-axis
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		if !strings.Contains(src, "<90>") {
			t.Fatalf("expected <90> in decompiled BOS:\n%s", src)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/units.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if !slices.Equal(recompiled.Code, prog.Code) {
			t.Fatalf("round-trip Code mismatch: got %v want %v", recompiled.Code, prog.Code)
		}
	})

	t.Run("cob_encode_canonical_round_trip", func(t *testing.T) {
		raw := buildCOBBytes(cobBuildSpec{
			Statics:       1,
			Scripts:       []string{"Create", "Activate"},
			ScriptIndexes: []uint32{0, 3},
			Pieces:        []string{"base", "wing"},
			Code: []uint32{
				cobOpPushConst, 0, cobOpReturn,
				cobOpPushConst, 1, cobOpPopStatic, 0, cobOpPushConst, 0, cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		encoded, err := cob.Encode(prog)
		if err != nil {
			t.Fatalf("cob.Encode: %v", err)
		}
		if binary.LittleEndian.Uint32(encoded[0x14:]) != 0 {
			t.Fatalf("TrailingRecordCount = %d, want 0", binary.LittleEndian.Uint32(encoded[0x14:]))
		}
		reloaded, err := cob.Load(encoded)
		if err != nil {
			t.Fatalf("cob.Load(encoded): %v", err)
		}
		if reloaded.SourceChecksum != cob.ContentChecksum(encoded) {
			t.Fatalf("SourceChecksum mismatch: %#x vs %#x", reloaded.SourceChecksum, cob.ContentChecksum(encoded))
		}
		if !slices.Equal(reloaded.Code, prog.Code) || !slices.Equal(reloaded.Pieces, prog.Pieces) || !slices.Equal(reloaded.ScriptsByID, prog.ScriptsByID) {
			t.Fatal("cob.Encode round-trip altered program fields")
		}
	})
}

func TestCobBosF5Decompiler_Tier2_Boundary(t *testing.T) {
	t.Run("off_grid_angle_preserves_raw_integer_with_comment", func(t *testing.T) {
		// Historical Scriptor emitted 50 * 182 = 9100 instead of trunc(50 * 65536 / 360) = 9102.
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Create"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"base"},
			Code: []uint32{
				cobOpPushConst, 16384,
				cobOpPushConst, 9100,
				cobOpTurn, 0, 1,
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		hasInlineComment := false
		for _, line := range strings.Split(src, "\n") {
			if strings.Contains(line, "9100") && strings.Contains(line, "/*") && strings.Contains(line, "*/") {
				hasInlineComment = true
				break
			}
		}
		if !hasInlineComment {
			t.Fatalf("expected raw 9100 with inline /* ... */ comment in BOS:\n%s", src)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/offgrid.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if !slices.Equal(recompiled.Code, prog.Code) {
			t.Fatalf("off-grid constant drifted: got %v want %v", recompiled.Code, prog.Code)
		}
	})

	t.Run("irreducible_jump_falls_back_to_goto_label", func(t *testing.T) {
		// Genuine irreducible CFG: a loop {EntryA(4), EntryB(11), LoopTest(18)}
		// with two distinct entry points from Start(0):
		//   x == 0 -> jumps directly to EntryB(11)
		//   x != 0 -> falls through to EntryA(4)
		// EntryA adds 10; EntryB subtracts 3; LoopTest jumps back to EntryA(4) while x < 20.
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Irreducible"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"base"},
			Code: []uint32{
				// 0..3: Start
				cobOpPushLocal, 0, // 0, 1
				cobOpJumpIfFalse, 11, // 2, 3 -> EntryB when x == 0
				// 4..10: EntryA: x = x + 10
				cobOpPushLocal, 0, // 4, 5
				cobOpPushConst, 10, // 6, 7
				cobOpAdd,         // 8
				cobOpPopLocal, 0, // 9, 10
				// 11..17: EntryB: x = x - 3
				cobOpPushLocal, 0, // 11, 12
				cobOpPushConst, 3, // 13, 14
				cobOpSub,         // 15
				cobOpPopLocal, 0, // 16, 17
				// 18..26: LoopTest: if (x < 20) goto EntryA(4)
				cobOpPushLocal, 0, // 18, 19
				cobOpPushConst, 20, // 20, 21
				cobOpLessThan,        // 22
				cobOpJumpIfFalse, 27, // 23, 24 -> Exit at 27
				cobOpJump, 4, // 25, 26 -> back-edge to EntryA
				// 27..29: Exit: return x
				cobOpPushLocal, 0, // 27, 28
				cobOpReturn, // 29
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Irreducible", 0); got != 25 {
			t.Fatalf("original Irreducible(0) = %d, want 25", got)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Irreducible", 15); got != 22 {
			t.Fatalf("original Irreducible(15) = %d, want 22", got)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		if !strings.Contains(src, "goto ") || !strings.Contains(src, ":") {
			t.Fatalf("expected goto/label fallback for irreducible multi-entry loop:\n%s", src)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/irred.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, recompiled, "Irreducible", 0); got != 25 {
			t.Fatalf("recompiled Irreducible(0) = %d, want 25", got)
		}
		if got := runScriptAndCaptureReturn(t, recompiled, "Irreducible", 15); got != 22 {
			t.Fatalf("recompiled Irreducible(15) = %d, want 22", got)
		}
	})

	t.Run("zero_pieces_and_empty_static_count", func(t *testing.T) {
		raw := buildCOBBytes(cobBuildSpec{
			Statics:       0,
			Scripts:       []string{"Create"},
			ScriptIndexes: []uint32{0},
			Pieces:        nil,
			Code:          []uint32{cobOpPushConst, 0, cobOpReturn},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/nopiece.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if len(recompiled.Pieces) != 0 || recompiled.Statics != 0 {
			t.Fatalf("pieces=%v statics=%d", recompiled.Pieces, recompiled.Statics)
		}
	})

	t.Run("negative_angle_and_distance_round_trip", func(t *testing.T) {
		negAng := int32(-16384)
		negDist := int32(-163840)
		raw := buildCOBBytes(cobBuildSpec{
			Scripts:       []string{"Create"},
			ScriptIndexes: []uint32{0},
			Pieces:        []string{"base"},
			Code: []uint32{
				cobOpPushConst, 16384,
				cobOpPushConst, uint32(negAng),
				cobOpTurn, 0, 0,
				cobOpPushConst, 163840,
				cobOpPushConst, uint32(negDist),
				cobOpMove, 0, 0,
				cobOpPushConst, 0,
				cobOpReturn,
			},
		})
		prog, err := cob.Load(raw)
		if err != nil {
			t.Fatalf("cob.Load: %v", err)
		}
		src, err := bos.Decompile(prog)
		if err != nil {
			t.Fatalf("bos.Decompile: %v", err)
		}
		recompiled, _, err := bos.Compile([]byte(src), "scripts/neg.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if !slices.Equal(recompiled.Code, prog.Code) {
			t.Fatalf("negative round-trip mismatch: got %v want %v", recompiled.Code, prog.Code)
		}
	})

	t.Run("nil_program_rejected_cleanly", func(t *testing.T) {
		if _, err := bos.Decompile(nil); err == nil {
			t.Fatal("expected error decompiling nil *cob.Program")
		}
	})
}

func TestCobBosF6Compiler_Tier1(t *testing.T) {
	t.Run("preprocessor_define_ifdef_ifndef", func(t *testing.T) {
		src := `
#define USE_FAST
#define TURN_ANGLE <90>
piece base, turret;
Create()
{
#ifdef USE_FAST
	turn turret to y-axis TURN_ANGLE speed <180>;
#endif
#ifndef MISSING_FLAG
	return (11);
#else
	return (99);
#endif
}
`
		prog, _, err := bos.Compile([]byte(src), "scripts/pp.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Create"); got != 11 {
			t.Fatalf("Create() = %d, want 11", got)
		}
	})

	t.Run("preprocessor_include_via_vfs", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"scripts/headers/common.h": []byte("#define ANSWER 42\n"),
			},
		}})
		src := `
#include "scripts/headers/common.h"
piece base;
Query()
{
	return (ANSWER);
}
`
		prog, _, err := bos.Compile([]byte(src), "scripts/inc.bos", fs)
		if err != nil {
			t.Fatalf("bos.Compile with include: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Query"); got != 42 {
			t.Fatalf("Query() = %d, want 42", got)
		}
	})

	t.Run("virtual_sfxtype_and_exptype_fallbacks", func(t *testing.T) {
		src := `
#include "sfxtype.h"
#include "exptype.h"
piece base;
Killed(severity, corpsetype)
{
	explode base type BITMAPONLY | BITMAP1;
	return (0);
}
`
		prog, _, err := bos.Compile([]byte(src), "scripts/virtual_hdr.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile virtual headers: %v", err)
		}
		if len(prog.Code) == 0 {
			t.Fatal("compiled empty code")
		}
	})

	t.Run("canonical_cob_v4_header_and_checksum", func(t *testing.T) {
		src := `
piece base, turret;
static-var state;
Create()
{
	state = 5;
	return (state);
}
`
		prog, rawBytes, err := bos.Compile([]byte(src), "scripts/canon.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if len(rawBytes) < 44 || binary.LittleEndian.Uint32(rawBytes[0x00:]) != 4 || binary.LittleEndian.Uint32(rawBytes[0x14:]) != 0 {
			t.Fatalf("unexpected COB v4 header bytes")
		}
		wantSum := cob.ContentChecksum(rawBytes)
		if prog.SourceChecksum != wantSum {
			t.Fatalf("SourceChecksum = %#x, want %#x", prog.SourceChecksum, wantSum)
		}
		reloaded, err := cob.Load(rawBytes)
		if err != nil {
			t.Fatalf("cob.Load(rawBytes): %v", err)
		}
		if reloaded.SourceChecksum != wantSum || !slices.Equal(reloaded.Code, prog.Code) {
			t.Fatal("reloaded COB did not match bos.Compile output")
		}
	})

	t.Run("arithmetic_relational_and_engine_ports_vm_execution", func(t *testing.T) {
		src := `
#include "exptype.h"
piece base, turret;
Create()
{
	var a, b;
	a = 10;
	b = 25;
	if (a < b) {
		set ACTIVATION to 1;
	}
	return (a + b);
}
`
		prog, _, err := bos.Compile([]byte(src), "scripts/arith.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Create"); got != 35 {
			t.Fatalf("Create() = %d, want 35", got)
		}
	})

	t.Run("deterministic_compilation_across_runs", func(t *testing.T) {
		src := []byte("piece base, gun;\nCreate() { turn gun to y-axis <45> speed <90>; return (0); }\n")
		firstProg, firstBytes, err := bos.Compile(src, "scripts/det.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		for i := 0; i < 10; i++ {
			p, b, err := bos.Compile(src, "scripts/det.bos", nil)
			if err != nil {
				t.Fatalf("bos.Compile(%d): %v", i, err)
			}
			if !bytes.Equal(b, firstBytes) || p.SourceChecksum != firstProg.SourceChecksum {
				t.Fatalf("non-deterministic BOS compile at iteration %d", i)
			}
		}
	})
}

func TestCobBosF6Compiler_Tier2_Boundary(t *testing.T) {
	t.Run("vfs_include_overrides_virtual_header", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"scripts/exptype.h": []byte("#define CUSTOM_FROM_VFS 77\n"),
			},
		}})
		src := `
#include "scripts/exptype.h"
piece base;
Create() { return (CUSTOM_FROM_VFS); }
`
		prog, _, err := bos.Compile([]byte(src), "scripts/override_hdr.bos", fs)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Create"); got != 77 {
			t.Fatalf("Create() = %d, want 77", got)
		}
	})

	t.Run("missing_include_reports_structured_diagnostic", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 10, Files: map[string][]byte{}}})
		_, _, err := bos.Compile([]byte(`#include "scripts/missing.h"`+"\n"), "scripts/badinc.bos", fs)
		if err == nil {
			t.Fatal("expected error on missing include")
		}
		if !strings.Contains(err.Error(), "scripts/missing.h") {
			t.Fatalf("diagnostic missing include path: %v", err)
		}
	})

	t.Run("syntax_error_reports_path_line_column", func(t *testing.T) {
		src := "piece base;\nCreate() {\n\tturn base to ;\n}\n"
		_, _, err := bos.Compile([]byte(src), "scripts/syntax_err.bos", nil)
		if err == nil {
			t.Fatal("expected syntax error")
		}
		msg := err.Error()
		if !strings.Contains(msg, "scripts/syntax_err.bos") || !strings.Contains(msg, "3") {
			t.Fatalf("syntax diagnostic missing path/line: %s", msg)
		}
	})

	t.Run("include_cycle_rejected", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"scripts/a.h": []byte("#include \"scripts/b.h\"\n"),
				"scripts/b.h": []byte("#include \"scripts/a.h\"\n"),
			},
		}})
		_, _, err := bos.Compile([]byte("#include \"scripts/a.h\"\npiece base;\nCreate() { return (0); }\n"), "scripts/cyc.bos", fs)
		if err == nil {
			t.Fatal("expected include cycle error")
		}
	})

	t.Run("deg_and_dist_scaling_truncation", func(t *testing.T) {
		// 45 deg -> trunc(45 * 65536 / 360) = 8192; [2.5] -> trunc(2.5 * 163840) = 409600
		src := `
piece base;
Create()
{
	turn base to y-axis <45> speed <180>;
	move base to y-axis [2.5] speed [1.0];
	return (0);
}
`
		prog, _, err := bos.Compile([]byte(src), "scripts/scale.bos", nil)
		if err != nil {
			t.Fatalf("bos.Compile: %v", err)
		}
		foundDeg := slices.Contains(prog.Code, 8192)
		foundDist := slices.Contains(prog.Code, 409600)
		if !foundDeg || !foundDist {
			t.Fatalf("expected scaled constants 8192 and 409600 in Code: %v", prog.Code)
		}
	})
}

func compileBOSHelper(t *testing.T, src, path string, fs vfs.FSOps) []byte {
	t.Helper()
	_, raw, err := bos.Compile([]byte(src), path, fs)
	if err != nil {
		t.Fatalf("bos.Compile(%s): %v", path, err)
	}
	return raw
}

func legacyWithCustomArmflashScripts(t *testing.T, extraHPIs []hpiMountSpec, dirs []dirMountSpec, baseOverride map[string][]byte) *vfs.FS {
	t.Helper()
	baseFiles := buildMinimalLegacyCatalogMap(t)
	delete(baseFiles, "scripts/armflash.cob")
	for k, v := range baseOverride {
		baseFiles[k] = v
	}
	hpis := append([]hpiMountSpec{{
		Name:     "base.hpi",
		Priority: 10,
		Files:    archiveFilesFromMap(baseFiles),
	}}, extraHPIs...)
	return mountOverlayVFS(t, hpis, dirs)
}

func TestCobBosF7ScriptPrecedence_Tier1(t *testing.T) {
	cobWinBytes := compileBOSHelper(t, "piece base, turret;\nCreate() { return (101); }\n", "scripts/armflash.bos", nil)
	bosSource := []byte("piece base, turret;\nCreate() { return (202); }\n")

	t.Run("armflash_hpi_cob_beats_sibling_bos", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, nil, map[string][]byte{
			"scripts/armflash.cob": cobWinBytes,
			"scripts/armflash.bos": bosSource,
		})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u == nil || u.Script == nil {
			t.Fatal("missing armflash script")
		}
		if u.ScriptProvenance.LogicalPath != "scripts/armflash.cob" {
			t.Fatalf("HPI armflash resolved %q, want scripts/armflash.cob", u.ScriptProvenance.LogicalPath)
		}
		if got := runScriptAndCaptureReturn(t, u.Script, "Create"); got != 101 {
			t.Fatalf("Create() = %d, want 101 from .cob", got)
		}
	})

	t.Run("directory_bos_beats_sibling_cob", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 30,
			Files: map[string][]byte{
				"scripts/armflash.cob": cobWinBytes,
				"scripts/armflash.bos": bosSource,
			},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u.ScriptProvenance.LogicalPath != "scripts/armflash.bos" {
			t.Fatalf("dir armflash resolved %q, want scripts/armflash.bos", u.ScriptProvenance.LogicalPath)
		}
		if got := runScriptAndCaptureReturn(t, u.Script, "Create"); got != 202 {
			t.Fatalf("Create() = %d, want 202 from .bos", got)
		}
	})

	t.Run("higher_priority_directory_bos_beats_base_hpi_cob", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"scripts/armflash.bos": bosSource,
			},
		}}, map[string][]byte{
			"scripts/armflash.cob": cobWinBytes,
		})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u.ScriptProvenance.LogicalPath != "scripts/armflash.bos" {
			t.Fatalf("resolved %q, want scripts/armflash.bos", u.ScriptProvenance.LogicalPath)
		}
		if got := runScriptAndCaptureReturn(t, u.Script, "Create"); got != 202 {
			t.Fatalf("Create() = %d, want 202", got)
		}
	})

	t.Run("higher_priority_hpi_cob_beats_lower_directory_bos", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, []hpiMountSpec{{
			Name:     "patch.hpi",
			Priority: 60,
			Files: []vfs.ArchiveFile{
				{Path: "scripts/armflash.cob", Data: cobWinBytes},
			},
		}}, []dirMountSpec{{
			Priority: 20,
			Files: map[string][]byte{
				"scripts/armflash.bos": bosSource,
			},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u.ScriptProvenance.LogicalPath != "scripts/armflash.cob" {
			t.Fatalf("resolved %q, want scripts/armflash.cob", u.ScriptProvenance.LogicalPath)
		}
		if got := runScriptAndCaptureReturn(t, u.Script, "Create"); got != 101 {
			t.Fatalf("Create() = %d, want 101", got)
		}
	})

	t.Run("higher_priority_hpi_bos_only_beats_lower_hpi_cob", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, []hpiMountSpec{{
			Name:     "bos_patch.hpi",
			Priority: 50,
			Files: []vfs.ArchiveFile{
				{Path: "scripts/armflash.bos", Data: bosSource},
			},
		}}, nil, map[string][]byte{
			"scripts/armflash.cob": cobWinBytes,
		})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u.ScriptProvenance.LogicalPath != "scripts/armflash.bos" {
			t.Fatalf("resolved %q, want scripts/armflash.bos", u.ScriptProvenance.LogicalPath)
		}
		if got := runScriptAndCaptureReturn(t, u.Script, "Create"); got != 202 {
			t.Fatalf("Create() = %d, want 202", got)
		}
	})

	t.Run("catalog_compile_populates_unit_script_from_bos", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 30,
			Files:    map[string][]byte{"scripts/armflash.bos": bosSource},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		u := cat.Units["armflash"]
		if u == nil || u.Script == nil || len(u.Script.Pieces) != 2 || u.Script.SourceChecksum == 0 {
			t.Fatalf("unexpected compiled BOS unit script: %+v", u)
		}
	})
}

func TestCobBosF7ScriptPrecedence_Tier2_Boundary(t *testing.T) {
	cobWinBytes := compileBOSHelper(t, "piece base, turret;\nCreate() { return (101); }\n", "scripts/armflash.bos", nil)
	bosSource := []byte("piece base, turret;\nCreate() { return (202); }\n")

	t.Run("case_insensitive_bos_and_cob_paths", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 30,
			Files:    map[string][]byte{"SCRIPTS/ArmFlash.BOS": bosSource},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, cat.Units["armflash"].Script, "Create"); got != 202 {
			t.Fatalf("Create() = %d, want 202", got)
		}
	})

	t.Run("broken_bos_in_directory_warns_without_inventing_program", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 30,
			Files:    map[string][]byte{"scripts/armflash.bos": []byte("broken bos syntax $$$")},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["armflash"].Script != nil {
			t.Fatal("broken BOS should not produce a compiled Program")
		}
		if cat.Units["armcom"].Script == nil {
			t.Fatal("sibling unit armcom lost its script")
		}
		if len(cat.Warnings) == 0 {
			t.Fatal("expected warning for broken BOS script")
		}
	})

	t.Run("missing_script_logs_warning_and_keeps_other_units", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, nil, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["armflash"].Script != nil || cat.Units["armcom"].Script == nil {
			t.Fatalf("unexpected scripts: armflash=%v armcom=%v", cat.Units["armflash"].Script, cat.Units["armcom"].Script)
		}
		if len(cat.Warnings) == 0 {
			t.Fatal("expected missing script warning")
		}
	})

	t.Run("load_unit_script_respects_bos_directory_precedence", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 50,
			Files:    map[string][]byte{"scripts/armflash.bos": bosSource},
		}}, map[string][]byte{"scripts/armflash.cob": cobWinBytes})
		prog, prov, _, found, err := content.LoadUnitScript(fs, "armflash")
		if err != nil || !found || prog == nil {
			t.Fatalf("content.LoadUnitScript = %v, found=%v, err=%v", prog, found, err)
		}
		if prov.ProviderType != "directory" || prov.LogicalPath != "scripts/armflash.bos" {
			t.Fatalf("unexpected provenance for directory .bos winner: %+v", prov)
		}
		if got := runScriptAndCaptureReturn(t, prog, "Create"); got != 202 {
			t.Fatalf("Create() = %d, want 202", got)
		}
		// cob.LoadFromFS loads binary .cob scripts directly.
		cobProg, cobFound, err := cob.LoadFromFS(fs, "armflash")
		if err != nil || !cobFound || cobProg == nil {
			t.Fatalf("cob.LoadFromFS = %v, found=%v, err=%v", cobProg, cobFound, err)
		}
		if got := runScriptAndCaptureReturn(t, cobProg, "Create"); got != 101 {
			t.Fatalf("cob.LoadFromFS Create() = %d, want 101", got)
		}
	})

	t.Run("bos_with_include_resolved_during_catalog_compile", func(t *testing.T) {
		fs := legacyWithCustomArmflashScripts(t, nil, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"scripts/headers/shared.h": []byte("#define FLASH_RET 303\n"),
				"scripts/armflash.bos":     []byte("#include \"scripts/headers/shared.h\"\npiece base, turret;\nCreate() { return (FLASH_RET); }\n"),
			},
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, cat.Units["armflash"].Script, "Create"); got != 303 {
			t.Fatalf("Create() = %d, want 303", got)
		}
	})
}
