package main

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/gui"
	"github.com/nanolathe-gg/nanolathe/internal/mission"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
	"github.com/nanolathe-gg/nanolathe/internal/session"
)

func (f *nlFrontend) mapPreviewImage(g *gameShell, mapName string, w, h int) *ebiten.Image {
	if g == nil || mapName == "" || w < 4 || h < 4 || g.assets == nil || g.assets.pal == nil {
		return nil
	}
	if f.skirmish.mapPic != nil && strings.EqualFold(f.skirmish.mapPicName, mapName) && f.skirmish.mapPicW == w && f.skirmish.mapPicH == h {
		return f.skirmish.mapPic
	}
	d := g.mapDataFor(mapName)
	if d == nil || d.tnt == nil {
		return nil
	}
	canvas := retailMapPreviewCanvas(d.tnt, w, h)
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := canvas[y*w+x]
			if idx == 0 {
				rgba.SetRGBA(x, y, color.RGBA{6, 10, 6, 255})
				continue
			}
			c := g.assets.pal.Base[idx]
			rgba.SetRGBA(x, y, color.RGBA{c[0], c[1], c[2], 255})
		}
	}
	if f.skirmish.mapPic != nil {
		f.skirmish.mapPic.Deallocate()
	}
	f.skirmish.mapPic = ebiten.NewImageFromImage(rgba)
	f.skirmish.mapPicName = mapName
	f.skirmish.mapPicW, f.skirmish.mapPicH = w, h
	return f.skirmish.mapPic
}

func (f *nlFrontend) filteredMaps(g *gameShell) []int {
	if g == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(f.skirmish.mapFilter))
	out := make([]int, 0, len(g.maps))
	for i, name := range g.maps {
		label := name
		if i < len(g.mapLabels) && g.mapLabels[i] != "" {
			label = g.mapLabels[i]
		}
		if q == "" || strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(label), q) {
			out = append(out, i)
		}
	}
	return out
}

func (f *nlFrontend) openMapBrowser(g *gameShell) {
	f.skirmish.mapBrowser = true
	f.skirmish.mapFilter = ""
	if g != nil {
		g.syncMapIndex()
		f.skirmish.mapScroll.top = max(0, g.mapIdx-3)
	}
}

