package content

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// ResolvedUnitScript identifies the winning script asset for a unit under VFS
// mount and format precedence rules.
type ResolvedUnitScript struct {
	LogicalPath string
	Info        vfs.EntryInfo
	Found       bool
	IsBOS       bool
}

// ResolveUnitScript resolves scripts/<unit>.cob vs scripts/<unit>.bos under VFS
// precedence rules:
//   - Higher VFS mount priority (Priority, then MountOrder) always wins.
//   - Within the same "hpi" archive mount, .cob beats sibling .bos (ARMFLASH guard).
//   - Within the same non-archive ("directory") mount, .bos beats .cob.
func ResolveUnitScript(fs vfs.FSOps, unitName string) ResolvedUnitScript {
	key := CanonicalKey(unitName)
	cobPath := vfs.ResourcePath("scripts", key, "cob")
	bosPath := vfs.ResourcePath("scripts", key, "bos")
	if fs == nil {
		return ResolvedUnitScript{LogicalPath: cobPath}
	}
	cobInfo, cobErr := fs.Stat(cobPath)
	cobOK := cobErr == nil && !cobInfo.IsDir
	bosInfo, bosErr := fs.Stat(bosPath)
	bosOK := bosErr == nil && !bosInfo.IsDir

	switch {
	case !cobOK && !bosOK:
		return ResolvedUnitScript{LogicalPath: cobPath}
	case cobOK && !bosOK:
		return ResolvedUnitScript{LogicalPath: cobPath, Info: cobInfo, Found: true, IsBOS: false}
	case !cobOK && bosOK:
		return ResolvedUnitScript{LogicalPath: bosPath, Info: bosInfo, Found: true, IsBOS: true}
	}

	// Both exist: higher mount priority wins, then higher MountOrder.
	if bosInfo.Source.Priority != cobInfo.Source.Priority {
		if bosInfo.Source.Priority > cobInfo.Source.Priority {
			return ResolvedUnitScript{LogicalPath: bosPath, Info: bosInfo, Found: true, IsBOS: true}
		}
		return ResolvedUnitScript{LogicalPath: cobPath, Info: cobInfo, Found: true, IsBOS: false}
	}
	if bosInfo.Source.MountOrder != cobInfo.Source.MountOrder {
		if bosInfo.Source.MountOrder > cobInfo.Source.MountOrder {
			return ResolvedUnitScript{LogicalPath: bosPath, Info: bosInfo, Found: true, IsBOS: true}
		}
		return ResolvedUnitScript{LogicalPath: cobPath, Info: cobInfo, Found: true, IsBOS: false}
	}

	// Same mount: within an "hpi" mount, .cob beats .bos; within "directory", .bos beats .cob.
	if isArchiveProvider(cobInfo.Source) {
		return ResolvedUnitScript{LogicalPath: cobPath, Info: cobInfo, Found: true, IsBOS: false}
	}
	return ResolvedUnitScript{LogicalPath: bosPath, Info: bosInfo, Found: true, IsBOS: true}
}

// LoadUnitScript resolves and loads (or compiles, for .bos) the winning script
// for unitName, returning the compiled program, its provenance, all VFS logical
// paths read (including #include'd headers), whether a file existed, and any error.
func LoadUnitScript(fs vfs.FSOps, unitName string) (prog *cob.Program, prov vfs.Provenance, deps []string, found bool, err error) {
	res := ResolveUnitScript(fs, unitName)
	if !res.Found {
		return nil, vfs.Provenance{LogicalPath: res.LogicalPath}, nil, false, nil
	}
	prov = res.Info.Source
	prov.LogicalPath = res.LogicalPath

	data, readErr := fs.ReadFileLimit(res.LogicalPath, 4<<20)
	if readErr != nil {
		return nil, prov, []string{res.LogicalPath}, true, readErr
	}
	if res.IsBOS {
		compiled, _, includes, compileErr := bos.CompileWithDeps(data, res.LogicalPath, fs)
		deps = append([]string{res.LogicalPath}, includes...)
		if compileErr != nil {
			return nil, prov, deps, true, compileErr
		}
		return compiled, prov, deps, true, nil
	}
	loaded, loadErr := cob.Load(data)
	deps = []string{res.LogicalPath}
	if loadErr != nil {
		return nil, prov, deps, true, loadErr
	}
	return loaded, prov, deps, true, nil
}

type cachedUnitScript struct {
	prog  *cob.Program
	prov  vfs.Provenance
	deps  []string
	found bool
	err   error
}

// fillUnitRecordScripts retains unavailable programs as catalog warnings.
// Unit creation refuses a required missing program; unrelated definitions
// remain usable [04 R-COB-04 §8], DESIGN_CONTENT_VFS §3.4 C9.
func fillUnitRecordScripts(fs vfs.FSOps, records []*UnitDef) []string {
	if fs == nil || len(records) == 0 {
		return nil
	}
	cache := make(map[string]cachedUnitScript, len(records))
	var warnings []string
	for _, u := range records {
		if u == nil {
			continue
		}
		key := CanonicalKey(u.UnitName)
		res, ok := cache[key]
		if !ok {
			prog, prov, deps, found, err := LoadUnitScript(fs, u.UnitName)
			res = cachedUnitScript{prog: prog, prov: prov, deps: deps, found: found, err: err}
			cache[key] = res
		}
		u.Script = nil
		u.ScriptProvenance = res.prov
		if !res.found {
			warning := unitScriptMissingError(fs, res.prov.LogicalPath).Error()
			if res.err != nil {
				warning += ": " + res.err.Error()
			}
			warnings = append(warnings, warning)
			continue
		}
		if res.err != nil {
			// A found .bos script that failed compilation/preprocessing must
			// surface its provenance/line/snippet error without mislabeling it
			// as "unit script missing". Legacy .cob load failures preserve the
			// existing unitScriptMissingError prefix expected by retail tests.
			var bosErr *bos.Error
			if errors.As(res.err, &bosErr) {
				warnings = append(warnings, res.err.Error())
				continue
			}
			if strings.HasSuffix(strings.ToLower(res.prov.LogicalPath), ".bos") {
				providers := searchedProviderIDs(fs, res.prov.LogicalPath)
				warnings = append(warnings, fmt.Sprintf("nanolathe: unit script compile failed: logical path %s, providers searched [%s]: %v",
					res.prov.LogicalPath, strings.Join(providers, ", "), res.err))
				continue
			}
			warnings = append(warnings, unitScriptMissingError(fs, res.prov.LogicalPath).Error()+": "+res.err.Error())
			continue
		}
		if res.prog == nil || len(res.prog.Code) == 0 {
			warnings = append(warnings, unitScriptMissingError(fs, res.prov.LogicalPath).Error())
			continue
		}
		u.Script = res.prog
	}
	return warnings
}

func capturedUnitProgram(fs vfs.FSOps, unitName string) (*cob.Program, []string, string, bool) {
	prog, prov, deps, found, err := LoadUnitScript(fs, unitName)
	if !found || err != nil || !usableProgram(prog) {
		return nil, deps, prov.LogicalPath, false
	}
	return prog, deps, prov.LogicalPath, true
}
