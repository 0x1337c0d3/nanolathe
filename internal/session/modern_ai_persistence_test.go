package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestAIOverridesLayerPrecedenceIncludesCLI(t *testing.T) {
	o := AIOverrides{
		All:        "style=eco,w_army=80,jitter=0",
		Difficulty: [3]string{2: "w_army=110,micro=0"},
		Players:    [SkirmishMaxPlayers]string{1: "micro=1,w_econ=90"},
		CLI:        "w_army=140",
	}
	got, err := o.For(1, ai.DifficultyHard)
	if err != nil {
		t.Fatal(err)
	}
	want := "jitter=0,micro=1,style=eco,w_army=140,w_econ=90"
	if got != want {
		t.Fatalf("For(1, Hard) = %q, want %q", got, want)
	}
}

func TestAIControllersSidecarOmitsStockAndPersistsCustomModernAI(t *testing.T) {
	stock := &Session{Catalog: &content.Catalog{ModernAI: content.DefaultModernAIConfig()}}
	stock.AI[1] = &ai.Manager{Player: 1, BattleSeed: 42}
	recStock := RecordAIControllers(stock)
	if recStock.ModernAI != nil {
		t.Fatalf("stock battle recorded ModernAI sidecar: %+v", recStock.ModernAI)
	}
	rawStock, err := json.Marshal(recStock)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawStock), "modernAI") {
		t.Fatalf("stock sidecar JSON unexpectedly contains modernAI: %s", rawStock)
	}

	custom := content.DefaultModernAIConfig()
	custom.Personas.Medium.Skill = 79
	src := &Session{Catalog: &content.Catalog{ModernAI: custom}}
	src.AI[1] = &ai.Manager{Player: 1, BattleSeed: 99}
	rec := RecordAIControllers(src)
	if rec.ModernAI == nil || rec.ModernAI.IsStockDefault() {
		t.Fatal("custom ModernAI missing from RecordAIControllers")
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	back, err := SidecarAIControllers(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back.ModernAI == nil || !back.ModernAI.Equal(custom) {
		t.Fatalf("round-tripped ModernAI mismatch: got %+v", back.ModernAI)
	}
}

func TestSidecarAIControllersRejectsInvalidModernAI(t *testing.T) {
	badPayloads := []struct {
		name string
		cfg  func(*content.ModernAIConfig)
	}{
		{"schema_version_99", func(c *content.ModernAIConfig) { c.SchemaVersion = 99 }},
		{"empty_styles", func(c *content.ModernAIConfig) { c.Utility.Styles = nil }},
		{"trait_max_0", func(c *content.ModernAIConfig) { c.Utility.Personalities.TraitMax = 0 }},
		{"params_truncated", func(c *content.ModernAIConfig) { c.Utility.Params = c.Utility.Params[:5] }},
		{"missing_default_style", func(c *content.ModernAIConfig) { c.Utility.VarietyDefaults.Style = "nonexistent" }},
		{"repulse_ticks_0", func(c *content.ModernAIConfig) { c.Tactics.Squad.RepulseTicks = 0 }},
	}
	for _, tc := range badPayloads {
		t.Run(tc.name, func(t *testing.T) {
			cfg := content.DefaultModernAIConfig()
			tc.cfg(cfg)
			raw, err := json.Marshal(AIControllers{Seed: 7, ModernAI: cfg})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := SidecarAIControllers(raw); err == nil {
				t.Fatalf("SidecarAIControllers accepted corrupt %s", tc.name)
			}
		})
	}
}

func TestMatchConfigModernAIExtension21RoundTripsAndOmitsStock(t *testing.T) {
	reqStock := validMatchRequest(t)
	reqStock.ModernAI = content.DefaultModernAIConfig()
	cfgStock, err := ResolveMatchConfig(reqStock)
	if err != nil {
		t.Fatal(err)
	}
	if cfgStock.Request().ModernAI != nil {
		t.Fatal("stock ModernAI was not normalized to nil")
	}
	reqStockV1 := validMatchRequest(t)
	if _, err := resolveMatchConfig(reqStockV1, 1); err != nil {
		t.Fatalf("stock version 1 rejected: %v", err)
	}

	custom := content.DefaultModernAIConfig()
	custom.Personas.Hard.APM = 210
	for i := range custom.Utility.Params {
		if custom.Utility.Params[i].Name == "w_army" {
			custom.Utility.Params[i].Max = 600
		}
	}
	reqCustom := validMatchRequest(t)
	reqCustom.ModernAI = custom
	reqCustom.Seats[2].AIParams = []AIParam{{Key: "w_army", Value: "500"}}
	if _, err := resolveMatchConfig(reqCustom, 1); err == nil {
		t.Fatal("version 1 accepted non-stock ModernAI")
	}
	cfgCustom, err := ResolveMatchConfig(reqCustom)
	if err != nil {
		t.Fatalf("custom ModernAI with widened w_army rejected: %v", err)
	}
	encoded, err := EncodeMatchConfig(cfgCustom)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeMatchConfig(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded.Request().ModernAI; got == nil || !got.Equal(custom) {
		t.Fatalf("decoded ModernAI = %+v, want equal to custom", got)
	}
	_, opts := matchSkirmishSetup(&reqCustom)
	if !opts.ModernAIOverridden || !opts.ModernAI.Equal(custom) {
		t.Fatalf("matchSkirmishSetup options = %+v, want ModernAIOverridden=true and custom ModernAI", opts)
	}

	// Stock payload in extension 21 is rejected as redundant.
	reqBadExt := validMatchRequest(t)
	reqBadExt.Extensions = []MatchConfigExtension{{
		ID:       matchModernAIExtension,
		Required: true,
		Data:     content.EncodeModernAI(content.DefaultModernAIConfig()),
	}}
	if _, err := ResolveMatchConfig(reqBadExt); err == nil {
		t.Fatal("extension 21 carrying stock default was accepted")
	}
	// Mismatched typed ModernAI vs extension 21 is rejected.
	reqMismatch := validMatchRequest(t)
	reqMismatch.ModernAI = custom
	other := content.DefaultModernAIConfig()
	other.Personas.Easy.Skill = 33
	reqMismatch.Extensions = []MatchConfigExtension{{
		ID:       matchModernAIExtension,
		Required: true,
		Data:     content.EncodeModernAI(other),
	}}
	if _, err := ResolveMatchConfig(reqMismatch); err == nil {
		t.Fatal("mismatched typed ModernAI and extension 21 was accepted")
	}
}
