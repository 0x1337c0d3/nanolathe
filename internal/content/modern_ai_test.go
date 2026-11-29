package content

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func modernAITestFS(t *testing.T, files map[string][]byte) *vfs.FS {
	t.Helper()
	fs := vfs.New()
	if len(files) == 0 {
		return fs
	}
	var af []vfs.ArchiveFile
	for path, data := range files {
		af = append(af, vfs.ArchiveFile{Path: path, Data: data})
	}
	var archive bytes.Buffer
	if err := vfs.WriteArchive(&archive, af, vfs.ArchiveWriteOptions{}); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	if _, err := fs.MountArchiveReader("mod.ufo", bytes.NewReader(archive.Bytes()), int64(archive.Len()), 1000, vfs.ArchiveOptions{}); err != nil {
		t.Fatalf("MountArchiveReader: %v", err)
	}
	return fs
}

func TestDefaultModernAIConfigIsStockDefault(t *testing.T) {
	cfg := DefaultModernAIConfig()
	if cfg == nil {
		t.Fatal("DefaultModernAIConfig returned nil")
	}
	if !cfg.IsStockDefault() {
		t.Fatal("DefaultModernAIConfig().IsStockDefault() = false, want true")
	}
	var nilCfg *ModernAIConfig
	if !nilCfg.IsStockDefault() {
		t.Fatal("(*ModernAIConfig)(nil).IsStockDefault() = false, want true")
	}
	if !cfg.Equal(nil) || !nilCfg.Equal(cfg) {
		t.Fatal("Equal should treat nil and DefaultModernAIConfig as equal")
	}
	// Verify exact stock Medium persona & param count.
	med := cfg.Personas.Medium
	if med.ThinkEvery != 30 || med.Reaction != 15 || med.APM != 60 || med.Burst != 8 ||
		med.Attention != 2 || med.Skill != 55 || med.Ambition != 80 {
		t.Fatalf("unexpected stock medium persona: %+v", med)
	}
	if len(cfg.Utility.Params) != 60 {
		t.Fatalf("utility.params count = %d, want 60", len(cfg.Utility.Params))
	}
	if len(cfg.Survival.Params) != 4 {
		t.Fatalf("survival.params count = %d, want 4", len(cfg.Survival.Params))
	}
	if len(cfg.Utility.Styles) != 7 {
		t.Fatalf("utility.styles count = %d, want 7", len(cfg.Utility.Styles))
	}
	if len(cfg.Tactics.Keys) != 25 {
		t.Fatalf("tactics.keys count = %d, want 25", len(cfg.Tactics.Keys))
	}
}

func TestModernAIRoundTripBinary(t *testing.T) {
	cfg := DefaultModernAIConfig()
	cfg.Personas.Medium.APM = 120
	cfg.UnitOverrides = []ModernAIUnitOverride{
		{
			Key:            "armpw",
			Ban:            false,
			AddRoleMask:    1 << 16,
			WeightPermille: 1500,
			DPSPermille:    1200,
		},
	}
	if cfg.IsStockDefault() {
		t.Fatal("modified config reported IsStockDefault == true")
	}
	encoded := EncodeModernAI(cfg)
	if len(encoded) > 16<<10 {
		t.Fatalf("encoded payload %d bytes unexpectedly large", len(encoded))
	}
	decoded, err := DecodeModernAI(encoded)
	if err != nil {
		t.Fatalf("DecodeModernAI: %v", err)
	}
	if !cfg.Equal(decoded) {
		t.Fatal("DecodeModernAI did not preserve config")
	}
}

