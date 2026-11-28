package main

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/mission"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
)

var nlResultHeaders = [len(resultBars)]string{
	"Kills",
	"Losses",
	"Energy Prod",
	"Metal Prod",
	"Energy Wasted",
	"Metal Wasted",
	"Score",
}

func (f *nlFrontend) leaveResults(g *gameShell, action ui.ResultAction) {
	if g == nil {
		return
	}
	f.resultsOpen = false
	g.playMenuCue("BigButton")
	if b := g.battle; b != nil {
		b.restorePostBattlePalette(clPtr)
		b.doResultAction(action, clPtr)
		return
	}
	if action == ui.ResultActionSkirmish {
		g.openFrontendSkirmish()
	} else {
		g.openFrontendHome()
	}
}

func (f *nlFrontend) campaignResultContinuation(g *gameShell) (label string, available bool) {
	if g == nil || g.battle == nil || g.battle.sess == nil || g.battle.sess.Mission == nil || g.battle.sess.Mission.Type != mission.TypeCampaign || g.battle.postBattle == nil {
		return "", false
	}
	if _, ok := g.battle.postBattle.SelectedMission(); !ok {
		return "", false
	}
	if _, hasNext := g.battle.postBattle.NextMission(); hasNext {
		return "Next Mission", true
	}
	return "Retry Mission", true
}

func (f *nlFrontend) leaveCampaignContinue(g *gameShell) {
	if g == nil || g.battle == nil {
		return
	}
	if !g.battle.prepareNativeResultMissionSelection() {
		return
	}
	f.leaveResults(g, ui.ResultActionContinue)
}

func (f *nlFrontend) updateResults(g *gameShell, in screenkit.Input) {
	enter := (in.KeyPressed(ebiten.KeyEnter) || in.KeyPressed(ebiten.KeyNumpadEnter)) && !ebiten.IsKeyPressed(ebiten.KeyAlt)
	_, canCampaignContinue := f.campaignResultContinuation(g)
	canSkirmish := g.battle == nil || (!g.battle.onlineBattle() && (g.battle.sess == nil || g.battle.sess.Mission == nil))
	switch {
	case in.KeyPressed(ebiten.KeyEscape):
		f.leaveResults(g, ui.ResultActionMainMenu)
	case enter:
		switch {
		case canCampaignContinue:
			f.leaveCampaignContinue(g)
		case canSkirmish:
			f.leaveResults(g, ui.ResultActionSkirmish)
		default:
			f.leaveResults(g, ui.ResultActionMainMenu)
		}
	}
}

