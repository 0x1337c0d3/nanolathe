package bos

import "strings"

const virtualSFXTypeH = `#ifndef SFXTYPE_H_
#define SFXTYPE_H_
#define SFXTYPE_VTOL 0
#define SFXTYPE_THRUST 1
#define SFXTYPE_WAKE1 2
#define SFXTYPE_WAKE2 3
#define SFXTYPE_REVERSEWAKE1 4
#define SFXTYPE_REVERSEWAKE2 5
#define SFXTYPE_POINTBASED 256
#define SFXTYPE_WHITESMOKE 257
#define SFXTYPE_BLACKSMOKE 258
#define SFXTYPE_SUBBUBBLES 259
#endif
`

const virtualExpTypeH = `#ifndef EXPTYPE_H_
#define EXPTYPE_H_
#define SHATTER 1
#define EXPLODE_ON_HIT 2
#define FALL 4
#define SMOKE 8
#define FIRE 16
#define BITMAPONLY 32
#define BITMAP1 256
#define BITMAP2 512
#define BITMAP3 1024
#define BITMAP4 2048
#define BITMAP5 4096
#define BITMAPNUKE 8192
#define BITMAPMASK 16128

#define ACTIVATION 1
#define STANDINGMOVEORDERS 2
#define STANDINGFIREORDERS 3
#define HEALTH 4
#define INBUILDSTANCE 5
#define BUSY 6
#define PIECE_XZ 7
#define PIECE_Y 8
#define UNIT_XZ 9
#define UNIT_Y 10
#define UNIT_HEIGHT 11
#define XZ_ATAN 12
#define XZ_HYPOT 13
#define ATAN 14
#define HYPOT 15
#define GROUND_HEIGHT 16
#define BUILD_PERCENT_LEFT 17
#define YARD_OPEN 18
#define BUGGER_OFF 19
#define ARMORED 20
#endif
`

type namedConst struct {
	val  int32
	name string
}

var enginePorts = []struct {
	id   int32
	name string
	args int
}{
	{1, "ACTIVATION", 0},
	{2, "STANDINGMOVEORDERS", 0},
	{3, "STANDINGFIREORDERS", 0},
	{4, "HEALTH", 0},
	{5, "INBUILDSTANCE", 0},
	{6, "BUSY", 0},
	{7, "PIECE_XZ", 1},
	{8, "PIECE_Y", 1},
	{9, "UNIT_XZ", 1},
	{10, "UNIT_Y", 1},
	{11, "UNIT_HEIGHT", 1},
	{12, "XZ_ATAN", 1},
	{13, "XZ_HYPOT", 1},
	{14, "ATAN", 2},
	{15, "HYPOT", 2},
	{16, "GROUND_HEIGHT", 1},
	{17, "BUILD_PERCENT_LEFT", 0},
	{18, "YARD_OPEN", 0},
	{19, "BUGGER_OFF", 0},
	{20, "ARMORED", 0},
}

var explodeFlagDefs = []namedConst{
	{1, "SHATTER"},
	{2, "EXPLODE_ON_HIT"},
	{4, "FALL"},
	{8, "SMOKE"},
	{16, "FIRE"},
	{32, "BITMAPONLY"},
	{256, "BITMAP1"},
	{512, "BITMAP2"},
	{1024, "BITMAP3"},
	{2048, "BITMAP4"},
	{4096, "BITMAP5"},
	{8192, "BITMAPNUKE"},
}

var sfxConstantDefs = []namedConst{
	{0, "SFXTYPE_VTOL"},
	{1, "SFXTYPE_THRUST"},
	{2, "SFXTYPE_WAKE1"},
	{3, "SFXTYPE_WAKE2"},
	{4, "SFXTYPE_REVERSEWAKE1"},
	{5, "SFXTYPE_REVERSEWAKE2"},
	{256, "SFXTYPE_POINTBASED"},
	{257, "SFXTYPE_WHITESMOKE"},
	{258, "SFXTYPE_BLACKSMOKE"},
	{259, "SFXTYPE_SUBBUBBLES"},
}

type callbackSignature struct {
	name   string
	params []string
}

var knownCallbacks = []callbackSignature{
	{"Create", nil},
	{"Activate", nil},
	{"Deactivate", nil},
	{"StartMoving", nil},
	{"StopMoving", nil},
	{"MoveRate1", nil},
	{"MoveRate2", nil},
	{"MoveRate3", nil},
	{"FirePrimary", nil},
	{"FireSecondary", nil},
	{"FireTertiary", nil},
	{"StopBuilding", nil},
	{"EndTransport", nil},
	{"StartBuilding", []string{"heading"}},
	{"SetMaxReloadTime", []string{"time"}},
	{"SetDirection", []string{"dir"}},
	{"SetSpeed", []string{"speed"}},
	{"setSFXoccupy", []string{"state"}},
	{"TakeDamage", []string{"damage"}},
	{"TargetCleared", []string{"which"}},
	{"BeginTransport", []string{"height"}},
	{"TransportPickup", []string{"unitid"}},
	{"TransportDrop", []string{"unitid", "position"}},
	{"QueryPrimary", []string{"piecenum"}},
	{"QuerySecondary", []string{"piecenum"}},
	{"QueryTertiary", []string{"piecenum"}},
	{"AimFromPrimary", []string{"piecenum"}},
	{"AimFromSecondary", []string{"piecenum"}},
	{"AimFromTertiary", []string{"piecenum"}},
	{"SweetSpot", []string{"piecenum"}},
	{"QueryNanoPiece", []string{"piecenum"}},
	{"QueryBuildInfo", []string{"piecenum"}},
	{"QueryTransport", []string{"piecenum"}},
	{"AimPrimary", []string{"heading", "pitch"}},
	{"AimSecondary", []string{"heading", "pitch"}},
	{"AimTertiary", []string{"heading", "pitch"}},
	{"RockUnit", []string{"anglex", "anglez"}},
	{"HitByWeapon", []string{"anglex", "anglez"}},
	{"Killed", []string{"severity", "corpsetype"}},
	{"QueryLandingPad", []string{"p0", "p1", "p2", "p3"}},
	{"MotionControl", []string{"moving", "aiming", "justmoved"}},
	{"BoomCalc", []string{"posxz", "posy"}},
	{"BoomExtend", []string{"posxz", "posy"}},
	{"RequestState", []string{"requestedstate", "currentstate"}},
}

func virtualHeaderSource(incPath string) (string, bool) {
	norm := strings.ToLower(strings.ReplaceAll(incPath, "\\", "/"))
	if idx := strings.LastIndexByte(norm, '/'); idx >= 0 {
		norm = norm[idx+1:]
	}
	switch norm {
	case "sfxtype.h":
		return virtualSFXTypeH, true
	case "exptype.h":
		return virtualExpTypeH, true
	}
	return "", false
}

func lookupEnginePort(id int32) (name string, args int, ok bool) {
	for _, p := range enginePorts {
		if p.id == id {
			return p.name, p.args, true
		}
	}
	return "", 0, false
}

func lookupSFXConstant(val int32) (string, bool) {
	for _, s := range sfxConstantDefs {
		if s.val == val {
			return s.name, true
		}
	}
	return "", false
}

func lookupCallbackSignature(name string) ([]string, bool) {
	for _, cb := range knownCallbacks {
		if cb.name == name {
			return cb.params, true
		}
	}
	return nil, false
}
