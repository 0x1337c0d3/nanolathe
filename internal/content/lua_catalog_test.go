package content

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func mountLuaDirFS(t *testing.T, files map[string]string) *vfs.FS {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fs := vfs.New()
	t.Cleanup(func() { fs.Close() })
	if err := fs.MountDirectory(dir, 10); err != nil {
		t.Fatal(err)
	}
	return fs
}

func sideLuaAnchors() string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, a := range sideAnchorNames {
		b.WriteString("\t" + a + " = { x1 = 1, y1 = 2, x2 = 3, y2 = 4 },\n")
	}
	b.WriteString("}")
	return b.String()
}

func TestDualFormatMountAndTieBreakPrecedence(t *testing.T) {
	// 1. Equal mount (same priority & mount order): .lua beats legacy .tdf/.fbi/.txt.
	equalDir := t.TempDir()
	for rel, body := range map[string]string{
		"gamedata/moveinfo.tdf": "[CLASS0]{Name=LEGACY_MOVE;MaxSlope=10;}",
		"gamedata/moveinfo.lua": `return { classes = { { name = "LUA_MOVE", maxslope = 25 } } }`,
		"ai/default.txt":        "plan any\nweight ARMPW 0.2\n",
		"ai/default.lua":        `return { any = { weights = { ARMPW = 0.7 } } }`,
	} {
		full := filepath.Join(equalDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fsEqual := vfs.New()
	defer fsEqual.Close()
	if err := fsEqual.MountDirectory(equalDir, 10); err != nil {
		t.Fatal(err)
	}
	moves, err := CompileMovement(fsEqual)
	if err != nil {
		t.Fatalf("CompileMovement equal mount: %v", err)
	}
	if moves["lua_move"] == nil || moves["legacy_move"] != nil || moves["lua_move"].MaxSlope != 25 {
		t.Fatalf("equal mount movement = %+v, want LUA_MOVE winning over moveinfo.tdf", moves)
	}
	profiles, err := CompileAIProfiles(fsEqual)
	if err != nil {
		t.Fatalf("CompileAIProfiles equal mount: %v", err)
	}
	if got := profiles["default"].Weight("any", "ARMPW"); got != 69 {
		t.Fatalf("equal mount AI weight = %d, want 69 from default.lua (float32(0.7)*100)", got)
	}

	// 2. Higher priority mount holding legacy .tdf beats lower priority mount holding .lua.
	lowDir := t.TempDir()
	highDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(lowDir, "gamedata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(highDir, "gamedata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lowDir, "gamedata", "moveinfo.lua"), []byte(`return { classes = { { name = "LOW_LUA", maxslope = 25 } } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(highDir, "gamedata", "moveinfo.tdf"), []byte("[CLASS0]{Name=HIGH_TDF;MaxSlope=12;}"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsOverlay := vfs.New()
	defer fsOverlay.Close()
	if err := fsOverlay.MountDirectory(lowDir, 10); err != nil {
		t.Fatal(err)
	}
	if err := fsOverlay.MountDirectory(highDir, 20); err != nil {
		t.Fatal(err)
	}
	movesOverlay, err := CompileMovement(fsOverlay)
	if err != nil {
		t.Fatalf("CompileMovement overlay: %v", err)
	}
	if movesOverlay["high_tdf"] == nil || movesOverlay["low_lua"] != nil || movesOverlay["high_tdf"].MaxSlope != 12 {
		t.Fatalf("higher mount TDF did not beat lower mount Lua: %+v", movesOverlay)
	}
}

func TestLuaUnitsParitySnakeCaseCanBuildAndSC24(t *testing.T) {
	fbi := `[UNITINFO]
{
	UnitName=ARMPW;
	Name=Peewee;
	FrenchName=Fantassin;
	Description=Infantry Kbot;
	FrenchDescription=Kbot Infanterie;
	Side=ARM;
	ObjectName=ARMPW;
	Category=ARM KBOT LEVEL1 WEAPON NOTAIR NOTSUB;
	SoundCategory=ARM_KBOT;
	Corpse=armpw_dead;
	MovementClass=KBOT2;
	Weapon1=EMG;
	ExplodeAs=SMALL_UNITEX;
	SelfDestructAs=SMALL_UNIT;
	WPRI_badTargetCategory=VTOL;
	BuildCostEnergy=900;
	BuildCostMetal=45;
	BuildTime=1420;
	WorkerTime=70000;
	MaxDamage=300;
	MaxVelocity=2.8;
	TurnRate=1025;
	CloakCost=450;
	SightDistance=280;
	StandingMoveOrder=2;
	StandingFireOrder=2;
	CanMove=1;
	CanAttack=2;
	CanGuard=3;
	Builder=0;
	NoRestrict=1;
	Rotations=SE;
	VeterancyThresholds=5 12 20;
	TEDClass=Kbot;
}`
	luaUnit := `return unit {
	id = "ARMPW",
	name = "Peewee",
	french_name = "Fantassin",
	description = "Infantry Kbot",
	french_description = "Kbot Infanterie",
	side = "ARM",
	object_name = "ARMPW",
	category = "ARM KBOT LEVEL1 WEAPON NOTAIR NOTSUB",
	sound_category = "ARM_KBOT",
	corpse = "armpw_dead",
	movement_class = "KBOT2",
	weapon_1 = "EMG",
	explode_as = "SMALL_UNITEX",
	self_destruct_as = "SMALL_UNIT",
	wpri_bad_target_category = "VTOL",
	build_cost_energy = 900,
	build_cost_metal = 45,
	build_time = 1420,
	worker_time = 70000,
	max_damage = 300,
	max_velocity = 2.8,
	turn_rate = 1025,
	cloak_cost = 450,
	sight_distance = 280,
	standing_move_order = 2,
	standing_fire_order = 2,
	can_move = true,
	can_attack = 2,
	can_guard = 3,
	builder = false,
	no_restrict = 1,
	rotations = "SE",
	veterancy_thresholds = { 5, 12, 20 },
	TEDClass = "Kbot",
}`

	resFBI, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/armpw.fbi", data: fbi}), "french")
	if err != nil {
		t.Fatalf("compile FBI unit: %v", err)
	}
	resLua, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/armpw.lua", data: luaUnit}), "french")
	if err != nil {
		t.Fatalf("compile Lua unit: %v", err)
	}
	uf, ul := resFBI.units["armpw"], resLua.units["armpw"]
	if uf == nil || ul == nil {
		t.Fatalf("missing compiled units: fbi=%v lua=%v", uf, ul)
	}
	if uf.Hash != ul.Hash {
		t.Fatalf("FBI vs Lua unit hash mismatch:\nFBI: %+v\nLua: %+v", uf, ul)
	}
	if ul.Name != "Fantassin" || ul.Description != "Kbot Infanterie" || ul.CanAttack || !ul.CanGuard || ul.MinCloakDistance != 80 || ul.WorkerTime != 4464 {
		t.Fatalf("Lua unit parity fields: %+v", ul)
	}
	if _, hasID := ul.Unknown["id"]; hasID || ul.Unknown["TEDClass"] != "Kbot" {
		t.Fatalf("Lua unit Unknown = %v, want TEDClass only (no id)", ul.Unknown)
	}

	// SC24: loose .fbi is dropped, while loose .lua is admitted!
	looseFS := newLooseUnitFS(newFixtureFS(t,
		fixtureFile{path: "units/loosefbi.fbi", data: `[UNITINFO]{UnitName=LOOSEFBI;}`},
		fixtureFile{path: "units/looselua.lua", data: `return { unitname = "LOOSELUA", builder = true, canbuild = { "ARMSOLAR", "ARMMEX" } }`},
	), "units/loosefbi.fbi", "units/looselua.lua")
	resLoose, err := compileUnitsWithLanguage(looseFS, "")
	if err != nil {
		t.Fatalf("compile loose units: %v", err)
	}
	if resLoose.units["loosefbi"] != nil {
		t.Fatal("loose .fbi unit must remain dropped under SC24")
	}
	if resLoose.units["looselua"] == nil || len(resLoose.canBuild["looselua"]) != 2 {
		t.Fatalf("loose .lua unit must be admitted with inline canbuild: units=%v canBuild=%v", resLoose.units, resLoose.canBuild)
	}
}

func TestLuaWeaponsParityDamageSC24AndFactions(t *testing.T) {
	tdf := `[LASER]
{
	ID=10;
	name=Light Laser;
	range=300;
	weaponvelocity=450;
	reloadtime=1.2;
	minbarrelangle=-15;
	soundstart=lasrfir1;
	soundhit=lasrhit1;
	nottoair=2;
	beamweapon=1;
	[DAMAGE]
	{
		default=40;
		ARMCOM=25;
	}
}`
	luaGrouped := `return {
	LASER = {
		id = 10,
		name = "Light Laser",
		range = 300,
		weapon_velocity = 450,
		reload_time = 1.2,
		min_barrel_angle = -15,
		sound_start = "lasrfir1",
		sound_hit = "lasrhit1",
		not_to_air = 2,
		beam_weapon = true,
		damage = {
			default = 40,
			ARMCOM = 25,
		},
	},
}`

	resTDF, err := compileWeapons(newFixtureFS(t, fixtureFile{path: "weapons/w.tdf", data: tdf}), RetailLimits())
	if err != nil {
		t.Fatalf("compile TDF weapon: %v", err)
	}
	resLua, err := compileWeapons(newFixtureFS(t, fixtureFile{path: "weapons/w.lua", data: luaGrouped}), RetailLimits())
	if err != nil {
		t.Fatalf("compile Lua weapon: %v", err)
	}
	wt, wl := resTDF.weapons["laser"], resLua.weapons["laser"]
	if wt == nil || wl == nil || wt.Hash != wl.Hash {
		t.Fatalf("TDF vs Lua weapon mismatch:\nTDF=%+v\nLua=%+v", wt, wl)
	}
	if wl.NotToAir || len(resLua.soundPaths) != 2 {
		t.Fatalf("NotToAir=%v soundPaths=%v", wl.NotToAir, resLua.soundPaths)
	}

	// Same-ID overwrite, ID -1 scratch, SC24 loose .tdf skip vs loose .lua admission, gamedata/weapons.lua ignored.
	fs := newLooseUnitFS(newFixtureFS(t,
		fixtureFile{path: "gamedata/weapons.lua", data: `return { INERT = { id = 10, range = 999 } }`},
		fixtureFile{path: "weapons/a.lua", data: `return { weapons = { FIRST = { id = 10, range = 100, soundstart = "s1", damage = { ARMCOM = 5 } }, SCRATCH1 = { name = "s1", soundhit = "h1" } } }`},
		fixtureFile{path: "weapons/b.lua", data: `return { { key = "SECOND", id = 10, range = 200, damage = { default = 50, CORCOM = 9 } }, { key = "SCRATCH2", name = "s2" } }`},
		fixtureFile{path: "weapons/loose_tdf.tdf", data: `[LOOSETDF]{ ID=11; range=100; }`},
		fixtureFile{path: "weapons/loose_lua.lua", data: `return { LOOSELUA = { id = 12, range = 333 } }`},
	), "weapons/loose_tdf.tdf", "weapons/loose_lua.lua")

	res, err := compileWeapons(fs, RetailLimits())
	if err != nil {
		t.Fatalf("compileWeapons: %v", err)
	}
	if res.weapons["inert"] != nil || res.weapons["loosetdf"] != nil || res.weapons["looselua"] == nil {
		t.Fatalf("weapon discovery rules violated: %v", keysOf(res.weapons))
	}
	sec := res.weapons["second"]
	if sec == nil || sec.Range != 200 || sec.DamageDefault != 50 {
		t.Fatalf("overwrite weapon = %+v", sec)
	}
	if d, ok := sec.DamageOverride("ARMCOM"); !ok || d != 5 {
		t.Fatalf("prior damage override lost across overwrite: %d, %v", d, ok)
	}
	if len(res.duplicates) != 2 || res.duplicates[0].ID != -1 || res.duplicates[1].ID != 10 {
		t.Fatalf("duplicates = %+v", res.duplicates)
	}
}

func TestLuaFeaturesParityForcedNamesAndSuccessors(t *testing.T) {
	tdf := `[DragonsTeeth]
{
	Description=Dragon's Teeth;
	FootPrintX=1;
	FootPrintZ=1;
	Metal=10;
	SparkTime=1.5;
	flamable=1;
	featurereclamate=DT_HEAP;
	featurereclamamate=TYPO_IGNORED;
}
[DT_HEAP]
{
	Description=Rubble;
}`
	luaFeat := `return {
	DragonsTeeth = {
		description = "Dragon's Teeth",
		footprint_x = 1,
		footprint_z = 1,
		metal = 10,
		spark_time = 1.5,
		flamable = true,
		featurereclamate = "DT_HEAP",
		featurereclamamate = "TYPO_IGNORED",
	},
	DT_HEAP = {
		description = "Rubble",
	},
}`

	ft, err := CompileFeatures(mountLuaDirFS(t, map[string]string{"features/walls/w.tdf": tdf}))
	if err != nil {
		t.Fatalf("CompileFeatures TDF: %v", err)
	}
	fl, err := CompileFeatures(mountLuaDirFS(t, map[string]string{"features/walls/w.lua": luaFeat}))
	if err != nil {
		t.Fatalf("CompileFeatures Lua: %v", err)
	}
	dtT, dtL := ft["dragonsteeth"], fl["dragonsteeth"]
	if dtT == nil || dtL == nil || dtT.Hash != dtL.Hash {
		t.Fatalf("TDF vs Lua feature mismatch:\nTDF=%+v\nLua=%+v", dtT, dtL)
	}
	if !dtL.NoDrawUnderGray || !dtL.Autoreclaimable || dtL.SparkTime != 45 || dtL.FeatureReclamateDef != fl["dt_heap"] || dtL.Unknown["featurereclamamate"] != "TYPO_IGNORED" {
		t.Fatalf("Lua feature semantics failed: %+v", dtL)
	}

	// Missing successor remains fatal verbatim.
	_, err = CompileFeatures(mountLuaDirFS(t, map[string]string{"features/bad/f.lua": `return { A = { featuredead = "MISSING_FEAT" } }`}))
	if err == nil || err.Error() != `Record "MISSING_FEAT" missing from feature files` {
		t.Fatalf("missing feature successor err = %v", err)
	}
}

func TestLuaSidesBuildMenusMovementSoundsDownloadsAndFactions(t *testing.T) {
	anchors := sideLuaAnchors()
	sidedataLua := `return {
	baseheight = 480,
	sides = {
		{
			name = "ARM",
			nameprefix = "ARM",
			commander = "ARMCOM",
			font = "console",
			fontgui = "armbutt",
			anchors = ` + anchors + `,
		},
	},
	canbuild = {
		ARMCOM = { "ARMSOLAR", "ARMLAB" },
	},
}`
	sidedataTDF := sideSection(0, "ARM", "ARMCOM") + "[CANBUILD]{[ARMCOM]{canbuild1=ARMSOLAR;canbuild2=ARMLAB;}}"

	sidesLua, err := CompileSides(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.lua", data: sidedataLua}))
	if err != nil {
		t.Fatalf("CompileSides Lua: %v", err)
	}
	sidesTDF, err := CompileSides(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.tdf", data: sidedataTDF}))
	if err != nil {
		t.Fatalf("CompileSides TDF: %v", err)
	}
	if len(sidesLua) != 1 || sidesLua[0].Hash != sidesTDF[0].Hash {
		t.Fatalf("sides hash mismatch: lua=%+v tdf=%+v", sidesLua[0], sidesTDF[0])
	}

	menusLua, err := CompileBuildMenus(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.lua", data: sidedataLua}))
	if err != nil {
		t.Fatalf("CompileBuildMenus Lua: %v", err)
	}
	menusTDF, err := CompileBuildMenus(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.tdf", data: sidedataTDF}))
	if err != nil {
		t.Fatalf("CompileBuildMenus TDF: %v", err)
	}
	if menusLua["armcom"].Hash != menusTDF["armcom"].Hash {
		t.Fatalf("buildmenu hash mismatch: lua=%+v tdf=%+v", menusLua["armcom"], menusTDF["armcom"])
	}

	// Sound categories & aliases.
	soundLua := `return {
	categories = {
		ZETA_FIRST = { select1 = "ZetaSel", select1text = "Zeta", underattack = { { sound = "ua1", text = "Under Attack!" } } },
		{ name = "ALPHA_SECOND", select1 = "AlphaSel" },
	},
}`
	allSoundLua := `return {
	aliases = {
		{ alias = "ZetaSel", sound = "sounds/zeta.wav" },
		EmptySound = { sound = "" },
		NoSoundKey = {},
	},
}`
	soundFS := newFixtureFS(t,
		fixtureFile{path: "gamedata/sound.lua", data: soundLua},
		fixtureFile{path: "gamedata/allsound.lua", data: allSoundLua},
	)
	sd, err := CompileSounds(soundFS)
	if err != nil {
		t.Fatalf("CompileSounds Lua: %v", err)
	}
	if len(sd.CategoryOrder) != 2 || sd.CategoryOrder[0].Name != "ZETA_FIRST" || sd.CategoryOrder[1].Name != "ALPHA_SECOND" {
		t.Fatalf("sound order = %+v", sd.CategoryOrder)
	}
	if got := (&Catalog{Sounds: sd.Categories, SoundCategoryOrder: sd.CategoryOrder}).ResolveSoundCategory("1"); got == nil || got.Name != "ALPHA_SECOND" {
		t.Fatalf("sound ordinal fallback = %+v", got)
	}
	if len(sd.AliasOrder) != 2 || sd.Aliases["emptysound"] == nil || sd.Aliases["nosoundkey"] != nil {
		t.Fatalf("sound aliases = %+v", sd.Aliases)
	}

	// Syntax/runtime error in optional sound.lua must propagate fatally with logical path.
	badSoundFS := newFixtureFS(t, fixtureFile{path: "gamedata/sound.lua", data: `return { categories = `})
	if _, err := CompileSounds(badSoundFS); err == nil || !strings.Contains(err.Error(), "gamedata/sound.lua") {
		t.Fatalf("bad sound.lua err = %v, want fatal *luadata.Error with path", err)
	}

	tntBytes := make([]byte, 0x40)
	binary.LittleEndian.PutUint32(tntBytes[0:], 0x2000)
	binary.LittleEndian.PutUint32(tntBytes[0x28:], ^uint32(0))

	// Download menus: page vs raw menu=0, downloadable warning, <=30 cutoff, and full Catalog with inline canbuild + Lua factions.
	fullFS := mountFixtureArchives(t, map[string]string{
		"gamedata/sidedata.lua":      sidedataLua,
		"gamedata/moveinfo.lua":      `return { classes = { { name = "TANK2", footprintx = 2, footprintz = 2, maxslope = 20 } } }`,
		"gamedata/sound.lua":         soundLua,
		"gamedata/allsound.lua":      allSoundLua,
		"units/armcom.lua":           `return unit { unitname = "ARMCOM", side = "ARM", builder = true, objectname = "ARMCOM", canbuild = { "ARMMEX" } }`,
		"units/armmex.lua":           `return unit { unitname = "ARMMEX", side = "ARM", objectname = "ARMCOM" }`,
		"units/armdl.lua":            `return unit { unitname = "ARMDL", side = "ARM", objectname = "ARMCOM" }`,
		"units/packunit.lua":         `return unit { unitname = "PACKUNIT", side = "ARM", objectname = "ARMCOM" }`,
		"weapons/base.lua":           `return { NOWEAPON = { id = 0 }, ARM_LASER = { id = 1, range = 200, damage = { default = 10 } } }`,
		"features/rock/rock.lua":     `return { ROCK = { metal = 5 } }`,
		"download/armdl.lua":         `return { menus = { { builder = "ARMCOM", page = 1, button = 0, unit = "ARMDL" }, { builder = "ARMCOM", menu = 0, button = 1, unit = "ARMMEX" } } }`,
		"ai/default.lua":             `return { any = { weights = { ARMMEX = 0.5 } } }`,
		"factions/pack/sidedata.lua": `return { sides = {}, canbuild = {} }`,
		"factions/pack/moveinfo.lua": `return { classes = { { name = "PACK_MOVE", footprintx = 3, footprintz = 3 } } }`,
		"factions/pack/sound.lua":    `return { categories = { PACK_SND = { select1 = "psel" } } }`,
		"factions/pack/weapons.lua":  `return { PACK_GUN = { id = 1, range = 300 } }`,
		"factions/pack/damage.lua":   `return { ARM_LASER = { packunit = 77 } }`,
		"factions/pack/download.lua": `return { menus = { { builder = "ARMCOM", unit = "PACKUNIT" } } }`,
		"objects3d/armcom.3do":       string(frozenFixtureModel(t, 1, 8)),
		"scripts/armcom.cob":         string(frozenFixtureCOB([]uint32{frozenFixtureCreate}, []string{"Create"}, []uint32{0}, []string{"base"})),
		"scripts/armmex.cob":         string(frozenFixtureCOB([]uint32{frozenFixtureCreate}, []string{"Create"}, []uint32{0}, []string{"base"})),
		"scripts/armdl.cob":          string(frozenFixtureCOB([]uint32{frozenFixtureCreate}, []string{"Create"}, []uint32{0}, []string{"base"})),
		"scripts/packunit.cob":       string(frozenFixtureCOB([]uint32{frozenFixtureCreate}, []string{"Create"}, []uint32{0}, []string{"base"})),
		"maps/test.ota":              "[GlobalHeader]{}",
		"maps/test.tnt":              string(tntBytes),
		"gamedata/los.tdf":           "[TABLEINFO]{numtables=1;}[TABLE1]{numlines=1;line1=1,1,1;}",
		"gamedata/meteor.tdf":        "[DEFAULT]{}",
		"anims/vismasks.gaf":         string(frozenFixtureGAF(t, "vismask", 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)),
	})

	cat, err := Compile(fullFS)
	if err != nil {
		t.Fatalf("Compile full Lua catalog: %v", err)
	}
	if err := cat.Validate(); err != nil {
		t.Fatalf("Catalog.Validate: %v", err)
	}
	if cat.BuildMenus["armcom"] == nil || len(cat.BuildMenus["armcom"].BaseButtons()) != 1 || cat.BuildMenus["armcom"].BaseButtons()[0] != "ARMMEX" {
		t.Fatalf("inline unit canbuild not merged: %+v", cat.BuildMenus["armcom"])
	}
	if len(cat.BuildMenus["armcom"].Buttons) != 4 || cat.BuildMenus["armcom"].Buttons[1] != "ARMDL" || cat.BuildMenus["armcom"].Buttons[3] != "PACKUNIT" {
		t.Fatalf("download + faction menu merge: %+v", cat.BuildMenus["armcom"].Buttons)
	}
	if cat.Units["armcom"].BuildPageCount != 3 || !cat.Units["armdl"].Downloadable {
		t.Fatalf("BuildPageCount=%d Downloadable=%v", cat.Units["armcom"].BuildPageCount, cat.Units["armdl"].Downloadable)
	}
	foundWarn := false
	for _, w := range cat.Warnings {
		if w == "Hey!  Somebody forgot to set downloadable=1 for ARMDL" {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("missing downloadable=1 warning in %v", cat.Warnings)
	}
	if d, ok := cat.Weapons["arm_laser"].DamageOverride("PACKUNIT"); !ok || d != 77 {
		t.Fatalf("faction damage.lua = %d, %v", d, ok)
	}
	if cat.Weapons["pack_gun"] == nil || cat.Weapons["pack_gun"].ID != 257 {
		t.Fatalf("faction weapons.lua = %+v", cat.Weapons["pack_gun"])
	}
	if cat.Movement["pack_move"] == nil || cat.Sounds["pack_snd"] == nil {
		t.Fatalf("faction move/sound missing")
	}
}

func TestLuaAIProfileParityAndFreezeWithRequireDeps(t *testing.T) {
	txt := "plan any\nweight ARMPW 0.5\nweight ARMPW 0.5\nlimit LEVEL1 3\nplan hard\nweight ARMCOM 0.2\n"
	luaSrc := `return {
	any = {
		weights = {
			{ "ARMPW", 0.5 },
			{ type = "ARMPW", factor = 0.5 },
		},
		limits = { LEVEL1 = 3 },
	},
	hard = {
		weights = { ARMCOM = 0.2 },
	},
}`
	profTXT, err := ParseAIProfile([]byte(txt), "default", Provenance{})
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := luadata.Eval([]byte(luaSrc), "ai/default.lua", nil, luadata.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	tblTyped, _ := tbl.AsTable()
	profLua, dirs, lastPlan, err := ParseLuaAIProfile(nil, tblTyped, "ai/default.lua", "default", Provenance{})
	if err != nil {
		t.Fatal(err)
	}
	if profTXT.Hash != profLua.Hash {
		t.Fatalf("AIProfile hash mismatch: txt=%s lua=%s", profTXT.Hash, profLua.Hash)
	}
	if profLua.Weight("any", "ARMPW") != 25 || profLua.Limit("any", "LEVEL1") != 3 || lastPlan != "hard" || len(dirs) != 6 {
		t.Fatalf("Lua AI profile mismatch: w=%d l=%d last=%s dirs=%+v", profLua.Weight("any", "ARMPW"), profLua.Limit("any", "LEVEL1"), lastPlan, dirs)
	}

	// FreezeSimulationInputs tracks require'd sub-modules in provenance and invalidates Digest on sub-module change.
	f := newFrozenFixture(t)
	f.write(t, "ai/shared.lua", []byte(`return { factor = 0.5 }`))
	f.write(t, "ai/custom.lua", []byte(`local s = require("ai/shared"); return { any = { weights = { ARMPW = s.factor } } }`))
	f.fs = mountFrozenFixture(t, f.root)

	inputs1 := f.freeze(t, SimulationInputRequest{AIProfile: "custom"})
	entry1, ok := manifestEntry(inputs1, SimulationFamilyAI, "ai/custom.lua")
	if !ok || entry1.Presence != SimulationInputPresent {
		t.Fatalf("Lua AI manifest entry = %+v, %v", entry1, ok)
	}
	var provFiles []string
	for _, p := range inputs1.Provenance() {
		if p.Family == SimulationFamilyAI && p.Key == "ai/custom.lua" {
			for _, sf := range p.Files {
				provFiles = append(provFiles, sf.LogicalPath)
			}
		}
	}
	if len(provFiles) != 2 || provFiles[0] != "ai/custom.lua" || provFiles[1] != "ai/shared.lua" {
		t.Fatalf("AI provenance files = %v, want [ai/custom.lua ai/shared.lua]", provFiles)
	}

	// Editing the require'd sub-module must change the frozen SimulationInputs digest.
	f.write(t, "ai/shared.lua", []byte(`return { factor = 0.25 }`))
	inputs2 := f.freeze(t, SimulationInputRequest{AIProfile: "custom"})
	if inputs2.Digest() == inputs1.Digest() {
		t.Fatal("editing require'd AI sub-module did not change SimulationInputs.Digest")
	}

	// Missing profile falls back to ai/default.lua when present over ai/default.txt.
	f.write(t, "ai/default.lua", []byte(`return { any = { weights = { ARMPW = 0.8 } } }`))
	f.fs = mountFrozenFixture(t, f.root)
	fb := f.freeze(t, SimulationInputRequest{AIProfile: "missing_prof"})
	fbEntry, ok := manifestEntry(fb, SimulationFamilyAI, "ai/missing_prof.lua")
	if !ok || fbEntry.Presence != SimulationInputFallback || fbEntry.FallbackKey != "ai/default.lua" {
		t.Fatalf("Lua AI fallback entry = %+v, %v", fbEntry, ok)
	}

	// Verify err propagation for malformed Lua in optional family.
	if _, err := luadata.EvalFSWithOptions(mountLuaDirFS(t, nil), "ai/nope.lua", luadata.EvalOptions{Limits: luadata.DefaultLimits()}); !errors.Is(err, vfs.ErrNotFound) {
		t.Fatalf("expected ErrNotFound wrapped in luadata.Error, got %v", err)
	}
}

func TestLuaBoundaryRulesMovementAllSoundDownloadAndSideErrors(t *testing.T) {
	// 1. Movement: >32 classes in Lua, defaults (255/10000/-10000), chained badslope, 3 clamps.
	var clsBuilder strings.Builder
	clsBuilder.WriteString("return { classes = {\n")
	clsBuilder.WriteString(`{ name = "CLAMPED", maxslope = 20, badslope = 30, maxwaterslope = 10, badwaterslope = 15 },` + "\n")
	for i := 0; i < 35; i++ {
		clsBuilder.WriteString(`{ name = "C` + string(rune('A'+i/26)) + string(rune('A'+i%26)) + `", maxslope = 18 },` + "\n")
	}
	clsBuilder.WriteString("} }")
	moves, err := CompileMovement(newFixtureFS(t, fixtureFile{path: "gamedata/moveinfo.lua", data: clsBuilder.String()}))
	if err != nil {
		t.Fatalf("CompileMovement >32 classes: %v", err)
	}
	if len(moves) != 36 {
		t.Fatalf("movement count = %d, want 36", len(moves))
	}
	clamped := moves["clamped"]
	if clamped.MaxWaterDepth != 10000 || clamped.MinWaterDepth != -10000 || clamped.MaxSlope != 10 || clamped.BadSlope != 10 || clamped.MaxWaterSlope != 10 || clamped.BadWaterSlope != 10 {
		t.Fatalf("clamped defaults/clamps = %+v", clamped)
	}
	if def := moves["caa"]; def.BadSlope != 9 || def.MaxWaterSlope != 255 || def.BadWaterSlope != 127 {
		t.Fatalf("chained badslope/defaults = %+v", def)
	}

	// 2. AllSound: 255 cap, 32-byte alias truncation, first-wins dedup.
	var aliasBuilder strings.Builder
	aliasBuilder.WriteString("return { aliases = {\n")
	aliasBuilder.WriteString(`{ alias = "` + strings.Repeat("a", 40) + `", sound = "long.wav" },` + "\n")
	aliasBuilder.WriteString(`{ alias = "DUP", sound = "first.wav" }, { alias = "dup", sound = "second.wav" },` + "\n")
	for i := 0; i < 260; i++ {
		aliasBuilder.WriteString(`{ alias = "K` + string(rune('A'+i/26)) + string(rune('a'+i%26)) + `", sound = "s.wav" },` + "\n")
	}
	aliasBuilder.WriteString("} }")
	aliases, aliasOrder, err := CompileSoundAliasesOrdered(newFixtureFS(t, fixtureFile{path: "gamedata/allsound.lua", data: aliasBuilder.String()}))
	if err != nil {
		t.Fatalf("CompileSoundAliasesOrdered: %v", err)
	}
	if len(aliasOrder) != 255 {
		t.Fatalf("alias count = %d, want capped at 255", len(aliasOrder))
	}
	if aliasOrder[0].Alias != strings.Repeat("a", 32) {
		t.Fatalf("alias truncation = %q, want 32 chars", aliasOrder[0].Alias)
	}
	if aliases["dup"].Sound != "first.wav" {
		t.Fatalf("dup alias = %q, want first.wav", aliases["dup"].Sound)
	}

	// 3. Sides: fatal missing font, fatal missing anchor, and x2 < x1 preserved.
	noFont := `return { sides = { { name = "ARM", anchors = ` + sideLuaAnchors() + ` } } }`
	if _, err := CompileSides(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.lua", data: noFont})); err == nil || !strings.Contains(err.Error(), "missing font is fatal") {
		t.Fatalf("missing font err = %v", err)
	}
	noAnchor := `return { sides = { { name = "ARM", font = "console", anchors = {} } } }`
	if _, err := CompileSides(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.lua", data: noAnchor})); err == nil || !strings.Contains(err.Error(), "missing anchor LOGO is fatal") {
		t.Fatalf("missing anchor err = %v", err)
	}
	invAnchors := strings.Replace(sideLuaAnchors(), "x1 = 1, y1 = 2, x2 = 3, y2 = 4", "x1 = 50, y1 = 2, x2 = 10, y2 = 4", 1)
	invSides, err := CompileSides(newFixtureFS(t, fixtureFile{path: "gamedata/sidedata.lua", data: `return { baseheight = 600, sides = { { name = "ARM", font = "console", anchors = ` + invAnchors + ` } } }`}))
	if err != nil {
		t.Fatalf("CompileSides x2 < x1: %v", err)
	}
	if r, ok := invSides[0].Anchor("LOGO"); !ok || r.X1 != 50 || r.X2 != 10 || invSides[0].BaseHeight != 600 {
		t.Fatalf("x2 < x1 or BaseHeight lost: rect=%+v bh=%d", r, invSides[0].BaseHeight)
	}

	// 4. Download menus: RetailReadDir + dual-format stem dedup preserving order, menu=0 -> VisiblePage() == -1.
	dlBase := newFixtureFS(t,
		fixtureFile{path: "download/z.lua", data: `return { menus = { { builder = "ARMLAB", menu = 0, button = 1, unit = "ARMWAR" } } }`},
		fixtureFile{path: "download/a.tdf", data: `[A]{ UNITMENU=ARMLAB; MENU=2; BUTTON=0; UNITNAME=ARMFLEA; }`},
		fixtureFile{path: "download/a.lua", data: `return { menus = { { builder = "ARMLAB", page = 1, button = 0, unit = "ARMFLEA" } } }`},
	)
	dlRO := &retailOrderFixture{
		fixtureFS: dlBase,
		entries: []vfs.EntryInfo{
			downloadEntry("download/z.lua", 1),
			downloadEntry("download/a.tdf", 1),
			downloadEntry("download/a.lua", 1),
		},
	}
	units := map[string]*UnitDef{
		"armlab":  testUnit("ARMLAB", true, 1),
		"armwar":  testUnit("ARMWAR", false, 0),
		"armflea": testUnit("ARMFLEA", false, 0),
	}
	dlPlacements, err := CompileDownloadMenus(dlRO, units)
	if err != nil {
		t.Fatalf("CompileDownloadMenus RetailReadDir + dual: %v", err)
	}
	if len(dlPlacements) != 2 || dlPlacements[0].Product != "ARMWAR" || dlPlacements[0].VisiblePage() != -1 ||
		dlPlacements[1].Product != "ARMFLEA" || dlPlacements[1].VisiblePage() != 1 || dlPlacements[1].Provenance.LogicalPath != "download/a.lua" {
		t.Fatalf("download placements = %+v", dlPlacements)
	}
}

func TestLuaUnitVeterancyThresholdsUnsignedStringItems(t *testing.T) {
	fbi := `[UNITINFO]
{
	UnitName=VETTEST;
	VeterancyThresholds=5 3000000000 4000000000 invalid;
}`
	luaSrc := `return unit {
	unitname = "VETTEST",
	veterancy_thresholds = { "5", "3000000000", 4000000000, "invalid" },
}`
	resFBI, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/vettest.fbi", data: fbi}), "")
	if err != nil {
		t.Fatalf("compile FBI unit: %v", err)
	}
	resLua, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/vettest.lua", data: luaSrc}), "")
	if err != nil {
		t.Fatalf("compile Lua unit: %v", err)
	}
	uf, ul := resFBI.units["vettest"], resLua.units["vettest"]
	if uf == nil || ul == nil {
		t.Fatalf("missing compiled units: fbi=%v lua=%v", uf, ul)
	}
	want := []uint32{5, 3000000000, 4000000000}
	if len(ul.VeterancyThresholds) != len(want) ||
		ul.VeterancyThresholds[0] != want[0] ||
		ul.VeterancyThresholds[1] != want[1] ||
		ul.VeterancyThresholds[2] != want[2] {
		t.Fatalf("VeterancyThresholds = %v, want %v", ul.VeterancyThresholds, want)
	}
	if uf.Hash != ul.Hash {
		t.Fatalf("FBI vs Lua veterancy threshold hash mismatch: fbi=%s lua=%s", uf.Hash, ul.Hash)
	}

	// All-invalid string items in a Lua array fall back to defaults (5, 10, 15, 20, 25).
	resFallback, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{
		path: "units/vetdef.lua",
		data: `return unit { unitname = "VETDEF", veterancy_thresholds = { "invalid", "" } }`,
	}), "")
	if err != nil {
		t.Fatalf("compile Lua fallback unit: %v", err)
	}
	gotDef := resFallback.units["vetdef"].VeterancyThresholds
	if len(gotDef) != 5 || gotDef[0] != 5 || gotDef[4] != 25 {
		t.Fatalf("fallback VeterancyThresholds = %v, want [5 10 15 20 25]", gotDef)
	}
}

func TestLuaUnitVeterancyThresholdsParityEdgeCases(t *testing.T) {
	compileFBI := func(t *testing.T, fbiVal string) *UnitDef {
		t.Helper()
		fbi := "[UNITINFO]\n{\n\tUnitName=VETEDGE;\n\tVeterancyThresholds=" + fbiVal + ";\n}"
		res, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/vetedge.fbi", data: fbi}), "")
		if err != nil {
			t.Fatalf("compile FBI (%q): %v", fbiVal, err)
		}
		return res.units["vetedge"]
	}
	compileLua := func(t *testing.T, luaExpr string) *UnitDef {
		t.Helper()
		src := "return unit {\n\tunitname = \"VETEDGE\",\n\tveterancy_thresholds = " + luaExpr + ",\n}"
		res, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/vetedge.lua", data: src}), "")
		if err != nil {
			t.Fatalf("compile Lua (%s): %v", luaExpr, err)
		}
		return res.units["vetedge"]
	}

	defaultWant := []uint32{5, 10, 15, 20, 25}
	cases := []struct {
		name     string
		fbiVal   string
		luaExprs []string
		want     []uint32
	}{
		{
			name:   "overflow_4294967296_with_neighbors",
			fbiVal: "5 4294967296 10",
			luaExprs: []string{
				`"5 4294967296 10"`,
				`{ 5, 4294967296, 10 }`,
				`{ "5", "4294967296", "10" }`,
				`{ 5.0, 4294967296.0, 10.0 }`,
			},
			want: []uint32{5, 10},
		},
		{
			name:   "overflow_only_4294967296_falls_back_to_default",
			fbiVal: "4294967296",
			luaExprs: []string{
				`"4294967296"`,
				`4294967296`,
				`4294967296.0`,
				`{ 4294967296 }`,
				`{ 4294967296.0 }`,
				`{ "4294967296" }`,
			},
			want: defaultWant,
		},
		{
			name:   "negative_overflow_4294967296",
			fbiVal: "5 -4294967296 10",
			luaExprs: []string{
				`"5 -4294967296 10"`,
				`{ 5, -4294967296, 10 }`,
				`{ 5, -4294967296.0, 10 }`,
				`{ "5", "-4294967296", "10" }`,
			},
			want: []uint32{5, 10},
		},
		{
			name:   "negative_overflow_scalar_and_single_element",
			fbiVal: "-4294967296",
			luaExprs: []string{
				`-4294967296`,
				`-4294967296.0`,
				`{ -4294967296 }`,
				`{ -4294967296.0 }`,
			},
			want: defaultWant,
		},
		{
			name:   "uint32_max_and_negative_bounds",
			fbiVal: "0 2147483647 2147483648 4294967295 -1 -5 -2147483648 -4294967295",
			luaExprs: []string{
				`"0 2147483647 2147483648 4294967295 -1 -5 -2147483648 -4294967295"`,
				`{ 0, 2147483647, 2147483648, 4294967295, -1, -5, -2147483648, -4294967295 }`,
				`{ 0.0, 2147483647.0, 2147483648.0, 4294967295.0, -1.0, -5.0, -2147483648.0, -4294967295.0 }`,
			},
			want: []uint32{0, 2147483647, 2147483648, 4294967295, 4294967295, 4294967291, 2147483648, 1},
		},
		{
			name:   "fractional_floats_dropped",
			fbiVal: "5 10.9 0.5",
			luaExprs: []string{
				`"5 10.9 0.5"`,
				`{ 5, 10.9, 0.5 }`,
				`{ "5", "10.9", "0.5" }`,
			},
			want: []uint32{5},
		},
		{
			name:   "out_of_range_and_non_finite_floats_dropped",
			fbiVal: "5",
			luaExprs: []string{
				`{ 1e20, 5 }`,
				`{ -1e20, 5 }`,
				`{ 0.0 / 0.0, 1.0 / 0.0, -1.0 / 0.0, 5 }`,
			},
			want: []uint32{5},
		},
		{
			name:   "scalar_exact_float_matches_table",
			fbiVal: "5",
			luaExprs: []string{
				`5`,
				`5.0`,
				`{ 5 }`,
				`{ 5.0 }`,
				`"5"`,
			},
			want: []uint32{5},
		},
		{
			name:   "scalar_negative_exact_float_matches_table",
			fbiVal: "-5",
			luaExprs: []string{
				`-5`,
				`-5.0`,
				`{ -5 }`,
				`{ -5.0 }`,
				`"-5"`,
			},
			want: []uint32{4294967291},
		},
		{
			name:   "scalar_fractional_and_out_of_range_float_fall_back",
			fbiVal: "10.5",
			luaExprs: []string{
				`10.5`,
				`1e20`,
				`0.0 / 0.0`,
				`1.0 / 0.0`,
				`{ 10.5 }`,
				`{ 1e20 }`,
			},
			want: defaultWant,
		},
		{
			name:   "bool_table_function_items_dropped",
			fbiVal: "5 10",
			luaExprs: []string{
				`{ 5, true, false, {}, function() end, 10 }`,
			},
			want: []uint32{5, 10},
		},
		{
			name:   "scalar_bool_table_function_fall_back",
			fbiVal: "true",
			luaExprs: []string{
				`true`,
				`false`,
				`{}`,
				`function() end`,
			},
			want: defaultWant,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fbiUnit := compileFBI(t, tc.fbiVal)
			if !slices.Equal(fbiUnit.VeterancyThresholds, tc.want) {
				t.Fatalf("FBI VeterancyThresholds = %v, want %v", fbiUnit.VeterancyThresholds, tc.want)
			}
			for _, expr := range tc.luaExprs {
				luaUnit := compileLua(t, expr)
				if !slices.Equal(luaUnit.VeterancyThresholds, tc.want) {
					t.Fatalf("Lua (%s) VeterancyThresholds = %v, want %v", expr, luaUnit.VeterancyThresholds, tc.want)
				}
				if luaUnit.Hash != fbiUnit.Hash {
					t.Fatalf("Lua (%s) Hash = %s, want FBI Hash %s", expr, luaUnit.Hash, fbiUnit.Hash)
				}
			}
		})
	}
}

func TestLuaUnitUnknownIDAndScalarCanBuildParity(t *testing.T) {
	fbiWithUnitName := `[UNITINFO]{
	UnitName=IDUNIT;
	id=99;
	canbuild=foo;
	name=ID Unit;
	side=ARM;
	objectname=IDUNIT;
	maxdamage=500;
}`
	luaWithUnitName := `return unit {
	unitname = "IDUNIT",
	id = "99",
	canbuild = "foo",
	name = "ID Unit",
	side = "ARM",
	objectname = "IDUNIT",
	maxdamage = 500,
}`
	resFBI, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/idunit.fbi", data: fbiWithUnitName}), "")
	if err != nil {
		t.Fatalf("compile FBI unit: %v", err)
	}
	resLua, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/idunit.lua", data: luaWithUnitName}), "")
	if err != nil {
		t.Fatalf("compile Lua unit: %v", err)
	}
	uf, ul := resFBI.units["idunit"], resLua.units["idunit"]
	if uf == nil || ul == nil {
		t.Fatalf("missing units: fbi=%v lua=%v", uf, ul)
	}
	if uf.Hash != ul.Hash {
		t.Fatalf("hash mismatch: fbi=%s lua=%s", uf.Hash, ul.Hash)
	}
	if ul.Unknown["id"] != "99" || ul.Unknown["canbuild"] != "foo" {
		t.Fatalf("unexpected Unknown: %v", ul.Unknown)
	}
	if _, ok := resLua.canBuild["idunit"]; ok {
		t.Fatalf("scalar canbuild must not populate canBuild map: %v", resLua.canBuild)
	}

	// Empty unitname alongside id retains id in Unknown and leaves UnitName empty.
	fbiNoName := `[UNITINFO]{
	id=77;
	name=NoUnitName;
	maxdamage=100;
}`
	luaNoName := `return unit {
	unitname = "",
	id = "77",
	name = "NoUnitName",
	maxdamage = 100,
}`
	resFBINoName, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/noname.fbi", data: fbiNoName}), "")
	if err != nil {
		t.Fatalf("compile no-name FBI: %v", err)
	}
	resLuaNoName, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/noname.lua", data: luaNoName}), "")
	if err != nil {
		t.Fatalf("compile no-name Lua: %v", err)
	}
	if resFBINoName.units[""].Hash != resLuaNoName.units[""].Hash || resLuaNoName.units[""].Unknown["id"] != "77" {
		t.Fatalf("no-unitname id parity mismatch: fbi=%+v lua=%+v", resFBINoName.units[""], resLuaNoName.units[""])
	}

	// Non-table, non-scalar canbuild (e.g. function) and non-string table entries remain ErrType.
	for _, bad := range []string{
		`return unit { unitname = "BADCB1", canbuild = function() end }`,
		`return unit { unitname = "BADCB2", canbuild = { 123 } }`,
	} {
		_, err := compileUnitsWithLanguage(newFixtureFS(t, fixtureFile{path: "units/badcb.lua", data: bad}), "")
		var luaErr *luadata.Error
		if !errors.As(err, &luaErr) || luaErr.Kind != luadata.ErrType {
			t.Fatalf("expected luadata.ErrType for %s, got %v", bad, err)
		}
	}
}

func TestLuaSchemaDiagnosticIncludesLogicalPathProvidersAndSnippet(t *testing.T) {
	// Schema error inside gamedata/sidedata.lua through layoutFS carries
	// logical path, providers searched, line:col, and snippet.
	fs := newFixtureFS(t,
		fixtureFile{path: "gamedatae/sidedata.lua", data: "return {\n\tsides = \"bad\",\n}\n"},
	)
	wrapped := vfs.NewLayout(map[string]string{"gamedata": "gamedataE"}).Apply(fs)
	_, err := CompileSides(wrapped)
	if err == nil {
		t.Fatal("expected error for invalid sides type")
	}
	text := err.Error()
	for _, want := range []string{"gamedata/sidedata.lua", "providers searched [", "2:", `sides = "bad"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("sidedata diagnostic %q missing %q", text, want)
		}
	}

	// Unit schema error in units/bad.lua carries logical path, providers, line, snippet.
	unitFS := newFixtureFS(t,
		fixtureFile{path: "units/bad.lua", data: "return {\n\tunitname = \"BADUNIT\",\n\tcanbuild = { 123 },\n}\n"},
	)
	_, uerr := compileUnitsWithLanguage(unitFS, "")
	if uerr == nil {
		t.Fatal("expected unit schema error")
	}
	utext := uerr.Error()
	for _, want := range []string{"units/bad.lua", "providers searched [", "3:", "canbuild = { 123 }"} {
		if !strings.Contains(utext, want) {
			t.Fatalf("unit diagnostic %q missing %q", utext, want)
		}
	}
}
