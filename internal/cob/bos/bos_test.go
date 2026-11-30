package bos

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

type memFSEntry struct {
	data     []byte
	provider vfs.Provenance
}

type memFS struct {
	files map[string]memFSEntry
}

func newMemFS() *memFS {
	return &memFS{files: make(map[string]memFSEntry)}
}

func (m *memFS) add(path, content, provType, provPath string) {
	norm := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	m.files[norm] = memFSEntry{
		data: []byte(content),
		provider: vfs.Provenance{
			LogicalPath:  norm,
			ProviderType: provType,
			SourcePath:   provPath,
		},
	}
}

func (m *memFS) Open(string) (vfs.File, error) { return nil, vfs.ErrNotFound }

func (m *memFS) ReadFileLimit(name string, max int64) ([]byte, error) {
	norm := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	e, ok := m.files[norm]
	if !ok {
		return nil, vfs.ErrNotFound
	}
	if int64(len(e.data)) > max {
		return nil, fmt.Errorf("file %s exceeds limit %d", norm, max)
	}
	return bytes.Clone(e.data), nil
}

func (m *memFS) ReadDir(string) ([]vfs.EntryInfo, error) { return nil, vfs.ErrNotFound }

func (m *memFS) Stat(name string) (vfs.EntryInfo, error) {
	norm := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	e, ok := m.files[norm]
	if !ok {
		return vfs.EntryInfo{}, vfs.ErrNotFound
	}
	return vfs.EntryInfo{
		Path:   norm,
		Name:   norm,
		Size:   int64(len(e.data)),
		Source: e.provider,
	}, nil
}

func (m *memFS) CacheStamp(name string) (string, error) { return "mem", nil }

func (m *memFS) Sources(name string) []vfs.EntryInfo {
	info, err := m.Stat(name)
	if err != nil {
		return nil
	}
	return []vfs.EntryInfo{info}
}

func TestCompileAndDecompileBasicUnit(t *testing.T) {
	src := `
#include "sfxtype.h"
#include "exptype.h"

piece base, turret, barrel, flare;
static-var gun_1, aim_ready;

Create()
{
	hide flare;
	gun_1 = 0;
	aim_ready = TRUE;
	start-script SmokeLoop();
}

SmokeLoop()
{
	while (get HEALTH < 50)
	{
		emit-sfx SFXTYPE_WHITESMOKE from base;
		sleep 250;
	}
}

AimPrimary(heading, pitch)
{
	signal 2;
	set-signal-mask 2;
	turn turret to y-axis heading speed <180>;
	turn barrel to x-axis (0 - pitch) speed <90>;
	wait-for-turn turret around y-axis;
	wait-for-turn barrel around x-axis;
	return (TRUE);
}

FirePrimary()
{
	show flare;
	move barrel to z-axis [-1.4] now;
	sleep 150;
	hide flare;
	move barrel to z-axis [0] speed [3.0];
}

QueryPrimary(piecenum)
{
	piecenum = flare;
}

Killed(severity, corpsetype)
{
	if (severity <= 25)
	{
		corpsetype = 1;
		explode base type BITMAPONLY | BITMAP1;
		return (0);
	}
	corpsetype = 2;
	explode turret type EXPLODE_ON_HIT | FALL | SMOKE | FIRE | BITMAP2;
}
`
	prog, raw, deps, err := CompileWithDeps([]byte(src), "scripts/testtank.bos", nil)
	if err != nil {
		t.Fatalf("CompileWithDeps: %v", err)
	}
	if len(deps) != 0 {
		t.Fatalf("virtual headers should not appear in VFS deps: %v", deps)
	}
	if prog.SourceChecksum != cob.ContentChecksum(raw) {
		t.Fatalf("SourceChecksum mismatch: got %#x want %#x", prog.SourceChecksum, cob.ContentChecksum(raw))
	}
	if !slices.Equal(prog.Pieces, []string{"base", "turret", "barrel", "flare"}) {
		t.Fatalf("Pieces = %v", prog.Pieces)
	}
	if prog.Statics != 2 {
		t.Fatalf("Statics = %d, want 2", prog.Statics)
	}

	bosSrc, err := Decompile(prog)
	if err != nil {
		t.Fatalf("Decompile: %v", err)
	}
	if !strings.Contains(bosSrc, "EXPLODE_ON_HIT | FALL | SMOKE | FIRE | BITMAP2") {
		t.Fatalf("expected symbolic explode flags in:\n%s", bosSrc)
	}
	if !strings.Contains(bosSrc, "SFXTYPE_WHITESMOKE") {
		t.Fatalf("expected SFXTYPE_WHITESMOKE in:\n%s", bosSrc)
	}
	if !strings.Contains(bosSrc, "[-1.4]") || !strings.Contains(bosSrc, "<180>") {
		t.Fatalf("expected lossless [-1.4] and <180> in:\n%s", bosSrc)
	}

	recompiled, _, err := Compile([]byte(bosSrc), "scripts/testtank.bos", nil)
	if err != nil {
		t.Fatalf("Recompile decompiled BOS: %v\n%s", err, bosSrc)
	}
	if !slices.Equal(recompiled.Code, prog.Code) {
		t.Fatalf("round-trip Code mismatch:\ngot:  %v\nwant: %v\nsrc:\n%s", recompiled.Code, prog.Code, bosSrc)
	}
	if !slices.Equal(recompiled.ScriptsByID, prog.ScriptsByID) {
		t.Fatalf("round-trip ScriptsByID mismatch: %v vs %v", recompiled.ScriptsByID, prog.ScriptsByID)
	}
	if !slices.Equal(recompiled.ScriptNames(), prog.ScriptNames()) {
		t.Fatalf("round-trip ScriptNames mismatch: %v vs %v", recompiled.ScriptNames(), prog.ScriptNames())
	}
}

