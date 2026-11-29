package content

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func mountArchiveFromFiles(t *testing.T, fs *vfs.FS, name string, prio int, files []vfs.ArchiveFile) {
	t.Helper()
	var buf bytes.Buffer
	if err := vfs.WriteArchive(&buf, files, vfs.ArchiveWriteOptions{}); err != nil {
		t.Fatalf("WriteArchive %s: %v", name, err)
	}
	if _, err := fs.MountArchiveReader(name, bytes.NewReader(buf.Bytes()), int64(buf.Len()), prio, vfs.ArchiveOptions{}); err != nil {
		t.Fatalf("MountArchiveReader %s: %v", name, err)
	}
}

func mountDirFromFiles(t *testing.T, fs *vfs.FS, prio int, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := fs.MountDirectory(dir, prio); err != nil {
		t.Fatalf("MountDirectory: %v", err)
	}
	return dir
}

func TestResolveUnitScriptHPIGuardAndDirectoryPrecedence(t *testing.T) {
	cobBytes := contentTestCOB([]uint32{0x10021001, 42, 0x10065000})
	goodBOS := "piece base;\nCreate()\n{\n\treturn (7);\n}\n"
	brokenBOS := "piece base;\nCreate()\n{\n\tturn missing_piece to y-axis <90> speed <50>;\n}\n"

	t.Run("hpi same mount prefers cob over sibling bos (ARMFLASH guard)", func(t *testing.T) {
		fs := vfs.New()
		defer fs.Close()
		mountArchiveFromFiles(t, fs, "base.hpi", 100, []vfs.ArchiveFile{
			{Path: "scripts/armflash.cob", Data: cobBytes},
			{Path: "scripts/armflash.bos", Data: []byte(brokenBOS)},
		})
		res := ResolveUnitScript(fs, "ARMFLASH")
		if !res.Found || res.IsBOS || res.LogicalPath != "scripts/armflash.cob" {
			t.Fatalf("ResolveUnitScript = %+v, want .cob", res)
		}
		prog, prov, deps, found, err := LoadUnitScript(fs, "ARMFLASH")
		if err != nil || !found || prog == nil {
			t.Fatalf("LoadUnitScript failed: found=%v err=%v", found, err)
		}
		if prov.LogicalPath != "scripts/armflash.cob" || !slices.Equal(deps, []string{"scripts/armflash.cob"}) {
			t.Fatalf("prov=%+v deps=%v", prov, deps)
		}
	})

	t.Run("directory same mount prefers bos over cob", func(t *testing.T) {
		fs := vfs.New()
		defer fs.Close()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "armpw.cob"), cobBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "armpw.bos"), []byte(goodBOS), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := fs.MountDirectory(dir, 100); err != nil {
			t.Fatal(err)
		}
		res := ResolveUnitScript(fs, "ARMPW")
		if !res.Found || !res.IsBOS || res.LogicalPath != "scripts/armpw.bos" {
			t.Fatalf("ResolveUnitScript = %+v, want .bos", res)
		}
		prog, _, _, found, err := LoadUnitScript(fs, "ARMPW")
		if err != nil || !found || prog == nil {
			t.Fatalf("LoadUnitScript failed: found=%v err=%v", found, err)
		}
		var ret int32
		b := cob.NewCallbackBridge(cob.NewVM(prog))
		b.Deferred("Create", nil, func(cr cob.CallbackReturn) { ret = cr.Value })
		b.Drain(0)
		if ret != 7 {
			t.Fatalf("compiled .bos Create returned %d, want 7", ret)
		}
	})

	t.Run("higher priority mount always wins regardless of format", func(t *testing.T) {
		fs := vfs.New()
		defer fs.Close()
		mountArchiveFromFiles(t, fs, "base.hpi", 100, []vfs.ArchiveFile{
			{Path: "scripts/unit1.cob", Data: cobBytes},
		})
		mountDirFromFiles(t, fs, 200, map[string]string{
			"scripts/unit1.bos": goodBOS,
		})
		res := ResolveUnitScript(fs, "unit1")
		if !res.Found || !res.IsBOS || res.LogicalPath != "scripts/unit1.bos" {
			t.Fatalf("high dir bos vs low hpi cob = %+v, want .bos", res)
		}

		fs2 := vfs.New()
		defer fs2.Close()
		mountDirFromFiles(t, fs2, 100, map[string]string{
			"scripts/unit1.bos": goodBOS,
		})
		mountArchiveFromFiles(t, fs2, "override.ufo", 200, []vfs.ArchiveFile{
			{Path: "scripts/unit1.cob", Data: cobBytes},
		})
		res2 := ResolveUnitScript(fs2, "unit1")
		if !res2.Found || res2.IsBOS || res2.LogicalPath != "scripts/unit1.cob" {
			t.Fatalf("high hpi cob vs low dir bos = %+v, want .cob", res2)
		}
	})

	t.Run("equal priority later mount wins by MountOrder", func(t *testing.T) {
		fs := vfs.New()
		defer fs.Close()
		mountArchiveFromFiles(t, fs, "base.hpi", 100, []vfs.ArchiveFile{
			{Path: "scripts/unit1.cob", Data: cobBytes},
		})
		mountDirFromFiles(t, fs, 100, map[string]string{
			"scripts/unit1.bos": goodBOS,
		})
		res := ResolveUnitScript(fs, "unit1")
		if !res.Found || !res.IsBOS || res.LogicalPath != "scripts/unit1.bos" {
			t.Fatalf("equal-priority later dir mount = %+v, want .bos", res)
		}
	})

	t.Run("broken bos override retains provenance and structured warning", func(t *testing.T) {
		fs := vfs.New()
		defer fs.Close()
		mountArchiveFromFiles(t, fs, "base.hpi", 100, []vfs.ArchiveFile{
			{Path: "scripts/unit1.cob", Data: cobBytes},
		})
		mountDirFromFiles(t, fs, 200, map[string]string{
			"scripts/unit1.bos": brokenBOS,
		})
		u := unitScript("UNIT1")
		warnings := fillUnitRecordScripts(fs, []*UnitDef{u})
		if u.Script != nil || u.ScriptProvenance.LogicalPath != "scripts/unit1.bos" {
			t.Fatalf("broken bos unit = %+v", u)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "scripts/unit1.bos") || !strings.Contains(warnings[0], "line 4:") {
			t.Fatalf("warnings = %v", warnings)
		}
	})
}

