//go:build e2e_luabos

package e2e_luabos_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func compileWithOverlayDir(t *testing.T, dirFiles map[string][]byte) (*content.Catalog, *vfs.FS) {
	t.Helper()
	baseFiles := buildMinimalLegacyCatalogMap(t)
	fs := mountOverlayVFS(t, []hpiMountSpec{{
		Name:     "base.hpi",
		Priority: 10,
		Files:    archiveFilesFromMap(baseFiles),
	}}, []dirMountSpec{{
		Priority: 50,
		Files:    dirFiles,
	}})
	cat, err := content.CompileWithOptions(fs, content.Options{})
	if err != nil {
		t.Fatalf("CompileWithOptions: %v", err)
	}
	return cat, fs
}

func compilePureLuaCatalog(t *testing.T, extraFiles map[string][]byte) (*content.Catalog, *vfs.FS) {
	t.Helper()
	files := map[string][]byte{
		"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
			Key:            "LASER_BASE",
			HasID:          true,
			ID:             1,
			Name:           "Base Laser",
			Range:          300,
			WeaponVelocity: 400,
			ReloadTime:     1.0,
			SoundStart:     "lasrfir1",
			SoundHit:       "lasrhit2",
			DamageDefault:  50,
		})),
		"units/armcom.lua": []byte(buildLuaUnit(luaUnitSpec{
			UnitName:        "ARMCOM",
			Name:            "Commander",
			Description:     "Command Unit",
			Side:            "ARM",
			ObjectName:      "ARMCOM",
			MovementClass:   "KBOT2",
			SoundCategory:   "ARM_COM",
			Weapon1:         "LASER_BASE",
			Corpse:          "ROCK01",
			MaxDamage:       3000,
			FootprintX:      2,
			FootprintZ:      2,
			BuildCostMetal:  1000,
			BuildCostEnergy: 5000,
			WorkerTime:      300,
			SightDistance:   300,
			Builder:         true,
			CanMove:         true,
			CanAttack:       true,
		})),
		"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
			UnitName:        "ARMFLASH",
			Name:            "Flash",
			Description:     "Fast Assault Tank",
			Side:            "ARM",
			ObjectName:      "ARMFLASH",
			MovementClass:   "TANK2",
			SoundCategory:   "ARM_TANK",
			Weapon1:         "LASER_BASE",
			MaxDamage:       500,
			FootprintX:      2,
			FootprintZ:      2,
			BuildCostMetal:  100,
			BuildCostEnergy: 900,
			SightDistance:   250,
			CanMove:         true,
			CanAttack:       true,
			Downloadable:    true,
		})),
		"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
			Key:         "ROCK01",
			Description: "Rock",
			Object:      "ROCK01",
			FootprintX:  2,
			FootprintZ:  2,
			Height:      10,
			Metal:       25,
			Blocking:    true,
			Reclaimable: true,
		})),
		"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
			{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(15), MaxSlope: intPtr(36)},
			{Name: "TANK2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(10), MaxSlope: intPtr(20)},
		})),
		"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT"},
		}, map[string][]string{"ARMCOM": {"ARMFLASH"}})),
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
		"gamedata/los.tdf":       []byte("[TABLEINFO]\n{\n\tnumtables=0;\n}\n"),
		"gamedata/translate.tdf": []byte("[Commander]\n{\n\tenglish=Commander;\n\tfrench=Commandant;\n}\n"),
		"maps/testmap.ota":       []byte("[GlobalHeader]\n{\n\tmissionname=TestMap;\n\tSize=8 x 8;\n\tnumplayers=2;\n\t[Schema 0]\n\t{\n\t\tType=Network 1;\n\t\taiprofile=default;\n\t}\n}\n"),
		"maps/testmap.tnt":       buildMinimalTNT(16, 16),
		"anims/vismasks.gaf":     buildMinimalVismasksGAF(t),
		"objects3d/armcom.3do":   buildMinimalThreeDO(t, 0, 12, "base", "torso"),
		"objects3d/armflash.3do": buildMinimalThreeDO(t, 0, 8, "base", "turret"),
		"objects3d/rock01.3do":   buildMinimalThreeDO(t, 0, 4, "base"),
		"scripts/armcom.bos":     []byte("piece base, torso;\nCreate() { return (0); }\n"),
		"scripts/armflash.bos":   []byte("piece base, turret;\nCreate() { return (0); }\n"),
	}
	for k, v := range extraFiles {
		if v == nil {
			delete(files, k)
		} else {
			files[k] = v
		}
	}
	fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
	cat, err := content.CompileWithOptions(fs, content.Options{})
	if err != nil {
		t.Fatalf("CompileWithOptions(pure lua): %v", err)
	}
	return cat, fs
}

func intPtr(v int) *int { return &v }

