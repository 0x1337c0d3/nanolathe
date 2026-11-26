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

// TestCamera3DWiderThanMap5KDoesNotOscillate reproduces the 5120x2880 5K
// display geometry on a 4096x4096 map (Ashap Plateau), where the battle
// viewport width (4863 px) exceeds MapW (4096 px). In 2D clampAxis, minimum
// (-257) exceeds maximum (-1024), causing Shake(0,0)/Clamp() to ping-pong 767
// pixels every tick as soon as gameplay Tick 1 begins after Commander arrival.
func TestCamera3DWiderThanMap5KDoesNotOscillate(t *testing.T) {
	cam := NewFromTerrain(4096, 4096, 4096, 4096, 5120, 2880)
	cam.Chrome = ChromeInsets{Left: 257, Top: 64, Bottom: 64}
	cam.ThreeD.Enabled = true
	cam.ThreeD.FocusY = 245
	// Ashap Plateau NE Commander start position (3504, 304).
	cam.JumpToBattleViewCenter(3504, 304)

	baseView := cam.ResolveView3D()
	if math.Abs(baseView.Target[0]-3504) > 1.0 || math.Abs(baseView.Target[2]-304) > 1.0 {
		t.Fatalf("5K 3D start target = %v, want ~(3504, 245, 304)", baseView.Target)
	}
	// Reference vertical span keeps 5K camera height comparable to 1080p (~605
	// world px above FocusY at 1x) rather than 5x higher into orbit.
	if dh := baseView.Eye[1] - baseView.Target[1]; dh < 300 || dh > 950 {
		t.Fatalf("5K 3D eye height above ground = %.2f, want tactical range [300..950]", dh)
	}

	baseX, baseZ := cam.X, cam.Z
	for tick := 0; tick < 30; tick++ {
		cam.Shake(0, 0)
		if cam.X != baseX || cam.Z != baseZ {
			t.Fatalf("tick %d Shake(0,0) oscillated camera origin from (%d,%d) to (%d,%d)",
				tick, baseX, baseZ, cam.X, cam.Z)
		}
		v := cam.ResolveView3D()
		if v.Target != baseView.Target || v.Eye != baseView.Eye {
			t.Fatalf("tick %d ResolveView3D drifted: got target=%v eye=%v, want target=%v eye=%v",
				tick, v.Target, v.Eye, baseView.Target, baseView.Eye)
		}
		bounded := cam.BoundPresentationView(cam.PresentationView())
		vb := cam.ResolveView3DAt(bounded, cam.ThreeD.FocusY)
		if math.Abs(vb.Target[0]-baseView.Target[0]) > 1e-6 || math.Abs(vb.Target[2]-baseView.Target[2]) > 1e-6 {
			t.Fatalf("tick %d BoundPresentationView shifted target: %v vs %v", tick, vb.Target, baseView.Target)
		}
	}
}

func TestCamera3DZoomAboutKeepsGroundPointUnderCursor5K(t *testing.T) {
	cam := NewFromTerrain(4096, 4096, 4096, 4096, 5120, 2880)
	cam.Chrome = ChromeInsets{Left: 257, Top: 64, Bottom: 64}
	cam.ThreeD.Enabled = true
	cam.ThreeD.FocusY = 120
	cam.JumpToBattleViewCenter(2048, 2048)

	const sx, sy = 3600.0, 1750.0
	v0 := cam.ResolveView3D()
	beforeX, beforeZ := v0.IntersectPlaneY(sx, sy, 120)

	cam.SetZoomAbout(int32(sx)+OriginX, int32(sy)+OriginY, ZoomUnit*14/10)
	afterIn := cam.ResolveView3D()
	gotInX, gotInZ := afterIn.IntersectPlaneY(sx, sy, 120)
	if math.Hypot(gotInX-beforeX, gotInZ-beforeZ) > 1.5 {
		t.Fatalf("5K zoom-in cursor ground point drifted: before=(%.2f, %.2f) after=(%.2f, %.2f)", beforeX, beforeZ, gotInX, gotInZ)
	}

	// Subsequent Shake(0,0) ticks while zoomed on 5K must preserve exact view.
	pvBefore := cam.PresentationView()
	for i := 0; i < 10; i++ {
		cam.Shake(0, 0)
		if cam.PresentationView() != pvBefore {
			t.Fatalf("tick %d zoomed Shake(0,0) drifted PresentationView: %+v vs %+v",
				i, cam.PresentationView(), pvBefore)
		}
	}
}