func (f *nlFrontend) drawSkirmishMapColumn(screen *ebiten.Image, g *gameShell, panel screenkit.Rect) {
	k := f.kit
	u := k.u()
	k.well(screen, panel, 1)
	if f.skirmish.mapBrowser {
		f.drawMapBrowser(screen, g, panel)
		return
	}

	df, bf := k.fonts.Display, k.fonts.Body
	pad := 22 * u
	x := panel.X + pad
	w := panel.W - 2*pad
	y := panel.Y + 20*u

	df.Draw(screen, "Battlefield", x, y+22*u, screenkit.Style{Size: 18 * u, Tracking: 0.08, Top: nlCream, Upper: true})
	y += 34 * u

	// Square map preview fitted to available space.
	btnRowH := 42 * u
	metaReserve := 156 * u
	previewSide := min(w, max(180*u, panel.H-(y-panel.Y)-metaReserve-btnRowH-24*u))
	previewRect := screenkit.Rect{X: x + (w-previewSide)/2, Y: y, W: previewSide, H: previewSide}
	f.drawInteractiveMapPreview(screen, g, previewRect)
	y = previewRect.Y + previewRect.H + 18*u

	// Map title, stats, and description.
	d := g.mapDataFor(g.setup.MapName)
	title := g.setup.MapName
	if title == "" {
		title = "No Map Selected"
	}
	var facts []string
	desc := ""
	if d != nil {
		if strings.TrimSpace(d.label) != "" {
			title = d.label
		}
		if strings.TrimSpace(d.size) != "" {
			facts = append(facts, strings.TrimSpace(d.size))
		} else if d.tnt != nil {
			facts = append(facts, fmt.Sprintf("%dx%d", d.tnt.Width/32, d.tnt.Height/32))
		}
		if d.ota != nil {
			if schema, err := mission.SelectNetworkSchema(d.ota, 2); err == nil && schema.StartPositions > 0 {
				facts = append(facts, fmt.Sprintf("%d starts", schema.StartPositions))
			}
			if d.ota.Global != nil {
				minW := d.ota.Global.IntValue("minwindspeed", 0)
				maxW := d.ota.Global.IntValue("maxwindspeed", 0)
				if maxW > 0 {
					facts = append(facts, fmt.Sprintf("Wind %d–%d", minW/100, maxW/100))
				}
				if tidal := d.ota.Global.IntValue("tidalstrength", 0); tidal > 0 {
					facts = append(facts, fmt.Sprintf("Tidal %d", tidal))
				}
			}
		}
		desc = strings.TrimSpace(d.description)
	}
	df.Draw(screen, title, x, y+18*u, fitStyle(df, title, screenkit.Style{Verbatim: true, Size: 22 * u, Tracking: 0.04, Top: nlCream}, w, 13*u))
	y += 26 * u
	if len(facts) > 0 {
		factLine := strings.Join(facts, "  ·  ")
		bf.Draw(screen, factLine, x, y+14*u, fitStyle(bf, factLine, screenkit.Style{Verbatim: true, Size: 12 * u, Top: nlKicker}, w, 9*u))
		y += 22 * u
	}
	if g.setupSeatRules().ChosenStarts() {
		hint := "Click the map to place a commander start; right-click a marker to reset."
		if f.skirmish.placeRow >= 0 && f.skirmish.placeRow < g.shownSkirmishRows() {
			hint = fmt.Sprintf("Placing Player %d — click any spot on the map preview.", f.skirmish.placeRow+1)
		}
		bf.Draw(screen, hint, x, y+14*u, fitStyle(bf, hint, screenkit.Style{Size: 11.5 * u, Top: nlGreenText}, w, 8.5*u))
		y += 22 * u
	}
	btnY := panel.Y + panel.H - pad - btnRowH
	if desc != "" && y+18*u < btnY {
		lines := bf.Wrap(desc, screenkit.Style{Size: 12 * u}, w)
		maxLines := max(1, int((btnY-y-8*u)/(18*u)))
		for i, line := range lines[:min(len(lines), maxLines)] {
			bf.Draw(screen, line, x, y+14*u+float64(i)*18*u, screenkit.Style{Verbatim: true, Size: 12 * u, Top: alphaC(nlBody, 0.85)})
		}
	}

	// Bottom buttons: Choose Map... and Generate Map...
	if g.mapGeneratorAvailable() {
		half := (w - 12*u) / 2
		k.button(screen, "sk-choose-map", screenkit.Rect{X: x, Y: btnY, W: half, H: btnRowH}, fmt.Sprintf("Choose Map (%d)", len(g.maps)), false, false, func() {
			g.playMenuCue("SmallButton")
			f.openMapBrowser(g)
		})
		k.button(screen, "sk-gen-map", screenkit.Rect{X: x + half + 12*u, Y: btnY, W: half, H: btnRowH}, "Generate Map...", false, false, func() {
			g.openMapGenerator()
		})
	} else {
		k.button(screen, "sk-choose-map", screenkit.Rect{X: x, Y: btnY, W: w, H: btnRowH}, fmt.Sprintf("Choose Map (%d)", len(g.maps)), false, false, func() {
			g.playMenuCue("SmallButton")
			f.openMapBrowser(g)
		})
	}
}