func TestCatalogF8UnitsLua_Tier1(t *testing.T) {
	t.Run("unit_lua_flat_fields_compile", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName:        "ARMFLASH",
				Name:            "Flash Lua",
				Description:     "Overridden Flash",
				Side:            "ARM",
				ObjectName:      "ARMFLASH",
				MovementClass:   "TANK2",
				SoundCategory:   "ARM_TANK",
				Weapon1:         "LASER_BASE",
				MaxDamage:       777,
				FootprintX:      2,
				FootprintZ:      2,
				BuildCostMetal:  125,
				BuildCostEnergy: 950,
				SightDistance:   260,
				CanMove:         true,
				CanAttack:       true,
				Downloadable:    true,
			})),
		})
		u := cat.Units["armflash"]
		if u == nil || u.Name != "Flash Lua" || u.MaxDamage != 777 || u.BuildCostMetal != 125 || u.SightDistance != 260 {
			t.Fatalf("unexpected armflash UnitDef: %+v", u)
		}
	})

	t.Run("unit_lua_inline_canbuild_populates_menu", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armcom.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName:        "ARMCOM",
				Name:            "Commander",
				Side:            "ARM",
				ObjectName:      "ARMCOM",
				MovementClass:   "KBOT2",
				SoundCategory:   "ARM_COM",
				Weapon1:         "LASER_BASE",
				MaxDamage:       3000,
				FootprintX:      2,
				FootprintZ:      2,
				BuildCostMetal:  1000,
				BuildCostEnergy: 5000,
				WorkerTime:      300,
				Builder:         true,
				CanMove:         true,
				CanBuild:        []string{"ARMFLASH", "ARMCUSTOM"},
			})),
			"units/armcustom.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMCUSTOM", Name: "Custom", Side: "ARM", ObjectName: "ARMFLASH",
				MaxDamage: 200, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 50, BuildCostEnergy: 200,
			})),
			"scripts/armcustom.bos": []byte("piece base;\nCreate() { return (0); }\n"),
		})
		menu := cat.BuildMenus["armcom"]
		if menu == nil || !slices.Contains(menu.Buttons, "ARMCUSTOM") {
			t.Fatalf("inline canbuild missing ARMCUSTOM: %+v", menu)
		}
	})

	t.Run("unit_lua_granular_single_unit_override", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash Mod", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 888, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
			})),
		})
		if cat.Units["armcom"] == nil || cat.Units["armcom"].Name != "Commander" {
			t.Fatalf("base armcom altered unexpectedly: %+v", cat.Units["armcom"])
		}
		if cat.Units["armflash"].MaxDamage != 888 {
			t.Fatalf("armflash MaxDamage = %d, want 888", cat.Units["armflash"].MaxDamage)
		}
	})

	t.Run("unit_lua_new_custom_unit_admitted", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armnew.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMNEW", Name: "New Unit", Side: "ARM", ObjectName: "ARMNEW",
				MovementClass: "KBOT2", SoundCategory: "ARM_COM", Weapon1: "LASER_BASE",
				MaxDamage: 450, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 80, BuildCostEnergy: 400,
				CanMove: true, CanAttack: true,
			})),
			"objects3d/armnew.3do": buildMinimalThreeDO(t, 0, 10, "base"),
			"scripts/armnew.bos":   []byte("piece base;\nCreate() { return (0); }\n"),
		})
		u := cat.Units["armnew"]
		if u == nil || u.UnitDefID == 0 || u.Script == nil {
			t.Fatalf("custom unit not admitted cleanly: %+v", u)
		}
	})

	t.Run("unit_lua_hash_parity_with_equivalent_fbi", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName:        "ARMFLASH",
				Name:            "Flash",
				Description:     "Fast Assault Tank",
				Side:            "ARM",
				ObjectName:      "ARMFLASH",
				MovementClass:   "TANK2",
				SoundCategory:   "ARM_TANK",
				Weapon1:         "LASER_BASE",
				MaxDamage:       500,
				FootprintX:      2,
				FootprintZ:      2,
				BuildCostMetal:  100,
				BuildCostEnergy: 900,
				SightDistance:   250,
				CanMove:         true,
				CanAttack:       true,
				Downloadable:    true,
			})),
		})
		if luaCat.Units["armflash"].Hash != legacyCat.Units["armflash"].Hash {
			t.Fatalf("unit hash mismatch: lua=%s legacy=%s", luaCat.Units["armflash"].Hash, legacyCat.Units["armflash"].Hash)
		}
	})

	t.Run("unit_lua_language_prefixed_keys_parity", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		baseFiles["units/armflash.fbi"] = []byte(`[UNITINFO]
{
	UnitName=ARMFLASH;
	Name=Flash;
	Description=Fast Assault Tank;
	frenchname=Char Eclair;
	frenchdescription=Char Rapide;
	germanname=Blitzpanzer;
	Side=ARM;
	ObjectName=ARMFLASH;
	MaxDamage=500;
	FootprintX=2;
	FootprintZ=2;
	BuildCostMetal=100;
	BuildCostEnergy=900;
	CanMove=1;
	CanAttack=1;
	Downloadable=1;
	MovementClass=TANK2;
	SoundCategory=ARM_TANK;
	Weapon1=LASER_BASE;
	SightDistance=250;
}
`)
		legacyFS := mountOverlayVFS(t, []hpiMountSpec{{
			Name:     "base.hpi",
			Priority: 10,
			Files:    archiveFilesFromMap(baseFiles),
		}}, nil)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile with language keys: %v", err)
		}
		luaCat, luaFS := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName:        "ARMFLASH",
				Name:            "Flash",
				Description:     "Fast Assault Tank",
				Side:            "ARM",
				ObjectName:      "ARMFLASH",
				MovementClass:   "TANK2",
				SoundCategory:   "ARM_TANK",
				Weapon1:         "LASER_BASE",
				MaxDamage:       500,
				FootprintX:      2,
				FootprintZ:      2,
				BuildCostMetal:  100,
				BuildCostEnergy: 900,
				SightDistance:   250,
				CanMove:         true,
				CanAttack:       true,
				Downloadable:    true,
				ExtraFields: map[string]string{
					"frenchname":        `"Char Eclair"`,
					"frenchdescription": `"Char Rapide"`,
					"germanname":        `"Blitzpanzer"`,
				},
			})),
			"gamedata/translate.tdf": []byte("[Commander]\n{\n\tenglish=Commander;\n\tfrench=Commandant;\n}\n"),
		})
		u := luaCat.Units["armflash"]
		if u == nil || u.Name != "Flash" || u.Unknown["frenchname"] != "Char Eclair" || u.Unknown["frenchdescription"] != "Char Rapide" || u.Unknown["germanname"] != "Blitzpanzer" {
			t.Fatalf("unexpected <Language> keys on UnitDef: %+v", u)
		}
		if u.Hash != legacyCat.Units["armflash"].Hash {
			t.Fatalf("unit <Language> hash mismatch: lua=%s legacy=%s", u.Hash, legacyCat.Units["armflash"].Hash)
		}
		tr, err := content.LoadTranslationTable(luaFS, "french")
		if err != nil || tr == nil || tr.Translate("Commander") != "Commandant" {
			t.Fatalf("LoadTranslationTable(french) failed: tr=%v err=%v", tr, err)
		}
	})
}

func TestCatalogF8UnitsLua_Tier2_Boundary(t *testing.T) {
	t.Run("loose_fbi_dropped_while_loose_lua_admitted", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name:     "base.hpi",
			Priority: 10,
			Files:    archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"units/loosefbi.fbi": []byte("[UNITINFO]\n{\n\tUnitName=LOOSEFBI;\n\tName=Dropped;\n\tObjectName=ARMFLASH;\n}\n"),
				"units/looselua.lua": []byte(buildLuaUnit(luaUnitSpec{
					UnitName: "LOOSELUA", Name: "Admitted", Side: "ARM", ObjectName: "ARMFLASH",
					MaxDamage: 100, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 10, BuildCostEnergy: 10,
				})),
				"scripts/looselua.bos": []byte("piece base;\nCreate() { return (0); }\n"),
			},
		}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["loosefbi"] != nil {
			t.Fatal("loose .fbi should be dropped under SC24")
		}
		if cat.Units["looselua"] == nil || cat.Units["looselua"].Name != "Admitted" {
			t.Fatalf("loose .lua should be admitted: %+v", cat.Units["looselua"])
		}
	})

	t.Run("unit_lua_string_width_truncation", func(t *testing.T) {
		longName := strings.Repeat("N", 50)
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: longName, Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
			})),
		})
		if len(cat.Units["armflash"].Name) > 31 {
			t.Fatalf("Name length = %d, expected <= 31", len(cat.Units["armflash"].Name))
		}
	})

	t.Run("unit_lua_boolean_and_int_coercions", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: false, CanAttack: true, Downloadable: true,
				ExtraFields: map[string]string{"standingmoveorder": "1", "standingfireorder": "0"},
			})),
		})
		u := cat.Units["armflash"]
		if u.CanMove || !u.CanAttack || u.StandingMoveOrder != 1 || u.StandingFireOrder != 0 {
			t.Fatalf("unexpected coerced unit fields: %+v", u)
		}
	})

	t.Run("unit_lua_invalid_lua_syntax_errors_with_path", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files:    map[string][]byte{"units/armflash.lua": []byte("return { unitname = ")},
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		if err == nil || !strings.Contains(err.Error(), "units/armflash.lua") {
			t.Fatalf("expected error naming units/armflash.lua, got %v", err)
		}
	})

	t.Run("unit_lua_non_table_return_rejected", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files:    map[string][]byte{"units/armflash.lua": []byte("return 12345")},
		}})
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected error for non-table unit lua return")
		}
	})
}