func (f *nlFrontend) drawResults(screen *ebiten.Image, g *gameShell, dt float64) {
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body
	f.resultsT = min(1, f.resultsT+dt/0.55)
	reveal := 1 - math.Pow(1-f.resultsT, 3)

	k.drawTextureBackdrop(screen)
	w, h := k.w(), k.h()
	screenkit.VGradient(screen, screenkit.Rect{X: 0, Y: 0, W: w, H: h}, color.RGBA{0, 0, 0, 110}, color.RGBA{0, 0, 0, 205})

	// Outcome title & battle duration.
	view := f.results
	outcome := "Battle Complete"
	topColor, botColor := nlGoldTop, nlGoldBottom
	switch {
	case view.Draw:
		outcome = "Draw"
		topColor, botColor = nlCream, nlKicker
	case strings.EqualFold(view.Kind, "victory"):
		outcome = "Victory"
		topColor, botColor = color.RGBA{204, 255, 210, 255}, color.RGBA{46, 190, 72, 255}
	case strings.EqualFold(view.Kind, "defeat"):
		outcome = "Defeat"
		topColor, botColor = color.RGBA{255, 198, 186, 255}, color.RGBA{196, 56, 38, 255}
	}

	hx := 56 * u
	drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u)

	df.Draw(screen, outcome, w/2, 92*u, screenkit.Style{Size: 48 * u, Tracking: 0.1, Top: topColor, Bottom: botColor, Upper: true, Align: 1, Shadow: 0.08})

	secs := int(view.Tick / 30)
	sub := fmt.Sprintf("Duration %02d:%02d", secs/60, secs%60)
	if g.battle != nil && g.battle.sess != nil && g.battle.sess.Mission != nil && g.battle.sess.Mission.CampaignMissionName != "" {
		sub = g.battle.sess.Mission.CampaignMissionName + "  ·  " + sub
	} else if g.setup.MapName != "" {
		sub = g.setup.MapName + "  ·  " + sub
	}
	bf.Draw(screen, sub, w/2, 122*u, screenkit.Style{Verbatim: true, Size: 13.5 * u, Top: nlKicker, Align: 1})

	// Statistics well sized tightly around the active player rows.
	rows := view.Scores
	maxTableH := h - 156*u - 104*u
	rowH := min(58*u, max(36*u, (maxTableH-84*u)/float64(max(1, len(rows)))))
	extraH := 0.0
	if view.Survival != nil {
		extraH = 28 * u
	}
	contentH := 76*u + float64(max(1, len(rows)))*rowH + extraH
	tableH := min(maxTableH, contentH)
	tableY := 156*u + max(0, (maxTableH-tableH)*0.28)
	tableW := w - 112*u
	panel := screenkit.Rect{X: 56 * u, Y: tableY, W: tableW, H: tableH}
	k.well(screen, panel, 1)

	pad := 24 * u
	ix := panel.X + pad
	iw := panel.W - 2*pad
	iy := panel.Y + 22*u

	nameW := iw * 0.18
	colGap := 10 * u
	colW := (iw - nameW - float64(len(resultBars))*colGap) / float64(len(resultBars))

	headStyle := screenkit.Style{Size: 10.5 * u, Tracking: 0.14, Top: nlKicker, Upper: true}
	df.Draw(screen, "Commander", ix+8*u, iy+14*u, headStyle)
	for c, hdr := range nlResultHeaders {
		cx := ix + nameW + colGap + float64(c)*(colW+colGap)
		df.Draw(screen, hdr, cx+colW/2, iy+14*u, fitStyle(df, hdr, screenkit.Style{Size: 10.5 * u, Tracking: 0.12, Top: nlKicker, Upper: true, Align: 1}, colW, 8*u))
	}
	iy += 28 * u

	for rIdx, row := range rows {
		ry := iy + float64(rIdx)*rowH
		rr := screenkit.Rect{X: ix, Y: ry, W: iw, H: rowH - 6*u}
		screenkit.Fill(screen, rr, color.RGBA{10, 15, 10, 200})
		screenkit.Outline(screen, rr, u, color.RGBA{48, 58, 46, 200})

		swatch := nlPlayerSwatchColor(g, int(row.Logo))
		sw := screenkit.Rect{X: rr.X + 8*u, Y: rr.Y + 7*u, W: 14 * u, H: rr.H - 14*u}
		screenkit.Fill(screen, sw, swatch)

		playerName := strings.TrimSpace(row.Name)
		if playerName == "" {
			playerName = fmt.Sprintf("Player %d", row.Player+1)
		}
		df.Draw(screen, playerName, sw.X+sw.W+10*u, rr.Y+rr.H/2+6*u, fitStyle(df, playerName, screenkit.Style{Verbatim: true, Size: 15 * u, Top: nlCream}, nameW-36*u, 9.5*u))

		for c := range resultBars {
			val := resultBarValue(row, c)
			maxVal := view.ColumnMaxima[c]
			cx := ix + nameW + colGap + float64(c)*(colW+colGap)
			cell := screenkit.Rect{X: cx, Y: rr.Y + 6*u, W: colW, H: rr.H - 12*u}
			screenkit.Fill(screen, cell, color.RGBA{6, 9, 6, 235})
			if maxVal > 0 && val > 0 {
				frac := clamp(float64(val)/float64(maxVal), 0, 1) * reveal
				barFill := alphaC(swatch, 0.55)
				if c == 6 {
					barFill = color.RGBA{62, 164, 76, 175}
				}
				screenkit.Fill(screen, screenkit.Rect{X: cell.X + u, Y: cell.Y + u, W: max(0, (cell.W-2*u)*frac), H: cell.H - 2*u}, barFill)
			}
			screenkit.Outline(screen, cell, u, color.RGBA{40, 48, 38, 220})
			shownVal := int(math.Round(float64(val) * reveal))
			ink := nlBody
			if c == 6 {
				ink = nlCream
			}
			bf.Draw(screen, strconv.Itoa(shownVal), cell.X+cell.W/2, cell.Y+cell.H/2+5*u, fitStyle(bf, strconv.Itoa(shownVal), screenkit.Style{Verbatim: true, Size: 13 * u, Top: ink, Align: 1, Shadow: 0.12}, cell.W-8*u, 8.5*u))
		}
	}

	if view.Survival != nil {
		line := fmt.Sprintf("Waves survived: %d  ·  Survival score: %d", view.Survival.Waves, view.Survival.Score)
		bf.Draw(screen, line, ix, panel.Y+panel.H-16*u, screenkit.Style{Verbatim: true, Size: 13 * u, Top: nlGreenText})
	}

	// Footer action buttons.
	by := h - 78*u
	bh := 46 * u
	contLabel, canCampaignContinue := f.campaignResultContinuation(g)
	canSkirmish := g.battle == nil || (!g.battle.onlineBattle() && (g.battle.sess == nil || g.battle.sess.Mission == nil))
	switch {
	case canCampaignContinue:
		cw, hw := 220*u, 170*u
		total := cw + 16*u + hw
		bx0 := w/2 - total/2
		k.button(screen, "res-continue", screenkit.Rect{X: bx0, Y: by, W: cw, H: bh}, contLabel, true, true, func() {
			f.leaveCampaignContinue(g)
		})
		k.button(screen, "res-home", screenkit.Rect{X: bx0 + cw + 16*u, Y: by, W: hw, H: bh}, "Main Menu", false, false, func() {
			f.leaveResults(g, ui.ResultActionMainMenu)
		})
		k.drawHintsBar(screen, [][2]string{{"Enter", contLabel}, {"Esc", "Main Menu"}})
	case canSkirmish:
		sw, hw := 220*u, 170*u
		total := sw + 16*u + hw
		bx0 := w/2 - total/2
		k.button(screen, "res-skirmish", screenkit.Rect{X: bx0, Y: by, W: sw, H: bh}, "Skirmish Setup", true, false, func() {
			f.leaveResults(g, ui.ResultActionSkirmish)
		})
		k.button(screen, "res-home", screenkit.Rect{X: bx0 + sw + 16*u, Y: by, W: hw, H: bh}, "Main Menu", false, false, func() {
			f.leaveResults(g, ui.ResultActionMainMenu)
		})
		k.drawHintsBar(screen, [][2]string{{"Enter", "Skirmish Setup"}, {"Esc", "Main Menu"}})
	default:
		hw := 200 * u
		k.button(screen, "res-home", screenkit.Rect{X: w/2 - hw/2, Y: by, W: hw, H: bh}, "Main Menu", true, false, func() {
			f.leaveResults(g, ui.ResultActionMainMenu)
		})
		k.drawHintsBar(screen, [][2]string{{"Enter", "Main Menu"}, {"Esc", "Main Menu"}})
	}
}
