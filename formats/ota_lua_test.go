package formats

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestOTALuaRoundTripAndPrecedence(t *testing.T) {
	rawOTA := []byte(`[GlobalHeader]
{
	missionname=1: A Hero Returns;
	missiondescription=7 X 4  Fight to control a winding pass.;
	Germanmissiondescription=7 X 4  Kampf um den Pass.;
	planet=Green planet;
	tidalstrength=15.5;
	gravity=112;
	timemul=-1;
	nosealeveltrigger=0;
	nosealeveltrigger=1;
	MoveUnitToRadius=ANYTYPE, 992, 656, 64;
	AllUnitsKilled=1;
	useonlyunits=AC01.tdf;
	[Schema 0]
	{
		Type=Network 1;
		aiprofile=DEFAULT;
		SurfaceMetal=3;
		HumanMetal=1000;
		ComputerMetal=1000;
		HumanEnergy=1000;
		ComputerEnergy=1000;
		MeteorWeapon=METEOR;
		MeteorDensity=0.5;
		[units]
		{
			[unit0]
			{
				Unitname=ARMCOM;
				XPos=1099;
				YPos=85;
				ZPos=2402;
				Player=1;
				HealthPercentage=100;
				Angle=90;
				InitialMission=p 1000 2000;
			}
		}
		[specials]
		{
			[special0]
			{
				specialwhat=StartPos1;
				XPos=560;
				ZPos=240;
			}
		}
		[features]
		{
			[feature0]
			{
				Featurename=Tree1;
				XPos=12;
				ZPos=34;
			}
		}
	}
	[Schema 2]
	{
		Type=Hard;
	}
}
`)

	wantOTA, err := LoadOTA(rawOTA)
	if err != nil {
		t.Fatalf("LoadOTA: %v", err)
	}
	luaBytes := FormatOTALua(wantOTA.Document)

	root := t.TempDir()
	mapsDir := filepath.Join(root, "maps")
	if err := os.MkdirAll(mapsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mapsDir, "The Pass.lua"), luaBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mapsDir, "The Pass.ota"), []byte("[GlobalHeader]{missionname=Shadowed;}"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := vfs.New()
	if err := fs.MountGameDirectory(root); err != nil {
		t.Fatal(err)
	}
	defer fs.Close()

	gotOTA, err := LoadOTAFile(fs, "maps/The Pass.ota")
	if err != nil {
		t.Fatalf("LoadOTAFile: %v", err)
	}
	if gotOTA.MissionName != wantOTA.MissionName || gotOTA.MissionDescription != wantOTA.MissionDescription || !gotOTA.HasNetworkSchema() {
		t.Fatalf("decoded Lua OTA mismatch: %+v vs %+v", gotOTA, wantOTA)
	}
	if got, _ := gotOTA.Global.LanguageString("German", "missiondescription", ""); got != "7 X 4  Kampf um den Pass." {
		t.Fatalf("German missiondescription = %q", got)
	}
	if got := gotOTA.Global.IntValue("nosealeveltrigger", 0); got != 1 {
		t.Fatalf("duplicate nosealeveltrigger = %d, want 1", got)
	}
	if got := gotOTA.Global.FloatValue("tidalstrength", 0); got != 15.5 {
		t.Fatalf("tidalstrength = %v, want 15.5", got)
	}
	if got := gotOTA.Global.IntValue("timemul", 0); got != -1 {
		t.Fatalf("timemul = %d, want -1", got)
	}
	// Contiguous schema projection stops at gap (only Schema 0), while Schema 2 stays on Global.
	if len(gotOTA.Schemas) != 1 || gotOTA.Global.Section("Schema 2") == nil {
		t.Fatalf("schemas = %d, Schema 2 = %v", len(gotOTA.Schemas), gotOTA.Global.Section("Schema 2"))
	}
	uSec := gotOTA.Schemas[0].Section.Section("units")
	if uSec == nil || len(uSec.Sections()) != 1 || uSec.Sections()[0].IntValue("XPos", 0) != 1099 {
		t.Fatalf("unit0 round-trip mismatch: %#v", uSec)
	}

	if !SameOTAPath("maps\\The Pass.OTA", "maps/the pass.lua") {
		t.Fatalf("SameOTAPath returned false for matching map paths")
	}

	// Higher-precedence mod .ota overrides base .lua.
	modRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(modRoot, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modRoot, "maps", "The Pass.ota"), []byte("[GlobalHeader]{missionname=ModOverride;[Schema 0]{Type=Network 2;}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs2 := vfs.New()
	if err := fs2.MountGameDirectories([]string{root, modRoot}); err != nil {
		t.Fatal(err)
	}
	defer fs2.Close()

	modOTA, err := LoadOTAFile(fs2, "maps/The Pass.ota")
	if err != nil {
		t.Fatalf("LoadOTAFile mod override: %v", err)
	}
	if modOTA.MissionName != "ModOverride" {
		t.Fatalf("expected ModOverride, got %q", modOTA.MissionName)
	}
}

func TestOTALuaMissingGlobalHeader(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	noHeaderBytes := FormatOTALua(&Document{Root: &Section{}})
	if err := os.WriteFile(filepath.Join(root, "maps", "corrupt.lua"), noHeaderBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	fs := vfs.New()
	if err := fs.MountGameDirectory(root); err != nil {
		t.Fatal(err)
	}
	defer fs.Close()

	_, err := LoadOTAFile(fs, "maps/corrupt.ota")
	if !errors.Is(err, ErrMissingOTAHeader) {
		t.Fatalf("expected ErrMissingOTAHeader, got %v", err)
	}
}
