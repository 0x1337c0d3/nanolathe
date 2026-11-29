package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func synthSideSection(index int, name, commander string) string {
	var b strings.Builder
	b.WriteString("[SIDE" + string(rune('0'+index)) + "]\n{\n")
	b.WriteString("\tname=" + name + ";\n")
	b.WriteString("\tnameprefix=" + name + ";\n")
	b.WriteString("\tcommander=" + commander + ";\n")
	b.WriteString("\tintgaf=intmain;\n")
	b.WriteString("\tfont=console;\n")
	b.WriteString("\tfontgui=armbutt;\n")
	b.WriteString("\tenergycolor=10;\n")
	b.WriteString("\tmetalcolor=11;\n")
	for _, a := range sideAnchorNames {
		if a == "LOGO2" {
			// Intentionally unnormalized rect (x2 < x1) to verify verbatim preservation.
			b.WriteString("\t[" + a + "]{ x1=20; y1=2; x2=5; y2=4; }\n")
		} else {
			b.WriteString("\t[" + a + "]{ x1=1; y1=2; x2=3; y2=4; }\n")
		}
	}
	b.WriteString("}\n")
	return b.String()
}

func synthModelBytes(t *testing.T) []byte {
	t.Helper()
	data, err := formats.EncodeThreeDO(&formats.ThreeDO{
		Root: 0,
		Objects: []formats.ThreeDOObject{{
			Version:     1,
			Name:        "base",
			Selection:   -1,
			Parent:      -1,
			FirstChild:  -1,
			NextSibling: -1,
			Translation: [3]int32{1 << 16, 0, 0},
			Vertices:    []formats.ThreeDOVertex{{Y: 8 << 16}},
		}},
	})
	if err != nil {
		t.Fatalf("EncodeThreeDO: %v", err)
	}
	return data
}

func synthGAFBytes(t *testing.T) []byte {
	t.Helper()
	data, err := formats.EncodeGAF([]formats.GAFWriteEntry{{
		Name: "vismask",
		Frames: []formats.GAFWriteFrame{
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
			{Width: 2, Height: 2, Duration: 1, Pixels: []byte{1, 1, 1, 1}},
		},
	}})
	if err != nil {
		t.Fatalf("EncodeGAF: %v", err)
	}
	return data
}

func synthTNTBytes() []byte {
	b := make([]byte, 0x40)
	binary.LittleEndian.PutUint32(b[0:], 0x2000)
	binary.LittleEndian.PutUint32(b[0x28:], ^uint32(0))
	return b
}

func synthCOBBytes(t *testing.T, bosSrc string) []byte {
	t.Helper()
	_, raw, err := bos.Compile([]byte(bosSrc), "scripts/unit.bos", nil)
	if err != nil {
		t.Fatalf("bos.Compile synthetic script: %v", err)
	}
	return raw
}

