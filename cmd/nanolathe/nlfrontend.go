package main

import (
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

// nlView is the active view inside the native screenkit front-end shell.
type nlView uint8

const (
	nlViewHome nlView = iota
	nlViewCampaign
	nlViewBriefing
	nlViewSkirmish
	nlViewLoading
	nlViewResults
)

// nlFrontendInst is the window's native front-end shell; nil in displayless runs.
var nlFrontendInst *nlFrontend

// nlFrontend implements ebitenapp.FullScreen and ebitenapp.FullScreenPointer
// for the native screenkit front-end shell (Home, Skirmish, Loading and
// Post-Battle Results).
type nlFrontend struct {
	host func() *gameShell
	kit  *nlKit

	view       nlView
	hidden     bool
	errMessage string
	lastInput  time.Time
	wheel      float64

	preview   *nlPreview
	previewCS *contentSet

	homeFocus       int
	homePointerInit bool
	homePointerX    float64
	homePointerY    float64
	campaign        nlCampaignState
	briefing        nlBriefingState
	skirmish        nlSkirmishState

	results     frame.ResultView
	resultsOpen bool
	resultsT    float64
}

type nlSkirmishState struct {
	mapBrowser   bool
	mapFilter    string
	filterFocus  bool
	mapScroll    nlScrollList
	playerScroll nlScrollList
	placeRow     int // >= 0 when placing a player's start on the map preview

	mapPic     *ebiten.Image
	mapPicName string
	mapPicW    int
	mapPicH    int
}

func newNLFrontend(host func() *gameShell) *nlFrontend {
	return &nlFrontend{
		host:     host,
		kit:      newNLKit(),
		skirmish: nlSkirmishState{placeRow: -1},
	}
}

func (f *nlFrontend) shell() *gameShell {
	if f == nil || f.host == nil {
		return nil
	}
	return f.host()
}

// Active implements ebitenapp.FullScreen.
func (f *nlFrontend) Active() bool {
	if f == nil || f.hidden {
		return false
	}
	g := f.shell()
	if g == nil || g.frontendKind() != frontendNative || g.intro != nil || g.startupMoviePending {
		return false
	}
	if g.frontend != nil && g.frontend.Mode == modeBattle {
		return f.resultsOpen
	}
	return true
}

// OwnsPointer implements ebitenapp.FullScreenPointer.
func (f *nlFrontend) OwnsPointer() bool {
	return f != nil && f.kit.ownsPointer(f.Active())
}

// adoptPreview accepts a live preview handed back by nlScreen when both are
// bound to the same mounted content set.
func (f *nlFrontend) adoptPreview(g *gameShell, p *nlPreview) bool {
	if f == nil || p == nil || g == nil || g.cs == nil || f.hidden || f.view == nlViewLoading || f.resultsOpen {
		return false
	}
	if f.preview != nil && f.preview != p {
		f.preview.Close()
	}
	f.preview = p
	f.previewCS = g.cs
	return true
}

// lendPreview transfers the running live preview to nlScreen so opening
// Settings from Native Home/Skirmish keeps the background battle playing
// seamlessly.
func (f *nlFrontend) lendPreview(g *gameShell) *nlPreview {
	if f == nil || f.preview == nil || g == nil || g.cs != f.previewCS {
		return nil
	}
	p := f.preview
	f.preview = nil
	f.previewCS = nil
	return p
}

func (f *nlFrontend) ensurePreview(g *gameShell) *nlPreview {
	if g == nil || g.cs == nil || len(g.maps) == 0 {
		return nil
	}
	if f.preview != nil && f.previewCS != g.cs {
		f.releasePreview(true)
	}
	if f.preview == nil {
		f.preview = newNLPreview(g.opts, g.cs)
		f.previewCS = g.cs
	}
	return f.preview
}

func (f *nlFrontend) releasePreview(wait bool) {
	if f == nil {
		return
	}
	if f.kit != nil && f.kit.art != nil {
		f.kit.art.pauseLoader()
	}
	p := f.preview
	if p == nil {
		return
	}
	if wait && p.loading {
		if res := <-p.results; res.inst != nil {
			res.inst.close()
		}
		p.loading = false
	}
	p.Close()
	f.preview = nil
	f.previewCS = nil
}

func (f *nlFrontend) clearMapPic() {
	if f != nil && f.skirmish.mapPic != nil {
		f.skirmish.mapPic.Deallocate()
		f.skirmish.mapPic = nil
		f.skirmish.mapPicName = ""
	}
}

func (f *nlFrontend) release() {
	if f == nil {
		return
	}
	f.releasePreview(true)
	f.clearMapPic()
	f.clearBriefingArt()
	f.kit.release()
}

func (f *nlFrontend) openHome(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.homePointerInit = false
	f.view = nlViewHome
	f.kit.bindPointer(g)
}

func (f *nlFrontend) openCampaign(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.homePointerInit = false
	f.errMessage = ""
	f.view = nlViewCampaign
	f.kit.bindPointer(g)
}

func (f *nlFrontend) openBriefing(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.homePointerInit = false
	f.errMessage = ""
	f.briefing.textScroll.top = 0
	f.clearBriefingArt()
	f.view = nlViewBriefing
	f.kit.bindPointer(g)
}

func (f *nlFrontend) openSkirmish(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.homePointerInit = false
	f.skirmish.mapBrowser = false
	f.skirmish.filterFocus = false
	f.skirmish.placeRow = -1
	f.view = nlViewSkirmish
	f.kit.bindPointer(g)
}

func (f *nlFrontend) openLoading(g *gameShell) {
	if f == nil {
		return
	}
	f.releasePreview(false)
	f.hidden = false
	f.resultsOpen = false
	f.homePointerInit = false
	f.errMessage = ""
	f.view = nlViewLoading
	f.kit.bindPointer(g)
}

func (f *nlFrontend) openResults(g *gameShell, view frame.ResultView) {
	if f == nil {
		return
	}
	f.releasePreview(false)
	f.hidden = false
	f.results = view
	f.resultsOpen = true
	f.homePointerInit = false
	f.resultsT = 0
	f.errMessage = ""
	f.view = nlViewResults
	f.kit.bindPointer(g)
}

func (f *nlFrontend) showError(msg string) {
	if f == nil {
		return
	}
	f.homePointerInit = false
	f.errMessage = msg
	if f.kit != nil {
		f.kit.errScroll = 0
		f.kit.errMaxScroll = 0
	}
}

func (f *nlFrontend) hideImmediate() {
	if f == nil {
		return
	}
	f.releasePreview(false)
	f.hidden = true
	f.resultsOpen = false
	f.homePointerInit = false
	f.errMessage = ""
}

// drawLiveBackdrop steps and draws the shared 30 Hz background battle behind
// Home and Skirmish, falling back to the gunmetal tiled plate while the first
// scene is still staging.
func (f *nlFrontend) drawLiveBackdrop(screen *ebiten.Image, g *gameShell, dt float64, dimAlpha uint8) {
	k := f.kit
	full := screenkit.Rect{W: k.w(), H: k.h()}
	p := f.ensurePreview(g)
	if p != nil {
		pw, ph := k.previewSize()
		key := nlSceneKey{
			preset:   "armor",
			gameplay: g.gameplay.Normalize(),
			mutators: k.ui.mutatorKey(g.opts.Mutators),
			w:        pw,
			h:        ph,
		}
		r := nlRender{
			classic:             g.presentation.Renderer == "classic",
			fps:                 g.presentation.FPS,
			effects:             presentationEffects(g.presentation),
			camera3D:            g.presentation.Camera3D != 0 && g.presentation.Renderer != "classic",
			glow:                g.display.Glow != 0,
			glowStrength:        g.display.GlowStrength,
			trailStrength:       g.presentation.TrailStrength,
			groundLightStrength: g.presentation.GroundLightStrength,
			blastRingStrength:   g.presentation.BlastRingStrength,
		}
		p.request(key)
		p.Frame(dt, r, nil)
	}
	if p == nil || p.frame == nil {
		k.drawTextureBackdrop(screen)
	} else {
		screenkit.Cover(screen, p.frame, full, 1)
		if p.fade != nil && p.fadeLeft > 0 {
			screenkit.Cover(screen, p.fade, full, p.fadeLeft)
		}
	}
	w, h := k.w(), k.h()
	black := func(a float64) color.RGBA { return color.RGBA{0, 0, 0, uint8(a * 255)} }
	screenkit.HGradient(screen, screenkit.Rect{X: 0, Y: 0, W: w * 0.42, H: h}, black(0.9), black(0.62))
	screenkit.HGradient(screen, screenkit.Rect{X: w * 0.42, Y: 0, W: w * 0.3, H: h}, black(0.62), black(0))
	screenkit.VGradient(screen, screenkit.Rect{X: 0, Y: h * 0.65, W: w, H: h * 0.35}, black(0), black(0.86))
	screenkit.VGradient(screen, screenkit.Rect{X: 0, Y: 0, W: w, H: h * 0.16}, black(0.75), black(0))
	if dimAlpha > 0 {
		screenkit.Fill(screen, full, color.RGBA{4, 7, 4, dimAlpha})
	}
}

// drawLoadoutBar draws the interactive one-line summary of Content, Rules,
// Renderer, Mutators and Unit Restrictions under the wordmark; clicking any
// item opens Settings focused on that card.
func (f *nlFrontend) drawLoadoutBar(screen *ebiten.Image, g *gameShell) {
	if g == nil {
		return
	}
	k := f.kit
	u := k.u()
	contentName := "Total Annihilation"
	if title := g.contentTitle(); title != "" {
		contentName = title
	} else if g.cs != nil && g.cs.mod != nil {
		contentName = g.cs.mod.Name + " " + g.cs.mod.Version
	}
	renderer := "Enhanced"
	if g.presentation.Renderer == "classic" {
		renderer = "Classic"
	}
	mutLabel := "No mutators"
	switch desc := g.opts.Mutators.Describe(); len(desc) {
	case 0:
	case 1:
		mutLabel = desc[0]
	default:
		mutLabel = k.ui.text(nlTextKey{kind: "fe-mut", i: len(desc)}, func() string { return desc[0] + " +" })
	}
	restLabel := "No restrictions"
	if r := nlLiveRestrictions(g); !r.IsZero() {
		removed, capped := 0, 0
		for _, e := range r.Entries() {
			if e.Count == 0 {
				removed++
			} else {
				capped++
			}
		}
		restLabel = restrictionTallyText(removed, capped)
	}
	parts := [...]struct{ text, page, card, id string }{
		{contentName, "game", "content", "fe-loadout-content"},
		{gameplayLabel(g.gameplay) + " rules", "game", "rules", "fe-loadout-rules"},
		{renderer, "graphics", "renderer", "fe-loadout-renderer"},
		{mutLabel, "mutators", "", "fe-loadout-mutators"},
		{restLabel, "mutators", "restrictions", "fe-loadout-restrictions"},
	}
	x, y := 60*u, 96*u
	bf := k.fonts.Body
	for i, part := range parts {
		if i > 0 {
			screenkit.Disc(screen, x+8*u, y-4*u, 2*u, alphaC(nlKicker, 0.8))
			x += 18 * u
		}
		id, pageKey, cardKey := part.id, part.page, part.card
		hover := k.hits.HoverAmount(id)
		st := screenkit.Style{Size: 11.5 * u, Top: lerpRGBA(color.RGBA{190, 182, 150, 255}, color.RGBA{255, 244, 210, 255}, hover), Shadow: 0.12}
		tw := bf.Draw(screen, part.text, x, y, st)
		if hover > 0 {
			screenkit.Fill(screen, screenkit.Rect{X: x, Y: y + 4*u, W: tw, H: 1 * u}, alphaC(nlGoldTop, hover))
		}
		k.hits.Add(screenkit.Region{ID: id, Rect: screenkit.Rect{X: x - 4*u, Y: y - 14*u, W: tw + 8*u, H: 20 * u}, Click: func() {
			f.openSettingsAt(g, pageKey, cardKey)
		}})
		x += tw + 8*u
	}
}

func (f *nlFrontend) openSettingsAt(g *gameShell, pageKey, cardKey string) {
	if g == nil || nlScreenInst == nil {
		return
	}
	if !g.openNLScreen() {
		return
	}
	if pageKey == "" {
		return
	}
	for pi, p := range nlScreenInst.pages() {
		if p.key != pageKey {
			continue
		}
		nlScreenInst.selectPage(pi)
		for ci, c := range p.cards {
			if c.key == cardKey {
				nlScreenInst.focusCard(ci)
			}
		}
	}
}

// Update implements ebitenapp.FullScreen.
func (f *nlFrontend) Update() {
	if !f.Active() {
		return
	}
	now := time.Now()
	dt := 1.0 / 60
	if !f.lastInput.IsZero() {
		dt = min(0.1, now.Sub(f.lastInput).Seconds())
	}
	f.lastInput = now
	f.updateInput(screenkit.ReadInput(), dt)
}

func (f *nlFrontend) updateInput(in screenkit.Input, dt float64) {
	if in.Pressed || !in.Down {
		f.skirmish.mapScroll.dragging = false
		f.skirmish.playerScroll.dragging = false
		f.campaign.campScroll.dragging = false
		f.campaign.msnScroll.dragging = false
		f.briefing.textScroll.dragging = false
	}
	f.kit.hits.Update(in, dt)
	if !f.kit.ready {
		return
	}
	if f.errMessage != "" {
		f.homePointerInit = false
		if in.KeyPressed(ebiten.KeyEscape) || (in.KeyPressed(ebiten.KeyEnter) && !ebiten.IsKeyPressed(ebiten.KeyAlt)) {
			f.errMessage = ""
			f.kit.errScroll = 0
			return
		}
		switch {
		case in.KeyPressed(ebiten.KeyArrowUp):
			f.kit.errScroll = max(0, f.kit.errScroll-1)
		case in.KeyPressed(ebiten.KeyArrowDown):
			f.kit.errScroll = min(f.kit.errMaxScroll, f.kit.errScroll+1)
		case in.KeyPressed(ebiten.KeyPageUp):
			f.kit.errScroll = max(0, f.kit.errScroll-5)
		case in.KeyPressed(ebiten.KeyPageDown):
			f.kit.errScroll = min(f.kit.errMaxScroll, f.kit.errScroll+5)
		}
		if in.WheelY != 0 {
			f.kit.errScroll = max(0, min(f.kit.errMaxScroll, f.kit.errScroll-int(in.WheelY)))
		}
		return
	}
	g := f.shell()
	if g == nil {
		return
	}
	if f.view != nlViewHome {
		f.homePointerInit = false
	}
	switch f.view {
	case nlViewHome:
		f.updateHome(g, in)
	case nlViewCampaign:
		f.updateCampaign(g, in)
	case nlViewBriefing:
		f.updateBriefing(g, in)
	case nlViewSkirmish:
		f.updateSkirmish(g, in)
	case nlViewLoading:
	case nlViewResults:
		f.updateResults(g, in)
	}
}

// Draw implements ebitenapp.FullScreen.
func (f *nlFrontend) Draw(screen *ebiten.Image) {
	f.kit.restorePointer(screen)
	now := time.Now()
	g := f.shell()
	if g == nil || !f.Active() || !f.kit.ensureReady(g) {
		return
	}
	f.kit.bindPointer(g)
	loading := f.view == nlViewLoading || (f.preview != nil && f.preview.Loading() && f.preview.frame == nil)
	defer f.kit.drawPointer(screen, now, f.Active(), loading, g.presentation)

	dt := f.kit.beginFrame(screen, now)
	defer f.kit.hits.End()

	switch f.view {
	case nlViewHome:
		f.drawHome(screen, g, dt)
	case nlViewCampaign:
		f.drawCampaign(screen, g, dt)
	case nlViewBriefing:
		f.drawBriefing(screen, g, dt)
	case nlViewSkirmish:
		f.drawSkirmish(screen, g, dt)
	case nlViewLoading:
		f.drawLoading(screen, g, dt)
	case nlViewResults:
		f.drawResults(screen, g, dt)
	}
	if f.errMessage != "" {
		f.kit.drawErrorModal(screen, "Cannot Start Battle", f.errMessage, func() { f.errMessage = "" })
	}
	f.kit.drawToast(screen)
}
