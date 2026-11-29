package ai

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestLoadProfileSupportsLuaAndRequiredSubmodules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ai"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ai", "helper.lua"), []byte(`return { kbot = 0.5 }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ai", "default.lua"), []byte(`
local h = require("ai/helper")
return {
	any = {
		weights = {
			{ "KBOT", h.kbot },
			{ "ARMPW", 0.5 },
		},
		limits = { ARMPW = 4 },
	},
	hard = {
		weights = { ARMCOM = 0.3 },
	},
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(dir, 1); err != nil {
		t.Fatal(err)
	}

	prof, err := LoadProfile(fs, "missing_falls_back")
	if err != nil {
		t.Fatalf("LoadProfile: %v", err)
	}
	if prof.Name() != "default" || prof.Plan != DifficultyHard {
		t.Fatalf("Name=%q Plan=%q, want default / hard", prof.Name(), prof.Plan)
	}
	if got := prof.allWeights[DifficultyAny]["armpw"]; got != 50 {
		t.Fatalf("any armpw weight = %d, want 50", got)
	}
	if got := prof.allLimits[DifficultyAny]["armpw"]; got != 4 {
		t.Fatalf("any armpw limit = %d, want 4", got)
	}

	prof.SetDifficulty(DifficultyAny)
	cat := &content.Catalog{
		Units: map[string]*content.UnitDef{
			"armpw": {DefinitionHeader: content.DefinitionHeader{CanonicalKey: "armpw"}, UnitDefID: 1, UnitName: "ARMPW", Category: "KBOT"},
		},
	}
	cats, err := content.CompileCategories(cat.Units)
	if err != nil {
		t.Fatalf("CompileCategories: %v", err)
	}
	cat.Categories = cats
	prof.ApplyUnitDefinitions(cat)
	// First KBOT (100 * 0.5 = 50), then ARMPW (50 * 0.5 = 25).
	if got := prof.Weight["armpw"]; got != 25 {
		t.Fatalf("applied catalog weight for ARMPW = %d, want 25 (50 * 0.5)", got)
	}
}
