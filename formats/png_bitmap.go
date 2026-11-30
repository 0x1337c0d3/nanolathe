package formats

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path"
	"sort"
	"strings"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// HasPNGSignature reports whether data begins with the 8-byte PNG signature.
func HasPNGSignature(data []byte) bool {
	return len(data) >= len(pngMagic) && bytes.Equal(data[:len(pngMagic)], pngMagic)
}

// EncodePCXPNG encodes a decoded PCX bitmap as a lossless 8-bit paletted PNG
// (PLTE), preserving every 0..255 pixel palette index and all 256 RGB palette
// entries bit-for-bit.
func EncodePCXPNG(p *PCX) ([]byte, error) {
	if p == nil || p.Width == 0 || p.Height == 0 {
		return nil, fmt.Errorf("png: nil or empty PCX bitmap")
	}
	w, h := int(p.Width), int(p.Height)
	if len(p.Pixels) < w*h {
		return nil, fmt.Errorf("png: pixel buffer %d shorter than %dx%d", len(p.Pixels), w, h)
	}
	pal := make(color.Palette, 256)
	for i := 0; i < 256; i++ {
		c := p.Palette[i]
		pal[i] = color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}
	}
	img := &image.Paletted{
		Pix:     p.Pixels[:w*h],
		Stride:  w,
		Rect:    image.Rect(0, 0, w, h),
		Palette: pal,
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("png: encode paletted bitmap: %w", err)
	}
	return buf.Bytes(), nil
}

// LoadPNGBitmap decodes a PNG bitmap into a PCX structure. Paletted PNGs
// restore exact 0..255 pixel indices and palette colors losslessly; truecolor
// RGB/RGBA PNGs quantize deterministically onto up to 256 colors (or onto
// fallbackPal when supplied via LoadPNGBitmapWithPalette).
func LoadPNGBitmap(data []byte) (*PCX, error) {
	return LoadPNGBitmapWithPalette(data, nil)
}

// LoadPNGBitmapWithPalette decodes a PNG bitmap into a PCX structure, mapping
// non-paletted RGB/RGBA PNGs onto fallbackPal when non-nil.
func LoadPNGBitmapWithPalette(data []byte, fallbackPal *[256]color.RGBA) (*PCX, error) {
	return loadPNGBitmapLazyPalette(data, func() *[256]color.RGBA { return fallbackPal })
}

