//go:build retail

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/testsupport"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestRetailFullExportAndVerifyParity(t *testing.T) {
	root := testsupport.RetailRoot(t)
	outDir := filepath.Join(t.TempDir(), "retail-lua-bos")

	code := runCLI([]string{
		"--root", root,
		"--out", outDir,
		"--verify",
	})
	if code != 0 {
		t.Fatalf("retail full export + verify exited %d, want 0", code)
	}

	metaBytes, err := os.ReadFile(filepath.Join(outDir, modlibrary.MetadataFile))
	if err != nil {
		t.Fatalf("reading nanolathe-mod.json: %v", err)
	}
	meta, err := modlibrary.ParseMetadata(metaBytes)
	if err != nil {
		t.Fatalf("ParseMetadata: %v", err)
	}
	if meta.Schema != 2 || meta.ID == "" {
		t.Fatalf("unexpected retail export metadata: %+v", meta)
	}

	// Verify ARMFLASH guard: exported scripts/armflash.bos compiles cleanly.
	armflashBOS, err := os.ReadFile(filepath.Join(outDir, "scripts/armflash.bos"))
	if err != nil {
		t.Fatalf("reading scripts/armflash.bos: %v", err)
	}
	outFS := vfs.New()
	defer outFS.Close()
	if err := outFS.MountDirectory(outDir, 100); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bos.Compile(armflashBOS, "scripts/armflash.bos", outFS); err != nil {
		t.Fatalf("exported scripts/armflash.bos failed to compile: %v", err)
	}
}

func TestRetailSelectiveExportAndVerify(t *testing.T) {
	root := testsupport.RetailRoot(t)
	outDir := filepath.Join(t.TempDir(), "retail-selective")

	code := runCLI([]string{
		"--root", root,
		"--only", "modern-ai,units/armcom,scripts/armcom",
		"--out", outDir,
		"--verify",
	})
	if code != 0 {
		t.Fatalf("retail selective export + verify exited %d, want 0", code)
	}

	for _, rel := range []string{
		"nanolathe-mod.json",
		"gamedata/modern_ai.lua",
		"units/armcom.lua",
		"scripts/armcom.bos",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing selective retail export %s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outDir, "units/armsolar.lua")); !os.IsNotExist(err) {
		t.Fatal("selective export unexpectedly wrote units/armsolar.lua")
	}
	if data, err := os.ReadFile(filepath.Join(outDir, "units/armcom.lua")); err != nil || !strings.Contains(string(data), "return unit {") {
		t.Fatalf("unexpected units/armcom.lua content: err=%v", err)
	}
}
