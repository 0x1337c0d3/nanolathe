package formats

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func assertFNTEqual(t *testing.T, got, want *FNT) {
	t.Helper()
	if got.Height != want.Height || got.Ignored != want.Ignored || got.Baseline != want.Baseline || got.FirstCode != want.FirstCode {
		t.Fatalf("header = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
			got.Height, got.Ignored, got.Baseline, got.FirstCode,
			want.Height, want.Ignored, want.Baseline, want.FirstCode)
	}
	for code := 0; code < 256; code++ {
		gg, wg := got.Glyphs[code], want.Glyphs[code]
		if (gg == nil) != (wg == nil) {
			t.Fatalf("glyph 0x%02x nil = %v, want %v", code, gg == nil, wg == nil)
		}
		if wg == nil {
			continue
		}
		if gg.Width != wg.Width || gg.Height != wg.Height {
			t.Fatalf("glyph 0x%02x size = %dx%d, want %dx%d", code, gg.Width, gg.Height, wg.Width, wg.Height)
		}
		if !bytes.Equal(gg.Bits, wg.Bits) {
			t.Fatalf("glyph 0x%02x bits = %x, want %x", code, gg.Bits, wg.Bits)
		}
	}
}

func TestFNTPNGRoundTripLossless(t *testing.T) {
	orig := &FNT{
		Height:    5,
		Ignored:   7,
		Baseline:  -2,
		FirstCode: 32,
	}
	orig.Glyphs[' '] = &FNTGlyph{Width: 0, Height: 5, Bits: []byte{}}
	orig.Glyphs['A'] = &FNTGlyph{Width: 3, Height: 5, Bits: []byte{0b010_101_11, 0b1_101_101_0}}
	orig.Glyphs[255] = &FNTGlyph{Width: 12, Height: 5, Bits: []byte{0xa5, 0x5a, 0xf0, 0x0f, 0xcc, 0x33, 0xaa, 0x50}}

	pngBytes, err := EncodeFNTPNG(orig)
	if err != nil {
		t.Fatalf("EncodeFNTPNG: %v", err)
	}
	if !HasPNGSignature(pngBytes) {
		t.Fatalf("encoded font missing PNG signature")
	}

	got, err := LoadFNTPNG(pngBytes)
	if err != nil {
		t.Fatalf("LoadFNTPNG: %v", err)
	}
	assertFNTEqual(t, got, orig)
}

func TestFNTPNGRejectsPlainBitmap(t *testing.T) {
	pcx := &PCX{
		Width:  16,
		Height: 33,
		Pixels: make([]byte, 16*33),
	}
	raw, err := EncodePCXPNG(pcx)
	if err != nil {
		t.Fatalf("EncodePCXPNG: %v", err)
	}
	if _, err := LoadFNTPNG(raw); err == nil {
		t.Fatalf("expected LoadFNTPNG to reject non-NF1 bitmap PNG")
	}
}

func TestLoadFNTFilePrecedence(t *testing.T) {
	makeFont := func(width uint8) *FNT {
		f := &FNT{Height: 2, Baseline: 1, FirstCode: 65}
		f.Glyphs['A'] = &FNTGlyph{Width: width, Height: 2, Bits: make([]byte, (int(width)*2+7)/8)}
		return f
	}
	makeBinaryFNT := func(width uint8) []byte {
		// Header: height=2, ignored=0, baseline=1, firstCode=255 (1-entry table at offset 6).
		bits := (int(width)*2 + 7) / 8
		buf := make([]byte, 6+1+bits)
		buf[0], buf[1], buf[2], buf[3] = 2, 0, 1, 255
		buf[4], buf[5] = 6, 0
		buf[6] = width
		return buf
	}

	t.Run("png wins over fnt at equal priority", func(t *testing.T) {
		root := t.TempDir()
		fontsDir := filepath.Join(root, "fonts")
		if err := os.MkdirAll(fontsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		pngBytes, err := EncodeFNTPNG(makeFont(9))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fontsDir, "comix.png"), pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fontsDir, "comix.fnt"), makeBinaryFNT(4), 0o644); err != nil {
			t.Fatal(err)
		}

		fs := vfs.New()
		if err := fs.MountGameDirectory(root); err != nil {
			t.Fatal(err)
		}
		defer fs.Close()

		got, err := LoadFNTFile(fs, "fonts/COMIX.FNT")
		if err != nil {
			t.Fatalf("LoadFNTFile: %v", err)
		}
		if got.Glyphs['A'] == nil || got.Glyphs['A'].Width != 9 {
			t.Fatalf("expected PNG glyph A width 9, got %#v", got.Glyphs['A'])
		}
		info, err := StatFNTFile(fs, "fonts/comix.fnt")
		if err != nil || info.Path != "fonts/comix.png" {
			t.Fatalf("StatFNTFile = (%v, %v), want fonts/comix.png", info.Path, err)
		}
	})

	t.Run("higher priority fnt mod overrides lower priority base png", func(t *testing.T) {
		baseRoot := t.TempDir()
		modRoot := t.TempDir()
		if err := os.MkdirAll(filepath.Join(baseRoot, "fonts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(modRoot, "fonts"), 0o755); err != nil {
			t.Fatal(err)
		}
		pngBytes, err := EncodeFNTPNG(makeFont(9))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(baseRoot, "fonts", "comix.png"), pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(modRoot, "fonts", "comix.fnt"), makeBinaryFNT(5), 0o644); err != nil {
			t.Fatal(err)
		}

		fs := vfs.New()
		if err := fs.MountGameDirectories([]string{baseRoot, modRoot}); err != nil {
			t.Fatal(err)
		}
		defer fs.Close()

		got, err := LoadFNTFile(fs, "fonts/comix.fnt")
		if err != nil {
			t.Fatalf("LoadFNTFile: %v", err)
		}
		if got.Glyphs[255] == nil || got.Glyphs[255].Width != 5 {
			t.Fatalf("expected mod FNT glyph 255 width 5, got %#v", got.Glyphs[255])
		}
	})
}
