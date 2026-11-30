package formats

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// ResolveGUIFile resolves a GUI definition path across .lua and .gui sources.
// At equal mount priority and mount order, .lua wins over .gui; a strictly
// higher-precedence .gui mount (including a 0-byte page-suppression override)
// wins over a lower-precedence .lua mount.
func ResolveGUIFile(fs vfs.FSOps, name string) (chosen string, info vfs.EntryInfo, isLua bool, found bool) {
	ext := path.Ext(name)
	if fs == nil {
		return name, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
	if ext != "" && !strings.EqualFold(ext, ".gui") && !strings.EqualFold(ext, ".lua") {
		st, err := fs.Stat(name)
		if err == nil && !st.IsDir {
			return name, st, false, true
		}
		return name, vfs.EntryInfo{}, false, false
	}
	stem := strings.TrimSuffix(name, ext)
	luaPath := stem + ".lua"
	guiPath := stem + ".gui"

	luaInfo, luaErr := fs.Stat(luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	guiInfo, guiErr := fs.Stat(guiPath)
	guiOK := guiErr == nil && !guiInfo.IsDir

	switch {
	case luaOK && !guiOK:
		return luaPath, luaInfo, true, true
	case !luaOK && guiOK:
		return guiPath, guiInfo, false, true
	case luaOK && guiOK:
		if guiInfo.Source.Priority > luaInfo.Source.Priority ||
			(guiInfo.Source.Priority == luaInfo.Source.Priority && guiInfo.Source.MountOrder > luaInfo.Source.MountOrder) {
			return guiPath, guiInfo, false, true
		}
		return luaPath, luaInfo, true, true
	default:
		if ext == "" {
			return guiPath, vfs.EntryInfo{}, false, false
		}
		return name, vfs.EntryInfo{}, strings.EqualFold(ext, ".lua"), false
	}
}

// StatGUIFile resolves a .lua or .gui panel path using the same mount
// precedence as LoadGUIFile and returns its VFS metadata.
func StatGUIFile(fs vfs.FSOps, name string) (vfs.EntryInfo, error) {
	if fs == nil {
		return vfs.EntryInfo{}, vfs.ErrNotFound
	}
	if _, info, _, found := ResolveGUIFile(fs, name); found {
		return info, nil
	}
	return fs.Stat(name)
}

// HasNonEmptyGUIFile reports whether the winning .lua or .gui file for name
// exists as a non-directory entry with Size > 0. A higher-priority 0-byte
// override suppresses a lower-priority non-empty base page.
func HasNonEmptyGUIFile(fs vfs.FSOps, name string) bool {
	info, err := StatGUIFile(fs, name)
	return err == nil && !info.IsDir && info.Size > 0
}

// LoadGUIFile reads and decodes a .lua or .gui panel definition from fs,
// preferring .lua over .gui at equal or higher mount precedence.
func LoadGUIFile(fs vfs.FSOps, name string) (*GUI, error) {
	if fs == nil {
		return nil, fmt.Errorf("gui: nil VFS")
	}
	chosen, _, isLua, found := ResolveGUIFile(fs, name)
	if !found {
		chosen = name
		isLua = strings.EqualFold(path.Ext(name), ".lua")
	}
	if isLua {
		return LoadGUILuaFS(fs, chosen)
	}
	data, err := fs.ReadFileLimit(chosen, 1<<20)
	if err != nil {
		return nil, err
	}
	return LoadGUI(data)
}

// LoadGUILuaFS evaluates and decodes a Lua GUI definition from fs at logicalPath.
func LoadGUILuaFS(fs vfs.FSOps, logicalPath string) (*GUI, error) {
	val, err := luadata.EvalFSWithOptions(fs, logicalPath, luadata.EvalOptions{
		Limits: luadata.DefaultLimits(),
	})
	if err != nil {
		return nil, luadata.WithContext(fs, err, logicalPath)
	}
	return decodeGUILuaValue(fs, val, logicalPath)
}

func decodeGUILuaValue(fs vfs.FSOps, val luadata.Value, logicalPath string) (*GUI, error) {
	root, ok := val.AsTable()
	if !ok {
		return nil, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("gui: expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}

	gadgetsTbl := root
	if entry, hasGadgets := lookupGUILuaField(root, "gadgets"); hasGadgets && !entry.Value.IsNil() {
		tbl, isTbl := entry.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        entry.Line,
				Column:      entry.Column,
				Msg:         fmt.Sprintf("gui: field \"gadgets\" must be a table, got %s", entry.Value.Kind()),
			}, logicalPath)
		}
		gadgetsTbl = tbl
	}

	items := gadgetsTbl.IPairs()
	if len(items) == 0 {
		return nil, fmt.Errorf("gui: no gadgets")
	}

	out := &GUI{
		Gadgets:  make([]Gadget, 0, len(items)),
		Document: &Document{Root: &Section{}},
	}

	for idx, item := range items {
		gt, isTbl := item.Value.AsTable()
		if !isTbl {
			return nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        item.Line,
				Column:      item.Column,
				Msg:         fmt.Sprintf("gui: gadget #%d must be a table, got %s", idx+1, item.Value.Kind()),
			}, logicalPath)
		}

		sourceName := fmt.Sprintf("GADGET%d", idx)
		if secEntry, hasSec := lookupGUILuaField(gt, "section"); hasSec && !secEntry.Value.IsNil() {
			s, err := guiLuaScalarString(fs, secEntry, logicalPath, "section")
			if err != nil {
				return nil, err
			}
			if s != "" {
				sourceName = s
			}
		} else if secEntry, hasSec := lookupGUILuaField(gt, "source_name"); hasSec && !secEntry.Value.IsNil() {
			s, err := guiLuaScalarString(fs, secEntry, logicalPath, "source_name")
			if err != nil {
				return nil, err
			}
			if s != "" {
				sourceName = s
			}
		}

		gad := Gadget{
			SourceName: sourceName,
			Fields:     make(map[string]string),
			Section:    &SectionView{Name: sourceName, Fields: make(map[string]string)},
		}

		if commonEntry, hasCommon := lookupGUILuaField(gt, "common"); hasCommon && !commonEntry.Value.IsNil() {
			ct, isTbl := commonEntry.Value.AsTable()
			if !isTbl {
				return nil, luadata.WithContext(fs, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        commonEntry.Line,
					Column:      commonEntry.Column,
					Msg:         fmt.Sprintf("gui: gadget %q field \"common\" must be a table, got %s", sourceName, commonEntry.Value.Kind()),
				}, logicalPath)
			}
			gad.HasCommon = true
			commonView := &SectionView{Name: "COMMON", Fields: make(map[string]string)}
			for _, ce := range ct.Entries() {
				if ce.Key.Kind() != luadata.KindString || ce.Value.IsNil() {
					continue
				}
				ck := strings.ToLower(ce.Key.String())
				sv, err := guiLuaScalarString(fs, ce, logicalPath, "common."+ck)
				if err != nil {
					return nil, err
				}
				gad.Fields["common."+ck] = sv
				commonView.Fields[ck] = sv
				switch ck {
				case "name":
					gad.Common.Name = sv
				case "help":
					gad.Common.Help = sv
				case "id":
					gad.Common.ID = atoi(sv)
				case "assoc":
					gad.Common.Assoc = atoi(sv)
				case "xpos":
					gad.Common.X = atoi(sv)
				case "ypos":
					gad.Common.Y = atoi(sv)
				case "width":
					gad.Common.Width = atoi(sv)
				case "height":
					gad.Common.Height = atoi(sv)
				case "attribs":
					gad.Common.Attributes = atoi(sv)
				case "colorf":
					gad.Common.ColorForeground = atoi(sv)
				case "colorb":
					gad.Common.ColorBackground = atoi(sv)
				case "texturenumber":
					gad.Common.TextureNumber = atoi(sv)
				case "fontnumber":
					gad.Common.FontNumber = atoi(sv)
				case "active":
					gad.Common.Active = atoi(sv)
				case "commonattribs":
					gad.Common.CommonAttributes = atoi(sv)
				case "gaffile":
					gad.Common.GAFFile = atoi(sv)
				}
			}
			gad.Section.Child = append(gad.Section.Child, commonView)
		}

		if verEntry, hasVer := lookupGUILuaField(gt, "version"); hasVer && !verEntry.Value.IsNil() {
			vt, isTbl := verEntry.Value.AsTable()
			if !isTbl {
				return nil, luadata.WithContext(fs, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        verEntry.Line,
					Column:      verEntry.Column,
					Msg:         fmt.Sprintf("gui: gadget %q field \"version\" must be a table, got %s", sourceName, verEntry.Value.Kind()),
				}, logicalPath)
			}
			verView := &SectionView{Name: "VERSION", Fields: make(map[string]string)}
			for _, ve := range vt.Entries() {
				if ve.Key.Kind() != luadata.KindString || ve.Value.IsNil() {
					continue
				}
				vk := strings.ToLower(ve.Key.String())
				sv, err := guiLuaScalarString(fs, ve, logicalPath, "version."+vk)
				if err != nil {
					return nil, err
				}
				gad.Fields["version."+vk] = sv
				verView.Fields[vk] = sv
			}
			gad.Section.Child = append(gad.Section.Child, verView)
		}

		for _, ge := range gt.Entries() {
			if ge.Key.Kind() != luadata.KindString || ge.Value.IsNil() {
				continue
			}
			gk := strings.ToLower(ge.Key.String())
			switch gk {
			case "section", "source_name", "common", "version":
				continue
			}
			sv, err := guiLuaScalarString(fs, ge, logicalPath, gk)
			if err != nil {
				return nil, err
			}
			gad.Fields[gk] = sv
			gad.Section.Fields[gk] = sv
		}

		out.Gadgets = append(out.Gadgets, gad)
	}

	header := &out.Gadgets[0]
	if value, ok := header.Fields["totalgadgets"]; ok {
		out.Header.TotalGadgets = atoi(value)
	}
	if value, ok := header.Fields["panel"]; ok {
		out.Header.Panel = value
	}
	if value, ok := header.Fields["crdefault"]; ok {
		out.Header.CrDefault = value
	}
	if value, ok := header.Fields["escdefault"]; ok {
		out.Header.EscDefault = value
	}
	if value, ok := header.Fields["defaultfocus"]; ok {
		out.Header.DefaultFocus = value
	}
	if _, ok := header.Fields["version.major"]; ok {
		out.Header.HasVersion = true
		out.Header.VersionMajor = atoi(header.Fields["version.major"])
		out.Header.VersionMinor = atoi(header.Fields["version.minor"])
		out.Header.VersionRev = atoi(header.Fields["version.revision"])
	}

	return out, nil
}

