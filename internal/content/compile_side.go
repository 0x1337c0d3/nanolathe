// The side (battle interface) compiler.

package content

import (
	"fmt"
	"sort"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// Rect is a corner rectangle stored verbatim as x1,y1,x2,y2 — not normalized,
// so x2 < x1 survives [02 §6 "SIDE and battle interface data"] C8.
type Rect struct {
	X1 int32 // x1 integer default 0 [02 §6]
	Y1 int32 // y1 integer default 0 [02 §6]
	X2 int32 // x2 integer default 0 [02 §6]
	Y2 int32 // y2 integer default 0 [02 §6]
}

// SideDef is a compiled side definition [02 §6 "SIDE and battle interface data"] C8.
// DefinitionHeader must be the first field per catalog convention [02 §5].
type SideDef struct {
	DefinitionHeader
	Index       int    // SIDE ordinal, 0 for SIDE0 etc [02 §6]
	Name        string // name string [02 §6]
	NamePrefix  string // nameprefix string [02 §6]
	Commander   string // commander string — unit name of that side's commander [02 §6]
	IntGAF      string // intgaf string default empty — side's interface GAF, binds PANELTOP/PANELSIDE/PANELBOT [02 §6]
	Font        string // font string — missing font is fatal [GAP T14] C8
	FontGUI     string // fontgui string [02 §6]
	EnergyColor int32  // energycolor integer default 0 — palette index for ENERGYBAR inner bar [02 §6]
	MetalColor  int32  // metalcolor integer default 0 — palette index for METALBAR [02 §6]
	BaseHeight  int32  // baseheight from [GENERAL] integer default 480 [02 §6]

	// Anchors holds the 30 mandatory interface anchors, each stored verbatim
	// as x1,y1,x2,y2 corners — not normalized [02 §6] C8.
	// Keys are the anchor names as authored (upper case in retail, canonicalized via CanonicalKey for lookup).
	// Every side has exactly 30 entries after successful compilation.
	Anchors map[string]Rect
}

// sideAnchorNames is the exact 30 mandatory anchors [02 §6] C8.
// Order is the retail file order observed in gamedata/sidedata.tdf and the
// research's direct + helper split; hash and validation use this order for
// determinism, but the map holds them by canonical key.
var sideAnchorNames = [30]string{
	"LOGO",
	"ENERGYBAR",
	"ENERGYNUM",
	"ENERGYMAX",
	"ENERGY0",
	"METALBAR",
	"METALNUM",
	"METALMAX",
	"METAL0",
	"TOTALUNITS",
	"TOTALTIME",
	"ENERGYPRODUCED",
	"ENERGYCONSUMED",
	"METALPRODUCED",
	"METALCONSUMED",
	"LOGO2",
	"UNITNAME",
	"DAMAGEBAR",
	"UNITMETALMAKE",
	"UNITMETALUSE",
	"UNITENERGYMAKE",
	"UNITENERGYUSE",
	"MISSIONTEXT",
	"UNITNAME2",
	"DAMAGEBAR2",
	"NAME",
	"DESCRIPTION",
	"RELOAD1",
	"RELOAD2",
	"RELOAD3",
}

// Anchor returns the rect for an anchor name (case-insensitive via CanonicalKey).
func (s *SideDef) Anchor(name string) (Rect, bool) {
	if s.Anchors == nil {
		return Rect{}, false
	}
	r, ok := s.Anchors[CanonicalKey(name)]
	return r, ok
}

// AnchorKeysSorted returns anchor names_sorted for deterministic iteration (I1).
func (s *SideDef) AnchorKeysSorted() []string {
	if s.Anchors == nil {
		return nil
	}
	keys := make([]string, 0, len(s.Anchors))
	for k := range s.Anchors {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// compileSideSection compiles a single SIDE section into a SideDef.
// It uses only typed accessors from formats/tdf_typed.go [02 §4].
func compileSideSection(section *formats.Section, ordinal int, prov Provenance, baseHeight int32) (*SideDef, error) {
	// Per-side scalar keys [02 §6 "SIDE and battle interface data"].
	// Use typed accessors only from formats/tdf_typed.go.
	name, _ := section.StringValue("name", "")
	namePrefix, _ := section.StringValue("nameprefix", "")
	commander, _ := section.StringValue("commander", "")
	intgaf, _ := section.StringValue("intgaf", "")
	font, hasFont := section.StringValue("font", "")
	fontGUI, _ := section.StringValue("fontgui", "")
	energyColor := section.IntValue("energycolor", 0)
	metalColor := section.IntValue("metalcolor", 0)

	// Retain each loader's authored byte boundary [02 §6].
	name = boundedString(name, 29)
	namePrefix = boundedString(namePrefix, 3)
	commander = boundedString(commander, 31)
	font = boundedString(font, 255)

	// TODO(question): an absent font key skips the retail load and retains
	// prior state; trace startup/reload first readers before replacing this
	// existing deterministic host rejection [02 §6]. Present missing media
	// remains fatal at the HUD's asset load.
	if !hasFont || trimTDFSemantic(font) == "" {
		return nil, fmt.Errorf("content: side SIDE%d: missing font is fatal [GAP T14]", ordinal)
	}

	anchors := make(map[string]Rect, len(sideAnchorNames))
	for _, anchorName := range sideAnchorNames {
		sub := section.Section(anchorName)
		if sub == nil {
			return nil, fmt.Errorf("content: side SIDE%d: missing anchor %s is fatal [02 §6] C8", ordinal, anchorName)
		}
		// Every anchor is a subsection holding four integer keys x1,y1,x2,y2 — corner rectangles, not origin-plus-size [02 §6].
		// All four default to 0, stored verbatim — not normalized, so x2 < x1 survives [02 §6] C8.
		x1 := sub.IntValue("x1", 0)
		y1 := sub.IntValue("y1", 0)
		x2 := sub.IntValue("x2", 0)
		y2 := sub.IntValue("y2", 0)
		anchors[CanonicalKey(anchorName)] = Rect{X1: x1, Y1: y1, X2: x2, Y2: y2}
	}

	sideKey := fmt.Sprintf("SIDE%d", ordinal)
	sd := &SideDef{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey(sideKey),
			Provenance:   prov,
		},
		Index:       ordinal,
		Name:        name,
		NamePrefix:  namePrefix,
		Commander:   commander,
		IntGAF:      intgaf,
		Font:        font,
		FontGUI:     fontGUI,
		EnergyColor: energyColor,
		MetalColor:  metalColor,
		BaseHeight:  baseHeight,
		Anchors:     anchors,
	}
	hashSideDef(sd)
	return sd, nil
}

func compileLuaSideSection(fs vfs.FSOps, tbl *luadata.Table, logicalPath string, ordinal int, prov Provenance, baseHeight int32) (*SideDef, error) {
	name, _ := luaString(tbl, "name", "")
	namePrefix, _ := luaString(tbl, "nameprefix", "")
	commander, _ := luaString(tbl, "commander", "")
	intgaf, _ := luaString(tbl, "intgaf", "")
	font, hasFont := luaString(tbl, "font", "")
	fontGUI, _ := luaString(tbl, "fontgui", "")
	energyColor := luaInt32(tbl, "energycolor", 0)
	metalColor := luaInt32(tbl, "metalcolor", 0)

	name = boundedString(name, 29)
	namePrefix = boundedString(namePrefix, 3)
	commander = boundedString(commander, 31)
	font = boundedString(font, 255)

	if !hasFont || trimTDFSemantic(font) == "" {
		return nil, fmt.Errorf("content: side SIDE%d: missing font is fatal [GAP T14]", ordinal)
	}

	var anchorsTbl *luadata.Table
	if entry, ok := lookupLuaField(tbl, "anchors"); ok && !entry.Value.IsNil() {
		t, isTbl := entry.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, tbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        entry.Line,
				Column:      entry.Column,
				Msg:         fmt.Sprintf("side SIDE%d anchors must be a table, got %s", ordinal, entry.Value.Kind()),
			}, logicalPath)
		}
		anchorsTbl = t
	}

	anchors := make(map[string]Rect, len(sideAnchorNames))
	for _, anchorName := range sideAnchorNames {
		var subEntry luadata.Entry
		var ok bool
		if anchorsTbl != nil {
			subEntry, ok = lookupLuaField(anchorsTbl, anchorName)
		}
		if !ok {
			subEntry, ok = lookupLuaField(tbl, anchorName)
		}
		if !ok || subEntry.Value.IsNil() {
			return nil, fmt.Errorf("content: side SIDE%d: missing anchor %s is fatal [02 §6] C8", ordinal, anchorName)
		}
		sub, isTbl := subEntry.Value.AsTable()
		if !isTbl {
			errTbl := anchorsTbl
			if errTbl == nil {
				errTbl = tbl
			}
			return nil, luaTableContext(fs, errTbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        subEntry.Line,
				Column:      subEntry.Column,
				Msg:         fmt.Sprintf("side SIDE%d anchor %s must be a table, got %s", ordinal, anchorName, subEntry.Value.Kind()),
			}, logicalPath)
		}
		x1 := luaInt32(sub, "x1", 0)
		y1 := luaInt32(sub, "y1", 0)
		x2 := luaInt32(sub, "x2", 0)
		y2 := luaInt32(sub, "y2", 0)
		anchors[CanonicalKey(anchorName)] = Rect{X1: x1, Y1: y1, X2: x2, Y2: y2}
	}

	sideKey := fmt.Sprintf("SIDE%d", ordinal)
	sd := &SideDef{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey(sideKey),
			Provenance:   prov,
		},
		Index:       ordinal,
		Name:        name,
		NamePrefix:  namePrefix,
		Commander:   commander,
		IntGAF:      intgaf,
		Font:        font,
		FontGUI:     fontGUI,
		EnergyColor: energyColor,
		MetalColor:  metalColor,
		BaseHeight:  baseHeight,
		Anchors:     anchors,
	}
	hashSideDef(sd)
	return sd, nil
}

