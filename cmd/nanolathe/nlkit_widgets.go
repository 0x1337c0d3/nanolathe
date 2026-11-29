package main

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

func (k *nlKit) well(screen *ebiten.Image, r screenkit.Rect, alpha float64) {
	u := k.u()
	screenkit.Fill(screen, r, color.RGBA{6, 11, 6, uint8(225 * alpha)})
	if k.art != nil && k.art.frame != nil {
		sc := math.Max(1, math.Round(u*1.25))
		screenkit.NineSlice(screen, k.art.frame, r, nlFrameEdge, sc, false)
	} else {
		screenkit.Bevel(screen, r, 2*u, color.RGBA{35, 35, 31, 255}, color.RGBA{156, 156, 148, 255}, false)
	}
}

func (k *nlKit) buttonPlate(screen *ebiten.Image, id string, r screenkit.Rect, selected, disabled bool) {
	u := k.u()
	hover := k.hits.HoverAmount(id)
	pressed := k.hits.Active() == id && k.hits.Hot() == id
	if !k.art.drawButton(screen, r, pressed, disabled) {
		screenkit.Fill(screen, r, color.RGBA{70, 70, 63, 255})
		screenkit.Bevel(screen, r, max(1, 2*u), color.RGBA{201, 201, 193, 255}, color.RGBA{30, 30, 27, 255}, pressed)
	}
	if hover > 0 && !disabled {
		screenkit.Fill(screen, r.Inset(max(1, 3*u)), color.RGBA{255, 255, 255, uint8(8 * hover)})
	}
	if selected {
		screenkit.Outline(screen, r, max(1, u), color.RGBA{230, 206, 131, 255})
	}
}

func (k *nlKit) buttonCaption(screen *ebiten.Image, label string, x, y float64, st screenkit.Style) {
	outline := st
	outline.Top, outline.Bottom, outline.Shadow = color.RGBA{10, 12, 10, 235}, color.RGBA{}, 0
	d := max(0.65, st.Size/14)
	for _, off := range [4][2]float64{{-d, 0}, {d, 0}, {0, -d}, {0, d}} {
		k.fonts.Display.Draw(screen, label, x+off[0], y+off[1], outline)
	}
	st.Shadow = 0
	k.fonts.Display.Draw(screen, label, x, y, st)
}

func (k *nlKit) button(screen *ebiten.Image, id string, r screenkit.Rect, label string, gold, pulse bool, click func()) {
	u := k.u()
	if pulse {
		a := 0.35 + 0.25*math.Sin(k.clock*4)
		screenkit.Glow(screen, screenkit.Rect{X: r.X - 20*u, Y: r.Y - 16*u, W: r.W + 40*u, H: r.H + 32*u}, alphaC(color.RGBA{255, 205, 80, 255}, a))
	}
	disabled := click == nil
	k.buttonPlate(screen, id, r, gold, disabled)
	text := color.RGBA{244, 236, 206, 255}
	if gold {
		text = nlCream
	}
	if disabled {
		text = nlDim
	}
	size := max(8, 14*u)
	st := screenkit.Style{Size: size, Tracking: 0.06, Top: text, Upper: true, Align: 1, Shadow: 0.1}
	for st.Size > 6 && k.fonts.Display.Measure(label, st) > r.W-12*u {
		st.Size -= 0.5
	}
	k.buttonCaption(screen, label, r.X+r.W/2, r.Y+r.H/2+st.Size/2, st)
	k.hits.Add(screenkit.Region{ID: id, Rect: r, Disable: disabled, Click: click})
}

func (k *nlKit) lamp(screen *ebiten.Image, cx, cy, r float64, c color.RGBA, lit bool) {
	if lit {
		screenkit.Glow(screen, screenkit.Rect{X: cx - r*3, Y: cy - r*3, W: r * 6, H: r * 6}, alphaC(c, 0.5))
		screenkit.Disc(screen, cx, cy, r, lerpRGBA(c, color.RGBA{0, 0, 0, 255}, 0.35))
		screenkit.Disc(screen, cx, cy, r*0.72, c)
		screenkit.Disc(screen, cx-r*0.25, cy-r*0.25, r*0.25, color.RGBA{255, 255, 255, 200})
	} else {
		screenkit.Disc(screen, cx, cy, r, color.RGBA{34, 66, 40, 255})
		screenkit.Disc(screen, cx-r*0.2, cy-r*0.2, r*0.35, color.RGBA{70, 104, 74, 255})
	}
	screenkit.Ring(screen, cx, cy, r, max(1, r*0.14), color.RGBA{0, 0, 0, 255})
}

