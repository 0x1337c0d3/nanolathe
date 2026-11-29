package e2e_luabos_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/save"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestSyntheticVFSPrecedenceBaseline(t *testing.T) {
	baseFiles := []vfs.ArchiveFile{
		{Path: "gamedata/test.txt", Data: []byte("base-hpi")},
		{Path: "only_base.txt", Data: []byte("only-base")},
	}
	patchFiles := []vfs.ArchiveFile{
		{Path: "gamedata/test.txt", Data: []byte("patch-hpi")},
	}
	dirFiles := map[string][]byte{
		"gamedata/test.txt": []byte("loose-dir"),
		"gamedata/dir.txt":  []byte("dir-only"),
	}

	// Case 1: directory priority > HPI priority -> directory wins.
	fsDirWins := mountOverlayVFS(t, []hpiMountSpec{
		{Name: "base.hpi", Priority: 10, Compress: true, Files: baseFiles},
		{Name: "patch.hpi", Priority: 20, Compress: false, Files: patchFiles},
	}, []dirMountSpec{
		{Priority: 30, Files: dirFiles},
	})
	got, err := fsDirWins.ReadFile("gamedata/test.txt")
	if err != nil || string(got) != "loose-dir" {
		t.Fatalf("dir-wins ReadFile = %q, %v; want loose-dir", string(got), err)
	}
	info, err := fsDirWins.Stat("gamedata/test.txt")
	if err != nil || info.Source.ProviderType != "directory" {
		t.Fatalf("dir-wins Stat provider = %+v, %v", info.Source, err)
	}

	// Case 2: higher-priority HPI > lower-priority directory -> HPI wins.
	fsHPIWins := mountOverlayVFS(t, []hpiMountSpec{
		{Name: "base.hpi", Priority: 10, Compress: false, Files: baseFiles},
		{Name: "patch.hpi", Priority: 40, Compress: true, Files: patchFiles},
	}, []dirMountSpec{
		{Priority: 20, Files: dirFiles},
	})
	got2, err := fsHPIWins.ReadFile("gamedata/test.txt")
	if err != nil || string(got2) != "patch-hpi" {
		t.Fatalf("hpi-wins ReadFile = %q, %v; want patch-hpi", string(got2), err)
	}
	info2, err := fsHPIWins.Stat("gamedata/test.txt")
	if err != nil || info2.Source.ProviderType != "hpi" {
		t.Fatalf("hpi-wins Stat provider = %+v, %v", info2.Source, err)
	}

	// Base-only file remains visible across overlay.
	if b, err := fsHPIWins.ReadFile("only_base.txt"); err != nil || string(b) != "only-base" {
		t.Fatalf("only_base.txt = %q, %v", string(b), err)
	}
}

func TestSyntheticLegacyCatalogCompileAndFreezeBaseline(t *testing.T) {
	fs, _ := mountMinimalLegacyCatalog(t)
	cat1, err := content.CompileWithOptions(fs, content.Options{})
	if err != nil {
		t.Fatalf("CompileWithOptions(1): %v", err)
	}
	cat2, err := content.CompileWithOptions(fs, content.Options{})
	if err != nil {
		t.Fatalf("CompileWithOptions(2): %v", err)
	}
	if cat1.Hash == "" || cat1.Hash != cat2.Hash {
		t.Fatalf("catalog hash mismatch: %q vs %q", cat1.Hash, cat2.Hash)
	}
	if len(cat1.Warnings) != 0 {
		t.Fatalf("unexpected compile warnings: %v", cat1.Warnings)
	}
	if cat1.Units["armcom"] == nil || cat1.Units["armflash"] == nil {
		t.Fatalf("missing units: %v", cat1.Units)
	}
	if cat1.Weapons["laser_base"] == nil || cat1.Features["rock01"] == nil {
		t.Fatalf("missing weapon/feature: weapons=%v features=%v", cat1.Weapons, cat1.Features)
	}
	if len(cat1.Sides) != 1 || cat1.Sides[0].Name != "ARM" {
		t.Fatalf("sides = %+v", cat1.Sides)
	}
	if cat1.Movement["kbot2"] == nil || cat1.Movement["tank2"] == nil {
		t.Fatalf("movement = %v", cat1.Movement)
	}
	if len(cat1.SoundCategoryOrder) != 2 || len(cat1.AliasOrder) != 3 {
		t.Fatalf("sounds=%d aliases=%d", len(cat1.SoundCategoryOrder), len(cat1.AliasOrder))
	}
	if cat1.BuildMenus["armcom"] == nil || len(cat1.DownloadPlacements) != 1 {
		t.Fatalf("buildMenus=%v placements=%v", cat1.BuildMenus, cat1.DownloadPlacements)
	}
	if cat1.AIProfiles["default"] == nil || cat1.Maps["testmap"] == nil {
		t.Fatalf("aiProfiles=%v maps=%v", cat1.AIProfiles, cat1.Maps)
	}

	sources, err := content.CaptureSimulationSources(fs, "testmap")
	if err != nil {
		t.Fatalf("CaptureSimulationSources: %v", err)
	}
	inputs, err := content.FreezeSimulationInputs(sources, content.SimulationInputRequest{
		Catalog:           cat1,
		MapOTA:            "maps/testmap.ota",
		MapTNT:            "maps/testmap.tnt",
		AIProfile:         "default",
		PreparingRuleName: "modern",
		PreparingRuleBase: "modern",
	})
	if err != nil {
		t.Fatalf("FreezeSimulationInputs: %v", err)
	}
	var zeroDigest [32]byte
	if inputs.Digest() == zeroDigest {
		t.Fatal("frozen SimulationInputs digest is zero")
	}
}

