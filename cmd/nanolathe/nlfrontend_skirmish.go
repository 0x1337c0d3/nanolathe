package main

import (
	"fmt"
	"image/color"
	"strconv"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/session"
)

var nlFallbackTeamColors = [10]color.RGBA{
	{72, 128, 255, 255},  // 0 Blue
	{235, 64, 52, 255},   // 1 Red
	{245, 245, 245, 255}, // 2 White
	{58, 204, 92, 255},   // 3 Green
	{42, 64, 156, 255},   // 4 Navy
	{162, 88, 214, 255},  // 5 Purple
	{242, 208, 62, 255},  // 6 Yellow
	{52, 56, 62, 255},    // 7 Charcoal
	{242, 142, 44, 255},  // 8 Orange
	{92, 214, 214, 255},  // 9 Teal
}

func nlPlayerSwatchColor(g *gameShell, logo int) color.RGBA {
	if logo < 0 || logo >= len(nlFallbackTeamColors) {
		return color.RGBA{120, 120, 112, 255}
	}
	if g != nil && g.assets != nil && g.assets.pal != nil && logo < len(g.presentation.PlayerDotColors) {
		idx := g.presentation.PlayerDotColors[logo]
		if idx >= 0 && idx < len(g.assets.pal.Base) {
			c := g.assets.pal.Base[idx]
			if int(c[0])+int(c[1])+int(c[2]) > 24 {
				return color.RGBA{c[0], c[1], c[2], 255}
			}
		}
	}
	return nlFallbackTeamColors[logo]
}

func (f *nlFrontend) startSkirmish(g *gameShell) {
	if g == nil {
		return
	}
	if errMsg := g.retailSkirmishStartError(); errMsg != "" {
		g.playMenuCue("SmallButton")
		g.showFrontendError(errMsg)
		return
	}
	g.playMenuCue("BigButton")
	g.startBattleLoad(g.setup.MapName)
}

func (f *nlFrontend) stepNativePlayerCount(g *gameShell, delta int) {
	n := g.setup.NumPlayers
	if n < 2 {
		n = 2
	}
	g.setup.NumPlayers = cycleInt(n, 2, session.SkirmishMaxPlayers, delta)
	if g.selectedSlot >= g.setup.NumPlayers {
		g.selectedSlot = g.setup.NumPlayers - 1
	}
	g.applyRetailSkirmishOpenRowsFallback()
	g.fillShownRowResources()
	g.saveSettings()
	g.playMenuCue("SmallButton")
}

func (f *nlFrontend) updateSkirmish(g *gameShell, in screenkit.Input) {
	f.wheel += in.WheelY
	if f.skirmish.mapBrowser && f.skirmish.mapScroll.wheel(&f.wheel, in.X, in.Y) {
		// Map browser consumed wheel.
	} else if f.skirmish.playerScroll.wheel(&f.wheel, in.X, in.Y) {
		// Player table consumed wheel.
	} else {
		f.wheel = 0
	}

	enter := (in.KeyPressed(ebiten.KeyEnter) || in.KeyPressed(ebiten.KeyNumpadEnter)) && !ebiten.IsKeyPressed(ebiten.KeyAlt)
	if f.skirmish.mapBrowser {
		typed := ebiten.AppendInputChars(nil)
		changed := false
		for _, r := range typed {
			if r >= ' ' && utf8.RuneCountInString(f.skirmish.mapFilter) < 40 {
				f.skirmish.mapFilter += string(r)
				changed = true
			}
		}
		if changed {
			f.skirmish.mapScroll.top = 0
		}
		switch {
		case in.KeyPressed(ebiten.KeyBackspace) && f.skirmish.mapFilter != "":
			runes := []rune(f.skirmish.mapFilter)
			f.skirmish.mapFilter = string(runes[:len(runes)-1])
			f.skirmish.mapScroll.top = 0
		case in.KeyPressed(ebiten.KeyEscape):
			if f.skirmish.mapFilter != "" {
				f.skirmish.mapFilter = ""
				f.skirmish.mapScroll.top = 0
			} else {
				f.skirmish.mapBrowser = false
			}
			g.playMenuCue("SmallButton")
		case enter:
			f.skirmish.mapBrowser = false
			g.playMenuCue("SmallButton")
		}
		return
	}

	switch {
	case in.KeyPressed(ebiten.KeyEscape):
		g.playMenuCue("SmallButton")
		g.openFrontendHome()
	case enter:
		f.startSkirmish(g)
	}
}