func TestCompileModernAIVFSAndRequireTracking(t *testing.T) {
	fs := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": []byte(`
local tuning = require("ai/modern/tuning")
return {
	schema_version = 1,
	personas = {
		medium = { apm = tuning.medium_apm },
	},
	unit_overrides = {
		ARMCOM = { ban = true },
		ARMPW = {
			add_roles = { "scout" },
			weight_permille = 1500,
			dps_permille = 1250,
		},
	},
}
`),
		"ai/modern/tuning.lua": []byte(`return { medium_apm = 140 }`),
	})

	cfg, deps, err := compileModernAIWithDeps(fs)
	if err != nil {
		t.Fatalf("compileModernAIWithDeps: %v", err)
	}
	if cfg.Personas.Medium.APM != 140 {
		t.Fatalf("Personas.Medium.APM = %d, want 140", cfg.Personas.Medium.APM)
	}
	if len(cfg.UnitOverrides) != 2 {
		t.Fatalf("UnitOverrides = %+v, want 2 entries", cfg.UnitOverrides)
	}
	if cfg.UnitOverrides[0].Key != "armcom" || !cfg.UnitOverrides[0].Ban {
		t.Fatalf("first override = %+v, want armcom banned", cfg.UnitOverrides[0])
	}
	if cfg.UnitOverrides[1].Key != "armpw" || cfg.UnitOverrides[1].WeightPermille != 1500 || cfg.UnitOverrides[1].DPSPermille != 1250 {
		t.Fatalf("second override = %+v", cfg.UnitOverrides[1])
	}
	if len(deps) != 2 || deps[0] != "ai/modern/tuning.lua" || deps[1] != "gamedata/modern_ai.lua" {
		t.Fatalf("deps = %v, want [ai/modern/tuning.lua gamedata/modern_ai.lua]", deps)
	}
}

func TestCompileModernAIInvalidDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "range",
			src:  "return {\n  schema_version = 1,\n  personas = { easy = { skill = 999 } },\n}\n",
			want: "out of range",
		},
		{
			name: "unknown_field",
			src:  "return {\n  schema_version = 1,\n  unknown_section = 1,\n}\n",
			want: "unknown field",
		},
		{
			name: "bad_role",
			src:  "return {\n  schema_version = 1,\n  unit_overrides = { armpw = { add_roles = { \"notarole\" } } },\n}\n",
			want: "unknown role name",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := modernAITestFS(t, map[string][]byte{
				"gamedata/modern_ai.lua": []byte(tc.src),
			})
			_, _, err := compileModernAIWithDeps(fs)
			if err == nil {
				t.Fatal("expected compile error, got nil")
			}
			var lerr *luadata.Error
			if !errors.As(err, &lerr) {
				t.Fatalf("expected *luadata.Error, got %T (%v)", err, err)
			}
			msg := lerr.Error()
			if !strings.Contains(msg, tc.want) || !strings.Contains(msg, "gamedata/modern_ai.lua") {
				t.Fatalf("unexpected diagnostic:\n%s", msg)
			}
		})
	}
}

func TestCatalogHashAndCaptureWithModernAI(t *testing.T) {
	fsBase := vfs.New()
	stockCfg, deps, err := compileModernAIWithDeps(fsBase)
	if err != nil {
		t.Fatalf("compileModernAIWithDeps stock: %v", err)
	}
	if len(deps) != 0 || !stockCfg.IsStockDefault() {
		t.Fatalf("stock compile deps=%v isStock=%t", deps, stockCfg.IsStockDefault())
	}

	catBare := &Catalog{}
	catBare.Hash = catalogHash(catBare)
	catStock := catBare.WithModernAI(stockCfg)
	if catStock.Hash != catBare.Hash {
		t.Fatalf("stock default ModernAI changed Catalog.Hash: %s vs %s", catStock.Hash, catBare.Hash)
	}

	// Identical Lua file (same defaults) preserves Hash bit-for-bit.
	fsSame := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": EmbeddedModernAILua(),
	})
	sameCfg, sameDeps, err := compileModernAIWithDeps(fsSame)
	if err != nil {
		t.Fatalf("compileModernAIWithDeps same: %v", err)
	}
	if len(sameDeps) != 1 || !sameCfg.IsStockDefault() {
		t.Fatalf("same Lua deps=%v isStock=%t", sameDeps, sameCfg.IsStockDefault())
	}
	catSame := catBare.WithModernAI(sameCfg)
	catSame.modernAIDeps = sameDeps
	if catSame.Hash != catStock.Hash {
		t.Fatalf("stock-equivalent Lua changed Catalog.Hash: %s vs %s", catSame.Hash, catStock.Hash)
	}

	// Custom Lua changes Catalog.Hash.
	fsMod := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": []byte("return { schema_version = 1, personas = { medium = { apm = 120 } } }"),
	})
	modCfg, modDeps, err := compileModernAIWithDeps(fsMod)
	if err != nil {
		t.Fatalf("compileModernAIWithDeps custom: %v", err)
	}
	catMod := catBare.WithModernAI(modCfg)
	catMod.modernAIDeps = modDeps
	if catMod.Hash == catStock.Hash {
		t.Fatal("custom ModernAI did not change Catalog.Hash")
	}
	cloned := catMod.Clone()
	if cloned.Hash != catMod.Hash || !cloned.ModernAI.Equal(catMod.ModernAI) {
		t.Fatal("Clone did not preserve ModernAI and Hash")
	}

	// FreezeSimulationInputs emits AI family entry only when non-stock, and
	// checkCatalogCapture catches an uncaptured loose gamedata/modern_ai.lua mismatch.
	hasModernAIEntry := func(in *SimulationInputs) bool {
		for _, e := range in.Manifest() {
			if e.Family == SimulationFamilyAI && e.Key == "modern/config" {
				return true
			}
		}
		return false
	}

	srcStock, err := CaptureSimulationSources(fsBase, "")
	if err != nil {
		t.Fatalf("CaptureSimulationSources stock: %v", err)
	}
	inStock, err := FreezeSimulationInputs(srcStock, SimulationInputRequest{Catalog: catStock, ModernAI: true})
	if err != nil {
		t.Fatalf("FreezeSimulationInputs stock: %v", err)
	}
	if hasModernAIEntry(inStock) {
		t.Fatal("stock freeze unexpectedly emitted modern/config entry")
	}

	srcMismatch, err := CaptureSimulationSources(fsMod, "")
	if err != nil {
		t.Fatalf("CaptureSimulationSources mismatch: %v", err)
	}
	if _, err := FreezeSimulationInputs(srcMismatch, SimulationInputRequest{Catalog: catStock}); !errors.Is(err, ErrSimulationInputNotCaptured) {
		t.Fatalf("uncaptured modern_ai.lua error = %v, want ErrSimulationInputNotCaptured", err)
	}

	srcMod, err := CaptureSimulationSources(fsMod, "")
	if err != nil {
		t.Fatalf("CaptureSimulationSources mod: %v", err)
	}
	inMod, err := FreezeSimulationInputs(srcMod, SimulationInputRequest{Catalog: catMod})
	if err != nil {
		t.Fatalf("FreezeSimulationInputs custom: %v", err)
	}
	if !hasModernAIEntry(inMod) {
		t.Fatal("custom freeze did not emit modern/config entry")
	}
}
