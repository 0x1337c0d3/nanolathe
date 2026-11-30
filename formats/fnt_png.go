package formats

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path"
	"strings"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

const (
	fntPNGGridCols = 16
	fntPNGGridRows = 16
	fntPNGMaxWidth = fntPNGGridCols * 256
	fntPNGMaxRows  = 1 + fntPNGGridRows*(255+1)
)

var (
	fntPNGMagicPixel = color.NRGBA{R: 'N', G: 'F', B: '1', A: 255}
	fntPNGRulerBar   = color.NRGBA{R: 72, G: 84, B: 108, A: 255}
	fntPNGRulerStop  = color.NRGBA{R: 0, G: 200, B: 255, A: 255}
	fntPNGGlyphOn    = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
)

// EncodeFNTPNG encodes a decoded FNT bitmap font as a lossless 16x16 glyph
// sheet PNG.
//
// Layout:
//   - Row y=0 holds a 3-pixel NF1 metadata header:
//     (0,0) = ('N','F','1',255)
//     (1,0) = (Height, Ignored, uint8(Baseline), 255)
//     (2,0) = (FirstCode, uint8(cellW-1), 0, 255)
//   - Below y=0 sits a 16x16 grid of cells (code = row*16 + col), each cellW
//     pixels wide by (Height + 1) pixels tall, where cellW = maxGlyphWidth + 1.
//   - Cell row cy=0 marks glyph presence and advance width: transparent across
//     the cell when Glyphs[code] is nil, or opaque from cx=0..Width with a cyan
//     stop tick at cx=Width when present (including Width == 0 at cx=0).
//   - Cell rows cy=1..Height hold the 1bpp glyph raster as opaque white pixels
//     on a transparent background.
func EncodeFNTPNG(f *FNT) ([]byte, error) {
	if f == nil || f.Height == 0 {
		return nil, fmt.Errorf("fnt png: nil font or zero glyph height")
	}
	maxWidth := 0
	for code := 0; code < 256; code++ {
		g := f.Glyphs[code]
		if g == nil {
			continue
		}
		if int(g.Width) > maxWidth {
			maxWidth = int(g.Width)
		}
	}
	cellW := maxWidth + 1
	cellH := int(f.Height) + 1
	imgW := fntPNGGridCols * cellW
	imgH := 1 + fntPNGGridRows*cellH

	img := image.NewNRGBA(image.Rect(0, 0, imgW, imgH))
	img.SetNRGBA(0, 0, fntPNGMagicPixel)
	img.SetNRGBA(1, 0, color.NRGBA{
		R: f.Height,
		G: f.Ignored,
		B: uint8(f.Baseline),
		A: 255,
	})
	img.SetNRGBA(2, 0, color.NRGBA{
		R: f.FirstCode,
		G: uint8(cellW - 1),
		B: 0,
		A: 255,
	})

	glyphH := int(f.Height)
	for code := 0; code < 256; code++ {
		g := f.Glyphs[code]
		if g == nil {
			continue
		}
		col := code % fntPNGGridCols
		row := code / fntPNGGridCols
		ox := col * cellW
		oy := 1 + row*cellH
		w := int(g.Width)
		for cx := 0; cx < w; cx++ {
			img.SetNRGBA(ox+cx, oy, fntPNGRulerBar)
		}
		img.SetNRGBA(ox+w, oy, fntPNGRulerStop)
		for gy := 0; gy < glyphH; gy++ {
			for gx := 0; gx < w; gx++ {
				if g.On(gx, gy) {
					img.SetNRGBA(ox+gx, oy+1+gy, fntPNGGlyphOn)
				}
			}
		}
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("fnt png: encode: %w", err)
	}
	return buf.Bytes(), nil
}

