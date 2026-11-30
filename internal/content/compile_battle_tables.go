// The LOS and meteor battle-table compilers [02 §6] [PLAN_02 C15].

package content

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// LOSTable is one compiled LOS table [02 "SIDE and battle interface data"] [fmt tdf] [PLAN_02 C15].
// Each retail table is a list of integer triples/lines authored as
// lineN= a, b, c, d, ... ; the first value in a line is the entry count
// but the compiler preserves the full integer list verbatim so Phase 5
// can apply the terrain-ray clamping [03 §3.2] C2 without re-parsing (I8).
type LOSTable struct {
	TableNum int       // 1 for TABLE1 etc; TABLE d+1 fills zero-based slot d [03 R-COMP-02 §1]
	NumLines int32     // numlines integer default 0 [02 §6]
	Lines    [][]int32 // named declared slots, then unused authored lines [03 R-VIS-01 §3]
}

// LOSTables is the compiled gamedata/los.tdf [02 §6] [PLAN_02 C15] [GAP T14].
// DefinitionHeader must be the first field per catalog convention [02 §5].
// Provenance is the winning gamedata/los.tdf provider.
type LOSTables struct {
	DefinitionHeader
	NumTables int32 // TABLEINFO numtables integer default 0, retains source precision [PLAN_02 C15]
	// Tables is the loader's zero-based table list: slot d holds the section
	// named TABLE d+1, with an empty record where that section is absent
	// [03 R-COMP-02 §1]. Sections outside the declared range are appended
	// after the slots in ascending order so nothing authored is lost (SC9);
	// no reader addresses them. The clamp bound is signed-word NumTables,
	// never len (I1) [03 R-VIS-01 §3].
	Tables []LOSTable
}

// MeteorDefaults is the compiled gamedata/meteor.tdf [02 §6] [PLAN_02 C15].
// DefinitionHeader must be first field [02 §5]. Values retain source precision
// and are not re-parsed by combat [PLAN_02 C15] (I8).
type MeteorDefaults struct {
	DefinitionHeader
	// DefaultPresent distinguishes a missing file/section, which leaves a
	// selected mission record unchanged, from a present record with bad values.
	// DefaultValid is deferred validation: an invalid default is fatal only when
	// a selected schema asks for whole-record substitution [02 §6][06 §6.5].
	DefaultPresent bool
	DefaultValid   bool
	MeteorWeapon   string  // MeteorWeapon string, empty is a valid present value [02 §6]
	MeteorRadius   int32   // MeteorRadius integer default 0 [02 §6]
	MeteorDensity  float32 // source single store [06 §6.5]
	MeteorDuration float32 // source single store [06 §6.5]
	MeteorInterval float32 // source single store [06 §6.5]
}

// losLineValueBytes is the consumer's maximum copied value, before tokenization
// [03 R-VIS-01 §3]. The content profile's file cap does not change it.
const losLineValueBytes = 511

// parseLOSLine parses a LOS line value like " 1, 0, 1" or " 2, 0, 1, 0, 2" into ints.
// Comma and ASCII space independently delimit tokens [03 R-VIS-01 §3].
// ParseTDFInteger tolerates trailing junk and returns 0 for unparsable tokens [02 §4].
func parseLOSLine(value string) []int32 {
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

// compileLOSTable compiles one [TABLE<n>] section [02 §6] [fmt tdf].
//
// The declared signed-word count selects line1..lineN by name, preserving
// empty holes [03 R-VIS-01 §3]. Unused authored assignments follow those slots
// as hash metadata; the raster never consumes them (SC9, I1).
func compileLOSTable(sec *formats.Section, num int) LOSTable {
	t := LOSTable{TableNum: num}
	t.NumLines = sec.IntValue("numlines", 0)
	type lineEntry struct {
		idx   int
		key   string
		value string
	}
	var lines []lineEntry
	for _, it := range sec.Items {
		if it.Kind != formats.Assignment {
			continue
		}
		lk := CanonicalKey(it.Key)
		if !strings.HasPrefix(lk, "line") {
			continue
		}
		suf := trimTDFSemantic(it.Key[len("line"):])
		idx := int(formats.ParseTDFInteger(suf))
		if idx <= 0 {
			continue
		}
		lines = append(lines, lineEntry{idx: idx, key: lk, value: it.Value})
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].idx < lines[j].idx })
	slots := max(0, int(int16(t.NumLines)))
	t.Lines = make([][]int32, slots, slots+len(lines))
	used := make([]bool, len(lines))
	for i := 0; i < slots; i++ {
		key := fmt.Sprintf("line%d", i+1)
		value, present := sec.FirstValue(key)
		if !present {
			continue
		}
		t.Lines[i] = parseLOSLine(value[:min(len(value), losLineValueBytes)])
		first := sort.Search(len(lines), func(j int) bool { return lines[j].idx >= i+1 })
		for j := first; j < len(lines) && lines[j].idx == i+1; j++ {
			if !used[j] && lines[j].key == key && lines[j].value == value {
				// A shortened consumer value keeps its complete authored
				// integer list as unreachable hash metadata after the slots.
				used[j] = len(value) <= losLineValueBytes
				break
			}
		}
	}
	for i, le := range lines {
		if !used[i] {
			t.Lines = append(t.Lines, parseLOSLine(le.value))
		}
	}
	return t
}

