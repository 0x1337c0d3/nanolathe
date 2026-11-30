package formats

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestCampaignAndUseOnlyLuaRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "camps", "useonly"), 0o755); err != nil {
		t.Fatal(err)
	}

	rawCamp := []byte("[HEADER]\n{\ncampaignside=ARM;\n}\n[MISSION0]\n{\nmissionfile=AC01.ota;\nmissionname=1: A Hero Returns;\nGermanmissionname=1: Ein Held kehrt zur\xfcck;\n}\n[MISSION2]\n{\nmissionfile=AC03.ota;\nmissionname=Gap Mission;\n}\n")
	origDoc, err := ParseTDF(rawCamp)
	if err != nil {
		t.Fatal(err)
	}
	campLua := FormatCampaignLua(origDoc)
	if err := os.WriteFile(filepath.Join(dir, "camps", "Arm Campaign.lua"), campLua, 0o644); err != nil {
		t.Fatal(err)
	}

	useTwo, err := FormatUseOnlyLua([]byte("[ARMCOM]{}\n[ARMPW]{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	useEmpty, err := FormatUseOnlyLua([]byte("// comment only\n"))
	if err != nil {
		t.Fatal(err)
	}
	useNil, err := FormatUseOnlyLua(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "camps", "useonly", "two.lua"), useTwo, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "camps", "useonly", "empty.lua"), useEmpty, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "camps", "useonly", "zero.lua"), useNil, 0o644); err != nil {
		t.Fatal(err)
	}

	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(dir, 100); err != nil {
		t.Fatal(err)
	}

	// Querying via legacy .tdf path resolves .lua cleanly.
	doc, info, err := LoadCampaignFile(fs, "camps/Arm Campaign.tdf")
	if err != nil {
		t.Fatalf("LoadCampaignFile: %v", err)
	}
	if !SameCampaignPath(info.Path, "camps/Arm Campaign.tdf") {
		t.Fatalf("SameCampaignPath(%q, camps/Arm Campaign.tdf) = false", info.Path)
	}
	hdr := doc.Root.Section("HEADER")
	if hdr == nil {
		t.Fatal("missing HEADER section")
	}
	if side, _ := hdr.StringValue("campaignside", ""); side != "ARM" {
		t.Fatalf("campaignside = %q, want ARM", side)
	}
	m0 := doc.Root.Section("MISSION0")
	if m0 == nil {
		t.Fatal("missing MISSION0")
	}
	if de, _ := m0.LanguageString("german", "missionname", ""); de != "1: Ein Held kehrt zur\xfcck" {
		t.Fatalf("german missionname = %q", de)
	}
	if doc.Root.Section("MISSION1") != nil || doc.Root.Section("MISSION2") == nil {
		t.Fatal("gap MISSION2 not preserved")
	}

	names, present, err := LoadUseOnlyFile(fs, "camps/useonly/two.tdf")
	if err != nil || !present || !slices.Equal(names, []string{"ARMCOM", "ARMPW"}) {
		t.Fatalf("two.tdf = (%v, %v, %v)", names, present, err)
	}
	names, present, err = LoadUseOnlyFile(fs, "camps/useonly/empty.tdf")
	if err != nil || !present || len(names) != 0 {
		t.Fatalf("empty.tdf = (%v, %v, %v), want ([], true, nil)", names, present, err)
	}
	names, present, err = LoadUseOnlyFile(fs, "camps/useonly/zero.tdf")
	if err != nil || present || len(names) != 0 {
		t.Fatalf("zero.tdf = (%v, %v, %v), want ([], false, nil)", names, present, err)
	}
}
