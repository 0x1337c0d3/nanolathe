package main

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

type nlCampaignState struct {
	initialized bool
	campScroll  nlScrollList
	msnScroll   nlScrollList
}

var nlCampaignDifficulties = [3]string{"Easy", "Medium", "Hard"}

func nlDifficultyLabel(d int) string {
	if d < 0 || d >= len(nlCampaignDifficulties) {
		return nlCampaignDifficulties[1]
	}
	return nlCampaignDifficulties[d]
}

func (f *nlFrontend) selectNativeCampaignSide(g *gameShell, side int) {
	if g == nil || g.missionSide == side {
		return
	}
	g.missionSide = side
	g.campaignIdx = 0
	g.missionIdx = 0
	g.campaignProgressSet = false
	g.syncNativeCampaignSelection()
	f.preferMainStoryCampaign(g)
	f.campaign.campScroll.top = 0
	f.campaign.msnScroll.top = 0
	g.playMenuCue("SmallButton")
}

func (f *nlFrontend) preferMainStoryCampaign(g *gameShell) {
	if g == nil || len(g.campaignOptions) <= 1 {
		return
	}
	want := g.sideLabel(g.missionSide) + " Campaign"
	for i, c := range g.campaignOptions {
		if equalFoldTrim(c.Name, want) {
			g.campaignIdx = i
			return
		}
	}
}

