package main

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/client"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/gui"
	"github.com/nanolathe-gg/nanolathe/internal/maplibrary"
	"github.com/nanolathe-gg/nanolathe/internal/modlibrary"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func writeLuaRootFixture(t *testing.T, root string, unitBody, scriptBody string) {
	t.Helper()
	pal := make([]byte, 1024)
	for i := 0; i < 256; i++ {
		pal[i*4], pal[i*4+1], pal[i*4+2] = byte(i), byte(i), byte(i)
	}
	pcx := make([]byte, 129+768)
	pcx[0], pcx[1], pcx[2], pcx[3], pcx[65] = 10, 5, 1, 8, 1
	binary.LittleEndian.PutUint16(pcx[66:], 1)
	for i := 0; i < 256; i++ {
		pcx[129+i*3], pcx[130+i*3], pcx[131+i*3] = byte(i), byte(i), byte(i)
	}
	writeModFixtureFile(t, root, "palettes/PALETTE.PAL", string(pal))
	writeModFixtureFile(t, root, "palettes/guipal.pal", string(pal))
	writeModFixtureFile(t, root, "palettes/palette.pcx", string(pcx))
	writeModFixtureFile(t, root, "palettes/guipal.pcx", string(pcx))
	writeModFixtureFile(t, root, "palettes/palette.alp", string(bytes.Repeat([]byte{238}, 65536)))
	writeModFixtureFile(t, root, "palettes/palette.lht", string(bytes.Repeat([]byte{238}, 8192)))
	writeModFixtureFile(t, root, "palettes/palette.shd", string(bytes.Repeat([]byte{238}, 8192)))
	writeModFixtureFile(t, root, "gamedata/moveinfo.lua", "return {\n\t{ name = \"KBOT2\", footprintx = 2, footprintz = 2 },\n}\n")
	sidedata := `local anchors = {}
for _, name in ipairs({
	"LOGO", "ENERGYBAR", "ENERGYNUM", "ENERGYMAX", "ENERGY0",
	"METALBAR", "METALNUM", "METALMAX", "METAL0", "TOTALUNITS",
	"TOTALTIME", "ENERGYPRODUCED", "ENERGYCONSUMED", "METALPRODUCED",
	"METALCONSUMED", "LOGO2", "UNITNAME", "DAMAGEBAR",
	"UNITMETALMAKE", "UNITMETALUSE", "UNITENERGYMAKE", "UNITENERGYUSE",
	"MISSIONTEXT", "UNITNAME2", "DAMAGEBAR2", "NAME", "DESCRIPTION",
	"RELOAD1", "RELOAD2", "RELOAD3",
}) do
	anchors[name] = { x1 = 0, y1 = 0, x2 = 10, y2 = 10 }
end
return {
	sides = {
		{ name = "ARM", nameprefix = "ARM", commander = "TANK1", font = "COMIX", anchors = anchors },
	},
}
`
	writeModFixtureFile(t, root, "gamedata/sidedata.lua", sidedata)
	writeModFixtureFile(t, root, "gamedata/sound.lua", "return {}\n")
	writeModFixtureFile(t, root, "gamedata/los.tdf", "[TABLEINFO] { numtables=1; }\n[TABLE1] { numlines=1; line1=1,1,2; }\n")
	writeModFixtureFile(t, root, "weapons/w.lua", "return {}\n")
	writeModFixtureFile(t, root, "features/empty.tdf", "// empty\n")
	writeModFixtureFile(t, root, "download/empty.tdf", "// empty\n")
	writeModFixtureFile(t, root, "maps/.keep", "")
	writeModFixtureFile(t, root, "ai/.keep", "")
	writeModFixtureFile(t, root, "ai/default.txt", "// default AI profile\n")
	visFrames := make([]formats.GAFWriteFrame, 10)
	for i := range visFrames {
		visFrames[i] = formats.GAFWriteFrame{Width: 3, Height: 1, Pixels: []byte{7, 7, 7}}
	}
	visData, err := formats.EncodeGAF([]formats.GAFWriteEntry{{Name: "vismask", Frames: visFrames}})
	if err != nil {
		t.Fatal(err)
	}
	writeModFixtureFile(t, root, "anims/vismasks.gaf", string(visData))
	if unitBody != "" {
		writeModFixtureFile(t, root, "units/tank1.lua", unitBody)
	}
	if scriptBody != "" {
		writeModFixtureFile(t, root, "scripts/tank1.bos", scriptBody)
	}
	modelData, err := formats.EncodeThreeDO(&formats.ThreeDO{
		Root: 0,
		Objects: []formats.ThreeDOObject{{
			Version: 1, Name: "base", Selection: -1, Parent: -1, FirstChild: -1, NextSibling: -1,
			Vertices: []formats.ThreeDOVertex{{Y: 0}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeModFixtureFile(t, root, "objects3d/tank1.3do", string(modelData))
}

func TestLuaStartupProbesAndSidedataLogicalPath(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := t.TempDir()
	writeLuaRootFixture(t, root,
		"return { unitname = \"TANK1\", name = \"Tank V1\" }\n",
		"piece base;\nCreate() { return 0; }\n",
	)
	cs, err := openContent(Options{Root: root, Frontend: "native"})
	if err != nil {
		t.Fatalf("openContent on pure-.lua root failed: %v", err)
	}
	defer cs.Close()

	if cs.manualRoots {
		t.Fatal("single --root startup should not mark manualRoots")
	}
	overlay := t.TempDir()
	csManual, err := openContent(Options{Root: root, Roots: []string{root, overlay}, Frontend: "native"})
	if err != nil {
		t.Fatalf("openContent on multi-root failed: %v", err)
	}
	defer csManual.Close()
	if !csManual.manualRoots {
		t.Fatal("multi-root stack did not mark manualRoots")
	}
	if got := sidedataLogicalPath(cs.fs, nil); got != "gamedata/sidedata.lua" {
		t.Fatalf("sidedataLogicalPath(lua fs, nil) = %q, want gamedata/sidedata.lua", got)
	}
	tdfRoot := t.TempDir()
	writeModFixtureFile(t, tdfRoot, "gamedata/moveinfo.tdf", "[CLASS0]{}\n")
	writeModFixtureFile(t, tdfRoot, "gamedata/sidedata.tdf", "[SIDE0]{}\n")
	tdfFS := vfs.New()
	if err := tdfFS.MountGameDirectory(tdfRoot); err != nil {
		t.Fatal(err)
	}
	defer tdfFS.Close()
	if got := sidedataLogicalPath(tdfFS, nil); got != "gamedata/sidedata.tdf" {
		t.Fatalf("sidedataLogicalPath(tdf fs, nil) = %q, want gamedata/sidedata.tdf", got)
	}
	if got := sidedataLogicalPath(tdfFS, &luadata.Error{Kind: luadata.ErrType, LogicalPath: "gamedata/sidedata.lua", Msg: "bad"}); got != "gamedata/sidedata.lua" {
		t.Fatalf("sidedataLogicalPath(*luadata.Error) = %q, want gamedata/sidedata.lua", got)
	}
}

func TestCanReloadContentGating(t *testing.T) {
	base := &gameShell{
		cs:       &contentSet{manualRoots: true},
		frontend: ui.NewFrontend(modeMenuMain),
	}
	if ok, reason := base.canReloadContent(); !ok {
		t.Fatalf("offline manualRoots shell blocked from reload: %q", reason)
	}

	cases := []struct {
		name string
		prep func(g *gameShell)
		want string
	}{
		{"nil shell", func(_ *gameShell) {}, "no mounted content"},
		{"active battle", func(g *gameShell) { g.battle = &battleSession{} }, "active battle"},
		{"online screen", func(g *gameShell) { g.online = &onlineScreen{} }, "online"},
		{"mode loading", func(g *gameShell) { g.frontend.Mode = modeLoading }, "loading"},
		{"replay playback", func(g *gameShell) { g.opts.Replay = "match.nlrep" }, "replay"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var g *gameShell
			if tc.name != "nil shell" {
				g = &gameShell{
					cs:       &contentSet{manualRoots: true},
					frontend: ui.NewFrontend(modeMenuMain),
				}
				tc.prep(g)
			}
			ok, reason := g.canReloadContent()
			if ok {
				t.Fatalf("%s: canReloadContent() = true, want false", tc.name)
			}
			if !strings.Contains(strings.ToLower(reason), tc.want) {
				t.Fatalf("%s: reason = %q, want substring %q", tc.name, reason, tc.want)
			}
		})
	}
}

func TestShellHostReloadSameManualRootsAndAtomicRollback(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := t.TempDir()
	writeLuaRootFixture(t, root,
		"return {\n\tunitname = \"TANK1\",\n\tname = \"Tank V1\",\n\tmaxvelocity = 2,\n}\n",
		"piece base;\nCreate() { return 0; }\n",
	)
	overlay := t.TempDir()
	opts := Options{
		Root:        root,
		Roots:       []string{root, overlay},
		Frontend:    "native",
		FrontendSet: true,
	}
	cs, err := openContent(opts)
	if err != nil {
		t.Fatalf("openContent: %v", err)
	}
	shell, err := newGameShell(opts, cs)
	if err != nil {
		cs.Close()
		t.Fatalf("newGameShell: %v", err)
	}
	cl, err := client.New(client.Options{Buffer: &frame.Buffer{}, Width: retailScreenW, Height: retailScreenH})
	if err != nil {
		cs.Close()
		t.Fatalf("client.New: %v", err)
	}
	host := &shellHost{shell: shell}
	t.Cleanup(func() {
		if host.shell != nil && host.shell.cs != nil {
			host.shell.cs.Close()
		}
	})

	// Preserve and bind toolsScreen state across reload.
	prevTools := toolsScreenInst
	prevNL := nlScreenInst
	prevPending := pendingContentReload
	t.Cleanup(func() {
		toolsScreenInst = prevTools
		nlScreenInst = prevNL
		pendingContentReload = prevPending
	})
	viewer := &toolsScreen{open: true, viewer: true, action: "Idle", weapon: 2, spinning: true}
	toolsScreenInst = viewer
	viewer.show(shell)
	viewer.openViewer()
	for viewer.loading != nil {
		viewer.pollLoad()
	}
	if viewer.selected == nil || viewer.selected.Name != "Tank V1" {
		t.Fatalf("initial viewer unit = %+v (entries=%d loadErr=%v), want Tank V1", viewer.selected, len(viewer.entries), viewer.loadErr)
	}
	viewer.query = "tank"
	viewer.infoTab = unitViewerTabStats
	viewer.weapon = 2

	// Edit units/tank1.lua in place and reload via viewer.triggerReload() -> pendingContentReload -> host.reload.
	writeModFixtureFile(t, root, "units/tank1.lua",
		"return {\n\tunitname = \"TANK1\",\n\tname = \"Tank V2\",\n\tmaxvelocity = 3,\n}\n",
	)
	pendingContentReload = nil
	viewer.triggerReload()
	if pendingContentReload == nil || !pendingContentReload.reloadSame {
		t.Fatalf("viewer.triggerReload() did not queue reloadSame: %+v", pendingContentReload)
	}
	req1 := *pendingContentReload
	pendingContentReload = nil
	host.reload(req1, cl)
	if viewer.reloadErr != nil || host.shell == shell {
		t.Fatalf("reload failed: shell=%v err=%v", host.shell, viewer.reloadErr)
	}
	if !host.shell.cs.manualRoots {
		t.Fatal("reloadSame lost manualRoots=true on --root stack")
	}
	if len(host.shell.cs.roots) == 0 || host.shell.cs.roots[0] != root {
		t.Fatalf("reloadSame roots = %v, want %q", host.shell.cs.roots, root)
	}
	if viewer.selected == nil || viewer.selected.Name != "Tank V2" {
		t.Fatalf("viewer did not pick up Tank V2: %+v", viewer.selected)
	}
	if viewer.query != "tank" || viewer.infoTab != unitViewerTabStats || viewer.weapon != 2 {
		t.Fatalf("viewer lost view state across reload: query=%q tab=%d weapon=%d", viewer.query, viewer.infoTab, viewer.weapon)
	}

	// Now break units/tank1.lua and reload again: must roll back atomically!
	prevGoodShell := host.shell
	prevGoodCS := host.shell.cs
	writeModFixtureFile(t, root, "units/tank1.lua",
		"return {\n\tunitname = \"TANK1\",\n\tcanbuild = { 123 },\n}\n",
	)
	pendingContentReload = nil
	viewer.triggerReload()
	if pendingContentReload == nil {
		t.Fatal("second viewer.triggerReload() did not queue reload")
	}
	req2 := *pendingContentReload
	pendingContentReload = nil
	var cbShell *gameShell
	var cbErr error
	innerCB := req2.onComplete
	req2.onComplete = func(ns *gameShell, err error) {
		cbShell, cbErr = ns, err
		if innerCB != nil {
			innerCB(ns, err)
		}
	}
	host.reload(req2, cl)
	if cbErr == nil || cbShell != prevGoodShell {
		t.Fatalf("broken .lua reload state: cbShell=%v prevGoodShell=%v err=%v", cbShell, prevGoodShell, cbErr)
	}
	if host.shell != prevGoodShell || host.shell.cs != prevGoodCS {
		t.Fatal("failed reload did not preserve previous *gameShell and *contentSet")
	}
	errText := cbErr.Error()
	for _, want := range []string{"units/tank1.lua", "providers searched [", "3:", "canbuild = { 123 }"} {
		if !strings.Contains(errText, want) {
			t.Fatalf("reload diagnostic %q missing %q", errText, want)
		}
	}
	if viewer.reloadErr == nil || !strings.Contains(viewer.reloadErr.Error(), "units/tank1.lua") {
		t.Fatalf("viewer reloadErr = %v, want units/tank1.lua diagnostic", viewer.reloadErr)
	}
	if viewer.selected == nil || viewer.selected.Name != "Tank V2" || len(viewer.entries) == 0 {
		t.Fatal("failed reload lost previously loaded viewer entries")
	}
}

func TestUnitViewerReloadShortcutsDoNotBreakResetOrSearch(t *testing.T) {
	prevPending := pendingContentReload
	t.Cleanup(func() { pendingContentReload = prevPending })

	s := unitViewerUIFixture()
	s.shell.cs = &contentSet{manualRoots: true}

	// Bare R while Search is NOT focused must reset view, NOT reload.
	s.panel.SetFocus(-1)
	s.searchFocus = false
	s.yaw, s.pitch = 1.25, 0.75
	pendingContentReload = nil
	s.updateInput(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyR}}, nil, false, 0)
	if pendingContentReload != nil {
		t.Fatal("bare R unexpectedly triggered content reload")
	}
	if s.yaw == 1.25 || s.pitch == 0.75 {
		t.Fatal("bare R did not trigger resetView()")
	}

	// Typing 'r' into focused SEARCH must insert into SEARCH, NOT reload.
	s.searchFocus = true
	s.panel.SetText("SEARCH", "")
	s.panel.FocusEditor(s.panel.Index("SEARCH"))
	pendingContentReload = nil
	s.updateInput(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyR}}, []rune{'r'}, false, 0)
	if pendingContentReload != nil {
		t.Fatal("typing 'r' in SEARCH triggered reload")
	}
	if got := s.panel.TextAt(s.panel.Index("SEARCH")); got != "r" {
		t.Fatalf("SEARCH text = %q, want %q", got, "r")
	}

	// Ctrl+R triggers reloadSame even when SEARCH is focused.
	pendingContentReload = nil
	s.updateInput(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyR}}, nil, true, 0)
	if pendingContentReload == nil || !pendingContentReload.reloadSame {
		t.Fatalf("Ctrl+R did not request reloadSame: %+v", pendingContentReload)
	}

	// F5 triggers reloadSame as well.
	pendingContentReload = nil
	s.reloading = false
	s.updateInput(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyF5}}, nil, false, 0)
	if pendingContentReload == nil || !pendingContentReload.reloadSame {
		t.Fatalf("F5 did not request reloadSame: %+v", pendingContentReload)
	}

	// Broken .bos warning surfaces for selected unit in Stats tab and diagnostic wrapping preserves >10 lines.
	s.warnings = []string{"nanolathe: compile BOS failed: logical path scripts/unit0.bos, providers searched [dev], 4:1: bad piece\nline snippet"}
	s.selected = s.entries[0].Def
	s.infoTab = unitViewerTabStats
	s.refreshInfo()
	var rowLines []string
	for _, row := range s.infoRows {
		rowLines = append(rowLines, row.Label+" "+row.Value)
	}
	joined := strings.Join(rowLines, "\n")
	if !strings.Contains(joined, "Script warning") || !strings.Contains(joined, "scripts/unit0.bos") {
		t.Fatalf("Stats tab missing script warning for selected unit: %q", joined)
	}

	// unitViewerWrapDiagnosticLines must split on \n without truncating >10 lines.
	var many []string
	for i := 1; i <= 15; i++ {
		many = append(many, "line-"+string(rune('A'+i-1)))
	}
	lines := unitViewerWrapDiagnosticLines(strings.Join(many, "\n"), screenkit.Style{Size: unitViewerBodySize, Verbatim: true}, false, 280)
	if len(lines) < 15 {
		t.Fatalf("unitViewerWrapDiagnosticLines truncated lines: got %d, want >= 15", len(lines))
	}
}

