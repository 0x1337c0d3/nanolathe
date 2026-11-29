package content

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

//go:embed gamedata/modern_ai.lua
var embeddedModernAILua []byte

// EmbeddedModernAILua returns a fresh copy of the embedded stock
// gamedata/modern_ai.lua source.
func EmbeddedModernAILua() []byte {
	return bytes.Clone(embeddedModernAILua)
}

// ModernAIConfig holds all load-time Modern AI tuning tables, parameters,
// thresholds, difficulty personas, and optional per-unit overrides compiled
// from gamedata/modern_ai.lua (or the embedded stock fallback).
// All numeric fields are pure deterministic integers or booleans (never float64).
type ModernAIConfig struct {
	SchemaVersion int32                  `json:"schema_version"`
	Personas      ModernAIPersonas       `json:"personas"`
	Utility       ModernAIUtilityConfig  `json:"utility"`
	Tactics       ModernAITacticsConfig  `json:"tactics"`
	Survival      ModernAISurvivalConfig `json:"survival"`
	UnitOverrides []ModernAIUnitOverride `json:"unit_overrides,omitempty"`
}

type ModernAIPersonas struct {
	Easy   ModernAIPersona `json:"easy"`
	Medium ModernAIPersona `json:"medium"`
	Hard   ModernAIPersona `json:"hard"`
	Max    ModernAIPersona `json:"max"`
}

type ModernAIPersona struct {
	ThinkEvery uint32 `json:"think_every"`
	Reaction   uint32 `json:"reaction"`
	APM        int32  `json:"apm"`
	Burst      int32  `json:"burst"`
	Attention  int32  `json:"attention"`
	Skill      int32  `json:"skill"`
	Ambition   int32  `json:"ambition"`
}

type ModernAIUtilityConfig struct {
	Params          []ModernAIParamSpec        `json:"params"`
	TierCurves      ModernAITierCurves         `json:"tier_curves"`
	AmbitionScales  []ModernAIAmbitionScale    `json:"ambition_scales"`
	Wave            ModernAIWaveConfig         `json:"wave"`
	FamilyShares    ModernAIFamilyShares       `json:"family_shares"`
	Styles          []ModernAIStyle            `json:"styles"`
	OpeningJitter   []ModernAIPerturb          `json:"opening_jitter"`
	VarietyDefaults ModernAIVarietyDefaults    `json:"variety_defaults"`
	Personalities   ModernAIPersonalities      `json:"personalities"`
	Expand          ModernAIExpandConfig       `json:"expand"`
	DefenseTime     ModernAIDefenseTimeConfig  `json:"defense_time"`
	DefenseFront    ModernAIDefenseFrontConfig `json:"defense_front"`
	DefensePlan     ModernAIDefensePlanConfig  `json:"defense_plan"`
	Army            ModernAIArmyConfig         `json:"army"`
	Growth          ModernAIGrowthConfig       `json:"growth"`
	Economy         ModernAIEconomyConfig      `json:"economy"`
	Production      ModernAIProductionConfig   `json:"production"`
	Opening         ModernAIOpeningConfig      `json:"opening"`
	Cloak           ModernAICloakConfig        `json:"cloak"`
	Gates           ModernAIGatesConfig        `json:"gates"`
	Upgrades        ModernAIUpgradesConfig     `json:"upgrades"`
}

type ModernAIParamSpec struct {
	Name    string `json:"name"`
	Default int32  `json:"default"`
	Min     int32  `json:"min"`
	Max     int32  `json:"max"`
	Doc     string `json:"doc"`
}

type ModernAITierCurves struct {
	Extractors   ModernAITierCurve `json:"extractors"`
	Constructors ModernAITierCurve `json:"constructors"`
	Factories    ModernAITierCurve `json:"factories"`
	Defenses     ModernAITierCurve `json:"defenses"`
	Army         ModernAITierCurve `json:"army"`
}

type ModernAITierCurve struct {
	A int64 `json:"a"`
	B int64 `json:"b"`
}

type ModernAIAmbitionScale struct {
	Name string `json:"name"`
	Low  int32  `json:"low"`
	Quad bool   `json:"quad"`
}

type ModernAIWaveConfig struct {
	WaveShare        int32 `json:"wave_share"`
	WaveFloor        int32 `json:"wave_floor"`
	WaveJitLo        int32 `json:"wave_jit_lo"`
	WaveJitHi        int32 `json:"wave_jit_hi"`
	AttackSpotIncome int64 `json:"attack_spot_income"`
	AttackIncomeLo   int64 `json:"attack_income_lo"`
	FloorFactories   int64 `json:"floor_factories"`
	FloorExtractors  int64 `json:"floor_extractors"`
	FloorArmy        int64 `json:"floor_army"`
	BankPercent      int32 `json:"bank_percent"`
	OpeningTicks     int32 `json:"opening_ticks"`
}

type ModernAIFamilyShares struct {
	Kbot    int32 `json:"kbot"`
	Vehicle int32 `json:"vehicle"`
	Air     int32 `json:"air"`
	Ship    int32 `json:"ship"`
}

type ModernAIStyle struct {
	Name    string               `json:"name"`
	Weight  int32                `json:"weight"`
	Doc     string               `json:"doc"`
	Mods    []ModernAIPerturb    `json:"mods,omitempty"`
	Lead    [5]int32             `json:"lead"`
	AttLag  int32                `json:"att_lag"`
	FamTilt ModernAIFamilyShares `json:"fam_tilt"`
}

type ModernAIPerturb struct {
	Name string `json:"name"`
	Pct  int32  `json:"pct"`
}

type ModernAIVarietyDefaults struct {
	Style       string `json:"style"`
	Jitter      bool   `json:"jitter"`
	TowerTime   bool   `json:"tower_time"`
	WideBase    bool   `json:"wide_base"`
	OpenReclaim int32  `json:"open_reclaim"`
	OpenArmy    int32  `json:"open_army"`
	Personality string `json:"personality"`
}

type ModernAIPersonalities struct {
	TraitMax     int32                `json:"trait_max"`
	TraitHalf    int32                `json:"trait_half"`
	TraitNoise   int32                `json:"trait_noise"`
	SteadyLean   int32                `json:"steady_lean"`
	AggrLaunchLo int32                `json:"aggr_launch_lo"`
	AggrLaunchHi int32                `json:"aggr_launch_hi"`
	AggrEngage   int32                `json:"aggr_engage"`
	RaidSplitLo  int32                `json:"raid_split_lo"`
	RaidSplitHi  int32                `json:"raid_split_hi"`
	RaidHarassLo int32                `json:"raid_harass_lo"`
	RaidHarassHi int32                `json:"raid_harass_hi"`
	Archetypes   []ModernAIArchetype  `json:"archetypes"`
	TraitParams  []ModernAITraitParam `json:"trait_params"`
}

type ModernAIArchetype struct {
	Name   string   `json:"name"`
	Doc    string   `json:"doc"`
	Centre [8]int32 `json:"centre"`
}

type ModernAITraitParam struct {
	Trait string `json:"trait"`
	Name  string `json:"name"`
	Lo    int32  `json:"lo"`
	Hi    int32  `json:"hi"`
}

type ModernAIExpandConfig struct {
	PaceNeed     int64 `json:"pace_need"`
	ConsRamp     int64 `json:"cons_ramp"`
	RoomCons     int64 `json:"room_cons"`
	ConsRatio    int64 `json:"cons_ratio"`
	ContestTerr  int64 `json:"contest_terr"`
	ContestMult  int64 `json:"contest_mult"`
	ContestPower int64 `json:"contest_power"`
	HoldR        int32 `json:"hold_r"`
	FacIncome    int64 `json:"fac_income"`
	SpendPer     int64 `json:"spend_per"`
	SpendMax     int64 `json:"spend_max"`
}

type ModernAIDefenseTimeConfig struct {
	TimeEarly int64 `json:"time_early"`
	TimeFull  int64 `json:"time_full"`
	TimeFade  int64 `json:"time_fade"`
	TimeZones int32 `json:"time_zones"`
	TimeCap   int64 `json:"time_cap"`
}

type ModernAIDefenseFrontConfig struct {
	FrontMixLo int64 `json:"front_mix_lo"`
	FrontMixHi int64 `json:"front_mix_hi"`
	FrontEarly int64 `json:"front_early"`
	FrontLate  int64 `json:"front_late"`
}

type ModernAIDefensePlanConfig struct {
	DefZone      int32 `json:"def_zone"`
	DefCover     int32 `json:"def_cover"`
	DefStrategic int32 `json:"def_strategic"`
	DefAhead     int32 `json:"def_ahead"`
	DefLane      int32 `json:"def_lane"`
	DefFacClear  int32 `json:"def_fac_clear"`
	DefFacExit   int32 `json:"def_fac_exit"`
	DefSpace     int32 `json:"def_space"`
	DefGap       int32 `json:"def_gap"`
	DefBank      int64 `json:"def_bank"`
	DefRefSecs   int64 `json:"def_ref_secs"`
	DefWRef      int64 `json:"def_w_ref"`
	DefWMax      int64 `json:"def_w_max"`
	DefWeight    int64 `json:"def_weight"`
	DefTau       int64 `json:"def_tau"`
	DefTauAtk    int64 `json:"def_tau_atk"`
	DefFresh     int32 `json:"def_fresh"`
	DefLossTopUp int64 `json:"def_loss_top_up"`
	DefComBonus  int64 `json:"def_com_bonus"`
	DefCross     int64 `json:"def_cross"`
	DefTauFlow   int64 `json:"def_tau_flow"`
	DefFlowShare int64 `json:"def_flow_share"`
	DefFlowReach int32 `json:"def_flow_reach"`
	DefFlowMin   int64 `json:"def_flow_min"`
}

type ModernAIArmyConfig struct {
	FacIncome  int64 `json:"fac_income"`
	YieldMul   int64 `json:"yield_mul"`
	YieldNeed  int64 `json:"yield_need"`
	FacNeed    int64 `json:"fac_need"`
	FacNeedMax int64 `json:"fac_need_max"`
	FacFrom    int32 `json:"fac_from"`
	TypeVR     int64 `json:"type_vr"`
	AtkFull    int64 `json:"atk_full"`
	PlaceLo    int64 `json:"place_lo"`
	ValShare   int64 `json:"val_share"`
	ComBonus   int64 `json:"com_bonus"`
	SurCovLo   int64 `json:"sur_cov_lo"`
	SurCovHi   int64 `json:"sur_cov_hi"`
	SurThreat  int64 `json:"sur_threat"`
}

type ModernAIGrowthConfig struct {
	ConsPerMexLo         int64 `json:"cons_per_mex_lo"`
	ConsPerMexHi         int64 `json:"cons_per_mex_hi"`
	FacIncome            int64 `json:"fac_income"`
	ExpandCons           int64 `json:"expand_cons"`
	MexNeedFloor         int64 `json:"mex_need_floor"`
	CapLiftPercent       int64 `json:"cap_lift_percent"`
	SecondFacAt          int64 `json:"second_fac_at"`
	GrowSafeRatio        int64 `json:"grow_safe_ratio"`
	GrowFrom             int32 `json:"grow_from"`
	SurplusCov           int64 `json:"surplus_cov"`
	GrowthFallbackMinute int32 `json:"growth_fallback_minute"`
}

type ModernAIEconomyConfig struct {
	MakerStallRest int32 `json:"maker_stall_rest"`
	MinScore       int64 `json:"min_score"`
	ReassessTicks  int32 `json:"reassess_ticks"`
	RetreatTicks   int32 `json:"retreat_ticks"`
	ComAway        int32 `json:"com_away"`
	ComLeashSpots  int32 `json:"com_leash_spots"`
}

type ModernAIProductionConfig struct {
	MaxScouts           int32 `json:"max_scouts"`
	ConstructorIdleStop int32 `json:"constructor_idle_stop"`
	FirstConsNeed       int64 `json:"first_cons_need"`
	MexPowerLo          int64 `json:"mex_power_lo"`
	MexPowerHi          int64 `json:"mex_power_hi"`
}

type ModernAIOpeningConfig struct {
	OpenClearR      int32 `json:"open_clear_r"`
	OpenClearPicks  int32 `json:"open_clear_picks"`
	OpenRefRate     int64 `json:"open_ref_rate"`
	OpenRateCap     int64 `json:"open_rate_cap"`
	OpenReclaimFull int32 `json:"open_reclaim_full"`
	OpenReclaimEnd  int32 `json:"open_reclaim_end"`
	OpenRecentTicks int32 `json:"open_recent_ticks"`
	OpenRecentN     int32 `json:"open_recent_n"`
	OpenStallHi     int64 `json:"open_stall_hi"`
	OpenReclaimW    int32 `json:"open_reclaim_w"`
}

type ModernAICloakConfig struct {
	Runway     int64 `json:"runway"`
	ReserveDiv int64 `json:"reserve_div"`
	Hold       int32 `json:"hold"`
	Dwell      int32 `json:"dwell"`
}

type ModernAIGatesConfig struct {
	Weight      int64 `json:"weight"`
	FrontWeight int64 `json:"front_weight"`
	MinSpan     int64 `json:"min_span"`
	Back        int32 `json:"back"`
	BaseR       int32 `json:"base_r"`
	BaseFront   int32 `json:"base_front"`
	BaseSide    int32 `json:"base_side"`
	IncomeSecs  int64 `json:"income_secs"`
	From        int32 `json:"from"`
	LinkTicks   int32 `json:"link_ticks"`
	Save        int64 `json:"save"`
	Detour      int64 `json:"detour"`
	PadR        int32 `json:"pad_r"`
	Onward      int32 `json:"onward"`
	Trips       int32 `json:"trips"`
	EntryR      int32 `json:"entry_r"`
	CaptureWait int32 `json:"capture_wait"`
	Resend      int32 `json:"resend"`
	RetryR      int32 `json:"retry_r"`
	RetryTicks  int32 `json:"retry_ticks"`
	InFlight    int32 `json:"in_flight"`
	FlightTicks int32 `json:"flight_ticks"`
	DemandTicks int32 `json:"demand_ticks"`
	DemandUnits int32 `json:"demand_units"`
	RebuildRest int32 `json:"rebuild_rest"`
	Groups      int32 `json:"groups"`
}

type ModernAIUpgradesConfig struct {
	ModuleWeight int64 `json:"module_weight"`
}

type ModernAITacticsConfig struct {
	Keys     []ModernAITacticsKey         `json:"keys"`
	Defaults ModernAITacticsDefaults      `json:"defaults"`
	Army     ModernAITacticsArmyConfig    `json:"army"`
	Squad    ModernAITacticsSquadConfig   `json:"squad"`
	Walls    ModernAITacticsWallsConfig   `json:"walls"`
	Support  ModernAITacticsSupportConfig `json:"support"`
	Air      ModernAITacticsAirConfig     `json:"air"`
	Unseen   ModernAITacticsUnseenConfig  `json:"unseen"`
	Naval    ModernAITacticsNavalConfig   `json:"naval"`
}

type ModernAITacticsKey struct {
	Name string `json:"name"`
	Knob bool   `json:"knob"`
	Min  int64  `json:"min"`
}

type ModernAITacticsDefaults struct {
	Route       bool  `json:"route"`
	Micro       bool  `json:"micro"`
	Raid        bool  `json:"raid"`
	Defend      bool  `json:"defend"`
	Escort      bool  `json:"escort"`
	Budget      bool  `json:"budget"`
	Air         bool  `json:"air"`
	Naval       bool  `json:"naval"`
	Posture     bool  `json:"posture"`
	AggrSlope   int64 `json:"aggr_slope"`
	Passage     bool  `json:"passage"`
	Unseen      bool  `json:"unseen"`
	Harass      bool  `json:"harass"`
	HarassUnits int32 `json:"harass_units"`
	HarassValue int64 `json:"harass_value"`
	Probe       bool  `json:"probe"`
	Tour        bool  `json:"tour"`
	Warn        bool  `json:"warn"`
	Walls       bool  `json:"walls"`
}

type ModernAITacticsArmyConfig struct {
	EngageMarginBase   int64 `json:"engage_margin_base"`
	EngageSkillCoeff   int64 `json:"engage_skill_coeff"`
	RetreatMarginBase  int64 `json:"retreat_margin_base"`
	RetreatSkillCoeff  int64 `json:"retreat_skill_coeff"`
	RaidMargin         int64 `json:"raid_margin"`
	RaidOnValue        int64 `json:"raid_on_value"`
	RaidOffValue       int64 `json:"raid_off_value"`
	DefendOnValue      int64 `json:"defend_on_value"`
	DefendOffValue     int64 `json:"defend_off_value"`
	StandingGuardFrom  int32 `json:"standing_guard_from"`
	StandingGuardShare int64 `json:"standing_guard_share"`
	ThreatTicks        int64 `json:"threat_ticks"`
	MainResponseValue  int64 `json:"main_response_value"`
	GatherDanger       int32 `json:"gather_danger"`
	ApproachHold       int64 `json:"approach_hold"`
	ApproachAway       int32 `json:"approach_away"`
	ApproachFight      int32 `json:"approach_fight"`
	CommanderValue     int64 `json:"commander_value"`
	CommanderDPSBonus  int64 `json:"commander_dps_bonus"`
	BlipDPS            int64 `json:"blip_dps"`
	BlipHP             int64 `json:"blip_hp"`
	BlipRange          int64 `json:"blip_range"`
	BlipValue          int64 `json:"blip_value"`
	AggrMaxShift       int64 `json:"aggr_max_shift"`
}

