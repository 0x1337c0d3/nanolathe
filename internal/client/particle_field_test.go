package client

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/palette"
	presentationrender "github.com/nanolathe-gg/nanolathe/internal/render"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/internal/sim/rng"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

type particleCaptureSink struct {
	scaleCapture
	batches2D []drawlist.Particles2D
	scenes3D  []drawlist.Scene3D
	sprites   []drawlist.Sprite
	fills     []drawlist.Fill
}

func (s *particleCaptureSink) Fill(f drawlist.Fill)      { s.fills = append(s.fills, f) }
func (s *particleCaptureSink) Sprite(sp drawlist.Sprite) { s.sprites = append(s.sprites, sp) }
func (s *particleCaptureSink) Particles2D(p drawlist.Particles2D) {
	s.batches2D = append(s.batches2D, p)
}
func (s *particleCaptureSink) Scene3D(sc drawlist.Scene3D) {
	s.scenes3D = append(s.scenes3D, sc.Clone())
}

func publishParticleTestFrame(t *testing.T, c *Client, cur frame.Frame) {
	t.Helper()
	w := c.buffer.BeginWrite()
	*w = cur
	if err := c.buffer.Publish(cur.Tick); err != nil {
		t.Fatal(err)
	}
}

func newParticleTestClient(t *testing.T, threeD bool) *Client {
	t.Helper()
	c, err := New(Options{Width: 640, Height: 480})
	if err != nil {
		t.Fatal(err)
	}
	c.SetPalette(&palette.Tables{})
	const cellW, cellH = 64, 64
	ter := &world.Terrain{
		CellW:       cellW,
		CellH:       cellH,
		Plot:        make([]world.PlotCell, cellW*cellH),
		TileIndices: make([]uint16, (cellW/2)*(cellH/2)),
		TileSet:     make([][1024]byte, 1),
	}
	c.SetTerrain(ter)
	cam := camera.NewFromTerrain(cellW*16, cellH*16, cellW*16, cellH*16, 640, 480)
	cam.X = 0
	cam.Z = 0
	if threeD {
		cam.JumpToBattleViewCenter(240, 220)
		cam.ThreeD.Enabled = true
	}
	c.SetCamera(cam)
	return c
}

