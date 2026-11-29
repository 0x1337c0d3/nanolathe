package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

// The saved modernAI block becomes the session's three layers, each checked
// against the brain's keys and spelled canonically; its difficulty keys are
// the three words and its player keys the lobby's 1-based slot numbers
// (docs/DESIGN_SESSIONS_AI_SAVE.md "Modern AI computer player",
// "Configuration").
func TestModernAISettingsBecomeTheSessionLayers(t *testing.T) {
	block := settings.ModernAI{
		All:        settings.AIParams{"style": "eco", "jitter": "0"},
		Difficulty: map[string]settings.AIParams{"hard": {"w_army": "120"}},
		Players:    map[string]settings.AIParams{"2": {"style": "tower"}, "10": {"micro": "0"}},
	}
	got, err := aiOverridesFromSettings(block, "settings.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var want session.AIOverrides
	want.All = "jitter=0,style=eco"
	want.Difficulty[2] = "w_army=120"
	want.Players[1] = "style=tower"
	want.Players[9] = "micro=0"
	if got != want {
		t.Fatalf("layers %+v, want %+v", got, want)
	}

	for _, tc := range []struct {
		block   settings.ModernAI
		logical string
	}{
		{settings.ModernAI{All: settings.AIParams{"w_amry": "1"}}, "modernAI.all"},
		{settings.ModernAI{Players: map[string]settings.AIParams{"2": {"style": "rush"}}}, "modernAI.players.2"},
		{settings.ModernAI{Difficulty: map[string]settings.AIParams{"brutal": {"style": "eco"}}}, "modernAI.difficulty.brutal"},
		{settings.ModernAI{Players: map[string]settings.AIParams{"0": {"style": "eco"}}}, "modernAI.players.0"},
		{settings.ModernAI{Players: map[string]settings.AIParams{"11": {"style": "eco"}}}, "modernAI.players.11"},
		{settings.ModernAI{Players: map[string]settings.AIParams{"02": {"style": "eco"}}}, "modernAI.players.02"},
	} {
		_, err := aiOverridesFromSettings(tc.block, "settings.json", nil)
		if err == nil || !strings.Contains(err.Error(), "logical path "+tc.logical+" in settings.json") || !strings.HasPrefix(err.Error(), "nanolathe: ") {
			t.Fatalf("%+v: error %v, want a diagnostic naming %s", tc.block, err, tc.logical)
		}
	}
}

// --ai sets every computer player's parameters and wins over the saved
// block; the window otherwise reads the block, a bad entry in it stops the
// start, and captures and displayless runs never read it.
func TestTheAIFlagWinsOverTheSavedBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv(settings.EnvPath, path)
	saved := settings.Defaults()
	saved.ModernAI.Players = map[string]settings.AIParams{"3": {"style": "greedy", "jitter": "0"}}
	if err := saved.SaveTo(path); err != nil {
		t.Fatal(err)
	}

	opts, err := parseFlags([]string{"--ai", "style=eco,w_army=90", "--ai", "style=units"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveStartupAIOverrides(opts, nil)
	var want session.AIOverrides
	want.Players[2] = "jitter=0,style=greedy"
	want.CLI = "style=units,w_army=90"
	if err != nil || got != want {
		t.Fatalf("flag layers %+v (%v), want %+v", got, err, want)
	}
	if merged, err := got.For(2, ai.DifficultyMedium); err != nil || merged != "jitter=0,style=units,w_army=90" {
		t.Fatalf("merged slot 3 %q (%v), want CLI to override style key-by-key while keeping jitter=0", merged, err)
	}
	for _, badSyntax := range []string{"bad", "=1", "a=1,a=2"} {
		if _, err := parseFlags([]string{"--ai", badSyntax}, io.Discard); err == nil {
			t.Fatalf("malformed --ai %q parsed unexpectedly", badSyntax)
		}
	}
	badOpts, err := parseFlags([]string{"--ai", "w_amry=90"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags syntactic check rejected w_amry=90: %v", err)
	}
	if _, err := resolveStartupAIOverrides(badOpts, nil); err == nil || !strings.Contains(err.Error(), "logical path --ai w_amry=90") {
		t.Fatalf("an unknown --ai key passed resolveStartupAIOverrides: %v", err)
	}

	got, err = resolveStartupAIOverrides(Options{}, nil)
	if err != nil || got.Players[2] != "jitter=0,style=greedy" || got.All != "" || got.CLI != "" {
		t.Fatalf("saved layers %+v (%v)", got, err)
	}
	if got, err := resolveStartupAIOverrides(Options{Headless: true}, nil); err != nil || !got.IsZero() {
		t.Fatalf("a displayless run read the saved block: %+v (%v)", got, err)
	}
	if got, err := resolveStartupAIOverrides(Options{Headless: true, AIArgs: opts.AIArgs}, nil); err != nil || got != (session.AIOverrides{CLI: "style=units,w_army=90"}) {
		t.Fatalf("displayless run with --ai %+v (%v)", got, err)
	}

	saved.ModernAI.Players["3"] = settings.AIParams{"style": "rush"}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := saved.SaveTo(path); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveStartupAIOverrides(Options{}, nil); err == nil {
		t.Fatal("an unknown style in the saved block did not stop the start")
	}
	// Replay playback/verification and walk previews skip stored.ModernAI.
	for _, skip := range []Options{{VerifyReplay: "r.nlr"}, {Replay: "r.nlr"}, {WalkPreview: "armpw"}} {
		if got, err := resolveStartupAIOverrides(skip, nil); err != nil || !got.IsZero() {
			t.Fatalf("mode %+v read saved modernAI: %+v (%v)", skip, got, err)
		}
	}
}

func TestCatalogAwareAIFlagAndSettingsValidation(t *testing.T) {
	custom := content.DefaultModernAIConfig()
	for i := range custom.Utility.Params {
		if custom.Utility.Params[i].Name == "w_army" {
			custom.Utility.Params[i].Max = 600
		}
	}
	rush := custom.Utility.Styles[0]
	rush.Name = "rush"
	rush.Weight = 10
	custom.Utility.Styles = append(custom.Utility.Styles, rush)

	opts, err := parseFlags([]string{"--ai", "w_army=500,style=rush"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags rejected mod-defined args before content mount: %v", err)
	}
	if _, err := resolveStartupAIOverrides(opts, nil); err == nil {
		t.Fatal("stock defaults unexpectedly accepted w_army=500,style=rush")
	}
	got, err := resolveStartupAIOverrides(opts, custom)
	if err != nil || got.CLI != "style=rush,w_army=500" {
		t.Fatalf("custom catalog rejected valid mod overrides: %+v (%v)", got, err)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv(settings.EnvPath, path)
	saved := settings.Defaults()
	saved.ModernAI = settings.ModernAI{All: settings.AIParams{"w_army": "500", "style": "rush"}}
	if err := saved.SaveTo(path); err != nil {
		t.Fatal(err)
	}
	got, err = resolveStartupAIOverrides(Options{}, custom)
	if err != nil || got.All != "style=rush,w_army=500" {
		t.Fatalf("custom catalog rejected valid settings.json modernAI: %+v (%v)", got, err)
	}
	// Switching back to stock (e.g., mod switch in shellHost.reload) rejects
	// the mod-only settings key with a clean diagnostic.
	if _, err := resolveAIOverrides(Options{}, saved.ModernAI, path, nil); err == nil || !strings.Contains(err.Error(), "logical path modernAI.all") {
		t.Fatalf("stock catalog accepted mod-only settings: %v", err)
	}
}

// No screen edits the block, so the shell writes back exactly what it
// read.
func TestTheModernAIBlockRidesThroughTheShell(t *testing.T) {
	maps := []string{"Painted Desert"}
	src := &gameShell{maps: maps}
	src.setup = newSkirmishMenuConfig(maps[0])
	blob := src.captureSettings()
	blob.ModernAI = settings.ModernAI{All: settings.AIParams{"style": "eco"}, Players: map[string]settings.AIParams{"2": {"jitter": "0"}}}
	dst := &gameShell{maps: maps}
	dst.setup = newSkirmishMenuConfig(maps[0])
	dst.applySettings(blob)
	if got := dst.captureSettings().ModernAI; !reflect.DeepEqual(got, blob.ModernAI) {
		t.Fatalf("captured %+v, want %+v", got, blob.ModernAI)
	}
}

// A save whose record names a parameter this build's brain does not read is
// refused, as an unknown mutator is, rather than loaded with the defaults.
func TestASaveWithUnknownAIParametersIsRefused(t *testing.T) {
	good := &session.AIControllers{Seed: 3, Overrides: []session.AIPlayerOverrides{{Player: 1, Params: "jitter=0,style=eco"}}}
	if err := validateRecordedAIOverrides(good); err != nil {
		t.Fatal(err)
	}
	if err := validateRecordedAIOverrides(nil); err != nil {
		t.Fatal(err)
	}
	bad := &session.AIControllers{Seed: 3, Overrides: []session.AIPlayerOverrides{{Player: 1, Params: "w_retired=1"}}}
	err := validateRecordedAIOverrides(bad)
	var refusal *saveLoadRefusal
	if !errors.As(err, &refusal) || !strings.Contains(refusal.message, "player 2") {
		t.Fatalf("refusal %v", err)
	}
}
