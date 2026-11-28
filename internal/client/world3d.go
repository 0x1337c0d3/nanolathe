package client

import (
	"math"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/hud"
	presentationrender "github.com/nanolathe-gg/nanolathe/internal/render"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

type scene3DScratch struct {
	verts      []drawlist.Vertex3D
	faces      []drawlist.Face3D
	billboards []drawlist.Billboard3D
	lines      []drawlist.Line3D
	particles  []drawlist.Particle3D
	tieSeq     int32
}

func (s *scene3DScratch) reset() {
	s.verts = s.verts[:0]
	s.faces = s.faces[:0]
	s.billboards = s.billboards[:0]
	s.lines = s.lines[:0]
	s.particles = s.particles[:0]
	s.tieSeq = 0
}

// resolveView3D derives this frame's continuous 3D camera view from
// presentationCameraView() and a stateless spatial terrain kernel, without
// mutating c.cam (which beginCameraBlend/endCameraBlend restore and which
// speculative pre-recording reads on a background goroutine).
func (c *Client) resolveView3D() camera.View3D {
	if c == nil || c.cam == nil {
		var nilCam *camera.Camera
		return nilCam.ResolveView3D()
	}
	pv := c.presentationCameraView()
	focusY := c.cam.ThreeD.FocusY
	if c.terrain != nil {
		tx, tz := c.cam.TargetGroundPoint(pv)
		focusY = camera.SmoothedFocusY(c.terrain.CellW, c.terrain.CellH, c.terrain.SeaLevel, c.terrain.HeightAt, tx, tz)
	}
	return c.cam.ResolveView3DAt(pv, focusY)
}

func (c *Client) worldToScreen3DPx(x, y, z numeric.Fixed) (int32, int32) {
	v := c.resolveView3D()
	wx := float64(x.Raw()) / 65536.0
	wy := float64(y.Raw()) / 65536.0
	wz := float64(z.Raw()) / 65536.0
	sx, sy, _, _ := v.ProjectFloat(wx, wy, wz)
	sx = max(-32768.0, min(32768.0, sx))
	sy = max(-32768.0, min(32768.0, sy))
	return int32(math.Round(sx)) + camera.OriginX, int32(math.Round(sy)) + camera.OriginY
}

func sphereInFrustum3D(view *camera.View3D, wx, wy, wz, radius float64, screenW, screenH int) bool {
	xc, yc, zc := view.CameraSpace(wx, wy, wz)
	if zc+radius < view.Near || zc-radius > view.Far {
		return false
	}
	halfTanX := (float64(screenW) * 0.55) / view.Focal
	halfTanY := (float64(screenH) * 0.55) / view.Focal
	spanZ := max(zc, view.Near)
	if xc+radius < -spanZ*halfTanX || xc-radius > spanZ*halfTanX {
		return false
	}
	if yc+radius < -spanZ*halfTanY || yc-radius > spanZ*halfTanY {
		return false
	}
	return true
}

func (c *Client) drawCommittedWorld3D(cur *frame.Frame, ok bool) {
	if cur != nil {
		c.frameTick = cur.Tick
	}
	c.stepDebrisTrails(cur)
	c.syncParticleField(cur)
	c.emitClear()
	if !ok || cur == nil || c.cam == nil || c.terrain == nil {
		return
	}

	view := c.resolveView3D()
	s := &c.s3d
	s.reset()

	// 1. Units, attached children, 3D shadows and 3D selection quads.
	c.collectUnits3D(cur, &view)

	// 2. Map features (both 3DO wrecks/rocks and 2D GAF decals/trees).
	c.collectFeatures3D(cur, &view)

	// 3. Projectiles (3DO missiles/shells, 3D beams/lasers, sprite plasma).
	c.collectProjectiles3D(cur, &view)

	// 4. Debris, shatter fragments, explosions, and smoke/flame/nano strips.
	c.collectEffectsAndStrips3D(cur, &view)

	// 5. Armed 3D build-placement ghost, Shift-queued sites, and terrain-draped range rings.
	c.collectOverlay3D(cur, &view)

	packet := drawlist.Scene3D{
		Terrain:    c.terrain,
		Detail:     c.detailTiles(),
		Water:      c.waterSurfaceMetadata(),
		View:       view,
		Verts:      s.verts,
		Faces:      s.faces,
		Billboards: s.billboards,
		Lines:      s.lines,
		Particles:  s.particles,
	}
	if cur.Fog.Valid && !c.cam.ThreeD.RevealTerrain {
		if _, v0 := visibilityGridSize(cur.Fog.W, cur.Fog.H, len(cur.Fog.Ch0)); v0 {
			if _, v1 := visibilityGridSize(cur.Fog.W, cur.Fog.H, len(cur.Fog.Ch1)); v1 {
				packet.FogCh0 = cur.Fog.Ch0
				packet.FogCh1 = cur.Fog.Ch1
				packet.FogW = cur.Fog.W
				packet.FogH = cur.Fog.H
				packet.FogOriginX = cur.Fog.OriginX
				packet.FogOriginZ = cur.Fog.OriginZ
				packet.FogValid = true
			}
		}
	}
	c.list.RecordScene3D(packet)

	// Unit health bars and control-group numbers project through WorldToScreen
	// (which uses worldToScreen3D when Camera.Is3D() is enabled).
	c.drawUnitLabels(cur, ok)
}

func (c *Client) collectUnits3D(cur *frame.Frame, view *camera.View3D) {
	viewer := cur.ViewingPlayer
	b := &c.worldBuckets
	b.reset()
	b.indexChildren(cur.Units)

	c.selectionChrome = c.selectionChrome[:0]

	for i := range cur.Units {
		u := cur.Units[i]
		if u.Slot == 0 || !unitVisibleForFrame(cur, u, viewer) || c.arrivalHidesUnit(u) {
			continue
		}
		u = c.arrivalUnit(u)
		wx := float64(u.X.Raw()) / 65536.0
		wy := float64(u.Y.Raw()) / 65536.0
		wz := float64(u.Z.Raw()) / 65536.0
		if !sphereInFrustum3D(view, wx, wy, wz, 280.0, c.width, c.height) {
			continue
		}
		if u.Flags&hud.SelectionFlag != 0 && !c.StrategicIconsActive() {
			c.appendSelectionQuad3D(u)
		}
		if isCarried(u) {
			continue
		}
		c.appendUnitAndChildren3D(u)
		psx, psy, _, _ := view.ProjectFloat(wx, wy, wz)
		psx = max(-32768.0, min(32768.0, psx))
		psy = max(-32768.0, min(32768.0, psy))
		c.selectionChrome = append(c.selectionChrome, selectionChrome{
			view:    u,
			screenX: int32(math.Round(psx)),
			screenY: int32(math.Round(psy)),
		})
	}
}

func (c *Client) appendSelectionQuad3D(u frame.UnitView) {
	m := c.modelForUnit(u)
	if m == nil || m.compiled == nil {
		return
	}
	col := c.paletteIndex(selectionQuadLogicalColor)
	corners := selectionQuadCorners(m.compiled, u.Heading, u.Pitch, u.Bank)
	var pts [4][3]float32
	sea := float32(c.terrain.SeaLevel)
	for i, r := range corners {
		wx := float32(u.X.Add(r[0]).Raw()) / 65536.0
		wy := float32(u.Y.Add(r[1]).Raw()) / 65536.0
		wz := float32(u.Z.Sub(r[2]).Raw()) / 65536.0
		gy := float32(c.groundHeightUnder(u.X.Add(r[0]), u.Z.Sub(r[2])).Raw()) / 65536.0
		wy = max(wy, max(gy, sea)) + 0.9
		pts[i] = [3]float32{wx, wy, wz}
	}
	for i := 0; i < 4; i++ {
		a := pts[i]
		b := pts[(i+1)&3]
		c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
			X0: a[0], Y0: a[1], Z0: a[2],
			X1: b[0], Y1: b[1], Z1: b[2],
			Width:   1.7,
			Color:   col,
			Opacity: 0.95,
		})
	}
}

