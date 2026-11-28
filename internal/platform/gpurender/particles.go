package gpurender

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
)

func (r *Renderer) setExplosionParticles(on bool) { r.explosionParticlesDisabled = !on }
func (r *Renderer) setSmokeParticles(on bool)     { r.smokeParticlesDisabled = !on }
func (r *Renderer) setNanoParticles(on bool)      { r.nanoParticlesDisabled = !on }

func (r *Renderer) particleFamilyEnabled(fam drawlist.ParticleFamily) bool {
	if r == nil {
		return false
	}
	switch fam {
	case drawlist.ParticleFamilyExplosion:
		return !r.explosionParticlesDisabled
	case drawlist.ParticleFamilySmoke:
		return !r.smokeParticlesDisabled
	case drawlist.ParticleFamilyNano:
		return !r.nanoParticlesDisabled
	default:
		return false
	}
}

// Particles2D compiles a barrier-ordered batch of 2D procedural particles into
// the phase scheduler under BlendSourceOver (schedStreamALP), merging adjacent
// particles into one GPU draw call while preserving exact barrier dependencies
// against earlier LHT discs and later fog or Pass-B unit commits.
func (r *Renderer) Particles2D(batch drawlist.Particles2D) {
	if r == nil || r.surfaces[0] == nil || r.particle2DShader == nil || len(batch.Items) == 0 {
		return
	}
	imgs := [4]*ebiten.Image{0: r.tables.atlas}
	clipW, clipH := r.clipW(), r.clipH()

	for i := range batch.Items {
		p := batch.Items[i]
		if !r.particleFamilyEnabled(p.Family) || p.Opacity <= 0.001 || p.Radius <= 0.1 {
			continue
		}
		cx0, cy0, cx1, cy1 := 0, 0, clipW, clipH
		if p.HasClip {
			cx0 = max(cx0, int(p.Clip.X))
			cy0 = max(cy0, int(p.Clip.Y))
			cx1 = min(cx1, int(p.Clip.X+p.Clip.W))
			cy1 = min(cy1, int(p.Clip.Y+p.Clip.H))
			if cx0 >= cx1 || cy0 >= cy1 {
				continue
			}
		}

		var xs, ys, sxs, sys [4]float32
		segLen := float32(0)
		rad := p.Radius

		if p.Segment {
			dx, dy := p.EndX-p.X, p.EndY-p.Y
			dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
			if dist > 0.25 {
				segLen = dist / rad
				ux, uy := dx/dist, dy/dist
				nx, ny := -uy*rad, ux*rad
				tx, ty := ux*rad, uy*rad
				sx, sy := p.X-tx, p.Y-ty
				ex, ey := p.EndX+tx, p.EndY+ty
				xs = [4]float32{sx - nx, ex - nx, sx + nx, ex + nx}
				ys = [4]float32{sy - ny, ey - ny, sy + ny, ey + ny}
				sxs = [4]float32{-1.0, segLen + 1.0, -1.0, segLen + 1.0}
				sys = [4]float32{-1.0, -1.0, 1.0, 1.0}
			}
		}
		if segLen == 0 {
			ry := rad
			if p.Kind == drawlist.ParticleShockwave {
				// Top-down orthographic foreshortening matching TA's half-height view angle.
				ry = rad * 0.62
			}
			c, s := float32(1.0), float32(0.0)
			if p.Spin != 0 && p.Kind != drawlist.ParticleShockwave {
				c = float32(math.Cos(float64(p.Spin)))
				s = float32(math.Sin(float64(p.Spin)))
			}
			// Corner offsets (-1,-1), (1,-1), (-1,1), (1,1) in scheduler vertex order!
			ux0, uy0 := (-c+s)*rad, (-s-c)*ry
			ux1, uy1 := (c+s)*rad, (s-c)*ry
			ux2, uy2 := (-c-s)*rad, (-s+c)*ry
			ux3, uy3 := (c-s)*rad, (s+c)*ry
			xs = [4]float32{p.X + ux0, p.X + ux1, p.X + ux2, p.X + ux3}
			ys = [4]float32{p.Y + uy0, p.Y + uy1, p.Y + uy2, p.Y + uy3}
			sxs = [4]float32{-1.0, 1.0, -1.0, 1.0}
			sys = [4]float32{-1.0, -1.0, 1.0, 1.0}
		}

		minX := min(min(xs[0], xs[1]), min(xs[2], xs[3]))
		maxX := max(max(xs[0], xs[1]), max(xs[2], xs[3]))
		minY := min(min(ys[0], ys[1]), min(ys[2], ys[3]))
		maxY := max(max(ys[0], ys[1]), max(ys[2], ys[3]))
		ix0 := max(int(math.Floor(float64(minX))), cx0)
		iy0 := max(int(math.Floor(float64(minY))), cy0)
		ix1 := min(int(math.Ceil(float64(maxX))), cx1)
		iy1 := min(int(math.Ceil(float64(maxY))), cy1)
		if ix0 >= ix1 || iy0 >= iy1 {
			continue
		}

		if !r.sched.beginBlended(schedDest, ix0, iy0, ix1, iy1, imgs, r.particle2DShader, blendComposite, schedReadNone) {
			continue
		}
		col := [4]float32{p.R, p.G, p.B, p.Opacity}
		cus := [4]float32{p.Age, p.Seed, segLen, float32(p.Kind)}
		r.appendParticle2DQuad(xs, ys, sxs, sys, col, cus)

		// Tap bright emissive particles into the multi-octave Enhanced bloom layer!
		if r.glowActive() {
			r.glowParticle2D(p, xs, ys)
		}
	}
}

