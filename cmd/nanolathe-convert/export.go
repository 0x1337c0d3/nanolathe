package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	contentprofiles "github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

type exportOptions struct {
	OutDir        string
	Selectors     *selectorSet
	IncludeAssets bool
	Limits        content.Limits
	ModID         string
	ModName       string
	ModVersion    string
}

type exportReport struct {
	ExportedFiles    []string // relative logical paths written under OutDir (sorted, excluding nanolathe-mod.json)
	ArchiveProviders map[string]string
	WroteManifest    bool
	WroteModernAI    bool
	WroteAssets      bool
	UsedLimits       content.Limits
	recorded         map[string]bool
}

func (r *exportReport) record(logical string) {
	if r.recorded == nil {
		r.recorded = make(map[string]bool)
	}
	if r.recorded[logical] {
		return
	}
	r.recorded[logical] = true
	r.ExportedFiles = append(r.ExportedFiles, logical)
}

func (r *exportReport) recordArchiveProvider(logical, provID string) {
	if provID == "" {
		return
	}
	if r.ArchiveProviders == nil {
		r.ArchiveProviders = make(map[string]string)
	}
	r.ArchiveProviders[cleanLogicalPath(logical)] = provID
}

func writeExportFile(outDir, logical string, data []byte) error {
	full := filepath.Join(outDir, filepath.FromSlash(logical))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("nanolathe: creating output directory for %s: %w", logical, err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return fmt.Errorf("nanolathe: writing exported file %s: %w", logical, err)
	}
	return nil
}

