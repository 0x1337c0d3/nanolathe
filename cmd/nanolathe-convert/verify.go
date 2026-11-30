package main

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/gui"
	"github.com/nanolathe-gg/nanolathe/internal/mission"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

const outOverlayPriority = 1000

func cleanLogicalPath(name string) string {
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	return strings.TrimPrefix(p, "/")
}

func isConvertiblePath(name string, extraDeps map[string]bool) bool {
	p := cleanLogicalPath(name)
	if extraDeps[p] {
		return true
	}
	switch {
	case strings.HasPrefix(p, "units/") && (strings.HasSuffix(p, ".fbi") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "weapons/") && (strings.HasSuffix(p, ".tdf") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "features/") && (strings.HasSuffix(p, ".tdf") || strings.HasSuffix(p, ".lua")):
		return true
	case p == "gamedata/sidedata.tdf" || p == "gamedata/sidedata.lua":
		return true
	case p == "gamedata/moveinfo.tdf" || p == "gamedata/moveinfo.lua":
		return true
	case p == "gamedata/sound.tdf" || p == "gamedata/sound.lua":
		return true
	case p == "gamedata/allsound.tdf" || p == "gamedata/allsound.lua":
		return true
	case p == "gamedata/los.tdf" || p == "gamedata/los.lua":
		return true
	case p == "gamedata/meteor.tdf" || p == "gamedata/meteor.lua":
		return true
	case p == "gamedata/translate.tdf" || p == "gamedata/translate.lua":
		return true
	case p == "gamedata/help.tdf" || p == "gamedata/help.lua":
		return true
	case p == "gamedata/survival_roster.tdf" || p == "gamedata/survival_roster.lua":
		return true
	case p == "gamedata/modern_ai.lua":
		return true
	case strings.HasPrefix(p, "camps/useonly/") && !strings.Contains(strings.TrimPrefix(p, "camps/useonly/"), "/") && (strings.HasSuffix(p, ".tdf") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "camps/") && !strings.Contains(strings.TrimPrefix(p, "camps/"), "/") && (strings.HasSuffix(p, ".tdf") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "maps/") && !strings.Contains(strings.TrimPrefix(p, "maps/"), "/") && (strings.HasSuffix(p, ".ota") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "ai/") && (strings.HasSuffix(p, ".txt") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "download/") && (strings.HasSuffix(p, ".tdf") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "guis/") && (strings.HasSuffix(p, ".gui") || strings.HasSuffix(p, ".lua")):
		return true
	case strings.HasPrefix(p, "scripts/") && (strings.HasSuffix(p, ".cob") || strings.HasSuffix(p, ".bos") || strings.HasSuffix(p, ".h")):
		return true
	case strings.HasPrefix(p, "factions/"):
		base := path.Base(p)
		switch base {
		case "sidedata.tdf", "sidedata.lua",
			"moveinfo.tdf", "moveinfo.lua",
			"sound.tdf", "sound.lua",
			"weapons.tdf", "weapons.lua",
			"damage.tdf", "damage.lua",
			"download.tdf", "download.lua":
			return true
		}
	}
	return false
}

// maskedConvertibleFS hides all convertible source paths from an underlying
// FSOps while leaving non-convertible assets (objects3d, maps, anims, guis,
// los.tdf, meteor.tdf, translate.tdf) intact.
type maskedConvertibleFS struct {
	inner     vfs.FSOps
	extraDeps map[string]bool
}

func (m *maskedConvertibleFS) Open(name string) (vfs.File, error) {
	if isConvertiblePath(name, m.extraDeps) {
		return nil, fmt.Errorf("%w: %s (masked convertible source)", vfs.ErrNotFound, name)
	}
	return m.inner.Open(name)
}

func (m *maskedConvertibleFS) ReadFileLimit(name string, maxBytes int64) ([]byte, error) {
	if isConvertiblePath(name, m.extraDeps) {
		return nil, fmt.Errorf("%w: %s (masked convertible source)", vfs.ErrNotFound, name)
	}
	return m.inner.ReadFileLimit(name, maxBytes)
}

func (m *maskedConvertibleFS) Stat(name string) (vfs.EntryInfo, error) {
	if isConvertiblePath(name, m.extraDeps) {
		return vfs.EntryInfo{}, fmt.Errorf("%w: %s (masked convertible source)", vfs.ErrNotFound, name)
	}
	return m.inner.Stat(name)
}

func (m *maskedConvertibleFS) CacheStamp(name string) (string, error) {
	if isConvertiblePath(name, m.extraDeps) {
		return "", fmt.Errorf("%w: %s (masked convertible source)", vfs.ErrNotFound, name)
	}
	return m.inner.CacheStamp(name)
}