func TestCatalogF9WeaponsLua_Tier1(t *testing.T) {
	t.Run("weapons_lua_group_file_compiles", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		w := cat.Weapons["laser_base"]
		if w == nil || w.ID != 1 || w.Range != 300 || w.DamageDefault != 50 {
			t.Fatalf("unexpected compiled lua weapon: %+v", w)
		}
	})

	t.Run("weapons_lua_extra_file_adds_weapon", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"weapons/extra.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "PLASMA_EXTRA", HasID: true, ID: 2, Name: "Extra Plasma",
				Range: 450, WeaponVelocity: 300, ReloadTime: 2.0, DamageDefault: 120,
			})),
		})
		if cat.Weapons["plasma_extra"] == nil || cat.Weapons["plasma_extra"].DamageDefault != 120 {
			t.Fatalf("extra weapon missing: %+v", cat.Weapons["plasma_extra"])
		}
	})

	t.Run("weapons_lua_ordered_id_overwrite_preserves_damage_overrides", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(buildLuaWeaponsFile(
				luaWeaponSpec{
					Key: "OLD_WPN", HasID: true, ID: 1, Name: "Old",
					Range: 100, DamageDefault: 20,
					DamageOverrides: map[string]int{"ARMCOM": 75},
				},
				luaWeaponSpec{
					Key: "LASER_BASE", HasID: true, ID: 1, Name: "New",
					Range: 350, DamageDefault: 50,
				},
			)),
		})
		w := cat.Weapons["laser_base"]
		if w == nil || w.Range != 350 {
			t.Fatalf("later same-ID weapon did not win scalars: %+v", w)
		}
		if dmg, ok := w.DamageOverride("ARMCOM"); !ok || dmg != 75 {
			t.Fatalf("prior damage override lost on ID overwrite: %d, %v", dmg, ok)
		}
	})

	t.Run("weapons_lua_sound_paths_collected", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "LASER_BASE", HasID: true, ID: 1, Name: "Laser",
				SoundStart: "s_start", SoundHit: "s_hit", SoundWater: "s_water",
				DamageDefault: 50,
			})),
		})
		for _, want := range []string{"s_start", "s_hit", "s_water"} {
			if !slices.Contains(cat.WeaponSoundPaths, want) {
				t.Fatalf("WeaponSoundPaths %v missing %q", cat.WeaponSoundPaths, want)
			}
		}
	})

	t.Run("weapons_lua_hash_parity_with_equivalent_tdf", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.Weapons["laser_base"].Hash != legacyCat.Weapons["laser_base"].Hash {
			t.Fatalf("weapon hash mismatch: lua=%s legacy=%s", luaCat.Weapons["laser_base"].Hash, legacyCat.Weapons["laser_base"].Hash)
		}
	})
}

func TestCatalogF9WeaponsLua_Tier2_Boundary(t *testing.T) {
	t.Run("loose_weapon_tdf_skipped_while_loose_lua_admitted", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"weapons/loose.tdf": []byte("[LOOSE_TDF] { ID=5; name=Dropped; range=100; }"),
			"weapons/loose.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "LOOSE_LUA", HasID: true, ID: 6, Name: "Admitted", Range: 200, DamageDefault: 10,
			})),
		})
		if cat.Weapons["loose_tdf"] != nil {
			t.Fatal("loose .tdf weapon should be skipped under SC24")
		}
		if cat.Weapons["loose_lua"] == nil || cat.Weapons["loose_lua"].Range != 200 {
			t.Fatalf("loose .lua weapon should be admitted: %+v", cat.Weapons["loose_lua"])
		}
	})

	t.Run("weapon_without_id_uses_scratch_slot_and_registers_sounds", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/scratch.lua": []byte(buildLuaWeaponsFile(
				luaWeaponSpec{Key: "SCRATCH_A", HasID: false, Name: "ScratchA", SoundStart: "scratch_snd_a", DamageDefault: 10},
				luaWeaponSpec{Key: "SCRATCH_B", HasID: false, Name: "ScratchB", SoundHit: "scratch_snd_b", DamageDefault: 10},
			)),
		})
		if cat.Weapons["scratch_a"] != nil || cat.Weapons["scratch_b"] != nil {
			t.Fatal("ID -1 scratch weapons should not enter catalog map")
		}
		if !slices.Contains(cat.WeaponSoundPaths, "scratch_snd_a") || !slices.Contains(cat.WeaponSoundPaths, "scratch_snd_b") {
			t.Fatalf("scratch weapon sounds missing from WeaponSoundPaths: %v", cat.WeaponSoundPaths)
		}
		foundMinusOneDup := false
		for _, d := range cat.WeaponDuplicates() {
			if d.ID == -1 && len(d.Keys) == 2 {
				foundMinusOneDup = true
			}
		}
		if !foundMinusOneDup {
			t.Fatalf("expected ID -1 duplicate diagnostic, got %+v", cat.WeaponDuplicates())
		}
	})

	t.Run("weapon_id_exceeding_table_limits_rejected", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"weapons/oob.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
					Key: "OOB_WPN", HasID: true, ID: 999, Name: "TooHigh", DamageDefault: 1,
				})),
			},
		}})
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected out-of-bounds weapon ID error")
		}
	})

	t.Run("weapon_16bit_tick_wrapping", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "LASER_BASE", HasID: true, ID: 1, Name: "SubTick",
				ReloadTime: 0.01, DamageDefault: 50,
			})),
		})
		if cat.Weapons["laser_base"].ReloadTime != 0 {
			t.Fatalf("ReloadTime for 0.01s = %d, want 0", cat.Weapons["laser_base"].ReloadTime)
		}
	})

	t.Run("weapon_damage_override_case_insensitive", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
				Key: "LASER_BASE", HasID: true, ID: 1, Name: "Laser",
				DamageDefault:   50,
				DamageOverrides: map[string]int{"ArMfLaSh": 90},
			})),
		})
		dmg, ok := cat.Weapons["laser_base"].DamageOverride("armflash")
		if !ok || dmg != 90 {
			t.Fatalf("DamageOverride(armflash) = %d, %v; want 90", dmg, ok)
		}
	})
}

func TestCatalogF10FeaturesLua_Tier1(t *testing.T) {
	t.Run("features_recursive_discovery", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/corpses/wrecks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
				Key: "ARMCOM_DEAD", Description: "Wreck", Object: "ROCK01", FootprintX: 2, FootprintZ: 2, Height: 8, Metal: 500,
			})),
		})
		if cat.Features["rock01"] == nil || cat.Features["armcom_dead"] == nil {
			t.Fatalf("recursive features missing: %v", cat.Features)
		}
	})

	t.Run("features_lua_fields_and_defaults", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		f := cat.Features["rock01"]
		if f == nil || !f.Autoreclaimable || f.Metal != 25 || !f.Blocking || !f.Reclaimable {
			t.Fatalf("unexpected feature fields: %+v", f)
		}
	})

	t.Run("features_lua_successor_linking", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(
				luaFeatureSpec{Key: "ROCK01", Description: "Rock", Object: "ROCK01", FeatureDead: "ROCK02", FeatureReclamate: "ROCK03", FeatureBurnt: "ROCK04"},
				luaFeatureSpec{Key: "ROCK02", Description: "Dead", Object: "ROCK01"},
				luaFeatureSpec{Key: "ROCK03", Description: "Reclaim", Object: "ROCK01"},
				luaFeatureSpec{Key: "ROCK04", Description: "Burnt", Object: "ROCK01"},
			)),
		})
		f := cat.Features["rock01"]
		if f.FeatureDeadDef != cat.Features["rock02"] || f.FeatureReclamateDef != cat.Features["rock03"] || f.FeatureBurntDef != cat.Features["rock04"] {
			t.Fatalf("feature successor links broken: %+v", f)
		}
	})

	t.Run("features_lua_four_forced_nodrawundergray_names", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/walls/teeth.lua": []byte(buildLuaFeaturesFile(
				luaFeatureSpec{Key: "dragonsteeth", Description: "DT", Object: "ROCK01"},
				luaFeatureSpec{Key: "DragonsTeeth_Core", Description: "DTC", Object: "ROCK01"},
				luaFeatureSpec{Key: "FORTIFICATION", Description: "Fort", Object: "ROCK01"},
				luaFeatureSpec{Key: "Fortification_Core", Description: "FortC", Object: "ROCK01"},
			)),
		})
		for _, k := range []string{"dragonsteeth", "dragonsteeth_core", "fortification", "fortification_core"} {
			if f := cat.Features[k]; f == nil || !f.NoDrawUnderGray {
				t.Fatalf("feature %q did not force NoDrawUnderGray: %+v", k, f)
			}
		}
	})

	t.Run("features_lua_hash_parity_with_equivalent_tdf", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.Features["rock01"].Hash != legacyCat.Features["rock01"].Hash {
			t.Fatalf("feature hash mismatch: lua=%s legacy=%s", luaCat.Features["rock01"].Hash, legacyCat.Features["rock01"].Hash)
		}
	})
}

