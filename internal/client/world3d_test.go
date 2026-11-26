package client

import (
	"math"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/hud"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

type scene3DCapture struct {
	scaleCapture
	scenes []drawlist.Scene3D
}

func (s *scene3DCapture) Scene3D(sc drawlist.Scene3D) {
	s.scenes = append(s.scenes, sc.Clone())
}

// TestWorld3DCameraTargetStaysStableAcrossBlendAndPreRecord verifies that the
// 3D camera look-at target never oscillates between unblended startup frames,
// beginCameraBlend/endCameraBlend frames, and speculative pre-recording, and
// that RecordModernFrame never mutates Camera.ThreeD.FocusY.
func TestWorld3DCameraTargetStaysStableAcrossBlendAndPreRecord(t *testing.T) {
	c, err := New(Options{Width: 640, Height: 480})
	if err != nil {
		t.Fatal(err)
	}
	const cellW, cellH = 32, 32
	plot := make([]world.PlotCell, cellW*cellH)
	for i := range plot {
		plot[i][4] = 160 // elevated plateau (height byte 0x04 = 160)
	}
	terrain := &world.Terrain{
		CellW:       cellW,
		CellH:       cellH,
		SeaLevel:    32,
		Plot:        plot,
		TileIndices: make([]uint16, (cellW/2)*(cellH/2)),
		TileSet:     make([][1024]byte, 1),
	}
	c.SetTerrain(terrain)

	cam := camera.NewFromTerrain(cellW*16, cellH*16, cellW*16, cellH*16, 640, 480)
	cam.JumpToBattleViewCenter(256, 256)
	cam.ThreeD.Enabled = true
	// Deliberately leave cam.ThreeD.FocusY = 0 to reproduce startup before any
	// host step: recording must still resolve FocusY = 160 without mutating cam.
	c.SetCamera(cam)
	c.SetEnhanced(true)
	c.SetInterpolation(true)

	// Publish tick 0 (unblended, matching startup Arrival hold).
	_ = c.buffer.BeginWrite()
	if err := c.buffer.Publish(0); err != nil {
		t.Fatal(err)
	}
	c.Step(1.0 / 30)

	captureScene := func(list *drawlist.List) drawlist.Scene3D {
		t.Helper()
		var capSink scene3DCapture
		list.Replay(&capSink)
		if len(capSink.scenes) != 1 {
			t.Fatalf("Scene3D count = %d, want 1", len(capSink.scenes))
		}
		return capSink.scenes[0]
	}

	unblended := captureScene(c.RecordModernFrame())
	if math.Abs(unblended.View.Target[1]-160.0) > 1e-4 {
		t.Fatalf("unblended TargetY = %v, want 160", unblended.View.Target[1])
	}
	if cam.ThreeD.FocusY != 0 {
		t.Fatalf("RecordModernFrame mutated cam.ThreeD.FocusY to %v", cam.ThreeD.FocusY)
	}

	// Publish tick 1 so beginCameraBlend/endCameraBlend activate on every frame.
	_ = c.buffer.BeginWrite()
	if err := c.buffer.Publish(1); err != nil {
		t.Fatal(err)
	}
	c.Step(1.0 / 30)
	c.SetCameraFraction(0.5)

	for i := 0; i < 6; i++ {
		sc := captureScene(c.RecordModernFrame())
		if sc.View.Target != unblended.View.Target || sc.View.Eye != unblended.View.Eye {
			t.Fatalf("frame %d camera jumped under blend: got target=%v eye=%v, want target=%v eye=%v",
				i, sc.View.Target, sc.View.Eye, unblended.View.Target, unblended.View.Eye)
		}
	}

	// Speculative pre-record must invalidate when Cam3D angles change.
	c.StartPreRecord(32768, 32768, true)
	cam.Orbit3D(0.25, 0.1)
	want := c.PresentationDigest()
	if _, hit := c.TakePreRecord(want, 65536); hit {
		t.Fatalf("TakePreRecord hit despite Cam3D orbit change")
	}
}

func TestWorld3DWiderThanMap5KCommanderSpawnNoJump(t *testing.T) {
	c, err := New(Options{Width: 5120, Height: 2880})
	if err != nil {
		t.Fatal(err)
	}
	const cellW, cellH = 256, 256 // 4096 x 4096 map (smaller than 4863 px 5K battleW)
	plot := make([]world.PlotCell, cellW*cellH)
	for i := range plot {
		plot[i][4] = 245
	}
	terrain := &world.Terrain{
		CellW:       cellW,
		CellH:       cellH,
		SeaLevel:    32,
		Plot:        plot,
		TileIndices: make([]uint16, (cellW/2)*(cellH/2)),
		TileSet:     make([][1024]byte, 1),
	}
	c.SetTerrain(terrain)

	cam := camera.NewFromTerrain(4096, 4096, 4096, 4096, 5120, 2880)
	cam.Chrome = camera.ChromeInsets{Left: 257, Top: 64, Bottom: 64}
	cam.ThreeD.Enabled = true
	cam.JumpToBattleViewCenter(3504, 304)
	c.SetCamera(cam)
	c.SetEnhanced(true)
	c.SetInterpolation(true)

	captureScene := func(list *drawlist.List) drawlist.Scene3D {
		t.Helper()
		var capSink scene3DCapture
		list.Replay(&capSink)
		if len(capSink.scenes) != 1 {
			t.Fatalf("Scene3D count = %d, want 1", len(capSink.scenes))
		}
		return capSink.scenes[0]
	}

	var ref drawlist.Scene3D
	for tick := uint32(0); tick < 8; tick++ {
		if tick > 0 {
			// Matches applyPublishedCamera -> cam.Shake(0, 0) once gameplay ticks start.
			cam.Shake(0, 0)
		}
		_ = c.buffer.BeginWrite()
		if err := c.buffer.Publish(tick); err != nil {
			t.Fatal(err)
		}
		c.Step(1.0 / 30)
		for _, frac := range []float32{0.0, 0.35, 0.7, 1.0} {
			c.SetCameraFraction(frac)
			sc := captureScene(c.RecordModernFrame())
			if tick == 0 && frac == 0 {
				ref = sc
				continue
			}
			if sc.View.Target != ref.View.Target || sc.View.Eye != ref.View.Eye {
				t.Fatalf("tick=%d frac=%.2f 5K camera jumped: got target=%v eye=%v, want target=%v eye=%v",
					tick, frac, sc.View.Target, sc.View.Eye, ref.View.Target, ref.View.Eye)
			}
		}
	}
}

func TestWorld3DOverlayAndMinimapTrapezoid(t *testing.T) {
	c, err := New(Options{Width: 1280, Height: 720})
	if err != nil {
		t.Fatal(err)
	}
	const cellW, cellH = 128, 128
	plot := make([]world.PlotCell, cellW*cellH)
	for i := range plot {
		plot[i][4] = 96
	}
	terrain := &world.Terrain{
		CellW:       cellW,
		CellH:       cellH,
		SeaLevel:    32,
		Plot:        plot,
		TileIndices: make([]uint16, (cellW/2)*(cellH/2)),
		TileSet:     make([][1024]byte, 1),
	}
	c.SetTerrain(terrain)

	cam := camera.NewFromTerrain(2048, 2048, 2048, 2048, 1280, 720)
	cam.ThreeD.Enabled = true
	cam.ThreeD.FocusY = 96
	cam.JumpToBattleViewCenter(1024, 1024)
	c.SetCamera(cam)
	c.SetEnhanced(true)

	// 1. Minimap 3D frustum trapezoid: North-looking top edge must be wider than near bottom edge.
	mmLayout := camera.LayoutMinimap(2048, 2048)
	dst := hud.Rect{X1: 2, Y1: 18, X2: 127, Y2: 143}
	quadN, ok := hud.MinimapViewportQuad3D(cam, mmLayout, 2048, 2048, dst)
	if !ok {
		t.Fatal("MinimapViewportQuad3D returned false")
	}
	topSpan := quadN[1][0] - quadN[0][0]
	botSpan := quadN[2][0] - quadN[3][0]
	if topSpan <= botSpan {
		t.Fatalf("expected far top edge (%d) > near bottom edge (%d) for tilted 3D frustum: %v", topSpan, botSpan, quadN)
	}
	cam.Orbit3D(math.Pi/2, 0) // Face East: quad must rotate
	quadE, ok := hud.MinimapViewportQuad3D(cam, mmLayout, 2048, 2048, dst)
	if !ok || quadE == quadN {
		t.Fatalf("expected yaw orbit to rotate minimap frustum quad: north=%v east=%v", quadN, quadE)
	}
	c.DrawMinimapViewportQuad(dst, quadE, 2, 255)

	// 2. 3D build ghost + terrain-draped range rings.
	rev0 := c.pausedWorldRevision
	ov := Overlay3DState{
		Ghost: BuildGhost3D{
			Active:      true,
			CellX:       60,
			CellZ:       60,
			FootX:       4,
			FootZ:       4,
			SiteH:       96,
			Legal:       true,
			WeaponRadii: [3]int32{320, 0, 0},
		},
		Ranges: []UnitRange3D{{
			X:           numeric.FixedFromInt(1024),
			Y:           numeric.FixedFromInt(96),
			Z:           numeric.FixedFromInt(1024),
			RadarRadius: 640,
		}},
	}
	c.SetOverlay3D(ov)
	if c.pausedWorldRevision == rev0 {
		t.Fatal("SetOverlay3D did not advance pausedWorldRevision")
	}
	rev1 := c.pausedWorldRevision
	c.SetOverlay3D(ov) // identical call must be a no-op
	if c.pausedWorldRevision != rev1 {
		t.Fatal("identical SetOverlay3D needlessly bumped pausedWorldRevision")
	}

	_ = c.buffer.BeginWrite()
	if err := c.buffer.Publish(1); err != nil {
		t.Fatal(err)
	}
	c.Step(1.0 / 30)
	var capSink scene3DCapture
	c.RecordModernFrame().Replay(&capSink)
	if len(capSink.scenes) != 1 {
		t.Fatalf("Scene3D count = %d, want 1", len(capSink.scenes))
	}
	sc := capSink.scenes[0]
	if len(sc.Lines) < 80 {
		t.Fatalf("expected footprint + weapon & radar 3D range ring lines, got %d", len(sc.Lines))
	}
	for _, ln := range sc.Lines {
		if ln.Y0 < 96.0 || ln.Y1 < 96.0 {
			t.Fatalf("expected 3D overlay line draped at/above terrain height 96, got Y0=%v Y1=%v", ln.Y0, ln.Y1)
		}
	}

	// 3. Wide zoom in 3D mode must never trip 2D orthographic strategic view,
	// while Classic fallback (!c.Enhanced()) must bypass Scene3D recording.
	cam.SetZoomAbout(640, 360, camera.ZoomFloor)
	if c.StrategicViewActive() || c.StrategicIconsActive() {
		t.Fatal("expected StrategicViewActive/StrategicIconsActive to stay false in 3D perspective at wide zoom")
	}
	c.SetEnhanced(false)
	var classicSink scene3DCapture
	c.RecordModernFrame().Replay(&classicSink)
	if len(classicSink.scenes) != 0 {
		t.Fatalf("expected Classic mode (!Enhanced) to skip Scene3D, got %d scenes", len(classicSink.scenes))
	}
}