func TestNLScreenAndModsScreenReloadShortcutsAndGating(t *testing.T) {
	prevPending := pendingContentReload
	t.Cleanup(func() { pendingContentReload = prevPending })

	g := &gameShell{
		cs:       &contentSet{manualRoots: true},
		frontend: ui.NewFrontend(modeMenuMain),
	}

	// nlScreen offline reload shortcut + capture/dialog guard.
	s := newNLScreen(func() *gameShell { return g })
	s.ready = true
	s.draft = s.snapshot(g)

	// Guarded while capturing a key binding.
	s.capture.id = "move"
	s.updateInputWithShortcut(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyR}}, 0, true)
	if s.reload != nil {
		t.Fatal("Ctrl+R triggered reload while capturing key binding")
	}
	s.capture.id = ""

	// Guarded when gated (e.g. online session): opens error dialog instead of reload.
	g.online = &onlineScreen{}
	s.updateInputWithShortcut(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyF5}}, 0, false)
	if s.reload != nil || s.dialog != "error" || !strings.Contains(s.errorMessage, "online") {
		t.Fatalf("gated F5 state = reload:%v dialog:%q msg:%q", s.reload, s.dialog, s.errorMessage)
	}
	s.dialog, s.errorMessage = "", ""
	g.online = nil

	// Allowed offline (including manualRoots): F5 starts nlReload with reloadSame=true.
	s.updateInputWithShortcut(screenkit.Input{Keys: []ebiten.Key{ebiten.KeyF5}}, 0, false)
	if s.reload == nil || !s.reload.request.reloadSame {
		t.Fatalf("offline F5 did not start nlReload with reloadSame: %+v", s.reload)
	}

	// modsScreen reload button / trigger when modsPanelActive().
	prevModsUI, prevModsPanel := modsUI, modsPanel
	t.Cleanup(func() {
		modsUI, modsPanel = prevModsUI, prevModsPanel
	})
	mp := ui.NewPanel(&gui.Window{
		Name:    "MODS",
		Gadgets: []gui.Gadget{{Name: "MODS", Kind: gui.KindPanel}},
	})
	modsUI = &modsScreen{}
	modsPanel = mp
	g.frontend.Panels.Push(mp)
	if !g.modsPanelActive() {
		t.Fatal("expected modsPanelActive() == true")
	}
	pendingContentReload = nil
	g.triggerModsScreenReload()
	if pendingContentReload == nil || !pendingContentReload.reloadSame {
		t.Fatalf("modsScreen reload did not queue reloadSame: %+v", pendingContentReload)
	}
}

