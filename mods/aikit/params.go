package aikit

import (
	"sync"

	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/tactics"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/utility"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/utiltac"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
	"github.com/nanolathe-gg/nanolathe/internal/content"
	"github.com/nanolathe-gg/nanolathe/internal/session"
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

// The util+tac brain's parameters: one key vocabulary for the arena's player
// specs, the settings file's modernAI block, the desktop --ai flag and a
// save's record (docs/DESIGN_SESSIONS_AI_SAVE.md "Modern AI computer player",
// "Configuration"). Each layer owns its keys:
//
//   - the utility parameters, utility.Specs (name, default and range);
//   - the variety switches that utility.VarietyFrom reads: the style and its
//     jitter, the attack-value switches, the front rules, the opening
//     switches, and the personality and its traits;
//   - the tactics army's switches and knobs that tactics.ParamsFrom reads
//     (internal/aikit/brains/tactics/README.md);
//   - the survival brain's keys, survival.Specs, which only a Survival
//     battle's computer survivors read (survival.go).
//
// NewUtilTac builds the brain from any set and reads only the keys its
// layers define, as the arena always has. ValidateParams is the strict check
// a configuration must pass before a battle.

// UtilTac is the util+tac brain — utility strategy, economy and production,
// tactics army — and the two layers that report to the arena.
type UtilTac struct {
	Brain      *core.Brain
	Strategy   *utility.Strategy
	Economy    *utility.Economy
	Production *utility.Production
	Army       *tactics.Army
}

// NewUtilTac builds the util+tac brain from player-spec parameters. Keys no
// layer defines are ignored, so an arena spec may carry persona keys, a
// label or another brain's switches; a value a layer rejects is an error.
// With no parameters it is the default brain: the tuned utility weights, a
// style and a personality drawn per game with jitter, and every tactics
// component on, tempered by the personality.
func NewUtilTac(params map[string]string) (UtilTac, error) {
	return NewUtilTacWithConfig(nil, params)
}

// NewUtilTacWithConfig builds the util+tac brain from cfg and player-spec
// parameters. Keys no layer defines are ignored; a value a layer rejects is
// an error.
func NewUtilTacWithConfig(cfg *content.ModernAIConfig, params map[string]string) (UtilTac, error) {
	cfg = configOrStock(cfg)
	p, err := utility.ParseParamsWithConfig(cfg, UtilityParamsWithConfig(cfg, params))
	if err != nil {
		return UtilTac{}, err
	}
	v, err := utility.VarietyFromWithConfig(cfg, params)
	if err != nil {
		return UtilTac{}, err
	}
	st, ec, pr := utility.PoliciesWithConfig(cfg, p)
	if err := st.SetVariety(v); err != nil {
		return UtilTac{}, err
	}
	tp := tactics.ParamsFromWithConfig(cfg, params)
	tp.Temper = armyTemper{st}
	army := tactics.NewWithConfig(cfg, tp)
	return UtilTac{Brain: core.New("util+tac", st, ec, army, pr), Strategy: st, Economy: ec, Production: pr, Army: army}, nil
}

// armyTemper hands the tactics army the utility strategy's drawn
// personality (its aggression and raid appetite) at the army's Init, which
// core runs after the strategy's (utility README §13.15).
type armyTemper struct{ st *utility.Strategy }

func (t armyTemper) ArmyTemper() tactics.Temper {
	a := t.st.ArmyTemper()
	return tactics.Temper{Engage: a.Engage, RaidPct: a.RaidPct, HarassPct: a.HarassPct}
}

// UtilityParamsWithConfig keeps the keys cfg's utility parameter specs define.
func UtilityParamsWithConfig(cfg *content.ModernAIConfig, params map[string]string) map[string]string {
	cfg = configOrStock(cfg)
	out := map[string]string{}
	for i := range cfg.Utility.Params {
		name := cfg.Utility.Params[i].Name
		if v, ok := params[name]; ok {
			out[name] = v
		}
	}
	return out
}

// ValidateParamsWithConfig checks a parameter set strictly against cfg.
func ValidateParamsWithConfig(cfg *content.ModernAIConfig, params map[string]string) error {
	return utiltac.ValidateParamsWithConfig(cfg, params)
}

// ValidateParamsText parses canonical or flag text (session.ParseAIParams)
// and validates it; it returns the pairs as a map.
func ValidateParamsText(text string) (map[string]string, error) {
	return ValidateParamsTextWithConfig(nil, text)
}

// ValidateParamsTextWithConfig parses canonical or flag text and validates it
// against cfg; it returns the pairs as a map.
func ValidateParamsTextWithConfig(cfg *content.ModernAIConfig, text string) (map[string]string, error) {
	pairs, err := session.ParseAIParams(text)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		out[p.Key] = p.Value
	}
	if err := ValidateParamsWithConfig(cfg, out); err != nil {
		return nil, err
	}
	return out, nil
}