// CompileLOSTables compiles gamedata/los.tdf into LOSTables [02 §6] [PLAN_02 C15].
// The file is an ordinary TDF with [TABLEINFO] { numtables=9 } and [TABLE1]...
// sections each with numlines and line1..lineN [research/formats/tdf.md LOS.TDF].
//
// The compiled list reproduces the loader's storage: it sizes the list to the
// declared numtables and fills zero-based slot d from the section it names by
// building "TABLE" followed by d+1, so slot d holds TABLE d+1 and a name the
// loader never builds is never read [03 R-COMP-02 §1]. File order carries no
// meaning, and a numbering gap leaves that slot's empty line list rather than
// shifting later tables down. The reference install declares nine and ships
// twelve, so its TABLE10..TABLE12 are unreachable residue; they are kept after
// the slots, in ascending order, so nothing authored is lost (SC9). Phase 5
// consumes this compiled form and does not re-parse (I8) [03 §3.2] C2.
//
// The authored LOS table is required by the terrain-ray visibility path. A
// missing or malformed file is therefore returned as a provenance-rich content
// error; fixtures must provide an authored table [03 §3.2][PLAN_05 C2].
//
// No stock table, line or point census limits authored content. The retail
// loader uses three nested dynamic arrays: it resizes the table list to the declared numtables, a table's line
// list to its declared numlines, and a line's point list to the pairs the line
// spells [03 R-COMP-02 §1]. A content set that authors ninety tables is
// therefore read the same way a nine-table one is. The count widths and
// unresolved malformed-allocation boundaries are described in [03 R-VIS-01 §3].
//
// The content read bound is limits.LOSBytes, the content profile's battle-table
// read cap; RetailLimits() is the retail baseline. Only the cap moves with the
// profile — the compiled shape, the slot fill and the hash do not.
func CompileLOSTables(fs vfs.FSOps, limits Limits) (*LOSTables, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	limits, err := limits.normalize()
	if err != nil {
		return nil, err
	}
	chosenPath, info, isLua, found := resolveDualFile(fs, "gamedata/los.lua", "gamedata/los.tdf")
	if found && isLua {
		return compileLuaLOSTables(fs, chosenPath, ProvenanceFrom(info), limits)
	}
	target := "gamedata/los.tdf"
	if found {
		target = chosenPath
	}
	data, err := fs.ReadFileLimit(target, limits.LOSBytes)
	if err != nil {
		return nil, requiredContentError(fs, target, "retail LOS.TDF terrain-ray tables", err)
	}
	prov := Provenance{}
	if found {
		prov = ProvenanceFrom(info)
	} else if st, statErr := fs.Stat(target); statErr == nil {
		prov = ProvenanceFrom(st)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return nil, requiredContentError(fs, "gamedata/los.tdf", "retail LOS.TDF terrain-ray tables", formats.WithTDFFile(err, "gamedata/los.tdf"))
	}
	var numTables int32
	if sec := doc.Root.Section("TABLEINFO"); sec != nil {
		numTables = sec.IntValue("numtables", 0) // typed accessor only [02 §4]
	}
	// Discover every TABLE<N> section for the residue pass below; the slots
	// themselves are filled by name, the way the loader builds them.
	type rawTbl struct {
		num     int
		section *formats.Section
	}
	var raws []rawTbl
	highest := 0
	for _, sec := range doc.Root.Sections() {
		lower := CanonicalKey(sec.Name)
		if !strings.HasPrefix(lower, "table") {
			continue
		}
		suffix := trimTDFSemantic(sec.Name[len("table"):])
		// TABLEINFO is handled above, not a table.
		if CanonicalKey(suffix) == "info" {
			continue
		}
		n := int(formats.ParseTDFInteger(suffix))
		if n <= 0 {
			// Non-numeric TABLE suffix — skip; not part of LOS family.
			continue
		}
		if n > highest {
			highest = n
		}
		raws = append(raws, rawTbl{num: n, section: sec})
	}
	// Stable so two sections carrying the same number keep file order (I1).
	sort.SliceStable(raws, func(i, j int) bool { return raws[i].num < raws[j].num })

	slots := int(int16(numTables))
	if slots < 0 {
		slots = 0
	}
	if slots > highest {
		// A declared slot no section fills reads as the empty line list whether
		// or not a record is materialized, so the list stops at the highest
		// authored number: a mistyped numtables cannot force an unbounded
		// allocation here. The clamp bound stays the narrowed NumTables.
		slots = highest
	}
	tables := make([]LOSTable, 0, slots+len(raws))
	filled := make(map[*formats.Section]bool, slots) // build-time only, never ranged (I1)
	for d := 0; d < slots; d++ {
		// The loader builds the section name from the slot: slot d asks for
		// TABLE d+1 [03 R-COMP-02 §1]. An absent section leaves the slot's
		// empty line list.
		t := LOSTable{TableNum: d + 1}
		if sec := doc.Root.Section(fmt.Sprintf("TABLE%d", d+1)); sec != nil {
			t = compileLOSTable(sec, d+1)
			filled[sec] = true
		}
		tables = append(tables, t)
	}
	// Sections the loader never names — numbers past the declared count, and
	// any duplicate the name lookup skipped — are retained after the slots so
	// nothing authored is lost (SC9). No reader addresses them.
	for _, r := range raws {
		if filled[r.section] {
			continue
		}
		tables = append(tables, compileLOSTable(r.section, r.num))
	}
	lt := &LOSTables{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey("los"),
			Provenance:   prov,
		},
		NumTables: numTables,
		Tables:    tables,
	}
	// Hash over canonical bytes including numtables and per-table lines (I1) [02 §5] C12.
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|", lt.CanonicalKey, lt.NumTables)
	for _, t := range lt.Tables {
		fmt.Fprintf(&b, "table%d:lines=%d|", t.TableNum, t.NumLines)
		for i, line := range t.Lines {
			fmt.Fprintf(&b, "line%d:", i+1)
			for j, v := range line {
				if j > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "%d", v)
			}
			b.WriteByte('|')
		}
	}
	lt.Hash = HashDefinition([]byte(b.String()))
	return lt, nil
}