func writeSyntheticRoot(t *testing.T, withCustomModernAI bool) string {
	t.Helper()
	root := t.TempDir()

	simpleScript := synthCOBBytes(t, `
#include "sfxtype.h"
#include "exptype.h"
piece base, turret;
static-var state;
Create() {
	state = 1;
	turn turret to y-axis <45> now;
	return (0);
}
QueryPrimary(piecenum) {
	piecenum = turret;
}
Activate() {
	move turret to y-axis [2.0] speed [1.0];
	sleep 100;
}
`)

	armflashScript := synthCOBBytes(t, `
#include "sfxtype.h"
#include "exptype.h"
piece base, barrel;
Create() {
	hide barrel;
}
QueryPrimary(piecenum) {
	piecenum = barrel;
}
`)

	latin1Desc := "Unit\xe9 Sp\xe9ciale" // non-UTF8 Latin-1 bytes to test \xNN round-trip.

	archiveMap := map[string]string{
		"gamedata/sidedata.tdf": "[GENERAL]{baseheight=480;}\n" +
			synthSideSection(0, "ARM", "ARMCOM") +
			"[CANBUILD]{[ARMCOM]{canbuild1=ARMSOLAR;canbuild2=;canbuild3=ARMMEX;}}",
		"gamedata/moveinfo.tdf": "[CLASS0]{Name=TANK2;FootPrintX=2;FootPrintZ=2;MaxSlope=20;}\n" +
			"[CLASS2]{Name=KBOT2;FootPrintX=2;FootPrintZ=2;MaxWaterDepth=15;MaxSlope=30;MaxWaterSlope=25;}",
		"gamedata/sound.tdf": "[ARM_COM]{select=COMSEL;select1=COMSEL1;select1text=Ready!;}\n" +
			"[ARM_BLD]{select1=BLDSEL;}",
		"gamedata/allsound.tdf": "[COMSEL]{sound=sounds/comsel.wav;}\n" +
			"[EmptySnd]{sound=;}\n" +
			"[NoSndKey]{}",
		"gamedata/los.tdf":       "[TABLEINFO]{numtables=1;}[TABLE1]{numlines=1;line1=1,1,1;}",
		"gamedata/meteor.tdf":    "[DEFAULT]{}",
		"gamedata/translate.tdf": "[Yes]{french=Oui;}",
		"scripts/custom.h":       "#define CUSTOM_SPEED 10\n",
		"scripts/armcom.cob":     string(simpleScript),
		"scripts/armsolar.cob":   string(armflashScript),
		"scripts/armmex.cob":     string(armflashScript),
		"scripts/armflash.cob":   string(armflashScript),
		// Intentionally broken .bos inside HPI alongside valid .cob (ARMFLASH guard):
		"scripts/armflash.bos": "piece base;\nCreate() { hide undeclared_piece; }\n",
		"units/armcom.fbi": "[UNITINFO]{\n" +
			"UnitName=ARMCOM;\nName=Commander;\nFrenchName=Commandant;\n" +
			"Description=" + latin1Desc + ";\nFrenchDescription=Commandant;\n" +
			"Side=ARM;\nObjectName=ARMCOM;\nCategory=ARM COMMANDER;\n" +
			"SoundCategory=ARM_COM;\nCorpse=armcom_dead;\nMovementClass=KBOT2;\n" +
			"Weapon1=ARM_LASER;\nExplodeAs=ARM_LASER;\nSelfDestructAs=ARM_LASER;\n" +
			"BuildCostEnergy=1000;\nBuildCostMetal=100;\nMaxDamage=3000;\n" +
			"MaxVelocity=1.25;\nBrakeRate=0.5;\nAcceleration=0.2;\n" +
			"MaxWaterDepth=0;\nmaxwaterdepth=255;\n" +
			"CloakCost=200;\nBuilder=1;\nCanMove=1;\nCanAttack=1;\nBMCode=1;\n" +
			"SelfDestructCountdown=5;\nRotations=SE;\nVeterancyThresholds=5 12 20;\n" +
			"ai_limit=limit ARMCOM 1;\nTEDClass=Commander;\n}",
		"units/armsolar.fbi": "[UNITINFO]{\nUnitName=ARMSOLAR;\nName=Solar;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nSoundCategory=ARM_BLD;\nMaxDamage=300;\nEnergyMake=20;\n}",
		"units/armmex.fbi":   "[UNITINFO]{\nUnitName=ARMMEX;\nName=Mex;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nSoundCategory=ARM_BLD;\nMaxDamage=200;\nExtractsMetal=0.001;\n}",
		"units/armflash.fbi": "[UNITINFO]{\nUnitName=ARMFLASH;\nName=Flash;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nSoundCategory=ARM_BLD;\nMovementClass=TANK2;\nWeapon1=ARM_LASER;\nMaxDamage=500;\nCanMove=1;\nBMCode=1;\n}",
		"weapons/base.tdf": "[NOWEAPON]{ID=0;}\n" +
			"[SCRATCH1]{name=scratch;soundstart=snd_scratch;}\n" +
			"[ARM_LASER]{ID=1;name=Laser;range=250;weaponvelocity=400;reloadtime=1.0;minbarrelangle=-15;soundstart=lasrfir;nottoair=2;beamweapon=1;[DAMAGE]{default=40;ARMCOM=25;armcom=25;}}",
		"weapons/override.tdf": "[ARM_LASER_ALT]{ID=1;name=AltLaser;range=260;weaponvelocity=420;reloadtime=1.2;soundhit=lasrhit;[DAMAGE]{default=45;ARMMEX=30;}}",
		"features/corpses/arm_dead.tdf": "[armcom_dead]{Description=Wreck;FootPrintX=2;FootPrintZ=2;Metal=50;SparkTime=1.5;reclaimable=1;autoreclaimable=0;featuredead=armcom_heap;}\n" +
			"[armcom_heap]{Description=Heap;Metal=20;}",
		"features/walls/walls.tdf": "[DragonsTeeth]{Description=Teeth;FootPrintX=1;FootPrintZ=1;featurereclamamate=TYPO;}\n" +
			"[dupfeat]{Description=First;Metal=10;}",
		"features/walls/walls2.tdf": "[dupfeat]{Description=Second;Metal=99;}",
		"download/armflash.tdf":     "[MENU0]{UNITMENU=ARMCOM;MENU=2;BUTTON=0;UNITNAME=ARMFLASH;}\n[MENU1]{UNITMENU=ARMCOM;MENU=0;BUTTON=1;UNITNAME=ARMSOLAR;}",
		"download/armmex.tdf":       "[MENU0]{UNITMENU=ARMCOM;MENU=3;BUTTON=0;UNITNAME=ARMMEX;}",
		"ai/default.txt":            "plan any\nweight ARMFLASH 0.5\nweight ARMFLASH 0.5\nlimit ARMMEX 4\nplan hard\n",
		"ai/Hover.txt":              "plan any\nweight ARMFLASH 0.7\nplan easy medium\nweight ARMMEX 0.5\nplan any\nweight ARMFLASH 0.5\n",
		"objects3d/armcom.3do":       string(synthModelBytes(t)),
		"maps/test.ota":              "[GlobalHeader]{}",
		"maps/test.tnt":              string(synthTNTBytes()),
		"anims/vismasks.gaf":         string(synthGAFBytes(t)),
	}

	writeUfo := func(name string, files map[string]string) {
		var list []vfs.ArchiveFile
		for p, body := range files {
			list = append(list, vfs.ArchiveFile{Path: p, Data: []byte(body)})
		}
		archPath := filepath.Join(root, name)
		f, err := os.Create(archPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := vfs.WriteArchive(f, list, vfs.ArchiveWriteOptions{}); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
	writeUfo("base.ufo", archiveMap)
	writeUfo("pack.ufo", map[string]string{
		"units/packcom.fbi":          "[UNITINFO]{\nUnitName=PACKCOM;\nName=PackCom;\nSide=PACK;\nObjectName=ARMCOM;\nCategory=PACK;\nSoundCategory=PACK_SND;\nMovementClass=PACK_MOVE;\nBuilder=1;\nMaxDamage=1000;\n}",
		"scripts/packcom.cob":        string(armflashScript),
		"factions/pack/sidedata.tdf": synthSideSection(0, "PACK", "PACKCOM") + "[CANBUILD]{[PACKCOM]{canbuild1=PACKCOM;}}",
		"factions/pack/moveinfo.tdf": "[CLASS0]{Name=PACK_MOVE;FootPrintX=3;FootPrintZ=3;}",
		"factions/pack/sound.tdf":    "[PACK_SND]{select1=psel;}",
		"factions/pack/weapons.tdf":  "[PACK_GUN]{ID=1;range=300;}",
	})

	// Loose files: SC24 dropped .fbi/.tdf vs admitted .lua!
	looseFiles := map[string]string{
		"units/loosefbi.fbi":   "[UNITINFO]{UnitName=LOOSEFBI;}",
		"weapons/loosetdf.tdf": "[LOOSETDF]{ID=5;range=100;}",
		"units/looselua.lua":   "return unit { unitname = \"LOOSELUA\", name = \"LooseLua\", side = \"ARM\", objectname = \"ARMCOM\", builder = true, canbuild = { \"ARMSOLAR\" } }\n",
		"scripts/looselua.bos": "piece base;\nCreate() { return (0); }\n",
	}
	if withCustomModernAI {
		looseFiles["ai/modern/custom.lua"] = "return { medium = { ambition = 55 } }\n"
		looseFiles["gamedata/modern_ai.lua"] = "local c = require(\"ai/modern/custom\")\nreturn { personas = c }\n"
	}
	for rel, body := range looseFiles {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSyntheticFullExportAndVerifyParity(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	outDir := filepath.Join(t.TempDir(), "Editable TA 1.0")

	code := runCLI([]string{
		"--root", root,
		"--out", outDir,
		"--verify",
		"--lang", "french",
		"--mod-id", "My Mod_01!",
		"--mod-name", "Synthetic Converted Mod",
		"--mod-version", "1.2.3-beta",
	})
	if code != 0 {
		t.Fatalf("runCLI full export + verify exited %d, want 0", code)
	}

	// Verify Schema 2 nanolathe-mod.json is valid and sanitized.
	metaBytes, err := os.ReadFile(filepath.Join(outDir, modlibrary.MetadataFile))
	if err != nil {
		t.Fatalf("reading nanolathe-mod.json: %v", err)
	}
	meta, err := modlibrary.ParseMetadata(metaBytes)
	if err != nil {
		t.Fatalf("ParseMetadata: %v", err)
	}
	if meta.ID != "my-mod-01" || meta.Version != "1.2.3-beta" || meta.Schema != 2 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	// SC24: loose .fbi and loose .tdf must NOT be resurrected as .lua, while loose .lua WAS exported.
	if _, err := os.Stat(filepath.Join(outDir, "units/loosefbi.lua")); !os.IsNotExist(err) {
		t.Fatal("loose .fbi should not be exported under SC24")
	}
	if _, err := os.Stat(filepath.Join(outDir, "weapons/loosetdf.lua")); !os.IsNotExist(err) {
		t.Fatal("loose .tdf should not be exported under SC24")
	}
	if _, err := os.Stat(filepath.Join(outDir, "units/looselua.lua")); err != nil {
		t.Fatalf("loose .lua unit should be exported: %v", err)
	}

	// ARMFLASH guard: exported scripts/armflash.bos must come from ARMFLASH.COB and compile cleanly.
	armflashBOS, err := os.ReadFile(filepath.Join(outDir, "scripts/armflash.bos"))
	if err != nil {
		t.Fatalf("reading exported scripts/armflash.bos: %v", err)
	}
	if strings.Contains(string(armflashBOS), "undeclared_piece") {
		t.Fatal("exported scripts/armflash.bos took broken HPI .bos instead of .cob")
	}

	// Verify scripts/headers/custom.h + virtual sfxtype.h/exptype.h were exported.
	for _, h := range []string{"scripts/headers/custom.h", "scripts/headers/sfxtype.h", "scripts/headers/exptype.h"} {
		if _, err := os.Stat(filepath.Join(outDir, h)); err != nil {
			t.Fatalf("missing header %s: %v", h, err)
		}
	}

	// Verify weapons/*.lua and features/**/*.lua preserve one file per source group.
	for _, rel := range []string{
		"weapons/base.lua",
		"weapons/override.lua",
		"features/corpses/arm_dead.lua",
		"features/walls/walls.lua",
		"features/walls/walls2.lua",
		"gamedata/modern_ai.lua",
		"gamedata/sidedata.lua",
		"gamedata/moveinfo.lua",
		"gamedata/sound.lua",
		"gamedata/allsound.lua",
		"ai/default.lua",
		"ai/Hover.lua",
		"factions/pack/sidedata.lua",
		"factions/pack/moveinfo.lua",
		"factions/pack/sound.lua",
		"factions/pack/weapons.lua",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing expected exported file %s: %v", rel, err)
		}
	}
}

func TestSyntheticSelectiveOnlyAndCustomModernAIDeps(t *testing.T) {
	root := writeSyntheticRoot(t, true)
	outDir := filepath.Join(t.TempDir(), "partial")

	code := runCLI([]string{
		"--root", root,
		"--only", "modern-ai,units/armcom,scripts/armcom",
		"--out", outDir,
		"--verify",
	})
	if code != 0 {
		t.Fatalf("selective --only --verify exited %d, want 0", code)
	}

	// Confirm modern_ai.lua + its require'd ai/modern/custom.lua were both exported.
	for _, rel := range []string{
		"nanolathe-mod.json",
		"gamedata/modern_ai.lua",
		"ai/modern/custom.lua",
		"units/armcom.lua",
		"scripts/armcom.bos",
		"scripts/headers/sfxtype.h",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing selective output %s: %v", rel, err)
		}
	}
	// Unrequested units/weapons must NOT be exported.
	for _, rel := range []string{"units/armsolar.lua", "weapons/base.lua", "gamedata/sidedata.lua"} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatalf("unexpected file exported in selective mode: %s", rel)
		}
	}
}

