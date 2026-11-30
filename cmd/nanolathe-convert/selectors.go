package main

import (
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/content"
)

const validSelectorList = "modern-ai, gamedata/modern_ai, units, units/<id>, weapons, weapons/<group>, features, features/<subpath>, gamedata, gamedata/<name> (sidedata, moveinfo, sound, allsound, los, meteor, translate, help, survival_roster, modern_ai), download, download/<name>, guis, guis/<name>, camps, camps/<name>, camps/useonly, camps/useonly/<name>, maps, maps/<name>, ai, ai/<name>, scripts, scripts/headers, scripts/<unit>, factions, factions/<id>, assets, assets/<dir>, mod-manifest"

type selectorSet struct {
	raw            string
	selective      bool
	modernAI       bool
	modManif       bool
	allUnits       bool
	unitIDs        map[string]bool
	allWeapons     bool
	weaponGrps     map[string]bool
	allFeats       bool
	featPaths      map[string]bool
	sidedata       bool
	moveinfo       bool
	sound          bool
	allsound       bool
	los            bool
	meteor         bool
	translate      bool
	help           bool
	survivalRoster bool
	allDown        bool
	downNames      map[string]bool
	allGUIs        bool
	guiNames       map[string]bool
	allCamps       bool
	campNames      map[string]bool
	allUseOnly     bool
	useOnlyNames   map[string]bool
	allMaps        bool
	mapNames       map[string]bool
	allAI          bool
	aiNames        map[string]bool
	allScripts     bool
	headers        bool
	scriptIDs      map[string]bool
	allFact        bool
	factionIDs     map[string]bool
	allAssets      bool
	assetDirs      map[string]bool
	matched        map[string]bool
}