func TestParticleFieldClassicBypassAndFamilyTagging(t *testing.T) {
	c := newParticleTestClient(t, false)
	crt := rng.NewCRT(0x12345678)
	c.SetPresentationCRT(&crt)
	drawsBefore := c.crt.Draws()

	vis := frame.VisibilityView{
		Valid:         true,
		CoverageBytes: true,
		W:             32,
		H:             32,
		Visible:       make([]uint8, 32*32),
	}
	for i := range vis.Visible {
		vis.Visible[i] = 1
	}

	gafFrame := &formats.GAFFrame{Width: 16, Height: 16, Pixels: make([]byte, 16*16)}
	c.effectOptions = EffectDrawOptions{
		ResolveFrame: func(frame.EffectView, int32) (*formats.GAFFrame, bool) { return gafFrame, true },
	}

	cur := frame.Frame{
		Tick:       10,
		Visibility: vis,
		Effects: []frame.EffectView{
			{
				PresentationID:    77,
				StartTick:         10,
				Lifetime:          20,
				Kind:              frame.EventKindExplosion.String(),
				Graphic:           "explode2",
				SequenceID:        "explode2",
				ActiveA:           true,
				Strip:             -1,
				HasBlastProfile:   true,
				BlastAreaOfEffect: 96,
				BlastDamage:       1200,
				X:                 numeric.FixedFromInt(240),
				Y:                 numeric.FixedFromInt(8),
				Z:                 numeric.FixedFromInt(220),
			},
			{
				PresentationID:         88,
				StartTick:              10,
				Kind:                   frame.EventKindNanolathe.String(),
				Strip:                  6,
				NanolatheGeometryKnown: true,
				Source:                 1,
				Target:                 2,
				X:                      numeric.FixedFromInt(200),
				Y:                      numeric.FixedFromInt(12),
				Z:                      numeric.FixedFromInt(200),
				TargetX:                numeric.FixedFromInt(260),
				TargetY:                numeric.FixedFromInt(10),
				TargetZ:                numeric.FixedFromInt(220),
			},
		},
		Strips: []frame.StripView{
			{
				Strip:  6,
				Family: frame.StripFamilyNano,
				Fill:   0xa3,
				X:      numeric.FixedFromInt(225),
				Y:      numeric.FixedFromInt(11),
				Z:      numeric.FixedFromInt(210),
			},
		},
	}
	publishParticleTestFrame(t, c, cur)

	// 1. Classic executor (`!c.Enhanced()`): zero procedural particles and zero
	// ParticleFamily tags, even if SetEffects enabled all switches.
	c.SetEnhanced(false)
	c.SetEffects(drawlist.AllEffects())
	snapClassic := c.ComposeFrameSnapshot()
	var sinkClassic particleCaptureSink
	snapClassic.List.Replay(&sinkClassic)
	if len(sinkClassic.batches2D) != 0 {
		t.Fatalf("classic composition emitted %d Particles2D batches, want 0", len(sinkClassic.batches2D))
	}
	for _, sp := range sinkClassic.sprites {
		if sp.ParticleFamily != drawlist.ParticleFamilyNone {
			t.Fatalf("classic sprite tagged with ParticleFamily %v, want None", sp.ParticleFamily)
		}
	}
	for _, fl := range sinkClassic.fills {
		if fl.ParticleFamily != drawlist.ParticleFamilyNone {
			t.Fatalf("classic fill tagged with ParticleFamily %v, want None", fl.ParticleFamily)
		}
	}

	// 2. Enhanced executor (`c.Enhanced() == true`) with AllEffects(): emits
	// procedural 2D particles AND tags fallback sprites/fills for replay-time
	// split/compare, while consuming zero CRT RNG draws.
	c.SetEnhanced(true)
	list := c.RecordFrame()
	var sinkModern particleCaptureSink
	list.Replay(&sinkModern)
	if len(sinkModern.batches2D) == 0 {
		t.Fatal("modern 2D recording emitted zero Particles2D batches")
	}
	var sawFlash, sawFireball, sawShockwave, sawEmber, sawNanoBeam, sawNanoSpark, sawNanoMote bool
	for _, b := range sinkModern.batches2D {
		for _, p := range b.Items {
			switch p.Kind {
			case drawlist.ParticleFlash:
				sawFlash = true
			case drawlist.ParticleFireball:
				sawFireball = true
			case drawlist.ParticleShockwave:
				sawShockwave = true
			case drawlist.ParticleEmber:
				sawEmber = true
			case drawlist.ParticleNanoBeam:
				sawNanoBeam = true
			case drawlist.ParticleNanoSpark:
				sawNanoSpark = true
			case drawlist.ParticleNanoMote:
				sawNanoMote = true
			}
		}
	}
	if !sawFlash || !sawFireball || !sawShockwave || !sawEmber || !sawNanoBeam || !sawNanoSpark || !sawNanoMote {
		t.Fatalf("missing modern particle kinds: flash=%v fire=%v shock=%v ember=%v beam=%v spark=%v mote=%v",
			sawFlash, sawFireball, sawShockwave, sawEmber, sawNanoBeam, sawNanoSpark, sawNanoMote)
	}
	taggedExplosionSprite := false
	for _, sp := range sinkModern.sprites {
		if sp.ParticleFamily == drawlist.ParticleFamilyExplosion {
			taggedExplosionSprite = true
		}
	}
	if !taggedExplosionSprite {
		t.Fatal("expected classic explosion Sprite to carry ParticleFamilyExplosion tag for split-compare")
	}
	if got := c.crt.Draws() - drawsBefore; got != 0 {
		t.Fatalf("particle field consumed %d presentation CRT draws, want 0", got)
	}
}

