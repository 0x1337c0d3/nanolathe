package camera

import (
	"math"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

func TestCamera3DProjectAndRayRoundTrip(t *testing.T) {
	cam := NewFromTerrain(4096, 4096, 4064, 3968, 1920, 1080)
	cam.JumpToBattleViewCenter(2048, 2048)
	cam.ThreeD.Enabled = true
	cam.ThreeD.FocusY = 64

	v := cam.ResolveView3D()
	// Target point must project directly to the battle viewport centre.
	sx, sy, zc, ok := v.ProjectFloat(v.Target[0], v.Target[1], v.Target[2])
	if !ok || zc <= v.Near {
		t.Fatalf("target projection behind near plane: ok=%v zc=%v", ok, zc)
	}
	if math.Abs(sx-v.CenterX) > 0.01 || math.Abs(sy-v.CenterY) > 0.01 {
		t.Fatalf("target projected to (%.2f, %.2f), want centre (%.2f, %.2f)", sx, sy, v.CenterX, v.CenterY)
	}

	// Unprojecting any screen pixel onto FocusY must project back to that pixel.
	for _, pt := range [][2]float64{{v.CenterX, v.CenterY}, {400, 300}, {1500, 750}} {
		wx, wz := v.IntersectPlaneY(pt[0], pt[1], v.Target[1])
		px, py, _, pok := v.ProjectFloat(wx, v.Target[1], wz)
		if !pok || math.Abs(px-pt[0]) > 0.05 || math.Abs(py-pt[1]) > 0.05 {
			t.Fatalf("pixel (%.1f, %.1f) -> world (%.2f, %.2f) -> pixel (%.2f, %.2f) ok=%v",
				pt[0], pt[1], wx, wz, px, py, pok)
		}
	}

	// WorldToScreen and ScreenToWorld round-trip at FocusY.
	tx := numeric.FixedFromInt(int64(math.Round(v.Target[0])))
	ty := numeric.FixedFromInt(int64(math.Round(v.Target[1])))
	tz := numeric.FixedFromInt(int64(math.Round(v.Target[2])))
	bsx, bsy := cam.WorldToScreen(tx, ty, tz)
	rwx, rwz := cam.ScreenToWorld(bsx, bsy)
	if math.Abs(float64((rwx-tx).Raw())/65536.0) > 2.0 || math.Abs(float64((rwz-tz).Raw())/65536.0) > 2.0 {
		t.Fatalf("WorldToScreen/ScreenToWorld drift: got (%v, %v), want (%v, %v)", rwx, rwz, tx, tz)
	}
}

func TestAutoPitchTiltsDownAsZoomIncreases(t *testing.T) {
	overview := AutoPitchRad(0.15)
	mid := AutoPitchRad(1.0)
	closeUp := AutoPitchRad(2.5)
	if !(overview > mid && mid > closeUp) {
		t.Fatalf("expected pitch to tilt down with zoom: overview=%.3f mid=%.3f close=%.3f", overview, mid, closeUp)
	}
}

func TestResolveView3DAtAndSmoothedFocusYStayStateless(t *testing.T) {
	cam := NewFromTerrain(4096, 4096, 4064, 3968, 1280, 720)
	cam.ThreeD.Enabled = true
	heightAt := func(x, z numeric.Fixed) numeric.Fixed {
		// Step cliff at x = 1024 px from height 20 to height 160.
		if x >= numeric.FixedFromInt(1024) {
			return numeric.FixedFromInt(160)
		}
		return numeric.FixedFromInt(20)
	}
	pv := PresentationView{X: 480.375, Z: 612.625, Factor: 1.25}
	tx, tz := cam.TargetGroundPoint(pv)
	focusA := SmoothedFocusY(256, 256, 32, heightAt, tx, tz)
	focusB := SmoothedFocusY(256, 256, 32, heightAt, tx, tz)
	if focusA != focusB || focusA < 32 || focusA > 160 {
		t.Fatalf("SmoothedFocusY unstable or out of bounds: a=%v b=%v", focusA, focusB)
	}
	// Mutating cam.X/Z/FocusY (as beginCameraBlend/endCameraBlend do) must not
	// alter ResolveView3DAt for the same continuous PresentationView + focusY.
	v1 := cam.ResolveView3DAt(pv, focusA)
	cam.X, cam.Z = 480, 612
	cam.ThreeD.FocusY = 0
	v2 := cam.ResolveView3DAt(pv, focusA)
	if v1 != v2 {
		t.Fatalf("ResolveView3DAt depended on mutated integer/FocusY fields: %+v != %+v", v1, v2)
	}
}