func TestRetailMessageAndDiagnosticModalWrapping(t *testing.T) {
	// Overlong unbroken token wraps cleanly inside retailMessageWrapWidth and buildRetailMessageWindow stays <= retailScreenH.
	longErr := "nanolathe: compile Lua failed: logical path units/very_long_mod_subdir/extremely_long_unit_file_name_for_testing_wrapping.lua, providers searched [long-provider-name-a, long-provider-name-b], 12:4: unexpected symbol\n" +
		strings.Repeat("line detail with spaces and tokens ", 45)
	measure := func(s string) int { return len(s) * 8 }
	wrapped := retailMessageWrap(longErr, measure, 300)
	if len(wrapped) < 10 {
		t.Fatalf("expected many wrapped lines, got %d", len(wrapped))
	}
	for _, l := range wrapped {
		trimmed := strings.TrimSuffix(l, "\r")
		if measure(trimmed) > 300 {
			t.Fatalf("line %q (%d px) exceeded wrap width 300", trimmed, measure(trimmed))
		}
	}

	// Build a minimal authored MSGBOX window to verify height clamping and pagination.
	g := &gameShell{}
	authored := &gui.Window{
		Name:    "MSGBOX",
		Rect:    gui.Rect{X: 100, Y: 100, W: 340, H: 120},
		Gadgets: []gui.Gadget{{Name: "MSGBOX", Kind: gui.KindPanel, Rect: gui.Rect{W: 340, H: 120}}, {Name: "OK", Kind: gui.KindButton, Rect: gui.Rect{X: 220, Y: 70, W: 90, H: 32}}},
	}
	pages := g.paginateRetailMessage(authored, strings.Repeat("diagnostic error line\n", 40))
	if len(pages) < 2 || !strings.Contains(pages[0], "(Page 1/") {
		t.Fatalf("expected multi-page retail message, got %d page(s): %v", len(pages), pages)
	}
	built := g.buildRetailMessageWindow(authored, pages[0])
	if built == nil || built.Rect.H > retailScreenH-16 {
		t.Fatalf("built MSGBOX exceeded 480px height bound: %+v", built)
	}

	// wrapDiagnosticLines preserves blank/newline structure and hard-wraps unbroken tokens.
	modalLines := wrapDiagnosticLines("path/to/very_very_very_very_long_unbroken_token.lua\nsecond line", func(s string) float64 {
		return float64(len(s) * 10)
	}, 120)
	if len(modalLines) < 3 {
		t.Fatalf("wrapDiagnosticLines failed to wrap unbroken token: %v", modalLines)
	}
	for _, l := range modalLines {
		if len(l)*10 > 120 {
			t.Fatalf("wrapDiagnosticLines line %q exceeded width 120", l)
		}
	}
}