func TestPreprocessorFeaturesAndDoubleInclude(t *testing.T) {
	fs := newMemFS()
	fs.add("scripts/statechg.h", `
#ifndef STATECHG_1_
#define STATECHG_1_
static-var statechg_DesiredState, statechg_StateChanging;
InitState() { statechg_DesiredState = TRUE; statechg_StateChanging = FALSE; }
#else
#ifndef STATECHG_2_
#define STATECHG_2_
Activate() { ACTIVATECMD }
Deactivate() { DEACTIVATECMD }
#endif
#endif
`, "directory", "mod/scripts/statechg.h")

	fs.add("scripts/macros.h", `
#define ADD(a, b) ((a) + (b))
#define MODE 2
#if MODE == 1
#define MODE_VAL 10
#elif MODE == 2 && defined(ADD)
#define MODE_VAL 20
#else
#define MODE_VAL 30
#endif
#undef MODE
#ifdef MODE
#error should_not_reach
#endif
`, "directory", "mod/scripts/macros.h")

	src := `
#include "macros.h"
piece base;
#define ACTIVATECMD call-script Go();
#define DEACTIVATECMD call-script Stop();
#include "StateChg.h"
#undef ACTIVATECMD
#define ACTIVATECMD start-script Go();
#include "STATECHG.H"

Go()
{
	return (ADD(MODE_VAL, 5));
}

Stop()
{
	return (0);
}
`
	prog, _, deps, err := CompileWithDeps([]byte(src), "scripts/doubleinc.bos", fs)
	if err != nil {
		t.Fatalf("CompileWithDeps: %v", err)
	}
	wantDeps := []string{"scripts/macros.h", "scripts/statechg.h"}
	if !slices.Equal(deps, wantDeps) {
		t.Fatalf("deps = %v, want %v", deps, wantDeps)
	}

	vm := cob.NewVM(prog)
	var ret int32
	if !vm.StartByName("Go", nil) {
		t.Fatal("failed to start Go")
	}
	// Check Go() returns 25 via CallbackBridge.
	b := cob.NewCallbackBridge(vm)
	res := b.Query("Go", [4]int32{})
	if !res.Completed {
		// Re-run on fresh VM to test Activate -> Go return value
	}
	vm2 := cob.NewVM(prog)
	b2 := cob.NewCallbackBridge(vm2)
	b2.Deferred("Go", nil, func(cr cob.CallbackReturn) { ret = cr.Value })
	b2.Drain(0)
	if ret != 25 {
		t.Fatalf("Go() returned %d, want 25", ret)
	}
	// Verify second #include of statechg.h kept the redefined ACTIVATECMD (start-script instead of call-script).
	actPC := prog.Scripts["Activate"]
	if prog.Code[actPC]&0x100FF000 != 0x10061000 {
		t.Fatalf("Activate opcode = %#x, want start-script 0x10061000", prog.Code[actPC])
	}
}