type ModernAITacticsSquadConfig struct {
	MinLaunchValue int64 `json:"min_launch_value"`
	MinLaunchUnits int32 `json:"min_launch_units"`
	GatheredShare  int64 `json:"gathered_share"`
	StageRadius    int32 `json:"stage_radius"`
	StageWait      int32 `json:"stage_wait"`
	RetreatWait    int32 `json:"retreat_wait"`
	CoolTicks      int32 `json:"cool_ticks"`
	StragglerDist  int32 `json:"straggler_dist"`
	ExploreValue   int64 `json:"explore_value"`
	StartStale     int32 `json:"start_stale"`
	CorridorWidth  int32 `json:"corridor_width"`
	RepulseTicks   int32 `json:"repulse_ticks"`
	MaxRepulses    int32 `json:"max_repulses"`
	StageSlack     int32 `json:"stage_slack"`
	ReinforceValue int64 `json:"reinforce_value"`
	SkillWithdraw  int32 `json:"skill_withdraw"`
	SkillFocus     int32 `json:"skill_focus"`
	WithdrawPct    int32 `json:"withdraw_pct"`
	WithdrawValue  int32 `json:"withdraw_value"`
}

type ModernAITacticsWallsConfig struct {
	HeldNear            int32 `json:"held_near"`
	BreachProgress      int32 `json:"breach_progress"`
	BreachReach         int32 `json:"breach_reach"`
	BreachOwn           int32 `json:"breach_own"`
	BreachLoss          int64 `json:"breach_loss"`
	HoldBack            int32 `json:"hold_back"`
	BreachGiveUp        int32 `json:"breach_give_up"`
	WallLinger          int32 `json:"wall_linger"`
	HeldTicksBase       int32 `json:"held_ticks_base"`
	HeldTicksSkillCoeff int32 `json:"held_ticks_skill_coeff"`
}

type ModernAITacticsSupportConfig struct {
	ScoutsMax    int32 `json:"scouts_max"`
	SupportStray int32 `json:"support_stray"`
	SupportRetry int32 `json:"support_retry"`
}

type ModernAITacticsAirConfig struct {
	MinStrikeWing int32 `json:"min_strike_wing"`
	StrikeWaitMax int32 `json:"strike_wait_max"`
	StrikeMargin  int64 `json:"strike_margin"`
	StrikeLinger  int32 `json:"strike_linger"`
	StrikeRetreat int64 `json:"strike_retreat"`
	RallyRadius   int32 `json:"rally_radius"`
	StrikeChain   int32 `json:"strike_chain"`
	AAExposure    int64 `json:"aa_exposure"`
	AAMemTicks    int32 `json:"aa_mem_ticks"`
	AirSeenTicks  int32 `json:"air_seen_ticks"`
	FighterTol    int32 `json:"fighter_tol"`
	ScoutStale    int32 `json:"scout_stale"`
	ComFresh      int32 `json:"com_fresh"`
	ComPasses     int64 `json:"com_passes"`
}

type ModernAITacticsUnseenConfig struct {
	LandMemTicks int32 `json:"land_mem_ticks"`
	CalPrior     int64 `json:"cal_prior"`
	LandReserveR int32 `json:"land_reserve_r"`
}

type ModernAITacticsNavalConfig struct {
	NavalReach        int32 `json:"naval_reach"`
	WaterSearch       int32 `json:"water_search"`
	NavalExploreValue int64 `json:"naval_explore_value"`
	NavalMargin       int64 `json:"naval_margin"`
}

type ModernAISurvivalConfig struct {
	Params    []ModernAIParamSpec       `json:"params"`
	Defaults  []ModernAIKV              `json:"defaults"`
	Constants ModernAISurvivalConstants `json:"constants"`
}

type ModernAIKV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type ModernAISurvivalConstants struct {
	EconFacing       int64 `json:"econ_facing"`
	DefendShare      int64 `json:"defend_share"`
	BlastClear       int64 `json:"blast_clear"`
	HumanRoom        int32 `json:"human_room"`
	TowerStart       int32 `json:"tower_start"`
	TowerRoom        int64 `json:"tower_room"`
	ArmyReach        int64 `json:"army_reach"`
	JobTimeout       int32 `json:"job_timeout"`
	BuildTimeout     int32 `json:"build_timeout"`
	CommanderTowers  int32 `json:"commander_towers"`
	BankedLong       int32 `json:"banked_long"`
	MaxFresh         int32 `json:"max_fresh"`
	RepairBlockTicks int32 `json:"repair_block_ticks"`
	RefugeTicks      int32 `json:"refuge_ticks"`
	RefugeNear       int32 `json:"refuge_near"`
	RefugeBack       int32 `json:"refuge_back"`
	ComLeash         int32 `json:"com_leash"`
	LeashAlert       int32 `json:"leash_alert"`
	LeashWarn        int32 `json:"leash_warn"`
	RestTicks        int32 `json:"rest_ticks"`
	RestLong         int32 `json:"rest_long"`
	RestStreak       int32 `json:"rest_streak"`
}

type ModernAIUnitOverride struct {
	Key            string `json:"key"`
	Ban            bool   `json:"ban,omitempty"`
	HasRoleMask    bool   `json:"has_role_mask,omitempty"`
	RoleMask       uint32 `json:"role_mask,omitempty"`
	AddRoleMask    uint32 `json:"add_role_mask,omitempty"`
	RemoveRoleMask uint32 `json:"remove_role_mask,omitempty"`
	WeightPermille int32  `json:"weight_permille"`
	DPSPermille    int32  `json:"dps_permille"`
}

const modernAILogicalPath = "gamedata/modern_ai.lua"

var (
	defaultModernAIOnce   sync.Once
	defaultModernAICfg    *ModernAIConfig
	defaultModernAIDigest [32]byte
	defaultModernAIErr    error
)

// DefaultModernAIConfig returns a clone of the stock Modern AI configuration
// compiled from the embedded gamedata/modern_ai.lua fallback.
func DefaultModernAIConfig() *ModernAIConfig {
	defaultModernAIOnce.Do(func() {
		cfg, err := decodeModernAIBytes(EmbeddedModernAILua(), nil, luadata.DefaultLimits(), &ModernAIConfig{SchemaVersion: 1}, false)
		if err != nil {
			defaultModernAIErr = err
			return
		}
		defaultModernAICfg = cfg
		defaultModernAIDigest = modernAISemanticDigest(cfg)
	})
	if defaultModernAIErr != nil {
		panic(fmt.Sprintf("nanolathe: embedded %s invalid: %v", modernAILogicalPath, defaultModernAIErr))
	}
	return defaultModernAICfg.Clone()
}

// CompileModernAI compiles Modern AI configuration from gamedata/modern_ai.lua
// in fs, falling back to the embedded stock configuration when absent.
func CompileModernAI(fs vfs.FSOps) (*ModernAIConfig, error) {
	cfg, _, err := compileModernAIWithDeps(fs)
	return cfg, err
}

// IsStockDefault reports whether cfg matches the embedded stock default
// Modern AI configuration bit-for-bit.
func (c *ModernAIConfig) IsStockDefault() bool {
	if c == nil {
		return true
	}
	_ = DefaultModernAIConfig()
	return modernAISemanticDigest(c) == defaultModernAIDigest
}

// Equal reports whether c and other represent identical Modern AI
// configurations (treating nil as equivalent to the stock default).
func (c *ModernAIConfig) Equal(other *ModernAIConfig) bool {
	if c == other {
		return true
	}
	if c == nil {
		return other.IsStockDefault()
	}
	if other == nil {
		return c.IsStockDefault()
	}
	return modernAISemanticDigest(c) == modernAISemanticDigest(other)
}

// Clone returns a deep copy of c (or nil when c is nil).
func (c *ModernAIConfig) Clone() *ModernAIConfig {
	if c == nil {
		return nil
	}
	out := *c
	out.Utility.Params = slices.Clone(c.Utility.Params)
	out.Utility.AmbitionScales = slices.Clone(c.Utility.AmbitionScales)
	if c.Utility.Styles != nil {
		out.Utility.Styles = make([]ModernAIStyle, len(c.Utility.Styles))
		for i, st := range c.Utility.Styles {
			st.Mods = slices.Clone(st.Mods)
			out.Utility.Styles[i] = st
		}
	}
	out.Utility.OpeningJitter = slices.Clone(c.Utility.OpeningJitter)
	out.Utility.Personalities.Archetypes = slices.Clone(c.Utility.Personalities.Archetypes)
	out.Utility.Personalities.TraitParams = slices.Clone(c.Utility.Personalities.TraitParams)
	out.Tactics.Keys = slices.Clone(c.Tactics.Keys)
	out.Survival.Params = slices.Clone(c.Survival.Params)
	out.Survival.Defaults = slices.Clone(c.Survival.Defaults)
	out.UnitOverrides = slices.Clone(c.UnitOverrides)
	return &out
}

// WithModernAI returns a shallow copy of c with ModernAI updated to cfg
// (defaulting nil to DefaultModernAIConfig()) and Hash recomputed.
func (c *Catalog) WithModernAI(cfg *ModernAIConfig) *Catalog {
	if c == nil {
		return nil
	}
	out := *c
	if cfg == nil {
		out.ModernAI = DefaultModernAIConfig()
	} else {
		out.ModernAI = cfg.Clone()
	}
	out.modernAIDeps = nil
	out.Hash = catalogHash(&out)
	return &out
}

type recordingFS struct {
	inner vfs.FSOps
	reads map[string]struct{}
}

func newRecordingFS(inner vfs.FSOps) *recordingFS {
	return &recordingFS{inner: inner, reads: make(map[string]struct{})}
}

func (r *recordingFS) record(name string) {
	if r == nil {
		return
	}
	clean := strings.TrimLeft(strings.ReplaceAll(name, "\\", "/"), "/")
	r.reads[strings.ToLower(clean)] = struct{}{}
}

func (r *recordingFS) Open(name string) (vfs.File, error) {
	f, err := r.inner.Open(name)
	if err == nil {
		r.record(name)
	}
	return f, err
}

func (r *recordingFS) ReadFileLimit(name string, max int64) ([]byte, error) {
	b, err := r.inner.ReadFileLimit(name, max)
	if err == nil {
		r.record(name)
	}
	return b, err
}

func (r *recordingFS) ReadDir(name string) ([]vfs.EntryInfo, error) {
	return r.inner.ReadDir(name)
}

func (r *recordingFS) Stat(name string) (vfs.EntryInfo, error) {
	return r.inner.Stat(name)
}

func (r *recordingFS) CacheStamp(name string) (string, error) {
	return r.inner.CacheStamp(name)
}

func (r *recordingFS) Sources(name string) []vfs.EntryInfo {
	if lister, ok := r.inner.(interface{ Sources(string) []vfs.EntryInfo }); ok {
		return lister.Sources(name)
	}
	return nil
}

func (r *recordingFS) ProviderIDs() []string {
	if lister, ok := r.inner.(interface{ ProviderIDs() []string }); ok {
		return lister.ProviderIDs()
	}
	return nil
}

func (r *recordingFS) sortedDeps() []string {
	if r == nil || len(r.reads) == 0 {
		return nil
	}
	out := make([]string, 0, len(r.reads))
	for k := range r.reads {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func compileModernAIWithDeps(fs vfs.FSOps) (*ModernAIConfig, []string, error) {
	if fs == nil {
		return DefaultModernAIConfig(), nil, nil
	}
	limits := luadata.DefaultLimits()
	src, err := fs.ReadFileLimit(modernAILogicalPath, int64(limits.MaxBytes))
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return DefaultModernAIConfig(), nil, nil
		}
		if errors.Is(err, vfs.ErrTooLarge) {
			return nil, nil, luadata.WithContext(fs, &luadata.Error{
				Kind:        luadata.ErrLimit,
				LogicalPath: modernAILogicalPath,
				Msg:         fmt.Sprintf("file exceeds MaxBytes limit (%d)", limits.MaxBytes),
				Cause:       err,
			}, modernAILogicalPath)
		}
		return nil, nil, luadata.WithContext(fs, err, modernAILogicalPath)
	}
	rec := newRecordingFS(fs)
	rec.record(modernAILogicalPath)
	base := DefaultModernAIConfig()
	cfg, err := decodeModernAIBytes(src, rec, limits, base, true)
	if err != nil {
		return nil, nil, err
	}
	return cfg, rec.sortedDeps(), nil
}

func decodeModernAIBytes(src []byte, fs vfs.FSOps, limits luadata.Limits, base *ModernAIConfig, allowPartial bool) (*ModernAIConfig, error) {
	val, err := luadata.Eval(src, modernAILogicalPath, fs, limits)
	if err != nil {
		return nil, err
	}
	tbl, ok := val.AsTable()
	if !ok {
		return nil, luadata.WithContext(fs, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: modernAILogicalPath,
			Msg:         fmt.Sprintf("modern_ai.lua must return a table, got %s", val.Kind()),
		}, modernAILogicalPath)
	}
	if base == nil {
		base = &ModernAIConfig{SchemaVersion: 1}
	}
	if err := decodeModernAIRoot(tbl, base, allowPartial); err != nil {
		var luaErr *luadata.Error
		if errors.As(err, &luaErr) && (luaErr.LogicalPath == "" || luaErr.LogicalPath == modernAILogicalPath) {
			err = luadata.WithSourceSnippet(err, src)
		}
		return nil, luadata.WithContext(fs, err, modernAILogicalPath)
	}
	return base, nil
}

var roleNameToBit = map[string]uint32{
	"commander":   1 << 0,
	"builder":     1 << 1,
	"factory":     1 << 2,
	"extractor":   1 << 3,
	"energy":      1 << 4,
	"metal_maker": 1 << 5,
	"metalmaker":  1 << 5,
	"storage":     1 << 6,
	"radar":       1 << 7,
	"sonar":       1 << 8,
	"jammer":      1 << 9,
	"defense":     1 << 10,
	"combat":      1 << 11,
	"air":         1 << 12,
	"naval":       1 << 13,
	"hover":       1 << 14,
	"amphibious":  1 << 15,
	"scout":       1 << 16,
	"anti_air":    1 << 17,
	"antiair":     1 << 17,
	"artillery":   1 << 18,
	"transport":   1 << 19,
	"bomber":      1 << 20,
	"fighter":     1 << 21,
	"kamikaze":    1 << 22,
	"mobile":      1 << 23,
	"assist":      1 << 24,
	"stockpile":   1 << 25,
	"interceptor": 1 << 26,
	"module":      1 << 27,
	"upgrade":     1 << 28,
	"gate":        1 << 29,
}

func rejectUnknownKeys(t *luadata.Table, allowed ...string) error {
	if t == nil {
		return nil
	}
	for _, e := range t.Entries() {
		k, ok := e.Key.AsString()
		if !ok {
			return &luadata.Error{
				Kind:   luadata.ErrType,
				Line:   e.Line,
				Column: e.Column,
				Msg:    fmt.Sprintf("expected string table key, got %s", e.Key.Kind()),
			}
		}
		if !slices.Contains(allowed, k) {
			return &luadata.Error{
				Kind:   luadata.ErrType,
				Line:   e.Line,
				Column: e.Column,
				Msg:    fmt.Sprintf("unknown field %q", k),
			}
		}
	}
	return nil
}

func fieldTable(t *luadata.Table, key string, required bool) (*luadata.Table, error) {
	if required {
		return luadata.RequireTable(t, key)
	}
	return luadata.TableOr(t, key, nil)
}

func i32Field(t *luadata.Table, key string, minV, maxV, def int32, required bool) (int32, error) {
	if required {
		v, err := luadata.RequireInt32(t, key)
		if err != nil {
			return 0, err
		}
		if v < minV || v > maxV {
			_, line, col, _ := t.GetWithPos(luadata.String(key))
			return 0, &luadata.Error{
				Kind:   luadata.ErrType,
				Line:   line,
				Column: col,
				Msg:    fmt.Sprintf("field %q: value %d out of range [%d, %d]", key, v, minV, maxV),
			}
		}
		return v, nil
	}
	return luadata.Int32Range(t, key, minV, maxV, def)
}

func u32Field(t *luadata.Table, key string, minV, maxV uint32, def uint32, required bool) (uint32, error) {
	if required {
		v, err := luadata.RequireInt64(t, key)
		if err != nil {
			return 0, err
		}
		if v < int64(minV) || v > int64(maxV) {
			_, line, col, _ := t.GetWithPos(luadata.String(key))
			return 0, &luadata.Error{
				Kind:   luadata.ErrType,
				Line:   line,
				Column: col,
				Msg:    fmt.Sprintf("field %q: value %d out of range [%d, %d]", key, v, minV, maxV),
			}
		}
		return uint32(v), nil
	}
	v, err := luadata.Int64Or(t, key, int64(def))
	if err != nil {
		return 0, err
	}
	if v < int64(minV) || v > int64(maxV) {
		_, line, col, _ := t.GetWithPos(luadata.String(key))
		return 0, &luadata.Error{
			Kind:   luadata.ErrType,
			Line:   line,
			Column: col,
			Msg:    fmt.Sprintf("field %q: value %d out of range [%d, %d]", key, v, minV, maxV),
		}
	}
	return uint32(v), nil
}

func i64Field(t *luadata.Table, key string, minV, maxV, def int64, required bool) (int64, error) {
	var v int64
	var err error
	if required {
		v, err = luadata.RequireInt64(t, key)
	} else {
		v, err = luadata.Int64Or(t, key, def)
	}
	if err != nil {
		return 0, err
	}
	if v < minV || v > maxV {
		_, line, col, _ := t.GetWithPos(luadata.String(key))
		return 0, &luadata.Error{
			Kind:   luadata.ErrType,
			Line:   line,
			Column: col,
			Msg:    fmt.Sprintf("field %q: value %d out of range [%d, %d]", key, v, minV, maxV),
		}
	}
	return v, nil
}

