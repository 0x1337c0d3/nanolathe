package main

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func parseRawLOSLine(value string) []int32 {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
	if len(parts) == 0 {
		return nil
	}
	out := make([]int32, 0, len(parts))
	for _, p := range parts {
		out = append(out, formats.ParseTDFInteger(p))
	}
	return out
}

func formatLOSLua(doc *formats.Document) []byte {
	var numTables int32
	if doc != nil && doc.Root != nil {
		if sec := doc.Root.Section("TABLEINFO"); sec != nil {
			numTables = sec.IntValue("numtables", 0)
		}
	}

	type losTableRec struct {
		num int
		sec *formats.Section
	}
	var tables []losTableRec
	if doc != nil && doc.Root != nil {
		for _, sec := range doc.Root.Sections() {
			lower := content.CanonicalKey(sec.Name)
			if !strings.HasPrefix(lower, "table") {
				continue
			}
			suf := trimTDFSpace(sec.Name[len("table"):])
			if content.CanonicalKey(suf) == "info" {
				continue
			}
			n := int(formats.ParseTDFInteger(suf))
			if n <= 0 {
				continue
			}
			tables = append(tables, losTableRec{num: n, sec: sec})
		}
	}
	sort.SliceStable(tables, func(i, j int) bool { return tables[i].num < tables[j].num })

	var b strings.Builder
	b.WriteString("return {\n")
	fmt.Fprintf(&b, "\tnumtables = %d,\n", numTables)
	b.WriteString("\ttables = {\n")
	for _, tr := range tables {
		numLines := tr.sec.IntValue("numlines", 0)
		fmt.Fprintf(&b, "\t\t[%d] = {\n", tr.num)
		fmt.Fprintf(&b, "\t\t\tnumlines = %d,\n", numLines)

		type lineRec struct {
			idx  int
			vals []int32
		}
		var lines []lineRec
		seenIdx := make(map[int]bool)
		for _, it := range tr.sec.Assignments() {
			lk := content.CanonicalKey(it.Key)
			if !strings.HasPrefix(lk, "line") {
				continue
			}
			idx := int(formats.ParseTDFInteger(trimTDFSpace(it.Key[len("line"):])))
			if idx <= 0 || seenIdx[idx] {
				continue
			}
			seenIdx[idx] = true
			rawVal, ok := tr.sec.FirstValue(fmt.Sprintf("line%d", idx))
			if !ok {
				rawVal = it.Value
			}
			lines = append(lines, lineRec{idx: idx, vals: parseRawLOSLine(rawVal)})
		}
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].idx < lines[j].idx })
		b.WriteString("\t\t\tlines = {\n")
		for _, lr := range lines {
			fmt.Fprintf(&b, "\t\t\t\t[%d] = { ", lr.idx)
			for i, v := range lr.vals {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(&b, "%d", v)
			}
			b.WriteString(" },\n")
		}
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportLOS(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	chosen, info, isLua, found := resolveDualFile(fs, "gamedata/los.lua", "gamedata/los.tdf")
	if !found {
		return nil
	}
	if isArchiveProvider(info.Source) {
		rep.recordArchiveProvider("gamedata/los.lua", info.Source.ProviderID())
	}
	if isLua {
		evalOpts := luadata.EvalOptions{Limits: luadata.DefaultLimits()}
		if opts.Limits.LOSBytes > 0 {
			evalOpts.Limits.MaxBytes = int(opts.Limits.LOSBytes)
		}
		return copyLuaWithDeps(fs, opts.OutDir, chosen, evalOpts, rep)
	}
	maxBytes := opts.Limits.LOSBytes
	if maxBytes <= 0 {
		maxBytes = content.RetailLimits().LOSBytes
	}
	data, err := fs.ReadFileLimit(chosen, maxBytes)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/los.lua"
	if err := writeExportFile(opts.OutDir, outLogical, formatLOSLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatMeteorLua(doc *formats.Document) []byte {
	if doc == nil || doc.Root == nil {
		return []byte("return {}\n")
	}
	sec := doc.Root.Section("default")
	if sec == nil {
		return []byte("return {}\n")
	}
	var b strings.Builder
	b.WriteString("return {\n\tdefault = {\n")
	if weapon, hasWeapon := sec.StringValue("MeteorWeapon", ""); hasWeapon {
		fmt.Fprintf(&b, "\t\tmeteorweapon = %s,\n", formatLuaString(weapon))
		if raw, ok := sec.LastValue("MeteorRadius"); ok {
			fmt.Fprintf(&b, "\t\tmeteorradius = %s,\n", formatLuaInt(raw))
		}
		if raw, ok := sec.LastValue("MeteorDensity"); ok {
			fmt.Fprintf(&b, "\t\tmeteordensity = %s,\n", formatLuaFloat(raw))
		}
		if raw, ok := sec.LastValue("MeteorDuration"); ok {
			fmt.Fprintf(&b, "\t\tmeteorduration = %s,\n", formatLuaFloat(raw))
		}
		if raw, ok := sec.LastValue("MeteorInterval"); ok {
			fmt.Fprintf(&b, "\t\tmeteorinterval = %s,\n", formatLuaFloat(raw))
		}
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportMeteor(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	chosen, info, isLua, found := resolveDualFile(fs, "gamedata/meteor.lua", "gamedata/meteor.tdf")
	if !found {
		return nil
	}
	if isArchiveProvider(info.Source) {
		rep.recordArchiveProvider("gamedata/meteor.lua", info.Source.ProviderID())
	}
	if isLua {
		evalOpts := luadata.EvalOptions{Limits: luadata.DefaultLimits()}
		if opts.Limits.LOSBytes > 0 {
			evalOpts.Limits.MaxBytes = int(opts.Limits.LOSBytes)
		}
		return copyLuaWithDeps(fs, opts.OutDir, chosen, evalOpts, rep)
	}
	maxBytes := opts.Limits.LOSBytes
	if maxBytes <= 0 {
		maxBytes = content.RetailLimits().LOSBytes
	}
	data, err := fs.ReadFileLimit(chosen, maxBytes)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/meteor.lua"
	if err := writeExportFile(opts.OutDir, outLogical, formatMeteorLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatTranslateLua(doc *formats.Document) []byte {
	type langPair struct {
		fold string
		val  string
	}
	type srcEntry struct {
		source string
		langs  []langPair
		byFold map[string]int
	}
	var entries []*srcEntry
	bySource := make(map[string]*srcEntry)

	if doc != nil && doc.Root != nil {
		for _, sec := range doc.Root.Sections() {
			src := sec.OriginalName
			se, ok := bySource[src]
			if !ok {
				se = &srcEntry{source: src, byFold: make(map[string]int)}
				bySource[src] = se
				entries = append(entries, se)
			}
			// Enumerate distinct language keys present in this section using StringValue
			// so last-variant duplicate semantics match LoadTranslationTable.
			seenSecFold := make(map[string]bool)
			for _, it := range sec.Assignments() {
				lf := strings.ToLower(it.OriginalKey)
				if lf == "" {
					lf = it.Key
				}
				if seenSecFold[lf] {
					continue
				}
				seenSecFold[lf] = true
				val, present := sec.StringValue(lf, "")
				if !present || val == "" {
					continue
				}
				if idx, exists := se.byFold[lf]; exists {
					se.langs[idx].val = val
				} else {
					se.byFold[lf] = len(se.langs)
					se.langs = append(se.langs, langPair{fold: lf, val: val})
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString("return {\n")
	for _, se := range entries {
		if len(se.langs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\t[%s] = {\n", formatLuaString(se.source))
		for _, lp := range se.langs {
			fmt.Fprintf(&b, "\t\t%s = %s,\n", formatLuaKey(lp.fold), formatLuaString(lp.val))
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportTranslate(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, info, isLua, found := resolveDualFile(fs, "gamedata/translate.lua", "gamedata/translate.tdf")
	if !found {
		return nil
	}
	if isArchiveProvider(info.Source) {
		rep.recordArchiveProvider("gamedata/translate.lua", info.Source.ProviderID())
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	data, err := fs.ReadFileLimit(chosen, 1<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/translate.lua"
	if err := writeExportFile(outDir, outLogical, formatTranslateLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatHelpLua(lineMap map[int]string) []byte {
	keys := make([]int, 0, len(lineMap))
	for k := range lineMap {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var b strings.Builder
	b.WriteString("return {\n\tlines = {\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "\t\t[%d] = %s,\n", k, formatLuaString(lineMap[k]))
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportHelp(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, info, isLua, found := resolveDualFile(fs, "gamedata/help.lua", "gamedata/help.tdf")
	if !found {
		return nil
	}
	if isArchiveProvider(info.Source) {
		rep.recordArchiveProvider("gamedata/help.lua", info.Source.ProviderID())
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	lineMap, present, err := content.LoadHelpLines(fs)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	if !present {
		return nil
	}
	const outLogical = "gamedata/help.lua"
	if err := writeExportFile(outDir, outLogical, formatHelpLua(lineMap)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatSurvivalRosterLua(r *content.SurvivalRoster) []byte {
	var b strings.Builder
	b.WriteString("return {\n\tsurvival = {\n")
	if r.AttackerSkin != "" {
		fmt.Fprintf(&b, "\t\tattackerskin = %s,\n", formatLuaString(r.AttackerSkin))
	}
	if r.IncludeBuildTree {
		b.WriteString("\t\tincludebuildtree = true,\n")
	}
	b.WriteString("\t\tunits = {\n")
	for _, u := range r.Units {
		fmt.Fprintf(&b, "\t\t\t%s = %d,\n", formatLuaKey(u.Unit), u.Tier)
	}
	b.WriteString("\t\t},\n\t},\n}\n")
	return []byte(b.String())
}

func exportSurvivalRoster(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, info, isLua, found := resolveDualFile(fs, "gamedata/survival_roster.lua", "gamedata/survival_roster.tdf")
	if !found {
		return nil
	}
	if isArchiveProvider(info.Source) {
		rep.recordArchiveProvider("gamedata/survival_roster.lua", info.Source.ProviderID())
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	roster, err := content.CompileSurvivalRoster(fs)
	if err != nil {
		return err
	}
	if roster == nil {
		return nil
	}
	const outLogical = "gamedata/survival_roster.lua"
	if err := writeExportFile(outDir, outLogical, formatSurvivalRosterLua(roster)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func campaignExportStem(e vfs.EntryInfo) string {
	orig := strings.ReplaceAll(strings.TrimSpace(e.OriginalPath), "\\", "/")
	leaf := path.Base(orig)
	if leaf == "" || leaf == "." || leaf == "/" {
		leaf = e.Name
	}
	if leaf == "" {
		leaf = path.Base(e.Path)
	}
	ext := path.Ext(leaf)
	if strings.EqualFold(ext, ".tdf") || strings.EqualFold(ext, ".lua") {
		leaf = leaf[:len(leaf)-len(ext)]
	}
	return leaf
}

func exportCampaigns(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	var entries []vfs.EntryInfo
	var err error
	if ordered, ok := fs.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		entries, err = ordered.RetailReadDir("camps")
	} else {
		entries, err = fs.ReadDir("camps")
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing camps/: %w", err)
	}
	selected := formats.SelectCampaignEntries(entries, true)
	sel := opts.Selectors
	for _, e := range selected {
		origStem := campaignExportStem(e)
		if !sel.matchCampaign(origStem) {
			continue
		}
		outLogical := "camps/" + origStem + ".lua"
		if isArchiveProvider(e.Source) {
			rep.recordArchiveProvider(outLogical, e.Source.ProviderID())
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		doc, _, err := formats.LoadCampaignFile(fs, e.Path)
		if err != nil {
			return fmt.Errorf("nanolathe: parsing campaign %s: %w", e.Path, err)
		}
		if err := writeExportFile(opts.OutDir, outLogical, formats.FormatCampaignLua(doc)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

func exportUseOnly(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	entries, err := fs.ReadDir("camps/useonly")
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing camps/useonly/: %w", err)
	}
	selected := selectDualEntries(entries, ".tdf")
	sel := opts.Selectors
	for _, e := range selected {
		stem := stripExt(path.Base(e.Path), ".tdf", ".lua")
		if !sel.matchUseOnly(stem) {
			continue
		}
		outLogical := "camps/useonly/" + strings.ToLower(stem) + ".lua"
		if isArchiveProvider(e.Source) {
			rep.recordArchiveProvider(outLogical, e.Source.ProviderID())
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, int64(formats.DefaultTDFLimits().MaxBytes))
		if err != nil {
			return fmt.Errorf("nanolathe: reading %s: %w", e.Path, err)
		}
		luaBytes, err := formats.FormatUseOnlyLua(data)
		if err != nil {
			return fmt.Errorf("nanolathe: parsing useonly %s: %w", e.Path, err)
		}
		if err := writeExportFile(opts.OutDir, outLogical, luaBytes); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

func mapExportStem(e vfs.EntryInfo) string {
	orig := strings.ReplaceAll(strings.TrimSpace(e.OriginalPath), "\\", "/")
	leaf := path.Base(orig)
	if leaf == "" || leaf == "." || leaf == "/" {
		leaf = e.Name
	}
	if leaf == "" {
		leaf = path.Base(e.Path)
	}
	ext := path.Ext(leaf)
	if strings.EqualFold(ext, ".ota") || strings.EqualFold(ext, ".lua") {
		leaf = leaf[:len(leaf)-len(ext)]
	}
	return leaf
}

func exportMaps(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	var entries []vfs.EntryInfo
	var err error
	if ordered, ok := fs.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		entries, err = ordered.RetailReadDir("maps")
	} else {
		entries, err = fs.ReadDir("maps")
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing maps/: %w", err)
	}
	selected := formats.SelectOTAEntries(entries, true)
	sel := opts.Selectors
	for _, e := range selected {
		origStem := mapExportStem(e)
		if !sel.matchMap(origStem) {
			continue
		}
		outLogical := "maps/" + origStem + ".lua"
		if isArchiveProvider(e.Source) {
			rep.recordArchiveProvider(outLogical, e.Source.ProviderID())
		}
		if isLuaLogicalPath(e.Path) {
			evalLimits := luadata.DefaultLimits()
			if maxB := formats.DefaultTDFLimits().MaxBytes; maxB > evalLimits.MaxBytes {
				evalLimits.MaxBytes = maxB
			}
			evalLimits.MaxSteps = 32_000_000
			evalLimits.MaxAllocCells = 4_000_000
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: evalLimits}, rep); err != nil {
				return err
			}
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, int64(formats.DefaultTDFLimits().MaxBytes))
		if err != nil {
			return fmt.Errorf("nanolathe: reading %s: %w", e.Path, err)
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return formats.WithTDFContext(fs, err, e.Path)
		}
		if err := writeExportFile(opts.OutDir, outLogical, formats.FormatOTALua(doc)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}
