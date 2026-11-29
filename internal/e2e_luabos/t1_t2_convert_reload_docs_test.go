//go:build e2e_luabos

package e2e_luabos_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func buildMultiGroupLegacyRoot(t *testing.T) string {
	t.Helper()
	files := buildMinimalLegacyCatalogMap(t)
	files["weapons/extra.tdf"] = []byte(`[PLASMA_EXTRA]
{
	ID=2;
	name=Extra Plasma;
	range=450;
	weaponvelocity=300;
	reloadtime=2.0;
	[DAMAGE]
	{
		default=120;
	}
}
`)
	files["features/corpses/wrecks.tdf"] = []byte(`[ARMCOM_DEAD]
{
	Description=Commander Wreck;
	FootprintX=2;
	FootprintZ=2;
	Height=8;
	Object=ROCK01;
	Metal=500;
	Reclaimable=1;
	Blocking=1;
}
`)
	files["scripts/headers/shared_helper.h"] = []byte("#define SHARED_HELPER_RET 0\n")
	files["units/armscout.fbi"] = []byte(`[UNITINFO]
{
	UnitName=ARMSCOUT;
	Name=Scout;
	Description=Scout Unit;
	Side=ARM;
	ObjectName=ARMFLASH;
	MaxDamage=120;
	FootprintX=2;
	FootprintZ=2;
	BuildCostMetal=40;
	BuildCostEnergy=200;
	CanMove=1;
	MovementClass=TANK2;
	SoundCategory=ARM_TANK;
	Weapon1=LASER_BASE;
	SightDistance=300;
}
`)
	files["scripts/armscout.bos"] = []byte("#include \"headers/shared_helper.h\"\npiece base, turret;\nCreate() { return (SHARED_HELPER_RET); }\n")
	root := t.TempDir()
	writeHPIFile(t, filepath.Join(root, "base.hpi"), archiveFilesFromMap(files), false)
	return root
}

func TestConvertCLIF19_Tier1(t *testing.T) {
	bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")

	t.Run("full_dump_and_verify_passes", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "converted")
		cmd := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --verify failed: %v\n%s", err, string(out))
		}
		for _, rel := range []string{
			"nanolathe-mod.json",
			"units/armcom.lua",
			"units/armflash.lua",
			"weapons/weapons.lua",
			"features/natural/rocks.lua",
			"gamedata/sidedata.lua",
			"gamedata/moveinfo.lua",
			"gamedata/sound.lua",
			"gamedata/allsound.lua",
			"gamedata/modern_ai.lua",
			"download/armcom.lua",
			"ai/default.lua",
			"scripts/armcom.bos",
			"scripts/armflash.bos",
		} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("expected converted file %s: %v", rel, err)
			}
		}
		// Ensure shared script headers directory and shared_helper.h are exported.
		if _, err := os.Stat(filepath.Join(outDir, "scripts", "headers", "shared_helper.h")); err != nil {
			t.Fatalf("expected scripts/headers/shared_helper.h export: %v", err)
		}
	})

	t.Run("selective_only_export_and_verify", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "selective")
		cmd := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--only", "modern-ai,units/armflash,scripts/armflash", "--verify")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert --only --verify failed: %v\n%s", err, string(out))
		}
		for _, want := range []string{"gamedata/modern_ai.lua", "units/armflash.lua", "scripts/armflash.bos"} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(want))); err != nil {
				t.Fatalf("expected selective output %s: %v", want, err)
			}
		}
		if _, err := os.Stat(filepath.Join(outDir, "units", "armcom.lua")); !os.IsNotExist(err) {
			t.Fatalf("unselected units/armcom.lua should not be emitted during --only export")
		}
	})

	t.Run("weapons_and_features_grouped_lua_layout", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "grouped")
		cmd := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe-convert grouped layout failed: %v\n%s", err, string(out))
		}
		for _, rel := range []string{
			"weapons/weapons.lua",
			"weapons/extra.lua",
			"features/natural/rocks.lua",
			"features/corpses/wrecks.lua",
		} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("expected grouped output %s: %v", rel, err)
			}
		}
	})

	t.Run("converted_overlay_compiles_with_identical_hashes", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "overlay")
		cmd := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--verify")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nanolathe-convert failed: %v\n%s", err, string(out))
		}

		fsLegacy := vfs.New()
		t.Cleanup(func() { _ = fsLegacy.Close() })
		if err := fsLegacy.MountGameDirectory(legacyRoot); err != nil {
			t.Fatal(err)
		}
		catLegacy, err := content.CompileWithOptions(fsLegacy, content.Options{})
		if err != nil {
			t.Fatal(err)
		}

		fsOverlay := vfs.New()
		t.Cleanup(func() { _ = fsOverlay.Close() })
		if err := fsOverlay.MountGameDirectories([]string{legacyRoot, outDir}); err != nil {
			t.Fatal(err)
		}
		catOverlay, err := content.CompileWithOptions(fsOverlay, content.Options{})
		if err != nil {
			t.Fatalf("compile converted overlay: %v", err)
		}
		if catLegacy.Units["armflash"].Hash != catOverlay.Units["armflash"].Hash {
			t.Fatalf("unit hash mismatch after convert: %s vs %s", catLegacy.Units["armflash"].Hash, catOverlay.Units["armflash"].Hash)
		}
		if catLegacy.Weapons["laser_base"].Hash != catOverlay.Weapons["laser_base"].Hash {
			t.Fatalf("weapon hash mismatch after convert: %s vs %s", catLegacy.Weapons["laser_base"].Hash, catOverlay.Weapons["laser_base"].Hash)
		}
		if catLegacy.Features["rock01"].Hash != catOverlay.Features["rock01"].Hash {
			t.Fatalf("feature hash mismatch after convert: %s vs %s", catLegacy.Features["rock01"].Hash, catOverlay.Features["rock01"].Hash)
		}
	})

	t.Run("tools_convert_content_wrapper_executes", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "wrapper_out")
		wrapper := filepath.Join(repoRootForE2E(t), "tools", "convert-content")
		cmd := exec.Command(wrapper, "--root", legacyRoot, "--out", outDir, "--verify")
		cmd.Dir = repoRootForE2E(t)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tools/convert-content failed: %v\n%s", err, string(out))
		}
	})
}