func (f *nlFrontend) drawSkirmish(screen *ebiten.Image, g *gameShell, dt float64) {
	k := f.kit
	u := k.u()
	g.ensureRetailSkirmishControllers()
	f.drawLiveBackdrop(screen, g, dt, 145)

	// Top header bar.
	hx := 56 * u
	hx += drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u) + 18*u
	k.fonts.Display.Draw(screen, "Skirmish Setup", hx, 58*u, screenkit.Style{Size: 22 * u, Tracking: 0.1, Top: nlCream, Upper: true})

	startW, backW, setW, bh := 196*u, 120*u, 140*u, 44*u
	sx := k.w() - 56*u - startW
	bx := sx - 14*u - backW
	gx := bx - 14*u - setW
	k.button(screen, "sk-start", screenkit.Rect{X: sx, Y: 24 * u, W: startW, H: bh}, "Start Battle", true, true, func() { f.startSkirmish(g) })
	k.button(screen, "sk-back", screenkit.Rect{X: bx, Y: 24 * u, W: backW, H: bh}, "Back", false, false, func() {
		g.playMenuCue("SmallButton")
		g.openFrontendHome()
	})
	k.button(screen, "sk-settings", screenkit.Rect{X: gx, Y: 24 * u, W: setW, H: bh}, "Settings", false, false, func() {
		g.openNLScreen()
	})
	f.drawLoadoutBar(screen, g)

	// Two-column main body.
	topY := 118 * u
	bodyH := k.h() - topY - 46*u
	gap := 22 * u
	totalW := k.w() - 112*u
	leftW := totalW * 0.58
	rightW := totalW - leftW - gap
	leftRect := screenkit.Rect{X: 56 * u, Y: topY, W: leftW, H: bodyH}
	rightRect := screenkit.Rect{X: leftRect.X + leftW + gap, Y: topY, W: rightW, H: bodyH}

	f.drawSkirmishPlayersAndRules(screen, g, leftRect)
	f.drawSkirmishMapColumn(screen, g, rightRect)

	hints := [][2]string{{"Enter", "Start Battle"}, {"Esc", "Home"}}
	if f.skirmish.mapBrowser {
		hints = [][2]string{{"Enter", "Select Map"}, {"Esc", "Close List"}}
	}
	k.drawHintsBar(screen, hints)
}

