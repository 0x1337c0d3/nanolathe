// The unit (FBI) compiler.

package content

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/cob"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// MobilityDomain is the placement/routing domain selected from authored unit
// capability fields.  It is deliberately narrower than CanMove: factory
// admission needs to distinguish an aircraft from a ground mover even when
// an aircraft has no movement-class record [04 §6.4][02 "Unit record"].
type MobilityDomain uint8

const (
	MobilityUnknown MobilityDomain = iota
	MobilityFixed
	MobilityGround
	MobilityAircraft
)

// FacingMask is the authored cardinal-facing set used by structure rotation.
// The bit order follows the extension's rotation indices: S, E, N, W
// research/extensions/community-patch-engine.md, CP-CON-5.
type FacingMask uint8

const (
	FacingSouth FacingMask = 1 << iota
	FacingEast
	FacingNorth
	FacingWest
)

const (
	unitExtRotations uint16 = 1 << iota
	unitExtVeterancyThresholds
	unitExtVeterancyAccuracyBuffRate
	unitExtTransportedExplodeAs
	unitExtTransportedSelfDestructAs
	unitExtPreviewPieces
	unitExtPreviewPiecesS
	unitExtPreviewPiecesE
	unitExtPreviewPiecesN
	unitExtPreviewPiecesW
	unitExtPreviewFaceOpponent
	unitExtPreviewObject3D
)

var defaultVeterancyThresholds = [...]uint32{5, 10, 15, 20, 25}

// String returns the stable diagnostic spelling for a mobility domain.
func (d MobilityDomain) String() string {
	switch d {
	case MobilityFixed:
		return "fixed"
	case MobilityGround:
		return "ground"
	case MobilityAircraft:
		return "aircraft"
	default:
		return "unknown"
	}
}

// UnitDef is a compiled unit definition [02 "Unit record (.fbi)"].
// DefinitionHeader must be the first field per catalog convention [02 §5].
type UnitDef struct {
	DefinitionHeader
	// extensionKeys records source presence separately from the compiled value.
	// Extension fields contribute to identity only when authored, preserving the
	// retail catalog digest when every key is absent [DESIGN_COMMUNITY_PATCH §5].
	extensionKeys uint16
	// DiscoveryProvenance identifies the source of admission and the fields
	// retained across secondary parsing; Provenance identifies the active FBI
	// source for runtime fields [02 R-CAT-01 §§4–5].
	DiscoveryProvenance Provenance
	// DiscoveryOnly records have not received the secondary gameplay parse;
	// category and weapon linking must preserve allocation zeros [02 R-CAT-01 §5].
	DiscoveryOnly bool
	// UnitDefID is the stable 1-based catalog ID (zero is the null sentinel)
	// used by category membership masks [02 §5] [R-P0-03].
	UnitDefID uint32
	// Identity and presentation [02 "Unit record (.fbi)"].
	UnitName      string // unitname string 32 empty — canonical catalog name [02 "Unit record"]
	Name          string // language-prefixed name trial <Language>name then name [02 §3] C7, 32 default empty
	Description   string // language-prefixed description [02 §3] C7, 64 default empty
	Side          string // side string 30 empty [02 "Unit record"] — faction tag
	ObjectName    string // objectname string 32 empty — 3DO model name [02 "Unit record"]
	Category      string // category string 100 empty — category token list [02 "Unit record"]
	SoundCategory string // soundcategory string 100 empty — resolves to sound-category index [02 "Unit record"]
	Corpse        string // corpse string 100 empty — resolves to feature identity [02 "Unit record"]
	MovementClass string // movementclass string 100 empty — resolves to movement class [02 "Unit record"]
	// MobilityDomain is derived after capability fields are read. A class-less
	// aircraft is valid for factory admission; a class-less non-air mobile is
	// unresolved and remains a permanent content error [04 §6.4].
	MobilityDomain        MobilityDomain
	Weapon1               string // weapon1 string 128 empty — resolves to weapon identity [02 "Unit record"]
	Weapon2               string // weapon2 string 128 empty [02 "Unit record"]
	Weapon3               string // weapon3 string 128 empty [02 "Unit record"]
	ExplodeAs             string // explodeas string 128 empty — resolves to weapon identity [02 "Unit record"]
	SelfDestructAs        string // selfdestructas string 128 empty [02 "Unit record"]
	YardMap               string // YardMap string 1024 empty — occupancy map text [02 "Unit record"]
	DefaultMissionType    string // defaultmissiontype string 100 empty [02 "Unit record"]
	BadTargetCategoryWPRI string // wpri_badTargetCategory string 100 default none [02 "Unit record"]
	BadTargetCategoryWSEC string // wsec_badTargetCategory string 100 default none [02 "Unit record"]
	BadTargetCategoryWSPE string // wspe_badTargetCategory string 100 default none [02 "Unit record"]
	NoChaseCategory       string // noChaseCategory string 100 default none [02 "Unit record"]
	AIWeight              string // ai_weight string 64, default empty; parsed by the AI profile grammar [02 "Unit record"][08 "Established AI-facing data and rooted planner"]

	// Community-authored metadata is parsed in every gameplay mode and remains
	// inert until a rule or presentation consumer uses it
	// research/extensions/community-patch-engine.md, CP-UD-1/2, CP-CON-5 and
	// CP-DMG-3.
	Rotations                 FacingMask // south is always present; authored letters add E/N/W
	VeterancyThresholds       []uint32   // invalid tokens dropped; empty/all-invalid uses 5,10,15,20,25
	VeterancyAccuracyBuffRate int32      // absent defaults to 12; authored values <= 0 compile to off (0)
	TransportedExplodeAs      string
	TransportedSelfDestructAs string
	PreviewPieces             string
	PreviewPiecesS            string
	PreviewPiecesE            string
	PreviewPiecesN            string
	PreviewPiecesW            string
	PreviewFaceOpponent       bool
	PreviewObject3D           string
	// ai_limit remains in Unknown because research found no semantic reader for
	// this definition field. Embedded limit directives in ai_weight are instead
	// registered by the AI profile application boundary [08 "Established
	// AI-facing data and rooted planner"].
	// Linked category masks. These are value sets indexed by candidate unit
	// definition ID; downstream code need not re-tokenize authored strings
	// [R-P0-03; 06 §3.1].
	BadTargetCategoryWPRIMask CategoryMask
	BadTargetCategoryWSECMask CategoryMask
	BadTargetCategoryWSPEMask CategoryMask
	NoChaseCategoryMask       CategoryMask
	// UnitMask is this definition's own single-ID membership value. Consumers
	// can intersect it with linked target masks without re-tokenizing strings.
	UnitMask CategoryMask
	// NanolatheInfector is derived once from Category: an exact,
	// case-insensitive, whitespace-delimited NANOLATHE_INFECTOR token. Rules
	// read this immutable answer instead of re-tokenizing per query. Category
	// already carries the authored bytes into both catalog identities, so the
	// derived flag adds none (DESIGN_UNITS_ORDERS_COB "Modern infection").
	NanolatheInfector bool
	// BuilderSpeed is the Builder speed mutator's factor, recorded only on the
	// builder definitions of a mutated per-battle clone. It is Nanolathe policy,
	// not an authored key: the zero value is the identity, which every compiled
	// catalog carries. Unlike every other mutated field, it is read by engine
	// code rather than by retail arithmetic: the builder's script runs its
	// build-animation functions this many times faster, and a mobile ground
	// builder starts placement once in reach
	// (docs/DESIGN_MODS_MUTATORS.md "Builder speed").
	BuilderSpeed Factor

	// Economy [02 "Unit record"].
	BuildCostEnergy float32 // integer parsed, single-float store, default 0 [02 R-KEYS-01 §5]
	BuildCostMetal  float32 // integer parsed, single-float store, default 0 [02 R-KEYS-01 §5]
	EnergyMake      float64 // energymake floating default 0 [02 "Unit record"]
	EnergyUse       float64 // energyuse floating default 0 [02 "Unit record"]
	MetalMake       float64 // metalmake floating default 0 [02 "Unit record"]
	ExtractsMetal   float64 // extractsmetal floating default 0 [02 "Unit record"]
	WindGenerator   float64 // windgenerator floating default 0 [02 "Unit record"]
	TidalGenerator  float64 // tidalgenerator floating default 0 [02 "Unit record"]
	EnergyStorage   float64 // energystorage floating default 0 [02 "Unit record"]
	MetalStorage    float64 // metalstorage floating default 0 [02 "Unit record"]
	MakesMetal      int32   // makesmetal integer default 0, wrapped to an unsigned 8-bit store [02 R-KEYS-01 §5]
	BuildTime       int32   // buildtime integer default 0 [02 "Unit record"]
	WorkerTime      int32   // workertime integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	HealTime        int32   // healtime integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	CloakCost       int32   // cloakcost integer stored as floating default 0 [02 "Unit record"]
	CloakCostMoving int32   // cloakcostmoving integer stored as floating default cloakcost just read [02 "Unit record"]

	// Movement and geometry [02 "Unit record"].
	MaxVelocity         int32 // maxvelocity fixed default 0 [02 "Unit record"]
	BrakeRate           int32 // brakerate fixed default 0 [02 "Unit record"]
	Acceleration        int32 // acceleration fixed default 0 [02 "Unit record"]
	BankScale           int32 // bankscale fixed default 65536 (1.0) [02 "Unit record"]
	PitchScale          int32 // pitchscale fixed default 0 [02 "Unit record"]
	DamageModifier      int32 // damagemodifier fixed default 65536 (1.0) [02 "Unit record"]
	MoveRate1           int32 // moverate1 fixed default twice maxvelocity just read [02 "Unit record"]
	MoveRate2           int32 // moverate2 fixed default twice maxvelocity just read [02 "Unit record"]
	TurnRate            int32 // turnrate integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	Waterline           int32 // waterline integer default 0, wrapped to an unsigned 8-bit store [02 R-KEYS-01 §5]
	MinWaterDepth       int32 // scratch-profile signed-16 minimum depth; template −10000 [02 §5 "Movement class record"][04 §6.1 R-DOC04-A]
	MaxWaterDepth       int32 // scratch-profile signed-16 maximum depth; template 10000 [02 §5 "Movement class record"][04 §6.1 R-DOC04-A]
	MaxSlope            int32 // scratch-profile byte slope after the ordered clamps [02 §5 "Movement class record"]
	BadSlope            int32 // scratch-profile byte soft land-slope threshold [02 §5 "Movement class record"]
	MaxWaterSlope       int32 // scratch-profile byte water slope copied with MaxSlope [02 §5 "Movement class record"]
	BadWaterSlope       int32 // scratch-profile byte soft water-slope threshold [02 §5 "Movement class record"]
	CruiseAlt           int32 // cruisealt integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	TransportSize       int32 // transportsize integer default 0, wrapped to an unsigned 8-bit store [02 R-KEYS-01 §5]
	TransportCapacity   int32 // transportcapacity integer default 0, wrapped to an unsigned 8-bit store [02 R-KEYS-01 §5]
	BuildAngle          int32 // buildangle integer default 0, wrapped to an unsigned 16-bit store [02 R-P28-ANG-01R §1]
	BuildDistance       int32 // builddistance integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	SortBias            int32 // sortbias integer default 0, wrapped to a 16-bit store [02 R-KEYS-01 §5]
	ManeuverLeashLength int32 // maneuverleashlength integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	AttackRunLength     int32 // attackrunlength integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	KamikazeDistance    int32 // kamikazedistance integer default 0, wrapped to an unsigned 16-bit store [02 R-KEYS-01 §5]
	FootprintX          int32 // footprintx integer default 0 — occupancy size in cells [fmt fbi]
	FootprintZ          int32 // footprintz integer default 0 [fmt fbi]

	// Combat and sensors [02 "Unit record"].
	MaxDamage        int32 // maxdamage integer default 0 [02 "Unit record"]
	SightDistance    int32 // sightdistance integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	RadarDistance    int32 // radardistance integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	SonarDistance    int32 // sonardistance integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	RadarDistanceJam int32 // radardistancejam integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	SonarDistanceJam int32 // sonardistancejam integer default 0, wrapped to a signed 16-bit store [02 R-KEYS-01 §5]
	MinCloakDistance int32 // mincloakdistance integer default 0, wrapped to a signed 16-bit store; a cloak-capable definition that compiles it to 0 gets the derived 80 [02 "Unit record"]

	// ModelTop is the model's top extent in whole world units, derived from
	// objects3d/<ObjectName>.3do rather than the FBI. The visibility builder
	// uses this extent as the observer's height addend [03 §3.2]. Zero when the
	// model is missing or entirely below its origin.
	//
	// It is deliberately absent from the canonical string below: that string
	// is the FBI record's identity, and this value comes from a different
	// asset with its own provenance.
	ModelTop int32

	// ModelTopFixed is the SAME model-top walk kept in full 16.16 world units:
	// the dword the definition loader writes as the unit's upper Y bound after
	// the model load, floored at zero [06 R-DMG-01 §7]. ModelTop above is that
	// dword's whole-unit high word, which is what the LOS eye-height writer
	// reads [03 §3.2]; the projectile contact test needs the whole dword,
	// because its vertical band is `unit.Y + modelTop` compared against a full
	// 16.16 projectile height [06 §8.1]. Zero when the model is missing,
	// unparsable, or entirely below its origin.
	//
	// Like ModelTop it comes from a different asset than the FBI record, so it
	// is deliberately absent from the canonical string below and therefore
	// changes neither the per-definition hash nor the catalog hash.
	ModelTopFixed int32

	// BuildPageCount is the definition's build-menu page-count byte
	// [02 R-CAT-01 §5 step 5]. With `<n>` the unit name minus its final
	// dotted suffix, the compiler probes
	// `guis/<n>1.GUI`, `guis/<n>2.GUI`, … until the first missing one; the byte
	// is the index of that first missing page when at least one numbered page
	// existed (so page 0 — the orders state — is counted whether or not
	// `guis/<n>0.GUI` exists), else 1 when page 0 exists, else 0. Valid pages
	// are bounded by both that byte and the selected-page field's three bits.
	// Discovery itself continues past page 7 and stores the count's low byte.
	//
	// Two authored sources establish page existence. Physical `<n>N.GUI` files
	// establish the initial count [02 R-CAT-01 §5 step 5]. A later download
	// MENU can raise it; when that physical file is absent, the HUD opens the
	// side's `ARMDL`/`CORDL` template and patches the authored BUTTON slots
	// [02 R-CAT-01 §8][07 R-HUD-03 §6]. Dividing the flat `CANBUILD` list by
	// six is not a third source: it invents pages neither a GUI nor a download
	// record authors.
	//
	// Like ModelTop this comes from a different asset than the FBI record and
	// is deliberately absent from the canonical identity string below.
	//
	// Download-menu compilation subsequently raises this byte to the largest
	// authored MENU byte naming the definition, never lowering it
	// [02 R-CAT-01 §8 step 2]. MENU is one greater than the visible page
	// number [fmt tdf][07 R-HUD-03 §6].
	BuildPageCount int32

	// HasPageZeroGUI is bit 31 of the first flags word: `guis/<n>0.GUI` exists
	// with a non-zero size [02 R-CAT-01 §5 step 5]. It lets page 0 compose a
	// page window instead of the side's `%sGEN.GUI` [07 R-HUD-03 §6]. No entry
	// of the reference install's `guis/` sets it, so stock content never
	// reaches that branch.
	HasPageZeroGUI bool

	// Flags and postures — integer accessor default 0 booleans except standing orders default 2 [02 "Unit record"].
	StandingMoveOrder  int32 // standingmoveorder default 2 [02 "Unit record"]
	StandingFireOrder  int32 // standingfireorder default 2 [02 "Unit record"]
	InitCloaked        bool  // init_cloaked [02 "Unit record"]
	Downloadable       bool  // downloadable [02 "Unit record"] C10
	Builder            bool  // builder [02 "Unit record"]
	Stealth            bool  // stealth [02 "Unit record"]
	BMCode             uint8 // bmcode [02 "Unit record"]
	ZBuffer            bool  // zbuffer [02 "Unit record"]
	IsAirBase          bool  // isairbase [02 "Unit record"]
	IsTargetingUpgrade bool  // istargetingupgrade [02 "Unit record"]
	Teleporter         bool  // teleporter [02 "Unit record"]
	HideDamage         bool  // hidedamage [02 "Unit record"]
	ShootMe            bool  // shootme [02 "Unit record"]
	ArmoredState       bool  // armoredstate [02 "Unit record"]
	ActivateWhenBuilt  bool  // activatewhenbuilt [02 "Unit record"]
	CanFly             bool  // canfly [02 "Unit record"]
	CanHover           bool  // canhover [02 "Unit record"]
	Upright            bool  // upright [02 "Unit record"]
	Floater            bool  // floater [02 "Unit record"]
	Amphibious         bool  // amphibious [02 "Unit record"]
	IsFeature          bool  // isfeature [02 "Unit record"]
	NoShadow           bool  // noshadow [02 "Unit record"]
	ImmuneToParalyzer  bool  // immunetoparalyzer [02 "Unit record"]
	HoverAttack        bool  // hoverattack [02 "Unit record"]
	AntiWeapons        bool  // antiweapons [02 "Unit record"]
	Digger             bool  // digger [02 "Unit record"]
	OnOffable          bool  // onoffable [02 "Unit record"]
	MobileStandOrders  bool  // mobilestandorders [02 "Unit record"]
	FireStandOrders    bool  // firestandorders [02 "Unit record"]
	CanStop            bool  // canstop [02 "Unit record"]
	CanAttack          bool  // canattack [02 "Unit record"]
	CanGuard           bool  // canguard [02 "Unit record"]
	CanPatrol          bool  // canpatrol [02 "Unit record"]
	CanMove            bool  // canmove [02 "Unit record"]
	CanLoad            bool  // canload [02 "Unit record"]
	CanReclamate       bool  // canreclamate [02 "Unit record"]
	CanResurrect       bool  // canresurrect [02 "Unit record"]
	CanCapture         bool  // cancapture [02 "Unit record"]
	CanDGun            bool  // candgun [02 "Unit record"]
	Kamikaze           bool  // kamikaze [02 "Unit record"]
	NoRestrict         bool  // norestrict [02 "Unit record"] — bit 15
	ShowPlayerName     bool  // showplayername [02 "Unit record"]
	Commander          bool  // commander [02 "Unit record"]
	CantBeTransported  bool  // cantbetransported [02 "Unit record"]
	Wacky              bool  // wacky [02 "Unit record"] — parsed into bit 16 of same packed flag word as norestrict, no reader but preserved [02 "Unit record"]

	// Limit is the per-definition unit limit. It is not an FBI key: the
	// definition parser writes -1 (unlimited) into this field of every
	// definition it parses, and the only other writer is the multiplayer
	// lobby's restriction apply step, which a skirmish or campaign battle never
	// runs [05 R-SHARE-01 §9]. LimitEnabled records that the field was written,
	// which is what separates the parser's -1 from a hand-built fixture's Go
	// zero value; a written 0 means the definition may not be created at all.
	// UnitLimit is the older fixture-only spelling and stays source-compatible.
	// All three are deliberately excluded from identity.
	UnitLimit    int32
	LimitEnabled bool
	Limit        int32

	// Self-destruct countdown raw accessor — can distinguish authored vs absent [02 "Unit record"].
	SelfDestructCountdown        string // raw value
	SelfDestructCountdownPresent bool   // whether authored

	// Weapon link resolution (resolved after compile per C1 [02 §5]).
	// A name that matches no weapon record — including an empty name, which
	// can never match a record's blanked-out catalog name [02 §5
	// R-CONTENT-02] — resolves to the record-0 inactive sentinel, stock
	// [noweapon], ID 0 [06 R-DMG-01 §5]. The link is nil only when the
	// family carries no record 0 at all. The sentinel is inactive by its
	// zero slot number: consumers test content.IsWeaponInactive, never a nil
	// check, also when a name resolves to record 0 directly.
	Weapon1Def        *WeaponDef // resolved weapon1
	Weapon2Def        *WeaponDef // resolved weapon2
	Weapon3Def        *WeaponDef // resolved weapon3
	ExplodeAsDef      *WeaponDef // resolved explodeas
	SelfDestructAsDef *WeaponDef // resolved selfdestructas
	// Transported overrides use a separate miss policy: an empty or unresolved
	// authored name leaves a nil override so the consumer falls back to the
	// ordinary death weapon (research/extensions/community-patch-engine.md,
	// CP-DMG-3).
	TransportedExplodeAsDef      *WeaponDef
	TransportedSelfDestructAsDef *WeaponDef

	// Script is the required compiled COB program resolved at catalog link time
	// from scripts/<unitname>.cob. Missing, unreadable, malformed, nil, or empty
	// programs remain nil with catalog warnings; unit creation refuses a
	// definition with no program [04 R-COB-04 §8], DESIGN_CONTENT_VFS §3.4 C9. Deliberately
	// absent from writeUnitCanonical: the hash is the FBI record's identity, and
	// this value comes from a different asset with its own provenance.
	Script           *cob.Program
	ScriptProvenance vfs.Provenance

	// Unknown retains inert parsed keys so a later phase can consume without re-parsing [02 §5] C14.
	// Keys are OriginalKey preserved case; e.g., wacky, noautofire, ovradjust, steeringmode, TEDClass etc have no behavior.
	Unknown map[string]string
}

