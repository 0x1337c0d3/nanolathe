package main

// Tools and the unit viewer are host presentation, independent of gameplay
// mode. They borrow immutable content, never a battle or its random streams
// (DESIGN_DEVELOPER_TOOLS §7).

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/gameplay"
	"github.com/nanolathe-gg/nanolathe/internal/input"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/ui"
)

var toolsScreenInst *toolsScreen

const unitViewerWidth, unitViewerHeight = 1200, 750

// frontendScreens keeps the host screens behind the existing full-window
// input boundary, including its release barrier on return to the retail menu.
type frontendScreens struct {
	settings  *nlScreen
	tools     *toolsScreen
	generator *mapgenScreen
	native    *nlFrontend
}

func (s *frontendScreens) Active() bool {
	return s.tools.Active() || s.generator.Active() || s.settings.Active() || s.native.Active()
}
func (s *frontendScreens) Update() {
	switch {
	case s.tools.Active():
		if s.native != nil {
			s.native.homePointerInit = false
		}
		s.tools.Update()
	case s.generator.Active():
		if s.native != nil {
			s.native.homePointerInit = false
		}
		s.generator.Update()
	case s.settings.Active():
		if s.native != nil {
			s.native.homePointerInit = false
		}
		s.settings.Update()
	case s.native.Active():
		s.native.Update()
	}
}
func (s *frontendScreens) Draw(dst *ebiten.Image) {
	switch {
	case s.tools.Active():
		s.tools.Draw(dst)
	case s.generator.Active():
		s.generator.Draw(dst)
	case s.settings.Active():
		s.settings.Draw(dst)
	case s.native.Active():
		s.native.Draw(dst)
	}
}
func (s *frontendScreens) OwnsPointer() bool {
	switch {
	case s.tools.Active(), s.generator.Active():
		return false
	case s.settings.Active():
		return s.settings.OwnsPointer()
	case s.native.Active():
		return s.native.OwnsPointer()
	default:
		return false
	}
}

// The unfinished viewer is an unadvertised main-menu preview. Keep its host
// shortcut out of ordinary widget quickkeys and the public keymap
// (DESIGN_DEVELOPER_TOOLS §7).
func (g *gameShell) openUnitViewerPreview(in *input.State) bool {
	if g == nil || g.frontend == nil || toolsScreenInst == nil || toolsScreenInst.Active() ||
		g.frontend.Mode != modeMenuMain || g.frontend.Panels.Len() != 1 || g.frontend.Panels.Modal() != nil ||
		in == nil || in.Kbd == nil || !in.Kbd.KeyHeld(input.KeyCtrl) || !in.Kbd.KeyDown(input.KeyU) ||
		in.Kbd.HasShift() || in.Kbd.KeyHeld(input.KeyAlt) {
		return false
	}
	p := g.activePanel()
	if p == nil || p.Window == nil || p.EditorCaptured() {
		return false
	}
	p.ResetPress()
	p.CancelScrollDrag()
	in.DiscardTokens(in.PendingTokens())
	toolsScreenInst.show(g)
	toolsScreenInst.openViewer()
	return true
}

type unitViewerLoad struct {
	entries  []unitViewerEntry
	tree     unitViewerTree
	features map[string]*content.FeatureDef
	names    map[string]unitViewerRestrictName
	keys     []string
	warnings []string
	err      error
}

