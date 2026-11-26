package camera

import (
	"math"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// Camera3D holds presentation-only tilted 3D perspective parameters
// (Beyond All Reason / Pikmin diorama style). It never enters simulation
// state or affects determinism [I6].
type Camera3D struct {
	Enabled bool
	// Yaw is horizontal orbit in radians: 0 looks due North (-Z), positive
	// orbits clockwise toward East (+X).
	Yaw float64
	// PitchOffset adjusts the automatic zoom-dependent tilt in radians.
	// Positive pitches steeper toward top-down; negative tilts closer to the horizon.
	PitchOffset float64
	// PitchOverride, when > 0, fixes the pitch angle from horizontal in radians
	// instead of using the automatic BAR-style zoom tilt curve.
	PitchOverride float64
	// FocusY is the smoothed terrain/sea elevation at the camera's ground target
	// in map-pixel units (0..255).
	FocusY float64
	// FOVDeg is vertical field of view in degrees (default 42° for a crisp
	// low-distortion RTS miniature look).
	FOVDeg float64
	// ExtraZoom multiplies the camera's closeness in 3D mode (default 1.0),
	// allowing zooming closer to ground level than 2D's 2x cap.
	ExtraZoom float64
	// RevealTerrain disables shroud darkening on the 3D mesh for full-map
	// terrain inspection (presentation-only; never reveals enemy units).
	RevealTerrain bool
}

// View3D is a resolved per-frame 3D perspective camera basis in map-pixel
// world coordinates (1 map pixel = 65536 numeric.Fixed units; 1 cell = 16 px).
type View3D struct {
	Eye     [3]float64
	Target  [3]float64
	Forward [3]float64
	Right   [3]float64
	Up      [3]float64

	Focal   float64
	CenterX float64
	CenterY float64
	Near    float64
	Far     float64

	Pitch  float64
	Yaw    float64
	Factor float64

	ViewW, ViewH       int32
	ClipLeft, ClipTop  int32
	ClipRight, ClipBot int32
}

// Is3D reports whether tilted 3D perspective mode is active on c.
func (c *Camera) Is3D() bool {
	return c != nil && c.ThreeD.Enabled
}

// Reset3DAngles restores the default North-facing BAR-style tilted angle.
func (c *Camera) Reset3DAngles() {
	if c == nil {
		return
	}
	c.ThreeD.Yaw = 0
	c.ThreeD.PitchOffset = 0
	c.ThreeD.PitchOverride = 0
	c.ThreeD.ExtraZoom = 1
}

// Orbit3D adjusts yaw and pitch offset in radians, clamping pitch to a safe
// playable range [16° .. 86°].
func (c *Camera) Orbit3D(dYaw, dPitch float64) {
	if c == nil {
		return
	}
	c.ThreeD.Yaw = math.Mod(c.ThreeD.Yaw+dYaw, 2*math.Pi)
	if c.ThreeD.PitchOverride > 0 {
		p := c.ThreeD.PitchOverride + dPitch
		c.ThreeD.PitchOverride = clampFloat64(p, 16*math.Pi/180, 86*math.Pi/180)
		return
	}
	c.ThreeD.PitchOffset = clampFloat64(c.ThreeD.PitchOffset+dPitch, -34*math.Pi/180, 40*math.Pi/180)
}

// AutoPitchRad computes the Beyond All Reason / Supreme Commander zoom-tilt
// curve in radians from horizontal:
//   - Strategic overview (factor <= 0.20): ~78° (nearly top-down map table)
//   - Mid tactical zoom (factor == 1.0):   ~46° (classic tilted 3D diorama)
//   - Close zoom (factor >= 2.0):          ~33° (heroic low-angle view)
func AutoPitchRad(factor float64) float64 {
	if factor <= 0 {
		factor = 1
	}
	// Map log2(factor) in [-2.3 .. +1.5] smoothly across [78° .. 30°].
	lf := math.Log2(factor)
	t := clampFloat64((lf+2.3)/3.8, 0, 1)
	// Smoothstep for organic feel through native zoom.
	s := t * t * (3 - 2*t)
	deg := 78.0 + (30.0-78.0)*s
	return deg * math.Pi / 180.0
}

// TargetGroundPoint returns the ground focus coordinates (tx, tz) in map-pixel
// world space at the centre of c's battle viewport for presentation view pv.
func (c *Camera) TargetGroundPoint(pv PresentationView) (tx, tz float64) {
	if c == nil {
		return 0, 0
	}
	factor := pv.Factor
	if factor <= 0 {
		factor = 1
	}
	left, top, bottom := c.ChromeInset()
	vw, vh := c.ViewW, c.ViewH
	if vw <= 0 {
		vw = 640
	}
	if vh <= 0 {
		vh = 480
	}
	clipRight := vw
	clipBot := vh - bottom
	if clipBot <= top {
		clipBot = vh
	}
	centerX := float64(left) + float64(max(clipRight-left, 1))*0.5
	centerY := float64(top) + float64(max(clipBot-top, 1))*0.5
	return pv.X + centerX/factor, pv.Z + centerY/factor
}

// ResolveView3D derives the orthonormal 3D perspective view from c's current
// presentation position, zoom, and 3D tilt parameters.
func (c *Camera) ResolveView3D() View3D {
	if c == nil {
		return c.ResolveView3DAt(PresentationView{Factor: 1}, 0)
	}
	return c.ResolveView3DAt(c.PresentationView(), c.ThreeD.FocusY)
}

// ResolveView3DAt derives the 3D perspective view from an explicit continuous
// PresentationView and ground focus elevation without mutating c. Recording
// passes use this so camera interpolation (beginCameraBlend/endCameraBlend) and
// speculative pre-recording never quantize or race on Camera fields.
func (c *Camera) ResolveView3DAt(pv PresentationView, focusY float64) View3D {
	if c == nil {
		return View3D{
			Forward: [3]float64{0, -0.7, -0.714},
			Right:   [3]float64{1, 0, 0},
			Up:      [3]float64{0, 0.714, -0.7},
			Focal:   500,
			Near:    8,
			Far:     16384,
			Factor:  1,
		}
	}
	factor := pv.Factor
	if factor <= 0 {
		factor = 1
	}
	extra := c.ThreeD.ExtraZoom
	if extra <= 0 {
		extra = 1
	}
	effFactor := factor * extra

	left, top, bottom := c.ChromeInset()
	vw, vh := c.ViewW, c.ViewH
	if vw <= 0 {
		vw = 640
	}
	if vh <= 0 {
		vh = 480
	}
	clipRight := vw
	clipBot := vh - bottom
	if clipBot <= top {
		clipBot = vh
	}
	battleW := float64(max(clipRight-left, 1))
	battleH := float64(max(clipBot-top, 1))
	centerX := float64(left) + battleW*0.5
	centerY := float64(top) + battleH*0.5

	// Ground focus point at the centre of the battle viewport, matching the 2D
	// PresentationView so toggling 2D <-> 3D keeps the exact same battlefield
	// spot centred on screen.
	targetX := pv.X + centerX/factor
	targetZ := pv.Z + centerY/factor
	targetY := focusY

	fovDeg := c.ThreeD.FOVDeg
	if fovDeg <= 5 || fovDeg >= 150 {
		fovDeg = 42.0
	}
	fovRad := fovDeg * math.Pi / 180.0
	halfTan := math.Tan(fovRad * 0.5)
	focal := (battleH * 0.5) / halfTan

	pitch := AutoPitchRad(effFactor) + c.ThreeD.PitchOffset
	if c.ThreeD.PitchOverride > 0 {
		pitch = c.ThreeD.PitchOverride
	}
	pitch = clampFloat64(pitch, 15*math.Pi/180.0, 86*math.Pi/180.0)
	yaw := c.ThreeD.Yaw

	sinY, cosY := math.Sin(yaw), math.Cos(yaw)
	sinP, cosP := math.Sin(pitch), math.Cos(pitch)

	fwd := [3]float64{sinY * cosP, -sinP, -cosY * cosP}
	right := [3]float64{cosY, 0, sinY}
	up := [3]float64{sinY * sinP, cosP, -cosY * sinP}

	dist := focal / effFactor
	if dist < 48 {
		dist = 48
	}
	eye := [3]float64{
		targetX - dist*fwd[0],
		targetY - dist*fwd[1],
		targetZ - dist*fwd[2],
	}

	mapDiag := math.Hypot(float64(max(c.MapW, 1024)), float64(max(c.MapH, 1024)))
	far := dist + mapDiag*1.75 + 1024
	near := max(4.0, dist*0.015)

	return View3D{
		Eye:       eye,
		Target:    [3]float64{targetX, targetY, targetZ},
		Forward:   fwd,
		Right:     right,
		Up:        up,
		Focal:     focal,
		CenterX:   centerX,
		CenterY:   centerY,
		Near:      near,
		Far:       far,
		Pitch:     pitch,
		Yaw:       yaw,
		Factor:    effFactor,
		ViewW:     vw,
		ViewH:     vh,
		ClipLeft:  left,
		ClipTop:   top,
		ClipRight: clipRight,
		ClipBot:   clipBot,
	}
}

// CameraSpace transforms a map-pixel world point (wx, wy, wz) into camera
// coordinates (xc right, yc up, zc forward depth).
func (v *View3D) CameraSpace(wx, wy, wz float64) (xc, yc, zc float64) {
	dx := wx - v.Eye[0]
	dy := wy - v.Eye[1]
	dz := wz - v.Eye[2]
	xc = dx*v.Right[0] + dy*v.Right[1] + dz*v.Right[2]
	yc = dx*v.Up[0] + dy*v.Up[1] + dz*v.Up[2]
	zc = dx*v.Forward[0] + dy*v.Forward[1] + dz*v.Forward[2]
	return
}

// ProjectFloat projects a map-pixel world point (wx, wy, wz) into framebuffer
// pixel coordinates (sx, sy) and camera depth zc. ok is false if behind Near.
func (v *View3D) ProjectFloat(wx, wy, wz float64) (sx, sy, zc float64, ok bool) {
	xc, yc, z := v.CameraSpace(wx, wy, wz)
	if z < v.Near {
		clamped := max(z, 1.0)
		inv := v.Focal / clamped
		return v.CenterX + xc*inv, v.CenterY - yc*inv, z, false
	}
	inv := v.Focal / z
	return v.CenterX + xc*inv, v.CenterY - yc*inv, z, true
}

// ScreenRay returns the unit world-space ray (origin Eye, direction dir)
// passing through framebuffer pixel (sx, sy).
func (v *View3D) ScreenRay(sx, sy float64) (ox, oy, oz, dx, dy, dz float64) {
	nx := (sx - v.CenterX) / v.Focal
	ny := -(sy - v.CenterY) / v.Focal
	rx := v.Forward[0] + nx*v.Right[0] + ny*v.Up[0]
	ry := v.Forward[1] + nx*v.Right[1] + ny*v.Up[1]
	rz := v.Forward[2] + nx*v.Right[2] + ny*v.Up[2]
	invLen := 1.0 / math.Sqrt(rx*rx+ry*ry+rz*rz)
	return v.Eye[0], v.Eye[1], v.Eye[2], rx * invLen, ry * invLen, rz * invLen
}

// IntersectPlaneY intersects the ray through framebuffer pixel (sx, sy) with
// the horizontal plane Y = planeY, clamping forward t to keep horizon clicks bounded.
func (v *View3D) IntersectPlaneY(sx, sy, planeY float64) (wx, wz float64) {
	ox, oy, oz, dx, dy, dz := v.ScreenRay(sx, sy)
	if dy >= -1e-4 {
		// Ray points at or above the horizon; project out to a far tactical distance.
		t := v.Far * 0.5
		return ox + dx*t, oz + dz*t
	}
	t := (planeY - oy) / dy
	if t < 0 {
		t = 0
	}
	if t > v.Far*2 {
		t = v.Far * 2
	}
	return ox + dx*t, oz + dz*t
}

// worldToScreen3D projects fixed-point world (x, y, z) to beam-offset screen
// coordinates (framebuffer + OriginX/Y), matching WorldToScreen's return space.
func (c *Camera) worldToScreen3D(x, y, z numeric.Fixed) (int32, int32) {
	v := c.ResolveView3D()
	wx := float64(x.Raw()) / 65536.0
	wy := float64(y.Raw()) / 65536.0
	wz := float64(z.Raw()) / 65536.0
	sx, sy, _, _ := v.ProjectFloat(wx, wy, wz)
	sx = clampFloat64(sx, -32768, 32768)
	sy = clampFloat64(sy, -32768, 32768)
	return int32(math.Round(sx)) + OriginX, int32(math.Round(sy)) + OriginY
}

// screenToWorld3D inverts a beam-offset screen point onto the FocusY plane.
func (c *Camera) screenToWorld3D(sx, sy int32) (x, z numeric.Fixed) {
	v := c.ResolveView3D()
	wx, wz := v.IntersectPlaneY(float64(sx-OriginX), float64(sy-OriginY), v.Target[1])
	wx = clampFloat64(wx, -16384, float64(max(c.MapW, 0))+16384)
	wz = clampFloat64(wz, -16384, float64(max(c.MapH, 0))+16384)
	return numeric.Fixed(int64(math.Round(wx * 65536.0))), numeric.Fixed(int64(math.Round(wz * 65536.0)))
}

func clampFloat64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func mathSinCos(rad float64) (float64, float64) {
	return math.Sin(rad), math.Cos(rad)
}

func mathRound(v float64) float64 {
	return math.Round(v)
}
