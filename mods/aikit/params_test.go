package aikit

import (
	"reflect"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/tactics"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/brains/utility"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
)

// With no configured parameters the game builds the default util+tac:
// the tuned utility weights, the default variety (a style and a personality
// drawn per game, with jitter) and every tactics component on, tempered by
// the strategy's personality.
func TestTheUnconfiguredPlayBrainIsUnchanged(t *testing.T) {
	st, ec, pr := utility.Policies(utility.DefaultParamsWithConfig(nil))
	tp := tactics.DefaultParamsWithConfig(nil)
	tp.Temper = armyTemper{st}
	before := core.New("util+tac", st, ec, tactics.New(tp), pr)
	if got := controllerBrain(""); !reflect.DeepEqual(got, before) {
		t.Fatalf("the unconfigured play brain differs from the default util+tac:\n got %#v\nwant %#v", got, before)
	}
	// A configured one differs, so the comparison can see a change.
	if reflect.DeepEqual(controllerBrain("style=eco"), before) {
		t.Fatal("style=eco built the default brain")
	}
}

// ValidateParams is the strict check a configuration passes before a
// battle: an unknown key, a value a layer would clamp or ignore, and a
// malformed text are all refused, and a set that mixes the three layers'
// keys is accepted.
func TestValidateParamsRejectsWhatTheBrainWouldNotRead(t *testing.T) {
	if _, err := ValidateParamsText("style=eco,jitter=0,w_army=120,tower_time=1,micro=0,hn=5,pv=main,em=-40,air=0"); err != nil {
		t.Fatalf("a valid set was refused: %v", err)
	}
	if _, err := ValidateParamsText("personality=turtle,trait_towers=-40,trait_aggression=100"); err != nil {
		t.Fatalf("a valid personality was refused: %v", err)
	}
	if _, err := ValidateParamsText("personality=off,trait_raids=-100"); err != nil {
		t.Fatalf("a pinned trait without a personality was refused: %v", err)
	}
	for _, bad := range []string{
		"w_amry=120",        // unknown key
		"skill=90",          // an arena persona key: the lobby difficulty picks the persona
		"label=x",           // an arena label
		"w_army=401",        // outside the utility range (ParseParams would clamp)
		"w_army=x",          // not an integer
		"air=+0",            // not plainly spelled: tactics would read it as on
		"w_army=0120",       // not plainly spelled
		"style=rush",        // not a style
		"jitter=2",          // a variety switch is 0 or 1
		"micro=false",       // a tactics switch is 0 or 1
		"hn=0",              // tactics ignores a harass size below one
		"pv=all",            // pv takes main
		"style=eco,,x=1",    // malformed text
		"personality=rush",  // not a personality
		"personality=0",     // the draw is turned off with the word off
		"trait_towers=101",  // outside -100..100
		"trait_towers=+5",   // not plainly spelled
		"trait_tower=5",     // unknown key
		"trait_towers=high", // not an integer
	} {
		if _, err := ValidateParamsText(bad); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

// The army is tempered by the strategy it is built with: the game and
// the arena hand the tactics army the utility strategy's drawn personality
// (utility README §13.15), so its aggression and raid appetite reach the
// margins and the raid sizes.
func TestTheArmyIsTemperedByItsStrategy(t *testing.T) {
	ut, err := NewUtilTac(map[string]string{"personality": "rusher"})
	if err != nil {
		t.Fatal(err)
	}
	if tp, ok := ut.Army.P.Temper.(armyTemper); !ok || tp.st != ut.Strategy {
		t.Fatalf("the army's temper is %#v, want the brain's own strategy", ut.Army.P.Temper)
	}
	// Before the strategy has drawn, its temper is neutral.
	if got := (armyTemper{ut.Strategy}).ArmyTemper(); got != (tactics.Temper{Engage: 0, RaidPct: 100, HarassPct: 100}) {
		t.Fatalf("an undrawn personality tempers the army: %+v", got)
	}
}