func hashSideDef(sd *SideDef) {
	// Hash over canonical bytes including defaults, independent of map iteration (I1) [02 §5] C12.
	// Never range the map directly — use fixed anchor order.
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%s|%s|%s|%s|%s|%s|%d|%d|%d|", sd.CanonicalKey, sd.Index, sd.Name, sd.NamePrefix, sd.Commander, sd.IntGAF, sd.Font, sd.FontGUI, sd.EnergyColor, sd.MetalColor, sd.BaseHeight)
	for _, anchorName := range sideAnchorNames {
		ck := CanonicalKey(anchorName)
		r := sd.Anchors[ck]
		fmt.Fprintf(&b, "%s:%d,%d,%d,%d|", ck, r.X1, r.Y1, r.X2, r.Y2)
	}
	sd.Hash = HashDefinition([]byte(b.String()))
}

func compileLuaSidesList(fs vfs.FSOps, root *luadata.Table, logicalPath string, prov Provenance, baseHeight int32, startOrdinal int) ([]*SideDef, error) {
	var sides []*SideDef
	if entry, ok := lookupLuaField(root, "sides"); ok {
		if entry.Value.IsNil() {
			return nil, nil
		}
		sidesTbl, isTbl := entry.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, root, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        entry.Line,
				Column:      entry.Column,
				Msg:         fmt.Sprintf("field %q must be a table, got %s", "sides", entry.Value.Kind()),
			}, logicalPath)
		}
		for _, e := range sidesTbl.IPairs() {
			sideTbl, isTbl := e.Value.AsTable()
			if !isTbl {
				return nil, luaTableContext(fs, sidesTbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        e.Line,
					Column:      e.Column,
					Msg:         fmt.Sprintf("side entry must be a table, got %s", e.Value.Kind()),
				}, logicalPath)
			}
			sd, err := compileLuaSideSection(fs, sideTbl, logicalPath, startOrdinal+len(sides), prov, baseHeight)
			if err != nil {
				return nil, err
			}
			sides = append(sides, sd)
		}
		return sides, nil
	}
	for i := 0; ; i++ {
		e, ok := lookupLuaField(root, fmt.Sprintf("SIDE%d", i))
		if !ok || e.Value.IsNil() {
			break
		}
		sideTbl, isTbl := e.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, root, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("SIDE%d must be a table, got %s", i, e.Value.Kind()),
			}, logicalPath)
		}
		sd, err := compileLuaSideSection(fs, sideTbl, logicalPath, startOrdinal+len(sides), prov, baseHeight)
		if err != nil {
			return nil, err
		}
		sides = append(sides, sd)
	}
	return sides, nil
}

