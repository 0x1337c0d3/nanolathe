package utiltac

type tacticsKey struct {
	name string
	knob bool
	min  int64
}

const minKnob = -1 << 31

var tacticsKeys = [...]tacticsKey{
	{name: "route"}, {name: "micro"}, {name: "raid"}, {name: "defend"}, {name: "escort"}, {name: "budget"},
	{name: "air"}, {name: "naval"},
	{name: "em", knob: true, min: minKnob}, {name: "rm", knob: true, min: minKnob}, {name: "nm", knob: true, min: minKnob},
	{name: "posture"}, {name: "pv"}, {name: "pagg", knob: true, min: minKnob},
	{name: "passage"}, {name: "unseen"}, {name: "harass"},
	{name: "hn", knob: true, min: 1}, {name: "hv", knob: true, min: 0},
	{name: "probe"}, {name: "tour"},
	{name: "sm", knob: true, min: 1}, {name: "raidv", knob: true, min: 1},
	{name: "warn"}, {name: "walls"},
}

func ValidateParams(params map[string]string) error {
	return ValidateParamsWithConfig(nil, params)
}

func ValidateParam(key, value string) error {
	return ValidateParamWithConfig(nil, key, value)
}
