package client

// Presentation-owned procedural particle field for Enhanced 2D and 3D views.
//
// Authoritative 30 Hz simulation state (`Frame.Effects`, `Frame.Strips`,
// `Frame.Wind`) remains untouched [I1][I6][I11]. This file derives smooth
// 60/120+ Hz procedural particle packets (`drawlist.Particle3D` and
// `drawlist.Particle2D`) using stateless SplitMix64 hashes of committed
// presentation identities and a bounded presentation-only emitter history
// reset on timeline discontinuities. Zero simulation or presentation CRT RNG
// draws are consumed [I4].

import (
	"math"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/pool"
	presentationrender "github.com/nanolathe-gg/nanolathe/internal/render"
)

const (
	maxBurstEmitters  = 256
	maxTrackedStrips  = 1536
	particleCatchUp   = 16
	particleTickHz    = 30.0
	particleInvTickHz = 1.0 / particleTickHz
)

type burstStyle uint8

const (
	burstStandard burstStyle = iota
	burstMuzzle
	burstWater
	burstElectric
)

type burstEmitter struct {
	key       uint64
	startTick uint32
	endTick   uint32
	strip     int8 // 0..9, or -1 for fixed pool
	style     burstStyle
	x, y, z   float32
	groundY   float32
	radius    float32
	seed      uint64
}

type trackedStripPuff struct {
	id         uint64
	strip      int8
	family     frame.StripFamily
	x, y, z    float32
	vx, vy, vz float32
	spawnTick  uint32
	lastTick   uint32
	matched    bool
}

type unitOwnerMeta struct {
	owner      uint8
	ownerColor uint8
	colorKnown bool
	present    bool
}

type nanoSegRef struct {
	sx, sy, sz float32
	tx, ty, tz float32
	dx, dy, dz float32
	invLen     float32
	rgb        [3]float32
}

type authoredNanoColors struct {
	hasDefault bool
	defRGB     [3]float32
	hasSide    [10]bool
	sideRGB    [10][3]float32
	playerSide [10]uint8
	sideKnown  [10]bool
}

type particleField struct {
	valid            bool
	lastTick         uint32
	bursts           []burstEmitter
	seenBursts       map[uint64]uint32
	strips           []trackedStripPuff
	stripsNext       []trackedStripPuff
	nextPuffID       uint64
	windX, windZ     float32
	prevWindX        float32
	prevWindZ        float32
	unitOwners       []unitOwnerMeta
	nanoSegs         []nanoSegRef
	emittedStripMask uint16 // bit 0..9 for strips, bit 10 for fixed pool (-1)
}

func (pf *particleField) reset() {
	if pf == nil {
		return
	}
	clear(pf.seenBursts)
	*pf = particleField{
		bursts:     pf.bursts[:0],
		seenBursts: pf.seenBursts,
		strips:     pf.strips[:0],
		stripsNext: pf.stripsNext[:0],
		unitOwners: pf.unitOwners[:0],
		nanoSegs:   pf.nanoSegs[:0],
	}
}

func (pf *particleField) beginFrame() {
	if pf != nil {
		pf.emittedStripMask = 0
	}
}

// SetAuthoredNanoColors configures optional mod-authored nanolathe colours from
// content.presentation (`nano_color` and `side_nano_colors`). Invalid or empty
// strings leave the fallback emerald green active.
func (c *Client) SetAuthoredNanoColors(defaultHex string, sideHex [10]string) {
	if c == nil {
		return
	}
	var next authoredNanoColors
	next.playerSide = c.authoredNano.playerSide
	next.sideKnown = c.authoredNano.sideKnown
	if rgb, ok := profiles.ParseHexRGB(defaultHex); ok {
		next.hasDefault = true
		next.defRGB = srgbBytesToPlasma(rgb[0], rgb[1], rgb[2])
	}
	for i, hex := range sideHex {
		if rgb, ok := profiles.ParseHexRGB(hex); ok {
			next.hasSide[i] = true
			next.sideRGB[i] = srgbBytesToPlasma(rgb[0], rgb[1], rgb[2])
		}
	}
	if c.authoredNano != next {
		c.authoredNano = next
		c.pausedWorldRevision++
	}
}

// SetPlayerNanoSides records each player slot's side ordinal (0..9) so
// side_nano_colors resolves per builder owner when NanoColorMode is Authored.
func (c *Client) SetPlayerNanoSides(sides [10]uint8, known [10]bool) {
	if c == nil {
		return
	}
	if c.authoredNano.playerSide == sides && c.authoredNano.sideKnown == known {
		return
	}
	c.authoredNano.playerSide = sides
	c.authoredNano.sideKnown = known
	c.pausedWorldRevision++
}

func srgbBytesToPlasma(r, g, b uint8) [3]float32 {
	rf := float32(r) / 255.0
	gf := float32(g) / 255.0
	bf := float32(b) / 255.0
	peak := max(rf, max(gf, bf))
	if peak < 0.85 {
		if peak < 0.08 {
			return [3]float32{0.55, 0.72, 1.0}
		}
		lift := 0.95 / peak
		rf = min(rf*lift, 1.2)
		gf = min(gf*lift, 1.2)
		bf = min(bf*lift, 1.2)
	}
	return [3]float32{rf, gf, bf}
}

// Ten vibrant emissive plasma tints matching the 10 Total Annihilation lobby
// player colour slots (Blue, Red, White, Green, Navy, Purple, Yellow, Charcoal,
// Cyan, Tan), lifted so dark slots still read as energetic plasma.
var lobbyTeamPlasmaRGB = [10][3]float32{
	{0.26, 0.62, 1.15}, // 0 Blue
	{1.15, 0.28, 0.24}, // 1 Red
	{0.92, 0.98, 1.12}, // 2 White
	{0.24, 1.05, 0.44}, // 3 Green
	{0.38, 0.50, 1.18}, // 4 Navy (lifted indigo-blue)
	{0.88, 0.34, 1.15}, // 5 Purple
	{1.15, 0.96, 0.26}, // 6 Yellow
	{0.58, 0.72, 0.96}, // 7 Black/Charcoal (steel-ice plasma)
	{0.22, 0.98, 1.12}, // 8 Cyan
	{1.08, 0.78, 0.46}, // 9 Tan/Gold
}

var (
	classicGreenPlasmaRGB = [3]float32{0.18, 1.02, 0.48}
	infectedPlasmaRGB     = [3]float32{1.05, 0.28, 0.58}
)

func (c *Client) resolveNanoRGB(owner uint8, ownerKnown bool, ownerColor uint8, colorKnown bool, infected bool) [3]float32 {
	if infected {
		return infectedPlasmaRGB
	}
	if c == nil {
		return classicGreenPlasmaRGB
	}
	switch c.effects.NanoColorMode {
	case drawlist.NanoColorGreen:
		return classicGreenPlasmaRGB
	case drawlist.NanoColorTeam:
		if colorKnown && int(ownerColor) < len(lobbyTeamPlasmaRGB) {
			return lobbyTeamPlasmaRGB[ownerColor]
		}
		if ownerKnown && int(owner) < len(lobbyTeamPlasmaRGB) {
			return lobbyTeamPlasmaRGB[owner]
		}
		return classicGreenPlasmaRGB
	default: // NanoColorAuthored
		if ownerKnown && int(owner) < len(c.authoredNano.sideKnown) && c.authoredNano.sideKnown[owner] {
			side := c.authoredNano.playerSide[owner]
			if int(side) < len(c.authoredNano.hasSide) && c.authoredNano.hasSide[side] {
				return c.authoredNano.sideRGB[side]
			}
		}
		if c.authoredNano.hasDefault {
			return c.authoredNano.defRGB
		}
		return classicGreenPlasmaRGB
	}
}

func (c *Client) anyModernParticles() bool {
	return c != nil && c.enhanced && (c.effects.ExplosionParticles || c.effects.SmokeParticles || c.effects.NanoParticles)
}

func (c *Client) modernParticlesForFamily(fam drawlist.ParticleFamily) bool {
	if c == nil || !c.enhanced {
		return false
	}
	switch fam {
	case drawlist.ParticleFamilyExplosion:
		return c.effects.ExplosionParticles
	case drawlist.ParticleFamilySmoke:
		return c.effects.SmokeParticles
	case drawlist.ParticleFamilyNano:
		return c.effects.NanoParticles
	default:
		return false
	}
}

func (c *Client) particleDensityScale() float32 {
	if c == nil || c.effects.ParticleDensity <= 0 {
		return 1.0
	}
	d := min(max(c.effects.ParticleDensity, 50), 200)
	return float32(d) / 100.0
}

func particleHash64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func particleHash01(seed uint64) float32 {
	return float32(particleHash64(seed)&0xffffff) / float32(0x1000000)
}

func particleHashSigned(seed uint64) float32 {
	return particleHash01(seed)*2.0 - 1.0
}

func classifyEffectParticleFamily(ev frame.EffectView) drawlist.ParticleFamily {
	if ev.FragmentSlot != 0 || ev.HasModel {
		return drawlist.ParticleFamilyNone
	}
	if ev.StripFill != 0 {
		return classifyStripFillFamily(ev.StripFill)
	}
	switch ev.Kind {
	case frame.EventKindNanolathe.String():
		return drawlist.ParticleFamilyNano
	case frame.EventKindExplosion.String(), frame.EventKindImpact.String(), frame.EventKindWaterImpact.String(),
		frame.EventKindMuzzleFlash.String(), frame.EventKindCorpse.String():
		return drawlist.ParticleFamilyExplosion
	case frame.EventKindSmokeStart.String():
		return drawlist.ParticleFamilySmoke
	case frame.EventKindLHTFlash.String():
		if ev.Graphic == "" && ev.SequenceID == "" {
			return drawlist.ParticleFamilyNone
		}
	}
	seq := strings.ToLower(ev.SequenceID)
	if seq == "" {
		seq = strings.ToLower(ev.Graphic)
	}
	asset := strings.ToLower(ev.AssetID)
	if seq == "" && asset == "" {
		return drawlist.ParticleFamilyNone
	}
	if strings.Contains(seq, "smoke") || strings.Contains(seq, "steam") || strings.Contains(seq, "wake") ||
		strings.Contains(seq, "flame") || strings.Contains(seq, "burn") {
		return drawlist.ParticleFamilySmoke
	}
	if asset == "explodpt" || asset == "lavasplash" ||
		strings.Contains(seq, "explod") || strings.Contains(seq, "boom") || strings.Contains(seq, "blast") ||
		strings.Contains(seq, "flare") || strings.Contains(seq, "flash") || strings.Contains(seq, "muzzle") ||
		strings.Contains(seq, "laser") || strings.Contains(seq, "plas") || strings.Contains(seq, "spark") ||
		strings.Contains(seq, "water") || strings.Contains(seq, "h2o") || strings.Contains(seq, "splash") ||
		strings.Contains(seq, "bang") || strings.Contains(seq, "lite") || strings.Contains(seq, "light") ||
		strings.Contains(seq, "twinkle") || strings.Contains(seq, "dgun") || ev.Kind == frame.EventKindCOBSFX.String() {
		return drawlist.ParticleFamilyExplosion
	}
	if asset == "fx" && seq != "" {
		return drawlist.ParticleFamilyExplosion
	}
	return drawlist.ParticleFamilyNone
}

func classifyStripFillFamily(fill uint8) drawlist.ParticleFamily {
	if fill >= 0xa0 && fill <= 0xaf {
		return drawlist.ParticleFamilyNano
	}
	if fill != 0 {
		return drawlist.ParticleFamilyExplosion
	}
	return drawlist.ParticleFamilyNone
}

