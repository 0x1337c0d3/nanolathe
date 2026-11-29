package content

import (
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// compileUnitDiscovery models the first pass's small write set. Unparsed
// gameplay fields keep their allocation zeros [02 R-CAT-01 §4].
func compileUnitDiscovery(section *formats.Section, language string, prov Provenance) *UnitDef {
	name, _ := section.StringValue("unitname", "")
	name = boundedString(name, 31)
	display, _ := section.LanguageString(language, "name", "")
	side, _ := section.StringValue("side", "")
	weight, _ := section.StringValue("ai_weight", "")
	object, present := section.StringValue("objectname", "")
	if !present {
		object = name
	}
	return &UnitDef{
		DefinitionHeader:    DefinitionHeader{CanonicalKey: CanonicalKey(name), Provenance: prov},
		DiscoveryProvenance: prov,
		DiscoveryOnly:       true,
		UnitName:            name,
		Name:                boundedString(display, 31),
		Side:                boundedString(side, 29),
		AIWeight:            boundedString(weight, 63),
		ObjectName:          boundedString(object, 31),
		BuildCostEnergy:     float32(section.IntValue("buildcostenergy", 0)),
		BuildCostMetal:      float32(section.IntValue("buildcostmetal", 0)),
		NoRestrict:          storedFlag(section, "norestrict", false),
		Wacky:               storedFlag(section, "wacky", false),
		Unknown:             unitSourceUnknown(section, language),
	}
}

func compileUnitLuaDiscovery(fs vfs.FSOps, tbl *luadata.Table, logicalPath, language string, prov Provenance) (*UnitDef, error) {
	_, hasCanBuild, err := extractLuaCanBuild(fs, tbl, logicalPath)
	if err != nil {
		return nil, err
	}
	name, hasUnitName := luaString(tbl, "unitname", "")
	if !hasUnitName {
		name, _ = luaString(tbl, "id", "")
	}
	name = boundedString(name, 31)
	display, _ := luaLanguageString(tbl, language, "name", "")
	side, _ := luaString(tbl, "side", "")
	weight, _ := luaString(tbl, "ai_weight", "")
	object, present := luaString(tbl, "objectname", "")
	if !present {
		object = name
	}
	return &UnitDef{
		DefinitionHeader:    DefinitionHeader{CanonicalKey: CanonicalKey(name), Provenance: prov},
		DiscoveryProvenance: prov,
		DiscoveryOnly:       true,
		UnitName:            name,
		Name:                boundedString(display, 31),
		Side:                boundedString(side, 29),
		AIWeight:            boundedString(weight, 63),
		ObjectName:          boundedString(object, 31),
		BuildCostEnergy:     float32(luaInt32(tbl, "buildcostenergy", 0)),
		BuildCostMetal:      float32(luaInt32(tbl, "buildcostmetal", 0)),
		NoRestrict:          luaFlag(tbl, "norestrict", false),
		Wacky:               luaFlag(tbl, "wacky", false),
		Unknown:             unitLuaUnknown(tbl, language, !hasUnitName, hasCanBuild),
	}, nil
}

// compileUnitSecondaryWithCanBuild runs once per sorted record, using its stored name.
// Successful parsing replaces the runtime fields; the explicit discovery-only
// fields below survive. Missing keys use parser defaults, never discovery
// values. There is no admission check or second sort [02 R-CAT-01 §5].
func resolveUnitSecondaryFile(fs vfs.FSOps, luaPath, fbiPath, discoveryPath string) (string, vfs.EntryInfo, bool, bool) {
	if fs == nil {
		return fbiPath, vfs.EntryInfo{}, false, false
	}
	luaInfo, luaErr := fs.Stat(luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	fbiInfo, fbiErr := fs.Stat(fbiPath)
	fbiOK := fbiErr == nil && !fbiInfo.IsDir
	switch {
	case !luaOK && !fbiOK:
		if isLuaPath(discoveryPath) {
			return luaPath, vfs.EntryInfo{}, true, false
		}
		return fbiPath, vfs.EntryInfo{}, false, false
	case luaOK && !fbiOK:
		return luaPath, luaInfo, true, true
	case !luaOK && fbiOK:
		return fbiPath, fbiInfo, false, true
	}
	// Preserve existing synthetic secondaryReadFS (mode == "zero") diagnostics
	// when discovery was an .fbi file and both Stat results report Size == 0.
	if luaInfo.Size == 0 && fbiInfo.Size == 0 && !isLuaPath(discoveryPath) {
		return fbiPath, fbiInfo, false, true
	}
	if mountPrecedence(luaInfo.Source, fbiInfo.Source) < 0 {
		return fbiPath, fbiInfo, false, true
	}
	return luaPath, luaInfo, true, true
}

func compileUnitSecondaryWithCanBuild(fs vfs.FSOps, discovery *UnitDef, language string) ([]string, bool, string, error) {
	luaPath := vfs.ResourcePath("units", discovery.UnitName, "lua")
	fbiPath := vfs.ResourcePath("units", discovery.UnitName, "fbi")
	logicalPath, info, isLua, found := resolveUnitSecondaryFile(fs, luaPath, fbiPath, discovery.DiscoveryProvenance.LogicalPath)
	if !found {
		_, err := fs.Stat(logicalPath)
		reason := "secondary resource not found"
		if err != nil {
			reason = portableContentCause(err).Error()
		}
		return nil, false, unitSecondaryDiagnosticAt(fs, discovery, logicalPath, reason), nil
	}
	if info.IsDir || info.Size <= 0 {
		return nil, false, unitSecondaryDiagnosticAt(fs, discovery, logicalPath, "secondary resource is empty or not a file"), nil
	}

	var secondary *UnitDef
	var canBuild []string
	var hasCanBuild bool
	if isLua {
		tbl, err := evalLuaTable(fs, logicalPath, unitLuaEvalOptions())
		if err != nil {
			return nil, false, "", err
		}
		secondary, canBuild, hasCanBuild, err = compileUnitLua(fs, tbl, logicalPath, language, ProvenanceFrom(info))
		if err != nil {
			return nil, false, "", err
		}
	} else {
		data, err := fs.ReadFileLimit(logicalPath, 1<<20)
		if err != nil {
			return nil, false, unitSecondaryDiagnosticAt(fs, discovery, logicalPath, portableContentCause(err).Error()), nil
		}
		if len(data) == 0 {
			return nil, false, unitSecondaryDiagnosticAt(fs, discovery, logicalPath, "secondary resource read returned no bytes"), nil
		}
		// TODO(question): retail may parse unwritten temporary bytes after a
		// successful short read; their run-specific contents are unknown. Parse
		// only returned bytes under the bounded host policy [02 R-CAT-01 §5].
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return nil, false, "", formats.WithTDFContext(fs, err, logicalPath)
		}
		section := doc.Root.Section("UNITINFO")
		if section == nil {
			return nil, false, unitSecondaryDiagnosticAt(fs, discovery, logicalPath, "secondary resource has no UNITINFO section"), nil
		}
		secondary = compileUnitSection(section, logicalPath, language, ProvenanceFrom(info))
	}
	secondary.DiscoveryProvenance = discovery.DiscoveryProvenance
	secondary.Side = discovery.Side
	secondary.AIWeight = discovery.AIWeight
	secondary.Wacky = discovery.Wacky
	secondary.UnitDefID = discovery.UnitDefID
	// Untyped text follows the active source (for example TEDClass used by
	// host presentation). The discovery-only ai_limit text is the exception
	// because retail does not reread that field [02 R-CAT-01 §5].
	for _, key := range secondary.UnknownKeysSorted() {
		if asciiFoldContent(key) == "ai_limit" {
			delete(secondary.Unknown, key)
		}
	}
	for _, key := range discovery.UnknownKeysSorted() {
		if asciiFoldContent(key) == "ai_limit" {
			if secondary.Unknown == nil {
				secondary.Unknown = make(map[string]string)
			}
			secondary.Unknown[key] = discovery.Unknown[key]
		}
	}
	*discovery = *secondary
	return canBuild, hasCanBuild, "", nil
}

// Discovery-only records keep their authored identity and allocation defaults;
// the host diagnostic explains why no gameplay definition was read
// [02 R-CAT-01 §5], DESIGN_CONTENT_VFS §2.3.
func unitSecondaryDiagnosticAt(fs vfs.FSOps, u *UnitDef, logical, reason string) string {
	if logical == "" {
		if isLuaPath(u.DiscoveryProvenance.LogicalPath) {
			logical = vfs.ResourcePath("units", u.UnitName, "lua")
		} else {
			logical = vfs.ResourcePath("units", u.UnitName, "fbi")
		}
	}
	return fmt.Sprintf("nanolathe: unit secondary definition unavailable: logical path %s, providers searched [%s], expected UNITINFO gameplay definition for unit %q discovered at %s from provider %s: %s",
		logical, strings.Join(searchedProviderIDs(fs, logical), ", "), u.UnitName,
		u.DiscoveryProvenance.LogicalPath, u.DiscoveryProvenance.ProviderID, reason)
}
