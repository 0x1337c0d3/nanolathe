//go:build retail

package bos

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/testsupport"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestDecompileCompileRetailCorpus(t *testing.T) {
	root := testsupport.RetailRoot(t)

	// 1. Collect all archive files in root so every shipped COB copy across
	// totala1-4.hpi, rev31.gp3, ccdata.ccx, btdata.ccx, and official add-ons is verified.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("readdir retail root: %v", err)
	}
	var archives []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch ext {
		case ".hpi", ".ccx", ".gp3", ".ufo":
			archives = append(archives, e.Name())
		}
	}
	sort.Strings(archives)
	// Mount full game directory as well for standard overlay and headers.
	overlay := vfs.New()
	if err := overlay.MountGameDirectory(root); err != nil {
		t.Fatalf("MountGameDirectory: %v", err)
	}
	defer overlay.Close()

	if len(archives) == 0 {
		// Unpacked base install: verify every scripts/*.bos compiles, encodes to
		// COB, decompiles, and recompiles to bit-identical bytecode.
		dirEntries, err := overlay.ReadDir("scripts")
		if err != nil {
			t.Fatalf("ReadDir scripts: %v", err)
		}
		totalBOS := 0
		for _, de := range dirEntries {
			if de.IsDir || !strings.HasSuffix(strings.ToLower(de.Path), ".bos") {
				continue
			}
			rawBOS, err := overlay.ReadFileLimit(de.Path, 4<<20)
			if err != nil {
				t.Fatalf("ReadFileLimit(%s): %v", de.Path, err)
			}
			prog1, cobBytes, err := Compile(rawBOS, de.Path, overlay)
			if err != nil {
				t.Fatalf("Compile(%s): %v", de.Path, err)
			}
			loaded, err := cob.Load(cobBytes)
			if err != nil {
				t.Fatalf("cob.Load(%s): %v", de.Path, err)
			}
			decompiled, err := Decompile(loaded)
			if err != nil {
				t.Fatalf("Decompile(%s): %v", de.Path, err)
			}
			prog2, _, err := Compile([]byte(decompiled), de.Path, overlay)
			if err != nil {
				t.Fatalf("Recompile(%s): %v", de.Path, err)
			}
			if !slices.Equal(prog2.Code, prog1.Code) || !slices.Equal(prog2.Pieces, prog1.Pieces) || prog2.Statics != prog1.Statics {
				t.Fatalf("%s round-trip mismatch", de.Path)
			}
			verifyCreateEquivalence(t, de.Path, loaded, prog2)
			totalBOS++
		}
		if totalBOS < 250 {
			t.Fatalf("expected unpacked BOS corpus (>= 250 scripts), verified only %d", totalBOS)
		}
		t.Logf("verified lossless compile -> COB -> decompile -> compile round-trip on %d unpacked BOS files", totalBOS)
		return
	}

	// Verify stock scripts/armflash.bos (known broken Cavedog sample missing sleeves/barrel1/barrel2)
	// fails cleanly with structured diagnostic against totala1.hpi.
	armflashBOS, err := overlay.ReadFileLimit("scripts/armflash.bos", 4<<20)
	if err != nil {
		t.Fatalf("read scripts/armflash.bos: %v", err)
	}
	if _, _, err := Compile(armflashBOS, "scripts/armflash.bos", overlay); err == nil || !strings.Contains(err.Error(), `undeclared piece "sleeves"`) {
		t.Fatalf("Compile scripts/armflash.bos = %v, want undeclared piece sleeves", err)
	}

	totalCOBs := 0
	for _, archiveName := range archives {
		archFS := vfs.New()
		archPath := filepath.Join(root, archiveName)
		if _, err := archFS.MountArchive(archPath, 100); err != nil {
			_ = archFS.Close()
			t.Fatalf("MountArchive(%s): %v", archiveName, err)
		}
		recs, err := archFS.Manifest(vfs.ManifestOptions{})
		if err != nil {
			_ = archFS.Close()
			t.Fatalf("Manifest(%s): %v", archiveName, err)
		}
		var cobPaths []string
		for _, rec := range recs {
			lp := strings.ToLower(rec.LogicalPath)
			if strings.HasPrefix(lp, "scripts/") && strings.HasSuffix(lp, ".cob") {
				cobPaths = append(cobPaths, lp)
			}
		}
		sort.Strings(cobPaths)

		for _, lp := range cobPaths {
			data, err := archFS.ReadFileLimit(lp, 4<<20)
			if err != nil {
				_ = archFS.Close()
				t.Fatalf("%s:%s ReadFileLimit: %v", archiveName, lp, err)
			}
			orig, err := cob.Load(data)
			if err != nil {
				_ = archFS.Close()
				t.Fatalf("%s:%s cob.Load: %v", archiveName, lp, err)
			}
			bosSrc, err := Decompile(orig)
			if err != nil {
				_ = archFS.Close()
				t.Fatalf("%s:%s Decompile: %v", archiveName, lp, err)
			}
			recomp, raw, err := Compile([]byte(bosSrc), strings.TrimSuffix(lp, ".cob")+".bos", overlay)
			if err != nil {
				_ = archFS.Close()
				t.Fatalf("%s:%s Compile(Decompile): %v\n--- BOS ---\n%s", archiveName, lp, err, bosSrc)
			}
			if recomp.SourceChecksum != cob.ContentChecksum(raw) {
				_ = archFS.Close()
				t.Fatalf("%s:%s SourceChecksum mismatch", archiveName, lp)
			}
			if !slices.Equal(recomp.Pieces, orig.Pieces) {
				_ = archFS.Close()
				t.Fatalf("%s:%s Pieces mismatch: %v vs %v", archiveName, lp, recomp.Pieces, orig.Pieces)
			}
			if recomp.Statics != orig.Statics {
				_ = archFS.Close()
				t.Fatalf("%s:%s Statics = %d, want %d", archiveName, lp, recomp.Statics, orig.Statics)
			}
			if !slices.Equal(recomp.ScriptNames(), orig.ScriptNames()) {
				_ = archFS.Close()
				t.Fatalf("%s:%s ScriptNames = %v, want %v", archiveName, lp, recomp.ScriptNames(), orig.ScriptNames())
			}
			if len(recomp.ScriptsByID) != len(orig.ScriptsByID) {
				_ = archFS.Close()
				t.Fatalf("%s:%s ScriptsByID len = %d, want %d", archiveName, lp, len(recomp.ScriptsByID), len(orig.ScriptsByID))
			}
			for name, origPC := range orig.Scripts {
				if _, ok := recomp.Scripts[name]; !ok {
					_ = archFS.Close()
					t.Fatalf("%s:%s missing script %q (orig pc=%d)", archiveName, lp, name, origPC)
				}
			}
			if !slices.Equal(recomp.Code, orig.Code) {
				if err := verifyNormalizedCodeMatch(orig, recomp); err != nil {
					_ = archFS.Close()
					t.Fatalf("%s:%s semantic Code mismatch: %v\n--- BOS ---\n%s", archiveName, lp, err, bosSrc)
				}
			}
			// Verify VM Create + Query execution semantics match.
			verifyCreateEquivalence(t, archiveName+":"+lp, orig, recomp)
			totalCOBs++
		}
		_ = archFS.Close()
	}

	if totalCOBs < 800 {
		t.Fatalf("expected full retail COB corpus (>= 800 copies), verified only %d", totalCOBs)
	}
	t.Logf("verified lossless decompile -> compile round-trip on %d retail COB files", totalCOBs)
}

