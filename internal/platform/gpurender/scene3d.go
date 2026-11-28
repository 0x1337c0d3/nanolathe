package gpurender

import (
	"cmp"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

type primKind3D uint8

const (
	primOpaqueTerrain primKind3D = iota
	primOpaqueModel
	primGroundLayer // ground decals & 3D ground shadows (under water & effects)
	primWaterLayer  // horizontal water/lava quads (non-overlapping single pass)
	primTranslucent // translucent ghosts, explosions, smoke, 3D lines
)

type prim3D struct {
	vertStart int32
	vertCount int8
	kind      primKind3D
	op        uint8
	sortZ     float32
	depthBias float32
	tie       int32
	src2      *ebiten.Image
}

type clipVert3D struct {
	xc, yc, zc float64
	mapX, mapZ float32
	c0, c1     float32
	r, g       float32
	op         uint8
}

type opaqueRun3D struct {
	src2   *ebiten.Image
	vStart int
	vCount int
	iStart int
	iCount int
}

type scene3DState struct {
	shader         *ebiten.Shader
	depthShader    *ebiten.Shader
	particleShader *ebiten.Shader

	depth  [2]*ebiten.Image
	depthW int
	depthH int

	terrain     *world.Terrain
	tileAtlas   *tileAtlas
	mapGridTex  *ebiten.Image
	gridW       int
	gridH       int
	mapGridBuf  []byte
	mapGridSent []byte

	primVerts []ebiten.Vertex
	prims     []prim3D

	terrainVerts []ebiten.Vertex
	terrainIdx   []uint32
	terrainRuns  []opaqueRun3D

	modelVerts []ebiten.Vertex
	modelIdx   []uint32
	modelRuns  []opaqueRun3D
	modelOrder []int32
	srcOrder   []*ebiten.Image

	groundOrder []int32
	waterOrder  []int32
	transOrder  []int32
	batchVerts  []ebiten.Vertex
	batchIdx    []uint32

	depthOpts    ebiten.DrawTrianglesShaderOptions
	shadeOpts    ebiten.DrawTrianglesShaderOptions
	particleOpts ebiten.DrawTrianglesShaderOptions

	heights []float32
	shades  []float32
	slopes  []float32
}

func (s *scene3DState) resetSources(retire func(*ebiten.Image)) {
	if s.tileAtlas != nil {
		for _, img := range s.tileAtlas.pages {
			retire(img)
		}
		s.tileAtlas = nil
	}
	if s.mapGridTex != nil {
		retire(s.mapGridTex)
		s.mapGridTex = nil
	}
	for i := range s.depth {
		if s.depth[i] != nil {
			retire(s.depth[i])
			s.depth[i] = nil
		}
	}
	s.depthW, s.depthH = 0, 0
	s.terrain = nil
	s.gridW, s.gridH = 0, 0
	s.mapGridSent = s.mapGridSent[:0]
}

func (s *scene3DState) ensureDepthPlanes(w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if s.depth[0] != nil && s.depth[1] != nil && s.depthW == w && s.depthH == h {
		return true
	}
	for i := range s.depth {
		if s.depth[i] != nil {
			s.depth[i].Deallocate()
			s.depth[i] = nil
		}
	}
	s.depth[0] = newRendererImage(w, h)
	s.depth[1] = newRendererImage(w, h)
	s.depthW, s.depthH = w, h
	return true
}

func (r *Renderer) ensureScene3DTerrain(sc *drawlist.Scene3D) bool {
	t := sc.Terrain
	if t == nil || t.CellW < 2 || t.CellH < 2 || len(t.TileSet) == 0 || len(t.TileIndices) == 0 {
		return false
	}
	st := &r.s3d
	gw, gh := int(t.CellW/2), int(t.CellH/2)
	if gw <= 0 || gh <= 0 || len(t.TileIndices) < gw*gh {
		return false
	}
	if st.terrain != t || st.tileAtlas == nil || len(st.tileAtlas.pages) == 0 {
		if st.tileAtlas != nil {
			for _, p := range st.tileAtlas.pages {
				if p != nil {
					p.Deallocate()
				}
			}
		}
		st.tileAtlas = buildTileAtlas(t, nil, camera.ViewScaleNative)
		st.terrain = t
		st.mapGridSent = st.mapGridSent[:0]
		st.precomputeTerrainRelief(t)
	}
	if st.tileAtlas == nil || len(st.tileAtlas.pages) == 0 || st.tileAtlas.pages[0] == nil {
		return false
	}
	if st.mapGridTex == nil || st.gridW != gw || st.gridH != gh {
		if st.mapGridTex != nil {
			st.mapGridTex.Deallocate()
		}
		st.mapGridTex = newRendererImage(gw, gh)
		st.gridW, st.gridH = gw, gh
		st.mapGridSent = st.mapGridSent[:0]
	}

	need := gw * gh * 4
	if cap(st.mapGridBuf) < need {
		st.mapGridBuf = make([]byte, need)
	}
	buf := st.mapGridBuf[:need]
	cols := st.tileAtlas.cols
	if cols < 1 {
		cols = 1
	}

	fogValid := sc.FogValid && sc.FogW > 0 && sc.FogH > 0 &&
		len(sc.FogCh0) >= int(sc.FogW*sc.FogH) && len(sc.FogCh1) >= int(sc.FogW*sc.FogH)

	for tz := 0; tz < gh; tz++ {
		for tx := 0; tx < gw; tx++ {
			ti := int(t.TileIndices[tz*gw+tx])
			if ti < 0 || ti >= st.tileAtlas.count {
				ti = 0
			}
			col := byte(ti % cols)
			row := byte(ti / cols)
			vis := byte(255)
			if fogValid {
				fx := int32(tx) - sc.FogOriginX
				fz := int32(tz) - sc.FogOriginZ
				if fx >= 0 && fx < sc.FogW && fz >= 0 && fz < sc.FogH {
					fi := int(fz*sc.FogW + fx)
					ch0 := sc.FogCh0[fi]
					ch1 := sc.FogCh1[fi]
					if ch0 >= 15 {
						vis = 18
					} else if ch0 > 0 {
						vis = byte(255 - int(ch0)*15)
					} else if ch1 >= 15 {
						vis = 134
					} else if ch1 > 0 {
						vis = byte(255 - int(ch1)*8)
					}
				}
			}
			off := (tz*gw + tx) * 4
			buf[off+0] = col
			buf[off+1] = row
			buf[off+2] = vis
			buf[off+3] = 255
		}
	}

	changed := len(st.mapGridSent) != len(buf)
	if !changed {
		for i := range buf {
			if st.mapGridSent[i] != buf[i] {
				changed = true
				break
			}
		}
	}
	if changed {
		st.mapGridTex.WritePixels(buf)
		st.mapGridSent = append(st.mapGridSent[:0], buf...)
	}
	return true
}

func (st *scene3DState) precomputeTerrainRelief(t *world.Terrain) {
	cw, ch := int(t.CellW), int(t.CellH)
	n := cw * ch
	if cap(st.heights) < n {
		st.heights = make([]float32, n)
	}
	st.heights = st.heights[:n]
	if cap(st.shades) < n {
		st.shades = make([]float32, n)
	}
	st.shades = st.shades[:n]
	if cap(st.slopes) < n {
		st.slopes = make([]float32, n)
	}
	st.slopes = st.slopes[:n]

	for i := 0; i < n && i < len(t.Plot); i++ {
		st.heights[i] = float32(t.Plot[i].Height())
	}

	const sunX, sunY, sunZ = -0.45, 0.78, -0.43
	at := func(cx, cz int) float32 {
		if cx < 0 {
			cx = 0
		} else if cx >= cw {
			cx = cw - 1
		}
		if cz < 0 {
			cz = 0
		} else if cz >= ch {
			cz = ch - 1
		}
		return st.heights[cz*cw+cx]
	}
	for cz := 0; cz < ch; cz++ {
		for cx := 0; cx < cw; cx++ {
			dhdx := (at(cx+1, cz) - at(cx-1, cz)) / 32.0
			dhdz := (at(cx, cz+1) - at(cx, cz-1)) / 32.0
			nx, ny, nz := -dhdx*1.35, float32(1.0), -dhdz*1.35
			invL := float32(1.0 / math.Sqrt(float64(nx*nx+ny*ny+nz*nz)))
			nx, ny, nz = nx*invL, ny*invL, nz*invL
			ndotl := nx*sunX + ny*sunY + nz*sunZ
			shade := 1.0 + 0.34*(ndotl-sunY)
			if shade < 0.64 {
				shade = 0.64
			} else if shade > 1.18 {
				shade = 1.18
			}
			st.shades[cz*cw+cx] = shade
			grad := float32(math.Hypot(float64(dhdx), float64(dhdz)))
			slope := (grad - 0.22) / 0.95
			if slope < 0 {
				slope = 0
			} else if slope > 1 {
				slope = 1
			}
			st.slopes[cz*cw+cx] = slope
		}
	}
}

// Scene3D executes the 24-bit GPU Z-buffered 3D world render pass onto r.surfaces[0].
func (r *Renderer) Scene3D(sc drawlist.Scene3D) {
	if r == nil || r.surfaces[0] == nil || r.s3d.shader == nil || r.s3d.depthShader == nil || r.tables.atlas == nil {
		return
	}
	r.submitSchedule()
	if !r.ensureScene3DTerrain(&sc) {
		return
	}
	st := &r.s3d
	if !st.ensureDepthPlanes(r.w, r.h) {
		return
	}

	st.primVerts = st.primVerts[:0]
	st.prims = st.prims[:0]

	view := sc.View
	if view.Focal <= 0 {
		view = (&camera.Camera{ViewW: int32(r.w), ViewH: int32(r.h)}).ResolveView3D()
	}

	// 1. Draw atmospheric sky / tabletop backdrop immediately.
	r.drawSkyBackdrop3D(&view)

	// 2. Emit terrain mesh, map-edge rocky tabletop skirts, and water/lava plane.
	r.emitTerrainAndWater3D(&sc, &view)

	// 3. Emit 3DO unit/feature/projectile/debris faces and 3D ground shadows.
	r.emitFaces3D(&sc, &view)

	// 4. Emit 2D GAF features (ground decals + vertical billboards) and effects.
	r.emitBillboards3D(&sc, &view)

	// 5. Emit 3D world lines (lasers, beams, selection quads, range rings).
	r.emitLines3D(&sc, &view)

	// 5b. Emit procedural 3D soft particles (explosions, smoke, steam, nanolathing).
	r.emitParticles3D(&sc, &view)

	// 6. Run 24-bit Metal GPU Z-prepass, early-Z opaque shade, and Z-tested translucents.
	r.flushScene3D(&view)
}

func (r *Renderer) drawSkyBackdrop3D(view *camera.View3D) {
	st := &r.s3d
	w, h := float32(r.w), float32(r.h)
	topR, topG, topB := float32(0.055), float32(0.075), float32(0.115)
	midR, midG, midB := float32(0.135), float32(0.175), float32(0.235)
	botR, botG, botB := float32(0.045), float32(0.055), float32(0.075)
	horizonY := float32(view.CenterY) - float32(math.Tan(view.Pitch)*view.Focal)
	horizonY = max(-h*0.25, min(h*0.85, horizonY))

	st.batchVerts = st.batchVerts[:0]
	st.batchIdx = st.batchIdx[:0]
	addBand := func(y0, y1, r0, g0, b0, r1, g1, b1 float32) {
		if y1 <= y0 {
			return
		}
		base := uint32(len(st.batchVerts))
		st.batchVerts = append(st.batchVerts,
			ebiten.Vertex{DstX: 0, DstY: y0, ColorR: r0, ColorG: g0, ColorB: b0, ColorA: 1, Custom3: -1},
			ebiten.Vertex{DstX: w, DstY: y0, ColorR: r0, ColorG: g0, ColorB: b0, ColorA: 1, Custom3: -1},
			ebiten.Vertex{DstX: w, DstY: y1, ColorR: r1, ColorG: g1, ColorB: b1, ColorA: 1, Custom3: -1},
			ebiten.Vertex{DstX: 0, DstY: y1, ColorR: r1, ColorG: g1, ColorB: b1, ColorA: 1, Custom3: -1},
		)
		st.batchIdx = append(st.batchIdx, base, base+1, base+2, base, base+2, base+3)
	}
	if horizonY > 0 {
		addBand(0, min(horizonY, h), topR, topG, topB, midR, midG, midB)
	}
	if horizonY < h {
		addBand(max(horizonY, 0), h, midR, midG, midB, botR, botG, botB)
	}
	if len(st.batchIdx) == 0 {
		return
	}
	sOpts := &st.shadeOpts
	if sOpts.Uniforms == nil {
		sOpts.Uniforms = make(map[string]any, 3)
	}
	sOpts.Blend = ebiten.BlendCopy
	sOpts.Uniforms["DepthTie"] = float32(8.0)
	sOpts.Uniforms["GridW"] = float32(st.gridW)
	sOpts.Uniforms["GridH"] = float32(st.gridH)
	sOpts.Images[0] = r.tables.atlas
	sOpts.Images[1] = st.mapGridTex
	sOpts.Images[2] = st.depth[0]
	sOpts.Images[3] = st.tileAtlas.pages[0]
	r.surfaces[0].DrawTrianglesShader32(st.batchVerts, st.batchIdx, st.shader, sOpts)
	r.frameDraws++
}

func (r *Renderer) emitClippedPoly3D(
	view *camera.View3D,
	poly []clipVert3D,
	kind primKind3D,
	sortZ, depthBias float32,
	tie int32,
	src2 *ebiten.Image,
) {
	n := len(poly)
	if n < 3 {
		return
	}
	near := view.Near
	var clipped [12]clipVert3D
	cn := 0
	prev := poly[n-1]
	prevIn := prev.zc >= near
	for i := 0; i < n; i++ {
		cur := poly[i]
		curIn := cur.zc >= near
		if curIn != prevIn {
			denom := cur.zc - prev.zc
			t := 0.0
			if math.Abs(denom) > 1e-9 {
				t = (near - prev.zc) / denom
			}
			tf := float32(t)
			if cn < len(clipped) {
				clipped[cn] = clipVert3D{
					xc:   prev.xc + (cur.xc-prev.xc)*t,
					yc:   prev.yc + (cur.yc-prev.yc)*t,
					zc:   near,
					mapX: prev.mapX + (cur.mapX-prev.mapX)*tf,
					mapZ: prev.mapZ + (cur.mapZ-prev.mapZ)*tf,
					c0:   prev.c0 + (cur.c0-prev.c0)*tf,
					c1:   prev.c1 + (cur.c1-prev.c1)*tf,
					r:    prev.r + (cur.r-prev.r)*tf,
					g:    prev.g + (cur.g-prev.g)*tf,
					op:   cur.op,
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
		return
	}

	st := &r.s3d
	start := int32(len(st.primVerts))
	minSX, minSY := float32(1e9), float32(1e9)
	maxSX, maxSY := float32(-1e9), float32(-1e9)
	op := clipped[0].op
	opF := float32(op)

	for i := 0; i < cn; i++ {
		cv := clipped[i]
		invZ := float32(1.0 / cv.zc)
		scale := view.Focal / cv.zc
		sx := float32(view.CenterX + cv.xc*scale)
		sy := float32(view.CenterY - cv.yc*scale)
		if sx < minSX {
			minSX = sx
		}
		if sx > maxSX {
			maxSX = sx
		}
		if sy < minSY {
			minSY = sy
		}
		if sy > maxSY {
			maxSY = sy
		}
		colG := cv.g
		if op == op3DTerrain {
			colG = cv.g * invZ
		}
		st.primVerts = append(st.primVerts, ebiten.Vertex{
			DstX:    sx,
			DstY:    sy,
			SrcX:    cv.mapX * invZ,
			SrcY:    cv.mapZ * invZ,
			ColorR:  cv.r * invZ,
			ColorG:  colG,
			ColorB:  opF,
			ColorA:  1,
			Custom0: cv.c0 * invZ,
			Custom1: cv.c1 * invZ,
			Custom2: invZ,
			Custom3: 0, // filled with normalized 24-bit affine depth in flushScene3D
		})
	}
	if maxSX < 0 || minSX > float32(r.w) || maxSY < 0 || minSY > float32(r.h) {
		st.primVerts = st.primVerts[:start]
		return
	}
	if src2 == nil {
		src2 = r.tables.atlas
	}
	st.prims = append(st.prims, prim3D{
		vertStart: start,
		vertCount: int8(cn),
		kind:      kind,
		op:        op,
		sortZ:     sortZ,
		depthBias: depthBias,
		tie:       tie,
		src2:      src2,
	})
}

func (r *Renderer) emitTerrainAndWater3D(sc *drawlist.Scene3D, view *camera.View3D) {
	t := sc.Terrain
	st := &r.s3d
	cw, ch := int(t.CellW), int(t.CellH)
	if cw < 2 || ch < 2 {
		return
	}
	sea := float32(t.SeaLevel)
	hasWater := t.SeaLevel > 0 || t.LavaWorld
	isLava := float32(0)
	if t.LavaWorld {
		isLava = 1
	}
	timePhase := float32(sc.Water.Tick%3600)/30.0 + float32(sc.Water.Fraction16)/(65536.0*30.0)

	dist := math.Hypot(math.Hypot(view.Eye[0]-view.Target[0], view.Eye[1]-view.Target[1]), view.Eye[2]-view.Target[2])
	step := 1
	if dist > 4800 {
		step = 4
	} else if dist > 2300 {
		step = 2
	}

	halfTanX := (float64(r.w) * 0.55) / view.Focal
	halfTanY := (float64(r.h) * 0.55) / view.Focal

	chunkVisible := func(x0, z0, x1, z1 float64) bool {
		allBehind := true
		allLeft, allRight, allTop, allBot := true, true, true, true
		for ix := 0; ix < 2; ix++ {
			wx := x0
			if ix == 1 {
				wx = x1
			}
			for iy := 0; iy < 2; iy++ {
				wy := -48.0
				if iy == 1 {
					wy = 256.0
				}
				for iz := 0; iz < 2; iz++ {
					wz := z0
					if iz == 1 {
						wz = z1
					}
					xc, yc, zc := view.CameraSpace(wx, wy, wz)
					if zc >= view.Near {
						allBehind = false
					}
					spanZ := max(zc, view.Near)
					if xc >= -spanZ*halfTanX {
						allLeft = false
					}
					if xc <= spanZ*halfTanX {
						allRight = false
					}
					if yc <= spanZ*halfTanY {
						allTop = false
					}
					if yc >= -spanZ*halfTanY {
						allBot = false
					}
				}
			}
		}
		return !allBehind && !allLeft && !allRight && !allTop && !allBot
	}

	cellAt := func(cx, cz int) (h, shade, slope float32) {
		if cx >= cw {
			cx = cw - 1
		}
		if cz >= ch {
			cz = ch - 1
		}
		idx := cz*cw + cx
		return st.heights[idx], st.shades[idx], st.slopes[idx]
	}

	const chunkCells = 8
	chunkStep := max(chunkCells, step*4)
	var quad [4]clipVert3D

	maxCellX := max(cw-3, 1)
	maxCellZ := max(ch-8, 1)

	for bz := 0; bz < maxCellZ; bz += chunkStep {
		ez := min(bz+chunkStep, maxCellZ)
		z0f, z1f := float64(bz*16), float64(ez*16)
		for bx := 0; bx < maxCellX; bx += chunkStep {
			ex := min(bx+chunkStep, maxCellX)
			x0f, x1f := float64(bx*16), float64(ex*16)
			if !chunkVisible(x0f, z0f, x1f, z1f) {
				continue
			}
			for cz := bz; cz < ez; cz += step {
				nz := min(cz+step, maxCellZ)
				wz0, wz1 := float32(cz*16), float32(nz*16)
				for cx := bx; cx < ex; cx += step {
					nx := min(cx+step, maxCellX)
					wx0, wx1 := float32(cx*16), float32(nx*16)

					h00, s00, sl00 := cellAt(cx, cz)
					h10, s10, sl10 := cellAt(nx, cz)
					h11, s11, sl11 := cellAt(nx, nz)
					h01, s01, sl01 := cellAt(cx, nz)

					xc00, yc00, zc00 := view.CameraSpace(float64(wx0), float64(h00), float64(wz0))
					xc10, yc10, zc10 := view.CameraSpace(float64(wx1), float64(h10), float64(wz0))
					xc11, yc11, zc11 := view.CameraSpace(float64(wx1), float64(h11), float64(wz1))
					xc01, yc01, zc01 := view.CameraSpace(float64(wx0), float64(h01), float64(wz1))

					if zc00 < view.Near && zc10 < view.Near && zc11 < view.Near && zc01 < view.Near {
						continue
					}

					sub00 := max(sea-h00, 0)
					sub10 := max(sea-h10, 0)
					sub11 := max(sea-h11, 0)
					sub01 := max(sea-h01, 0)

					quad[0] = clipVert3D{xc: xc00, yc: yc00, zc: zc00, mapX: wx0, mapZ: wz0 - h00*0.5, c0: h00, c1: sl00, r: s00, g: sub00, op: op3DTerrain}
					quad[1] = clipVert3D{xc: xc10, yc: yc10, zc: zc10, mapX: wx1, mapZ: wz0 - h10*0.5, c0: h10, c1: sl10, r: s10, g: sub10, op: op3DTerrain}
					quad[2] = clipVert3D{xc: xc11, yc: yc11, zc: zc11, mapX: wx1, mapZ: wz1 - h11*0.5, c0: h11, c1: sl11, r: s11, g: sub11, op: op3DTerrain}
					quad[3] = clipVert3D{xc: xc01, yc: yc01, zc: zc01, mapX: wx0, mapZ: wz1 - h01*0.5, c0: h01, c1: sl01, r: s01, g: sub01, op: op3DTerrain}

					avgZ := float32(0.25 * (zc00 + zc10 + zc11 + zc01))
					r.emitClippedPoly3D(view, quad[:], primOpaqueTerrain, avgZ, 0, 0, nil)

					if hasWater && (h00 < sea || h10 < sea || h11 < sea || h01 < sea) {
						wxc00, wyc00, wzc00 := view.CameraSpace(float64(wx0), float64(sea), float64(wz0))
						wxc10, wyc10, wzc10 := view.CameraSpace(float64(wx1), float64(sea), float64(wz0))
						wxc11, wyc11, wzc11 := view.CameraSpace(float64(wx1), float64(sea), float64(wz1))
						wxc01, wyc01, wzc01 := view.CameraSpace(float64(wx0), float64(sea), float64(wz1))
						d00 := max(sea-h00, 0)
						d10 := max(sea-h10, 0)
						d11 := max(sea-h11, 0)
						d01 := max(sea-h01, 0)
						quad[0] = clipVert3D{xc: wxc00, yc: wyc00, zc: wzc00, mapX: wx0, mapZ: wz0 - sea*0.5, c0: timePhase, c1: isLava, r: d00, g: 1, op: op3DWater}
						quad[1] = clipVert3D{xc: wxc10, yc: wyc10, zc: wzc10, mapX: wx1, mapZ: wz0 - sea*0.5, c0: timePhase, c1: isLava, r: d10, g: 1, op: op3DWater}
						quad[2] = clipVert3D{xc: wxc11, yc: wyc11, zc: wzc11, mapX: wx1, mapZ: wz1 - sea*0.5, c0: timePhase, c1: isLava, r: d11, g: 1, op: op3DWater}
						quad[3] = clipVert3D{xc: wxc01, yc: wyc01, zc: wzc01, mapX: wx0, mapZ: wz1 - sea*0.5, c0: timePhase, c1: isLava, r: d01, g: 1, op: op3DWater}
						wAvgZ := float32(0.25 * (wzc00 + wzc10 + wzc11 + wzc01))
						r.emitClippedPoly3D(view, quad[:], primWaterLayer, wAvgZ, 0.30, 100, nil)
					}
				}
			}
		}
	}

	r.emitMapSkirts3D(t, view, step, maxCellX, maxCellZ)
}

func (r *Renderer) emitMapSkirts3D(t *world.Terrain, view *camera.View3D, step, maxCellX, maxCellZ int) {
	st := &r.s3d
	cw := int(t.CellW)
	const baseElev = float32(-48.0)
	sea := float32(t.SeaLevel)
	var quad [4]clipVert3D

	emitEdgeQuad := func(ax, ay, az, bx, by, bz, shade float32) {
		xc0, yc0, zc0 := view.CameraSpace(float64(ax), float64(ay), float64(az))
		xc1, yc1, zc1 := view.CameraSpace(float64(bx), float64(by), float64(bz))
		xc2, yc2, zc2 := view.CameraSpace(float64(bx), float64(baseElev), float64(bz))
		xc3, yc3, zc3 := view.CameraSpace(float64(ax), float64(baseElev), float64(az))
		if zc0 < view.Near && zc1 < view.Near && zc2 < view.Near && zc3 < view.Near {
			return
		}
		quad[0] = clipVert3D{xc: xc0, yc: yc0, zc: zc0, mapX: ax, mapZ: az - ay*0.5, c0: ay, r: shade, g: 1, op: op3DSkirt}
		quad[1] = clipVert3D{xc: xc1, yc: yc1, zc: zc1, mapX: bx, mapZ: bz - by*0.5, c0: by, r: shade, g: 1, op: op3DSkirt}
		quad[2] = clipVert3D{xc: xc2, yc: yc2, zc: zc2, mapX: bx, mapZ: bz - baseElev*0.5, c0: baseElev, r: shade * 0.65, g: 1, op: op3DSkirt}
		quad[3] = clipVert3D{xc: xc3, yc: yc3, zc: zc3, mapX: ax, mapZ: az - baseElev*0.5, c0: baseElev, r: shade * 0.65, g: 1, op: op3DSkirt}
		avgZ := float32(0.25 * (zc0 + zc1 + zc2 + zc3))
		r.emitClippedPoly3D(view, quad[:], primOpaqueTerrain, avgZ, 0, -100, nil)
	}

	topH := func(cx, cz int) float32 {
		return max(st.heights[cz*cw+cx], sea)
	}
	maxZ := float32(maxCellZ * 16)
	maxX := float32(maxCellX * 16)
	for cx := 0; cx < maxCellX; cx += step {
		nx := min(cx+step, maxCellX)
		emitEdgeQuad(float32(cx*16), topH(cx, 0), 0, float32(nx*16), topH(nx, 0), 0, 0.82)
		emitEdgeQuad(float32(nx*16), topH(nx, maxCellZ), maxZ, float32(cx*16), topH(cx, maxCellZ), maxZ, 0.96)
	}
	for cz := 0; cz < maxCellZ; cz += step {
		nz := min(cz+step, maxCellZ)
		emitEdgeQuad(0, topH(0, nz), float32(nz*16), 0, topH(0, cz), float32(cz*16), 1.05)
		emitEdgeQuad(maxX, topH(maxCellX, cz), float32(cz*16), maxX, topH(maxCellX, nz), float32(nz*16), 0.75)
	}
}

func (r *Renderer) emitFaces3D(sc *drawlist.Scene3D, view *camera.View3D) {
	var poly [12]clipVert3D

	for fi := range sc.Faces {
		f := &sc.Faces[fi]
		cnt := int(f.VertCount)
		if cnt < 3 || int(f.VertStart)+cnt > len(sc.Verts) {
			continue
		}
		if cnt > len(poly) {
			cnt = len(poly)
		}
		verts := sc.Verts[f.VertStart : int(f.VertStart)+cnt]

		if !f.Shadow && !f.NoCull {
			v0, v1, v2 := verts[0], verts[1], verts[2]
			ax, ay, az := float64(v1.X-v0.X), float64(v1.Y-v0.Y), float64(v1.Z-v0.Z)
			bx, by, bz := float64(v2.X-v0.X), float64(v2.Y-v0.Y), float64(v2.Z-v0.Z)
			nx := by*az - bz*ay
			ny := bz*ax - bx*az
			nz := bx*ay - by*ax
			cx := float64(v0.X) - view.Eye[0]
			cy := float64(v0.Y) - view.Eye[1]
			cz := float64(v0.Z) - view.Eye[2]
			if nx*cx+ny*cy+nz*cz > 0 {
				continue
			}
		}

		var slot modelTextureSlot
		textured := false
		if !f.Shadow && f.Texture != nil {
			slot = r.modelTextureFor(f.Texture)
			textured = slot.img != nil && slot.w > 0 && slot.h > 0
		}

		opacity := f.Opacity
		if opacity <= 0 {
			opacity = 1
		}

		var zSum float64
		allBehind := true
		for i := 0; i < cnt; i++ {
			v := verts[i]
			xc, yc, zc := view.CameraSpace(float64(v.X), float64(v.Y), float64(v.Z))
			if zc >= view.Near {
				allBehind = false
			}
			zSum += zc
			mapX := v.X
			mapZ := v.Z - v.Y*0.5
			if f.Shadow {
				poly[i] = clipVert3D{
					xc: xc, yc: yc, zc: zc,
					mapX: mapX, mapZ: mapZ,
					r: -1.0, g: opacity,
					op: op3DFlat,
				}
			} else if textured {
				u := float32(slot.x) + max(0, min(float32(slot.w-1), v.U))
				vv := float32(slot.y) + max(0, min(float32(slot.h-1), v.V))
				poly[i] = clipVert3D{
					xc: xc, yc: yc, zc: zc,
					mapX: mapX, mapZ: mapZ,
					c0: u, c1: vv,
					r: v.Shade, g: opacity,
					op: op3DModelTex,
				}
			} else {
				poly[i] = clipVert3D{
					xc: xc, yc: yc, zc: zc,
					mapX: mapX, mapZ: mapZ,
					c0: float32(f.Color),
					r:  v.Shade, g: opacity,
					op: op3DFlat,
				}
			}
		}
		if allBehind {
			continue
		}
		avgZ := float32(zSum / float64(cnt))
		var src2 *ebiten.Image
		if textured {
			src2 = slot.img
		}
		if f.Shadow {
			r.emitClippedPoly3D(view, poly[:cnt], primGroundLayer, avgZ-0.5, 5.0, f.TieOrder, nil)
		} else if opacity < 0.999 {
			r.emitClippedPoly3D(view, poly[:cnt], primTranslucent, avgZ-1.0, 1.5, f.TieOrder, src2)
		} else {
			r.emitClippedPoly3D(view, poly[:cnt], primOpaqueModel, avgZ, 0, f.TieOrder, src2)
		}
	}
}

func (r *Renderer) emitBillboards3D(sc *drawlist.Scene3D, view *camera.View3D) {
	st := &r.s3d
	var quad [4]clipVert3D

	rx, ry, rz := float32(view.Right[0]), float32(view.Right[1]), float32(view.Right[2])
	ux, uy, uz := float32(view.Up[0]), float32(view.Up[1]), float32(view.Up[2])

	// Horizontal camera-forward unit vector for keeping grounded sprite bases above terrain.
	fwdXZLen := math.Hypot(view.Forward[0], view.Forward[2])
	var towardCamX, towardCamZ float32
	if fwdXZLen > 1e-4 {
		towardCamX = float32(-view.Forward[0] / fwdXZLen)
		towardCamZ = float32(-view.Forward[2] / fwdXZLen)
	}

	for i := range sc.Billboards {
		bb := &sc.Billboards[i]
		if bb.ParticleFamily != drawlist.ParticleFamilyNone && r.particleFamilyEnabled(bb.ParticleFamily) {
			continue
		}
		if bb.Frame == nil {
			w := max(bb.Width, 2.0) * 0.5
			cx, cy, cz := bb.X, bb.Y, bb.Z
			upX, upY, upZ := ux*w, uy*w, uz*w
			rtX, rtY, rtZ := rx*w, ry*w, rz*w
			corners := [4][3]float32{
				{cx - rtX + upX, cy - rtY + upY, cz - rtZ + upZ},
				{cx + rtX + upX, cy + rtY + upY, cz + rtZ + upZ},
				{cx + rtX - upX, cy + rtY - upY, cz + rtZ - upZ},
				{cx - rtX - upX, cy - rtY - upY, cz - rtZ - upZ},
			}
			var zSum float64
			for k, p := range corners {
				xc, yc, zc := view.CameraSpace(float64(p[0]), float64(p[1]), float64(p[2]))
				zSum += zc
				quad[k] = clipVert3D{
					xc: xc, yc: yc, zc: zc,
					mapX: p[0], mapZ: p[2] - p[1]*0.5,
					c0: float32(bb.Color),
					r:  1.15, g: 1.0,
					op: op3DFlat,
				}
			}
			r.emitClippedPoly3D(view, quad[:], primOpaqueModel, float32(zSum*0.25), 0, 500+int32(i), nil)
			continue
		}

		slot := r.modelTextureFor(bb.Frame)
		if slot.img == nil || slot.w <= 0 || slot.h <= 0 {
			continue
		}

		w := bb.Width
		h := bb.Height
		if w <= 0 {
			w = float32(bb.Frame.Width)
		}
		if h <= 0 {
			h = float32(bb.Frame.Height)
		}

		opacity := float32(1.0)
		lightMode := float32(0.0)
		switch bb.Kind {
		case drawlist.BlitTinted:
			opacity = 0.55
		case drawlist.BlitLit:
			lightMode = float32(bb.LightRow) + 1.0
		case drawlist.BlitFeatureShadow:
			lightMode = -1.0
			opacity = 0.42
		case drawlist.BlitFeatureNormal:
			if bb.Trans {
				opacity = 0.55
			}
			if bb.CharAmount > 0.001 {
				lightMode = -2.0 - min(bb.CharAmount, 1.0)
			}
		}

		u0 := float32(slot.x)
		v0 := float32(slot.y)
		u1 := float32(slot.x + slot.w - 1)
		v1 := float32(slot.y + slot.h - 1)
		uvs := [4][2]float32{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}

		var corners [4][3]float32
		kind := primOpaqueModel
		depthBias := float32(0.0)

		if bb.GroundDecal {
			kind = primGroundLayer
			depthBias = 5.5
			x0 := bb.X - bb.OffsetX
			z0 := bb.Z - bb.OffsetY
			x1 := x0 + w
			z1 := z0 + h
			sampleY := func(px, pz float32) float32 {
				if sc.Terrain == nil {
					return bb.Y
				}
				cx := int(px / 16)
				cz := int(pz / 16)
				if cx < 0 {
					cx = 0
				} else if cx >= int(sc.Terrain.CellW) {
					cx = int(sc.Terrain.CellW) - 1
				}
				if cz < 0 {
					cz = 0
				} else if cz >= int(sc.Terrain.CellH) {
					cz = int(sc.Terrain.CellH) - 1
				}
				return st.heights[cz*int(sc.Terrain.CellW)+cx] + 0.45
			}
			corners = [4][3]float32{
				{x0, sampleY(x0, z0), z0},
				{x1, sampleY(x1, z0), z0},
				{x1, sampleY(x1, z1), z1},
				{x0, sampleY(x0, z1), z1},
			}
		} else if opacity < 0.999 || lightMode > 0.5 {
			// Camera-facing explosions, fireballs, flames, and smoke plumes:
			// depth-tested against terrain/units without writing Z so overlapping
			// fire/smoke layers blend smoothly.
			kind = primTranslucent
			depthBias = 10.0
			leftSpan := -bb.OffsetX
			rightSpan := leftSpan + w
			topSpan := bb.OffsetY
			botSpan := topSpan - h
			corners = [4][3]float32{
				{bb.X + rx*leftSpan + ux*topSpan, bb.Y + ry*leftSpan + uy*topSpan, bb.Z + rz*leftSpan + uz*topSpan},
				{bb.X + rx*rightSpan + ux*topSpan, bb.Y + ry*rightSpan + uy*topSpan, bb.Z + rz*rightSpan + uz*topSpan},
				{bb.X + rx*rightSpan + ux*botSpan, bb.Y + ry*rightSpan + uy*botSpan, bb.Z + rz*rightSpan + uz*botSpan},
				{bb.X + rx*leftSpan + ux*botSpan, bb.Y + ry*leftSpan + uy*botSpan, bb.Z + rz*leftSpan + uz*botSpan},
			}
		} else {
			// Upright opaque cutout features (trees, rocks, crystals, urban props):
			// write & test the 24-bit Z-buffer per-texel! When TA's 2D hotspot puts
			// botSpan < 0, slide the bottom edge forward along the ground toward the
			// camera rather than underground so the trunk base is never sliced off.
			leftSpan := -bb.OffsetX
			rightSpan := leftSpan + w
			const vScale = 1.15
			topSpan := bb.OffsetY * vScale
			botSpan := (bb.OffsetY - h) * vScale
			var botFwd float32
			if botSpan < 0 {
				botFwd = -botSpan
				botSpan = 0
			}
			corners = [4][3]float32{
				{bb.X + rx*leftSpan, bb.Y + topSpan, bb.Z + rz*leftSpan},
				{bb.X + rx*rightSpan, bb.Y + topSpan, bb.Z + rz*rightSpan},
				{bb.X + rx*rightSpan + towardCamX*botFwd, bb.Y + botSpan, bb.Z + rz*rightSpan + towardCamZ*botFwd},
				{bb.X + rx*leftSpan + towardCamX*botFwd, bb.Y + botSpan, bb.Z + rz*leftSpan + towardCamZ*botFwd},
			}
		}

		var zSum float64
		allBehind := true
		for k, p := range corners {
			xc, yc, zc := view.CameraSpace(float64(p[0]), float64(p[1]), float64(p[2]))
			if zc >= view.Near {
				allBehind = false
			}
			zSum += zc
			quad[k] = clipVert3D{
				xc: xc, yc: yc, zc: zc,
				mapX: p[0], mapZ: p[2] - p[1]*0.5,
				c0: uvs[k][0], c1: uvs[k][1],
				r: lightMode, g: opacity,
				op: op3DSprite,
			}
		}
		if allBehind {
			continue
		}
		r.emitClippedPoly3D(view, quad[:], kind, float32(zSum*0.25), depthBias, 250+int32(i), slot.img)
	}
}

func (r *Renderer) emitLines3D(sc *drawlist.Scene3D, view *camera.View3D) {
	var quad [4]clipVert3D
	fx, fy, fz := float32(view.Forward[0]), float32(view.Forward[1]), float32(view.Forward[2])

	for i := range sc.Lines {
		ln := &sc.Lines[i]
		if ln.ParticleFamily != drawlist.ParticleFamilyNone && r.particleFamilyEnabled(ln.ParticleFamily) {
			continue
		}
		dx := ln.X1 - ln.X0
		dy := ln.Y1 - ln.Y0
		dz := ln.Z1 - ln.Z0
		px := dy*fz - dz*fy
		py := dz*fx - dx*fz
		pz := dx*fy - dy*fx
		plen := float32(math.Sqrt(float64(px*px + py*py + pz*pz)))
		if plen < 1e-4 {
			continue
		}
		halfW := max(ln.Width, 1.4) * 0.5 / plen
		px, py, pz = px*halfW, py*halfW, pz*halfW

		corners := [4][3]float32{
			{ln.X0 - px, ln.Y0 - py, ln.Z0 - pz},
			{ln.X0 + px, ln.Y0 + py, ln.Z0 + pz},
			{ln.X1 + px, ln.Y1 + py, ln.Z1 + pz},
			{ln.X1 - px, ln.Y1 - py, ln.Z1 - pz},
		}
		opacity := ln.Opacity
		if opacity <= 0 {
			opacity = 1.0
		}
		var zSum float64
		allBehind := true
		for k, p := range corners {
			xc, yc, zc := view.CameraSpace(float64(p[0]), float64(p[1]), float64(p[2]))
			if zc >= view.Near {
				allBehind = false
			}
			zSum += zc
			quad[k] = clipVert3D{
				xc: xc, yc: yc, zc: zc,
				mapX: p[0], mapZ: p[2] - p[1]*0.5,
				c0: float32(ln.Color),
				r:  1.2, g: opacity,
				op: op3DFlat,
			}
		}
		if allBehind {
			continue
		}
		r.emitClippedPoly3D(view, quad[:], primTranslucent, float32(zSum*0.25)-2.0, 6.5, 800+int32(i), nil)
	}
}

func (r *Renderer) flushScene3D(view *camera.View3D) {
	st := &r.s3d
	if len(st.prims) == 0 || len(st.primVerts) == 0 {
		return
	}

	// 1. Compute tight screen-affine 1/z bounds across all emitted vertices so
	// the 24-bit Z-buffer [256 .. 16,777,215] uses maximum precision on this frame.
	nearF := float32(max(view.Near, 1.0))
	minInvZ := float32(1e9)
	maxInvZ := float32(0)
	for i := range st.prims {
		pr := &st.prims[i]
		vc := int(pr.vertCount)
		bias := pr.depthBias
		for k := 0; k < vc; k++ {
			invZ := st.primVerts[int(pr.vertStart)+k].Custom2
			if invZ < minInvZ {
				minInvZ = invZ
			}
			effInvZ := invZ
			if bias > 0 && invZ > 1e-7 {
				zc := max(1.0/invZ-bias, nearF)
				effInvZ = 1.0 / zc
			}
			if effInvZ > maxInvZ {
				maxInvZ = effInvZ
			}
		}
	}
	invSpan := maxInvZ - minInvZ
	if invSpan < 1e-6 {
		invSpan = 1e-6
	}
	const depthFloor = 256.0
	const depthRange = 16777215.0 - depthFloor - 64.0
	depthScale := depthRange / invSpan

	// Populate Custom3 = depth24 on every vertex, plus a sub-quantum tie nudge
	// on opaque models so coplanar 3DO logo/insignia faces order deterministically.
	for i := range st.prims {
		pr := &st.prims[i]
		vc := int(pr.vertCount)
		bias := pr.depthBias
		tieNudge := float32(0)
		if pr.kind == primOpaqueModel && pr.tie > 0 {
			t := min(pr.tie, 4096)
			tieNudge = float32(t) * (1.0 / 128.0)
		}
		for k := 0; k < vc; k++ {
			v := &st.primVerts[int(pr.vertStart)+k]
			effInvZ := v.Custom2
			if bias > 0 && effInvZ > 1e-7 {
				zc := max(1.0/effInvZ-bias, nearF)
				effInvZ = 1.0 / zc
			}
			d24 := depthFloor + (effInvZ-minInvZ)*depthScale + tieNudge
			if d24 < depthFloor {
				d24 = depthFloor
			} else if d24 > 16777215.0 {
				d24 = 16777215.0
			}
			v.Custom3 = d24
		}
	}

	// 2. Pack reusable vertex/index buffers for opaque terrain, opaque models,
	// and collect translucent indices.
	st.terrainVerts = st.terrainVerts[:0]
	st.terrainIdx = st.terrainIdx[:0]
	st.terrainRuns = st.terrainRuns[:0]

	st.modelVerts = st.modelVerts[:0]
	st.modelIdx = st.modelIdx[:0]
	st.modelRuns = st.modelRuns[:0]
	st.modelOrder = st.modelOrder[:0]
	st.srcOrder = st.srcOrder[:0]

	st.groundOrder = st.groundOrder[:0]
	st.waterOrder = st.waterOrder[:0]
	st.transOrder = st.transOrder[:0]

	appendRunPoly := func(verts *[]ebiten.Vertex, idx *[]uint32, runs *[]opaqueRun3D, pr *prim3D) {
		vc := int(pr.vertCount)
		if vc < 3 {
			return
		}
		needNew := len(*runs) == 0
		if !needNew {
			last := &(*runs)[len(*runs)-1]
			if last.src2 != pr.src2 || last.vCount+vc > 65000 {
				needNew = true
			}
		}
		if needNew {
			*runs = append(*runs, opaqueRun3D{
				src2:   pr.src2,
				vStart: len(*verts),
				iStart: len(*idx),
			})
		}
		run := &(*runs)[len(*runs)-1]
		base := uint32(run.vCount)
		*verts = append(*verts, st.primVerts[pr.vertStart:int(pr.vertStart)+vc]...)
		for k := 1; k+1 < vc; k++ {
			*idx = append(*idx, base, base+uint32(k), base+uint32(k+1))
		}
		run.vCount += vc
		run.iCount += (vc - 2) * 3
	}

	for i := range st.prims {
		pr := &st.prims[i]
		switch pr.kind {
		case primOpaqueTerrain:
			appendRunPoly(&st.terrainVerts, &st.terrainIdx, &st.terrainRuns, pr)
		case primOpaqueModel:
			st.modelOrder = append(st.modelOrder, int32(i))
			seenSrc := false
			for _, s := range st.srcOrder {
				if s == pr.src2 {
					seenSrc = true
					break
				}
			}
			if !seenSrc {
				st.srcOrder = append(st.srcOrder, pr.src2)
			}
		case primGroundLayer:
			st.groundOrder = append(st.groundOrder, int32(i))
		case primWaterLayer:
			st.waterOrder = append(st.waterOrder, int32(i))
		default:
			st.transOrder = append(st.transOrder, int32(i))
		}
	}

	// Because the 24-bit Z-buffer resolves occlusion per pixel (with coplanar
	// tie nudges baked into Custom3), grouping opaque model faces by texture
	// page collapses thousands of interleaved flat/textured faces into 2-3
	// merged Metal draw calls per pass!
	for _, page := range st.srcOrder {
		for _, idx := range st.modelOrder {
			pr := &st.prims[idx]
			if pr.src2 == page {
				appendRunPoly(&st.modelVerts, &st.modelIdx, &st.modelRuns, pr)
			}
		}
	}

	// 3. Execute 3-pass 24-bit Metal GPU Z-prepass (BlendOperationMax) across all
	// opaque terrain & model batches -> resolves exact 24-bit depth in st.depth[0].
	if len(st.terrainRuns) > 0 || len(st.modelRuns) > 0 {
		dOpts := &st.depthOpts
		if dOpts.Uniforms == nil {
			dOpts.Uniforms = make(map[string]any, 1)
		}
		dOpts.Blend = modelPreviewMaxBlend
		dOpts.Images[0] = r.tables.atlas
		dOpts.Images[1] = st.mapGridTex

		prevDepth := r.placeholderImage()
		for pass := 0; pass < 3; pass++ {
			target := st.depth[pass&1]
			target.Clear()
			dOpts.Uniforms["Pass"] = float32(pass)
			dOpts.Images[3] = prevDepth

			for _, run := range st.terrainRuns {
				dOpts.Images[2] = r.tables.atlas
				target.DrawTrianglesShader32(
					st.terrainVerts[run.vStart:run.vStart+run.vCount],
					st.terrainIdx[run.iStart:run.iStart+run.iCount],
					st.depthShader,
					dOpts,
				)
				r.frameDraws++
			}
			for _, run := range st.modelRuns {
				src2 := run.src2
				if src2 == nil {
					src2 = r.tables.atlas
				}
				dOpts.Images[2] = src2
				target.DrawTrianglesShader32(
					st.modelVerts[run.vStart:run.vStart+run.vCount],
					st.modelIdx[run.iStart:run.iStart+run.iCount],
					st.depthShader,
					dOpts,
				)
				r.frameDraws++
			}
			prevDepth = target
		}
	} else {
		st.depth[0].Clear()
	}

	// 4. Pass 3: Opaque early-Z color shading pass onto r.surfaces[0].
	sOpts := &st.shadeOpts
	if sOpts.Uniforms == nil {
		sOpts.Uniforms = make(map[string]any, 3)
	}
	sOpts.Blend = ebiten.BlendSourceOver
	sOpts.Uniforms["DepthTie"] = float32(8.0)
	sOpts.Uniforms["GridW"] = float32(st.gridW)
	sOpts.Uniforms["GridH"] = float32(st.gridH)
	sOpts.Images[0] = r.tables.atlas
	sOpts.Images[1] = st.mapGridTex

	for _, run := range st.terrainRuns {
		sOpts.Images[2] = st.depth[0]
		sOpts.Images[3] = st.tileAtlas.pages[0]
		r.surfaces[0].DrawTrianglesShader32(
			st.terrainVerts[run.vStart:run.vStart+run.vCount],
			st.terrainIdx[run.iStart:run.iStart+run.iCount],
			st.shader,
			sOpts,
		)
		r.frameDraws++
		r.modelStats.SubmittedVertices += run.vCount
		r.modelStats.SubmittedIndices += run.iCount
	}

	for _, run := range st.modelRuns {
		src2 := run.src2
		if src2 == nil {
			src2 = r.tables.atlas
		}
		sOpts.Images[2] = src2
		sOpts.Images[3] = st.depth[0]
		r.surfaces[0].DrawTrianglesShader32(
			st.modelVerts[run.vStart:run.vStart+run.vCount],
			st.modelIdx[run.iStart:run.iStart+run.iCount],
			st.shader,
			sOpts,
		)
		r.frameDraws++
		r.modelStats.SubmittedVertices += run.vCount
		r.modelStats.SubmittedIndices += run.iCount
	}

	// 5. Pass 4: Z-tested decals/shadows, water, and above-ground translucents.
	st.batchVerts = st.batchVerts[:0]
	st.batchIdx = st.batchIdx[:0]
	var curSrc2 *ebiten.Image
	curWater := false
	curParticle := false

	pOpts := &st.particleOpts
	if pOpts.Uniforms == nil {
		pOpts.Uniforms = make(map[string]any, 1)
	}
	pOpts.Blend = ebiten.BlendSourceOver
	pOpts.Uniforms["DepthScale"] = depthScale
	pOpts.Images[0] = r.tables.atlas
	pOpts.Images[1] = r.placeholderImage()
	pOpts.Images[2] = r.placeholderImage()
	pOpts.Images[3] = st.depth[0]

	flushTrans := func() {
		if len(st.batchIdx) == 0 {
			return
		}
		if curParticle {
			if st.particleShader != nil {
				r.surfaces[0].DrawTrianglesShader32(st.batchVerts, st.batchIdx, st.particleShader, pOpts)
				r.frameDraws++
				r.modelStats.SubmittedVertices += len(st.batchVerts)
				r.modelStats.SubmittedIndices += len(st.batchIdx)
			}
			st.batchVerts = st.batchVerts[:0]
			st.batchIdx = st.batchIdx[:0]
			return
		}
		if curWater {
			sOpts.Images[2] = st.depth[0]
			sOpts.Images[3] = st.tileAtlas.pages[0]
		} else {
			src2 := curSrc2
			if src2 == nil {
				src2 = r.tables.atlas
			}
			sOpts.Images[2] = src2
			sOpts.Images[3] = st.depth[0]
		}
		r.surfaces[0].DrawTrianglesShader32(st.batchVerts, st.batchIdx, st.shader, sOpts)
		r.frameDraws++
		r.modelStats.SubmittedVertices += len(st.batchVerts)
		r.modelStats.SubmittedIndices += len(st.batchIdx)
		st.batchVerts = st.batchVerts[:0]
		st.batchIdx = st.batchIdx[:0]
	}

	emitOrderedList := func(indices []int32) {
		for _, idx := range indices {
			pr := &st.prims[idx]
			vc := int(pr.vertCount)
			if vc < 3 {
				continue
			}
			isWater := pr.op == op3DWater
			isParticle := pr.op == op3DParticle
			if len(st.batchIdx) > 0 && (isParticle != curParticle || isWater != curWater || (!isWater && !isParticle && pr.src2 != curSrc2) || len(st.batchVerts)+vc > 65000) {
				flushTrans()
			}
			curParticle = isParticle
			curWater = isWater
			curSrc2 = pr.src2
			base := uint32(len(st.batchVerts))
			st.batchVerts = append(st.batchVerts, st.primVerts[pr.vertStart:int(pr.vertStart)+vc]...)
			for k := 1; k+1 < vc; k++ {
				st.batchIdx = append(st.batchIdx, base, base+uint32(k), base+uint32(k+1))
			}
		}
		flushTrans()
	}

	// 5a. Ground decals & 3D ground shadows grouped by texture page (1-2 draws).
	if len(st.groundOrder) > 0 {
		st.srcOrder = st.srcOrder[:0]
		for _, idx := range st.groundOrder {
			p := st.prims[idx].src2
			seen := false
			for _, s := range st.srcOrder {
				if s == p {
					seen = true
					break
				}
			}
			if !seen {
				st.srcOrder = append(st.srcOrder, p)
			}
		}
		for _, page := range st.srcOrder {
			for _, idx := range st.groundOrder {
				pr := &st.prims[idx]
				if pr.src2 != page {
					continue
				}
				vc := int(pr.vertCount)
				if vc < 3 {
					continue
				}
				if len(st.batchIdx) > 0 && (curWater || curSrc2 != page || len(st.batchVerts)+vc > 65000) {
					flushTrans()
				}
				curWater = false
				curSrc2 = page
				base := uint32(len(st.batchVerts))
				st.batchVerts = append(st.batchVerts, st.primVerts[pr.vertStart:int(pr.vertStart)+vc]...)
				for k := 1; k+1 < vc; k++ {
					st.batchIdx = append(st.batchIdx, base, base+uint32(k), base+uint32(k+1))
				}
			}
			flushTrans()
		}
	}

	// 5b. Water / lava surface quads (1 merged draw call).
	if len(st.waterOrder) > 0 {
		emitOrderedList(st.waterOrder)
	}

	// 5c. Airborne explosions, smoke, translucent ghosts, and 3D lines (sorted back-to-front).
	if len(st.transOrder) > 0 {
		slices.SortFunc(st.transOrder, func(a, b int32) int {
			pa, pb := st.prims[a], st.prims[b]
			if c := cmp.Compare(pb.sortZ, pa.sortZ); c != 0 {
				return c
			}
			return cmp.Compare(pa.tie, pb.tie)
		})
		emitOrderedList(st.transOrder)
	}
}
