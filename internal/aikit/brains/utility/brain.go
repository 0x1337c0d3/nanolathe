// Package utility is a utility-based computer player for the Modern AI
// research framework (docs/MODERN_AI_RESEARCH.md). Every decision scores
// explicit candidate actions with integer response curves, multiplies the
// considerations, and picks the best; commitments and a hysteresis margin
// keep builders from flip-flopping. It supplies the strategy, economy and
// production layers of a core.Brain; the army layer is core.WaveArmy.
//
// See README.md in this directory for the considerations, parameters and
// measured results.
package utility

import (
	"sync"

	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

var (
	stockCfgOnce sync.Once
	stockCfg     *content.ModernAIConfig
)

func configOrStock(cfg *content.ModernAIConfig) *content.ModernAIConfig {
	if cfg != nil {
		return cfg
	}
	stockCfgOnce.Do(func() {
		stockCfg = content.DefaultModernAIConfig()
	})
	return stockCfg
}

// PoliciesWithConfig returns the three utility layers over one shared model,
// configured by cfg (or the embedded stock defaults when nil).
func PoliciesWithConfig(cfg *content.ModernAIConfig, p Params) (*Strategy, *Economy, *Production) {
	cfg = configOrStock(cfg)
	p.clampSpecs(cfg.Utility.Params)
	s := &shared{p: p, cfg: cfg}
	pr := &Production{s: s}
	st := &Strategy{s: s, pr: pr, vr: variety{v: DefaultVarietyWithConfig(cfg), cfg: cfg}}
	pr.st = st // production breadth's preference follows the strategy's jitter
	ec := &Economy{s: s}
	if n := int(cfg.Utility.Gates.Trips); n > 0 {
		ec.ab.gates.trips = make([]gateTrip, n)
	}
	if n := int(cfg.Utility.Gates.Groups); n > 0 {
		ec.ab.gates.groups = make([]gateGroup, n)
	}
	return st, ec, pr
}

// Policies returns the three utility layers over one shared model, for
// composing with any army layer. The strategy draws a style per game and
// jitters (DefaultVariety); Strategy.SetVariety selects otherwise, and
// Variety{Style: "balanced"} is the deterministic brain. Every parameter
// is clamped into its documented range first, as ParseParams does, so a
// literal (Params{} included) cannot reach a zero divisor.
func Policies(p Params) (*Strategy, *Economy, *Production) {
	return PoliciesWithConfig(nil, p)
}

// New composes the standalone utility brain: the three utility layers and
// the scripted wave army.
func New(p Params) *core.Brain {
	st, ec, pr := Policies(p)
	return core.New("utility", st, ec, &core.WaveArmy{}, pr)
}