func TestParticleField3DNanoColorsVisibilityAndGAFFreeStandalone(t *testing.T) {
	c := newParticleTestClient(t, true)
	c.SetEnhanced(true)
	e := drawlist.AllEffects()
	e.ParticleDensity = 200
	c.SetEffects(e)
	c.SetAuthoredNanoColors("#38f2ff", [10]string{1: "#ff8a2b"})
	c.SetPlayerNanoSides([10]uint8{0: 1}, [10]bool{0: true})

	// Deliberately provide NO GAF resolver: standalone RTS content without
	// FX.GAF / EXPLODPT.GAF must still render full procedural 3D explosions,
	// smoke, steam, and nanolathing.
	vis := frame.VisibilityView{
		Valid:         true,
		CoverageBytes: true,
		W:             32,
		H:             32,
		Visible:       make([]uint8, 32*32),
	}
	// Mark tiles 0..9 visible (world 0..320), leave tiles >=10 hidden (world 480+).
	for row := 0; row < 10; row++ {
		for col := 0; col < 10; col++ {
			vis.Visible[row*32+col] = 1
		}
	}

	cur := frame.Frame{
		Tick:       20,
		Visibility: vis,
		Units: []frame.UnitView{
			{Slot: 1, Owner: 0, OwnerColor: 1, OwnerColorKnown: true, X: numeric.FixedFromInt(210), Z: numeric.FixedFromInt(210)},
		},
		Effects: []frame.EffectView{
			{
				PresentationID:    501,
				StartTick:         20,
				Kind:              frame.EventKindExplosion.String(),
				ActiveA:           true,
				HasBlastProfile:   true,
				BlastAreaOfEffect: 80,
				X:                 numeric.FixedFromInt(240),
				Y:                 numeric.FixedFromInt(10),
				Z:                 numeric.FixedFromInt(210),
			},
			// Visible builder nanolathe segment: should emit authored side-1 orange (#ff8a2b).
			{
				PresentationID:         502,
				StartTick:              20,
				Kind:                   frame.EventKindNanolathe.String(),
				Strip:                  6,
				NanolatheGeometryKnown: true,
				Source:                 1,
				X:                      numeric.FixedFromInt(210),
				Y:                      numeric.FixedFromInt(12),
				Z:                      numeric.FixedFromInt(210),
				TargetX:                numeric.FixedFromInt(245),
				TargetY:                numeric.FixedFromInt(10),
				TargetZ:                numeric.FixedFromInt(215),
			},
			// Hidden enemy nanolathe segment in black fog: must NOT leak beam or sparks!
			{
				PresentationID:         503,
				StartTick:              20,
				Kind:                   frame.EventKindNanolathe.String(),
				Strip:                  6,
				NanolatheGeometryKnown: true,
				Source:                 9,
				X:                      numeric.FixedFromInt(480),
				Y:                      numeric.FixedFromInt(12),
				Z:                      numeric.FixedFromInt(480),
				TargetX:                numeric.FixedFromInt(500),
				TargetY:                numeric.FixedFromInt(12),
				TargetZ:                numeric.FixedFromInt(500),
			},
		},
		Strips: []frame.StripView{
			// Visible smoke puff -> emitted.
			{Strip: 9, Family: frame.StripFamilySmokePuff, Entry: "smokepuff", Frame: 3, X: numeric.FixedFromInt(230), Y: numeric.FixedFromInt(12), Z: numeric.FixedFromInt(210)},
			// Hidden smoke puff -> gated by LOS!
			{Strip: 9, Family: frame.StripFamilySmokePuff, Entry: "smokepuff", Frame: 3, X: numeric.FixedFromInt(490), Y: numeric.FixedFromInt(12), Z: numeric.FixedFromInt(490)},
			// Geothermal vent steam -> exempt from coverage gate [03 R-FX-02 §3]!
			{Strip: 4, Family: frame.StripFamilyVentSteam, Entry: "steam", Frame: 2, X: numeric.FixedFromInt(300), Y: numeric.FixedFromInt(10), Z: numeric.FixedFromInt(260)},
		},
	}
	publishParticleTestFrame(t, c, cur)

	list := c.RecordFrame()
	var sink particleCaptureSink
	list.Replay(&sink)
	if len(sink.scenes3D) != 1 || len(sink.scenes3D[0].Particles) == 0 {
		t.Fatalf("expected populated 3D particle scene without GAF files, got %d scenes", len(sink.scenes3D))
	}
	var nanoBeams, smokeCount, steamCount int
	var beamR, beamB float32
	for _, p := range sink.scenes3D[0].Particles {
		if p.X > 450 && p.Z > 450 {
			t.Fatalf("hidden fog particle leaked at (%v, %v): %+v", p.X, p.Z, p)
		}
		switch p.Kind {
		case drawlist.ParticleNanoBeam:
			nanoBeams++
			beamR, beamB = p.R, p.B
		case drawlist.ParticleSmoke:
			if p.Family == drawlist.ParticleFamilySmoke {
				smokeCount++
			}
		case drawlist.ParticleSteam:
			steamCount++
		}
	}
	if nanoBeams != 1 {
		t.Fatalf("nanoBeams = %d, want 1 (visible only)", nanoBeams)
	}
	if beamR <= beamB {
		t.Fatalf("expected authored orange side colour (R > B), got R=%v B=%v", beamR, beamB)
	}
	if smokeCount != 1 || steamCount != 1 {
		t.Fatalf("smokeCount=%d steamCount=%d, want 1 and 1", smokeCount, steamCount)
	}

	// Timeline discontinuity (seek / load) clears lingering bursts cleanly.
	c.buffer = &frame.Buffer{}
	publishParticleTestFrame(t, c, frame.Frame{Tick: 2, Visibility: vis})
	list2 := c.RecordFrame()
	var sink2 particleCaptureSink
	list2.Replay(&sink2)
	if len(sink2.scenes3D) != 1 || len(sink2.scenes3D[0].Particles) != 0 {
		t.Fatalf("rewind kept %d stale particles, want 0", len(sink2.scenes3D[0].Particles))
	}
}

