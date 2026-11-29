package aikit

import (
	"fmt"
	"maps"

	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/aikit"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/survival"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
	"github.com/nanolathe-gg/nanolathe/internal/content"
)

// A Survival battle's computer buddies (docs/DESIGN_SURVIVAL.md "Computer
// survivors under the Modern AI"). The session tells every survivor's
// manager the scenario at battle entry (ai.Manager.Survival); when the
// manager is a Modern computer buddy's, the Modern AI's controller builds the
// survival brain — the util+tac layers with the survival defaults below,
// wrapped by internal/aikit/brains/survival — instead of the skirmish
// brain. Every other manager, and every battle that is not Survival, gets
// exactly the brain it got before. Configured parameters apply on top of
// the survival defaults, key by key, and survival=0 plays the skirmish
// brain in Survival too.

// survivalDefaults are the util+tac parameters a survivor plays before its
// configured ones: the utility towers answer danger only (the survival
// layer plans the ring), no scouts (there is no base to find), a compact
// base, the balanced style, an
// earlier tech-2 transition with more constructor/assistance weight and a
// heavier cost-efficiency blend (the waves climb the build tree), a
// tactics army with no raiding, harassing or probing, and neither the
// skirmish's approach warning nor its radar over home: the director's
// warnings already tell the survival layer where each wave comes from.
// Nor the skirmish's walls: the survival layer plans its own segments, and
// no wave stands behind a wall to break.

func survivalDefaultsMap(cfg *content.ModernAIConfig) map[string]string {
	cfg = configOrStock(cfg)
	out := make(map[string]string, len(cfg.Survival.Defaults))
	for i := range cfg.Survival.Defaults {
		kv := &cfg.Survival.Defaults[i]
		out[kv.Key] = kv.Value
	}
	return out
}

// survivalPlay reports whether manager m's controller plays the survival
// brain, with the configured parameters it plays.
func survivalPlay(m *ai.Manager) (map[string]string, bool) {
	if m == nil || !m.Survival.ComputerSurvivor(m.Player) {
		return nil, false
	}
	kv, err := ValidateParamsTextWithConfig(catalogModernAI(m), m.ControllerParams)
	if err != nil {
		kv = nil
	}
	if !survival.Enabled(kv) {
		return nil, false
	}
	return kv, true
}

// newSurvivalHost builds a computer survivor's controller.
func newSurvivalHost(m *ai.Manager, configured map[string]string) *aikit.Host {
	return aikit.NewHost(m, survivalBrainWithConfig(catalogModernAI(m), m.Survival, m.Player, configured), personaFor(m))
}

// survivalBrainWithConfig composes the survival brain for player from the
// scenario and the configured parameters over the survival defaults.
func survivalBrainWithConfig(cfg *content.ModernAIConfig, info *ai.SurvivalInfo, player uint8, configured map[string]string) *core.Brain {
	kv := survivalParamsWithConfig(cfg, configured)
	ut, err := NewUtilTacWithConfig(cfg, kv)
	if err != nil || ut.Brain == nil {
		ut, err = NewUtilTacWithConfig(cfg, survivalDefaultsMap(cfg))
		if err != nil || ut.Brain == nil {
			cfg = nil
			kv = survivalDefaultsMap(nil)
			ut, err = NewUtilTacWithConfig(nil, kv)
			if err != nil || ut.Brain == nil {
				panic(fmt.Sprintf("aikit: stock survival brain construction failed: %v", err))
			}
		}
	}
	sp, err := survival.ParamsFromWithConfig(cfg, kv)
	if err != nil {
		sp = survival.DefaultParamsWithConfig(cfg)
	}
	sc := survival.Scenario{CentreX: info.CentreX, CentreZ: info.CentreZ, Me: player, Feed: &survivalFeed{info: info}}
	sc.Team = append(sc.Team, info.Team...)
	sc.Computer = append(sc.Computer, info.Computer...)
	sc.Starts = append(sc.Starts, info.Starts...)
	br := ut.Brain
	return survival.NewWithConfig(cfg, sc, sp, survival.Layers{Strategy: br.Strategy, Economy: br.Economy, Army: br.Army, Production: br.Prod})
}

func survivalParamsWithConfig(cfg *content.ModernAIConfig, configured map[string]string) map[string]string {
	kv := survivalDefaultsMap(cfg)
	maps.Copy(kv, configured)
	return kv
}

// survivalFeed hands the brain the warnings the director published at or
// before its observation's tick (ai.SurvivalInfo.Warnings). A published
// warning never changes, so each is converted once. One host's brain calls
// it from one think at a time, with ticks that never go back.
type survivalFeed struct {
	info *ai.SurvivalInfo
	buf  []ai.SurvivalWarning
	conv []survival.Warning
}

func (f *survivalFeed) Warnings(tick uint32, dst []survival.Warning) []survival.Warning {
	f.buf = f.info.Warnings(tick, f.buf[:0])
	for i := len(f.conv); i < len(f.buf); i++ {
		w := &f.buf[i]
		out := survival.Warning{Wave: w.Wave, Tick: w.Tick, Arrive: w.Arrive}
		for _, g := range w.Groups {
			a := survival.Approach{Angle: g.Angle, X: g.X, Z: g.Z}
			switch g.Domain {
			case "air":
				a.Air = true
			case "naval":
				a.Naval = true
			case "hover":
				a.Hover = true
			default:
				a.Other = true
			}
			out.Groups = append(out.Groups, a)
		}
		f.conv = append(f.conv, out)
	}
	return append(dst, f.conv[:len(f.buf)]...)
}
