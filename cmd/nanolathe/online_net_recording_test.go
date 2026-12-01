package main

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

type networkRecordingTrace struct {
	overlayTrace
	glyphs       []drawlist.Glyphs
	textInRegion bool
}

func (s *networkRecordingTrace) Glyphs(g drawlist.Glyphs) {
	s.glyphs = append(s.glyphs, g)
	s.textInRegion = s.textInRegion || s.open
}

// The full production HUD magnifies the network meter through
// viewportOverlayRegion while keeping its physical footprint clear of chrome
// insets, the physical +fps panel and the scaled message column
// (DESIGN_INTERFACE_HUD_INPUT §3.3).
func TestOnlineNetworkProductionRecordingClearsScaledChrome(t *testing.T) {
	for _, tc := range []struct {
		w, h    int
		uiScale int
	}{
		{1280, 720, 0},
		{1281, 1440, 0},
		{2560, 1440, 0},
		{3840, 2160, 0},
		{5120, 2880, 0},
		{1280, 720, 4},
	} {
		for _, messages := range []int{0, 3} {
			t.Run(fmt.Sprintf("%dx%d/ui%d/messages%d", tc.w, tc.h, tc.uiScale, messages), func(t *testing.T) {
				b := newTestBattle(testCatalogON05(), testWorldON05(40, 40))
				t.Cleanup(b.cl.Close)
				b.cl.Resize(tc.w, tc.h)
				b.cam.ViewW, b.cam.ViewH = int32(tc.w), int32(tc.h)
				b.cl.SetCamera(b.cam)
				b.cl.SetEnhanced(true)
				b.cl.SetTerrain(b.sess.World)
				prefs := settings.DefaultPresentation()
				prefs.UIScale = tc.uiScale
				b.hostPresentation = &prefs
				b.fpsVisible = true
				const tick = 5400
				b.sess.Clock.GlobalTick = tick
				b.sess.Snapshot.BeginWrite()
				if err := b.sess.Snapshot.Publish(tick); err != nil {
					t.Fatal(err)
				}
				b.cl.Step(1.0 / 30)
				clock := &netClock{at: time.Unix(1000, 0)}
				b.multiplayer = &battleMultiplayer{net: netCaptureStats(netCaptureCase{humans: 10, reported: true}, tick, clock)}
				h := &retailBattleHUD{console: netTestFont(), primaryFont: netTestFont()}
				b.hud = h
				b.cl.SetFNT(h.console)
				b.cl.SetMessageFNT(h.primaryFont)
				for range messages {
					b.cl.MessageRing().Append("message", 1, 0, 10, tick)
				}
				b.cl.SetUIStage(battleHUDUIStage{hud: h, battle: b})
				b.cl.BeginPresentationFrame()
				scale := int(b.viewportOverlayScale())
				left, top, bottom := b.cam.ChromeInset()
				layout := onlineNetMeasure(h.console, b.multiplayer.net.overlay(b.sess)).placeScaled(tc.w, tc.h, scale, true, b.cl.MessageColumnBottom(), camera.ChromeInsets{Left: left, Top: top, Bottom: bottom})
				phys := scaleChromeRect(layout.backdrop, scale)
				world := image.Rect(int(left), int(top), tc.w, tc.h-int(bottom))
				fps := image.Rect(tc.w-onlineFPSPanelW-onlineFPSPanelMargin, onlineFPSPanelMargin, tc.w-onlineFPSPanelMargin, onlineFPSPanelMargin+onlineFPSPanelH)
				if !layout.fits || !phys.In(world) || phys.Overlaps(fps) || phys.Min.Y < b.cl.MessageColumnBottom() {
					t.Fatalf("physical layout %v (scale %d) overlaps reserved areas: world %v, FPS %v, messages end %d", phys, scale, world, fps, b.cl.MessageColumnBottom())
				}
				trace := &networkRecordingTrace{}
				b.cl.RecordModernFrame().Replay(trace)
				wantInRegion := scale > 1
				found := false
				for _, fill := range trace.fills {
					if fill.rect == (drawlist.Rect{X: int32(layout.backdrop.Min.X), Y: int32(layout.backdrop.Min.Y), W: int32(layout.backdrop.Dx()), H: int32(layout.backdrop.Dy())}) {
						found = true
						if fill.inWorld != wantInRegion {
							t.Fatalf("network backdrop %v inWorld=%v, want %v at scale %d", fill.rect, fill.inWorld, wantInRegion, scale)
						}
					}
				}
				if !found || len(trace.glyphs) == 0 {
					t.Fatalf("production network recording: backdrop found %v, %d glyph runs", found, len(trace.glyphs))
				}
				if first := trace.glyphs[0]; first.X != int32(layout.x) || first.Y != int32(layout.y) {
					t.Fatalf("network text origin (%d,%d), want virtual (%d,%d)", first.X, first.Y, layout.x, layout.y)
				}
			})
		}
	}
}