func TestCatalogF10FeaturesLua_Tier2_Boundary(t *testing.T) {
	t.Run("feature_missing_successor_is_fatal", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
					Key: "ROCK01", Description: "Rock", Object: "ROCK01", FeatureDead: "NONEXISTENT_WRECK",
				})),
			},
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		if err == nil || !strings.Contains(err.Error(), `Record "NONEXISTENT_WRECK" missing from feature files`) {
			t.Fatalf("expected verbatim missing successor error, got %v", err)
		}
	})

	t.Run("feature_featurereclamate_spelling_vs_typo", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(
				luaFeatureSpec{
					Key: "ROCK01", Description: "Rock", Object: "ROCK01",
					ExtraFields: map[string]string{"featurereclamamate": `"MISSING_TYPO"`},
				},
			)),
		})
		f := cat.Features["rock01"]
		if f.FeatureReclamate != "" || f.FeatureReclamateDef != nil {
			t.Fatalf("typo featurereclamamate should not link: %+v", f)
		}
		if f.Unknown["featurereclamamate"] != "MISSING_TYPO" {
			t.Fatalf("typo should stay inert in Unknown: %+v", f.Unknown)
		}
	})

	t.Run("feature_metal_energy_16bit_wrap", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
				Key: "ROCK01", Description: "GateWreck", Object: "ROCK01", Metal: 70000, Energy: 65540,
			})),
		})
		f := cat.Features["rock01"]
		if f.Metal != 4464 || f.Energy != 4 {
			t.Fatalf("metal=%d energy=%d; want 4464, 4", f.Metal, f.Energy)
		}
	})

	t.Run("feature_height_byte_wrap", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(luaFeatureSpec{
				Key: "ROCK01", Description: "Tall", Object: "ROCK01", Height: 260,
			})),
		})
		if cat.Features["rock01"].Height != 4 {
			t.Fatalf("Height = %d, want 4", cat.Features["rock01"].Height)
		}
	})

	t.Run("feature_syntax_error_reports_logical_path", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50,
			Files:    map[string][]byte{"features/sub/bad.lua": []byte("return { [")},
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		if err == nil || !strings.Contains(err.Error(), "features/sub/bad.lua") {
			t.Fatalf("expected error naming features/sub/bad.lua, got %v", err)
		}
	})
}

func TestCatalogF11SideDataLua_Tier1(t *testing.T) {
	t.Run("sidedata_lua_baseheight_and_ordered_sides", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(600, []luaSideSpec{
				{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT"},
			}, map[string][]string{"ARMCOM": {"ARMFLASH"}})),
		})
		if len(cat.Sides) != 1 || cat.Sides[0].BaseHeight != 600 || cat.Sides[0].Commander != "ARMCOM" {
			t.Fatalf("Sides = %+v", cat.Sides)
		}
	})

	t.Run("sidedata_lua_all_30_anchors_preserved", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		s := cat.Sides[0]
		if len(s.Anchors) != 30 {
			t.Fatalf("Anchors len = %d, want 30", len(s.Anchors))
		}
		for idx, name := range sideAnchorNamesOrdered {
			r, ok := s.Anchor(name)
			if !ok || r.X1 != int32(idx) || r.X2 != int32(idx+10) {
				t.Fatalf("anchor %s = %+v, ok=%v", name, r, ok)
			}
		}
	})

	t.Run("sidedata_lua_canbuild_pages_compiled", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		page := cat.BuildMenus["armcom"]
		if page == nil || page.BaseButtonCount != 1 || !slices.Equal(page.BaseButtons(), []string{"ARMFLASH"}) {
			t.Fatalf("BuildMenus[armcom] = %+v", page)
		}
	})

	t.Run("sidedata_lua_multi_side_ordinals", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
				{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
				{Name: "CORE", NamePrefix: "COR", Commander: "ARMCOM", Font: "CORFONT"},
			}, map[string][]string{"ARMCOM": {"ARMFLASH"}})),
		})
		if len(cat.Sides) != 2 || cat.Sides[0].Index != 0 || cat.Sides[0].Name != "ARM" || cat.Sides[1].Index != 1 || cat.Sides[1].Name != "CORE" {
			t.Fatalf("multi-side ordinals wrong: %+v", cat.Sides)
		}
	})

	t.Run("sidedata_lua_hash_parity_with_equivalent_tdf", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.Sides[0].Hash != legacyCat.Sides[0].Hash {
			t.Fatalf("side hash mismatch: lua=%s legacy=%s", luaCat.Sides[0].Hash, legacyCat.Sides[0].Hash)
		}
		if luaCat.BuildMenus["armcom"].Hash != legacyCat.BuildMenus["armcom"].Hash {
			t.Fatalf("build menu hash mismatch: lua=%s legacy=%s", luaCat.BuildMenus["armcom"].Hash, legacyCat.BuildMenus["armcom"].Hash)
		}
	})
}

func TestCatalogF11SideDataLua_Tier2_Boundary(t *testing.T) {
	t.Run("sidedata_lua_unnormalized_anchor_x2_lt_x1_preserved", func(t *testing.T) {
		raw := buildLuaSideData(480, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
		}, nil)
		raw = strings.Replace(raw, "logo = { x1 = 0, y1 = 1, x2 = 10, y2 = 11 }", "logo = { x1 = 100, y1 = 20, x2 = 15, y2 = 5 }", 1)
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{"gamedata/sidedata.lua": []byte(raw)})
		r, ok := cat.Sides[0].Anchor("LOGO")
		if !ok || r.X1 != 100 || r.X2 != 15 || r.Y1 != 20 || r.Y2 != 5 {
			t.Fatalf("unnormalized anchor lost: %+v", r)
		}
	})

	t.Run("sidedata_lua_missing_font_is_fatal", func(t *testing.T) {
		raw := buildLuaSideData(480, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: ""},
		}, nil)
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50, Files: map[string][]byte{"gamedata/sidedata.lua": []byte(raw)},
		}})
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected fatal missing font error")
		}
	})

	t.Run("sidedata_lua_missing_mandatory_anchor_is_fatal", func(t *testing.T) {
		raw := buildLuaSideData(480, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
		}, nil)
		raw = strings.Replace(raw, "reload3 = { x1 = 29, y1 = 30, x2 = 39, y2 = 40 },", "", 1)
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50, Files: map[string][]byte{"gamedata/sidedata.lua": []byte(raw)},
		}})
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected fatal missing anchor error")
		}
	})

	t.Run("sidedata_lua_string_width_bounds", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
				{Name: strings.Repeat("S", 40), NamePrefix: "PREFIX", Commander: strings.Repeat("C", 40), Font: "ARMFONT"},
			}, nil)),
		})
		s := cat.Sides[0]
		if len(s.Name) > 29 || len(s.NamePrefix) > 3 || len(s.Commander) > 31 {
			t.Fatalf("side string widths exceeded bounds: name=%d prefix=%d cmd=%d", len(s.Name), len(s.NamePrefix), len(s.Commander))
		}
	})

	t.Run("sidedata_lua_empty_canbuild_entry_skipped_safely", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
				{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
			}, map[string][]string{"ARMCOM": {"", "ARMFLASH"}})),
		})
		if btns := cat.BuildMenus["armcom"].BaseButtons(); len(btns) != 1 || btns[0] != "ARMFLASH" {
			t.Fatalf("BaseButtons = %v, want [ARMFLASH]", btns)
		}
	})
}

