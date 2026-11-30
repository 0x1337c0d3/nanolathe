package main

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/cob/bos"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

const canonicalSFXTypeH = `#ifndef SFXTYPE_H_
#define SFXTYPE_H_
#define SFXTYPE_VTOL 0
#define SFXTYPE_THRUST 1
#define SFXTYPE_WAKE1 2
#define SFXTYPE_WAKE2 3
#define SFXTYPE_REVERSEWAKE1 4
#define SFXTYPE_REVERSEWAKE2 5
#define SFXTYPE_POINTBASED 256
#define SFXTYPE_WHITESMOKE 257
#define SFXTYPE_BLACKSMOKE 258
#define SFXTYPE_SUBBUBBLES 259
#endif
`

const canonicalExpTypeH = `#ifndef EXPTYPE_H_
#define EXPTYPE_H_
#define SHATTER 1
#define EXPLODE_ON_HIT 2
#define FALL 4
#define SMOKE 8
#define FIRE 16
#define BITMAPONLY 32
#define BITMAP1 256
#define BITMAP2 512
#define BITMAP3 1024
#define BITMAP4 2048
#define BITMAP5 4096
#define BITMAPNUKE 8192
#define BITMAPMASK 16128

#define ACTIVATION 1
#define STANDINGMOVEORDERS 2
#define STANDINGFIREORDERS 3
#define HEALTH 4
#define INBUILDSTANCE 5
#define BUSY 6
#define PIECE_XZ 7
#define PIECE_Y 8
#define UNIT_XZ 9
#define UNIT_Y 10
#define UNIT_HEIGHT 11
#define XZ_ATAN 12
#define XZ_HYPOT 13
#define ATAN 14
#define HYPOT 15
#define GROUND_HEIGHT 16
#define BUILD_PERCENT_LEFT 17
#define YARD_OPEN 18
#define BUGGER_OFF 19
#define ARMORED 20
#endif
`