func (c *Client) stripFillParticleFamily(fill uint8) drawlist.ParticleFamily {
	fam := classifyStripFillFamily(fill)
	if c.modernParticlesForFamily(fam) {
		return fam
	}
	return drawlist.ParticleFamilyNone
}

func (c *Client) effectSpriteParticleFamily(ev frame.EffectView) drawlist.ParticleFamily {
	fam := classifyEffectParticleFamily(ev)
	if c.modernParticlesForFamily(fam) {
		return fam
	}
	return drawlist.ParticleFamilyNone
}

func (c *Client) stripViewParticleFamily(v frame.StripView) drawlist.ParticleFamily {
	var fam drawlist.ParticleFamily
	switch v.Family {
	case frame.StripFamilySmokePuff, frame.StripFamilyVentSteam, frame.StripFamilyFlame, frame.StripFamilyFlameTrail:
		fam = drawlist.ParticleFamilySmoke
	case frame.StripFamilyNano:
		fam = drawlist.ParticleFamilyNano
	case frame.StripFamilySprinkle:
		fam = drawlist.ParticleFamilyExplosion
	}
	if c.modernParticlesForFamily(fam) {
		return fam
	}
	return drawlist.ParticleFamilyNone
}

// syncParticleField steps the presentation-owned particle trackers once per
// committed tick. Re-rendering or interpolating the same tick is a no-op on
// stored state, keeping 60/120+ Hz playback and split-compare deterministic.
func (c *Client) syncParticleField(cur *frame.Frame) {
	if c == nil {
		return
	}
	pf := &c.particles
	pf.beginFrame()
	if !c.anyModernParticles() {
		return
	}
	src := c.committedFrame()
	if src == nil {
		src = cur
	}
	if src == nil {
		return
	}
	tick := src.Tick
	if !pf.valid || tick < pf.lastTick || tick-pf.lastTick > particleCatchUp {
		pf.reset()
		pf.valid = true
		pf.lastTick = tick
		wx, wz := presentationrender.DebrisTrailWind(src.Wind)
		pf.windX = float32(wx) / 65536.0
		pf.windZ = float32(wz) / 65536.0
		pf.prevWindX, pf.prevWindZ = pf.windX, pf.windZ
		c.indexParticleUnits(src)
		c.observeEffectBursts(src.Effects, c.effectDrawOptions().BlastSize, tick)
		c.syncTrackedStrips(src, 1)
		c.collectActiveNanoSegments(cur)
		return
	}
	c.indexParticleUnits(src)
	if tick > pf.lastTick {
		dt := tick - pf.lastTick
		pf.lastTick = tick
		pf.prevWindX, pf.prevWindZ = pf.windX, pf.windZ
		wx, wz := presentationrender.DebrisTrailWind(src.Wind)
		pf.windX = float32(wx) / 65536.0
		pf.windZ = float32(wz) / 65536.0

		// Prune retired bursts and seen keys.
		write := 0
		for i := range pf.bursts {
			b := pf.bursts[i]
			if tick < b.endTick {
				pf.bursts[write] = b
				write++
			} else if pf.seenBursts != nil {
				delete(pf.seenBursts, b.key)
			}
		}
		pf.bursts = pf.bursts[:write]
		for k, end := range pf.seenBursts {
			if tick >= end+8 {
				delete(pf.seenBursts, k)
			}
		}
		c.syncTrackedStrips(src, dt)
	}
	c.observeEffectBursts(src.Effects, c.effectDrawOptions().BlastSize, tick)
	c.collectActiveNanoSegments(cur)
}

func (c *Client) indexParticleUnits(cur *frame.Frame) {
	pf := &c.particles
	maxSlot := 0
	for i := range cur.Units {
		if s := int(cur.Units[i].Slot); s > maxSlot {
			maxSlot = s
		}
	}
	if cap(pf.unitOwners) <= maxSlot {
		pf.unitOwners = make([]unitOwnerMeta, maxSlot+1)
	} else {
		pf.unitOwners = pf.unitOwners[:maxSlot+1]
		clear(pf.unitOwners)
	}
	for i := range cur.Units {
		u := &cur.Units[i]
		if u.Slot == 0 {
			continue
		}
		pf.unitOwners[u.Slot] = unitOwnerMeta{
			owner:      u.Owner,
			ownerColor: u.OwnerColor,
			colorKnown: u.OwnerColorKnown,
			present:    true,
		}
	}
}

func (pf *particleField) lookupUnitOwner(slot pool.Handle) unitOwnerMeta {
	if pf == nil || slot == 0 || int(slot) >= len(pf.unitOwners) {
		return unitOwnerMeta{}
	}
	return pf.unitOwners[slot]
}

func (c *Client) collectActiveNanoSegments(cur *frame.Frame) {
	pf := &c.particles
	pf.nanoSegs = pf.nanoSegs[:0]
	if cur == nil || !c.effects.NanoParticles {
		return
	}
	for i := range cur.Effects {
		ev := &cur.Effects[i]
		if ev.Kind != frame.EventKindNanolathe.String() || ev.Strip != 6 || !ev.NanolatheGeometryKnown {
			continue
		}
		sx := float32(ev.X.Raw()) / 65536.0
		sy := float32(ev.Y.Raw()) / 65536.0
		sz := float32(ev.Z.Raw()) / 65536.0
		tx := float32(ev.TargetX.Raw()) / 65536.0
		ty := float32(ev.TargetY.Raw()) / 65536.0
		tz := float32(ev.TargetZ.Raw()) / 65536.0
		builderSlot := ev.Source
		if ev.NanolatheBoxAtSource && ev.Target != 0 {
			builderSlot = ev.Target
		}
		meta := pf.lookupUnitOwner(builderSlot)
		rgb := c.resolveNanoRGB(meta.owner, meta.present, meta.ownerColor, meta.colorKnown, false)
		dx, dy, dz := tx-sx, ty-sy, tz-sz
		distSq := dx*dx + dy*dy + dz*dz
		invLen := float32(0)
		if distSq > 1e-3 {
			invLen = 1.0 / float32(math.Sqrt(float64(distSq)))
		}
		pf.nanoSegs = append(pf.nanoSegs, nanoSegRef{
			sx: sx, sy: sy, sz: sz,
			tx: tx, ty: ty, tz: tz,
			dx: dx, dy: dy, dz: dz,
			invLen: invLen,
			rgb:    rgb,
		})
	}
}

func (c *Client) syncTrackedStrips(src *frame.Frame, dt uint32) {
	pf := &c.particles
	if len(src.Strips) == 0 {
		pf.strips = pf.strips[:0]
		return
	}
	for i := range pf.strips {
		pf.strips[i].matched = false
	}
	pf.stripsNext = pf.stripsNext[:0]
	invDt := float32(1.0)
	if dt > 1 {
		invDt = 1.0 / float32(dt)
	}
	limit := min(len(src.Strips), maxTrackedStrips)
	for i := 0; i < limit; i++ {
		sv := src.Strips[i]
		wx := float32(sv.X.Raw()) / 65536.0
		wy := float32(sv.Y.Raw()) / 65536.0
		wz := float32(sv.Z.Raw()) / 65536.0
		maxDistSq := float32(14.0 * 14.0)
		if sv.Family == frame.StripFamilyNano || sv.Family == frame.StripFamilySprinkle || sv.Family == frame.StripFamilyFlame {
			maxDistSq = 36.0 * 36.0
		}
		bestIdx := -1
		bestD2 := maxDistSq
		for j := range pf.strips {
			prev := &pf.strips[j]
			if prev.matched || prev.strip != sv.Strip || prev.family != sv.Family {
				continue
			}
			// Predict previous position + previous velocity for accurate fast-mote matching.
			px := prev.x + prev.vx
			py := prev.y + prev.vy
			pz := prev.z + prev.vz
			dx, dy, dz := wx-px, wy-py, wz-pz
			d2 := dx*dx + dy*dy + dz*dz
			if d2 < bestD2 {
				bestD2 = d2
				bestIdx = j
			}
		}
		if bestIdx >= 0 {
			prev := &pf.strips[bestIdx]
			prev.matched = true
			vx := (wx - prev.x) * invDt
			vy := (wy - prev.y) * invDt
			vz := (wz - prev.z) * invDt
			pf.stripsNext = append(pf.stripsNext, trackedStripPuff{
				id:        prev.id,
				strip:     sv.Strip,
				family:    sv.Family,
				x:         wx,
				y:         wy,
				z:         wz,
				vx:        vx,
				vy:        vy,
				vz:        vz,
				spawnTick: prev.spawnTick,
				lastTick:  src.Tick,
			})
		} else {
			pf.nextPuffID++
			seedKey := pf.nextPuffID ^ (uint64(uint32(sv.X.Raw())) << 32) ^ uint64(uint32(sv.Z.Raw())) ^ (uint64(sv.ColorSequence) << 8)
			spawn := src.Tick
			if sv.Frame > 0 && uint32(sv.Frame*2) <= src.Tick {
				spawn = src.Tick - uint32(sv.Frame*2)
			}
			pf.stripsNext = append(pf.stripsNext, trackedStripPuff{
				id:        particleHash64(seedKey),
				strip:     sv.Strip,
				family:    sv.Family,
				x:         wx,
				y:         wy,
				z:         wz,
				vx:        pf.windX,
				vy:        0.35,
				vz:        pf.windZ,
				spawnTick: spawn,
				lastTick:  src.Tick,
			})
		}
	}
	pf.strips, pf.stripsNext = pf.stripsNext, pf.strips
}

