package main

import (
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/client"
	"github.com/nanolathe-gg/nanolathe/internal/palette"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/render"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// nlKit is the shared screenkit chrome, typography, pointer and widget state
// used by the native front-end shell (nlFrontend), the map generator panel,
// and the Nanolathe settings screen.
type nlKit struct {
	ready     bool
	fonts     screenkit.Fonts
	art       *nlArt
	baseFS    vfs.FSOps
	baseOwned *vfs.FS

	hits      screenkit.Hits
	anim      map[string]float64
	ui        nlUICache
	clock, dt float64
	lastFrame time.Time
	width     float64
	height    float64

	canvasScale                float64
	deviceScale                float64
	deviceScaleRead            bool
	deviceScaleAt              float64
	deviceScaleW, deviceScaleH float64

	pointer       *client.Cursors
	pointerCS     *contentSet
	pointerPal    *palette.Tables
	pointerImages map[*formats.GAFFrame]*ebiten.Image
	pointerClock  time.Time
	pointerTick   int64
	pointerUnder  *ebiten.Image
	pointerRect   image.Rectangle

	toast     string
	toastLeft float64
}

func newNLKit() *nlKit {
	return &nlKit{anim: map[string]float64{}}
}

func (k *nlKit) w() float64 { return k.width }
func (k *nlKit) h() float64 { return k.height }
func (k *nlKit) u() float64 { return min(k.height/900, k.width/1560) }

// ensureReady loads or shares the screenkit fonts and optional base-install
// plate/frame art. Missing TA bitmaps leave the art pointers nil, selecting
// analytical screenkit bevels and typography instead.
func (k *nlKit) ensureReady(g *gameShell) bool {
	if k.ready {
		k.fonts = k.fonts.Refresh()
		return true
	}
	if nl := nlScreenInst; nl != nil && nl.ready {
		k.fonts, k.art, k.ready = nl.fonts.Refresh(), nl.art, true
		return true
	}
	if g != nil && g.cs != nil && k.baseFS == nil {
		if len(g.cs.baseRoots) > 0 {
			base := vfs.New()
			if err := base.MountGameDirectories(g.cs.baseRoots); err == nil {
				k.baseFS, k.baseOwned = base, base
			} else {
				_ = base.Close()
				k.baseFS = g.cs.fs
			}
		} else {
			k.baseFS = g.cs.fs
		}
	}
	k.fonts = screenkit.LoadFonts()
	k.art = loadNLArt(k.baseFS)
	k.ready = true
	return true
}

func (k *nlKit) release() {
	if k == nil {
		return
	}
	if k.pointerUnder != nil {
		k.pointerUnder.Deallocate()
		k.pointerUnder = nil
	}
	k.pointerImages = nil
	if k.baseOwned != nil {
		_ = k.baseOwned.Close()
		k.baseOwned, k.baseFS = nil, nil
	}
}

func (k *nlKit) beginFrame(screen *ebiten.Image, now time.Time) float64 {
	dt := 1.0 / 60
	if !k.lastFrame.IsZero() {
		dt = min(0.1, now.Sub(k.lastFrame).Seconds())
	}
	k.lastFrame = now
	k.clock += dt
	k.dt = dt
	k.toastLeft = max(0, k.toastLeft-dt)
	b := screen.Bounds()
	k.width, k.height = float64(b.Dx()), float64(b.Dy())
	nlScreenW, nlScreenH = k.width, k.height
	k.hits.Begin()
	return dt
}

func (k *nlKit) cachedDeviceScale() float64 {
	if k.canvasScale > 0 {
		return k.canvasScale
	}
	if !k.deviceScaleRead || k.clock-k.deviceScaleAt >= 0.25 || k.width != k.deviceScaleW || k.height != k.deviceScaleH {
		scale := ebiten.Monitor().DeviceScaleFactor()
		if scale <= 0 {
			scale = 1
		}
		k.deviceScale, k.deviceScaleRead = scale, true
		k.deviceScaleAt, k.deviceScaleW, k.deviceScaleH = k.clock, k.width, k.height
	}
	return max(1, k.deviceScale)
}

func (k *nlKit) previewSize() (int, int) {
	scale := k.cachedDeviceScale()
	w, h := int(k.width/scale), int(k.height/scale)
	if w > 1920 {
		h = h * 1920 / w
		w = 1920
	}
	return max(320, (w+63)/64*64), max(240, (h+63)/64*64)
}

func (k *nlKit) ease(id string, target, rate float64) float64 {
	cur, ok := k.anim[id]
	if !ok {
		cur = target
	}
	cur += (target - cur) * min(1, k.dt*rate)
	if math.Abs(target-cur) < 0.002 {
		cur = target
	}
	k.anim[id] = cur
	return cur
}

// drawTitle draws the content's authored title when set, else the spliced
// NANOLATHE stone wordmark when available, else NANOLATHE in Display gold; it
// returns the advance width drawn.
func drawNLWordmark(screen *ebiten.Image, fonts screenkit.Fonts, art *nlArt, g *gameShell, x, y, u float64) float64 {
	if title := g.contentTitle(); title != "" {
		upper := strings.ToUpper(title)
		st := fitStyle(fonts.Display, upper, screenkit.Style{Verbatim: true, Size: 34 * u, Tracking: 0.08, Top: nlGoldTop, Bottom: nlGoldBottom, Shadow: 0.06}, 520*u, 18*u)
		return fonts.Display.Draw(screen, upper, x, y+38*u, st)
	}
	if art != nil && art.wordmark != nil {
		b := art.wordmark.Bounds()
		sc := 44 * u / float64(b.Dy())
		screenkit.Image(screen, art.wordmark, screenkit.Rect{X: x, Y: y, W: float64(b.Dx()) * sc, H: 44 * u}, 1, true)
		return float64(b.Dx()) * sc
	}
	return fonts.Display.Draw(screen, "NANOLATHE", x, y+38*u, screenkit.Style{Size: 34 * u, Tracking: 0.08, Top: nlGoldTop, Bottom: nlGoldBottom, Shadow: 0.06})
}

func (k *nlKit) bindPointer(g *gameShell) {
	if g == nil || g.cs == k.pointerCS {
		return
	}
	k.pointerCS, k.pointer, k.pointerPal = g.cs, nil, nil
	k.pointerImages = map[*formats.GAFFrame]*ebiten.Image{}
	k.pointerClock, k.pointerTick = time.Time{}, 0
	if g.cs == nil || g.cs.fs == nil {
		return
	}
	k.pointer, _ = client.LoadCursors(g.cs.fs)
	if g.assets != nil {
		k.pointerPal = g.assets.pal
	}
}

func (k *nlKit) ownsPointer(active bool) bool {
	if !active || k == nil || k.pointer == nil || k.pointerPal == nil {
		return false
	}
	f := k.pointer.Frame()
	return f != nil && f.Width > 0 && f.Height > 0
}

func (k *nlKit) restorePointer(screen *ebiten.Image) {
	if k.pointerUnder == nil || k.pointerRect.Empty() {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(k.pointerRect.Min.X), float64(k.pointerRect.Min.Y))
	screen.DrawImage(k.pointerUnder, op)
	k.pointerRect = image.Rectangle{}
}

func (k *nlKit) drawPointer(screen *ebiten.Image, now time.Time, active, loading bool, pres settings.Presentation) {
	if k.pointer != nil {
		shape := render.CursorNormal
		if loading {
			shape = render.CursorHourglass
		}
		k.pointer.SetIndex(shape)
		if k.pointerClock.IsZero() {
			k.pointerClock = now
		}
		ticks := int64(now.Sub(k.pointerClock)) * 30 / int64(time.Second)
		if ticks > k.pointerTick {
			k.pointer.Step(int(ticks - k.pointerTick))
			k.pointerTick = ticks
		}
	}
	if !k.ownsPointer(active) {
		return
	}
	f := k.pointer.Frame()
	img := k.pointerImages[f]
	if img == nil {
		rgba := nlGAFImage(f, k.pointerPal)
		if rgba == nil {
			return
		}
		img = ebiten.NewImageFromImage(rgba)
		k.pointerImages[f] = img
	}
	x, y := ebiten.CursorPosition()
	sc := max(1, math.Round(2*k.u()))
	if pres.CursorScale > 0 && pres.Renderer != "classic" {
		sc = float64(pres.CursorScale)
	}
	r := nlPointerRect(f, x, y, sc)
	clip := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H)).Intersect(screen.Bounds())
	if clip.Empty() {
		return
	}
	if k.pointerUnder == nil || k.pointerUnder.Bounds().Dx() != clip.Dx() || k.pointerUnder.Bounds().Dy() != clip.Dy() {
		if k.pointerUnder != nil {
			k.pointerUnder.Deallocate()
		}
		k.pointerUnder = ebiten.NewImage(clip.Dx(), clip.Dy())
	}
	k.pointerUnder.Clear()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(-clip.Min.X), float64(-clip.Min.Y))
	k.pointerUnder.DrawImage(screen, op)
	k.pointerRect = clip
	screenkit.Image(screen, img, r, 1, true)
}

func (k *nlKit) drawTextureBackdrop(screen *ebiten.Image) {
	screen.Fill(color.RGBA{14, 13, 10, 255})
	if k.art != nil && k.art.texture != nil {
		tb := k.art.texture.Bounds()
		sc := math.Max(2, math.Round(k.u()*2))
		for y := 0.0; y < k.height; y += float64(tb.Dy()) * sc {
			for x := 0.0; x < k.width; x += float64(tb.Dx()) * sc {
				screenkit.Image(screen, k.art.texture, screenkit.Rect{X: x, Y: y, W: float64(tb.Dx()) * sc, H: float64(tb.Dy()) * sc}, 0.55, true)
			}
		}
	}
}
