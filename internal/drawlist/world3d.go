package drawlist

import (
	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

// Vertex3D is one 3D world-space corner (in map-pixel units) of a 3DO model
// face or projected shadow polygon.
type Vertex3D struct {
	X, Y, Z float32
	U, V    float32
	Shade   float32
}

// Face3D is one 3D polygon referencing Verts[VertStart : VertStart+VertCount].
type Face3D struct {
	VertStart int32
	VertCount int32
	Texture   *formats.GAFFrame
	Color     uint8
	Opacity   float32
	Shadow    bool
	NoCull    bool
	TieOrder  int32
}

// Billboard3D is a 3D sprite or ground decal (features, explosions, smoke,
// muzzle flashes, nanolathe particles) placed in map-pixel world coordinates.
type Billboard3D struct {
	Frame            *formats.GAFFrame
	X, Y, Z          float32
	Width, Height    float32
	OffsetX, OffsetY float32
	Kind             BlitKind
	LightRow         uint8
	Color            uint8
	Trans            bool
	GroundDecal      bool
	CharAmount       float32 // [0..1] scorched charcoal/ember darkening for burning 3D features
	ParticleFamily   ParticleFamily
}

// Line3D is a 3D world-space segment (lasers, beams, selection quads, range/order lines).
type Line3D struct {
	X0, Y0, Z0     float32
	X1, Y1, Z1     float32
	Width          float32
	Color          uint8
	Opacity        float32
	ParticleFamily ParticleFamily
}

// Scene3D is the experimental full-3D world packet recorded when Camera.Is3D()
// is active. It carries only immutable content pointers and detached per-frame
// slices; Clone deep-copies all slices so retained lists never alias scratch [I6].
type Scene3D struct {
	Terrain *world.Terrain
	Detail  [][DetailTilePixels]byte
	Water   WaterSurface
	View    camera.View3D

	FogCh0     []uint8
	FogCh1     []uint8
	FogW, FogH int32
	FogOriginX int32
	FogOriginZ int32
	FogValid   bool

	Verts      []Vertex3D
	Faces      []Face3D
	Billboards []Billboard3D
	Lines      []Line3D
	Particles  []Particle3D
}

// Clone deep-copies mutable per-frame slices while sharing immutable assets.
func (s Scene3D) Clone() Scene3D {
	out := s
	out.FogCh0 = append([]uint8(nil), s.FogCh0...)
	out.FogCh1 = append([]uint8(nil), s.FogCh1...)
	out.Verts = append([]Vertex3D(nil), s.Verts...)
	out.Faces = append([]Face3D(nil), s.Faces...)
	out.Billboards = append([]Billboard3D(nil), s.Billboards...)
	out.Lines = append([]Line3D(nil), s.Lines...)
	out.Particles = append([]Particle3D(nil), s.Particles...)
	return out
}

// Scene3DSink is the optional interface implemented by GPU executors that
// render Scene3D packets.
type Scene3DSink interface {
	Scene3D(Scene3D)
}