func TestFreezeSimulationInputsCapturesAndInvalidatesBOSIncludes(t *testing.T) {
	f := newFrozenFixture(t)
	// Add a .bos file (plus #included header) alongside scripts/testunit.cob in the directory mount.
	// In a "directory" mount, .bos overrides sibling .cob.
	f.write(t, "scripts/headers/my_macros.h", []byte("#define RET_VAL 11\n"))
	f.write(t, "scripts/testunit.bos", []byte("#include \"my_macros.h\"\npiece base;\nCreate()\n{\n\treturn (RET_VAL);\n}\n"))
	f.fs = mountFrozenFixture(t, f.root)

	cat := f.catalog(t)
	// Compile scripts into cat using live fs (like Compile does).
	if warns := fillUnitRecordScripts(f.fs, cat.unitRecords); len(warns) != 0 {
		t.Fatalf("fillUnitRecordScripts warnings: %v", warns)
	}
	testDef := cat.unitRecords[1]
	if testDef.Script == nil || testDef.ScriptProvenance.LogicalPath != "scripts/testunit.bos" {
		t.Fatalf("unexpected testDef script provenance: %+v", testDef.ScriptProvenance)
	}

	inputs := f.freeze(t, SimulationInputRequest{Catalog: cat})
	// Check Provenance includes BOTH scripts/testunit.bos and scripts/headers/my_macros.h.
	var foundProv *SimulationInputProvenance
	for _, p := range inputs.Provenance() {
		if p.Family == SimulationFamilyCOB && p.Key == "unit/testunit" {
			cp := p
			foundProv = &cp
			break
		}
	}
	if foundProv == nil {
		t.Fatal("missing COB provenance for unit/testunit")
	}
	var paths []string
	for _, sf := range foundProv.Files {
		paths = append(paths, sf.LogicalPath)
	}
	if !slices.Contains(paths, "scripts/testunit.bos") || !slices.Contains(paths, "scripts/headers/my_macros.h") {
		t.Fatalf("provenance files = %v, want both .bos and #include header", paths)
	}

	// Edit the included header AFTER freezing: sealed inputs must remain unaffected.
	f.write(t, "scripts/headers/my_macros.h", []byte("#define RET_VAL 99\n"))
	headerBytes, err := inputs.Filesystem().ReadFileLimit("scripts/headers/my_macros.h", 1<<20)
	if err != nil || !strings.Contains(string(headerBytes), "11") {
		t.Fatalf("sealed view leaked edited header: bytes=%q err=%v", headerBytes, err)
	}

	// A new capture with the stale pre-edit Catalog must reject with ErrSimulationInputNotCaptured.
	sources2, err := CaptureSimulationSources(f.fs, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FreezeSimulationInputs(sources2, SimulationInputRequest{Catalog: cat}); !errors.Is(err, ErrSimulationInputNotCaptured) {
		t.Fatalf("expected ErrSimulationInputNotCaptured after header edit, got %v", err)
	}
}

func TestFreezeSimulationInputsBrokenBOSDoesNotFallbackToShadowedCOB(t *testing.T) {
	f := newFrozenFixture(t)
	// Directory mount already has scripts/testunit.cob; write a broken scripts/testunit.bos alongside it.
	// In a directory mount, .bos shadows .cob, so testunit must be left without a script and
	// freezeScripts must NOT attach the shadowed .cob digest as SimulationInputFallback.
	f.write(t, "scripts/testunit.bos", []byte("piece base;\nCreate()\n{\n\tturn missing_piece to y-axis <90> speed <50>;\n}\n"))
	f.fs = mountFrozenFixture(t, f.root)

	cat := f.catalog(t)
	warns := fillUnitRecordScripts(f.fs, cat.unitRecords)
	if len(warns) != 1 || !strings.Contains(warns[0], "scripts/testunit.bos") {
		t.Fatalf("expected warning for broken scripts/testunit.bos, got %v", warns)
	}
	testDef := cat.unitRecords[1]
	if testDef.Script != nil || testDef.ScriptProvenance.LogicalPath != "scripts/testunit.bos" {
		t.Fatalf("unexpected testDef after broken bos: script=%v prov=%+v", testDef.Script, testDef.ScriptProvenance)
	}

	inputs := f.freeze(t, SimulationInputRequest{Catalog: cat})
	entry, ok := manifestEntry(inputs, SimulationFamilyCOB, "unit/testunit")
	if !ok {
		t.Fatal("missing manifest entry for unit/testunit")
	}
	if entry.Presence != SimulationInputAbsent {
		t.Fatalf("broken .bos unit presence = %v, want SimulationInputAbsent (must not fall back to shadowed .cob)", entry.Presence)
	}
	var foundProv *SimulationInputProvenance
	for _, p := range inputs.Provenance() {
		if p.Family == SimulationFamilyCOB && p.Key == "unit/testunit" {
			cp := p
			foundProv = &cp
			break
		}
	}
	if foundProv == nil || len(foundProv.Files) != 1 || foundProv.Files[0].LogicalPath != "scripts/testunit.bos" {
		t.Fatalf("unexpected provenance for broken bos: %+v", foundProv)
	}
}