func exportModernAI(fs vfs.FSOps, outDir string, rep *exportReport) error {
	const logical = "gamedata/modern_ai.lua"
	if info, err := fs.Stat(logical); err == nil && !info.IsDir {
		return copyLuaWithDeps(fs, outDir, logical, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	if err := writeExportFile(outDir, logical, content.EmbeddedModernAILua()); err != nil {
		return err
	}
	rep.record(logical)
	return nil
}

var knownUnitKeys = map[string]struct{}{
	"unitname": {}, "name": {}, "description": {}, "side": {}, "objectname": {}, "category": {}, "soundcategory": {},
	"corpse": {}, "movementclass": {}, "weapon1": {}, "weapon2": {}, "weapon3": {}, "explodeas": {}, "selfdestructas": {},
	"yardmap": {}, "defaultmissiontype": {}, "wpri_badtargetcategory": {}, "wsec_badtargetcategory": {},
	"wspe_badtargetcategory": {}, "nochasecategory": {}, "ai_weight": {},
	"buildcostenergy": {}, "buildcostmetal": {}, "energymake": {}, "energyuse": {}, "metalmake": {}, "extractsmetal": {},
	"windgenerator": {}, "tidalgenerator": {}, "energystorage": {}, "metalstorage": {}, "makesmetal": {}, "buildtime": {},
	"workertime": {}, "healtime": {}, "cloakcost": {}, "cloakcostmoving": {},
	"maxvelocity": {}, "brakerate": {}, "acceleration": {}, "bankscale": {}, "pitchscale": {}, "damagemodifier": {},
	"moverate1": {}, "moverate2": {}, "turnrate": {}, "waterline": {}, "minwaterdepth": {}, "maxwaterdepth": {},
	"maxslope": {}, "badslope": {}, "maxwaterslope": {}, "badwaterslope": {}, "cruisealt": {}, "transportsize": {},
	"transportcapacity": {}, "buildangle": {}, "builddistance": {}, "sortbias": {}, "maneuverleashlength": {},
	"attackrunlength": {}, "kamikazedistance": {}, "footprintx": {}, "footprintz": {},
	"maxdamage": {}, "sightdistance": {}, "radardistance": {}, "sonardistance": {}, "radardistancejam": {},
	"sonardistancejam": {}, "mincloakdistance": {},
	"standingmoveorder": {}, "standingfireorder": {}, "init_cloaked": {}, "downloadable": {}, "builder": {},
	"stealth": {}, "bmcode": {}, "zbuffer": {}, "isairbase": {}, "istargetingupgrade": {}, "teleporter": {},
	"hidedamage": {}, "shootme": {}, "armoredstate": {}, "activatewhenbuilt": {}, "canfly": {}, "canhover": {},
	"upright": {}, "floater": {}, "amphibious": {}, "isfeature": {}, "noshadow": {}, "immunetoparalyzer": {},
	"hoverattack": {}, "antiweapons": {}, "digger": {}, "onoffable": {}, "mobilestandorders": {},
	"firestandorders": {}, "canstop": {}, "canattack": {}, "canguard": {}, "canpatrol": {}, "canmove": {},
	"canload": {}, "canreclamate": {}, "canresurrect": {}, "cancapture": {}, "candgun": {}, "kamikaze": {},
	"norestrict": {}, "showplayername": {}, "commander": {}, "cantbetransported": {}, "wacky": {},
	"selfdestructcountdown": {}, "version": {}, "copyright": {},
	"rotations": {}, "veterancythresholds": {}, "veterancyaccuracybuffrate": {},
	"transportedexplodeas": {}, "transportedselfdestructas": {},
	"previewpieces": {}, "previewpiecess": {}, "previewpiecese": {}, "previewpiecesn": {}, "previewpiecesw": {},
	"previewfaceopponent": {}, "previewobject3d": {},
}

func unitFieldGroupAndFormat(keyFold, rawVal string) (group string, expr string, comment string) {
	switch keyFold {
	case "unitname", "name", "description", "side", "objectname", "category", "soundcategory",
		"corpse", "movementclass", "weapon1", "weapon2", "weapon3", "explodeas", "selfdestructas",
		"yardmap", "defaultmissiontype", "wpri_badtargetcategory", "wsec_badtargetcategory",
		"wspe_badtargetcategory", "nochasecategory", "ai_weight", "version", "copyright":
		return "identity", formatLuaString(rawVal), ""
	case "selfdestructcountdown":
		return "combat", formatLuaString(rawVal), ""
	case "buildcostenergy", "buildcostmetal", "makesmetal", "buildtime", "workertime", "healtime",
		"cloakcost", "cloakcostmoving":
		if keyFold == "buildcostenergy" {
			comment = "energy cost"
		} else if keyFold == "buildcostmetal" {
			comment = "metal cost"
		}
		return "economy", formatLuaInt(rawVal), comment
	case "energymake", "energyuse", "metalmake", "extractsmetal", "windgenerator", "tidalgenerator",
		"energystorage", "metalstorage":
		return "economy", formatLuaFloat(rawVal), ""
	case "maxvelocity", "brakerate", "acceleration", "bankscale", "pitchscale", "damagemodifier",
		"moverate1", "moverate2":
		return "movement", formatLuaFloat(rawVal), ""
	case "turnrate", "waterline", "minwaterdepth", "maxwaterdepth", "maxslope", "badslope",
		"maxwaterslope", "badwaterslope", "cruisealt", "transportsize", "transportcapacity",
		"buildangle", "builddistance", "sortbias", "maneuverleashlength", "attackrunlength",
		"kamikazedistance", "footprintx", "footprintz":
		if keyFold == "turnrate" {
			comment = "angular units/sec"
		} else if keyFold == "buildangle" {
			comment = "0..65535"
		}
		return "movement", formatLuaInt(rawVal), comment
	case "maxdamage", "sightdistance", "radardistance", "sonardistance", "radardistancejam",
		"sonardistancejam", "mincloakdistance", "standingmoveorder", "standingfireorder":
		return "combat", formatLuaInt(rawVal), ""
	case "bmcode":
		return "flags", formatLuaInt(rawVal), ""
	case "init_cloaked", "downloadable", "builder", "stealth", "zbuffer", "isairbase",
		"istargetingupgrade", "teleporter", "hidedamage", "shootme", "armoredstate", "activatewhenbuilt",
		"canfly", "canhover", "upright", "floater", "amphibious", "isfeature", "noshadow",
		"immunetoparalyzer", "hoverattack", "antiweapons", "digger", "onoffable", "mobilestandorders",
		"firestandorders", "canstop", "canattack", "canguard", "canpatrol", "canmove", "canload",
		"canreclamate", "canresurrect", "cancapture", "candgun", "kamikaze", "norestrict",
		"showplayername", "commander", "cantbetransported", "wacky":
		return "flags", formatLuaFlag(rawVal), ""
	case "rotations", "veterancythresholds", "transportedexplodeas", "transportedselfdestructas",
		"previewpieces", "previewpiecess", "previewpiecese", "previewpiecesn", "previewpiecesw",
		"previewobject3d":
		return "extensions", formatLuaString(rawVal), ""
	case "veterancyaccuracybuffrate":
		return "extensions", formatLuaInt(rawVal), ""
	case "previewfaceopponent":
		return "extensions", formatLuaFlag(rawVal), ""
	default:
		return "other", formatLuaString(rawVal), ""
	}
}

func formatUnitLua(sec *formats.Section) []byte {
	known, unknown := dedupTDFSection(sec, knownUnitKeys)
	groups := map[string][]luaKV{}
	for _, it := range known {
		fold := content.CanonicalKey(it.Key)
		grp, expr, cmt := unitFieldGroupAndFormat(fold, it.Value)
		groups[grp] = append(groups[grp], luaKV{
			key:     strings.ToLower(it.OriginalKey),
			valExpr: expr,
			comment: cmt,
		})
	}
	var locItems []luaKV
	var otherItems []luaKV
	for _, it := range unknown {
		fold := strings.ToLower(it.OriginalKey)
		if (strings.HasSuffix(fold, "name") && fold != "unitname" && fold != "objectname" && fold != "showplayername") ||
			strings.HasSuffix(fold, "description") {
			locItems = append(locItems, luaKV{key: it.OriginalKey, valExpr: formatLuaString(it.Value)})
		} else {
			otherItems = append(otherItems, luaKV{key: it.OriginalKey, valExpr: formatLuaString(it.Value)})
		}
	}

	_, hasUnitName := sec.RawValue("unitname")
	_, hasID := sec.RawValue("id")
	if !hasUnitName && hasID {
		groups["identity"] = append([]luaKV{{key: "unitname", valExpr: `""`}}, groups["identity"]...)
	}

	unitName, _ := sec.StringValue("unitname", "")
	displayName, _ := sec.StringValue("name", "")
	var b strings.Builder
	if unitName != "" || displayName != "" {
		fmt.Fprintf(&b, "-- Unit: %s", strings.TrimSpace(unitName))
		if displayName != "" {
			fmt.Fprintf(&b, " (%s)", strings.TrimSpace(displayName))
		}
		b.WriteByte('\n')
	}
	b.WriteString("return unit {\n")
	writeAlignedKVBlock(&b, "\t", "Identity", groups["identity"])
	writeAlignedKVBlock(&b, "\t", "Economy", groups["economy"])
	writeAlignedKVBlock(&b, "\t", "Movement & Geometry", groups["movement"])
	writeAlignedKVBlock(&b, "\t", "Combat & Sensors", groups["combat"])
	writeAlignedKVBlock(&b, "\t", "Capabilities & Flags", groups["flags"])
	writeAlignedKVBlock(&b, "\t", "Extensions", groups["extensions"])
	writeAlignedKVBlock(&b, "\t", "Localization", locItems)
	writeAlignedKVBlock(&b, "\t", "Other", otherItems)
	b.WriteString("}\n")
	return []byte(b.String())
}

func unitLuaEvalOpts() luadata.EvalOptions {
	g := luadata.NewTable()
	g.SetString("unit", luadata.GoFunc(func(args []luadata.Value) ([]luadata.Value, error) {
		if len(args) != 1 {
			return nil, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("unit() expects 1 table argument, got %d", len(args))}
		}
		return []luadata.Value{args[0]}, nil
	}))
	return luadata.EvalOptions{Limits: luadata.DefaultLimits(), Globals: g}
}

func exportUnitsAndScripts(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	rawEntries, err := fs.ReadDir("units")
	if err != nil {
		return fmt.Errorf("nanolathe: listing units/: %w", err)
	}
	selected := selectDualEntries(rawEntries, ".fbi")
	sel := opts.Selectors
	exportedScripts := make(map[string]bool)

	for _, e := range selected {
		base := path.Base(e.Path)
		stem := stripExt(base, ".fbi", ".lua")
		if isLuaLogicalPath(e.Path) {
			tblVal, _, err := luadata.EvalFSWithDeps(fs, e.Path, unitLuaEvalOpts())
			if err != nil {
				return luadata.WithContext(fs, err, e.Path)
			}
			tbl, ok := tblVal.AsTable()
			if !ok {
				return luadata.WithContext(fs, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: e.Path,
					Msg:         fmt.Sprintf("expected top-level table, got %s", tblVal.Kind()),
				}, e.Path)
			}
			unitName := ""
			if en, ok := tbl.GetFolded("unitname"); ok {
				unitName = en.Value.String()
			} else if en, ok := tbl.GetFolded("id"); ok {
				unitName = en.Value.String()
			}
			if sel.wantsAnyUnits() && sel.matchUnit(stem, unitName) {
				if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, unitLuaEvalOpts(), rep); err != nil {
					return err
				}
				if isArchiveProvider(e.Source) {
					rep.recordArchiveProvider(e.Path, e.Source.ProviderID())
				}
			}
			scriptKey := content.CanonicalKey(unitName)
			if scriptKey == "" {
				scriptKey = content.CanonicalKey(stem)
			}
			if sel.wantsAnyScripts() && scriptKey != "" && !exportedScripts[scriptKey] && sel.matchScript(scriptKey) {
				if err := exportOneUnitScript(fs, opts.OutDir, scriptKey, false, rep); err != nil {
					return err
				}
				exportedScripts[scriptKey] = true
			}
			continue
		}

		// Legacy .fbi: parse before SC24 drop check and stop early if UNITINFO missing
		// (matching compileUnitsWithLanguage).
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			return fmt.Errorf("nanolathe: reading unit %s: %w", e.Path, err)
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return formats.WithTDFContext(fs, err, e.Path)
		}
		sec := doc.Root.Section("UNITINFO")
		if sec == nil {
			break
		}
		if !isArchiveProvider(e.Source) {
			// SC24: loose .fbi files are dropped.
			continue
		}

		unitName, _ := sec.StringValue("unitname", "")
		if sel.wantsAnyUnits() && sel.matchUnit(stem, unitName) {
			outLogical := "units/" + strings.ToLower(stem) + ".lua"
			if err := writeExportFile(opts.OutDir, outLogical, formatUnitLua(sec)); err != nil {
				return err
			}
			rep.record(outLogical)
			if isArchiveProvider(e.Source) {
				rep.recordArchiveProvider(outLogical, e.Source.ProviderID())
			}
		}

		scriptKey := content.CanonicalKey(unitName)
		if scriptKey == "" {
			scriptKey = content.CanonicalKey(stem)
		}
		if sel.wantsAnyScripts() && scriptKey != "" && !exportedScripts[scriptKey] && sel.matchScript(scriptKey) {
			if err := exportOneUnitScript(fs, opts.OutDir, scriptKey, false, rep); err != nil {
				return err
			}
			exportedScripts[scriptKey] = true
		}
	}

	// If --only scripts/<unit> named a unit not seen in units/, try resolving it directly.
	if sel.selective {
		var missingKeys []string
		for k := range sel.scriptIDs {
			if !exportedScripts[k] {
				missingKeys = append(missingKeys, k)
			}
		}
		sort.Strings(missingKeys)
		for _, k := range missingKeys {
			if err := exportOneUnitScript(fs, opts.OutDir, k, true, rep); err != nil {
				return err
			}
			sel.matched["scripts/"+k] = true
			exportedScripts[k] = true
		}
		// Ensure headers are exported if any script was selectively exported.
		if len(exportedScripts) > 0 && !sel.wantsHeaders() {
			if err := exportHeaders(fs, opts.OutDir, rep); err != nil {
				return err
			}
		}
	}
	return nil
}

