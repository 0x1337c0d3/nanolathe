package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// knownAssetDirs lists the top-level logical directories holding binary and
// supporting non-Lua game assets that --include-assets and --only assets[/<dir>]
// extract into matching lowercase subdirectories.
var knownAssetDirs = map[string]bool{
	"anims":           true,
	"bitmaps":         true,
	"bitmaps-french":  true,
	"bitmaps-german":  true,
	"bitmaps-italian": true,
	"bitmaps-spanish": true,
	"camps":           true,
	"data":            true,
	"fonts":           true,
	"gamedata":        true,
	"guis":            true,
	"maps":            true,
	"music":           true,
	"nanolathe":       true,
	"objects3d":       true,
	"palettes":        true,
	"sections":        true,
	"sounds":          true,
	"textures":        true,
	"unitpics":        true,
}

// liveSupportingGamedata lists any remaining non-Lua gamedata files that are
// copied verbatim; all runtime gamedata families now export directly to Lua.
var liveSupportingGamedata = map[string]bool{}

func isKnownAssetDir(dir string) bool {
	return knownAssetDirs[strings.ToLower(strings.Trim(dir, "/"))]
}

func isSkippedClutterFile(logical string) bool {
	lp := cleanLogicalPath(logical)
	base := path.Base(lp)
	if base == "" || base == ".ds_store" || base == "thumbs.db" || base == "desktop.ini" || strings.HasPrefix(base, "._") {
		return true
	}
	if vfs.IsArchiveName(base) {
		return true
	}
	switch strings.ToLower(path.Ext(base)) {
	case ".bat", ".pl", ".xls", ".doc", ".pdf", ".exe", ".dll", ".ini", ".inf":
		return true
	}
	return false
}

func shouldExportAssetEntry(logical string) (topDir string, ok bool) {
	lp := cleanLogicalPath(logical)
	if lp == "" || isConvertiblePath(lp, nil) || isSkippedClutterFile(lp) {
		return "", false
	}
	slash := strings.IndexByte(lp, '/')
	if slash <= 0 {
		return "", false
	}
	topDir = lp[:slash]
	if !knownAssetDirs[topDir] {
		return "", false
	}
	base := path.Base(lp)
	switch topDir {
	case "gamedata":
		if strings.Contains(lp[slash+1:], "/") || !liveSupportingGamedata[base] {
			return "", false
		}
	case "maps":
		ext := strings.ToLower(path.Ext(base))
		if ext != ".tnt" && ext != ".ota" {
			return "", false
		}
	}
	return topDir, true
}

func normalizedAssetOutPath(entry vfs.EntryInfo) string {
	lp := cleanLogicalPath(entry.Path)
	dir := path.Dir(lp)
	orig := strings.ReplaceAll(strings.TrimSpace(entry.OriginalPath), "\\", "/")
	leaf := path.Base(orig)
	if leaf == "" || leaf == "." || leaf == "/" {
		leaf = path.Base(lp)
	}
	if dir == "." || dir == "" {
		return leaf
	}
	return dir + "/" + leaf
}

func copyVFSFileStream(fs vfs.FSOps, outDir, logicalSrc, outRel string) error {
	src, err := fs.Open(logicalSrc)
	if err != nil {
		return fmt.Errorf("nanolathe: opening asset %s: %w", logicalSrc, err)
	}
	defer src.Close()

	full := filepath.Join(outDir, filepath.FromSlash(outRel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("nanolathe: creating asset output directory for %s: %w", outRel, err)
	}
	dst, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("nanolathe: creating exported asset %s: %w", outRel, err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return fmt.Errorf("nanolathe: writing exported asset %s: %w", outRel, err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("nanolathe: closing exported asset %s: %w", outRel, err)
	}
	return nil
}

func exportAssets(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := fs.ReadDir(dir)
		if err != nil {
			return nil
		}
		for _, entry := range entries {
			lp := cleanLogicalPath(entry.Path)
			if entry.IsDir {
				top := lp
				if slash := strings.IndexByte(lp, '/'); slash >= 0 {
					top = lp[:slash]
				}
				if !knownAssetDirs[top] || !opts.Selectors.wantsAssetDir(top, opts.IncludeAssets) {
					continue
				}
				if err := walk(entry.Path); err != nil {
					return err
				}
				continue
			}
			topDir, ok := shouldExportAssetEntry(lp)
			if !ok || !opts.Selectors.matchAssetDir(topDir, opts.IncludeAssets) {
				continue
			}
			if topDir != "palettes" && strings.EqualFold(path.Ext(lp), ".pcx") {
				pngSibling := strings.TrimSuffix(lp, path.Ext(lp)) + ".png"
				if pngInfo, statErr := fs.Stat(pngSibling); statErr == nil && !pngInfo.IsDir {
					if compareMountPrecedence(pngInfo.Source, entry.Source) >= 0 {
						continue
					}
				}
				rawPCX, readErr := fs.ReadFileLimit(entry.Path, 64<<20)
				if readErr != nil {
					return fmt.Errorf("nanolathe: reading PCX asset %s: %w", entry.Path, readErr)
				}
				if decoded, pcxErr := formats.LoadPCX(rawPCX); pcxErr == nil {
					pngBytes, encErr := formats.EncodePCXPNG(decoded)
					if encErr != nil {
						return fmt.Errorf("nanolathe: encoding PNG asset for %s: %w", entry.Path, encErr)
					}
					pngRel := strings.TrimSuffix(lp, path.Ext(lp)) + ".png"
					if err := writeExportFile(opts.OutDir, pngRel, pngBytes); err != nil {
						return err
					}
					rep.record(pngRel)
					continue
				}
			}
			if strings.EqualFold(path.Ext(lp), ".fnt") {
				pngSibling := strings.TrimSuffix(lp, path.Ext(lp)) + ".png"
				if pngInfo, statErr := fs.Stat(pngSibling); statErr == nil && !pngInfo.IsDir {
					if compareMountPrecedence(pngInfo.Source, entry.Source) >= 0 {
						continue
					}
				}
				rawFNT, readErr := fs.ReadFileLimit(entry.Path, 16<<20)
				if readErr != nil {
					return fmt.Errorf("nanolathe: reading FNT asset %s: %w", entry.Path, readErr)
				}
				if decoded, fntErr := formats.LoadFNT(rawFNT); fntErr == nil {
					pngBytes, encErr := formats.EncodeFNTPNG(decoded)
					if encErr != nil {
						return fmt.Errorf("nanolathe: encoding FNT PNG asset for %s: %w", entry.Path, encErr)
					}
					pngRel := strings.TrimSuffix(lp, path.Ext(lp)) + ".png"
					if err := writeExportFile(opts.OutDir, pngRel, pngBytes); err != nil {
						return err
					}
					rep.record(pngRel)
					continue
				}
			}
			outRel := normalizedAssetOutPath(entry)
			if err := copyVFSFileStream(fs, opts.OutDir, entry.Path, outRel); err != nil {
				return err
			}
			rep.record(outRel)
		}
		return nil
	}
	return walk("")
}