type toolsScreen struct {
	open, closing, viewer  bool
	cs                     *contentSet
	contentName            string
	shell                  *gameShell
	panel                  *ui.Panel
	fonts                  screenkit.Fonts
	art                    *nlArt
	uiClock                float64
	tokens                 []input.Token
	canvas                 screenkit.Rect
	animationPaused        bool
	widgetHeld             bool
	action                 string
	weapon                 int
	severity               int  // index into unitViewerSeverities
	speed                  int  // index into unitViewerSpeeds; kept across units
	power                  int8 // explicit On/Off choice: 0 none, +1 on, -1 off
	features               map[string]*content.FeatureDef
	last                   time.Time
	loading                chan unitViewerLoad
	loadErr                error
	loadErrScroll          int
	loadErrMaxScroll       int
	warnings               []string
	reloading              bool
	reloadErr              error
	reloadErrScroll        int
	reloadErrMaxScroll     int
	reloadErrOK            screenkit.Rect
	reloadErrPressed       bool
	entries, filtered      []unitViewerEntry
	selected               *content.UnitDef
	query                  string
	searchFocus, selectAll bool
	top, visible           int
	listRect, viewRect     screenkit.Rect
	infoRect               screenkit.Rect
	scale                  float64
	yaw, pitch, zoom       float64
	spinning, dragging     bool
	dragX, dragY           float64
	model                  unitViewerModel
	tree                   unitViewerTree
	histBack, histForward  []*content.UnitDef
	workCache              map[unitViewerWorkKey]unitViewerWork // lookup only
	pics                   unitViewerPictures
	picsPending            int // pictures the last Draw requested that were still decoding
	infoTab                int
	infoRows               []unitViewerRow
	infoLanguage           string // language used to lay out the retained rows
	altHeld, shiftHeld     bool
	pointerX, pointerY     float64 // logical pointer, for link hover
	linkPress              *content.UnitDef
	restrict               unitViewerRestrict // the restriction editor (unit_viewer_restrict.go)
	// field is the Death and Wreck field (unit_viewer_field.go). It stages
	// its battles with the shell's options and gameplay mode and draws them
	// with the player's presentation choices; it writes no settings.
	field         unitViewerField
	opts          Options
	fieldGameplay gameplay.Mode
	fieldRender   nlRender
}

func (s *toolsScreen) Active() bool { return s != nil && s.open }

func (s *toolsScreen) show(g *gameShell) {
	s.release()
	s.open, s.closing, s.viewer = true, false, false
	s.cs = g.cs
	s.opts, s.fieldGameplay = g.opts, g.gameplay.Normalize()
	s.fieldRender = unitViewerFieldRender(g.presentation, g.display)
	s.model.walkEnabled, s.model.walkSmooth = !s.fieldRender.classic, !s.fieldRender.classic
	s.contentName = "Total Annihilation"
	if g.cs != nil && g.cs.mod != nil {
		s.contentName = g.cs.mod.Name
	} else if g.cs != nil && g.cs.manualRoots {
		s.contentName = "Custom content"
	}
	s.last = time.Time{}
	s.action, s.weapon, s.animationPaused = "Idle", 1, false
	s.severity, s.power, s.speed = 0, 0, 0
	// Ctrl+U edits the running content's saved set, names it lacks included,
	// so Apply keeps them in the file (DESIGN_MODS_MUTATORS §15.9).
	s.restrict = unitViewerRestrict{route: unitViewerRestrictMenu, host: g, draft: g.restrictions.readable, saved: g.restrictions.readable}
	s.initializeRetail(g)
	s.query, s.top = "", 0
	s.searchFocus, s.selectAll, s.spinning = true, false, true
	s.resetView()
	g.playMenuCue("BigButton")
}

func (s *toolsScreen) openViewer() {
	s.viewer, s.searchFocus, s.dragging = true, true, false
	s.buildPanel()
	if s.entries != nil || s.loading != nil || s.loadErr != nil {
		return
	}
	// The content cannot change until this screen closes. Closing joins the
	// worker before the host may unmount it; only plain catalog data crosses.
	ch, cs := make(chan unitViewerLoad, 1), s.cs
	s.loading = ch
	go func() {
		cat, err := cs.nlPreviewCatalog()
		entries := unitViewerEntries(cat)
		var features map[string]*content.FeatureDef
		var warnings []string
		if cat != nil {
			features = cat.Features
			warnings = cat.Warnings
		}
		names, keys := unitViewerRestrictNames(cat, entries)
		ch <- unitViewerLoad{entries: entries, tree: unitViewerBuildTree(cat, entries), features: features, names: names, keys: keys, warnings: warnings, err: err}
	}()
}