func (k *nlKit) arrow(screen *ebiten.Image, id string, r screenkit.Rect, left bool, enabled bool, click func()) {
	hover := k.hits.HoverAmount(id)
	k.buttonPlate(screen, id, r, false, !enabled)
	c := lerpRGBA(color.RGBA{40, 190, 60, 255}, color.RGBA{120, 255, 140, 255}, hover)
	if !enabled {
		c = color.RGBA{40, 70, 45, 255}
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	d := r.W * 0.22
	if left {
		d = -d
	}
	for i := 0.0; i < r.W*0.26; i += 1 {
		t := i / (r.W * 0.26)
		hh := (1 - t) * r.H * 0.26
		xx := cx - d + (d*2)*t
		screenkit.Fill(screen, screenkit.Rect{X: xx, Y: cy - hh, W: 1.2, H: hh * 2}, c)
	}
	if enabled {
		k.hits.Add(screenkit.Region{ID: id, Rect: r, Click: click})
	}
}

func (k *nlKit) arrowV(screen *ebiten.Image, id string, r screenkit.Rect, up, enabled bool, click func()) {
	k.buttonPlate(screen, id, r, false, !enabled)
	c := lerpRGBA(color.RGBA{40, 190, 60, 255}, color.RGBA{120, 255, 140, 255}, k.hits.HoverAmount(id))
	if !enabled {
		c = color.RGBA{40, 70, 45, 255}
	}
	dy := -1.0
	if !up {
		dy = 1
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	screenkit.Poly(screen, []float64{cx, cy + dy*r.H*0.22, cx - r.W*0.24, cy - dy*r.H*0.16, cx + r.W*0.24, cy - dy*r.H*0.16}, c)
	if enabled {
		k.hits.Add(screenkit.Region{ID: id, Rect: r, Click: click})
	}
}

func (k *nlKit) chevron(screen *ebiten.Image, cx, cy, dx, dy, r float64, c color.RGBA) {
	w := max(1, r*0.4)
	tipX, tipY := cx+dx*r*0.5, cy+dy*r*0.5
	backX, backY := cx-dx*r*0.5, cy-dy*r*0.5
	screenkit.Line(screen, tipX, tipY, backX-dy*r, backY-dx*r, w, c)
	screenkit.Line(screen, tipX, tipY, backX+dy*r, backY+dx*r, w, c)
}

func (k *nlKit) drawScrollbar(screen *ebiten.Image, id string, l *nlScrollList, list screenkit.Rect) {
	if l.rows <= l.shown {
		return
	}
	u := k.u()
	ax := list.X + list.W + 10*u
	k.arrowV(screen, id+"-up", screenkit.Rect{X: ax, Y: list.Y, W: 40 * u, H: 40 * u}, true, l.top > 0, func() { l.scroll(l.top - 1) })
	k.arrowV(screen, id+"-down", screenkit.Rect{X: ax, Y: list.Y + list.H - 40*u, W: 40 * u, H: 40 * u}, false, l.top+l.shown < l.rows, func() { l.scroll(l.top + 1) })
	track := screenkit.Rect{X: ax + 17*u, Y: list.Y + 46*u, W: 6 * u, H: list.H - 92*u}
	if track.H <= 0 {
		return
	}
	screenkit.Fill(screen, track, color.RGBA{20, 24, 20, 200})
	th := track.H * float64(l.shown) / float64(l.rows)
	ty := track.Y + (track.H-th)*float64(l.top)/float64(l.rows-l.shown)
	screenkit.Fill(screen, screenkit.Rect{X: track.X, Y: ty, W: track.W, H: th}, color.RGBA{120, 200, 120, 220})
	k.hits.Add(screenkit.Region{ID: id + "-track", Rect: screenkit.Rect{X: ax, Y: track.Y, W: 40 * u, H: track.H}, Drag: func(_, py float64) {
		if !l.dragging {
			l.dragging = true
			l.grab = th / 2
			if py >= ty && py < ty+th {
				l.grab = py - ty
			}
		}
		frac := clamp((py-track.Y-l.grab)/(track.H-th), 0, 1)
		l.scroll(int(math.Round(frac * float64(l.rows-l.shown))))
	}})
	l.area.W += 50 * u
}

func (k *nlKit) drawToast(screen *ebiten.Image) {
	if k.toastLeft <= 0 || k.toast == "" {
		return
	}
	u := k.u()
	a := min(1, k.toastLeft/0.4)
	f := k.fonts.Display
	st := screenkit.Style{Size: 14 * u, Tracking: 0.12, Top: alphaC(nlGreenText, a), Upper: true, Align: 1}
	tw := f.Measure(k.toast, st) + 40*u
	r := screenkit.Rect{X: k.width/2 - tw/2, Y: 100 * u, W: tw, H: 40 * u}
	screenkit.Fill(screen, r, color.RGBA{6, 14, 6, uint8(220 * a)})
	screenkit.Outline(screen, r, 1.5*u, alphaC(color.RGBA{60, 120, 60, 255}, a))
	f.Draw(screen, k.toast, k.width/2, r.Y+27*u, st)
}

func (k *nlKit) drawHintsBar(screen *ebiten.Image, hints [][2]string) {
	u := k.u()
	x := k.width - 56*u
	y := k.height - 14*u
	df, bf := k.fonts.Display, k.fonts.Body
	for i := len(hints) - 1; i >= 0; i-- {
		h := hints[i]
		ls := screenkit.Style{Size: 10 * u, Top: color.RGBA{150, 142, 116, 255}, Align: 2}
		x -= bf.Draw(screen, h[1], x, y, ls) + 6*u
		ks := screenkit.Style{Size: 10 * u, Tracking: 0.08, Top: color.RGBA{220, 210, 170, 255}, Align: 2, Verbatim: true}
		kw := df.Measure(h[0], ks)
		if h[0] == "lr" || h[0] == "ud" {
			kw = 22 * u
		}
		screenkit.Outline(screen, screenkit.Rect{X: x - kw - 6*u, Y: y - 12*u, W: kw + 12*u, H: 16 * u}, 1*u, color.RGBA{90, 86, 70, 255})
		cx, cy, c := x-kw/2, y-4*u, color.RGBA{220, 210, 170, 255}
		switch h[0] {
		case "lr":
			k.chevron(screen, cx-6*u, cy, -1, 0, 3.5*u, c)
			k.chevron(screen, cx+6*u, cy, 1, 0, 3.5*u, c)
		case "ud":
			k.chevron(screen, cx-6*u, cy, 0, -1, 3.5*u, c)
			k.chevron(screen, cx+6*u, cy, 0, 1, 3.5*u, c)
		default:
			df.Draw(screen, h[0], x, y, ks)
		}
		x -= kw + 26*u
	}
}

func wrapDiagnosticLines(text string, measure func(string) float64, width float64) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	paras := strings.Split(text, "\n")
	if len(paras) == 0 {
		return []string{""}
	}
	var out []string
	for _, p := range paras {
		if p == "" {
			out = append(out, "")
			continue
		}
		if measure == nil || width <= 0 || measure(p) <= width {
			out = append(out, p)
			continue
		}
		s := p
		for s != "" {
			if measure(s) <= width {
				out = append(out, s)
				break
			}
			cut := -1
			lastDelim := -1
			for i, r := range s {
				_, size := utf8.DecodeRuneInString(s[i:])
				end := i + size
				if measure(s[:end]) > width {
					break
				}
				cut = end
				switch r {
				case ' ', '/', '\\', '_', ',', '.', ':', '-', '|':
					lastDelim = end
				}
			}
			if lastDelim > 0 {
				cut = lastDelim
			}
			if cut <= 0 {
				_, size := utf8.DecodeRuneInString(s)
				cut = max(1, size)
			}
			piece := strings.TrimRight(s[:cut], " ")
			if piece == "" {
				piece = s[:cut]
			}
			out = append(out, piece)
			s = strings.TrimLeft(s[cut:], " ")
		}
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func (k *nlKit) drawErrorModal(screen *ebiten.Image, title, message string, dismiss func()) {
	u := k.u()
	screenkit.Fill(screen, screenkit.Rect{W: k.width, H: k.height}, color.RGBA{0, 0, 0, 165})
	k.hits.Add(screenkit.Region{ID: "nl-error-block", Rect: screenkit.Rect{W: k.width, H: k.height}})
	w := min(780*u, max(320*u, k.width-80*u))
	st := screenkit.Style{Size: 13.5 * u, Top: nlBody, Verbatim: true}
	lines := wrapDiagnosticLines(message, func(s string) float64 { return k.fonts.Body.Measure(s, st) }, w-64*u)
	lineStep := 13.5 * u * 1.65
	headerH := 82 * u
	footerH := 76 * u
	maxH := max(200*u, k.height-64*u)
	maxVisible := max(3, int((maxH-headerH-footerH)/lineStep))
	visible := min(len(lines), maxVisible)
	k.errMaxScroll = max(0, len(lines)-visible)
	k.errScroll = max(0, min(k.errScroll, k.errMaxScroll))
	h := max(200*u, headerH+float64(visible)*lineStep+footerH)
	r := screenkit.Rect{X: k.width/2 - w/2, Y: k.height/2 - h/2, W: w, H: h}
	k.well(screen, r, 1)
	k.fonts.Display.Draw(screen, title, r.X+32*u, r.Y+52*u, screenkit.Style{Size: 22 * u, Tracking: 0.04, Top: nlAmber, Upper: true})
	y := r.Y + headerH + 13.5*u
	for _, line := range lines[k.errScroll : k.errScroll+visible] {
		k.fonts.Body.Draw(screen, line, r.X+32*u, y, st)
		y += lineStep
	}
	if k.errMaxScroll > 0 {
		hint := fmt.Sprintf("Lines %d-%d of %d (Up/Down or wheel to scroll)", k.errScroll+1, k.errScroll+visible, len(lines))
		k.fonts.Body.Draw(screen, hint, r.X+32*u, r.Y+h-38*u, screenkit.Style{Size: 11 * u, Top: nlDim, Verbatim: true})
	}
	bw := 160 * u
	k.button(screen, "nl-error-ok", screenkit.Rect{X: r.X + w - 32*u - bw, Y: r.Y + h - 64*u, W: bw, H: 42 * u}, "OK", true, false, dismiss)
}