func (m *maskedConvertibleFS) filterEntries(entries []vfs.EntryInfo) []vfs.EntryInfo {
	out := make([]vfs.EntryInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir && isConvertiblePath(e.Path, m.extraDeps) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (m *maskedConvertibleFS) ReadDir(name string) ([]vfs.EntryInfo, error) {
	entries, err := m.inner.ReadDir(name)
	if err != nil {
		return nil, err
	}
	return m.filterEntries(entries), nil
}

func (m *maskedConvertibleFS) RetailReadDir(name string) ([]vfs.EntryInfo, error) {
	var entries []vfs.EntryInfo
	var err error
	if r, ok := m.inner.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		entries, err = r.RetailReadDir(name)
	} else {
		entries, err = m.inner.ReadDir(name)
	}
	if err != nil {
		return nil, err
	}
	return m.filterEntries(entries), nil
}

func (m *maskedConvertibleFS) Sources(name string) []vfs.EntryInfo {
	if isConvertiblePath(name, m.extraDeps) {
		return nil
	}
	if s, ok := m.inner.(interface{ Sources(string) []vfs.EntryInfo }); ok {
		return s.Sources(name)
	}
	return nil
}

// overlayTopFS is the subset of *vfs.FS methods required by overlayFSOps.
type overlayTopFS interface {
	vfs.FSOps
	RetailReadDir(string) ([]vfs.EntryInfo, error)
	Sources(string) []vfs.EntryInfo
}

func scopeLogicalPath(name string) string {
	p := cleanLogicalPath(name)
	if p == "" {
		return ""
	}
	p = path.Clean(p)
	if p == "." {
		return ""
	}
	return p
}

// scopedOutFS restricts an exported output directory mount to only the files
// produced by the active conversion run (plus their ancestor directories), so
// pre-existing or stale unrelated files in --out never pollute --verify.
type scopedOutFS struct {
	inner        *vfs.FS
	allowedFiles map[string]bool
	allowedDirs  map[string]bool
}

func newScopedOutFS(inner *vfs.FS, rep *exportReport) *scopedOutFS {
	allowedFiles := make(map[string]bool, len(rep.ExportedFiles)+2)
	allowedDirs := make(map[string]bool)
	addFile := func(logical string) {
		lp := scopeLogicalPath(logical)
		if lp == "" {
			return
		}
		allowedFiles[lp] = true
		allowedDirs[""] = true
		for dir := path.Dir(lp); dir != "." && dir != ""; dir = path.Dir(dir) {
			allowedDirs[dir] = true
		}
	}
	for _, p := range rep.ExportedFiles {
		addFile(p)
	}
	if rep.WroteModernAI {
		addFile("gamedata/modern_ai.lua")
	}
	if rep.WroteManifest {
		addFile("nanolathe-mod.json")
	}
	return &scopedOutFS{
		inner:        inner,
		allowedFiles: allowedFiles,
		allowedDirs:  allowedDirs,
	}
}

func (s *scopedOutFS) Open(name string) (vfs.File, error) {
	if !s.allowedFiles[scopeLogicalPath(name)] {
		return nil, fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	return s.inner.Open(name)
}

func (s *scopedOutFS) ReadFileLimit(name string, maxBytes int64) ([]byte, error) {
	if !s.allowedFiles[scopeLogicalPath(name)] {
		return nil, fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	return s.inner.ReadFileLimit(name, maxBytes)
}

func (s *scopedOutFS) Stat(name string) (vfs.EntryInfo, error) {
	lp := scopeLogicalPath(name)
	if !s.allowedFiles[lp] && !s.allowedDirs[lp] {
		return vfs.EntryInfo{}, fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	return s.inner.Stat(name)
}

func (s *scopedOutFS) CacheStamp(name string) (string, error) {
	if !s.allowedFiles[scopeLogicalPath(name)] {
		return "", fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	return s.inner.CacheStamp(name)
}

func (s *scopedOutFS) filterEntries(entries []vfs.EntryInfo) []vfs.EntryInfo {
	out := make([]vfs.EntryInfo, 0, len(entries))
	for _, e := range entries {
		ep := scopeLogicalPath(e.Path)
		if e.IsDir {
			if s.allowedDirs[ep] {
				out = append(out, e)
			}
		} else if s.allowedFiles[ep] {
			out = append(out, e)
		}
	}
	return out
}

func (s *scopedOutFS) ReadDir(name string) ([]vfs.EntryInfo, error) {
	lp := scopeLogicalPath(name)
	if !s.allowedDirs[lp] {
		if lp == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	entries, err := s.inner.ReadDir(name)
	if err != nil {
		return nil, err
	}
	return s.filterEntries(entries), nil
}

func (s *scopedOutFS) RetailReadDir(name string) ([]vfs.EntryInfo, error) {
	lp := scopeLogicalPath(name)
	if !s.allowedDirs[lp] {
		if lp == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %s", vfs.ErrNotFound, name)
	}
	entries, err := s.inner.RetailReadDir(name)
	if err != nil {
		return nil, err
	}
	return s.filterEntries(entries), nil
}

func (s *scopedOutFS) Sources(name string) []vfs.EntryInfo {
	lp := scopeLogicalPath(name)
	if !s.allowedFiles[lp] && !s.allowedDirs[lp] {
		return nil
	}
	return s.inner.Sources(name)
}

// overlayFSOps layers top (the exported --out directory at priority 1000) above base.
type overlayFSOps struct {
	top              overlayTopFS
	base             vfs.FSOps
	archiveProviders map[string]string
}

func (o *overlayFSOps) applyArchiveProvider(info vfs.EntryInfo) vfs.EntryInfo {
	if o.archiveProviders == nil || info.IsDir {
		return info
	}
	if provID, ok := o.archiveProviders[cleanLogicalPath(info.Path)]; ok && provID != "" {
		info.Source.MountRoot = ""
		info.Source.SourcePath = provID
	}
	return info
}

func (o *overlayFSOps) Open(name string) (vfs.File, error) {
	f, err := o.top.Open(name)
	if err == nil || !errors.Is(err, vfs.ErrNotFound) {
		return f, err
	}
	return o.base.Open(name)
}

func (o *overlayFSOps) ReadFileLimit(name string, maxBytes int64) ([]byte, error) {
	data, err := o.top.ReadFileLimit(name, maxBytes)
	if err == nil || !errors.Is(err, vfs.ErrNotFound) {
		return data, err
	}
	return o.base.ReadFileLimit(name, maxBytes)
}

func (o *overlayFSOps) Stat(name string) (vfs.EntryInfo, error) {
	info, err := o.top.Stat(name)
	if err == nil {
		return o.applyArchiveProvider(info), nil
	}
	if !errors.Is(err, vfs.ErrNotFound) {
		return info, err
	}
	return o.base.Stat(name)
}

func (o *overlayFSOps) CacheStamp(name string) (string, error) {
	st, err := o.top.CacheStamp(name)
	if err == nil || !errors.Is(err, vfs.ErrNotFound) {
		return st, err
	}
	return o.base.CacheStamp(name)
}

func (o *overlayFSOps) ReadDir(name string) ([]vfs.EntryInfo, error) {
	topEntries, topErr := o.top.ReadDir(name)
	baseEntries, baseErr := o.base.ReadDir(name)
	if topErr != nil && !errors.Is(topErr, vfs.ErrNotFound) {
		return nil, topErr
	}
	if baseErr != nil && !errors.Is(baseErr, vfs.ErrNotFound) {
		return nil, baseErr
	}
	if topErr != nil && baseErr != nil {
		return nil, topErr
	}
	seen := make(map[string]bool, len(topEntries)+len(baseEntries))
	merged := make([]vfs.EntryInfo, 0, len(topEntries)+len(baseEntries))
	for _, e := range topEntries {
		k := cleanLogicalPath(e.Path)
		if !seen[k] {
			seen[k] = true
			merged = append(merged, o.applyArchiveProvider(e))
		}
	}
	for _, e := range baseEntries {
		k := cleanLogicalPath(e.Path)
		if !seen[k] {
			seen[k] = true
			merged = append(merged, e)
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Path < merged[j].Path })
	return merged, nil
}

func (o *overlayFSOps) RetailReadDir(name string) ([]vfs.EntryInfo, error) {
	topEntries, topErr := o.top.RetailReadDir(name)
	var baseEntries []vfs.EntryInfo
	var baseErr error
	if r, ok := o.base.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		baseEntries, baseErr = r.RetailReadDir(name)
	} else {
		baseEntries, baseErr = o.base.ReadDir(name)
	}
	if topErr != nil && !errors.Is(topErr, vfs.ErrNotFound) {
		return nil, topErr
	}
	if baseErr != nil && !errors.Is(baseErr, vfs.ErrNotFound) {
		return nil, baseErr
	}
	if topErr != nil && baseErr != nil {
		return nil, topErr
	}
	seen := make(map[string]bool, len(topEntries)+len(baseEntries))
	merged := make([]vfs.EntryInfo, 0, len(topEntries)+len(baseEntries))
	for _, e := range topEntries {
		k := cleanLogicalPath(e.Path)
		if !seen[k] {
			seen[k] = true
			merged = append(merged, o.applyArchiveProvider(e))
		}
	}
	for _, e := range baseEntries {
		k := cleanLogicalPath(e.Path)
		if !seen[k] {
			seen[k] = true
			merged = append(merged, e)
		}
	}
	return merged, nil
}

func (o *overlayFSOps) Sources(name string) []vfs.EntryInfo {
	var out []vfs.EntryInfo
	for _, e := range o.top.Sources(name) {
		out = append(out, o.applyArchiveProvider(e))
	}
	if s, ok := o.base.(interface{ Sources(string) []vfs.EntryInfo }); ok {
		out = append(out, s.Sources(name)...)
	}
	return out
}

func buildArchiveProvidersFromSource(srcView vfs.FSOps) map[string]string {
	out := make(map[string]string)
	if rawEntries, err := srcView.ReadDir("units"); err == nil {
		for _, e := range selectDualEntries(rawEntries, ".fbi") {
			if isArchiveProvider(e.Source) {
				stem := stripExt(path.Base(e.Path), ".fbi", ".lua")
				out[cleanLogicalPath("units/"+strings.ToLower(stem)+".lua")] = e.Source.ProviderID()
			}
		}
	}
	if factions, err := content.DiscoverFactions(srcView); err == nil {
		frags := [][2]string{
			{"sidedata.lua", "sidedata.tdf"},
			{"moveinfo.lua", "moveinfo.tdf"},
			{"sound.lua", "sound.tdf"},
			{"weapons.lua", "weapons.tdf"},
			{"damage.lua", "damage.tdf"},
			{"download.lua", "download.tdf"},
		}
		for _, f := range factions {
			for _, fr := range frags {
				_, chosenInfo, _, found := resolveDualFile(srcView, f.Dir+"/"+fr[0], f.Dir+"/"+fr[1])
				if found && isArchiveProvider(chosenInfo.Source) {
					out[cleanLogicalPath(f.Dir+"/"+fr[0])] = chosenInfo.Source.ProviderID()
				}
			}
		}
	}
	return out
}

func runVerify(srcView vfs.FSOps, outDir string, limits content.Limits, lang string, sel *selectorSet, rep *exportReport) error {
	outFS := vfs.New()
	defer outFS.Close()
	if err := outFS.MountDirectory(outDir, outOverlayPriority); err != nil {
		return fmt.Errorf("nanolathe: verify: mounting exported output %s: %w", outDir, err)
	}

	var baseView vfs.FSOps
	if sel.isFull() {
		extraDeps := make(map[string]bool)
		if rep != nil {
			for _, p := range rep.ExportedFiles {
				extraDeps[cleanLogicalPath(p)] = true
			}
		}
		baseView = &maskedConvertibleFS{inner: srcView, extraDeps: extraDeps}
	} else {
		baseView = srcView
	}
	var archiveProviders map[string]string
	if rep != nil && rep.ArchiveProviders != nil {
		archiveProviders = rep.ArchiveProviders
	} else {
		archiveProviders = buildArchiveProvidersFromSource(srcView)
	}
	var topFS overlayTopFS = outFS
	if rep != nil && (rep.recorded != nil || len(rep.ExportedFiles) > 0 || rep.WroteManifest) {
		topFS = newScopedOutFS(outFS, rep)
	}
	dstView := &overlayFSOps{top: topFS, base: baseView, archiveProviders: archiveProviders}

	if rep != nil && rep.WroteModernAI {
		info, err := dstView.Stat("gamedata/modern_ai.lua")
		if err != nil {
			return fmt.Errorf("nanolathe: verify: exported gamedata/modern_ai.lua missing in overlay: %w", err)
		}
		if info.Source.Priority != outOverlayPriority {
			return fmt.Errorf("nanolathe: verify: gamedata/modern_ai.lua was shadowed by priority %d (%s)", info.Source.Priority, info.Source.ProviderID())
		}
	}

	if rep != nil && !sel.isFull() {
		for _, logical := range rep.ExportedFiles {
			info, err := dstView.Stat(logical)
			if err != nil {
				return fmt.Errorf("nanolathe: verify: exported file %s missing in overlay: %w", logical, err)
			}
			if info.Source.Priority != outOverlayPriority {
				return fmt.Errorf("nanolathe: verify: exported file %s was shadowed by priority %d (%s)", logical, info.Source.Priority, info.Source.ProviderID())
			}
			lp := cleanLogicalPath(logical)
			if strings.HasPrefix(lp, "scripts/") && strings.HasSuffix(lp, ".bos") && !strings.Contains(strings.TrimPrefix(lp, "scripts/"), "/") {
				unitKey := stripExt(path.Base(lp), ".bos")
				res := content.ResolveUnitScript(dstView, unitKey)
				if !res.Found || !res.IsBOS || res.Info.Source.Priority != outOverlayPriority {
					return fmt.Errorf("nanolathe: verify: exported script %s did not win script resolution (got path=%s isBOS=%v priority=%d)",
						logical, res.LogicalPath, res.IsBOS, res.Info.Source.Priority)
				}
			}
		}
	}

	srcCat, err := content.CompileWithOptions(srcView, content.Options{Limits: limits})
	if err != nil {
		return fmt.Errorf("nanolathe: verify: compiling source catalog failed: %w", err)
	}
	dstCat, err := content.CompileWithOptions(dstView, content.Options{Limits: limits})
	if err != nil {
		return fmt.Errorf("nanolathe: verify: compiling exported overlay catalog failed: %w", err)
	}

	var srcTr, dstTr gui.CaptionTranslator
	if lang != "" {
		st, err := content.LoadTranslationTable(srcView, lang)
		if err != nil {
			return fmt.Errorf("nanolathe: verify: loading source translation %q: %w", lang, err)
		}
		dt, err := content.LoadTranslationTable(dstView, lang)
		if err != nil {
			return fmt.Errorf("nanolathe: verify: loading exported translation %q: %w", lang, err)
		}
		if (st == nil) != (dt == nil) {
			return fmt.Errorf("nanolathe: verify: translation table %q presence mismatch (%v vs %v)", lang, st != nil, dt != nil)
		}
		if st != nil {
			srcTr = st
		}
		if dt != nil {
			dstTr = dt
		}
	}

	checkedScripts, err := compareUnitsAndPrograms(srcView, dstView, srcCat, dstCat, lang)
	if err != nil {
		return err
	}
	if rep != nil {
		for _, logical := range rep.ExportedFiles {
			lp := cleanLogicalPath(logical)
			if !strings.HasPrefix(lp, "scripts/") || !strings.HasSuffix(lp, ".bos") {
				continue
			}
			rel := strings.TrimPrefix(lp, "scripts/")
			if strings.Contains(rel, "/") {
				continue
			}
			unitKey := content.CanonicalKey(stripExt(rel, ".bos"))
			if unitKey == "" || checkedScripts[unitKey] {
				continue
			}
			checkedScripts[unitKey] = true
			sProg, _, _, sFound, sErr := content.LoadUnitScript(srcView, unitKey)
			if sFound && sErr != nil {
				return sErr
			}
			dProg, _, _, dFound, dErr := content.LoadUnitScript(dstView, unitKey)
			if dFound && dErr != nil {
				return dErr
			}
			if (sProg == nil) != (dProg == nil) {
				return fmt.Errorf("nanolathe: verify cob.Program %q: nilness mismatch (%v vs %v)", unitKey, sProg != nil, dProg != nil)
			}
			if sProg != nil {
				if err := compareProgram(unitKey, sProg, dProg); err != nil {
					return err
				}
			}
		}
	}
	if err := compareWeapons(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareFeatures(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareMovement(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareSides(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareSoundsAndAliases(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareBuildMenusAndDownloads(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareAIProfiles(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareModernAI(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareBattleTablesAndRoster(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareTranslationsAndHelp(srcView, dstView); err != nil {
		return err
	}
	if err := compareCampaignsAndUseOnly(srcView, dstView); err != nil {
		return err
	}
	if err := compareMaps(srcView, dstView, srcCat, dstCat); err != nil {
		return err
	}
	if err := compareGUIs(srcView, dstView, srcTr, dstTr); err != nil {
		return err
	}
	return nil
}

func compareMaps(srcView, dstView vfs.FSOps, srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Maps) != len(dstCat.Maps) {
		return fmt.Errorf("nanolathe: verify: map count mismatch (%d vs %d)", len(srcCat.Maps), len(dstCat.Maps))
	}
	for k, sm := range srcCat.Maps {
		dm := dstCat.Maps[k]
		if dm == nil || sm.Hash != dm.Hash {
			return fmt.Errorf("nanolathe: verify: map %q hash mismatch", k)
		}
	}
	entries, err := srcView.ReadDir("maps")
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: verify: listing source maps/: %w", err)
	}
	for _, e := range formats.SelectOTAEntries(entries, false) {
		stem := stripExt(path.Base(e.Path), ".ota", ".lua")
		probe := "maps/" + stem + ".ota"
		sOTA, sErr := formats.LoadOTAFile(srcView, probe)
		dOTA, dErr := formats.LoadOTAFile(dstView, probe)
		if (sErr == nil) != (dErr == nil) || errors.Is(sErr, formats.ErrMissingOTAHeader) != errors.Is(dErr, formats.ErrMissingOTAHeader) {
			return fmt.Errorf("nanolathe: verify map %s: load error mismatch (%v vs %v)", probe, sErr, dErr)
		}
		if sErr != nil {
			continue
		}
		if sOTA.MissionName != dOTA.MissionName || sOTA.MissionDescription != dOTA.MissionDescription ||
			sOTA.Memory != dOTA.Memory || sOTA.NumPlayers != dOTA.NumPlayers || sOTA.Size != dOTA.Size ||
			len(sOTA.Schemas) != len(dOTA.Schemas) {
			return fmt.Errorf("nanolathe: verify map %s: OTA summary mismatch", probe)
		}
		if !reflect.DeepEqual(mission.DecodeMissionGlobals(sOTA.Global), mission.DecodeMissionGlobals(dOTA.Global)) {
			return fmt.Errorf("nanolathe: verify map %s: MissionGlobals mismatch", probe)
		}
		if !reflect.DeepEqual(mission.DecodeWindBounds(sOTA.Global), mission.DecodeWindBounds(dOTA.Global)) {
			return fmt.Errorf("nanolathe: verify map %s: WindBounds mismatch", probe)
		}
		if mission.DecodeUseOnlyUnits(sOTA.Global) != mission.DecodeUseOnlyUnits(dOTA.Global) {
			return fmt.Errorf("nanolathe: verify map %s: UseOnlyUnits mismatch", probe)
		}
		sVic, sDef := mission.DecodeTriggers(sOTA.Global)
		dVic, dDef := mission.DecodeTriggers(dOTA.Global)
		if !reflect.DeepEqual(sVic, dVic) || !reflect.DeepEqual(sDef, dDef) {
			return fmt.Errorf("nanolathe: verify map %s: Triggers mismatch", probe)
		}
		for i := range sOTA.Schemas {
			ss, ds := sOTA.Schemas[i].Section, dOTA.Schemas[i].Section
			if !reflect.DeepEqual(mission.DecodeUnitPlacements(ss), mission.DecodeUnitPlacements(ds)) {
				return fmt.Errorf("nanolathe: verify map %s schema %d: UnitPlacements mismatch", probe, i)
			}
			if !reflect.DeepEqual(mission.DecodeSpecials(ss), mission.DecodeSpecials(ds)) {
				return fmt.Errorf("nanolathe: verify map %s schema %d: Specials mismatch", probe, i)
			}
			if !reflect.DeepEqual(mission.DecodeFeaturePlacements(ss), mission.DecodeFeaturePlacements(ds)) {
				return fmt.Errorf("nanolathe: verify map %s schema %d: FeaturePlacements mismatch", probe, i)
			}
		}
	}
	return nil
}

func compareGUIs(srcView, dstView vfs.FSOps, srcTr, dstTr gui.CaptionTranslator) error {
	entries, err := srcView.ReadDir("guis")
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: verify: listing source guis/: %w", err)
	}
	selected := selectDualEntries(entries, ".gui")
	for _, e := range selected {
		stem := stripExt(path.Base(e.Path), ".gui", ".lua")
		logical := "guis/" + strings.ToLower(stem) + ".gui"
		sHas := formats.HasNonEmptyGUIFile(srcView, logical)
		dHas := formats.HasNonEmptyGUIFile(dstView, logical)
		if sHas != dHas {
			return fmt.Errorf("nanolathe: verify GUI %s: non-empty presence mismatch (%v vs %v)", logical, sHas, dHas)
		}
		if !sHas {
			continue
		}
		sWin, sErr := gui.LoadWithTranslation(srcView, logical, srcTr)
		dWin, dErr := gui.LoadWithTranslation(dstView, logical, dstTr)
		if (sErr == nil) != (dErr == nil) {
			return fmt.Errorf("nanolathe: verify GUI %s: load error mismatch (src=%v dst=%v)", logical, sErr, dErr)
		}
		if sErr != nil {
			continue
		}
		if !reflect.DeepEqual(sWin, dWin) {
			return fmt.Errorf("nanolathe: verify GUI %s: compiled Window mismatch between source and Lua export", logical)
		}
	}
	return nil
}

func compareBattleTablesAndRoster(srcCat, dstCat *content.Catalog) error {
	if (srcCat.LOS == nil) != (dstCat.LOS == nil) {
		return fmt.Errorf("nanolathe: verify LOS presence mismatch (%v vs %v)", srcCat.LOS != nil, dstCat.LOS != nil)
	}
	if srcCat.LOS != nil && srcCat.LOS.Hash != dstCat.LOS.Hash {
		return fmt.Errorf("nanolathe: verify LOS hash mismatch (%s vs %s)", srcCat.LOS.Hash, dstCat.LOS.Hash)
	}
	if (srcCat.Meteor == nil) != (dstCat.Meteor == nil) {
		return fmt.Errorf("nanolathe: verify Meteor presence mismatch (%v vs %v)", srcCat.Meteor != nil, dstCat.Meteor != nil)
	}
	if srcCat.Meteor != nil && srcCat.Meteor.Hash != dstCat.Meteor.Hash {
		return fmt.Errorf("nanolathe: verify Meteor hash mismatch (%s vs %s)", srcCat.Meteor.Hash, dstCat.Meteor.Hash)
	}
	if !reflect.DeepEqual(srcCat.SurvivalRoster, dstCat.SurvivalRoster) {
		return fmt.Errorf("nanolathe: verify SurvivalRoster mismatch (%+v vs %+v)", srcCat.SurvivalRoster, dstCat.SurvivalRoster)
	}
	return nil
}

func compareTranslationsAndHelp(srcView, dstView vfs.FSOps) error {
	for _, lang := range []string{"english", "german", "french", "italian", "spanish", "piglatin"} {
		st, err := content.LoadTranslationTable(srcView, lang)
		if err != nil {
			return fmt.Errorf("nanolathe: verify source translation %q: %w", lang, err)
		}
		dt, err := content.LoadTranslationTable(dstView, lang)
		if err != nil {
			return fmt.Errorf("nanolathe: verify exported translation %q: %w", lang, err)
		}
		if !reflect.DeepEqual(st, dt) {
			return fmt.Errorf("nanolathe: verify translation table %q mismatch", lang)
		}
	}
	sHelp, sPres, err := content.LoadHelpLines(srcView)
	if err != nil {
		return fmt.Errorf("nanolathe: verify source help lines: %w", err)
	}
	dHelp, dPres, err := content.LoadHelpLines(dstView)
	if err != nil {
		return fmt.Errorf("nanolathe: verify exported help lines: %w", err)
	}
	if sPres != dPres || !maps.Equal(sHelp, dHelp) {
		return fmt.Errorf("nanolathe: verify help lines mismatch (present %v vs %v)", sPres, dPres)
	}
	return nil
}

func compareCampaignsAndUseOnly(srcView, dstView vfs.FSOps) error {
	sCamps, err := mission.Discover(srcView)
	if err != nil {
		return fmt.Errorf("nanolathe: verify source campaigns: %w", err)
	}
	dCamps, err := mission.Discover(dstView)
	if err != nil {
		return fmt.Errorf("nanolathe: verify exported campaigns: %w", err)
	}
	if len(sCamps) != len(dCamps) {
		return fmt.Errorf("nanolathe: verify campaign count mismatch (%d vs %d)", len(sCamps), len(dCamps))
	}
	dByStem := make(map[string]mission.Campaign, len(dCamps))
	for _, dc := range dCamps {
		dByStem[content.CanonicalKey(dc.Name)] = dc
	}
	for _, sc := range sCamps {
		dc, ok := dByStem[content.CanonicalKey(sc.Name)]
		if !ok {
			return fmt.Errorf("nanolathe: verify missing exported campaign %q", sc.Name)
		}
		if sc.Name != dc.Name || len(sc.Missions) != len(dc.Missions) {
			return fmt.Errorf("nanolathe: verify campaign %q metadata/mission count mismatch (%q/%d vs %q/%d)",
				sc.Name, sc.Name, len(sc.Missions), dc.Name, len(dc.Missions))
		}
		var sSide, dSide string
		if sc.Document != nil && sc.Document.Root != nil {
			if h := sc.Document.Root.Section("HEADER"); h != nil {
				sSide, _ = h.StringValue("campaignside", "")
			}
		}
		if dc.Document != nil && dc.Document.Root != nil {
			if h := dc.Document.Root.Section("HEADER"); h != nil {
				dSide, _ = h.StringValue("campaignside", "")
			}
		}
		if sSide != dSide {
			return fmt.Errorf("nanolathe: verify campaign %q side mismatch (%q vs %q)", sc.Name, sSide, dSide)
		}
		for i := range sc.Missions {
			sm, dm := sc.Missions[i], dc.Missions[i]
			if sm.Index != dm.Index || sm.Name != dm.Name || sm.MissionFile != dm.MissionFile {
				return fmt.Errorf("nanolathe: verify campaign %q mission %d mismatch (%+v vs %+v)", sc.Name, i, sm, dm)
			}
		}
	}

	uEntries, err := srcView.ReadDir("camps/useonly")
	if err != nil && !errors.Is(err, vfs.ErrNotFound) {
		return fmt.Errorf("nanolathe: verify listing source camps/useonly: %w", err)
	}
	for _, e := range selectDualEntries(uEntries, ".tdf") {
		stem := stripExt(path.Base(e.Path), ".tdf", ".lua")
		probe := "camps/useonly/" + stem + ".tdf"
		sNames, sPres, sErr := mission.LoadUseOnlyNames(srcView, probe)
		if sErr != nil {
			return sErr
		}
		dNames, dPres, dErr := mission.LoadUseOnlyNames(dstView, probe)
		if dErr != nil {
			return dErr
		}
		if sPres != dPres || !slices.Equal(sNames, dNames) {
			return fmt.Errorf("nanolathe: verify useonly %s mismatch (present %v vs %v, len %d vs %d)", probe, sPres, dPres, len(sNames), len(dNames))
		}
	}
	return nil
}

// verifyStandaloneBase mounts outDir on its own with no source fallback and
// verifies that the unpacked Lua + BOS + binary asset directory compiles an
// identical catalog, map set, SimArt table, and campaign list.
func verifyStandaloneBase(srcView vfs.FSOps, outDir string, limits content.Limits, lang string) error {
	standaloneFS := vfs.New()
	defer standaloneFS.Close()
	if err := standaloneFS.MountGameDirectory(outDir); err != nil {
		return fmt.Errorf("nanolathe: standalone verify: mounting %s: %w", outDir, err)
	}

	srcCat, err := content.CompileWithOptions(srcView, content.Options{Limits: limits})
	if err != nil {
		return fmt.Errorf("nanolathe: standalone verify: compiling source catalog: %w", err)
	}
	dstCat, err := content.CompileWithOptions(standaloneFS, content.Options{Limits: limits})
	if err != nil {
		return fmt.Errorf("nanolathe: standalone verify: compiling standalone catalog from %s: %w", outDir, err)
	}

	if _, err := compareUnitsAndPrograms(srcView, standaloneFS, srcCat, dstCat, lang); err != nil {
		return err
	}
	if err := compareWeapons(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareFeatures(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareMovement(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareSides(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareSoundsAndAliases(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareBuildMenusAndDownloads(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareAIProfiles(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareModernAI(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareBattleTablesAndRoster(srcCat, dstCat); err != nil {
		return err
	}
	if err := compareTranslationsAndHelp(srcView, standaloneFS); err != nil {
		return err
	}
	if err := compareCampaignsAndUseOnly(srcView, standaloneFS); err != nil {
		return err
	}
	if err := compareGUIs(srcView, standaloneFS, nil, nil); err != nil {
		return err
	}
	if err := compareMaps(srcView, standaloneFS, srcCat, dstCat); err != nil {
		return err
	}
	srcArt := content.CompileSimArt(srcView, srcCat)
	dstArt := content.CompileSimArt(standaloneFS, dstCat)
	if len(srcArt.Diagnostics()) != len(dstArt.Diagnostics()) {
		return fmt.Errorf("nanolathe: standalone verify: SimArt diagnostics count mismatch (%d vs %d)", len(srcArt.Diagnostics()), len(dstArt.Diagnostics()))
	}
	srcCamps, srcCampErr := mission.Discover(srcView)
	dstCamps, dstCampErr := mission.Discover(standaloneFS)
	if (srcCampErr == nil) != (dstCampErr == nil) {
		return fmt.Errorf("nanolathe: standalone verify: campaign discovery error mismatch (%v vs %v)", srcCampErr, dstCampErr)
	}
	if srcCampErr == nil && len(srcCamps) != len(dstCamps) {
		return fmt.Errorf("nanolathe: standalone verify: campaign count mismatch (%d vs %d)", len(srcCamps), len(dstCamps))
	}
	return nil
}

func compareWeaponLink(field string, a, b *content.WeaponDef) error {
	if (a == nil) != (b == nil) {
		return fmt.Errorf("%s nilness mismatch (%v vs %v)", field, a != nil, b != nil)
	}
	if a == nil {
		return nil
	}
	if a.CanonicalKey != b.CanonicalKey || a.ID != b.ID {
		return fmt.Errorf("%s mismatch: (%s, id=%d) vs (%s, id=%d)", field, a.CanonicalKey, a.ID, b.CanonicalKey, b.ID)
	}
	return nil
}

func compareUnitsAndPrograms(srcView, dstView vfs.FSOps, srcCat, dstCat *content.Catalog, lang string) (map[string]bool, error) {
	srcRecs := srcCat.UnitRecords()
	dstRecs := dstCat.UnitRecords()
	if len(srcRecs) != len(dstRecs) {
		return nil, fmt.Errorf("nanolathe: verify UnitDef: record count %d vs %d", len(srcRecs), len(dstRecs))
	}
	if len(srcCat.Units) != len(dstCat.Units) {
		return nil, fmt.Errorf("nanolathe: verify UnitDef: map len %d vs %d", len(srcCat.Units), len(dstCat.Units))
	}
	for k := range srcCat.Units {
		su, du := srcCat.Units[k], dstCat.Units[k]
		if du == nil || su.UnitDefID != du.UnitDefID {
			return nil, fmt.Errorf("nanolathe: verify UnitDef: map key %q mismatch (%v vs %v)", k, su, du)
		}
	}

	checkedScripts := make(map[string]bool, len(srcRecs))
	for i := range srcRecs {
		su, du := srcRecs[i], dstRecs[i]
		if su.UnitDefID != du.UnitDefID || su.CanonicalKey != du.CanonicalKey || su.Hash != du.Hash {
			return nil, fmt.Errorf("nanolathe: verify UnitDef[%d] (%s): identity/hash mismatch (%s vs %s)", i, su.UnitName, su.Hash, du.Hash)
		}
		if su.Name != du.Name || su.Description != du.Description || su.Side != du.Side ||
			su.ObjectName != du.ObjectName || su.Category != du.Category ||
			su.SoundCategory != du.SoundCategory || su.Corpse != du.Corpse ||
			su.MovementClass != du.MovementClass || su.MobilityDomain != du.MobilityDomain ||
			su.DiscoveryOnly != du.DiscoveryOnly || su.ModelTop != du.ModelTop ||
			su.ModelTopFixed != du.ModelTopFixed || su.BuildPageCount != du.BuildPageCount ||
			su.HasPageZeroGUI != du.HasPageZeroGUI || su.LimitEnabled != du.LimitEnabled ||
			su.Limit != du.Limit || su.UnitLimit != du.UnitLimit || su.BuilderSpeed != du.BuilderSpeed ||
			su.NanolatheInfector != du.NanolatheInfector {
			return nil, fmt.Errorf("nanolathe: verify UnitDef %q: field mismatch", su.UnitName)
		}
		if !mapsEqualStr(su.Unknown, du.Unknown) {
			return nil, fmt.Errorf("nanolathe: verify UnitDef %q: Unknown mismatch:\n  src=%v\n  dst=%v", su.UnitName, su.Unknown, du.Unknown)
		}
		if lang != "" {
			for _, suffix := range []string{"name", "description"} {
				lk := strings.ToLower(lang + suffix)
				if lookupFoldedMap(su.Unknown, lk) != lookupFoldedMap(du.Unknown, lk) {
					return nil, fmt.Errorf("nanolathe: verify UnitDef %q: %s mismatch", su.UnitName, lk)
				}
			}
		}
		for _, pair := range []struct {
			name string
			a, b *content.WeaponDef
		}{
			{"Weapon1Def", su.Weapon1Def, du.Weapon1Def},
			{"Weapon2Def", su.Weapon2Def, du.Weapon2Def},
			{"Weapon3Def", su.Weapon3Def, du.Weapon3Def},
			{"ExplodeAsDef", su.ExplodeAsDef, du.ExplodeAsDef},
			{"SelfDestructAsDef", su.SelfDestructAsDef, du.SelfDestructAsDef},
			{"TransportedExplodeAsDef", su.TransportedExplodeAsDef, du.TransportedExplodeAsDef},
			{"TransportedSelfDestructAsDef", su.TransportedSelfDestructAsDef, du.TransportedSelfDestructAsDef},
		} {
			if err := compareWeaponLink(pair.name, pair.a, pair.b); err != nil {
				return nil, fmt.Errorf("nanolathe: verify UnitDef %q: %w", su.UnitName, err)
			}
		}

		// Type 10: cob.Program parity.
		if su.Script == nil || du.Script == nil {
			if _, _, _, srcFound, srcErr := content.LoadUnitScript(srcView, su.UnitName); srcFound && srcErr != nil {
				return nil, srcErr
			}
			if _, _, _, dstFound, dstErr := content.LoadUnitScript(dstView, du.UnitName); dstFound && dstErr != nil {
				return nil, dstErr
			}
		}
		if (su.Script == nil) != (du.Script == nil) {
			return nil, fmt.Errorf("nanolathe: verify cob.Program %q: nilness mismatch (%v vs %v)", su.UnitName, su.Script != nil, du.Script != nil)
		}
		if su.Script != nil {
			if err := compareProgram(su.UnitName, su.Script, du.Script); err != nil {
				return nil, err
			}
		}
		checkedScripts[content.CanonicalKey(su.UnitName)] = true
	}
	return checkedScripts, nil
}

func lookupFoldedMap(m map[string]string, foldedKey string) string {
	for k, v := range m {
		if strings.ToLower(k) == foldedKey {
			return v
		}
	}
	return ""
}

func mapsEqualStr(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va != vb {
			return false
		}
	}
	return true
}

func compareWeapons(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Weapons) != len(dstCat.Weapons) {
		return fmt.Errorf("nanolathe: verify WeaponDef: count %d vs %d", len(srcCat.Weapons), len(dstCat.Weapons))
	}
	keys := make([]string, 0, len(srcCat.Weapons))
	for k := range srcCat.Weapons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sw, dw := srcCat.Weapons[k], dstCat.Weapons[k]
		if dw == nil {
			return fmt.Errorf("nanolathe: verify WeaponDef: missing %q in exported catalog", k)
		}
		if sw.Hash != dw.Hash || sw.ActiveByte() != dw.ActiveByte() {
			return fmt.Errorf("nanolathe: verify WeaponDef %q: hash/activeByte mismatch (hash %s vs %s, active %d vs %d)",
				k, sw.Hash, dw.Hash, sw.ActiveByte(), dw.ActiveByte())
		}
		if !slices.Equal(sw.DamageKeysSorted(), dw.DamageKeysSorted()) {
			return fmt.Errorf("nanolathe: verify WeaponDef %q: damage order mismatch (%v vs %v)",
				k, sw.DamageKeysSorted(), dw.DamageKeysSorted())
		}
		if len(sw.Damage) != len(dw.Damage) {
			return fmt.Errorf("nanolathe: verify WeaponDef %q: damage len mismatch", k)
		}
		for dk, dv := range sw.Damage {
			if dwv, ok := dw.Damage[dk]; !ok || dv != dwv {
				return fmt.Errorf("nanolathe: verify WeaponDef %q: damage[%q] = %d vs %d", k, dk, dv, dwv)
			}
		}
		if !mapsEqualStr(sw.Unknown, dw.Unknown) {
			return fmt.Errorf("nanolathe: verify WeaponDef %q: Unknown mismatch", k)
		}
	}
	sr := srcCat.WeaponRecordsByID()
	dr := dstCat.WeaponRecordsByID()
	if len(sr) != len(dr) {
		return fmt.Errorf("nanolathe: verify WeaponDef: WeaponRecordsByID len %d vs %d", len(sr), len(dr))
	}
	for i := range sr {
		if (sr[i] == nil) != (dr[i] == nil) {
			return fmt.Errorf("nanolathe: verify WeaponDef: slot %d nilness mismatch", i)
		}
		if sr[i] != nil && (sr[i].CanonicalKey != dr[i].CanonicalKey || sr[i].Hash != dr[i].Hash) {
			return fmt.Errorf("nanolathe: verify WeaponDef: slot %d mismatch (%s vs %s)", i, sr[i].CanonicalKey, dr[i].CanonicalKey)
		}
	}
	if !slices.Equal(srcCat.WeaponSoundPaths, dstCat.WeaponSoundPaths) {
		return fmt.Errorf("nanolathe: verify WeaponDef: WeaponSoundPaths mismatch (%d vs %d)", len(srcCat.WeaponSoundPaths), len(dstCat.WeaponSoundPaths))
	}
	sDup := srcCat.WeaponDuplicates()
	dDup := dstCat.WeaponDuplicates()
	if len(sDup) != len(dDup) {
		return fmt.Errorf("nanolathe: verify WeaponDef: WeaponDuplicates len %d vs %d", len(sDup), len(dDup))
	}
	for i := range sDup {
		if sDup[i].ID != dDup[i].ID || sDup[i].Winner != dDup[i].Winner || !slices.Equal(sDup[i].Keys, dDup[i].Keys) {
			return fmt.Errorf("nanolathe: verify WeaponDef: WeaponDuplicates[%d] mismatch (%+v vs %+v)", i, sDup[i], dDup[i])
		}
	}
	if len(srcCat.FactionDamage) != len(dstCat.FactionDamage) {
		return fmt.Errorf("nanolathe: verify WeaponDef: FactionDamage len %d vs %d", len(srcCat.FactionDamage), len(dstCat.FactionDamage))
	}
	for i := range srcCat.FactionDamage {
		sf, df := srcCat.FactionDamage[i], dstCat.FactionDamage[i]
		if sf.Weapon != df.Weapon || sf.Unit != df.Unit || sf.Damage != df.Damage {
			return fmt.Errorf("nanolathe: verify WeaponDef: FactionDamage[%d] mismatch (%+v vs %+v)", i, sf, df)
		}
	}
	return nil
}

func compareFeatures(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Features) != len(dstCat.Features) {
		return fmt.Errorf("nanolathe: verify FeatureDef: count %d vs %d", len(srcCat.Features), len(dstCat.Features))
	}
	keys := make([]string, 0, len(srcCat.Features))
	for k := range srcCat.Features {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sf, df := srcCat.Features[k], dstCat.Features[k]
		if df == nil || sf.Hash != df.Hash {
			return fmt.Errorf("nanolathe: verify FeatureDef %q: mismatch", k)
		}
		if !mapsEqualStr(sf.Unknown, df.Unknown) {
			return fmt.Errorf("nanolathe: verify FeatureDef %q: Unknown mismatch", k)
		}
		for _, pair := range []struct {
			name string
			a, b *content.FeatureDef
		}{
			{"FeatureDeadDef", sf.FeatureDeadDef, df.FeatureDeadDef},
			{"FeatureReclamateDef", sf.FeatureReclamateDef, df.FeatureReclamateDef},
			{"FeatureBurntDef", sf.FeatureBurntDef, df.FeatureBurntDef},
		} {
			if (pair.a == nil) != (pair.b == nil) {
				return fmt.Errorf("nanolathe: verify FeatureDef %q: %s nilness mismatch", k, pair.name)
			}
			if pair.a != nil && pair.a.CanonicalKey != pair.b.CanonicalKey {
				return fmt.Errorf("nanolathe: verify FeatureDef %q: %s key %q vs %q", k, pair.name, pair.a.CanonicalKey, pair.b.CanonicalKey)
			}
		}
	}
	return nil
}

func compareMovement(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Movement) != len(dstCat.Movement) {
		return fmt.Errorf("nanolathe: verify MovementClass: count %d vs %d", len(srcCat.Movement), len(dstCat.Movement))
	}
	for k, sm := range srcCat.Movement {
		dm := dstCat.Movement[k]
		if dm == nil || sm.Hash != dm.Hash {
			return fmt.Errorf("nanolathe: verify MovementClass %q: mismatch", k)
		}
	}
	return nil
}

func compareSides(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Sides) != len(dstCat.Sides) {
		return fmt.Errorf("nanolathe: verify SideDef: count %d vs %d", len(srcCat.Sides), len(dstCat.Sides))
	}
	for i := range srcCat.Sides {
		ss, ds := srcCat.Sides[i], dstCat.Sides[i]
		if (ss == nil) != (ds == nil) {
			return fmt.Errorf("nanolathe: verify SideDef[%d]: nilness mismatch", i)
		}
		if ss == nil {
			continue
		}
		if ss.Hash != ds.Hash || len(ss.Anchors) != len(ds.Anchors) {
			return fmt.Errorf("nanolathe: verify SideDef[%d] (%s): hash/anchors mismatch", i, ss.Name)
		}
		for ak, ar := range ss.Anchors {
			dr, ok := ds.Anchors[ak]
			if !ok || ar != dr {
				return fmt.Errorf("nanolathe: verify SideDef[%d] (%s): anchor %q %+v vs %+v", i, ss.Name, ak, ar, dr)
			}
		}
	}
	return nil
}

func compareSoundsAndAliases(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.Sounds) != len(dstCat.Sounds) {
		return fmt.Errorf("nanolathe: verify SoundCategory: count %d vs %d", len(srcCat.Sounds), len(dstCat.Sounds))
	}
	for k, sc := range srcCat.Sounds {
		dc := dstCat.Sounds[k]
		if dc == nil || sc.Hash != dc.Hash || sc.Name != dc.Name {
			return fmt.Errorf("nanolathe: verify SoundCategory %q: mismatch", k)
		}
		for slot := 0; slot < len(sc.Slots); slot++ {
			a, b := sc.Slots[slot], dc.Slots[slot]
			if a.Key != b.Key || a.Priority != b.Priority || a.Cooldown != b.Cooldown ||
				!slices.Equal(a.Variants, b.Variants) || !slices.Equal(a.Captions, b.Captions) {
				return fmt.Errorf("nanolathe: verify SoundCategory %q slot %d: mismatch", k, slot)
			}
		}
	}
	if len(srcCat.SoundCategoryOrder) != len(dstCat.SoundCategoryOrder) {
		return fmt.Errorf("nanolathe: verify SoundCategoryOrder: len %d vs %d", len(srcCat.SoundCategoryOrder), len(dstCat.SoundCategoryOrder))
	}
	for i := range srcCat.SoundCategoryOrder {
		if srcCat.SoundCategoryOrder[i].CanonicalKey != dstCat.SoundCategoryOrder[i].CanonicalKey {
			return fmt.Errorf("nanolathe: verify SoundCategoryOrder[%d]: %q vs %q", i, srcCat.SoundCategoryOrder[i].CanonicalKey, dstCat.SoundCategoryOrder[i].CanonicalKey)
		}
	}
	if len(srcCat.Aliases) != len(dstCat.Aliases) {
		return fmt.Errorf("nanolathe: verify SoundAlias: count %d vs %d", len(srcCat.Aliases), len(dstCat.Aliases))
	}
	for k, sa := range srcCat.Aliases {
		da := dstCat.Aliases[k]
		if da == nil || sa.Hash != da.Hash || sa.Alias != da.Alias || sa.Sound != da.Sound {
			return fmt.Errorf("nanolathe: verify SoundAlias %q: mismatch", k)
		}
	}
	if len(srcCat.AliasOrder) != len(dstCat.AliasOrder) {
		return fmt.Errorf("nanolathe: verify AliasOrder: len %d vs %d", len(srcCat.AliasOrder), len(dstCat.AliasOrder))
	}
	for i := range srcCat.AliasOrder {
		if srcCat.AliasOrder[i].CanonicalKey != dstCat.AliasOrder[i].CanonicalKey {
			return fmt.Errorf("nanolathe: verify AliasOrder[%d]: %q vs %q", i, srcCat.AliasOrder[i].CanonicalKey, dstCat.AliasOrder[i].CanonicalKey)
		}
	}
	return nil
}

func placementParityKey(p content.DownloadMenuPlacement) string {
	lp := cleanLogicalPath(p.Provenance.LogicalPath)
	if strings.HasPrefix(lp, "factions/") {
		stem := stripExt(lp, ".tdf", ".lua")
		return fmt.Sprintf("faction:%s:%d", stem, p.ItemOrder)
	}
	stem := stripExt(path.Base(lp), ".tdf", ".lua")
	return fmt.Sprintf("dl:%s:%d", stem, p.ItemOrder)
}

func compareBuildMenusAndDownloads(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.BuildMenus) != len(dstCat.BuildMenus) {
		return fmt.Errorf("nanolathe: verify BuildMenuPage: count %d vs %d", len(srcCat.BuildMenus), len(dstCat.BuildMenus))
	}
	for k, sm := range srcCat.BuildMenus {
		dm := dstCat.BuildMenus[k]
		if dm == nil {
			return fmt.Errorf("nanolathe: verify BuildMenuPage %q: missing in exported catalog", k)
		}
		if sm.CanonicalKey != dm.CanonicalKey || sm.Builder != dm.Builder ||
			sm.BaseButtonCount != dm.BaseButtonCount || sm.Hash != dm.Hash ||
			!slices.Equal(sm.Buttons, dm.Buttons) ||
			!slices.Equal(sm.AuthoredButtons, dm.AuthoredButtons) ||
			!slices.Equal(sm.InstalledProducts, dm.InstalledProducts) {
			return fmt.Errorf("nanolathe: verify BuildMenuPage %q: mismatch (hash %s vs %s, base %d vs %d, buttons %v vs %v)",
				k, sm.Hash, dm.Hash, sm.BaseButtonCount, dm.BaseButtonCount, sm.Buttons, dm.Buttons)
		}
	}

	if len(srcCat.DownloadPlacements) != len(dstCat.DownloadPlacements) {
		return fmt.Errorf("nanolathe: verify DownloadMenuPlacement: count %d vs %d", len(srcCat.DownloadPlacements), len(dstCat.DownloadPlacements))
	}
	// RetailReadDir returns loose directory entries in alphabetical order while HPI
	// archives use archive directory order; match placements cleanly by (stem, ItemOrder).
	dstMap := make(map[string]content.DownloadMenuPlacement, len(dstCat.DownloadPlacements))
	for _, dp := range dstCat.DownloadPlacements {
		pk := placementParityKey(dp)
		if _, dup := dstMap[pk]; dup {
			return fmt.Errorf("nanolathe: verify DownloadMenuPlacement: duplicate placement key %q", pk)
		}
		dstMap[pk] = dp
	}
	for _, sp := range srcCat.DownloadPlacements {
		pk := placementParityKey(sp)
		dp, ok := dstMap[pk]
		if !ok {
			return fmt.Errorf("nanolathe: verify DownloadMenuPlacement: missing %q in exported catalog", pk)
		}
		if content.CanonicalKey(sp.Builder) != content.CanonicalKey(dp.Builder) ||
			sp.Builder != dp.Builder ||
			sp.Menu != dp.Menu || sp.Button != dp.Button ||
			content.CanonicalKey(sp.Product) != content.CanonicalKey(dp.Product) ||
			sp.Product != dp.Product ||
			sp.BuilderResolved != dp.BuilderResolved ||
			sp.ProductResolved != dp.ProductResolved ||
			sp.ItemOrder != dp.ItemOrder {
			return fmt.Errorf("nanolathe: verify DownloadMenuPlacement %q: mismatch (%+v vs %+v)", pk, sp, dp)
		}
	}
	return nil
}

func compareAIProfiles(srcCat, dstCat *content.Catalog) error {
	if len(srcCat.AIProfiles) != len(dstCat.AIProfiles) {
		return fmt.Errorf("nanolathe: verify AIProfile: count %d vs %d", len(srcCat.AIProfiles), len(dstCat.AIProfiles))
	}
	for k, sp := range srcCat.AIProfiles {
		dp := dstCat.AIProfiles[k]
		if dp == nil {
			return fmt.Errorf("nanolathe: verify AIProfile %q: missing in exported catalog", k)
		}
		if len(sp.Plans) != len(dp.Plans) {
			return fmt.Errorf("nanolathe: verify AIProfile %q: plans len %d vs %d (%v vs %v)", k, len(sp.Plans), len(dp.Plans), sp.PlansSorted(), dp.PlansSorted())
		}
		for pk, spl := range sp.Plans {
			dpl := dp.Plans[pk]
			if dpl == nil {
				return fmt.Errorf("nanolathe: verify AIProfile %q: missing plan %q", k, pk)
			}
			for tk, w := range spl.Weights {
				if dw, ok := dpl.Weights[tk]; !ok || w != dw {
					return fmt.Errorf("nanolathe: verify AIProfile %q plan %q: weight[%q] = %d (ok=%v) vs %d", k, pk, tk, w, ok, dw)
				}
			}
			for tk := range dpl.Weights {
				if _, ok := spl.Weights[tk]; !ok {
					return fmt.Errorf("nanolathe: verify AIProfile %q plan %q: extra weight[%q] = %d", k, pk, tk, dpl.Weights[tk])
				}
			}
			for tk, l := range spl.Limits {
				if dl, ok := dpl.Limits[tk]; !ok || l != dl {
					return fmt.Errorf("nanolathe: verify AIProfile %q plan %q: limit[%q] = %d (ok=%v) vs %d", k, pk, tk, l, ok, dl)
				}
			}
			for tk := range dpl.Limits {
				if _, ok := spl.Limits[tk]; !ok {
					return fmt.Errorf("nanolathe: verify AIProfile %q plan %q: extra limit[%q] = %d", k, pk, tk, dpl.Limits[tk])
				}
			}
		}
		if sp.CanonicalKey != dp.CanonicalKey || sp.Name != dp.Name || sp.Hash != dp.Hash {
			return fmt.Errorf("nanolathe: verify AIProfile %q: hash/name mismatch (name %q vs %q, hash %s vs %s)", k, sp.Name, dp.Name, sp.Hash, dp.Hash)
		}
	}
	return nil
}

func compareModernAI(srcCat, dstCat *content.Catalog) error {
	if !srcCat.ModernAI.Equal(dstCat.ModernAI) {
		return fmt.Errorf("nanolathe: verify ModernAIConfig: exported ModernAI differs from source")
	}
	return nil
}

func compareProgram(unitName string, sp, dp *cob.Program) error {
	if !slices.Equal(sp.Pieces, dp.Pieces) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: Pieces %v vs %v", unitName, sp.Pieces, dp.Pieces)
	}
	if sp.Statics != dp.Statics {
		return fmt.Errorf("nanolathe: verify cob.Program %q: Statics %d vs %d", unitName, sp.Statics, dp.Statics)
	}
	if !slices.Equal(sp.ScriptNames(), dp.ScriptNames()) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: ScriptNames %v vs %v", unitName, sp.ScriptNames(), dp.ScriptNames())
	}
	if len(sp.ScriptsByID) != len(dp.ScriptsByID) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: ScriptsByID len %d vs %d", unitName, len(sp.ScriptsByID), len(dp.ScriptsByID))
	}
	if len(sp.Scripts) != len(dp.Scripts) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: Scripts len %d vs %d", unitName, len(sp.Scripts), len(dp.Scripts))
	}
	for sName := range sp.Scripts {
		if _, ok := dp.Scripts[sName]; !ok {
			return fmt.Errorf("nanolathe: verify cob.Program %q: missing script %q", unitName, sName)
		}
	}
	if !slices.Equal(sp.Code, dp.Code) {
		if err := verifyNormalizedCodeMatch(sp, dp); err != nil {
			return fmt.Errorf("nanolathe: verify cob.Program %q: %w", unitName, err)
		}
	}
	// Verify buildAnimation call-graph classification equivalence.
	sAnim, dAnim := buildAnimFunctionIDs(sp), buildAnimFunctionIDs(dp)
	if !slices.Equal(sAnim, dAnim) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: buildAnimation function IDs %v vs %v",
			unitName, sAnim, dAnim)
	}
	// Verify cob.Encode -> cob.Load canonical round-trip on exported program.
	encoded, err := cob.Encode(dp)
	if err != nil {
		return fmt.Errorf("nanolathe: verify cob.Program %q: cob.Encode: %w", unitName, err)
	}
	reloaded, err := cob.Load(encoded)
	if err != nil {
		return fmt.Errorf("nanolathe: verify cob.Program %q: cob.Load(Encode): %w", unitName, err)
	}
	if reloaded.SourceChecksum != cob.ContentChecksum(encoded) || !slices.Equal(reloaded.Code, dp.Code) {
		return fmt.Errorf("nanolathe: verify cob.Program %q: cob.Encode round-trip checksum/code mismatch", unitName)
	}
	// Verify VM execution parity (Create, Query*, Activate with SetBuilderSpeed(10)).
	if err := verifyVMExecutionParity(unitName, sp, dp); err != nil {
		return err
	}
	return nil
}

type decodedInstr struct {
	word uint32
	op   uint32
	mode uint32
	op1  uint32
	op2  uint32
}

var vmOpLengths = map[uint32]int{
	0x10001000: 3, 0x10002000: 3, 0x10003000: 3, 0x10004000: 3, 0x10005000: 2, 0x10006000: 2,
	0x10007000: 2, 0x10008000: 2, 0x10009000: 2, 0x1000a000: 2, 0x1000b000: 3, 0x1000c000: 3,
	0x1000d000: 2, 0x1000e000: 2, 0x1000f000: 2, 0x10011000: 3, 0x10012000: 3, 0x10013000: 1,
	0x10021000: 2, 0x10022000: 1, 0x10023000: 2, 0x10024000: 1, 0x10031000: 1, 0x10032000: 1,
	0x10033000: 1, 0x10034000: 1, 0x10035000: 1, 0x10036000: 1, 0x10037000: 1, 0x10038000: 1,
	0x10041000: 1, 0x10042000: 1, 0x10043000: 1, 0x10044000: 1, 0x10045000: 1, 0x10051000: 1,
	0x10052000: 1, 0x10053000: 1, 0x10054000: 1, 0x10055000: 1, 0x10056000: 1, 0x10057000: 1,
	0x10058000: 1, 0x10059000: 1, 0x1005a000: 1, 0x10061000: 3, 0x10062000: 3, 0x10063000: 3,
	0x10064000: 2, 0x10065000: 1, 0x10066000: 2, 0x10067000: 1, 0x10068000: 1, 0x10071000: 2,
	0x10082000: 1, 0x10083000: 1, 0x10084000: 1,
}

func decodeFunctionInstrs(code []uint32, start, end int) ([]decodedInstr, error) {
	var out []decodedInstr
	for pc := start; pc < end; {
		word := code[pc]
		op := word & 0x100FF000
		n, ok := vmOpLengths[op]
		if !ok {
			return nil, fmt.Errorf("unknown opcode %#x at pc %d", word, pc)
		}
		if pc+n > end {
			return nil, fmt.Errorf("truncated instruction %#x at pc %d (end %d)", word, pc, end)
		}
		ins := decodedInstr{word: word, op: op, mode: word & 0x7}
		if n >= 2 {
			ins.op1 = code[pc+1]
		}
		if n >= 3 {
			ins.op2 = code[pc+2]
		}
		out = append(out, ins)
		pc += n
	}
	return out, nil
}

func computeFunctionEnds(p *cob.Program) []int {
	starts := append([]int(nil), p.ScriptsByID...)
	sort.Ints(starts)
	ends := make([]int, len(p.ScriptsByID))
	for i, st := range p.ScriptsByID {
		end := len(p.Code)
		for _, s := range starts {
			if s > st {
				end = s
				break
			}
		}
		ends[i] = end
	}
	return ends
}

func verifyNormalizedCodeMatch(orig, recomp *cob.Program) error {
	if len(orig.ScriptsByID) != len(recomp.ScriptsByID) {
		return fmt.Errorf("script count %d vs %d", len(orig.ScriptsByID), len(recomp.ScriptsByID))
	}
	origEnds := computeFunctionEnds(orig)
	recompEnds := computeFunctionEnds(recomp)
	names := orig.ScriptNames()
	for id := range orig.ScriptsByID {
		oStart, oEnd := orig.ScriptsByID[id], origEnds[id]
		rStart, rEnd := recomp.ScriptsByID[id], recompEnds[id]
		oIns, err := decodeFunctionInstrs(orig.Code, oStart, oEnd)
		if err != nil {
			return err
		}
		rIns, err := decodeFunctionInstrs(recomp.Code, rStart, rEnd)
		if err != nil {
			return err
		}
		// Allow trailing [push 0, return] in recomp when orig had a jump to fn.end.
		if len(rIns) == len(oIns)+2 &&
			rIns[len(rIns)-2].op == 0x10021000 && rIns[len(rIns)-2].mode == 1 && rIns[len(rIns)-2].op1 == 0 &&
			rIns[len(rIns)-1].op == 0x10065000 {
			rIns = rIns[:len(oIns)]
		}
		if len(oIns) != len(rIns) {
			return fmt.Errorf("fn %s: instr count %d vs %d (orig words=%d recomp words=%d)", names[id], len(oIns), len(rIns), oEnd-oStart, rEnd-rStart)
		}
		for i := range oIns {
			if oIns[i].word != rIns[i].word {
				return fmt.Errorf("fn %s instr %d: word %#x vs %#x", names[id], i, oIns[i].word, rIns[i].word)
			}
			if oIns[i].op == 0x10064000 || oIns[i].op == 0x10066000 {
				oRel := int(oIns[i].op1) - oStart
				rRel := int(rIns[i].op1) - rStart
				if oRel != rRel {
					return fmt.Errorf("fn %s instr %d jump rel %d vs %d", names[id], i, oRel, rRel)
				}
			} else {
				n := vmOpLengths[oIns[i].op]
				if n >= 2 && oIns[i].op1 != rIns[i].op1 {
					return fmt.Errorf("fn %s instr %d op1 %#x vs %#x", names[id], i, oIns[i].op1, rIns[i].op1)
				}
				if n >= 3 && oIns[i].op2 != rIns[i].op2 {
					return fmt.Errorf("fn %s instr %d op2 %#x vs %#x", names[id], i, oIns[i].op2, rIns[i].op2)
				}
			}
		}
	}
	return nil
}

func buildAnimFunctionIDs(p *cob.Program) []int {
	if p == nil || len(p.Code) == 0 {
		return nil
	}
	type codeRange struct{ start, end int }
	starts := make([]int, 0, len(p.ScriptsByID))
	for _, start := range p.ScriptsByID {
		if start >= 0 && start < len(p.Code) {
			starts = append(starts, start)
		}
	}
	sort.Ints(starts)
	fns := make([]codeRange, 0, len(starts))
	for i, start := range starts {
		if i > 0 && start == starts[i-1] {
			continue
		}
		fns = append(fns, codeRange{start: start})
	}
	if len(fns) == 0 {
		return nil
	}
	for i := range fns {
		if i+1 < len(fns) {
			fns[i].end = fns[i+1].start
		} else {
			fns[i].end = len(p.Code)
		}
	}
	funcAt := func(pc int) int {
		i := sort.Search(len(fns), func(i int) bool { return fns[i].end > pc })
		if i < len(fns) && fns[i].start <= pc {
			return i
		}
		return -1
	}

	edges := make([][]int, len(fns))
	for f, fn := range fns {
		for pc := fn.start; pc < fn.end; {
			op := p.Code[pc] & 0x100FF000
			n, ok := vmOpLengths[op]
			if !ok {
				pc++
				continue
			}
			if (op == 0x10061000 || op == 0x10062000) && pc+1 < len(p.Code) {
				targetID := int(p.Code[pc+1])
				if targetID >= 0 && targetID < len(p.ScriptsByID) {
					target := p.ScriptsByID[targetID]
					if g := funcAt(target); g >= 0 && fns[g].start == target {
						edges[f] = append(edges[f], g)
					}
				}
			}
			pc += n
		}
	}

	buildRoots := []string{"StartBuilding", "StopBuilding", "Activate", "Deactivate"}
	otherRoots := []string{
		"AimFromPrimary", "AimFromSecondary", "AimFromTertiary",
		"AimPrimary", "AimSecondary", "AimTertiary", "BeginTransport", "Create",
		"EndTransport", "FirePrimary", "FireSecondary", "FireTertiary",
		"HitByWeapon", "Killed", "MoveRate1", "MoveRate2", "MoveRate3",
		"QueryBuildInfo", "QueryLandingPad", "QueryNanoPiece", "QueryPrimary",
		"QuerySecondary", "QueryTertiary", "QueryTransport", "RockUnit",
		"SetDirection", "SetMaxReloadTime", "SetSpeed", "SweetSpot",
		"StartMoving", "StopMoving", "TakeDamage", "TargetCleared",
		"TransportDrop", "TransportPickup", "setSFXoccupy",
	}
	walk := func(roots []string) []bool {
		seen := make([]bool, len(fns))
		var stack []int
		for _, name := range roots {
			start, ok := p.Scripts[name]
			if !ok {
				continue
			}
			if f := funcAt(start); f >= 0 && fns[f].start == start && !seen[f] {
				seen[f] = true
				stack = append(stack, f)
			}
		}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, nxt := range edges[cur] {
				if !seen[nxt] {
					seen[nxt] = true
					stack = append(stack, nxt)
				}
			}
		}
		return seen
	}

	buildReach := walk(buildRoots)
	otherReach := walk(otherRoots)
	var ids []int
	for id, start := range p.ScriptsByID {
		if f := funcAt(start); f >= 0 && fns[f].start == start && buildReach[f] && !otherReach[f] {
			ids = append(ids, id)
		}
	}
	return ids
}

func verifyVMExecutionParity(unitName string, orig, recomp *cob.Program) error {
	vm1 := cob.NewVM(orig)
	vm2 := cob.NewVM(recomp)
	b1 := cob.NewCallbackBridge(vm1)
	b2 := cob.NewCallbackBridge(vm2)
	if _, ok := orig.Scripts["Create"]; ok {
		r1 := b1.Create()
		r2 := b2.Create()
		if r1.Started != r2.Started || r1.Completed != r2.Completed {
			return fmt.Errorf("nanolathe: verify cob.Program %q Create mismatch: %+v vs %+v", unitName, r1, r2)
		}
	}
	if !slices.Equal(vm1.Pieces, vm2.Pieces) {
		return fmt.Errorf("nanolathe: verify cob.Program %q Pieces after Create mismatch: %v vs %v", unitName, vm1.Pieces, vm2.Pieces)
	}
	for _, q := range []string{"QueryPrimary", "AimFromPrimary", "SweetSpot", "QueryNanoPiece"} {
		if _, ok := orig.Scripts[q]; ok {
			q1 := b1.QueryPiece(q, 0)
			q2 := b2.QueryPiece(q, 0)
			if q1.Values != q2.Values {
				return fmt.Errorf("nanolathe: verify cob.Program %q %s mismatch: %v vs %v", unitName, q, q1.Values, q2.Values)
			}
		}
	}
	if _, ok := orig.Scripts["Activate"]; ok {
		bvm1 := cob.NewVM(orig)
		bvm2 := cob.NewVM(recomp)
		bvm1.SetBuilderSpeed(10)
		bvm2.SetBuilderSpeed(10)
		bvm1.StartByName("Activate", nil)
		bvm2.StartByName("Activate", nil)
		for tick := 0; tick < 5; tick++ {
			bvm1.Drain(1)
			bvm2.Drain(1)
			if !slices.Equal(bvm1.Pieces, bvm2.Pieces) {
				return fmt.Errorf("nanolathe: verify cob.Program %q BuilderSpeed=10 Activate tick %d piece mismatch: %v vs %v",
					unitName, tick, bvm1.Pieces, bvm2.Pieces)
			}
		}
	}
	return nil
}