func boolField(t *luadata.Table, key string, def bool, required bool) (bool, error) {
	if required {
		val, line, col, ok := t.GetWithPos(luadata.String(key))
		if !ok || val.IsNil() {
			return false, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("field %q: required boolean missing", key)}
		}
		b, ok := val.AsBool()
		if !ok {
			return false, &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("field %q: expected boolean, got %s", key, val.Kind())}
		}
		return b, nil
	}
	return luadata.BoolOr(t, key, def)
}

func strField(t *luadata.Table, key string, def string, required bool) (string, error) {
	if required {
		return luadata.RequireString(t, key)
	}
	return luadata.StringOr(t, key, def)
}

func decodeModernAIRoot(t *luadata.Table, cfg *ModernAIConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "schema_version", "personas", "utility", "tactics", "survival", "unit_overrides"); err != nil {
		return err
	}
	sv, err := i32Field(t, "schema_version", 1, 1, cfg.SchemaVersion, !allowPartial)
	if err != nil {
		return err
	}
	cfg.SchemaVersion = sv

	if pt, err := fieldTable(t, "personas", !allowPartial); err != nil {
		return err
	} else if pt != nil {
		if err := decodePersonas(pt, &cfg.Personas, allowPartial); err != nil {
			return err
		}
	}
	if ut, err := fieldTable(t, "utility", !allowPartial); err != nil {
		return err
	} else if ut != nil {
		if err := decodeUtility(ut, &cfg.Utility, allowPartial); err != nil {
			return err
		}
	}
	if tt, err := fieldTable(t, "tactics", !allowPartial); err != nil {
		return err
	} else if tt != nil {
		if err := decodeTactics(tt, &cfg.Tactics, allowPartial); err != nil {
			return err
		}
	}
	if st, err := fieldTable(t, "survival", !allowPartial); err != nil {
		return err
	} else if st != nil {
		if err := decodeSurvival(st, &cfg.Survival, allowPartial); err != nil {
			return err
		}
	}
	if ot, err := fieldTable(t, "unit_overrides", !allowPartial); err != nil {
		return err
	} else if ot != nil {
		if err := decodeUnitOverrides(ot, &cfg.UnitOverrides); err != nil {
			return err
		}
	}
	if err := cfg.Validate(); err != nil {
		return &luadata.Error{Kind: luadata.ErrType, Msg: err.Error()}
	}
	return nil
}

func decodePersonas(t *luadata.Table, p *ModernAIPersonas, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "easy", "medium", "hard", "max"); err != nil {
		return err
	}
	dst := []*ModernAIPersona{&p.Easy, &p.Medium, &p.Hard, &p.Max}
	names := []string{"easy", "medium", "hard", "max"}
	for i, name := range names {
		sub, err := fieldTable(t, name, !allowPartial)
		if err != nil {
			return err
		}
		if sub != nil {
			if err := decodePersona(sub, dst[i], allowPartial); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodePersona(t *luadata.Table, p *ModernAIPersona, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "think_every", "reaction", "apm", "burst", "attention", "skill", "ambition"); err != nil {
		return err
	}
	var err error
	if p.ThinkEvery, err = u32Field(t, "think_every", 1, 1800, p.ThinkEvery, !allowPartial); err != nil {
		return err
	}
	if p.Reaction, err = u32Field(t, "reaction", 0, 1800, p.Reaction, !allowPartial); err != nil {
		return err
	}
	if p.APM, err = i32Field(t, "apm", 0, 10000, p.APM, !allowPartial); err != nil {
		return err
	}
	if p.Burst, err = i32Field(t, "burst", 0, 1000, p.Burst, !allowPartial); err != nil {
		return err
	}
	if p.Attention, err = i32Field(t, "attention", 1, 64, p.Attention, !allowPartial); err != nil {
		return err
	}
	if p.Skill, err = i32Field(t, "skill", 0, 100, p.Skill, !allowPartial); err != nil {
		return err
	}
	if p.Ambition, err = i32Field(t, "ambition", 1, 100, p.Ambition, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeParamSpecs(t *luadata.Table, dst *[]ModernAIParamSpec, allowPartial bool, existing []ModernAIParamSpec) error {
	if t == nil {
		return nil
	}
	n := int(t.Len())
	if n == 0 && !allowPartial {
		return &luadata.Error{Kind: luadata.ErrType, Msg: "params array must not be empty"}
	}
	if allowPartial && len(existing) > 0 {
		out := slices.Clone(existing)
		byName := make(map[string]int, len(out))
		for i := range out {
			byName[out[i].Name] = i
		}
		for _, e := range t.Entries() {
			if _, ok := e.Key.AsInt64(); ok {
				continue
			}
			k, ok := e.Key.AsString()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: "invalid key in params table"}
			}
			idx, exists := byName[k]
			if !exists {
				return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("unknown param spec %q", k)}
			}
			if nVal, ok := e.Value.AsInt32(); ok {
				if nVal < out[idx].Min || nVal > out[idx].Max {
					return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("param %q default %d out of range [%d, %d]", k, nVal, out[idx].Min, out[idx].Max)}
				}
				out[idx].Default = nVal
				continue
			}
			sub, ok := e.Value.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("param %q: expected table or int32", k)}
			}
			sp, err := decodeOneParamSpec(sub, out[idx], true)
			if err != nil {
				return err
			}
			out[idx] = sp
		}
		for i := 1; i <= n; i++ {
			v, line, col, ok := t.GetWithPos(luadata.Int64(int64(i)))
			if !ok || v.IsNil() {
				continue
			}
			sub, ok := v.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("params[%d]: expected table", i)}
			}
			name, err := luadata.RequireString(sub, "name")
			if err != nil {
				return err
			}
			idx, exists := byName[name]
			if !exists {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("unknown param spec %q", name)}
			}
			sp, err := decodeOneParamSpec(sub, out[idx], true)
			if err != nil {
				return err
			}
			out[idx] = sp
		}
		*dst = out
		return nil
	}
	out := make([]ModernAIParamSpec, 0, n)
	seen := make(map[string]struct{}, n)
	for i := 1; i <= n; i++ {
		v, line, col, ok := t.GetWithPos(luadata.Int64(int64(i)))
		if !ok || v.IsNil() {
			return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("params[%d]: missing element", i)}
		}
		sub, ok := v.AsTable()
		if !ok {
			return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("params[%d]: expected table", i)}
		}
		sp, err := decodeOneParamSpec(sub, ModernAIParamSpec{}, false)
		if err != nil {
			return err
		}
		if _, dup := seen[sp.Name]; dup {
			return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("duplicate param spec %q", sp.Name)}
		}
		seen[sp.Name] = struct{}{}
		out = append(out, sp)
	}
	*dst = out
	return nil
}

func decodeOneParamSpec(t *luadata.Table, base ModernAIParamSpec, allowPartial bool) (ModernAIParamSpec, error) {
	if err := rejectUnknownKeys(t, "name", "default", "min", "max", "doc"); err != nil {
		return base, err
	}
	var err error
	if base.Name, err = strField(t, "name", base.Name, !allowPartial); err != nil {
		return base, err
	}
	if base.Min, err = i32Field(t, "min", math.MinInt32, math.MaxInt32, base.Min, !allowPartial); err != nil {
		return base, err
	}
	if base.Max, err = i32Field(t, "max", base.Min, math.MaxInt32, base.Max, !allowPartial); err != nil {
		return base, err
	}
	if base.Default, err = i32Field(t, "default", base.Min, base.Max, base.Default, !allowPartial); err != nil {
		return base, err
	}
	if base.Doc, err = strField(t, "doc", base.Doc, !allowPartial); err != nil {
		return base, err
	}
	return base, nil
}

func decodePerturbList(t *luadata.Table) ([]ModernAIPerturb, error) {
	n := int(t.Len())
	out := make([]ModernAIPerturb, 0, n)
	for i := 1; i <= n; i++ {
		v, line, col, ok := t.GetWithPos(luadata.Int64(int64(i)))
		if !ok || v.IsNil() {
			return nil, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("perturb list[%d]: missing entry", i)}
		}
		sub, ok := v.AsTable()
		if !ok {
			return nil, &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("perturb list[%d]: expected table", i)}
		}
		if err := rejectUnknownKeys(sub, "name", "pct"); err != nil {
			return nil, err
		}
		name, err := luadata.RequireString(sub, "name")
		if err != nil {
			return nil, err
		}
		pct, err := i32Field(sub, "pct", 0, 10000, 100, true)
		if err != nil {
			return nil, err
		}
		out = append(out, ModernAIPerturb{Name: name, Pct: pct})
	}
	return out, nil
}