func verifyNormalizedCodeMatch(orig, recomp *cob.Program) error {
	// Compare each function in ScriptsByID order:
	// Strip jump target shifts and compare opcode/operand stream, allowing
	// recomp to append a safety trailing `push 0; return` (3 words) when
	// orig ended with a return and a jump targeted fn.end.
	if len(orig.ScriptsByID) != len(recomp.ScriptsByID) {
		return fmt.Errorf("script count %d vs %d", len(orig.ScriptsByID), len(recomp.ScriptsByID))
	}
	origEnds := computeFnEnds(orig)
	recompEnds := computeFnEnds(recomp)
	names := orig.ScriptNames()
	for id := range orig.ScriptsByID {
		oStart, oEnd := orig.ScriptsByID[id], origEnds[id]
		rStart, rEnd := recomp.ScriptsByID[id], recompEnds[id]
		oIns, err := decodeInstructions(orig.Code, oStart, oEnd)
		if err != nil {
			return err
		}
		rIns, err := decodeInstructions(recomp.Code, rStart, rEnd)
		if err != nil {
			return err
		}
		// Allow trailing [push 0, return] in recomp when orig had a jump to fn.end.
		if len(rIns) == len(oIns)+2 &&
			rIns[len(rIns)-2].op == 0x10021000 && rIns[len(rIns)-2].mode == 1 && rIns[len(rIns)-2].op1 == 0 &&
			rIns[len(rIns)-1].op == 0x10065000 {
			rIns = rIns[:len(oIns)]
		}
		if len(oIns) != len(rIns) {
			return fmt.Errorf("fn %s: instr count %d vs %d (orig words=%d recomp words=%d)", names[id], len(oIns), len(rIns), oEnd-oStart, rEnd-rStart)
		}
		for i := range oIns {
			if oIns[i].word != rIns[i].word {
				return fmt.Errorf("fn %s instr %d: word %#x vs %#x", names[id], i, oIns[i].word, rIns[i].word)
			}
			// Compare inline operands, normalizing jump target offsets relative to fn start.
			if oIns[i].op == 0x10064000 || oIns[i].op == 0x10066000 {
				oRel := int(oIns[i].op1) - oStart
				rRel := int(rIns[i].op1) - rStart
				if oRel != rRel {
					return fmt.Errorf("fn %s instr %d jump rel %d vs %d", names[id], i, oRel, rRel)
				}
			} else {
				n, _ := vmInstructionLength(oIns[i].op)
				if n >= 2 && oIns[i].op1 != rIns[i].op1 {
					return fmt.Errorf("fn %s instr %d op1 %#x vs %#x", names[id], i, oIns[i].op1, rIns[i].op1)
				}
				if n >= 3 && oIns[i].op2 != rIns[i].op2 {
					return fmt.Errorf("fn %s instr %d op2 %#x vs %#x", names[id], i, oIns[i].op2, rIns[i].op2)
				}
			}
		}
	}
	return nil
}