func runExport(fs vfs.FSOps, providers []string, opts exportOptions) (*exportReport, error) {
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, fmt.Errorf("nanolathe: creating output directory %s: %w", opts.OutDir, err)
	}
	rep := &exportReport{
		ArchiveProviders: make(map[string]string),
		UsedLimits:       opts.Limits,
		recorded:         make(map[string]bool),
	}
	sel := opts.Selectors

	if sel.wantsModernAI() {
		if err := exportModernAI(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
		rep.WroteModernAI = true
	}
	if sel.wantsSidedata() {
		if err := exportSidedata(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsMoveinfo() {
		if err := exportMoveinfo(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsSound() {
		if err := exportSound(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAllSound() {
		if err := exportAllSound(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsLOS() {
		if err := exportLOS(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsMeteor() {
		if err := exportMeteor(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsTranslate() {
		if err := exportTranslate(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsHelp() {
		if err := exportHelp(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsSurvivalRoster() {
		if err := exportSurvivalRoster(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyUnits() || sel.wantsAnyScripts() {
		if err := exportUnitsAndScripts(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyWeapons() {
		if err := exportWeapons(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyFeatures() {
		if err := exportFeatures(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyDownloads() {
		if err := exportDownloads(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyGUIs() {
		if err := exportGUIs(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyCamps() {
		if err := exportCampaigns(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyUseOnly() {
		if err := exportUseOnly(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyMaps() {
		if err := exportMaps(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyAI() {
		if err := exportAIProfiles(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyFactions() {
		if err := exportFactions(fs, opts, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsHeaders() {
		if err := exportHeaders(fs, opts.OutDir, rep); err != nil {
			return nil, err
		}
	}
	if sel.wantsAnyAssets(opts.IncludeAssets) {
		if err := exportAssets(fs, opts, rep); err != nil {
			return nil, err
		}
		rep.WroteAssets = true
	}

	if err := sel.verifyMatched(providers); err != nil {
		return nil, err
	}

	manifestPath := filepath.Join(opts.OutDir, modlibrary.MetadataFile)
	_, statErr := os.Stat(manifestPath)
	needManifest := sel.isFull() || sel.modManif || errors.Is(statErr, os.ErrNotExist) ||
		opts.ModID != "" || opts.ModName != "" || opts.ModVersion != ""
	if needManifest {
		if err := writeModManifest(opts, rep); err != nil {
			return nil, err
		}
		rep.WroteManifest = true
	}

	sort.Strings(rep.ExportedFiles)
	return rep, nil
}

func isArchiveProvider(p vfs.Provenance) bool {
	return strings.EqualFold(p.ProviderType, "hpi")
}

func isLuaLogicalPath(p string) bool {
	return strings.HasSuffix(strings.ToLower(p), ".lua")
}

func selectDualEntries(entries []vfs.EntryInfo, legacyExts ...string) []vfs.EntryInfo {
	type dualWinner struct {
		idx   int
		entry vfs.EntryInfo
		isLua bool
	}
	winners := make(map[string]dualWinner, len(entries))
	for i, e := range entries {
		if e.IsDir {
			continue
		}
		fold := formats.FoldASCII(e.Path)
		var stem string
		var isLua bool
		if strings.HasSuffix(fold, ".lua") {
			stem = strings.TrimSuffix(fold, ".lua")
			isLua = true
		} else {
			matched := false
			for _, ext := range legacyExts {
				if strings.HasSuffix(fold, ext) {
					stem = strings.TrimSuffix(fold, ext)
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		prev, exists := winners[stem]
		if !exists {
			winners[stem] = dualWinner{idx: i, entry: e, isLua: isLua}
			continue
		}
		cmp := compareMountPrecedence(e.Source, prev.entry.Source)
		if cmp > 0 || (cmp == 0 && isLua && !prev.isLua) {
			winners[stem] = dualWinner{idx: i, entry: e, isLua: isLua}
		}
	}
	keep := make([]bool, len(entries))
	for _, w := range winners {
		keep[w.idx] = true
	}
	out := make([]vfs.EntryInfo, 0, len(winners))
	for i, e := range entries {
		if keep[i] {
			out = append(out, e)
		}
	}
	return out
}

func compareMountPrecedence(a, b vfs.Provenance) int {
	if a.Priority != b.Priority {
		if a.Priority > b.Priority {
			return 1
		}
		return -1
	}
	if a.MountOrder != b.MountOrder {
		if a.MountOrder > b.MountOrder {
			return 1
		}
		return -1
	}
	return 0
}

func resolveDualFile(fs vfs.FSOps, luaPath, legacyPath string) (chosenPath string, info vfs.EntryInfo, isLua bool, found bool) {
	if fs == nil {
		return legacyPath, vfs.EntryInfo{}, false, false
	}
	luaInfo, luaErr := fs.Stat(luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	legInfo, legErr := fs.Stat(legacyPath)
	legOK := legErr == nil && !legInfo.IsDir
	switch {
	case !luaOK && !legOK:
		return legacyPath, vfs.EntryInfo{}, false, false
	case luaOK && !legOK:
		return luaPath, luaInfo, true, true
	case !luaOK && legOK:
		return legacyPath, legInfo, false, true
	}
	if compareMountPrecedence(luaInfo.Source, legInfo.Source) < 0 {
		return legacyPath, legInfo, false, true
	}
	return luaPath, luaInfo, true, true
}

// copyLuaWithDeps reads logicalPath from fs, evaluates it via luadata to
// discover any require()d sub-modules, and copies logicalPath + all deps to outDir.
func copyLuaWithDeps(fs vfs.FSOps, outDir, logicalPath string, evalOpts luadata.EvalOptions, rep *exportReport) error {
	if evalOpts.Limits == (luadata.Limits{}) {
		evalOpts.Limits = luadata.DefaultLimits()
	}
	data, err := fs.ReadFileLimit(logicalPath, int64(evalOpts.Limits.MaxBytes))
	if err != nil {
		return fmt.Errorf("nanolathe: reading lua source %s: %w", logicalPath, err)
	}
	_, deps, err := luadata.EvalFSWithDeps(fs, logicalPath, evalOpts)
	if err != nil {
		return luadata.WithContext(fs, err, logicalPath)
	}
	outLogical := logicalPath
	if info, statErr := fs.Stat(logicalPath); statErr == nil && info.OriginalPath != "" {
		orig := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(info.OriginalPath), "\\", "/"), "/")
		if strings.EqualFold(orig, logicalPath) {
			outLogical = orig
		}
	}
	if err := writeExportFile(outDir, outLogical, data); err != nil {
		return err
	}
	rep.record(outLogical)
	for _, dep := range deps {
		if dep == logicalPath || (rep != nil && rep.recorded[dep]) {
			continue
		}
		depData, err := fs.ReadFileLimit(dep, int64(evalOpts.Limits.MaxBytes))
		if err != nil {
			return fmt.Errorf("nanolathe: reading required lua dependency %s (from %s): %w", dep, logicalPath, err)
		}
		if err := writeExportFile(outDir, dep, depData); err != nil {
			return err
		}
		rep.record(dep)
	}
	return nil
}

func dedupTDFSection(sec *formats.Section, knownSet map[string]struct{}) (knownItems []formats.Item, unknownItems []formats.Item) {
	if sec == nil {
		return nil, nil
	}
	// Resolve FirstValue winners per CanonicalKey using ResolvedAssignments().
	// ResolvedAssignments returns fold-runs with the FirstValue winner first in each run.
	winners := make(map[string]formats.Item)
	for _, item := range sec.ResolvedAssignments() {
		ck := content.CanonicalKey(item.Key)
		if _, exists := winners[ck]; !exists {
			winners[ck] = item
		}
	}
	seenKnown := make(map[string]bool)
	unknownLast := make(map[string]formats.Item)
	var unknownOrder []string
	for _, item := range sec.Items {
		if item.Kind != formats.Assignment {
			continue
		}
		ck := content.CanonicalKey(item.Key)
		if _, isKnown := knownSet[ck]; isKnown {
			if !seenKnown[ck] {
				seenKnown[ck] = true
				knownItems = append(knownItems, winners[ck])
			}
			continue
		}
		if _, exists := unknownLast[item.OriginalKey]; !exists {
			unknownOrder = append(unknownOrder, item.OriginalKey)
		}
		unknownLast[item.OriginalKey] = item
	}
	for _, okKey := range unknownOrder {
		unknownItems = append(unknownItems, unknownLast[okKey])
	}
	return knownItems, unknownItems
}

func writeModManifest(opts exportOptions, rep *exportReport) error {
	baseName := filepath.Base(filepath.Clean(opts.OutDir))
	rawID := opts.ModID
	if rawID == "" {
		rawID = baseName
		if rawID == "." || rawID == string(filepath.Separator) || rawID == "" {
			rawID = "converted-ta"
		}
	}
	id := sanitizeModID(rawID)
	if opts.ModID == "" && strings.HasPrefix(id, "local-") {
		id = "mod-" + strings.TrimPrefix(id, "local-")
		if len(id) > 64 {
			id = strings.TrimRight(id[:64], "-")
		}
	}

	name := strings.TrimSpace(opts.ModName)
	if name == "" {
		name = baseName
		if name == "." || name == string(filepath.Separator) || name == "" {
			name = "Converted TA Content"
		}
	}

	ver := sanitizeModVersion(opts.ModVersion)
	if ver == "" {
		ver = "1.0"
	}

	type modDoc struct {
		Schema  int                      `json:"schema"`
		ID      string                   `json:"id"`
		Name    string                   `json:"name"`
		Version string                   `json:"version"`
		Summary string                   `json:"summary,omitempty"`
		Content *contentprofiles.Profile `json:"content,omitempty"`
	}

	doc := modDoc{
		Schema:  2,
		ID:      id,
		Name:    name,
		Version: ver,
		Summary: "Plain-text Lua and BOS content exported by nanolathe-convert.",
	}
	retail := content.RetailLimits()
	var profLimits contentprofiles.Limits
	hasCustomLimits := false
	if rep.UsedLimits.Units > retail.Units {
		profLimits.Units = rep.UsedLimits.Units
		hasCustomLimits = true
	}
	if rep.UsedLimits.Weapons > retail.Weapons {
		profLimits.Weapons = rep.UsedLimits.Weapons
		hasCustomLimits = true
	}
	if rep.UsedLimits.TNTBytes > retail.TNTBytes {
		profLimits.TNTBytes = rep.UsedLimits.TNTBytes
		hasCustomLimits = true
	}
	if rep.UsedLimits.LOSBytes > retail.LOSBytes {
		profLimits.LOSBytes = rep.UsedLimits.LOSBytes
		hasCustomLimits = true
	}
	if hasCustomLimits {
		doc.Content = &contentprofiles.Profile{Limits: profLimits}
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("nanolathe: encoding %s: %w", modlibrary.MetadataFile, err)
	}
	raw = append(raw, '\n')
	if _, err := modlibrary.ParseMetadata(raw); err != nil {
		return fmt.Errorf("nanolathe: generated %s failed validation: %w", modlibrary.MetadataFile, err)
	}
	return writeExportFile(opts.OutDir, modlibrary.MetadataFile, raw)
}

func sanitizeModID(raw string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			hyphen = false
			continue
		}
		if !hyphen && b.Len() > 0 {
			b.WriteByte('-')
			hyphen = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "-")
	}
	if out == "" {
		return "converted-ta"
	}
	return out
}

func sanitizeModVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range trimmed {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		isAllowed := isAlphaNum || r == '.' || r == '_' || r == '+' || r == '-'
		if b.Len() == 0 {
			if isAlphaNum {
				b.WriteRune(r)
			}
			continue
		}
		if isAllowed {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}