func TestCatalogF12MoveInfoLua_Tier1(t *testing.T) {
	t.Run("moveinfo_lua_classes_compile", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if cat.Movement["kbot2"] == nil || cat.Movement["tank2"] == nil {
			t.Fatalf("Movement classes missing: %v", cat.Movement)
		}
		if cat.Movement["kbot2"].MaxSlope != 36 || cat.Movement["tank2"].MaxWaterDepth != 10 {
			t.Fatalf("unexpected movement values: kbot2=%+v tank2=%+v", cat.Movement["kbot2"], cat.Movement["tank2"])
		}
	})

	t.Run("moveinfo_lua_startup_template_defaults", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		mc := cat.Movement["kbot2"]
		if mc.MaxWaterDepth != 10000 || mc.MinWaterDepth != -10000 || mc.MaxSlope != 255 || mc.MaxWaterSlope != 255 {
			t.Fatalf("startup template defaults wrong: %+v", mc)
		}
	})

	t.Run("moveinfo_lua_badslope_defaults_to_half_maxslope", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(35)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(20)},
			})),
		})
		if cat.Movement["kbot2"].BadSlope != 17 {
			t.Fatalf("BadSlope = %d, want 17 (35 >> 1)", cat.Movement["kbot2"].BadSlope)
		}
	})

	t.Run("moveinfo_lua_unit_footprint_linked", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(36)},
				{Name: "TANK2", FootprintX: 4, FootprintZ: 4, MaxSlope: intPtr(18)},
			})),
		})
		if cat.Units["armflash"].MaxSlope != 18 {
			t.Fatalf("unit MaxSlope = %d, want 18 from TANK2", cat.Units["armflash"].MaxSlope)
		}
	})

	t.Run("moveinfo_lua_hash_parity_with_equivalent_tdf", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.Movement["kbot2"].Hash != legacyCat.Movement["kbot2"].Hash {
			t.Fatalf("movement hash mismatch: lua=%s legacy=%s", luaCat.Movement["kbot2"].Hash, legacyCat.Movement["kbot2"].Hash)
		}
	})
}

func TestCatalogF12MoveInfoLua_Tier2_Boundary(t *testing.T) {
	t.Run("moveinfo_three_unconditional_clamps_maxwaterslope_lt_maxslope", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(40), BadSlope: intPtr(30), MaxWaterSlope: intPtr(10), BadWaterSlope: intPtr(20)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		mc := cat.Movement["kbot2"]
		if mc.MaxSlope != 10 || mc.BadSlope != 10 || mc.BadWaterSlope != 10 {
			t.Fatalf("three clamps failed: %+v", mc)
		}
	})

	t.Run("moveinfo_three_unconditional_clamps_maxslope_lt_badslope", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(12), BadSlope: intPtr(25)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		if cat.Movement["kbot2"].BadSlope != 12 {
			t.Fatalf("BadSlope = %d, want clamped 12", cat.Movement["kbot2"].BadSlope)
		}
	})

	t.Run("moveinfo_slope_byte_wrap_before_clamp", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(260)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		mc := cat.Movement["kbot2"]
		if mc.MaxSlope != 4 || mc.BadSlope != 2 {
			t.Fatalf("wrapped slopes = max:%d bad:%d; want 4, 2", mc.MaxSlope, mc.BadSlope)
		}
	})

	t.Run("moveinfo_depth_int16_wrap", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxWaterDepth: intPtr(40000)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		raw := 40000
		wantDepth := int32(int16(raw))
		if cat.Movement["kbot2"].MaxWaterDepth != wantDepth {
			t.Fatalf("MaxWaterDepth = %d, want %d", cat.Movement["kbot2"].MaxWaterDepth, wantDepth)
		}
	})

	t.Run("moveinfo_duplicate_class_name_first_wins", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(15)},
				{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(99)},
				{Name: "TANK2", FootprintX: 2, FootprintZ: 2},
			})),
		})
		if cat.Movement["kbot2"].MaxSlope != 15 {
			t.Fatalf("duplicate class MaxSlope = %d, want first (15)", cat.Movement["kbot2"].MaxSlope)
		}
	})
}

func TestCatalogF13SoundsLua_Tier1(t *testing.T) {
	t.Run("sound_lua_categories_preserve_order_and_24_slots", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if len(cat.SoundCategoryOrder) != 2 || cat.SoundCategoryOrder[0].Name != "ARM_COM" || cat.SoundCategoryOrder[1].Name != "ARM_TANK" {
			t.Fatalf("SoundCategoryOrder = %+v", cat.SoundCategoryOrder)
		}
		if len(cat.SoundCategoryOrder[0].Slots) != 24 || cat.SoundCategoryOrder[0].Slots[1].Priority != 10 {
			t.Fatalf("Slots = %+v", cat.SoundCategoryOrder[0].Slots[1])
		}
	})

	t.Run("sound_lua_variants_and_captions", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sound.lua": []byte(buildLuaSound([]luaSoundCatSpec{
				{Name: "ARM_COM", Events: map[string]string{
					"select": "sel0", "selecttext": "Ready",
					"select1": "sel1", "select1text": "Awaiting",
				}},
			})),
		})
		slot := cat.Sounds["arm_com"].Slots[1]
		if !slices.Equal(slot.Variants, []string{"sel0", "sel1"}) || !slices.Equal(slot.Captions, []string{"Ready", "Awaiting"}) {
			t.Fatalf("variants=%v captions=%v", slot.Variants, slot.Captions)
		}
	})

	t.Run("allsound_lua_aliases_preserve_order", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if len(cat.AliasOrder) != 3 || cat.AliasOrder[0].Alias != "armcomsel" || cat.AliasOrder[2].Alias != "tanksel" {
			t.Fatalf("AliasOrder = %+v", cat.AliasOrder)
		}
	})

	t.Run("sound_ordinal_fallback_resolution", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if sc := cat.ResolveSoundCategory("1"); sc == nil || sc.Name != "ARM_TANK" {
			t.Fatalf("ResolveSoundCategory(1) = %+v, want ARM_TANK", sc)
		}
	})

	t.Run("sound_lua_hash_parity_with_equivalent_tdf", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.Sounds["arm_com"].Hash != legacyCat.Sounds["arm_com"].Hash {
			t.Fatalf("sound category hash mismatch: lua=%s legacy=%s", luaCat.Sounds["arm_com"].Hash, legacyCat.Sounds["arm_com"].Hash)
		}
		if luaCat.Aliases["armcomsel"].Hash != legacyCat.Aliases["armcomsel"].Hash {
			t.Fatalf("sound alias hash mismatch: lua=%s legacy=%s", luaCat.Aliases["armcomsel"].Hash, legacyCat.Aliases["armcomsel"].Hash)
		}
	})
}

func TestCatalogF13SoundsLua_Tier2_Boundary(t *testing.T) {
	t.Run("allsound_lua_capped_at_255_aliases", func(t *testing.T) {
		aliases := make([]luaSoundAliasSpec, 260)
		for i := range aliases {
			aliases[i] = luaSoundAliasSpec{Alias: fmt.Sprintf("snd_%03d", i), Sound: fmt.Sprintf("wav_%03d", i)}
		}
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/allsound.lua": []byte(buildLuaAllSound(aliases)),
		})
		if len(cat.AliasOrder) != 255 {
			t.Fatalf("AliasOrder len = %d, want 255", len(cat.AliasOrder))
		}
	})

	t.Run("allsound_lua_duplicate_alias_first_wins", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/allsound.lua": []byte(`return { aliases = { dup = { sound = "first" }, DUP = { sound = "second" } } }`),
		})
		if len(cat.AliasOrder) != 1 || cat.Aliases["dup"].Sound != "first" {
			t.Fatalf("duplicate alias wrong: order=%v alias=%+v", cat.AliasOrder, cat.Aliases["dup"])
		}
	})

	t.Run("sound_lua_64_byte_truncation", func(t *testing.T) {
		longCat := strings.Repeat("S", 80)
		longVar := strings.Repeat("V", 80)
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sound.lua": []byte(buildLuaSound([]luaSoundCatSpec{
				{Name: longCat, Events: map[string]string{"select1": longVar}},
			})),
		})
		sc := cat.SoundCategoryOrder[0]
		if len(sc.Name) > 63 || len(sc.Slots[1].Variants[0]) > 63 {
			t.Fatalf("sound string truncation failed: name=%d var=%d", len(sc.Name), len(sc.Slots[1].Variants[0]))
		}
	})

	t.Run("sound_lua_optional_when_absent", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sound.lua":    nil,
			"gamedata/allsound.lua": nil,
		})
		if len(cat.Sounds) != 0 || len(cat.Aliases) != 0 {
			t.Fatalf("expected empty sounds when absent: %d/%d", len(cat.Sounds), len(cat.Aliases))
		}
	})

	t.Run("sound_lua_syntax_error_reports_path", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50, Files: map[string][]byte{"gamedata/sound.lua": []byte("return {")},
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		if err == nil || !strings.Contains(err.Error(), "gamedata/sound.lua") {
			t.Fatalf("expected gamedata/sound.lua in error, got %v", err)
		}
	})
}

