package formats

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func normalizeOTARelPath(name string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	ext := path.Ext(clean)
	if strings.EqualFold(ext, ".lua") || strings.EqualFold(ext, ".ota") {
		clean = clean[:len(clean)-len(ext)]
	}
	return FoldASCII(clean)
}

// SameOTAPath reports whether a and b refer to the same logical map metadata
// definition, ignoring case, slash direction, and .lua vs .ota extension.
func SameOTAPath(a, b string) bool {
	na := normalizeOTARelPath(a)
	nb := normalizeOTARelPath(b)
	return na != "" && na == nb
}

// ResolveOTAFile resolves a map metadata path (.lua or .ota) in fs: at equal or
// higher mount precedence .lua beats .ota; a strictly higher-precedence .ota
// override wins.
func ResolveOTAFile(fs vfs.FSOps, name string) (chosen string, info vfs.EntryInfo, isLua bool, found bool) {
	clean := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	ext := path.Ext(clean)
	if fs == nil {
		return clean, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
	if ext != "" && !strings.EqualFold(ext, ".ota") && !strings.EqualFold(ext, ".lua") {
		st, err := fs.Stat(clean)
		if err == nil && !st.IsDir {
			return clean, st, false, true
		}
		return clean, vfs.EntryInfo{}, false, false
	}
	stem := strings.TrimSuffix(clean, ext)
	if stem == "" || strings.HasSuffix(stem, "/") {
		st, err := fs.Stat(clean)
		if err == nil && !st.IsDir {
			return clean, st, strings.EqualFold(ext, ".lua"), true
		}
		return clean, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}

	luaPath := stem + ".lua"
	otaPath := stem + ".ota"

	luaInfo, luaErr := fs.Stat(luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	otaInfo, otaErr := fs.Stat(otaPath)
	otaOK := otaErr == nil && !otaInfo.IsDir

	switch {
	case luaOK && !otaOK:
		return luaPath, luaInfo, true, true
	case !luaOK && otaOK:
		return otaPath, otaInfo, false, true
	case luaOK && otaOK:
		if otaInfo.Source.Priority > luaInfo.Source.Priority ||
			(otaInfo.Source.Priority == luaInfo.Source.Priority && otaInfo.Source.MountOrder > luaInfo.Source.MountOrder) {
			return otaPath, otaInfo, false, true
		}
		return luaPath, luaInfo, true, true
	default:
		if ext == "" {
			return otaPath, vfs.EntryInfo{}, false, false
		}
		return clean, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
}

// StatOTAFile resolves a .lua or .ota map metadata path using the same mount
// precedence as LoadOTAFile.
func StatOTAFile(fs vfs.FSOps, name string) (vfs.EntryInfo, error) {
	if fs == nil {
		return vfs.EntryInfo{}, fmt.Errorf("ota: nil filesystem")
	}
	chosen, info, _, found := ResolveOTAFile(fs, name)
	if found {
		return info, nil
	}
	return fs.Stat(chosen)
}

// SelectOTAEntries deduplicates directory entries in maps/ across .lua and .ota
// files: at equal mount precedence .lua beats .ota; a strictly higher mount
// wins regardless of extension. When preserveOrder is true, the winning entries
// retain their enumeration order; otherwise they are sorted by Path.
func SelectOTAEntries(entries []vfs.EntryInfo, preserveOrder bool) []vfs.EntryInfo {
	type cand struct {
		info  vfs.EntryInfo
		isLua bool
		order int
	}
	byStem := make(map[string]cand, len(entries))
	for i, e := range entries {
		if e.IsDir {
			continue
		}
		check := e.Path
		if check == "" {
			check = e.Name
		}
		ext := path.Ext(check)
		isLua := strings.EqualFold(ext, ".lua")
		isOTA := strings.EqualFold(ext, ".ota")
		if !isLua && !isOTA {
			continue
		}
		stem := FoldASCII(strings.TrimSuffix(check, ext))
		prev, exists := byStem[stem]
		if !exists {
			byStem[stem] = cand{info: e, isLua: isLua, order: i}
			continue
		}
		ePrio, pPrio := e.Source.Priority, prev.info.Source.Priority
		eOrd, pOrd := e.Source.MountOrder, prev.info.Source.MountOrder
		var eWins bool
		switch {
		case ePrio != pPrio:
			eWins = ePrio > pPrio
		case eOrd != pOrd:
			eWins = eOrd > pOrd
		default:
			eWins = isLua && !prev.isLua
		}
		if eWins {
			byStem[stem] = cand{info: e, isLua: isLua, order: prev.order}
		}
	}

	cands := make([]cand, 0, len(byStem))
	for _, c := range byStem {
		cands = append(cands, c)
	}
	if preserveOrder {
		sort.Slice(cands, func(i, j int) bool { return cands[i].order < cands[j].order })
	} else {
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].info.Path != cands[j].info.Path {
				return cands[i].info.Path < cands[j].info.Path
			}
			return cands[i].info.OriginalPath < cands[j].info.OriginalPath
		})
	}
	out := make([]vfs.EntryInfo, len(cands))
	for i, c := range cands {
		out[i] = c.info
	}
	return out
}

