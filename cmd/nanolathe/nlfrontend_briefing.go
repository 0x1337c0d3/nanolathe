package main

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/mission"
	"github.com/nanolathe-gg/nanolathe/internal/platform/screenkit"
)

type nlBriefingState struct {
	textScroll nlScrollList

	wrappedKey   string
	wrappedWidth int
	wrappedLines []nlBriefLine

	planetFrames map[*formats.GAFFrame]*ebiten.Image
}

type nlBriefSpan struct {
	text  string
	entry int // 0 plain, 1 green (&G), 2 amber (&Y), 3 red (&R)
}

type nlBriefLine struct {
	spans []nlBriefSpan
}

func (f *nlFrontend) clearBriefingArt() {
	if f == nil {
		return
	}
	for _, img := range f.briefing.planetFrames {
		if img != nil {
			img.Deallocate()
		}
	}
	f.briefing.planetFrames = nil
	f.briefing.wrappedKey = ""
}

func (f *nlFrontend) briefingFrameImage(g *gameShell, frame *formats.GAFFrame) *ebiten.Image {
	if frame == nil || g == nil || g.assets == nil || g.assets.pal == nil {
		return nil
	}
	if f.briefing.planetFrames == nil {
		f.briefing.planetFrames = make(map[*formats.GAFFrame]*ebiten.Image)
	}
	if img, ok := f.briefing.planetFrames[frame]; ok {
		return img
	}
	rgba := nlGAFImage(frame, g.assets.pal)
	if rgba == nil {
		return nil
	}
	img := ebiten.NewImageFromImage(rgba)
	f.briefing.planetFrames[frame] = img
	return img
}

// parseBriefingSpans parses TA's `&X...&` highlight runs (`&G`, `&Y`, `&R`) into
// clean styled spans with no raw control markers left in the text.
func parseBriefingSpans(src string) []nlBriefSpan {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	if cut := strings.IndexByte(src, 0); cut >= 0 {
		src = src[:cut]
	}
	if cut := strings.IndexByte(src, 0xFF); cut >= 0 {
		src = src[:cut]
	}
	var spans []nlBriefSpan
	var buf strings.Builder
	entry := 0
	open := false
	flush := func() {
		if buf.Len() > 0 {
			spans = append(spans, nlBriefSpan{text: buf.String(), entry: entry})
			buf.Reset()
		}
	}
	for i := 0; i < len(src); i++ {
		if src[i] == '&' {
			flush()
			if !open {
				letter := byte(0)
				if i+1 < len(src) {
					letter = src[i+1]
					i++
				}
				entry = briefingRunColorEntry(letter)
				open = true
			} else {
				entry = 0
				open = false
			}
			continue
		}
		buf.WriteByte(src[i])
	}
	flush()
	return spans
}

