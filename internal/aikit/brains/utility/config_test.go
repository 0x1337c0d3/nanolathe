package utility

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestUtilityReadsModernAIConfig(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	for i := range cfg.Utility.Params {
		if cfg.Utility.Params[i].Name == "w_army" {
			cfg.Utility.Params[i].Default = 145
		}
	}
	cfg.Utility.VarietyDefaults.OpenArmy = 7
	cfg.Utility.Economy.MinScore = 777

	p := DefaultParamsWithConfig(cfg)
	if p.WArmy != 145 {
		t.Fatalf("DefaultParamsWithConfig w_army = %d, want 145", p.WArmy)
	}
	v := DefaultVarietyWithConfig(cfg)
	if v.OpenArmy != 7 {
		t.Fatalf("DefaultVarietyWithConfig OpenArmy = %d, want 7", v.OpenArmy)
	}
	st, _, _ := PoliciesWithConfig(cfg, p)
	if st.s.config().Utility.Economy.MinScore != 777 {
		t.Fatalf("PoliciesWithConfig MinScore = %d, want 777", st.s.config().Utility.Economy.MinScore)
	}
}
