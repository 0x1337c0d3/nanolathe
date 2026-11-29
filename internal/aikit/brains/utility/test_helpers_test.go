package utility

import "github.com/nanolathe-gg/nanolathe/internal/aikit"

const (
	gateIncomeSecs  = 90
	gateFrom        = 5
	gateLinkTicks   = 600
	gateInFlight    = 3
	gateRetryTicks  = 90
	gateCaptureWait = 450

	defLane     = 128
	defFacClear = 224
	defFacExit  = 640
	defSpace    = 160
	defGap      = 96
	defComBonus = 1500

	minScore             = 30
	reassessTicks        = 300
	surplusCov           = 1100
	growthFallbackMinute = 20

	openReclaimEnd  = 21600
	openRecentTicks = 330

	traitMax     = 100
	traitHalf    = 50
	traitNoise   = 25
	aggrLaunchLo = 133
	aggrLaunchHi = 67
	aggrEngage   = 80
	raidSplitLo  = 140
	raidSplitHi  = 80
	raidHarassLo = 150
	raidHarassHi = 90

	waveShare = 45
	waveFloor = 300
	floorArmy = 200000
)

type ambitionScale struct {
	name string
	low  int32
	quad bool
}

var ambitionScales = [...]ambitionScale{
	{name: "w_tech", low: 0, quad: true},
	{name: "tech_time", low: 250},
	{name: "travel_half", low: 60},
	{name: "com_radius", low: 70},
	{name: "att_min", low: 50},
	{name: "att_grow", low: 40},
}

type tierCurve struct{ a, b int64 }

func (c tierCurve) at(ambition int32, tick uint32) int64 {
	return (c.a + c.b*int64(tick)/1800) * int64(ambition) / 100
}

var (
	topExtractors   = tierCurve{-990, 1010}
	topConstructors = tierCurve{-1700, 830}
	topFactories    = tierCurve{-20, 236}
	topDefenses     = tierCurve{-5600, 1270}
	topArmy         = tierCurve{-814000, 239000}
)

var openingJitter = [...]perturb{
	{"fac_time", 25}, {"eco_early", 8}, {"w_cons", 15}, {"w_energy", 10}, {"w_metal", 10},
	{"v_ref", 30}, {"w_mix", 20}, {"w_defense", 20}, {"eco_ramp", 15},
}

type traitParam struct {
	trait  Trait
	name   string
	lo, hi int32
}

var traitParams = [...]traitParam{
	{TraitTowers, "w_defense", 60, 150},
	{TraitExpansion, "w_cons", 80, 125},
	{TraitExpansion, "w_metal", 85, 120},
	{TraitTech, "tech_time", 130, 70},
	{TraitTech, "w_tech", 60, 150},
	{TraitHeavy, "v_ref", 60, 180},
	{TraitHeavy, "w_range", 50, 200},
	{TraitAir, "w_air", 50, 140},
	{TraitScouting, "w_scout", 30, 200},
}

func DefaultParams() Params {
	return DefaultParamsWithConfig(nil)
}

func DefaultVariety() Variety {
	return DefaultVarietyWithConfig(nil)
}

func VarietyFrom(kv map[string]string) (Variety, error) {
	return VarietyFromWithConfig(nil, kv)
}

func styleIndex(name string) int {
	return styleIndexIn(configOrStock(nil), name)
}

func applyAmbition(p *Params, amb int32) {
	applyAmbitionWithConfig(configOrStock(nil), p, amb)
}

func personalityIndex(name string) int {
	return personalityIndexIn(configOrStock(nil), name)
}

func (ps *personality) draw(k *aikit.Kit, v *Variety, p *Params) {
	ps.drawWithConfig(configOrStock(nil), k, v, p)
}

func (ps *personality) report(add func(name string, value int64)) {
	ps.reportWithConfig(configOrStock(nil), add)
}

func (ps *personality) name() string {
	return ps.nameWithConfig(configOrStock(nil))
}

func classify(u *aikit.UnitInfo, si *staticInfo) uint8 {
	return classifyWith(&configOrStock(nil).Utility.DefensePlan, u, si)
}

func frontBase(t int64) int64 {
	return frontBaseWith(configOrStock(nil), t)
}

func timeBoost(t int64) int64 {
	return timeBoostWith(configOrStock(nil), t)
}

func styleShares(st *Style) [famShip + 1]int32 {
	w := famShares
	for f := famKbot; f <= famShip; f++ {
		if t := st.famTilt[f]; t > 0 {
			w[f] = w[f] * t
		} else {
			w[f] = w[f] * 100
		}
	}
	return w
}
