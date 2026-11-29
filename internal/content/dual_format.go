package content

import (
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// mountPrecedence compares two VFS entries by mount precedence:
// higher Priority wins, then higher MountOrder. Equal (Priority, MountOrder)
// returns 0.
func mountPrecedence(a, b vfs.Provenance) int {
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

// resolveDualFile chooses between luaPath and legacyPath under VFS precedence:
// higher (Priority, MountOrder) wins; at equal mount, .lua beats legacy.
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

	if mountPrecedence(luaInfo.Source, legInfo.Source) < 0 {
		return legacyPath, legInfo, false, true
	}
	return luaPath, luaInfo, true, true
}

// selectDualEntries pairs .lua and legacy entries in a directory listing by
// folded stem, keeping the higher-(Priority, MountOrder) winner and preferring
// .lua over legacy at equal mount, while preserving original entries order.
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
		fold := asciiFoldContent(e.Path)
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
		cmp := mountPrecedence(e.Source, prev.entry.Source)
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

func isLuaPath(logicalPath string) bool {
	return strings.HasSuffix(asciiFoldContent(logicalPath), ".lua")
}

func defaultLuaEvalOptions() luadata.EvalOptions {
	return luadata.EvalOptions{Limits: luadata.DefaultLimits()}
}

func evalLuaTable(fs vfs.FSOps, logicalPath string, opts luadata.EvalOptions) (*luadata.Table, error) {
	if opts.Limits == (luadata.Limits{}) {
		opts.Limits = luadata.DefaultLimits()
	}
	val, err := luadata.EvalFSWithOptions(fs, logicalPath, opts)
	if err != nil {
		return nil, luadata.WithContext(fs, err, logicalPath)
	}
	tbl, ok := val.AsTable()
	if !ok {
		return nil, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}
	return tbl, nil
}

func evalLuaTableWithDeps(fs vfs.FSOps, logicalPath string, opts luadata.EvalOptions) (*luadata.Table, []string, error) {
	if opts.Limits == (luadata.Limits{}) {
		opts.Limits = luadata.DefaultLimits()
	}
	val, deps, err := luadata.EvalFSWithDeps(fs, logicalPath, opts)
	if err != nil {
		return nil, deps, luadata.WithContext(fs, err, logicalPath)
	}
	tbl, ok := val.AsTable()
	if !ok {
		return nil, deps, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}
	return tbl, deps, nil
}

type luaSectionEntry struct {
	name    string
	table   *luadata.Table
	isArray bool
}

func luaTableContext(fs vfs.FSOps, tbl *luadata.Table, err error, logicalPath string) error {
	return luadata.WithContext(fs, luadata.WithTableSource(err, tbl), logicalPath)
}

// namedLuaSections unpacks a collection of named definition sections from a
// Lua root table, supporting `{ NAME = { ... } }`, `{ <wrapperKey> = { ... } }`,
// and ordered array `{ { key = "NAME", ... }, ... }` forms in insertion order.
func namedLuaSections(fs vfs.FSOps, tbl *luadata.Table, logicalPath, wrapperKey string) ([]luaSectionEntry, error) {
	if tbl == nil {
		return nil, nil
	}
	entries := tbl.Entries()
	if wrapperKey != "" && len(entries) == 1 && entries[0].Key.Kind() == luadata.KindString &&
		asciiFoldContent(entries[0].Key.String()) == asciiFoldContent(wrapperKey) {
		if inner, ok := entries[0].Value.AsTable(); ok {
			allTables := true
			for _, ie := range inner.Entries() {
				if !ie.Value.IsNil() && ie.Value.Kind() != luadata.KindTable {
					allTables = false
					break
				}
			}
			if allTables {
				tbl = inner
				entries = tbl.Entries()
			}
		}
	}
	out := make([]luaSectionEntry, 0, len(entries))
	for _, e := range entries {
		if e.Value.IsNil() {
			continue
		}
		sub, ok := e.Value.AsTable()
		if !ok {
			return nil, luaTableContext(fs, tbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("section %s must be a table, got %s", e.Key.String(), e.Value.Kind()),
			}, logicalPath)
		}
		switch e.Key.Kind() {
		case luadata.KindString:
			out = append(out, luaSectionEntry{name: e.Key.String(), table: sub})
		case luadata.KindInt:
			name, ok := luaString(sub, "key", "")
			if !ok {
				name, ok = luaString(sub, "section", "")
			}
			if !ok {
				return nil, luaTableContext(fs, tbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        e.Line,
					Column:      e.Column,
					Msg:         fmt.Sprintf("array section #%s missing 'key' string field", e.Key.String()),
				}, logicalPath)
			}
			out = append(out, luaSectionEntry{name: name, table: sub, isArray: true})
		default:
			return nil, luaTableContext(fs, tbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("unexpected section key type %s", e.Key.Kind()),
			}, logicalPath)
		}
	}
	return out, nil
}
