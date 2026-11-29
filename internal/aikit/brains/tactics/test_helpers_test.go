package tactics

import "github.com/nanolathe-gg/nanolathe/internal/aikit"

const (
	softMargin        = 3000
	threatTicks       = 1800
	commanderDPSBonus = 150
	exploreValue      = 600
	corridorWidth     = 700
	breachProgress    = 96
)

func DefaultParams() Params {
	return DefaultParamsWithConfig(nil)
}

func (f *force) addEnemy(info *aikit.UnitInfo, hp int64, w int64) {
	f.addEnemyWith(&configOrStock(nil).Tactics.Army, info, hp, w)
}

func (f *force) addGeneric(w int64) {
	f.addGenericWith(&configOrStock(nil).Tactics.Army, w)
}

func heldTicks(skill int32) uint32 {
	return uint32(300 - 2*min(max(skill, 0), 100))
}