func (c *Client) appendUnitAndChildren3D(u frame.UnitView) {
	c.appendSingleUnit3D(u)
	for _, child := range c.attachedChildren(u.Slot) {
		c.appendSingleUnit3D(child)
	}
}

func (c *Client) appendSingleUnit3D(u frame.UnitView) {
	m := c.modelForUnit(u)
	if m == nil || m.compiled == nil {
		return
	}
	states := c.modelStates(m, u.Pieces)
	draw := presentationrender.BuildUnitDrawInto(m.compiled, states, u.Heading, u.Pitch, u.Bank, u, nil, c.borrowDrawScratch())
	if draw == nil {
		return
	}
	draw.GroundY = c.groundHeightUnder(u.X, u.Z)
	draw.CastsShadow = true

	opacity := float32(1.0)
	if u.Cloaked {
		opacity = 0.45
	}
	var reveal *presentationrender.NanoframeReveal
	var outlineColor uint8
	if r, out, has := c.unitNanoframeRevealValue(u); has {
		reveal = &r
		outlineColor = out
	}
	skin := c.selectedModelSkin(u.InstanceID, u.Owner)
	c.appendModelDraw3D(draw, unitTeamColor(u), unitPresentationID(u), modelCursorUnit, opacity, reveal, outlineColor, skin)
}

