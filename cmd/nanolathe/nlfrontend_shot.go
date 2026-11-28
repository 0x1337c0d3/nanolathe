package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/hajimehoshi/ebiten/v2"
	contentprofiles "github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/session"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

// runFrontendShot renders the native screenkit front-end views headlessly to
// PNGs (`--nl-shot DIR --nl-shot-only native-frontend`) for visual review.
func runFrontendShot(opts Options, cs *contentSet, w, h int) error {
	opts.Frontend, opts.FrontendSet = settings.FrontendNative, true
	shell, err := newGameShell(opts, cs)
	if err != nil {
		return err
	}
	p := settings.Defaults()
	p.Presentation.Frontend = settings.FrontendNative
	shell.applySettings(p)
	shell.syncFrontendMode()

	fe := newNLFrontend(func() *gameShell { return shell })
	fe.kit.canvasScale = 1
	mg := newMapgenScreen(func() *gameShell { return shell })
	previous := nlFrontendInst
	prevMG := mapgenScreenInst
	nlFrontendInst = fe
	mapgenScreenInst = mg
	defer func() {
		mg.release()
		fe.release()
		mapgenScreenInst = prevMG
		nlFrontendInst = previous
	}()
	shell.openFrontendHome()

	game := &nlFrontendShotGame{
		shell: shell,
		fe:    fe,
		out:   opts.NLShot,
		w:     w,
		h:     h,
	}
	ebiten.SetWindowVisible(false)
	ebiten.SetWindowSize(640, 360)
	if err := ebiten.RunGame(game); err != nil && !errors.Is(err, ebiten.Termination) {
		return fmt.Errorf("nanolathe: nl-shot: frontend capture loop: %w", err)
	}
	if game.err != nil {
		return game.err
	}
	fmt.Fprintf(os.Stderr, "nanolathe: nl-shot: wrote %d native-frontend captures to %s\n", game.written, opts.NLShot)
	return nil
}

type nlFrontendShotGame struct {
	shell   *gameShell
	fe      *nlFrontend
	out     string
	w, h    int
	target  *ebiten.Image
	step    int
	frames  int
	settled int
	written int
	err     error
	done    bool
}

func (g *nlFrontendShotGame) Update() error {
	if g.done || g.err != nil {
		return ebiten.Termination
	}
	return nil
}

func (g *nlFrontendShotGame) Layout(int, int) (int, int) { return 640, 360 }

func (g *nlFrontendShotGame) write(name string) error {
	pix := make([]byte, 4*g.w*g.h)
	g.target.ReadPixels(pix)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	img := &image.RGBA{Pix: pix, Stride: 4 * g.w, Rect: image.Rect(0, 0, g.w, g.h)}
	path := filepath.Join(g.out, name+".png")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	g.written++
	return nil
}

