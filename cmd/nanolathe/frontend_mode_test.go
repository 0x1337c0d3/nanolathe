package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contentprofiles "github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func minimalSidesTDF(names ...string) []byte {
	var b strings.Builder
	b.WriteString("[GENERAL]\n{\n\tbaseheight=480;\n}\n")
	anchors := [...]string{
		"LOGO", "ENERGYBAR", "ENERGYNUM", "ENERGYMAX", "ENERGY0",
		"METALBAR", "METALNUM", "METALMAX", "METAL0", "TOTALUNITS",
		"TOTALTIME", "ENERGYPRODUCED", "ENERGYCONSUMED", "METALPRODUCED", "METALCONSUMED",
		"LOGO2", "UNITNAME", "DAMAGEBAR", "UNITMETALMAKE", "UNITMETALUSE",
		"UNITENERGYMAKE", "UNITENERGYUSE", "MISSIONTEXT", "UNITNAME2", "DAMAGEBAR2",
		"NAME", "DESCRIPTION", "RELOAD1", "RELOAD2", "RELOAD3",
	}
	for i, name := range names {
		fmt.Fprintf(&b, "[SIDE%d]\n{\n\tname=%s;\n\tnameprefix=%s;\n\tcommander=%sCOM;\n\tfont=armfont;\n", i, name, strings.ToUpper(name[:min(3, len(name))]), strings.ToUpper(name[:min(3, len(name))]))
		for _, anchor := range anchors {
			fmt.Fprintf(&b, "\t[%s]\n\t{\n\t\tx1=0;\n\t\ty1=0;\n\t\tx2=10;\n\t\ty2=10;\n\t}\n", anchor)
		}
		b.WriteString("}\n")
	}
	return []byte(b.String())
}

func minimalPaletteFiles() map[string][]byte {
	pal := make([]byte, 1024)
	for i := 0; i < 256; i++ {
		pal[i*4], pal[i*4+1], pal[i*4+2] = byte(i), byte(i), byte(i)
	}
	alp := make([]byte, 65536)
	lht := make([]byte, 8192)
	shd := make([]byte, 8192)
	return map[string][]byte{
		"palettes/palette.pal": pal,
		"palettes/guipal.pal":  pal,
		"palettes/palette.alp": alp,
		"palettes/palette.lht": lht,
		"palettes/palette.shd": shd,
	}
}

func mountSyntheticNativeContent(t *testing.T, pres contentprofiles.Presentation) *contentSet {
	t.Helper()
	root := t.TempDir()
	files := minimalPaletteFiles()
	files["gamedata/sidedata.tdf"] = minimalSidesTDF("Vanguard", "Syndicate")
	files["gamedata/moveinfo.tdf"] = []byte("[CLASS0]\n{\n\tname=TANK;\n\tfootprintx=2;\n\tfootprintz=2;\n}\n")
	for rel, data := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fs := vfs.New()
	t.Cleanup(func() { _ = fs.Close() })
	if err := fs.MountDirectory(root, 0); err != nil {
		t.Fatal(err)
	}
	cs := testContentSet(fs)
	cs.root = root
	cs.roots = []string{root}
	cs.baseRoots = []string{root}
	cs.presentation = pres
	return cs
}