func lookupGUILuaField(tbl *luadata.Table, key string) (luadata.Entry, bool) {
	var found luadata.Entry
	var ok bool
	for _, e := range tbl.Entries() {
		if e.Key.Kind() == luadata.KindString && strings.EqualFold(e.Key.String(), key) {
			found = e
			ok = true
		}
	}
	return found, ok
}

func guiLuaScalarString(fs vfs.FSOps, e luadata.Entry, logicalPath, fieldName string) (string, error) {
	switch e.Value.Kind() {
	case luadata.KindString:
		s, _ := e.Value.AsString()
		return s, nil
	case luadata.KindInt:
		n, _ := e.Value.AsInt64()
		return strconv.FormatInt(n, 10), nil
	case luadata.KindFloat:
		return e.Value.String(), nil
	case luadata.KindBool:
		b, _ := e.Value.AsBool()
		if b {
			return "1", nil
		}
		return "0", nil
	default:
		return "", luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Line:        e.Line,
			Column:      e.Column,
			Msg:         fmt.Sprintf("gui: field %q must be string, number, or boolean, got %s", fieldName, e.Value.Kind()),
		}, logicalPath)
	}
}

var guiCommonOrderedKeys = [...]string{
	"id",
	"assoc",
	"name",
	"xpos",
	"ypos",
	"width",
	"height",
	"attribs",
	"colorf",
	"colorb",
	"texturenumber",
	"fontnumber",
	"active",
	"commonattribs",
	"gaffile",
	"help",
}