func (c *Client) collectFeatures3D(cur *frame.Frame, view *camera.View3D) {
	for i := range cur.Features {
		f := cur.Features[i]
		tall := f.Height >= 10
		if tall {
			if !tallFeatureVisibleForFrame(cur, f) {
				continue
			}
		} else {
			if !featureVisibleForFrame(cur, f) {
				continue
			}
		}
		fy := c.featureAnchorY(f)
		wx := float64(f.X.Raw()) / 65536.0
		wy := float64(fy.Raw()) / 65536.0
		wz := float64(f.Z.Raw()) / 65536.0
		if !sphereInFrustum3D(view, wx, wy, wz, 220.0, c.width, c.height) {
			continue
		}

		is3DO := (f.Model != "" && f.Filename == "") || (f.Filename == "" && f.SeqName == "" && f.Model != "")
		if is3DO {
			m := c.modelForFeature(f)
			if m == nil || m.compiled == nil {
				continue
			}
			draw := presentationrender.BuildUnitDrawInto(m.compiled, nil, f.Heading, f.Pitch, f.Bank,
				frame.UnitView{X: f.X, Y: f.Y, Z: f.Z}, nil, c.borrowDrawScratch())
			if draw == nil {
				continue
			}
			draw.Structure, draw.KeyPlane = true, true
			draw.GroundY = c.groundHeightUnder(f.X, f.Z)
			draw.CastsShadow = c.featureCastsModelShadow(f.Y)
			c.appendModelDraw3D(draw, c.featureTeamColor(), featurePresentationID(f), modelCursorFeature, 1.0, nil, 0, nil)
			if isFeatureFireEvent3D(f) {
				c.s3d.particles = c.evaluateBurningFeature3D(cur, f, float32(wx), float32(wy), float32(wz), c.s3d.particles)
			}
			continue
		}

		// 2D GAF feature (metal deposit, smudge, rock, tree, crystal, urban building).
		// When burning (either standing wildfire or a fire/burn death sequence) under
		// modern 3D smoke/fire particles, render the feature's scorched rest silhouette
		// inside volumetric 3D flames & smoke rather than a pixelated 2D burn sprite.
		fireEvent := isFeatureFireEvent3D(f)
		modernFire := fireEvent && c.modernParticlesForFamily(drawlist.ParticleFamilySmoke)
		decal := !f.Blocking && f.Height < 8 && !fireEvent
		if c.featureShadows && (!f.RuntimeLive || f.ShadowEnabled || modernFire) && (!f.RuntimeLive || f.EventSeqName != "" || modernFire) {
			var sh *formats.GAFFrame
			if modernFire {
				sh = c.featureRestFrameFor(f, true)
			}
			if sh == nil {
				sh = c.featureFrameFor(f, true)
			}
			if sh != nil {
				c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
					Frame:       sh,
					X:           float32(wx),
					Y:           float32(wy),
					Z:           float32(wz),
					Width:       float32(sh.Width),
					Height:      float32(sh.Height),
					OffsetX:     float32(sh.XOffset),
					OffsetY:     float32(sh.YOffset),
					Kind:        drawlist.BlitFeatureShadow,
					Trans:       f.ShadTrans && !f.RuntimeLive,
					GroundDecal: true,
				})
			}
		}
		if !f.RuntimeLive || f.EventSeqName != "" || modernFire {
			var nf *formats.GAFFrame
			var charAmt float32
			if modernFire {
				nf = c.featureRestFrameFor(f, false)
				charAmt = min(0.72+float32(max(f.EventSeqVisit, 0))*0.015, 0.92)
			}
			if nf == nil {
				nf = c.featureFrameFor(f, false)
				charAmt = 0
			}
			if nf != nil {
				c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
					Frame:       nf,
					X:           float32(wx),
					Y:           float32(wy),
					Z:           float32(wz),
					Width:       float32(nf.Width),
					Height:      float32(nf.Height),
					OffsetX:     float32(nf.XOffset),
					OffsetY:     float32(nf.YOffset),
					Kind:        drawlist.BlitFeatureNormal,
					Trans:       f.AnimTrans && !f.RuntimeLive,
					GroundDecal: decal,
					CharAmount:  charAmt,
				})
			}
		}
		if modernFire {
			c.s3d.particles = c.evaluateBurningFeature3D(cur, f, float32(wx), float32(wy), float32(wz), c.s3d.particles)
		}
	}
}

// proceduralProjectileGAFPlaceholder stands in for `anims/fx.gaf` ONLY inside
// `--camera-3d` when Modern weapon/explosion shader particles are active and
// `fx.gaf` is absent (standalone GAF-free RTS content). It is never blitted as
// a sprite and never exposed to 2D DrawProjectileViews [I6][I9].
var proceduralProjectileGAFPlaceholder formats.GAFFrame