func TestNativeFrontendStartsWithoutRetailGUIOrBackdrops(t *testing.T) {
	// Classic mode still refuses a content set lacking MAINMENU.GUI and menu bitmaps.
	classicCS := mountSyntheticNativeContent(t, contentprofiles.Presentation{})
	if _, err := newGameShell(Options{}, classicCS); err == nil {
		t.Fatal("classic mode unexpectedly started without MAINMENU.GUI or menu backdrops")
	}

	// Content declaring frontend: "native" boots cleanly with zero .GUI or .PCX files.
	nativeCS := mountSyntheticNativeContent(t, contentprofiles.Presentation{
		Frontend: contentprofiles.FrontendNative,
		Title:    "Iron Horizon",
	})
	shell, err := newGameShell(Options{}, nativeCS)
	if err != nil {
		t.Fatalf("native content newGameShell failed: %v", err)
	}
	if shell.frontendKind() != frontendNative {
		t.Fatalf("frontendKind = %v, want frontendNative", shell.frontendKind())
	}
	if !shell.frontendLockedNative() || shell.classicFrontendAvailable() {
		t.Fatalf("expected locked native frontend without classic availability")
	}
	if got := shell.contentTitle(); got != "Iron Horizon" {
		t.Fatalf("contentTitle = %q, want %q", got, "Iron Horizon")
	}
	if shell.sideLabel(0) != "Vanguard" || shell.sideLabel(1) != "Syndicate" {
		t.Fatalf("side labels = (%q, %q), want (Vanguard, Syndicate)", shell.sideLabel(0), shell.sideLabel(1))
	}

	// Passing --frontend native also boots cleanly when .GUI/.PCX files are absent.
	cliCS := mountSyntheticNativeContent(t, contentprofiles.Presentation{})
	cliShell, err := newGameShell(Options{Frontend: settings.FrontendNative, FrontendSet: true}, cliCS)
	if err != nil {
		t.Fatalf("--frontend native newGameShell failed: %v", err)
	}
	if cliShell.frontendKind() != frontendNative {
		t.Fatalf("cli frontendKind = %v, want frontendNative", cliShell.frontendKind())
	}
}

func TestFrontendModePrecedenceAndLiveSwitching(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	g := demoSaveShell(t, map[string][]byte{
		"guis/mainmenu.gui": demoSaveFixture(0),
	})
	g.assets = &menuAssets{
		panel: map[shellMode]*retailPanelAssets{
			modeMenuMain: {window: newgameTestWindow()},
		},
	}
	// Default with classic assets present is classic.
	if g.frontendKind() != frontendClassic {
		t.Fatalf("default frontendKind = %v, want frontendClassic", g.frontendKind())
	}
	// Saved/live presentation preference selects native.
	p := g.presentation
	p.Frontend = settings.FrontendNative
	g.setPresentation(p)
	if g.frontendKind() != frontendNative {
		t.Fatalf("saved native frontendKind = %v, want frontendNative", g.frontendKind())
	}
	// Explicit --frontend classic overrides saved native until interactive switch.
	g.opts.Frontend, g.opts.FrontendSet = settings.FrontendClassic, true
	if g.frontendKind() != frontendClassic {
		t.Fatalf("CLI classic override frontendKind = %v, want frontendClassic", g.frontendKind())
	}
	// Interactive switch clears CLI one-shot override and switches live.
	g.switchFrontendMode(frontendNative)
	if g.frontendKind() != frontendNative {
		t.Fatalf("switched frontendKind = %v, want frontendNative", g.frontendKind())
	}
	g.switchFrontendMode(frontendClassic)
	if g.frontendKind() != frontendClassic {
		t.Fatalf("switched back frontendKind = %v, want frontendClassic", g.frontendKind())
	}
	// Content profile lock overrides everything to native.
	g.cs.presentation.Frontend = contentprofiles.FrontendNative
	if g.frontendKind() != frontendNative || g.classicFrontendAvailable() {
		t.Fatalf("content-locked native did not force frontendNative")
	}
}