func (pf *particleField) matchStripPuff(sv frame.StripView) (id uint64, vx, vy, vz float32, ageTicks float32) {
	wx := float32(sv.X.Raw()) / 65536.0
	wy := float32(sv.Y.Raw()) / 65536.0
	wz := float32(sv.Z.Raw()) / 65536.0
	if pf != nil {
		bestIdx := -1
		bestD2 := float32(9.0 * 9.0)
		for i := range pf.strips {
			tr := &pf.strips[i]
			if tr.strip != sv.Strip || tr.family != sv.Family {
				continue
			}
			dx, dy, dz := wx-tr.x, wy-tr.y, wz-tr.z
			d2 := dx*dx + dy*dy + dz*dz
			if d2 < bestD2 {
				bestD2 = d2
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			tr := &pf.strips[bestIdx]
			return tr.id, tr.vx, tr.vy, tr.vz, float32(pf.lastTick - tr.spawnTick)
		}
	}
	// Stateless fallback when drawStripViews is called standalone in unit tests
	// or for debris-trail containers on strip 9.
	fallbackSeed := particleHash64(uint64(sv.Family)<<56 | uint64(sv.ColorSequence)<<24 | uint64(sv.ColorSample)<<16 | uint64(uint16(sv.X.Raw()>>18))<<8 | uint64(uint16(sv.Z.Raw()>>18)))
	return fallbackSeed, 0, 0.35, 0, float32(max(sv.Frame, 0)) * 2.0
}

func burstIdentityKey(ev frame.EffectView) uint64 {
	if ev.PresentationID != 0 {
		return particleHash64(ev.PresentationID ^ (uint64(ev.StartTick) << 32))
	}
	if ev.EventSeq != 0 {
		return particleHash64(ev.EventSeq ^ 0x517cc1b727220a95)
	}
	qx := uint64(uint32(ev.X.Raw() >> 12))
	qy := uint64(uint32(ev.Y.Raw() >> 12))
	qz := uint64(uint32(ev.Z.Raw() >> 12))
	return particleHash64((uint64(ev.ID) << 40) ^ (uint64(ev.StartTick) << 20) ^ (qx << 10) ^ (qz << 2) ^ qy)
}

func resolveBurstStyleAndRadius(ev frame.EffectView, blastSizeFn func(frame.EffectView) float32) (burstStyle, float32) {
	seq := strings.ToLower(ev.SequenceID)
	if seq == "" {
		seq = strings.ToLower(ev.Graphic)
	}
	style := burstStandard
	switch {
	case ev.Kind == frame.EventKindWaterImpact.String() || strings.Contains(seq, "water") || strings.Contains(seq, "h2o") || strings.Contains(seq, "splash"):
		style = burstWater
	case ev.Kind == frame.EventKindMuzzleFlash.String() || strings.Contains(seq, "flare") || strings.Contains(seq, "muzzle"):
		style = burstMuzzle
	case strings.Contains(seq, "laser") || strings.Contains(seq, "lite") || strings.Contains(seq, "dg") || strings.Contains(seq, "spark"):
		style = burstElectric
	}

	var radius float32
	if ev.HasBlastProfile && ev.BlastAreaOfEffect > 0 {
		aoe := float32(ev.BlastAreaOfEffect)
		radius = min(max(aoe*0.56, 10.0), 210.0)
		if ev.BlastDamage > 800 {
			boost := min(float32(math.Sqrt(float64(ev.BlastDamage-800)))*0.85, 65.0)
			radius = min(radius+boost, 230.0)
		}
	} else if blastSizeFn != nil {
		if sz := blastSizeFn(ev); sz > 0 {
			radius = min(max(sz*0.48, 9.0), 175.0)
		}
	}
	if radius <= 0 {
		switch {
		case style == burstMuzzle:
			radius = 12.0
		case strings.Contains(seq, "atomic") || strings.Contains(seq, "nuke") || strings.Contains(seq, "com"):
			radius = 145.0
		case strings.Contains(seq, "explode2") || strings.Contains(seq, "explode5"):
			radius = 58.0
		case strings.Contains(seq, "explode3") || strings.Contains(seq, "explode4") || strings.Contains(seq, "boom"):
			radius = 34.0
		case strings.Contains(seq, "laser") || strings.Contains(seq, "spark") || strings.Contains(seq, "lite"):
			radius = 15.0
		default:
			radius = 26.0
		}
	}
	return style, radius
}

func (c *Client) observeEffectBursts(effects []frame.EffectView, blastSizeFn func(frame.EffectView) float32, fallbackTick uint32) {
	if c == nil || !c.effects.ExplosionParticles || len(effects) == 0 {
		return
	}
	pf := &c.particles
	if pf.seenBursts == nil {
		pf.seenBursts = make(map[uint64]uint32, 64)
	}
	seaY := float32(0)
	if c.terrain != nil {
		seaY = float32(c.terrain.SeaLevel)
	}
	for i := range effects {
		ev := effects[i]
		if ev.StripFill != 0 || classifyEffectParticleFamily(ev) != drawlist.ParticleFamilyExplosion {
			continue
		}
		if !ev.ActiveA && !ev.ActiveB {
			continue
		}
		key := burstIdentityKey(ev)
		if _, exists := pf.seenBursts[key]; exists {
			continue
		}
		style, radius := resolveBurstStyleAndRadius(ev, blastSizeFn)
		start := ev.StartTick
		if start == 0 && fallbackTick > 0 && ev.SeqA == 0 {
			start = fallbackTick
		}
		lifeTicks := uint32(28)
		switch style {
		case burstMuzzle:
			lifeTicks = 8
		case burstWater:
			lifeTicks = uint32(min(max(int(20+radius*0.42), 20), 54))
		default:
			lifeTicks = uint32(min(max(int(18+radius*0.48), 18), 66))
		}
		endTick := start + lifeTicks
		if fallbackTick >= endTick {
			continue
		}
		wx := float32(ev.X.Raw()) / 65536.0
		wy := float32(ev.Y.Raw()) / 65536.0
		wz := float32(ev.Z.Raw()) / 65536.0
		gy := wy - 2.0
		if c.terrain != nil {
			gy = max(float32(c.groundHeightUnder(ev.X, ev.Z).Raw())/65536.0, seaY)
		}
		strip := ev.Strip
		if strip < 0 || int(strip) >= effectStripCount {
			strip = -1
		}
		if len(pf.bursts) >= maxBurstEmitters {
			delete(pf.seenBursts, pf.bursts[0].key)
			copy(pf.bursts, pf.bursts[1:])
			pf.bursts = pf.bursts[:len(pf.bursts)-1]
		}
		pf.seenBursts[key] = endTick
		pf.bursts = append(pf.bursts, burstEmitter{
			key:       key,
			startTick: start,
			endTick:   endTick,
			strip:     strip,
			style:     style,
			x:         wx,
			y:         wy,
			z:         wz,
			groundY:   gy,
			radius:    radius,
			seed:      key,
		})
	}
}

func (c *Client) presentationSubTick() float32 {
	if c != nil && c.interpolation {
		return c.TickFraction()
	}
	return 0
}

func (pf *particleField) interpolatedWind(frac float32) (float32, float32) {
	if pf == nil {
		return 0, 0
	}
	return pf.prevWindX + (pf.windX-pf.prevWindX)*frac, pf.prevWindZ + (pf.windZ-pf.prevWindZ)*frac
}

// evaluateBurst emits 3D procedural sub-particles for one active burst emitter
// at exact continuous elapsed time `ageSec` (in seconds). Both 3D and 2D paths
// consume this single physical emitter so look, timing, and spark ballistics
// match across perspectives.
func (c *Client) evaluateBurst3D(b burstEmitter, ageSec, windX, windZ, density float32, dst []drawlist.Particle3D) []drawlist.Particle3D {
	if ageSec < 0 {
		ageSec = 0
	}
	R := b.radius

	switch b.style {
	case burstMuzzle:
		flashDur := float32(0.11)
		if ageSec < flashDur {
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
				X: b.x, Y: b.y, Z: b.z,
				Radius: R * 1.45, Age: ageSec / flashDur, Seed: particleHash01(b.seed + 1),
				Opacity: 1.0, R: 1.25, G: 0.96, B: 0.62,
			})
		}
		flameDur := float32(0.18)
		if ageSec < flameDur {
			a := ageSec / flameDur
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlame,
				X: b.x, Y: b.y + ageSec*8.0, Z: b.z,
				Radius: R * (0.65 + 0.45*a), Age: a, Seed: particleHash01(b.seed + 2),
				Spin: particleHashSigned(b.seed+3) * 1.8, Opacity: 0.95, R: 1.15, G: 0.78, B: 0.35,
			})
		}
		nSparks := max(2, int(3.0*density))
		for k := 0; k < nSparks; k++ {
			sk := b.seed + uint64(100+k*7)
			dur := 0.14 + 0.10*particleHash01(sk)
			if ageSec >= dur {
				continue
			}
			ang := particleHash01(sk+1) * 2.0 * math.Pi
			spd := (55.0 + 65.0*particleHash01(sk+2))
			vx := float32(math.Cos(float64(ang))) * spd
			vz := float32(math.Sin(float64(ang))) * spd
			vy := 20.0 + 45.0*particleHash01(sk+3) - 180.0*ageSec
			px := b.x + vx*ageSec
			py := b.y + vy*ageSec
			pz := b.z + vz*ageSec
			tail := float32(0.028)
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleEmber, Segment: true,
				X: px - vx*tail, Y: py - vy*tail, Z: pz - vz*tail,
				EndX: px, EndY: py, EndZ: pz,
				Radius: 1.4, Age: ageSec / dur, Seed: particleHash01(sk + 4),
				Opacity: 1.0, R: 1.25, G: 0.88, B: 0.42,
			})
		}
		return dst

	case burstWater:
		ringDur := min(max(0.32+R*0.008, 0.32), 0.95)
		if ageSec < ringDur {
			a := ageSec / ringDur
			grow := 1.0 - (1.0-a)*(1.0-a)
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleShockwave, PlaneAligned: true,
				X: b.x, Y: b.groundY + 0.8, Z: b.z,
				Radius: R * (0.28 + 1.15*grow), Age: a, Seed: particleHash01(b.seed + 5),
				Opacity: 0.92, R: 0.78, G: 0.96, B: 1.12,
			})
		}
		nCols := min(max(int((3.0+R*0.08)*density), 3), 10)
		for k := 0; k < nCols; k++ {
			sk := b.seed + uint64(200+k*13)
			dur := min(max(0.45+R*0.011+0.18*particleHash01(sk), 0.45), 1.65)
			if ageSec >= dur {
				continue
			}
			a := ageSec / dur
			ang := particleHash01(sk+1) * 2.0 * math.Pi
			spread := R * 0.28 * particleHash01(sk+2)
			vy0 := 42.0 + R*0.95 + 28.0*particleHash01(sk+3)
			py := b.groundY + vy0*ageSec - 0.5*140.0*ageSec*ageSec
			if py < b.groundY {
				py = b.groundY
			}
			px := b.x + float32(math.Cos(float64(ang)))*spread*(0.4+0.9*a) + windX*ageSec*10.0
			pz := b.z + float32(math.Sin(float64(ang)))*spread*(0.4+0.9*a) + windZ*ageSec*10.0
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleSteam,
				X: px, Y: py, Z: pz,
				Radius: R * (0.26 + 0.48*float32(math.Sqrt(float64(a)))), Age: a,
				Seed: particleHash01(sk + 4), Spin: particleHashSigned(sk+5) * (0.8 + 1.4*a),
				Opacity: 0.88, R: 0.90, G: 0.97, B: 1.05,
			})
		}
		return dst
	}

	// Standard high-explosive / plasma / energy blast.
	flashR, flashG, flashB := float32(1.30), float32(0.98), float32(0.68)
	if b.style == burstElectric {
		flashR, flashG, flashB = 0.62, 1.08, 1.38
	}

	// 1. Initial HDR inverse-square flash.
	flashDur := min(max(0.10+R*0.0012, 0.10), 0.22)
	if ageSec < flashDur {
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
			X: b.x, Y: b.y + 2.0, Z: b.z,
			Radius: R * 1.65, Age: ageSec / flashDur, Seed: particleHash01(b.seed + 11),
			Opacity: 1.0, R: flashR, G: flashG, B: flashB,
		})
	}

	// 2. Terrain-draped shockwave ring for medium & large blasts.
	if R >= 18.0 {
		shockDur := min(max(0.26+R*0.0038, 0.26), 0.72)
		if ageSec < shockDur {
			a := ageSec / shockDur
			inv := 1.0 - a
			grow := 1.0 - inv*inv*inv
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleShockwave, PlaneAligned: true,
				X: b.x, Y: max(b.groundY, b.y-R*0.35) + 1.1, Z: b.z,
				Radius: R * (0.20 + 1.25*grow), Age: a, Seed: particleHash01(b.seed + 17),
				Opacity: 0.95, R: flashR, G: flashG * 0.92, B: flashB * 0.82,
			})
		}
	}

	// 3. Lingering rising smoke cap (emitted before fireballs so bright fire lobes
	// layer cleanly with rising soot).
	smokeStart := float32(0.08)
	smokeDur := min(max(0.65+R*0.015, 0.65), 2.15)
	if R >= 16.0 && ageSec > smokeStart && ageSec < smokeDur {
		nPuffs := min(max(int((2.0+R*0.045)*density), 2), 6)
		for k := 0; k < nPuffs; k++ {
			sk := b.seed + uint64(300+k*19)
			sa := (ageSec - smokeStart) / (smokeDur - smokeStart)
			ang := particleHash01(sk+1) * 2.0 * math.Pi
			off := R * (0.14 + 0.34*particleHash01(sk+2)) * (0.5 + 0.8*sa)
			rise := (14.0 + R*0.38) * sa
			px := b.x + float32(math.Cos(float64(ang)))*off + windX*ageSec*18.0
			py := b.y + rise
			pz := b.z + float32(math.Sin(float64(ang)))*off + windZ*ageSec*18.0
			// Warm under-light glow while the fireball beneath is still hot!
			warm := max(float32(0), 1.0-sa*2.4)
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleSmoke,
				X: px, Y: py, Z: pz,
				Radius: R * (0.42 + 0.62*float32(math.Sqrt(float64(sa)))), Age: sa,
				Seed: particleHash01(sk + 3), Spin: particleHashSigned(sk+4) * (0.6 + 1.8*sa),
				Opacity: 0.78, R: warm * 1.15, G: warm * 0.52, B: warm * 0.16,
			})
		}
	}

	// 4. Multi-lobe turbulent blackbody fireball cooling into soot.
	fireDur := min(max(0.34+R*0.0075, 0.34), 1.25)
	if ageSec < fireDur {
		nLobes := 1
		if R >= 22.0 {
			nLobes = min(max(int((2.0+R*0.05)*density), 2), 6)
		}
		for k := 0; k < nLobes; k++ {
			sk := b.seed + uint64(400+k*23)
			lobeDur := fireDur * (0.82 + 0.26*particleHash01(sk))
			if ageSec >= lobeDur {
				continue
			}
			a := ageSec / lobeDur
			var ox, oy, oz float32
			lobeScale := float32(1.0)
			if k > 0 {
				ang := particleHash01(sk+1) * 2.0 * math.Pi
				spread := R * (0.18 + 0.32*particleHash01(sk+2)) * float32(math.Sqrt(float64(a)))
				ox = float32(math.Cos(float64(ang))) * spread
				oz = float32(math.Sin(float64(ang))) * spread
				oy = R * (0.08 + 0.36*particleHash01(sk+3)) * a
				lobeScale = 0.62 + 0.28*particleHash01(sk+4)
			}
			buoyancy := (10.0 + R*0.24) * a
			rad := R * lobeScale * (0.46 + 0.68*float32(math.Sqrt(float64(a))))
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFireball,
				X: b.x + ox + windX*ageSec*6.0, Y: b.y + oy + buoyancy, Z: b.z + oz + windZ*ageSec*6.0,
				Radius: rad, Age: a, Seed: particleHash01(sk + 5),
				Spin:    particleHashSigned(sk+6) * (0.5 + 1.6*a),
				Opacity: 1.0, R: flashR, G: flashG, B: flashB,
			})
		}
	}

	// 5. 3D ballistic embers with analytic 1-bounce terrain restitution.
	baseEmbers := 4.0 + R*0.26
	if b.style == burstElectric {
		baseEmbers += 4.0
	}
	nEmbers := min(max(int(baseEmbers*density), 3), 38)
	const grav = float32(250.0)
	for k := 0; k < nEmbers; k++ {
		sk := b.seed + uint64(600+k*29)
		dur := min(max(0.28+R*0.007+0.32*particleHash01(sk), 0.26), 1.35)
		if ageSec >= dur {
			continue
		}
		a := ageSec / dur
		az := particleHash01(sk+1) * 2.0 * math.Pi
		elev := 0.22 + 1.12*particleHash01(sk+2)
		spd := (65.0 + R*1.65) * (0.55 + 0.75*particleHash01(sk+3))
		cosE := float32(math.Cos(float64(elev)))
		vx := float32(math.Cos(float64(az))) * cosE * spd
		vz := float32(math.Sin(float64(az))) * cosE * spd
		vy0 := float32(math.Sin(float64(elev))) * spd

		px := b.x + vx*ageSec
		pz := b.z + vz*ageSec
		py := b.y + vy0*ageSec - 0.5*grav*ageSec*ageSec
		cvx, cvy, cvz := vx, vy0-grav*ageSec, vz

		// Analytic terrain bounce when trajectory drops below groundY!
		if py < b.groundY && b.y >= b.groundY-0.5 {
			disc := vy0*vy0 + 2.0*grav*max(b.y-b.groundY, 0)
			tHit := (vy0 + float32(math.Sqrt(float64(disc)))) / grav
			if ageSec > tHit && tHit >= 0 {
				dt2 := ageSec - tHit
				hx := b.x + vx*tHit
				hz := b.z + vz*tHit
				vyImpact := grav*tHit - vy0
				vyBounce := vyImpact * 0.38
				cvx = vx * 0.70
				cvz = vz * 0.70
				px = hx + cvx*dt2
				pz = hz + cvz*dt2
				py = max(b.groundY, b.groundY+vyBounce*dt2-0.5*grav*dt2*dt2)
				cvy = vyBounce - grav*dt2
			}
		}

		tailDt := float32(0.036) * (1.0 - 0.45*a)
		er, eg, eb := float32(1.30), float32(0.82), float32(0.30)
		if b.style == burstElectric {
			er, eg, eb = 0.55, 1.12, 1.40
		}
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleEmber, Segment: true,
			X: px - cvx*tailDt, Y: py - cvy*tailDt, Z: pz - cvz*tailDt,
			EndX: px, EndY: py, EndZ: pz,
			Radius: min(max(1.1+R*0.014, 1.1), 2.8), Age: a, Seed: particleHash01(sk + 4),
			Opacity: 1.0, R: er, G: eg, B: eb,
		})
	}
	return dst
}