func (c *Client) projectileDispatchOptions3D() presentationrender.ProjectileDispatchOptions {
	opts := c.projectileDispatchOptions()
	if !c.modernParticlesForFamily(drawlist.ParticleFamilyExplosion) {
		return opts
	}
	baseCount := opts.FrameCount
	baseResolve := opts.ResolveGAF
	opts.FrameCount = func(v frame.ProjectileView) (int, bool) {
		if baseCount != nil {
			if n, ok := baseCount(v); ok && n > 0 {
				return n, true
			}
		}
		switch v.RenderType {
		case presentationrender.RenderTypeSelectorGAF:
			if v.Selector >= 0 && v.Selector < int32(len(projectileSelectorSequences)) {
				return 8, true
			}
		case presentationrender.RenderTypeLifetimeGAF:
			if v.Lifetime > 0 {
				return 8, true
			}
		}
		return 0, false
	}
	opts.ResolveGAF = func(req presentationrender.ProjectileGAFRequest) (*formats.GAFFrame, bool) {
		if baseResolve != nil {
			if fr, ok := baseResolve(req); ok && fr != nil {
				return fr, true
			}
		}
		switch {
		case req.Base:
			if req.Family == presentationrender.RenderTypeBaseSpriteModel ||
				req.Family == presentationrender.RenderTypeBaseModelDistinct ||
				req.Family == presentationrender.RenderTypeSelectorGAF ||
				req.Family == presentationrender.RenderTypeRecordOrientation {
				return &proceduralProjectileGAFPlaceholder, true
			}
		case req.Family == presentationrender.RenderTypeSelectorGAF:
			if req.Sequence >= 0 && req.Sequence < int32(len(projectileSelectorSequences)) {
				return &proceduralProjectileGAFPlaceholder, true
			}
		case req.Family == presentationrender.RenderTypeLifetimeGAF:
			if req.Sequence == 0 {
				return &proceduralProjectileGAFPlaceholder, true
			}
		}
		return nil, false
	}
	return opts
}

