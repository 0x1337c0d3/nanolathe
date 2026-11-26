package client

import (
	"math"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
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
