package gpurender

import (
	"fmt"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/world"
)

func checkProceduralParticlesDevicePixels() error {
	pal := fixturePalette()
	const w, h = 256, 160
	r, err := NewChecked(&pal, w, h)
	if err != nil {
		return err
	}
	defer r.ResetSources()

	// 1. 2D procedural particles + replay-time family switching.
	var list2D drawlist.List
	list2D.RecordClear()
	list2D.RecordFill(drawlist.Fill{
		Rect:           drawlist.Rect{X: 10, Y: 10, W: 8, H: 8},
		Index:          200,
		Style:          drawlist.FillSolid,
		ParticleFamily: drawlist.ParticleFamilyExplosion,
	})
	list2D.RecordParticles2D(drawlist.Particles2D{
		Items: []drawlist.Particle2D{
			{
				Family:  drawlist.ParticleFamilyExplosion,
				Kind:    drawlist.ParticleFireball,
				X:       48,
				Y:       32,
				Radius:  18,
				Age:     0.20,
				Seed:    0.37,
				Opacity: 1.0,
				R:       1.2,
				G:       0.9,
				B:       0.5,
			},
			{
				Family:  drawlist.ParticleFamilyNano,
				Kind:    drawlist.ParticleNanoBeam,
				Segment: true,
				X:       68,
				Y:       16,
				EndX:    86,
				EndY:    48,
				Radius:  4.0,
				Age:     0.35,
				Seed:    0.5,
				Opacity: 1.0,
				R:       0.2,
				G:       1.0,
				B:       0.5,
			},
		},
	})
	list2D.RecordExpand()

	r.SetEffects(drawlist.AllEffects())
	imgModern := r.Execute(&list2D, w, h)
	if imgModern == nil {
		return fmt.Errorf("particles2D modern Execute returned nil")
	}
	pixModern := make([]byte, 4*w*h)
	imgModern.ReadPixels(pixModern)
	// Tagged Classic Fill at (12,12) must be suppressed when ExplosionParticles is on.
	offClassic := (12*w + 12) * 4
	if pixModern[offClassic] == 200 && pixModern[offClassic+1] == 200 {
		return fmt.Errorf("particles2D modern failed to suppress tagged classic Fill: got RGB=(%d,%d,%d)",
			pixModern[offClassic], pixModern[offClassic+1], pixModern[offClassic+2])
	}
	// Fireball centre at (48,32) must render bright warm emission (R > B).
	offFire := (32*w + 48) * 4
	if pixModern[offFire] <= 40 || pixModern[offFire] <= pixModern[offFire+2] {
		return fmt.Errorf("particles2D fireball centre=(%d,%d,%d), want warm bright emission",
			pixModern[offFire], pixModern[offFire+1], pixModern[offFire+2])
	}

	// Flipping ExplosionParticles off on the same recorded list restores the Classic Fill
	// and suppresses the procedural fireball without re-recording.
	classicExplosion := drawlist.AllEffects()
	classicExplosion.ExplosionParticles = false
	r.SetEffects(classicExplosion)
	imgClassic := r.Execute(&list2D, w, h)
	pixClassic := make([]byte, 4*w*h)
	imgClassic.ReadPixels(pixClassic)
	if pixClassic[offClassic] != 200 {
		return fmt.Errorf("particles2D classic fallback Fill pixel=%d, want 200", pixClassic[offClassic])
	}
	if pixClassic[offFire] > 10 {
		return fmt.Errorf("particles2D disabled ExplosionParticles still drew fireball=%d", pixClassic[offFire])
	}

	// 2. 3D soft-particle Z-buffer occlusion check.
	r.SetEffects(drawlist.AllEffects())
	const cellW, cellH = 16, 16
	ter := &world.Terrain{
		CellW:       cellW,
		CellH:       cellH,
		Plot:        make([]world.PlotCell, cellW*cellH),
		TileIndices: make([]uint16, (cellW/2)*(cellH/2)),
		TileSet:     make([][1024]byte, 1),
	}
	cam := camera.NewFromTerrain(cellW*16, cellH*16, cellW*16, cellH*16, w, h)
	cam.JumpToBattleViewCenter(128, 128)
	cam.ThreeD.Enabled = true
	view := cam.ResolveView3DAt(cam.PresentationView(), 0)

	// Place an opaque grey wall at (128, 0..60, 128) and two bright cyan flashes:
	// - one IN FRONT of the wall (closer to the South-looking-North camera, Z=156)
	// - one BEHIND the wall (occluded at Z=100, sampled through the wall)
	var list3D drawlist.List
	list3D.RecordClear()
	list3D.RecordScene3D(drawlist.Scene3D{
		Terrain: ter,
		View:    view,
		Verts: []drawlist.Vertex3D{
			{X: 90, Y: 0, Z: 128, Shade: 1.0},
			{X: 166, Y: 0, Z: 128, Shade: 1.0},
			{X: 166, Y: 70, Z: 128, Shade: 1.0},
			{X: 90, Y: 70, Z: 128, Shade: 1.0},
		},
		Faces: []drawlist.Face3D{
			{VertStart: 0, VertCount: 4, Color: 40, Opacity: 1.0, NoCull: true},
		},
		Particles: []drawlist.Particle3D{
			// Occluded green-cyan flash behind opaque wall (Z=108, Y=24): must be rejected by 24-bit depth!
			{
				Family: drawlist.ParticleFamilyNano, Kind: drawlist.ParticleFlash,
				X: 114, Y: 24, Z: 108, Radius: 18, Age: 0.05, Opacity: 1.0,
				R: 0.0, G: 1.3, B: 1.3,
			},
			// Unoccluded warm orange fireball in front of wall (Z=152, Y=22): must be visible!
			{
				Family: drawlist.ParticleFamilyExplosion, Kind: drawlist.ParticleFireball,
				X: 142, Y: 22, Z: 152, Radius: 20, Age: 0.15, Seed: 0.25, Opacity: 1.0,
				R: 1.2, G: 0.8, B: 0.3,
			},
		},
	})
	list3D.RecordExpand()

	img3D := r.Execute(&list3D, w, h)
	if img3D == nil {
		return fmt.Errorf("particles3D Execute returned nil")
	}
	pix3D := make([]byte, 4*w*h)
	img3D.ReadPixels(pix3D)

	sxOcc, syOcc, _, okOcc := view.ProjectFloat(114, 24, 108)
	sxVis, syVis, _, okVis := view.ProjectFloat(142, 22, 152)
	if !okOcc || !okVis {
		return fmt.Errorf("unexpected 3D test projection okOcc=%v okVis=%v", okOcc, okVis)
	}
	ixOcc, iyOcc := int(sxOcc+0.5), int(syOcc+0.5)
	ixVis, iyVis := int(sxVis+0.5), int(syVis+0.5)
	if ixOcc < 0 || ixOcc >= w || iyOcc < 0 || iyOcc >= h || ixVis < 0 || ixVis >= w || iyVis < 0 || iyVis >= h {
		return fmt.Errorf("3D test points outside %dx%d: occ=(%d,%d) vis=(%d,%d)", w, h, ixOcc, iyOcc, ixVis, iyVis)
	}
	occOff := (iyOcc*w + ixOcc) * 4
	visOff := (iyVis*w + ixVis) * 4
	// Occluded cyan flash has R=0, G=1.3, B=1.3 against grey wall (R==G==B~40):
	// if depth rejection failed, G and B would exceed R by > 80!
	if int(pix3D[occOff+1])-int(pix3D[occOff+0]) > 15 {
		return fmt.Errorf("occluded 3D particle leaked through opaque wall at (%d,%d): RGB=(%d,%d,%d)",
			ixOcc, iyOcc, pix3D[occOff], pix3D[occOff+1], pix3D[occOff+2])
	}
	// Visible warm fireball in front of wall must raise R well above B!
	if int(pix3D[visOff+0]) <= int(pix3D[visOff+2])+25 {
		return fmt.Errorf("visible 3D fireball missing at (%d,%d): RGB=(%d,%d,%d)",
			ixVis, iyVis, pix3D[visOff], pix3D[visOff+1], pix3D[visOff+2])
	}
	return nil
}