func (f *nlFrontend) drawInteractiveMapPreview(screen *ebiten.Image, g *gameShell, box screenkit.Rect) {
	k := f.kit
	u := k.u()
	bf := k.fonts.Body
	screenkit.Fill(screen, box, color.RGBA{6, 10, 6, 255})

	pxSize := max(64, min(512, int(box.W)))
	img := f.mapPreviewImage(g, g.setup.MapName, pxSize, pxSize)
	if img != nil {
		screenkit.Image(screen, img, box, 1, false)
	} else {
		bf.Draw(screen, "No map preview", box.X+box.W/2, box.Y+box.H/2+5*u, screenkit.Style{Size: 13 * u, Top: nlDim, Align: 1})
	}
	screenkit.Outline(screen, box, 1.5*u, color.RGBA{92, 104, 84, 255})

	d := g.mapDataFor(g.setup.MapName)
	projBox := gui.Rect{X: int32(box.X), Y: int32(box.Y), W: int32(box.W), H: int32(box.H)}
	inner, ew, eh, mapOK := placerProjection(d, projBox)
	if !mapOK {
		return
	}

	// Draw authored start positions from the OTA network schema.
	for i, sp := range mapStartPositions(d, max(2, g.shownSkirmishRows())) {
		sx, sy := placerScreen(inner, ew, eh, int32(sp.X), int32(sp.Z))
		screenkit.Disc(screen, float64(sx), float64(sy), 7*u, color.RGBA{0, 0, 0, 195})
		screenkit.Disc(screen, float64(sx), float64(sy), 5.5*u, color.RGBA{165, 162, 145, 225})
		bf.Draw(screen, strconv.Itoa(i+1), float64(sx), float64(sy)+3.5*u, screenkit.Style{Verbatim: true, Size: 9.5 * u, Top: color.RGBA{18, 18, 14, 255}, Align: 1})
	}

	if !g.setupSeatRules().ChosenStarts() {
		return
	}

	// Draw placed player starts and handle interactive left/right clicks.
	rows := g.placerRows()
	for _, row := range rows {
		st := g.setup.Players[row].Start
		if !st.Set {
			continue
		}
		sx, sy := placerScreen(inner, ew, eh, st.X, st.Z)
		swatch := nlPlayerSwatchColor(g, g.setup.Players[row].Color)
		r := 10 * u
		if f.skirmish.placeRow == row {
			screenkit.Ring(screen, float64(sx), float64(sy), r+3*u, 2*u, nlAmber)
		}
		screenkit.Disc(screen, float64(sx), float64(sy), r+1.5*u, color.RGBA{0, 0, 0, 230})
		screenkit.Disc(screen, float64(sx), float64(sy), r, swatch)
		ink := color.RGBA{255, 255, 255, 255}
		if int(swatch.R)+int(swatch.G)+int(swatch.B) > 480 {
			ink = color.RGBA{14, 16, 14, 255}
		}
		bf.Draw(screen, strconv.Itoa(row+1), float64(sx), float64(sy)+4.5*u, screenkit.Style{Verbatim: true, Size: 11 * u, Top: ink, Align: 1})
	}

	innerRect := screenkit.Rect{X: float64(inner.X), Y: float64(inner.Y), W: float64(inner.W), H: float64(inner.H)}
	k.hits.Add(screenkit.Region{
		ID:   "sk-map-canvas",
		Rect: innerRect,
		Click: func() {
			if len(rows) == 0 {
				return
			}
			target := f.skirmish.placeRow
			if target < 0 || g.retailControllers[target] == 0 {
				target = rows[0]
				for _, r := range rows {
					if !g.setup.Players[r].Start.Set {
						target = r
						break
					}
				}
			}
			mx, my := ebiten.CursorPosition()
			wx, wz := placerWorld(inner, ew, eh, int32(mx), int32(my))
			g.setup.Players[target].Start = session.StartPoint{Set: true, X: wx, Z: wz}
			f.skirmish.placeRow = g.nextUnplacedRow(rows, target)
			g.saveSettings()
			g.playMenuCue("SmallButton")
		},
		Right: func() {
			mx, my := ebiten.CursorPosition()
			hitRadius := int32(14 * u)
			for _, row := range rows {
				st := g.setup.Players[row].Start
				if !st.Set {
					continue
				}
				sx, sy := placerScreen(inner, ew, eh, st.X, st.Z)
				if placerAbs(int32(mx)-sx) <= hitRadius && placerAbs(int32(my)-sy) <= hitRadius {
					g.setup.Players[row].Start = session.StartPoint{}
					g.saveSettings()
					g.playMenuCue("SmallButton")
					return
				}
			}
		},
	})
}

