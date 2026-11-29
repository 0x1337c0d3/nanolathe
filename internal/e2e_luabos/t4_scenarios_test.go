//go:build e2e_luabos

package e2e_luabos_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/gameplay"
	"github.com/nanolathe-gg/nanolathe/internal/headless"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/orders"
	"github.com/nanolathe-gg/nanolathe/internal/pool"
	"github.com/nanolathe-gg/nanolathe/internal/replay"
	"github.com/nanolathe-gg/nanolathe/internal/save"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

func TestRealWorldScenarios_Tier4(t *testing.T) {
	t.Run("S01_pure_lua_bos_multi_faction_mod_and_headless_skirmish", func(t *testing.T) {
		headlessBin := buildCmdBinary(t, "./cmd/nanolathe-headless", "nanolathe-headless")
		files := buildPlayablePureLuaMap(t)
		files["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 20, Reaction: 10, APM: 90, Burst: 10, Attention: 3, Skill: 65, Ambition: 90, IncomePct: 100},
		}, map[string]map[string]int{"ARMFLASH": {"weight_pct": 125}}))
		root := writeDirTree(t, t.TempDir(), files)
		repPath := filepath.Join(t.TempDir(), "s01_report.json")
		cmd := exec.Command(headlessBin,
			"--root", root,
			"--map", "portable",
			"--seed", "7",
			"--ticks", "120",
			"--gameplay", "modern",
			"--ai-player", "all=modern",
			"--report", repPath,
		)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("headless skirmish failed: %v\n%s", err, string(out))
		}
		raw, err := os.ReadFile(repPath)
		if err != nil {
			t.Fatal(err)
		}
		var rep headless.Report
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatal(err)
		}
		if rep.Tick != 120 || rep.StateHash == "" || rep.CatalogHash == "" || rep.Players[1].AIController != "modern" {
			t.Fatalf("unexpected S01 report: %+v", rep)
		}
	})

	t.Run("S02_granular_single_unit_weapon_script_overlay_over_hpi", func(t *testing.T) {
		base := buildMinimalLegacyCatalogMap(t)
		fs := mountOverlayVFS(t, []hpiMountSpec{{
			Name: "base.hpi", Priority: 10, Files: archiveFilesFromMap(base),
		}}, []dirMountSpec{{
			Priority: 50,
			Files: map[string][]byte{
				"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
					UnitName: "ARMFLASH", Name: "Granular Flash", Side: "ARM", ObjectName: "ARMFLASH",
					MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
					MaxDamage: 1111, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
					CanMove: true, CanAttack: true, Downloadable: true,
				})),
				"weapons/weapons.lua": []byte(buildLuaWeaponsFile(luaWeaponSpec{
					Key: "LASER_BASE", HasID: true, ID: 1, Name: "Granular Laser", Range: 550,
					WeaponVelocity: 450, ReloadTime: 0.8, DamageDefault: 95,
				})),
				"scripts/armflash.bos": []byte("piece base, turret;\nCreate() { return (88); }\n"),
			},
		}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if cat.Units["armcom"].MaxDamage != 3000 {
			t.Fatalf("untouched base unit altered: %+v", cat.Units["armcom"])
		}
		if cat.Units["armflash"].MaxDamage != 1111 || cat.Weapons["laser_base"].Range != 550 {
			t.Fatal("overlay unit/weapon did not apply")
		}
		if got := runScriptAndCaptureReturn(t, cat.Units["armflash"].Script, "Create"); got != 88 {
			t.Fatalf("overlay .bos script Create() = %d, want 88", got)
		}
	})

	t.Run("S03_layered_modern_ai_and_save_sidecar_roundtrip", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["ai/modern/tuning.lua"] = []byte(`return {
	medium = { think_every = 21, reaction = 11, apm = 90, burst = 10, attention = 3, skill = 68, ambition = 92, income_pct = 100 },
}`)
		files["gamedata/modern_ai.lua"] = []byte(`
local p = require("ai/modern/tuning")
return {
	personas = p,
	unit_overrides = { ["ARMFLASH"] = { weight_pct = 135 } },
}
`)
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		tmp := t.TempDir()
		settingsPath := filepath.Join(tmp, "settings.json")
		if err := os.WriteFile(settingsPath, buildSettingsJSON(t, settings.ModernAI{
			All:        settings.AIParams{"style": "eco"},
			Difficulty: map[string]settings.AIParams{"medium": {"w_army": "115"}},
			Players:    map[string]settings.AIParams{"2": {"style": "units"}},
		}), 0o644); err != nil {
			t.Fatal(err)
		}
		loaded, err := settings.LoadFrom(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		ovr := session.AIOverrides{
			All:        "style=" + loaded.ModernAI.All["style"],
			Difficulty: [3]string{"", "w_army=" + loaded.ModernAI.Difficulty["medium"]["w_army"], ""},
			Players:    [session.SkirmishMaxPlayers]string{1: "style=" + loaded.ModernAI.Players["2"]["style"]},
		}
		effectiveP2, err := ovr.For(1, ai.DifficultyMedium)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(effectiveP2, "style=units") || !strings.Contains(effectiveP2, "w_army=115") {
			t.Fatalf("effective overrides unexpected: %q", effectiveP2)
		}
		rawAI, _ := json.Marshal(session.AIControllers{
			Seed:      77,
			Overrides: []session.AIPlayerOverrides{{Player: 1, Params: effectiveP2}},
			Modern:    []uint8{1},
		})
		bank := filepath.Join(tmp, "s03.sav")
		if err := save.WriteSidecar(bank, save.Sidecar{
			Profile: "e2e", Rules: "modern", Gameplay: "modern", Catalog: cat.Hash, AI: rawAI,
		}); err != nil {
			t.Fatal(err)
		}
		// Overwrite settings.json after save and ensure restored sidecar is untouched.
		if err := os.WriteFile(settingsPath, buildSettingsJSON(t, settings.ModernAI{All: settings.AIParams{"style": "tower"}}), 0o644); err != nil {
			t.Fatal(err)
		}
		sc, ok, err := save.ReadSidecar(bank)
		if err != nil || !ok {
			t.Fatalf("ReadSidecar ok=%v err=%v", ok, err)
		}
		restored, err := session.SidecarAIControllers(sc.AI)
		if err != nil || restored.Overrides[0].Params != effectiveP2 {
			t.Fatalf("restored AIControllers mismatch: %+v, %v", restored, err)
		}
	})

	t.Run("S04_replay_recording_and_deterministic_playback_with_lua_bos_and_modern_ai", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["gamedata/modern_ai.lua"] = []byte(buildLuaModernAI(map[string]luaModernPersonaSpec{
			"medium": {ThinkEvery: 16, Reaction: 8, APM: 100, Burst: 11, Attention: 3, Skill: 75, Ambition: 95, IncomePct: 100},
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
		var buf bytes.Buffer
		w, err := replay.NewWriter(&buf, hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replay.NewSessionRecorder(w, fb.Session); err != nil {
			t.Fatal(err)
		}
		for _, u := range fb.Session.Units.Iter() {
			if u.Owner == fb.Session.LocalOwner {
				_ = fb.Session.EnqueueHumanCommand(session.HumanCommand{
					Kind: session.HumanOrder,
					Order: session.HumanOrderCommand{
						Handles:  []pool.Handle{u.Handle},
						Code:     2,
						Position: orders.ResolvePos{X: u.X + (numeric.Fixed(32) << 16), Y: u.Y, Z: u.Z},
					},
				})
				break
			}
		}
		for range 35 {
			if plan := fb.Session.PrepareStep(fb.Session.Clock.ScaledAnchor + 2); plan.Runs() {
				fb.Session.ExecuteStep(plan)
			}
		}
		recordedFinal := fb.Session.UnitStateChecksum()
		if err := w.Close(replay.EndLeft); err != nil {
			t.Fatal(err)
		}

		r, err := replay.NewReader(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		playSess, err := replay.Compose(r.Header(), replay.Content{FS: fs, Catalog: cat})
		if err != nil {
			t.Fatal(err)
		}
		player, err := replay.NewPlayer(playSess, r)
		if err != nil {
			t.Fatal(err)
		}
		for !player.Done() {
			_, stepErr := player.Step(64)
			if stepErr != nil && !errors.Is(stepErr, io.EOF) {
				t.Fatalf("replay playback error: %v", stepErr)
			}
		}
		if playSess.UnitStateChecksum() != recordedFinal {
			t.Fatalf("replay final checksum mismatch")
		}
	})

	t.Run("S05_convert_full_export_edit_verify_and_headless_battle", func(t *testing.T) {
		convertBin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		headlessBin := buildCmdBinary(t, "./cmd/nanolathe-headless", "nanolathe-headless")
		baseFiles := buildPlayablePureLuaMap(t)
		legacyBase := buildMinimalLegacyCatalogMap(t)
		// Merge playable map/units into HPI root for convert CLI.
		legacyBase["maps/portable.ota"] = baseFiles["maps/portable.ota"]
		legacyBase["maps/portable.tnt"] = baseFiles["maps/portable.tnt"]
		legacyBase["gamedata/los.tdf"] = baseFiles["gamedata/los.tdf"]
		legacyBase["units/armcom.fbi"] = []byte(`[UNITINFO]
{
	UnitName=ARMCOM; Name=ARM Commander; Side=ARM; ObjectName=ARMCOM; MovementClass=KBOT2; SoundCategory=ARM_COM; Weapon1=LASER_BASE;
	MaxDamage=3000; FootprintX=2; FootprintZ=2; BuildCostMetal=1000; BuildCostEnergy=5000; WorkerTime=300; Builder=1; CanMove=1; CanAttack=1;
	Commander=1; BMcode=1; CanStop=1; MaxVelocity=2; Acceleration=0.25; BrakeRate=0.5; TurnRate=1024; BuildTime=10; SightDistance=300;
}`)
		legacyBase["units/corcom.fbi"] = []byte(`[UNITINFO]
{
	UnitName=CORCOM; Name=CORE Commander; Side=CORE; ObjectName=ARMCOM; MovementClass=KBOT2; SoundCategory=ARM_COM; Weapon1=LASER_BASE;
	MaxDamage=3000; FootprintX=2; FootprintZ=2; BuildCostMetal=1000; BuildCostEnergy=5000; WorkerTime=300; Builder=1; CanMove=1; CanAttack=1;
	Commander=1; BMcode=1; CanStop=1; MaxVelocity=2; Acceleration=0.25; BrakeRate=0.5; TurnRate=1024; BuildTime=10; SightDistance=300;
}`)
		legacyBase["gamedata/sidedata.tdf"] = []byte(buildSideDataTDF(480, []legacySideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT"},
			{Name: "CORE", NamePrefix: "COR", Commander: "CORCOM", Font: "CORFONT", IntGAF: "CORINT"},
		}, map[string][]string{"ARMCOM": {"ARMFLASH"}, "CORCOM": {"ARMFLASH"}}))
		legacyBase["scripts/corcom.cob"] = buildMinimalCOB("base", "torso")

		legacyRoot := t.TempDir()
		writeHPIFile(t, filepath.Join(legacyRoot, "base.hpi"), archiveFilesFromMap(legacyBase), false)
		outDir := filepath.Join(t.TempDir(), "exported")
		if out, err := exec.Command(convertBin, "--root", legacyRoot, "--out", outDir, "--verify").CombinedOutput(); err != nil {
			t.Fatalf("nanolathe-convert --verify failed: %v\n%s", err, string(out))
		}
		// Copy binary/map assets into exported root and run headless directly on Lua+BOS!
		for _, binRel := range []string{"maps/portable.ota", "maps/portable.tnt", "gamedata/los.tdf", "gamedata/translate.tdf", "anims/vismasks.gaf", "objects3d/armcom.3do", "objects3d/armflash.3do", "objects3d/rock01.3do"} {
			dst := filepath.Join(outDir, filepath.FromSlash(binRel))
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			if err := os.WriteFile(dst, legacyBase[binRel], 0o644); err != nil {
				t.Fatal(err)
			}
		}
		repPath := filepath.Join(t.TempDir(), "s05_rep.json")
		cmd := exec.Command(headlessBin, "--root", outDir, "--map", "portable", "--seed", "7", "--ticks", "30", "--gameplay", "modern", "--report", repPath)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("headless on converted pure Lua+BOS root failed: %v\n%s", err, string(out))
		}
	})

	t.Run("S06_convert_only_starter_mod_install_and_validate", func(t *testing.T) {
		convertBin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")
		nanolatheBin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		legacyRoot := buildMultiGroupLegacyRoot(t)
		modDir := filepath.Join(t.TempDir(), "starter-mod")
		if out, err := exec.Command(convertBin, "--root", legacyRoot, "--out", modDir, "--only", "units/armflash,scripts/armflash,modern-ai", "--verify").CombinedOutput(); err != nil {
			t.Fatalf("selective convert failed: %v\n%s", err, string(out))
		}
		xdgData := t.TempDir()
		lib, err := modlibrary.Open(filepath.Join(xdgData, "nanolathe", "mods"))
		if err != nil {
			t.Fatal(err)
		}
		installed, err := lib.InstallDirectory(modDir, modlibrary.InstallOptions{Validate: modlibrary.ContentValidator([]string{legacyRoot})})
		if err != nil {
			t.Fatalf("InstallDirectory with ContentValidator failed: %v", err)
		}
		cmd := exec.Command(nanolatheBin, "--check-install", "--root", legacyRoot, "--mod", installed.ID)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+xdgData)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("--check-install on selective converted mod failed: %v\n%s", err, string(out))
		}
	})

	t.Run("S07_simulation_inputs_lockstep_digest_stability_and_isolation", func(t *testing.T) {
		cat1, fs1 := compilePureLuaCatalog(t, map[string][]byte{
			"scripts/armflash.bos":   []byte("#include \"headers/defs.h\"\npiece base, turret;\nCreate() { return (RET_CODE); }\n"),
			"scripts/headers/defs.h": []byte("#define RET_CODE 5\n"),
		})
		src1, err := content.CaptureSimulationSources(fs1, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in1, err := content.FreezeSimulationInputs(src1, content.SimulationInputRequest{
			Catalog: cat1, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}

		cat2, fs2 := compilePureLuaCatalog(t, map[string][]byte{
			"scripts/armflash.bos":   []byte("#include \"headers/defs.h\"\npiece base, turret;\nCreate() { return (RET_CODE); }\n"),
			"scripts/headers/defs.h": []byte("#define RET_CODE 5\n"),
		})
		src2, err := content.CaptureSimulationSources(fs2, "testmap")
		if err != nil {
			t.Fatal(err)
		}
		in2, err := content.FreezeSimulationInputs(src2, content.SimulationInputRequest{
			Catalog: cat2, MapOTA: "maps/testmap.ota", MapTNT: "maps/testmap.tnt",
			AIProfile: "default", PreparingRuleName: "modern", PreparingRuleBase: "modern", ModernAI: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if in1.Digest() != in2.Digest() {
			t.Fatalf("lockstep SimulationInputs digest diverged across separate mounts: %x vs %x", in1.Digest(), in2.Digest())
		}
	})

	t.Run("S08_diagnostic_failure_and_recovery_workflow", func(t *testing.T) {
		nanolatheBin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		files := buildPlayablePureLuaMap(t)
		files["units/armflash.lua"] = []byte("return {\n\tunitname = \"ARMFLASH\",\n\tmaxdamage = ???\n}\n")
		root := writeDirTree(t, t.TempDir(), files)
		env := append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())

		cmdFail := exec.Command(nanolatheBin, "--headless", "--root", root, "--map", "portable", "--ticks", "5")
		cmdFail.Env = env
		failOut, failErr := cmdFail.CombinedOutput()
		if failErr == nil {
			t.Fatalf("expected failure on broken Lua")
		}
		failMsg := string(failOut)
		if !strings.Contains(failMsg, "units/armflash.lua") || !strings.Contains(failMsg, ":") || (!strings.Contains(failMsg, "maxdamage") && !strings.Contains(failMsg, "???")) {
			t.Fatalf("expected actionable diagnostic naming units/armflash.lua, line:column, and snippet, got:\n%s", failMsg)
		}

		// Fix the broken file on disk and re-run headless compilation + ticks.
		fixed := buildLuaUnit(luaUnitSpec{
			UnitName: "ARMFLASH", Name: "Recovered Flash", Side: "ARM", ObjectName: "ARMFLASH",
			MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
			MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
			CanMove: true, CanAttack: true, Downloadable: true,
		})
		if err := os.WriteFile(filepath.Join(root, "units", "armflash.lua"), []byte(fixed), 0o644); err != nil {
			t.Fatal(err)
		}
		repPath := filepath.Join(t.TempDir(), "s08_ok.json")
		cmdOK := exec.Command(nanolatheBin, "--headless", "--root", root, "--map", "portable", "--ticks", "5", "--report", repPath)
		cmdOK.Env = env
		okOut, okErr := cmdOK.CombinedOutput()
		var exitErr *exec.ExitError
		if okErr != nil && (!errors.As(okErr, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("recovery --headless failed: %v\n%s", okErr, string(okOut))
		}
	})

	t.Run("S09_translations_downloads_classic_ai_and_feature_chains", func(t *testing.T) {
		cat, fs := compilePureLuaCatalog(t, map[string][]byte{
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 500, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
				ExtraFields: map[string]string{"frenchname": `"Char Eclair"`, "germanname": `"Blitzpanzer"`},
			})),
			"download/armcom.lua": []byte(buildLuaDownload([]luaDownloadMenuSpec{
				{Builder: "ARMCOM", Menu: 3, Button: 2, Product: "ARMFLASH"},
			})),
			"ai/default.lua": []byte(buildLuaAIProfile(map[string]luaAIPlanSpec{
				"hard": {Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 2.5}}, Limits: map[string]int{"ARMFLASH": 12}},
			})),
			"features/natural/rocks.lua": []byte(buildLuaFeaturesFile(
				luaFeatureSpec{Key: "ROCK01", Description: "Rock", Object: "ROCK01", FeatureDead: "ROCK02", FeatureBurnt: "ROCK03", NoDrawUnderGray: true},
				luaFeatureSpec{Key: "ROCK02", Description: "Broken Rock", Object: "ROCK01"},
				luaFeatureSpec{Key: "ROCK03", Description: "Burnt Rock", Object: "ROCK01"},
			)),
		})
		tr, err := content.LoadTranslationTable(fs, "french")
		if err != nil || tr == nil || tr.Translate("Commander") != "Commandant" {
			t.Fatalf("LoadTranslationTable(french) failed: tr=%v err=%v", tr, err)
		}
		if cat.Units["armflash"].Unknown["frenchname"] != "Char Eclair" ||
			cat.Units["armflash"].Unknown["germanname"] != "Blitzpanzer" ||
			cat.Units["armcom"].BuildPageCount != 3 ||
			cat.AIProfiles["default"].Limit("hard", "ARMFLASH") != 12 ||
			cat.Features["rock01"].FeatureDeadDef != cat.Features["rock02"] ||
			cat.Features["rock01"].FeatureBurntDef != cat.Features["rock03"] {
			t.Fatal("S09 translations/downloads/classic-AI/feature-chain check failed")
		}
	})

	t.Run("S10_decompiled_recompiled_builder_bos_under_BuilderSpeed_and_restrictions", func(t *testing.T) {
		origCOB := buildCOBBytes(cobBuildSpec{
			Statics:       1,
			Scripts:       []string{"Create", "StartBuilding", "StopBuilding", "QueryNanoPiece"},
			ScriptIndexes: []uint32{0, 3, 6, 9},
			Pieces:        []string{"base", "torso", "nano"},
			Code: []uint32{
				cobOpPushConst, 0, cobOpReturn,
				cobOpPushConst, 0, cobOpReturn,
				cobOpPushConst, 0, cobOpReturn,
				cobOpPushConst, 2, cobOpReturn,
			},
		})
		origProg, err := cob.Load(origCOB)
		if err != nil {
			t.Fatal(err)
		}
		bosSrc, err := bos.Decompile(origProg)
		if err != nil {
			t.Fatal(err)
		}
		files := buildPlayablePureLuaMap(t)
		files["objects3d/armcom.3do"] = buildMinimalThreeDO(t, 0, 12, "base", "torso", "nano")
		files["scripts/armcom.bos"] = []byte(bosSrc)
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(cat.Units["armcom"].Script.ScriptNames(), origProg.ScriptNames()) {
			t.Fatalf("decompiled-recompiled builder script names differ: %v vs %v", cat.Units["armcom"].Script.ScriptNames(), origProg.ScriptNames())
		}
		restr, err := content.ParseRestrictions(map[string]int{"armflash": 2})
		if err != nil {
			t.Fatal(err)
		}
		cfg := session.DirectSkirmishConfig("portable")
		cfg.ApplyDefaults()
		fb, err := headless.ComposeFreshBattle(headless.FreshBattleRequest{
			Kind: headless.ScenarioSkirmish, Map: "portable", Skirmish: cfg, Gameplay: gameplay.Modern,
			LocalOwner: -1, SimulationSeed: 7, CRTSeed: 11, FS: fs, Catalog: cat,
			Mutators:     content.Mutators{BuilderSpeed: content.Factor{Num: 2, Den: 1}},
			Restrictions: restr,
		})
		if err != nil {
			t.Fatalf("ComposeFreshBattle with BuilderSpeed + Restrictions failed: %v", err)
		}
		if fb.Session.Catalog.Units["armcom"].BuilderSpeed != (content.Factor{Num: 2, Den: 1}) {
			t.Fatalf("BuilderSpeed not propagated to decompiled-recompiled builder unit")
		}
	})

	t.Run("S11_architecture_wasm_and_docs_gates", func(t *testing.T) {
		root := repoRootForE2E(t)
		for _, pkg := range []string{"./internal/architecture", "./internal/docs"} {
			cmd := exec.Command("go", "test", pkg)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go test %s failed: %v\n%s", pkg, err, string(out))
			}
		}
		wasmCmd := exec.Command("go", "build", "./formats/luadata", "./internal/cob/bos", "./internal/content")
		wasmCmd.Dir = root
		wasmCmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
		if out, err := wasmCmd.CombinedOutput(); err != nil {
			t.Fatalf("GOOS=js GOARCH=wasm build failed: %v\n%s", err, string(out))
		}
	})
}
