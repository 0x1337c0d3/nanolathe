package utility

import (
	"slices"
	"strings"
	"testing"

	"github.com/nanolathe-gg/nanolathe/internal/aikit"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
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

func TestUtilityNameBasedParamsLookupOnReorderedSpecs(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	for i := range cfg.Utility.Params {
		if cfg.Utility.Params[i].Name == "w_army" {
			cfg.Utility.Params[i].Default = 175
			cfg.Utility.Params[i].Max = 700
		}
	}
	slices.Reverse(cfg.Utility.Params)

	p := DefaultParamsWithConfig(cfg)
	if p.WArmy != 175 {
		t.Fatalf("reordered DefaultParamsWithConfig w_army = %d, want 175", p.WArmy)
	}
	parsed, err := ParseParamsWithConfig(cfg, map[string]string{"w_army": "650"})
	if err != nil || parsed.WArmy != 650 {
		t.Fatalf("reordered ParseParamsWithConfig w_army = %d (%v), want 650", parsed.WArmy, err)
	}
	scaleParamWithSpecs(&parsed, cfg.Utility.Params, paramIndex("w_army"), 200)
	if parsed.WArmy != 700 {
		t.Fatalf("reordered scaleParamWithSpecs clamp = %d, want 700", parsed.WArmy)
	}
}

func TestUtilityExplainReadsCustomStyleAndPersonality(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	customStyle := cfg.Utility.Styles[0]
	customStyle.Name = "blitz"
	cfg.Utility.Styles = append(cfg.Utility.Styles, customStyle)
	customArch := cfg.Utility.Personalities.Archetypes[0]
	customArch.Name = "sieger"
	cfg.Utility.Personalities.Archetypes = append(cfg.Utility.Personalities.Archetypes, customArch)

	st, _, _ := PoliciesWithConfig(cfg, DefaultParamsWithConfig(cfg))
	if err := st.SetVariety(Variety{Style: "blitz", Personality: "sieger"}); err != nil {
		t.Fatal(err)
	}
	rnd := aikit.PlayerRand(1, 0)
	k := &aikit.Kit{Map: &aikit.MapInfo{SectorW: 8, SectorH: 8, WorldW: 1024, WorldH: 1024}, Table: &aikit.Table{}, Rand: &rnd}
	b := &core.Board{K: k, O: &aikit.Obs{}}
	st.Init(b)
	var x aikit.Explain
	st.Explain(b, &x)
	joined := strings.Join(x.Notes, "\n")
	if !strings.Contains(joined, "style blitz") || !strings.Contains(joined, "personality sieger") {
		t.Fatalf("Explain notes missing custom style/personality:\n%s", joined)
	}
}

func TestUtilityRewiredSitesRespondToNonStockConfig(t *testing.T) {
	// BankPercent in homeGuardFull (econ_reach.go), defense_census.go, defense_audit.go;
	// TierCurves.Defenses and MinScore in defense_audit.go.
	cfg := content.DefaultModernAIConfig()
	cfg.Utility.Wave.BankPercent = 10
	cfg.Utility.TierCurves.Defenses = content.ModernAITierCurve{A: 10000, B: 0}
	cfg.Utility.Economy.MinScore = 500
	cfg.Utility.DefensePlan.DefCover = 50
	cfg.Utility.DefensePlan.DefLane = 256
	cfg.Utility.DefensePlan.DefCross = 10
	cfg.Utility.Growth.GrowthFallbackMinute = 1
	cfg.Utility.Economy.RetreatTicks = 10
	cfg.Utility.Economy.ReassessTicks = 10

	st, ec, pr := PoliciesWithConfig(cfg, DefaultParamsWithConfig(cfg))
	s := st.s
	s.mCap, s.mStock, s.mInc, s.mExp = 1000, 150, 100, 100 // 15%: >= 10% custom, < 60% stock
	s.armyTarget = 0
	k := &aikit.Kit{Map: &aikit.MapInfo{SectorW: 8, SectorH: 8, WorldW: 4096, WorldH: 4096}, Table: &aikit.Table{}}
	s.k = k
	b := &core.Board{K: k, O: &aikit.Obs{}, HomeX: 1000, HomeZ: 1000}
	if s.homeGuardFull(b) {
		t.Fatal("homeGuardFull returned true despite BankPercent=10 and 15% stock")
	}

	pl := ec.plan()
	pl.config = cfg
	pl.census(s, b)
	if !s.zones.audit.cen.bankWas {
		t.Fatal("defense_census bankWas = false, want true with BankPercent=10")
	}

	s.zones.audit.open = true
	s.zones.audit.owed = true
	s.zones.audit.prices = []towerPrice{{scored: true, energyShort: true, score: 100, noE: 200}}
	pl.auditThink(s, b)
	if s.zones.audit.bank[0] == 0 || s.zones.audit.bankT[0] == 0 {
		t.Fatalf("defense_audit bank=%d bankT=%d, want non-zero with BankPercent=10 and Defenses curve A=10000", s.zones.audit.bank[0], s.zones.audit.bankT[0])
	}
	if s.zones.audit.pn[0][priceEnergy] != 0 {
		t.Fatalf("defense_audit priceEnergy=%d, want 0 when MinScore=500 > noE=200", s.zones.audit.pn[0][priceEnergy])
	}

	// DefCover in defense_plan.go:886.
	pl.nGrid = 1
	pl.active = []int32{0}
	pl.zAncX, pl.zAncZ = []int32{1000}, []int32{1000}
	pl.zBuilt = [dcCount][]int64{{0}, {0}, {0}, {0}}
	pl.zFrame = [dcCount][]int64{{0}, {0}, {0}, {0}}
	pl.zCommit = [dcCount][]int64{{0}, {0}, {0}, {0}}
	pl.zCnt = [dcCount][]int32{{0}, {0}, {0}, {0}}
	pl.zCntF = [dcCount][]int32{{0}, {0}, {0}, {0}}
	pl.zAsset, pl.zAssetA = []int64{0}, []int64{0}
	pl.heatLoss, pl.heatThr = []int64{0}, []int64{0}
	pl.block = []uint32{0}
	pl.commits = []defCommit{{cls: dcGround, v: 500, x: 1100, z: 1000}} // dist 100: <= stock 450, > custom 50
	pl.atkW = []int64{0}
	pl.cRef = [dcCount]int64{100, 100, 100, 100}
	pl.finish(s, b)
	if pl.zCommit[dcGround][0] != 0 {
		t.Fatalf("DefCover=50 counted commit at dist 100: %d", pl.zCommit[dcGround][0])
	}

	// DefLane in pickWater (defense_plan.go:1321).
	pl.deficit[dcWater] = 100
	pl.cnt[dcWater] = 1
	pl.wX, pl.wZ = 2000, 2000
	s.enemyX, s.enemyZ = 3000, 2000
	pl.pickWater(s, b)
	if pl.z[dcWater] != 2000+256 {
		t.Fatalf("pickWater z=%d, want 2000+256 from DefLane=256", pl.z[dcWater])
	}

	// DefCross in defense_explain.go:42.
	pl.fresh = true
	pl.flow = make([]int64, 64)
	pl.flow[0] = 500
	pl.flowT = make([]uint32, 64)
	var x aikit.Explain
	ec.Explain(b, &x)
	if len(x.Grids) == 0 || x.Grids[0].Values[0] != 50 {
		t.Fatalf("defense_explain def_flow[0] = %v, want 50 (500 / DefCross 10)", x.Grids)
	}

	// GrowthFallbackMinute=1 and RetreatTicks=10 in economy.go.
	s.tick = 1800
	s.idleBuilders = 2
	com := &aikit.UnitInfo{Index: 0, Role: aikit.RoleCommander | aikit.RoleBuilder, Def: &content.UnitDef{}}
	damaged := &aikit.UnitInfo{Index: 1, Role: aikit.RoleFactory, Def: &content.UnitDef{}}
	b.O = &aikit.Obs{Own: []aikit.OwnUnit{
		{H: 1, Gen: 1, Info: com, X: 1000, Z: 1000, Built: true, HP: 100, MaxHP: 100, Order: aikit.OrderIdle},
		{H: 2, Gen: 1, Info: com, X: 1050, Z: 1000, Built: true, HP: 100, MaxHP: 100, Order: aikit.OrderIdle},
		{H: 3, Gen: 1, Info: damaged, X: 1100, Z: 1000, Built: true, HP: 50, MaxHP: 100},
	}}
	b.Builders = []int32{0, 1}
	b.Threat = aikit.NewGrid(k.Map)
	b.OwnPower = aikit.NewGrid(k.Map)
	s.hcap = 4
	s.commit = make([]commitment, 4)
	s.commit[1] = commitment{def: com, gen: 1, kind: cRetreat, tick: 1785}
	// Tick 1800 >= 1*1800 -> rescueIdle proceeds past growthFallbackMinute gate.
	// Retreat tick 1785, diff 15 >= RetreatTicks(10) -> retreat proceeds (not skipped as <450).
	b.Threat.V[k.Map.Sector(1000, 1000)] = 1000
	b.HomeX, b.HomeZ = 2000, 2000
	if !ec.retreat(b, 0) {
		t.Fatal("retreat blocked despite tick-c.tick=15 >= custom RetreatTicks=10")
	}

	// ReassessTicks=10 in prod_assist.go.
	s.tick = 100
	s.p.Breadth = bAssist
	con := &aikit.UnitInfo{Index: 2, Role: aikit.RoleBuilder | aikit.RoleMobile, BuildPower: 100, Def: &content.UnitDef{}}
	pr.br.init = true
	pr.br.anyFree = true
	pr.br.kind = make([]uint8, 4)
	pr.br.kind[2] = kAssistFree
	pr.br.mem = make([]assistMem, 4)
	pr.br.mem[1] = assistMem{def: con, gen: 1, target: 99, tick: 85}
	b.O.Own = []aikit.OwnUnit{{H: 1, Gen: 1, Info: con, Built: true, Order: aikit.OrderMove}}
	b.Builders = []int32{0}
	pr.commandAssists(b, 1)
	if pr.br.mem[1].tick != 100 {
		t.Fatalf("commandAssists did not reassess at age 15 with ReassessTicks=10 (tick=%d)", pr.br.mem[1].tick)
	}
}

func TestOpenReclaimNonStockPicksRecentAndZeroAllocs(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Utility.Opening.OpenClearPicks = 16
	cfg.Utility.Opening.OpenRecentN = 32

	st, ec, _ := PoliciesWithConfig(cfg, DefaultParamsWithConfig(cfg))
	s := st.s
	s.needM = 2000
	s.mStock, s.mCap, s.mInc, s.mExp = 20, 1000, 4000, 10000
	s.open.rec.w = 200
	s.tick = 3600

	var features []aikit.Feature
	for i := 0; i < 60; i++ {
		features = append(features, aikit.Feature{X: 1000 + int32(i%6)*10, Z: 1000 + int32(i/6)*10, Metal: int32(10 + i), Reclaimable: true})
	}
	b := &core.Board{O: &aikit.Obs{Features: features}, HomeX: 1000, HomeZ: 1000, Threat: aikit.NewGrid(&aikit.MapInfo{SectorW: 64, SectorH: 64})}
	jobs := s.openJobs(b.O)
	if len(jobs) == 0 || jobs[0].picks != 16 {
		t.Fatalf("openJobs picks = %d, want 16 from OpenClearPicks=16", jobs[0].picks)
	}
	for i := 0; i < 20; i++ {
		s.open.rec.sent(cfg.Utility.Opening.OpenRecentN, int32(5000+i*100), 1000, s.tick, 100)
	}
	if !s.open.rec.recentAt(cfg.Utility.Opening.OpenRecentN, cfg.Utility.Opening.OpenRecentTicks, cfg.Utility.Opening.OpenClearR, 5000, 1000, s.tick) {
		t.Fatal("OpenRecentN=32 failed to retain 20th-ago entry")
	}

	u := &aikit.OwnUnit{X: 1000, Z: 1000, Info: &aikit.UnitInfo{Speed: 40, Def: &content.UnitDef{CanReclamate: true}}}
	var d decision
	ec.evalOpenReclaim(b, u, &d)
	if n := testing.AllocsPerRun(50, func() {
		s.tick++
		d.reset(s.tick, u.Info, u.X, u.Z)
		ec.evalOpenReclaim(b, u, &d)
	}); n != 0 {
		t.Fatalf("evalOpenReclaim with OpenClearPicks=16, OpenRecentN=32 allocated %.1f times/run", n)
	}
}

func TestGatesNonStockTripsGroupsBaseRAndZeroAllocs(t *testing.T) {
	cfg := content.DefaultModernAIConfig()
	cfg.Utility.Gates.Trips = 32
	cfg.Utility.Gates.Groups = 4
	cfg.Utility.Gates.BaseR = 200

	st, ec, _ := PoliciesWithConfig(cfg, DefaultParamsWithConfig(cfg))
	if len(ec.ab.gates.trips) != 32 || len(ec.ab.gates.groups) != 4 {
		t.Fatalf("preallocated gate buffers trips=%d groups=%d, want 32, 4", len(ec.ab.gates.trips), len(ec.ab.gates.groups))
	}
	s := st.s
	gate := &aikit.UnitInfo{Index: 0, Key: "gate", Role: aikit.RoleGate, Def: &content.UnitDef{}}
	con := &aikit.UnitInfo{Index: 1, Key: "con", Role: aikit.RoleBuilder | aikit.RoleMobile, Builds: []*aikit.UnitInfo{gate}, Def: &content.UnitDef{}}
	tab := &aikit.Table{Units: []*aikit.UnitInfo{gate, con}}
	k := &aikit.Kit{Table: tab, Map: &aikit.MapInfo{WorldW: 4096, WorldH: 4096}, Persona: aikit.PersonaHard}
	s.setup(k)
	s.hcap = 4
	s.commit = make([]commitment, 4)
	s.commit[1] = commitment{def: con, gen: 1, kind: cGate, x: 1500, z: 1000, tick: s.tick} // dist 500: <= stock 1200, > custom BaseR 200
	b := &core.Board{K: k, HomeX: 1000, HomeZ: 1000, Builders: []int32{0}, O: &aikit.Obs{Own: []aikit.OwnUnit{{H: 1, Gen: 1, Info: con, Order: aikit.OrderMove}}}}
	base, fwd := ec.gatePlans(b)
	if base || !fwd {
		t.Fatalf("gatePlans with BaseR=200 got base=%v fwd=%v, want false true", base, fwd)
	}
	if n := testing.AllocsPerRun(50, func() {
		s.tick++
		ec.gates(b)
	}); n != 0 {
		t.Fatalf("gates(b) allocated %.1f times/run after PoliciesWithConfig", n)
	}
}