// evaluateNanolatheSegment3D emits the coherent carrier plasma filament and
// surface contact weld sparks for one active construction/reclaim/capture beam.
func (c *Client) evaluateNanolatheSegment3D(cur *frame.Frame, ev frame.EffectView, timeSec, density float32, dst []drawlist.Particle3D) []drawlist.Particle3D {
	if !ev.NanolatheGeometryKnown {
		return dst
	}
	if cur != nil && cur.Visibility.Valid {
		mode := uint8(0)
		if cur.Visibility.CoverageBytes {
			mode = ProjectileVisibilityModeBytes
		}
		local := cur.ViewingPlayer
		if !PointVisible(cur.Visibility, ev.X, ev.Y, ev.Z, mode, local) &&
			!PointVisible(cur.Visibility, ev.TargetX, ev.TargetY, ev.TargetZ, mode, local) {
			return dst
		}
	}
	sx := float32(ev.X.Raw()) / 65536.0
	sy := float32(ev.Y.Raw()) / 65536.0
	sz := float32(ev.Z.Raw()) / 65536.0
	tx := float32(ev.TargetX.Raw()) / 65536.0
	ty := float32(ev.TargetY.Raw()) / 65536.0
	tz := float32(ev.TargetZ.Raw()) / 65536.0

	// For reclaim/capture (`NanolatheBoxAtSource`), reverse segment orientation so
	// the travelling wave flows from target box back into the collector nozzle!
	beamStartX, beamStartY, beamStartZ := sx, sy, sz
	beamEndX, beamEndY, beamEndZ := tx, ty, tz
	weldX, weldY, weldZ := tx, ty, tz
	if ev.NanolatheBoxAtSource {
		weldX, weldY, weldZ = sx, sy, sz
	}

	builderSlot := ev.Source
	if ev.NanolatheBoxAtSource && ev.Target != 0 {
		builderSlot = ev.Target
	}
	meta := c.particles.lookupUnitOwner(builderSlot)
	rgb := c.resolveNanoRGB(meta.owner, meta.present, meta.ownerColor, meta.colorKnown, false)

	seedBase := uint64(ev.Source)<<24 ^ uint64(ev.Target)<<8 ^ uint64(ev.NanolatheIndex)
	wavePhase := float32(math.Mod(float64(timeSec*1.35+particleHash01(seedBase)), 1.0))

	// 1. Coherent carrier plasma filament.
	dst = append(dst, drawlist.Particle3D{
		Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleNanoBeam, Segment: true,
		X: beamStartX, Y: beamStartY, Z: beamStartZ,
		EndX: beamEndX, EndY: beamEndY, EndZ: beamEndZ,
		Radius: 3.4, Age: wavePhase, Seed: particleHash01(seedBase + 1),
		Opacity: 0.92, R: rgb[0], G: rgb[1], B: rgb[2],
	})

	// 2. Hot contact weld sparks dancing on the nanoframe surface!
	dx, dy, dz := beamStartX-weldX, beamStartY-weldY, beamStartZ-weldZ
	dLen := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
	nx, ny, nz := float32(0), float32(1), float32(0)
	if dLen > 1e-3 {
		nx, ny, nz = dx/dLen, max(dy/dLen, 0.25), dz/dLen
	}
	nSparks := min(max(int(6.0*density), 3), 12)
	for k := 0; k < nSparks; k++ {
		sk := seedBase + uint64(50+k*17)
		rate := 3.8 + 1.9*particleHash01(sk)
		phase := float32(math.Mod(float64(timeSec*rate+particleHash01(sk+1)), 1.0))
		dur := float32(0.22)
		dt := phase * dur
		spd := 28.0 + 44.0*particleHash01(sk+2)
		vx := (nx*0.55 + particleHashSigned(sk+3)*0.85) * spd
		vy := (ny*0.65 + 0.45 + 0.65*particleHash01(sk+4)) * spd
		vz := (nz*0.55 + particleHashSigned(sk+5)*0.85) * spd
		const sparkGrav = float32(190.0)
		px := weldX + vx*dt
		py := weldY + vy*dt - 0.5*sparkGrav*dt*dt
		pz := weldZ + vz*dt
		cvy := vy - sparkGrav*dt
		tail := float32(0.032) * (1.0 - 0.4*phase)
		// Hot white-gold shifted weld tint.
		sr := min(rgb[0]*0.65+0.55, 1.35)
		sg := min(rgb[1]*0.65+0.48, 1.35)
		sb := min(rgb[2]*0.65+0.32, 1.35)
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleNanoSpark, Segment: true,
			X: px - vx*tail, Y: py - cvy*tail, Z: pz - vz*tail,
			EndX: px, EndY: py, EndZ: pz,
			Radius: 1.35, Age: phase, Seed: particleHash01(sk + 6),
			Opacity: 0.95, R: sr, G: sg, B: sb,
		})
	}
	return dst
}

