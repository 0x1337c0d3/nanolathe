package client

import (
	"math"
	"slices"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/hud"
	presentationrender "github.com/nanolathe-gg/nanolathe/internal/render"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

// BuildGhost3D describes the armed build-placement preview in 3D mode.
// Presentation-only; never enters simulation state [I6].
type BuildGhost3D struct {
	Active       bool
	Model        string
	CellX, CellZ int32
	FootX, FootZ int32
	SiteH        int32
	Heading      uint16
	Legal        bool
	NeedsClear   bool
	WeaponRadii  [3]int32
	RadarRadius  int32
	SonarRadius  int32
	BuildRadius  int32
}

// QueuedSite3D describes a Shift-queued mobile build order's footprint and
// 3DO model for 3D hologram preview.
type QueuedSite3D struct {
	Model        string
	CellX, CellZ int32
	FootX, FootZ int32
	SiteH        int32
	Heading      uint16
}

// UnitRange3D describes terrain-draped 3D sensor/weapon/build range rings
// around a selected or hovered unit.
type UnitRange3D struct {
	X, Y, Z     numeric.Fixed
	WeaponRadii [3]int32
	RadarRadius int32
	SonarRadius int32
	JamRadius   int32
	BuildRadius int32
}

// Overlay3DState bundles host-owned 3D world overlays (build placement ghost,
// Shift-queued build holograms, and terrain-draped range rings).
type Overlay3DState struct {
	Ghost       BuildGhost3D
	QueuedSites []QueuedSite3D
	Ranges      []UnitRange3D
}

// SetOverlay3D updates the presentation-only 3D world overlay state on the host
// goroutine, bumping pausedWorldRevision and Epoch only when changed.
func (c *Client) SetOverlay3D(next Overlay3DState) {
	if c == nil {
		return
	}
	if c.overlay3D.Ghost == next.Ghost &&
		slices.Equal(c.overlay3D.QueuedSites, next.QueuedSites) &&
		slices.Equal(c.overlay3D.Ranges, next.Ranges) {
		return
	}
	c.overlay3D.Ghost = next.Ghost
	c.overlay3D.QueuedSites = append(c.overlay3D.QueuedSites[:0], next.QueuedSites...)
	c.overlay3D.Ranges = append(c.overlay3D.Ranges[:0], next.Ranges...)
	c.pausedWorldRevision++
	c.BumpPresentationEpoch()
}

func (c *Client) collectOverlay3D(cur *frame.Frame, view *camera.View3D) {
	if c == nil || c.terrain == nil {
		return
	}
	ov := &c.overlay3D

	// 1. Shift-queued build-site 3DO holograms + terrain-draped footprint quads.
	if len(ov.QueuedSites) > 0 {
		queueCol := c.GUIColor(hud.GhostColorLegal)
		for _, q := range ov.QueuedSites {
			c.emitBuildSite3D(view, q.Model, q.CellX, q.CellZ, q.FootX, q.FootZ, q.SiteH, q.Heading, true, false, 0.34, queueCol, uint8(cur.ViewingPlayer))
		}
	}

	// 2. Armed build-placement 3DO ghost + footprint + prospective range rings.
	if ov.Ghost.Active && ov.Ghost.FootX > 0 && ov.Ghost.FootZ > 0 {
		g := ov.Ghost
		col := c.GUIColor(hud.GhostColorIllegal)
		opacity := float32(0.46)
		if g.Legal {
			col = c.GUIColor(hud.GhostColorLegal)
			opacity = 0.58
			if g.NeedsClear {
				col = c.GUIColor(hud.GhostColorClearance)
				opacity = 0.52
			}
		}
		viewer := uint8(0)
		if cur != nil {
			viewer = cur.ViewingPlayer
		}
		c.emitBuildSite3D(view, g.Model, g.CellX, g.CellZ, g.FootX, g.FootZ, g.SiteH, g.Heading, g.Legal, !g.Legal, opacity, col, viewer)

		cx, cz := world.PlacementCenter(g.CellX, g.CellZ, g.FootX, g.FootZ)
		c.emitRangeSet3D(view, cx, g.SiteH, cz, g.WeaponRadii, g.RadarRadius, g.SonarRadius, 0, g.BuildRadius, cur)
	}

	// 3. Selected / hovered unit 3D terrain-draped range rings.
	for _, ur := range ov.Ranges {
		c.emitRangeSet3D(view, ur.X, int32(ur.Y>>16), ur.Z, ur.WeaponRadii, ur.RadarRadius, ur.SonarRadius, ur.JamRadius, ur.BuildRadius, cur)
	}
}

func (c *Client) emitBuildSite3D(
	view *camera.View3D,
	modelName string,
	cellX, cellZ, footX, footZ, siteH int32,
	heading uint16,
	legal, drawRejectCross bool,
	opacity float32,
	borderCol uint8,
	owner uint8,
) {
	if footX <= 0 || footZ <= 0 {
		return
	}
	cx, cz := world.PlacementCenter(cellX, cellZ, footX, footZ)
	wx := float64(cx.Raw()) / 65536.0
	wy := float64(siteH)
	wz := float64(cz.Raw()) / 65536.0
	if !sphereInFrustum3D(view, wx, wy, wz, float64(max(footX, footZ)*16)+220.0, c.width, c.height) {
		return
	}

	// Draw terrain-draped subdivided footprint perimeter (and X cross if illegal).
	x0 := float32(cellX * 16)
	z0 := float32(cellZ * 16)
	x1 := float32((cellX + footX) * 16)
	z1 := float32((cellZ + footZ) * 16)
	sea := float32(c.terrain.SeaLevel)
	surfY := func(px, pz float32) float32 {
		gy := float32(c.groundHeightUnder(numeric.FixedFromInt(int64(px)), numeric.FixedFromInt(int64(pz))).Raw()) / 65536.0
		return max(max(gy, sea), float32(siteH)) + 1.35
	}
	emitSubdivEdge := func(ax, az, bx, bz float32, steps int, width float32) {
		if steps < 1 {
			steps = 1
		}
		px, pz := ax, az
		py := surfY(px, pz)
		for i := 1; i <= steps; i++ {
			t := float32(i) / float32(steps)
			nx := ax + (bx-ax)*t
			nz := az + (bz-az)*t
			ny := surfY(nx, nz)
			c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
				X0: px, Y0: py, Z0: pz,
				X1: nx, Y1: ny, Z1: nz,
				Width: width, Color: borderCol, Opacity: 0.95,
			})
			px, py, pz = nx, ny, nz
		}
	}
	stepsX := int(min(max(footX, 1), 16))
	stepsZ := int(min(max(footZ, 1), 16))
	emitSubdivEdge(x0, z0, x1, z0, stepsX, 2.2)
	emitSubdivEdge(x1, z0, x1, z1, stepsZ, 2.2)
	emitSubdivEdge(x1, z1, x0, z1, stepsX, 2.2)
	emitSubdivEdge(x0, z1, x0, z0, stepsZ, 2.2)
	if drawRejectCross {
		stepsD := int(min(max(footX, footZ), 16))
		emitSubdivEdge(x0, z0, x1, z1, stepsD, 1.8)
		emitSubdivEdge(x1, z0, x0, z1, stepsD, 1.8)
	}

	if modelName == "" {
		return
	}
	m := c.unitModelFor(modelName)
	if m == nil || m.compiled == nil {
		return
	}
	uv := frame.UnitView{
		X:          cx,
		Y:          numeric.FixedFromInt(int64(siteH)),
		Z:          cz,
		Heading:    heading,
		Owner:      owner,
		OwnerColor: owner,
	}
	draw := presentationrender.BuildUnitDrawInto(m.compiled, nil, heading, 0, 0, uv, nil, c.borrowDrawScratch())
	if draw == nil {
		return
	}
	draw.GroundY = c.groundHeightUnder(cx, cz)
	draw.CastsShadow = false
	if legal {
		sel := teamColor{index: owner, known: true}
		c.appendModelDraw3D(draw, sel, 0, modelCursorUnit, opacity, nil, 0, nil)
		return
	}
	// Illegal placement: render flat red holographic warning silhouette + wireframe.
	c.appendTintedGhostModel3D(draw, borderCol, opacity)
}