func decodeFamilyShares(t *luadata.Table, f *ModernAIFamilyShares, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "kbot", "vehicle", "air", "ship"); err != nil {
		return err
	}
	var err error
	if f.Kbot, err = i32Field(t, "kbot", 0, 10000, f.Kbot, !allowPartial); err != nil {
		return err
	}
	if f.Vehicle, err = i32Field(t, "vehicle", 0, 10000, f.Vehicle, !allowPartial); err != nil {
		return err
	}
	if f.Air, err = i32Field(t, "air", 0, 10000, f.Air, !allowPartial); err != nil {
		return err
	}
	if f.Ship, err = i32Field(t, "ship", 0, 10000, f.Ship, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeUtility(t *luadata.Table, u *ModernAIUtilityConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t,
		"params", "tier_curves", "ambition_scales", "wave", "family_shares",
		"styles", "opening_jitter", "variety_defaults", "personalities",
		"expand", "defense_time", "defense_front", "defense_plan", "army",
		"growth", "economy", "production", "opening", "cloak", "gates", "upgrades",
	); err != nil {
		return err
	}
	if pt, err := fieldTable(t, "params", !allowPartial); err != nil {
		return err
	} else if pt != nil {
		if err := decodeParamSpecs(pt, &u.Params, allowPartial, u.Params); err != nil {
			return err
		}
		if !allowPartial && len(u.Params) != 60 {
			return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("utility.params: expected 60 specs, got %d", len(u.Params))}
		}
	}
	if tc, err := fieldTable(t, "tier_curves", !allowPartial); err != nil {
		return err
	} else if tc != nil {
		if err := rejectUnknownKeys(tc, "extractors", "constructors", "factories", "defenses", "army"); err != nil {
			return err
		}
		curves := []*ModernAITierCurve{&u.TierCurves.Extractors, &u.TierCurves.Constructors, &u.TierCurves.Factories, &u.TierCurves.Defenses, &u.TierCurves.Army}
		names := []string{"extractors", "constructors", "factories", "defenses", "army"}
		for i, name := range names {
			sub, err := fieldTable(tc, name, !allowPartial)
			if err != nil {
				return err
			}
			if sub != nil {
				if err := rejectUnknownKeys(sub, "a", "b"); err != nil {
					return err
				}
				if curves[i].A, err = i64Field(sub, "a", -1<<50, 1<<50, curves[i].A, !allowPartial); err != nil {
					return err
				}
				if curves[i].B, err = i64Field(sub, "b", -1<<50, 1<<50, curves[i].B, !allowPartial); err != nil {
					return err
				}
			}
		}
	}
	if as, err := fieldTable(t, "ambition_scales", !allowPartial); err != nil {
		return err
	} else if as != nil {
		n := int(as.Len())
		if n == 0 && !allowPartial {
			return &luadata.Error{Kind: luadata.ErrType, Msg: "utility.ambition_scales must not be empty"}
		}
		scales := make([]ModernAIAmbitionScale, 0, n)
		for i := 1; i <= n; i++ {
			v, line, col, ok := as.GetWithPos(luadata.Int64(int64(i)))
			if !ok || v.IsNil() {
				return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("ambition_scales[%d]: missing element", i)}
			}
			sub, ok := v.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: "expected table"}
			}
			if err := rejectUnknownKeys(sub, "name", "low", "quad"); err != nil {
				return err
			}
			name, err := luadata.RequireString(sub, "name")
			if err != nil {
				return err
			}
			low, err := i32Field(sub, "low", 0, 10000, 100, true)
			if err != nil {
				return err
			}
			quad, err := boolField(sub, "quad", false, !allowPartial)
			if err != nil {
				return err
			}
			scales = append(scales, ModernAIAmbitionScale{Name: name, Low: low, Quad: quad})
		}
		u.AmbitionScales = scales
	}
	if wt, err := fieldTable(t, "wave", !allowPartial); err != nil {
		return err
	} else if wt != nil {
		if err := rejectUnknownKeys(wt, "wave_share", "wave_floor", "wave_jit_lo", "wave_jit_hi", "attack_spot_income", "attack_income_lo", "floor_factories", "floor_extractors", "floor_army", "bank_percent", "opening_ticks"); err != nil {
			return err
		}
		var err error
		if u.Wave.WaveShare, err = i32Field(wt, "wave_share", 1, 1000, u.Wave.WaveShare, !allowPartial); err != nil {
			return err
		}
		if u.Wave.WaveFloor, err = i32Field(wt, "wave_floor", 1, 100000, u.Wave.WaveFloor, !allowPartial); err != nil {
			return err
		}
		if u.Wave.WaveJitLo, err = i32Field(wt, "wave_jit_lo", 1, 1000, u.Wave.WaveJitLo, !allowPartial); err != nil {
			return err
		}
		if u.Wave.WaveJitHi, err = i32Field(wt, "wave_jit_hi", u.Wave.WaveJitLo, 1000, u.Wave.WaveJitHi, !allowPartial); err != nil {
			return err
		}
		if u.Wave.AttackSpotIncome, err = i64Field(wt, "attack_spot_income", 1, 1<<30, u.Wave.AttackSpotIncome, !allowPartial); err != nil {
			return err
		}
		if u.Wave.AttackIncomeLo, err = i64Field(wt, "attack_income_lo", 1, 1000, u.Wave.AttackIncomeLo, !allowPartial); err != nil {
			return err
		}
		if u.Wave.FloorFactories, err = i64Field(wt, "floor_factories", 0, 1<<30, u.Wave.FloorFactories, !allowPartial); err != nil {
			return err
		}
		if u.Wave.FloorExtractors, err = i64Field(wt, "floor_extractors", 0, 1<<30, u.Wave.FloorExtractors, !allowPartial); err != nil {
			return err
		}
		if u.Wave.FloorArmy, err = i64Field(wt, "floor_army", 0, 1<<40, u.Wave.FloorArmy, !allowPartial); err != nil {
			return err
		}
		if u.Wave.BankPercent, err = i32Field(wt, "bank_percent", 0, 100, u.Wave.BankPercent, !allowPartial); err != nil {
			return err
		}
		if u.Wave.OpeningTicks, err = i32Field(wt, "opening_ticks", 0, 1<<20, u.Wave.OpeningTicks, !allowPartial); err != nil {
			return err
		}
	}
	if fs, err := fieldTable(t, "family_shares", !allowPartial); err != nil {
		return err
	} else if fs != nil {
		if err := decodeFamilyShares(fs, &u.FamilyShares, allowPartial); err != nil {
			return err
		}
	}
	if st, err := fieldTable(t, "styles", !allowPartial); err != nil {
		return err
	} else if st != nil {
		n := int(st.Len())
		if n == 0 && !allowPartial {
			return &luadata.Error{Kind: luadata.ErrType, Msg: "utility.styles must not be empty"}
		}
		if allowPartial && n == 0 && len(u.Styles) > 0 {
			// Named style overrides in partial mode.
			byName := make(map[string]int, len(u.Styles))
			for i := range u.Styles {
				byName[u.Styles[i].Name] = i
			}
			for _, e := range st.Entries() {
				k, ok := e.Key.AsString()
				if !ok {
					return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: "invalid key in styles"}
				}
				sub, ok := e.Value.AsTable()
				if !ok {
					return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("style %q: expected table", k)}
				}
				if idx, exists := byName[k]; exists {
					parsed, err := decodeOneStyle(sub, u.Styles[idx], true)
					if err != nil {
						return err
					}
					u.Styles[idx] = parsed
				} else {
					parsed, err := decodeOneStyle(sub, ModernAIStyle{Name: k}, false)
					if err != nil {
						return err
					}
					u.Styles = append(u.Styles, parsed)
					byName[k] = len(u.Styles) - 1
				}
			}
		} else {
			styles := make([]ModernAIStyle, 0, n)
			seen := make(map[string]struct{}, n)
			for i := 1; i <= n; i++ {
				v, line, col, ok := st.GetWithPos(luadata.Int64(int64(i)))
				if !ok || v.IsNil() {
					return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("styles[%d]: missing element", i)}
				}
				sub, ok := v.AsTable()
				if !ok {
					return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: "expected table"}
				}
				parsed, err := decodeOneStyle(sub, ModernAIStyle{}, false)
				if err != nil {
					return err
				}
				if _, dup := seen[parsed.Name]; dup {
					return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("duplicate style %q", parsed.Name)}
				}
				seen[parsed.Name] = struct{}{}
				styles = append(styles, parsed)
			}
			u.Styles = styles
		}
	}
	if oj, err := fieldTable(t, "opening_jitter", !allowPartial); err != nil {
		return err
	} else if oj != nil {
		mods, err := decodePerturbList(oj)
		if err != nil {
			return err
		}
		u.OpeningJitter = mods
	}
	var hasVarietyOpenReclaim, hasOpeningOpenReclaimW bool
	if vd, err := fieldTable(t, "variety_defaults", !allowPartial); err != nil {
		return err
	} else if vd != nil {
		if err := rejectUnknownKeys(vd, "style", "jitter", "tower_time", "wide_base", "open_reclaim", "open_army", "personality"); err != nil {
			return err
		}
		if val, _, _, ok := vd.GetWithPos(luadata.String("open_reclaim")); ok && !val.IsNil() {
			hasVarietyOpenReclaim = true
		}
		var err error
		if u.VarietyDefaults.Style, err = strField(vd, "style", u.VarietyDefaults.Style, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.Jitter, err = boolField(vd, "jitter", u.VarietyDefaults.Jitter, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.TowerTime, err = boolField(vd, "tower_time", u.VarietyDefaults.TowerTime, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.WideBase, err = boolField(vd, "wide_base", u.VarietyDefaults.WideBase, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.OpenReclaim, err = i32Field(vd, "open_reclaim", 0, 400, u.VarietyDefaults.OpenReclaim, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.OpenArmy, err = i32Field(vd, "open_army", 0, 3, u.VarietyDefaults.OpenArmy, !allowPartial); err != nil {
			return err
		}
		if u.VarietyDefaults.Personality, err = strField(vd, "personality", u.VarietyDefaults.Personality, !allowPartial); err != nil {
			return err
		}
	}
	if pt, err := fieldTable(t, "personalities", !allowPartial); err != nil {
		return err
	} else if pt != nil {
		if err := decodePersonalities(pt, &u.Personalities, allowPartial); err != nil {
			return err
		}
	}
	if et, err := fieldTable(t, "expand", !allowPartial); err != nil {
		return err
	} else if et != nil {
		if err := decodeExpand(et, &u.Expand, allowPartial); err != nil {
			return err
		}
	}
	if dtt, err := fieldTable(t, "defense_time", !allowPartial); err != nil {
		return err
	} else if dtt != nil {
		if err := decodeDefenseTime(dtt, &u.DefenseTime, allowPartial); err != nil {
			return err
		}
	}
	if dft, err := fieldTable(t, "defense_front", !allowPartial); err != nil {
		return err
	} else if dft != nil {
		if err := decodeDefenseFront(dft, &u.DefenseFront, allowPartial); err != nil {
			return err
		}
	}
	if dpt, err := fieldTable(t, "defense_plan", !allowPartial); err != nil {
		return err
	} else if dpt != nil {
		if err := decodeDefensePlan(dpt, &u.DefensePlan, allowPartial); err != nil {
			return err
		}
	}
	if at, err := fieldTable(t, "army", !allowPartial); err != nil {
		return err
	} else if at != nil {
		if err := decodeUtilityArmy(at, &u.Army, allowPartial); err != nil {
			return err
		}
	}
	if gt, err := fieldTable(t, "growth", !allowPartial); err != nil {
		return err
	} else if gt != nil {
		if err := decodeGrowth(gt, &u.Growth, allowPartial); err != nil {
			return err
		}
	}
	if ect, err := fieldTable(t, "economy", !allowPartial); err != nil {
		return err
	} else if ect != nil {
		if err := decodeEconomy(ect, &u.Economy, allowPartial); err != nil {
			return err
		}
	}
	if prt, err := fieldTable(t, "production", !allowPartial); err != nil {
		return err
	} else if prt != nil {
		if err := decodeProduction(prt, &u.Production, allowPartial); err != nil {
			return err
		}
	}
	if opt, err := fieldTable(t, "opening", !allowPartial); err != nil {
		return err
	} else if opt != nil {
		if val, _, _, ok := opt.GetWithPos(luadata.String("open_reclaim_w")); ok && !val.IsNil() {
			hasOpeningOpenReclaimW = true
		}
		if err := decodeOpening(opt, &u.Opening, allowPartial); err != nil {
			return err
		}
	}
	if hasOpeningOpenReclaimW && !hasVarietyOpenReclaim {
		u.VarietyDefaults.OpenReclaim = u.Opening.OpenReclaimW
	} else if hasVarietyOpenReclaim && !hasOpeningOpenReclaimW {
		u.Opening.OpenReclaimW = u.VarietyDefaults.OpenReclaim
	}
	if clt, err := fieldTable(t, "cloak", !allowPartial); err != nil {
		return err
	} else if clt != nil {
		if err := decodeCloak(clt, &u.Cloak, allowPartial); err != nil {
			return err
		}
	}
	if gat, err := fieldTable(t, "gates", !allowPartial); err != nil {
		return err
	} else if gat != nil {
		if err := decodeGates(gat, &u.Gates, allowPartial); err != nil {
			return err
		}
	}
	if upt, err := fieldTable(t, "upgrades", !allowPartial); err != nil {
		return err
	} else if upt != nil {
		if err := rejectUnknownKeys(upt, "module_weight"); err != nil {
			return err
		}
		var err error
		if u.Upgrades.ModuleWeight, err = i64Field(upt, "module_weight", 0, 1<<30, u.Upgrades.ModuleWeight, !allowPartial); err != nil {
			return err
		}
	}
	return nil
}

func decodeOneStyle(t *luadata.Table, base ModernAIStyle, allowPartial bool) (ModernAIStyle, error) {
	if err := rejectUnknownKeys(t, "name", "weight", "doc", "mods", "lead", "att_lag", "fam_tilt"); err != nil {
		return base, err
	}
	var err error
	if base.Name, err = strField(t, "name", base.Name, !allowPartial); err != nil {
		return base, err
	}
	if base.Weight, err = i32Field(t, "weight", 0, 10000, base.Weight, !allowPartial); err != nil {
		return base, err
	}
	if base.Doc, err = strField(t, "doc", base.Doc, !allowPartial); err != nil {
		return base, err
	}
	if mt, err := fieldTable(t, "mods", !allowPartial); err != nil {
		return base, err
	} else if mt != nil {
		base.Mods, err = decodePerturbList(mt)
		if err != nil {
			return base, err
		}
	}
	if lt, err := fieldTable(t, "lead", !allowPartial); err != nil {
		return base, err
	} else if lt != nil {
		if lt.Len() != 5 {
			return base, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("style %q lead must have 5 weights", base.Name)}
		}
		for i := 1; i <= 5; i++ {
			v, line, col, ok := lt.GetWithPos(luadata.Int64(int64(i)))
			if !ok {
				return base, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("style %q lead[%d] missing", base.Name, i)}
			}
			n, ok := v.AsInt32()
			if !ok || n < 0 {
				return base, &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("style %q lead[%d] invalid", base.Name, i)}
			}
			base.Lead[i-1] = n
		}
	}
	if base.AttLag, err = i32Field(t, "att_lag", -3600, 3600, base.AttLag, !allowPartial); err != nil {
		return base, err
	}
	if ft, err := fieldTable(t, "fam_tilt", !allowPartial); err != nil {
		return base, err
	} else if ft != nil {
		if err := decodeFamilyShares(ft, &base.FamTilt, allowPartial); err != nil {
			return base, err
		}
	}
	return base, nil
}

func decodePersonalities(t *luadata.Table, p *ModernAIPersonalities, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "trait_max", "trait_half", "trait_noise", "steady_lean",
		"aggr_launch_lo", "aggr_launch_hi", "aggr_engage",
		"raid_split_lo", "raid_split_hi", "raid_harass_lo", "raid_harass_hi",
		"archetypes", "trait_params"); err != nil {
		return err
	}
	var err error
	if p.TraitMax, err = i32Field(t, "trait_max", 1, 1000, p.TraitMax, !allowPartial); err != nil {
		return err
	}
	if p.TraitHalf, err = i32Field(t, "trait_half", 1, 1000, p.TraitHalf, !allowPartial); err != nil {
		return err
	}
	if p.TraitNoise, err = i32Field(t, "trait_noise", 0, 1000, p.TraitNoise, !allowPartial); err != nil {
		return err
	}
	if p.SteadyLean, err = i32Field(t, "steady_lean", 0, 1000, p.SteadyLean, !allowPartial); err != nil {
		return err
	}
	if p.AggrLaunchLo, err = i32Field(t, "aggr_launch_lo", 1, 1000, p.AggrLaunchLo, !allowPartial); err != nil {
		return err
	}
	if p.AggrLaunchHi, err = i32Field(t, "aggr_launch_hi", 1, 1000, p.AggrLaunchHi, !allowPartial); err != nil {
		return err
	}
	if p.AggrEngage, err = i32Field(t, "aggr_engage", 0, 1000, p.AggrEngage, !allowPartial); err != nil {
		return err
	}
	if p.RaidSplitLo, err = i32Field(t, "raid_split_lo", 1, 1000, p.RaidSplitLo, !allowPartial); err != nil {
		return err
	}
	if p.RaidSplitHi, err = i32Field(t, "raid_split_hi", 1, 1000, p.RaidSplitHi, !allowPartial); err != nil {
		return err
	}
	if p.RaidHarassLo, err = i32Field(t, "raid_harass_lo", 1, 1000, p.RaidHarassLo, !allowPartial); err != nil {
		return err
	}
	if p.RaidHarassHi, err = i32Field(t, "raid_harass_hi", 1, 1000, p.RaidHarassHi, !allowPartial); err != nil {
		return err
	}
	if at, err := fieldTable(t, "archetypes", !allowPartial); err != nil {
		return err
	} else if at != nil {
		n := int(at.Len())
		if n == 0 && !allowPartial {
			return &luadata.Error{Kind: luadata.ErrType, Msg: "personalities.archetypes must not be empty"}
		}
		out := make([]ModernAIArchetype, 0, n)
		for i := 1; i <= n; i++ {
			v, line, col, ok := at.GetWithPos(luadata.Int64(int64(i)))
			if !ok || v.IsNil() {
				return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("archetypes[%d]: missing element", i)}
			}
			sub, ok := v.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: "expected table"}
			}
			if err := rejectUnknownKeys(sub, "name", "doc", "centre"); err != nil {
				return err
			}
			name, err := luadata.RequireString(sub, "name")
			if err != nil {
				return err
			}
			doc, err := luadata.RequireString(sub, "doc")
			if err != nil {
				return err
			}
			ct, err := luadata.RequireTable(sub, "centre")
			if err != nil {
				return err
			}
			if ct.Len() != 8 {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("archetype %q centre must have 8 traits", name)}
			}
			var centre [8]int32
			for j := 1; j <= 8; j++ {
				cv, cl, cc, ok := ct.GetWithPos(luadata.Int64(int64(j)))
				if !ok {
					return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("archetype %q centre[%d] missing", name, j)}
				}
				cn, ok := cv.AsInt32()
				if !ok || cn < -p.TraitMax || cn > p.TraitMax {
					return &luadata.Error{Kind: luadata.ErrType, Line: cl, Column: cc, Msg: fmt.Sprintf("archetype %q centre[%d] out of range", name, j)}
				}
				centre[j-1] = cn
			}
			out = append(out, ModernAIArchetype{Name: name, Doc: doc, Centre: centre})
		}
		p.Archetypes = out
	}
	if tpt, err := fieldTable(t, "trait_params", !allowPartial); err != nil {
		return err
	} else if tpt != nil {
		n := int(tpt.Len())
		out := make([]ModernAITraitParam, 0, n)
		for i := 1; i <= n; i++ {
			v, line, col, ok := tpt.GetWithPos(luadata.Int64(int64(i)))
			if !ok || v.IsNil() {
				return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("trait_params[%d]: missing", i)}
			}
			sub, ok := v.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: "expected table"}
			}
			if err := rejectUnknownKeys(sub, "trait", "name", "lo", "hi"); err != nil {
				return err
			}
			tr, err := luadata.RequireString(sub, "trait")
			if err != nil {
				return err
			}
			switch tr {
			case "aggression", "raids", "towers", "expansion", "tech", "heavy", "air", "scouting":
			default:
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("unknown trait %q", tr)}
			}
			name, err := luadata.RequireString(sub, "name")
			if err != nil {
				return err
			}
			lo, err := i32Field(sub, "lo", 0, 10000, 100, true)
			if err != nil {
				return err
			}
			hi, err := i32Field(sub, "hi", 0, 10000, 100, true)
			if err != nil {
				return err
			}
			out = append(out, ModernAITraitParam{Trait: tr, Name: name, Lo: lo, Hi: hi})
		}
		p.TraitParams = out
	}
	return nil
}

