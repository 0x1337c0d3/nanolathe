package modlibrary

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContentValidatorRejectsBrokenRequiredLua(t *testing.T) {
	baseRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseRoot, "gamedata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseRoot, "gamedata", "moveinfo.tdf"), []byte("[CLASS0]{Name=TANK2;FootprintX=2;FootprintZ=2;}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseRoot, "gamedata", "sidedata.tdf"), []byte("[SIDE0]{Name=ARM;}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseRoot, "gamedata", "translate.tdf"), []byte("[Yes]{english=Yes;}"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		files map[string]string
	}{
		{
			name:  "broken_sidedata_lua_syntax",
			files: map[string]string{"gamedata/sidedata.lua": "return { broken = ??? }"},
		},
		{
			name:  "non_table_sidedata_lua",
			files: map[string]string{"gamedata/sidedata.lua": `return "not a table"`},
		},
		{
			name:  "bad_sides_field_in_sidedata_lua",
			files: map[string]string{"gamedata/sidedata.lua": `return { sides = "not a table" }`},
		},
		{
			name:  "broken_moveinfo_lua_syntax",
			files: map[string]string{"gamedata/moveinfo.lua": "return { classes = ??? }"},
		},
		{
			name:  "bad_classes_field_in_moveinfo_lua",
			files: map[string]string{"gamedata/moveinfo.lua": `return { classes = 42 }`},
		},
	}

	validate := ContentValidator([]string{baseRoot})
	meta := Metadata{Schema: 1, ID: "broken-lua", Name: "Broken Lua", Version: "1.0.0"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			staged := t.TempDir()
			for rel, body := range tc.files {
				full := filepath.Join(staged, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := validate(staged, meta); err == nil {
				t.Fatalf("ContentValidator accepted invalid required Lua in %s", tc.name)
			}
		})
	}
}
