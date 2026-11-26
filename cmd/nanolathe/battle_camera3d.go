package main

import (
	"fmt"
	"math"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/client"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/hud"
	"github.com/nanolathe-gg/nanolathe/internal/pool"
	"github.com/nanolathe-gg/nanolathe/internal/units"
	"github.com/nanolathe-gg/nanolathe/internal/world"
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

func stageCamera3DCoastal(opts Options, b *battleSession) error {
	if opts.Camera3DCoastal <= 0 || b == nil || b.sess == nil || b.cam == nil {
		return nil
	}
	staged := opts
	staged.BenchmarkScale = opts.Camera3DCoastal
	scene, err := stageCoastalBenchmark(staged, b.sess)
	if err != nil {
		return err
	}
	b.cam.JumpToBattleViewCenter(scene.X, scene.Z)
	b.syncCamera3DFocus()
	return nil
}

// syncOverlay3D mirrors presentation-only 3D build-placement ghosts,
// Shift-queued build sites, and terrain-draped range rings onto cl before
// frame recording.
func (b *battleSession) syncOverlay3D(cl *client.Client) {
	if cl == nil {
		return
	}
	if b == nil || b.cam == nil || !b.cam.Is3D() {
		cl.SetOverlay3D(client.Overlay3DState{})
		return
	}
	b.syncCamera3DFocus()

	var next client.Overlay3DState
	state := b.battleState()
	cur, hasFrame := b.currentSnapshot()

	// 1. Armed build-placement 3D ghost + prospective range rings.
	if state != nil && b.modernDrag == nil && state.PlacementArmed() && b.overWorld(state.Input.PointerX, state.Input.PointerY) {
		in := state.Input
		g := client.BuildGhost3D{
			Active:     true,
			CellX:      in.BuildCellX,
			CellZ:      in.BuildCellZ,
			FootX:      in.BuildFootX,
			FootZ:      in.BuildFootZ,
			SiteH:      in.BuildSiteH,
			Legal:      in.BuildOK,
			NeedsClear: in.BuildNeedsClear,
		}
		if b.cat != nil {
			if def, ok := b.cat.Unit(in.BuildDef); ok && def != nil {
				g.Model = def.ObjectName
				facing := b.communityPlacementFacing(def)
				g.Heading = units.HeadingWithFacing(32768, facing)
				showPlacementRanges := b.placementRangesActive(cl) || b.rangesShown()
				if showPlacementRanges {
					for slot, w := range [3]*content.WeaponDef{def.Weapon1Def, def.Weapon2Def, def.Weapon3Def} {
						if !content.IsWeaponInactive(w) {
							g.WeaponRadii[slot] = w.Range
						}
					}
					g.RadarRadius = int32(int16(def.RadarDistance))
					g.SonarRadius = int32(int16(def.SonarDistance))
					g.BuildRadius = int32(uint16(def.BuildDistance))
				}
			}
		}
		next.Ghost = g
	}

	// 2. Shift-queued mobile build orders (translucent 3DO holograms + footprints).
	showQueue := state != nil && (state.Input.ShiftHeld || b.resourceQueueFeedback != nil)
	if hasFrame && cur != nil && showQueue && len(cur.OrderQueues) > 0 {
		selectedOrHovered := make(map[pool.Handle]bool, 8)
		for _, u := range cur.Units {
			if u.Slot != 0 && u.Owner == cur.ViewingPlayer && (u.Flags&hud.SelectionFlag != 0 || u.Slot == b.footerHoverUnit) {
				selectedOrHovered[u.Slot] = true
			}
		}
		seenSite := make(map[[2]int32]bool, 8)
		for _, q := range cur.OrderQueues {
			if !selectedOrHovered[q.Unit] {
				continue
			}
			for _, o := range q.Primary {
				if o.BuildProduct == "" || o.FootX == 0 || o.FootZ == 0 {
					continue
				}
				fx, fz := int32(o.FootX), int32(o.FootZ)
				cx, cz := world.PlacementAnchor(o.GoalX, o.GoalZ, fx, fz)
				key := [2]int32{cx, cz}
				if seenSite[key] {
					continue
				}
				seenSite[key] = true
				var modelName string
				if b.cat != nil {
					if def, ok := b.cat.Unit(o.BuildProduct); ok && def != nil {
						modelName = def.ObjectName
					}
				}
				next.QueuedSites = append(next.QueuedSites, client.QueuedSite3D{
					Model:   modelName,
					CellX:   cx,
					CellZ:   cz,
					FootX:   fx,
					FootZ:   fz,
					SiteH:   int32(o.GoalY >> 16),
					Heading: 32768,
				})
			}
		}
	}

	// 3. Selected / hovered unit terrain-draped 3D range rings.
	showAllRanges := b.rangesShown()
	shiftHeld := state != nil && state.Input.ShiftHeld
	if hasFrame && cur != nil && (showAllRanges || shiftHeld) {
		for _, u := range cur.Units {
			if u.Slot == 0 {
				continue
			}
			selected := u.Flags&hud.SelectionFlag != 0
			hovered := u.Slot == b.footerHoverUnit
			if !selected && !hovered {
				continue
			}
			if !showAllRanges && u.Owner != cur.ViewingPlayer {
				continue
			}
			rs, ok := b.snapshotRanges(u)
			if !ok {
				continue
			}
			var entry client.UnitRange3D
			entry.X, entry.Y, entry.Z = u.X, u.Y, u.Z
			hasAny := false
			if showAllRanges || !rs.HasMover {
				for slot, w := range rs.Weapons {
					if w.Enabled && w.Range > 0 {
						entry.WeaponRadii[slot] = w.Range
						hasAny = true
					}
				}
			}
			if showAllRanges {
				if rs.Radar > 0 {
					entry.RadarRadius = rs.Radar
					hasAny = true
				}
				if rs.Sonar > 0 {
					entry.SonarRadius = rs.Sonar
					hasAny = true
				}
				if rs.RadarJam > 0 {
					entry.JamRadius = rs.RadarJam
					hasAny = true
				}
				if rs.BuildDistance > 0 {
					entry.BuildRadius = rs.BuildDistance
					hasAny = true
				}
			}
			if hasAny {
				next.Ranges = append(next.Ranges, entry)
			}
		}
	}

	cl.SetOverlay3D(next)
}