func otaLuaLimits() luadata.Limits {
	lim := luadata.DefaultLimits()
	if maxBytes := DefaultTDFLimits().MaxBytes; maxBytes > lim.MaxBytes {
		lim.MaxBytes = maxBytes
	}
	lim.MaxSteps = 32_000_000
	lim.MaxAllocCells = 4_000_000
	return lim
}

// LoadOTALuaFS evaluates and decodes a Lua map/mission definition (maps/*.lua)
// from fs into an *OTA structure.
func LoadOTALuaFS(fs vfs.FSOps, logicalPath string) (*OTA, error) {
	val, err := luadata.EvalFSWithOptions(fs, logicalPath, luadata.EvalOptions{
		Limits: otaLuaLimits(),
	})
	if err != nil {
		return nil, luadata.WithContext(fs, err, logicalPath)
	}
	doc, err := decodeOTALuaValue(fs, val, logicalPath)
	if err != nil {
		return nil, err
	}
	return LoadOTAFromDocument(doc)
}

func decodeOTALuaValue(fs vfs.FSOps, val luadata.Value, logicalPath string) (*Document, error) {
	rootTbl, ok := val.AsTable()
	if !ok {
		return nil, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("ota: expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}

	root := &Section{}
	globalTbl := rootTbl
	if ghEntry, hasGH := lookupGUILuaField(rootTbl, "globalheader"); hasGH {
		if b, isBool := ghEntry.Value.AsBool(); isBool && !b {
			resolveDocument(root)
			return &Document{Root: root}, nil
		}
		if !ghEntry.Value.IsNil() {
			gt, isTbl := ghEntry.Value.AsTable()
			if !isTbl {
				return nil, luadata.WithContext(fs, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        ghEntry.Line,
					Column:      ghEntry.Column,
					Msg:         fmt.Sprintf("ota: field \"globalheader\" must be a table or false, got %s", ghEntry.Value.Kind()),
				}, logicalPath)
			}
			globalTbl = gt
		}
	}

	globalSec := &Section{
		Name:         "globalheader",
		OriginalName: "GlobalHeader",
	}

	var schemasEntry luadata.Entry
	hasSchemas := false
	for _, ge := range globalTbl.Entries() {
		if ge.Key.Kind() != luadata.KindString || ge.Value.IsNil() {
			continue
		}
		origKey := ge.Key.String()
		folded := foldName(origKey)
		if folded == "globalheader" {
			if _, isTbl := ge.Value.AsTable(); isTbl {
				continue
			}
		}
		if folded == "schemas" {
			if _, isTbl := ge.Value.AsTable(); isTbl {
				schemasEntry = ge
				hasSchemas = true
				continue
			}
		}
		sv, err := guiLuaScalarString(fs, ge, logicalPath, "GlobalHeader."+origKey)
		if err != nil {
			return nil, err
		}
		globalSec.Items = append(globalSec.Items, Item{
			Kind:        Assignment,
			Key:         folded,
			OriginalKey: origKey,
			Value:       sv,
			Line:        ge.Line,
			Column:      ge.Column,
		})
	}

	if !hasSchemas && globalTbl != rootTbl {
		if se, ok := lookupGUILuaField(rootTbl, "schemas"); ok && !se.Value.IsNil() {
			if _, isTbl := se.Value.AsTable(); isTbl {
				schemasEntry = se
				hasSchemas = true
			}
		}
	}

	if hasSchemas {
		st, _ := schemasEntry.Value.AsTable()
		schemas, err := decodeOTALuaSchemas(fs, st, logicalPath)
		if err != nil {
			return nil, err
		}
		for _, schSec := range schemas {
			globalSec.Items = append(globalSec.Items, Item{Kind: NestedSection, Section: schSec})
		}
	}

	root.Items = append(root.Items, Item{Kind: NestedSection, Section: globalSec})
	resolveDocument(root)
	return &Document{Root: root}, nil
}

func decodeOTALuaSchemas(fs vfs.FSOps, st *luadata.Table, logicalPath string) ([]*Section, error) {
	type schemaNode struct {
		idx int
		sec *Section
	}
	hasZeroKey := false
	for _, se := range st.Entries() {
		if se.Key.Kind() == luadata.KindInt {
			if n, _ := se.Key.AsInt64(); n == 0 {
				hasZeroKey = true
				break
			}
		}
	}

	var nodes []schemaNode
	for _, se := range st.Entries() {
		if se.Value.IsNil() {
			continue
		}
		var sIdx int
		switch se.Key.Kind() {
		case luadata.KindInt:
			n, _ := se.Key.AsInt64()
			if !hasZeroKey && n >= 1 {
				sIdx = int(n - 1)
			} else {
				sIdx = int(n)
			}
		case luadata.KindString:
			ks := strings.TrimSpace(se.Key.String())
			lowerKS := FoldASCII(ks)
			if strings.HasPrefix(lowerKS, "schema") {
				n, err := strconv.Atoi(strings.TrimSpace(lowerKS[len("schema"):]))
				if err != nil || n < 0 {
					continue
				}
				sIdx = n
			} else if n, err := strconv.Atoi(ks); err == nil && n >= 0 {
				sIdx = n
			} else {
				continue
			}
		default:
			continue
		}
		if sIdx < 0 {
			continue
		}
		schTbl, isTbl := se.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        se.Line,
				Column:      se.Column,
				Msg:         fmt.Sprintf("ota: schema %d must be a table, got %s", sIdx, se.Value.Kind()),
			}, logicalPath)
		}
		secName := fmt.Sprintf("Schema %d", sIdx)
		schSec, err := decodeOTALuaSchemaTable(fs, schTbl, secName, logicalPath)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, schemaNode{idx: sIdx, sec: schSec})
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].idx < nodes[j].idx })
	out := make([]*Section, len(nodes))
	for i, n := range nodes {
		out[i] = n.sec
	}
	return out, nil
}

