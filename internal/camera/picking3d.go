package camera

import (
	"math"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// SmoothedFocusY evaluates a pure, stateless 9-tap Gaussian height kernel around
// ground target (tx, tz) in map-pixel units, floored at seaLevel. Keeping
// FocusY stateless avoids frame-to-frame oscillation or data races across
// beginCameraBlend/endCameraBlend and speculative background pre-recording.
func SmoothedFocusY(
	cellW, cellH int32,
	seaLevel uint8,
	heightAt func(x, z numeric.Fixed) numeric.Fixed,
	tx, tz float64,
) float64 {
	sea := float64(seaLevel)
	if cellW <= 0 || cellH <= 0 || heightAt == nil {
		return sea
	}
	pixW := float64(cellW * 16)
	pixH := float64(cellH * 16)
	sample := func(px, pz float64) float64 {
		cx := max(0.0, min(pixW-1.0, px))
		cz := max(0.0, min(pixH-1.0, pz))
		raw := heightAt(numeric.Fixed(int64(math.Round(cx*65536.0))), numeric.Fixed(int64(math.Round(cz*65536.0))))
		if raw < 0 {
			return sea
		}
		h := float64(raw.Raw()) / 65536.0
		if h < sea {
			return sea
		}
		return h
	}
	const radius = 36.0
	offsets := [3]float64{-radius, 0, radius}
	weights := [3]float64{0.25, 0.50, 0.25}
	var sum float64
	for iz, oz := range offsets {
		wz := weights[iz]
		for ix, ox := range offsets {
			sum += (weights[ix] * wz) * sample(tx+ox, tz+oz)
		}
	}
	return sum
}

// RaycastHeightfield intersects a 3D world-space ray (origin ox,oy,oz and unit
// direction dx,dy,dz in map-pixel units, where 1 map pixel = 65536 Fixed)
// against a terrain heightfield callback heightAt (floored at seaLevel).
// Living in package camera keeps all floating-point presentation picking out of
// authoritative internal/world [I2][I6].
func RaycastHeightfield(
	cellW, cellH int32,
	seaLevel uint8,
	heightAt func(x, z numeric.Fixed) numeric.Fixed,
	ox, oy, oz, dx, dy, dz float64,
) (x, y, z numeric.Fixed) {
	if cellW <= 0 || cellH <= 0 || heightAt == nil {
		return numeric.Fixed(int64(ox * 65536)), 0, numeric.Fixed(int64(oz * 65536))
	}
	pixW := float64(cellW * 16)
	pixH := float64(cellH * 16)
	sea := float64(seaLevel)

	sampleGround := func(px, pz float64) float64 {
		cx := max(0.0, min(pixW-1.0, px))
		cz := max(0.0, min(pixH-1.0, pz))
		fx := numeric.Fixed(int64(cx * 65536.0))
		fz := numeric.Fixed(int64(cz * 65536.0))
		raw := heightAt(fx, fz)
		if raw < 0 {
			return sea
		}
		h := float64(raw.Raw()) / 65536.0
		if h < sea {
			return sea
		}
		return h
	}

	maxTerrainY := 260.0
	minTerrainY := 0.0
	tStart := 0.0
	tEnd := math.Hypot(pixW, pixH)*2.0 + math.Abs(oy) + 2048.0

	if dy < -1e-5 {
		if oy > maxTerrainY {
			tEnter := (maxTerrainY - oy) / dy
			if tEnter > tStart {
				tStart = tEnter
			}
		}
		tExit := (minTerrainY - oy) / dy
		if tExit > 0 && tExit < tEnd {
			tEnd = tExit + 32.0
		}
	} else if math.Abs(dy) <= 1e-5 && oy > maxTerrainY {
		px := max(0.0, min(pixW-1.0, ox+dx*2048.0))
		pz := max(0.0, min(pixH-1.0, oz+dz*2048.0))
		gh := sampleGround(px, pz)
		return numeric.Fixed(int64(px * 65536.0)), numeric.Fixed(int64(gh * 65536.0)), numeric.Fixed(int64(pz * 65536.0))
	}

	const step = 4.0
	maxSteps := int((tEnd-tStart)/step) + 2
	if maxSteps > 4096 {
		maxSteps = 4096
	}

	prevT := tStart
	hit := false
	hitLo, hitHi := tStart, tStart
	for i := 0; i <= maxSteps; i++ {
		curT := tStart + float64(i)*step
		if curT > tEnd {
			curT = tEnd
		}
		rx := ox + dx*curT
		ry := oy + dy*curT
		rz := oz + dz*curT
		if rx >= -64 && rx <= pixW+64 && rz >= -64 && rz <= pixH+64 {
			gh := sampleGround(rx, rz)
			if ry <= gh {
				hit = true
				hitLo, hitHi = prevT, curT
				break
			}
		}
		prevT = curT
		if curT >= tEnd {
			break
		}
	}

	var finalX, finalZ float64
	if hit {
		lo, hi := hitLo, hitHi
		for iter := 0; iter < 7; iter++ {
			mid := 0.5 * (lo + hi)
			rx := ox + dx*mid
			ry := oy + dy*mid
			rz := oz + dz*mid
			if ry <= sampleGround(rx, rz) {
				hi = mid
			} else {
				lo = mid
			}
		}
		bestT := 0.5 * (lo + hi)
		finalX = ox + dx*bestT
		finalZ = oz + dz*bestT
	} else {
		tPlane := tEnd
		if dy < -1e-5 {
			tPlane = max(0.0, (sea-oy)/dy)
		}
		finalX = ox + dx*tPlane
		finalZ = oz + dz*tPlane
	}

	finalX = max(0.0, min(pixW-1.0, finalX))
	finalZ = max(0.0, min(pixH-1.0, finalZ))
	finalY := sampleGround(finalX, finalZ)

	return numeric.Fixed(int64(math.Round(finalX * 65536.0))),
		numeric.Fixed(int64(math.Round(finalY * 65536.0))),
		numeric.Fixed(int64(math.Round(finalZ * 65536.0)))
}