func TestSyntheticCOBBinaryLoadAndChecksumBaseline(t *testing.T) {
	raw := buildMinimalCOB("base", "turret")
	prog, err := cob.Load(raw)
	if err != nil {
		t.Fatalf("cob.Load: %v", err)
	}
	wantChecksum := cob.ContentChecksum(raw)
	if prog.SourceChecksum != wantChecksum {
		t.Fatalf("SourceChecksum = %#x, want %#x", prog.SourceChecksum, wantChecksum)
	}
	if len(prog.Pieces) != 2 || prog.Pieces[0] != "base" || prog.Pieces[1] != "turret" {
		t.Fatalf("Pieces = %v", prog.Pieces)
	}
	if _, ok := prog.Scripts["Create"]; !ok {
		t.Fatalf("missing Create script in %v", prog.Scripts)
	}

	fs := mountOverlayVFS(t, nil, []dirMountSpec{{
		Priority: 10,
		Files:    map[string][]byte{"scripts/testunit.cob": raw},
	}})
	fromFS, found, err := cob.LoadFromFS(fs, "testunit")
	if err != nil || !found || fromFS == nil {
		t.Fatalf("cob.LoadFromFS = %v, found=%v, err=%v", fromFS, found, err)
	}
	if fromFS.SourceChecksum != wantChecksum {
		t.Fatalf("LoadFromFS SourceChecksum = %#x, want %#x", fromFS.SourceChecksum, wantChecksum)
	}

	vm := cob.NewVM(fromFS)
	if !vm.StartByName("Create", nil) {
		t.Fatal("StartByName(Create) failed")
	}
	vm.Drain(1)
	if vm.ActiveThreadCount() != 0 {
		t.Fatalf("ActiveThreadCount after Drain = %d, want 0", vm.ActiveThreadCount())
	}
}