func TestCatalogF14DownloadLua_Tier1(t *testing.T) {
	t.Run("download_lua_menus_compile_and_preserve_order", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		if len(cat.DownloadPlacements) != 1 || cat.DownloadPlacements[0].VisiblePage() != 1 || cat.DownloadPlacements[0].Product != "ARMFLASH" {
			t.Fatalf("DownloadPlacements = %+v", cat.DownloadPlacements)
		}
	})

	t.Run("download_lua_raises_builder_build_page_count", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 4, Button: 2, Product: "ARMFLASH"},
			})),
		})
		if cat.Units["armcom"].BuildPageCount != 4 {
			t.Fatalf("BuildPageCount = %d, want 4", cat.Units["armcom"].BuildPageCount)
		}
	})

	t.Run("download_lua_appends_product_to_builder_menu", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
				{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
			}, map[string][]string{"ARMCOM": {}})),
		})
		if got := cat.BuildMenus["armcom"].Buttons; !slices.Equal(got, []string{"ARMFLASH"}) {
			t.Fatalf("Buttons = %v, want [ARMFLASH]", got)
		}
	})

	t.Run("download_lua_multiple_files_sorted_file_order", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{{Builder: "ARMCOM", Menu: 2, Button: 0, Product: "ARMFLASH"}})),
			"download/zeta.lua":   []byte(buildLuaDownload([]luaDownloadMenuSpec{{Builder: "ARMCOM", Menu: 2, Button: 1, Product: "ARMFLASH"}})),
		})
		if len(cat.DownloadPlacements) != 2 || cat.DownloadPlacements[0].FileOrder != 0 || cat.DownloadPlacements[1].FileOrder != 1 {
			t.Fatalf("FileOrder wrong: %+v", cat.DownloadPlacements)
		}
	})

	t.Run("download_lua_sparse_button_slots_preserved", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 3, Button: 5, Product: "ARMFLASH"},
				{Builder: "ARMCOM", Menu: 3, Button: 1, Product: "ARMFLASH"},
			})),
		})
		page := cat.DownloadPlacementsForPage("ARMCOM", 2)
		if len(page) != 2 || page[0].Button != 5 || page[1].Button != 1 {
			t.Fatalf("DownloadPlacementsForPage = %+v", page)
		}
	})
}

func TestCatalogF14DownloadLua_Tier2_Boundary(t *testing.T) {
	t.Run("download_lua_first_item_missing_downloadable_emits_warning_and_sets_flag", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: false,
			})),
		})
		if !cat.Units["armflash"].Downloadable {
			t.Fatal("first download product should have Downloadable forced true")
		}
		want := "Hey!  Somebody forgot to set downloadable=1 for ARMFLASH"
		if !slices.Contains(cat.Warnings, want) {
			t.Fatalf("missing downloadable warning %q in %v", want, cat.Warnings)
		}
	})

	t.Run("download_lua_second_item_skips_downloadable_enforcement", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: false,
			})),
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 2, Button: 0, Product: "ARMCOM"},
				{Builder: "ARMCOM", Menu: 2, Button: 1, Product: "ARMFLASH"},
			})),
		})
		if cat.Units["armflash"].Downloadable {
			t.Fatal("second item in download file should not force Downloadable")
		}
	})

	t.Run("download_lua_unresolved_builder_still_enforces_first_product", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: false,
			})),
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "NO_SUCH_BUILDER", Menu: 2, Button: 0, Product: "ARMFLASH"},
			})),
		})
		if !cat.Units["armflash"].Downloadable {
			t.Fatal("unresolved builder should still enforce first product Downloadable")
		}
	})

	t.Run("download_lua_unresolved_product_still_raises_builder_page_count", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 5, Button: 0, Product: "NO_SUCH_UNIT"},
			})),
		})
		if cat.Units["armcom"].BuildPageCount != 5 {
			t.Fatalf("BuildPageCount = %d, want 5", cat.Units["armcom"].BuildPageCount)
		}
	})

	t.Run("download_lua_cutoff_above_30_buttons", func(t *testing.T) {
		baseButtons := make([]string, 31)
		for i := range baseButtons {
			baseButtons[i] = "ARMFLASH"
		}
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{
				{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
			}, map[string][]string{"ARMCOM": baseButtons})),
		})
		menu := cat.BuildMenus["armcom"]
		if len(menu.Buttons) != 31 || len(menu.AuthoredButtons) != 32 {
			t.Fatalf("Buttons=%d AuthoredButtons=%d, want 31 and 32", len(menu.Buttons), len(menu.AuthoredButtons))
		}
	})
}

func TestCatalogF15ClassicAILua_Tier1(t *testing.T) {
	t.Run("ai_lua_default_profile_compiles", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, nil)
		prof := cat.AIProfiles["default"]
		if prof == nil || prof.Weight("any", "ARMFLASH") != 100 || prof.Limit("any", "ARMFLASH") != 5 {
			t.Fatalf("unexpected default AIProfile: %+v", prof)
		}
	})

	t.Run("ai_lua_per_difficulty_plans_compile", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any":    {Limits: map[string]int{"ARMFLASH": 5}},
				"easy":   {Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 0.5}}, Limits: map[string]int{"ARMFLASH": 2}},
				"medium": {Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 0.8}}},
				"hard":   {Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 1.0}}, Limits: map[string]int{"ARMFLASH": 10}},
			})),
		})
		p := cat.AIProfiles["default"]
		if p.Weight("easy", "ARMFLASH") != 50 || p.Limit("easy", "ARMFLASH") != 2 || p.Limit("hard", "ARMFLASH") != 10 {
			t.Fatalf("difficulty plans mismatch: %+v", p.Plans)
		}
	})

	t.Run("ai_lua_extra_named_profile_discovered", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/rush.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 0.9}}},
			})),
		})
		// float32(0.9) * 100 truncates toward zero to 89, matching retail float32 weight store.
		if cat.AIProfiles["rush"] == nil || cat.AIProfiles["rush"].Weight("any", "ARMFLASH") != 89 {
			t.Fatalf("rush AI profile = %+v", cat.AIProfiles["rush"])
		}
	})

	t.Run("ai_lua_sequential_weight_multiplier_order_non_commutative", func(t *testing.T) {
		// 100 * 2.0 -> clamped to 100, then * 0.15 -> 15.
		// Reverse: 100 * 0.15 -> 15, then * 2.0 -> 30.
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/clamp_first.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Weights: []luaAIWeightDirective{
					{Type: "ARMFLASH", Factor: 2.0},
					{Type: "ARMFLASH", Factor: 0.15},
				}},
			})),
			"ai/scale_first.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Weights: []luaAIWeightDirective{
					{Type: "ARMFLASH", Factor: 0.15},
					{Type: "ARMFLASH", Factor: 2.0},
				}},
			})),
		})
		if got := cat.AIProfiles["clamp_first"].Weight("any", "ARMFLASH"); got != 15 {
			t.Fatalf("clamp_first weight = %d, want 15", got)
		}
		if got := cat.AIProfiles["scale_first"].Weight("any", "ARMFLASH"); got != 30 {
			t.Fatalf("scale_first weight = %d, want 30", got)
		}
	})

	t.Run("ai_lua_hash_parity_with_equivalent_txt", func(t *testing.T) {
		legacyFS, _ := mountMinimalLegacyCatalog(t)
		legacyCat, err := content.CompileWithOptions(legacyFS, content.Options{})
		if err != nil {
			t.Fatalf("legacy compile: %v", err)
		}
		luaCat, _ := compilePureLuaCatalog(t, nil)
		if luaCat.AIProfiles["default"].Hash != legacyCat.AIProfiles["default"].Hash {
			t.Fatalf("AIProfile hash mismatch: lua=%s legacy=%s", luaCat.AIProfiles["default"].Hash, legacyCat.AIProfiles["default"].Hash)
		}
	})
}

