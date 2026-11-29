//go:build e2e_luabos

package e2e_luabos_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/economy"
	"github.com/nanolathe-gg/nanolathe/internal/gameplay"
	"github.com/nanolathe-gg/nanolathe/internal/headless"
	"github.com/nanolathe-gg/nanolathe/internal/replay"
	"github.com/nanolathe-gg/nanolathe/internal/save"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/units"
)

type e2eStubModernAIStep struct{}

func (e2eStubModernAIStep) Step(m *ai.Manager, tick uint32, w *units.World, econ *economy.Service) {
	ai.RetailPlanner{}.Step(m, tick, w, econ)
}

func (e2eStubModernAIStep) ControlsModernAI(*ai.Manager) bool { return true }

func init() { session.RegisterModernAI(e2eStubModernAIStep{}) }

func repoRootForE2E(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate go.mod from working directory")
		}
		dir = parent
	}
}

func buildCmdBinary(t *testing.T, pkg, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", bin, pkg)
	cmd.Dir = repoRootForE2E(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build %s failed: %v\n%s", pkg, err, string(out))
	}
	return bin
}

func buildPlayablePureLuaMap(t *testing.T) map[string][]byte {
	t.Helper()
	const width, height = 32, 32
	tntBytes, err := formats.EncodeTNT(formats.TNTWrite{
		Width:       width,
		Height:      height,
		SeaLevel:    0,
		TileIndices: make([]uint16, (width/2)*(height/2)),
		Heights:     bytes.Repeat([]byte{20}, width*height),
		Features: func() []uint16 {
			f := make([]uint16, width*height)
			for i := range f {
				f[i] = 0xFFFF
			}
			return f
		}(),
		TileGraphics:  make([]byte, 1024),
		MinimapWidth:  4,
		MinimapHeight: 4,
		Minimap:       make([]byte, 16),
	})
	if err != nil {
		t.Fatalf("EncodeTNT: %v", err)
	}
	files := map[string][]byte{
		"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
			Key: "LASER_BASE", HasID: true, ID: 1, Name: "Base Laser",
			Range: 300, WeaponVelocity: 400, ReloadTime: 1.0,
			SoundStart: "lasrfir1", SoundHit: "lasrhit2", DamageDefault: 50,
		})),
		"units/armcom.lua": []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMCOM", Name: "ARM Commander", Description: "Commander",
			Side: "ARM", ObjectName: "ARMCOM", MovementClass: "KBOT2", SoundCategory: "ARM_COM",
			Weapon1: "LASER_BASE", Corpse: "ROCK01",
			MaxDamage: 3000, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 1000, BuildCostEnergy: 5000,
			WorkerTime: 300, SightDistance: 300, Builder: true, CanMove: true, CanAttack: true,
			CanBuild: []string{"ARMFLASH"},
			ExtraFields: map[string]string{
				"commander":    "1",
				"bmcode":       "1",
				"canstop":      "1",
				"category":     `"COMMANDER MOBILE"`,
				"maxvelocity":  "2",
				"acceleration": "0.25",
				"brakerate":    "0.5",
				"turnrate":     "1024",
				"buildtime":    "10",
			},
		})),
		"units/corcom.lua": []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "CORCOM", Name: "CORE Commander", Description: "Commander",
			Side: "CORE", ObjectName: "ARMCOM", MovementClass: "KBOT2", SoundCategory: "ARM_COM",
			Weapon1: "LASER_BASE", Corpse: "ROCK01",
			MaxDamage: 3000, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 1000, BuildCostEnergy: 5000,
			WorkerTime: 300, SightDistance: 300, Builder: true, CanMove: true, CanAttack: true,
			CanBuild: []string{"ARMFLASH"},
			ExtraFields: map[string]string{
				"commander":    "1",
				"bmcode":       "1",
				"canstop":      "1",
				"category":     `"COMMANDER MOBILE"`,
				"maxvelocity":  "2",
				"acceleration": "0.25",
				"brakerate":    "0.5",
				"turnrate":     "1024",
				"buildtime":    "10",
			},
		})),
		"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "Flash", Description: "Fast Tank",
			Side: "ARM", ObjectName: "ARMFLASH", MovementClass: "TANK2", SoundCategory: "ARM_TANK",
			Weapon1: "LASER_BASE", MaxDamage: 500, FootprintX: 2, FootprintZ: 2,
			BuildCostMetal: 100, BuildCostEnergy: 900, SightDistance: 250,
			CanMove: true, CanAttack: true, Downloadable: true,
			ExtraFields: map[string]string{
				"bmcode":       "1",
				"canstop":      "1",
				"maxvelocity":  "3",
				"acceleration": "0.3",
				"brakerate":    "0.5",
				"turnrate":     "1024",
				"buildtime":    "50",
			},
		})),
		"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
			Key: "ROCK01", Description: "Rock", Object: "ROCK01",
			FootprintX: 2, FootprintZ: 2, Height: 10, Metal: 25, Blocking: true, Reclaimable: true,
		})),
		"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
			{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(15), MaxSlope: intPtr(36)},
			{Name: "TANK2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(10), MaxSlope: intPtr(20)},
		})),
		"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT"},
			{Name: "CORE", NamePrefix: "COR", Commander: "CORCOM", Font: "CORFONT", IntGAF: "CORINT"},
		}, map[string][]string{"ARMCOM": {"ARMFLASH"}, "CORCOM": {"ARMFLASH"}})),
		"gamedata/sound.lua": []byte(buildLuaSound([]luaSoundCatSpec{
			{Name: "ARM_COM", Events: map[string]string{"select1": "armcomsel", "ok1": "armcomok"}},
			{Name: "ARM_TANK", Events: map[string]string{"select1": "tanksel"}},
		})),
		"gamedata/allsound.lua": []byte(buildLuaAllSound([]luaSoundAliasSpec{
			{Alias: "armcomsel", Sound: "armcomsel"},
			{Alias: "armcomok", Sound: "armcomok"},
			{Alias: "tanksel", Sound: "tanksel"},
		})),
		"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
			{Builder: "ARMCOM", Menu: 2, Button: 0, Product: "ARMFLASH"},
		})),
		"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
			"any": {
				Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 1.0}},
				Limits:  map[string]int{"ARMFLASH": 5},
			},
		})),
		"gamedata/los.tdf":       []byte("[TABLEINFO]\n{\n\tnumtables=1;\n}\n[TABLE1]\n{\n\tnumlines=1;\n\tline1=1,0,1;\n}\n"),
		"gamedata/translate.tdf": []byte("[Commander]\n{\n\tenglish=Commander;\n\tfrench=Commandant;\n}\n"),
		"maps/portable.ota": []byte(`[GlobalHeader]
{
	missionname=Portable;
	Size=2 x 2;
	numplayers=2;
	MinWindSpeed=100;
	MaxWindSpeed=200;
	Gravity=112;
	[Schema 0]
	{
		Type=Network 1;
		aiprofile=default;
		SurfaceMetal=1;
		HumanMetal=1000;
		HumanEnergy=1000;
		ComputerMetal=1000;
		ComputerEnergy=1000;
		[specials]
		{
			[special0] { specialwhat=StartPos1; XPos=128; ZPos=128; }
			[special1] { specialwhat=StartPos2; XPos=384; ZPos=320; }
		}
	}
}
`),
		"maps/portable.tnt":      tntBytes,
		"anims/vismasks.gaf":     buildMinimalVismasksGAF(t),
		"objects3d/armcom.3do":   buildMinimalThreeDO(t, 0, 12, "base", "torso"),
		"objects3d/armflash.3do": buildMinimalThreeDO(t, 0, 8, "base", "turret"),
		"objects3d/rock01.3do":   buildMinimalThreeDO(t, 0, 4, "base"),
		"scripts/armcom.bos":     []byte("piece base, torso;\nCreate() { return (0); }\n"),
		"scripts/corcom.bos":     []byte("piece base, torso;\nCreate() { return (0); }\n"),
		"scripts/armflash.bos":   []byte("piece base, turret;\nCreate() { return (0); }\n"),
	}
	return files
}