func (s *toolsScreen) pollLoad() {
	if s.loading == nil {
		return
	}
	select {
	case result := <-s.loading:
		s.loading = nil
		s.entries, s.tree, s.loadErr = result.entries, result.tree, result.err
		s.loadErrScroll, s.loadErrMaxScroll = 0, 0
		s.warnings = result.warnings
		s.features = result.features
		s.model.features = s.features
		s.restrict.names, s.restrict.keys = result.names, result.keys
		s.filter()
	default:
	}
}

func (s *toolsScreen) release() {
	if s == nil {
		return
	}
	if s.loading != nil {
		<-s.loading
		s.loading = nil
	}
	// The field's staging reads the content too; join it before the host
	// may unmount it.
	s.field.release(s.cs)
	s.model.release()
	// The picture worker reads the content's archives; join it before the
	// host may unmount them.
	s.pics.release()
	s.entries, s.filtered, s.selected, s.cs, s.features = nil, nil, nil, nil, nil
	s.tree, s.histBack, s.histForward, s.workCache = unitViewerTree{}, nil, nil, nil
	s.infoRows, s.linkPress = nil, nil
	s.loadErr, s.open, s.closing = nil, false, false
	s.loadErrScroll, s.loadErrMaxScroll = 0, 0
	s.warnings = nil
	s.reloading, s.reloadErr, s.reloadErrScroll, s.reloadErrMaxScroll, s.reloadErrPressed = false, nil, 0, 0, false
	s.reloadErrOK = screenkit.Rect{}
	s.shell, s.panel, s.art = nil, nil, nil
	s.fonts, s.uiClock = screenkit.Fonts{}, 0
	s.tokens = nil
	s.restrict = unitViewerRestrict{}
}

func (s *toolsScreen) back() {
	s.dragging = false
	s.closing = true
	s.leaveRestrictions()
}

func (s *toolsScreen) resetView() {
	s.yaw, s.pitch, s.zoom = 40960, 8192, 1
	s.dragging = false
}

func (s *toolsScreen) filter() {
	defer s.refreshLists()
	s.filtered = filterUnitViewerEntries(s.entries, s.query)
	if s.restrict.only {
		s.filtered = s.restrict.keep(s.filtered)
	}
	s.top = 0
	for _, e := range s.filtered {
		if e.Def == s.selected {
			s.revealSelection()
			return
		}
	}
	// The search's first match replaces an excluded selection, which Back
	// can still return to; no match clears the preview.
	if len(s.filtered) > 0 {
		s.visit(s.filtered[0].Def)
	} else {
		s.selectUnit(nil)
	}
}

func (s *toolsScreen) selectUnit(def *content.UnitDef) {
	if s.selected == def {
		return
	}
	s.selected = def
	s.model.selectUnit()
	s.model.features = s.features
	s.model.builds, s.model.hidden = s.tree.builds[def], s.tree.hidden
	s.model.speed = unitViewerSpeeds[s.speed]
	s.action, s.weapon, s.animationPaused = "Idle", 1, false
	s.severity, s.power = 0, 0
	s.refreshInfo()
	s.refreshControls()
	s.resetView()
}

func (s *toolsScreen) selectionIndex() int {
	for i, e := range s.filtered {
		if e.Def == s.selected {
			return i
		}
	}
	return -1
}

func (s *toolsScreen) revealSelection() {
	i := s.selectionIndex()
	if i < 0 {
		return
	}
	if s.panel != nil {
		s.panel.SetListSelection("UNITS", i, max(1, s.visible))
	}
	n := max(1, s.visible)
	if i < s.top {
		s.top = i
	} else if i >= s.top+n {
		s.top = i - n + 1
	}
}

func (s *toolsScreen) moveSelection(delta int) {
	if len(s.filtered) == 0 {
		return
	}
	i := max(0, min(len(s.filtered)-1, s.selectionIndex()+delta))
	s.visit(s.filtered[i].Def)
	s.revealSelection()
}