func equalFoldTrim(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func hasLeadingMissionNumber(name string) bool {
	i := 0
	for i < len(name) && name[i] >= '0' && name[i] <= '9' {
		i++
	}
	return i > 0 && i < len(name) && (name[i] == ':' || name[i] == '.')
}

func (f *nlFrontend) selectNativeCampaign(g *gameShell, idx int) {
	if g == nil || idx < 0 || idx >= len(g.campaignOptions) {
		return
	}
	if g.campaignIdx != idx {
		g.campaignIdx = idx
		g.missionIdx = 0
		g.campaignProgressSet = false
		f.campaign.msnScroll.top = 0
	}
	g.playMenuCue("SmallButton")
}

func (f *nlFrontend) startSelectedMissionBriefing(g *gameShell) {
	if g == nil {
		return
	}
	g.syncNativeCampaignSelection()
	if len(g.campaignOptions) == 0 || len(g.campaignOptions[g.campaignIdx].Missions) == 0 {
		g.playMenuCue("SmallButton")
		g.showFrontendError("no mission selected")
		return
	}
	g.playMenuCue("BigButton")
	g.openCampaignBriefing()
}

func (f *nlFrontend) updateCampaign(g *gameShell, in screenkit.Input) {
	g.syncNativeCampaignSelection()
	f.wheel += in.WheelY
	if f.campaign.msnScroll.wheel(&f.wheel, in.X, in.Y) {
		// Mission list consumed wheel.
	} else if f.campaign.campScroll.wheel(&f.wheel, in.X, in.Y) {
		// Campaign list consumed wheel.
	} else {
		f.wheel = 0
	}

	enter := (in.KeyPressed(ebiten.KeyEnter) || in.KeyPressed(ebiten.KeyNumpadEnter)) && !ebiten.IsKeyPressed(ebiten.KeyAlt)
	var msnCount int
	if g.campaignIdx >= 0 && g.campaignIdx < len(g.campaignOptions) {
		msnCount = len(g.campaignOptions[g.campaignIdx].Missions)
	}
	switch {
	case in.KeyPressed(ebiten.KeyEscape):
		g.playMenuCue("Previous")
		g.openFrontendHome()
	case in.KeyPressed(ebiten.KeyArrowUp) && msnCount > 0:
		g.missionIdx = max(0, g.missionIdx-1)
		if g.missionIdx < f.campaign.msnScroll.top {
			f.campaign.msnScroll.scroll(g.missionIdx)
		}
		g.playMenuCue("SmallButton")
	case in.KeyPressed(ebiten.KeyArrowDown) && msnCount > 0:
		g.missionIdx = min(msnCount-1, g.missionIdx+1)
		if f.campaign.msnScroll.shown > 0 && g.missionIdx >= f.campaign.msnScroll.top+f.campaign.msnScroll.shown {
			f.campaign.msnScroll.scroll(g.missionIdx - f.campaign.msnScroll.shown + 1)
		}
		g.playMenuCue("SmallButton")
	case enter:
		f.startSelectedMissionBriefing(g)
	}
}

func (f *nlFrontend) drawCampaign(screen *ebiten.Image, g *gameShell, dt float64) {
	g.syncNativeCampaignSelection()
	if !f.campaign.initialized {
		f.campaign.initialized = true
		if !g.campaignProgressSet && g.campaignIdx == 0 && g.missionIdx == 0 {
			f.preferMainStoryCampaign(g)
		}
	}
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body
	f.drawLiveBackdrop(screen, g, dt, 135)

	w, h := k.w(), k.h()
	var missionsCount int
	if g.campaignIdx >= 0 && g.campaignIdx < len(g.campaignOptions) {
		missionsCount = len(g.campaignOptions[g.campaignIdx].Missions)
	}

	// Top header bar (matching Skirmish Setup).
	hx := 56 * u
	hx += drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u) + 18*u
	df.Draw(screen, "Campaign", hx, 58*u, screenkit.Style{Size: 22 * u, Tracking: 0.1, Top: nlCream, Upper: true, Shadow: 0.08})

	startW, backW, setW, bh := 224*u, 120*u, 140*u, 44*u
	sxBtn := w - 56*u - startW
	bxBtn := sxBtn - 14*u - backW
	gxBtn := bxBtn - 14*u - setW
	var startClick func()
	if missionsCount > 0 {
		startClick = func() { f.startSelectedMissionBriefing(g) }
	}
	k.button(screen, "camp-briefing", screenkit.Rect{X: sxBtn, Y: 24 * u, W: startW, H: bh}, "Mission Briefing", true, missionsCount > 0, startClick)
	k.button(screen, "camp-back", screenkit.Rect{X: bxBtn, Y: 24 * u, W: backW, H: bh}, "Back", false, false, func() {
		g.playMenuCue("Previous")
		g.openFrontendHome()
	})
	k.button(screen, "camp-settings", screenkit.Rect{X: gxBtn, Y: 24 * u, W: setW, H: bh}, "Settings", false, false, func() {
		g.openNLScreen()
	})
	f.drawLoadoutBar(screen, g)

	topY := 120 * u
	bottomPad := 46 * u

	// Top bar: Faction tabs on left, Difficulty selector on right.
	sideCount := max(2, len(g.sides))
	sx := 56 * u
	df.Draw(screen, "Faction", sx, topY+25*u, screenkit.Style{Size: 11 * u, Tracking: 0.22, Top: nlKicker, Upper: true})
	sx += 88 * u
	for s := 0; s < sideCount; s++ {
		side := s
		opts := g.nativeCampaignOptions(side)
		if len(opts) == 0 && side >= 2 {
			continue
		}
		active := g.missionSide == side
		tabW := max(132*u, df.Measure(g.sideLabel(side), screenkit.Style{Size: 13.5 * u, Tracking: 0.06, Upper: true})+42*u)
		tr := screenkit.Rect{X: sx, Y: topY, W: tabW, H: 38 * u}
		var click func()
		if len(opts) > 0 {
			click = func() { f.selectNativeCampaignSide(g, side) }
		}
		k.button(screen, fmt.Sprintf("camp-side-%d", side), tr, g.sideLabel(side), active, false, click)
		sx += tabW + 10*u
	}

	// Difficulty selector on right.
	diff := min(max(g.missionDifficulty(), 0), 2)
	dx := w - 56*u - 3*104*u - 2*8*u
	df.Draw(screen, "Difficulty", dx-16*u, topY+25*u, screenkit.Style{Size: 11 * u, Tracking: 0.22, Top: nlKicker, Upper: true, Align: 2})
	for d := 0; d < 3; d++ {
		tier := d
		dr := screenkit.Rect{X: dx + float64(d)*112*u, Y: topY, W: 104 * u, H: 38 * u}
		k.button(screen, fmt.Sprintf("camp-diff-%d", d), dr, nlCampaignDifficulties[d], diff == tier, false, func() {
			g.missionDifficultyValue = tier
			g.playMenuCue("SmallButton")
		})
	}

	// Main two-column wells: Campaigns (left) and Missions (right).
	bodyY := topY + 50*u
	bodyH := h - bodyY - bottomPad
	leftW := (w - 112*u - 20*u) * 0.37
	rightW := w - 112*u - 20*u - leftW

	campRect := screenkit.Rect{X: 56 * u, Y: bodyY, W: leftW, H: bodyH}
	msnRect := screenkit.Rect{X: campRect.X + leftW + 20*u, Y: bodyY, W: rightW, H: bodyH}
	k.well(screen, campRect, 1)
	k.well(screen, msnRect, 1)

	// Left well: Campaign list.
	pad := 22 * u
	cx, cy := campRect.X+pad, campRect.Y+20*u
	cw := campRect.W - 2*pad
	df.Draw(screen, "Select Campaign", cx, cy+16*u, screenkit.Style{Size: 15 * u, Tracking: 0.1, Top: nlCream, Upper: true})
	cy += 30 * u

	campRowH := 62 * u
	campListH := campRect.Y + campRect.H - cy - 18*u
	campShown := max(1, int(campListH/campRowH))
	needCampScroll := len(g.campaignOptions) > campShown
	campRowW := cw
	if needCampScroll {
		campRowW -= 50 * u
	}
	campListRect := screenkit.Rect{X: cx, Y: cy, W: campRowW, H: float64(campShown) * campRowH}
	f.campaign.campScroll.layout(len(g.campaignOptions), campShown, campListRect)

	for slot := 0; slot < campShown; slot++ {
		idx := f.campaign.campScroll.top + slot
		if idx >= len(g.campaignOptions) {
			break
		}
		campIdx := idx
		camp := g.campaignOptions[idx]
		rr := screenkit.Rect{X: cx, Y: cy + float64(slot)*campRowH, W: campRowW, H: campRowH - 8*u}
		sel := idx == g.campaignIdx
		id := fmt.Sprintf("camp-row-%d", idx)
		hover := k.hits.HoverAmount(id)

		bg := color.RGBA{10, 15, 10, 200}
		if sel {
			bg = color.RGBA{26, 56, 28, 225}
		} else if hover > 0 {
			bg = lerpRGBA(bg, color.RGBA{24, 38, 24, 220}, hover)
		}
		screenkit.Fill(screen, rr, bg)
		border := color.RGBA{50, 60, 48, 220}
		if sel {
			border = nlGoldTop
		}
		screenkit.Outline(screen, rr, max(1, 1.4*u), border)
		k.lamp(screen, rr.X+18*u, rr.Y+rr.H/2, 5*u, nlAmber, sel)

		df.Draw(screen, camp.Name, rr.X+34*u, rr.Y+24*u, fitStyle(df, camp.Name, screenkit.Style{Verbatim: true, Size: 15.5 * u, Top: nlCream}, rr.W-46*u, 10*u))
		sub := fmt.Sprintf("%d missions", len(camp.Missions))
		if len(camp.Missions) == 1 {
			sub = "1 mission"
		}
		bf.Draw(screen, sub, rr.X+34*u, rr.Y+44*u, screenkit.Style{Verbatim: true, Size: 11.5 * u, Top: nlDim})

		k.hits.Add(screenkit.Region{ID: id, Rect: rr, Click: func() {
			f.selectNativeCampaign(g, campIdx)
		}})
	}
	k.drawScrollbar(screen, "camp-list", &f.campaign.campScroll, campListRect)

	// Right well: Mission list for selected campaign.
	mx, my := msnRect.X+pad, msnRect.Y+20*u
	mw := msnRect.W - 2*pad
	campTitle := "Missions"
	if g.campaignIdx >= 0 && g.campaignIdx < len(g.campaignOptions) {
		campTitle = g.campaignOptions[g.campaignIdx].Name
	}
	df.Draw(screen, campTitle, mx, my+16*u, fitStyle(df, campTitle, screenkit.Style{Verbatim: true, Size: 16 * u, Tracking: 0.06, Top: nlCream}, mw*0.72, 11*u))
	if missionsCount > 0 {
		countText := fmt.Sprintf("Mission %d of %d", g.missionIdx+1, missionsCount)
		bf.Draw(screen, countText, mx+mw, my+16*u, screenkit.Style{Verbatim: true, Size: 12 * u, Top: nlKicker, Align: 2})
	}
	my += 30 * u

	msnRowH := 48 * u
	msnListH := msnRect.Y + msnRect.H - my - 18*u
	msnShown := max(1, int(msnListH/msnRowH))
	needMsnScroll := missionsCount > msnShown
	msnRowW := mw
	if needMsnScroll {
		msnRowW -= 50 * u
	}
	msnListRect := screenkit.Rect{X: mx, Y: my, W: msnRowW, H: float64(msnShown) * msnRowH}
	f.campaign.msnScroll.layout(missionsCount, msnShown, msnListRect)

	if missionsCount == 0 {
		bf.Draw(screen, "No missions available for this faction.", mx, my+32*u, screenkit.Style{Size: 13.5 * u, Top: nlDim})
	} else {
		missions := g.campaignOptions[g.campaignIdx].Missions
		for slot := 0; slot < msnShown; slot++ {
			idx := f.campaign.msnScroll.top + slot
			if idx >= len(missions) {
				break
			}
			mIdx := idx
			stub := missions[idx]
			rr := screenkit.Rect{X: mx, Y: my + float64(slot)*msnRowH, W: msnRowW, H: msnRowH - 6*u}
			sel := idx == g.missionIdx
			id := fmt.Sprintf("msn-row-%d", idx)
			hover := k.hits.HoverAmount(id)

			bg := color.RGBA{10, 15, 10, 195}
			if sel {
				bg = color.RGBA{26, 56, 28, 225}
			} else if hover > 0 {
				bg = lerpRGBA(bg, color.RGBA{24, 38, 24, 220}, hover)
			}
			screenkit.Fill(screen, rr, bg)
			border := color.RGBA{48, 58, 46, 210}
			if sel {
				border = nlGoldTop
			}
			screenkit.Outline(screen, rr, max(1, 1.3*u), border)

			if hasLeadingMissionNumber(stub.Name) {
				df.Draw(screen, stub.Name, rr.X+18*u, rr.Y+rr.H/2+6*u, fitStyle(df, stub.Name, screenkit.Style{Verbatim: true, Size: 15 * u, Top: nlCream}, rr.W-120*u, 10*u))
			} else {
				numText := fmt.Sprintf("%02d", idx+1)
				df.Draw(screen, numText, rr.X+16*u, rr.Y+rr.H/2+6*u, screenkit.Style{Verbatim: true, Size: 14 * u, Top: nlKicker})
				df.Draw(screen, stub.Name, rr.X+52*u, rr.Y+rr.H/2+6*u, fitStyle(df, stub.Name, screenkit.Style{Verbatim: true, Size: 15 * u, Top: nlCream}, rr.W-150*u, 10*u))
			}

			if g.campaignProgressSet && stub.Index >= 0 && stub.Index < len(g.campaignProgress.Thumbs) && g.campaignProgress.Thumbs[stub.Index] == 'W' {
				df.Draw(screen, "Completed", rr.X+rr.W-16*u, rr.Y+rr.H/2+5*u, screenkit.Style{Size: 10.5 * u, Tracking: 0.14, Top: nlGreenText, Upper: true, Align: 2})
			}

			k.hits.Add(screenkit.Region{ID: id, Rect: rr, Click: func() {
				if g.missionIdx == mIdx {
					f.startSelectedMissionBriefing(g)
					return
				}
				g.missionIdx = mIdx
				g.playMenuCue("SmallButton")
			}})
		}
		k.drawScrollbar(screen, "msn-list", &f.campaign.msnScroll, msnListRect)
	}

	k.drawHintsBar(screen, [][2]string{{"ud", "Mission"}, {"Enter", "Mission Briefing"}, {"Esc", "Home"}})
}
