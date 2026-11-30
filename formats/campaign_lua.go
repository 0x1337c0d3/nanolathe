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

func normalizeCampaignRelPath(name string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	ext := path.Ext(clean)
	if strings.EqualFold(ext, ".lua") || strings.EqualFold(ext, ".tdf") {
		clean = clean[:len(clean)-len(ext)]
	}
	return FoldASCII(clean)
}

// SameCampaignPath reports whether a and b refer to the same logical campaign
// definition, ignoring case, slash direction, and .lua vs .tdf extension.
func SameCampaignPath(a, b string) bool {
	na := normalizeCampaignRelPath(a)
	nb := normalizeCampaignRelPath(b)
	return na != "" && na == nb
}

func resolveLuaOrTDFFS(fs vfs.FSOps, name string) (chosen string, info vfs.EntryInfo, isLua bool, found bool) {
	clean := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	ext := path.Ext(clean)
	if fs == nil {
		return clean, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
	if ext != "" && !strings.EqualFold(ext, ".tdf") && !strings.EqualFold(ext, ".lua") {
		st, err := fs.Stat(clean)
		if err == nil && !st.IsDir {
			return clean, st, false, true
		}
		return clean, vfs.EntryInfo{}, false, false
	}
	stem := strings.TrimSuffix(clean, ext)
	luaPath := stem + ".lua"
	tdfPath := stem + ".tdf"

	luaInfo, luaErr := fs.Stat(luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	tdfInfo, tdfErr := fs.Stat(tdfPath)
	tdfOK := tdfErr == nil && !tdfInfo.IsDir

	switch {
	case luaOK && !tdfOK:
		return luaPath, luaInfo, true, true
	case !luaOK && tdfOK:
		return tdfPath, tdfInfo, false, true
	case luaOK && tdfOK:
		if tdfInfo.Source.Priority > luaInfo.Source.Priority ||
			(tdfInfo.Source.Priority == luaInfo.Source.Priority && tdfInfo.Source.MountOrder > luaInfo.Source.MountOrder) {
			return tdfPath, tdfInfo, false, true
		}
		return luaPath, luaInfo, true, true
	default:
		if ext == "" {
			return tdfPath, vfs.EntryInfo{}, false, false
		}
		return clean, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
}

// SelectCampaignEntries deduplicates directory entries in camps/ across .lua
// and .tdf files: at equal mount precedence .lua beats .tdf; a strictly higher
// mount wins regardless of extension. When preserveOrder is true, the winning
// entries retain their enumeration order; otherwise they are sorted by Path.
func SelectCampaignEntries(entries []vfs.EntryInfo, preserveOrder bool) []vfs.EntryInfo {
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
		isTDF := strings.EqualFold(ext, ".tdf")
		if !isLua && !isTDF {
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

// LoadCampaignFile resolves and parses a campaign definition (.lua or .tdf)
// from fs into an immutable *Document with resolved lookup tables.
func LoadCampaignFile(fs vfs.FSOps, logicalPath string) (*Document, vfs.EntryInfo, error) {
	if fs == nil {
		return nil, vfs.EntryInfo{}, fmt.Errorf("campaign: nil VFS")
	}
	chosen, info, isLua, found := resolveLuaOrTDFFS(fs, logicalPath)
	if !found {
		chosen = logicalPath
		isLua = strings.EqualFold(path.Ext(logicalPath), ".lua")
		info = syntheticCampaignInfo(logicalPath)
	}
	if isLua {
		doc, err := loadCampaignLuaFS(fs, chosen)
		if err != nil {
			return nil, info, err
		}
		return doc, info, nil
	}
	data, err := fs.ReadFileLimit(chosen, int64(DefaultTDFLimits().MaxBytes))
	if err != nil {
		return nil, info, err
	}
	doc, err := ParseTDF(data)
	if err != nil {
		return nil, info, err
	}
	return doc, info, nil
}

func syntheticCampaignInfo(logicalPath string) vfs.EntryInfo {
	info := vfs.EntryInfo{
		Path:         strings.ToLower(logicalPath),
		OriginalPath: logicalPath,
		Name:         logicalPath,
	}
	if idx := strings.LastIndex(logicalPath, "/"); idx >= 0 {
		info.Name = logicalPath[idx+1:]
	} else if idx := strings.LastIndex(logicalPath, "\\"); idx >= 0 {
		info.Name = logicalPath[idx+1:]
	}
	return info
}

func loadCampaignLuaFS(fs vfs.FSOps, logicalPath string) (*Document, error) {
	val, err := luadata.EvalFSWithOptions(fs, logicalPath, luadata.EvalOptions{
		Limits: luadata.DefaultLimits(),
	})
	if err != nil {
		return nil, luadata.WithContext(fs, err, logicalPath)
	}
	return decodeCampaignLuaValue(fs, val, logicalPath)
}

func decodeCampaignLuaValue(fs vfs.FSOps, val luadata.Value, logicalPath string) (*Document, error) {
	rootTbl, ok := val.AsTable()
	if !ok {
		return nil, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("campaign: expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}

	root := &Section{}

	// Optional HEADER block: either `header = { ... }` or top-level `campaignside = "..."`.
	var headerItems []Item
	hasHeader := false
	if hdrEntry, ok := lookupGUILuaField(rootTbl, "header"); ok && !hdrEntry.Value.IsNil() {
		ht, isTbl := hdrEntry.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        hdrEntry.Line,
				Column:      hdrEntry.Column,
				Msg:         fmt.Sprintf("campaign: field \"header\" must be a table, got %s", hdrEntry.Value.Kind()),
			}, logicalPath)
		}
		hasHeader = true
		for _, he := range ht.Entries() {
			if he.Key.Kind() != luadata.KindString || he.Value.IsNil() {
				continue
			}
			origKey := he.Key.String()
			sv, err := guiLuaScalarString(fs, he, logicalPath, "header."+origKey)
			if err != nil {
				return nil, err
			}
			headerItems = append(headerItems, Item{
				Kind:        Assignment,
				Key:         foldName(origKey),
				OriginalKey: origKey,
				Value:       sv,
				Line:        he.Line,
				Column:      he.Column,
			})
		}
	}
	if csEntry, ok := lookupGUILuaField(rootTbl, "campaignside"); ok && !csEntry.Value.IsNil() {
		sv, err := guiLuaScalarString(fs, csEntry, logicalPath, "campaignside")
		if err != nil {
			return nil, err
		}
		hasHeader = true
		headerItems = append(headerItems, Item{
			Kind:        Assignment,
			Key:         "campaignside",
			OriginalKey: "campaignside",
			Value:       sv,
			Line:        csEntry.Line,
			Column:      csEntry.Column,
		})
	}
	if hasHeader {
		hdrSec := &Section{
			Name:         "header",
			OriginalName: "HEADER",
			Items:        headerItems,
		}
		root.Items = append(root.Items, Item{Kind: NestedSection, Section: hdrSec})
	}

	// Missions table: `missions = { [0] = { ... }, [1] = { ... } }` (supports 0-indexed or 1-indexed if 0 absent? Keep explicit 0-based `[0] = ...`, plus `MISSION<n>` string keys).
	if mEntry, ok := lookupGUILuaField(rootTbl, "missions"); ok && !mEntry.Value.IsNil() {
		mt, isTbl := mEntry.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        mEntry.Line,
				Column:      mEntry.Column,
				Msg:         fmt.Sprintf("campaign: field \"missions\" must be a table, got %s", mEntry.Value.Kind()),
			}, logicalPath)
		}
		type missionNode struct {
			idx int
			sec *Section
		}
		var nodes []missionNode
		hasZeroKey := false
		for _, me := range mt.Entries() {
			if me.Key.Kind() == luadata.KindInt {
				if n, _ := me.Key.AsInt64(); n == 0 {
					hasZeroKey = true
					break
				}
			}
		}
		for _, me := range mt.Entries() {
			if me.Value.IsNil() {
				continue
			}
			var mIdx int
			switch me.Key.Kind() {
			case luadata.KindInt:
				n, _ := me.Key.AsInt64()
				if !hasZeroKey && n >= 1 {
					// Allow hand-authored 1-based Lua sequence `{ { ... }, { ... } }` when `[0]` is absent.
					mIdx = int(n - 1)
				} else {
					mIdx = int(n)
				}
			case luadata.KindString:
				ks := strings.TrimSpace(me.Key.String())
				if strings.HasPrefix(strings.ToUpper(ks), "MISSION") {
					n, err := strconv.Atoi(ks[len("MISSION"):])
					if err != nil || n < 0 {
						continue
					}
					mIdx = n
				} else if n, err := strconv.Atoi(ks); err == nil && n >= 0 {
					mIdx = n
				} else {
					continue
				}
			default:
				continue
			}
			if mIdx < 0 {
				continue
			}
			st, isTbl := me.Value.AsTable()
			if !isTbl {
				return nil, luadata.WithContext(fs, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        me.Line,
					Column:      me.Column,
					Msg:         fmt.Sprintf("campaign: mission %d must be a table, got %s", mIdx, me.Value.Kind()),
				}, logicalPath)
			}
			secName := fmt.Sprintf("MISSION%d", mIdx)
			sec := &Section{Name: foldName(secName), OriginalName: secName}
			for _, fe := range st.Entries() {
				if fe.Key.Kind() != luadata.KindString || fe.Value.IsNil() {
					continue
				}
				origKey := fe.Key.String()
				sv, err := guiLuaScalarString(fs, fe, logicalPath, secName+"."+origKey)
				if err != nil {
					return nil, err
				}
				sec.Items = append(sec.Items, Item{
					Kind:        Assignment,
					Key:         foldName(origKey),
					OriginalKey: origKey,
					Value:       sv,
					Line:        fe.Line,
					Column:      fe.Column,
				})
			}
			nodes = append(nodes, missionNode{idx: mIdx, sec: sec})
		}
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].idx < nodes[j].idx })
		for _, node := range nodes {
			root.Items = append(root.Items, Item{Kind: NestedSection, Section: node.sec})
		}
	}

	resolveDocument(root)
	return &Document{Root: root}, nil
}

