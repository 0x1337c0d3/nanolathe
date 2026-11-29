package survival

const (
	econFacing       = 1500
	blastClear       = 560
	humanRoom        = 420
	towerStart       = 2 * 1800
	towerRoom        = 640
	repairBlockTicks = 60 * 30
)

func DefaultParams() Params {
	return DefaultParamsWithConfig(nil)
}

func ParamsFrom(kv map[string]string) (Params, error) {
	return ParamsFromWithConfig(nil, kv)
}