// deriveMobilityDomain applies the class split used by placement. BMcode
// selects fixed/building versus mobile placement; among mobile definitions,
// canfly is the established aircraft discriminator. All other profile-backed
// mobile definitions share the ground/profile admission domain here; an
// absent class remains Unknown so it cannot silently acquire ground rules
// [04 §6.4][04 §9].
func deriveMobilityDomain(bmcode, canFly bool, movementClass string) MobilityDomain {
	if !bmcode {
		return MobilityFixed
	}
	if canFly {
		return MobilityAircraft
	}
	if movementClass != "" {
		return MobilityGround
	}
	return MobilityUnknown
}

// DefinitionMask returns the prelinked single-bit identity mask for this
// unit definition. It is a value copy and therefore safe to intersect with a
// weapon's linked category mask [R-P0-03; 06 §3.1].
func (u *UnitDef) DefinitionMask() CategoryMask {
	if u == nil {
		return CategoryMask{}
	}
	return u.UnitMask
}

// BoundingExtents returns the definition's bounding record as six signed
// 16.16 world-unit extents relative to a unit's own position, in the order
// `min = (x1, y1, z1)`, `max = (x2, y2, z2)`. This is the record the
// nano-segment submission routine expands into the six-word box for a unit
// target: `x1 = target.x + extent[0]`, `x2 = target.x + extent[3]`, and so on
// for Y and Z [05 R-WORK-01 §8].
//
// Only the maximum Y comes from model geometry [02 R-CAT-01 §7]. The X and Z
// bounds are footprint-derived, `±(footprint << 20) / 2`, where the shift is
// the sixteen world units per cell folded into the 16.16 representation; the
// minimum Y word is the zero store the definition loader makes immediately
// before the model-top walk (there is no min-Y walk anywhere in retail), and
// the maximum Y word is that walk's result, which ModelTopFixed already holds
// floored at zero.
//
// Two consequences worth stating, because both look like open questions in
// [05 R-WORK-01 §8] and neither is one here. First, that section records that
// `ReclaimUnit`, `Capture`, `SelfRepair`, `BuildingBuild` and the ground
// `RepairUnit` variants write `y1 = target.y` with the first Y extent omitted
// while `MobileBuild` and `HelpBuild` add it: the omitted extent is zero for
// every definition, so the two forms coincide and the divergence is
// unobservable. That also settles, for this build, the section's Unknown about
// which form the four VTOL work executors use.
//
// Second, these are world-space extents, so the model/world Z mirror of
// [03 R-RAST-01 §2] does not apply — the sign defect WU-19-138 found in the
// slot-distance word cannot recur here. X and Z are independently computed
// footprint bounds, and Y is the height walk, which runs after the model-mirroring
// pass and on the one coordinate that pass never negates [02 "Mirroring"].
//
// A nil definition, or one with a zero footprint, yields a degenerate box at
// the unit's position; no fallback size is invented [I9].
func (u *UnitDef) BoundingExtents() (min, max [3]int32) {
	if u == nil {
		return min, max
	}
	// Each signed bound wraps its shift before division. Moving the division
	// into the shift changes oversized authored footprints [02 R-CAT-01 §7].
	minX, maxX := (-u.FootprintX<<20)/2, (u.FootprintX<<20)/2
	minZ, maxZ := (-u.FootprintZ<<20)/2, (u.FootprintZ<<20)/2
	top := u.ModelTopFixed
	if top < 0 {
		top = 0 // the walk is floored at zero [02 R-CAT-01 §7]
	}
	return [3]int32{minX, 0, minZ}, [3]int32{maxX, top, maxZ}
}

