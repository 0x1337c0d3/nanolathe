package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

type nlHomeAction struct {
	id       string
	label    string
	subtitle string
	gold     bool
	run      func()
}

func (f *nlFrontend) homeActions(g *gameShell) []nlHomeAction {
	var actions []nlHomeAction
	if g.hasCampaigns() {
		actions = append(actions, nlHomeAction{
			id:       "home-campaign",
			label:    "Campaign",
			subtitle: "Play story campaigns and individual missions",
			gold:     true,
			run: func() {
				g.playMenuCue("BigButton")
				g.openFrontendCampaign()
			},
		})
	}
	actions = append(actions,
		nlHomeAction{
			id:       "home-skirmish",
			label:    "Skirmish",
			subtitle: "Configure a battle against Modern or Classic AI",
			gold:     true,
			run: func() {
				g.playMenuCue("BigButton")
				g.openFrontendSkirmish()
			},
		},
		nlHomeAction{
			id:       "home-viewer",
			label:    "Unit Viewer",
			subtitle: "Inspect 3D models, animations, stats and unit restrictions",
			run: func() {
				if toolsScreenInst != nil {
					toolsScreenInst.show(g)
					toolsScreenInst.openViewer()
				}
			},
		},
		nlHomeAction{
			id:       "home-settings",
			label:    "Settings",
			subtitle: "Content, rules, mutators, graphics, effects and controls",
			run: func() {
				g.openNLScreen()
			},
		},
	)
	if g.classicFrontendAvailable() {
		actions = append(actions, nlHomeAction{
			id:       "home-classic",
			label:    "Classic Menu",
			subtitle: "Switch to the original 640×480 authored .GUI menus",
			run: func() {
				g.playMenuCue("BigButton")
				g.switchFrontendMode(frontendClassic)
			},
		})
	}
	actions = append(actions, nlHomeAction{
		id:       "home-quit",
		label:    "Quit",
		subtitle: "Exit to desktop",
		run: func() {
			g.playMenuCue("BigButton")
			if clPtr != nil {
				clPtr.RequestExit()
			}
		},
	})
	return actions
}

func (f *nlFrontend) updateHome(g *gameShell, in screenkit.Input) {
	actions := f.homeActions(g)
	if len(actions) == 0 {
		return
	}
	f.homeFocus = min(max(f.homeFocus, 0), len(actions)-1)
	pointerMoved := f.homePointerInit && (in.X != f.homePointerX || in.Y != f.homePointerY)
	f.homePointerX, f.homePointerY = in.X, in.Y
	f.homePointerInit = true
	switch {
	case in.KeyPressed(ebiten.KeyArrowUp):
		f.homeFocus = (f.homeFocus - 1 + len(actions)) % len(actions)
		g.playMenuCue("SmallButton")
	case in.KeyPressed(ebiten.KeyArrowDown):
		f.homeFocus = (f.homeFocus + 1) % len(actions)
		g.playMenuCue("SmallButton")
	case (in.KeyPressed(ebiten.KeyEnter) || in.KeyPressed(ebiten.KeyNumpadEnter)) && !ebiten.IsKeyPressed(ebiten.KeyAlt):
		actions[f.homeFocus].run()
	case pointerMoved:
		// Only active pointer motion moves Command Deck focus, so a stationary
		// cursor resting over a card never overrides Up/Down navigation.
		if hot := f.kit.hits.Hot(); hot != "" {
			for i, act := range actions {
				if act.id == hot {
					f.homeFocus = i
					break
				}
			}
		}
	}
}

