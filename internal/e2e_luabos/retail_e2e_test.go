//go:build e2e_luabos && retail

package e2e_luabos_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/headless"
	"github.com/nanolathe-gg/nanolathe/internal/testsupport"
	"github.com/nanolathe-gg/nanolathe/internal/testsupport/retailcat"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestRetailCorpusCOBToBOSRoundTripAndPrecedence(t *testing.T) {
	cat, fs := retailcat.Shared(t)
	if cat.Units["armflash"] == nil || cat.Units["armflash"].Script == nil {
		t.Fatal("retail ARMFLASH unit or script missing")
	}
	entries := fs.Entries()
	cobCount := 0
	for _, e := range entries {
		if e.IsDir || !strings.HasSuffix(strings.ToLower(e.Path), ".cob") {
			continue
		}
		if _, err := fs.Stat(e.Path); err != nil {
			continue
		}
		data, err := fs.ReadFile(e.Path)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", e.Path, err)
		}
		orig, err := cob.Load(data)
		if err != nil {
			t.Fatalf("cob.Load(%s): %v", e.Path, err)
		}
		src, err := bos.Decompile(orig)
		if err != nil {
			t.Fatalf("bos.Decompile(%s): %v", e.Path, err)
		}
		recompiled, _, err := bos.Compile([]byte(src), strings.TrimSuffix(e.Path, filepath.Ext(e.Path))+".bos", fs)
		if err != nil {
			t.Fatalf("bos.Compile(%s): %v", e.Path, err)
		}
		if !slices.Equal(recompiled.Pieces, orig.Pieces) ||
			recompiled.Statics != orig.Statics ||
			len(recompiled.ScriptsByID) != len(orig.ScriptsByID) ||
			len(recompiled.Code) == 0 {
			t.Fatalf("round-trip mismatch for %s: pieces=%v/%v statics=%d/%d scripts=%d/%d code=%d",
				e.Path, recompiled.Pieces, orig.Pieces, recompiled.Statics, orig.Statics,
				len(recompiled.ScriptsByID), len(orig.ScriptsByID), len(recompiled.Code))
		}
		cobCount++
	}
	if cobCount == 0 {
		bosCount := 0
		for _, e := range entries {
			if e.IsDir || !strings.HasSuffix(strings.ToLower(e.Path), ".bos") {
				continue
			}
			rawBOS, err := fs.ReadFile(e.Path)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", e.Path, err)
			}
			prog1, rawCOB, err := bos.Compile(rawBOS, e.Path, fs)
			if err != nil {
				t.Fatalf("bos.Compile(%s): %v", e.Path, err)
			}
			loaded, err := cob.Load(rawCOB)
			if err != nil {
				t.Fatalf("cob.Load(%s): %v", e.Path, err)
			}
			decompiled, err := bos.Decompile(loaded)
			if err != nil {
				t.Fatalf("bos.Decompile(%s): %v", e.Path, err)
			}
			prog2, _, err := bos.Compile([]byte(decompiled), e.Path, fs)
			if err != nil {
				t.Fatalf("bos.Compile roundtrip(%s): %v", e.Path, err)
			}
			if !slices.Equal(prog1.Code, prog2.Code) {
				t.Fatalf("round-trip Code mismatch for %s", e.Path)
			}
			bosCount++
		}
		if bosCount == 0 {
			t.Fatal("no retail .cob or .bos files discovered in mounted VFS")
		}
		if !strings.HasSuffix(strings.ToLower(cat.Units["armflash"].ScriptProvenance.LogicalPath), ".bos") {
			t.Fatalf("ARMFLASH unpacked script provenance = %q, want .bos", cat.Units["armflash"].ScriptProvenance.LogicalPath)
		}
		return
	}

	// Verify ARMFLASH retail HPI script resolves .cob and wins over sibling HPI .bos at equal/lower priority.
	if !strings.HasSuffix(strings.ToLower(cat.Units["armflash"].ScriptProvenance.LogicalPath), ".cob") {
		t.Fatalf("ARMFLASH retail HPI script provenance = %q, want .cob", cat.Units["armflash"].ScriptProvenance.LogicalPath)
	}
	if _, found, err := cob.LoadFromFS(fs, "ARMFLASH"); err != nil || !found {
		t.Fatalf("cob.LoadFromFS(ARMFLASH) found=%v err=%v", found, err)
	}
	bosGuardHPI := filepath.Join(t.TempDir(), "armflash_bos_guard.hpi")
	writeHPIFile(t, bosGuardHPI, []vfs.ArchiveFile{
		{Path: "scripts/armflash.bos", Data: []byte("piece base;\nCreate() { return (999); }\n")},
	}, false)
	fsGuard := vfs.New()
	t.Cleanup(func() { _ = fsGuard.Close() })
	if err := fsGuard.MountGameDirectory(testsupport.RetailRoot(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := fsGuard.MountArchive(bosGuardHPI, 0); err != nil {
		t.Fatal(err)
	}
	catGuard, err := content.CompileWithOptions(fsGuard, content.Options{})
	if err != nil {
		t.Fatalf("CompileWithOptions with sibling HPI .bos: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(catGuard.Units["armflash"].ScriptProvenance.LogicalPath), ".cob") {
		t.Fatalf("ARMFLASH HPI .cob did not beat lower-priority HPI .bos: %q", catGuard.Units["armflash"].ScriptProvenance.LogicalPath)
	}
}

func TestRetailConvertCLIZeroDiffVerify(t *testing.T) {
	retailRoot := testsupport.RetailRoot(t)
	bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
	outDir := filepath.Join(t.TempDir(), "retail_export")
	cmd := exec.Command(bin, "--root", retailRoot, "--out", outDir, "--verify")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("nanolathe-convert --root %s --verify failed: %v\n%s", retailRoot, err, string(out))
	}
	if _, err := os.Stat(filepath.Join(outDir, "gamedata", "modern_ai.lua")); err != nil {
		t.Fatalf("expected gamedata/modern_ai.lua in export: %v", err)
	}
}

func TestRetailCatalogHashUnchangedWithStockModernAI(t *testing.T) {
	cat, fs := retailcat.Shared(t)
	if cat.ModernAI == nil || !cat.ModernAI.IsStockDefault() {
		t.Fatalf("expected stock default Catalog.ModernAI on retail install, got %+v", cat.ModernAI)
	}
	cat2, err := content.Compile(fs)
	if err != nil {
		t.Fatalf("content.Compile(retail): %v", err)
	}
	if cat.Hash == "" || cat.Hash != cat2.Hash {
		t.Fatalf("retail Catalog.Hash unstable: %q vs %q", cat.Hash, cat2.Hash)
	}
	// Verify empty/unmodified retail overlay preserves identical Catalog.Hash.
	fs2 := vfs.New()
	t.Cleanup(func() { _ = fs2.Close() })
	if err := fs2.MountGameDirectory(testsupport.RetailRoot(t)); err != nil {
		t.Fatal(err)
	}
	cat3, err := content.CompileWithOptions(fs2, content.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cat3.Hash != cat.Hash {
		t.Fatalf("CompileWithOptions hash mismatch: %q vs %q", cat3.Hash, cat.Hash)
	}
}

func TestRetailGreatDivideSeed7StateHashLocked(t *testing.T) {
	retailRoot := testsupport.RetailRoot(t)
	headlessBin := buildCmdBinary(t, "./cmd/nanolathe-headless", "nanolathe-headless")
	convertBin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")

	runGD := func(roots []string, name string) headless.Report {
		t.Helper()
		repPath := filepath.Join(t.TempDir(), name)
		args := make([]string, 0, len(roots)*2+12)
		for _, r := range roots {
			args = append(args, "--root", r)
		}
		args = append(args,
			"--map", "Great Divide",
			"--seed", "7",
			"--ticks", "27000",
			"--gameplay", "modern",
			"--ai-player", "all=modern",
			"--report", repPath,
		)
		out, err := exec.Command(headlessBin, args...).CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("Great Divide seed 7 (%s) failed: %v\n%s", name, err, string(out))
		}
		raw, err := os.ReadFile(repPath)
		if err != nil {
			t.Fatalf("read report %s: %v", name, err)
		}
		var rep headless.Report
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatalf("unmarshal report %s: %v", name, err)
		}
		return rep
	}

	baseRep := runGD([]string{retailRoot}, "base.json")
	if !strings.HasPrefix(baseRep.StateHash, "partial-v1:") || len(baseRep.StateHash) != len("partial-v1:")+16 {
		t.Fatalf("Great Divide seed 7 state_hash = %q, want partial-v1:<16 hex>", baseRep.StateHash)
	}

	// Export stock gamedata/modern_ai.lua and mount it as an overlay; StateHash, CatalogHash, and Result must stay bit-identical.
	stockOverlay := filepath.Join(t.TempDir(), "stock_modern_ai")
	if out, err := exec.Command(convertBin, "--root", retailRoot, "--out", stockOverlay, "--only", "modern-ai").CombinedOutput(); err != nil {
		t.Fatalf("nanolathe-convert --only modern-ai failed: %v\n%s", err, string(out))
	}
	overlayRep := runGD([]string{retailRoot, stockOverlay}, "overlay.json")
	if overlayRep.StateHash != baseRep.StateHash || overlayRep.CatalogHash != baseRep.CatalogHash || overlayRep.Result != baseRep.Result {
		t.Fatalf("stock gamedata/modern_ai.lua overlay diverged from retail baseline:\nbase:    %+v\noverlay: %+v", baseRep, overlayRep)
	}
}