// UnknownKeysSorted returns inert keys sorted for hash stability (I1).
func (u *UnitDef) UnknownKeysSorted() []string {
	return sortedFoldedKeys(u.Unknown, asciiFoldContent)
}

// knownUnitKeys is the set of lower-cased keys that have a typed reader [02 "Unit record"].
// Anything not in this set is retained in Unknown (C14). Keys are foldName lowercased.
var knownUnitKeys = map[string]struct{}{
	"unitname": {}, "name": {}, "description": {}, "side": {}, "objectname": {}, "category": {}, "soundcategory": {}, "corpse": {}, "movementclass": {}, "weapon1": {}, "weapon2": {}, "weapon3": {}, "explodeas": {}, "selfdestructas": {}, "yardmap": {}, "defaultmissiontype": {}, "wpri_badtargetcategory": {}, "wsec_badtargetcategory": {}, "wspe_badtargetcategory": {}, "nochasecategory": {}, "ai_weight": {},
	"buildcostenergy": {}, "buildcostmetal": {}, "energymake": {}, "energyuse": {}, "metalmake": {}, "extractsmetal": {}, "windgenerator": {}, "tidalgenerator": {}, "energystorage": {}, "metalstorage": {}, "makesmetal": {}, "buildtime": {}, "workertime": {}, "healtime": {}, "cloakcost": {}, "cloakcostmoving": {},
	"maxvelocity": {}, "brakerate": {}, "acceleration": {}, "bankscale": {}, "pitchscale": {}, "damagemodifier": {}, "moverate1": {}, "moverate2": {}, "turnrate": {}, "waterline": {}, "minwaterdepth": {}, "maxwaterdepth": {}, "maxslope": {}, "badslope": {}, "maxwaterslope": {}, "badwaterslope": {}, "cruisealt": {}, "transportsize": {}, "transportcapacity": {}, "buildangle": {}, "builddistance": {}, "sortbias": {}, "maneuverleashlength": {}, "attackrunlength": {}, "kamikazedistance": {}, "footprintx": {}, "footprintz": {},
	"maxdamage": {}, "sightdistance": {}, "radardistance": {}, "sonardistance": {}, "radardistancejam": {}, "sonardistancejam": {}, "mincloakdistance": {},
	"standingmoveorder": {}, "standingfireorder": {}, "init_cloaked": {}, "downloadable": {}, "builder": {}, "stealth": {}, "bmcode": {}, "zbuffer": {}, "isairbase": {}, "istargetingupgrade": {}, "teleporter": {}, "hidedamage": {}, "shootme": {}, "armoredstate": {}, "activatewhenbuilt": {}, "canfly": {}, "canhover": {}, "upright": {}, "floater": {}, "amphibious": {}, "isfeature": {}, "noshadow": {}, "immunetoparalyzer": {}, "hoverattack": {}, "antiweapons": {}, "digger": {}, "onoffable": {}, "mobilestandorders": {}, "firestandorders": {}, "canstop": {}, "canattack": {}, "canguard": {}, "canpatrol": {}, "canmove": {}, "canload": {}, "canreclamate": {}, "canresurrect": {}, "cancapture": {}, "candgun": {}, "kamikaze": {}, "norestrict": {}, "showplayername": {}, "commander": {}, "cantbetransported": {}, "wacky": {},
	"selfdestructcountdown": {}, "version": {}, "copyright": {},
	// Non-retail keys with typed readers; they no longer reach Unknown.
	"rotations": {}, "veterancythresholds": {}, "veterancyaccuracybuffrate": {},
	"transportedexplodeas": {}, "transportedselfdestructas": {},
	"previewpieces": {}, "previewpiecess": {}, "previewpiecese": {}, "previewpiecesn": {}, "previewpiecesw": {},
	"previewfaceopponent": {}, "previewobject3d": {},
}

func authoredUnitExtension(section *formats.Section, key string, bit uint16, bits *uint16) (string, bool) {
	raw, ok := section.RawValue(key)
	if ok {
		*bits |= bit
	}
	return raw, ok
}

func authoredUnitLuaExtension(tbl *luadata.Table, key string, bit uint16, bits *uint16) (string, bool) {
	raw, ok := luaRawString(tbl, key)
	if ok {
		*bits |= bit
	}
	return raw, ok
}

func unitLuaEvalOptions() luadata.EvalOptions {
	g := luadata.NewTable()
	g.SetString("unit", luadata.GoFunc(func(args []luadata.Value) ([]luadata.Value, error) {
		if len(args) != 1 {
			return nil, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("unit() expects 1 table argument, got %d", len(args))}
		}
		if args[0].Kind() != luadata.KindTable {
			return nil, &luadata.Error{Kind: luadata.ErrType, Msg: fmt.Sprintf("unit() expects table argument, got %s", args[0].Kind())}
		}
		return []luadata.Value{args[0]}, nil
	}))
	return luadata.EvalOptions{
		Limits:  luadata.DefaultLimits(),
		Globals: g,
	}
}

func extractLuaCanBuild(fs vfs.FSOps, tbl *luadata.Table, logicalPath string) ([]string, bool, error) {
	e, ok := lookupLuaField(tbl, "canbuild")
	if !ok || e.Value.IsNil() {
		return nil, false, nil
	}
	switch e.Value.Kind() {
	case luadata.KindTable:
		cbTbl, _ := e.Value.AsTable()
		var buttons []string
		for _, item := range cbTbl.IPairs() {
			btn, isStr := item.Value.AsString()
			if !isStr {
				return nil, false, luaTableContext(fs, cbTbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        item.Line,
					Column:      item.Column,
					Msg:         fmt.Sprintf("canbuild entry #%s must be a string, got %s", item.Key.String(), item.Value.Kind()),
				}, logicalPath)
			}
			if trimTDFSemantic(btn) == "" {
				continue
			}
			buttons = append(buttons, btn)
		}
		return buttons, true, nil
	case luadata.KindString, luadata.KindInt, luadata.KindFloat, luadata.KindBool:
		// Scalar canbuild (e.g., converted from legacy .fbi unknown keys) stays
		// inert metadata in UnitDef.Unknown rather than inline build buttons.
		return nil, false, nil
	default:
		return nil, false, luaTableContext(fs, tbl, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Line:        e.Line,
			Column:      e.Column,
			Msg:         fmt.Sprintf("field %q must be a table, got %s", "canbuild", e.Value.Kind()),
		}, logicalPath)
	}
}

func compileFacingMask(raw string) FacingMask {
	mask := FacingSouth
	for _, r := range raw {
		switch r {
		case 'e', 'E':
			mask |= FacingEast
		case 'n', 'N':
			mask |= FacingNorth
		case 'w', 'W':
			mask |= FacingWest
		}
	}
	return mask
}

func parseUnsignedThreshold(token string) (uint32, bool) {
	if token == "" {
		return 0, false
	}
	negative := token[0] == '-'
	if negative || token[0] == '+' {
		token = token[1:]
	}
	if token == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(token, 10, 32)
	if err != nil {
		return 0, false
	}
	if negative {
		return uint32(0) - uint32(n), true
	}
	return uint32(n), true
}

func int64ToUint32Threshold(i int64) (uint32, bool) {
	if i < -int64(math.MaxUint32) || i > math.MaxUint32 {
		return 0, false
	}
	if i < 0 {
		return uint32(0) - uint32(-i), true
	}
	return uint32(i), true
}

func parseLuaVeterancyItem(v luadata.Value) (uint32, bool) {
	switch v.Kind() {
	case luadata.KindString:
		s, _ := v.AsString()
		return parseUnsignedThreshold(strings.TrimSpace(s))
	case luadata.KindInt:
		i, _ := v.AsInt64()
		return int64ToUint32Threshold(i)
	case luadata.KindFloat:
		f, _ := v.AsFloat64()
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return 0, false
		}
		if f < -float64(math.MaxUint32) || f > float64(math.MaxUint32) {
			return 0, false
		}
		return int64ToUint32Threshold(numeric.TruncateFloat64ToInt64(f))
	default:
		return 0, false
	}
}