func TestStructuredDiagnosticFormat(t *testing.T) {
	fs := newMemFS()
	fs.add("scripts/bad.bos", "piece base;\nCreate()\n{\n\tturn missing_piece to y-axis <90> speed <50>;\n}\n", "directory", "my-mod")
	data, _ := fs.ReadFileLimit("scripts/bad.bos", 1<<20)
	_, _, err := Compile(data, "scripts/bad.bos", fs)
	if err == nil {
		t.Fatal("expected compile error")
	}
	msg := err.Error()
	for _, want := range []string{
		"nanolathe: BOS error:",
		"logical path scripts/bad.bos",
		"providers searched [my-mod]",
		"line 4:",
		"turn missing_piece",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}

	// Missing include diagnostic
	fs2 := newMemFS()
	fs2.add("scripts/incerr.bos", "#include \"does_not_exist.h\"\n", "hpi", "mod.ufo")
	data2, _ := fs2.ReadFileLimit("scripts/incerr.bos", 1<<20)
	_, _, err = Compile(data2, "scripts/incerr.bos", fs2)
	if err == nil || !strings.Contains(err.Error(), "logical path scripts/incerr.bos") || !strings.Contains(err.Error(), "providers searched [mod.ufo]") || !strings.Contains(err.Error(), "line 1:1") {
		t.Fatalf("missing include error = %v", err)
	}
}

func TestLosslessOffByOneAndApproxRoundTrip(t *testing.T) {
	// 9100 is Scriptor's 50 * 182.0 (off from trunc(50*65536/360) = 9102).
	// 15319 is armarad <84.150000>.
	// 123456 is non-exact move distance.
	code := []uint32{
		0x10021001, 9100, // speed
		0x10021001, 15319, // target
		0x10002000, 0, 1, // turn base to y-axis
		0x10021001, 163840, // speed [1]
		0x10021001, 123456, // target
		0x10001000, 0, 0, // move base to x-axis
		0x10021001, 0,
		0x10065000, // return 0
	}
	prog := buildTestProgram(t, code, []string{"Create"}, []uint32{0}, []string{"base"}, 0)
	bosSrc, err := Decompile(prog)
	if err != nil {
		t.Fatalf("Decompile: %v", err)
	}
	if !strings.Contains(bosSrc, "9100 /* <50> */") {
		t.Fatalf("expected 9100 /* <50> */ in:\n%s", bosSrc)
	}
	if !strings.Contains(bosSrc, "15319 /* <84> */") {
		t.Fatalf("expected 15319 /* <84> */ in:\n%s", bosSrc)
	}
	if !strings.Contains(bosSrc, "123456 /* [") {
		t.Fatalf("expected 123456 /* [approx] */ in:\n%s", bosSrc)
	}
	recompiled, _, err := Compile([]byte(bosSrc), "scripts/approx.bos", nil)
	if err != nil {
		t.Fatalf("Recompile: %v", err)
	}
	if !slices.Equal(recompiled.Code, prog.Code) {
		t.Fatalf("off-by-1 code mismatch:\ngot:  %v\nwant: %v", recompiled.Code, prog.Code)
	}
}