func (r *Renderer) appendParticle2DQuad(xs, ys, sxs, sys [4]float32, col, cus [4]float32) {
	s := &r.sched
	if s.curPhase < 0 || s.curClass != schedDest {
		return
	}
	b := &s.phases[s.curPhase].batch[schedDest]
	if len(b.runs) == 0 {
		return
	}
	run := &b.runs[len(b.runs)-1]
	if int(run.vLen)+quadVertices > schedRunVertexLimit {
		imgs, shader, blend, readSlot := run.imgs, run.shader, run.blend, run.readSlot
		b.openRun(imgs, shader, blend, readSlot)
		run = &b.runs[len(b.runs)-1]
	}
	base := uint32(run.vLen)
	nv := len(b.verts)
	if nv+quadVertices > cap(b.verts) {
		b.verts = s.growVerts(b.verts, max(nv+quadVertices, int(b.vHint)))
	}
	b.verts = b.verts[:nv+quadVertices]
	v := b.verts[nv : nv+quadVertices : nv+quadVertices]
	for i := 0; i < quadVertices; i++ {
		v[i] = ebiten.Vertex{
			DstX: s.txx(xs[i]), DstY: s.txy(ys[i]),
			SrcX: sxs[i], SrcY: sys[i],
			ColorR: col[0], ColorG: col[1], ColorB: col[2], ColorA: col[3],
			Custom0: cus[0], Custom1: cus[1], Custom2: cus[2], Custom3: cus[3],
		}
	}
	ni := len(b.idx)
	if ni+6 > cap(b.idx) {
		b.idx = s.growIdx(b.idx, max(ni+6, int(b.iHint)))
	}
	b.idx = b.idx[:ni+6]
	idx := b.idx[ni : ni+6 : ni+6]
	idx[0], idx[1], idx[2] = base, base+1, base+2
	idx[3], idx[4], idx[5] = base+1, base+2, base+3
	run.vLen += quadVertices
	run.iLen += 6
}