func parseSelectors(raw string) (*selectorSet, error) {
	s := &selectorSet{
		raw:          raw,
		unitIDs:      make(map[string]bool),
		weaponGrps:   make(map[string]bool),
		featPaths:    make(map[string]bool),
		downNames:    make(map[string]bool),
		guiNames:     make(map[string]bool),
		campNames:    make(map[string]bool),
		useOnlyNames: make(map[string]bool),
		mapNames:     make(map[string]bool),
		aiNames:      make(map[string]bool),
		scriptIDs:    make(map[string]bool),
		factionIDs:   make(map[string]bool),
		assetDirs:    make(map[string]bool),
		matched:      make(map[string]bool),
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return s, nil
	}
	s.selective = true
	for _, part := range strings.Split(trimmed, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		norm := strings.ToLower(strings.ReplaceAll(tok, "\\", "/"))
		norm = strings.Trim(norm, "/")
		switch {
		case norm == "modern-ai" || norm == "gamedata/modern_ai" || norm == "gamedata/modern_ai.lua":
			s.modernAI = true
		case norm == "mod-manifest" || norm == "nanolathe-mod.json":
			s.modManif = true
		case norm == "units":
			s.allUnits = true
		case strings.HasPrefix(norm, "units/"):
			stem := stripExt(strings.TrimPrefix(norm, "units/"), ".fbi", ".lua")
			if stem == "" {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected units/<id>; valid selectors: %s", tok, validSelectorList)
			}
			s.unitIDs[content.CanonicalKey(stem)] = true
		case norm == "weapons":
			s.allWeapons = true
		case strings.HasPrefix(norm, "weapons/"):
			stem := stripExt(strings.TrimPrefix(norm, "weapons/"), ".tdf", ".lua")
			if stem == "" {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected weapons/<group>; valid selectors: %s", tok, validSelectorList)
			}
			s.weaponGrps[content.CanonicalKey(stem)] = true
		case norm == "features":
			s.allFeats = true
		case strings.HasPrefix(norm, "features/"):
			sub := stripExt(strings.TrimPrefix(norm, "features/"), ".tdf", ".lua")
			sub = strings.Trim(sub, "/")
			if sub == "" {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected features/<subpath>; valid selectors: %s", tok, validSelectorList)
			}
			s.featPaths[sub] = true
		case norm == "gamedata":
			s.sidedata = true
			s.moveinfo = true
			s.sound = true
			s.allsound = true
			s.los = true
			s.meteor = true
			s.translate = true
			s.help = true
			s.survivalRoster = true
		case strings.HasPrefix(norm, "gamedata/"):
			name := stripExt(strings.TrimPrefix(norm, "gamedata/"), ".tdf", ".lua")
			switch name {
			case "sidedata":
				s.sidedata = true
			case "moveinfo":
				s.moveinfo = true
			case "sound":
				s.sound = true
			case "allsound":
				s.allsound = true
			case "los":
				s.los = true
			case "meteor":
				s.meteor = true
			case "translate":
				s.translate = true
			case "help":
				s.help = true
			case "survival_roster":
				s.survivalRoster = true
			case "modern_ai":
				s.modernAI = true
			default:
				return nil, fmt.Errorf("nanolathe: unknown selector %q; valid selectors: %s", tok, validSelectorList)
			}
		case norm == "download":
			s.allDown = true
		case strings.HasPrefix(norm, "download/"):
			stem := stripExt(strings.TrimPrefix(norm, "download/"), ".tdf", ".lua")
			if stem == "" {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected download/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.downNames[content.CanonicalKey(stem)] = true
		case norm == "guis":
			s.allGUIs = true
		case strings.HasPrefix(norm, "guis/"):
			stem := stripExt(strings.TrimPrefix(norm, "guis/"), ".gui", ".lua")
			if stem == "" || strings.Contains(stem, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected guis/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.guiNames[content.CanonicalKey(stem)] = true
		case norm == "camps":
			s.allCamps = true
			s.allUseOnly = true
		case norm == "camps/useonly":
			s.allUseOnly = true
		case strings.HasPrefix(norm, "camps/useonly/"):
			stem := stripExt(strings.TrimPrefix(norm, "camps/useonly/"), ".tdf", ".lua")
			if stem == "" || strings.Contains(stem, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected camps/useonly/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.useOnlyNames[content.CanonicalKey(stem)] = true
		case strings.HasPrefix(norm, "camps/"):
			stem := stripExt(strings.TrimPrefix(norm, "camps/"), ".tdf", ".lua")
			if stem == "" || strings.Contains(stem, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected camps/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.campNames[content.CanonicalKey(stem)] = true
		case norm == "maps":
			s.allMaps = true
		case strings.HasPrefix(norm, "maps/"):
			stem := stripExt(strings.TrimPrefix(norm, "maps/"), ".ota", ".lua")
			if stem == "" || strings.Contains(stem, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected maps/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.mapNames[content.CanonicalKey(stem)] = true
		case norm == "ai":
			s.allAI = true
		case strings.HasPrefix(norm, "ai/"):
			stem := stripExt(strings.TrimPrefix(norm, "ai/"), ".txt", ".lua")
			if stem == "" {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected ai/<name>; valid selectors: %s", tok, validSelectorList)
			}
			s.aiNames[content.CanonicalKey(stem)] = true
		case norm == "scripts":
			s.allScripts = true
			s.headers = true
		case norm == "scripts/headers":
			s.headers = true
		case strings.HasPrefix(norm, "scripts/"):
			stem := stripExt(strings.TrimPrefix(norm, "scripts/"), ".cob", ".bos")
			if stem == "" || strings.Contains(stem, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected scripts/<unit>; valid selectors: %s", tok, validSelectorList)
			}
			s.scriptIDs[content.CanonicalKey(stem)] = true
		case norm == "factions":
			s.allFact = true
		case strings.HasPrefix(norm, "factions/"):
			id := strings.Trim(strings.TrimPrefix(norm, "factions/"), "/")
			if id == "" || strings.Contains(id, "/") {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected factions/<id>; valid selectors: %s", tok, validSelectorList)
			}
			s.factionIDs[content.CanonicalKey(id)] = true
		case norm == "assets":
			s.allAssets = true
		case strings.HasPrefix(norm, "assets/"):
			dir := strings.Trim(strings.TrimPrefix(norm, "assets/"), "/")
			if dir == "" || strings.Contains(dir, "/") || !isKnownAssetDir(dir) {
				return nil, fmt.Errorf("nanolathe: invalid selector %q: expected assets/<dir>; valid selectors: %s", tok, validSelectorList)
			}
			s.assetDirs[dir] = true
		default:
			return nil, fmt.Errorf("nanolathe: unknown selector %q; valid selectors: %s", tok, validSelectorList)
		}
	}
	if !s.modernAI && !s.modManif && !s.allUnits && len(s.unitIDs) == 0 &&
		!s.allWeapons && len(s.weaponGrps) == 0 && !s.allFeats && len(s.featPaths) == 0 &&
		!s.sidedata && !s.moveinfo && !s.sound && !s.allsound &&
		!s.los && !s.meteor && !s.translate && !s.help && !s.survivalRoster &&
		!s.allDown && len(s.downNames) == 0 && !s.allGUIs && len(s.guiNames) == 0 &&
		!s.allCamps && len(s.campNames) == 0 && !s.allUseOnly && len(s.useOnlyNames) == 0 &&
		!s.allMaps && len(s.mapNames) == 0 &&
		!s.allAI && len(s.aiNames) == 0 &&
		!s.allScripts && !s.headers && len(s.scriptIDs) == 0 && !s.allFact && len(s.factionIDs) == 0 &&
		!s.allAssets && len(s.assetDirs) == 0 {
		return nil, fmt.Errorf("nanolathe: --only must name at least one selector; valid selectors: %s", validSelectorList)
	}
	return s, nil
}

func stripExt(s string, exts ...string) string {
	lower := strings.ToLower(s)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return s[:len(s)-len(ext)]
		}
	}
	return s
}

func (s *selectorSet) isFull() bool { return !s.selective }

func (s *selectorSet) wantsModernAI() bool       { return s.isFull() || s.modernAI }
func (s *selectorSet) wantsSidedata() bool       { return s.isFull() || s.sidedata }
func (s *selectorSet) wantsMoveinfo() bool       { return s.isFull() || s.moveinfo }
func (s *selectorSet) wantsSound() bool          { return s.isFull() || s.sound }
func (s *selectorSet) wantsAllSound() bool       { return s.isFull() || s.allsound }
func (s *selectorSet) wantsLOS() bool            { return s.isFull() || s.los }
func (s *selectorSet) wantsMeteor() bool         { return s.isFull() || s.meteor }
func (s *selectorSet) wantsTranslate() bool      { return s.isFull() || s.translate }
func (s *selectorSet) wantsHelp() bool           { return s.isFull() || s.help }
func (s *selectorSet) wantsSurvivalRoster() bool { return s.isFull() || s.survivalRoster }
func (s *selectorSet) wantsHeaders() bool        { return s.isFull() || s.headers }
func (s *selectorSet) wantsAnyUnits() bool       { return s.isFull() || s.allUnits || len(s.unitIDs) > 0 }
func (s *selectorSet) wantsAnyWeapons() bool {
	return s.isFull() || s.allWeapons || len(s.weaponGrps) > 0
}
func (s *selectorSet) wantsAnyFeatures() bool {
	return s.isFull() || s.allFeats || len(s.featPaths) > 0
}
func (s *selectorSet) wantsAnyDownloads() bool {
	return s.isFull() || s.allDown || len(s.downNames) > 0
}
func (s *selectorSet) wantsAnyGUIs() bool {
	return s.isFull() || s.allGUIs || len(s.guiNames) > 0
}
func (s *selectorSet) wantsAnyCamps() bool {
	return s.isFull() || s.allCamps || len(s.campNames) > 0
}
func (s *selectorSet) wantsAnyUseOnly() bool {
	return s.isFull() || s.allUseOnly || len(s.useOnlyNames) > 0
}
func (s *selectorSet) wantsAnyMaps() bool {
	return s.isFull() || s.allMaps || len(s.mapNames) > 0
}
func (s *selectorSet) wantsAnyAI() bool { return s.isFull() || s.allAI || len(s.aiNames) > 0 }
func (s *selectorSet) wantsAnyScripts() bool {
	return s.isFull() || s.allScripts || len(s.scriptIDs) > 0
}
func (s *selectorSet) wantsAnyFactions() bool {
	return s.isFull() || s.allFact || len(s.factionIDs) > 0
}
func (s *selectorSet) wantsAnyAssets(includeAssets bool) bool {
	return includeAssets || s.allAssets || len(s.assetDirs) > 0
}
func (s *selectorSet) wantsAssetDir(topDir string, includeAssets bool) bool {
	if (s.isFull() && includeAssets) || s.allAssets || (includeAssets && len(s.assetDirs) == 0) {
		return true
	}
	return s.assetDirs[strings.ToLower(topDir)]
}
func (s *selectorSet) matchAssetDir(topDir string, includeAssets bool) bool {
	k := strings.ToLower(topDir)
	if (s.isFull() && includeAssets) || s.allAssets || (includeAssets && len(s.assetDirs) == 0) {
		if s.assetDirs[k] {
			s.matched["assets/"+k] = true
		}
		return true
	}
	if s.assetDirs[k] {
		s.matched["assets/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchUnit(stem, unitName string) bool {
	if s.isFull() || s.allUnits {
		return true
	}
	k1 := content.CanonicalKey(stem)
	k2 := content.CanonicalKey(unitName)
	hit := false
	if s.unitIDs[k1] {
		s.matched["units/"+k1] = true
		hit = true
	}
	if k2 != "" && s.unitIDs[k2] {
		s.matched["units/"+k2] = true
		hit = true
	}
	return hit
}

func (s *selectorSet) matchWeaponGroup(stem string) bool {
	if s.isFull() || s.allWeapons {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.weaponGrps[k] {
		s.matched["weapons/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchFeatureRel(relStem string) bool {
	if s.isFull() || s.allFeats {
		return true
	}
	norm := strings.ToLower(strings.Trim(relStem, "/"))
	for pat := range s.featPaths {
		if norm == pat || strings.HasPrefix(norm, pat+"/") {
			s.matched["features/"+pat] = true
			return true
		}
	}
	return false
}

func (s *selectorSet) matchDownload(stem string) bool {
	if s.isFull() || s.allDown {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.downNames[k] {
		s.matched["download/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchGUI(stem string) bool {
	if s.isFull() || s.allGUIs {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.guiNames[k] {
		s.matched["guis/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchCampaign(stem string) bool {
	if s.isFull() || s.allCamps {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.campNames[k] {
		s.matched["camps/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchUseOnly(stem string) bool {
	if s.isFull() || s.allUseOnly {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.useOnlyNames[k] {
		s.matched["camps/useonly/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchMap(stem string) bool {
	if s.isFull() || s.allMaps {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.mapNames[k] {
		s.matched["maps/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchAI(stem string) bool {
	if s.isFull() || s.allAI {
		return true
	}
	k := content.CanonicalKey(stem)
	if s.aiNames[k] {
		s.matched["ai/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchScript(unitKey string) bool {
	if s.isFull() || s.allScripts {
		return true
	}
	k := content.CanonicalKey(unitKey)
	if s.scriptIDs[k] {
		s.matched["scripts/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) matchFaction(id string) bool {
	if s.isFull() || s.allFact {
		return true
	}
	k := content.CanonicalKey(id)
	if s.factionIDs[k] {
		s.matched["factions/"+k] = true
		return true
	}
	return false
}

func (s *selectorSet) verifyMatched(providers []string) error {
	if !s.selective {
		return nil
	}
	check := func(prefix string, keys map[string]bool, expected string) error {
		for k := range keys {
			if !s.matched[prefix+k] {
				return fmt.Errorf("nanolathe: selective export target not found: logical path %s%s, providers searched [%s], expected %s",
					prefix, k, strings.Join(providers, ", "), expected)
			}
		}
		return nil
	}
	if err := check("units/", s.unitIDs, "matching unit definition"); err != nil {
		return err
	}
	if err := check("weapons/", s.weaponGrps, "matching weapon group file"); err != nil {
		return err
	}
	if err := check("features/", s.featPaths, "matching feature file or directory"); err != nil {
		return err
	}
	if err := check("download/", s.downNames, "matching download menu file"); err != nil {
		return err
	}
	if err := check("guis/", s.guiNames, "matching GUI panel file"); err != nil {
		return err
	}
	if err := check("camps/", s.campNames, "matching campaign file"); err != nil {
		return err
	}
	if err := check("camps/useonly/", s.useOnlyNames, "matching campaign UseOnlyUnits file"); err != nil {
		return err
	}
	if err := check("maps/", s.mapNames, "matching map metadata file"); err != nil {
		return err
	}
	if err := check("ai/", s.aiNames, "matching AI profile"); err != nil {
		return err
	}
	if err := check("scripts/", s.scriptIDs, "matching unit script"); err != nil {
		return err
	}
	if err := check("factions/", s.factionIDs, "matching faction directory"); err != nil {
		return err
	}
	if err := check("assets/", s.assetDirs, "matching asset directory"); err != nil {
		return err
	}
	return nil
}