func TestConvertCLIF19_Tier2_Boundary(t *testing.T) {
	bin := buildCmdBinary(t, "./cmd/nanolathe-convert", "nanolathe-convert")

	t.Run("verify_detects_injected_lua_diff", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "diff_lua")
		if out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir).CombinedOutput(); err != nil {
			t.Fatalf("initial export failed: %v\n%s", err, string(out))
		}
		unitPath := filepath.Join(outDir, "units", "armflash.lua")
		raw, err := os.ReadFile(unitPath)
		if err != nil {
			t.Fatal(err)
		}
		mutated := strings.Replace(string(raw), "500", "9999", 1)
		if mutated == string(raw) {
			t.Fatalf("could not mutate MaxDamage in:\n%s", string(raw))
		}
		if err := os.WriteFile(unitPath, []byte(mutated), 0o644); err != nil {
			t.Fatal(err)
		}
		// Use --only mod-manifest --verify so --out's mutated units/armflash.lua is preserved and verified against legacyRoot.
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--only", "mod-manifest", "--verify").CombinedOutput()
		if err == nil {
			t.Fatalf("expected --verify to fail after mutating units/armflash.lua, output:\n%s", string(out))
		}
	})

	t.Run("verify_detects_injected_bos_diff", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "diff_bos")
		if out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir).CombinedOutput(); err != nil {
			t.Fatalf("initial export failed: %v\n%s", err, string(out))
		}
		bosPath := filepath.Join(outDir, "scripts", "armflash.bos")
		if err := os.WriteFile(bosPath, []byte("piece base, turret, extra;\nCreate() { return (42); }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Use --only mod-manifest --verify so --out's mutated scripts/armflash.bos is preserved and verified against legacyRoot.
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--only", "mod-manifest", "--verify").CombinedOutput()
		if err == nil {
			t.Fatalf("expected --verify to fail after mutating scripts/armflash.bos, output:\n%s", string(out))
		}
	})

	t.Run("invalid_root_directory_exits_nonzero", func(t *testing.T) {
		missingRoot := filepath.Join(t.TempDir(), "does-not-exist")
		outDir := filepath.Join(t.TempDir(), "out")
		out, err := exec.Command(bin, "--root", missingRoot, "--out", outDir).CombinedOutput()
		if err == nil || len(strings.TrimSpace(string(out))) == 0 {
			t.Fatalf("expected non-zero exit with diagnostic for missing --root, err=%v out=%s", err, string(out))
		}
	})

	t.Run("invalid_only_selector_exits_nonzero", func(t *testing.T) {
		legacyRoot := buildMultiGroupLegacyRoot(t)
		outDir := filepath.Join(t.TempDir(), "out_bad_only")
		out, err := exec.Command(bin, "--root", legacyRoot, "--out", outDir, "--only", "unknown_family/bogus").CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for invalid --only selector, output:\n%s", string(out))
		}
	})

	t.Run("missing_required_flags_exits_nonzero", func(t *testing.T) {
		out, err := exec.Command(bin).CombinedOutput()
		if err == nil || len(strings.TrimSpace(string(out))) == 0 {
			t.Fatalf("expected non-zero exit when --root/--out omitted, err=%v out=%s", err, string(out))
		}
	})
}

