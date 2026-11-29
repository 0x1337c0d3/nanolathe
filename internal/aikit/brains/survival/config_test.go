package survival

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/aikit"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/tactics"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestSurvivalReadsModernAIConfig(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	for i := range cfg.Survival.Params {
		if cfg.Survival.Params[i].Name == "sv_tower" {
			cfg.Survival.Params[i].Default = 55
		}
	}
	cfg.Survival.Constants.BlastClear = 700
	cfg.Survival.Constants.EconFacing = 1900

	if p := DefaultParamsWithConfig(cfg); p.TowerShare != 55 {
		t.Fatalf("DefaultParamsWithConfig TowerShare = %d, want 55", p.TowerShare)
	}
	sc := Scenario{
		CentreX:  2048,
		CentreZ:  2048,
		Me:       1,
		Team:     []uint8{0, 1},
		Computer: []bool{false, true},
		Starts:   [][2]int32{{2048, 2048}, {2048, 2348}},
	}
	br := NewWithConfig(cfg, sc, DefaultParamsWithConfig(cfg), Layers{})
	st := br.Strategy.(*Strategy).st
	b := &core.Board{K: &aikit.Kit{Map: &aikit.MapInfo{WorldW: 8192, WorldH: 8192}, Table: &aikit.Table{}}, HomeX: 2048, HomeZ: 2348}
	st.setup(b)
	if st.hz != 2048+700 || st.ez != 2048+700+1900 {
		t.Fatalf("home (%d,%d) facing (%d,%d), want hz=%d ez=%d", st.hx, st.hz, st.ex, st.ez, 2048+700, 2048+700+1900)
	}

	// Verify survival front detachments inherit cfg from outer tactics.Army.
	outer := tactics.NewWithConfig(cfg, tactics.DefaultParamsWithConfig(cfg))
	var ds detachments
	ds.init(&core.Board{K: &aikit.Kit{Map: &aikit.MapInfo{}, Table: &aikit.Table{}}}, outer)
	for i := 0; i < fronts; i++ {
		if ds.d[i].army.Config() != cfg {
			t.Fatalf("front detachment %d army Config() != outer cfg", i)
		}
	}
}
