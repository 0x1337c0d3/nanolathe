package camera

import (
	"math"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

func TestRaycastHeightfieldHitsElevatedPlateau(t *testing.T) {
	heightAt := func(x, z numeric.Fixed) numeric.Fixed {
		cx := int32(x.Raw()>>16) / 16
		cz := int32(z.Raw()>>16) / 16
		if cx >= 10 && cx <= 22 && cz >= 10 && cz <= 22 {
			return numeric.FixedFromInt(110)
		}
		return numeric.FixedFromInt(20)
	}

	targetX, targetY, targetZ := 256.0, 110.0, 256.0
	ox, oy, oz := 256.0, 310.0, 456.0
	dx, dy, dz := targetX-ox, targetY-oy, targetZ-oz
	invL := 1.0 / math.Sqrt(dx*dx+dy*dy+dz*dz)
	dx, dy, dz = dx*invL, dy*invL, dz*invL

	wx, wy, wz := RaycastHeightfield(32, 32, 20, heightAt, ox, oy, oz, dx, dy, dz)
	gotX := float64(wx.Raw()) / 65536.0
	gotY := float64(wy.Raw()) / 65536.0
	gotZ := float64(wz.Raw()) / 65536.0

	if math.Abs(gotX-targetX) > 1.5 || math.Abs(gotY-targetY) > 1.5 || math.Abs(gotZ-targetZ) > 1.5 {
		t.Fatalf("RaycastHeightfield = (%.2f, %.2f, %.2f), want ~(%.1f, %.1f, %.1f)",
			gotX, gotY, gotZ, targetX, targetY, targetZ)
	}
}