func TestParticleField3DWeaponsAndBurningFeatures(t *testing.T) {
	c := newParticleTestClient(t, true)
	c.modelFS = featureSequenceFixture(t)

	crtModern := rng.NewCRT(0x55aa1234)
	c.SetPresentationCRT(&crtModern)
	c.SetEnhanced(true)
	c.SetEffects(drawlist.AllEffects())

	vis := frame.VisibilityView{
		Valid:         true,
		CoverageBytes: true,
		W:             32,
		H:             32,
		Visible:       make([]uint8, 32*32),
	}
	// Mark tiles 0..10 visible (world 0..352); leave >=11 in fog/memory.
	for row := 0; row <= 10; row++ {
		for col := 0; col <= 10; col++ {
			vis.Visible[row*32+col] = 1
		}
	}
	fog := frame.FogView{
		Valid: true,
		W:     32,
		H:     32,
		Ch0:   make([]uint8, 32*32),
		Ch1:   make([]uint8, 32*32),
	}
	// Explored gray memory at tile (8, 8) (world 264, 264) where LOS is 0:
	// feature billboard is explored, but SnapshotPointVisible is false so unseen
	// fire must NOT emit flames/smoke/cinders!
	vis.Visible[8*32+8] = 0

	cur := frame.Frame{
		Tick:       30,
		Visibility: vis,
		Fog:        fog,
		Features: []frame.FeatureView{
			// Visible burning tree at (210, 0, 210): should use rest silhouette (width 8) + CharAmount > 0.7 + 3D fire/smoke/embers!
			{
				InstanceID: 11, CX: 13, CZ: 13,
				X: numeric.FixedFromInt(210), Y: numeric.FixedFromInt(0), Z: numeric.FixedFromInt(210),
				FootX: 2, FootZ: 2, Height: 22, Blocking: true,
				IsBurning: true, RuntimeLive: true,
				Filename: "trees", SeqName: "treedie",
				EventSeqName: "treeburn", EventSeqVisit: 2,
			},
			// Explored-but-unseen burning tree at (264, 0, 264) where Visible==0: zero fire/smoke leak!
			{
				InstanceID: 12, CX: 16, CZ: 16,
				X: numeric.FixedFromInt(264), Y: numeric.FixedFromInt(0), Z: numeric.FixedFromInt(264),
				FootX: 2, FootZ: 2, Height: 22, Blocking: true,
				IsBurning: true, RuntimeLive: true,
				Filename: "trees", SeqName: "treedie",
				EventSeqName: "treeburn", EventSeqVisit: 2,
			},
		},
		Projectiles: []frame.ProjectileView{
			// 1. Laser beam (RenderTypeBeam)
			{
				Handle: 1, RenderType: presentationrender.RenderTypeBeam,
				HasPrimaryColor: true, PrimaryColor: 208, HasSecondaryColor: true, SecondaryColor: 212,
				X: numeric.FixedFromInt(235), Y: numeric.FixedFromInt(14), Z: numeric.FixedFromInt(215),
				TailX: numeric.FixedFromInt(205), TailY: numeric.FixedFromInt(16), TailZ: numeric.FixedFromInt(205),
			},
			// 2. Segmented lightning arc (RenderTypeSegmented)
			{
				Handle: 2, RenderType: presentationrender.RenderTypeSegmented,
				HasPrimaryColor: true, PrimaryColor: 226,
				X: numeric.FixedFromInt(250), Y: numeric.FixedFromInt(14), Z: numeric.FixedFromInt(220),
				TailX: numeric.FixedFromInt(215), TailY: numeric.FixedFromInt(16), TailZ: numeric.FixedFromInt(205),
			},
			// 3. Plasma shell WITHOUT anims/fx.gaf (RenderTypeSelectorGAF, Selector=3 ultrashell)
			{
				Handle: 3, RenderType: presentationrender.RenderTypeSelectorGAF, Selector: 3,
				CreationTick: 26, FloorHeight: 0, FloorHeightValid: true,
				X: numeric.FixedFromInt(228), Y: numeric.FixedFromInt(24), Z: numeric.FixedFromInt(212),
				VX: numeric.FixedFromInt(6), VY: numeric.FixedFromInt(-1), VZ: numeric.FixedFromInt(2),
			},
			// 4. Flamethrower stream WITHOUT anims/fx.gaf (RenderTypeLifetimeGAF)
			{
				Handle: 4, RenderType: presentationrender.RenderTypeLifetimeGAF,
				CreationTick: 25, ExpiryTick: 35, Lifetime: 10,
				X: numeric.FixedFromInt(220), Y: numeric.FixedFromInt(10), Z: numeric.FixedFromInt(218),
				VX: numeric.FixedFromInt(4), VZ: numeric.FixedFromInt(2),
			},
			// 5. Commander D-Gun singularity (RenderTypeGlobalGAF)
			{
				Handle: 5, RenderType: presentationrender.RenderTypeGlobalGAF,
				FloorHeight: 0, FloorHeightValid: true,
				X: numeric.FixedFromInt(242), Y: numeric.FixedFromInt(12), Z: numeric.FixedFromInt(224),
			},
		},
	}
	publishParticleTestFrame(t, c, cur)

	drawsBefore := c.crt.Draws()
	list := c.RecordFrame()
	modernCRTDraws := c.crt.Draws() - drawsBefore

	var sink particleCaptureSink
	list.Replay(&sink)
	if len(sink.scenes3D) != 1 {
		t.Fatalf("scenes3D = %d, want 1", len(sink.scenes3D))
	}
	sc := sink.scenes3D[0]

	var sawLaser, sawLightning, sawPlasma, sawShadow, sawBurnFlame, sawBurnSmoke, sawBurnEmber bool
	for _, p := range sc.Particles {
		if p.X > 255 && p.Z > 255 {
			t.Fatalf("unseen burning feature leaked particle into non-LOS cell: %+v", p)
		}
		switch p.Kind {
		case drawlist.ParticleLaserBeam:
			sawLaser = true
		case drawlist.ParticleLightningArc:
			sawLightning = true
		case drawlist.ParticlePlasmaBolt:
			sawPlasma = true
		case drawlist.ParticleShadowDisc:
			sawShadow = true
		case drawlist.ParticleFlame:
			if p.Family == drawlist.ParticleFamilySmoke {
				sawBurnFlame = true
			}
		case drawlist.ParticleSmoke:
			if p.Family == drawlist.ParticleFamilySmoke {
				sawBurnSmoke = true
			}
		case drawlist.ParticleEmber:
			if p.Family == drawlist.ParticleFamilySmoke {
				sawBurnEmber = true
			}
		}
	}
	if !sawLaser || !sawLightning || !sawPlasma || !sawShadow || !sawBurnFlame || !sawBurnSmoke || !sawBurnEmber {
		t.Fatalf("missing 3D weapon/fire particles: laser=%v lightning=%v plasma=%v shadow=%v burnFlame=%v burnSmoke=%v burnEmber=%v",
			sawLaser, sawLightning, sawPlasma, sawShadow, sawBurnFlame, sawBurnSmoke, sawBurnEmber)
	}

	// Burning tree billboard in Modern 3D must use the 8-wide static rest silhouette with CharAmount > 0.70,
	// NOT the 20-wide pixelated `treeburn` sequence.
	sawCharredRestTree := false
	for _, bb := range sc.Billboards {
		if bb.Kind == drawlist.BlitFeatureNormal && bb.X == 210 && bb.Z == 210 {
			if bb.Width != 8 || bb.CharAmount < 0.70 {
				t.Fatalf("modern burning tree billboard Width=%v CharAmount=%v, want Width=8 CharAmount>=0.70", bb.Width, bb.CharAmount)
			}
			sawCharredRestTree = true
		}
	}
	if !sawCharredRestTree {
		t.Fatal("missing charred rest-silhouette billboard for visible burning tree")
	}
	for _, ln := range sc.Lines {
		if ln.ParticleFamily != drawlist.ParticleFamilyExplosion {
			t.Fatalf("fallback 3D projectile line ParticleFamily=%v, want Explosion", ln.ParticleFamily)
		}
	}

	// Classic particle mode (`--particles classic`) restores the 20-wide `treeburn`
	// GAF sequence with CharAmount=0 and consumes the exact same segmented-beam CRT draws!
	crtClassic := rng.NewCRT(0x55aa1234)
	c.SetPresentationCRT(&crtClassic)
	classicEff := drawlist.AllEffects()
	classicEff.ExplosionParticles = false
	classicEff.SmokeParticles = false
	classicEff.NanoParticles = false
	c.SetEffects(classicEff)

	cDrawsBefore := c.crt.Draws()
	listCls := c.RecordFrame()
	classicCRTDraws := c.crt.Draws() - cDrawsBefore
	if modernCRTDraws != classicCRTDraws {
		t.Fatalf("modernCRTDraws=%d != classicCRTDraws=%d: 3D procedural weapons perturbed presentation CRT", modernCRTDraws, classicCRTDraws)
	}

	var sinkCls particleCaptureSink
	listCls.Replay(&sinkCls)
	scCls := sinkCls.scenes3D[0]
	if len(scCls.Particles) != 0 {
		t.Fatalf("classic 3D mode emitted %d particles, want 0", len(scCls.Particles))
	}
	sawClassicBurnSprite := false
	for _, bb := range scCls.Billboards {
		if bb.Kind == drawlist.BlitFeatureNormal && bb.X == 210 && bb.Z == 210 {
			if bb.Width != 20 || bb.CharAmount != 0 {
				t.Fatalf("classic burning tree Width=%v CharAmount=%v, want Width=20 CharAmount=0", bb.Width, bb.CharAmount)
			}
			sawClassicBurnSprite = true
		}
	}
	if !sawClassicBurnSprite {
		t.Fatal("classic 3D mode did not restore the 20-wide treeburn GAF sprite")
	}
}