func compileVeterancyThresholds(raw string) []uint32 {
	values := make([]uint32, 0, len(defaultVeterancyThresholds))
	for _, token := range strings.Fields(raw) {
		if value, ok := parseUnsignedThreshold(token); ok {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return append([]uint32(nil), defaultVeterancyThresholds[:]...)
	}
	return values
}

// compileUnitSection compiles a single UNITINFO section into a UnitDef.
// It uses typed accessors only from formats/tdf_typed.go [02 §4].
// Language-prefixed name trial <Language>name then name is applied for name/description [02 §3] C7.
// Translate.tdf identity fallback (byte-exact when missing) is handled by loadTranslateTable [02 §3] C7.
func compileUnitSection(section *formats.Section, logicalPath string, language string, prov Provenance) *UnitDef {
	var extensionKeys uint16
	unitName, _ := section.StringValue("unitname", "")
	// C7 language-prefixed trial: <Language>name then name [02 §3]. Missing Translate.tdf yields identity (handled by caller).
	displayName, _ := section.LanguageString(language, "name", "")
	description, _ := section.LanguageString(language, "description", "")
	side, _ := section.StringValue("side", "")
	objectName, objectAuthored := section.StringValue("objectname", "")
	if !objectAuthored {
		objectName = unitName
	}
	category, _ := section.StringValue("category", "")
	soundCategory, _ := section.StringValue("soundcategory", "")
	corpse, _ := section.StringValue("corpse", "")
	movementClass, _ := section.StringValue("movementclass", "")
	weapon1, _ := section.StringValue("weapon1", "")
	weapon2, _ := section.StringValue("weapon2", "")
	weapon3, _ := section.StringValue("weapon3", "")
	explodeAs, _ := section.StringValue("explodeas", "")
	selfDestructAs, _ := section.StringValue("selfdestructas", "")
	yardMap, _ := section.StringValue("yardmap", "")
	defaultMissionType, _ := section.StringValue("defaultmissiontype", "")
	wpri, _ := section.StringValue("wpri_badtargetcategory", "none")
	wsec, _ := section.StringValue("wsec_badtargetcategory", "none")
	wspe, _ := section.StringValue("wspe_badtargetcategory", "none")
	noChase, _ := section.StringValue("nochasecategory", "none")
	aiWeight, _ := section.StringValue("ai_weight", "")
	rotationsRaw, _ := authoredUnitExtension(section, "rotations", unitExtRotations, &extensionKeys)
	thresholdsRaw, thresholdsAuthored := authoredUnitExtension(section, "veterancythresholds", unitExtVeterancyThresholds, &extensionKeys)
	if !thresholdsAuthored {
		thresholdsRaw = "5 10 15 20 25"
	}
	veterancyThresholds := compileVeterancyThresholds(thresholdsRaw)
	_, _ = authoredUnitExtension(section, "veterancyaccuracybuffrate", unitExtVeterancyAccuracyBuffRate, &extensionKeys)
	veterancyAccuracyBuffRate := section.IntValue("veterancyaccuracybuffrate", 12)
	if veterancyAccuracyBuffRate <= 0 {
		veterancyAccuracyBuffRate = 0
	}
	transportedExplodeAs, _ := authoredUnitExtension(section, "transportedexplodeas", unitExtTransportedExplodeAs, &extensionKeys)
	transportedSelfDestructAs, _ := authoredUnitExtension(section, "transportedselfdestructas", unitExtTransportedSelfDestructAs, &extensionKeys)
	previewPieces, _ := authoredUnitExtension(section, "previewpieces", unitExtPreviewPieces, &extensionKeys)
	previewPiecesS, _ := authoredUnitExtension(section, "previewpiecess", unitExtPreviewPiecesS, &extensionKeys)
	previewPiecesE, _ := authoredUnitExtension(section, "previewpiecese", unitExtPreviewPiecesE, &extensionKeys)
	previewPiecesN, _ := authoredUnitExtension(section, "previewpiecesn", unitExtPreviewPiecesN, &extensionKeys)
	previewPiecesW, _ := authoredUnitExtension(section, "previewpiecesw", unitExtPreviewPiecesW, &extensionKeys)
	_, _ = authoredUnitExtension(section, "previewfaceopponent", unitExtPreviewFaceOpponent, &extensionKeys)
	previewFaceOpponent := section.IntValue("previewfaceopponent", 0) != 0
	previewObject3D, _ := authoredUnitExtension(section, "previewobject3d", unitExtPreviewObject3D, &extensionKeys)
	// FBI string fields are fixed-size NUL-terminated buffers [02 "Unit record"].
	unitName = boundedString(unitName, 31)
	displayName = boundedString(displayName, 31)
	description = boundedString(description, 63)
	side = boundedString(side, 29)
	objectName = boundedString(objectName, 31)
	category = boundedString(category, 99)
	soundCategory = boundedString(soundCategory, 99)
	corpse = boundedString(corpse, 99)
	movementClass = boundedString(movementClass, 99)
	weapon1 = boundedString(weapon1, 127)
	weapon2 = boundedString(weapon2, 127)
	weapon3 = boundedString(weapon3, 127)
	explodeAs = boundedString(explodeAs, 127)
	selfDestructAs = boundedString(selfDestructAs, 127)
	yardMap = boundedString(yardMap, 1023)
	defaultMissionType = boundedString(defaultMissionType, 99)
	wpri = boundedString(wpri, 99)
	wsec = boundedString(wsec, 99)
	wspe = boundedString(wspe, 99)
	noChase = boundedString(noChase, 99)
	aiWeight = boundedString(aiWeight, 63)

	// Economy — integer/floating accessors [02 "Unit record"].
	buildCostEnergy := float32(section.IntValue("buildcostenergy", 0))
	buildCostMetal := float32(section.IntValue("buildcostmetal", 0))
	energyMake := section.FloatValue("energymake", 0)
	energyUse := section.FloatValue("energyuse", 0)
	metalMake := section.FloatValue("metalmake", 0)
	extractsMetal := section.FloatValue("extractsmetal", 0)
	windGenerator := section.FloatValue("windgenerator", 0)
	tidalGenerator := section.FloatValue("tidalgenerator", 0)
	energyStorage := section.FloatValue("energystorage", 0)
	metalStorage := section.FloatValue("metalstorage", 0)
	// The record's integer fields are not uniformly 32 bits, and a narrow store
	// is wrapped here once so the compiled definition already holds the value
	// retail's readers see — the same rule the weapon compiler follows. The
	// widening back to int32 is the extension that key's own readers apply, and
	// each is named below; widths and extensions are tabulated per key in
	// [02 R-KEYS-01 §5]. No stock definition authors a value outside its
	// field's range, so this is what third-party content sees, not a change to
	// the shipped catalog.
	makesMetal := int32(uint8(section.IntValue("makesmetal", 0))) // 8-bit store, read zero-extended [05 R-PROD-01 §1]
	buildTime := section.IntValue("buildtime", 0)                 // 32-bit store [02 R-KEYS-01 §5]
	// workertime is a 16-bit store its readers zero-extend before the
	// build-rate divide [05 "Construction arithmetic"].
	workerTime := int32(uint16(section.IntValue("workertime", 0)))
	// healtime is a 16-bit store its one reader zero-extends explicitly before
	// scaling it and dividing by the tick rate; the same reader first tests the
	// bare word for zero [02 R-KEYS-01 §5].
	healTime := int32(uint16(section.IntValue("healtime", 0)))
	cloakCost := section.IntValue("cloakcost", 0)
	// cloakcostmoving default is the value just read for cloakcost [02 "Unit record"].
	cloakCostMoving := section.IntValue("cloakcostmoving", cloakCost)

	// Movement and geometry — fixed accessor with chained defaults [02 "Unit record"].
	maxVelocity := section.FixedValue("maxvelocity", 0)
	brakeRate := section.FixedValue("brakerate", 0)
	acceleration := section.FixedValue("acceleration", 0)
	bankScale := section.FixedValue("bankscale", 65536)           // 1.0 [02 "Unit record"]
	pitchScale := section.FixedValue("pitchscale", 0)             // [02 "Unit record"]
	damageModifier := section.FixedValue("damagemodifier", 65536) // 1.0 [02 "Unit record"]
	moveRate1 := section.FixedValue("moverate1", maxVelocity*2)   // twice maxvelocity just read [02 "Unit record"]
	moveRate2 := section.FixedValue("moverate2", maxVelocity*2)   // [02 "Unit record"]
	// turnrate is a 16-bit store its reader zero-extends before the turn
	// arithmetic [04 R-MOV-01 §2].
	turnRate := int32(uint16(section.IntValue("turnrate", 0)))
	// waterline is an 8-bit store; every reader zero-extends it or masks the
	// result of byte arithmetic on it back to a byte [04 R-MOV-01 §9].
	waterline := int32(uint8(section.IntValue("waterline", 0)))
	// Unit discovery precedes movement-class linking, so compile the per-unit
	// scratch record now; linking replaces it when the authored class resolves,
	// while an absent or unresolved name retains it. Reuse the CLASS reader so
	// the startup template, eight-key parse order, field-width narrowing, and
	// three unconditional clamps cannot drift between pool and scratch records
	// [02 §5 "Movement class record"][04 §6.1 R-DOC04-A][fmt fbi].
	scratchMovement := compileMovementSection(section, unitName, prov)
	minWaterDepth := scratchMovement.MinWaterDepth
	maxWaterDepth := scratchMovement.MaxWaterDepth
	maxSlope := scratchMovement.MaxSlope
	badSlope := scratchMovement.BadSlope
	maxWaterSlope := scratchMovement.MaxWaterSlope
	badWaterSlope := scratchMovement.BadWaterSlope
	// cruisealt is a 16-bit store, and it is the one in this group whose
	// readers SIGN-extend it — every flight-height reader does [04 R-AIR-01 §1].
	cruiseAlt := int32(int16(section.IntValue("cruisealt", 0)))
	// transportsize and transportcapacity are 8-bit stores; the capacity's
	// reader zero-extends it before the signed load-count compare [04 §10.2].
	transportSize := int32(uint8(section.IntValue("transportsize", 0)))
	transportCapacity := int32(uint8(section.IntValue("transportcapacity", 0)))
	// buildangle is a 16-bit store used as an UNSIGNED bound: its readers hand
	// the 16-bit word straight to the simulation-RNG sampler and halve it with
	// a logical shift [02 R-P28-ANG-01R §1].
	buildAngle := int32(uint16(section.IntValue("buildangle", 0)))
	// builddistance is a 16-bit store its reach test zero-extends
	// [05 "Construction arithmetic"].
	buildDistance := int32(uint16(section.IntValue("builddistance", 0)))
	// sortbias is a 16-bit store with no reader in the export beyond the
	// record copy, so only the store width is observable; the extension is
	// taken as unsigned with the rest of this group [02 R-KEYS-01 §5].
	sortBias := int32(uint16(section.IntValue("sortbias", 0)))
	// maneuverleashlength, attackrunlength and kamikazedistance are 16-bit
	// stores every reader zero-extends; the kamikaze one is additionally
	// compared unsigned against its floor [04 R-AIR-01 §9][04 R-SPEC-01 §1].
	maneuverLeashLength := int32(uint16(section.IntValue("maneuverleashlength", 0)))
	attackRunLength := int32(uint16(section.IntValue("attackrunlength", 0)))
	kamikazeDistance := int32(uint16(section.IntValue("kamikazedistance", 0)))
	footprintX := scratchMovement.FootprintX
	footprintZ := scratchMovement.FootprintZ

	// Combat and sensors [02 "Unit record"].
	maxDamage := section.IntValue("maxdamage", 0) // 32-bit store [02 R-KEYS-01 §5]
	// The three sensor ranges, both jammer ranges and the cloak radius are
	// six 16-bit stores, and every one of their readers SIGN-extends the word
	// before squaring or scaling it [03 R-VIS-01 §4][02 R-KEYS-01 §5].
	sightDistance := int32(int16(section.IntValue("sightdistance", 0)))
	radarDistance := int32(int16(section.IntValue("radardistance", 0)))
	sonarDistance := int32(int16(section.IntValue("sonardistance", 0)))
	radarDistanceJam := int32(int16(section.IntValue("radardistancejam", 0)))
	sonarDistanceJam := int32(int16(section.IntValue("sonardistancejam", 0)))
	minCloakDistance := int32(int16(section.IntValue("mincloakdistance", 0)))

	// Flags and postures — integer accessor default 0 booleans except standing orders default 2 [02 "Unit record"].
	standingMoveOrder := section.IntValue("standingmoveorder", 2)
	standingFireOrder := section.IntValue("standingfireorder", 2)
	initCloaked := storedFlag(section, "init_cloaked", false)
	downloadable := storedFlag(section, "downloadable", false)
	builder := storedFlag(section, "builder", false)
	stealth := storedFlag(section, "stealth", false)
	bmcode := uint8(section.IntValue("bmcode", 0))
	zbuffer := storedFlag(section, "zbuffer", false)
	isAirBase := storedFlag(section, "isairbase", false)
	isTargetingUpgrade := storedFlag(section, "istargetingupgrade", false)
	teleporter := storedFlag(section, "teleporter", false)
	hideDamage := storedFlag(section, "hidedamage", false)
	shootMe := storedFlag(section, "shootme", false)
	armoredState := storedFlag(section, "armoredstate", false)
	activateWhenBuilt := storedFlag(section, "activatewhenbuilt", false)
	canFly := storedFlag(section, "canfly", false)
	canHover := storedFlag(section, "canhover", false)
	upright := storedFlag(section, "upright", false)
	floater := storedFlag(section, "floater", false)
	amphibious := storedFlag(section, "amphibious", false)
	isFeature := storedFlag(section, "isfeature", false)
	noShadow := storedFlag(section, "noshadow", false)
	immuneToParalyzer := storedFlag(section, "immunetoparalyzer", false)
	hoverAttack := storedFlag(section, "hoverattack", false)
	antiWeapons := storedFlag(section, "antiweapons", false)
	digger := storedFlag(section, "digger", false)
	onOffable := storedFlag(section, "onoffable", false)
	mobileStandOrders := storedFlag(section, "mobilestandorders", false)
	fireStandOrders := storedFlag(section, "firestandorders", false)
	canStop := storedFlag(section, "canstop", false)
	canAttack := storedFlag(section, "canattack", false)
	canGuard := storedFlag(section, "canguard", false)
	canPatrol := storedFlag(section, "canpatrol", false)
	canMove := storedFlag(section, "canmove", false)
	canLoad := storedFlag(section, "canload", false)
	canReclamate := storedFlag(section, "canreclamate", false)
	canResurrect := storedFlag(section, "canresurrect", false)
	canCapture := storedFlag(section, "cancapture", false)
	canDGun := storedFlag(section, "candgun", false)
	kamikaze := storedFlag(section, "kamikaze", false)
	noRestrict := storedFlag(section, "norestrict", false)
	showPlayerName := storedFlag(section, "showplayername", false)
	commander := storedFlag(section, "commander", false)
	cantBeTransported := storedFlag(section, "cantbetransported", false)
	wacky := storedFlag(section, "wacky", false) // bit 16 same word as norestrict bit15 [02 "Unit record"]

	// Derived field, applied where retail applies it — in the tail of the
	// record compiler, after every key has been read, so the compiled
	// definition is what every consumer sees [02 "Unit record"] ("Two derived
	// fields the key table does not show"). The gate is the derived
	// cloak-capable bit, `cloakcost > 0` — strictly greater, so an authored
	// zero or negative clears it — and the substitution fires only when the
	// *stored* mincloakdistance is zero.
	//
	// One stock definition depends on it: a cloakable construction structure
	// authors `cloakcost` and omits `mincloakdistance`, so retail gives it a
	// proximity breach radius of 80 world units while an unsubstituted 0
	// leaves a `d² <= 0` test that never breaches [03 R-VIS-01 §4] pass 4.
	if cloakCost > 0 && minCloakDistance == 0 {
		minCloakDistance = 80
	}

	// Raw accessor for selfdestructcountdown so we can tell authored vs absent [02 "Unit record"].
	selfDestructCountdown, selfDestructCountdownPresent := section.RawValue("selfdestructcountdown")
	mobilityDomain := deriveMobilityDomain(bmcode != 0, canFly, movementClass)

	unknown := unitSourceUnknown(section, language)

	// The stored UnitName is the identity even when empty; retail does not
	// recover it from the discovered filename [02 R-CAT-01 §5][fmt fbi].
	canonical := CanonicalKey(unitName)

	u := &UnitDef{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: canonical,
			Provenance:   prov,
		},
		extensionKeys:             extensionKeys,
		UnitName:                  unitName,
		Name:                      displayName,
		Description:               description,
		Side:                      side,
		ObjectName:                objectName,
		Category:                  category,
		NanolatheInfector:         CategoryHasToken(category, NanolatheInfectorCategory),
		SoundCategory:             soundCategory,
		Corpse:                    corpse,
		MovementClass:             movementClass,
		MobilityDomain:            mobilityDomain,
		Weapon1:                   weapon1,
		Weapon2:                   weapon2,
		Weapon3:                   weapon3,
		ExplodeAs:                 explodeAs,
		SelfDestructAs:            selfDestructAs,
		YardMap:                   yardMap,
		DefaultMissionType:        defaultMissionType,
		BadTargetCategoryWPRI:     wpri,
		BadTargetCategoryWSEC:     wsec,
		BadTargetCategoryWSPE:     wspe,
		NoChaseCategory:           noChase,
		AIWeight:                  aiWeight,
		Rotations:                 compileFacingMask(rotationsRaw),
		VeterancyThresholds:       veterancyThresholds,
		VeterancyAccuracyBuffRate: veterancyAccuracyBuffRate,
		TransportedExplodeAs:      transportedExplodeAs,
		TransportedSelfDestructAs: transportedSelfDestructAs,
		PreviewPieces:             previewPieces,
		PreviewPiecesS:            previewPiecesS,
		PreviewPiecesE:            previewPiecesE,
		PreviewPiecesN:            previewPiecesN,
		PreviewPiecesW:            previewPiecesW,
		PreviewFaceOpponent:       previewFaceOpponent,
		PreviewObject3D:           previewObject3D,
		// The definition parser stores -1 (unlimited) into the per-definition
		// limit field of every definition it parses; in every single-player
		// session that stays the final value, and a 0 can only come from the
		// multiplayer restriction apply step [05 R-SHARE-01 §9]. Marking the
		// field written is what lets a reader tell that authored 0 from an
		// unwritten Go zero.
		LimitEnabled:                 true,
		Limit:                        -1,
		BuildCostEnergy:              buildCostEnergy,
		BuildCostMetal:               buildCostMetal,
		EnergyMake:                   energyMake,
		EnergyUse:                    energyUse,
		MetalMake:                    metalMake,
		ExtractsMetal:                extractsMetal,
		WindGenerator:                windGenerator,
		TidalGenerator:               tidalGenerator,
		EnergyStorage:                energyStorage,
		MetalStorage:                 metalStorage,
		MakesMetal:                   makesMetal,
		BuildTime:                    buildTime,
		WorkerTime:                   workerTime,
		HealTime:                     healTime,
		CloakCost:                    cloakCost,
		CloakCostMoving:              cloakCostMoving,
		MaxVelocity:                  maxVelocity,
		BrakeRate:                    brakeRate,
		Acceleration:                 acceleration,
		BankScale:                    bankScale,
		PitchScale:                   pitchScale,
		DamageModifier:               damageModifier,
		MoveRate1:                    moveRate1,
		MoveRate2:                    moveRate2,
		TurnRate:                     turnRate,
		Waterline:                    waterline,
		MinWaterDepth:                minWaterDepth,
		MaxWaterDepth:                maxWaterDepth,
		MaxSlope:                     maxSlope,
		BadSlope:                     badSlope,
		MaxWaterSlope:                maxWaterSlope,
		BadWaterSlope:                badWaterSlope,
		CruiseAlt:                    cruiseAlt,
		TransportSize:                transportSize,
		TransportCapacity:            transportCapacity,
		BuildAngle:                   buildAngle,
		BuildDistance:                buildDistance,
		SortBias:                     sortBias,
		ManeuverLeashLength:          maneuverLeashLength,
		AttackRunLength:              attackRunLength,
		KamikazeDistance:             kamikazeDistance,
		FootprintX:                   footprintX,
		FootprintZ:                   footprintZ,
		MaxDamage:                    maxDamage,
		SightDistance:                sightDistance,
		RadarDistance:                radarDistance,
		SonarDistance:                sonarDistance,
		RadarDistanceJam:             radarDistanceJam,
		SonarDistanceJam:             sonarDistanceJam,
		MinCloakDistance:             minCloakDistance,
		StandingMoveOrder:            standingMoveOrder,
		StandingFireOrder:            standingFireOrder,
		InitCloaked:                  initCloaked,
		Downloadable:                 downloadable,
		Builder:                      builder,
		Stealth:                      stealth,
		BMCode:                       bmcode,
		ZBuffer:                      zbuffer,
		IsAirBase:                    isAirBase,
		IsTargetingUpgrade:           isTargetingUpgrade,
		Teleporter:                   teleporter,
		HideDamage:                   hideDamage,
		ShootMe:                      shootMe,
		ArmoredState:                 armoredState,
		ActivateWhenBuilt:            activateWhenBuilt,
		CanFly:                       canFly,
		CanHover:                     canHover,
		Upright:                      upright,
		Floater:                      floater,
		Amphibious:                   amphibious,
		IsFeature:                    isFeature,
		NoShadow:                     noShadow,
		ImmuneToParalyzer:            immuneToParalyzer,
		HoverAttack:                  hoverAttack,
		AntiWeapons:                  antiWeapons,
		Digger:                       digger,
		OnOffable:                    onOffable,
		MobileStandOrders:            mobileStandOrders,
		FireStandOrders:              fireStandOrders,
		CanStop:                      canStop,
		CanAttack:                    canAttack,
		CanGuard:                     canGuard,
		CanPatrol:                    canPatrol,
		CanMove:                      canMove,
		CanLoad:                      canLoad,
		CanReclamate:                 canReclamate,
		CanResurrect:                 canResurrect,
		CanCapture:                   canCapture,
		CanDGun:                      canDGun,
		Kamikaze:                     kamikaze,
		NoRestrict:                   noRestrict,
		ShowPlayerName:               showPlayerName,
		Commander:                    commander,
		CantBeTransported:            cantBeTransported,
		Wacky:                        wacky,
		SelfDestructCountdown:        selfDestructCountdown,
		SelfDestructCountdownPresent: selfDestructCountdownPresent,
		Unknown:                      unknown,
	}

	// Hash over canonical bytes including defaults, independent of map iteration (I1) [02 §5] C12.
	u.Hash = HashDefinition(writeUnitCanonical(u))
	return u
}

