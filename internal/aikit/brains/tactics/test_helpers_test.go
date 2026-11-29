package tactics

func DefaultParams() Params {
	return DefaultParamsWithConfig(nil)
}

func (f *force) addGeneric(w int64) {
	f.addGenericWith(&configOrStock(nil).Tactics.Army, w)
}

func heldTicks(skill int32) uint32 {
	return uint32(300 - 2*min(max(skill, 0), 100))
}