// CompileMeteor compiles gamedata/meteor.tdf into MeteorDefaults [02 §6] [PLAN_02 C15].
// The file is an ordinary TDF with a single [Default] section containing
// MeteorWeapon (string), MeteorRadius (integer), MeteorDensity/Duration/Interval
// (floatings) [research/formats/tdf.md METEOR.TDF]. Values retain source
// precision and are not re-parsed by combat [PLAN_02 C15] (I8).
//
// A missing file or [Default] section records no default without error. Other
// read failures remain compilation failures. A present but invalid block is
// retained for the selected-schema startup path to reject if it is needed;
// otherwise a complete authored schema is valid without it [02 §6][06 §6.5].
//
// limits.LOSBytes is the read cap, the same one the LOS table is read under: a
// content set that raises one raises both.
func CompileMeteor(fs vfs.FSOps, limits Limits) (*MeteorDefaults, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	limits, err := limits.normalize()
	if err != nil {
		return nil, err
	}
	chosenPath, info, isLua, found := resolveDualFile(fs, "gamedata/meteor.lua", "gamedata/meteor.tdf")
	if found && isLua {
		return compileLuaMeteor(fs, chosenPath, ProvenanceFrom(info), limits)
	}
	target := "gamedata/meteor.tdf"
	if found {
		target = chosenPath
	}
	data, err := fs.ReadFileLimit(target, limits.LOSBytes)
	if err != nil {
		if !errors.Is(err, vfs.ErrNotFound) {
			return nil, requiredContentError(fs, target, "retail METEOR.TDF default table", err)
		}
		md := &MeteorDefaults{}
		md.CanonicalKey = CanonicalKey("meteor")
		md.Hash = HashDefinition([]byte(md.CanonicalKey + "|present=false|"))
		return md, nil
	}
	prov := Provenance{}
	if found {
		prov = ProvenanceFrom(info)
	} else if st, statErr := fs.Stat(target); statErr == nil {
		prov = ProvenanceFrom(st)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return nil, formats.WithTDFContext(fs, err, "gamedata/meteor.tdf")
	}
	md := &MeteorDefaults{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey("meteor"),
			Provenance:   prov,
		},
	}
	// Section may be [Default] or [DEFAULT]; case-insensitive [02 §3].
	sec := doc.Root.Section("default")
	if sec == nil {
		var b strings.Builder
		fmt.Fprintf(&b, "%s|present=false|", md.CanonicalKey)
		md.Hash = HashDefinition([]byte(b.String()))
		return md, nil
	}
	md.DefaultPresent = true
	var hasWeapon bool
	md.MeteorWeapon, hasWeapon = sec.StringValue("MeteorWeapon", "")
	// A missing weapon is the fatal branch that precedes all numeric reads when
	// this block is selected. Keep that semantic outcome through compilation;
	// an unused bad block remains admissible [02 §6][06 §6.5].
	if hasWeapon {
		md.MeteorRadius = sec.IntValue("MeteorRadius", 0)                // typed int accessor [02 §4]
		md.MeteorDensity = float32(sec.FloatValue("MeteorDensity", 0))   // source single store [06 §6.5]
		md.MeteorDuration = float32(sec.FloatValue("MeteorDuration", 0)) // source single store [06 §6.5]
		md.MeteorInterval = float32(sec.FloatValue("MeteorInterval", 0)) // source single store [06 §6.5]
		md.DefaultValid = md.MeteorRadius != 0 && md.MeteorDensity != 0 && md.MeteorDuration != 0 && md.MeteorInterval != 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s|present=%t|valid=%t|%s|%d|%08x|%08x|%08x|", md.CanonicalKey, md.DefaultPresent, md.DefaultValid, md.MeteorWeapon, md.MeteorRadius, math.Float32bits(md.MeteorDensity), math.Float32bits(md.MeteorDuration), math.Float32bits(md.MeteorInterval))
	md.Hash = HashDefinition([]byte(b.String()))
	return md, nil
}