func decodeExpand(t *luadata.Table, c *ModernAIExpandConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "pace_need", "cons_ramp", "room_cons", "cons_ratio", "contest_terr", "contest_mult", "contest_power", "hold_r", "fac_income", "spend_per", "spend_max"); err != nil {
		return err
	}
	var err error
	if c.PaceNeed, err = i64Field(t, "pace_need", 0, 1<<30, c.PaceNeed, !allowPartial); err != nil {
		return err
	}
	if c.ConsRamp, err = i64Field(t, "cons_ramp", 1, 1000, c.ConsRamp, !allowPartial); err != nil {
		return err
	}
	if c.RoomCons, err = i64Field(t, "room_cons", 0, 1000, c.RoomCons, !allowPartial); err != nil {
		return err
	}
	if c.ConsRatio, err = i64Field(t, "cons_ratio", 0, 100000, c.ConsRatio, !allowPartial); err != nil {
		return err
	}
	if c.ContestTerr, err = i64Field(t, "contest_terr", 0, 10000, c.ContestTerr, !allowPartial); err != nil {
		return err
	}
	if c.ContestMult, err = i64Field(t, "contest_mult", 0, 1000, c.ContestMult, !allowPartial); err != nil {
		return err
	}
	if c.ContestPower, err = i64Field(t, "contest_power", 0, 1<<30, c.ContestPower, !allowPartial); err != nil {
		return err
	}
	if c.HoldR, err = i32Field(t, "hold_r", 0, 4096, c.HoldR, !allowPartial); err != nil {
		return err
	}
	if c.FacIncome, err = i64Field(t, "fac_income", 1, 1<<30, c.FacIncome, !allowPartial); err != nil {
		return err
	}
	if c.SpendPer, err = i64Field(t, "spend_per", 0, 1<<30, c.SpendPer, !allowPartial); err != nil {
		return err
	}
	if c.SpendMax, err = i64Field(t, "spend_max", 0, 1<<30, c.SpendMax, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeDefenseTime(t *luadata.Table, c *ModernAIDefenseTimeConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "time_early", "time_full", "time_fade", "time_zones", "time_cap"); err != nil {
		return err
	}
	var err error
	if c.TimeEarly, err = i64Field(t, "time_early", 0, 1<<30, c.TimeEarly, !allowPartial); err != nil {
		return err
	}
	if c.TimeFull, err = i64Field(t, "time_full", 0, 1<<30, c.TimeFull, !allowPartial); err != nil {
		return err
	}
	if c.TimeFade, err = i64Field(t, "time_fade", c.TimeFull+1, 1<<30, c.TimeFade, !allowPartial); err != nil {
		return err
	}
	if c.TimeZones, err = i32Field(t, "time_zones", 1, 64, c.TimeZones, !allowPartial); err != nil {
		return err
	}
	if c.TimeCap, err = i64Field(t, "time_cap", 0, 1<<30, c.TimeCap, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeDefenseFront(t *luadata.Table, c *ModernAIDefenseFrontConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "front_mix_lo", "front_mix_hi", "front_early", "front_late"); err != nil {
		return err
	}
	var err error
	if c.FrontMixLo, err = i64Field(t, "front_mix_lo", 0, 1000, c.FrontMixLo, !allowPartial); err != nil {
		return err
	}
	if c.FrontMixHi, err = i64Field(t, "front_mix_hi", c.FrontMixLo, 1000, c.FrontMixHi, !allowPartial); err != nil {
		return err
	}
	if c.FrontEarly, err = i64Field(t, "front_early", 0, 10000, c.FrontEarly, !allowPartial); err != nil {
		return err
	}
	if c.FrontLate, err = i64Field(t, "front_late", 0, 10000, c.FrontLate, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeDefensePlan(t *luadata.Table, c *ModernAIDefensePlanConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "def_zone", "def_cover", "def_strategic", "def_ahead", "def_lane",
		"def_fac_clear", "def_fac_exit", "def_space", "def_gap", "def_bank", "def_ref_secs",
		"def_w_ref", "def_w_max", "def_weight", "def_tau", "def_tau_atk", "def_fresh",
		"def_loss_top_up", "def_com_bonus", "def_cross", "def_tau_flow", "def_flow_share", "def_flow_reach", "def_flow_min"); err != nil {
		return err
	}
	var err error
	if c.DefZone, err = i32Field(t, "def_zone", 16, 4096, c.DefZone, !allowPartial); err != nil {
		return err
	}
	if c.DefCover, err = i32Field(t, "def_cover", 16, 4096, c.DefCover, !allowPartial); err != nil {
		return err
	}
	if c.DefStrategic, err = i32Field(t, "def_strategic", 64, 1<<20, c.DefStrategic, !allowPartial); err != nil {
		return err
	}
	if c.DefAhead, err = i32Field(t, "def_ahead", 0, 4096, c.DefAhead, !allowPartial); err != nil {
		return err
	}
	if c.DefLane, err = i32Field(t, "def_lane", 16, 4096, c.DefLane, !allowPartial); err != nil {
		return err
	}
	if c.DefFacClear, err = i32Field(t, "def_fac_clear", 0, 4096, c.DefFacClear, !allowPartial); err != nil {
		return err
	}
	if c.DefFacExit, err = i32Field(t, "def_fac_exit", 0, 4096, c.DefFacExit, !allowPartial); err != nil {
		return err
	}
	if c.DefSpace, err = i32Field(t, "def_space", 0, 4096, c.DefSpace, !allowPartial); err != nil {
		return err
	}
	if c.DefGap, err = i32Field(t, "def_gap", 0, 4096, c.DefGap, !allowPartial); err != nil {
		return err
	}
	if c.DefBank, err = i64Field(t, "def_bank", 0, 1000, c.DefBank, !allowPartial); err != nil {
		return err
	}
	if c.DefRefSecs, err = i64Field(t, "def_ref_secs", 1, 10000, c.DefRefSecs, !allowPartial); err != nil {
		return err
	}
	if c.DefWRef, err = i64Field(t, "def_w_ref", 1, 10000, c.DefWRef, !allowPartial); err != nil {
		return err
	}
	if c.DefWMax, err = i64Field(t, "def_w_max", 0, 1<<30, c.DefWMax, !allowPartial); err != nil {
		return err
	}
	if c.DefWeight, err = i64Field(t, "def_weight", 0, 10000, c.DefWeight, !allowPartial); err != nil {
		return err
	}
	if c.DefTau, err = i64Field(t, "def_tau", 1, 1<<30, c.DefTau, !allowPartial); err != nil {
		return err
	}
	if c.DefTauAtk, err = i64Field(t, "def_tau_atk", 1, 1<<30, c.DefTauAtk, !allowPartial); err != nil {
		return err
	}
	if c.DefFresh, err = i32Field(t, "def_fresh", 1, 1<<20, c.DefFresh, !allowPartial); err != nil {
		return err
	}
	if c.DefLossTopUp, err = i64Field(t, "def_loss_top_up", 0, 10000, c.DefLossTopUp, !allowPartial); err != nil {
		return err
	}
	if c.DefComBonus, err = i64Field(t, "def_com_bonus", 0, 1<<30, c.DefComBonus, !allowPartial); err != nil {
		return err
	}
	if c.DefCross, err = i64Field(t, "def_cross", 1, 1<<30, c.DefCross, !allowPartial); err != nil {
		return err
	}
	if c.DefTauFlow, err = i64Field(t, "def_tau_flow", 1, 1<<30, c.DefTauFlow, !allowPartial); err != nil {
		return err
	}
	if c.DefFlowShare, err = i64Field(t, "def_flow_share", 1, 1000, c.DefFlowShare, !allowPartial); err != nil {
		return err
	}
	if c.DefFlowReach, err = i32Field(t, "def_flow_reach", 0, 64, c.DefFlowReach, !allowPartial); err != nil {
		return err
	}
	if c.DefFlowMin, err = i64Field(t, "def_flow_min", 0, 1<<30, c.DefFlowMin, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeUtilityArmy(t *luadata.Table, c *ModernAIArmyConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "fac_income", "yield_mul", "yield_need", "fac_need", "fac_need_max", "fac_from", "type_vr", "atk_full", "place_lo", "val_share", "com_bonus", "sur_cov_lo", "sur_cov_hi", "sur_threat"); err != nil {
		return err
	}
	var err error
	if c.FacIncome, err = i64Field(t, "fac_income", 1, 1<<30, c.FacIncome, !allowPartial); err != nil {
		return err
	}
	if c.YieldMul, err = i64Field(t, "yield_mul", 0, 10000, c.YieldMul, !allowPartial); err != nil {
		return err
	}
	if c.YieldNeed, err = i64Field(t, "yield_need", 0, 1<<30, c.YieldNeed, !allowPartial); err != nil {
		return err
	}
	if c.FacNeed, err = i64Field(t, "fac_need", 0, 1<<30, c.FacNeed, !allowPartial); err != nil {
		return err
	}
	if c.FacNeedMax, err = i64Field(t, "fac_need_max", 0, 1<<30, c.FacNeedMax, !allowPartial); err != nil {
		return err
	}
	if c.FacFrom, err = i32Field(t, "fac_from", 0, 120, c.FacFrom, !allowPartial); err != nil {
		return err
	}
	if c.TypeVR, err = i64Field(t, "type_vr", 1, 100000, c.TypeVR, !allowPartial); err != nil {
		return err
	}
	if c.AtkFull, err = i64Field(t, "atk_full", 1, 1<<40, c.AtkFull, !allowPartial); err != nil {
		return err
	}
	if c.PlaceLo, err = i64Field(t, "place_lo", 0, 1000, c.PlaceLo, !allowPartial); err != nil {
		return err
	}
	if c.ValShare, err = i64Field(t, "val_share", 0, 10000, c.ValShare, !allowPartial); err != nil {
		return err
	}
	if c.ComBonus, err = i64Field(t, "com_bonus", 0, 1<<30, c.ComBonus, !allowPartial); err != nil {
		return err
	}
	if c.SurCovLo, err = i64Field(t, "sur_cov_lo", 0, 10000, c.SurCovLo, !allowPartial); err != nil {
		return err
	}
	if c.SurCovHi, err = i64Field(t, "sur_cov_hi", c.SurCovLo+1, 10000, c.SurCovHi, !allowPartial); err != nil {
		return err
	}
	if c.SurThreat, err = i64Field(t, "sur_threat", 0, 100000, c.SurThreat, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeGrowth(t *luadata.Table, c *ModernAIGrowthConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "cons_per_mex_lo", "cons_per_mex_hi", "fac_income", "expand_cons", "mex_need_floor", "cap_lift_percent", "second_fac_at", "grow_safe_ratio", "grow_from", "surplus_cov", "growth_fallback_minute"); err != nil {
		return err
	}
	var err error
	if c.ConsPerMexLo, err = i64Field(t, "cons_per_mex_lo", 0, 10000, c.ConsPerMexLo, !allowPartial); err != nil {
		return err
	}
	if c.ConsPerMexHi, err = i64Field(t, "cons_per_mex_hi", c.ConsPerMexLo, 10000, c.ConsPerMexHi, !allowPartial); err != nil {
		return err
	}
	if c.FacIncome, err = i64Field(t, "fac_income", 1, 1<<30, c.FacIncome, !allowPartial); err != nil {
		return err
	}
	if c.ExpandCons, err = i64Field(t, "expand_cons", 0, 1000, c.ExpandCons, !allowPartial); err != nil {
		return err
	}
	if c.MexNeedFloor, err = i64Field(t, "mex_need_floor", 0, 1<<30, c.MexNeedFloor, !allowPartial); err != nil {
		return err
	}
	if c.CapLiftPercent, err = i64Field(t, "cap_lift_percent", 0, 100, c.CapLiftPercent, !allowPartial); err != nil {
		return err
	}
	if c.SecondFacAt, err = i64Field(t, "second_fac_at", 0, 1<<30, c.SecondFacAt, !allowPartial); err != nil {
		return err
	}
	if c.GrowSafeRatio, err = i64Field(t, "grow_safe_ratio", 0, 100000, c.GrowSafeRatio, !allowPartial); err != nil {
		return err
	}
	if c.GrowFrom, err = i32Field(t, "grow_from", 0, 120, c.GrowFrom, !allowPartial); err != nil {
		return err
	}
	if c.SurplusCov, err = i64Field(t, "surplus_cov", 0, 10000, c.SurplusCov, !allowPartial); err != nil {
		return err
	}
	if c.GrowthFallbackMinute, err = i32Field(t, "growth_fallback_minute", 0, 240, c.GrowthFallbackMinute, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeEconomy(t *luadata.Table, c *ModernAIEconomyConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "maker_stall_rest", "min_score", "reassess_ticks", "retreat_ticks", "com_away", "com_leash_spots"); err != nil {
		return err
	}
	var err error
	if c.MakerStallRest, err = i32Field(t, "maker_stall_rest", 0, 1<<20, c.MakerStallRest, !allowPartial); err != nil {
		return err
	}
	if c.MinScore, err = i64Field(t, "min_score", 0, 10000, c.MinScore, !allowPartial); err != nil {
		return err
	}
	if c.ReassessTicks, err = i32Field(t, "reassess_ticks", 1, 1<<20, c.ReassessTicks, !allowPartial); err != nil {
		return err
	}
	if c.RetreatTicks, err = i32Field(t, "retreat_ticks", 1, 1<<20, c.RetreatTicks, !allowPartial); err != nil {
		return err
	}
	if c.ComAway, err = i32Field(t, "com_away", 0, 10000, c.ComAway, !allowPartial); err != nil {
		return err
	}
	if c.ComLeashSpots, err = i32Field(t, "com_leash_spots", 0, 64, c.ComLeashSpots, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeProduction(t *luadata.Table, c *ModernAIProductionConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "max_scouts", "constructor_idle_stop", "first_cons_need", "mex_power_lo", "mex_power_hi"); err != nil {
		return err
	}
	var err error
	if c.MaxScouts, err = i32Field(t, "max_scouts", 0, 1000, c.MaxScouts, !allowPartial); err != nil {
		return err
	}
	if c.ConstructorIdleStop, err = i32Field(t, "constructor_idle_stop", 0, 1000, c.ConstructorIdleStop, !allowPartial); err != nil {
		return err
	}
	if c.FirstConsNeed, err = i64Field(t, "first_cons_need", 0, 1<<30, c.FirstConsNeed, !allowPartial); err != nil {
		return err
	}
	if c.MexPowerLo, err = i64Field(t, "mex_power_lo", 0, 10000, c.MexPowerLo, !allowPartial); err != nil {
		return err
	}
	if c.MexPowerHi, err = i64Field(t, "mex_power_hi", c.MexPowerLo+1, 10000, c.MexPowerHi, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeOpening(t *luadata.Table, c *ModernAIOpeningConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "open_clear_r", "open_clear_picks", "open_ref_rate", "open_rate_cap", "open_reclaim_full", "open_reclaim_end", "open_recent_ticks", "open_recent_n", "open_stall_hi", "open_reclaim_w"); err != nil {
		return err
	}
	var err error
	if c.OpenClearR, err = i32Field(t, "open_clear_r", 1, 4096, c.OpenClearR, !allowPartial); err != nil {
		return err
	}
	if c.OpenClearPicks, err = i32Field(t, "open_clear_picks", 1, 64, c.OpenClearPicks, !allowPartial); err != nil {
		return err
	}
	if c.OpenRefRate, err = i64Field(t, "open_ref_rate", 1, 1<<30, c.OpenRefRate, !allowPartial); err != nil {
		return err
	}
	if c.OpenRateCap, err = i64Field(t, "open_rate_cap", 0, 1<<30, c.OpenRateCap, !allowPartial); err != nil {
		return err
	}
	if c.OpenReclaimFull, err = i32Field(t, "open_reclaim_full", 0, 1<<20, c.OpenReclaimFull, !allowPartial); err != nil {
		return err
	}
	if c.OpenReclaimEnd, err = i32Field(t, "open_reclaim_end", c.OpenReclaimFull, 1<<20, c.OpenReclaimEnd, !allowPartial); err != nil {
		return err
	}
	if c.OpenRecentTicks, err = i32Field(t, "open_recent_ticks", 0, 1<<20, c.OpenRecentTicks, !allowPartial); err != nil {
		return err
	}
	if c.OpenRecentN, err = i32Field(t, "open_recent_n", 1, 128, c.OpenRecentN, !allowPartial); err != nil {
		return err
	}
	if c.OpenStallHi, err = i64Field(t, "open_stall_hi", 1, 10000, c.OpenStallHi, !allowPartial); err != nil {
		return err
	}
	if c.OpenReclaimW, err = i32Field(t, "open_reclaim_w", 0, 400, c.OpenReclaimW, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeCloak(t *luadata.Table, c *ModernAICloakConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "runway", "reserve_div", "hold", "dwell"); err != nil {
		return err
	}
	var err error
	if c.Runway, err = i64Field(t, "runway", 1, 10000, c.Runway, !allowPartial); err != nil {
		return err
	}
	if c.ReserveDiv, err = i64Field(t, "reserve_div", 1, 1000, c.ReserveDiv, !allowPartial); err != nil {
		return err
	}
	if c.Hold, err = i32Field(t, "hold", 0, 1<<20, c.Hold, !allowPartial); err != nil {
		return err
	}
	if c.Dwell, err = i32Field(t, "dwell", 0, 1<<20, c.Dwell, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeGates(t *luadata.Table, c *ModernAIGatesConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "weight", "front_weight", "min_span", "back", "base_r", "base_front", "base_side",
		"income_secs", "from", "link_ticks", "save", "detour", "pad_r", "onward", "trips", "entry_r", "capture_wait",
		"resend", "retry_r", "retry_ticks", "in_flight", "flight_ticks", "demand_ticks", "demand_units", "rebuild_rest", "groups"); err != nil {
		return err
	}
	var err error
	if c.Weight, err = i64Field(t, "weight", 0, 1<<30, c.Weight, !allowPartial); err != nil {
		return err
	}
	if c.FrontWeight, err = i64Field(t, "front_weight", 0, 1<<30, c.FrontWeight, !allowPartial); err != nil {
		return err
	}
	if c.MinSpan, err = i64Field(t, "min_span", 0, 1<<30, c.MinSpan, !allowPartial); err != nil {
		return err
	}
	if c.Back, err = i32Field(t, "back", 0, 1<<20, c.Back, !allowPartial); err != nil {
		return err
	}
	if c.BaseR, err = i32Field(t, "base_r", 0, 1<<20, c.BaseR, !allowPartial); err != nil {
		return err
	}
	if c.BaseFront, err = i32Field(t, "base_front", 0, 1<<20, c.BaseFront, !allowPartial); err != nil {
		return err
	}
	if c.BaseSide, err = i32Field(t, "base_side", 0, 1<<20, c.BaseSide, !allowPartial); err != nil {
		return err
	}
	if c.IncomeSecs, err = i64Field(t, "income_secs", 1, 1<<30, c.IncomeSecs, !allowPartial); err != nil {
		return err
	}
	if c.From, err = i32Field(t, "from", 0, 120, c.From, !allowPartial); err != nil {
		return err
	}
	if c.LinkTicks, err = i32Field(t, "link_ticks", 0, 1<<20, c.LinkTicks, !allowPartial); err != nil {
		return err
	}
	if c.Save, err = i64Field(t, "save", 1, 100, c.Save, !allowPartial); err != nil {
		return err
	}
	if c.Detour, err = i64Field(t, "detour", 0, 1<<20, c.Detour, !allowPartial); err != nil {
		return err
	}
	if c.PadR, err = i32Field(t, "pad_r", 1, 1<<20, c.PadR, !allowPartial); err != nil {
		return err
	}
	if c.Onward, err = i32Field(t, "onward", 0, 1<<20, c.Onward, !allowPartial); err != nil {
		return err
	}
	if c.Trips, err = i32Field(t, "trips", 1, 1024, c.Trips, !allowPartial); err != nil {
		return err
	}
	if c.EntryR, err = i32Field(t, "entry_r", 1, 1<<20, c.EntryR, !allowPartial); err != nil {
		return err
	}
	if c.CaptureWait, err = i32Field(t, "capture_wait", 1, 1<<20, c.CaptureWait, !allowPartial); err != nil {
		return err
	}
	if c.Resend, err = i32Field(t, "resend", 0, 1<<20, c.Resend, !allowPartial); err != nil {
		return err
	}
	if c.RetryR, err = i32Field(t, "retry_r", 1, 1<<20, c.RetryR, !allowPartial); err != nil {
		return err
	}
	if c.RetryTicks, err = i32Field(t, "retry_ticks", 0, 1<<20, c.RetryTicks, !allowPartial); err != nil {
		return err
	}
	if c.InFlight, err = i32Field(t, "in_flight", 1, 1024, c.InFlight, !allowPartial); err != nil {
		return err
	}
	if c.FlightTicks, err = i32Field(t, "flight_ticks", 1, 1<<20, c.FlightTicks, !allowPartial); err != nil {
		return err
	}
	if c.DemandTicks, err = i32Field(t, "demand_ticks", 1, 1<<20, c.DemandTicks, !allowPartial); err != nil {
		return err
	}
	if c.DemandUnits, err = i32Field(t, "demand_units", 1, 1024, c.DemandUnits, !allowPartial); err != nil {
		return err
	}
	if c.RebuildRest, err = i32Field(t, "rebuild_rest", 0, 1<<20, c.RebuildRest, !allowPartial); err != nil {
		return err
	}
	if c.Groups, err = i32Field(t, "groups", 1, 1024, c.Groups, !allowPartial); err != nil {
		return err
	}
	return nil
}

func decodeTactics(t *luadata.Table, tc *ModernAITacticsConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "keys", "defaults", "army", "squad", "walls", "support", "air", "unseen", "naval"); err != nil {
		return err
	}
	if kt, err := fieldTable(t, "keys", !allowPartial); err != nil {
		return err
	} else if kt != nil {
		n := int(kt.Len())
		if n == 0 && !allowPartial {
			return &luadata.Error{Kind: luadata.ErrType, Msg: "tactics.keys must not be empty"}
		}
		out := make([]ModernAITacticsKey, 0, n)
		for i := 1; i <= n; i++ {
			v, line, col, ok := kt.GetWithPos(luadata.Int64(int64(i)))
			if !ok || v.IsNil() {
				return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("tactics.keys[%d] missing", i)}
			}
			sub, ok := v.AsTable()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: "expected table"}
			}
			if err := rejectUnknownKeys(sub, "name", "knob", "min"); err != nil {
				return err
			}
			name, err := luadata.RequireString(sub, "name")
			if err != nil {
				return err
			}
			knob, err := boolField(sub, "knob", false, !allowPartial)
			if err != nil {
				return err
			}
			minV, err := i64Field(sub, "min", math.MinInt32, math.MaxInt32, 0, !allowPartial)
			if err != nil {
				return err
			}
			out = append(out, ModernAITacticsKey{Name: name, Knob: knob, Min: minV})
		}
		tc.Keys = out
	}
	if dt, err := fieldTable(t, "defaults", !allowPartial); err != nil {
		return err
	} else if dt != nil {
		if err := rejectUnknownKeys(dt, "route", "micro", "raid", "defend", "escort", "budget", "air", "naval",
			"posture", "aggr_slope", "passage", "unseen", "harass", "harass_units", "harass_value", "probe", "tour", "warn", "walls"); err != nil {
			return err
		}
		var err error
		d := &tc.Defaults
		if d.Route, err = boolField(dt, "route", d.Route, !allowPartial); err != nil {
			return err
		}
		if d.Micro, err = boolField(dt, "micro", d.Micro, !allowPartial); err != nil {
			return err
		}
		if d.Raid, err = boolField(dt, "raid", d.Raid, !allowPartial); err != nil {
			return err
		}
		if d.Defend, err = boolField(dt, "defend", d.Defend, !allowPartial); err != nil {
			return err
		}
		if d.Escort, err = boolField(dt, "escort", d.Escort, !allowPartial); err != nil {
			return err
		}
		if d.Budget, err = boolField(dt, "budget", d.Budget, !allowPartial); err != nil {
			return err
		}
		if d.Air, err = boolField(dt, "air", d.Air, !allowPartial); err != nil {
			return err
		}
		if d.Naval, err = boolField(dt, "naval", d.Naval, !allowPartial); err != nil {
			return err
		}
		if d.Posture, err = boolField(dt, "posture", d.Posture, !allowPartial); err != nil {
			return err
		}
		if d.AggrSlope, err = i64Field(dt, "aggr_slope", math.MinInt32, math.MaxInt32, d.AggrSlope, !allowPartial); err != nil {
			return err
		}
		if d.Passage, err = boolField(dt, "passage", d.Passage, !allowPartial); err != nil {
			return err
		}
		if d.Unseen, err = boolField(dt, "unseen", d.Unseen, !allowPartial); err != nil {
			return err
		}
		if d.Harass, err = boolField(dt, "harass", d.Harass, !allowPartial); err != nil {
			return err
		}
		if d.HarassUnits, err = i32Field(dt, "harass_units", 1, 1000, d.HarassUnits, !allowPartial); err != nil {
			return err
		}
		if d.HarassValue, err = i64Field(dt, "harass_value", 0, 1<<30, d.HarassValue, !allowPartial); err != nil {
			return err
		}
		if d.Probe, err = boolField(dt, "probe", d.Probe, !allowPartial); err != nil {
			return err
		}
		if d.Tour, err = boolField(dt, "tour", d.Tour, !allowPartial); err != nil {
			return err
		}
		if d.Warn, err = boolField(dt, "warn", d.Warn, !allowPartial); err != nil {
			return err
		}
		if d.Walls, err = boolField(dt, "walls", d.Walls, !allowPartial); err != nil {
			return err
		}
	}
	if at, err := fieldTable(t, "army", !allowPartial); err != nil {
		return err
	} else if at != nil {
		if err := rejectUnknownKeys(at, "engage_margin_base", "engage_skill_coeff", "retreat_margin_base", "retreat_skill_coeff",
			"raid_margin", "raid_on_value", "raid_off_value", "defend_on_value", "defend_off_value", "standing_guard_from",
			"standing_guard_share", "threat_ticks", "main_response_value", "gather_danger", "approach_hold", "approach_away",
			"approach_fight", "commander_value", "commander_dps_bonus", "blip_dps", "blip_hp", "blip_range", "blip_value", "aggr_max_shift"); err != nil {
			return err
		}
		var err error
		a := &tc.Army
		if a.EngageMarginBase, err = i64Field(at, "engage_margin_base", 0, 100000, a.EngageMarginBase, !allowPartial); err != nil {
			return err
		}
		if a.EngageSkillCoeff, err = i64Field(at, "engage_skill_coeff", 0, 1000, a.EngageSkillCoeff, !allowPartial); err != nil {
			return err
		}
		if a.RetreatMarginBase, err = i64Field(at, "retreat_margin_base", 0, 100000, a.RetreatMarginBase, !allowPartial); err != nil {
			return err
		}
		if a.RetreatSkillCoeff, err = i64Field(at, "retreat_skill_coeff", 0, 1000, a.RetreatSkillCoeff, !allowPartial); err != nil {
			return err
		}
		if a.RaidMargin, err = i64Field(at, "raid_margin", 0, 100000, a.RaidMargin, !allowPartial); err != nil {
			return err
		}
		if a.RaidOnValue, err = i64Field(at, "raid_on_value", 0, 1<<30, a.RaidOnValue, !allowPartial); err != nil {
			return err
		}
		if a.RaidOffValue, err = i64Field(at, "raid_off_value", 0, a.RaidOnValue, a.RaidOffValue, !allowPartial); err != nil {
			return err
		}
		if a.DefendOnValue, err = i64Field(at, "defend_on_value", 0, 1<<30, a.DefendOnValue, !allowPartial); err != nil {
			return err
		}
		if a.DefendOffValue, err = i64Field(at, "defend_off_value", 0, a.DefendOnValue, a.DefendOffValue, !allowPartial); err != nil {
			return err
		}
		if a.StandingGuardFrom, err = i32Field(at, "standing_guard_from", 0, 1<<24, a.StandingGuardFrom, !allowPartial); err != nil {
			return err
		}
		if a.StandingGuardShare, err = i64Field(at, "standing_guard_share", 0, 100, a.StandingGuardShare, !allowPartial); err != nil {
			return err
		}
		if a.ThreatTicks, err = i64Field(at, "threat_ticks", 1, 1<<24, a.ThreatTicks, !allowPartial); err != nil {
			return err
		}
		if a.MainResponseValue, err = i64Field(at, "main_response_value", 0, 1<<30, a.MainResponseValue, !allowPartial); err != nil {
			return err
		}
		if a.GatherDanger, err = i32Field(at, "gather_danger", 0, 1<<20, a.GatherDanger, !allowPartial); err != nil {
			return err
		}
		if a.ApproachHold, err = i64Field(at, "approach_hold", 0, 100000, a.ApproachHold, !allowPartial); err != nil {
			return err
		}
		if a.ApproachAway, err = i32Field(at, "approach_away", 0, 1<<20, a.ApproachAway, !allowPartial); err != nil {
			return err
		}
		if a.ApproachFight, err = i32Field(at, "approach_fight", 0, 1<<20, a.ApproachFight, !allowPartial); err != nil {
			return err
		}
		if a.CommanderValue, err = i64Field(at, "commander_value", 0, 1<<30, a.CommanderValue, !allowPartial); err != nil {
			return err
		}
		if a.CommanderDPSBonus, err = i64Field(at, "commander_dps_bonus", 0, 1<<20, a.CommanderDPSBonus, !allowPartial); err != nil {
			return err
		}
		if a.BlipDPS, err = i64Field(at, "blip_dps", 0, 1<<20, a.BlipDPS, !allowPartial); err != nil {
			return err
		}
		if a.BlipHP, err = i64Field(at, "blip_hp", 0, 1<<20, a.BlipHP, !allowPartial); err != nil {
			return err
		}
		if a.BlipRange, err = i64Field(at, "blip_range", 0, 1<<20, a.BlipRange, !allowPartial); err != nil {
			return err
		}
		if a.BlipValue, err = i64Field(at, "blip_value", 0, 1<<20, a.BlipValue, !allowPartial); err != nil {
			return err
		}
		if a.AggrMaxShift, err = i64Field(at, "aggr_max_shift", 0, 10000, a.AggrMaxShift, !allowPartial); err != nil {
			return err
		}
	}
	if st, err := fieldTable(t, "squad", !allowPartial); err != nil {
		return err
	} else if st != nil {
		if err := rejectUnknownKeys(st, "min_launch_value", "min_launch_units", "gathered_share", "stage_radius",
			"stage_wait", "retreat_wait", "cool_ticks", "straggler_dist", "explore_value", "start_stale",
			"corridor_width", "repulse_ticks", "max_repulses", "stage_slack", "reinforce_value",
			"skill_withdraw", "skill_focus", "withdraw_pct", "withdraw_value"); err != nil {
			return err
		}
		var err error
		s := &tc.Squad
		if s.MinLaunchValue, err = i64Field(st, "min_launch_value", 0, 1<<30, s.MinLaunchValue, !allowPartial); err != nil {
			return err
		}
		if s.MinLaunchUnits, err = i32Field(st, "min_launch_units", 0, 1000, s.MinLaunchUnits, !allowPartial); err != nil {
			return err
		}
		if s.GatheredShare, err = i64Field(st, "gathered_share", 0, 100, s.GatheredShare, !allowPartial); err != nil {
			return err
		}
		if s.StageRadius, err = i32Field(st, "stage_radius", 1, 1<<20, s.StageRadius, !allowPartial); err != nil {
			return err
		}
		if s.StageWait, err = i32Field(st, "stage_wait", 0, 1<<20, s.StageWait, !allowPartial); err != nil {
			return err
		}
		if s.RetreatWait, err = i32Field(st, "retreat_wait", 0, 1<<20, s.RetreatWait, !allowPartial); err != nil {
			return err
		}
		if s.CoolTicks, err = i32Field(st, "cool_ticks", 0, 1<<20, s.CoolTicks, !allowPartial); err != nil {
			return err
		}
		if s.StragglerDist, err = i32Field(st, "straggler_dist", 0, 1<<20, s.StragglerDist, !allowPartial); err != nil {
			return err
		}
		if s.ExploreValue, err = i64Field(st, "explore_value", 0, 1<<30, s.ExploreValue, !allowPartial); err != nil {
			return err
		}
		if s.StartStale, err = i32Field(st, "start_stale", 0, 1<<20, s.StartStale, !allowPartial); err != nil {
			return err
		}
		if s.CorridorWidth, err = i32Field(st, "corridor_width", 0, 1<<20, s.CorridorWidth, !allowPartial); err != nil {
			return err
		}
		if s.RepulseTicks, err = i32Field(st, "repulse_ticks", 1, 1<<20, s.RepulseTicks, !allowPartial); err != nil {
			return err
		}
		if s.MaxRepulses, err = i32Field(st, "max_repulses", 0, 1000, s.MaxRepulses, !allowPartial); err != nil {
			return err
		}
		if s.StageSlack, err = i32Field(st, "stage_slack", 0, 1<<20, s.StageSlack, !allowPartial); err != nil {
			return err
		}
		if s.ReinforceValue, err = i64Field(st, "reinforce_value", 0, 1<<30, s.ReinforceValue, !allowPartial); err != nil {
			return err
		}
		if s.SkillWithdraw, err = i32Field(st, "skill_withdraw", 0, 100, s.SkillWithdraw, !allowPartial); err != nil {
			return err
		}
		if s.SkillFocus, err = i32Field(st, "skill_focus", 0, 100, s.SkillFocus, !allowPartial); err != nil {
			return err
		}
		if s.WithdrawPct, err = i32Field(st, "withdraw_pct", 0, 100, s.WithdrawPct, !allowPartial); err != nil {
			return err
		}
		if s.WithdrawValue, err = i32Field(st, "withdraw_value", 0, 1<<20, s.WithdrawValue, !allowPartial); err != nil {
			return err
		}
	}
	if wt, err := fieldTable(t, "walls", !allowPartial); err != nil {
		return err
	} else if wt != nil {
		if err := rejectUnknownKeys(wt, "held_near", "breach_progress", "breach_reach", "breach_own", "breach_loss", "hold_back", "breach_give_up", "wall_linger", "held_ticks_base", "held_ticks_skill_coeff"); err != nil {
			return err
		}
		var err error
		w := &tc.Walls
		if w.HeldNear, err = i32Field(wt, "held_near", 0, 1<<20, w.HeldNear, !allowPartial); err != nil {
			return err
		}
		if w.BreachProgress, err = i32Field(wt, "breach_progress", 0, 1<<20, w.BreachProgress, !allowPartial); err != nil {
			return err
		}
		if w.BreachReach, err = i32Field(wt, "breach_reach", 0, 1<<20, w.BreachReach, !allowPartial); err != nil {
			return err
		}
		if w.BreachOwn, err = i32Field(wt, "breach_own", 0, 1<<20, w.BreachOwn, !allowPartial); err != nil {
			return err
		}
		if w.BreachLoss, err = i64Field(wt, "breach_loss", 0, 100, w.BreachLoss, !allowPartial); err != nil {
			return err
		}
		if w.HoldBack, err = i32Field(wt, "hold_back", 0, 1<<20, w.HoldBack, !allowPartial); err != nil {
			return err
		}
		if w.BreachGiveUp, err = i32Field(wt, "breach_give_up", 1, 1<<20, w.BreachGiveUp, !allowPartial); err != nil {
			return err
		}
		if w.WallLinger, err = i32Field(wt, "wall_linger", 0, 1<<20, w.WallLinger, !allowPartial); err != nil {
			return err
		}
		if w.HeldTicksBase, err = i32Field(wt, "held_ticks_base", 0, 1<<20, w.HeldTicksBase, !allowPartial); err != nil {
			return err
		}
		if w.HeldTicksSkillCoeff, err = i32Field(wt, "held_ticks_skill_coeff", 0, 100, w.HeldTicksSkillCoeff, !allowPartial); err != nil {
			return err
		}
	}
	if supt, err := fieldTable(t, "support", !allowPartial); err != nil {
		return err
	} else if supt != nil {
		if err := rejectUnknownKeys(supt, "scouts_max", "support_stray", "support_retry"); err != nil {
			return err
		}
		var err error
		if tc.Support.ScoutsMax, err = i32Field(supt, "scouts_max", 0, 1000, tc.Support.ScoutsMax, !allowPartial); err != nil {
			return err
		}
		if tc.Support.SupportStray, err = i32Field(supt, "support_stray", 0, 1<<20, tc.Support.SupportStray, !allowPartial); err != nil {
			return err
		}
		if tc.Support.SupportRetry, err = i32Field(supt, "support_retry", 0, 1<<20, tc.Support.SupportRetry, !allowPartial); err != nil {
			return err
		}
	}
	if airt, err := fieldTable(t, "air", !allowPartial); err != nil {
		return err
	} else if airt != nil {
		if err := rejectUnknownKeys(airt, "min_strike_wing", "strike_wait_max", "strike_margin", "strike_linger",
			"strike_retreat", "rally_radius", "strike_chain", "aa_exposure", "aa_mem_ticks", "air_seen_ticks",
			"fighter_tol", "scout_stale", "com_fresh", "com_passes"); err != nil {
			return err
		}
		var err error
		a := &tc.Air
		if a.MinStrikeWing, err = i32Field(airt, "min_strike_wing", 1, 1000, a.MinStrikeWing, !allowPartial); err != nil {
			return err
		}
		if a.StrikeWaitMax, err = i32Field(airt, "strike_wait_max", 0, 1<<20, a.StrikeWaitMax, !allowPartial); err != nil {
			return err
		}
		if a.StrikeMargin, err = i64Field(airt, "strike_margin", 0, 100000, a.StrikeMargin, !allowPartial); err != nil {
			return err
		}
		if a.StrikeLinger, err = i32Field(airt, "strike_linger", 0, 1<<20, a.StrikeLinger, !allowPartial); err != nil {
			return err
		}
		if a.StrikeRetreat, err = i64Field(airt, "strike_retreat", 0, 1000, a.StrikeRetreat, !allowPartial); err != nil {
			return err
		}
		if a.RallyRadius, err = i32Field(airt, "rally_radius", 0, 1<<20, a.RallyRadius, !allowPartial); err != nil {
			return err
		}
		if a.StrikeChain, err = i32Field(airt, "strike_chain", 0, 1<<20, a.StrikeChain, !allowPartial); err != nil {
			return err
		}
		if a.AAExposure, err = i64Field(airt, "aa_exposure", 0, 1<<20, a.AAExposure, !allowPartial); err != nil {
			return err
		}
		if a.AAMemTicks, err = i32Field(airt, "aa_mem_ticks", 1, 1<<20, a.AAMemTicks, !allowPartial); err != nil {
			return err
		}
		if a.AirSeenTicks, err = i32Field(airt, "air_seen_ticks", 0, 1<<20, a.AirSeenTicks, !allowPartial); err != nil {
			return err
		}
		if a.FighterTol, err = i32Field(airt, "fighter_tol", 1, 10000, a.FighterTol, !allowPartial); err != nil {
			return err
		}
		if a.ScoutStale, err = i32Field(airt, "scout_stale", 0, 1<<20, a.ScoutStale, !allowPartial); err != nil {
			return err
		}
		if a.ComFresh, err = i32Field(airt, "com_fresh", 0, 1<<20, a.ComFresh, !allowPartial); err != nil {
			return err
		}
		if a.ComPasses, err = i64Field(airt, "com_passes", 1, 1000, a.ComPasses, !allowPartial); err != nil {
			return err
		}
	}
	if ut, err := fieldTable(t, "unseen", !allowPartial); err != nil {
		return err
	} else if ut != nil {
		if err := rejectUnknownKeys(ut, "land_mem_ticks", "cal_prior", "land_reserve_r"); err != nil {
			return err
		}
		var err error
		if tc.Unseen.LandMemTicks, err = i32Field(ut, "land_mem_ticks", 1, 1<<20, tc.Unseen.LandMemTicks, !allowPartial); err != nil {
			return err
		}
		if tc.Unseen.CalPrior, err = i64Field(ut, "cal_prior", 0, 1<<30, tc.Unseen.CalPrior, !allowPartial); err != nil {
			return err
		}
		if tc.Unseen.LandReserveR, err = i32Field(ut, "land_reserve_r", 0, 1<<20, tc.Unseen.LandReserveR, !allowPartial); err != nil {
			return err
		}
	}
	if nt, err := fieldTable(t, "naval", !allowPartial); err != nil {
		return err
	} else if nt != nil {
		if err := rejectUnknownKeys(nt, "naval_reach", "water_search", "naval_explore_value", "naval_margin"); err != nil {
			return err
		}
		var err error
		if tc.Naval.NavalReach, err = i32Field(nt, "naval_reach", 0, 1<<20, tc.Naval.NavalReach, !allowPartial); err != nil {
			return err
		}
		if tc.Naval.WaterSearch, err = i32Field(nt, "water_search", 1, 64, tc.Naval.WaterSearch, !allowPartial); err != nil {
			return err
		}
		if tc.Naval.NavalExploreValue, err = i64Field(nt, "naval_explore_value", 0, 1<<30, tc.Naval.NavalExploreValue, !allowPartial); err != nil {
			return err
		}
		if tc.Naval.NavalMargin, err = i64Field(nt, "naval_margin", 0, 100000, tc.Naval.NavalMargin, !allowPartial); err != nil {
			return err
		}
	}
	return nil
}

func decodeSurvival(t *luadata.Table, s *ModernAISurvivalConfig, allowPartial bool) error {
	if err := rejectUnknownKeys(t, "params", "defaults", "constants"); err != nil {
		return err
	}
	if pt, err := fieldTable(t, "params", !allowPartial); err != nil {
		return err
	} else if pt != nil {
		if err := decodeParamSpecs(pt, &s.Params, allowPartial, s.Params); err != nil {
			return err
		}
		if !allowPartial && len(s.Params) != 4 {
			return &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("survival.params: expected 4 specs, got %d", len(s.Params))}
		}
	}
	if dt, err := fieldTable(t, "defaults", !allowPartial); err != nil {
		return err
	} else if dt != nil {
		merged := make(map[string]string, len(s.Defaults))
		if allowPartial {
			for _, kv := range s.Defaults {
				merged[kv.Key] = kv.Value
			}
		}
		for _, e := range dt.Entries() {
			k, ok := e.Key.AsString()
			if !ok {
				return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: "survival.defaults key must be string"}
			}
			var val string
			if e.Value.IsNil() {
				delete(merged, k)
				continue
			}
			switch {
			case e.Value.Kind() == luadata.KindString:
				val, _ = e.Value.AsString()
			case e.Value.Kind() == luadata.KindInt:
				n, _ := e.Value.AsInt64()
				val = fmt.Sprintf("%d", n)
			default:
				return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("survival.defaults[%q]: expected string or integer, got %s", k, e.Value.Kind())}
			}
			merged[k] = val
		}
		keys := make([]string, 0, len(merged))
		for k := range merged {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]ModernAIKV, 0, len(keys))
		for _, k := range keys {
			out = append(out, ModernAIKV{Key: k, Value: merged[k]})
		}
		s.Defaults = out
	}
	if ct, err := fieldTable(t, "constants", !allowPartial); err != nil {
		return err
	} else if ct != nil {
		if err := rejectUnknownKeys(ct, "econ_facing", "defend_share", "blast_clear", "human_room",
			"tower_start", "tower_room", "army_reach", "job_timeout", "build_timeout", "commander_towers",
			"banked_long", "max_fresh", "repair_block_ticks", "refuge_ticks", "refuge_near", "refuge_back",
			"com_leash", "leash_alert", "leash_warn", "rest_ticks", "rest_long", "rest_streak"); err != nil {
			return err
		}
		var err error
		c := &s.Constants
		if c.EconFacing, err = i64Field(ct, "econ_facing", 0, 1<<20, c.EconFacing, !allowPartial); err != nil {
			return err
		}
		if c.DefendShare, err = i64Field(ct, "defend_share", 0, 1<<20, c.DefendShare, !allowPartial); err != nil {
			return err
		}
		if c.BlastClear, err = i64Field(ct, "blast_clear", 0, 1<<20, c.BlastClear, !allowPartial); err != nil {
			return err
		}
		if c.HumanRoom, err = i32Field(ct, "human_room", 0, 1<<20, c.HumanRoom, !allowPartial); err != nil {
			return err
		}
		if c.TowerStart, err = i32Field(ct, "tower_start", 0, 1<<20, c.TowerStart, !allowPartial); err != nil {
			return err
		}
		if c.TowerRoom, err = i64Field(ct, "tower_room", 0, 1<<20, c.TowerRoom, !allowPartial); err != nil {
			return err
		}
		if c.ArmyReach, err = i64Field(ct, "army_reach", 0, 1<<20, c.ArmyReach, !allowPartial); err != nil {
			return err
		}
		if c.JobTimeout, err = i32Field(ct, "job_timeout", 1, 1<<20, c.JobTimeout, !allowPartial); err != nil {
			return err
		}
		if c.BuildTimeout, err = i32Field(ct, "build_timeout", 1, 1<<20, c.BuildTimeout, !allowPartial); err != nil {
			return err
		}
		if c.CommanderTowers, err = i32Field(ct, "commander_towers", 0, 1<<20, c.CommanderTowers, !allowPartial); err != nil {
			return err
		}
		if c.BankedLong, err = i32Field(ct, "banked_long", 0, 1<<20, c.BankedLong, !allowPartial); err != nil {
			return err
		}
		if c.MaxFresh, err = i32Field(ct, "max_fresh", 1, 100, c.MaxFresh, !allowPartial); err != nil {
			return err
		}
		if c.RepairBlockTicks, err = i32Field(ct, "repair_block_ticks", 0, 1<<20, c.RepairBlockTicks, !allowPartial); err != nil {
			return err
		}
		if c.RefugeTicks, err = i32Field(ct, "refuge_ticks", 0, 1<<20, c.RefugeTicks, !allowPartial); err != nil {
			return err
		}
		if c.RefugeNear, err = i32Field(ct, "refuge_near", 0, 1<<20, c.RefugeNear, !allowPartial); err != nil {
			return err
		}
		if c.RefugeBack, err = i32Field(ct, "refuge_back", 0, 1<<20, c.RefugeBack, !allowPartial); err != nil {
			return err
		}
		if c.ComLeash, err = i32Field(ct, "com_leash", 0, 1<<20, c.ComLeash, !allowPartial); err != nil {
			return err
		}
		if c.LeashAlert, err = i32Field(ct, "leash_alert", 0, 1<<20, c.LeashAlert, !allowPartial); err != nil {
			return err
		}
		if c.LeashWarn, err = i32Field(ct, "leash_warn", 0, 1<<20, c.LeashWarn, !allowPartial); err != nil {
			return err
		}
		if c.RestTicks, err = i32Field(ct, "rest_ticks", 0, 1<<20, c.RestTicks, !allowPartial); err != nil {
			return err
		}
		if c.RestLong, err = i32Field(ct, "rest_long", 0, 1<<20, c.RestLong, !allowPartial); err != nil {
			return err
		}
		if c.RestStreak, err = i32Field(ct, "rest_streak", 1, 1000, c.RestStreak, !allowPartial); err != nil {
			return err
		}
	}
	return nil
}

func decodeUnitOverrides(t *luadata.Table, dst *[]ModernAIUnitOverride) error {
	entries := t.Entries()
	byKey := make(map[string]ModernAIUnitOverride, len(entries))
	for _, e := range entries {
		rawKey, ok := e.Key.AsString()
		if !ok || rawKey == "" {
			return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: "unit_overrides keys must be non-empty unit name strings"}
		}
		key := CanonicalKey(rawKey)
		if key == "" {
			return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: "unit_overrides keys must be non-empty unit name strings"}
		}
		sub, ok := e.Value.AsTable()
		if !ok {
			return &luadata.Error{Kind: luadata.ErrType, Line: e.Line, Column: e.Column, Msg: fmt.Sprintf("unit_overrides[%q]: expected table", rawKey)}
		}
		if err := rejectUnknownKeys(sub, "ban", "roles", "add_roles", "remove_roles", "weight_permille", "dps_permille"); err != nil {
			return err
		}
		ov := ModernAIUnitOverride{
			Key:            key,
			WeightPermille: 1000,
			DPSPermille:    1000,
		}
		var err error
		if ov.Ban, err = luadata.BoolOr(sub, "ban", false); err != nil {
			return err
		}
		if rt, err := luadata.TableOr(sub, "roles", nil); err != nil {
			return err
		} else if rt != nil {
			mask, err := decodeRoleMask(rt)
			if err != nil {
				return err
			}
			ov.HasRoleMask = true
			ov.RoleMask = mask
		}
		if rt, err := luadata.TableOr(sub, "add_roles", nil); err != nil {
			return err
		} else if rt != nil {
			mask, err := decodeRoleMask(rt)
			if err != nil {
				return err
			}
			ov.AddRoleMask = mask
		}
		if rt, err := luadata.TableOr(sub, "remove_roles", nil); err != nil {
			return err
		} else if rt != nil {
			mask, err := decodeRoleMask(rt)
			if err != nil {
				return err
			}
			ov.RemoveRoleMask = mask
		}
		if ov.WeightPermille, err = luadata.Int32Range(sub, "weight_permille", 0, 100000, 1000); err != nil {
			return err
		}
		if ov.DPSPermille, err = luadata.Int32Range(sub, "dps_permille", 0, 100000, 1000); err != nil {
			return err
		}
		byKey[key] = ov
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]ModernAIUnitOverride, 0, len(keys))
	for _, k := range keys {
		out = append(out, byKey[k])
	}
	*dst = out
	return nil
}