func decodeOTALuaSchemaTable(fs vfs.FSOps, schTbl *luadata.Table, secName, logicalPath string) (*Section, error) {
	schSec := &Section{
		Name:         foldName(secName),
		OriginalName: secName,
	}
	type subListSpec struct {
		field      string
		secName    string
		childPrefx string
		entry      luadata.Entry
		present    bool
	}
	subSpecs := []subListSpec{
		{field: "units", secName: "units", childPrefx: "unit"},
		{field: "specials", secName: "specials", childPrefx: "special"},
		{field: "features", secName: "features", childPrefx: "feature"},
	}

	for _, fe := range schTbl.Entries() {
		if fe.Key.Kind() != luadata.KindString || fe.Value.IsNil() {
			continue
		}
		origKey := fe.Key.String()
		folded := foldName(origKey)
		matchedSub := false
		for i := range subSpecs {
			if folded == subSpecs[i].field {
				if _, isTbl := fe.Value.AsTable(); isTbl {
					subSpecs[i].entry = fe
					subSpecs[i].present = true
					matchedSub = true
				}
				break
			}
		}
		if matchedSub {
			continue
		}
		sv, err := guiLuaScalarString(fs, fe, logicalPath, secName+"."+origKey)
		if err != nil {
			return nil, err
		}
		schSec.Items = append(schSec.Items, Item{
			Kind:        Assignment,
			Key:         folded,
			OriginalKey: origKey,
			Value:       sv,
			Line:        fe.Line,
			Column:      fe.Column,
		})
	}

	for _, sp := range subSpecs {
		if !sp.present {
			continue
		}
		listTbl, _ := sp.entry.Value.AsTable()
		listSec, err := decodeOTALuaPlacementList(fs, listTbl, secName, sp.secName, sp.childPrefx, logicalPath)
		if err != nil {
			return nil, err
		}
		schSec.Items = append(schSec.Items, Item{Kind: NestedSection, Section: listSec})
	}
	return schSec, nil
}