func TestHotReloadProbesDiagnosticsF20_Tier1(t *testing.T) {
	t.Run("modlibrary_validator_accepts_pure_lua_without_tdf", func(t *testing.T) {
		baseRoot := writeDirTree(t, t.TempDir(), map[string][]byte{
			"gamedata/translate.tdf": []byte("[Commander]\n{\n\tenglish=Commander;\n}\n"),
		})
		stagedRoot := writeDirTree(t, t.TempDir(), map[string][]byte{
			"gamedata/moveinfo.lua": []byte(buildLuaMoveInfo([]luaMoveClassSpec{{Name: "KBOT2", FootprintX: 2, FootprintZ: 2}})),
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"}}, nil)),
		})
		meta := modlibrary.Metadata{Schema: 1, ID: "pure-lua-mod", Name: "Pure Lua Mod", Version: "1.0.0"}
		validate := modlibrary.ContentValidator([]string{baseRoot})
		if err := validate(stagedRoot, meta); err != nil {
			t.Fatalf("ContentValidator rejected pure-Lua gamedata files: %v", err)
		}
	})

	t.Run("nanolathe_check_install_accepts_pure_lua_root", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		files := buildPlayablePureLuaMap(t)
		root := writeDirTree(t, t.TempDir(), files)
		cmd := exec.Command(bin, "--check-install", "--root", root)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe --check-install on pure-Lua root failed: %v\n%s", err, string(out))
		}
	})

	t.Run("nanolathe_check_install_accepts_installed_lua_bos_mod", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		baseRoot := writeDirTree(t, t.TempDir(), buildMinimalLegacyCatalogMap(t))
		xdgData := t.TempDir()
		lib, err := modlibrary.Open(filepath.Join(xdgData, "nanolathe", "mods"))
		if err != nil {
			t.Fatal(err)
		}
		modSrc := writeDirTree(t, t.TempDir(), map[string][]byte{
			modlibrary.MetadataFile: buildModMetadataJSON(t, "lua-overlay-mod", "Lua Overlay Mod", "1.0.0", 1, nil),
			"units/armflash.lua": []byte(buildLuaUnit(luaUnitSpec{
				UnitName: "ARMFLASH", Name: "Lua Mod Flash", Side: "ARM", ObjectName: "ARMFLASH",
				MovementClass: "TANK2", SoundCategory: "ARM_TANK", Weapon1: "LASER_BASE",
				MaxDamage: 650, FootprintX: 2, FootprintZ: 2, BuildCostMetal: 100, BuildCostEnergy: 900,
				CanMove: true, CanAttack: true, Downloadable: true,
			})),
			"scripts/armflash.bos": []byte("piece base, turret;\nCreate() { return (0); }\n"),
		})
		if _, err := lib.InstallDirectory(modSrc, modlibrary.InstallOptions{}); err != nil {
			t.Fatalf("InstallDirectory: %v", err)
		}
		cmd := exec.Command(bin, "--check-install", "--root", baseRoot, "--mod", "lua-overlay-mod")
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+xdgData)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nanolathe --check-install --mod failed: %v\n%s", err, string(out))
		}
	})

	t.Run("luadata_error_diagnostic_fields_populated", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"units/broken.lua": []byte("return {\n\tunitname = \"BROKEN\",\n\tmaxdamage = ???,\n}\n"),
			},
		}})
		_, err := luadata.EvalFS(fs, "units/broken.lua", luadata.DefaultLimits())
		if err == nil {
			t.Fatal("expected luadata.EvalFS error")
		}
		var le *luadata.Error
		if !errors.As(err, &le) {
			t.Fatalf("expected *luadata.Error, got %T: %v", err, err)
		}
		if le.LogicalPath != "units/broken.lua" || le.Provider == "" || le.Line != 3 || le.Column <= 0 || le.Snippet == "" {
			t.Fatalf("incomplete diagnostic fields: %+v", le)
		}
	})

	t.Run("bos_compile_error_diagnostic_fields_populated", func(t *testing.T) {
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{
			Priority: 10,
			Files: map[string][]byte{
				"scripts/broken.bos": []byte("piece base;\nCreate() {\n\tunknown_call(1);\n}\n"),
			},
		}})
		src, _ := fs.ReadFile("scripts/broken.bos")
		_, _, err := bos.Compile(src, "scripts/broken.bos", fs)
		if err == nil {
			t.Fatal("expected bos.Compile error")
		}
		msg := err.Error()
		if !strings.Contains(msg, "scripts/broken.bos") || !strings.Contains(msg, ":") {
			t.Fatalf("expected diagnostic with logical path and line:column, got: %v", err)
		}
	})
}