func decodeRoleMask(t *luadata.Table) (uint32, error) {
	n := int(t.Len())
	var mask uint32
	for i := 1; i <= n; i++ {
		v, line, col, ok := t.GetWithPos(luadata.Int64(int64(i)))
		if !ok || v.IsNil() {
			return 0, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("roles[%d] missing", i)}
		}
		name, ok := v.AsString()
		if !ok {
			return 0, &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("roles[%d]: expected role name string", i)}
		}
		bit, exists := roleNameToBit[CanonicalKey(name)]
		if !exists {
			return 0, &luadata.Error{Kind: luadata.ErrType, Line: line, Column: col, Msg: fmt.Sprintf("unknown role name %q", name)}
		}
		mask |= bit
	}
	return mask, nil
}

// --- Canonical binary serialization & hashing ---

// EncodeModernAI serializes cfg into a canonical compact binary payload.
// Callers use this for network setup extensions and semantic hashing.
func EncodeModernAI(cfg *ModernAIConfig) []byte {
	if cfg == nil {
		cfg = DefaultModernAIConfig()
	}
	var buf bytes.Buffer
	buf.WriteByte(1) // binary format version 1
	encodeValue(&buf, reflect.ValueOf(*cfg))
	return buf.Bytes()
}

// DecodeModernAI parses a binary payload produced by EncodeModernAI.
func DecodeModernAI(data []byte) (*ModernAIConfig, error) {
	if len(data) < 1 || data[0] != 1 {
		return nil, fmt.Errorf("nanolathe: invalid modern_ai binary payload")
	}
	r := bytes.NewReader(data[1:])
	var out ModernAIConfig
	if err := decodeValue(r, reflect.ValueOf(&out).Elem()); err != nil {
		return nil, fmt.Errorf("nanolathe: invalid modern_ai binary payload: %w", err)
	}
	if r.Len() != 0 {
		return nil, fmt.Errorf("nanolathe: trailing %d bytes in modern_ai binary payload", r.Len())
	}
	if err := validateDecodedModernAI(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

var canonicalUtilityParamNames = [...]string{
	"h", "demand_bp", "e_ratio", "w_metal", "w_energy", "w_factory", "w_defense", "def_plan",
	"w_radar", "w_maker", "w_storage", "w_assist", "w_tech", "w_cons", "w_army", "w_aa",
	"w_range", "w_mix", "w_scout", "v_ref", "travel_half", "threat_half", "hysteresis",
	"eco_early", "eco_late", "eco_ramp", "att_min", "att_grow", "att_ratio", "com_radius",
	"spots_per_con", "fac_time", "w_air", "naval", "air", "tech", "tech_time", "tech_income",
	"w_upgrade", "layout", "w_reclaim", "reach_mix", "fleet", "tidal_field", "growth",
	"long_growth", "fac_first", "w_fac_first", "expand", "expand_from", "army", "metal",
	"fac_backoff", "breadth", "cloak", "gates", "play", "radar_home", "wall_build", "wall_from",
}

var canonicalSurvivalParamNames = [...]string{
	"survival", "sv_tower", "sv_walls", "sv_claim",
}

var canonicalTraitKeys = [...]string{
	"trait_aggression", "trait_raids", "trait_towers", "trait_expansion",
	"trait_tech", "trait_heavy", "trait_air", "trait_scouting",
}

// Validate checks every schema, divisor, slice-bound, style/personality
// cross-reference, and survival default invariant on c. A nil receiver is
// treated as the embedded stock default and returns nil.
func (c *ModernAIConfig) Validate() error {
	if c == nil {
		return nil
	}
	if c.SchemaVersion != 1 {
		return fmt.Errorf("nanolathe: invalid modern_ai schema_version %d", c.SchemaVersion)
	}
	for _, p := range []struct {
		name string
		v    ModernAIPersona
	}{
		{"easy", c.Personas.Easy},
		{"medium", c.Personas.Medium},
		{"hard", c.Personas.Hard},
		{"max", c.Personas.Max},
	} {
		if p.v.ThinkEvery == 0 {
			return fmt.Errorf("nanolathe: modern_ai personas.%s.think_every must be positive", p.name)
		}
		if p.v.APM < 0 || p.v.Burst < 0 {
			return fmt.Errorf("nanolathe: modern_ai personas.%s apm/burst must be non-negative", p.name)
		}
		if p.v.Attention <= 0 {
			return fmt.Errorf("nanolathe: modern_ai personas.%s.attention must be positive", p.name)
		}
		if p.v.Skill < 0 || p.v.Skill > 100 {
			return fmt.Errorf("nanolathe: modern_ai personas.%s.skill %d out of range [0, 100]", p.name, p.v.Skill)
		}
		if p.v.Ambition < 1 || p.v.Ambition > 100 {
			return fmt.Errorf("nanolathe: modern_ai personas.%s.ambition %d out of range [1, 100]", p.name, p.v.Ambition)
		}
	}

	if len(c.Utility.Params) != len(canonicalUtilityParamNames) {
		return fmt.Errorf("nanolathe: modern_ai utility.params length %d != %d", len(c.Utility.Params), len(canonicalUtilityParamNames))
	}
	seenUtilParams := make(map[string]struct{}, len(c.Utility.Params))
	for i := range c.Utility.Params {
		sp := &c.Utility.Params[i]
		if !slices.Contains(canonicalUtilityParamNames[:], sp.Name) {
			return fmt.Errorf("nanolathe: modern_ai utility.params unknown param %q", sp.Name)
		}
		if _, dup := seenUtilParams[sp.Name]; dup {
			return fmt.Errorf("nanolathe: modern_ai utility.params duplicate param %q", sp.Name)
		}
		seenUtilParams[sp.Name] = struct{}{}
		if sp.Min > sp.Default || sp.Default > sp.Max {
			return fmt.Errorf("nanolathe: modern_ai utility.params[%q] invalid bounds [%d, %d] with default %d", sp.Name, sp.Min, sp.Max, sp.Default)
		}
	}
	for i := range c.Utility.AmbitionScales {
		as := &c.Utility.AmbitionScales[i]
		if as.Name == "" || as.Low < 0 {
			return fmt.Errorf("nanolathe: modern_ai utility.ambition_scales[%d] invalid", i)
		}
	}
	for i := range c.Utility.OpeningJitter {
		oj := &c.Utility.OpeningJitter[i]
		if oj.Name == "" || oj.Pct < 0 {
			return fmt.Errorf("nanolathe: modern_ai utility.opening_jitter[%d] invalid", i)
		}
	}

	if len(c.Utility.Styles) == 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.styles must not be empty")
	}
	seenStyles := make(map[string]struct{}, len(c.Utility.Styles))
	var totalStyleWeight int64
	for i := range c.Utility.Styles {
		st := &c.Utility.Styles[i]
		if st.Name == "" || st.Name == "random" {
			return fmt.Errorf("nanolathe: modern_ai utility.styles[%d] invalid name %q", i, st.Name)
		}
		if _, dup := seenStyles[st.Name]; dup {
			return fmt.Errorf("nanolathe: modern_ai utility.styles duplicate name %q", st.Name)
		}
		seenStyles[st.Name] = struct{}{}
		if st.Weight < 0 {
			return fmt.Errorf("nanolathe: modern_ai utility.styles[%q] weight must be non-negative", st.Name)
		}
		totalStyleWeight += int64(st.Weight)
		for j, lw := range st.Lead {
			if lw < 0 {
				return fmt.Errorf("nanolathe: modern_ai utility.styles[%q].lead[%d] must be non-negative", st.Name, j)
			}
		}
	}
	vdStyle := c.Utility.VarietyDefaults.Style
	if vdStyle != "" && vdStyle != "random" {
		if _, ok := seenStyles[vdStyle]; !ok {
			return fmt.Errorf("nanolathe: modern_ai utility.variety_defaults.style %q not found in utility.styles", vdStyle)
		}
	} else if totalStyleWeight <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.styles total weight must be positive when variety_defaults.style is %q", vdStyle)
	}

	pc := &c.Utility.Personalities
	if pc.TraitMax <= 0 || pc.TraitHalf <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.personalities trait_max and trait_half must be positive")
	}
	if pc.TraitNoise < 0 || pc.SteadyLean < 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.personalities trait_noise and steady_lean must be non-negative")
	}
	if pc.AggrLaunchLo <= 0 || pc.AggrLaunchHi <= 0 || pc.AggrEngage < 0 ||
		pc.RaidSplitLo <= 0 || pc.RaidSplitHi <= 0 || pc.RaidHarassLo <= 0 || pc.RaidHarassHi <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.personalities aggression/raid scales invalid")
	}
	if len(pc.Archetypes) == 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.personalities.archetypes must not be empty")
	}
	seenArch := make(map[string]struct{}, len(pc.Archetypes))
	for i := range pc.Archetypes {
		ar := &pc.Archetypes[i]
		if ar.Name == "" || ar.Name == "off" || ar.Name == "random" {
			return fmt.Errorf("nanolathe: modern_ai utility.personalities.archetypes[%d] invalid name %q", i, ar.Name)
		}
		if _, dup := seenArch[ar.Name]; dup {
			return fmt.Errorf("nanolathe: modern_ai utility.personalities.archetypes duplicate name %q", ar.Name)
		}
		seenArch[ar.Name] = struct{}{}
		for j, v := range ar.Centre {
			if v < -pc.TraitMax || v > pc.TraitMax {
				return fmt.Errorf("nanolathe: modern_ai archetype %q centre[%d]=%d out of range [-%d, %d]", ar.Name, j, v, pc.TraitMax, pc.TraitMax)
			}
		}
	}
	vdPers := c.Utility.VarietyDefaults.Personality
	if vdPers != "" && vdPers != "off" && vdPers != "random" {
		if _, ok := seenArch[vdPers]; !ok {
			return fmt.Errorf("nanolathe: modern_ai utility.variety_defaults.personality %q not found in utility.personalities.archetypes", vdPers)
		}
	}
	for i := range pc.TraitParams {
		tp := &pc.TraitParams[i]
		switch tp.Trait {
		case "aggression", "raids", "towers", "expansion", "tech", "heavy", "air", "scouting":
		default:
			return fmt.Errorf("nanolathe: modern_ai utility.personalities.trait_params[%d] unknown trait %q", i, tp.Trait)
		}
		if tp.Name == "" || tp.Lo < 0 || tp.Hi < 0 {
			return fmt.Errorf("nanolathe: modern_ai utility.personalities.trait_params[%d] invalid", i)
		}
	}

	w := &c.Utility.Wave
	if w.WaveShare <= 0 || w.WaveFloor <= 0 || w.WaveJitLo <= 0 || w.WaveJitHi < w.WaveJitLo ||
		w.AttackSpotIncome <= 0 || w.AttackIncomeLo <= 0 || w.BankPercent < 0 || w.BankPercent > 100 {
		return fmt.Errorf("nanolathe: modern_ai utility.wave has invalid bounds or zero divisor")
	}
	if c.Utility.Expand.ConsRamp <= 0 || c.Utility.Expand.FacIncome <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.expand divisors must be positive")
	}
	if c.Utility.DefenseTime.TimeZones <= 0 || c.Utility.DefenseTime.TimeFade <= c.Utility.DefenseTime.TimeFull {
		return fmt.Errorf("nanolathe: modern_ai utility.defense_time bounds invalid")
	}
	if c.Utility.DefenseFront.FrontMixHi < c.Utility.DefenseFront.FrontMixLo {
		return fmt.Errorf("nanolathe: modern_ai utility.defense_front front_mix_hi < front_mix_lo")
	}
	dp := &c.Utility.DefensePlan
	if dp.DefZone <= 0 || dp.DefCover <= 0 || dp.DefLane <= 0 || dp.DefRefSecs <= 0 || dp.DefWRef <= 0 ||
		dp.DefTau <= 0 || dp.DefTauAtk <= 0 || dp.DefFresh <= 0 || dp.DefCross < 1 || dp.DefTauFlow <= 0 || dp.DefFlowShare <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.defense_plan divisors must be positive")
	}
	ua := &c.Utility.Army
	if ua.FacIncome <= 0 || ua.TypeVR <= 0 || ua.AtkFull <= 0 || ua.SurCovHi <= ua.SurCovLo {
		return fmt.Errorf("nanolathe: modern_ai utility.army bounds or divisors invalid")
	}
	if c.Utility.Growth.FacIncome <= 0 || c.Utility.Growth.ConsPerMexHi < c.Utility.Growth.ConsPerMexLo {
		return fmt.Errorf("nanolathe: modern_ai utility.growth bounds or divisors invalid")
	}
	if c.Utility.Economy.ReassessTicks <= 0 || c.Utility.Economy.RetreatTicks <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.economy ticks must be positive")
	}
	if c.Utility.Production.MexPowerHi <= c.Utility.Production.MexPowerLo {
		return fmt.Errorf("nanolathe: modern_ai utility.production mex_power_hi <= mex_power_lo")
	}
	op := &c.Utility.Opening
	if op.OpenClearR <= 0 || op.OpenClearPicks < 1 || op.OpenClearPicks > 64 ||
		op.OpenRefRate <= 0 || op.OpenReclaimEnd < op.OpenReclaimFull ||
		op.OpenRecentN < 1 || op.OpenRecentN > 128 || op.OpenStallHi <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.opening bounds invalid")
	}
	if c.Utility.Cloak.Runway <= 0 || c.Utility.Cloak.ReserveDiv <= 0 {
		return fmt.Errorf("nanolathe: modern_ai utility.cloak divisors must be positive")
	}
	g := &c.Utility.Gates
	if g.IncomeSecs <= 0 || g.Save <= 0 || g.PadR <= 0 || g.Trips < 1 || g.Trips > 1024 ||
		g.EntryR <= 0 || g.CaptureWait <= 0 || g.RetryR <= 0 || g.InFlight <= 0 ||
		g.FlightTicks <= 0 || g.DemandTicks <= 0 || g.DemandUnits <= 0 || g.Groups < 1 || g.Groups > 1024 {
		return fmt.Errorf("nanolathe: modern_ai utility.gates bounds invalid")
	}

	if len(c.Tactics.Keys) == 0 {
		return fmt.Errorf("nanolathe: modern_ai tactics.keys must not be empty")
	}
	seenTacticsKeys := make(map[string]struct{}, len(c.Tactics.Keys))
	for i := range c.Tactics.Keys {
		tk := &c.Tactics.Keys[i]
		if tk.Name == "" {
			return fmt.Errorf("nanolathe: modern_ai tactics.keys[%d] name must not be empty", i)
		}
		if _, dup := seenTacticsKeys[tk.Name]; dup {
			return fmt.Errorf("nanolathe: modern_ai tactics.keys duplicate name %q", tk.Name)
		}
		seenTacticsKeys[tk.Name] = struct{}{}
	}
	if c.Tactics.Defaults.HarassUnits <= 0 ||
		c.Tactics.Army.ThreatTicks <= 0 || c.Tactics.Army.RaidOffValue > c.Tactics.Army.RaidOnValue || c.Tactics.Army.DefendOffValue > c.Tactics.Army.DefendOnValue ||
		c.Tactics.Squad.StageRadius <= 0 || c.Tactics.Squad.RepulseTicks < 1 ||
		c.Tactics.Walls.BreachGiveUp <= 0 ||
		c.Tactics.Air.MinStrikeWing <= 0 || c.Tactics.Air.AAMemTicks <= 0 || c.Tactics.Air.FighterTol <= 0 || c.Tactics.Air.ComPasses <= 0 ||
		c.Tactics.Unseen.LandMemTicks <= 0 ||
		c.Tactics.Naval.WaterSearch <= 0 {
		return fmt.Errorf("nanolathe: modern_ai tactics bounds or divisors invalid")
	}

	if len(c.Survival.Params) != len(canonicalSurvivalParamNames) {
		return fmt.Errorf("nanolathe: modern_ai survival.params length %d != %d", len(c.Survival.Params), len(canonicalSurvivalParamNames))
	}
	seenSurvParams := make(map[string]struct{}, len(c.Survival.Params))
	for i := range c.Survival.Params {
		sp := &c.Survival.Params[i]
		if !slices.Contains(canonicalSurvivalParamNames[:], sp.Name) {
			return fmt.Errorf("nanolathe: modern_ai survival.params unknown param %q", sp.Name)
		}
		if _, dup := seenSurvParams[sp.Name]; dup {
			return fmt.Errorf("nanolathe: modern_ai survival.params duplicate param %q", sp.Name)
		}
		seenSurvParams[sp.Name] = struct{}{}
		if sp.Min > sp.Default || sp.Default > sp.Max {
			return fmt.Errorf("nanolathe: modern_ai survival.params[%q] invalid bounds [%d, %d] with default %d", sp.Name, sp.Min, sp.Max, sp.Default)
		}
	}
	sc := &c.Survival.Constants
	if sc.JobTimeout <= 0 || sc.BuildTimeout <= 0 || sc.MaxFresh <= 0 || sc.RestStreak <= 0 {
		return fmt.Errorf("nanolathe: modern_ai survival.constants timeouts/maxes must be positive")
	}
	for i := range c.Survival.Defaults {
		kv := &c.Survival.Defaults[i]
		if err := validateModernAIParamPair(c, kv.Key, kv.Value, seenStyles, seenArch); err != nil {
			return fmt.Errorf("nanolathe: modern_ai survival.defaults[%q]=%q: %w", kv.Key, kv.Value, err)
		}
	}
	seenUnitOverrides := make(map[string]struct{}, len(c.UnitOverrides))
	for i := range c.UnitOverrides {
		ov := &c.UnitOverrides[i]
		if strings.TrimSpace(ov.Key) == "" {
			return fmt.Errorf("nanolathe: modern_ai unit_overrides[%d] key must not be empty", i)
		}
		ck := CanonicalKey(ov.Key)
		if ck == "" {
			return fmt.Errorf("nanolathe: modern_ai unit_overrides[%d] key %q canonicalizes to empty", i, ov.Key)
		}
		if _, dup := seenUnitOverrides[ck]; dup {
			return fmt.Errorf("nanolathe: modern_ai unit_overrides duplicate key %q", ov.Key)
		}
		seenUnitOverrides[ck] = struct{}{}
		if ov.WeightPermille < 0 || ov.WeightPermille > 100000 {
			return fmt.Errorf("nanolathe: modern_ai unit_overrides[%q].weight_permille %d out of range [0, 100000]", ov.Key, ov.WeightPermille)
		}
		if ov.DPSPermille < 0 || ov.DPSPermille > 100000 {
			return fmt.Errorf("nanolathe: modern_ai unit_overrides[%q].dps_permille %d out of range [0, 100000]", ov.Key, ov.DPSPermille)
		}
	}
	return nil
}