func TestSC24LooseFBITDFDropBaseline(t *testing.T) {
	archUnit := []byte("[UNITINFO]\n{\n\tUnitName=SC24UNIT;\n\tName=ArchivedUnit;\n\tObjectName=ARMCOM;\n}\n")
	looseUnit := []byte("[UNITINFO]\n{\n\tUnitName=SC24UNIT;\n\tName=LooseUnit;\n\tObjectName=ARMCOM;\n}\n")
	archWeapon := []byte("[SC24WPN]\n{\n\tID=7;\n\tname=ArchivedWeapon;\n\trange=300;\n}\n")
	looseWeapon := []byte("[SC24WPN]\n{\n\tID=7;\n\tname=LooseWeapon;\n\trange=999;\n}\n")

	fs := mountOverlayVFS(t, []hpiMountSpec{{
		Name:     "base.hpi",
		Priority: 10,
		Files: []vfs.ArchiveFile{
			{Path: "units/sc24unit.fbi", Data: archUnit},
			{Path: "weapons/sc24.tdf", Data: archWeapon},
		},
	}}, []dirMountSpec{{
		Priority: 50,
		Files: map[string][]byte{
			"units/sc24unit.fbi": looseUnit,
			"weapons/sc24.tdf":   looseWeapon,
		},
	}})

	units, err := content.CompileUnits(fs)
	if err != nil {
		t.Fatalf("CompileUnits: %v", err)
	}
	if len(units) != 0 {
		t.Fatalf("loose-winning unit should be dropped under SC24, got %d units: %v", len(units), units)
	}
	weapons, dups, err := content.CompileWeaponsWithDuplicates(fs, content.RetailLimits())
	if err != nil {
		t.Fatalf("CompileWeaponsWithDuplicates: %v", err)
	}
	if len(weapons) != 0 || len(dups) != 0 {
		t.Fatalf("loose-winning weapon should be skipped under SC24, got weapons=%v dups=%v", weapons, dups)
	}

	// Confirm archived-only compile admits both cleanly.
	fsArchOnly := mountOverlayVFS(t, []hpiMountSpec{{
		Name:     "base.hpi",
		Priority: 10,
		Files: []vfs.ArchiveFile{
			{Path: "units/sc24unit.fbi", Data: archUnit},
			{Path: "weapons/sc24.tdf", Data: archWeapon},
		},
	}}, nil)
	unitsArch, err := content.CompileUnits(fsArchOnly)
	if err != nil || unitsArch["sc24unit"] == nil || unitsArch["sc24unit"].Name != "ArchivedUnit" {
		t.Fatalf("archived CompileUnits = %v, %v", unitsArch, err)
	}
	wpnsArch, _, err := content.CompileWeaponsWithDuplicates(fsArchOnly, content.RetailLimits())
	if err != nil || wpnsArch["sc24wpn"] == nil || wpnsArch["sc24wpn"].Name != "ArchivedWeapon" {
		t.Fatalf("archived CompileWeapons = %v, %v", wpnsArch, err)
	}
}