// unitSourceUnknown retains untyped source fields for diagnostics [02 §5] C14.
func unitSourceUnknown(section *formats.Section, language string) map[string]string {
	// Unknown inert keys retained [02 §5] C14.
	unknown := make(map[string]string)
	for _, item := range section.Items {
		if item.Kind != formats.Assignment {
			continue
		}
		fold := asciiFoldContent(item.Key)
		if _, ok := knownUnitKeys[fold]; ok {
			continue
		}
		// Language-prefixed variants for current language are already consumed via LanguageString — not unknown.
		if language != "" {
			lfold := asciiFoldContent(language + "name")
			if fold == lfold {
				continue
			}
			lfold = asciiFoldContent(language + "description")
			if fold == lfold {
				continue
			}
		}
		unknown[item.OriginalKey] = item.Value
	}
	if len(unknown) == 0 {
		unknown = nil
	}

	return unknown
}

func unitLuaUnknown(tbl *luadata.Table, language string, excludeID, excludeCanBuild bool) map[string]string {
	var excludes []string
	if excludeID {
		excludes = append(excludes, "id")
	}
	if excludeCanBuild {
		excludes = append(excludes, "canbuild")
	}
	if language != "" {
		excludes = append(excludes, language+"name", language+"description")
	}
	return luaUnknown(tbl, knownUnitKeys, excludes...)
}

