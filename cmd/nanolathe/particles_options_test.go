package main

import (
	"bytes"
	"slices"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

func TestParticlesCLIOverrideAndSettingsCard(t *testing.T) {
	// 1. --particles CLI flag parses classic and modern and rejects invalid values.
	optsClassic, err := parseFlags([]string{"--particles", "classic"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags(--particles classic): %v", err)
	}
	if !optsClassic.ParticlesSet || optsClassic.Particles != "classic" {
		t.Fatalf("unexpected classic opts: set=%v val=%q", optsClassic.ParticlesSet, optsClassic.Particles)
	}
	presClassic := startupPresentation(optsClassic, settings.DefaultPresentation())
	if presClassic.ExplosionParticles != 0 || presClassic.SmokeParticles != 0 || presClassic.NanoParticles != 0 {
		t.Fatalf("startupPresentation classic particles = %+v", presClassic)
	}

	optsModern, err := parseFlags([]string{"--particles", "modern"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags(--particles modern): %v", err)
	}
	savedOff := settings.DefaultPresentation()
	savedOff.ExplosionParticles, savedOff.SmokeParticles, savedOff.NanoParticles = 0, 0, 0
	presModern := startupPresentation(optsModern, savedOff)
	if presModern.ExplosionParticles != 1 || presModern.SmokeParticles != 1 || presModern.NanoParticles != 1 {
		t.Fatalf("startupPresentation modern particles = %+v", presModern)
	}

	if _, err := parseFlags([]string{"--particles", "pixelated"}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected error for invalid --particles value")
	}

	// 2. Graphics preset scope includes all five particle keys and excludes them from Controls.
	graphics, controls := nlGraphicsPaths(), nlControlsPaths()
	for _, key := range []string{"explosionParticles", "smokeParticles", "nanoParticles", "nanoColorMode", "particleDensity"} {
		path := "presentation." + key
		if !slices.Contains(graphics, path) || slices.Contains(controls, path) {
			t.Fatalf("%s misclassified across preset scopes", path)
		}
	}

	// 3. Settings -> Effects -> Particles card wires scenes, draft round-trip, and Split/Compare.
	s := newNLScreen(func() *gameShell { return nil })
	var card *nlCard
	for i := range s.effectCards() {
		c := s.effectCards()[i]
		if c.key == "particles" {
			card = &c
			break
		}
	}
	if card == nil {
		t.Fatal("missing Particles card on Settings -> Effects")
	}
	if len(card.parts) != 5 {
		t.Fatalf("Particles card part count = %d, want 5", len(card.parts))
	}

	d := s.draftOf(settings.Defaults())
	// Selecting part 0 (Explosions) previews "blast" and supports Compare -> Classic (0).
	s.partSel["particles"] = 0
	if got := card.scene(&d, card.get(&d)); got != "blast" {
		t.Fatalf("Explosions preview scene = %q, want blast", got)
	}
	alt, ok := card.compare(&d, card.get(&d))
	if !ok {
		t.Fatal("expected Explosions Modern to support Compare against Classic")
	}
	var rCompare nlRender
	card.render(&d, alt, &rCompare)
	if rCompare.effects.ExplosionParticles || !rCompare.effects.SmokeParticles || !rCompare.effects.NanoParticles {
		t.Fatalf("Explosions Compare render = %+v, want only ExplosionParticles=false", rCompare.effects)
	}

	// Selecting part 2 (Nanolathe) switches preview scene to "construct".
	s.partSel["particles"] = 2
	if got := card.scene(&d, card.get(&d)); got != "construct" {
		t.Fatalf("Nanolathe preview scene = %q, want construct", got)
	}

	// Selecting Team nano colour (2) and 150% density (2) round-trips through presentationEffects / storeEffects.
	card.parts[3].set(&d, 2)
	card.parts[4].set(&d, 2)
	eff := presentationEffects(d.pres)
	if eff.NanoColorMode != drawlist.NanoColorTeam || eff.ParticleDensity != 150 {
		t.Fatalf("presentationEffects = %+v, want NanoColorTeam and 150%%", eff)
	}
	back := settings.DefaultPresentation()
	storeEffects(&back, eff)
	if back.NanoColorMode != settings.NanoColorTeam || back.ParticleDensity != 150 {
		t.Fatalf("storeEffects = %+v", back)
	}
}
