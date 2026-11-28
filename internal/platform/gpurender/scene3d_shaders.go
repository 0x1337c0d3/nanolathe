package gpurender

import (
	"fmt"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	op3DTerrain  = 0
	op3DSkirt    = 1
	op3DWater    = 2
	op3DModelTex = 3
	op3DFlat     = 4
	op3DSprite   = 5
	op3DSky      = 6
	op3DParticle = 7
)

func newScene3DShader() (*ebiten.Shader, error) {
	src := scene3DShaderSource()
	s, err := compileShader(src)
	if err != nil {
		return nil, fmt.Errorf("gpurender: compile scene3D shader: %w", err)
	}
	return s, nil
}

func newScene3DDepthShader() (*ebiten.Shader, error) {
	src := scene3DDepthShaderSource()
	s, err := compileShader(src)
	if err != nil {
		return nil, fmt.Errorf("gpurender: compile scene3D depth shader: %w", err)
	}
	return s, nil
}

// scene3DDepthShaderSource builds the 3-pass 24-bit lexicographic GPU Z-prepass
// shader (compiled to native Metal MSL on macOS). Using BlendOperationMax across
// passes 0, 1, and 2 resolves exact 24-bit integer depth (0..16,777,215) per
// pixel in VRAM with zero CPU readback.
//
// Bound image slots:
//   - Source 0: tables.atlas (unmanaged origin anchor)
//   - Source 2: dynamic sprite/model texture page (for cutout discard on op 3 & 5)
//   - Source 3: previous depth plane (Pass 1 reads hi; Pass 2 reads hi, mid)
func scene3DDepthShaderSource() string {
	return `//kage:unit pixels

package main

var Pass float

func Fragment(dstPos vec4, srcPos vec2, color vec4, custom vec4) vec4 {
	op := int(floor(color.b + 0.5))
	if op == ` + fmt.Sprint(op3DModelTex) + ` || op == ` + fmt.Sprint(op3DSprite) + ` {
		invZ := max(custom.z, 1e-7)
		u := custom.x / invZ
		v := custom.y / invZ
		tex := imageSrc2AtFromSrc0Pos(imageSrc0Origin() + vec2(floor(u)+0.5, floor(v)+0.5))
		if tex.g < 0.5 {
			discard()
			return vec4(0.0)
		}
		if op == ` + fmt.Sprint(op3DModelTex) + ` {
			idx := floor(tex.r*255.0 + 0.5)
			if abs(idx-1.0) < 0.25 {
				discard()
				return vec4(0.0)
			}
		}
	}

	depth := clamp(floor(custom.w), 0.0, 16777215.0)
	hi := floor(depth / 65536.0)
	if Pass < 0.5 {
		return vec4(hi/255.0, 0.0, 0.0, 1.0)
	}

	px := floor(dstPos.xy-imageDstOrigin()) + vec2(0.5)
	stored := floor(imageSrc3AtFromSrc0Pos(imageSrc0Origin()+px).rgb*255.0 + vec3(0.5))
	mid := mod(floor(depth/256.0), 256.0)
	if Pass < 1.5 {
		if hi != stored.r {
			discard()
			return vec4(0.0)
		}
		return vec4(hi/255.0, mid/255.0, 0.0, 1.0)
	}

	if hi != stored.r || mid != stored.g {
		discard()
		return vec4(0.0)
	}
	low := mod(depth, 256.0)
	return vec4(hi, mid, low, 255.0) / 255.0
}
`
}