var guiGadgetOrderedKeys = [...]string{
	"totalgadgets",
	"panel",
	"crdefault",
	"escdefault",
	"defaultfocus",
	"status",
	"text",
	"quickkey",
	"grayedout",
	"stages",
	"range",
	"knobpos",
	"knobsize",
	"thick",
	"itemheight",
	"maxchars",
	"link",
	"filename",
	"hotornot",
	"nuttin",
}

var guiGadgetIntKeys = map[string]bool{
	"totalgadgets": true,
	"status":       true,
	"grayedout":    true,
	"stages":       true,
	"range":        true,
	"knobpos":      true,
	"knobsize":     true,
	"thick":        true,
	"itemheight":   true,
	"maxchars":     true,
	"hotornot":     true,
	"nuttin":       true,
}

// FormatGUILua serializes a decoded GUI definition into deterministic,
// human-editable Lua source (`return { gadgets = { ... } }`).
func FormatGUILua(g *GUI) []byte {
	var b strings.Builder
	b.WriteString("return {\n\tgadgets = {\n")
	if g != nil {
		for idx, fg := range g.Gadgets {
			b.WriteString("\t\t{\n")
			defaultSec := fmt.Sprintf("GADGET%d", idx)
			if fg.SourceName != "" && fg.SourceName != defaultSec {
				fmt.Fprintf(&b, "\t\t\tsection = %s,\n", formatGUILuaString(fg.SourceName))
			}
			if fg.HasCommon {
				b.WriteString("\t\t\tcommon = {\n")
				emittedCommon := make(map[string]bool, len(guiCommonOrderedKeys))
				for _, ck := range guiCommonOrderedKeys {
					emittedCommon[ck] = true
					_, inFields := fg.Fields["common."+ck]
					if !inFields && !g.Binary {
						continue
					}
					switch ck {
					case "name":
						fmt.Fprintf(&b, "\t\t\t\tname = %s,\n", formatGUILuaString(fg.Common.Name))
					case "help":
						if !inFields && fg.Common.Help == "" {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\thelp = %s,\n", formatGUILuaString(fg.Common.Help))
					case "id":
						fmt.Fprintf(&b, "\t\t\t\tid = %d,\n", fg.Common.ID)
					case "assoc":
						if !inFields && fg.Common.Assoc == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tassoc = %d,\n", fg.Common.Assoc)
					case "xpos":
						fmt.Fprintf(&b, "\t\t\t\txpos = %d,\n", fg.Common.X)
					case "ypos":
						fmt.Fprintf(&b, "\t\t\t\typos = %d,\n", fg.Common.Y)
					case "width":
						fmt.Fprintf(&b, "\t\t\t\twidth = %d,\n", fg.Common.Width)
					case "height":
						fmt.Fprintf(&b, "\t\t\t\theight = %d,\n", fg.Common.Height)
					case "attribs":
						if !inFields && fg.Common.Attributes == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tattribs = %d,\n", fg.Common.Attributes)
					case "colorf":
						if !inFields && fg.Common.ColorForeground == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tcolorf = %d,\n", fg.Common.ColorForeground)
					case "colorb":
						if !inFields && fg.Common.ColorBackground == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tcolorb = %d,\n", fg.Common.ColorBackground)
					case "texturenumber":
						if !inFields && fg.Common.TextureNumber == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\ttexturenumber = %d,\n", fg.Common.TextureNumber)
					case "fontnumber":
						if !inFields && fg.Common.FontNumber == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tfontnumber = %d,\n", fg.Common.FontNumber)
					case "active":
						fmt.Fprintf(&b, "\t\t\t\tactive = %d,\n", fg.Common.Active)
					case "commonattribs":
						if !inFields && fg.Common.CommonAttributes == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tcommonattribs = %d,\n", fg.Common.CommonAttributes)
					case "gaffile":
						if !inFields && fg.Common.GAFFile == 0 {
							continue
						}
						fmt.Fprintf(&b, "\t\t\t\tgaffile = %d,\n", fg.Common.GAFFile)
					}
				}
				var extraCommon []string
				for fk := range fg.Fields {
					if strings.HasPrefix(fk, "common.") {
						ck := strings.ToLower(strings.TrimPrefix(fk, "common."))
						if !emittedCommon[ck] {
							extraCommon = append(extraCommon, ck)
							emittedCommon[ck] = true
						}
					}
				}
				sort.Strings(extraCommon)
				for _, ck := range extraCommon {
					fmt.Fprintf(&b, "\t\t\t\t%s = %s,\n", formatGUILuaKey(ck), formatGUILuaString(fg.Fields["common."+ck]))
				}
				b.WriteString("\t\t\t},\n")
			}

			var verKeys []string
			hasStdVer := false
			for fk := range fg.Fields {
				if strings.HasPrefix(fk, "version.") {
					vk := strings.ToLower(strings.TrimPrefix(fk, "version."))
					if vk == "major" || vk == "minor" || vk == "revision" {
						hasStdVer = true
					} else {
						verKeys = append(verKeys, vk)
					}
				}
			}
			if hasStdVer || len(verKeys) > 0 {
				b.WriteString("\t\t\tversion = {\n")
				for _, vk := range []string{"major", "minor", "revision"} {
					if v, ok := fg.Fields["version."+vk]; ok {
						fmt.Fprintf(&b, "\t\t\t\t%s = %d,\n", vk, atoi(v))
					}
				}
				sort.Strings(verKeys)
				for _, vk := range verKeys {
					fmt.Fprintf(&b, "\t\t\t\t%s = %s,\n", formatGUILuaKey(vk), formatGUILuaString(fg.Fields["version."+vk]))
				}
				b.WriteString("\t\t\t},\n")
			}

			normFields := make(map[string]string, len(fg.Fields))
			for fk, fv := range fg.Fields {
				if strings.HasPrefix(fk, "common.") || strings.HasPrefix(fk, "version.") {
					continue
				}
				lk := strings.ToLower(fk)
				if lk == "section" || lk == "source_name" || lk == "common" || lk == "version" {
					continue
				}
				normFields[lk] = fv
			}
			if v, ok := fg.Fields["defaultFocus"]; ok {
				if _, hasLower := fg.Fields["defaultfocus"]; !hasLower {
					normFields["defaultfocus"] = v
				}
			}

			emittedField := make(map[string]bool, len(normFields))
			writeGadgetField := func(k, raw string) {
				switch {
				case guiGadgetIntKeys[k]:
					fmt.Fprintf(&b, "\t\t\t%s = %d,\n", formatGUILuaKey(k), atoi(raw))
				case k == "quickkey":
					trimmed := TrimASCIIFunc(raw, func(c byte) bool {
						return c == ' ' || c == '\t' || c == '\r' || c == '\n'
					})
					if trimmed != "" {
						if n, err := strconv.Atoi(trimmed); err == nil && strconv.Itoa(n) == trimmed {
							fmt.Fprintf(&b, "\t\t\tquickkey = %d,\n", n)
							return
						}
					}
					fmt.Fprintf(&b, "\t\t\tquickkey = %s,\n", formatGUILuaString(raw))
				default:
					fmt.Fprintf(&b, "\t\t\t%s = %s,\n", formatGUILuaKey(k), formatGUILuaString(raw))
				}
			}

			for _, gk := range guiGadgetOrderedKeys {
				if raw, ok := normFields[gk]; ok {
					emittedField[gk] = true
					writeGadgetField(gk, raw)
				}
			}
			var extraGadget []string
			for gk := range normFields {
				if !emittedField[gk] {
					extraGadget = append(extraGadget, gk)
				}
			}
			sort.Strings(extraGadget)
			for _, gk := range extraGadget {
				writeGadgetField(gk, normFields[gk])
			}

			b.WriteString("\t\t},\n")
		}
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

var guiLuaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true,
	"elseif": true, "end": true, "false": true, "for": true,
	"function": true, "goto": true, "if": true, "in": true,
	"local": true, "nil": true, "not": true, "or": true,
	"repeat": true, "return": true, "then": true, "true": true,
	"until": true, "while": true,
}

func isGUILuaIdent(s string) bool {
	if len(s) == 0 || guiLuaKeywords[s] {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_') {
				return false
			}
		} else {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
				return false
			}
		}
	}
	return true
}

func formatGUILuaKey(k string) string {
	if isGUILuaIdent(k) {
		return k
	}
	return "[" + formatGUILuaString(k) + "]"
}

func formatGUILuaString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	if utf8.ValidString(s) {
		for _, r := range s {
			switch r {
			case '\\':
				b.WriteString(`\\`)
			case '"':
				b.WriteString(`\"`)
			case '\a':
				b.WriteString(`\a`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\v':
				b.WriteString(`\v`)
			default:
				if r < 0x20 || r == 0x7f {
					fmt.Fprintf(&b, `\x%02x`, r)
				} else {
					b.WriteRune(r)
				}
			}
		}
	} else {
		for i := 0; i < len(s); i++ {
			c := s[i]
			switch c {
			case '\\':
				b.WriteString(`\\`)
			case '"':
				b.WriteString(`\"`)
			case '\a':
				b.WriteString(`\a`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\v':
				b.WriteString(`\v`)
			default:
				if c < 0x20 || c >= 0x7f {
					fmt.Fprintf(&b, `\x%02x`, c)
				} else {
					b.WriteByte(c)
				}
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