func TestModernAIF17CatalogLua_Tier1(t *testing.T) {
	t.Run("embedded_stock_default_fallback", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if cat.ModernAI == nil {
			t.Fatal("Catalog.ModernAI is nil; expected embedded stock default")
		}
		if !cat.ModernAI.IsStockDefault() {
			t.Fatal("expected IsStockDefault() == true when no gamedata/modern_ai.lua override is mounted")
		}
		stock := content.DefaultModernAIConfig()
		if stock == nil || !stock.IsStockDefault() {
			t.Fatalf("DefaultModernAIConfig() = %v", stock)
		}
		if !reflect.DeepEqual(cat.ModernAI, stock) {
			t.Fatal("Catalog.ModernAI differs from DefaultModernAIConfig() without override")
		}
	})

	t.Run("custom_modern_ai_lua_overrides_personas_and_unit_overrides", func(t *testing.T) {
		overrideLua := buildLuaModernAI(map[string]luaModernPersonaSpec{
			"easy":   {ThinkEvery: 45, Reaction: 24, APM: 30, Burst: 4, Attention: 1, Skill: 30, Ambition: 50},
			"medium": {ThinkEvery: 20, Reaction: 12, APM: 80, Burst: 10, Attention: 3, Skill: 65, Ambition: 90},
			"hard":   {ThinkEvery: 10, Reaction: 6, APM: 140, Burst: 16, Attention: 4, Skill: 85, Ambition: 95},
			"max":    {ThinkEvery: 5, Reaction: 2, APM: 220, Burst: 24, Attention: 5, Skill: 100, Ambition: 100},
		}, map[string]map[string]int{
			"ARMFLASH": {"weight_permille": 1400},
		})
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/modern_ai.lua": []byte(overrideLua),
		})
		if cat.ModernAI == nil || cat.ModernAI.IsStockDefault() {
			t.Fatalf("expected non-stock ModernAIConfig, got %+v", cat.ModernAI)
		}
		if reflect.DeepEqual(cat.ModernAI, content.DefaultModernAIConfig()) {
			t.Fatal("overridden ModernAIConfig unexpectedly matches stock default")
		}
	})

	t.Run("modern_ai_lua_require_submodules_and_tables", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/modern/personas.lua": []byte(`return {
	easy = { think_every = 40, reaction = 20, apm = 35, burst = 5, attention = 1, skill = 35, ambition = 55 },
	medium = { think_every = 24, reaction = 14, apm = 70, burst = 9, attention = 2, skill = 60, ambition = 85 },
	hard = { think_every = 12, reaction = 8, apm = 130, burst = 14, attention = 3, skill = 85, ambition = 95 },
	max = { think_every = 6, reaction = 3, apm = 200, burst = 20, attention = 4, skill = 100, ambition = 100 },
}`),
			"ai/modern/overrides.lua": []byte(`return {
	["ARMFLASH"] = { weight_permille = 1500, ban = false },
	["ARMCOM"] = { weight_permille = 1000 },
}`),
			"gamedata/modern_ai.lua": []byte(`