func TestSyntheticModConfigLimitsAndModOverlay(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	modDir := t.TempDir()
	// Add a mod overlay overriding armcom unit name.
	if err := os.MkdirAll(filepath.Join(modDir, "units"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "units/armcom.lua"), []byte(`return unit { unitname = "ARMCOM", name = "ModCommander", side = "ARM", objectname = "ARMCOM", maxdamage = 5000 }`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "nanolathe-mod.json")
	cfgDoc := map[string]any{
		"schema":  2,
		"id":      "raised-limits",
		"name":    "Raised Limits",
		"version": "1.0",
		"content": map[string]any{
			"limits": map[string]any{
				"units":   1024,
				"weapons": 512,
			},
		},
	}
	rawCfg, _ := json.Marshal(cfgDoc)
	if err := os.WriteFile(cfgPath, rawCfg, 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "out")
	code := runCLI([]string{
		"--root", root,
		"--mod", modDir,
		"--mod-config", cfgPath,
		"--out", outDir,
		"--verify",
	})
	if code != 0 {
		t.Fatalf("mod overlay + mod-config export exited %d, want 0", code)
	}
	metaRaw, err := os.ReadFile(filepath.Join(outDir, modlibrary.MetadataFile))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := modlibrary.ParseMetadata(metaRaw)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Content().Limits.Units != 1024 || meta.Content().Limits.Weapons != 512 {
		t.Fatalf("exported manifest limits = %+v, want units=1024 weapons=512", meta.Content().Limits)
	}
}

func TestCLIFlagErrorsAndDiagnostics(t *testing.T) {
	// Missing required flags -> exit code 2.
	if code := runCLI([]string{}); code != 2 {
		t.Fatalf("missing flags code = %d, want 2", code)
	}
	// Unknown --only selector -> exit code 2.
	if code := runCLI([]string{"--root", t.TempDir(), "--out", t.TempDir(), "--only", "bogus/selector"}); code != 2 {
		t.Fatalf("unknown selector code = %d, want 2", code)
	}
	// Unmatched selective target -> exit code 1.
	root := writeSyntheticRoot(t, false)
	if code := runCLI([]string{"--root", root, "--out", t.TempDir(), "--only", "units/doesnotexist"}); code != 1 {
		t.Fatalf("missing selective unit code = %d, want 1", code)
	}
	// Broken Lua in source -> actionable diagnostic and exit code 1.
	badRoot := writeSyntheticRoot(t, false)
	if err := os.WriteFile(filepath.Join(badRoot, "units/looselua.lua"), []byte("return { bad = "), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runCLI([]string{"--root", badRoot, "--out", t.TempDir(), "--only", "units/looselua"}); code != 1 {
		t.Fatalf("broken lua source code = %d, want 1", code)
	}
}

func TestVerifyCatchesTamperedOutput(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	outDir := filepath.Join(t.TempDir(), "tamper")
	if code := runCLI([]string{"--root", root, "--out", outDir}); code != 0 {
		t.Fatalf("initial export failed: %d", code)
	}

	// Tamper exported unit stat and ensure runVerify rejects it.
	unitFile := filepath.Join(outDir, "units/armcom.lua")
	data, err := os.ReadFile(unitFile)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), "= 3000,", "= 9999,", 1)
	if tampered == string(data) {
		t.Fatalf("could not find maxdamage in:\n%s", string(data))
	}
	if err := os.WriteFile(unitFile, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}

	srcFS, err := mountSources(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srcFS.Close()
	sel, _ := parseSelectors("")
	rep := &exportReport{WroteModernAI: true, UsedLimits: content.RetailLimits()}
	if err := runVerify(srcFS, outDir, content.RetailLimits(), "", sel, rep); err == nil {
		t.Fatal("runVerify succeeded on tampered unit, expected parity failure")
	}
}

func TestSelectiveSelectorsAllFamiliesAndArchiveModFlag(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	selectors := []string{
		"weapons/base",
		"features/corpses",
		"gamedata",
		"gamedata/sidedata",
		"gamedata/moveinfo",
		"gamedata/sound",
		"gamedata/allsound",
		"download/armflash",
		"ai/Hover",
		"scripts/headers",
		"factions/pack",
		"mod-manifest",
	}
	for _, s := range selectors {
		outDir := filepath.Join(t.TempDir(), "sel")
		if code := runCLI([]string{"--root", root, "--only", s, "--out", outDir, "--verify"}); code != 0 {
			t.Fatalf("--only %q --verify exited %d, want 0", s, code)
		}
	}

	// Test --mod pointing directly to a .ufo archive file.
	modArch := filepath.Join(t.TempDir(), "patch.ufo")
	f, err := os.Create(modArch)
	if err != nil {
		t.Fatal(err)
	}
	err = vfs.WriteArchive(f, []vfs.ArchiveFile{
		{Path: "units/armcom.fbi", Data: []byte("[UNITINFO]{\nUnitName=ARMCOM;\nName=PatchedCom;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM COMMANDER;\nSoundCategory=ARM_COM;\nMaxDamage=4000;\nBuilder=1;\nCanMove=1;\nBMCode=1;\n}")},
	}, vfs.ArchiveWriteOptions{})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	outArchMod := filepath.Join(t.TempDir(), "archmod")
	if code := runCLI([]string{"--root", root, "--mod", modArch, "--out", outArchMod, "--verify"}); code != 0 {
		t.Fatalf("--mod archive file exited %d, want 0", code)
	}
	unitData, err := os.ReadFile(filepath.Join(outArchMod, "units/armcom.lua"))
	if err != nil || !strings.Contains(string(unitData), "PatchedCom") {
		t.Fatalf("expected PatchedCom from archive --mod, got err=%v\n%s", err, string(unitData))
	}
}

