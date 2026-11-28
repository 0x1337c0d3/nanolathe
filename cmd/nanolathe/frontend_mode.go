package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	contentprofiles "github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/palette"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
)

// frontendKind selects which front-end shell owns menu, loading and
// post-battle presentation outside modeBattle.
type frontendKind uint8

const (
	frontendClassic frontendKind = iota
	frontendNative
)

// startupFrontendNative reports whether startup options or the mounted content
// profile select the native screenkit front-end before persisted settings are
// attached.
func startupFrontendNative(opts Options, cs *contentSet) bool {
	if cs != nil && cs.presentation.Frontend == contentprofiles.FrontendNative {
		return true
	}
	return opts.FrontendSet && opts.Frontend == settings.FrontendNative
}

// loadFrontendAssets resolves the front-end resource set for cs. Classic mode
// keeps the strict .GUI/.PCX load contract unchanged. Native mode prefers the
// full asset set when classic menus are also present (so live switching to
// Classic Menu remains available) and otherwise requires only the shared
// display palette.
func loadFrontendAssets(opts Options, cs *contentSet) *menuAssets {
	if !startupFrontendNative(opts, cs) {
		return loadMenuAssets(cs)
	}
	if cs != nil && cs.presentation.Frontend != contentprofiles.FrontendNative {
		if full := loadMenuAssets(cs); full != nil && full.err == nil {
			return full
		}
	}
	return loadSharedMenuAssets(cs)
}

// loadSharedMenuAssets loads the palette and optional support banks used by
// battle HUD/modals and map previews without requiring any .GUI or .PCX
// front-end screens.
func loadSharedMenuAssets(cs *contentSet) *menuAssets {
	a := &menuAssets{panel: make(map[shellMode]*retailPanelAssets)}
	if cs == nil || cs.fs == nil {
		a.err = fmt.Errorf("nanolathe: frontend assets: missing VFS: logical path <install>, providers searched [], expected mounted content")
		return a
	}
	p, err := palette.Load(cs.fs)
	if err != nil {
		a.err = retailFrontendAssetError(cs, "frontend palette", "palettes/PALETTE.PAL", "the shared display palette tables", err)
		return a
	}
	a.pal = p
	if f, err := formats.LoadFNTFile(cs.fs, "fonts/comix.fnt"); err == nil {
		a.font = f
	}
	if g, err := formats.LoadGAFFile(cs.fs, "anims/commongui.gaf"); err == nil {
		a.common = g
	}
	if g, err := formats.LoadGAFFile(cs.fs, presentationResource(cs.presentation.TeamLogos, "textures/logos.gaf")); err == nil {
		a.logos = g
	}
	if f, err := formats.LoadGAFFile(cs.fs, "anims/hattfont12.gaf"); err == nil {
		a.gafFont = f
	}
	if f, err := formats.LoadGAFFile(cs.fs, "anims/hattfont11.gaf"); err == nil {
		a.gafFontSmall = f
	}
	return a
}

// frontendLockedNative reports whether the mounted content profile requires
// the native front-end.
func (g *gameShell) frontendLockedNative() bool {
	return g != nil && g.cs != nil && g.cs.presentation.Frontend == contentprofiles.FrontendNative
}

// classicFrontendAvailable reports whether the classic .GUI main menu was
// loaded and is permitted by the mounted content profile.
func (g *gameShell) classicFrontendAvailable() bool {
	if g == nil || g.frontendLockedNative() || g.assets == nil || g.assets.panel == nil {
		return false
	}
	main := g.assets.panel[modeMenuMain]
	return main != nil && main.window != nil
}

// frontendKind resolves the active front-end shell:
//  1. Content profile lock (content.presentation.frontend == "native") or
//     absent classic .GUI main menu -> frontendNative
//  2. Explicit --frontend CLI flag -> opts.Frontend
//  3. Live/persisted presentation.frontend -> g.presentation.Frontend
//  4. Default -> frontendClassic
func (g *gameShell) frontendKind() frontendKind {
	if g == nil {
		return frontendClassic
	}
	if g.frontendLockedNative() || !g.classicFrontendAvailable() {
		return frontendNative
	}
	if g.opts.FrontendSet {
		if g.opts.Frontend == settings.FrontendNative {
			return frontendNative
		}
		return frontendClassic
	}
	if g.presentation.Frontend == settings.FrontendNative {
		return frontendNative
	}
	return frontendClassic
}