func loadPNGBitmapLazyPalette(data []byte, fallbackFn func() *[256]color.RGBA) (*PCX, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("png: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("png: invalid image bounds %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.Width > 65535 || cfg.Height > 65535 {
		return nil, fmt.Errorf("png: image dimensions exceed loader limits")
	}
	if uint64(cfg.Width)*uint64(cfg.Height) > maxPCXPixels {
		return nil, fmt.Errorf("png: image is too large")
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("png: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := &PCX{
		Width:        uint16(w),
		Height:       uint16(h),
		XMax:         uint16(w - 1),
		YMax:         uint16(h - 1),
		BytesPerLine: uint16(w),
		Pixels:       make([]byte, w*h),
	}

	if palImg, ok := img.(*image.Paletted); ok {
		for i := 0; i < 256; i++ {
			if i < len(palImg.Palette) {
				nc := color.NRGBAModel.Convert(palImg.Palette[i]).(color.NRGBA)
				out.Palette[i] = color.RGBA{R: nc.R, G: nc.G, B: nc.B, A: 255}
			} else {
				out.Palette[i] = color.RGBA{A: 255}
			}
		}
		for y := 0; y < h; y++ {
			srcOff := y * palImg.Stride
			copy(out.Pixels[y*w:(y+1)*w], palImg.Pix[srcOff:srcOff+w])
		}
		return out, nil
	}

	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)

	var fallbackPal *[256]color.RGBA
	if fallbackFn != nil {
		fallbackPal = fallbackFn()
	}
	if fallbackPal != nil {
		out.Palette = *fallbackPal
		for i := range out.Palette {
			out.Palette[i].A = 255
		}
		memo := make(map[[3]byte]byte, 256)
		for y := 0; y < h; y++ {
			row := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
			for x := 0; x < w; x++ {
				rgb := [3]byte{row[x*4], row[x*4+1], row[x*4+2]}
				idx, ok := memo[rgb]
				if !ok {
					idx = nearestPaletteColor(&out.Palette, rgb)
					memo[rgb] = idx
				}
				out.Pixels[y*w+x] = idx
			}
		}
		return out, nil
	}

	counts := make(map[[3]byte]int)
	var seenOrder [][3]byte
	for y := 0; y < h; y++ {
		row := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
		for x := 0; x < w; x++ {
			rgb := [3]byte{row[x*4], row[x*4+1], row[x*4+2]}
			if counts[rgb] == 0 {
				seenOrder = append(seenOrder, rgb)
			}
			counts[rgb]++
		}
	}

	if len(seenOrder) <= 256 {
		memo := make(map[[3]byte]byte, len(seenOrder))
		for i, rgb := range seenOrder {
			out.Palette[i] = color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
			memo[rgb] = byte(i)
		}
		for i := len(seenOrder); i < 256; i++ {
			out.Palette[i] = color.RGBA{A: 255}
		}
		for y := 0; y < h; y++ {
			row := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
			for x := 0; x < w; x++ {
				rgb := [3]byte{row[x*4], row[x*4+1], row[x*4+2]}
				out.Pixels[y*w+x] = memo[rgb]
			}
		}
		return out, nil
	}

	sort.Slice(seenOrder, func(i, j int) bool {
		ci, cj := counts[seenOrder[i]], counts[seenOrder[j]]
		if ci != cj {
			return ci > cj
		}
		for k := 0; k < 3; k++ {
			if seenOrder[i][k] != seenOrder[j][k] {
				return seenOrder[i][k] < seenOrder[j][k]
			}
		}
		return false
	})
	for i := 0; i < 256; i++ {
		rgb := seenOrder[i]
		out.Palette[i] = color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
	}
	memo := make(map[[3]byte]byte, 512)
	for i := 0; i < 256; i++ {
		memo[seenOrder[i]] = byte(i)
	}
	for y := 0; y < h; y++ {
		row := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
		for x := 0; x < w; x++ {
			rgb := [3]byte{row[x*4], row[x*4+1], row[x*4+2]}
			idx, ok := memo[rgb]
			if !ok {
				idx = nearestPaletteColor(&out.Palette, rgb)
				memo[rgb] = idx
			}
			out.Pixels[y*w+x] = idx
		}
	}
	return out, nil
}

func nearestPaletteColor(pal *[256]color.RGBA, rgb [3]byte) byte {
	bestIdx := 0
	bestDist := int(^uint(0) >> 1)
	r, g, b := int(rgb[0]), int(rgb[1]), int(rgb[2])
	for i := 0; i < 256; i++ {
		dr := r - int(pal[i].R)
		dg := g - int(pal[i].G)
		db := b - int(pal[i].B)
		d := dr*dr + dg*dg + db*db
		if d < bestDist {
			bestDist = d
			bestIdx = i
			if d == 0 {
				break
			}
		}
	}
	return byte(bestIdx)
}

// StatBitmapFile resolves a .png or .pcx bitmap path using the same mount
// precedence as LoadPCXFile (.png over .pcx at equal or higher priority) and
// returns its VFS metadata.
func StatBitmapFile(fs vfs.FSOps, name string) (vfs.EntryInfo, error) {
	if fs == nil {
		return vfs.EntryInfo{}, vfs.ErrNotFound
	}
	chosen, _ := resolveBitmapFile(fs, name)
	return fs.Stat(chosen)
}

func resolveBitmapFile(fs vfs.FSOps, name string) (chosen string, isPNG bool) {
	ext := path.Ext(name)
	if fs == nil {
		return name, strings.EqualFold(ext, ".png")
	}
	if ext != "" && !strings.EqualFold(ext, ".pcx") && !strings.EqualFold(ext, ".png") {
		return name, false
	}
	stem := strings.TrimSuffix(name, ext)
	pngPath := stem + ".png"
	pcxPath := stem + ".pcx"

	pngInfo, pngErr := fs.Stat(pngPath)
	pngOK := pngErr == nil && !pngInfo.IsDir
	pcxInfo, pcxErr := fs.Stat(pcxPath)
	pcxOK := pcxErr == nil && !pcxInfo.IsDir

	switch {
	case pngOK && !pcxOK:
		return pngPath, true
	case !pngOK && pcxOK:
		return pcxPath, false
	case pngOK && pcxOK:
		if pcxInfo.Source.Priority > pngInfo.Source.Priority ||
			(pcxInfo.Source.Priority == pngInfo.Source.Priority && pcxInfo.Source.MountOrder > pngInfo.Source.MountOrder) {
			return pcxPath, false
		}
		return pngPath, true
	default:
		if ext == "" {
			return pcxPath, false
		}
		return name, strings.EqualFold(ext, ".png")
	}
}

func tryLoadFallbackGamePalette(fs vfs.FSOps) *[256]color.RGBA {
	if fs == nil {
		return nil
	}
	raw, err := fs.ReadFileLimit("palettes/palette.pal", 2048)
	if err != nil {
		return nil
	}
	pal, err := LoadPAL(raw)
	if err != nil {
		return nil
	}
	return &pal.Colors
}

// LoadBitmapRGBAFile reads a .png or .pcx bitmap from fs (preferring .png over
// .pcx at equal or higher mount precedence) and returns an opaque/RGBA image.
// Truecolor PNGs retain their full 24/32-bit color fidelity.
func LoadBitmapRGBAFile(fs vfs.FSOps, name string) (*image.RGBA, error) {
	chosen, isPNG := resolveBitmapFile(fs, name)
	data, err := readVFS(fs, chosen)
	if err != nil {
		return nil, err
	}
	if isPNG || HasPNGSignature(data) {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("png: %w", err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 65535 || cfg.Height > 65535 || uint64(cfg.Width)*uint64(cfg.Height) > maxPCXPixels {
			return nil, fmt.Errorf("png: invalid or oversized dimensions %dx%d", cfg.Width, cfg.Height)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("png: %w", err)
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		if palImg, ok := img.(*image.Paletted); ok {
			var pal [256]color.RGBA
			for i := 0; i < 256 && i < len(palImg.Palette); i++ {
				nc := color.NRGBAModel.Convert(palImg.Palette[i]).(color.NRGBA)
				pal[i] = color.RGBA{R: nc.R, G: nc.G, B: nc.B, A: 255}
			}
			for y := 0; y < h; y++ {
				row := palImg.Pix[y*palImg.Stride : y*palImg.Stride+w]
				for x, idx := range row {
					c := pal[idx]
					off := (y*w + x) * 4
					out.Pix[off+0] = c.R
					out.Pix[off+1] = c.G
					out.Pix[off+2] = c.B
					out.Pix[off+3] = 255
				}
			}
			return out, nil
		}
		draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
		return out, nil
	}

	p, err := LoadPCX(data)
	if err != nil {
		return nil, err
	}
	w, h := int(p.Width), int(p.Height)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := p.Palette[p.Pixels[y*w+x]]
			off := (y*w + x) * 4
			out.Pix[off+0] = c.R
			out.Pix[off+1] = c.G
			out.Pix[off+2] = c.B
			out.Pix[off+3] = 255
		}
	}
	return out, nil
}