func (f *nlFrontend) drawMapBrowser(screen *ebiten.Image, g *gameShell, panel screenkit.Rect) {
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body
	pad := 22 * u
	x := panel.X + pad
	w := panel.W - 2*pad
	y := panel.Y + 20*u

	df.Draw(screen, "Select Map", x, y+22*u, screenkit.Style{Size: 18 * u, Tracking: 0.08, Top: nlCream, Upper: true})
	y += 34 * u

	// Search input bar.
	searchRect := screenkit.Rect{X: x, Y: y, W: w, H: 38 * u}
	screenkit.Fill(screen, searchRect, color.RGBA{4, 8, 4, 240})
	screenkit.Outline(screen, searchRect, 1.5*u, nlAmber)
	queryText := f.skirmish.mapFilter
	queryTone := nlCream
	if queryText == "" {
		queryText = "Type to filter maps…"
		queryTone = nlDim
	} else if int(k.clock*2)%2 == 0 {
		queryText += "|"
	}
	bf.Draw(screen, queryText, searchRect.X+12*u, searchRect.Y+25*u, fitStyle(bf, queryText, screenkit.Style{Verbatim: true, Size: 13.5 * u, Top: queryTone}, w-80*u, 9*u))
	if f.skirmish.mapFilter != "" {
		clr := screenkit.Rect{X: searchRect.X + searchRect.W - 64*u, Y: searchRect.Y + 5*u, W: 58 * u, H: 28 * u}
		k.button(screen, "sk-map-clear", clr, "Clear", false, false, func() {
			f.skirmish.mapFilter = ""
			f.skirmish.mapScroll.top = 0
		})
	}
	y += 50 * u

	btnRowH := 42 * u
	btnY := panel.Y + panel.H - pad - btnRowH
	indices := f.filteredMaps(g)
	rowH := 40 * u
	listH := max(rowH, btnY-14*u-y)
	shown := max(1, min(len(indices), int(listH/rowH)))
	listW := w
	if len(indices) > shown {
		listW -= 50 * u
	}
	listRect := screenkit.Rect{X: x, Y: y, W: listW, H: float64(shown) * rowH}
	f.skirmish.mapScroll.layout(len(indices), shown, listRect)

	if len(indices) == 0 {
		bf.Draw(screen, "No maps match this filter.", x+8*u, y+28*u, screenkit.Style{Size: 13 * u, Top: nlDim})
	}
	for vis := 0; vis < shown && f.skirmish.mapScroll.top+vis < len(indices); vis++ {
		mapIdx := indices[f.skirmish.mapScroll.top+vis]
		name := g.maps[mapIdx]
		label := name
		if mapIdx < len(g.mapLabels) && g.mapLabels[mapIdx] != "" {
			label = g.mapLabels[mapIdx]
		}
		rr := screenkit.Rect{X: x, Y: y + float64(vis)*rowH, W: listW, H: rowH - 4*u}
		id := fmt.Sprintf("sk-map-row-%d", mapIdx)
		selected := strings.EqualFold(name, g.setup.MapName)
		hover := k.hits.HoverAmount(id)
		if selected {
			screenkit.HGradient(screen, rr, color.RGBA{42, 96, 46, 205}, color.RGBA{14, 26, 14, 110})
			screenkit.Outline(screen, rr, 1.5*u, nlAmber)
		} else {
			screenkit.Fill(screen, rr, color.RGBA{10, 14, 10, uint8(170 + 60*hover)})
			screenkit.Outline(screen, rr, u, color.RGBA{46, 54, 44, 190})
		}
		k.lamp(screen, rr.X+16*u, rr.Y+rr.H/2, 5*u, nlGreen, selected)
		ink := nlBody
		if selected {
			ink = nlCream
		}
		df.Draw(screen, label, rr.X+32*u, rr.Y+rr.H/2+6*u, fitStyle(df, label, screenkit.Style{Verbatim: true, Size: 14.5 * u, Top: ink}, listW-44*u, 9.5*u))
		chosenName := name
		k.hits.Add(screenkit.Region{
			ID:   id,
			Rect: rr,
			Click: func() {
				g.setSetupMap(chosenName)
				g.syncMapIndex()
				g.saveSettings()
				g.playMenuCue("SmallButton")
			},
		})
	}
	k.drawScrollbar(screen, "sk-maplist", &f.skirmish.mapScroll, listRect)

	if g.mapGeneratorAvailable() {
		half := (w - 12*u) / 2
		k.button(screen, "sk-map-done", screenkit.Rect{X: x, Y: btnY, W: half, H: btnRowH}, "Done", true, false, func() {
			f.skirmish.mapBrowser = false
			g.playMenuCue("SmallButton")
		})
		k.button(screen, "sk-map-gen2", screenkit.Rect{X: x + half + 12*u, Y: btnY, W: half, H: btnRowH}, "Generate Map...", false, false, func() {
			f.skirmish.mapBrowser = false
			g.openMapGenerator()
		})
	} else {
		k.button(screen, "sk-map-done", screenkit.Rect{X: x, Y: btnY, W: w, H: btnRowH}, "Done", true, false, func() {
			f.skirmish.mapBrowser = false
			g.playMenuCue("SmallButton")
		})
	}
}