func (s *toolsScreen) Update() {
	now := time.Now()
	dt := 0.0
	if !s.last.IsZero() {
		dt = max(0, min(0.1, now.Sub(s.last).Seconds()))
	}
	s.last = now
	s.pollLoad()
	s.field.poll()
	in := screenkit.ReadInput()
	shortcut := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	s.altHeld = ebiten.IsKeyPressed(ebiten.KeyAlt)
	s.shiftHeld = ebiten.IsKeyPressed(ebiten.KeyShift)
	s.updateInput(in, ebiten.AppendInputChars(nil), shortcut, dt)
}

func (s *toolsScreen) updateInput(in screenkit.Input, typed []rune, shortcut bool, dt float64) {
	if s.closing {
		if !in.Held && s.loading == nil {
			s.release()
		}
		return
	}
	if s.scale > 0 {
		in.X = (in.X - s.canvas.X) / s.scale
		in.Y = (in.Y - s.canvas.Y) / s.scale
	}
	if s.reloadErr != nil {
		if in.KeyPressed(ebiten.KeyEscape) || (in.KeyPressed(ebiten.KeyEnter) && !s.altHeld) {
			s.reloadErr, s.reloadErrScroll, s.reloadErrPressed = nil, 0, false
			return
		}
		switch {
		case in.KeyPressed(ebiten.KeyArrowUp):
			s.reloadErrScroll = max(0, s.reloadErrScroll-1)
		case in.KeyPressed(ebiten.KeyArrowDown):
			s.reloadErrScroll = min(s.reloadErrMaxScroll, s.reloadErrScroll+1)
		case in.KeyPressed(ebiten.KeyPageUp):
			s.reloadErrScroll = max(0, s.reloadErrScroll-5)
		case in.KeyPressed(ebiten.KeyPageDown):
			s.reloadErrScroll = min(s.reloadErrMaxScroll, s.reloadErrScroll+5)
		}
		if in.WheelY != 0 {
			s.reloadErrScroll = max(0, min(s.reloadErrMaxScroll, s.reloadErrScroll-int(in.WheelY)))
		}
		okRect := s.reloadErrOK
		if okRect.W <= 0 {
			_, _, okRect = s.reloadErrorModalGeometry(s.reloadErr.Error())
		}
		if in.Pressed && okRect.Contains(in.X, in.Y) {
			s.reloadErrPressed = true
		}
		if in.Released {
			if s.reloadErrPressed && okRect.Contains(in.X, in.Y) {
				s.reloadErr, s.reloadErrScroll, s.reloadErrPressed = nil, 0, false
				return
			}
			s.reloadErrPressed = false
		}
		return
	}
	if in.KeyPressed(ebiten.KeyEscape) {
		s.back()
		return
	}
	s.uiClock += max(0, dt)
	if s.viewer && !s.reloading && ((shortcut && in.KeyPressed(ebiten.KeyR)) || in.KeyPressed(ebiten.KeyF5)) {
		s.triggerReload()
		return
	}
	p := s.panel
	for _, pair := range []struct {
		from ebiten.Key
		to   input.Key
	}{{ebiten.KeyEnter, input.KeyEnter}, {ebiten.KeyTab, input.KeyTab}} {
		if in.KeyPressed(pair.from) {
			s.tokens = append(s.tokens, input.Token{Kind: input.TokenEdit, Key: pair.to})
		}
	}
	if !s.viewer {
		s.serviceWidgets(in.X, in.Y, in.Down, in.Pressed, in.Released, dt)
		return
	}
	if shortcut && in.KeyPressed(ebiten.KeyF) && p != nil {
		p.FocusEditor(p.Index("SEARCH"))
		s.selectAll = true
	}
	if p != nil {
		s.searchFocus = p.EditorCaptured()
	}
	if s.searchFocus && shortcut && in.KeyPressed(ebiten.KeyA) {
		s.selectAll = true
	}
	s.pointerX, s.pointerY = in.X, in.Y
	// History keys never reach the editor or the orbit: Alt+Left/Right always,
	// and Backspace while the search is not being edited.
	historyBack := (s.altHeld && in.KeyPressed(ebiten.KeyArrowLeft)) || (!s.searchFocus && in.KeyPressed(ebiten.KeyBackspace))
	historyForward := s.altHeld && in.KeyPressed(ebiten.KeyArrowRight)
	if in.Pressed {
		s.linkPress = s.infoLinkAt(in.X, in.Y)
	}
	if in.Pressed && s.viewRect.Contains(in.X, in.Y) {
		s.dragging, s.searchFocus = true, false
		if p != nil {
			p.SetFocus(-1)
		}
		s.dragX, s.dragY = in.X, in.Y
	}
	if s.dragging {
		if in.Down {
			s.yaw = math.Mod(s.yaw+(in.X-s.dragX)*90+65536, 65536)
			s.pitch = math.Mod(s.pitch+(in.Y-s.dragY)*90+65536, 65536)
			s.dragX, s.dragY = in.X, in.Y
		} else {
			s.dragging = false
		}
	}
	if in.WheelY != 0 {
		switch {
		case s.loadErr != nil && s.viewRect.Contains(in.X, in.Y):
			s.loadErrScroll = max(0, min(s.loadErrMaxScroll, s.loadErrScroll-int(in.WheelY)))
		case s.viewRect.Contains(in.X, in.Y):
			s.changeZoom(in.WheelY)
		case unitViewerRestrictStepper.Contains(in.X, in.Y):
			s.wheelRestrict(in.WheelY)
		case p != nil && s.listRect.Contains(in.X, in.Y):
			p.ScrollTextListAt(p.Index("UNITS"), float32(-in.WheelY*3))
		case p != nil && s.infoRect.Contains(in.X, in.Y):
			p.ScrollTextListAt(p.Index("INFO"), float32(-in.WheelY*3))
		}
	}
	if in.KeyPressed(ebiten.KeyArrowDown) {
		s.moveSelection(1)
	}
	if in.KeyPressed(ebiten.KeyArrowUp) {
		s.moveSelection(-1)
	}
	if in.KeyPressed(ebiten.KeyPageDown) {
		s.moveSelection(max(1, s.visible))
	}
	if in.KeyPressed(ebiten.KeyPageUp) {
		s.moveSelection(-max(1, s.visible))
	}
	if s.searchFocus && p != nil && s.selectAll && (len(typed) > 0 || in.KeyPressed(ebiten.KeyBackspace) || in.KeyPressed(ebiten.KeyDelete)) {
		p.SetText("SEARCH", "")
		p.FocusEditor(p.Index("SEARCH"))
		s.selectAll = false
	}
	if !shortcut {
		for _, r := range typed {
			if !s.searchFocus && r == ' ' {
				continue // Space belongs to the viewer's rotate shortcut.
			}
			s.tokens = append(s.tokens, input.Token{Kind: input.TokenText, Rune: r})
		}
	}
	for _, pair := range []struct {
		from ebiten.Key
		to   input.Key
	}{{ebiten.KeyBackspace, input.KeyBackspace}, {ebiten.KeyDelete, input.KeyDelete}, {ebiten.KeyHome, input.KeyHome}, {ebiten.KeyEnd, input.KeyEnd}, {ebiten.KeyArrowLeft, input.KeyLeft}, {ebiten.KeyArrowRight, input.KeyRight}} {
		if (!s.searchFocus || s.altHeld) && (pair.from == ebiten.KeyArrowLeft || pair.from == ebiten.KeyArrowRight) {
			continue // Orbit and history shortcuts must not also move native widget focus.
		}
		if !s.searchFocus && pair.from == ebiten.KeyBackspace {
			continue // Backspace outside the search is History back.
		}
		if in.KeyPressed(pair.from) {
			s.tokens = append(s.tokens, input.Token{Kind: input.TokenEdit, Key: pair.to})
		}
	}
	if !s.searchFocus {
		if in.KeyPressed(ebiten.KeySpace) {
			s.spinning = !s.spinning
		}
		if in.KeyPressed(ebiten.KeyR) {
			s.resetView()
		}
		if !s.altHeld && in.KeyPressed(ebiten.KeyArrowLeft) {
			s.yaw -= 2048
		}
		if !s.altHeld && in.KeyPressed(ebiten.KeyArrowRight) {
			s.yaw += 2048
		}
		if in.KeyPressed(ebiten.KeyEqual) {
			s.changeZoom(1)
		}
		if in.KeyPressed(ebiten.KeyMinus) {
			s.changeZoom(-1)
		}
	}
	wasViewer := s.viewer
	s.serviceWidgets(in.X, in.Y, in.Down, in.Pressed, in.Released, dt)
	if wasViewer != s.viewer || s.closing {
		return
	}
	if in.Released {
		// A build-tree link follows a press and release on the same entry,
		// measured in the same rows the column paints.
		if link := s.infoLinkAt(in.X, in.Y); link != nil && link == s.linkPress {
			s.navigate(link)
			s.refreshControls()
		}
		s.linkPress = nil
	}
	switch {
	case historyBack:
		s.goBack()
	case historyForward:
		s.goForward()
	}
	if s.spinning && !s.dragging {
		s.yaw += dt * 65536 / 18
	}
	s.yaw = math.Mod(s.yaw+65536, 65536)
	if !s.animationPaused {
		s.model.updateAnimation(dt)
	}
	// The field steps in Draw, which renders it; Pause holds it there too.
	s.syncField()
	if !s.animationPaused {
		s.field.dt += max(0, dt)
	}
}