func (r *Renderer) glowParticle2D(p drawlist.Particle2D, xs, ys [4]float32) {
	var gain float32
	switch p.Kind {
	case drawlist.ParticleFlash:
		gain = 0.52 * (1.0 - p.Age) * r.effectGlowScale()
	case drawlist.ParticleFireball:
		gain = 0.34 * max(1.0-p.Age*1.25, 0) * r.effectGlowScale()
	case drawlist.ParticleShockwave:
		gain = 0.16 * (1.0 - p.Age) * r.effectGlowScale()
	case drawlist.ParticleFlame:
		gain = 0.28 * (1.0 - p.Age*0.7) * r.effectGlowScale()
	case drawlist.ParticleEmber:
		gain = 0.24 * (1.0 - p.Age) * r.effectGlowScale()
	case drawlist.ParticleNanoBeam:
		gain = 0.22 * r.nanoFamilyScale()
	case drawlist.ParticleNanoMote:
		gain = 0.14 * r.nanoFamilyScale()
	case drawlist.ParticleNanoSpark:
		gain = 0.20 * (1.0 - p.Age) * r.nanoFamilyScale()
	case drawlist.ParticleLaserBeam:
		gain = 0.32 * r.weaponGlowScale()
	case drawlist.ParticleLightningArc:
		gain = 0.36 * r.weaponGlowScale()
	case drawlist.ParticlePlasmaBolt:
		gain = 0.28 * r.weaponGlowScale()
	default:
		return
	}
	gain *= p.Opacity * glowGain
	if gain <= 0.004 {
		return
	}
	r.noteGlowViewScale()
	var sxScreen, syScreen [4]float32
	for i := 0; i < 4; i++ {
		sxScreen[i] = r.sched.txx(xs[i])
		syScreen[i] = r.sched.txy(ys[i])
	}
	cus := [4][4]float32{
		{-1, -1, gain, glowOpRadialRGB},
		{1, -1, gain, glowOpRadialRGB},
		{-1, 1, gain, glowOpRadialRGB},
		{1, 1, gain, glowOpRadialRGB},
	}
	r.glow.quad([4]*ebiten.Image{1: r.tables.atlas}, sxScreen, syScreen, [4]float32{}, [4]float32{},
		[4]float32{p.R, p.G, p.B, 1}, cus)
	r.glow.quads++
}

// sampleScene3DFogVis samples the bilinear fog visibility [0..1] prepared in
// st.mapGridBuf for a 3D world point (wx, wy, wz).
func (st *scene3DState) sampleScene3DFogVis(wx, wy, wz float32) float32 {
	if st == nil || st.gridW <= 0 || st.gridH <= 0 || len(st.mapGridBuf) < st.gridW*st.gridH*4 {
		return 1.0
	}
	fx := wx/32.0 - 0.5
	fz := (wz-wy*0.5)/32.0 - 0.5
	bx := int(math.Floor(float64(fx)))
	bz := int(math.Floor(float64(fz)))
	tx := fx - float32(bx)
	tz := fz - float32(bz)
	fetch := func(cx, cz int) float32 {
		cx = min(max(cx, 0), st.gridW-1)
		cz = min(max(cz, 0), st.gridH-1)
		return float32(st.mapGridBuf[(cz*st.gridW+cx)*4+2]) / 255.0
	}
	f00 := fetch(bx, bz)
	f10 := fetch(bx+1, bz)
	f01 := fetch(bx, bz+1)
	f11 := fetch(bx+1, bz+1)
	return (f00*(1-tx)+f10*tx)*(1-tz) + (f01*(1-tx)+f11*tx)*tz
}

