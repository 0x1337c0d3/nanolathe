package modlibrary

import (
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

type requiredProduct struct {
	logical    string
	luaPath    string
	tdfPath    string
	candidates []string
}

// requiredProducts are the logical files whose absence stops the desktop
// command at start-up. The list mirrors openContent in cmd/nanolathe, which
// owns it: MOVEINFO (.lua or .tdf) and SIDEDATA (.lua or .tdf) are the hard
// requirements, and GAMEDATA.TDF is not one (docs/SPEC_CONFLICTS.md SC2).
var requiredProducts = [...]requiredProduct{
	{
		logical:    "gamedata/moveinfo.lua or gamedata/moveinfo.tdf",
		luaPath:    "gamedata/moveinfo.lua",
		tdfPath:    "gamedata/moveinfo.tdf",
		candidates: []string{"gamedata/moveinfo.lua", "gamedata/moveinfo.tdf"},
	},
	{
		logical:    "gamedata/sidedata.lua or gamedata/sidedata.tdf",
		luaPath:    "gamedata/sidedata.lua",
		tdfPath:    "gamedata/sidedata.tdf",
		candidates: []string{"gamedata/sidedata.lua", "gamedata/sidedata.tdf"},
	},
}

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

func winningRequiredIsLua(view vfs.FSOps, req requiredProduct) (isLua bool, found bool) {
	luaInfo, luaErr := view.Stat(req.luaPath)
	luaOK := luaErr == nil && !luaInfo.IsDir
	tdfInfo, tdfErr := view.Stat(req.tdfPath)
	tdfOK := tdfErr == nil && !tdfInfo.IsDir
	switch {
	case !luaOK && !tdfOK:
		return false, false
	case luaOK && !tdfOK:
		return true, true
	case !luaOK && tdfOK:
		return false, true
	}
	return mountPrecedence(luaInfo.Source, tdfInfo.Source) >= 0, true
}

func validateSideDataLua(view vfs.FSOps, logicalPath string) error {
	val, err := luadata.EvalFSWithOptions(view, logicalPath, luadata.EvalOptions{Limits: luadata.DefaultLimits()})
	if err != nil {
		return luadata.WithContext(view, err, logicalPath)
	}
	root, ok := val.AsTable()
	if !ok {
		return luadata.WithContext(view, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Msg:         fmt.Sprintf("expected top-level table, got %s", val.Kind()),
		}, logicalPath)
	}
	lookupFold := func(tbl *luadata.Table, key string) (luadata.Entry, bool) {
		for _, e := range tbl.Entries() {
			if e.Key.Kind() == luadata.KindString && strings.EqualFold(e.Key.String(), key) {
				return e, true
			}
		}
		return luadata.Entry{}, false
	}
	checkSideEntry := func(sideTbl *luadata.Table, label string) error {
		if ae, hasAnchors := lookupFold(sideTbl, "anchors"); hasAnchors && !ae.Value.IsNil() {
			if _, isTbl := ae.Value.AsTable(); !isTbl {
				return luadata.WithContext(view, luadata.WithTableSource(&luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        ae.Line,
					Column:      ae.Column,
					Msg:         fmt.Sprintf("%s anchors must be a table, got %s", label, ae.Value.Kind()),
				}, sideTbl), logicalPath)
			}
		}
		return nil
	}
	if entry, ok := lookupFold(root, "sides"); ok {
		if entry.Value.IsNil() {
			return nil
		}
		sidesTbl, isTbl := entry.Value.AsTable()
		if !isTbl {
			return luadata.WithContext(view, luadata.WithTableSource(&luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        entry.Line,
				Column:      entry.Column,
				Msg:         fmt.Sprintf("field %q must be a table, got %s", "sides", entry.Value.Kind()),
			}, root), logicalPath)
		}
		for _, e := range sidesTbl.IPairs() {
			sideTbl, isTbl := e.Value.AsTable()
			if !isTbl {
				return luadata.WithContext(view, luadata.WithTableSource(&luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        e.Line,
					Column:      e.Column,
					Msg:         fmt.Sprintf("side entry must be a table, got %s", e.Value.Kind()),
				}, sidesTbl), logicalPath)
			}
			if err := checkSideEntry(sideTbl, fmt.Sprintf("sides[%s]", e.Key.String())); err != nil {
				return err
			}
		}
		return nil
	}
	for i := 0; ; i++ {
		key := fmt.Sprintf("SIDE%d", i)
		e, ok := lookupFold(root, key)
		if !ok || e.Value.IsNil() {
			break
		}
		sideTbl, isTbl := e.Value.AsTable()
		if !isTbl {
			return luadata.WithContext(view, luadata.WithTableSource(&luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("%s must be a table, got %s", key, e.Value.Kind()),
			}, root), logicalPath)
		}
		if err := checkSideEntry(sideTbl, key); err != nil {
			return err
		}
	}
	return nil
}

