package units

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestWorldCreateWithBOSScriptDirectAndCatalog(t *testing.T) {
	dir := t.TempDir()
	scriptsDir := filepath.Join(dir, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bosSrc := `
#include "exptype.h"
piece base, gun;
Create()
{
	hide gun;
	set INBUILDSTANCE to 1;
}
`
	if err := os.WriteFile(filepath.Join(scriptsDir, "bosunit.bos"), []byte(bosSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(dir, 100); err != nil {
		t.Fatal(err)
	}

	// Case 1: World.Create loads .bos directly via w.cobFS when def.Script == nil.
	defNoScript := &content.UnitDef{
		DefinitionHeader: content.DefinitionHeader{CanonicalKey: "bosunit"},
		UnitName:         "BOSUNIT",
		MaxDamage:        100,
		FootprintX:       2,
		FootprintZ:       2,
	}
	cat1 := &content.Catalog{
		Units: map[string]*content.UnitDef{"bosunit": defNoScript},
	}
	w1 := NewSliced(4, cat1)
	w1.SetCOBSource(fs, cob.NewCachedLoader())
	h1, err := w1.Create(defNoScript, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("World.Create with .bos in cobFS: %v", err)
	}
	u1 := w1.Unit(h1)
	if u1 == nil || u1.GetScript() == nil {
		t.Fatal("unit created without attached VM")
	}
	if len(u1.RenderPieceFlags) < 2 || u1.RenderPieceFlags[1]&0x01 != 0 {
		t.Fatalf("expected Create() hide gun to clear draw bit, flags=%v", u1.RenderPieceFlags)
	}
	if !u1.InBuildStance {
		t.Fatal("expected Create() set INBUILDSTANCE to 1")
	}

	// Case 2: Pre-compiled Catalog Script with .bos provenance.
	prog, prov, _, found, err := content.LoadUnitScript(fs, "BOSUNIT")
	if err != nil || !found || prog == nil {
		t.Fatalf("LoadUnitScript: found=%v err=%v", found, err)
	}
	defWithScript := &content.UnitDef{
		DefinitionHeader: content.DefinitionHeader{CanonicalKey: "bosunit"},
		UnitName:         "BOSUNIT",
		MaxDamage:        100,
		FootprintX:       2,
		FootprintZ:       2,
		Script:           prog,
		ScriptProvenance: prov,
	}
	cat2 := &content.Catalog{
		Units: map[string]*content.UnitDef{"bosunit": defWithScript},
	}
	w2 := NewSliced(4, cat2)
	h2, err := w2.Create(defWithScript, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("World.Create with catalog-compiled .bos: %v", err)
	}
	u2 := w2.Unit(h2)
	if u2 == nil || u2.GetScript() == nil || !u2.InBuildStance {
		t.Fatal("catalog-compiled .bos did not run Create() properly")
	}

	// Case 3: Missing script reports missingCOBError with logical path.
	missingDef := &content.UnitDef{
		DefinitionHeader: content.DefinitionHeader{CanonicalKey: "nosuch"},
		UnitName:         "NOSUCH",
		MaxDamage:        100,
		FootprintX:       1,
		FootprintZ:       1,
	}
	w3 := NewSliced(4, &content.Catalog{Units: map[string]*content.UnitDef{"nosuch": missingDef}})
	w3.SetCOBSource(fs, cob.NewCachedLoader())
	if _, err := w3.Create(missingDef, 0, 0, 0, 0); err == nil || !strings.Contains(err.Error(), "scripts/nosuch.cob") {
		t.Fatalf("expected missing script diagnostic, got %v", err)
	}
}