func wrapBriefingText(bf *screenkit.Font, st screenkit.Style, raw string, maxW float64) []nlBriefLine {
	paragraphs := strings.Split(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"), "\n")
	var lines []nlBriefLine
	spaceW := bf.Measure(" ", st)
	for _, para := range paragraphs {
		if strings.TrimSpace(para) == "" {
			lines = append(lines, nlBriefLine{})
			continue
		}
		spans := parseBriefingSpans(para)
		var cur []nlBriefSpan
		curW := 0.0
		appendWord := func(word string, entry int, glue bool) {
			ww := bf.Measure(word, st)
			sepW := spaceW
			sep := " "
			if glue {
				sepW, sep = 0, ""
			}
			need := ww
			if len(cur) > 0 {
				need += sepW
			}
			if len(cur) > 0 && curW+need > maxW {
				lines = append(lines, nlBriefLine{spans: cur})
				cur = nil
				curW = 0
			}
			if len(cur) > 0 {
				last := &cur[len(cur)-1]
				if last.entry == entry {
					last.text += sep + word
				} else {
					cur = append(cur, nlBriefSpan{text: sep + word, entry: entry})
				}
				curW += sepW + ww
			} else {
				cur = append(cur, nlBriefSpan{text: word, entry: entry})
				curW = ww
			}
		}
		prevEndedSpace := true
		for _, sp := range spans {
			if sp.text == "" {
				continue
			}
			startsSpace := sp.text[0] == ' ' || sp.text[0] == '\t'
			endsSpace := sp.text[len(sp.text)-1] == ' ' || sp.text[len(sp.text)-1] == '\t'
			words := strings.Fields(sp.text)
			for wi, w := range words {
				glue := wi == 0 && !startsSpace && !prevEndedSpace
				appendWord(w, sp.entry, glue)
			}
			prevEndedSpace = endsSpace
		}
		if len(cur) > 0 {
			lines = append(lines, nlBriefLine{spans: cur})
		}
	}
	return lines
}

func nlBriefSpanColor(entry int) color.RGBA {
	switch entry {
	case 1:
		return nlGreenText
	case 2:
		return nlAmber
	case 3:
		return color.RGBA{255, 134, 114, 255}
	default:
		return nlBody
	}
}

func (f *nlFrontend) updateBriefing(g *gameShell, in screenkit.Input) {
	if g.briefing == nil {
		g.openFrontendCampaign()
		return
	}
	f.wheel += in.WheelY
	if !f.briefing.textScroll.wheel(&f.wheel, in.X, in.Y) {
		f.wheel = 0
	}
	enter := (in.KeyPressed(ebiten.KeyEnter) || in.KeyPressed(ebiten.KeyNumpadEnter)) && !ebiten.IsKeyPressed(ebiten.KeyAlt)
	switch {
	case in.KeyPressed(ebiten.KeyEscape):
		g.dispatchBriefing(BriefingActionPrev)
	case in.KeyPressed(ebiten.KeyArrowUp):
		f.briefing.textScroll.scroll(f.briefing.textScroll.top - 1)
	case in.KeyPressed(ebiten.KeyArrowDown):
		f.briefing.textScroll.scroll(f.briefing.textScroll.top + 1)
	case in.KeyPressed(ebiten.KeySpace) || in.KeyPressed(ebiten.KeyPageDown):
		step := max(1, f.briefing.textScroll.shown-1)
		if f.briefing.textScroll.top+f.briefing.textScroll.shown >= f.briefing.textScroll.rows {
			f.briefing.textScroll.scroll(0)
		} else {
			f.briefing.textScroll.scroll(f.briefing.textScroll.top + step)
		}
	case enter:
		g.dispatchBriefing(BriefingActionStart)
	}
}

func (f *nlFrontend) drawBriefing(screen *ebiten.Image, g *gameShell, dt float64) {
	b := g.briefing
	if b == nil {
		return
	}
	k := f.kit
	u := k.u()
	df, bf := k.fonts.Display, k.fonts.Body
	b.Update(g.briefingNowMS, briefingPresentationTick(g.briefingNowMS))

	f.drawLiveBackdrop(screen, g, dt, 145)
	w, h := k.w(), k.h()

	// Top header bar (matching Campaign & Skirmish Setup).
	hx := 56 * u
	hx += drawNLWordmark(screen, k.fonts, k.art, g, hx, 22*u, u) + 18*u
	df.Draw(screen, "Mission Briefing", hx, 58*u, screenkit.Style{Size: 22 * u, Tracking: 0.1, Top: nlCream, Upper: true, Shadow: 0.08})

	launchW, backW, bh := 224*u, 120*u, 44*u
	lxBtn := w - 56*u - launchW
	bxBtn := lxBtn - 14*u - backW
	k.button(screen, "brief-launch", screenkit.Rect{X: lxBtn, Y: 24 * u, W: launchW, H: bh}, "Launch Mission", true, true, func() {
		g.dispatchBriefing(BriefingActionStart)
	})
	k.button(screen, "brief-back", screenkit.Rect{X: bxBtn, Y: 24 * u, W: backW, H: bh}, "Back", false, false, func() {
		g.dispatchBriefing(BriefingActionPrev)
	})

	var campName, msnName, planetLabel, gravityLabel string
	if g.campaignIdx >= 0 && g.campaignIdx < len(g.campaignOptions) {
		camp := g.campaignOptions[g.campaignIdx]
		campName = camp.Name
		if g.missionIdx >= 0 && g.missionIdx < len(camp.Missions) {
			msnName = camp.Missions[g.missionIdx].Name
		}
	}
	if b.mission != nil {
		if msnName == "" {
			msnName = b.mission.CampaignMissionName
		}
		if b.mission.OTA != nil && b.mission.OTA.Global != nil {
			globals := mission.DecodeMissionGlobals(b.mission.OTA.Global)
			planetLabel = strings.TrimSpace(globals.Planet)
			if globals.Gravity > 0 {
				gravityLabel = fmt.Sprintf("%.1f G", float64(globals.Gravity)/112.0)
			}
		}
		if planetLabel == "" {
			planetLabel = b.mission.TerrainKey
		}
	}
	sub := strings.TrimSpace(campName)
	if msnName != "" {
		if sub != "" {
			sub += "  /  " + msnName
		} else {
			sub = msnName
		}
	}
	sub += "  /  " + g.sideLabel(g.missionSide) + "  /  " + nlDifficultyLabel(g.missionDifficulty())
	bf.Draw(screen, sub, 60*u, 96*u, screenkit.Style{Verbatim: true, Size: 12.5 * u, Top: nlKicker, Shadow: 0.12})

	bodyY := 118 * u
	bodyH := h - bodyY - 46*u
	leftW := (w - 112*u - 20*u) * 0.63
	rightW := w - 112*u - 20*u - leftW

	textWell := screenkit.Rect{X: 56 * u, Y: bodyY, W: leftW, H: bodyH}
	teleWell := screenkit.Rect{X: textWell.X + leftW + 20*u, Y: bodyY, W: rightW, H: bodyH}
	k.well(screen, textWell, 1)
	k.well(screen, teleWell, 1)

	// Left well: Mission orders / briefing text.
	pad := 26 * u
	tx, ty := textWell.X+pad, textWell.Y+22*u
	tw := textWell.W - 2*pad
	title := msnName
	if title == "" {
		title = "Operational Orders"
	}
	df.Draw(screen, title, tx, ty+18*u, fitStyle(df, title, screenkit.Style{Verbatim: true, Size: 20 * u, Tracking: 0.04, Top: nlCream}, tw, 12*u))
	ty += 34 * u
	screenkit.Fill(screen, screenkit.Rect{X: tx, Y: ty, W: tw, H: u}, color.RGBA{64, 76, 60, 200})
	ty += 16 * u

	rawText := strings.TrimSpace(b.text)
	if rawText == "" && b.mission != nil && b.mission.OTA != nil {
		rawText = strings.TrimSpace(b.mission.OTA.MissionDescription)
	}
	if rawText == "" {
		rawText = "Establish a forward base and complete all mission objectives."
	}

	lineH := 25 * u
	textAreaH := textWell.Y + textWell.H - ty - 22*u
	shownLines := max(1, int(textAreaH/lineH))
	wrapPx := int(tw - 54*u)
	textStyle := screenkit.Style{Verbatim: true, Size: 14.5 * u, Top: nlBody}
	if f.briefing.wrappedKey != rawText || f.briefing.wrappedWidth != wrapPx {
		f.briefing.wrappedLines = wrapBriefingText(bf, textStyle, rawText, float64(wrapPx))
		f.briefing.wrappedKey = rawText
		f.briefing.wrappedWidth = wrapPx
	}
	lines := f.briefing.wrappedLines
	lineAreaW := tw
	if len(lines) > shownLines {
		lineAreaW -= 50 * u
	}
	textListRect := screenkit.Rect{X: tx, Y: ty, W: lineAreaW, H: float64(shownLines) * lineH}
	f.briefing.textScroll.layout(len(lines), shownLines, textListRect)

	for s := 0; s < shownLines; s++ {
		idx := f.briefing.textScroll.top + s
		if idx >= len(lines) {
			break
		}
		ly := ty + float64(s)*lineH + 16*u
		lx := tx
		for _, sp := range lines[idx].spans {
			st := textStyle
			st.Top = nlBriefSpanColor(sp.entry)
			lx += bf.Draw(screen, sp.text, lx, ly, st)
		}
	}
	k.drawScrollbar(screen, "brief-text", &f.briefing.textScroll, textListRect)

	// Right well: Planetary & tactical telemetry.
	rx, ry := teleWell.X+pad, teleWell.Y+22*u
	rw := teleWell.W - 2*pad
	df.Draw(screen, "Theater Telemetry", rx, ry+18*u, screenkit.Style{Size: 15 * u, Tracking: 0.1, Top: nlCream, Upper: true})
	ry += 32 * u

	// Visual box: rotating GAF planet when available, else terrain minimap.
	visH := min(230*u, teleWell.H*0.42)
	visRect := screenkit.Rect{X: rx, Y: ry, W: rw, H: visH}
	screenkit.Fill(screen, visRect, color.RGBA{5, 8, 6, 235})
	screenkit.Outline(screen, visRect, u, color.RGBA{54, 68, 52, 230})

	drewPlanet := false
	if b.rotateEntry != nil && len(b.rotateEntry.Frames) > 0 {
		fi := min(max(b.RotationFrame(), 0), len(b.rotateEntry.Frames)-1)
		if img := f.briefingFrameImage(g, b.rotateEntry.Frames[fi].Frame); img != nil {
			ib := img.Bounds()
			scale := min((visRect.W-24*u)/float64(max(1, ib.Dx())), (visRect.H-24*u)/float64(max(1, ib.Dy())))
			dw, dh := float64(ib.Dx())*scale, float64(ib.Dy())*scale
			screenkit.Image(screen, img, screenkit.Rect{X: visRect.X + (visRect.W-dw)/2, Y: visRect.Y + (visRect.H-dh)/2, W: dw, H: dh}, 1, true)
			drewPlanet = true
		}
	}
	if !drewPlanet && b.mission != nil {
		pxW, pxH := max(64, int(visRect.W-16*u)), max(64, int(visRect.H-16*u))
		if mImg := f.mapPreviewImage(g, b.mission.TerrainKey, pxW, pxH); mImg != nil {
			screenkit.Image(screen, mImg, screenkit.Rect{X: visRect.X + 8*u, Y: visRect.Y + 8*u, W: visRect.W - 16*u, H: visRect.H - 16*u}, 1, false)
		}
	}
	ry += visH + 20*u

	// Telemetry key-value rows.
	drawTeleRow := func(label, value string) {
		if value == "" {
			return
		}
		df.Draw(screen, label, rx, ry+14*u, screenkit.Style{Size: 11 * u, Tracking: 0.18, Top: nlKicker, Upper: true})
		bf.Draw(screen, value, rx+rw, ry+14*u, fitStyle(bf, value, screenkit.Style{Verbatim: true, Size: 13.5 * u, Top: nlCream, Align: 2}, rw*0.62, 9.5*u))
		ry += 28 * u
	}
	drawTeleRow("Theater", planetLabel)
	if b.mission != nil && b.mission.TerrainKey != "" && !strings.EqualFold(b.mission.TerrainKey, planetLabel) {
		drawTeleRow("Sector", b.mission.TerrainKey)
	}
	drawTeleRow("Surface Wind", fmt.Sprintf("%d", b.WindSpeed()))
	drawTeleRow("Gravity", gravityLabel)
	drawTeleRow("Commander", g.sideLabel(g.missionSide))
	drawTeleRow("Difficulty", nlDifficultyLabel(g.missionDifficulty()))

	// Narration toggle button when narration audio is configured.
	if b.narrationPath != "" {
		ry = max(ry+8*u, teleWell.Y+teleWell.H-66*u)
		narLabel := "Narration: Playing"
		if !b.NarrationOn() {
			narLabel = "Narration: Muted"
		}
		nr := screenkit.Rect{X: rx, Y: ry, W: rw, H: 40 * u}
		k.button(screen, "brief-narration", nr, narLabel, b.NarrationOn(), false, func() {
			next := 1
			if b.NarrationOn() {
				next = 0
			}
			g.playMenuCue("Options")
			g.consumeBriefingAudio(b.DispatchNarrationStage(next))
			g.playMenuCue("SmallButton")
		})
	}

	k.drawHintsBar(screen, [][2]string{{"Space", "Scroll"}, {"Enter", "Launch Mission"}, {"Esc", "Campaign"}})
}
