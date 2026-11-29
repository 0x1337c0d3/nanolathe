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
		t.Fatal("no retail .cob files discovered in mounted VFS")
	}

	// Verify ARMFLASH HPI .cob wins over sibling HPI .bos while ARMFLASH stays valid.
	res, err := content.ResolveUnitScript(fs, "ARMFLASH")
	if err != nil {
		t.Fatalf("ResolveUnitScript(ARMFLASH): %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(res.LogicalPath), ".cob") {
		t.Fatalf("ARMFLASH retail HPI script should resolve .cob over .bos, got %q", res.LogicalPath)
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
	bin := buildCmdBinary(t, "./cmd/nanolathe-headless", "nanolathe-headless")
	repPath := filepath.Join(t.TempDir(), "great_divide_s7.json")
	cmd := exec.Command(bin,
		"--root", retailRoot,
		"--map", "Great Divide",
		"--seed", "7",
		"--ticks", "27000",
		"--gameplay", "modern",
		"--ai-player", "all=modern",
		"--report", repPath,
	)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
		t.Fatalf("Great Divide seed 7 failed: %v\n%s", err, string(out))
	}
	raw, err := os.ReadFile(repPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var rep headless.Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	const wantStateHash = "e658c98a9a8ffb3c"
	if rep.StateHash != wantStateHash {
		t.Fatalf("Great Divide seed 7 state_hash = %q, want %q", rep.StateHash, wantStateHash)
	}
}