// contentTitle returns the authored content presentation title when set, or ""
// to keep the default NANOLATHE wordmark.
func (g *gameShell) contentTitle() string {
	if g == nil || g.cs == nil {
		return ""
	}
	return strings.TrimSpace(g.cs.presentation.Title)
}

// sideLabel returns the authored display name of faction index idx from
// compiled SIDEDATA.TDF.
func (g *gameShell) sideLabel(idx int) string {
	if g != nil && idx >= 0 && idx < len(g.sides) && g.sides[idx] != nil {
		if name := strings.TrimSpace(g.sides[idx].Name); name != "" {
			return name
		}
	}
	return fmt.Sprintf("Side %d", idx+1)
}

// sideDefs returns the compiled faction list on g.
func (g *gameShell) sideDefs() []*content.SideDef {
	if g == nil {
		return nil
	}
	return g.sides
}

// syncFrontendMode aligns the active menu view with g.frontendKind() after
// settings load, Apply, or content reload.
func (g *gameShell) syncFrontendMode() {
	if g == nil || (g.frontend != nil && g.frontend.Mode == modeBattle) {
		return
	}
	if g.frontendKind() == frontendNative {
		g.openFrontendHome()
		return
	}
	if nlFrontendInst != nil {
		nlFrontendInst.hideImmediate()
	}
	if g.activePanel() == nil {
		g.openMenu(modeMenuMain)
	}
}

// openFrontendHome enters the Home view of whichever front-end shell is active.
func (g *gameShell) openFrontendHome() {
	if g == nil {
		return
	}
	if g.frontendKind() == frontendNative {
		if g.frontend == nil {
			g.frontend = ui.NewFrontend(modeMenuMain)
		}
		if old := g.activePanel(); old != nil {
			old.ResetPress()
			old.CancelScrollDrag()
		}
		g.startPlacer = nil
		g.frontend.Open(modeMenuMain, nil, false)
		g.armMenuBGM()
		if nlFrontendInst != nil {
			nlFrontendInst.openHome(g)
		}
		return
	}
	if nlFrontendInst != nil {
		nlFrontendInst.hideImmediate()
	}
	g.openMenu(modeMenuMain)
}

// openFrontendSkirmish enters the Skirmish setup view of whichever front-end
// shell is active.
func (g *gameShell) openFrontendSkirmish() {
	if g == nil {
		return
	}
	if g.frontendKind() == frontendNative {
		if g.frontend == nil {
			g.frontend = ui.NewFrontend(modeMenuSkirmish)
		}
		if old := g.activePanel(); old != nil {
			old.ResetPress()
			old.CancelScrollDrag()
		}
		g.startPlacer = nil
		g.survivalMenu = false
		g.missionDifficultyValue = g.setup.Difficulty
		g.ensureRetailSkirmishControllers()
		g.applyRetailSkirmishOpenRowsFallback()
		g.fillShownRowResources()
		g.frontend.Open(modeMenuSkirmish, nil, false)
		g.menuBGMPending = false
		if nlFrontendInst != nil {
			nlFrontendInst.openSkirmish(g)
		}
		return
	}
	if nlFrontendInst != nil {
		nlFrontendInst.hideImmediate()
	}
	g.openMenu(modeMenuSkirmish)
}

// switchFrontendMode switches between Classic and Native front-ends in-session,
// persisting the player's choice when writable.
func (g *gameShell) switchFrontendMode(kind frontendKind) {
	if g == nil {
		return
	}
	if kind == frontendClassic && !g.classicFrontendAvailable() {
		return
	}
	g.opts.FrontendSet = false
	p := g.presentation
	if kind == frontendNative {
		p.Frontend = settings.FrontendNative
	} else {
		p.Frontend = settings.FrontendClassic
	}
	g.setPresentation(p)
	g.saveSettings()
	g.openFrontendHome()
}

// showFrontendError reports a front-end action/preflight error on the active
// front-end shell.
func (g *gameShell) showFrontendError(msg string) {
	if g == nil || msg == "" {
		return
	}
	if g.frontendKind() == frontendNative {
		if nlFrontendInst != nil {
			nlFrontendInst.showError(msg)
			return
		}
		reportRetailMessageError(errors.New(msg))
		return
	}
	reportRetailMessageError(g.showRetailMessage(msg))
}