// LoadFNTPNG decodes a PNG glyph sheet produced by EncodeFNTPNG (or edited in
// an image editor preserving the NF1 header and 16x16 cell grid) into an FNT.
func LoadFNTPNG(data []byte) (*FNT, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("fnt png: %w", err)
	}
	if cfg.Width < fntPNGGridCols || cfg.Width > fntPNGMaxWidth || cfg.Width%fntPNGGridCols != 0 {
		return nil, fmt.Errorf("fnt png: invalid sheet width %d", cfg.Width)
	}
	if cfg.Height < 2 || cfg.Height > fntPNGMaxRows {
		return nil, fmt.Errorf("fnt png: invalid sheet height %d", cfg.Height)
	}

	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("fnt png: %w", err)
	}
	b := decoded.Bounds()
	w, h := b.Dx(), b.Dy()
	nrgba, ok := decoded.(*image.NRGBA)
	if !ok || b.Min.X != 0 || b.Min.Y != 0 {
		nrgba = image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(nrgba, nrgba.Bounds(), decoded, b.Min, draw.Src)
	}

	p0 := nrgba.NRGBAAt(0, 0)
	if p0 != fntPNGMagicPixel {
		return nil, fmt.Errorf("fnt png: missing NF1 header")
	}
	p1 := nrgba.NRGBAAt(1, 0)
	p2 := nrgba.NRGBAAt(2, 0)
	if p1.A != 255 || p2.A != 255 {
		return nil, fmt.Errorf("fnt png: corrupt NF1 metadata header")
	}
	glyphH := p1.R
	if glyphH == 0 {
		return nil, fmt.Errorf("fnt png: zero glyph height")
	}
	cellH := int(glyphH) + 1
	wantH := 1 + fntPNGGridRows*cellH
	if h != wantH {
		return nil, fmt.Errorf("fnt png: sheet height %d does not match glyph height %d (want %d)", h, glyphH, wantH)
	}
	cellW := w / fntPNGGridCols
	if cellW < 1 || cellW > 256 {
		return nil, fmt.Errorf("fnt png: cell width %d out of range", cellW)
	}

	fnt := &FNT{
		Height:    glyphH,
		Ignored:   p1.G,
		Baseline:  int8(p1.B),
		FirstCode: p2.R,
	}
	for code := 0; code < 256; code++ {
		col := code % fntPNGGridCols
		row := code / fntPNGGridCols
		ox := col * cellW
		oy := 1 + row*cellH

		lastOpaque := -1
		for cx := 0; cx < cellW; cx++ {
			if nrgba.NRGBAAt(ox+cx, oy).A >= 128 {
				lastOpaque = cx
			}
		}
		if lastOpaque < 0 {
			continue
		}
		gw := uint8(lastOpaque)
		bitCount := int(gw) * int(glyphH)
		bits := make([]byte, (bitCount+7)/8)
		for gy := 0; gy < int(glyphH); gy++ {
			for gx := 0; gx < int(gw); gx++ {
				if nrgba.NRGBAAt(ox+gx, oy+1+gy).A >= 128 {
					bit := gy*int(gw) + gx
					bits[bit/8] |= 0x80 >> uint(bit%8)
				}
			}
		}
		fnt.Glyphs[code] = &FNTGlyph{
			Width:  gw,
			Height: glyphH,
			Bits:   bits,
		}
	}
	return fnt, nil
}

// StatFNTFile resolves a .png or .fnt font path using the same mount
// precedence as LoadFNTFile (.png preferred over .fnt at equal or higher
// priority/mount order; a strictly higher-precedence .fnt override wins).
func StatFNTFile(fs vfs.FSOps, name string) (vfs.EntryInfo, error) {
	if fs == nil {
		return vfs.EntryInfo{}, fmt.Errorf("fnt: nil filesystem")
	}
	chosen, _ := resolveFNTFile(fs, name)
	return fs.Stat(chosen)
}

func resolveFNTFile(fs vfs.FSOps, name string) (chosen string, isPNG bool) {
	if fs == nil {
		return name, strings.EqualFold(path.Ext(name), ".png")
	}
	clean := strings.ReplaceAll(name, "\\", "/")
	ext := path.Ext(clean)
	stem := clean
	if strings.EqualFold(ext, ".fnt") || strings.EqualFold(ext, ".png") {
		stem = clean[:len(clean)-len(ext)]
	}
	pngPath := stem + ".png"
	fntPath := stem + ".fnt"

	pngInfo, pngErr := fs.Stat(pngPath)
	pngOK := pngErr == nil && !pngInfo.IsDir
	fntInfo, fntErr := fs.Stat(fntPath)
	fntOK := fntErr == nil && !fntInfo.IsDir

	switch {
	case pngOK && !fntOK:
		return pngPath, true
	case !pngOK && fntOK:
		return fntPath, false
	case pngOK && fntOK:
		if fntInfo.Source.Priority > pngInfo.Source.Priority ||
			(fntInfo.Source.Priority == pngInfo.Source.Priority && fntInfo.Source.MountOrder > pngInfo.Source.MountOrder) {
			return fntPath, false
		}
		return pngPath, true
	default:
		if ext == "" {
			return fntPath, false
		}
		return name, strings.EqualFold(ext, ".png")
	}
}