func validateModernAIParamPair(c *ModernAIConfig, key, value string, styles, archs map[string]struct{}) error {
	n, err := strconv.ParseInt(value, 10, 32)
	plain := err == nil && strconv.FormatInt(n, 10) == value
	isWordKey := key == "style" || key == "personality" || key == "pv"

	for i := range c.Utility.Params {
		sp := &c.Utility.Params[i]
		if sp.Name != key {
			continue
		}
		if !plain {
			return fmt.Errorf("want an integer")
		}
		if n < int64(sp.Min) || n > int64(sp.Max) {
			return fmt.Errorf("want an integer in %d..%d", sp.Min, sp.Max)
		}
		return nil
	}

	switch key {
	case "style":
		if value == "random" {
			return nil
		}
		if _, ok := styles[value]; !ok {
			return fmt.Errorf("unknown style %q", value)
		}
		return nil
	case "personality":
		if value == "off" || value == "random" {
			return nil
		}
		if _, ok := archs[value]; !ok {
			return fmt.Errorf("unknown personality %q", value)
		}
		return nil
	}
	if slices.Contains(canonicalTraitKeys[:], key) {
		if !plain {
			return fmt.Errorf("want an integer")
		}
		tMax := int64(c.Utility.Personalities.TraitMax)
		if n < -tMax || n > tMax {
			return fmt.Errorf("want an integer in %d..%d", -tMax, tMax)
		}
		return nil
	}
	switch key {
	case "jitter", "att_curve", "att_lag", "att_build", "tower_time", "wide_base", "open_fam":
		if !plain || n < 0 || n > 1 {
			return fmt.Errorf("want 0 or 1")
		}
		return nil
	case "att_share":
		if !plain || n < 1 || n > 400 {
			return fmt.Errorf("want an integer in 1..400")
		}
		return nil
	case "att_floor":
		if !plain || n < 1 || n > 20000 {
			return fmt.Errorf("want an integer in 1..20000")
		}
		return nil
	case "open_reclaim":
		if !plain || n < 0 || n > 400 {
			return fmt.Errorf("want an integer in 0..400")
		}
		return nil
	case "open_reclaim_hi":
		if !plain || n < 1 || n > 1000 {
			return fmt.Errorf("want an integer in 1..1000")
		}
		return nil
	case "open_reclaim_end":
		if !plain || n < 1 || n > 60 {
			return fmt.Errorf("want an integer in 1..60")
		}
		return nil
	case "open_army":
		if !plain || n < 0 || n > 3 {
			return fmt.Errorf("want an integer in 0..3")
		}
		return nil
	case "open_follow":
		if !plain || n < 0 || n > 2 {
			return fmt.Errorf("want an integer in 0..2")
		}
		return nil
	}

	for i := range c.Survival.Params {
		sp := &c.Survival.Params[i]
		if sp.Name != key {
			continue
		}
		if !plain || n < int64(sp.Min) || n > int64(sp.Max) {
			return fmt.Errorf("want an integer in %d..%d", sp.Min, sp.Max)
		}
		return nil
	}

	for i := range c.Tactics.Keys {
		tk := &c.Tactics.Keys[i]
		if tk.Name != key {
			continue
		}
		if !plain && !isWordKey {
			return fmt.Errorf("want an integer")
		}
		switch {
		case key == "pv":
			if value != "main" {
				return fmt.Errorf("want main")
			}
		case tk.Knob:
			if n < tk.Min {
				return fmt.Errorf("want an integer of at least %d", tk.Min)
			}
		default:
			if n != 0 && n != 1 {
				return fmt.Errorf("want 0 or 1")
			}
		}
		return nil
	}
	return fmt.Errorf("unknown parameter %q", key)
}

