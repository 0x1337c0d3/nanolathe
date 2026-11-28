package main

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

func (f *nlFrontend) drawLoading(screen *ebiten.Image, g *gameShell, _ float64) {
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body

	k.drawTextureBackdrop(screen)
	w, h := k.w(), k.h()
	screenkit.VGradient(screen, screenkit.Rect{X: 0, Y: 0, W: w, H: h}, color.RGBA{0, 0, 0, 90}, color.RGBA{0, 0, 0, 185})

	hx := 56 * u
	hx += drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u) + 18*u
	df.Draw(screen, "Preparing Battle", hx, 58*u, screenkit.Style{Size: 20 * u, Tracking: 0.1, Top: nlKicker, Upper: true})

	cardW, cardH := 1020*u, 540*u
	card := screenkit.Rect{X: w/2 - cardW/2, Y: h/2 - cardH/2 + 16*u, W: cardW, H: cardH}
	k.well(screen, card, 1)

	l := g.loading
	mapName := g.setup.MapName
	if l != nil && l.mapName != "" {
		mapName = l.mapName
	}

	// Left side: map preview & match selection summary.
	pad := 32 * u
	picSize := 320 * u
	picRect := screenkit.Rect{X: card.X + pad, Y: card.Y + pad, W: picSize, H: picSize}
	screenkit.Fill(screen, picRect, color.RGBA{6, 10, 6, 255})
	if img := f.mapPreviewImage(g, mapName, 320, 320); img != nil {
		screenkit.Image(screen, img, picRect, 1, false)
	}
	screenkit.Outline(screen, picRect, 1.5*u, color.RGBA{92, 104, 84, 255})

	title := mapName
	if d := g.mapDataFor(mapName); d != nil && d.label != "" {
		title = d.label
	}
	if title != "" {
		df.Draw(screen, title, picRect.X, picRect.Y+picRect.H+34*u, fitStyle(df, title, screenkit.Style{Verbatim: true, Size: 22 * u, Tracking: 0.04, Top: nlCream}, picSize, 12*u))
	}
	lines := g.loadingSelectionLines()
	if l != nil {
		if !l.restrictionLinesRead {
			l.restrictionLines, l.restrictionLinesRead = g.loadingRestrictionLines(), true
		}
		lines = append(lines, l.restrictionLines...)
	}
	ly := picRect.Y + picRect.H + 62*u
	for _, line := range lines {
		if ly > card.Y+card.H-20*u {
			break
		}
		bf.Draw(screen, line, picRect.X, ly, fitStyle(bf, line, screenkit.Style{Verbatim: true, Size: 11.5 * u, Top: nlDim}, picSize, 8.5*u))
		ly += 20 * u
	}

	// Right side: the six loading stage bars + optional remaster progress.
	rx := picRect.X + picRect.W + 38*u
	rw := card.X + card.W - pad - rx
	ry := card.Y + pad + 14*u
	df.Draw(screen, "Loading Stages", rx, ry, screenkit.Style{Size: 12 * u, Tracking: 0.24, Top: nlKicker, Upper: true})
	ry += 24 * u

	rowStep := 66 * u
	for i, stage := range retailLoadBars {
		pct := 0
		if l != nil {
			pct = min(100, max(0, int(l.percent[i].Load())))
		}
		done := pct >= 100
		y := ry + float64(i)*rowStep

		k.lamp(screen, rx+8*u, y+10*u, 5.5*u, nlGreen, done)
		labelColor := nlBody
		if done {
			labelColor = nlCream
		}
		df.Draw(screen, stage.label, rx+24*u, y+15*u, screenkit.Style{Size: 15 * u, Tracking: 0.08, Top: labelColor, Upper: true})
		pctText := fmt.Sprintf("%d%%", pct)
		pctColor := nlKicker
		if done {
			pctColor = nlGreenText
		}
		df.Draw(screen, pctText, rx+rw, y+15*u, screenkit.Style{Verbatim: true, Size: 14 * u, Top: pctColor, Align: 2})

		bar := screenkit.Rect{X: rx, Y: y + 24*u, W: rw, H: 20 * u}
		screenkit.Fill(screen, bar, color.RGBA{8, 12, 8, 245})
		if pct > 0 {
			fillW := bar.W * float64(pct) / 100
			topC, botC := color.RGBA{255, 224, 128, 255}, color.RGBA{176, 132, 42, 255}
			if done {
				topC, botC = color.RGBA{128, 248, 146, 255}, color.RGBA{24, 152, 48, 255}
			}
			screenkit.VGradient(screen, screenkit.Rect{X: bar.X + 2*u, Y: bar.Y + 2*u, W: max(0, fillW-4*u), H: bar.H - 4*u}, topC, botC)
		}
		screenkit.Outline(screen, bar, u, color.RGBA{64, 76, 60, 255})
	}

	if l != nil {
		if rem := l.remaster.Load(); rem != nil {
			status := fmt.Sprintf("Synthesizing 2× detail terrain (%d%%)", min(100, max(0, rem.percent)))
			bf.Draw(screen, status, rx, card.Y+card.H-24*u, fitStyle(bf, status, screenkit.Style{Verbatim: true, Size: 12 * u, Top: nlAmber}, rw, 9*u))
		}
	}
}