func TestHotReloadProbesDiagnosticsF20_Tier2_Boundary(t *testing.T) {
	t.Run("modlibrary_validator_rejects_missing_both_tdf_and_lua", func(t *testing.T) {
		baseRoot := writeDirTree(t, t.TempDir(), map[string][]byte{
			"gamedata/translate.tdf": []byte("[Commander]\n{\n\tenglish=Commander;\n}\n"),
		})
		stagedRoot := writeDirTree(t, t.TempDir(), map[string][]byte{
			"gamedata/sidedata.lua": []byte(buildLuaSideData(480, []luaSideSpec{{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT"}}, nil)),
		})
		meta := modlibrary.Metadata{Schema: 1, ID: "incomplete-mod", Name: "Incomplete", Version: "1.0.0"}
		validate := modlibrary.ContentValidator([]string{baseRoot})
		err := validate(stagedRoot, meta)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "moveinfo") {
			t.Fatalf("expected missing moveinfo error, got: %v", err)
		}
	})

	t.Run("nanolathe_headless_broken_lua_diagnostic", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		files := buildPlayablePureLuaMap(t)
		files["units/armflash.lua"] = []byte("return {\n\tunitname = \"ARMFLASH\",\n\tmaxdamage = ???,\n}\n")
		root := writeDirTree(t, t.TempDir(), files)
		cmd := exec.Command(bin, "--headless", "--root", root, "--map", "portable", "--ticks", "1")
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for broken units/armflash.lua, output:\n%s", string(out))
		}
		msg := string(out)
		if !strings.Contains(msg, "units/armflash.lua") || !strings.Contains(msg, ":") || !strings.Contains(msg, "maxdamage") {
			t.Fatalf("expected diagnostic naming units/armflash.lua, line:column, and snippet, got:\n%s", msg)
		}
	})

	t.Run("nanolathe_headless_and_catalog_broken_bos_diagnostic", func(t *testing.T) {
		files := buildPlayablePureLuaMap(t)
		files["scripts/armflash.bos"] = []byte("piece base;\nCreate() { broken_token ???; }\n")
		fs := mountOverlayVFS(t, nil, []dirMountSpec{{Priority: 20, Files: files}})
		cat, err := content.CompileWithOptions(fs, content.Options{})
		if err != nil {
			t.Fatalf("CompileWithOptions unexpectedly aborted on non-commander script warning: %v", err)
		}
		joined := strings.Join(cat.Warnings, "\n")
		if !strings.Contains(joined, "scripts/armflash.bos") || !strings.Contains(joined, ":") {
			t.Fatalf("expected catalog warning naming scripts/armflash.bos and line:column, got:\n%s", joined)
		}
		if _, _, err := bos.Compile(files["scripts/armflash.bos"], "scripts/armflash.bos", fs); err == nil || !strings.Contains(err.Error(), "scripts/armflash.bos") || !strings.Contains(err.Error(), "broken_token") {
			t.Fatalf("expected bos.Compile diagnostic with path and snippet, got: %v", err)
		}

		// Breaking the starting commander's script refuses battle entry in headless mode.
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		comFiles := buildPlayablePureLuaMap(t)
		comFiles["scripts/armcom.bos"] = []byte("piece base;\nCreate() { broken_token ???; }\n")
		root := writeDirTree(t, t.TempDir(), comFiles)
		cmd := exec.Command(bin, "--headless", "--root", root, "--map", "portable", "--ticks", "1")
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit when commander scripts/armcom.bos is broken, output:\n%s", string(out))
		}
	})

	t.Run("nanolathe_check_install_empty_root_diagnostic", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		emptyRoot := t.TempDir()
		cmd := exec.Command(bin, "--check-install", "--root", emptyRoot)
		cmd.Env = append(os.Environ(), settings.EnvPath+"="+filepath.Join(t.TempDir(), "settings.json"), "XDG_DATA_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for empty root")
		}
		msg := string(out)
		if !strings.Contains(msg, "logical path") || !strings.Contains(msg, "providers searched") {
			t.Fatalf("expected missingProductError diagnostic format, got:\n%s", msg)
		}
	})

	t.Run("nanolathe_headless_broken_mod_keeps_base_clean", func(t *testing.T) {
		bin := buildCmdBinary(t, "./cmd/nanolathe", "nanolathe")
		baseRoot := writeDirTree(t, t.TempDir(), buildPlayablePureLuaMap(t))
		xdgData := t.TempDir()
		settingsPath := filepath.Join(t.TempDir(), "settings.json")
		lib, err := modlibrary.Open(filepath.Join(xdgData, "nanolathe", "mods"))
		if err != nil {
			t.Fatal(err)
		}
		brokenMod := writeDirTree(t, t.TempDir(), map[string][]byte{
			modlibrary.MetadataFile: buildModMetadataJSON(t, "broken-lua-mod", "Broken Lua Mod", "1.0.0", 1, nil),
			"units/armflash.lua":    []byte("return { unitname = "),
		})
		if _, err := lib.InstallDirectory(brokenMod, modlibrary.InstallOptions{}); err != nil {
			t.Fatal(err)
		}
		modCmd := exec.Command(bin, "--headless", "--root", baseRoot, "--mod", "broken-lua-mod", "--map", "portable", "--ticks", "1")
		modCmd.Env = append(os.Environ(), settings.EnvPath+"="+settingsPath, "XDG_DATA_HOME="+xdgData)
		out, err := modCmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected failure when --mod has broken Lua, output:\n%s", string(out))
		}
		if !strings.Contains(string(out), "units/armflash.lua") || !strings.Contains(string(out), ":") {
			t.Fatalf("expected broken mod diagnostic naming units/armflash.lua and line:column, got:\n%s", string(out))
		}
		// Base install alone must still compile and run cleanly.
		baseCmd := exec.Command(bin, "--headless", "--root", baseRoot, "--map", "portable", "--ticks", "1", "--report", filepath.Join(t.TempDir(), "base_ok.json"))
		baseCmd.Env = append(os.Environ(), settings.EnvPath+"="+settingsPath, "XDG_DATA_HOME="+xdgData)
		baseOut, baseErr := baseCmd.CombinedOutput()
		var exitErr *exec.ExitError
		if baseErr != nil && (!errors.As(baseErr, &exitErr) || (exitErr.ExitCode() != 0 && exitErr.ExitCode() != 2)) {
			t.Fatalf("base install failed after broken mod check: %v\n%s", baseErr, string(baseOut))
		}
	})
}