func compileUnitLua(fs vfs.FSOps, tbl *luadata.Table, logicalPath, language string, prov Provenance) (*UnitDef, []string, bool, error) {
	canBuild, hasCanBuild, err := extractLuaCanBuild(fs, tbl, logicalPath)
	if err != nil {
		return nil, nil, false, err
	}

	var extensionKeys uint16
	unitName, hasUnitName := luaString(tbl, "unitname", "")
	if !hasUnitName {
		unitName, _ = luaString(tbl, "id", "")
	}
	displayName, _ := luaLanguageString(tbl, language, "name", "")
	description, _ := luaLanguageString(tbl, language, "description", "")
	side, _ := luaString(tbl, "side", "")
	objectName, objectAuthored := luaString(tbl, "objectname", "")
	if !objectAuthored {
		objectName = unitName
	}
	category, _ := luaString(tbl, "category", "")
	soundCategory, _ := luaString(tbl, "soundcategory", "")
	corpse, _ := luaString(tbl, "corpse", "")
	movementClass, _ := luaString(tbl, "movementclass", "")
	weapon1, _ := luaString(tbl, "weapon1", "")
	weapon2, _ := luaString(tbl, "weapon2", "")
	weapon3, _ := luaString(tbl, "weapon3", "")
	explodeAs, _ := luaString(tbl, "explodeas", "")
	selfDestructAs, _ := luaString(tbl, "selfdestructas", "")
	yardMap, _ := luaString(tbl, "yardmap", "")
	defaultMissionType, _ := luaString(tbl, "defaultmissiontype", "")
	wpri, _ := luaString(tbl, "wpri_badtargetcategory", "none")
	wsec, _ := luaString(tbl, "wsec_badtargetcategory", "none")
	wspe, _ := luaString(tbl, "wspe_badtargetcategory", "none")
	noChase, _ := luaString(tbl, "nochasecategory", "none")
	aiWeight, _ := luaString(tbl, "ai_weight", "")
	rotationsRaw, _ := authoredUnitLuaExtension(tbl, "rotations", unitExtRotations, &extensionKeys)

	var veterancyThresholds []uint32
	if vtEntry, ok := lookupLuaField(tbl, "veterancythresholds"); ok && !vtEntry.Value.IsNil() {
		extensionKeys |= unitExtVeterancyThresholds
		if vtTbl, isTbl := vtEntry.Value.AsTable(); isTbl {
			for _, item := range vtTbl.IPairs() {
				if v, ok := parseLuaVeterancyItem(item.Value); ok {
					veterancyThresholds = append(veterancyThresholds, v)
				}
			}
			if len(veterancyThresholds) == 0 {
				veterancyThresholds = append([]uint32(nil), defaultVeterancyThresholds[:]...)
			}
		} else if vtEntry.Value.Kind() == luadata.KindString {
			s, _ := vtEntry.Value.AsString()
			veterancyThresholds = compileVeterancyThresholds(s)
		} else {
			if v, ok := parseLuaVeterancyItem(vtEntry.Value); ok {
				veterancyThresholds = append(veterancyThresholds, v)
			}
			if len(veterancyThresholds) == 0 {
				veterancyThresholds = append([]uint32(nil), defaultVeterancyThresholds[:]...)
			}
		}
	} else {
		veterancyThresholds = compileVeterancyThresholds("5 10 15 20 25")
	}

	_, _ = authoredUnitLuaExtension(tbl, "veterancyaccuracybuffrate", unitExtVeterancyAccuracyBuffRate, &extensionKeys)
	veterancyAccuracyBuffRate := luaInt32(tbl, "veterancyaccuracybuffrate", 12)
	if veterancyAccuracyBuffRate <= 0 {
		veterancyAccuracyBuffRate = 0
	}
	transportedExplodeAs, _ := authoredUnitLuaExtension(tbl, "transportedexplodeas", unitExtTransportedExplodeAs, &extensionKeys)
	transportedSelfDestructAs, _ := authoredUnitLuaExtension(tbl, "transportedselfdestructas", unitExtTransportedSelfDestructAs, &extensionKeys)
	previewPieces, _ := authoredUnitLuaExtension(tbl, "previewpieces", unitExtPreviewPieces, &extensionKeys)
	previewPiecesS, _ := authoredUnitLuaExtension(tbl, "previewpiecess", unitExtPreviewPiecesS, &extensionKeys)
	previewPiecesE, _ := authoredUnitLuaExtension(tbl, "previewpiecese", unitExtPreviewPiecesE, &extensionKeys)
	previewPiecesN, _ := authoredUnitLuaExtension(tbl, "previewpiecesn", unitExtPreviewPiecesN, &extensionKeys)
	previewPiecesW, _ := authoredUnitLuaExtension(tbl, "previewpiecesw", unitExtPreviewPiecesW, &extensionKeys)
	_, _ = authoredUnitLuaExtension(tbl, "previewfaceopponent", unitExtPreviewFaceOpponent, &extensionKeys)
	previewFaceOpponent := luaInt32(tbl, "previewfaceopponent", 0) != 0
	previewObject3D, _ := authoredUnitLuaExtension(tbl, "previewobject3d", unitExtPreviewObject3D, &extensionKeys)

	unitName = boundedString(unitName, 31)
	displayName = boundedString(displayName, 31)
	description = boundedString(description, 63)
	side = boundedString(side, 29)
	objectName = boundedString(objectName, 31)
	category = boundedString(category, 99)
	soundCategory = boundedString(soundCategory, 99)
	corpse = boundedString(corpse, 99)
	movementClass = boundedString(movementClass, 99)
	weapon1 = boundedString(weapon1, 127)
	weapon2 = boundedString(weapon2, 127)
	weapon3 = boundedString(weapon3, 127)
	explodeAs = boundedString(explodeAs, 127)
	selfDestructAs = boundedString(selfDestructAs, 127)
	yardMap = boundedString(yardMap, 1023)
	defaultMissionType = boundedString(defaultMissionType, 99)
	wpri = boundedString(wpri, 99)
	wsec = boundedString(wsec, 99)
	wspe = boundedString(wspe, 99)
	noChase = boundedString(noChase, 99)
	aiWeight = boundedString(aiWeight, 63)

	buildCostEnergy := float32(luaInt32(tbl, "buildcostenergy", 0))
	buildCostMetal := float32(luaInt32(tbl, "buildcostmetal", 0))
	energyMake := luaFloat64(tbl, "energymake", 0)
	energyUse := luaFloat64(tbl, "energyuse", 0)
	metalMake := luaFloat64(tbl, "metalmake", 0)
	extractsMetal := luaFloat64(tbl, "extractsmetal", 0)
	windGenerator := luaFloat64(tbl, "windgenerator", 0)
	tidalGenerator := luaFloat64(tbl, "tidalgenerator", 0)
	energyStorage := luaFloat64(tbl, "energystorage", 0)
	metalStorage := luaFloat64(tbl, "metalstorage", 0)
	makesMetal := int32(uint8(luaInt32(tbl, "makesmetal", 0)))
	buildTime := luaInt32(tbl, "buildtime", 0)
	workerTime := int32(uint16(luaInt32(tbl, "workertime", 0)))
	healTime := int32(uint16(luaInt32(tbl, "healtime", 0)))
	cloakCost := luaInt32(tbl, "cloakcost", 0)
	cloakCostMoving := luaInt32(tbl, "cloakcostmoving", cloakCost)

	maxVelocity := luaFixed(tbl, "maxvelocity", 0)
	brakeRate := luaFixed(tbl, "brakerate", 0)
	acceleration := luaFixed(tbl, "acceleration", 0)
	bankScale := luaFixed(tbl, "bankscale", 65536)
	pitchScale := luaFixed(tbl, "pitchscale", 0)
	damageModifier := luaFixed(tbl, "damagemodifier", 65536)
	moveRate1 := luaFixed(tbl, "moverate1", maxVelocity*2)
	moveRate2 := luaFixed(tbl, "moverate2", maxVelocity*2)
	turnRate := int32(uint16(luaInt32(tbl, "turnrate", 0)))
	waterline := int32(uint8(luaInt32(tbl, "waterline", 0)))

	scratchMovement := compileLuaMovementSection(tbl, unitName, prov)
	minWaterDepth := scratchMovement.MinWaterDepth
	maxWaterDepth := scratchMovement.MaxWaterDepth
	maxSlope := scratchMovement.MaxSlope
	badSlope := scratchMovement.BadSlope
	maxWaterSlope := scratchMovement.MaxWaterSlope
	badWaterSlope := scratchMovement.BadWaterSlope
	cruiseAlt := int32(int16(luaInt32(tbl, "cruisealt", 0)))
	transportSize := int32(uint8(luaInt32(tbl, "transportsize", 0)))
	transportCapacity := int32(uint8(luaInt32(tbl, "transportcapacity", 0)))
	buildAngle := int32(uint16(luaInt32(tbl, "buildangle", 0)))
	buildDistance := int32(uint16(luaInt32(tbl, "builddistance", 0)))
	sortBias := int32(uint16(luaInt32(tbl, "sortbias", 0)))
	maneuverLeashLength := int32(uint16(luaInt32(tbl, "maneuverleashlength", 0)))
	attackRunLength := int32(uint16(luaInt32(tbl, "attackrunlength", 0)))
	kamikazeDistance := int32(uint16(luaInt32(tbl, "kamikazedistance", 0)))
	footprintX := scratchMovement.FootprintX
	footprintZ := scratchMovement.FootprintZ

	maxDamage := luaInt32(tbl, "maxdamage", 0)
	sightDistance := int32(int16(luaInt32(tbl, "sightdistance", 0)))
	radarDistance := int32(int16(luaInt32(tbl, "radardistance", 0)))
	sonarDistance := int32(int16(luaInt32(tbl, "sonardistance", 0)))
	radarDistanceJam := int32(int16(luaInt32(tbl, "radardistancejam", 0)))
	sonarDistanceJam := int32(int16(luaInt32(tbl, "sonardistancejam", 0)))
	minCloakDistance := int32(int16(luaInt32(tbl, "mincloakdistance", 0)))

	standingMoveOrder := luaInt32(tbl, "standingmoveorder", 2)
	standingFireOrder := luaInt32(tbl, "standingfireorder", 2)
	initCloaked := luaFlag(tbl, "init_cloaked", false)
	downloadable := luaFlag(tbl, "downloadable", false)
	builder := luaFlag(tbl, "builder", false)
	stealth := luaFlag(tbl, "stealth", false)
	bmcode := uint8(luaInt32(tbl, "bmcode", 0))
	zbuffer := luaFlag(tbl, "zbuffer", false)
	isAirBase := luaFlag(tbl, "isairbase", false)
	isTargetingUpgrade := luaFlag(tbl, "istargetingupgrade", false)
	teleporter := luaFlag(tbl, "teleporter", false)
	hideDamage := luaFlag(tbl, "hidedamage", false)
	shootMe := luaFlag(tbl, "shootme", false)
	armoredState := luaFlag(tbl, "armoredstate", false)
	activateWhenBuilt := luaFlag(tbl, "activatewhenbuilt", false)
	canFly := luaFlag(tbl, "canfly", false)
	canHover := luaFlag(tbl, "canhover", false)
	upright := luaFlag(tbl, "upright", false)
	floater := luaFlag(tbl, "floater", false)
	amphibious := luaFlag(tbl, "amphibious", false)
	isFeature := luaFlag(tbl, "isfeature", false)
	noShadow := luaFlag(tbl, "noshadow", false)
	immuneToParalyzer := luaFlag(tbl, "immunetoparalyzer", false)
	hoverAttack := luaFlag(tbl, "hoverattack", false)
	antiWeapons := luaFlag(tbl, "antiweapons", false)
	digger := luaFlag(tbl, "digger", false)
	onOffable := luaFlag(tbl, "onoffable", false)
	mobileStandOrders := luaFlag(tbl, "mobilestandorders", false)
	fireStandOrders := luaFlag(tbl, "firestandorders", false)
	canStop := luaFlag(tbl, "canstop", false)
	canAttack := luaFlag(tbl, "canattack", false)
	canGuard := luaFlag(tbl, "canguard", false)
	canPatrol := luaFlag(tbl, "canpatrol", false)
	canMove := luaFlag(tbl, "canmove", false)
	canLoad := luaFlag(tbl, "canload", false)
	canReclamate := luaFlag(tbl, "canreclamate", false)
	canResurrect := luaFlag(tbl, "canresurrect", false)
	canCapture := luaFlag(tbl, "cancapture", false)
	canDGun := luaFlag(tbl, "candgun", false)
	kamikaze := luaFlag(tbl, "kamikaze", false)
	noRestrict := luaFlag(tbl, "norestrict", false)
	showPlayerName := luaFlag(tbl, "showplayername", false)
	commander := luaFlag(tbl, "commander", false)
	cantBeTransported := luaFlag(tbl, "cantbetransported", false)
	wacky := luaFlag(tbl, "wacky", false)

	if cloakCost > 0 && minCloakDistance == 0 {
		minCloakDistance = 80
	}

	selfDestructCountdown, selfDestructCountdownPresent := luaRawString(tbl, "selfdestructcountdown")
	mobilityDomain := deriveMobilityDomain(bmcode != 0, canFly, movementClass)
	unknown := unitLuaUnknown(tbl, language, !hasUnitName, hasCanBuild)
	canonical := CanonicalKey(unitName)

	u := &UnitDef{
		DefinitionHeader: DefinitionHeader{
			CanonicalKey: canonical,
			Provenance:   prov,
		},
		extensionKeys:                extensionKeys,
		UnitName:                     unitName,
		Name:                         displayName,
		Description:                  description,
		Side:                         side,
		ObjectName:                   objectName,
		Category:                     category,
		NanolatheInfector:            CategoryHasToken(category, NanolatheInfectorCategory),
		SoundCategory:                soundCategory,
		Corpse:                       corpse,
		MovementClass:                movementClass,
		MobilityDomain:               mobilityDomain,
		Weapon1:                      weapon1,
		Weapon2:                      weapon2,
		Weapon3:                      weapon3,
		ExplodeAs:                    explodeAs,
		SelfDestructAs:               selfDestructAs,
		YardMap:                      yardMap,
		DefaultMissionType:           defaultMissionType,
		BadTargetCategoryWPRI:        wpri,
		BadTargetCategoryWSEC:        wsec,
		BadTargetCategoryWSPE:        wspe,
		NoChaseCategory:              noChase,
		AIWeight:                     aiWeight,
		Rotations:                    compileFacingMask(rotationsRaw),
		VeterancyThresholds:          veterancyThresholds,
		VeterancyAccuracyBuffRate:    veterancyAccuracyBuffRate,
		TransportedExplodeAs:         transportedExplodeAs,
		TransportedSelfDestructAs:    transportedSelfDestructAs,
		PreviewPieces:                previewPieces,
		PreviewPiecesS:               previewPiecesS,
		PreviewPiecesE:               previewPiecesE,
		PreviewPiecesN:               previewPiecesN,
		PreviewPiecesW:               previewPiecesW,
		PreviewFaceOpponent:          previewFaceOpponent,
		PreviewObject3D:              previewObject3D,
		LimitEnabled:                 true,
		Limit:                        -1,
		BuildCostEnergy:              buildCostEnergy,
		BuildCostMetal:               buildCostMetal,
		EnergyMake:                   energyMake,
		EnergyUse:                    energyUse,
		MetalMake:                    metalMake,
		ExtractsMetal:                extractsMetal,
		WindGenerator:                windGenerator,
		TidalGenerator:               tidalGenerator,
		EnergyStorage:                energyStorage,
		MetalStorage:                 metalStorage,
		MakesMetal:                   makesMetal,
		BuildTime:                    buildTime,
		WorkerTime:                   workerTime,
		HealTime:                     healTime,
		CloakCost:                    cloakCost,
		CloakCostMoving:              cloakCostMoving,
		MaxVelocity:                  maxVelocity,
		BrakeRate:                    brakeRate,
		Acceleration:                 acceleration,
		BankScale:                    bankScale,
		PitchScale:                   pitchScale,
		DamageModifier:               damageModifier,
		MoveRate1:                    moveRate1,
		MoveRate2:                    moveRate2,
		TurnRate:                     turnRate,
		Waterline:                    waterline,
		MinWaterDepth:                minWaterDepth,
		MaxWaterDepth:                maxWaterDepth,
		MaxSlope:                     maxSlope,
		BadSlope:                     badSlope,
		MaxWaterSlope:                maxWaterSlope,
		BadWaterSlope:                badWaterSlope,
		CruiseAlt:                    cruiseAlt,
		TransportSize:                transportSize,
		TransportCapacity:            transportCapacity,
		BuildAngle:                   buildAngle,
		BuildDistance:                buildDistance,
		SortBias:                     sortBias,
		ManeuverLeashLength:          maneuverLeashLength,
		AttackRunLength:              attackRunLength,
		KamikazeDistance:             kamikazeDistance,
		FootprintX:                   footprintX,
		FootprintZ:                   footprintZ,
		MaxDamage:                    maxDamage,
		SightDistance:                sightDistance,
		RadarDistance:                radarDistance,
		SonarDistance:                sonarDistance,
		RadarDistanceJam:             radarDistanceJam,
		SonarDistanceJam:             sonarDistanceJam,
		MinCloakDistance:             minCloakDistance,
		StandingMoveOrder:            standingMoveOrder,
		StandingFireOrder:            standingFireOrder,
		InitCloaked:                  initCloaked,
		Downloadable:                 downloadable,
		Builder:                      builder,
		Stealth:                      stealth,
		BMCode:                       bmcode,
		ZBuffer:                      zbuffer,
		IsAirBase:                    isAirBase,
		IsTargetingUpgrade:           isTargetingUpgrade,
		Teleporter:                   teleporter,
		HideDamage:                   hideDamage,
		ShootMe:                      shootMe,
		ArmoredState:                 armoredState,
		ActivateWhenBuilt:            activateWhenBuilt,
		CanFly:                       canFly,
		CanHover:                     canHover,
		Upright:                      upright,
		Floater:                      floater,
		Amphibious:                   amphibious,
		IsFeature:                    isFeature,
		NoShadow:                     noShadow,
		ImmuneToParalyzer:            immuneToParalyzer,
		HoverAttack:                  hoverAttack,
		AntiWeapons:                  antiWeapons,
		Digger:                       digger,
		OnOffable:                    onOffable,
		MobileStandOrders:            mobileStandOrders,
		FireStandOrders:              fireStandOrders,
		CanStop:                      canStop,
		CanAttack:                    canAttack,
		CanGuard:                     canGuard,
		CanPatrol:                    canPatrol,
		CanMove:                      canMove,
		CanLoad:                      canLoad,
		CanReclamate:                 canReclamate,
		CanResurrect:                 canResurrect,
		CanCapture:                   canCapture,
		CanDGun:                      canDGun,
		Kamikaze:                     kamikaze,
		NoRestrict:                   noRestrict,
		ShowPlayerName:               showPlayerName,
		Commander:                    commander,
		CantBeTransported:            cantBeTransported,
		Wacky:                        wacky,
		SelfDestructCountdown:        selfDestructCountdown,
		SelfDestructCountdownPresent: selfDestructCountdownPresent,
		Unknown:                      unknown,
	}

	u.Hash = HashDefinition(writeUnitCanonical(u))
	return u, canBuild, hasCanBuild, nil
}