func (c *Client) appendTintedGhostModel3D(draw *presentationrender.UnitDraw, col uint8, opacity float32) {
	if draw == nil || draw.Model == nil {
		return
	}
	twoOriginZ := 2 * draw.WorldPos[2]
	const sunX, sunY, sunZ = -0.45, 0.78, -0.43
	for pi := len(draw.Pieces) - 1; pi >= 0; pi-- {
		piece := &draw.Pieces[pi]
		if pi >= len(draw.Model.Pieces) {
			continue
		}
		for pri := range piece.Primitives {
			pr := &piece.Primitives[pri]
			if draw.Model.Pieces[pi].Selection && pri == 0 {
				continue
			}
			n := len(pr.VertexIndices)
			if n < 3 {
				continue
			}
			valid := true
			for _, vi := range pr.VertexIndices {
				if int(vi) >= len(piece.WorldVertices) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			norm := modelLightingNormal(piece.WorldVertices, pr.VertexIndices)
			ndotl := norm[0]*sunX + norm[2]*sunY + norm[1]*sunZ
			shade := clampGhostShade(0.95 + 0.25*ndotl)
			vStart := int32(len(c.s3d.verts))
			for _, vi := range pr.VertexIndices {
				wv := piece.WorldVertices[vi]
				c.s3d.verts = append(c.s3d.verts, drawlist.Vertex3D{
					X:     float32(wv[0].Raw()) / 65536.0,
					Y:     float32(wv[1].Raw()) / 65536.0,
					Z:     float32((twoOriginZ - wv[2]).Raw()) / 65536.0,
					Shade: shade,
				})
			}
			c.s3d.tieSeq++
			c.s3d.faces = append(c.s3d.faces, drawlist.Face3D{
				VertStart: vStart,
				VertCount: int32(n),
				Color:     col,
				Opacity:   opacity,
				TieOrder:  c.s3d.tieSeq + 500,
			})
		}
	}
}

func clampGhostShade(v float32) float32 {
	if v < 0.65 {
		return 0.65
	}
	if v > 1.25 {
		return 1.25
	}
	return v
}

func (c *Client) emitRangeSet3D(
	view *camera.View3D,
	cx numeric.Fixed,
	baseY int32,
	cz numeric.Fixed,
	weapons [3]int32,
	radar, sonar, jam, build int32,
	cur *frame.Frame,
) {
	// Distinct readable TA GUI logical colors:
	//   - Weapons: logical 4 / 12 (crimson / coral)
	//   - Radar:   logical 10 (bright radar green)
	//   - Sonar:   logical 11 (cyan-blue)
	//   - Jammer:  logical 13 (violet-amber)
	//   - Build:   logical 14 (yellow-gold)
	weapLog := uint8(4)
	if cur != nil && cur.Tick&1 != 0 {
		weapLog = 12
	}
	weapCol := c.GUIColor(weapLog)
	var prevWeap int32
	for _, r := range weapons {
		if r > 0 && r != prevWeap {
			c.emitTerrainRing3D(view, cx, baseY, cz, r, weapCol, 1.85)
			prevWeap = r
		}
	}
	if radar > 0 {
		c.emitTerrainRing3D(view, cx, baseY, cz, radar, c.GUIColor(10), 1.65)
	}
	if sonar > 0 {
		c.emitTerrainRing3D(view, cx, baseY, cz, sonar, c.GUIColor(11), 1.65)
	}
	if jam > 0 {
		c.emitTerrainRing3D(view, cx, baseY, cz, jam, c.GUIColor(13), 1.55)
	}
	if build > 0 {
		c.emitTerrainRing3D(view, cx, baseY, cz, build, c.GUIColor(14), 1.55)
	}
}

func (c *Client) emitTerrainRing3D(
	view *camera.View3D,
	cx numeric.Fixed,
	baseY int32,
	cz numeric.Fixed,
	radius int32,
	color uint8,
	width float32,
) {
	if radius <= 0 || c.terrain == nil {
		return
	}
	wx := float64(cx.Raw()) / 65536.0
	wy := float64(baseY)
	wz := float64(cz.Raw()) / 65536.0
	if !sphereInFrustum3D(view, wx, wy, wz, float64(radius)+96.0, c.width, c.height) {
		return
	}
	// Keep chord length <= ~20 world px (~1.25 terrain cells) so rings conform
	// tightly over rolling hills and cliff edges without cutting under quads.
	chords := int(float64(radius) * 2.0 * math.Pi / 20.0)
	if chords < 48 {
		chords = 48
	} else if chords > 256 {
		chords = 256
	}
	sea := float32(c.terrain.SeaLevel)
	rF := float64(radius)
	stepRad := (2.0 * math.Pi) / float64(chords)

	pointAt := func(i int) (px, py, pz float32) {
		ang := float64(i) * stepRad
		rx := wx + math.Sin(ang)*rF
		rz := wz + math.Cos(ang)*rF
		gy := float32(c.groundHeightUnder(
			numeric.Fixed(int64(math.Round(rx*65536.0))),
			numeric.Fixed(int64(math.Round(rz*65536.0))),
		).Raw()) / 65536.0
		ry := max(gy, sea) + 1.6
		return float32(rx), ry, float32(rz)
	}

	px, py, pz := pointAt(0)
	for i := 1; i <= chords; i++ {
		nx, ny, nz := pointAt(i % chords)
		c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
			X0: px, Y0: py, Z0: pz,
			X1: nx, Y1: ny, Z1: nz,
			Width: width, Color: color, Opacity: 0.90,
		})
		px, py, pz = nx, ny, nz
	}
}
