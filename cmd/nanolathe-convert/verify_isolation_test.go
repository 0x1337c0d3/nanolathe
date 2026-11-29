package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyIgnoresPreExistingUnrelatedFilesInOutDir(t *testing.T) {
	root := writeSyntheticRoot(t, false)

	t.Run("full_verify_with_preexisting_extra_lua", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		if err := os.MkdirAll(filepath.Join(outDir, "units"), 0o755); err != nil {
			t.Fatal(err)
		}
		extra := `return { unitname = "EXTRA", name = "Stale", side = "ARM", objectname = "ARMCOM", maxdamage = 100 }`
		if err := os.WriteFile(filepath.Join(outDir, "units", "extra.lua"), []byte(extra), 0o644); err != nil {
			t.Fatal(err)
		}
		if code := runCLI([]string{"--root", root, "--out", outDir, "--verify"}); code != 0 {
			t.Fatalf("full --verify failed (%d) due to pre-existing unrelated outDir file", code)
		}
	})

	t.Run("selective_verify_weapons_with_stale_and_broken_other_family", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		if err := os.MkdirAll(filepath.Join(outDir, "units"), 0o755); err != nil {
			t.Fatal(err)
		}
		staleArmcom := `return { unitname = "ARMCOM", name = "Stale", side = "ARM", objectname = "ARMCOM", maxdamage = 99999 }`
		if err := os.WriteFile(filepath.Join(outDir, "units", "armcom.lua"), []byte(staleArmcom), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, "units", "broken.lua"), []byte("return { unitname = "), 0o644); err != nil {
			t.Fatal(err)
		}
		if code := runCLI([]string{"--root", root, "--out", outDir, "--only", "weapons/", "--verify"}); code != 0 {
			t.Fatalf("selective --only weapons/ --verify failed (%d) due to unrelated stale outDir file", code)
		}
	})

	t.Run("selective_verify_mod_manifest_with_broken_units_lua", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		if err := os.MkdirAll(filepath.Join(outDir, "units"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, "units", "broken.lua"), []byte("return { unitname = "), 0o644); err != nil {
			t.Fatal(err)
		}
		if code := runCLI([]string{"--root", root, "--out", outDir, "--only", "mod-manifest", "--verify"}); code != 0 {
			t.Fatalf("selective --only mod-manifest --verify failed (%d) due to unrelated broken outDir file", code)
		}
	})
}
