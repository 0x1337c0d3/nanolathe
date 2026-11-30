package formats

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

func bytesReplace(s, old, repl []byte) []byte {
	return bytes.ReplaceAll(s, old, repl)
}

func loadGUILuaBytes(data []byte, chunkName string) (*GUI, error) {
	val, err := luadata.Eval(data, chunkName, nil, luadata.DefaultLimits())
	if err != nil {
		return nil, err
	}
	return decodeGUILuaValue(nil, val, chunkName)
}

func TestFormatAndLoadGUILuaRoundTrip(t *testing.T) {
	rawTDF := []byte(`[GADGET0]
	{
	[COMMON]
		{
		id=0;
		assoc=205;
		name=Mainmenu.GUI;
		xpos=0;
		ypos=0;
		width=640;
		height=480;
		attribs=52685;
		colorf=52685;
		colorb=52685;
		texturenumber=0;
		fontnumber=-51;
		active=1;
		commonattribs=-51;
		help=\xcd\xcd;
		}
	totalgadgets=3;
	[VERSION]
		{
		major=1;
		minor=0;
		revision=2;
		}
	panel=ARMPAN;
	crdefault=SINGLE;
	escdefault=EXIT;
	defaultfocus=SINGLE;
	}
[GADGET1]
	{
	[COMMON]
		{
		id=1;
		assoc=126;
		name=SINGLE;
		xpos=139;
		ypos=393;
		width=96;
		height=20;
		attribs=2;
		active=1;
		commonattribs=54;
		gaffile=1;
		}
	status=0;
	text=On|Off|Auto;
	quickkey=83;
	grayedout=0;
	stages=3;
	}
[GADGET27]
	{
	[COMMON]
		{
		id=1;
		name=ALTKEY;
		xpos=10;
		ypos=20;
		width=40;
		height=20;
		active=1;
		}
	quickkey=A;
	thick=65535;
	}
[NOCOMMON]
	{
	text=orphan;
	}
`)
	// Inject raw non-UTF8 0xcd bytes to verify Latin-1 / uninitialized byte escaping.
	rawTDF = bytesReplace(rawTDF, []byte(`\xcd\xcd`), []byte{0xcd, 0xcd})

	orig, err := LoadGUI(rawTDF)
	if err != nil {
		t.Fatalf("LoadGUI: %v", err)
	}
	luaBytes := FormatGUILua(orig)
	got, err := loadGUILuaBytes(luaBytes, "mainmenu.lua")
	if err != nil {
		t.Fatalf("LoadGUILua: %v\nLua:\n%s", err, string(luaBytes))
	}

	if !reflect.DeepEqual(got.Header, orig.Header) {
		t.Fatalf("Header = %+v, want %+v", got.Header, orig.Header)
	}
	if len(got.Gadgets) != len(orig.Gadgets) {
		t.Fatalf("len(Gadgets) = %d, want %d", len(got.Gadgets), len(orig.Gadgets))
	}
	for i := range orig.Gadgets {
		og, gg := orig.Gadgets[i], got.Gadgets[i]
		if gg.SourceName != og.SourceName || gg.HasCommon != og.HasCommon || gg.Common != og.Common {
			t.Fatalf("gadget[%d] meta/common = (%q, %v, %+v), want (%q, %v, %+v)",
				i, gg.SourceName, gg.HasCommon, gg.Common, og.SourceName, og.HasCommon, og.Common)
		}
		if gg.Fields["quickkey"] != og.Fields["quickkey"] || gg.Fields["text"] != og.Fields["text"] || gg.Fields["thick"] != og.Fields["thick"] {
			t.Fatalf("gadget[%d] fields = %+v, want %+v", i, gg.Fields, og.Fields)
		}
	}
}

func TestResolveAndLoadGUIFileMountPrecedence(t *testing.T) {
	baseDir := t.TempDir()
	modDir := t.TempDir()
	suppressDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(baseDir, "guis"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(modDir, "guis"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(suppressDir, "guis"), 0o755); err != nil {
		t.Fatal(err)
	}

	guiTDF := []byte("[GADGET0] { [COMMON] { id=0; name=FROM_GUI; width=100; height=100; active=1; } }\n")
	guiLua := []byte("return { gadgets = { { common = { id = 0, name = \"FROM_LUA\", width = 200, height = 200, active = 1 } } } }\n")

	if err := os.WriteFile(filepath.Join(baseDir, "guis", "armcom1.gui"), guiTDF, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "guis", "armcom1.lua"), guiLua, 0o644); err != nil {
		t.Fatal(err)
	}

	fs := vfs.New()
	defer fs.Close()
	if err := fs.MountDirectory(baseDir, 100); err != nil {
		t.Fatal(err)
	}

	// Equal mount priority: .lua beats .gui.
	loaded, err := LoadGUIFile(fs, "guis/armcom1.gui")
	if err != nil {
		t.Fatalf("LoadGUIFile equal mount: %v", err)
	}
	if loaded.Gadgets[0].Common.Name != "FROM_LUA" {
		t.Fatalf("equal mount name = %q, want FROM_LUA", loaded.Gadgets[0].Common.Name)
	}
	if !HasNonEmptyGUIFile(fs, "guis/armcom1.gui") {
		t.Fatal("HasNonEmptyGUIFile should be true")
	}

	// Higher-priority mod with .gui beats lower-priority base .lua.
	if err := os.WriteFile(filepath.Join(modDir, "guis", "armcom1.gui"), guiTDF, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.MountDirectory(modDir, 200); err != nil {
		t.Fatal(err)
	}
	loadedMod, err := LoadGUIFile(fs, "guis/armcom1.gui")
	if err != nil {
		t.Fatalf("LoadGUIFile mod override: %v", err)
	}
	if loadedMod.Gadgets[0].Common.Name != "FROM_GUI" {
		t.Fatalf("mod override name = %q, want FROM_GUI", loadedMod.Gadgets[0].Common.Name)
	}

	// Higher-priority 0-byte .gui suppresses lower-priority non-empty .lua (Beta 98 pattern).
	if err := os.WriteFile(filepath.Join(suppressDir, "guis", "armcom1.gui"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.MountDirectory(suppressDir, 300); err != nil {
		t.Fatal(err)
	}
	if HasNonEmptyGUIFile(fs, "guis/armcom1.gui") {
		t.Fatal("0-byte higher-priority .gui should suppress HasNonEmptyGUIFile")
	}
}