// writeUnitCanonical renders a UnitDef's canonical byte form: fixed order,
// never ranging a map directly (I1) [02 §5] C12. Both the compile-time hash
// and the downloadable enforcement's re-hash use it so the two can never
// drift.
func writeUnitCanonical(u *UnitDef) []byte {
	var b strings.Builder
	if u.DiscoveryOnly {
		b.WriteString("discovery-only|")
	}
	fmt.Fprintf(&b, "%s|%d|%s|%s|%s|%s|%s|%s|%s|", u.CanonicalKey, u.UnitDefID, u.UnitName, u.Name, u.Description, u.Side, u.ObjectName, u.Category, u.SoundCategory)
	fmt.Fprintf(&b, "%s|", u.Corpse)
	fmt.Fprintf(&b, "%s|%d|%s|%s|%s|%s|%s|%s|", u.MovementClass, u.MobilityDomain, u.Weapon1, u.Weapon2, u.Weapon3, u.ExplodeAs, u.SelfDestructAs, u.YardMap)
	fmt.Fprintf(&b, "%d|%d|%d|%d|%d|%d|", u.MinWaterDepth, u.MaxWaterDepth, u.MaxSlope, u.BadSlope, u.MaxWaterSlope, u.BadWaterSlope)
	fmt.Fprintf(&b, "%s|%s|%s|%s|%s|", u.DefaultMissionType, u.BadTargetCategoryWPRI, u.BadTargetCategoryWSEC, u.BadTargetCategoryWSPE, u.NoChaseCategory)
	fmt.Fprintf(&b, "%s|", u.AIWeight)
	fmt.Fprintf(&b, "%.0f|%.0f|%.10f|%.10f|%.10f|%.10f|", u.BuildCostEnergy, u.BuildCostMetal, u.EnergyMake, u.EnergyUse, u.MetalMake, u.ExtractsMetal)
	fmt.Fprintf(&b, "%.10f|%.10f|%.10f|%.10f|%d|%d|%d|%d|%d|%d|", u.WindGenerator, u.TidalGenerator, u.EnergyStorage, u.MetalStorage, u.MakesMetal, u.BuildTime, u.WorkerTime, u.HealTime, u.CloakCost, u.CloakCostMoving)
	fmt.Fprintf(&b, "%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|", u.MaxVelocity, u.BrakeRate, u.Acceleration, u.BankScale, u.PitchScale, u.DamageModifier, u.MoveRate1, u.MoveRate2, u.TurnRate, u.Waterline)
	fmt.Fprintf(&b, "%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|", u.CruiseAlt, u.TransportSize, u.TransportCapacity, u.BuildAngle, u.BuildDistance, u.SortBias, u.ManeuverLeashLength, u.AttackRunLength, u.KamikazeDistance, u.FootprintX)
	fmt.Fprintf(&b, "%d|%d|%d|%d|%d|%d|%d|", u.FootprintZ, u.MaxDamage, u.SightDistance, u.RadarDistance, u.SonarDistance, u.RadarDistanceJam, u.SonarDistanceJam)
	fmt.Fprintf(&b, "%d|%d|%d|", u.MinCloakDistance, u.StandingMoveOrder, u.StandingFireOrder)
	writeFlags := func(flags ...bool) {
		for _, f := range flags {
			if f {
				b.WriteString("1|")
			} else {
				b.WriteString("0|")
			}
		}
	}
	writeFlags(u.InitCloaked, u.Downloadable, u.Builder, u.Stealth)
	// Preserve the byte in its existing canonical position; stock 0/1 hashes stay unchanged.
	fmt.Fprintf(&b, "%d|", u.BMCode)
	writeFlags(u.ZBuffer, u.IsAirBase, u.IsTargetingUpgrade, u.Teleporter, u.HideDamage, u.ShootMe, u.ArmoredState, u.ActivateWhenBuilt, u.CanFly, u.CanHover, u.Upright, u.Floater, u.Amphibious, u.IsFeature, u.NoShadow, u.ImmuneToParalyzer, u.HoverAttack, u.AntiWeapons, u.Digger, u.OnOffable, u.MobileStandOrders, u.FireStandOrders, u.CanStop, u.CanAttack, u.CanGuard, u.CanPatrol, u.CanMove, u.CanLoad, u.CanReclamate, u.CanResurrect, u.CanCapture, u.CanDGun, u.Kamikaze, u.NoRestrict, u.ShowPlayerName, u.Commander, u.CantBeTransported, u.Wacky)
	fmt.Fprintf(&b, "%s|%t|", u.SelfDestructCountdown, u.SelfDestructCountdownPresent)
	fmt.Fprintf(&b, "catmasks|")
	// Masks hash in their canonical 32-bit form, padded to the retail
	// registry width, so a definition's digest depends on which IDs are
	// members and not on the domain the catalog was compiled over [02 §5] C12.
	for _, m := range []CategoryMask{u.UnitMask, u.BadTargetCategoryWPRIMask, u.BadTargetCategoryWSECMask, u.BadTargetCategoryWSPEMask, u.NoChaseCategoryMask} {
		for _, word := range m.canonicalWords32(CategoryMaskWords) {
			fmt.Fprintf(&b, "%08x|", word)
		}
	}
	b.WriteString("unknown|")
	for _, k := range u.UnknownKeysSorted() {
		fmt.Fprintf(&b, "%s=%s|", k, u.Unknown[k])
	}
	// Authored extension keys append typed canonical values in a fixed order.
	// With every key absent this block emits no bytes, preserving retail hashes.
	if u.extensionKeys&unitExtRotations != 0 {
		fmt.Fprintf(&b, "rotations=%d|", u.Rotations)
	}
	if u.extensionKeys&unitExtVeterancyThresholds != 0 {
		b.WriteString("veterancythresholds=")
		for _, threshold := range u.VeterancyThresholds {
			fmt.Fprintf(&b, "%d,", threshold)
		}
		b.WriteByte('|')
	}
	if u.extensionKeys&unitExtVeterancyAccuracyBuffRate != 0 {
		fmt.Fprintf(&b, "veterancyaccuracybuffrate=%d|", u.VeterancyAccuracyBuffRate)
	}
	for _, ext := range [...]struct {
		bit   uint16
		key   string
		value string
	}{
		{unitExtTransportedExplodeAs, "transportedexplodeas", u.TransportedExplodeAs},
		{unitExtTransportedSelfDestructAs, "transportedselfdestructas", u.TransportedSelfDestructAs},
		{unitExtPreviewPieces, "previewpieces", u.PreviewPieces},
		{unitExtPreviewPiecesS, "previewpiecess", u.PreviewPiecesS},
		{unitExtPreviewPiecesE, "previewpiecese", u.PreviewPiecesE},
		{unitExtPreviewPiecesN, "previewpiecesn", u.PreviewPiecesN},
		{unitExtPreviewPiecesW, "previewpiecesw", u.PreviewPiecesW},
		{unitExtPreviewObject3D, "previewobject3d", u.PreviewObject3D},
	} {
		if u.extensionKeys&ext.bit != 0 {
			fmt.Fprintf(&b, "%s=%s|", ext.key, ext.value)
		}
	}
	if u.extensionKeys&unitExtPreviewFaceOpponent != 0 {
		fmt.Fprintf(&b, "previewfaceopponent=%t|", u.PreviewFaceOpponent)
	}
	return []byte(b.String())
}

