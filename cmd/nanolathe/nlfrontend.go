package main

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
)

// nlView is the active view inside the native screenkit front-end shell.
type nlView uint8

const (
	nlViewHome nlView = iota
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

	view       nlView
	hidden     bool
	errMessage string

	results     frame.ResultView
	resultsOpen bool
}

func newNLFrontend(host func() *gameShell) *nlFrontend {
	return &nlFrontend{host: host}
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
	return false
}

// Update implements ebitenapp.FullScreen.
func (f *nlFrontend) Update() {}

// Draw implements ebitenapp.FullScreen.
func (f *nlFrontend) Draw(screen *ebiten.Image) {}

func (f *nlFrontend) openHome(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.view = nlViewHome
}

func (f *nlFrontend) openSkirmish(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.view = nlViewSkirmish
}

func (f *nlFrontend) openLoading(g *gameShell) {
	if f == nil {
		return
	}
	f.hidden = false
	f.resultsOpen = false
	f.view = nlViewLoading
}

func (f *nlFrontend) openResults(g *gameShell, view frame.ResultView) {
	if f == nil {
		return
	}
	f.hidden = false
	f.results = view
	f.resultsOpen = true
	f.view = nlViewResults
}

func (f *nlFrontend) showError(msg string) {
	if f == nil {
		return
	}
	f.errMessage = msg
}

func (f *nlFrontend) hideImmediate() {
	if f == nil {
		return
	}
	f.hidden = true
	f.resultsOpen = false
	f.errMessage = ""
}

func (f *nlFrontend) releasePreview(wait bool) {}

func (f *nlFrontend) release() {
	if f == nil {
		return
	}
	f.releasePreview(true)
}