func (c *Client) collectProjectiles3D(cur *frame.Frame, view *camera.View3D) {
	if len(cur.Projectiles) == 0 {
		return
	}
	vis := projectileVisible(cur.Visibility, cur.ViewingPlayer)
	draws, _ := presentationrender.BuildProjectileDrawsInto(c.projectileDraws[:0], cur.Projectiles, cur.Tick, vis, func(frame.ProjectileView) bool { return true }, c.projectileDispatchOptions3D())
	c.projectileDraws = draws[:cap(draws)]
	c.indexProjectileViews(cur.Projectiles)
	weaponFam := c.weaponParticleFamily3D()

	for _, d := range draws {
		pv := c.projectileViewAt(cur.Projectiles, d.Handle)
		if pv.Handle == 0 {
			continue
		}
		wx := float64(pv.X.Raw()) / 65536.0
		wy := float64(pv.Y.Raw()) / 65536.0
		wz := float64(pv.Z.Raw()) / 65536.0

		switch d.RenderType {
		case presentationrender.RenderTypeBaseSpriteModel, presentationrender.RenderTypeBaseModelDistinct, presentationrender.RenderTypeRecordOrientation:
			if !sphereInFrustum3D(view, wx, wy, wz, 160.0, c.width, c.height) {
				continue
			}
			m := c.modelForProjectile(pv)
			if m == nil || m.compiled == nil {
				continue
			}
			if d.BaseFrame != nil && d.BaseFrame != &proceduralProjectileGAFPlaceholder && pv.FloorHeightValid {
				c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
					Frame:          d.BaseFrame,
					X:              float32(wx),
					Y:              float32(pv.FloorHeight) + 0.5,
					Z:              float32(wz),
					Width:          float32(d.BaseFrame.Width),
					Height:         float32(d.BaseFrame.Height),
					OffsetX:        float32(d.BaseFrame.XOffset),
					OffsetY:        float32(d.BaseFrame.YOffset),
					Kind:           drawlist.BlitFeatureShadow,
					GroundDecal:    true,
					ParticleFamily: weaponFam,
				})
			}
			pScratch, cScratch := c.borrowProjectileScratch(), c.borrowProjectileScratch()
			parent, child := presentationrender.BuildProjectileModelPiecesInto(m.compiled, pv, cur.Tick, pScratch, cScratch)
			if parent != nil {
				parent.KeyPlane, parent.Structure, parent.CastsShadow = false, false, false
				c.appendModelDraw3D(parent, teamColor{}, projectilePresentationID(pv), modelCursorProjectile, 1.0, nil, 0, nil)
			}
			if child != nil {
				child.KeyPlane, child.Structure, child.CastsShadow = false, false, false
				c.appendModelDraw3D(child, teamColor{}, projectilePresentationID(pv), modelCursorProjectile, 1.0, nil, 0, nil)
			}
			if weaponFam != drawlist.ParticleFamilyNone {
				c.s3d.particles = c.evaluateProjectile3D(cur, d, pv, c.s3d.particles)
			}
		case presentationrender.RenderTypeBeam:
			tx := float64(pv.TailX.Raw()) / 65536.0
			ty := float64(pv.TailY.Raw()) / 65536.0
			tz := float64(pv.TailZ.Raw()) / 65536.0
			if d.Color2 > 0 {
				c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
					X0: float32(tx), Y0: float32(ty), Z0: float32(tz),
					X1: float32(wx), Y1: float32(wy), Z1: float32(wz),
					Width: 3.2, Color: c.paletteIndex(indexedColor(d.Color2)), Opacity: 0.75,
					ParticleFamily: weaponFam,
				})
			}
			c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
				X0: float32(tx), Y0: float32(ty), Z0: float32(tz),
				X1: float32(wx), Y1: float32(wy), Z1: float32(wz),
				Width: 1.8, Color: c.paletteIndex(indexedColor(d.Color)), Opacity: 1.0,
				ParticleFamily: weaponFam,
			})
			if weaponFam != drawlist.ParticleFamilyNone && sphereInFrustum3D(view, 0.5*(wx+tx), 0.5*(wy+ty), 0.5*(wz+tz), 320.0, c.width, c.height) {
				c.s3d.particles = c.evaluateProjectile3D(cur, d, pv, c.s3d.particles)
			}
		case presentationrender.RenderTypeSegmented:
			col := c.paletteIndex(indexedColor(d.Color))
			appendSegs := func(segs []presentationrender.ProjectilePoint) {
				for k := 1; k < len(segs); k++ {
					a, b := segs[k-1], segs[k]
					c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
						X0: float32(a.X.Raw()) / 65536.0, Y0: float32(a.Y.Raw()) / 65536.0, Z0: float32(a.Z.Raw()) / 65536.0,
						X1: float32(b.X.Raw()) / 65536.0, Y1: float32(b.Y.Raw()) / 65536.0, Z1: float32(b.Z.Raw()) / 65536.0,
						Width: 1.9, Color: col, Opacity: 1.0,
						ParticleFamily: weaponFam,
					})
				}
			}
			appendSegs(d.Segments)
			appendSegs(d.Segments2)
			tx := float64(pv.TailX.Raw()) / 65536.0
			ty := float64(pv.TailY.Raw()) / 65536.0
			tz := float64(pv.TailZ.Raw()) / 65536.0
			if weaponFam != drawlist.ParticleFamilyNone && sphereInFrustum3D(view, 0.5*(wx+tx), 0.5*(wy+ty), 0.5*(wz+tz), 360.0, c.width, c.height) {
				c.s3d.particles = c.evaluateProjectile3D(cur, d, pv, c.s3d.particles)
			}
		default:
			if !sphereInFrustum3D(view, wx, wy, wz, 128.0, c.width, c.height) {
				continue
			}
			if d.FrameAsset != nil && d.FrameAsset != &proceduralProjectileGAFPlaceholder {
				if d.BaseFrame != nil && d.BaseFrame != &proceduralProjectileGAFPlaceholder && pv.FloorHeightValid {
					c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
						Frame:          d.BaseFrame,
						X:              float32(wx),
						Y:              float32(pv.FloorHeight) + 0.5,
						Z:              float32(wz),
						Width:          float32(d.BaseFrame.Width),
						Height:         float32(d.BaseFrame.Height),
						OffsetX:        float32(d.BaseFrame.XOffset),
						OffsetY:        float32(d.BaseFrame.YOffset),
						Kind:           drawlist.BlitFeatureShadow,
						GroundDecal:    true,
						ParticleFamily: weaponFam,
					})
				}
				c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
					Frame:          d.FrameAsset,
					X:              float32(wx),
					Y:              float32(wy),
					Z:              float32(wz),
					Width:          float32(d.FrameAsset.Width),
					Height:         float32(d.FrameAsset.Height),
					OffsetX:        float32(d.FrameAsset.XOffset),
					OffsetY:        float32(d.FrameAsset.YOffset),
					Kind:           drawlist.BlitLit,
					LightRow:       18,
					ParticleFamily: weaponFam,
				})
			}
			if weaponFam != drawlist.ParticleFamilyNone {
				c.s3d.particles = c.evaluateProjectile3D(cur, d, pv, c.s3d.particles)
			}
		}
	}
}