func (f *nlFrontend) drawSkirmishPlayersAndRules(screen *ebiten.Image, g *gameShell, panel screenkit.Rect) {
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body
	k.well(screen, panel, 1)

	pad := 22 * u
	x := panel.X + pad
	w := panel.W - 2*pad
	y := panel.Y + 20*u

	// Players count bar + chosen-starts reset.
	df.Draw(screen, "Players", x, y+24*u, screenkit.Style{Size: 18 * u, Tracking: 0.08, Top: nlCream, Upper: true})
	shownRows := g.shownSkirmishRows()
	if shownRows < 2 {
		shownRows = 2
	}
	stepX := x + 130*u
	k.arrow(screen, "sk-pcount-dec", screenkit.Rect{X: stepX, Y: y, W: 36 * u, H: 34 * u}, true, true, func() { f.stepNativePlayerCount(g, -1) })
	countBox := screenkit.Rect{X: stepX + 42*u, Y: y, W: 64 * u, H: 34 * u}
	screenkit.Fill(screen, countBox, color.RGBA{8, 14, 8, 235})
	screenkit.Outline(screen, countBox, u, color.RGBA{80, 96, 76, 255})
	df.Draw(screen, strconv.Itoa(shownRows), countBox.X+countBox.W/2, countBox.Y+24*u, screenkit.Style{Verbatim: true, Size: 18 * u, Top: nlCream, Align: 1})
	k.arrow(screen, "sk-pcount-inc", screenkit.Rect{X: countBox.X + countBox.W + 6*u, Y: y, W: 36 * u, H: 34 * u}, false, true, func() { f.stepNativePlayerCount(g, 1) })

	chosenStarts := g.setupSeatRules().ChosenStarts()
	if chosenStarts && g.placeStartsCaption() != "Auto" {
		cw := 146 * u
		k.button(screen, "sk-clear-starts", screenkit.Rect{X: x + w - cw, Y: y, W: cw, H: 34 * u}, "Clear Starts", false, false, func() {
			g.clearChosenStarts()
			f.skirmish.placeRow = -1
			g.saveSettings()
			g.playMenuCue("SmallButton")
		})
	}
	y += 46 * u

	// Reserve space at the bottom of the panel for the 2x3 Match Rules grid.
	rulesH := 156 * u
	tableH := panel.Y + panel.H - rulesH - 22*u - y
	headH := 24 * u
	rowH := 42 * u
	maxVisible := max(2, int((tableH-headH)/rowH))
	visible := min(shownRows, maxVisible)
	listW := w
	if shownRows > visible {
		listW -= 50 * u
	}

	// Column geometry inside listW.
	colSwatch := 38 * u
	colStart := 0.0
	if chosenStarts {
		colStart = 78 * u
	}
	rem := listW - colSwatch - colStart - 30*u
	colCtrl := rem * 0.27
	colSide := rem * 0.25
	colTeam := rem * 0.16
	colMetal := rem * 0.16
	colEnergy := rem - colCtrl - colSide - colTeam - colMetal

	// Column headers.
	headStyle := screenkit.Style{Size: 10 * u, Tracking: 0.14, Top: nlKicker, Upper: true}
	cx := x + colSwatch + 6*u
	df.Draw(screen, "Controller", cx+4*u, y+15*u, headStyle)
	cx += colCtrl + 6*u
	df.Draw(screen, "Faction", cx+4*u, y+15*u, headStyle)
	cx += colSide + 6*u
	df.Draw(screen, "Team", cx+4*u, y+15*u, headStyle)
	cx += colTeam + 6*u
	df.Draw(screen, "Metal", cx+4*u, y+15*u, headStyle)
	cx += colMetal + 6*u
	df.Draw(screen, "Energy", cx+4*u, y+15*u, headStyle)
	if chosenStarts {
		cx += colEnergy + 6*u
		df.Draw(screen, "Start", cx+4*u, y+15*u, headStyle)
	}
	y += headH

	listRect := screenkit.Rect{X: x, Y: y, W: listW, H: float64(visible) * rowH}
	f.skirmish.playerScroll.layout(shownRows, visible, listRect)

	for vis := 0; vis < visible; vis++ {
		slot := f.skirmish.playerScroll.top + vis
		ry := y + float64(vis)*rowH
		rr := screenkit.Rect{X: x, Y: ry, W: listW, H: rowH - 4*u}
		ctrl := g.retailControllers[slot]
		live := ctrl != 0
		p := &g.setup.Players[slot]

		rowBG := color.RGBA{10, 15, 10, 195}
		if !live {
			rowBG = color.RGBA{8, 10, 8, 125}
		}
		screenkit.Fill(screen, rr, rowBG)
		if chosenStarts && f.skirmish.placeRow == slot && live {
			screenkit.Outline(screen, rr, 1.5*u, nlAmber)
		} else {
			screenkit.Outline(screen, rr, u, color.RGBA{46, 54, 44, 200})
		}

		// Color swatch button.
		swRect := screenkit.Rect{X: x + 4*u, Y: ry + 4*u, W: colSwatch - 6*u, H: rr.H - 8*u}
		swatch := nlPlayerSwatchColor(g, p.Color)
		if !live {
			swatch = alphaC(swatch, 0.3)
		}
		screenkit.Fill(screen, swRect, swatch)
		screenkit.Outline(screen, swRect, u, color.RGBA{12, 14, 12, 240})
		numInk := color.RGBA{255, 255, 255, 240}
		if int(swatch.R)+int(swatch.G)+int(swatch.B) > 480 {
			numInk = color.RGBA{16, 18, 16, 240}
		}
		bf.Draw(screen, strconv.Itoa(slot+1), swRect.X+swRect.W/2, swRect.Y+swRect.H/2+4.5*u, screenkit.Style{Verbatim: true, Size: 11.5 * u, Top: numInk, Align: 1})
		if live {
			rowIdx := slot
			k.hits.Add(screenkit.Region{
				ID:   fmt.Sprintf("sk-color-%d", rowIdx),
				Rect: swRect,
				Click: func() {
					g.setup.Players[rowIdx].Color = g.nextRetailPlayerColor(rowIdx, 1)
					g.saveSettings()
					g.playMenuCue("SmallButton")
				},
				Right: func() {
					g.setup.Players[rowIdx].Color = g.nextRetailPlayerColor(rowIdx, -1)
					g.saveSettings()
					g.playMenuCue("SmallButton")
				},
			})
		}

		// Cell helper.
		cellX := x + colSwatch + 6*u
		drawCell := func(id string, cw float64, text string, selected, enabled bool, click, right func()) {
			cr := screenkit.Rect{X: cellX, Y: ry + 3*u, W: cw, H: rr.H - 6*u}
			k.buttonPlate(screen, id, cr, selected, !enabled)
			ink := color.RGBA{236, 228, 198, 255}
			if selected {
				ink = nlCream
			}
			if !enabled {
				ink = nlDim
			}
			st := fitStyle(df, text, screenkit.Style{Verbatim: true, Size: 11.5 * u, Tracking: 0.04, Top: ink, Align: 1}, cw-10*u, 8*u)
			k.buttonCaption(screen, text, cr.X+cr.W/2, cr.Y+cr.H/2+st.Size/2, st)
			if enabled {
				k.hits.Add(screenkit.Region{ID: id, Rect: cr, Click: click, Right: right})
			}
			cellX += cw + 6*u
		}

		ctrlLabel := "Open"
		switch ctrl {
		case 1:
			ctrlLabel = "Player"
		case 2:
			if p.AI == ai.ControllerClassic {
				ctrlLabel = "Classic AI"
			} else {
				ctrlLabel = "Modern AI"
			}
		}
		rowIdx := slot
		drawCell(fmt.Sprintf("sk-ctrl-%d", rowIdx), colCtrl, ctrlLabel, ctrl == 1, true, func() {
			g.cycleRetailController(rowIdx)
			if g.retailControllers[rowIdx] == 0 && f.skirmish.placeRow == rowIdx {
				f.skirmish.placeRow = -1
			}
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}, nil)

		sideCount := max(1, g.skirmishSideCount())
		sideText := "-"
		if live {
			sideText = g.sideLabel(p.Side)
		}
		drawCell(fmt.Sprintf("sk-side-%d", rowIdx), colSide, sideText, false, live, func() {
			g.setup.Players[rowIdx].Side = cycleInt(g.setup.Players[rowIdx].Side, 0, sideCount-1, 1)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}, func() {
			g.setup.Players[rowIdx].Side = cycleInt(g.setup.Players[rowIdx].Side, 0, sideCount-1, -1)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		})

		teamText := "-"
		if live {
			if p.AllyGroup >= 0 && p.AllyGroup < 5 {
				teamText = fmt.Sprintf("Team %d", p.AllyGroup+1)
			} else {
				teamText = "FFA"
			}
		}
		drawCell(fmt.Sprintf("sk-team-%d", rowIdx), colTeam, teamText, false, live, func() {
			g.setup.Players[rowIdx].AllyGroup = cycleInt(g.setup.Players[rowIdx].AllyGroup, 0, 5, 1)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}, func() {
			g.setup.Players[rowIdx].AllyGroup = cycleInt(g.setup.Players[rowIdx].AllyGroup, 0, 5, -1)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		})

		metalVal := p.Metal
		if metalVal <= 0 {
			metalVal = 1000
		}
		metalText := "-"
		if live {
			metalText = strconv.Itoa(metalVal)
		}
		drawCell(fmt.Sprintf("sk-metal-%d", rowIdx), colMetal, metalText, false, live, func() {
			g.setup.Players[rowIdx].Metal = increaseResource(metalVal)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}, func() {
			g.setup.Players[rowIdx].Metal = decreaseResource(metalVal)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		})

		energyVal := p.Energy
		if energyVal <= 0 {
			energyVal = 1000
		}
		energyText := "-"
		if live {
			energyText = strconv.Itoa(energyVal)
		}
		drawCell(fmt.Sprintf("sk-energy-%d", rowIdx), colEnergy, energyText, false, live, func() {
			g.setup.Players[rowIdx].Energy = increaseResource(energyVal)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}, func() {
			g.setup.Players[rowIdx].Energy = decreaseResource(energyVal)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		})

		if chosenStarts {
			startText := "-"
			if live {
				if p.Start.Set {
					startText = "Placed"
				} else if f.skirmish.placeRow == rowIdx {
					startText = "Click Map"
				} else {
					startText = "Auto"
				}
			}
			drawCell(fmt.Sprintf("sk-start-%d", rowIdx), colStart, startText, live && (p.Start.Set || f.skirmish.placeRow == rowIdx), live, func() {
				if f.skirmish.placeRow == rowIdx {
					f.skirmish.placeRow = -1
				} else {
					f.skirmish.placeRow = rowIdx
				}
				g.playMenuCue("SmallButton")
			}, func() {
				g.setup.Players[rowIdx].Start = session.StartPoint{}
				g.saveSettings()
				g.playMenuCue("SmallButton")
			})
		}
	}
	k.drawScrollbar(screen, "sk-players", &f.skirmish.playerScroll, listRect)

	// Match rules 3x2 grid at the bottom of the left panel.
	ry0 := panel.Y + panel.H - rulesH
	screenkit.Fill(screen, screenkit.Rect{X: x, Y: ry0 - 10*u, W: w, H: u}, color.RGBA{60, 68, 56, 180})
	cols := 3
	cellGap := 12 * u
	cellW := (w - float64(cols-1)*cellGap) / float64(cols)
	cellH := 36 * u

	rulePlate := func(id string, col, row int, label, value string, enabled bool, click, right func()) {
		rx := x + float64(col)*(cellW+cellGap)
		ry := ry0 + 18*u + float64(row)*66*u
		df.Draw(screen, label, rx+2*u, ry-7*u, fitStyle(df, label, screenkit.Style{Size: 10 * u, Tracking: 0.16, Top: nlKicker, Upper: true}, cellW, 8*u))
		cr := screenkit.Rect{X: rx, Y: ry, W: cellW, H: cellH}
		k.buttonPlate(screen, id, cr, false, !enabled)
		ink := nlCream
		if !enabled {
			ink = nlDim
		}
		st := fitStyle(df, value, screenkit.Style{Size: 12.5 * u, Tracking: 0.06, Top: ink, Upper: true, Align: 1}, cellW-14*u, 9*u)
		k.buttonCaption(screen, value, cr.X+cr.W/2, cr.Y+cr.H/2+st.Size/2, st)
		if enabled {
			k.hits.Add(screenkit.Region{ID: id, Rect: cr, Click: click, Right: right})
		}
	}

	diffNames := [...]string{"Easy", "Medium", "Hard"}
	diffVal := diffNames[min(max(g.setup.Difficulty, 0), 2)]
	stepDiff := func(d int) func() {
		return func() {
			g.setup.Difficulty = cycleInt(g.setup.Difficulty, 0, 2, d)
			g.missionDifficultyValue = g.setup.Difficulty
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}
	}
	rulePlate("sk-rule-diff", 0, 0, "AI Difficulty", diffVal, true, stepDiff(1), stepDiff(-1))

	cmdVal := "Continues"
	if g.setup.CommanderDeath != 0 {
		cmdVal = "Ends Game"
	}
	flipCmd := func() {
		g.setup.CommanderDeath ^= 1
		g.saveSettings()
		g.playMenuCue("SmallButton")
	}
	rulePlate("sk-rule-cmd", 1, 0, "Commander Death", cmdVal, true, flipCmd, flipCmd)

	locVal := "Random"
	if g.setup.Location != 0 {
		locVal = "Fixed"
	}
	flipLoc := func() {
		g.setup.Location ^= 1
		g.saveSettings()
		g.playMenuCue("SmallButton")
	}
	rulePlate("sk-rule-loc", 2, 0, "Start Locations", locVal, true, flipLoc, flipLoc)

	losVal := "True LOS"
	if g.setup.LineOfSight == 0 {
		losVal = "Permanent"
	} else if g.setup.LOSType == 0 {
		losVal = "Circular"
	}
	stepLOS := func(d int) func() {
		return func() {
			g.cycleLineOfSight(d)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		}
	}
	rulePlate("sk-rule-los", 0, 1, "Line of Sight", losVal, true, stepLOS(1), stepLOS(-1))

	mapVal := "Unexplored"
	if g.setup.Mapping == 0 {
		mapVal = "Explored"
	}
	flipMap := func() {
		g.setup.Mapping ^= 1
		g.saveSettings()
		g.playMenuCue("SmallButton")
	}
	rulePlate("sk-rule-map", 1, 1, "Terrain Map", mapVal, true, flipMap, flipMap)

	alliedOffered := g.setupSeatRules().AlliedSightChoice()
	alliedVal := "Separate"
	if alliedOffered && g.setup.AlliedSight {
		alliedVal = "Shared"
	}
	flipAllied := func() {
		g.setup.AlliedSight = !g.setup.AlliedSight
		g.saveSettings()
		g.playMenuCue("SmallButton")
	}
	rulePlate("sk-rule-allied", 2, 1, "Allied Sight", alliedVal, alliedOffered, flipAllied, flipAllied)
}
