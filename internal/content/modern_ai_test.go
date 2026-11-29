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
	// WithModernAI clears stale modernAIDeps when installing an external config.
	if swapped := catMod.WithModernAI(stockCfg); len(swapped.modernAIDeps) != 0 {
		t.Fatalf("WithModernAI retained modernAIDeps: %v", swapped.modernAIDeps)
	}
}

func TestCompileModernAIValidatesCrossReferencesAndDivisors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "missing_default_style",
			src: `return {
				schema_version = 1,
				utility = {
					styles = {
						{ name = "onlyone", weight = 0, doc = "zero weight", mods = {}, lead = {0,0,0,0,0}, att_lag = 0, fam_tilt = {kbot=0,vehicle=0,air=0,ship=0} },
					},
				},
			}`,
			want: "variety_defaults.style",
		},
		{
			name: "random_style_zero_total_weight",
			src: `return {
				schema_version = 1,
				utility = {
					variety_defaults = { style = "random" },
					styles = {
						{ name = "onlyone", weight = 0, doc = "zero weight", mods = {}, lead = {0,0,0,0,0}, att_lag = 0, fam_tilt = {kbot=0,vehicle=0,air=0,ship=0} },
					},
				},
			}`,
			want: "total weight",
		},
		{
			name: "missing_default_personality_empty_archetypes",
			src: `return {
				schema_version = 1,
				utility = {
					variety_defaults = { personality = "rusher" },
					personalities = { archetypes = {} },
				},
			}`,
			want: "archetypes must not be empty",
		},
		{
			name: "empty_tactics_keys",
			src: `return {
				schema_version = 1,
				tactics = { keys = {} },
			}`,
			want: "tactics.keys must not be empty",
		},
		{
			name: "def_cross_zero",
			src: `return {
				schema_version = 1,
				utility = { defense_plan = { def_cross = 0 } },
			}`,
			want: "out of range",
		},
		{
			name: "repulse_ticks_zero",
			src: `return {
				schema_version = 1,
				tactics = { squad = { repulse_ticks = 0 } },
			}`,
			want: "out of range",
		},
		{
			name: "survival_defaults_invalid_style",
			src: `return {
				schema_version = 1,
				survival = { defaults = { style = "missing_style" } },
			}`,
			want: "survival.defaults",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := modernAITestFS(t, map[string][]byte{
				"gamedata/modern_ai.lua": []byte(tc.src),
			})
			_, err := CompileModernAI(fs)
			if err == nil {
				t.Fatalf("CompileModernAI succeeded for %s, want error", tc.name)
			}
			var lerr *luadata.Error
			if !errors.As(err, &lerr) {
				t.Fatalf("expected *luadata.Error, got %T (%v)", err, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}

	// Sync Opening.OpenReclaimW and VarietyDefaults.OpenReclaim when only one is set.
	fsOpen := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": []byte(`return { schema_version = 1, utility = { opening = { open_reclaim_w = 135 } } }`),
	})
	cfgOpen, err := CompileModernAI(fsOpen)
	if err != nil {
		t.Fatalf("CompileModernAI opening sync: %v", err)
	}
	if cfgOpen.Utility.Opening.OpenReclaimW != 135 || cfgOpen.Utility.VarietyDefaults.OpenReclaim != 135 {
		t.Fatalf("OpenReclaim sync failed: Opening=%d VarietyDefaults=%d", cfgOpen.Utility.Opening.OpenReclaimW, cfgOpen.Utility.VarietyDefaults.OpenReclaim)
	}
	fsVar := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": []byte(`return { schema_version = 1, utility = { variety_defaults = { open_reclaim = 175 } } }`),
	})
	cfgVar, err := CompileModernAI(fsVar)
	if err != nil {
		t.Fatalf("CompileModernAI variety sync: %v", err)
	}
	if cfgVar.Utility.Opening.OpenReclaimW != 175 || cfgVar.Utility.VarietyDefaults.OpenReclaim != 175 {
		t.Fatalf("VarietyDefaults OpenReclaim sync failed: Opening=%d VarietyDefaults=%d", cfgVar.Utility.Opening.OpenReclaimW, cfgVar.Utility.VarietyDefaults.OpenReclaim)
	}
}

func TestModernAIConfigValidateRejectsCorruptStructs(t *testing.T) {
	mutators := []struct {
		name string
		fn   func(*ModernAIConfig)
	}{
		{"schema_version", func(c *ModernAIConfig) { c.SchemaVersion = 99 }},
		{"empty_styles", func(c *ModernAIConfig) { c.Utility.Styles = nil }},
		{"trait_max_zero", func(c *ModernAIConfig) { c.Utility.Personalities.TraitMax = 0 }},
		{"params_len", func(c *ModernAIConfig) { c.Utility.Params = c.Utility.Params[:10] }},
		{"params_bad_name", func(c *ModernAIConfig) { c.Utility.Params[0].Name = "bogus" }},
		{"survival_params_len", func(c *ModernAIConfig) { c.Survival.Params = c.Survival.Params[:2] }},
		{"missing_default_style", func(c *ModernAIConfig) { c.Utility.VarietyDefaults.Style = "ghost" }},
		{"missing_default_pers", func(c *ModernAIConfig) { c.Utility.VarietyDefaults.Personality = "ghost" }},
		{"repulse_ticks_zero", func(c *ModernAIConfig) { c.Tactics.Squad.RepulseTicks = 0 }},
		{"def_cross_zero", func(c *ModernAIConfig) { c.Utility.DefensePlan.DefCross = 0 }},
		{"open_clear_picks_65", func(c *ModernAIConfig) { c.Utility.Opening.OpenClearPicks = 65 }},
		{"open_recent_n_129", func(c *ModernAIConfig) { c.Utility.Opening.OpenRecentN = 129 }},
		{"gates_trips_1025", func(c *ModernAIConfig) { c.Utility.Gates.Trips = 1025 }},
		{"gates_groups_1025", func(c *ModernAIConfig) { c.Utility.Gates.Groups = 1025 }},
		{"survival_defaults_bad", func(c *ModernAIConfig) {
			c.Survival.Defaults = append(c.Survival.Defaults, ModernAIKV{Key: "w_army", Value: "99999"})
		}},
	}
	for _, tc := range mutators {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultModernAIConfig()
			tc.fn(cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("Validate() succeeded for %s, want error", tc.name)
			}
		})
	}
}

func TestModernAIDiagnosticThroughRecordingFSIncludesProvidersAndSnippet(t *testing.T) {
	src := "return {\n\tschema_version = 1,\n\tpersonas = { medium = { apm = \"bad\" } },\n}\n"
	fs := modernAITestFS(t, map[string][]byte{
		"gamedata/modern_ai.lua": []byte(src),
	})
	rec := newRecordingFS(fs)
	_, _, err := compileModernAIWithDeps(rec)
	if err == nil {
		t.Fatal("expected error for non-integer apm")
	}
	var lerr *luadata.Error
	if !errors.As(err, &lerr) {
		t.Fatalf("expected *luadata.Error, got %T (%v)", err, err)
	}
	text := err.Error()
	for _, want := range []string{"gamedata/modern_ai.lua", "providers searched [", "3:", `apm = "bad"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("modern_ai diagnostic %q missing %q", text, want)
		}
	}
	if len(rec.ProviderIDs()) == 0 {
		t.Fatal("recordingFS.ProviderIDs() returned empty slice for non-empty vfs.FS")
	}
}