// emitParticles3D projects procedural 3D particles into camera-clipped quads
// in st.prims (primTranslucent, op3DParticle) so flushScene3D sorts them
// back-to-front alongside translucent models, water, and 3D beams.
func (r *Renderer) emitParticles3D(sc *drawlist.Scene3D, view *camera.View3D) {
	if r == nil || len(sc.Particles) == 0 || r.s3d.particleShader == nil {
		return
	}
	st := &r.s3d
	rx, ry, rz := float32(view.Right[0]), float32(view.Right[1]), float32(view.Right[2])
	ux, uy, uz := float32(view.Up[0]), float32(view.Up[1]), float32(view.Up[2])
	fx, fy, fz := float32(view.Forward[0]), float32(view.Forward[1]), float32(view.Forward[2])

	type clipP3D struct {
		xc, yc, zc float64
		u, v       float32
	}

	for i := range sc.Particles {
		p := sc.Particles[i]
		if !r.particleFamilyEnabled(p.Family) || p.Opacity <= 0.001 || p.Radius <= 0.05 {
			continue
		}
		fog := st.sampleScene3DFogVis(p.X, p.Y, p.Z)
		if p.Segment {
			fog = max(fog, st.sampleScene3DFogVis(p.EndX, p.EndY, p.EndZ))
		}
		if fog <= 0.09 {
			continue
		}

		var corners [4][3]float32
		var uvs [4][2]float32
		segLen := float32(0)
		rad := p.Radius

		if p.PlaneAligned {
			corners = [4][3]float32{
				{p.X - rad, p.Y, p.Z - rad},
				{p.X + rad, p.Y, p.Z - rad},
				{p.X + rad, p.Y, p.Z + rad},
				{p.X - rad, p.Y, p.Z + rad},
			}
			uvs = [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
		} else if p.Segment {
			// Enforce a minimum screen-space half-width on thin energy beams & bolts so
			// distant lasers/lightning never sub-pixel alias when zoomed out.
			if view.Focal > 1.0 && (p.Kind == drawlist.ParticleLaserBeam || p.Kind == drawlist.ParticleLightningArc || p.Kind == drawlist.ParticlePlasmaBolt) {
				_, _, zMid := view.CameraSpace(float64(0.5*(p.X+p.EndX)), float64(0.5*(p.Y+p.EndY)), float64(0.5*(p.Z+p.EndZ)))
				if zMid > view.Near {
					minWorld := float32(2.4 * zMid / view.Focal)
					if rad < minWorld {
						rad = minWorld
					}
				}
			}
			dx, dy, dz := p.EndX-p.X, p.EndY-p.Y, p.EndZ-p.Z
			dist := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
			px := dy*fz - dz*fy
			py := dz*fx - dx*fz
			pz := dx*fy - dy*fx
			plen := float32(math.Sqrt(float64(px*px + py*py + pz*pz)))
			if dist > 0.15 && plen > 1e-4 {
				segLen = dist / rad
				invP := rad / plen
				px, py, pz = px*invP, py*invP, pz*invP
				invD := rad / dist
				tx, ty, tz := dx*invD, dy*invD, dz*invD
				sx, sy, sz := p.X-tx, p.Y-ty, p.Z-tz
				ex, ey, ez := p.EndX+tx, p.EndY+ty, p.EndZ+tz
				corners = [4][3]float32{
					{sx - px, sy - py, sz - pz},
					{ex - px, ey - py, ez - pz},
					{ex + px, ey + py, ez + pz},
					{sx + px, sy + py, sz + pz},
				}
				uvs = [4][2]float32{
					{-1, -1},
					{segLen + 1, -1},
					{segLen + 1, 1},
					{-1, 1},
				}
			}
		}

		if !p.PlaneAligned && segLen == 0 {
			c, s := float32(1.0), float32(0.0)
			if p.Spin != 0 {
				c = float32(math.Cos(float64(p.Spin)))
				s = float32(math.Sin(float64(p.Spin)))
			}
			axX, axY, axZ := (rx*c+ux*s)*rad, (ry*c+uy*s)*rad, (rz*c+uz*s)*rad
			ayX, ayY, ayZ := (-rx*s+ux*c)*rad, (-ry*s+uy*c)*rad, (-rz*s+uz*c)*rad
			corners = [4][3]float32{
				{p.X - axX + ayX, p.Y - axY + ayY, p.Z - axZ + ayZ},
				{p.X + axX + ayX, p.Y + axY + ayY, p.Z + axZ + ayZ},
				{p.X + axX - ayX, p.Y + axY - ayY, p.Z + axZ - ayZ},
				{p.X - axX - ayX, p.Y - axY - ayY, p.Z - axZ - ayZ},
			}
			uvs = [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
		}

		var raw [4]clipP3D
		allBehind := true
		var zSum float64
		for k := 0; k < 4; k++ {
			xc, yc, zc := view.CameraSpace(float64(corners[k][0]), float64(corners[k][1]), float64(corners[k][2]))
			if zc >= view.Near {
				allBehind = false
			}
			zSum += zc
			raw[k] = clipP3D{xc: xc, yc: yc, zc: zc, u: uvs[k][0], v: uvs[k][1]}
		}
		if allBehind {
			continue
		}

		near := view.Near
		var clipped [8]clipP3D
		cn := 0
		prev := raw[3]
		prevIn := prev.zc >= near
		for k := 0; k < 4; k++ {
			cur := raw[k]
			curIn := cur.zc >= near
			if curIn != prevIn {
				denom := cur.zc - prev.zc
				t := 0.0
				if math.Abs(denom) > 1e-9 {
					t = (near - prev.zc) / denom
				}
				tf := float32(t)
				if cn < len(clipped) {
					clipped[cn] = clipP3D{
						xc: prev.xc + (cur.xc-prev.xc)*t,
						yc: prev.yc + (cur.yc-prev.yc)*t,
						zc: near,
						u:  prev.u + (cur.u-prev.u)*tf,
						v:  prev.v + (cur.v-prev.v)*tf,
					}
					cn++
				}
			}
			if curIn && cn < len(clipped) {
				clipped[cn] = cur
				cn++
			}
			prev, prevIn = cur, curIn
		}
		if cn < 3 {
			continue
		}

		// Pack flat per-quad attributes cleanly into float32 vertex lanes.
		fogGain := min(max(fog, 0.12), 1.0)
		pr := p.R * fogGain
		pg := p.G * fogGain
		pb := p.B * fogGain
		opacity := min(max(p.Opacity*fogGain, 0.001), 0.999)
		packedKindOpacity := float32(p.Kind)*2.0 + opacity
		seedInt := float32(math.Floor(float64(min(max(p.Seed, 0.0), 1.0))*2047.0 + 0.5))
		packedSeedAge := seedInt + min(max(p.Age, 0.0005), 0.9995)
		customY := segLen
		if segLen <= 0 {
			softW := max(rad*0.75, 4.5)
			if p.PlaneAligned {
				softW = max(rad*0.22, 5.0)
			}
			customY = -softW
		}

		start := int32(len(st.primVerts))
		minSX, minSY := float32(1e9), float32(1e9)
		maxSX, maxSY := float32(-1e9), float32(-1e9)
		for k := 0; k < cn; k++ {
			cv := clipped[k]
			invZ := float32(1.0 / cv.zc)
			scale := view.Focal / cv.zc
			sx := float32(view.CenterX + cv.xc*scale)
			sy := float32(view.CenterY - cv.yc*scale)
			minSX, maxSX = min(minSX, sx), max(maxSX, sx)
			minSY, maxSY = min(minSY, sy), max(maxSY, sy)
			st.primVerts = append(st.primVerts, ebiten.Vertex{
				DstX:    sx,
				DstY:    sy,
				SrcX:    cv.u * invZ,
				SrcY:    cv.v * invZ,
				ColorR:  pr,
				ColorG:  pg,
				ColorB:  pb,
				ColorA:  packedKindOpacity,
				Custom0: packedSeedAge,
				Custom1: customY,
				Custom2: invZ,
				Custom3: 0, // resolved to depth24 in flushScene3D
			})
		}
		if maxSX < 0 || minSX > float32(r.w) || maxSY < 0 || minSY > float32(r.h) {
			st.primVerts = st.primVerts[:start]
			continue
		}
		bias := float32(3.5)
		if p.PlaneAligned {
			bias = 6.5
		}
		st.prims = append(st.prims, prim3D{
			vertStart: start,
			vertCount: int8(cn),
			kind:      primTranslucent,
			op:        op3DParticle,
			sortZ:     float32(zSum * 0.25),
			depthBias: bias,
			tie:       1200 + int32(i),
			src2:      r.tables.atlas,
		})
	}
}