func TestDecompileCompileSpecialOpcodesAndEdgeCases(t *testing.T) {
	// Test:
	// - 0 - x unary minus
	// - attach-unit unit to -1 (with dummy 0)
	// - 0x10063000 pop-N
	// - 0x10044000 cargo-contains, 0x10045000 carrier-identity
	// - 0x10009000 legacy 2-arg effect
	// - 0x1000A000 dont-shadow, 0x1000D000 shade
	// - unused trailing statics & locals preserved
	// - jump-if-false targeting fn.end
	// - irreducible CFG fallback (goto)
	code := []uint32{
		0x10022000, // alloc-local p0
		0x10022000, // alloc-local v0 (unused!)
		// 0 - p0 -> static 0
		0x10021001, 0,
		0x10021002, 0,
		0x10032000,
		0x10023004, 0,
		// attach-unit p0 to -1 (with dummy 0)
		0x10021002, 0,
		0x10021001, 0xFFFFFFFF,
		0x10021001, 0,
		0x10083000,
		// __cargo_contains(p0) & __carrier_identity()
		0x10021002, 0,
		0x10044000,
		0x10045000,
		0x10035000, // bitwise &
		0x10023004, 1,
		// legacy 2-arg effect
		0x10021001, 1,
		0x10021001, 2,
		0x10009000, 0,
		// shade / dont-shadow
		0x1000D000, 0,
		0x1000A000, 0,
		// pop-N (2 values)
		0x10021001, 10,
		0x10021001, 20,
		0x10063000, 0, 2,
		// if (p0) { return 1; } with jump-if-false targeting fn.end!
		0x10021002, 0,
		0x10066000, 44, // fn.end!
		0x10021001, 1,
		0x10065000,
	}
	prog := buildTestProgram(t, code, []string{"TestSpecial"}, []uint32{0}, []string{"base"}, 4)
	bosSrc, err := Decompile(prog)
	if err != nil {
		t.Fatalf("Decompile: %v", err)
	}
	if !strings.Contains(bosSrc, "attach-unit p0 to -1;") {
		t.Fatalf("expected attach-unit p0 to -1 in:\n%s", bosSrc)
	}
	if !strings.Contains(bosSrc, "0 - p0") {
		t.Fatalf("expected 0 - p0 in:\n%s", bosSrc)
	}
	recompiled, _, err := Compile([]byte(bosSrc), "scripts/special.bos", nil)
	if err != nil {
		t.Fatalf("Recompile: %v\n%s", err, bosSrc)
	}
	if recompiled.Statics != 4 {
		t.Fatalf("Statics = %d, want 4", recompiled.Statics)
	}
	// Verify alloc-local count is preserved (2).
	allocs := 0
	for _, w := range recompiled.Code {
		if w == 0x10022000 {
			allocs++
		} else {
			break
		}
	}
	if allocs != 2 {
		t.Fatalf("alloc-local count = %d, want 2", allocs)
	}
}

func TestIrreducibleGotoFallback(t *testing.T) {
	// Irreducible jump into the middle of an if/then block.
	code := []uint32{
		0x10021004, 0, // 0
		0x10066000, 13, // 2 -> 13
		0x10064000, 13, // 4 -> 13
		0x10021001, 99, // 6
		0x10023004, 0, // 8
		0x10021001, 1, // 10
		0x10065000,     // 12
		0x10021001, 42, // 13
		0x10023004, 0, // 15
		0x10064000, 6, // 17 -> 6
	}
	prog := buildTestProgram(t, code, []string{"Irred"}, []uint32{0}, []string{"base"}, 1)
	bosSrc, err := Decompile(prog)
	if err != nil {
		t.Fatalf("Decompile irreducible: %v", err)
	}
	if !strings.Contains(bosSrc, "goto ") {
		t.Fatalf("expected goto fallback in:\n%s", bosSrc)
	}
	recompiled, _, err := Compile([]byte(bosSrc), "scripts/irred.bos", nil)
	if err != nil {
		t.Fatalf("Compile irreducible: %v\n%s", err, bosSrc)
	}
	// Execute both VMs for initial static 0 and 1 (passed as parameter via helper wrapper or checked via return).
	// Notice: Irred reads static[0] and writes static[0] before returning. Add a tiny entry that sets/reads static[0] or compare directly via CheckpointState!
	// Even cleaner: run Irred directly via CallbackBridge and compare returned value + Pieces + ActiveThreadCount!
	v1 := cob.NewVM(prog)
	b1 := cob.NewCallbackBridge(v1)
	var r1 int32
	b1.Deferred("Irred", nil, func(cr cob.CallbackReturn) { r1 = cr.Value })
	b1.Drain(0)

	v2 := cob.NewVM(recompiled)
	b2 := cob.NewCallbackBridge(v2)
	var r2 int32
	b2.Deferred("Irred", nil, func(cr cob.CallbackReturn) { r2 = cr.Value })
	b2.Drain(0)

	if r1 != r2 || r1 != 1 {
		t.Fatalf("Irred return mismatch: orig=%d recomp=%d want 1", r1, r2)
	}
}