func decodeOTALuaPlacementList(fs vfs.FSOps, listTbl *luadata.Table, schemaName, groupName, childPrefix, logicalPath string) (*Section, error) {
	groupSec := &Section{
		Name:         foldName(groupName),
		OriginalName: groupName,
	}
	type itemNode struct {
		idx int
		sec *Section
	}
	hasZeroKey := false
	for _, ie := range listTbl.Entries() {
		if ie.Key.Kind() == luadata.KindInt {
			if n, _ := ie.Key.AsInt64(); n == 0 {
				hasZeroKey = true
				break
			}
		}
	}

	var nodes []itemNode
	for _, ie := range listTbl.Entries() {
		if ie.Value.IsNil() {
			continue
		}
		var idx int
		switch ie.Key.Kind() {
		case luadata.KindInt:
			n, _ := ie.Key.AsInt64()
			if !hasZeroKey && n >= 1 {
				idx = int(n - 1)
			} else {
				idx = int(n)
			}
		case luadata.KindString:
			ks := FoldASCII(strings.TrimSpace(ie.Key.String()))
			if strings.HasPrefix(ks, childPrefix) {
				n, err := strconv.Atoi(strings.TrimSpace(ks[len(childPrefix):]))
				if err != nil || n < 0 {
					continue
				}
				idx = n
			} else if n, err := strconv.Atoi(ks); err == nil && n >= 0 {
				idx = n
			} else {
				continue
			}
		default:
			continue
		}
		if idx < 0 {
			continue
		}
		childTbl, isTbl := ie.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        ie.Line,
				Column:      ie.Column,
				Msg:         fmt.Sprintf("ota: %s.%s[%d] must be a table, got %s", schemaName, groupName, idx, ie.Value.Kind()),
			}, logicalPath)
		}
		childName := fmt.Sprintf("%s%d", childPrefix, idx)
		childSec := &Section{
			Name:         foldName(childName),
			OriginalName: childName,
		}
		for _, ce := range childTbl.Entries() {
			if ce.Key.Kind() != luadata.KindString || ce.Value.IsNil() {
				continue
			}
			origKey := ce.Key.String()
			sv, err := guiLuaScalarString(fs, ce, logicalPath, fmt.Sprintf("%s.%s.%s.%s", schemaName, groupName, childName, origKey))
			if err != nil {
				return nil, err
			}
			childSec.Items = append(childSec.Items, Item{
				Kind:        Assignment,
				Key:         foldName(origKey),
				OriginalKey: origKey,
				Value:       sv,
				Line:        ce.Line,
				Column:      ce.Column,
			})
		}
		nodes = append(nodes, itemNode{idx: idx, sec: childSec})
	}

	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].idx < nodes[j].idx })
	for _, n := range nodes {
		groupSec.Items = append(groupSec.Items, Item{Kind: NestedSection, Section: n.sec})
	}
	return groupSec, nil
}

func formatOTALuaScalar(val string) string {
	if val != "" {
		if n, err := strconv.ParseInt(val, 10, 64); err == nil && strconv.FormatInt(n, 10) == val {
			return val
		}
	}
	return formatGUILuaString(val)
}

func writeOTASectionScalars(b *strings.Builder, indent string, sec *Section) {
	if sec == nil {
		return
	}
	seen := make(map[string]bool)
	for _, it := range sec.Assignments() {
		fk := foldName(it.Key)
		if fk == "" || seen[fk] {
			continue
		}
		seen[fk] = true
		val, ok := sec.FirstValue(fk)
		if !ok {
			val = it.Value
		}
		keyOut := strings.ToLower(it.OriginalKey)
		if keyOut == "" {
			keyOut = fk
		}
		fmt.Fprintf(b, "%s%s = %s,\n", indent, formatGUILuaKey(keyOut), formatOTALuaScalar(val))
	}
}

// FormatOTALua serializes a parsed map/mission TDF Document into clean,
// human-editable Lua.
func FormatOTALua(doc *Document) []byte {
	if doc == nil || doc.Root == nil {
		return []byte("return {\n\tglobalheader = false,\n}\n")
	}
	global := doc.Root.Section("GlobalHeader")
	if global == nil {
		return []byte("return {\n\tglobalheader = false,\n}\n")
	}

	var b strings.Builder
	b.WriteString("return {\n")
	writeOTASectionScalars(&b, "\t", global)

	type schemaRec struct {
		idx int
		sec *Section
	}
	var schemas []schemaRec
	for _, sub := range global.Sections() {
		ln := FoldASCII(strings.TrimSpace(sub.Name))
		if !strings.HasPrefix(ln, "schema") {
			continue
		}
		suf := strings.TrimSpace(ln[len("schema"):])
		idx, err := strconv.Atoi(suf)
		if err != nil || idx < 0 {
			continue
		}
		schemas = append(schemas, schemaRec{idx: idx, sec: sub})
	}
	sort.SliceStable(schemas, func(i, j int) bool { return schemas[i].idx < schemas[j].idx })

	if len(schemas) > 0 {
		b.WriteString("\tschemas = {\n")
		for _, sch := range schemas {
			fmt.Fprintf(&b, "\t\t[%d] = {\n", sch.idx)
			writeOTASectionScalars(&b, "\t\t\t", sch.sec)
			for _, groupName := range []string{"units", "specials", "features"} {
				grp := sch.sec.Section(groupName)
				if grp == nil {
					continue
				}
				children := grp.Sections()
				if len(children) == 0 {
					fmt.Fprintf(&b, "\t\t\t%s = {},\n", groupName)
					continue
				}
				fmt.Fprintf(&b, "\t\t\t%s = {\n", groupName)
				for _, child := range children {
					b.WriteString("\t\t\t\t{\n")
					writeOTASectionScalars(&b, "\t\t\t\t\t", child)
					b.WriteString("\t\t\t\t},\n")
				}
				b.WriteString("\t\t\t},\n")
			}
			b.WriteString("\t\t},\n")
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}
