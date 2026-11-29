package aikit

import (
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestPersonaForDifficultyReadsModernAIConfig(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Personas.Easy.Skill = 22
	cfg.Personas.Easy.ThinkEvery = 45
	cfg.Personas.Medium.Ambition = 95
	cfg.Personas.Hard.APM = 180
	cfg.Personas.Max.Burst = 40

	if p, ok := PersonaForDifficulty(cfg, "easy"); !ok || p.Skill != 22 || p.ThinkEvery != 45 {
		t.Fatalf("easy persona = %+v (ok=%v), want Skill=22 ThinkEvery=45", p, ok)
	}
	if p, ok := PersonaForDifficulty(cfg, "medium"); !ok || p.Ambition != 95 {
		t.Fatalf("medium persona = %+v (ok=%v), want Ambition=95", p, ok)
	}
	if p, ok := PersonaForDifficulty(cfg, "hard"); !ok || p.APM != 180 {
		t.Fatalf("hard persona = %+v (ok=%v), want APM=180", p, ok)
	}
	if p, ok := PersonaForDifficulty(cfg, "max"); !ok || p.Burst != 40 {
		t.Fatalf("max persona = %+v (ok=%v), want Burst=40", p, ok)
	}
	if p, ok := PersonaForDifficulty(cfg, "unknown"); ok || p != (Persona{}) {
		t.Fatalf("unknown persona = %+v (ok=%v), want zero ok=false", p, ok)
	}
}

func TestBuildTableAppliesModernAIUnitOverrides(t *testing.T) {
	mk := func(name string, f func(*content.UnitDef)) *content.UnitDef {
		d := &content.UnitDef{DefinitionHeader: content.DefinitionHeader{CanonicalKey: name}, UnitName: strings.ToUpper(name), MaxDamage: 1000, LimitEnabled: true, Limit: -1}
		f(d)
		return d
	}
	wep := &content.WeaponDef{ID: 1, ReloadTime: 30, DamageDefault: 100, Range: 300}
	defs := map[string]*content.UnitDef{
		"con":     mk("con", func(d *content.UnitDef) { d.CanMove, d.BMCode, d.Builder = true, 1, true }),
		"banned":  mk("banned", func(d *content.UnitDef) { d.EnergyMake = 200 }),
		"boosted": mk("boosted", func(d *content.UnitDef) { d.CanMove, d.BMCode = true, 1; d.Weapon1Def = wep }),
		"morphed": mk("morphed", func(d *content.UnitDef) { d.RadarDistance = 500 }),
	}
	cfg := content.DefaultModernAIConfig()
	cfg.UnitOverrides = []content.ModernAIUnitOverride{
		{Key: "banned", Ban: true, WeightPermille: 1000, DPSPermille: 1000},
		{Key: "boosted", WeightPermille: 2500, DPSPermille: 1500},
		{Key: "morphed", HasRoleMask: true, RoleMask: uint32(RoleEnergy), AddRoleMask: uint32(RoleStorage), RemoveRoleMask: uint32(RoleRadar), WeightPermille: 1000, DPSPermille: 1000},
	}
	cat := &content.Catalog{
		Units:      defs,
		Weapons:    map[string]*content.WeaponDef{"las": wep},
		BuildMenus: map[string]*content.BuildMenuPage{"con": {Buttons: []string{"banned", "boosted", "morphed"}}},
		ModernAI:   cfg,
	}
	tab := BuildTable(cat, nil)
	con := tab.Lookup("con")
	banned := tab.Lookup("banned")
	if !banned.banned || con.Buildable(banned) || (&Kit{Table: tab}).Allowance(banned) != 0 {
		t.Fatalf("banned unit override not enforced: banned=%v buildable=%v allowance=%d", banned.banned, con.Buildable(banned), (&Kit{Table: tab}).Allowance(banned))
	}
	boosted := tab.Lookup("boosted")
	if boosted.WeightScale() != 2500 || boosted.DPS != 150 {
		t.Fatalf("boosted WeightScale=%d DPS=%d, want WeightScale=2500 DPS=150", boosted.WeightScale(), boosted.DPS)
	}
	morphed := tab.Lookup("morphed")
	if !morphed.Role.Has(RoleEnergy) || !morphed.Role.Has(RoleStorage) || morphed.Role.Has(RoleRadar) {
		t.Fatalf("morphed role=%v, want RoleEnergy|RoleStorage without RoleRadar", morphed.Role)
	}
}