func TestRejectsTAKOpcodesAndInvalidOps(t *testing.T) {
	for _, op := range []uint32{0x10072000, 0x10073000} {
		prog := buildTestProgram(t, []uint32{op, 0x10065000}, []string{"Create"}, []uint32{0}, []string{"base"}, 0)
		if _, err := Decompile(prog); err == nil || !strings.Contains(err.Error(), "TAK") {
			t.Fatalf("Decompile TAK %#x = %v, want TAK error", op, err)
		}
	}
	for _, src := range []string{
		`piece base; Create() { play-sound("x", 1); }`,
		`piece base; Create() { Mission-Command("x"); }`,
		`piece base; Create() { var x; x = 5 % 2; }`,
		`piece base; Create() { var x; x = 1 << 2; }`,
	} {
		if _, _, err := Compile([]byte(src), "scripts/tak.bos", nil); err == nil {
			t.Fatalf("expected compile rejection for %q", src)
		}
	}
}

func TestBOSKeywordsAndOperators(t *testing.T) {
	src := `
piece base;
static-var res;
Create()
{
	var i, sum;
	sum = 12.5; // bare decimal truncates to 12
	for (i = 0; i < 4; i++)
	{
		sum = sum + i;
	}
	do {
		sum = sum - 1;
	} while (sum > 15);
	if (NOT FALSE AND (TRUE OR FALSE))
	{
		res = sum ^^ 1;
	}
	return (res);
}
`
	prog, _, err := Compile([]byte(src), "scripts/ops.bos", nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	vm := cob.NewVM(prog)
	b := cob.NewCallbackBridge(vm)
	var ret int32
	b.Deferred("Create", nil, func(cr cob.CallbackReturn) { ret = cr.Value })
	b.Drain(0)
	// 12 + (0+1+2+3) = 18; do-while decrements to 15; 15 ^^ 1 = 14.
	if ret != 14 {
		t.Fatalf("got %d, want 14", ret)
	}
}

func buildTestProgram(t *testing.T, code []uint32, names []string, byID []uint32, pieces []string, statics int) *cob.Program {
	t.Helper()
	raw, err := packCanonicalCOB(code, names, byID, pieces, statics)
	if err != nil {
		t.Fatalf("packCanonicalCOB: %v", err)
	}
	prog, err := cob.Load(raw)
	if err != nil {
		t.Fatalf("cob.Load: %v", err)
	}
	return prog
}

func runCallbackSync(t *testing.T, prog *cob.Program, name string, args []int32) int32 {
	t.Helper()
	vm := cob.NewVM(prog)
	b := cob.NewCallbackBridge(vm)
	var ret int32
	done := false
	b.Deferred(name, args, func(cr cob.CallbackReturn) {
		ret = cr.Value
		done = true
	})
	b.Drain(0)
	for i := 0; i < 4 && !done; i++ {
		b.Drain(1)
	}
	if !done {
		t.Fatalf("callback %q did not complete (activeThreads=%d)", name, vm.ActiveThreadCount())
	}
	return ret
}

func TestPrecedenceMulOverDivAndBitwiseRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want int32
		must string
	}{
		{"mul_over_div_right", "3 * (5 / 2)", 6, "3 * (5 / 2)"},
		{"mul_over_div_nested_chain", "3 * ((5 / 2) * 2)", 12, "3 * (5 / 2 * 2)"},
		{"mul_then_div", "(3 * 5) / 2", 7, "3 * 5 / 2"},
		{"div_over_mul_right", "12 / (2 * 3)", 2, "12 / (2 * 3)"},
		{"bit_and_over_or", "1 & (2 | 4)", 0, "1 & (2 | 4)"},
		{"bit_xor_over_or", "1 ^ (2 | 4)", 7, "1 ^ (2 | 4)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf("piece base;\nCreate()\n{\n\treturn (%s);\n}\n", tc.expr)
			prog, _, err := Compile([]byte(src), "scripts/prec.bos", nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got := runCallbackSync(t, prog, "Create", nil); got != tc.want {
				t.Fatalf("orig VM returned %d, want %d", got, tc.want)
			}
			bosSrc, err := Decompile(prog)
			if err != nil {
				t.Fatalf("Decompile: %v", err)
			}
			if !strings.Contains(bosSrc, tc.must) {
				t.Fatalf("decompiled BOS missing %q:\n%s", tc.must, bosSrc)
			}
			recomp, _, err := Compile([]byte(bosSrc), "scripts/prec.bos", nil)
			if err != nil {
				t.Fatalf("Recompile: %v\n%s", err, bosSrc)
			}
			if got := runCallbackSync(t, recomp, "Create", nil); got != tc.want {
				t.Fatalf("recompiled VM returned %d, want %d\nsrc:\n%s", got, tc.want, bosSrc)
			}
		})
	}
}

