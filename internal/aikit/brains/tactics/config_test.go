package tactics

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/aikit"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

func TestTacticsReadsModernAIConfig(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Tactics.Defaults.HarassUnits = 9
	cfg.Tactics.Defaults.Micro = false
	cfg.Tactics.Army.CommanderValue = 9876
	cfg.Tactics.Army.RaidMargin = 4200
	cfg.Tactics.Army.GatherDanger = 1
	cfg.Tactics.Army.BlipHP = 5000
	cfg.Tactics.Squad.CorridorWidth = 10
	cfg.Tactics.Squad.RepulseTicks = 100
	cfg.Tactics.Walls.HeldNear = 5
	cfg.Tactics.Walls.BreachOwn = 5

	tp := DefaultParamsWithConfig(cfg)
	if tp.HarassUnits != 9 || tp.Micro {
		t.Fatalf("DefaultParamsWithConfig = %+v, want HarassUnits=9 Micro=false", tp)
	}
	army := NewWithConfig(cfg, tp)
	if army.Config() != cfg {
		t.Fatal("Army.Config() did not return bound cfg")
	}
	var f force
	f.addEnemyWith(&army.config().Tactics.Army, &aikit.UnitInfo{Role: aikit.RoleCommander, Value: 100, HP: 100}, 100, 1000)
	if f.value != 9876 {
		t.Fatalf("commander value = %d, want 9876 from ModernAIConfig", f.value)
	}

	// Verify naval fleetPicture uses Tactics.Army.CommanderValue via addEnemyWith.
	com := &aikit.UnitInfo{Index: 0, Role: aikit.RoleNaval | aikit.RoleMobile | aikit.RoleCombat | aikit.RoleCommander, DPS: 50, HP: 100, Value: 100, Def: &content.UnitDef{}}
	m := &aikit.MapInfo{SectorW: 8, SectorH: 8, WorldW: 1024, WorldH: 1024}
	kit := &aikit.Kit{Map: m, Table: &aikit.Table{Units: []*aikit.UnitInfo{com}}}
	tb := &core.Board{K: kit, O: &aikit.Obs{}}
	army.Init(tb)
	army.setup(tb)
	army.dt = 15
	army.fleetPicture(&core.Board{Tick: 100, K: kit, O: &aikit.Obs{Memory: []aikit.Remembered{{Info: com, LastSeen: 100}}}})
	if army.enemyFleet.value != 9876 {
		t.Fatalf("fleetPicture commander value = %d, want 9876", army.enemyFleet.value)
	}

	// Verify walls.go reads HeldNear and BreachOwn from Tactics.Walls.
	bObs := &aikit.Obs{
		Own:   []aikit.OwnUnit{{Info: &aikit.UnitInfo{Role: aikit.RoleEnergy}, Built: true, X: 1000, Z: 1000}},
		Walls: []aikit.Wall{{X: 1100, Z: 1000}}, // distance 100: <= stock 320, > custom 5
	}
	army.listEnemyWalls(bObs, army.config().Tactics.Walls.BreachOwn)
	if len(army.enemyWalls) != 1 {
		t.Fatalf("listEnemyWalls with BreachOwn=5 got %d walls, want 1", len(army.enemyWalls))
	}
	if atWall(army.enemyWalls, army.config().Tactics.Walls.HeldNear, 1150, 1000) {
		t.Fatal("atWall matched at distance 50 with HeldNear=5")
	}

	// Verify squad.go reads RaidMargin, CorridorWidth, and RepulseTicks from cfg.
	army.zones = []zone{{x: 500, z: 500, value: 1000, mob: force{dps: 100, hp: 100, value: 100}}}
	army.candidates = []int32{0}
	army.zoneW, army.zoneH = 1, 1
	army.mobHead = []int32{0, 0}
	army.repulses[0] = repulse{x: 200, z: 200, tick: 90, enemy: force{dps: 50, hp: 100, value: 100}}
	sq := &squad{id: sqRaid, cx: 100, cz: 100, total: force{dps: 190, hp: 100, value: 500}, present: force{dps: 190, hp: 100}}
	// Ratio ~3610: clears stock raidMargin (3000), fails custom RaidMargin (4200).
	if army.chooseTarget(&core.Board{Tick: 100, K: &aikit.Kit{Map: m}, O: &aikit.Obs{}}, sq) {
		t.Fatal("raid squad cleared target despite custom RaidMargin=4200")
	}
}
