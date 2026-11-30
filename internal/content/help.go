package content

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// LoadHelpLines reads gamedata/help.lua or gamedata/help.tdf (preferring .lua
// at equal or higher mount precedence) and returns its indexed `Line<n>` rows.
func LoadHelpLines(fs vfs.FSOps) (map[int]string, bool, error) {
	if fs == nil {
		return nil, false, nil
	}
	chosenPath, _, isLua, found := resolveDualFile(fs, "gamedata/help.lua", "gamedata/help.tdf")
	if found && isLua {
		root, err := evalLuaTable(fs, chosenPath, defaultLuaEvalOptions())
		if err != nil {
			return nil, false, err
		}
		tbl := root
		if lEntry, ok := lookupLuaField(root, "lines"); ok && !lEntry.Value.IsNil() {
			sub, isTbl := lEntry.Value.AsTable()
			if !isTbl {
				return nil, false, luaTableContext(fs, root, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: chosenPath,
					Line:        lEntry.Line,
					Column:      lEntry.Column,
					Msg:         fmt.Sprintf("field %q must be a table, got %s", "lines", lEntry.Value.Kind()),
				}, chosenPath)
			}
			tbl = sub
		} else if hEntry, ok := lookupLuaField(root, "help"); ok && !hEntry.Value.IsNil() {
			sub, isTbl := hEntry.Value.AsTable()
			if !isTbl {
				return nil, false, luaTableContext(fs, root, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: chosenPath,
					Line:        hEntry.Line,
					Column:      hEntry.Column,
					Msg:         fmt.Sprintf("field %q must be a table, got %s", "help", hEntry.Value.Kind()),
				}, chosenPath)
			}
			tbl = sub
		}
		out := make(map[int]string)
		for _, e := range tbl.Entries() {
			if e.Value.IsNil() {
				continue
			}
			var idx int
			validIdx := false
			switch e.Key.Kind() {
			case luadata.KindInt:
				n, _ := e.Key.AsInt64()
				if n >= 0 {
					idx, validIdx = int(n), true
				}
			case luadata.KindString:
				ks := strings.TrimSpace(e.Key.String())
				if strings.HasPrefix(strings.ToLower(ks), "line") {
					if n, convErr := strconv.Atoi(ks[len("line"):]); convErr == nil && n >= 0 {
						idx, validIdx = n, true
					}
				} else if n, convErr := strconv.Atoi(ks); convErr == nil && n >= 0 {
					idx, validIdx = n, true
				}
			}
			if !validIdx {
				continue
			}
			s, isStr := e.Value.AsString()
			if !isStr {
				return nil, false, luaTableContext(fs, tbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: chosenPath,
					Line:        e.Line,
					Column:      e.Column,
					Msg:         fmt.Sprintf("help line %d must be a string, got %s", idx, e.Value.Kind()),
				}, chosenPath)
			}
			if _, exists := out[idx]; !exists {
				out[idx] = s
			}
		}
		return out, true, nil
	}

	target := "gamedata/help.tdf"
	if found {
		target = chosenPath
	}
	doc, err := formats.LoadTDF(fs, target)
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if doc == nil || doc.Root == nil {
		return nil, false, nil
	}
	sec := doc.Root.Section("Help")
	if sec == nil {
		return nil, false, nil
	}
	out := make(map[int]string)
	for _, it := range sec.Assignments() {
		ks := strings.TrimSpace(it.OriginalKey)
		if ks == "" {
			ks = it.Key
		}
		if !strings.HasPrefix(strings.ToLower(ks), "line") {
			continue
		}
		n, convErr := strconv.Atoi(ks[len("line"):])
		if convErr != nil || n < 0 {
			continue
		}
		if _, exists := out[n]; !exists {
			if val, ok := sec.FirstValue("Line" + strconv.Itoa(n)); ok {
				out[n] = val
			}
		}
	}
	return out, true, nil
}