// CompileSides compiles sides from gamedata/sidedata.lua or gamedata/sidedata.tdf
// [02 §6 "SIDE and battle interface data"] C8.
func CompileSides(fs vfs.FSOps) ([]*SideDef, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	chosenPath, info, isLua, found := resolveDualFile(fs, "gamedata/sidedata.lua", "gamedata/sidedata.tdf")
	if !found {
		if _, err := fs.Stat("gamedata/sidedata.tdf"); err != nil {
			return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", err)
		}
		return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", vfs.ErrNotFound)
	}
	prov := ProvenanceFrom(info)
	if isLua {
		root, err := evalLuaTable(fs, chosenPath, defaultLuaEvalOptions())
		if err != nil {
			return nil, err
		}
		baseHeight := int32(480)
		if _, hasBH := lookupLuaField(root, "baseheight"); hasBH {
			baseHeight = luaInt32(root, "baseheight", 480)
		} else if genEntry, ok := lookupLuaField(root, "general"); ok && !genEntry.Value.IsNil() {
			if genTbl, isTbl := genEntry.Value.AsTable(); isTbl {
				baseHeight = luaInt32(genTbl, "baseheight", 480)
			}
		}
		sides, err := compileLuaSidesList(fs, root, chosenPath, prov, baseHeight, 0)
		if err != nil {
			return nil, err
		}
		return appendFactionSides(fs, sides, baseHeight)
	}

	data, err := fs.ReadFileLimit(chosenPath, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return nil, formats.WithTDFContext(fs, err, chosenPath)
	}
	// Optional [GENERAL] baseheight integer default 480 [02 §6].
	baseHeight := int32(480)
	if general := doc.Root.Section("GENERAL"); general != nil {
		baseHeight = general.IntValue("baseheight", 480)
	}
	// SIDE0..N to first gap [02 §6] C8.
	var sides []*SideDef
	for i := 0; ; i++ {
		sideName := fmt.Sprintf("SIDE%d", i)
		section := doc.Root.Section(sideName)
		if section == nil {
			break
		}
		sd, err := compileSideSection(section, i, prov, baseHeight)
		if err != nil {
			return nil, err
		}
		sides = append(sides, sd)
	}
	return appendFactionSides(fs, sides, baseHeight)
}

