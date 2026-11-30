package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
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
		"objects3d/armcom.3do":      string(synthModelBytes(t)),
		"maps/test.ota":             "[GlobalHeader]{}",
		"maps/test.tnt":             string(synthTNTBytes()),
		"anims/vismasks.gaf":        string(synthGAFBytes(t)),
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

	// Verify scripts/custom.h + virtual sfxtype.h/exptype.h were exported at exact paths.
	for _, h := range []string{"scripts/custom.h", "scripts/headers/sfxtype.h", "scripts/headers/exptype.h"} {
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
		"maps/test.lua",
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

func TestBrokenBOSAndUnscriptedUnits(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	brokenMod := t.TempDir()
	if err := os.MkdirAll(filepath.Join(brokenMod, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenMod, "scripts/armcom.bos"), []byte("piece base;\nCreate() { bad_token ???; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. CLI selective export of broken .bos must exit 1 (and not silently pass --verify).
	outBroken := filepath.Join(t.TempDir(), "out_broken_script")
	if code := runCLI([]string{"--root", root, "--mod", brokenMod, "--only", "scripts/armcom", "--out", outBroken, "--verify"}); code == 0 {
		t.Fatal("expected non-zero exit on broken .bos during --only scripts/armcom --verify")
	}

	// 2. Export + verify directly to assert structured *bos.Error fields.
	srcFS, err := mountSources(root, []string{brokenMod})
	if err != nil {
		t.Fatal(err)
	}
	defer srcFS.Close()

	selScript, _ := parseSelectors("scripts/armcom")
	if _, err := runExport(srcFS, srcFS.ProviderIDs(), exportOptions{
		OutDir:    filepath.Join(t.TempDir(), "exp"),
		Selectors: selScript,
		Limits:    content.RetailLimits(),
	}); err == nil {
		t.Fatal("runExport succeeded on broken .bos, expected *bos.Error")
	} else {
		var bosErr *bos.Error
		if !errors.As(err, &bosErr) {
			t.Fatalf("expected *bos.Error, got %T: %v", err, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "logical path scripts/armcom.bos") || !strings.Contains(msg, "providers searched") || !strings.Contains(msg, "line 2:") || !strings.Contains(msg, "bad_token") {
			t.Fatalf("unexpected *bos.Error diagnostic:\n%s", msg)
		}
	}

	// 3. --only units/armcom --verify (without exporting scripts/armcom) still catches broken source .bos.
	selUnit, _ := parseSelectors("units/armcom")
	outUnitOnly := filepath.Join(t.TempDir(), "out_unit_only")
	repUnitOnly, err := runExport(srcFS, srcFS.ProviderIDs(), exportOptions{
		OutDir:    outUnitOnly,
		Selectors: selUnit,
		Limits:    content.RetailLimits(),
	})
	if err != nil {
		t.Fatalf("runExport units/armcom unexpected error: %v", err)
	}
	if err := runVerify(srcFS, outUnitOnly, content.RetailLimits(), "", selUnit, repUnitOnly); err == nil {
		t.Fatal("runVerify succeeded when source scripts/armcom.bos was broken")
	} else {
		var bosErr *bos.Error
		if !errors.As(err, &bosErr) {
			t.Fatalf("expected *bos.Error from runVerify, got %T: %v", err, err)
		}
	}

	// 4. Tampering exported scripts/armcom.bos triggers *bos.Error in runVerify.
	validOut := filepath.Join(t.TempDir(), "valid_out")
	if code := runCLI([]string{"--root", root, "--out", validOut}); code != 0 {
		t.Fatalf("valid export failed: %d", code)
	}
	if err := os.WriteFile(filepath.Join(validOut, "scripts/armcom.bos"), []byte("piece base;\nCreate() { broken ???; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanFS, err := mountSources(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanFS.Close()
	selFull, _ := parseSelectors("")
	repFull := &exportReport{WroteModernAI: true, UsedLimits: content.RetailLimits()}
	if err := runVerify(cleanFS, validOut, content.RetailLimits(), "", selFull, repFull); err == nil {
		t.Fatal("runVerify succeeded on tampered scripts/armcom.bos")
	} else {
		var bosErr *bos.Error
		if !errors.As(err, &bosErr) {
			t.Fatalf("expected *bos.Error on tampered .bos, got %T: %v", err, err)
		}
	}

	// 5. Genuinely unscripted unit (no .cob/.bos) exports and passes --verify cleanly.
	unscriptedMod := filepath.Join(t.TempDir(), "unscripted.ufo")
	f, err := os.Create(unscriptedMod)
	if err != nil {
		t.Fatal(err)
	}
	err = vfs.WriteArchive(f, []vfs.ArchiveFile{
		{Path: "units/noscript.fbi", Data: []byte("[UNITINFO]{\nUnitName=NOSCRIPT;\nName=NoScript;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nMaxDamage=100;\n}")},
	}, vfs.ArchiveWriteOptions{})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code := runCLI([]string{"--root", root, "--mod", unscriptedMod, "--out", filepath.Join(t.TempDir(), "unscripted_out"), "--verify"}); code != 0 {
		t.Fatalf("unscripted unit export + verify exited %d, want 0", code)
	}
}

func TestArchiveFactionDamageAndDownloadVerify(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	scriptBytes := synthCOBBytes(t, "piece base;\nCreate() { return (0); }\n")

	packPath := filepath.Join(t.TempDir(), "faction_full.ufo")
	f, err := os.Create(packPath)
	if err != nil {
		t.Fatal(err)
	}
	err = vfs.WriteArchive(f, []vfs.ArchiveFile{
		{Path: "units/packtank.fbi", Data: []byte("[UNITINFO]{\nUnitName=PACKTANK;\nName=PackTank;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nMaxDamage=400;\n}")},
		{Path: "scripts/packtank.cob", Data: scriptBytes},
		{Path: "factions/packfull/sidedata.tdf", Data: []byte("[GENERAL]{}\n")},
		{Path: "factions/packfull/damage.tdf", Data: []byte("[ARM_LASER]{PACKTANK=77;}\n")},
		{Path: "factions/packfull/download.tdf", Data: []byte("[MENU0]{UNITMENU=ARMCOM;MENU=2;BUTTON=3;UNITNAME=PACKTANK;}\n")},
	}, vfs.ArchiveWriteOptions{})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Full export + --verify passes with FactionDamage & DownloadMenuPlacement parity.
	outFull := filepath.Join(t.TempDir(), "faction_full_out")
	if code := runCLI([]string{"--root", root, "--mod", packPath, "--out", outFull, "--verify"}); code != 0 {
		t.Fatalf("faction damage/download full --verify exited %d, want 0", code)
	}
	// Selective --only factions/packfull --verify also passes.
	outSel := filepath.Join(t.TempDir(), "faction_sel_out")
	if code := runCLI([]string{"--root", root, "--mod", packPath, "--only", "factions/packfull", "--out", outSel, "--verify"}); code != 0 {
		t.Fatalf("faction damage/download selective --verify exited %d, want 0", code)
	}

	// Cross-archive isolation must still fail when faction damage names a unit from another archive.
	badPackPath := filepath.Join(t.TempDir(), "faction_bad.ufo")
	bf, err := os.Create(badPackPath)
	if err != nil {
		t.Fatal(err)
	}
	err = vfs.WriteArchive(bf, []vfs.ArchiveFile{
		{Path: "factions/packbad/sidedata.tdf", Data: []byte("[GENERAL]{}\n")},
		{Path: "factions/packbad/damage.tdf", Data: []byte("[ARM_LASER]{ARMCOM=55;}\n")},
	}, vfs.ArchiveWriteOptions{})
	bf.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code := runCLI([]string{"--root", root, "--mod", badPackPath, "--out", filepath.Join(t.TempDir(), "faction_bad_out"), "--verify"}); code == 0 {
		t.Fatal("expected cross-archive faction damage referencing ARMCOM to fail")
	}
}

func TestHeaderPrecedenceSubdirsAndRecordDedup(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	modDir := t.TempDir()
	for rel, body := range map[string]string{
		"scripts/headers/custom.h": "#define CUSTOM_SPEED 99\n",
		"scripts/sub/bar.h":        "#define BAR_VAL 7\n",
		"scripts/sub/foo.h":        "#include \"bar.h\"\n#define FOO_VAL (BAR_VAL + 1)\n",
		"scripts/armcom.bos": "#include \"sfxtype.h\"\n#include \"exptype.h\"\n#include \"custom.h\"\n#include \"headers/custom.h\"\n#include \"sub/foo.h\"\n" +
			"piece base, turret;\nstatic-var a, b, c;\nCreate() {\n\ta = CUSTOM_SPEED;\n\tb = FOO_VAL;\n\tturn turret to y-axis <45> now;\n}\n",
		"units/helpers/shared.lua": "return { maxdamage = 777 }\n",
		"units/lua_a.lua":          "local h = require(\"units/helpers/shared\")\nreturn unit { unitname = \"LUA_A\", name = \"LuaA\", side = \"ARM\", objectname = \"ARMCOM\", maxdamage = h.maxdamage }\n",
		"units/lua_b.lua":          "local h = require(\"units/helpers/shared\")\nreturn unit { unitname = \"LUA_B\", name = \"LuaB\", side = \"ARM\", objectname = \"ARMCOM\", maxdamage = h.maxdamage }\n",
	} {
		full := filepath.Join(modDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	outDir := filepath.Join(t.TempDir(), "hdr_out")
	srcFS, err := mountSources(root, []string{modDir})
	if err != nil {
		t.Fatal(err)
	}
	defer srcFS.Close()

	sel, _ := parseSelectors("")
	rep, err := runExport(srcFS, srcFS.ProviderIDs(), exportOptions{
		OutDir:    outDir,
		Selectors: sel,
		Limits:    content.RetailLimits(),
	})
	if err != nil {
		t.Fatalf("runExport failed: %v", err)
	}
	if err := runVerify(srcFS, outDir, content.RetailLimits(), "", sel, rep); err != nil {
		t.Fatalf("runVerify failed: %v", err)
	}

	// Verify both scripts/custom.h and scripts/headers/custom.h plus scripts/sub/{foo,bar}.h exist cleanly.
	for _, rel := range []string{"scripts/custom.h", "scripts/headers/custom.h", "scripts/sub/foo.h", "scripts/sub/bar.h"} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing exported header %s: %v", rel, err)
		}
	}

	// Verify rep.ExportedFiles contains shared require() dependency exactly once.
	count := 0
	for _, p := range rep.ExportedFiles {
		if p == "units/helpers/shared.lua" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("units/helpers/shared.lua recorded %d times in rep.ExportedFiles, want 1", count)
	}
}

func TestFBIUnknownIDAndCanBuildParity(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	modUfo := filepath.Join(t.TempDir(), "fbi_unknowns.ufo")
	f, err := os.Create(modUfo)
	if err != nil {
		t.Fatal(err)
	}
	err = vfs.WriteArchive(f, []vfs.ArchiveFile{
		{Path: "units/idunit.fbi", Data: []byte("[UNITINFO]{\nUnitName=IDUNIT;\nid=99;\ncanbuild=foo;\nName=ID Unit;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nMaxDamage=350;\n}")},
		{Path: "units/nonameid.fbi", Data: []byte("[UNITINFO]{\nid=77;\nName=NoNameID;\nObjectName=ARMCOM;\nMaxDamage=100;\n}")},
	}, vfs.ArchiveWriteOptions{})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "fbi_unknowns_out")
	if code := runCLI([]string{"--root", root, "--mod", modUfo, "--out", outDir, "--verify"}); code != 0 {
		t.Fatalf("fbi unknown id/canbuild export + verify exited %d, want 0", code)
	}
}

func TestBuildAnimFunctionIDsSharedEntry(t *testing.T) {
	// Construct a program where Create and Activate share code entry 0, while
	// StartBuilding has its own separate entry point 1.
	shared := &cob.Program{
		Scripts: map[string]int{
			"Create":        0,
			"Activate":      0,
			"StartBuilding": 1,
		},
		ScriptsByID: []int{0, 0, 1},
		Code:        []uint32{0x10065000, 0x10065000}, // return, return
	}
	// Since Create shares entry 0 with Activate, Activate must be excluded just like
	// internal/cob/build_animation.go, leaving only StartBuilding (script ID 2).
	if got := buildAnimFunctionIDs(shared); !slices.Equal(got, []int{2}) {
		t.Fatalf("buildAnimFunctionIDs(shared) = %v, want [2]", got)
	}
}

func TestModConfigLayoutRemappingAndVerify(t *testing.T) {
	root := t.TempDir()
	scriptBytes := synthCOBBytes(t, "#include \"sfxtype.h\"\n#include \"exptype.h\"\npiece base;\nCreate() { return (0); }\n")
	writeRemappedUfo := func(name string, files map[string]string) {
		var list []vfs.ArchiveFile
		for p, body := range files {
			list = append(list, vfs.ArchiveFile{Path: p, Data: []byte(body)})
		}
		f, err := os.Create(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := vfs.WriteArchive(f, list, vfs.ArchiveWriteOptions{}); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
	writeRemappedUfo("layout_base.ufo", map[string]string{
		"gamedatE/sidedata.tdf":  "[GENERAL]{baseheight=480;}\n" + synthSideSection(0, "ARM", "ARMCOM"),
		"gamedatE/moveinfo.tdf":  "[CLASS0]{Name=TANK2;FootPrintX=2;FootPrintZ=2;MaxSlope=20;}",
		"gamedatE/sound.tdf":     "[ARM_COM]{select1=COMSEL1;}",
		"gamedatE/allsound.tdf":  "[COMSEL1]{sound=sounds/comsel.wav;}",
		"gamedatE/los.tdf":       "[TABLEINFO]{numtables=1;}[TABLE1]{numlines=1;line1=1,1,1;}",
		"unitsE/armcom.fbi":      "[UNITINFO]{\nUnitName=ARMCOM;\nName=Commander;\nSide=ARM;\nObjectName=ARMCOM;\nCategory=ARM;\nSoundCategory=ARM_COM;\nMovementClass=TANK2;\nWeapon1=ARM_LASER;\nBuilder=1;\nMaxDamage=2500;\n}",
		"weaponE/base.tdf":       "[NOWEAPON]{ID=0;}\n[ARM_LASER]{ID=1;name=Laser;range=250;weaponvelocity=400;reloadtime=1.0;[DAMAGE]{default=40;}}",
		"featE/corpses/dead.tdf": "[armcom_dead]{Description=Wreck;FootPrintX=2;FootPrintZ=2;Metal=50;}",
		"scriptE/armcom.cob":     string(scriptBytes),
		"aiE/default.txt":        "plan any\nweight ARMCOM 0.5\n",
		"downE/armcom.tdf":       "[MENU0]{UNITMENU=ARMCOM;MENU=2;BUTTON=0;UNITNAME=ARMCOM;}",
		"modelsE/armcom.3do":     string(synthModelBytes(t)),
		"maps/test.ota":          "[GlobalHeader]{}",
		"maps/test.tnt":          string(synthTNTBytes()),
		"anims/vismasks.gaf":     string(synthGAFBytes(t)),
	})

	cfgPath := filepath.Join(t.TempDir(), "layout-mod.json")
	cfgDoc := map[string]any{
		"schema":  2,
		"id":      "remapped-layout",
		"name":    "Remapped Layout",
		"version": "1.0",
		"content": map[string]any{
			"layout": map[string]string{
				"units":     "unitsE",
				"weapons":   "weaponE",
				"features":  "featE",
				"gamedata":  "gamedatE",
				"scripts":   "scriptE",
				"ai":        "aiE",
				"download":  "downE",
				"objects3d": "modelsE",
			},
		},
	}
	rawCfg, _ := json.Marshal(cfgDoc)
	if err := os.WriteFile(cfgPath, rawCfg, 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "layout_out")
	if code := runCLI([]string{"--root", root, "--mod-config", cfgPath, "--out", outDir, "--verify"}); code != 0 {
		t.Fatalf("layout remapped export + verify exited %d, want 0", code)
	}

	// Verify output uses standard retail directory names and omits content.layout from manifest.
	for _, rel := range []string{
		"units/armcom.lua",
		"weapons/base.lua",
		"features/corpses/dead.lua",
		"gamedata/sidedata.lua",
		"scripts/armcom.bos",
		"ai/default.lua",
		"download/armcom.lua",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing normalized exported file %s: %v", rel, err)
		}
	}
	metaRaw, err := os.ReadFile(filepath.Join(outDir, modlibrary.MetadataFile))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := modlibrary.ParseMetadata(metaRaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Content().Directories) != 0 {
		t.Fatalf("exported manifest should omit content.layout, got %v", meta.Content().Directories)
	}
}

func TestIncludeAssetsAndStandaloneVerify(t *testing.T) {
	root := writeSyntheticRoot(t, false)
	// Add loose music, video, PCX bitmap, inert gamedata, and OS clutter to verify selective admission.
	var miniPCX bytes.Buffer
	pcxHdr := make([]byte, 128)
	pcxHdr[0], pcxHdr[1] = 0x0a, 5
	pcxHdr[8], pcxHdr[66] = 1, 2
	miniPCX.Write(pcxHdr)
	miniPCX.Write([]byte{4, 9})
	pcxPal := make([]byte, 768)
	pcxPal[4*3+0], pcxPal[4*3+1], pcxPal[4*3+2] = 11, 22, 33
	pcxPal[9*3+0], pcxPal[9*3+1], pcxPal[9*3+2] = 44, 55, 66
	miniPCX.Write(pcxPal)
	for rel, body := range map[string]string{
		"music/track01.mp3":      "fake-mp3-bytes",
		"Data/intro.zrb":         "fake-zrb-bytes",
		"unitpics/ARMCOM.PCX":    miniPCX.String(),
		"guis/MAINMENU.GUI":      "[GADGET0]{[COMMON]{id=0;name=HEADER;width=640;height=480;active=1;}panel=MAIN;}[GADGET1]{[COMMON]{id=1;name=SINGLE;xpos=10;ypos=20;width=96;height=20;active=1;}text=SINGLE;quickkey=83;}",
		"guis/ARMBUTT.FNT":       string([]byte{1, 0, 0, 255, 6, 0, 1, 128}),
		"fonts/COMIX.FNT":        string([]byte{2, 0, 1, 255, 6, 0, 2, 0xa0}),
		"gamedata/help.tdf":      "[Help]{Line0=A|Attack;}",
		"camps/Arm Campaign.tdf": "[HEADER]{campaignside=ARM;}[MISSION0]{missionfile=test.ota;missionname=First;}",
		"camps/useonly/ac01.tdf": "[ARMCOM]{}[ARMFLASH]{}",
		"camps/useonly/zero.tdf": "",
		"gamedata/version.tdf":   "[VERSION]{version=3.1;}",
		"units/.DS_Store":        "junk",
		"maps/stray_ignore.tdf":  "[STRAY]{}",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	outFull := filepath.Join(t.TempDir(), "standalone_base")
	if code := runCLI([]string{"--root", root, "--out", outFull, "--include-assets", "--verify"}); code != 0 {
		t.Fatalf("--include-assets --verify exited %d, want 0", code)
	}
	if code := runCLI([]string{"--root", root, "--out", outFull, "--include-assets", "--verify-only"}); code != 0 {
		t.Fatalf("--include-assets --verify-only exited %d, want 0", code)
	}

	for _, rel := range []string{
		"units/armcom.lua",
		"scripts/armcom.bos",
		"objects3d/armcom.3do",
		"anims/vismasks.gaf",
		"maps/test.tnt",
		"maps/test.lua",
		"gamedata/los.lua",
		"gamedata/meteor.lua",
		"gamedata/translate.lua",
		"gamedata/help.lua",
		"camps/Arm Campaign.lua",
		"camps/useonly/ac01.lua",
		"camps/useonly/zero.lua",
		"music/track01.mp3",
		"data/intro.zrb",
		"unitpics/armcom.png",
		"guis/mainmenu.lua",
		"guis/armbutt.png",
		"fonts/comix.png",
	} {
		if _, err := os.Stat(filepath.Join(outFull, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing expected standalone file %s: %v", rel, err)
		}
	}
	for _, excluded := range []string{
		"gamedata/version.tdf",
		"units/.DS_Store",
		"maps/stray_ignore.tdf",
		"units/armcom.fbi",
		"unitpics/ARMCOM.PCX",
		"unitpics/armcom.pcx",
		"guis/MAINMENU.GUI",
		"guis/mainmenu.gui",
		"guis/ARMBUTT.FNT",
		"guis/armbutt.fnt",
		"fonts/COMIX.FNT",
		"fonts/comix.fnt",
		"gamedata/los.tdf",
		"gamedata/meteor.tdf",
		"gamedata/translate.tdf",
		"gamedata/help.tdf",
		"camps/Arm Campaign.tdf",
		"camps/useonly/ac01.tdf",
		"maps/test.ota",
	} {
		if _, err := os.Stat(filepath.Join(outFull, filepath.FromSlash(excluded))); err == nil {
			t.Fatalf("unexpected excluded file %s was exported", excluded)
		}
	}

	// Selective --only assets/maps,assets/anims should extract only those asset directories.
	outSub := filepath.Join(t.TempDir(), "sub_assets")
	if code := runCLI([]string{"--root", root, "--only", "assets/maps,assets/anims", "--out", outSub}); code != 0 {
		t.Fatalf("--only assets/maps,assets/anims exited %d, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(outSub, "maps", "test.tnt")); err != nil {
		t.Fatalf("missing maps/test.tnt in selective asset export: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outSub, "anims", "vismasks.gaf")); err != nil {
		t.Fatalf("missing anims/vismasks.gaf in selective asset export: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outSub, "objects3d", "armcom.3do")); err == nil {
		t.Fatal("objects3d should not be exported when --only selects maps and anims")
	}
}