func TestCatalogF15ClassicAILua_Tier2_Boundary(t *testing.T) {
	t.Run("ai_lua_weight_clamps_to_0_and_100", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Weights: []luaAIWeightDirective{
					{Type: "ARMFLASH", Factor: -2.0},
					{Type: "ARMCOM", Factor: 5.0},
				}},
			})),
		})
		p := cat.AIProfiles["default"]
		if p.Weight("any", "ARMFLASH") != 0 || p.Weight("any", "ARMCOM") != 100 {
			t.Fatalf("clamped weights = flash:%d com:%d; want 0, 100", p.Weight("any", "ARMFLASH"), p.Weight("any", "ARMCOM"))
		}
	})

	t.Run("ai_lua_limit_negative_one_unlimited_and_zero", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Limits: map[string]int{"ARMFLASH": 0, "ARMCOM": -1}},
			})),
		})
		p := cat.AIProfiles["default"]
		if p.Limit("any", "ARMFLASH") != 0 || p.Limit("any", "ARMCOM") != -1 {
			t.Fatalf("limits = flash:%d com:%d; want 0, -1", p.Limit("any", "ARMFLASH"), p.Limit("any", "ARMCOM"))
		}
	})

	t.Run("ai_lua_missing_default_profile_is_fatal", func(t *testing.T) {
		files := buildMinimalLegacyCatalogMap(t)
		delete(files, "ai/default.txt")
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(files),
		}}, nil)
		if _, err := content.CompileWithOptions(fs, content.Options{}); err == nil {
			t.Fatal("expected error when both ai/default.txt and ai/default.lua are absent")
		}
	})

	t.Run("ai_lua_empty_plans_uses_defaults", func(t *testing.T) {
		cat, _ := compilePureLuaCatalog(t, map[string][]byte{
			"ai/default.lua": []byte("return {}\n"),
		})
		p := cat.AIProfiles["default"]
		if p.Weight("any", "ARMFLASH") != 100 || p.Limit("any", "ARMFLASH") != -1 {
			t.Fatalf("defaults mismatch: w=%d l=%d", p.Weight("any", "ARMFLASH"), p.Limit("any", "ARMFLASH"))
		}
	})

	t.Run("ai_lua_syntax_error_reports_path", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles),
		}}, []dirMountSpec{{
			Priority: 50, Files: map[string][]byte{"ai/default.lua": []byte("return { any = ")},
		}})
		_, err := content.CompileWithOptions(fs, content.Options{})
		if err == nil || !strings.Contains(err.Error(), "ai/default.lua") {
			t.Fatalf("expected error naming ai/default.lua, got %v", err)
		}
	})
}

