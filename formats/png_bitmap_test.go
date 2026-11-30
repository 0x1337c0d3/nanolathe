package formats

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func TestEncodeAndDecodePCXPNGLossless(t *testing.T) {
	orig := &PCX{
		Width:        4,
		Height:       3,
		XMax:         3,
		YMax:         2,
		BytesPerLine: 4,
		Pixels:       []byte{0, 1, 2, 255, 10, 20, 30, 40, 200, 201, 202, 203},
	}
	for i := 0; i < 256; i++ {
		orig.Palette[i] = color.RGBA{R: byte(i), G: byte(255 - i), B: byte((i * 7) & 0xff), A: 255}
	}
	// Include duplicate RGB entries at different indices to prove paletted PNG
	// preserves exact 0..255 index identity rather than collapsing duplicates.
	orig.Palette[10] = orig.Palette[20]

	rawPNG, err := EncodePCXPNG(orig)
	if err != nil {
		t.Fatalf("EncodePCXPNG: %v", err)
	}
	if !HasPNGSignature(rawPNG) {
		t.Fatal("missing PNG signature")
	}

	got, err := LoadPNGBitmap(rawPNG)
	if err != nil {
		t.Fatalf("LoadPNGBitmap: %v", err)
	}
	if got.Width != orig.Width || got.Height != orig.Height {
		t.Fatalf("dimensions = %dx%d, want %dx%d", got.Width, got.Height, orig.Width, orig.Height)
	}
	if !slices.Equal(got.Pixels, orig.Pixels) {
		t.Fatalf("Pixels = %v, want %v", got.Pixels, orig.Pixels)
	}
	if got.Palette != orig.Palette {
		t.Fatal("Palette mismatch after lossless PNG round-trip")
	}
}

func TestLoadPCXFileDualFormatPrecedenceAndTruecolorRGBA(t *testing.T) {
	baseDir := t.TempDir()
	modDir := t.TempDir()

	// Base directory has both .pcx (index 5) and .png (index 99); .png wins at equal mount.
	pcxImg := &PCX{Width: 2, Height: 1, XMax: 1, YMax: 0, BytesPerLine: 2, Pixels: []byte{5, 5}}
	pcxImg.Palette[5] = color.RGBA{R: 10, G: 20, B: 30, A: 255}
	pngImg := &PCX{Width: 2, Height: 1, XMax: 1, YMax: 0, BytesPerLine: 2, Pixels: []byte{99, 99}}
	pngImg.Palette[99] = color.RGBA{R: 200, G: 210, B: 220, A: 255}

	rawPNG, err := EncodePCXPNG(pngImg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "unitpics"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "unitpics", "armcom.png"), rawPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	// Write a minimal valid 2x1 PCX in baseDir too.
	var rawPCX bytes.Buffer
	hdr := make([]byte, 128)
	hdr[0], hdr[1] = 0x0a, 5
	hdr[8] = 1
	hdr[66] = 2
	rawPCX.Write(hdr)
	rawPCX.Write([]byte{5, 5})
	palBytes := make([]byte, 768)
	palBytes[5*3+0], palBytes[5*3+1], palBytes[5*3+2] = 10, 20, 30
	rawPCX.Write(palBytes)
	if err := os.WriteFile(filepath.Join(baseDir, "unitpics", "armcom.pcx"), rawPCX.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(baseDir, 100); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadPCXFile(fs, "unitpics/armcom.pcx")
	if err != nil {
		t.Fatalf("LoadPCXFile equal mount: %v", err)
	}
	if loaded.Pixels[0] != 99 {
		t.Fatalf("equal mount pixel = %d, want 99 (.png beats .pcx)", loaded.Pixels[0])
	}

	// Higher-priority mod with .pcx beats lower-priority base .png.
	if err := os.MkdirAll(filepath.Join(modDir, "unitpics"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "unitpics", "armcom.pcx"), rawPCX.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	// Truecolor 32-bit RGBA PNG retains full color in LoadBitmapRGBAFile and maps cleanly in LoadPCXFile.
	tc := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	tc.SetNRGBA(0, 0, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	tc.SetNRGBA(1, 0, color.NRGBA{R: 78, G: 90, B: 123, A: 255})
	var tcBuf bytes.Buffer
	if err := png.Encode(&tcBuf, tc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "unitpics", "truecolor.png"), tcBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.MountDirectory(modDir, 200); err != nil {
		t.Fatal(err)
	}
	loadedMod, err := LoadPCXFile(fs, "unitpics/armcom.pcx")
	if err != nil {
		t.Fatalf("LoadPCXFile mod override: %v", err)
	}
	if loadedMod.Pixels[0] != 5 {
		t.Fatalf("higher mount pixel = %d, want 5 (mod .pcx beats base .png)", loadedMod.Pixels[0])
	}

	rgba, err := LoadBitmapRGBAFile(fs, "unitpics/truecolor.pcx")
	if err != nil {
		t.Fatalf("LoadBitmapRGBAFile(truecolor): %v", err)
	}
	if got := rgba.RGBAAt(1, 0); got != (color.RGBA{R: 78, G: 90, B: 123, A: 255}) {
		t.Fatalf("truecolor RGBAAt(1,0) = %v", got)
	}
	tcPCX, err := LoadPCXFile(fs, "unitpics/truecolor.pcx")
	if err != nil {
		t.Fatalf("LoadPCXFile(truecolor): %v", err)
	}
	if _, gotColor, ok := tcPCX.At(1, 0); !ok || gotColor != (color.RGBA{R: 78, G: 90, B: 123, A: 255}) {
		t.Fatalf("truecolor PCX At(1,0) = %v, ok=%v", gotColor, ok)
	}
}
