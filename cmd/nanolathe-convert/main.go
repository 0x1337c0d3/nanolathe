// Command nanolathe-convert exports a Total Annihilation installation or mod
// into plain-text Lua and BOS files and optionally verifies 10-type parity
// against the source VFS.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	os.Exit(runCLI(os.Args[1:]))
}

func runCLI(args []string) int {
	fsFlags := flag.NewFlagSet("nanolathe-convert", flag.ContinueOnError)
	root := fsFlags.String("root", "", "TA install root or mod directory/archive (required)")
	outDir := fsFlags.String("out", "", "output directory for exported Lua and BOS files (required)")
	only := fsFlags.String("only", "", "optional comma-separated selective export selectors")
	includeAssets := fsFlags.Bool("include-assets", false, "also extract winning binary and supporting non-Lua game assets into subdirectories")
	verify := fsFlags.Bool("verify", false, "verify 10-type parity between source VFS and exported overlay")
	verifyOnly := fsFlags.Bool("verify-only", false, "verify 10-type parity of an existing --out directory without re-exporting")
	var mods stringList
	fsFlags.Var(&mods, "mod", "optional mod archive or directory mounted above --root (repeatable)")
	modConfig := fsFlags.String("mod-config", "", "optional Schema 2 nanolathe-mod.json for source layout/limits")
	lang := fsFlags.String("lang", "", "optional language tag for verification")
	modID := fsFlags.String("mod-id", "", "optional Schema 2 nanolathe-mod.json id override")
	modName := fsFlags.String("mod-name", "", "optional Schema 2 nanolathe-mod.json name override")
	modVersion := fsFlags.String("mod-version", "", "optional Schema 2 nanolathe-mod.json version override")

	if err := fsFlags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*root) == "" || strings.TrimSpace(*outDir) == "" {
		fmt.Fprintln(os.Stderr, "nanolathe-convert: --root and --out are required")
		fsFlags.Usage()
		return 2
	}
	sel, err := parseSelectors(*only)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	layout := vfs.Layout{}
	limits := content.RetailLimits()
	if strings.TrimSpace(*modConfig) != "" {
		meta, err := modlibrary.ReadConfigFile(*modConfig)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		profile := meta.Content()
		layout = profile.Layout()
		limits = content.LimitsFromProfile(profile.Limits)
	}

	srcFS, err := mountSources(*root, mods)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer srcFS.Close()

	srcView := layout.Apply(srcFS)
	providers := srcFS.ProviderIDs()

	if *verifyOnly {
		if err := runVerify(srcView, *outDir, limits, *lang, sel, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *includeAssets && sel.isFull() {
			if err := verifyStandaloneBase(srcView, *outDir, limits, *lang); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		fmt.Printf("nanolathe-convert: verified 10-type parity for %s\n", *outDir)
		return 0
	}

	rep, err := runExport(srcView, providers, exportOptions{
		OutDir:        *outDir,
		Selectors:     sel,
		IncludeAssets: *includeAssets,
		Limits:        limits,
		ModID:         *modID,
		ModName:       *modName,
		ModVersion:    *modVersion,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if *verify {
		if err := runVerify(srcView, *outDir, limits, *lang, sel, rep); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *includeAssets && sel.isFull() {
			if err := verifyStandaloneBase(srcView, *outDir, limits, *lang); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		fmt.Printf("nanolathe-convert: exported %d files to %s and verified 10-type parity\n", len(rep.ExportedFiles), *outDir)
		return 0
	}

	fmt.Printf("nanolathe-convert: exported %d files to %s\n", len(rep.ExportedFiles), *outDir)
	return 0
}

func mountSources(root string, mods []string) (*vfs.FS, error) {
	allPaths := append([]string{root}, mods...)
	allDirs := true
	for _, p := range allPaths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("nanolathe: source path unreadable: logical path %s, providers searched [%s], expected directory or archive: %w",
				p, filepath.Base(p), err)
		}
		if !info.IsDir() {
			allDirs = false
		}
	}
	fs := vfs.New()
	if allDirs {
		roots := make([]vfs.GameRoot, len(allPaths))
		for i, dir := range allPaths {
			roots[i] = vfs.GameRoot{Dir: dir}
		}
		if err := fs.MountGameRoots(roots); err != nil {
			_ = fs.Close()
			return nil, fmt.Errorf("nanolathe: mounting content roots: %w", err)
		}
		return fs, nil
	}
	const span = 100
	for i, p := range allPaths {
		info, _ := os.Stat(p)
		basePriority := i * span
		if info.IsDir() {
			if err := mountDirAtBase(fs, p, basePriority); err != nil {
				_ = fs.Close()
				return nil, fmt.Errorf("nanolathe: mounting directory %s: %w", p, err)
			}
		} else {
			if _, err := fs.MountArchive(p, basePriority+100); err != nil {
				_ = fs.Close()
				return nil, fmt.Errorf("nanolathe: mounting archive %s: %w", p, err)
			}
		}
	}
	return fs, nil
}

func mountDirAtBase(fs *vfs.FS, dir string, basePriority int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	plan := vfs.DefaultRetailMountPlan()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		var tier vfs.MountTier
		switch ext {
		case ".hpi":
			tier = plan.HPI
		case ".ufo":
			tier = plan.UFO
		case ".ccx":
			tier = plan.CCX
		case ".gp3", ".gp4", ".gpf", ".swx":
			tier = plan.GP3
		default:
			continue
		}
		if _, err := fs.MountArchive(filepath.Join(dir, e.Name()), basePriority+int(tier)*10); err != nil {
			return err
		}
	}
	return fs.MountDirectory(dir, basePriority+int(plan.Loose)*10)
}