func (c *Client) collectEffectsAndStrips3D(cur *frame.Frame, view *camera.View3D) {
	// Whole-piece 3D debris.
	for i := range cur.Debris {
		dv := cur.Debris[i]
		wx := float64(dv.X.Raw()) / 65536.0
		wy := float64(dv.Y.Raw()) / 65536.0
		wz := float64(dv.Z.Raw()) / 65536.0
		if !sphereInFrustum3D(view, wx, wy, wz, 140.0, c.width, c.height) {
			continue
		}
		m := c.modelForDebris(dv)
		if m == nil || m.compiled == nil {
			continue
		}
		draw := presentationrender.BuildDebrisModelPieceInto(m.compiled, dv, c.borrowProjectileScratch())
		if draw != nil {
			draw.KeyPlane, draw.Structure, draw.CastsShadow = false, false, false
			sel := teamColor{index: dv.OwnerColor, known: dv.OwnerColorKnown}
			c.appendModelDraw3D(draw, sel, uint64(dv.Slot), modelCursorUnit, 1.0, nil, 0, nil)
			c.emitDebrisTrails(dv)
		}
	}

	// Fixed explosion & effect pool.
	options := c.effectDrawOptions()
	options.Fragments = cur.Fragments
	options.LightingFrame = cur
	c.collectParticles3D(cur, view, options)
	c.effectDraws = presentationrender.BuildEffectDrawsInto(c.effectDraws, cur.Effects)
	for i, d := range c.effectDraws {
		if i >= len(cur.Effects) {
			break
		}
		ev := cur.Effects[i]
		wx := float64(d.X.Raw()) / 65536.0
		wy := float64(d.Y.Raw()) / 65536.0
		wz := float64(d.Z.Raw()) / 65536.0
		if !sphereInFrustum3D(view, wx, wy, wz, 180.0, c.width, c.height) {
			continue
		}
		if d.StripFill != 0 {
			c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
				X: float32(wx), Y: float32(wy), Z: float32(wz),
				Width: 2.4, Height: 2.4, Color: d.StripFill,
				ParticleFamily: c.stripFillParticleFamily(d.StripFill),
			})
			continue
		}
		if d.Graphic == "" || options.ResolveFrame == nil || !d.ActiveA {
			continue
		}
		fr, ok := options.ResolveFrame(ev, d.FrameA)
		if !ok || fr == nil {
			continue
		}
		kind := drawlist.BlitKeyed
		lightRow := uint8(0)
		if visibleExplosionSource(ev, cur) {
			kind = drawlist.BlitLit
			lightRow = 20
		}
		c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
			Frame:          fr,
			X:              float32(wx),
			Y:              float32(wy),
			Z:              float32(wz),
			Width:          float32(fr.Width),
			Height:         float32(fr.Height),
			OffsetX:        float32(fr.XOffset),
			OffsetY:        float32(fr.YOffset),
			Kind:           kind,
			LightRow:       lightRow,
			ParticleFamily: c.effectSpriteParticleFamily(ev),
		})
	}

	// Smoke puffs, steam, flame streams, and nanolathe construction particles.
	mode := uint8(0)
	if cur.Visibility.CoverageBytes {
		mode = ProjectileVisibilityModeBytes
	}
	local := cur.ViewingPlayer
	collectStrips := func(views []frame.StripView) {
		for i := range views {
			sv := views[i]
			if sv.Family != frame.StripFamilyVentSteam && !PointVisible(cur.Visibility, sv.X, sv.Y, sv.Z, mode, local) {
				continue
			}
			wx := float64(sv.X.Raw()) / 65536.0
			wy := float64(sv.Y.Raw()) / 65536.0
			wz := float64(sv.Z.Raw()) / 65536.0
			if !sphereInFrustum3D(view, wx, wy, wz, 96.0, c.width, c.height) {
				continue
			}
			fam := c.stripViewParticleFamily(sv)
			switch sv.Family {
			case frame.StripFamilySprinkle, frame.StripFamilyNano:
				if sv.Fill != 0 {
					c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
						X: float32(wx), Y: float32(wy), Z: float32(wz),
						Width: 2.3, Height: 2.3, Color: sv.Fill,
						ParticleFamily: fam,
					})
				}
			default:
				if sv.Entry == "" {
					continue
				}
				art, ok := c.effectFrame(sv.Bank, sv.Entry, sv.Frame)
				if !ok || art == nil {
					continue
				}
				kind := drawlist.BlitTinted
				lightRow := uint8(0)
				if sv.Family == frame.StripFamilyFlame || sv.Family == frame.StripFamilyFlameTrail {
					kind = drawlist.BlitLit
					lightRow = 18
				}
				c.s3d.billboards = append(c.s3d.billboards, drawlist.Billboard3D{
					Frame:          art,
					X:              float32(wx),
					Y:              float32(wy),
					Z:              float32(wz),
					Width:          float32(art.Width),
					Height:         float32(art.Height),
					OffsetX:        float32(art.XOffset),
					OffsetY:        float32(art.YOffset),
					Kind:           kind,
					LightRow:       lightRow,
					ParticleFamily: fam,
				})
			}
		}
	}
	collectStrips(cur.Strips)
}