// CompileUnits compiles units from the VFS. Discovery is units/*.fbi (278) — filter .fbi only
// (directory also holds .bat/.pl/.txt/.xls junk) [PLAN 02 Discovery].
// It returns the first-equal name index; Compile retains all records for
// Catalog.UnitRecords [02 R-CAT-01 §5]. The helper uses only typed accessors
// from formats/tdf_typed.go [02 §4].
// Language-prefixed name fallback is applied via LanguageString (<Language>name then name) with
// Translate.tdf identity fallback (byte-exact) when the file is missing [02 §3] C7.
func CompileUnits(fs vfs.FSOps) (map[string]*UnitDef, error) {
	result, err := compileUnitsWithLanguage(fs, "")
	if err != nil {
		return nil, err
	}
	return result.units, nil
}

type unitCompileResult struct {
	units    map[string]*UnitDef
	records  []*UnitDef
	warnings []string
	canBuild map[string][]string
}

func compileUnitsWithLanguage(fs vfs.FSOps, language string) (unitCompileResult, error) {
	if fs == nil {
		return unitCompileResult{}, fmt.Errorf("content: nil VFS")
	}
	// Note: gamedata/translate.tdf is NOT loaded here. The unit name/
	// description fallback (<Language>name then name) is handled by
	// LanguageString [02 §3] C7; runtime-message translation belongs to
	// whichever later phase owns the configured language (phase 7), which
	// should load the table itself rather than re-parse or carry an unused
	// map through the catalog.

	rawEntries, err := fs.ReadDir("units")
	if err != nil {
		return unitCompileResult{}, fmt.Errorf("content: units: %w", err)
	}
	selected := selectDualEntries(rawEntries, ".fbi")
	// ReadDir already sorts by Path [vfs.ReadDir], so iteration is stable (I1).
	records := make([]*UnitDef, len(selected))
	completed := true
	for i, e := range selected {
		prov := ProvenanceFrom(e)
		if isLuaPath(e.Path) {
			tbl, err := evalLuaTable(fs, e.Path, unitLuaEvalOptions())
			if err != nil {
				return unitCompileResult{}, err
			}
			// Loose .lua unit definitions are admitted (unlike legacy loose .fbi under SC24).
			u, err := compileUnitLuaDiscovery(fs, tbl, e.Path, language, prov)
			if err != nil {
				return unitCompileResult{}, err
			}
			records[i] = u
			continue
		}
		archive := isArchiveProvider(e.Source)
		data, err := readContentEntry(fs, archiveContentFile{info: e, archive: archive})
		if err != nil {
			return unitCompileResult{}, err
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return unitCompileResult{}, formats.WithTDFContext(fs, err, e.Path)
		}
		// Each unit file contributes one UNITINFO section [02 "Unit record"].
		// A file without one aborts the whole discovery stage: the loader
		// fails at once and every file after it in enumeration order stays an
		// unparsed record that the compiler compacts out, so the catalog is
		// exactly the files that preceded it [02 R-CAT-01 §4]. The stock
		// corpus has no such file.
		unitSection := doc.Root.Section("UNITINFO")
		if unitSection == nil {
			completed = false
			break
		}
		// Nanolathe admits a unit definition whatever its authored Version
		// and Copyright text say. Retail drops a definition whose Version is
		// newer than 3.1 or whose copyright line does not match its template
		// [02 R-MALF-01 §5]; that gate is deliberately not implemented here
		// (DESIGN_CONTENT_VFS §5 "Unit admission (Nanolathe policy)").
		// The third retail drop gate is a separate rule and is retained:
		// unit content must come from a mounted archive, so a loose FBI
		// winner is parsed and then dropped [02 R-CAT-01 §4].
		if !archive {
			continue
		}
		// Discovery initializes only the admission/display subset. Gameplay
		// defaults belong to the successful secondary parse [02 R-CAT-01 §§4–5].
		records[i] = compileUnitDiscovery(unitSection, language, prov)
	}
	// Completed discovery removes a dropped record by moving the last survivor
	// into its place. An early missing-UNITINFO return skips that epilogue;
	// only the compiler's stable compaction then runs [02 R-CAT-01 §§4–5].
	if completed {
		for i := len(records) - 1; i >= 0; i-- {
			if records[i] == nil {
				records[i] = records[len(records)-1]
				records = records[:len(records)-1]
			}
		}
	} else {
		kept := records[:0]
		for _, u := range records {
			if u != nil {
				kept = append(kept, u)
			}
		}
		records = kept
	}
	sortUnitRecords(records)
	var warnings []string
	var canBuild map[string][]string
	for i, u := range records {
		u.UnitDefID = uint32(i + 1)
		btns, hasCanBuild, warning, err := compileUnitSecondaryWithCanBuild(fs, u, language)
		if err != nil {
			return unitCompileResult{}, err
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
		if hasCanBuild {
			if canBuild == nil {
				canBuild = make(map[string][]string)
			}
			canBuild[u.CanonicalKey] = btns
		}
		u.Hash = HashDefinition(writeUnitCanonical(u))
	}
	return unitCompileResult{units: firstUnitNames(records), records: records, warnings: warnings, canBuild: canBuild}, nil
}

// linkUnitWeaponRecords resolves weapon1..3 (and explodeas/selfdestructas) after all weapons
// compile so enumeration order cannot leak into identity [02 §5] C1.
//
// Resolution follows the recovered runtime name resolution [02 §5 R-CONTENT-02]:
// a case-insensitive comparison against each record's catalog name, first match
// wins — the compiled map serves that directly, holding exactly one record per
// surviving catalog name. A name that matches no record does not abort and is
// not left unresolved: the link slot is filled with a reference to record 0 —
// the inactive sentinel, stock [noweapon] (ID 0) — whenever the weapon family
// carries one. Only a family without any record 0 leaves the nil inactive
// marker, and that case stays explicit here rather than silent. The sentinel
// is inactive by its zero slot number; consumers gate weapon links on
// content.IsWeaponInactive, also when a name resolves to record 0 directly
// [02 §5 R-CONTENT-02].
//
// An empty name resolves the same way as a miss: the loader's record scan
// cannot match an empty name against a record's blanked-out catalog name
// [02 §5 R-CONTENT-02], so the lookup "returns not-found both for a name
// that matches nothing and for an **empty** name — and replaces not-found
// with a reference to weapon record 0"; the five links "are therefore never
// null for any definition that went through the loader" [06 R-DMG-01 §5].
// Established. An unarmed definition's weapon links resolve to record 0 like
// any other miss, never to nil, for a family that carries the sentinel.
func linkUnitWeaponRecords(records []*UnitDef, weapons map[string]*WeaponDef) []string {
	if records == nil {
		return nil
	}
	// Deterministic iteration follows retained record order (I1).
	// The miss policy lives in one place, Catalog.WeaponLink [02 §5
	// R-CONTENT-02]; a read-only view over the map is enough — the method
	// derives its slot-order scan and the record-0 lookup from Weapons alone.
	view := &Catalog{Weapons: weapons}
	var warnings []string
	for _, u := range records {
		if u.DiscoveryOnly {
			continue
		}
		u.Weapon1Def, _ = view.WeaponLink(u.Weapon1)
		u.Weapon2Def, _ = view.WeaponLink(u.Weapon2)
		u.Weapon3Def, _ = view.WeaponLink(u.Weapon3)
		u.ExplodeAsDef, _ = view.WeaponLink(u.ExplodeAs)
		u.SelfDestructAsDef, _ = view.WeaponLink(u.SelfDestructAs)
		for _, override := range []struct {
			key  string
			name *string
			def  **WeaponDef
		}{
			{"TransportedExplodeAs", &u.TransportedExplodeAs, &u.TransportedExplodeAsDef},
			{"TransportedSelfDestructAs", &u.TransportedSelfDestructAs, &u.TransportedSelfDestructAsDef},
		} {
			*override.def = nil
			if *override.name == "" {
				continue
			}
			if weapon, ok := view.WeaponByName(*override.name); ok {
				*override.def = weapon
				continue
			}
			warnings = append(warnings, fmt.Sprintf(
				"nanolathe: transported explosion link failed: logical path %s, providers searched [%s], expected weapon %q for unit %q key %s",
				u.Provenance.LogicalPath, u.Provenance.ProviderID, *override.name, u.UnitName, override.key))
			*override.name = ""
			u.Hash = HashDefinition(writeUnitCanonical(u))
		}
	}
	return warnings
}

// ApplyMovementFootprints copies the resolved movement record fields retained
// by the unit definition: footprint, depth limits, and all four slope bytes
// [02 §5 "Movement class record"]. An unresolved name keeps the complete FBI
// scratch record compiled above. A resolved class replaces every linked field,
// including zero-valued footprint extents.
func ApplyMovementFootprints(units map[string]*UnitDef, movement map[string]*MovementClass) {
	applyMovementFootprintRecords(unitMapRecords(units), movement)
}

func applyMovementFootprintRecords(records []*UnitDef, movement map[string]*MovementClass) {
	for _, u := range records {
		if u == nil || u.MovementClass == "" || movement == nil {
			continue
		}
		mc := movement[CanonicalKey(u.MovementClass)]
		if mc == nil {
			continue
		}
		u.FootprintX = mc.FootprintX
		u.FootprintZ = mc.FootprintZ
		u.MaxWaterDepth = mc.MaxWaterDepth
		u.MinWaterDepth = mc.MinWaterDepth
		u.MaxSlope = mc.MaxSlope
		u.BadSlope = mc.BadSlope
		u.MaxWaterSlope = mc.MaxWaterSlope
		u.BadWaterSlope = mc.BadWaterSlope
		// The resolved profile is part of the immutable compiled definition and
		// thus must participate in its canonical identity/hash.
		u.Hash = HashDefinition(writeUnitCanonical(u))
	}
}

// enforceDownloadableRecords is the downloadable enforcement [02 §5]
// "downloadable enforcement", [02 R-CAT-01 §8] step 3: after build-menu
// compilation, ONLY the first item's product name of each download-menu record
// is compared case-insensitively with a definition's unitname. A match whose
// downloadable bit is clear has the bit set and the verbatim text formatted
// (retail formats it into a stack buffer it never displays; we collect it on
// Catalog.Warnings instead and let the caller own display). No CANBUILD button
// name participates — build menus are not walked here.
//
// firstProducts are the download records' first product names; comparison is
// case-insensitive via CanonicalKey. Each fixed unit is re-hashed through
// writeUnitCanonical; the catalog-level hash is recomputed by the caller.
func enforceDownloadableRecords(records []*UnitDef, firstProducts []string) []string {
	if records == nil || len(firstProducts) == 0 {
		return nil
	}
	// Canonicalize the download records' first products for case-insensitive
	// comparison [02 R-CAT-01 §8].
	productSet := make(map[string]struct{}, len(firstProducts))
	for _, n := range firstProducts {
		productSet[CanonicalKey(n)] = struct{}{}
	}
	// Deterministic iteration follows retained record order (I1).
	var warnings []string
	for _, u := range records {
		if u.Downloadable {
			continue
		}
		// Compare the unit's canonical UnitName against the download records'
		// first products, case-insensitively [02 R-CAT-01 §8] step 3.
		if _, ok := productSet[CanonicalKey(u.UnitName)]; !ok {
			continue
		}
		// Verbatim warning, two spaces after "Hey!" [02 §5][fmt fbi] C10.
		warnings = append(warnings, fmt.Sprintf("Hey!  Somebody forgot to set downloadable=1 for %s", u.UnitName))
		u.Downloadable = true
		u.Hash = HashDefinition(writeUnitCanonical(u))
	}
	return warnings
}