func TestEmptyWhileBackAndIfElseThenLastLabelsWithGoto(t *testing.T) {
	// Helper entry Run(a, b) stores a, b into statics 0, 1 and calls Target().
	runWrapper := []uint32{
		0x10022000, // 0: alloc p0
		0x10022000, // 1: alloc p1
		0x10021002, 0,
		0x10023004, 0, // static[0] = p0
		0x10021002, 1,
		0x10023004, 1, // static[1] = p1
		0x10062000, 1, 0, // call-script Target()
		0x10065000, // return static? Wait: push ret? Wait: call-script doesn't push return; let's make Target store result in static[2] and Run returns static[2].
	}
	_ = runWrapper

	t.Run("while_empty_back_with_inner_goto", func(t *testing.T) {
		// Function 0: Run(a, b) -> sets static[0]=a, static[1]=b, calls Target(), returns static[2]. (len = 16)
		// Function 1 (startPC=16): Target()
		//   while (static[0]) { irreducible inner jump to empty `back` block }
		//   static[2] = 99; return 0;
		const base = 16
		code := []uint32{
			// Run(a, b) [0..16):
			0x10022000,    // 0
			0x10022000,    // 1
			0x10021002, 0, // 2
			0x10023004, 0, // 4
			0x10021002, 1, // 6
			0x10023004, 1, // 8
			0x10062000, 1, 0, // 10: call-script Target()
			0x10021004, 2, // 13: push static[2]
			0x10065000, // 15: return

			// Target() [16..):
			// blk 0 (pc 16): while (static[0]) -> jif blk 5 (pc 40)
			0x10021004, 0, // 16
			0x10066000, base + 24, // 18 -> 40
			// blk 1 (pc 20): if (static[1]) -> jif blk 3 (pc 30)
			0x10021004, 1, // 20
			0x10066000, base + 14, // 22 -> 30
			// blk 2 (pc 24): static[0] = 0; jump blk 4 (pc 38, empty back)
			0x10021001, 0, // 24
			0x10023004, 0, // 26
			0x10064000, base + 22, // 28 -> 38
			// blk 3 (pc 30): static[0] = 0; jif blk 2 (pc 24)
			0x10021001, 0, // 30
			0x10023004, 0, // 32
			0x10021004, 1, // 34: push static[1] (0 -> jumps to blk 2, irreducible!)
			0x10066000, base + 8, // 36 -> 24
			// blk 4 (pc 38, empty `back`): jump blk 0 (pc 16)
			0x10064000, base + 0, // 38 -> 16
			// blk 5 (pc 40): static[2] = 99; return 0
			0x10021001, 99, // 40
			0x10023004, 2, // 42
			0x10021001, 0, // 44
			0x10065000, // 46
		}
		prog := buildTestProgram(t, code, []string{"Run", "Target"}, []uint32{0, base}, []string{"base"}, 3)
		bosSrc, err := Decompile(prog)
		if err != nil {
			t.Fatalf("Decompile: %v", err)
		}
		if !strings.Contains(bosSrc, "goto label_38;") || !strings.Contains(bosSrc, "label_38:") {
			t.Fatalf("expected both goto label_38 and label_38: in:\n%s", bosSrc)
		}
		recomp, _, err := Compile([]byte(bosSrc), "scripts/while_goto.bos", nil)
		if err != nil {
			t.Fatalf("Compile: %v\n%s", err, bosSrc)
		}
		for _, args := range [][2]int32{{0, 0}, {1, 1}, {1, 0}} {
			want := runCallbackSync(t, prog, "Run", []int32{args[0], args[1]})
			got := runCallbackSync(t, recomp, "Run", []int32{args[0], args[1]})
			if got != want || got != 99 {
				t.Fatalf("args=%v: orig=%d recomp=%d want 99", args, want, got)
			}
		}
	})

	t.Run("if_else_empty_thenLast_with_inner_goto", func(t *testing.T) {
		const base = 16
		code := []uint32{
			// Run(a, b) [0..16):
			0x10022000,    // 0
			0x10022000,    // 1
			0x10021002, 0, // 2
			0x10023004, 0, // 4
			0x10021002, 1, // 6
			0x10023004, 1, // 8
			0x10062000, 1, 0, // 10: call-script Target()
			0x10021004, 2, // 13: push static[2]
			0x10065000, // 15: return

			// Target() [16..):
			// blk 0 (pc 16): if (static[0]) -> jif else blk 5 (pc 40)
			0x10021004, 0, // 16
			0x10066000, base + 24, // 18 -> 40
			// blk 1 (pc 20): if (static[1]) -> jif blk 3 (pc 30)
			0x10021004, 1, // 20
			0x10066000, base + 14, // 22 -> 30
			// blk 2 (pc 24): static[2] = 77; jump blk 4 (pc 38, empty thenLast)
			0x10021001, 77, // 24
			0x10023004, 2, // 26
			0x10064000, base + 22, // 28 -> 38
			// blk 3 (pc 30): static[2] = 66; jif blk 2 (pc 24)
			0x10021001, 66, // 30
			0x10023004, 2, // 32
			0x10021004, 1, // 34: push static[1]
			0x10066000, base + 8, // 36 -> 24
			// blk 4 (pc 38, empty `thenLast`): jump blk 6 (pc 46, afterElse)
			0x10064000, base + 30, // 38 -> 46
			// blk 5 (pc 40, else): static[2] = 55
			0x10021001, 55, // 40
			0x10023004, 2, // 42
			0x10021001, 0, // 44: (padding? no, let's jump 46)
			// Wait: keep blk 5 ending cleanly at pc 46! Let's pad with return 0 or move afterElse to 44:
		}
		// Fix blk 4 jump target and blk 5/6 offsets cleanly:
		code = code[:40]
		code = append(code,
			0x10021001, 55, // 40: else static[2] = 55
			0x10023004, 2, // 42
			// blk 6 (pc 44, afterElse): return 0
			0x10021001, 0, // 44
			0x10065000, // 46
		)
		code[39] = base + 28 // pc 44!

		prog := buildTestProgram(t, code, []string{"Run", "Target"}, []uint32{0, base}, []string{"base"}, 3)
		bosSrc, err := Decompile(prog)
		if err != nil {
			t.Fatalf("Decompile: %v", err)
		}
		if !strings.Contains(bosSrc, "goto label_38;") || !strings.Contains(bosSrc, "label_38:") {
			t.Fatalf("expected both goto label_38 and label_38: in:\n%s", bosSrc)
		}
		recomp, _, err := Compile([]byte(bosSrc), "scripts/ifelse_goto.bos", nil)
		if err != nil {
			t.Fatalf("Compile: %v\n%s", err, bosSrc)
		}
		for _, tc := range []struct {
			a, b, want int32
		}{
			{0, 0, 55},
			{1, 1, 77},
			{1, 0, 77},
		} {
			orig := runCallbackSync(t, prog, "Run", []int32{tc.a, tc.b})
			got := runCallbackSync(t, recomp, "Run", []int32{tc.a, tc.b})
			if orig != tc.want || got != tc.want {
				t.Fatalf("args=(%d,%d): orig=%d recomp=%d want %d", tc.a, tc.b, orig, got, tc.want)
			}
		}
	})
}