func compileLuaLOSTables(fs vfs.FSOps, logicalPath string, prov Provenance, limits Limits) (*LOSTables, error) {
	opts := defaultLuaEvalOptions()
	if limits.LOSBytes > 0 {
		opts.Limits.MaxBytes = int(limits.LOSBytes)
	}
	root, err := evalLuaTable(fs, logicalPath, opts)
	if err != nil {
		return nil, err
	}

	numTables := luaInt32(root, "numtables", 0)
	if infoEntry, ok := lookupLuaField(root, "tableinfo"); ok && !infoEntry.Value.IsNil() {
		if infoTbl, isTbl := infoEntry.Value.AsTable(); isTbl {
			numTables = luaInt32(infoTbl, "numtables", numTables)
		}
	}

	tablesContainer := root
	if tblEntry, ok := lookupLuaField(root, "tables"); ok && !tblEntry.Value.IsNil() {
		sub, isTbl := tblEntry.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, root, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        tblEntry.Line,
				Column:      tblEntry.Column,
				Msg:         fmt.Sprintf("field %q must be a table, got %s", "tables", tblEntry.Value.Kind()),
			}, logicalPath)
		}
		tablesContainer = sub
	}

	type rawLuaTbl struct {
		num int
		tbl *luadata.Table
	}
	var raws []rawLuaTbl
	highest := 0
	for _, e := range tablesContainer.Entries() {
		if e.Value.IsNil() {
			continue
		}
		var n int
		switch e.Key.Kind() {
		case luadata.KindInt:
			iv, _ := e.Key.AsInt64()
			n = int(iv)
		case luadata.KindString:
			ks := CanonicalKey(e.Key.String())
			if ks == "numtables" || ks == "tableinfo" || ks == "tables" {
				continue
			}
			if strings.HasPrefix(ks, "table") {
				suf := trimTDFSemantic(ks[len("table"):])
				if CanonicalKey(suf) == "info" {
					continue
				}
				n = int(formats.ParseTDFInteger(suf))
			} else if parsed, convErr := strconv.Atoi(ks); convErr == nil {
				n = parsed
			}
		}
		if n <= 0 {
			continue
		}
		st, isTbl := e.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, tablesContainer, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("LOS table %d must be a table, got %s", n, e.Value.Kind()),
			}, logicalPath)
		}
		if n > highest {
			highest = n
		}
		raws = append(raws, rawLuaTbl{num: n, tbl: st})
	}
	sort.SliceStable(raws, func(i, j int) bool { return raws[i].num < raws[j].num })

	slots := int(int16(numTables))
	if slots < 0 {
		slots = 0
	}
	if slots > highest {
		slots = highest
	}

	byNum := make(map[int]int, len(raws))
	for i, r := range raws {
		byNum[r.num] = i // last entry wins, matching TDF Section lookup
	}

	tables := make([]LOSTable, 0, slots+len(raws))
	filled := make([]bool, len(raws))
	for d := 0; d < slots; d++ {
		t := LOSTable{TableNum: d + 1}
		if idx, ok := byNum[d+1]; ok {
			var compileErr error
			t, compileErr = compileLuaLOSTable(fs, raws[idx].tbl, d+1, logicalPath)
			if compileErr != nil {
				return nil, compileErr
			}
			filled[idx] = true
		}
		tables = append(tables, t)
	}
	for i, r := range raws {
		if filled[i] {
			continue
		}
		t, compileErr := compileLuaLOSTable(fs, r.tbl, r.num, logicalPath)
		if compileErr != nil {
			return nil, compileErr
		}
		tables = append(tables, t)
	}

	lt := &LOSTables{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey("los"),
			Provenance:   prov,
		},
		NumTables: numTables,
		Tables:    tables,
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|", lt.CanonicalKey, lt.NumTables)
	for _, t := range lt.Tables {
		fmt.Fprintf(&b, "table%d:lines=%d|", t.TableNum, t.NumLines)
		for i, line := range t.Lines {
			fmt.Fprintf(&b, "line%d:", i+1)
			for j, v := range line {
				if j > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "%d", v)
			}
			b.WriteByte('|')
		}
	}
	lt.Hash = HashDefinition([]byte(b.String()))
	return lt, nil
}