// evaluateStripParticle3D converts one visible StripView sub-record into smooth
// 3D procedural particle(s) with sub-tick velocity interpolation.
func (c *Client) evaluateStripParticle3D(sv frame.StripView, frac, windX, windZ, density float32, dst []drawlist.Particle3D) []drawlist.Particle3D {
	fam := c.stripViewParticleFamily(sv)
	if fam == drawlist.ParticleFamilyNone {
		return dst
	}
	id, vx, vy, vz, ageTicks := c.particles.matchStripPuff(sv)
	wx := float32(sv.X.Raw())/65536.0 + vx*(frac-1.0)
	wy := float32(sv.Y.Raw())/65536.0 + vy*(frac-1.0)
	wz := float32(sv.Z.Raw())/65536.0 + vz*(frac-1.0)
	if !c.interpolation {
		wx = float32(sv.X.Raw()) / 65536.0
		wy = float32(sv.Y.Raw()) / 65536.0
		wz = float32(sv.Z.Raw()) / 65536.0
	}
	seed := particleHash01(id)
	spinBase := particleHashSigned(id + 3)

	switch sv.Family {
	case frame.StripFamilyNano:
		meta := unitOwnerMeta{}
		rgb := c.resolveNanoRGB(meta.owner, false, sv.NanoOwnerColor, sv.NanoOwnerColorKnown, sv.NanoInfected)
		// If Authored mode has per-side overrides, inherit side RGB from the nearest active nano segment!
		if !sv.NanoInfected && c.effects.NanoColorMode == drawlist.NanoColorAuthored {
			for i := range c.particles.nanoSegs {
				seg := &c.particles.nanoSegs[i]
				dx, dy, dz := wx-seg.sx, wy-seg.sy, wz-seg.sz
				if dx*dx+dy*dy+dz*dz < 220*220 {
					rgb = seg.rgb
					if vx == 0 && vy == 0 && vz == 0 && seg.invLen > 0 {
						vx = seg.dx * seg.invLen * 6.5
						vy = seg.dy * seg.invLen * 6.5
						vz = seg.dz * seg.invLen * 6.5
					}
					break
				}
			}
		}
		if vx == 0 && vz == 0 {
			for i := range c.particles.nanoSegs {
				seg := &c.particles.nanoSegs[i]
				dx, dy, dz := wx-seg.sx, wy-seg.sy, wz-seg.sz
				if dx*dx+dy*dy+dz*dz < 220*220 && seg.invLen > 0 {
					vx = seg.dx * seg.invLen * 6.5
					vy = seg.dy * seg.invLen * 6.5
					vz = seg.dz * seg.invLen * 6.5
					break
				}
			}
		}
		opacity := float32(0.96)
		if c.nanoSubmerged(sv) {
			opacity = 0.52
		}
		age := min(max((ageTicks+frac)/18.0, 0.05), 0.92)
		spdSq := vx*vx + vy*vy + vz*vz
		if spdSq > 0.25 {
			tail := float32(0.62)
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleNanoMote, Segment: true,
				X: wx - vx*tail, Y: wy - vy*tail, Z: wz - vz*tail,
				EndX: wx + vx*0.25, EndY: wy + vy*0.25, EndZ: wz + vz*0.25,
				Radius: 2.35, Age: age, Seed: seed, Opacity: opacity,
				R: rgb[0], G: rgb[1], B: rgb[2],
			})
			if density >= 1.4 {
				mx, my, mz := wx-vx*0.5, wy-vy*0.5, wz-vz*0.5
				dst = append(dst, drawlist.Particle3D{
					Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleNanoMote, Segment: true,
					X: mx - vx*0.42, Y: my - vy*0.42, Z: mz - vz*0.42,
					EndX: mx + vx*0.18, EndY: my + vy*0.18, EndZ: mz + vz*0.18,
					Radius: 1.75, Age: age, Seed: particleHash01(id + 9), Opacity: opacity * 0.72,
					R: rgb[0], G: rgb[1], B: rgb[2],
				})
			}
		} else {
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleNanoMote,
				X: wx, Y: wy, Z: wz,
				Radius: 2.6, Age: age, Seed: seed, Opacity: opacity,
				R: rgb[0], G: rgb[1], B: rgb[2],
			})
		}

	case frame.StripFamilySprinkle:
		age := min(max((ageTicks+frac)/12.0, 0.05), 0.95)
		if vx == 0 && vz == 0 {
			ang := seed * 2.0 * math.Pi
			vx = float32(math.Cos(float64(ang))) * 3.5
			vz = float32(math.Sin(float64(ang))) * 3.5
		}
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleEmber, Segment: true,
			X: wx - vx*0.85, Y: wy - vy*0.85, Z: wz - vz*0.85,
			EndX: wx, EndY: wy, EndZ: wz,
			Radius: 1.5, Age: age, Seed: seed, Opacity: 0.95,
			R: 1.25, G: 0.85, B: 0.32,
		})

	case frame.StripFamilyVentSteam:
		age := min(max((float32(sv.Frame)+frac*0.5)/13.0, 0.04), 0.98)
		rad := 7.5 + 15.5*float32(math.Sqrt(float64(age)))
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilySmoke, Kind: drawlist.ParticleSteam,
			X: wx + windX*age*4.0, Y: wy + age*3.0, Z: wz + windZ*age*4.0,
			Radius: rad, Age: age, Seed: seed,
			Spin:    spinBase * (0.7 + 1.5*age),
			Opacity: 0.72, R: 0.94, G: 0.96, B: 1.0,
		})

	case frame.StripFamilySmokePuff:
		age := min(max((float32(sv.Frame)+frac*0.5)/12.5, 0.04), 0.98)
		rad := 5.8 + 11.8*float32(math.Sqrt(float64(age)))
		// Fresh puffs emitted by rockets/exhaust/burning wrecks carry subtle warm ember under-glow!
		warm := max(float32(0), 1.0-age*3.2) * 0.35
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilySmoke, Kind: drawlist.ParticleSmoke,
			X: wx + windX*age*3.0, Y: wy + age*2.0, Z: wz + windZ*age*3.0,
			Radius: rad, Age: age, Seed: seed,
			Spin:    spinBase * (0.6 + 1.8*age),
			Opacity: 0.80, R: warm * 1.1, G: warm * 0.48, B: warm * 0.14,
		})

	case frame.StripFamilyFlame, frame.StripFamilyFlameTrail:
		fade := float32(1.0)
		if sv.HasRemaining {
			fade = stripLightingFade(sv.Remaining)
		}
		age := min(max(1.0-fade*0.85+0.12*float32(sv.Frame%6)/6.0, 0.06), 0.94)
		rad := float32(8.5)
		if sv.Family == frame.StripFamilyFlame {
			rad = 11.5 + 5.5*age
		} else {
			rad = 6.5 + 3.5*age
		}
		dst = append(dst, drawlist.Particle3D{
			Family: drawlist.ParticleFamilySmoke, Kind: drawlist.ParticleFlame,
			X: wx, Y: wy, Z: wz,
			Radius: rad, Age: age, Seed: seed,
			Spin:    spinBase * (1.2 + 2.0*age),
			Opacity: 0.95, R: 1.22, G: 0.72, B: 0.24,
		})
	}
	return dst
}

// collectParticles3D populates c.s3d.particles for `--camera-3d` scenes.
func (c *Client) collectParticles3D(cur *frame.Frame, view *camera.View3D, options EffectDrawOptions) {
	if c == nil || cur == nil || view == nil || !c.anyModernParticles() {
		return
	}
	pf := &c.particles
	if !pf.valid {
		c.syncParticleField(cur)
	}
	c.observeEffectBursts(cur.Effects, options.BlastSize, cur.Tick)

	frac := c.presentationSubTick()
	windX, windZ := pf.interpolatedWind(frac)
	density := c.particleDensityScale()
	timeSec := (float32(cur.Tick%36000) + frac) * particleInvTickHz

	// 1. Active & lingering explosion / impact / water / muzzle bursts.
	if c.effects.ExplosionParticles {
		for i := range pf.bursts {
			b := pf.bursts[i]
			if cur.Tick < b.startTick || cur.Tick >= b.endTick {
				continue
			}
			if !sphereInFrustum3D(view, float64(b.x), float64(b.y), float64(b.z), float64(b.radius*2.2+48.0), c.width, c.height) {
				continue
			}
			ageSec := (float32(cur.Tick-b.startTick) + frac) * particleInvTickHz
			c.s3d.particles = c.evaluateBurst3D(b, ageSec, windX, windZ, density, c.s3d.particles)
		}
	}

	// 2. Effect-pool nanolathe segments, smoke effects, and mirrored strip fills.
	for i := range cur.Effects {
		ev := cur.Effects[i]
		if ev.Kind == frame.EventKindNanolathe.String() && ev.Strip == 6 {
			if c.effects.NanoParticles {
				wx := float64(ev.X.Raw()) / 65536.0
				wy := float64(ev.Y.Raw()) / 65536.0
				wz := float64(ev.Z.Raw()) / 65536.0
				tx := float64(ev.TargetX.Raw()) / 65536.0
				ty := float64(ev.TargetY.Raw()) / 65536.0
				tz := float64(ev.TargetZ.Raw()) / 65536.0
				if sphereInFrustum3D(view, 0.5*(wx+tx), 0.5*(wy+ty), 0.5*(wz+tz), 260.0, c.width, c.height) {
					c.s3d.particles = c.evaluateNanolatheSegment3D(cur, ev, timeSec, density, c.s3d.particles)
				}
			}
			continue
		}
		if ev.StripFill != 0 {
			fam := c.stripFillParticleFamily(ev.StripFill)
			if fam != drawlist.ParticleFamilyNone {
				wx := float32(ev.X.Raw()) / 65536.0
				wy := float32(ev.Y.Raw()) / 65536.0
				wz := float32(ev.Z.Raw()) / 65536.0
				if sphereInFrustum3D(view, float64(wx), float64(wy), float64(wz), 64.0, c.width, c.height) {
					kind := drawlist.ParticleEmber
					rgb := [3]float32{1.25, 0.85, 0.32}
					if fam == drawlist.ParticleFamilyNano {
						kind = drawlist.ParticleNanoMote
						rgb = c.resolveNanoRGB(0, false, 0, false, false)
					}
					c.s3d.particles = append(c.s3d.particles, drawlist.Particle3D{
						Family: fam, Kind: kind,
						X: wx, Y: wy, Z: wz,
						Radius: 2.5, Age: 0.35, Seed: particleHash01(burstIdentityKey(ev)),
						Opacity: 0.95, R: rgb[0], G: rgb[1], B: rgb[2],
					})
				}
			}
			continue
		}
		if c.effects.SmokeParticles && ev.ActiveA && classifyEffectParticleFamily(ev) == drawlist.ParticleFamilySmoke {
			wx := float32(ev.X.Raw()) / 65536.0
			wy := float32(ev.Y.Raw()) / 65536.0
			wz := float32(ev.Z.Raw()) / 65536.0
			if sphereInFrustum3D(view, float64(wx), float64(wy), float64(wz), 96.0, c.width, c.height) {
				dur := max(float32(ev.Lifetime), 16.0)
				age := min(max((float32(cur.Tick-ev.StartTick)+frac)/dur, 0.05), 0.96)
				c.s3d.particles = append(c.s3d.particles, drawlist.Particle3D{
					Family: drawlist.ParticleFamilySmoke, Kind: drawlist.ParticleSmoke,
					X: wx + windX*age*4.0, Y: wy + age*3.0, Z: wz + windZ*age*4.0,
					Radius: 7.5 + 12.0*float32(math.Sqrt(float64(age))), Age: age,
					Seed: particleHash01(burstIdentityKey(ev)), Opacity: 0.78,
				})
			}
		}
	}

	// 3. Committed strip particles + presentation-owned debris trails!
	mode := uint8(0)
	if cur.Visibility.CoverageBytes {
		mode = ProjectileVisibilityModeBytes
	}
	local := cur.ViewingPlayer
	collectRun := func(views []frame.StripView) {
		for i := range views {
			sv := views[i]
			if sv.Family != frame.StripFamilyVentSteam && cur.Visibility.Valid && !PointVisible(cur.Visibility, sv.X, sv.Y, sv.Z, mode, local) {
				continue
			}
			wx := float64(sv.X.Raw()) / 65536.0
			wy := float64(sv.Y.Raw()) / 65536.0
			wz := float64(sv.Z.Raw()) / 65536.0
			if !sphereInFrustum3D(view, wx, wy, wz, 96.0, c.width, c.height) {
				continue
			}
			c.s3d.particles = c.evaluateStripParticle3D(sv, frac, windX, windZ, density, c.s3d.particles)
		}
	}
	collectRun(cur.Strips)
	if len(c.debrisTrails.live) > 0 {
		s := &c.debrisTrails
		s.views = s.views[:0]
		for i := range s.live {
			s.views = s.live[i].AppendViews(cur.Tick, s.views)
		}
		collectRun(s.views)
	}
}

