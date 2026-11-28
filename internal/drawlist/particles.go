package drawlist

// ParticleFamily classifies which player switch owns a particle or classic
// fallback sprite/fill so the GPU executor can switch or split-compare each
// family independently at replay time without re-recording the frame.
type ParticleFamily uint8

const (
	ParticleFamilyNone ParticleFamily = iota
	ParticleFamilyExplosion
	ParticleFamilySmoke
	ParticleFamilyNano
)

// ParticleKind selects the procedural Kage shader branch for one particle quad.
type ParticleKind uint8

const (
	ParticleFireball ParticleKind = iota
	ParticleFlash
	ParticleShockwave
	ParticleEmber
	ParticleSmoke
	ParticleSteam
	ParticleFlame
	ParticleNanoBeam
	ParticleNanoMote
	ParticleNanoSpark
	ParticleLaserBeam
	ParticleLightningArc
	ParticlePlasmaBolt
	ParticleShadowDisc
)

// NanoColorMode selects how nanolathe plasma streams and weld sparks pick their
// emissive colour.
const (
	NanoColorAuthored uint8 = 0
	NanoColorGreen    uint8 = 1
	NanoColorTeam     uint8 = 2
)

// Particle3D is one procedural 3D particle quad in map-pixel world coordinates
// recorded on Scene3D. All fields are plain scalars so Scene3D.Clone copies the
// slice by value [I6].
type Particle3D struct {
	Family           ParticleFamily
	Kind             ParticleKind
	PlaneAligned     bool    // horizontal ground-aligned quad (shockwave ring)
	Segment          bool    // capsule ribbon spanning (X,Y,Z) -> (EndX,EndY,EndZ)
	X, Y, Z          float32 // world centre, or segment start when Segment is true
	EndX, EndY, EndZ float32 // segment end when Segment is true
	Radius           float32 // world-space radius, or ribbon half-width when Segment is true
	Age              float32 // normalized [0..1] lifecycle progress
	Seed             float32 // deterministic [0..1] noise phase
	Spin             float32 // billboard rotation in radians
	Opacity          float32 // density / alpha multiplier
	R, G, B          float32 // primary tint / plasma / under-light RGB in [0..1.5]
}

// Particle2D is one procedural 2D particle quad in record-space pixels emitted
// at its strip barrier on List.
type Particle2D struct {
	Family     ParticleFamily
	Kind       ParticleKind
	Segment    bool    // capsule ribbon spanning (X,Y) -> (EndX,EndY)
	X, Y       float32 // record-space centre, or segment start
	EndX, EndY float32 // record-space segment end
	Radius     float32 // record-space radius or half-width
	Age        float32
	Seed       float32
	Spin       float32
	Opacity    float32
	R, G, B    float32
	HasClip    bool
	Clip       Rect
}

// Particles2D is a barrier-ordered batch of 2D procedural particles.
type Particles2D struct {
	Items []Particle2D
}

// Particles2DSink is the optional executor hook for procedural 2D particles.
// The classic software executor omits it and continues replaying recorded
// GAF sprites and solid fills unchanged.
type Particles2DSink interface {
	Particles2D(Particles2D)
}
