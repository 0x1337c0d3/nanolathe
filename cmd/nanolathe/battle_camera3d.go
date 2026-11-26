package main

import (
	"fmt"
	"math"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/client"
)

func applyCamera3DOptions(cam *camera.Camera, opts Options) {
	if cam == nil {
		return
	}
	if opts.Camera3D {
		cam.ThreeD.Enabled = true
	}
	if opts.Camera3DPitch != 0 {
		cam.ThreeD.PitchOverride = opts.Camera3DPitch * math.Pi / 180.0
	}
	if opts.Camera3DYaw != 0 {
		cam.ThreeD.Yaw = opts.Camera3DYaw * math.Pi / 180.0
	}
	if opts.Camera3DFOV > 0 {
		cam.ThreeD.FOVDeg = opts.Camera3DFOV
	}
	if opts.Camera3DZoom > 0 {
		cam.ThreeD.ExtraZoom = opts.Camera3DZoom
	}
	if opts.Camera3DNoFog {
		cam.ThreeD.RevealTerrain = true
	}
	if opts.Camera3DPan != "" {
		var dx, dz int32
		if _, err := fmt.Sscanf(opts.Camera3DPan, "%d,%d", &dx, &dz); err == nil {
			cam.Pan(dx, dz)
		}
	}
}

func (b *battleSession) toggleCamera3D(cl *client.Client) {
	if b == nil || b.cam == nil {
		return
	}
	if cl != nil {
		cl.CancelPreRecord()
	}
	if !b.cam.ThreeD.Enabled && cl != nil && !cl.Enhanced() {
		// Ensure modern GPU renderer is active when entering 3D mode.
		requestRendererToggle(cl)
	}
	b.cam.ThreeD.Enabled = !b.cam.ThreeD.Enabled
	b.cam.Clamp()
	b.syncCamera3DFocus()
	if cl != nil {
		cl.SnapCameraBlend()
		cl.BumpPresentationEpoch()
	}
}

// syncCamera3DFocus updates cam.ThreeD.FocusY on the host goroutine so picking
// helpers (ScreenToWorld, ScreenToRecord, selection bands) see the same ground
// focus elevation as the stateless 3D frame recorder, without mutating cam
// inside RecordModernFrame.
func (b *battleSession) syncCamera3DFocus() {
	if b == nil || b.cam == nil || !b.cam.Is3D() || b.sess == nil || b.sess.World == nil {
		return
	}
	t := b.sess.World
	tx, tz := b.cam.TargetGroundPoint(b.cam.PresentationView())
	b.cam.ThreeD.FocusY = camera.SmoothedFocusY(t.CellW, t.CellH, t.SeaLevel, t.HeightAt, tx, tz)
}