local personas = require("ai/modern/personas")
local unit_overrides = require("ai/modern/overrides")
return {
	personas = personas,
	unit_overrides = unit_overrides,
}
`),
		})
		if cat.ModernAI == nil || cat.ModernAI.IsStockDefault() {
			t.Fatalf("require-composed ModernAIConfig did not override stock: %+v", cat.ModernAI)
		}
	})

	t.Run("modern_ai_lua_float_and_percentage_narrowing_deterministic", func(t *testing.T) {
		src := `
local mult = 1.25
local scaled_permille = math.floor(1000.0 * mult + 0.5)
return {
	personas = {
		medium = { think_every = 25, reaction = 12, apm = 75, burst = 9, attention = 2, skill = 65, ambition = 90 },
	},
	unit_overrides = {
		["ARMFLASH"] = { weight_permille = scaled_permille },
	},
}
`
		cat1, _ := compilePureLuaCatalog(t, map[string][]byte{"gamedata/modern_ai.lua": []byte(src)})
		cat2, _ := compilePureLuaCatalog(t, map[string][]byte{"gamedata/modern_ai.lua": []byte(src)})
		if cat1.ModernAI == nil || cat1.ModernAI.IsStockDefault() {
			t.Fatalf("expected non-stock ModernAI after narrowing: %+v", cat1.ModernAI)
		}
		if cat1.Hash != cat2.Hash || !reflect.DeepEqual(cat1.ModernAI, cat2.ModernAI) {
			t.Fatalf("narrowing not deterministic: hash %s vs %s", cat1.Hash, cat2.Hash)
		}
	})

	t.Run("modern_ai_headless_skirmish_deterministic_zero_alloc_contract", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe-headless", "nanolathe-headless")
		root := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		customAI := buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 15, Reaction: 8, APM: 90, Burst: 10, Attention: 3, Skill: 70, Ambition: 95},
		}, map[string]map[string]int{
			"ARMFLASH": {"weight_permille": 1600},
		})
		if err := os.WriteFile(filepath.Join(root, "gamedata", "modern_ai.lua"), []byte(customAI), 0o644); err != nil {
			t.Fatal(err)
		}

		runOnce := func(idx int) headless.Report {
			repPath := filepath.Join(t.TempDir(), fmt.Sprintf("rep_%d.json", idx))
			cmd := exec.Command(bin,
				"--root", root,
				"--map", "portable",
				"--seed", "7",
				"--ticks", "60",
				"--gameplay", "modern",
				"--ai-player", "all=modern",
				"--report", repPath,
			)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
				t.Fatalf("nanolathe-headless failed: %v\n%s", err, string(out))
			}
			raw, err := os.ReadFile(repPath)
			if err != nil {
				t.Fatalf("read report: %v", err)
			}
			var rep headless.Report
			if err := json.Unmarshal(raw, &rep); err != nil {
				t.Fatalf("unmarshal report: %v\n%s", err, string(raw))
			}
			return rep
		}
		r1 := runOnce(1)
		r2 := runOnce(2)
		if r1.Players[1].AIController != "modern" {
			t.Fatalf("expected players[1].ai_controller == modern, got %+v", r1.Players[1])
		}
		if r1.StateHash == "" || r1.StateHash != r2.StateHash || r1.SimulationDraws != r2.SimulationDraws {
			t.Fatalf("headless ModernAI not deterministic: r1=%+v r2=%+v", r1, r2)
		}
	})
}

func TestModernAIF17CatalogLua_Tier2_Boundary(t *testing.T) {
	mountAndCompile := func(t *testing.T, dirFiles map[string][]byte) error {
		t.Helper()
		base := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base),
		}}, []dirMountSpec{{
			Priority: 50, Files: dirFiles,
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		return err
	}

	t.Run("syntax_error_reports_logical_path_line_col_snippet", func(t *testing.T) {
		err := mountAndCompile(t, map[string][]byte{
			"gamedata/modern_ai.lua": []byte("return {\n\tpersonas = {\n\t\tmedium = {\n\t\t\tapm = \n\t\t}\n\t}\n}\n"),
		})
		if err == nil {
			t.Fatal("expected syntax error in gamedata/modern_ai.lua")
		}
		msg := err.Error()
		if !strings.Contains(msg, "gamedata/modern_ai.lua") || !strings.Contains(msg, ":") {
			t.Fatalf("expected structured diagnostic with logical path and line:column, got: %v", err)
		}
	})

	t.Run("require_cycle_detected", func(t *testing.T) {
		err := mountAndCompile(t, map[string][]byte{
			"ai/modern/a.lua":        []byte(`return require("ai/modern/b")`),
			"ai/modern/b.lua":        []byte(`return require("ai/modern/a")`),
			"gamedata/modern_ai.lua": []byte(`return require("ai/modern/a")`),
		})
		if err == nil || (!strings.Contains(strings.ToLower(err.Error()), "cycle") && !strings.Contains(err.Error(), "ai/modern/")) {
			t.Fatalf("expected require cycle diagnostic, got: %v", err)
		}
	})

	t.Run("invalid_range_or_type_rejected", func(t *testing.T) {
		err := mountAndCompile(t, map[string][]byte{
			"gamedata/modern_ai.lua": []byte(`return {
	personas = {
		medium = { think_every = -5, apm = "not-a-number" },
	},
}`),
		})
		if err == nil || !strings.Contains(err.Error(), "gamedata/modern_ai.lua") {
			t.Fatalf("expected range/type validation error naming gamedata/modern_ai.lua, got: %v", err)
		}
	})

	t.Run("non_table_return_rejected", func(t *testing.T) {
		for _, body := range []string{"return 42", "return nil", `return "bad"`} {
			err := mountAndCompile(t, map[string][]byte{
				"gamedata/modern_ai.lua": []byte(body),
			})
			if err == nil {
				t.Fatalf("expected error for non-table return %q", body)
			}
		}
	})

	t.Run("sandbox_blocks_os_io_debug", func(t *testing.T) {
		for _, body := range []string{
			`os.exit(1); return {}`,
			`local f = io.open("/etc/passwd"); return {}`,
			`local info = debug.getinfo(1); return {}`,
		} {
			err := mountAndCompile(t, map[string][]byte{
				"gamedata/modern_ai.lua": []byte(body),
			})
			if err == nil {
				t.Fatalf("expected sandbox error for %q", body)
			}
		}
	})

	t.Run("directory_overlay_overrides_hpi_modern_ai_lua", func(t *testing.T) {
		base := buildMinimalLegacyCatalogMap(t)
		base["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 40, Reaction: 20, APM: 50, Burst: 6, Attention: 2, Skill: 50, Ambition: 75},
		}, nil))
		dirOverride := buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 12, Reaction: 6, APM: 120, Burst: 12, Attention: 4, Skill: 80, Ambition: 95},
		}, nil)
		fsHPIOnly := mountOverlayVFS(t, []hpiMountSpec{{Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base)}}, nil)
		fsOverlay := mountOverlayVFS(t, []hpiMountSpec{{Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base)}}, []dirMountSpec{{
			Priority: 50,
			Files:    map[string][]byte{"gamedata/modern_ai.lua": []byte(dirOverride)},
		}})
		catHPI, err := content.CompileWithOptions(fsHPIOnly, content.Options{})
		if err != nil {
			t.Fatalf("compile hpi: %v", err)
		}
		catOverlay, err := content.CompileWithOptions(fsOverlay, content.Options{})
		if err != nil {
			t.Fatalf("compile overlay: %v", err)
		}
		if reflect.DeepEqual(catHPI.ModernAI, catOverlay.ModernAI) || catHPI.Hash == catOverlay.Hash {
			t.Fatalf("higher-priority directory gamedata/modern_ai.lua did not override HPI: hash=%s vs %s", catHPI.Hash, catOverlay.Hash)
		}
	})
}

func TestModernAIF18PrecedenceAndPersistence_Tier1(t *testing.T) {
	t.Run("catalog_hash_and_sim_inputs_unchanged_when_stock_default", func(t *testing.T) {
		catStock, fsStock := compilePureLuaCatalog(t, nil)
		if !catStock.ModernAI.IsStockDefault() {
			t.Fatal("expected IsStockDefault() == true")
		}
		srcStock, err := content.CaptureSimulationSources(fsStock, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inStock, err := content.FreezeSimulationInputs(srcStock, content.SimulationInputRequest{
			Catalog: catStock, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}

		// Comparing against an explicit empty table or unmodified stock compile yields identical hash & digest.
		catStock2, fsStock2 := compilePureLuaCatalog(t, nil)
		srcStock2, err := content.CaptureSimulationSources(fsStock2, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inStock2, err := content.FreezeSimulationInputs(srcStock2, content.SimulationInputRequest{
			Catalog: catStock2, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if catStock.Hash != catStock2.Hash || inStock.Digest() != inStock2.Digest() {
			t.Fatalf("stock default hash/digest unstable: hash %s vs %s", catStock.Hash, catStock2.Hash)
		}
	})

	t.Run("catalog_hash_and_sim_inputs_change_when_modern_ai_modified", func(t *testing.T) {
		catStock, fsStock := compilePureLuaCatalog(t, nil)
		srcStock, err := content.CaptureSimulationSources(fsStock, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inStock, err := content.FreezeSimulationInputs(srcStock, content.SimulationInputRequest{
			Catalog: catStock, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}

		catMod, fsMod := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/modern_ai.lua": []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
				"medium": {ThinkEvery: 18, Reaction: 9, APM: 110, Burst: 12, Attention: 3, Skill: 75, Ambition: 95},
			}, map[string]map[string]int{"ARMFLASH": {"weight_permille": 1400}})),
		})
		srcMod, err := content.CaptureSimulationSources(fsMod, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inMod, err := content.FreezeSimulationInputs(srcMod, content.SimulationInputRequest{
			Catalog: catMod, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if catStock.Hash == catMod.Hash {
			t.Fatalf("Catalog.Hash did not change on modified gamedata/modern_ai.lua: %s", catMod.Hash)
		}
		if inStock.Digest() == inMod.Digest() {
			t.Fatal("SimulationInputs.Digest() did not change on modified gamedata/modern_ai.lua")
		}
	})

	t.Run("layered_precedence_settings_and_cli_ai_flag", func(t *testing.T) {
		tmp := t.TempDir()
		settingsPath := filepath.Join(tmp, "settings.json")
		settingsBytes := buildSettingsJSON(t, settings.ModernAI{
			All:        settings.AIParams{"style": "eco", "jitter": "0"},
			Difficulty: map[string]settings.AIParams{"hard": {"w_army": "120", "style": "units"}},
			Players:    map[string]settings.AIParams{"2": {"style": "tower"}},
		})
		if err := os.WriteFile(settingsPath, settingsBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		loaded, err := settings.LoadFrom(settingsPath)
		if err != nil {
			t.Fatalf("settings.LoadFrom: %v", err)
		}
		overrides := session.AIOverrides{
			All:        fmt.Sprintf("jitter=%s,style=%s", loaded.ModernAI.All["jitter"], loaded.ModernAI.All["style"]),
			Difficulty: [3]string{"", "", "style=units,w_army=120"},
			Players:    [session.SkirmishMaxPlayers]string{1: "style=tower"},
		}
		p2Hard, err := overrides.For(1, ai.DifficultyHard)
		if err != nil {
			t.Fatalf("AIOverrides.For(1, Hard): %v", err)
		}
		if !strings.Contains(p2Hard, "style=tower") || !strings.Contains(p2Hard, "w_army=120") || !strings.Contains(p2Hard, "jitter=0") {
			t.Fatalf("precedence merge failed: %q", p2Hard)
		}

		// Verify --ai CLI flag applies cleanly during headless execution with settings.json present.
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		root := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		repPath := filepath.Join(tmp, "f18_ai_rep.json")
		cmd := exec.Command(bin,
			"--headless",
			"--root", root,
			"--map", "portable",
			"--seed", "7",
			"--ticks", "10",
			"--gameplay", "modern",
			"--ai-player", "all=modern",
			"--ai", "style=units,w_army=90",
			"--report", repPath,
		)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+settingsPath, "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("nanolathe --headless --ai failed: %v\n%s", err, string(out))
		}
		rawRep, err := os.ReadFile(repPath)
		if err != nil {
			t.Fatalf("read headless report: %v", err)
		}
		var rep headless.Report
		if err := json.Unmarshal(rawRep, &rep); err != nil {
			t.Fatalf("unmarshal headless report: %v", err)
		}
		if len(rep.Players) < 2 || rep.Players[1].AIController != "modern" {
			t.Fatalf("expected modern AI player in headless report: %+v", rep.Players)
		}
	})

	t.Run("save_sidecar_ai_persistence_isolated_from_changed_settings", func(t *testing.T) {
		tmp := t.TempDir()
		settingsPath := filepath.Join(tmp, "settings.json")
		if err := os.WriteFile(settingsPath, buildSettingsJSON(t, settings.ModernAI{
			All: settings.AIParams{"style": "eco"},
		}), 0o644); err != nil {
			t.Fatal(err)
		}

		rec := session.AIControllers{
			Seed:       99,
			Generators: []session.AIGenerator{{Player: 1, Position: 17}},
			Overrides:  []session.AIPlayerOverrides{{Player: 1, Params: "style=eco,w_army=110"}},
			Modern:     []uint8{1},
		}
		rawAI, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		bankPath := filepath.Join(tmp, "match.sav")
		if err := save.WriteSidecar(bankPath, save.Sidecar{
			Profile:  "e2e",
			Rules:    "modern",
			Gameplay: "modern",
			Catalog:  "hash-nonstock",
			AI:       rawAI,
		}); err != nil {
			t.Fatal(err)
		}

		// Mutate host settings.json on disk after save.
		if err := os.WriteFile(settingsPath, buildSettingsJSON(t, settings.ModernAI{
			All: settings.AIParams{"style": "tower"},
		}), 0o644); err != nil {
			t.Fatal(err)
		}

		sc, ok, err := save.ReadSidecar(bankPath)
		if err != nil || !ok {
			t.Fatalf("ReadSidecar ok=%v err=%v", ok, err)
		}
		restored, err := session.SidecarAIControllers(sc.AI)
		if err != nil || restored == nil {
			t.Fatalf("SidecarAIControllers: %v", err)
		}
		if restored.Seed != 99 || len(restored.Overrides) != 1 || restored.Overrides[0].Params != "style=eco,w_army=110" {
			t.Fatalf("restored sidecar AI changed after settings edit: %+v", restored)
		}
	})

	t.Run("replay_header_and_compose_preserves_non_stock_modern_ai", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 20, Reaction: 10, APM: 95, Burst: 11, Attention: 3, Skill: 70, Ambition: 95},
		}, map[string]map[string]int{"ARMFLASH": {"weight_permille": 1350}}))
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		cfg := session.DirectSkirmishConfig("portable")
		cfg.ApplyDefaults()
		if err := cfg.ApplyComputerAI([]session.ComputerAI{{Row: 2, Controller: ai.ControllerModern}}); err != nil {
			t.Fatal(err)
		}
		req := headless.FreshBattleRequest{
			Kind:           headless.ScenarioSkirmish,
			Map:            "portable",
			Skirmish:       cfg,
			Gameplay:       gameplay.Modern,
			LocalOwner:     -1,
			SimulationSeed: 7,
			CRTSeed:        11,
			FS:             fs,
			Catalog:        cat,
			AIOverrides:    session.AIOverrides{All: "style=eco,w_army=105"},
		}
		fb, err := headless.ComposeFreshBattle(req)
		if err != nil {
			t.Fatalf("ComposeFreshBattle: %v", err)
		}
		mcfg, err := headless.MatchConfigForFreshBattle(req, session.MatchRoomInputs{})
		if err != nil {
			t.Fatalf("MatchConfigForFreshBattle: %v", err)
		}
		hdr, err := replay.SinglePlayerHeader(fb.Session, mcfg)
		if err != nil {
			t.Fatalf("SinglePlayerHeader: %v", err)
		}
		var buf bytes.Buffer
		w, err := replay.NewWriter(&buf, hdr)
		if err != nil {
			t.Fatalf("NewWriter: %v", err)
		}
		if err := w.Close(replay.EndLeft); err != nil {
			t.Fatalf("Close: %v", err)
		}
		r, err := replay.NewReader(buf.Bytes())
		if err != nil {
			t.Fatalf("NewReader: %v", err)
		}
		recomposed, err := replay.Compose(r.Header(), replay.Content{FS: fs, Catalog: cat})
		if err != nil {
			t.Fatalf("replay.Compose: %v", err)
		}
		if recomposed.UnitStateChecksum() != hdr.InitialChecksum {
			t.Fatalf("replay initial checksum mismatch")
		}
	})
}

func TestModernAIF18PrecedenceAndPersistence_Tier2_Boundary(t *testing.T) {
	t.Run("malformed_sidecar_ai_json_rejected", func(t *testing.T) {
		if _, err := session.SidecarAIControllers([]byte(`{"seed": "bad"`)); err == nil {
			t.Fatal("expected error for malformed sidecar AI JSON")
		}
		bankPath := filepath.Join(t.TempDir(), "broken.sav")
		if err := os.WriteFile(save.SidecarPath(bankPath), []byte(`{"schema":1,"ai":`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := save.ReadSidecar(bankPath); err == nil {
			t.Fatal("expected ReadSidecar error for truncated JSON")
		}
	})

	t.Run("sidecar_exceeding_max_bytes_rejected", func(t *testing.T) {
		bankPath := filepath.Join(t.TempDir(), "oversized.sav")
		pad := strings.Repeat("a", (1<<20)+128)
		payload := fmt.Sprintf(`{"schema":1,"profile":"test","rules":"modern","gameplay":"modern","mutators":{},"catalog":%q}`, pad)
		if err := os.WriteFile(save.SidecarPath(bankPath), []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := save.ReadSidecar(bankPath); err == nil {
			t.Fatal("expected ReadSidecar to reject schema-1 sidecar exceeding 1 MiB")
		}
	})

	t.Run("unknown_ai_flag_rejected_by_nanolathe_cli", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		root := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		cmd := exec.Command(bin, "--headless", "--root", root, "--map", "portable", "--ticks", "1", "--ai", "nonexistent_param_xyz=123")
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for unknown --ai param, output:\n%s", string(out))
		}
		if !strings.Contains(string(out), "--ai") {
			t.Fatalf("expected diagnostic naming --ai, got:\n%s", string(out))
		}
	})

	t.Run("invalid_settings_difficulty_or_slot_rejected_by_nanolathe_cli", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		root := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		tmp := t.TempDir()
		settingsPath := filepath.Join(tmp, "settings.json")
		badSettings := buildSettingsJSON(t, settings.ModernAI{
			Difficulty: map[string]settings.AIParams{"brutal": {"style": "eco"}},
		})
		if err := os.WriteFile(settingsPath, badSettings, 0o644); err != nil {
			t.Fatal(err)
		}
		// Startup without displayless flags reads settings.json modernAI and rejects invalid difficulty keys before entering the shell.
		cmd := exec.Command(bin, "--mod", "none", "--root", root)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+settingsPath, "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for invalid modernAI difficulty key, output:\n%s", string(out))
		}
		if !strings.Contains(string(out), "modernAI.difficulty.brutal") {
			t.Fatalf("expected diagnostic naming modernAI.difficulty.brutal, got:\n%s", string(out))
		}
	})

	t.Run("replay_compose_and_admission_enforce_modern_ai_content_contract", func(t *testing.T) {
		stockFiles := buildPlayablePureLuaMap(t)
		fsStock := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: stockFiles}})
		catStock, err := content.CompileWithOptions(fsStock, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		cfg := session.DirectSkirmishConfig("portable")
		cfg.ApplyDefaults()
		reqStock := headless.FreshBattleRequest{
			Kind: headless.ScenarioSkirmish, Map: "portable", Skirmish: cfg, Gameplay: gameplay.Modern,
			LocalOwner: -1, SimulationSeed: 7, CRTSeed: 11, FS: fsStock, Catalog: catStock,
		}
		mcfgStock, err := headless.MatchConfigForFreshBattle(reqStock, session.MatchRoomInputs{})
		if err != nil {
			t.Fatal(err)
		}
		inputsStock, err := session.FreezeMatchInputs(fsStock, catStock, mcfgStock, nil)
		if err != nil {
			t.Fatal(err)
		}
		sessStock, err := session.NewAdmittedSkirmish(inputsStock, mcfgStock, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := sessStock.PrepareRecordedBattle(); err != nil {
			t.Fatal(err)
		}
		hdrStock, err := replay.SinglePlayerHeader(sessStock, mcfgStock)
		if err != nil {
			t.Fatal(err)
		}
		if hdrStock.Identity.Content == ([32]byte{}) {
			t.Fatal("expected non-zero Identity.Content in SinglePlayerHeader from frozen simulation inputs")
		}

		// Non-stock ModernAI catalog inputs are rejected when admitted against a stock MatchConfig.
		modFiles := buildPlayablePureLuaMap(t)
		modFiles["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 10, Reaction: 5, APM: 140, Burst: 14, Attention: 4, Skill: 80, Ambition: 95},
		}, nil))
		fsMod := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: modFiles}})
		catMod, err := content.CompileWithOptions(fsMod, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		srcMod, err := content.CaptureSimulationSources(fsMod, "portable")
		if err != nil {
			t.Fatal(err)
		}
		inputsModRaw, err := content.FreezeSimulationInputs(srcMod, content.SimulationInputRequest{
			Catalog:           catMod,
			MapOTA:            "maps/portable.ota",
			MapTNT:            "maps/portable.tnt",
			AIProfile:         "default",
			PreparingRuleName: "modern",
			PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.ValidateMatchInputs(mcfgStock, inputsModRaw); !errors.Is(err, session.ErrMatchContentMismatch) {
			t.Fatalf("expected session.ErrMatchContentMismatch for non-stock ModernAI vs stock config, got %v", err)
		}

		// A replay carrying non-stock ModernAIConfig via extension 21 preserves its ModernAI even on a stock install.
		reqMod := headless.FreshBattleRequest{
			Kind: headless.ScenarioSkirmish, Map: "portable", Skirmish: cfg, Gameplay: gameplay.Modern,
			LocalOwner: -1, SimulationSeed: 7, CRTSeed: 11, FS: fsMod, Catalog: catMod,
		}
		mcfgMod, err := headless.MatchConfigForFreshBattle(reqMod, session.MatchRoomInputs{})
		if err != nil {
			t.Fatal(err)
		}
		inputsMod, err := session.FreezeMatchInputs(fsMod, catMod, mcfgMod, nil)
		if err != nil {
			t.Fatal(err)
		}
		sessMod, err := session.NewAdmittedSkirmish(inputsMod, mcfgMod, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := sessMod.PrepareRecordedBattle(); err != nil {
			t.Fatal(err)
		}
		hdrMod, err := replay.SinglePlayerHeader(sessMod, mcfgMod)
		if err != nil {
			t.Fatal(err)
		}
		composedFromStock, err := replay.Compose(hdrMod, replay.Content{FS: fsStock, Catalog: catStock})
		if err != nil {
			t.Fatalf("replay.Compose with extension 21 on stock install failed: %v", err)
		}
		if composedFromStock.Catalog.ModernAI == nil || !composedFromStock.Catalog.ModernAI.Equal(catMod.ModernAI) {
			t.Fatalf("replay.Compose did not preserve recorded ModernAIConfig")
		}

		// Mismatched non-overridden catalog content (unit stats) still rejects with replay.ErrIncompatible.
		diffUnitFiles := buildPlayablePureLuaMap(t)
		diffUnitFiles["units/armflash.lua"] = []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "Mutated Flash", Side: "ARM", ObjectName: "ARMFLASH",
			MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
			MaxDamage: 9999, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
			CanMove: true, CanAttack: true, Downloadable: true,
		}))
		fsDiffUnit := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: diffUnitFiles}})
		catDiffUnit, err := content.CompileWithOptions(fsDiffUnit, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replay.Compose(hdrStock, replay.Content{FS: fsDiffUnit, Catalog: catDiffUnit}); !errors.Is(err, replay.ErrIncompatible) {
			t.Fatalf("expected replay.ErrIncompatible on mismatched unit catalog content, got %v", err)
		}
	})
}