// projectParticle3DTo2D projects one 3D particle into Enhanced 2D orthographic
// record-space pixels, culling off-screen quads cleanly.
func (c *Client) appendProjectedParticle2D(p3 drawlist.Particle3D) {
	if c == nil || c.cam == nil {
		return
	}
	scale := float32(c.viewScale().Float())
	camX := float32(c.cam.X)
	camZ := float32(c.cam.Z)
	sx := (p3.X - camX) * scale
	sy := ((p3.Z - p3.Y*0.5) - camZ) * scale
	ex, ey := sx, sy
	if p3.Segment {
		ex = (p3.EndX - camX) * scale
		ey = ((p3.EndZ - p3.EndY*0.5) - camZ) * scale
	}
	rad := p3.Radius * scale
	if rad < 1.2 {
		rad = 1.2
	}
	pad := rad * 1.35
	minX := int32(min(sx, ex) - pad)
	maxX := int32(max(sx, ex) + pad + 1)
	minY := int32(min(sy, ey) - pad)
	maxY := int32(max(sy, ey) + pad + 1)
	if c.recordBoxOutside(minX, minY, maxX, maxY) {
		return
	}
	hasClip, clip := c.clipUISprite(false, drawlist.Rect{})
	c.particle2DArena = append(c.particle2DArena, drawlist.Particle2D{
		Family:  p3.Family,
		Kind:    p3.Kind,
		Segment: p3.Segment,
		X:       sx,
		Y:       sy,
		EndX:    ex,
		EndY:    ey,
		Radius:  rad,
		Age:     p3.Age,
		Seed:    p3.Seed,
		Spin:    p3.Spin,
		Opacity: p3.Opacity,
		R:       p3.R,
		G:       p3.G,
		B:       p3.B,
		HasClip: hasClip,
		Clip:    clip,
	})
}

// emitEffectParticles2D records barrier-ordered 2D procedural particles for
// DrawEffectViews (including lingering bursts whose primary GAF sequence ended
// on an earlier tick).
func (c *Client) emitEffectParticles2D(effects []frame.EffectView, options EffectDrawOptions) {
	if c == nil || c.cam == nil || !c.anyModernParticles() || c.cam.Is3D() {
		return
	}
	cur := options.LightingFrame
	tick := c.frameTick
	if cur != nil {
		tick = cur.Tick
		if !c.particles.valid {
			c.syncParticleField(cur)
		}
	}
	c.observeEffectBursts(effects, options.BlastSize, tick)

	off := len(c.particle2DArena)
	var scratch3D [64]drawlist.Particle3D
	frac := c.presentationSubTick()
	windX, windZ := c.particles.interpolatedWind(frac)
	density := c.particleDensityScale()
	timeSec := (float32(tick%36000) + frac) * particleInvTickHz

	// Determine which strip(s) this DrawEffectViews call represents so lingering
	// bursts emit at most once per strip barrier per composed frame.
	stripMask := uint16(0)
	for i := range effects {
		s := effects[i].Strip
		bit := uint16(1 << 10)
		if s >= 0 && int(s) < effectStripCount {
			bit = uint16(1) << uint(s)
		}
		stripMask |= bit
	}
	newStrips := stripMask &^ c.particles.emittedStripMask
	c.particles.emittedStripMask |= stripMask

	if c.effects.ExplosionParticles && newStrips != 0 {
		for i := range c.particles.bursts {
			b := c.particles.bursts[i]
			bit := uint16(1 << 10)
			if b.strip >= 0 && int(b.strip) < effectStripCount {
				bit = uint16(1) << uint(b.strip)
			}
			if newStrips&bit == 0 || tick < b.startTick || tick >= b.endTick {
				continue
			}
			ageSec := (float32(tick-b.startTick) + frac) * particleInvTickHz
			tmp := c.evaluateBurst3D(b, ageSec, windX, windZ, density, scratch3D[:0])
			for _, p3 := range tmp {
				c.appendProjectedParticle2D(p3)
			}
		}
	}

	for i := range effects {
		ev := effects[i]
		if ev.Kind == frame.EventKindNanolathe.String() && ev.Strip == 6 {
			if c.effects.NanoParticles {
				tmp := c.evaluateNanolatheSegment3D(cur, ev, timeSec, density, scratch3D[:0])
				for _, p3 := range tmp {
					c.appendProjectedParticle2D(p3)
				}
			}
			continue
		}
		if ev.StripFill != 0 {
			fam := c.stripFillParticleFamily(ev.StripFill)
			if fam != drawlist.ParticleFamilyNone {
				wx := float32(ev.X.Raw()) / 65536.0
				wy := float32(ev.Y.Raw()) / 65536.0
				wz := float32(ev.Z.Raw()) / 65536.0
				kind := drawlist.ParticleEmber
				rgb := [3]float32{1.25, 0.85, 0.32}
				if fam == drawlist.ParticleFamilyNano {
					kind = drawlist.ParticleNanoMote
					rgb = c.resolveNanoRGB(0, false, 0, false, false)
				}
				c.appendProjectedParticle2D(drawlist.Particle3D{
					Family: fam, Kind: kind,
					X: wx, Y: wy, Z: wz,
					Radius: 2.5, Age: 0.35, Seed: particleHash01(burstIdentityKey(ev)),
					Opacity: 0.95, R: rgb[0], G: rgb[1], B: rgb[2],
				})
			}
			continue
		}
		if c.effects.SmokeParticles && ev.ActiveA && classifyEffectParticleFamily(ev) == drawlist.ParticleFamilySmoke {
			wx := float32(ev.X.Raw()) / 65536.0
			wy := float32(ev.Y.Raw()) / 65536.0
			wz := float32(ev.Z.Raw()) / 65536.0
			dur := max(float32(ev.Lifetime), 16.0)
			age := min(max((float32(tick-ev.StartTick)+frac)/dur, 0.05), 0.96)
			c.appendProjectedParticle2D(drawlist.Particle3D{
				Family: drawlist.ParticleFamilySmoke, Kind: drawlist.ParticleSmoke,
				X: wx + windX*age*4.0, Y: wy + age*3.0, Z: wz + windZ*age*4.0,
				Radius: 7.5 + 12.0*float32(math.Sqrt(float64(age))), Age: age,
				Seed: particleHash01(burstIdentityKey(ev)), Opacity: 0.78,
			})
		}
	}
	c.emitParticles2D(off)
}

// emitLingeringStripBursts2D emits any remaining explosion bursts on `strip`
// (or `-1` for fixed pool) when cur.Effects on that strip is now empty.
func (c *Client) emitLingeringStripBursts2D(cur *frame.Frame, strip int8) {
	if c == nil || cur == nil || c.cam == nil || c.cam.Is3D() || !c.enhanced || !c.effects.ExplosionParticles {
		return
	}
	bit := uint16(1 << 10)
	if strip >= 0 && int(strip) < effectStripCount {
		bit = uint16(1) << uint(strip)
	}
	if c.particles.emittedStripMask&bit != 0 {
		return
	}
	c.particles.emittedStripMask |= bit
	if len(c.particles.bursts) == 0 {
		return
	}
	off := len(c.particle2DArena)
	var scratch3D [64]drawlist.Particle3D
	frac := c.presentationSubTick()
	windX, windZ := c.particles.interpolatedWind(frac)
	density := c.particleDensityScale()
	for i := range c.particles.bursts {
		b := c.particles.bursts[i]
		if b.strip != strip || cur.Tick < b.startTick || cur.Tick >= b.endTick {
			continue
		}
		ageSec := (float32(cur.Tick-b.startTick) + frac) * particleInvTickHz
		tmp := c.evaluateBurst3D(b, ageSec, windX, windZ, density, scratch3D[:0])
		for _, p3 := range tmp {
			c.appendProjectedParticle2D(p3)
		}
	}
	c.emitParticles2D(off)
}

func (c *Client) appendStripParticle2D(sv frame.StripView) {
	if c == nil || c.cam == nil || c.cam.Is3D() || !c.anyModernParticles() {
		return
	}
	var scratch3D [4]drawlist.Particle3D
	frac := c.presentationSubTick()
	windX, windZ := c.particles.interpolatedWind(frac)
	density := c.particleDensityScale()
	tmp := c.evaluateStripParticle3D(sv, frac, windX, windZ, density, scratch3D[:0])
	for _, p3 := range tmp {
		c.appendProjectedParticle2D(p3)
	}
}

// palettePlasmaRGB resolves a logical TA palette colour into HDR emissive plasma
// RGB, falling back to vibrant deterministic hues when a synthetic test client
// installs a zero-initialised palette table.
func (c *Client) palettePlasmaRGB(logical byte) [3]float32 {
	if c != nil && c.pal != nil {
		idx := c.paletteIndex(logical)
		r, g, b, _ := c.pal.RGBA(idx)
		if (r | g | b) != 0 {
			return srgbBytesToPlasma(r, g, b)
		}
	}
	switch {
	case logical == 12 || (logical >= 200 && logical <= 208) || logical == 252:
		return [3]float32{1.22, 0.24, 0.18} // crimson / red laser
	case logical == 10 || logical == 209 || logical == 211:
		return [3]float32{0.22, 1.18, 0.38} // emerald / green laser
	case logical == 14 || logical == 212 || logical == 232:
		return [3]float32{1.24, 0.96, 0.26} // golden-yellow laser
	case logical >= 216 && logical <= 230:
		return [3]float32{0.34, 0.84, 1.26} // azure / lightning cyan
	default:
		return [3]float32{0.46, 0.88, 1.22}
	}
}

func (c *Client) weaponGlowFactor3D() (coreScale, haloScale float32) {
	if c == nil {
		return 1.0, 1.0
	}
	g := float32(min(max(c.effects.WeaponGlowStrength, 0), 200)) / 100.0
	return 0.72 + 0.28*min(g, 1.4), g
}

func (c *Client) weaponParticleFamily3D() drawlist.ParticleFamily {
	if c.modernParticlesForFamily(drawlist.ParticleFamilyExplosion) {
		return drawlist.ParticleFamilyExplosion
	}
	return drawlist.ParticleFamilyNone
}

// isFeatureFireEvent3D reports whether a 3D feature is actively burning either
// via standing wildfire (`IsBurning`) or via a non-reclaim fire/death runtime
// sequence (`seqnameburn` / `seqnamedie` across vanilla and Core Contingency
// foliage banks), excluding reclaim animations.
func isFeatureFireEvent3D(f frame.FeatureView) bool {
	if f.IsBurning {
		return true
	}
	if !f.RuntimeLive || f.EventSeqName == "" {
		return false
	}
	ev := strings.ToLower(f.EventSeqName)
	if strings.Contains(ev, "reclam") {
		return false
	}
	if strings.Contains(ev, "burn") || strings.Contains(ev, "fire") || strings.Contains(ev, "flame") ||
		strings.Contains(ev, "boom") || strings.Contains(ev, "explod") {
		return true
	}
	// Standing 2D sprite foliage/props across vanilla TA and Core Contingency
	// (`trees`, `foliage`, `green`, `lush`, `jungle`, `pine`, etc.) author
	// pixelated fire/leaf-scatter death sequences (`seqnamedie`) with Height >= 8.
	if f.Filename != "" && (f.Height >= 8 || f.Reclaimable) && !f.Geothermal {
		return true
	}
	return false
}