func TestDesignDocsAndSkillF21_Tier1(t *testing.T) {
	root := repoRootForE2E(t)

	t.Run("go_test_internal_docs_passes", func(t *testing.T) {
		cmd := exec.Command("go", "test", "./internal/docs")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test ./internal/docs failed: %v\n%s", err, string(out))
		}
	})

	t.Run("design_content_vfs_documents_lua_schemas_and_precedence", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(root, "docs", "DESIGN_CONTENT_VFS.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(raw))
		for _, kw := range []string{"luadata", ".lua", "precedence", "sidedata.lua", "moveinfo.lua"} {
			if !strings.Contains(text, kw) {
				t.Fatalf("docs/DESIGN_CONTENT_VFS.md missing expected topic %q", kw)
			}
		}
	})

	t.Run("design_units_orders_cob_documents_bos_and_precedence", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(root, "docs", "DESIGN_UNITS_ORDERS_COB.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(raw))
		for _, kw := range []string{".bos", "decompile", "compile", "armflash"} {
			if !strings.Contains(text, kw) {
				t.Fatalf("docs/DESIGN_UNITS_ORDERS_COB.md missing expected topic %q", kw)
			}
		}
	})

	t.Run("design_sessions_ai_save_documents_modern_ai_lua", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(root, "docs", "DESIGN_SESSIONS_AI_SAVE.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(raw))
		for _, kw := range []string{"modern_ai.lua", "modernaiconfig", "sidecar"} {
			if !strings.Contains(text, kw) {
				t.Fatalf("docs/DESIGN_SESSIONS_AI_SAVE.md missing expected topic %q", kw)
			}
		}
	})

	t.Run("design_mods_mutators_and_skill_document_reload_and_converter", func(t *testing.T) {
		modsRaw, err := os.ReadFile(filepath.Join(root, "docs", "DESIGN_MODS_MUTATORS.md"))
		if err != nil {
			t.Fatal(err)
		}
		modsText := strings.ToLower(string(modsRaw))
		for _, kw := range []string{"reload content", "nanolathe-convert"} {
			if !strings.Contains(modsText, kw) {
				t.Fatalf("docs/DESIGN_MODS_MUTATORS.md missing expected topic %q", kw)
			}
		}

		skillRaw, err := os.ReadFile(filepath.Join(root, ".agents", "skills", "nanolathe-unit-authoring", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		skillText := strings.ToLower(string(skillRaw))
		for _, kw := range []string{".lua", ".bos", "reload content"} {
			if !strings.Contains(skillText, kw) {
				t.Fatalf(".agents/skills/nanolathe-unit-authoring/SKILL.md missing expected topic %q", kw)
			}
		}
	})
}

func TestDesignDocsAndSkillF21_Tier2_Boundary(t *testing.T) {
	root := repoRootForE2E(t)

	t.Run("docs_every_citation_resolves", func(t *testing.T) {
		cmd := exec.Command("go", "test", "-run", "^TestEveryCitationResolves$", "./internal/docs")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("TestEveryCitationResolves failed: %v\n%s", err, string(out))
		}
	})

	t.Run("docs_every_finding_has_a_design_home", func(t *testing.T) {
		cmd := exec.Command("go", "test", "-run", "^TestEveryFindingHasADesignHome$", "./internal/docs")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("TestEveryFindingHasADesignHome failed: %v\n%s", err, string(out))
		}
	})

	t.Run("docs_go_comment_citations_resolve", func(t *testing.T) {
		cmd := exec.Command("go", "test", "-run", "^TestGoCommentCitationsResolve$", "./internal/docs")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("TestGoCommentCitationsResolve failed: %v\n%s", err, string(out))
		}
	})

	t.Run("design_docs_non_empty_headings_for_lua_bos_contracts", func(t *testing.T) {
		for _, rel := range []string{
			"docs/DESIGN_CONTENT_VFS.md",
			"docs/DESIGN_UNITS_ORDERS_COB.md",
			"docs/DESIGN_SESSIONS_AI_SAVE.md",
			"docs/DESIGN_MODS_MUTATORS.md",
		} {
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil || info.Size() == 0 {
				t.Fatalf("%s missing or empty: %v", rel, err)
			}
		}
	})

	t.Run("unit_authoring_skill_valid_frontmatter", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(root, ".agents", "skills", "nanolathe-unit-authoring", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.HasPrefix(text, "---\n") || !strings.Contains(text, "name: nanolathe-unit-authoring") || !strings.Contains(text, "description:") {
			t.Fatalf("SKILL.md missing valid YAML frontmatter")
		}
	})
}
