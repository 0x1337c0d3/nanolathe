package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/client"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
)

func TestShellHostReloadBrokenModernAIMultiLayerRequireRollback(t *testing.T) {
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

	cat0, err := host.shell.cs.nlPreviewCatalog()
	if err != nil {
		t.Fatalf("initial nlPreviewCatalog: %v", err)
	}

	writeModFixtureFile(t, overlay, "ai/modern/layer2.lua", "return {\n\tbad_key = ???,\n}\n")
	writeModFixtureFile(t, overlay, "ai/modern/layer1.lua", "return require(\"ai/modern/layer2\")\n")
	writeModFixtureFile(t, overlay, "gamedata/modern_ai.lua", "return { personas = require(\"ai/modern/layer1\") }\n")

	var gotShell *gameShell
	var gotErr error
	host.reload(contentReloadRequest{
		selector:   "none",
		reloadSame: true,
		onComplete: func(ns *gameShell, err error) { gotShell, gotErr = ns, err },
	}, cl)
	if gotErr == nil || host.shell != shell || gotShell != shell {
		t.Fatalf("expected atomic rollback on broken modern_ai.lua require chain; gotErr=%v sameShell=%v", gotErr, host.shell == shell)
	}
	diag := formatDiagnostic(gotErr)
	if !strings.Contains(diag, "ai/modern/layer2.lua") || !strings.Contains(diag, "2:") {
		t.Fatalf("expected layer2.lua line:col in diagnostic, got: %s", diag)
	}

	writeModFixtureFile(t, overlay, "ai/modern/layer2.lua", "return { easy = { apm = 77 } }\n")
	gotErr = nil
	host.reload(contentReloadRequest{
		selector:   "none",
		reloadSame: true,
		onComplete: func(ns *gameShell, err error) { gotShell, gotErr = ns, err },
	}, cl)
	if gotErr != nil || host.shell == shell {
		t.Fatalf("expected fixed reload to succeed; err=%v", gotErr)
	}
	cat1, err := host.shell.cs.nlPreviewCatalog()
	if err != nil || cat1 == cat0 {
		t.Fatalf("expected nlPreviewCatalog refresh after reload; err=%v samePtr=%v", err, cat1 == cat0)
	}
	if apm := host.shell.cs.modernAIConfig().Personas.Easy.APM; apm != 77 {
		t.Fatalf("reloaded modernAI easy.APM = %d, want 77", apm)
	}
}