func (g *nlFrontendShotGame) Draw(screen *ebiten.Image) {
	if g.done || g.err != nil {
		return
	}
	if g.target == nil {
		g.target = ebiten.NewImage(g.w, g.h)
	}
	g.target.Clear()
	g.fe.Draw(g.target)
	screen.DrawImage(g.target, nil)
	g.frames++

	// Wait for the live battle backdrop to stage and play for ~2.5s on step 0
	// and step 7 when maps exist.
	if (g.step == 0 || g.step == 7) && len(g.shell.maps) > 0 && g.fe.preview != nil && g.frames < 1500 {
		p := g.fe.preview
		if p.Loading() || p.fadeLeft > 0 || p.cur == nil || p.cur.seconds() < 2.5 {
			return
		}
	}
	g.settled++
	if g.settled < 3 {
		return
	}
	g.settled = 0
	g.frames = 0

	switch g.step {
	case 0:
		if g.err = g.write("frontend-home"); g.err != nil {
			return
		}
		if g.shell.hasCampaigns() {
			g.shell.openFrontendCampaign()
			g.fe.preferMainStoryCampaign(g.shell)
			g.shell.campaignProgressSet = true
			g.shell.campaignProgress.Thumbs[0] = 'W'
			if g.shell.campaignIdx < len(g.shell.campaignOptions) && len(g.shell.campaignOptions[g.shell.campaignIdx].Missions) > 1 {
				g.shell.missionIdx = 1
			}
			g.step = 1
			return
		}
		g.step = 2
		fallthrough
	case 1:
		if g.shell.hasCampaigns() {
			if g.err = g.write("frontend-campaign"); g.err != nil {
				return
			}
			g.shell.openCampaignBriefing()
			g.step = 2
			return
		}
		fallthrough
	case 2:
		if g.shell.briefing != nil {
			if g.err = g.write("frontend-briefing"); g.err != nil {
				return
			}
		}
		g.shell.briefing = nil
		g.shell.campaignProgressSet = false
		g.shell.openFrontendSkirmish()
		g.shell.setup.NumPlayers = 4
		g.shell.retailControllers[0] = 1
		g.shell.retailControllers[1] = 2
		g.shell.retailControllers[2] = 2
		g.shell.retailControllers[3] = 2
		g.shell.setup.Players[1].Side = min(1, max(0, g.shell.skirmishSides-1))
		g.shell.setup.Players[2].Color = 3
		g.shell.setup.Players[3].Color = 6
		g.shell.setup.Players[0].Start = session.StartPoint{Set: true, X: 960, Z: 960}
		g.fe.skirmish.placeRow = 1
		g.step = 3
	case 3:
		if g.err = g.write("frontend-skirmish"); g.err != nil {
			return
		}
		g.fe.openMapBrowser(g.shell)
		g.step = 4
	case 4:
		if g.err = g.write("frontend-skirmish-maps"); g.err != nil {
			return
		}
		ls := newLoadingState(g.shell.setup.MapName)
		pcts := [retailLoadStages]int32{100, 100, 100, 74, 40, 0}
		for i, v := range pcts {
			ls.percent[i].Store(v)
		}
		g.shell.loading = ls
		g.shell.frontend.SetMode(modeLoading)
		g.fe.openLoading(g.shell)
		g.step = 5
	case 5:
		if g.err = g.write("frontend-loading"); g.err != nil {
			return
		}
		g.shell.loading = nil
		scores := []frame.ResultScore{
			{Player: 0, Name: "Commander", Logo: 0, Kills: 148, Losses: 32, EnergyProduced: 184200, MetalProduced: 14650, EnergyWasted: 4100, MetalWasted: 310, Score: 12940},
			{Player: 1, Name: "Modern AI 1", Logo: 1, Kills: 112, Losses: 96, EnergyProduced: 162800, MetalProduced: 13100, EnergyWasted: 9200, MetalWasted: 840, Score: 8420},
			{Player: 2, Name: "Modern AI 2", Logo: 3, Kills: 84, Losses: 110, EnergyProduced: 138400, MetalProduced: 11400, EnergyWasted: 6300, MetalWasted: 520, Score: 6180},
			{Player: 3, Name: "Classic AI", Logo: 6, Kills: 41, Losses: 147, EnergyProduced: 94100, MetalProduced: 8200, EnergyWasted: 14800, MetalWasted: 1190, Score: 2950},
		}
		rv := frame.ResultView{
			Ended:        true,
			Kind:         "victory",
			Tick:         30 * 1124,
			Scores:       scores,
			ColumnMaxima: [7]int{148, 147, 184200, 14650, 14800, 1190, 12940},
		}
		g.shell.frontend.SetMode(modeBattle)
		g.fe.openResults(g.shell, rv)
		g.fe.resultsT = 1
		g.step = 6
	case 6:
		if g.err = g.write("frontend-results"); g.err != nil {
			return
		}
		g.shell.cs.presentation.Frontend = contentprofiles.FrontendNative
		g.shell.cs.presentation.Title = "Iron Horizon"
		g.shell.openFrontendHome()
		g.step = 7
	case 7:
		if g.err = g.write("frontend-custom-title"); g.err != nil {
			return
		}
		g.done = true
	}
}