func compileLuaLOSTable(fs vfs.FSOps, st *luadata.Table, num int, logicalPath string) (LOSTable, error) {
	t := LOSTable{TableNum: num}
	linesTbl := st
	hasExplicitNumLines := false
	if nlEntry, ok := lookupLuaField(st, "numlines"); ok && !nlEntry.Value.IsNil() {
		t.NumLines = luaValueInt32(nlEntry.Value)
		hasExplicitNumLines = true
	}
	if lEntry, ok := lookupLuaField(st, "lines"); ok && !lEntry.Value.IsNil() {
		lt, isTbl := lEntry.Value.AsTable()
		if !isTbl {
			return t, luaTableContext(fs, st, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        lEntry.Line,
				Column:      lEntry.Column,
				Msg:         fmt.Sprintf("LOS table %d field \"lines\" must be a table, got %s", num, lEntry.Value.Kind()),
			}, logicalPath)
		}
		linesTbl = lt
	}

	type parsedLine struct {
		idx  int
		vals []int32
	}
	var parsed []parsedLine
	maxIdx := 0
	for _, le := range linesTbl.Entries() {
		if le.Value.IsNil() {
			continue
		}
		var idx int
		switch le.Key.Kind() {
		case luadata.KindInt:
			iv, _ := le.Key.AsInt64()
			idx = int(iv)
		case luadata.KindString:
			ks := CanonicalKey(le.Key.String())
			if ks == "numlines" || ks == "lines" {
				continue
			}
			if strings.HasPrefix(ks, "line") {
				idx = int(formats.ParseTDFInteger(trimTDFSemantic(ks[len("line"):])))
			}
		}
		if idx <= 0 {
			continue
		}
		var vals []int32
		if s, isStr := le.Value.AsString(); isStr {
			vals = parseLOSLine(s[:min(len(s), losLineValueBytes)])
		} else if arr, isTbl := le.Value.AsTable(); isTbl {
			items := arr.IPairs()
			if len(items) > 0 {
				vals = make([]int32, 0, len(items))
				for _, it := range items {
					vals = append(vals, luaValueInt32(it.Value))
				}
			}
		} else {
			return t, luaTableContext(fs, linesTbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        le.Line,
				Column:      le.Column,
				Msg:         fmt.Sprintf("LOS table %d line %d must be integer table or string, got %s", num, idx, le.Value.Kind()),
			}, logicalPath)
		}
		if idx > maxIdx {
			maxIdx = idx
		}
		parsed = append(parsed, parsedLine{idx: idx, vals: vals})
	}
	if !hasExplicitNumLines {
		t.NumLines = int32(maxIdx)
	}
	sort.SliceStable(parsed, func(i, j int) bool { return parsed[i].idx < parsed[j].idx })

	slots := max(0, int(int16(t.NumLines)))
	t.Lines = make([][]int32, slots, slots+len(parsed))
	used := make([]bool, len(parsed))
	for i := 0; i < slots; i++ {
		first := sort.Search(len(parsed), func(j int) bool { return parsed[j].idx >= i+1 })
		if first < len(parsed) && parsed[first].idx == i+1 {
			t.Lines[i] = parsed[first].vals
			used[first] = true
		}
	}
	for i, pl := range parsed {
		if !used[i] {
			t.Lines = append(t.Lines, pl.vals)
		}
	}
	return t, nil
}