func TestCLIStructuredDiagnosticPreservedOnStderr(t *testing.T) {
	root := t.TempDir()
	writeModFixtureFile(t, root, "gamedata/moveinfo.lua", "return { { name = \"KBOT2\" } }\n")
	writeModFixtureFile(t, root, "gamedata/sidedata.lua", "return {\n\tsides = \"bad\",\n}\n")

	// Clear any cached test env settings path if needed.
	code, _, errOut := installerRun(t, "--root", root, "--frontend", "native")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	for _, want := range []string{"gamedata/sidedata.lua", "providers searched [", "2:", `sides = "bad"`} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("CLI stderr %q missing %q", errOut, want)
		}
	}
}

func (s *nlScreen) updateInput(in screenkit.Input, dt float64) {
	s.updateInputWithShortcut(in, dt, false)
}

func unitViewerStatsRows(def *content.UnitDef, width float64) []unitViewerRow {
	return unitViewerStatsRowsWithWarnings(def, width, nil)
}

func TestShellHostReloadManualRootsPreservesMapRoots(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	mapLibRoot, err := maplibrary.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	mapLib, err := maplibrary.Open(mapLibRoot)
	if err != nil {
		t.Fatal(err)
	}
	mapSrc := t.TempDir()
	writeModFixtureFile(t, mapSrc, modlibrary.MetadataFile, `{"schema":1,"id":"fixture-map","name":"Fixture map","version":"1"}`)
	writeModFixtureFile(t, mapSrc, "maps/Downloaded.ota", `[GlobalHeader]{SCHEMACOUNT=1;[Schema 0]{Type=Network 1;}}`)
	writeModFixtureFile(t, mapSrc, "maps/Downloaded.tnt", string(updateFixtureTerrain("")))
	installedMap, err := mapLib.InstallDirectory(mapSrc, modlibrary.InstallOptions{})
	if err != nil {
		t.Fatalf("InstallDirectory(map): %v", err)
	}

	base := t.TempDir()
	writeLuaRootFixture(t, base,
		"return unit {\n\tunitname = \"TANK1\",\n\tname = \"Tank Base\",\n}\n",
		"piece base;\nCreate() { return 0; }\n",
	)
	overlay := t.TempDir()
	writeModFixtureFile(t, overlay, "units/tank1.lua",
		"return unit {\n\tunitname = \"TANK1\",\n\tname = \"Overlay V1\",\n}\n",
	)

	opts := Options{
		Root:        base,
		Roots:       []string{base, overlay},
		Frontend:    "native",
		FrontendSet: true,
	}
	cs, err := openContent(opts)
	if err != nil {
		t.Fatalf("openContent: %v", err)
	}
	if !cs.manualRoots || len(cs.mapRoots) != 1 || cs.mapRoots[0] != installedMap.Dir {
		cs.Close()
		t.Fatalf("unexpected initial contentSet: manual=%v mapRoots=%v", cs.manualRoots, cs.mapRoots)
	}
	wantRoot := cs.root
	wantBaseRoots := slices.Clone(cs.baseRoots)
	wantRoots := slices.Clone(cs.roots)
	wantMapRoots := slices.Clone(cs.mapRoots)

	shell, err := newGameShell(opts, cs)
	if err != nil {
		cs.Close()
		t.Fatalf("newGameShell: %v", err)
	}
	cl, err := client.New(client.Options{Buffer: &frame.Buffer{}, Width: retailScreenW, Height: retailScreenH})
	if err != nil {
		cs.Close()
		t.Fatalf("client.New: %v", err)
	}
	host := &shellHost{shell: shell}
	t.Cleanup(func() {
		if host.shell != nil && host.shell.cs != nil {
			host.shell.cs.Close()
		}
	})

	for round, wantName := range []string{"Overlay V2", "Overlay V3"} {
		writeModFixtureFile(t, overlay, "units/tank1.lua",
			"return unit {\n\tunitname = \"TANK1\",\n\tname = \""+wantName+"\",\n}\n",
		)
		var cbErr error
		host.reload(contentReloadRequest{
			reloadSame: true,
			onComplete: func(_ *gameShell, err error) { cbErr = err },
		}, cl)
		if cbErr != nil {
			t.Fatalf("round %d reload failed: %v", round+1, cbErr)
		}
		got := host.shell.cs
		if !got.manualRoots {
			t.Fatalf("round %d: manualRoots = false, want true", round+1)
		}
		if got.root != wantRoot {
			t.Fatalf("round %d: cs.root = %q, want %q", round+1, got.root, wantRoot)
		}
		if !slices.Equal(got.baseRoots, wantBaseRoots) {
			t.Fatalf("round %d: cs.baseRoots = %v, want %v", round+1, got.baseRoots, wantBaseRoots)
		}
		if !slices.Equal(got.roots, wantRoots) {
			t.Fatalf("round %d: cs.roots = %v, want %v", round+1, got.roots, wantRoots)
		}
		if !slices.Equal(got.mapRoots, wantMapRoots) {
			t.Fatalf("round %d: cs.mapRoots = %v, want %v", round+1, got.mapRoots, wantMapRoots)
		}
		cat, err := got.nlPreviewCatalog()
		if err != nil {
			t.Fatalf("round %d: nlPreviewCatalog: %v", round+1, err)
		}
		if u, ok := cat.Unit("tank1"); !ok || u.Name != wantName {
			t.Fatalf("round %d: unit tank1 = %+v (ok=%v), want Name=%q", round+1, u, ok, wantName)
		}
	}
}