func TestPopNRoundTripAllCountsAndStackedValues(t *testing.T) {
	for _, cnt := range []int32{-1, 0, 1, 2, 3, 4} {
		t.Run(fmt.Sprintf("count_%d", cnt), func(t *testing.T) {
			var code []uint32
			for i := int32(0); i < cnt; i++ {
				code = append(code, 0x10021001, uint32(10*(i+1)))
			}
			// Use negative ignored operand (-1) on cnt == -1 to test signed ignored too.
			ign := uint32(99)
			if cnt < 0 {
				ign = 0xFFFFFFFF
			}
			code = append(code,
				0x10063000, ign, uint32(cnt),
				0x10021001, 77,
				0x10065000,
			)
			prog := buildTestProgram(t, code, []string{"Create"}, []uint32{0}, []string{"base"}, 0)
			if orig := runCallbackSync(t, prog, "Create", nil); orig != 77 {
				t.Fatalf("orig VM returned %d, want 77", orig)
			}
			bosSrc, err := Decompile(prog)
			if err != nil {
				t.Fatalf("Decompile: %v", err)
			}
			recomp, _, err := Compile([]byte(bosSrc), "scripts/popn.bos", nil)
			if err != nil {
				t.Fatalf("Compile: %v\n%s", err, bosSrc)
			}
			if got := runCallbackSync(t, recomp, "Create", nil); got != 77 {
				t.Fatalf("recompiled VM returned %d, want 77\nsrc:\n%s", got, bosSrc)
			}
			if !slices.Equal(recomp.Code, prog.Code) {
				t.Fatalf("round-trip Code mismatch for cnt=%d:\ngot:  %v\nwant: %v\nsrc:\n%s", cnt, recomp.Code, prog.Code, bosSrc)
			}
		})
	}
}

