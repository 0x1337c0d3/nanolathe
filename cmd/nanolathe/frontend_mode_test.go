package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	contentprofiles "github.com/nanolathe-gg/nanolathe/internal/content/profiles"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/session"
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

func TestNativeCampaignAndBriefingWithoutRetailGUIs(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	// Content without camps/*.tdf omits Campaign from Home.
	bareCS := mountSyntheticNativeContent(t, contentprofiles.Presentation{Frontend: contentprofiles.FrontendNative})
	bareShell, err := newGameShell(Options{}, bareCS)
	if err != nil {
		t.Fatal(err)
	}
	fe := newNLFrontend(func() *gameShell { return bareShell })
	defer fe.release()
	for _, a := range fe.homeActions(bareShell) {
		if a.id == "home-campaign" {
			t.Fatal("homeActions offered Campaign when content ships no campaigns")
		}
	}

	// Mount custom-faction campaigns with zero .GUI or .PCX files.
	cs := mountSyntheticNativeContent(t, contentprofiles.Presentation{
		Frontend: contentprofiles.FrontendNative,
		Title:    "Iron Horizon",
	})
	root := cs.root
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("camps/Vanguard Rising.tdf", "[HEADER]{campaignside=Vanguard;}[MISSION0]{missionname=First Drop;missionfile=drop.ota;}[MISSION1]{missionname=Iron Gate;missionfile=gate.ota;}")
	write("maps/drop.ota", "[GlobalHeader]{planet=Green planet;brief=dropbrief;[Schema 0]{Type=Easy;}}")
	write("maps/gate.ota", "[GlobalHeader]{planet=Lava;brief=gatebrief;[Schema 0]{Type=Easy;}}")
	write("camps/briefs/dropbrief.txt", "Capture the &Ynorthern ridge& and hold against &Rhostile armor&.")
	// Remount directory so VFS indexes the new campaign files.
	fs := vfs.New()
	t.Cleanup(func() { _ = fs.Close() })
	if err := fs.MountDirectory(root, 0); err != nil {
		t.Fatal(err)
	}
	cs.fs = fs
	cs.unmappedMount = fs

	shell, err := newGameShell(Options{}, cs)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.releaseAudio()
	feCamp := newNLFrontend(func() *gameShell { return shell })
	defer feCamp.release()
	previous := nlFrontendInst
	nlFrontendInst = feCamp
	defer func() { nlFrontendInst = previous }()

	if !shell.hasCampaigns() || feCamp.homeActions(shell)[0].id != "home-campaign" {
		t.Fatal("expected Campaign as primary Home action when campaigns exist")
	}
	shell.openFrontendCampaign()
	if feCamp.view != nlViewCampaign || len(shell.campaignOptions) != 1 || shell.campaignOptions[0].Name != "Vanguard Rising" {
		t.Fatalf("unexpected native campaign state: view=%v options=%+v", feCamp.view, shell.campaignOptions)
	}
	shell.openCampaignBriefing()
	if feCamp.view != nlViewBriefing || shell.briefing == nil {
		t.Fatalf("expected active nlViewBriefing with controller, got view=%v briefing=%v", feCamp.view, shell.briefing)
	}
	spans := parseBriefingSpans(shell.briefing.text)
	if len(spans) != 5 || spans[1].text != "northern ridge" || spans[1].entry != 2 || spans[3].text != "hostile armor" || spans[3].entry != 3 || spans[4].text != "." {
		t.Fatalf("parseBriefingSpans = %+v", spans)
	}
	// Continuation to mission 1 works without MSNBRIEF.GUI or NEWGAME.GUI.
	if err := shell.applyRetailContinuation(&session.RetailCampaignContinuation{
		CampaignPath: "camps/Vanguard Rising.tdf",
		MissionIndex: 1,
		Side:         0,
		Difficulty:   2,
		Thumbs:       [25]byte{'W'},
	}, nil); err != nil {
		t.Fatalf("applyRetailContinuation in native mode failed: %v", err)
	}
	if feCamp.view != nlViewBriefing || shell.missionIdx != 1 || shell.briefing == nil || shell.briefing.mission.TerrainKey != "gate" {
		t.Fatalf("continuation state: view=%v idx=%d briefing=%v", feCamp.view, shell.missionIdx, shell.briefing)
	}
	// Back from briefing returns to Campaign selector.
	shell.dispatchBriefing(BriefingActionPrev)
	if feCamp.view != nlViewCampaign || shell.briefing != nil {
		t.Fatalf("BriefingActionPrev did not return to nlViewCampaign: view=%v", feCamp.view)
	}
}