func TestCatalogF16PrecedenceAndSimInputs_Tier1(t *testing.T) {
	t.Run("equal_mount_priority_lua_beats_legacy", func(t *testing.T) {
		files := buildMinimalLegacyCatalogMap(t)
		files["units/armflash.lua"] = []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "EqualMountLua", Side: "ARM", ObjectName: "ARMFLASH",
			MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
			MaxDamage: 654, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
			CanMove: true, CanAttack: true, Downloadable: true,
		}))
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "equal.hpi", Priority: 10, Files: archiveFilesFromMap(files),
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["armflash"].Name != "EqualMountLua" || cat.Units["armflash"].MaxDamage != 654 {
			t.Fatalf("equal-priority .lua did not beat .fbi: %+v", cat.Units["armflash"])
		}
	})

	t.Run("higher_priority_legacy_hpi_beats_lower_lua_hpi", func(t *testing.T) {
		baseFiles := buildMinimalLegacyCatalogMap(t)
		delete(baseFiles, "units/armflash.fbi")
		baseFiles["units/armflash.lua"] = []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "LowLua", Side: "ARM", ObjectName: "ARMFLASH",
			MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
			MaxDamage: 111, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
			CanMove: true, CanAttack: true, Downloadable: true,
		}))
		highFBI := []byte("[UNITINFO]\n{\n\tUnitName=ARMFLASH;\n\tName=HighHPIFBI;\n\tSide=ARM;\n\tObjectName=ARMFLASH;\n\tMovementClass=TANK2;\n\tSoundCategory=ARM_TANK;\n\tWeapon1=LASER_BASE;\n\tMaxDamage=999;\n\tFootprintX=2;\n\tFootprintZ=2;\n\tBuildCostMetal=100;\n\tBuildCostEnergy=900;\n\tCanMove=1;\n\tCanAttack=1;\n\tDownloadable=1;\n}\n")
		fs := mountOverlayVFS(t, []hpiMountSpec{
			{Name: "low.hpi", Priority: 10, Files: archiveFilesFromMap(baseFiles)},
			{Name: "high.hpi", Priority: 50, Files: []vfs.ArchiveFile{{Path: "units/armflash.fbi", Data: highFBI}}},
		}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["armflash"].Name != "HighHPIFBI" || cat.Units["armflash"].MaxDamage != 999 {
			t.Fatalf("higher-priority legacy HPI did not beat lower Lua HPI: %+v", cat.Units["armflash"])
		}
	})

	t.Run("higher_priority_lua_dir_beats_lower_legacy_hpi", func(t *testing.T) {
		cat, _ := compileWithOverlayDir(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "HighDirLua", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 777, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
			})),
		})
		if cat.Units["armflash"].Name != "HighDirLua" {
			t.Fatalf("got %q, want HighDirLua", cat.Units["armflash"].Name)
		}
	})

	t.Run("sim_inputs_freezes_lua_and_bos_inputs", func(t *testing.T) {
		cat, fs := compilePureLuaCatalog(t, nil)
		sources, err := content.CaptureSimulationSources(fs, "testmap")
		if err != nil {
			t.Fatalf("CaptureSimulationSources: %v", err)
		}
		inputs, err := content.FreezeSimulationInputs(sources, content.SimulationInputRequest{
			Catalog:           cat,
			MapOTA:            "maps/testmap.ota",
			MapTNT:            "maps/testmap.tnt",
			AIProfile:         "default",
			PreparingRuleName: "modern",
			PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatalf("FreezeSimulationInputs: %v", err)
		}
		var zero [32]byte
		if inputs.Digest() == zero {
			t.Fatal("frozen digest is zero")
		}
	})

	t.Run("sim_inputs_freezes_bos_include_headers", func(t *testing.T) {
		dirRoot := t.TempDir()
		cat1Files := map[string][]byte{
			"scripts/headers/shared.h": []byte("#define FLASH_VAL 10\n"),
			"scripts/armflash.bos":     []byte("#include \"scripts/headers/shared.h\"\npiece base, turret;\nCreate() { return (FLASH_VAL); }\n"),
		}
		baseFiles := buildMinimalLegacyCatalogMap(t)
		delete(baseFiles, "scripts/armflash.cob")
		hpiPath := writeHPIFile(t, t.TempDir()+"/base.hpi", archiveFilesFromMap(baseFiles), false)
		writeDirTree(t, dirRoot, cat1Files)

		mountNow := func() *vfs.FS {
			fs := vfs.New()
			t.Cleanup(func() { _ = fs.Close() })
			if _, err := fs.MountArchive(hpiPath, 10); err != nil {
				t.Fatal(err)
			}
			if err := fs.MountDirectory(dirRoot, 50); err != nil {
				t.Fatal(err)
			}
			return fs
		}

		fs1 := mountNow()
		cat1, err := content.CompileWithOptions(fs1, content.Options{})
		if err != nil {
			t.Fatalf("Compile(1): %v", err)
		}
		src1, err := content.CaptureSimulationSources(fs1, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in1, err := content.FreezeSimulationInputs(src1, content.SimulationInputRequest{
			Catalog: cat1, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}

		// Edit included header on disk; sealed in1 stays unchanged, new capture in2 changes digest!
		writeDirTree(t, dirRoot, map[string][]byte{
			"scripts/headers/shared.h": []byte("#define FLASH_VAL 99\n"),
		})
		fs2 := mountNow()
		cat2, err := content.CompileWithOptions(fs2, content.Options{})
		if err != nil {
			t.Fatalf("Compile(2): %v", err)
		}
		src2, err := content.CaptureSimulationSources(fs2, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in2, err := content.FreezeSimulationInputs(src2, content.SimulationInputRequest{
			Catalog: cat2, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}
		if in1.Digest() == in2.Digest() {
			t.Fatal("editing #include header did not change SimulationInputs.Digest")
		}
	})
}

func TestCatalogF16PrecedenceAndSimInputs_Tier2_Boundary(t *testing.T) {
	t.Run("sim_inputs_rejects_stale_catalog_after_lua_edit", func(t *testing.T) {
		dirRoot := t.TempDir()
		_, fs1 := func() (*content.Catalog, *vfs.FS) {
			files := map[string][]byte{
				"scripts/armflash.bos": []byte("piece base, turret;\nCreate() { return (1); }\n"),
			}
			writeDirTree(t, dirRoot, files)
			baseFiles := buildMinimalLegacyCatalogMap(t)
			delete(baseFiles, "scripts/armflash.cob")
			hpiPath := writeHPIFile(t, t.TempDir()+"/base.hpi", archiveFilesFromMap(baseFiles), false)
			fs := vfs.New()
			t.Cleanup(func() { _ = fs.Close() })
			_, _ = fs.MountArchive(hpiPath, 10)
			_ = fs.MountDirectory(dirRoot, 50)
			return nil, fs
		}()
		staleCat, err := content.CompileWithOptions(fs1, content.Options{})
		if err != nil {
			t.Fatalf("stale compile: %v", err)
		}
		writeDirTree(t, dirRoot, map[string][]byte{
			"scripts/armflash.bos": []byte("piece base, turret;\nCreate() { return (2); }\n"),
		})
		src2, err := content.CaptureSimulationSources(fs1, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		_, err = content.FreezeSimulationInputs(src2, content.SimulationInputRequest{
			Catalog: staleCat, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if !errors.Is(err, content.ErrSimulationInputNotCaptured) {
			t.Fatalf("expected ErrSimulationInputNotCaptured, got %v", err)
		}
	})

	t.Run("sim_inputs_sealed_view_blocks_uncaptured_lua", func(t *testing.T) {
		cat, fs := compilePureLuaCatalog(t, nil)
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
		if _, err := in.Filesystem().ReadFileLimit("units/uncaptured.lua", 1024); !errors.Is(err, vfs.ErrNotFound) {
			t.Fatalf("expected vfs.ErrNotFound for uncaptured lua, got %v", err)
		}
		if len(in.UncapturedLookups()) == 0 {
			t.Fatal("expected uncaptured lookup recorded")
		}
	})

	t.Run("equal_priority_lua_wins_across_all_8_families", func(t *testing.T) {
		merged := buildMinimalLegacyCatalogMap(t)
		merged["units/armflash.lua"] = []byte(buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "LuaUnitWin", Side: "ARM", ObjectName: "ARMFLASH",
			MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
			MaxDamage: 555, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
			CanMove: true, CanAttack: true, Downloadable: true,
		}))
		merged["weapons/weapons.lua"] = []byte(buildLuaWeaponsFile(luaWeaponSpec{
			Key: "LASER_BASE", HasID: true, ID: 1, Name: "LuaWpnWin", Range: 410, DamageDefault: 50,
		}))
		merged["features/natural/rocks.lua"] = []byte(buildLuaFeaturesFile(luaFeatureSpec{
			Key: "ROCK01", Description: "LuaRock", Object: "ROCK01", Metal: 77,
		}))
		merged["gamedata/sidedata.lua"] = []byte(buildLuaSideData(512, []luaSideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"},
		}, map[string][]string{"ARMCOM": {"ARMFLASH"}}))
		merged["gamedata/moveinfo.lua"] = []byte(buildLuaMoveInfo([]luaMoveClassSpec{
			{Name: "KBOT2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(44)},
			{Name: "TANK2", FootprintX: 2, FootprintZ: 2, MaxSlope: intPtr(22)},
		}))
		merged["gamedata/sound.lua"] = []byte(buildLuaSound([]luaSoundCatSpec{
			{Name: "ARM_COM", Events: map[string]string{"select1": "luasound1"}},
			{Name: "ARM_TANK", Events: map[string]string{"select1": "luasound2"}},
		}))
		merged["gamedata/allsound.lua"] = []byte(buildLuaAllSound([]luaSoundAliasSpec{
			{Alias: "luaalias", Sound: "luasound1"},
		}))
		merged["download/armcom.lua"] = []byte(buildLuaDownload([]luaDownloadMenuSpec{
			{Builder: "ARMCOM", Menu: 3, Button: 2, Product: "ARMFLASH"},
		}))
		merged["ai/default.lua"] = []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
			"any": {Limits: map[string]int{"ARMFLASH": 9}},
		}))

		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "dual.hpi", Priority: 10, Files: archiveFilesFromMap(merged),
		}}, nil)
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions: %v", err)
		}
		if cat.Units["armflash"].Name != "LuaUnitWin" ||
			cat.Weapons["laser_base"].Name != "LuaWpnWin" ||
			cat.Features["rock01"].Metal != 77 ||
			cat.Sides[0].BaseHeight != 512 ||
			cat.Movement["kbot2"].MaxSlope != 44 ||
			cat.Sounds["arm_com"].Slots[1].Variants[0] != "luasound1" ||
			cat.Aliases["luaalias"] == nil ||
			cat.Units["armcom"].BuildPageCount != 3 ||
			cat.AIProfiles["default"].Limit("any", "ARMFLASH") != 9 {
			t.Fatal("not all 8 Lua families won over equal-priority legacy files")
		}
	})

	t.Run("sim_inputs_hash_independent_of_mount_provenance_for_equivalent_bos", func(t *testing.T) {
		catA, fsA := compilePureLuaCatalog(t, nil)
		srcA, err := content.CaptureSimulationSources(fsA, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inA, err := content.FreezeSimulationInputs(srcA, content.SimulationInputRequest{
			Catalog: catA, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}

		catB, fsB := compilePureLuaCatalog(t, nil)
		srcB, err := content.CaptureSimulationSources(fsB, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		inB, err := content.FreezeSimulationInputs(srcB, content.SimulationInputRequest{
			Catalog: catB, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}
		if inA.Digest() != inB.Digest() {
			t.Fatalf("SimulationInputs digest varied across temp dirs: %x vs %x", inA.Digest(), inB.Digest())
		}
	})

	t.Run("sim_inputs_ai_lua_profile_recorded_in_manifest", func(t *testing.T) {
		cat, fs := compilePureLuaCatalog(t, map[string][]byte{
			"ai/custom.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"any": {Limits: map[string]int{"ARMFLASH": 3}},
			})),
		})
		src, err := content.CaptureSimulationSources(fs, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in, err := content.FreezeSimulationInputs(src, content.SimulationInputRequest{
			Catalog: cat, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "custom", PreparingRuleName: "modern", PreparingRuleBase: "modern",
		})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range in.Manifest() {
			if e.Family == content.SimulationFamilyAI && e.Presence == content.SimulationInputPresent && strings.Contains(e.Key, "custom") {
				found = true
			}
		}
		if !found {
			t.Fatalf("custom Lua AI profile not recorded in manifest: %+v", in.Manifest())
		}
	})
}