func validateDecodedModernAI(cfg *ModernAIConfig) error {
	return cfg.Validate()
}

func encodeValue(w *bytes.Buffer, v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			w.WriteByte(1)
		} else {
			w.WriteByte(0)
		}
	case reflect.Int32:
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(v.Int()))
		w.Write(b[:])
	case reflect.Uint32:
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(v.Uint()))
		w.Write(b[:])
	case reflect.Int64:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(v.Int()))
		w.Write(b[:])
	case reflect.String:
		s := v.String()
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(len(s)))
		w.Write(b[:])
		w.WriteString(s)
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			encodeValue(w, v.Index(i))
		}
	case reflect.Slice:
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(v.Len()))
		w.Write(b[:])
		for i := 0; i < v.Len(); i++ {
			encodeValue(w, v.Index(i))
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			encodeValue(w, v.Field(i))
		}
	}
}

func decodeValue(r *bytes.Reader, v reflect.Value) error {
	switch v.Kind() {
	case reflect.Bool:
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		if b > 1 {
			return fmt.Errorf("invalid bool byte %d", b)
		}
		v.SetBool(b == 1)
	case reflect.Int32:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return err
		}
		v.SetInt(int64(int32(binary.BigEndian.Uint32(b[:]))))
	case reflect.Uint32:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return err
		}
		v.SetUint(uint64(binary.BigEndian.Uint32(b[:])))
	case reflect.Int64:
		var b [8]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return err
		}
		v.SetInt(int64(binary.BigEndian.Uint64(b[:])))
	case reflect.String:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(b[:])
		if n > 64<<10 {
			return fmt.Errorf("string length %d exceeds limit", n)
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}
		v.SetString(string(buf))
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := decodeValue(r, v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Slice:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(b[:])
		if n > 4096 {
			return fmt.Errorf("slice length %d exceeds limit", n)
		}
		sl := reflect.MakeSlice(v.Type(), int(n), int(n))
		for i := 0; i < int(n); i++ {
			if err := decodeValue(r, sl.Index(i)); err != nil {
				return err
			}
		}
		v.Set(sl)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := decodeValue(r, v.Field(i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func modernAISemanticDigest(cfg *ModernAIConfig) [32]byte {
	d := newSemanticDigest("nanolathe/sim-content/modern-ai/1")
	payload := EncodeModernAI(cfg)
	d.u64(uint64(len(payload)))
	d.write(payload)
	return d.sum()
}

func writeModernAIHash(w io.Writer, cfg *ModernAIConfig) {
	if cfg == nil || cfg.IsStockDefault() {
		return
	}
	payload := EncodeModernAI(cfg)
	fmt.Fprintf(w, "modern_ai %d ", len(payload))
	_, _ = w.Write(payload)
	_, _ = io.WriteString(w, "\n")
}
