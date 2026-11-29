//go:build e2e_luabos

package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/client"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/gui"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func writeMainTestFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func buildMainMinimalTNT(t *testing.T) []byte {
	t.Helper()
	const w, h = 16, 16
	features := make([]uint16, w*h)
	for i := range features {
		features[i] = 0xFFFF
	}
	data, err := formats.EncodeTNT(formats.TNTWrite{
		Width: w, Height: h, TileIndices: make([]uint16, (w/2)*(h/2)),
		Heights: bytes.Repeat([]byte{20}, w*h), Features: features,
		TileGraphics: make([]byte, 1024), MinimapWidth: 2, MinimapHeight: 2, Minimap: make([]byte, 4),
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func buildMainMinimalThreeDO(t *testing.T) []byte {
	t.Helper()
	data, err := formats.EncodeThreeDO(&formats.ThreeDO{
		Root: 0,
		Objects: []formats.ThreeDOObject{{
			Version: 1, Name: "base", Selection: -1, Parent: -1, FirstChild: -1, NextSibling: -1,
			Vertices: []formats.ThreeDOVertex{{Y: 8 << 16}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func buildMainMinimalVismasksGAF(t *testing.T) []byte {
	t.Helper()
	frames := make([]formats.GAFWriteFrame, 10)
	for i := range frames {
		frames[i] = formats.GAFWriteFrame{Width: 4, Height: 4, Duration: 1, Pixels: bytes.Repeat([]byte{1}, 16)}
	}
	data, err := formats.EncodeGAF([]formats.GAFWriteEntry{{Name: "vismask", Frames: frames}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func buildMainMinimalCOB() []byte {
	const headerSize = 44
	scripts := []string{"Create"}
	pieces := []string{"base"}
	code := []uint32{0x10021001, 0, 0x10065000}
	offIdx := uint32(headerSize + len(code)*4)
	offSNames := offIdx + 4
	offPNames := offSNames + 4
	strStart := offPNames + 4
	out := make([]byte, int(strStart)+len(scripts[0])+1+len(pieces[0])+1)
	le := binary.LittleEndian
	le.PutUint32(out[0x00:], 4)
	le.PutUint32(out[0x04:], 1)
	le.PutUint32(out[0x08:], 1)
	le.PutUint32(out[0x0C:], uint32(len(code)))
	le.PutUint32(out[0x18:], offIdx)
	le.PutUint32(out[0x1C:], offSNames)
	le.PutUint32(out[0x20:], offPNames)
	le.PutUint32(out[0x24:], headerSize)
	le.PutUint32(out[0x28:], strStart)
	for i, w := range code {
		le.PutUint32(out[headerSize+i*4:], w)
	}
	le.PutUint32(out[offSNames:], strStart)
	copy(out[strStart:], "Create\x00")
	pOff := strStart + uint32(len("Create")+1)
	le.PutUint32(out[offPNames:], pOff)
	copy(out[pOff:], "base\x00")
	return out
}

func buildMainTestPalette() []byte {
	pal := make([]byte, 1024)
	for i := range 256 {
		pal[i*4+0] = byte(i)
		pal[i*4+1] = byte(i)
		pal[i*4+2] = byte(i)
	}
	return pal
}

func buildSyntheticNativeBaseInstall(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	pal := buildMainTestPalette()
	writeRoomArchive(t, root, "base.hpi",
		vfs.ArchiveFile{Path: "palettes/palette.pal", Data: pal},
		vfs.ArchiveFile{Path: "palettes/guipal.pal", Data: pal},
		vfs.ArchiveFile{Path: "gamedata/moveinfo.tdf", Data: []byte("[CLASS0]\n{\n\tName=KBOT2;\n\tFootPrintX=2;\n\tFootPrintZ=2;\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/sidedata.tdf", Data: []byte("[GENERAL]\n{\n\tbaseheight=480;\n}\n[SIDE0]\n{\n\tname=ARM;\n\tnameprefix=ARM;\n\tcommander=ARMCOM;\n\tfont=ARMFONT;\n\t[LOGO]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGYBAR]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGYNUM]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGYMAX]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGY0]{x1=0;y1=0;x2=1;y2=1;}\n\t[METALBAR]{x1=0;y1=0;x2=1;y2=1;}\n\t[METALNUM]{x1=0;y1=0;x2=1;y2=1;}\n\t[METALMAX]{x1=0;y1=0;x2=1;y2=1;}\n\t[METAL0]{x1=0;y1=0;x2=1;y2=1;}\n\t[TOTALUNITS]{x1=0;y1=0;x2=1;y2=1;}\n\t[TOTALTIME]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGYPRODUCED]{x1=0;y1=0;x2=1;y2=1;}\n\t[ENERGYCONSUMED]{x1=0;y1=0;x2=1;y2=1;}\n\t[METALPRODUCED]{x1=0;y1=0;x2=1;y2=1;}\n\t[METALCONSUMED]{x1=0;y1=0;x2=1;y2=1;}\n\t[LOGO2]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITNAME]{x1=0;y1=0;x2=1;y2=1;}\n\t[DAMAGEBAR]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITMETALMAKE]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITMETALUSE]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITENERGYMAKE]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITENERGYUSE]{x1=0;y1=0;x2=1;y2=1;}\n\t[MISSIONTEXT]{x1=0;y1=0;x2=1;y2=1;}\n\t[UNITNAME2]{x1=0;y1=0;x2=1;y2=1;}\n\t[DAMAGEBAR2]{x1=0;y1=0;x2=1;y2=1;}\n\t[NAME]{x1=0;y1=0;x2=1;y2=1;}\n\t[DESCRIPTION]{x1=0;y1=0;x2=1;y2=1;}\n\t[RELOAD1]{x1=0;y1=0;x2=1;y2=1;}\n\t[RELOAD2]{x1=0;y1=0;x2=1;y2=1;}\n\t[RELOAD3]{x1=0;y1=0;x2=1;y2=1;}\n}\n[CANBUILD]\n{\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/los.tdf", Data: []byte("[TABLEINFO]\n{\n\tnumtables=0;\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/translate.tdf", Data: []byte("[Commander]\n{\n\tenglish=Commander;\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/sound.tdf", Data: []byte("[ARM_COM]\n{\n\tselect1=armcomsel;\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/allsound.tdf", Data: []byte("[armcomsel]\n{\n\tsound=armcomsel;\n}\n")},
		vfs.ArchiveFile{Path: "weapons/weapons.tdf", Data: []byte("[LASER]\n{\n\tID=1;\n\tname=Laser;\n\trange=250;\n\t[DAMAGE]\n\t{\n\t\tdefault=50;\n\t}\n}\n")},
		vfs.ArchiveFile{Path: "units/armcom.fbi", Data: []byte("[UNITINFO]\n{\n\tUnitName=ARMCOM;\n\tName=Commander;\n\tSide=ARM;\n\tObjectName=ARMCOM;\n\tMaxDamage=1000;\n\tFootprintX=2;\n\tFootprintZ=2;\n\tBuildCostMetal=100;\n\tBuildCostEnergy=100;\n\tMovementClass=KBOT2;\n\tSoundCategory=ARM_COM;\n\tWeapon1=LASER;\n\tCorpse=ROCK01;\n}\n")},
		vfs.ArchiveFile{Path: "features/natural/rocks.tdf", Data: []byte("[ROCK01]\n{\n\tDescription=Rock;\n\tFootprintX=2;\n\tFootprintZ=2;\n\tHeight=10;\n\tObject=ROCK01;\n\tMetal=25;\n\tReclaimable=1;\n\tBlocking=1;\n}\n")},
		vfs.ArchiveFile{Path: "ai/default.txt", Data: []byte("plan any\n")},
		vfs.ArchiveFile{Path: "download/notes.txt", Data: []byte("authored fixture: no placements\n")},
		vfs.ArchiveFile{Path: "guis/notes.txt", Data: []byte("authored fixture: no build menus\n")},
		vfs.ArchiveFile{Path: "maps/TestMap.ota", Data: []byte("[GlobalHeader]\n{\n\tmissionname=TestMap;\n\tSize=2 x 2;\n\tnumplayers=2;\n\t[Schema 0]\n\t{\n\t\tType=Network 1;\n\t}\n}\n")},
		vfs.ArchiveFile{Path: "maps/TestMap.tnt", Data: buildMainMinimalTNT(t)},
		vfs.ArchiveFile{Path: "anims/vismasks.gaf", Data: buildMainMinimalVismasksGAF(t)},
		vfs.ArchiveFile{Path: "objects3d/armcom.3do", Data: buildMainMinimalThreeDO(t)},
		vfs.ArchiveFile{Path: "objects3d/rock01.3do", Data: buildMainMinimalThreeDO(t)},
		vfs.ArchiveFile{Path: "scripts/armcom.cob", Data: buildMainMinimalCOB()},
	)
	return root
}

func TestOnlineContentHandlesLuaAndBOSFiles(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	// Loose .lua and .bos in base simulation directories are detected by looseSimulationFiles.
	luaLooseRoot := t.TempDir()
	writeMainTestFile(t, luaLooseRoot, "units/custom.lua", []byte(`return { unitname = "CUSTOM", name = "Custom" }`))
	if !looseSimulationFiles([]string{luaLooseRoot}) {
		t.Fatal("looseSimulationFiles did not detect loose units/custom.lua")
	}
	bosLooseRoot := t.TempDir()
	writeMainTestFile(t, bosLooseRoot, "scripts/custom.bos", []byte("piece base;\nCreate() { return (0); }\n"))
	if !looseSimulationFiles([]string{bosLooseRoot}) {
		t.Fatal("looseSimulationFiles did not detect loose scripts/custom.bos")
	}

	// Base HPI archive containing .lua and .bos compiles cleanly via onlineRoomContent + roomCatalog.
	baseRoot := t.TempDir()
	pal := buildMainTestPalette()
	writeRoomArchive(t, baseRoot, "luabase.hpi",
		vfs.ArchiveFile{Path: "palettes/palette.pal", Data: pal},
		vfs.ArchiveFile{Path: "palettes/guipal.pal", Data: pal},
		vfs.ArchiveFile{Path: "gamedata/moveinfo.lua", Data: []byte("return { classes = { { name = \"KBOT2\", footprintx = 2, footprintz = 2 } } }\n")},
		vfs.ArchiveFile{Path: "gamedata/sidedata.lua", Data: []byte("return { baseheight = 480, sides = { { name = \"ARM\", nameprefix = \"ARM\", commander = \"ARMCOM\", font = \"ARMFONT\", anchors = { logo = {x1=0,y1=0,x2=1,y2=1}, energybar = {x1=0,y1=0,x2=1,y2=1}, energynum = {x1=0,y1=0,x2=1,y2=1}, energymax = {x1=0,y1=0,x2=1,y2=1}, energy0 = {x1=0,y1=0,x2=1,y2=1}, metalbar = {x1=0,y1=0,x2=1,y2=1}, metalnum = {x1=0,y1=0,x2=1,y2=1}, metalmax = {x1=0,y1=0,x2=1,y2=1}, metal0 = {x1=0,y1=0,x2=1,y2=1}, totalunits = {x1=0,y1=0,x2=1,y2=1}, totaltime = {x1=0,y1=0,x2=1,y2=1}, energyproduced = {x1=0,y1=0,x2=1,y2=1}, energyconsumed = {x1=0,y1=0,x2=1,y2=1}, metalproduced = {x1=0,y1=0,x2=1,y2=1}, metalconsumed = {x1=0,y1=0,x2=1,y2=1}, logo2 = {x1=0,y1=0,x2=1,y2=1}, unitname = {x1=0,y1=0,x2=1,y2=1}, damagebar = {x1=0,y1=0,x2=1,y2=1}, unitmetalmake = {x1=0,y1=0,x2=1,y2=1}, unitmetaluse = {x1=0,y1=0,x2=1,y2=1}, unitenergymake = {x1=0,y1=0,x2=1,y2=1}, unitenergyuse = {x1=0,y1=0,x2=1,y2=1}, missiontext = {x1=0,y1=0,x2=1,y2=1}, unitname2 = {x1=0,y1=0,x2=1,y2=1}, damagebar2 = {x1=0,y1=0,x2=1,y2=1}, name = {x1=0,y1=0,x2=1,y2=1}, description = {x1=0,y1=0,x2=1,y2=1}, reload1 = {x1=0,y1=0,x2=1,y2=1}, reload2 = {x1=0,y1=0,x2=1,y2=1}, reload3 = {x1=0,y1=0,x2=1,y2=1} } } }, canbuild = {} }\n")},
		vfs.ArchiveFile{Path: "gamedata/los.tdf", Data: []byte("[TABLEINFO]\n{\n\tnumtables=0;\n}\n")},
		vfs.ArchiveFile{Path: "gamedata/sound.lua", Data: []byte("return { categories = { { name = \"ARM_COM\", select1 = \"armcomsel\" } } }\n")},
		vfs.ArchiveFile{Path: "gamedata/allsound.lua", Data: []byte("return { aliases = { { alias = \"armcomsel\", sound = \"armcomsel\" } } }\n")},
		vfs.ArchiveFile{Path: "weapons/weapons.lua", Data: []byte("return { LASER = { id = 1, name = \"Laser\", range = 250, damage = { default = 50 } } }\n")},
		vfs.ArchiveFile{Path: "units/armcom.lua", Data: []byte("return { unitname = \"ARMCOM\", name = \"Lua Online Cmd\", side = \"ARM\", objectname = \"ARMCOM\", movementclass = \"KBOT2\", soundcategory = \"ARM_COM\", weapon1 = \"LASER\", corpse = \"ROCK01\", maxdamage = 1000, footprintx = 2, footprintz = 2, buildcostmetal = 100, buildcostenergy = 100 }\n")},
		vfs.ArchiveFile{Path: "features/natural/rocks.lua", Data: []byte("return { ROCK01 = { description = \"Rock\", footprintx = 2, footprintz = 2, height = 10, object = \"ROCK01\", metal = 25, reclaimable = 1, blocking = 1 } }\n")},
		vfs.ArchiveFile{Path: "ai/default.lua", Data: []byte("return { any = { weights = {}, limits = {} } }\n")},
		vfs.ArchiveFile{Path: "download/notes.txt", Data: []byte("authored fixture: no placements\n")},
		vfs.ArchiveFile{Path: "guis/notes.txt", Data: []byte("authored fixture: no build menus\n")},
		vfs.ArchiveFile{Path: "scripts/armcom.bos", Data: []byte("piece base;\nCreate() { return (0); }\n")},
		vfs.ArchiveFile{Path: "objects3d/armcom.3do", Data: buildMainMinimalThreeDO(t)},
		vfs.ArchiveFile{Path: "objects3d/rock01.3do", Data: buildMainMinimalThreeDO(t)},
		vfs.ArchiveFile{Path: "anims/vismasks.gaf", Data: buildMainMinimalVismasksGAF(t)},
		vfs.ArchiveFile{Path: "maps/TestMap.ota", Data: []byte("[GlobalHeader]\n{\n\tmissionname=TestMap;\n\tSize=2 x 2;\n\tnumplayers=2;\n\t[Schema 0]\n\t{\n\t\tType=Network 1;\n\t}\n}\n")},
		vfs.ArchiveFile{Path: "maps/TestMap.tnt", Data: buildMainMinimalTNT(t)},
	)
	cs := roomTestInstall(t, baseRoot)
	archives, err := baseArchives(cs)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := onlineRoomContent(cs, archives, nil, "TestMap")
	if err != nil {
		t.Fatalf("onlineRoomContent: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "luabase.hpi" {
		t.Fatalf("unexpected online room entries: %+v", entries)
	}
	cat, err := roomCatalog(cs, archives, nil, entries)
	if err != nil {
		t.Fatalf("roomCatalog with .lua and .bos archive: %v", err)
	}
	if cat.Units["armcom"] == nil || cat.Units["armcom"].Name != "Lua Online Cmd" || cat.Units["armcom"].Script == nil {
		t.Fatalf("roomCatalog missing lua/bos compiled armcom: %+v", cat.Units["armcom"])
	}
}

func TestShellHostReloadRefreshesAndRollsBackOnBrokenLuaBOS(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	baseRoot := buildSyntheticNativeBaseInstall(t)
	lib, err := openModLibrary()
	if err != nil {
		t.Fatal(err)
	}
	modSrc := t.TempDir()
	writeMainTestFile(t, modSrc, modlibrary.MetadataFile, []byte(`{"schema":1,"id":"hotreload-mod","name":"Hot Reload Mod","version":"1.0.0"}`))
	writeMainTestFile(t, modSrc, "units/armcom.lua", []byte(`return { unitname = "ARMCOM", name = "Reloaded V1", side = "ARM", objectname = "ARMCOM", movementclass = "KBOT2", soundcategory = "ARM_COM", weapon1 = "LASER", corpse = "ROCK01", maxdamage = 1500, footprintx = 2, footprintz = 2, buildcostmetal = 100, buildcostenergy = 100 }`))
	writeMainTestFile(t, modSrc, "scripts/armcom.bos", []byte("piece base;\nCreate() { return (0); }\n"))
	mod, err := lib.InstallDirectory(modSrc, modlibrary.InstallOptions{})
	if err != nil {
		t.Fatal(err)
	}

	opts := Options{Root: baseRoot, Mod: mod.ID, ModSet: true, Frontend: settings.FrontendNative, FrontendSet: true}
	cs, err := openContent(opts)
	if err != nil {
		t.Fatal(err)
	}
	shell, err := newGameShell(Options{Root: cs.root, Roots: cs.roots, Mod: mod.ID, ModSet: true, Frontend: settings.FrontendNative, FrontendSet: true}, cs)
	if err != nil {
		t.Fatal(err)
	}
	shell.attachSettings()
	shell.cam = &camera.Camera{ViewW: retailScreenW, ViewH: retailScreenH, MapW: retailScreenW, MapH: retailScreenH}
	cl, err := client.New(client.Options{Buffer: &frame.Buffer{}, Width: retailScreenW, Height: retailScreenH})
	if err != nil {
		t.Fatal(err)
	}
	oldCl := clPtr
	clPtr = cl
	defer func() { clPtr = oldCl }()
	if err := bindShellContent(shell, cl); err != nil {
		t.Fatal(err)
	}
	host := &shellHost{shell: shell}

	cat1, err := host.shell.cs.nlPreviewCatalog()
	if err != nil || cat1.Units["armcom"] == nil || cat1.Units["armcom"].Name != "Reloaded V1" {
		t.Fatalf("initial preview catalog = %+v, %v", cat1, err)
	}

	// Edit installed mod's .lua and .bos on disk and trigger reload via shellHost (and applyModsScreen path).
	writeMainTestFile(t, mod.Dir, "units/armcom.lua", []byte(`return { unitname = "ARMCOM", name = "Reloaded V2", side = "ARM", objectname = "ARMCOM", movementclass = "KBOT2", soundcategory = "ARM_COM", weapon1 = "LASER", corpse = "ROCK01", maxdamage = 2222, footprintx = 2, footprintz = 2, buildcostmetal = 100, buildcostenergy = 100 }`))
	writeMainTestFile(t, mod.Dir, "scripts/armcom.bos", []byte("piece base;\nCreate() { return (7); }\n"))

	pendingContentReload = &contentReloadRequest{
		selector: mod.ID,
		mod:      settings.ModSelection{ID: mod.ID, Version: mod.Version},
	}
	host.step(1.0/30, cl)
	if host.shell == shell {
		t.Fatalf("expected shellHost.reload to swap shell, notice=%q", host.shell.cs.modNotice)
	}
	cat2, err := host.shell.cs.nlPreviewCatalog()
	if err != nil || cat2.Units["armcom"] == nil || cat2.Units["armcom"].Name != "Reloaded V2" || cat2.Units["armcom"].MaxDamage != 2222 || cat2.Units["armcom"].Script == nil {
		t.Fatalf("reloaded preview catalog did not pick up V2 Lua/BOS edit: %+v, %v", cat2, err)
	}
	vm := cob.NewVM(cat2.Units["armcom"].Script)
	if !vm.StartByName("Create", nil) {
		t.Fatal("StartByName(Create) failed on reloaded BOS")
	}
	tid := vm.LastStartedThread()
	vm.Drain(1)
	if ret, ok := vm.ConsumeReturn(tid); !ok || ret != 7 {
		t.Fatalf("reloaded BOS Create() = %d (ok=%v), want 7", ret, ok)
	}

	// Break Lua on disk and verify atomic rollback leaves V2 shell intact and surfaces actionable diagnostics.
	beforeBroken := host.shell
	modsUI = &modsScreen{lib: lib, installed: []modlibrary.Mod{mod}, selected: 1}
	defer func() { modsUI = nil }()
	writeMainTestFile(t, mod.Dir, "units/armcom.lua", []byte("return {\n\tunitname = \"ARMCOM\",\n\tmaxdamage = ???,\n}\n"))

	var gotReloadErr error
	pendingContentReload = &contentReloadRequest{
		selector: mod.ID,
		mod:      settings.ModSelection{ID: mod.ID, Version: mod.Version},
		onComplete: func(_ *gameShell, err error) {
			gotReloadErr = err
		},
	}
	host.step(1.0/30, cl)
	if host.shell != beforeBroken {
		t.Fatal("failed reload should roll back and keep prior working shell")
	}
	if !strings.Contains(modsUI.notice, "units/armcom.lua") || !strings.Contains(modsUI.notice, "Mod switch failed:") {
		t.Fatalf("expected shortened notice naming units/armcom.lua in modsUI.notice, got %q", modsUI.notice)
	}
	diag := formatDiagnostic(gotReloadErr)
	if !strings.Contains(diag, "units/armcom.lua") || !strings.Contains(diag, ":") || (!strings.Contains(diag, "maxdamage") && !strings.Contains(diag, "???")) {
		t.Fatalf("expected actionable diagnostic (units/armcom.lua, line:column, snippet) in formatDiagnostic(err), got %q", diag)
	}

	// Verify rollback notice also propagates to cs.modNotice when modsUI is nil.
	modsUI = nil
	pendingContentReload = &contentReloadRequest{
		selector: mod.ID,
		mod:      settings.ModSelection{ID: mod.ID, Version: mod.Version},
	}
	host.step(1.0/30, cl)
	if host.shell != beforeBroken {
		t.Fatal("failed reload without modsUI should still roll back")
	}
	if !strings.Contains(host.shell.cs.modNotice, "units/armcom.lua") || !strings.Contains(host.shell.cs.modNotice, ":") {
		t.Fatalf("expected actionable diagnostic in cs.modNotice, got %q", host.shell.cs.modNotice)
	}
	_ = host.shell.cs.Close()
}

func TestUnitViewerReloadContentButtonAndGating(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	baseRoot := buildSyntheticNativeBaseInstall(t)
	opts := Options{Root: baseRoot, Frontend: settings.FrontendNative, FrontendSet: true}
	cs, err := openContent(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	shell, err := newGameShell(opts, cs)
	if err != nil {
		t.Fatal(err)
	}
	shell.cam = &camera.Camera{ViewW: retailScreenW, ViewH: retailScreenH, MapW: retailScreenW, MapH: retailScreenH}
	cl, err := client.New(client.Options{Buffer: &frame.Buffer{}, Width: retailScreenW, Height: retailScreenH})
	if err != nil {
		t.Fatal(err)
	}
	oldCl := clPtr
	clPtr = cl
	defer func() { clPtr = oldCl }()
	if err := bindShellContent(shell, cl); err != nil {
		t.Fatal(err)
	}

	findReloadButton := func(p *ui.Panel) (int, gui.Gadget, bool) {
		if p == nil || p.Window == nil {
			return -1, gui.Gadget{}, false
		}
		for i, g := range p.Window.Gadgets {
			if strings.Contains(strings.ToUpper(g.Name), "RELOAD") || strings.Contains(strings.ToLower(g.Text), "reload") {
				return i, g, true
			}
		}
		return -1, gui.Gadget{}, false
	}

	ts := &toolsScreen{}
	ts.show(shell)
	ts.openViewer()
	defer ts.release()

	deadline := time.Now().Add(5 * time.Second)
	for ts.loading != nil && time.Now().Before(deadline) {
		ts.pollLoad()
		time.Sleep(time.Millisecond)
	}
	if ts.loadErr != nil {
		t.Fatalf("unit viewer initial load failed: %v", ts.loadErr)
	}

	idx, gad, ok := findReloadButton(ts.panel)
	if !ok {
		t.Fatal("Unit Viewer missing offline RELOAD / Reload Content button")
	}
	if gad.GrayedOut != 0 {
		t.Fatalf("offline Reload Content button unexpectedly disabled: %+v", gad)
	}

	// Simulate active battle / online session and confirm reload is disabled or blocked.
	shell.battle = &battleSession{}
	ts.refreshControls()
	if ts.panel.Window.Gadgets[idx].GrayedOut == 0 {
		pendingContentReload = nil
		prevCS := ts.cs
		ts.activateTool(gad.Name)
		if ts.cs != prevCS || pendingContentReload != nil {
			t.Fatal("Reload Content must be blocked during an active battle")
		}
		pendingContentReload = nil
	}
	shell.battle = nil
	shell.online = &onlineScreen{}
	ts.refreshControls()
	if ts.panel.Window.Gadgets[idx].GrayedOut == 0 {
		pendingContentReload = nil
		prevCS := ts.cs
		ts.activateTool(gad.Name)
		if ts.cs != prevCS || pendingContentReload != nil {
			t.Fatal("Reload Content must be blocked during an online session")
		}
		pendingContentReload = nil
	}
	shell.online = nil
}

func TestResolveStartupAIOverridesPrecedenceWithSettingsAndAIFlag(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv(settings.EnvPath, settingsPath)
	saved := settings.Defaults()
	saved.ModernAI = settings.ModernAI{
		All:        settings.AIParams{"style": "eco", "jitter": "0"},
		Difficulty: map[string]settings.AIParams{"hard": {"w_army": "120"}},
		Players:    map[string]settings.AIParams{"2": {"style": "tower"}},
	}
	if err := saved.SaveTo(settingsPath); err != nil {
		t.Fatal(err)
	}

	// Saved settings.json layers are loaded and canonicalized when --ai is absent.
	stockAI := content.DefaultModernAIConfig()
	gotSaved, err := resolveStartupAIOverrides(Options{}, stockAI)
	if err != nil {
		t.Fatalf("resolveStartupAIOverrides(saved): %v", err)
	}
	if gotSaved.All != "jitter=0,style=eco" || gotSaved.Difficulty[2] != "w_army=120" || gotSaved.Players[1] != "style=tower" {
		t.Fatalf("unexpected saved AI overrides: %+v", gotSaved)
	}

	// --ai flag overrides saved settings.json modernAI.
	opts, err := parseFlags([]string{"--ai", "style=units,w_army=90"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(--ai): %v", err)
	}
	gotCLI, err := resolveStartupAIOverrides(opts, stockAI)
	if err != nil {
		t.Fatalf("resolveStartupAIOverrides(--ai): %v", err)
	}
	if gotCLI.CLI != "style=units,w_army=90" {
		t.Fatalf("--ai CLI layer = %q, want style=units,w_army=90", gotCLI.CLI)
	}
	merged, err := gotCLI.For(1, ai.DifficultyHard)
	if err != nil {
		t.Fatalf("gotCLI.For(1, Hard): %v", err)
	}
	if merged != "jitter=0,style=units,w_army=90" {
		t.Fatalf("--ai did not override settings.json key-by-key: got %q, want %q", merged, "jitter=0,style=units,w_army=90")
	}

	// Invalid difficulty key in settings.json fails aiOverridesFromSettings with actionable path.
	_, badErr := aiOverridesFromSettings(settings.ModernAI{
		Difficulty: map[string]settings.AIParams{"brutal": {"style": "eco"}},
	}, settingsPath, stockAI)
	if badErr == nil || !strings.Contains(badErr.Error(), "modernAI.difficulty.brutal") {
		t.Fatalf("expected modernAI.difficulty.brutal error, got %v", badErr)
	}
}