func (c *Client) appendModelDraw3D(
	draw *presentationrender.UnitDraw,
	selector teamColor,
	id uint64,
	kind uint8,
	opacity float32,
	reveal *presentationrender.NanoframeReveal,
	outlineColor uint8,
	skin *ModelSkin,
) {
	if draw == nil || draw.Model == nil {
		return
	}
	var refs *modelTexRefs
	if kind == modelCursorUnit || kind == modelCursorFeature {
		refs = c.modelTexRefs(draw.Model)
	}

	seaY := float32(0)
	if c.terrain != nil {
		seaY = float32(c.terrain.SeaLevel)
	}
	groundY := max(float32(draw.GroundY.Raw())/65536.0, seaY)
	originY := float32(draw.WorldPos[1].Raw()) / 65536.0
	twoOriginZ := 2 * draw.WorldPos[2]

	// Sun direction in 3D world space (matching terrain relief lighting).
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

			// Nanoframe wireframe/band check on unfinished units.
			if reveal != nil {
				var avgKey int32
				for _, vi := range pr.VertexIndices {
					v := piece.WorldVertices[vi]
					avgKey += modelHeightKey(v[1].Sub(draw.WorldPos[1]), draw.DiggerClip)
				}
				avgKey /= int32(n)
				verdict := reveal.Above
				if avgKey < int32(reveal.Floor) {
					verdict = reveal.Below
				} else if avgKey <= int32(reveal.Line) {
					verdict = reveal.Band
				}
				if verdict == -2 {
					// Above the build line: emit crisp 3D nanoframe wireframe edges!
					for k := 0; k < n; k++ {
						va := piece.WorldVertices[pr.VertexIndices[k]]
						vb := piece.WorldVertices[pr.VertexIndices[(k+1)%n]]
						ax := float32(va[0].Raw()) / 65536.0
						ay := float32(va[1].Raw()) / 65536.0
						az := float32((twoOriginZ - va[2]).Raw()) / 65536.0
						bx := float32(vb[0].Raw()) / 65536.0
						by := float32(vb[1].Raw()) / 65536.0
						bz := float32((twoOriginZ - vb[2]).Raw()) / 65536.0
						c.s3d.lines = append(c.s3d.lines, drawlist.Line3D{
							X0: ax, Y0: ay, Z0: az,
							X1: bx, Y1: by, Z1: bz,
							Width: 1.15, Color: outlineColor, Opacity: 0.85,
						})
					}
					continue
				}
				if verdict >= 0 {
					// Nanoframe build band: solid flat pulse color!
					vStart := int32(len(c.s3d.verts))
					for _, vi := range pr.VertexIndices {
						vv := piece.WorldVertices[vi]
						c.s3d.verts = append(c.s3d.verts, drawlist.Vertex3D{
							X:     float32(vv[0].Raw()) / 65536.0,
							Y:     float32(vv[1].Raw()) / 65536.0,
							Z:     float32((twoOriginZ - vv[2]).Raw()) / 65536.0,
							Shade: 1.15,
						})
					}
					c.s3d.tieSeq++
					c.s3d.faces = append(c.s3d.faces, drawlist.Face3D{
						VertStart: vStart,
						VertCount: int32(n),
						Color:     uint8(verdict),
						Opacity:   opacity,
						TieOrder:  c.s3d.tieSeq,
					})
					continue
				}
			}

			ref, textured := c.texRefAt(refs, piece.SourceIndex, pri, pr.TextureName)
			mode := modelPrimitiveDispatch(pr, textured)
			if mode == modelPrimitiveSkip {
				continue
			}
			flatCol := uint8(pr.ColorIndex & 0xff)
			if pr.TextureName != "" && !textured {
				flatCol = 0xd1
			} else if mode == modelPrimitiveFlat && skin != nil && skin.flat != nil {
				flatCol = skin.flat[flatCol]
			}

			var texFrame *formats.GAFFrame
			if mode == modelPrimitiveTexture {
				switch ref.kind {
				case texAnimated:
					first := !piece.DontCache && (kind == modelCursorUnit || kind == modelCursorFeature) && draw.UnderConstruction
					if bound := modelTextureCursorModel(c.modelTextures, draw); bound != nil {
						texFrame = c.modelTextures.animatedFrameSelected(bound, piece.SourceIndex, pri, ref, first)
					} else if ref.entry != nil && len(ref.entry.Frames) > 0 {
						texFrame = ref.entry.Frames[0].Frame
					}
				case texTeam:
					if kind == modelCursorProjectile {
						if ref.entry != nil && len(ref.entry.Frames) > 0 {
							texFrame = ref.entry.Frames[0].Frame
						}
					} else {
						texFrame = teamTextureFrame(ref, selector)
					}
				default:
					texFrame = ref.frame
				}
				if texFrame == nil {
					continue
				}
				sourceFrame := texFrame
				if skin != nil && ref.kind != texTeam {
					key := c.modelNameKey(pr.TextureName)
					if rep := skin.frames[key]; ref.kind == texStatic && rep != nil {
						texFrame = rep
					} else if rep := skin.generated[key][sourceFrame]; rep != nil {
						texFrame = rep
					}
				}
				if kind == modelCursorProjectile {
					var directOK bool
					texFrame, directOK = texFrame.DirectRaster()
					if !directOK {
						continue
					}
				}
			}

			// Compute 3D geometric normal for crisp directional 3D facet shading.
			norm := modelLightingNormal(piece.WorldVertices, pr.VertexIndices)
			// norm axes from modelLightingNormal are (worldX, worldZ, worldY).
			ndotl := norm[0]*sunX + norm[2]*sunY + norm[1]*sunZ
			dirShade := float32(0.92) + 0.30*ndotl
			if dirShade < 0.60 {
				dirShade = 0.60
			} else if dirShade > 1.28 {
				dirShade = 1.28
			}

			var uvs [4][2]float32
			if texFrame != nil {
				u := [4]int32{0, int32(texFrame.Width) - 1, int32(texFrame.Width) - 1, 0}
				vv := [4]int32{0, 0, int32(texFrame.Height) - 1, int32(texFrame.Height) - 1}
				if mp := draw.Model.Pieces[pi].Primitives; pri < len(mp) && mp[pri].UV != nil {
					uv := mp[pri].UV
					for corner := range 4 {
						u[corner] = quadUV(uv[corner][0], int32(texFrame.Width)-1)
						vv[corner] = quadUV(uv[corner][1], int32(texFrame.Height)-1)
					}
				}
				for corner := 0; corner < 4; corner++ {
					uvs[corner] = [2]float32{float32(u[corner]), float32(vv[corner])}
				}
			}

			vStart := int32(len(c.s3d.verts))
			allBuried := draw.DiggerClip
			for corner, vi := range pr.VertexIndices {
				wv := piece.WorldVertices[vi]
				wx := float32(wv[0].Raw()) / 65536.0
				wy := float32(wv[1].Raw()) / 65536.0
				wz := float32((twoOriginZ - wv[2]).Raw()) / 65536.0
				if draw.DiggerClip && wy > originY+0.5 {
					allBuried = false
				}
				var uCoord, vCoord float32
				if texFrame != nil && corner < 4 {
					uCoord, vCoord = uvs[corner][0], uvs[corner][1]
				}
				c.s3d.verts = append(c.s3d.verts, drawlist.Vertex3D{
					X:     wx,
					Y:     wy,
					Z:     wz,
					U:     uCoord,
					V:     vCoord,
					Shade: dirShade,
				})
			}
			if draw.DiggerClip && allBuried {
				c.s3d.verts = c.s3d.verts[:vStart]
				continue
			}

			c.s3d.tieSeq++
			c.s3d.faces = append(c.s3d.faces, drawlist.Face3D{
				VertStart: vStart,
				VertCount: int32(n),
				Texture:   texFrame,
				Color:     flatCol,
				Opacity:   opacity,
				TieOrder:  c.s3d.tieSeq,
			})

			// Cast 3D projected ground shadow along sun direction onto GroundY/SeaLevel.
			if draw.CastsShadow && !uIsFullySubmerged(originY, seaY) {
				shStart := int32(len(c.s3d.verts))
				for _, vi := range pr.VertexIndices {
					wv := piece.WorldVertices[vi]
					wx := float32(wv[0].Raw()) / 65536.0
					wy := float32(wv[1].Raw()) / 65536.0
					wz := float32((twoOriginZ - wv[2]).Raw()) / 65536.0
					dy := max(wy-groundY, 0)
					sx := wx + dy*0.52
					sz := wz + dy*0.44
					sy := groundY + 0.45
					c.s3d.verts = append(c.s3d.verts, drawlist.Vertex3D{
						X: sx, Y: sy, Z: sz, Shade: -1.0,
					})
				}
				c.s3d.faces = append(c.s3d.faces, drawlist.Face3D{
					VertStart: shStart,
					VertCount: int32(n),
					Opacity:   0.38,
					Shadow:    true,
					NoCull:    true,
					TieOrder:  -1000,
				})
			}
		}
	}
}

func uIsFullySubmerged(originY, seaY float32) bool {
	return seaY > 0 && originY+4.0 < seaY
}
