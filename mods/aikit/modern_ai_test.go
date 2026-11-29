package aikit

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestCatalogModernAIDrivesHostPersonaAndSurvivalDefaults(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Personas.Hard.APM = 240
	cfg.Tactics.Defaults.HarassUnits = 11
	for i := range cfg.Survival.Defaults {
		if cfg.Survival.Defaults[i].Key == "tech_time" {
			cfg.Survival.Defaults[i].Value = "14"
		}
	}
	m := &ai.Manager{
		Player:  1,
		Profile: &ai.Profile{Plan: ai.DifficultyHard},
		Catalog: &content.Catalog{ModernAI: cfg},
		Survival: &ai.SurvivalInfo{
			CentreX:  2048,
			CentreZ:  2048,
			Team:     []uint8{0, 1},
			Computer: []bool{false, true},
			Starts:   [][2]int32{{2048, 2048}, {2048, 2348}},
		},
	}
	if p := personaFor(m); p.APM != 240 || !p.Async {
		t.Fatalf("personaFor = %+v, want APM=240 Async=true from Catalog.ModernAI", p)
	}
	if defs := survivalDefaultsMap(catalogModernAI(m)); defs["tech_time"] != "14" {
		t.Fatalf("survivalDefaults tech_time = %q, want 14", defs["tech_time"])
	}
	ut, err := NewUtilTacWithConfig(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ut.Army.P.HarassUnits != 11 {
		t.Fatalf("NewUtilTacWithConfig HarassUnits = %d, want 11 from Catalog.ModernAI", ut.Army.P.HarassUnits)
	}

	// Corrupt cfg missing default style/archetypes must never panic or return nil Brain.
	broken := content.DefaultModernAIConfig()
	broken.Utility.VarietyDefaults.Style = "missing_style"
	broken.Utility.Personalities.Archetypes = nil
	if br := controllerBrainWithConfig(broken, ""); br == nil {
		t.Fatal("controllerBrainWithConfig returned nil on broken config")
	}
	if br := survivalBrainWithConfig(broken, m.Survival, 1, nil); br == nil {
		t.Fatal("survivalBrainWithConfig returned nil on broken config")
	}
}
