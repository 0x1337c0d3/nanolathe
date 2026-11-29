package tactics

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/aikit"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestTacticsReadsModernAIConfig(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Tactics.Defaults.HarassUnits = 9
	cfg.Tactics.Defaults.Micro = false
	cfg.Tactics.Army.CommanderValue = 9876

	tp := DefaultParamsWithConfig(cfg)
	if tp.HarassUnits != 9 || tp.Micro {
		t.Fatalf("DefaultParamsWithConfig = %+v, want HarassUnits=9 Micro=false", tp)
	}
	army := NewWithConfig(cfg, tp)
	var f force
	f.addEnemyWith(&army.config().Tactics.Army, &aikit.UnitInfo{Role: aikit.RoleCommander, Value: 100, HP: 100}, 100, 1000)
	if f.value != 9876 {
		t.Fatalf("commander value = %d, want 9876 from ModernAIConfig", f.value)
	}
}