func compileLuaMeteor(fs vfs.FSOps, logicalPath string, prov Provenance, limits Limits) (*MeteorDefaults, error) {
	opts := defaultLuaEvalOptions()
	if limits.LOSBytes > 0 {
		opts.Limits.MaxBytes = int(limits.LOSBytes)
	}
	root, err := evalLuaTable(fs, logicalPath, opts)
	if err != nil {
		return nil, err
	}
	md := &MeteorDefaults{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: CanonicalKey("meteor"),
			Provenance:   prov,
		},
	}

	var secTbl *luadata.Table
	if defEntry, ok := lookupLuaField(root, "default"); ok && !defEntry.Value.IsNil() {
		dt, isTbl := defEntry.Value.AsTable()
		if !isTbl {
			return nil, luaTableContext(fs, root, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        defEntry.Line,
				Column:      defEntry.Column,
				Msg:         fmt.Sprintf("field %q must be a table, got %s", "default", defEntry.Value.Kind()),
			}, logicalPath)
		}
		secTbl = dt
	} else {
		for _, k := range []string{"meteorweapon", "meteorradius", "meteordensity", "meteorduration", "meteorinterval"} {
			if _, ok := lookupLuaField(root, k); ok {
				secTbl = root
				break
			}
		}
	}

	if secTbl == nil {
		var b strings.Builder
		fmt.Fprintf(&b, "%s|present=false|", md.CanonicalKey)
		md.Hash = HashDefinition([]byte(b.String()))
		return md, nil
	}

	md.DefaultPresent = true
	var hasWeapon bool
	md.MeteorWeapon, hasWeapon = luaString(secTbl, "meteorweapon", "")
	if hasWeapon {
		md.MeteorRadius = luaInt32(secTbl, "meteorradius", 0)
		md.MeteorDensity = float32(luaFloat64(secTbl, "meteordensity", 0))
		md.MeteorDuration = float32(luaFloat64(secTbl, "meteorduration", 0))
		md.MeteorInterval = float32(luaFloat64(secTbl, "meteorinterval", 0))
		md.DefaultValid = md.MeteorRadius != 0 && md.MeteorDensity != 0 && md.MeteorDuration != 0 && md.MeteorInterval != 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s|present=%t|valid=%t|%s|%d|%08x|%08x|%08x|", md.CanonicalKey, md.DefaultPresent, md.DefaultValid, md.MeteorWeapon, md.MeteorRadius, math.Float32bits(md.MeteorDensity), math.Float32bits(md.MeteorDuration), math.Float32bits(md.MeteorInterval))
	md.Hash = HashDefinition([]byte(b.String()))
	return md, nil
}