func computeFnEnds(p *cob.Program) []int {
	starts := append([]int(nil), p.ScriptsByID...)
	sort.Ints(starts)
	ends := make([]int, len(p.ScriptsByID))
	for i, st := range p.ScriptsByID {
		end := len(p.Code)
		for _, s := range starts {
			if s > st {
				end = s
				break
			}
		}
		ends[i] = end
	}
	return ends
}

func verifyCreateEquivalence(t *testing.T, label string, orig, recomp *cob.Program) {
	t.Helper()
	vm1 := cob.NewVM(orig)
	vm2 := cob.NewVM(recomp)
	b1 := cob.NewCallbackBridge(vm1)
	b2 := cob.NewCallbackBridge(vm2)
	if _, ok := orig.Scripts["Create"]; ok {
		r1 := b1.Create()
		r2 := b2.Create()
		if r1.Started != r2.Started || r1.Completed != r2.Completed {
			t.Fatalf("%s Create mismatch: orig=%+v recomp=%+v", label, r1, r2)
		}
	}
	if !slices.Equal(vm1.Pieces, vm2.Pieces) {
		t.Fatalf("%s Pieces state after Create mismatch: %v vs %v", label, vm1.Pieces, vm2.Pieces)
	}
	for _, q := range []string{"QueryPrimary", "AimFromPrimary", "SweetSpot", "QueryNanoPiece"} {
		if _, ok := orig.Scripts[q]; ok {
			q1 := b1.QueryPiece(q, 0)
			q2 := b2.QueryPiece(q, 0)
			if q1.Values != q2.Values {
				t.Fatalf("%s %s mismatch: %v vs %v", label, q, q1.Values, q2.Values)
			}
		}
	}
	// Verify buildAnimation classification equivalence under Builder speed mutator (k=10).
	if _, ok := orig.Scripts["Activate"]; ok {
		bvm1 := cob.NewVM(orig)
		bvm2 := cob.NewVM(recomp)
		bvm1.SetBuilderSpeed(10)
		bvm2.SetBuilderSpeed(10)
		bvm1.StartByName("Activate", nil)
		bvm2.StartByName("Activate", nil)
		for tick := 0; tick < 5; tick++ {
			bvm1.Drain(1)
			bvm2.Drain(1)
			if !slices.Equal(bvm1.Pieces, bvm2.Pieces) {
				t.Fatalf("%s BuilderSpeed=10 Activate tick %d piece mismatch: %v vs %v", label, tick, bvm1.Pieces, bvm2.Pieces)
			}
		}
	}
}