// evaluateBurningFeature3D emits continuous 3D blackbody flame tongues,
// fire-underlit wind-drifted smoke plumes, and buoyant cinders across a burning
// map feature (`isFeatureFireEvent3D`), gated by line-of-sight so unseen fires
// in fog of war never leak light or smoke [I1][I4][I6].
func (c *Client) evaluateBurningFeature3D(cur *frame.Frame, f frame.FeatureView, wx, wy, wz float32, dst []drawlist.Particle3D) []drawlist.Particle3D {
	if c == nil || cur == nil || !isFeatureFireEvent3D(f) || !c.modernParticlesForFamily(drawlist.ParticleFamilySmoke) {
		return dst
	}
	if cur.Visibility.Valid && !SnapshotPointVisible(cur.Visibility, f.X, f.Y, f.Z, cur.ViewingPlayer) {
		return dst
	}
	frac := c.presentationSubTick()
	windX, windZ := c.particles.interpolatedWind(frac)
	density := c.particleDensityScale()
	timeSec := (float32(cur.Tick%36000) + frac) * particleInvTickHz

	spanX := max(float32(max(int(f.FootX), 1))*7.5, 9.0)
	spanZ := max(float32(max(int(f.FootZ), 1))*7.5, 9.0)
	featH := max(float32(max(int(f.Height), 12))*1.15, 18.0)
	baseSeed := particleHash64(uint64(uint32(f.CX))*0x9e3779b1 ^ uint64(uint32(f.CZ))*0x85ebca77 ^ f.InstanceID)

	// Hot incandescent hearth glow at the base of the burning trunk/foliage.
	flicker := 0.82 + 0.18*float32(math.Sin(float64(timeSec*9.5)+float64(particleHash01(baseSeed)*6.28)))
	dst = append(dst, drawlist.Particle3D{
		Family:  drawlist.ParticleFamilySmoke,
		Kind:    drawlist.ParticleFlash,
		X:       wx,
		Y:       wy + featH*0.24,
		Z:       wz,
		Radius:  max(spanX, spanZ)*0.95 + 6.0,
		Age:     0.22,
		Seed:    particleHash01(baseSeed),
		Opacity: 0.72 * flicker,
		R:       1.28, G: 0.68, B: 0.20,
	})

	// 1. Multi-tongue volumetric 3D blackbody flames licking up the trunk & canopy.
	flameCount := 4
	if density >= 1.4 {
		flameCount = 5
	}
	for k := 0; k < flameCount; k++ {
		sk := baseSeed + uint64(k)*0x517cc1b727220a95
		phase := float32(math.Mod(float64(timeSec*(0.76+0.16*particleHash01(sk+1))+particleHash01(sk+2)), 1.0))
		ox := particleHashSigned(sk+3) * spanX * 0.42
		oz := particleHashSigned(sk+4) * spanZ * 0.42
		rise := (0.12 + 0.58*phase) * featH
		sway := float32(math.Sin(float64(timeSec*4.2+float32(k)*1.7))) * 2.2
		rad := max(spanX, spanZ)*(0.78-0.22*phase) + 6.0
		age := 0.04 + 0.52*phase
		dst = append(dst, drawlist.Particle3D{
			Family:  drawlist.ParticleFamilySmoke,
			Kind:    drawlist.ParticleFlame,
			X:       wx + ox + sway + windX*phase*3.2,
			Y:       wy + rise,
			Z:       wz + oz + windZ*phase*3.2,
			Radius:  rad,
			Age:     age,
			Seed:    particleHash01(sk + 5),
			Spin:    particleHashSigned(sk+6) * (0.9 + 1.4*phase),
			Opacity: 0.96,
			R:       1.32, G: 0.82, B: 0.28,
		})
	}

	// 2. Rising sun-lit dark smoke column with warm firelight under-illumination.
	smokeCount := 3
	if density >= 1.35 {
		smokeCount = 4
	}
	for k := 0; k < smokeCount; k++ {
		sk := baseSeed + 0x9e3779b97f4a7c15 + uint64(k)*0x94d049bb133111eb
		age := float32(math.Mod(float64(timeSec*(0.30+0.07*particleHash01(sk+1))+float32(k)/float32(smokeCount)+particleHash01(sk+2)*0.2), 1.0))
		ox := particleHashSigned(sk+3) * spanX * 0.35
		oz := particleHashSigned(sk+4) * spanZ * 0.35
		rise := featH*0.52 + age*(featH*0.95+34.0)
		drift := age * 26.0
		rad := 8.5 + 18.0*float32(math.Sqrt(float64(age)))
		warm := max(float32(0), 1.0-age*1.65) * 0.62
		dst = append(dst, drawlist.Particle3D{
			Family:  drawlist.ParticleFamilySmoke,
			Kind:    drawlist.ParticleSmoke,
			X:       wx + ox + windX*drift,
			Y:       wy + rise,
			Z:       wz + oz + windZ*drift,
			Radius:  rad,
			Age:     min(max(age, 0.05), 0.97),
			Seed:    particleHash01(sk + 5),
			Spin:    particleHashSigned(sk+6) * (0.6 + 1.8*age),
			Opacity: 0.78,
			R:       warm * 1.18, G: warm * 0.46, B: warm * 0.12,
		})
	}

	// 3. Buoyant spiraling wildfire cinders.
	emberCount := max(2, int(2.5*density+0.5))
	for k := 0; k < emberCount; k++ {
		sk := baseSeed + 0xd1b54a32d192ed03 + uint64(k)*0xbf58476d1ce4e5b9
		age := float32(math.Mod(float64(timeSec*(0.85+0.25*particleHash01(sk+1))+particleHash01(sk+2)), 1.0))
		ang := timeSec*3.4 + particleHash01(sk+3)*2.0*math.Pi
		spiralR := (3.5 + spanX*0.38) * (0.4 + 0.7*age)
		ex := wx + float32(math.Cos(float64(ang)))*spiralR + windX*age*14.0
		ey := wy + featH*0.30 + age*(featH*0.95+24.0)
		ez := wz + float32(math.Sin(float64(ang)))*spiralR + windZ*age*14.0
		vx := -float32(math.Sin(float64(ang)))*1.8 + windX*0.8
		vy := float32(3.6)
		vz := float32(math.Cos(float64(ang)))*1.8 + windZ*0.8
		dst = append(dst, drawlist.Particle3D{
			Family:  drawlist.ParticleFamilySmoke,
			Kind:    drawlist.ParticleEmber,
			Segment: true,
			X:       ex - vx*0.75, Y: ey - vy*0.75, Z: ez - vz*0.75,
			EndX: ex, EndY: ey, EndZ: ez,
			Radius:  1.45,
			Age:     age * 0.92,
			Seed:    particleHash01(sk + 4),
			Opacity: 0.92,
			R:       1.28, G: 0.78, B: 0.24,
		})
	}
	return dst
}

func projectileTravelDir3D(pv frame.ProjectileView) (dx, dy, dz, speed float32) {
	vx := float32(pv.VX.Raw()) / 65536.0
	vy := float32(pv.VY.Raw()) / 65536.0
	vz := float32(pv.VZ.Raw()) / 65536.0
	spdSq := vx*vx + vy*vy + vz*vz
	if spdSq > 1e-4 {
		spd := float32(math.Sqrt(float64(spdSq)))
		inv := 1.0 / spd
		return vx * inv, vy * inv, vz * inv, spd
	}
	yawRad := float64(pv.Yaw) * (2.0 * math.Pi / 65536.0)
	return float32(-math.Sin(yawRad)), 0, float32(-math.Cos(yawRad)), 6.0
}