// WithConfig returns the mod with file's config in place of its own: the
// content, rules and recommendations of a nanolathe-mod.json named by
// `--mod-config`, so a config can be tried against an installed mod before it
// is packaged (§4.3). The mod keeps its identity, directory and receipt.
func (m Mod) WithConfig(file Metadata) Mod {
	m.Config = file.Config
	m.ContentProfile = ""
	m.MinimumGameplay = file.MinimumGameplay
	m.Controls = file.Controls
	m.BuildMenuPageSize = file.BuildMenuPageSize
	return m
}

// ResolveProfileDefaults returns the mod unchanged. A mod's controls preset
// and gameplay minimum come from its own config, read with its metadata, so
// there is nothing left to resolve against the content; the function stays
// for the screens that ask before listing a mod (§4.3).
func ResolveProfileDefaults(baseRoots []string, m Mod) Mod { return m }

// ContentValidator is the standard §5.3 step 4 check for InstallOptions:
// mount the base install plus the staged root in a scratch overlay, apply the
// mod's content section (the base game's profile for a mod without a
// config), require every directory the section's `detect` list names, and
// require what the desktop command requires before it will start — the two
// hard-required game-data files through the section's directory view, and a
// readable translation table. A mod that would not start, or whose config
// describes other content, is never installed. baseRoots are the resolved
// base install roots (install.Resolve), without any mod.
func ContentValidator(baseRoots []string) func(stagedRoot string, meta Metadata) error {
	base := append([]string(nil), baseRoots...)
	return func(stagedRoot string, meta Metadata) error {
		roots := append(append([]string(nil), base...), stagedRoot)
		fileSystem := vfs.New()
		defer fileSystem.Close()
		if err := fileSystem.MountGameDirectories(roots); err != nil {
			return diagnostic("mounting the mod for validation failed: "+err.Error(), "<content roots>", roots, "readable content directories and archives")
		}
		profile := meta.Content()
		if missing := profile.MissingMarkers(fileSystem); len(missing) > 0 {
			return diagnostic(fmt.Sprintf("mod %s@%s does not match its config: content directory %s is missing", meta.ID, meta.Version, missing[0]), missing[0], fileSystem.ProviderIDs(), "every directory the config's content.detect names")
		}
		view := profile.Layout().Apply(fileSystem)
		for _, required := range requiredProducts {
			isLua, found := winningRequiredIsLua(view, required)
			if !found {
				return diagnostic(fmt.Sprintf("mod %s@%s would not start: required content is missing", meta.ID, meta.Version), required.logical, fileSystem.ProviderIDs(), "a mounted archive or loose file supplying it")
			}
			if isLua {
				switch required.luaPath {
				case "gamedata/moveinfo.lua":
					if _, err := content.CompileMovement(view); err != nil {
						return &diagError{
							what:      fmt.Sprintf("mod %s@%s would not start: %s does not load: %v", meta.ID, meta.Version, required.luaPath, err),
							logical:   required.luaPath,
							providers: fileSystem.ProviderIDs(),
							expected:  "a valid Lua movement class definition",
							wrapped:   err,
						}
					}
				case "gamedata/sidedata.lua":
					if err := validateSideDataLua(view, required.luaPath); err != nil {
						return &diagError{
							what:      fmt.Sprintf("mod %s@%s would not start: %s does not load: %v", meta.ID, meta.Version, required.luaPath, err),
							logical:   required.luaPath,
							providers: fileSystem.ProviderIDs(),
							expected:  "a valid Lua side definition table",
							wrapped:   err,
						}
					}
				}
			}
		}
		if _, err := content.LoadTranslationTable(view, "english"); err != nil {
			return diagnostic(fmt.Sprintf("mod %s@%s would not start: the translation table does not load: %v", meta.ID, meta.Version, err), "gamedata/translate.tdf", fileSystem.ProviderIDs(), "a readable translation table or none")
		}
		return nil
	}
}

// MissingRequirements lists the mod's `requires` paths that the base install
// does not resolve, in the metadata's order (§4.2). A mod with any is listed
// but cannot be selected. base is the base install's mounted overlay, without
// the mod.
func MissingRequirements(base vfs.FSOps, meta Metadata) []string {
	var missing []string
	for _, required := range meta.Requires {
		if base == nil {
			missing = append(missing, required)
			continue
		}
		var err error
		if strings.HasSuffix(strings.ToLower(required), ".ota") {
			_, err = formats.StatOTAFile(base, required)
		} else {
			_, err = base.Stat(required)
		}
		if err != nil {
			missing = append(missing, required)
		}
	}
	return missing
}