func TestNativeSkirmishSetupMatchesClassicConfig(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	cs := mountSyntheticNativeContent(t, contentprofiles.Presentation{
		Frontend: contentprofiles.FrontendNative,
		Title:    "Iron Horizon",
	})
	shell, err := newGameShell(Options{}, cs)
	if err != nil {
		t.Fatal(err)
	}
	fe := newNLFrontend(func() *gameShell { return shell })
	defer fe.release()
	previous := nlFrontendInst
	nlFrontendInst = fe
	defer func() { nlFrontendInst = previous }()

	shell.openFrontendSkirmish()
	if fe.view != nlViewSkirmish || !fe.Active() {
		t.Fatalf("expected active nlViewSkirmish, got view=%v active=%v", fe.view, fe.Active())
	}
	fe.stepNativePlayerCount(shell, 1) // 4 -> 5
	if shell.setup.NumPlayers != 5 {
		t.Fatalf("player count = %d, want 5", shell.setup.NumPlayers)
	}
	shell.cycleRetailController(2) // Open -> Modern AI
	shell.setup.Players[2].Side = 1
	shell.setup.Players[2].Metal = 2500
	cfg := shell.skirmishConfigForStart("testmap")
	if cfg.NumPlayers != 3 || cfg.Players[2].Side != 1 || cfg.Players[2].Metal != 2500 {
		t.Fatalf("skirmishConfigForStart = %+v", cfg)
	}
}

func TestNLScreenFrontendCardAvailabilityAndApply(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	g := demoSaveShell(t, map[string][]byte{
		"guis/mainmenu.gui": demoSaveFixture(0),
	})
	g.assets = &menuAssets{
		panel: map[shellMode]*retailPanelAssets{
			modeMenuMain: {window: newgameTestWindow()},
		},
	}
	s := newNLScreen(func() *gameShell { return g })
	s.draft = s.freshDraft(g)
	var card nlCard
	found := false
	for _, c := range s.gameCards() {
		if c.key == "frontend" {
			card, found = c, true
			break
		}
	}
	if !found {
		t.Fatal("frontend card missing from Game page")
	}
	if reason := s.cardUnavailable(card); reason != "" {
		t.Fatalf("unexpected unavailable reason with classic menus present: %q", reason)
	}
	s.setCard(card, 1)
	s.applyDraft(g, s.draft, s.touched, nil)
	if g.frontendKind() != frontendNative || g.presentation.Frontend != settings.FrontendNative {
		t.Fatalf("applyDraft did not switch shell to native: kind=%v pres=%q", g.frontendKind(), g.presentation.Frontend)
	}

	// Content-locked native disables editing on the Front-end card.
	g.cs.presentation.Frontend = contentprofiles.FrontendNative
	if reason := s.cardUnavailable(card); reason == "" {
		t.Fatal("expected frontend card to report unavailable when content locks native mode")
	}
}

func TestNativePostBattleResultsLifecycle(t *testing.T) {
	cs := mountSyntheticNativeContent(t, contentprofiles.Presentation{Frontend: contentprofiles.FrontendNative})
	shell, err := newGameShell(Options{}, cs)
	if err != nil {
		t.Fatal(err)
	}
	fe := newNLFrontend(func() *gameShell { return shell })
	defer fe.release()
	previous := nlFrontendInst
	nlFrontendInst = fe
	defer func() { nlFrontendInst = previous }()

	// During an active battle before results open, nlFrontend yields the window.
	shell.frontend.SetMode(modeBattle)
	if fe.Active() {
		t.Fatal("nlFrontend should be inactive while modeBattle is running prior to results")
	}
	fe.openResults(shell, frame.ResultView{Ended: true, Kind: "victory", Tick: 900})
	if !fe.Active() || fe.view != nlViewResults {
		t.Fatalf("expected active nlViewResults, got active=%v view=%v", fe.Active(), fe.view)
	}
	fe.leaveResults(shell, ui.ResultActionSkirmish)
	if fe.view != nlViewSkirmish || shell.frontend.Mode != modeMenuSkirmish {
		t.Fatalf("after ResultActionSkirmish: view=%v mode=%v", fe.view, shell.frontend.Mode)
	}
	shell.frontend.SetMode(modeBattle)
	fe.openResults(shell, frame.ResultView{Ended: true, Kind: "defeat", Tick: 600})
	fe.leaveResults(shell, ui.ResultActionMainMenu)
	if fe.view != nlViewHome || shell.frontend.Mode != modeMenuMain {
		t.Fatalf("after ResultActionMainMenu: view=%v mode=%v", fe.view, shell.frontend.Mode)
	}
}