// FormatCampaignLua serializes a parsed campaign TDF Document into clean,
// human-editable Lua (`return { campaignside = ..., missions = { [0] = ... } }`).
func FormatCampaignLua(doc *Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	if doc != nil && doc.Root != nil {
		if hdr := doc.Root.Section("HEADER"); hdr != nil {
			assigns := hdr.Assignments()
			onlySide := len(assigns) == 1 && strings.EqualFold(assigns[0].OriginalKey, "campaignside") && len(hdr.Sections()) == 0
			if onlySide {
				sideVal, _ := hdr.StringValue("campaignside", "")
				fmt.Fprintf(&b, "\tcampaignside = %s,\n", formatGUILuaString(sideVal))
			} else {
				b.WriteString("\theader = {\n")
				for _, it := range hdr.ResolvedAssignments() {
					fmt.Fprintf(&b, "\t\t%s = %s,\n", formatGUILuaKey(strings.ToLower(it.OriginalKey)), formatGUILuaString(it.Value))
				}
				b.WriteString("\t},\n")
			}
		}

		type mSec struct {
			idx int
			sec *Section
		}
		var missions []mSec
		for _, sec := range doc.Root.Sections() {
			if strings.EqualFold(sec.Name, "HEADER") {
				continue
			}
			if strings.HasPrefix(strings.ToUpper(sec.Name), "MISSION") {
				suf := strings.TrimSpace(sec.Name[len("MISSION"):])
				if idx, err := strconv.Atoi(suf); err == nil && idx >= 0 {
					missions = append(missions, mSec{idx: idx, sec: sec})
				}
			}
		}
		sort.SliceStable(missions, func(i, j int) bool { return missions[i].idx < missions[j].idx })
		if len(missions) > 0 {
			b.WriteString("\tmissions = {\n")
			for _, m := range missions {
				fmt.Fprintf(&b, "\t\t[%d] = {\n", m.idx)
				for _, it := range m.sec.Assignments() {
					fmt.Fprintf(&b, "\t\t\t%s = %s,\n", formatGUILuaKey(strings.ToLower(it.OriginalKey)), formatGUILuaString(it.Value))
				}
				b.WriteString("\t\t},\n")
			}
			b.WriteString("\t},\n")
		}
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

// LoadUseOnlyFile resolves and reads a mission UseOnlyUnits restriction list
// across .lua and .tdf files in camps/useonly/.
//
// Returns (names, present, err):
//   - Missing file, or 0-byte .tdf, or `return nil` in .lua: (nil, false, nil)
//   - Empty allow-list (`return {}` or comment-only .tdf): (nil, true, nil)
//   - Non-empty allow-list: (names, true, nil)
func LoadUseOnlyFile(fs vfs.FSOps, logicalPath string) ([]string, bool, error) {
	logicalPath = strings.TrimSpace(logicalPath)
	if logicalPath == "" || fs == nil {
		return nil, false, nil
	}
	chosen, _, isLua, found := resolveLuaOrTDFFS(fs, logicalPath)
	if !found {
		chosen = logicalPath
		isLua = strings.EqualFold(path.Ext(logicalPath), ".lua")
	}
	if isLua {
		val, err := luadata.EvalFSWithOptions(fs, chosen, luadata.EvalOptions{
			Limits: luadata.DefaultLimits(),
		})
		if err != nil {
			if isVFSNotFound(err) {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("nanolathe: unit-restriction file parse failed: logical path %s, providers searched [vfs], expected Lua table naming allowed units: %w", chosen, luadata.WithContext(fs, err, chosen))
		}
		if val.IsNil() {
			return nil, false, nil
		}
		tbl, ok := val.AsTable()
		if !ok {
			return nil, false, fmt.Errorf("nanolathe: unit-restriction file parse failed: logical path %s, providers searched [vfs], expected Lua table or nil, got %s", chosen, val.Kind())
		}
		listTbl := tbl
		if uEntry, hasUnits := lookupGUILuaField(tbl, "units"); hasUnits && !uEntry.Value.IsNil() {
			ut, isTbl := uEntry.Value.AsTable()
			if !isTbl {
				return nil, false, fmt.Errorf("nanolathe: unit-restriction file parse failed: logical path %s, providers searched [vfs], expected \"units\" table, got %s", chosen, uEntry.Value.Kind())
			}
			listTbl = ut
		}
		items := listTbl.IPairs()
		names := make([]string, 0, len(items))
		for idx, it := range items {
			s, ok := it.Value.AsString()
			if !ok {
				return nil, false, fmt.Errorf("nanolathe: unit-restriction file parse failed: logical path %s, providers searched [vfs], item #%d must be string, got %s", chosen, idx+1, it.Value.Kind())
			}
			s = strings.TrimSpace(s)
			if s != "" {
				names = append(names, s)
			}
		}
		return names, true, nil
	}

	data, err := fs.ReadFileLimit(chosen, int64(DefaultTDFLimits().MaxBytes))
	if err != nil {
		return nil, false, nil
	}
	if len(data) == 0 {
		return nil, false, nil
	}
	doc, err := ParseTDF(data)
	if err != nil {
		return nil, false, fmt.Errorf("nanolathe: unit-restriction file parse failed: logical path %s, providers searched [vfs], expected TDF sections naming allowed units: %w", chosen, err)
	}
	if doc == nil || doc.Root == nil {
		return nil, true, nil
	}
	sections := doc.Root.Sections()
	names := make([]string, 0, len(sections))
	for _, sec := range sections {
		if sec == nil {
			continue
		}
		name := strings.TrimSpace(sec.OriginalName)
		if name == "" {
			name = strings.TrimSpace(sec.Name)
		}
		if name == "" {
			continue
		}
		names = append(names, name)
	}
	return names, true, nil
}

func isVFSNotFound(err error) bool {
	if err == nil {
		return false
	}
	if lErr, ok := err.(*luadata.Error); ok && lErr.Kind == luadata.ErrIO {
		return strings.Contains(lErr.Error(), "file not found") || strings.Contains(lErr.Error(), "does not exist")
	}
	return strings.Contains(err.Error(), "file not found")
}

// FormatUseOnlyLua serializes raw UseOnlyUnits TDF bytes into Lua.
func FormatUseOnlyLua(rawTDF []byte) ([]byte, error) {
	if len(rawTDF) == 0 {
		return []byte("return nil\n"), nil
	}
	doc, err := ParseTDF(rawTDF)
	if err != nil {
		return nil, err
	}
	var names []string
	if doc != nil && doc.Root != nil {
		for _, sec := range doc.Root.Sections() {
			if sec == nil {
				continue
			}
			name := strings.TrimSpace(sec.OriginalName)
			if name == "" {
				name = strings.TrimSpace(sec.Name)
			}
			if name != "" {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return []byte("return {}\n"), nil
	}
	var b strings.Builder
	b.WriteString("return {\n")
	for _, n := range names {
		fmt.Fprintf(&b, "\t%s,\n", formatGUILuaString(n))
	}
	b.WriteString("}\n")
	return []byte(b.String()), nil
}