func TestSettingsSidecarModLibraryBaseline(t *testing.T) {
	tmp := t.TempDir()
	settingsPath := filepath.Join(tmp, "settings.json")
	settingsBytes := buildSettingsJSON(t, settings.ModernAI{
		All: settings.AIParams{"h": "250"},
		Difficulty: map[string]settings.AIParams{
			"medium": {"e_ratio": "1.1"},
		},
		Players: map[string]settings.AIParams{
			"1": {"w_metal": "80"},
		},
	})
	if err := os.WriteFile(settingsPath, settingsBytes, 0o644); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	loadedSettings, err := settings.LoadFrom(settingsPath)
	if err != nil {
		t.Fatalf("settings.LoadFrom: %v", err)
	}
	if loadedSettings.ModernAI.All["h"] != "250" || loadedSettings.ModernAI.Difficulty["medium"]["e_ratio"] != "1.1" {
		t.Fatalf("loaded ModernAI = %+v", loadedSettings.ModernAI)
	}

	overrides := session.AIOverrides{
		All:        "h=250",
		Difficulty: [3]string{"", "h=300,e_ratio=1.1", ""},
		Players:    [session.SkirmishMaxPlayers]string{0: "w_metal=80"},
	}
	resolved, err := overrides.For(0, ai.DifficultyMedium)
	if err != nil {
		t.Fatalf("AIOverrides.For: %v", err)
	}
	if !strings.Contains(resolved, "h=300") || !strings.Contains(resolved, "w_metal=80") || !strings.Contains(resolved, "e_ratio=1.1") {
		t.Fatalf("resolved AIOverrides = %q", resolved)
	}

	aiRec := session.AIControllers{
		Seed:      42,
		Overrides: []session.AIPlayerOverrides{{Player: 0, Params: resolved}},
		Modern:    []uint8{0},
	}
	rawAI, err := json.Marshal(aiRec)
	if err != nil {
		t.Fatalf("marshal AIControllers: %v", err)
	}
	bankPath := filepath.Join(tmp, "slot1.sav")
	if err := save.WriteSidecar(bankPath, save.Sidecar{
		Profile:  "test",
		Rules:    "modern",
		Gameplay: "modern",
		Catalog:  "abc123",
		AI:       rawAI,
	}); err != nil {
		t.Fatalf("save.WriteSidecar: %v", err)
	}
	readBack, ok, err := save.ReadSidecar(bankPath)
	if err != nil || !ok {
		t.Fatalf("save.ReadSidecar = ok:%v err:%v", ok, err)
	}
	decodedAI, err := session.SidecarAIControllers(readBack.AI)
	if err != nil || decodedAI.Seed != 42 || len(decodedAI.Overrides) != 1 || decodedAI.Overrides[0].Params != resolved {
		t.Fatalf("SidecarAIControllers = %+v, %v", decodedAI, err)
	}

	metaBytes := buildModMetadataJSON(t, "synthetic-lua-mod", "Synthetic Lua Mod", "0.1.0", 1, []string{"gamedata/moveinfo.tdf"})
	meta, err := modlibrary.ParseMetadata(metaBytes)
	if err != nil {
		t.Fatalf("modlibrary.ParseMetadata: %v", err)
	}
	if meta.ID != "synthetic-lua-mod" || meta.Version != "0.1.0" || len(meta.Requires) != 1 {
		t.Fatalf("parsed metadata = %+v", meta)
	}

	sum := sha256.Sum256(metaBytes)
	receiptBytes := buildInstallReceiptJSON(t, hex.EncodeToString(sum[:]), int64(len(metaBytes)), "local:synthetic.zip")
	var receipt modlibrary.Receipt
	if err := json.Unmarshal(receiptBytes, &receipt); err != nil {
		t.Fatalf("unmarshal install.json: %v", err)
	}
	if receipt.SHA256 == "" || receipt.Size != int64(len(metaBytes)) {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func TestLuaFixtureBuildersSelfCheck(t *testing.T) {
	unitLua := buildLuaUnit(luaUnitSpec{
		UnitName:        "ARMFLASH",
		Name:            "Flash",
		Description:     "Fast Assault Tank",
		Side:            "ARM",
		ObjectName:      "ARMFLASH",
		MovementClass:   "TANK2",
		SoundCategory:   "ARM_TANK",
		Weapon1:         "LASER_BASE",
		Corpse:          "ROCK01",
		AIWeight:        "weight ARMFLASH 1.0",
		MaxDamage:       500,
		FootprintX:      2,
		FootprintZ:      2,
		BuildCostMetal:  100,
		BuildCostEnergy: 900,
		WorkerTime:      10,
		SightDistance:   250,
		Builder:         false,
		CanMove:         true,
		CanAttack:       true,
		Downloadable:    true,
		CanBuild:        []string{"ARMPW"},
		ExtraFields:     map[string]string{"frenchname": `"Eclair"`},
	})
	if !strings.Contains(unitLua, `unitname = "ARMFLASH"`) || !strings.Contains(unitLua, `canbuild = { "ARMPW" }`) {
		t.Fatalf("unexpected unit lua:\n%s", unitLua)
	}

	weaponsLua := buildLuaWeaponsFile(luaWeaponSpec{
		Key:             "LASER_BASE",
		HasID:           true,
		ID:              1,
		Name:            "Base Laser",
		Range:           300,
		WeaponVelocity:  400,
		ReloadTime:      1.0,
		SoundStart:      "lasrfir1",
		SoundHit:        "lasrhit2",
		SoundWater:      "splshbig",
		Model:           "laserproj",
		DamageDefault:   50,
		DamageOverrides: map[string]int{"ARMCOM": 25},
		Flags:           map[string]bool{"lineofsight": true, "turret": true},
		ExtraFields:     map[string]string{"color": "232"},
	})
	if !strings.Contains(weaponsLua, "LASER_BASE = {") || !strings.Contains(weaponsLua, `["ARMCOM"] = 25`) {
		t.Fatalf("unexpected weapons lua:\n%s", weaponsLua)
	}

	featuresLua := buildLuaFeaturesFile(luaFeatureSpec{
		Key:              "ROCK01",
		Description:      "Rock",
		Object:           "ROCK01",
		FeatureDead:      "ROCK02",
		FeatureReclamate: "SMUDGE01",
		FeatureBurnt:     "ROCK01_BURNT",
		FootprintX:       2,
		FootprintZ:       2,
		Height:           10,
		Metal:            25,
		Energy:           5,
		Damage:           100,
		Flamable:         false,
		Blocking:         true,
		Reclaimable:      true,
		NoDrawUnderGray:  true,
		ExtraFields:      map[string]string{"world": `"all"`},
	})
	if !strings.Contains(featuresLua, `["ROCK01"] = {`) || !strings.Contains(featuresLua, "nodrawundergray = 1") {
		t.Fatalf("unexpected features lua:\n%s", featuresLua)
	}

	sideLua := buildLuaSideData(480, []luaSideSpec{{
		Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT", EnergyColor: 208, MetalColor: 225,
	}}, map[string][]string{"ARMCOM": {"ARMFLASH"}})
	if !strings.Contains(sideLua, "baseheight = 480") || !strings.Contains(sideLua, "reload3 =") {
		t.Fatalf("unexpected sidedata lua:\n%s", sideLua)
	}

	intPtr := func(v int) *int { return &v }
	moveLua := buildLuaMoveInfo([]luaMoveClassSpec{{
		Name:          "TANK2",
		FootprintX:    2,
		FootprintZ:    2,
		MaxWaterDepth: intPtr(10),
		MinWaterDepth: intPtr(-5),
		MaxSlope:      intPtr(20),
		BadSlope:      intPtr(10),
		MaxWaterSlope: intPtr(12),
		BadWaterSlope: intPtr(6),
	}})
	if !strings.Contains(moveLua, `name = "TANK2"`) || !strings.Contains(moveLua, "maxwaterslope = 12") {
		t.Fatalf("unexpected moveinfo lua:\n%s", moveLua)
	}

	soundLua := buildLuaSound([]luaSoundCatSpec{{Name: "ARM_COM", Events: map[string]string{"select1": "armcomsel"}}})
	allSoundLua := buildLuaAllSound([]luaSoundAliasSpec{{Alias: "armcomsel", Sound: "armcomsel"}})
	dlLua := buildLuaDownload([]luaDownloadMenuSpec{{Builder: "ARMCOM", Menu: 2, Button: 0, Product: "ARMFLASH"}})
	aiLua := buildLuaAIProfile(map[string]luaAIPlanSpec{
		"any": {
			Weights: []luaAIWeightDirective{{Type: "ARMFLASH", Factor: 1.5}},
			Limits:  map[string]int{"ARMFLASH": 5},
		},
	})
	modernAILua := buildLuaModernAI(map[string]luaModernPersonaSpec{
		"medium": {ThinkEvery: 30, Reaction: 15, APM: 60, Burst: 8, Attention: 2, Skill: 55, Ambition: 80, IncomePct: 100},
	}, map[string]map[string]int{
		"ARMFLASH": {"weight_pct": 120},
	})

	for name, src := range map[string]string{
		"sound.lua":     soundLua,
		"allsound.lua":  allSoundLua,
		"download.lua":  dlLua,
		"ai.lua":        aiLua,
		"modern_ai.lua": modernAILua,
	} {
		if strings.TrimSpace(src) == "" {
			t.Fatalf("%s builder returned empty output", name)
		}
	}
}

func TestE2ESuiteInventoryManifest(t *testing.T) {
	inv := expectedFeatureInventory()
	if len(inv) != 21 {
		t.Fatalf("feature inventory count = %d, want 21", len(inv))
	}
	seen := make(map[int]bool, len(inv))
	for _, entry := range inv {
		if entry.ID < 1 || entry.ID > 21 {
			t.Fatalf("invalid feature ID: %+v", entry)
		}
		if seen[entry.ID] {
			t.Fatalf("duplicate feature ID %d", entry.ID)
		}
		seen[entry.ID] = true
		if entry.Name == "" || entry.Requirement == "" {
			t.Fatalf("incomplete feature entry: %+v", entry)
		}
		if entry.Tier1Target < 5 || entry.Tier2Target < 5 || !entry.Tier3Covered || !entry.Tier4Covered {
			t.Fatalf("feature %d does not meet minimum tier coverage targets: %+v", entry.ID, entry)
		}
	}
	for id := 1; id <= 21; id++ {
		if !seen[id] {
			t.Fatalf("missing feature ID %d from inventory", id)
		}
	}

	suiteFiles := []struct {
		rel      string
		minTRuns int
	}{
		{"t1_t2_luadata_test.go", 40},
		{"t1_t2_cob_bos_test.go", 30},
		{"t1_t2_catalog_test.go", 90},
		{"t1_t2_modern_ai_test.go", 20},
		{"t1_t2_convert_reload_docs_test.go", 30},
		{"t3_pairwise_test.go", 25},
		{"t4_scenarios_test.go", 11},
		{"retail_e2e_test.go", 0},
		{filepath.Join("..", "..", "cmd", "nanolathe", "e2e_luabos_test.go"), 0},
	}
	totalRuns := 0
	for _, sf := range suiteFiles {
		raw, err := os.ReadFile(sf.rel)
		if err != nil {
			t.Fatalf("missing E2E suite file %s: %v", sf.rel, err)
		}
		count := strings.Count(string(raw), "t.Run(")
		if count < sf.minTRuns {
			t.Fatalf("%s has %d subtests, want >= %d", sf.rel, count, sf.minTRuns)
		}
		totalRuns += count
	}
	if totalRuns < 246 {
		t.Fatalf("total Tier 1-4 subtests = %d, want >= 246", totalRuns)
	}
}