func exportOneUnitScript(fs vfs.FSOps, outDir, unitKey string, required bool, rep *exportReport) error {
	res := content.ResolveUnitScript(fs, unitKey)
	if !res.Found {
		if required {
			return fmt.Errorf("nanolathe: unit script missing: logical path %s, expected .cob or .bos script", res.LogicalPath)
		}
		return nil
	}
	data, err := fs.ReadFileLimit(res.LogicalPath, 4<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading script %s: %w", res.LogicalPath, err)
	}
	outLogical := "scripts/" + unitKey + ".bos"
	if res.IsBOS {
		if _, _, _, err := bos.CompileWithDeps(data, res.LogicalPath, fs); err != nil {
			return err
		}
		if err := writeExportFile(outDir, outLogical, data); err != nil {
			return err
		}
		rep.record(outLogical)
		return nil
	}
	prog, err := cob.Load(data)
	if err != nil {
		return fmt.Errorf("nanolathe: loading COB %s: %w", res.LogicalPath, err)
	}
	bosSrc, err := bos.Decompile(prog)
	if err != nil {
		return fmt.Errorf("nanolathe: decompiling COB %s: %w", res.LogicalPath, err)
	}
	if err := writeExportFile(outDir, outLogical, []byte(bosSrc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func exportHeaders(fs vfs.FSOps, outDir string, rep *exportReport) error {
	exported := make(map[string]bool)
	var walkHeaders func(dir string) error
	walkHeaders = func(dir string) error {
		entries, err := fs.ReadDir(dir)
		if err != nil {
			if errors.Is(err, vfs.ErrNotFound) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			if e.IsDir {
				if err := walkHeaders(e.Path); err != nil {
					return err
				}
				continue
			}
			lower := strings.ToLower(e.Path)
			if !strings.HasSuffix(lower, ".h") {
				continue
			}
			data, rerr := fs.ReadFileLimit(e.Path, 1<<20)
			if rerr != nil {
				return fmt.Errorf("nanolathe: reading header %s: %w", e.Path, rerr)
			}
			if err := writeExportFile(outDir, lower, data); err != nil {
				return err
			}
			rep.record(lower)
			exported[lower] = true
		}
		return nil
	}
	if err := walkHeaders("scripts"); err != nil {
		return err
	}
	if !exported["scripts/sfxtype.h"] && !exported["scripts/headers/sfxtype.h"] {
		if err := writeExportFile(outDir, "scripts/headers/sfxtype.h", []byte(canonicalSFXTypeH)); err != nil {
			return err
		}
		rep.record("scripts/headers/sfxtype.h")
	}
	if !exported["scripts/exptype.h"] && !exported["scripts/headers/exptype.h"] {
		if err := writeExportFile(outDir, "scripts/headers/exptype.h", []byte(canonicalExpTypeH)); err != nil {
			return err
		}
		rep.record("scripts/headers/exptype.h")
	}
	return nil
}

var knownWeaponKeys = map[string]struct{}{
	"id": {}, "name": {},
	"weaponvelocity": {}, "startvelocity": {}, "weaponacceleration": {},
	"reloadtime": {}, "weapontimer": {}, "burstrate": {}, "duration": {}, "randomdecay": {},
	"smokedelay": {}, "flighttime": {}, "holdtime": {}, "shakeduration": {},
	"turnrate": {}, "minbarrelangle": {},
	"range": {}, "coverage": {}, "areaofeffect": {}, "edgeeffectiveness": {}, "energypershot": {},
	"metalpershot": {}, "burst": {}, "sprayangle": {},
	"accuracy": {}, "tolerance": {}, "pitchtolerance": {}, "shakemagnitude": {}, "firestarter": {},
	"rendertype": {}, "color": {}, "color2": {},
	"noautorange": {}, "soundtrigger": {}, "guidance": {}, "tracks": {}, "lineofsight": {},
	"ballistic": {}, "unitsonly": {}, "groundbounce": {}, "waterweapon": {}, "toairweapon": {},
	"smoketrail": {}, "turret": {}, "selfprop": {}, "propeller": {}, "noexplode": {}, "burnblow": {},
	"twophase": {}, "cruise": {}, "commandfire": {}, "stockpile": {},
	"targetable": {}, "interceptor": {}, "beamweapon": {}, "shellweapon": {}, "dropped": {},
	"vlaunch": {}, "meteor": {}, "noradar": {}, "paralyzer": {}, "startsmoke": {}, "endsmoke": {},
	"nottoair": {}, "toaironly": {}, "nottounderwater": {}, "surfacefire": {},
	"notoverwater": {}, "notoverland": {}, "nomapweaponalert": {}, "reloadbar": {},
	"model": {}, "explosiongaf": {}, "explosionart": {}, "waterexplosiongaf": {},
	"waterexplosionart": {}, "lavaexplosiongaf": {}, "lavaexplosionart": {},
	"soundstart": {}, "soundhit": {}, "soundwater": {},
}

func weaponFieldFormat(keyFold, rawVal string) (expr string, comment string) {
	switch keyFold {
	case "id", "range", "coverage", "areaofeffect", "burst", "sprayangle", "accuracy",
		"tolerance", "pitchtolerance", "shakemagnitude", "firestarter", "rendertype", "color", "color2":
		return formatLuaInt(rawVal), ""
	case "weaponvelocity", "startvelocity", "weaponacceleration", "reloadtime", "weapontimer",
		"burstrate", "duration", "randomdecay", "smokedelay", "flighttime", "holdtime",
		"shakeduration", "turnrate", "minbarrelangle", "edgeeffectiveness", "energypershot", "metalpershot":
		switch keyFold {
		case "reloadtime", "weapontimer", "burstrate", "duration", "flighttime", "holdtime", "shakeduration":
			comment = "sec"
		case "minbarrelangle":
			comment = "deg"
		}
		return formatLuaFloat(rawVal), comment
	case "name", "model", "explosiongaf", "explosionart", "waterexplosiongaf", "waterexplosionart",
		"lavaexplosiongaf", "lavaexplosionart", "soundstart", "soundhit", "soundwater":
		return formatLuaString(rawVal), ""
	default:
		return formatLuaFlag(rawVal), ""
	}
}

func formatWeaponSectionBlock(b *strings.Builder, sec *formats.Section, name string) {
	fmt.Fprintf(b, "\t%s = {\n", formatLuaKey(name))
	known, unknown := dedupTDFSection(sec, knownWeaponKeys)
	var items []luaKV
	for _, it := range known {
		fold := content.CanonicalKey(it.Key)
		expr, cmt := weaponFieldFormat(fold, it.Value)
		items = append(items, luaKV{
			key:     strings.ToLower(it.OriginalKey),
			valExpr: expr,
			comment: cmt,
		})
	}
	for _, it := range unknown {
		items = append(items, luaKV{
			key:     it.OriginalKey,
			valExpr: formatLuaString(it.Value),
		})
	}
	writeAlignedKVBlock(b, "\t\t", "", items)

	if dmgSec := sec.Section("DAMAGE"); dmgSec != nil {
		b.WriteString("\t\tdamage = {\n")
		var dmgItems []luaKV
		if defRaw, hasDef := dmgSec.StringValue("default", ""); hasDef {
			dmgItems = append(dmgItems, luaKV{key: "default", valExpr: formatLuaInt(defRaw)})
		}
		// Detect case-variant duplicates in [DAMAGE].
		resolved := dmgSec.ResolvedAssignments()
		seenFold := make(map[string]bool)
		hasCaseCollision := false
		for _, item := range resolved {
			ck := content.CanonicalKey(item.Key)
			if ck == "default" {
				continue
			}
			if seenFold[ck] {
				hasCaseCollision = true
				break
			}
			seenFold[ck] = true
		}
		if hasCaseCollision {
			// Emit in ResolvedAssignments order so compileWeaponLuaRecord's lower-bound
			// insert reproduces compileWeaponRecord's exact damageOrder.
			for _, item := range resolved {
				if content.CanonicalKey(item.Key) == "default" {
					continue
				}
				val := dmgSec.IntValue(item.Key, 0)
				dmgItems = append(dmgItems, luaKV{
					key:     item.OriginalKey,
					valExpr: strconv.FormatInt(int64(val), 10),
				})
			}
		} else {
			seenOrig := make(map[string]int)
			var ordered []formats.Item
			for _, item := range dmgSec.Assignments() {
				if content.CanonicalKey(item.Key) == "default" {
					continue
				}
				if idx, ok := seenOrig[item.OriginalKey]; ok {
					ordered[idx] = item
				} else {
					seenOrig[item.OriginalKey] = len(ordered)
					ordered = append(ordered, item)
				}
			}
			for _, item := range ordered {
				dmgItems = append(dmgItems, luaKV{
					key:     item.OriginalKey,
					valExpr: formatLuaInt(item.Value),
				})
			}
		}
		writeAlignedKVBlock(b, "\t\t\t", "", dmgItems)
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n")
}

func formatWeaponsFileLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	for _, sec := range doc.Root.Sections() {
		name := trimTDFSpace(sec.OriginalName)
		if name == "" {
			continue
		}
		formatWeaponSectionBlock(&b, sec, name)
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportWeapons(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	rawEntries, err := fs.ReadDir("weapons")
	if err != nil {
		return fmt.Errorf("nanolathe: listing weapons/: %w", err)
	}
	selected := selectDualEntries(rawEntries, ".tdf")
	sel := opts.Selectors
	for _, e := range selected {
		stem := stripExt(path.Base(e.Path), ".tdf", ".lua")
		if !sel.matchWeaponGroup(stem) {
			continue
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		if !isArchiveProvider(e.Source) {
			// SC24: loose .tdf weapon files are skipped.
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			return fmt.Errorf("nanolathe: reading weapon file %s: %w", e.Path, err)
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return formats.WithTDFContext(fs, err, e.Path)
		}
		outLogical := "weapons/" + strings.ToLower(stem) + ".lua"
		if err := writeExportFile(opts.OutDir, outLogical, formatWeaponsFileLua(doc)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

var knownFeatureKeys = map[string]struct{}{
	"description": {}, "footprintx": {}, "footprintz": {}, "height": {},
	"object": {}, "filename": {}, "seqname": {}, "seqnameshad": {},
	"seqnameburn": {}, "seqnameburnshad": {}, "seqnamedie": {}, "seqnamedieshad": {},
	"seqnamereclamate": {}, "seqnamereclamateshad": {},
	"metal": {}, "energy": {}, "damage": {},
	"spreadchance": {}, "reproduce": {}, "reproducearea": {}, "sparktime": {}, "burnweapon": {},
	"animating": {}, "animtrans": {}, "shadtrans": {},
	"flamable": {}, "geothermal": {}, "blocking": {}, "reclaimable": {}, "autoreclaimable": {},
	"indestructible": {}, "nodisplayinfo": {}, "nodrawundergray": {},
	"featuredead": {}, "featurereclamate": {}, "featureburnt": {},
}

func featureFieldFormat(keyFold, rawVal string) (expr string, comment string) {
	switch keyFold {
	case "description", "object", "filename", "seqname", "seqnameshad", "seqnameburn", "seqnameburnshad",
		"seqnamedie", "seqnamedieshad", "seqnamereclamate", "seqnamereclamateshad", "burnweapon",
		"featuredead", "featurereclamate", "featureburnt":
		return formatLuaString(rawVal), ""
	case "footprintx", "footprintz", "height", "metal", "energy", "damage",
		"spreadchance", "reproduce", "reproducearea", "animating", "animtrans", "shadtrans":
		return formatLuaInt(rawVal), ""
	case "sparktime":
		return formatLuaFloat(rawVal), "sec"
	default:
		return formatLuaFlag(rawVal), ""
	}
}

func formatFeaturesFileLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	for _, sec := range doc.Root.Sections() {
		name := trimTDFSpace(sec.OriginalName)
		if name == "" {
			name = trimTDFSpace(sec.Name)
		}
		if name == "" {
			continue
		}
		fmt.Fprintf(&b, "\t%s = {\n", formatLuaKey(name))
		known, unknown := dedupTDFSection(sec, knownFeatureKeys)
		var items []luaKV
		for _, it := range known {
			fold := content.CanonicalKey(it.Key)
			expr, cmt := featureFieldFormat(fold, it.Value)
			items = append(items, luaKV{
				key:     strings.ToLower(it.OriginalKey),
				valExpr: expr,
				comment: cmt,
			})
		}
		for _, it := range unknown {
			items = append(items, luaKV{
				key:     it.OriginalKey,
				valExpr: formatLuaString(it.Value),
			})
		}
		writeAlignedKVBlock(&b, "\t\t", "", items)
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportFeatures(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	sel := opts.Selectors
	maxBytes := int64(formats.DefaultTDFLimits().MaxBytes)
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := fs.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("nanolathe: listing %s: %w", dir, err)
		}
		selected := selectDualEntries(entries, ".tdf")
		selectedPaths := make(map[string]bool, len(selected))
		for _, se := range selected {
			selectedPaths[se.Path] = true
		}
		for _, e := range entries {
			if e.IsDir {
				if err := walk(e.Path); err != nil {
					return err
				}
				continue
			}
			if !selectedPaths[e.Path] {
				continue
			}
			rel := strings.TrimPrefix(strings.ToLower(e.Path), "features/")
			relStem := stripExt(rel, ".tdf", ".lua")
			if !sel.matchFeatureRel(relStem) {
				continue
			}
			if isLuaLogicalPath(e.Path) {
				if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
					return err
				}
				continue
			}
			data, err := fs.ReadFileLimit(e.Path, maxBytes)
			if err != nil {
				return fmt.Errorf("nanolathe: reading feature file %s: %w", e.Path, err)
			}
			doc, err := formats.ParseTDF(data)
			if err != nil {
				return formats.WithTDFContext(fs, err, e.Path)
			}
			outLogical := "features/" + relStem + ".lua"
			if err := writeExportFile(opts.OutDir, outLogical, formatFeaturesFileLua(doc)); err != nil {
				return err
			}
			rep.record(outLogical)
		}
		return nil
	}
	return walk("features")
}

var sideAnchorNames = [30]string{
	"LOGO", "ENERGYBAR", "ENERGYNUM", "ENERGYMAX", "ENERGY0",
	"METALBAR", "METALNUM", "METALMAX", "METAL0",
	"TOTALUNITS", "TOTALTIME", "ENERGYPRODUCED", "ENERGYCONSUMED",
	"METALPRODUCED", "METALCONSUMED", "LOGO2", "UNITNAME", "DAMAGEBAR",
	"UNITMETALMAKE", "UNITMETALUSE", "UNITENERGYMAKE", "UNITENERGYUSE",
	"MISSIONTEXT", "UNITNAME2", "DAMAGEBAR2", "NAME", "DESCRIPTION",
	"RELOAD1", "RELOAD2", "RELOAD3",
}

func formatSidedataLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	if gen := doc.Root.Section("GENERAL"); gen != nil {
		if bh, ok := gen.StringValue("baseheight", ""); ok {
			fmt.Fprintf(&b, "\tbaseheight = %s,\n", formatLuaInt(bh))
		}
	}
	b.WriteString("\tsides = {\n")
	for i := 0; ; i++ {
		sec := doc.Root.Section(fmt.Sprintf("SIDE%d", i))
		if sec == nil {
			break
		}
		b.WriteString("\t\t{\n")
		var scalar []luaKV
		for _, spec := range []struct {
			key   string
			isInt bool
		}{
			{"name", false},
			{"nameprefix", false},
			{"commander", false},
			{"intgaf", false},
			{"font", false},
			{"fontgui", false},
			{"energycolor", true},
			{"metalcolor", true},
		} {
			val, ok := sec.StringValue(spec.key, "")
			if !ok {
				continue
			}
			expr := formatLuaString(val)
			if spec.isInt {
				expr = formatLuaInt(val)
			}
			scalar = append(scalar, luaKV{key: spec.key, valExpr: expr})
		}
		writeAlignedKVBlock(&b, "\t\t\t", "", scalar)
		b.WriteString("\t\t\tanchors = {\n")
		for _, anchorName := range sideAnchorNames {
			sub := sec.Section(anchorName)
			if sub == nil {
				continue
			}
			x1 := sub.IntValue("x1", 0)
			y1 := sub.IntValue("y1", 0)
			x2 := sub.IntValue("x2", 0)
			y2 := sub.IntValue("y2", 0)
			fmt.Fprintf(&b, "\t\t\t\t%-15s = { x1 = %d, y1 = %d, x2 = %d, y2 = %d },\n",
				anchorName, x1, y1, x2, y2)
		}
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n")
	if cb := doc.Root.Section("CANBUILD"); cb != nil {
		b.WriteString("\tcanbuild = {\n")
		for _, builder := range cb.Sections() {
			bName := trimTDFSpace(builder.OriginalName)
			if bName == "" {
				continue
			}
			var btns []string
			for i := 1; ; i++ {
				btn, ok := builder.StringValue(fmt.Sprintf("canbuild%d", i), "")
				if !ok {
					break
				}
				if trimTDFSpace(btn) == "" {
					continue
				}
				btns = append(btns, formatLuaString(btn))
			}
			fmt.Fprintf(&b, "\t\t%s = { %s },\n", formatLuaKey(bName), strings.Join(btns, ", "))
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportSidedata(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, _, isLua, found := resolveDualFile(fs, "gamedata/sidedata.lua", "gamedata/sidedata.tdf")
	if !found {
		return fmt.Errorf("nanolathe: gamedata/sidedata.tdf not found")
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	data, err := fs.ReadFileLimit(chosen, 1<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/sidedata.lua"
	if err := writeExportFile(outDir, outLogical, formatSidedataLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

var moveKeys = []string{
	"name", "footprintx", "footprintz", "maxwaterdepth", "minwaterdepth",
	"maxslope", "badslope", "maxwaterslope", "badwaterslope",
}

func formatMoveinfoLua(doc *formats.Document, factionMode bool) []byte {
	var b strings.Builder
	b.WriteString("return {\n\tclasses = {\n")
	emitSec := func(sec *formats.Section) {
		name, ok := sec.StringValue("Name", "")
		if !ok || trimTDFSpace(name) == "" {
			return
		}
		b.WriteString("\t\t{\n")
		var items []luaKV
		for _, k := range moveKeys {
			raw, has := sec.StringValue(k, "")
			if !has {
				continue
			}
			expr := formatLuaInt(raw)
			if k == "name" {
				expr = formatLuaString(raw)
			}
			items = append(items, luaKV{key: k, valExpr: expr})
		}
		writeAlignedKVBlock(&b, "\t\t\t", "", items)
		b.WriteString("\t\t},\n")
	}
	if factionMode {
		for _, sec := range doc.Root.Sections() {
			emitSec(sec)
		}
	} else {
		for i := 0; i < 32; i++ {
			sec := doc.Root.Section(fmt.Sprintf("CLASS%d", i))
			if sec == nil {
				continue
			}
			emitSec(sec)
		}
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportMoveinfo(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, _, isLua, found := resolveDualFile(fs, "gamedata/moveinfo.lua", "gamedata/moveinfo.tdf")
	if !found {
		return fmt.Errorf("nanolathe: gamedata/moveinfo.tdf not found")
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	data, err := fs.ReadFileLimit(chosen, 1<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/moveinfo.lua"
	if err := writeExportFile(outDir, outLogical, formatMoveinfoLua(doc, false)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

var soundSlotKeys = []string{
	"select", "underattack", "activate", "deactivate", "ok", "arrived",
	"cant", "unitcomplete", "build", "repair", "working", "load", "unload",
	"cloak", "uncloak", "capture", "count5", "count4", "count3", "count2",
	"count1", "count0", "canceldestruct",
}

func formatSoundLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n\tcategories = {\n")
	for _, sec := range doc.Root.Sections() {
		name := trimTDFSpace(sec.OriginalName)
		if name == "" {
			continue
		}
		fmt.Fprintf(&b, "\t\t%s = {\n", formatLuaKey(name))
		var items []luaKV
		for _, base := range soundSlotKeys {
			if bare, ok := sec.StringValue(base, ""); ok {
				items = append(items, luaKV{key: base, valExpr: formatLuaString(bare)})
				if capVal, okCap := sec.StringValue(base+"text", ""); okCap {
					items = append(items, luaKV{key: base + "text", valExpr: formatLuaString(capVal)})
				}
			}
			for i := 1; ; i++ {
				k := fmt.Sprintf("%s%d", base, i)
				val, ok := sec.StringValue(k, "")
				if !ok {
					break
				}
				items = append(items, luaKV{key: k, valExpr: formatLuaString(val)})
				if capVal, okCap := sec.StringValue(k+"text", ""); okCap {
					items = append(items, luaKV{key: k + "text", valExpr: formatLuaString(capVal)})
				}
			}
		}
		writeAlignedKVBlock(&b, "\t\t\t", "", items)
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportSound(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, _, isLua, found := resolveDualFile(fs, "gamedata/sound.lua", "gamedata/sound.tdf")
	if !found {
		return nil
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	data, err := fs.ReadFileLimit(chosen, 2<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/sound.lua"
	if err := writeExportFile(outDir, outLogical, formatSoundLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatAllSoundLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n\taliases = {\n")
	for _, sec := range doc.Root.Sections() {
		alias := trimTDFSpace(sec.OriginalName)
		snd, hasSound := sec.StringValue("sound", "")
		if alias == "" || !hasSound {
			continue
		}
		fmt.Fprintf(&b, "\t\t{ alias = %s, sound = %s },\n", formatLuaString(alias), formatLuaString(snd))
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportAllSound(fs vfs.FSOps, outDir string, rep *exportReport) error {
	chosen, _, isLua, found := resolveDualFile(fs, "gamedata/allsound.lua", "gamedata/allsound.tdf")
	if !found {
		return nil
	}
	if isLua {
		return copyLuaWithDeps(fs, outDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep)
	}
	data, err := fs.ReadFileLimit(chosen, 1<<20)
	if err != nil {
		return fmt.Errorf("nanolathe: reading %s: %w", chosen, err)
	}
	doc, err := formats.ParseTDF(data)
	if err != nil {
		return formats.WithTDFContext(fs, err, chosen)
	}
	const outLogical = "gamedata/allsound.lua"
	if err := writeExportFile(outDir, outLogical, formatAllSoundLua(doc)); err != nil {
		return err
	}
	rep.record(outLogical)
	return nil
}

func formatDownloadLua(doc *formats.Document, factionMode bool) []byte {
	return formatDownloadLuaWithOrder(doc, factionMode, nil)
}

func formatDownloadLuaWithOrder(doc *formats.Document, factionMode bool, fileOrder *int) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	if fileOrder != nil && !factionMode {
		fmt.Fprintf(&b, "\torder = %d,\n", *fileOrder)
	}
	b.WriteString("\tmenus = {\n")
	for _, sec := range doc.Root.Sections() {
		builder, _ := sec.StringValue("UNITMENU", "")
		unit, _ := sec.StringValue("UNITNAME", "")
		if factionMode {
			fmt.Fprintf(&b, "\t\t{ builder = %s, unit = %s },\n", formatLuaString(builder), formatLuaString(unit))
			continue
		}
		menu := uint8(sec.IntValue("MENU", 0))
		button := uint8(sec.IntValue("BUTTON", 0))
		fmt.Fprintf(&b, "\t\t{ builder = %s, menu = %d, button = %d, unit = %s },\n",
			formatLuaString(builder), menu, button, formatLuaString(unit))
	}
	b.WriteString("\t},\n}\n")
	return []byte(b.String())
}

func exportDownloads(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	var entries []vfs.EntryInfo
	var err error
	if ordered, ok := fs.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		entries, err = ordered.RetailReadDir("download")
	} else {
		entries, err = fs.ReadDir("download")
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing download/: %w", err)
	}
	selected := selectDualEntries(entries, ".tdf")
	sel := opts.Selectors
	for fileOrder, e := range selected {
		stem := stripExt(path.Base(e.Path), ".tdf", ".lua")
		if !sel.matchDownload(stem) {
			continue
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			return fmt.Errorf("nanolathe: reading %s: %w", e.Path, err)
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return formats.WithTDFContext(fs, err, e.Path)
		}
		ord := fileOrder
		outLogical := "download/" + strings.ToLower(stem) + ".lua"
		if err := writeExportFile(opts.OutDir, outLogical, formatDownloadLuaWithOrder(doc, false, &ord)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

func exportGUIs(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	entries, err := fs.ReadDir("guis")
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing guis/: %w", err)
	}
	selected := selectDualEntries(entries, ".gui")
	sel := opts.Selectors
	for _, e := range selected {
		stem := stripExt(path.Base(e.Path), ".gui", ".lua")
		if !sel.matchGUI(stem) {
			continue
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			return fmt.Errorf("nanolathe: reading %s: %w", e.Path, err)
		}
		if len(data) == 0 {
			// Preserve 0-byte .gui page-suppression overrides (e.g. Beta 98).
			outLogical := "guis/" + strings.ToLower(stem) + ".gui"
			if err := writeExportFile(opts.OutDir, outLogical, nil); err != nil {
				return err
			}
			rep.record(outLogical)
			continue
		}
		parsed, err := formats.LoadGUI(data)
		if err != nil {
			return fmt.Errorf("nanolathe: parsing GUI %s: %w", e.Path, err)
		}
		outLogical := "guis/" + strings.ToLower(stem) + ".lua"
		if err := writeExportFile(opts.OutDir, outLogical, formats.FormatGUILua(parsed)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

func formatAIProfileLua(directives []content.AIDirective) []byte {
	// Check if clean { any/easy/medium/hard = { weights = ..., limits = ... } } form is 100% lossless:
	// - every plan directive has exactly 1 valid plan arg ("any"/"easy"/"medium"/"hard")
	// - no plan is re-entered after switching to another plan
	type planBlock struct {
		name      string
		weights   [][2]string
		limits    [][2]string
		weightDup bool
		limitDup  bool
		seenW     map[string]bool
		seenL     map[string]bool
	}
	validPlan := func(s string) (string, bool) {
		f := content.CanonicalKey(s)
		switch f {
		case "any", "easy", "medium", "hard":
			return f, true
		}
		return "", false
	}

	canClean := true
	var blocks []*planBlock
	seenPlans := make(map[string]bool)
	var cur *planBlock
	for _, d := range directives {
		switch d.Keyword {
		case content.AIDirectivePlan:
			if len(d.Args) != 1 {
				canClean = false
				break
			}
			pn, ok := validPlan(d.Args[0])
			if !ok {
				canClean = false
				break
			}
			if cur == nil || cur.name != pn {
				if seenPlans[pn] {
					canClean = false
					break
				}
				seenPlans[pn] = true
				cur = &planBlock{
					name:  pn,
					seenW: make(map[string]bool),
					seenL: make(map[string]bool),
				}
				blocks = append(blocks, cur)
			}
		case content.AIDirectiveWeight:
			if cur == nil || len(d.Args) == 0 {
				continue
			}
			val := ""
			if len(d.Args) >= 2 {
				val = d.Args[1]
			}
			ck := content.CanonicalKey(d.Args[0])
			if cur.seenW[ck] {
				cur.weightDup = true
			}
			cur.seenW[ck] = true
			cur.weights = append(cur.weights, [2]string{d.Args[0], val})
		case content.AIDirectiveLimit:
			if cur == nil || len(d.Args) == 0 {
				continue
			}
			val := ""
			if len(d.Args) >= 2 {
				val = d.Args[1]
			}
			ck := content.CanonicalKey(d.Args[0])
			if cur.seenL[ck] {
				cur.limitDup = true
			}
			cur.seenL[ck] = true
			cur.limits = append(cur.limits, [2]string{d.Args[0], val})
		}
		if !canClean {
			break
		}
	}

	var b strings.Builder
	b.WriteString("return {\n")
	if !canClean {
		b.WriteString("\tdirectives = {\n")
		for _, d := range directives {
			var parts []string
			parts = append(parts, formatLuaString(d.Keyword))
			for _, arg := range d.Args {
				parts = append(parts, formatLuaString(arg))
			}
			fmt.Fprintf(&b, "\t\t{ %s },\n", strings.Join(parts, ", "))
		}
		b.WriteString("\t},\n}\n")
		return []byte(b.String())
	}

	for _, blk := range blocks {
		if len(blk.weights) == 0 && len(blk.limits) == 0 {
			fmt.Fprintf(&b, "\t%s = {},\n", blk.name)
			continue
		}
		fmt.Fprintf(&b, "\t%s = {\n", blk.name)
		if len(blk.weights) > 0 {
			b.WriteString("\t\tweights = {\n")
			if blk.weightDup {
				for _, w := range blk.weights {
					fmt.Fprintf(&b, "\t\t\t{ %s, %s },\n", formatLuaString(w[0]), formatLuaFloat(w[1]))
				}
			} else {
				var items []luaKV
				for _, w := range blk.weights {
					items = append(items, luaKV{key: w[0], valExpr: formatLuaFloat(w[1])})
				}
				writeAlignedKVBlock(&b, "\t\t\t", "", items)
			}
			b.WriteString("\t\t},\n")
		}
		if len(blk.limits) > 0 {
			b.WriteString("\t\tlimits = {\n")
			if blk.limitDup {
				for _, l := range blk.limits {
					fmt.Fprintf(&b, "\t\t\t{ %s, %s },\n", formatLuaString(l[0]), formatLuaInt(l[1]))
				}
			} else {
				var items []luaKV
				for _, l := range blk.limits {
					items = append(items, luaKV{key: l[0], valExpr: formatLuaInt(l[1])})
				}
				writeAlignedKVBlock(&b, "\t\t\t", "", items)
			}
			b.WriteString("\t\t},\n")
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportAIProfiles(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	rawEntries, err := fs.ReadDir("ai")
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("nanolathe: listing ai/: %w", err)
	}
	selected := selectDualEntries(rawEntries, ".txt")
	sel := opts.Selectors
	for _, e := range selected {
		stem := stripExt(path.Base(e.Path), ".txt", ".lua")
		if !sel.matchAI(stem) {
			continue
		}
		if isLuaLogicalPath(e.Path) {
			if err := copyLuaWithDeps(fs, opts.OutDir, e.Path, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
				return err
			}
			continue
		}
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			return fmt.Errorf("nanolathe: reading %s: %w", e.Path, err)
		}
		directives := content.ParseAIDirectives(data)
		origStem := stripExt(path.Base(strings.ReplaceAll(e.OriginalPath, "\\", "/")), ".txt", ".lua")
		if origStem == "" {
			origStem = strings.ToLower(stem)
		}
		outLogical := "ai/" + origStem + ".lua"
		if err := writeExportFile(opts.OutDir, outLogical, formatAIProfileLua(directives)); err != nil {
			return err
		}
		rep.record(outLogical)
	}
	return nil
}

func formatFactionDamageLua(doc *formats.Document) []byte {
	var b strings.Builder
	b.WriteString("return {\n")
	for _, sec := range doc.Root.Sections() {
		wName := trimTDFSpace(sec.OriginalName)
		if wName == "" {
			continue
		}
		fmt.Fprintf(&b, "\t%s = {\n", formatLuaKey(wName))
		var items []luaKV
		for _, item := range sec.ResolvedAssignments() {
			dmg := sec.IntValue(item.Key, 0)
			items = append(items, luaKV{
				key:     item.OriginalKey,
				valExpr: strconv.FormatInt(int64(dmg), 10),
			})
		}
		writeAlignedKVBlock(&b, "\t\t", "", items)
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func exportFactions(fs vfs.FSOps, opts exportOptions, rep *exportReport) error {
	factions, err := content.DiscoverFactions(fs)
	if err != nil || len(factions) == 0 {
		return err
	}
	sel := opts.Selectors
	for _, f := range factions {
		if !sel.matchFaction(f.ID) {
			continue
		}
		type fragSpec struct {
			luaName string
			tdfName string
			convert func(*formats.Document) []byte
		}
		frags := []fragSpec{
			{"sidedata.lua", "sidedata.tdf", formatSidedataLua},
			{"moveinfo.lua", "moveinfo.tdf", func(d *formats.Document) []byte { return formatMoveinfoLua(d, true) }},
			{"sound.lua", "sound.tdf", formatSoundLua},
			{"weapons.lua", "weapons.tdf", formatWeaponsFileLua},
			{"damage.lua", "damage.tdf", formatFactionDamageLua},
			{"download.lua", "download.tdf", func(d *formats.Document) []byte { return formatDownloadLua(d, true) }},
		}
		for _, fr := range frags {
			chosen, chosenInfo, isLua, found := resolveDualFile(fs, f.Dir+"/"+fr.luaName, f.Dir+"/"+fr.tdfName)
			if !found {
				continue
			}
			if isLua {
				if err := copyLuaWithDeps(fs, opts.OutDir, chosen, luadata.EvalOptions{Limits: luadata.DefaultLimits()}, rep); err != nil {
					return err
				}
				if isArchiveProvider(chosenInfo.Source) {
					rep.recordArchiveProvider(chosen, chosenInfo.Source.ProviderID())
				}
				continue
			}
			data, err := fs.ReadFileLimit(chosen, 2<<20)
			if err != nil {
				return fmt.Errorf("nanolathe: reading faction fragment %s: %w", chosen, err)
			}
			doc, err := formats.ParseTDF(data)
			if err != nil {
				return formats.WithTDFContext(fs, err, chosen)
			}
			outLogical := f.Dir + "/" + fr.luaName
			if err := writeExportFile(opts.OutDir, outLogical, fr.convert(doc)); err != nil {
				return err
			}
			rep.record(outLogical)
			if isArchiveProvider(chosenInfo.Source) {
				rep.recordArchiveProvider(outLogical, chosenInfo.Source.ProviderID())
			}
		}
	}
	return nil
}