func TestNLScreenRestrictionEditorReloadRebindsScreenOnBack(t *testing.T) {
	t.Setenv(settings.EnvPath, filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := t.TempDir()
	writeLuaRootFixture(t, root,
		"return unit {\n\tunitname = \"TANK1\",\n\tname = \"Tank V1\",\n}\n",
		"piece base;\nCreate() { return 0; }\n",
	)
	opts := Options{
		Root:        root,
		Frontend:    "native",
		FrontendSet: true,
	}
	cs, err := openContent(opts)
	if err != nil {
		t.Fatalf("openContent: %v", err)
	}
	shell, err := newGameShell(opts, cs)
	if err != nil {
		cs.Close()
		t.Fatalf("newGameShell: %v", err)
	}
	cl, err := client.New(client.Options{Buffer: &frame.Buffer{}, Width: retailScreenW, Height: retailScreenH})
	if err != nil {
		cs.Close()
		t.Fatalf("client.New: %v", err)
	}
	host := &shellHost{shell: shell}
	t.Cleanup(func() {
		if host.shell != nil && host.shell.cs != nil {
			host.shell.cs.Close()
		}
	})

	prevTools := toolsScreenInst
	prevNL := nlScreenInst
	prevPending := pendingContentReload
	t.Cleanup(func() {
		toolsScreenInst = prevTools
		nlScreenInst = prevNL
		pendingContentReload = prevPending
	})

	nl := newNLScreen(func() *gameShell { return host.shell })
	nlScreenInst = nl
	tools := &toolsScreen{}
	toolsScreenInst = tools
	t.Cleanup(func() {
		nl.releasePreview(true)
		tools.release()
	})

	nl.bindShell(shell)
	nl.open = true
	if !nl.open || nl.bound != shell || nl.preview == nil {
		t.Fatalf("nlScreen open state: open=%v bound=%v preview=%v", nl.open, nl.bound, nl.preview)
	}
	_ = nl.stats.catalog(shell.cs)
	nl.stats.wait()
	if nl.stats.base == nil {
		t.Fatalf("initial nl.stats.base = nil (err=%v)", nl.stats.err)
	}
	if u, ok := nl.stats.base.Unit("tank1"); !ok || u.Name != "Tank V1" {
		t.Fatalf("initial stats unit = %+v (ok=%v), want Tank V1", u, ok)
	}

	// Open the restriction editor from nlScreen (nlScreen.open stays true underneath).
	nl.editRestrictions()
	for tools.loading != nil {
		tools.pollLoad()
	}
	if !tools.Active() || tools.restrict.route != unitViewerRestrictCard {
		t.Fatalf("tools restriction editor did not open cleanly: active=%v route=%v", tools.Active(), tools.restrict.route)
	}
	if !tools.restrict.setValue("tank1", 5) {
		t.Fatal("failed to cap tank1 in restriction editor")
	}

	// Modify units/tank1.lua and trigger Reload Content inside toolsScreen.
	writeModFixtureFile(t, root, "units/tank1.lua",
		"return unit {\n\tunitname = \"TANK1\",\n\tname = \"Tank V2\",\n}\n",
	)
	pendingContentReload = nil
	tools.triggerReload()
	if pendingContentReload == nil || !pendingContentReload.reloadSame {
		t.Fatalf("tools.triggerReload did not queue reloadSame: %+v", pendingContentReload)
	}
	req := *pendingContentReload
	pendingContentReload = nil
	host.reload(req, cl)
	if tools.reloadErr != nil || host.shell == shell {
		t.Fatalf("reload failed: shell=%v err=%v", host.shell, tools.reloadErr)
	}

	// nlScreen must stay open and be re-bound to the new shell, preview, and stats.
	if !nl.open || nl.closing {
		t.Fatalf("nlScreen unexpectedly closed/closing: open=%v closing=%v", nl.open, nl.closing)
	}
	if nl.bound != host.shell {
		t.Fatalf("nlScreen.bound = %p, want new shell %p", nl.bound, host.shell)
	}
	if nl.preview == nil {
		t.Fatal("nlScreen.preview = nil after reload (Draw would blank-screen on Back)")
	}
	if nl.statsCS != host.shell.cs {
		t.Fatalf("nlScreen.statsCS = %p, want new contentSet %p", nl.statsCS, host.shell.cs)
	}
	if nl.stats.base != nil {
		t.Fatal("nlScreen.stats.base still holds stale old catalog before recompile")
	}

	// Clicking Back in toolsScreen returns to live nlScreen with edited draft & fresh stats.
	tools.back()
	tools.release()
	if tools.Active() {
		t.Fatal("toolsScreen still active after Back")
	}
	if nl.draft.restrictions != "tank1=5" || !nl.touched["restrictions"] {
		t.Fatalf("Back lost restriction draft: draft=%q touched=%v", nl.draft.restrictions, nl.touched["restrictions"])
	}
	if got := nl.dirty(); got != 1 {
		t.Fatalf("nlScreen.dirty() = %d, want 1", got)
	}
	_ = nl.stats.catalog(host.shell.cs)
	nl.stats.wait()
	if nl.stats.base == nil {
		t.Fatalf("rebound nl.stats.base = nil (err=%v)", nl.stats.err)
	}
	if u, ok := nl.stats.base.Unit("tank1"); !ok || u.Name != "Tank V2" {
		t.Fatalf("rebound stats unit = %+v (ok=%v), want Tank V2", u, ok)
	}
}