// MaxComposedSides bounds the sides faction declarations may bring the
// battle to: skirmish reserves ordinal 10 for players with no playable side,
// so composed sides stay below it (§5.8).
const MaxComposedSides = 10

// appendFactionSides adds each faction declaration's SIDE0..N, to its first
// gap, after the base game's sides, in declaration order. A faction side
// takes the next ordinal and the base [GENERAL] interface height; its name
// must be new (docs/DESIGN_MODS_MUTATORS.md §5.8).
func appendFactionSides(fs vfs.FSOps, sides []*SideDef, baseHeight int32) ([]*SideDef, error) {
	factions, err := DiscoverFactions(fs)
	if err != nil || len(factions) == 0 {
		return sides, err
	}
	admitFactionSide := func(sd *SideDef, prov Provenance) error {
		for _, prior := range sides {
			if CanonicalKey(prior.Name) == CanonicalKey(sd.Name) {
				return factionDuplicate("side", sd.Name, prov.LogicalPath, prior.Provenance)
			}
		}
		if len(sides) >= MaxComposedSides {
			return fmt.Errorf("nanolathe: faction sides exceed the skirmish side ordinals: logical path %s, providers searched [%s], expected at most %d sides in all", prov.LogicalPath, prov.ProviderID, MaxComposedSides)
		}
		sides = append(sides, sd)
		return nil
	}
	for _, f := range factions {
		chosenPath, info, isLua, found := resolveDualFile(fs, f.Dir+"/"+factionSidesLua, f.Dir+"/"+factionSides)
		if !found {
			continue
		}
		if isLua {
			prov := ProvenanceFrom(info)
			froot, err := evalLuaTable(fs, chosenPath, defaultLuaEvalOptions())
			if err != nil {
				return nil, err
			}
			added, err := compileLuaSidesList(fs, froot, chosenPath, prov, baseHeight, len(sides))
			if err != nil {
				return nil, err
			}
			for _, sd := range added {
				if err := admitFactionSide(sd, prov); err != nil {
					return nil, err
				}
			}
			continue
		}
		doc, prov, ok, err := factionFragment(fs, f, factionSides, 1<<20)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for i := 0; ; i++ {
			section := doc.Root.Section(fmt.Sprintf("SIDE%d", i))
			if section == nil {
				break
			}
			sd, err := compileSideSection(section, len(sides), prov, baseHeight)
			if err != nil {
				return nil, err
			}
			if err := admitFactionSide(sd, prov); err != nil {
				return nil, err
			}
		}
	}
	return sides, nil
}
