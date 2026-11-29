package utility

import "github.com/nanolathe-gg/nanolathe/internal/aikit"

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
