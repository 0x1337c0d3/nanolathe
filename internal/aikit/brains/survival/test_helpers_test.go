package survival

func DefaultParams() Params {
	return DefaultParamsWithConfig(nil)
}

func ParamsFrom(kv map[string]string) (Params, error) {
	return ParamsFromWithConfig(nil, kv)
}