func (s *toolsScreen) changeZoom(steps float64) {
	s.zoom = max(0.35, min(3, s.zoom*math.Pow(1.12, max(-20, min(20, steps)))))
}

func (s *toolsScreen) reloadHost() *gameShell {
	if s == nil {
		return nil
	}
	if s.restrict.host != nil {
		return s.restrict.host
	}
	return s.shell
}

func (s *toolsScreen) canReload() (bool, string) {
	return s.reloadHost().canReloadContent()
}

func (s *toolsScreen) haltWorkersForReload() {
	if s == nil {
		return
	}
	if s.loading != nil {
		<-s.loading
		s.loading = nil
	}
	s.field.release(s.cs)
	s.pics.release()
}

func (s *toolsScreen) triggerReload() {
	if s == nil || !s.viewer || s.reloading {
		return
	}
	if ok, reason := s.canReload(); !ok {
		s.reloadErr = fmt.Errorf("nanolathe: content reload unavailable: %s", reason)
		s.reloadErrScroll = 0
		return
	}
	if pendingContentReload != nil {
		return
	}
	s.reloading = true
	s.refreshControls()
	pendingContentReload = &contentReloadRequest{
		reloadSame: true,
		onComplete: s.onContentReloaded,
	}
}

func (s *toolsScreen) onContentReloaded(newShell *gameShell, err error) {
	if s == nil {
		return
	}
	s.reloading = false
	if err != nil {
		s.reloadErr = err
		s.reloadErrScroll = 0
		s.refreshControls()
		return
	}
	if newShell == nil || newShell.cs == nil {
		return
	}
	prevKey := ""
	if s.selected != nil {
		prevKey = s.selected.CanonicalKey
		if prevKey == "" {
			prevKey = content.CanonicalKey(s.selected.UnitName)
		}
	}
	prevAction, prevWeapon, prevSeverity := s.action, s.weapon, s.severity
	prevSpeed, prevPower, prevPaused := s.speed, s.power, s.animationPaused
	prevBack := make([]string, 0, len(s.histBack))
	for _, d := range s.histBack {
		if d != nil {
			k := d.CanonicalKey
			if k == "" {
				k = content.CanonicalKey(d.UnitName)
			}
			prevBack = append(prevBack, k)
		}
	}
	prevFwd := make([]string, 0, len(s.histForward))
	for _, d := range s.histForward {
		if d != nil {
			k := d.CanonicalKey
			if k == "" {
				k = content.CanonicalKey(d.UnitName)
			}
			prevFwd = append(prevFwd, k)
		}
	}

	s.haltWorkersForReload()
	s.model.release()
	s.workCache = nil

	s.cs = newShell.cs
	s.opts, s.fieldGameplay = newShell.opts, newShell.gameplay.Normalize()
	s.fieldRender = unitViewerFieldRender(newShell.presentation, newShell.display)
	s.model.walkEnabled, s.model.walkSmooth = !s.fieldRender.classic, !s.fieldRender.classic
	s.restrict.host = newShell
	if s.shell != nil {
		s.shell.cs = newShell.cs
		if newShell.assets != nil {
			s.shell.assets = newShell.assets
			s.shell.font = newShell.assets.font
		}
	}
	s.contentName = "Total Annihilation"
	if newShell.cs.mod != nil {
		s.contentName = newShell.cs.mod.Name
	} else if newShell.cs.manualRoots {
		s.contentName = "Custom content"
	}

	cat, catErr := newShell.cs.nlPreviewCatalog()
	entries := unitViewerEntries(cat)
	var features map[string]*content.FeatureDef
	var warnings []string
	if cat != nil {
		features = cat.Features
		warnings = cat.Warnings
	}
	names, keys := unitViewerRestrictNames(cat, entries)
	s.entries, s.tree, s.loadErr = entries, unitViewerBuildTree(cat, entries), catErr
	s.loadErrScroll, s.loadErrMaxScroll = 0, 0
	s.warnings = warnings
	s.features = features
	s.model.features = s.features
	s.restrict.names, s.restrict.keys = names, keys
	s.reloadErr = nil

	byKey := make(map[string]*content.UnitDef, len(entries))
	for _, e := range entries {
		if e.Def == nil {
			continue
		}
		k := e.Key
		if k == "" {
			k = content.CanonicalKey(e.Def.UnitName)
		}
		if _, exists := byKey[k]; !exists {
			byKey[k] = e.Def
		}
	}
	s.histBack = s.histBack[:0]
	for _, k := range prevBack {
		if d := byKey[k]; d != nil {
			s.histBack = append(s.histBack, d)
		}
	}
	s.histForward = s.histForward[:0]
	for _, k := range prevFwd {
		if d := byKey[k]; d != nil {
			s.histForward = append(s.histForward, d)
		}
	}

	s.selected = nil
	s.filtered = filterUnitViewerEntries(s.entries, s.query)
	if s.restrict.only {
		s.filtered = s.restrict.keep(s.filtered)
	}
	s.top = 0
	var restored *content.UnitDef
	if prevKey != "" {
		for _, e := range s.filtered {
			k := e.Key
			if k == "" && e.Def != nil {
				k = content.CanonicalKey(e.Def.UnitName)
			}
			if k == prevKey {
				restored = e.Def
				break
			}
		}
	}
	if restored == nil && len(s.filtered) > 0 {
		restored = s.filtered[0].Def
	}
	s.selectUnit(restored)
	if restored != nil && restored == byKey[prevKey] {
		s.weapon = prevWeapon
		s.speed, s.severity, s.power, s.animationPaused = prevSpeed, prevSeverity, prevPower, prevPaused
		s.model.severity, s.model.power = unitViewerSeverities[s.severity], s.power
		s.model.setSpeed(unitViewerSpeeds[s.speed])
		s.chooseAnimation(prevAction)
		s.animationPaused = prevPaused
	}
	s.refreshLists()
	s.revealSelection()
	s.refreshControls()
}

func (s *toolsScreen) unitScriptWarnings(def *content.UnitDef) []string {
	if s == nil || def == nil || len(s.warnings) == 0 {
		return nil
	}
	provPath := strings.ToLower(strings.TrimSpace(def.ScriptProvenance.LogicalPath))
	key := strings.ToLower(content.CanonicalKey(def.UnitName))
	bosPath := "scripts/" + key + ".bos"
	cobPath := "scripts/" + key + ".cob"
	var out []string
	for _, w := range s.warnings {
		lw := strings.ToLower(w)
		if (provPath != "" && strings.Contains(lw, provPath)) ||
			(key != "" && (strings.Contains(lw, bosPath) || strings.Contains(lw, cobPath))) {
			out = append(out, w)
		}
	}
	return out
}

func unitViewerName(def *content.UnitDef) string {
	if name := strings.TrimSpace(def.Name); name != "" {
		return name
	}
	return def.UnitName
}