// evaluateProjectile3D emits procedural 3D weapon visuals (collimated HDR laser
// beams, jagged electric lightning arcs, velocity-tapered plasma/EMG shells,
// billowing flamethrower tongues, Commander D-Gun singularities, rocket motor
// exhaust flares, and soft ground shadows) in `--camera-3d` [I1][I4][I6].
func (c *Client) evaluateProjectile3D(cur *frame.Frame, d presentationrender.ProjectileDraw, pv frame.ProjectileView, dst []drawlist.Particle3D) []drawlist.Particle3D {
	if c == nil || cur == nil || !c.modernParticlesForFamily(drawlist.ParticleFamilyExplosion) {
		return dst
	}
	frac := c.presentationSubTick()
	timeSec := (float32(cur.Tick%36000) + frac) * particleInvTickHz
	coreScale, haloScale := c.weaponGlowFactor3D()
	pSeed := particleHash64(uint64(pv.Handle)*0x9e3779b97f4a7c15 ^ pv.PresentationID ^ (uint64(pv.CreationTick) << 16))
	seed01 := particleHash01(pSeed)

	wx := float32(pv.X.Raw()) / 65536.0
	wy := float32(pv.Y.Raw()) / 65536.0
	wz := float32(pv.Z.Raw()) / 65536.0

	appendGroundShadow := func(rad, opacity float32) {
		if !pv.FloorHeightValid {
			return
		}
		floorY := float32(pv.FloorHeight) + 0.55
		op := opacity
		if c.terrain != nil && float32(pv.FloorHeight) < float32(c.terrain.SeaLevel) {
			op *= 0.45
		}
		dst = append(dst, drawlist.Particle3D{
			Family:       drawlist.ParticleFamilyExplosion,
			Kind:         drawlist.ParticleShadowDisc,
			PlaneAligned: true,
			X:            wx, Y: floorY, Z: wz,
			Radius:  rad,
			Opacity: op,
		})
	}

	switch d.RenderType {
	case presentationrender.RenderTypeBeam:
		tx := float32(pv.TailX.Raw()) / 65536.0
		ty := float32(pv.TailY.Raw()) / 65536.0
		tz := float32(pv.TailZ.Raw()) / 65536.0
		coreRGB := c.palettePlasmaRGB(indexedColor(d.Color))
		sheathRGB := coreRGB
		if pv.HasSecondaryColor && d.Color2 > 0 {
			sec := c.palettePlasmaRGB(indexedColor(d.Color2))
			sheathRGB = [3]float32{
				0.42*coreRGB[0] + 0.58*sec[0],
				0.42*coreRGB[1] + 0.58*sec[1],
				0.42*coreRGB[2] + 0.58*sec[2],
			}
		}
		phaseAge := float32(math.Mod(float64(timeSec*1.5), 1.0))
		if haloScale > 0.04 {
			dst = append(dst, drawlist.Particle3D{
				Family:  drawlist.ParticleFamilyExplosion,
				Kind:    drawlist.ParticleLaserBeam,
				Segment: true,
				X:       tx, Y: ty, Z: tz,
				EndX: wx, EndY: wy, EndZ: wz,
				Radius:  4.4,
				Age:     phaseAge,
				Seed:    seed01,
				Opacity: min(0.74*haloScale, 1.0),
				R:       sheathRGB[0], G: sheathRGB[1], B: sheathRGB[2],
			})
		}
		dst = append(dst, drawlist.Particle3D{
			Family:  drawlist.ParticleFamilyExplosion,
			Kind:    drawlist.ParticleLaserBeam,
			Segment: true,
			X:       tx, Y: ty, Z: tz,
			EndX: wx, EndY: wy, EndZ: wz,
			Radius:  2.15,
			Age:     phaseAge,
			Seed:    seed01,
			Opacity: min(1.0*coreScale, 1.0),
			R:       coreRGB[0], G: coreRGB[1], B: coreRGB[2],
		})
		if haloScale > 0.05 {
			flareOp := min(0.82*haloScale, 1.0)
			dst = append(dst,
				drawlist.Particle3D{
					Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
					X: wx, Y: wy, Z: wz,
					Radius: 5.8, Age: 0.14, Seed: seed01, Opacity: flareOp,
					R: coreRGB[0], G: coreRGB[1], B: coreRGB[2],
				},
				drawlist.Particle3D{
					Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
					X: tx, Y: ty, Z: tz,
					Radius: 4.0, Age: 0.26, Seed: particleHash01(pSeed + 3), Opacity: flareOp * 0.65,
					R: sheathRGB[0], G: sheathRGB[1], B: sheathRGB[2],
				},
			)
		}

	case presentationrender.RenderTypeSegmented:
		arcRGB := c.palettePlasmaRGB(indexedColor(d.Color))
		phaseAge := float32(math.Mod(float64(timeSec*2.4), 1.0))
		emitArcPass := func(segs []presentationrender.ProjectilePoint, rad, op float32, salt uint64) {
			for k := 1; k < len(segs); k++ {
				a, b := segs[k-1], segs[k]
				ax, ay, az := float32(a.X.Raw())/65536.0, float32(a.Y.Raw())/65536.0, float32(a.Z.Raw())/65536.0
				bx, by, bz := float32(b.X.Raw())/65536.0, float32(b.Y.Raw())/65536.0, float32(b.Z.Raw())/65536.0
				dst = append(dst, drawlist.Particle3D{
					Family:  drawlist.ParticleFamilyExplosion,
					Kind:    drawlist.ParticleLightningArc,
					Segment: true,
					X:       ax, Y: ay, Z: az,
					EndX: bx, EndY: by, EndZ: bz,
					Radius:  rad,
					Age:     phaseAge,
					Seed:    particleHash01(pSeed + salt + uint64(k)*17),
					Opacity: op,
					R:       arcRGB[0], G: arcRGB[1], B: arcRGB[2],
				})
			}
		}
		emitArcPass(d.Segments, 3.1, min(1.0*coreScale, 1.0), 101)
		emitArcPass(d.Segments2, 2.15, min(0.80*coreScale, 1.0), 307)
		if haloScale > 0.05 && len(d.Segments) > 0 {
			s0 := d.Segments[0]
			sn := d.Segments[len(d.Segments)-1]
			flareOp := min(0.86*haloScale, 1.0)
			dst = append(dst,
				drawlist.Particle3D{
					Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
					X: float32(sn.X.Raw()) / 65536.0, Y: float32(sn.Y.Raw()) / 65536.0, Z: float32(sn.Z.Raw()) / 65536.0,
					Radius: 7.4, Age: 0.10, Seed: seed01, Opacity: flareOp,
					R: arcRGB[0], G: arcRGB[1], B: arcRGB[2],
				},
				drawlist.Particle3D{
					Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
					X: float32(s0.X.Raw()) / 65536.0, Y: float32(s0.Y.Raw()) / 65536.0, Z: float32(s0.Z.Raw()) / 65536.0,
					Radius: 5.2, Age: 0.20, Seed: particleHash01(pSeed + 19), Opacity: flareOp * 0.72,
					R: arcRGB[0], G: arcRGB[1], B: arcRGB[2],
				},
			)
		}

	case presentationrender.RenderTypeSelectorGAF:
		dx, dy, dz, spd := projectileTravelDir3D(pv)
		rgb := [3]float32{1.24, 0.70, 0.22}
		rad := float32(4.6)
		wakeLen := min(max(spd*1.35, 9.5), 16.0)
		shadowRad := float32(6.5)
		superShell := false
		switch d.Selector {
		case 1, 4: // plasmasm (EMG / fast light energy bolt)
			rgb = [3]float32{1.26, 0.96, 0.30}
			rad = 3.5
			wakeLen = min(max(spd*1.15, 8.0), 13.0)
			shadowRad = 4.8
		case 2: // plasmamd (medium/heavy plasma cannon)
			rgb = [3]float32{1.26, 0.62, 0.18}
			rad = 5.8
			wakeLen = min(max(spd*1.45, 12.0), 19.0)
			shadowRad = 8.0
		case 3: // ultrashell (Big Bertha / Intimidator / Vulcan super-shell)
			rgb = [3]float32{1.30, 0.54, 0.16}
			rad = 8.4
			wakeLen = min(max(spd*1.65, 16.0), 26.0)
			shadowRad = 11.0
			superShell = true
		}
		if pv.HasPrimaryColor && pv.PrimaryColor != 0 {
			authored := c.palettePlasmaRGB(pv.PrimaryColor)
			rgb = [3]float32{0.65*rgb[0] + 0.35*authored[0], 0.65*rgb[1] + 0.35*authored[1], 0.65*rgb[2] + 0.35*authored[2]}
		}
		appendGroundShadow(shadowRad, 0.85)
		phaseAge := float32(math.Mod(float64(timeSec*2.0+seed01), 1.0))
		dst = append(dst, drawlist.Particle3D{
			Family:  drawlist.ParticleFamilyExplosion,
			Kind:    drawlist.ParticlePlasmaBolt,
			Segment: true,
			X:       wx - dx*wakeLen, Y: wy - dy*wakeLen, Z: wz - dz*wakeLen,
			EndX: wx + dx*(rad*0.25), EndY: wy + dy*(rad*0.25), EndZ: wz + dz*(rad*0.25),
			Radius:  rad,
			Age:     phaseAge,
			Seed:    seed01,
			Opacity: min(1.0*coreScale, 1.0),
			R:       rgb[0], G: rgb[1], B: rgb[2],
		})
		if haloScale > 0.05 {
			flashR := rad * 1.45
			if superShell {
				flashR = rad * 1.75
			}
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFlash,
				X: wx, Y: wy, Z: wz,
				Radius: flashR, Age: 0.18, Seed: seed01, Opacity: min(0.76*haloScale, 1.0),
				R: rgb[0], G: rgb[1], B: rgb[2],
			})
		}
		if superShell || d.Selector == 2 {
			sx := wx - dx*(wakeLen*0.72) + particleHashSigned(pSeed+11)*2.4
			sy := wy - dy*(wakeLen*0.72) + particleHashSigned(pSeed+12)*2.4
			sz := wz - dz*(wakeLen*0.72) + particleHashSigned(pSeed+13)*2.4
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleEmber, Segment: true,
				X: sx - dx*5.0, Y: sy - dy*5.0, Z: sz - dz*5.0,
				EndX: sx, EndY: sy, EndZ: sz,
				Radius: 1.6, Age: 0.25, Seed: particleHash01(pSeed + 14), Opacity: 0.90,
				R: 1.28, G: 0.78, B: 0.24,
			})
		}

	case presentationrender.RenderTypeLifetimeGAF:
		// Pyro / flamethrower stream: expanding turbulent 3D blackbody flame jet + smoke wisp.
		dx, dy, dz, _ := projectileTravelDir3D(pv)
		life := max(float32(pv.Lifetime), 1.0)
		elapsed := float32(0)
		if cur.Tick >= pv.CreationTick {
			elapsed = float32(cur.Tick-pv.CreationTick) + frac
		}
		lifeFrac := min(max(elapsed/life, 0.0), 1.0)
		rad := 5.5 + 14.0*lifeFrac
		age := 0.06 + 0.78*lifeFrac
		dst = append(dst,
			drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion,
				Kind:   drawlist.ParticleFlame,
				X:      wx, Y: wy, Z: wz,
				Radius:  rad,
				Age:     age,
				Seed:    seed01,
				Spin:    particleHashSigned(pSeed+5) * (1.2 + 2.2*lifeFrac),
				Opacity: 0.96,
				R:       1.28, G: 0.76, B: 0.26,
			},
			drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion,
				Kind:   drawlist.ParticleFlame,
				X:      wx - dx*rad*0.48, Y: wy - dy*rad*0.48, Z: wz - dz*rad*0.48,
				Radius:  rad * 0.76,
				Age:     min(age+0.12, 0.94),
				Seed:    particleHash01(pSeed + 7),
				Spin:    -particleHashSigned(pSeed+8) * (1.0 + 1.8*lifeFrac),
				Opacity: 0.82,
				R:       1.24, G: 0.68, B: 0.22,
			},
		)
		if lifeFrac > 0.40 && c.modernParticlesForFamily(drawlist.ParticleFamilySmoke) {
			smokeAge := min(max((lifeFrac-0.40)/0.60, 0.08), 0.94)
			warm := (1.0 - smokeAge) * 0.55
			dst = append(dst, drawlist.Particle3D{
				Family: drawlist.ParticleFamilySmoke,
				Kind:   drawlist.ParticleSmoke,
				X:      wx - dx*4.0, Y: wy + 3.5 + smokeAge*7.0, Z: wz - dz*4.0,
				Radius:  8.5 + 11.0*smokeAge,
				Age:     smokeAge,
				Seed:    particleHash01(pSeed + 21),
				Spin:    particleHashSigned(pSeed+22) * 1.4,
				Opacity: 0.58,
				R:       warm * 1.15, G: warm * 0.45, B: warm * 0.12,
			})
		}

	case presentationrender.RenderTypeGlobalGAF:
		// Commander Disintegrator (D-Gun): unstable dark-plasma singularity + crackling electric arcs!
		appendGroundShadow(11.0, 0.95)
		spinAng := float64(timeSec*7.5) + float64(seed01)*2.0*math.Pi
		dst = append(dst,
			drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion,
				Kind:   drawlist.ParticleFireball,
				X:      wx, Y: wy, Z: wz,
				Radius:  10.5,
				Age:     0.16,
				Seed:    seed01,
				Spin:    float32(spinAng * 0.4),
				Opacity: 0.98,
				R:       1.22, G: 0.48, B: 1.18,
			},
			drawlist.Particle3D{
				Family: drawlist.ParticleFamilyExplosion,
				Kind:   drawlist.ParticleFlash,
				X:      wx, Y: wy, Z: wz,
				Radius:  15.5,
				Age:     0.08,
				Seed:    particleHash01(pSeed + 2),
				Opacity: min(0.92*max(haloScale, 0.4), 1.0),
				R:       0.86, G: 0.68, B: 1.35,
			},
		)
		for k := 0; k < 3; k++ {
			a := spinAng + float64(k)*(2.0*math.Pi/3.0)
			reach := float32(13.5)
			ex := wx + float32(math.Cos(a))*reach
			ey := wy + float32(math.Sin(a*1.3))*6.5
			ez := wz + float32(math.Sin(a))*reach
			dst = append(dst, drawlist.Particle3D{
				Family:  drawlist.ParticleFamilyExplosion,
				Kind:    drawlist.ParticleLightningArc,
				Segment: true,
				X:       wx, Y: wy, Z: wz,
				EndX: ex, EndY: ey, EndZ: ez,
				Radius:  2.2,
				Age:     float32(math.Mod(float64(timeSec*3.0), 1.0)),
				Seed:    particleHash01(pSeed + 30 + uint64(k)),
				Opacity: 0.92,
				R:       0.78, G: 0.86, B: 1.35,
			})
		}

	case presentationrender.RenderTypeBaseSpriteModel, presentationrender.RenderTypeBaseModelDistinct, presentationrender.RenderTypeRecordOrientation:
		appendGroundShadow(6.2, 0.82)
		powered := (pv.SecondaryModel != "" && cur.Tick < pv.SecondaryModelUntil) ||
			(pv.SmokeTrail && (pv.ExpiryTick == 0 || cur.Tick < pv.ExpiryTick))
		if powered {
			dx, dy, dz, _ := projectileTravelDir3D(pv)
			nozzleX := wx - dx*6.5
			nozzleY := wy - dy*6.5
			nozzleZ := wz - dz*6.5
			dst = append(dst,
				drawlist.Particle3D{
					Family:  drawlist.ParticleFamilyExplosion,
					Kind:    drawlist.ParticlePlasmaBolt,
					Segment: true,
					X:       nozzleX - dx*11.0, Y: nozzleY - dy*11.0, Z: nozzleZ - dz*11.0,
					EndX: nozzleX + dx*1.5, EndY: nozzleY + dy*1.5, EndZ: nozzleZ + dz*1.5,
					Radius:  2.85,
					Age:     float32(math.Mod(float64(timeSec*3.2+seed01), 1.0)),
					Seed:    seed01,
					Opacity: min(0.96*coreScale, 1.0),
					R:       1.28, G: 0.78, B: 0.28,
				},
				drawlist.Particle3D{
					Family: drawlist.ParticleFamilyExplosion,
					Kind:   drawlist.ParticleFlash,
					X:      nozzleX, Y: nozzleY, Z: nozzleZ,
					Radius:  5.4,
					Age:     0.12,
					Seed:    seed01,
					Opacity: min(0.84*max(haloScale, 0.35), 1.0),
					R:       1.30, G: 0.88, B: 0.42,
				},
			)
		}
	}
	return dst
}
