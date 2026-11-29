//go:build e2e_luabos

package e2e_luabos_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/gameplay"
	"github.com/nanolathe-gg/nanolathe/internal/headless"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/replay"
	"github.com/nanolathe-gg/nanolathe/internal/save"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

func TestPairwiseCrossFeature_Tier3(t *testing.T) {
	t.Run("P01_F1_F8_luadata_closures_with_units_lua", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armflash.lua": []byte(`
local function scaled(base, mult)
	return base * mult
end
return {
	unitname = "ARMFLASH",
	name = "Computed Flash",
	side = "ARM",
	objectname = "ARMFLASH",
	movementclass = "TANK2",
	soundcategory = "ARM_TANK",
	weapon1 = "LASER_BASE",
	maxdamage = scaled(250, 3),
	footprintx = 2,
	footprintz = 2,
	buildcostmetal = scaled(50, 3),
	buildcostenergy = 900,
	canmove = 1,
	canattack = 1,
	downloadable = 1,
}
`),
		})
		u := cat.Units["armflash"]
		if u == nil || u.MaxDamage != 750 || u.BuildCostMetal != 150 {
			t.Fatalf("computed unit fields unexpected: %+v", u)
		}
	})

	t.Run("P02_F2_F9_ordered_table_with_weapons_lua_id_overwrite", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(buildLuaWeaponsFile(
				luaWeaponSpec{Key: "WPN_FIRST", HasID: true, ID: 1, Name: "First", Range: 120, DamageDefault: 10, DamageOverrides: map[string]int{"ARMCOM": 88}},
				luaWeaponSpec{Key: "LASER_BASE", HasID: true, ID: 1, Name: "Second", Range: 420, DamageDefault: 55},
			)),
		})
		w := cat.Weapons["laser_base"]
		if w == nil || w.Range != 420 {
			t.Fatalf("second weapon did not win slot: %+v", w)
		}
		if dmg, ok := w.DamageOverride("ARMCOM"); !ok || dmg != 88 {
			t.Fatalf("ordered damage override lost: dmg=%d ok=%v", dmg, ok)
		}
	})

	t.Run("P03_F3_F8_F9_numeric_portability_float_literals_in_unit_and_weapon", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(`
local rate = 1.5 + 0.5
return {
	LASER_BASE = {
		id = 1,
		name = "Portable Laser",
		range = 320,
		weaponvelocity = 400,
		reloadtime = rate,
		damage = { default = math.floor(33.9) },
	},
}
`),
			"units/armflash.lua": []byte(`
return {
	unitname = "ARMFLASH",
	name = "Flash",
	side = "ARM",
	objectname = "ARMFLASH",
	movementclass = "TANK2",
	soundcategory = "ARM_TANK",
	weapon1 = "LASER_BASE",
	maxdamage = math.floor(123.7),
	footprintx = 2,
	footprintz = 2,
	buildcostmetal = 100,
	buildcostenergy = 900,
	canmove = 1,
	canattack = 1,
	downloadable = 1,
}
`),
		})
		if cat.Units["armflash"].MaxDamage != 123 || cat.Weapons["laser_base"].DamageDefault != 33 {
			t.Fatalf("numeric narrowing mismatch: unit=%d weapon=%d", cat.Units["armflash"].MaxDamage, cat.Weapons["laser_base"].DamageDefault)
		}
	})

	t.Run("P04_F4_F8_require_shared_template_in_units_lua", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/shared/tank_base.lua": []byte(`return {
	side = "ARM",
	movementclass = "TANK2",
	soundcategory = "ARM_TANK",
	weapon1 = "LASER_BASE",
	footprintx = 2,
	footprintz = 2,
	canmove = 1,
	canattack = 1,
	downloadable = 1,
}`),
			"units/armflash.lua": []byte(`
local base = require("units/shared/tank_base")
local u = {}
for k, v in pairs(base) do u[k] = v end
u.unitname = "ARMFLASH"
u.name = "Inherited Flash"
u.objectname = "ARMFLASH"
u.maxdamage = 620
u.buildcostmetal = 110
u.buildcostenergy = 950
return u
`),
		})
		if cat.Units["armflash"].Name != "Inherited Flash" || cat.Units["armflash"].MaxDamage != 620 {
			t.Fatalf("require-inherited unit wrong: %+v", cat.Units["armflash"])
		}
	})

	t.Run("P05_F4_F17_require_cycle_in_modern_ai_lua_rejected", func(t *testing.T) {
		base := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base)}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"ai/modern/x.lua":        []byte(`return require("ai/modern/y")`),
				"ai/modern/y.lua":        []byte(`return require("ai/modern/x")`),
				"gamedata/modern_ai.lua": []byte(`return require("ai/modern/x")`),
			},
		}})
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected require cycle error in gamedata/modern_ai.lua")
		}
	})

	t.Run("P06_F5_F6_decompile_compile_encode_vm_parity", func(t *testing.T) {
		raw := buildCOBBytes(cobBuildSpec{
			Statics:       1,
			Scripts:       []string{"Create", "AimPrimary"},
			ScriptIndexes: []uint32{0, 7},
			Pieces:        []string{"base", "turret"},
			Code: []uint32{
				// 0..6: Create()
				cobOpPushConst, 11,
				cobOpPopStatic, 0,
				cobOpPushConst, 0,
				cobOpReturn,
				// 7..12: AimPrimary(heading, pitch)
				cobOpPushStatic, 0,
				cobOpPushConst, 5,
				cobOpAdd,
				cobOpReturn,
			},
		})
		orig, err := cob.Load(raw)
		if err != nil {
			t.Fatal(err)
		}
		bosSrc, err := bos.Decompile(orig)
		if err != nil {
			t.Fatal(err)
		}
		recompiled, packed, err := bos.Compile([]byte(bosSrc), "scripts/roundtrip.bos", nil)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := cob.Encode(recompiled)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(packed, encoded) {
			t.Fatalf("bos.Compile packed bytes differ from cob.Encode")
		}
		vm := cob.NewVM(recompiled)
		if !vm.StartByName("Create", nil) {
			t.Fatal("StartByName(Create) failed")
		}
		tidCreate := vm.LastStartedThread()
		vm.Drain(1)
		if ret, ok := vm.ConsumeReturn(tidCreate); !ok || ret != 0 {
			t.Fatalf("Create() = %d (ok=%v), want 0", ret, ok)
		}
		if !vm.StartByName("AimPrimary", []int32{0, 0}) {
			t.Fatal("StartByName(AimPrimary) failed")
		}
		tidAim := vm.LastStartedThread()
		vm.Drain(1)
		if ret, ok := vm.ConsumeReturn(tidAim); !ok || ret != 16 {
			t.Fatalf("VM execution after decompile->compile returned %d (ok=%v), want 16", ret, ok)
		}
	})

	t.Run("P07_F6_F7_bos_include_header_overlay_precedence", func(t *testing.T) {
		base := buildMinimalLegacyCatalogMap(t)
		base["scripts/headers/vals.h"] = []byte("#define RET_VAL 10\n")
		fs := mountOverlayVFS(t, []hpiMountSpec{{Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base)}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"scripts/headers/vals.h": []byte("#define RET_VAL 77\n"),
				"scripts/armcom.bos":     []byte("#include \"headers/vals.h\"\npiece base, torso;\nCreate() { return (RET_VAL); }\n"),
			},
		}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if got := runScriptAndCaptureReturn(t, cat.Units["armcom"].Script, "Create"); got != 77 {
			t.Fatalf("Create() returned %d, want 77 from directory header override", got)
		}
	})

	t.Run("P08_F7_F8_armflash_hpi_cob_beats_bos_with_unit_lua_override", func(t *testing.T) {
		base := buildMinimalLegacyCatalogMap(t)
		base["scripts/armflash.cob"] = buildCOBBytes(cobBuildSpec{
			Scripts: []string{"Create"}, ScriptIndexes: []uint32{0}, Pieces: []string{"base", "turret"},
			Code: []uint32{cobOpPushConst, 33, cobOpReturn},
		})
		base["scripts/armflash.bos"] = []byte("piece base, turret;\nCreate() { return (99); }\n")
		fs := mountOverlayVFS(t, []hpiMountSpec{{Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base)}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
					UnitName: "ARMFLASH", Name: "ARMFLASH Lua", Side: "ARM", ObjectName: "ARMFLASH",
					MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
					MaxDamage: 610, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
					CanMove: true, CanAttack: true, Downloadable: true,
				})),
			},
		}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if cat.Units["armflash"].MaxDamage != 610 {
			t.Fatal("units/armflash.lua did not override")
		}
		if got := runScriptAndCaptureReturn(t, cat.Units["armflash"].Script, "Create"); got != 33 {
			t.Fatalf("ARMFLASH inside HPI should prefer .cob (33) over .bos (99), got %d", got)
		}
	})

	t.Run("P09_F7_F16_directory_bos_beats_cob_and_freezes_sim_inputs", func(t *testing.T) {
		cat, fs := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
			})),
			"scripts/armflash.cob": buildCOBBytes(cobBuildSpec{
				Scripts: []string{"Create"}, ScriptIndexes: []uint32{0}, Pieces: []string{"base", "turret"},
				Code: []uint32{cobOpPushConst, 12, cobOpReturn},
			}),
			"scripts/armflash.bos": []byte("piece base, turret;\nCreate() { return (55); }\n"),
		})
		if got := runScriptAndCaptureReturn(t, cat.Units["armflash"].Script, "Create"); got != 55 {
			t.Fatalf("directory mount should prefer .bos (55) over .cob (12), got %d", got)
		}
		src, err := content.CaptureSimulationSources(fs, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in, err := content.FreezeSimulationInputs(src, content.SimulationInputRequest{
			Catalog: cat, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := in.Filesystem().ReadFileLimit("scripts/armflash.bos", 1024); err != nil {
			t.Fatalf("SimulationInputs failed to capture winning .bos: %v", err)
		}
	})

	t.Run("P10_F8_F16_sc24_loose_fbi_drop_vs_loose_lua_admission_in_sim_inputs", func(t *testing.T) {
		cat, fs := compileWithOverlayDir(t, map[string][]byte{
			"units/loosefbi.fbi": []byte("[UNITINFO]\n{\n\tUnitName=LOOSEFBI;\n\tName=Dropped;\n\tObjectName=ARMFLASH;\n}\n"),
			"units/looselua.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "LOOSELUA", Name: "Admitted", Side: "ARM", ObjectName: "ARMFLASH",
				MaxDamage: 150, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 25, BuildCostEnergy: 100,
			})),
			"scripts/looselua.bos": []byte("piece base;\nCreate() { return (0); }\n"),
		})
		if cat.Units["loosefbi"] != nil || cat.Units["looselua"] == nil {
			t.Fatalf("SC24 mismatch: loosefbi=%v looselua=%v", cat.Units["loosefbi"], cat.Units["looselua"])
		}
		src, err := content.CaptureSimulationSources(fs, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := content.FreezeSimulationInputs(src, content.SimulationInputRequest{
			Catalog: cat, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("P11_F9_F16_sc24_loose_weapon_tdf_skip_vs_loose_lua_admission", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"weapons/loose.tdf": []byte("[LOOSE_TDF] { ID=4; name=Skipped; range=100; }"),
			"weapons/loose.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "LOOSE_WPN", HasID: true, ID: 5, Name: "AdmittedLua", Range: 250, DamageDefault: 40,
			})),
		})
		if cat.Weapons["loose_tdf"] != nil || cat.Weapons["loose_wpn"] == nil {
			t.Fatalf("weapon SC24 mismatch: tdf=%v lua=%v", cat.Weapons["loose_tdf"], cat.Weapons["loose_wpn"])
		}
	})

	t.Run("P12_F8_F11_inline_canbuild_with_sidedata_lua_canbuild", func(t *testing.T) {
		armcomInline := []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMCOM", Name: "Commander", Side: "ARM", ObjectName: "ARMCOM",
			MovementClass: "KBOT2", SoundCategory: "ARM_COM", Weapon1: "LASER_BASE",
			MaxDamage: 3000, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 1000, BuildCostEnergy: 5000,
			WorkerTime: 300, Builder: true, CanMove: true, CanBuild: []string{"ARMEXTRA"},
		}))
		armextraUnit := []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMEXTRA", Name: "Extra", Side: "ARM", ObjectName: "ARMFLASH",
			MaxDamage: 200, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 50, BuildCostEnergy: 200,
		}))
		armextraBOS := []byte("piece base;\nCreate() { return (0); }\n")

		// Without download/armcom.lua, unit inline canbuild replaces sidedata canbuild.
		catReplaced, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua":  nil,
			"units/armcom.lua":     armcomInline,
			"units/armextra.lua":   armextraUnit,
			"scripts/armextra.bos": armextraBOS,
		})
		menuReplaced := catReplaced.BuildMenus["armcom"]
		if menuReplaced == nil || !slices.Equal(menuReplaced.Buttons, []string{"ARMEXTRA"}) {
			t.Fatalf("expected inline canbuild to replace sidedata canbuild with [ARMEXTRA], got %+v", menuReplaced)
		}

		// With download/armcom.lua present, download placement appends ARMFLASH afterward.
		catWithDL, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armcom.lua":     armcomInline,
			"units/armextra.lua":   armextraUnit,
			"scripts/armextra.bos": armextraBOS,
		})
		menuWithDL := catWithDL.BuildMenus["armcom"]
		if menuWithDL == nil || !slices.Contains(menuWithDL.Buttons, "ARMEXTRA") || !slices.Contains(menuWithDL.Buttons, "ARMFLASH") {
			t.Fatalf("expected inline canbuild [ARMEXTRA] + download append [ARMFLASH], got %+v", menuWithDL)
		}
	})

	t.Run("P13_F8_F12_units_lua_with_moveinfo_lua_clamps", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(36)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(10), MaxSlope: intPtr(300)},
			})),
		})
		if cat.Movement["tank2"].MaxSlope != 44 {
			t.Fatalf("expected byte-wrapped MaxSlope (300&0xff=44), got %d", cat.Movement["tank2"].MaxSlope)
		}
		if cat.Units["armflash"].MovementClass != "TANK2" {
			t.Fatalf("unit movement class unexpected: %q", cat.Units["armflash"].MovementClass)
		}
	})

	t.Run("P14_F8_F13_units_lua_with_sound_and_allsound_lua", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sound.lua": []byte(buildLuaSound([]luaSoundCatSpec{
				{Name: "ARM_COM", Events: map[string]string{"select1": "com_sel_new"}},
				{Name: "ARM_TANK", Events: map[string]string{"select1": "tank_sel_new"}},
			})),
			"gamedata/allsound.lua": []byte(buildLuaAllSound([]luaSoundAliasSpec{
				{Alias: "com_sel_new", Sound: "com_sel_new"},
				{Alias: "tank_sel_new", Sound: "tank_sel_new"},
			})),
		})
		if cat.Sounds["arm_tank"].Slots[1].Variants[0] != "tank_sel_new" || cat.Aliases["tank_sel_new"] == nil {
			t.Fatalf("sound/allsound mismatch: %+v", cat.Sounds["arm_tank"])
		}
	})

	t.Run("P15_F8_F14_downloadable_unit_with_download_lua_page_raise", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 4, Button: 1, Product: "ARMFLASH"},
			})),
		})
		if cat.Units["armcom"].BuildPageCount != 4 || len(cat.DownloadPlacements) != 1 {
			t.Fatalf("BuildPageCount=%d placements=%d", cat.Units["armcom"].BuildPageCount, len(cat.DownloadPlacements))
		}
	})

	t.Run("P16_F8_F15_units_lua_with_ai_lua_sequential_multipliers", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {
					Weights: []luaAIWeightDirective{
						{Type: "ARMFLASH", Factor: 0.5},
						{Type: "ARMFLASH", Factor: 1.5},
					},
					Limits: map[string]int{"ARMFLASH": 7},
				},
			})),
		})
		prof := cat.AIProfiles["default"]
		if prof == nil || prof.Limit("any", "ARMFLASH") != 7 || prof.Weight("any", "ARMFLASH") != 75 {
			t.Fatalf("unexpected AIProfile: %+v", prof)
		}
	})

	t.Run("P17_F8_F10_unit_corpse_with_features_lua_successor_chain", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(
				luaFeatureSpec{Key: "ROCK01", Description: "Rock", Object: "ROCK01", FeatureDead: "ROCK02"},
				luaFeatureSpec{Key: "ROCK02", Description: "Rubble", Object: "ROCK01"},
			)),
		})
		if cat.Units["armcom"].Corpse != "ROCK01" || cat.Features["rock01"].FeatureDeadDef != cat.Features["rock02"] {
			t.Fatal("unit corpse or feature successor link broken")
		}
	})

	t.Run("P18_F9_F19_weapons_lua_with_nanolathe_convert_verify", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "conv_wpn")
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify").CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --verify failed: %v\n%s", err, string(out))
		}
		if _, err := os.Stat(filepath.Join(outDir, "weapons", "extra.lua")); err != nil {
			t.Fatalf("expected weapons/extra.lua: %v", err)
		}
	})

	t.Run("P19_F10_F19_features_lua_with_nanolathe_convert_verify", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "conv_feat")
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify").CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --verify failed: %v\n%s", err, string(out))
		}
		if _, err := os.Stat(filepath.Join(outDir, "features", "corpses", "wrecks.lua")); err != nil {
			t.Fatalf("expected features/corpses/wrecks.lua: %v", err)
		}
	})

	t.Run("P20_F11_F14_F19_sidedata_and_download_selective_convert", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "conv_sel")
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--only", "gamedata/sidedata,download/armcom", "--verify").CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --only sidedata,download failed: %v\n%s", err, string(out))
		}
		for _, rel := range []string{"gamedata/sidedata.lua", "download/armcom.lua"} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("missing %s: %v", rel, err)
			}
		}
	})

	t.Run("P21_F17_F18_modern_ai_lua_settings_cli_and_sidecar", func(t *testing.T) {
		tmp := t.TempDir()
		settingsPath := filepath.Join(tmp, "settings.json")
		if err := os.WriteFile(settingsPath, buildSettingsJSON(t, settings.ModernAI{
			All: settings.AIParams{"style": "eco"},
		}), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		root := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		if err := os.WriteFile(filepath.Join(root, "gamedata", "modern_ai.lua"), []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 22, Reaction: 11, APM: 85, Burst: 10, Attention: 2, Skill: 65, Ambition: 90},
		}, nil)), 0o644); err != nil {
			t.Fatal(err)
		}
		repPath := filepath.Join(tmp, "p21_rep.json")
		cmd := exec.Command(bin,
			"--headless",
			"--root", root,
			"--map", "portable",
			"--seed", "7",
			"--ticks", "10",
			"--gameplay", "modern",
			"--ai-player", "all=modern",
			"--ai", "style=units,w_army=95",
			"--report", repPath,
		)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+settingsPath, "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("--headless with modern_ai.lua + settings + --ai failed: %v\n%s", err, string(out))
		}
		rawRep, err := os.ReadFile(repPath)
		if err != nil {
			t.Fatalf("read P21 report: %v", err)
		}
		var rep headless.Report
		if err := json.Unmarshal(rawRep, &rep); err != nil {
			t.Fatalf("unmarshal P21 report: %v", err)
		}
		if len(rep.Players) < 2 || rep.Players[1].AIController != "modern" {
			t.Fatalf("P21 expected modern AI player, got %+v", rep.Players)
		}
		rawAI, _ := json.Marshal(session.AIControllers{Seed: 12, Overrides: []session.AIPlayerOverrides{{Player: 1, Params: "style=units,w_army=95"}}, Modern: []uint8{1}})
		bank := filepath.Join(tmp, "p21.sav")
		if err := save.WriteSidecar(bank, save.Sidecar{Profile: "e2e", Rules: "modern", Gameplay: "modern", AI: rawAI}); err != nil {
			t.Fatal(err)
		}
		sc, ok, err := save.ReadSidecar(bank)
		if err != nil || !ok {
			t.Fatalf("ReadSidecar ok=%v err=%v", ok, err)
		}
		rec, err := session.SidecarAIControllers(sc.AI)
		if err != nil || rec.Overrides[0].Params != "style=units,w_army=95" {
			t.Fatalf("SidecarAIControllers = %+v, %v", rec, err)
		}
	})

	t.Run("P22_F16_F17_catalog_hash_and_sim_inputs_stock_vs_modified", func(t *testing.T) {
		catStock, fsStock := compilePureLuaCatalog(t, nil)
		catMod, fsMod := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/modern_ai.lua": []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
				"medium": {ThinkEvery: 14, Reaction: 7, APM: 125, Burst: 14, Attention: 3, Skill: 80, Ambition: 95},
			}, nil)),
		})
		if catStock.Hash == catMod.Hash || reflect.DeepEqual(catStock.ModernAI, catMod.ModernAI) {
			t.Fatal("modified ModernAI should alter Catalog.Hash")
		}
		srcA, _ := content.CaptureSimulationSources(fsStock, "testmap")
		inA, _ := content.FreezeSimulationInputs(srcA, content.SimulationInputRequest{
			Catalog: catStock, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt", AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		srcB, _ := content.CaptureSimulationSources(fsMod, "testmap")
		inB, _ := content.FreezeSimulationInputs(srcB, content.SimulationInputRequest{
			Catalog: catMod, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt", AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if inA.Digest() == inB.Digest() {
			t.Fatal("modified ModernAI should alter SimulationInputs.Digest()")
		}
	})

	t.Run("P23_F16_F18_sim_inputs_and_replay_header_with_modern_ai", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 19, Reaction: 9, APM: 95, Burst: 10, Attention: 3, Skill: 72, Ambition: 95},
		}, nil))
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		cfg := session.DirectSkirmishConfig("portable")
		cfg.ApplyDefaults()
		if err := cfg.ApplyComputerAI([]session.ComputerAI{{Row: 2, Controller: ai.ControllerModern}}); err != nil {
			t.Fatal(err)
		}
		req := headless.FreshBattleRequest{
			Kind: headless.ScenarioSkirmish, Map: "portable", Skirmish: cfg, Gameplay: gameplay.Modern,
			LocalOwner: -1, SimulationSeed: 7, CRTSeed: 11, FS: fs, Catalog: cat,
		}
		fb, err := headless.ComposeFreshBattle(req)
		if err != nil {
			t.Fatal(err)
		}
		mcfg, err := headless.MatchConfigForFreshBattle(req, session.MatchRoomInputs{})
		if err != nil {
			t.Fatal(err)
		}
		hdr, err := replay.SinglePlayerHeader(fb.Session, mcfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replay.Compose(hdr, replay.Content{FS: fs, Catalog: cat}); err != nil {
			t.Fatalf("replay.Compose failed: %v", err)
		}
	})

	t.Run("P24_F11_F12_F20_pure_lua_probes_in_modlibrary_and_check_install", func(t *testing.T) {
		base := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		staged := writeDirTree(t, t.TempDir(), map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{{Name: "KBOT2", FootprintX: 2, FootprintZ: 2}})),
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"}}, nil)),
		})
		if err := modlibrary.ContentValidator([]string{base})(staged, modlibrary.Metadata{Schema: 1, ID: "lua-probe", Name: "LuaProbe", Version: "1.0.0"}); err != nil {
			t.Fatalf("ContentValidator: %v", err)
		}
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		cmd := exec.Command(bin, "--check-install", "--root", base)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nanolathe --check-install failed: %v\n%s", err, string(out))
		}
	})

	t.Run("P25_F4_F6_F20_diagnostics_for_luadata_and_bos_compile", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"units/bad.lua":   []byte("return {\n\tunitname = \"BAD\",\n\tbad = @,\n}\n"),
				"scripts/bad.bos": []byte("piece base;\nCreate() {\n\tbad_stmt ???;\n}\n"),
			},
		}})
		if _, err := luadata.EvalFS(fs, "units/bad.lua", luadata.DefaultLimits()); err == nil || !strings.Contains(err.Error(), "units/bad.lua") {
			t.Fatalf("expected luadata diagnostic naming units/bad.lua, got %v", err)
		}
		src, _ := fs.ReadFile("scripts/bad.bos")
		if _, _, err := bos.Compile(src, "scripts/bad.bos", fs); err == nil || !strings.Contains(err.Error(), "scripts/bad.bos") {
			t.Fatalf("expected bos diagnostic naming scripts/bad.bos, got %v", err)
		}
	})

	t.Run("P26_F13_F15_F19_sound_and_ai_profiles_convert_verify", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "conv_snd_ai")
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify").CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --verify failed: %v\n%s", err, string(out))
		}
		for _, rel := range []string{"gamedata/sound.lua", "gamedata/allsound.lua", "ai/default.lua"} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("missing %s: %v", rel, err)
			}
		}
	})

	t.Run("P27_F6_F8_BuilderSpeed_mutator_with_bos_build_script", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["scripts/armcom.bos"] = []byte(`
piece base, torso, nano;
static-var building;
Create() { building = 0; return (0); }
StartBuilding() { building = 1; turn torso to y-axis <45> speed <90>; return (0); }
StopBuilding() { building = 0; return (0); }
QueryNanoPiece(piecenum) { piecenum = nano; return (0); }
`)
		files["objects3d/armcom.3do"] = buildMinimalThreeDO(t, 0, 12, "base", "torso", "nano")
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		mut := content.Mutators{BuilderSpeed: content.Factor{Num: 2, Den: 1}}
		cfg := session.DirectSkirmishConfig("portable")
		cfg.ApplyDefaults()
		fb, err := headless.ComposeFreshBattle(headless.FreshBattleRequest{
			Kind: headless.ScenarioSkirmish, Map: "portable", Skirmish: cfg, Gameplay: gameplay.Modern,
			LocalOwner: -1, SimulationSeed: 7, CRTSeed: 11, FS: fs, Catalog: cat, Mutators: mut,
		})
		if err != nil {
			t.Fatalf("ComposeFreshBattle with BuilderSpeed mutator & .bos failed: %v", err)
		}
		if fb.Session.Catalog.Units["armcom"].BuilderSpeed != (content.Factor{Num: 2, Den: 1}) {
			t.Fatalf("BuilderSpeed mutator did not apply to .bos-backed unit: %+v", fb.Session.Catalog.Units["armcom"].BuilderSpeed)
		}
	})

	t.Run("P28_F1_F21_architecture_and_docs_gates_consistent", func(t *testing.T) {
		root := repoRootForE2E(t)
		for _, pkg := range []string{"./internal/architecture", "./internal/docs"} {
			cmd := exec.Command("go", "test", pkg)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go test %s failed: %v\n%s", pkg, err, string(out))
			}
		}
	})
}