// scene3DShaderSource builds the Z-tested 3D perspective fragment shader.
//
// Bound image slots:
//   - Source 0: tables.atlas (PAL at row 256, LHT at rows 289..320)
//   - Source 1: mapGridTex ((CellW/2)x(CellH/2): R=tileCol, G=tileRow, B=fogVis)
//   - Source 2:
//   - op <= 2 (terrain, skirt, water): 24-bit resolved GPU depth texture!
//   - op >= 3 (models, flat, sprites): dynamic sprite/model texture page
//   - Source 3:
//   - op <= 2 (terrain, skirt, water): terrain tileAtlas page 0
//   - op >= 3 (models, flat, sprites): 24-bit resolved GPU depth texture!
//
// Perspective-correct vertex lanes:
//   - SrcX, SrcY:     sheared map (wx * invZ, (wz - wy*0.5) * invZ)
//   - ColorR, ColorG: op-specific shade/depth & subDepth/opacity
//   - ColorB:         op selector (0..5)
//   - Custom0, 1:     (u * invZ, v * invZ) or (wy * invZ, slope * invZ)
//   - Custom2:        invZ = 1 / z_cam
//   - Custom3:        24-bit screen-affine depth (256..16777215), or -1 for sky
func scene3DShaderSource() string {
	return `//kage:unit pixels

package main

var DepthTie float
var GridW float
var GridH float

const palRow3D = ` + fmt.Sprint(tableRowPAL) + `.0
const lhtRow3D = ` + fmt.Sprint(tableRowLHT) + `.0
const tileStride3D = 34.0
const tilePad3D = 1.0

func pal3D(idx float) vec3 {
	return imageSrc0At(imageSrc0Origin() + vec2(clamp(idx, 0.0, 255.0)+0.5, palRow3D+0.5)).rgb
}

func lht3D(col, row float) float {
	r := clamp(row, 0.0, 31.0)
	return floor(imageSrc0At(imageSrc0Origin()+vec2(clamp(col, 0.0, 255.0)+0.5, lhtRow3D+r+0.5)).r*255.0 + 0.5)
}

func mapGridFetch(tx, tz, gridW, gridH float) vec4 {
	cx := clamp(floor(tx), 0.0, max(gridW-1.0, 0.0))
	cz := clamp(floor(tz), 0.0, max(gridH-1.0, 0.0))
	return imageSrc1AtFromSrc0Pos(imageSrc0Origin() + vec2(cx+0.5, cz+0.5))
}

func sampleFog3D(mapUV vec2, gridW, gridH float) float {
	if gridW <= 0.5 || gridH <= 0.5 {
		return 1.0
	}
	fx := mapUV.x/32.0 - 0.5
	fz := mapUV.y/32.0 - 0.5
	bx := floor(fx)
	bz := floor(fz)
	tx := fx - bx
	tz := fz - bz
	f00 := mapGridFetch(bx, bz, gridW, gridH).b
	f10 := mapGridFetch(bx+1.0, bz, gridW, gridH).b
	f01 := mapGridFetch(bx, bz+1.0, gridW, gridH).b
	f11 := mapGridFetch(bx+1.0, bz+1.0, gridW, gridH).b
	return mix(mix(f00, f10, tx), mix(f01, f11, tx), tz)
}

func applyFog3D(rgb vec3, fog float) vec3 {
	luma := dot(rgb, vec3(0.299, 0.587, 0.114))
	grayFog := vec3(luma*0.88, luma*0.92, luma*1.02)
	sat := clamp((fog-0.45)/0.55, 0.0, 1.0)
	mixed := mix(grayFog, rgb, sat)
	return mixed * clamp(fog, 0.06, 1.0)
}

func terrainTexelRGB(px, pz, gridW, gridH float) vec3 {
	maxX := max(gridW*32.0-1.0, 0.0)
	maxZ := max(gridH*32.0-1.0, 0.0)
	if px < 0.0 {
		px = -px
	}
	if pz < 0.0 {
		pz = -pz
	}
	cx := clamp(floor(px), 0.0, maxX)
	cz := clamp(floor(pz), 0.0, maxZ)
	tx := floor(cx / 32.0)
	tz := floor(cz / 32.0)
	cell := mapGridFetch(tx, tz, gridW, gridH)
	col := floor(cell.r*255.0 + 0.5)
	row := floor(cell.g*255.0 + 0.5)
	intraX := cx - tx*32.0
	intraZ := cz - tz*32.0
	ax := col*tileStride3D + tilePad3D + intraX
	az := row*tileStride3D + tilePad3D + intraZ
	idx := floor(imageSrc3AtFromSrc0Pos(imageSrc0Origin()+vec2(ax+0.5, az+0.5)).r*255.0 + 0.5)
	return pal3D(idx)
}

func sampleTerrainFiltered(mapUV vec2, gridW, gridH float) vec3 {
	q := mapUV - vec2(0.5)
	b := floor(q)
	f := q - b
	c00 := terrainTexelRGB(b.x, b.y, gridW, gridH)
	c10 := terrainTexelRGB(b.x+1.0, b.y, gridW, gridH)
	c01 := terrainTexelRGB(b.x, b.y+1.0, gridW, gridH)
	c11 := terrainTexelRGB(b.x+1.0, b.y+1.0, gridW, gridH)
	return mix(mix(c00, c10, f.x), mix(c01, c11, f.x), f.y)
}

func sampleCliffTriplanar(mapUV vec2, wy, gridW, gridH float) vec3 {
	maxX := max(gridW*32.0-1.0, 0.0)
	maxZ := max(gridH*32.0-1.0, 0.0)
	px := abs(mapUV.x)
	pz := abs(mapUV.y)
	cx := clamp(floor(px), 0.0, maxX)
	cz := clamp(floor(pz), 0.0, maxZ)
	tx := floor(cx / 32.0)
	tz := floor(cz / 32.0)
	cell := mapGridFetch(tx, tz, gridW, gridH)
	col := floor(cell.r*255.0 + 0.5)
	row := floor(cell.g*255.0 + 0.5)

	ux := 1.0 + fract((px*0.03125)+(wy*0.015))*29.0
	vy := 1.0 + fract((wy*0.046875)+sin(px*0.06)*0.08)*29.0
	uz := 1.0 + fract((pz*0.03125)-(wy*0.015))*29.0

	idxXY := floor(imageSrc3AtFromSrc0Pos(imageSrc0Origin()+vec2(col*tileStride3D+tilePad3D+floor(ux)+0.5, row*tileStride3D+tilePad3D+floor(vy)+0.5)).r*255.0 + 0.5)
	idxZY := floor(imageSrc3AtFromSrc0Pos(imageSrc0Origin()+vec2(col*tileStride3D+tilePad3D+floor(uz)+0.5, row*tileStride3D+tilePad3D+floor(vy)+0.5)).r*255.0 + 0.5)
	rockRGB := 0.5 * (pal3D(idxXY) + pal3D(idxZY))

	warp := sin(px*0.045+pz*0.041) * 2.2
	strata := 0.87 + 0.13*sin(wy*0.58+warp)
	fissure := 0.92 + 0.08*sin(px*0.37+wy*0.18)*cos(pz*0.35-wy*0.21)
	return rockRGB * strata * fissure
}

func Fragment(dstPos vec4, srcPos vec2, color vec4, custom vec4) vec4 {
	// Atmospheric sky / tabletop backdrop passes Custom3 == -1.0.
	if custom.w < -0.5 {
		return vec4(color.rgb, 1.0)
	}

	op := int(floor(color.b + 0.5))

	// Early 24-bit GPU Z-buffer rejection before any expensive tile/fog shading.
	px := floor(dstPos.xy-imageDstOrigin()) + vec2(0.5)
	var storedRGB vec3
	if op <= ` + fmt.Sprint(op3DWater) + ` {
		storedRGB = imageSrc2AtFromSrc0Pos(imageSrc0Origin() + px).rgb
	} else {
		storedRGB = imageSrc3AtFromSrc0Pos(imageSrc0Origin() + px).rgb
	}
	storedDepth := dot(floor(storedRGB*255.0+vec3(0.5)), vec3(65536.0, 256.0, 1.0))
	depth := clamp(floor(custom.w), 0.0, 16777215.0)
	if depth+DepthTie < storedDepth {
		discard()
		return vec4(0.0)
	}

	invZ := max(custom.z, 1e-7)
	mapUV := (srcPos - imageSrc0Origin()) / invZ
	gridW := GridW
	gridH := GridH

	if op == ` + fmt.Sprint(op3DTerrain) + ` {
		rgb := sampleTerrainFiltered(mapUV, gridW, gridH)
		wy := custom.x / invZ
		slope := clamp(custom.y/invZ, 0.0, 1.0)
		if slope > 0.12 {
			cliffW := smoothstep(0.15, 0.78, slope)
			cliffRGB := sampleCliffTriplanar(mapUV, wy, gridW, gridH)
			rgb = mix(rgb, cliffRGB, cliffW*0.72)
		}
		shade := color.r / invZ
		subDepth := max(color.g/invZ, 0.0)
		if subDepth > 0.1 {
			tint := clamp(subDepth/18.0, 0.0, 0.88)
			rgb = mix(rgb, rgb*vec3(0.18, 0.36, 0.52), tint)
		}
		rgb = clamp(rgb*shade, vec3(0.0), vec3(1.35))
		fog := sampleFog3D(mapUV, gridW, gridH)
		return vec4(clamp(applyFog3D(rgb, fog), vec3(0.0), vec3(1.0)), 1.0)
	}

	if op == ` + fmt.Sprint(op3DSkirt) + ` {
		elev := custom.x / invZ
		band := 0.78 + 0.22*sin(elev*0.35+mapUV.x*0.04+mapUV.y*0.04)
		shade := color.r / invZ
		base := vec3(0.16, 0.17, 0.20) * band * shade
		fog := sampleFog3D(mapUV, gridW, gridH)
		return vec4(clamp(applyFog3D(base, fog), vec3(0.0), vec3(1.0)), 1.0)
	}

	if op == ` + fmt.Sprint(op3DWater) + ` {
		wDepth := max(color.r/invZ, 0.0)
		timePhase := custom.x / invZ
		isLava := custom.y / invZ
		fog := sampleFog3D(mapUV, gridW, gridH)
		if isLava > 0.5 {
			glow := 0.5 + 0.5*sin(mapUV.x*0.09+timePhase*1.8)*cos(mapUV.y*0.08-timePhase*1.4)
			lava := mix(vec3(0.72, 0.16, 0.03), vec3(1.0, 0.56, 0.08), glow)
			lava = applyFog3D(lava, max(fog, 0.25))
			return vec4(lava*0.88, 0.88)
		}
		warp := vec2(
			sin(mapUV.y*0.019+timePhase*0.7)*26.0,
			cos(mapUV.x*0.017-timePhase*0.6)*26.0,
		)
		wp := mapUV + warp
		w1 := sin(wp.x*0.028 + wp.y*0.062 + timePhase*1.5)
		w2 := sin(-wp.x*0.019 + wp.y*0.047 - timePhase*1.1)
		ripple := 0.5 * (w1 + w2)
		crest := smoothstep(0.55, 0.98, ripple)

		seabed := sampleTerrainFiltered(mapUV, gridW, gridH)
		coastal := mix(seabed*vec3(0.62, 0.88, 0.96), vec3(0.11, 0.41, 0.56), clamp(wDepth/9.0, 0.25, 1.0))
		deep := vec3(0.04, 0.16, 0.30) + vec3(0.014, 0.028, 0.042)*ripple
		waterRGB := mix(coastal, deep, clamp(wDepth/28.0, 0.0, 1.0))
		waterRGB += vec3(0.035, 0.055, 0.075) * crest

		surfWave := 0.5 + 0.5*sin(mapUV.x*0.085-mapUV.y*0.065+timePhase*2.6+w2*1.5)
		foam := (1.0 - smoothstep(0.0, 5.5, wDepth)) * (0.45 + 0.55*surfWave)
		waterRGB = mix(waterRGB, vec3(0.78, 0.89, 0.95), clamp(foam*0.72, 0.0, 0.72))

		alpha := mix(0.45, 0.93, clamp(wDepth/14.0, 0.0, 1.0))
		alpha = clamp(alpha+foam*0.14, 0.38, 0.95)
		litWater := applyFog3D(waterRGB, fog)
		return vec4(litWater*alpha, alpha)
	}

	if op == ` + fmt.Sprint(op3DModelTex) + ` {
		u := custom.x / invZ
		v := custom.y / invZ
		tex := imageSrc2AtFromSrc0Pos(imageSrc0Origin() + vec2(floor(u)+0.5, floor(v)+0.5))
		idx := floor(tex.r*255.0 + 0.5)
		if tex.g < 0.5 || abs(idx-1.0) < 0.25 {
			discard()
			return vec4(0.0)
		}
		rgb := pal3D(idx)
		shade := color.r / invZ
		opacity := clamp(color.g, 0.0, 1.0)
		rgb = clamp(rgb*shade, vec3(0.0), vec3(1.5))
		fog := sampleFog3D(mapUV, gridW, gridH)
		rgb = applyFog3D(rgb, fog)
		return vec4(rgb*opacity, opacity)
	}

	if op == ` + fmt.Sprint(op3DFlat) + ` {
		shade := color.r / invZ
		opacity := clamp(color.g, 0.0, 1.0)
		if shade < 0.0 {
			fog := sampleFog3D(mapUV, gridW, gridH)
			a := opacity * clamp(fog, 0.15, 1.0)
			return vec4(0.0, 0.0, 0.0, a)
		}
		idx := floor(custom.x/invZ + 0.5)
		rgb := clamp(pal3D(idx)*shade, vec3(0.0), vec3(1.5))
		fog := sampleFog3D(mapUV, gridW, gridH)
		rgb = applyFog3D(rgb, fog)
		return vec4(rgb*opacity, opacity)
	}

	// op3DSprite: billboarded GAF features, decals, explosions, smoke, flashes.
	u := custom.x / invZ
	v := custom.y / invZ
	tex := imageSrc2AtFromSrc0Pos(imageSrc0Origin() + vec2(floor(u)+0.5, floor(v)+0.5))
	if tex.g < 0.5 {
		discard()
		return vec4(0.0)
	}
	idx := floor(tex.r*255.0 + 0.5)
	lightMode := color.r / invZ
	if lightMode > 0.5 {
		idx = lht3D(idx, lightMode-1.0)
	}
	rgb := pal3D(idx)
	opacity := clamp(color.g, 0.0, 1.0)
	if lightMode < -1.5 {
		charAmt := clamp(-lightMode-2.0, 0.0, 1.0)
		luma := dot(rgb, vec3(0.299, 0.587, 0.114))
		soot := vec3(0.055, 0.046, 0.042) + vec3(0.095, 0.072, 0.055)*luma
		ember := vec3(0.68, 0.18, 0.03) * clamp(0.62-luma*1.15, 0.0, 0.55) * charAmt
		rgb = mix(rgb, soot+ember, charAmt)
	} else if lightMode < -0.5 {
		rgb = vec3(0.0)
	}
	fog := sampleFog3D(mapUV, gridW, gridH)
	if lightMode > 0.5 {
		rgb = rgb * clamp(fog*1.15, 0.08, 1.2)
	} else {
		rgb = applyFog3D(rgb, fog)
	}
	return vec4(clamp(rgb, vec3(0.0), vec3(1.0))*opacity, opacity)
}
`
}