func (f *nlFrontend) drawHome(screen *ebiten.Image, g *gameShell, dt float64) {
	k := f.kit
	u := k.u()
	f.drawLiveBackdrop(screen, g, dt, 0)

	// Header: wordmark, build revision, and interactive loadout summary.
	hx := 56 * u
	hx += drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u) + 14*u
	rev, revStyle := k.ui.fit(k.fonts.Body, buildRevisionLabel(), screenkit.Style{Size: 12 * u, Tracking: 0.04, Top: nlDim, Shadow: 0.1}, k.w()-hx-80*u, 10*u)
	k.fonts.Body.Draw(screen, rev, hx, 60*u, revStyle)
	f.drawLoadoutBar(screen, g)

	if f.preview != nil && f.preview.Loading() {
		sx, sy := k.w()-60*u, 52*u
		for i := 0; i < 3; i++ {
			k.lamp(screen, sx-float64(2-i)*14*u, sy, 4*u, nlGreen, int(k.clock*6)%3 == i)
		}
		k.fonts.Display.Draw(screen, "Staging", sx-44*u, sy+4*u, screenkit.Style{Size: 11 * u, Tracking: 0.2, Top: nlKicker, Upper: true, Align: 2})
	}

	// Primary command stack on the left.
	actions := f.homeActions(g)
	f.homeFocus = min(max(f.homeFocus, 0), len(actions)-1)
	df, bf := k.fonts.Display, k.fonts.Body

	x, y := 60*u, 168*u
	df.Draw(screen, "Command Deck", x, y, screenkit.Style{Size: 12 * u, Tracking: 0.3, Top: nlKicker, Upper: true, Shadow: 0.1})
	y += 22 * u

	cardW, cardH, gap := 470*u, 76*u, 12*u
	if len(actions) >= 6 {
		cardH, gap = 68*u, 10*u
	}
	for i, act := range actions {
		idx := i
		action := act
		r := screenkit.Rect{X: x, Y: y + float64(i)*(cardH+gap), W: cardW, H: cardH}
		hover := k.hits.HoverAmount(action.id)
		focused := i == f.homeFocus

		bgAlpha := uint8(212)
		screenkit.Fill(screen, r, color.RGBA{10, 15, 10, bgAlpha})
		if focused {
			screenkit.HGradient(screen, r, color.RGBA{44, 96, 46, 175}, color.RGBA{12, 18, 12, 30})
			if action.gold {
				screenkit.Glow(screen, screenkit.Rect{X: r.X - 24*u, Y: r.Y - 14*u, W: r.W + 48*u, H: r.H + 28*u}, color.RGBA{255, 210, 90, 52})
			}
		} else if hover > 0 {
			screenkit.Fill(screen, r, color.RGBA{50, 68, 48, uint8(90 * hover)})
		}
		border := color.RGBA{58, 62, 52, 255}
		if focused {
			border = color.RGBA{255, 227, 138, 255}
		} else {
			border = lerpRGBA(border, color.RGBA{175, 175, 150, 255}, hover)
		}
		screenkit.Outline(screen, r, max(1, 1.8*u), border)

		lampColor := nlGreen
		if action.gold {
			lampColor = nlAmber
		}
		k.lamp(screen, r.X+26*u, r.Y+cardH/2, 6.5*u, lampColor, focused)

		titleColor := color.RGBA{228, 220, 190, 255}
		if focused {
			titleColor = nlCream
		}
		df.Draw(screen, action.label, r.X+50*u, r.Y+35*u, screenkit.Style{Size: 22 * u, Tracking: 0.06, Top: titleColor, Upper: true, Shadow: 0.08})
		bf.Draw(screen, action.subtitle, r.X+50*u, r.Y+58*u, fitStyle(bf, action.subtitle, screenkit.Style{Size: 11.5 * u, Top: nlDim, Shadow: 0.1}, cardW-72*u, 8.5*u))
		k.chevron(screen, r.X+r.W-24*u, r.Y+cardH/2, 1, 0, 5*u, lerpRGBA(nlDim, nlCream, max(hover, boolFloat(focused))))

		k.hits.Add(screenkit.Region{ID: action.id, Rect: r, Click: func() {
			f.homeFocus = idx
			action.run()
		}})
	}

	if g.cs != nil && g.cs.modNotice != "" {
		ny := y + float64(len(actions))*(cardH+gap) + 16*u
		nr := screenkit.Rect{X: x, Y: ny, W: 620 * u, H: 54 * u}
		screenkit.Fill(screen, nr, color.RGBA{18, 14, 8, 220})
		screenkit.Outline(screen, nr, 1.2*u, color.RGBA{150, 118, 52, 220})
		k.lamp(screen, nr.X+20*u, nr.Y+nr.H/2, 5*u, nlAmber, true)
		bf.Draw(screen, g.cs.modNotice, nr.X+36*u, nr.Y+32*u, fitStyle(bf, g.cs.modNotice, screenkit.Style{Size: 12 * u, Top: nlAmber}, nr.W-52*u, 8.5*u))
	}

	k.drawHintsBar(screen, [][2]string{{"ud", "Select"}, {"Enter", "Open"}})
}

func boolFloat(v bool) float64 {
	if v {
		return 1
	}
	return 0
}