func TestNativeHomeCursorKeysSurviveStationaryHover(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	cs := mountSyntheticNativeContent(t, contentprofiles.Presentation{
		Frontend: contentprofiles.FrontendNative,
		Title:    "Iron Horizon",
	})
	campFile := filepath.Join(cs.root, "camps", "Vanguard Rising.tdf")
	if err := os.MkdirAll(filepath.Dir(campFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(campFile, []byte("[HEADER]{campaignside=Vanguard;}[MISSION0]{missionname=First Drop;missionfile=drop.ota;}"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := vfs.New()
	t.Cleanup(func() { _ = fs.Close() })
	if err := fs.MountDirectory(cs.root, 0); err != nil {
		t.Fatal(err)
	}
	cs.fs = fs
	cs.unmappedMount = fs

	shell, err := newGameShell(Options{}, cs)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.releaseAudio()

	fe := newNLFrontend(func() *gameShell { return shell })
	fe.kit.canvasScale = 1
	defer fe.release()
	previous := nlFrontendInst
	nlFrontendInst = fe
	defer func() { nlFrontendInst = previous }()

	shell.openFrontendHome()
	actions := fe.homeActions(shell)
	if len(actions) != 5 || actions[0].id != "home-campaign" || actions[1].id != "home-skirmish" || actions[2].id != "home-viewer" || actions[3].id != "home-settings" || actions[4].id != "home-quit" {
		t.Fatalf("unexpected Home actions: %+v", actions)
	}

	screen := ebiten.NewImage(1560, 900)
	defer screen.Deallocate()
	step := func(in screenkit.Input) {
		fe.updateInput(in, 1.0/60)
		fe.Draw(screen)
	}

	// Publish initial regions; an unmoved pointer starting over Settings (card 3)
	// must not steal initial focus from Campaign (card 0).
	fe.Draw(screen)
	settingsX, settingsY := 200.0, 190.0+3*(76.0+12.0)+20.0
	step(screenkit.Input{X: settingsX, Y: settingsY})
	if fe.kit.hits.Hot() != "home-settings" || fe.kit.hits.HoverAmount("home-settings") <= 0 {
		t.Fatalf("expected pointer resting over home-settings, got hot=%q hover=%v", fe.kit.hits.Hot(), fe.kit.hits.HoverAmount("home-settings"))
	}
	if fe.homeFocus != 0 {
		t.Fatalf("stationary initial pointer stole homeFocus = %d, want 0", fe.homeFocus)
	}

	// Moving onto Campaign focuses card 0 and warms its hover state.
	campX, campY := 200.0, 210.0
	step(screenkit.Input{X: campX, Y: campY})
	if fe.kit.hits.Hot() != "home-campaign" || fe.homeFocus != 0 {
		t.Fatalf("moving onto Campaign gave hot=%q focus=%d", fe.kit.hits.Hot(), fe.homeFocus)
	}

	// With the pointer remaining stationary over Campaign, Down/Up cursor keys
	// must step through every option and wrap without Draw snapping focus back.
	for want := 1; want <= len(actions); want++ {
		idx := want % len(actions)
		step(screenkit.Input{X: campX, Y: campY, Keys: []ebiten.Key{ebiten.KeyArrowDown}})
		if fe.homeFocus != idx {
			t.Fatalf("ArrowDown with stationary hover on Campaign: homeFocus = %d, want %d", fe.homeFocus, idx)
		}
		// Idle frame with stationary pointer still over Campaign preserves focus.
		step(screenkit.Input{X: campX, Y: campY})
		if fe.homeFocus != idx {
			t.Fatalf("idle redraw snapped homeFocus = %d, want %d", fe.homeFocus, idx)
		}
	}

	step(screenkit.Input{X: campX, Y: campY, Keys: []ebiten.Key{ebiten.KeyArrowUp}})
	if fe.homeFocus != len(actions)-1 {
		t.Fatalf("ArrowUp wrap: homeFocus = %d, want %d", fe.homeFocus, len(actions)-1)
	}
	for want := len(actions) - 2; want >= 1; want-- {
		step(screenkit.Input{X: campX, Y: campY, Keys: []ebiten.Key{ebiten.KeyArrowUp}})
		if fe.homeFocus != want {
			t.Fatalf("ArrowUp step: homeFocus = %d, want %d", fe.homeFocus, want)
		}
	}

	// Pressing Enter on Skirmish (index 1) opens Skirmish even while the cursor
	// rests over Campaign; Esc back to Home after pointer travel inside Skirmish
	// keeps Skirmish focused until the pointer moves on Home itself.
	step(screenkit.Input{X: campX, Y: campY, Keys: []ebiten.Key{ebiten.KeyEnter}})
	if fe.view != nlViewSkirmish {
		t.Fatalf("Enter on focused Skirmish opened view=%v, want nlViewSkirmish", fe.view)
	}
	step(screenkit.Input{X: settingsX, Y: settingsY, Keys: []ebiten.Key{ebiten.KeyEscape}})
	if fe.view != nlViewHome || fe.homeFocus != 1 {
		t.Fatalf("Esc from Skirmish: view=%v focus=%d, want Home focus 1", fe.view, fe.homeFocus)
	}
	step(screenkit.Input{X: settingsX, Y: settingsY})
	if fe.homeFocus != 1 {
		t.Fatalf("unmoved pointer after returning to Home stole focus = %d, want 1", fe.homeFocus)
	}

	// Active pointer motion on Home selects the hovered card.
	viewerY := 190.0 + 2*(76.0+12.0) + 20.0
	step(screenkit.Input{X: 200.0, Y: viewerY})
	if fe.kit.hits.Hot() != "home-viewer" || fe.homeFocus != 2 {
		t.Fatalf("active pointer motion to Unit Viewer: hot=%q focus=%d, want home-viewer/2", fe.kit.hits.Hot(), fe.homeFocus)
	}
}