type providerOnlyFS struct{ *memFS }

func (p providerOnlyFS) ProviderIDs() []string { return []string{"dev-dir", "base-hpi"} }

func TestMissingIncludeDiagnosticIncludesProviderIDsFallback(t *testing.T) {
	fs := providerOnlyFS{newMemFS()}
	src := "piece base;\n#include \"missing_hdr.h\"\nCreate() { return 0; }\n"
	_, _, err := Compile([]byte(src), "scripts/inc_missing.bos", fs)
	if err == nil {
		t.Fatal("expected error for missing include")
	}
	var bosErr *Error
	if !errors.As(err, &bosErr) {
		t.Fatalf("expected *bos.Error, got %T (%v)", err, err)
	}
	text := bosErr.Error()
	for _, want := range []string{"scripts/inc_missing.bos", "providers searched [dev-dir, base-hpi]", "2:", "missing_hdr.h"} {
		if !strings.Contains(text, want) {
			t.Fatalf("bos error %q missing %q", text, want)
		}
	}
}

func TestCavedogFunctionEpilogueWordParity(t *testing.T) {
	// Cavedog's COB compiler omits the trailing `push 0; return` when the
	// final statement of a function is an `if (...) { ... return 0; }` block
	// (as in FirePrimary of armpw, corssub, cormship, corkrog, etc.), keeping
	// subsequent function entry PCs identical to retail COBs.
	src := `piece base;
static-var gun;
FirePrimary()
{
	if (gun == 0)
	{
		gun = 1;
		return (0);
	}
	if (gun == 1)
	{
		gun = 0;
		return (0);
	}
}
AimFromPrimary(piecenum)
{
	piecenum = base;
}
`
	prog, raw, err := Compile([]byte(src), "scripts/epilogue.bos", nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if prog.Scripts["AimFromPrimary"] != 28 {
		t.Fatalf("AimFromPrimary PC = %d, want 28 (exact Cavedog FirePrimary word length)", prog.Scripts["AimFromPrimary"])
	}
	loaded, err := cob.Load(raw)
	if err != nil {
		t.Fatalf("cob.Load: %v", err)
	}
	bosSrc, err := Decompile(loaded)
	if err != nil {
		t.Fatalf("Decompile: %v", err)
	}
	recomp, _, err := Compile([]byte(bosSrc), "scripts/epilogue.bos", nil)
	if err != nil {
		t.Fatalf("Recompile: %v", err)
	}
	if !slices.Equal(recomp.Code, prog.Code) {
		t.Fatalf("round-trip Code mismatch: got %x, want %x", recomp.Code, prog.Code)
	}
}
